package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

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
