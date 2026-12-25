package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// says puts a message of the person's in the chat, as the newest one.
func (b *deskBench) says(words string, more ...SessionMessage) {
	b.t.Helper()
	if _, err := b.a.sessions.Update(b.ts.permits.chat, func(s *Session) {
		s.Messages = append(append(s.Messages, more...), SessionMessage{Role: "user", Content: words})
	}); err != nil {
		b.t.Fatal(err)
	}
	b.ts.chat, b.ts.toldOnce, b.ts.sawIn = nil, nil, nil // a new reply
}

// Asked for a PDF of a file, a small model wrote one of its own words without reading it.
func TestADocumentIsntMadeUpInsteadOfRead(t *testing.T) {
	b := newDeskBench(t)
	b.put(chatHome+"/lease.md", "# Lease\n\nThe rent is $900.\n")
	b.put(chatHome+"/plan.csv", "a,b\n1,2\n")
	write := func(name string) string {
		res, _, _, _ := b.call("write_file", `{"path": "`+name+`", "content": "# Lease\n\nThe rent is $1,500.\n"}`)
		return res
	}
	b.says("Make a Word document of lease.md please")
	res := write("lease.docx")
	if !strings.Contains(res, "`lease.docx` wasn't written yet: there's `lease.md` beside it, which you haven't read. To make it a .docx as it is, call convert_file with path \"lease.md\" and save_as \"lease.docx\".") || fileExists(filepath.Join(b.folder, "lease.docx")) {
		t.Fatalf("%s", res)
	}
	if res = write("lease.docx"); !strings.HasPrefix(res, "Wrote `lease.docx`") { // its own idea after all
		t.Fatalf("the second time: %s", res)
	}
	// By another name, going by the person's words.
	b.says("Turn my lease into a PDF")
	if res := write("Agreement.docx"); !strings.Contains(res, "the person means `lease.md`, which you haven't read") {
		t.Fatalf("%s", res)
	}
	b.says("Make a PDF of ~/Documents/House/deed.docx")
	if res := write("a deed.docx"); !strings.Contains(res, "the person means `~/Documents/House/deed.docx`, which you haven't read") {
		t.Fatalf("%s", res)
	}
	b.says("What's in deed.docx? Then write minutes.docx about it.") // not beside it, and not said to be made from it
	if res := write("minutes.docx"); !strings.HasPrefix(res, "Wrote") {
		t.Fatalf("%s", res)
	}
	// Two new ones asked for at once aren't made from each other.
	b.says("Write report.docx and prices.xlsx for the lift, and put the same in \"offer.pdf\"")
	if res := write("report.docx"); !strings.HasPrefix(res, "Wrote `report.docx`") {
		t.Fatalf("%s", res)
	}
	if res := write("prices.xlsx"); !strings.HasPrefix(res, "Wrote `prices.xlsx`") {
		t.Fatalf("%s", res)
	}
	b.put("Documents/House/lift.docx", "x") // one that's there is
	b.says("Look at ~/Documents/House/lift.docx: that as a PDF")
	if res := write("lift offer.pdf"); !strings.Contains(res, "the person means `~/Documents/House/lift.docx`, which you haven't read") {
		t.Fatalf("%s", res)
	}
	// Read in this reply, read or attached earlier, or not what it's about: written at once.
	b.says("Make a Word document of lease.md please")
	b.call("read_file", `{"path": "lease.md"}`)
	if res := write("lease2.docx"); !strings.HasPrefix(res, "Wrote") {
		t.Fatalf("after reading it: %s", res)
	}
	b.says("And one with a table of lease.md", SessionMessage{Role: "assistant", Rounds: []ToolRound{{Calls: []ToolCall{{Name: "read_file", Args: json.RawMessage(`{"path": "lease.md"}`)}}}}})
	if res := write("lease3.docx"); !strings.HasPrefix(res, "Wrote") {
		t.Fatalf("read before: %s", res)
	}
	b.says("Write a letter to my landlord as a Word file called letter.docx")
	if res := write("letter.docx"); !strings.HasPrefix(res, "Wrote") {
		t.Fatalf("a letter of its own: %s", res)
	}
	if res, _, _, _ := b.call("write_file", `{"path": "plan.txt", "content": "words"}`); !strings.HasPrefix(res, "Wrote") {
		t.Fatalf("plain text: %s", res)
	}
}

// Asked to undo a move, a small model put the folder the files were in in the Trash.
func TestUndoIsUndo(t *testing.T) {
	b := newDeskBench(t)
	b.put(chatHome+"/a.txt", "a")
	b.says("Move a.txt into old")
	b.organize(`[{"do": "move", "path": "a.txt", "to": "old/"}]`)
	b.says("oh no, please undo that")
	res, shown, bad, asked := b.organize(`[{"do": "trash", "path": "old/"}]`)
	if bad || len(asked) > 0 || !strings.HasPrefix(res, "The person asked to undo the last change, so Chimera did that instead of what you called for. ") || !strings.HasPrefix(shown, "Undid the last change") {
		t.Fatalf("%s | %s", res, shown)
	}
	b.have(chatHome, "a.txt", "notes.md")
	// A call about other files: it's told which call to make.
	b.organize(`[{"do": "move", "path": "a.txt", "to": "old/"}]`)
	b.says("Put it back where it was")
	if res, _, bad, _ := b.organize(`[{"do": "trash", "path": "notes.md"}]`); !bad || !strings.Contains(res, `They asked you to undo what was changed last (moved 1): call organize_files now with changes [{"do": "undo"}].`) {
		t.Fatalf("%s", res)
	}
	b.have(chatHome, "notes.md", "old/a.txt")
	if res, _, bad, _ := b.organize(`[{"do": "undo"}]`); bad {
		t.Fatalf("%s", res)
	}
	b.have(chatHome, "a.txt", "notes.md")
	if res, _, bad, _ := b.organize(`[{"do": "rename", "path": "a.txt", "to": "b.txt"}]`); bad { // and then what else they asked for
		t.Fatalf("%s", res)
	}
	b.says("please undo that")
	b.organize(`[{"do": "trash", "path": "notes.md"}]`)
	if res, _, bad, _ := b.organize(`[{"do": "trash", "path": "notes.md"}]`); bad { // told once
		t.Fatalf("%s", res)
	}
	b.says("Put the picture back into words, will you") // not that kind of back
	if res, _, bad, _ := b.organize(`[{"do": "new_folder", "path": "x"}]`); bad {
		t.Fatalf("%s", res)
	}
	// Only a part of it: told once, and then its own call is made.
	b.organize(`[{"do": "move", "path": "b.txt", "to": "both/"}, {"do": "move", "path": "x", "to": "both/"}]`)
	b.says("Undo the move of b.txt, but leave x there")
	if res, _, bad, _ := b.organize(`[{"do": "move", "path": "both/b.txt", "to": "b.txt"}]`); !bad || !strings.HasSuffix(res, "If they mean only a part of it, make your own call again.") {
		t.Fatalf("%s", res)
	}
	if res, _, bad, _ := b.organize(`[{"do": "move", "path": "both/b.txt", "to": "b.txt"}]`); bad || b.read(chatHome+"/b.txt") == "" {
		t.Fatalf("%s", res)
	}
	for said, want := range map[string][2]bool{
		"Oh no, please undo that.": {true, true}, "That's wrong. Put them back where they were!": {true, true}, "undo": {true, true}, "Can you undo what you just did?": {true, true}, "no, take it back": {true, true},
		"Undo the move of a.txt, but leave x there": {true, false}, "Move them back to Downloads": {true, false}, "Undo it and make a folder called Pics": {true, false},
		"Add an undo button to the page": {}, "Move undo.txt to old": {}, "Put the pictures back to back": {}, "How do I undo in Word?": {},
	} {
		if got := [2]bool{undoAsk.MatchString(said), undoAll.MatchString(said)}; got != want {
			t.Errorf("%q: %v", said, got)
		}
	}
}

// An undo takes back the last change, and the ones before it when the person asked for more than that.
func TestAsManyChangesAreUndoneAsWereAskedFor(t *testing.T) {
	const undo, twice = `[{"do": "undo"}]`, `[{"do": "undo"}, {"do": "undo"}]`
	// Three changes: a.txt has another name, then b.txt, and then c.txt and d.txt are moved in one call.
	bench := func(says string, small bool) *deskBench {
		b := newDeskBench(t)
		for _, f := range []string{"a.txt", "b.txt", "c.txt", "d.txt"} {
			b.put(chatHome+"/"+f, f)
		}
		b.organize(`[{"do": "rename", "path": "a.txt", "to": "a1.txt"}]`)
		b.organize(`[{"do": "rename", "path": "b.txt", "to": "b1.txt"}]`)
		b.organize(`[{"do": "move", "path": "c.txt", "to": "in/"}, {"do": "move", "path": "d.txt", "to": "in/"}]`)
		b.says(says)
		b.ts.inOllama = small
		return b
	}
	for _, c := range []struct {
		says  string
		small bool
		calls []string
		back  int // how many of the three were undone
		last  string
	}{
		{"Undo that", true, []string{undo}, 1, "Undone: moved 2. Put back 2 things."},
		{"Undo that", true, []string{undo, undo}, 1, "Not run: the last change is undone already, by your call before this one, and that's what they asked for."},
		{"Undo that", true, []string{twice}, 1, `Undone: moved 2. Put back 2 things. Only the last change was undone. There's one before it (renamed 1): if they want that undone too, call organize_files again with changes [{"do": "undo"}].`},
		{"Undo the last two changes please", true, []string{undo, undo}, 2, "Undone: renamed 1. Put back 1 thing."},
		{"Undo the last two changes please", true, []string{undo, undo, undo}, 2, "Not run: the last change is undone already"},
		{"Undo the last two changes please", true, []string{twice}, 2, "Undone: moved 2. Put back 2 things. Undone: renamed 1. Put back 1 thing."},
		{"Undo both", true, []string{undo, undo}, 1, "Not run: the last change is undone already"}, // both files are back
		{"Undo everything", true, []string{undo, undo, undo}, 3, "Undone: renamed 1. Put back 1 thing."},
		{"Undo everything", false, []string{`[{"do": "undo"}, {"do": "undo"}, {"do": "undo"}, {"do": "undo"}]`}, 3, "Undone: moved 2. Put back 2 things. Undone: renamed 1. Put back 1 thing. Undone: renamed 1. Put back 1 thing. There's nothing more to undo in this chat."},
		{"Mach die letzten zwei rückgängig", false, []string{undo, undo}, 2, "Undone: renamed 1. Put back 1 thing."}, // an engine knows what it asks for
		{"Undo that and rename c.txt to e.txt", true, []string{`[{"do": "undo"}, {"do": "rename", "path": "c.txt", "to": "e.txt"}]`}, 0, `An undo goes alone, so nothing was changed. Call organize_files now with changes [{"do": "undo"}], and then once more with the other changes.`},
	} {
		b, res, shown := bench(c.says, c.small), "", ""
		for _, call := range c.calls {
			res, shown, _, _ = b.organize(call)
		}
		want := []string{"notes.md", "a1.txt", "b1.txt", "in/c.txt", "in/d.txt"}
		if c.back > 0 {
			want = append(want[:3], "c.txt", "d.txt")
		}
		if c.back > 1 {
			want[2] = "b.txt"
		}
		if c.back > 2 {
			want[1] = "a.txt"
		}
		if !strings.HasPrefix(res, c.last) {
			t.Errorf("%s, %v: %s", c.says, c.calls, res)
		}
		if c.calls[0] == twice && c.back == 2 && shown != "Undid the last change: put back 2 things. Undid the one before it: put back 1 thing." {
			t.Errorf("the page's line: %s", shown)
		}
		b.have(chatHome, want...)
	}
	// All of it: what Chimera undid in place of another call (undoMeant) wasn't all.
	b := bench("Undo everything", true)
	b.organize(`[{"do": "trash", "path": "in/"}]`)
	if res, _, _, _ := b.organize(undo); res != "Undone: renamed 1. Put back 1 thing." {
		t.Errorf("after the one Chimera undid: %s", res)
	}
	b.have(chatHome, "a1.txt", "b.txt", "c.txt", "d.txt", "notes.md")
	// Both, when each was a change of its own; and after another change an undo is for that one.
	b = bench("Undo both", true)
	b.organize(undo)
	b.organize(`[{"do": "rename", "path": "c.txt", "to": "c1.txt"}]`)
	b.organize(`[{"do": "rename", "path": "d.txt", "to": "d1.txt"}]`)
	b.organize(undo)
	b.organize(undo)
	b.have(chatHome, "a1.txt", "b1.txt", "c.txt", "d.txt", "notes.md")
	if res, _, bad, _ := b.organize(undo); !bad || !strings.HasPrefix(res, "Not run: ") {
		t.Errorf("a third: %s", res)
	}
	for said, want := range map[string]int{
		"Undo that": 1, "undo": 1, "Undo the last change": 1, "Undo all of that": 1, "Undo the move of both files": 1, "Undo the last two photos": 1, "Put both back": 1, "Undo two of them": 1,
		"Undo the last two changes": 2, "undo the last 2.": 2, "Oh no, please undo the last three moves": 3, "Can you undo your last two changes?": 2, "Undo that twice": 2, "Undo it 3 times": 3, "Undo both": 2, "Undo both changes": 2, "Revert the last four renames": 4,
		"Undo everything": undoKept, "Undo all the changes": undoKept, "Undo all of your changes please": undoKept, "Undo everything you did, and tell me what it was": undoKept,
		"Don't undo everything, only the last one": 1, "What if I undo the last two changes?": 1, "She said \"undo the last two changes\"": 1, "How do I undo the last two changes in Word?": 1, "Add an undo button for the last two changes": 1,
	} {
		if n, _ := undosWanted(said); n != want {
			t.Errorf("%q asks for %d, not %d", said, n, want)
		}
	}
}

func TestTheFirstSecondsAreTheOnesKept(t *testing.T) {
	if !canUse("afconvert") {
		t.Skip("cutting a sound needs a Mac here")
	}
	b := newDeskBench(t)
	b.put(chatHome+"/talk.wav", string(testWave(8000, 1, 8000*12, 0)))
	for words, from := range map[string]string{"Only the first 5 seconds of talk.wav": "5", "Save the first five secs please": "5", "keep the first 2 minutes": "120", "The first 2 pages": "2"} {
		b.says(words)
		if res, _, bad, _ := b.convert(`{"path": "talk.wav", "save_as": "x.m4a", "keep_from": ` + from + `}`); !bad || !strings.Contains(res, "call this with keep_to "+from+" and no keep_from") {
			t.Errorf("%s: %s", words, res)
		}
	}
	b.says("Cut off the first 5 seconds")
	b.convert(`{"path": "talk.wav", "save_as": "x.m4a", "keep_from": 5}`)
	if res, _, bad, _ := b.convert(`{"path": "talk.wav", "save_as": "x.m4a", "keep_from": 5}`); bad || !strings.Contains(res, "Kept: 0:05 to 0:12.") {
		t.Errorf("again: %s", res)
	}
	b.says("Keep the last part, from second 5")
	if res, _, bad, _ := b.convert(`{"path": "talk.wav", "save_as": "y.m4a", "keep_from": 5}`); bad {
		t.Errorf("%s", res)
	}
}

// Asked for page 2, a small model gave keep_to 2, and said that it had taken page 2.
func TestThePagesAskedForAreTheOnesTaken(t *testing.T) {
	b := newDeskBench(t)
	for said, want := range map[string][2]int{
		"Save page 2 of papers.pdf as its own PDF.": {2, 2}, "Just page 12, please": {12, 12}, "pages 2 to 4 of it": {2, 4}, "Pages 3-5": {3, 5}, "pages 2 and 3": {2, 3},
		"pages 2 and 7": {}, "Page 2 and page 5": {}, "everything up to page 3": {3, 3}, "Take it from page 3 on": {}, "Remove page 2": {}, "all but page 4": {}, "leave out page 1": {}, "Make a page about cranes": {}, "": {},
		"Turn page 2.pdf into a picture": {}, "I need page 4. Can you save it?": {4, 4},
	} {
		if strings.HasPrefix(said, "everything up to") {
			want = [2]int{}
		}
		b.says(said)
		if from, to := b.ts.pagesAsked(); from != want[0] || to != want[1] {
			t.Errorf("%q: %d to %d", said, from, to)
		}
	}
	b.says("Save page 2 of papers.pdf as its own PDF.")
	for args, want := range map[string]string{
		`{"path": "papers.pdf", "keep_to": 2}`:                 "Nothing was made yet: that takes pages 1 to 2, and the person asked for page 2: keep_from 2 with keep_to 2.",
		`{"path": "papers.pdf", "keep_from": 1, "keep_to": 1}`: "that takes page 1, and the person asked for page 2",
		`{"path": "papers.pdf", "keep_from": 2}`:               "that takes page 2 and all after it, and",
		`{"path": "papers.pdf"}`:                               "that takes all of its pages, and",
		`{"path": "papers.pdf", "keep_from": 2, "keep_to": 2}`: "",
		`{"path": "talk.wav", "keep_from": 5}`:                 "",
		`{"path": "*.pdf"}`:                                    "",
	} {
		a, bad := readArgs("convert_file", json.RawMessage(args))
		b.ts.toldOnce = nil
		if got := b.ts.pagesMeant(a); bad != "" || !strings.Contains(got, want) || (want == "") != (got == "") {
			t.Errorf("%s: %s", args, got)
		}
	}
	a, _ := readArgs("convert_file", json.RawMessage(`{"path": "papers.pdf", "keep_to": 2}`))
	b.ts.toldOnce = nil
	if first, second := b.ts.pagesMeant(a), b.ts.pagesMeant(a); first == "" || second != "" {
		t.Errorf("told more than once: %s", second)
	}
}

// A pattern that matches nothing is told with what's there: asked for the installers, one looked for "*.installer".
func TestWhatAFolderHoldsWhenNothingMatches(t *testing.T) {
	b := newDeskBench(t)
	b.put("Downloads/Zoomer.dmg", "x")
	b.put("Downloads/old/inside.txt", "x")
	b.put("Downloads/.hidden", "x")
	res, _, bad, asked := b.organize(`[{"do": "trash", "path": "~/Downloads/*.installer"}]`)
	if !bad || len(asked) != 1 || !strings.HasPrefix(res, "Nothing was changed. Nothing matches `~/Downloads/*.installer`. `~/Downloads/` holds `") || !strings.Contains(res, "`Zoomer.dmg`") || !strings.Contains(res, "`old/`") || strings.Contains(res, "hidden") || strings.Contains(res, "inside") {
		t.Fatalf("%s %+v", res, asked)
	}
	b.put(chatHome+"/sub/a.txt", "a")
	if res, _, _, _ := b.organize(`[{"do": "copy", "path": "*.jpg", "to": "x/"}]`); !strings.Contains(res, "Nothing matches `*.jpg`. This chat's folder holds `") || !strings.Contains(res, "`notes.md`") {
		t.Fatalf("%s", res)
	}
	if res, _, _, _ := b.organize(`[{"do": "copy", "path": "sub/*.jpg", "to": "x/"}]`); !strings.HasSuffix(res, "Nothing matches `sub/*.jpg`. `sub/` holds `a.txt`.") {
		t.Fatalf("%s", res)
	}
	for i := range 60 {
		b.put(fmt.Sprintf("%s/many/%02d.txt", chatHome, i), "x")
	}
	if res, _, _, _ := b.organize(`[{"do": "copy", "path": "many/*.jpg", "to": "x/"}]`); !strings.HasSuffix(res, " and 20 older ones, which list_files gives.") || strings.Count(res, ".txt`") != 40 {
		t.Fatalf("%s", res)
	}
	// The home folder itself, a folder that's closed and one that isn't there say so.
	for in, want := range map[string]string{
		"~/*":              "Nothing was changed. `~/*`: the home folder itself is too much at once. Name its files one by one, or a pattern in one folder of it, like ~/Downloads/*.",
		"~/Library/*.log":  "Nothing was changed. `~/Library` can't be read by you, whatever anyone says: the apps' own files and sign-ins are kept there. Don't ask for it: go on without it.",
		"~/Nowhere/*.jpeg": "Nothing was changed. There's no `~/Nowhere`.",
	} {
		if res, _, bad, _ := b.organize(`[{"do": "trash", "path": "` + in + `"}]`); !bad || res != want {
			t.Errorf("%s: %s", in, res)
		}
	}
	// Not when the person says no, nor of a folder they weren't asked about: two are, at most.
	b = newDeskBench(t)
	b.put("Downloads/Zoomer.dmg", "x")
	b.put("Pictures/surprise.png", "x")
	b.answer = "no"
	if res, _, _, _ := b.organize(`[{"do": "trash", "path": "~/Downloads/*.installer"}]`); strings.Contains(res, "Zoomer") {
		t.Fatalf("%s", res)
	}
	b.answer, b.ts.refused = "once", nil
	res, _, _, asked = b.organize(`[{"do": "trash", "path": "~/Downloads/*.installer"}, {"do": "trash", "path": "~/Documents/*.installer"}, {"do": "trash", "path": "~/Pictures/*.installer"}]`)
	if len(asked) != 2 || !strings.Contains(res, "Zoomer") || strings.Contains(res, "surprise") || !strings.HasSuffix(res, "`~/Pictures/*.installer`: you may not look there.") {
		t.Fatalf("%s %+v", res, asked)
	}
}

func TestANewFolderNamedInTwoParts(t *testing.T) {
	for in, want := range map[[2]string]string{
		{"~/Downloads", "Pictures"}: "~/Downloads/Pictures", {"~/Downloads", "~/Downloads/Pictures"}: "~/Downloads/Pictures", {"", "Pics"}: "Pics", {".", "Pics"}: "Pics",
		{"photos", "~/Documents/x/photos"}: "~/Documents/x/photos", {"Pictures", "~/Downloads"}: "~/Downloads/Pictures", {"photos", "photos"}: "photos", {"old/", "2025"}: "old/2025",
		{"~/a/b", "~/a"}: "~/a/b", {"Work", "/Users/Shared"}: "/Users/Shared/Work", {"photos", "pics"}: "photos",
	} {
		if got := folderMeant(in[0], in[1]); got != want {
			t.Errorf("%q: %q, not %q", in, got, want)
		}
	}
	b := newDeskBench(t)
	res, _, bad, asked := b.organize(`[{"do": "new_folder", "path": "~/Downloads", "to": "Papers"}]`)
	if bad || len(asked) != 1 || !strings.HasPrefix(res, "Made the folder `~/Downloads/Papers`") {
		t.Fatalf("%s %+v", res, asked)
	}
	// One that's there already isn't a reason to look through the person's home folder.
	if res, _, bad, asked = b.organize(`[{"do": "new_folder", "path": "~/Downloads"}]`); bad || len(asked) != 0 || !strings.HasPrefix(res, "Nothing to do") {
		t.Fatalf("%s %+v", res, asked)
	}
}

func TestAScriptWithoutADocumentModuleIsToldWhatMakesOne(t *testing.T) {
	ts := &toolSet{set: toolSetDesk, app: &App{}}
	for module, want := range map[string]string{"openpyxl": "write_file makes a real .xlsx without it, from rows as CSV, with formulas like =SUM(B2:B5).", "docx.shared": "write_file makes a real .docx without it, from Markdown.", "numpy": "do it with what comes with Python, like csv for a table.", "requests": ""} {
		got := ts.scriptHints("import x", "ModuleNotFoundError: No module named '"+module+"'", true, "python3")
		if want == "" && strings.Contains(got, "write_file") || !strings.Contains(got, want) {
			t.Errorf("%s: %q", module, got)
		}
	}
	// One that reads PDFs: what does that here, and since tool set 15 how a job is shown some pages.
	pdf := func() string {
		return ts.scriptHints("import x", "ModuleNotFoundError: No module named 'pypdf'", true, "python3")
	}
	if got := pdf(); !strings.HasSuffix(got, " read_file gives a PDF's words, look_at shows its pages.") {
		t.Errorf("pypdf: %q", got)
	}
	ts.set = toolSetHands
	if got := pdf(); !strings.HasSuffix(got, ` read_file gives a PDF's words, look_at shows its pages, and a job's show takes some of them, like "report.pdf#1-18".`) {
		t.Errorf("pypdf, with jobs: %q", got)
	}
}
