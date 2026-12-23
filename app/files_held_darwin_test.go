package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// A file Chimera saves anew keeps what its person put on it: tags and a comment, that it's hidden, who else may read it,
// and the day it was made. What goes with its old words doesn't stay, and one that may not be taken away stays as it is.
func TestAFileSavedAnewKeepsWhatItsPersonPutOnIt(t *testing.T) {
	summer := time.Date(2026, 7, 14, 18, 30, 0, 0, time.Local)
	const tags, comment, letters = "com.apple.metadata:_kMDItemUserTags", "com.apple.metadata:kMDItemFinderComment", "com.apple.TextEncoding"
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(args[0], args[1:]...).CombinedOutput()
		if err != nil {
			t.Fatalf("%q: %v %s", args, err, out)
		}
		return string(out)
	}
	about := func(p string) string { // its flags and who may do what
		_, list, _ := strings.Cut(run("/bin/ls", "-leO", p), "\n")
		// On a busy Mac ls can't always ask who that is, and prints nobody's id instead of the name.
		list = strings.ReplaceAll(list, "FFFFEEEE-DDDD-CCCC-BBBB-AAAAFFFFFFFE", "user:nobody")
		return fmt.Sprint(strings.Fields(run("/bin/ls", "-lO", p))[4], list)
	}
	for how := range newDeskBench(t).savedAnew() {
		b := newDeskBench(t)
		p := b.put(chatHome+"/a.txt", "some words\n")
		if err := os.Chtimes(p, summer, summer); err != nil { // a date before it was made is when it was made
			t.Fatal(err)
		}
		f, _ := os.OpenFile(p, os.O_RDWR, 0)
		for _, n := range []string{tags, comment, letters} {
			if err := setFileAttr(f, n, []byte("its "+n)); err != nil {
				t.Fatal(err)
			}
		}
		f.Close()
		run("/usr/bin/chflags", "hidden", p)
		run("/bin/chmod", "+a", "nobody allow read", p)
		was := about(p)

		// A copy byte by byte, to another disk say, has its marks and dates as they are.
		from, _ := os.Open(p)
		to, _ := os.Create(filepath.Join(b.home, "copy.txt"))
		st, err := from.Stat()
		if err != nil {
			t.Fatal(err)
		}
		likeIt(from, to, st, 0o640)
		if got, _ := fileAttr(to, letters); string(got) != "its "+letters {
			t.Errorf("a copy's marks: %q", got)
		}
		if like, err := to.Stat(); err != nil || !bornAt(like).Equal(summer) || !like.ModTime().Equal(summer) || like.Mode() != 0o640 || !strings.HasPrefix(about(to.Name()), "hidden") {
			t.Errorf("a copy: %v made %v (%v)", like, bornAt(like), err)
		}
		from.Close()
		to.Close()

		b.savedAnew()[how]("a.txt")
		if b.read(chatHome+"/a.txt") == "some words\n" {
			t.Fatalf("%s: it wasn't saved", how)
		}
		st, err = os.Lstat(p)
		if err != nil || !bornAt(st).Equal(summer) || time.Since(st.ModTime()) > time.Hour {
			t.Errorf("%s: made %v, changed %v (%v)", how, bornAt(st), st.ModTime(), err)
		}
		if now := about(p); now != was || !strings.Contains(now, "hidden") || !strings.Contains(now, "allow read") {
			t.Errorf("%s: it was %q, and is %q", how, was, now)
		}
		f, _ = os.Open(p)
		for n, stays := range map[string]bool{tags: true, comment: true, letters: false} {
			if got, ok := fileAttr(f, n); ok != stays || stays && string(got) != "its "+n {
				t.Errorf("%s: %s: %q %v", how, n, got, ok)
			}
		}
		f.Close()

		held := b.read(chatHome + "/a.txt")
		run("/bin/chmod", "+a", "everyone deny delete", p)
		t.Cleanup(func() { exec.Command("/bin/chmod", "-N", p).Run() })
		b.savedAnew()[how]("a.txt")
		if got, _ := filepath.Glob(filepath.Join(b.folder, ".chimera-save-*")); b.read(chatHome+"/a.txt") != held || len(got) > 0 {
			t.Errorf("%s, one that may not be taken away: it holds %q, and %q is left", how, b.read(chatHome+"/a.txt"), got)
		}
	}
}

// Two names can change places at one stroke, a file's and a link's: what a held folder opens is what was looked at,
// never what a link by that name leads to, in the same folder too.
func TestAHeldFolderOpensNoLink(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := func(n string) string { return filepath.Join(dir, filepath.FromSlash(n)) }
	for _, err := range []error{os.Mkdir(at("d"), 0o755), os.Mkdir(at("keys"), 0o755), os.WriteFile(at("a.txt"), []byte("mine"), 0o644), os.WriteFile(at("d/a.txt"), []byte("mine"), 0o644),
		os.WriteFile(at("key"), []byte("theirs"), 0o644), os.WriteFile(at("keys/a.txt"), []byte("theirs"), 0o644), os.Symlink("key", at("link")), os.Symlink("keys", at("links"))} {
		if err != nil {
			t.Fatal(err)
		}
	}
	stop, over := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(over)
		here := uintptr(1<<64 + atCWD)
		swap := func(a, b string) error {
			pa, e1 := syscall.BytePtrFromString(at(a))
			pb, e2 := syscall.BytePtrFromString(at(b))
			if err := errors.Join(e1, e2); err != nil {
				return err
			}
			if _, _, e := syscall.Syscall6(488, here, uintptr(unsafe.Pointer(pa)), here, uintptr(unsafe.Pointer(pb)), 2, 0); e != 0 { // renameatx_np, RENAME_SWAP
				return e
			}
			return nil
		}
		for {
			if err := errors.Join(swap("a.txt", "link"), swap("d", "links")); err != nil {
				t.Error(err)
				return
			}
			select {
			case <-stop:
				return
			default:
			}
		}
	}()
	h, err := holdFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer h.close()
	read := func(in *heldFolder, name string) string {
		f, err := in.open(name)
		if err != nil {
			return ""
		}
		defer f.Close()
		b, _ := io.ReadAll(f)
		return string(b)
	}
	opened, theirs := 0, 0
	for from := time.Now(); often(from, opened/5); {
		got := []string{read(h, "a.txt")}
		if in, err := h.folder("d"); err == nil {
			got = append(got, read(in, "a.txt"))
			in.close()
		}
		for _, g := range got {
			switch g {
			case "mine":
				opened++
			case "theirs":
				theirs++
			}
		}
	}
	close(stop)
	<-over
	if theirs > 0 || opened < 100 {
		t.Errorf("of what was opened %d were the file, and %d what a link led to", opened, theirs)
	}
}
