package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// undoNow presses Undo for the bench's newest change.
func (b *deskBench) undoNow(id string) undone {
	b.t.Helper()
	u, err := b.a.undos().undo(context.Background(), id)
	if err != nil {
		b.t.Fatal(err)
	}
	return u
}

// newest is the chat's change that an undo is for.
func (b *deskBench) newest() fileUndo {
	u, _ := b.a.undos().newest(context.Background(), b.ts.permits.chat)
	return u
}

// open says whether a change can still be put back.
func (b *deskBench) undoOpen(id string) bool {
	open, _ := b.a.undos().state()
	return slices.Contains(open, id)
}

// Undo puts back the file it was about, not another that has its name by now. One the person has worked on since is
// still the same file.
func TestUndoIsForTheFileItself(t *testing.T) {
	const chat = chatHome + "/"
	for what, c := range map[string]struct {
		since func(at, away string)
		back  int
		words string
	}{
		"another file has its name": {func(at, away string) { os.Rename(at, away); os.WriteFile(at, []byte("my new report"), 0o644) }, 0, "report.docx (something else has its name now)"},
		"one of the same size":      {func(at, away string) { os.Rename(at, away); os.WriteFile(at, []byte("REPORT"), 0o644) }, 0, "report.docx (something else has its name now)"},
		"written on": {func(at, _ string) {
			f, _ := os.OpenFile(at, os.O_APPEND|os.O_WRONLY, 0)
			f.WriteString(", and more")
			f.Close()
		}, 1, ""},
		"gone": {func(at, _ string) { os.Remove(at) }, 0, "report.docx (it isn't there any more)"},
	} {
		b := newDeskBench(t)
		b.put(chat+"report.docx", "report")
		b.organize(`[{"do": "move", "path": "report.docx", "to": "Work/"}]`)
		at := filepath.Join(b.folder, "Work", "report.docx")
		c.since(at, at+".old")
		now, _ := os.ReadFile(at)
		u := b.undoNow(b.ts.lastUndo)
		if u.Back != c.back || !strings.Contains(u.words(), c.words) || (c.back > 0) != (b.read(chat+"report.docx") == string(now) && len(now) > 0) {
			t.Errorf("%s: %s; report.docx is %q", what, u.words(), b.read(chat+"report.docx"))
		}
		if left, _ := os.ReadFile(at); c.back == 0 && string(left) != string(now) {
			t.Errorf("%s: %q was moved away", what, now)
		}
	}

	// Another invoice.pdf went into the Trash since, and the first one is gone from it.
	b := newDeskBench(t)
	b.put(chat+"invoice.pdf", "from the shop")
	b.organize(`[{"do": "trash", "path": "invoice.pdf"}]`)
	id := b.ts.lastUndo
	at := b.newest().Steps[0].To
	os.Remove(at)
	if err := os.WriteFile(at, []byte("a lawyer's"), 0o644); err != nil {
		t.Fatal(err)
	}
	if u := b.undoNow(id); u.Back != 0 || !strings.Contains(u.words(), "invoice.pdf (it isn't in the Trash any more)") || b.read(chat+"invoice.pdf") != "" {
		t.Errorf("another one out of the Trash: %s", u.words())
	}

	// The person has put it back themselves.
	b.put(chat+"letter.txt", "dear")
	b.organize(`[{"do": "rename", "path": "letter.txt", "to": "l.txt"}]`)
	os.Rename(filepath.Join(b.folder, "l.txt"), filepath.Join(b.folder, "letter.txt"))
	if u := b.undoNow(b.ts.lastUndo); u.words() != "Nothing had to be put back." || b.undoOpen(b.ts.lastUndo) || b.read(chat+"letter.txt") != "dear" {
		t.Errorf("back already: %s", u.words())
	}
}

// A program that saves a file as a new one gives it the day the one before was made: it's still that file.
func TestUndoKnowsAFileSavedAsANewOne(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("a Mac says when a file was made")
	}
	b := newDeskBench(t)
	at := b.put(chatHome+"/letter.txt", "dear")
	b.organize(`[{"do": "move", "path": "letter.txt", "to": "Out/"}]`)
	at = filepath.Join(b.folder, "Out", "letter.txt")
	st, err := os.Lstat(at)
	if err != nil {
		t.Fatal(err)
	}
	made := bornAt(st)
	for _, err := range []error{os.WriteFile(at+".new", []byte("dear"), 0o644), os.Chtimes(at+".new", made, made)} { // a date before it was made is when it was made
		if err != nil {
			t.Fatal(err)
		}
	}
	f, _ := os.OpenFile(at+".new", os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(" Alex,")
	f.Close()
	if err := os.Rename(at+".new", at); err != nil {
		t.Fatal(err)
	}
	if u := b.undoNow(b.ts.lastUndo); u.Back != 1 || b.read(chatHome+"/letter.txt") != "dear Alex," {
		t.Errorf("%s; it was made %v, and this one %v", u.words(), made, bornAt(st))
	}
}

// savedAnew are the ways Chimera saves new words in a file that's there ("some words" at first).
func (b *deskBench) savedAnew() map[string]func(rel string) {
	tool := func(name string, args map[string]any) func(string) {
		return func(rel string) {
			args["path"] = rel
			j, _ := json.Marshal(args)
			b.call(name, string(j))
		}
	}
	return map[string]func(string){
		"write_file, replace": tool("write_file", map[string]any{"content": "all new\n", "mode": "replace"}),
		"write_file, append":  tool("write_file", map[string]any{"content": "more\n", "mode": "append"}),
		"edit_file":           tool("edit_file", map[string]any{"old_string": "some", "new_string": "SOME"}),
		"edit_file, several":  tool("edit_file", map[string]any{"edits": []map[string]string{{"old_string": "some", "new_string": "SOME"}, {"old_string": "words", "new_string": "WORDS"}}}),
		"Save files": func(rel string) {
			b.a.saveChatFiles(b.folder, []saveFile{{Path: rel, Content: "from a reply\n", Replace: true}}, false)
		},
	}
}

// A file Chimera saved anew after it was sorted is still that file, and goes back with its new words; on a system that
// doesn't say when a file was made too.
func TestUndoKnowsAFileChimeraSavedAnew(t *testing.T) {
	defer func(was func(was, now *os.File) []byte) { staysWithIt = was }(staysWithIt)
	for _, says := range []bool{true, false} {
		if !says {
			staysWithIt = func(_, _ *os.File) []byte { return nil }
		}
		for how := range newDeskBench(t).savedAnew() {
			b := newDeskBench(t)
			b.put(chatHome+"/a.txt", "some words\n")
			b.put(chatHome+"/b.txt", "other words\n")
			b.organize(`[{"do": "move", "path": "*.txt", "to": "sorted/"}]`)
			id := b.ts.lastUndo
			b.savedAnew()[how]("sorted/a.txt")
			now := b.read(chatHome + "/sorted/a.txt")
			if u := b.undoNow(id); now == "some words\n" || u.words() != "Put back 2 things." || b.read(chatHome+"/a.txt") != now {
				t.Errorf("%s (the system says when a file was made: %v): it held %q; %s", how, says, now, u.words())
			}
			b.have(chatHome, "a.txt", "b.txt", "notes.md")
		}
	}

	// Sorted twice, and written on by its person too: each change goes back.
	b := newDeskBench(t)
	at := func(p string) string { return filepath.Join(b.folder, filepath.FromSlash(p)) }
	b.put(chatHome+"/a.txt", "some words\n")
	b.organize(`[{"do": "move", "path": "a.txt", "to": "one/"}]`)
	first := b.ts.lastUndo
	b.organize(`[{"do": "move", "path": "one/a.txt", "to": "two/"}]`)
	second := b.ts.lastUndo
	b.savedAnew()["edit_file"]("two/a.txt")
	f, _ := os.OpenFile(at("two/a.txt"), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("mine\n")
	f.Close()
	b.savedAnew()["write_file, append"]("two/a.txt")
	for _, id := range []string{second, first} {
		if u := b.undoNow(id); u.Back != 1 || len(u.Not) > 0 {
			t.Errorf("sorted twice: %s", u.words())
		}
	}
	if got := b.read(chatHome + "/a.txt"); got != "SOME words\nmine\nmore\n" {
		t.Errorf("sorted twice: %q", got)
	}

	// Another file that has its name by then isn't it, nor one on another disk that has its number there.
	b = newDeskBench(t)
	b.put(chatHome+"/a.txt", "some words\n")
	b.organize(`[{"do": "move", "path": "a.txt", "to": "sorted/"}]`)
	id := b.ts.lastUndo
	os.Rename(at("sorted/a.txt"), at("sorted/mine.txt"))
	b.put(chatHome+"/sorted/a.txt", "some words of another\n")
	st, err := os.Lstat(at("sorted/a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	away := fileNote{Size: 5, Time: time.Now(), No: numberOnDisk(st)}
	if err := b.a.undos().keep(fileUndo{ID: "stick", Steps: []doneStep{{Do: "move", From: at("x.jpg"), To: "/Volumes/STICK/x.jpg", Is: &away}}}); err != nil {
		t.Fatal(err)
	}
	b.savedAnew()["edit_file"]("sorted/a.txt")
	if u := b.undoNow(id); u.Back != 0 || !strings.Contains(u.words(), "a.txt (something else has its name now)") || b.read(chatHome+"/sorted/a.txt") != "SOME words of another\n" {
		t.Errorf("another one that's edited: %s", u.words())
	}
	var list []fileUndo
	readKept(b.a.undos().path, &list)
	if is := list[len(list)-1].Steps[0].Is; is.Size != 5 || is.No != away.No {
		t.Errorf("one on another disk: %+v", is)
	}
}

// Something big takes its time to go back to its disk. Meanwhile other chats change what they like, the page has its list,
// and nobody undoes the same change once more.
func TestASlowUndoHoldsNobodyUp(t *testing.T) {
	held := putInTrash
	defer func() { putInTrash = held }()
	defer func(was func(was, now *os.File) []byte) { staysWithIt = was }(staysWithIt)
	staysWithIt = func(_, _ *os.File) []byte { return nil } // a system that doesn't say when a file was made
	b := newDeskBench(t)
	slowly := func(id string, meanwhile func()) (u undone) {
		t.Helper()
		begun, goOn, done, ended := make(chan bool, 1), make(chan bool), make(chan bool), make(chan bool)
		putInTrash = func(ctx context.Context, full string) (string, error) {
			begun <- true
			<-goOn
			return held(ctx, full)
		}
		go func() {
			defer close(done)
			u, _ = b.a.undos().undo(context.Background(), id)
		}()
		<-begun
		go func() {
			defer close(ended)
			meanwhile()
		}()
		select {
		case <-ended:
		case <-time.After(10 * time.Second):
			t.Error("it waits for the undo")
		}
		close(goOn)
		<-ended
		<-done
		return u
	}
	list := func() (out map[string][]string) {
		w := httptest.NewRecorder()
		b.a.handler().ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1/api/files-undo", nil))
		json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	b.put(chatHome+"/a.txt", "some words\n")
	b.put(chatHome+"/b.txt", "b")
	b.organize(`[{"do": "move", "path": "a.txt", "to": "In/"}, {"do": "copy", "path": "b.txt", "to": "In/"}]`)
	id, other := b.ts.lastUndo, ""
	b.put(chatHome+"/a.txt", "in its way")
	u := slowly(id, func() {
		if l := list(); !slices.Equal(l["now"], []string{id}) || !slices.Equal(l["open"], []string{id}) || len(l["undone"]) != 0 {
			t.Errorf("the page's list: %q", l)
		}
		if _, err := b.a.undos().undo(context.Background(), id); err == nil || err.Error() != "That's being undone right now." {
			t.Errorf("once more: %v", err)
		}
		b.organize(`[{"do": "rename", "path": "b.txt", "to": "c.txt"}]`)
		other = b.ts.lastUndo
		b.savedAnew()["edit_file"]("In/a.txt")
	})
	if u.Back != 1 || !strings.HasSuffix(u.words(), "; ~/Documents/Chimera/My chat/a.txt (something has its old name now).") {
		t.Errorf("%s", u.words())
	}
	if l := list(); !slices.Equal(l["open"], []string{id, other}) || len(l["now"])+len(l["undone"]) != 0 || b.newest().ID != other {
		t.Errorf("then: %q", l)
	}
	os.Remove(filepath.Join(b.folder, "a.txt"))
	if u := b.undoNow(id); u.words() != "Put back 1 thing." || b.read(chatHome+"/a.txt") != "SOME words\n" {
		t.Errorf("one that was saved anew meanwhile: %s", u.words())
	}
	b.have(chatHome, "a.txt", "c.txt", "notes.md")

	// So many others have come by its end that it isn't kept any more.
	b.organize(`[{"do": "copy", "path": "a.txt", "to": "d.txt"}]`)
	id = b.ts.lastUndo
	if u := slowly(id, func() {
		for range undoKept {
			b.a.undos().keep(fileUndo{ID: randomID(8), Steps: []doneStep{{Do: "folder"}}})
		}
	}); u.words() != "Put back 1 thing." || slices.Contains(list()["open"], id) {
		t.Errorf("with twenty after it: %s, %q", u.words(), list())
	}
}

// As long as something can still be put back, Undo stays: what stood in the way may go.
func TestUndoStaysWhileSomethingIsLeft(t *testing.T) {
	const chat = chatHome + "/"
	b := newDeskBench(t)
	for _, n := range []string{"a.jpg", "b.jpg", "c.jpg"} {
		b.put(chat+n, n)
	}
	// The older of two changes first: its photos are in a folder that has another name by now.
	b.organize(`[{"do": "move", "path": "*.jpg", "to": "Trip/"}]`)
	older := b.ts.lastUndo
	b.ts.lastUndo = ""
	b.organize(`[{"do": "rename", "path": "Trip", "to": "Rome"}]`)
	newer := b.ts.lastUndo
	if u := b.undoNow(older); u.Back != 0 || !strings.Contains(u.words(), "Nothing was put back. Not put back: ") || !b.undoOpen(older) {
		t.Fatalf("the older one first: %s, open %v", u.words(), b.undoOpen(older))
	}
	b.undoNow(newer)
	if u := b.undoNow(older); u.words() != "Put back 3 things." || b.undoOpen(older) {
		t.Fatalf("then: %s, open %v", u.words(), b.undoOpen(older))
	}
	b.have(chatHome, "a.jpg", "b.jpg", "c.jpg", "notes.md")

	// Stopped in the middle, it goes on from there.
	b.organize(`[{"do": "copy", "path": "a.jpg", "to": "1.jpg"}, {"do": "copy", "path": "a.jpg", "to": "2.jpg"}, {"do": "copy", "path": "a.jpg", "to": "3.jpg"}]`)
	id := b.ts.lastUndo
	ctx, stop := context.WithCancel(context.Background())
	u, err := b.a.undos().undo(meanwhile{ctx, func() {
		if !fileExists(filepath.Join(b.folder, "3.jpg")) {
			stop()
		}
	}}, id)
	if err != nil || u.words() != "Put back 1 thing, then it was stopped: the rest can still be put back." || !b.undoOpen(id) {
		t.Fatalf("stopped: %s %v", u.words(), err)
	}
	if u := b.undoNow(id); u.words() != "Put back 2 things." || b.undoOpen(id) {
		t.Fatalf("and again: %s", u.words())
	}
	b.have(chatHome, "a.jpg", "b.jpg", "c.jpg", "notes.md")

	// Its disk isn't there for a moment.
	disks := macDisks
	macDisks = filepath.Join(b.home, "Volumes")
	t.Cleanup(func() { macDisks = disks })
	b.put("Volumes/STICK/old/x.txt", "x")
	b.put("Downloads/film.mov", "film")
	if res, _, bad, _ := b.organize(`[{"do": "move", "path": "~/Downloads/film.mov", "to": "~/Volumes/STICK/old/"}]`); bad {
		t.Fatal(res)
	}
	id = b.ts.lastUndo
	stick := filepath.Join(b.home, "Volumes", "STICK")
	os.Rename(stick, stick+" out")
	if runtime.GOOS == "darwin" {
		if u := b.undoNow(id); !strings.HasSuffix(u.words(), "film.mov (the disk `STICK` isn't there now).") || !b.undoOpen(id) {
			t.Fatalf("with the disk away: %s", u.words())
		}
	}
	os.Rename(stick+" out", stick)
	if u := b.undoNow(id); u.Back != 1 || b.read("Downloads/film.mov") != "film" || b.undoOpen(id) {
		t.Fatalf("with the disk there again: %s", u.words())
	}

	// What was changed since is never put back, so it doesn't keep the button.
	b.organize(`[{"do": "copy", "path": "a.jpg", "to": "1.jpg"}]`)
	b.put(chat+"1.jpg", "something of its own")
	if u := b.undoNow(b.ts.lastUndo); !strings.Contains(u.words(), "it's been changed since") || b.undoOpen(b.ts.lastUndo) {
		t.Fatalf("changed since: %s", u.words())
	}
}

// Asked to undo "that" when something else was changed last, a model would put back what was sorted long before: the
// person is asked, and told which change it is.
func TestUndoSaysWhichChangeItIs(t *testing.T) {
	b := newDeskBench(t)
	for _, n := range []string{"a.png", "b.png"} {
		b.put(chatHome+"/"+n, n)
	}
	b.organize(`[{"do": "move", "path": "*.png", "to": "Pictures/"}]`)
	b.call("read_file", `{"path": "notes.md"}`)
	b.call("edit_file", `{"path": "notes.md", "old_string": "# Notes", "new_string": "# My notes"}`)
	b.answer = "no"
	res, shown, bad, asked := b.organize(`[{"do": "undo"}]`)
	if !bad || len(asked) != 1 || asked[0].Title != "Undo an earlier change to your files?" || !strings.HasPrefix(asked[0].Lines[0], "Moved 2, today at ") || asked[0].Lines[1] != "Changed after that: changed notes.md (1 place). That stays as it is." ||
		!strings.Contains(res, "What was changed last is something else (changed notes.md (1 place)): this doesn't undo it.") || shown != "Didn't undo an earlier change: you said no" {
		t.Fatalf("%s | %s | %+v", res, shown, asked)
	}
	b.have(chatHome, "Pictures/a.png", "Pictures/b.png", "notes.md")
	b.answer, b.ts.refused = "once", nil
	if res, shown, bad, _ = b.organize(`[{"do": "undo"}]`); bad || shown != "Undid an earlier change: put back 2 things." {
		t.Fatalf("%s | %s", res, shown)
	}
	b.have(chatHome, "a.png", "b.png", "notes.md")
	// With nothing changed after it, nobody is asked in the chat's own folder.
	b.organize(`[{"do": "rename", "path": "a.png", "to": "c.png"}]`)
	if res, shown, bad, asked = b.organize(`[{"do": "undo"}]`); bad || len(asked) > 0 || shown != "Undid the last change: put back 1 thing." {
		t.Fatalf("%s | %s | %+v", res, shown, asked)
	}
	// Nor does a call the model makes for "undo that" become an undo of what was sorted before the edit.
	b.call("edit_file", `{"path": "notes.md", "old_string": "# My notes", "new_string": "# Notes"}`)
	b.organize(`[{"do": "move", "path": "b.png", "to": "Pictures/"}]`)
	b.call("edit_file", `{"path": "notes.md", "old_string": "# Notes", "new_string": "# Our notes"}`)
	b.says("please undo that")
	if res, _, bad, _ = b.organize(`[{"do": "rename", "path": "Pictures/b.png", "to": "d.png"}]`); bad || !strings.HasPrefix(res, "Renamed `Pictures/b.png` to `d.png`.") {
		t.Fatalf("%s", res)
	}
	// Which calls count: one that wrote a file, not one that failed or only looked.
	for _, c := range []struct {
		call ToolCall
		want string
	}{
		{ToolCall{Name: "write_file", File: "a.txt", Shown: "Wrote `a.txt` (new, 1 line)"}, "wrote a.txt (new, 1 line)"},
		{ToolCall{Name: "write_file", File: "a.txt", Shown: "Couldn't write `a.txt`", Error: true}, ""},
		{ToolCall{Name: "read_file", Shown: "Read `a.txt`"}, ""},
		{ToolCall{Name: "run_command", Shown: "Ran `make`", Result: "It ended with exit status 0. Files: added `x`."}, "ran make"},
		{ToolCall{Name: "run_command", Shown: "Ran `ls`", Result: "It ended with exit status 0. " + noFilesChanged}, ""},
		{ToolCall{Name: "job_results", Shown: "Took in 1 job", Saved: map[string]string{"b.txt": "x", "a.txt": "y"}}, "saved a.txt and b.txt"},
		{ToolCall{Name: "organize_files", Shown: "Moved 2, then you stopped it", Undo: "u1", Error: true}, "moved 2, then you stopped it"},
	} {
		got, ok := changeOf(c.call)
		if ok != (c.want != "") || ok && got.words() != c.want {
			t.Errorf("%s: %q %v", c.call.Shown, got.words(), ok)
		}
	}
}

// What's left of a change, a file the person has deleted since say, doesn't keep the one before it from being undone. They
// may mean the later one, so they're asked; and when that can go back after all, it comes first.
func TestAnUndoGoesOnToTheChangeBefore(t *testing.T) {
	const undo = `[{"do": "undo"}]`
	bench := func() *deskBench {
		b := newDeskBench(t)
		for _, n := range []string{"x.csv", "a.txt", "b.txt"} {
			b.put(chatHome+"/"+n, n)
		}
		b.organize(`[{"do": "move", "path": "x.csv", "to": "tables/"}]`)
		b.organize(`[{"do": "move", "path": "*.txt", "to": "sorted/"}]`)
		return b
	}
	b := bench()
	os.Remove(filepath.Join(b.folder, "sorted", "a.txt"))
	if res, _, bad, asked := b.organize(undo); bad || len(asked) != 0 || res != "Undone: moved 2. Put back 1 thing. Not put back: `~/Documents/Chimera/My chat/a.txt` (it isn't there any more)." {
		t.Fatalf("the last: %s %+v", res, asked)
	}
	b.answer = "no"
	res, shown, bad, asked := b.organize(undo)
	if !bad || len(asked) != 1 || asked[0].Title != "Undo an earlier change to your files?" || !strings.HasPrefix(asked[0].Lines[0], "Moved 1, today at ") || asked[0].Lines[1] != "Changed after that: moved 2 (what's left of that can't go back now). That stays as it is." ||
		!strings.HasSuffix(res, " What was changed last is something else (moved 2), and nothing more of that can go back now.") || shown != "Didn't undo an earlier change: you said no" {
		t.Fatalf("a no: %s | %s | %+v", res, shown, asked)
	}
	b.have(chatHome, "tables/x.csv", "b.txt", "notes.md")
	b.answer, b.ts.refused = "once", nil
	if res, shown, bad, asked = b.organize(undo); bad || len(asked) != 1 || shown != "Undid an earlier change: put back 1 thing." || res != "Undone: moved 1. Put back 1 thing. What's left of a later change (moved 2) stays as it is: none of it can go back now." {
		t.Fatalf("a yes: %s | %s | %+v", res, shown, asked)
	}
	b.have(chatHome, "x.csv", "b.txt", "notes.md")
	// With none before it the last one is tried again, and says why.
	if res, _, bad, asked = b.organize(undo); !bad || len(asked) != 0 || res != "Nothing was put back. Not put back: `~/Documents/Chimera/My chat/a.txt` (it isn't there any more)." {
		t.Fatalf("again: %s %+v", res, asked)
	}

	// Asked for both at once, nobody has to say so twice.
	b = bench()
	os.Remove(filepath.Join(b.folder, "sorted", "a.txt"))
	b.says("Undo the last two changes please")
	if res, _, bad, asked = b.organize(`[{"do": "undo"}, {"do": "undo"}, {"do": "undo"}]`); bad || len(asked) != 0 || !strings.Contains(res, "Undone: moved 1. Put back 1 thing.") || !strings.HasSuffix(res, " There's nothing more to undo in this chat.") {
		t.Fatalf("two: %s %+v", res, asked)
	}
	b.have(chatHome, "x.csv", "b.txt", "notes.md")

	// Once what stood in its way is gone the later change is the one, and nothing is asked about the one before. To see
	// whether it can go back changes nothing.
	for _, c := range []struct {
		change   string
		way, out func(at func(string) string) error
	}{
		{`{"do": "move", "path": "a.txt", "to": "sorted/"}`, func(at func(string) string) error { return os.WriteFile(at("a.txt"), []byte("mine"), 0o644) }, func(at func(string) string) error { return os.Remove(at("a.txt")) }},
		{`{"do": "trash", "path": "a.txt"}`, func(at func(string) string) error { return os.WriteFile(at("a.txt"), []byte("mine"), 0o644) }, func(at func(string) string) error { return os.Remove(at("a.txt")) }},
		{`{"do": "copy", "path": "a.txt", "to": "c.txt"}`, func(at func(string) string) error { return os.Rename(at("c.txt"), at("d.txt")) }, func(at func(string) string) error { return os.Rename(at("d.txt"), at("c.txt")) }},
		{`{"do": "new_folder", "path": "Out"}, {"do": "move", "path": "a.txt", "to": "Out/"}`, func(at func(string) string) error { return os.Rename(at("Out"), at("Away")) }, func(at func(string) string) error { // back again, with nothing in it but what a look in the Finder leaves
			return errors.Join(os.Rename(at("Away/a.txt"), at("a.txt")), os.Rename(at("Away"), at("Out")), os.WriteFile(at("Out/.DS_Store"), []byte("Finder's"), 0o644))
		}},
	} {
		b = bench()
		b.organize(undo)
		b.organize("[" + c.change + "]")
		id, at := b.ts.lastUndo, func(p string) string { return filepath.Join(b.folder, p) }
		if err := c.way(at); err != nil {
			t.Fatal(err)
		}
		if u := b.undoNow(id); u.Back != 0 || !b.undoOpen(id) || b.newest().ID == id {
			t.Fatalf("%s: %s, open %v", c.change, u.words(), b.undoOpen(id))
		}
		if err := c.out(at); err != nil {
			t.Fatal(err)
		}
		was := fmt.Sprint(treeNow(b.home))
		if b.newest().ID != id || fmt.Sprint(treeNow(b.home)) != was {
			t.Errorf("%s: another one is the last, or something changed", c.change)
		}
		if res, _, bad, asked = b.organize(undo); bad || len(asked) != 0 || !strings.Contains(res, "Put back 1 thing.") {
			t.Errorf("%s: %s %+v", c.change, res, asked)
		}
		b.have(chatHome, "a.txt", "b.txt", "notes.md", "tables/x.csv")
	}
}

// What replies that go had changed is kept from the first on that can still be put back, less what's undone already.
func TestWhatIsLeftToUndo(t *testing.T) {
	b := newDeskBench(t)
	for id, gone := range map[string]time.Time{"open1": {}, "undone": time.Now(), "open2": {}} {
		if err := b.a.undos().keep(fileUndo{ID: id, Gone: gone}); err != nil {
			t.Fatal(err)
		}
	}
	did := func(undo, shown string) SessionMessage {
		return SessionMessage{Rounds: []ToolRound{{Calls: []ToolCall{{Name: "organize_files", Undo: undo, Shown: shown, File: map[bool]string{true: "a.txt"}[undo == ""]}}}}}
	}
	for _, c := range []struct {
		gone []SessionMessage
		want []fileChange
	}{
		{nil, nil},
		{[]SessionMessage{did("", "Wrote `a.txt`"), did("undone", "Moved 1"), did("too old", "Moved 2")}, nil},
		{[]SessionMessage{did("", "Wrote `a.txt`"), did("open1", "Moved 3"), did("undone", "Moved 1"), did("", "Changed `a.txt`")}, []fileChange{{"Moved 3", "open1"}, {"Changed `a.txt`", ""}}},
		{[]SessionMessage{{Undos: []fileChange{{"Moved 3", "open1"}, {"Wrote `b.txt`", ""}}}, did("open2", "Copied 4")}, []fileChange{{"Moved 3", "open1"}, {"Wrote `b.txt`", ""}, {"Copied 4", "open2"}}},
	} {
		if got := b.a.leftToUndo(c.gone); !slices.Equal(got, c.want) {
			t.Errorf("%s leaves %+v, not %+v", mustJSON(c.gone), got, c.want)
		}
	}
}

// A reply that sorted files and is written again, or goes as a message before it is changed, leaves its Undo with the
// reply in its place, for as long as there's something to put back.
func TestAReplyWrittenAgainKeepsItsUndo(t *testing.T) {
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	folder := chatFolderWith(t, map[string]string{"a.jpg": "a", "b.jpg": "b"})
	ask := chatReq{Message: "Go on", Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true}
	o.next(callsTool("organize_files", `{"changes":[{"do":"move","path":"*.jpg","to":"Holiday/"}]}`), callsTool("write_file", `{"path":"done.txt","content":"sorted"}`), toolsSay("Done."))
	sess, r := send(ask)
	id := r.Rounds[0].Calls[0].Undo
	if id == "" {
		t.Fatalf("nothing was sorted: %s", mustJSON(r))
	}
	want := []fileChange{{"Moved 2", id}, {r.Rounds[1].Calls[0].Shown, ""}}
	o.next(toolsSay("They're sorted already."))
	_, r = send(chatReq{SessionID: sess.ID, Regenerate: true, Model: "tiny:4b", Here: true})
	if !slices.Equal(r.Undos, want) || r.Content != "They're sorted already." {
		t.Fatalf("written again: %s", mustJSON(r))
	}
	// A message before it changed: the same, and a window that follows the new reply hears of it as it starts.
	first := 0
	o.next(callsTool("organize_files", `{"changes":[{"do":"undo"}]}`), toolsSay("I put them back."))
	gen, err := a.gens.Start(chatReq{SessionID: sess.ID, EditAt: &first, Message: "And on", Model: "tiny:4b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	if replay, _ := gen.Subscribe(); replay[0].Type != "started" || !slices.Equal(replay[0].Undos, want) {
		t.Errorf("as it starts: %s", mustJSON(replay[0]))
	}
	// Its model is told which change that is: a file was written after it.
	var q *openAsk
	waitFor(t, "the question", func() bool { gen.mu.Lock(); defer gen.mu.Unlock(); q = gen.ask; return q != nil })
	if q.ask.Title != "Undo an earlier change to your files?" || !strings.Contains(q.ask.Lines[1], "done.txt") {
		t.Errorf("asked %+v", q.ask)
	}
	if err := gen.answer(q.ask.ID, AskAnswer{Yes: true}); err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	if !fileExists(filepath.Join(folder, "a.jpg")) || fileExists(filepath.Join(folder, "Holiday")) {
		t.Fatal("they weren't put back")
	}
	// Once there's nothing left to put back, it goes with its reply.
	o.next(toolsSay("As they were."))
	if _, r = send(chatReq{SessionID: sess.ID, Regenerate: true, Model: "tiny:4b", Here: true}); len(r.Undos) > 0 {
		t.Errorf("undone already: %s", mustJSON(r.Undos))
	}
}

// Chimera ends while a call is at it, as the power goes, say: what the call had done by then is kept, and its Undo is
// under the reply that was cut off.
func TestAReplyCutOffKeepsTheUndoOfItsCall(t *testing.T) {
	b := newDeskBench(t)
	was := undoEvery
	undoEvery = 0
	t.Cleanup(func() { undoEvery = was })
	b.put(chatHome+"/a.txt", "a")
	kept := -1
	b.ts.status = func(s string) {
		if strings.HasPrefix(s, "Change 3 of 3") {
			kept = len(b.newest().Steps)
		}
	}
	b.organize(`[{"do": "copy", "path": "a.txt", "to": "b.txt"}, {"do": "copy", "path": "a.txt", "to": "c.txt"}, {"do": "copy", "path": "a.txt", "to": "d.txt"}]`)
	if kept != 2 {
		t.Errorf("at the third of three changes %d are kept", kept)
	}

	sess := b.a.sessions.New()
	sess.Messages = []SessionMessage{{Role: "user", Content: "Sort them"}, {Role: "assistant", Status: "pending", GenID: "gone", Rounds: []ToolRound{{Calls: []ToolCall{{Name: "organize_files", Undo: "told", Shown: "Moved 1"}}}}}}
	if err := b.a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	for _, u := range []fileUndo{{ID: "told", Chat: sess.ID}, {ID: "undone", Chat: sess.ID, Gone: time.Now()}, {ID: "other", Chat: "another"}, {ID: "cut", Chat: sess.ID, Words: "Moved 6"}} {
		if err := b.a.undos().keep(u); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 { // opened again, it's as it was
		w, r := httptest.NewRecorder(), httptest.NewRequest("GET", "/api/sessions/"+sess.ID, nil)
		r.SetPathValue("id", sess.ID)
		b.a.handleGetSession(w, r)
		var shown Session
		if err := json.Unmarshal(w.Body.Bytes(), &shown); err != nil {
			t.Fatal(err)
		}
		saved, err := b.a.sessions.Get(sess.ID)
		if err != nil {
			t.Fatal(err)
		}
		for what, s := range map[string]*Session{"shown": &shown, "saved": saved} {
			if m := s.Messages[1]; m.Status != "error" || !slices.Equal(m.Undos, []fileChange{{"Moved 6", "cut"}}) {
				t.Errorf("%s: %s", what, mustJSON(m))
			}
		}
	}
}

// An Undo that can't put a thing back leaves no empty folders where it was.
func TestAnUndoThatFailsMakesNoFolders(t *testing.T) {
	b := newDeskBench(t)
	b.put("Documents/Old job/in it/letter.txt", "dear")
	if res, _, bad, _ := b.organize(`[{"do": "trash", "path": "~/Documents/Old job/in it/letter.txt"}]`); bad {
		t.Fatal(res)
	}
	old := filepath.Join(b.home, "Documents", "Old job")
	for _, d := range []string{old, filepath.Join(b.home, ".Trash"), filepath.Join(b.home, ".local", "share", "Trash")} {
		es, _ := os.ReadDir(d)
		for _, e := range es {
			if err := os.RemoveAll(filepath.Join(d, e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	if u := b.undoNow(b.newest().ID); u.Back != 0 || len(u.Not) != 1 || fileExists(old) {
		t.Errorf("%+v; its folder is there again: %v", u, fileExists(old))
	}
}
