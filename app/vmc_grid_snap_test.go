package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// vmcGridPart is a part of a stand-in scene: its name and its box in metres.
type vmcGridPart struct {
	name string
	box  [2][3]float64
}

// vmcGridScene is a lift of 2 × 2 m on a base 16 m long: the lift at height 1 (way A) or 2 (way B), or
// nowhere (""), with a crate at x 10 to 12 m when crate. Its cube grid (cubes of 1 m, a sixteenth of the base)
// is cells as vmc_render.py would measure them.
func vmcGridScene(way string, crate bool) ([]vmcGridPart, map[[3]int]vmcCell) {
	parts := []vmcGridPart{{"Base", [2][3]float64{{0, 0, 0}, {16, 2, 1}}}}
	cells := vmcTestBox(nil, "Base", [3]int{0, 0, 0}, [3]int{15, 1, 0})
	if way != "" {
		z := 1
		if way == "B" {
			z = 2
		}
		parts = append(parts, vmcGridPart{"Lift", [2][3]float64{{0, 0, float64(z)}, {2, 2, float64(z + 1)}}})
		cells = vmcTestBox(cells, "Lift", [3]int{0, 0, z}, [3]int{1, 1, z})
	}
	if crate {
		parts = append(parts, vmcGridPart{"Crate", [2][3]float64{{10, 0, 1}, {12, 2, 2}}})
		cells = vmcTestBox(cells, "Crate", [3]int{10, 0, 1}, [3]int{11, 1, 1})
	}
	return parts, cells
}

// vmcWriteGridScript writes build.py for the stand-in Blender (vmcStandIn): it leaves a scene of parts whose
// grid facts are cells in frame g (the frame round 0's parts make: 1 m cubes from the origin).
func vmcWriteGridScript(t *testing.T, proj string, parts []vmcGridPart, cells map[[3]int]vmcCell) {
	t.Helper()
	g := VMCGridFrame{Cube: 1, Block: 8, Samples: 3}
	var ps, gps []map[string]any
	for _, p := range parts {
		ps = append(ps, map[string]any{"name": p.name, "box": p.box})
		gps = append(gps, map[string]any{"name": p.name, "render": true, "box": p.box})
	}
	scene, err := json.Marshal(map[string]any{"box": [2][3]float64{{0, 0, 0}, {16, 2, 3}}, "parts": ps, "grid_parts": gps, "grid": vmcTestGrid(g, cells)})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "build.py"), []byte("import bpy\n# scene: "+string(scene)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// vmcWriteGridScene writes build.py for vmcGridScene(way, crate).
func vmcWriteGridScene(t *testing.T, proj, way string, crate bool) {
	t.Helper()
	parts, cells := vmcGridScene(way, crate)
	vmcWriteGridScript(t, proj, parts, cells)
}

// vmcGridLedger is a script subject rendered by the stand-in Blender, at round 0 with the lift at height 1.
func vmcGridLedger(t *testing.T) (string, *VMCLedger) {
	t.Helper()
	t.Setenv("CHIMERA_TEST_BLENDER", vmcStandIn(t))
	proj := t.TempDir()
	vmcWriteGridScene(t, proj, "A", false)
	l, err := InitVMC(context.Background(), proj, "", VMCRig{Subject: "build.py", Size: 64, Views: []VMCView{vmcOrthoView("blender-top", 32, 32)}})
	if err != nil {
		t.Fatal(err)
	}
	return proj, l
}

func TestAScriptsCubeGridIsFixedAtRoundZeroAndMeasuredEachRound(t *testing.T) {
	_, l := vmcGridLedger(t)
	if g := l.Rig.Grid; g == nil || !g.sameCubes(VMCGridFrame{Origin: [3]float64{0, 0, 0}, Cube: 1, Block: 8, Samples: 3}) || g.Backdrops != nil {
		t.Fatalf("the frame: %+v", l.Rig.Grid)
	}
	f, err := l.Facts(0)
	if err != nil || f.Grid == nil {
		t.Fatalf("round 0 has no grid: %v", err)
	}
	c, err := vmcCubesOf(f)
	if err != nil || c.cell([3]int{0, 0, 1}) != (vmcCell{27, "Lift"}) || c.cell([3]int{15, 1, 0}) != (vmcCell{27, "Base"}) {
		t.Errorf("round 0's grid: %v %+v", err, c)
	}
	// The frame went to vmc.json, and it's read back as it was written.
	again, err := OpenVMC(l.Project, "")
	if err != nil || again.Rig.Grid == nil || !again.Rig.Grid.sameCubes(*l.Rig.Grid) || !slices.Equal(again.Rig.Grid.Backdrops, l.Rig.Grid.Backdrops) {
		t.Errorf("read back: %+v %v", again.Rig.Grid, err)
	}
}

func TestBackAndForthThroughSnapsTheBriefAndTheCommand(t *testing.T) {
	proj, l := vmcGridLedger(t)
	snap := func(way, asked, askedParts string) (int, string, string) {
		t.Helper()
		vmcWriteGridScene(t, proj, way, false)
		args := []string{"snap", proj, "--asked", asked}
		if askedParts != "" {
			args = append(args, "--asked-parts", askedParts)
		}
		return runVMC(t, args...)
	}
	brief := func() string {
		t.Helper()
		b, err := os.ReadFile(l.BriefPath())
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	// Round 1 moves the lift up though it was asked about the base: no back and forth (it changed once).
	if code, out, errs := snap("B", "make the base a little longer", "Base"); code != 0 || strings.Contains(out+brief(), "BACK AND FORTH") {
		t.Fatalf("round 1: %d\n%s%s\n%s", code, out, errs, brief())
	}
	if b := brief(); !strings.Contains(b, "In the cube grid (1.00 m cubes), 1 place changed:\n  8 cubes around Lift (x 0 to 2 m, y 0 to 2 m, height 1 to 3 m): 4.00 m3 filled, 4.00 m3 emptied, going up.") {
		t.Errorf("round 1's brief says no place:\n%s", b)
	}
	// Round 2 puts it back down, asked about the base again: the brief leads with it, right after its first line
	// (nothing broke), and the command says it. Back and forth isn't a break: exit 0.
	code, out, errs := snap("A", "make the base longer still", "Base")
	if code != 0 || errs != "" {
		t.Fatalf("round 2: %d\n%s%s", code, out, errs)
	}
	lead := `BACK AND FORTH: the cubes around Lift (x 0 to 2 m, y 0 to 2 m, height 1 to 3 m) are as they were in round 0 again; this region has gone back and forth once since round 1. ` +
		`Round 0, the starting point, had it this way; round 1 made it the other way ("make the base a little longer"). Decide which version the person wants before changing it again, and say which in your note.`
	b := brief()
	lines := strings.Split(b, "\n")
	if len(lines) < 2 || lines[1] != lead {
		t.Errorf("round 2's brief doesn't lead with it:\n%s", b)
	}
	if !strings.Contains(out, lead) {
		t.Errorf("the snap doesn't say it:\n%s", out)
	}
	if !strings.Contains(b, "back and forth around Lift (as in round 0)") {
		t.Errorf("round 2's history line doesn't say it:\n%s", b)
	}
	r2, err := l.Round(2)
	if err != nil || len(r2.BackAndForth) != 1 || r2.BackAndForth[0].Asked || !r2.CubesCompared {
		t.Errorf("round 2's record: %+v %v", r2.BackAndForth, err)
	}
	// Round 3 raises it again, as asked: said among what changed, not led with.
	if code, _, _ := snap("B", "the lift should be up: raise the lift again", "Lift"); code != 0 {
		t.Fatalf("round 3: %d", code)
	}
	b = brief()
	if strings.Contains(b, "BACK AND FORTH:") || !strings.Contains(b, "Back and forth, as asked: the cubes around Lift (x 0 to 2 m, y 0 to 2 m, height 1 to 3 m) are as they were in round 1 again (it has gone back and forth twice since round 1).") {
		t.Errorf("round 3's brief:\n%s", b)
	}
	// Round 4 lowers it unasked once more: its fix of round 3 was accepted (round 4's request is about the base),
	// so it's broken too. The BROKEN lines come first, then the back and forth.
	code, _, _ = snap("A", "make the base longer once more", "Base")
	b = brief()
	lines = strings.Split(b, "\n")
	broken, back := -1, -1
	for i, line := range lines {
		if strings.HasPrefix(line, "BROKEN: Lift") && broken < 0 {
			broken = i
		}
		if strings.HasPrefix(line, "BACK AND FORTH: the cubes around Lift") {
			back = i
		}
	}
	if code != 3 || broken != 1 || back <= broken || !strings.Contains(lines[back], "gone back and forth 3 times since round 1") {
		t.Errorf("round 4: exit %d, BROKEN at line %d, BACK AND FORTH at %d:\n%s", code, broken, back, b)
	}
	// ledger.md: the grid's part, with round 0's map and the newest round's.
	md, err := os.ReadFile(l.LedgerMDPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## The cube grid\n\nCubes of 1.00 m in blocks of 8 a side, laid from x 0 m, y 0 m, height 0 m (round 0's low corner), 27 sample points a cube.",
		"Round 0:\n\n```text\n", "Round 4, the newest:\n\n```text\n", "Back and forth: the cubes around Lift", "Back and forth, as asked: the cubes around Lift",
		"In the cube grid (1.00 m cubes), 1 place changed:\n\n- 8 cubes around Lift"} {
		if !strings.Contains(string(md), want) {
			t.Errorf("ledger.md has no %q:\n%s", want, md)
		}
	}
	// show --grid: a round's layers; --heat: how often each cube changed.
	code, out, errs = runVMC(t, "show", proj, "--grid", "--round", "0")
	if code != 0 || !strings.Contains(out, "Round 0's cube grid.") || !strings.Contains(out, "height 1 to 2 m:\n##..............\n##..............\n") {
		t.Errorf("show --grid --round 0: %d\n%s%s", code, out, errs)
	}
	code, out, errs = runVMC(t, "show", proj, "--heat")
	if code != 0 || !strings.Contains(out, "height 1 to 2 m:\n44..............\n44..............\n") || !strings.Contains(out, "height 2 to 3 m:\n44..............") {
		t.Errorf("show --heat: %d\n%s%s", code, out, errs)
	}
	for _, bad := range [][]string{{"show", proj, "--grid", "--heat"}, {"show", proj, "--grid", "--out", "x.png"}, {"show", proj, "--grid", "--round", "9"}} {
		if code, _, errs := runVMC(t, bad...); code != 1 || errs == "" {
			t.Errorf("%v: %d %s", bad, code, errs)
		}
	}
}

func TestASpaceKeptEmptyThroughTheCommand(t *testing.T) {
	proj, l := vmcGridLedger(t)
	// Refused, with words: the space where the base is isn't empty.
	code, _, errs := runVMC(t, "keep-empty", proj, "--name", "the yard", "--box", "0,0,0,4,2,1")
	if code != 1 || !strings.Contains(errs, "the space isn't empty now: 8 of its 8 cubes are filled in round 0 (8.00 m3), mostly Base") {
		t.Fatalf("a full space: %d %s", code, errs)
	}
	for _, bad := range [][]string{
		{"keep-empty", proj, "--box", "8,0,1,14,2,2"},                                    // no name
		{"keep-empty", proj, "--name", "x", "--box", "1,2,3"},                            // not six numbers
		{"keep-empty", proj, "--name", "x", "--box", "a,b,c,d,e,f"},                      // not numbers
		{"keep-empty", proj, "--name", "x", "--between", "Base"},                         // one part
		{"keep-empty", proj, "--name", "x", "--box", "8,0,1,14,2,2", "--between", "A,B"}, // both
		{"keep-empty", proj, "--name", "x"},                                              // neither
	} {
		if code, _, errs := runVMC(t, bad...); code != 1 || errs == "" {
			t.Errorf("%v: %d %q", bad, code, errs)
		}
	}
	code, out, errs := runVMC(t, "keep-empty", proj, "--name", "the yard", "--box", "8,0,1,14,2,2", "--why", "the crate goes elsewhere")
	if code != 0 || !strings.Contains(out, `The space "the yard" is kept empty from round 0: 12 cubes of 1.00 m (x 8 to 14 m, y 0 to 2 m, height 1 to 2 m).`) {
		t.Fatalf("kept: %d %s %s", code, out, errs)
	}
	l, _ = OpenVMC(proj, "")
	if i := slices.IndexFunc(l.Settled.Settled, func(s VMCSettled) bool { return s.Part == "empty:the yard" }); i < 0 || l.Settled.Settled[i].Request != "the crate goes elsewhere" {
		t.Fatalf("settled.json: %+v", l.Settled.Settled)
	}
	if b, _ := os.ReadFile(l.BriefPath()); !strings.Contains(string(b), `space "the yard", kept empty  round 0  "the crate goes elsewhere"  holds`) {
		t.Errorf("the brief's settled list:\n%s", b)
	}
	// A crate put there: broken, exit 3, said on standard error and first in the brief.
	vmcWriteGridScene(t, proj, "A", true)
	code, out, errs = runVMC(t, "snap", proj, "--asked", "add a crate")
	want := `BROKEN: something now fills the space kept empty "the yard" (since round 0): Crate, 4 cubes, 4.00 m3.`
	if code != 3 || !strings.Contains(errs, want) || !strings.Contains(out, want) {
		t.Fatalf("the crate in the yard: %d\n%s\n%s", code, out, errs)
	}
	b, _ := os.ReadFile(l.BriefPath())
	if lines := strings.Split(string(b), "\n"); len(lines) < 3 || lines[1] != want || lines[2] != `  It was kept empty by hand in round 0 ("the crate goes elsewhere"). Clear it, or ask the person.` {
		t.Errorf("the brief:\n%s", b)
	}
	md, _ := os.ReadFile(l.LedgerMDPath())
	if !strings.Contains(string(md), `The space "the yard" (x 8 to 14 m, y 0 to 2 m, height 1 to 2 m): kept empty by hand in round 0 ("the crate goes elsewhere"), filled in round 1.`) ||
		!strings.Contains(string(md), `Filled the space kept empty "the yard" (since round 0): Crate, 4 cubes, 4.00 m3.`) {
		t.Errorf("ledger.md:\n%s", md)
	}
	// With the ratchet, a round that fills it isn't kept.
	vmcWriteGridScene(t, proj, "A", false)
	if code, _, errs := runVMC(t, "snap", proj, "--asked", "take the crate away"); code != 0 {
		t.Fatalf("cleared: %d %s", code, errs)
	}
	vmcWriteGridScene(t, proj, "B", true)
	code, out, _ = runVMC(t, "snap", proj, "--asked", "raise the lift", "--asked-parts", "Lift", "--ratchet")
	if code != 3 || !strings.Contains(out, "The ratchet didn't keep this round") {
		t.Errorf("the ratchet: %d\n%s", code, out)
	}
	l, _ = OpenVMC(proj, "")
	if r, err := l.Round(3); err != nil || !r.Rejected || !slices.ContainsFunc(r.Notes, func(n string) bool {
		return strings.HasPrefix(n, "Not kept by the ratchet: ") && strings.Contains(n, `the space kept empty "the yard"`)
	}) {
		t.Errorf("the ratchet's reason: %+v %v", r.Notes, err)
	}
	// unsettle empty:NAME frees it.
	if code, out, errs := runVMC(t, "unsettle", proj, "empty:the yard"); code != 0 || !strings.Contains(out, "empty:the yard isn't settled any more") {
		t.Errorf("unsettle: %d %s %s", code, out, errs)
	}
}

func TestInitTakesACubeOrNoGrid(t *testing.T) {
	t.Setenv("CHIMERA_TEST_BLENDER", vmcStandIn(t))
	start := func(args ...string) (string, int, string) {
		t.Helper()
		proj := t.TempDir()
		vmcWriteGridScene(t, proj, "A", false)
		code, _, errs := runVMC(t, append([]string{"init", proj, "--subject", "build.py", "--size", "64", "--view", "blender-top"}, args...)...)
		return proj, code, errs
	}
	proj, code, errs := start("--cube", "0.5")
	if code != 0 {
		t.Fatalf("--cube 0.5: %s", errs)
	}
	l, _ := OpenVMC(proj, "")
	if l.Rig.Grid == nil || l.Rig.Grid.Cube != 0.5 {
		t.Errorf("--cube 0.5: %+v", l.Rig.Grid)
	}
	proj, code, errs = start("--grid", "off")
	if code != 0 {
		t.Fatalf("--grid off: %s", errs)
	}
	l, _ = OpenVMC(proj, "")
	f, _ := l.Facts(0)
	raw, _ := os.ReadFile(filepath.Join(l.Dir, "vmc.json"))
	if l.Rig.Grid != nil || f.Grid != nil || strings.Contains(string(raw), `"grid"`) {
		t.Errorf("--grid off: %+v %+v", l.Rig.Grid, f.Grid)
	}
	if code, _, errs := runVMC(t, "keep-empty", proj, "--name", "x", "--box", "8,0,1,14,2,2"); code != 1 || !strings.Contains(errs, "has no cube grid") {
		t.Errorf("keep-empty with no grid: %d %s", code, errs)
	}
	if code, _, errs := runVMC(t, "show", proj, "--grid"); code != 1 || !strings.Contains(errs, "has no cube grid") {
		t.Errorf("show --grid with no grid: %d %s", code, errs)
	}
	for _, bad := range [][]string{{"--cube", "-1"}, {"--cube", "0.5", "--grid", "off"}, {"--grid", "maybe"}, {"--cube", "0.0001"}} {
		if _, code, errs := start(bad...); code != 1 || errs == "" {
			t.Errorf("%v: %d %q", bad, code, errs)
		}
	}
}

// A chat keeps a space empty (POST …/vmc/keep-empty) and frees it (…/vmc/unsettle with "empty:NAME"); its
// rounds carry their back and forth to the page.
func TestAChatKeepsASpaceEmptyAndSeesBackAndForth(t *testing.T) {
	blender := vmcStandIn(t)
	t.Setenv("CHIMERA_TEST_BLENDER", blender)
	e := newVMCSnapEnv(t)
	vmcWriteGridScene(t, e.folder, "A", false)
	e.set(map[string]any{"on": true, "subject": "build.py"})
	e.wait()
	if v := e.view(); v.Rig == nil || v.Rig.Grid == nil || v.Round != 0 {
		t.Fatalf("the chat's visual memory: %+v", v)
	}
	post := func(body map[string]any) (int, vmcChatView, string) {
		t.Helper()
		code, b := e.call("POST", "/api/sessions/"+e.id+"/vmc/keep-empty", body)
		var v vmcChatView
		_ = json.Unmarshal(b, &v)
		return code, v, string(b)
	}
	code, v, b := post(map[string]any{"name": "the yard", "box": []float64{8, 0, 1, 14, 2, 2}, "why": "keep the yard clear"})
	if code != 200 || !slices.ContainsFunc(v.Settled, func(s VMCSettled) bool {
		return s.Part == "empty:the yard" && s.Empty != nil && s.Empty.Name == "the yard" && s.Request == "keep the yard clear"
	}) {
		t.Fatalf("kept: %d %s", code, b)
	}
	if code, _, b := post(map[string]any{"name": "lift", "between": []string{"Base", "Lift"}}); code != 200 {
		t.Errorf("between two parts: %d %s", code, b)
	}
	for _, bad := range []struct {
		body map[string]any
		want string
	}{
		{map[string]any{"name": "base", "box": []float64{0, 0, 0, 4, 2, 1}}, "isn't empty now"},
		{map[string]any{"name": "x", "box": []float64{1, 2}}, "six numbers"},
		{map[string]any{"name": "", "box": []float64{8, 0, 1, 14, 2, 2}}, "give the space a name"},
		{map[string]any{"name": "x", "between": []string{"Base", "Nothing"}}, `no part called`},
	} {
		if code, _, b := post(bad.body); code != 400 || !strings.Contains(strings.ToLower(b), strings.ToLower(bad.want)) {
			t.Errorf("%v: %d %s", bad.body, code, b)
		}
	}
	code, bb := e.call("POST", "/api/sessions/"+e.id+"/vmc/unsettle", map[string]any{"part": "empty:the yard"})
	if code != 200 || strings.Contains(string(bb), `"empty:the yard"`) {
		t.Errorf("unsettled: %d %s", code, bb)
	}
	// The lift up, then down again: the second round's record, as the page gets it, says it went back.
	for _, way := range []string{"B", "A"} {
		vmcWriteGridScene(t, e.folder, way, false)
		if code, b := e.call("POST", "/api/sessions/"+e.id+"/vmc/snap", map[string]any{}); code != 200 {
			t.Fatalf("snap: %d %s", code, b)
		}
	}
	v = e.view()
	if len(v.Rounds) != 3 || len(v.Rounds[2].BackAndForth) != 1 || v.Rounds[2].BackAndForth[0].Back != 0 || !slices.Equal(v.Rounds[2].BackAndForth[0].Parts, []string{"Lift"}) {
		t.Errorf("the rounds: %+v", v.Rounds)
	}
}
