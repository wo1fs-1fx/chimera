package main

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The cube grid sees a part in every cube its surface passes through (vmcCubesMeasure), so a thin part that no
// row of sample points crosses is still seen, and a part moving into a cube or out of one changes it: the
// regression study's handrails (tests/vmc/ab/REPORT-2.md, "What else turned up", 1).

// vmcTestTouchGrid is cells and the parts whose surfaces pass through cubes (touch) as a round's grid measured
// the way vmc_render.py measures it now, in frame g: every block a cube of either is in, and the blocks given.
func vmcTestTouchGrid(g VMCGridFrame, cells map[[3]int]vmcCell, touch map[[3]int][]string, blocks ...[3]int) *VMCGridFacts {
	in := map[[3]int]bool{}
	for _, b := range blocks {
		in[b] = true
	}
	var names []string
	for k, c := range cells {
		if c.part != "" {
			names = vmcAddName(names, c.part)
		}
		in[g.blockOf(k)] = true
	}
	for k, ps := range touch {
		for _, p := range ps {
			names = vmcAddName(names, p)
		}
		in[g.blockOf(k)] = true
	}
	slices.Sort(names)
	setOf := func(ps []string) []int {
		var ix []int
		for _, p := range ps {
			ix = append(ix, slices.Index(names, p)+1)
		}
		slices.Sort(ix)
		return slices.Compact(ix)
	}
	var sets [][]int
	for _, ps := range touch {
		if s := setOf(ps); len(s) > 0 && !slices.ContainsFunc(sets, func(o []int) bool { return slices.Equal(o, s) }) {
			sets = append(sets, s)
		}
	}
	slices.SortFunc(sets, slices.Compare)
	n := g.Block * g.Block * g.Block
	wide, wideSets := len(names) > 255, len(sets) > 255
	out := &VMCGridFacts{Origin: g.Origin, Cube: g.Cube, Block: g.Block, Samples: g.Samples, Parts: names, Measure: vmcCubesMeasure, Touches: sets}
	for _, b := range vmcCubeKeys(in) {
		fill, part, tch := make([]byte, n), make([]byte, n), make([]byte, n)
		if wide {
			part = make([]byte, 2*n)
		}
		if wideSets {
			tch = make([]byte, 2*n)
		}
		any := false
		for i := 0; i < n; i++ {
			x, rest := i%g.Block, i/g.Block
			y, z := rest%g.Block, rest/g.Block
			at := [3]int{b[0]*g.Block + x, b[1]*g.Block + y, b[2]*g.Block + z}
			if c, ok := cells[at]; ok && c.fill != 0 {
				any = true
				fill[i] = c.fill
				k := slices.Index(names, c.part) + 1
				if wide {
					binary.LittleEndian.PutUint16(part[2*i:], uint16(k))
				} else {
					part[i] = byte(k)
				}
			}
			if ps := touch[at]; len(ps) > 0 {
				any = true
				s := setOf(ps)
				k := slices.IndexFunc(sets, func(o []int) bool { return slices.Equal(o, s) }) + 1
				if wideSets {
					binary.LittleEndian.PutUint16(tch[2*i:], uint16(k))
				} else {
					tch[i] = byte(k)
				}
			}
		}
		blk := VMCGridBlock{At: b}
		if any {
			blk.Fill, blk.Part, blk.Touch = base64.StdEncoding.EncodeToString(fill), base64.StdEncoding.EncodeToString(part), base64.StdEncoding.EncodeToString(tch)
		}
		out.Blocks = append(out.Blocks, blk)
	}
	return out
}

// vmcTestTouchCubes is vmcTestTouchGrid read back.
func vmcTestTouchCubes(t *testing.T, g VMCGridFrame, cells map[[3]int]vmcCell, touch map[[3]int][]string, blocks ...[3]int) *vmcCubes {
	t.Helper()
	c, err := vmcCubesOf(VMCFacts{Grid: vmcTestTouchGrid(g, cells, touch, blocks...)})
	if err != nil || c == nil {
		t.Fatalf("the grid didn't read back: %v", err)
	}
	return c
}

// vmcTestRail is a frame holding the cubes x 0 to 3 at y 0, heights 0 and 1, by its samples (9 a cube), and a
// thin rail no sample point is inside, its surface passing through the cubes at height z.
func vmcTestRail(t *testing.T, z int) *vmcCubes {
	cells, touch := map[[3]int]vmcCell{}, map[[3]int][]string{}
	for x := 0; x < 4; x++ {
		for h := 0; h < 2; h++ {
			k := [3]int{x, 0, h}
			cells[k] = vmcCell{9, "Frame"}
			touch[k] = []string{"Frame"}
			if h == z {
				touch[k] = []string{"Frame", "Rail"}
			}
		}
	}
	return vmcTestTouchCubes(t, vmcTestFrame(), cells, touch)
}

func TestAGridSaysWhichPartsPassThroughEachCube(t *testing.T) {
	g := vmcTestFrame()
	cells := map[[3]int]vmcCell{{0, 0, 0}: {27, "Body"}, {1, 0, 0}: {vmcCubeSurface, "Rail"}, {5, 1, 0}: {4, "Body"}}
	touch := map[[3]int][]string{{0, 0, 0}: {"Body"}, {1, 0, 0}: {"Rail", "Body"}, {2, 0, 0}: {"Rail"}, {5, 1, 0}: {"Body"}}
	c := vmcTestTouchCubes(t, g, cells, touch)
	if c.measure != vmcCubesMeasure {
		t.Errorf("measured the %d way", c.measure)
	}
	for k, want := range cells {
		if got := c.cell(k); got != want {
			t.Errorf("cube %v: %+v, want %+v", k, got, want)
		}
	}
	// A cube only a part's surface reaches, no sample inside: no fill, but the part is there.
	if c.cell([3]int{2, 0, 0}) != (vmcCell{}) || c.touching([3]int{2, 0, 0}) != "Rail" {
		t.Errorf("the rail's cube with no fill: %+v %q", c.cell([3]int{2, 0, 0}), c.touching([3]int{2, 0, 0}))
	}
	if got := vmcTouchNames(c.touching([3]int{1, 0, 0})); !slices.Equal(got, []string{"Body", "Rail"}) {
		t.Errorf("both parts' surfaces, in order: %q", got)
	}
	if c.touching([3]int{3, 0, 0}) != "" || vmcTouchNames("") != nil {
		t.Error("a cube no surface passes through names a part")
	}
	// The union of what's in two grids takes in a cube only a surface reaches.
	if u := vmcCubesUnion(c, nil); !u[[3]int{2, 0, 0}] || len(u) != 4 {
		t.Errorf("the cubes with something in them: %v", u)
	}
	// Past 255 sets of parts, a cube's set takes two bytes.
	many := map[[3]int][]string{}
	for i := 0; i < 300; i++ {
		many[[3]int{i % 20, i / 20, 0}] = []string{"P" + string(rune('A'+i%26)) + string(rune('a'+i/26)), "Q"}
	}
	wide := vmcTestTouchCubes(t, g, nil, many)
	for k, want := range many {
		if got := vmcTouchNames(wide.touching(k)); !slices.Equal(got, want) {
			t.Fatalf("300 sets: cube %v is %q, want %q", k, got, want)
		}
	}
	// What isn't as Chimera writes it is refused, with words.
	bad := func(why string, edit func(*VMCGridFacts)) {
		t.Helper()
		f := vmcTestTouchGrid(g, cells, touch)
		edit(f)
		if c, err := vmcCubesOf(VMCFacts{Grid: f}); err == nil || c != nil {
			t.Errorf("%s: read as %v", why, c)
		}
	}
	bad("sets of parts on a grid of the first measure", func(f *VMCGridFacts) { f.Measure = 0 })
	bad("a block's sets on a grid of the first measure", func(f *VMCGridFacts) {
		f.Measure, f.Touches = 0, nil
		for i := range f.Blocks {
			f.Blocks[i].Touch = ""
		}
		f.Blocks[0].Touch = base64.StdEncoding.EncodeToString(make([]byte, g.Block*g.Block*g.Block))
	})
	bad("a measure this Chimera doesn't know", func(f *VMCGridFacts) { f.Measure = 7 })
	bad("a set out of order", func(f *VMCGridFacts) { f.Touches[len(f.Touches)-1] = []int{2, 1} })
	bad("a part named twice in a set", func(f *VMCGridFacts) { f.Touches[0] = []int{1, 1} })
	bad("an empty set", func(f *VMCGridFacts) { f.Touches[0] = nil })
	bad("a part it doesn't have", func(f *VMCGridFacts) { f.Touches[0] = []int{len(f.Parts) + 1} })
	bad("a block's sets cut short", func(f *VMCGridFacts) { f.Blocks[0].Touch = base64.StdEncoding.EncodeToString([]byte{1}) })
	bad("a block's sets not base64", func(f *VMCGridFacts) { f.Blocks[0].Touch = "%%" })
	bad("a cube naming a set past them", func(f *VMCGridFacts) {
		b := make([]byte, 64)
		b[0] = byte(len(f.Touches) + 1)
		f.Blocks[0].Touch = base64.StdEncoding.EncodeToString(b)
	})
	// A grid of the first measure still reads as it did: no part's surface named.
	old, err := vmcCubesOf(VMCFacts{Grid: vmcTestGrid(g, cells)})
	if err != nil || old.measure != 0 || len(old.touch) != 0 || old.cell([3]int{0, 0, 0}) != (vmcCell{27, "Body"}) {
		t.Errorf("a grid of the first measure: %v %+v", err, old)
	}
}

func TestAPartMovingIntoOrOutOfACubeIsAChange(t *testing.T) {
	g := vmcTestFrame()
	a, b := vmcTestRail(t, 0), vmcTestRail(t, 1)
	thr := b.threshold()
	// The frame's samples are as they were: only the rail moved, 1 m up, and every cube it left or reached
	// changed, though no sample point was ever inside it.
	for x := 0; x < 4; x++ {
		for h := 0; h < 2; h++ {
			k := [3]int{x, 0, h}
			if vmcFillChanged(a.cell(k).fill, b.cell(k).fill, thr) || !vmcCubeChanged(a, b, k, thr) || vmcCubeAsWas(a, b, k, thr) {
				t.Errorf("cube %v: fill changed %v, changed %v", k, vmcFillChanged(a.cell(k).fill, b.cell(k).fill, thr), vmcCubeChanged(a, b, k, thr))
			}
			if !vmcCubeAsWas(a, a, k, thr) {
				t.Errorf("cube %v isn't as it was in the same grid", k)
			}
		}
	}
	rs := vmcCubesCompare(a, b)
	if len(rs) != 1 || rs[0].Cubes != 8 || rs[0].Gained != 0 || rs[0].Lost != 0 || rs[0].Way != [3]float64{0, 0, 1} {
		t.Fatalf("what changed: %+v", rs)
	}
	// The rail is named first: it moved, and the frame only holds the cubes.
	if !slices.Equal(rs[0].Before, []string{"Rail", "Frame"}) || !slices.Equal(rs[0].After, []string{"Rail", "Frame"}) {
		t.Errorf("its parts: before %v, after %v", rs[0].Before, rs[0].After)
	}
	if words := vmcCubesRegionWords(g, rs[0]); words != "8 cubes around Rail and Frame (x 0 to 4 m, y 0 to 1 m, height 0 to 2 m): where a part's surface was or is, going up" {
		t.Errorf("in words: %q", words)
	}
	// A thick part reaching into a cube another fills: its fill unchanged, the cube changed all the same.
	full := map[[3]int]vmcCell{{0, 0, 0}: {27, "Boom"}}
	in := vmcTestTouchCubes(t, g, full, map[[3]int][]string{{0, 0, 0}: {"Stick"}})
	out := vmcTestTouchCubes(t, g, full, nil, [3]int{0, 0, 0})
	if !vmcCubeChanged(out, in, [3]int{0, 0, 0}, thr) {
		t.Error("the stick reaching into the boom's cube isn't a change")
	}
	if rs := vmcCubesCompare(out, in); len(rs) != 1 || !slices.Equal(rs[0].After, []string{"Stick", "Boom"}) || !slices.Equal(rs[0].Before, []string{"Boom"}) {
		t.Errorf("the stick reaching in: %+v", rs)
	}
	// A thick part's surface reaching a cube no sample of it is in, and leaving it: a change, though neither
	// round's grid holds anything there.
	grazed := vmcTestTouchCubes(t, g, full, map[[3]int][]string{{1, 0, 0}: {"Stick"}})
	if grazed.cell([3]int{1, 0, 0}) != (vmcCell{}) {
		t.Fatalf("the grazed cube holds %+v", grazed.cell([3]int{1, 0, 0}))
	}
	for _, pair := range [][2]*vmcCubes{{out, grazed}, {grazed, out}} {
		if rs := vmcCubesCompare(pair[0], pair[1]); len(rs) != 1 || rs[0].Lo != [3]int{1, 0, 0} || rs[0].Cubes != 1 {
			t.Errorf("a cube only a surface reaches: %+v", rs)
		}
	}
	// A grid alone says nothing of what moved: its cubes' parts only.
	if got := vmcCubesPartsIn([][3]int{{0, 0, 0}, {1, 0, 0}}, b); !slices.Equal(got, []string{"Frame"}) {
		t.Errorf("one grid's parts: %v", got)
	}
	if got := vmcCubesPartsIn([][3]int{{0, 0, 0}, {1, 0, 0}}, b, a); !slices.Equal(got, []string{"Rail", "Frame"}) {
		t.Errorf("two grids' parts: %v", got)
	}
}

func TestAThinPartsBackAndForthIsSeenByItsCubes(t *testing.T) {
	// The rail at height 0, 1, 0, 1: in cubes the frame's samples hold, unchanged; only its surface moves.
	var rs []vmcCubesRound
	for n, z := range []int{0, 1, 0, 1} {
		rs = append(rs, vmcCubesRound{n: n, cubes: vmcTestRail(t, z)})
	}
	if bf := vmcCubesBackForth(rs[:1], rs[1].cubes, 1, nil); len(bf) != 0 {
		t.Errorf("round 1: %+v", bf)
	}
	for n, want := range map[int][2]int{2: {0, 1}, 3: {1, 2}} {
		bf := vmcCubesBackForth(rs[:n], rs[n].cubes, n, nil)
		if len(bf) != 1 || bf[0].Back != want[0] || bf[0].Times != want[1] || bf[0].Cubes != 8 || len(bf[0].Parts) == 0 || bf[0].Parts[0] != "Rail" || bf[0].Asked {
			t.Errorf("round %d: %+v", n, bf)
		}
	}
	// Asked about the rail, it went back as asked.
	if bf := vmcCubesBackForth(rs[:2], rs[2].cubes, 2, []string{"Rail"}); len(bf) != 1 || !bf[0].Asked {
		t.Errorf("asked: %+v", bf)
	}
}

func TestRoundsMeasuredTwoWaysArentCompared(t *testing.T) {
	g := vmcTestFrame()
	cells := vmcTestBox(nil, "Base", [3]int{0, 0, 0}, [3]int{3, 1, 0})
	old := vmcTestCubes(t, g, cells)
	now := vmcTestTouchCubes(t, g, cells, nil, [3]int{0, 0, 0})
	if old.same(now) || now.same(old) || !now.same(now) {
		t.Error("two measures read as one")
	}
	if rs := vmcCubesCompare(old, now); rs != nil {
		t.Errorf("compared across measures: %+v", rs)
	}
	// In a back and forth's rounds, a grid of another measure isn't one of them.
	if bf := vmcCubesBackForth([]vmcCubesRound{{0, old}, {1, now}}, now, 2, nil); bf != nil {
		t.Errorf("back and forth across measures: %+v", bf)
	}
}

// Through snaps (the stand-in Blender writing the grid as given): a visual memory whose rounds were measured
// the first way goes on with rounds measured the new way, says so once, and compares the new ones only among
// themselves.
func TestAVisualMemoryMeasuredTheFirstWayGoesOnMeasuredTheNewWay(t *testing.T) {
	proj, l := vmcGridLedger(t) // round 0: the lift at height 1, measured the first way
	snapWith := func(way string, words string) VMCRound {
		t.Helper()
		parts, cells := vmcGridScene(way, false)
		touch := map[[3]int][]string{}
		for k, c := range cells {
			touch[k] = []string{c.part}
		}
		vmcWriteGridScriptFacts(t, proj, parts, vmcTestTouchGrid(VMCGridFrame{Cube: 1, Block: 8, Samples: 3}, cells, touch))
		r, err := l.Snap(context.Background(), VMCSnapOpts{Asked: VMCAsked{Words: words}})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := snapWith("B", "tidy it up")
	if r.CubesCompared || len(r.Cubes) != 0 || !slices.Contains(r.Notes, "The cube grid was measured a new way this round (it now sees a part in every cube its surface passes through), so its cubes weren't compared with round 0's.") {
		t.Fatalf("round 1: compared %v, %+v, notes %q", r.CubesCompared, r.Cubes, r.Notes)
	}
	// Back to round 0's way: round 0 was measured the first way, so it isn't gone back to.
	r = snapWith("A", "tidy it up")
	if !r.CubesCompared || len(r.Cubes) != 1 || len(r.BackAndForth) != 0 || slices.ContainsFunc(r.Notes, func(n string) bool { return strings.Contains(n, "a new way") }) {
		t.Fatalf("round 2: compared %v, %+v, back and forth %+v, notes %q", r.CubesCompared, r.Cubes, r.BackAndForth, r.Notes)
	}
	r = snapWith("B", "tidy it up")
	if len(r.BackAndForth) != 1 || r.BackAndForth[0].Back != 1 {
		t.Errorf("round 3: %+v", r.BackAndForth)
	}
	md, err := os.ReadFile(l.LedgerMDPath())
	if err != nil || !strings.Contains(string(md), "A part is seen in every cube its surface passes through; a piece thinner than the 0.33 m between sample points is counted by its surface alone.") {
		t.Errorf("ledger.md: %v\n%s", err, md)
	}
}

// vmcWriteGridScriptFacts is vmcWriteGridScript with the grid as given.
func vmcWriteGridScriptFacts(t *testing.T, proj string, parts []vmcGridPart, grid *VMCGridFacts) {
	t.Helper()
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
}

func TestASpaceKeptEmptyWhileTheGridWasMeasuredTheFirstWay(t *testing.T) {
	g := vmcTestFrame()
	forks := vmcTestBox(vmcTestBox(nil, "Fork_L", [3]int{0, 0, 0}, [3]int{3, 0, 0}), "Fork_R", [3]int{0, 3, 0}, [3]int{3, 3, 0})
	measured := func(extra map[[3]int]vmcCell, touch map[[3]int][]string) VMCFacts {
		cells := map[[3]int]vmcCell{}
		for k, v := range forks {
			cells[k] = v
		}
		for k, v := range extra {
			cells[k] = v
		}
		return VMCFacts{Units: "m", Grid: vmcTestTouchGrid(g, cells, touch)}
	}
	// Kept while the grid was measured the first way, when a thin chain lying in it fell between the samples.
	space := func(state string) []VMCSettled {
		return []VMCSettled{{Part: "empty:gap", Since: 1, Request: "keep the gap clear", By: "hand", State: state,
			Empty: &VMCEmptySpace{Name: "gap", Box: [2][3]float64{{0, 1, 0}, {4, 3, 1}}}}}
	}
	chain := map[[3]int]vmcCell{{1, 1, 0}: {vmcCubeSurface, "Chain"}, {2, 1, 0}: {vmcCubeSurface, "Chain"}}
	chainTouch := map[[3]int][]string{{1, 1, 0}: {"Chain"}, {2, 1, 0}: {"Chain"}}
	empties := space("holds")
	r := VMCRound{N: 4}
	vmcCheckEmpties(empties, &r, measured(chain, chainTouch))
	sp := empties[0].Empty
	if len(r.Broken) != 0 || empties[0].State != "holds" || sp.Measure != vmcCubesMeasure || sp.Cubes == "" {
		t.Fatalf("the first round measured the new way: broken %+v, %+v", r.Broken, empties[0])
	}
	if !slices.Contains(r.Notes, `The cube grid was measured a new way this round, and it sees Chain in 2 cubes of the space kept empty "gap", which the earlier way could miss: they're left out of the space.`) {
		t.Errorf("notes: %q", r.Notes)
	}
	if cubes := vmcEmptyCubes(g, *sp); len(cubes) != 6 || slices.Contains(cubes, [3]int{1, 1, 0}) || slices.Contains(cubes, [3]int{2, 1, 0}) {
		t.Errorf("the space's cubes now: %v", cubes)
	}
	if !vmcEmptySpaceOK(empties[0]) {
		t.Error("the space isn't as Chimera writes it")
	}
	// Measured the new way from then on: the chain where it was holds; a crate in the rest breaks it.
	r = VMCRound{N: 5}
	vmcCheckEmpties(empties, &r, measured(chain, chainTouch))
	if len(r.Broken) != 0 || len(r.Notes) != 0 {
		t.Errorf("the next round: %+v %q", r.Broken, r.Notes)
	}
	crate := map[[3]int]vmcCell{{1, 2, 0}: {27, "Crate"}}
	for k, v := range chain {
		crate[k] = v
	}
	r = VMCRound{N: 6}
	vmcCheckEmpties(empties, &r, measured(crate, chainTouch))
	if len(r.Broken) != 1 || r.Broken[0].Change != "Crate, 1 cube, 1.00 m3" || !r.Broken[0].Filled {
		t.Errorf("the crate: %+v", r.Broken)
	}
	// A crate pushed in as the grid's measure changed breaks it all the same: sample points inside a part are
	// counted alike both ways. The chain's cubes are left out, as before.
	empties = space("holds")
	r = VMCRound{N: 4}
	vmcCheckEmpties(empties, &r, measured(crate, chainTouch))
	if len(r.Broken) != 1 || r.Broken[0].Change != "Crate, 1 cube, 1.00 m3" || len(vmcEmptyCubes(g, *empties[0].Empty)) != 6 {
		t.Errorf("the crate as the measure changed: %+v, %d cubes kept empty", r.Broken, len(vmcEmptyCubes(g, *empties[0].Empty)))
	}
	if !slices.Contains(r.Notes, `The cube grid was measured a new way this round, and it sees Chain in 2 cubes of the space kept empty "gap", which the earlier way could miss: they're left out of the space.`) {
		t.Errorf("notes: %q", r.Notes)
	}
	// A space that was broken stays broken, whatever the new way sees.
	empties = space("broken")
	r = VMCRound{N: 4}
	vmcCheckEmpties(empties, &r, measured(chain, chainTouch))
	if len(r.Broken) != 1 || r.Broken[0].Filled || empties[0].Empty.Cubes != "" || empties[0].Empty.Measure != vmcCubesMeasure {
		t.Errorf("broken before: %+v %+v", r.Broken, empties[0].Empty)
	}
	// Kept by hand in a round measured the new way, a space is of that measure.
	var s VMCSettledFile
	if err := vmcKeepEmptyHand(&s, &g, 2, measured(nil, nil), "gap", &[2][3]float64{{0, 1, 0}, {4, 3, 1}}, nil, ""); err != nil || s.Settled[0].Empty.Measure != vmcCubesMeasure {
		t.Errorf("kept the new way: %v %+v", err, s.Settled)
	}
	bad := space("holds")[0]
	bad.Empty.Measure = 9
	if vmcEmptySpaceOK(bad) {
		t.Error("a space of a measure Chimera doesn't write is kept")
	}
}

func TestTheMapsSayWhatASurfaceOnlyCubeIs(t *testing.T) {
	c := vmcTestRail(t, 1)
	if got := vmcCubesMapWords(c, nil); !strings.Contains(got, "# full, + partly full, . empty, s a thin or open part's surface only.\n") {
		t.Errorf("the map:\n%s", got)
	}
}
