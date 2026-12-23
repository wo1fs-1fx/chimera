package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// meanwhile is a context with something that happens while whoever has it is at work.
type meanwhile struct {
	context.Context
	do func()
}

func (c meanwhile) Err() error { c.do(); return c.Context.Err() }

// farMove moves dir/from/stuff to dir/to as to another disk, and has change happen once its a.db is copied.
func farMove(t *testing.T, dir string, change func(stuff string)) error {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "to"), 0o755); err != nil {
		t.Fatal(err)
	}
	ctx := meanwhile{context.Background(), func() {
		if parts, _ := filepath.Glob(filepath.Join(dir, "to", ".stuff.*"+partSuffix, "a.db")); len(parts) > 0 && change != nil {
			change(filepath.Join(dir, "from", "stuff"))
			change = nil
		}
	}}
	err := between(filepath.Join(dir, "from", "stuff"), filepath.Join(dir, "to", "stuff"), func(in *heldFolder, name string, out *heldFolder, as string) error {
		return moveFar(ctx, in, name, out, as)
	})
	if change != nil {
		t.Fatal("nothing happened while it was moved")
	}
	return err
}

// stuffToMove is a folder with what a move to another disk has to bring there.
func stuffToMove(t *testing.T) (dir string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	stuff := filepath.Join(dir, "from", "stuff")
	old := time.Date(2024, 5, 6, 7, 8, 9, 0, time.Local)
	for _, err := range []error{os.MkdirAll(filepath.Join(stuff, "c", "empty"), 0o755), os.WriteFile(filepath.Join(stuff, "a.db"), []byte("record 1"), 0o600), os.WriteFile(filepath.Join(stuff, "b.txt"), []byte("b"), 0o644),
		os.WriteFile(filepath.Join(stuff, "c", "run.sh"), []byte("#!/bin/sh\n"), 0o755), os.Chtimes(filepath.Join(stuff, "a.db"), old, old), os.Chmod(filepath.Join(stuff, "c"), 0o555)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, d := range []string{"from", "to"} {
			_ = os.Chmod(filepath.Join(dir, d, "stuff", "c"), 0o755)
		}
	})
	return dir
}

// What the person saves in a folder while it's being moved to another disk is in the copy, or the folder stays: a file
// of the same name and size may hold other words.
func TestWhatIsSavedDuringAMoveIsntLost(t *testing.T) {
	for what, change := range map[string]func(stuff string){
		"another record, as long as the one before": func(s string) { os.WriteFile(filepath.Join(s, "a.db"), []byte("record 2"), 0o600) },
		"a file saved as a new one": func(s string) {
			os.WriteFile(filepath.Join(s, "a.db.new"), []byte("record 3"), 0o600)
			os.Rename(filepath.Join(s, "a.db.new"), filepath.Join(s, "a.db"))
		},
		"a file put in":     func(s string) { os.WriteFile(filepath.Join(s, "a2.db"), []byte("new"), 0o600) },
		"a file taken away": func(s string) { os.Remove(filepath.Join(s, "a.db")) },
		"a file renamed":    func(s string) { os.Rename(filepath.Join(s, "a.db"), filepath.Join(s, "z.db")) },
	} {
		dir := stuffToMove(t)
		var now map[string]string
		err := farMove(t, dir, func(s string) { change(s); now = treeNow(filepath.Join(dir, "from")) })
		if !errors.Is(err, errSavedMeanwhile) {
			t.Errorf("%s: %v", what, err)
		}
		if diff := treesDiffer(now, treeNow(filepath.Join(dir, "from"))); len(diff) > 0 {
			t.Errorf("%s: where it was, %q", what, diff)
		}
		if left := treeNow(filepath.Join(dir, "to")); len(left) > 0 {
			t.Errorf("%s: where it was to go there's %q", what, left)
		}
	}

	// With nothing saved meanwhile it's there, as it was, and gone here.
	dir := stuffToMove(t)
	was := treeNow(filepath.Join(dir, "from"))
	if err := farMove(t, dir, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if diff := treesDiffer(was, treeNow(filepath.Join(dir, "to"))); len(diff) > 0 || len(treeNow(filepath.Join(dir, "from"))) > 0 {
		t.Errorf("moved: %q, and here's %q", diff, treeNow(filepath.Join(dir, "from")))
	}
	for rel, want := range map[string]os.FileMode{"a.db": 0o600, "c": 0o555 | os.ModeDir, "c/run.sh": 0o755} {
		if st, err := os.Stat(filepath.Join(dir, "to", "stuff", rel)); err != nil || runtime.GOOS != "windows" && st.Mode() != want || rel == "a.db" && st.ModTime().Year() != 2024 {
			t.Errorf("%s: %v %v", rel, st, err)
		}
	}
}

// What can't be taken away where it was stays there. Once some of it is gone the new one is the only whole one, and
// isn't called a copy.
func TestAMoveTakenAwayInPart(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("a Mac's access lists")
	}
	for shut, some := range map[string]bool{"stuff deny delete": false, "stuff deny delete_child": true, "stuff/c deny delete": true, "stuff/c deny delete_child": true} {
		dir := stuffToMove(t)
		at, right, _ := strings.Cut(shut, " ")
		if out, err := exec.Command("/bin/chmod", "+a", "everyone "+right, filepath.Join(dir, "from", at)).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		t.Cleanup(func() { exec.Command("/bin/chmod", "-RN", dir).Run() })
		was := treeNow(filepath.Join(dir, "from"))
		err := farMove(t, dir, func(string) {})
		var too *staysToo
		if !errors.As(err, &too) || too.some != some || !strings.Contains(too.why, "its permissions don't let Chimera at it") {
			t.Errorf("%s: %+v", shut, err)
		}
		if diff := treesDiffer(was, treeNow(filepath.Join(dir, "to"))); len(diff) > 0 {
			t.Errorf("%s: there, %q", shut, diff)
		}
		if left := treeNow(filepath.Join(dir, "from")); (len(left) < len(was)) != some || len(left) == 0 || left["stuff/"] != was["stuff/"] {
			t.Errorf("%s: here, %q", shut, left)
		}
	}
}

// A locked file (the Finder's Get Info) is copied without its lock, which would keep the copy from getting its name.
// One in a folder keeps all of it from being taken off its disk.
func TestLockedFiles(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("a Mac's locks")
	}
	lock := func(how, p string) {
		t.Helper()
		if out, err := exec.Command("/usr/bin/chflags", how, p).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	dir := stuffToMove(t)
	b := filepath.Join(dir, "from", "stuff", "b.txt")
	lock("uchg", b)
	t.Cleanup(func() { exec.Command("/usr/bin/chflags", "-R", "nouchg", dir).Run() })
	was := treeNow(filepath.Join(dir, "from"))
	for from, to := range map[string]string{b: filepath.Join(dir, "b.txt"), filepath.Join(dir, "from", "stuff"): filepath.Join(dir, "stuff")} {
		if err := copyThing(context.Background(), from, to); err != nil {
			t.Errorf("a copy of %s: %v", filepath.Base(from), err)
		}
	}
	for _, p := range []string{"b.txt", "stuff/b.txt"} {
		if st, err := os.Lstat(filepath.Join(dir, p)); err != nil || isLocked(st) {
			t.Errorf("the copy %s: %v", p, err)
		}
	}
	_ = os.Chmod(filepath.Join(dir, "stuff", "c"), 0o755)
	err := farMove(t, dir, func(string) {})
	var too *staysToo
	if !errors.As(err, &too) || too.why != "b.txt is locked" {
		t.Fatalf("a folder with one in it, to another disk: %v", err)
	}
	for _, d := range []string{"from", "to"} { // whole here, and whole there
		if diff := treesDiffer(was, treeNow(filepath.Join(dir, d))); len(diff) > 0 {
			t.Errorf("%s: %q", d, diff)
		}
	}

	// Asked for by a model, a locked file stays, and the others are done.
	x := newDeskBench(t)
	x.put(chatHome+"/a.txt", "a")
	lock("uchg", x.put(chatHome+"/contract.txt", "signed"))
	t.Cleanup(func() { exec.Command("/usr/bin/chflags", "-R", "nouchg", x.home).Run() })
	res, _, bad, _ := x.organize(`[{"do": "move", "path": "contract.txt", "to": "old/"}, {"do": "move", "path": "a.txt", "to": "old/"}, {"do": "copy", "path": "contract.txt", "to": "copy.txt"}]`)
	if bad || !strings.Contains(res, "`contract.txt` is locked, so it stays as it is. The person can unlock it: in the Finder, Get Info.") || x.read(chatHome+"/copy.txt") != "signed" {
		t.Fatalf("%s", res)
	}
	x.have(chatHome, "contract.txt", "copy.txt", "notes.md", "old/a.txt")
	if u, err := x.a.undos().undo(context.Background(), x.ts.lastUndo); err != nil || u.Back != 2 {
		t.Fatalf("undone: %+v %v", u, err)
	}
	// Written over or changed, it says the same, not that macOS keeps Chimera out of the folder.
	for name, args := range map[string]string{"write_file": `{"path": "contract.txt", "content": "torn", "mode": "replace"}`, "edit_file": `{"path": "contract.txt", "old_string": "signed", "new_string": "torn"}`} {
		if res, _, bad, _ := x.call(name, args); !bad || !strings.Contains(res, " The person can unlock it: in the Finder, Get Info.") || strings.Contains(res, "System Settings") || x.read(chatHome+"/contract.txt") != "signed" {
			t.Errorf("%s: %s", name, res)
		}
	}
	x.have(chatHome, "a.txt", "contract.txt", "notes.md")
}
