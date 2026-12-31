package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// A 1 × 1 PNG, for scripts and pages to make and load.
const dotPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func sha(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

// toolNamesIn are the names of the tools a logged request offered.
func toolNamesIn(req map[string]any) []string {
	var out []string
	list, _ := req["tools"].([]any)
	for _, x := range list {
		if f, ok := x.(map[string]any)["function"].(map[string]any); ok {
			out = append(out, f["name"].(string))
		}
	}
	return out
}

// Set 1 goes out as it went before set 2 came: its note's words and its definitions,
// byte for byte (hashed from the Nov 27 build, fc1a7d5), so DeepSeek doesn't read a
// chat that started with it again. New chats get set 2, and each set's note tells
// which set it is.
func TestToolSetOneStaysAsItWent(t *testing.T) {
	s := EngineSpec{Name: "Fake Flash"}
	notes := "Notes the person keeps for their chats follow.\n\nAbout the person (their memory, written by them):\n- I model machines in Blender 5.2"
	for n, want := range map[string]string{"": "016c90ed6a90498533af7e53e5426eeef1c9240086ce32f0f1ebdf0beb46714d", notes: "56e97594955f3cb055cf0969986540bdb3c49af6e3fc51410e210a953007f658"} {
		if got := sha(s.modelNoteFor(toolSetRead, n)); got != want {
			t.Errorf("set 1's note changed (notes %q): %s\n%s", n, got, s.modelNoteFor(toolSetRead, n))
		}
		if s.modelNoteV2(true, n) != s.modelNoteFor(toolSetRead, n) {
			t.Error("modelNoteV2 with tools isn't set 1's note")
		}
	}
	if got := sha(s.modelNoteFor(0, "")); got != "f6d1fcaafd6762d262b1cac386ebd2ce544cf2c83e167d01dfd0db542f978902" {
		t.Errorf("the note without tools changed:\n%s", s.modelNoteFor(0, ""))
	}
	if got := sha(string(toolDefsFor(toolSetRead))); got != "1b88a55c9ccfa6f2071eb97f1987276e8f452d3886db8f2af47962996d01cad1" || len(toolDefsFor(toolSetRead)) != 2445 {
		t.Fatalf("set 1's definitions changed: %s, %d bytes", got, len(toolDefsFor(toolSetRead)))
	}
	for set, names := range toolSetNames {
		var defs []struct {
			Type     string `json:"type"`
			Function struct {
				Name       string         `json:"name"`
				Parameters map[string]any `json:"parameters"`
			} `json:"function"`
		}
		if err := json.Unmarshal(toolDefsFor(set), &defs); err != nil {
			t.Fatalf("set %d isn't JSON: %v", set, err)
		}
		var got []string
		for _, d := range defs {
			got = append(got, d.Function.Name)
			if d.Type != "function" || d.Function.Parameters["type"] != "object" {
				t.Errorf("set %d: %s isn't a function with an object of parameters", set, d.Function.Name)
			}
		}
		if !reflect.DeepEqual(got, names) {
			t.Fatalf("set %d offers %v, its names say %v", set, got, names)
		}
	}
	if !strings.HasPrefix(string(engineToolDefsMake), strings.TrimSuffix(string(engineToolDefs), "\n]")) {
		t.Fatal("set 2 doesn't start with set 1's four, as they were")
	}
	if !strings.HasPrefix(string(engineToolDefsSkills), strings.TrimSuffix(string(engineToolDefsMake), "\n]")) {
		t.Fatal("set 3 doesn't start with set 2's eight, as they were")
	}
	if !strings.HasPrefix(string(engineToolDefsEdit), strings.TrimSuffix(string(engineToolDefsSkills), "\n]")) {
		t.Fatal("set 4 doesn't start with set 3's nine, as they were")
	}
	if toolSetVersion != toolSetFacts || toolDefTokens != toolDefTokensFor(toolSetFacts) || toolDefTokensFor(toolSetReach) != toolDefTokensFor(toolSetSurface) || toolDefTokensFor(toolSetSurface) <= toolDefTokensFor(toolSetHands) || toolDefTokensFor(toolSetHands) <= toolDefTokensFor(toolSetPart) || toolDefTokensFor(toolSetPart) <= toolDefTokensFor(toolSetDesk) || toolDefTokensFor(toolSetDesk) <= toolDefTokensFor(toolSetSite) || toolDefTokensFor(toolSetSite) <= toolDefTokensFor(toolSetSteps) || toolDefTokensFor(toolSetSteps) <= toolDefTokensFor(toolSetThink) || toolDefTokensFor(toolSetThink) <= toolDefTokensFor(toolSetJobs) || toolDefTokensFor(toolSetJobs) <= toolDefTokensFor(toolSetPDF) || toolDefTokensFor(toolSetPDF) <= toolDefTokensFor(toolSetScroll) || toolDefTokensFor(toolSetScroll) <= toolDefTokensFor(toolSetWeb) ||
		toolDefTokensFor(toolSetWeb) <= toolDefTokensFor(toolSetAssets) || toolDefTokensFor(toolSetAssets) <= toolDefTokensFor(toolSetEdit) || toolDefTokensFor(toolSetEdit) <= toolDefTokensFor(toolSetSkills) ||
		toolDefTokensFor(toolSetSkills) <= toolDefTokensFor(toolSetMake) || toolDefTokensFor(toolSetMake) <= toolDefTokensFor(toolSetRead) {
		t.Fatalf("new chats: set %d, %d tokens", toolSetVersion, toolDefTokens)
	}
	for set, note := range map[int]string{toolSetRead: s.modelNoteFor(toolSetRead, notes), toolSetMake: s.modelNoteFor(toolSetMake, notes),
		toolSetSkills: s.modelNoteWith(toolSetSkills, []string{"- platformer: a side view platform game"}, notes),
		toolSetEdit:   s.modelNoteWith(toolSetEdit, []string{"- platformer: a side view platform game"}, notes)} {
		if got := toolSetOfNote(note); got != set {
			t.Errorf("set %d's note reads as set %d", set, got)
		}
	}
	if toolSetOfNote("") != toolSetVersion || toolSetOfNote(s.legacyNote()) != toolSetVersion {
		t.Error("a note naming no tools goes with the newest set")
	}
	// Set 2's note names all eight, says what write_file, run_script and check_page do
	// with the folder, and how they stand to Save files.
	note := s.modelNoteFor(toolSetMake, "")
	for _, want := range []string{toolsSentenceMake + ": list_files", "write_file creates or changes a file in the folder", "Chimera keeps the version it replaces",
		"run_script runs a Python script from the folder in a sandbox", "come back in the folder's runs/ folder", "check_page opens a page from the folder in a hidden Chrome",
		"ask_computer hands a job in words", "check what you make before you say it works", "A file you write with write_file is in the folder at once",
		"Chimera offers the person to save a code block"} {
		if !strings.Contains(note, want) {
			t.Errorf("set 2's note lacks %q", want)
		}
	}
	for name, want := range map[string]string{"write_file": "Writing a.js…", "run_script": "Running a.js in the sandbox…", "check_page": "Opening a.js in a hidden browser…", "ask_computer": "Asking another computer…"} {
		if got := toolStatus(name, json.RawMessage(`{"path": "a.js"}`), ""); got != want {
			t.Errorf("%s's status: %q", name, got)
		}
	}
}

// A chat that started with set 1 keeps sending set 1 (its note and its four), and its
// model can't call what came after; updating it moves it to the newest set, as a new
// chat starts with it. The page is told each chat's own set.
func TestAChatKeepsItsToolSet(t *testing.T) {
	folder, _ := toolFolder(t)
	a, logPath := engineApp(t, nil)
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	spec, _ := a.engines.Spec("fake")
	at := time.Now().Add(-time.Hour)
	note := spec.modelNoteFor(toolSetRead, "")
	sess := &Session{ID: randomID(6), Title: "Set one", Created: at, Folder: folder,
		Start:    &ChatStart{Version: noteVersion, At: at, Engine: "fake", Note: note, Tools: toolSetRead, ToolsSince: at},
		Messages: []SessionMessage{{Role: "user", Content: "first", At: at}, {Role: "assistant", Content: "an answer", Model: "Fake Flash", At: at.Add(time.Minute)}}}
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	gen, err := a.gens.Start(chatReq{SessionID: sess.ID, Message: "use write_file made.txt hello", Model: "engine:fake", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	reqs := requests(t, logPath)
	var got, want any
	b, _ := json.Marshal(reqs[0]["tools"])
	json.Unmarshal(b, &got)
	json.Unmarshal(toolDefsFor(toolSetRead), &want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the set 1 chat was offered %v", toolNamesIn(reqs[0]))
	}
	if _, c := msgText(reqs[0]["messages"].([]any)[0]); c != note {
		t.Fatalf("its note went as:\n%s", c)
	}
	s1, _ := a.sessions.Get(sess.ID)
	r := s1.Messages[len(s1.Messages)-1]
	if len(r.Rounds) != 1 || len(r.Rounds[0].Calls) != 1 || r.Rounds[0].Calls[0].Name != "write_file" || !r.Rounds[0].Calls[0].Error ||
		!strings.Contains(r.Rounds[0].Calls[0].Result, `There's no tool called "write_file" in this chat: its tools are list_files, read_file, search_files and look_at`) {
		t.Fatalf("set 1's model wrote a file: %+v", r.Rounds)
	}
	if fileExists(filepath.Join(folder, "made.txt")) {
		t.Fatal("made.txt was written by a chat without write_file")
	}
	if v := a.sessionView(s1); v.ToolSet != toolSetRead || !reflect.DeepEqual(v.ToolNames, toolSetNames[toolSetRead]) ||
		v.NoteTokens != estimateTokens(note)+roomLineTokens+toolDefTokensFor(toolSetRead) {
		t.Fatalf("the page is told %+v", v)
	}

	// Updated: it starts again with the newest set, and its model can write.
	if code, body := notesCall(t, srv, "POST", "/api/sessions/"+sess.ID+"/update-start", nil); code != 200 || !strings.Contains(string(body), `"start"`) {
		t.Fatalf("update: %d %s", code, body)
	}
	g2, _ := a.gens.Start(chatReq{SessionID: sess.ID, Message: "use write_file made.txt hello there", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, g2)
	s2, _ := a.sessions.Get(sess.ID)
	if names := toolNamesIn(lastRequest(t, logPath)); !reflect.DeepEqual(names, s2.Start.ToolNames) || !slices.Contains(names, "write_file") {
		t.Fatalf("the updated chat was offered %v", names)
	}
	if b, err := os.ReadFile(filepath.Join(folder, "made.txt")); err != nil || string(b) != "hello there\n" {
		t.Fatalf("made.txt: %q %v", b, err)
	}
	if c := s2.Messages[len(s2.Messages)-1].Rounds[0].Calls[0]; c.Error || c.Shown != "Wrote `made.txt` (new, 1 line)" {
		t.Fatalf("the write: %+v", c)
	}
	if v := a.sessionView(s2); v.ToolSet != toolSetVersion || !reflect.DeepEqual(v.ToolNames, s2.Start.ToolNames) {
		t.Fatalf("after the update the page is told %+v", v)
	}

	// The engine's own view: what a new chat gets.
	kit := a.startKit(spec.context(), false)
	if v := a.engines.Views()[0]; !reflect.DeepEqual(v.ToolNames, s2.Start.ToolNames) || v.ToolSet != toolSetVersion ||
		v.NoteTokens != estimateTokens(spec.noteFor(kit, true, a.deskFacts(), a.skillIndexFor(toolSetVersion), withDiagrams(diagramsFor(kit), "")))+roomLineTokens+kit.tokens() {
		t.Fatalf("the engine's view: %v, %d", v.ToolNames, v.NoteTokens)
	}
	off, _ := engineApp(t, func(s *EngineSpec) { no := false; s.Tools = &no })
	if v := off.engines.Views()[0]; len(v.ToolNames) != 0 || v.Tools {
		t.Fatalf("with tools off: %v", v.ToolNames)
	}
}

// write_file writes only inside the chat's folder, by Save files' rules, and keeps what
// it replaces outside it.
func TestWriteFileWritesOnlyInsideTheFolderAndKeepsWhatItReplaces(t *testing.T) {
	folder, outside := toolFolder(t)
	data := t.TempDir()
	ts := &toolSet{app: &App{dataDir: data}, engine: "Fake Flash", folder: folder, set: toolSetMake}
	res, shown, bad := toolCall(t, ts, "write_file", `{"path": "site/js/app.js", "content": "let a = 1;\nlet b = 2;\n"}`)
	if bad || res != "Wrote `site/js/app.js` in this chat's folder: a new file, 2 lines (22 bytes)." || shown != "Wrote `site/js/app.js` (new, 2 lines)" {
		t.Fatalf("a new file: %q (%s)", res, shown)
	}
	app := filepath.Join(folder, "site", "js", "app.js")
	if b, _ := os.ReadFile(app); string(b) != "let a = 1;\nlet b = 2;\n" {
		t.Fatalf("it holds %q", b)
	}
	if st, _ := os.Stat(app); st.Mode().Perm() != 0o644 {
		t.Fatalf("mode %v", st.Mode())
	}
	// A file it didn't write needs mode replace (its own, unchanged since, doesn't:
	// TestWriteFileWritesOverItsOwnFile).
	os.WriteFile(filepath.Join(folder, "site", "js", "theirs.js"), []byte("let t = 0;\nlet u = 1;\n"), 0o644)
	if res, _, bad := toolCall(t, ts, "write_file", `{"path": "site/js/theirs.js", "content": "x"}`); !bad || !strings.Contains(res, "is already there (2 lines, 22 bytes): write it with mode replace") {
		t.Fatalf("create over a file: %q", res)
	}
	res, shown, bad = toolCall(t, ts, "write_file", `{"path": "site/js/app.js", "content": "let a = 3;\n", "mode": "replace"}`)
	hist := filepath.Join(data, "write-history")
	if bad || !strings.HasPrefix(res, "Replaced `site/js/app.js`: it was 2 lines, it's 1 line now (11 bytes). Its old version is kept for the person outside the chat's folder, at `"+hist) || shown != "Replaced `site/js/app.js` (1 line)" {
		t.Fatalf("replaced: %q (%s)", res, shown)
	}
	kept, _ := filepath.Glob(filepath.Join(hist, "*", "0001-*-site__js__app.js"))
	if len(kept) != 1 {
		t.Fatalf("the old version: %v", kept)
	}
	if b, _ := os.ReadFile(kept[0]); string(b) != "let a = 1;\nlet b = 2;\n" {
		t.Fatalf("the old version holds %q", b)
	}
	res, shown, _ = toolCall(t, ts, "write_file", `{"path": "./site/js/app.js", "content": "let c = 4;\n", "mode": "append"}`)
	if !strings.HasPrefix(res, "Added 1 line to the end of `site/js/app.js`: it's 2 lines now") || shown != "Added to `site/js/app.js` (1 line)" {
		t.Fatalf("appended: %q (%s)", res, shown)
	}
	if b, _ := os.ReadFile(app); string(b) != "let a = 3;\nlet c = 4;\n" {
		t.Fatalf("after append it holds %q", b)
	}
	if res, _, bad := toolCall(t, ts, "write_file", `{"path": "site/js/app.js", "content": "let a = 3;\nlet c = 4;\n", "mode": "replace"}`); bad || !strings.Contains(res, "already holds exactly that") {
		t.Fatalf("the same again: %q", res)
	}
	if all, _ := filepath.Glob(filepath.Join(hist, "*", "*")); len(all) != 2 {
		t.Fatalf("versions kept: %v", all)
	}
	if res, _, _ := toolCall(t, ts, "write_file", fmt.Sprintf(`{"path": %q, "content": "x", "mode": "replace"}`, filepath.Join(folder, "new.txt"))); !strings.Contains(res, "it wasn't there, so it's a new file") {
		t.Fatalf("replacing nothing, by its full path: %q", res)
	}
	toolCall(t, ts, "write_file", `{"path": "run.bat", "content": "echo a\necho b\n"}`)
	if b, _ := os.ReadFile(filepath.Join(folder, "run.bat")); string(b) != "echo a\r\necho b\r\n" {
		t.Fatalf("a .bat: %q", b)
	}
	toolCall(t, ts, "write_file", `{"path": "start.sh", "content": "#!/bin/sh\necho hi\n"}`)
	if st, _ := os.Stat(filepath.Join(folder, "start.sh")); st.Mode().Perm()&0o111 != 0 {
		t.Fatal("a script was made runnable")
	}
	os.WriteFile(filepath.Join(folder, "go.command"), []byte("#!/bin/sh\n"), 0o755)
	toolCall(t, ts, "write_file", `{"path": "go.command", "content": "#!/bin/sh\necho go\n", "mode": "replace"}`)
	if st, _ := os.Stat(filepath.Join(folder, "go.command")); st.Mode().Perm() != 0o755 {
		t.Fatalf("a runnable file the person made lost its mode: %v", st.Mode())
	}
	for args, want := range map[string]string{
		`{"path": "../elsewhere/x.txt", "content": "x"}`:                            "a path can't leave the chat's folder",
		`{"path": "out/x.txt", "content": "x"}`:                                     "that path leads out of the chat's folder",
		`{"path": ".env", "content": "x", "mode": "replace"}`:                       "hidden files aren't saved",
		`{"path": "src/.secret", "content": "x"}`:                                   "hidden files aren't saved",
		`{"path": "/etc/hosts", "content": "x"}`:                                    "it's outside this chat's folder",
		`{"path": "NOTES.TXT", "content": "x", "mode": "replace"}`:                  "there's already `notes.txt` beside it, whose name differs only in capitals",
		`{"path": "src", "content": "x", "mode": "replace"}`:                        "there's a folder or a link by that name",
		`{"path": "inner.js", "content": "x", "mode": "replace"}`:                   "there's a folder or a link by that name",
		`{"path": "notes.txt/inner.txt", "content": "x"}`:                           "notes.txt is a file, not a folder",
		`{"path": "a.txt", "content": "x", "mode": "delete"}`:                       "isn't a mode write_file has",
		`{"path": "a?.txt", "content": "x"}`:                                        "has characters a file name can't have here",
		`{"content": "x"}`:                                                          "Say which file",
		`{"path": "big.txt", "content": "` + strings.Repeat("x", writeMax+1) + `"}`: "over the 2 MB one write can hold",
	} {
		res, _, bad := toolCall(t, ts, "write_file", args)
		if !bad || !strings.Contains(res, want) {
			t.Errorf("write_file %.80s: %q, want %q", args, res, want)
		}
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 1 {
		t.Fatalf("something was written outside: %v", entries)
	}
	if b, _ := os.ReadFile(filepath.Join(folder, "src", "main.js")); !strings.Contains(string(b), "WebGLRenderer") {
		t.Fatal("a write through the link inside changed what it points at")
	}
	if res, _, bad := toolCall(t, &toolSet{app: &App{dataDir: data}, set: toolSetMake}, "write_file", `{"path": "a.txt", "content": "x"}`); !bad || !strings.Contains(res, "This chat has no folder yet") {
		t.Fatalf("no folder: %q", res)
	}
	ts.writes = writesMax
	if res, _, bad := toolCall(t, ts, "write_file", `{"path": "late.txt", "content": "x"}`); !bad || !strings.Contains(res, "the most one reply can") {
		t.Fatalf("one write too many: %q", res)
	}
}

// pythonForSandbox is a Python the script sandbox can run, as for the long tasks' check.
func pythonForSandbox(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "darwin" || !checkSandboxOK() {
		t.Skip("needs macOS's sandbox")
	}
	py := findPython()
	if py == "" {
		t.Skip("no Python here")
	}
	return py
}

// run_script runs a script from the chat's folder in the sandbox, in a copy of the
// folder: it reads the folder's files and the modules beside it, can't change the
// folder or read the home folder, and what it makes comes back in runs/<N>/.
func TestRunScriptRunsInACopyOfTheFolder(t *testing.T) {
	py := pythonForSandbox(t)
	folder := t.TempDir()
	write := func(rel, s string) {
		p := filepath.Join(folder, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
	}
	write("data.csv", "a,b\n1,2\n3,4\n")
	write("scripts/util.py", "def total(rows):\n    return sum(int(a) + int(b) for a, b in rows)\n")
	write(".secret", "hidden words")
	home, _ := os.UserHomeDir()
	write("scripts/make.py", `import base64, csv, os, sys
from util import total
rows = list(csv.reader(open("data.csv")))[1:]
print("total", total(rows))
open("report.txt", "w").write("total %d\n" % total(rows))
os.makedirs("out", exist_ok=True)
open("out/dot.png", "wb").write(base64.b64decode("`+dotPNG+`"))
open("blob.dat", "wb").write(b"\0" * 10)
open("data.csv", "a").write("5,6\n")
print("hidden copied:", os.path.exists(".secret"))
for what, path in (("folder", os.path.join(sys.argv[1], "hacked.txt")),):
    try:
        open(path, "w").write("x")
        print(what + ": WRITABLE")
    except OSError:
        print(what + ": blocked")
try:
    os.listdir(sys.argv[2])
    print("home: READABLE")
except OSError:
    print("home: hidden")
`)
	a := checkApp(t, Config{})
	a.tools.ext["python"] = ToolInfo{ID: "python", Have: true, Path: py, Version: "Python 3"}
	ts := &toolSet{app: a, engine: "Fake Flash", folder: folder, set: toolSetMake}
	var said []string
	ts.status = func(s string) { said = append(said, s) }
	res, shown, bad := toolCall(t, ts, "run_script", fmt.Sprintf(`{"path": "scripts/make.py", "args": [%q, %q]}`, folder, home))
	for _, want := range []string{"Ran `scripts/make.py` in Python 3 on this computer, sandboxed (no internet, in a copy of this chat's folder, with the arguments",
		"It ran to the end with no errors (exit code 0)", "Copied into this chat's folder, in runs/1/", "`runs/1/out/dot.png` (picture, PNG, 1 × 1",
		"`runs/1/report.txt`", "`runs/1/data.csv`", "Not copied: `blob.dat` (10 bytes, not a picture, model or text file)",
		"total 10", "hidden copied: False", "folder: blocked", "home: hidden"} {
		if !strings.Contains(res, want) {
			t.Errorf("the run lacks %q:\n%s", want, res)
		}
	}
	if bad || !strings.HasPrefix(shown, "Ran `scripts/make.py` in Python: no errors (") {
		t.Fatalf("shown %q bad %v", shown, bad)
	}
	if strings.Contains(res, "chimera-run-") {
		t.Fatalf("the run's own folder shows:\n%s", res)
	}
	if b, _ := os.ReadFile(filepath.Join(folder, "runs", "1", "report.txt")); string(b) != "total 10\n" {
		t.Fatalf("runs/1/report.txt: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(folder, "data.csv")); string(b) != "a,b\n1,2\n3,4\n" {
		t.Fatalf("the folder's own data.csv changed: %q", b)
	}
	if fileExists(filepath.Join(folder, "hacked.txt")) || fileExists(filepath.Join(folder, "runs", "1", "blob.dat")) {
		t.Fatal("the script wrote into the folder, or a file that isn't a picture, model or text came back")
	}
	if len(said) < 2 || !strings.HasPrefix(said[len(said)-1], "Running scripts/make.py in Python 3, sandboxed") {
		t.Fatalf("the status line said %v", said)
	}

	// Nowhere to copy to: what didn't come back says why in words.
	write("note.py", "open('note.txt', 'w').write('x')\n")
	if os.Getuid() != 0 {
		os.Chmod(filepath.Join(folder, "runs"), 0o500)
		res, _, _ = toolCall(t, ts, "run_script", `{"path": "note.py"}`)
		os.Chmod(filepath.Join(folder, "runs"), 0o755)
		if !strings.Contains(res, "Not copied: `note.txt` (its permissions don't let Chimera at it).") {
			t.Fatalf("nothing can be written: %s", res)
		}
	}

	// A crash: where it is in the script, and the line.
	write("bad.py", "x = 1\nprint('before')\nprint(undefined_name)\n")
	res, shown, bad = toolCall(t, ts, "run_script", `{"path": "bad.py"}`)
	if !bad || !strings.Contains(res, "It stopped with exit code 1") || !strings.Contains(res, "NameError: name 'undefined_name' is not defined, at `bad.py` line 3: `print(undefined_name)`.") ||
		!strings.Contains(res, "It didn't write any files.") || shown != "Ran `bad.py` in Python: NameError at line 3" {
		t.Fatalf("a crash (%s): %s", shown, res)
	}
	// Too long: stopped at its time.
	defer func(d time.Duration) { runPythonTime = d }(runPythonTime)
	runPythonTime = 2 * time.Second
	write("loop.py", "while True:\n    pass\n")
	res, shown, bad = toolCall(t, ts, "run_script", `{"path": "loop.py"}`)
	if !bad || !strings.Contains(res, "It was still running after 2 seconds, so it was stopped") || shown != "Ran `loop.py` in Python: stopped after 2 seconds" {
		t.Fatalf("a loop (%s): %s", shown, res)
	}
	// Stop: back at once.
	runPythonTime = 30 * time.Second
	write("sleep.py", "import time\ntime.sleep(20)\n")
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(500*time.Millisecond, cancel)
	t0 := time.Now()
	if res, _, bad := ts.run(ctx, "run_script", json.RawMessage(`{"path": "sleep.py"}`)); !bad || !strings.HasPrefix(res, "Stopped") || time.Since(t0) > 8*time.Second {
		t.Fatalf("stopped after %v: %q", time.Since(t0), res)
	}
	for args, want := range map[string]string{
		`{"path": "data.csv"}`:   "isn't a Python script",
		`{"path": "scripts"}`:    "is a folder",
		`{"path": "missing.py"}`: "There's no `missing.py`",
		`{"path": "../x.py"}`:    "leads out of this chat's folder",
		`{}`:                     "Say which script",
	} {
		if res, _, bad := toolCall(t, ts, "run_script", args); !bad || !strings.Contains(res, want) {
			t.Errorf("run_script %s: %q, want %q", args, res, want)
		}
	}
	write("scene.py", "import bpy\nprint(bpy)\n")
	delete(a.tools.ext, "blender")
	if res, _, bad := toolCall(t, ts, "run_script", `{"path": "scene.py"}`); !bad || !strings.Contains(res, "Blender isn't installed") {
		t.Fatalf("no Blender: %q", res)
	}
}

// standInBlender is tests/plugin-network/fake_blender, installed outside the home
// folder (the sandbox hides it) with its program: a #! line naming a Python.
func standInBlender(t *testing.T, py string) string {
	t.Helper()
	src, err := filepath.Abs(filepath.Join("..", "tests", "plugin-network", "fake_blender"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if out, err := exec.Command("cp", "-R", src+"/.", dir).CombinedOutput(); err != nil {
		t.Fatalf("copying the stand-in Blender: %v %s", err, out)
	}
	code, err := os.ReadFile(filepath.Join(dir, "blender.py"))
	if err != nil {
		t.Fatal(err)
	}
	prog := filepath.Join(dir, "blender")
	if err := os.WriteFile(prog, append([]byte("#!"+py+" -I\n"), code...), 0o755); err != nil {
		t.Fatal(err)
	}
	return prog
}

// A script that imports bpy runs in Blender (here the stand-in), with its arguments
// after "--", and a render it saves comes back to look at.
func TestRunScriptRunsBlenderScriptsInBlender(t *testing.T) {
	py := pythonForSandbox(t)
	folder := t.TempDir()
	os.WriteFile(filepath.Join(folder, "scene.py"), []byte(`import base64, sys
import bpy
print("args after --:", sys.argv[sys.argv.index("--") + 1:])
open("render.png", "wb").write(base64.b64decode("`+dotPNG+`"))
print("rendered")
`), 0o644)
	os.WriteFile(filepath.Join(folder, "broken.py"), []byte("import bpy\n\nbpy.no_such_thing()\n"), 0o644)
	a := checkApp(t, Config{})
	a.tools.ext["blender"] = ToolInfo{ID: "blender", Have: true, Path: standInBlender(t, py), Version: "Blender 5.0.1"}
	ts := &toolSet{app: a, engine: "Fake Flash", folder: folder, set: toolSetMake}
	res, shown, bad := toolCall(t, ts, "run_script", `{"path": "scene.py", "args": "--fast yes"}`)
	if bad || !strings.Contains(res, "Ran `scene.py` in Blender 5.0.1 on this computer, sandboxed") || !strings.Contains(res, "args after --: ['--fast', 'yes']") ||
		!strings.Contains(res, "`runs/1/render.png` (picture, PNG, 1 × 1") || !strings.HasPrefix(shown, "Ran `scene.py` in Blender: no errors") {
		t.Fatalf("a Blender script (%s): %s", shown, res)
	}
	if !fileExists(filepath.Join(folder, "runs", "1", "render.png")) {
		t.Fatal("the render didn't come back")
	}
	res, shown, bad = toolCall(t, ts, "run_script", `{"path": "broken.py"}`)
	if !bad || !strings.Contains(res, "AttributeError") || !strings.Contains(res, "at `broken.py` line 3") || shown != "Ran `broken.py` in Blender: AttributeError at line 3" {
		t.Fatalf("a Blender crash (%s): %s", shown, res)
	}
}

// chromeProcesses counts the headless Chromes check_page started in this test run (by their
// profile's name, started by this process): another run of the tests on this computer, at the
// same time, starts its own.
func chromeProcesses() int {
	out, _ := exec.Command("pgrep", "-P", fmt.Sprint(os.Getpid()), "-f", "chimera-chrome-").Output()
	return len(strings.Fields(string(out)))
}

// check_page opens a page from the chat's folder in a hidden Chrome, as the chat's
// previews serve it, and says what went wrong: its script errors with their lines,
// console errors, what didn't load, what it drew, and whether it's blank.
func TestCheckPageOpensAPageInAHiddenChrome(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here: check_page needs one")
	}
	folder := t.TempDir()
	write := func(rel, s string) {
		p := filepath.Join(folder, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
	}
	write("index.html", `<!doctype html><html><head><meta charset="utf-8"><title>Test page</title></head>
<body style="background:#204060;color:white"><h1>Acme Rentals</h1><p>Boom lifts and loaders.</p>
<img src="img/dot.png"><img src="missing.png"><canvas id="c" width="64" height="32"></canvas>
<script src="app.js"></script></body></html>`)
	png, _ := base64.StdEncoding.DecodeString(dotPNG)
	os.MkdirAll(filepath.Join(folder, "img"), 0o755)
	os.WriteFile(filepath.Join(folder, "img", "dot.png"), png, 0o644)
	write("app.js", "document.getElementById('c').getContext('2d').fillRect(0, 0, 10, 10);\nconsole.error('boom', 42);\nundefinedFunction();\n")
	write("site/blank.html", "<!doctype html><html><head><title>Blank</title></head><body style=\"margin:0;background:#000\"></body></html>")
	write("notes.txt", "not a page")
	before := chromeProcesses()
	data := t.TempDir()
	ts := &toolSet{app: &App{dataDir: data}, engine: "Fake Flash", folder: folder, set: toolSetMake}
	var said []string
	ts.status = func(s string) { said = append(said, s) }
	res, shown, bad := toolCall(t, ts, "check_page", `{"path": "index.html", "wait_seconds": 1}`)
	for _, want := range []string{"Opened `index.html` in a hidden Chrome on this computer (1280 × 800), as the chat shows pages: it loaded in", `Title: "Test page"`,
		"Acme Rentals Boom lifts and loaders.", "1 canvas (64 × 32, 2d)", "2 pictures", "Pictures that didn't show: `missing.png`",
		"Script errors (1):", "undefinedFunction is not defined", "`app.js`, line 3", "Console errors (1):", "boom 42 (`app.js`, line 2)",
		"Didn't load (1):", "`missing.png`: not in the chat's folder (404)", "Nothing looked at the screenshot: there's no vision model on this computer",
		"The screenshot is kept outside the chat's folder, at `" + filepath.Join(data, "page-checks")} {
		if !strings.Contains(res, want) {
			t.Errorf("the check lacks %q:\n%s", want, res)
		}
	}
	if bad || shown != "Checked `index.html`: 1 script error, 1 console error, 1 load failed" {
		t.Fatalf("shown %q bad %v", shown, bad)
	}
	if shots, _ := filepath.Glob(filepath.Join(data, "page-checks", "*-index.png")); len(shots) != 1 {
		t.Fatalf("the screenshot: %v", shots)
	}
	if len(said) == 0 || !strings.HasPrefix(said[0], "Starting a hidden Chrome") {
		t.Fatalf("the status line said %v", said)
	}
	res, shown, _ = toolCall(t, ts, "check_page", `{"path": "site/blank.html"}`)
	if !strings.Contains(res, "The screenshot looks blank: all of it is one colour (#000000)") || !strings.Contains(res, "No script errors") ||
		shown != "Checked `site/blank.html`: no errors, but it looks blank" {
		t.Fatalf("a blank page (%s): %s", shown, res)
	}
	time.Sleep(300 * time.Millisecond)
	if n := chromeProcesses(); n > before {
		t.Fatalf("%d hidden Chromes are still running", n-before)
	}
	for args, want := range map[string]string{
		`{"path": "notes.txt"}`: "isn't a page",
		`{"path": "site"}`:      "is a folder",
		`{"path": "gone.html"}`: "There's no `gone.html`",
		`{}`:                    "Say which page",
	} {
		if res, _, bad := toolCall(t, ts, "check_page", args); !bad || !strings.Contains(res, want) {
			t.Errorf("check_page %s: %q, want %q", args, res, want)
		}
	}
	t.Setenv("CHIMERA_CHROME", filepath.Join(t.TempDir(), "no-chrome"))
	if res, _, bad := toolCall(t, ts, "check_page", `{"path": "index.html"}`); !bad || !strings.Contains(res, "there's no Chrome") {
		t.Fatalf("no Chrome: %q", res)
	}
}

// answerOllama is a stand-in Ollama with mid:8b that answers every chat the same,
// and keeps what it was sent.
type answerOllama struct {
	mu     sync.Mutex
	got    [][]ChatMessage
	answer string
	srv    *httptest.Server
}

func newAnswerOllama(t *testing.T, answer string) *answerOllama {
	o := &answerOllama{answer: answer}
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.1"}`))
		case "/api/tags":
			w.Write([]byte(`{"models":[{"name":"mid:8b","model":"mid:8b","size":5000000000,"digest":"abc","details":{"parameter_size":"8B"}}]}`))
		case "/api/show":
			w.Write([]byte(`{"capabilities":["completion"],"model_info":{"llama.context_length":32768}}`))
		case "/api/ps":
			w.Write([]byte(`{"models":[]}`))
		case "/api/chat":
			var req struct {
				Messages []ChatMessage `json:"messages"`
			}
			json.NewDecoder(r.Body).Decode(&req)
			o.mu.Lock()
			o.got = append(o.got, req.Messages)
			o.mu.Unlock()
			half := len(o.answer) / 2
			fmt.Fprintf(w, "%s\n", mustJSON(map[string]any{"message": map[string]string{"role": "assistant", "content": o.answer[:half]}, "done": false}))
			w.(http.Flusher).Flush()
			fmt.Fprintf(w, "%s\n", mustJSON(map[string]any{"message": map[string]string{"role": "assistant", "content": o.answer[half:]}, "done": true,
				"eval_count": 9, "eval_duration": 1e9, "prompt_eval_count": 40}))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(o.srv.Close)
	return o
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

// ask_computer hands a job to a model on another computer through the network's hub,
// never this one, and gives back its answer and who wrote it.
func TestAskComputerHandsAJobToAnotherComputer(t *testing.T) {
	lone := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	if res, _, bad := toolCall(t, &toolSet{app: lone, engine: "Fake Flash", set: toolSetMake}, "ask_computer", `{"task": "Say hi"}`); !bad || !strings.Contains(res, "this computer isn't in a Chimera network") {
		t.Fatalf("not in a network: %q", res)
	}
	h := helperTestHub(t)
	hubSrv := httptest.NewServer(h.routes())
	defer hubSrv.Close()
	asker := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	asker.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-a", "Studio", "Sam" })
	o := newAnswerOllama(t, "Paris is the capital of France.")
	w := NewApp(t.TempDir(), 0, 0, o.srv.URL)
	w.sysMu.Lock()
	w.sys = detectSysInfo()
	w.sysMu.Unlock()
	w.ollama.check()
	w.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-w", "Worker", "Sam" })
	h.mu.Lock()
	h.st.Devices["a"] = &hubDevice{ID: "a", Name: "Studio", Owner: "Sam", Token: "tok-a", online: true, lastSeen: time.Now()}
	h.st.Devices["w"] = &hubDevice{ID: "w", Name: "Worker", Owner: "Sam", Token: "tok-w", lastSeen: time.Now()}
	h.tokens["tok-a"], h.tokens["tok-w"] = "a", "w"
	h.mu.Unlock()
	go w.node.membershipLoop() // its heartbeat, as App.Start starts it
	t.Cleanup(func() { w.quitOnce.Do(func() { close(w.quit) }) })
	if err := w.node.Connect(); err != nil {
		t.Fatal(err)
	}
	defer w.node.Disconnect("now")
	lending := func(want bool) {
		t.Helper()
		for end := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			h.mu.Lock()
			d := h.st.Devices["w"]
			ok := d.lending == want && (!want || len(d.models) > 0)
			h.mu.Unlock()
			if ok {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("the worker never stopped or started lending (want %v)", want)
			}
		}
	}
	lending(true)
	ts := &toolSet{app: asker, engine: "Fake Flash", set: toolSetMake}
	var said []string
	ts.status = func(s string) { said = append(said, s) }
	res, shown, bad := toolCall(t, ts, "ask_computer", `{"task": "What is the capital of France? One sentence."}`)
	if bad || !strings.Contains(res, "The answer from mid:8b on Worker (9 tokens at 9.0 a second):\nParis is the capital of France."+askedSays) ||
		shown != "Asked Worker's mid:8b: What is the capital of France? One sentence." {
		t.Fatalf("asked (%s): %s", shown, res)
	}
	o.mu.Lock()
	sent := o.got[len(o.got)-1]
	o.mu.Unlock()
	if len(sent) != 2 || sent[0].Role != "system" || sent[0].Content != askSystem || sent[1].Content != "What is the capital of France? One sentence." {
		t.Fatalf("the other computer's model was sent %+v", sent)
	}
	if !strings.Contains(strings.Join(said, "\n"), "Waiting for Worker's mid:8b to answer…") {
		t.Fatalf("the status line said %v", said)
	}
	if res, _, _ := toolCall(t, ts, "ask_computer", `{"task": "What does logo.png show?"}`); !strings.HasPrefix(res, "It can't see pictures") {
		t.Fatalf("a picture named: %q", res)
	}
	// A job asking for models or pictures, in a chat that can call make_assets, is pointed
	// to it after the answer; one in a chat that can't, or any other job, isn't.
	withAssets := &toolSet{app: asker, engine: "Fake Flash", set: toolSetAssets, assets: &engineAssets{}}
	if res, _, _ := toolCall(t, withAssets, "ask_computer", `{"task": "Make me these character models as rigged GLB files: a knight and a skeleton."}`); !strings.HasSuffix(res, askMakesNote) {
		t.Fatalf("models asked of a chat model: %q", res)
	}
	if res, _, _ := toolCall(t, ts, "ask_computer", `{"task": "Make me these character models as rigged GLB files: a knight and a skeleton."}`); strings.Contains(res, "call make_assets") {
		t.Fatalf("pointed to make_assets in a chat without it: %q", res)
	}
	if res, _, _ := toolCall(t, withAssets, "ask_computer", `{"task": "What is the capital of France? One sentence."}`); strings.Contains(res, "call make_assets") {
		t.Fatalf("an ordinary job pointed to make_assets: %q", res)
	}
	if res, _, bad := toolCall(t, ts, "ask_computer", `{"task": "x", "model": "hydra:1.0"}`); !bad || !strings.Contains(res, "can't take jobs") {
		t.Fatalf("the helper asked for: %q", res)
	}
	// Nobody lending: said plainly.
	w.node.Disconnect("now")
	lending(false)
	if res, _, bad := toolCall(t, ts, "ask_computer", `{"task": "Say hi"}`); !bad || !strings.Contains(res, "The job didn't get done") || !strings.Contains(res, "Connected in Chimera") {
		t.Fatalf("nobody lending: %q", res)
	}
}

// A model's arguments come in any reasonable shape: a list or one string for args,
// a number written as a string for wait_seconds.
func TestNewToolsReadTheirArgumentsLoosely(t *testing.T) {
	var a toolArgs
	if err := json.Unmarshal([]byte(`{"args": ["--x", 2, true], "wait_seconds": "3.5"}`), &a); err != nil || !reflect.DeepEqual([]string(a.Args), []string{"--x", "2", "true"}) || a.WaitSeconds != 3.5 {
		t.Fatalf("%+v %v", a, err)
	}
	a = toolArgs{}
	if err := json.Unmarshal([]byte(`{"args": "--fast yes"}`), &a); err != nil || !reflect.DeepEqual([]string(a.Args), []string{"--fast", "yes"}) {
		t.Fatalf("%+v %v", a, err)
	}
	if err := json.Unmarshal([]byte(`{"args": {"x": 1}}`), &a); err == nil {
		t.Fatal("an object read as arguments")
	}
}

// The jobs both engines handed over in the Souls game test (Dec 4 2026) read as asking for
// models or pictures; questions about them don't.
func TestWhatReadsAsAskingForModels(t *testing.T) {
	for _, task := range []string{
		"Make me these character models as rigged GLB files for a third-person duel game:\n\n1. A knight in dark fantasy armor",
		"Make 4 rigged game characters for a Dark Souls style game, each standing in a T-pose, facing +Z",
		"Generate an 8-bit dungeon floor texture and a skydome for my game",
		"Please create a 3D model of a wooden crate",
		"Draw me a picture of a castle",
	} {
		if !askMakes.MatchString(task) {
			t.Errorf("not read as asking for models: %q", task)
		}
	}
	for _, task := range []string{
		"What is the capital of France? One sentence.",
		"How do GLB files store animations?",
		"Review this function and say what's wrong with it",
		"Summarise the rules of chess in five lines",
	} {
		if askMakes.MatchString(task) {
			t.Errorf("read as asking for models: %q", task)
		}
	}
}
