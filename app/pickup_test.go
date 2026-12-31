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
	"unicode/utf8"
)

// What a model reads again of thinking that filled its window: its start and its end, cut at
// lines, with a line between saying how much was left out; thinking that fits goes whole.
func TestThinkingThatFilledItsWindowIsCut(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 1700; i++ {
		fmt.Fprintf(&b, "Row %05d: the hall turns left here, é.\n", i)
	}
	thought := b.String()
	ex := thinkingExcerpt(thought, 5000)
	if !strings.HasPrefix(ex, "Row 00001:") || !strings.HasSuffix(ex, "Row 01700: the hall turns left here, é.") || !strings.Contains(ex, "tokens of this thinking left out here") {
		t.Fatalf("the excerpt's ends: %.80q … %.80q", ex, ex[max(0, len(ex)-80):])
	}
	if strings.Contains(ex, "Row 00800:") || estimateTokens(ex) > 5100 || estimateTokens(ex) < 4500 || !utf8.ValidString(ex) {
		t.Fatalf("the excerpt: %d tokens, valid %v", estimateTokens(ex), utf8.ValidString(ex))
	}
	head, _, _ := strings.Cut(ex, "\n\n[…")
	if lines := strings.Count(head, "\n") + 1; lines < 40 || lines > 46 { // an eighth of 14,808 characters, whole lines of 41
		t.Fatalf("its start: %d lines", strings.Count(head, "\n")+1)
	}
	if short := "a short thought\nand another"; thinkingExcerpt(short, 5000) != short {
		t.Fatal("thinking that fits was cut")
	}
	// The ask and the line fence what they quote, however many backticks it has.
	if a := pickUpAsk("x ``` y"); !strings.HasPrefix(a, pickUpAskMark) || !strings.Contains(a, "\n````\nx ``` y\n````") {
		t.Fatalf("the ask: %q", a)
	}
	if l := pickUpLine("SUMMARY"); !strings.HasPrefix(l, pickUpLineMark) || !strings.HasSuffix(l, "```\nSUMMARY\n```") {
		t.Fatalf("the line: %q", l)
	}
}

// pickUpOllama is a stand-in Ollama for a reply that fills its window while still thinking: asked
// to sum that up, it does (with its thinking off); given its summary, it answers, or thinks again.
type pickUpOllama struct {
	mu      sync.Mutex
	srv     *httptest.Server
	got     []map[string]any
	thought string
	evals   int
	answer  string // content of a reply that isn't picked up; "" thinks until cut
	again   bool   // given its summary, it fills its window thinking again, as long as it may think
	mute    bool   // it does so without thinking, too
	failSum bool   // asked for a summary, it fails
}

func newPickUpOllama(t *testing.T) *pickUpOllama {
	o := &pickUpOllama{evals: 20000}
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.21"}`))
		case "/api/tags":
			w.Write([]byte(`{"models":[{"name":"qwen4:35b","model":"qwen4:35b","size":20000000000,"digest":"e","details":{"parameter_size":"35B"}}]}`))
		case "/api/show":
			w.Write([]byte(`{"capabilities":["completion","thinking"],"model_info":{"general.architecture":"x","x.context_length":40960},` +
				`"thinking":{"values":[false,"low","medium","high","xhigh","max"],"default":"high"}}`))
		case "/api/ps":
			w.Write([]byte(`{"models":[]}`))
		case "/api/chat":
			var req map[string]any
			json.NewDecoder(r.Body).Decode(&req)
			o.mu.Lock()
			o.got = append(o.got, req)
			thought, evals, answer, again, failSum := o.thought, o.evals, o.answer, o.again && (req["think"] != false || o.mute), o.failSum
			o.mu.Unlock()
			msgs, _ := req["messages"].([]any)
			last := ""
			for _, m := range msgs {
				if mm := m.(map[string]any); mm["role"] == "user" {
					last, _ = mm["content"].(string)
				}
			}
			line := func(v map[string]any) { b, _ := json.Marshal(v); w.Write(append(b, '\n')) }
			reply := func(content, reason string, n int) {
				last := map[string]any{"message": map[string]string{"role": "assistant", "content": content}, "done": true,
					"eval_count": n, "eval_duration": 1e9, "prompt_eval_count": 900}
				if reason != "" {
					last["done_reason"] = reason
				}
				line(last)
			}
			think := func() {
				line(map[string]any{"message": map[string]string{"role": "assistant", "thinking": thought}, "done": false})
				reply("", "length", evals)
			}
			switch {
			case strings.Contains(last, pickUpAskMark) && failSum:
				w.WriteHeader(500)
				w.Write([]byte(`{"error":"model runner has unexpectedly stopped"}`))
			case strings.Contains(last, pickUpAskMark):
				if req["think"] != false {
					reply("(asked with its thinking on)", "", 9)
				} else {
					reply("SUMMARY: three rooms, the boss in the last one.", "", 30)
				}
			case strings.Contains(last, pickUpLineMark) && again:
				think()
			case strings.Contains(last, pickUpLineMark):
				reply("Here is the game.", "", 40)
			case answer != "": // it thought, then began answering, and was cut there
				line(map[string]any{"message": map[string]string{"role": "assistant", "thinking": thought}, "done": false})
				reply(answer, "length", evals)
			default:
				think()
			}
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(o.srv.Close)
	return o
}

func (o *pickUpOllama) sent() []map[string]any {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]map[string]any(nil), o.got...)
}

// lastUserIn is the last message of yours in a request to Ollama.
func lastUserIn(req map[string]any) string {
	last := ""
	for _, m := range req["messages"].([]any) {
		if mm := m.(map[string]any); mm["role"] == "user" {
			last, _ = mm["content"].(string)
		}
	}
	return last
}

// A chat's reply on an Ollama model that fills its window while still thinking: the same model is
// asked, with its thinking off, to sum up what it had worked out (its thinking's start and end),
// and goes on from that summary in a new request, its own choice of thinking kept; the cut
// thinking and the line it went on from stay with the reply as a step. At most twice; not when
// the longest reply set in Settings stopped it, nor once it was answering.
func TestAReplyThatFillsItsWindowThinkingGoesOn(t *testing.T) {
	o := newPickUpOllama(t)
	var b strings.Builder
	for i := 1; i <= 1700; i++ {
		fmt.Fprintf(&b, "Row %05d: the hall turns left here.\n", i)
	}
	o.thought = b.String()
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	ask := func(msg string) SessionMessage {
		t.Helper()
		gen, err := a.gens.Start(chatReq{Message: msg, Model: "qwen4:35b", Here: true, Thinking: "max"})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		if s.Messages[0].Content != msg {
			t.Fatalf("your message was changed: %q", s.Messages[0].Content)
		}
		return s.Messages[len(s.Messages)-1]
	}
	m := ask("make a souls-like game with three rooms")
	reqs := o.sent()
	if len(reqs) != 3 {
		t.Fatalf("%d requests", len(reqs))
	}
	first, sum, cont := reqs[0], reqs[1], reqs[2]
	if first["think"] != "max" || sum["think"] != false || cont["think"] != "max" || optNum(sum, "num_predict") != pickUpSum ||
		optNum(sum, "num_ctx") != optNum(first, "num_ctx") || optNum(cont, "num_ctx") != optNum(first, "num_ctx") {
		t.Fatalf("thinking %v, %v, %v; the summary's options %v; windows %v, %v, %v", first["think"], sum["think"], cont["think"], sum["options"],
			optNum(first, "num_ctx"), optNum(sum, "num_ctx"), optNum(cont, "num_ctx"))
	}
	asked := lastUserIn(sum)
	if !strings.HasPrefix(asked, "make a souls-like game with three rooms") || !strings.Contains(asked, pickUpAskMark) || !strings.Contains(asked, "Row 00001:") ||
		!strings.Contains(asked, "Row 01700:") || strings.Contains(asked, "Row 00400:") || !strings.Contains(asked, "left out here") {
		t.Fatalf("asked to sum up: %.300q", asked)
	}
	if went := lastUserIn(cont); !strings.HasPrefix(went, "make a souls-like game with three rooms") || !strings.Contains(went, pickUpLineMark) ||
		!strings.Contains(went, "SUMMARY: three rooms") || strings.Contains(went, pickUpAskMark) || strings.Contains(went, "Row 00001:") {
		t.Fatalf("went on from: %.300q", went)
	}
	if m.Content != "Here is the game." || m.Cut || m.Status != "" || len(m.Rounds) != 1 || m.Rounds[0].Thinking != o.thought ||
		!strings.Contains(m.Rounds[0].PickUp, "SUMMARY: three rooms") || m.Note != pickUpNote(1) {
		t.Fatalf("the reply: %q, cut %v, %d steps, note %q", m.Content, m.Cut, len(m.Rounds), m.Note)
	}

	// Filling it again as it goes on: picked up once more, and now it answers without thinking.
	o.mu.Lock()
	o.got, o.again = nil, true
	o.mu.Unlock()
	m = ask("make it brighter")
	reqs = o.sent()
	if len(reqs) != 5 || reqs[2]["think"] != "max" || reqs[4]["think"] != false || m.Content != "Here is the game." || m.Cut || len(m.Rounds) != 2 || m.Note != pickUpNote(2) {
		t.Fatalf("picked up twice, it answers: %d requests, thinking %v and %v, %q, cut %v, %d steps, note %q", len(reqs), reqs[2]["think"], reqs[len(reqs)-1]["think"], m.Content, m.Cut, len(m.Rounds), m.Note)
	}

	// One that fills it all the same ends there, with both notes.
	o.mu.Lock()
	o.got, o.mute = nil, true
	o.mu.Unlock()
	m = ask("make it bigger")
	reqs = o.sent()
	if len(reqs) != 5 || !strings.Contains(lastUserIn(reqs[3]), pickUpLineMark) || !strings.Contains(lastUserIn(reqs[3]), pickUpAskMark) ||
		strings.Count(lastUserIn(reqs[4]), pickUpLineMark) != 1 {
		t.Fatalf("%d requests", len(reqs))
	}
	if m.Content != "" || !m.Cut || len(m.Rounds) != 2 || !strings.HasPrefix(m.Note, pickUpNote(2)) || !strings.Contains(m.Note, "It was still thinking when its window filled up, so it never answered.") {
		t.Fatalf("picked up twice: %q, cut %v, %d steps, note %q", m.Content, m.Cut, len(m.Rounds), m.Note)
	}

	// The summary failing: the reply ends where it was, saying so.
	o.mu.Lock()
	o.got, o.again, o.mute, o.failSum = nil, false, false, true
	o.mu.Unlock()
	m = ask("and again")
	if n := len(o.sent()); n != 2 || !m.Cut || len(m.Rounds) != 0 || !strings.Contains(m.Note, "Chimera couldn't have it sum up what it had worked out") ||
		!strings.Contains(m.Note, "model runner has unexpectedly stopped") || !strings.Contains(m.Note, "so it never answered") {
		t.Fatalf("a summary that failed: %d requests, note %q", n, m.Note)
	}
	o.mu.Lock()
	o.failSum = false
	o.mu.Unlock()

	// Not when the longest reply set in Settings stopped it, nor once it was answering, nor with little thought.
	for _, c := range []struct {
		name    string
		replyAt int
		answer  string
		thought string
	}{
		{"the longest reply", 16384, "", o.thought},
		{"answering", 0, "Here is the start of", o.thought},
		{"little thought", 0, "", "Let me think."},
	} {
		a.updateConfig(func(cf *Config) { cf.ReplyMax = c.replyAt })
		o.mu.Lock()
		o.got, o.answer, o.thought, o.evals = nil, c.answer, c.thought, 20000
		if c.replyAt > 0 {
			o.evals = c.replyAt
		}
		o.mu.Unlock()
		if m := ask("one more"); len(o.sent()) != 1 || !m.Cut || len(m.Rounds) != 0 {
			t.Fatalf("%s: %d requests, %d steps", c.name, len(o.sent()), len(m.Rounds))
		}
	}
}

// An engine's reply that fills its room while still thinking sums it up with its thinking off,
// after the chat as it went (its server reads only what's new), and goes on from that summary;
// later turns send the line it went on from where it went, never the cut thinking.
func TestAnEngineThatFillsItsRoomThinkingGoesOn(t *testing.T) {
	a, logPath := engineApp(t, nil)
	gen, err := a.gens.Start(chatReq{Message: "thinklong about the rooms", Model: "engine:fake", Thinking: "high"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	reqs := requests(t, logPath)
	if len(reqs) != 3 {
		t.Fatalf("%d requests", len(reqs))
	}
	msgs := func(r map[string]any) []any { return r["messages"].([]any) }
	same := func(x, y []any) bool {
		bx, _ := json.Marshal(x)
		by, _ := json.Marshal(y)
		return string(bx) == string(by)
	}
	n := len(msgs(reqs[0]))
	if len(msgs(reqs[1])) != n+1 || !same(msgs(reqs[1])[:n], msgs(reqs[0])) || len(msgs(reqs[2])) != n+1 || !same(msgs(reqs[2])[:n], msgs(reqs[0])) {
		t.Fatalf("the requests after the first don't start with it: %d, %d, %d messages", n, len(msgs(reqs[1])), len(msgs(reqs[2])))
	}
	kw, _ := reqs[1]["chat_template_kwargs"].(map[string]any)
	ask := msgs(reqs[1])[n].(map[string]any)
	if kw == nil || kw["enable_thinking"] != false || reqs[1]["max_tokens"] != float64(pickUpSum) || ask["role"] != "user" ||
		!strings.HasPrefix(ask["content"].(string), pickUpAskMark) || !strings.Contains(ask["content"].(string), "Let me lay out the rooms") {
		t.Fatalf("asked to sum up: %v, %v, %.200v", kw, reqs[1]["max_tokens"], ask)
	}
	if kw, _ := reqs[2]["chat_template_kwargs"].(map[string]any); kw == nil || kw["enable_thinking"] != true || reqs[2]["max_tokens"] != reqs[0]["max_tokens"] {
		t.Fatalf("it went on with its thinking %v and %v tokens of room (%v at first)", kw, reqs[2]["max_tokens"], reqs[0]["max_tokens"])
	}
	went := msgs(reqs[2])[n].(map[string]any)
	if went["role"] != "user" || !strings.HasPrefix(went["content"].(string), pickUpLineMark) || !strings.Contains(went["content"].(string), "SUMMARY: three rooms") {
		t.Fatalf("went on from: %.300v", went)
	}
	s, _ := a.sessions.Get(gen.sessionID)
	r := s.Messages[1]
	if r.Content != "Here is the answer, from my summary." || r.Cut || len(r.Rounds) != 1 || !strings.HasPrefix(r.Rounds[0].Thinking, "Let me lay out the rooms") ||
		r.Rounds[0].PickUp != went["content"] || !strings.Contains(r.Note, pickUpNote(1)) {
		t.Fatalf("the reply: %q, cut %v, %d steps, note %q", r.Content, r.Cut, len(r.Rounds), r.Note)
	}
	// One that thinks its room full a second time answers without thinking after that.
	twice, err := a.gens.Start(chatReq{Message: "thinklong always about the rooms", Model: "engine:fake", Thinking: "high"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, twice)
	var thinks []any
	for _, r := range requests(t, logPath)[3:] {
		kw, _ := r["chat_template_kwargs"].(map[string]any)
		thinks = append(thinks, kw["enable_thinking"])
	}
	s2, _ := a.sessions.Get(twice.sessionID)
	if r := s2.Messages[1]; fmt.Sprint(thinks) != "[true false true false false]" || r.Content != "Here is the answer, from my summary." || r.Cut || len(r.Rounds) != 2 || !strings.Contains(r.Note, pickUpNote(2)) {
		t.Fatalf("picked up twice: thinking %v, %q, cut %v, %d steps, note %q", thinks, r.Content, r.Cut, len(r.Rounds), r.Note)
	}
	// The next turn: the line it went on from, after your message, and none of the cut thinking.
	g2, err := a.gens.Start(chatReq{SessionID: gen.sessionID, Message: "hello", Model: "engine:fake", Thinking: "high"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g2)
	last := fmt.Sprint(msgs(lastRequest(t, logPath)))
	if !strings.Contains(last, "SUMMARY: three rooms") || strings.Contains(last, "Let me lay out the rooms") {
		t.Fatalf("the next turn: %.600s", last)
	}
}

// Through the network: a reply that another computer's model wrote, picked by Best available,
// is summed up and goes on on that computer, with that model.
func TestAReplyIsPickedUpWhereItWasWritten(t *testing.T) {
	o := newPickUpOllama(t)
	o.thought = strings.Repeat("Let me lay out the rooms, one by one.\n", 400)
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
	go me.node.membershipLoop() // the asker's view of the network: the other computer's models' levels
	t.Cleanup(func() { me.quitOnce.Do(func() { close(me.quit) }) })
	for end := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		seen := false
		for _, d := range me.node.devices() {
			for _, m := range d.Models {
				seen = seen || d.ID == "w" && m.Name == "qwen4:35b" && len(m.ThinkLevels) > 0
			}
		}
		if seen {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the asker never saw the other computer's model")
		}
	}
	gen, err := me.gens.Start(chatReq{Message: "make a souls-like game with three rooms", Thinking: "high"}) // picked, or its thinking ends long before (think_enough.go)
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, me, gen)
	s, _ := me.sessions.Get(gen.sessionID)
	m := s.Messages[1]
	reqs := o.sent()
	if len(reqs) != 3 || reqs[1]["think"] != false || reqs[1]["model"] != "qwen4:35b" || reqs[2]["model"] != "qwen4:35b" || !strings.Contains(lastUserIn(reqs[2]), "SUMMARY: three rooms") {
		t.Fatalf("%d requests to the other computer's Ollama", len(reqs))
	}
	if m.Content != "Here is the game." || m.Cut || m.Device != "FX4" || len(m.Rounds) != 1 || m.Note != pickUpNote(1) {
		t.Fatalf("the reply: %q on %q, cut %v, %d steps, note %q", m.Content, m.Device, m.Cut, len(m.Rounds), m.Note)
	}
	hub.mu.Lock()
	for _, st := range hub.steps { // the message, its summary and what goes on from there: a busy computer keeps each till its turn comes
		if !st.Person {
			t.Errorf("somebody waits for this one too: %.80q", st.Messages[len(st.Messages)-1].Content)
		}
	}
	hub.mu.Unlock()

	// A model picked by name gets all the room it has for its thinking, so what it goes on from can't ask for more: the
	// other computer turned that down, and 25 minutes of work ended in an error (FX0, Dec 26).
	long := "make a souls-like game with three rooms. " + strings.Repeat("Each room has its own light and its own sounds. ", 1700)
	gen, err = me.gens.Start(chatReq{Message: long, Model: "qwen4:35b", Target: "w", Thinking: "high"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, me, gen)
	s, _ = me.sessions.Get(gen.sessionID)
	m, reqs = s.Messages[1], o.sent()[3:]
	if m.Error != "" || m.Content != "Here is the game." || m.Note != pickUpNote(1) || len(reqs) != 3 {
		t.Fatalf("with all the room taken: %q, error %q, note %q, %d requests", m.Content, m.Error, m.Note, len(reqs))
	}
	most, _, _ := me.chatModel(chatReq{Model: "qwen4:35b", Target: "w"})
	for _, c := range []struct {
		model            string
		need, more, want int
	}{{"qwen4:35b", 5000, 700, 5700}, {"qwen4:35b", most.CtxMax - 100, 700, most.CtxMax}, {"qwen4:35b", most.CtxMax + 9, 700, most.CtxMax + 9}, {"nobody:7b", 5000, 700, 5000}} {
		if got := me.roomBeside(submitReq{NeedCtx: c.need}, c.model, "w", false, c.more); got != c.want {
			t.Errorf("room for %d and %d more on %s: %d, want %d", c.need, c.more, c.model, got, c.want)
		}
	}
	for i, r := range reqs {
		if n := r["options"].(map[string]any)["num_ctx"]; most.CtxMax == 0 || n != float64(most.CtxMax) || r["shift"] != false {
			t.Fatalf("request %d of them: a window of %v where it holds %d, shift %v", i+1, n, most.CtxMax, r["shift"])
		}
	}
}

// A reply that stops after its thinking, with no tool call and no answer, is asked once to carry on
// from it, its thinking going with the line (Dec 21 2026: in the overnight test Qwen3.8 Flash Next
// planned for 4 minutes and stopped there, and a nudge was all it took). The step is kept with the
// reply, which says so, and later turns send the line where it went. One that stops so again ends.
func TestAReplyThatStopsAfterThinkingIsAskedToCarryOn(t *testing.T) {
	a, logPath := engineApp(t, nil)
	folder := t.TempDir()
	gen, err := a.gens.Start(chatReq{Message: "onlythinks", Model: "engine:fake", Thinking: "high", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	s, _ := a.sessions.Get(gen.sessionID)
	m := s.Messages[1]
	if m.Content != "Carrying on now." || len(m.Rounds) != 1 || !strings.HasPrefix(m.Rounds[0].PickUp, carryOnMark) ||
		!strings.Contains(m.Rounds[0].PickUp, "Plan: write index.html, then check it with check_page.") || m.Rounds[0].Thinking == "" || !strings.Contains(m.Note, carryOnNote) {
		t.Fatalf("the reply: %q, %d steps, note %q", m.Content, len(m.Rounds), m.Note)
	}
	reqs := requests(t, logPath)
	if len(reqs) != 2 {
		t.Fatalf("%d requests", len(reqs))
	}
	msgs := reqs[1]["messages"].([]any)
	if went := msgs[len(msgs)-1].(map[string]any); went["role"] != "user" || went["content"] != m.Rounds[0].PickUp {
		t.Fatalf("went on from: %.300v", went)
	}
	// It stops so again: once is all.
	g2, err := a.gens.Start(chatReq{SessionID: gen.sessionID, Message: "onlythinks always", Model: "engine:fake", Thinking: "high", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g2)
	s, _ = a.sessions.Get(gen.sessionID)
	if m2 := s.Messages[3]; m2.Content != "" || len(m2.Rounds) != 1 || len(requests(t, logPath)) != 4 {
		t.Fatalf("again: %q, %d steps, %d requests", m2.Content, len(m2.Rounds), len(requests(t, logPath)))
	}
	// Later turns send the line where it went.
	g3, err := a.gens.Start(chatReq{SessionID: gen.sessionID, Message: "echo hi", Model: "engine:fake", Thinking: "high", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g3)
	if last := fmt.Sprint(lastRequest(t, logPath)["messages"]); !strings.Contains(last, carryOnMark) || !strings.Contains(last, "Plan: write index.html") {
		t.Fatalf("the next turn: %.600s", last)
	}
}
