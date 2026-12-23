package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// How the page draws a reply's words where a model's Markdown is a little odd: a link beside other marks, stars
// that are only stars, code deeper in a list, beside its marker, in a quote or on one line (testdata/web_markdown_test.js).
func TestThePageDrawsOddMarkdown(t *testing.T) { pageAgrees(t, "web_markdown_test.js", nil) }

// What's typed in the chat stays yours, and Session is there as the chat is (testdata/web_chat_page_test.js).
func TestTheChatPageKeepsWhatYouType(t *testing.T) { pageAgrees(t, "web_chat_page_test.js", nil) }

// A message sent, a long task or a change to a reply while the chats' folder can't be written says so in words: it
// said "open /Users/…/sessions/d208f67eec3c.json.tmp: permission denied", or no space left on device.
func TestAChatThatCantBeSavedSaysWhy(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	s := a.sessions.New()
	s.Messages = []SessionMessage{{Role: "user", Content: "make it"}, {Role: "assistant", Content: "```py\nx = 1\n```"}}
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	dir := a.sessions.dir
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if err := os.WriteFile(dir+"/x", nil, 0o600); err == nil {
		t.Skip("this account may write anywhere")
	}
	for _, c := range []struct {
		method, path string
		code         int
		body         map[string]any
	}{
		{"POST", "/api/chat", 409, map[string]any{"session_id": s.ID, "message": "and again"}},
		{"POST", "/api/task", 409, map[string]any{"session_id": s.ID, "goal": "and again"}},
		{"PUT", "/api/sessions/" + s.ID + "/messages/1/content", 500, map[string]any{"before": s.Messages[1].Content, "content": "```py\nx = 2\n```"}},
		{"POST", "/api/feedback", 500, map[string]any{"session_id": s.ID, "index": 1, "rating": 5}},
		{"DELETE", "/api/sessions/" + s.ID + "/compact", 500, nil},
		{"POST", "/api/sessions/" + s.ID + "/update-start", 500, nil},
	} {
		b, _ := json.Marshal(c.body)
		req, _ := http.NewRequest(c.method, srv.URL+c.path, bytes.NewReader(b))
		req.Header.Set("X-Chimera", "1")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var out struct{ Error string }
		_ = json.NewDecoder(res.Body).Decode(&out)
		res.Body.Close()
		if res.StatusCode != c.code || out.Error != "This chat couldn't be saved: its permissions don't let Chimera at it." || strings.Contains(out.Error, dir) {
			t.Errorf("%s %s: %d %q", c.method, c.path, res.StatusCode, out.Error)
		}
	}
	if now, err := a.sessions.Get(s.ID); err != nil || len(now.Messages) != 2 || now.Messages[1].Content != s.Messages[1].Content {
		t.Errorf("the chat isn't as it was: %v %v", now, err)
	}
}

// A reply that ends while its chat can't be written (the disk is full) is kept and put there once it can be: it was
// gone without a word when Chimera quit, though the window showed it whole.
func TestAReplyWaitsForADiskThatTakesIt(t *testing.T) {
	defer func(d time.Duration) { saveAgainIn = d }(saveAgainIn)
	saveAgainIn = 100 * time.Millisecond
	a := NewApp(t.TempDir(), 0, 0, slowOllama(t).URL)
	a.sysMu.Lock()
	a.sys = SysInfo{OS: "macOS", Chip: "Apple M3 Ultra", RAMGB: 96}
	a.sysMu.Unlock()
	a.ollama.check()
	gen, err := a.gens.Start(chatReq{Message: "write on and on", Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "some words", func() bool { c, _, _ := gen.Snapshot(); return strings.Contains(c, "word5 ") })
	dir := a.sessions.dir
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if err := os.WriteFile(dir+"/x", nil, 0o600); err == nil {
		t.Skip("this account may write anywhere")
	}
	gen.mu.Lock()
	stop := gen.cancelFn
	gen.mu.Unlock()
	stop()
	waitFor(t, "its end", func() bool { gen.mu.Lock(); defer gen.mu.Unlock(); return gen.unsaved != nil })
	time.Sleep(3 * saveAgainIn)
	if _, err := a.gens.Start(chatReq{SessionID: gen.sessionID, Message: "and then?", Model: "qwen3:14b", Here: true}); err == nil || refusedWords(err) != "This chat couldn't be saved: its permissions don't let Chimera at it." {
		t.Errorf("the next message is told %v", err)
	}
	if work := a.workNow().words(); len(work) != 1 || work[0] != "a reply is being written in “write on and on”" {
		t.Errorf("not saved yet, and quitting would ask of %q", work)
	}
	reply := func() SessionMessage {
		s, err := a.sessions.Get(gen.sessionID)
		if err != nil {
			t.Fatal(err)
		}
		return s.Messages[len(s.Messages)-1]
	}
	if m := reply(); m.Status != "pending" {
		t.Fatalf("saved all the same? %+v", m)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the reply in its chat", func() bool { return reply().Status == "cancelled" })
	if m := reply(); !strings.HasPrefix(m.Content, "word0 word1 ") || !strings.Contains(m.Content, "word5 ") {
		t.Errorf("saved as %q", m.Content)
	}
	waitFor(t, "nothing left to save", func() bool { return len(a.inTheWay()) == 0 })
}

// So is a long task's result, which nothing else holds.
func TestALongTasksResultWaitsForADiskThatTakesIt(t *testing.T) {
	defer func(d time.Duration) { saveAgainIn = d }(saveAgainIn)
	saveAgainIn = 100 * time.Millisecond
	a, _, sess, _ := chatServer(t)
	if _, err := a.sessions.Update(sess.ID, func(s *Session) {
		s.Messages = append(s.Messages, SessionMessage{Role: "user", Content: "a long one"}, SessionMessage{Role: "assistant", TaskID: "t1", Status: "pending"})
	}); err != nil {
		t.Fatal(err)
	}
	run := &taskRun{id: "t1", sessionID: sess.ID, subs: map[chan taskEvent]struct{}{}}
	run.rec.Phase = "done"
	run.final.WriteString("All of it.")
	a.tasks.mu.Lock()
	a.tasks.runs[run.id] = run
	a.tasks.mu.Unlock()
	dir := a.sessions.dir
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if err := os.WriteFile(dir+"/x", nil, 0o600); err == nil {
		t.Skip("this account may write anywhere")
	}
	a.tasks.finish(run)
	time.Sleep(3 * saveAgainIn)
	last := func() SessionMessage {
		s, err := a.sessions.Get(sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		return s.Messages[len(s.Messages)-1]
	}
	if m := last(); m.Status != "pending" || !slices.Equal(a.tasks.going(), []string{sess.ID}) {
		t.Errorf("not saved yet: %+v, going %v", m, a.tasks.going())
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the result in its chat", func() bool { return last().Content == "All of it." })
	waitFor(t, "nothing left to save", func() bool { return len(a.tasks.going()) == 0 })
	// One whose chat has been deleted has nowhere to go.
	if err := a.sessions.Delete(sess.ID); err != nil {
		t.Fatal(err)
	}
	a.tasks.finish(run)
	if going := a.tasks.going(); len(going) != 0 {
		t.Errorf("of a deleted chat: %v", going)
	}
}
