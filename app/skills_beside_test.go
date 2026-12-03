package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A skill's files go beside the page it starts (skills_beside.go): the Duo skills'
// duo.js, put into the chat's folder (made when the chat has none) for an Ollama chat
// that calls the skill and for an engine that reads it, never over a file of someone's.
func TestASkillsFilesGoBesideItsPage(t *testing.T) {
	duo, err := os.ReadFile("skills/duo-game/assets/duo.js")
	if err != nil {
		t.Fatal(err)
	}
	if other, err := os.ReadFile("skills/duo-3d/assets/duo.js"); err != nil || !bytes.Equal(other, duo) {
		t.Fatalf("duo-game and duo-3d carry different copies of duo.js (%v)", err)
	}
	for _, n := range []string{"duo-game", "duo-3d"} {
		page, err := os.ReadFile("skills/" + n + "/templates/" + n + ".html")
		if err != nil || !strings.Contains(string(page), `<script src="duo.js"></script>`) || strings.Contains(string(page), "function duoLayout") {
			t.Fatalf("%s's template should load duo.js, not hold it (%v)", n, err)
		}
		sk, err := readSkillDir("skills/" + n)
		if err != nil || sk.Problem != "" || len(sk.Beside) != 1 || sk.Beside[0] != "duo.js" {
			t.Fatalf("%s: %v %+v", n, err, sk)
		}
	}

	// A SKILL.md that puts beside its pages a file its assets/ lacks can't be used.
	for _, beside := range []string{"missing.js", "../duo.js", ".hidden.js"} {
		dir := filepath.Join(t.TempDir(), "beta")
		os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
		os.WriteFile(filepath.Join(dir, "assets", "duo.js"), duo, 0o644)
		os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: beta\ndescription: A test.\nmetadata:\n  beside: duo.js, "+beside+"\n---\n\n# Beta\n"), 0o644)
		sk, err := readSkillDir(dir)
		if err != nil || !strings.Contains(sk.Problem, "puts "+beside+" beside its pages, but its assets/ has no file of that name") {
			t.Fatalf("beside %s: %v %q", beside, err, sk.Problem)
		}
	}

	// Put once, left alone when it's the same, an older copy of it brought up to date,
	// and someone's own file of that name, or a link, left as it is.
	game, _ := readSkillDir("skills/duo-game")
	folder := t.TempDir()
	if put, err := putBeside(*game, folder); err != nil || len(put) != 1 {
		t.Fatalf("put %v: %v", put, err)
	}
	dst := filepath.Join(folder, "duo.js")
	if got, _ := os.ReadFile(dst); !bytes.Equal(got, duo) {
		t.Fatal("duo.js wasn't put as it is")
	}
	if put, err := putBeside(*game, folder); err != nil || len(put) != 1 {
		t.Fatalf("the same again: %v %v", put, err)
	}
	first, _, _ := bytes.Cut(duo, []byte("\n"))
	os.WriteFile(dst, append(append([]byte{}, first...), "\n// an older Duo block\n"...), 0o644)
	if _, err := putBeside(*game, folder); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dst); !bytes.Equal(got, duo) {
		t.Fatal("an older copy wasn't brought up to date")
	}
	os.WriteFile(dst, []byte("// my own duo.js\n"), 0o644)
	if _, err := putBeside(*game, folder); err == nil || !strings.Contains(err.Error(), "has a duo.js of its own") {
		t.Fatalf("someone's own: %v", err)
	}
	if got, _ := os.ReadFile(dst); string(got) != "// my own duo.js\n" {
		t.Fatal("someone's own duo.js was written over")
	}
	os.Remove(dst)
	outside := filepath.Join(t.TempDir(), "elsewhere.js")
	os.WriteFile(outside, []byte("x"), 0o644)
	os.Symlink(outside, dst)
	if _, err := putBeside(*game, folder); err == nil || !strings.Contains(err.Error(), "isn't a plain file") {
		t.Fatalf("a link: %v", err)
	}
	if got, _ := os.ReadFile(outside); string(got) != "x" {
		t.Fatal("the file a link led to was written over")
	}

	// An Ollama chat that calls /duo-game: the chat gets a folder with duo.js, and the
	// line says so; Write again keeps both.
	t.Setenv("HOME", t.TempDir())
	o := newSkillOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	a.skills.installBuiltins()
	send := func(req chatReq) (*Session, string) {
		t.Helper()
		req.Model, req.Here = "qwen3:14b", true
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		sent := o.lastChat()
		return s, sent[len(sent)-1].Content
	}
	s, sent := send(chatReq{Message: "/duo-game a game where a bee collects flowers"})
	if s.Folder == "" || !strings.HasPrefix(s.Folder, filepath.Join(os.Getenv("HOME"), "Documents", "Chimera")+string(filepath.Separator)) &&
		!strings.HasPrefix(s.Folder, filepath.Join(os.Getenv("HOME"), "Chimera")+string(filepath.Separator)) {
		t.Fatalf("the chat's folder: %q", s.Folder)
	}
	if got, err := os.ReadFile(filepath.Join(s.Folder, "duo.js")); err != nil || !bytes.Equal(got, duo) {
		t.Fatalf("duo.js beside the page: %v", err)
	}
	words := besideWords([]string{"duo.js"})
	if !strings.Contains(sent, "## The skill duo-game") || !strings.Contains(sent, words) || !strings.Contains(s.Messages[0].SkillLine, words) {
		t.Fatalf("the message went as %q", sent)
	}
	os.Remove(filepath.Join(s.Folder, "duo.js"))
	_, again := send(chatReq{SessionID: s.ID, Regenerate: true})
	if again != sent {
		t.Fatalf("Write again sent %q", again)
	}
	// A chat with a folder of its own keeps it, and gets duo.js there.
	mine := t.TempDir()
	s2, _ := send(chatReq{Message: "/duo-game a racing game", Folder: mine})
	if s2.Folder != mine {
		t.Fatalf("the chat's own folder became %q", s2.Folder)
	}
	if _, err := os.Stat(filepath.Join(mine, "duo.js")); err != nil {
		t.Fatalf("duo.js in the chat's own folder: %v", err)
	}

	// An engine reading the skill gets it beside its page, once a reply, and a folder
	// made for the chat when it has none.
	ctx := context.Background()
	ef := t.TempDir()
	ts := &toolSet{app: a, set: toolSetSkills, folder: ef}
	out, _, failed := ts.run(ctx, "read_skill", json.RawMessage(`{"name":"duo-game"}`))
	if failed || !strings.Contains(out, words) {
		t.Fatalf("its notes: %s", out)
	}
	if _, err := os.Stat(filepath.Join(ef, "duo.js")); err != nil {
		t.Fatal("the engine's chat got no duo.js")
	}
	if out, _, _ := ts.run(ctx, "read_skill", json.RawMessage(`{"name":"duo-game","file":"templates/duo-game.html"}`)); strings.Contains(out, words) || !strings.Contains(out, `<script src="duo.js"></script>`) {
		t.Fatalf("its template, after its notes: %s", out[:min(400, len(out))])
	}
	made := filepath.Join(t.TempDir(), "made")
	ts = &toolSet{app: a, set: toolSetSkills, makeFolder: func() (string, error) { return made, os.MkdirAll(made, 0o755) }}
	if out, _, _ := ts.run(ctx, "read_skill", json.RawMessage(`{"name":"duo-game","file":"templates/duo-game.html"}`)); !strings.Contains(out, words) || ts.folder != made {
		t.Fatalf("its template first, in a chat with no folder: %s", out[:min(400, len(out))])
	}
	ts = &toolSet{app: a, set: toolSetSkills}
	if out, _, _ := ts.run(ctx, "read_skill", json.RawMessage(`{"name":"duo-game"}`)); !strings.Contains(out, `This chat has no folder, so the skill's duo.js isn't beside the page: read it with read_skill (file "assets/duo.js")`) {
		t.Fatalf("no folder at all: %s", out)
	}
}
