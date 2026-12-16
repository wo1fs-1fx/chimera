package main

// What a round keeps of the subject, and what it costs (vmc.go's plans): a snap sums the subject where it is
// and copies nothing when nothing changed; a file that's the same bytes as an earlier round's is linked to it,
// not copied; past twenty rounds the states no rule keeps are let go; a target too big to read each round
// isn't pinned; and what a crash left in the temporary folder is cleared once its process is gone.

import (
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// A snap that finds nothing changed and nothing new asked copies nothing: no round folder is made at all,
// let alone the subject's copy (a page with 1,500 files beside it cost 9 s a snap to find nothing changed).
func TestAVMCSnapThatFindsNothingChangedCopiesNothing(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	var seen [][]string
	old := vmcSnapHook
	t.Cleanup(func() { vmcSnapHook = old })
	vmcSnapHook = func(stage string) {
		if stage == "kept" {
			ents, _ := os.ReadDir(filepath.Join(l.Dir, "rounds"))
			var names []string
			for _, e := range ents {
				names = append(names, e.Name())
			}
			seen = append(seen, names)
		}
	}
	r, err := l.Snap(context.Background(), VMCSnapOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Fresh || r.N != 0 {
		t.Fatalf("a snap with nothing changed made round %d", r.N)
	}
	if !reflect.DeepEqual(seen, [][]string{{"0000"}}) {
		t.Errorf("as the snap had its sum the rounds were %v: it copied the subject first", seen)
	}
	// The sum it compared is the one a round keeps: changed, it's the new round's.
	sum, err := l.SumNow(context.Background())
	if err != nil || sum != r.StateSum {
		t.Errorf("the sum now is %s (%v), round 0's %s", sum, err, r.StateSum)
	}
	vmcRepaint(t, proj, vmcBlue, 300)
	now, _ := l.SumNow(context.Background())
	r1, err := l.Snap(context.Background(), VMCSnapOpts{})
	if err != nil || !r1.Fresh || r1.StateSum != now {
		t.Errorf("after a change: round %d fresh %v, its sum %s, SumNow said %s (%v)", r1.N, r1.Fresh, r1.StateSum, now, err)
	}
	if s, _ := vmcStateSum(l.StateDir(1)); s != r1.StateSum {
		t.Error("round 1's state isn't what its sum says")
	}
	if !fileExists(filepath.Join(l.RoundDir(1), "kept.json")) || !fileExists(filepath.Join(l.RoundDir(0), "kept.json")) {
		t.Error("a round doesn't say what it kept (kept.json)")
	}
}

// A round's file that's the same bytes as one an earlier round kept is linked to it, not copied; one that
// changed is copied; the state's sum is the same either way. One whose earlier copy isn't what kept.json says
// (changed by hand) isn't linked to.
func TestAVMCRoundsUnchangedFilesAreLinkedNotCopied(t *testing.T) {
	proj := t.TempDir()
	big := bytes.Repeat([]byte("model data "), 100_000)
	for rel, data := range map[string][]byte{"scene/big.bin": big, "scene/build.py": []byte("print('round one')\n"), "scene/notes.txt": []byte("notes")} {
		p := filepath.Join(proj, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rels := []string{"scene/big.bin", "scene/build.py", "scene/notes.txt"}
	ctx := context.Background()
	keep := func(state string, from []vmcLinkFrom) (string, map[string]vmcFileSum) {
		t.Helper()
		plan, err := vmcPlanFiles(proj, rels)
		if err != nil {
			t.Fatal(err)
		}
		plan = append(plan, vmcKeepFile{Rel: ".note.json", Data: []byte(`{"left": 0}`)}) // a note, not in the sum
		sum, sums, err := vmcPlanSum(ctx, plan)
		if err != nil {
			t.Fatal(err)
		}
		got, kept, err := vmcKeepPlanned(ctx, plan, sum, sums, state, from)
		if err != nil {
			t.Fatal(err)
		}
		if want, _ := vmcSumFiles(state, rels); got != want || got != sum {
			t.Errorf("the kept state's sum %s, its files' %s, the plan's %s", got, want, sum)
		}
		return got, kept
	}
	same := func(a, b string) bool {
		x, err1 := os.Stat(a)
		y, err2 := os.Stat(b)
		return err1 == nil && err2 == nil && os.SameFile(x, y)
	}
	s0 := filepath.Join(t.TempDir(), "0000", "state")
	_, kept0 := keep(s0, nil)
	os.WriteFile(filepath.Join(proj, "scene", "build.py"), []byte("print('round two')\n"), 0o644)
	s1 := filepath.Join(t.TempDir(), "0001", "state")
	keep(s1, []vmcLinkFrom{{state: s0, files: kept0}})
	if !same(filepath.Join(s0, "scene", "big.bin"), filepath.Join(s1, "scene", "big.bin")) {
		t.Error("the unchanged model was copied, not linked")
	}
	if same(filepath.Join(s0, "scene", "build.py"), filepath.Join(s1, "scene", "build.py")) {
		t.Error("the changed script was linked to the old one")
	}
	if b, _ := os.ReadFile(filepath.Join(s1, "scene", "build.py")); string(b) != "print('round two')\n" {
		t.Errorf("round two kept %q", b)
	}
	// An earlier copy changed by hand (its size no longer kept.json's) isn't linked to.
	os.WriteFile(filepath.Join(s0, "scene", "notes.txt"), []byte("changed by hand"), 0o644)
	s2 := filepath.Join(t.TempDir(), "0002", "state")
	keep(s2, []vmcLinkFrom{{state: s0, files: kept0}})
	if b, _ := os.ReadFile(filepath.Join(s2, "scene", "notes.txt")); string(b) != "notes" {
		t.Errorf("round three kept the hand-changed copy: %q", b)
	}
	// kept.json's paths that climb out aren't taken for a state's.
	for _, rel := range []string{"../x", "/etc/hosts", "a/../../b", "", "."} {
		if vmcStateRel(rel) {
			t.Errorf("%q passes as a path in a state", rel)
		}
	}
}

// Past twenty rounds a snap lets go of the kept states no rule keeps: round 0's, the last five's and the
// rounds they were compared with, the round with the person's markup and the best stay, with every round's
// pictures and record; the round says so, and ledger.md says how much room the visual memory takes.
func TestOldVMCRoundsLetTheirKeptStatesGoPastTwenty(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	ctx := context.Background()
	markup := filepath.Join(t.TempDir(), "markup.png")
	vmcTestPicture(t, markup, 1024, 683, vmcRed, 10, 10)
	for n := 1; n <= 24; n++ {
		opts := VMCSnapOpts{Force: true}
		if n == 3 {
			opts.Markups = map[string]string{"picture": markup}
		}
		if _, err := l.Snap(ctx, opts); err != nil {
			t.Fatal(err)
		}
	}
	keep := []int{0, 3, 19, 20, 21, 22, 23, 24} // 19: what round 20 was compared with
	for _, n := range l.Rounds() {
		has := fileExists(l.StateDir(n))
		if want := slices.Contains(keep, n); has != want {
			t.Errorf("round %d keeps its state: %v, want %v", n, has, want)
		}
		if !fileExists(filepath.Join(l.RoundDir(n), "entry.json")) || !fileExists(l.ViewPath(n, "picture", "clay")) {
			t.Errorf("round %d lost its record or its picture", n)
		}
	}
	all, _ := l.AllRounds()
	saidGone := false
	for _, r := range all {
		saidGone = saidGone || vmcSaysIn(r.Notes, "were let go")
	}
	if !saidGone {
		t.Error("no round says the kept copies were let go")
	}
	b, err := os.ReadFile(l.LedgerMDPath())
	if err != nil || !strings.Contains(string(b), "on disk") || !strings.Contains(string(b), "were let go") {
		t.Errorf("ledger.md doesn't say the room it takes or what was let go (%v)", err)
	}
	if code, out, _ := runVMC(t, "snap", proj, "--force"); code != 0 || !strings.Contains(out, "The visual memory takes ") {
		t.Errorf("the snap's words don't say the room it takes: %d %s", code, out)
	}
}

// The room a visual memory takes counts a file linked into many rounds once.
func TestAVMCsSizeCountsALinkedFileOnce(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows doesn't say which file a link is")
	}
	dir := t.TempDir()
	data := bytes.Repeat([]byte("x"), 100_000)
	os.MkdirAll(filepath.Join(dir, "rounds", "0000", "state"), 0o755)
	os.MkdirAll(filepath.Join(dir, "rounds", "0001", "state"), 0o755)
	a := filepath.Join(dir, "rounds", "0000", "state", "big.bin")
	if err := os.WriteFile(a, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(a, filepath.Join(dir, "rounds", "0001", "state", "big.bin")); err != nil {
		t.Skip("no hard links here")
	}
	if got := (&VMCLedger{Dir: dir}).Size(); got != int64(len(data)) {
		t.Errorf("the size is %d, want %d", got, len(data))
	}
}

// vmcHugePNG writes a PNG's header for a picture w × h with no pixels after it: enough for its size to be read,
// in a few bytes (a 30,000 × 30,000 PNG of zeros is about 100 KB).
func vmcHugePNG(t *testing.T, p string, w, h int) {
	t.Helper()
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	chunk := func(kind string, data []byte) {
		binary.Write(&b, binary.BigEndian, uint32(len(data)))
		b.WriteString(kind)
		b.Write(data)
		binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(append([]byte(kind), data...)))
	}
	head := make([]byte, 13)
	binary.BigEndian.PutUint32(head[0:], uint32(w))
	binary.BigEndian.PutUint32(head[4:], uint32(h))
	head[8], head[9] = 8, 2
	chunk("IHDR", head)
	chunk("IEND", nil)
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A target bigger than any view (30,000 × 30,000) isn't pinned: reading it every round cost 2 s and 1 GB in
// sips. It's refused at once, with words, and one put in targets/ by hand isn't read either.
func TestAVMCTargetTooBigToReadEachRoundIsntPinned(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	huge := filepath.Join(proj, "huge.png")
	vmcHugePNG(t, huge, 30_000, 30_000)
	start := time.Now()
	err := l.AddTarget(context.Background(), "picture", huge, "", "")
	if err == nil || !strings.Contains(err.Error(), "more than a target can be") {
		t.Errorf("pinning a 30,000 × 30,000 picture: %v", err)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("refusing it took %s", took)
	}
	if code, _, errOut := runVMC(t, "target", proj, "--view", "picture", "--image", huge); code != 1 || !strings.Contains(errOut, "30,000 × 30,000") {
		t.Errorf("through the command: %d %q", code, errOut)
	}
	pinned := filepath.Join(l.Dir, "targets", "huge.png")
	if err := os.MkdirAll(filepath.Dir(pinned), 0o755); err != nil {
		t.Fatal(err)
	}
	vmcHugePNG(t, pinned, 30_000, 30_000)
	if _, err := vmcDecodeTarget(pinned); err == nil || !strings.Contains(err.Error(), "more than a target can be") {
		t.Errorf("one put there by hand was read: %v", err)
	}
}

// What a snap's run left in the temporary folder when its process was killed (a copy of the subject, a
// page's look) is cleared once that process is gone; a folder of a process still running is never touched.
func TestVMCRunFoldersOfAProcessThatsGoneAreCleared(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sleep")
	}
	dead := exec.Command("true")
	if err := dead.Run(); err != nil {
		t.Skip("no true command")
	}
	alive := exec.Command("sleep", "30")
	if err := alive.Start(); err != nil {
		t.Skip("no sleep command")
	}
	t.Cleanup(func() { alive.Process.Kill(); alive.Wait() })
	mk := func(pid int) string {
		d, err := os.MkdirTemp("", "chimera-vmc-"+strconv.Itoa(pid)+"-run-")
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(d, "machine.blend"), []byte("a copy"), 0o644)
		t.Cleanup(func() { os.RemoveAll(d) })
		return d
	}
	gone, running, mine := mk(dead.Process.Pid), mk(alive.Process.Pid), mk(os.Getpid())
	other, err := os.MkdirTemp("", "chimera-chrome-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(other) })
	vmcSweepOnce = sync.Once{}
	vmcSweepRunFolders()
	if fileExists(gone) {
		t.Error("a gone process's run folder is still there")
	}
	for _, d := range []string{running, mine, other} {
		if !fileExists(d) {
			t.Errorf("%s was taken", filepath.Base(d))
		}
	}
}
