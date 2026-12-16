package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// The cube grid measured by real Blender (vmc_render.py's measure_grid): skipped where there's no Blender or
// no sandbox.

// vmcGridBodyAndLift is a body 4 × 2 × 1 m (its low corner at the origin) and a 1 m lift over its front end,
// its middle at height z; with crate, a 0.5 m crate between two forks at the back. Its parts are closed.
func vmcGridBodyAndLift(z float64, extra string) string {
	return fmt.Sprintf(`
bpy.ops.mesh.primitive_cube_add(size=1, location=(2, 1, 0.5)); o = bpy.context.object; o.name = "Body"; o.scale = (4, 2, 1)
bpy.ops.mesh.primitive_cube_add(size=1, location=(3.5, 1, %g)); bpy.context.object.name = "Lift"
%s`, z, extra)
}

// vmcGridRound makes a ledger's .blend anew from code and snaps it, asked words.
func vmcGridRound(t *testing.T, blender string, l *VMCLedger, code, words string) VMCRound {
	t.Helper()
	vmcMakeBlend(t, blender, filepath.Join(l.Project, "scene.blend"), code)
	r, err := l.Snap(context.Background(), VMCSnapOpts{Asked: VMCAsked{Words: words}})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// vmcGridInit starts a visual memory of a .blend made by code, from the top only (small and quick).
func vmcGridInit(t *testing.T, blender, code string, rig VMCRig) *VMCLedger {
	t.Helper()
	proj := t.TempDir()
	vmcMakeBlend(t, blender, filepath.Join(proj, "scene.blend"), code)
	rig.Subject, rig.Blender, rig.Size, rig.Passes = "scene.blend", blender, 64, []string{"clay", "ids"}
	rig.Views = []VMCView{{Name: "blender-top", Kind: "ortho"}}
	l, err := InitVMC(context.Background(), proj, "", rig)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func vmcGridOf(t *testing.T, l *VMCLedger, n int) *vmcCubes {
	t.Helper()
	f, err := l.Facts(n)
	if err != nil {
		t.Fatal(err)
	}
	c, err := vmcCubesOf(f)
	if err != nil || c == nil {
		t.Fatalf("round %d has no grid: %v", n, err)
	}
	return c
}

// A body exactly 16 × 8 × 4 cubes: every cube inside it full, none outside, and the frame from round 0.
func TestRealBlenderMeasuresEachCubeOfTheGrid(t *testing.T) {
	blender := vmcRealBlender(t)
	l := vmcGridInit(t, blender, `bpy.ops.mesh.primitive_cube_add(size=1, location=(2, 1, 0.5)); o = bpy.context.object; o.name = "Body"; o.scale = (4, 2, 1)`, VMCRig{})
	if g := l.Rig.Grid; g == nil || !g.sameCubes(VMCGridFrame{Origin: [3]float64{0, 0, 0}, Cube: 0.25, Block: 8, Samples: 3}) || g.Backdrops != nil {
		t.Fatalf("the frame: %+v", l.Rig.Grid)
	}
	c := vmcGridOf(t, l, 0)
	full := 0
	for k, cell := range c.cells {
		inside := k[0] >= 0 && k[0] < 16 && k[1] >= 0 && k[1] < 8 && k[2] >= 0 && k[2] < 4
		if !inside || cell != (vmcCell{27, "Body"}) {
			t.Errorf("cube %v: %+v", k, cell)
		}
		full++
	}
	if full != 16*8*4 || len(c.blocks) != 2 {
		t.Errorf("%d cubes full, in %d blocks; want 512 in 2", full, len(c.blocks))
	}
}

// The box moving up and down over four rounds: back and forth said in rounds 3 and 4, not before, and led
// with (the requests named no part).
func TestRealBlenderSeesABoxGoBackAndForth(t *testing.T) {
	blender := vmcRealBlender(t)
	l := vmcGridInit(t, blender, vmcGridBodyAndLift(1.5, ""), VMCRig{})
	for i, z := range []float64{2.5, 3.5, 2.5, 3.5} {
		n := i + 1
		r := vmcGridRound(t, blender, l, vmcGridBodyAndLift(z, ""), "tidy it up a little")
		b, err := os.ReadFile(l.BriefPath())
		if err != nil {
			t.Fatal(err)
		}
		led := strings.Contains(string(b), "\nBACK AND FORTH: the cubes around Lift")
		switch n {
		case 1, 2:
			if len(r.BackAndForth) != 0 || led {
				t.Errorf("round %d: %+v\n%s", n, r.BackAndForth, b)
			}
		default:
			if len(r.BackAndForth) != 1 || r.BackAndForth[0].Back != n-2 || r.BackAndForth[0].Asked || !led {
				t.Errorf("round %d: %+v\n%s", n, r.BackAndForth, b)
			}
		}
		if len(r.Broken) != 0 {
			t.Errorf("round %d broke something: %+v", n, r.Broken)
		}
	}
	// The lift went up past round 0's box: the grid grew blocks upward; the body's cubes kept their numbers.
	first, last := vmcGridOf(t, l, 0), vmcGridOf(t, l, 4)
	if len(last.blocks) <= len(first.blocks) {
		t.Errorf("the grid didn't grow: %d blocks, then %d", len(first.blocks), len(last.blocks))
	}
	for k, cell := range first.cells {
		if cell.part == "Body" && last.cell(k) != cell {
			t.Errorf("the body's cube %v was %+v, then %+v", k, cell, last.cell(k))
		}
	}
}

// A crate moved between two forks fills the space kept empty there: broken, said with what fills it; moved
// out again, it holds.
func TestRealBlenderKeepsTheSpaceBetweenTwoPartsEmpty(t *testing.T) {
	blender := vmcRealBlender(t)
	scene := func(crateX float64) string {
		return fmt.Sprintf(`
bpy.ops.mesh.primitive_cube_add(size=1, location=(2, 0.25, 0.25)); o = bpy.context.object; o.name = "Fork_L"; o.scale = (4, 0.5, 0.5)
bpy.ops.mesh.primitive_cube_add(size=1, location=(2, 2.75, 0.25)); o = bpy.context.object; o.name = "Fork_R"; o.scale = (4, 0.5, 0.5)
bpy.ops.mesh.primitive_cube_add(size=1, location=(%g, 1.5, 0.25)); o = bpy.context.object; o.name = "Crate"; o.scale = (1, 1, 0.5)
`, crateX)
	}
	l := vmcGridInit(t, blender, scene(7), VMCRig{})
	if err := l.KeepEmpty(context.Background(), "between the forks", nil, []string{"Fork_L", "Fork_R"}, "keep the forks apart"); err != nil {
		t.Fatal(err)
	}
	r := vmcGridRound(t, blender, l, scene(2), "move the crate onto the forks")
	if len(r.Broken) != 1 || r.Broken[0].Empty != "between the forks" || !r.Broken[0].Filled || !strings.HasPrefix(r.Broken[0].Change, "Crate, ") {
		t.Fatalf("the crate between the forks: %+v", r.Broken)
	}
	b, err := os.ReadFile(l.BriefPath())
	if err != nil || !strings.Contains(string(b), "\nBROKEN: something now fills the space kept empty \"between the forks\" (since round 0): Crate, ") {
		t.Errorf("the brief:\n%s", b)
	}
	// Moved out again: it holds.
	r = vmcGridRound(t, blender, l, scene(7), "take the crate off the forks")
	if len(r.Broken) != 0 || !slices.Contains(r.Notes, `The space kept empty "between the forks" is clear again.`) {
		t.Errorf("moved out: %+v %v", r.Broken, r.Notes)
	}
}

// A floor far bigger than the subject is left out of the grid, by the same rule as the comparison's (Go and
// vmc_render.py agree on it), and a part with open edges is measured where its surface passes.
func TestRealBlenderLeavesTheFloorOutAndMeasuresAnOpenPartBySurface(t *testing.T) {
	blender := vmcRealBlender(t)
	l := vmcGridInit(t, blender, `
bpy.ops.mesh.primitive_cube_add(size=1, location=(2, 1, 0.5)); o = bpy.context.object; o.name = "Body"; o.scale = (4, 2, 1)
bpy.ops.mesh.primitive_plane_add(size=60, location=(0, 0, 0)); bpy.context.object.name = "Floor"
bpy.ops.mesh.primitive_plane_add(size=1, location=(1, 1, 1.6)); bpy.context.object.name = "Sign"
`, VMCRig{})
	f, err := l.Facts(0)
	if err != nil || f.Grid == nil {
		t.Fatal(err)
	}
	if l.Rig.Grid.Origin != [3]float64{0, 0, 0} || l.Rig.Grid.Cube != 0.25 {
		t.Errorf("the frame took in the floor: %+v", *l.Rig.Grid)
	}
	var goSays []string
	for name := range vmcBackdrops(f) {
		goSays = append(goSays, name)
	}
	slices.Sort(goSays)
	if !slices.Equal(f.Grid.Backdrops, []string{"Floor"}) || !slices.Equal(goSays, f.Grid.Backdrops) {
		t.Errorf("backdrops: the grid's %v, the comparison's %v", f.Grid.Backdrops, goSays)
	}
	c := vmcGridOf(t, l, 0)
	surface := 0
	for k, cell := range c.cells {
		if cell.part == "Floor" {
			t.Fatalf("the floor is in the grid at %v", k)
		}
		if cell.part == "Sign" {
			if cell.fill != vmcCubeSurface || k[2] != 6 {
				t.Errorf("the sign's cube %v: %+v", k, cell)
			}
			surface++
		}
	}
	if surface != 16 { // a 1 m plane over 0.25 m cubes
		t.Errorf("the sign marks %d cubes, want 16", surface)
	}
	if !slices.Contains(f.Notes, "Sign has open edges, so the cube grid marks only the cubes its surface passes through, not how full they are.") {
		t.Errorf("notes: %v", f.Notes)
	}
}

// The same scene rendered twice: the same grid, byte for byte; and how long measuring took (the log).
func TestRealBlenderMeasuresTheSameGridTwice(t *testing.T) {
	blender := vmcRealBlender(t)
	proj, rig := vmcRealScene(t, blender, vmcRealParts, 64, "clay", "ids")
	if rig.Grid == nil {
		t.Fatal("no grid")
	}
	var mu sync.Mutex
	var took []float64
	vmcBlenderTimes = func(stage string, times map[string]float64) {
		mu.Lock()
		defer mu.Unlock()
		if g, ok := times["grid"]; ok {
			took = append(took, g)
		}
	}
	t.Cleanup(func() { vmcBlenderTimes = nil })
	a, _ := vmcRealRender(t, proj, rig)
	b, _ := vmcRealRender(t, proj, rig)
	ja, _ := json.Marshal(a.Grid)
	jb, _ := json.Marshal(b.Grid)
	if a.Grid == nil || string(ja) != string(jb) {
		t.Errorf("two renders, two grids:\n%s\n%s", ja, jb)
	}
	c, err := vmcCubesOf(a)
	if err != nil || len(c.cells) == 0 {
		t.Fatalf("the grid: %v", err)
	}
	t.Logf("%d cubes measured in %d blocks; the grid took %v s", len(c.blocks)*512, len(c.blocks), took)
	for _, s := range took {
		if s > 5 {
			t.Errorf("the grid took %.1f s", s)
		}
	}
}

// A machine of the kit's size, 160 parts: how long its grid takes (the log), within the render's own time.
func TestRealBlenderMeasuresAManyPartedGridQuickly(t *testing.T) {
	blender := vmcRealBlender(t)
	code := `
import bmesh
me = bpy.data.meshes.new("cube"); bm = bmesh.new(); bmesh.ops.create_cube(bm, size=0.4); bm.to_mesh(me); bm.free()
col = bpy.context.scene.collection
for i in range(160):
    o = bpy.data.objects.new("Part_%03d" % i, me); o.location = (i % 16 * 0.45, i // 16 % 5 * 0.45, i // 80 * 0.45); col.objects.link(o)
`
	proj, rig := vmcRealScene(t, blender, code, 64, "clay", "ids")
	var took float64
	vmcBlenderTimes = func(stage string, times map[string]float64) {
		if g, ok := times["grid"]; ok {
			took = g
		}
	}
	t.Cleanup(func() { vmcBlenderTimes = nil })
	t0 := time.Now()
	f, _ := vmcRealRender(t, proj, rig)
	c, err := vmcCubesOf(f)
	if err != nil || c == nil {
		t.Fatal(err)
	}
	t.Logf("160 parts: %d cubes in %d blocks measured in %.3f s (the whole render %v)", len(c.blocks)*512, len(c.blocks), took, time.Since(t0).Round(time.Millisecond))
	if took > 5 {
		t.Errorf("the grid took %.1f s", took)
	}
	parts := map[string]bool{}
	for _, cell := range c.cells {
		parts[cell.part] = true
	}
	if len(parts) < 100 {
		t.Errorf("only %d parts hold a cube", len(parts))
	}
}

// A 3D model brought in from glTF has its corners apart at every seam (glTF keeps a vertex per face corner
// where normals or UVs differ), and its box is closed all the same: measured by what's inside, not as an open
// surface.
func TestRealBlenderMeasuresAModelFromGlTFByWhatsInside(t *testing.T) {
	blender := vmcRealBlender(t)
	proj := t.TempDir()
	model := filepath.Join(proj, "model.glb")
	vmcMakeBlend(t, blender, filepath.Join(t.TempDir(), "made.blend"), fmt.Sprintf(`
bpy.ops.mesh.primitive_cube_add(size=1, location=(1, 0.5, 0.5)); o = bpy.context.object; o.name = "Crate"; o.scale = (2, 1, 1)
bpy.ops.object.transform_apply(scale=True)
bpy.ops.export_scene.gltf(filepath=%q, export_format="GLB")
`, model))
	l, err := InitVMC(context.Background(), proj, "", VMCRig{Subject: "model.glb", Blender: blender, Size: 64, Passes: []string{"clay", "ids"},
		Views: []VMCView{{Name: "blender-top", Kind: "ortho"}}})
	if err != nil {
		t.Fatal(err)
	}
	if l.Rig.Kind != "glb" || l.Rig.Grid == nil || l.Rig.Grid.Cube != 0.125 {
		t.Fatalf("the rig: %s %+v", l.Rig.Kind, l.Rig.Grid)
	}
	f, err := l.Facts(0)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range f.Notes {
		if strings.Contains(n, "open edges") {
			t.Errorf("a closed box from glTF was taken as open: %q", n)
		}
	}
	c := vmcGridOf(t, l, 0)
	full := 0
	for k, cell := range c.cells {
		if cell != (vmcCell{27, "Crate"}) {
			t.Errorf("cube %v: %+v", k, cell)
			continue
		}
		full++
	}
	if full != 16*8*8 {
		t.Errorf("%d cubes full, want %d", full, 16*8*8)
	}
}

// One part made of closed shells: two boxes joined into one mesh that overlap fill their overlap, and a box
// with a box inside it whose faces look inward (a tank's hollow) leaves the hollow empty.
func TestRealBlenderFillsAPartsOverlapAndLeavesItsHollowEmpty(t *testing.T) {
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
def part(name, meshes):
    bm = bmesh.new()
    for m in meshes:
        bm.from_mesh(m)
    me = bpy.data.meshes.new(name); bm.to_mesh(me); bm.free()
    bpy.context.scene.collection.objects.link(bpy.data.objects.new(name, me))
part("Block", [box("a", (0, 0, 0), (2, 2, 2)), box("b", (1, 0, 0), (4, 2, 2))])
part("Tank", [box("c", (0, 4, 0), (4, 8, 4)), box("d", (1, 5, 1), (3, 7, 3), inward=True)])
`, VMCRig{})
	if g := l.Rig.Grid; g == nil || g.Cube != 0.5 {
		t.Fatalf("the frame: %+v", l.Rig.Grid)
	}
	c := vmcGridOf(t, l, 0)
	for x := 0; x < 8; x++ { // the block: x 0 to 4 m (the overlap is x 1 to 2 m), y and height 0 to 2 m
		for _, yz := range [][2]int{{0, 0}, {3, 3}, {1, 2}} {
			if got := c.cell([3]int{x, yz[0], yz[1]}); got != (vmcCell{27, "Block"}) {
				t.Errorf("the block's cube %v: %+v", [3]int{x, yz[0], yz[1]}, got)
			}
		}
	}
	for _, k := range [][3]int{{2, 10, 2}, {3, 11, 3}, {4, 12, 4}, {5, 13, 5}} { // the tank's hollow: x 1 to 3, y 5 to 7, height 1 to 3 m
		if got := c.cell(k); got.fill != 0 {
			t.Errorf("the hollow's cube %v: %+v", k, got)
		}
	}
	for _, k := range [][3]int{{0, 8, 0}, {7, 15, 7}, {1, 9, 6}} { // its walls: x 0 to 4, y 4 to 8, height 0 to 4 m
		if got := c.cell(k); got != (vmcCell{27, "Tank"}) {
			t.Errorf("the tank's wall cube %v: %+v", k, got)
		}
	}
}
