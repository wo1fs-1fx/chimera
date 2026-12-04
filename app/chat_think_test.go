package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// thinkOllama is a stand-in Ollama that keeps every streamed chat request whole, with
// two models that think (qwen3:14b, and gpt-oss:20b by level), one that doesn't and
// refuses to be told about thinking (llama3.1:8b, as Ollama does), and one with an 8K
// window (small:4b).
type thinkOllama struct {
	srv *httptest.Server
	mu  sync.Mutex
	got []map[string]any
	// the next reply
	content, thinking, reason string
	evals                     int
}

func newThinkOllama(t *testing.T) *thinkOllama {
	o := &thinkOllama{content: "ok", evals: 3}
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.1"}`))
		case "/api/tags":
			w.Write([]byte(`{"models":[
				{"name":"qwen3:14b","model":"qwen3:14b","size":9000000000,"digest":"a","details":{"parameter_size":"14.8B"}},
				{"name":"llama3.1:8b","model":"llama3.1:8b","size":5000000000,"digest":"b","details":{"parameter_size":"8B"}},
				{"name":"gpt-oss:20b","model":"gpt-oss:20b","size":13000000000,"digest":"c","details":{"parameter_size":"20.9B"}},
				{"name":"small:4b","model":"small:4b","size":2500000000,"digest":"d","details":{"parameter_size":"4B"}}]}`))
		case "/api/show":
			var req struct {
				Model string `json:"model"`
			}
			json.NewDecoder(r.Body).Decode(&req)
			caps, ctx := `["completion","tools","thinking"]`, 40960
			switch req.Model {
			case "llama3.1:8b":
				caps = `["completion","tools"]`
			case "small:4b":
				ctx = 8192
			}
			fmt.Fprintf(w, `{"capabilities":%s,"model_info":{"general.architecture":"x","x.context_length":%d}}`, caps, ctx)
		case "/api/ps":
			w.Write([]byte(`{"models":[]}`))
		case "/api/chat":
			var req map[string]any
			json.NewDecoder(r.Body).Decode(&req)
			o.mu.Lock()
			o.got = append(o.got, req)
			content, thinking, reason, n := o.content, o.thinking, o.reason, o.evals
			o.mu.Unlock()
			if _, told := req["think"]; told && req["model"] == "llama3.1:8b" {
				w.WriteHeader(400)
				w.Write([]byte(`{"error":"\"llama3.1:8b\" does not support thinking"}`))
				return
			}
			if req["stream"] == false {
				json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"role": "assistant", "content": "{}"}, "done": true})
				return
			}
			if thinking != "" {
				fmt.Fprintf(w, "%s\n", mustJSON(map[string]any{"message": map[string]string{"role": "assistant", "thinking": thinking}, "done": false}))
			}
			last := map[string]any{"message": map[string]string{"role": "assistant", "content": content}, "done": true,
				"eval_count": n, "eval_duration": 1e9, "prompt_eval_count": 20}
			if reason != "" {
				last["done_reason"] = reason
			}
			fmt.Fprintf(w, "%s\n", mustJSON(last))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(o.srv.Close)
	return o
}

func (o *thinkOllama) next(content, thinking, reason string, evals int) {
	o.mu.Lock()
	o.content, o.thinking, o.reason, o.evals = content, thinking, reason, evals
	o.mu.Unlock()
}

// sent is the newest streamed chat request, and the one before it.
func (o *thinkOllama) sent() (last, before map[string]any) {
	o.mu.Lock()
	defer o.mu.Unlock()
	var chats []map[string]any
	for _, r := range o.got {
		if r["stream"] != false {
			chats = append(chats, r)
		}
	}
	if len(chats) > 0 {
		last = chats[len(chats)-1]
	}
	if len(chats) > 1 {
		before = chats[len(chats)-2]
	}
	return last, before
}

// capOf is the cap replyCap gives the messages req sent in a window of numCtx.
func capOf(req map[string]any, numCtx int) float64 {
	var msgs []ChatMessage
	for _, m := range req["messages"].([]any) {
		c, _ := m.(map[string]any)["content"].(string)
		msgs = append(msgs, ChatMessage{Content: c})
	}
	return float64(replyCap(numCtx, msgs))
}

func optNum(req map[string]any, k string) float64 {
	o, _ := req["options"].(map[string]any)
	f, _ := o[k].(float64)
	return f
}

// A chat on an Ollama model here sends its Thinking choice only to a model that thinks
// (gpt-oss by level), stops at a full window unless the chat is longer than the window,
// caps its reply as Settings say, and says why a reply stopped short.
func TestOllamaChatsThinkAsAskedAndStopAtTheirWindow(t *testing.T) {
	o := newThinkOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	ask := func(req chatReq) (SessionMessage, map[string]any) {
		t.Helper()
		if req.Message == "" {
			req.Message = "hello there, how are you"
		}
		req.Here = true
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		last, _ := o.sent()
		return s.Messages[len(s.Messages)-1], last
	}

	m, req := ask(chatReq{Model: "qwen3:14b", Thinking: "off"})
	if req["think"] != false || req["shift"] != false || optNum(req, "num_ctx") != 8192 || m.ThinkLevel != "off" {
		t.Fatalf("thinking off: %v, the reply %+v", req, m)
	}
	// With no Longest reply set, the reply is still held to what its window leaves
	// (replyCap): an MLX model's Ollama runner ignores the window and shift false.
	if got := optNum(req, "num_predict"); got != capOf(req, 8192) || got < 7000 || got >= 8192 {
		t.Fatalf("no cap at the window: %v of 8192", got)
	}
	for _, choice := range []string{"", "on", "low"} { // the model as it is
		// thinking needs room of its own (thinkRoom): 32K, not the 8K the words alone ask for
		if m, req := ask(chatReq{Model: "qwen3:14b", Thinking: choice}); req["think"] != nil || req["shift"] != false || m.ThinkLevel != "" || optNum(req, "num_ctx") != 32768 {
			t.Fatalf("thinking %q: %v (%q)", choice, req, m.ThinkLevel)
		}
	}
	if _, req := ask(chatReq{Model: "llama3.1:8b"}); req["think"] != nil || req["shift"] != false || optNum(req, "num_ctx") != 8192 {
		t.Fatalf("a model that doesn't think got room for thinking: %v", req)
	}
	if _, req := ask(chatReq{Model: "llama3.1:8b", Thinking: "off"}); req["think"] != nil || req["shift"] != false {
		t.Fatalf("a model that doesn't think was told about it: %v", req)
	}
	for choice, want := range map[string]string{"low": "low", "high": "high", "off": "low"} {
		if m, req := ask(chatReq{Model: "gpt-oss:20b", Thinking: choice}); req["think"] != want || m.ThinkLevel != want {
			t.Fatalf("gpt-oss on %q: %v", choice, req["think"])
		}
	}
	// A chat longer than its window is still answered, its start dropped as before.
	if _, req := ask(chatReq{Model: "small:4b", Message: strings.Repeat("a long chat ", 2600)}); req["shift"] != nil || optNum(req, "num_ctx") != 8192 || optNum(req, "num_predict") != 2048 {
		t.Fatalf("longer than the window: %v, %v", req["shift"], req["options"])
	}
	// The longest reply in Settings, and a reply that stops short.
	a.updateConfig(func(c *Config) { c.ReplyMax = 4096 })
	o.next("a page that stops in the mid", "", "length", 4096)
	m, req = ask(chatReq{Model: "qwen3:14b"})
	if optNum(req, "num_predict") != 4096 || !m.Cut || !strings.Contains(m.Note, "It stopped at the longest reply set in Settings (4K tokens, thinking included)") {
		t.Fatalf("at the longest reply: %v, %q", req["options"], m.Note)
	}
	a.updateConfig(func(c *Config) { c.ReplyMax = 0 })
	o.next("", "Let me think about this. ", "length", 31000)
	if m, req := ask(chatReq{Model: "qwen3:14b"}); optNum(req, "num_predict") != capOf(req, 32768) || !m.Cut ||
		m.Note != "It was still thinking when its window filled up, so it never answered. Turn Thinking off for this model and send it again." {
		t.Fatalf("thought until the window was full: %q", m.Note)
	}
	o.next("ok", "", "", 3)
	if m, _ := ask(chatReq{Model: "qwen3:14b"}); m.Cut || m.Note != "" {
		t.Fatalf("a whole reply: %+v", m)
	}
}

// Through the hub: the worker passes the choice and the stop on to its own Ollama, asks
// again without thinking a model that won't be told, and a worker too old to pass it
// on is named; a chat longer than the worker's window isn't stopped at it.
func TestTheHubPassesAChatsThinkingOn(t *testing.T) {
	h, asker := testHubWithPlugins(t)
	w := h.st.Devices["w"]
	w.models = []ModelInfo{{Name: "qwen3:14b", CtxMax: 32768}}
	step := func(think string, need int) *hubStep {
		return &hubStep{ID: "s1", RunModel: "qwen3:14b", RequesterID: asker.ID, RequesterOwner: asker.Owner, Think: think, NoShift: true,
			NeedCtx: need, Exclude: map[string]bool{}, subs: map[chan hubEvent]struct{}{}}
	}
	st := step("off", 5000)
	h.assignLocked(st, w, "qwen3:14b")
	if a := h.assignmentFor(st, w); a.Think != "off" || !a.NoShift || a.NumCtx != 8192 || a.Options["num_predict"] != 8192 {
		t.Fatalf("assigned %+v", a)
	}
	// The cap the hub sends goes on a copy: the step's own options stay as they were.
	st.Messages, st.Options = []ChatMessage{{Role: "user", Content: strings.Repeat("abcd", 1000)}}, map[string]any{"temperature": 0.5}
	if a := h.assignmentFor(st, w); a.Options["num_predict"] != 8192-1000 || a.Options["temperature"] != 0.5 || len(st.Options) != 1 {
		t.Fatalf("the cap from 1,000 tokens of chat: %v (the step's own %v)", a.Options, st.Options)
	}
	st.Options = map[string]any{"num_predict": 4096} // the asker's Longest reply wins
	if a := h.assignmentFor(st, w); a.Options["num_predict"] != 4096 {
		t.Fatalf("the Longest reply: %v", a.Options)
	}
	st.Options = nil
	w.models = append(w.models, ModelInfo{Name: "flash", CtxMax: 131072, Engine: true})
	if a := h.assignmentFor(&hubStep{ID: "s2", RunModel: "flash", NoShift: true, NeedCtx: 5000}, w); a.Options["num_predict"] != nil {
		t.Fatalf("a lent engine got a cap at a window it doesn't have: %v", a.Options)
	}
	if a := h.assignmentFor(&hubStep{ID: "s3", RunModel: "qwen3:14b", NeedCtx: 5000}, w); a.Options["num_predict"] != nil {
		t.Fatalf("a step that isn't a chat got a cap: %v", a.Options)
	}
	if st.Note != "Studio Mac runs an older Chimera that can't pass the Thinking choice on, so qwen3:14b thinks as it always does there. Update Chimera on Studio Mac to have it." {
		t.Fatalf("an older worker: %q", st.Note)
	}
	w.can = chimeraCan
	st = step("off", 5000)
	h.assignLocked(st, w, "qwen3:14b")
	if st.Note != "" {
		t.Fatalf("a worker that passes it on: %q", st.Note)
	}
	st = step("", 40000)
	st.Messages = []ChatMessage{{Role: "user", Content: strings.Repeat("a long chat ", 10000)}} // 120,000 bytes
	h.assignLocked(st, w, "qwen3:14b")
	if a := h.assignmentFor(st, w); a.Think != "" || a.NoShift || a.NumCtx != 32768 || a.Options["num_predict"] != 32768/4 || st.Note != "" {
		t.Fatalf("longer than its window: %+v %q", a, st.Note)
	}
	for _, d := range h.snapshotLocked(asker).Devices { // what the page reads to say so before sending
		if contains(d.Can, "think") != (d.ID == "w") {
			t.Fatalf("the network's view of what %s can do: %v", d.Name, d.Can)
		}
	}

	// For real: an app lending a stand-in Ollama through a real hub, and a chat aimed at it.
	o := newThinkOllama(t)
	hub := helperTestHub(t)
	hubSrv := httptest.NewServer(hub.routes())
	defer hubSrv.Close()
	me := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	me.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-a", "Studio", "Sam" })
	lend := NewApp(t.TempDir(), 0, 0, o.srv.URL)
	lend.sysMu.Lock()
	lend.sys = detectSysInfo()
	lend.sysMu.Unlock()
	lend.ollama.check()
	lend.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-w", "FX4", "Sam" })
	hub.mu.Lock()
	hub.st.Devices["a"] = &hubDevice{ID: "a", Name: "Studio", Owner: "Sam", Token: "tok-a", online: true, lastSeen: time.Now()}
	hub.st.Devices["w"] = &hubDevice{ID: "w", Name: "FX4", Owner: "Sam", Token: "tok-w", lastSeen: time.Now()}
	hub.tokens["tok-a"], hub.tokens["tok-w"] = "a", "w"
	hub.mu.Unlock()
	go lend.node.membershipLoop()
	t.Cleanup(func() { lend.quitOnce.Do(func() { close(lend.quit) }) })
	if err := lend.node.Connect(); err != nil {
		t.Fatal(err)
	}
	defer lend.node.Disconnect("now")
	for end := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		hub.mu.Lock()
		d := hub.st.Devices["w"]
		ok := d.lending && len(d.models) > 0 && contains(d.can, "think")
		hub.mu.Unlock()
		if ok {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the lending app never said what it can do")
		}
	}
	ask := func(model, think string) SessionMessage {
		t.Helper()
		gen, err := me.gens.Start(chatReq{Message: "hello there, how are you", Model: model, Target: "w", Thinking: think})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, me, gen)
		s, _ := me.sessions.Get(gen.sessionID)
		return s.Messages[len(s.Messages)-1]
	}
	if m := ask("qwen3:14b", "off"); m.Status != "" || m.Content != "ok" || m.Note != "" || m.ThinkLevel != "off" {
		t.Fatalf("the reply from the other computer: %+v", m)
	}
	if last, _ := o.sent(); last["think"] != false || last["shift"] != false || optNum(last, "num_ctx") != 8192 || optNum(last, "num_predict") != capOf(last, 8192) {
		t.Fatalf("the other computer's Ollama got %v", last)
	}
	if m := ask("llama3.1:8b", "off"); m.Status != "" || m.Content != "ok" {
		t.Fatalf("a model that won't be told: %+v", m)
	}
	if last, before := o.sent(); before["think"] != false || last["think"] != nil || last["shift"] != false {
		t.Fatalf("asked again without thinking: %v, then %v", before, last)
	}
}

func TestThinkingChoicesAndTheRoomForAPage(t *testing.T) {
	for _, c := range []struct{ model, choice, want string }{
		{"qwen3.8:27b", "off", "off"}, {"qwen3.8:27b", "on", ""}, {"qwen3.8:27b", "high", ""}, {"qwen3.8:27b", "", ""},
		{"gpt-oss:120b", "off", "low"}, {"gpt-oss:120b", "medium", "medium"}, {"hf.co/someone/gpt-oss-20b-GGUF:Q4", "high", "high"},
		{"gpt-oss:20b", "max", ""},
	} {
		if got := ollamaThink(c.model, c.choice); got != c.want {
			t.Errorf("%s on %q: %q", c.model, c.choice, got)
		}
	}
	for in, want := range map[int]int{-5: 0, 0: 0, 100: 1024, 16384: 16384, 1 << 30: 262144} {
		if got := replyMaxOK(in); got != want {
			t.Errorf("reply_max %d kept as %d", in, got)
		}
	}
	page := "<!doctype html>\n<html><body>" + strings.Repeat("<p>a line of the game</p>\n", 300) + "</body></html>"
	h := []ChatMessage{{Role: "user", Content: "make a game"}, {Role: "assistant", Content: "Here:\n\n```html\n" + page + "\n```"},
		{Role: "user", Content: "make it faster"}, {Role: "assistant", Content: "```html\n<html><body>short</body></html>\n```"}}
	if got := pageRoom(h); got != estimateTokens(page) {
		t.Fatalf("the room for the page: %d, want %d", got, estimateTokens(page))
	}
	if got := pageRoom(h[:1]); got != 0 {
		t.Fatalf("no page yet: %d", got)
	}
}

// A worker whose hub sends no cap with a chat (a hub from before replyCap) caps it itself;
// one the hub capped, or the asker's Longest reply, is left as it came.
func TestAWorkerCapsAChatsReplyAtItsWindow(t *testing.T) {
	msgs := []ChatMessage{{Role: "system", Content: strings.Repeat("x", 400)}, {Role: "user", Content: strings.Repeat("y", 3600)}}
	if o := stepOptions(&Assignment{NumCtx: 8192, NoShift: true, Messages: msgs}); o["num_predict"] != 8192-1000 || o["num_ctx"] != 8192 {
		t.Fatalf("an old hub's chat: %v", o)
	}
	in := map[string]any{"num_predict": 4096.0}
	if o := stepOptions(&Assignment{NumCtx: 8192, NoShift: true, Messages: msgs, Options: in}); o["num_predict"] != 4096.0 {
		t.Fatalf("the Longest reply: %v", o)
	}
	if o := stepOptions(&Assignment{NumCtx: 8192, Messages: msgs}); o["num_predict"] != nil {
		t.Fatalf("a step that isn't a chat, or longer than the window: %v", o)
	}
	// A chat as long as its window still keeps a quarter of it for the reply.
	if got := replyCap(8192, []ChatMessage{{Content: strings.Repeat("z", 40000)}}); got != 2048 {
		t.Fatalf("a chat longer than its window: %d", got)
	}
	// Counted at 4 bytes a token, fewer than Ollama counts, so the window still decides
	// where shift false works: never short of what it holds.
	if got := replyCap(32768, []ChatMessage{{Content: strings.Repeat("w", 8000)}, {Content: "hi"}}); got != 32768-2000 {
		t.Fatalf("the cap: %d", got)
	}
}
