package main

// assets_layers_second.go: a second backdrop. Asked for a thing on a flat colour, some painters put another one between the two, or
// round them both. In the first real try of these orders (Dec 29 2026) a hay cart stood on a pale green disc that lay on the magenta,
// and a boat's magenta was a disc itself, with white in the painting's four corners. The colour was there, so both counted as painted
// as asked, and the disc and the corners stayed.
//
// So what's left once the colour is off is looked at again: whether it ends in one calm colour all round, or has one in the
// painting's corners, with something else inside. A thing may be like that as well: a tent with a dark door, a shield with a lion on
// it. A disc or a sheet is told by its shape, unless the thing itself has that by nature. Any other shape is a backdrop's only
// where macOS leaves it out of what it lifts (assets_lift.go): it takes the whole tent. It's no judge of discs, of which it took
// more than half for a part of what stood on them. The second colour is then taken off like the first, which is cleaner than what
// macOS lifts, and goes between the spokes of a wheel too.

import (
	"image"
	"regexp"
	"slices"
	"sync"
)

const (
	secondEven  = 0.9   // this much of an outline has one colour where a second backdrop ends: the disc's had it all, a night sky two thirds
	secondEdge  = 0.75  // of a painting's edges it's less: a line drawn round the disc may lie along them, and the thing may reach them
	secondRound = 0.985 // and a disc is this near to an ellipse: the painted one was .998, a heap of sand .98, a hot-air balloon .83
	secondApart = 100   // what's between two backdrops, their mix and a line drawn round the disc, is this part of a painting wide
	secondOwn   = 0.2   // more than this of a calm colour in what macOS lifts, and it's the thing's own
)

// roundThing is what's round by nature, as a disc is. It goes by what the thing itself is: a hay cart with big wheels isn't one. A
// balloon isn't either, which has a basket or a knot, and stands before a disc as often as anything else.
var roundThing = regexp.MustCompile(`(?i)\b(?:(?:snow|cannon|foot|basket|fire|eye|crystal )?balls?|globes?|orbs?|spheres?|bubbles?|(?:full )?moons?|suns?|planets?|dis[ck]s?|circles?|rings?|hoops?|wheels?|clocks?|watch(?:es)?|coins?|medals?|medallions?|amulets?|badges?|buttons?|plates?|platters?|dish(?:es)?|bowls?|trays?|pans?|lids?|shields?|drums?|gongs?|cymbals?|tambourines?|records?|targets?|dartboards?|portholes?|lens(?:es)?|mirrors?|compass(?:es)?|dials?|gauges?|sundials?|astrolabes?|seals?|shells?|eggs?|fruits?|oranges?|apples?|peach(?:es)?|tomato(?:es)?|pumpkins?|melons?|pizzas?|pies?|tarts?|cakes?|cookies?|donuts?|doughnuts?|lollipops?|cheeses?|manholes?|hatch(?:es)?|trampolines?|ponds?|puddles?|wreaths?|mandalas?|rosettes?|windows?|portals?|saucers?|ufos?|eyes?|turntables?|carousels?|roundabouts?|emblems?|logos?|symbols?|crests?|sigils?|signs?|cushions?|pillows?|rugs?|carpets?|brooch(?:es)?|lockets?|cameos?|tokens?|pearls?|beads?|gems?|buoys?|roulettes?|cogs?|gears?|hubcaps?|tyres?|tires?|craters?|monocles?|magnifying glass(?:es)?|bread|buns?|loa(?:f|ves)|pancakes?|burgers?|hamburgers?|puddings?|lemons?|limes?|plums?|cherr(?:y|ies)|berr(?:y|ies)|nests?|heaps?|piles?|mounds?|round|circular|oval|spherical)\b`)

// offSecond takes a second backdrop off a thing, and gives its rim in img its own colour back (nil: there's none). disc: it's in a
// disc that has more than one colour, or there's nothing else in it.
func offSecond(img, painting *image.NRGBA, solid []float64, a assetAsk, find thingsFinder) (own []float64, disc bool) {
	w, h := painting.Rect.Dx(), painting.Rect.Dy()
	lifted := sync.OnceValue(func() (all []float64) { // whatever macOS takes for a thing in it
		if find == nil {
			return nil
		}
		for _, one := range find(painting) {
			if all == nil {
				all = make([]float64, w*h)
			}
			for i, v := range one {
				all[i] = max(all[i], v)
			}
		}
		return all
	})
	// Whether a calm colour is the thing's own. unknown: macOS can't be asked, or it lifts something else.
	belongs := func(back []bool, rest []float64) (is, unknown bool) {
		all := lifted()
		if all == nil {
			return false, true
		}
		calm, in, thing, seen := 0, 0, 0, 0
		for i, v := range all {
			if back[i] {
				if calm++; v >= 0.5 {
					in++
				}
			} else if rest[i] >= 0.5 {
				if thing++; v >= 0.5 {
					seen++
				}
			}
		}
		return float64(in) > secondOwn*float64(calm), 2*seen < thing
	}

	if at := inTheCorners(painting, solid); at != nil {
		if rest, back, colour := withoutColour(painting, solid, at); rest != nil {
			is, unknown := false, false
			if joined := reachedFrom(w, h, at, func(_, j int) bool { return solid[j] >= 0.5 }); joined[largestPiece(rest, w, h)[0]] {
				is, unknown = belongs(back, rest) // it may be a cave's dark wall, round its mouth
			}
			if !is && !unknown {
				ownRim(img, painting, rest, back, colour)
				own, solid = rest, rest
			}
		}
	}
	_, e := endsOf(solid, w, h)
	disc = e.round >= secondRound && !roundThing.MatchString(itself(a))
	sheet := e.sides >= 0.85 && e.top >= 0.8 && !squareThing(a)
	at := justInside(solid, w, h)
	if _, even := oneColour(painting, at, secondEven); !even {
		return own, disc
	}
	if rest, back, colour := withoutColour(painting, solid, at); rest != nil {
		is, unknown := false, false
		if !disc && !sheet {
			is, unknown = belongs(back, rest)
		}
		if !is && !unknown {
			ownRim(img, painting, rest, back, colour)
			return rest, false
		}
	}
	return own, disc
}

// inTheCorners are the points of a painting's edges that are still there once its flat colour is off, if they're one colour and fill
// two of its corners or more, one of them above (nil: they don't, or it's ground that fills the lower two). The flat colour has to
// be one area then, as it is behind a thing, and no blossoms.
func inTheCorners(painting *image.NRGBA, solid []float64) (at []int) {
	w, h := painting.Rect.Dx(), painting.Rect.Dy()
	full, above, side := 0, false, max(3, min(w, h)/50)
	for k := range 4 {
		n := 0
		for i := range side * side {
			x, y := i%side, i/side
			if k%2 == 1 {
				x = w - 1 - x
			}
			if k > 1 {
				y = h - 1 - y
			}
			if solid[y*w+x] >= 0.9 {
				n++
			}
		}
		if n*10 >= side*side*9 {
			full, above = full+1, above || k < 2
		}
	}
	if full < 2 || !above {
		return nil
	}
	for i, s := range solid {
		if x, y := i%w, i/w; s >= 0.9 && (x == 0 || y == 0 || x == w-1 || y == h-1) {
			at = append(at, i)
		}
	}
	if _, even := oneColour(painting, at, secondEdge); !even {
		return nil
	}
	gone := make([]float64, w*h)
	n := 0
	for i, s := range solid {
		if s < 0.5 {
			gone[i], n = 1, n+1
		}
	}
	if len(largestPiece(gone, w, h))*2 < n {
		return nil
	}
	return at
}

// justInside are the points right inside the outline of a cut-out's largest piece, past its rim.
func justInside(solid []float64, w, h int) (at []int) {
	by, is := max(2, max(w, h)/200), make([]bool, w*h)
	for _, i := range largestPiece(solid, w, h) {
		is[i] = true
	}
	rim, in := besideNot(is, w, h, by), besideNot(is, w, h, 2*by)
	for i := range is {
		if in[i] && !rim[i] {
			at = append(at, i)
		}
	}
	return at
}

// oneColour is the middle one of some points' colours, and whether so much of them has it.
func oneColour(img *image.NRGBA, at []int, much float64) (c [3]int, is bool) {
	if len(at) == 0 {
		return c, false
	}
	for k := range c {
		v := make([]uint8, len(at))
		for n, i := range at {
			v[n] = img.Pix[4*i+k]
		}
		slices.Sort(v)
		c[k] = int(v[len(v)/2])
	}
	n := 0
	for _, i := range at {
		if offColour(img, i, c) <= cutTight {
			n++
		}
	}
	return c, float64(n) >= much*float64(len(at))
}

// offColour is how far a point's colour is from another.
func offColour(img *image.NRGBA, i int, c [3]int) (d int) {
	for k, v := range c {
		d = max(d, abs(int(img.Pix[4*i+k])-v))
	}
	return d
}

// reachedFrom is all that's reached from some points, step by step, where a step from one point to the next may be taken.
func reachedFrom(w, h int, from []int, may func(i, j int) bool) []bool {
	is, next := make([]bool, w*h), slices.Clone(from)
	for _, i := range from {
		is[i] = true
	}
	for q := 0; q < len(next); q++ {
		i := next[q]
		x, y := i%w, i/w
		for _, j := range [4]int{i - 1, i + 1, i - w, i + w} {
			if j == i-1 && x == 0 || j == i+1 && x == w-1 || j == i-w && y == 0 || j == i+w && y == h-1 || is[j] || !may(i, j) {
				continue
			}
			is[j], next = true, append(next, j)
		}
	}
	return is
}

// withoutColour is a cut-out without a second backdrop: what has the colour of the points at and hangs together with them. A soft
// shadow on it stays, unlike one on white paper (offEven), or a dark coat before a dark disc would go with that. back says where it
// was. nil: what's left then is no thing.
func withoutColour(painting *image.NRGBA, solid []float64, at []int) (rest []float64, back []bool, colour [3]int) {
	w, h := painting.Rect.Dx(), painting.Rect.Dy()
	colour, _ = oneColour(painting, at, 0)
	its := func(i int) bool { return solid[i] >= 0.5 && offColour(painting, i, colour) <= cutTight }
	back = reachedFrom(w, h, slices.DeleteFunc(slices.Clone(at), func(i int) bool { return !its(i) }), func(_, j int) bool { return its(j) })
	// Between two spokes it's seen as well. Not where it's white, grey or dark, which most things are somewhere.
	if most := slices.Max(colour[:]); most >= 128 && most-slices.Min(colour[:]) > 14 {
		other := make([]float64, w*h)
		for i := range other {
			if back[i] || !its(i) {
				other[i] = 1
			}
		}
		for _, gap := range pieces(other, w, h) {
			for _, i := range gap {
				back[i] = back[i] || len(gap)*40000 >= w*h
			}
		}
	}
	by := max(4, max(w, h)/secondApart)
	clear := withinReach(w, h, by, func(i int) bool { return solid[i] < 0.05 })
	beside := withinReach(w, h, by, func(i int) bool { return back[i] })
	atEdge := func(i int) bool { return min(i%w, i/w, w-1-i%w, h-1-i/w) < by }
	out := false // it goes on beyond the painting's edges, so the rim may lie along them
	for i, is := range back {
		out = out || is && atEdge(i)
	}
	rest = besideBackdrop(back, w, h)
	for i, s := range solid {
		if rest[i] = min(rest[i], s); clear[i] && (beside[i] || out && atEdge(i)) {
			rest[i] = 0
		}
	}
	if box, _ := endsOf(rest, w, h); max(box.Dx(), box.Dy())*thingLeast < max(w, h) {
		return nil, nil, colour
	}
	return rest, back, colour
}

// ownRim gives a cut-out's rim its own colour back where it's mixed with a second backdrop, and drops what's left beside that and hangs
// on nothing: scraps of the disc's own rim, and flecks that were painted on it.
func ownRim(img, painting *image.NRGBA, rest []float64, back []bool, colour [3]int) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	clean, much := &image.NRGBA{Pix: slices.Clone(img.Pix), Stride: img.Stride, Rect: img.Rect}, slices.Clone(rest)
	cleanRim(clean, painting.Pix, much, func(int) (r, g, b float64) { return float64(colour[0]), float64(colour[1]), float64(colour[2]) })
	for i, near := range withinReach(w, h, 3, func(i int) bool { return back[i] }) { // elsewhere it was mixed with the first
		if near {
			copy(img.Pix[4*i:4*i+3], clean.Pix[4*i:])
			rest[i] = much[i]
		}
	}
	none, by := make([]float64, w*h), max(4, max(w, h)/secondApart)
	for i, s := range rest {
		if s < 0.02 {
			none[i] = 1
		}
	}
	beside := withinReach(w, h, by, func(i int) bool { return back[i] })
	for _, scrap := range pieces(none, w, h) {
		whole, near := 0, false
		for _, i := range scrap {
			x, y := i%w, i/w
			if near = near || beside[i] || min(x, y, w-1-x, h-1-y) < by; rest[i] >= 0.9 {
				whole++
			}
		}
		if near && whole*10000 < w*h {
			for _, i := range scrap {
				rest[i] = 0
			}
		}
	}
}

// mostOf says whether a cut-out has most of what another one has.
func mostOf(some, all []float64) bool {
	n, of := 0.0, 0.0
	for i, v := range all {
		n, of = n+some[i], of+v
	}
	return n > 0.7*of
}
