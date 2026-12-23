package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What small models mean by some of their calls (ollama_meant.go).
func TestWhatSmallModelsMean(t *testing.T) {
	b := newDeskBench(t)
	const chat = "Documents/Chimera/My chat/"
	b.ts.inOllama = true
	b.put(chat+"letter.txt", "Dear Mr Lane,\n")
	b.put(chat+"sea.png", "not really")
	b.put(chat+"old/house.png", "nor this")
	b.put("Downloads/tax.pdf", "x")
	b.put("Documents/taxes/2026.txt", "sea")

	// One name put in place of the other: how to rename it.
	res, _, bad, asked := b.call("edit_file", `{"path": "letter.txt", "old_string": "letter.txt", "new_string": "letter-final.txt"}`)
	if want := "Nothing was changed: `letter.txt` is the file's name, not words in it. To rename it, call organize_files with changes [{\"do\": \"rename\", \"path\": \"letter.txt\", \"to\": \"letter-final.txt\"}]."; !bad || res != want || len(asked) > 0 {
		t.Errorf("a rename: %s", res)
	}
	var call struct {
		Changes json.RawMessage `json:"changes"`
	}
	from, until := strings.Index(res, "["), strings.LastIndex(res, "]")
	call.Changes = json.RawMessage(res[from : until+1])
	if raw, _ := json.Marshal(call); true { // the call it's told to make does it
		if res, _, bad, _ = b.call("organize_files", string(raw)); bad || b.read(chat+"letter-final.txt") != "Dear Mr Lane,\n" {
			t.Errorf("the call it's told to make: %s", res)
		}
	}
	// A name that's in the file's own words is changed there.
	b.put(chat+"readme.md", "readme.md is this file.\n")
	if res, _, bad, _ = b.call("edit_file", `{"path": "readme.md", "old_string": "readme.md", "new_string": "README.md"}`); bad || b.read(chat+"readme.md") != "README.md is this file.\n" {
		t.Errorf("a name in the words: %s", res)
	}
	// All its words taken out, or an edit of nothing: how to delete it.
	const del = "call organize_files with changes [{\"do\": \"trash\", \"path\": \"readme.md\"}]."
	for _, c := range [][2]string{{"write_file", `{"path": "readme.md", "content": "", "mode": "replace"}`}, {"edit_file", `{"path": "readme.md", "old_string": "", "new_string": ""}`}} {
		if res, _, bad, _ = b.call(c[0], c[1]); !bad || !strings.Contains(res, del) || b.read(chat+"readme.md") == "" {
			t.Errorf("%s: %s", c[1], res)
		}
	}
	if res, _, bad, _ = b.call("write_file", `{"path": "readme.md", "content": "\n", "mode": "replace"}`); bad || b.read(chat+"readme.md") != "\n" {
		t.Errorf("emptied on purpose: %s", res)
	}
	if res, _, bad, _ = b.call("write_file", `{"path": "new.txt", "content": ""}`); bad {
		t.Errorf("a new empty file: %s", res)
	}
	// A word for the pictures there: their names.
	res, _, bad, _ = b.call("organize_files", `{"changes": [{"do": "zip", "path": "pictures/", "to": "pictures.zip"}]}`)
	if !bad || !strings.Contains(res, "This chat's folder holds ") || !strings.Contains(res, "`old/house.png`") || !strings.Contains(res, "`sea.png`") || !strings.HasSuffix(res, "with a change for each file that's meant, by its name, all with the same to.]") {
		t.Errorf("a word for the pictures: %s", res)
	}
	if res, _, _, _ = b.call("organize_files", `{"changes": [{"do": "trash", "path": "~/Downloads/none.txt"}]}`); strings.Contains(res, "This chat's folder holds") {
		t.Errorf("somewhere else: %s", res)
	}
	if res, _, bad, _ = b.call("computer", `{"do": "remind", "at": "17:30"}`); !bad || !strings.Contains(res, "Call computer again now with what") || strings.Contains(res, "bins") {
		t.Errorf("a reminder of nothing: %s", res)
	}
}

// A command by the name a program has elsewhere, and one that names the folder it's in already.
func TestACommandASmallModelGetsAlmostRight(t *testing.T) {
	b := newDeskBench(t)
	b.ts.inOllama = true
	b.a.tools = &ToolScanner{ext: map[string]ToolInfo{"python": {Path: "/usr/bin/python3"}}}
	told := func(command, folder, printed string) string {
		res := "It ended with exit status 1 in 0.1 s.\nIt printed:\n```\n" + printed + "\n```"
		return strings.TrimPrefix(b.ts.callInstead(t.Context(), "run_command", toolArgs{Command: command, Folder: folder}, res), res)
	}
	for _, c := range [][4]string{
		{"python test_sums.py", "", "/bin/sh: python: command not found", "\n[Chimera: it's called python3 here. Call run_command again now with python3 in place of python.]"},
		{"pip install x", "", "zsh: command not found: pip", "\n[Chimera: it's called pip3 here. Call run_command again now with pip3 in place of pip.]"},
		{"python3 project/test_sums.py", "project", "can't open file '/tmp/project/project/test_sums.py': [Errno 2] No such file or directory", "\n[Chimera: it already runs in `project`: leave `project/` out of the command.]"},
		{"python3 test_sums.py", "project", "can't open file 'test_sums.py': [Errno 2] No such file or directory", ""},
		{"python3 myproject/a.py", "project", "No such file or directory", ""},
		{"npm test", "", "npm: command not found", ""},
	} {
		if got := told(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("%s in %q: %q", c[0], c[1], got)
		}
	}
	b.a.tools = nil
	if got := told("python a.py", "", "/bin/sh: python: command not found"); got != "" {
		t.Errorf("with no Python here: %q", got)
	}
}

// "This folder" is the chat's, and it's where to look first: a small model goes for the whole home folder.
func TestThisFolderIsTheChats(t *testing.T) {
	b := newDeskBench(t)
	const chat = "Documents/Chimera/My chat/"
	b.ts.inOllama = true
	b.put(chat+"sea.png", "not really")
	b.put(chat+"notes.txt", "the sea is cold")
	b.put("Documents/other.txt", "the sea is far")
	for said, here := range map[string]bool{
		"Put the pictures in this folder into a new one called photos": true,
		"Which picture is the biggest?":                                true,
		"What's in my home folder?":                                    false,
		"Is there a picture of the sea anywhere on this computer?":     false,
		"Look in ~/Pictures":                                           false,
	} {
		b.ts.newest = said
		for _, p := range []string{"~", "~/", b.home} {
			args, _ := json.Marshal(map[string]any{"path": p, "recursive": true})
			res, _, bad, asked := b.call("list_files", string(args))
			if bad || strings.Contains(res, "`sea.png`") != here || strings.Contains(res, "this is this chat's folder, where to look first") != here || here && len(asked) > 0 {
				t.Errorf("%s: %s of %s gives %s", said, "a list", p, res)
			}
		}
	}
	b.ts.newest = "What does it say about the sea in this folder?"
	if res, _, bad, asked := b.call("search_files", `{"path": "~/", "text": "sea"}`); bad || len(asked) > 0 || !strings.Contains(res, "notes.txt:1: the sea is cold") || strings.Contains(res, "other.txt") {
		t.Errorf("a search here: %s", res)
	}
	b.ts.newest = "What do I have about the sea?"
	if res, _, _, _ := b.call("search_files", `{"path": "~/", "text": "sea"}`); !strings.Contains(res, "`~/Documents` was searched") || !strings.Contains(res, "other.txt") {
		t.Errorf("a search of everything: %s", res)
	}
	// One that names a file is looked for in all of them, and an engine's calls are run as they are.
	b.ts.newest = "Which picture is the biggest?"
	if res, _, _, _ := b.call("list_files", `{"path": "~", "name": "other"}`); !strings.Contains(res, "other.txt") {
		t.Errorf("by its name: %s", res)
	}
	b.ts.inOllama = false
	if res, _, _, _ := b.call("list_files", `{"path": "~"}`); strings.Contains(res, "sea.png") {
		t.Errorf("an engine's: %s", res)
	}
	b.ts.inOllama = true
	if err := os.Rename(filepath.Join(b.home, filepath.FromSlash(chat)), filepath.Join(b.home, "Documents", "Chimera", "was")); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(b.home, filepath.FromSlash(chat)), 0o755)
	if res, _, _, _ := b.call("list_files", `{"path": "~"}`); strings.Contains(res, "where to look first") {
		t.Errorf("with nothing in the chat's folder: %s", res)
	}
}
