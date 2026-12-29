package main

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"regexp"
	"strings"
	"testing"
)

var discWords = regexp.MustCompile(`(?i)\b(?:a?round|circles?|circular|dis[ck]s?|spots?|badges?|cent(?:er|re)d|vignettes?|medallions?)\b`)

// inDisc is one thing in a disc of this size, in shares of the painting, and another beyond it. Where they meet they're mixed, and a line is
// drawn round it if that has a colour.
func inDisc(w, h int, r float64, in, beyond func(x, y int) color.NRGBA, line color.NRGBA) func(x, y int) color.NRGBA {
	return func(x, y int) color.NRGBA {
		d := r*float64(w) - math.Hypot(float64(x)+.5-float64(w)/2, float64(y)+.5-float64(h)/2)
		switch {
		case line.A > 0 && math.Abs(d) < 1:
			return line
		case d >= 1:
			return in(x, y)
		case d <= -1:
			return beyond(x, y)
		}
		return mixed(in(x, y), beyond(x, y), (d+1)/2)
	}
}

func flatOf(c color.NRGBA) func(x, y int) color.NRGBA {
	return func(x, y int) color.NRGBA { // paint is never quite flat
		k := uint8((x*7 + y*5) % 3)
		return color.NRGBA{c.R + k, c.G + k, c.B + k, 255}
	}
}

var paleGreen, paperWhite, deepNavy = color.NRGBA{213, 249, 199, 255}, color.NRGBA{250, 250, 250, 255}, color.NRGBA{22, 30, 58, 255}

func pointsLike(img *image.NRGBA, is func(c color.NRGBA) bool) (n int) {
	for i := 0; i < len(img.Pix); i += 4 {
		if is(color.NRGBA{img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3]}) {
			n++
		}
	}
	return n
}

// notAsked is macOS where it isn't to be asked.
func notAsked(t *testing.T, what string) thingsFinder {
	return func(*image.NRGBA) [][]float64 { t.Errorf("%s: macOS was asked", what); return nil }
}

// A disc that a tool put between a thing and the flat colour goes with that, as in the first real try: a hay cart on pale green. So does a
// colour round them both, in the painting's corners. It's told by its shape, on every computer.
func TestAThingBeforeASecondBackdrop(t *testing.T) {
	const w, h = 420, 420
	wall, none := onWall(w, h), color.NRGBA{}
	byItself, _, err := cutLayer(painted(w, h, boatAt(w, h, wall)), thingAsk("a fishing boat"), nil)
	if err != nil {
		t.Fatal(err)
	}
	pale := func(c color.NRGBA) bool { return c.A > 30 && c.G > 200 && c.R > 180 && c.R < 245 }
	for what, c := range map[string]struct {
		on    func(x, y int) color.NRGBA
		how   string
		still func(c color.NRGBA) bool
	}{
		"a pale disc":                      {inDisc(w, h, .42, flatOf(paleGreen), wall, none), "second", pale},
		"a pale disc with a line round it": {inDisc(w, h, .42, flatOf(paleGreen), wall, color.NRGBA{30, 30, 30, 255}), "second", func(c color.NRGBA) bool { return pale(c) || c.A > 30 && c.R < 40 }},
		"a white disc":                     {inDisc(w, h, .42, flatOf(paperWhite), wall, none), "second", func(c color.NRGBA) bool { return c.A > 30 && c.B > 180 }},
		"white corners":                    {inDisc(w, h, .498, wall, flatOf(paperWhite), none), "second", func(c color.NRGBA) bool { return c.A > 30 && c.B > 180 }},
		"white corners and a line":         {inDisc(w, h, .49, wall, flatOf(paperWhite), color.NRGBA{30, 30, 30, 255}), "second", func(c color.NRGBA) bool { return c.A > 30 && (c.B > 180 || c.R < 40) }},
		"a card": {func(x, y int) color.NRGBA {
			if x > 60 && x < 360 && y > 60 && y < 360 {
				return flatOf(paleGreen)(x, y)
			}
			return wall(x, y)
		}, "second", pale},
		"a blue disc on white paper": {inDisc(w, h, .42, flatOf(color.NRGBA{80, 130, 200, 255}), flatOf(paperWhite), none), "even", func(c color.NRGBA) bool { return c.A > 30 && c.B > 180 }},
	} {
		img, how, err := cutLayer(painted(w, h, boatAt(w, h, c.on)), thingAsk("an old stone boat with a big wheel and a sail"), notAsked(t, what))
		if err != nil || how != c.how {
			t.Errorf("%s: cut by %q, %v", what, how, err)
			continue
		}
		if a, b := img.Rect, byItself.Rect; abs(a.Dx()-b.Dx()) > 3 || abs(a.Dy()-b.Dy()) > 3 {
			t.Errorf("%s: the boat is %v, and %v by itself", what, a, b)
		}
		if n := pointsLike(img, c.still); n > 0 {
			t.Errorf("%s: %d points of it are still there", what, n)
		}
		if at := img.NRGBAAt(img.Rect.Dx()/2, img.Rect.Dy()-20); at.A != 255 || at.R < 100 {
			t.Errorf("%s: the hull is %v", what, at)
		}
		if _, again, _ := layerMade(assetMade{assetAsk: thingAsk("a fishing boat"), Picture: painted(w, h, boatAt(w, h, c.on))}, nil); again != (c.how == "even") {
			t.Errorf("%s: painted once more %v", what, again)
		}
	}
	// The line that's drawn round the disc lies along the painting's edges, and what's square by nature has to be told by its corners.
	lined := painted(w, h, boatAt(w, h, inDisc(w, h, .49, wall, flatOf(paperWhite), color.NRGBA{30, 30, 30, 255})))
	if img, how, err := cutLayer(lined, thingAsk("a boat with crates on it"), notAsked(t, "a line round the disc")); err != nil || how != "second" || abs(img.Rect.Dx()-byItself.Rect.Dx()) > 3 {
		t.Errorf("a boat with crates, and white corners with a line: cut by %q to %v, %v", how, img, err)
	}
	// Flecks on the disc go with it, and so do their rims. What's mixed with it at the boat's own rim has the boat's colour.
	twice, _, _ := image.Decode(bytes.NewReader(painted(2*w, 2*h, func(x, y int) color.NRGBA {
		if x > 180 && x < 189 && y > 600 && y < 609 || x > 640 && x < 649 && y > 640 && y < 649 {
			return color.NRGBA{120, 110, 60, 255}
		}
		return boatAt(2*w, 2*h, inDisc(2*w, 2*h, .42, flatOf(paleGreen), onWall(2*w, 2*h), none))(x, y)
	})))
	soft, _ := encodePNG(resample(twice, w, h))
	if img, how, err := cutLayer(soft, thingAsk("a fishing boat"), nil); err != nil || how != "second" || abs(img.Rect.Dx()-byItself.Rect.Dx()) > 4 || abs(img.Rect.Dy()-byItself.Rect.Dy()) > 4 {
		t.Errorf("a disc with flecks on it: cut by %q to %v, %v", how, img, err)
	} else if n := pointsLike(img, func(c color.NRGBA) bool { return c.A > 60 && c.B > 100 && c.R < 235 }); n > 10 { // the hull's two tips are too thin to tell
		t.Errorf("the boat has %d points of the disc at its rim", n)
	}
	// A tuft of grass is small beside a boat of a real painting's size.
	const s = 1000
	tufted := painted(s, s, func(x, y int) color.NRGBA {
		if x > 160 && x < 169 && y > 640 && y < 649 {
			return color.NRGBA{120, 110, 60, 255}
		}
		return boatAt(s, s, inDisc(s, s, .42, flatOf(paleGreen), onWall(s, s), none))(x, y)
	})
	if img, how, err := cutLayer(tufted, thingAsk("a fishing boat"), nil); err != nil || how != "second" || abs(img.Rect.Dx()-s/2) > 6 {
		t.Errorf("a disc with a tuft of grass on it: cut by %q to %v, %v", how, img, err)
	}
	if cameAs["second"] == "" || cameAs["disc"] == "" {
		t.Error("the log has no words for it")
	}

	// It's seen between a wheel's spokes too. White may be the thing's own there.
	for what, c := range map[string]struct {
		disc  color.NRGBA
		whole bool
	}{"pale green": {paleGreen, false}, "white": {paperWhite, true}, "a dark blue": {deepNavy, true}} {
		on := boatAt(w, h, inDisc(w, h, .42, flatOf(c.disc), wall, none))
		img, how, err := cutLayer(painted(w, h, func(x, y int) color.NRGBA {
			if x > 180 && x < 192 && y > 245 && y < 257 {
				return c.disc
			}
			return on(x, y)
		}), thingAsk("a fishing boat"), nil)
		if err != nil || how != "second" {
			t.Fatalf("a gap in the hull, before %s: cut by %q, %v", what, how, err)
		}
		if at := img.NRGBAAt(186-(w-img.Rect.Dx())/2, 251-(img.Rect.Dy()-(byItself.Rect.Dy()))-104); (at.A == 255) != c.whole {
			t.Errorf("a gap in the hull, before %s, is %v", what, at)
		}
	}

	// A coat that goes over into the disc's own dark blue as softly as a shadow is no shadow.
	coat := func(x, y int) color.NRGBA {
		if in := (y-110)/5 - abs(x-210) + 28; in > 0 && y > 110 && y < 320 { // wider at its foot
			k := min(1, float64(min(in, y-110, 320-y))/14)
			return color.NRGBA{to8(24 + 60*k), to8(32 + 40*k), to8(60 - 20*k), 255}
		}
		return inDisc(w, h, .42, flatOf(deepNavy), wall, none)(x, y)
	}
	if img, how, err := cutLayer(painted(w, h, coat), thingAsk("a hanging coat"), nil); err != nil || how != "second" || img.Rect.Dx() < 124 || img.Rect.Dy() < 196 || pointsLike(img, func(c color.NRGBA) bool { return c.A > 200 }) < 17000 {
		t.Errorf("a dark coat before a dark disc: cut by %q to %v, %v", how, img, err)
	}
}

// A thing that's calm itself stays whole, whatever is on it: one that's round by nature, one that's of another shape, and one with next to
// nothing on it. Only what macOS leaves out is a backdrop then.
func TestACalmThingStaysWhole(t *testing.T) {
	const w, h = 420, 420
	wall, none := onWall(w, h), color.NRGBA{}
	tent := func(x, y int) color.NRGBA {
		up := float64(y-80) / 280 // from its top to its foot
		switch half := 150 * up; {
		case up > .35 && up < .9 && math.Abs(float64(x)-210) < 60*up:
			return color.NRGBA{40, 36, 38, 255}
		case up > 0 && up < 1 && math.Abs(float64(x)-210) < half:
			return flatOf(color.NRGBA{240, 238, 230, 255})(x, y)
		}
		return wall(x, y)
	}
	dial := boatAt(w, h, inDisc(w, h, .42, flatOf(paperWhite), wall, none))
	speck := func(x, y int) color.NRGBA {
		if math.Hypot(float64(x)-230, float64(y)-190) < 16 {
			return color.NRGBA{90, 60, 60, 255}
		}
		return inDisc(w, h, .42, flatOf(paperWhite), wall, none)(x, y)
	}
	// Whatever isn't the wall, as macOS sees a tent; and only what's dark, as it saw the cart.
	all := func(img *image.NRGBA) [][]float64 {
		one := make([]float64, len(img.Pix)/4)
		for i := range one {
			if min(int(img.Pix[4*i]), int(img.Pix[4*i+2]))-int(img.Pix[4*i+1]) < 60 {
				one[i] = 1
			}
		}
		return [][]float64{one}
	}
	dark := func(img *image.NRGBA) [][]float64 {
		one := make([]float64, len(img.Pix)/4)
		for i := range one {
			if img.Pix[4*i+1] < 50 && img.Pix[4*i] < 100 {
				one[i] = 1
			}
		}
		return [][]float64{one}
	}
	other := func(img *image.NRGBA) [][]float64 { // it lifts something else
		one := make([]float64, len(img.Pix)/4)
		copy(one, []float64{1, 1, 1, 1})
		return [][]float64{one}
	}
	for what, c := range map[string]struct {
		at   func(x, y int) color.NRGBA
		look string
		find thingsFinder
		how  string
		wide int
	}{
		"a tent, and nobody to ask":              {tent, "a white tent with a dark opening", nil, "colour", 299},
		"a tent, as macOS lifts it":              {tent, "a white tent with a dark opening", all, "colour", 299},
		"a tent where macOS lifts only a corner": {tent, "a white tent with a dark opening", other, "colour", 299},
		"a patch that macOS leaves out":          {tent, "a black bird", dark, "second", 108},
		"a clock with a boat on its dial":        {dial, "an old station clock", nil, "colour", 353},
		"a round thing in its name":              {dial, "an heirloom of brass", nil, "colour", 353},
		"a full moon with one crater":            {speck, "the full moon", nil, "colour", 353},
		"one that's no round thing by its name":  {speck, "a lost world", nil, "disc", 353},
	} {
		a := thingAsk(c.look)
		if what == "a round thing in its name" {
			a.Name = "pocket_watch"
		}
		img, how, err := cutLayer(painted(w, h, c.at), a, c.find)
		if err != nil || how != c.how || abs(img.Rect.Dx()-c.wide) > 4 {
			t.Errorf("%s: cut by %q to %v, %v", what, how, img, err)
		}
	}
	// A cave's dark wall goes round its mouth like a backdrop, but what hangs into that hangs on the wall: only macOS takes it off. (Else
	// it's a scene, as before.)
	cave := func(x, y int) color.NRGBA {
		if y > 30 && abs(x-210) < 60-(y-30)/4 {
			return color.NRGBA{120, 96, 60, 255}
		}
		return inDisc(w, h, .4, wall, flatOf(deepNavy), none)(x, y)
	}
	for what, c := range map[string]struct {
		find thingsFinder
		how  string
	}{"nobody to ask": {nil, ""}, "macOS takes it all": {all, ""}, "macOS leaves the wall out": {func(img *image.NRGBA) [][]float64 {
		one := make([]float64, len(img.Pix)/4)
		for i := range one {
			if img.Pix[4*i] == 120 {
				one[i] = 1
			}
		}
		return [][]float64{one}
	}, "second"}} {
		img, how, err := cutLayer(painted(w, h, cave), thingAsk("the mouth of a cave"), c.find)
		if (err == nil) != (c.how != "") || how != c.how || err == nil && (img.Rect.Dx() > 125 || img.Rect.Dy() < 200) {
			t.Errorf("a cave's mouth, %s: cut by %q to %v, %v", what, how, img, err)
		}
	}
	// What's only nearly round is no disc.
	blob := boatAt(w, h, func(x, y int) color.NRGBA {
		dx, dy := float64(x)-210, float64(y)-210
		if math.Hypot(dx, dy) < 170*(1+.03*math.Cos(3*math.Atan2(dy, dx))) {
			return flatOf(paperWhite)(x, y)
		}
		return wall(x, y)
	})
	if _, how, err := cutLayer(painted(w, h, blob), thingAsk("a lost world"), nil); err != nil || how != "colour" {
		t.Errorf("a nearly round thing: cut by %q, %v", how, err)
	}
	// A crate may have a picture on it, and a letter a stamp.
	crate := boatAt(w, h, func(x, y int) color.NRGBA {
		if x > 60 && x < 360 && y > 60 && y < 360 {
			return flatOf(color.NRGBA{200, 180, 150, 255})(x, y)
		}
		return wall(x, y)
	})
	for _, look := range []string{"a wooden crate with a boat painted on it", "a letter with a boat on its stamp", "a square sail with a boat on it"} {
		if img, how, err := cutLayer(painted(w, h, crate), thingAsk(look), nil); err != nil || how != "colour" || img.Rect.Dx() < 290 {
			t.Errorf("%s: cut by %q, %v", look, how, err)
		}
	}
	// Blossoms in the flat colour, before grey paper that goes on to its edges, are no backdrop, and the paper is none that's round one.
	blossoms := func(x, y int) color.NRGBA {
		for k := range 12 {
			a := float64(k) / 12 * 2 * math.Pi
			if math.Hypot(float64(x)-210-110*math.Cos(a), float64(y)-170-90*math.Sin(a)) < 24 {
				return wall(x, y)
			}
		}
		if y > 200 && y < 330 && abs(x-210) < 20+(330-y)/3 {
			return color.NRGBA{60, 110, 60, 255}
		}
		return flatOf(color.NRGBA{214, 217, 219, 255})(x, y)
	}
	flowers := func(img *image.NRGBA) [][]float64 {
		one := make([]float64, len(img.Pix)/4)
		for i := range one {
			if abs(int(img.Pix[4*i])-215) > 6 || abs(int(img.Pix[4*i+1])-218) > 6 {
				one[i] = 1
			}
		}
		return [][]float64{one}
	}
	for what, find := range map[string]thingsFinder{"nobody to ask": nil, "macOS lifts the flowers": flowers} {
		if _, how, _ := cutLayer(painted(w, h, blossoms), thingAsk("a cluster of flowers"), find); how == "second" {
			t.Errorf("%s: grey paper round some blossoms was taken for a second backdrop", what)
		}
	}
}

// A disc with a scene in it isn't one colour. macOS lifts the thing out of that; where it can't, the painting is tried once more, and stays
// if nothing better comes.
func TestAThingInARoundScene(t *testing.T) {
	const w, h = 420, 420
	scene := painted(w, h, boatAt(w, h, inDisc(w, h, .42, nightSea(w, h), onWall(w, h), color.NRGBA{})))
	var looks []image.Rectangle
	red := func(img *image.NRGBA) [][]float64 {
		looks = append(looks, img.Rect)
		one := make([]float64, len(img.Pix)/4)
		for i := range one {
			if r, g, b := int(img.Pix[4*i]), int(img.Pix[4*i+1]), int(img.Pix[4*i+2]); r > g+60 && r > b+40 && g < 60 || r > 240 && b < 130 {
				one[i] = 1
			}
		}
		return [][]float64{one}
	}
	img, how, err := cutLayer(scene, thingAsk("a fishing boat"), red)
	if err != nil || how != "lifted" || img.Rect.Dx() > 215 || len(looks) != 1 {
		t.Errorf("a boat in a round scene: cut by %q to %v, %v, looked at %v", how, img, err, looks)
	}
	whole := func(img *image.NRGBA) [][]float64 { // it takes the disc for the thing
		one := make([]float64, len(img.Pix)/4)
		for i := range one {
			if min(int(img.Pix[4*i]), int(img.Pix[4*i+2]))-int(img.Pix[4*i+1]) < 60 {
				one[i] = 1
			}
		}
		return [][]float64{one}
	}
	// One that's as wide as the painting reaches both its edges, as a slab of ground does.
	wide := painted(w, h, boatAt(w, h, inDisc(w, h, .489, nightSea(w, h), onWall(w, h), color.NRGBA{})))
	for what, c := range map[string]struct {
		find thingsFinder
		how  string
	}{"macOS lifts the boat": {red, "lifted"}, "macOS lifts the disc": {whole, ""}, "nobody to ask": {nil, ""}} {
		if img, how, err := cutLayer(wide, thingAsk("a fishing boat"), c.find); how != c.how || (err == nil) != (c.how != "") || err == nil && img.Rect.Dx() > 215 {
			t.Errorf("a boat in a wide round scene, %s: cut by %q to %v, %v", what, how, img, err)
		}
	}
	for what, find := range map[string]thingsFinder{"nobody to ask": nil, "macOS lifts the disc": whole} {
		m, again, err := layerMade(assetMade{assetAsk: thingAsk("a fishing boat"), Picture: scene}, find)
		if err != nil || !again || m.Cut != "disc" || m.Facts.Pixels[0] < 340 || !strings.Contains(m.Warning, "round patch") {
			t.Errorf("a boat in a round scene, %s: %q, once more %v, %v, %q, %v", what, m.Cut, again, err, m.Warning, m.Facts.Pixels)
		}
		if m, again, err = layerMade(assetMade{assetAsk: thingAsk("a porthole with a boat behind it"), Picture: scene}, find); err != nil || again || m.Cut != "colour" {
			t.Errorf("a porthole, %s: %q, once more %v, %v", what, m.Cut, again, err)
		}
	}
}

// Nothing in an order invites a disc, unless the thing is round.
func TestAnOrderInvitesNoDisc(t *testing.T) {
	for _, look := range []string{"a hay cart drawn by a brown horse", "a fishing trawler seen from the side"} {
		for _, again := range []bool{false, true} {
			words, _ := layerWords(assetAsk{Look: look, Layer: layerThing, Shape: "square", Size: .3, Style: "gouache painting, calm"}, again)
			if m := discWords.FindString(words); m != "" {
				t.Errorf("%q in: %s", m, words)
			}
		}
	}
}
