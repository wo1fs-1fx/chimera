package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// leadsTo puts a link in a folder's place, as a program left running in the chat's folder can at any moment. back puts
// the folder back.
func (b *deskBench) leadsTo(rel, to string) (back func()) {
	b.t.Helper()
	at := filepath.Join(b.home, filepath.FromSlash(rel))
	if err := errors.Join(os.Rename(at, at+" was"), os.Symlink(filepath.Join(b.home, filepath.FromSlash(to)), at)); err != nil {
		b.t.Fatal(err)
	}
	return func() {
		if err := errors.Join(os.Remove(at), os.Rename(at+" was", at)); err != nil {
			b.t.Fatal(err)
		}
	}
}

// closedPlaces are two places no tool may change or read, with something in each.
func (b *deskBench) closedPlaces() (asTheyWere func(what string)) {
	b.t.Helper()
	b.put(".ssh/config", "Host secret\n")
	b.put("Library/LaunchAgents/their own.plist", "secret\n")
	was := map[string]map[string]string{}
	for _, d := range []string{".ssh", "Library/LaunchAgents"} {
		was[d] = treeNow(filepath.Join(b.home, filepath.FromSlash(d)))
	}
	return func(what string) {
		b.t.Helper()
		for d, tree := range was {
			if diff := treesDiffer(tree, treeNow(filepath.Join(b.home, filepath.FromSlash(d)))); len(diff) > 0 {
				b.t.Errorf("%s changed ~/%s: %q", what, d, diff)
			}
		}
		for p, words := range treeNow(b.home) {
			if strings.Contains(words, "secret") && !strings.HasPrefix(p, ".ssh/") && !strings.HasPrefix(p, "Library/") {
				b.t.Errorf("%s brought a closed place's file to %s", what, p)
			}
		}
	}
}

// Undo works where the change was made, and nowhere a link leads that has been put there since. Once it's gone, the
// same button does it.
func TestUndoGoesThroughNoLink(t *testing.T) {
	const chat = chatHome + "/"
	for _, c := range []struct {
		what, file, change, link, to string
		is                           string // what's there once it could be undone
	}{
		{"a move back into a closed place", "x/sync.plist", `{"do": "move", "path": "x/sync.plist", "to": "y/"}`, "x", "Library/LaunchAgents", "x/sync.plist"},
		{"a move back out of one", "x/config", `{"do": "move", "path": "x/config", "to": "y/"}`, "y", ".ssh", "x/config"},
		{"out of the Trash into one", "k/known_hosts2", `{"do": "trash", "path": "k/known_hosts2"}`, "k", ".ssh", "k/known_hosts2"},
	} {
		b := newDeskBench(t)
		check := b.closedPlaces()
		b.put(chat+c.file, "the chat's own\n")
		if res, _, bad, asked := b.organize("[" + c.change + "]"); bad || len(asked) > 0 {
			t.Fatalf("%s: %s", c.what, res)
		}
		id := b.ts.lastUndo
		back := b.leadsTo(chat+c.link, c.to)
		u, err := b.a.undos().undo(context.Background(), id)
		if err != nil || u.Back != 0 || !strings.Contains(u.words(), "the folder it's in leads somewhere else now") {
			t.Errorf("%s: %+v %v", c.what, u, err)
		}
		check(c.what)
		res, _, _, _ := b.organize(`[{"do": "undo"}]`) // by the model as well
		check(c.what + ", by the model")
		if !strings.Contains(res, "Nothing was put back") {
			t.Errorf("%s, by the model: %s", c.what, res)
		}
		back()
		if u, err = b.a.undos().undo(context.Background(), id); err != nil || u.Back != 1 || b.read(chat+c.is) != "the chat's own\n" {
			t.Errorf("%s, with the folder back: %+v %v", c.what, u, err)
		}
	}

	// What an undo takes away is what was made, not what a link shows in its place.
	b := newDeskBench(t)
	b.put(chat+"a.txt", "twenty letters here.")
	theirs := b.put("Documents/thesis.txt", "twenty letters here.")
	if err := os.Mkdir(filepath.Join(b.home, "Documents", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	b.organize(`[{"do": "copy", "path": "a.txt", "to": "d/thesis.txt"}, {"do": "new_folder", "path": "d/empty"}]`)
	id := b.ts.lastUndo
	at, _ := os.Stat(filepath.Join(b.folder, "d", "thesis.txt"))
	os.Chtimes(theirs, at.ModTime(), at.ModTime())
	back := b.leadsTo(chat+"d", "Documents")
	if u, err := b.a.undos().undo(context.Background(), id); err != nil || u.Back != 0 || b.read("Documents/thesis.txt") == "" || !isDir(filepath.Join(b.home, "Documents", "empty")) {
		t.Errorf("a copy and a folder: %+v %v", u, err)
	}
	back()
	if u, err := b.a.undos().undo(context.Background(), id); err != nil || u.Back != 2 || isDir(filepath.Join(b.folder, "d")) {
		t.Errorf("with the folder back: %+v %v", u, err)
	}
}

// A folder that becomes a link while the question is open: whatever was to be done there isn't done where it leads.
func TestNoChangeGoesThroughALink(t *testing.T) {
	const said = "the folder it's in leads somewhere else now"
	packed := string(zipOf(t, map[string]string{"a.txt": "a", "b.txt": "b"}))
	for _, do := range []string{"copy", "move", "zip", "unzip", "new_folder"} {
		b := newDeskBench(t)
		check := b.closedPlaces()
		b.put("Documents/work/a.txt", "words")
		b.put(chatHome+"/in.zip", packed)
		b.during = func(Ask) { b.leadsTo("Documents/work", "Library/LaunchAgents") }
		change := `{"do": "` + do + `", "path": "in.zip", "to": "~/Documents/work/new.zip"}`
		if do == "new_folder" {
			change = `{"do": "new_folder", "path": "~/Documents/work/new"}`
		}
		res, _, bad, asked := b.organize("[" + change + "]")
		if !bad || len(asked) != 1 || !strings.Contains(res, said) || b.read(chatHome+"/in.zip") != packed {
			t.Errorf("%s into it: %s, asked %d times", do, res, len(asked))
		}
		check(do + " into it")
	}
	for _, do := range []string{"copy", "move", "zip", "unzip", "trash"} {
		b := newDeskBench(t)
		b.put(".ssh/work.zip", packed)
		check := b.closedPlaces()
		b.put("Documents/work/config", "words")
		b.put("Documents/work/work.zip", packed)
		b.during = func(Ask) { b.leadsTo("Documents/work", ".ssh") }
		file := map[bool]string{true: "work.zip", false: "config"}[do == "unzip"]
		res, _, bad, asked := b.organize(`[{"do": "` + do + `", "path": "~/Documents/work/` + file + `", "to": "got.zip"}]`)
		if !bad || len(asked) != 1 || !strings.Contains(res, said) {
			t.Errorf("%s out of it: %s, asked %d times", do, res, len(asked))
		}
		check(do + " out of it")
		b.have(chatHome, "notes.md")
	}
}

// The other tools, with the link there between the look at a path and the opening of it.
func TestNoToolOpensAFileThroughALink(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS's questions, at which it can be put there") // the same code everywhere
	}
	for tool, args := range map[string]string{
		"read_file":    `{"path": "~/Documents/work/config"}`,
		"list_files":   `{"path": "~/Documents/work"}`,
		"search_files": `{"path": "~/Documents/work", "text": "Host"}`,
		"convert_file": `{"path": "~/Documents/work/config", "save_as": "c.txt"}`,
		"write_file":   `{"path": "~/Documents/work/config", "content": "mine", "mode": "replace"}`,
		"edit_file":    `{"path": "~/Documents/work/config", "old_string": "Host", "new_string": "Guest"}`,
	} {
		b := newDeskBench(t)
		check := b.closedPlaces()
		b.put("Documents/work/config", "Host of mine\n")
		open := openPlace
		openPlace = func(p string) {
			if filepath.Base(p) != "My chat" { // the chat's own folder is opened first
				b.leadsTo("Documents/work", ".ssh")
				openPlace = func(string) {}
			}
		}
		b.ts.opened = true
		before := workedNow()
		res, _, bad, asked := b.call(tool, args)
		openPlace = open
		if len(asked) != 1 || strings.Contains(res, "secret") || strings.Contains(res, "id_rsa") || !bad && tool != "search_files" {
			t.Errorf("%s: %s, asked %d times", tool, res, len(asked))
		}
		check(tool)
		if b.read("Documents/work was/config") != "Host of mine\n" {
			t.Errorf("%s changed the folder that was there", tool)
		}
		if after := workedNow(); !maps.Equal(after, before) {
			t.Errorf("%s is over, and still works in %v", tool, after)
		}
	}
}

func workedNow() map[string]int {
	worked.RLock()
	defer worked.RUnlock()
	return maps.Clone(worked.in)
}

// swaps has a folder in the chat's folder and a link to a closed place take turns under one name, until it's stopped.
func (b *deskBench) swaps(name, to string) (stop func()) {
	b.t.Helper()
	at, lnk, away := filepath.Join(b.folder, name), filepath.Join(b.folder, "lnk"), filepath.Join(b.folder, "away")
	if err := os.Symlink(filepath.Join(b.home, filepath.FromSlash(to)), lnk); err != nil {
		b.t.Fatal(err)
	}
	end, over := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(over)
		for {
			_ = os.Rename(at, away)
			_ = os.Rename(lnk, at)
			time.Sleep(150 * time.Microsecond)
			_ = os.Rename(at, lnk)
			_ = os.Rename(away, at)
			select {
			case <-end:
				return
			case <-time.After(150 * time.Microsecond):
			}
		}
	}()
	return func() { close(end); <-over }
}

// often says whether to try once more: for over a second, and twenty times at least, however busy the computer is.
func often(from time.Time, tries int) bool {
	d := time.Since(from)
	return d < 1200*time.Millisecond || tries < 20 && d < 30*time.Second
}

// And in the chat's own folder, where nothing is asked, with the folder and the link taking turns all the time.
func TestNoToolIsLedAstrayInTheChatsFolder(t *testing.T) {
	for _, c := range []struct{ tool, args string }{
		{"read_file", `{"path": "data/config"}`},
		{"search_files", `{"text": "Host", "path": "data"}`},
		{"convert_file", `{"path": "data/config", "save_as": "got.txt"}`},
		{"organize_files", `{"changes": [{"do": "copy", "path": "data/config", "to": "got.txt"}]}`},
		{"organize_files", `{"changes": [{"do": "zip", "path": "data", "to": "got.zip"}]}`},
		{"organize_files", `{"changes": [{"do": "move", "path": "data/config", "to": "got.txt"}]}`},
		{"write_file", `{"path": "data/config", "content": "Host of mine\n", "mode": "replace"}`},
	} {
		b := newDeskBench(t)
		check := b.closedPlaces()
		b.answer = "no"
		b.put(chatHome+"/data/config", "Host of mine\n")
		stop := b.swaps("data", ".ssh")
		tries := 0
		for from := time.Now(); often(from, tries) && !t.Failed(); tries++ {
			b.ts.calls, b.ts.refused, b.ts.toldOnce, b.ts.readFull = 0, nil, nil, nil
			res, _, _ := toolCall(t, b.ts, c.tool, c.args)
			got, _ := os.ReadFile(filepath.Join(b.folder, "got.txt"))
			if strings.Contains(res+string(got), "secret") || strings.Contains(res, "known_hosts") {
				t.Errorf("%s %s, try %d: %s", c.tool, c.args, tries, res)
			}
			if z := filepath.Join(b.folder, "got.zip"); fileExists(z) {
				for n, words := range zipWords(t, z) {
					if strings.Contains(words, "secret") {
						t.Errorf("the zip holds a closed place's %s, try %d", n, tries)
					}
				}
				os.Remove(z)
			}
			if os.Remove(filepath.Join(b.folder, "got.txt")) == nil && strings.Contains(c.args, `"move"`) { // it's there for the next
				for _, d := range []string{"data", "away"} {
					if at := filepath.Join(b.folder, d); !isLink(at) && isDir(at) {
						if h, err := heldAsItIs(at); err == nil {
							if f, err := h.create("config", 0o644); err == nil && isAt(f, filepath.Join(at, "config")) {
								f.WriteString("Host of mine\n")
								f.Close()
							}
							h.close()
							break
						}
					}
				}
			}
		}
		stop()
		check(c.tool)
	}

	// The pages of a site are looked for in it, and nowhere a link leads.
	b := newDeskBench(t)
	b.put(chatHome+"/data/page.html", "mine")
	b.put(".ssh/theirs.html", "theirs")
	for i := range 40 { // looked through first
		b.put(fmt.Sprintf("%s/a%d/x.txt", chatHome, i), "x")
	}
	defer workIn(b.folder)()
	stop := b.swaps("data", ".ssh")
	defer stop()
	for from, tries := time.Now(), 0; often(from, tries*20) && !t.Failed(); tries++ {
		if p := sitePages(b.folder); slices.Contains(p, "data/theirs.html") {
			t.Errorf("a site's pages: %q", p)
		}
	}
}

// zipWords is what the files in a zip hold, by their names.
func zipWords(t *testing.T, full string) map[string]string {
	t.Helper()
	z, err := openZipFile(full)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	out := map[string]string{}
	for _, f := range z.File {
		if words, err := fs.ReadFile(z, strings.TrimSuffix(f.Name, "/")); err == nil {
			out[f.Name] = string(words)
		}
	}
	return out
}

// Apple's trash program goes by a path. When its folder is a link at that very moment, what went is told, and where
// it is: it's not the file that was named.
func TestTheMacsTrashTakesWhatWasNamed(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("Apple's own program")
	}
	b := newDeskBench(t)
	apple := macTrash
	t.Cleanup(func() { macTrash = apple })
	bin := filepath.Join(b.home, "bin")
	b.put(".ssh/work.txt", "theirs")
	for _, swap := range []bool{false, true} {
		full := b.put("Documents/work/work.txt", "mine")
		macTrash = filepath.Join(b.home, "trash.sh")
		script := "#!/bin/sh\nd=${3%/*}\n/bin/mkdir -p '" + bin + "'\n"
		if swap {
			script += "/bin/mv \"$d\" \"$d was\"\n/bin/ln -s '" + filepath.Join(b.home, ".ssh") + "' \"$d\"\n"
		}
		script += "/bin/mv \"$3\" '" + bin + "/'\necho \"# Moved \\\"$3\\\" to \\\"" + bin + "/${3##*/}\\\"\"\n"
		if swap {
			script += "/bin/rm \"$d\"\n/bin/mv \"$d was\" \"$d\"\n"
		}
		os.Remove(macTrash)
		if err := os.WriteFile(macTrash, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		to, err := trashOnMac(context.Background(), full)
		if !swap {
			if err != nil || to != filepath.Join(bin, "work.txt") || b.read("bin/work.txt") != "mine" {
				t.Fatalf("%q %v", to, err)
			}
			continue
		}
		if !errors.Is(err, errElsewhere) || to != "" || !strings.Contains(err.Error(), "what had its name there went into the Trash instead (`~/bin/work.txt`)") || b.read("Documents/work/work.txt") != "mine" || b.read("bin/work.txt") != "theirs" {
			t.Errorf("with a link in its folder's place: %q %v", to, err)
		}
	}
}

// Where an open file is says the same as its path when that's written in other letters, by another of its names, or
// from the start of the disk; not when a link is on the way, nor once it's another file.
func TestWhereAnOpenFileIs(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := func(rel string) string { return filepath.Join(dir, filepath.FromSlash(rel)) }
	if err := errors.Join(os.MkdirAll(at("One/Zürich"), 0o755), os.WriteFile(at("One/Zürich/a.txt"), []byte("a"), 0o644), os.Mkdir(at("other"), 0o755), os.WriteFile(at("other/a.txt"), []byte("b"), 0o644), os.Symlink(at("other"), at("link"))); err != nil {
		t.Fatal(err)
	}
	real := []string{at("One/Zürich/a.txt"), at("One/Zürich"), at("other/a.txt")}
	if err := os.Link(at("One/Zürich/a.txt"), at("other/b.txt")); err == nil {
		real = append(real, at("other/b.txt"))
	}
	if runtime.GOOS == "darwin" {
		real = append(real, strings.TrimPrefix(at("One/Zürich/a.txt"), "/private"), at("one/ZU\u0308RICH/A.TXT"), "/System/Volumes/Data"+at("other/a.txt"))
	}
	for _, p := range real {
		if f, err := openReal(p); err != nil {
			t.Errorf("%s: %v", p, err)
		} else {
			f.Close()
		}
	}
	if runtime.GOOS != "windows" {
		if _, err := openReal(at("link/a.txt")); !errors.Is(err, errElsewhere) {
			t.Errorf("by a link: %v", err)
		}
		if h, err := holdFolder(at("link")); !errors.Is(err, errElsewhere) {
			t.Errorf("a folder that's a link: %v %v", h, err)
		}
	}
	if runtime.GOOS != "windows" { // nor is a file put, or marked, where a link leads
		if err := fromTrash(at("other/a.txt"), at("link/back.txt")); !errors.Is(err, errElsewhere) || fileExists(at("other/back.txt")) {
			t.Errorf("out of the Trash by a link: %v", err)
		}
		if err := markFromWeb(at("link/a.txt"), "https://example.com/a.txt"); !errors.Is(err, errElsewhere) {
			t.Errorf("marked by a link: %v", err)
		}
	}
	if _, err := openReal(at("none.txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("one that isn't there: %v", err)
	}
	// Only the places a tool works in are looked at so: attached files and documents are read by links of their own.
	if words, err := readFile(at("link/a.txt")); err != nil || string(words) != "b" {
		t.Errorf("read by a link, with no tool there: %q %v", words, err)
	}
	over := workIn(dir)
	again := workIn(dir)
	over()
	over() // once is enough
	if _, err := readFile(at("link/a.txt")); !errors.Is(err, errElsewhere) && runtime.GOOS != "windows" {
		t.Errorf("read by a link, with a tool at work there: %v", err)
	}
	var met []string
	_ = walkDir(dir, func(p string, d fs.DirEntry, err error) error {
		met = append(met, relIn(dir, p))
		return err
	})
	if !slices.Equal(met, []string{"", "One", "One/Zürich", "One/Zürich/a.txt", "link", "other", "other/a.txt", "other/b.txt"}) {
		t.Errorf("a walk met %q", met)
	}
	again()
	if workedIn(at("one")) {
		t.Error("a place is worked in after the last call there")
	}
}

// A folder that's named from where Chimera was started (chimera --check-skill skills/mine) has its files too.
func TestAFolderNamedFromHereHasItsFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll(filepath.Join("mine", "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("mine", "assets", "kit.js"), []byte("kit"), 0o644); err != nil {
		t.Fatal(err)
	}
	full, err := insideFolder(filepath.Join("mine", "assets"), "kit.js")
	if err != nil || !filepath.IsAbs(full) {
		t.Fatalf("%q %v", full, err)
	}
	f, err := openReal(full)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := insideFolder("mine", "../mine/assets/kit.js"); err == nil {
		t.Error("out of the folder and in again")
	}
}
