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

// A reply stopped while its message was still being looked up (Docs, the web), then written again: it's looked up now,
// as it would have been. One that had begun is written again from what its message went with.
func TestWriteAgainLooksUpWhatAStopCutShort(t *testing.T) {
	w := newWebStandIns(t)
	o := newWebOllama(t)
	a := NewApp(t.TempDir(), 0, 0, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	send := func(req chatReq) *Session {
		t.Helper()
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		return s
	}
	s := send(chatReq{Message: "How many moons does Mars have?", Model: "qwen3:14b", Here: true})
	stopped := func(content string) {
		a.sessions.Edit(s.ID, func(x *Session) {
			x.Messages[0].WebQueries, x.Messages[0].DocHits, x.Messages[0].DocsLine = nil, nil, ""
			x.Messages[1].Status, x.Messages[1].Content = "cancelled", content
		})
	}
	stopped("")
	if s = send(chatReq{SessionID: s.ID, Regenerate: true, Model: "qwen3:14b", Here: true}); len(s.Messages) != 2 || len(s.Messages[0].WebQueries) != 2 || len(s.Messages[0].DocHits) != 4 || len(s.Messages[1].Cites) != 2 {
		t.Fatalf("stopped before its search was done: searched for %v, %d results, cited %v", s.Messages[0].WebQueries, len(s.Messages[0].DocHits), s.Messages[1].Cites)
	}
	stopped("Mars has")
	if s = send(chatReq{SessionID: s.ID, Regenerate: true, Model: "qwen3:14b", Here: true}); len(s.Messages[0].WebQueries) != 0 {
		t.Fatalf("stopped in the middle of its words: searched for %v", s.Messages[0].WebQueries)
	}
	if searched, _ := w.asked(); len(searched) != 2 { // the second time they were kept from the first
		t.Fatalf("searched %v", searched)
	}
}
