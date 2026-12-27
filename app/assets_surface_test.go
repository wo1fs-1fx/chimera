package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// seams is how much a picture jumps where it meets itself, left to right and top to bottom, against how much
// neighbours differ inside it: about 1 where nobody can see a seam.
func seams(img image.Image) (across, down float64) {
	b := img.Bounds()
	at := func(x, y int) (r, g, bl float64) {
		c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
		return float64(c.R), float64(c.G), float64(c.B)
	}
	apart := func(x, y, u, v int) float64 {
		a1, a2, a3 := at(x, y)
		b1, b2, b3 := at(u, v)
		return math.Abs(a1-b1) + math.Abs(a2-b2) + math.Abs(a3-b3)
	}
	w, h := b.Dx(), b.Dy()
	var inX, inY float64
	for y := range h {
		across += apart(0, y, w-1, y) / float64(h)
		for x := 1; x < w; x++ {
			inX += apart(x, y, x-1, y) / float64(h*(w-1))
		}
	}
	for x := range w {
		down += apart(x, 0, x, h-1) / float64(w)
		for y := 1; y < h; y++ {
			inY += apart(x, y, x, y-1) / float64(w*(h-1))
		}
	}
	in := (inX + inY) / 2
	return across / in, down / in
}

// bricks is a wall as a picture tool draws one: rows of bricks in several colours, cut off anywhere at the edges, and
// lighter on one side.
func bricks(w, h, long, high int) *image.NRGBA {
	r := rand.New(rand.NewSource(7))
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Rect, image.NewUniform(color.NRGBA{200, 190, 175, 255}), image.Point{}, draw.Src)
	for row := -1; row*high < h; row++ {
		for i := -1; i*long < w+long; i++ {
			x0, y0 := i*long+(row&1)*long/2+17, row*high+11
			k := 0.75 + 0.4*r.Float64()
			draw.Draw(img, image.Rect(x0+3, y0+3, x0+long-3, y0+high-3), image.NewUniform(color.NRGBA{uint8(170 * k), uint8(80 * k), uint8(60 * k), 255}), image.Point{}, draw.Src)
		}
	}
	for y := range h {
		for x := range w {
			c := img.NRGBAAt(x, y)
			k := 0.85 + 0.3*float64(x)/float64(w) + 0.04*r.Float64()
			img.SetNRGBA(x, y, color.NRGBA{uint8(min(255, float64(c.R)*k)), uint8(min(255, float64(c.G)*k)), uint8(min(255, float64(c.B)*k)), 255})
		}
	}
	return img
}

// speckled is stone: nothing in it repeats.
func speckled(w, h int) *image.NRGBA {
	r := rand.New(rand.NewSource(3))
	small := image.NewNRGBA(image.Rect(0, 0, w/8, h/8))
	for i := range small.Pix {
		small.Pix[i] = uint8(90 + r.Intn(90))
	}
	for i := 3; i < len(small.Pix); i += 4 {
		small.Pix[i] = 255
	}
	return enlarge(small, w, h)
}

// A picture tool's surface doesn't meet itself at its edges, and does once Chimera is through with it: a pattern goes on
// over the edge in its own step, and no side is lighter.
func TestASurfacesEdgesMeet(t *testing.T) {
	for _, c := range []struct {
		what string
		img  *image.NRGBA
	}{{"bricks", bricks(512, 512, 74, 31)}, {"wide bricks", bricks(640, 480, 150, 60)}, {"stone", speckled(512, 512)}, {"bricks that climb a little", climbing(bricks(512, 600, 74, 31), 512, 512, 0.04)}} {
		before, _ := seams(c.img)
		out, every := meetItself(c.img)
		if b := out.Bounds(); b.Dx() != b.Dy() || b.Dx() < 200 || b.Dx() > surfaceMost {
			t.Errorf("%s: %v", c.what, b)
		}
		x, y := seams(out)
		if x > 1.6 || y > 1.6 || c.what != "stone" && before < 2 {
			t.Errorf("%s: the seams are %.2f and %.2f times as rough as the rest (%.2f before)", c.what, x, y, before)
		}
		if every < 0.4 || every > 2.2 {
			t.Errorf("%s: one repeat is %.2f of what was drawn", c.what, every)
		}
		// as light on the left as on the right
		var l, r float64
		b := out.Bounds()
		for yy := range b.Dy() {
			for xx := range b.Dx() / 4 {
				l += float64(out.NRGBAAt(xx, yy).R)
				r += float64(out.NRGBAAt(b.Dx()-1-xx, yy).R)
			}
		}
		if k := l / r; k < 0.94 || k > 1.06 {
			t.Errorf("%s: the left is %.2f times as light as the right", c.what, k)
		}
	}
	// What's kept of a pattern is a whole number of its steps, to the point, and it isn't pulled out of shape.
	for _, c := range [][4]int{{512, 512, 75, 33}, {640, 480, 150, 60}, {900, 300, 75, 33}} {
		out, every := meetItself(bricks(c[0], c[1], c[2], c[3]))
		cells := every * every * float64(c[0]*c[1]) / float64(c[2]*c[3]*2) // two rows are one step
		if math.Abs(cells-math.Round(cells)) > 0.02 {
			t.Errorf("%v: %.3f steps are kept", c, cells)
		}
		if out.Rect.Dx() != out.Rect.Dy() {
			t.Errorf("%v: it isn't square: %v", c, out.Rect)
		}
	}
	for _, c := range [][3]int{{450, 396, 512}, {825, 264, 900}, {264, 825, 900}, {600, 480, 640}, {900, 330, 1024}, {700, 700, 1024}} {
		nx, ny := laidOut(c[0], c[1], c[2])
		if k := float64(nx*c[0]) / float64(ny*c[1]); k < 0.79 || k > 1.27 || nx*ny > 6 {
			t.Errorf("%v is laid out %d by %d, which is %.2f times as wide as high", c, nx, ny, k)
		}
	}
	if _, _, _, err := surfaceDrawn([]byte("no picture")); err == nil {
		t.Error("what's no picture made a surface")
	}
	if _, _, _, err := surfaceDrawn(encodedPNG(t, speckled(40, 40))); err == nil {
		t.Error("a tiny one did")
	}
}

// A picture tool that draws one sheet of a stuff on white doesn't give what's covered with it white stripes; a pattern
// whose ground is one tone, joints between tiles and a thing on a ground stay as they are.
func TestAMarginRoundASurfaceIsCutOff(t *testing.T) {
	white := image.NewUniform(color.NRGBA{253, 254, 252, 255})
	on := func(w, h int, put func(img *image.NRGBA)) *image.NRGBA {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.Draw(img, img.Rect, white, image.Point{}, draw.Src)
		put(img)
		return img
	}
	sheet := on(512, 512, func(img *image.NRGBA) {
		draw.Draw(img, image.Rect(56, 60, 456, 452), image.NewUniform(color.NRGBA{40, 30, 20, 255}), image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(60, 64, 452, 448), speckled(400, 400), image.Point{}, draw.Src)
	})
	colour, _, every, err := surfaceDrawn(encodedPNG(t, sheet))
	if err != nil {
		t.Fatal(err)
	}
	img, _, err := image.Decode(bytes.NewReader(colour))
	if err != nil {
		t.Fatal(err)
	}
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			if c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA); min(c.R, c.G, c.B) > 215 || max(c.R, c.G, c.B) < 60 {
				t.Fatalf("there's still some of the white round it, or of the sheet's own edge, at %d, %d: %v", x, y, c)
			}
		}
	}
	if every < 0.35 || every > 0.76 {
		t.Errorf("a repeat of it is %.2f of the picture: the sheet was three quarters of it", every)
	}
	// a thin white rim, as gold had one; a joint as thin, of another tone, is a slab's
	rim := func(c color.NRGBA) *image.NRGBA {
		return on(512, 512, func(img *image.NRGBA) {
			draw.Draw(img, img.Rect, image.NewUniform(c), image.Point{}, draw.Src)
			draw.Draw(img, image.Rect(12, 12, 500, 500), speckled(496, 496), image.Point{}, draw.Src)
		})
	}
	if cut, part := withoutMargin(rim(color.NRGBA{254, 252, 253, 255})); part > 0.94 || part < 0.85 || cut.Bounds().Min.X < 12 || cut.Bounds().Max.X > 500 {
		t.Errorf("a thin white rim is left: %v, %.2f", cut.Bounds(), part)
	}
	if cut, part := withoutMargin(rim(color.NRGBA{60, 58, 52, 255})); part != 1 {
		t.Errorf("a slab lost its joint: %v, %.2f", cut.Bounds(), part)
	}
	made := materialFiles(t)
	made[2].Data = encodedPNG(t, sheet)
	if c, also, err := surfaceMade(made); c != nil || also != nil || err != nil {
		t.Error("a texture tool's sheet on white is taken with its white:", len(c), len(also), err)
	}
	for what, img := range map[string]image.Image{
		"dots on white": on(512, 512, func(img *image.NRGBA) {
			for y := 24; y < 480; y += 40 {
				for x := 24; x < 480; x += 40 {
					draw.Draw(img, image.Rect(x, y, x+20, y+20), image.NewUniform(color.NRGBA{200, 20, 30, 255}), image.Point{}, draw.Src)
				}
			}
		}),
		"tiles with a joint": on(512, 512, func(img *image.NRGBA) {
			for y := 4; y < 508; y += 126 {
				for x := 4; x < 508; x += 126 {
					draw.Draw(img, image.Rect(x, y, x+122, y+122), image.NewUniform(color.NRGBA{60, 90, 140, 255}), image.Point{}, draw.Src)
				}
			}
		}),
		"a ball on white": on(512, 512, func(img *image.NRGBA) {
			draw.Draw(img, image.Rect(190, 190, 320, 320), image.NewUniform(color.NRGBA{60, 90, 140, 255}), image.Point{}, draw.Src)
		}),
		"plain white": on(300, 200, func(*image.NRGBA) {}), "bricks": bricks(512, 512, 75, 33), "speckles": speckled(400, 300),
	} {
		if cut, part := withoutMargin(img); part != 1 || cut.Bounds() != img.Bounds() {
			t.Errorf("%s lost what's no margin: %v of %v is left", what, cut.Bounds(), img.Bounds())
		}
	}
}

// climbing is a part of img whose rows go down by so much a point.
func climbing(img *image.NRGBA, w, h int, by float64) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			out.SetNRGBA(x, y, img.NRGBAAt(x, y+int(by*float64(x)+0.5)))
		}
	}
	return out
}

func encodedPNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	b, err := encodePNG(img)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Its relief: what's plain is flat, and what's lighter stands out, with the slopes the way three.js and Blender have them.
func TestADrawnSurfaceGetsARelief(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	draw.Draw(img, img.Rect, image.NewUniform(color.NRGBA{90, 90, 90, 255}), image.Point{}, draw.Src)
	relief, rough := reliefOf(img)
	if c := relief.NRGBAAt(100, 100); c != (color.NRGBA{128, 128, 255, 255}) {
		t.Errorf("a plain one isn't flat: %v", c)
	}
	draw.Draw(img, image.Rect(100, 100, 156, 156), image.NewUniform(color.NRGBA{170, 170, 170, 255}), image.Point{}, draw.Src)
	relief, rough = reliefOf(img)
	left, right, top, foot := relief.NRGBAAt(100, 128), relief.NRGBAAt(155, 128), relief.NRGBAAt(128, 100), relief.NRGBAAt(128, 155)
	if left.R > 110 || right.R < 146 || top.G < 146 || foot.G > 110 || relief.NRGBAAt(128, 128).B < 240 {
		t.Errorf("a stone that stands out slopes the wrong way: left %v, right %v, top %v, foot %v", left, right, top, foot)
	}
	if shade, _ := rough(97, 128); shade > 0.97 {
		t.Errorf("there's no shade beside it: %.2f", shade)
	}
	if shade, r := rough(128, 128); shade < 0.99 || r < 0.5 || r > 1 {
		t.Errorf("on it: shade %.2f, roughness %.2f", shade, r)
	}
}

// materialFiles is what a tool for materials gives back.
func materialFiles(t *testing.T) []StepFile {
	plain := func(c color.Color) []byte {
		img := image.NewNRGBA(image.Rect(0, 0, 80, 80))
		draw.Draw(img, img.Rect, image.NewUniform(c), image.Point{}, draw.Src)
		return encodedPNG(t, img)
	}
	return []StepFile{{Name: "slabs-lit.jpg", Data: []byte("x")}, {Name: "slabs.png", Data: plain(color.NRGBA{9, 9, 9, 255})}, {Name: "slabs-basecolor.png", Data: plain(color.NRGBA{120, 110, 100, 255})},
		{Name: "slabs-normal.png", Data: plain(color.NRGBA{100, 140, 250, 255})}, {Name: "slabs-height.png", Data: plain(color.Gray{77})}, {Name: "slabs-roughness.png", Data: plain(color.Gray{200})}, {Name: "slabs-ao.png", Data: plain(color.Gray{240})}}
}

func TestATextureToolsFilesBecomeAMaterial(t *testing.T) {
	colour, also, err := surfaceMade(materialFiles(t))
	if err != nil || len(also) != 2 || also[0].End != reliefEnd || also[1].End != roughEnd {
		t.Fatal(err, also)
	}
	near := func(b []byte, want [3]int) bool {
		img, _, err := image.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		c := color.NRGBAModel.Convert(img.At(40, 40)).(color.NRGBA)
		return max(absInt(int(c.R)-want[0]), absInt(int(c.G)-want[1]), absInt(int(c.B)-want[2])) < 6
	}
	if !near(colour, [3]int{120, 110, 100}) || !near(also[0].Data, [3]int{100, 140, 250}) || !near(also[1].Data, [3]int{240, 200, 0}) {
		t.Error("the colours, the relief, or the shade and roughness aren't the tool's")
	}
	if _, err := jpeg.Decode(bytes.NewReader(colour)); err != nil {
		t.Error("its colours are no JPEG:", err)
	}
	for n, what := range map[int]string{2: "a picture alone", 3: "colours without a relief"} {
		if _, _, err := surfaceMade(materialFiles(t)[:n]); err == nil {
			t.Error(what + " passed for a material")
		}
	}
}

// Which Head is one for materials: it says so, and it works from words.
func TestAHeadForMaterialsSaysSo(t *testing.T) {
	tool := PluginInfo{ID: "game-textures", Have: true, TaskKinds: []string{"texture-generation"}, OptionalInput: true, Accepts: []string{"image/png"}, Produces: []string{"image/png", "model/gltf-binary"}}
	for what, c := range map[string]struct {
		mod func(*PluginInfo)
		yes bool
	}{
		"as it is": {func(p *PluginInfo) {}, true},
		"it says so among its caps": {func(p *PluginInfo) {
			p.TaskKinds, p.Caps = []string{"image-generation"}, []string{"texture-generation"}
		}, true},
		"it takes no picture at all":      {func(p *PluginInfo) { p.OptionalInput, p.Accepts = false, nil }, true},
		"it needs a picture to work from": {func(p *PluginInfo) { p.OptionalInput = false }, false},
		"it can't run here":               {func(p *PluginInfo) { p.Have = false }, false},
		"it draws pictures":               {func(p *PluginInfo) { p.TaskKinds = []string{"image-generation"} }, false},
		"it gives a 3D model and no maps": {func(p *PluginInfo) { p.Produces = []string{"model/gltf-binary"} }, false},
	} {
		p := tool
		if c.mod(&p); surfaceHead(p) != c.yes {
			t.Errorf("%s: %v", what, !c.yes)
		}
	}
}

// The user's, Dec 26 2026: what repeats always goes to the tool for materials. The others help when too many wait for it,
// or when it can't.
func TestSurfacesGoToTheToolForMaterials(t *testing.T) {
	studio := assetMaker{Name: "Studio", Image: "zimage", Surface: "materials"}
	fx4 := assetMaker{Device: "d4", Name: "FX4", Image: "comfy"}
	type call struct{ on, head, words string }
	make := func(makers []assetMaker, asks []assetAsk, mod func(*assetRun), fails func(call) error) (jobs []*assetJob, calls []call) {
		var mu sync.Mutex
		r := &assetRun{makers: makers, run: func(ctx context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error) {
			c := call{m.Name, head, string(input)}
			mu.Lock()
			calls = append(calls, c)
			mu.Unlock()
			if fails != nil {
				if err := fails(c); err != nil {
					return nil, "", err
				}
			}
			if head == "materials" {
				return materialFiles(t), "", nil
			}
			return []StepFile{{Name: "p.png", Data: encodedPNG(t, bricks(256, 256, 50, 24))}}, "", nil
		}}
		if mod != nil {
			mod(r)
		}
		jobs = r.Make(context.Background(), asks)
		for _, j := range jobs {
			if j.err != nil {
				t.Errorf("%s: %v", j.made.Name, j.err)
			} else if len(j.made.Also) != 2 || j.made.MIME != "image/jpeg" || len(j.made.Data) == 0 {
				t.Errorf("%s came without its files: %s, %d, %d bytes", j.made.Name, j.made.MIME, len(j.made.Also), len(j.made.Data))
			}
		}
		return jobs, calls
	}
	floor, wall := assetAsk{Name: "floor", Kind: kindGround, Look: "Worn grey slabs.", Size: 4}, assetAsk{Name: "wall", Kind: kindWall, Look: "old red bricks", Size: 3}
	_, calls := make([]assetMaker{studio, fx4}, []assetAsk{floor, wall}, nil, nil)
	if len(calls) != 2 || calls[0].head != "materials" || calls[1].head != "materials" || !strings.Contains(calls[0].words+calls[1].words, `"Worn grey slabs"`) {
		t.Errorf("two surfaces: %+v", calls)
	}
	// its tool fails: a picture tool draws it
	jobs, calls := make([]assetMaker{studio}, []assetAsk{wall}, nil, func(c call) error {
		if c.head == "materials" {
			return errors.New("out of memory")
		}
		return nil
	})
	if len(calls) != 2 || calls[1].head != "zimage" || !strings.Contains(calls[1].words, "seen exactly from the front") || jobs[0].made.Facts.Every == 0 {
		t.Errorf("after a failure: %+v, every %v", calls, jobs[0].made.Facts.Every)
	}
	// it gives a picture and no maps: that one is worked on here
	jobs, calls = make([]assetMaker{studio}, []assetAsk{wall}, func(r *assetRun) {
		run := r.run
		r.run = func(ctx context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error) {
			files, said, err := run(ctx, m, head, input, progress)
			if head == "materials" {
				files = []StepFile{{Name: "wall.png", Data: encodedPNG(t, bricks(256, 256, 50, 24))}}
			}
			return files, said, err
		}
	}, nil)
	if len(calls) != 1 || calls[0].head != "materials" || jobs[0].made.Facts.Every == 0 {
		t.Errorf("a picture without its maps: %+v, every %v", calls, jobs[0].made.Facts.Every)
	}
	// no such tool anywhere
	if _, calls = make([]assetMaker{fx4}, []assetAsk{floor}, nil, nil); len(calls) != 1 || calls[0].head != "comfy" || !strings.Contains(calls[0].words, "Top-down photo of Worn grey slabs") {
		t.Errorf("with picture tools only: %+v", calls)
	}
	// an engine writes here: the tool runs beside it when there's room, else the picture is drawn elsewhere
	for _, room := range []bool{true, false} {
		_, calls = make([]assetMaker{studio, fx4}, []assetAsk{floor}, func(r *assetRun) { r.spare = func() bool { return true }; r.roomy = func() bool { return room } }, nil)
		if want := map[bool]string{true: "materials", false: "comfy"}[room]; len(calls) != 1 || calls[0].head != want {
			t.Errorf("beside an engine, room %v: %+v", room, calls)
		}
	}
	// so many that they'd wait long: the others take some
	r := &assetRun{makers: []assetMaker{studio, fx4}}
	r.setup()
	for i := range 5 {
		s := &assetStep{job: &assetJob{idx: i, made: assetMade{assetAsk: wall}}, kind: "surface", avoid: map[string]bool{}}
		if can := s.canRun(fx4, r); can != (len(r.ready) >= surfacersAhead) {
			t.Errorf("with %d waiting, FX4 may take one: %v", len(r.ready), can)
		}
		r.ready = append(r.ready, s)
	}
	// one the tool for materials has failed at is anybody's at once, also when a second computer is to help with it
	r.ready = nil
	for _, s := range []*assetStep{{plain: true, avoid: map[string]bool{}}, {avoid: map[string]bool{"": true}}} {
		if s.job, s.kind = (&assetJob{made: assetMade{assetAsk: wall}}), "surface"; !s.canRun(fx4, r) {
			t.Errorf("it waits for a tool that couldn't (%+v)", s)
		}
	}
	// taking too long there: one that can only draw it waits ten minutes with that, another tool for materials four
	other := assetMaker{Device: "d1", Name: "FX1", Image: "zimage", Surface: "materials"}
	for _, c := range []struct {
		m     assetMaker
		ago   time.Duration
		plain bool
		takes bool
	}{{fx4, 5 * time.Minute, false, false}, {fx4, 11 * time.Minute, false, true}, {other, 5 * time.Minute, false, true}, {fx4, 5 * time.Minute, true, true}} {
		r := &assetRun{makers: []assetMaker{studio, fx4, other}}
		r.setup()
		s := &assetStep{job: &assetJob{made: assetMade{assetAsk: wall}}, kind: "surface", avoid: map[string]bool{}, began: time.Now().Add(-c.ago), own: !c.plain, plain: c.plain}
		r.going = []*assetStep{s}
		r.mu.Lock()
		got := r.secondLocked(c.m)
		r.mu.Unlock()
		if (got != nil) != c.takes || got != nil && got.plain != c.plain {
			t.Errorf("%s after %s (plain %v): %+v", c.m.Name, c.ago, c.plain, got)
		}
	}
}

// A surface's three files keep together: in the chat's folder under one name, and on the shelf.
func TestASurfaceAndItsFilesKeepTogether(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	one := []assetFile{{reliefEnd, []byte("n1")}, {roughEnd, []byte("r1")}}
	for i, want := range []string{"assets/wall.jpg", "assets/wall.jpg"} { // the same again is the same
		if rel, err := saveAsset(root, "assets/wall.jpg", []byte("c1"), one...); err != nil || rel != want {
			t.Fatalf("%d: %s %v", i, rel, err)
		}
	}
	os.Remove(filepath.Join(root, "assets/wall.jpg"))
	two := []assetFile{{reliefEnd, []byte("n2")}, {roughEnd, []byte("r2")}}
	rel, err := saveAsset(root, "assets/wall.jpg", []byte("c2"), two...) // its relief's place is another's
	if err != nil || rel != "assets/wall-2.jpg" {
		t.Fatalf("%s %v", rel, err)
	}
	for f, want := range map[string]string{"wall-normal.png": "n1", "wall-rough.jpg": "r1", "wall-2.jpg": "c2", "wall-2-normal.png": "n2", "wall-2-rough.jpg": "r2"} {
		if b, err := os.ReadFile(filepath.Join(root, "assets", f)); err != nil || string(b) != want {
			t.Errorf("%s: %q %v", f, b, err)
		}
	}
	if have := assetsInFolder(root); !slices.Equal(have, []string{"assets/wall-2.jpg"}) {
		t.Errorf("a model is told of %v", have)
	}

	s := newShelf(t.TempDir())
	it, err := s.Add(assetMade{assetAsk: assetAsk{Name: "wall", Kind: kindWall, Look: "bricks", Size: 3}, Data: []byte("c"), MIME: "image/jpeg", Also: one, Picture: []byte("p")})
	if err != nil {
		t.Fatal(err)
	}
	also, err := s.With(it)
	if err != nil || len(also) != 2 || string(also[1].Data) != "r1" || it.Thumb != "" {
		t.Fatalf("%v %+v %+v", err, also, it)
	}
	data, thumb, err := s.Use(it)
	if err != nil {
		t.Fatal(err)
	}
	if m, err := offShelf(assetAsk{Name: "mine", Kind: kindWall, Shelf: it.ID}, it, data, thumb, also...); err != nil || len(m.Also) != 2 || m.Size != 3 {
		t.Errorf("off the shelf: %+v %v", m, err)
	}
	if err := s.Remove(it.ID); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(s.dir, "wall*")); len(left) != 0 {
		t.Errorf("left on the shelf: %v", left)
	}
	// one from before, a picture alone, gets the rest
	if m, err := offShelf(assetAsk{Name: "mud"}, shelfItem{ID: "mud-1", Kind: kindGround, Look: "mud", File: "mud-1.png", Size: 4}, encodedPNG(t, speckled(256, 256)), nil); err != nil || len(m.Also) != 2 || m.MIME != "image/jpeg" || m.Facts.Every == 0 {
		t.Errorf("an old one: %v %v %d", err, m.MIME, len(m.Also))
	}
}

func TestWhatAModelIsToldOfSurfaces(t *testing.T) {
	for word, want := range map[string]string{"floor": kindGround, "ground": kindGround, "wall": kindWall, "Material": kindWall, "texture": kindWall, "roof": kindWall, "sky": kindSky, "crate": kindObject} {
		if got := assetKindOf(word); got != want {
			t.Errorf("%s is read as %s", word, got)
		}
	}
	for kind, want := range map[string]bool{kindGround: true, kindWall: true, kindObject: false, kindSky: false} {
		if said := surfacesSaid(map[string]bool{kind: true}); strings.Contains(said, "function surface(") != want {
			t.Errorf("for a %s a game is told %q", kind, said)
		}
	}
	wall := assetAsk{Name: "bricks", Kind: kindWall, Look: "old red bricks", Size: 3}
	if p := assetPath(wall); p != "assets/bricks.jpg" {
		t.Error(p)
	}
	m := assetMade{assetAsk: wall, Path: "assets/bricks-2.jpg", Facts: assetFacts{Every: 0.83}}
	if l := assetLine(m); !strings.Contains(l, "surface('assets/bricks-2', across, up, 2.5)") || !strings.Contains(l, "2.5 m wide and high") {
		t.Error(l)
	}
	if l := plannedLine(wall, "assets/bricks.jpg", characterFacts{}); !strings.Contains(l, "surface('assets/bricks', across, up, 3)") {
		t.Error(l)
	}
	sheet := assetSheet([]assetMade{m, {assetAsk: assetAsk{Name: "floor", Kind: kindGround}, Path: "assets/floor.jpg"}}, nil)
	if n := strings.Count(sheet, "function surface(file, across, up, every)"); n != 1 || strings.Index(sheet, "function surface") > strings.Index(sheet, "Now write the whole game") {
		t.Errorf("the function comes %d times:\n%s", n, sheet)
	}
	if s := assetSheet([]assetMade{{assetAsk: assetAsk{Name: "crate", Kind: kindObject}, Path: "assets/crate.glb"}}, nil); strings.Contains(s, "function surface") {
		t.Error("a game with no surface gets it too")
	}
	for _, end := range []string{reliefEnd, roughEnd} {
		if !strings.Contains(surfaceCode, "map('"+end+"')") {
			t.Errorf("the function doesn't load %s", end)
		}
	}
	if !surfaceHead(PluginInfo{Have: true, TaskKinds: []string{"texture-generation"}, Produces: []string{"image/png"}, Accepts: []string{"image/png"}, OptionalInput: true}) ||
		surfaceHead(PluginInfo{Have: true, TaskKinds: []string{"image-generation"}, Produces: []string{"image/png"}}) || surfaceHead(PluginInfo{TaskKinds: []string{"texture-generation"}, Produces: []string{"image/png"}}) {
		t.Error("which Heads make materials")
	}
}
