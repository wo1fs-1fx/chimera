package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A model works on a picture or a table in steps, a script for each. The second finds what the first made, by the path
// its model was given and where the first put it: on Dec 24 2026 a quarter of a night's scripts broke off there.
func TestAScriptFindsWhatTheOnesBeforeMade(t *testing.T) {
	if !canSandbox() || findPython() == "" {
		t.Skip("runs Python in the sandbox")
	}
	b := newDeskBench(t)
	b.a.tools.scan()
	const folder = "Documents/Chimera/My chat/"
	run := func(code string) string {
		t.Helper()
		res, _, bad, _ := b.call("run_script", `{"code": `+mustJSON(code)+`}`)
		if bad {
			t.Fatalf("%s\n%s", code, res)
		}
		return res
	}
	first := run("import os\nos.makedirs('runs/crops', exist_ok=True)\nopen('runs/crops/a.txt', 'w').write('one')\nopen('sums.csv', 'w').write('1')\nopen('notes.md', 'a').write('more')")
	if !strings.Contains(first, "in runs/1/") || !strings.Contains(first, "The next script finds them there, and also where this one put them. If one belongs in the folder itself, copy it there with organize_files, which asks nobody.") {
		t.Fatalf("the first: %s", first)
	}
	if res, _, bad, asked := b.call("organize_files", `{"changes": [{"do": "copy", "path": "runs/1/sums.csv", "to": "all/sums.csv"}]}`); bad || len(asked) != 0 || b.read(folder+"all/sums.csv") != "1" {
		t.Errorf("a copy to where it belongs: asked %d, %s", len(asked), res)
	}
	second := run("print(open('runs/1/runs/crops/a.txt').read(), open('runs/crops/a.txt').read(), 'more' in open('notes.md').read())\nopen('runs/crops/b.txt', 'w').write('two')\nopen('sums.csv', 'w').write('22')")
	if !strings.Contains(second, "one one False") { // a file of the folder's own is the folder's
		t.Errorf("the second doesn't find them: %s", second)
	}
	if !strings.Contains(second, "made or changed 2 files") || strings.Contains(second, "The next script finds") {
		t.Errorf("what the first made is said to be the second's, or it's told how that is again: %s", second)
	}
	if res := run("import os\nprint(open('sums.csv').read(), sorted(os.listdir('runs/crops')))"); !strings.Contains(res, "22 ['a.txt', 'b.txt']") {
		t.Errorf("the newest of them, and all of them: %s", res)
	}

	// A tool that reads finds it there too, and says where it is.
	if res, _, bad, _ := b.call("read_file", `{"path": "sums.csv"}`); bad || !strings.Contains(res, "runs/2/sums.csv") || !strings.Contains(res, "22") {
		t.Errorf("read_file: %s", res)
	}
	if res, _, bad, _ := b.call("list_files", `{"path": "runs/crops"}`); bad || !strings.Contains(res, "b.txt") {
		t.Errorf("list_files: %s", res)
	}
	if full, rel, err := b.ts.where("runs/crops/a.txt"); err != nil || rel != "runs/1/runs/crops/a.txt" || !isFileAt(full) {
		t.Errorf("a page or a script it made: %q %v", rel, err)
	}
	if res, _, bad, _ := b.call("read_file", `{"path": "runs/crops/c.txt"}`); !bad {
		t.Errorf("one that nothing made: %s", res)
	}
	b.put(folder+"sums.csv", "the folder's")
	if res, _, _, _ := b.call("read_file", `{"path": "sums.csv"}`); !strings.Contains(res, "the folder's") {
		t.Errorf("read_file, once the folder has one: %s", res)
	}
	if res := run("print(open('sums.csv').read())"); !strings.Contains(res, "the folder's") {
		t.Errorf("a script, once the folder has one: %s", res)
	}

	// The chat's next reply knows them; another chat that has the same folder finds them only in runs/.
	reply := SessionMessage{Role: "assistant", Rounds: []ToolRound{{Calls: []ToolCall{{Name: "run_script", Result: first}, {Name: "read_file", Result: strings.ReplaceAll(first, "runs/1/", "runs/7/")}}},
		{Calls: []ToolCall{{Name: "run_script", Result: "It didn't write any files."}, {Name: "run_script", Result: second}}}}}
	if got := runsOf([]SessionMessage{{Role: "user"}, reply}); len(got) != 2 || !got[1] || !got[2] {
		t.Errorf("the runs of the chat: %v", got)
	}
	b.ts.runs, b.ts.toldRuns, b.ts.names = nil, false, []string{"run_script", "read_file"}
	if res := run("open('t.txt', 'w').write('t')"); !strings.Contains(res, "where this one put them.") || strings.Contains(res, "organize_files") {
		t.Errorf("without organize_files: %s", res)
	}
	b.ts.runs, b.ts.names = nil, nil
	if res, _, bad, _ := b.call("run_script", `{"code": "print(open('runs/2/sums.csv').read())\nopen('runs/crops/a.txt')"}`); !bad || !strings.Contains(res, "22") || !strings.Contains(res, "No such file") {
		t.Errorf("in another chat: %s", res)
	}
	if res, _, bad, _ := b.call("read_file", `{"path": "runs/crops/a.txt"}`); !bad {
		t.Errorf("read_file in another chat: %s", res)
	}
}

// What of earlier runs a script's copy gets: the newest first, up to a limit, no hidden file, and nothing in the place
// of the folder's own.
func TestWhatAScriptsCopyHasOfEarlierRuns(t *testing.T) {
	folder := t.TempDir()
	put := func(rel, words string) {
		t.Helper()
		p := filepath.Join(folder, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(words), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for p, words := range map[string]string{
		"s.py": "print(1)", "own.txt": "own", "runs/script-1.py": "1",
		"runs/2/a.txt": "2", "runs/2/own.txt": "2", "runs/2/deep/b.txt": "2", "runs/2/deep.txt/c.txt": "2", "runs/2/.hidden": "2", "runs/2/__pycache__/m.pyc": "2", "runs/2/secret/k.txt": "2",
		"runs/10/a.txt": "10", "runs/10/deep.txt": "10", "runs/10/.hidden": "10", "runs/9/a.txt": "9", "runs/9/d.txt": "9", "runs/mine/e.txt": "e",
	} {
		put(p, words)
	}
	outside := filepath.Join(t.TempDir(), "x.txt")
	if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(folder, "away.txt")); err != nil {
		t.Skip(err)
	}
	put("runs/2/away.txt", "2")
	get := func(mine map[int]bool) (map[string]runStamp, string, runLeft) {
		t.Helper()
		work := t.TempDir()
		stamps, left, err := copyForRun(folder, work, "s.py", mine, func(p string) bool { return filepath.Base(p) == "secret" })
		if err != nil {
			t.Fatal(err)
		}
		if made := runOutputs(work, stamps); len(made) > 0 {
			t.Errorf("as if the run had made them: %v", made)
		}
		return stamps, work, left
	}
	read := func(work, rel string) string {
		d, _ := os.ReadFile(filepath.Join(work, filepath.FromSlash(rel)))
		return string(d)
	}
	stamps, work, _ := get(map[int]bool{2: true, 10: true})
	for rel, want := range map[string]string{"a.txt": "10", "own.txt": "own", "deep/b.txt": "2", "deep.txt": "10", "runs/2/a.txt": "2", "runs/2/deep.txt/c.txt": "2", "runs/9/a.txt": "9", "d.txt": "",
		"runs/script-1.py": "1", "script-1.py": "", "away.txt": "", "runs/2/away.txt": "2", "runs/mine/e.txt": "e", "e.txt": "", ".hidden": "", "runs/2/.hidden": "", "secret/k.txt": "", "runs/2/secret/k.txt": ""} {
		if got := read(work, rel); got != want {
			t.Errorf("%s: %q, want %q", rel, got, want)
		}
	}
	if _, there := stamps["runs/2/__pycache__/m.pyc"]; there {
		t.Error("what Python keeps for itself came along")
	}

	defer func(f int, b int64, l int) { runBeforeFilesMax, runBeforeBytesMax, runBeforeLookMax = f, b, l }(runBeforeFilesMax, runBeforeBytesMax, runBeforeLookMax)
	inRuns := func(stamps map[string]runStamp) string {
		var got []string
		for rel := range stamps {
			if strings.HasPrefix(rel, "runs/") {
				got = append(got, rel)
			}
		}
		slices.Sort(got)
		return fmt.Sprint(got)
	}
	runBeforeFilesMax = 3
	stamps, _, left := get(nil)
	if got := inRuns(stamps); got != "[runs/10/a.txt runs/10/deep.txt runs/9/a.txt]" || left.files != 0 {
		t.Errorf("three at most: %v, left out %v", got, left)
	}
	runBeforeFilesMax, runBeforeLookMax = 1000, 6 // run 10 and its three, run 9 and its first
	if stamps, _, _ = get(nil); inRuns(stamps) != "[runs/10/a.txt runs/10/deep.txt runs/9/a.txt]" {
		t.Errorf("six looked at: %v", stamps)
	}
	runBeforeLookMax = 1000
	runBeforeFilesMax, runBeforeBytesMax = 1000, 5
	stamps, _, _ = get(nil)
	if _, there := stamps["runs/9/a.txt"]; !there || len(stamps) != 2+3 { // 10's two take four bytes, one of 9's the fifth
		t.Errorf("five bytes at most: %v", stamps)
	}
}

// The next message of a chat goes on from there, with an engine and with a model in Ollama.
func TestTheNextMessageFindsWhatAChatsScriptsMade(t *testing.T) {
	if !canSandbox() || findPython() == "" {
		t.Skip("runs Python in the sandbox")
	}
	files := map[string]string{"make.py": "open('made.txt', 'w').write('forty-two')\n"}
	last := func(s *Session) ToolCall {
		t.Helper()
		r := s.Messages[len(s.Messages)-1].Rounds
		if len(r) == 0 || len(r[0].Calls) != 1 {
			t.Fatalf("its rounds: %s", mustJSON(r))
		}
		return r[0].Calls[0]
	}

	a, _ := engineApp(t, nil)
	a.tools.scan()
	req := chatReq{Message: "use run_script make.py", Model: "engine:fake", Thinking: "off", Folder: chatFolderWith(t, files)}
	for i, want := range []string{"in runs/1/", "forty-two"} {
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
		s, _ := a.sessions.Get(gen.sessionID)
		if c := last(s); c.Error || !strings.Contains(c.Result, want) {
			t.Fatalf("an engine's message %d: %s", i+1, c.Result)
		}
		req = chatReq{SessionID: s.ID, Message: "use read_file made.txt", Model: "engine:fake", Thinking: "off"}
	}

	o := newToolsOllama(t)
	b, send := toolsApp(t, o)
	b.tools.scan()
	o.next(callsTool("run_script", `{"path":"make.py"}`), toolsSay("Made."))
	s, _ := send(chatReq{Message: "Make it", Model: "tiny:4b", Here: true, Folder: chatFolderWith(t, files), ToolsOn: true})
	if c := last(s); c.Error || !strings.Contains(c.Result, "in runs/1/") {
		t.Fatalf("a model in Ollama: %s", c.Result)
	}
	o.next(callsTool("read_file", `{"path":"made.txt"}`), toolsSay("Forty-two."))
	s, _ = send(chatReq{SessionID: s.ID, Message: "What's in it?", Model: "tiny:4b", Here: true})
	if c := last(s); c.Error || !strings.Contains(c.Result, "forty-two") {
		t.Errorf("its next message: %s", c.Result)
	}
}

// Code given in a call that fails is kept in runs/. A long one's model is told to change it there: on Dec 24 2026 one gave
// all of the 30 KB that held its 96 answers again, for one word.
func TestALongScriptThatFailsIsPutRightWhereItIs(t *testing.T) {
	if !canSandbox() || findPython() == "" {
		t.Skip("runs Python in the sandbox")
	}
	b := newDeskBench(t)
	b.a.tools.scan()
	const told = "It's kept as `runs/script-1.py`: put it right there with edit_file and run it again by that path, instead of giving all of it once more."
	long := "# " + strings.Repeat("an answer ", 150) + "\nassert 1 + 1 == 3\nprint('all right')"
	code := func(s string) string { return `{"code": ` + mustJSON(s) + `}` }
	if res, _, bad, _ := b.call("run_script", code(long)); !bad || !strings.Contains(res, told) {
		t.Fatalf("a long one: %s", res)
	}
	if res, _, bad, _ := b.call("edit_file", `{"path": "runs/script-1.py", "old_string": "== 3", "new_string": "== 2"}`); bad {
		t.Fatalf("the change: %s", res)
	}
	if res, _, bad, _ := b.call("run_script", `{"path": "runs/script-1.py"}`); bad || !strings.Contains(res, "all right") || strings.Contains(res, "It's kept as") {
		t.Errorf("once it's right: %s", res)
	}
	for what, call := range map[string]string{"a short one": code("assert 1 + 1 == 3"), "one that works": code(strings.Replace(long, "== 3", "== 2", 1)), "a file of the folder's": `{"path": "sums.py"}`} {
		b.put("Documents/Chimera/My chat/sums.py", long)
		if res, _, _, _ := b.call("run_script", call); strings.Contains(res, "It's kept as") {
			t.Errorf("%s: %s", what, res)
		}
	}
	b.ts.names = []string{"run_script", "read_file"} // tools a model has without edit_file
	if res, _, _, _ := b.call("run_script", code(long)); strings.Contains(res, "It's kept as") {
		t.Errorf("without edit_file: %s", res)
	}
	// Or it mends it with a few lines of Python, as that model wanted to.
	b.ts.names = nil
	if res, _, bad, _ := b.call("run_script", code("s = open('runs/script-1.py').read()\nexec(s.replace('all right', 'mended'))")); bad || !strings.Contains(res, "mended") {
		t.Errorf("a script that reads the one before: %s", res)
	}
}
