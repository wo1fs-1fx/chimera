package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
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

// Compact this chat (compact.go): the first message and the newest exchanges go whole, the rest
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
	if !strings.Contains(chatPagesNote, "one self-contained HTML file") || !strings.Contains(chatPagesNote, "Python doesn't run here") {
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

// Another model's chat keeps whole as many of the newest exchanges as the switch's Keep whole says.
func TestAnOllamaChatKeepsWholeWhatTheSwitchSays(t *testing.T) {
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

// Another model's chat with Auto compact on: a model in Ollama here sums up its middle before each reply
// while there's enough, and the reply goes on without a word once there isn't.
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
		g, err := a.gens.Start(chatReq{SessionID: id, Message: m, Model: "qwen3:14b", Here: true})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, g)
		sess, _ := a.sessions.Get(g.sessionID)
		return sess, sess.Messages[len(sess.Messages)-1]
	}
	sess, _ := send("", "make a 2d car racing game with Mars in the background"+pad)
	id := sess.ID
	send(id, "make the car red"+pad)
	send(id, "add a finish line"+pad)
	a.sessions.Edit(id, func(s *Session) { s.AutoCompact = 2 })
	sess, r := send(id, "make it faster")
	if c := sess.Compact; c == nil || c.Upto != 4 || !strings.HasPrefix(r.Note, "Auto compact had qwen3:14b sum up messages 2 to 4 ") {
		t.Fatalf("the first reply with it on: %+v, note %q", c, r.Note)
	}
	send(id, "and add boost pads")
	sess, r = send(id, "and a lap counter")
	if c := sess.Compact; c == nil || c.Upto != 6 || r.Note != "" {
		t.Fatalf("with too little beyond what it keeps: %+v, note %q", c, r.Note)
	}
}

// Compacting by hand sums up however little has come since the last summary, so long as it comes out
// shorter; Auto compact waits until there's enough to save something.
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
