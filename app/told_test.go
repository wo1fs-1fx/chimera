package main

import (
	"encoding/json"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
)

// The person can read what a chat's model is told: just what its engine gets, for a chat there is and for a new one.
func TestThePersonCanReadWhatAModelIsTold(t *testing.T) {
	newJobBench(t, pc("a", "FX1", j8))
	a, logPath := engineApp(t, nil)
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName = "http://127.0.0.1:1", "tok", "Studio" })
	told := func(q string) (v toldView, code int) {
		t.Helper()
		w := httptest.NewRecorder()
		a.handleTold(w, httptest.NewRequest("GET", "/api/told?"+q, nil))
		_ = json.Unmarshal(w.Body.Bytes(), &v)
		return v, w.Code
	}
	fresh, _ := told("engine=fake")
	if !fresh.Fresh || !strings.Contains(fresh.Note, "Fake Flash") || !strings.Contains(fresh.Lines, "it's ") || !strings.Contains(fresh.Lines, "\n\n[Chimera: you run on Studio") || len(fresh.Tools) < 15 {
		t.Errorf("a new chat's: %+v", fresh)
	}
	gen, err := a.gens.Start(chatReq{Message: "echo hello", Model: "engine:fake", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	sess, _ := a.sessions.Get(gen.sessionID)
	v, _ := told("engine=engine:fake&chat=" + sess.ID)
	req := lastRequest(t, logPath)
	msgs := req["messages"].([]any)
	if got := msgs[0].(map[string]any)["content"].(string); v.Note != got || v.Note != fresh.Note || v.Fresh || v.Older {
		t.Errorf("its engine got\n%.300s\nand the person reads\n%.300s (fresh %v, older %v)", got, v.Note, v.Fresh, v.Older)
	}
	if got := msgs[1].(map[string]any)["content"].(string); got != "echo hello\n\n"+v.Lines {
		t.Errorf("with the message went\n%s\nand the person reads\n%s", got, v.Lines)
	}
	names := map[string]bool{}
	for _, d := range req["tools"].([]any) {
		names[d.(map[string]any)["function"].(map[string]any)["name"].(string)] = true
	}
	for _, x := range v.Tools {
		if !names[x.Name] || x.What == "" {
			t.Errorf("a tool its engine hasn't: %+v", x)
		}
		delete(names, x.Name)
	}
	if len(names) > 0 {
		t.Errorf("tools the person doesn't read of: %v", names)
	}
	if again, _ := a.sessions.Get(sess.ID); again.Start.Note != sess.Start.Note || len(again.Messages) != len(sess.Messages) {
		t.Error("reading it changed the chat")
	}
	// A chat with a model that has no tools, one from before notes, and one that's gone.
	if v, _ := told(""); !v.Fresh || !strings.Contains(v.Note, "Chimera") || len(v.Tools) > 0 || strings.Contains(v.Lines, "you run on") {
		t.Errorf("a new chat without an engine: %+v", v)
	}
	old := a.sessions.New()
	old.Messages = []SessionMessage{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "hello"}}
	if err := a.sessions.Save(old); err != nil {
		t.Fatal(err)
	}
	if v, _ := told("chat=" + old.ID); v.Note != "" || v.Lines != "" || v.Fresh {
		t.Errorf("a chat from before notes: %+v", v)
	}
	if _, code := told("chat=nothere"); code != 404 {
		t.Errorf("a chat that's gone: %d", code)
	}
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token = "", "" })
	if v, _ := told("engine=fake&no_web=1&no_notes=1"); !v.Fresh || v.Note == "" {
		t.Errorf("a new one kept off the web: %+v", v)
	}
}

// The dialog that shows it (testdata/web_told_test.js).
func TestThePageShowsWhatAModelIsTold(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	if out, err := exec.Command(node, "testdata/web_told_test.js").CombinedOutput(); err != nil {
		t.Fatalf("%s\n%v", out, err)
	}
}
