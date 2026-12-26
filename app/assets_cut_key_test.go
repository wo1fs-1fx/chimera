package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"
	"testing"
)

// plantDrawn is a plant as a picture tool draws one: on a colour that's lighter in the middle and darker at the edges,
// with a trunk, a crown, twigs thinner than a pixel, a shadow on the ground and a speck of dust. on is the backdrop's
// colour at a corner, trunk and crown the plant's.
func plantDrawn(t *testing.T, on, trunk, crown color.NRGBA) []byte {
	t.Helper()
	const w, h = 200, 240
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	mix := func(a, b float64, k float64) uint8 { return uint8(math.Round(min(255, a*k+b*(1-k)))) }
	for y := range h {
		for x := range w {
			dx, dy := float64(x)/w-0.5, float64(y)/h-0.5
			k := 1.3 - 0.6*(dx*dx+dy*dy) // the light
			bg := [3]float64{float64(on.R) * k, float64(on.G) * k, float64(on.B) * k}
			if y > 218 && x > 100 && x < 190 { // a shadow keeps its colour, only darker
				bg = [3]float64{bg[0] * .75, bg[1] * .75, bg[2] * .75}
			}
			var c color.NRGBA
			much := 0.0
			switch {
			case x >= 90 && x < 110 && y >= 100 && y < 220:
				c, much = trunk, 1
			case (x-100)*(x-100)+(y-60)*(y-60) < 30*30:
				c, much = crown, 1
			case y >= 110 && y < 170 && x >= 20 && x < 90 && (x-20)%5 == 0: // twigs that fill 45% of their pixels, with backdrop between them
				c, much = color.NRGBA{50, 36, 28, 255}, .45
			case y >= 108 && y < 112 && x >= 20 && x < 90: // the branch they hang on
				c, much = color.NRGBA{50, 36, 28, 255}, 1
			case y == 112 && x >= 20 && x < 90: // whose rim is noisy, as every picture's is
				c, much = color.NRGBA{uint8(30 + 40*(x%2)), uint8(26 + 20*(x/2%2)), 28, 255}, .4
			case x >= 10 && x < 20 && y >= 108 && y < 112: // and whose tip hangs by a part that's hardly there
				c, much = color.NRGBA{50, 36, 28, 255}, .22
			case x >= 6 && x < 10 && y >= 109 && y < 112:
				c, much = color.NRGBA{50, 36, 28, 255}, 1
			case x >= 180 && x < 183 && y >= 20 && y < 23: // dust
				c, much = color.NRGBA{60, 60, 60, 255}, 1
			case min(x, y, w-1-x, h-1-y) < 2: // and the frame of noise that a strong colour may come with
				c, much = color.NRGBA{uint8(40 + 200*(x%2)), uint8(60 + 150*(y%2)), 70, 255}, 1
			}
			img.SetNRGBA(x, y, color.NRGBA{mix(float64(c.R), bg[0], much), mix(float64(c.G), bg[1], much), mix(float64(c.B), bg[2], much), 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A plant is taken off the colour it was drawn on: what's seen between its finest twigs goes, the twigs keep their own
// colour, a white trunk stays whole, and neither the shadow nor a speck of dust is left.
func TestAPlantIsCutOutByItsBackdropsColour(t *testing.T) {
	white, green, blue := color.NRGBA{235, 232, 226, 255}, color.NRGBA{60, 120, 40, 255}, color.NRGBA{50, 80, 200, 255}
	for _, c := range []struct {
		what             string
		on, trunk, crown color.NRGBA
	}{
		{"a birch on blue", color.NRGBA{80, 130, 180, 255}, white, green},
		{"a blue one on magenta", color.NRGBA{140, 80, 140, 255}, white, blue},
		{"a pink one on blue", color.NRGBA{60, 110, 185, 255}, color.NRGBA{110, 80, 60, 255}, color.NRGBA{230, 130, 170, 255}},
	} {
		img, err := cutPlant(plantDrawn(t, c.on, c.trunk, c.crown))
		if err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		// Cropped to the plant: from its branch's tip to the right of its crown, from the crown's top to the trunk's foot.
		if b := img.Bounds(); b.Dx() != 130-6 || b.Dy() != 220-31 {
			t.Errorf("%s: cropped to %v", c.what, b)
		}
		at := func(x, y int) color.NRGBA { return img.NRGBAAt(x-6, y-31) } // as drawn
		near := func(a, b color.NRGBA, off int) bool {
			return abs(int(a.R)-int(b.R)) <= off && abs(int(a.G)-int(b.G)) <= off && abs(int(a.B)-int(b.B)) <= off
		}
		for y := 101; y < 219; y++ {
			for x := 91; x < 109; x++ {
				if p := at(x, y); p.A != 255 || !near(p, c.trunk, 4) {
					t.Fatalf("%s: its trunk at %d, %d is %v, drawn %v", c.what, x, y, p, c.trunk)
				}
			}
		}
		for x := 21; x < 89; x++ {
			if p := at(x, 112); p.A != 255 || !near(p, color.NRGBA{50, 36, 28, 255}, 6) {
				t.Fatalf("%s: its branch's rim at %d is %v", c.what, x, p)
			}
		}
		if p := at(100, 60); p.A != 255 || !near(p, c.crown, 4) {
			t.Errorf("%s: its crown is %v, drawn %v", c.what, p, c.crown)
		}
		twigs, between, tint := 0, 0, 0
		for y := 114; y < 168; y++ {
			for x := 20; x < 90; x++ {
				p := at(x, y)
				if (x-20)%5 != 0 {
					between += int(p.A)
				} else if p.A == 255 {
					twigs++
					if !near(p, color.NRGBA{50, 36, 28, 255}, 40) {
						tint++
					}
				}
			}
		}
		if twigs != 14*54 || between != 0 || tint != 0 {
			t.Errorf("%s: %d of %d pixels of its twigs are there, %d of them in another colour; %d is left between them", c.what, twigs, 14*54, tint, between/255)
		}
		for i := 3; i < len(img.Pix); i += 4 {
			if a := img.Pix[i]; a != 0 && a != 255 {
				t.Fatalf("%s: a pixel is %d see-through", c.what, a)
			}
		}
	}
	// It's what a plant's card is made of: as wide as the plant is, for how high it's to be.
	r := &assetRun{open: 1, allDone: make(chan struct{})}
	r.cond = sync.NewCond(&r.mu)
	j := &assetJob{made: assetMade{assetAsk: assetAsk{Name: "birch", Kind: kindPlant, Size: 6}, Picture: plantDrawn(t, color.NRGBA{80, 130, 180, 255}, white, green)}}
	r.local.Add(1)
	r.flat(j)
	if w := j.made.Facts.Size[0]; math.Abs(w-6*124./189) > .01 || len(j.made.Data) == 0 {
		t.Errorf("a birch six metres high is %v wide (%d bytes), %v", w, len(j.made.Data), j.err)
	}
	// On white it goes as before, and a picture with nothing on it says so.
	old, err := cutPlant(propPicture(t))
	if err != nil {
		t.Fatal(err)
	}
	if want := mustCut(t); !bytes.Equal(old.Pix, want.Pix) {
		t.Error("a thing drawn on white isn't cut out as before")
	}
	empty := image.NewNRGBA(image.Rect(0, 0, 100, 100))
	for i := range 100 * 100 {
		copy(empty.Pix[4*i:], []byte{70, 120, 210, 255})
	}
	var b bytes.Buffer
	_ = png.Encode(&b, empty)
	if img, err := cutPlant(b.Bytes()); err == nil {
		t.Errorf("a plain blue picture gives %v", img.Bounds())
	}
	if _, err := cutPlant([]byte("no picture")); err == nil {
		t.Error("no picture gives one")
	}
}
