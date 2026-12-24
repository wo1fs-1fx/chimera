package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// The part of a picture a model asks for, however it says it.
func TestThePartAModelMeans(t *testing.T) {
	upperRight := lookPart{0.5, 0, 1, 0.5}
	for raw, want := range map[string]lookPart{
		`[500, 0, 1000, 500]`:         upperRight,
		`"[500, 0, 1000, 500]"`:       upperRight,
		`"500,0,1000,500"`:            upperRight,
		`[1000, 500, 500, 0]`:         upperRight, // its corners the other way round
		`["500", "0", "1000", "500"]`: upperRight,
		`[0.5, 0, 1, 0.5]`:            upperRight,
		`"50%, 0%, 100%, 50%"`:        upperRight,
		`{"left": 500, "top": 0, "right": 1000, "bottom": 500}`: upperRight,
		`{"x1": 500, "y1": 0, "x2": 1000, "y2": 500}`:           upperRight,
		`"top right"`:              upperRight,
		`"the upper right corner"`: upperRight,
		`"left half"`:              {0, 0, 0.5, 1},
		`"bottom"`:                 {0, 0.5, 1, 1},
		`"center"`:                 {0.25, 0.25, 0.75, 0.75},
		`[100, 200, 300, 400]`:     {0.1, 0.2, 0.3, 0.4},
		`[500, 500, 500, 500]`:     {0.49, 0.49, 0.51, 0.51}, // a point: what's around it
		`[0, 990, 5, 1000]`:        {0, 0.98, 0.02, 1},
	} {
		p, given, err := lookPartOf(json.RawMessage(raw))
		if err != nil || !given || p.words() != want.words() {
			t.Errorf("%s: %s, given %v, %v; want %s", raw, p.words(), given, err, want.words())
		}
	}
	for _, raw := range []string{``, `null`, `""`, `[]`, `{}`, `[0, 0, 1000, 1000]`, `[0, 0, 1, 1]`, `[5, 0, 1000, 990]`} { // all of it
		if _, given, err := lookPartOf(json.RawMessage(raw)); given || err != nil {
			t.Errorf("%q: given %v, %v", raw, given, err)
		}
	}
	for _, raw := range []string{`[1, 2, 3]`, `[0, 0, 2000, 500]`, `[-100, 0, 500, 500]`, `"the number on the car"`, `{"left": 500}`, `true`} {
		if _, given, err := lookPartOf(json.RawMessage(raw)); given || err == nil || !strings.Contains(err.Error(), "[left, top, right, bottom]") {
			t.Errorf("%s: given %v, %v", raw, given, err)
		}
	}
}

// quarters is a picture whose quarters are red, green, blue and white, from the upper left on.
func quarters(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i, c := range []color.NRGBA{{220, 0, 0, 255}, {0, 200, 0, 255}, {0, 0, 220, 255}, {250, 250, 250, 255}} {
		x, y := i%2*w/2, i/2*h/2
		draw.Draw(img, image.Rect(x, y, x+w/2, y+h/2), image.NewUniform(c), image.Point{}, draw.Src)
	}
	return img
}

// partApp is a chat with a folder, of a model that sees, and what its last look showed it.
func partApp(t *testing.T) (a *App, ts *toolSet, folder string, last func() image.Image) {
	t.Helper()
	a, _ = engineApp(t, nil)
	folder = t.TempDir()
	sess := a.sessions.New()
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	ts = &toolSet{app: a, engine: "Fake Flash", folder: folder, set: toolSetPart, sees: true, pictures: a.picturesOf(sess.ID), limit: 1024}
	return a, ts, folder, func() image.Image {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(a.sessions.dir, "files", sess.ID, ts.lastPic.Sum))
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
}

func isColor(img image.Image, fx, fy float64, r, g, b int) bool {
	at := img.At(int(fx*float64(img.Bounds().Dx())), int(fy*float64(img.Bounds().Dy())))
	cr, cg, cb, _ := at.RGBA()
	near := func(a uint32, b int) bool { d := int(a>>8) - b; return d > -20 && d < 20 }
	return near(cr, r) && near(cg, g) && near(cb, b)
}

func savePNG(t *testing.T, file string, img image.Image) {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A part of a picture is shown as large as all of it would be, and says where it is and how much larger that makes it.
func TestAModelLooksCloserAtAPicture(t *testing.T) {
	_, ts, folder, last := partApp(t)
	savePNG(t, filepath.Join(folder, "map.png"), quarters(4000, 2000))
	res, shown, bad := toolCall(t, ts, "look_at", `{"path": "map.png"}`)
	if bad || !strings.HasSuffix(res, "shown to you at 1024 × 512 pixels. Small details may be lost at that size: look_at with part shows a part of it larger.") || shown != "Looked at `map.png`" {
		t.Errorf("all of it: %q (%s)", res, shown)
	}
	res, shown, bad = toolCall(t, ts, "look_at", `{"path": "map.png", "part": [500, 0, 1000, 500]}`)
	if want := "Above is a part of `map.png`: 500 to 1000 across and 0 to 500 down, shown to you at 1024 × 512 pixels, about 2 times as large as in a look at all of it. " +
		"For another part, count across and down all of it again, not this one."; bad || res != want || shown != "Looked closer at `map.png`" {
		t.Errorf("a quarter: %q (%s)", res, shown)
	}
	if img := last(); !isColor(img, 0.1, 0.1, 0, 200, 0) || !isColor(img, 0.9, 0.9, 0, 200, 0) {
		t.Error("the upper right quarter isn't what was shown")
	}
	toolCall(t, ts, "look_at", `{"path": "map.png", "region": "[400, 250, 900, 750]"}`) // by another name, as a string
	if img := last(); !isColor(img, 0.1, 0.1, 220, 0, 0) || !isColor(img, 0.9, 0.1, 0, 200, 0) || !isColor(img, 0.1, 0.9, 0, 0, 220) || !isColor(img, 0.9, 0.9, 250, 250, 250) {
		t.Error("the part round the middle isn't what was shown")
	}
	if res, _, _ := toolCall(t, ts, "look_at", `{"path": "map.png", "part": [500, 0, 1000, 500]}`); !strings.Contains(res, "was shown to you earlier in this reply") {
		t.Errorf("the same part again: %q", res)
	}
	if res, shown, bad := toolCall(t, ts, "look_at", `{"path": "map.png", "part": "the car"}`); !bad || !strings.HasPrefix(res, "Not looked at: part is [left, top, right, bottom]") || shown != "Couldn't look at `map.png`" {
		t.Errorf("no part anyone can read: %q (%s)", res, shown)
	}

	if res, _, _ := toolCall(t, ts, "look_at", `{"path": "map.png", "part": [0, 0, 1000, 900]}`); !strings.Contains(res, "pixels, about as large as in a look at all of it.") {
		t.Errorf("nearly all of it: %q", res)
	}

	// A small one is made larger, four times at most; one that's no larger than its copy says nothing of parts.
	savePNG(t, filepath.Join(folder, "small.png"), quarters(400, 400))
	if res, _, _ := toolCall(t, ts, "look_at", `{"path": "small.png"}`); strings.Contains(res, "part") {
		t.Errorf("a small picture: %q", res)
	}
	if res, _, _ := toolCall(t, ts, "look_at", `{"path": "small.png", "part": [0, 0, 250, 250]}`); !strings.Contains(res, "shown to you at 416 × 416 pixels, about 4 times as large") {
		t.Errorf("a part of a small one: %q", res)
	}

	// A photo its camera turned: the part is of the photo as it shows. This one shows with blue at its upper left.
	turned := jpegTurned(t, 1600, 1200)
	var b bytes.Buffer
	if err := jpeg.Encode(&b, quarters(1600, 1200), &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	seg := turned[2 : 4+int(turned[4])<<8+int(turned[5])]
	os.WriteFile(filepath.Join(folder, "photo.jpg"), append(append(append([]byte{}, b.Bytes()[:2]...), seg...), b.Bytes()[2:]...), 0o644)
	toolCall(t, ts, "look_at", `{"path": "photo.jpg"}`)
	whole := last()
	toolCall(t, ts, "look_at", `{"path": "photo.jpg", "part": "top left"}`)
	if img := last(); whole.Bounds().Dy() <= whole.Bounds().Dx() || !isColor(whole, 0.1, 0.1, 0, 0, 220) || !isColor(img, 0.1, 0.1, 0, 0, 220) || !isColor(img, 0.9, 0.9, 0, 0, 220) {
		t.Errorf("a turned photo: %v, and its part %v", whole.Bounds(), img.Bounds())
	}
	if _, _, _, err := partPicture(context.Background(), filepath.Join(folder, "small.png"), fileFacts{Format: "PNG", Width: 1 << 15, Height: 1 << 15}, lookPart{0, 0, 0.5, 0.5}, t.TempDir()); err == nil || !strings.Contains(err.Error(), "too big") {
		t.Errorf("a picture too big to read whole: %v", err)
	}
}

// What's made larger has no steps in it: between two pixels lie the colours between theirs, see-through ones counted out.
func TestASmallPartIsEnlargedSmoothly(t *testing.T) {
	two := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	two.SetNRGBA(0, 0, color.NRGBA{0, 0, 0, 255})
	two.SetNRGBA(1, 0, color.NRGBA{200, 200, 200, 255})
	big := enlarge(two, 8, 4)
	was := -1
	for x := range 8 {
		is := int(big.NRGBAAt(x, 2).R)
		if x > 1 && x < 7 && is <= was || is < was {
			t.Errorf("at %d it's %d, after %d", x, is, was)
		}
		was = is
	}
	if a, b := big.NRGBAAt(0, 0), big.NRGBAAt(7, 3); a.R != 0 || b.R != 200 || big.Bounds().Dx() != 8 || big.Bounds().Dy() != 4 {
		t.Errorf("from %v to %v in %v", a, b, big.Bounds())
	}
	two.SetNRGBA(0, 0, color.NRGBA{}) // nothing there
	if mid := enlarge(two, 8, 1).NRGBAAt(3, 0); mid.R != 200 || mid.A == 0 || mid.A == 255 {
		t.Errorf("beside nothing it's %v", mid)
	}
	_, ts, folder, last := partApp(t)
	edge := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	draw.Draw(edge, edge.Bounds(), image.NewUniform(color.NRGBA{255, 255, 255, 255}), image.Point{}, draw.Src)
	draw.Draw(edge, image.Rect(0, 0, 25, 100), image.NewUniform(color.NRGBA{0, 0, 0, 255}), image.Point{}, draw.Src)
	savePNG(t, filepath.Join(folder, "edge.png"), edge)
	toolCall(t, ts, "look_at", `{"path": "edge.png", "part": [0, 0, 500, 500]}`)
	img, greys := last(), 0
	for x := range img.Bounds().Dx() {
		if r, _, _, _ := img.At(x, img.Bounds().Dy()/2).RGBA(); r > 0x4000 && r < 0xc000 {
			greys++
		}
	}
	if greys == 0 {
		t.Error("the edge in it is a step still")
	}
}

// A page of a PDF is drawn as large as the part needs. An older chat's look_at says nothing of parts.
func TestAModelLooksCloserAtAPage(t *testing.T) {
	a, ts, folder, last := partApp(t)
	pdfHelperIn(t, a.dataDir)
	os.WriteFile(filepath.Join(folder, "spec.pdf"), linesPDF([]string{"The excavator digs a trench"}, []string{"Grease the pins every ten hours"}), 0o644)
	res, _, bad := toolCall(t, ts, "look_at", `{"path": "spec.pdf", "page": 2}`)
	if bad || !strings.HasSuffix(res, "Small writing may not be readable at that size: read_file gives the page's words, and look_at with part shows a part of the page larger.") {
		t.Errorf("all of the page: %q", res)
	}
	dark := func(img image.Image) (n int) {
		for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
			for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
				if r, _, _, _ := img.At(x, y).RGBA(); r < 0x8000 {
					n++
				}
			}
		}
		return n
	}
	before := dark(last())
	res, shown, bad := toolCall(t, ts, "look_at", `{"path": "spec.pdf", "page": 2, "part": [0, 0, 500, 250]}`)
	if want := "Above is a part of page 2 of `spec.pdf`: 0 to 500 across and 0 to 250 down, shown to you at 1024 × 672 pixels, about 2.5 times as large as in a look at all of it. " +
		"For another part, count across and down all of it again, not this one."; bad || res != want || shown != "Looked closer at page 2 of `spec.pdf`" {
		t.Errorf("a part of the page: %q (%s)", res, shown)
	}
	if after := dark(last()); after < 3*before { // the same words, 2.5 times as large each way
		t.Errorf("its writing is %d dark pixels, and was %d in all of the page", after, before)
	}
	old := *ts
	old.set, old.shown = toolSetDesk, nil
	if res, _, _ := toolCall(t, &old, "look_at", `{"path": "spec.pdf", "page": 1}`); !strings.HasSuffix(res, "read_file gives the page's words.") {
		t.Errorf("an older chat: %q", res)
	}
	if res, _, bad := toolCall(t, ts, "look_at", `{"path": "spec.pdf", "page": 2, "part": [1, 2]}`); !bad || !strings.HasPrefix(res, "Not looked at: part is") {
		t.Errorf("no part anyone can read: %q", res)
	}
}

// A model that can't see has the vision model look at that part.
func TestTheVisionModelLooksCloser(t *testing.T) {
	a, _, e := toolApp(t, nil)
	defer func(f func() (int64, bool)) { freeBesideEngineNow = f }(freeBesideEngineNow)
	freeBesideEngineNow = func() (int64, bool) { return 64 << 30, true }
	folder := t.TempDir()
	savePNG(t, filepath.Join(folder, "map.png"), quarters(4000, 2000))
	ts := &toolSet{app: a, engine: "Fake Flash", folder: folder, set: toolSetPart}
	res, shown, bad := toolCall(t, ts, "look_at", `{"path": "map.png", "part": [500, 0, 1000, 500], "question": "Which colour?"}`)
	if bad || !strings.HasPrefix(res, "qwen3.8:27b, a vision model on this computer, looked at a part of `map.png` (") || !strings.Contains(res, "; 500 to 1000 across and 0 to 500 down, shown to it larger) and answered:") ||
		shown != "Looked closer at `map.png`: Which colour?" {
		t.Errorf("%q (%s)", res, shown)
	}
	e.mu.Lock()
	if p := e.prompts[len(e.prompts)-1]; !strings.HasPrefix(p, "Which colour?") {
		t.Errorf("asked %q", p)
	}
	e.mu.Unlock()
	// A page is drawn larger for it, twice as large at most.
	pdfHelperIn(t, a.dataDir)
	os.WriteFile(filepath.Join(folder, "spec.pdf"), linesPDF([]string{"The excavator digs a trench"}), 0o644)
	for part, drawn := range map[string]string{"[0, 0, 800, 800]": "1,978 × 2,560", "[0, 0, 100, 100]": "3,165 × 4,096"} {
		if res, _, bad := toolCall(t, ts, "look_at", `{"path": "spec.pdf", "page": 1, "part": `+part+`, "question": "What does it say?"}`); bad || !strings.Contains(res, "(a page of a PDF of 1 page, drawn at "+drawn+"; ") {
			t.Errorf("part %s of a page: %q", part, res)
		}
	}
}

// A kind of picture only macOS can read here (a photo from a phone, a TIFF) is read large enough for its details too.
func TestAModelLooksCloserAtAPictureOnlyMacOSReads(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("sips is macOS's")
	}
	_, ts, folder, last := partApp(t)
	lines := image.NewNRGBA(image.Rect(0, 0, 3000, 1500))
	draw.Draw(lines, lines.Bounds(), image.NewUniform(color.NRGBA{255, 255, 255, 255}), image.Point{}, draw.Src)
	for x := 0; x < 3000; x += 4 { // two pixels wide each: hardly more than grey in a copy 1,024 pixels across
		draw.Draw(lines, image.Rect(x, 0, x+2, 1500), image.NewUniform(color.NRGBA{0, 0, 0, 255}), image.Point{}, draw.Src)
	}
	savePNG(t, filepath.Join(folder, "lines.png"), lines)
	if out, err := exec.Command(sipsPath, "-s", "format", "tiff", filepath.Join(folder, "lines.png"), "--out", filepath.Join(folder, "lines.tiff")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	contrast := func() int {
		img, lo, hi := last(), uint32(0xffff), uint32(0)
		for x := 100; x < 200; x++ {
			r, _, _, _ := img.At(x, 100).RGBA()
			lo, hi = min(lo, r), max(hi, r)
		}
		return int(hi-lo) >> 8
	}
	toolCall(t, ts, "look_at", `{"path": "lines.tiff"}`)
	whole := contrast()
	if res, _, bad := toolCall(t, ts, "look_at", `{"path": "lines.tiff", "part": [0, 0, 200, 400]}`); bad || contrast() < whole+80 {
		t.Errorf("its lines have a contrast of %d closer, and of %d in all of it: %q", contrast(), whole, res)
	}
}

// Set 14 is set 13 but for look_at, and for what read_url and download_file say of PDFs, fixed from its first release by
// its hash; a chat that began with 13 keeps it.
func TestToolSetFourteen(t *testing.T) {
	if toolSetVersion != toolSetPart || newChatSet != toolSetPart {
		t.Fatal("new chats don't get set 14")
	}
	lines := func(b json.RawMessage) []string { return strings.Split(string(b), "\n") }
	for which, k := range map[string]toolKit{"full": {}, "seeing": {sees: true}, "short": {short: true}} {
		was, is := k, k
		was.set, is.set = toolSetDesk, toolSetPart
		a, b := lines(was.defs()), lines(is.defs())
		if len(a) != len(b) || strings.Join(was.list(), " ") != strings.Join(is.list(), " ") {
			t.Fatalf("%s: %d tools, and set 13 has %d", which, len(b), len(a))
		}
		for i := range a {
			if name := toolOfDef(a[i]); (a[i] != b[i]) != slices.Contains([]string{"look_at", "read_url", "download_file"}, name) {
				t.Errorf("%s: %s changed: %v", which, name, a[i] != b[i])
			}
			if toolOfDef(a[i]) == "read_url" && !strings.Contains(b[i], "PDF") || toolOfDef(a[i]) == "download_file" && !strings.Contains(b[i], "a PDF, use read_url") {
				t.Errorf("%s: nothing of PDFs in %s", which, b[i])
			}
		}
		var defs []deskDef
		if err := json.Unmarshal(is.defs(), &defs); err != nil {
			t.Errorf("%s: %v", which, err)
		}
	}
	s := EngineSpec{Name: "Fake Flash"}
	note := func(set int, sees, short bool) string {
		return s.noteFor(toolKit{set: set, sees: sees, short: short}, true, "FACTS", []string{"- platformer: a game"}, "NOTES")
	}
	for name, c := range map[string][2]string{
		"full definitions":    {sha(string(engineToolDefsPart)), "197d2abd82e4c3fcf5ac97aa2f559f8ea75e17f55fc45f342536a3b01231b677"},
		"seeing definitions":  {sha(string(engineToolDefsSeesPart)), "678f2d3e88d2553988b2a935817ca7a2c78f3a6150e50e7f3a2793e06d97ce67"},
		"short definitions":   {sha(string(deskShortDefsPart)), "57af67599d8400bd234f346bea253a733743c5eb63a7c07559fc21338f4d353f"},
		"full note":           {sha(note(toolSetPart, false, false)), "c5ba93ad61d445bd736c38e63a42aa42a406de3488e43b5b0ab3a95f10aa47c3"},
		"seeing note":         {sha(note(toolSetPart, true, false)), "eabedff5c7f1e4aba97598b8d1c269ac7c601bb79a578dd4df85a992e59fb2f6"},
		"short note, as 13's": {sha(note(toolSetPart, false, true)), sha(note(toolSetDesk, false, true))},
	} {
		if c[0] != c[1] {
			t.Errorf("set 14's %s changed: %s", name, c[0])
		}
	}
	for _, sees := range []bool{false, true} {
		n := note(toolSetPart, sees, false)
		if toolSetOfNote(n) != toolSetPart || noteSees(n) != sees || !strings.Contains(n, "part") || toolSetOfNote(note(toolSetDesk, sees, false)) != toolSetDesk {
			t.Errorf("seeing %v: its note reads as set %d", sees, toolSetOfNote(n))
		}
		// Chimera 1.2.0 has saved the chat since, and dropped what it doesn't know.
		var st ChatStart
		b, _ := json.Marshal(map[string]any{"note": n, "tools": toolSetSite})
		if err := json.Unmarshal(b, &st); err != nil || st.Tools != toolSetPart || st.Short {
			t.Errorf("saved by 1.2.0: set %d, short %v, %v", st.Tools, st.Short, err)
		}
	}
}
