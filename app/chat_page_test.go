package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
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
