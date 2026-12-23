package main

import (
	"encoding/json"
	"fmt"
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

	// One name put in place of the other: how to rename it, when that's what they asked for.
	const rename = `{"path": "letter.txt", "old_string": "letter.txt", "new_string": "letter-final.txt"}`
	b.ts.newest = "Change the link in letter.txt to letter-final.txt"
	if res, _, bad, _ := b.call("edit_file", rename); !bad || strings.Contains(res, "organize_files") || !strings.HasPrefix(res, "old_string isn't in `letter.txt`") {
		t.Errorf("a name to change in the words: %s", res)
	}
	b.ts.newest = "Rename letter.txt to letter-final.txt"
	res, _, bad, asked := b.call("edit_file", rename)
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
	// All its words taken out, or an edit of nothing: how to delete it, but only when it's this file that's to go.
	const del = "call organize_files with changes [{\"do\": \"trash\", \"path\": \"readme.md\"}]."
	empties := [][2]string{{"write_file", `{"path": "readme.md", "content": "", "mode": "replace"}`}, {"edit_file", `{"path": "readme.md", "old_string": "", "new_string": ""}`}, {"edit_file", `{"path": "readme.md"}`}}
	for _, said := range []string{"Delete readme.md", "please get rid of the readme", "Could you throw readme.md away?", "Remove notes.txt and readme.md"} {
		b.ts.newest = said
		for _, c := range empties {
			if res, _, bad, _ = b.call(c[0], c[1]); !bad || !strings.Contains(res, del) || b.read(chat+"readme.md") == "" {
				t.Errorf("%s, %s: %s", said, c[1], res)
			}
		}
	}
	for _, said := range []string{"", "Tick off milk in readme.md", "Empty readme.md, I want to start afresh", "Delete the first line of readme.md", "Remove milk from readme.md", "Don't delete readme.md, only its title",
		"Should I delete readme.md?", "What happens if I delete readme.md?", "Delete letter.txt", "Delete everything in readme.md", "She said \"delete readme.md at once\"", "Can you make readme.md shorter?"} {
		b.ts.newest = said
		for _, c := range empties {
			if res, _, bad, _ = b.call(c[0], c[1]); !bad || strings.Contains(res, "trash") || strings.Contains(res, "delete") || b.read(chat+"readme.md") == "" {
				t.Errorf("%q, %s: %s", said, c[1], res)
			}
		}
	}
	// The file's words under another name: it has something to write, whatever was asked.
	b.ts.newest = "Delete readme.md"
	for _, args := range []string{`{"path": "readme.md", "content": "- [x] milk\n- [ ] eggs\n"}`, `{"path": "readme.md", "text": "- [x] milk"}`} {
		if res, _, bad, _ = b.call("edit_file", args); !bad || strings.Contains(res, "trash") || !strings.Contains(res, "To write a whole file, use write_file") {
			t.Errorf("%s: %s", args, res)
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
	// Not when they spoke of files in the model's example: it's told that there's no such file, and not sent to theirs.
	b.ts.newest = "Rename the files in your example to something shorter"
	if res, _, bad, _ = b.call("organize_files", `{"changes": [{"do": "rename", "path": "quarterly-report.txt", "to": "report.txt"}]}`); !bad || !strings.Contains(res, "There's no `quarterly-report.txt`") || strings.Contains(res, "again now") {
		t.Errorf("a file of its own example: %s", res)
	}
	b.ts.newest = "Delete readme.md"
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
	b.put("Documents/Chimera/My chat/project/test_sums.py", "x")
	told := func(command, folder, printed string) string {
		res := "It ended with exit status 1 in 0.1 s.\nIt printed:\n```\n" + printed + "\n```"
		return strings.TrimPrefix(b.ts.callInstead(t.Context(), "run_command", toolArgs{Command: command, Folder: folder}, res), res)
	}
	for _, c := range [][4]string{
		{"python test_sums.py", "", "/bin/sh: python: command not found", "\n[Chimera: it's called python3 here. Call run_command again now with command \"python3 test_sums.py\".]"},
		{"cd x && python -m unittest", "", "/bin/sh: python: command not found", "\n[Chimera: it's called python3 here. Call run_command again now with command \"cd x && python3 -m unittest\".]"},
		{"pip install x", "", "zsh: command not found: pip", "\n[Chimera: it's called pip3 here. Call run_command again now with command \"pip3 install x\".]"},
		{"npm test", "", "npm: command not found", ""},
	} {
		if got := told(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("%s in %q: %q", c[0], c[1], got)
		}
	}
	for _, c := range [][3]string{ // the folder it runs in, named once more in its paths
		{"python3 project/test_sums.py", "project", "python3 test_sums.py"},
		{"python3 ./project/test_sums.py -v && cat 'project/test_sums.py'", "./project/", "python3 test_sums.py -v && cat 'test_sums.py'"},
		{"python3 project/none.py", "project", "python3 project/none.py"},
		{"python3 test_sums.py", "project", "python3 test_sums.py"},
		{"python3 project/test_sums.py", "", "python3 project/test_sums.py"},
		{"python3 project/test_sums.py", "~/project", "python3 project/test_sums.py"},
		{"echo project/", "project", "echo project/"},
	} {
		if got := b.ts.inItsFolder(c[0], c[1]); got != c[2] {
			t.Errorf("%s in %q runs as %s", c[0], c[1], got)
		}
	}
	if got := string(withArg("run_command", json.RawMessage(`{"cmd": "a", "folder": "x"}`), "command", "b && c")); got != `{"command":"b \u0026\u0026 c","folder":"x"}` {
		t.Errorf("its arguments then: %s", got)
	}
	// Code given with a script that's there: it's the script that runs.
	b.put("Documents/Chimera/My chat/project/test_sums.py", "print('the real one')\n")
	if py := findPython(); py != "" && canSandbox() {
		b.a.tools = &ToolScanner{ext: map[string]ToolInfo{"python": {Path: py}}}
		if res, _, _, _ := b.call("run_script", `{"code": "print('made up')", "path": "project/test_sums.py"}`); !strings.Contains(res, "the real one") || strings.Contains(res, "made up") || !strings.Contains(res, "it's `project/test_sums.py` that ran, not the code given with it") {
			t.Errorf("code with a script's path: %s", res)
		}
		if res, _, _, _ := b.call("run_script", `{"code": "print('mine')", "path": "project/none.py"}`); !strings.Contains(res, "mine") {
			t.Errorf("code with a path that isn't there: %s", res)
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
	if res, _, _, _ := b.call("search_files", `{"text": "sea"}`); strings.Contains(res, "only this chat's folder") {
		t.Errorf("this folder is all there is to search: %s", res)
	}
	b.ts.newest = "What does it say about the sea in the folder with my drafts?" // another one
	if res, _, _, _ := b.call("search_files", `{"path": "~/", "text": "sea"}`); !strings.Contains(res, "other.txt") {
		t.Errorf("a search of another folder: %s", res)
	}
	b.ts.newest = "What do I have about the sea?"
	if res, _, _, asked := b.call("search_files", `{"text": "sea"}`); len(asked) > 0 || !strings.HasSuffix(res, "[Chimera: only this chat's folder was searched. If the answer isn't in these, call search_files next with path \"~/Documents\" and text \"sea\".]") {
		t.Errorf("where else to look: %s", res)
	}
	if res, _, _, _ := b.call("search_files", `{"text": "mountain"}`); strings.Contains(res, "only this chat's folder was searched") {
		t.Errorf("found nothing: %s", res)
	}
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

// The chat's own files come before others of that name, and an undo that's asked for is one.
func TestTheChatsOwnFilesComeFirst(t *testing.T) {
	b := newDeskBench(t)
	const chat = "Documents/Chimera/My chat/"
	b.ts.inOllama = true
	for _, p := range []string{chat + "recipe.txt", "Documents/other/recipe.txt", "Documents/other/plan.txt"} {
		b.put(p, "lentils\n")
	}
	b.put(chat+"sea.png", string(pngOf(t, cutout(40, 20))))
	b.put("Documents/other/hill.png", string(pngOf(t, cutout(40, 20))))
	b.ts.newest = "Get rid of recipe.txt please"
	if res, _, _, asked := b.call("search_files", `{"path": "~", "text": "recipe.txt"}`); len(asked) > 0 || !strings.Contains(res, "It's the name of a file there: call read_file with path \"recipe.txt\"") || strings.Contains(res, "other") {
		t.Errorf("a file here by its name: %s", res)
	}
	b.ts.newest = "Move the images there"
	if res, _, _, asked := b.call("search_files", `{"path": "~/", "text": ".jpg|.jpeg|.png"}`); len(asked) > 0 || !strings.Contains(res, "`sea.png`") || strings.Contains(res, "hill.png") || strings.Contains(res, "call read_file") {
		t.Errorf("pictures here: %s", res)
	}
	if res, _, _, asked := b.call("search_files", `{"path": "~", "text": "png"}`); len(asked) > 0 || !strings.Contains(res, "`sea.png`") {
		t.Errorf("a kind of file: %s", res)
	}
	// One of them put in the home folder is read here, unless there's one there too.
	if res, _, bad, asked := b.call("read_file", `{"path": "~/recipe.txt"}`); bad || len(asked) > 0 || !strings.Contains(res, "lentils") {
		t.Errorf("a file here by another path: %s", res)
	}
	b.put(chat+"todo.txt", "bread\n") // the home folder has one too
	if got := b.ts.hereInstead("~/todo.txt") + b.ts.hereInstead("~/none.txt") + b.ts.hereInstead("recipe.txt") + b.ts.hereInstead("/etc/recipe.txt"); got != "" {
		t.Errorf("a file that's there, or none by that name: %s", got)
	}
	b.ts.newest = "Make a folder called Pics and move the images there"
	if res, _, _, _ := b.call("search_files", `{"path": "~/", "text": ".jpg|.png"}`); !strings.HasSuffix(res, "[Chimera: next, call organize_files with a change for each file that's meant, by its name.]") {
		t.Errorf("pictures to move: %s", res)
	}
	if res, _, bad, _ := b.call("read_file", `{"path": "~/sea.png"}`); !bad || !strings.Contains(res, "It needn't be read to be moved, renamed or copied: call organize_files now") {
		t.Errorf("a picture to move: %s", res)
	}
	for said, sorts := range map[string]bool{"What's in the picture?": false, "Delete the blurry pictures in this folder": false, "Delete sea.png": true} {
		b.ts.newest = said
		if res, _, _, _ := b.call("read_file", `{"path": "sea.png"}`); strings.Contains(res, "call organize_files now") != sorts {
			t.Errorf("%s: %s", said, res)
		}
	}
	b.ts.newest = "Where did I write that?"
	for _, text := range []string{"plan.txt", ".gif", "lentils", "hill"} { // not here, or words to look for everywhere
		args, _ := json.Marshal(map[string]string{"path": "~", "text": text})
		if res, _, _, _ := b.call("search_files", string(args)); !strings.Contains(res, "`~/Documents` was searched") {
			t.Errorf("%s: %s", text, res)
		}
	}

	b.call("organize_files", `{"changes": [{"do": "new_folder", "path": "kept"}]}`) // it could be undone too
	res, _, bad, _ := b.call("organize_files", `{"changes": [{"do": "move", "path": "recipe.txt", "to": "old/"}]}`)
	if bad || b.read(chat+"old/recipe.txt") == "" {
		t.Fatalf("a move: %s", res)
	}
	b.ts.newest = "Undo that please"
	if res, _, bad, _ = b.call("organize_files", `{"changes": [{"do": "trash", "path": "old/recipe.txt"}]}`); bad || !strings.HasPrefix(res, "The person asked to undo the last change, so Chimera did that") || b.read(chat+"recipe.txt") == "" {
		t.Errorf("something else for an undo: %s", res) // it's undone instead (undoMeant, engine_tools_meant.go)
	}
	if res, _, bad, _ = b.call("organize_files", `{"changes": [{"do": "undo"}]}`); bad || !strings.HasPrefix(res, "It's undone already") || !fileExists(filepath.Join(b.folder, "kept")) {
		t.Errorf("asking for the same undo itself took back the change before too: %s", res)
	}
	if res, _, bad, _ = b.call("organize_files", `{"changes": [{"do": "rename", "path": "recipe.txt", "to": "soup.txt"}]}`); bad || b.read(chat+"soup.txt") == "" {
		t.Errorf("another change after it: %s", res)
	}
	for said, want := range map[string]bool{"Undo that please": true, "no, put it back": true, "Oops, undo": true, "can you undo the last change?": true, "Move undo.txt to old": false, "Add an undo button to the page": false, "Put the pictures back to back": false} {
		if undoAsk.MatchString(said) != want {
			t.Errorf("%q asks for an undo: %v", said, !want)
		}
	}
}

// The message a reply answers reaches its tools: in a whole reply too "this folder" is the chat's, with no question
// asked, and something else isn't done for an undo.
func TestTheMessageReachesTheTools(t *testing.T) {
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	folder := chatFolderWith(t, map[string]string{"soup.txt": "Lentils.\n"})
	o.next(callsTool("list_files", `{"path": "~"}`), toolsSay("There's soup.txt."))
	_, reply := send(chatReq{Message: "What's in this folder?", Model: "tiny:4b", Here: true, ToolsOn: true, Folder: folder})
	if len(reply.Rounds) != 1 || len(reply.Rounds[0].Calls) != 1 || reply.Rounds[0].Calls[0].Error || !strings.Contains(reply.Rounds[0].Calls[0].Result, "soup.txt") {
		t.Errorf("the reply: %s", mustJSON(reply))
	}

	o.next(callsTool("organize_files", `{"changes": [{"do": "rename", "path": "soup.txt", "to": "stew.txt"}]}`), toolsSay("It's stew.txt now."))
	sess, _ := send(chatReq{Message: "Rename soup.txt to stew.txt", Model: "tiny:4b", Here: true, ToolsOn: true, Folder: folder})
	o.next(callsTool("organize_files", `{"changes": [{"do": "rename", "path": "stew.txt", "to": "old soup.txt"}]}`), callsTool("organize_files", `{"changes": [{"do": "undo"}]}`), toolsSay("It's soup.txt again."))
	_, reply = send(chatReq{SessionID: sess.ID, Message: "Undo that", Model: "tiny:4b", Here: true})
	if files, _ := filepath.Glob(filepath.Join(folder, "*")); len(files) != 1 || filepath.Base(files[0]) != "soup.txt" || len(reply.Rounds) != 2 || reply.Rounds[0].Calls[0].Error ||
		reply.Rounds[1].Calls[0].Error || !strings.HasPrefix(reply.Rounds[1].Calls[0].Result, "It's undone already, by your call before this one: Undone: renamed 1.") {
		t.Errorf("after the undo: %v, %s", files, mustJSON(reply))
	}

	// Two changes to be undone are two calls, the same one twice.
	undo := callsTool("organize_files", `{"changes": [{"do": "undo"}]}`)
	for i, name := range []string{"one.txt", "two.txt"} {
		o.next(callsTool("organize_files", fmt.Sprintf(`{"changes": [{"do": "rename", "path": %q, "to": %q}]}`, []string{"soup.txt", "one.txt"}[i], name)), toolsSay("Done."))
		sess, _ = send(chatReq{SessionID: sess.ID, Message: "Rename it to " + name, Model: "tiny:4b", Here: true})
	}
	o.next(undo, undo, toolsSay("Both are undone."))
	_, reply = send(chatReq{SessionID: sess.ID, Message: "Undo the last two changes please", Model: "tiny:4b", Here: true})
	if files, _ := filepath.Glob(filepath.Join(folder, "*")); len(files) != 1 || filepath.Base(files[0]) != "soup.txt" || len(reply.Rounds) != 2 || reply.Rounds[1].Calls[0].Error {
		t.Errorf("two changes undone: %v, %s", files, mustJSON(reply))
	}
}

// A test copy of the app, or a trial with a real model, keeps out of the Trash of whoever's computer it runs on.
func TestATestCopyKeepsOutOfTheTrash(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CHIMERA_TEST_QUIET", "1")
	p := filepath.Join(home, "recipe.txt")
	os.WriteFile(p, []byte("lentils"), 0o644)
	to, err := systemTrash(t.Context(), p)
	if b, _ := os.ReadFile(to); err != nil || !inDir(home, to) || string(b) != "lentils" {
		t.Errorf("it went to %q: %v", to, err)
	}
}
