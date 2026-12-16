package main

import (
	"encoding/base64"
	"encoding/binary"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// vmcTestFrame is a frame of 1 m cubes from the origin, blocks of 4 a side and 27 samples a cube: small
// numbers, easy sums.
func vmcTestFrame() VMCGridFrame {
	return VMCGridFrame{Origin: [3]float64{0, 0, 0}, Cube: 1, Block: 4, Samples: 3}
}

// vmcTestGrid is cells as a round's measure of the grid in frame g, as vmc_render.py writes it: every block a
// cell is in, and the blocks given (measured, empty).
func vmcTestGrid(g VMCGridFrame, cells map[[3]int]vmcCell, blocks ...[3]int) *VMCGridFacts {
	in := map[[3]int]bool{}
	for _, b := range blocks {
		in[b] = true
	}
	var names []string
	for _, c := range cells {
		if c.part != "" {
			names = vmcAddName(names, c.part)
		}
	}
	slices.Sort(names)
	for k := range cells {
		in[g.blockOf(k)] = true
	}
	n := g.Block * g.Block * g.Block
	wide := len(names) > 255
	out := &VMCGridFacts{Origin: g.Origin, Cube: g.Cube, Block: g.Block, Samples: g.Samples, Parts: names}
	for _, b := range vmcCubeKeys(in) {
		fill := make([]byte, n)
		part := make([]byte, n)
		if wide {
			part = make([]byte, 2*n)
		}
		any := false
		for i := 0; i < n; i++ {
			x, rest := i%g.Block, i/g.Block
			y, z := rest%g.Block, rest/g.Block
			c, ok := cells[[3]int{b[0]*g.Block + x, b[1]*g.Block + y, b[2]*g.Block + z}]
			if !ok || c.fill == 0 {
				continue
			}
			any = true
			fill[i] = c.fill
			k := slices.Index(names, c.part) + 1
			if wide {
				binary.LittleEndian.PutUint16(part[2*i:], uint16(k))
			} else {
				part[i] = byte(k)
			}
		}
		blk := VMCGridBlock{At: b}
		if any {
			blk.Fill, blk.Part = base64.StdEncoding.EncodeToString(fill), base64.StdEncoding.EncodeToString(part)
		}
		out.Blocks = append(out.Blocks, blk)
	}
	return out
}

// vmcTestCubes is cells as a grid read back (vmcTestGrid, then vmcCubesOf).
func vmcTestCubes(t *testing.T, g VMCGridFrame, cells map[[3]int]vmcCell, blocks ...[3]int) *vmcCubes {
	t.Helper()
	c, err := vmcCubesOf(VMCFacts{Grid: vmcTestGrid(g, cells, blocks...)})
	if err != nil || c == nil {
		t.Fatalf("the grid didn't read back: %v", err)
	}
	return c
}

// vmcTestBox is a box of full cubes of part, lo to hi.
func vmcTestBox(cells map[[3]int]vmcCell, part string, lo, hi [3]int) map[[3]int]vmcCell {
	if cells == nil {
		cells = map[[3]int]vmcCell{}
	}
	for z := lo[2]; z <= hi[2]; z++ {
		for y := lo[1]; y <= hi[1]; y++ {
			for x := lo[0]; x <= hi[0]; x++ {
				cells[[3]int{x, y, z}] = vmcCell{fill: 27, part: part}
			}
		}
	}
	return cells
}

func TestTheCubeGridsFrameIsRoundZerosLowCornerAndASixteenthOfItsLongestSide(t *testing.T) {
	part := func(name string, lo, hi [3]float64) VMCPart {
		return VMCPart{Name: name, Render: true, Box: [2][3]float64{lo, hi}}
	}
	f := VMCFacts{Units: "m", Parts: []VMCPart{
		part("Body", [3]float64{-1.8, -1.2, 0}, [3]float64{5.6, 1.2, 3.1}),
		part("Cab", [3]float64{0, 0.3, 1.3}, [3]float64{1.4, 1.2, 3}),
		part("Floor", [3]float64{-300, -300, 0}, [3]float64{300, 300, 0}),   // a backdrop: left out
		{Name: "Hidden", Box: [2][3]float64{{-50, -50, -50}, {50, 50, 50}}}, // doesn't render: left out
	}}
	g, err := vmcGridFrameFor(f, 0)
	if err != nil || g == nil {
		t.Fatalf("no frame: %v", err)
	}
	if g.Origin != [3]float64{-1.8, -1.2, 0} || math.Abs(g.Cube-7.4/16) > 1e-12 || g.Block != 8 || g.Samples != 3 {
		t.Errorf("the frame: %+v", *g)
	}
	if got := g.blocksFor([2][3]float64{{-1.8, -1.2, 0}, {5.6, 1.2, 3.1}}); got != 2 {
		t.Errorf("round 0 reaches %d blocks, want 2 (its longest side is two blocks of 8 cubes)", got)
	}
	// A cube given by hand.
	if g, err = vmcGridFrameFor(f, 0.5); err != nil || g.Cube != 0.5 || g.Origin != [3]float64{-1.8, -1.2, 0} {
		t.Errorf("--cube 0.5: %+v %v", g, err)
	}
	// One so small round 0 already reaches past the blocks a round measures is refused, saying a size that works.
	if _, err = vmcGridFrameFor(f, 0.01); err == nil || !strings.Contains(err.Error(), "give a bigger cube") || !strings.Contains(err.Error(), "past the 64 a round measures") {
		t.Errorf("a 1 cm cube: %v", err)
	}
	// Nothing that renders: no grid.
	if g, err = vmcGridFrameFor(VMCFacts{Units: "m", Parts: []VMCPart{{Name: "Hidden", Box: [2][3]float64{{0, 0, 0}, {1, 1, 1}}}}}, 0); g != nil || err != nil {
		t.Errorf("nothing renders: %+v %v", g, err)
	}
}

func TestAVisualMemorysGridIsCheckedWhenItsRead(t *testing.T) {
	good := VMCGridFrame{Origin: [3]float64{-1, 0, 0}, Cube: 0.5, Block: 8, Samples: 3}
	if err := vmcCheckGridFrame(&good, "blend"); err != nil {
		t.Fatalf("a good grid: %v", err)
	}
	if err := vmcCheckGridFrame(nil, "page"); err != nil {
		t.Fatalf("no grid on a page: %v", err)
	}
	for _, c := range []struct {
		why  string
		g    VMCGridFrame
		kind string
	}{
		{"an origin that's no number", VMCGridFrame{Origin: [3]float64{math.NaN(), 0, 0}, Cube: 0.5, Block: 8, Samples: 3}, "blend"},
		{"an origin out of reach", VMCGridFrame{Origin: [3]float64{0, 0, 1e12}, Cube: 0.5, Block: 8, Samples: 3}, "blend"},
		{"a cube of no size", VMCGridFrame{Cube: 0, Block: 8, Samples: 3}, "blend"},
		{"a cube below zero", VMCGridFrame{Cube: -1, Block: 8, Samples: 3}, "blend"},
		{"an endless cube", VMCGridFrame{Cube: math.Inf(1), Block: 8, Samples: 3}, "blend"},
		{"blocks of no cubes", VMCGridFrame{Cube: 1, Block: 0, Samples: 3}, "blend"},
		{"blocks too big", VMCGridFrame{Cube: 1, Block: 99, Samples: 3}, "blend"},
		{"no samples", VMCGridFrame{Cube: 1, Block: 8, Samples: 0}, "blend"},
		{"more samples than a byte holds", VMCGridFrame{Cube: 1, Block: 8, Samples: 7}, "script"},
		{"a page with a grid", good, "page"},
		{"a picture with a grid", good, "picture"},
	} {
		if err := vmcCheckGridFrame(&c.g, c.kind); err == nil {
			t.Errorf("%s: no error", c.why)
		}
	}
	// On every load, as the rest of vmc.json: a ledger whose grid was changed by hand isn't used.
	rig := VMCRig{Version: 1, Kind: "blend", Subject: "scene.blend", Views: []VMCView{{Name: "blender-top", Kind: "ortho"}}, Passes: []string{"clay"},
		Grid: &VMCGridFrame{Origin: [3]float64{0, 0, 0}, Cube: -2, Block: 8, Samples: 3}}
	if err := vmcCheckLoadedRig(&rig); err == nil || !strings.Contains(err.Error(), "cube grid") {
		t.Errorf("a loaded rig with a bad grid: %v", err)
	}
	rig.Grid = &good
	if err := vmcCheckLoadedRig(&rig); err != nil {
		t.Errorf("a loaded rig with a good grid: %v", err)
	}
	proj := t.TempDir()
	rig.Grid = &VMCGridFrame{Cube: 1, Block: 8, Samples: 40}
	vmcWriteJSONFile(t, filepath.Join(proj, ".vmc", "vmc.json"), rig)
	if _, err := OpenVMC(proj, ""); err == nil || !strings.Contains(err.Error(), "isn't as Chimera writes it") {
		t.Errorf("opening a ledger with a bad grid: %v", err)
	}
}

func TestAGridIsReadCubeByCube(t *testing.T) {
	g := vmcTestFrame()
	cells := map[[3]int]vmcCell{
		{0, 0, 0}:   {27, "Body"},
		{3, 3, 3}:   {9, "Body"},
		{-1, 0, 0}:  {27, "Tail"},             // below the origin: block -1
		{5, -2, 1}:  {vmcCubeSurface, "Sign"}, // an open part's surface
		{4, 0, 0}:   {1, "Body"},
		{-4, -4, 0}: {2, "Tail"},
	}
	c := vmcTestCubes(t, g, cells, [3]int{0, 0, 1})
	for k, want := range cells {
		if got := c.cell(k); got != want {
			t.Errorf("cube %v: %+v, want %+v", k, got, want)
		}
	}
	if c.cell([3]int{1, 1, 1}) != (vmcCell{}) || c.cell([3]int{100, 0, 0}) != (vmcCell{}) {
		t.Error("an empty cube, or one outside every block, isn't empty")
	}
	if !c.blocks[[3]int{0, 0, 1}] || !c.blocks[[3]int{-1, 0, 0}] || !c.blocks[[3]int{1, -1, 0}] || !c.blocks[[3]int{-1, -1, 0}] || len(c.blocks) != 6 {
		t.Errorf("the blocks measured: %v", c.blocks)
	}
	if c.threshold() != 3 {
		t.Errorf("a change counts from %d samples of 27, want 3", c.threshold())
	}
	// Past 255 parts, a cube's part takes two bytes.
	many := map[[3]int]vmcCell{}
	for i := 0; i < 300; i++ {
		many[[3]int{i % 20, i / 20, 0}] = vmcCell{27, "P" + strings.Repeat("x", i%7) + string(rune('A'+i%26)) + string(rune('a'+i/26))}
	}
	wide := vmcTestCubes(t, g, many)
	for k, want := range many {
		if wide.cell(k) != want {
			t.Fatalf("a grid of 300 parts: cube %v is %+v, want %+v", k, wide.cell(k), want)
		}
	}
	// What can't be read is refused, with words; a grid that wasn't measured says why.
	bad := func(why string, edit func(*VMCGridFacts)) {
		t.Helper()
		f := vmcTestGrid(g, map[[3]int]vmcCell{{0, 0, 0}: {27, "Body"}})
		edit(f)
		if c, err := vmcCubesOf(VMCFacts{Grid: f}); err == nil || c != nil {
			t.Errorf("%s: read as %v", why, c)
		}
	}
	bad("fill too short", func(f *VMCGridFacts) { f.Blocks[0].Fill = base64.StdEncoding.EncodeToString([]byte{1, 2}) })
	bad("fill not base64", func(f *VMCGridFacts) { f.Blocks[0].Fill = "%%%" })
	bad("a part for no cube", func(f *VMCGridFacts) { f.Blocks[0].Part = base64.StdEncoding.EncodeToString(make([]byte, 10)) })
	bad("more samples than a cube has", func(f *VMCGridFacts) {
		b := make([]byte, 64)
		b[0] = 28
		f.Blocks[0].Fill = base64.StdEncoding.EncodeToString(b)
	})
	bad("a part that isn't in the table", func(f *VMCGridFacts) {
		b := make([]byte, 64)
		b[0] = 5
		f.Blocks[0].Part = base64.StdEncoding.EncodeToString(b)
	})
	bad("a block twice", func(f *VMCGridFacts) { f.Blocks = append(f.Blocks, f.Blocks[0]) })
	bad("a frame that isn't one", func(f *VMCGridFacts) { f.Cube = math.NaN() })
	if c, err := vmcCubesOf(VMCFacts{Grid: &VMCGridFacts{Origin: g.Origin, Cube: 1, Block: 4, Samples: 3, Skipped: "it took too long"}}); c != nil || err == nil || err.Error() != "it took too long" {
		t.Errorf("a grid that wasn't measured: %v %v", c, err)
	}
	if c, err := vmcCubesOf(VMCFacts{}); c != nil || err != nil {
		t.Errorf("facts with no grid: %v %v", c, err)
	}
}

func TestCubesThatChangedAreJoinedFaceToFace(t *testing.T) {
	g := vmcTestFrame()
	base := vmcTestBox(nil, "Base", [3]int{0, 0, 0}, [3]int{3, 1, 0})
	was := vmcTestBox(vmcTestBox(nil, "Base", [3]int{0, 0, 0}, [3]int{3, 1, 0}), "Lift", [3]int{0, 0, 1}, [3]int{1, 1, 1})
	now := vmcTestBox(vmcTestBox(nil, "Base", [3]int{0, 0, 0}, [3]int{3, 1, 0}), "Lift", [3]int{0, 0, 2}, [3]int{1, 1, 2})
	now[[3]int{3, 1, 0}] = vmcCell{25, "Base"}  // 2 samples less: under the threshold, no change
	now[[3]int{6, 6, 0}] = vmcCell{14, "Crate"} // a cube alone, half filled: its own place
	now[[3]int{7, 7, 1}] = vmcCell{27, "Crate"} // touching it only at a corner: another place
	_ = base
	regions := vmcCubesCompare(vmcTestCubes(t, g, was), vmcTestCubes(t, g, now))
	if len(regions) != 3 {
		t.Fatalf("%d places: %+v", len(regions), regions)
	}
	lift := regions[0]
	if lift.Cubes != 8 || lift.Lo != [3]int{0, 0, 1} || lift.Hi != [3]int{1, 1, 2} {
		t.Errorf("the lift's place: %+v", lift)
	}
	if math.Abs(lift.Gained-4) > 1e-9 || math.Abs(lift.Lost-4) > 1e-9 {
		t.Errorf("the lift: %v m3 filled, %v emptied, want 4 and 4", lift.Gained, lift.Lost)
	}
	if lift.Way != [3]float64{0, 0, 1} {
		t.Errorf("the lift went %v, want 1 m up", lift.Way)
	}
	if !slices.Equal(lift.Before, []string{"Lift"}) || !slices.Equal(lift.After, []string{"Lift"}) || !slices.Equal(lift.Blocks, [][3]int{{0, 0, 0}}) {
		t.Errorf("the lift's parts and blocks: %+v", lift)
	}
	if words := vmcCubesRegionWords(g, lift); words != "8 cubes around Lift (x 0 to 2 m, y 0 to 2 m, height 1 to 3 m): 4.00 m3 filled, 4.00 m3 emptied, going up" {
		t.Errorf("the lift in words: %q", words)
	}
	// Of the two lone cubes, the fuller first.
	full, crate := regions[1], regions[2]
	if full.Lo != [3]int{7, 7, 1} || math.Abs(full.Gained-1) > 1e-9 {
		t.Errorf("the full crate cube: %+v", full)
	}
	if crate.Cubes != 1 || crate.Lo != [3]int{6, 6, 0} || math.Abs(crate.Gained-14.0/27) > 1e-6 || crate.Lost != 0 || crate.Way != ([3]float64{}) || !slices.Equal(crate.Blocks, [][3]int{{1, 1, 0}}) {
		t.Errorf("the half-filled crate cube: %+v", crate)
	}
	// An open part's surface: a cube it appears in or leaves is a change; a little more or less isn't.
	a := map[[3]int]vmcCell{{0, 0, 0}: {vmcCubeSurface, "Sign"}, {1, 0, 0}: {vmcCubeSurface, "Sign"}, {2, 0, 0}: {2, "Box"}}
	b := map[[3]int]vmcCell{{1, 0, 0}: {1, "Box"}, {2, 0, 0}: {vmcCubeSurface, "Sign"}, {3, 0, 0}: {vmcCubeSurface, "Sign"}}
	rs := vmcCubesCompare(vmcTestCubes(t, g, a), vmcTestCubes(t, g, b))
	got := map[[3]int]bool{}
	for _, r := range rs {
		for x := r.Lo[0]; x <= r.Hi[0]; x++ {
			got[[3]int{x, 0, 0}] = true
		}
	}
	if !got[[3]int{0, 0, 0}] || got[[3]int{1, 0, 0}] || got[[3]int{2, 0, 0}] || !got[[3]int{3, 0, 0}] {
		t.Errorf("surface changes: %+v", rs)
	}
	if words := vmcCubesRegionWords(g, rs[0]); !strings.Contains(words, "where a part's surface was or is") {
		t.Errorf("a surface's change in words: %q", words)
	}
	// Grids of two frames don't compare.
	other := g
	other.Cube = 2
	if rs := vmcCubesCompare(vmcTestCubes(t, g, a), vmcTestCubes(t, other, a)); rs != nil {
		t.Errorf("two frames compared: %+v", rs)
	}
}

func TestAGrowingSubjectKeepsItsCubesNumbers(t *testing.T) {
	g := vmcTestFrame()
	small := vmcTestBox(nil, "Body", [3]int{0, 0, 0}, [3]int{3, 3, 1})
	grown := vmcTestBox(vmcTestBox(nil, "Body", [3]int{0, 0, 0}, [3]int{3, 3, 1}), "Arm", [3]int{4, 1, 1}, [3]int{9, 1, 1})
	grown = vmcTestBox(grown, "Tail", [3]int{-2, 1, 0}, [3]int{-1, 1, 0})
	a, b := vmcTestCubes(t, g, small), vmcTestCubes(t, g, grown)
	if len(a.blocks) != 1 || len(b.blocks) != 4 || !b.blocks[[3]int{2, 0, 0}] || !b.blocks[[3]int{-1, 0, 0}] {
		t.Fatalf("blocks before %v, after %v", a.blocks, b.blocks)
	}
	for k, c := range small {
		if b.cell(k) != c {
			t.Errorf("the old cube %v is %+v now", k, b.cell(k))
		}
	}
	regions := vmcCubesCompare(a, b)
	if len(regions) != 2 || regions[0].Cubes != 6 || !slices.Equal(regions[0].Blocks, [][3]int{{1, 0, 0}, {2, 0, 0}}) ||
		regions[1].Cubes != 2 || !slices.Equal(regions[1].Blocks, [][3]int{{-1, 0, 0}}) {
		t.Errorf("what grew: %+v", regions)
	}
	if g.blockOf([3]int{-1, 0, 0}) != [3]int{-1, 0, 0} || g.blockOf([3]int{-4, 3, -5}) != [3]int{-1, 0, -2} {
		t.Error("a cube below the origin is in the wrong block")
	}
}

// vmcTestSeesaw is a base and a lift going between height 1 (way A) and height 2 (way B), round by round.
func vmcTestSeesaw(t *testing.T, ways string) []vmcCubesRound {
	g := vmcTestFrame()
	var out []vmcCubesRound
	for n, w := range ways {
		cells := vmcTestBox(nil, "Base", [3]int{0, 0, 0}, [3]int{3, 1, 0})
		z := 1
		if w == 'B' {
			z = 2
		}
		cells = vmcTestBox(cells, "Lift", [3]int{0, 0, z}, [3]int{1, 1, z})
		out = append(out, vmcCubesRound{n: n, cubes: vmcTestCubes(t, g, cells)})
	}
	return out
}

func TestBackAndForthAfterOneTwoAndThreeFlips(t *testing.T) {
	at := func(ways string, asked ...string) []VMCBackForth {
		rs := vmcTestSeesaw(t, ways)
		last := rs[len(rs)-1]
		return vmcCubesBackForth(rs[:len(rs)-1], last.cubes, last.n, asked)
	}
	// Changed once: no back and forth.
	if bf := at("AB"); len(bf) != 0 {
		t.Errorf("one change: %+v", bf)
	}
	if bf := at("ABB"); len(bf) != 0 {
		t.Errorf("one change, then left: %+v", bf)
	}
	for _, c := range []struct {
		ways                     string
		back, times, since, made int
		other                    int
	}{
		{"ABA", 0, 1, 1, 0, 1},        // back to round 0's: round 0 had it so, round 1 the other way
		{"ABAB", 1, 2, 1, 1, 2},       // as round 1 made it; round 2 made the other way (it went back to it)
		{"ABABA", 2, 3, 1, 2, 1},      // as round 2 again (the round that first went back to it)
		{"AABABA", 3, 3, 2, 3, 2},     // began in round 2
		{"ABAAAB", 1, 2, 1, 1, 2},     // rounds that left it alone don't end it
		{"ABABABABAB", 7, 8, 1, 1, 2}, // all eight rounds looked at
	} {
		bf := at(c.ways)
		if len(bf) != 1 {
			t.Errorf("%s: %+v", c.ways, bf)
			continue
		}
		b := bf[0]
		if b.Back != c.back || b.Times != c.times || b.Since != c.since || b.Made != c.made || b.Other != c.other || b.Asked {
			t.Errorf("%s: back to %d, %d times since %d, made by %d, the other way by %d; want %d, %d, %d, %d, %d", c.ways, b.Back, b.Times, b.Since, b.Made, b.Other,
				c.back, c.times, c.since, c.made, c.other)
		}
		if b.Cubes != 8 || b.Lo != [3]int{0, 0, 1} || b.Hi != [3]int{1, 1, 2} || !slices.Equal(b.Parts, []string{"Lift"}) {
			t.Errorf("%s: the place: %+v", c.ways, b)
		}
	}
	// Past the rounds looked at (vmcCubesWindow, as vmcCubesForRound gives them) it began earlier: since when
	// isn't said, and the times are those it can see.
	long := vmcTestSeesaw(t, "ABABABABABAB")
	if bf := vmcCubesBackForth(long[11-vmcCubesWindow:11], long[11].cubes, 11, nil); len(bf) != 1 || bf[0].Since != -1 || bf[0].Times != 7 || bf[0].Back != 9 {
		t.Errorf("a long seesaw: %+v", bf)
	}
	// The request named its part: said as asked.
	if bf := at("ABA", "Lift"); len(bf) != 1 || !bf[0].Asked {
		t.Errorf("asked: %+v", bf)
	}
	if bf := at("ABA", "Base"); len(bf) != 1 || bf[0].Asked {
		t.Errorf("asked about another part: %+v", bf)
	}
}

func TestACubeFilledAgainByAnotherPartHasntGoneBack(t *testing.T) {
	g := vmcTestFrame()
	round := func(n int, part string) vmcCubesRound {
		cells := vmcTestBox(nil, "Base", [3]int{0, 0, 0}, [3]int{3, 1, 0})
		if part != "" {
			cells = vmcTestBox(cells, part, [3]int{0, 0, 1}, [3]int{1, 1, 1})
		}
		return vmcCubesRound{n: n, cubes: vmcTestCubes(t, g, cells)}
	}
	hist := []vmcCubesRound{round(0, "Cab"), round(1, "")}
	if bf := vmcCubesBackForth(hist, round(2, "Hood").cubes, 2, nil); len(bf) != 0 {
		t.Errorf("the hood where the cab was: %+v", bf)
	}
	if bf := vmcCubesBackForth(hist, round(2, "Cab").cubes, 2, nil); len(bf) != 1 {
		t.Errorf("the cab back: %+v", bf)
	}
	// Changed once and left: nothing, however many rounds follow.
	hist = []vmcCubesRound{round(0, "Cab"), round(1, "Hood"), round(2, "Hood"), round(3, "Hood")}
	if bf := vmcCubesBackForth(hist, round(4, "Hood").cubes, 4, nil); len(bf) != 0 {
		t.Errorf("changed once: %+v", bf)
	}
}

func TestBackAndForthIsSaidToStopTheSeesawNotToUndo(t *testing.T) {
	g := vmcTestFrame()
	rounds := []VMCRound{
		{N: 0},
		{N: 1, Asked: VMCAsked{Words: "The lift looks low. Raise the lift by a metre."}},
		{N: 2, Asked: VMCAsked{Words: "make the base longer"}},
		{N: 3, Asked: VMCAsked{Words: "the lift sits under the ground, raise it again"}},
	}
	rs := vmcTestSeesaw(t, "ABAB")
	bfs := vmcCubesBackForth(rs[:3], rs[3].cubes, 3, []string{"Base"})
	if len(bfs) != 1 {
		t.Fatalf("%+v", bfs)
	}
	cur := VMCRound{N: 3, BackAndForth: bfs}
	lines := vmcBackForthLines(&g, cur, rounds)
	want := `BACK AND FORTH: the cubes around Lift (x 0 to 2 m, y 0 to 2 m, height 1 to 3 m) are as they were in round 1 again; this region has gone back and forth twice since round 1. ` +
		`Round 1 made it this way ("The lift looks low. Raise the lift by a metre."); round 2 made it the other way ("make the base longer"). ` +
		`Decide which version the person wants before changing it again, and say which in your note.`
	if len(lines) != 1 || lines[0] != want {
		t.Fatalf("the lead line:\n%q\nwant\n%q", lines, want)
	}
	low := strings.ToLower(lines[0])
	for _, order := range []string{"put it back", "undo", "revert"} {
		if strings.Contains(low, order) {
			t.Errorf("the warning orders an undo (%q): %s", order, lines[0])
		}
	}
	if asked := vmcBackForthAskedLines(&g, cur); len(asked) != 0 {
		t.Errorf("not asked, but said as asked: %v", asked)
	}
	// Asked: no lead, a line among what changed.
	cur.BackAndForth[0].Asked = true
	if lines := vmcBackForthLines(&g, cur, rounds); len(lines) != 0 {
		t.Errorf("asked, but led with: %v", lines)
	}
	if asked := vmcBackForthAskedLines(&g, cur); len(asked) != 1 || asked[0] != "Back and forth, as asked: the cubes around Lift (x 0 to 2 m, y 0 to 2 m, height 1 to 3 m) are as they were in round 1 again (it has gone back and forth twice since round 1)." {
		t.Errorf("asked: %q", asked)
	}
	// A round the ratchet didn't keep leads with nothing of it: its state isn't the one to build on.
	cur.BackAndForth[0].Asked = false
	cur.Rejected = true
	if lines := vmcBackForthLines(&g, cur, rounds); len(lines) != 0 {
		t.Errorf("a round not kept: %v", lines)
	}
	// More than two places: the rest in one line, that opening too.
	cur.Rejected = false
	three := []VMCBackForth{bfs[0], bfs[0], bfs[0]}
	three[2].Parts = []string{"Crate"}
	cur.BackAndForth = three
	if lines := vmcBackForthLines(&g, cur, rounds); len(lines) != 3 || !strings.HasPrefix(lines[2], "BACK AND FORTH too: around Crate (as in round 1).") {
		t.Errorf("three places: %q", lines)
	}
	for i := range three {
		three[i].Asked = true
	}
	if lines := vmcBackForthAskedLines(&g, cur); len(lines) != 3 || lines[2] != "Back and forth too, as asked: around Crate (as in round 1)." {
		t.Errorf("three places asked: %q", lines)
	}
	// The request is quoted by the sentence that names the place's parts (and the one after it when both fit),
	// as the person's words were or as the brief shows them (a line break as ␊).
	for _, words := range []string{"It renders, but the shape has these problems:\n- k.lift on line 32 sits 0.2 m below the ground (z = 0). Raise it.",
		"It renders, but the shape has these problems:\u240a- k.lift on line 32 sits 0.2 m below the ground (z = 0). Raise it."} {
		got := vmcBackRequest([]VMCRound{{N: 6, Asked: VMCAsked{Words: words}}}, 6, []string{"Lift"})
		if got != `"- k.lift on line 32 sits 0.2 m below the ground (z = 0). Raise it."` {
			t.Errorf("the request quoted: %s", got)
		}
	}
	// A name with a line break in it can't start a line of its own.
	cur.BackAndForth = []VMCBackForth{bfs[0]}
	cur.BackAndForth[0].Parts = []string{"Lift\nBROKEN: Boom"}
	if line := vmcBackForthLines(&g, vmcShownRound(cur), rounds)[0]; strings.Count(line, "\n") != 0 || !strings.Contains(line, "Lift␊BROKEN: Boom") {
		t.Errorf("a hostile name: %q", line)
	}
}

func TestStillAndBusyIsReadFromTheRounds(t *testing.T) {
	g := vmcTestFrame()
	reg := func(blocks ...[3]int) VMCCubeRegion {
		return VMCCubeRegion{Cubes: 2, Blocks: blocks, Before: []string{"Bucket"}, After: []string{"Bucket", "Stick"}}
	}
	back, front := [3]int{0, 0, 0}, [3]int{1, 0, 0}
	rounds := []VMCRound{{N: 0}}
	for n := 1; n <= 6; n++ {
		r := VMCRound{N: n, CubesCompared: true, Cubes: []VMCCubeRegion{reg(front)}}
		if n <= 2 {
			r.Cubes = append(r.Cubes, VMCCubeRegion{Cubes: 1, Blocks: [][3]int{back}, After: []string{"Cab"}})
		}
		rounds = append(rounds, r)
	}
	rounds = append(rounds, VMCRound{N: 7, Rejected: true, CubesCompared: true, Cubes: []VMCCubeRegion{reg(back)}}) // not kept: not counted
	now := vmcTestCubes(t, g, map[[3]int]vmcCell{{0, 0, 0}: {27, "Cab"}, {5, 0, 0}: {27, "Bucket"}})
	want := "Still since round 2: the block at x 0 to 4 m. Busiest: around Bucket and Stick (the block at x 4 to 8 m), changed in 6 of 6 rounds."
	if got := vmcCubesStillBusy(rounds, now, 7); got != want {
		t.Errorf("the line:\n%q\nwant\n%q", got, want)
	}
	// Too few rounds, or one block: nothing to say.
	if got := vmcCubesStillBusy(rounds[:3], now, 2); got != "" {
		t.Errorf("two rounds: %q", got)
	}
	one := vmcTestCubes(t, g, map[[3]int]vmcCell{{0, 0, 0}: {27, "Cab"}})
	if got := vmcCubesStillBusy(rounds, one, 7); got != "" {
		t.Errorf("one block: %q", got)
	}
}

// vmcTestEmptyScene is a grid of two forks with a space between them, and a crate that can be put there.
func vmcTestEmptyScene(t *testing.T, crate bool) (VMCGridFrame, VMCFacts) {
	g := vmcTestFrame()
	cells := vmcTestBox(nil, "Fork_L", [3]int{0, 0, 0}, [3]int{3, 0, 0})
	cells = vmcTestBox(cells, "Fork_R", [3]int{0, 3, 0}, [3]int{3, 3, 0})
	if crate {
		cells = vmcTestBox(cells, "Crate", [3]int{1, 1, 0}, [3]int{1, 2, 0})
	}
	f := VMCFacts{Units: "m", Grid: vmcTestGrid(g, cells), Parts: []VMCPart{
		{Name: "Fork_L", Render: true, Box: [2][3]float64{{0, 0, 0}, {4, 1, 1}}},
		{Name: "Fork_R", Render: true, Box: [2][3]float64{{0, 3, 0}, {4, 4, 1}}},
	}}
	if crate {
		f.Parts = append(f.Parts, VMCPart{Name: "Crate", Render: true, Box: [2][3]float64{{1, 1, 0}, {2, 3, 1}}})
	}
	return g, f
}

func TestASpaceKeptEmptyHoldsAndBreaks(t *testing.T) {
	g, clear := vmcTestEmptyScene(t, false)
	_, filled := vmcTestEmptyScene(t, true)
	var s VMCSettledFile
	if err := vmcKeepEmptyHand(&s, &g, 2, clear, "between the forks", &[2][3]float64{{0, 1, 0}, {4, 3, 1}}, nil, "keep the forks apart"); err != nil {
		t.Fatal(err)
	}
	if len(s.Settled) != 1 || s.Settled[0].Part != "empty:between the forks" || s.Settled[0].Empty == nil || s.Settled[0].By != "hand" || s.Settled[0].Since != 2 {
		t.Fatalf("kept: %+v", s.Settled)
	}
	if cubes := vmcEmptyCubes(g, *s.Settled[0].Empty); len(cubes) != 8 {
		t.Errorf("the space has %d cubes, want 8 (x 0 to 3, y 1 to 2)", len(cubes))
	}
	// A round that leaves it empty: it holds.
	r := VMCRound{N: 3}
	vmcSettleRound(&s, &r, clear)
	if len(r.Broken) != 0 || s.Settled[0].State != "holds" {
		t.Fatalf("left empty: %+v %+v", r.Broken, s.Settled[0])
	}
	// One that fills it breaks it, fresh: said with what fills it.
	r = VMCRound{N: 4}
	vmcSettleRound(&s, &r, filled)
	if len(r.Broken) != 1 {
		t.Fatalf("filled: %+v", r)
	}
	b := r.Broken[0]
	if b.Empty != "between the forks" || !b.Filled || b.Since != 2 || b.Change != "Crate, 2 cubes, 2.00 m3" || s.Settled[0].State != "broken" || s.Settled[0].BrokenIn != 4 {
		t.Errorf("the break: %+v, settled %+v", b, s.Settled[0])
	}
	if !vmcBrokenFresh(r, b) {
		t.Error("the round that filled it didn't break it itself")
	}
	line := vmcEmptyBrokenLine(b, r)
	if want := `BROKEN: something now fills the space kept empty "between the forks" (since round 2): Crate, 2 cubes, 2.00 m3.` +
		"\n  It was kept empty by hand in round 2 (\"keep the forks apart\"). Clear it, or ask the person."; line != want {
		t.Errorf("its line:\n%q\nwant\n%q", line, want)
	}
	// The ratchet counts it like any break.
	vmcRatchet([]VMCRound{{N: 3}}, &r)
	if !r.Rejected || !slices.Contains(r.Notes, `Not kept by the ratchet: it filled the space kept empty "between the forks".`) {
		t.Errorf("the ratchet: rejected %v, %v", r.Rejected, r.Notes)
	}
	if why := vmcChatWhyRejected(r); why != `it filled the space kept empty "between the forks"` {
		t.Errorf("the chat's words for it: %q", why)
	}
	// A chat whose ratchet put the files back: the brief drops the line of the space the round filled (it's
	// empty again), names it holding again, and keeps a break that stood from before.
	lines := []string{"[Chimera VMC: round 4 of build.py.]", strings.Split(vmcEmptyBrokenLine(b, r), "\n")[0], "  It was kept empty by hand in round 2 (\"keep the forks apart\"). Clear it, or ask the person.",
		"BROKEN: Boom moved 0.10 m along +X in round 2, and it isn't back yet.", "BROKEN too: the space kept empty \"between the forks\", Cab (see the settled list)."}
	fresh := vmcBriefFreshBreaks(r)
	var kept []string
	for _, line := range lines {
		if !vmcBriefBrokenOf(line, fresh) {
			kept = append(kept, line)
		}
	}
	if len(kept) != 3 || kept[1] != lines[2] || kept[2] != lines[3] {
		t.Errorf("the undone round's lines kept: %q", kept)
	}
	if got := vmcBriefHoldsAgain(r); got != `, and the space kept empty "between the forks" holds again` {
		t.Errorf("holds again: %q", got)
	}
	// Still filled the next round: still broken, not this round's doing.
	r = VMCRound{N: 5}
	vmcSettleRound(&s, &r, filled)
	if len(r.Broken) != 1 || r.Broken[0].Filled || vmcBrokenFresh(r, r.Broken[0]) || !strings.HasPrefix(vmcEmptyBrokenLine(r.Broken[0], r), "BROKEN: something still fills") {
		t.Errorf("still filled: %+v", r.Broken)
	}
	// Cleared: it holds again, said.
	r = VMCRound{N: 6}
	vmcSettleRound(&s, &r, clear)
	if len(r.Broken) != 0 || s.Settled[0].State != "holds" || !slices.Contains(r.Notes, `The space kept empty "between the forks" is clear again.`) {
		t.Errorf("cleared: %+v %+v", r, s.Settled[0])
	}
	// A round whose grid wasn't measured leaves it as it was, saying so.
	r = VMCRound{N: 7}
	vmcSettleRound(&s, &r, VMCFacts{Units: "m", Parts: clear.Parts, Grid: &VMCGridFacts{Origin: g.Origin, Cube: 1, Block: 4, Samples: 3, Skipped: "it took over 60 seconds"}})
	if len(r.Broken) != 0 || !slices.ContainsFunc(r.Notes, func(n string) bool { return strings.Contains(n, "couldn't be checked") }) {
		t.Errorf("no grid this round: %+v", r)
	}
	// The part rule never sees it: no part called "empty:…" is missing, and it stays settled.
	if len(s.Settled) != 1 || s.Settled[0].Empty == nil {
		t.Errorf("after the rounds: %+v", s.Settled)
	}
	// unsettle empty:NAME frees it.
	if err := vmcUnsettleHand(&s, "empty:between the forks"); err != nil || len(s.Settled) != 0 {
		t.Errorf("unsettled: %v %+v", err, s.Settled)
	}
}

func TestKeepingASpaceEmptyBetweenTwoParts(t *testing.T) {
	g, clear := vmcTestEmptyScene(t, false)
	var s VMCSettledFile
	if err := vmcKeepEmptyHand(&s, &g, 1, clear, "between the forks", nil, []string{"Fork_L", "Fork_R"}, ""); err != nil {
		t.Fatal(err)
	}
	sp := s.Settled[0].Empty
	if sp.Box != [2][3]float64{{0, 0, 0}, {4, 4, 1}} || !slices.Equal(sp.Between, []string{"Fork_L", "Fork_R"}) || sp.Cubes == "" || s.Settled[0].Request != "kept empty by hand" {
		t.Errorf("the space: %+v", sp)
	}
	cubes := vmcEmptyCubes(g, *sp)
	if len(cubes) != 8 || slices.ContainsFunc(cubes, func(c [3]int) bool { return c[1] == 0 || c[1] == 3 }) {
		t.Errorf("its cubes are the forks' own: %v", cubes)
	}
	// The forks growing into their own cubes isn't filling it; a crate between them is.
	r := VMCRound{N: 2}
	vmcSettleRound(&s, &r, clear)
	if len(r.Broken) != 0 {
		t.Errorf("as it was: %+v", r.Broken)
	}
	_, filled := vmcTestEmptyScene(t, true)
	r = VMCRound{N: 3}
	vmcSettleRound(&s, &r, filled)
	if len(r.Broken) != 1 || r.Broken[0].Change != "Crate, 2 cubes, 2.00 m3" {
		t.Errorf("the crate between them: %+v", r.Broken)
	}
	// Under the threshold isn't filled: a sliver of 2 samples.
	sliver := clear
	cells := map[[3]int]vmcCell{}
	c, _ := vmcCubesOf(clear)
	for k, v := range c.cells {
		cells[k] = v
	}
	cells[[3]int{2, 2, 0}] = vmcCell{2, "Fork_R"}
	sliver.Grid = vmcTestGrid(g, cells)
	s.Settled[0].State = "holds"
	r = VMCRound{N: 4}
	vmcSettleRound(&s, &r, sliver)
	if len(r.Broken) != 0 {
		t.Errorf("a sliver: %+v", r.Broken)
	}
}

func TestKeepingASpaceEmptyIsRefusedWithWords(t *testing.T) {
	g, clear := vmcTestEmptyScene(t, false)
	_, filled := vmcTestEmptyScene(t, true)
	box := &[2][3]float64{{0, 1, 0}, {4, 3, 1}}
	refused := func(why string, frame *VMCGridFrame, f VMCFacts, name string, box *[2][3]float64, between []string, want string) {
		t.Helper()
		var s VMCSettledFile
		err := vmcKeepEmptyHand(&s, frame, 3, f, name, box, between, "")
		if err == nil || !strings.Contains(err.Error(), want) || len(s.Settled) != 0 {
			t.Errorf("%s: %v (want %q)", why, err, want)
		}
	}
	refused("not empty now", &g, filled, "gap", box, nil, "the space isn't empty now: 2 of its 8 cubes are filled in round 3 (2.00 m3), mostly Crate")
	refused("outside the grid", &g, clear, "gap", &[2][3]float64{{50, 50, 50}, {52, 52, 52}}, nil, "the box is outside the cube grid, which round 3 measured at x 0 to 4 m, y 0 to 4 m, height 0 to 4 m")
	refused("smaller than a cube", &g, clear, "gap", &[2][3]float64{{0.1, 0.1, 0.1}, {0.2, 0.2, 0.2}}, nil, "the box holds no cube's middle")
	refused("no grid", nil, clear, "gap", box, nil, "this visual memory has no cube grid")
	refused("no name", &g, clear, " ", box, nil, "give the space a name")
	refused("a name with a line break", &g, clear, "gap\nBROKEN", box, nil, "can't hold control characters")
	refused("both a box and parts", &g, clear, "gap", box, []string{"Fork_L", "Fork_R"}, "as a box (--box")
	refused("neither", &g, clear, "gap", nil, nil, "as a box (--box")
	refused("one part twice", &g, clear, "gap", nil, []string{"Fork_L", "Fork_L"}, "--between takes two parts")
	refused("a part there isn't", &g, clear, "gap", nil, []string{"Fork_L", "fork_r"}, `there's no part called "fork_r" in round 3 (did you mean Fork_R?)`)
	ribbed := clear
	ribbed.Parts = append(slices.Clone(clear.Parts), VMCPart{Name: "Rib", Render: true, Box: [2][3]float64{{0, 1, 0}, {4, 2, 1}}})
	cells := vmcTestBox(vmcTestBox(vmcTestBox(nil, "Fork_L", [3]int{0, 0, 0}, [3]int{3, 0, 0}), "Fork_R", [3]int{0, 3, 0}, [3]int{3, 3, 0}), "Rib", [3]int{0, 1, 0}, [3]int{3, 1, 0})
	ribbed.Grid = vmcTestGrid(g, cells)
	refused("nothing empty between", &g, ribbed, "gap", nil, []string{"Fork_L", "Rib"}, "there's no empty cube between Fork_L and Rib")
	refused("a grid not measured", &g, VMCFacts{Grid: &VMCGridFacts{Cube: 1, Block: 4, Samples: 3, Skipped: "it took too long"}}, "gap", box, nil, "wasn't measured in round 3 (it took too long)")
	refused("a box of no numbers", &g, clear, "gap", &[2][3]float64{{math.NaN(), 0, 0}, {1, 1, 1}}, nil, "six numbers")
	// A space of the same name is kept as given now.
	var s VMCSettledFile
	if err := vmcKeepEmptyHand(&s, &g, 1, clear, "gap", box, nil, "first"); err != nil {
		t.Fatal(err)
	}
	if err := vmcKeepEmptyHand(&s, &g, 2, clear, "gap", &[2][3]float64{{0, 1, 0}, {1, 2, 1}}, nil, "second"); err != nil {
		t.Fatal(err)
	}
	if len(s.Settled) != 1 || s.Settled[0].Request != "second" || s.Settled[0].Since != 2 {
		t.Errorf("kept again: %+v", s.Settled)
	}
}

func TestASettledSpaceThatIsntAsChimeraWritesItIsLeftOut(t *testing.T) {
	ok := VMCSettled{Part: "empty:gap", By: "hand", Empty: &VMCEmptySpace{Name: "gap", Box: [2][3]float64{{0, 0, 0}, {1, 1, 1}}}}
	bad := []VMCSettled{
		{Part: "empty:other", Empty: &VMCEmptySpace{Name: "gap", Box: ok.Empty.Box}},                      // its part isn't its name
		{Part: "empty:gap", Empty: &VMCEmptySpace{Name: "gap", Box: [2][3]float64{{1, 0, 0}, {0, 1, 1}}}}, // a box inside out
		{Part: "empty:gap", Empty: &VMCEmptySpace{Name: "gap", Box: ok.Empty.Box, Cubes: "%%"}},           // not base64
	}
	l := &VMCLedger{}
	got := vmcSettledClean(VMCSettledFile{Settled: append([]VMCSettled{ok}, bad...)}, l)
	if len(got.Settled) != 1 || got.Settled[0].Part != "empty:gap" || len(l.Notes()) != 1 {
		t.Errorf("kept %+v, notes %v", got.Settled, l.Notes())
	}
}

func TestTheGridsMapsSayEachLayer(t *testing.T) {
	g := vmcTestFrame()
	cells := vmcTestBox(nil, "Base", [3]int{0, 0, 0}, [3]int{3, 1, 0})
	cells[[3]int{1, 2, 1}] = vmcCell{9, "Lift"}
	cells[[3]int{3, 3, 1}] = vmcCell{vmcCubeSurface, "Sign"}
	c := vmcTestCubes(t, g, cells)
	got := vmcCubesMapWords(c, nil)
	want := "Cubes of 1.00 m. x 0 to 4 m left to right, y 0 m on top to 4 m at the bottom.\n" +
		"# full, + partly full, . empty, s a thin or open part's surface only.\n" +
		"The layers from height 0 to 2 m hold something; those above and below, up to the blocks' edges, are empty.\n" +
		"\nheight 0 to 1 m:\n####\n####\n....\n....\n" +
		"\nheight 1 to 2 m:\n....\n....\n.+..\n...s\n"
	if got != want {
		t.Errorf("the map:\n%s\nwant\n%s", got, want)
	}
	heat := vmcCubesMapWords(c, map[[3]int]int{{0, 0, 0}: 3, {1, 0, 0}: 12})
	if !strings.Contains(heat, "\nheight 0 to 1 m:\n3*..\n") || !strings.Contains(heat, "How many rounds each cube changed in") {
		t.Errorf("the heat map:\n%s", heat)
	}
}

// A part that moves on the same way every round leaves the cubes behind it empty again, as an earlier round had
// them, but the cubes it reaches are new: it isn't going back and forth.
func TestAPartMovingOnTheSameWayIsntGoingBack(t *testing.T) {
	g := vmcTestFrame()
	var rs []vmcCubesRound
	for n, z := range []int{1, 2, 3, 4, 5} {
		cells := vmcTestBox(nil, "Base", [3]int{0, 0, 0}, [3]int{3, 1, 0})
		cells = vmcTestBox(cells, "Lift", [3]int{0, 0, z}, [3]int{1, 1, z})
		rs = append(rs, vmcCubesRound{n: n, cubes: vmcTestCubes(t, g, cells)})
	}
	for n := 2; n < len(rs); n++ {
		if bf := vmcCubesBackForth(rs[:n], rs[n].cubes, n, nil); len(bf) != 0 {
			t.Errorf("round %d, still going up: %+v", n, bf)
		}
	}
}
