package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// toolsOllama is a stand-in Ollama whose models call tools: tiny:4b (no thinking, no eyes), eyes:12b (thinks in
// levels, and sees), small:8k (a window too small for tools), plain:7b (no tools). It answers each streamed chat
// with the next of its replies, keeping every request as it came.
type toolsOllama struct {
	srv *httptest.Server

	mu      sync.Mutex
	replies []toolsReply
	bodies  []string // each streamed chat request, as it came
	asked   []map[string]any
	quick   []map[string]any // requests that aren't streamed: which messages need the web, summaries
	looks   func()           // told of each of those before it's answered
	summary string           // what those are answered with ("" for no searches)
	// Romulus & Remus: what must be so on a page, written down before Remus sees it. The questions, which aren't among
	// asked, and what they're answered with ("": nothing of use, so the checks are asked for without).
	promised []string
	promises string
	// And the checks of his that couldn't be run: the questions, and what he gives for them ("": none).
	stuck []string
	again string
	// And smaller ones for the lines whose checks came to nothing.
	small []string
	less  string
	left  int // replies whose reader went before their end
	// What a message is answered with once its replies are used up, whoever asks first ("": ok).
	answers func(said string) string
	reply   func(said string) toolsReply // or all of the answer
}

// toolsReply is one answer: its lines, or an error with its status. wait holds it up before each line after the first.
type toolsReply struct {
	status int
	err    string
	lines  []map[string]any
	wait   time.Duration
	then   func(req map[string]any) // run as it's asked
	mulls  int                      // it thinks so many pieces first, unless it's told not to (think_enough_test.go)
}

func toolsSay(words string) toolsReply {
	return toolsReply{lines: []map[string]any{{"message": map[string]any{"role": "assistant", "content": words}, "done": false}, endLineOf("stop", 100, 20)}}
}

func thinksThenSays(thought, words string) toolsReply {
	r := toolsSay(words)
	r.lines = append([]map[string]any{{"message": map[string]any{"role": "assistant", "content": "", "thinking": thought}, "done": false}}, r.lines...)
	if words == "" {
		r.lines = slices.Delete(r.lines, 1, 2)
	}
	return r
}

// callsTool is a reply that calls tools: name, arguments, name, arguments…
func callsTool(call ...string) toolsReply {
	r := toolsReply{}
	for i := 0; i+1 < len(call); i += 2 {
		r.lines = append(r.lines, map[string]any{"message": map[string]any{"role": "assistant", "content": "", "tool_calls": []any{
			map[string]any{"id": fmt.Sprintf("call_%d", i/2+1), "function": map[string]any{"index": i / 2, "name": call[i], "arguments": json.RawMessage(call[i+1])}}}}, "done": false})
	}
	r.lines = append(r.lines, endLineOf("stop", 100, 20))
	return r
}

func endLineOf(reason string, prompt, wrote int) map[string]any {
	return map[string]any{"message": map[string]any{"role": "assistant", "content": ""}, "done": true, "done_reason": reason,
		"prompt_eval_count": prompt, "eval_count": wrote, "eval_duration": int64(wrote) * 1e7}
}

func newToolsOllama(t *testing.T) *toolsOllama {
	o := &toolsOllama{}
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.21"}`))
		case "/api/tags":
			w.Write([]byte(`{"models":[
				{"name":"tiny:4b","model":"tiny:4b","size":2500000000,"digest":"a","details":{"parameter_size":"4B"}},
				{"name":"eyes:12b","model":"eyes:12b","size":8000000000,"digest":"b","details":{"parameter_size":"12B"}},
				{"name":"small:8k","model":"small:8k","size":2500000000,"digest":"c","details":{"parameter_size":"4B"}},
				{"name":"plain:30b","model":"plain:30b","size":18000000000,"digest":"d","details":{"parameter_size":"30B"}}]}`))
		case "/api/show":
			var req struct{ Model string }
			json.NewDecoder(r.Body).Decode(&req)
			caps, ctx, thinking := `["completion","tools"]`, 131072, ""
			switch req.Model {
			case "eyes:12b":
				caps, thinking = `["completion","tools","thinking","vision"]`, `,"thinking":{"values":[false,"low","high"],"default":"low"}`
			case "small:8k":
				ctx = 8192
			case "plain:30b":
				caps = `["completion"]`
			}
			fmt.Fprintf(w, `{"capabilities":%s,"model_info":{"general.architecture":"x","x.context_length":%d}%s}`, caps, ctx, thinking)
		case "/api/ps":
			w.Write([]byte(`{"models":[]}`))
		case "/api/chat":
			var raw json.RawMessage
			json.NewDecoder(r.Body).Decode(&raw)
			var req map[string]any
			json.Unmarshal(raw, &req)
			if req == nil { // whoever asks was stopped before all of it was sent
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if req["stream"] == false {
				o.mu.Lock()
				o.quick = append(o.quick, req)
				said, looks := o.summary, o.looks
				o.mu.Unlock()
				if looks != nil {
					looks()
				}
				if said == "" {
					said = `{"searches": []}`
				}
				json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"role": "assistant", "content": said}, "done": true})
				return
			}
			o.mu.Lock()
			if said := lastOf(req); strings.HasPrefix(said, "You're going to try out a page that was made for someone.") { // what must be so (twins_try.go): answered beside the others
				o.promised = append(o.promised, said)
				first, then, _ := strings.Cut(o.promises, "\x00") // (what's behind it is for the next time)
				next := toolsSay(firstOf(first, "I can't say yet."))
				o.promises = firstOf(then, first)
				o.mu.Unlock()
				for _, l := range next.lines {
					json.NewEncoder(w).Encode(l)
				}
				return
			} else if strings.Contains(said, "You wrote checks for it, and ") && strings.Contains(said, " couldn't be run:\n\n1. ") {
				o.stuck = append(o.stuck, said)
				next := toolsSay(firstOf(o.again, "They're fine as they are."))
				o.mu.Unlock()
				for _, l := range next.lines {
					json.NewEncoder(w).Encode(l)
				}
				return
			}
			if said := lastOf(req); strings.Contains(said, "You wrote checks for it, and these came to nothing: ") { // smaller ones for them
				o.small = append(o.small, said)
				next := toolsSay(firstOf(o.less, "There's nothing smaller."))
				o.mu.Unlock()
				for _, l := range next.lines {
					json.NewEncoder(w).Encode(l)
				}
				return
			}
			o.bodies, o.asked = append(o.bodies, string(raw)), append(o.asked, req)
			next := toolsSay("ok")
			if len(o.replies) > 0 {
				next, o.replies = o.replies[0], o.replies[1:]
			} else if by := o.reply; by != nil {
				o.mu.Unlock()
				next = by(lastOf(req))
				o.mu.Lock()
			} else if by := o.answers; by != nil {
				o.mu.Unlock()
				next = toolsSay(firstOf(by(lastOf(req)), "ok"))
				o.mu.Lock()
			}
			o.mu.Unlock()
			if next.then != nil {
				next.then(req)
			}
			if next.err != "" {
				w.WriteHeader(max(next.status, 400))
				json.NewEncoder(w).Encode(map[string]string{"error": next.err})
				return
			}
			for i := 0; i < next.mulls && req["think"] != false && r.Context().Err() == nil; i++ {
				json.NewEncoder(w).Encode(map[string]any{"message": map[string]any{"role": "assistant", "content": "", "thinking": mullsOver(i)}, "done": false})
				if i%100 == 99 { // quick, but no quicker than somebody who listens over the network can say stop
					time.Sleep(5 * time.Millisecond)
				}
				w.(http.Flusher).Flush()
			}
			for i, l := range next.lines {
				if i > 0 && next.wait > 0 {
					select {
					case <-time.After(next.wait):
					case <-r.Context().Done():
						return
					}
				}
				if r.Context().Err() != nil {
					o.mu.Lock()
					o.left++
					o.mu.Unlock()
					return
				}
				json.NewEncoder(w).Encode(l)
				w.(http.Flusher).Flush()
			}
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(o.srv.Close)
	return o
}

// next sets the replies to come.
func (o *toolsOllama) next(r ...toolsReply) {
	o.mu.Lock()
	o.replies, o.bodies, o.asked, o.quick = r, nil, nil, nil
	o.mu.Unlock()
}

// got is the chat requests since next, and how many of its replies weren't asked for.
func (o *toolsOllama) got() ([]map[string]any, []string, int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.asked), slices.Clone(o.bodies), len(o.replies)
}

// toolsApp is an app on a 64 GB Mac with that Ollama, its home a made-up one, and a way to send a message and have
// the reply once it's saved.
func toolsApp(t *testing.T, o *toolsOllama) (*App, func(chatReq) (*Session, SessionMessage)) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	a := NewApp(t.TempDir(), 0, 0, o.srv.URL)
	a.sysMu.Lock()
	a.sys = SysInfo{OS: "macOS", OSVersion: "26.2", Chip: "Apple M4 Max", RAMGB: 64, Cores: 16}
	a.sysMu.Unlock()
	a.ollama.check()
	return a, func(req chatReq) (*Session, SessionMessage) {
		t.Helper()
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, err := a.sessions.Get(gen.sessionID)
		if err != nil {
			t.Fatal(err)
		}
		return s, s.Messages[len(s.Messages)-1]
	}
}

func chatFolderWith(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	for p, s := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func msgsOf(req map[string]any) []map[string]any {
	var out []map[string]any
	list, _ := req["messages"].([]any)
	for _, m := range list {
		out = append(out, m.(map[string]any))
	}
	return out
}

// A model in Ollama reads a file with its tools and answers from it. The requests go as Ollama's chat takes them, each
// begins with what the one before it held, and the reply is saved as an engine's is.
func TestAModelInOllamaUsesItsTools(t *testing.T) {
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	folder := chatFolderWith(t, map[string]string{"notes.txt": "Call the plumber on Friday.\nThe key is under the blue pot.\n"})
	o.next(callsTool("read_file", `{"path":"notes.txt"}`), toolsSay("It's under the blue pot."))
	sess, reply := send(chatReq{Message: "Where is the key?", Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true})
	reqs, bodies, left := o.got()
	if len(reqs) != 2 || left != 0 {
		t.Fatalf("%d requests, %d replies left", len(reqs), left)
	}
	first, second := reqs[0], reqs[1]
	opts, _ := first["options"].(map[string]any)
	if first["model"] != "tiny:4b" || first["shift"] != false || first["truncate"] != false || first["keep_alive"] != "15m" || opts["num_ctx"] != 131072.0 || opts["num_predict"].(float64) < 50000 {
		t.Errorf("the request: %v %v", first["model"], opts)
	}
	if _, told := first["think"]; told {
		t.Error("a model that can't think was told about thinking")
	}
	kit := kitOf(sess.Start)
	if want := mustJSON(kit.defs()); !strings.Contains(bodies[0], want) || !strings.Contains(bodies[1], want) || !kit.short || kit.set != toolSetVersion {
		t.Errorf("its tools aren't the chat's, set %d short %v", kit.set, kit.short)
	}
	for _, n := range []string{"ask_computer", "start_jobs", "job_results"} {
		if kit.has(n) {
			t.Errorf("it has %s, with no other computer there", n)
		}
	}
	m1, m2 := msgsOf(first), msgsOf(second)
	if len(m1) != 2 || m1[0]["role"] != "system" || !strings.Contains(m1[0]["content"].(string), "You are tiny:4b, running on this person's own computer") ||
		!strings.Contains(m1[0]["content"].(string), "![its name](picture)") || !strings.HasPrefix(m1[1]["content"].(string), "Where is the key?") {
		t.Fatalf("the first request's messages: %s", mustJSON(m1))
	}
	if len(m2) != 4 || mustJSON(m2[:2]) != mustJSON(m1) {
		t.Fatalf("the second request doesn't begin as the first did:\n%s\n%s", mustJSON(m1), mustJSON(m2))
	}
	if !strings.HasPrefix(bodies[1], strings.TrimSuffix(bodies[0][:strings.Index(bodies[0], `"messages":`)], "")) {
		t.Error("the bodies begin differently")
	}
	if got := mustJSON(m2[2]); got != `{"content":"","role":"assistant","tool_calls":[{"function":{"arguments":{"path":"notes.txt"},"index":0,"name":"read_file"},"id":"call_1"}]}` {
		t.Errorf("the call back to it: %s", got)
	}
	res, _ := m2[3]["content"].(string)
	if m2[3]["role"] != "tool" || m2[3]["tool_name"] != "read_file" || m2[3]["tool_call_id"] != "call_1" || !strings.Contains(res, "under the blue pot") {
		t.Errorf("the result back to it: %v", m2[3])
	}
	if reply.Content != "It's under the blue pot." || reply.Status != "" || !reply.Local || reply.Model != "tiny:4b" || len(reply.Rounds) != 1 ||
		len(reply.Rounds[0].Calls) != 1 || !strings.HasPrefix(reply.Rounds[0].Calls[0].Shown, "Read `notes.txt`") || reply.Tokens != 40 || reply.Note != "" {
		t.Errorf("the reply: %s", mustJSON(reply))
	}
	if sess.Start.Engine != "ollama:tiny:4b" || !sess.ToolsOn || sess.Messages[0].RoomLine == "" {
		t.Errorf("the chat: %s, %q", mustJSON(sess.Start), sess.Messages[0].RoomLine)
	}
	// The next message begins with all of it, so Ollama reads only what's new.
	o.next(toolsSay("Friday."))
	_, reply = send(chatReq{SessionID: sess.ID, Message: "And when is the plumber due?", Model: "tiny:4b", Here: true})
	reqs, _, _ = o.got()
	if m3 := msgsOf(reqs[0]); len(m3) != 6 || mustJSON(m3[:4]) != mustJSON(m2) || m3[4]["content"] != "It's under the blue pot." || reply.Content != "Friday." {
		t.Errorf("the next turn: %s", mustJSON(m3))
	}
	// The engines' lists don't know of it.
	if v := a.engines.Views(); len(v) != 0 {
		t.Errorf("it shows among the engines: %+v", v)
	}
	if h := a.engines.Holding(); len(h) != 0 || a.engines.AnyRunning() || len(a.engines.lentSpecs()) != 0 {
		t.Errorf("it counts as an engine that's up: %+v", h)
	}
	if a.perf.Get("tiny:4b").TokS != 100 {
		t.Errorf("its speed: %v", a.perf.Get("tiny:4b"))
	}
}

// A chat with its tools off sends what it always sent, whole requests alike: one that never had them, and one they
// were switched on in and off again. The words a new chat gets without them are held by the tests of Ollama's chats.
func TestAChatWithItsToolsOffSendsWhatItAlwaysSent(t *testing.T) {
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	if _, _, err := a.memory.Add("They keep bees.", "", true); err != nil {
		t.Fatal(err)
	}
	folder := chatFolderWith(t, map[string]string{"notes.txt": "bees"})
	noTimes := func(bodies []string) string { return noTimeLine(strings.Join(bodies, "\n")) }
	talk := func(during func(id string, turn int)) string {
		var all []string
		id := ""
		for turn, words := range []string{"Hello there", "Tell me about hives", "And about honey"} {
			if during != nil {
				during(id, turn)
			}
			o.next(toolsSay("Reply " + fmt.Sprint(turn)))
			sess, _ := send(chatReq{SessionID: id, Message: words, Model: "tiny:4b", Here: true, Folder: folder})
			id = sess.ID
			_, bodies, _ := o.got()
			if len(bodies) != 1 || strings.Contains(bodies[0], `"tools"`) {
				t.Fatalf("turn %d: %d requests: %s", turn, len(bodies), strings.Join(bodies, "\n"))
			}
			all = append(all, bodies...)
		}
		return noTimes(all)
	}
	never := talk(nil)
	mux := http.NewServeMux()
	a.chatRoutes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	set := func(id string, on bool) {
		t.Helper()
		if code, b := notesCall(t, srv, "PATCH", "/api/sessions/"+id, map[string]any{"tools_on": on}); code != 200 {
			t.Fatalf("the switch: %d %s", code, b)
		}
	}
	toggled := talk(func(id string, turn int) {
		if turn != 2 {
			return
		}
		set(id, true)
		set(id, false)
	})
	if toggled != never {
		t.Errorf("switched on and off without a message:\n%s\nwant\n%s", toggled, never)
	}
	// Used with its tools, and off again: its start is as it was, and what it did with them isn't sent.
	o.next(toolsSay("Reply 0"))
	sess, _ := send(chatReq{Message: "Hello there", Model: "tiny:4b", Here: true, Folder: folder})
	before := mustJSON(sess.Start)
	set(sess.ID, true)
	o.next(callsTool("list_files", `{}`), toolsSay("Reply 1"))
	sess, reply := send(chatReq{SessionID: sess.ID, Message: "Tell me about hives", Model: "tiny:4b", Here: true})
	if len(reply.Rounds) != 1 || !sess.Start.inOllama() {
		t.Fatalf("the tools weren't used: %s", mustJSON(reply))
	}
	set(sess.ID, false)
	sess, _ = a.sessions.Get(sess.ID)
	after := *sess.Start
	var was ChatStart
	json.Unmarshal([]byte(before), &was)
	after.ToolsSince = was.ToolsSince
	if mustJSON(&after) != before {
		t.Errorf("its start: %s\nwant %s", mustJSON(&after), before)
	}
	o.next(toolsSay("Reply 2"))
	send(chatReq{SessionID: sess.ID, Message: "And about honey", Model: "tiny:4b", Here: true})
	_, bodies, _ := o.got()
	want := strings.Split(never, "\n")
	if got := noTimes(bodies); got != want[2] {
		t.Errorf("after they were used:\n%s\nwant\n%s", got, want[2])
	}
}
