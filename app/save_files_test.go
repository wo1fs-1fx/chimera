package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSavedFilesKeepTheirPathsInsideTheChatsFolder(t *testing.T) {
	for p, want := range map[string]string{
		"src/main.js": "src/main.js", "./src//main.js": "src/main.js", `src\main.js`: "src/main.js",
		"Start Game.command": "Start Game.command", " index.html ": "index.html", "models/maps/map_x.glb": "models/maps/map_x.glb",
	} {
		if got, err := cleanSavePath(p); err != nil || got != want {
			t.Errorf("%q: %q, %v", p, got, err)
		}
	}
	for _, p := range []string{"", "/etc/passwd", "~/x.js", "C:/x.js", "../x.js", "src/../../x.js", ".env", "src/.git/config",
		"a:b.js", "what?.js", "src/ main.js", "#1.js", strings.Repeat("a", 101) + ".js", strings.Repeat("a/", 17) + "x.js"} {
		if got, err := cleanSavePath(p); err == nil {
			t.Errorf("%q accepted as %q", p, got)
		}
	}
}

func TestSavingAMessagesFilesIntoItsFolder(t *testing.T) {
	root, a := t.TempDir(), &App{dataDir: t.TempDir()}
	folder := filepath.Join(root, "chat")
	os.MkdirAll(folder, 0o755)
	read := func(p string) string { b, _ := os.ReadFile(filepath.Join(folder, p)); return string(b) }
	mode := func(p string) os.FileMode { st, _ := os.Stat(filepath.Join(folder, p)); return st.Mode().Perm() }
	files := []saveFile{
		{Path: "index.html", Content: "<!doctype html>\n"},
		{Path: "src/main.js", Content: "main()\n"},
		{Path: "Start Game.command", Content: "#!/bin/bash\n", Run: true},
		{Path: "src/app.js", Content: "x\n", Run: true}, // not a script: it isn't made runnable
	}
	statuses := func(rs []saveResult) string {
		var s []string
		for _, r := range rs {
			s = append(s, r.Status)
		}
		return strings.Join(s, " ")
	}

	// A dry run says what saving would do, and writes nothing.
	if got := statuses(a.saveChatFiles(folder, files, true)); got != "new new new new" {
		t.Fatalf("dry run: %s", got)
	}
	if entries, _ := os.ReadDir(folder); len(entries) != 0 {
		t.Fatalf("a dry run wrote %d things", len(entries))
	}
	if got := statuses(a.saveChatFiles(folder, files, false)); got != "saved saved saved saved" {
		t.Fatalf("save: %s", got)
	}
	if read("src/main.js") != "main()\n" || read("Start Game.command") != "#!/bin/bash\n" {
		t.Fatal("the files don't hold what was sent")
	}
	if mode("index.html") != 0o644 || mode("src/app.js") != 0o644 || mode("Start Game.command") != 0o755 {
		t.Fatalf("modes %v %v %v", mode("index.html"), mode("src/app.js"), mode("Start Game.command"))
	}
	if left, _ := filepath.Glob(filepath.Join(folder, "*", ".chimera-save-*")); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}

	// The same again; a different file there is replaced only when asked.
	if got := statuses(a.saveChatFiles(folder, files, true)); got != "same same same same" {
		t.Fatalf("again: %s", got)
	}
	changed := []saveFile{{Path: "src/main.js", Content: "main(2)\n"}}
	if r := a.saveChatFiles(folder, changed, true)[0]; r.Status != "changed" || r.Lines != 1 {
		t.Fatalf("changed, dry: %+v", r)
	}
	if r := a.saveChatFiles(folder, changed, false)[0]; r.Status != "skipped" || read("src/main.js") != "main()\n" {
		t.Fatalf("replaced without being asked: %+v", r)
	}
	changed[0].Replace = true
	if r := a.saveChatFiles(folder, changed, false)[0]; r.Status != "saved" || read("src/main.js") != "main(2)\n" {
		t.Fatalf("not replaced when asked: %+v", r)
	}
	// A replaced script may still run; one asked to run with the same bytes is let run.
	if r := a.saveChatFiles(folder, []saveFile{{Path: "Start Game.command", Content: "#!/bin/bash\necho 2\n", Replace: true}}, false)[0]; r.Status != "saved" || mode("Start Game.command") != 0o755 {
		t.Fatalf("replaced script: %+v %v", r, mode("Start Game.command"))
	}
	// A Windows batch file gets Windows' line ends, and is the same after that.
	bat := []saveFile{{Path: "Start Game.bat", Content: "@echo off\npause\n"}}
	if r := a.saveChatFiles(folder, bat, false)[0]; r.Status != "saved" || read("Start Game.bat") != "@echo off\r\npause\r\n" {
		t.Fatalf("bat: %+v %q", r, read("Start Game.bat"))
	}
	if r := a.saveChatFiles(folder, bat, true)[0]; r.Status != "same" {
		t.Fatalf("bat again: %+v", r)
	}
	os.WriteFile(filepath.Join(folder, "go.sh"), []byte("echo\n"), 0o644)
	if r := a.saveChatFiles(folder, []saveFile{{Path: "go.sh", Content: "echo\n", Run: true}}, false)[0]; r.Status != "same" || !r.Runs || mode("go.sh") != 0o755 {
		t.Fatalf("let run: %+v %v", r, mode("go.sh"))
	}

	// Refused: out through a link, a link where the file goes, a file in the way, a
	// folder of that name, two files whose names differ only in case, hidden, up.
	outside := filepath.Join(root, "outside")
	os.MkdirAll(outside, 0o755)
	os.Symlink(outside, filepath.Join(folder, "out"))
	os.Symlink(filepath.Join(outside, "t.txt"), filepath.Join(folder, "link.txt"))
	os.MkdirAll(filepath.Join(folder, "dir.js"), 0o755)
	bad := []saveFile{{Path: "out/x.js"}, {Path: "out/deeper/x.js"}, {Path: "link.txt"}, {Path: "index.html/x.js"}, {Path: "dir.js"},
		{Path: "a/B.js"}, {Path: "a/b.js"}, {Path: ".env"}, {Path: "../x.js"}}
	for _, dry := range []bool{true, false} {
		got := a.saveChatFiles(folder, bad, dry)
		for i, r := range got {
			if want := "refused"; (i == 5) != (r.Status != want) { // a/B.js is fine; its twin a/b.js isn't
				t.Errorf("dry %v, %s: %+v", dry, bad[i].Path, r)
			}
		}
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatalf("wrote outside the chat's folder: %v", entries)
	}

	// A chat with no folder yet: a dry run calls everything new.
	if got := statuses(a.saveChatFiles("", files, true)); got != "new new new new" {
		t.Fatalf("no folder: %s", got)
	}
}

func TestSaveFilesMakesAChatItsFolder(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "Documents"), 0o755)
	t.Setenv("HOME", home)
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	sess := a.sessions.New()
	sess.Title = "My game"
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	a.chatRoutes(mux)
	post := func(id, body string) (int, map[string]any) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/sessions/"+id+"/save-files", strings.NewReader(body)))
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	file := `[{"path":"index.html","content":"<p>hi</p>\n"}]`
	code, out := post(sess.ID, `{"dry":true,"files":`+file+`}`)
	if code != 200 || out["folder"] != "" || out["made"] != false || out["results"].([]any)[0].(map[string]any)["status"] != "new" {
		t.Fatalf("dry run: %d %v", code, out)
	}
	if _, err := os.Stat(filepath.Join(home, "Documents", "Chimera", "My game")); err == nil {
		t.Fatal("a dry run made the folder")
	}
	code, out = post(sess.ID, `{"files":`+file+`}`)
	want := filepath.Join(home, "Documents", "Chimera", "My game")
	if code != 200 || out["folder"] != want || out["made"] != true {
		t.Fatalf("save: %d %v", code, out)
	}
	if b, _ := os.ReadFile(filepath.Join(want, "index.html")); string(b) != "<p>hi</p>\n" {
		t.Fatalf("index.html holds %q", b)
	}
	if s, _ := a.sessions.Get(sess.ID); s.Folder != want {
		t.Fatalf("the chat's folder is %q", s.Folder)
	}
	if code, _ := post("nosuchchat01", `{"files":`+file+`}`); code != 404 {
		t.Fatalf("an unknown chat: %d", code)
	}
	if code, _ := post(sess.ID, `{"files":[]}`); code != 400 {
		t.Fatalf("no files: %d", code)
	}
}
