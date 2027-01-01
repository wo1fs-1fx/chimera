package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Sets 2 and 3 go out as they did before set 4 came: definitions and notes byte for
// byte (hashed from the tree before Nov 29's change), so chats that started with them
// aren't read again by their servers.
func TestToolSetsTwoAndThreeStayAsTheyWent(t *testing.T) {
	s := EngineSpec{Name: "Fake Flash"}
	notes := "Notes the person keeps for their chats follow.\n\nAbout the person (their memory, written by them):\n- I model machines in Blender 5.2"
	skills := []string{"- platformer: a side view platform game"}
	for name, c := range map[string]struct{ got, want string }{
		"set 2's definitions":    {sha(string(toolDefsFor(toolSetMake))), "37ba75724e4ca0e0de063a8476ac47bd22b6f34be31b1ea2c53c90caa8b27602"},
		"set 3's definitions":    {sha(string(toolDefsFor(toolSetSkills))), "32ead665e6d951db071fce5f79dfdd58d845dade715f3d0593c8819a6ff14916"},
		"set 2's note":           {sha(s.modelNoteFor(toolSetMake, notes)), "6d45073f72ec4db66877a5175f4ae0186c3b7d46d95a8b18f930dd0c54cf135a"},
		"set 3's note":           {sha(s.modelNoteWith(toolSetSkills, skills, notes)), "8ad1cd9c3169844785d096ca4ce56077df4a1a5d8d4ea019e9d739e36471cca6"},
		"set 3's note, no notes": {sha(s.modelNoteWith(toolSetSkills, nil, "")), "7c089723e451a5e3f2c14c3581d809d4ca5d9b5f3809d6b173d3168187842a9a"},
	} {
		if c.got != c.want {
			t.Errorf("%s changed: %s", name, c.got)
		}
	}
	if s.modelNoteSkills(skills, notes) != s.modelNoteWith(toolSetSkills, skills, notes) {
		t.Error("modelNoteSkills isn't set 3's note")
	}
}

// Set 4 is set 3's nine and edit_file; its note counts ten and says what edit_file
// does, and that the model's own files need no mode replace.
func TestToolSetFour(t *testing.T) {
	s := EngineSpec{Name: "Fake Flash"}
	if toolList(toolSetEdit) != "list_files, read_file, search_files, look_at, write_file, run_script, check_page, ask_computer, read_skill and edit_file" {
		t.Fatalf("set 4: %s", toolList(toolSetEdit))
	}
	note := s.modelNoteWith(toolSetEdit, []string{"- platformer: a side view platform game"}, "")
	for _, want := range []string{toolsSentenceEdit + ": list_files", "edit_file changes part of a file there, swapping an exact stretch of its text for new text",
		"can be written over without mode replace", "read_skill reads one of Chimera's skills", "The skills:\n- platformer: a side view platform game"} {
		if !strings.Contains(note, want) {
			t.Errorf("set 4's note lacks %q", want)
		}
	}
	if strings.Contains(note, toolsSentenceSkills) || toolSetOfNote(note) != toolSetEdit {
		t.Errorf("set 4's note reads as set %d", toolSetOfNote(note))
	}
	if got := toolStatus("edit_file", []byte(`{"path": "a.js"}`), ""); got != "Changing a.js…" {
		t.Errorf("edit_file's status: %q", got)
	}
	if got := toolStatus("read_file", []byte(`{"path": `+strconv.Quote(filepath.Join(homeDir(), "Outside", "a.txt"))+`}`), ""); got != "Reading ~/Outside/a.txt…" {
		t.Errorf("a file outside the chat's folder, as the question about it names it: %q", got)
	}
	// A chat with set 3 can't call it, and is told newer chats can.
	ts := &toolSet{app: &App{}, folder: t.TempDir(), set: toolSetSkills}
	if res, _, bad := toolCall(t, ts, "edit_file", `{"path": "a.txt", "old_string": "a", "new_string": "b"}`); !bad || !strings.Contains(res, `There's no tool called "edit_file" in this chat`) || !strings.Contains(res, "Newer chats have more") {
		t.Fatalf("set 3: %q", res)
	}
}

// edit_file swaps an exact stretch of a text file for new text, once or everywhere it
// asks, keeps the old version, and refuses plainly what it can't do.
func TestEditFile(t *testing.T) {
	folder, outside := toolFolder(t)
	data := t.TempDir()
	ts := &toolSet{app: &App{dataDir: data}, engine: "Fake Flash", folder: folder, set: toolSetEdit}
	game := filepath.Join(folder, "game.js")
	os.WriteFile(game, []byte("let speed = 1;\nfunction step() {\n  x += speed;\n}\nlet lives = 3;\n"), 0o755)

	res, shown, bad := toolCall(t, ts, "edit_file", `{"path": "game.js", "old_string": "  x += speed;\n", "new_string": "  x += speed;\n  if (x > 10) x = 0;\n"}`)
	if bad || !strings.HasPrefix(res, "Changed `game.js` in 1 place: it's lines 3 to 4 now, and the file is 6 lines (") || !strings.Contains(res, "Its old version is kept for the person outside the chat's folder, at `"+filepath.Join(data, "write-history")) ||
		shown != "Changed `game.js` (1 place)" {
		t.Fatalf("one place: %q (%s)", res, shown)
	}
	if b, _ := os.ReadFile(game); string(b) != "let speed = 1;\nfunction step() {\n  x += speed;\n  if (x > 10) x = 0;\n}\nlet lives = 3;\n" {
		t.Fatalf("it holds %q", b)
	}
	if st, _ := os.Stat(game); st.Mode().Perm() != 0o755 {
		t.Fatalf("its mode changed: %v", st.Mode())
	}
	if kept, _ := filepath.Glob(filepath.Join(data, "write-history", "*", "0001-*-game.js")); len(kept) != 1 {
		t.Fatalf("the old version: %v", kept)
	} else if b, _ := os.ReadFile(kept[0]); !strings.HasPrefix(string(b), "let speed = 1;\nfunction step() {\n  x += speed;\n}") {
		t.Fatalf("the old version holds %q", b)
	}
	if ts.lastFile != "game.js" || ts.lastSum == "" || ts.wrote["game.js"] != ts.lastSum {
		t.Fatalf("what it left: %q %q %v", ts.lastFile, ts.lastSum, ts.wrote)
	}

	// Found more than once: refused with where, unless every place is asked for.
	os.WriteFile(filepath.Join(folder, "many.txt"), []byte("a = 1\nb = 2\na = 1\na = 1\n"), 0o644)
	if res, _, bad := toolCall(t, ts, "edit_file", `{"path": "many.txt", "old_string": "a = 1", "new_string": "a = 9"}`); !bad ||
		res != "old_string is in `many.txt` 3 times (at lines 1, 3, 4): take in a line or two around the one you mean so it's found once, or set replace_all to change every one." {
		t.Fatalf("three times: %q", res)
	}
	if res, shown, bad := toolCall(t, ts, "edit_file", `{"path": "many.txt", "old_string": "a = 1", "new_string": "a = 9", "replace_all": "yes"}`); bad ||
		!strings.HasPrefix(res, "Changed `many.txt` in 3 places: the first is line 1 now") || shown != "Changed `many.txt` (3 places)" {
		t.Fatalf("every place: %q (%s)", res, shown)
	}
	if b, _ := os.ReadFile(filepath.Join(folder, "many.txt")); string(b) != "a = 9\nb = 2\na = 9\na = 9\n" {
		t.Fatalf("many.txt holds %q", b)
	}

	// Taken out.
	if res, _, bad := toolCall(t, ts, "edit_file", `{"path": "many.txt", "old_string": "b = 2\n", "new_string": ""}`); bad || !strings.Contains(res, "it's taken out at line 2 now") {
		t.Fatalf("taken out: %q", res)
	}

	// Spaces at the ends of lines that the model left out still match, and go with it.
	os.WriteFile(filepath.Join(folder, "trail.py"), []byte("def f():   \n    return 1  \nprint(f())\n"), 0o644)
	if res, _, bad := toolCall(t, ts, "edit_file", `{"path": "trail.py", "old_string": "def f():\n    return 1", "new_string": "def f():\n    return 2"}`); bad ||
		!strings.Contains(res, "matched once the spaces at the ends of its lines were left out") {
		t.Fatalf("loose: %q", res)
	}
	if b, _ := os.ReadFile(filepath.Join(folder, "trail.py")); string(b) != "def f():\n    return 2\nprint(f())\n" {
		t.Fatalf("trail.py holds %q", b)
	}

	// A Windows file keeps its line ends.
	os.WriteFile(filepath.Join(folder, "run.bat"), []byte("echo a\r\necho b\r\n"), 0o644)
	if res, _, bad := toolCall(t, ts, "edit_file", `{"path": "run.bat", "old_string": "echo a\necho b\n", "new_string": "echo a\necho c\n"}`); bad {
		t.Fatalf("a .bat: %q", res)
	}
	if b, _ := os.ReadFile(filepath.Join(folder, "run.bat")); string(b) != "echo a\r\necho c\r\n" {
		t.Fatalf("run.bat holds %q", b)
	}

	// Not there: where its first line is, if anywhere.
	if res, _, bad := toolCall(t, ts, "edit_file", `{"path": "game.js", "old_string": "function step() {\n  y += speed;\n}", "new_string": "x"}`); !bad ||
		res != "old_string isn't in `game.js` (its first line is at line 2, but what follows it there differs). Read that part with read_file and copy it exactly, spaces and line breaks included." {
		t.Fatalf("not there: %q", res)
	}
	if res, _, bad := toolCall(t, ts, "edit_file", `{"path": "game.js", "old_string": "nothing like it", "new_string": "x"}`); !bad || !strings.HasPrefix(res, "old_string isn't in `game.js`. Read that part") {
		t.Fatalf("nowhere: %q", res)
	}

	// What it refuses.
	os.WriteFile(filepath.Join(folder, "blob.bin"), []byte{0, 1, 2, 'a'}, 0o644)
	for args, want := range map[string]string{
		`{"path": "gone.js", "old_string": "a", "new_string": "b"}`:             "There's no `gone.js` in this chat's folder to change: write it with write_file.",
		`{"path": "blob.bin", "old_string": "a", "new_string": "b"}`:            "isn't a text file",
		`{"path": "../elsewhere/x.txt", "old_string": "a", "new_string": "b"}`:  "a path can't leave the chat's folder",
		`{"path": "/etc/hosts", "old_string": "localhost", "new_string": "b"}`:  "it's outside this chat's folder",
		`{"path": ".env", "old_string": "a", "new_string": "b"}`:                "hidden files aren't saved",
		`{"path": "src", "old_string": "a", "new_string": "b"}`:                 "it's a folder or a link",
		`{"path": "game.js", "old_string": "", "new_string": "b"}`:              "Say what to change",
		`{"path": "game.js", "old_string": "let", "new_string": "let"}`:         "nothing to change",
		`{"old_string": "a", "new_string": "b"}`:                                "Say which file",
		`{"path": "game.js", "old_string": "speed", "new_string": "v", "x": 1}`: "is in `game.js` 2 times (at lines 1, 3)",
	} {
		res, _, bad := toolCall(t, ts, "edit_file", args)
		if !bad || !strings.Contains(res, want) {
			t.Errorf("edit_file %.70s: %q, want %q", args, res, want)
		}
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 1 {
		t.Fatalf("something changed outside: %v", entries)
	}
	if res, _, bad := toolCall(t, &toolSet{app: &App{dataDir: data}, set: toolSetEdit}, "edit_file", `{"path": "a.txt", "old_string": "a", "new_string": "b"}`); !bad || !strings.Contains(res, "write it whole with write_file first") {
		t.Fatalf("no folder: %q", res)
	}
}

// write_file writes over the model's own file, unchanged since it left it, without
// mode replace; a file someone else changed or put there still needs it.
func TestWriteFileWritesOverItsOwnFile(t *testing.T) {
	folder, _ := toolFolder(t)
	data := t.TempDir()
	ts := &toolSet{app: &App{dataDir: data}, engine: "Fake Flash", folder: folder, set: toolSetEdit}
	if _, _, bad := toolCall(t, ts, "write_file", `{"path": "index.html", "content": "<p>one</p>\n"}`); bad {
		t.Fatal("the first write")
	}
	res, shown, bad := toolCall(t, ts, "write_file", `{"path": "index.html", "content": "<p>two</p>\n"}`)
	if bad || !strings.HasPrefix(res, "Replaced `index.html`, which you wrote in this chat and nobody has changed since: it was 1 line, it's 1 line now (11 bytes). Its old version is kept for the person outside the chat's folder, at `") ||
		shown != "Replaced `index.html` (1 line)" {
		t.Fatalf("its own file: %q (%s)", res, shown)
	}
	// Changed since: refused, and pointed to edit_file in a set that has it.
	os.WriteFile(filepath.Join(folder, "index.html"), []byte("<p>the person's</p>\n"), 0o644)
	res, shown, bad = toolCall(t, ts, "write_file", `{"path": "index.html", "content": "<p>three</p>\n"}`)
	if !bad || res != "`index.html` has changed since you wrote it (1 line, 20 bytes now): someone else changed it, so it wasn't written over. "+
		"Read it first, then write it with mode replace to write over it (Chimera keeps the old version), or change only what needs changing with edit_file." || shown != "Didn't write `index.html`: it has changed since" {
		t.Fatalf("changed since: %q (%s)", res, shown)
	}
	// Changed by edit_file: still its own.
	if _, _, bad := toolCall(t, ts, "edit_file", `{"path": "index.html", "old_string": "the person's", "new_string": "edited"}`); bad {
		t.Fatal("the edit")
	}
	if res, _, bad := toolCall(t, ts, "write_file", `{"path": "index.html", "content": "<p>four</p>\n"}`); bad || !strings.Contains(res, "which you wrote in this chat") {
		t.Fatalf("after its edit: %q", res)
	}
	// From an earlier reply (engineRun.Wrote): its own too, and a set without edit_file isn't told of it.
	ts2 := &toolSet{app: &App{dataDir: data}, folder: folder, set: toolSetSkills, wrote: map[string]string{"index.html": bytesSum([]byte("<p>four</p>\n"))}}
	if res, _, bad := toolCall(t, ts2, "write_file", `{"path": "index.html", "content": "<p>five</p>\n"}`); bad || !strings.Contains(res, "which you wrote in this chat") {
		t.Fatalf("from an earlier reply: %q", res)
	}
	os.WriteFile(filepath.Join(folder, "theirs.txt"), []byte("theirs\n"), 0o644)
	if res, _, bad := toolCall(t, ts2, "write_file", `{"path": "theirs.txt", "content": "mine\n"}`); !bad || strings.Contains(res, "edit_file") || !strings.Contains(res, "is already there") {
		t.Fatalf("someone else's, in set 3: %q", res)
	}
	if b, _ := os.ReadFile(filepath.Join(folder, "theirs.txt")); string(b) != "theirs\n" {
		t.Fatalf("their file holds %q", b)
	}
}

// A folder keeps 400 old versions, and one reply can change files more often than that (ollama_goes_on.go). What stays of each file all the
// same is the first, which is how the person had it, and what it held as this reply began, which they may have put right meanwhile.
func TestWhatThePersonWroteStaysHoweverOftenItsChanged(t *testing.T) {
	folder, _ := toolFolder(t)
	a := &App{dataDir: t.TempDir()}
	dir := ""
	writes := func(ts *toolSet, rel, was, is string) {
		t.Helper()
		if was != "" { // the person's
			if err := os.WriteFile(filepath.Join(folder, rel), []byte(was), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if res, _, bad := toolCall(t, ts, "write_file", `{"path": "`+rel+`", "content": "`+is+`", "mode": "replace"}`); bad {
			t.Fatalf("%s: %s", rel, res)
		}
		dir = filepath.Dir(ts.lastKept)
	}
	reply := &toolSet{app: a, folder: folder, set: toolSetEdit}
	writes(reply, "mine.html", "What I wrote.", "one")
	writes(reply, "list.txt", "My list.", "one")
	reply = &toolSet{app: a, folder: folder, set: toolSetEdit}
	writes(reply, "mine.html", "What I put right.", "two")
	for i := 4; i <= writeHistoryMax; i++ { // what the same reply changes until the folder is full
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%04d-20270101-120000-mine.html", i)), []byte(fmt.Sprint("try ", i)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 3 {
		writes(reply, "mine.html", "", fmt.Sprint("at last ", i))
	}
	kept, err := os.ReadDir(dir)
	if err != nil || len(kept) != writeHistoryMax {
		t.Fatalf("%d versions are kept: %v", len(kept), err)
	}
	has := func(n int, words string) bool {
		b, _ := os.ReadFile(filepath.Join(dir, kept[n].Name()))
		return string(b) == words
	}
	if !has(0, "What I wrote.") || !has(1, "My list.") || !has(2, "What I put right.") || !has(3, "try 7") || !has(len(kept)-1, "at last 1") {
		t.Errorf("the first and the last that are kept: %v … %v", kept[:5], kept[len(kept)-2:])
	}
}

// A new engine chat with no folder gets one from write_file, kept with the chat and
// told to the window following it; later replies write over the model's own file
// without mode replace, stop at the person's change, and edit_file changes part of it.
func TestWriteFileMakesTheChatAFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home) // the chat's folder is made under it
	a, logPath := engineApp(t, nil)
	var evs []genEvent
	var mu sync.Mutex
	gen, err := a.gens.Start(chatReq{Message: "use write_file game.html <p>one</p>", Model: "engine:fake", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	_, ch := gen.Subscribe()
	go func() {
		for ev := range ch {
			mu.Lock()
			evs = append(evs, ev)
			mu.Unlock()
		}
	}()
	waitSaved(t, a, gen)
	sess, _ := a.sessions.Get(gen.sessionID)
	if names := toolNamesIn(lastRequest(t, logPath)); !reflect.DeepEqual(names, sess.Start.ToolNames) || !slices.Contains(names, "edit_file") {
		t.Fatalf("a new chat was offered %v", names)
	}
	if sess.Folder == "" || !strings.HasPrefix(sess.Folder, home+string(filepath.Separator)) {
		t.Fatalf("its folder: %q", sess.Folder)
	}
	if b, err := os.ReadFile(filepath.Join(sess.Folder, "game.html")); err != nil || string(b) != "<p>one</p>\n" {
		t.Fatalf("game.html: %q %v", b, err)
	}
	c := sess.Messages[1].Rounds[0].Calls[0]
	if c.Error || !strings.HasPrefix(c.Result, "Wrote `game.html` in this chat's folder: a new file, ") || !strings.HasSuffix(c.Result, " This chat had no folder, so Chimera made one, and everything you write by its name alone goes there: `"+tellPath(sess.Folder)+"`.") ||
		c.Shown != "Wrote `game.html` (new, 1 line), in the chat's new folder" || c.File != "game.html" || c.Sum != bytesSum([]byte("<p>one</p>\n")) {
		t.Fatalf("the write: %+v", c)
	}
	mu.Lock()
	folders := 0
	for _, ev := range evs {
		if ev.Type == "folder" && ev.Reason == sess.Folder {
			folders++
		}
	}
	mu.Unlock()
	if folders != 1 {
		t.Fatalf("%d folder events: %+v", folders, evs)
	}

	turn := func(words string) ToolCall {
		t.Helper()
		g, err := a.gens.Start(chatReq{SessionID: sess.ID, Message: words, Model: "engine:fake", Thinking: "off"})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, g)
		s, _ := a.sessions.Get(sess.ID)
		r := s.Messages[len(s.Messages)-1].Rounds
		if len(r) != 1 || len(r[0].Calls) != 1 {
			t.Fatalf("%q: rounds %+v", words, r)
		}
		return r[0].Calls[0]
	}
	if c := turn("use write_file game.html <p>two</p>"); c.Error || !strings.Contains(c.Result, "which you wrote in this chat and nobody has changed since") {
		t.Fatalf("its own file, a turn later: %+v", c)
	}
	game := filepath.Join(sess.Folder, "game.html")
	os.WriteFile(game, []byte("<p>the person's</p>\n"), 0o644)
	if c := turn("use write_file game.html <p>three</p>"); !c.Error || !strings.Contains(c.Result, "has changed since you wrote it") {
		t.Fatalf("after the person's change: %+v", c)
	}
	if c := turn("use edit_file game.html the person's => edited"); c.Error || c.Shown != "Changed `game.html` (1 place)" || c.File != "game.html" {
		t.Fatalf("edit_file: %+v", c)
	}
	if b, _ := os.ReadFile(game); string(b) != "<p>edited</p>\n" {
		t.Fatalf("after the edit: %q", b)
	}
	if c := turn("use write_file game.html <p>five</p>"); c.Error || !strings.Contains(c.Result, "which you wrote in this chat") {
		t.Fatalf("its own again after its edit: %+v", c)
	}
	if s, _ := a.sessions.Get(sess.ID); s.Folder != sess.Folder {
		t.Fatalf("the folder moved: %q", s.Folder)
	}
}
