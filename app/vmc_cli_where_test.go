package main

import (
	"context"
	"strings"
	"testing"
)

// A snap's own BROKEN lines (on stderr, which the Claude Code skill reads at exit 3) say where the part was settled
// and where it is now, as the brief's do, and where it was before the person asked to change it when it's going
// back to that; the next snap, while it isn't back, says it again.
func TestASnapsBrokenLineSaysWhereThePartWasSettled(t *testing.T) {
	t.Setenv("CHIMERA_TEST_BLENDER", vmcStandIn(t))
	proj := t.TempDir()
	scene := func(z float64) {
		t.Helper()
		parts := []vmcGridPart{{"Base", [2][3]float64{{0, 0, 0}, {16, 2, 1}}}, {"Rail_Front", [2][3]float64{{6, 0, z}, {8, 2, z + 1}}}}
		cells := vmcTestBox(nil, "Base", [3]int{0, 0, 0}, [3]int{15, 1, 0})
		cells = vmcTestBox(cells, "Rail_Front", [3]int{6, 0, int(z)}, [3]int{7, 1, int(z)})
		vmcWriteGridScript(t, proj, parts, cells)
	}
	scene(2)
	if _, err := InitVMC(context.Background(), proj, "", VMCRig{Subject: "build.py", Size: 64, Views: []VMCView{vmcOrthoView("blender-top", 32, 32)}}); err != nil {
		t.Fatal(err)
	}
	scene(3)
	if code, _, errs := runVMC(t, "snap", proj, "--asked", "the front rail floats: raise it", "--asked-parts", "Rail_Front"); code != 0 {
		t.Fatalf("round 1: %d %s", code, errs)
	}
	if code, _, errs := runVMC(t, "snap", proj, "--asked", "make the base a little longer", "--asked-parts", "Base", "--force"); code != 0 {
		t.Fatalf("round 2: %d %s", code, errs)
	}
	scene(2)
	code, _, errs := runVMC(t, "snap", proj, "--asked", "make the base a little longer", "--asked-parts", "Base")
	want := `BROKEN: Rail_Front moved 1.00 m along -Z (settled at z 3.00 to 4.00 m; now z 2.00 to 3.00 m), unasked. ` +
		`It was settled in round 1 ("the front rail floats: raise it"). It's back toward the state the person rejected (z 2.00 to 3.00 m).`
	if code != 3 || !strings.Contains(errs, want) {
		t.Fatalf("round 3 exited %d and said:\n%s\nnot\n%s", code, errs, want)
	}
	code, out, errs := runVMC(t, "snap", proj, "--force")
	want = `BROKEN since round 3: Rail_Front moved 1.00 m along -Z (settled at z 3.00 to 4.00 m; now z 2.00 to 3.00 m), and it isn't back yet.`
	if code != 3 || !strings.Contains(errs, want) || !strings.Contains(out, want) {
		t.Fatalf("round 4 exited %d and said:\n%s\n%s\nnot\n%s", code, errs, out, want)
	}
}
