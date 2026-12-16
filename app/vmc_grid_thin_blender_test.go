package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The cube grid measured by real Blender sees a thin part in every cube its surface passes through, wherever it
// lies against the sample points, and counts it by those cubes, not by its samples (vmc_render.py's
// measure_grid, tri_cubes and thin_pieces): skipped where there's no Blender or no sandbox.

// vmcThinRailScene is a body 4 × 2 × 1 m (its low corner at the origin: cubes of 0.25 m, sample points 0.083 m
// apart) and a rail 2 cm square and 3 m long along x, its middle at y and z.
func vmcThinRailScene(y, z float64) string {
	return fmt.Sprintf(`
bpy.ops.mesh.primitive_cube_add(size=1, location=(2, 1, 0.5)); o = bpy.context.object; o.name = "Body"; o.scale = (4, 2, 1)
bpy.ops.mesh.primitive_cube_add(size=1, location=(2, %g, %g)); o = bpy.context.object; o.name = "Rail"; o.scale = (3, 0.02, 0.02)
`, y, z)
}

// vmcCubesWith are the cubes of a grid whose parts' surfaces include part.
func vmcCubesWith(c *vmcCubes, part string) [][3]int {
	var out [][3]int
	for k, s := range c.touch {
		if slices.Contains(vmcTouchNames(s), part) {
			out = append(out, k)
		}
	}
	slices.SortFunc(out, func(a, b [3]int) int {
		if vmcCubeLess(a, b) {
			return -1
		}
		return 1
	})
	return out
}

// A rail no row of sample points passes through (y 0.99 to 1.01 m and height 1.34 to 1.36 m lie between rows):
// seen in each of the 24 cubes it reaches, by its surface, and nowhere else; the body's surface in its own cubes
// only (its faces lie on the grid's planes, and don't reach the cubes past them).
func TestRealBlenderSeesAThinRailInEveryCubeItReaches(t *testing.T) {
	blender := vmcRealBlender(t)
	l := vmcGridInit(t, blender, vmcThinRailScene(1.0, 1.35), VMCRig{})
	if g := l.Rig.Grid; g == nil || !g.sameCubes(VMCGridFrame{Origin: [3]float64{0, 0, 0}, Cube: 0.25, Block: 8, Samples: 3}) || g.Backdrops != nil {
		t.Fatalf("the frame: %+v", l.Rig.Grid)
	}
	c := vmcGridOf(t, l, 0)
	if c.measure != vmcCubesMeasure {
		t.Fatalf("measured the %d way", c.measure)
	}
	var want [][3]int
	for x := 2; x <= 13; x++ { // x 0.5 to 3.5 m
		for y := 3; y <= 4; y++ { // across y = 1 m
			want = append(want, [3]int{x, y, 5}) // height 1.25 to 1.5 m
		}
	}
	slices.SortFunc(want, func(a, b [3]int) int {
		if vmcCubeLess(a, b) {
			return -1
		}
		return 1
	})
	if got := vmcCubesWith(c, "Rail"); !slices.Equal(got, want) {
		t.Errorf("the rail's cubes: %v\nwant %v", got, want)
	}
	for _, k := range want {
		if got := c.cell(k); got != (vmcCell{vmcCubeSurface, "Rail"}) || c.touching(k) != "Rail" {
			t.Errorf("the rail's cube %v: %+v %q", k, got, c.touching(k))
		}
	}
	for k, cell := range c.cells {
		inside := k[0] >= 0 && k[0] < 16 && k[1] >= 0 && k[1] < 8 && k[2] >= 0 && k[2] < 4
		if inside && cell != (vmcCell{27, "Body"}) || !inside && cell.part != "Rail" {
			t.Errorf("cube %v: %+v", k, cell)
		}
	}
	for _, k := range vmcCubesWith(c, "Body") {
		edge := k[0] == 0 || k[0] == 15 || k[1] == 0 || k[1] == 7 || k[2] == 0 || k[2] == 3
		if k[0] < 0 || k[0] > 15 || k[1] < 0 || k[1] > 7 || k[2] < 0 || k[2] > 3 || !edge {
			t.Errorf("the body's surface passes through cube %v", k)
		}
	}
	if n := len(vmcCubesWith(c, "Body")); n != 16*8*4-14*6*2 {
		t.Errorf("the body's surface passes through %d cubes, want %d (its outer layer)", n, 16*8*4-14*6*2)
	}
}

// A rail 2 cm square running up at a slant, 3 m along x and 1 m up: the cubes it reaches are those its surface
// passes through, tested against each cube, not every cube of its box (a band of 18, not the box's 70).
func TestRealBlenderSeesASlantedRailInTheCubesItPassesThrough(t *testing.T) {
	blender := vmcRealBlender(t)
	l := vmcGridInit(t, blender, `
bpy.ops.mesh.primitive_cube_add(size=1, location=(2, 1, 0.5)); o = bpy.context.object; o.name = "Body"; o.scale = (4, 2, 1)
bpy.ops.mesh.primitive_cube_add(size=1, location=(2, 1.1, 1.8), rotation=(0, -math.atan2(1, 3), 0)); o = bpy.context.object; o.name = "Rail"
o.scale = (math.hypot(3, 1), 0.02, 0.02)
`, VMCRig{})
	c := vmcGridOf(t, l, 0)
	g := *l.Rig.Grid
	got := vmcCubesWith(c, "Rail")
	// From (0.5, 1.3) to (3.5, 2.3) in x and height: a cube is reached when the rail's axis passes within half
	// its width (1.4 cm, at its corners) of the cube, here within 0.02 m of the cube's own box.
	near := func(k [3]int) bool {
		lo := [3]float64{g.Origin[0] + float64(k[0])*g.Cube, g.Origin[1] + float64(k[1])*g.Cube, g.Origin[2] + float64(k[2])*g.Cube}
		for i := 0; i <= 3000; i++ {
			x := 0.5 + 3*float64(i)/3000
			z := 1.3 + (x-0.5)/3
			if x > lo[0]-0.02 && x < lo[0]+g.Cube+0.02 && z > lo[2]-0.02 && z < lo[2]+g.Cube+0.02 && 1.1 > lo[1]-0.02 && 1.1 < lo[1]+g.Cube+0.02 {
				return true
			}
		}
		return false
	}
	box := 0
	for x := 0; x <= 15; x++ {
		for z := 4; z <= 10; z++ {
			if k := [3]int{x, 4, z}; near(k) {
				box++
				if !slices.Contains(got, k) && func() bool { // well inside the band: the axis passes through it
					for i := 0; i <= 3000; i++ {
						px := 0.5 + 3*float64(i)/3000
						pz := 1.3 + (px-0.5)/3
						if px > float64(k[0])*g.Cube+0.03 && px < float64(k[0]+1)*g.Cube-0.03 && pz > float64(k[2])*g.Cube+0.03 && pz < float64(k[2]+1)*g.Cube-0.03 {
							return true
						}
					}
					return false
				}() {
					t.Errorf("the rail passes through cube %v, not marked", k)
				}
			}
		}
	}
	for _, k := range got {
		if !near(k) {
			t.Errorf("cube %v is marked, and the rail is nowhere near it", k)
		}
	}
	if len(got) < 12 || len(got) > box {
		t.Errorf("%d cubes marked, of %d near the rail: %v", len(got), box, got)
	}
}

// The rail moved onto a row of sample points (2.5 cm across and up, in the same cubes): no change, as off it;
// moved 0.45 m up into other cubes: changed, and moved back, back and forth, said with the rail.
func TestRealBlenderSeesAThinRailMoveIntoOtherCubesWhereverTheSamplesLie(t *testing.T) {
	blender := vmcRealBlender(t)
	l := vmcGridInit(t, blender, vmcThinRailScene(1.1, 1.35), VMCRig{})                     // between rows
	r := vmcGridRound(t, blender, l, vmcThinRailScene(1.125, 1.375), "tidy it up a little") // on a row, the same cubes
	if !r.CubesCompared || len(r.Cubes) != 0 {
		t.Fatalf("onto a row of sample points: %+v", r.Cubes)
	}
	r = vmcGridRound(t, blender, l, vmcThinRailScene(1.125, 1.825), "tidy it up a little")
	if len(r.Cubes) != 2 || r.Cubes[0].Cubes != 12 || r.Cubes[1].Cubes != 12 || r.Cubes[0].Gained != 0 || r.Cubes[0].Lost != 0 {
		t.Fatalf("0.45 m up: %+v", r.Cubes)
	}
	for _, reg := range r.Cubes {
		if words := vmcCubesRegionWords(*l.Rig.Grid, reg); !strings.HasPrefix(words, "12 cubes around Rail (") || !strings.HasSuffix(words, "): where a part's surface was or is") {
			t.Errorf("in words: %q", words)
		}
	}
	r = vmcGridRound(t, blender, l, vmcThinRailScene(1.1, 1.35), "tidy it up a little") // back, between rows
	if len(r.BackAndForth) != 1 || r.BackAndForth[0].Back != 1 || r.BackAndForth[0].Cubes != 24 || !slices.Equal(r.BackAndForth[0].Parts, []string{"Rail"}) || r.BackAndForth[0].Asked {
		t.Fatalf("back: %+v", r.BackAndForth)
	}
	b, err := os.ReadFile(l.BriefPath())
	if err != nil || !strings.Contains(string(b), "\nBACK AND FORTH: the cubes around Rail (") {
		t.Errorf("the brief:\n%s", b)
	}
}

// One object of a thick box and a plate 2 cm thick (two pieces of one mesh), a plate 3 cm thick turned so its box
// is wide every way, and a beam 0.3 m square turned the same: the box and the beam counted by their samples,
// both plates by their surfaces alone.
func TestRealBlenderCountsAThinPieceByItsSurfaceAndAThickOneByItsSamples(t *testing.T) {
	blender := vmcRealBlender(t)
	l := vmcGridInit(t, blender, `
import bmesh
from mathutils import Matrix
bm = bmesh.new()
bmesh.ops.create_cube(bm, size=1, matrix=Matrix.Translation((0.5, 0.5, 0.5)))
bmesh.ops.create_cube(bm, size=1, matrix=Matrix.Translation((2.5, 0.5, 0.5)) @ Matrix.Diagonal((2, 1, 0.02, 1)))
me = bpy.data.meshes.new("Block"); bm.to_mesh(me); bm.free()
bpy.context.scene.collection.objects.link(bpy.data.objects.new("Block", me))
bpy.ops.mesh.primitive_cube_add(size=1, location=(5, 0.5, 0.6), rotation=(math.radians(30), math.radians(20), 0)); o = bpy.context.object; o.name = "Plate"; o.scale = (1, 1, 0.03)
bpy.ops.mesh.primitive_cube_add(size=1, location=(7.3, 0.5, 0.6), rotation=(math.radians(30), math.radians(20), 0)); o = bpy.context.object; o.name = "Beam"; o.scale = (2, 0.3, 0.3)
`, VMCRig{})
	c := vmcGridOf(t, l, 0)
	step := l.Rig.Grid.Cube / float64(l.Rig.Grid.Samples)
	if step < 0.1 || step > 0.25 {
		t.Fatalf("sample points %.3f m apart: the test's parts need them between 0.1 and 0.25 m", step)
	}
	full, surface := map[string]int{}, map[string]int{}
	for _, cell := range c.cells {
		if cell.fill == vmcCubeSurface {
			surface[cell.part]++
		} else {
			full[cell.part]++
		}
	}
	if full["Block"] == 0 || full["Beam"] == 0 || full["Plate"] != 0 || surface["Plate"] == 0 {
		t.Errorf("cubes by samples %v, by surface %v", full, surface)
	}
	// The block's plate: x 1.5 to 3.5 m, past its box (x 0 to 1 m), only its surface.
	for k, cell := range c.cells {
		mid := l.Rig.Grid.middle(k)
		if mid[0] > 1.6 && mid[0] < 3.4 && cell.part == "Block" && cell.fill != vmcCubeSurface {
			t.Errorf("the block's plate counted by samples in cube %v: %+v", k, cell)
		}
	}
	if n := len(vmcCubesWith(c, "Plate")); n < 6 {
		t.Errorf("the turned plate passes through only %d cubes", n)
	}
	f, _ := l.Facts(0)
	for _, n := range f.Notes {
		if strings.Contains(n, "open edges") {
			t.Errorf("a closed part taken as open: %q", n)
		}
	}
}

// A box with a box inside it whose faces look into it (a tank's hollow, two pieces of one part): the inner
// faces point out of the part, which is on their far side, so its surface marks no cube of the hollow.
func TestRealBlenderKeepsAHollowsSurfaceOutOfTheHollow(t *testing.T) {
	blender := vmcRealBlender(t)
	l := vmcGridInit(t, blender, `
import bmesh
def box(name, lo, hi, inward=False):
    me = bpy.data.meshes.new(name); bm = bmesh.new()
    bmesh.ops.create_cube(bm, size=1)
    for v in bm.verts:
        v.co = Vector([lo[i] + (v.co[i] + 0.5) * (hi[i] - lo[i]) for i in range(3)])
    if inward:
        bmesh.ops.reverse_faces(bm, faces=bm.faces)
    bm.to_mesh(me); bm.free()
    return me
bm = bmesh.new()
for m in (box("c", (0, 0, 0), (8, 8, 4)), box("d", (2, 2, 1), (6, 6, 3), inward=True)):
    bm.from_mesh(m)
me = bpy.data.meshes.new("Tank"); bm.to_mesh(me); bm.free()
bpy.context.scene.collection.objects.link(bpy.data.objects.new("Tank", me))
`, VMCRig{})
	if g := l.Rig.Grid; g == nil || g.Cube != 0.5 {
		t.Fatalf("the frame: %+v", l.Rig.Grid)
	}
	c := vmcGridOf(t, l, 0)
	for _, k := range vmcCubesWith(c, "Tank") {
		if k[0] >= 4 && k[0] <= 11 && k[1] >= 4 && k[1] <= 11 && k[2] >= 2 && k[2] <= 5 {
			t.Errorf("the tank's surface marks the hollow's cube %v", k)
		}
	}
	for _, k := range [][3]int{{4, 4, 2}, {11, 11, 5}, {7, 7, 3}} {
		if c.cell(k).fill != 0 || c.touching(k) != "" {
			t.Errorf("the hollow's cube %v: %+v %q", k, c.cell(k), c.touching(k))
		}
	}
	for _, k := range [][3]int{{3, 4, 2}, {12, 11, 5}, {7, 7, 1}, {7, 7, 6}} { // the hollow's walls, inside
		if c.touching(k) != "Tank" {
			t.Errorf("the wall's cube %v: %q", k, c.touching(k))
		}
	}
}

// A body made inside out (every face turned to look into it), and a plate 2 cm thick turned so its box is wide
// every way, made inside out too: the body's faces lie on the grid's planes and mark its own cubes, not the ones
// past them, and the plate is thin all the same (which way a surface faces is told by the volume it holds).
func TestRealBlenderMeasuresAnInsideOutPartByWhereItIs(t *testing.T) {
	blender := vmcRealBlender(t)
	l := vmcGridInit(t, blender, `
import bmesh
def inside_out(name, size, at, turn=(0, 0, 0)):
    bpy.ops.mesh.primitive_cube_add(size=1, location=at, rotation=turn); o = bpy.context.object; o.name = name; o.scale = size
    bpy.ops.object.transform_apply(location=False, rotation=True, scale=True)
    bm = bmesh.new(); bm.from_mesh(o.data); bmesh.ops.reverse_faces(bm, faces=bm.faces); bm.to_mesh(o.data); bm.free()
inside_out("Body", (4, 2, 1), (2, 1, 0.5))
inside_out("Plate", (1, 1, 0.02), (2, 1, 1.8), (math.radians(30), math.radians(20), 0))
`, VMCRig{})
	if g := l.Rig.Grid; g == nil || g.Cube != 0.25 {
		t.Fatalf("the frame: %+v", l.Rig.Grid)
	}
	c := vmcGridOf(t, l, 0)
	for _, k := range vmcCubesWith(c, "Body") {
		if k[0] < 0 || k[0] > 15 || k[1] < 0 || k[1] > 7 || k[2] < 0 || k[2] > 3 {
			t.Errorf("the body's surface passes through cube %v, past it", k)
		}
	}
	if n := len(vmcCubesWith(c, "Body")); n != 16*8*4-14*6*2 {
		t.Errorf("the body's surface passes through %d cubes, want %d", n, 16*8*4-14*6*2)
	}
	plate := 0
	for _, cell := range c.cells {
		if cell.part == "Plate" {
			plate++
			if cell.fill != vmcCubeSurface {
				t.Errorf("the plate counted by its samples: %+v", cell)
			}
		}
	}
	if plate == 0 {
		t.Error("the plate holds no cube")
	}
}

// Parts of pieces that overlap (each one object): a block 0.3 m thick with a slab 4 cm thick inside it, flush with
// its floor (as the kit's cab has its floor inside its door block); a roller 0.14 m across with a pin 5 cm across
// through it; and three plates 2 cm thick turned so their boxes are wide every way, laid one on another, each 5 µm
// into the one below. Each piece is measured by itself, through the others: the block and the roller are thick,
// counted by their samples, though another piece lies 4 or 4.5 cm in from their surfaces; the slab, the pin and
// the plates are thin, the middle plate too, though its own faces lie within a hair of the others'.
func TestRealBlenderMeasuresEachPieceByItselfThroughTheOthers(t *testing.T) {
	blender := vmcRealBlender(t)
	l := vmcGridInit(t, blender, `
import bmesh
from mathutils import Matrix
def box(bm, lo, hi, m=Matrix()):
    made = bmesh.ops.create_cube(bm, size=1)["verts"]
    for v in made:
        v.co = m @ Vector([lo[i] + (v.co[i] + 0.5) * (hi[i] - lo[i]) for i in range(3)])
def part(name, bm):
    me = bpy.data.meshes.new(name); bm.to_mesh(me); bm.free()
    bpy.context.scene.collection.objects.link(bpy.data.objects.new(name, me))
bm = bmesh.new()
box(bm, (0, 0, 0), (1, 1, 0.3))
box(bm, (0, 0, 0), (1, 1, 0.04))
part("Door", bm)
bm = bmesh.new()
for r, depth in ((0.07, 1.0), (0.025, 1.2)):
    bmesh.ops.create_cone(bm, cap_ends=True, segments=32, radius1=r, radius2=r, depth=depth,
                          matrix=Matrix.Translation((1.6, 0.5, 0.5)) @ Matrix.Rotation(math.radians(90), 4, "X"))
part("Roller", bm)
turn = Matrix.Translation((2.4, 0.5, 0.6)) @ Matrix.Rotation(math.radians(30), 4, "X") @ Matrix.Rotation(math.radians(20), 4, "Y")
bm = bmesh.new()
for i in range(3):
    box(bm, (-0.25, -0.25, i * 0.019995), (0.25, 0.25, i * 0.019995 + 0.02), turn)
part("Plates", bm)
`, VMCRig{})
	c := vmcGridOf(t, l, 0)
	step := l.Rig.Grid.Cube / float64(l.Rig.Grid.Samples)
	if step < 0.04 || step > 0.07 {
		t.Fatalf("sample points %.3f m apart: the test's parts need them between 0.04 and 0.07 m", step)
	}
	sampled, surface := map[string]int{}, map[string]int{}
	for _, cell := range c.cells {
		if cell.fill == vmcCubeSurface {
			surface[cell.part]++
		} else {
			sampled[cell.part]++
		}
	}
	if sampled["Door"] == 0 || sampled["Roller"] == 0 || sampled["Plates"] != 0 || surface["Plates"] == 0 {
		t.Errorf("cubes counted by samples %v, by surface %v", sampled, surface)
	}
}

// A machine from the kit (tests/blender-machines, the worked example), measured twice: the same grid, byte for
// byte, in well under a second (the log says how long, and how many cubes only a thin part's surface reaches).
func TestRealBlenderMeasuresAKitMachinesThinPartsQuicklyAndTheSameTwice(t *testing.T) {
	blender := vmcRealBlender(t)
	if v := blenderVersionOf(blender); v != "" && !blenderAtLeast(v, [2]int{4, 0}) {
		t.Skipf("the machine kit needs Blender 4 or newer, and this one is %s", v)
	}
	kit, err := os.ReadFile(filepath.Join("..", "tests", "blender-machines", "kit.py"))
	if err != nil {
		t.Skip("no machine kit here")
	}
	example, err := os.ReadFile(filepath.Join("..", "tests", "blender-machines", "example.py"))
	if err != nil {
		t.Skip("no worked example here")
	}
	proj := t.TempDir()
	writeFiles(t, proj, map[string]string{"kit.py": string(kit), "build.py": string(example), "machine.py": `import os, re
import bpy
here = os.path.dirname(os.path.abspath(__file__))
src = re.sub(r"\nmain\(\)\s*$", "\n", open(os.path.join(here, "kit.py")).read())
ns = {"__name__": "kit", "__file__": os.path.join(here, "kit.py")}
exec(compile(src, "kit.py", "exec"), ns)
for o in list(bpy.data.objects):
    bpy.data.objects.remove(o)
kit = ns["Kit"]()
build = {"__name__": "machine"}
exec(compile(open(os.path.join(here, "build.py")).read(), "build.py", "exec"), build)
build["build"](kit)
`})
	rig := VMCRig{Subject: "machine.py", Kind: "script", Blender: blender, Size: 64, Passes: []string{"clay", "ids"},
		Views: []VMCView{{Name: "blender-top", Kind: "ortho"}}}
	var took []float64
	vmcBlenderTimes = func(stage string, times map[string]float64) {
		if g, ok := times["grid"]; ok {
			took = append(took, g)
		}
	}
	t.Cleanup(func() { vmcBlenderTimes = nil })
	l, err := InitVMC(context.Background(), proj, "", rig)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Snap(context.Background(), VMCSnapOpts{Force: true}); err != nil {
		t.Fatal(err)
	}
	a, _ := l.Facts(0)
	b, _ := l.Facts(1)
	ja, _ := json.Marshal(a.Grid)
	jb, _ := json.Marshal(b.Grid)
	if a.Grid == nil || a.Grid.Measure != vmcCubesMeasure || string(ja) != string(jb) {
		t.Fatalf("two measures of one machine differ:\n%s\n%s", ja, jb)
	}
	c := vmcGridOf(t, l, 0)
	surface := 0
	for _, cell := range c.cells {
		if cell.fill == vmcCubeSurface {
			surface++
		}
	}
	t.Logf("%d parts; %d cubes hold something (%d by surface alone), %d a part's surface passes through, in %d sets; the grid took %v s",
		len(a.Parts), len(c.cells), surface, len(c.touch), len(a.Grid.Touches), took)
	if len(took) != 2 || surface == 0 || len(c.touch) == 0 {
		t.Errorf("timed %v; %d cubes by surface, %d touched", took, surface, len(c.touch))
	}
	for _, s := range took {
		if s > 1 {
			t.Errorf("the grid took %.2f s", s)
		}
	}
	start := time.Now()
	if _, err := vmcCubesOf(b); err != nil {
		t.Error(err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("reading the grid took %v", d)
	}
}
