package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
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
		res, _, bad, asked := b.call(tool, args)
		openPlace = open
		if len(asked) != 1 || strings.Contains(res, "secret") || strings.Contains(res, "id_rsa") || !bad && tool != "search_files" {
			t.Errorf("%s: %s, asked %d times", tool, res, len(asked))
		}
		check(tool)
		if b.read("Documents/work was/config") != "Host of mine\n" {
			t.Errorf("%s changed the folder that was there", tool)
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
