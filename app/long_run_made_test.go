package main

import (
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// What a run made shows under its block (long_run_made.go).

// madeFolder is a script's folder with a scene in it.
func madeFolder(t *testing.T, page string) string {
	t.Helper()
	dir := t.TempDir()
	for name, words := range map[string]string{"index.html": page, "parts/boat.js": "boat", ".git/config": "hidden", "parts/.DS_Store": "hidden"} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(words), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "film"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "film", "dawn.png"), pngOf(t, image.NewRGBA(image.Rect(0, 0, 4, 3))), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "private.txt")
	if err := os.WriteFile(outside, []byte("not its own"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(outside, filepath.Join(dir, "link.txt"))
	return dir
}

func words(t *testing.T, parts ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(parts...))
	if err != nil {
		return "none"
	}
	return string(b)
}

func TestWhatARunMadeShowsUnderIt(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.Mkdir(filepath.Join(home, "Documents"), 0o755); err != nil {
		t.Fatal(err)
	}
	a, srv, _, _ := chatServer(t)
	run := aRun(t, a, "", RunPhase{Name: "Plan"})
	bring := func(want int, body map[string]any) string {
		t.Helper()
		code, _, b := call(t, srv, "PATCH", "/api/runs/"+run, body, true)
		if code != want {
			t.Fatalf("%v: %d %s", body, code, b)
		}
		return string(b)
	}
	dir := madeFolder(t, "<!doctype html><title>One</title>")
	bring(200, map[string]any{"made": map[string]any{"folder": dir, "show": []string{"index.html", "film/dawn.png"}}, "text": "A harbour at dawn.", "state": "done"})
	s, err := a.sessions.Get(run)
	if err != nil {
		t.Fatal(err)
	}
	m, r := s.Messages[1], longRunOf(s)
	if got, _ := filepath.EvalSymlinks(filepath.Join(home, "Documents", "Chimera", "A harbour at dawn")); s.Folder == "" || got == "" || r.Folder != got {
		t.Fatalf("the chat's folder is %q, the run's %q", s.Folder, r.Folder)
	}
	if s.Start == nil {
		t.Error("its chat is one from before notes: an engine that goes on there gets no tools")
	}
	if !slices.Equal(m.Pages, []string{"index.html"}) || len(m.Files) != 1 || m.Files[0].Path != "film/dawn.png" || m.Files[0].MIME != "image/png" || m.Files[0].Width != 4 || r.Made != 1 || r.State != "done" || m.Content != "A harbour at dawn." {
		t.Errorf("%+v, pages %v, files %+v", r, m.Pages, m.Files)
	}
	if words(t, s.Folder, "index.html") != "<!doctype html><title>One</title>" || words(t, s.Folder, "parts", "boat.js") != "boat" {
		t.Error("the scene's files aren't in the chat's folder")
	}
	for _, p := range []string{".git/config", "parts/.DS_Store", "link.txt"} {
		if _, err := os.Lstat(filepath.Join(s.Folder, filepath.FromSlash(p))); err == nil {
			t.Errorf("%s was copied", p)
		}
	}
	if l, _ := filepath.Glob(filepath.Join(s.Folder, "*", ".chimera*")); len(l) > 0 {
		t.Errorf("left there: %v", l)
	}
	code, _, b := call(t, srv, "POST", "/api/preview", map[string]string{"session_id": run, "path": "index.html"}, true)
	var shown struct{ URL string }
	if json.Unmarshal(b, &shown); code != 200 || shown.URL == "" {
		t.Fatalf("the page can't be shown: %d %s", code, b)
	}
	if code, _, b = call(t, srv, "GET", strings.TrimSuffix(shown.URL, "index.html")+"parts/boat.js", nil, false); code != 200 || string(b) != "boat" {
		t.Errorf("nor find what it loads: %d %s", code, b)
	}

	// The next version takes the place of the one before. What you put there stays, and the script's folder may go.
	picture := a.sessions.FilePath(run, m.Files[0].ID)
	if err := os.WriteFile(filepath.Join(s.Folder, "notes.txt"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html><title>Two</title>"), 0o644); err != nil {
		t.Fatal(err)
	}
	bring(200, map[string]any{"made": map[string]any{"folder": dir}, "text": "A harbour at dawn."})
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	next, _ := a.sessions.Get(run)
	if m = next.Messages[1]; next.Folder != s.Folder || words(t, s.Folder, "index.html") != "<!doctype html><title>Two</title>" || words(t, s.Folder, "notes.txt") != "mine" || !slices.Equal(m.Pages, []string{"index.html"}) || len(m.Files) != 0 || longRunOf(next).Made != 2 {
		t.Errorf("the second version: %+v in %s, pages %v, files %v", longRunOf(next), next.Folder, m.Pages, m.Files)
	}
	if _, err := os.Stat(picture); err == nil {
		t.Error("the first version's picture is still kept")
	}
	if !next.Updated.Equal(s.Updated) {
		t.Error("the run was over, and its chat moved to the top of the list")
	}

	// Whoever writes on in that chat has a model that knows where the scene is.
	msgs := append(slices.Clone(next.Messages), SessionMessage{Role: "user", Content: "Make the sea calmer."})
	for what, h := range map[string][]ChatMessage{"a chat model": chatHistory(msgs), "an engine": engineHistory(msgs, "x", m.At), "a planner": buildHistory(msgs)} {
		if len(h) != 3 || h[1].Content != "A harbour at dawn.\n\n[Chimera: what came of this run is in this chat's folder, and the person sees it here: index.html.]" {
			t.Errorf("%s hears %+v", what, h)
		}
	}
	if !wrotePage(m) {
		t.Error("a change to the page would go into an older reply's")
	}

	// What isn't there, or isn't its own, changes nothing.
	dir = madeFolder(t, "<!doctype html><title>Three</title>")
	many := make([]string, runMadeShown+1)
	for i := range many {
		many[i] = "index.html"
	}
	for says, made := range map[string]map[string]any{
		"there's no folder at":  {"folder": filepath.Join(dir, "gone")},
		"full path":             {"folder": "parts"},
		"there's no \"x.html\"": {"folder": dir, "show": []string{"x.html"}},
		"there's no \"../":      {"folder": dir, "show": []string{"../private.txt"}},
		"isn't a file in":       {"folder": dir, "show": []string{"parts"}},
		"there's no \"link":     {"folder": dir, "show": []string{"link.txt"}},
		"up to 24":              {"folder": dir, "show": many},
	} {
		if b := bring(409, map[string]any{"made": made, "text": "It's done."}); !strings.Contains(strings.ReplaceAll(b, `\"`, `"`), says) {
			t.Errorf("%v says %s, not %q", made, b, says)
		}
	}
	if now, _ := a.sessions.Get(run); now.Messages[1].Content != "A harbour at dawn." || longRunOf(now).Made != 2 || words(t, s.Folder, "index.html") != "<!doctype html><title>Two</title>" {
		t.Errorf("something of those was done: %+v", now.Messages[1])
	}
	if code, _, _ := call(t, srv, "PATCH", "/api/runs/nope", map[string]any{"made": map[string]any{"folder": dir}}, true); code != 404 {
		t.Errorf("a run that isn't there: %d", code)
	}
}

// A folder you picked for the run's chat isn't written over: what the run made gets one of its own in it.
func TestWhatARunMadeLeavesYourFolderAlone(t *testing.T) {
	a, _, _, _ := chatServer(t)
	run := aRun(t, a, "", RunPhase{Name: "Plan"})
	mine := t.TempDir()
	if err := os.WriteFile(filepath.Join(mine, "index.html"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.sessions.Edit(run, func(s *Session) { s.Folder = mine }); err != nil {
		t.Fatal(err)
	}
	if _, err := a.sessions.Edit(run, func(s *Session) { s.Start = nil }); err != nil { // as one from before 1.5.2
		t.Fatal(err)
	}
	dir := madeFolder(t, "one")
	for _, page := range []string{"one", "two"} {
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(page), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := a.runBrings(t.Context(), run, runBrought{Folder: dir, Show: []string{"index.html", "film/dawn.png"}}); err != nil {
			t.Fatal(err)
		}
		s, _ := a.sessions.Get(run)
		if m := s.Messages[1]; s.Folder != mine || !slices.Equal(m.Pages, []string{"A harbour at dawn/index.html"}) || m.Files[0].Path != "A harbour at dawn/film/dawn.png" || words(t, mine, "index.html") != "mine" || words(t, mine, "A harbour at dawn", "index.html") != page {
			t.Errorf("%s: in %s, pages %v, files %+v, yours is %q", page, s.Folder, m.Pages, m.Files, words(t, mine, "index.html"))
		}
	}
	// A script that writes into the chat's folder itself has nothing to copy.
	own := filepath.Join(mine, "A harbour at dawn")
	if err := a.runBrings(t.Context(), run, runBrought{Folder: own}); err != nil {
		t.Fatal(err)
	}
	if s, _ := a.sessions.Get(run); s.Start == nil || !slices.Equal(s.Messages[1].Pages, []string{"A harbour at dawn/index.html"}) || words(t, own, "index.html") != "two" {
		t.Errorf("from its own folder: %v", s.Messages[1].Pages)
	}
}

// A run from before 1.5.2 in a chat group: with its notes read inside the chats' lock, bringing it something waited for
// itself for good, and no chat of the user's could be opened any more (Dec 28 2026).
func TestAnOlderRunInAGroupIsBroughtWhatItMade(t *testing.T) {
	a, _, _, _ := chatServer(t)
	t.Setenv("HOME", t.TempDir())
	g, err := a.sessions.AddGroup("Scenes")
	if err != nil {
		t.Fatal(err)
	}
	run := aRun(t, a, g.ID, RunPhase{Name: "Plan"})
	if _, err := a.sessions.Edit(run, func(s *Session) { s.Start = nil }); err != nil {
		t.Fatal(err)
	}
	dir, done := madeFolder(t, "one"), make(chan error, 1)
	go func() { done <- a.runBrings(t.Context(), run, runBrought{Folder: dir}) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it waits for itself, and every chat with it")
	}
	s, err := a.sessions.Get(run)
	if err != nil || s.Start == nil || s.Group != g.ID || !slices.Equal(s.Messages[1].Pages, []string{"index.html"}) {
		t.Fatalf("%v: %+v", err, s)
	}
	// One that broke off after its folder was made goes on there, and not in a folder within it.
	if _, err := a.sessions.Edit(run, func(s *Session) { s.Messages[1].Pages, longRunOf(s).Made = nil, 0 }); err != nil {
		t.Fatal(err)
	}
	if err := a.runBrings(t.Context(), run, runBrought{Folder: dir}); err != nil {
		t.Fatal(err)
	}
	again, _ := a.sessions.Get(run)
	if again.Folder != s.Folder || !slices.Equal(again.Messages[1].Pages, []string{"index.html"}) {
		t.Errorf("the second try: %v in %s", again.Messages[1].Pages, again.Folder)
	}
	if folder, to, err := a.runFolder(&Session{ID: aRun(t, a, "", RunPhase{Name: "Plan"}), Title: "Another harbour"}, &LongRun{}); err != nil || folder != to {
		t.Errorf("a new one's folder: %s, %s, %v", folder, to, err)
	} else if l := a.sessions.List(); !slices.ContainsFunc(l, func(x SessionSummary) bool {
		s, _ := a.sessions.Get(x.ID)
		r := longRunOf(s)
		return r != nil && r.Folder == to && r.Made == 0
	}) {
		t.Error("the run doesn't know its folder before all is there")
	}
}

// A folder that holds far more than a run made isn't copied.
func TestARunDoesntCopyAWholeDisk(t *testing.T) {
	dir := t.TempDir()
	if _, err := runCopies(dir, t.TempDir()); err == nil || !strings.Contains(err.Error(), "nothing in that folder") {
		t.Errorf("an empty one: %v", err)
	}
	f, err := os.Create(filepath.Join(dir, "film.mov"))
	if err != nil {
		t.Fatal(err)
	}
	err = f.Truncate(runMadeBytes + 1) // a hole: it takes no room
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runCopies(dir, t.TempDir()); err == nil || !strings.Contains(err.Error(), "more than a run can bring") {
		t.Errorf("one too big: %v", err)
	}
	// The chat's folder may lie in the script's own.
	dir = madeFolder(t, "one")
	to := filepath.Join(dir, "chat")
	if err := os.MkdirAll(to, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(to, "index.html"), []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := runCopies(dir, to)
	if slices.Sort(got); err != nil || !slices.Equal(got, []string{"film/dawn.png", "index.html", "parts/boat.js"}) {
		t.Errorf("%v %v", got, err)
	}
}
