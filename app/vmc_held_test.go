package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The parts round 0 left out (a floor, a sky round all the rest) stay out of every later round, its cube grid
// and its comparison alike, however the work grows: held by name while they're still bigger than the rest
// (vmcSubjectParts, vmc_render.py's subject_parts). Test 4 of Dec 15 2026 found it: an excavator on a 30 m
// ground grew past a quarter of the ground's size in round 1, the rule alone then took the ground in, the grid,
// reaching across 242 blocks, wasn't measured in any round after, the comparison judged moves against 42.6 m
// instead of 7.8 m, and settling stopped taking the ground for a backdrop.

// vmcHeldPart is a part of a stand-in round, rendering, with its box in metres.
func vmcHeldPart(name string, lo, hi [3]float64) VMCPart {
	return VMCPart{Name: name, Type: "MESH", Render: true, Box: [2][3]float64{lo, hi}}
}

// vmcHeldRound is a machine on the ground: a body 4 × 2 × 1 m from the origin and a boom over its front
// reaching to x boom (5.5 m in round 0: the whole of it under a quarter of the ground's 30 m; 8 m once it grew
// past that), and the parts more.
func vmcHeldRound(boom float64, more ...VMCPart) VMCFacts {
	parts := []VMCPart{vmcHeldPart("Body", [3]float64{0, 0, 0}, [3]float64{4, 2, 1}), vmcHeldPart("Boom", [3]float64{4, 0.75, 0.5}, [3]float64{boom, 1.25, 1})}
	return VMCFacts{Units: "m", Parts: append(parts, more...)}
}

var vmcHeldGround = vmcHeldPart("Ground", [3]float64{-13, -14, 0}, [3]float64{17, 16, 0})

// vmcHeldLeftOut are the names of the parts f's subject leaves out holding held (vmcSubjectParts), in order.
func vmcHeldLeftOut(f VMCFacts, held []string) []string {
	var out []string
	for name := range vmcBackdrops(f.holding(held)) {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

func TestTheSubjectHoldsOutRoundZerosBackdropsHoweverTheWorkGrows(t *testing.T) {
	held := []string{"Ground"}
	cases := []struct {
		why  string
		f    VMCFacts
		held []string
		want []string
	}{
		// Round 0: the rule leaves the ground out (nothing's held yet).
		{"round 0", vmcHeldRound(5.5, vmcHeldGround), nil, []string{"Ground"}},
		// The boom grew: the rule alone takes the ground in (the fault), held it stays out.
		{"the boom grown, by the rule alone", vmcHeldRound(8, vmcHeldGround), nil, nil},
		{"the boom grown", vmcHeldRound(8, vmcHeldGround), held, []string{"Ground"}},
		// Made into a hill (not flat any more, and not round the rest: the rule keeps it): still out.
		{"the ground a hill", vmcHeldRound(8, vmcHeldPart("Ground", [3]float64{-13, -14, -2}, [3]float64{17, 16, 0})), held, []string{"Ground"}},
		// Renamed, it's a new part, the rule's to judge: taken in beside the grown machine.
		{"the ground renamed", vmcHeldRound(8, vmcHeldPart("Floor", vmcHeldGround.Box[0], vmcHeldGround.Box[1])), held, nil},
		// Its name given to a sign on the machine, the ground gone: no bigger than the rest, so the subject's.
		{"its name on a sign", vmcHeldRound(8, vmcHeldPart("Ground", [3]float64{0.7, 1, 1.1}, [3]float64{1.3, 1, 1.7})), held, nil},
		// Gone: nothing to hold out.
		{"the ground gone", vmcHeldRound(8), held, nil},
		// A floor that's new is the rule's: a 200 m sea is left out by it; the held ground as before.
		{"a sea added", vmcHeldRound(8, vmcHeldGround, vmcHeldPart("Sea", [3]float64{-100, -100, -1}, [3]float64{100, 100, -1})), held, []string{"Ground", "Sea"}},
		// The machine gone, the ground alone: bigger than nothing, still out (the subject is nothing).
		{"the ground alone", VMCFacts{Units: "m", Parts: []VMCPart{vmcHeldGround}}, held, []string{"Ground"}},
		// A sky round everything the rule leaves out anyway.
		{"a sky", vmcHeldRound(8, vmcHeldPart("Sky", [3]float64{-500, -500, -500}, [3]float64{500, 500, 500})), []string{"Sky"}, []string{"Sky"}},
		// A part that doesn't render isn't among them at all.
		{"the ground hidden", vmcHeldRound(8, VMCPart{Name: "Ground", Box: vmcHeldGround.Box}), held, nil},
	}
	for _, c := range cases {
		if got := vmcHeldLeftOut(c.f, c.held); !slices.Equal(got, c.want) {
			t.Errorf("%s: left out %v, want %v", c.why, got, c.want)
		}
	}
	// Nothing held: the subject's parts are the rule's own (vmcSceneParts), in its order.
	f := vmcHeldRound(8, vmcHeldGround)
	all, keep := vmcSceneParts(f)
	sall, skeep := vmcSubjectParts(f)
	if !slices.EqualFunc(all, sall, func(a, b VMCPart) bool { return a.Name == b.Name }) || !slices.EqualFunc(keep, skeep, func(a, b VMCPart) bool { return a.Name == b.Name }) {
		t.Errorf("with nothing held: %v %v, the rule's %v %v", sall, skeep, all, keep)
	}
	// Round 0's frame is laid on the machine, not the ground.
	if g, err := vmcGridFrameFor(vmcHeldRound(5.5, vmcHeldGround), 0); err != nil || g == nil || g.Origin != [3]float64{0, 0, 0} || g.Cube != 5.5/16 {
		t.Errorf("round 0's frame: %+v %v", g, err)
	}
}

func TestAFrameKeepsTheNamesOfThePartsItHoldsOut(t *testing.T) {
	g := VMCGridFrame{Origin: [3]float64{-1.7, -1.3, 0}, Cube: 0.25, Block: 8, Samples: 3, Backdrops: []string{"Ground", "Sky dome"}}
	b, err := json.Marshal(g)
	if err != nil || !strings.Contains(string(b), `"backdrops":["Ground","Sky dome"]`) {
		t.Fatalf("written: %s %v", b, err)
	}
	var back VMCGridFrame
	if err := json.Unmarshal(b, &back); err != nil || !back.sameCubes(g) || !slices.Equal(back.Backdrops, g.Backdrops) || vmcCheckGridFrame(&back, "script") != nil {
		t.Errorf("read back: %+v %v", back, err)
	}
	// A frame from before (none held) is written as it was.
	if b, _ := json.Marshal(VMCGridFrame{Cube: 1, Block: 8, Samples: 3}); strings.Contains(string(b), "backdrops") {
		t.Errorf("a frame holding nothing out: %s", b)
	}
	// The same cubes, whatever each holds out: rounds measured with and without them compare.
	if !g.sameCubes(VMCGridFrame{Origin: g.Origin, Cube: 0.25, Block: 8, Samples: 3}) || g.sameCubes(VMCGridFrame{Origin: g.Origin, Cube: 0.5, Block: 8, Samples: 3}) {
		t.Error("sameCubes")
	}
	// What a changed vmc.json could hold that Chimera never writes is refused.
	many := make([]string, vmcHeldMax+1)
	for i := range many {
		many[i] = fmt.Sprintf("Plane.%03d", i)
	}
	for _, bad := range [][]string{{""}, {"Ground", strings.Repeat("x", vmcHeldNameMax+1)}, many} {
		f := g
		f.Backdrops = bad
		if err := vmcCheckGridFrame(&f, "blend"); err == nil {
			t.Errorf("%d names, the first %q: taken", len(bad), bad[0])
		}
	}
	// What a round's grid said is kept only as a frame can hold it: no empty name, none twice, vmcHeldMax at most.
	if got := vmcHeldBackdrops([]string{"Ground", "", "Ground", strings.Repeat("x", vmcHeldNameMax+1), "Sky"}); !slices.Equal(got, []string{"Ground", "Sky"}) {
		t.Errorf("kept %v", got)
	}
	if got := vmcHeldBackdrops(append(many, "Ground")); len(got) != vmcHeldMax || vmcCheckGridFrame(&VMCGridFrame{Cube: 1, Block: 8, Samples: 3, Backdrops: got}, "blend") != nil {
		t.Errorf("kept %d of %d", len(got), len(many)+1)
	}
	if vmcHeldBackdrops(nil) != nil {
		t.Error("none held: not nil")
	}
}

// What a visual memory holds out is round 0's: its frame's, else what round 0's grid said (one started before
// the frame kept them), else round 0's backdrops by the rule (one without a grid); where round 0's facts can't
// be read, nothing, and the rule alone decides each round, as before. Its rounds' facts carry them, and its
// grid's frame names them.
func TestAVisualMemoryHoldsOutWhatRoundZeroLeftOut(t *testing.T) {
	frame := VMCGridFrame{Origin: [3]float64{-1.7, -1.3, 0}, Cube: 0.386221, Block: 8, Samples: 3}
	r0 := vmcHeldRound(5.5, vmcHeldGround)
	r0.Version, r0.Kind = 1, "script"
	withFrame := frame
	withFrame.Backdrops = []string{"Sky"}
	said := r0
	said.Grid = &VMCGridFacts{Origin: frame.Origin, Cube: frame.Cube, Block: 8, Samples: 3, Backdrops: []string{"Ground", ""}}
	for _, c := range []struct {
		why   string
		frame *VMCGridFrame
		f0    VMCFacts
		want  []string
	}{
		{"the frame's own", &withFrame, said, []string{"Sky"}},
		{"what round 0's grid said", &frame, said, []string{"Ground"}},
		// The grid's record wins over working it out again: here round 0's parts don't say it.
		{"round 0's grid's record", &frame, VMCFacts{Units: "m", Grid: said.Grid}, []string{"Ground"}},
		{"by the rule, without a grid", nil, r0, []string{"Ground"}},
		{"round 0 left nothing out", &frame, vmcHeldRound(5.5), nil},
		{"round 0 unread", nil, VMCFacts{}, nil},
		// By the rule alone, whatever round 0's facts were read holding.
		{"by the rule, round 0 read holding the body", nil, r0.holding([]string{"Body"}), []string{"Ground"}},
	} {
		if got := vmcRoundZeroHeld(c.frame, c.f0); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.why, got, c.want)
		}
	}

	// A ledger from before the frame kept them, its round 0 on disk.
	dir := t.TempDir()
	l := &VMCLedger{Dir: dir, Rig: VMCRig{Kind: "script", Grid: &frame}}
	if l.held = l.roundZeroHeld(); l.held != nil || l.gridFrame() != l.Rig.Grid {
		t.Fatalf("no round 0 to read: %v", l.held)
	}
	if err := os.MkdirAll(l.RoundDir(0), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := vmcWriteJSON(l.FactsPath(0), said); err != nil {
		t.Fatal(err)
	}
	if l.held = l.roundZeroHeld(); !slices.Equal(l.held, []string{"Ground"}) {
		t.Fatalf("from round 0's facts: %v", l.held)
	}
	if g := l.gridFrame(); g == nil || !g.sameCubes(frame) || !slices.Equal(g.Backdrops, []string{"Ground"}) || l.Rig.Grid.Backdrops != nil {
		t.Errorf("its grid's frame: %+v (the rig's own %+v)", g, l.Rig.Grid)
	}
	if err := os.MkdirAll(l.RoundDir(1), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := vmcWriteJSON(l.FactsPath(1), vmcHeldRound(8, vmcHeldGround)); err != nil {
		t.Fatal(err)
	}
	if f, err := l.Facts(1); err != nil || !vmcBackdrops(f)["Ground"] {
		t.Errorf("round 1's facts don't hold the ground out: %v %v", vmcBackdrops(f), err)
	}
	// One without a grid: round 0's by the rule.
	l.Rig.Grid = nil
	if err := vmcWriteJSON(l.FactsPath(0), r0); err != nil {
		t.Fatal(err)
	}
	if l.held = l.roundZeroHeld(); !slices.Equal(l.held, []string{"Ground"}) || l.gridFrame() != nil {
		t.Errorf("without a grid: %v", l.held)
	}
	// Worked out afresh, whatever the ledger held before.
	if l.held = []string{"Body"}; !slices.Equal(l.roundZeroHeld(), []string{"Ground"}) {
		t.Errorf("worked out holding the body: %v", l.roundZeroHeld())
	}
	// A page has no backdrops: round 0 isn't even read.
	l.Rig.Kind = "page"
	if held := l.roundZeroHeld(); held != nil {
		t.Errorf("a page: %v", held)
	}
}

// The comparison judges moves against the work, not the ground round 0 left out: a body made taller takes the
// machine past a quarter of its 30 m ground, and the boom's 8 mm move that round is still a move.
func TestTheComparisonJudgesMovesAgainstTheWorkNotItsGround(t *testing.T) {
	ground := stPart("Ground", "", [3]float64{2, 1, 0}, [3]float64{30, 30, 0})
	r0 := VMCFacts{Version: 1, Kind: "blend", Units: "m", Views: map[string]VMCViewFacts{}, Parts: []VMCPart{
		stPart("Body", "", [3]float64{2, 1, 0.5}, [3]float64{4, 2, 1}), stPart("Boom", "", [3]float64{5.5, 1, 0.75}, [3]float64{3, 0.5, 0.5}), ground}}
	r1 := stEdit(stEdit(r0, "Body", stSize(2, 2), stShift([3]float64{0, 0, 0.5})), "Boom", stShift([3]float64{0, 0, 0.008}))
	if !vmcBackdrops(r0)["Ground"] || vmcBackdrops(r1)["Ground"] {
		t.Fatalf("the machine didn't cross the line: round 0 %v, round 1 %v", vmcBackdrops(r0), vmcBackdrops(r1))
	}
	held := []string{"Ground"}
	// By the rule alone round 1 is judged against the ground: 42 m, and the boom's move is noise.
	if s := vmcCompareScale(r0, r1); s < 40 {
		t.Fatalf("by the rule alone the scene is %.2f m", s)
	}
	moved := func(changes []VMCChange) bool {
		return slices.ContainsFunc(changes, func(c VMCChange) bool { return c.Part == "Boom" && c.Kind == "moved" })
	}
	if changes, _, _ := vmcCompare(r0, r1, "", "", VMCRig{Kind: "blend"}, ""); moved(changes) {
		t.Fatalf("by the rule alone the boom's 8 mm move was seen: %+v", changes)
	}
	// Holding round 0's ground out: the machine's own size, 7.55 m, and the move is seen.
	p0, p1 := r0.holding(held), r1.holding(held)
	if s := vmcCompareScale(p0, p1); math.Abs(s-math.Sqrt(57)) > 1e-9 {
		t.Errorf("the scene is %.4f m, want %.4f", s, math.Sqrt(57))
	}
	changes, _, _ := vmcCompare(p0, p1, "", "", VMCRig{Kind: "blend"}, "")
	if !moved(changes) {
		t.Errorf("the boom's 8 mm move wasn't seen: %+v", changes)
	}
	if !vmcBackdrops(p1)["Ground"] || vmcSceneScale(p1) > 8 {
		t.Errorf("round 1: backdrops %v, size %.2f m", vmcBackdrops(p1), vmcSceneScale(p1))
	}
}

// Settling keeps the ground a backdrop after the machine outgrows it: asked to make the ground a hill, a model
// that also sinks a settled track into it breaks the track's settlement; by the rule alone the ground, then a
// part like any other, would have the track "changed with" it.
func TestSettlingKeepsRoundZerosGroundABackdrop(t *testing.T) {
	ground := stPart("Ground", "", [3]float64{1.35, 0, 0}, [3]float64{29.8, 29.8, 0})
	f0 := stAdd(stExcavator(), ground)
	longer := func(f VMCFacts) VMCFacts {
		return stEdit(stEdit(f, "Track_L", stSize(0, 4.5)), "Track_R", stSize(0, 4.5))
	}
	f1 := stEdit(longer(f0), "Boom_Body", stShift([3]float64{0, 0, 0.008}))
	hill := func(p *VMCPart) { p.Dims[2], p.Box[0][2] = 2, -2 }
	f2 := stEdit(stEdit(f1, "Ground", hill), "Track_L", stShift([3]float64{0, 0, -0.05}))
	if !vmcBackdrops(f0)["Ground"] || vmcBackdrops(f1)["Ground"] || vmcBackdrops(f2)["Ground"] {
		t.Fatalf("the machine didn't cross the line: %v %v %v", vmcBackdrops(f0), vmcBackdrops(f1), vmcBackdrops(f2))
	}
	askTracks := stAsk{words: "make the tracks longer", parts: []string{"Track_L", "Track_R"}}
	askHill := stAsk{words: "make the ground a gentle hill", parts: []string{"Ground"}}
	boomMoved := func(r VMCRound) bool {
		return slices.ContainsFunc(r.Changes, func(c VMCChange) bool { return c.Part == "Boom_Body" && c.Kind == "moved" })
	}

	// Holding round 0's ground out.
	held := []string{"Ground"}
	run := stStart(t, f0.holding(held))
	if r1 := run.round(askTracks, f1.holding(held)); !boomMoved(r1) {
		t.Errorf("round 1 didn't see the boom's 8 mm move: %+v", r1.Changes)
	}
	r2 := run.round(askHill, f2.holding(held))
	stBrokenIs(t, "round 2, held", r2, "Track_L 1")
	if stHasNote(r2, "with the asked Ground") {
		t.Errorf("round 2: %v", r2.Notes)
	}

	// By the rule alone (as before): the move unseen, the track changed with the ground.
	run = stStart(t, f0)
	if r1 := run.round(askTracks, f1); boomMoved(r1) {
		t.Errorf("by the rule alone round 1 saw the boom's move: %+v", r1.Changes)
	}
	r2 = run.round(askHill, f2)
	stBrokenIs(t, "round 2, by the rule alone", r2)
	if !stHasNote(r2, "with the asked Ground") {
		t.Errorf("by the rule alone round 2: %v", r2.Notes)
	}
}

// The brief shows parts by their shown names (vmcShownFacts): what round 0 left out is held by those too.
func TestTheBriefHoldsOutTheGroundByItsShownName(t *testing.T) {
	odd := "Ground\x01"
	f := vmcHeldRound(8, vmcHeldPart(odd, vmcHeldGround.Box[0], vmcHeldGround.Box[1])).holding([]string{odd})
	shown := vmcShownFacts(f)
	if s, want := vmcSceneScale(shown), vmcSceneScale(f); s != want || want > 9 || !vmcBackdrops(shown)[vmcShown(odd)] {
		t.Errorf("shown, the scene is %.2f m, not %.2f; backdrops %v", s, want, vmcBackdrops(shown))
	}
}

// vmcGroundMachine is a machine standing on ground: a body 4 × 2 × 1 m from the origin, a boom over its front
// reaching to x boom, and ground, Blender code making the ground ("" for none).
func vmcGroundMachine(boom float64, ground string) string {
	return fmt.Sprintf(`
bpy.ops.mesh.primitive_cube_add(size=1, location=(2, 1, 0.5)); o = bpy.context.object; o.name = "Body"; o.scale = (4, 2, 1)
bpy.ops.mesh.primitive_cube_add(size=1, location=(%g, 1, 0.75)); o = bpy.context.object; o.name = "Boom"; o.scale = (%g, 0.5, 0.5)
%s`, (4+boom)/2, boom-4, ground)
}

// vmcGroundBody is a body 4 × 2 m and height tall, its bottom at height z, a 3 m boom over its front whose
// middle is at height boomZ, and ground, Blender code making the ground.
func vmcGroundBody(height, z, boomZ float64, ground string) string {
	return fmt.Sprintf(`
bpy.ops.mesh.primitive_cube_add(size=1, location=(2, 1, %g)); o = bpy.context.object; o.name = "Body"; o.scale = (4, 2, %g)
bpy.ops.mesh.primitive_cube_add(size=1, location=(5.5, 1, %g)); o = bpy.context.object; o.name = "Boom"; o.scale = (3, 0.5, 0.5)
%s`, z+height/2, height, boomZ, ground)
}

const (
	// vmcFlatGround is a 30 m ground plane under the machine.
	vmcFlatGround = `bpy.ops.mesh.primitive_plane_add(size=30, location=(2, 1, 0)); bpy.context.object.name = "Ground"`
	// vmcHillGround is the same ground made into a hill: 2 m down to its edges from the middle, where the machine
	// stands.
	vmcHillGround = `bpy.ops.mesh.primitive_grid_add(x_subdivisions=12, y_subdivisions=12, size=30, location=(2, 1, 0)); o = bpy.context.object; o.name = "Ground"
for v in o.data.vertices:
    v.co.z = -2.0 * min((v.co.x * v.co.x + v.co.y * v.co.y) / 225.0, 1.0)`
	// vmcGroundSign is no ground, and a 60 cm sign called Ground standing on the body.
	vmcGroundSign = `bpy.ops.mesh.primitive_plane_add(size=0.6, location=(1, 1, 1.4), rotation=(math.pi / 2, 0, 0)); bpy.context.object.name = "Ground"`
)

// vmcHeldParity checks a round's grid left out what Go says it does (vmcSubjectParts holding the frame's
// backdrops), and gives what it left out.
func vmcHeldParity(t *testing.T, l *VMCLedger, n int) (VMCFacts, []string) {
	t.Helper()
	f, err := l.Facts(n)
	if err != nil || f.Grid == nil {
		t.Fatalf("round %d's facts: %v", n, err)
	}
	if goSays := vmcHeldLeftOut(f, l.Rig.Grid.Backdrops); !slices.Equal(goSays, f.Grid.Backdrops) {
		t.Errorf("round %d: the grid left out %v, Go says %v", n, f.Grid.Backdrops, goSays)
	}
	return f, f.Grid.Backdrops
}

// A machine on a 30 m ground grows past a quarter of the ground's size: its grid is still measured, the ground
// held out as in round 0; the ground made into a hill stays out; its name given to a sign on the machine, the
// ground gone, the sign is measured.
func TestRealBlenderKeepsTheGroundOutOfTheGridAsTheMachineGrows(t *testing.T) {
	blender := vmcRealBlender(t)
	l := vmcGridInit(t, blender, vmcGroundMachine(5.5, vmcFlatGround), VMCRig{})
	if g := l.Rig.Grid; g == nil || !g.sameCubes(VMCGridFrame{Origin: [3]float64{0, 0, 0}, Cube: 5.5 / 16, Block: 8, Samples: 3}) {
		t.Fatalf("round 0's frame: %+v", l.Rig.Grid)
	}
	again, err := OpenVMC(l.Project, "")
	if err != nil {
		t.Fatal(err)
	}
	if again.Rig.Grid == nil || !slices.Equal(again.Rig.Grid.Backdrops, []string{"Ground"}) {
		t.Errorf("vmc.json's frame doesn't hold the ground out: %+v", again.Rig.Grid)
	}
	if _, left := vmcHeldParity(t, l, 0); !slices.Equal(left, []string{"Ground"}) {
		t.Errorf("round 0 left out %v", left)
	}

	// Round 1: the boom reaches to 8 m, so the machine is past a quarter of the ground: the rule alone would
	// take the ground in (and the grid would reach across 144 blocks).
	r := vmcGridRound(t, blender, l, vmcGroundMachine(8, vmcFlatGround), "make the boom longer")
	f, left := vmcHeldParity(t, l, 1)
	if vmcBackdrops(f.holding(nil))["Ground"] {
		t.Fatal("the machine didn't grow past the line: the rule alone leaves the ground out")
	}
	if f.Grid.Skipped != "" || len(f.Grid.Blocks) != 3 || !slices.Equal(left, []string{"Ground"}) || slices.Contains(f.Grid.Parts, "Ground") {
		t.Fatalf("round 1's grid: skipped %q, %d blocks, left out %v, parts %v", f.Grid.Skipped, len(f.Grid.Blocks), left, f.Grid.Parts)
	}
	if !r.CubesCompared || len(r.Cubes) != 1 || !slices.Equal(r.Cubes[0].After, []string{"Boom"}) || r.Cubes[0].Gained <= 0 || r.Cubes[0].Lost != 0 || r.Cubes[0].Lo[0] < 15 {
		t.Errorf("round 1's cubes: %v %+v", r.CubesCompared, r.Cubes)
	}
	if slices.ContainsFunc(r.Notes, func(n string) bool { return strings.Contains(n, "cube grid wasn't measured") }) {
		t.Errorf("round 1's notes: %v", r.Notes)
	}

	// Round 2: the ground made into a hill: not flat now, and still out. The machine didn't change: nothing did.
	r = vmcGridRound(t, blender, l, vmcGroundMachine(8, vmcHillGround), "make the ground a gentle hill")
	f, left = vmcHeldParity(t, l, 2)
	if p := vmcStParts(f.Parts)["Ground"]; vmcFlatPart(p) || f.Grid.Skipped != "" || !slices.Equal(left, []string{"Ground"}) {
		t.Fatalf("round 2: the ground flat %v, skipped %q, left out %v", vmcFlatPart(p), f.Grid.Skipped, left)
	}
	if !r.CubesCompared || len(r.Cubes) != 0 {
		t.Errorf("round 2's cubes: %v %+v", r.CubesCompared, r.Cubes)
	}

	// Round 3: the ground gone, its name on a sign standing on the body: no bigger than the rest, measured.
	r = vmcGridRound(t, blender, l, vmcGroundMachine(8, vmcGroundSign), "put a sign on the body")
	f, left = vmcHeldParity(t, l, 3)
	if f.Grid.Skipped != "" || len(left) != 0 || !slices.Contains(f.Grid.Parts, "Ground") {
		t.Fatalf("round 3's grid: skipped %q, left out %v, parts %v", f.Grid.Skipped, left, f.Grid.Parts)
	}
	if !r.CubesCompared || len(r.Cubes) != 1 || !slices.Contains(r.Cubes[0].After, "Ground") || r.Cubes[0].Hi[2] < 3 {
		t.Errorf("round 3's cubes: %v %+v", r.CubesCompared, r.Cubes)
	}
}

// The comparison and settling hold the ground out too, with real Blender: a body made taller takes the machine
// past a quarter of its 30 m ground, and the boom moved 8 mm that round is still a move (against the ground's
// 42 m it was noise, under 15.4 mm); asked to make the ground a hill, a model that also sinks the settled body
// 5 cm into it breaks the body's settlement (by the rule alone, it was "changed with the asked Ground").
func TestRealBlenderTheComparisonKeepsRoundZerosSizeAsTheMachineGrows(t *testing.T) {
	blender := vmcRealBlender(t)
	l := vmcGridInit(t, blender, vmcGroundBody(1, 0, 0.75, vmcFlatGround), VMCRig{})
	r1 := vmcGridRound(t, blender, l, vmcGroundBody(2, 0, 0.758, vmcFlatGround), "make the body a little taller")
	f0, err := l.Facts(0)
	if err != nil {
		t.Fatal(err)
	}
	f1, err := l.Facts(1)
	if err != nil {
		t.Fatal(err)
	}
	if !vmcBackdrops(f0.holding(nil))["Ground"] || vmcBackdrops(f1.holding(nil))["Ground"] {
		t.Fatalf("the machine didn't cross the line: round 0 %v, round 1 %v", vmcBackdrops(f0.holding(nil)), vmcBackdrops(f1.holding(nil)))
	}
	if s := vmcCompareScale(f0, f1); s > 8 || !vmcBackdrops(f1)["Ground"] {
		t.Errorf("round 1 is compared against %.2f m, its backdrops %v", s, vmcBackdrops(f1))
	}
	i := slices.IndexFunc(r1.Changes, func(c VMCChange) bool { return c.Part == "Boom" && c.Kind == "moved" })
	if i < 0 || r1.Changes[i].Asked || math.Abs(r1.Changes[i].Amount-0.008) > 0.001 {
		t.Fatalf("round 1 didn't see the boom's 8 mm move: %+v", r1.Changes)
	}

	r2 := vmcGridRound(t, blender, l, vmcGroundBody(2, -0.05, 0.758, vmcHillGround), "make the ground a gentle hill")
	f2, err := l.Facts(2)
	if err != nil {
		t.Fatal(err)
	}
	if s := vmcCompareScale(f1, f2); s > 8 || !vmcBackdrops(f2)["Ground"] {
		t.Errorf("round 2 is compared against %.2f m, its backdrops %v", s, vmcBackdrops(f2))
	}
	if len(r2.Broken) != 1 || r2.Broken[0].Part != "Body" || r2.Broken[0].Since != 1 {
		t.Errorf("round 2 broke %+v, want Body's settlement of round 1 (notes %v)", r2.Broken, r2.Notes)
	}
	if slices.ContainsFunc(r2.Notes, func(n string) bool { return strings.Contains(n, "with the asked Ground") }) {
		t.Errorf("round 2's notes: %v", r2.Notes)
	}
}

// A visual memory started before the frame kept its backdrops (its vmc.json's grid without them) holds out the
// ones round 0's facts say, from its next round, in its grid and its comparison.
func TestRealBlenderAVisualMemoryFromBeforeHoldsOutRoundZerosGround(t *testing.T) {
	blender := vmcRealBlender(t)
	l := vmcGridInit(t, blender, vmcGroundMachine(5.5, vmcFlatGround), VMCRig{})
	rig := filepath.Join(l.Dir, "vmc.json")
	var raw map[string]any
	if err := vmcReadJSON(rig, &raw); err != nil {
		t.Fatal(err)
	}
	grid, _ := raw["grid"].(map[string]any)
	if grid == nil {
		t.Fatalf("vmc.json's grid: %v", raw["grid"])
	}
	delete(grid, "backdrops")
	b, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rig, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if old, err := OpenVMC(l.Project, ""); err != nil || old.Rig.Grid == nil || old.Rig.Grid.Backdrops != nil {
		t.Fatalf("opened as one from before: %+v %v", old, err)
	}
	r := vmcGridRound(t, blender, l, vmcGroundMachine(8, vmcFlatGround), "make the boom longer")
	f, err := l.Facts(1)
	if err != nil || f.Grid == nil || f.Grid.Skipped != "" || !slices.Equal(f.Grid.Backdrops, []string{"Ground"}) || !r.CubesCompared || len(r.Cubes) != 1 {
		t.Errorf("round 1: %+v %v; cubes %v %+v", f.Grid, err, r.CubesCompared, r.Cubes)
	}
	if f0, err := l.Facts(0); err != nil || vmcCompareScale(f0, f) > 9 {
		t.Errorf("round 1 is compared against %.2f m (%v)", vmcCompareScale(f0, f), err)
	}
}

// The stand-in Blender's round 0 grid leaving a floor out: the frame keeps its name, in vmc.json.
func TestInitKeepsRoundZerosBackdropsWithTheFrame(t *testing.T) {
	t.Setenv("CHIMERA_TEST_BLENDER", vmcStandIn(t))
	proj := t.TempDir()
	parts, cells := vmcGridScene("A", false)
	parts = append(parts, vmcGridPart{"Floor", [2][3]float64{{-100, -100, 0}, {100, 100, 0}}})
	g := VMCGridFrame{Cube: 1, Block: 8, Samples: 3}
	grid := vmcTestGrid(g, cells)
	grid.Backdrops = []string{"Floor"}
	var ps, gps []map[string]any
	for _, p := range parts {
		ps = append(ps, map[string]any{"name": p.name, "box": p.box})
		gps = append(gps, map[string]any{"name": p.name, "render": true, "box": p.box})
	}
	scene, err := json.Marshal(map[string]any{"box": [2][3]float64{{0, 0, 0}, {16, 2, 3}}, "parts": ps, "grid_parts": gps, "grid": grid})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "build.py"), []byte("import bpy\n# scene: "+string(scene)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := InitVMC(context.Background(), proj, "", VMCRig{Subject: "build.py", Size: 64, Views: []VMCView{vmcOrthoView("blender-top", 32, 32)}})
	if err != nil {
		t.Fatal(err)
	}
	if fr := l.Rig.Grid; fr == nil || !fr.sameCubes(VMCGridFrame{Origin: [3]float64{0, 0, 0}, Cube: 1, Block: 8, Samples: 3}) || !slices.Equal(fr.Backdrops, []string{"Floor"}) {
		t.Fatalf("the frame: %+v", l.Rig.Grid)
	}
	b, err := os.ReadFile(filepath.Join(l.Dir, "vmc.json"))
	if err != nil || !strings.Contains(string(b), `"backdrops": [`) || !strings.Contains(string(b), `"Floor"`) {
		t.Errorf("vmc.json: %s %v", b, err)
	}
}
