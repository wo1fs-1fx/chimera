package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
)

// The chat page colors code and writes a changed block back into its reply; both are
// checked with Node when there is one (testdata/web_code_test.js).
func TestThePageColorsCodeAndWritesItBack(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_code_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}

// Changing a reply's code (code_edit.go): your version is kept and sent to the model,
// what it wrote is kept to put back, and a reply that changed meanwhile isn't overwritten.
func TestChangingAReplysCode(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	wrote := "Here:\n\n```python\nSPEED = 1\n```"
	yours := "Here:\n\n```python\nSPEED = 2\n```"
	s := a.sessions.New()
	s.Messages = []SessionMessage{
		{Role: "user", Content: "make it"},
		{Role: "assistant", Content: wrote, Model: "qwen"},
		{Role: "user", Content: "and again"},
		{Role: "assistant", Status: "pending", Content: "```", GenID: "gone"},
	}
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	saved, _ := a.sessions.Get(s.ID)
	put := func(index string, body map[string]any, header bool) (int, map[string]any) {
		t.Helper()
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest("PUT", srv.URL+"/api/sessions/"+s.ID+"/messages/"+index+"/content", bytes.NewReader(b))
		if header {
			req.Header.Set("X-Chimera", "1")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		out := map[string]any{}
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	reply := func() SessionMessage {
		t.Helper()
		got, err := a.sessions.Get(s.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got.Messages[1]
	}

	if code, _ := put("1", map[string]any{"before": wrote, "content": yours}, false); code == 200 {
		t.Fatal("changed without the header only Chimera's page sends")
	}
	code, out := put("1", map[string]any{"before": wrote, "content": yours}, true)
	if code != 200 || out["content"] != yours || out["as_written"] != wrote || out["summarized"] != false {
		t.Fatalf("the change: %d %v", code, out)
	}
	if m := reply(); m.Content != yours || m.AsWritten != wrote || m.Model != "qwen" {
		t.Fatalf("saved: %q, as written %q", m.Content, m.AsWritten)
	}
	got, _ := a.sessions.Get(s.ID)
	if !got.Updated.Equal(saved.Updated) {
		t.Error("changing a reply's code moved the chat up the list")
	}
	if h := chatHistory(got.Messages[:3]); h[1].Content != yours {
		t.Fatalf("the model gets %q", h[1].Content)
	}

	// Made from the reply as it was before: refused, nothing written.
	if code, out := put("1", map[string]any{"before": wrote, "content": "x"}, true); code != 409 || !strings.Contains(out["error"].(string), "changed since") {
		t.Fatalf("a stale change: %d %v", code, out)
	}
	// A second change keeps what the model wrote, not the first change.
	third := "Here:\n\n```python\nSPEED = 3\n```"
	if code, out := put("1", map[string]any{"before": yours, "content": third}, true); code != 200 || out["as_written"] != wrote {
		t.Fatalf("a second change: %d %v", code, out)
	}
	// Put back: exactly what the model wrote, and nothing kept beside it.
	if code, out := put("1", map[string]any{"before": third, "restore": true}, true); code != 200 || out["content"] != wrote || out["as_written"] != "" {
		t.Fatalf("put back: %d %v", code, out)
	}
	if m := reply(); m.Content != wrote || m.AsWritten != "" {
		t.Fatalf("after putting it back: %q, %q", m.Content, m.AsWritten)
	}
	if code, _ := put("1", map[string]any{"before": wrote, "restore": true}, true); code != 409 {
		t.Fatalf("put back a reply never changed: %d", code)
	}
	// Changed back by hand to what the model wrote: nothing kept beside it.
	put("1", map[string]any{"before": wrote, "content": yours}, true)
	if code, out := put("1", map[string]any{"before": yours, "content": wrote}, true); code != 200 || out["as_written"] != "" {
		t.Fatalf("changed back by hand: %d %v", code, out)
	}

	for _, c := range []struct {
		index string
		body  map[string]any
		code  int
	}{
		{"0", map[string]any{"before": "make it", "content": "x"}, 409}, // your message: its own Edit
		{"3", map[string]any{"before": "```", "content": "x"}, 409},     // still being written
		{"9", map[string]any{"before": "", "content": "x"}, 409},
		{"-1", map[string]any{"before": "", "content": "x"}, 409},
		{"one", map[string]any{"before": "", "content": "x"}, 404},
		{"1", map[string]any{"before": wrote, "content": ""}, 400},
	} {
		if code, out := put(c.index, c.body, true); code != c.code {
			t.Errorf("message %s with %v: %d %v, want %d", c.index, c.body, code, out, c.code)
		}
	}
	if m := reply(); m.Content != wrote {
		t.Fatalf("a refused change was written: %q", m.Content)
	}

	// In the part a compacted chat sends as a summary, the page says the model won't see it.
	if _, err := a.sessions.Update(s.ID, func(x *Session) { x.Compact = &Compaction{Upto: 2, Summary: "s"} }); err != nil {
		t.Fatal(err)
	}
	if code, out := put("1", map[string]any{"before": wrote, "content": yours}, true); code != 200 || out["summarized"] != true {
		t.Fatalf("in a summed-up part: %d %v", code, out)
	}
}
