package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Thinking that ends in writing (think_enough.go), against a stand-in that thinks on and on unless it's told not to.

// mullsOver is piece i of such thinking: how it begins, and then a token of three letters each.
func mullsOver(i int) string {
	if i == 0 {
		return "Plan: a fox in the snow. "
	}
	return fmt.Sprintf("%02d ", i*7%97)
}

const onAndOn = 40000 // pieces: far past any limit, but it ends

// mulls is a reply that thinks on and on, and then gives r.
func mulls(r toolsReply) toolsReply {
	r.mulls = onAndOn
	return r
}

// whenKept waits till a reply is over and in its chat. (waitSaved reads every piece as it comes, and a stand-in that
// thinks as fast as it can may outrun it.)
func whenKept(t *testing.T, a *App, gen *generation) (*Session, SessionMessage) {
	t.Helper()
	for end := time.Now().Add(90 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		gen.mu.Lock()
		over := gen.final != nil && gen.kept
		gen.mu.Unlock()
		if over {
			s, err := a.sessions.Get(gen.sessionID)
			if err != nil {
				t.Fatal(err)
			}
			return s, s.Messages[len(s.Messages)-1]
		}
	}
	t.Fatal("the reply was never over")
	return nil, SessionMessage{}
}

// sayAndKeep sends a message and gives its reply once it's kept.
func sayAndKeep(t *testing.T, a *App, req chatReq) (*Session, SessionMessage) {
	t.Helper()
	gen, err := a.gens.Start(req)
	if err != nil {
		t.Fatal(err)
	}
	return whenKept(t, a, gen)
}

func toldToThink(reqs []map[string]any) string {
	var out []string
	for _, r := range reqs {
		out = append(out, fmt.Sprint(r["think"]))
	}
	return strings.Join(out, " ")
}

// thoughtUntil waits till a reply has thought so many pieces.
func thoughtUntil(t *testing.T, gen *generation, pieces int) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if _, th, _ := gen.Snapshot(); len(th) > 3*pieces {
			return
		}
	}
	t.Fatal("it never thought that much")
}

// Without tools: nobody picked a level, so the thinking ends at the limit, and the same model in the same window goes on
// without, with all it had thought after the message. Nothing of it is lost, its tokens count, and the next message is
// sent as it always was.
func TestThinkingEndsInWriting(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	o.next(mulls(toolsSay("Much later.")), toolsSay("A fox in the snow."))
	sess, reply := sayAndKeep(t, a, chatReq{Message: "Write about a fox", Model: "eyes:12b", Here: true})
	reqs, _, _ := o.got()
	if len(reqs) != 2 || toldToThink(reqs) != "<nil> false" || reply.Content != "A fox in the snow." || reply.Status != "" {
		t.Fatalf("%d requests, think %s, %q", len(reqs), toldToThink(reqs), reply.Content)
	}
	if len(reply.Rounds) != 1 || reply.Thinking != "" {
		t.Fatalf("%d rounds, then %d letters of thinking", len(reply.Rounds), len(reply.Thinking))
	}
	r := reply.Rounds[0]
	if n := len(r.Thinking) / 3; n < thinkMost || n > thinkMost+400 || !strings.HasPrefix(r.Thinking, "Plan: a fox in the snow. ") || !strings.HasPrefix(r.PickUp, enoughMark+". Go on") {
		t.Errorf("what it had thought: %d tokens, %.80q, then %.120q", n, r.Thinking, r.PickUp)
	}
	last := lastOf(reqs[1])
	if !strings.HasPrefix(last, "Write about a fox") || !strings.Contains(last, strings.TrimSpace(r.Thinking)) || strings.Contains(last, "tool call") {
		t.Errorf("what it went on from: %.200q", last)
	}
	if w, x := reqs[0]["options"].(map[string]any)["num_ctx"], reqs[1]["options"].(map[string]any)["num_ctx"]; w != x || reqs[0]["model"] != reqs[1]["model"] {
		t.Errorf("another window would load the model anew: %v, then %v", w, x)
	}
	if reply.Tokens < thinkMost-100 || reply.Tokens > thinkMost+500 {
		t.Errorf("%d tokens", reply.Tokens)
	}
	o.next(toolsSay("Yes."))
	sayAndKeep(t, a, chatReq{SessionID: sess.ID, Message: "A red one?", Model: "eyes:12b", Here: true})
	reqs, bodies, _ := o.got()
	if m := msgsOf(reqs[0]); len(m) != 3 && len(m) != 4 || m[len(m)-2]["content"] != "A fox in the snow." || strings.Contains(bodies[0], "enough thinking") || strings.Contains(bodies[0], "Plan: a fox") {
		t.Errorf("the next message: %s", shortened1500(bodies[0]))
	}

	// The longest reply set in Settings holds for both together.
	a.updateConfig(func(c *Config) { c.ReplyMax = 8192 })
	o.next(mulls(toolsSay("Much later.")), toolsSay("Short."))
	_, reply = sayAndKeep(t, a, chatReq{Message: "Write about a fox", Model: "eyes:12b", Here: true})
	reqs, _, _ = o.got()
	if n := optNum(reqs[1], "num_predict"); reply.Content != "Short." || n < 8192-thinkMost-400 || n > 8192-thinkMost+100 {
		t.Errorf("after 8K at most: %v left, %q", n, reply.Content)
	}
}

// An ordinary thought stays whole, and so does all of it at a level the person picked, or where the model can't be told.
func TestShortOrPickedThinkingIsLeftAlone(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	short := toolsSay("A fox.")
	short.mulls = thinkMost - 300
	long := toolsSay("A fox.")
	long.mulls = 2 * thinkMost
	for _, tools := range []bool{false, true} {
		for level, r := range map[string]toolsReply{"": short, "high": long, "on": long} {
			o.next(r, toolsSay("Cut off."))
			_, reply := sayAndKeep(t, a, chatReq{Message: "Write about a fox", Model: "eyes:12b", Here: true, ToolsOn: tools, Thinking: level})
			reqs, _, _ := o.got()
			if len(reqs) != 1 || reply.Content != "A fox." || len(reply.Rounds) != 0 || len(reply.Thinking)/3 < r.mulls-1 {
				t.Errorf("thinking %q, tools %v: %d requests, %q, %d rounds, %d tokens of thinking", level, tools, len(reqs), reply.Content, len(reply.Rounds), len(reply.Thinking)/3)
			}
		}
	}
}

// With tools each step has a limit of its own: the first goes on with its call, and the one after the call thinks again.
// A later message is sent the lines, not that thinking.
func TestThinkingEndsInACall(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	folder := chatFolderWith(t, nil)
	never := toolsSay("Much later.")
	o.next(mulls(never), callsTool("write_file", `{"path":"fox.txt","content":"A fox in the snow."}`), mulls(never), toolsSay("It's in fox.txt."))
	sess, reply := sayAndKeep(t, a, chatReq{Message: "Write about a fox in fox.txt", Model: "eyes:12b", Here: true, Folder: folder, ToolsOn: true})
	reqs, _, _ := o.got()
	if toldToThink(reqs) != "<nil> false <nil> false" || reply.Content != "It's in fox.txt." || reply.Status != "" {
		t.Fatalf("think %s, %q, %s", toldToThink(reqs), reply.Content, reply.Note)
	}
	if b, _ := os.ReadFile(filepath.Join(folder, "fox.txt")); string(b) != "A fox in the snow." {
		t.Errorf("the file: %q", b)
	}
	if len(reply.Rounds) != 3 || !strings.HasPrefix(reply.Rounds[0].PickUp, enoughMark) || len(reply.Rounds[1].Calls) != 1 || !strings.HasPrefix(reply.Rounds[2].PickUp, enoughMark) {
		t.Fatalf("its steps: %s", shortened1500(mustJSON(reply.Rounds)))
	}
	m := msgsOf(reqs[1])
	if last := m[len(m)-1]; last["role"] != "user" || !strings.Contains(last["content"].(string), strings.TrimSpace(reply.Rounds[0].Thinking)) || !strings.Contains(last["content"].(string), "make your next tool call") {
		t.Errorf("what it went on from: %s", shortened1500(mustJSON(last)))
	}
	for i, r := range reqs {
		if r["options"].(map[string]any)["num_ctx"] != reqs[0]["options"].(map[string]any)["num_ctx"] {
			t.Errorf("request %d has another window", i+1)
		}
	}
	if want := 2*thinkMost - 100; reply.Tokens < want || reply.Tokens > want+800 || reply.TokPerSec <= 0 {
		t.Errorf("%d tokens, %v a second", reply.Tokens, reply.TokPerSec)
	}
	o.next(toolsSay("Yes."))
	sayAndKeep(t, a, chatReq{SessionID: sess.ID, Message: "Is it red?", Model: "eyes:12b", Here: true})
	_, bodies, _ := o.got()
	if strings.Count(bodies[0], "enough thinking for this step") != 2 || strings.Contains(bodies[0], "Plan: a fox") || strings.Contains(bodies[0], "What you had thought:") {
		t.Errorf("the next message: %s", shortened1500(bodies[0]))
	}
}

// What a step has room for after thinking that was ended goes by what Ollama had counted of the chat, and by what came and went
// since. By Chimera's own count, which is a rough one, files were cut off that would have fitted.
func TestTheRoomAfterAnEndedThought(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	var rows strings.Builder
	for i := range 20000 {
		fmt.Fprintf(&rows, "%d,%d,%d\n", i, i*7919%10007, i*104729%99991)
	}
	folder := chatFolderWith(t, map[string]string{"rows.csv": rows.String()})
	const wrote = 20
	reads := func(from, counted int) toolsReply {
		r := callsTool("read_file", fmt.Sprintf(`{"path":"rows.csv","start_line":%d,"max_lines":2000}`, from))
		r.lines[len(r.lines)-1] = endLineOf("stop", counted, wrote)
		return r
	}
	thinks, done := mulls(toolsSay("Much later.")), toolsSay("It's all figures.")
	var many []toolsReply // by Chimera's own count they fill the window twice
	for i := range 16 {
		many = append(many, reads(1+i*1000, 9000+i*4500))
	}
	refused := toolsReply{status: 400, err: "the request exceeds the available context size, try increasing it"}
	for name, c := range map[string]struct {
		next    []toolsReply
		counted int // what Ollama counted for the last request that it gave a count for
	}{
		"after a file":                  {[]toolsReply{reads(1, 9000), reads(2001, 15000), thinks, done}, 15000},
		"after two thoughts":            {[]toolsReply{reads(1, 9000), thinks, reads(2001, 15000), thinks, done}, 15000},
		"after many files":              {append(many, thinks, done), 76500},
		"after room was made":           {[]toolsReply{reads(1, 120000), refused, thinks, done}, 120000},
		"after a call that wasn't read": {[]toolsReply{reads(1, 9000), {status: 500, err: "error parsing tool call: raw='{', err=unexpected end of JSON input"}, thinks, done}, 9000},
		"after it was asked to end":     {[]toolsReply{reads(1, 9000), reads(1, 10000), reads(1, 11000), reads(1, 12000), thinks, done}, 12000},
	} {
		o.next(c.next...)
		_, reply := sayAndKeep(t, a, chatReq{Message: "What's in rows.csv?", Model: "eyes:12b", Here: true, Folder: folder, ToolsOn: true})
		reqs, _, left := o.got()
		if left != 0 || reply.Content != "It's all figures." || reply.Status != "" || strings.Contains(reply.Note, "never answered") {
			t.Errorf("%s: %d replies left, %q, note %q", name, left, reply.Content, reply.Note)
			continue
		}
		last, sent := reqs[len(reqs)-1], msgsOf(reqs[len(reqs)-1])
		want := int(optNum(last, "num_ctx")) - 512 - c.counted - wrote
		for i := len(sent) - 1; sent[i]["role"] != "assistant"; i-- { // what came after that request, as it was sent
			if want -= estimateTokens(sent[i]["content"].(string)); sent[i]["role"] == "tool" {
				want -= 16
			}
		}
		if got := int(optNum(last, "num_predict")); got != want {
			t.Errorf("%s: room for %d tokens, not %d", name, got, want)
		}
		if thought := reply.Rounds[len(reply.Rounds)-1].Thinking; !strings.Contains(lastOf(last), strings.TrimSpace(thought)) {
			t.Errorf("%s: what it had thought didn't go along whole", name)
		}
		for i, r := range c.next {
			if r.err == refused.err && optNum(reqs[i+1], "num_predict") < optNum(reqs[i], "num_predict")+1000 {
				t.Errorf("%s: room for %v tokens before, and %v after", name, optNum(reqs[i], "num_predict"), optNum(reqs[i+1], "num_predict"))
			}
		}
	}
}

// The first step in an open program, where two minutes of planning showed nothing, is held to it too.
func TestThinkingEndsInBlender(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	openBlender(t, a, "window")
	person(t, a, yesFor("chat"))
	o.next(mulls(toolsSay("Much later.")), callsTool("execute_blender_code", mustJSON(map[string]string{"code": "import bpy\nadd(\"Table\")"})), toolsSay("The table stands."))
	_, reply := sayAndKeep(t, a, chatReq{Message: "Build a table.", Model: "eyes:12b", Here: true, WorkIn: []string{"blender"}})
	reqs, _, _ := o.got()
	if toldToThink(reqs) != "<nil> false <nil>" || reply.Content != "The table stands." || len(reply.Rounds) != 2 || len(reply.Rounds[1].Calls) != 1 {
		t.Fatalf("think %s, %q, %s", toldToThink(reqs), reply.Content, shortened1500(mustJSON(reply.Rounds)))
	}
}

// Answer now ends it at once, at a level the person picked as well, and the page knows when it can.
func TestAnswerNow(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	mux := http.NewServeMux()
	a.thinkRoutes(mux)
	press := func(id string) (int, string) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/chat/"+id+"/answer-now", nil))
		return w.Code, w.Body.String()
	}
	for _, tools := range []bool{false, true} {
		slow := toolsSay("A fox.")
		slow.then = func(map[string]any) { time.Sleep(300 * time.Millisecond) }
		o.next(mulls(toolsSay("Much later.")), slow)
		gen, err := a.gens.Start(chatReq{Message: "Write about a fox", Model: "eyes:12b", Here: true, ToolsOn: tools, Thinking: "high"})
		if err != nil {
			t.Fatal(err)
		}
		thoughtUntil(t, gen, thinkMost+500) // past the limit: it's theirs to end
		past, ch := gen.Subscribe()
		gen.Unsubscribe(ch)
		if i := slices.IndexFunc(past, func(ev genEvent) bool { return ev.Type == "status" }); i < 0 || past[i].Reason != "Thinking…" || !past[i].CanAnswer {
			t.Errorf("tools %v: a window that opens the chat now is told %s", tools, shortened1500(mustJSON(past)))
		}
		if code, said := press(gen.id); code != 200 {
			t.Fatalf("tools %v: %d %s", tools, code, said)
		}
		_, reply := whenKept(t, a, gen)
		reqs, _, _ := o.got()
		if toldToThink(reqs) != "high false" || reply.Content != "A fox." || len(reply.Rounds) != 1 || !strings.HasPrefix(reply.Rounds[0].PickUp, enoughMark+", and the person") || len(reply.Rounds[0].Thinking) < 3*thinkMost {
			t.Errorf("tools %v: think %s, %q, %s", tools, toldToThink(reqs), reply.Content, shortened1500(mustJSON(reply.Rounds)))
		}
		if past, _ = gen.Subscribe(); slices.ContainsFunc(past, func(ev genEvent) bool { return ev.CanAnswer }) {
			t.Errorf("tools %v: it can still be pressed after the end", tools)
		}
	}
	if code, said := press("gone"); code != 409 || !strings.Contains(said, "already finished") {
		t.Errorf("a reply that's over: %d %s", code, said)
	}
}

// Stop works while it thinks, and as it goes on from there: what it had thought is kept.
func TestStopAsThinkingEnds(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	for _, tools := range []bool{false, true} {
		waits := toolsSay("A fox.")
		waits.lines = append([]map[string]any{{"message": map[string]any{"role": "assistant", "content": ""}, "done": false}}, waits.lines...)
		waits.wait = 20 * time.Second
		o.next(mulls(toolsSay("Much later.")), waits)
		gen, err := a.gens.Start(chatReq{Message: "Write about a fox", Model: "eyes:12b", Here: true, ToolsOn: tools})
		if err != nil {
			t.Fatal(err)
		}
		for end := time.Now().Add(20 * time.Second); len(gen.Rounds()) == 0 && time.Now().Before(end); time.Sleep(time.Millisecond) {
		}
		at := time.Now()
		a.gens.Cancel(gen.id)
		if _, m := whenKept(t, a, gen); time.Since(at) > 5*time.Second || m.Status != "cancelled" || m.Content != "" || len(m.Rounds) != 1 || len(m.Rounds[0].Thinking)/3 < thinkMost || m.Tokens < thinkMost-100 {
			t.Errorf("tools %v: %s after Stop, %q, %d tokens, %s", tools, time.Since(at), m.Status, m.Tokens, shortened1500(mustJSON(m.Rounds)))
		}

		o.next(mulls(toolsSay("Much later.")), toolsSay("Cut off."))
		if gen, err = a.gens.Start(chatReq{Message: "Write about a fox", Model: "eyes:12b", Here: true, ToolsOn: tools, Thinking: "high"}); err != nil {
			t.Fatal(err)
		}
		thoughtUntil(t, gen, 50)
		a.gens.Cancel(gen.id)
		if _, m := whenKept(t, a, gen); m.Status != "cancelled" || len(m.Rounds) != 0 || !strings.HasPrefix(m.Thinking, "Plan: a fox") {
			t.Errorf("tools %v: stopped as it thought: %q, %d rounds", tools, m.Status, len(m.Rounds))
		}
	}
}

// A reply that was stopped right after its thinking was ended leaves no line behind that has the model answer it: it went with the
// next message, and with every one after. What it did before that is sent as ever.
func TestAStoppedThoughtAsksForNothing(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	folder := chatFolderWith(t, map[string]string{"fox.txt": "Foxes are red.\n"})
	waits := toolsSay("A fox.")
	waits.lines = append([]map[string]any{{"message": map[string]any{"role": "assistant", "content": ""}, "done": false}}, waits.lines...)
	waits.wait = 20 * time.Second
	for _, reads := range []bool{false, true} {
		ends := 1
		if reads {
			ends = 2
			o.next(callsTool("read_file", `{"path":"fox.txt"}`), mulls(toolsSay("Much later.")), waits)
		} else {
			o.next(mulls(toolsSay("Much later.")), waits)
		}
		gen, err := a.gens.Start(chatReq{Message: "Write about a fox", Model: "eyes:12b", Here: true, ToolsOn: true, Folder: folder})
		if err != nil {
			t.Fatal(err)
		}
		for end := time.Now().Add(20 * time.Second); len(gen.Rounds()) < ends && time.Now().Before(end); time.Sleep(time.Millisecond) {
		}
		a.gens.Cancel(gen.id)
		sess, m := whenKept(t, a, gen)
		if m.Status != "cancelled" || m.Content != "" || len(m.Rounds) != ends || !strings.HasPrefix(m.Rounds[ends-1].PickUp, enoughMark) {
			t.Fatalf("after Stop: %s, %q, %s", m.Status, m.Content, shortened1500(mustJSON(m.Rounds)))
		}
		o.got()
		o.next(toolsSay("Yes."))
		sayAndKeep(t, a, chatReq{SessionID: sess.ID, Message: "Is it red?", Model: "eyes:12b", Here: true})
		reqs, bodies, _ := o.got()
		if strings.Contains(bodies[0], "enough thinking") || strings.Contains(bodies[0], "Plan: a fox") {
			t.Errorf("reads %v: the next message: %s", reads, shortened1500(bodies[0]))
		}
		if m := msgsOf(reqs[0]); reads != strings.Contains(bodies[0], "Foxes are red.") || !reads && m[len(m)-2]["role"] != "user" {
			t.Errorf("reads %v: what it did before: %s", reads, shortened1500(bodies[0]))
		}
	}
}

// With a Longest reply set the thinking counts too, and at a level of theirs it may have taken nearly all of that before the person
// asks for the answer. It comes all the same: with tools the reply had ended there, without one and without a word.
func TestAnswerNowNearTheLongestReply(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	a.updateConfig(func(c *Config) { c.ReplyMax = 8192 })
	for _, tools := range []bool{false, true} {
		o.next(mulls(toolsSay("Much later.")), toolsSay("A fox."))
		gen, err := a.gens.Start(chatReq{Message: "Write about a fox", Model: "eyes:12b", Here: true, ToolsOn: tools, Thinking: "high"})
		if err != nil {
			t.Fatal(err)
		}
		thoughtUntil(t, gen, 7600)
		if err := a.gens.AnswerNow(gen.id); err != nil {
			t.Fatal(err)
		}
		_, reply := whenKept(t, a, gen)
		reqs, _, _ := o.got()
		if len(reqs) != 2 || reply.Content != "A fox." || optNum(reqs[1], "num_predict") != answerLeast {
			t.Fatalf("tools %v: %d requests, %q, note %q", tools, len(reqs), reply.Content, reply.Note)
		}
		if last := lastOf(reqs[1]); !strings.Contains(last, "again: write your answer, whole.") {
			t.Errorf("tools %v: it's asked for more than an answer: %.300q", tools, last)
		}
	}
}

// Another computer's model ends its thinking there as here, and goes on on the same computer.
func TestThinkingEndsOnAnotherComputer(t *testing.T) {
	o := newToolsOllama(t)
	hub := helperTestHub(t)
	srv := httptest.NewServer(hub.routes())
	defer srv.Close()
	me := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	me.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = srv.URL, "tok-a", "Studio", "Sam" })
	lend, _ := toolsApp(t, o)
	lend.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceName, c.Owner = srv.URL, "tok-w", "Laptop", "Sam"
		c.Unshared = []string{"plain:30b", "tiny:4b", "small:8k"} // what's left thinks
	})
	hub.mu.Lock()
	hub.st.Devices["a"] = &hubDevice{ID: "a", Name: "Studio", Owner: "Sam", Token: "tok-a", online: true, lastSeen: time.Now()}
	hub.st.Devices["w"] = &hubDevice{ID: "w", Name: "Laptop", Owner: "Sam", Token: "tok-w", lastSeen: time.Now()}
	hub.tokens["tok-a"], hub.tokens["tok-w"] = "a", "w"
	hub.mu.Unlock()
	go lend.node.membershipLoop()
	go me.node.membershipLoop()
	t.Cleanup(func() {
		lend.quitOnce.Do(func() { close(lend.quit) })
		me.quitOnce.Do(func() { close(me.quit) })
	})
	if err := lend.node.Connect(); err != nil {
		t.Fatal(err)
	}
	defer lend.node.Disconnect("now")
	for end := time.Now().Add(15 * time.Second); !me.canStopThinking("eyes:12b", "w", false); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the asking computer never heard what the other one can do")
		}
	}
	for _, target := range []string{"w", ""} { // picked there, and Best available
		model := map[bool]string{true: "eyes:12b", false: ""}[target != ""]
		o.next(mulls(toolsSay("Much later.")), toolsSay("A fox in the snow."))
		gen, err := me.gens.Start(chatReq{Message: "Write about a fox", Model: model, Target: target})
		if err != nil {
			t.Fatal(err)
		}
		_, reply := whenKept(t, me, gen)
		reqs, _, _ := o.got()
		if toldToThink(reqs) != "<nil> false" || reply.Content != "A fox in the snow." || reply.Device != "Laptop" || len(reply.Rounds) != 1 || reply.Tokens < thinkMost-100 {
			t.Errorf("target %q: think %s, %q on %s, %d tokens, %s", target, toldToThink(reqs), reply.Content, reply.Device, reply.Tokens, firstOf(reply.Note, reply.Error))
			continue
		}
		if !strings.Contains(lastOf(reqs[1]), "Plan: a fox in the snow.") || reqs[0]["options"].(map[string]any)["num_ctx"] != reqs[1]["options"].(map[string]any)["num_ctx"] {
			t.Errorf("target %q: what it went on from: %.200q", target, lastOf(reqs[1]))
		}
	}
	// The answer after a thought that was ended is asked of the same computer. When that can't any more, whoever else can goes on.
	o.next(mulls(toolsSay("Much later.")), toolsReply{status: 500, err: "it went away"}, toolsSay("A fox after all."))
	gen, err := me.gens.Start(chatReq{Message: "Write about a fox"})
	if err != nil {
		t.Fatal(err)
	}
	if _, reply := whenKept(t, me, gen); reply.Content != "A fox after all." || reply.Error != "" {
		t.Errorf("%q, %q", reply.Content, reply.Error)
	}
}

// A message that named no computer goes on, once its thinking was ended, on the one that had begun it. When that one's own person has
// asked for another model meanwhile, it isn't bound to it: whoever else can writes the answer. With nobody else there it waits till
// that one is free, as any message does.
func TestTheSecondHalfOfAMessageIsntBoundToABusyComputer(t *testing.T) {
	look, most, on := queueLook, queueMost, yoursMovesOn
	t.Cleanup(func() { queueLook, queueMost, yoursMovesOn = look, most, on })
	queueLook, queueMost, yoursMovesOn = 20*time.Millisecond, 300*time.Millisecond, 100*time.Millisecond
	for _, other := range []bool{true, false} {
		t.Run(fmt.Sprint("another computer: ", other), func(t *testing.T) {
			hub, over := helperTestHub(t), make(chan struct{})
			hub.stop = make(chan struct{})
			srv := httptest.NewServer(hub.routes())
			go func() { defer close(over); hub.monitor() }()
			t.Cleanup(func() { close(hub.stop); <-over; srv.CloseClientConnections(); srv.Close() })
			joins := func(name string, a *App) *App {
				id := strings.ToLower(name)
				a.updateConfig(func(c *Config) {
					c.HubAddress, c.Token, c.DeviceID, c.DeviceName, c.Owner, c.AutoHelp = srv.URL, "tok-"+id, id, name, "Sam", false
					c.Unshared = []string{"plain:30b", "tiny:4b", "small:8k"} // what's left thinks
				})
				hub.mu.Lock()
				hub.st.Devices[id], hub.tokens["tok-"+id] = &hubDevice{ID: id, Name: name, Owner: "Sam", Token: "tok-" + id, lastSeen: time.Now()}, id
				hub.mu.Unlock()
				go a.node.membershipLoop()
				t.Cleanup(func() { a.node.Disconnect("now"); a.quitOnce.Do(func() { close(a.quit) }) })
				return a
			}
			lo, ao := newToolsOllama(t), newToolsOllama(t)
			l, _ := toolsApp(t, lo)
			x, _ := toolsApp(t, ao)
			me, laptop := joins("Studio", NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")), joins("Laptop", l)
			if err := laptop.node.Connect(); err != nil {
				t.Fatal(err)
			}
			hereUntil(t, "Studio knows Laptop", func() bool { signal1(me.node.beatNow); return me.canStopThinking("eyes:12b", "laptop", false) })
			theirs := make(chan *queuedAsk, 1)
			thinks := mulls(toolsSay("Much later."))
			thinks.then = func(map[string]any) { // as it thinks, Laptop's person asks for another model
				theirs <- laptop.ollama.queue.begin(context.Background(), nil, "plain:30b", map[string]any{"num_ctx": 32768})
				if other {
					if err := joins("Attic", x).node.Connect(); err != nil {
						t.Error(err)
					}
				}
			}
			lo.next(thinks, toolsSay("A fox in the snow."))
			ao.next(toolsSay("A fox after all."))
			gen, err := me.gens.Start(chatReq{Message: "Write about a fox"})
			if err != nil {
				t.Fatal(err)
			}
			want := "A fox after all."
			if !other {
				want = "A fox in the snow."
				ask := <-theirs
				time.Sleep(10 * queueMost)
				laptop.ollama.queue.over(context.Background(), ask, 0)
			}
			if _, reply := whenKept(t, me, gen); reply.Content != want {
				t.Errorf("%q, %q", reply.Content, reply.Error)
			}
		})
	}
}

// The clock: 45 seconds count once it has thought for more than a few hundred tokens, so a slow computer's ordinary
// thought isn't cut, and only while it thinks. Nobody can throw away a call that's being written, nor an answer.
func TestTheClockOnThinking(t *testing.T) {
	watch := func(limited, tools bool) (*thinkWatch, *bool) {
		w, ended := &thinkWatch{limited: limited}, false
		w.begin(func() { ended = true }, tools)
		w.heard("Plan: ", "")
		w.since = w.since.Add(-thinkLong - time.Second)
		return w, &ended
	}
	few, more := strings.Repeat("ab ", thinkFew-100), strings.Repeat("cd ", 150)
	w, ended := watch(true, true)
	if w.heard(few, ""); *ended {
		t.Error("a slow computer's ordinary thought was cut")
	}
	if w.heard(more, ""); !*ended {
		t.Error("45 seconds went by, and it thinks on")
	}
	w, ended = watch(false, true)
	if w.heard(few+more, ""); *ended {
		t.Error("cut at a level the person picked")
	}
	w.last = w.last.Add(-thinkPause - time.Second) // nothing for a while: it writes a call
	if err := w.answerNow(); err == nil || *ended {
		t.Errorf("a call being written was thrown away: %v", err)
	}
	w, ended = watch(true, false)
	w.heard("", "A fox")
	if w.heard(few+more, ""); *ended || w.answerNow() == nil || w.can() {
		t.Error("an answer that has begun was cut")
	}
	w, ended = watch(true, true)
	w.called()
	if w.heard(few+more, ""); *ended || w.answerNow() == nil {
		t.Error("cut after its call")
	}
	w, ended = watch(true, true)
	if w.answerNow() != nil || !*ended {
		t.Error("Answer now didn't end it")
	}
	w.begin(nil, true) // one that has to think on
	if w.heard(few+more, ""); w.can() || w.answerNow() == nil {
		t.Error("a model that can't be told")
	}
	var none *thinkWatch
	none.begin(nil, true)
	none.heard("a", "b")
	none.called()
	none.over()
	if cut, _ := none.ended(); cut || none.can() || none.answerNow() == nil {
		t.Error("no watch at all")
	}
}

// Whoever leads a run says how much its steps think, and an engine isn't watched.
func TestWhoseThinkingIsWatched(t *testing.T) {
	for name, c := range map[string]struct {
		gen     *generation
		req     chatReq
		watched bool
		limited bool
	}{
		"a message":           {gen: &generation{}, watched: true, limited: true},
		"a level picked":      {gen: &generation{}, req: chatReq{Thinking: "low"}, watched: true},
		"on, picked":          {gen: &generation{}, req: chatReq{Thinking: "on"}, watched: true},
		"a run's step":        {gen: &generation{led: true}},
		"Hydra's own prompt":  {gen: &generation{}, req: chatReq{plain: true}},
		"edits to the page":   {gen: &generation{edit: &pageEditJob{}}},
		"a step you go on in": {gen: &generation{run: "r"}, watched: true, limited: true},
	} {
		c.gen.thinksHere(c.req)
		if (c.gen.thinks != nil) != c.watched || c.watched && c.gen.thinks.limited != c.limited {
			t.Errorf("%s: %+v", name, c.gen.thinks)
		}
	}
	w := &thinkWatch{}
	m := EngineSpec{Ollama: &ollamaChatRun{Model: "eyes:12b", Thinks: true, Levels: []string{"off", "low", "high"}}}
	always := EngineSpec{Ollama: &ollamaChatRun{Model: "always:4b", Thinks: true, Levels: []string{"on"}}}
	if m.watched(w, "", 20000).Ollama.Watch != w || m.Ollama.Watch != nil || m.watched(w, "off", 20000).Ollama.Watch != nil ||
		m.watched(w, "", thinkLeast-1).Ollama.Watch != nil || always.watched(w, "", 20000).Ollama.Watch != nil || (EngineSpec{}).watched(w, "", 20000).Ollama != nil {
		t.Error("the wrong requests are watched")
	}
}

// When room is short, a step's line goes without the thinking behind it, as a later message gets it. Other lines stay.
func TestEnoughLineAlone(t *testing.T) {
	line := enoughLine("Plan: a fox.\n```js\nlet a = 1;\n```", true, false, 100)
	if !strings.Contains(line, "````\nPlan: a fox.") || !strings.HasSuffix(line, "\n````") {
		t.Errorf("the line: %s", line)
	}
	small := compactRound(ToolRound{Thinking: "Plan: a fox.", PickUp: line}, false)
	if small.PickUp != enoughAlone(line) || strings.Contains(small.PickUp, "Plan") || !strings.HasSuffix(small.PickUp, "still to be written.]") {
		t.Errorf("made smaller: %s", small.PickUp)
	}
	for _, other := range []string{pickUpLine("So far: a fox."), carryOnLine("Plan: a fox."), lastWordLine(9, false), ""} {
		if enoughAlone(other) != other {
			t.Errorf("another line lost its end: %s", other)
		}
	}
}

// The page (testdata/web_think_enough_test.js): how long it thinks and Answer now on the status line, auto until you
// pick a level, and what a step says that was ended.
func TestThePageOnThinking(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("needs Node")
	}
	out, err := exec.Command(node, "testdata/web_think_enough_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
