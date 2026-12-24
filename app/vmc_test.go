package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

var (
	vmcRed  = color.NRGBA{R: 200, G: 30, B: 20, A: 255}
	vmcBlue = color.NRGBA{R: 20, G: 60, B: 210, A: 255}
)

// vmcTestPicture writes a PNG w × h: a grey ground with a box of colour c at (x, y), a quarter of each side.
func vmcTestPicture(t *testing.T, p string, w, h int, c color.NRGBA, x, y int) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = 120, 124, 128, 255
	}
	for yy := y; yy < min(h, y+h/4); yy++ {
		for xx := x; xx < min(w, x+w/4); xx++ {
			img.SetNRGBA(xx, yy, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// vmcTestProject is a project folder with a picture in it, art/poster.png (1500 × 1000).
func vmcTestProject(t *testing.T) string {
	t.Helper()
	proj := t.TempDir()
	vmcTestPicture(t, filepath.Join(proj, "art", "poster.png"), 1500, 1000, vmcRed, 100, 100)
	return proj
}

// vmcRepaint changes the project's picture: its box another colour, somewhere else.
func vmcRepaint(t *testing.T, proj string, c color.NRGBA, x int) {
	t.Helper()
	vmcTestPicture(t, filepath.Join(proj, "art", "poster.png"), 1500, 1000, c, x, 500)
}

// runVMC runs chimera vmc in this process: its exit code, standard output and standard error.
func runVMC(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	return runVMCIn(t, "", args...)
}

func runVMCIn(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := runVMCCLIWith(args, strings.NewReader(stdin), &out, &errb)
	return code, out.String(), errb.String()
}

func vmcTestInit(t *testing.T, proj string) *VMCLedger {
	t.Helper()
	l, err := InitVMC(context.Background(), proj, "", VMCRig{Subject: "art/poster.png"})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// vmcJSONEqual compares two values by their JSON (times compare by what's written).
func vmcJSONEqual(t *testing.T, what string, got, want any) {
	t.Helper()
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if !bytes.Equal(g, w) {
		t.Errorf("%s read back differently:\n got %s\nwant %s", what, g, w)
	}
}

func vmcRoundFolders(t *testing.T, l *VMCLedger) []string {
	t.Helper()
	ents, err := os.ReadDir(filepath.Join(l.Dir, "rounds"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	return names
}

func vmcDecodeRound(t *testing.T, out string) VMCRound {
	t.Helper()
	var r VMCRound
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("the round printed isn't JSON (%v):\n%s", err, out)
	}
	return r
}

func TestAVMCLedgerReadsBackWhatItWrote(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	o, err := OpenVMC(proj, "")
	if err != nil {
		t.Fatal(err)
	}
	if o.Dir != l.Dir || o.Project != l.Project || o.Rig.Dir != o.Dir {
		t.Fatalf("opened %s (rig's %s) for project %s, init made %s for %s", o.Dir, o.Rig.Dir, o.Project, l.Dir, l.Project)
	}
	vmcJSONEqual(t, "the rig", o.Rig, l.Rig)
	want := VMCRig{Version: 1, Kind: "picture", Subject: "art/poster.png", Main: "picture", Passes: []string{"clay"}, Size: 1024,
		Views: []VMCView{{Name: "picture", Kind: "picture", Width: 1024, Height: 683}}}
	got := o.Rig
	if !got.loaded {
		t.Error("the rig read from vmc.json isn't marked as read from it (its Blender would be trusted)")
	}
	got.Made, got.Dir, got.loaded = time.Time{}, "", false
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the picture's rig is %+v, want %+v", got, want)
	}
	if o.Rig.Made.IsZero() {
		t.Error("the rig doesn't say when it was made")
	}
	if rs := o.Rounds(); !reflect.DeepEqual(rs, []int{0}) {
		t.Fatalf("rounds %v, want [0]", rs)
	}
	n, r0, err := o.Last()
	if err != nil || n != 0 || r0.N != 0 || r0.Base != -1 || r0.StateSum == "" {
		t.Fatalf("round 0 is %d %+v (%v)", n, r0, err)
	}
	if sum, _ := vmcStateSum(o.StateDir(0)); sum != r0.StateSum {
		t.Errorf("round 0's state sum %s isn't its state's, %s", r0.StateSum, sum)
	}

	// A round with every field set comes back as it went.
	full := VMCRound{N: 7, At: time.Date(2026, 12, 14, 23, 41, 7, 0, time.UTC), StateSum: "abc123",
		Asked:   VMCAsked{Words: "the boom is too long", Parts: []string{"Boom_Body"}, Markup: []string{"markup/three-quarter.png"}, By: "markup"},
		Changes: []VMCChange{{Part: "Boom_Body", Kind: "resized", Words: "length 2.90 to 2.60 m", Amount: -0.3, Asked: true, Followed: "Arm", Settled: 4}},
		Regions: map[string][]VMCRegion{"three-quarter": {{Box: [4]int{10, 20, 30, 40}, Parts: []string{"Boom_Body", "Arm"}, Pixels: 900}}},
		Note:    "shortened the boom", Claims: []VMCClaim{{Said: "shortened the boom", Part: "Boom_Body", Done: true}},
		Score: map[string]float64{"photo-014": 0.91}, Settled: []string{"Bucket"}, Unsettled: []string{"Cab"},
		Broken: []VMCBroken{{Part: "Bucket", Since: 6, Request: "the teeth face the wrong way", Change: "turned 180° about Z", Back: true}},
		Open:   []string{"the counterweight is too round"}, Rejected: true, Best: true, Notes: []string{"a note <with> & signs"}, Base: 5}
	if err := o.SaveRound(full); err != nil {
		t.Fatal(err)
	}
	back, err := o.Round(7)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, full) {
		t.Errorf("round 7 read back as\n%+v\nnot\n%+v", back, full)
	}
	if rs := o.Rounds(); !reflect.DeepEqual(rs, []int{0, 7}) {
		t.Errorf("rounds %v, want [0 7]", rs)
	}
	if b, _ := os.ReadFile(filepath.Join(o.RoundDir(7), "entry.json")); !bytes.Contains(b, []byte("<with> & signs")) {
		t.Errorf("entry.json escapes a note's words:\n%s", b)
	}

	facts := VMCFacts{Version: 1, Kind: "blend", Units: "m",
		Parts: []VMCPart{{Name: "Boom_Body", Type: "MESH", Parent: "Arm", Collection: "Machine", Loc: [3]float64{1, 2, 3}, Rot: [4]float64{1, 0, 0, 0},
			Scale: [3]float64{1, 1, 1}, Box: [2][3]float64{{0, 0, 0}, {2.6, 0.4, 0.5}}, Dims: [3]float64{2.6, 0.4, 0.5}, Verts: 8, Faces: 6, Geo: "g1",
			Mats: []string{"Orange"}, MatHash: "m1", ModHash: "d1", Render: true, Text: "Rent a digger", TextHash: "t1", Font: "16px Inter", Color: "#ffffff", Bg: "#101010"}},
		Views: map[string]VMCViewFacts{"three-quarter": {IDs: map[string]string{"Boom_Body": "#102030"}, Pixels: map[string]int{"Boom_Body": 1200}, Out: []string{"Antenna"}}},
		Notes: []string{"Workbench couldn't run here"}}
	if err := vmcWriteJSON(o.FactsPath(7), facts); err != nil {
		t.Fatal(err)
	}
	if fb, err := o.Facts(7); err != nil || !reflect.DeepEqual(fb, facts) {
		t.Errorf("facts read back as %+v (%v)", fb, err)
	}

	rejected := VMCPart{Name: "Boom_Body", Dims: [3]float64{2.9, 0.4, 0.5}}
	o.Settled = VMCSettledFile{Round: 7,
		Settled: []VMCSettled{{Part: "Boom_Body", Key: "dims.x", Want: 2.6, Tol: 0.02, Since: 4, Request: "the boom is too long",
			Settled: VMCPart{Name: "Boom_Body", Dims: [3]float64{2.6, 0.4, 0.5}}, Rejected: &rejected, By: "accepted", State: "broken", BrokenIn: 7}},
		Candidates: []VMCCandidate{{Part: "Cab", Round: 7, Request: "move the cab back", Before: VMCPart{Name: "Cab"}, After: VMCPart{Name: "Cab", Loc: [3]float64{0, -0.2, 0}}}}}
	if err := o.SaveSettled(); err != nil {
		t.Fatal(err)
	}
	again, err := OpenVMC(proj, "")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again.Settled, o.Settled) {
		t.Errorf("settled.json read back as %+v", again.Settled)
	}
	// An empty settled.json has lists, not nulls (the page reads it).
	o.Settled = VMCSettledFile{}
	if err := o.SaveSettled(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(o.Dir, "settled.json")); !bytes.Contains(b, []byte(`"settled": []`)) || !bytes.Contains(b, []byte(`"candidates": []`)) {
		t.Errorf("an empty settled.json is %s", b)
	}
}

func TestVMCFilesAreWrittenWhole(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "rounds", "0003")
	p := filepath.Join(sub, "entry.json")
	if err := vmcAtomicWrite(p, []byte("old and whole")); err != nil {
		t.Fatal(err) // its folders are made
	}

	// A write that fails halfway leaves the file as it was, and no temporary file.
	err := vmcAtomicWriteWith(p, func(w io.Writer) error {
		_, _ = w.Write(bytes.Repeat([]byte("x"), 1<<20))
		return errors.New("the disk is full")
	})
	if err == nil {
		t.Fatal("a write that failed said it was done")
	}
	if b, _ := os.ReadFile(p); string(b) != "old and whole" {
		t.Fatalf("a failed write left %d bytes: %.40q", len(b), b)
	}
	vmcOnlyFiles(t, sub, "entry.json")

	// Readers never see a file half written while a writer replaces it again and again.
	a, b := bytes.Repeat([]byte("a"), 2<<20), bytes.Repeat([]byte("b"), 3<<20)
	if err := vmcAtomicWrite(p, a); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		for i := 0; i < 24; i++ {
			data := a
			if i%2 == 0 {
				data = b
			}
			if err := vmcAtomicWrite(p, data); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	reads := 0
	for writing := true; writing; {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			writing = false
		default:
		}
		got, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, a) && !bytes.Equal(got, b) {
			t.Fatalf("a reader saw a file half written: %d bytes", len(got))
		}
		reads++
	}
	if reads < 2 {
		t.Errorf("only %d reads while it was written", reads)
	}
	vmcOnlyFiles(t, sub, "entry.json")

	// A PNG and JSON go the same way.
	img := image.NewNRGBA(image.Rect(0, 0, 4, 3))
	if err := vmcWritePNG(filepath.Join(sub, "views", "x.clay.png"), img); err != nil {
		t.Fatal(err)
	}
	if err := vmcWriteJSON(filepath.Join(sub, "facts.json"), VMCFacts{Version: 1}); err != nil {
		t.Fatal(err)
	}
	vmcOnlyFiles(t, sub, "entry.json", "facts.json", "views")
}

// vmcOnlyFiles fails unless dir holds exactly names.
func vmcOnlyFiles(t *testing.T, dir string, names ...string) {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range ents {
		got = append(got, e.Name())
	}
	want := append([]string(nil), names...)
	if fmt.Sprint(vmcSortedCopy(got)) != fmt.Sprint(vmcSortedCopy(want)) {
		t.Errorf("%s holds %v, want %v", dir, got, want)
	}
}

func vmcSortedCopy(s []string) []string {
	out := append([]string(nil), s...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func TestTwoVMCSnapsAtOnceTakeTurns(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	vmcRepaint(t, proj, vmcBlue, 300)

	type result struct {
		r   VMCRound
		err error
	}
	snapBoth := func(opts ...VMCSnapOpts) []result {
		unlock, err := vmcLock(context.Background(), l.Dir) // as if a third snap were running
		if err != nil {
			t.Fatal(err)
		}
		results := make(chan result, len(opts))
		for _, o := range opts {
			go func() {
				led, err := OpenVMC(proj, "")
				if err != nil {
					results <- result{err: err}
					return
				}
				r, err := led.Snap(context.Background(), o)
				results <- result{r, err}
			}()
		}
		select {
		case r := <-results:
			unlock()
			t.Fatalf("a snap went ahead while another held the lock: %+v", r)
		case <-time.After(400 * time.Millisecond):
		}
		unlock()
		var out []result
		for range opts {
			select {
			case r := <-results:
				if r.err != nil {
					t.Fatal(r.err)
				}
				out = append(out, r)
			case <-time.After(30 * time.Second):
				t.Fatal("a snap never finished")
			}
		}
		return out
	}

	// The same change seen by both: one makes round 1, the other finds nothing new and gives it back.
	got := snapBoth(VMCSnapOpts{}, VMCSnapOpts{})
	fresh := 0
	for _, r := range got {
		if r.r.N != 1 {
			t.Errorf("a snap gave round %d, want 1", r.r.N)
		}
		if r.r.Fresh {
			fresh++
		}
	}
	if fresh != 1 {
		t.Errorf("%d snaps made round 1, want 1", fresh)
	}
	if f := vmcRoundFolders(t, l); !reflect.DeepEqual(f, []string{"0000", "0001"}) {
		t.Errorf("the rounds' folders are %v", f)
	}

	// Two requests: each makes its own round, in turn.
	got = snapBoth(VMCSnapOpts{Asked: VMCAsked{Words: "make it bluer"}}, VMCSnapOpts{Asked: VMCAsked{Words: "make it redder"}})
	ns := map[int]string{}
	for _, r := range got {
		if !r.r.Fresh {
			t.Errorf("a snap with a new request made no round: %+v", r.r)
		}
		ns[r.r.N] = r.r.Asked.Words
	}
	if len(ns) != 2 || ns[2] == "" || ns[3] == "" {
		t.Errorf("the two requests made rounds %v, want 2 and 3", ns)
	}
	if f := vmcRoundFolders(t, l); !reflect.DeepEqual(f, []string{"0000", "0001", "0002", "0003"}) {
		t.Errorf("the rounds' folders are %v", f)
	}
}

// vmcBuildChimera builds the chimera program into a folder of the test's own.
func vmcBuildChimera(t *testing.T) string {
	t.Helper()
	goTool, err := exec.LookPath("go")
	if err != nil {
		goTool = filepath.Join(runtime.GOROOT(), "bin", "go")
		if _, err := os.Stat(goTool); err != nil {
			t.Skip("there's no go command here to build chimera with")
		}
	}
	out := filepath.Join(t.TempDir(), "chimera")
	if runtime.GOOS == "windows" {
		out += ".exe"
	}
	cmd := exec.Command(goTool, "build", "-o", out, ".")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("couldn't build chimera: %v\n%s", err, b)
	}
	return out
}

func TestTwoVMCSnapsInTwoProcessesTakeTurns(t *testing.T) {
	if testing.Short() {
		t.Skip("builds chimera")
	}
	bin := vmcBuildChimera(t)
	proj := vmcTestProject(t)
	if code, _, errOut := runVMC(t, "init", proj, "--subject", "art/poster.png"); code != 0 {
		t.Fatalf("init: %d %s", code, errOut)
	}
	vmcRepaint(t, proj, vmcBlue, 300)
	l, err := OpenVMC(proj, "")
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := vmcLock(context.Background(), l.Dir)
	if err != nil {
		t.Fatal(err)
	}
	type proc struct {
		cmd      *exec.Cmd
		out, err bytes.Buffer
		done     chan error
	}
	var procs []*proc
	for i := 0; i < 2; i++ {
		p := &proc{done: make(chan error, 1)}
		p.cmd = exec.Command(bin, "vmc", "snap", proj, "--json")
		p.cmd.Stdout, p.cmd.Stderr = &p.out, &p.err
		if err := p.cmd.Start(); err != nil {
			unlock()
			t.Fatal(err)
		}
		go func() { p.done <- p.cmd.Wait() }()
		procs = append(procs, p)
	}
	t.Cleanup(func() {
		for _, p := range procs {
			_ = p.cmd.Process.Kill()
		}
	})
	time.Sleep(1500 * time.Millisecond)
	for _, p := range procs {
		select {
		case err := <-p.done:
			unlock()
			t.Fatalf("a snap ended while another process held the lock (%v): %s %s", err, p.out.String(), p.err.String())
		default:
		}
	}
	if fileExists(filepath.Join(l.RoundDir(1), "entry.json")) {
		t.Fatal("round 1 was made while the lock was held")
	}
	unlock()
	for _, p := range procs {
		select {
		case err := <-p.done:
			if err != nil {
				t.Fatalf("a snap failed (%v): %s", err, p.err.String())
			}
		case <-time.After(60 * time.Second):
			t.Fatal("a snap never finished")
		}
		if r := vmcDecodeRound(t, p.out.String()); r.N != 1 {
			t.Errorf("a snap printed round %d, want 1", r.N)
		}
	}
	if f := vmcRoundFolders(t, l); !reflect.DeepEqual(f, []string{"0000", "0001"}) {
		t.Errorf("the rounds' folders are %v", f)
	}
}

// TestVMCSnapThatHangs is a snap that stops halfway (its round rendered, not written) and waits to be
// killed: TestAKilledVMCSnapDoesntLockTheLedger runs it in a process of its own.
func TestVMCSnapThatHangs(t *testing.T) {
	proj := os.Getenv("CHIMERA_VMC_HANG_PROJECT")
	if proj == "" {
		t.Skip("TestAKilledVMCSnapDoesntLockTheLedger runs it")
	}
	vmcSnapHook = func(stage string) {
		if stage == "rendered" {
			_ = os.WriteFile(os.Getenv("CHIMERA_VMC_HANG_READY"), []byte("ready"), 0o644)
			time.Sleep(time.Hour)
		}
	}
	l, err := OpenVMC(proj, "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = l.Snap(context.Background(), VMCSnapOpts{})
	t.Fatalf("the snap didn't stop halfway (%v)", err)
}

func TestAKilledVMCSnapDoesntLockTheLedger(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	vmcRepaint(t, proj, vmcBlue, 300)
	ready := filepath.Join(t.TempDir(), "ready")
	cmd := exec.Command(os.Args[0], "-test.run=^TestVMCSnapThatHangs$", "-test.timeout=10m")
	cmd.Env = append(os.Environ(), "CHIMERA_VMC_HANG_PROJECT="+proj, "CHIMERA_VMC_HANG_READY="+ready)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	killed := false
	t.Cleanup(func() {
		if !killed {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	for start := time.Now(); !fileExists(ready); time.Sleep(50 * time.Millisecond) {
		if time.Since(start) > time.Minute {
			t.Fatalf("the snap never got halfway:\n%s", out.String())
		}
	}

	// It holds the lock, halfway through round 1.
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	_, err := vmcLock(ctx, l.Dir)
	cancel()
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("process %d", cmd.Process.Pid)) {
		t.Fatalf("the lock wasn't held by the snap: %v", err)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	killed = true
	if !fileExists(l.ViewsDir(1)) || fileExists(filepath.Join(l.RoundDir(1), "entry.json")) {
		t.Fatal("the killed snap didn't leave a half-made round 1, so this tests nothing")
	}
	// What else a writer killed halfway can leave: a temporary file at the top, a round never finished.
	if err := os.WriteFile(filepath.Join(l.Dir, ".vmc-tmp-123456"), []byte("{\"half"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(l.ViewsDir(7), 0o755); err != nil {
		t.Fatal(err)
	}

	// The next snap goes ahead at once, the leftovers go, and the half-made round is made again, whole.
	old := vmcLockWait
	vmcLockWait = 10 * time.Second
	t.Cleanup(func() { vmcLockWait = old })
	start := time.Now()
	code, stdout, errOut := runVMC(t, "snap", proj, "--json")
	if code != 0 {
		t.Fatalf("the snap after it: %d %s", code, errOut)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("the snap after it waited %s for a lock nobody held", took)
	}
	r := vmcDecodeRound(t, stdout)
	if r.N != 1 || !fileExists(filepath.Join(l.RoundDir(1), "entry.json")) {
		t.Errorf("the snap after it made round %d", r.N)
	}
	if sum, _ := vmcStateSum(l.StateDir(1)); sum != r.StateSum {
		t.Errorf("round 1's state isn't the one its entry names")
	}
	if f := vmcRoundFolders(t, l); !reflect.DeepEqual(f, []string{"0000", "0001"}) {
		t.Errorf("the rounds' folders are %v", f)
	}
	if fileExists(filepath.Join(l.Dir, ".vmc-tmp-123456")) {
		t.Error("a temporary file a killed writer left is still there")
	}
}

func TestAVMCPictureGoesFromInitToRoundsThroughTheCommand(t *testing.T) {
	proj := vmcTestProject(t)
	subject := filepath.Join(proj, "art", "poster.png")
	code, out, errOut := runVMC(t, "init", proj, "--subject", "art/poster.png", "--json")
	if code != 0 {
		t.Fatalf("init: %d %s", code, errOut)
	}
	r0 := vmcDecodeRound(t, out)
	if r0.N != 0 || r0.Base != -1 || r0.StateSum == "" {
		t.Fatalf("init printed %+v", r0)
	}
	l, err := OpenVMC(proj, "")
	if err != nil {
		t.Fatal(err)
	}
	if l.Dir != filepath.Join(l.Project, ".vmc") {
		t.Errorf("the ledger is in %s, not the project's .vmc", l.Dir)
	}
	for _, p := range []string{"vmc.json", "settled.json", "brief.md", "ledger.md", "lock",
		"rounds/0000/state/art/poster.png", "rounds/0000/views/picture.clay.png", "rounds/0000/facts.json",
		"rounds/0000/entry.json", "rounds/0000/settled.json"} {
		if !fileExists(filepath.Join(l.Dir, filepath.FromSlash(p))) {
			t.Errorf("init didn't write %s", p)
		}
	}
	if !vmcSameBytes(subject, filepath.Join(l.StateDir(0), "art", "poster.png")) {
		t.Error("round 0's state isn't the subject as it was")
	}
	clay := l.ViewPath(0, "picture", "clay")
	img, err := vmcReadPNG(clay)
	if err != nil {
		t.Fatal(err)
	}
	if img.Rect.Dx() != 1024 || img.Rect.Dy() != 683 {
		t.Errorf("the picture's view is %v, want 1024 × 683", img.Rect)
	}
	if c := img.NRGBAAt(100, 100); c.R < 150 || c.B > 80 || c.A != 255 {
		t.Errorf("the view's box is %v, not the picture's red", c)
	}
	if b, _ := os.ReadFile(clay); len(b) < 26 || b[25] != 6 {
		t.Error("the clay view isn't an RGBA PNG")
	}
	facts, err := l.Facts(0)
	if err != nil {
		t.Fatal(err)
	}
	if facts.Kind != "picture" || facts.Units != "px" || facts.Parts == nil || len(facts.Parts) != 0 || len(facts.Views) != 1 {
		t.Errorf("the picture's facts are %+v", facts)
	}
	if _, ok := facts.Views["picture"]; !ok {
		t.Errorf("the facts have no view picture: %+v", facts.Views)
	}

	// Unchanged: no round, as JSON and in words.
	code, out, _ = runVMC(t, "snap", proj, "--json")
	if r := vmcDecodeRound(t, out); code != 0 || r.N != 0 {
		t.Errorf("an unchanged picture gave round %d (%d)", r.N, code)
	}
	code, out, _ = runVMC(t, "snap", proj)
	if code != 0 || !strings.Contains(out, "Nothing changed since round 0") {
		t.Errorf("an unchanged snap said %q (%d)", out, code)
	}
	if fileExists(l.RoundDir(1)) {
		t.Error("an unchanged snap left a round folder")
	}

	// --force makes one anyway.
	code, out, _ = runVMC(t, "snap", proj, "--force", "--json")
	if r := vmcDecodeRound(t, out); code != 0 || r.N != 1 || r.StateSum != r0.StateSum || r.Base != 0 {
		t.Errorf("--force gave %+v (%d)", r, code)
	}

	// A changed picture makes the next round.
	vmcRepaint(t, proj, vmcBlue, 300)
	code, out, errOut = runVMC(t, "snap", proj, "--json")
	r2 := vmcDecodeRound(t, out)
	if code != 0 || r2.N != 2 || r2.StateSum == r0.StateSum || r2.Base != 1 {
		t.Fatalf("a changed picture gave %+v (%d %s)", r2, code, errOut)
	}
	if after, err := vmcReadPNG(l.ViewPath(2, "picture", "clay")); err != nil || bytes.Equal(after.Pix, img.Pix) {
		t.Errorf("round 2's view is round 0's (%v)", err)
	}
	code, out, _ = runVMC(t, "snap", proj)
	if code != 0 || !strings.Contains(out, "Nothing changed since round 2") {
		t.Errorf("a second snap of it said %q", out)
	}

	// Something new asked makes a round too; the same request again doesn't.
	code, out, _ = runVMC(t, "snap", proj, "--asked", "  make the sky bluer ", "--json")
	if r := vmcDecodeRound(t, out); code != 0 || r.N != 3 || r.Asked.Words != "make the sky bluer" {
		t.Errorf("a new request gave %+v (%d)", r, code)
	}
	code, out, _ = runVMC(t, "snap", proj, "--asked", "make the sky bluer", "--json")
	if r := vmcDecodeRound(t, out); code != 0 || r.N != 3 {
		t.Errorf("the same request again gave round %d", r.N)
	}
	code, out, _ = runVMC(t, "snap", proj, "--asked-parts", "Sky, Sun", "--json")
	if r := vmcDecodeRound(t, out); code != 0 || r.N != 4 || !reflect.DeepEqual(r.Asked.Parts, []string{"Sky", "Sun"}) || r.Asked.By != "hand" {
		t.Errorf("parts asked gave %+v", r)
	}

	// The model's note, from standard input.
	code, out, _ = runVMCIn(t, "Moved the box down.\n", "snap", proj, "--note", "-", "--force", "--json")
	if r := vmcDecodeRound(t, out); code != 0 || r.Note != "Moved the box down." {
		t.Errorf("the note read %q (%d)", r.Note, code)
	}

	// The brief, as JSON.
	code, out, _ = runVMC(t, "brief", proj, "--json")
	var brief VMCBriefOut
	if err := json.Unmarshal([]byte(out), &brief); code != 0 || err != nil || brief.Text == "" {
		t.Errorf("brief --json printed %q (%d, %v)", out, code, err)
	}
	code, out, _ = runVMC(t, "brief", proj, "--formula", "claude", "--tokens", "4000")
	if code != 0 || out == "" {
		t.Errorf("brief printed %q (%d)", out, code)
	}
	if o, _ := OpenVMC(proj, ""); o.Budget() != (VMCBudget{Sees: true, Formula: "claude", MaxTokens: 4000}) {
		t.Errorf("the brief's budget is %+v", o.Budget())
	}

	// init again is refused; --again starts again, the old one kept aside.
	code, _, errOut = runVMC(t, "init", proj, "--subject", "art/poster.png")
	if code != 1 || !strings.Contains(errOut, "already") {
		t.Errorf("a second init said %q (%d)", errOut, code)
	}
	code, out, errOut = runVMC(t, "init", proj, "--subject", "art/poster.png", "--again", "--json")
	if r := vmcDecodeRound(t, out); code != 0 || r.N != 0 {
		t.Fatalf("init --again: %d %s", code, errOut)
	}
	if o, _ := OpenVMC(proj, ""); !reflect.DeepEqual(o.Rounds(), []int{0}) {
		t.Errorf("started again, the rounds are %v", o.Rounds())
	}
	aside, _ := filepath.Glob(filepath.Join(l.Project, ".vmc-before-*"))
	if len(aside) != 1 || !fileExists(filepath.Join(aside[0], "rounds", "0005", "entry.json")) {
		t.Errorf("the old visual memory wasn't kept aside: %v", aside)
	}
}

func TestAVMCSnapThatFailsLeavesNoRound(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	subject := filepath.Join(proj, "art", "poster.png")
	if err := os.WriteFile(subject, []byte("not a picture any more"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := runVMC(t, "snap", proj)
	if code != 1 || !strings.Contains(errOut, "couldn't render") {
		t.Fatalf("a picture that can't be read said %q (%d)", errOut, code)
	}
	if fileExists(l.RoundDir(1)) {
		t.Error("a snap that failed left its round's folder")
	}
	vmcRepaint(t, proj, vmcBlue, 300)
	if code, _, errOut := runVMC(t, "snap", proj); code != 0 {
		t.Fatalf("the snap after it: %d %s", code, errOut)
	}
	if !reflect.DeepEqual(l.Rounds(), []int{0, 1}) {
		t.Errorf("rounds %v", l.Rounds())
	}
	if code, _, _ := runVMC(t, "snap", filepath.Join(proj, "missing")); code != 1 {
		t.Error("a snap of a folder that isn't there didn't fail")
	}
	if code, _, errOut := runVMC(t, "snap", t.TempDir()); code != 1 || !strings.Contains(errOut, "no visual memory") {
		t.Errorf("a snap of a folder with no visual memory said %q", errOut)
	}
	// A subject that's gone says so.
	if err := os.Remove(subject); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runVMC(t, "snap", proj); code != 1 || !strings.Contains(errOut, "there's no art/poster.png") {
		t.Errorf("a subject that's gone said %q (%d)", errOut, code)
	}
}

func TestAVMCPictureOfAnotherShapeSaysSo(t *testing.T) {
	proj := vmcTestProject(t) // 1500 × 1000: its view is 1024 × 683
	l := vmcTestInit(t, proj)
	vmcTestPicture(t, filepath.Join(proj, "art", "poster.png"), 1000, 1500, vmcBlue, 0, 0)
	r, err := l.Snap(context.Background(), VMCSnapOpts{})
	if err != nil {
		t.Fatal(err)
	}
	facts, _ := l.Facts(r.N)
	img, err := vmcReadPNG(l.ViewPath(r.N, "picture", "clay"))
	if err != nil || img.Rect.Dx() != 683 || img.Rect.Dy() != 1024 {
		t.Fatalf("the upright picture's view is %v (%v)", img.Bounds(), err)
	}
	if len(facts.Notes) != 1 || !strings.Contains(facts.Notes[0], "683 × 1024 pixels now, not 1024 × 683") {
		t.Errorf("the facts' notes are %q", facts.Notes)
	}
	if f0, _ := l.Facts(0); len(f0.Notes) != 0 {
		t.Errorf("round 0's facts have notes: %q", f0.Notes)
	}
}

func TestAVMCSubjectOutsideTheProjectIsRefused(t *testing.T) {
	root := t.TempDir()
	proj := filepath.Join(root, "project")
	outside := filepath.Join(root, "outside.png")
	vmcTestPicture(t, outside, 64, 64, vmcRed, 0, 0)
	vmcTestPicture(t, filepath.Join(proj, "poster.png"), 64, 64, vmcRed, 0, 0)
	vmcTestPicture(t, filepath.Join(proj, ".hidden", "poster.png"), 64, 64, vmcRed, 0, 0)
	links := map[string]string{"link-out.png": outside, "link-in.png": filepath.Join(proj, "poster.png"),
		"up": root, "link-hidden.png": filepath.Join(proj, ".hidden", "poster.png")}
	for name, to := range links {
		if err := os.Symlink(to, filepath.Join(proj, name)); err != nil {
			t.Skip("links can't be made here:", err)
		}
	}
	for _, c := range []struct {
		rel  string
		says string // what the refusal says ("" when it's taken)
	}{
		{"poster.png", ""}, {"./poster.png", ""}, {"link-in.png", ""},
		{"../outside.png", "leaves the project"}, {outside, "relative to the project"}, {"/poster.png", "relative to the project"},
		{"link-out.png", "leads out of the project"}, {"up/outside.png", "leads out of the project"},
		{".hidden/poster.png", "is hidden"}, {"link-hidden.png", "leads to something hidden"},
		{"missing.png", "there's no missing.png"}, {"", "no path"},
	} {
		_, err := vmcSafeRel(proj, c.rel)
		switch {
		case c.says == "" && err != nil:
			t.Errorf("vmcSafeRel(%q) refused it: %v", c.rel, err)
		case c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says)):
			t.Errorf("vmcSafeRel(%q) said %v, want it to say %q", c.rel, err, c.says)
		}
	}

	// Through the command, nothing is made for them.
	for _, s := range []string{"../outside.png", outside, "link-out.png", "up/outside.png", ".hidden/poster.png", "link-hidden.png"} {
		code, _, errOut := runVMC(t, "init", proj, "--subject", s)
		if code != 1 || errOut == "" {
			t.Errorf("--subject %s gave %d %q", s, code, errOut)
		}
		if fileExists(filepath.Join(proj, ".vmc")) {
			t.Fatalf("--subject %s left a visual memory", s)
		}
	}
	if _, err := InitVMC(context.Background(), proj, "", VMCRig{Subject: "../outside.png"}); err == nil {
		t.Error("InitVMC took a subject outside the project")
	}
	// The subject given as a full path inside the project is fine.
	if code, _, errOut := runVMC(t, "init", proj, "--subject", filepath.Join(proj, "poster.png")); code != 0 {
		t.Errorf("a full path inside the project: %d %s", code, errOut)
	}
}

func TestAVMCFolderIsItsOwn(t *testing.T) {
	proj := vmcTestProject(t)
	if code, _, _ := runVMC(t, "init", proj, "--subject", "art/poster.png", "--dir", "."); code != 1 {
		t.Error("the project's own folder was taken for the visual memory")
	}
	if err := os.MkdirAll(filepath.Join(proj, "renders"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "renders", "photo-vs-model.png"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := runVMC(t, "init", proj, "--subject", "art/poster.png", "--dir", "renders")
	if code != 1 || !strings.Contains(errOut, "other files") {
		t.Errorf("a folder with other files in it said %q (%d)", errOut, code)
	}
	vmcOnlyFiles(t, filepath.Join(proj, "renders"), "photo-vs-model.png") // no lock file left in it either
	// A subject inside the visual memory's own folder is refused.
	vmcTestPicture(t, filepath.Join(proj, "memory", "poster.png"), 64, 64, vmcRed, 0, 0)
	if code, _, _ := runVMC(t, "init", proj, "--subject", "memory/poster.png", "--dir", "memory"); code != 1 {
		t.Error("a subject inside the visual memory's folder was taken")
	}

	// What an init that stopped halfway left (no vmc.json; its marker, its lock and a pinned target) is moved
	// aside, not deleted, and the init goes ahead, in --dir.
	half := filepath.Join(proj, "renders", "vmc")
	if err := os.MkdirAll(filepath.Join(half, "rounds", "0000", "views"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(half, "lock"), []byte("123 2026-12-14T23:41:07Z\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(half, vmcInitMarker), []byte(vmcInitMarkerWords+" (process 123, 2026-12-14T23:41:07Z)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	vmcTestPicture(t, filepath.Join(half, "targets", "old-pin.png"), 64, 64, vmcBlue, 0, 0)
	code, out, errOut := runVMC(t, "init", proj, "--subject", "art/poster.png", "--dir", "renders/vmc", "--json")
	if code != 0 || vmcDecodeRound(t, out).N != 0 {
		t.Fatalf("init in a half-made folder: %d %s", code, errOut)
	}
	if fileExists(filepath.Join(half, "targets", "old-pin.png")) {
		t.Error("the unfinished init's pinned target is still where it was")
	}
	if moved, _ := filepath.Glob(filepath.Join(half, vmcUnfinishedPrefix+"*", "targets", "old-pin.png")); len(moved) != 1 {
		t.Error("the unfinished init's pinned target wasn't moved aside")
	}
	if fileExists(filepath.Join(half, vmcInitMarker)) {
		t.Error("a whole visual memory still has an init's marker")
	}
	if !vmcHasLedger(proj, "renders/vmc") || vmcHasLedger(proj, "") {
		t.Error("the visual memory isn't where --dir said")
	}
	if code, _, errOut := runVMC(t, "snap", proj, "--dir", "renders/vmc", "--force"); code != 0 {
		t.Errorf("a snap in --dir: %d %s", code, errOut)
	}
	// A failed init in a folder it made leaves no folder.
	if code, _, _ := runVMC(t, "init", proj, "--subject", "art/poster.png", "--dir", "fresh", "--size", "5"); code != 1 {
		t.Error("a size of 5 pixels was taken")
	}
	if fileExists(filepath.Join(proj, "fresh")) {
		t.Error("a failed init left the folder it made")
	}
	// Nor the folders it made on the way to it, while a folder that was there stays.
	if code, _, _ := runVMC(t, "init", proj, "--subject", "art/poster.png", "--dir", "renders/made/on-the-way", "--size", "5"); code != 1 {
		t.Error("a size of 5 pixels was taken")
	}
	if fileExists(filepath.Join(proj, "renders", "made")) || !fileExists(filepath.Join(proj, "renders", "photo-vs-model.png")) {
		t.Error("a failed init left the folders it made on the way, or took one that was there")
	}
}

func TestVMCKindIsToldByTheSubject(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"machine.blend": "BLENDER-v502", "build.py": "import bpy\n", "build2.py": "import os, bpy\nprint(1)\n",
		"build3.py": "# a scene\nfrom bpy.types import Operator\n", "build4.py": "def f():\n    import bpy as b\n",
		"helper.py": "import bpy_extras\nimport os\n", "plain.py": "print('hi')\n",
		"index.html": "<html></html>", "Page.HTM": "<p>", "notes.txt": "words",
	}
	for _, ext := range []string{".glb", ".gltf", ".obj", ".fbx", ".stl", ".ply", ".PNG", ".jpg", ".jpeg", ".webp", ".heic", ".tif", ".tiff"} {
		files["thing"+ext] = "x"
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]string{
		"machine.blend": "blend", "build.py": "script", "build2.py": "script", "build3.py": "script", "build4.py": "script",
		"helper.py": "", "plain.py": "", "index.html": "page", "Page.HTM": "page", "notes.txt": "",
		"thing.glb": "glb", "thing.gltf": "glb", "thing.obj": "glb", "thing.fbx": "glb", "thing.stl": "glb", "thing.ply": "glb",
		"thing.PNG": "picture", "thing.jpg": "picture", "thing.jpeg": "picture", "thing.webp": "picture", "thing.heic": "picture",
		"thing.tif": "picture", "thing.tiff": "picture",
	}
	for name, kind := range want {
		got, err := vmcDetectKind(filepath.Join(dir, name))
		if got != kind || (kind == "") != (err != nil) {
			t.Errorf("%s is %q (%v), want %q", name, got, err, kind)
		}
	}
}

func TestAVMCSnapWithABrokenSettlementExitsWith3(t *testing.T) {
	proj := vmcTestProject(t)
	if code, _, errOut := runVMC(t, "init", proj, "--subject", "art/poster.png"); code != 0 {
		t.Fatalf("init: %s", errOut)
	}
	old := vmcSettleFor
	t.Cleanup(func() { vmcSettleFor = old })
	vmcSettleFor = func(s *VMCSettledFile, r *VMCRound, cur VMCFacts) {
		s.Settled = []VMCSettled{{Part: "Sky", Since: 2, Request: "the sky is too dark", By: "accepted", State: "broken", BrokenIn: r.N}}
		r.Broken = append(r.Broken, VMCBroken{Part: "Sky", Since: 2, Request: "the sky is too dark", Change: "is darker by 40 levels", Back: true})
	}
	vmcRepaint(t, proj, vmcBlue, 300)
	code, out, errOut := runVMC(t, "snap", proj, "--json")
	if code != 3 || !strings.Contains(errOut, "BROKEN: Sky") {
		t.Fatalf("a broken settlement exited %d, said %q", code, errOut)
	}
	if r := vmcDecodeRound(t, out); len(r.Broken) != 1 || r.Broken[0].Part != "Sky" || !r.Broken[0].Back {
		t.Errorf("the round printed has %+v", r.Broken)
	}
	code, out, _ = runVMC(t, "snap", proj, "--force")
	if code != 3 || !strings.Contains(out, "BROKEN: Sky is darker by 40 levels, unasked. It was settled in round 2") {
		t.Errorf("in words it exited %d and said %q", code, out)
	}
	// Given back unchanged, the round is still broken.
	if code, _, _ := runVMC(t, "snap", proj); code != 3 {
		t.Errorf("the broken round given back exited %d", code)
	}
	vmcSettleFor = old
	runVMC(t, "unsettle", proj, "Sky")
	if code, _, errOut := runVMC(t, "snap", proj, "--force"); code != 0 {
		t.Errorf("a round with nothing broken exited %d: %s", code, errOut)
	}
}

func TestAVMCRoundTheRatchetRejectsSettlesNothing(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	oldSettle, oldRatchet := vmcSettleFor, vmcRatchetFor
	t.Cleanup(func() { vmcSettleFor, vmcRatchetFor = oldSettle, oldRatchet })
	var prevs []*VMCFacts
	vmcSettleFor = func(s *VMCSettledFile, r *VMCRound, cur VMCFacts) {
		prevs = append(prevs, s.Prev)
		s.Settled = append(s.Settled, VMCSettled{Part: fmt.Sprintf("Part%d", r.N), Since: r.N, By: "accepted", State: "holds"})
	}
	vmcRatchetFor = func(rounds []VMCRound, cur *VMCRound) {
		if len(rounds) == 0 || rounds[len(rounds)-1].N != cur.N-1 {
			t.Errorf("the ratchet was given %d rounds for round %d", len(rounds), cur.N)
		}
		cur.Rejected = cur.Asked.Words == "worse"
	}
	ctx := context.Background()
	vmcRepaint(t, proj, vmcBlue, 300)
	r1, err := l.Snap(ctx, VMCSnapOpts{Asked: VMCAsked{Words: "worse"}, Ratchet: true})
	if err != nil {
		t.Fatal(err)
	}
	if !r1.Rejected || len(l.Settled.Settled) != 0 || l.Settled.Round != 1 {
		t.Fatalf("a rejected round settled %+v", l.Settled)
	}
	o, _ := OpenVMC(proj, "")
	if len(o.Settled.Settled) != 0 {
		t.Errorf("settled.json kept a rejected round's settling: %+v", o.Settled)
	}
	if len(prevs) != 1 || prevs[0] == nil || prevs[0].Kind != "picture" {
		t.Errorf("the settle step wasn't given round 0's facts: %v", prevs)
	}
	vmcRepaint(t, proj, vmcRed, 900)
	r2, err := l.Snap(ctx, VMCSnapOpts{Ratchet: true})
	if err != nil {
		t.Fatal(err)
	}
	if r2.Base != 0 || r2.Rejected {
		t.Errorf("round 2 was compared with round %d, not the last round kept (0)", r2.Base)
	}
	if len(l.Settled.Settled) != 1 || l.Settled.Settled[0].Part != "Part2" {
		t.Errorf("round 2 settled %+v", l.Settled.Settled)
	}
	if l.Settled.Prev != nil {
		t.Error("the facts of the round before were left on the settled file")
	}

	// A settled.json behind its rounds (a snap stopped before writing it) is put back from the last round's
	// own copy before the next round is settled.
	behind := VMCSettledFile{Round: 1}
	l.Settled = behind
	if err := l.SaveSettled(); err != nil {
		t.Fatal(err)
	}
	if o, _ := OpenVMC(proj, ""); len(o.Settled.Settled) != 1 || o.Settled.Round != 2 {
		t.Errorf("opened, a settled.json behind its rounds reads %+v", o.Settled)
	}
	if _, err := l.Snap(ctx, VMCSnapOpts{Force: true}); err != nil {
		t.Fatal(err)
	}
	o, _ = OpenVMC(proj, "")
	var parts []string
	for _, s := range o.Settled.Settled {
		parts = append(parts, s.Part)
	}
	if !reflect.DeepEqual(parts, []string{"Part2", "Part3"}) || o.Settled.Round != 3 {
		t.Errorf("after the next snap settled.json has %v at round %d", parts, o.Settled.Round)
	}
}

func TestAVMCSnapKeepsThePersonsMarkup(t *testing.T) {
	proj := vmcTestProject(t)
	vmcTestInit(t, proj)
	marks := t.TempDir()
	m1, m2 := filepath.Join(marks, "corner.png"), filepath.Join(marks, "corner2.png")
	vmcTestPicture(t, m1, 1024, 683, vmcRed, 0, 0)
	vmcTestPicture(t, m2, 1024, 683, vmcBlue, 500, 0)
	code, out, errOut := runVMC(t, "snap", proj, "--markup", m1, "--markup-view", "picture", "--asked", "the corner is wrong", "--json")
	if code != 0 {
		t.Fatalf("snap with a markup: %d %s", code, errOut)
	}
	r := vmcDecodeRound(t, out)
	if r.N != 1 || !reflect.DeepEqual(r.Asked.Markup, []string{"markup/picture.png"}) || r.Asked.Words != "the corner is wrong" {
		t.Fatalf("the round asked %+v", r.Asked)
	}
	l, _ := OpenVMC(proj, "")
	if img, err := vmcReadPNG(filepath.Join(l.RoundDir(1), "markup", "picture.png")); err != nil || img.Rect.Dx() != 1024 {
		t.Errorf("the markup wasn't kept with the round (%v)", err)
	}
	// The same markup and words again: nothing new. Another markup (the main view by default): a round.
	code, out, _ = runVMC(t, "snap", proj, "--markup", m1, "--asked", "the corner is wrong", "--json")
	if r := vmcDecodeRound(t, out); code != 0 || r.N != 1 {
		t.Errorf("the same markup again made round %d", r.N)
	}
	code, out, _ = runVMC(t, "snap", proj, "--markup", m2, "--asked", "the corner is wrong", "--json")
	if r := vmcDecodeRound(t, out); code != 0 || r.N != 2 {
		t.Errorf("another markup made round %d", r.N)
	}
	if code, _, errOut := runVMC(t, "snap", proj, "--markup", m1, "--markup-view", "side"); code != 1 || !strings.Contains(errOut, "no view called") {
		t.Errorf("a markup over a view that isn't there said %q", errOut)
	}
	if code, _, _ := runVMC(t, "snap", proj, "--markup-view", "picture"); code != 1 {
		t.Error("--markup-view without --markup was taken")
	}
}

func TestVMCTargetsArePinnedUnderPlainNames(t *testing.T) {
	proj := vmcTestProject(t)
	elsewhere := t.TempDir()
	photo := filepath.Join(elsewhere, "Photo 014 (front).png")
	mask := filepath.Join(elsewhere, "mask.png")
	vmcTestPicture(t, photo, 300, 200, vmcBlue, 10, 10)
	vmcTestPicture(t, mask, 300, 200, color.NRGBA{255, 255, 255, 255}, 10, 10)
	code, _, errOut := runVMC(t, "init", proj, "--subject", "art/poster.png", "--target", "picture="+photo+",outline="+mask)
	if code != 0 {
		t.Fatalf("init with a target: %d %s", code, errOut)
	}
	l, _ := OpenVMC(proj, "")
	want := []VMCTarget{{View: "picture", Image: "targets/Photo-014-front.png", Outline: "targets/mask.png"}}
	if !reflect.DeepEqual(l.Rig.Targets, want) {
		t.Fatalf("targets %+v, want %+v", l.Rig.Targets, want)
	}
	if !vmcSameBytes(l.TargetPath(l.Rig.Targets[0]), photo) || !vmcSameBytes(l.OutlinePath(l.Rig.Targets[0]), mask) {
		t.Error("the targets' copies aren't the pictures")
	}

	// target replaces the view's target; another file of the same name gets a name of its own.
	other := filepath.Join(t.TempDir(), "mask.png")
	vmcTestPicture(t, other, 300, 200, vmcRed, 50, 50)
	if code, _, errOut := runVMC(t, "target", proj, "--view", "picture", "--image", other, "--note", "from the side"); code != 0 {
		t.Fatalf("target: %d %s", code, errOut)
	}
	l, _ = OpenVMC(proj, "")
	if !reflect.DeepEqual(l.Rig.Targets, []VMCTarget{{View: "picture", Image: "targets/mask-2.png", Note: "from the side"}}) {
		t.Errorf("after target: %+v", l.Rig.Targets)
	}
	if code, _, _ := runVMC(t, "target", proj, "--view", "side", "--image", other); code != 1 {
		t.Error("a target for a view that isn't there was taken")
	}
	notPicture := filepath.Join(elsewhere, "notes.txt")
	_ = os.WriteFile(notPicture, []byte("words"), 0o644)
	if code, _, _ := runVMC(t, "target", proj, "--view", "picture", "--image", notPicture); code != 1 {
		t.Error("a target that isn't a picture was taken")
	}
}

func TestVMCViewsAndCommandLinesAreRead(t *testing.T) {
	sections := 0
	for _, c := range []struct {
		spec string
		want VMCView
	}{
		{"three-quarter", VMCView{Name: "three-quarter", Kind: "persp"}},
		{"blender-top@800x800", VMCView{Name: "blender-top", Kind: "ortho", Width: 800, Height: 800}},
		{"camera=CAM 014", VMCView{Name: "CAM-014", Kind: "camera", From: "CAM 014"}},
		{"CAM_014@1600x1067", VMCView{Name: "CAM_014", Kind: "camera", From: "CAM_014", Width: 1600, Height: 1067}},
		{"camera:CAM_014@1600x1067", VMCView{Name: "CAM_014", Kind: "camera", From: "CAM_014", Width: 1600, Height: 1067}},
		{"desktop", VMCView{Name: "desktop", Kind: "viewport", Width: 1440, Height: 900}},
		{"phone", VMCView{Name: "phone", Kind: "viewport", Width: 390, Height: 844}},
		{"tablet=820x1180", VMCView{Name: "tablet", Kind: "viewport", Width: 820, Height: 1180}},
		{"section=#pricing .card", VMCView{Name: "section-1", Kind: "section", From: "#pricing .card"}},
		{"section=footer", VMCView{Name: "section-2", Kind: "section", From: "footer"}},
		{"full", VMCView{Name: "full", Kind: "full"}},
		{"picture", VMCView{Name: "picture", Kind: "picture"}},
	} {
		got, err := vmcParseView(c.spec, &sections)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("--view %s is %+v (%v), want %+v", c.spec, got, err, c.want)
		}
	}
	for _, bad := range []string{"", "nonsense=abc", "camera=", "camera:"} {
		if _, err := vmcParseView(bad, &sections); err == nil {
			t.Errorf("--view %q was taken", bad)
		}
	}
	if got := vmcJoinCompare([]string{"proj", "--compare", "2", "5", "--out", "x.png"}); !reflect.DeepEqual(got, []string{"proj", "--compare=2,5", "--out", "x.png"}) {
		t.Errorf("--compare A B reads as %v", got)
	}
	if got := vmcPlainName("Photo 014 (front).JPG"); got != "Photo-014-front.JPG" {
		t.Errorf("a plain name is %q", got)
	}
	for in, want := range map[string]string{".hidden": "hidden", "": "file", "(1).png": "1.png", "über.png": "ber.png"} {
		if got := vmcPlainName(in); got != want {
			t.Errorf("vmcPlainName(%q) = %q, want %q", in, got, want)
		}
	}
	// Flags and words in any order.
	proj := vmcTestProject(t)
	if code, _, errOut := runVMC(t, "init", "--subject", "art/poster.png", proj, "--size", "512"); code != 0 {
		t.Fatalf("flags before the project: %d %s", code, errOut)
	}
	if l, _ := OpenVMC(proj, ""); l.Rig.Views[0].Width != 512 {
		t.Errorf("--size 512 gave %+v", l.Rig.Views)
	}
	if code, _, errOut := runVMC(t, "snap", proj, "--no-such-flag"); code != 1 || !strings.Contains(errOut, "no-such-flag") {
		t.Errorf("an unknown flag said %q (%d)", errOut, code)
	}
	if code, _, _ := runVMC(t, "frobnicate"); code != 1 {
		t.Error("an unknown command didn't fail")
	}
	if code, out, _ := runVMC(t, "help"); code != 0 || !strings.Contains(out, "chimera vmc snap") {
		t.Error("help didn't print the commands")
	}
}

func TestVMCStateSumsNameEachFile(t *testing.T) {
	sum := func(files map[string]string) string {
		dir := t.TempDir()
		var rels []string
		for rel, body := range files {
			p := filepath.Join(dir, filepath.FromSlash(rel))
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			_ = os.WriteFile(p, []byte(body), 0o644)
			rels = append(rels, rel)
		}
		s, err := vmcStateSum(dir)
		if err != nil {
			t.Fatal(err)
		}
		if picked, _ := vmcSumFiles(dir, rels); picked != s {
			t.Errorf("vmcSumFiles over every file isn't vmcStateSum")
		}
		return s
	}
	base := sum(map[string]string{"a.py": "x", "lib/b.py": "y"})
	if base != sum(map[string]string{"lib/b.py": "y", "a.py": "x"}) {
		t.Error("the same files give another sum")
	}
	for _, other := range []map[string]string{
		{"a.py": "xy", "lib/b.py": ""}, {"a.py": "y", "lib/b.py": "x"}, {"a.py": "x", "lib/c.py": "y"},
		{"a.py": "x"}, {"a.py": "x", "lib/b.py": "y", "c.py": ""},
	} {
		if sum(other) == base {
			t.Errorf("%v sums as the first files", other)
		}
	}
}

// vmcExifTurn is a JPEG's EXIF segment saying how its camera turned it (orientation 1 to 8).
func vmcExifTurn(o int) []byte {
	tiff := []byte{'I', 'I', 0x2A, 0, 8, 0, 0, 0, 1, 0, 0x12, 0x01, 3, 0, 1, 0, 0, 0, byte(o), 0, 0, 0, 0, 0, 0, 0}
	payload := append([]byte("Exif\x00\x00"), tiff...)
	return append([]byte{0xFF, 0xE1, byte((len(payload) + 2) >> 8), byte(len(payload) + 2)}, payload...)
}

func TestAVMCPictureCanBeAnyKindOfPicture(t *testing.T) {
	dir := t.TempDir()
	src := image.NewNRGBA(image.Rect(0, 0, 30, 10))
	for i := 0; i < len(src.Pix); i += 4 {
		src.Pix[i], src.Pix[i+1], src.Pix[i+2], src.Pix[i+3] = 200, 30, 20, 255
	}
	var g, j bytes.Buffer
	if err := gif.Encode(&g, src, nil); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&j, src, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	turned := append(append(append([]byte(nil), j.Bytes()[:2]...), vmcExifTurn(6)...), j.Bytes()[2:]...)
	files := map[string][]byte{"flat.gif": g.Bytes(), "flat.jpg": j.Bytes(), "turned.jpg": turned, "words.png": []byte("not a picture")}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// A GIF and a JPEG are read here, a JPEG its camera turned as a browser shows it.
	for name, size := range map[string][2]int{"flat.gif": {30, 10}, "flat.jpg": {30, 10}, "turned.jpg": {10, 30}} {
		img, err := vmcDecodeAny(filepath.Join(dir, name))
		if err != nil || img.Rect.Dx() != size[0] || img.Rect.Dy() != size[1] {
			t.Errorf("%s reads as %v (%v), want %v", name, img.Bounds(), err, size)
			continue
		}
		if c := img.NRGBAAt(2, 2); c.R < 150 || c.G > 90 {
			t.Errorf("%s reads %v", name, c)
		}
	}
	if _, err := vmcDecodeAny(filepath.Join(dir, "words.png")); err == nil {
		t.Error("words read as a picture")
	}
	// The picture subject's view of the turned JPEG stands as it's shown.
	code, _, errOut := runVMC(t, "init", dir, "--subject", "turned.jpg")
	if code != 0 {
		t.Fatalf("a turned JPEG: %d %s", code, errOut)
	}
	l, _ := OpenVMC(dir, "")
	if v := l.Rig.Views[0]; v.Width != 10 || v.Height != 30 {
		t.Errorf("the turned JPEG's view is %d × %d", v.Width, v.Height)
	}

	// The other kinds through sips, on a Mac.
	if runtime.GOOS != "darwin" || !fileExists(sipsPath) {
		t.Skip("sips reads the other kinds, and there's none here")
	}
	proj := t.TempDir()
	vmcTestPicture(t, filepath.Join(proj, "wide.png"), 300, 100, vmcRed, 0, 0)
	tiff := filepath.Join(proj, "wide.tiff")
	if b, err := exec.Command(sipsPath, "-s", "format", "tiff", filepath.Join(proj, "wide.png"), "--out", tiff).CombinedOutput(); err != nil {
		t.Skipf("sips can't write a TIFF here: %v %s", err, b)
	}
	code, out, errOut := runVMC(t, "init", proj, "--subject", "wide.tiff", "--json")
	if code != 0 {
		t.Fatalf("a TIFF: %d %s", code, errOut)
	}
	vmcDecodeRound(t, out)
	l, _ = OpenVMC(proj, "")
	view, err := vmcReadPNG(l.ViewPath(0, "picture", "clay"))
	if err != nil || view.Rect.Dx() != 300 || view.Rect.Dy() != 100 {
		t.Fatalf("a TIFF's view is %v (%v)", view.Bounds(), err)
	}
	if c := view.NRGBAAt(10, 10); c.R < 150 {
		t.Errorf("a TIFF's view reads %v", c)
	}
}

func TestAVMCRecordsATestsStandInBlender(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	stand := filepath.Join(t.TempDir(), "blender")
	if err := os.WriteFile(stand, []byte("#!/bin/sh\necho 'Blender 5.2.2'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CHIMERA_TEST_BLENDER", stand)
	_ = exec.Command(stand).Run() // macOS looks a new program over before its first run, which takes a while on a busy Mac
	if p, v := vmcFindBlender(); p != stand || v != "5.2.2" {
		t.Errorf("vmcFindBlender gave %q %q, want the stand-in and 5.2.2", p, v)
	}
}

func TestAVMCInitLeavesSomeoneElsesFilesAlone(t *testing.T) {
	proj := vmcTestProject(t)
	ctx := context.Background()
	// A folder holding the person's own files under names a ledger uses (their reference pictures in
	// targets/, say) is theirs, not what an unfinished init left: refused, and left as it was.
	for _, own := range []string{"targets/photo-014.png", "rounds/round-01.png", "brief.md", "ledger.md", "settled.json"} {
		dir := filepath.Join(proj, "refs")
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, filepath.FromSlash(own))
		vmcTestPicture(t, p, 64, 64, vmcBlue, 0, 0)
		_, err := InitVMC(ctx, proj, "refs", VMCRig{Subject: "art/poster.png"})
		if err == nil || !strings.Contains(err.Error(), "holds other files") {
			t.Errorf("a folder holding the person's %s was taken: %v", own, err)
		}
		if !fileExists(p) {
			t.Errorf("init took away the person's %s", own)
		}
		vmcOnlyFiles(t, dir, strings.Split(own, "/")[0]) // and left no lock in it
	}

	// A failed init in a folder that was there already leaves it as it was: no lock, which would vouch for
	// files put in it later as an unfinished init's.
	empty := filepath.Join(proj, "empty")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := InitVMC(ctx, proj, "empty", VMCRig{Subject: "art/poster.png", Size: 5}); err == nil {
		t.Fatal("a size of 5 pixels was taken")
	}
	vmcOnlyFiles(t, empty)
	photo := filepath.Join(empty, "targets", "photo-014.png")
	vmcTestPicture(t, photo, 64, 64, vmcBlue, 0, 0)
	if _, err := InitVMC(ctx, proj, "empty", VMCRig{Subject: "art/poster.png"}); err == nil {
		t.Error("the person's targets/ was taken for what a failed init left")
	}
	if !fileExists(photo) {
		t.Error("init took away the person's picture")
	}
}

func TestAVMCStartedAgainThatFailsKeepsTheOldOne(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if _, err := l.Snap(ctx, VMCSnapOpts{Force: true}); err != nil {
			t.Fatal(err)
		}
	}
	// A view a picture can't have: the new one doesn't start, and the old one is where it was.
	_, aside, err := StartVMCAgain(ctx, proj, "", VMCRig{Subject: "art/poster.png", Views: []VMCView{{Name: "desktop", Kind: "viewport"}}})
	if err == nil {
		t.Fatal("a picture with a desktop view started")
	}
	if aside != "" {
		t.Errorf("it says the old one is in %s", aside)
	}
	o, err := OpenVMC(proj, "")
	if err != nil {
		t.Fatalf("the old visual memory isn't where it was: %v", err)
	}
	if !reflect.DeepEqual(o.Rounds(), []int{0, 1, 2}) {
		t.Errorf("the old visual memory has rounds %v", o.Rounds())
	}
	if moved, _ := filepath.Glob(filepath.Join(o.Project, ".vmc-before-*")); len(moved) != 0 {
		t.Errorf("a copy was left aside: %v", moved)
	}
	// Through the command too; then a good start again moves it aside as before.
	if code, _, errOut := runVMC(t, "init", proj, "--subject", "art/poster.png", "--again", "--view", "desktop"); code != 1 || errOut == "" {
		t.Errorf("init --again with a bad view: %d %q", code, errOut)
	}
	if code, _, errOut := runVMC(t, "snap", proj, "--force"); code != 0 {
		t.Errorf("the old visual memory can't be snapped after a failed start again: %d %s", code, errOut)
	}
	if code, out, errOut := runVMC(t, "init", proj, "--subject", "art/poster.png", "--again"); code != 0 || !strings.Contains(out, ".vmc-before-") {
		t.Errorf("a good start again: %d %q %q", code, out, errOut)
	}
}

func TestAVMCTargetWithAnOddNameKeepsItsExtension(t *testing.T) {
	for in, want := range map[string]string{
		"写真.png": "file.png", "фото.jpg": "file.jpg", "name.": "name", ".png": "png", "..png": "file.png",
		"Photo 014 (front).JPG": "Photo-014-front.JPG", ".hidden": "hidden", "-x-.png": "x.png",
		strings.Repeat("a", 74) + ".-bbbb.png":                  strings.Repeat("a", 74) + ".png", // cut where it leaves ".-": no dot or dash before the extension
		strings.Repeat("a", 79) + "." + strings.Repeat("b", 20): strings.Repeat("a", 79),          // an extension past 12 is part of the name
	} {
		got := vmcPlainName(in)
		if got != want {
			t.Errorf("vmcPlainName(%q) = %q, want %q", in, got, want)
		}
		if !vmcPlainNameRe.MatchString(got) {
			t.Errorf("vmcPlainName(%q) = %q isn't a plain name", in, got)
		}
	}
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	ctx := context.Background()
	for i, c := range []struct{ name, want string }{
		{"写真.png", "targets/file.png"}, {"фото.png", "targets/file-2.png"}, {"name.", "targets/name"},
	} {
		src := filepath.Join(t.TempDir(), c.name)
		vmcTestPicture(t, src, 40+i, 30, vmcBlue, 0, 0) // each other bytes
		if err := l.AddTarget(ctx, "picture", src, "", ""); err != nil {
			t.Fatal(err)
		}
		o, _ := OpenVMC(proj, "")
		if got := o.Rig.Targets[0].Image; got != c.want {
			t.Errorf("%s was pinned as %s, want %s", c.name, got, c.want)
		}
	}
}

func TestVMCRigChecksSizesNamesAndPasses(t *testing.T) {
	check := func(views []VMCView, passes []string) (VMCRig, error) {
		r := VMCRig{Kind: "blend", Views: views, Passes: passes}
		err := vmcCheckRig(&r)
		return r, err
	}
	tq := []VMCView{{Name: "three-quarter", Kind: "persp"}}
	if _, err := check([]VMCView{{Name: "three-quarter", Kind: "persp", Width: 99999, Height: 99999}}, nil); err == nil || !strings.Contains(err.Error(), "at most 8192") {
		t.Errorf("a view 99999 pixels wide said %v", err)
	}
	if _, err := check([]VMCView{{Name: "full", Kind: "full", Width: 1440, Height: 8193}}, nil); err == nil {
		t.Error("a view 8193 pixels tall was taken")
	}
	if _, err := check([]VMCView{{Name: "full", Kind: "full", Width: 1440, Height: 8192}}, nil); err != nil {
		t.Errorf("a view 8192 pixels tall was refused: %v", err)
	}
	// Two views whose names differ only in case would write one file on a Mac or a PC.
	if _, err := check([]VMCView{{Name: "CAM_Front", Kind: "camera"}, {Name: "cam_front", Kind: "camera"}}, nil); err == nil || !strings.Contains(err.Error(), "one file") {
		t.Errorf("views CAM_Front and cam_front said %v", err)
	}
	if r, err := check([]VMCView{{Name: "Front", Kind: "camera"}, {Name: "side", Kind: "camera"}}, nil); err != nil || r.Main != "Front" {
		t.Errorf("two views: main %q (%v)", r.Main, err)
	}
	r := VMCRig{Kind: "blend", Views: []VMCView{{Name: "Front", Kind: "camera"}}, Main: "front"}
	if err := vmcCheckRig(&r); err == nil {
		t.Error("a main view named in another case was taken")
	}
	// Passes once each, clay always (the comparison and the brief read it), first.
	for _, c := range []struct{ in, want []string }{
		{nil, []string{"clay", "ids", "parts"}}, {[]string{"ids", "ids", "parts"}, []string{"clay", "ids", "parts"}},
		{[]string{"look"}, []string{"clay", "look"}}, {[]string{"ids", "clay"}, []string{"clay", "ids"}},
	} {
		if r, err := check(tq, c.in); err != nil || !reflect.DeepEqual(r.Passes, c.want) {
			t.Errorf("passes %v became %v (%v), want %v", c.in, r.Passes, err, c.want)
		}
	}
	if _, err := check(tq, []string{"clay", "shadow"}); err == nil {
		t.Error("a pass called shadow was taken")
	}
	// Through the command, nothing is made for a view that big.
	proj := vmcTestProject(t)
	if code, _, errOut := runVMC(t, "init", proj, "--subject", "art/poster.png", "--size", "9000"); code != 1 || !strings.Contains(errOut, "64 to 8192") {
		t.Errorf("--size 9000 said %q (%d)", errOut, code)
	}
}

func TestAVMCSnapsJSONSaysWhetherItMadeARound(t *testing.T) {
	proj := vmcTestProject(t)
	fresh := func(out string) any {
		var m map[string]any
		if err := json.Unmarshal([]byte(out), &m); err != nil {
			t.Fatalf("not JSON (%v): %s", err, out)
		}
		return m["fresh"]
	}
	code, out, errOut := runVMC(t, "init", proj, "--subject", "art/poster.png", "--json")
	if code != 0 || fresh(out) != true {
		t.Fatalf("init --json: %d %q, fresh %v", code, errOut, fresh(out))
	}
	if _, out, _ := runVMC(t, "snap", proj, "--json"); fresh(out) != false || vmcDecodeRound(t, out).N != 0 {
		t.Errorf("an unchanged snap printed fresh %v: %s", fresh(out), out)
	}
	if _, out, _ := runVMC(t, "snap", proj, "--json", "--force"); fresh(out) != true || vmcDecodeRound(t, out).N != 1 {
		t.Errorf("a forced snap printed fresh %v: %s", fresh(out), out)
	}
	// The round as kept says nothing of it.
	l, _ := OpenVMC(proj, "")
	if b, _ := os.ReadFile(filepath.Join(l.RoundDir(1), "entry.json")); bytes.Contains(b, []byte("fresh")) {
		t.Errorf("entry.json holds fresh:\n%s", b)
	}
}

func TestAVMCShowWritesNothingIntoTheVisualMemorysFolder(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	rig, _ := os.ReadFile(filepath.Join(l.Dir, "vmc.json"))
	for _, out := range []string{filepath.Join(l.Dir, "vmc.json"), filepath.Join(l.ViewsDir(0), "picture.clay.png"), filepath.Join(proj, ".vmc", "x.png")} {
		code, _, errOut := runVMC(t, "show", proj, "--out", out)
		if code != 1 || !strings.Contains(errOut, "can't be inside the visual memory's folder") {
			t.Errorf("show --out %s said %q (%d)", out, errOut, code)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(l.Dir, "vmc.json")); !bytes.Equal(b, rig) {
		t.Error("vmc.json changed")
	}
	// Through a link to the project, too.
	link := filepath.Join(t.TempDir(), "proj-link")
	if err := os.Symlink(proj, link); err == nil {
		if code, _, errOut := runVMC(t, "show", proj, "--out", filepath.Join(link, ".vmc", "vmc.json")); code != 1 || !strings.Contains(errOut, "can't be inside") {
			t.Errorf("show --out through a link said %q (%d)", errOut, code)
		}
	}
}

func TestAVMCBlenderGivenAsAMacAppIsItsProgram(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, "Blender 9.app")
	inside := filepath.Join(app, "Contents", "MacOS", "Blender")
	if err := os.MkdirAll(filepath.Dir(inside), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inside, []byte("#!/bin/sh\necho 'Blender 9.1.0'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	plist := "<key>CFBundleShortVersionString</key>\n<string>9.1.0</string>\n"
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(plist), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, given := range []string{app, app + string(filepath.Separator), inside} {
		if got, err := vmcBlenderProgram(given); err != nil || got != inside {
			t.Errorf("--blender %s is %q (%v), want the program inside the app", given, got, err)
		}
	}
	if v := blenderVersionOf(inside); v != "9.1.0" {
		t.Errorf("the app's program says version %q", v)
	}
	folder := filepath.Join(dir, "blender-folder")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := vmcBlenderProgram(folder); err == nil {
		t.Error("a plain folder was taken for Blender")
	}
	if _, err := vmcBlenderProgram(filepath.Join(dir, "missing")); err == nil {
		t.Error("a Blender that isn't there was taken")
	}
	// A folder given to init is refused before anything is made.
	proj := vmcTestProject(t)
	if err := os.WriteFile(filepath.Join(proj, "machine.blend"), []byte("BLENDER-v502"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InitVMC(context.Background(), proj, "", VMCRig{Subject: "machine.blend", Blender: folder}); err == nil || !strings.Contains(err.Error(), "is a folder") {
		t.Errorf("init with a folder for Blender said %v", err)
	}
	if fileExists(filepath.Join(proj, ".vmc")) {
		t.Error("a refused init left its folder")
	}
}

// vmcPNGHeader is a PNG that says it's w × h but holds no picture (its data isn't zlib): enough for a
// reader's size check, and no reader gets far enough to make room for its pixels.
func vmcPNGHeader(w, h int) []byte {
	chunk := func(kind string, data []byte) []byte {
		b := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
		b = append(append(b, kind...), data...)
		return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(append([]byte(kind), data...)))
	}
	ihdr := binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(nil, uint32(w)), uint32(h))
	ihdr = append(ihdr, 8, 6, 0, 0, 0) // 8 bits, RGBA
	out := []byte("\x89PNG\r\n\x1a\n")
	out = append(out, chunk("IHDR", ihdr)...)
	out = append(out, chunk("IDAT", []byte{0, 0})...)
	return append(out, chunk("IEND", nil)...)
}

func TestTheBiggestVMCViewIsReadBack(t *testing.T) {
	if vmcSizeMax*vmcSizeMax > vmcPixMax {
		t.Fatalf("a view of %d × %d pixels is allowed but can't be read back (%d at most)", vmcSizeMax, vmcSizeMax, vmcPixMax)
	}
	dir := t.TempDir()
	for _, c := range []struct {
		w, h   int
		tooBig bool
	}{{vmcSizeMax, vmcSizeMax, false}, {vmcSizeMax + 1, vmcSizeMax, true}} {
		p := filepath.Join(dir, fmt.Sprintf("view-%d.png", c.w))
		if err := os.WriteFile(p, vmcPNGHeader(c.w, c.h), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := vmcReadPNG(p)
		if err == nil {
			t.Fatalf("a PNG with no picture in it was read")
		}
		if got := strings.Contains(err.Error(), "too big"); got != c.tooBig {
			t.Errorf("a %d × %d view: %v", c.w, c.h, err)
		}
	}
}

func TestAVMCInitGoesOnWhenAFailedInitTookItsFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows can't take away a folder with a file open in it, so there it never goes")
	}
	proj := vmcTestProject(t)
	ldir := filepath.Join(proj, "renders", "vmc")
	if err := os.MkdirAll(ldir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Another init of the same folder holds the lock, about to fail.
	unlock, err := vmcLock(context.Background(), ldir)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := InitVMC(context.Background(), proj, "renders/vmc", VMCRig{Subject: "art/poster.png"})
		done <- err
	}()
	time.Sleep(400 * time.Millisecond) // this one is waiting for the lock by now
	// The other one fails and takes back the folders it made, the lock with them; the one that waits may be asking for
	// the lock at that very moment, and then the folder isn't empty for once.
	for i := 0; ; i++ {
		err := os.RemoveAll(filepath.Join(proj, "renders"))
		if err == nil {
			break
		}
		if i > 100 {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	unlock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the init that waited failed: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the init that waited never finished")
	}
	if l, err := OpenVMC(proj, "renders/vmc"); err != nil || !reflect.DeepEqual(l.Rounds(), []int{0}) {
		t.Errorf("after it: %v", err)
	}
}

// A lock asked for as its folder is taken away says the folder went, so the init starts again, however the
// system words it (macOS says "invalid argument" about half the time).
func TestAVMCLockWhoseFolderGoesSaysSo(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows can't take away a folder with a file open in it, so there it never goes")
	}
	root := t.TempDir()
	for i := range 300 {
		top := filepath.Join(root, fmt.Sprint(i))
		dir := filepath.Join(top, "vmc")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		gone := make(chan struct{})
		go func() {
			defer close(gone)
			for range 500 { // the lock's file may be made again meanwhile
				os.RemoveAll(top)
				if _, err := os.Lstat(top); errors.Is(err, os.ErrNotExist) {
					return
				}
			}
		}()
		for there := true; there; {
			unlock, err := vmcLock(context.Background(), dir)
			if err == nil {
				unlock()
			} else if !errors.Is(err, errVMCGone) {
				t.Fatalf("try %d: %v", i, err)
			}
			select {
			case <-gone:
				there = false
			default:
				there = err == nil
			}
		}
		<-gone
	}
}

// So does a folder made in one that's being taken away. It stops soon after it has seen that: macOS (26.2) never gives
// back the place such a folder took in its table of files in use, not before the Mac is started again. 20,000 tries left
// 14,000 of its 263,168 places taken, a day of test rounds all of them, and then no program could open a file.
func TestAVMCFolderWhoseParentGoesSaysSo(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows words it in its own way")
	}
	top := filepath.Join(t.TempDir(), "renders")
	dir, stop, gone := filepath.Join(top, "vmc"), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(gone)
		for {
			select {
			case <-stop:
				return
			default:
				os.RemoveAll(top)
			}
		}
	}()
	went := 0
	for i := 0; i < 20000 && went < 40; i++ {
		made, err := vmcMakeFolder(dir)
		switch {
		case errors.Is(err, errVMCGone):
			went++
		case err != nil:
			t.Fatalf("%v", err)
		case len(made) > 2:
			t.Fatalf("it made %q", made)
		}
	}
	close(stop)
	<-gone
	os.RemoveAll(top)
	if made, err := vmcMakeFolder(dir); err != nil || !slices.Equal(made, []string{dir, top}) {
		t.Errorf("made %q, %v", made, err)
	}
	if made, err := vmcMakeFolder(dir); err != nil || len(made) != 0 {
		t.Errorf("made again %q, %v", made, err)
	}
	if went == 0 {
		t.Skip("the folder never went at the right moment here")
	}
}

// What a renderer couldn't do (its facts' notes) is said in the round, where the brief and ledger.md read it,
// and only once: the next round, whose facts say the same, doesn't say it again.
func TestAVMCRenderersNotesAreSaidOnceInTheRound(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	vmcTestPicture(t, filepath.Join(proj, "art", "poster.png"), 1000, 1500, vmcBlue, 100, 100) // turned upright
	r1, err := l.Snap(t.Context(), VMCSnapOpts{Asked: VMCAsked{Words: "make it upright"}})
	if err != nil {
		t.Fatal(err)
	}
	said := func(r VMCRound) bool {
		return slices.ContainsFunc(r.Notes, func(n string) bool { return strings.Contains(n, "its shape or size changed") })
	}
	if !said(r1) {
		t.Errorf("round 1's notes don't say the picture changed shape: %q", r1.Notes)
	}
	vmcTestPicture(t, filepath.Join(proj, "art", "poster.png"), 1000, 1500, vmcRed, 300, 300)
	r2, err := l.Snap(t.Context(), VMCSnapOpts{Asked: VMCAsked{Words: "red again"}})
	if err != nil {
		t.Fatal(err)
	}
	if said(r2) {
		t.Errorf("round 2 says again what round 1 said: %q", r2.Notes)
	}
	b, err := os.ReadFile(l.LedgerMDPath())
	if err != nil || !strings.Contains(string(b), "its shape or size changed") {
		t.Errorf("ledger.md doesn't have the note (%v)", err)
	}
}

// A frozen camera's lens shift is two numbers JSON can hold, or none.
func TestAVMCViewsLensShiftIsChecked(t *testing.T) {
	for _, c := range []struct {
		shift []float64
		ok    bool
	}{{nil, true}, {[]float64{0.1, -0.2}, true}, {[]float64{0.1}, false}, {[]float64{math.NaN(), 0}, false}, {[]float64{0, math.Inf(1)}, false}} {
		rig := VMCRig{Kind: "blend", Views: []VMCView{{Name: "CAM_014", Kind: "camera", Width: 1024, Height: 683, Shift: c.shift}}}
		if err := vmcCheckRig(&rig); (err == nil) != c.ok {
			t.Errorf("a shift of %v: %v", c.shift, err)
		}
	}
}
