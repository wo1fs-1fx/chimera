package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
	"testing"
)

// onWall is the flat colour that the paintings hung on in the first real run.
func onWall(w, h int) func(x, y int) color.NRGBA { return litOn(w, h, 205, 60, 190) }

// hung is a painting that hangs on such a wall, with a margin of this part of its size all round.
func hung(t *testing.T, pic []byte, margin float64) []byte {
	t.Helper()
	src, _, err := image.Decode(bytes.NewReader(pic))
	if err != nil {
		t.Fatal(err)
	}
	b := src.Bounds()
	mx, my := int(margin*float64(b.Dx())), int(margin*float64(b.Dy()))
	on := onWall(b.Dx()+2*mx, b.Dy()+2*my)
	return painted(b.Dx()+2*mx, b.Dy()+2*my, func(x, y int) color.NRGBA {
		if p := image.Pt(x-mx, y-my); p.In(b) {
			return color.NRGBAModel.Convert(src.At(p.X, p.Y)).(color.NRGBA)
		}
		return on(x, y)
	})
}

// nightSea is a night at sea: a sky that's lighter towards the horizon, streaks of rain, and dark water with glints on it.
func nightSea(w, h int) func(x, y int) color.NRGBA {
	return func(x, y int) color.NRGBA {
		fy := float64(y) / float64(h)
		switch {
		case fy < 0.5 && x%37 == 5 && y%41 < 20:
			return color.NRGBA{90, 104, 120, 255} // rain
		case fy < 0.5:
			return color.NRGBA{to8(20 + 150*fy), to8(28 + 150*fy), to8(52 + 130*fy), 255}
		case (x*7+y*13)%53 < 3 && fy > 0.6:
			return color.NRGBA{190, 140, 60, 255}
		}
		return color.NRGBA{to8(14 + 9*math.Sin(float64(y)/3)), 26, 44, 255}
	}
}

// likeRed is a stand-in for macOS's look at a picture: the thing in it is all that's red, and a lamp. A picture with some of the wall
// round it is taken for the thing itself, as macOS did (Dec 29 2026), and grey ground for a part of it, unless the picture is as wide
// as goneOn. From so far away it doesn't see a thin rope of hemp.
func likeRed(looks *[]image.Rectangle, goneOn int) thingsFinder {
	return func(img *image.NRGBA) [][]float64 {
		*looks = append(*looks, img.Rect)
		w, h := img.Rect.Dx(), img.Rect.Dy()
		one, walled := make([]float64, w*h), 0
		for x := range w {
			if key := (&colourKey{magenta: true}); key.in(float64(img.Pix[4*x]), float64(img.Pix[4*x+1]), float64(img.Pix[4*x+2])) > 60 {
				walled++
			}
		}
		for i := range one {
			r, g, b := int(img.Pix[4*i]), int(img.Pix[4*i+1]), int(img.Pix[4*i+2])
			near := abs(r-g) < 12 && abs(g-b) < 12 && r > 100 || abs(r-200) < 9 && abs(g-180) < 9
			if r > g+60 && r > b+40 && g < 60 || r > 240 && b < 130 || walled == w && goneOn == 0 && min(r, b)-g < 60 || near && w < goneOn {
				one[i] = 1
			}
		}
		for i, v := range slices.Clone(one) { // its rim is soft
			if v == 0 && i%w > 0 && i%w < w-1 && (one[i-1] == 1 || one[i+1] == 1) {
				one[i] = 0.5
			}
		}
		return [][]float64{one}
	}
}

func thingAsk(look string) assetAsk {
	return assetAsk{Name: "boat", Kind: kindPicture, Look: look, Layer: layerThing, Size: .3, Shape: "square", Lamps: true}
}

// boatAt is a red boat with a lamp on its mast, on whatever's behind it.
func boatAt(w, h int, on func(x, y int) color.NRGBA) func(x, y int) color.NRGBA {
	return func(x, y int) color.NRGBA {
		switch fx, fy := float64(x)/float64(w), float64(y)/float64(h); {
		case math.Hypot(fx-0.5, fy-0.3) < 0.022:
			return color.NRGBA{255, 200, 110, 255}
		case fy > 0.55 && fy < 0.68 && fx > 0.25+(fy-0.55) && fx < 0.75-(fy-0.55), math.Abs(fx-0.5) < 0.03 && fy > 0.25 && fy < 0.56:
			return color.NRGBA{120, 30, 26, 255}
		}
		return on(x, y)
	}
}

// A thing that was painted into a scene is lifted out of that: whether the scene fills the painting, or hangs on the flat colour it
// was asked for on, as all four of the first real run did. It's never shown with its box. Its lamps are measured in what's left.
func TestAThingPaintedIntoAScene(t *testing.T) {
	const w, h = 420, 420
	scene := painted(w, h, boatAt(w, h, nightSea(w, h)))
	for what, pic := range map[string][]byte{"a scene all over": scene, "a scene that hangs on the colour": hung(t, scene, .18)} {
		var looks []image.Rectangle
		m, again, err := layerMade(assetMade{assetAsk: thingAsk("a fishing boat"), Picture: pic}, likeRed(&looks, 0))
		if again || err != nil || m.Warning != "" || len(looks) != 1 {
			t.Errorf("%s: painted once more %v, %v, %q, looked at %v", what, again, err, m.Warning, looks)
			continue
		}
		cut, _, _ := image.Decode(bytes.NewReader(m.Data))
		img := toNRGBA(cut)
		cw, ch := img.Rect.Dx(), img.Rect.Dy()
		if cw < 195 || cw > 215 || ch < 165 || ch > 185 {
			t.Errorf("%s: a boat of 208 x 178 is %d x %d", what, cw, ch)
		}
		for _, p := range []image.Point{{2, 2}, {cw - 3, 2}, {2, ch - 3}, {cw - 3, ch - 3}, {cw / 4, ch / 3}} {
			if at := img.NRGBAAt(p.X, p.Y); at.A > 8 {
				t.Errorf("%s: at %v there's still %v", what, p, at)
			}
		}
		if at := img.NRGBAAt(cw/2, ch-20); at.A != 255 || at.R < 100 {
			t.Errorf("%s: its hull is %v", what, at)
		}
		for i := 0; i < len(img.Pix); i += 4 { // its rim has its colour, and nothing of the sea
			if c := img.Pix[i : i+4]; c[3] > 40 && c[3] < 200 && c[0] < 100 {
				t.Errorf("%s: at its rim there's %v", what, c)
				break
			}
		}
		if l := m.Facts.Lights; len(l) != 1 || math.Abs(l[0].X-.5) > .05 || l[0].Y > .2 {
			t.Errorf("%s: its lamp is at %+v", what, l)
		}
		if _, _, err := cutLayer(pic, thingAsk("a fishing boat"), nil); !errors.Is(err, errThingStays) {
			t.Errorf("%s: where nothing can find it: %v", what, err)
		}
	}
	// A word that somebody wrote on the wall beside it, and a fleck, are no part of the painting, nor of the boat.
	wall := hung(t, scene, .18)
	src, _, _ := image.Decode(bytes.NewReader(wall))
	wordy := painted(src.Bounds().Dx(), src.Bounds().Dy(), func(x, y int) color.NRGBA {
		if y > 540 && y < 548 && x > 300 && x < 360 || x > 20 && x < 24 && y > 30 && y < 34 {
			return color.NRGBA{20, 20, 20, 255}
		}
		return color.NRGBAModel.Convert(src.At(x, y)).(color.NRGBA)
	})
	var there []image.Rectangle
	if img, how, err := cutLayer(wordy, thingAsk("a fishing boat"), likeRed(&there, 0)); how != "lifted" || err != nil || img.Rect.Dx() > 215 || len(there) != 1 || there[0].Dx() > w {
		t.Errorf("a painting with a word beside it: cut by %q to %v, %v, looked at %v", how, img, err, there)
	}

	// One that's asked for on a flat colour and is there on it is cut by that, and nothing's looked at.
	var looks []image.Rectangle
	img, how, err := cutLayer(painted(w, h, boatAt(w, h, onWall(w, h))), thingAsk("a fishing boat"), likeRed(&looks, 0))
	if how != "colour" || err != nil || len(looks) != 0 || abs(img.Rect.Dx()-208) > 3 {
		t.Errorf("a boat by itself: cut by %q to %v, %v, looked at %v", how, img, err, looks)
	}
	// What has the wall's colour in a scene that hangs on it is paint: a flag of it is as whole as the hull. Where that colour is behind
	// the thing in there as well, it goes.
	flagged := func(on func(x, y int) color.NRGBA) []byte {
		boat := boatAt(w, h, on)
		return hung(t, painted(w, h, func(x, y int) color.NRGBA {
			if x > 223 && x < 251 && y > 130 && y < 180 {
				return color.NRGBA{204, 60, 188, 255}
			}
			return boat(x, y)
		}), .18)
	}
	withFlag := func(img *image.NRGBA) [][]float64 {
		m := likeRed(&looks, 1)(img)
		for i := range m[0] {
			if c := img.Pix[4*i : 4*i+3]; c[0] == 204 && c[1] == 60 && c[2] == 188 {
				m[0][i] = 1
			}
		}
		return m
	}
	for what, c := range map[string]struct {
		on    func(x, y int) color.NRGBA
		whole bool
	}{"a night at sea": {nightSea(w, h), true}, "the flat colour in there too": {func(x, y int) color.NRGBA {
		if y < 280 {
			return onWall(w, h)(x, y)
		}
		return nightSea(w, h)(x, y)
	}, false}} {
		img, how, err := cutLayer(flagged(c.on), thingAsk("a fishing boat"), withFlag)
		if err != nil || how != "lifted" {
			t.Fatalf("a violet flag before %s: cut by %q, %v", what, how, err)
		}
		if at := img.NRGBAAt(img.Rect.Dx()/2+28, 50); (at.A == 255) != c.whole {
			t.Errorf("a violet flag before %s is %v", what, at)
		}
	}
	// And one that's tiny in its scene would be shown as a blur.
	far := painted(w, h, func(x, y int) color.NRGBA {
		if x > 200 && x < 240 && y > 200 && y < 216 {
			return color.NRGBA{120, 30, 26, 255}
		}
		return nightSea(w, h)(x, y)
	})
	if _, _, err := cutLayer(far, thingAsk("a fishing boat"), likeRed(&looks, 0)); !errors.Is(err, errThingStays) {
		t.Errorf("a boat of 40 points: %v", err)
	}
}

// Ground that a thing was painted on, with the flat colour above it, goes. A look from farther away tells it from the thing, once it
// goes on beyond the painting. A rope that leads out of the painting stays, and ends softly there.
func TestAThingOnASlabOfGround(t *testing.T) {
	const w, h = 420, 420
	bollard := func(x, y int) color.NRGBA {
		fx, fy := float64(x)/w, float64(y)/h
		switch {
		case fx > 0.35 && fx < 0.65 && fy > 0.2 && fy < 0.85:
			return color.NRGBA{120, 30, 26, 255}
		case fx < 0.4 && fy > 0.4 && fy < 0.44:
			return color.NRGBA{200, 180, 70, 255}
		case fy > 0.62:
			return color.NRGBA{150, 148, 152, 255}
		}
		return onWall(w, h)(x, y)
	}
	for what, pic := range map[string][]byte{"from edge to edge": painted(w, h, bollard), "short of the edges": hung(t, painted(w, h, bollard), .15)} {
		var looks []image.Rectangle
		img, how, err := cutLayer(pic, thingAsk("an iron bollard with a rope"), likeRed(&looks, 900))
		if how != "lifted" || err != nil || len(looks) != 5 {
			t.Fatalf("%s: cut by %q, %v, looked at %v", what, how, err, looks)
		}
		cw, ch := img.Rect.Dx(), img.Rect.Dy()
		if abs(ch-273) > 8 || cw < 255 || cw > 285 {
			t.Errorf("%s: a bollard of 126 x 273 with 147 of rope is %d x %d", what, cw, ch)
		}
		for y := ch * 7 / 10; y < ch-2; y += 5 {
			if a, b := img.NRGBAAt(cw-130-12, y), img.NRGBAAt(cw-60, y); a.A > 8 || b.A != 255 || b.R < 100 {
				t.Errorf("%s: %d down there's %v beside it and %v of it", what, y, a, b)
				break
			}
		}
		rope := h * 22 / 100
		if from, there := img.NRGBAAt(1, rope), img.NRGBAAt(40, rope); from.A > 60 || there.A != 255 {
			t.Errorf("%s: its rope begins with %v, and then it's %v", what, from, there)
		}
		if _, _, err := cutLayer(pic, thingAsk("an iron bollard with a rope"), nil); !errors.Is(err, errThingStays) {
			t.Errorf("%s: where nothing can tell it from its ground: %v", what, err)
		}
	}

	// Of several looks the one counts that leaves the least and loses nothing above the ground, unless no other is near to it.
	scene := image.NewNRGBA(image.Rect(0, 0, 200, 200))
	solid := make([]float64, 200*200)
	fill := func(s []float64, wide int, r image.Rectangle) {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				s[y*wide+x] = 1
			}
		}
	}
	post, slab := image.Rect(80, 20, 120, 190), image.Rect(0, 120, 200, 200)
	fill(solid, 200, post)
	fill(solid, 200, slab)
	give := func(each ...image.Rectangle) thingsFinder {
		n := -1
		return func(img *image.NRGBA) [][]float64 {
			if n++; n >= len(each) || each[n].Empty() {
				return nil
			}
			s, side := make([]float64, img.Rect.Dx()*img.Rect.Dy()), (img.Rect.Dx()-200)/2
			fill(s, img.Rect.Dx(), each[n].Add(image.Pt(side, 0)))
			return [][]float64{s}
		}
	}
	size := func(s []float64) (n int) {
		for _, v := range s {
			n += int(v)
		}
		return n
	}
	half, wide, all := image.Rect(80, 20, 120, 130), image.Rect(74, 20, 126, 190), image.Rect(0, 20, 200, 200)
	for what, c := range map[string]struct {
		looks []image.Rectangle
		want  int
	}{
		"the least of two that agree": {[]image.Rectangle{wide, post, post, all}, 40 * 170},
		"one that has lost its foot":  {[]image.Rectangle{wide, half, post, {}}, 40 * 170},
		"none but the ground":         {[]image.Rectangle{all, all, {}, all}, 0},
		"one that sees another thing": {[]image.Rectangle{image.Rect(10, 150, 60, 190), {}, wide, {}}, 40*100 + 52*70},
	} {
		if got := size(offTheGround(scene, solid, false, give(c.looks...))); math.Abs(float64(got-c.want)) > 0.12*float64(c.want) {
			t.Errorf("%s: %d points are left, not %d", what, got, c.want)
		}
	}
}

// What has straight sides by nature is no picture of its own: a crate, or a hut under its roof. On a slab of ground it's told from
// that, and in a landscape too.
func TestAThingWithStraightSides(t *testing.T) {
	const w, h = 400, 400
	on := onWall(w, h)
	wood := func(x, y int) color.NRGBA { return color.NRGBA{uint8(110 + 30*(y/12%2)), 74, 40, 255} }
	crate := func(x, y int) color.NRGBA {
		if x > 90 && x < 310 && y > 110 && y < 330 {
			return wood(x, y)
		}
		return on(x, y)
	}
	hut := func(x, y int) color.NRGBA {
		if x > 90 && x < 310 && y > 190 && y < 330 || y <= 190 && y > 90+abs(x-200)*100/110 && x > 90 && x < 310 {
			return wood(x, y)
		}
		return on(x, y)
	}
	trestle := func(x, y int) color.NRGBA {
		if x > 90 && x < 310 && (y > 180 && y < 200 || y >= 200 && y < 330 && abs(x-200) > 95) {
			return wood(x, y)
		}
		return on(x, y)
	}
	onGrass := func(x, y int) color.NRGBA {
		if c := hut(x, y); c != on(x, y) || y < 260 {
			return c
		}
		return color.NRGBA{70, 84, 50, 255}
	}
	meadow := func(x, y int) color.NRGBA { // a hut in its landscape
		if c := hut(x, y); c != on(x, y) {
			return c
		} else if y > 260 {
			return color.NRGBA{70, 84, 50, 255}
		}
		return color.NRGBA{120, 140, 170, 255}
	}
	for what, c := range map[string]struct {
		look string
		pic  []byte
		how  string
	}{
		"a crate":                       {"a wooden crate", painted(w, h, crate), "colour"},
		"a hut":                         {"a fisherman's hut", painted(w, h, hut), "colour"},
		"a boat that's as square":       {"a rowing boat", painted(w, h, crate), ""},
		"a trestle, with air under it":  {"a trestle", painted(w, h, trestle), "colour"},
		"a hut on a slab of grass":      {"a fisherman's hut", painted(w, h, onGrass), ""},
		"a hut in a landscape, hung up": {"a fisherman's hut", hung(t, painted(w, h, meadow), .2), ""},
	} {
		if _, how, err := cutLayer(c.pic, thingAsk(c.look), nil); how != c.how || (err == nil) != (c.how != "") {
			t.Errorf("%s: cut by %q, %v", what, how, err)
		}
	}
}

// The thing is the largest of what stands out in a picture, with what touches it, or all of them where several were asked for.
func TestWhichThingIsMeant(t *testing.T) {
	const w, h = 300, 200
	at := func(r image.Rectangle) []float64 {
		s := make([]float64, w*h)
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				s[y*w+x] = 1
			}
		}
		return s
	}
	rider, camel, far, reins := at(image.Rect(110, 30, 140, 78)), at(image.Rect(80, 80, 180, 160)), at(image.Rect(250, 120, 290, 150)), at(image.Rect(140, 40, 190, 44))
	one, all := thingMeant([][]float64{far, rider, reins, camel}, w, h, false), thingMeant([][]float64{far, camel, at(image.Rect(5, 5, 9, 9))}, w, h, true)
	for what, c := range map[string]struct {
		p     image.Point
		there bool
	}{"the camel": {image.Pt(100, 100), true}, "its rider": {image.Pt(120, 50), true}, "the reins in the rider's hand": {image.Pt(185, 42), true}, "a boat far away": {image.Pt(270, 130), false}} {
		if got := one[c.p.Y*w+c.p.X] == 1; got != c.there {
			t.Errorf("%s belongs to it: %v", what, got)
		}
	}
	if all[130*w+270] != 1 || all[100*w+100] != 1 || all[6*w+6] != 0 {
		t.Error("of a camel and a boat, asked for both, one is missing, or a fleck is there")
	}
	for look, several := range map[string]bool{"three gulls over a mast": true, "a man and his dog": true, "a flock of geese": true, "a camel with a rider, a boy and a jug beside it": false, "a fishing boat": false} {
		if severalThings.MatchString(look) != several {
			t.Errorf("%s: several %v", look, !several)
		}
	}
	if thingMeant(nil, w, h, false) != nil || thingMeant([][]float64{make([]float64, w*h)}, w, h, true) != nil {
		t.Error("nothing is a thing")
	}
}

// shoreAt is a far shore at night: a row of houses with lit windows and a crane with a thin jib over dark water, under this sky.
func shoreAt(w, h int, sky func(x, y int) color.NRGBA) func(x, y int) color.NRGBA {
	return func(x, y int) color.NRGBA {
		fx, fy := float64(x)/float64(w), float64(y)/float64(h)
		roof := 0.6 - 0.05*float64(int(fx*9)%3)
		jib := math.Abs(fy-(0.3+(fx-0.2)*1.1)) < 0.012 && fx > 0.2 && fx < 0.5
		switch {
		case fy > 0.75:
			return color.NRGBA{16, 26, 42, 255} // as dark as the sky
		case fy > roof && int(fx*60)%4 == 1 && int(fy*50)%4 == 1:
			return color.NRGBA{255, 190, 90, 255}
		case fy > roof, jib:
			return color.NRGBA{96, 70, 60, 255}
		}
		return sky(x, y)
	}
}

// Land that was painted under a sky of its own is cut along its outline when that can be told for sure, whether the painting has
// that sky all over or hangs on the flat colour. The rain and the moon in that sky go with it, the crane stays, and the water, which
// is as dark and as calm as the sky.
func TestLandUnderASkyOfItsOwn(t *testing.T) {
	const w, h = 640, 360
	sky := func(x, y int) color.NRGBA {
		if math.Hypot(float64(x-480), float64(y-130)) < 16 {
			return color.NRGBA{226, 222, 200, 255}
		} else if x%43 == 7 && y%50 < 26 {
			return color.NRGBA{110, 120, 134, 255}
		}
		v := 24 + 10*math.Sin(float64(x)/70)*math.Cos(float64(y)/40) + 20*float64(y)/h
		return color.NRGBA{to8(v), to8(v + 6), to8(v + 22), 255}
	}
	pic := painted(w, h, shoreAt(w, h, sky))
	a := band(.45)
	a.Lamps = true
	for what, p := range map[string][]byte{"all over": pic, "hung on the colour": hung(t, pic, .12)} {
		m, again, err := layerMade(assetMade{assetAsk: a, Picture: p}, nil)
		if again || err != nil || m.Warning != "" {
			t.Fatalf("%s: painted once more %v, %v, %q", what, again, err, m.Warning)
		}
		img, how, _ := cutLayer(p, a, nil)
		cw, ch := img.Rect.Dx(), img.Rect.Dy()
		if how != "outline" || cw < w-20 || abs(ch-h*7/10) > 12 { // from the crane's top down
			t.Fatalf("%s: cut by %q to %v", what, how, img.Rect)
		}
		at := func(fx, fy float64) (most uint8) { // round there: a few points were taken off the painting's edges
			c := image.Pt(int(fx*float64(cw)), ch-int((1-fy)*h))
			for i := range 13 * 13 {
				most = max(most, img.NRGBAAt(c.X+i%13-6, c.Y+i/13-6).A)
			}
			return most
		}
		for _, p := range [][2]float64{{.05, .4}, {.75, .36}, {.6, .42}, {.35, .33}, {.22, .46}, {50. / w, 206. / h}} {
			if at(p[0], p[1]) > 8 {
				t.Errorf("%s: at %v there's still sky", what, p)
			}
		}
		for _, p := range [][2]float64{{.05, .7}, {.5, .65}, {.3, .41}, {.3, .85}, {.9, .93}} {
			if at(p[0], p[1]) != 255 {
				t.Errorf("%s: at %v the land is gone", what, p)
			}
		}
		for x, roof := range map[int]int{100: h * 55 / 100, 600: h / 2} { // to the point
			if top := roof - (h - ch); what == "all over" && (img.NRGBAAt(x-6, top+6-2).A > 60 || img.NRGBAAt(x-6, top+6+2).A != 255) {
				t.Errorf("%s: at the roof %d across it's %v and %v", what, x, img.NRGBAAt(x-6, top+6-2), img.NRGBAAt(x-6, top+6+2))
			}
		}
		if strings.Contains(m.Facts.Edge, "00") || m.Facts.Edge[0] < 'd' || len(m.Facts.Lights) == 0 || m.Facts.Pixels != [2]int{cw, ch} {
			t.Errorf("%s: measured %+v", what, m.Facts)
		}
	}

	// A rim that's half sky has the land's colour, and is half there.
	hill, _, err := cutLayer(painted(w, h, func(x, y int) color.NRGBA {
		pale, dark := color.NRGBA{205, 214, 224, 255}, color.NRGBA{40, 50, 44, 255}
		switch {
		case y < 200:
			return pale
		case y == 200:
			return mixed(dark, pale, .5)
		}
		return dark
	}), a, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c := hill.NRGBAAt(300, 0); c.A < 90 || c.A > 165 || abs(int(c.R)-40) > 12 || abs(int(c.B)-44) > 12 {
		t.Errorf("a rim of half a hill is %v", c)
	}

	// No outline is told in a fog that goes over into the land or has but a faint line in it, where clouds get rougher step by step, where
	// the sea between two rocks is as calm as the sky down to its foot, or where the first rough thing below the calm is the edge of
	// a cloud.
	for what, on := range map[string]func(x, y int) color.NRGBA{
		"fog": func(x, y int) color.NRGBA {
			v := to8(170 - 110*float64(y)/h)
			return color.NRGBA{v, v, to8(float64(v) + 20), 255}
		},
		"a boat on a calm sea": boatAt(w, h, func(x, y int) color.NRGBA {
			v := to8(150 - 60*float64(y)/h)
			return color.NRGBA{v - 30, v - 10, v, 255}
		}),
		"a faint line in the fog": func(x, y int) color.NRGBA {
			if y > h/2 {
				return color.NRGBA{96, 106, 130, 255}
			}
			return color.NRGBA{90, 100, 124, 255}
		},
		"clouds in steps": func(x, y int) color.NRGBA {
			v := []uint8{16, 22, 30, 40, 53, 70, 92, 120, 157, 205}[y*10/h]
			return color.NRGBA{v, v, to8(float64(v) + 14), 255}
		},
		"a calm sea between two rocks": func(x, y int) color.NRGBA {
			if y > h*2/5 && abs(x-w/2) > w/5 {
				return color.NRGBA{60, 44, 36, 255}
			}
			return color.NRGBA{120, 140, 160, 255}
		},
		"a bank of clouds": func(x, y int) color.NRGBA {
			v := 60.0 + 30*math.Sin(float64(x)/50)
			if fy := float64(y) / h; fy > 0.3+0.02*math.Sin(float64(x)/30) {
				v = 60 + 30*math.Sin(float64(x)/50+3)
			}
			return color.NRGBA{to8(v), to8(v + 8), to8(v + 20), 255}
		},
	} {
		if m, again, err := layerMade(assetMade{assetAsk: a, Picture: painted(w, h, on)}, nil); !again || err != nil || !strings.Contains(m.Warning, "its upper part fades out") {
			t.Errorf("%s: painted once more %v, %v, %q", what, again, err, m.Warning)
		}
	}
	// It fades where the land was asked to begin, also in a painting that hangs lower.
	img, how, _ := cutLayer(hung(t, painted(w, h, func(x, y int) color.NRGBA { v := to8(170 - 110*float64(y)/h); return color.NRGBA{v, v, v + 20, 255} }), .12), a, nil)
	if top, low := img.NRGBAAt(300, 1).A, img.NRGBAAt(300, img.Rect.Dy()*2/3).A; how != "fade" || top > 20 || low != 255 {
		t.Errorf("fog that hangs on the colour: cut by %q, %d at its top, %d below", how, top, low)
	}
}

// A level shore on the flat colour has no sky of its own, though it begins in a straight line: neither from edge to edge nor as an
// island. What's half there and hangs in the air above it goes, a streak of rain, a spot that the colour missed. A gull stays, and a
// branch from above.
func TestLandThatBeginsInALine(t *testing.T) {
	const w, h = 480, 270
	on, sea := onWall(w, h), func(x, y int) color.NRGBA { return color.NRGBA{30, to8(60 + 14*math.Sin(float64(y)/2)), 84, 255} }
	for what, c := range map[string]struct {
		is   func(fx, fy float64) bool
		size float64
	}{
		"the sea":                       {func(_, fy float64) bool { return fy > .5 }, .5},
		"the sea, higher than asked":    {func(_, fy float64) bool { return fy > .3 }, .4},
		"an island where it's asked to": {func(fx, fy float64) bool { return fy > .5 && fy < .95 && fx > .1 && fx < .9 }, .5},
		"a strip of the quay, hung up":  {func(fx, fy float64) bool { return fy > .3 && fy < .6 && fx > .1 && fx < .9 }, .3},
		"towers on an island": {func(fx, fy float64) bool {
			return fy > .2+.2*float64(int(math.Abs(fx-.5)*16)%2) && fy < .9 && fx > .1 && fx < .9
		}, .4},
		"a mesa": {func(fx, fy float64) bool { return fy > .2 && fy < .9 && math.Abs(fx-.5) < .32+.11*fy }, .4},
	} {
		_, how, err := cutLayer(painted(w, h, func(x, y int) color.NRGBA {
			if c.is(float64(x)/w, float64(y)/h) {
				return sea(x, y)
			}
			return on(x, y)
		}), band(c.size), nil)
		if how != "colour" || err != nil {
			t.Errorf("%s: cut by %q, %v", what, how, err)
		}
	}
	// Snow that's calmer than the wood below it is no sky, on the flat colour.
	snow, how, err := cutLayer(painted(w, h, func(x, y int) color.NRGBA {
		switch fy := float64(y) / h; {
		case fy < .3:
			return on(x, y)
		case fy < .6:
			return color.NRGBA{226, 232, 236, 255}
		}
		return color.NRGBA{30, 44, 34, 255}
	}), band(.4), nil)
	if how != "colour" || err != nil || snow.NRGBAAt(200, 30).A != 255 {
		t.Errorf("snow before a wood: cut by %q to %v, %v", how, snow.Rect, err)
	}
	img, _, err := cutLayer(painted(w, h, func(x, y int) color.NRGBA {
		switch {
		case y > 160, x > 200 && x < 210 && y < 70, x > 300 && x < 316 && y > 60 && y < 66:
			return sea(x, y)
		case x > 60 && x < 84 && y > 80 && y < 100, x > 400 && x < 403 && y > 40 && y < 90:
			return mixed(color.NRGBA{190, 196, 200, 255}, on(x, y), .5)
		}
		return on(x, y)
	}), band(.4), nil)
	if err != nil {
		t.Fatal(err)
	}
	for what, c := range map[string]struct {
		p     image.Point
		there bool
	}{"a branch from above": {image.Pt(205, 40), true}, "a gull": {image.Pt(308, 63), true}, "a spot": {image.Pt(72, 90), false}, "a streak": {image.Pt(401, 60), false}, "the shore": {image.Pt(72, 200), true}} {
		if at := img.NRGBAAt(c.p.X-4, c.p.Y-4+img.Rect.Dy()-(h-8)); (at.A > 200) != c.there || !c.there && at.A > 8 {
			t.Errorf("%s is %v", what, at)
		}
	}
}

// Whatever a picture tool gives, a layer comes of it or a word why not: small and large paintings, all one colour, noise, half a flat
// colour, a thing that fills its painting.
func TestPaintingsOfAllKindsAreCut(t *testing.T) {
	noise := func(x, y int) color.NRGBA {
		v := uint32(x*7919+y*104729) * 2654435761
		return color.NRGBA{uint8(v >> 8), uint8(v >> 16), uint8(v >> 24), 255}
	}
	grey := func(x, y int) color.NRGBA { return color.NRGBA{120, 120, 120, 255} }
	for _, size := range []image.Point{{66, 66}, {70, 400}, {900, 90}, {320, 200}} {
		on := onWall(size.X, size.Y)
		for what, at := range map[string]func(x, y int) color.NRGBA{"noise": noise, "grey": grey, "the colour": on,
			"half of it": func(x, y int) color.NRGBA {
				if y < size.Y/2 {
					return on(x, y)
				}
				return noise(x, y)
			}, "one side of it": func(x, y int) color.NRGBA {
				if x < size.X/2 {
					return on(x, y)
				}
				return grey(x, y)
			}} {
			pic := painted(size.X, size.Y, at)
			for _, a := range []assetAsk{thingAsk("a boat"), thingAsk("a crate"), band(.5), band(1), band(.05)} {
				for name, find := range map[string]thingsFinder{"nothing": nil, "no thing": func(*image.NRGBA) [][]float64 { return nil }, "all of it": func(img *image.NRGBA) [][]float64 {
					return [][]float64{slices.Repeat([]float64{1}, img.Rect.Dx()*img.Rect.Dy())}
				}} {
					m, _, err := layerMade(assetMade{assetAsk: a, Picture: pic}, find)
					if err == nil && (m.Facts.Pixels[0] < 1 || m.Facts.Pixels[1] < 1 || len(m.Data) == 0) {
						t.Errorf("%s of %v as a %s, found %s: %v", what, size, a.Layer, name, m.Facts.Pixels)
					}
				}
			}
		}
	}
}

// A run paints a layer once more when it can't be cut out cleanly, with plainer words, and takes the first one if the second gives
// none. A thing that's found in its scene isn't painted again. What can't be cut out at all fails, and says so.
func TestALayerIsPaintedOnceMore(t *testing.T) {
	const w, h = 420, 420
	scene, paper := painted(w, h, boatAt(w, h, nightSea(w, h))), painted(w, h, boatAt(w, h, litOn(w, h, 236, 236, 236)))
	var looks []image.Rectangle
	find := func(_ context.Context, img *image.NRGBA) ([][]float64, error) { return likeRed(&looks, 0)(img), nil }
	none := func(context.Context, *image.NRGBA) ([][]float64, error) { return nil, errors.New("this macOS can't") }
	for what, c := range map[string]struct {
		things func(context.Context, *image.NRGBA) ([][]float64, error)
		pics   [][]byte
		drawn  int
		err    string
		cut    string
	}{
		"found in its scene":                 {find, [][]byte{scene}, 1, "", "lifted"},
		"a scene each time, on Linux":        {nil, [][]byte{scene, scene}, 2, "it was painted with surroundings of its own, and couldn't be cut out of them", ""},
		"a scene each time, on an old Mac":   {none, [][]byte{scene, scene}, 2, "surroundings of its own", ""},
		"a scene, and then by itself":        {nil, [][]byte{scene, painted(w, h, boatAt(w, h, onWall(w, h)))}, 2, "", "colour"},
		"on paper, and then in a scene":      {nil, [][]byte{paper, scene}, 2, "", "even"},
		"on paper, and then no picture more": {nil, [][]byte{paper, []byte("broken")}, 2, "", "even"},
	} {
		var words []string
		run := &assetRun{makers: []assetMaker{{Name: "this computer", Image: "draws", Avoids: true}}, things: c.things}
		run.run = func(_ context.Context, _ assetMaker, _ string, input []byte, _ func(string, float64)) ([]StepFile, string, error) {
			words = append(words, string(input))
			return []StepFile{{Name: "p.png", Data: append([]byte("\x89PNG\r\n\x1a\n"), bytes.TrimPrefix(c.pics[min(len(words), len(c.pics))-1], []byte("\x89PNG\r\n\x1a\n"))...)}}, "", nil
		}
		j := run.Make(context.Background(), []assetAsk{thingAsk("a fishing boat at anchor in the rain, a lamp on its mast")})[0]
		if len(words) != c.drawn || (j.err == nil) != (c.err == "") || j.err != nil && !strings.Contains(j.err.Error(), c.err) {
			t.Errorf("%s: painted %d times, %v", what, len(words), j.err)
			continue
		}
		if j.err == nil && (j.made.Cut != c.cut || cameAs[c.cut] == "") {
			t.Errorf("%s: cut by %q, which the log calls %q", what, j.made.Cut, cameAs[j.made.Cut])
		}
		if j.err == nil && (j.made.Facts.Pixels[0] < 190 || j.made.Facts.Pixels[0] > 220) {
			t.Errorf("%s: it's %v", what, j.made.Facts.Pixels)
		}
		if !strings.Contains(words[0], "a fishing boat, a lamp on its mast.") || !strings.Contains(words[0], `"negative":"scenery, landscape, water`) || len(words) > 1 && !strings.Contains(words[1], "one single thing, cut out, in the middle: a fishing boat.") {
			t.Errorf("%s: asked for %q", what, words)
		}
	}
}

// Of two paintings of a shore the first counts when only the second has something to be said against it.
func TestTheBetterOfTwoPaintings(t *testing.T) {
	const w, h = 480, 270
	coat := color.NRGBA{90, 40, 40, 255}
	paper := layerDrawn(t, w, h, litOn(w, h, 235, 235, 235), coat)
	fog := painted(w, h, func(x, y int) color.NRGBA { v := to8(170 - 110*float64(y)/h); return color.NRGBA{v, v, v + 20, 255} })
	good := layerDrawn(t, w, h, onWall(w, h), coat)
	for what, c := range map[string]struct {
		first, second []byte
		fades         bool
		wide          int
	}{"on paper, and then in a fog": {paper, fog, false, w - 8}, "in a fog, and then on paper": {fog, paper, false, w - 8}, "in a fog twice": {fog, fog, true, w - 8}, "in a fog, and then as asked": {fog, good, false, w - 8}} {
		run := &assetRun{}
		j := &assetJob{}
		if _, err := run.layered(j, assetMade{assetAsk: band(.5), Picture: c.first}); !errors.Is(err, errLayerAgain) {
			t.Fatalf("%s: %v", what, err)
		}
		j.redrawn = true
		m, err := run.layered(j, assetMade{assetAsk: band(.5), Picture: c.second})
		if err != nil || (m.Warning != "") != c.fades || m.Facts.Pixels[0] != c.wide {
			t.Errorf("%s: %v, %q, %v", what, err, m.Warning, m.Facts.Pixels)
		}
	}
}
