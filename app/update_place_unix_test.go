//go:build !windows

package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
)

// A Mac's app is for everybody who uses the computer, whoever updated it.
func TestANewAppsFoldersAreOpenToAll(t *testing.T) {
	r := newUpdateRig(t)
	files := map[string][]byte{"Contents/Info.plist": []byte("<plist/>"), "Contents/MacOS/chimera": []byte("a program"), "Contents/Resources/deep/er/one.txt": []byte("one")}
	sys := updatePlatform{Program: "Contents/MacOS/chimera"}
	var bodies [][]byte
	for name, b := range files {
		sys.Files = append(sys.Files, updateFile{Path: name, SHA256: sumOf(b), Size: int64(len(b)), Run: name == sys.Program})
		sys.Bytes += int64(len(b))
		bodies = append(bodies, b)
	}
	s := newUpdateStore(t.TempDir())
	s.keys = onlyKey(r.key)
	if _, err := s.add(writeUpdate(t, r.key, testManifest(stampB, map[string]updatePlatform{"darwin/arm64": sys}), bodies...), "1.3.0", stampA); err != nil {
		t.Fatal(err)
	}
	defer syscall.Umask(syscall.Umask(0o077)) // a person who keeps what they make to themselves
	dir := filepath.Join(t.TempDir(), "new")
	if err := unpackUpdate(context.Background(), s.madeAt(stampB), sys, dir); err != nil {
		t.Fatal(err)
	}
	seen := 0
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		want := os.FileMode(0o644)
		if d.IsDir() || filepath.Base(p) == "chimera" {
			want = 0o755
		}
		if seen++; fi.Mode().Perm() != want {
			t.Errorf("%s: %v, not %v", p, fi.Mode().Perm(), want)
		}
		return nil
	})
	if seen != 9 {
		t.Errorf("it holds %d files and folders", seen)
	}
}

// Some network drives know no locks. Chimera works on one all the same, and doesn't fall over as it lets go.
func TestADiskThatKnowsNoLocks(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("a pipe stands in for one here, and only a Mac's knows no locks")
	}
	dir := t.TempDir()
	if err := errors.Join(os.Mkdir(filepath.Join(dir, "updates"), 0o755), syscall.Mkfifo(finishLock(dir), 0o600)); err != nil {
		t.Fatal(err)
	}
	if !finisherGone(dir, 0) {
		t.Error("it would wait for a finisher that isn't there")
	}
}
