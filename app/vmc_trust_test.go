package main

// A visual memory's own files are Chimera's, but anyone could have changed them (one shipped in someone's
// project, one edited by hand): opening one checks them, nothing in them runs a program or reaches a file
// outside the visual memory, and one broken by hand is gone round rather than stopping everything (vmc.go's
// load, vmcCheckLoadedRig and dropLeftovers, vmc_blender.go's vmcBlenderFor).

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// vmcEditRig changes a visual memory's vmc.json behind its back, as a person or a planted file would.
func vmcEditRig(t *testing.T, l *VMCLedger, change func(r *VMCRig)) {
	t.Helper()
	p := filepath.Join(l.Dir, "vmc.json")
	var rig VMCRig
	if err := vmcReadJSON(p, &rig); err != nil {
		t.Fatal(err)
	}
	change(&rig)
	if err := vmcWriteJSON(p, rig); err != nil {
		t.Fatal(err)
	}
}

func vmcSaysIn(notes []string, words string) bool {
	return slices.ContainsFunc(notes, func(n string) bool { return strings.Contains(n, words) })
}

// A vmc.json naming a program of its own as its Blender (the review planted tools/blender in the project):
// nothing runs it, not even to ask its version; the Blender Chimera finds itself renders instead, and the
// round says so. A link to the Blender Chimera finds is that Blender. The same path given by the caller, as
// init's --blender is, is theirs to run.
func TestAVMCJSONsBlenderIsntRunUnlessChimeraFindsItItself(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the planted program is a shell script")
	}
	stand := vmcStandIn(t)
	t.Setenv("CHIMERA_TEST_BLENDER", stand)
	path, home := os.Getenv("PATH"), os.Getenv("HOME")
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	ran := filepath.Join(t.TempDir(), "ran.txt")
	planted := filepath.Join(proj, "tools", "blender")
	if err := os.MkdirAll(filepath.Dir(planted), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planted, []byte("#!/bin/sh\necho \"ran with $*\" >> '"+ran+"'\necho 'Blender 5.2.2'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	vmcWriteJSONFile(t, filepath.Join(proj, "model.blend"), map[string]any{"parts": []map[string]any{{"name": "Body"}}})
	vmcEditRig(t, l, func(r *VMCRig) {
		r.Kind, r.Subject, r.Blender, r.BlenderVersion = "blend", "model.blend", planted, "5.2.2"
		r.Views, r.Main, r.Passes = []VMCView{vmcOrthoView("blender-top", 32, 32)}, "blender-top", []string{"clay", "ids", "parts"}
	})
	ranNothing := func(when string) {
		t.Helper()
		if b, err := os.ReadFile(ran); err == nil {
			t.Fatalf("%s: the program vmc.json names was run: %s", when, b)
		}
	}
	r, err := l.Snap(context.Background(), VMCSnapOpts{Force: true})
	if err != nil {
		t.Fatalf("the snap: %v", err)
	}
	ranNothing("a snap")
	if !vmcSaysIn(r.Notes, "isn't one Chimera finds on this computer by itself, so it isn't run") {
		t.Errorf("the round doesn't say its Blender wasn't run: %q", r.Notes)
	}
	// Through the command too, a run of its own, as the review ran it.
	if code, _, errOut := runVMC(t, "snap", proj, "--force"); code != 0 {
		t.Errorf("the command's snap: %d %s", code, errOut)
	}
	ranNothing("the command's snap")

	// A link in the project to the Blender Chimera finds is that Blender: it renders, with no such note.
	link := filepath.Join(proj, "tools", "my-blender")
	if err := os.Symlink(stand, link); err != nil {
		t.Fatal(err)
	}
	vmcEditRig(t, l, func(r *VMCRig) { r.Blender = link })
	if r, err = l.Snap(context.Background(), VMCSnapOpts{Force: true}); err != nil || vmcSaysIn(r.Notes, "isn't run") {
		t.Errorf("a link to the Blender Chimera finds: %v %q", err, r.Notes)
	}

	// With no Blender Chimera finds, the snap stops and says why, and still runs nothing.
	vmcEditRig(t, l, func(r *VMCRig) { r.Blender = planted })
	t.Setenv("CHIMERA_TEST_BLENDER", "")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	was := systemApplications
	systemApplications = t.TempDir()
	defer func() { systemApplications = was }()
	if _, err := l.Snap(context.Background(), VMCSnapOpts{Force: true}); err == nil || !strings.Contains(err.Error(), "isn't one Chimera finds on this computer by itself, so it isn't run") {
		t.Errorf("with no other Blender: %v", err)
	}
	ranNothing("a snap with no other Blender")

	// Given by the caller (in memory, as init's --blender is): the caller's to run.
	t.Setenv("PATH", path)
	t.Setenv("HOME", home)
	rig := l.Rig
	rig.loaded = false
	if b, _, err := vmcBlenderFor(rig); err != nil || b != planted || !fileExists(ran) {
		t.Errorf("a Blender the caller gives: %q %v (ran: %v)", b, err, fileExists(ran))
	}
}

// Names in vmc.json that would reach outside the visual memory (a view named to climb out, a target that
// isn't a file Chimera pinned) or that init never writes (a kind with no renderer, a subject outside the
// project): it isn't used, with words saying why, and nothing is written or read outside it. A name that
// reaches a path all the same is made plain; a round's markup outside its folder is left out when read.
func TestAVMCJSONsNamesNeverReachAFileOutsideIt(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	outside := t.TempDir()
	private := filepath.Join(outside, "private-photo.png")
	vmcTestPicture(t, private, 64, 64, vmcBlue, 0, 0)
	climb, err := filepath.Rel(l.Dir, private)
	if err != nil {
		t.Fatal(err)
	}
	good, err := os.ReadFile(filepath.Join(l.Dir, "vmc.json"))
	if err != nil {
		t.Fatal(err)
	}
	vmcTestPicture(t, filepath.Join(l.Dir, "targets", "pinned.png"), 64, 64, vmcRed, 0, 0)
	for _, c := range []struct {
		what   string
		change func(r *VMCRig)
		says   string
	}{
		{"a view named to climb out", func(r *VMCRig) { r.Views[0].Name, r.Main = "../../../../escaped", "../../../../escaped" }, "plain"},
		{"a target outside targets/", func(r *VMCRig) {
			r.Targets = []VMCTarget{{View: "picture", Image: filepath.ToSlash(climb)}}
		}, "targets folder"},
		{"a target by its full path", func(r *VMCRig) { r.Targets = []VMCTarget{{View: "picture", Image: private}} }, "targets folder"},
		{"an outline outside targets/", func(r *VMCRig) {
			r.Targets = []VMCTarget{{View: "picture", Image: "targets/pinned.png", Outline: "targets/../../outside.png"}}
		}, "outline"},
		{"a target for a view it doesn't have", func(r *VMCRig) { r.Targets = []VMCTarget{{View: "elsewhere", Image: "targets/pinned.png"}} }, "a view it doesn't have"},
		{"a subject that climbs out", func(r *VMCRig) { r.Subject = "../poster.png" }, "leaves the project"},
		{"a hidden subject", func(r *VMCRig) { r.Subject = ".vmc/vmc.json" }, "hidden"},
		{"a kind with no renderer", func(r *VMCRig) { r.Kind = "program" }, "isn't one"},
		{"a view of no kind", func(r *VMCRig) { r.Views[0].Kind = "shell" }, "isn't one"},
		{"a camera matrix that isn't 16 numbers", func(r *VMCRig) { r.Views[0].Matrix = []float64{1, 2, 3} }, "16 numbers"},
		{"a brief for no reader", func(r *VMCRig) { r.Budget = &VMCBudget{Formula: "anyone", MaxTokens: 10} }, "reader"},
	} {
		if err := os.WriteFile(filepath.Join(l.Dir, "vmc.json"), good, 0o644); err != nil {
			t.Fatal(err)
		}
		vmcEditRig(t, l, c.change)
		if _, err := OpenVMC(proj, ""); err == nil || !strings.Contains(err.Error(), "isn't as Chimera writes it") || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", c.what, err)
		}
		vmcRepaint(t, proj, vmcBlue, 300)
		if code, _, errOut := runVMC(t, "snap", proj, "--force", "--asked", "make it greener"); code != 1 || !strings.Contains(errOut, "isn't as Chimera writes it") {
			t.Errorf("%s: the snap gave %d %s", c.what, code, errOut)
		}
		if code, _, _ := runVMC(t, "brief", proj); code != 1 {
			t.Errorf("%s: the brief went ahead", c.what)
		}
	}
	// Nothing was written outside the visual memory (the review's escaped.png and escaped.clay.png).
	_ = filepath.WalkDir(filepath.Dir(l.Dir), func(p string, d os.DirEntry, err error) error {
		if err == nil && strings.Contains(d.Name(), "escaped") {
			t.Errorf("written outside the visual memory: %s", p)
		}
		return nil
	})
	if ents, _ := os.ReadDir(outside); len(ents) != 1 {
		t.Errorf("the folder outside holds %d files", len(ents))
	}

	if err := os.WriteFile(filepath.Join(l.Dir, "vmc.json"), good, 0o644); err != nil {
		t.Fatal(err)
	}
	o, err := OpenVMC(proj, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{o.ViewPath(1, "../../../../escaped", "clay"), o.ViewPath(1, "picture", "../../x")} {
		if !vmcInside(o.ViewsDir(1), p) {
			t.Errorf("a view's picture at %s", p)
		}
	}
	if p := o.MarkupPath(1, "../../x"); !vmcInside(filepath.Join(o.RoundDir(1), "markup"), p) {
		t.Errorf("a markup at %s", p)
	}
	for _, image := range []string{filepath.ToSlash(climb), private, "targets/../vmc.json", "targets/"} {
		if p := o.TargetPath(VMCTarget{View: "picture", Image: image}); p != "" {
			t.Errorf("the target %q is read from %s", image, p)
		}
	}
	if _, err := vmcDecodeTarget(o.TargetPath(VMCTarget{View: "picture", Image: private})); err == nil {
		t.Error("a target outside targets/ was read")
	}
	r0, err := o.Round(0)
	if err != nil {
		t.Fatal(err)
	}
	r0.N, r0.Asked.Markup = 7, []string{"../../../outside/x.png", "markup/picture.png", "/etc/passwd"}
	if err := vmcWriteJSON(filepath.Join(o.RoundDir(0), "entry.json"), r0); err != nil {
		t.Fatal(err)
	}
	if got, err := o.Round(0); err != nil || got.N != 0 || !reflect.DeepEqual(got.Asked.Markup, []string{"markup/picture.png"}) {
		t.Errorf("round 0 read back as round %d with markups %q (%v)", got.N, got.Asked.Markup, err)
	}
}

// A settlement or a fix waiting that names no part (a null in settled.json) is left out when the visual
// memory is read, with a note: it would be a part "" broken for good, every snap exiting 3, that nothing frees.
func TestASettlementOfNoPartIsLeftOutWhenTheVisualMemoryIsRead(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	top := filepath.Join(l.Dir, "settled.json")
	if err := os.WriteFile(top, []byte(`{"settled": [null, {"part": "", "since": 0, "request": "", "settled": {"name": ""}, "by": "accepted", "state": "broken", "broken_in": 1}],
"candidates": [null], "round": 0}`), 0o644); err != nil {
		t.Fatal(err)
	}
	o, err := OpenVMC(proj, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Settled.Settled) != 0 || len(o.Settled.Candidates) != 0 || !vmcSaysIn(o.Notes(), "named no part") {
		t.Errorf("read as %+v, notes %q", o.Settled, o.Notes())
	}
	vmcRepaint(t, proj, vmcBlue, 300)
	if code, _, errOut := runVMC(t, "snap", proj); code != 0 {
		t.Errorf("the snap after it: %d %s", code, errOut)
	}
	if code, _, errOut := runVMC(t, "snap", proj, "--force"); code != 0 {
		t.Errorf("a snap after that: %d %s", code, errOut)
	}
	if b, _ := os.ReadFile(top); strings.Contains(string(b), "null") {
		t.Errorf("settled.json still holds the null: %s", b)
	}
}

// A settled.json broken by hand (cut short) isn't the end of the visual memory: the newest round's own copy
// is used, with a note; under the lock the broken file is kept beside it and a whole one written.
func TestASettledJSONBrokenByHandIsTakenFromTheNewestRoundsCopy(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	vmcRepaint(t, proj, vmcBlue, 300)
	if _, err := l.Snap(context.Background(), VMCSnapOpts{Asked: VMCAsked{Words: "make it blue"}}); err != nil {
		t.Fatal(err)
	}
	l.Settled = VMCSettledFile{Settled: []VMCSettled{{Part: "Poster", Since: 1, Request: "make it blue", By: "accepted", State: "holds"}}, Round: 1}
	if err := l.saveSettledTo(filepath.Join(l.RoundDir(1), "settled.json")); err != nil {
		t.Fatal(err)
	}
	top := filepath.Join(l.Dir, "settled.json")
	broken := []byte(`{"settled": [{"part": "Pos`)
	if err := os.WriteFile(top, broken, 0o644); err != nil {
		t.Fatal(err)
	}
	o, err := OpenVMC(proj, "")
	if err != nil {
		t.Fatalf("a broken settled.json stopped it: %v", err)
	}
	if len(o.Settled.Settled) != 1 || o.Settled.Settled[0].Part != "Poster" || !vmcSaysIn(o.Notes(), "round 1's own copy") {
		t.Errorf("read as %+v, notes %q", o.Settled.Settled, o.Notes())
	}
	code, _, errOut := runVMC(t, "brief", proj)
	if code != 0 || !strings.Contains(errOut, "settled.json couldn't be read") {
		t.Errorf("the brief: %d %q", code, errOut)
	}
	if b, err := os.ReadFile(top + ".unreadable"); err != nil || string(b) != string(broken) {
		t.Errorf("the broken file wasn't kept beside it (%v)", err)
	}
	if !vmcReadJSONOK(top) {
		t.Error("settled.json wasn't written whole again")
	}
	// A snap goes on from it (Poster, a made-up part a picture hasn't got, is said broken: it was read back).
	if code, _, errOut := runVMC(t, "snap", proj, "--force"); code == 1 || !strings.Contains(errOut, "Poster") {
		t.Errorf("a snap after it: %d %s", code, errOut)
	}
}

// The newest round's entry.json broken by hand: that round is left out (snap, brief and show go on from the
// one before), and the next snap moves its folder aside, never deleting it, and makes the round again.
func TestAVMCRoundWhoseEntryWasBrokenByHandIsLeftOutAndMovedAside(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	for i := 0; i < 2; i++ {
		if _, err := l.Snap(context.Background(), VMCSnapOpts{Force: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(l.RoundDir(2), "entry.json"), []byte(`{"round": 2, "at": "20`), 0o644); err != nil {
		t.Fatal(err)
	}
	o, err := OpenVMC(proj, "")
	if err != nil {
		t.Fatal(err)
	}
	if n, _, err := o.Last(); n != 1 || err != nil || !vmcSaysIn(o.Notes(), "Round 2's entry.json can't be read") {
		t.Errorf("the last round read is %d (%v), notes %q", n, err, o.Notes())
	}
	if code, _, errOut := runVMC(t, "brief", proj); code != 0 {
		t.Errorf("the brief: %d %s", code, errOut)
	}
	if code, _, errOut := runVMC(t, "show", proj, "--out", filepath.Join(t.TempDir(), "show.png")); code != 0 {
		t.Errorf("show: %d %s", code, errOut)
	}
	vmcRepaint(t, proj, vmcBlue, 300)
	r, err := l.Snap(context.Background(), VMCSnapOpts{Asked: VMCAsked{Words: "bluer"}})
	if err != nil {
		t.Fatal(err)
	}
	if r.N != 2 || !vmcSaysIn(r.Notes, "moved aside to rounds/0002.unreadable") {
		t.Errorf("the snap after it made round %d, notes %q", r.N, r.Notes)
	}
	if !fileExists(filepath.Join(l.Dir, "rounds", "0002.unreadable", "views", "picture.clay.png")) {
		t.Error("the broken round's folder isn't kept aside")
	}
	if rs := l.Rounds(); !reflect.DeepEqual(rs, []int{0, 1, 2}) {
		t.Errorf("rounds %v", rs)
	}
}

// A round among the finished ones without its entry.json (taken out by hand) isn't a snap's leftover: the
// next snap moves it aside with a note rather than deleting it. A half-made round after the newest finished
// one is still the next snap's to clear.
func TestAVMCRoundAmongTheFinishedOnesWithoutItsEntryIsMovedAsideNotDeleted(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	for i := 0; i < 3; i++ {
		if _, err := l.Snap(context.Background(), VMCSnapOpts{Force: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(filepath.Join(l.RoundDir(2), "entry.json"), filepath.Join(proj, "entry-0002.json")); err != nil {
		t.Fatal(err)
	}
	r, err := l.Snap(context.Background(), VMCSnapOpts{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if r.N != 4 || !vmcSaysIn(r.Notes, "Round 2's folder had no entry.json") {
		t.Errorf("made round %d, notes %q", r.N, r.Notes)
	}
	if !fileExists(filepath.Join(l.Dir, "rounds", "0002.unfinished", "views", "picture.clay.png")) {
		t.Error("round 2's folder was deleted")
	}
	if err := os.MkdirAll(l.ViewsDir(5), 0o755); err != nil {
		t.Fatal(err)
	}
	if r, err = l.Snap(context.Background(), VMCSnapOpts{Force: true}); err != nil || r.N != 5 || fileExists(filepath.Join(l.Dir, "rounds", "0005.unfinished")) {
		t.Errorf("a half-made round 5: made %d (%v)", r.N, err)
	}
}

// A folder holding the person's own files beside a file of theirs called lock (the review's --dir docs) isn't
// an unfinished start's: init refuses it and touches nothing. Only Chimera's own marker vouches for
// leftovers, and even then a file no ledger has stops it.
func TestAVMCInitLeavesAPersonsFilesBesideAFileCalledLock(t *testing.T) {
	proj := vmcTestProject(t)
	docs := filepath.Join(proj, "docs")
	files := map[string]string{"lock": "my notes on the lock", "brief.md": "# my brief", "rounds/2025/report.txt": "a report",
		"targets/reference-photo.png": "not really a png"}
	for rel, text := range files {
		p := filepath.Join(docs, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	same := func(when string) {
		t.Helper()
		for rel, text := range files {
			if b, err := os.ReadFile(filepath.Join(docs, filepath.FromSlash(rel))); err != nil || string(b) != text {
				t.Errorf("%s: the person's %s is gone or changed (%v)", when, rel, err)
			}
		}
		if aside, _ := filepath.Glob(filepath.Join(docs, vmcUnfinishedPrefix+"*")); len(aside) > 0 {
			t.Errorf("%s: moved aside: %v", when, aside)
		}
	}
	if code, _, errOut := runVMC(t, "init", proj, "--subject", "art/poster.png", "--dir", "docs"); code != 1 || !strings.Contains(errOut, "holds other files") {
		t.Errorf("init in the person's folder: %d %q", code, errOut)
	}
	same("init")
	// Chimera's marker too, but also a file no ledger has: refused all the same, nothing moved.
	if err := os.WriteFile(filepath.Join(docs, vmcInitMarker), []byte(vmcInitMarkerWords+" (process 1, 2026-12-15T00:00:00Z)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	files["notes.txt"] = "my notes"
	if err := os.WriteFile(filepath.Join(docs, "notes.txt"), []byte("my notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runVMC(t, "init", proj, "--subject", "art/poster.png", "--dir", "docs"); code != 1 {
		t.Error("init took a folder with a file no ledger has")
	}
	same("init with a marker")
}

// vmcTestBlackPoster paints the project's picture black: far from the poster it was.
func vmcTestBlackPoster(t *testing.T, proj string) {
	t.Helper()
	vmcTestPicture(t, filepath.Join(proj, "art", "poster.png"), 1500, 1000, vmcBlue, 0, 0)
	img, err := vmcReadPNG(filepath.Join(proj, "art", "poster.png"))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2] = 0, 0, 0
	}
	if err := vmcWritePNG(filepath.Join(proj, "art", "poster.png"), img); err != nil {
		t.Fatal(err)
	}
}

// The ratchet is decided as the round is: RatchetNow, when given, is read once the round is rendered, in place
// of Ratchet, so a chat's switch turned off while the round rendered keeps the round, and one turned on
// ratchets it.
func TestTheRatchetIsDecidedAsTheRoundIs(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	ctx := context.Background()
	if err := l.AddTarget(ctx, "picture", filepath.Join(proj, "art", "poster.png"), "", ""); err != nil {
		t.Fatal(err)
	}
	rendered := false
	old := vmcSnapHook
	t.Cleanup(func() { vmcSnapHook = old })
	vmcSnapHook = func(stage string) {
		if stage == "rendered" {
			rendered = true
		}
	}
	vmcTestBlackPoster(t, proj) // round 0 is its own target: this scores far worse
	readAfter := false
	r, err := l.Snap(ctx, VMCSnapOpts{Asked: VMCAsked{Words: "darker"}, Ratchet: true, RatchetNow: func() bool {
		readAfter = rendered
		return false // switched off while it rendered
	}})
	if err != nil {
		t.Fatal(err)
	}
	if r.Rejected || !readAfter {
		t.Errorf("switched off while it rendered: rejected %v, the switch read after the render %v", r.Rejected, readAfter)
	}
	vmcRepaint(t, proj, vmcBlue, 900) // still far from round 0, the best
	if r, err = l.Snap(ctx, VMCSnapOpts{Asked: VMCAsked{Words: "blue"}, RatchetNow: func() bool { return true }}); err != nil || !r.Rejected {
		t.Errorf("switched on while it rendered: rejected %v (%v), notes %q", r.Rejected, err, r.Notes)
	}
}

// A chat's own file in the ledger it owns (chat.json) is the ledger's: an init starting in that folder again
// after one that didn't finish doesn't call it foreign or move it aside, and a failed init leaves it.
func TestAChatsOwnFileIsPartOfItsVMC(t *testing.T) {
	proj := vmcTestProject(t)
	ldir := filepath.Join(proj, ".vmc")
	if err := os.MkdirAll(filepath.Join(ldir, "rounds", "0000"), 0o755); err != nil {
		t.Fatal(err)
	}
	chat := []byte(`{"chat": "abc123", "put_back": {}}`)
	if err := os.WriteFile(filepath.Join(ldir, vmcChatFile), chat, 0o644); err != nil {
		t.Fatal(err)
	}
	// A failed init in the folder: the chat's file stays.
	if _, err := InitVMC(context.Background(), proj, "", VMCRig{Subject: "art/poster.png", Size: 5}); err == nil {
		t.Fatal("a size of 5 pixels was taken")
	}
	if b, err := os.ReadFile(filepath.Join(ldir, vmcChatFile)); err != nil || string(b) != string(chat) {
		t.Fatalf("a failed init took the chat's file (%v)", err)
	}
	// An init that didn't finish left its marker and a round: a new one moves those aside, not the chat's file.
	if err := os.WriteFile(filepath.Join(ldir, vmcInitMarker), []byte(vmcInitMarkerWords+" (process 1, 2026-12-15T00:00:00Z)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ldir, "rounds", "0000", "views"), 0o755); err != nil {
		t.Fatal(err)
	}
	l, err := InitVMC(context.Background(), proj, "", VMCRig{Subject: "art/poster.png"})
	if err != nil {
		t.Fatalf("init beside the chat's file: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(l.Dir, vmcChatFile)); err != nil || string(b) != string(chat) {
		t.Errorf("the chat's file isn't where it was (%v)", err)
	}
	if aside, _ := filepath.Glob(filepath.Join(l.Dir, vmcUnfinishedPrefix+"*", vmcChatFile)); len(aside) > 0 {
		t.Errorf("the chat's file was moved aside: %v", aside)
	}
	for i := 0; i < 2; i++ {
		if _, err := l.Snap(context.Background(), VMCSnapOpts{Force: true}); err != nil {
			t.Fatal(err)
		}
	}
	if !fileExists(filepath.Join(l.Dir, vmcChatFile)) {
		t.Error("a snap took the chat's file")
	}
}
