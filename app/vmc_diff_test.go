package main

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// vmcCmpTestFacts is a Blender round's facts of these parts.
func vmcCmpTestFacts(parts ...VMCPart) VMCFacts {
	return VMCFacts{Version: 1, Kind: "blend", Units: "m", Parts: parts, Views: map[string]VMCViewFacts{}}
}

func vmcCmpFindChange(cs []VMCChange, part, kind string) (VMCChange, bool) {
	for _, c := range cs {
		if c.Part == part && c.Kind == kind {
			return c, true
		}
	}
	return VMCChange{}, false
}

func TestTwoRoundsOfAMachineSayWhatChangedPartByPart(t *testing.T) {
	trackL := vmcCmpTestPart("Track_L", [3]float64{0, 1, 0.45}, [3]float64{4, 0.5, 0.9})
	trackR := vmcCmpTestPart("Track_R", [3]float64{0, -1, 0.45}, [3]float64{4, 0.5, 0.9})
	boom := vmcCmpTestPart("Boom_Body", [3]float64{1.45, 0, 2}, [3]float64{2.9, 0.4, 0.5})
	exhaust := vmcCmpTestPart("Exhaust", [3]float64{-1, 0.5, 2.5}, [3]float64{0.1, 0.1, 0.5})
	lamp := vmcCmpTestPart("Old_Lamp", [3]float64{0, 0, 3}, [3]float64{0.2, 0.2, 0.2})
	prev := vmcCmpTestFacts(trackL, trackR, boom, exhaust, lamp)

	trackR2 := vmcCmpMovedBy(trackR, [3]float64{0, -0.2, 0})
	boom2 := boom
	boom2.Box[1][0] -= 0.3 // shortened at its tip
	boom2.Dims[0] = 2.6
	beacon := vmcCmpMovedBy(lamp, [3]float64{0.5, 0, 0})
	beacon.Name = "Beacon" // the same shape, renamed and moved
	step := vmcCmpTestPart("Cab_Step", [3]float64{1.2, 0.4, 0.9}, [3]float64{1.2, 0.4, 0.3})
	cur := vmcCmpTestFacts(trackL, trackR2, boom2, beacon, step)

	changes, regions, err := vmcCompare(prev, cur, "", "", VMCRig{Kind: "blend"}, "")
	if err != nil || regions != nil {
		t.Fatalf("with no pictures: %v %v", err, regions)
	}
	want := []VMCChange{
		{Part: "Track_R", Kind: "moved", Words: "moved 0.20 m along -Y", Amount: 0.2},
		{Part: "Boom_Body", Kind: "resized", Words: "X size 2.90 to 2.60 m", Amount: 0.3},
		{Part: "Beacon", Kind: "renamed", Words: "renamed from Old_Lamp"},
		{Part: "Beacon", Kind: "moved", Words: "moved 0.50 m along +X", Amount: 0.5},
		{Part: "Cab_Step", Kind: "added", Words: "added at 1.20, 0.40, 0.90 m, 1.20 × 0.40 × 0.30 m"},
		{Part: "Exhaust", Kind: "removed", Words: "removed"},
	}
	if got, w := vmcCmpWordsOf(changes), vmcCmpWordsOf(want); got != w {
		t.Fatalf("the changes are\n%s\nwant\n%s", got, w)
	}
	for i := range want {
		if d := changes[i].Amount - want[i].Amount; d > 1e-9 || d < -1e-9 {
			t.Errorf("%s %s's amount is %v, want %v", changes[i].Part, changes[i].Kind, changes[i].Amount, want[i].Amount)
		}
	}

	// Without a shape's hash, the same faces and a box within 1% is renamed; two alike are paired by place.
	a, b := trackL, trackR
	a.Geo, b.Geo = "", ""
	a2, b2 := a, b
	a2.Name, b2.Name = "Track_Left", "Track_Right"
	changes, _, _ = vmcCompare(vmcCmpTestFacts(a, b), vmcCmpTestFacts(b2, a2), "", "", VMCRig{Kind: "blend"}, "")
	if got := vmcCmpWordsOf(changes); got != "Track_Right renamed: renamed from Track_R\nTrack_Left renamed: renamed from Track_L" {
		t.Errorf("two tracks renamed:\n%s", got)
	}
	// Facts that couldn't be read (nothing at all) don't make every part new.
	if changes, _, _ := vmcCompare(VMCFacts{}, cur, "", "", VMCRig{Kind: "blend"}, ""); len(changes) != 0 {
		t.Errorf("against facts that couldn't be read: %s", vmcCmpWordsOf(changes))
	}
}

func vmcCmpWordsOf(cs []VMCChange) string {
	var lines []string
	for _, c := range cs {
		line := c.Part + " " + c.Kind + ": " + c.Words
		if c.Followed != "" {
			line += " [with " + c.Followed + "]"
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func TestAChildThatWentAlongWithItsParentIsSaidOnce(t *testing.T) {
	boom := vmcCmpTestPart("Boom_Body", [3]float64{1.5, 0, 2}, [3]float64{3, 0.4, 0.5})
	arm := vmcCmpTestPart("Arm_Body", [3]float64{3.5, 0, 2}, [3]float64{1.4, 0.3, 0.3})
	arm.Parent = "Boom_Body"
	bucket := vmcCmpTestPart("Bucket", [3]float64{4.5, 0, 1.5}, [3]float64{1, 1.6, 0.8})
	bucket.Parent = "Arm_Body"
	bucket.Mats, bucket.MatHash = []string{"Steel"}, "s"
	cab := vmcCmpTestPart("Cab", [3]float64{-1, 0, 2}, [3]float64{1.4, 1.4, 1.6})
	prev := vmcCmpTestFacts(boom, arm, bucket, cab)

	up := [3]float64{0, 0, 0.5}
	bucket2 := vmcCmpMovedBy(bucket, up)
	bucket2.Mats, bucket2.MatHash = []string{"Paint_Orange"}, "o"
	cur := vmcCmpTestFacts(vmcCmpMovedBy(boom, up), vmcCmpMovedBy(arm, up), bucket2, cab)
	changes, _, _ := vmcCompare(prev, cur, "", "", VMCRig{Kind: "blend"}, "")
	want := strings.Join([]string{
		"Boom_Body moved: moved 0.50 m along +Z",
		"Arm_Body moved: moved with Boom_Body [with Boom_Body]",
		"Bucket moved: moved with Boom_Body [with Boom_Body]",
		"Bucket repainted: repainted: Steel to Paint_Orange",
	}, "\n")
	if got := vmcCmpWordsOf(changes); got != want {
		t.Errorf("the boom raised with its arm and bucket:\n%s\nwant\n%s", got, want)
	}

	// The arm also moved along the boom itself: that's said, and the bucket went along with the arm.
	cur = vmcCmpTestFacts(vmcCmpMovedBy(boom, up), vmcCmpMovedBy(arm, [3]float64{0.2, 0, 0.5}), vmcCmpMovedBy(bucket, [3]float64{0.2, 0, 0.5}), cab)
	changes, _, _ = vmcCompare(prev, cur, "", "", VMCRig{Kind: "blend"}, "")
	want = strings.Join([]string{
		"Boom_Body moved: moved 0.50 m along +Z",
		"Arm_Body moved: moved with Boom_Body [with Boom_Body]",
		"Arm_Body moved: moved 0.20 m along +X relative to Boom_Body",
		"Bucket moved: moved with Arm_Body [with Arm_Body]",
	}, "\n")
	if got := vmcCmpWordsOf(changes); got != want {
		t.Errorf("the arm moved along the boom too:\n%s\nwant\n%s", got, want)
	}

	// A part that moved by itself while its parent didn't is its own move.
	cur = vmcCmpTestFacts(boom, vmcCmpMovedBy(arm, up), bucket, cab)
	changes, _, _ = vmcCompare(prev, cur, "", "", VMCRig{Kind: "blend"}, "")
	if got := vmcCmpWordsOf(changes); got != "Arm_Body moved: moved 0.50 m along +Z" {
		t.Errorf("the arm moved on its own: %s", got)
	}
}

// vmcCmpTestClayAndIDs writes a view's clay pass (see-through, each part's rectangle grey) and its ids pass
// (black, each part's rectangle its colour) into dir.
func vmcCmpTestClayAndIDs(t *testing.T, dir, view string, w, h int, rects map[string][4]int, ids map[string]string, shade map[string]uint8) {
	t.Helper()
	clay := image.NewNRGBA(image.Rect(0, 0, w, h))
	idImg := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idImg.Set(x, y, color.RGBA{0, 0, 0, 255})
		}
	}
	names := make([]string, 0, len(rects))
	for n := range rects {
		names = append(names, n)
	}
	for _, n := range names {
		r := rects[n]
		c, _ := vmcCmpHexColour(ids[n])
		g := uint8(153)
		if s, ok := shade[n]; ok {
			g = s
		}
		for y := r[1]; y < r[1]+r[3]; y++ {
			for x := r[0]; x < r[0]+r[2]; x++ {
				clay.SetNRGBA(x, y, color.NRGBA{g, g, g, 255})
				idImg.Set(x, y, color.RGBA{uint8(c[0]), uint8(c[1]), uint8(c[2]), 255})
			}
		}
	}
	if err := vmcWritePNG(filepath.Join(dir, view+".clay.png"), clay); err != nil {
		t.Fatal(err)
	}
	if err := vmcWritePNG(filepath.Join(dir, view+".ids.png"), idImg); err != nil {
		t.Fatal(err)
	}
}

func TestRegionsAreFoundAndNamedFromTheIdsPass(t *testing.T) {
	root := t.TempDir()
	prevViews, curViews, changesDir := filepath.Join(root, "0"), filepath.Join(root, "1"), filepath.Join(root, "changes")
	ids := map[string]string{"Block": "#c82828", "Base": "#28c828"}
	// The block (20 × 20) moves 15 pixels right; the base stays, but a patch of it looks different now.
	vmcCmpTestClayAndIDs(t, prevViews, "side", 160, 100, map[string][4]int{"Block": {20, 30, 20, 20}, "Base": {90, 60, 60, 30}}, ids, nil)
	vmcCmpTestClayAndIDs(t, curViews, "side", 160, 100, map[string][4]int{"Block": {35, 30, 20, 20}, "Base": {90, 60, 60, 30}}, ids, nil)
	clay, _ := vmcReadPNG(filepath.Join(curViews, "side.clay.png"))
	for y := 70; y < 80; y++ {
		for x := 120; x < 130; x++ {
			clay.SetNRGBA(x, y, color.NRGBA{90, 90, 90, 255})
		}
	}
	if err := vmcWritePNG(filepath.Join(curViews, "side.clay.png"), clay); err != nil {
		t.Fatal(err)
	}
	block := vmcCmpTestPart("Block", [3]float64{0, 0, 1}, [3]float64{1, 1, 1})
	base := vmcCmpTestPart("Base", [3]float64{3, 0, 0.5}, [3]float64{3, 2, 1})
	prev, cur := vmcCmpTestFacts(block, base), vmcCmpTestFacts(vmcCmpMovedBy(block, [3]float64{0.75, 0, 0}), base)
	prev.Views["side"] = VMCViewFacts{IDs: ids}
	cur.Views["side"] = VMCViewFacts{IDs: ids}
	rig := VMCRig{Kind: "blend", Views: []VMCView{{Name: "side", Kind: "ortho", Width: 160, Height: 100}}}

	changes, regions, err := vmcCompare(prev, cur, prevViews, curViews, rig, changesDir)
	if err != nil {
		t.Fatal(err)
	}
	// On flat clay a moved block changes only its leading and trailing edges: two regions of 15 × 20, each
	// grown 2 pixels, both the block's. Then the base's patch (10 × 10), which no measured change explains.
	want := []VMCRegion{
		{Box: [4]int{18, 28, 19, 24}, Parts: []string{"Block"}, Pixels: 300},
		{Box: [4]int{38, 28, 19, 24}, Parts: []string{"Block"}, Pixels: 300},
		{Box: [4]int{118, 68, 14, 14}, Parts: []string{"Base"}, Pixels: 100},
	}
	if !reflect.DeepEqual(regions["side"], want) {
		t.Errorf("the regions are\n%+v\nwant\n%+v", regions["side"], want)
	}
	c, ok := vmcCmpFindChange(changes, "Base", "changed")
	if !ok || c.Words != "looks different in the side view (100 pixels), though none of its measured facts changed" || c.Amount != 100 {
		t.Errorf("what the numbers missed: %+v (%s)", c, vmcCmpWordsOf(changes))
	}
	if _, ok := vmcCmpFindChange(changes, "Block", "moved"); !ok {
		t.Errorf("the block's move: %s", vmcCmpWordsOf(changes))
	}

	// The changes picture: the clay over mid grey, each region outlined in red.
	pic, err := vmcReadPNG(filepath.Join(changesDir, "side.png"))
	if err != nil {
		t.Fatal(err)
	}
	if pic.Rect.Dx() != 160 || pic.Rect.Dy() != 100 {
		t.Fatalf("the changes picture is %v", pic.Rect)
	}
	for _, c := range []struct {
		x, y int
		want color.NRGBA
	}{
		{0, 0, color.NRGBA{128, 128, 128, 255}},   // the see-through ground, over mid grey
		{45, 40, color.NRGBA{153, 153, 153, 255}}, // the block, now
		{18, 28, vmcCmpChangeRed},                 // a region's corner
		{19, 40, vmcCmpChangeRed},                 // its side, 2 pixels thick
		{20, 40, color.NRGBA{128, 128, 128, 255}}, // inside it, where the block was
		{125, 75, color.NRGBA{90, 90, 90, 255}},
	} {
		if got := pic.NRGBAAt(c.x, c.y); got != c.want {
			t.Errorf("the changes picture at %d, %d is %v, want %v", c.x, c.y, got, c.want)
		}
	}

	// An unchanged round: no regions, and a changes picture with no red in it.
	changes, regions, err = vmcCompare(prev, prev, prevViews, prevViews, rig, changesDir)
	if err != nil || len(changes) != 0 || regions != nil {
		t.Errorf("an unchanged round: %v %v %v", changes, regions, err)
	}
	pic, _ = vmcReadPNG(filepath.Join(changesDir, "side.png"))
	for i := 0; i < len(pic.Pix); i += 4 {
		if pic.Pix[i] == vmcCmpChangeRed.R && pic.Pix[i+1] == vmcCmpChangeRed.G {
			t.Fatal("an unchanged round's changes picture has red in it")
		}
	}
}

func TestATinyDifferenceIsNoise(t *testing.T) {
	root := t.TempDir()
	ids := map[string]string{"Block": "#c82828"}
	rig := VMCRig{Kind: "blend", Views: []VMCView{{Name: "v", Kind: "ortho", Width: 1000, Height: 1000}}}
	// 1,000 × 1,000: a region under 0.002% (20 pixels) is dropped, one of 20 kept.
	vmcCmpTestClayAndIDs(t, filepath.Join(root, "0"), "v", 1000, 1000, map[string][4]int{"Block": {100, 100, 200, 200}}, ids, nil)
	for _, c := range []struct {
		w, h  int
		found bool
	}{{4, 4, false}, {1, 19, false}, {4, 5, true}} { // 16, 19 and 20 pixels
		cur := filepath.Join(root, "c")
		os.RemoveAll(cur)
		vmcCmpTestClayAndIDs(t, cur, "v", 1000, 1000, map[string][4]int{"Block": {100, 100, 200, 200}}, ids, nil)
		clay, _ := vmcReadPNG(filepath.Join(cur, "v.clay.png"))
		for y := 500; y < 500+c.h; y++ {
			for x := 500; x < 500+c.w; x++ {
				clay.SetNRGBA(x, y, color.NRGBA{153, 153, 153, 255})
			}
		}
		vmcWritePNG(filepath.Join(cur, "v.clay.png"), clay)
		_, regions, _ := vmcCompare(vmcCmpTestFacts(), vmcCmpTestFacts(), filepath.Join(root, "0"), cur, rig, "")
		if (len(regions["v"]) == 1) != c.found {
			t.Errorf("a %d × %d difference: %+v", c.w, c.h, regions)
		}
	}
	// A part the grey of the ground behind it shows only in its alpha: 64 levels of it is noise, 65 a change.
	for _, c := range []struct {
		a     uint8
		found bool
	}{{64, false}, {65, true}} {
		cur := filepath.Join(root, "a")
		vmcCmpTestClayAndIDs(t, cur, "v", 1000, 1000, map[string][4]int{"Block": {100, 100, 200, 200}}, ids, nil)
		clay, _ := vmcReadPNG(filepath.Join(cur, "v.clay.png"))
		for y := 600; y < 620; y++ {
			for x := 600; x < 620; x++ {
				clay.SetNRGBA(x, y, color.NRGBA{128, 128, 128, c.a})
			}
		}
		vmcWritePNG(filepath.Join(cur, "v.clay.png"), clay)
		_, regions, _ := vmcCompare(vmcCmpTestFacts(), vmcCmpTestFacts(), filepath.Join(root, "0"), cur, rig, "")
		if (len(regions["v"]) > 0) != c.found {
			t.Errorf("a mid grey patch at alpha %d: %+v", c.a, regions)
		}
	}
	// A pixel 12 levels off is the same pixel; 13 off, a change.
	for _, c := range []struct {
		g     uint8
		found bool
	}{{165, false}, {166, true}} {
		cur := filepath.Join(root, "g")
		vmcCmpTestClayAndIDs(t, cur, "v", 1000, 1000, map[string][4]int{"Block": {100, 100, 200, 200}}, ids, map[string]uint8{"Block": c.g})
		_, regions, _ := vmcCompare(vmcCmpTestFacts(), vmcCmpTestFacts(), filepath.Join(root, "0"), cur, rig, "")
		if (len(regions["v"]) > 0) != c.found {
			t.Errorf("grey 153 to %d: %+v", c.g, regions)
		}
	}
}

func TestAViewThatChangedSizeIsntComparedPixelByPixel(t *testing.T) {
	root := t.TempDir()
	vmcTestPicture(t, filepath.Join(root, "0", "picture.clay.png"), 160, 100, vmcRed, 10, 10)
	vmcTestPicture(t, filepath.Join(root, "1", "picture.clay.png"), 100, 160, vmcRed, 10, 10)
	facts := VMCFacts{Kind: "picture", Units: "px", Parts: []VMCPart{}, Views: map[string]VMCViewFacts{"picture": {}}}
	changes, regions, err := vmcCompare(facts, facts, filepath.Join(root, "0"), filepath.Join(root, "1"), VMCRig{Kind: "picture"}, filepath.Join(root, "changes"))
	if err == nil || !strings.Contains(err.Error(), "The picture view is 100 × 160 pixels now and was 160 × 100, so its pixels weren't compared.") {
		t.Errorf("said %v", err)
	}
	if len(changes) != 0 || regions != nil || fileExists(filepath.Join(root, "changes", "picture.png")) {
		t.Errorf("compared anyway: %v %v", changes, regions)
	}
}

func TestAPageRegionIsNamedByItsLandmarks(t *testing.T) {
	root := t.TempDir()
	prevViews, curViews := filepath.Join(root, "0"), filepath.Join(root, "1")
	vmcTestPicture(t, filepath.Join(prevViews, "desktop.clay.png"), 400, 300, color.NRGBA{255, 255, 255, 255}, 0, 0)
	vmcTestPicture(t, filepath.Join(curViews, "desktop.clay.png"), 400, 300, color.NRGBA{255, 255, 255, 255}, 0, 0)
	clay, _ := vmcReadPNG(filepath.Join(curViews, "desktop.clay.png"))
	for y := 60; y < 80; y++ { // the hero picture's content changed
		for x := 230; x < 270; x++ {
			clay.SetNRGBA(x, y, color.NRGBA{20, 120, 200, 255})
		}
	}
	vmcWritePNG(filepath.Join(curViews, "desktop.clay.png"), clay)
	boxes := map[string][4]int{
		"main":                         {0, 0, 400, 300},
		"main > section#hero":          {0, 0, 400, 150},
		"main > section#hero > img":    {200, 40, 150, 80},
		"main > section#hero > h1":     {20, 40, 160, 40},
		"main > section#pricing":       {0, 150, 400, 150},
		"main > section#hero > p.lede": {20, 90, 160, 20},
	}
	var parts []VMCPart
	for name, b := range boxes {
		tag := name[strings.LastIndex(name, " ")+1:]
		if i := strings.IndexAny(tag, "#."); i > 0 {
			tag = tag[:i]
		}
		parts = append(parts, VMCPart{Name: name, Type: tag, Render: true, Rot: [4]float64{1, 0, 0, 0}, Scale: [3]float64{1, 1, 1},
			Box: [2][3]float64{{float64(b[0]), float64(b[1]), 0}, {float64(b[0] + b[2]), float64(b[1] + b[3]), 0}}})
	}
	facts := VMCFacts{Kind: "page", Units: "px", Parts: parts, Views: map[string]VMCViewFacts{"desktop": {Boxes: boxes}}}
	rig := VMCRig{Kind: "page", Views: []VMCView{{Name: "desktop", Kind: "viewport", Width: 400, Height: 300}}}
	changes, regions, err := vmcCompare(facts, facts, prevViews, curViews, rig, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(regions["desktop"]) != 1 {
		t.Fatalf("regions %+v", regions)
	}
	// The smallest box holding its middle first, then the most overlapped.
	if got := regions["desktop"][0].Parts; !reflect.DeepEqual(got, []string{"main > section#hero > img", "main", "main > section#hero"}) {
		t.Errorf("the region is named %q", got)
	}
	if c, ok := vmcCmpFindChange(changes, "main > section#hero > img", "changed"); !ok || !strings.Contains(c.Words, "looks different in the desktop view (800 pixels)") {
		t.Errorf("the picture whose content changed: %s", vmcCmpWordsOf(changes))
	}
}

func TestAPictureSubjectsRegionsHaveNoParts(t *testing.T) {
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	vmcRepaint(t, proj, vmcBlue, 300)
	r, err := l.Snap(context.Background(), VMCSnapOpts{})
	if err != nil {
		t.Fatal(err)
	}
	rs := r.Regions["picture"]
	if len(rs) == 0 || len(r.Changes) != 0 {
		t.Fatalf("the repainted picture's round: regions %+v, changes %+v, notes %q", r.Regions, r.Changes, r.Notes)
	}
	b, _ := json.Marshal(rs[0])
	if !strings.Contains(string(b), `"parts":[]`) {
		t.Errorf("a region with no parts reads %s", b)
	}
	if !fileExists(filepath.Join(l.ChangesDir(r.N), "picture.png")) {
		t.Error("no changes picture was written")
	}
	// The round, read back, has its regions.
	if back, err := l.Round(r.N); err != nil || !reflect.DeepEqual(back.Regions, r.Regions) {
		t.Errorf("read back: %+v (%v)", back.Regions, err)
	}
}

func TestAPartThatLeftTheFrameIsSaidSo(t *testing.T) {
	// An orthographic camera 10 m in front, looking along +Y: 4 m across, 2 m high (200 × 100 pixels).
	view := VMCView{Name: "side", Kind: "ortho", Ortho: 4, Width: 200, Height: 100,
		Matrix: []float64{1, 0, 0, 0, 0, 0, -1, -10, 0, 1, 0, 0, 0, 0, 0, 1}}
	rig := VMCRig{Kind: "blend", Views: []VMCView{view}}
	boom := vmcCmpTestPart("Boom_Body", [3]float64{0.5, 0, 0}, [3]float64{1, 0.4, 0.4})
	arm := vmcCmpTestPart("Arm_Body", [3]float64{1.2, 0, 0}, [3]float64{0.4, 0.3, 0.3})
	arm.Parent = "Boom_Body"
	cab := vmcCmpTestPart("Cab", [3]float64{-1, 0, 0}, [3]float64{0.5, 0.5, 0.5})
	prev := vmcCmpTestFacts(boom, arm, cab)
	prev.Views["side"] = VMCViewFacts{Pixels: map[string]int{"Boom_Body": 1000, "Arm_Body": 300, "Cab": 400}}

	by := [3]float64{1.2, 0, 0} // the boom reaches past the frame's edge (x = 2), its arm with it
	cur := vmcCmpTestFacts(vmcCmpMovedBy(boom, by), vmcCmpMovedBy(arm, by), cab)
	cur.Views["side"] = VMCViewFacts{Pixels: map[string]int{"Boom_Body": 700, "Cab": 400}, Out: []string{"Arm_Body"}}
	changes, _, _ := vmcCompare(prev, cur, "", "", rig, "")
	if c, ok := vmcCmpFindChange(changes, "Boom_Body", "out"); !ok || c.Words != "is now partly out of the side view" {
		t.Errorf("the boom: %s", vmcCmpWordsOf(changes))
	}
	// The arm went along with the boom, whose line says it: not said again.
	if _, ok := vmcCmpFindChange(changes, "Arm_Body", "out"); ok {
		t.Errorf("the arm's going out was said again: %s", vmcCmpWordsOf(changes))
	}
	// A part that moved wholly out by itself.
	cur = vmcCmpTestFacts(boom, arm, vmcCmpMovedBy(cab, [3]float64{-3, 0, 0}))
	cur.Views["side"] = VMCViewFacts{Pixels: map[string]int{"Boom_Body": 1000, "Arm_Body": 300}, Out: []string{"Cab"}}
	changes, _, _ = vmcCompare(prev, cur, "", "", rig, "")
	if c, ok := vmcCmpFindChange(changes, "Cab", "out"); !ok || c.Words != "is now out of the side view" {
		t.Errorf("the cab: %s", vmcCmpWordsOf(changes))
	}
	// Inside the frame: no line.
	cur = vmcCmpTestFacts(vmcCmpMovedBy(boom, [3]float64{0.3, 0, 0}), vmcCmpMovedBy(arm, [3]float64{0.3, 0, 0}), cab)
	cur.Views["side"] = VMCViewFacts{Pixels: map[string]int{"Boom_Body": 1000, "Arm_Body": 300, "Cab": 400}}
	changes, _, _ = vmcCompare(prev, cur, "", "", rig, "")
	if _, ok := vmcCmpFindChange(changes, "Boom_Body", "out"); ok {
		t.Errorf("a boom still in the frame: %s", vmcCmpWordsOf(changes))
	}
	// Partly out already, then renamed: nothing new about the frame.
	out := vmcCmpMovedBy(boom, by)
	prevOut := vmcCmpTestFacts(out, cab)
	prevOut.Views["side"] = VMCViewFacts{Pixels: map[string]int{"Boom_Body": 700, "Cab": 400}}
	renamed := out
	renamed.Name = "Boom_Main"
	cur = vmcCmpTestFacts(renamed, cab)
	cur.Views["side"] = VMCViewFacts{Pixels: map[string]int{"Boom_Main": 690, "Cab": 400}}
	changes, _, _ = vmcCompare(prevOut, cur, "", "", rig, "")
	if got := vmcCmpWordsOf(changes); got != "Boom_Main renamed: renamed from Boom_Body" {
		t.Errorf("a part partly out already, renamed: %s", got)
	}
	if got := vmcCmpBoxPastFrame(vmcCmpMovedBy(boom, by), view); got != 1 {
		t.Errorf("the boom past the frame's edge is %d", got)
	}
	persp := VMCView{Name: "three-quarter", Kind: "persp", Lens: 50, Sensor: 36, Width: 200, Height: 100, Matrix: view.Matrix}
	if got := vmcCmpBoxPastFrame(boom, persp); got != 0 { // 10 m away, a 50 mm lens sees 7.2 × 3.6 m
		t.Errorf("the boom in a perspective view is %d", got)
	}
	if got := vmcCmpBoxPastFrame(vmcCmpMovedBy(boom, [3]float64{20, 0, 0}), persp); got != 2 {
		t.Errorf("a boom far to the side of a perspective view is %d", got)
	}
	// A camera matched to a photo has a lens shift: its frame is moved by that much of its longer side
	// (the orthographic one 1.2 m to the right, the perspective one 3.6 m to the left at 10 m).
	shifted := view
	shifted.Shift = []float64{0.3, 0}
	if got := vmcCmpBoxPastFrame(vmcCmpMovedBy(boom, by), shifted); got != 0 {
		t.Errorf("the boom inside a shifted frame is %d", got)
	}
	if got := vmcCmpBoxPastFrame(cab, shifted); got != 1 {
		t.Errorf("the cab across a shifted frame's edge is %d", got)
	}
	persp.Shift = []float64{-0.5, 0}
	if got := vmcCmpBoxPastFrame(boom, persp); got != 1 {
		t.Errorf("the boom across a shifted perspective frame's edge is %d", got)
	}
}

func TestAPageLandmarkWiderThanThePhoneIsSaid(t *testing.T) {
	rig := VMCRig{Kind: "page", Views: []VMCView{{Name: "phone", Kind: "viewport", Width: 390, Height: 844}}}
	table := VMCPart{Name: "main > table", Type: "table", Render: true, Box: [2][3]float64{{20, 400, 0}, {1000, 600, 0}}}
	prev := VMCFacts{Kind: "page", Units: "px", Parts: []VMCPart{table}, Views: map[string]VMCViewFacts{"phone": {Boxes: map[string][4]int{"main > table": {10, 600, 370, 200}}}}}
	wide := table
	wide.Box[1][0] = 1300
	cur := VMCFacts{Kind: "page", Units: "px", Parts: []VMCPart{wide}, Views: map[string]VMCViewFacts{"phone": {Boxes: map[string][4]int{"main > table": {10, 600, 520, 200}}}}}
	changes, _, _ := vmcCompare(prev, cur, "", "", rig, "")
	if c, ok := vmcCmpFindChange(changes, "main > table", "out"); !ok || c.Words != "is now partly out of the phone view" {
		t.Errorf("a table wider than the phone: %s", vmcCmpWordsOf(changes))
	}
}

func TestTheScoreIsTheOverlapWithTheOutline(t *testing.T) {
	ledger := t.TempDir()
	views := filepath.Join(ledger, "rounds", "0001", "views")
	// The clay covers the left half of a 100 × 100 view; the outline the middle half: they share a quarter
	// of the picture, and together cover three quarters, so 1/3.
	clay := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 50; x++ {
			clay.SetNRGBA(x, y, color.NRGBA{153, 153, 153, 255})
		}
	}
	vmcWritePNG(filepath.Join(views, "front.clay.png"), clay)
	mask := func(name string, w, h int) {
		m := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				c := color.NRGBA{0, 0, 0, 255}
				if x >= w/4 && x < 3*w/4 {
					c = color.NRGBA{255, 255, 255, 255}
				}
				m.SetNRGBA(x, y, c)
			}
		}
		vmcWritePNG(filepath.Join(ledger, "targets", name), m)
	}
	mask("outline.png", 100, 100)
	mask("outline-big.png", 400, 400)
	mask("outline-wide.png", 400, 300)
	rig := VMCRig{Kind: "blend", Targets: []VMCTarget{{View: "front", Image: "targets/photo.png", Outline: "targets/outline.png"}}}
	if got := vmcScore(rig, ledger, views); !reflect.DeepEqual(got, map[string]float64{"front": 0.333}) {
		t.Errorf("the score is %v", got)
	}
	rig.Targets[0].Outline = "targets/outline-big.png" // scaled to the view
	if got := vmcScore(rig, ledger, views); !reflect.DeepEqual(got, map[string]float64{"front": 0.333}) {
		t.Errorf("against a bigger outline the score is %v", got)
	}
	rig.Targets[0].Outline = "targets/outline-wide.png"
	got, notes := vmcScoreNotes(rig, ledger, views)
	if got != nil || len(notes) != 1 || !strings.Contains(notes[0], "outline is 400 × 300 pixels, not the view's shape (100 × 100), so it wasn't scored") {
		t.Errorf("an outline of another shape: %v %q", got, notes)
	}
	// A Blender view with a photo and no outline isn't scored: a clay render isn't like a photo.
	rig.Targets[0].Outline = ""
	if got := vmcScore(rig, ledger, views); got != nil {
		t.Errorf("a photo alone scored %v", got)
	}
	// A page's likeness to its target: itself 1, its opposite 0.
	page := VMCRig{Kind: "page", Targets: []VMCTarget{{View: "front", Image: "targets/same.png"}}}
	vmcWritePNG(filepath.Join(ledger, "targets", "same.png"), clay)
	if got := vmcScore(page, ledger, views); got["front"] != 1 {
		t.Errorf("a picture against itself scored %v", got)
	}
	white, black := image.NewNRGBA(image.Rect(0, 0, 512, 512)), image.NewNRGBA(image.Rect(0, 0, 512, 512))
	for i := 0; i < len(white.Pix); i += 4 {
		white.Pix[i], white.Pix[i+1], white.Pix[i+2], white.Pix[i+3] = 255, 255, 255, 255
		black.Pix[i+3] = 255
	}
	vmcWritePNG(filepath.Join(views, "page.clay.png"), white)
	vmcWritePNG(filepath.Join(ledger, "targets", "black.png"), black)
	page.Targets = []VMCTarget{{View: "page", Image: "targets/black.png"}}
	if got := vmcScore(page, ledger, views); got["page"] != 0 {
		t.Errorf("white against black scored %v", got)
	}
}

// vmcCmpTestLandmark is a page landmark at x, y, w × h.
func vmcCmpTestLandmark(name, tag string, x, y, w, h float64) VMCPart {
	return VMCPart{Name: name, Type: tag, Render: true, Rot: [4]float64{1, 0, 0, 0}, Scale: [3]float64{1, 1, 1},
		Box: [2][3]float64{{x, y, 0}, {x + w, y + h, 0}}, Dims: [3]float64{w, h, 0}, Loc: [3]float64{x + w/2, y + h/2, 0},
		TextHash: "t-" + name, Text: name}
}

func TestAPageLandmarkPushedDownByOneAboveIsSaidSo(t *testing.T) {
	prev := VMCFacts{Kind: "page", Units: "px", Views: map[string]VMCViewFacts{}, Parts: []VMCPart{
		vmcCmpTestLandmark("header", "header", 0, 0, 1440, 80),
		vmcCmpTestLandmark("section#hero", "section", 0, 80, 1440, 200),
		vmcCmpTestLandmark("section#hero > h1", "h1", 100, 120, 800, 80),
		vmcCmpTestLandmark("section#features", "section", 0, 300, 1440, 400),
		vmcCmpTestLandmark("section#features > h2", "h2", 100, 320, 600, 40),
		vmcCmpTestLandmark("footer", "footer", 0, 800, 1440, 100),
	}}
	// The heading wraps to a second line: 40 px taller, and its section with it; the rest of the page flows
	// down 40 px.
	cur := VMCFacts{Kind: "page", Units: "px", Views: map[string]VMCViewFacts{}, Parts: []VMCPart{
		vmcCmpTestLandmark("header", "header", 0, 0, 1440, 80),
		vmcCmpTestLandmark("section#hero", "section", 0, 80, 1440, 240),
		vmcCmpTestLandmark("section#hero > h1", "h1", 100, 120, 800, 120),
		vmcCmpTestLandmark("section#features", "section", 0, 340, 1440, 400),
		vmcCmpTestLandmark("section#features > h2", "h2", 100, 360, 600, 40),
		vmcCmpTestLandmark("footer", "footer", 0, 840, 1440, 100),
	}}
	changes, _, _ := vmcCompare(prev, cur, "", "", VMCRig{Kind: "page"}, "")
	want := strings.Join([]string{
		"section#hero resized: height 200 to 240 px",
		"section#hero > h1 resized: height 80 to 120 px",
		"section#features moved: moved 40 px down as section#hero > h1 grew [with section#hero > h1]",
		"section#features > h2 moved: moved with section#hero > h1 [with section#hero > h1]",
		"footer moved: moved 40 px down as section#hero > h1 grew [with section#hero > h1]",
	}, "\n")
	if got := vmcCmpWordsOf(changes); got != want {
		t.Errorf("a taller heading pushing the page down:\n%s\nwant\n%s", got, want)
	}

	// A section added above pushes what's below it down; the moved one that also got new text keeps that.
	cur = VMCFacts{Kind: "page", Units: "px", Views: map[string]VMCViewFacts{}, Parts: []VMCPart{
		vmcCmpTestLandmark("header", "header", 0, 0, 1440, 80),
		vmcCmpTestLandmark("section#hero", "section", 0, 80, 1440, 200),
		vmcCmpTestLandmark("section#hero > h1", "h1", 100, 120, 800, 80),
		vmcCmpTestLandmark("section#news", "section", 0, 300, 1440, 150),
		vmcCmpTestLandmark("section#features", "section", 0, 470, 1440, 400),
		vmcCmpTestLandmark("section#features > h2", "h2", 100, 490, 600, 40),
		vmcCmpTestLandmark("footer", "footer", 0, 970, 1440, 100),
	}}
	cur.Parts[6].TextHash, cur.Parts[6].Text = "t-new", "Made by Acme"
	changes, _, _ = vmcCompare(prev, cur, "", "", VMCRig{Kind: "page"}, "")
	want = strings.Join([]string{
		"section#news added: added at 0, 300 px, 1440 × 150 px",
		"section#features moved: moved 170 px down below the new section#news [with section#news]",
		"section#features > h2 moved: moved with section#news [with section#news]",
		"footer moved: moved 170 px down below the new section#news [with section#news]",
		`footer retexted: text now "Made by Acme"`,
	}, "\n")
	if got := vmcCmpWordsOf(changes); got != want {
		t.Errorf("a section added:\n%s\nwant\n%s", got, want)
	}
}

// Real Workbench renders (Blender 5.2.2, cropped): an excavator's cab moved 0.30 m back, seen from the side. On
// flat clay a moved part changes its leading and trailing edges: two boxes, each the cab's, and nothing said
// that wasn't measured. Render noise (anti-aliasing, cavity, the outline) makes no region of its own.
func TestARealRenderOfAMovedCabIsBoxedOnTheCab(t *testing.T) {
	dir := filepath.Join("testdata", "vmc", "compare", "excavator-cab")
	var meta struct{ IDs map[string]string }
	if err := vmcReadJSON(filepath.Join(dir, "ids.json"), &meta); err != nil {
		t.Fatal(err)
	}
	facts := vmcCmpTestFacts(vmcCmpTestPart("Cab", [3]float64{-0.6, 0, 2}, [3]float64{1.4, 1.4, 1.6}))
	facts.Views["side"] = VMCViewFacts{IDs: meta.IDs}
	moved := vmcCmpTestFacts(vmcCmpMovedBy(facts.Parts[0], [3]float64{-0.3, 0, 0}))
	moved.Views["side"] = VMCViewFacts{IDs: meta.IDs}
	rig := VMCRig{Kind: "blend", Views: []VMCView{{Name: "side", Kind: "ortho", Width: 300, Height: 260}}}
	changesDir := t.TempDir()
	changes, regions, err := vmcCompare(facts, moved, filepath.Join(dir, "0"), filepath.Join(dir, "1"), rig, changesDir)
	if err != nil {
		t.Fatal(err)
	}
	rs := regions["side"]
	if len(rs) != 2 {
		t.Fatalf("the moved cab gave %d regions: %+v", len(rs), rs)
	}
	for _, r := range rs {
		if len(r.Parts) == 0 || r.Parts[0] != "Cab" || r.Pixels < 1000 {
			t.Errorf("a region of the moved cab: %+v", r)
		}
	}
	if rs[0].Box[0] > rs[1].Box[0] { // the cab's old back edge is to its right, its new front edge to its left
		rs[0], rs[1] = rs[1], rs[0]
	}
	if rs[0].Box[0]+rs[0].Box[2] >= rs[1].Box[0] {
		t.Errorf("the two edges' boxes overlap: %+v", rs)
	}
	if got := vmcCmpWordsOf(changes); got != "Cab moved: moved 0.30 m along -X" {
		t.Errorf("the changes: %s", got)
	}
	// The same render against itself: nothing.
	if _, regions, _ := vmcCompare(facts, facts, filepath.Join(dir, "0"), filepath.Join(dir, "0"), rig, ""); regions != nil {
		t.Errorf("a render against itself: %+v", regions)
	}
}

// The clay is lit partly by a soft light from the whole sky, which what's beside a part shades: a hood made
// longer darkens the face of the frame under it, though the frame didn't change. That region is found and
// named, but the frame isn't said to have changed; a part far from any change still is.
func TestAPartShadedByANeighboursChangeIsntSaidToHaveChanged(t *testing.T) {
	root := t.TempDir()
	prevViews, curViews := filepath.Join(root, "0"), filepath.Join(root, "1")
	ids := map[string]string{"Hood": "#c82828", "Frame": "#28c828", "Tank": "#2828c8"}
	rects := map[string][4]int{"Hood": {20, 20, 40, 20}, "Frame": {10, 40, 100, 20}, "Tank": {150, 40, 30, 30}}
	// Seen from the front, the hood grows toward the camera: its outline in this view stays as it was.
	vmcCmpTestClayAndIDs(t, prevViews, "side", 200, 100, rects, ids, nil)
	vmcCmpTestClayAndIDs(t, curViews, "side", 200, 100, rects, ids, nil)
	clay, _ := vmcReadPNG(filepath.Join(curViews, "side.clay.png"))
	shade := func(x0, y0, x1, y1 int) {
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				clay.SetNRGBA(x, y, color.NRGBA{110, 110, 110, 255})
			}
		}
	}
	shade(25, 41, 55, 48)   // the frame's face under the hood, shaded by its new end
	shade(155, 45, 170, 55) // a patch of the tank, far from anything that changed
	if err := vmcWritePNG(filepath.Join(curViews, "side.clay.png"), clay); err != nil {
		t.Fatal(err)
	}
	hood := vmcCmpTestPart("Hood", [3]float64{1.0, 0, 1.25}, [3]float64{1.0, 1.2, 0.5})
	frame := vmcCmpTestPart("Frame", [3]float64{1.5, 0, 0.75}, [3]float64{3.0, 1.0, 0.5})
	tank := vmcCmpTestPart("Tank", [3]float64{4.25, 0, 0.75}, [3]float64{0.75, 0.75, 0.75})
	longer := hood
	longer.Box[1][0] += 0.4
	longer.Dims[0] += 0.4
	prev, cur := vmcCmpTestFacts(hood, frame, tank), vmcCmpTestFacts(longer, frame, tank)
	prev.Views["side"] = VMCViewFacts{IDs: ids}
	cur.Views["side"] = VMCViewFacts{IDs: ids}
	rig := VMCRig{Kind: "blend", Views: []VMCView{{Name: "side", Kind: "ortho", Width: 200, Height: 100}}}
	changes, regions, err := vmcCompare(prev, cur, prevViews, curViews, rig, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := vmcCmpFindChange(changes, "Frame", "changed"); ok {
		t.Errorf("the frame, shaded by the longer hood, was said to have changed: %s", vmcCmpWordsOf(changes))
	}
	if _, ok := vmcCmpFindChange(changes, "Tank", "changed"); !ok {
		t.Errorf("the tank's patch, far from the hood, wasn't said: %s", vmcCmpWordsOf(changes))
	}
	named := false
	for _, rg := range regions["side"] {
		if len(rg.Parts) == 1 && rg.Parts[0] == "Frame" {
			named = true
		}
	}
	if !named {
		t.Errorf("the frame's shaded face isn't a region of its own: %+v", regions["side"])
	}
}

// A landmark its section took along (the hero above it grew) keeps its own restyle and new words in the
// comparison: they're its own, whatever its section did.
func TestALandmarkItsSectionTookAlongKeepsItsRestyleAndWords(t *testing.T) {
	page := func(heroH float64) VMCFacts {
		return VMCFacts{Version: 1, Kind: "page", Units: "px", Views: map[string]VMCViewFacts{}, Parts: []VMCPart{
			stLandmark("header", "header", "", 0, 0, 1440, 80),
			stLandmark("section#hero", "section", "", 0, 80, 1440, heroH),
			stLandmark("section#features", "section", "", 0, 80+heroH, 1440, 500),
			stLandmark("section#features > h2", "h2", "section#features", 220, 140+heroH, 1000, 48),
		}}
	}
	prev, cur := page(600), page(640)
	cur.Parts[3].Color = "#cc0000"
	cur.Parts[3].TextHash, cur.Parts[3].Text = "t-new", "Built for the long haul"
	changes, _, _ := vmcCompare(prev, cur, "", "", VMCRig{Kind: "page"}, "")
	got := vmcCmpWordsOf(changes)
	if !strings.Contains(got, "section#features > h2 restyled: restyled: colour #111111 to #cc0000") ||
		!strings.Contains(got, `section#features > h2 retexted: text now "Built for the long haul"`) {
		t.Errorf("the features heading was made red and given new words:\n%s", got)
	}
	claims := vmcClaims("- made the features heading red and rewrote it", cur.Parts, changes)
	if len(claims) != 1 || claims[0].Part != "section#features > h2" || !claims[0].Done {
		t.Errorf("the claim: %+v", claims)
	}
}

// A part carried by the tip of the part it hangs from, made longer there (its mesh, not its place), moved
// with it: said once, as moving with it. A move the growth doesn't explain is the part's own.
func TestAChildCarriedByItsParentGrowingIsSaidSo(t *testing.T) {
	arm := vmcCmpTestPart("Arm_Body", [3]float64{3.2, 0, 1.6}, [3]float64{1.8, 0.3, 0.4})
	bucket := vmcCmpTestPart("Bucket", [3]float64{4.2, 0, 0.8}, [3]float64{0.8, 1, 0.7})
	bucket.Parent = "Arm_Body"
	prev := VMCFacts{Version: 1, Kind: "blend", Units: "m", Parts: []VMCPart{arm, bucket}}
	longer := arm
	longer.Box[1][0] += 0.4
	longer.Dims[0] += 0.4
	longer.Geo = "g-Arm_Body-longer"
	for _, c := range []struct {
		by   float64
		want string
	}{
		{0.4, "Bucket moved: moved 0.40 m along +X as Arm_Body grew [with Arm_Body]"},
		{0.9, "Bucket moved: moved 0.90 m along +X"},
	} {
		cur := VMCFacts{Version: 1, Kind: "blend", Units: "m", Parts: []VMCPart{longer, vmcCmpMovedBy(bucket, [3]float64{c.by, 0, 0})}}
		changes, _, _ := vmcCompare(prev, cur, "", "", VMCRig{Kind: "blend"}, "")
		var lines []string
		for _, ch := range changes {
			l := ch.Part + " " + ch.Kind + ": " + ch.Words
			if ch.Followed != "" {
				l += " [with " + ch.Followed + "]"
			}
			lines = append(lines, l)
		}
		if !slices.Contains(lines, c.want) {
			t.Errorf("the bucket moved %.1f m with the arm 0.4 m longer: %q", c.by, lines)
		}
	}
}

// A page's landmark pushed down inside its section by what grew above it there (words, not a landmark) is said
// to have moved as the section grew, not as a move of its own.
func TestAPageLandmarkPushedInsideItsSectionIsSaidSo(t *testing.T) {
	changes, _, _ := vmcCompare(stAboutPage(72, "#ff8800"), stAboutPage(96, "#ff8800"), "", "", VMCRig{Kind: "page"}, "")
	i := slices.IndexFunc(changes, func(c VMCChange) bool { return c.Part == "section#about > a.cta" })
	if i < 0 || changes[i].Words != "moved 24 px down as section#about grew" || changes[i].Followed != "section#about" {
		t.Errorf("the button's change: %s", vmcCmpWordsOf(changes))
	}
	// Its own room below it changed too: not pushed.
	cur := stEdit(stAboutPage(96, "#ff8800"), "section#about > a.cta", stShift([3]float64{0, 10, 0}))
	changes, _, _ = vmcCompare(stAboutPage(72, "#ff8800"), cur, "", "", VMCRig{Kind: "page"}, "")
	if i := slices.IndexFunc(changes, func(c VMCChange) bool { return c.Part == "section#about > a.cta" }); i < 0 || changes[i].Followed != "" {
		t.Errorf("a move of its own: %s", vmcCmpWordsOf(changes))
	}
}

// A card added at the front of a grid moves every card after it to the next cell, and one taken out moves
// them back a cell: their moves go with the card that came or went, so a card settled where it was isn't
// broken by it, while its own colours and words still count.
func TestAPageLandmarkMovedByOneAddedOrRemovedBeforeItGoesWithIt(t *testing.T) {
	grid := "section#features > div"
	card := func(name string, x, y float64) VMCPart {
		return vmcCmpTestLandmark(grid+" > article("+name+")", "article", x, y, 300, 200)
	}
	page := func(cards ...VMCPart) VMCFacts {
		return VMCFacts{Kind: "page", Units: "px", Views: map[string]VMCViewFacts{}, Parts: append([]VMCPart{
			vmcCmpTestLandmark("section#features", "section", 0, 0, 1440, 700),
			vmcCmpTestLandmark(grid, "div", 100, 50, 1240, 600),
		}, cards...)}
	}
	prev := page(card("Fast", 100, 50), card("Safe", 420, 50), card("Cheap", 740, 50), card("Green", 100, 300))
	cur := page(card("New", 100, 50), card("Fast", 420, 50), card("Safe", 740, 50), card("Cheap", 100, 300), card("Green", 420, 300))
	cur.Parts[4].Color = "#ff0000" // Safe repainted too: that's its own
	changes, _, _ := vmcCompare(prev, cur, "", "", VMCRig{Kind: "page"}, "")
	a := grid + " > article("
	want := strings.Join([]string{
		a + "New) added: added at 100, 50 px, 300 × 200 px",
		a + "Fast) moved: moved 320 px right as " + a + "New) came in before it [with " + a + "New)]",
		a + "Safe) moved: moved 320 px right as " + a + "New) came in before it [with " + a + "New)]",
		a + "Safe) restyled: restyled: colour none to #ff0000",
		a + "Cheap) moved: moved 250 px down and 640 px left as " + a + "New) came in before it [with " + a + "New)]",
		a + "Green) moved: moved 320 px right as " + a + "New) came in before it [with " + a + "New)]",
	}, "\n")
	if got := vmcCmpWordsOf(changes); got != want {
		t.Errorf("a card added at the front:\n%s\nwant\n%s", got, want)
	}

	// The card Fast settled where it was: the card added before it moved it, which breaks nothing; Safe's new
	// colour does.
	fast, safe := prev.Parts[2], prev.Parts[3]
	s := VMCSettledFile{Settled: []VMCSettled{
		{Part: fast.Name, Since: 1, Request: "the first card is right", Settled: fast, By: "hand", State: "holds"},
		{Part: safe.Name, Since: 1, Request: "the second card is right", Settled: safe, By: "hand", State: "holds"},
	}, Prev: &prev}
	round := VMCRound{N: 2, Base: 1, Asked: VMCAsked{Words: "add a card at the front"}, Changes: changes}
	vmcSettleRound(&s, &round, cur)
	var broken []string
	for _, b := range round.Broken {
		broken = append(broken, b.Part)
	}
	if strings.Join(broken, ",") != safe.Name {
		t.Errorf("broken: %v, want only %s (its colour)", broken, safe.Name)
	}

	// A card taken out: those after it move back into its place.
	cur = page(card("Safe", 100, 50), card("Cheap", 420, 50), card("Green", 740, 50))
	changes, _, _ = vmcCompare(prev, cur, "", "", VMCRig{Kind: "page"}, "")
	want = strings.Join([]string{
		a + "Safe) moved: moved 320 px left into the place " + a + "Fast) left [with " + a + "Fast)]",
		a + "Cheap) moved: moved 320 px left into the place " + a + "Fast) left [with " + a + "Fast)]",
		a + "Green) moved: moved 250 px up and 640 px right into the place " + a + "Fast) left [with " + a + "Fast)]",
		a + "Fast) removed: removed",
	}, "\n")
	if got := vmcCmpWordsOf(changes); got != want {
		t.Errorf("a card taken out:\n%s\nwant\n%s", got, want)
	}
}
