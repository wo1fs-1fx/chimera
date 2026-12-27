package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// skyStrip is a strip of sky for a test: light above and dark at its foot, redder to the right, a white square in it.
func skyStrip(t *testing.T, w, h int, square image.Rectangle) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{uint8(40 + 60*x/w), uint8(120 - 80*y/h), uint8(200 - 160*y/h), 255})
		}
	}
	draw.Draw(img, square, image.White, image.Point{}, draw.Src)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A strip of sky becomes one of all directions: its ends meet, overhead and underfoot it's one colour, what's in it keeps
// its shape, and of a picture that isn't wide the lower part is taken.
func TestAStripOfSkyGoesAllRound(t *testing.T) {
	near := func(a, b color.Color, by int) bool {
		r, g, bl, _ := a.RGBA()
		r2, g2, b2, _ := b.RGBA()
		for _, d := range [3]int{int(r>>8) - int(r2>>8), int(g>>8) - int(g2>>8), int(bl>>8) - int(b2>>8)} {
			if d > by || d < -by {
				return false
			}
		}
		return true
	}
	for _, c := range []struct {
		name   string
		w, h   int
		square image.Rectangle
		high   float64 // degrees the strip takes
		cut    int     // rows cut off at its top
	}{
		{"wide", 1536, 640, image.Rect(300, 380, 396, 476), 37.5, 0},
		{"square", 1024, 1024, image.Rect(200, 700, 264, 764), 45, 512},
		{"small", 512, 214, image.Rect(100, 120, 132, 152), 90 * 214 / 512.0, 0},
		{"huge", 4608, 1920, image.Rect(900, 1140, 1188, 1428), 37.5, 0},
	} {
		data, err := skyAround(skyStrip(t, c.w, c.h, c.square))
		if err != nil {
			t.Fatal(c.name, err)
		}
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil || img.Bounds() != image.Rect(0, 0, 4096, 2048) {
			t.Fatal(c.name, err, img.Bounds())
		}
		up, down := img.At(0, 0), img.At(0, 2047)
		for x := 0; x < 4096; x += 97 {
			if !near(img.At(x, 3), up, 4) || !near(img.At(x, 2040), down, 4) {
				t.Fatalf("%s: overhead or underfoot isn't one colour at %d", c.name, x)
			}
		}
		foot := 1024 + 6*2048/180.0    // the row the strip's lower edge lies on
		edge := foot - c.high*2048/180 // and its upper one
		row := func(y float64) int { return int(y) }
		for _, y := range []int{row(edge) - 20, row(edge) + 40, 900, row(foot) - 8} { // its ends meet, and so do the four of them
			for _, x := range [][2]int{{0, 4095}, {1023, 1024}, {100, 2047 - 100}, {700, 2048 + 700}, {900, 4095 - 900}} {
				if !near(img.At(x[0], y), img.At(x[1], y), 12) {
					t.Errorf("%s: %d and %d in row %d are %v and %v", c.name, x[0], x[1], y, img.At(x[0], y), img.At(x[1], y))
				}
			}
		}
		if a, b := img.At(500, row(edge)-3), img.At(500, row(edge)+3); !near(a, b, 10) {
			t.Errorf("%s: an edge shows over the strip: %v and %v", c.name, a, b)
		}
		// The square: where it was, and as wide as it's high.
		box := image.Rectangle{Min: image.Pt(9999, 9999)}
		for y := range 2048 {
			for x := range 1024 {
				if r, g, b, _ := img.At(x, y).RGBA(); r>>8 > 200 && g>>8 > 200 && b>>8 > 200 {
					box.Min.X, box.Min.Y, box.Max.X, box.Max.Y = min(box.Min.X, x), min(box.Min.Y, y), max(box.Max.X, x+1), max(box.Max.Y, y+1)
				}
			}
		}
		k := 1024 / float64(c.w)
		wantX, wantY, side := float64(c.square.Min.X)*k, edge+float64(c.square.Min.Y-c.cut)*k, float64(c.square.Dx())*k
		if math.Abs(float64(box.Min.X)-wantX) > 3 || math.Abs(float64(box.Min.Y)-wantY) > 3 || math.Abs(float64(box.Dx())-side) > 4 || math.Abs(float64(box.Dy())-side) > 4 {
			t.Errorf("%s: the square is at %v, want about %.0f, %.0f and %.0f across", c.name, box, wantX, wantY, side)
		}
	}
	// Over the strip its clouds go on: a dark band just under its upper edge comes again just over it, fainter.
	img, _ := png.Decode(bytes.NewReader(skyStrip(t, 1024, 428, image.Rectangle{})))
	band := image.NewRGBA(img.Bounds())
	draw.Draw(band, band.Rect, img, image.Point{}, draw.Src)
	draw.Draw(band, image.Rect(0, 16, 1024, 24), image.Black, image.Point{}, draw.Src)
	var b bytes.Buffer
	png.Encode(&b, band)
	data, err := skyAround(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	all, _ := jpeg.Decode(bytes.NewReader(data))
	light := func(y int) int { r, g, b, _ := all.At(300, y).RGBA(); return int(r+g+b) >> 8 }
	if edge := 1024 + 68 - 428; light(edge-20)+60 > light(edge-4) || light(edge-20) < light(edge+20)+60 || light(edge-60) < light(edge-4)-30 {
		t.Errorf("the band under the edge: %d; over it: %d, beside that %d and %d", light(edge+20), light(edge-20), light(edge-4), light(edge-60))
	}
	if _, err := skyAround([]byte("no picture")); err == nil || !strings.Contains(err.Error(), "can't be read") {
		t.Error("something that isn't a picture:", err)
	}
	if _, err := skyAround(skyStrip(t, 12, 8, image.Rectangle{})); err == nil {
		t.Error("a tiny picture was taken")
	}
}

// The shelf keeps a sky as it's made now, and one from before, a strip, is made into one of all directions when a chat
// takes it. The ground stays the picture it is.
func TestASkyFromTheShelf(t *testing.T) {
	a, _ := engineApp(t, nil)
	strip := skyStrip(t, 768, 320, image.Rect(100, 100, 140, 140))
	all, err := skyAround(strip)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		m            assetMade
		file, inChat string
	}{
		{assetMade{assetAsk: assetAsk{Name: "dusk", Kind: kindSky, Look: "dusk"}, Data: all, MIME: "image/jpeg", Picture: strip}, ".jpg", "image/jpeg"},
		{assetMade{assetAsk: assetAsk{Name: "old", Kind: kindSky, Look: "an old one"}, Data: strip, MIME: "image/png", Picture: strip}, ".png", "image/jpeg"},
		{assetMade{assetAsk: assetAsk{Name: "sand", Kind: kindGround, Look: "sand", Size: 6}, Data: strip, MIME: "image/png", Picture: strip}, ".png", "image/jpeg"}, // from before surfaces: made one as it's taken
	} {
		it, err := a.shelf.Add(c.m)
		if err != nil || filepath.Ext(it.File) != c.file {
			t.Fatal(it.File, err)
		}
		if _, err := os.Stat(filepath.Join(a.dataDir, "shelf", it.File)); err != nil {
			t.Error(err)
		}
		data, thumb, err := a.shelf.Use(it)
		if err != nil {
			t.Fatal(err)
		}
		m, err := offShelf(assetAsk{Name: "mine", Shelf: it.ID}, it, data, thumb)
		if err != nil || m.MIME != c.inChat || m.Name != "mine" || m.Look != c.m.Look || m.Kind != c.m.Kind || m.Size != c.m.Size || !m.Reused || m.ShelfID != it.ID {
			t.Fatalf("%s: %v %+v", it.ID, err, m.assetAsk)
		}
		cfg, kind, err := image.DecodeConfig(bytes.NewReader(m.Data))
		if wide := c.m.Kind == kindSky; err != nil || wide != (cfg.Width == skyW && cfg.Height == skyH && kind == "jpeg") {
			t.Errorf("%s in the chat: %v %s %v", it.ID, cfg, kind, err)
		}
		if c.m.Kind == kindSky && !bytes.Equal(m.Picture, strip) {
			t.Errorf("%s has lost its drawing", it.ID)
		}
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/shelf/"+it.ID+"/file", nil))
		if want := map[string]string{".jpg": "image/jpeg", ".png": "image/png"}[c.file]; w.Code != 200 || w.Header().Get("Content-Type") != want {
			t.Errorf("%s is served as %d %s", it.ID, w.Code, w.Header().Get("Content-Type"))
		}
	}
	if _, err := offShelf(assetAsk{Name: "torn", Kind: kindSky}, shelfItem{ID: "torn-1", File: "torn-1.png", Kind: kindSky}, strip[:200], nil); err == nil {
		t.Error("a torn picture from the shelf was taken")
	}
	if p := assetPath(assetAsk{Name: "dusk", Kind: kindSky}); p != "assets/dusk.jpg" {
		t.Error(p)
	}
	line := assetLine(assetMade{assetAsk: assetAsk{Name: "dusk", Kind: kindSky, Look: "a dusk"}, Path: "assets/dusk.jpg"})
	if !strings.HasPrefix(line, `assets/dusk.jpg (sky "dusk": a dusk): a picture of all directions`) || !strings.Contains(line, "scene.background = sky") {
		t.Error(line)
	}
}
