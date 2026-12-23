package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// A made-up machine of plain shapes, so the brief's tests can write every round's pictures themselves:
// each part a rectangle with a grey in the clay pass and an exact colour in the ids pass.
type vmcToyPart struct {
	Name string
	R    image.Rectangle // in the view's pixels
	ID   color.NRGBA     // its ids colour, each channel a multiple of 8
	Grey uint8
}

type vmcToyRound struct {
	Parts  []vmcToyPart // the machine as this round has it (nil: as the round before)
	Round  VMCRound     // its record (N is set from its place)
	Markup *image.NRGBA // the person's markup over the main view, if any
}

func vmcToyMachine() []vmcToyPart {
	return []vmcToyPart{
		{"Track_L", image.Rect(120, 470, 470, 540), color.NRGBA{40, 40, 168, 255}, 150},
		{"Track_R", image.Rect(500, 470, 850, 540), color.NRGBA{40, 168, 40, 255}, 150},
		{"Body", image.Rect(200, 360, 780, 470), color.NRGBA{168, 40, 40, 255}, 170},
		{"Cab", image.Rect(560, 200, 740, 360), color.NRGBA{232, 168, 40, 255}, 185},
		{"Cab_Window_L", image.Rect(580, 220, 640, 290), color.NRGBA{40, 104, 232, 255}, 120},
		{"Cab_Window_R", image.Rect(660, 220, 720, 290), color.NRGBA{104, 40, 232, 255}, 120},
		{"Counterweight", image.Rect(740, 300, 840, 440), color.NRGBA{104, 104, 232, 255}, 140},
		{"Boom_Body", image.Rect(260, 140, 560, 220), color.NRGBA{40, 232, 168, 255}, 175},
		{"Arm_Body", image.Rect(180, 140, 260, 330), color.NRGBA{232, 40, 232, 255}, 165},
		{"Bucket", image.Rect(120, 300, 230, 400), color.NRGBA{168, 168, 40, 255}, 155},
	}
}

// vmcToyMove is parts with one part's rectangle changed.
func vmcToyMove(parts []vmcToyPart, name string, r image.Rectangle) []vmcToyPart {
	out := slices.Clone(parts)
	for i := range out {
		if out[i].Name == name {
			out[i].R = r
		}
	}
	return out
}

func vmcToyHex(c color.NRGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// vmcToyPNG writes a made-up picture quickly (made-up rounds need no synced writes).
func vmcToyPNG(t *testing.T, p string, img image.Image) {
	t.Helper()
	var b bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// vmcToyPictures are a round's clay (see-through background, each part its grey with a dark rim), parts
// (each part a colour) and ids (exact colours on black) passes.
func vmcToyPictures(parts []vmcToyPart, w, h int) (clay, colours *image.NRGBA, ids *image.RGBA) {
	clay = image.NewNRGBA(image.Rect(0, 0, w, h))
	colours = image.NewNRGBA(image.Rect(0, 0, w, h))
	ids = image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 3; i < len(ids.Pix); i += 4 {
		ids.Pix[i] = 255
	}
	for _, p := range parts {
		r := p.R.Intersect(clay.Rect)
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				g := p.Grey
				if x-r.Min.X < 2 || r.Max.X-x <= 2 || y-r.Min.Y < 2 || r.Max.Y-y <= 2 {
					g = 40
				}
				clay.SetNRGBA(x, y, color.NRGBA{g, g, g, 255})
				colours.SetNRGBA(x, y, color.NRGBA{p.ID.R / 2, p.ID.G / 2, p.ID.B / 2, 255})
				ids.SetRGBA(x, y, color.RGBA{p.ID.R, p.ID.G, p.ID.B, 255})
			}
		}
	}
	return clay, colours, ids
}

// vmcToyLedger writes a visual memory of the toy machine as Snap leaves one: vmc.json, settled.json and
// each round's views (three-quarter and blender-front, w × h), facts and entry. edit may change the rig
// before it's written.
func vmcToyLedger(t *testing.T, w, h int, rounds []vmcToyRound, settled []VMCSettled, edit func(*VMCRig)) *VMCLedger {
	t.Helper()
	proj := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj, "toy.blend"), []byte("toy"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(proj, ".vmc")
	made := time.Date(2026, 12, 14, 22, 0, 0, 0, time.UTC)
	rig := VMCRig{Version: 1, Kind: "blend", Subject: "toy.blend", Main: "three-quarter", Size: 1024,
		Passes: []string{"clay", "ids", "parts"}, Made: made,
		Views: []VMCView{{Name: "three-quarter", Kind: "persp", Width: w, Height: h}, {Name: "blender-front", Kind: "ortho", Width: w, Height: h}}}
	if edit != nil {
		edit(&rig)
	}
	if err := vmcWriteJSON(filepath.Join(dir, "vmc.json"), rig); err != nil {
		t.Fatal(err)
	}
	l := &VMCLedger{Project: proj, Dir: dir, Rig: rig}
	parts := vmcToyMachine()
	for n, tr := range rounds {
		if tr.Parts != nil {
			parts = tr.Parts
		}
		clay, colours, ids := vmcToyPictures(parts, w, h)
		facts := VMCFacts{Version: 1, Kind: "blend", Units: "m", Views: map[string]VMCViewFacts{}}
		vf := VMCViewFacts{IDs: map[string]string{}, Pixels: map[string]int{}}
		idsN := vmcNRGBA(ids)
		for _, p := range parts {
			facts.Parts = append(facts.Parts, VMCPart{Name: p.Name, Type: "MESH", Render: true,
				Box: [2][3]float64{{float64(p.R.Min.X) / 100, 0, float64(h-p.R.Max.Y) / 100}, {float64(p.R.Max.X) / 100, 1, float64(h-p.R.Min.Y) / 100}}})
			vf.IDs[p.Name] = vmcToyHex(p.ID)
			vf.Pixels[p.Name] = vmcIDMask(idsN, vmcToyHex(p.ID)).n
		}
		for _, v := range rig.Views {
			facts.Views[v.Name] = vf
			for pass, img := range map[string]image.Image{"clay": clay, "parts": colours, "ids": ids, "look": colours} {
				if slices.Contains(rig.Passes, pass) {
					vmcToyPNG(t, l.ViewPath(n, v.Name, pass), img)
				}
			}
		}
		if err := vmcWriteJSON(l.FactsPath(n), facts); err != nil {
			t.Fatal(err)
		}
		r := tr.Round
		r.N = n
		if n == 0 {
			r.Base = -1
		} else if r.Base == 0 && n > 1 {
			r.Base = n - 1
			for k := n - 1; k > 0 && rounds[k].Round.Rejected; k-- {
				r.Base = k - 1
			}
		}
		r.At = made.Add(time.Duration(n) * time.Hour)
		if r.StateSum == "" {
			r.StateSum = fmt.Sprintf("sum-%d", n)
		}
		if tr.Markup != nil {
			if err := vmcWritePNG(l.MarkupPath(n, rig.Main), tr.Markup); err != nil {
				t.Fatal(err)
			}
			r.Asked.Markup = append(r.Asked.Markup, "markup/"+rig.Main+".png")
		}
		if err := l.SaveRound(r); err != nil {
			t.Fatal(err)
		}
	}
	l.Settled = VMCSettledFile{Settled: settled, Round: len(rounds) - 1}
	if err := l.SaveSettled(); err != nil {
		t.Fatal(err)
	}
	o, err := OpenVMC(proj, "")
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// vmcToyRegion is the region a part's change leaves in the clay: where it was and where it is.
func vmcToyRegion(was, now image.Rectangle, parts ...string) VMCRegion {
	u := was.Union(now)
	return VMCRegion{Box: [4]int{u.Min.X, u.Min.Y, u.Dx(), u.Dy()}, Parts: parts, Pixels: u.Dx() * u.Dy()}
}

// vmcLookAt copies a ledger's brief, its pictures, the filmstrip and ledger.md into $VMC_LOOK_DIR/<test>/<name>
// when it's set, for a person to look at.
func vmcLookAt(t *testing.T, l *VMCLedger, name string) {
	t.Helper()
	root := os.Getenv("VMC_LOOK_DIR")
	if root == "" {
		return
	}
	dst := filepath.Join(root, t.Name(), name)
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	ents, _ := os.ReadDir(l.Dir)
	for _, e := range ents {
		if n := e.Name(); strings.HasSuffix(n, ".png") || strings.HasSuffix(n, ".md") {
			if err := vmcCopyFile(filepath.Join(l.Dir, n), filepath.Join(dst, n)); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// vmcExcavatorStory is the plan's excavator at round 12: Boom_Body settled at round 4, Bucket at round 6
// (now turned unasked), Cab_Door_L at round 7, round 9 not kept, round 11 asked about the counterweight
// and nothing changed, round 12 asked for shorter cab windows.
func vmcExcavatorStory(t *testing.T, w, h int, edit func(*VMCRig)) (*VMCLedger, []vmcToyRound) {
	t.Helper()
	m := vmcToyMachine()
	bucketWas := image.Rect(120, 300, 230, 400)
	bucketTurned := image.Rect(110, 320, 240, 390)
	boomLong, boomShort := image.Rect(260, 140, 600, 220), image.Rect(260, 140, 560, 220)
	m0 := vmcToyMove(m, "Boom_Body", boomLong)
	rounds := []vmcToyRound{
		{Parts: m0},
		{Round: VMCRound{Asked: VMCAsked{Words: "make the tracks darker"}}},
		{Round: VMCRound{Asked: VMCAsked{Words: "the cab looks fine, carry on"}}},
		{Round: VMCRound{Asked: VMCAsked{Words: "add a counterweight"}}},
		{Parts: vmcToyMove(m0, "Boom_Body", boomShort), Round: VMCRound{
			Asked:   VMCAsked{Words: "the boom is too long", Parts: []string{"Boom_Body"}, By: "words"},
			Changes: []VMCChange{{Part: "Boom_Body", Kind: "resized", Words: "X size 3.40 to 3.00 m", Amount: 0.4, Asked: true}},
			Regions: map[string][]VMCRegion{"three-quarter": {vmcToyRegion(boomLong, boomShort, "Boom_Body")}}}},
		{Round: VMCRound{Asked: VMCAsked{Words: "now the cab"}, Settled: []string{"Boom_Body"}}},
		{Parts: vmcToyMove(m, "Bucket", bucketWas), Round: VMCRound{
			Asked:   VMCAsked{Words: "the teeth face the wrong way", Parts: []string{"Bucket"}, By: "words"},
			Changes: []VMCChange{{Part: "Bucket", Kind: "turned", Words: "turned 180° about Z", Amount: 180, Asked: true}},
			Regions: map[string][]VMCRegion{"three-quarter": {vmcToyRegion(bucketWas, bucketWas, "Bucket")}}}},
		{Round: VMCRound{Asked: VMCAsked{Words: "door's on the wrong side", Parts: []string{"Cab_Door_L"}}, Settled: []string{"Bucket"},
			Changes: []VMCChange{{Part: "Cab_Door_L", Kind: "moved", Words: "moved 1.20 m along +Y", Amount: 1.2, Asked: true}}}},
		{Round: VMCRound{Asked: VMCAsked{Words: "looks good"}, Settled: []string{"Cab_Door_L"}, Score: map[string]float64{"three-quarter": 0.93}}},
		{Round: VMCRound{Asked: VMCAsked{Words: "make the tracks narrower"}, Rejected: true, Score: map[string]float64{"three-quarter": 0.81},
			Changes: []VMCChange{{Part: "Track_L", Kind: "resized", Words: "Y size 0.60 to 0.40 m", Asked: true}, {Part: "Track_R", Kind: "resized", Words: "Y size 0.60 to 0.40 m", Asked: true}}}},
		{Round: VMCRound{Asked: VMCAsked{Words: "make the tracks narrower"}, Score: map[string]float64{"three-quarter": 0.9},
			Changes: []VMCChange{{Part: "Track_L", Kind: "resized", Words: "Y size 0.60 to 0.50 m", Asked: true}, {Part: "Track_R", Kind: "resized", Words: "Y size 0.60 to 0.50 m", Asked: true}}}},
		{Round: VMCRound{Asked: VMCAsked{Words: "the counterweight is too round", Parts: []string{"Counterweight"}}, Score: map[string]float64{"three-quarter": 0.9},
			StateSum: "sum-10"}},
	}
	cab := vmcToyMove(vmcToyMove(m, "Bucket", bucketTurned), "Cab_Window_L", image.Rect(580, 230, 640, 280))
	cab = vmcToyMove(cab, "Cab_Window_R", image.Rect(660, 230, 720, 280))
	rounds = append(rounds, vmcToyRound{Parts: cab, Round: VMCRound{
		Asked: VMCAsked{Words: "make the cab windows shorter", Parts: []string{"Cab_Window_L", "Cab_Window_R"}, By: "words"},
		Changes: []VMCChange{
			{Part: "Cab_Window_L", Kind: "resized", Words: "Z size 0.62 to 0.50 m", Amount: 0.12, Asked: true},
			{Part: "Cab_Window_R", Kind: "resized", Words: "Z size 0.62 to 0.50 m", Amount: 0.12, Asked: true},
			{Part: "Bucket", Kind: "turned", Words: "turned 180° about Z", Amount: 180, Settled: 6},
		},
		Regions: map[string][]VMCRegion{"three-quarter": {
			vmcToyRegion(image.Rect(580, 220, 720, 290), image.Rect(580, 230, 720, 280), "Cab_Window_L", "Cab_Window_R", "Cab"),
			vmcToyRegion(bucketWas, bucketTurned, "Bucket", "Body"),
		}},
		Claims: []VMCClaim{{Said: "moved the counterweight back", Part: "Counterweight", Done: false}, {Said: "made the windows shorter", Part: "Cab_Window_L", Done: true}},
		Open:   []string{"Counterweight: asked in round 11, not changed yet"},
		Broken: []VMCBroken{{Part: "Bucket", Since: 6, Request: "the teeth face the wrong way", Change: "turned 180° about Z", Back: false}},
		Score:  map[string]float64{"three-quarter": 0.91},
	}})
	settled := []VMCSettled{
		{Part: "Boom_Body", Since: 4, Request: "the boom is too long", By: "accepted", State: "holds"},
		{Part: "Bucket", Since: 6, Request: "the teeth face the wrong way", By: "accepted", State: "broken", BrokenIn: 12},
		{Part: "Cab_Door_L", Since: 7, Request: "door's on the wrong side", By: "accepted", State: "holds"},
	}
	return vmcToyLedger(t, w, h, rounds, settled, edit), rounds
}

// vmcLinesOf are a brief's lines.
func vmcLinesOf(text string) []string { return strings.Split(strings.TrimRight(text, "\n"), "\n") }

// vmcIndexOf is the first line of lines that starts with prefix, or -1.
func vmcIndexOf(lines []string, prefix string) int {
	for i, l := range lines {
		if strings.HasPrefix(l, prefix) {
			return i
		}
	}
	return -1
}

func TestABrokenVMCSettlementLeadsTheBriefWithItsCard(t *testing.T) {
	l, _ := vmcExcavatorStory(t, 960, 600, nil)
	out, err := l.Brief(VMCBudget{Sees: true, Formula: "qwen", MaxTokens: 1500})
	if err != nil {
		t.Fatal(err)
	}
	vmcLookAt(t, l, "round-12")
	lines := vmcLinesOf(out.Text)
	want := []string{
		"[Chimera VMC: round 12 of toy.blend. Visual memory, kept by Chimera from fixed renders, not by you.]",
		`BROKEN: Bucket turned 180° about Z in round 12. It was settled in round 6 ("the teeth face the wrong way").`,
		"  Round 12 wasn't asked to change it. Put it back, or ask the person.",
		"Settled (fixed on request and accepted since; don't change unless asked):",
	}
	if !reflect.DeepEqual(lines[:4], want) {
		t.Errorf("the brief starts\n%s\nnot\n%s", strings.Join(lines[:4], "\n"), strings.Join(want, "\n"))
	}
	for _, w := range []string{
		`  Bucket      round 6  "the teeth face the wrong way"  BROKEN`,
		`  Boom_Body   round 4  "the boom is too long"          holds`,
		`  Cab_Door_L  round 7  "door's on the wrong side"      holds`,
		`Round 12 was asked: "make the cab windows shorter" (about Cab_Window_L, Cab_Window_R). What changed, measured:`,
		"  Cab_Window_L resized: Z size 0.62 to 0.50 m (asked)",
		"  Cab_Window_R resized: Z size 0.62 to 0.50 m (asked)",
		"  Bucket turned 180° about Z (not asked; settled in round 6)",
		`Said but not done: "moved the counterweight back" (Counterweight didn't change).`,
		"Open: Counterweight: asked in round 11, not changed yet.",
		"Rounds so far (the last 8 of 13):",
		`  R11 "the counterweight is too round": nothing changed`,
		`  R12 "make the cab windows shorter": Cab_Window_L, Cab_Window_R resized; Bucket turned (not asked); broke Bucket`,
		"Scores: three-quarter 0.91 (best 0.93, round 8).",
	} {
		if !slices.Contains(lines, w) {
			t.Errorf("the brief has no line %q:\n%s", w, out.Text)
		}
	}
	// In order: settled, asked and changed, said, open, history, scores, pictures.
	order := []string{"Settled (", "Round 12 was asked", "Said but not done", "Open:", "Rounds so far", "Scores:", "Pictures:"}
	for i := 1; i < len(order); i++ {
		if a, b := vmcIndexOf(lines, order[i-1]), vmcIndexOf(lines, order[i]); a < 0 || b < 0 || a > b {
			t.Errorf("%q (line %d) doesn't come before %q (line %d)", order[i-1], a, order[i], b)
		}
	}
	pics := lines[len(lines)-1]
	if !strings.HasPrefix(pics, "Pictures: 1 round 11 from three-quarter, what it was compared with; 2 round 12 from three-quarter, what changed boxed in red and named, and Bucket") ||
		!strings.Contains(pics, "; 3 Bucket close up, in round 6 when it was settled and now.") {
		t.Errorf("the pictures' line is %q", pics)
	}
	names := []string{l.BriefPicture(1), l.BriefPicture(2), l.BriefPicture(3)}
	if !reflect.DeepEqual(out.Pictures, names) {
		t.Errorf("the pictures are %v", out.Pictures)
	}
	for _, p := range names {
		if !fileExists(p) {
			t.Errorf("%s wasn't written", p)
		}
	}
	if b, _ := os.ReadFile(l.BriefPath()); string(b) != out.Text {
		t.Error("brief.md isn't the brief's words")
	}
}

func TestTheVMCBriefForRoundZero(t *testing.T) {
	l := vmcToyLedger(t, 960, 600, []vmcToyRound{{}}, nil, nil)
	out, err := l.Brief(VMCBudget{Sees: true, Formula: "qwen", MaxTokens: 1500})
	if err != nil {
		t.Fatal(err)
	}
	vmcLookAt(t, l, "round-0")
	lines := vmcLinesOf(out.Text)
	if lines[1] != "Round 0 of toy.blend: the starting point. Nothing settled yet." {
		t.Errorf("round 0's second line is %q", lines[1])
	}
	if !slices.Contains(lines, "Views, fixed from now on: three-quarter (the one pictured), blender-front.") ||
		!slices.Contains(lines, "Parts it measures (10): Track_L, Track_R, Body, Cab, Cab_Window_L, Cab_Window_R, Counterweight, Boom_Body, Arm_Body, Bucket.") {
		t.Errorf("round 0 doesn't say its views and parts:\n%s", out.Text)
	}
	if vmcIndexOf(lines, "Rounds so far") >= 0 || vmcIndexOf(lines, "Round 0 was asked") >= 0 {
		t.Errorf("round 0 tells a history or a request:\n%s", out.Text)
	}
	// brief-2 alone: the starting point, for a model that sees.
	if !reflect.DeepEqual(out.Pictures, []string{l.BriefPicture(2)}) || lines[len(lines)-1] != "Pictures: 1 round 0 from three-quarter, the starting point." {
		t.Errorf("round 0's pictures are %v, said %q", out.Pictures, lines[len(lines)-1])
	}

	// With a target, it goes first: what the model works toward.
	target := filepath.Join(l.Project, "ref.png")
	vmcTestPicture(t, target, 800, 500, vmcBlue, 100, 100)
	if err := l.AddTarget(t.Context(), "three-quarter", target, "", ""); err != nil {
		t.Fatal(err)
	}
	out, err = l.Brief(l.Budget())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out.Pictures, []string{l.BriefPicture(1), l.BriefPicture(2)}) || !strings.Contains(out.Text, "Pictures: 1 the target for three-quarter; 2 round 0") {
		t.Errorf("with a target round 0 sends %v:\n%s", out.Pictures, out.Text)
	}
	then, _ := vmcReadPNG(l.BriefPicture(1))
	now, _ := vmcReadPNG(l.BriefPicture(2))
	if then == nil || now == nil || then.Rect != now.Rect {
		t.Errorf("the target's picture isn't the same size as round 0's")
	}
	// Settled by hand before any round: no "Nothing settled yet".
	l.Settled.Settled = []VMCSettled{{Part: "Cab", Since: 0, By: "hand", State: "holds"}}
	out, _ = l.Brief(l.Budget())
	if strings.Contains(out.Text, "Nothing settled yet") || !strings.Contains(out.Text, "  Cab  round 0  settled by hand  holds") {
		t.Errorf("a part settled by hand at round 0:\n%s", out.Text)
	}
}

func TestAQuietVMCRoundSaysSoAndSendsNoPicture(t *testing.T) {
	m := vmcToyMachine()
	moved := vmcToyMove(m, "Cab", image.Rect(540, 200, 720, 360))
	rounds := []vmcToyRound{{}, {Parts: moved, Round: VMCRound{Asked: VMCAsked{Words: "move the cab forward"},
		Changes: []VMCChange{{Part: "Cab", Kind: "moved", Words: "moved 0.20 m along -X", Asked: true}},
		Regions: map[string][]VMCRegion{"three-quarter": {vmcToyRegion(image.Rect(540, 200, 740, 360), image.Rect(540, 200, 740, 360), "Cab")}}}},
		{Round: VMCRound{Asked: VMCAsked{Words: "the counterweight is too round"}, StateSum: "sum-1"}}}
	l := vmcToyLedger(t, 640, 400, rounds[:2], nil, nil)
	if out, err := l.Brief(l.Budget()); err != nil || len(out.Pictures) != 2 {
		t.Fatalf("a round that moved the cab gave %v (%v)", out.Pictures, err)
	}
	// An old picture of a brief before this one.
	if err := os.WriteFile(l.BriefPicture(7), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	l = vmcToyLedgerAgain(t, l, rounds)
	out, err := l.Brief(l.Budget())
	if err != nil {
		t.Fatal(err)
	}
	lines := vmcLinesOf(out.Text)
	if !slices.Contains(lines, `Round 2 was asked: "the counterweight is too round". Nothing changed since round 1.`) {
		t.Errorf("a quiet round:\n%s", out.Text)
	}
	if len(out.Pictures) != 0 || vmcIndexOf(lines, "Pictures:") >= 0 {
		t.Errorf("a quiet round sends pictures: %v", out.Pictures)
	}
	for i := 1; i <= 7; i++ {
		if fileExists(l.BriefPicture(i)) {
			t.Errorf("brief-%d.png is left from an earlier brief", i)
		}
	}
	// Files that changed while nothing measured did: said so, still no picture.
	rounds[2].Round.StateSum = "sum-other"
	l = vmcToyLedgerAgain(t, l, rounds)
	out, _ = l.Brief(l.Budget())
	if !strings.Contains(out.Text, "Its files changed since round 1, but nothing the views and parts show did.") || len(out.Pictures) != 0 {
		t.Errorf("changed files, nothing measured:\n%s", out.Text)
	}
}

// vmcToyLedgerAgain writes rounds into l's folder again (a ledger whose last rounds changed).
func vmcToyLedgerAgain(t *testing.T, l *VMCLedger, rounds []vmcToyRound) *VMCLedger {
	t.Helper()
	fresh := vmcToyLedger(t, l.Rig.Views[0].Width, l.Rig.Views[0].Height, rounds, l.Settled.Settled, func(r *VMCRig) {
		r.Targets, r.Passes = l.Rig.Targets, l.Rig.Passes
	})
	if err := os.RemoveAll(filepath.Join(l.Dir, "rounds")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(fresh.Dir, "rounds"), filepath.Join(l.Dir, "rounds")); err != nil {
		t.Fatal(err)
	}
	o, err := OpenVMC(l.Project, "")
	if err != nil {
		t.Fatal(err)
	}
	o.Settled = l.Settled
	return o
}

func TestBrief3GoesOnceNothingIsBroken(t *testing.T) {
	l, rounds := vmcExcavatorStory(t, 640, 400, nil)
	if _, err := l.Brief(l.Budget()); err != nil {
		t.Fatal(err)
	}
	if !fileExists(l.BriefPicture(3)) {
		t.Fatal("a broken settlement made no card")
	}
	// Round 13 puts the bucket back: changes, nothing broken.
	put := rounds[6].Parts
	rounds = append(rounds, vmcToyRound{Parts: put, Round: VMCRound{Asked: VMCAsked{Words: "put the bucket back"},
		Changes: []VMCChange{{Part: "Bucket", Kind: "turned", Words: "turned 180° about Z", Asked: true}},
		Regions: map[string][]VMCRegion{"three-quarter": {vmcToyRegion(image.Rect(110, 300, 240, 400), image.Rect(110, 300, 240, 400), "Bucket")}}}})
	l.Settled.Settled[1].State, l.Settled.Settled[1].BrokenIn = "holds", 0
	l = vmcToyLedgerAgain(t, l, rounds)
	out, err := l.Brief(l.Budget())
	if err != nil {
		t.Fatal(err)
	}
	if fileExists(l.BriefPicture(3)) || len(out.Pictures) != 2 {
		t.Errorf("with nothing broken the brief keeps a card: %v", out.Pictures)
	}
	if strings.Contains(out.Text, "BROKEN") {
		t.Errorf("nothing's broken, but:\n%s", out.Text)
	}
}

func TestARejectedVMCRoundSaysSoFirst(t *testing.T) {
	m := vmcToyMachine()
	wide := vmcToyMove(m, "Track_L", image.Rect(100, 470, 470, 560))
	rounds := []vmcToyRound{
		{Round: VMCRound{Score: map[string]float64{"three-quarter": 0.7}}},
		{Round: VMCRound{Asked: VMCAsked{Words: "a better cab"}, Score: map[string]float64{"three-quarter": 0.88}}},
		{Parts: wide, Round: VMCRound{Asked: VMCAsked{Words: "make the tracks narrower", Parts: []string{"Track_R"}}, Rejected: true, Score: map[string]float64{"three-quarter": 0.81},
			Changes: []VMCChange{{Part: "Track_L", Kind: "resized", Words: "Y size 0.70 to 0.90 m", Asked: false}},
			Regions: map[string][]VMCRegion{"three-quarter": {vmcToyRegion(image.Rect(100, 470, 470, 560), image.Rect(100, 470, 470, 560), "Track_L")}}}},
	}
	l := vmcToyLedger(t, 640, 400, rounds, nil, nil)
	out, err := l.Brief(l.Budget())
	if err != nil {
		t.Fatal(err)
	}
	vmcLookAt(t, l, "rejected")
	lines := vmcLinesOf(out.Text)
	if lines[1] != "Round 2 wasn't kept: it scored 0.81, below round 1's 0.88. Work from round 1's state." {
		t.Errorf("a round the ratchet didn't keep starts:\n%s", out.Text)
	}
	if !strings.Contains(out.Text, `  R2 "make the tracks narrower": Track_L resized (not asked); not kept (score 0.81, round 1's 0.88)`) {
		t.Errorf("its history line:\n%s", out.Text)
	}
	now, plates := vmcDrawNow(vmcOverGrey(vmcMustPNG(t, l.ViewPath(2, "three-quarter", "clay"))), nil, nil, "ROUND 2 NOT KEPT", 640)
	if now == nil || len(plates) != 1 || plates[0].Text != "ROUND 2 NOT KEPT" {
		t.Errorf("a rejected round's label: %+v", plates)
	}
	// Rejected for a break: said so, and the BROKEN line follows.
	rounds[2].Round.Broken = []VMCBroken{{Part: "Track_L", Since: 1, Request: "tracks look right", Change: "Y size 0.70 to 0.90 m"}}
	rounds[2].Round.Changes = []VMCChange{{Part: "Track_L", Kind: "resized", Words: "Y size 0.70 to 0.90 m"}}
	l.Settled.Settled = []VMCSettled{{Part: "Track_L", Since: 1, Request: "tracks look right", By: "accepted", State: "holds"}}
	l = vmcToyLedgerAgain(t, l, rounds)
	out, _ = l.Brief(l.Budget())
	lines = vmcLinesOf(out.Text)
	if lines[1] != "Round 2 wasn't kept: it broke a settled part. Work from round 1's state." ||
		lines[2] != `BROKEN: Track_L changed: Y size 0.70 to 0.90 m in round 2. It was settled in round 1 ("tracks look right").` {
		t.Errorf("rejected for a break:\n%s", out.Text)
	}
}

func vmcMustPNG(t *testing.T, p string) *image.NRGBA {
	t.Helper()
	img, err := vmcReadPNG(p)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestTheVMCSettledListIsCutAt20(t *testing.T) {
	var settled []VMCSettled
	for i := 1; i <= 25; i++ {
		settled = append(settled, VMCSettled{Part: fmt.Sprintf("Plate_%02d", i), Since: i % 7, Request: "fix plate", By: "accepted", State: "holds"})
	}
	settled[23].State = "broken"
	settled = append(settled, VMCSettled{Part: "Track_L", Key: "dims.x", Want: 1.47, Tol: 0.015, Since: 3, Request: "track length on ground 1,470 mm", By: "hand", State: "holds"})
	lines := vmcSettledLines(settled, VMCRound{N: 9, Settled: []string{"Plate_07"}}, "m")
	if len(lines) != 22 || lines[0] != "Settled (fixed on request and accepted since; don't change unless asked):" {
		t.Fatalf("26 settled parts gave %d lines:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	if !strings.HasPrefix(lines[1], "  Plate_24") || !strings.HasSuffix(lines[1], "BROKEN") {
		t.Errorf("the broken one isn't first: %q", lines[1])
	}
	if !strings.HasPrefix(lines[21], "  and 6 more, all holding: ") {
		t.Errorf("the rest are said as %q", lines[21])
	}
	var hand, fresh bool
	for _, l := range lines {
		hand = hand || strings.Contains(l, `Track_L dims.x 1.47 m (within 0.015)  round 3  "track length on ground 1,470 mm"  holds`)
		fresh = fresh || strings.HasPrefix(l, "  Plate_07") && strings.HasSuffix(l, "holds (new)")
	}
	if !hand || !fresh {
		t.Errorf("a value settled by hand (%v) or a part settled this round (%v) isn't said:\n%s", hand, fresh, strings.Join(lines, "\n"))
	}
}

func TestTheVMCChangesAreCutAt12AndTheRestCounted(t *testing.T) {
	r := VMCRound{N: 4, Asked: VMCAsked{Words: "tidy the plates"}}
	for i := 1; i <= 9; i++ {
		r.Changes = append(r.Changes, VMCChange{Part: fmt.Sprintf("Plate_%d", i), Kind: "moved", Words: fmt.Sprintf("moved 0.0%d m along +X", i)})
	}
	for i := 1; i <= 5; i++ {
		r.Changes = append(r.Changes, VMCChange{Part: fmt.Sprintf("Bolt_%d", i), Kind: "resized", Words: "scaled 1.10 times"})
	}
	r.Changes = append(r.Changes, VMCChange{Part: "Plate_3", Kind: "repainted", Words: "repainted (now Steel)", Asked: true},
		VMCChange{Part: "Nut_1", Kind: "removed", Words: "removed"})
	lines := vmcBriefChangeLines(r, 12)
	if len(lines) != 13 {
		t.Fatalf("16 changes gave %d lines:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	if lines[0] != "Plate_3 repainted (now Steel) (asked)" {
		t.Errorf("the asked change isn't first: %q", lines[0])
	}
	if lines[12] != "and 4 more changes: 1 removed, 3 resized." {
		t.Errorf("the rest are counted as %q", lines[12])
	}
	// The brief itself cuts at 12.
	l := vmcToyLedger(t, 320, 200, []vmcToyRound{{}, {Round: r}}, nil, nil)
	out, err := l.Brief(VMCBudget{Formula: "words"})
	if err != nil {
		t.Fatal(err)
	}
	brief := vmcLinesOf(out.Text)
	at := vmcIndexOf(brief, "Round 1 was asked")
	if at < 0 || brief[at+13] != "  and 4 more changes: 1 removed, 3 resized." {
		t.Errorf("the brief's changes:\n%s", out.Text)
	}
	// An unasked change to a part the settled list holds says so, though the change itself doesn't carry
	// its round, and goes before the other unasked changes.
	r = VMCRound{N: 5, Asked: VMCAsked{Words: "longer tracks", Parts: []string{"Track_L", "Track_R"}}, Changes: []VMCChange{
		{Part: "Exhaust", Kind: "moved", Words: "moved 0.10 m along +Z"},
		{Part: "Cab", Kind: "moved", Words: "moved 0.30 m along +X"},
	}}
	settled := []VMCSettled{{Part: "Cab", Since: 3, By: "accepted", State: "holds"}, {Part: "Later", Since: 9}}
	lines = vmcChangeLinesWith(r, 12, settled)
	if lines[0] != "Cab moved 0.30 m along +X (not asked; settled in round 3)" || lines[1] != "Exhaust moved 0.10 m along +Z (not asked)" {
		t.Errorf("with the settled list:\n%s", strings.Join(lines, "\n"))
	}
}

func TestVMCPartsThatFollowedAreOneLine(t *testing.T) {
	r := VMCRound{N: 3, Asked: VMCAsked{Words: "raise the boom"}, Changes: []VMCChange{
		{Part: "Boom_Body", Kind: "turned", Words: "turned 12° about Y", Asked: true},
		{Part: "Arm_Body", Kind: "moved", Words: "moved 0.40 m along +Z", Followed: "Boom_Body"},
		{Part: "Arm_Body", Kind: "turned", Words: "turned 12° about Y", Followed: "Boom_Body"},
		{Part: "Bucket", Kind: "moved", Words: "moved 0.70 m along +Z", Followed: "Boom_Body"},
		{Part: "Bucket_Teeth", Kind: "moved", Words: "moved 0.70 m along +Z", Followed: "Boom_Body"},
		{Part: "Bucket_Pin", Kind: "moved", Words: "moved 0.70 m along +Z", Followed: "Boom_Body"},
		{Part: "Arm_Ram", Kind: "moved", Words: "moved 0.30 m along +Z", Followed: "Boom_Body"},
		{Part: "Light", Kind: "turned", Words: "turned 12° about Y", Followed: "Cab"},
	}}
	lines := vmcBriefChangeLines(r, 12)
	want := []string{
		"Boom_Body turned 12° about Y (asked)",
		"Arm_Body, Bucket and 3 more moved with Boom_Body",
		"Light turned with Cab",
	}
	if !reflect.DeepEqual(lines, want) {
		t.Errorf("followers gave\n%s\nnot\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if got := vmcAndList([]string{"A", "B", "C"}, 3); got != "A, B and C" {
		t.Errorf("three names: %q", got)
	}
}

func TestTheVMCHistoryIsALineARound(t *testing.T) {
	l, _ := vmcExcavatorStory(t, 320, 200, nil)
	out, err := l.Brief(VMCBudget{Formula: "words"})
	if err != nil {
		t.Fatal(err)
	}
	lines := vmcLinesOf(out.Text)
	at := vmcIndexOf(lines, "Rounds so far (the last 8 of 13):")
	if at < 0 || len(lines) < at+9 {
		t.Fatalf("no history:\n%s", out.Text)
	}
	want := []string{
		`  R5 "now the cab": nothing changed; settled Boom_Body`,
		`  R6 "the teeth face the wrong way": Bucket turned`,
		`  R7 "door's on the wrong side": Cab_Door_L moved; settled Bucket`,
		`  R8 "looks good": nothing changed; settled Cab_Door_L`,
		`  R9 "make the tracks narrower": Track_L, Track_R resized; not kept (score 0.81, round 8's 0.93)`,
		`  R10 "make the tracks narrower": Track_L, Track_R resized`,
		`  R11 "the counterweight is too round": nothing changed`,
		`  R12 "make the cab windows shorter": Cab_Window_L, Cab_Window_R resized; Bucket turned (not asked); broke Bucket`,
	}
	if got := lines[at+1 : at+9]; !reflect.DeepEqual(got, want) {
		t.Errorf("the history is\n%s\nnot\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestTheWordsBudgetGivesTheWholeBriefWithoutPictures(t *testing.T) {
	l, _ := vmcExcavatorStory(t, 640, 400, nil)
	seen, err := l.Brief(VMCBudget{Sees: true, Formula: "qwen", MaxTokens: 1500})
	if err != nil {
		t.Fatal(err)
	}
	words, err := l.Brief(VMCBudget{Sees: false, Formula: "words"})
	if err != nil {
		t.Fatal(err)
	}
	if len(words.Pictures) != 0 || words.Pictures == nil {
		t.Errorf("words gave pictures %#v", words.Pictures)
	}
	for i := 1; i <= 3; i++ {
		if fileExists(l.BriefPicture(i)) {
			t.Errorf("brief-%d.png stayed for a reader that doesn't see", i)
		}
	}
	// Every line a model that sees gets, but what its pictures show.
	var picless []string
	for _, line := range vmcLinesOf(seen.Text) {
		if !strings.HasPrefix(line, "Pictures: ") {
			picless = append(picless, line)
		}
	}
	if got := vmcLinesOf(words.Text); !reflect.DeepEqual(got, picless) {
		t.Errorf("the words differ from the seeing brief's:\n%s\n---\n%s", words.Text, seen.Text)
	}
	if words.Tokens != estimateTokens(words.Text) {
		t.Errorf("words take %d tokens, counted %d", estimateTokens(words.Text), words.Tokens)
	}
	// A budget that sees no pictures is words too, whatever its formula.
	if out, _ := l.Brief(VMCBudget{Sees: false, Formula: "qwen", MaxTokens: 9000}); len(out.Pictures) != 0 {
		t.Errorf("a reader that doesn't see got %v", out.Pictures)
	}
}

func TestTheVMCBriefFitsItsBudget(t *testing.T) {
	for _, size := range [][2]int{{960, 600}, {1440, 900}, {390, 844}, {720, 2000}} {
		l, _ := vmcExcavatorStory(t, size[0], size[1], nil)
		for _, budget := range []VMCBudget{
			{Sees: true, Formula: "qwen", MaxTokens: 1500}, {Sees: true, Formula: "claude", MaxTokens: 1500},
			{Sees: true, Formula: "qwen", MaxTokens: 700}, {Sees: true, Formula: "claude", MaxTokens: 4000},
			{Sees: true, Formula: "qwen", MaxTokens: 450}, {Sees: true, Formula: "qwen", MaxTokens: 400},
			{Sees: true, Formula: "qwen", MaxTokens: 300},
			{Sees: true, Formula: "qwen", MaxTokens: 100},
		} {
			name := fmt.Sprintf("%dx%d %s %d", size[0], size[1], budget.Formula, budget.MaxTokens)
			out, err := l.Brief(budget)
			if err != nil {
				t.Fatal(err)
			}
			pics := 0
			for _, p := range out.Pictures {
				img := vmcMustPNG(t, p)
				w, h := img.Rect.Dx(), img.Rect.Dy()
				if w%32 != 0 || h%32 != 0 || w > 1024 || h > 1024 || w < 32 || h < 32 {
					t.Errorf("%s: %s is %d × %d", name, filepath.Base(p), w, h)
				}
				pics += vmcPictureTokens(budget.Formula, w, h)
			}
			if pics > budget.MaxTokens {
				t.Errorf("%s: the pictures take %d tokens", name, pics)
			}
			if out.Tokens != estimateTokens(out.Text)+pics {
				t.Errorf("%s: the brief says %d tokens, its words and pictures take %d", name, out.Tokens, estimateTokens(out.Text)+pics)
			}
			// Dropped in order: brief-3 first, then brief-1; brief-2 last.
			has := func(i int) bool { return slices.Contains(out.Pictures, l.BriefPicture(i)) }
			if has(3) && !has(1) || has(1) && !has(2) || has(3) && !has(2) {
				t.Errorf("%s: kept %v", name, out.Pictures)
			}
			if size == [2]int{960, 600} {
				switch budget {
				case VMCBudget{Sees: true, Formula: "qwen", MaxTokens: 1500}:
					if len(out.Pictures) != 3 {
						t.Errorf("%s: %v", name, out.Pictures)
					}
				case VMCBudget{Sees: true, Formula: "qwen", MaxTokens: 450}:
					// All three, made smaller together down to 512 px wide before any is dropped.
					if len(out.Pictures) != 3 || vmcMustPNG(t, out.Pictures[1]).Rect.Dx() != 512 {
						t.Errorf("%s: %v", name, out.Pictures)
					}
				case VMCBudget{Sees: true, Formula: "qwen", MaxTokens: 400}:
					// Not all three even at 512 px: the card goes, the other two as big as fits.
					if !reflect.DeepEqual(out.Pictures, []string{l.BriefPicture(1), l.BriefPicture(2)}) || vmcMustPNG(t, out.Pictures[1]).Rect.Dx() != 544 {
						t.Errorf("%s: %v", name, out.Pictures)
					}
				case VMCBudget{Sees: true, Formula: "qwen", MaxTokens: 300}:
					// Not even two at 512 px: brief-2 alone, as big as fits.
					if !reflect.DeepEqual(out.Pictures, []string{l.BriefPicture(2)}) || vmcMustPNG(t, out.Pictures[0]).Rect.Dx() != 672 {
						t.Errorf("%s: %v", name, out.Pictures)
					}
				case VMCBudget{Sees: true, Formula: "qwen", MaxTokens: 100}:
					if len(out.Pictures) != 0 {
						t.Errorf("%s: %v", name, out.Pictures)
					}
				}
			}
		}
	}
}

func TestTheVMCBriefIsTheSameEachTime(t *testing.T) {
	l, _ := vmcExcavatorStory(t, 640, 400, nil)
	a, err := l.Brief(l.Budget())
	if err != nil {
		t.Fatal(err)
	}
	var first [][]byte
	for _, p := range a.Pictures {
		b, _ := os.ReadFile(p)
		first = append(first, b)
	}
	b, _ := l.Brief(l.Budget())
	if a.Text != b.Text || !reflect.DeepEqual(a.Pictures, b.Pictures) {
		t.Fatal("the brief changed when nothing did")
	}
	for i, p := range b.Pictures {
		if got, _ := os.ReadFile(p); !bytes.Equal(got, first[i]) {
			t.Errorf("%s isn't byte for byte what it was", filepath.Base(p))
		}
	}
}

func TestTheVMCLedgerMDTellsTheHistoryNewestFirst(t *testing.T) {
	l, _ := vmcExcavatorStory(t, 320, 200, nil)
	if err := vmcAtomicWrite(filepath.Join(l.ChangesDir(12), "three-quarter.png"), vmcPNGHeader(4, 4)); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Brief(l.Budget()); err != nil {
		t.Fatal(err)
	}
	if err := l.WriteLedgerMD(); err != nil {
		t.Fatal(err)
	}
	vmcLookAt(t, l, "ledger")
	b, err := os.ReadFile(l.LedgerMDPath())
	if err != nil {
		t.Fatal(err)
	}
	md := string(b)
	for _, w := range []string{
		"# Visual memory of toy.blend\n",
		"![The three-quarter view, round by round](filmstrip.png)",
		"## Settled now\n\n- Boom_Body: settled in round 4 (\"the boom is too long\"), holds.\n" +
			"- Bucket: settled in round 6 (\"the teeth face the wrong way\"), broken in round 12.\n",
		"## Round 12\n",
		"![Round 12, three-quarter](rounds/0012/views/three-quarter.clay.png)",
		"![What changed in round 12, three-quarter](rounds/0012/changes/three-quarter.png)",
		"- Bucket turned 180° about Z (not asked; settled in round 6)",
		"Broke: Bucket turned 180° about Z (settled in round 6, \"the teeth face the wrong way\").",
		"## Round 9, not kept\n",
		"## Round 8, the best so far\n",
		"## Round 0\n",
		"Asked: \"make the cab windows shorter\" (parts: Cab_Window_L, Cab_Window_R; from the words).",
		"Asked: \"door's on the wrong side\" (parts: Cab_Door_L).",
	} {
		if !strings.Contains(md, w) {
			t.Errorf("ledger.md has no %q", w)
		}
	}
	if strings.Index(md, "## Round 12") > strings.Index(md, "## Round 11") || strings.Index(md, "## Round 1\n") > strings.Index(md, "## Round 0") {
		t.Error("ledger.md's rounds aren't newest first")
	}
	if strings.Contains(md, "rounds/0011/changes/") {
		t.Error("ledger.md links a changes picture that isn't there")
	}
	film := vmcMustPNG(t, filepath.Join(l.Dir, "filmstrip.png"))
	if film.Rect.Dx() < 4*vmcFilmTile {
		t.Errorf("the filmstrip is %v", film.Rect)
	}
	// Every link is relative and names a file that's there.
	for _, m := range regexp.MustCompile(`\]\(([^)]+)\)`).FindAllStringSubmatch(md, -1) {
		if filepath.IsAbs(m[1]) || !fileExists(filepath.Join(l.Dir, filepath.FromSlash(m[1]))) {
			t.Errorf("ledger.md links %s", m[1])
		}
	}
}

func TestAVMCBriefKeepsItsShapeWhatEverTheBudgetAndKind(t *testing.T) {
	// A picture subject (no parts): the brief through the foundation's own snap, from init to round 2.
	proj := vmcTestProject(t)
	l := vmcTestInit(t, proj)
	out, err := l.Brief(l.Budget())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Text, "Round 0 of art/poster.png: the starting point. Nothing settled yet.") || len(out.Pictures) != 1 {
		t.Errorf("a picture's round 0:\n%s %v", out.Text, out.Pictures)
	}
	if strings.Contains(out.Text, "Parts it measures") {
		t.Errorf("a picture has no parts to name:\n%s", out.Text)
	}
	vmcRepaint(t, proj, vmcBlue, 300)
	r, err := l.Snap(t.Context(), VMCSnapOpts{Asked: VMCAsked{Words: "the box should be blue"}})
	if err != nil {
		t.Fatal(err)
	}
	// What the comparison measured goes in: a picture's changes are its regions.
	r.Regions = map[string][]VMCRegion{"picture": {{Box: [4]int{200, 330, 200, 170}, Pixels: 34000}, {Box: [4]int{60, 60, 100, 120}, Pixels: 12000}}}
	if err := l.SaveRound(r); err != nil {
		t.Fatal(err)
	}
	out, err = l.Brief(l.Budget())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Text, `Round 1 was asked: "the box should be blue". What changed, measured in its pixels:`+"\n  the picture view in 2 places: 200 × 170 px at 200, 330; 100 × 120 px at 60, 60\n") ||
		!strings.Contains(out.Text, `R1 "the box should be blue": the picture changed in 2 places`) {
		t.Errorf("a picture's changes:\n%s", out.Text)
	}
	if len(out.Pictures) != 2 {
		t.Errorf("a picture that changed sends %v", out.Pictures)
	}
}

// vmcBriefJSON is how a brief prints through chimera vmc brief --json (checked to round-trip).
func TestTheVMCBriefCommandPrintsTheBrief(t *testing.T) {
	proj := vmcTestProject(t)
	vmcTestInit(t, proj)
	code, out, errOut := runVMC(t, "brief", proj, "--json", "--formula", "words")
	var b VMCBriefOut
	if err := json.Unmarshal([]byte(out), &b); code != 0 || err != nil || b.Pictures == nil || len(b.Pictures) != 0 {
		t.Fatalf("brief --json --formula words: %d %q %s", code, out, errOut)
	}
	code, out, _ = runVMC(t, "brief", proj)
	if code != 0 || !strings.Contains(out, "Round 0 of art/poster.png") {
		t.Errorf("brief printed %q", out)
	}
}

func TestAPartThatLeftTheVMCViewIsSaidInWords(t *testing.T) {
	m := vmcToyMachine()
	gone := vmcToyMove(m, "Boom_Body", image.Rect(980, 140, 1200, 220)) // past the 960 px frame
	rounds := []vmcToyRound{{}, {Parts: gone, Round: VMCRound{Asked: VMCAsked{Words: "raise the boom"},
		Changes: []VMCChange{{Part: "Boom_Body", Kind: "moved", Words: "moved 4.20 m along +X", Asked: true},
			{Part: "Arm_Body", Kind: "moved", Words: "is now partly out of the three-quarter view"}},
		Regions: map[string][]VMCRegion{"three-quarter": {vmcToyRegion(image.Rect(260, 140, 560, 220), image.Rect(260, 140, 560, 220), "Boom_Body")}}}}}
	l := vmcToyLedger(t, 960, 600, rounds, nil, nil)
	f, _ := l.Facts(1)
	vf := f.Views["three-quarter"]
	vf.Out = []string{"Boom_Body", "Arm_Body", "Never_Seen"}
	f.Views["three-quarter"] = vf
	if err := vmcWriteJSON(l.FactsPath(1), f); err != nil {
		t.Fatal(err)
	}
	out, err := l.Brief(l.Budget())
	if err != nil {
		t.Fatal(err)
	}
	lines := vmcLinesOf(out.Text)
	if !slices.Contains(lines, "Boom_Body is now out of the three-quarter view (the views stay where they are).") {
		t.Errorf("the boom left the view, unsaid:\n%s", out.Text)
	}
	// Said once: the comparison's own line for the arm; nothing for a part that was never in view.
	if strings.Count(out.Text, "Arm_Body is now partly out of the three-quarter view") != 1 || strings.Contains(out.Text, "Arm_Body is now out of") ||
		strings.Contains(out.Text, "Never_Seen") {
		t.Errorf("parts out of the view:\n%s", out.Text)
	}
}

func TestAVMCPartsCardShowsTheMarkupThatAskedForIt(t *testing.T) {
	m := vmcToyMachine()
	turned := vmcToyMove(m, "Bucket", image.Rect(110, 320, 240, 390))
	// The person's markup, drawn at half the view's size, strokes alone: above and below the bucket (300
	// to 400 px down in the view).
	ring := image.NewNRGBA(image.Rect(0, 0, 480, 300))
	for x := 40; x < 140; x++ {
		ring.SetNRGBA(x, 151, color.NRGBA{230, 30, 30, 255})
		ring.SetNRGBA(x, 199, color.NRGBA{230, 30, 30, 255})
	}
	rounds := []vmcToyRound{
		{Parts: turned},
		{Parts: m, Markup: ring, Round: VMCRound{Asked: VMCAsked{Words: "turn the bucket round", Parts: []string{"Bucket"}},
			Changes: []VMCChange{{Part: "Bucket", Kind: "turned", Words: "turned 180° about Z", Asked: true}},
			Regions: map[string][]VMCRegion{"three-quarter": {vmcToyRegion(image.Rect(110, 300, 240, 400), image.Rect(110, 300, 240, 400), "Bucket")}}}},
		{Parts: turned, Round: VMCRound{Asked: VMCAsked{Words: "darker tracks"},
			Changes: []VMCChange{{Part: "Bucket", Kind: "turned", Words: "turned 180° about Z"}},
			Regions: map[string][]VMCRegion{"three-quarter": {vmcToyRegion(image.Rect(110, 300, 240, 400), image.Rect(110, 300, 240, 400), "Bucket")}},
			Broken:  []VMCBroken{{Part: "Bucket", Since: 1, Request: "turn the bucket round", Change: "turned 180° about Z", Back: true}}}},
	}
	settled := []VMCSettled{{Part: "Bucket", Since: 1, Request: "turn the bucket round", By: "accepted", State: "broken", BrokenIn: 2}}
	l := vmcToyLedger(t, 960, 600, rounds, settled, nil)
	out, err := l.Brief(VMCBudget{Sees: true, Formula: "qwen", MaxTokens: 3000})
	if err != nil {
		t.Fatal(err)
	}
	vmcLookAt(t, l, "markup")
	if !strings.Contains(out.Text, "3 Bucket close up, in round 1 when it was settled and now, and the markup that asked for it.") {
		t.Errorf("the card's line:\n%s", out.Text)
	}
	if !strings.Contains(out.Text, "It's going back toward how it was before round 1, which the person asked to change.") {
		t.Errorf("back toward what was rejected, unsaid:\n%s", out.Text)
	}
	card := vmcMustPNG(t, l.BriefPicture(3))
	pw, _, w, _ := vmcCardLayout(3, 1, 1, 1024)
	if card.Rect.Dx() < 3*vmcCardTile+2*vmcGrid || pw <= 0 || w <= 0 {
		t.Errorf("a card of three panels is %v", card.Rect)
	}
	// The third panel holds the person's red strokes, scaled to the view and cropped as the others.
	third := card.Rect.Dx() * 2 / 3
	red := 0
	for y := 0; y < card.Rect.Dy(); y++ {
		for x := third; x < card.Rect.Dx(); x++ {
			if c := card.NRGBAAt(x, y); c.R > 180 && c.G < 80 && c.B < 80 {
				red++
			}
		}
	}
	if red < 50 {
		t.Errorf("the markup panel has %d red pixels", red)
	}
}

func TestTheVMCBriefSaysWhatItCouldntMeasure(t *testing.T) {
	rounds := []vmcToyRound{{}, {Round: VMCRound{Asked: VMCAsked{Words: "the bucket again", Parts: []string{"Bucket"}},
		Unsettled: []string{"Bucket"},
		Notes: []string{"Couldn't compare with round 0: the views differ in size", "The picture is 800 × 600 pixels now, not 960 × 600 as at the start: its shape or size changed.",
			"The brief couldn't be rebuilt: disk full"}}}}
	l := vmcToyLedger(t, 640, 400, rounds, nil, nil)
	out, err := l.Brief(l.Budget())
	if err != nil {
		t.Fatal(err)
	}
	lines := vmcLinesOf(out.Text)
	for _, want := range []string{
		"Asked about again in round 1, so no longer settled: Bucket.",
		`Round 1 was asked: "the bucket again" (about Bucket). What changed couldn't be measured this round: Couldn't compare with round 0: the views differ in size.`,
		"Note: The picture is 800 × 600 pixels now, not 960 × 600 as at the start: its shape or size changed.",
	} {
		if !slices.Contains(lines, want) {
			t.Errorf("no line %q:\n%s", want, out.Text)
		}
	}
	if strings.Contains(out.Text, "Nothing changed") || strings.Contains(out.Text, "disk full") {
		t.Errorf("a round that couldn't be measured:\n%s", out.Text)
	}
}

func TestAVMCPageBriefNamesItsLandmarks(t *testing.T) {
	proj := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj, "index.html"), []byte("<h1>Hi</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(proj, ".vmc")
	rig := VMCRig{Version: 1, Kind: "page", Subject: "index.html", Main: "desktop", Size: 1024, Passes: []string{"clay"},
		Views: []VMCView{{Name: "desktop", Kind: "viewport", Width: 1440, Height: 900}, {Name: "phone", Kind: "viewport", Width: 390, Height: 844}}}
	if err := vmcWriteJSON(filepath.Join(dir, "vmc.json"), rig); err != nil {
		t.Fatal(err)
	}
	l := &VMCLedger{Project: proj, Dir: dir, Rig: rig}
	const h1, btn = "main > section:nth-of-type(1) > h1", "main > section:nth-of-type(1) > a.button"
	heading := []image.Rectangle{image.Rect(200, 120, 1240, 200), image.Rect(200, 160, 1240, 240), image.Rect(200, 160, 1240, 240), image.Rect(200, 120, 1240, 200)}
	button := []image.Rectangle{image.Rect(200, 300, 420, 360), image.Rect(200, 340, 420, 400), image.Rect(200, 340, 420, 400), image.Rect(200, 340, 420, 400)}
	for n := range heading {
		page := image.NewNRGBA(image.Rect(0, 0, 1440, 900))
		for i := range page.Pix {
			page.Pix[i] = 255
		}
		paint := func(r image.Rectangle, c color.NRGBA) {
			for y := r.Min.Y; y < r.Max.Y; y++ {
				for x := r.Min.X; x < r.Max.X; x++ {
					page.SetNRGBA(x, y, c)
				}
			}
		}
		paint(heading[n], color.NRGBA{30, 30, 40, 255})
		buttonColour := color.NRGBA{40, 90, 220, 255}
		if n == 3 {
			buttonColour = color.NRGBA{40, 180, 90, 255}
		}
		paint(button[n], buttonColour)
		vmcToyPNG(t, l.ViewPath(n, "desktop", "clay"), page)
		vmcToyPNG(t, l.ViewPath(n, "phone", "clay"), vmcNRGBA(vmcResize(vmcOverGrey(page), 390, 844)))
		box := func(r image.Rectangle) [4]int { return [4]int{r.Min.X, r.Min.Y, r.Dx(), r.Dy()} }
		facts := VMCFacts{Version: 1, Kind: "page", Units: "px", Parts: []VMCPart{{Name: h1, Type: "h1", Render: true}, {Name: btn, Type: "a", Render: true}},
			Views: map[string]VMCViewFacts{"desktop": {Boxes: map[string][4]int{h1: box(heading[n]), btn: box(button[n])}}, "phone": {}}}
		if err := vmcWriteJSON(l.FactsPath(n), facts); err != nil {
			t.Fatal(err)
		}
	}
	reg := func(a, b image.Rectangle, parts ...string) VMCRegion { return vmcToyRegion(a, b, parts...) }
	rounds := []VMCRound{
		{N: 0, Base: -1},
		{N: 1, Base: 0, Asked: VMCAsked{Words: "more room above the heading", Parts: []string{h1}},
			Changes: []VMCChange{{Part: h1, Kind: "moved", Words: "moved 40 px down", Asked: true}, {Part: btn, Kind: "moved", Words: "moved 40 px down", Asked: false}},
			Regions: map[string][]VMCRegion{"desktop": {reg(heading[0], heading[1], h1), reg(button[0], button[1], btn)}}},
		{N: 2, Base: 1, Asked: VMCAsked{Words: "good"}, Settled: []string{h1}},
		{N: 3, Base: 2, Asked: VMCAsked{Words: "make the button green", Parts: []string{btn}},
			Changes: []VMCChange{{Part: btn, Kind: "restyled", Words: "background #285adc to #28b45a", Asked: true}, {Part: h1, Kind: "moved", Words: "moved 40 px up"}},
			Regions: map[string][]VMCRegion{"desktop": {reg(heading[2], heading[3], h1), reg(button[3], button[3], btn)}},
			Broken:  []VMCBroken{{Part: h1, Since: 1, Request: "more room above the heading", Change: "moved 40 px up", Back: true}}},
	}
	for _, r := range rounds {
		if err := l.SaveRound(r); err != nil {
			t.Fatal(err)
		}
	}
	l.Settled = VMCSettledFile{Round: 3, Settled: []VMCSettled{{Part: h1, Since: 1, Request: "more room above the heading", By: "accepted", State: "broken", BrokenIn: 3}}}
	if err := l.SaveSettled(); err != nil {
		t.Fatal(err)
	}
	o, err := OpenVMC(proj, "")
	if err != nil {
		t.Fatal(err)
	}
	out, err := o.Brief(o.Budget())
	if err != nil {
		t.Fatal(err)
	}
	vmcLookAt(t, o, "page")
	for _, want := range []string{
		`BROKEN: main > section:nth-of-type(1) > h1 moved 40 px up in round 3. It was settled in round 1 ("more room above the heading").`,
		"  main > section:nth-of-type(1) > a.button restyled: background #285adc to #28b45a (asked)",
		"  main > section:nth-of-type(1) > h1 moved 40 px up (not asked; settled in round 1)",
	} {
		if !strings.Contains(out.Text, want) {
			t.Errorf("no %q:\n%s", want, out.Text)
		}
	}
	if len(out.Pictures) != 3 {
		t.Fatalf("a page's broken landmark gave %v", out.Pictures)
	}
	// The views' 1,440 px made 1,024: a landmark's long name keeps its end on a plate.
	d, _ := o.vmcBriefData()
	pics := d.pictures()
	img, err := pics[0].draw(1024)
	if err != nil || img.img.Bounds() != image.Rect(0, 0, 1024, 640) {
		t.Fatalf("brief-2 of a page: %v %v", img, err)
	}
	var texts []string
	for _, p := range img.plates {
		texts = append(texts, p.Text)
		if len([]rune(p.Text)) > vmcNameMax+8 {
			t.Errorf("a plate says %q", p.Text)
		}
	}
	if !slices.ContainsFunc(texts, func(s string) bool { return strings.HasSuffix(s, "> h1") }) ||
		!slices.ContainsFunc(texts, func(s string) bool { return strings.HasSuffix(s, "a.button") }) {
		t.Errorf("the page's plates say %q", texts)
	}
	// The heading's magenta frame, from its box: just above where it is now (120 px down at 1,440, so 85 at 1,024).
	if c := img.img.RGBAAt(500, 83); c != vmcMagenta {
		t.Errorf("the heading isn't framed in magenta: %v", c)
	}
}

func TestABrokenVMCSettlementNotPutBackIsSaidAsStillBroken(t *testing.T) {
	b := VMCBroken{Part: "Bucket", Since: 6, Request: "the teeth face the wrong way", Change: "turned 180° about Z", Back: true}
	fresh := VMCRound{N: 12, Changes: []VMCChange{{Part: "Bucket", Kind: "turned", Words: "turned 180° about Z"}}, Broken: []VMCBroken{b}}
	if got := vmcBrokenLine(b, fresh, nil, true); !strings.HasPrefix(got, "BROKEN: Bucket turned 180° about Z in round 12. It was settled in round 6") ||
		!strings.Contains(got, "Round 12 wasn't asked to change it. Put it back, or ask the person. It's going back toward how it was before round 6, which the person asked to change.") {
		t.Errorf("broken this round:\n%s", got)
	}
	// The next round, quiet: the same break, still there.
	still := VMCRound{N: 13, Broken: []VMCBroken{b}}
	want := "BROKEN: Bucket turned 180° about Z, and it isn't back yet. It was settled in round 6 (\"the teeth face the wrong way\").\n  Put it back, or ask the person."
	if got := vmcBrokenLine(b, still, nil, true); !strings.HasPrefix(got, want) {
		t.Errorf("still broken:\n%s\nnot\n%s", got, want)
	}
	// The settled list says when it broke, whatever the round before had.
	settled := []VMCSettled{{Part: "Bucket", Since: 6, State: "broken", BrokenIn: 12, By: "accepted"}}
	if got := vmcBrokenLine(b, still, settled, false); !strings.Contains(got, "isn't back yet") {
		t.Errorf("broken in round 12 by the settled list, said at 13 as:\n%s", got)
	}
	// Settled by hand, and the round asked about it: the person decides.
	hand := []VMCSettled{{Part: "Bucket", Since: 6, State: "broken", BrokenIn: 12, By: "hand"}}
	asked := fresh
	asked.Asked = VMCAsked{Words: "the bucket", Parts: []string{"Bucket"}}
	if got := vmcBrokenLine(VMCBroken{Part: "Bucket", Since: 6, Change: "turned 180° about Z"}, asked, hand, false); !strings.Contains(got, "It was settled by hand in round 6.") ||
		!strings.Contains(got, "Round 12 asked about it, but it was settled by hand: check with the person before changing it.") {
		t.Errorf("settled by hand and asked about:\n%s", got)
	}
}

func TestAVMCCardIsOfTheFirstBrokenPartThatCanBeSeen(t *testing.T) {
	l, rounds := vmcExcavatorStory(t, 960, 600, nil)
	last := &rounds[len(rounds)-1].Round
	// A part settled in round 4 that no view shows, broken first.
	last.Broken = append([]VMCBroken{{Part: "Hidden_Pin", Since: 4, Change: "moved 0.02 m along +Y"}}, last.Broken...)
	l.Settled.Settled = append(l.Settled.Settled, VMCSettled{Part: "Hidden_Pin", Since: 4, By: "accepted", State: "broken", BrokenIn: last.N})
	l = vmcToyLedgerAgain(t, l, rounds)
	out, err := l.Brief(l.Budget())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Text, "3 Bucket close up, in round 6 when it was settled and now.") {
		t.Errorf("the card isn't the bucket's:\n%s", out.Text)
	}
	if !strings.HasPrefix(vmcLinesOf(out.Text)[1], "BROKEN: Hidden_Pin moved 0.02 m along +Y") {
		t.Errorf("the broken lines lost their order:\n%s", out.Text)
	}
}

// Asked or not is said only when the request named parts: words that name none ("make the accent colour
// orange") may have asked for every change. A page's landmarks pushed along by another's change are one line
// that says why.
func TestAVMCBriefSaysAskedOnlyWhenTheRequestNamedParts(t *testing.T) {
	r := VMCRound{N: 2, Asked: VMCAsked{Words: "make the accent colour orange"}, Changes: []VMCChange{
		{Part: "nav > a", Kind: "restyled", Words: "restyled: background #9b8cff to #ff8c5a"},
		{Part: "form > button", Kind: "restyled", Words: "restyled: background #9b8cff to #ff8c5a"},
	}}
	lines := vmcBriefChangeLines(r, 12)
	if strings.Contains(strings.Join(lines, "\n"), "asked") {
		t.Errorf("a request that named no part tags its changes:\n%s", strings.Join(lines, "\n"))
	}
	if got := vmcRoundSummary(r); strings.Contains(got, "asked") {
		t.Errorf("its history says %q", got)
	}
	r.Asked.Parts = []string{"nav > a"}
	r.Changes[0].Asked = true
	if lines := vmcBriefChangeLines(r, 12); lines[0] != "nav > a restyled: background #9b8cff to #ff8c5a (asked)" ||
		lines[1] != "form > button restyled: background #9b8cff to #ff8c5a (not asked)" {
		t.Errorf("a request that named the link:\n%s", strings.Join(lines, "\n"))
	}

	page := VMCRound{N: 3, Asked: VMCAsked{Words: "move the heading down", Parts: []string{"main > h1"}}, Changes: []VMCChange{
		{Part: "main > h1", Kind: "moved", Words: "moved 40 px down", Asked: true},
		{Part: "section#features", Kind: "moved", Words: "moved 40 px down as main > section grew", Followed: "main > section"},
		{Part: "section#features > h2", Kind: "moved", Words: "moved with main > section", Followed: "main > section"},
		{Part: "footer", Kind: "moved", Words: "moved 40 px down as main > section grew", Followed: "main > section"},
	}}
	lines = vmcBriefChangeLines(page, 12)
	if len(lines) != 2 || lines[1] != "section#features, section#features > h2 and footer moved 40 px down as main > section grew" {
		t.Errorf("a page's pushed landmarks:\n%s", strings.Join(lines, "\n"))
	}
}

// ledger.md counts its rounds as words do.
func TestAVMCLedgerOfOneRoundSaysOneRound(t *testing.T) {
	l := vmcToyLedger(t, 320, 200, []vmcToyRound{{}}, nil, nil)
	if err := l.WriteLedgerMD(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(l.LedgerMDPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), " 1 round, the last on ") {
		t.Errorf("ledger.md:\n%s", b)
	}
}

// A settled part changed in a round whose request named no part ("make it a bit longer again") is said as
// the request not naming it, with how to change it on purpose: "wasn't asked to change it" would be wrong.
func TestABrokenLineSaysWhenTheRequestNamedNoPart(t *testing.T) {
	run := stSnapStart(t, "blend", stExcavator())
	run.snap("the boom is too long", stBoomShorter(run.last()))
	run.snap("the tracks are too wide", stTracks(run.last()))
	run.snap("hmm, make it a bit longer again", stEdit(run.last(), "Boom_Body", stSize(0, 2.75)))
	b := run.brief()
	if !strings.Contains(b, "Round 3's request didn't name it. Put it back, or ask the person; to change it on purpose, name it in a request, or unsettle it.") ||
		strings.Contains(b, "wasn't asked to change it") {
		t.Errorf("the brief:\n%s", b)
	}
}

// A part's accepted settlement that broke isn't said to be by hand because a value of the same part was set by
// hand.
func TestAnAcceptedBreakIsntSaidToBeByHand(t *testing.T) {
	run := stSnapStart(t, "blend", stExcavator())
	run.snap("the boom is too long", stBoomShorter(run.last()))
	run.snap("the tracks are too wide", stTracks(run.last()))
	if err := vmcSettleHand(&run.s, "Boom_Body", 2, run.last(), "dims.z", 0.5, 0.05, "keep the boom 50 cm deep"); err != nil {
		t.Fatal(err)
	}
	r3 := run.snap("make the cab windows shorter", stWindows(stEdit(run.last(), "Boom_Body", stPaint("yellow"))))
	if len(r3.Broken) != 1 || r3.Broken[0].By != "accepted" || r3.Broken[0].Key != "" {
		t.Fatalf("round 3 broke %+v", r3.Broken)
	}
	b := run.brief()
	if !strings.Contains(b, `It was settled in round 1 ("the boom is too long").`) || strings.Contains(b, "settled by hand in round 1") {
		t.Errorf("the brief:\n%s", b)
	}
}

// A round the ratchet didn't keep: the brief says where the state to work from is kept, the settled list says
// the part it broke holds there, and the history doesn't claim the round settled what its settling undid.
func TestARejectedRoundsBriefSaysWhereToWorkFrom(t *testing.T) {
	run := stSnapStart(t, "blend", stExcavator())
	run.ratchet = true
	run.snap("the boom is too long", stBoomShorter(run.last()))
	run.snap("the tracks are too wide", stTracks(run.last()))
	r3 := run.snap("make the cab windows shorter", stWindows(stEdit(run.last(), "Boom_Body", stSize(0, 2.9))))
	if !r3.Rejected {
		t.Fatalf("round 3 wasn't rejected: %+v", r3)
	}
	b := run.brief()
	for _, want := range []string{
		"Round 3 wasn't kept: it broke a settled part. Work from round 2's state, kept at .vmc/rounds/0002/state/machine.blend.",
		"holds (round 3 broke it, and wasn't kept)",
	} {
		if !strings.Contains(b, want) {
			t.Errorf("the brief doesn't say %q:\n%s", want, b)
		}
	}
	for _, l := range strings.Split(b, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "R3 ") && strings.Contains(l, "settled") {
			t.Errorf("the history says round 3 settled something: %q", l)
		}
	}
	// Nor does the snap's own account of it.
	r3.Settled = []string{"Cab_Window_L"}
	if got := vmcRoundWords(&VMCLedger{Rig: VMCRig{Subject: "machine.blend"}}, r3); strings.Contains(got, "Settled now") {
		t.Errorf("the snap says the rejected round settled something:\n%s", got)
	}
}

// At most five BROKEN lines lead the brief; the rest are named in one.
func TestBrokenLinesAreCapped(t *testing.T) {
	run := stSnapStart(t, "blend", stExcavator())
	parts := []string{"Track_L", "Track_R", "Cab", "Counterweight", "Boom_Body", "Arm_Body", "Blade"}
	for _, p := range parts {
		if err := vmcSettleHand(&run.s, p, 0, run.last(), "", 0, 0, "as it is"); err != nil {
			t.Fatal(err)
		}
	}
	f := run.last()
	for i, p := range parts {
		f = stEdit(f, p, stSize(2, 0.3+0.1*float64(i)))
	}
	r := run.snap("make the bucket bigger", f)
	if len(r.Broken) != 7 {
		t.Fatalf("broken: %+v", r.Broken)
	}
	var broken []string
	for _, l := range strings.Split(run.brief(), "\n") {
		if strings.HasPrefix(l, "BROKEN") {
			broken = append(broken, l)
		}
	}
	if len(broken) != 6 || broken[5] != "BROKEN too: Arm_Body (settled at z 1.40 to 1.80 m; now z 1.20 to 2.00 m) and Blade (settled at z 0.05 to 0.55 m; now z -0.15 to 0.75 m) (see the settled list)." {
		t.Errorf("the BROKEN lines:\n%s", strings.Join(broken, "\n"))
	}
}
