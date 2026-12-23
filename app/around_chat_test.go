package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A chat that's there but couldn't be written (a full disk) isn't one that doesn't exist.
func TestAChatThatCantBeWrittenIsStillThere(t *testing.T) {
	a, srv, sess, _ := chatServer(t)
	os.MkdirAll(filepath.Join(a.sessions.dir, "files"), 0o755)
	os.Chmod(a.sessions.dir, 0o555)
	defer os.Chmod(a.sessions.dir, 0o755)
	if code, _, b := call(t, srv, "PATCH", "/api/sessions/"+sess.ID, map[string]any{"title": "Another"}, true); code != 500 || !strings.Contains(string(b), "This chat couldn't be saved: ") {
		t.Fatalf("%d %s", code, b)
	}
	if code, _, b := call(t, srv, "POST", "/api/grants/remove", map[string]any{"session": sess.ID, "kind": "read", "what": "/a"}, true); code != 500 || !strings.Contains(string(b), "This chat couldn't be saved: ") {
		t.Fatalf("what it's allowed: %d %s", code, b)
	}
	// Nor is it said to be deleted, and it keeps its pictures.
	pic := filepath.Join(a.sessions.dir, "files", sess.ID, "a.png")
	os.MkdirAll(filepath.Dir(pic), 0o755)
	os.WriteFile(pic, []byte("x"), 0o644)
	if code, _, b := call(t, srv, "POST", "/api/sessions/delete", map[string]any{"ids": []string{sess.ID}}, true); code != 500 || !strings.Contains(string(b), "Couldn't delete that: its permissions don't let Chimera at it.") {
		t.Fatalf("%d %s", code, b)
	}
	if _, err := os.Stat(pic); err != nil {
		t.Fatal(err)
	}
	if code, _, b := call(t, srv, "PATCH", "/api/sessions/nochatofmine", map[string]any{"title": "Another"}, true); code != 404 {
		t.Fatalf("%d %s", code, b)
	}
}

// Write again looks a message up on the web that wasn't the first time: its reply was stopped before that, an engine wrote it
// (which looks things up itself), or the web was switched on since. A search that gave nothing is tried again. Nothing else is
// looked for twice, nor is a small model asked twice about a message that needs nothing.
func TestWriteAgainLooksUpWhatWasnt(t *testing.T) {
	newWebStandIns(t)
	o := newWebOllama(t)
	a := NewApp(t.TempDir(), 0, 0, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	asked := 0
	send := func(req chatReq) (*Session, int) { // the chat then, and how often the small model was asked
		t.Helper()
		req.Model, req.Here = "qwen3:14b", true
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		o.mu.Lock()
		defer o.mu.Unlock()
		n := len(o.asks) - asked
		asked = len(o.asks)
		return s, n
	}
	found := func(s *Session) bool {
		return len(s.Messages) == 2 && len(s.Messages[0].WebQueries) == 2 && len(s.Messages[0].DocHits) == 4 && len(s.Messages[1].Cites) == 2
	}
	s, n := send(chatReq{Message: "How many moons does Mars have?"})
	if !found(s) || n != 1 {
		t.Fatalf("asked %d times, %+v", n, s.Messages[0])
	}
	again := func(change func(user, reply *SessionMessage)) (*Session, int) {
		t.Helper()
		a.sessions.Edit(s.ID, func(x *Session) { change(&x.Messages[0], &x.Messages[1]) })
		return send(chatReq{SessionID: s.ID, Regenerate: true})
	}
	line := s.Messages[0].DocsLine
	if s, n = again(func(_, _ *SessionMessage) {}); !found(s) || n != 0 || s.Messages[0].DocsLine != line {
		t.Fatalf("looked up before: asked %d times", n)
	}
	unseen := func(m *SessionMessage) { m.WebQueries, m.DocHits, m.DocsLine = nil, nil, "" }
	for what, change := range map[string]func(user, reply *SessionMessage){
		"stopped before it was looked up": func(user, reply *SessionMessage) {
			unseen(user)
			reply.Status, reply.Content = "cancelled", ""
		},
		"an engine's reply": func(user, reply *SessionMessage) {
			unseen(user)
			reply.Model = "Fake Flash"
		},
		"its search turned away": func(user, _ *SessionMessage) {
			user.DocsLine, user.DocHits = "[Chimera: passages]\n\n"+webNothingHead+"\"mars\"), but nothing came back.]", []DocHit{}
			user.WebQueries = []string{"mars"}
		},
	} {
		if s, n = again(change); !found(s) || n != 1 || strings.Contains(s.Messages[0].DocsLine, webNothingHead) || strings.HasPrefix(s.Messages[0].DocsLine, "[Chimera: passages]") != (what == "its search turned away") {
			t.Errorf("%s: asked %d times, %+v", what, n, s.Messages[0])
		}
	}
	// One that needs nothing.
	if s, n = send(chatReq{Message: "make it shorter"}); n != 1 || !s.Messages[0].WebNone {
		t.Fatalf("asked %d times, %+v", n, s.Messages[0])
	}
	if s, n = again(func(_, _ *SessionMessage) {}); n != 0 || !s.Messages[0].WebNone {
		t.Fatalf("one that needs nothing, written again: asked %d times", n)
	}
	// The chat kept off the web, then not.
	if s, n = send(chatReq{Message: "How many moons does Mars have?", NoWeb: true}); n != 0 || s.Messages[0].WebNone {
		t.Fatalf("off the web: asked %d times, %+v", n, s.Messages[0])
	}
	a.sessions.Edit(s.ID, func(x *Session) { x.NoWeb = false })
	if s, n = again(func(_, _ *SessionMessage) {}); !found(s) || n != 1 {
		t.Fatalf("on the web since: asked %d times, %+v", n, s.Messages[0])
	}
}
