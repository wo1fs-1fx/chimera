package main

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestVMCBriefPicturesStayOnTheGrid(t *testing.T) {
	for _, v := range [][2]int{{960, 600}, {1024, 640}, {1440, 900}, {390, 844}, {1440, 4000}, {100, 80}, {4000, 30}} {
		for _, maxW := range []int{1024, 768, 512, 352} {
			sw, sh, cw, ch := vmcShotSize(v[0], v[1], maxW)
			if cw%32 != 0 || ch%32 != 0 || cw > 1024 || ch > 1024 || cw > max(maxW, 32) {
				t.Errorf("%v at most %d wide: canvas %d × %d", v, maxW, cw, ch)
			}
			if sw > cw || sh > ch || sw > v[0] || sh > v[1] {
				t.Errorf("%v at most %d wide: the picture %d × %d in %d × %d, enlarged or spilling", v, maxW, sw, sh, cw, ch)
			}
			if r := float64(sw) / float64(sh) / (float64(v[0]) / float64(v[1])); sw > 4 && sh > 4 && (r < 0.9 || r > 1.1) {
				t.Errorf("%v became %d × %d: stretched", v, sw, sh)
			}
		}
	}
	for _, n := range []int{1, 2, 3} {
		for _, crop := range [][2]int{{96, 96}, {400, 120}, {120, 400}, {900, 700}} {
			for _, maxW := range []int{1024, 512} {
				pw, ph, w, h := vmcCardLayout(n, crop[0], crop[1], maxW)
				if pw%32 != 0 || ph%32 != 0 || w%32 != 0 || h%32 != 0 || w > maxW || h > 1024 {
					t.Errorf("a card of %d panels of %v at most %d wide: %d × %d panels, %d × %d", n, crop, maxW, pw, ph, w, h)
				}
			}
		}
	}
	if vmcPictureTokens("qwen", 1024, 640) != 642 || vmcPictureTokens("claude", 1024, 640) != 874 {
		t.Errorf("1,024 × 640 takes %d (qwen) and %d (claude) tokens", vmcPictureTokens("qwen", 1024, 640), vmcPictureTokens("claude", 1024, 640))
	}
}

// vmcRedAt says whether a pixel is the boxes' red.
func vmcRedAt(img *image.RGBA, x, y int) bool { return img.RGBAAt(x, y) == vmcBoxRed }

func TestTheVMCBoxesAreNamedBesideThem(t *testing.T) {
	pic := image.NewRGBA(image.Rect(0, 0, 1024, 640))
	vmcFill(pic, pic.Bounds(), vmcMidGrey)
	regions := []VMCRegion{
		{Box: [4]int{100, 300, 120, 80}, Parts: []string{"Bucket", "Arm_Body", "Bucket_Teeth"}, Pixels: 9000},
		{Box: [4]int{600, 100, 200, 60}, Parts: []string{"Cab_Window_L"}, Pixels: 12000},
		{Box: [4]int{0, 0, 90, 50}, Parts: []string{"Beacon"}, Pixels: 900},                         // in the corner the round's label would take
		{Box: [4]int{900, 600, 124, 40}, Parts: []string{"Track_R"}, Pixels: 2000},                  // at the bottom right edge
		{Box: [4]int{400, 400, 60, 60}, Parts: []string{"Boom_Body", "Cab_Window_L"}, Pixels: 3000}, // a name already shown
		// Two boxes one over the other: the lower one's plate mustn't cover the upper box.
		{Box: [4]int{600, 380, 160, 40}, Parts: []string{"Stick"}, Pixels: 2600},
		{Box: [4]int{600, 440, 160, 60}, Parts: []string{"Stick_Ram"}, Pixels: 2500},
	}
	img, plates := vmcDrawNow(pic, regions, nil, "ROUND 12 BEST", 1024)
	if img.Bounds() != pic.Bounds() {
		t.Fatalf("a 1,024 × 640 view gave %v", img.Bounds())
	}
	byText := map[string]vmcPlate{}
	for _, p := range plates {
		byText[p.Text] = p
	}
	for _, want := range []struct {
		text string
		box  image.Rectangle
	}{
		{"Bucket, Arm_Body +1", image.Rect(100, 300, 220, 380)},
		{"Cab_Window_L", image.Rect(600, 100, 800, 160)},
		{"Beacon", image.Rect(0, 0, 90, 50)},
		{"Track_R", image.Rect(900, 600, 1024, 640)},
		{"Boom_Body", image.Rect(400, 400, 460, 460)},
	} {
		p, ok := byText[want.text]
		if !ok {
			t.Errorf("no plate says %q: %+v", want.text, plates)
			continue
		}
		// Beside its box: touching the box grown by a few pixels, and not over it.
		near := want.box.Inset(-(vmcBoxLine + 4))
		if !p.Rect.Overlaps(near) {
			t.Errorf("%q is at %v, not beside its box %v", want.text, p.Rect, want.box)
		}
		if p.Rect.Overlaps(want.box.Inset(4)) && want.box.Dx() > 100 {
			t.Errorf("%q at %v covers its box %v", want.text, p.Rect, want.box)
		}
		if !p.Rect.In(img.Bounds()) {
			t.Errorf("%q at %v is off the picture", want.text, p.Rect)
		}
		// The box is drawn in red, just outside it.
		if !vmcRedAt(img, want.box.Min.X+want.box.Dx()/2, max(0, want.box.Min.Y-1)) && want.box.Min.Y > 0 {
			t.Errorf("%q's box isn't red at its top", want.text)
		}
	}
	for i, a := range plates {
		for _, b := range plates[i+1:] {
			if a.Rect.Overlaps(b.Rect) {
				t.Errorf("%q and %q overlap", a.Text, b.Text)
			}
		}
		// Nor does a plate cover another box.
		for _, rg := range regions {
			box := image.Rect(rg.Box[0], rg.Box[1], rg.Box[0]+rg.Box[2], rg.Box[1]+rg.Box[3])
			if a.Kind == "region" && box.Inset(-vmcBoxLine) != a.Anchor && a.Rect.Overlaps(box) {
				t.Errorf("%q at %v covers the box %v", a.Text, a.Rect, box)
			}
		}
	}
	if r := byText["ROUND 12 BEST"].Rect; r.Overlaps(image.Rect(0, 0, 90, 50).Inset(-2)) || r.Empty() {
		t.Errorf("the round's label at %v covers the box in the corner", r)
	}
	// At half the width, the boxes move with the picture and keep their names.
	small, plates := vmcDrawNow(pic, regions[:1], nil, "", 512)
	if small.Bounds().Dx() != 512 || len(plates) != 1 || !plates[0].Rect.Overlaps(image.Rect(50, 150, 110, 190).Inset(-6)) {
		t.Errorf("at 512 px: %v %+v", small.Bounds(), plates)
	}
	if !vmcRedAt(small, 80, 149) {
		t.Error("at 512 px the box isn't where its region went")
	}
}

func TestABrokenVMCPartIsTracedInMagentaFromItsIDs(t *testing.T) {
	// An L-shaped part in an ids pass, among others.
	ids := image.NewNRGBA(image.Rect(0, 0, 1440, 900))
	for i := 3; i < len(ids.Pix); i += 4 {
		ids.Pix[i] = 255
	}
	part := color.NRGBA{168, 40, 232, 255}
	other := color.NRGBA{168, 40, 240, 255} // two levels off in blue would be the part; eight isn't
	fill := func(r image.Rectangle, c color.NRGBA) {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				ids.SetNRGBA(x, y, c)
			}
		}
	}
	fill(image.Rect(400, 200, 500, 600), part)
	fill(image.Rect(500, 500, 800, 600), part)
	fill(image.Rect(900, 200, 1000, 300), other)
	ids.SetNRGBA(600, 300, color.NRGBA{170, 42, 230, 255}) // within 3 a channel: the part's
	m := vmcIDMask(ids, "#a828e8")
	if m.n != 100*400+300*100+1 || m.bounds != image.Rect(400, 200, 800, 600) {
		t.Fatalf("the mask has %d pixels in %v", m.n, m.bounds)
	}
	pic := image.NewRGBA(image.Rect(0, 0, 1440, 900))
	vmcFill(pic, pic.Bounds(), vmcMidGrey)
	img, plates := vmcDrawNow(pic, nil, []vmcMark{{Name: "Bucket", Mask: m, Box: m.bounds}}, "ROUND 3", 1024)
	if img.Bounds() != image.Rect(0, 0, 1024, 640) {
		t.Fatalf("1,440 × 900 gave %v", img.Bounds())
	}
	s := 1024.0 / 1440
	at := func(x, y int) color.RGBA { return img.RGBAAt(int(float64(x)*s), int(float64(y)*s)) }
	for _, edge := range [][2]int{{400, 400}, {450, 200}, {499, 300}, {650, 500}, {650, 599}, {799, 550}} {
		if c := at(edge[0], edge[1]); c != vmcMagenta {
			t.Errorf("the part's edge at %v is %v, not magenta", edge, c)
		}
	}
	for _, in := range [][2]int{{450, 400}, {650, 550}, {700, 300}, {950, 250}, {300, 100}} {
		if c := at(in[0], in[1]); c == vmcMagenta {
			t.Errorf("%v isn't the part's edge but is magenta", in)
		}
	}
	found := false
	for _, p := range plates {
		if p.Text == "Bucket" && p.Kind == "broken" {
			found = true
			if !p.Rect.Overlaps(image.Rect(int(400*s), int(200*s), int(800*s)+1, int(600*s)+1).Inset(-8)) {
				t.Errorf("Bucket's plate at %v isn't beside it", p.Rect)
			}
			if img.RGBAAt(p.Rect.Min.X+1, p.Rect.Min.Y+1) != vmcPlateMag {
				t.Error("Bucket's plate isn't magenta")
			}
		}
	}
	if !found {
		t.Errorf("no magenta plate names the part: %+v", plates)
	}
	// A page's landmark has no ids pass: its box is framed in magenta instead.
	img, _ = vmcDrawNow(pic, nil, []vmcMark{{Name: "main > h1", Box: image.Rect(100, 100, 500, 160)}}, "", 1440)
	if c := at(300, 98); c != vmcMagenta {
		t.Errorf("a landmark's box isn't framed in magenta: %v", c)
	}
}

func TestTheVMCFilmstripKeepsTheRoundsThatMatter(t *testing.T) {
	var rounds []VMCRound
	for n := 0; n < 40; n++ {
		r := VMCRound{N: n}
		switch n {
		case 5, 31:
			r.Settled = []string{"Boom_Body"}
		case 12:
			r.Broken = []VMCBroken{{Part: "Bucket"}}
		case 20:
			r.Asked.Markup = []string{"markup/three-quarter.png"}
		}
		rounds = append(rounds, r)
	}
	pick := vmcFilmKeyframes(rounds, 17, 16)
	if len(pick) != 16 || !slices.IsSorted(pick) {
		t.Fatalf("40 rounds keep %v", pick)
	}
	for _, must := range []int{0, 39, 17, 5, 31, 12, 20} {
		if !slices.Contains(pick, must) {
			t.Errorf("round %d isn't kept: %v", must, pick)
		}
	}
	// The rest fill evenly: no stretch of the history left out much longer than an even share.
	for i := 1; i < len(pick); i++ {
		if gap := pick[i] - pick[i-1]; gap > 6 {
			t.Errorf("rounds %d to %d left out: %v", pick[i-1]+1, pick[i]-1, pick)
		}
	}
	if got := vmcFilmKeyframes(rounds[:9], -1, 16); len(got) != 9 {
		t.Errorf("9 rounds keep %v", got)
	}
	// More rounds that matter than tiles: the newest of each kind, round 0 and the last first.
	var many []VMCRound
	for n := 0; n < 60; n++ {
		many = append(many, VMCRound{N: n, Settled: []string{"P"}})
	}
	pick = vmcFilmKeyframes(many, -1, 16)
	if len(pick) != 16 || pick[0] != 0 || pick[15] != 59 || !slices.Contains(pick, 58) {
		t.Errorf("60 rounds that each settled something keep %v", pick)
	}
}

func TestTheVMCFilmstripMarksItsRounds(t *testing.T) {
	m := vmcToyMachine()
	rounds := []vmcToyRound{
		{},
		{Round: VMCRound{Settled: []string{"Cab"}, Score: map[string]float64{"three-quarter": 0.5}}},
		{Parts: vmcToyMove(m, "Cab", image.Rect(500, 200, 680, 360)), Round: VMCRound{Rejected: true, Score: map[string]float64{"three-quarter": 0.4}}},
		{Round: VMCRound{Broken: []VMCBroken{{Part: "Cab", Since: 1}}, Score: map[string]float64{"three-quarter": 0.9}}},
	}
	l := vmcToyLedger(t, 960, 600, rounds, nil, nil)
	all, err := l.AllRounds()
	if err != nil {
		t.Fatal(err)
	}
	best, _ := vmcBriefBest(all)
	img := l.vmcFilmstrip(all, best)
	tw, th := vmcFilmTile, 160
	if img.Bounds().Dx() != 2*8+4*tw+3*8 || img.Bounds().Dy() != 2*8+th {
		t.Fatalf("4 rounds' filmstrip is %v", img.Bounds())
	}
	tile := func(k int) image.Rectangle { x := 8 + k*(tw+8); return image.Rect(x, 8, x+tw, 8+th) }
	if c := img.RGBAAt(tile(1).Min.X+tw/2, tile(1).Max.Y-2); c != vmcGreen {
		t.Errorf("round 1 settled something, its bar is %v", c)
	}
	if c := img.RGBAAt(tile(3).Min.X+tw/2, tile(3).Max.Y-2); c != vmcMagenta {
		t.Errorf("round 3 broke something, its bar is %v", c)
	}
	if c := img.RGBAAt(tile(0).Min.X+tw/2, tile(0).Max.Y-2); c == vmcGreen || c == vmcMagenta {
		t.Errorf("round 0 has a bar: %v", c)
	}
	if c := img.RGBAAt(tile(2).Min.X+tw/2, tile(2).Min.Y+th/2); c != vmcUndone {
		t.Errorf("round 2 wasn't kept, its middle is %v, not crossed out", c)
	}
	// Round 3 scores highest but broke a settlement, so it's no state to go back to: round 1 is the best (the
	// ratchet's own rule, vmcBestRound).
	if c := img.RGBAAt(tile(1).Min.X-1, tile(1).Min.Y+th/2); c != vmcGold {
		t.Errorf("round 1 is the best, its frame is %v", c)
	}
	if c := img.RGBAAt(tile(3).Min.X-1, tile(3).Min.Y+th/2); c == vmcGold {
		t.Errorf("round 3 broke a settlement, yet it's framed as the best")
	}
	if !strings.HasSuffix(vmcShortScore(0.9), ".90") || vmcShortScore(1) != "1.00" {
		t.Errorf("scores read %q and %q", vmcShortScore(0.9), vmcShortScore(1))
	}
}

func TestVMCShowDrawsARoundAndTwoRounds(t *testing.T) {
	m := vmcToyMachine()
	moved := vmcToyMove(m, "Cab", image.Rect(500, 200, 680, 360))
	rounds := []vmcToyRound{
		{},
		{Parts: moved, Round: VMCRound{Asked: VMCAsked{Words: "move the cab forward"},
			Changes: []VMCChange{{Part: "Cab", Kind: "moved", Words: "moved 0.60 m along -X", Asked: true}},
			Regions: map[string][]VMCRegion{"three-quarter": {vmcToyRegion(image.Rect(500, 200, 740, 360), image.Rect(500, 200, 740, 360), "Cab")}}}},
		{Round: VMCRound{Asked: VMCAsked{Words: "nothing"}}},
	}
	l := vmcToyLedger(t, 960, 600, rounds, nil, nil)
	// What changed, as the comparison would draw it.
	if err := vmcWritePNG(filepath.Join(l.ChangesDir(1), "three-quarter.png"), vmcOverGrey(vmcMustPNG(t, l.ViewPath(1, "three-quarter", "clay")))); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "sheet.png")
	if err := vmcShow(l, 1, -1, -1, out); err != nil {
		t.Fatal(err)
	}
	sheet := vmcMustPNG(t, out)
	// Two views, three passes and what changed: rows of four tiles, then the filmstrip.
	if sheet.Rect.Dx() < 4*vmcShowTile || sheet.Rect.Dy() < 2*250+vmcFilmTile/2 {
		t.Errorf("round 1's sheet is %v", sheet.Rect)
	}
	if err := vmcShow(l, -1, -1, -1, out); err != nil {
		t.Errorf("the last round: %v", err)
	}
	if err := vmcShow(l, 7, -1, -1, out); err == nil || !strings.Contains(err.Error(), "there's no round 7 (rounds 0 to 2)") {
		t.Errorf("a round that isn't there: %v", err)
	}

	// Two rounds: 0 and 2 weren't compared with each other, so they're compared now.
	old := vmcShowCompare
	t.Cleanup(func() { vmcShowCompare = old })
	var asked [2]string
	vmcShowCompare = func(prev, cur VMCFacts, prevViews, curViews string, rig VMCRig, changesDir string) ([]VMCChange, map[string][]VMCRegion, error) {
		asked = [2]string{prevViews, curViews}
		return []VMCChange{{Part: "Cab", Kind: "moved", Words: "moved 0.60 m along -X"}},
			map[string][]VMCRegion{"three-quarter": {{Box: [4]int{500, 200, 240, 160}, Parts: []string{"Cab"}, Pixels: 9000}}}, nil
	}
	pair := filepath.Join(t.TempDir(), "pair.png")
	if err := vmcShow(l, -1, 0, 2, pair); err != nil {
		t.Fatal(err)
	}
	if asked != [2]string{l.ViewsDir(0), l.ViewsDir(2)} {
		t.Errorf("rounds 0 and 2 were compared as %v", asked)
	}
	two := vmcMustPNG(t, pair)
	if two.Rect.Dx() < 2*vmcShowTile {
		t.Errorf("two rounds side by side: %v", two.Rect)
	}
	// Round 2's tile has the box: red where the cab's region is (tiles are 400 px, the view 960).
	s := float64(vmcShowTile) / 960
	x0 := 16 + vmcShowTile + 12
	found := false
	for y := 0; y < two.Rect.Dy() && !found; y++ {
		c := two.NRGBAAt(x0+int(620*s), y)
		found = c.R == vmcBoxRed.R && c.G == vmcBoxRed.G && c.B == vmcBoxRed.B
	}
	if !found {
		t.Error("the second round's tile has no red box")
	}
	// Rounds compared when they were made use the record: no comparing again.
	asked = [2]string{}
	if err := vmcShow(l, -1, 0, 1, pair); err != nil || asked != [2]string{} {
		t.Errorf("rounds 0 and 1 were compared again (%v, %v)", asked, err)
	}
	if err := vmcShow(l, -1, 0, 9, pair); err == nil {
		t.Error("comparing with a round that isn't there was taken")
	}
}

func TestAVMCShowThroughTheCommand(t *testing.T) {
	proj := vmcTestProject(t)
	vmcTestInit(t, proj)
	vmcRepaint(t, proj, vmcBlue, 300)
	if code, _, errOut := runVMC(t, "snap", proj); code != 0 {
		t.Fatalf("snap: %s", errOut)
	}
	out := filepath.Join(t.TempDir(), "show.png")
	code, said, errOut := runVMC(t, "show", proj, "--out", out)
	if code != 0 || !strings.Contains(said, "Wrote "+out) {
		t.Fatalf("show: %d %q %q", code, said, errOut)
	}
	if img := vmcMustPNG(t, out); img.Rect.Dx() < vmcShowTile {
		t.Errorf("show wrote %v", img.Rect)
	}
	code, _, errOut = runVMC(t, "show", proj, "--compare", "0", "1", "--out", out)
	if code != 0 {
		t.Errorf("show --compare 0 1: %d %s", code, errOut)
	}
	code, _, errOut = runVMC(t, "show", proj, "--round", "5", "--out", out)
	if code != 1 || !strings.Contains(errOut, "no round 5") {
		t.Errorf("show --round 5: %d %s", code, errOut)
	}
	if _, err := os.Stat(out); err != nil {
		t.Error(err)
	}
}

func TestAVMCBoxIsNamedFirstByThePartThatChanged(t *testing.T) {
	// The cab moved and uncovered the boom behind it: more of the boom is under the box, but the cab
	// is what changed.
	regions := []VMCRegion{{Box: [4]int{490, 220, 70, 200}, Parts: []string{"Boom", "Boom_Ram", "Cab"}, Pixels: 5000}}
	changes := []VMCChange{{Part: "Cab", Kind: "moved", Words: "moved 0.30 m along +X"}}
	pic := image.NewRGBA(image.Rect(0, 0, 1024, 640))
	vmcFill(pic, pic.Bounds(), vmcMidGrey)
	// Its two edges are both the cab's: both say so.
	// A speck of it between them is boxed but not named a third time.
	regions = append(regions, VMCRegion{Box: [4]int{650, 220, 70, 200}, Parts: []string{"Cab", "Engine_House"}, Pixels: 6000},
		VMCRegion{Box: [4]int{604, 354, 10, 5}, Parts: []string{"Cab"}, Pixels: 50})
	_, plates := vmcDrawNow(pic, vmcChangedNames(regions, changes), nil, "", 1024)
	if len(plates) != 2 || plates[0].Text != "Cab" || plates[1].Text != "Cab" {
		t.Errorf("the boxes are named %+v", plates)
	}
	if regions[0].Parts[0] != "Boom" || len(regions[0].Parts) != 3 {
		t.Error("vmcChangedNames changed the round's own regions")
	}
	// No part under a box changed (a picture, a shadow): its parts name it, biggest first.
	_, plates = vmcDrawNow(pic, vmcChangedNames(regions[:1], nil), nil, "", 1024)
	if len(plates) != 1 || plates[0].Text != "Boom, Boom_Ram +1" {
		t.Errorf("unchanged parts' box is named %+v", plates)
	}
}

// brief-2 boxes what changed: the part asked about named first in a box it shares (the boom asked about, the
// arm moved with it, the grapple only went along), boxes that near each other as one, and not what would
// mislead: on a Blender subject a box whose parts didn't change (a neighbour's change shaded them), on a page
// a box of landmarks that were only pushed along by another's change.
func TestBriefTwoBoxesWhatChangedNotWhatItPushedOrShaded(t *testing.T) {
	changes := []VMCChange{
		{Part: "Arm_Body", Kind: "moved", Words: "moved 0.30 m along +X"},
		{Part: "Grapple", Kind: "moved", Words: "moved with Arm_Body", Followed: "Arm_Body"},
		{Part: "Boom_Body", Kind: "resized", Words: "X size 1.34 to 1.04 m", Asked: true},
	}
	named := vmcChangedNames([]VMCRegion{{Box: [4]int{10, 10, 100, 80}, Parts: []string{"Grapple", "Arm_Body", "Crane_Column", "Boom_Body"}, Pixels: 900}}, changes)
	if got := named[0].Parts; !reflect.DeepEqual(got, []string{"Boom_Body", "Arm_Body", "Grapple"}) {
		t.Errorf("the box is named %q", got)
	}

	// Two boxes 6 pixels apart are one; one 40 pixels off stays its own.
	joined := vmcJoinNearBoxes([]VMCRegion{
		{Box: [4]int{10, 10, 20, 20}, Parts: []string{"A"}, Pixels: 300},
		{Box: [4]int{36, 12, 20, 20}, Parts: []string{"B", "A"}, Pixels: 200},
		{Box: [4]int{100, 10, 20, 20}, Parts: []string{"C"}, Pixels: 100},
	}, vmcBoxJoinGap)
	want := []VMCRegion{{Box: [4]int{10, 10, 46, 22}, Parts: []string{"A", "B"}, Pixels: 500}, {Box: [4]int{100, 10, 20, 20}, Parts: []string{"C"}, Pixels: 100}}
	if !reflect.DeepEqual(joined, want) {
		t.Errorf("near boxes joined as %+v, want %+v", joined, want)
	}

	// A machine: the frame's face shaded by the hood isn't boxed; the hood is; a box with no names stays.
	machine := []VMCRegion{{Parts: []string{"Frame"}}, {Parts: []string{"Hood", "Frame"}}, {Parts: []string{}}}
	got := vmcBoxesWorthDrawing(machine, []VMCChange{{Part: "Hood", Kind: "resized"}}, "m")
	if len(got) != 2 || got[0].Parts[0] != "Hood" || len(got[1].Parts) != 0 {
		t.Errorf("a machine's boxes: %+v", got)
	}
	// A page: the heading moved and pushed the sections below it down. The sections' boxes go.
	page := []VMCRegion{{Parts: []string{"main > h1"}}, {Parts: []string{"section#features"}}, {Parts: []string{"section#features", "main > h1"}}}
	pageChanges := []VMCChange{
		{Part: "main > h1", Kind: "moved", Words: "moved 40 px down", Asked: true},
		{Part: "section#features", Kind: "moved", Words: "moved 40 px down as main grew", Followed: "main"},
	}
	got = vmcBoxesWorthDrawing(page, pageChanges, "px")
	if len(got) != 2 || got[0].Parts[0] != "main > h1" || got[1].Parts[1] != "main > h1" {
		t.Errorf("a page's boxes: %+v", got)
	}
	// On a plate a page's selector is cut between its steps.
	for in, want := range map[string]string{
		"main > section:nth-of-type(1) > h1":    "... > h1",
		"section#features > h2":                 "section#features > h2",
		"main > section#pricing > div > button": "... > div > button",
		"Boom_Body_With_A_Very_Long_Name_Here":  "Boom_Body_With_A_Very...",
	} {
		if got := vmcShortName(in, 24); got != want {
			t.Errorf("%q on a plate reads %q, want %q", in, got, want)
		}
	}
}
