package main

// assets_layers_own.go: a layer that was painted with surroundings of its own. The strong colour a layer is asked for on
// (assets_layers.go) may be missing, or be there and yet no help: in the first real run of /parallax (Dec 29 2026) all four
// layers came as paintings that hung on a wall of that colour. The boat had its night sky and its sea with it, in a square box; a
// bollard a slab of ground; the far shore a sky that hid the one behind it.
//
// So what's left once the colour is off is looked at. Where that ends in straight lines, like a picture or a slab, or where the
// colour isn't there at all, a thing is cut out by what it is: macOS finds what stands out (assets_lift.go). Ground that hangs
// on the thing is told by a second look at the painting with its edges gone on for a good way, since ground that goes on is no
// longer part of the thing. Land is cut along its outline, where that's far rougher than the whole sky above it. What can be
// done neither way is painted once more, with plainer words, and after that a thing is left out and land fades out at its top.

import (
	"cmp"
	"image"
	"image/draw"
	"math"
	"regexp"
	"slices"
)

// thingsFinder gives, for each thing that stands out in a picture, how much of each point is that thing's (nil: nothing does, or
// nothing here can tell).
type thingsFinder func(img *image.NRGBA) [][]float64

// ---------- which paintings have surroundings of their own ----------

// ends is how straight a cut-out ends, as shares of the box it fills: for which part of its height it goes straight down on both
// sides at once, which part of its width begins in one line at its top, and which ends in one at its foot. round is how near it is
// to an ellipse in all of its outline (1: it is one). ground: it has shoulders, level ones on both sides, below its top.
type ends struct {
	sides, top, foot, round float64
	ground                  bool
}

// endsOf is the box that a cut-out's largest piece fills, and how that ends. A word on the wall beside a painting doesn't count.
func endsOf(solid []float64, w, h int) (box image.Rectangle, e ends) {
	box = image.Rectangle{Min: image.Pt(w, h)}
	first, last := slices.Repeat([]int{h}, w), slices.Repeat([]int{-1}, w) // of each column
	from, to := slices.Repeat([]int{w}, h), slices.Repeat([]int{-1}, h)    // of each row
	for _, i := range largestPiece(solid, w, h) {
		x, y := i%w, i/w
		box.Min.X, box.Min.Y, box.Max.X, box.Max.Y = min(box.Min.X, x), min(box.Min.Y, y), max(box.Max.X, x+1), max(box.Max.Y, y+1)
		first[x], last[x], from[y], to[y] = min(first[x], y), max(last[x], y), min(from[y], x), max(to[y], x)
	}
	if box.Dx() < 16 || box.Dy() < 16 {
		return box.Intersect(image.Rect(0, 0, w, h)), e
	}
	near := max(2, max(box.Dx(), box.Dy())/100) // no painted edge is quite straight
	longest, run, gap := 0, 0, 0
	for y := box.Min.Y; y < box.Max.Y; y++ {
		if from[y]-box.Min.X <= near && box.Max.X-1-to[y] <= near {
			run, gap = run+gap+1, 0
		} else if gap++; gap > near {
			run, gap = 0, 0
		}
		longest = max(longest, run)
	}
	top, foot := 0, 0
	for x := box.Min.X; x < box.Max.X; x++ {
		if first[x]-box.Min.Y <= near {
			top++
		}
		if box.Max.Y-1-last[x] <= near {
			foot++
		}
	}
	level := func(from int) bool {
		at := slices.Sorted(slices.Values(first[from : from+(box.Dx()+11)/12]))
		return at[len(at)*9/10]-at[len(at)/10] <= 2*near && at[len(at)/2]-box.Min.Y > box.Dy()/12
	}
	off, rx, ry := 0.0, float64(box.Dx())/2, float64(box.Dy())/2
	for y := box.Min.Y; y < box.Max.Y; y++ {
		dy := (float64(y-box.Min.Y) + 0.5 - ry) / ry
		half := rx * math.Sqrt(1-dy*dy)
		off += math.Abs(float64(from[y]-box.Min.X)-(rx-half)) + math.Abs(float64(to[y]+1-box.Min.X)-(rx+half))
	}
	return box, ends{float64(longest) / float64(box.Dy()), float64(top) / float64(box.Dx()), float64(foot) / float64(box.Dx()),
		1 - off/(math.Pi*rx*ry), level(box.Min.X) && level(box.Max.X-(box.Dx()+11)/12)}
}

// largestPiece is the largest of a cut-out's pieces, by the points it has.
func largestPiece(solid []float64, w, h int) (most []int) {
	seen := make([]bool, len(solid))
	for start, s := range solid {
		if seen[start] || s < 0.5 {
			continue
		}
		seen[start] = true
		piece := []int{start}
		for q := 0; q < len(piece); q++ {
			i := piece[q]
			for y := max(0, i/w-1); y <= min(h-1, i/w+1); y++ {
				for x := max(0, i%w-1); x <= min(w-1, i%w+1); x++ {
					if j := y*w + x; !seen[j] && solid[j] >= 0.5 {
						seen[j] = true
						piece = append(piece, j)
					}
				}
			}
		}
		if len(piece) > len(most) {
			most = piece
		}
	}
	return most
}

// boxyThing is what has straight sides by nature.
var boxyThing = regexp.MustCompile(`(?i)\b(?:crates?|box(?:es)?|chests?|containers?|doors?|doorways?|gates?|gateways?|signs?|signboards?|billboards?|posters?|mirrors?|windows?|books?|bookcases?|bookshel(?:f|ves)|shel(?:f|ves)|cabinets?|wardrobes?|cupboards?|fridges?|tvs?|televisions?|screens?|phones?|radios?|kiosks?|booths?|huts?|sheds?|cabins?|cottages?|houses?|barns?|towers?|buildings?|shops?|walls?|monoliths?|obelisks?|pillars?|columns?|altars?|gravestones?|tombstones?|suitcases?|cages?|fireplaces?|stoves?|ovens?|trucks?|lorry|lorries|vans?|bus(?:es)?|trams?|wagons?|carriages?|caravans?|flags?|banners?|stalls?|arch(?:es)?|archways?|bridges?|benches|bench|tables?|desks?|beds?|pianos?|clocks?|temples?|chapels?|church(?:es)?|castles?|thrones?|wells?|fountains?|mills?|garages?|trains?|locomotives?|barges?|rafts?|letter|envelopes?|postcards?|parcels?|picture frames?|blackboards?|laptops?)\b`)

// clothThing is what's flat and square by nature. It goes by what the thing itself is, since a boat may have a square sail.
var clothThing = regexp.MustCompile(`(?i)\b(?:sails?|tapestr(?:y|ies)|curtains?|blankets?|quilts?|towels?|cloths?|scrolls?|pages?|papers?|cards?|maps?|aquariums?|tanks?)\b`)

func squareThing(a assetAsk) bool {
	return boxyThing.MatchString(a.Look) || clothThing.MatchString(itself(a))
}

// inAScene says whether what's left of a thing's painting once its flat colour is off is more than that thing: a picture with
// surroundings of its own, or a slab of ground or water that the thing is on. It ends straight on both sides then, and at its
// foot too, or at the painting's own edges, where a thing by itself has air round it. at is where that lies in the painting.
// boxy: the thing itself has straight sides, so only ground beside it tells, or a sky above it.
func inAScene(painting *image.NRGBA, solid []float64, boxy bool) (at image.Rectangle, is bool) {
	w, h := painting.Rect.Dx(), painting.Rect.Dy()
	at, e := endsOf(solid, w, h)
	if e.sides < 0.15 || e.foot < 0.85 && (at.Min.X > 1 || at.Max.X < w-1) {
		return at, false
	}
	whole, top := e.sides >= 0.85 && e.top >= 0.8, at.Min.Y
	at = at.Inset(min(at.Dx(), at.Dy(), w)/250 + 1) // its edges are mixed with the colour behind it
	if !whole {                                     // some of the air above it stays, or the thing would seem to go on up there
		at.Min.Y = max(0, top-h/25)
	}
	if boxy && !e.ground {
		scene, _ := insideOf(painting, nil, at)
		sky, _ := landAlone(scene)
		return at, whole && sky != nil
	}
	return at, true
}

// clearIn is how much of a part of a painting is see-through.
func clearIn(solid []float64, w int, at image.Rectangle) float64 {
	n := 0
	for y := at.Min.Y; y < at.Max.Y; y++ {
		for _, s := range solid[y*w+at.Min.X : y*w+at.Max.X] {
			if s < 0.05 {
				n++
			}
		}
	}
	return float64(n) / float64(max(1, at.Dx()*at.Dy()))
}

// ownSky says whether land was painted as a picture with a sky of its own, on the colour that was to be its sky: it's much higher than
// the land that was asked for, and ends straight at its top and its sides, short of the painting's edges. A level shore or the
// sea goes on to them. at is where that picture lies.
func ownSky(solid []float64, w, h int, size float64) (at image.Rectangle, is bool) {
	at, e := endsOf(solid, w, h)
	is = e.top >= 0.8 && e.sides >= 0.85 && min(at.Min.X, w-at.Max.X) > w/100 && float64(at.Dy()) > 1.25*size*float64(h)
	return at.Inset(min(at.Dx(), at.Dy(), w)/250 + 1), is
}

// plain says whether what was taken off a painting is a backdrop of one neutral tone, as of white or grey paper. A calm sky or a
// foggy sea is as even, but has a colour.
func plain(painting *image.NRGBA, solid []float64) bool {
	var tones [3][]uint8
	for i := 0; i < len(solid); i += 3 {
		if solid[i] == 0 {
			for c := range tones {
				tones[c] = append(tones[c], painting.Pix[4*i+c])
			}
		}
	}
	lo, hi := uint8(255), uint8(0)
	for _, t := range tones {
		if len(t) == 0 {
			return false
		}
		slices.Sort(t)
		if t[len(t)*9/10]-t[len(t)/10] > 2*cutTight {
			return false
		}
		lo, hi = min(lo, t[len(t)/2]), max(hi, t[len(t)/2])
	}
	return hi-lo <= 14 && lo >= 110
}

// dropAfloat takes out what's only half there and hangs on nothing: streaks of rain, and spots where the backdrop came out in another
// colour. A gull is all there, and what goes on beyond the painting's edges, like a branch from above, isn't afloat.
func dropAfloat(solid []float64, w, h int) {
	seen := make([]bool, len(solid))
	for start, s := range solid {
		if seen[start] || s < keyFaint {
			continue
		}
		seen[start] = true
		piece, edge, whole := []int{start}, false, 0
		for q := 0; q < len(piece); q++ {
			x, y := piece[q]%w, piece[q]/w
			edge = edge || x == 0 || y == 0 || x == w-1 || y == h-1
			if solid[piece[q]] >= 0.9 {
				whole++
			}
			for yy := max(0, y-1); yy <= min(h-1, y+1); yy++ {
				for xx := max(0, x-1); xx <= min(w-1, x+1); xx++ {
					if j := yy*w + xx; !seen[j] && solid[j] >= keyFaint {
						seen[j] = true
						piece = append(piece, j)
					}
				}
			}
		}
		if !edge && whole*3 < len(piece) && len(piece) < w*h/50 {
			for _, i := range piece {
				solid[i] = 0
			}
		}
	}
}

// ---------- a thing ----------

const (
	thingLeast = 6    // a thing that's shorter than this part of its painting's longer side would be shown blurred
	thingSides = 0.15 // of an edge of its painting, the part that a thing may reach: a rope goes on beyond it, ground does along all of it
	thingRim   = 4    // how many points two cut-outs of one thing may differ at its outline
)

// thingLooks is how much farther a painting goes on at each side when it's looked at for the ground a thing stands on, in its widths.
var thingLooks = []float64{0.75, 1, 1.5, 2}

// severalThings is a look that asks for more than one thing.
var severalThings = regexp.MustCompile(`(?i)^[^,;.]*\b(?:two|three|four|five|six|seven|several|some|few|many|pair|couple|group|flock|herd|pack|row|swarm|family|crowd|and)\b`)

// liftedOut is a thing cut out of a painting by what it is, or nil. there is how much of each point is left once the flat
// colour is off (nil: there was none), and several that more than one thing was asked for.
func liftedOut(img *image.NRGBA, there []float64, several bool, find thingsFinder) []float64 {
	if find == nil {
		return nil
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	solid := thingMeant(find(img), w, h, several)
	if solid == nil {
		return nil
	}
	for i, v := range there {
		solid[i] = min(solid[i], v)
	}
	if part, _ := reaches(solid, w, h); part > thingSides {
		if solid = offTheGround(img, solid, several, find); solid == nil {
			return nil
		}
	}
	if box, _ := endsOf(solid, w, h); max(box.Dx(), box.Dy())*thingLeast < max(w, h) {
		return nil
	}
	return solid
}

// offTheGround is a thing without the ground that was lifted with it. For that the painting is looked at from farther and farther
// away, with its edges gone on. Of the looks that lose nothing of what stands above the ground the one is taken that leaves
// the least, unless it's alone in that. nil: none does.
func offTheGround(img *image.NRGBA, solid []float64, several bool, find thingsFinder) []float64 {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	much := func(s []float64, rows int) (n float64) {
		for _, v := range s[:rows*w] {
			n += v
		}
		return n
	}
	_, above := reaches(solid, w, h)
	var looks [][]float64
	for _, by := range thingLooks {
		// All of it is made no larger than macOS looks at.
		k := min(1, liftMost/max(float64(w)*(1+2*by), float64(h)*(1+by/2)))
		small := resample(img, max(1, int(k*float64(w))), max(1, int(k*float64(h))))
		sw, sh := small.Rect.Dx(), small.Rect.Dy()
		side, foot := int(by*float64(sw)), int(by*float64(sh)/2)
		all := thingMeant(find(beyondItsEdges(small, side, foot)), sw+2*side, sh+foot, several)
		if all == nil {
			continue
		}
		own := make([]float64, w*h)
		for i := range own {
			own[i] = thereAt(all, sw+2*side, float64(side)+(float64(i%w)+0.5)*float64(sw)/float64(w)-0.5, (float64(i/w)+0.5)*float64(sh)/float64(h)-0.5)
		}
		own = withoutGround(solid, own, w, h)
		if part, _ := reaches(own, w, h); part <= thingSides && much(own, above) >= 0.9*much(solid, above) {
			looks = append(looks, own)
		}
	}
	if len(looks) == 0 {
		return nil
	}
	slices.SortFunc(looks, func(a, b []float64) int { return cmp.Compare(much(a, h), much(b, h)) })
	if len(looks) > 2 && much(looks[1], h) > 1.2*much(looks[0], h) {
		return looks[1]
	}
	return looks[0]
}

// thereAt is how much of a thing is there at a place between the points of a cut-out w points wide.
func thereAt(solid []float64, w int, x, y float64) float64 {
	h := len(solid) / w
	x, y = min(float64(w-1), max(0, x)), min(float64(h-1), max(0, y))
	x0, y0 := int(x), int(y)
	x1, y1, fx, fy := min(w-1, x0+1), min(h-1, y0+1), x-float64(x0), y-float64(y0)
	return (solid[y0*w+x0]*(1-fx)+solid[y0*w+x1]*fx)*(1-fy) + (solid[y1*w+x0]*(1-fx)+solid[y1*w+x1]*fx)*fy
}

// thingMeant is the largest of what stands out in a picture, with what touches it: a rider belongs to the camel, a boat far away
// doesn't belong to the lighthouse. Where several were asked for, it's all that aren't far smaller than the largest.
func thingMeant(things [][]float64, w, h int, several bool) []float64 {
	size := make([]int, len(things))
	for k, t := range things {
		for _, v := range t {
			if v >= 0.5 {
				size[k]++
			}
		}
	}
	if len(things) == 0 || slices.Max(size) == 0 {
		return nil
	}
	most := slices.Index(size, slices.Max(size))
	meant, by, taken := slices.Clone(things[most]), max(2, max(w, h)/100), map[int]bool{most: true}
	for k := 0; k < len(things); k++ {
		if taken[k] || !(several && float64(size[k]) >= liftPart*float64(size[most])) && !touches(meant, things[k], w, h, by) {
			continue
		}
		for i, v := range things[k] {
			meant[i] = max(meant[i], v)
		}
		taken[k], k = true, -1 // now others may touch it
	}
	return meant
}

// touches says whether some of b is within so many points of a.
func touches(a, b []float64, w, h, by int) bool {
	for i, v := range b {
		if v < 0.5 {
			continue
		}
		for _, d := range [5]image.Point{{}, {X: by}, {X: -by}, {Y: by}, {Y: -by}} {
			if p := image.Pt(i%w, i/w).Add(d); p.In(image.Rect(0, 0, w, h)) && a[p.Y*w+p.X] >= 0.5 {
				return true
			}
		}
	}
	return false
}

// reaches is the part of a painting's left, right or upper edge that a thing reaches, whichever is the most, and how many rows
// there are above the first one where it reaches a side.
func reaches(solid []float64, w, h int) (part float64, above int) {
	left, right, top := 0, 0, 0
	above = h
	for y := range h {
		if max(solid[y*w], solid[y*w+1]) >= 0.5 {
			left, above = left+1, min(above, y)
		}
		if max(solid[y*w+w-1], solid[y*w+w-2]) >= 0.5 {
			right, above = right+1, min(above, y)
		}
	}
	for x := range w {
		if max(solid[x], solid[w+x]) >= 0.5 {
			top++
		}
	}
	return max(float64(max(left, right))/float64(h), float64(top)/float64(w)), above
}

// beyondItsEdges is a painting that goes on for so far at both sides and below, by its outermost strips to and fro. Ground that
// ends with the painting is taken for a part of the thing on it; ground that goes on isn't.
func beyondItsEdges(img *image.NRGBA, side, foot int) *image.NRGBA {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	strip := min(w, h, max(8, w/15))
	back := func(n int) int {
		n %= 2 * strip
		return min(n, 2*strip-1-n)
	}
	out := image.NewNRGBA(image.Rect(0, 0, w+2*side, h+foot))
	for i := range (w + 2*side) * (h + foot) {
		x, y := i%(w+2*side)-side, i/(w+2*side)
		switch {
		case y >= h: // more of the ground at its side, not of what lies under the thing
			x, y = back(x+side), h-1-back(y-h)
		case x < 0:
			x = back(-1 - x)
		case x >= w:
			x = w - 1 - back(x-w)
		}
		copy(out.Pix[4*i:4*i+4], img.Pix[4*(y*w+x):])
	}
	return out
}

// withoutGround takes out of a cut-out what a second look didn't take for the thing (own), where it goes on beyond the painting's
// sides or its foot over a good part of them. A thin rope that only the first look has seen stays, also one that leads out there.
func withoutGround(solid, own []float64, w, h int) []float64 {
	out, known := slices.Clone(solid), wider(own, w, h, thingRim)
	seen := make([]bool, w*h)
	for start := range solid {
		if seen[start] || known[start] || solid[start] < 0.1 {
			continue
		}
		seen[start] = true
		piece, left, right, foot := []int{start}, 0, 0, 0
		for q := 0; q < len(piece); q++ {
			i := piece[q]
			x, y := i%w, i/w
			switch { // not at the very edge, where a painting is no longer quite there
			case x == 2:
				left++
			case x == w-3:
				right++
			}
			if y == h-3 {
				foot++
			}
			for _, j := range [4]int{i - 1, i + 1, i - w, i + w} {
				if j == i-1 && x == 0 || j == i+1 && x == w-1 || j == i-w && y == 0 || j == i+w && y == h-1 || seen[j] || known[j] || solid[j] < 0.1 {
					continue
				}
				seen[j] = true
				piece = append(piece, j)
			}
		}
		if max(float64(max(left, right))/float64(h), float64(foot)/float64(w)) < 0.1 {
			continue
		}
		for _, i := range piece { // with the rim between the two
			x, y := i%w, i/w
			for yy := max(0, y-thingRim-1); yy <= min(h-1, y+thingRim+1); yy++ {
				for xx := max(0, x-thingRim-1); xx <= min(w-1, x+thingRim+1); xx++ {
					out[yy*w+xx] = min(out[yy*w+xx], own[yy*w+xx])
				}
			}
		}
	}
	return out
}

// wider says where a cut-out is there, or within so many points of it.
func wider(solid []float64, w, h, by int) []bool {
	return withinReach(w, h, by, func(i int) bool { return solid[i] >= 0.5 })
}

// besideNot says where something isn't, or ends within so many points.
func besideNot(is []bool, w, h, by int) []bool {
	return withinReach(w, h, by, func(i int) bool { return !is[i] })
}

// withinReach says which points are within so many of one that's meant, across and up and down.
func withinReach(w, h, by int, meant func(i int) bool) []bool {
	across, out := make([]bool, w*h), make([]bool, w*h)
	for i := range across {
		if meant(i) {
			for x := max(0, i%w-by); x <= min(w-1, i%w+by); x++ {
				across[i/w*w+x] = true
			}
		}
	}
	for i, is := range across {
		if is {
			for y := max(0, i/w-by); y <= min(h-1, i/w+by); y++ {
				out[y*w+i%w] = true
			}
		}
	}
	return out
}

// softEnds lets a thing go over into nothing where its painting's edge cuts it off, or one would see that it ends in a line.
func softEnds(solid []float64, w, h int) {
	by := max(4, max(w, h)/25)
	down := func(at func(k int) int) {
		if solid[at(0)] < 0.5 && solid[at(1)] < 0.5 {
			return
		}
		for k := range min(by, w, h) {
			solid[at(k)] *= float64(k) / float64(by)
		}
	}
	for y := range h {
		down(func(k int) int { return y*w + k })
		down(func(k int) int { return y*w + w - 1 - k })
	}
	for x := range w {
		down(func(k int) int { return k*w + x })
		down(func(k int) int { return (h-1-k)*w + x })
	}
}

// ---------- land under a sky of its own ----------

const (
	skySide  = 480  // how wide a painting is made for finding its land
	skyTwice = 2    // the land's outline is at least this many times as rough as the roughest place one has to cross in the sky
	skyMore  = 0.03 // and between the one and the other the sky grows by no more than this part of the painting
	skyFaint = 4    // a sky may always be this rough: an outline fainter than twice that is none
	skyLike  = 0.8  // no more than this of the land's edge has a colour that the sky has as well (of 58 real outlines one had more)
	skyRim   = 5    // how far into the land there may be some of the sky's colour, in points of the small painting
)

// landAlone cuts land out of a painting along its outline: from the upper edge down all that's calm is sky, as far as something
// much rougher ends it, all along. behind is the sky's colour at a point. nil: no such outline can be told for sure, as in fog,
// or where a calm sea goes on to the foot.
func landAlone(img *image.NRGBA) (solid []float64, behind func(i int) (r, g, b float64)) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	small := withoutStreaks(shrinkNRGBA(img, skySide))
	sw, sh := small.Rect.Dx(), small.Rect.Dy()
	way := roughestWay(roughness(small), sw, sh)
	most := roughestSky(way, sw, sh)
	if most == 0 {
		return nil, nil
	}
	land := landUnder(way, sw, sh, most)
	if likeTheSky(small, land, func(i int) bool { return int(way[i]) <= most }) > skyLike { // it's the edge of a cloud
		return nil, nil
	}
	bleed(small, land, 3*skyRim) // the sky's colour goes on behind the land's edge
	near := besideNot(land, sw, sh, skyRim)
	at := func(i int) int { return min(sh-1, i/w*sh/h)*sw + min(sw-1, i%w*sw/w) }
	behind = func(i int) (r, g, b float64) {
		c := small.Pix[4*at(i):]
		return float64(c[0]), float64(c[1]), float64(c[2])
	}
	unlike := func(i int) float64 {
		r, g, b := behind(i)
		return max(math.Abs(float64(img.Pix[4*i])-r), math.Abs(float64(img.Pix[4*i+1])-g), math.Abs(float64(img.Pix[4*i+2])-b))
	}
	var grain []float64 // how much the sky's paint varies right above the land
	for i := 0; i < w*h; i += 3 {
		if j := at(i); !land[j] && j+3*sw < len(land) && land[j+3*sw] {
			grain = append(grain, unlike(i))
		}
	}
	if len(grain) == 0 {
		return nil, nil
	}
	slices.Sort(grain)
	least := max(4, grain[len(grain)*9/10])
	solid = make([]float64, w*h)
	var next []int
	for i := range solid {
		if land[at(i)] {
			solid[i] = 1
		} else {
			next = append(next, i)
		}
	}
	for q := 0; q < len(next); q++ { // into the rim, as long as that's like the sky
		i := next[q]
		x, y := i%w, i/w
		for _, j := range [4]int{i - 1, i + 1, i - w, i + w} {
			if j == i-1 && x == 0 || j == i+1 && x == w-1 || j == i-w && y == 0 || j == i+w && y == h-1 || solid[j] != 1 || !near[at(j)] {
				continue
			}
			if solid[j] = min(0.999, max(0, unlike(j)/least-1)); solid[j] < 0.5 {
				next = append(next, j)
			}
		}
	}
	return solid, behind
}

// withoutStreaks takes the grain out of a painting, and what's as thin as rain.
func withoutStreaks(img *image.NRGBA) *image.NRGBA {
	const by = 2
	w, h := img.Rect.Dx(), img.Rect.Dy()
	out := image.NewNRGBA(img.Rect)
	near := make([]uint8, 0, (2*by+1)*(2*by+1))
	for i := range w * h {
		x, y := i%w, i/w
		for c := range 3 {
			near = near[:0]
			for yy := max(0, y-by); yy <= min(h-1, y+by); yy++ {
				for xx := max(0, x-by); xx <= min(w-1, x+by); xx++ {
					near = append(near, img.Pix[4*(yy*w+xx)+c])
				}
			}
			slices.Sort(near)
			out.Pix[4*i+c] = near[len(near)/2]
		}
		out.Pix[4*i+3] = 255
	}
	return out
}

// roughness is how much the colour changes round each point.
func roughness(img *image.NRGBA) []uint8 {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	out := make([]uint8, w*h)
	for i := range out {
		x, y := i%w, i/w
		for c := range 3 {
			lo, hi := uint8(255), uint8(0)
			for yy := max(0, y-1); yy <= min(h-1, y+1); yy++ {
				for xx := max(0, x-1); xx <= min(w-1, x+1); xx++ {
					v := img.Pix[4*(yy*w+xx)+c]
					lo, hi = min(lo, v), max(hi, v)
				}
			}
			out[i] = max(out[i], hi-lo)
		}
	}
	return out
}

// roughestWay is, for each point, the roughest place on the calmest way there from the upper edge.
func roughestWay(rough []uint8, w, h int) []uint8 {
	way := slices.Repeat([]uint8{255}, w*h)
	var next [256][]int
	for x := range w {
		way[x], next[rough[x]] = rough[x], append(next[rough[x]], x)
	}
	for r := range next {
		for q := 0; q < len(next[r]); q++ {
			i := next[r][q]
			if int(way[i]) != r { // there was a calmer one
				continue
			}
			x, y := i%w, i/w
			for _, j := range [4]int{i - 1, i + 1, i - w, i + w} {
				if j == i-1 && x == 0 || j == i+1 && x == w-1 || j == i-w && y == 0 || j == i+w && y == h-1 {
					continue
				}
				if to := max(way[i], rough[j]); to < way[j] {
					way[j], next[to] = to, append(next[to], j)
				}
			}
		}
	}
	return way
}

// landUnder is the land when the sky may be as rough as most: all else that hangs together with the lower edge. A cloud, the moon
// and a gull hang on nothing.
func landUnder(way []uint8, w, h, most int) []bool {
	land := make([]bool, w*h)
	var next []int
	for i := w * (h - 1); i < w*h; i++ {
		if int(way[i]) > most {
			land[i], next = true, append(next, i)
		}
	}
	for q := 0; q < len(next); q++ {
		i := next[q]
		for y := max(0, i/w-1); y <= min(h-1, i/w+1); y++ {
			for x := max(0, i%w-1); x <= min(w-1, i%w+1); x++ {
				if j := y*w + x; !land[j] && int(way[j]) > most {
					land[j], next = true, append(next, j)
				}
			}
		}
	}
	return land
}

// roughestSky is how rough a sky may be so that it's all of the sky and none of the land (0: that can't be told). There the
// sky stays as large as it is, however much more it might cross, up to twice as much.
func roughestSky(way []uint8, w, h int) int {
	var part []float64 // how much is sky, by how rough that may be
	for r := 0; r < 200; r++ {
		sky := 0
		for i, is := range landUnder(way, w, h, r) {
			if !is && i >= w*(h-1) { // it goes on to the foot, so it's no longer a sky
				sky = -1
				break
			} else if !is {
				sky++
			}
		}
		if sky < 0 {
			break
		}
		part = append(part, float64(sky)/float64(w*h))
	}
	from, to, run := 0, 0, false // the last such stretch: before it, clouds may have ended the sky
	for r := skyFaint; r*skyTwice < len(part); r++ {
		is := part[r] >= 0.08 && part[r] <= 0.92 && part[r*skyTwice]-part[r] <= skyMore
		if is && !run {
			from = r
		}
		if run = is; is {
			to = r * skyTwice
		}
	}
	return int(math.Sqrt(float64(from * to)))
}

// likeTheSky is how much of the land's edge has a colour that's found in the sky too, where that's calm.
func likeTheSky(img *image.NRGBA, land []bool, calm func(i int) bool) float64 {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	tone := func(i int) [3]uint8 { return [3]uint8{img.Pix[4*i] / 8, img.Pix[4*i+1] / 8, img.Pix[4*i+2] / 8} }
	tones := map[[3]uint8]int{}
	for i := range land {
		if calm(i) {
			tones[tone(i)]++
		}
	}
	rim, edge := besideNot(land, w, h, 2), besideNot(land, w, h, 9)
	all, like := 0, 0
	for i, is := range land {
		if !is || !edge[i] || rim[i] {
			continue
		}
		all++
		t := tone(i)
		for _, n := range [7][3]uint8{t, {t[0] - 1, t[1], t[2]}, {t[0] + 1, t[1], t[2]}, {t[0], t[1] - 1, t[2]}, {t[0], t[1] + 1, t[2]}, {t[0], t[1], t[2] - 1}, {t[0], t[1], t[2] + 1}} {
			if tones[n] > w*h/5000 {
				like++
				break
			}
		}
	}
	return float64(like) / float64(max(1, all))
}

// insideOf is a part of a painting by itself, with what's left of it there (nil: nothing's known of that).
func insideOf(img *image.NRGBA, solid []float64, at image.Rectangle) (*image.NRGBA, []float64) {
	out := image.NewNRGBA(image.Rect(0, 0, at.Dx(), at.Dy()))
	draw.Draw(out, out.Rect, img, at.Min, draw.Src)
	if solid == nil {
		return out, nil
	}
	left := make([]float64, 0, at.Dx()*at.Dy())
	for y := at.Min.Y; y < at.Max.Y; y++ {
		left = append(left, solid[y*img.Rect.Dx()+at.Min.X:y*img.Rect.Dx()+at.Max.X]...)
	}
	return out, left
}
