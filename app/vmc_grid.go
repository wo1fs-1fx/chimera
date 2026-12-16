package main

// The cube grid (Dec 15 2026, the person's own idea: "can we measure our 3d objects with some sort of
// standardized cube quadrant thingy", with sketches of a forklift inside a lattice). A grid of equal cubes is
// laid through a Blender subject, its frame fixed at round 0 so every measurement is the same: the origin is
// round 0's low corner (its backdrops left out), a cube's side round 0's longest side over vmcCubesAcross, and
// cubes come in blocks of vmcCubesBlock a side; a subject that grows gets more blocks and its old cubes keep
// their numbers. The parts round 0 left out as backdrops stay out of every later round (vmcSubjectParts),
// however the subject grows. Each round vmc_render.py measures each cube in the blocks its subject touches: how many of
// its sample points are inside a closed part, which part holds most of them, and which parts' surfaces pass
// through it, so a part is seen in every cube it reaches, wherever it lies against the sample points
// (vmcCubesMeasure). A part with open edges, or a piece thinner than the gap between sample points, which a
// row of them can pass by, is counted by its surface alone (vmcCubeSurface). From the rounds' grids:
//
//   - what changed, in cubes (vmcCubesCompare): the cubes whose fill changed past a tenth of their samples, or
//     that a part moved into or out of, joined face to face into regions, with the volume gained and lost and
//     which way it went;
//   - back and forth (vmcCubesBackForth): a place this round put back as an earlier kept round had it, after
//     it was otherwise in between, the warning that stops a seesaw (the 12-round study, tests/vmc/ab: the
//     stick raised for the bucket, put back, raised again, round after round);
//   - still and busy (vmcCubesStillBusy): which blocks haven't changed for a while, and which change most,
//     from the rounds' own records;
//   - spaces kept empty (vmcKeepEmptyHand, vmcCheckEmpties): a settlement of a space rather than a part
//     ("keep the space between the forks empty"), broken when something fills it.
//
// The words follow the brief's rules: plain, short, numbers with units, part names exact (as vmcShown shows
// them), nothing said that wasn't measured.

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	vmcCubesAcross     = 16  // cubes along round 0's longest side: two blocks, as in the person's sketch
	vmcCubesBlock      = 8   // cubes along a block's edge
	vmcCubesSamples    = 3   // sample points along a cube's edge: 27 a cube
	vmcCubeSurface     = 255 // a cube's fill when no sample is inside, but a thin or open part's surface passes through
	vmcCubesBlocksMax  = 64  // blocks a round measures at most (vmc_render.py's GRID_BLOCKS_MAX)
	vmcCubesBlockMax   = 32  // the most cubes along a block's edge a frame may have
	vmcCubesSamplesMax = 6   // the most sample points along a cube's edge (216 a cube, under vmcCubeSurface)
	vmcCubesWindow     = 8   // a cube went back when it's as a kept round within this many rounds had it
	vmcCubesSaid       = 3   // regions said a line each, the rest counted
	vmcBackSaid        = 2   // back-and-forth regions the brief leads with, the rest counted
	vmcEmptyPrefix     = "empty:"
	vmcEmptyNameMax    = 80
	vmcBackQuoteMax    = 110     // a request a back and forth quotes, at most
	vmcCubesAtMax      = 1 << 20 // a block's coordinates, at most (either way)
	vmcHeldMax         = 256     // backdrops a frame holds out, at most (VMCGridFrame.Backdrops)
	vmcHeldNameMax     = 1024    // bytes of a backdrop's name, at most
)

// vmcCubesMeasure is how a round's grid is measured now (vmc_render.py's GRID_MEASURE): every part also in each
// cube its surface passes through (VMCGridFacts.Touches), and a piece thinner than the gap between sample points
// by its surface alone. The grid's first rounds (none said) counted sample points alone, so a thin part was seen
// only where it lay on a row of them; two rounds measured differently aren't compared.
const vmcCubesMeasure = 2

// VMCGridFrame is the cube grid's frame, vmc.json's "grid": fixed at round 0, so every round's cubes are the
// same cubes. A cube is numbered by whole numbers from the origin along x, y and z (below the origin, below
// zero); a block is vmcCubesBlock of them a side.
type VMCGridFrame struct {
	Origin  [3]float64 `json:"origin"`  // metres: the low corner of round 0's subject, its backdrops left out
	Cube    float64    `json:"cube"`    // a cube's side, metres
	Block   int        `json:"block"`   // cubes along a block's edge
	Samples int        `json:"samples"` // sample points along a cube's edge (Samples³ a cube)
	// Backdrops are the parts round 0's grid left out (a floor, a sky round all the rest), held out of every
	// later round's grid and comparison by name (vmcSubjectParts). Left to the rule each round, a 30 m ground
	// under a machine that grew past a quarter of its size came into the grid in round 1, and the grid, then
	// reaching across 242 blocks, wasn't measured again (test 4, Dec 15 2026). None in a visual memory started
	// before they were kept: its round 0's facts say them (vmcRoundZeroHeld).
	Backdrops []string `json:"backdrops,omitempty"`
}

// sameCubes says whether two frames lay the same cubes: the same origin, cube, blocks and samples. What each
// holds out (Backdrops) isn't the cubes.
func (g VMCGridFrame) sameCubes(o VMCGridFrame) bool {
	return g.Origin == o.Origin && g.Cube == o.Cube && g.Block == o.Block && g.Samples == o.Samples
}

// VMCGridFacts is a round's measure of the cube grid (facts.json's "grid", from vmc_render.py).
type VMCGridFacts struct {
	Origin  [3]float64 `json:"origin"`
	Cube    float64    `json:"cube"`
	Block   int        `json:"block"`
	Samples int        `json:"samples"`
	// Parts are the parts the cubes hold: a cube's part is an index into them, from 1 (0 for none).
	Parts []string `json:"parts,omitempty"`
	// Blocks are the blocks measured: every block the subject's own box touched this round.
	Blocks []VMCGridBlock `json:"blocks"`
	// Backdrops are the parts left out (a floor, a sky round all the rest): by vmc_part.go's rule, and those
	// the frame holds out (vmcSubjectParts).
	Backdrops []string `json:"backdrops,omitempty"`
	// Skipped says why the grid wasn't measured this round (then it has no blocks).
	Skipped string `json:"skipped,omitempty"`
	// Measure is how it was measured: vmcCubesMeasure, or 0 for the grid's first way (sample points alone, no
	// Touches).
	Measure int `json:"measure,omitempty"`
	// Touches are the sets of parts whose surfaces pass through a cube, each its parts' indices into Parts
	// (from 1) in order: a block's Touch names one for each cube.
	Touches [][]int `json:"touches,omitempty"`
}

// VMCGridBlock is a block measured: its coordinates (in blocks from the origin) and its cubes, x fastest, then
// y, then z, base64: a byte a cube of how many sample points are inside (vmcCubeSurface: surface only), a
// byte a cube of its part (two, little-endian, when the grid holds over 255 parts), and, measured with
// Touches, a byte a cube of the parts whose surfaces pass through it (an index into Touches from 1, 0 for none;
// two bytes past 255 sets). All empty: nothing is in any cube of it.
type VMCGridBlock struct {
	At    [3]int `json:"at"`
	Fill  string `json:"fill,omitempty"`
	Part  string `json:"part,omitempty"`
	Touch string `json:"touch,omitempty"`
}

// VMCCubeRegion is a place in the cube grid that changed since the round compared with: cubes face to face
// whose fill changed by at least a tenth of their samples.
type VMCCubeRegion struct {
	Cubes  int      `json:"cubes"`
	Gained float64  `json:"gained,omitempty"` // cubic metres filled since
	Lost   float64  `json:"lost,omitempty"`   // cubic metres emptied since
	Lo     [3]int   `json:"lo"`               // the lowest cube it reaches on each axis
	Hi     [3]int   `json:"hi"`               // the highest
	Before []string `json:"before,omitempty"` // the parts its cubes held before, most first
	After  []string `json:"after,omitempty"`  // and hold now
	// Way is from the middle of what was emptied to the middle of what was filled, metres: which way the
	// material went (only when both are there).
	Way    [3]float64 `json:"way,omitempty"`
	Blocks [][3]int   `json:"blocks"` // the blocks its cubes are in
}

// VMCBackForth is a place in the cube grid that this round put back as an earlier kept round had it, after it
// was otherwise in between: going back and forth.
type VMCBackForth struct {
	Cubes int    `json:"cubes"`
	Lo    [3]int `json:"lo"`
	Hi    [3]int `json:"hi"`
	Back  int    `json:"back"`  // the round whose fill it's back to
	Times int    `json:"times"` // the rounds it went back in since it first changed, this one too
	Since int    `json:"since"` // the round it first changed (-1 when that's before the rounds looked at)
	// Made is the round that made it the way it is now, as the going back and forth goes: the first round to
	// have it so since it began, or, when only this round has it so since then, the first of the rounds just
	// before it began that had it so (round 0, say). Other is the same for the way it was in the round before.
	// Each -1 when that's before the rounds looked at.
	Made  int      `json:"made"`
	Other int      `json:"other"`
	Parts []string `json:"parts"`
	// Asked says this round's request named its parts: it went back as asked.
	Asked bool `json:"asked,omitempty"`
}

// VMCEmptySpace is a settlement of a space rather than a part: kept empty (VMCSettled.Empty).
type VMCEmptySpace struct {
	Name string        `json:"name"`
	Box  [2][3]float64 `json:"box"` // metres: its low and high corners; its cubes are those whose middles are inside
	// Cubes, when not every cube of the box is kept empty (a space between two parts leaves the parts' own
	// cubes out): a bit a cube of the box's cubes, x fastest, then y, then z, base64.
	Cubes   string   `json:"cubes,omitempty"`
	Between []string `json:"between,omitempty"` // the two parts it was kept between
	// Measure is how the grid it was last checked against was measured (VMCGridFacts.Measure): a round measured
	// a new way may see in it what the earlier way couldn't (a thin part along its edge), which no round put
	// there (vmcCheckEmpties).
	Measure int `json:"measure,omitempty"`
}

// ---------- the frame ----------

// vmcGridFrameFor is the frame of a subject whose round 0 has facts f: its origin the low corner of what
// renders, backdrops left out (vmcSceneBox), and its cube a sixteenth of that box's longest side, or cube
// when given. nil when nothing renders with a size. A cube so small round 0 already reaches past the blocks a
// round measures is refused.
func vmcGridFrameFor(f VMCFacts, cube float64) (*VMCGridFrame, error) {
	box, ok := vmcSceneBox(f)
	if !ok || !vmcFiniteBox(box) {
		return nil, nil
	}
	longest := vmcBoxLongest(box)
	if cube <= 0 {
		if longest <= 0 {
			return nil, nil
		}
		cube = longest / vmcCubesAcross
	}
	g := &VMCGridFrame{Origin: box[0], Cube: cube, Block: vmcCubesBlock, Samples: vmcCubesSamples}
	if n := g.blocksFor(box); n > vmcCubesBlocksMax {
		least := longest / float64(vmcCubesBlock*4) // four blocks along it: well within
		return nil, fmt.Errorf("a cube of %s m makes round 0 reach across %d blocks of the grid, past the %d a round measures: give a bigger cube (%s m or more), or none to have a sixteenth of its longest side (%s m)",
			vmcCubesMetres(cube), n, vmcCubesBlocksMax, vmcCubesMetres(least), vmcCubesMetres(longest/vmcCubesAcross))
	}
	return g, nil
}

// blocksFor is how many blocks a box in metres touches, as vmc_render.py counts them.
func (g VMCGridFrame) blocksFor(box [2][3]float64) int {
	n := 1
	for a := 0; a < 3; a++ {
		lo := int(math.Floor((box[0][a]-g.Origin[a])/g.Cube + 1e-6))
		hi := max(lo, int(math.Ceil((box[1][a]-g.Origin[a])/g.Cube-1e-6))-1)
		n *= vmcFloorDiv(hi, g.Block) - vmcFloorDiv(lo, g.Block) + 1
	}
	return n
}

// vmcCheckGridFrame checks a rig's grid: none for a page or a picture; else finite numbers, a cube bigger than
// zero, and small whole numbers of cubes a block and samples a cube.
func vmcCheckGridFrame(g *VMCGridFrame, kind string) error {
	if g == nil {
		return nil
	}
	if kind == "page" || kind == "picture" {
		return fmt.Errorf("it has a cube grid, which a %s doesn't have", kind)
	}
	for _, x := range g.Origin {
		if !vmcFinite(x) || math.Abs(x) > 1e9 {
			return fmt.Errorf("its cube grid's origin has to be three numbers, not %v", g.Origin)
		}
	}
	switch {
	case !vmcFinite(g.Cube) || g.Cube < 1e-6 || g.Cube > 1e6:
		return fmt.Errorf("its cube grid's cubes have to be a size above zero, not %v", g.Cube)
	case g.Block < 1 || g.Block > vmcCubesBlockMax:
		return fmt.Errorf("its cube grid's blocks have to be 1 to %d cubes a side, not %d", vmcCubesBlockMax, g.Block)
	case g.Samples < 1 || g.Samples > vmcCubesSamplesMax:
		return fmt.Errorf("its cube grid has to sample a cube 1 to %d times a side, not %d", vmcCubesSamplesMax, g.Samples)
	case len(g.Backdrops) > vmcHeldMax:
		return fmt.Errorf("its cube grid holds %d parts out of it, more than the %d it keeps", len(g.Backdrops), vmcHeldMax)
	}
	for _, name := range g.Backdrops {
		if !vmcHeldName(name) {
			return fmt.Errorf("its cube grid holds out a part whose name isn't one: %q", vmcShown(name))
		}
	}
	return nil
}

// vmcHeldName says whether a part's name can be held out of a grid (VMCGridFrame.Backdrops): not empty, and
// no longer than vmcHeldNameMax bytes, as any part's name is.
func vmcHeldName(name string) bool { return name != "" && len(name) <= vmcHeldNameMax }

// vmcHeldBackdrops are the parts a frame holds out, from round 0's grid's backdrops: those whose names can be
// (vmcHeldName), at most vmcHeldMax, so a frame Chimera writes is always one it reads back (nil for none).
func vmcHeldBackdrops(names []string) []string {
	var out []string
	for _, name := range names {
		if vmcHeldName(name) && !slices.Contains(out, name) && len(out) < vmcHeldMax {
			out = append(out, name)
		}
	}
	return out
}

func vmcFloorDiv(a, b int) int {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

// ---------- a round's grid ----------

// vmcCubes is a round's grid, read: its frame, how it was measured, the blocks measured, the cubes with
// something in them and the cubes parts' surfaces pass through.
type vmcCubes struct {
	frame   VMCGridFrame
	full    int // sample points a cube
	measure int // VMCGridFacts.Measure
	blocks  map[[3]int]bool
	cells   map[[3]int]vmcCell
	// touch is, for each cube a part's surface passes through, those parts' names in order, joined by
	// vmcTouchSep (none of the grid's first measure).
	touch map[[3]int]string
}

// vmcTouchSep joins the names of the parts whose surfaces pass through a cube: no object's name holds it.
const vmcTouchSep = "\x00"

// vmcCell is a cube: how many of its sample points are inside a part (or vmcCubeSurface), and the part holding
// most of them.
type vmcCell struct {
	fill uint8
	part string
}

// vmcCubesOf is round facts f's grid: nil and no error when they have none (the grid is off, or the visual
// memory is older than it), an error when it wasn't measured (its reason) or can't be read.
func vmcCubesOf(f VMCFacts) (*vmcCubes, error) {
	g := f.Grid
	if g == nil {
		return nil, nil
	}
	if g.Skipped != "" {
		return nil, errors.New(g.Skipped)
	}
	frame := VMCGridFrame{Origin: g.Origin, Cube: g.Cube, Block: g.Block, Samples: g.Samples}
	if err := vmcCheckGridFrame(&frame, "blend"); err != nil {
		return nil, err
	}
	sets, err := vmcTouchSets(g)
	if err != nil {
		return nil, err
	}
	c := &vmcCubes{frame: frame, full: frame.Samples * frame.Samples * frame.Samples, measure: g.Measure, blocks: map[[3]int]bool{},
		cells: map[[3]int]vmcCell{}, touch: map[[3]int]string{}}
	n := frame.Block * frame.Block * frame.Block
	wide, wideSets := len(g.Parts) > 255, len(sets) > 255
	for _, b := range g.Blocks {
		for _, x := range b.At {
			if x > vmcCubesAtMax || x < -vmcCubesAtMax {
				return nil, fmt.Errorf("a block of its grid is at %v, too far to be one", b.At)
			}
		}
		if c.blocks[b.At] {
			return nil, fmt.Errorf("its grid has the block at %v twice", b.At)
		}
		c.blocks[b.At] = true
		if b.Fill == "" && b.Part == "" && b.Touch == "" {
			continue
		}
		fill, err := base64.StdEncoding.DecodeString(b.Fill)
		if err != nil || len(fill) != n {
			return nil, fmt.Errorf("its grid's block at %v doesn't hold a byte for each of its %d cubes", b.At, n)
		}
		part, err := base64.StdEncoding.DecodeString(b.Part)
		if err != nil || len(part) != n && !wide || wide && len(part) != 2*n {
			return nil, fmt.Errorf("its grid's block at %v doesn't name a part for each of its %d cubes", b.At, n)
		}
		var touch []byte
		if b.Touch != "" {
			if g.Measure != vmcCubesMeasure {
				return nil, fmt.Errorf("its grid's block at %v says which parts pass through its cubes, which a grid measured that way doesn't", b.At)
			}
			touch, err = base64.StdEncoding.DecodeString(b.Touch)
			if err != nil || len(touch) != n && !wideSets || wideSets && len(touch) != 2*n {
				return nil, fmt.Errorf("its grid's block at %v doesn't say which parts pass through each of its %d cubes", b.At, n)
			}
		}
		for i := 0; i < n; i++ {
			x, rest := i%frame.Block, i/frame.Block
			y, z := rest%frame.Block, rest/frame.Block
			at := [3]int{b.At[0]*frame.Block + x, b.At[1]*frame.Block + y, b.At[2]*frame.Block + z}
			if touch != nil {
				t := int(touch[i])
				if wideSets {
					t = int(binary.LittleEndian.Uint16(touch[2*i:]))
				}
				if t > len(sets) {
					return nil, fmt.Errorf("a cube in its grid's block at %v names set %d of the parts that pass through it, of %d", b.At, t, len(sets))
				}
				if t > 0 {
					c.touch[at] = sets[t-1]
				}
			}
			v := fill[i]
			if v == 0 {
				continue
			}
			if v != vmcCubeSurface && int(v) > c.full {
				return nil, fmt.Errorf("a cube in its grid's block at %v has %d samples inside, of %d", b.At, v, c.full)
			}
			k := int(part[i])
			if wide {
				k = int(binary.LittleEndian.Uint16(part[2*i:]))
			}
			if k > len(g.Parts) {
				return nil, fmt.Errorf("a cube in its grid's block at %v names part %d, of %d", b.At, k, len(g.Parts))
			}
			name := ""
			if k > 0 {
				name = g.Parts[k-1]
			}
			c.cells[at] = vmcCell{fill: v, part: name}
		}
	}
	return c, nil
}

// vmcTouchSets are a grid's sets of parts whose surfaces pass through a cube (VMCGridFacts.Touches) as its
// cubes keep them: each set's names joined by vmcTouchSep. None for the grid's first measure; a measure Chimera
// doesn't write, or a set that isn't one (empty, a part named twice or out of order, one it doesn't have), is
// refused.
func vmcTouchSets(g *VMCGridFacts) ([]string, error) {
	switch g.Measure {
	case 0:
		if len(g.Touches) > 0 {
			return nil, errors.New("its grid says which parts pass through its cubes, which a grid measured that way doesn't")
		}
		return nil, nil
	case vmcCubesMeasure:
	default:
		return nil, fmt.Errorf("its grid was measured a way this Chimera doesn't know (%d)", g.Measure)
	}
	out := make([]string, len(g.Touches))
	for i, set := range g.Touches {
		names := make([]string, 0, len(set))
		for j, k := range set {
			if k < 1 || k > len(g.Parts) || j > 0 && k <= set[j-1] {
				return nil, fmt.Errorf("its grid's set %d of the parts that pass through a cube isn't one: %v", i+1, set)
			}
			names = append(names, g.Parts[k-1])
		}
		if len(names) == 0 {
			return nil, fmt.Errorf("its grid's set %d of the parts that pass through a cube is empty", i+1)
		}
		out[i] = strings.Join(names, vmcTouchSep)
	}
	return out, nil
}

// cell is a cube's (empty when nothing's in it, or its block wasn't measured: the subject's own box didn't
// reach it, so nothing of the subject was there).
func (c *vmcCubes) cell(at [3]int) vmcCell { return c.cells[at] }

// touching are the parts whose surfaces pass through a cube, their names in order ("" for none, and for every
// cube of a grid of the first measure).
func (c *vmcCubes) touching(at [3]int) string { return c.touch[at] }

// vmcTouchNames are the parts a touching string names.
func vmcTouchNames(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, vmcTouchSep)
}

// threshold is the change in a cube's fill that counts: a tenth of its samples (3 of 27), at least 1.
func (c *vmcCubes) threshold() int { return max(1, (c.full+9)/10) }

// same says whether two grids are of one frame and one measure (they compare cube for cube): a round measured
// before the grid saw every cube a part reaches (its first measure) and one measured after differ in every
// thin part's cubes, though nothing moved.
func (c *vmcCubes) same(o *vmcCubes) bool {
	return o != nil && c.frame.sameCubes(o.frame) && c.measure == o.measure
}

// vmcCubeSamples is how many sample points of a cube are inside (a surface only: none).
func vmcCubeSamples(fill uint8) int {
	if fill == vmcCubeSurface {
		return 0
	}
	return int(fill)
}

// vmcFillChanged says whether a cube's fill changed from a to b: by thr samples or more; or, where a thin or
// open part's surface was or is, a cube empty in one and not the other, or filled past thr in it.
func vmcFillChanged(a, b uint8, thr int) bool {
	switch {
	case a == vmcCubeSurface && b == vmcCubeSurface:
		return false
	case a == vmcCubeSurface:
		return b == 0 || int(b) >= thr
	case b == vmcCubeSurface:
		return a == 0 || int(a) >= thr
	}
	d := int(a) - int(b)
	return d >= thr || -d >= thr
}

// vmcCubeChanged says whether cube k changed from grid a to grid b (of one frame and measure): its fill
// (vmcFillChanged), or the parts whose surfaces pass through it: a part moved into it or out of it, however
// few of its sample points that took, so sample points falling where they do never decide whether a part is in
// a cube.
func vmcCubeChanged(a, b *vmcCubes, k [3]int, thr int) bool {
	return vmcFillChanged(a.cell(k).fill, b.cell(k).fill, thr) || a.touching(k) != b.touching(k)
}

// vmcCubeAsWas says whether cube k is in grid b as it was in grid a: not changed (vmcCubeChanged), and, when
// both hold something, held by the same part. A cube filled again by another part isn't back: it's something
// new.
func vmcCubeAsWas(a, b *vmcCubes, k [3]int, thr int) bool {
	if vmcCubeChanged(a, b, k, thr) {
		return false
	}
	x, y := a.cell(k), b.cell(k)
	return x.fill == 0 || y.fill == 0 || x.part == y.part
}

// vmcCubeKeys are cubes' coordinates in order: z, then y, then x.
func vmcCubeKeys[V any](m map[[3]int]V) [][3]int {
	out := make([][3]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return vmcCubeLess(out[i], out[j]) })
	return out
}

func vmcCubeLess(a, b [3]int) bool {
	if a[2] != b[2] {
		return a[2] < b[2]
	}
	if a[1] != b[1] {
		return a[1] < b[1]
	}
	return a[0] < b[0]
}

// vmcCubesJoin joins cubes into regions: face to face (reach 1), or within reach cubes along every axis
// (reach 2: across a gap of one cube). Each region's cubes in order; the regions in the order of their first.
func vmcCubesJoin(set map[[3]int]bool, reach int) [][][3]int {
	seen := map[[3]int]bool{}
	var out [][][3]int
	for _, s := range vmcCubeKeys(set) {
		if seen[s] {
			continue
		}
		seen[s] = true
		region, queue := [][3]int{}, [][3]int{s}
		for len(queue) > 0 {
			c := queue[0]
			queue = queue[1:]
			region = append(region, c)
			for _, n := range vmcCubeNeighbours(c, reach) {
				if set[n] && !seen[n] {
					seen[n] = true
					queue = append(queue, n)
				}
			}
		}
		sort.Slice(region, func(i, j int) bool { return vmcCubeLess(region[i], region[j]) })
		out = append(out, region)
	}
	return out
}

func vmcCubeNeighbours(c [3]int, reach int) [][3]int {
	if reach <= 1 {
		return [][3]int{{c[0] + 1, c[1], c[2]}, {c[0] - 1, c[1], c[2]}, {c[0], c[1] + 1, c[2]}, {c[0], c[1] - 1, c[2]}, {c[0], c[1], c[2] + 1}, {c[0], c[1], c[2] - 1}}
	}
	var out [][3]int
	for dz := -reach; dz <= reach; dz++ {
		for dy := -reach; dy <= reach; dy++ {
			for dx := -reach; dx <= reach; dx++ {
				if dx != 0 || dy != 0 || dz != 0 {
					out = append(out, [3]int{c[0] + dx, c[1] + dy, c[2] + dz})
				}
			}
		}
	}
	return out
}

// vmcCubesSpan is the lowest and highest cube of cubes on each axis.
func vmcCubesSpan(cubes [][3]int) (lo, hi [3]int) {
	for i, c := range cubes {
		for a := 0; a < 3; a++ {
			if i == 0 || c[a] < lo[a] {
				lo[a] = c[a]
			}
			if i == 0 || c[a] > hi[a] {
				hi[a] = c[a]
			}
		}
	}
	return lo, hi
}

// vmcCubesPartsIn are the parts cubes hold in grids, and, where the grids differ in which parts' surfaces pass
// through a cube, the parts that moved into it or out of it (a thin part holds no cube a thicker part's samples
// are in, and moved all the same): those that moved first, by how many cubes, then by how many cubes each holds
// (then by name).
func vmcCubesPartsIn(cubes [][3]int, grids ...*vmcCubes) []string {
	held, moved := map[string]int{}, map[string]int{}
	for i, g := range grids {
		if g != nil {
			vmcCubesTally(held, moved, cubes, g, append(slices.Clone(grids[:i]), grids[i+1:]...)...)
		}
	}
	return vmcCubesMost(held, moved)
}

// vmcCubesTally counts, for each of cubes in grid g, its part (held), and each part whose surface passes through
// it in g and not in every one of others (moved; none with no others: a grid alone says nothing of what moved).
func vmcCubesTally(held, moved map[string]int, cubes [][3]int, g *vmcCubes, others ...*vmcCubes) {
	for _, c := range cubes {
		if p := g.cell(c).part; p != "" {
			held[p]++
		}
		if len(others) == 0 {
			continue
		}
		for _, p := range vmcTouchNames(g.touching(c)) {
			for _, o := range others {
				if o == nil || !slices.Contains(vmcTouchNames(o.touching(c)), p) {
					moved[p]++
					break
				}
			}
		}
	}
}

// vmcCubesMost are the parts counted: those that moved into or out of the most cubes first, then those that hold
// the most (then by name).
func vmcCubesMost(held, moved map[string]int) []string {
	names := make([]string, 0, len(held)+len(moved))
	for n := range held {
		names = append(names, n)
	}
	for n := range moved {
		if _, ok := held[n]; !ok {
			names = append(names, n)
		}
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := names[i], names[j]
		if moved[a] != moved[b] {
			return moved[a] > moved[b]
		}
		if held[a] != held[b] {
			return held[a] > held[b]
		}
		return a < b
	})
	return names
}

// ---------- what changed ----------

// vmcCubesCompare is what changed in the grid from a to b (two rounds of one frame and measure): the cubes that
// changed (vmcCubeChanged), joined face to face into regions, biggest first. Each says how much was filled and
// emptied, where, the parts in it before and after (with the parts that moved into it or out of it), and which
// way the material went: from the middle of what was emptied to the middle of what was filled, or, when no
// volume was counted both ways (a thin part moved), from the cubes parts left to the cubes they reached.
func vmcCubesCompare(a, b *vmcCubes) []VMCCubeRegion {
	if a == nil || b == nil || !a.same(b) {
		return nil
	}
	thr := b.threshold()
	changed := map[[3]int]bool{}
	for k := range vmcCubesUnion(a, b) {
		if vmcCubeChanged(a, b, k, thr) {
			changed[k] = true
		}
	}
	unit := b.frame.Cube * b.frame.Cube * b.frame.Cube / float64(b.full)
	var out []VMCCubeRegion
	for _, cubes := range vmcCubesJoin(changed, 1) {
		r := VMCCubeRegion{Cubes: len(cubes)}
		r.Lo, r.Hi = vmcCubesSpan(cubes)
		var gainAt, lossAt, reachedAt, leftAt [3]float64
		gain, loss, reached, left := 0, 0, 0, 0
		blocks := map[[3]int]bool{}
		for _, c := range cubes {
			d := vmcCubeSamples(b.cell(c).fill) - vmcCubeSamples(a.cell(c).fill)
			mid := b.frame.middle(c)
			was, now := vmcTouchNames(a.touching(c)), vmcTouchNames(b.touching(c))
			in, gone := vmcNameMissing(now, was), vmcNameMissing(was, now)
			for x := 0; x < 3; x++ {
				if d > 0 {
					gainAt[x] += float64(d) * mid[x]
				} else {
					lossAt[x] += float64(-d) * mid[x]
				}
				if in {
					reachedAt[x] += mid[x]
				}
				if gone {
					leftAt[x] += mid[x]
				}
			}
			if d > 0 {
				gain += d
			} else {
				loss -= d
			}
			if in {
				reached++
			}
			if gone {
				left++
			}
			blocks[b.frame.blockOf(c)] = true
		}
		r.Gained, r.Lost = vmcRound6(float64(gain)*unit), vmcRound6(float64(loss)*unit)
		switch {
		case gain > 0 && loss > 0:
			for x := 0; x < 3; x++ {
				r.Way[x] = vmcRound6(gainAt[x]/float64(gain) - lossAt[x]/float64(loss))
			}
		case reached > 0 && left > 0:
			for x := 0; x < 3; x++ {
				r.Way[x] = vmcRound6(reachedAt[x]/float64(reached) - leftAt[x]/float64(left))
			}
		}
		heldBefore, wentOut, heldAfter, cameIn := map[string]int{}, map[string]int{}, map[string]int{}, map[string]int{}
		vmcCubesTally(heldBefore, wentOut, cubes, a, b)
		vmcCubesTally(heldAfter, cameIn, cubes, b, a)
		r.Before, r.After = vmcCubesMost(heldBefore, wentOut), vmcCubesMost(heldAfter, cameIn)
		r.Blocks = vmcCubeKeys(blocks)
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Cubes != out[j].Cubes {
			return out[i].Cubes > out[j].Cubes
		}
		return out[i].Gained+out[i].Lost > out[j].Gained+out[j].Lost
	})
	return out
}

// vmcNameMissing says whether names has one other doesn't.
func vmcNameMissing(names, other []string) bool {
	for _, n := range names {
		if !slices.Contains(other, n) {
			return true
		}
	}
	return false
}

// middle is a cube's middle, metres.
func (g VMCGridFrame) middle(c [3]int) [3]float64 {
	return [3]float64{g.Origin[0] + (float64(c[0])+0.5)*g.Cube, g.Origin[1] + (float64(c[1])+0.5)*g.Cube, g.Origin[2] + (float64(c[2])+0.5)*g.Cube}
}

// blockOf is the block a cube is in.
func (g VMCGridFrame) blockOf(c [3]int) [3]int {
	return [3]int{vmcFloorDiv(c[0], g.Block), vmcFloorDiv(c[1], g.Block), vmcFloorDiv(c[2], g.Block)}
}

func vmcRound6(x float64) float64 { return math.Round(x*1e6) / 1e6 }

// ---------- back and forth ----------

// vmcCubesRound is a kept round's grid, for back and forth.
type vmcCubesRound struct {
	n     int
	cubes *vmcCubes
}

// vmcCubesBackForth finds what this round (cur, round n) put back as an earlier kept round had it: hist are
// the kept rounds within vmcCubesWindow before it that have a grid of the same frame, oldest first, the round
// it was compared with last. The cubes that changed this round are joined into places across a gap of a cube
// (a part that moves changes the cubes of its two faces, and those inside it don't change); a place went back
// when most of its cubes are as one earlier round had them (vmcCubeAsWas): the newest such round. A part that
// moves on the same way each round leaves cubes empty again behind it, but the cubes it reaches are new, so
// it isn't going back. For each place: the round it's back to, how many rounds it went back in since it first
// changed (walking back: a round it went back in counts, one that left it alone is passed over, and the round
// before that changed it the first time ends the walk), the rounds that made the way it is now and the way it
// was, its parts, and whether the round's request (asked) named them. Biggest first.
func vmcCubesBackForth(hist []vmcCubesRound, cur *vmcCubes, n int, asked []string) []VMCBackForth {
	if cur == nil || len(hist) < 2 {
		return nil
	}
	for _, h := range hist {
		if !cur.same(h.cubes) {
			return nil
		}
	}
	thr := cur.threshold()
	seq := append(slices.Clone(hist), vmcCubesRound{n: n, cubes: cur})
	last := len(seq) - 1
	base := seq[last-1]
	changed := map[[3]int]bool{}
	for k := range vmcCubesUnion(base.cubes, cur) {
		if vmcCubeChanged(base.cubes, cur, k, thr) {
			changed[k] = true
		}
	}
	// matches says whether most of cubes are in round j as in round i.
	matches := func(cubes [][3]int, i, j int) bool {
		same := 0
		for _, c := range cubes {
			if vmcCubeAsWas(seq[i].cubes, seq[j].cubes, c, thr) {
				same++
			}
		}
		return 2*same > len(cubes)
	}
	// backTo is the newest round before round j's base that most of cubes are in round j as it had them (-1
	// for none).
	backTo := func(cubes [][3]int, j int) int {
		for i := j - 2; i >= 0; i-- {
			if matches(cubes, i, j) {
				return i
			}
		}
		return -1
	}
	// madeBy is the round that made cubes the way round j has them, as the going back and forth goes: the
	// first round from the one it began in (index from) to have them so. Its request says what that way was
	// for: the way it was before it began is made by the round that first went back to it, which was asked
	// for it then ("raise it out of the ground"), not by whatever round first had it long before; only when
	// that's this round itself, the rounds before it began made it. -1 when that reaches back past the rounds
	// looked at (round 0, the starting point, excepted).
	madeBy := func(cubes [][3]int, j, from int) int {
		first := func(i int) int {
			if i == 0 && seq[0].n != 0 {
				return -1
			}
			return seq[i].n
		}
		for i := from; i <= j; i++ {
			if !matches(cubes, i, j) {
				continue
			}
			// Only this round has it so since it began: it's back to how it was before, which the rounds before
			// it made (round 0, say).
			if i == last && from > 0 && matches(cubes, from-1, j) {
				k := from - 1
				for k > 0 && matches(cubes, k-1, j) {
					k--
				}
				return first(k)
			}
			return first(i)
		}
		return seq[j].n
	}
	var out []VMCBackForth
	for _, cubes := range vmcCubesJoin(changed, 2) {
		back := backTo(cubes, last)
		if back < 0 {
			continue
		}
		bf := VMCBackForth{Cubes: len(cubes), Back: seq[back].n, Other: -1, Since: -1}
		bf.Lo, bf.Hi = vmcCubesSpan(cubes)
		// Since when, and how often: walking back from this round.
		from := 0
		for j := last; j >= 1; j-- {
			ch := 0
			for _, c := range cubes {
				if vmcCubeChanged(seq[j-1].cubes, seq[j].cubes, c, thr) {
					ch++
				}
			}
			if 2*ch < len(cubes) {
				continue // left alone that round
			}
			if j == 1 && seq[0].n != 0 {
				break // the round before it is the first looked at: whether it went back can't be told, so it began further back
			}
			if backTo(cubes, j) >= 0 {
				bf.Times++
				continue
			}
			bf.Since, from = seq[j].n, j // changed, not back: where it began
			break
		}
		bf.Made = madeBy(cubes, last, from)
		if o := madeBy(cubes, last-1, from); o != bf.Made {
			bf.Other = o
		}
		bf.Parts = vmcCubesPartsIn(cubes, cur, base.cubes)
		for _, p := range bf.Parts {
			if slices.Contains(asked, p) {
				bf.Asked = true
			}
		}
		out = append(out, bf)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Cubes > out[j].Cubes })
	return out
}

// vmcCubesUnion is the cubes with something in them, or a part's surface passing through them, in either grid.
func vmcCubesUnion(a, b *vmcCubes) map[[3]int]bool {
	out := map[[3]int]bool{}
	for _, g := range []*vmcCubes{a, b} {
		if g == nil {
			continue
		}
		for k := range g.cells {
			out[k] = true
		}
		for k := range g.touch {
			out[k] = true
		}
	}
	return out
}

// ---------- a snap's part ----------

// gridFrame is the frame a round's grid is measured in (nil without a grid): the rig's, holding out round 0's
// backdrops, the ledger's own (held). A visual memory started before the frame kept them (its vmc.json's grid
// has no "backdrops") has them from round 0's facts (vmcRoundZeroHeld).
func (l *VMCLedger) gridFrame() *VMCGridFrame {
	g := l.Rig.Grid
	if g == nil || len(g.Backdrops) > 0 || len(l.held) == 0 {
		return g
	}
	frame := *g
	frame.Backdrops = slices.Clone(l.held)
	return &frame
}

// roundZeroHeld is vmcRoundZeroHeld for the ledger: its frame's, else round 0's facts' (where they can't be
// read, none: the rule alone decides each round, as it did). A page or a picture has no backdrops.
func (l *VMCLedger) roundZeroHeld() []string {
	if g := l.Rig.Grid; g != nil && len(g.Backdrops) > 0 {
		return g.Backdrops
	}
	if l.Rig.Kind == "page" || l.Rig.Kind == "picture" {
		return nil
	}
	f0, err := l.Facts(0)
	if err != nil {
		return nil
	}
	return vmcRoundZeroHeld(l.Rig.Grid, f0)
}

// vmcRoundZeroHeld are the parts round 0 left out (a floor, a sky round all the rest), which every later round's
// cube grid and comparison hold out too (vmcSubjectParts): the frame's (vmc.json's grid), else what round 0's
// grid said it left out (a visual memory started before the frame kept them), else round 0's backdrops by the
// comparison's rule, worked out from f0, round 0's facts (one without a grid: started with the grid off, or
// before the grid came). nil for none.
func vmcRoundZeroHeld(frame *VMCGridFrame, f0 VMCFacts) []string {
	if frame != nil && len(frame.Backdrops) > 0 {
		return frame.Backdrops
	}
	if f0.Grid != nil && len(f0.Grid.Backdrops) > 0 {
		return vmcHeldBackdrops(f0.Grid.Backdrops)
	}
	var names []string
	for name := range vmcBackdrops(f0.holding(nil)) {
		names = append(names, name)
	}
	slices.Sort(names)
	return vmcHeldBackdrops(names)
}

// vmcCubesForRound fills a round's cube regions and its back and forth (Snap, holding the lock): compared
// with the base round's grid, and with the kept rounds before it within vmcCubesWindow. Nothing when the
// visual memory has no grid, or either round's grid wasn't measured (the facts' own notes say why).
func (l *VMCLedger) vmcCubesForRound(round *VMCRound, base, cur VMCFacts) {
	if l.Rig.Grid == nil {
		return
	}
	now, err := vmcCubesOf(cur)
	if err != nil && cur.Grid != nil && cur.Grid.Skipped == "" {
		round.Notes = append(round.Notes, "The cube grid couldn't be read: "+err.Error()+".")
	}
	was, _ := vmcCubesOf(base)
	if now != nil && was != nil && was.frame.sameCubes(now.frame) && was.measure != now.measure {
		round.Notes = append(round.Notes, fmt.Sprintf("The cube grid was measured a new way this round (it now sees a part in every cube its surface passes through), so its cubes weren't compared with round %d's.", round.Base))
	}
	if now == nil || was == nil || !was.same(now) {
		return
	}
	round.CubesCompared = true
	round.Cubes = vmcCubesCompare(was, now)
	var hist []vmcCubesRound
	rounds, _ := l.AllRounds()
	for _, r := range rounds {
		if r.Rejected || r.N >= round.N || r.N < round.N-vmcCubesWindow || r.N > round.Base {
			continue
		}
		f := base
		if r.N != round.Base {
			if f, err = l.Facts(r.N); err != nil {
				continue
			}
		}
		if g, err := vmcCubesOf(f); err == nil && g != nil && g.same(now) {
			hist = append(hist, vmcCubesRound{n: r.N, cubes: g})
		}
	}
	if len(hist) == 0 || hist[len(hist)-1].n != round.Base {
		return
	}
	// A place that went back through a change made with an asked part (the stick shortened to lift the asked
	// bucket, the rear rail lowered to match the asked front one) went back as asked: the parts the settle rule
	// counts as changed with an asked one (vmcCoupledParts) count as asked here too, as they aren't breaks there.
	// Warned of a seesaw nobody asked for, a model would undo the asked fix.
	asked := slices.Clone(round.Asked.Parts)
	for _, p := range vmcCoupledParts(*round, base, cur) {
		asked = vmcAddName(asked, p)
	}
	round.BackAndForth = vmcCubesBackForth(hist, now, round.N, asked)
}

// ---------- still and busy ----------

// vmcCubesStillBusy is the brief's line on which blocks of the grid have stayed as they were and which change
// most, from the kept rounds' own records (their regions' blocks): no grid is read again. now is the newest
// round's grid (the blocks with something in them are the ones said). "" with fewer than two such blocks or
// three rounds compared.
func vmcCubesStillBusy(rounds []VMCRound, now *vmcCubes, curN int) string {
	if now == nil {
		return ""
	}
	counted := 0
	changed := map[[3]int][]int{}
	parts := map[[3]int]map[string]int{}
	for _, r := range rounds {
		if r.Rejected || !r.CubesCompared || r.N > curN {
			continue
		}
		counted++
		for _, reg := range r.Cubes {
			for _, b := range reg.Blocks {
				if list := changed[b]; len(list) == 0 || list[len(list)-1] != r.N {
					changed[b] = append(list, r.N)
				}
				if parts[b] == nil {
					parts[b] = map[string]int{}
				}
				for _, p := range append(slices.Clone(reg.Before), reg.After...) {
					parts[b][p]++
				}
			}
		}
	}
	held := map[[3]int]bool{}
	for c := range now.cells {
		held[now.frame.blockOf(c)] = true
	}
	blocks := vmcCubeKeys(held)
	if counted < 3 || len(blocks) < 2 {
		return ""
	}
	lastOf := func(b [3]int) int {
		if list := changed[b]; len(list) > 0 {
			return list[len(list)-1]
		}
		return 0
	}
	// Still: blocks not changed in the last two rounds, by the round they last changed in, stillest first.
	byLast := map[int][][3]int{}
	var lasts []int
	for _, b := range blocks {
		last := lastOf(b)
		if last > curN-2 {
			continue
		}
		if byLast[last] == nil {
			lasts = append(lasts, last)
		}
		byLast[last] = append(byLast[last], b)
	}
	sort.Ints(lasts)
	// Busiest: the block that changed in the most rounds (two at least).
	var busiest [3]int
	most := 0
	for _, b := range blocks {
		n := len(changed[b])
		if n > most || n == most && n > 0 && lastOf(b) > lastOf(busiest) {
			busiest, most = b, n
		}
	}
	// A block is named on the axes the blocks named differ along.
	var named [][3]int
	for _, last := range lasts[:min(2, len(lasts))] {
		named = append(named, byLast[last][:min(3, len(byLast[last]))]...)
	}
	if most >= 2 {
		named = append(named, busiest)
	}
	vary := [3]bool{}
	for _, b := range named {
		for a := 0; a < 3; a++ {
			vary[a] = vary[a] || b[a] != named[0][a]
		}
	}
	var said []string
	if len(lasts) > 0 {
		var groups []string
		for i, last := range lasts[:min(2, len(lasts))] {
			var names []string
			for _, b := range byLast[last] {
				names = append(names, now.frame.blockWords(b, vary))
			}
			what := vmcAndList(names[:min(len(names), 3)], 3)
			if len(names) > 3 {
				what += fmt.Sprintf(" and %d more", len(names)-3)
			}
			if i == 0 {
				groups = append(groups, fmt.Sprintf("Still since round %d: %s", last, what))
			} else {
				groups = append(groups, fmt.Sprintf("since round %d: %s", last, what))
			}
		}
		said = append(said, strings.Join(groups, "; ")+".")
	}
	if most >= 2 {
		names := make([]string, 0, len(parts[busiest]))
		for p := range parts[busiest] {
			names = append(names, p)
		}
		sort.Slice(names, func(i, j int) bool {
			a, b := parts[busiest][names[i]], parts[busiest][names[j]]
			return a > b || a == b && names[i] < names[j]
		})
		around := ""
		if len(names) > 0 {
			around = "around " + vmcAndList(vmcShownList(names[:min(2, len(names))]), 2) + " ("
		}
		where := now.frame.blockWords(busiest, vary)
		if around != "" {
			where += ")"
		}
		said = append(said, fmt.Sprintf("Busiest: %s%s, changed in %d of %d rounds.", around, where, most, counted))
	}
	return strings.Join(said, " ")
}

// blockWords is a block as the brief names it: "the block at x 1.9 to 5.6 m", on the axes the blocks with
// something in them differ along (all three when they don't).
func (g VMCGridFrame) blockWords(b [3]int, vary [3]bool) string {
	lo := [3]int{b[0] * g.Block, b[1] * g.Block, b[2] * g.Block}
	hi := [3]int{lo[0] + g.Block - 1, lo[1] + g.Block - 1, lo[2] + g.Block - 1}
	if !vary[0] && !vary[1] && !vary[2] {
		vary = [3]bool{true, true, true}
	}
	return "the block at " + g.spanWordsOn(lo, hi, vary)
}

// ---------- spaces kept empty ----------

// vmcEmptySettled says whether a settlement is of a space kept empty.
func vmcEmptySettled(se VMCSettled) bool { return se.Empty != nil }

// vmcEmptyCubes are a space's cubes in a frame: those whose middles are inside its box (and in its mask,
// when it has one).
func vmcEmptyCubes(g VMCGridFrame, sp VMCEmptySpace) [][3]int {
	lo, hi, ok := g.cubesInside(sp.Box)
	if !ok {
		return nil
	}
	var mask []byte
	if sp.Cubes != "" {
		var err error
		if mask, err = base64.StdEncoding.DecodeString(sp.Cubes); err != nil {
			return nil
		}
	}
	var out [][3]int
	i := 0
	for z := lo[2]; z <= hi[2]; z++ {
		for y := lo[1]; y <= hi[1]; y++ {
			for x := lo[0]; x <= hi[0]; x++ {
				if mask == nil || i/8 < len(mask) && mask[i/8]&(1<<(i%8)) != 0 {
					out = append(out, [3]int{x, y, z})
				}
				i++
			}
		}
	}
	return out
}

// cubesInside is the cubes whose middles are inside a box in metres: the lowest and highest on each axis.
func (g VMCGridFrame) cubesInside(box [2][3]float64) (lo, hi [3]int, ok bool) {
	for a := 0; a < 3; a++ {
		lo[a] = int(math.Ceil((box[0][a]-g.Origin[a])/g.Cube - 0.5 - 1e-9))
		hi[a] = int(math.Floor((box[1][a]-g.Origin[a])/g.Cube - 0.5 + 1e-9))
		if hi[a] < lo[a] {
			return lo, hi, false
		}
	}
	return lo, hi, true
}

// vmcEmptyFilled is what fills a space's cubes in a grid: the cubes filled past the threshold (or that an open
// part's surface passes through), their samples inside, and their parts, most first.
func vmcEmptyFilled(c *vmcCubes, cubes [][3]int) (filled [][3]int, samples int, parts []string) {
	thr := c.threshold()
	for _, x := range cubes {
		cell := c.cell(x)
		if cell.fill == vmcCubeSurface || int(cell.fill) >= thr {
			filled = append(filled, x)
			samples += vmcCubeSamples(cell.fill)
		}
	}
	return filled, samples, vmcCubesPartsIn(filled, c)
}

// vmcEmptyFillWords is what fills a space, as a break says it: "Fork_L, 2 cubes, 0.04 m3".
func vmcEmptyFillWords(c *vmcCubes, filled [][3]int, samples int, parts []string) string {
	vol := float64(samples) / float64(c.full) * c.frame.Cube * c.frame.Cube * c.frame.Cube
	who := "something"
	if len(parts) > 0 {
		who = vmcAndList(parts, 3)
	}
	cubes := plural(len(filled), "cube")
	if samples == 0 {
		return fmt.Sprintf("%s, %s (a surface only)", who, cubes)
	}
	return fmt.Sprintf("%s, %s, %s m3", who, cubes, vmcCubesVolume(vol))
}

// vmcCheckEmpties checks the spaces kept empty against a round's grid (vmcSettleRound): one something now fills
// past the threshold is broken (said with what fills it), one clear again holds. A round whose grid wasn't
// measured leaves them as they were, with a note.
func vmcCheckEmpties(empties []VMCSettled, round *VMCRound, cur VMCFacts) {
	if len(empties) == 0 {
		return
	}
	c, err := vmcCubesOf(cur)
	if c == nil {
		why := "the cube grid wasn't measured this round"
		if err != nil {
			why += " (" + strings.TrimSuffix(err.Error(), ".") + ")"
		}
		round.Notes = append(round.Notes, fmt.Sprintf("The %s kept empty couldn't be checked: %s.", plural(len(empties), "space"), why))
		return
	}
	for i := range empties {
		se := &empties[i]
		filled, samples, parts := vmcEmptyFilled(c, vmcEmptyCubes(c.frame, *se.Empty))
		if se.Empty.Measure != c.measure {
			// Kept while the grid was measured another way: a thin or open part's surface this way sees in it, which
			// that way could miss, isn't this round's doing. Those cubes are left out of it, the round's notes say
			// so, and it's checked this way from now on. Sample points inside a part are counted alike both ways,
			// so what fills a cube past the threshold breaks it as before; a space broken before stays as it is.
			var seen [][3]int
			for _, x := range filled {
				if c.cell(x).fill == vmcCubeSurface {
					seen = append(seen, x)
				}
			}
			if len(seen) > 0 && se.State != "broken" {
				vmcEmptyLeaveOut(c.frame, se.Empty, seen)
				round.Notes = append(round.Notes, fmt.Sprintf("The cube grid was measured a new way this round, and it sees %s in %s of the space kept empty %q, which the earlier way could miss: %s left out of the space.",
					vmcOr(vmcAndList(vmcShownList(vmcCubesPartsIn(seen, c)), 3), "something"), plural(len(seen), "cube"), se.Empty.Name,
					map[bool]string{true: "it's", false: "they're"}[len(seen) == 1]))
				filled, samples, parts = vmcEmptyFilled(c, vmcEmptyCubes(c.frame, *se.Empty))
			}
			se.Empty.Measure = c.measure
		}
		if len(filled) == 0 {
			if se.State == "broken" {
				round.Notes = append(round.Notes, fmt.Sprintf("The space kept empty %q is clear again.", se.Empty.Name))
			}
			se.State, se.BrokenIn = "holds", 0
			continue
		}
		fresh := se.State != "broken"
		if fresh {
			se.BrokenIn = round.N
		}
		se.State = "broken"
		round.Broken = append(round.Broken, VMCBroken{Part: se.Part, Since: se.Since, Request: se.Request, Change: vmcEmptyFillWords(c, filled, samples, parts),
			By: se.By, Empty: se.Empty.Name, Filled: fresh})
	}
}

// vmcEmptyLeaveOut leaves cubes out of a space kept empty: its mask, over its box's cubes, without them.
func vmcEmptyLeaveOut(g VMCGridFrame, sp *VMCEmptySpace, out [][3]int) {
	lo, hi, ok := g.cubesInside(sp.Box)
	if !ok {
		return
	}
	keep := map[[3]int]bool{}
	for _, c := range vmcEmptyCubes(g, *sp) {
		keep[c] = true
	}
	for _, c := range out {
		delete(keep, c)
	}
	mask := make([]byte, ((hi[0]-lo[0]+1)*(hi[1]-lo[1]+1)*(hi[2]-lo[2]+1)+7)/8)
	i := 0
	for z := lo[2]; z <= hi[2]; z++ {
		for y := lo[1]; y <= hi[1]; y++ {
			for x := lo[0]; x <= hi[0]; x++ {
				if keep[[3]int{x, y, z}] {
					mask[i/8] |= 1 << (i % 8)
				}
				i++
			}
		}
	}
	sp.Cubes = base64.StdEncoding.EncodeToString(mask)
}

// vmcKeepEmptyHand keeps a space empty by hand at round n (cur its facts): box, a box in metres whose cubes
// are all empty now, or between, two parts, the cubes in the box round both that are empty now. Refused, with
// words, without a grid, when the space isn't empty now (how full it is), or isn't in the grid. A space of the
// same name is replaced.
func vmcKeepEmptyHand(s *VMCSettledFile, frame *VMCGridFrame, n int, cur VMCFacts, name string, box *[2][3]float64, between []string, why string) error {
	name, why = strings.TrimSpace(name), strings.TrimSpace(why)
	switch {
	case name == "":
		return errors.New("give the space a name (--name), such as \"between the forks\"")
	case utf8.RuneCountInString(name) > vmcEmptyNameMax:
		return fmt.Errorf("a space's name can be %d characters at most", vmcEmptyNameMax)
	case strings.ContainsFunc(name, vmcUnshowable):
		return errors.New("a space's name can't hold control characters")
	case (box == nil) == (len(between) == 0):
		return errors.New("give the space as a box (--box x0,y0,z0,x1,y1,z1, in metres) or as the space between two parts (--between A,B)")
	}
	if frame == nil {
		return errors.New("this visual memory has no cube grid (it was started with --grid off, or by an older Chimera, or isn't of a Blender subject), and a space is kept empty in it: start it again to have one")
	}
	c, err := vmcCubesOf(cur)
	if err != nil {
		return fmt.Errorf("the cube grid wasn't measured in round %d (%s), so no space can be kept empty from it", n, strings.TrimSuffix(err.Error(), "."))
	}
	if c == nil {
		return fmt.Errorf("round %d has no cube grid, so no space can be kept empty from it", n)
	}
	sp := VMCEmptySpace{Name: name, Measure: c.measure}
	var cubes [][3]int
	if box != nil {
		for _, x := range append(box[0][:], box[1][:]...) {
			if !vmcFinite(x) || math.Abs(x) > 1e9 {
				return fmt.Errorf("a box is six numbers in metres, not %v", *box)
			}
		}
		for a := 0; a < 3; a++ {
			sp.Box[0][a], sp.Box[1][a] = math.Min(box[0][a], box[1][a]), math.Max(box[0][a], box[1][a])
		}
		cubes = vmcEmptyCubes(c.frame, sp)
		if len(cubes) == 0 {
			return fmt.Errorf("the box holds no cube's middle: make it at least a cube across (the grid's cubes are %s m)", vmcCubesMetres(c.frame.Cube))
		}
		in := false
		for _, x := range cubes {
			in = in || c.blocks[c.frame.blockOf(x)]
		}
		if !in {
			return fmt.Errorf("the box is outside the cube grid, which round %d measured at %s", n, c.extentWords())
		}
	} else {
		if len(between) != 2 || strings.TrimSpace(between[0]) == "" || strings.TrimSpace(between[1]) == "" || strings.TrimSpace(between[0]) == strings.TrimSpace(between[1]) {
			return errors.New("--between takes two parts: A,B")
		}
		parts := vmcStParts(cur.Parts)
		var boxes [2][2][3]float64
		for i, p := range between {
			p = strings.TrimSpace(p)
			part, ok := parts[p]
			if !ok {
				return fmt.Errorf("there's no part called %q in round %d%s", p, n, vmcStNamesLike(p, vmcStPartNames(cur.Parts)))
			}
			if !part.Render || !vmcCmpHasBox(part) {
				return fmt.Errorf("%s has nothing that renders in round %d", p, n)
			}
			boxes[i] = part.Box
			sp.Between = append(sp.Between, p)
		}
		for a := 0; a < 3; a++ {
			sp.Box[0][a] = math.Min(boxes[0][0][a], boxes[1][0][a])
			sp.Box[1][a] = math.Max(boxes[0][1][a], boxes[1][1][a])
		}
		lo, hi, ok := c.frame.cubesInside(sp.Box)
		var mask []byte
		count, i := 0, 0
		if ok {
			total := (hi[0] - lo[0] + 1) * (hi[1] - lo[1] + 1) * (hi[2] - lo[2] + 1)
			mask = make([]byte, (total+7)/8)
			for z := lo[2]; z <= hi[2]; z++ {
				for y := lo[1]; y <= hi[1]; y++ {
					for x := lo[0]; x <= hi[0]; x++ {
						if cell := c.cell([3]int{x, y, z}); cell.fill == 0 {
							mask[i/8] |= 1 << (i % 8)
							count++
							cubes = append(cubes, [3]int{x, y, z})
						}
						i++
					}
				}
			}
		}
		if count == 0 {
			return fmt.Errorf("there's no empty cube between %s and %s in round %d's grid (its cubes are %s m): give the space as a box instead (--box)", sp.Between[0], sp.Between[1], n, vmcCubesMetres(c.frame.Cube))
		}
		if count < i {
			sp.Cubes = base64.StdEncoding.EncodeToString(mask)
		}
	}
	if filled, samples, parts := vmcEmptyFilled(c, cubes); len(filled) > 0 {
		vol := float64(samples) / float64(c.full) * c.frame.Cube * c.frame.Cube * c.frame.Cube
		most := ""
		if len(parts) > 0 {
			most = ", mostly " + vmcShown(parts[0])
		}
		return fmt.Errorf("the space isn't empty now: %d of its %s %s filled in round %d (%s m3)%s", len(filled), plural(len(cubes), "cube"),
			map[bool]string{true: "is", false: "are"}[len(filled) == 1], n, vmcCubesVolume(vol), most)
	}
	if why == "" {
		why = "kept empty by hand"
	}
	part := vmcEmptyPrefix + name
	s.Settled = slices.DeleteFunc(s.Settled, func(o VMCSettled) bool { return o.Part == part })
	s.Settled = append(s.Settled, VMCSettled{Part: part, Since: n, Request: why, By: "hand", State: "holds", Empty: &sp})
	return nil
}

// KeepEmpty keeps a space empty by hand at the newest round the ratchet kept (vmcKeepEmptyHand): name, and box
// (metres) or the two parts it lies between.
func (l *VMCLedger) KeepEmpty(ctx context.Context, name string, box *[2][3]float64, between []string, why string) error {
	return l.changeSettled(ctx, func(n int, cur VMCFacts) error {
		return vmcKeepEmptyHand(&l.Settled, l.Rig.Grid, n, cur, name, box, between, why)
	})
}

// ---------- words ----------

// spanWords is cubes lo to hi as a place: "x 4.3 to 5.7 m, y -0.8 to 1.1 m, height 0 to 1.4 m".
func (g VMCGridFrame) spanWords(lo, hi [3]int) string {
	return g.spanWordsOn(lo, hi, [3]bool{true, true, true})
}

func (g VMCGridFrame) spanWordsOn(lo, hi [3]int, on [3]bool) string {
	var parts []string
	for a, axis := range []string{"x", "y", "height"} {
		if !on[a] {
			continue
		}
		from := g.Origin[a] + float64(lo[a])*g.Cube
		to := g.Origin[a] + float64(hi[a]+1)*g.Cube
		parts = append(parts, fmt.Sprintf("%s %s to %s m", axis, g.num(from), g.num(to)))
	}
	return strings.Join(parts, ", ")
}

// num is a length in metres as the grid's words say it: with as many decimals as its cubes need (one for
// cubes of 0.2 m or more).
func (g VMCGridFrame) num(v float64) string {
	d := int(math.Ceil(-math.Log10(g.Cube / 2)))
	d = max(1, min(4, d))
	s := strconv.FormatFloat(v, 'f', d, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if s == "-0" {
		s = "0"
	}
	return s
}

// vmcCubesMetres is a size in metres: two decimals, or as many more as keep it within 1% of itself (four at
// most): 0.47, 0.125, 0.0625.
func vmcCubesMetres(v float64) string {
	for d := 2; ; d++ {
		s := strconv.FormatFloat(v, 'f', d, 64)
		shown, _ := strconv.ParseFloat(s, 64)
		if d == 4 || math.Abs(shown-v) <= 0.01*math.Abs(v) {
			return s
		}
	}
}

// vmcBoxNum is a box's corner in metres as the person gave it: to the millimetre, no trailing zeros.
func vmcBoxNum(v float64) string {
	s := strconv.FormatFloat(math.Round(v*1000)/1000, 'f', 3, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "-0" {
		s = "0"
	}
	return s
}

// vmcCubesVolume is a volume in cubic metres: two decimals, three below 0.1, "under 0.001" below that.
func vmcCubesVolume(v float64) string {
	switch {
	case v >= 0.1:
		return strconv.FormatFloat(v, 'f', 2, 64)
	case v >= 0.001:
		return strconv.FormatFloat(v, 'f', 3, 64)
	}
	return "under 0.001"
}

// extentWords is where the grid measured: "x -1.8 to 5.7 m, y -1.7 to 2 m, height 0 to 3.7 m".
func (c *vmcCubes) extentWords() string {
	lo, hi, ok := c.extent()
	if !ok {
		return "no block"
	}
	return c.frame.spanWords(lo, hi)
}

// extent is the cubes of the blocks measured: the lowest and highest on each axis.
func (c *vmcCubes) extent() (lo, hi [3]int, ok bool) {
	first := true
	for b := range c.blocks {
		for a := 0; a < 3; a++ {
			l, h := b[a]*c.frame.Block, b[a]*c.frame.Block+c.frame.Block-1
			if first || l < lo[a] {
				lo[a] = l
			}
			if first || h > hi[a] {
				hi[a] = h
			}
		}
		first = false
	}
	return lo, hi, !first
}

// vmcCubesWayWords is which way a region's material went: "up and toward +x", from its Way (the axes along
// which it went at least half a cube and half as far as along the most). "" when it didn't go anywhere to say.
func vmcCubesWayWords(way [3]float64, cube float64) string {
	most := math.Max(math.Abs(way[0]), math.Max(math.Abs(way[1]), math.Abs(way[2])))
	if most < cube/2 {
		return ""
	}
	var out []string
	if d := way[2]; math.Abs(d) >= most/2 && math.Abs(d) >= cube/2 {
		out = append(out, map[bool]string{true: "up", false: "down"}[d > 0])
	}
	for a, axis := range []string{"x", "y"} {
		if d := way[a]; math.Abs(d) >= most/2 && math.Abs(d) >= cube/2 {
			out = append(out, "toward "+map[bool]string{true: "+", false: "-"}[d > 0]+axis)
		}
	}
	return vmcAndList(out, 3)
}

// vmcCubesAround is "around Bucket and Stick": a place's parts, at most three, shown.
func vmcCubesAround(parts []string) string {
	if len(parts) == 0 {
		return ""
	}
	return "around " + vmcAndList(vmcShownList(parts[:min(3, len(parts))]), 3)
}

// vmcCubesRegionWords is a region of the grid that changed, in words: "9 cubes around Bucket and Stick (x 4.3
// to 5.7 m, …): 0.05 m3 filled, 0.06 m3 emptied, going up".
func vmcCubesRegionWords(g VMCGridFrame, r VMCCubeRegion) string {
	var parts []string
	for _, p := range append(slices.Clone(r.After), r.Before...) {
		parts = vmcAddName(parts, p)
	}
	s := plural(r.Cubes, "cube")
	if a := vmcCubesAround(parts); a != "" {
		s += " " + a
	}
	s += " (" + g.spanWords(r.Lo, r.Hi) + ")"
	var what []string
	if r.Gained > 0 {
		what = append(what, vmcCubesVolume(r.Gained)+" m3 filled")
	}
	if r.Lost > 0 {
		what = append(what, vmcCubesVolume(r.Lost)+" m3 emptied")
	}
	if len(what) == 0 {
		what = append(what, "where a part's surface was or is")
	}
	if way := vmcCubesWayWords(r.Way, g.Cube); way != "" {
		what = append(what, "going "+way)
	}
	return s + ": " + strings.Join(what, ", ")
}

// vmcCubesLines are a round's regions as the brief and ledger.md say them: a line a region, the biggest
// vmcCubesSaid, then the rest counted. Nothing when no cube changed (or the grid wasn't compared).
func vmcCubesLines(g *VMCGridFrame, r VMCRound) []string {
	if g == nil || !r.CubesCompared || len(r.Cubes) == 0 {
		return nil
	}
	out := []string{fmt.Sprintf("In the cube grid (%s m cubes), %s changed:", vmcCubesMetres(g.Cube), plural(len(r.Cubes), "place"))}
	for _, reg := range r.Cubes[:min(len(r.Cubes), vmcCubesSaid)] {
		out = append(out, "  "+vmcCubesRegionWords(*g, reg)+".")
	}
	if rest := r.Cubes[min(len(r.Cubes), vmcCubesSaid):]; len(rest) > 0 {
		n := 0
		for _, reg := range rest {
			n += reg.Cubes
		}
		out = append(out, fmt.Sprintf("  and %s more, %s in all.", plural(len(rest), "place"), plural(n, "cube")))
	}
	return out
}

// vmcTimesWords is how many times: "once", "twice", "3 times".
func vmcTimesWords(n int) string {
	switch n {
	case 1:
		return "once"
	case 2:
		return "twice"
	}
	return strconv.Itoa(n) + " times"
}

// vmcBackRequest is what round n was asked, as a back and forth quotes it: the list item ("- the bucket sinks
// 0.2 m") or sentence of the request that names most of the place's parts' words, with the sentence after a
// sentence when both fit; when none does, its first sentence. A sentence that only leads into a list ("It
// renders, but the shape has these problems:") says nothing of what was asked, so the list goes with it, its
// only item whole and several shortened, or in its place when it names none of the parts: the regression
// study's person named parts by their lines ("k.beam on line 39"), and every quote was the lead-in alone. Short.
// rounds may be as vmcShownRound shows them: their line breaks, shown as ␊, still end a sentence.
func vmcBackRequest(rounds []VMCRound, n int, parts []string) string {
	for _, r := range rounds {
		if r.N != n {
			continue
		}
		words := strings.TrimSpace(strings.ReplaceAll(r.Asked.Words, "\u240a", "\n"))
		if words == "" {
			return ""
		}
		var keys []string
		for _, p := range parts {
			for _, k := range vmcStNameWords(p) {
				keys = vmcAddName(keys, k)
			}
		}
		units := vmcRequestUnits(words)
		if len(units) == 0 {
			return ""
		}
		best, most := 0, 0
		for i, u := range units {
			if k := vmcStNamedIn(u.text, keys); k > most {
				best, most = i, k
			}
		}
		quote := units[best].text
		var items []string // the list it leads into, when it's a lead-in
		for i := best + 1; !units[best].item && strings.HasSuffix(quote, ":") && i < len(units) && units[i].item; i++ {
			items = append(items, units[i].text)
		}
		switch next := best + 1; {
		case len(items) > 0 && most == 0:
			quote = vmcBackItems(items)
		case len(items) > 0:
			quote += " " + vmcBackItems(items)
		case !units[best].item && next < len(units) && !units[next].item && len([]rune(quote))+1+len([]rune(units[next].text)) <= vmcBackQuoteMax:
			// A sentence and the one after it when both fit: "The lift looks low. Raise it by a metre."
			quote += " " + units[next].text
		}
		return vmcQuote(vmcShown(quote), vmcBackQuoteMax)
	}
	return ""
}

// vmcBackForthLine is a back and forth as the brief leads with it (not asked): where, the round it's as again,
// how often since when, which rounds made each way and what they were asked, and what to do about it, worded
// to stop the going back and forth without ordering an undo (told "put it back", models undid the asked fix:
// the regression study, tests/vmc/ab).
func vmcBackForthLine(g VMCGridFrame, bf VMCBackForth, rounds []VMCRound) string {
	return "BACK AND FORTH: " + vmcBackForthWords(g, bf, rounds) +
		" Decide which version the person wants before changing it again, and say which in your note."
}

// vmcBackForthWords is what a back and forth is, in words for a model or a person: "the cubes around Bucket
// and Stick (x …) are as they were in round 8 again; this region has gone back and forth 4 times since round
// 6. Round 6 made it this way (…); round 5 made it the other way (…)."
func vmcBackForthWords(g VMCGridFrame, bf VMCBackForth, rounds []VMCRound) string {
	var s strings.Builder
	fmt.Fprintf(&s, "the cubes %s (%s) are as they were in round %d again; ", vmcOr(vmcCubesAround(bf.Parts), "of the grid"), g.spanWords(bf.Lo, bf.Hi), bf.Back)
	if bf.Since >= 0 {
		fmt.Fprintf(&s, "this region has gone back and forth %s since round %d.", vmcTimesWords(bf.Times), bf.Since)
	} else {
		fmt.Fprintf(&s, "this region has gone back and forth %s.", vmcTimesWords(bf.Times))
	}
	s.WriteString(vmcBackMadeWords(bf, rounds))
	return s.String()
}

// vmcBackMadeWords says which rounds made the two ways and what they were asked: " Round 5 made it this way
// ("…"); round 6 made it the other way ("…")."
func vmcBackMadeWords(bf VMCBackForth, rounds []VMCRound) string {
	var made []string
	way := func(n int, which string) string {
		if n == 0 {
			return "round 0, the starting point, had it " + which
		}
		s := fmt.Sprintf("round %d made it %s", n, which)
		if q := vmcBackRequest(rounds, n, bf.Parts); q != "" {
			s += " (" + q + ")"
		}
		return s
	}
	if bf.Made >= 0 {
		made = append(made, way(bf.Made, "this way"))
	}
	if bf.Other >= 0 && bf.Other != bf.Made {
		made = append(made, way(bf.Other, "the other way"))
	}
	if len(made) == 0 {
		return ""
	}
	return " " + vmcCapital(strings.Join(made, "; ")) + "."
}

// vmcBackForthAskedLine is a back and forth the round's request asked for, as the change section says it.
func vmcBackForthAskedLine(g VMCGridFrame, bf VMCBackForth) string {
	since := ""
	if bf.Since >= 0 {
		since = fmt.Sprintf(" since round %d", bf.Since)
	}
	return fmt.Sprintf("Back and forth, as asked: the cubes %s (%s) are as they were in round %d again (it has gone back and forth %s%s).",
		vmcOr(vmcCubesAround(bf.Parts), "of the grid"), g.spanWords(bf.Lo, bf.Hi), bf.Back, vmcTimesWords(bf.Times), since)
}

// vmcBackForthLines are a round's back and forth as the brief leads with them: those the request didn't ask
// for, the biggest vmcBackSaid, then the rest named in one line. None for a round the ratchet didn't keep (its
// state isn't the one to build on).
func vmcBackForthLines(g *VMCGridFrame, r VMCRound, rounds []VMCRound) []string {
	if g == nil || r.Rejected {
		return nil
	}
	var out []string
	var rest []string
	for _, bf := range r.BackAndForth {
		if bf.Asked {
			continue
		}
		if len(out) < vmcBackSaid {
			out = append(out, vmcBackForthLine(*g, bf, rounds))
			continue
		}
		rest = append(rest, vmcOr(vmcCubesAround(bf.Parts), "elsewhere")+" (as in round "+strconv.Itoa(bf.Back)+")")
	}
	if len(rest) > 0 {
		out = append(out, "BACK AND FORTH too: "+vmcAndList(rest, 4)+".")
	}
	return out
}

// vmcBackForthAskedLines are the back and forth a round's request asked for (none for a round not kept): two
// a line each, the rest in one.
func vmcBackForthAskedLines(g *VMCGridFrame, r VMCRound) []string {
	if g == nil || r.Rejected {
		return nil
	}
	var out, rest []string
	for _, bf := range r.BackAndForth {
		if !bf.Asked {
			continue
		}
		if len(out) < vmcBackSaid {
			out = append(out, vmcBackForthAskedLine(*g, bf))
			continue
		}
		rest = append(rest, vmcOr(vmcCubesAround(bf.Parts), "elsewhere")+" (as in round "+strconv.Itoa(bf.Back)+")")
	}
	if len(rest) > 0 {
		out = append(out, "Back and forth too, as asked: "+vmcAndList(rest, 4)+".")
	}
	return out
}

// vmcEmptyWhat is a space kept empty as the settled list names it: `space "between the forks", kept empty`.
func vmcEmptyWhat(se VMCSettled) string {
	return fmt.Sprintf("space %q, kept empty", se.Empty.Name)
}

// vmcEmptyBrokenLine is a broken space kept empty as the brief leads with it: "BROKEN: something now fills
// the space kept empty "between the forks" (since round 4): Fork_L, 2 cubes, 0.04 m3." and what to do.
func vmcEmptyBrokenLine(b VMCBroken, r VMCRound) string {
	now := "now"
	if !b.Filled {
		now = "still"
	}
	s := fmt.Sprintf("BROKEN: something %s fills the space kept empty %q (since round %d): %s.", now, b.Empty, b.Since, b.Change)
	switch {
	case b.Filled && b.Request != "" && b.Request != "kept empty by hand":
		s += fmt.Sprintf("\n  It was kept empty by hand in round %d (%s). Clear it, or ask the person.", b.Since, vmcQuote(b.Request, vmcAskedChars))
	case b.Filled:
		s += fmt.Sprintf("\n  It was kept empty by hand in round %d. Clear it, or ask the person.", b.Since)
	default:
		s += "\n  Clear it, or ask the person."
	}
	return s
}

// ---------- maps for a person ----------

// vmcCubesMapWords is a round's grid as layer maps, a layer a cube's height, lowest first: a row a cube along
// y (the lowest on top), a column a cube along x (the lowest on the left): # full, + partly full, . empty, s a
// thin or open part's surface only. heat, when given, is drawn instead: how many rounds each cube changed in
// (. never, 1 to 9, * ten or more).
func vmcCubesMapWords(c *vmcCubes, heat map[[3]int]int) string {
	lo, hi, ok := c.extent()
	if !ok {
		return "The grid measured nothing in this round.\n"
	}
	g := c.frame
	var b strings.Builder
	fmt.Fprintf(&b, "Cubes of %s m. x %s to %s m left to right, y %s m on top to %s m at the bottom.\n", vmcCubesMetres(g.Cube),
		g.num(g.Origin[0]+float64(lo[0])*g.Cube), g.num(g.Origin[0]+float64(hi[0]+1)*g.Cube),
		g.num(g.Origin[1]+float64(lo[1])*g.Cube), g.num(g.Origin[1]+float64(hi[1]+1)*g.Cube))
	if heat == nil {
		b.WriteString("# full, + partly full, . empty, s a thin or open part's surface only.\n")
	} else {
		b.WriteString("How many rounds each cube changed in: . none, 1 to 9, * ten or more.\n")
	}
	// Only the layers with something in them (or that changed): the blocks' empty layers above and below say
	// nothing.
	zlo, zhi := hi[2]+1, lo[2]-1
	for k := range c.cells {
		zlo, zhi = min(zlo, k[2]), max(zhi, k[2])
	}
	for k, n := range heat {
		if n > 0 {
			zlo, zhi = min(zlo, k[2]), max(zhi, k[2])
		}
	}
	if zlo > zhi {
		b.WriteString("\nEvery cube is empty.\n")
		return b.String()
	}
	if zlo > lo[2] || zhi < hi[2] {
		fmt.Fprintf(&b, "The layers from height %s to %s m hold something; those above and below, up to the blocks' edges, are empty.\n",
			g.num(g.Origin[2]+float64(zlo)*g.Cube), g.num(g.Origin[2]+float64(zhi+1)*g.Cube))
	}
	for z := zlo; z <= zhi; z++ {
		fmt.Fprintf(&b, "\nheight %s to %s m:\n", g.num(g.Origin[2]+float64(z)*g.Cube), g.num(g.Origin[2]+float64(z+1)*g.Cube))
		for y := lo[1]; y <= hi[1]; y++ {
			for x := lo[0]; x <= hi[0]; x++ {
				k := [3]int{x, y, z}
				if heat != nil {
					switch n := heat[k]; {
					case n == 0:
						b.WriteByte('.')
					case n < 10:
						b.WriteByte(byte('0' + n))
					default:
						b.WriteByte('*')
					}
					continue
				}
				switch f := c.cell(k).fill; {
				case f == vmcCubeSurface:
					b.WriteByte('s')
				case f == 0:
					b.WriteByte('.')
				case int(f) >= c.full:
					b.WriteByte('#')
				default:
					b.WriteByte('+')
				}
			}
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// vmcCubesHeat is how many of the kept rounds up to round n each cube changed in, compared with the round
// before it that was kept (their grids read again: this is for a person, not every snap), and the newest of
// those grids.
func (l *VMCLedger) vmcCubesHeat(n int) (map[[3]int]int, *vmcCubes, error) {
	rounds, _ := l.AllRounds()
	heat := map[[3]int]int{}
	var prev, last *vmcCubes
	for _, r := range rounds {
		if r.Rejected || r.N > n {
			continue
		}
		f, err := l.Facts(r.N)
		if err != nil {
			continue
		}
		g, err := vmcCubesOf(f)
		if err != nil || g == nil {
			continue
		}
		if prev != nil && prev.same(g) {
			thr := g.threshold()
			for k := range vmcCubesUnion(prev, g) {
				if vmcCubeChanged(prev, g, k, thr) {
					heat[k]++
				}
			}
		}
		prev, last = g, g
	}
	if last == nil {
		return nil, nil, errors.New("no round of this visual memory has a cube grid")
	}
	// The map covers every block any round measured, so a cube that changed in a block the newest round left
	// out still shows.
	all := &vmcCubes{frame: last.frame, full: last.full, blocks: map[[3]int]bool{}, cells: last.cells}
	for b := range last.blocks {
		all.blocks[b] = true
	}
	for k := range heat {
		all.blocks[last.frame.blockOf(k)] = true
	}
	return heat, all, nil
}

// vmcCubesFrameWords says a grid's frame for a person: "Cubes of 0.47 m in blocks of 8 a side, from x -1.8 m,
// y -1.71 m, height 0 m (round 0's low corner), 27 sample points a cube."
func vmcCubesFrameWords(g VMCGridFrame) string {
	return fmt.Sprintf("Cubes of %s m in blocks of %d a side, laid from x %s m, y %s m, height %s m (round 0's low corner), %d sample points a cube.",
		vmcCubesMetres(g.Cube), g.Block, g.num(g.Origin[0]), g.num(g.Origin[1]), g.num(g.Origin[2]), g.Samples*g.Samples*g.Samples)
}

// vmcEmptySpaceOK says whether a space kept empty read from settled.json is one Chimera writes: its part is
// "empty:" and its name, the name plain, its box numbers, its cubes base64.
func vmcEmptySpaceOK(se VMCSettled) bool {
	e := se.Empty
	if e == nil || strings.TrimSpace(e.Name) == "" || se.Part != vmcEmptyPrefix+e.Name || utf8.RuneCountInString(e.Name) > vmcEmptyNameMax {
		return false
	}
	for a := 0; a < 3; a++ {
		if !vmcFinite(e.Box[0][a]) || !vmcFinite(e.Box[1][a]) || e.Box[0][a] > e.Box[1][a] || math.Abs(e.Box[0][a]) > 1e9 || math.Abs(e.Box[1][a]) > 1e9 {
			return false
		}
	}
	if e.Cubes != "" {
		if _, err := base64.StdEncoding.DecodeString(e.Cubes); err != nil {
			return false
		}
	}
	return e.Measure == 0 || e.Measure == vmcCubesMeasure
}

// vmcEmptySentence is a space kept empty as a person reads it in ledger.md: "The space "between the forks"
// (between Fork_L and Fork_R, x 0.3 to 1.5 m, …): kept empty by hand in round 4 ("…"), holds."
func vmcEmptySentence(st VMCSettled) string {
	e := st.Empty
	where := fmt.Sprintf("x %s to %s m, y %s to %s m, height %s to %s m", vmcBoxNum(e.Box[0][0]), vmcBoxNum(e.Box[1][0]),
		vmcBoxNum(e.Box[0][1]), vmcBoxNum(e.Box[1][1]), vmcBoxNum(e.Box[0][2]), vmcBoxNum(e.Box[1][2]))
	if len(e.Between) == 2 {
		where = fmt.Sprintf("between %s and %s, in %s", e.Between[0], e.Between[1], where)
	}
	s := fmt.Sprintf("The space %q (%s): kept empty by hand in round %d", e.Name, where, st.Since)
	if st.Request != "" && st.Request != "kept empty by hand" {
		s += fmt.Sprintf(" (%s)", vmcQuote(st.Request, 2000))
	}
	if st.State == "broken" {
		if st.BrokenIn > 0 {
			return s + fmt.Sprintf(", filled in round %d.", st.BrokenIn)
		}
		return s + ", filled."
	}
	return s + ", holds."
}

// vmcLedgerGrid is ledger.md's part on the cube grid: its frame, the still-and-busy line, and round 0's map
// and the newest round's ("" without a grid).
func (l *VMCLedger) vmcLedgerGrid(rounds []VMCRound) string {
	g := l.Rig.Grid
	if g == nil || len(rounds) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## The cube grid\n\n")
	b.WriteString(vmcCubesFrameWords(*g) + "\n")
	last := rounds[len(rounds)-1]
	lastFacts, _ := l.Facts(last.N)
	now, _ := vmcCubesOf(lastFacts)
	if now != nil && now.measure == vmcCubesMeasure {
		fmt.Fprintf(&b, "A part is seen in every cube its surface passes through; a piece thinner than the %s m between sample points is counted by its surface alone.\n",
			vmcCubesMetres(g.Cube/float64(g.Samples)))
	}
	if line := vmcCubesStillBusy(rounds, now, last.N); line != "" {
		b.WriteString(line + "\n")
	}
	for _, n := range []int{rounds[0].N, last.N} {
		f, _ := l.Facts(n)
		c, err := vmcCubesOf(f)
		title := fmt.Sprintf("Round %d", n)
		if n == last.N && n != rounds[0].N {
			title += ", the newest"
		}
		switch {
		case err != nil:
			fmt.Fprintf(&b, "\n%s: the grid wasn't measured (%s).\n", title, strings.TrimSuffix(err.Error(), "."))
		case c == nil:
			fmt.Fprintf(&b, "\n%s: no grid.\n", title)
		default:
			fmt.Fprintf(&b, "\n%s:\n\n```text\n%s```\n", title, vmcCubesMapWords(c, nil))
		}
		if n == last.N {
			break
		}
	}
	return b.String()
}
