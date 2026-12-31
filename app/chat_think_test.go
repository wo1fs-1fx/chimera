package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

// thinkOllama is a stand-in Ollama that keeps every streamed chat request whole, with
// two models that think (qwen3:14b, and gpt-oss:20b by level), one that doesn't and
// refuses to be told about thinking (llama3.1:8b, as Ollama does), and one with an 8K
// window (small:4b). With levels set before its models are read, it also has two that
// say their thinking as Ollama 0.40.21 does: qwen4:35b with levels from off to max (high
// its own), and always:4b, which only thinks.
type thinkOllama struct {
	srv    *httptest.Server
	mu     sync.Mutex
	got    []map[string]any
	levels bool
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
			o.mu.Lock()
			levels := o.levels
			o.mu.Unlock()
			extra := ""
			if levels {
				extra = `,
				{"name":"qwen4:35b","model":"qwen4:35b","size":35000000000,"digest":"e","details":{"parameter_size":"35B"}},
				{"name":"always:4b","model":"always:4b","size":2500000000,"digest":"f","details":{"parameter_size":"4B"}}`
			}
			w.Write([]byte(`{"models":[
				{"name":"qwen3:14b","model":"qwen3:14b","size":9000000000,"digest":"a","details":{"parameter_size":"14.8B"}},
				{"name":"llama3.1:8b","model":"llama3.1:8b","size":5000000000,"digest":"b","details":{"parameter_size":"8B"}},
				{"name":"gpt-oss:20b","model":"gpt-oss:20b","size":13000000000,"digest":"c","details":{"parameter_size":"20.9B"}},
				{"name":"small:4b","model":"small:4b","size":2500000000,"digest":"d","details":{"parameter_size":"4B"}}` + extra + `]}`))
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
			thinking := ""
			switch req.Model {
			case "qwen4:35b":
				thinking = `,"thinking":{"values":[false,"low","medium","high","xhigh","max"],"default":"high"}`
			case "always:4b":
				thinking = `,"thinking":{"values":[true],"default":true}`
			}
			fmt.Fprintf(w, `{"capabilities":%s,"model_info":{"general.architecture":"x","x.context_length":%d}%s}`, caps, ctx, thinking)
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
	// Every chat gets its model's room to spare (roomyCtx: here 32K, the most a 40K model holds),
	// not the 8K its words alone would fit.
	if req["think"] != false || req["shift"] != false || optNum(req, "num_ctx") != 32768 || m.ThinkLevel != "off" {
		t.Fatalf("thinking off: %v, the reply %+v", req, m)
	}
	// With no Longest reply set, the reply is still held to what its window leaves
	// (replyCap): an MLX model's Ollama runner ignores the window and shift false.
	if got := optNum(req, "num_predict"); got != capOf(req, 32768) || got < 30000 || got >= 32768 {
		t.Fatalf("no cap at the window: %v of 32768", got)
	}
	for _, choice := range []string{"", "on", "low"} { // the model as it is
		// thinking needs room of its own (thinkRoom): 32K, not the 8K the words alone ask for
		if m, req := ask(chatReq{Model: "qwen3:14b", Thinking: choice}); req["think"] != nil || req["shift"] != false || m.ThinkLevel != "" || optNum(req, "num_ctx") != 32768 {
			t.Fatalf("thinking %q: %v (%q)", choice, req, m.ThinkLevel)
		}
	}
	if _, req := ask(chatReq{Model: "llama3.1:8b"}); req["think"] != nil || req["shift"] != false || optNum(req, "num_ctx") != 32768 ||
		a.thinkingRoom(chatReq{Model: "llama3.1:8b", Here: true}, 3000) != 0 {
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
	o.levels = true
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
	if last, _ := o.sent(); last["think"] != false || last["shift"] != false || optNum(last, "num_ctx") != 32768 || optNum(last, "num_predict") != capOf(last, 32768) {
		t.Fatalf("the other computer's Ollama got %v", last)
	}
	// The other computer says its models' levels with them, so a level the asker picks
	// for its qwen4 reaches its Ollama as it is.
	go me.node.membershipLoop() // the asker's heartbeat, which brings it the network's view
	t.Cleanup(func() { me.quitOnce.Do(func() { close(me.quit) }) })
	for end := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		seen := false
		for _, d := range me.node.devices() {
			for _, m := range d.Models {
				seen = seen || d.ID == "w" && m.Name == "qwen4:35b" && strings.Join(m.ThinkLevels, " ") == "off low medium high xhigh max"
			}
		}
		if seen {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("the asker never saw the other computer's qwen4 levels: %+v", me.node.devices())
		}
	}
	if m := ask("qwen4:35b", "xhigh"); m.Status != "" || m.ThinkLevel != "xhigh" {
		t.Fatalf("a level for the other computer's qwen4: %+v", m)
	}
	if last, _ := o.sent(); last["think"] != "xhigh" || last["model"] != "qwen4:35b" {
		t.Fatalf("the other computer's Ollama got %v for %v", last["think"], last["model"])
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
	if o := stepOptions(&Assignment{NumCtx: 8192, NoShift: true, Messages: msgs}, 8192); o["num_predict"] != 8192-1000 || o["num_ctx"] != 8192 {
		t.Fatalf("an old hub's chat: %v", o)
	}
	in := map[string]any{"num_predict": 4096.0}
	if o := stepOptions(&Assignment{NumCtx: 8192, NoShift: true, Messages: msgs, Options: in}, 8192); o["num_predict"] != 4096.0 {
		t.Fatalf("the Longest reply: %v", o)
	}
	if o := stepOptions(&Assignment{NumCtx: 8192, Messages: msgs}, 8192); o["num_predict"] != nil {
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

// What Ollama 0.40.21 says of a model's thinking (/api/show's thinking: values and a
// default), as the Studio's models gave it on Dec 4 2026, is read into choices; a choice
// is sent by the levels the model has, else by its name as before; and a level reaches
// Ollama as it is.
func TestThinkingLevelsAsOllamaGivesThem(t *testing.T) {
	for _, c := range []struct {
		show, levels, def string
	}{
		{`{"values":[false,"low","medium","high","xhigh","max"],"default":"high"}`, "off low medium high xhigh max", "high"}, // qwen4:35b-a3b
		{`{"values":[false,"low","medium","xhigh"],"default":"medium"}`, "off low medium xhigh", "medium"},                   // qwen3.8:27b
		{`{"values":[false,true],"default":true}`, "off on", "on"},                                                           // gemma4
		{`{"values":[true],"default":true}`, "on", "on"},                                                                     // qwen3:4b
		{`{"values":["low","medium","high"],"default":"medium"}`, "low medium high", "medium"},                               // gpt-oss
		{`{"values":["Low","low","max level","x1",null,7],"default":false}`, "low", "off"},                                   // what isn't a level is left out
	} {
		var sh ollamaShow
		if err := json.Unmarshal([]byte(`{"capabilities":["thinking"],"thinking":`+c.show+`}`), &sh); err != nil {
			t.Fatal(err)
		}
		info := parseShow(sh)
		if got := strings.Join(info.thinkLevels, " "); got != c.levels || info.thinkDefault != c.def {
			t.Errorf("%s: %q, %q", c.show, got, info.thinkDefault)
		}
	}
	if info := parseShow(ollamaShow{Capabilities: []string{"thinking"}}); info.thinkLevels != nil || info.thinkDefault != "" {
		t.Errorf("an Ollama that says nothing: %v %q", info.thinkLevels, info.thinkDefault)
	}

	qwen4 := []string{"off", "low", "medium", "high", "xhigh", "max"}
	for _, c := range []struct {
		levels        []string
		model, choice string
		want          string
	}{
		{qwen4, "qwen4:35b-a3b", "max", "max"}, {qwen4, "qwen4:35b-a3b", "xhigh", "xhigh"}, {qwen4, "qwen4:35b-a3b", "low", "low"},
		{qwen4, "qwen4:35b-a3b", "off", "off"}, {qwen4, "qwen4:35b-a3b", "on", ""}, {qwen4, "qwen4:35b-a3b", "", ""},
		{qwen4, "qwen4:35b-a3b", "turbo", ""},
		{[]string{"off", "low", "medium", "xhigh"}, "qwen3.8:27b", "high", ""},                               // a level it doesn't have: as it is
		{[]string{"low", "medium", "high"}, "gpt-oss:20b", "off", "low"},                                     // it can't stop: its lowest
		{[]string{"on"}, "qwen3:4b", "off", ""},                                                              // it only thinks
		{nil, "qwen3:14b", "off", "off"}, {nil, "qwen3:14b", "high", ""}, {nil, "gpt-oss:20b", "off", "low"}, // nothing said: by name
	} {
		if got := ollamaThinkWith(c.levels, c.model, c.choice); got != c.want {
			t.Errorf("%s on %q with %v: %q, want %q", c.model, c.choice, c.levels, got, c.want)
		}
	}
	for choice, want := range map[string]any{"off": false, "low": "low", "high": "high", "xhigh": "xhigh", "max": "max"} {
		if v, ok := thinkValue(choice); !ok || v != want {
			t.Errorf("think for %q: %v %v", choice, v, ok)
		}
	}
	for _, choice := range []string{"", "on", "High", "max level", "a-b", strings.Repeat("x", 17)} {
		if v, ok := thinkValue(choice); ok {
			t.Errorf("think for %q: %v", choice, v)
		}
	}

	// A chat here: Ollama gets the level picked, and the model's facts carry its levels.
	o := newThinkOllama(t)
	o.levels = true
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	var q4 ModelInfo
	for _, m := range a.ollama.State().Models {
		if m.Name == "qwen4:35b" {
			q4 = m
		}
	}
	if strings.Join(q4.ThinkLevels, " ") != "off low medium high xhigh max" || q4.ThinkDefault != "high" {
		t.Fatalf("qwen4's facts: %v %q", q4.ThinkLevels, q4.ThinkDefault)
	}
	if b := mustJSON(q4); !strings.Contains(b, `"think_levels":["off","low","medium","high","xhigh","max"],"think_default":"high"`) {
		t.Fatalf("what the page and the network read: %s", b)
	}
	ask := func(model, think string) (SessionMessage, map[string]any) {
		t.Helper()
		gen, err := a.gens.Start(chatReq{Message: "hello there, how are you", Model: model, Here: true, Thinking: think})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		last, _ := o.sent()
		return s.Messages[len(s.Messages)-1], last
	}
	for think, want := range map[string]any{"max": "max", "xhigh": "xhigh", "low": "low", "off": false} {
		if m, req := ask("qwen4:35b", think); req["think"] != want || m.ThinkLevel != think {
			t.Fatalf("qwen4 on %q: sent %v, the reply says %q", think, req["think"], m.ThinkLevel)
		}
	}
	for _, think := range []string{"on", "", "turbo"} { // its own setting
		if m, req := ask("qwen4:35b", think); req["think"] != nil || m.ThinkLevel != "" {
			t.Fatalf("qwen4 on %q: sent %v, the reply says %q", think, req["think"], m.ThinkLevel)
		}
	}
	// Room for thinking (thinkingRoom) follows the levels: none with it off, some at max; a
	// model that can't stop keeps it. (Every chat's window has room to spare now, so this is
	// the rule itself, not the window a chat gets.)
	if got := a.thinkingRoom(chatReq{Model: "qwen4:35b", Here: true, Thinking: "off"}, 3000); got != 0 {
		t.Fatalf("thinking off still got room for thinking: %d", got)
	}
	if got := a.thinkingRoom(chatReq{Model: "qwen4:35b", Here: true, Thinking: "max"}, 3000); got != thinkRoom {
		t.Fatalf("thinking at max got no room for it: %d", got)
	}
	// It can't stop, so it isn't told to, and keeps room for its thinking.
	if m, req := ask("always:4b", "off"); req["think"] != nil || m.ThinkLevel != "" || a.thinkingRoom(chatReq{Model: "always:4b", Here: true, Thinking: "off"}, 3000) != thinkRoom {
		t.Fatalf("a model that only thinks, asked to stop: sent %v", req["think"])
	}
	if _, req := ask("qwen3:14b", "high"); req["think"] != nil { // an Ollama that says nothing: by name, as before
		t.Fatalf("a model with no levels got one: %v", req["think"])
	}
}

// A window that opens a chat while its answer is being written is told how long it thought, once the answer has begun; the
// next round's thinking is counted anew.
func TestALateWindowHearsHowLongItThought(t *testing.T) {
	gen := &generation{id: "g", subs: map[chan genEvent]struct{}{}}
	late := func() genEvent {
		replay, ch := gen.Subscribe()
		delete(gen.subs, ch)
		for _, ev := range replay {
			if ev.Type == "delta" {
				return ev
			}
		}
		return genEvent{}
	}
	gen.emit(genEvent{Type: "delta", Thinking: "Hm."})
	time.Sleep(60 * time.Millisecond)
	if ev := late(); ev.ThinkAt == "" || ev.ThinkSecs != 0 {
		t.Errorf("still thinking: %+v", ev)
	}
	gen.emit(genEvent{Type: "delta", Content: "So"})
	first := late().ThinkSecs
	time.Sleep(60 * time.Millisecond)
	gen.emit(genEvent{Type: "delta", Content: " it is"})
	if ev := late(); first < 0.05 || ev.ThinkSecs != first || ev.Content != "So it is" {
		t.Errorf("it thought for %v, and later %+v", first, ev)
	}
	gen.emit(genEvent{Type: "round", Round: &ToolRound{Text: "So it is"}})
	gen.emit(genEvent{Type: "delta", Thinking: "Again."})
	if ev := late(); ev.ThinkSecs != 0 {
		t.Errorf("the next round: %+v", ev)
	}
	// Nor does what was thought before count when it's written from its start again, here or on another computer.
	for _, again := range []genEvent{{Type: "replay"}, {Type: "requeued"}} {
		gen.emit(genEvent{Type: "delta", Thinking: "And again.", Content: "So"})
		if ev := late(); ev.ThinkSecs == 0 {
			t.Errorf("before: %+v", ev)
		}
		time.Sleep(20 * time.Millisecond)
		began := time.Now()
		gen.emit(again)
		gen.emit(genEvent{Type: "delta", Thinking: "From the start."})
		ev := late()
		if at, err := time.Parse(time.RFC3339Nano, ev.ThinkAt); err != nil || at.Before(began.Truncate(time.Millisecond)) || ev.ThinkSecs != 0 || ev.Thinking != "From the start." || ev.Content != "" {
			t.Errorf("after %s: %+v", again.Type, ev)
		}
	}
}

// The page's Thinking picker offers the levels a model's Ollama gives (testdata/web_think_test.js,
// with Node).
func TestThePageOffersAModelsOwnThinkingLevels(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_think_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
