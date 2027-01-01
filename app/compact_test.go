package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// summaryOllama is a stand-in Ollama with one chat model in memory: it writes a summary when
// asked for one (thinking off, not streamed), answers chats with "ok", and keeps what each
// request sent.
type summaryOllama struct {
	srv     *httptest.Server
	mu      sync.Mutex
	chats   [][]ChatMessage
	asked   []map[string]any // the summary requests
	summary string
	hold    chan struct{} // closed as a summary is asked for, which then doesn't come
}

func newSummaryOllama(t *testing.T) *summaryOllama {
	o := &summaryOllama{summary: "## Goal\nFinish the Mars racing game: the car steers with the arrow keys.\n\n## Completed actions\n- Wrote index.html with a canvas, 800 by 600.\n- Added a red Mars background.\n\n## Active state\nThe car moves; the finish line isn't drawn yet.\n\n## Unverified\n- That it runs in Safari: never tried."}
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.1"}`))
		case "/api/tags":
			w.Write([]byte(`{"models":[{"name":"qwen3:14b","model":"qwen3:14b","size":9000000000,"digest":"q","details":{"parameter_size":"14.8B"}}]}`))
		case "/api/show":
			w.Write([]byte(`{"capabilities":["completion"],"model_info":{"qwen3.context_length":40960,"general.parameter_count":14800000000}}`))
		case "/api/ps":
			w.Write([]byte(`{"models":[{"name":"qwen3:14b","model":"qwen3:14b","size":9000000000}]}`))
		case "/api/chat":
			var req map[string]any
			json.NewDecoder(r.Body).Decode(&req)
			io.Copy(io.Discard, r.Body)
			o.mu.Lock()
			hold := o.hold
			o.mu.Unlock()
			if hold != nil && req["stream"] == false {
				close(hold)
				select {
				case <-r.Context().Done():
				case <-time.After(20 * time.Second):
				}
				return
			}
			o.mu.Lock()
			defer o.mu.Unlock()
			if req["stream"] == false {
				o.asked = append(o.asked, req)
				json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"role": "assistant", "content": o.summary}, "done": true})
				return
			}
			b, _ := json.Marshal(req["messages"])
			var msgs []ChatMessage
			json.Unmarshal(b, &msgs)
			o.chats = append(o.chats, msgs)
			w.Write([]byte(`{"message":{"role":"assistant","content":"ok"},"done":true,"eval_count":1}` + "\n"))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(o.srv.Close)
	return o
}

func (o *summaryOllama) last() []ChatMessage {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.chats) == 0 {
		return nil
	}
	return o.chats[len(o.chats)-1]
}

// The Compact button (compact.go): the first message and the newest exchanges go whole, the rest
// as a summary written with thinking off, the person's own words kept; Undo, a changed earlier
// message and a failed summary all leave the chat going whole.
func TestCompactingAChat(t *testing.T) {
	o := newSummaryOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)

	// A chat of four exchanges, started as new chats are.
	gen, err := a.gens.Start(chatReq{Message: "make a 2d car racing game with Mars in the background", Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	id := gen.sessionID
	for _, m := range []string{"make the car red", "add a finish line", "make it faster"} {
		g, _ := a.gens.Start(chatReq{SessionID: id, Message: m, Model: "qwen3:14b", Here: true})
		waitSaved(t, a, g)
	}
	sess, _ := a.sessions.Get(id)
	if len(sess.Messages) != 8 {
		t.Fatalf("the chat has %d messages", len(sess.Messages))
	}

	code, b := notesCall(t, srv, "POST", "/api/sessions/"+id+"/compact", map[string]int{"keep": 2})
	var v struct {
		Compact *Compaction `json:"compact"`
	}
	json.Unmarshal(b, &v)
	if code != 200 || v.Compact == nil || v.Compact.Upto != 4 || v.Compact.Model != "qwen3:14b" || !strings.Contains(v.Compact.Summary, "## Goal") || v.Compact.After <= 0 {
		t.Fatalf("compacting: %d %s", code, b)
	}
	if !strings.Contains(v.Compact.Asks, "(message 3) make the car red") {
		t.Fatalf("the person's own words: %q", v.Compact.Asks)
	}
	o.mu.Lock()
	asked := o.asked[len(o.asked)-1]
	o.mu.Unlock()
	if asked["think"] != false || asked["model"] != "qwen3:14b" {
		t.Fatalf("the summary was asked as %v", asked)
	}
	reqMsgs, _ := json.Marshal(asked["messages"])
	if !strings.Contains(string(reqMsgs), "Message 2, The model") || !strings.Contains(string(reqMsgs), "Message 3, The person") || strings.Contains(string(reqMsgs), "Message 5,") {
		t.Fatalf("the summarizer read the wrong part: %s", reqMsgs)
	}

	// The next message: the first one, the summary as the model's turn, then the newest two exchanges.
	g, _ := a.gens.Start(chatReq{SessionID: id, Message: "now add a timer", Model: "qwen3:14b", Here: true})
	waitSaved(t, a, g)
	sent := o.last()
	now, _ := a.sessions.Get(id)
	typed := func(i int) string { return now.Messages[i].Content + "\n\n" + now.Messages[i].TimeLine } // each with the date and time it was sent
	if len(sent) != 8 || sent[0].Role != "system" || sent[1].Content != typed(0) || now.Messages[0].TimeLine == "" ||
		sent[2].Role != "assistant" || !strings.HasPrefix(sent[2].Content, "[Chimera: to save room, messages 2 to 4 of this chat were shortened") ||
		!strings.Contains(sent[2].Content, "## Goal") || sent[3].Content != typed(4) || sent[7].Content != typed(8) || now.Messages[8].Content != "now add a timer" {
		t.Fatalf("a compacted chat went as %+v", sent)
	}

	// Undo sends it all again.
	if code, _ = notesCall(t, srv, "DELETE", "/api/sessions/"+id+"/compact", nil); code != 200 {
		t.Fatalf("undo: %d", code)
	}
	g, _ = a.gens.Start(chatReq{SessionID: id, Message: "and a score", Model: "qwen3:14b", Here: true})
	waitSaved(t, a, g)
	if sent = o.last(); len(sent) != 12 || sent[2].Content != "ok" {
		t.Fatalf("after undo it went as %d messages", len(sent))
	}

	// Changing a message the summary sums up drops it.
	if code, b = notesCall(t, srv, "POST", "/api/sessions/"+id+"/compact", map[string]int{"keep": 1}); code != 200 {
		t.Fatalf("compacting again: %d %s", code, b)
	}
	k := 2
	g, err = a.gens.Start(chatReq{SessionID: id, Message: "make the car blue", Model: "qwen3:14b", Here: true, EditAt: &k})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g)
	if s, _ := a.sessions.Get(id); s.Compact != nil {
		t.Fatalf("an edit inside the summed-up part kept the compaction: %+v", s.Compact)
	}

	// A summary too short to use changes nothing.
	o.mu.Lock()
	o.summary = "Sure!"
	o.mu.Unlock()
	for _, m := range []string{"one", "two", "three"} {
		g, _ := a.gens.Start(chatReq{SessionID: id, Message: m, Model: "qwen3:14b", Here: true})
		waitSaved(t, a, g)
	}
	if code, b = notesCall(t, srv, "POST", "/api/sessions/"+id+"/compact", map[string]int{"keep": 1}); code != 409 || !strings.Contains(string(b), "too short") {
		t.Fatalf("a failed summary: %d %s", code, b)
	}
	if s, _ := a.sessions.Get(id); s.Compact != nil {
		t.Fatal("a failed summary was kept")
	}
	// Keeping more than the chat has, and a chat that doesn't exist.
	if code, _ = notesCall(t, srv, "POST", "/api/sessions/"+id+"/compact", map[string]int{"keep": 40}); code != 409 {
		t.Fatalf("keeping everything: %d", code)
	}
	if code, _ = notesCall(t, srv, "POST", "/api/sessions/nope/compact", nil); code != 409 {
		t.Fatalf("no such chat: %d", code)
	}
}

// A chat model is told that the chat plays a page written as one HTML file (chatPagesNote),
// before your notes; a chat from before notes keeps sending no system message.
func TestChatModelsHearThatPagesPlayHere(t *testing.T) {
	o := newSummaryOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.ollama.check()
	a.memory.Add("I like orange", "", false)
	gen, err := a.gens.Start(chatReq{Message: "make a racing game", Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	sent := o.last()
	if len(sent) != 2 || sent[0].Role != "system" || !strings.Contains(sent[0].Content, chatPagesNote) || !strings.Contains(sent[0].Content, "- I like orange") ||
		strings.Index(sent[0].Content, chatPagesNote) > strings.Index(sent[0].Content, "- I like orange") {
		t.Fatalf("a new chat went as %+v", sent)
	}
	if !strings.Contains(chatPagesNote, "one self-contained HTML file") || !strings.Contains(chatPagesNote, "Python doesn't run here") ||
		strings.Index(chatPagesNote, "Answer in words") < 0 || strings.Index(chatPagesNote, "Answer in words") > strings.Index(chatPagesNote, "HTML") {
		t.Fatal("the note lost what it's for")
	}
	id := oldChat(t, a, "qwen3:14b")
	g, _ := a.gens.Start(chatReq{SessionID: id, Message: "again", Model: "qwen3:14b", Here: true})
	waitSaved(t, a, g)
	if m := o.last(); m[0].Role == "system" {
		t.Fatalf("a chat from before notes got a system message: %q", m[0].Content)
	}
}

// A message to another model's chat can ask for the chat to be compacted first (the checkbox under
// Session → Context): a model in Ollama here writes the summary before the reply, the reply is sent
// the chat with it, and says so.
func TestAnOllamaChatIsCompactedWhenAMessageAsks(t *testing.T) {
	o := newSummaryOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	pad := " " + strings.Repeat("The car is red and races on Mars past the craters and dunes. ", 60)
	id := ""
	for _, m := range []string{"make a 2d car racing game with Mars in the background", "make the car red", "add a finish line"} {
		g, err := a.gens.Start(chatReq{SessionID: id, Message: m + pad, Model: "qwen3:14b", Here: true})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, g)
		id = g.sessionID
	}
	g, err := a.gens.Start(chatReq{SessionID: id, Message: "make it faster", Model: "qwen3:14b", Here: true, Compact: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g)
	sess, _ := a.sessions.Get(id)
	if c := sess.Compact; c == nil || c.Upto != 4 || c.Model != "qwen3:14b" {
		t.Fatalf("the chat's compaction: %+v", c)
	}
	if r := sess.Messages[7]; r.Status != "" || !strings.HasPrefix(r.Note, "As you asked, Chimera had qwen3:14b sum up messages 2 to 4") {
		t.Fatalf("the reply: %q, note %q", r.Status, r.Note)
	}
	sent := fmt.Sprint(o.last())
	if !strings.Contains(sent, "messages 2 to 4 of this chat were shortened") || strings.Count(sent, "make it faster") != 1 ||
		strings.Count(sent, "add a finish line") != 1 || !strings.Contains(sent, "(message 3) make the car red") {
		t.Fatalf("what the reply was sent: %.600s", sent)
	}
}

// A change to a page whose reply goes into the summary when a message asks for the chat to be compacted
// still has the page to change: it goes after the message, as it stands now.
func TestAPageInTheSummedUpPartGoesWithTheChangeToIt(t *testing.T) {
	t.Setenv("CHIMERA_CHROME", "/no/chrome/here")
	o := newEditOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	sid := ""
	ask := func(req chatReq) *Session {
		t.Helper()
		req.SessionID, req.Here, req.Model = sid, true, "qwen3:14b"
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		sid = s.ID
		return s
	}
	pad := " " + strings.Repeat("Stars fall faster as the score climbs, and the player catches them. ", 50)
	o.answer("Here it is.\n\n**game.html**\n\n```html\n" + editTestPage + "\n```")
	ask(chatReq{Message: "make a little game" + pad})
	ask(chatReq{Message: "what makes it hard?" + pad})
	ask(chatReq{Message: "and what would make it easier?" + pad})
	summary := "## Goal\nA little game where the player catches falling stars.\n\n## Completed actions\n- Wrote game.html with a canvas and the stars.\n\n## Active state\nThe game runs; the hazard colour has a typo.\n\n## Unverified\n- Nothing."
	o.answer(summary, "```text\n<<<<<<< FIND\n      ctx.fillStyle = COLOURS.hazard;\n=======\n      ctx.fillStyle = COLORS.hazard;\n>>>>>>> END\n```")
	sess := ask(chatReq{Message: "fix the hazard colour", Edits: true, Compact: true})
	if c := sess.Compact; c == nil || c.Upto != 4 {
		t.Fatalf("the chat's compaction: %+v", c)
	}
	sent, _ := o.requests(1)
	msgs := sent[0]
	newest := msgs[len(msgs)-1].Content
	all := fmt.Sprint(msgs)
	if !strings.Contains(all, "messages 2 to 4 of this chat were shortened") || !strings.HasPrefix(newest, "fix the hazard colour") ||
		!strings.Contains(newest, pageNowHead) || !strings.Contains(newest, "COLOURS.hazard") || strings.Count(all, "COLOURS.hazard") != 1 {
		t.Fatalf("what the change was sent:\n%.1500s", newest)
	}
}

// Another model's chat keeps whole as many of the newest exchanges as a message that asks for it says.
func TestAnOllamaChatKeepsWholeWhatItsMessageSays(t *testing.T) {
	o := newSummaryOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	pad := " " + strings.Repeat("The car is red and races on Mars past the craters and dunes. ", 60)
	id := ""
	for _, m := range []string{"make a 2d car racing game with Mars in the background", "make the car red", "add a finish line"} {
		g, err := a.gens.Start(chatReq{SessionID: id, Message: m + pad, Model: "qwen3:14b", Here: true})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, g)
		id = g.sessionID
	}
	g, err := a.gens.Start(chatReq{SessionID: id, Message: "make it faster", Model: "qwen3:14b", Here: true, Compact: true, CompactKeep: 1})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g)
	sess, _ := a.sessions.Get(id)
	if c := sess.Compact; c == nil || c.Upto != 6 {
		t.Fatalf("the chat's compaction: %+v", c)
	}
	if sent := fmt.Sprint(o.last()); strings.Count(sent, "make it faster") != 1 || !strings.Contains(sent, "messages 2 to 6 of this chat were shortened") {
		t.Fatalf("what the reply was sent: %.500s", sent)
	}
}

// Another model's chat with Auto compact on: once that many of the person's messages have been answered, a
// model in Ollama here sums up its middle before the next one's reply, its newest exchange kept whole, and it
// counts anew from there; with too little to sum up, the reply goes on without a word.
func TestAnOllamaChatsAutoCompact(t *testing.T) {
	o := newSummaryOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	pad := " " + strings.Repeat("The car is red and races on Mars past the craters and dunes. ", 60)
	send := func(id, m string) (*Session, SessionMessage) {
		t.Helper()
		g, err := a.gens.Start(chatReq{SessionID: id, Message: m, Model: "qwen3:14b", Here: true, CompactEvery: 3})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, g)
		sess, _ := a.sessions.Get(g.sessionID)
		return sess, sess.Messages[len(sess.Messages)-1]
	}
	sess, _ := send("", "make a 2d car racing game with Mars in the background"+pad)
	id := sess.ID
	if sess.CompactEvery != 3 {
		t.Fatalf("a new chat that starts with it on: %d", sess.CompactEvery)
	}
	send(id, "make the car red"+pad)
	if sess, r := send(id, "add a finish line"+pad); sess.Compact != nil || r.Note != "" {
		t.Fatalf("before three were answered: %+v, note %q", sess.Compact, r.Note)
	}
	sess, r := send(id, "make it faster")
	if c := sess.Compact; c == nil || c.Upto != 4 || c.Len != 6 || !strings.HasPrefix(r.Note, "Auto compact had qwen3:14b sum up messages 2 to 4 ") {
		t.Fatalf("the reply after three: %+v, note %q", c, r.Note)
	}
	for _, m := range []string{"and add boost pads", "and a lap counter"} {
		if sess, r = send(id, m); sess.Compact.Upto != 4 || r.Note != "" {
			t.Fatalf("%q, counting anew: %+v, note %q", m, sess.Compact, r.Note)
		}
	}
	if sess, r = send(id, "and a pause screen"); sess.Compact.Upto != 10 || sess.Compact.Len != 12 || !strings.HasPrefix(r.Note, "Auto compact had qwen3:14b sum up messages 2 to 10 ") {
		t.Fatalf("three later: %+v, note %q", sess.Compact, r.Note)
	}
	for _, m := range []string{"thanks", "and one more lap", "and a trophy"} { // the last is due again
		if sess, r = send(id, m); sess.Compact.Upto != 10 || r.Note != "" || r.Status != "" {
			t.Fatalf("%q, with little to sum up: %+v, note %q", m, sess.Compact, r.Note)
		}
	}
}

// Stop while a chat is summed up before a reply, which takes a model a minute or more: the reply ends at once
// rather than once the summary is written, the chat stays whole, and no summary is said to have failed.
func TestStopStopsTheSummaryBeforeAReply(t *testing.T) {
	o := newSummaryOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	pad := " " + strings.Repeat("The car is red and races on Mars past the craters and dunes. ", 60)
	id := ""
	for _, m := range []string{"make a 2d car racing game with Mars in the background", "make the car red", "add a finish line"} {
		g, err := a.gens.Start(chatReq{SessionID: id, Message: m + pad, Model: "qwen3:14b", Here: true, CompactEvery: 3})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, g)
		id = g.sessionID
	}
	hold := make(chan struct{})
	o.mu.Lock()
	o.hold = hold
	o.mu.Unlock()
	g, err := a.gens.Start(chatReq{SessionID: id, Message: "make it faster", Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-hold:
	case <-time.After(20 * time.Second):
		t.Fatal("no summary was asked for")
	}
	if err := a.gens.Cancel(g.id); err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g)
	sess, _ := a.sessions.Get(id)
	if r := sess.Messages[len(sess.Messages)-1]; r.Status != "cancelled" || r.Note != "" || r.Content != "" || sess.Compact != nil {
		t.Fatalf("the stopped reply: %q, note %q, %q; compaction %+v", r.Status, r.Note, r.Content, sess.Compact)
	}
	if n := len(o.last()); n != 6 { // the third message's: the system note and five messages
		t.Fatalf("the stopped reply went to the model all the same: %d messages", n)
	}
}

// What Auto compact counts: the person's own messages since the last summary was made, or since the chat
// began, not the ones Chimera wrote for them. One from before Len was kept counts from where it ends.
func TestAutoCompactCountsYourMessages(t *testing.T) {
	sess := &Session{}
	for i := range 6 {
		sess.Messages = append(sess.Messages, SessionMessage{Role: "user", Content: fmt.Sprint(i)}, SessionMessage{Role: "assistant", Content: "ok"})
	}
	sess.Messages[4].By = byChimera
	for _, c := range []struct {
		c    *Compaction
		want int
	}{{nil, 5}, {&Compaction{Upto: 4, Len: 8}, 2}, {&Compaction{Upto: 4}, 3}, {&Compaction{Upto: 8, Len: 12}, 0}, {&Compaction{Upto: 8, Len: 40}, 0}} {
		sess.Compact = c.c
		if n := sinceCompacted(sess); n != c.want {
			t.Errorf("after %+v: %d, want %d", c.c, n, c.want)
		}
	}
	if a, b, c := compactEveryOK(-3), compactEveryOK(10), compactEveryOK(9999); a != 0 || b != 10 || c != 200 {
		t.Errorf("a setting as it's kept: %d %d %d", a, b, c)
	}
}

// What Compact sums up when it's pressed: all but the newest two exchanges, or one, while they're small beside
// the rest; a run that takes most of an engine's chat is summed up with it, while another model's chat keeps its
// newest exchange whatever its size. The page picks the same (compactPick in app.js, web_compact_test.js), so
// what the button says is what's done.
func TestCompactPicksWhatToSumUp(t *testing.T) {
	a, _, _ := toolApp(t, nil)
	words := func(tokens int) string { return strings.Repeat("abc", tokens) }
	engine := &ChatStart{Engine: "fake", Tools: toolSetVersion}
	// A chat of exchanges: each a short message and a reply of so many tokens, the work of a run when it's an engine's.
	chat := func(start *ChatStart, replies ...int) *Session {
		s := &Session{Start: start}
		for i, n := range replies {
			r := SessionMessage{Role: "assistant", Content: "Done."}
			if start != nil && start.Engine != "" {
				r.Rounds = []ToolRound{{Thinking: words(n / 2), Calls: []ToolCall{{ID: "c1", Name: "read_file", Args: json.RawMessage(`{"path":"a.js"}`), Result: words(n - n/2)}}}}
			} else {
				r.Content = words(n)
			}
			s.Messages = append(s.Messages, SessionMessage{Role: "user", Content: fmt.Sprintf("Message %d.", i+1)}, r)
		}
		return s
	}
	with := func(s *Session, c *Compaction) *Session { s.Compact = c; return s }
	type pick struct {
		What string   `json:"what"`
		Chat *Session `json:"chat"`
		Upto int      `json:"upto"` // 0: nothing worth summing up
	}
	ended := chat(engine, 60) // of thinking that was ended only the line goes again (think_enough.go)
	ended.Messages[1].Rounds = []ToolRound{{Thinking: words(2500), PickUp: enoughLine(words(2500), true, false, 8000)}}
	// A model in Ollama that went on by itself has a reply of more than 60 steps (ollama_goes_on.go). One of 60 is an older chat, and an
	// engine's had no such limit.
	steps := func(n int, who, wrote string) *Session {
		s := chat(&ChatStart{Engine: who, Tools: toolSetVersion}, 60)
		s.Messages[1].Model = wrote
		for len(s.Messages[1].Rounds) < n {
			s.Messages[1].Rounds = append(s.Messages[1].Rounds, s.Messages[1].Rounds[0])
		}
		return s
	}
	many := steps(61, ollamaEngine+"tiny:4b", "tiny:4b")
	before := steps(61, ollamaEngine+"tiny:4b", "tiny:4b") // its tools were taken away since, and given back: those steps don't go any more
	before.Messages[1].At, before.Start.ToolsSince = time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC), time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	both := steps(31, ollamaEngine+"tiny:4b", "tiny:4b") // as many in two replies take as much
	both.Messages = append(both.Messages, steps(30, ollamaEngine+"tiny:4b", "tiny:4b").Messages...)
	jobs := chat(engine, 60)
	jobs.Messages[1].Rounds[0].Calls[0] = ToolCall{ID: "c1", Name: "job_results", Args: json.RawMessage(`{}`), Result: words(9000)}
	cases := []pick{
		{"an engine's chat with two short exchanges at its end", chat(engine, 20000, 9000, 900, 800), 4},
		{"its newest two too long to stay beside the rest", chat(engine, 9000, 5000, 5000, 3000), 6},
		{"its newest run takes most of it", chat(engine, 3000, 2000, 90000), 6},
		{"only one exchange, and that long", chat(engine, 90000), 2},
		{"one short exchange", chat(engine, 60), 0},
		{"a short one after a long one", chat(engine, 30000, 500), 2},
		{"another model's chat, its newest reply the page it works on", chat(nil, 6000, 6000, 9000), 4},
		{"another model's, its newest two short", chat(&ChatStart{}, 9000, 9000, 700, 600), 4},
		{"another model's with one exchange", chat(nil, 9000), 0},
		{"nothing new since it was compacted", with(chat(engine, 20000, 9000, 30000), &Compaction{Upto: 4, Len: 6}), 0},
		{"a long one since it was compacted", with(chat(engine, 20000, 9000, 30000), &Compaction{Upto: 4, Len: 4}), 6},
		{"a short one since it was compacted", with(chat(engine, 20000, 9000, 300), &Compaction{Upto: 4, Len: 4}), 0},
		{"a run after each time it was compacted: what's summed up stays so", with(chat(engine, 20000, 9000, 5000), &Compaction{Upto: 4, Len: 4}), 6},
		{"compacted to its end", with(chat(nil, 9000, 9000, 900), &Compaction{Upto: 6, Len: 6}), 0},
		{"its newest two over 4,000 tokens, and small beside a long chat", chat(engine, 20000, 20000, 3000, 3000), 4},
		{"its newest two under 4,000 tokens, though over a quarter of a short chat", chat(engine, 5000, 1500, 1500), 2},
		{"next to nothing before its newest one", chat(engine, 300, 3000), 4},
		{"jobs' answers, which go whole", jobs, 2},
		{"a long thought that was ended", ended, 0},
		{"a reply that went on by itself", many, 0},
		{"two replies with as many steps together", both, 2},
		{"one of as many steps as there were before", steps(60, ollamaEngine+"tiny:4b", "tiny:4b"), 0},
		{"one from before its tools", before, 0},
		{"an engine's reply of as many, in a chat that went on with a model in Ollama", steps(90, ollamaEngine+"tiny:4b", "Fake Flash"), 0},
		{"an engine's reply of as many", steps(90, "fake", "Fake Flash"), 2},
	}
	for _, c := range cases {
		upto := 0
		if keep, err := a.compactPick(c.Chat, compactBy{asked: true, manual: true}); err == nil {
			part, err := a.compactPartOf(c.Chat, keep, compactBy{asked: true, manual: true, keep: keep})
			if err != nil {
				t.Errorf("%s: picked to keep %d, which can't be done: %v", c.What, keep, err)
				continue
			}
			upto = part.upto
		}
		if upto != c.Upto {
			t.Errorf("%s: summed up to %d, want %d", c.What, upto, c.Upto)
		}
	}
	// Auto compact picks the same way with the message being answered on top, which always goes as it is.
	for _, c := range []struct {
		what string
		chat *Session
		want int
	}{
		{"an engine's, its newest run most of it", chat(engine, 3000, 2000, 90000), 1},
		{"an engine's, its newest exchange short", chat(engine, 20000, 9000, 900), 2},
		{"another model's, its newest reply the page it works on", chat(nil, 6000, 6000, 9000), 2},
	} {
		c.chat.Messages = append(c.chat.Messages, SessionMessage{Role: "user", Content: "And now?"}, SessionMessage{Role: "assistant", Status: "pending", GenID: "g1"})
		if keep, err := a.compactPick(c.chat, compactBy{asked: true, auto: true, reply: "g1"}); err != nil || keep != c.want {
			t.Errorf("Auto compact, %s: keeps %d, want %d (%v)", c.what, keep, c.want, err)
		}
	}
	if _, err := a.compactPick(cases[9].Chat, compactBy{asked: true, manual: true}); err == nil || !strings.Contains(err.Error(), "nothing new to sum up since it was last compacted") {
		t.Errorf("pressed again at once: %v", err)
	}
	// Whether Chimera sums anything up by itself before the next message, once a chat no longer fits: not an
	// engine's few words with much work behind them, whose work is left out of what's sent first.
	type told struct {
		pick
		Alone bool `json:"alone"`
	}
	var tells []told
	for _, c := range cases {
		next := *c.Chat
		next.ID = a.sessions.New().ID
		if next.Messages[len(next.Messages)-1].Status != "pending" {
			next.Messages = append(slices.Clone(next.Messages), SessionMessage{Role: "user", Content: "And now?"}, SessionMessage{Role: "assistant", Status: "pending", GenID: "g1"})
		}
		if err := a.sessions.Save(&next); err != nil {
			t.Fatal(err)
		}
		alone := a.compactable(next.ID, "g1") == nil
		if want := (next.Start == nil || next.Start.Engine == "") && next.Compact == nil || c.Chat == jobs || c.Chat == many || c.Chat == both; alone != want {
			t.Errorf("%s: something to sum up by itself: %v, want %v", c.What, alone, want)
		}
		tells = append(tells, told{c, alone})
	}
	pageAgrees(t, "web_compact_test.js", tells)
}

// Compacting by hand up to a place that's given sums up however little has come since the last summary, so long
// as it comes out shorter; Auto compact waits until there's enough to save something.
func TestCompactingByHandHasNoLeast(t *testing.T) {
	a, _ := engineApp(t, nil)
	sess := &Session{Messages: []SessionMessage{
		{Role: "user", Content: "Plan a game."}, {Role: "assistant", Content: "A plan."},
		{Role: "user", Content: "Add a fox."}, {Role: "assistant", Content: "Added."},
		{Role: "user", Content: "Add a hawk."}, {Role: "assistant", Content: "Added."},
		{Role: "user", Content: "Make it night."},
	}, Compact: &Compaction{Upto: 4, After: 900}}
	if _, err := a.compactPartOf(sess, 1, compactBy{asked: true, auto: true}); err == nil || !strings.Contains(err.Error(), "too little to sum up yet") {
		t.Fatalf("Auto compact with little since: %v", err)
	}
	part, err := a.compactPartOf(sess, 1, compactBy{asked: true, manual: true})
	if err != nil || part.from != 4 || part.upto != 6 || part.sentNow <= 900 {
		t.Fatalf("by hand: %+v, %v", part, err)
	}
}
