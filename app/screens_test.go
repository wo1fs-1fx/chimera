package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// The chat's folder's notes file, seen and changed from Session (notes_file.go): the
// one folderNotes reads, written whole as typed, never through a link, and none for a
// chat with no folder.
func TestTheFoldersNotesFileFromSession(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	folder := t.TempDir()
	sess := saveChat(t, a.sessions, "site", "make a site")
	sess.Folder = folder
	a.sessions.Save(sess)
	path := "/api/sessions/" + sess.ID + "/notes-file"
	view := func(b []byte) notesFileView {
		var v notesFileView
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
		return v
	}

	code, b := notesCall(t, srv, "GET", path, nil)
	if v := view(b); code != 200 || v.Exists || v.Name != "CHIMERA.md" || v.Folder != folder {
		t.Fatalf("no file yet: %d %+v", code, v)
	}
	// Written as typed: blank lines kept, a zero-width space and a CR taken out.
	code, b = notesCall(t, srv, "PUT", path, map[string]string{"text": "Project: Acme\r\n\n\nPages in site/​"})
	if v := view(b); code != 200 || !v.Exists || v.Name != "CHIMERA.md" || v.Text != "Project: Acme\n\n\nPages in site/" {
		t.Fatalf("saving it: %d %+v", code, v)
	}
	if got, _ := os.ReadFile(filepath.Join(folder, "CHIMERA.md")); string(got) != "Project: Acme\n\n\nPages in site/" {
		t.Fatalf("on disk: %q", got)
	}
	if name, text, _ := folderNotes(folder); name != "CHIMERA.md" || !strings.Contains(text, "Pages in site/") {
		t.Fatalf("a chat would read %q: %q", name, text)
	}

	// The file a chat reads is the one changed: AGENTS.md when there's no CHIMERA.md,
	// with CLAUDE.md there too but later in the order.
	other := t.TempDir()
	os.WriteFile(filepath.Join(other, "AGENTS.md"), []byte("old"), 0o600)
	os.WriteFile(filepath.Join(other, "CLAUDE.md"), []byte("claude"), 0o644)
	// CHIMERA.md as a link to a file outside: not read, and not written through.
	outside := filepath.Join(t.TempDir(), "secret.md")
	os.WriteFile(outside, []byte("keep me"), 0o644)
	os.Symlink(outside, filepath.Join(other, "CHIMERA.md"))
	sess2 := saveChat(t, a.sessions, "game", "make a game")
	sess2.Folder = other
	a.sessions.Save(sess2)
	p2 := "/api/sessions/" + sess2.ID + "/notes-file"
	code, b = notesCall(t, srv, "GET", p2, nil)
	if v := view(b); code != 200 || v.Name != "AGENTS.md" || v.Text != "old" || v.Others != "CLAUDE.md" {
		t.Fatalf("the file it reads: %d %+v", code, v)
	}
	if code, b = notesCall(t, srv, "PUT", p2, map[string]string{"text": "new"}); code != 200 || view(b).Name != "AGENTS.md" {
		t.Fatalf("saving AGENTS.md: %d %s", code, b)
	}
	if got, _ := os.ReadFile(filepath.Join(other, "AGENTS.md")); string(got) != "new" {
		t.Fatalf("AGENTS.md has %q", got)
	}
	if st, _ := os.Stat(filepath.Join(other, "AGENTS.md")); st.Mode().Perm() != 0o600 {
		t.Fatalf("its mode became %v", st.Mode().Perm())
	}
	if got, _ := os.ReadFile(outside); string(got) != "keep me" {
		t.Fatalf("the link's target changed: %q", got)
	}

	// One saved by an older editor isn't given to be changed: its é would be lost.
	os.WriteFile(filepath.Join(other, "AGENTS.md"), []byte("Caf\xe9 Acme"), 0o600)
	if code, b = notesCall(t, srv, "GET", p2, nil); code != 409 || !strings.Contains(string(b), "AGENTS.md is in an older text encoding") {
		t.Fatalf("a file that isn't UTF-8: %d %s", code, b)
	}

	// Nor is one Chimera can't read, which would show as empty: it isn't written over either.
	mine := filepath.Join(other, "AGENTS.md")
	if err := os.Chmod(mine, 0); err != nil {
		t.Fatal(err)
	}
	code, b = notesCall(t, srv, "GET", p2, nil)
	if v := view(b); code != 200 || !v.Exists || v.Text != "" || !strings.HasPrefix(v.Unread, "Chimera can't read AGENTS.md there") {
		t.Errorf("one it can't read: %d %+v", code, v)
	}
	if code, b = notesCall(t, srv, "PUT", p2, map[string]string{"text": "mine"}); code != 409 || !strings.Contains(string(b), "Chimera can't read AGENTS.md there") {
		t.Errorf("writing over it: %d %s", code, b)
	}
	os.Chmod(mine, 0o600)
	if got, _ := os.ReadFile(mine); string(got) != "Caf\xe9 Acme" {
		t.Errorf("what was in it: %q", got)
	}

	if code, _ = notesCall(t, srv, "PUT", path, map[string]string{"text": strings.Repeat("x", notesFileMax+1)}); code != 409 {
		t.Fatalf("over 100 KB: %d", code)
	}
	bare := saveChat(t, a.sessions, "loose", "hi")
	if code, b = notesCall(t, srv, "PUT", "/api/sessions/"+bare.ID+"/notes-file", map[string]string{"text": "x"}); code != 409 || !strings.Contains(string(b), "no folder") {
		t.Fatalf("a chat with no folder: %d %s", code, b)
	}
	if code, b = notesCall(t, srv, "GET", "/api/sessions/"+bare.ID+"/notes-file", nil); code != 200 || view(b).Exists {
		t.Fatalf("reading for a chat with no folder: %d %s", code, b)
	}
	if code, _ = notesCall(t, srv, "PUT", "/api/sessions/nope/notes-file", map[string]string{"text": "x"}); code != 404 {
		t.Fatalf("no such chat: %d", code)
	}
}

// Models → On this computer → Remove: Ollama's delete for that model, after it's let go,
// and it's gone from the list; a model that isn't there and a missing name are refused.
func TestRemovingAModel(t *testing.T) {
	var mu sync.Mutex
	models := []string{"qwen3:14b", "gemma4:12b"}
	var deleted, unloaded []string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == "/api/version":
			w.Write([]byte(`{"version":"0.40.1"}`))
		case r.URL.Path == "/api/tags":
			var list []map[string]any
			for _, m := range models {
				list = append(list, map[string]any{"name": m, "model": m, "size": 9000000000, "digest": m, "details": map[string]any{"parameter_size": "14B"}})
			}
			json.NewEncoder(w).Encode(map[string]any{"models": list})
		case r.URL.Path == "/api/show":
			w.Write([]byte(`{"capabilities":["completion"],"model_info":{"qwen3.context_length":40960}}`))
		case r.URL.Path == "/api/ps":
			w.Write([]byte(`{"models":[]}`))
		case r.URL.Path == "/api/generate":
			var req struct{ Model string }
			json.NewDecoder(r.Body).Decode(&req)
			unloaded = append(unloaded, req.Model)
			w.Write([]byte(`{"done":true}`))
		case r.URL.Path == "/api/delete" && r.Method == "DELETE":
			var req struct{ Model, Name string }
			json.NewDecoder(r.Body).Decode(&req)
			for i, m := range models {
				if m == req.Model && m == req.Name {
					models = append(models[:i], models[i+1:]...)
					deleted = append(deleted, m)
					w.Write([]byte(`{}`))
					return
				}
			}
			w.WriteHeader(404)
			w.Write([]byte(`{"error":"model not found"}`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(fake.Close)
	a := NewApp(t.TempDir(), 0, 0, fake.URL)
	a.ollama = NewOllamaMonitor(a, fake.URL)
	a.ollama.check()
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)

	if code, b := notesCall(t, srv, "POST", "/api/ollama/remove", map[string]string{"name": "qwen3:14b"}); code != 200 || !strings.Contains(string(b), `"removed":"qwen3:14b"`) {
		t.Fatalf("removing it: %d %s", code, b)
	}
	mu.Lock()
	if strings.Join(deleted, ",") != "qwen3:14b" || strings.Join(unloaded, ",") != "qwen3:14b" {
		t.Fatalf("Ollama was asked to delete %v after unloading %v", deleted, unloaded)
	}
	mu.Unlock()
	for _, m := range a.ollama.State().Models {
		if m.Name == "qwen3:14b" {
			t.Fatal("it's still listed")
		}
	}
	if code, _ := notesCall(t, srv, "POST", "/api/ollama/remove", map[string]string{"name": "qwen3:14b"}); code != 404 {
		t.Fatalf("removing it twice: %d", code)
	}
	if code, _ := notesCall(t, srv, "POST", "/api/ollama/remove", map[string]string{"name": " "}); code != 400 {
		t.Fatalf("no name: %d", code)
	}
}

// A model picked under this computer in the model picker runs in its own Ollama even in a
// network (here), with no "couldn't reach the network" detour through a hub.
func TestAChatPickedHereRunsOnThisComputer(t *testing.T) {
	o := newChatOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.ollama.check()
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token = "127.0.0.1:1", "tok" }) // a network whose hub can't be reached

	gen, err := a.gens.Start(chatReq{Message: "hello", Model: "gemma4:12b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	sess, _ := a.sessions.Get(gen.sessionID)
	reply := sess.Messages[len(sess.Messages)-1]
	if reply.Status != "" || reply.Content != "ok" || !reply.Local || reply.Model != "gemma4:12b" || reply.Note != "" {
		t.Fatalf("here: %+v", reply)
	}
	// Without it the same message goes to the network first, and says so when it can't.
	g2, _ := a.gens.Start(chatReq{SessionID: gen.sessionID, Message: "again", Model: "gemma4:12b"})
	waitSaved(t, a, g2)
	sess, _ = a.sessions.Get(gen.sessionID)
	if r := sess.Messages[len(sess.Messages)-1]; !strings.Contains(r.Note, "Couldn't reach the network") {
		t.Fatalf("through the network: %+v", r)
	}
}

// Somebody whose only model is one outside Ollama writes a chat without picking it: they're told of it, rather than to
// download a model.
func TestAChatWithNothingInOllamaIsToldOfTheEngineHere(t *testing.T) {
	dir := t.TempDir()
	model := filepath.Join(dir, "big.gguf")
	if err := os.WriteFile(model, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := NewApp(dir, 0, 0, "http://127.0.0.1:1")
	chat := submitReq{Messages: []ChatMessage{{Role: "user", Content: "hi"}}, NeedCtx: 100, NoShift: true}
	said := func(req submitReq) string {
		return a.runLocalPrompt(context.Background(), req, "", func(genEvent) {}).Error
	}
	const off = "Ollama isn't running on this computer, and you're not in a network yet."
	if got := said(chat); got != off {
		t.Errorf("with no engine: %q", got)
	}
	engines := fmt.Sprintf(`[{"id":"gone","name":"Gone","command":["/nowhere/run"],"port":8081,"model_paths":["/nowhere/a.gguf"]},
		{"id":"big","name":"My Big One","command":["/nowhere/run"],"port":8082,"model_paths":[%q]}]`, model)
	if err := os.WriteFile(filepath.Join(dir, "engines.json"), []byte(engines), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := said(chat); got != off+" Pick My Big One under the message box: it doesn't need Ollama." {
		t.Errorf("with an engine: %q", got)
	}
	a.ollama.mu.Lock()
	a.ollama.client, a.ollama.state.Status = NewOllamaClient(onlyItsVersion(t)), "running"
	a.ollama.mu.Unlock()
	if got := said(chat); got != "This computer has no chat model that fits. Pick My Big One under the message box: it doesn't need Ollama." {
		t.Errorf("with an Ollama that has no model: %q", got)
	}
	task := chat
	task.NoShift = false // a long task's step: engines don't write those
	if got := said(task); got != "This computer has no chat model that fits. Download one in Models." {
		t.Errorf("a long task's: %q", got)
	}
}
