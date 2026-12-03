package main

import (
	"encoding/json"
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
