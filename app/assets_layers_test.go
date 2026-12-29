package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// layerDrawn is a stretch of land as a picture tool draws one: a dark hill over the lower half with a mast on it, an arch one
// sees through, somebody in a coat, a lit lantern, and above it on, which is lighter in the middle than at its corners.
func layerDrawn(t *testing.T, w, h int, on func(x, y int) color.NRGBA, coat color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			fx, fy := float64(x)/float64(w), float64(y)/float64(h)
			c := on(x, y)
			switch hill := 0.55 + 0.05*math.Sin(fx*7); {
			case fx > 0.7 && fx < 0.75 && fy > 0.7 && fy < 0.85: // the arch
			case fx > 0.2 && fx < 0.23 && fy > 0.3 && fy < 0.36:
				c = color.NRGBA{255, 200, 110, 255}
			case fx > 0.4 && fx < 0.46 && fy > 0.62 && fy < 0.8:
				c = coat
			case fy > hill || fx > 0.21 && fx < 0.22 && fy > 0.3:
				c = color.NRGBA{40, 50, 44, 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// thingDrawn is a boat by itself, as it's asked for: air all round it, a mast with a lit lantern, and a white cabin.
func thingDrawn(w, h int, on func(x, y int) color.NRGBA) []byte {
	return painted(w, h, func(x, y int) color.NRGBA {
		switch fx, fy := float64(x)/float64(w), float64(y)/float64(h); {
		case fy > 0.6 && fy < 0.75 && fx > 0.2+(fy-0.6)*0.6 && fx < 0.8-(fy-0.6)*0.8:
			return color.NRGBA{70, 34, 30, 255}
		case fx > 0.55 && fx < 0.7 && fy > 0.5 && fy <= 0.6:
			return color.NRGBA{170, 166, 150, 255}
		case math.Abs(fx-0.4) < 0.02 && fy > 0.2 && fy < 0.26:
			return color.NRGBA{255, 200, 110, 255}
		case math.Abs(fx-0.4) < 0.008 && fy >= 0.26 && fy <= 0.6:
			return color.NRGBA{40, 36, 30, 255}
		}
		return on(x, y)
	})
}

// layerFor is what a picture tool draws for these words: a thing by itself, or a stretch of land.
func layerFor(t *testing.T, words string, w, h int, on func(x, y int) color.NRGBA, coat color.NRGBA) []byte {
	t.Helper()
	if strings.Contains(words, "in the middle") {
		return thingDrawn(w, h, on)
	}
	return layerDrawn(t, w, h, on, coat)
}

// litOn is a flat colour as picture tools paint one: lighter in the middle, darker at the corners, never quite even.
func litOn(w, h int, r, g, b float64) func(x, y int) color.NRGBA {
	return func(x, y int) color.NRGBA {
		dx, dy := float64(x)/float64(w)-0.5, float64(y)/float64(h)-0.5
		k := 1.05 - 0.5*(dx*dx+dy*dy) + 0.02*float64((x*7+y*13)%5-2)/2
		return color.NRGBA{to8(r * k), to8(g * k), to8(b * k), 255}
	}
}

func band(size float64) assetAsk {
	return assetAsk{Name: "land", Kind: kindPicture, Look: "a hill", Layer: layerBand, Size: size, Shape: "landscape"}
}

// A layer is taken off the strong colour it was drawn on: what's above it and what's seen through it goes, it keeps its whole
// width, its own colours stay as they were, and a coat of nearly that colour isn't a hole.
func TestALayerIsCutOutByItsBackdropsColour(t *testing.T) {
	const w, h = 480, 270
	for _, c := range []struct {
		what, look string
		on         func(x, y int) color.NRGBA
		coat       color.NRGBA
	}{
		{"on magenta, a violet coat", "a hill", litOn(w, h, 230, 20, 225), color.NRGBA{120, 70, 125, 255}},
		{"on the violet a picture tool makes of it", "a hill", litOn(w, h, 187, 118, 195), color.NRGBA{90, 40, 40, 255}},
		{"on green, a mossy coat", "a neon sign", litOn(w, h, 30, 220, 40), color.NRGBA{70, 120, 60, 255}},
		{"on blue", "a violet meadow", litOn(w, h, 10, 80, 240), color.NRGBA{80, 84, 130, 255}},
	} {
		a := band(.5)
		a.Look = c.look
		img, how, err := cutLayer(layerDrawn(t, w, h, c.on, c.coat), a, nil)
		if err != nil || how != "colour" {
			t.Errorf("%s: cut by %q, %v", c.what, how, err)
			continue
		}
		// Cropped above the lantern, a frame of four points taken off all round.
		in, top := w/keyFrame, h*3/10+1
		if img.Rect.Dx() != w-2*in || abs(img.Rect.Dy()-(h-in-top)) > 2 {
			t.Errorf("%s: cropped to %v", c.what, img.Rect)
		}
		at := func(fx, fy float64) color.NRGBA { return img.NRGBAAt(int(fx*w)-in, int(fy*h)-top) }
		for _, p := range [][2]float64{{.05, .4}, {.5, .35}, {.95, .4}, {.725, .77}} {
			if got := at(p[0], p[1]); got.A > 8 {
				t.Errorf("%s: the backdrop at %v is still there: %v", c.what, p, got)
			}
		}
		for p, want := range map[[2]float64]color.NRGBA{{.1, .9}: {40, 50, 44, 255}, {.6, .75}: {40, 50, 44, 255}, {.43, .7}: c.coat, {.215, .33}: {255, 200, 110, 255}} {
			if got := at(p[0], p[1]); got.A != 255 || abs(int(got.R)-int(want.R)) > 6 || abs(int(got.G)-int(want.G)) > 6 || abs(int(got.B)-int(want.B)) > 6 {
				t.Errorf("%s: at %v it's %v, not %v", c.what, p, got, want)
			}
		}
	}
}

// painted is a picture made point by point.
func painted(w, h int, at func(x, y int) color.NRGBA) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range w * h {
		img.SetNRGBA(i%w, i/w, at(i%w, i/w))
	}
	data, _ := encodePNG(img)
	return data
}

// mixed is much of one colour over another.
func mixed(over, under color.NRGBA, much float64) color.NRGBA {
	mix := func(a, b uint8) uint8 { return to8(float64(a)*much + float64(b)*(1-much)) }
	return color.NRGBA{mix(over.R, under.R), mix(over.G, under.G), mix(over.B, under.B), 255}
}

// A layer of thin mist, or one the picture tool forgot to paint, leaves nothing that's really there. It's refused: the empty
// cut-out was looked through for lamps past its end, which took all of Chimera down (the review of Dec 29 2026).
func TestALayerWithHardlyAnythingOnIt(t *testing.T) {
	const w, h = 480, 270
	flat := color.NRGBA{238, 22, 232, 255}
	for most := 10; most <= 60; most += 5 {
		pic := painted(w, h, func(x, y int) color.NRGBA {
			fx, fy := float64(x)/w, float64(y)/h
			return mixed(color.NRGBA{236, 238, 240, 255}, flat, max(0, float64(most)/100*math.Sin((fy-0.45)*math.Pi/0.55)*(0.6+0.4*math.Sin(fx*17+3*fy))))
		})
		for _, layer := range []string{layerBand, layerThing} {
			a := band(.4)
			a.Layer, a.Look, a.Lamps = layer, "a thin bank of mist under a lamp", true
			if _, again, err := layerMade(assetMade{assetAsk: a, Picture: pic}, nil); !again && err != nil {
				t.Errorf("mist of %d %% as a %s isn't painted once more: %v", most, layer, err)
			}
			if m, _, err := layerMade(assetMade{assetAsk: a, Picture: pic}, nil); most < 50 && err == nil {
				t.Errorf("mist of %d %% is a %s of %v", most, layer, m.Facts.Pixels)
			}
		}
	}
	for _, size := range [][2]int{{64, 6400}, {150, 7600}, {9000, 180}, {60, 60}, {70, 66}} { // a frame is taken off, and nothing's left
		if _, _, err := cutLayer(painted(size[0], size[1], func(x, y int) color.NRGBA { return flat }), band(.4), nil); err == nil {
			t.Errorf("a picture of %v points", size)
		}
	}
}

// A layer is taken off the colour it was asked for on, whatever else there's much of in it: a meadow over more than half of the
// picture went, and the magenta above it stayed. One may look out through it. And between leaves no violet is left.
func TestALayerIsCutOutByTheColourItWasAskedForOn(t *testing.T) {
	const w, h = 480, 270
	flat := litOn(w, h, 187, 118, 195)
	for what, land := range map[string]color.NRGBA{"a green meadow": {86, 150, 58, 255}, "a jungle": {50, 125, 45, 255}, "dark water at night": {25, 50, 110, 255}} {
		a := band(.7)
		a.Look = what
		img, how, err := cutLayer(painted(w, h, func(x, y int) color.NRGBA {
			if y < h*3/10 {
				return flat(x, y)
			}
			return mixed(color.NRGBA{0, 0, 0, 255}, land, 0.1+0.1*math.Sin(float64(x)/9)*math.Cos(float64(y)/7))
		}), a, nil)
		if err != nil || how != "colour" || abs(img.Rect.Dy()-(h*7/10-4)) > 1 {
			t.Errorf("%s: cut by %q to %v, %v", what, how, img, err)
			continue
		}
		if c := img.NRGBAAt(200, 100); c.A != 255 || c.R > c.G {
			t.Errorf("%s is %v", what, c)
		}
	}

	arch, how, err := cutLayer(painted(w, h, func(x, y int) color.NRGBA {
		if fx, fy := float64(x)/w-.5, float64(y)/h; math.Abs(fx) < .3 && fy > .2 && fy < .9 {
			return flat(x, y)
		}
		return color.NRGBA{70, 62, 56, 255}
	}), band(.9), nil)
	if err != nil || how != "colour" || arch.NRGBAAt(arch.Rect.Dx()/2, arch.Rect.Dy()/2).A != 0 || arch.NRGBAAt(arch.Rect.Dx()/2, 3).A != 255 {
		t.Errorf("an arch one looks out through: cut by %q, %v", how, err)
	}

	// Blue is in half of all paintings, so there it has to be along the top.
	violet := band(.5)
	violet.Look = "a violet meadow"
	blue := func(from float64) []byte {
		return painted(w, h, func(x, y int) color.NRGBA {
			if float64(y)/h > from != (from > .5) {
				return color.NRGBA{20, 90, 240, 255}
			}
			return color.NRGBA{uint8(90 + x*7%60), 60, uint8(80 + y*5%40), 255}
		})
	}
	if _, how, err := cutLayer(blue(.55), violet, nil); how != "colour" || err != nil {
		t.Errorf("a violet meadow under a flat blue: cut by %q, %v", how, err)
	}
	if _, how, _ := cutLayer(blue(.45), violet, nil); how != "outline" { // the water is no backdrop: its outline is what counts
		t.Errorf("a violet meadow by blue water, under a sky of its own: cut by %q", how)
	}

	// Hills at dusk that have a little of the violet all over are whole, also far below a backdrop that darkens downwards: it isn't
	// thought of as gone there. Above them it is.
	for what, hills := range map[string]color.NRGBA{"grey at the foot": {70, 72, 70, 255}, "dusky all over": {100, 86, 102, 255}} {
		dusky, how, err := cutLayer(painted(w, h, func(x, y int) color.NRGBA {
			if fy := float64(y) / h; fy < .3 {
				k := 1 - 2.2*fy*fy
				return color.NRGBA{to8(110 + 85*k), 110, to8(110 + 90*k), 255}
			} else if fy > .85 {
				return hills
			}
			return color.NRGBA{100, 86, 102, 255}
		}), band(.7), nil)
		if err != nil || how != "colour" {
			t.Errorf("hills at dusk, %s: %q, %v", what, how, err)
			continue
		}
		least := uint8(215)
		if what == "dusky all over" {
			least = 255
		}
		if at := dusky.NRGBAAt(dusky.Rect.Dx()/2, dusky.Rect.Dy()/2); at.A < least || abs(dusky.Rect.Dy()-(h*7/10-4)) > 1 {
			t.Errorf("hills at dusk, %s: %v of %v", what, at, dusky.Rect)
		}
	}

	for there, want := range map[float64]float64{1: 1, .87: 1, .72: 1, .6: .6, 0: 0} {
		for _, thing := range []bool{false, true} {
			all := make([]float64, 90*70)
			for i := range all {
				all[i] = there
			}
			if tinted(all, 90, 70, thing); all[len(all)/2] != want {
				t.Errorf("what's %v there all over (a thing: %v) is %v", there, thing, all[len(all)/2])
			}
		}
	}

	// Leaves with gaps of a few points, through which the backdrop is never seen quite clear.
	leaf := color.NRGBA{70, 120, 50, 255}
	bush, _, err := cutLayer(painted(w, h, func(x, y int) color.NRGBA {
		if y < 100 {
			return flat(x, y)
		} else if u, v := x%16-9, y%16-9; abs(u) < 3 && abs(v) < 3 {
			return mixed(flat(x, y), leaf, 0.85-0.1*float64(abs(u)+abs(v)))
		}
		return leaf
	}), band(.6), nil)
	if err != nil {
		t.Fatal(err)
	}
	clear := 0
	for i := 0; i < len(bush.Pix); i += 4 {
		if c := bush.Pix[i : i+4]; c[3] > 40 && min(int(c[0]), int(c[2])) > int(c[1])+10 {
			t.Fatalf("between the leaves there's %v", c)
		} else if c[3] < 120 {
			clear++
		}
	}
	if clear < 1000 {
		t.Errorf("only %d points between the leaves are seen through", clear)
	}
}

// A band that was painted as an island, with backdrop at its sides and under it, is taken from its one end to the other and
// down to where it's whole. One that only leaves a side free, or its foot, keeps the whole width: a pier on posts, a cliff.
func TestABandPaintedAsAnIsland(t *testing.T) {
	const w, h = 480, 270
	flat, land := litOn(w, h, 187, 118, 195), color.NRGBA{60, 64, 50, 255}
	cut := func(is func(fx, fy float64) bool) (wide, high int, foot uint8) {
		t.Helper()
		img, how, err := cutLayer(painted(w, h, func(x, y int) color.NRGBA {
			if is(float64(x)/w, float64(y)/h) {
				return land
			}
			return flat(x, y)
		}), band(.5), nil)
		if err != nil || how != "colour" {
			t.Fatal(how, err)
		}
		return img.Rect.Dx(), img.Rect.Dy(), img.NRGBAAt(img.Rect.Dx()/3, img.Rect.Dy()-1).A
	}
	all := w - 2*(w/keyFrame)
	ragged := func(fx float64) float64 { return .8 + .04*math.Sin(fx*40) }
	if wide, high, foot := cut(func(fx, fy float64) bool { return fx > .1 && fx < .93 && fy > .5 && fy < ragged(fx) }); abs(wide-w*83/100) > 2 || abs(high-h*26/100) > 3 || foot != 255 {
		t.Errorf("an island is %d x %d, its foot %d", wide, high, foot)
	}
	for what, c := range map[string]struct {
		from float64 // where it begins, as a share of the height; it goes to the foot
		is   func(fx, fy float64) bool
	}{
		"a cliff on the right":    {.4, func(fx, fy float64) bool { return fx > .6 && fy > .4 }},
		"land from edge to edge":  {.5, func(fx, fy float64) bool { return fy > .5 }},
		"one thing in the middle": {.5, func(fx, fy float64) bool { return fx > .4 && fx < .6 && fy > .5 }},
		"a hut on a pier on posts": {.3, func(fx, fy float64) bool {
			return fy > .3 && fx > .2 && fx < .3 || fy > .7 && fy < .8 || fy > .7 && int(fx*30)%3 == 0
		}},
	} {
		if wide, high, _ := cut(c.is); wide != all || abs(high-int((1-c.from)*h)+4) > 2 {
			t.Errorf("%s is %d x %d", what, wide, high)
		}
	}
}

// Half a point of land over the backdrop is half see-through and keeps the land's colour, not a pink rim.
func TestALayersRimKeepsItsColour(t *testing.T) {
	const w, h = 200, 120
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.NRGBA{230, 20, 225, 255}
			if y == 70 {
				c = color.NRGBA{190, 90, 180, 255} // half of each
			} else if y > 70 {
				c = color.NRGBA{150, 160, 135, 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	data, _ := encodePNG(img)
	got, how, err := cutLayer(data, band(.4), nil)
	if err != nil || how != "colour" {
		t.Fatal(how, err)
	}
	if c := got.NRGBAAt(100, 0); c.A < 100 || c.A > 155 || abs(int(c.R)-150) > 25 || abs(int(c.G)-160) > 25 || abs(int(c.B)-135) > 25 {
		t.Errorf("its rim is %v", c)
	}

	// The backdrop's colour spills over an outline by a point or two: a lamp had a pink ring.
	flat, lamp := color.NRGBA{189, 120, 199, 255}, color.NRGBA{255, 200, 110, 255}
	for what, on := range map[string]color.NRGBA{"violet": flat, "white": {240, 240, 240, 255}} {
		lit, how, err := cutLayer(painted(w, h, func(x, y int) color.NRGBA {
			switch d := math.Hypot(float64(x-100), float64(y-60)); {
			case y > 90 || d < 28:
				return map[bool]color.NRGBA{true: {60, 64, 50, 255}, false: lamp}[y > 90]
			case d < 29.5:
				return mixed(on, lamp, .25)
			}
			return on
		}), band(.7), nil)
		if err != nil || how != map[string]string{"violet": "colour", "white": "even"}[what] {
			t.Fatal(what, how, err)
		}
		ring := 0
		for i := 0; i < len(lit.Pix); i += 4 {
			c := lit.Pix[i : i+4]
			if c[3] > 60 && c[0] > 150 && (abs(int(c[1])-200) > 8 || abs(int(c[2])-110) > 8) {
				t.Errorf("a lamp on %s has a ring of %v", what, c)
				break
			} else if c[0] > 150 && c[3] > 185 && c[3] < 215 {
				ring++ // it's three quarters there
			}
		}
		if ring < 100 {
			t.Errorf("only %d points round a lamp on %s are as much there as they were painted", ring, what)
		}
	}

	// What's no mix of its neighbour and the backdrop isn't touched: dark needles that begin at a patch of snow.
	needle := color.NRGBA{30, 52, 34, 255}
	pine, how, err := cutLayer(painted(w, h, func(x, y int) color.NRGBA {
		switch {
		case y > 90:
			return color.NRGBA{60, 64, 50, 255}
		case math.Hypot(float64(x-100), float64(y-60)) < 20:
			return color.NRGBA{240, 240, 245, 255}
		case x > 100 && x < 160 && y%8 < 2 && y > 50 && y < 70:
			return needle
		}
		return flat
	}), band(.7), nil)
	if err != nil || how != "colour" {
		t.Fatal(how, err)
	}
	top := pine.Rect.Dy() - (h - 4) // a frame of two points is taken off, then what's empty above
	for x := 121; x < 158; x++ {
		if c := pine.NRGBAAt(x-2, 57-2+top); c.A < 200 || abs(int(c.R)-30) > 12 || abs(int(c.G)-52) > 12 {
			t.Errorf("a needle %d points from the snow is %v", x-120, c)
			break
		}
	}
}

// Land that came on white paper, under clouds in the colour it was asked for on or under a sky that can't be told from it, is asked
// for once more. If it's no better then, the paper is taken off, and the rest ends softly at its top. A sky whose end can be told
// is cut off at once (assets_layers_own_test.go).
func TestALayerWithABackdropOfItsOwn(t *testing.T) {
	const w, h = 480, 270
	dusk := func(x, y int) color.NRGBA { // clouds as dark as the land here, and light there
		v := 90 + 60*math.Sin(float64(x)/23)*math.Cos(float64(y)/17)
		return color.NRGBA{to8(v), to8(v * .9), to8(v * .8), 255}
	}
	pinkSky := func(x, y int) color.NRGBA { // magenta above, and pale clouds in it
		return mixed(color.NRGBA{250, 215, 228, 255}, color.NRGBA{200, 70, 190, 255}, max(0, 0.45+0.6*math.Sin(float64(x)/31)*math.Cos(float64(y)/19)))
	}
	coat := color.NRGBA{90, 40, 40, 255}
	snow := func(x, y int) color.NRGBA { // as pale as the clouds
		if fx, fy := float64(x)/w, float64(y)/h; fy > 0.55+0.05*math.Sin(fx*7) {
			return color.NRGBA{250, 217, 229, 255}
		}
		return pinkSky(x, y)
	}
	for _, c := range []struct {
		what, how, warn string
		pic             []byte
	}{
		{"white paper", "even", "", layerDrawn(t, w, h, litOn(w, h, 235, 235, 235), coat)},
		{"grey clouds", "fade", "its upper part fades out", layerDrawn(t, w, h, dusk, coat)},
		{"snow under magenta clouds", "clouds", "some of its clouds may still be there", painted(w, h, snow)},
	} {
		m, again, err := layerMade(assetMade{assetAsk: band(.5), Picture: c.pic}, nil)
		if !again || err != nil || m.MIME != "image/png" || !strings.Contains(m.Warning, c.warn) || (m.Warning == "") != (c.warn == "") {
			t.Errorf("%s: painted once more %v, %v %s %q", c.what, again, err, m.MIME, m.Warning)
			continue
		}
		img, how, _ := cutLayer(c.pic, band(.5), nil)
		if how != c.how || img.NRGBAAt(img.Rect.Dx()/2, img.Rect.Dy()-3).A != 255 {
			t.Errorf("%s: cut by %q: %v below", c.what, how, img.NRGBAAt(img.Rect.Dx()/2, img.Rect.Dy()-3))
		}
		for x := 0; x < img.Rect.Dx() && c.how != "even"; x += 7 { // it ends softly, not in a line where it's cropped
			if at := img.NRGBAAt(x, 0); at.A > 30 {
				t.Errorf("%s: at %d its upper edge is %v", c.what, x, at)
				break
			}
		}
	}
	// The hill and its lantern are whole, whatever hangs above them.
	pic := layerDrawn(t, w, h, pinkSky, coat)
	img, how, _ := cutLayer(pic, band(.5), nil)
	if _, again, err := layerMade(assetMade{assetAsk: band(.5), Picture: pic}, nil); how != "outline" || again || err != nil {
		t.Fatalf("a dark hill under magenta clouds: cut by %q, painted once more %v, %v", how, again, err)
	}
	for _, p := range [][2]float64{{.6, .62}, {.215, .33}, {.1, .8}} {
		if at := img.NRGBAAt(int(p[0]*w)-4, int(p[1]*h)-4+img.Rect.Dy()-(h-8)); at.A != 255 {
			t.Errorf("under magenta clouds: at %v it's %v", p, at)
		}
	}
	if at := img.NRGBAAt(300, 20); at.A != 0 {
		t.Errorf("and of the clouds there's still %v", at)
	}

	if _, _, err := cutLayer([]byte("no picture"), band(.5), nil); err == nil {
		t.Error("what's no picture was cut out")
	}
	bare := painted(w, h, func(x, y int) color.NRGBA { return color.NRGBA{230, 20, 225, 255} })
	if _, _, err := cutLayer(bare, band(.5), nil); err == nil {
		t.Error("a picture of nothing but the backdrop is a layer")
	}
}

// What's measured in a layer: its lamps, its outline, and the air's colour in the sky.
func TestWhatIsMeasuredInALayer(t *testing.T) {
	const w, h = 960, 540
	img, _, err := cutLayer(layerDrawn(t, w, h, litOn(w, h, 230, 20, 225), color.NRGBA{90, 40, 40, 255}), band(.5), nil)
	if err != nil {
		t.Fatal(err)
	}
	lights := lightsIn(img)
	if len(lights) != 1 || math.Abs(lights[0].X-.215) > .02 || lights[0].Y > .12 || lights[0].Colour != "#ffc86e" {
		t.Errorf("its lantern: %+v", lights)
	}
	edge := edgeOf(img) // the lantern's narrow: the hill begins about .36 down the cut-out
	if !regexp.MustCompile(`^[0-9a-z]{24}$`).MatchString(edge) || edge[0] < 'a' || edge[0] > 'f' || edge[12] < 'a' {
		t.Errorf("its edge: %s", edge)
	}
	// By day nothing glows, however bright and warm; and a sunlit leaf, which has more green than red, isn't a lamp at any time.
	spot := func(land, bright color.NRGBA) []layerLight {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		for i := range w * h {
			c := land
			if x, y := i%w, i/w; abs(x-400) < 12 && abs(y-300) < 12 {
				c = bright
			} else if abs(x-400) < 90 && abs(y-300) < 90 {
				c = color.NRGBA{60, 60, 50, 255}
			}
			img.SetNRGBA(i%w, i/w, c)
		}
		return lightsIn(img)
	}
	lamp, night, day := color.NRGBA{255, 200, 110, 255}, color.NRGBA{40, 50, 44, 255}, color.NRGBA{150, 150, 130, 255}
	if at := spot(night, lamp); len(at) != 1 {
		t.Errorf("at night: %+v", at)
	}
	if at := spot(day, lamp); len(at) != 0 {
		t.Errorf("by day: %+v", at)
	}
	for what, c := range map[string]color.NRGBA{"a sunlit leaf": {223, 255, 149, 255}, "a white wall in the moon": {236, 234, 226, 255}} {
		if at := spot(night, c); len(at) != 0 {
			t.Errorf("%s: %+v", what, at)
		}
	}
	sky := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for i := range 64 * 64 {
		c := color.NRGBA{10, 20, 40, 255}
		if i/64 >= 28 && i/64 < 48 {
			c = color.NRGBA{120, 110, 100, 255}
		}
		sky.SetNRGBA(i%64, i/64, c)
	}
	if got := airOf(sky); got != "#786e64" {
		t.Errorf("the air is %s", got)
	}
}

// Lamps are looked for where a layer's words speak of light, and in all layers of a painting by night.
func TestWhereLampsAreLookedFor(t *testing.T) {
	of := func(list ...[2]string) string {
		asks := []assetAsk{{Name: "sky", Kind: kindSky, Look: "a wide sky"}}
		for i, l := range list {
			asks = append(asks, assetAsk{Name: string(rune('a' + i)), Kind: kindPicture, Look: l[0], Style: l[1]})
		}
		s := ""
		layers, _ := forLayers(asks, nil, "")
		for _, a := range layers {
			s += map[bool]string{true: "+", false: "-"}[a.Lamps]
		}
		return s
	}
	for want, list := range map[string][][2]string{
		"---":  {{"a garden in the morning, a willow", "gouache, soft sunlight"}, {"a fern in full daylight", ""}},
		"-+-":  {{"a street with lamp posts", ""}, {"a wet pavement", ""}},
		"-+++": {{"a row of old houses", "oil, at night"}, {"a quay", ""}, {"a fence", ""}},
		"-+":   {{"a village with its lights on", ""}},
		"-++":  {{"a moonlit wood", ""}, {"a hut", ""}},
	} {
		if got := of(list...); got != want {
			t.Errorf("%v: %s, not %s", list, got, want)
		}
	}
	const w, h = 960, 540
	pic := layerDrawn(t, w, h, litOn(w, h, 230, 20, 225), color.NRGBA{90, 40, 40, 255})
	for _, lamps := range []bool{true, false} {
		a := band(.5)
		a.Lamps = lamps
		if m, _, err := layerMade(assetMade{assetAsk: a, Picture: pic}, nil); err != nil || (len(m.Facts.Lights) > 0) != lamps {
			t.Errorf("looked for: %v, found %+v, %v", lamps, m.Facts.Lights, err)
		}
	}
}

// However a model asks, the first picture is the one behind all, a boat is a thing, the rest go from edge to edge, the far ones
// higher than the near ones, and all are painted in one style.
func TestWhatAPaintingInLayersAsksFor(t *testing.T) {
	for list, want := range map[string]string{
		`[{"name":"sky","kind":"sky","look":"a sky","style":"oil"},{"name":"hills","kind":"picture","look":"hills","size":0.5},{"name":"boat","kind":"object","look":"a boat","size":0.25},{"name":"quay","kind":"picture","look":"a quay","size":0.3}]`: "sky back 0 1 oil, hills band 0.2 0.5 oil, boat thing 0.6 0.25 oil, quay band 1 0.3 oil",
		`[{"name":"hills","kind":"picture","look":"hills"},{"name":"boat","kind":"vehicle","look":"a boat"},{"name":"quay","kind":"ground","look":"a quay","style":"ink"},{"name":"night-sky","kind":"sky","look":"a sky"}]`:                             "night-sky back 0 1 ink, hills band 0.2 0.55 ink, boat thing 0.6 0.35 ink, quay band 1 0.28 ink",
		`{"layers":[{"name":"backdrop","look":"a sky"},{"name":"woods","look":"woods"},{"name":"fox","kind":"character","look":"a fox"}]}`:                                                                                                               "backdrop back 0 1 , woods band 0.2 0.4 , fox thing 1 0.35 ",
		`[{"name":"dusk","kind":"picture","look":"a sky"},{"name":"mid","kind":"layer","look":"a town","size":30},{"name":"near","kind":"picture","look":"a fence"}]`:                                                                                    "dusk back 0 1 , mid band 0.2 0.55 , near band 1 0.28 ",
		`[{"name":"back-street","kind":"picture","look":"a street"},{"name":"skyline","kind":"picture","look":"a city"},{"name":"night-sky","kind":"picture","look":"stars"}]`:                                                                           "night-sky back 0 1 , back-street band 0.2 0.55 , skyline band 1 0.28 ",
		`[{"name":"harbour","kind":"picture","look":"a harbour"},{"name":"boat","kind":"object","look":"a boat","size":0.3}]`:                                                                                                                            "harbour back 0 1 , boat thing 0.6 0.3 ",
	} {
		if got, whole := layersOf(t, list, nil); got != want || !whole {
			t.Errorf("%s\n gives %s (whole %v)\n  want %s", list, got, whole, want)
		}
	}
}

// layersOf is a list as forLayers has it: each one's name, what it is, how deep it stands, how high it is and its style, and a
// star on those that take the place of another.
func layersOf(t *testing.T, list string, had map[string]keptLayer) (string, bool) {
	t.Helper()
	entries, ok := assetEntries([]byte(list))
	if !ok {
		t.Fatalf("can't read %s", list)
	}
	asks, _, whole := painting{called: true, had: had}.take(assetsFrom(entries), "")
	if whole {
		inDepth(asks)
	}
	var out []string
	for _, a := range asks {
		if a.Kind != kindPicture || a.Shelf != "" {
			t.Errorf("%s is a %s", a.Name, a.Kind)
		}
		out = append(out, a.Name+map[bool]string{true: "*"}[a.Again]+" "+strings.Join([]string{a.Layer, hundredths(a.Depth), hundredths(a.Size), a.Style}, " "))
	}
	return strings.Join(out, ", "), whole
}

// What the picture tool is asked: a colour the layer has nothing of, and no word of what isn't to be there. What else is taken out of
// its words, and what the second order is: assets_layers_words_test.go.
func TestALayersWords(t *testing.T) {
	for look, on := range map[string]string{"a row of old houses": "magenta", "a neon sign over a bar": "green", "cherry trees": "blue", "a green hill": "magenta",
		"a red meadow at sunset": "magenta", "woods and hills at dusk": "magenta", "blue water with reeds at dawn": "magenta", // its sky is another layer
		"roses by a hedge": "blue", "roses by a hedge at a lake": "green"} { // blue only for what has none
		a := band(.5)
		a.Look, a.Style = look+". No text.", "oil painting, calm"
		words, opts := assetPicture(a)
		if !strings.HasPrefix(words, "A horizontal image with a perfectly flat, solid, ") || !strings.Contains(words, on+" background (#") || !strings.Contains(words, "Across the lower half of it, from the left edge to the right edge: "+bareLook(look, false)+". Style: oil brushwork, calm") || opts["width"] != 1344 {
			t.Errorf("%s: %s %v", look, words, opts)
		}
		if regexp.MustCompile(`(?i)\b(no|without|sky|clouds?|text|sunset|dusk|dawn)\b`).MatchString(words) {
			t.Errorf("%s: it names what isn't to be there: %s", look, words)
		}
	}
	thing := assetAsk{Name: "boat", Kind: kindPicture, Look: "A red boat", Layer: layerThing, Shape: "square", Size: .3}
	if words, _ := assetPicture(thing); !strings.HasPrefix(words, "A square image with a perfectly flat, solid, pure magenta background (#FF00FF), one even colour from edge to edge and into all four corners. On it, by itself, whole, in the middle and with a wide margin on every side: a red boat. Behind it") {
		t.Errorf("a thing: %s", words)
	}
	boy := band(.5)
	if boy.Look = "a boy on a beach"; !strings.Contains(strings.ToLower(func() string { w, _ := assetPicture(boy); return w }()), "dressed") {
		t.Error("a child in a layer isn't dressed")
	}
	sky := assetAsk{Name: "sky", Kind: kindPicture, Look: "a stormy sky", Layer: layerBack, Shape: "landscape", Size: 1}
	if words, _ := assetPicture(sky); words != "a stormy sky. A horizontal picture." || assetPath(sky) != "assets/sky.jpg" || assetPath(thing) != "assets/boat.png" || assetPath(band(.5)) != "assets/land.png" {
		t.Errorf("the sky: %s", words)
	}
}

const layersAsk = `[{"name":"sky","kind":"sky","look":"a night sky","style":"oil painting"},{"name":"hills","kind":"picture","look":"far hills","size":0.5},{"name":"boat","kind":"object","look":"a fishing boat","size":0.25},{"name":"quay","kind":"picture","look":"a quay","size":0.3}]`

// /parallax from its call to its page: the model asks for its layers and stops, they're painted and cut out, one that came
// with clouds of its own is painted once more, and Chimera gives it their list ready for the page.
func TestAPaintingInLayers(t *testing.T) {
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs stand-in Heads in macOS's sandbox")
	}
	var mu sync.Mutex
	asked, only := 0, ""
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			io.WriteString(w, `{"version":"0.40.1"}`)
		case "/api/tags":
			io.WriteString(w, `{"models":[{"name":"qwen3:14b","model":"qwen3:14b","size":9000000000,"digest":"q","details":{"parameter_size":"14.8B"}}]}`)
		case "/api/show":
			io.WriteString(w, `{"capabilities":["completion","tools"],"model_info":{"qwen3.context_length":40960,"general.parameter_count":14800000000}}`)
		case "/api/chat":
			var req struct {
				Messages []ChatMessage `json:"messages"`
			}
			json.NewDecoder(r.Body).Decode(&req)
			mu.Lock()
			asked++
			reply := "These four.\n\n```chimera-assets\n" + firstOf(only, layersAsk) + "\n```"
			mu.Unlock()
			if strings.Contains(req.Messages[len(req.Messages)-1].Content, "the layers are painted and cut out") {
				reply = "```js\nconsole.log('painting')\n```"
			}
			b, _ := json.Marshal(map[string]any{"message": map[string]string{"role": "assistant", "content": reply}, "done": true, "eval_count": 3})
			w.Write(append(b, '\n'))
		default:
			io.WriteString(w, `{"models":[]}`)
		}
	}))
	defer ollama.Close()
	t.Setenv("HOME", t.TempDir())
	a, logPath := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, ollama.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	a.skills.installBuiltins()
	if sk, ok := a.skills.Get("parallax"); !ok || !sk.Layers || sk.Assets || sk.Scene || !sk.Offered {
		t.Fatalf("read from its header: %+v", sk)
	}

	// Without a picture tool it says so, and nothing is begun: no chat, no message to a model.
	call := chatReq{Message: "/parallax a harbor at night in the rain", Model: "qwen3:14b", Here: true}
	if _, err := a.gens.Start(call); err == nil || !strings.HasPrefix(err.Error(), "/parallax needs a picture tool to paint its layers, and none is ready") || !strings.Contains(err.Error(), "Models → Browse installs one") {
		t.Fatalf("without a picture tool: %v", err)
	}
	if n := len(a.sessions.List()); n != 0 || asked != 0 {
		t.Fatalf("%d chats begun, a model asked %d times", n, asked)
	}

	sceneStandIns(t, a, false)
	const w, h = 480, 270
	on, coat := litOn(w, h, 230, 20, 225), color.NRGBA{90, 40, 40, 255}
	clouds := layerDrawn(t, w, h, func(x, y int) color.NRGBA { return color.NRGBA{uint8(40 + x%97), uint8(60 + y%71), 90, 255} }, coat)
	painted, words := map[string]int{}, ""
	a.assetSteps = func(ctx context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error) {
		mu.Lock()
		defer mu.Unlock()
		words += string(input)
		for _, what := range []string{"night sky", "far hills", "fishing boat", "a quay"} {
			if strings.Contains(string(input), what) {
				painted[what]++
				if what == "night sky" || what == "far hills" && painted[what] == 1 {
					return []StepFile{{Name: "p.png", Data: clouds}}, "", nil
				}
			}
		}
		return []StepFile{{Name: "p.png", Data: layerFor(t, string(input), w, h, on, coat)}}, "", nil
	}
	if _, err := a.gens.Start(chatReq{Message: "/parallax a harbor, all in code", Model: "qwen3:14b", Here: true}); err == nil || !strings.Contains(err.Error(), "is made of painted pictures") {
		t.Errorf("all in code: %v", err)
	}
	run := func(req chatReq) *Session {
		t.Helper()
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatal(err)
		}
		if _, ch := gen.Subscribe(); ch != nil {
			for range ch {
			}
		}
		waitSaved(t, a, gen)
		sess, err := a.sessions.Get(gen.sessionID)
		if err != nil {
			t.Fatal(err)
		}
		return sess
	}
	call.ToolsOn = true // with its tools on, too, it asks in its reply
	sess := run(call)
	if len(sess.Messages) != 4 {
		t.Fatalf("%d messages: %+v", len(sess.Messages), sess.Messages)
	}
	for _, want := range []string{"and then stop, with no page yet", "```chimera-assets\n[{\"name\": \"sky\"", "Four to six, 7 at the most", "neither water nor ground. It stands behind the stretches that come after it, so keep those low", "No rain, snow or mist in a look or in the style", "Chimera has them painted on this computer.", "# A painting in layers", "Parallax({"} {
		if !strings.Contains(sess.Messages[0].SkillLine, want) {
			t.Errorf("before it asks it isn't told %q:\n%s", want, sess.Messages[0].SkillLine)
		}
	}
	by := sess.Messages[2]
	for _, want := range []string{"[Chimera: the layers are painted and cut out.", "  air: '#", "{ src: 'assets/sky.jpg', depth: 0 },\n    { src: 'assets/hills.png', depth: 0.2, top: 0.5, edge: '", "{ src: 'assets/boat.png', depth: 0.6, thing: true, height: 0.25",
		"{ src: 'assets/quay.png', depth: 1, top: 0.7, edge: '", "Now write the whole page"} {
		if by.By != byChimera || !strings.Contains(by.Content, want) {
			t.Errorf("Chimera's message lacks %q:\n%s", want, by.Content)
		}
	}
	if !strings.Contains(sess.Messages[1].Note, "Chimera made sky, hills, boat and quay here") || !strings.Contains(sess.Messages[3].Content, "console.log") {
		t.Errorf("note %q, then %q", sess.Messages[1].Note, sess.Messages[3].Content)
	}
	if painted["far hills"] != 2 || painted["night sky"] != 1 || painted["fishing boat"] != 1 {
		t.Errorf("painted: %v", painted)
	}
	for name, clear := range map[string]bool{"sky.jpg": false, "hills.png": true, "boat.png": true, "quay.png": true} {
		b, err := os.ReadFile(filepath.Join(sess.Folder, "assets", name))
		if err != nil {
			t.Error(err)
			continue
		}
		if !clear {
			if _, err := jpeg.Decode(bytes.NewReader(b)); err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if img, err := png.Decode(bytes.NewReader(b)); err != nil {
			t.Errorf("%s: %v", name, err)
		} else if _, _, _, a := img.At(img.Bounds().Dx()/2, 3).RGBA(); a > 8*256 {
			t.Errorf("%s isn't cut out", name)
		}
	}
	if n := len(sess.Messages[1].Files); n != 4 {
		t.Errorf("%d files on its reply: %+v", n, sess.Messages[1].Files)
	}
	// One layer is painted again on a later word, without the skill's name, and takes its place in the list there is.
	mu.Lock()
	only = `[{"name":"boat","kind":"object","look":"a fishing boat, larger","size":0.4}]`
	mu.Unlock()
	more := run(chatReq{SessionID: sess.ID, Message: "paint the boat again, larger", Model: "qwen3:14b", Here: true})
	if len(more.Messages) != 8 {
		t.Fatalf("painted again: %d messages, %+v", len(more.Messages), more.Messages[len(more.Messages)-1])
	}
	if by := more.Messages[6].Content; !strings.Contains(by, "{ src: 'assets/boat.png', depth: 0.6, thing: true, height: 0.4") || !strings.Contains(by, "`boat` takes the place of the one it was made for, and keeps that one's depth, `moves` and place. The others stay. Now write the whole page again") || strings.Contains(by, "sky.jpg") || strings.Contains(by, "with your title") {
		t.Errorf("painted again:\n%s", by)
	}
	if _, err := os.Stat(filepath.Join(sess.Folder, "parallax.js")); err != nil {
		t.Errorf("its kit isn't beside the page: %v", err)
	}
	if len(a.shelf.List()) != 0 {
		t.Error("a painting's layers are on the shelf of 3D things")
	}

	// A model outside Ollama asks with make_assets, and asset_status gives it the list.
	eng := run(chatReq{Message: "/parallax a harbor", Model: "engine:fake", Thinking: "off", Folder: t.TempDir()})
	msgs := lastRequest(t, logPath)["messages"].([]any)
	if _, last := msgText(msgs[len(msgs)-1]); !strings.Contains(last, "Ask for all of them in one call of make_assets") || strings.Contains(last, "```chimera-assets block and stop") {
		t.Errorf("an engine is told:\n%s", last)
	}
	gen := &generation{id: "g", sessionID: eng.ID, subs: map[chan genEvent]struct{}{}}
	ts := &toolSet{app: a, engine: "Fake Flash", folder: eng.Folder, set: toolSetVersion, assets: a.gens.newEngineAssets(gen, eng.ID, chatReq{Detail: "auto 0 1"})}
	if said, _, bad := ts.readSkill(toolArgs{Name: "parallax"}); bad || !ts.assets.painting.read || !strings.Contains(said, "make_assets") {
		t.Errorf("read with read_skill: %s", said)
	}
	bare := strings.Replace(layersAsk, `,"style":"oil painting"`, "", 1)
	if plan, _, bad := ts.makeAssets(toolArgs{Assets: json.RawMessage(bare), Style: "ink drawing, two greys"}); bad || !strings.Contains(plan, "assets/hills.png") || !strings.Contains(plan, "assets/sky.jpg") {
		t.Errorf("make_assets: %s", plan)
	}
	if how, _, bad := ts.assetStatus(context.Background(), toolArgs{WaitSeconds: 30}); bad || !strings.Contains(how, "{ src: 'assets/boat.png', depth: 0.6, thing: true, height: 0.25") {
		t.Errorf("asset_status: %s", how)
	}
	none := &toolSet{app: a, engine: "x", folder: eng.Folder, set: toolSetVersion}
	if said, _, _ := none.readSkill(toolArgs{Name: "parallax"}); !strings.Contains(said, layersCant) {
		t.Errorf("with nothing to ask with: %s", said)
	}
	if said := a.layersWords("auto 0 1", pluginScope{}, "", true, true); strings.Contains(said, "asset_status") || !strings.Contains(said, "It comes back with the list of layers") {
		t.Errorf("where make_assets waits for them: %s", said)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, want := range []string{"Oil painting: a night sky", "a fishing boat. Style: oil brushwork.", "Ink drawing: a night sky", "a fishing boat. Style: ink lines, two greys."} {
		if !strings.Contains(words, want) {
			t.Errorf("no layer was asked for as %q", want)
		}
	}
}
