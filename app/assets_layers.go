package main

// assets_layers.go: a painting in layers. A skill whose header says "assets: layers" (/parallax) has its chat ask for
// four to six pictures, from the sky to what's right before the camera. The picture tools draw them on all computers that
// have one, and Chimera cuts every one but the sky out here, so that its page can move a slow camera through them.
//
// No picture tool gives a clear background. So a layer is drawn on one strong colour that its words have nothing of, as
// plants are (assets_cut_key.go), and taken off it by that colour; assets_layers_words.go has the order for it. Where a tool
// painted a whole scene there, assets_layers_own.go cuts the thing or the land out of that, and where it put a second backdrop
// behind the thing or round it all, assets_layers_second.go takes that off as well. What still has a backdrop of its own
// is drawn once more, and then it loses it where that's one even colour, else its upper part fades out.
//
// The writer of the page doesn't see its pictures. So it's given the list of layers ready to put in, with what Chimera
// measured: where the lights are that can flicker, and the colour of the air. What of a chat's requests is a layer at all, and
// which it has already, stands in assets_layers_chat.go.

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"log"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// What a layer is (assetAsk.Layer): the picture behind all, whole; one that goes from edge to edge at the foot of the
// picture, cut out along its top; or a thing that stands by itself, cut out all round.
const (
	layerBack  = "back"
	layerBand  = "band"
	layerThing = "thing"

	layersMost   = 7    // more would only hide each other
	layerKeyed   = 45.0 // how much of a strong colour a point has, at least, to be backdrop: some paint pure magenta as violet
	layerKeyArea = 0.06 // and how much of a picture that has to be
	layerVeil    = 0.08 // more than this of it half there, and it isn't a flat colour that was painted, but a sky
)

// layersChat says whether one of these skills makes its pages of painted layers.
func (a *App) layersChat(names []string) bool {
	return a.skills != nil && slices.ContainsFunc(names, func(n string) bool { sk, ok := a.skills.Get(n); return ok && sk.Layers })
}

// canPaint says whether a picture tool is ready for such a chat, on this computer or in the network.
func (a *App) canPaint(req chatReq) bool {
	picture, _, _, _ := assetAbilities(a.assetMakers(req.pluginScope()))
	return picture
}

// noLayersHere is why an engine's chat can't have such a skill's layers painted: it has no tools, or none that asks for them.
func noLayersHere(called []Skill, tools bool) string {
	i := max(0, slices.IndexFunc(called, func(sk Skill) bool { return sk.Layers }))
	if tools { // it began before there was one
		return fmt.Sprintf("/%s has pictures painted, which this chat can't ask for: start a new chat for it, or pick a model in Ollama", called[i].Name)
	}
	return fmt.Sprintf("/%s has pictures painted, which this model can't ask for: pick a model in Ollama for it", called[i].Name)
}

// noLayersWhy is why a message that calls such a skill can't be answered now ("": it can). It's said before anything is
// begun: without pictures there's nothing to move through. One that has its pictures already may go on with them.
func (a *App) noLayersWhy(sess *Session, req chatReq, called []Skill) string {
	given := givenSkills(sess)
	i := slices.IndexFunc(called, func(sk Skill) bool { return sk.Layers && !given[sk.Name] })
	if i < 0 {
		return ""
	}
	name := "/" + called[i].Name
	if detailOf(req.Detail) == "off" {
		return name + " is made of painted pictures, and this message wants nothing made for it: leave that out, or leave out " + name
	}
	if !a.canPaint(req) {
		return name + " needs a picture tool to paint its layers, and none is ready on this computer or in the network. Models → Browse installs one, under Picture and 3D tools"
	}
	return ""
}

var backWords = regexp.MustCompile(`^(?:(?:[a-z0-9]+-)*(?:sky|skies|heavens?|backdrop|background)|(?:the-)?(?:back|backmost|farthest))(?:-\d+)?$`)

// forLayers is what a painting in layers asks for, from the farthest to the nearest: one picture is behind all, the others are
// cut out, and all are painted alike, in the first style that's given or in this one. had are the layers the chat has. whole
// says that these are a painting of their own; else each takes the place of the one of its name there, or joins them.
func forLayers(asks []assetAsk, had map[string]keptLayer, style string) (out []assetAsk, whole bool) {
	out = slices.Clone(asks)
	back := slices.IndexFunc(out, func(a assetAsk) bool { return a.Kind == kindSky })
	if back < 0 {
		back = slices.IndexFunc(out, func(a assetAsk) bool { return backWords.MatchString(a.Name) || had[a.Name].Is == layerBack })
	}
	if back < 0 && len(had) == 0 { // a sky that isn't called one; where there is one, what's asked for goes before it
		back = slices.IndexFunc(out, func(a assetAsk) bool { return !standsAlone(a.Kind) })
	}
	again, fresh := 0, 0 // of what's before the sky
	for i, a := range out {
		if _, ok := had[a.Name]; ok && i != back {
			again++
		} else if i != back {
			fresh++
		}
	}
	if whole = len(had) == 0 || back >= 0 && fresh > 1 && fresh >= again; whole {
		had = nil
	}
	if back > 0 { // the order they were given in is theirs from far to near, but for this one
		first := out[back]
		out = slices.Insert(slices.Delete(out, back, back+1), 0, first)
	}
	given := ""
	for _, a := range out {
		given = firstOf(given, a.Style)
	}
	style, theirs := firstOf(given, style), "" // theirs: how the ones there are painted
	for _, n := range slices.Sorted(maps.Keys(had)) {
		theirs = firstOf(theirs, had[n].Style)
	}
	bands, n := 0, 0
	night := slices.ContainsFunc(out, func(a assetAsk) bool { return byNight.MatchString(a.Look + " " + firstOf(a.Style, style, theirs)) })
	for i := range out {
		a := &out[i]
		was, known := had[a.Name]
		if isBack := i == 0 && back >= 0; isBack != (was.Is == layerBack) {
			was, known = keptLayer{}, false
			if isBack && len(had) > 0 { // another sky takes the place of the one there is
				known = slices.ContainsFunc(slices.Collect(maps.Values(had)), func(l keptLayer) bool { return l.Is == layerBack })
			}
		}
		if a.Size <= 0 || a.Size > 1 || a.Size == assetDefaultSize[a.Kind] { // it says nothing: a thing gets a metre then
			a.Size = was.Size
		}
		switch {
		case i == 0 && back >= 0:
			a.Layer, a.Size = layerBack, 1
		case known:
			a.Layer = was.Is
		case standsAlone(a.Kind):
			a.Layer = layerThing
		default:
			a.Layer = layerBand
		}
		a.Shape = "landscape"
		if a.Layer == layerThing {
			a.Shape, a.Size = "square", firstPositive(a.Size, 0.35)
		} else if a.Layer == layerBand {
			bands++
		}
		a.Lamps = a.Layer != layerBack && (night || givesLight(a.Look) || was.Lamps)
		a.Look = firstOf(a.Look, strings.ReplaceAll(a.Name, "-", " ")) // asked for from the shelf, where no layers are
		a.Kind, a.Shelf, a.Material, a.Style = kindPicture, "", "", firstOf(a.Style, style, was.Style, theirs)
		a.Again, a.Depth = known, was.Depth
	}
	for i := range out {
		a := &out[i]
		if a.Layer == layerBand {
			if a.Size == 0 { // the far ones reach up to the horizon, the near ones stay low
				a.Size = 0.4
				if bands > 1 {
					a.Size = math.Round(100*(0.55-0.27*float64(n)/float64(bands-1))) / 100
				}
			}
			n++
		}
		if !whole && !a.Again { // a new one among them stands as deep as a layer of its size does
			switch a.Layer {
			case layerBand:
				a.Depth = min(1, max(0.2, math.Round(100*(0.2+0.8*(0.55-a.Size)/0.27))/100))
			case layerThing:
				a.Depth = 0.6
			}
		}
	}
	return out, whole
}

// inDepth puts the layers of a whole painting behind one another, evenly, as they stand in the list. It's called once it's
// known which of them are painted.
func inDepth(asks []assetAsk) {
	cut, n := 0, 0
	for _, a := range asks {
		if a.Layer == layerBand || a.Layer == layerThing {
			cut++
		}
	}
	for i := range asks {
		if a := &asks[i]; a.Layer == layerBand || a.Layer == layerThing {
			a.Depth = 0.6
			if cut > 1 {
				a.Depth = math.Round(100*(0.2+0.8*float64(n)/float64(cut-1))) / 100
			}
			n++
		}
	}
}

// standsAlone says whether a kind is one thing, not a stretch of land.
func standsAlone(kind string) bool {
	return kind == kindCharacter || kind == kindPlant || budgetClass(kind) == 1
}

// ---------- what the picture tool is asked ----------

var (
	pinkThing  = regexp.MustCompile(`(?i)\b(pink\w*|rose|roses|magenta|fuchsia|neon|blossoms?|cherry|coral|flamingos?|heather|lavender|lilac|violet|purple|mauve|orchids?|crimson|aurora)\b`)
	greenThing = regexp.MustCompile(`(?i)\b(green\w*|emerald|jade|lime|moss\w*|grass\w*|meadows?|forests?|woods?|jungle|trees?|pines?|firs?|palms?|ferns?|leaf|leaves|ivy|swamp|reeds?|bush(?:es)?|hedges?|hills?|gardens?|aurora)\b`)
	// blueLand is a layer that's blue at least in part: water, snow, and all that's seen from afar or by night.
	blueLand = regexp.MustCompile(`(?i)\b(blue\w*|azure|turquoise|teal|cyan|sapphire|cobalt|indigo|navy|water\w*|seas?|oceans?|lakes?|rivers?|harbou?rs?|bays?|waves?|ice|icy|frozen|snow\w*|nights?|midnight|moon\w*|dusk|dawn|twilight|evening|haze|hazy|mist\w*|fog\w*)\b`)
)

// layerColour is the strong colour a layer is drawn on, and how that's said: one that its words have nothing of. Magenta comes
// first: hardly any land has some of it, also at sunset, since the sky is a layer of its own. Blue comes last: evening land and
// water are bluish, and picture tools paint it weakly. A layer of all three goes on green, which is the strongest against its own.
func layerColour(a assetAsk) (key *colourKey, said string) {
	words := a.Look + " " + a.Style
	switch pink, green := pinkThing.MatchString(words), greenThing.MatchString(words); {
	case !pink:
		return &colourKey{magenta: true}, "pure magenta background (#FF00FF)"
	case green && !blueLand.MatchString(words):
		return &colourKey{}, "bright blue background (#0050FF)"
	}
	return &colourKey{green: true}, "bright green background (#00FF00)"
}

func lowerShare(size float64) string {
	switch {
	case size >= 0.85:
		return "the whole height"
	case size >= 0.6:
		return "the lower two thirds"
	case size >= 0.42:
		return "the lower half"
	}
	return "the lower third"
}

// ---------- cutting it out ----------

// cutLayer is a layer without its backdrop, cropped to what's left: a band keeps its whole width, since it goes from edge
// to edge. how says by what it was cut: "colour", "second" (by that and a second backdrop's), "clouds" (by its colour as well, but
// that was a sky's), "even" (another even backdrop), "lifted" (a thing, by what it is), "disc" (it's still in one, or is one),
// "outline" (land, under a sky of its own) or "fade" (it had one that couldn't be told from it, so its top fades out). find finds
// things in a picture (nil: nothing here can).
func cutLayer(data []byte, a assetAsk, find thingsFinder) (img *image.NRGBA, how string, err error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", fmt.Errorf("the picture can't be read: %w", err)
	}
	b := src.Bounds()
	in := max(b.Dx(), b.Dy()) / keyFrame // along a strong colour there may be a frame of a few noisy points
	if b.Dx()-2*in < 64 || b.Dy()-2*in < 64 || b.Dx()*b.Dy() > 64<<20 {
		return nil, "", errors.New("the picture is an odd size")
	}
	img = image.NewNRGBA(image.Rect(0, 0, b.Dx()-2*in, b.Dy()-2*in))
	draw.Draw(img, img.Bounds(), src, b.Min.Add(image.Pt(in, in)), draw.Src)
	solid, how := []float64(nil), ""
	if a.Layer == layerThing {
		img, solid, how = cutThing(img, a, find)
	} else {
		img, solid, how = cutLand(img, a)
	}
	if solid == nil {
		return nil, "", errThingStays
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	dropSpecks(solid, w, h)
	least := keySolid
	if a.Layer == layerThing || how == "fade" || how == "clouds" { // cropped where it's a third there, it would end in a line
		least = 0.02
	}
	box, left := image.Rectangle{Min: image.Point{w, h}}, 0
	for i, s := range solid {
		img.Pix[4*i+3] = to8(255 * s)
		if s >= 0.5 {
			left++
		}
		if x, y := i%w, i/w; s >= least {
			box = image.Rect(min(box.Min.X, x), min(box.Min.Y, y), max(box.Max.X, x+1), max(box.Max.Y, y+1))
		}
	}
	if left*100 < w*h { // thin mist leaves a little everywhere, and nothing that's really there
		return nil, "", errors.New("nothing was left after cutting out the backdrop")
	}
	if a.Layer == layerBand {
		box = bandBox(solid, box, w, h)
	}
	out := image.NewNRGBA(image.Rect(0, 0, box.Dx(), box.Dy()))
	draw.Draw(out, out.Bounds(), img, box.Min, draw.Src)
	return out, how, nil
}

var errThingStays = errors.New("it was painted with surroundings of its own, and couldn't be cut out of them")

// cutFlat takes a layer off the colour it was asked for on, or off another even one. solid is how much of each point is left
// (nil: there was no such backdrop). What it mends of the colours stays in img.
func cutFlat(img *image.NRGBA, a assetAsk) (solid []float64, how string) {
	w, h, thing, asPainted := img.Rect.Dx(), img.Rect.Dy(), a.Layer == layerThing, slices.Clone(img.Pix)
	var behind func(i int) (r, g, b float64) // the backdrop at a point
	key, _ := layerColour(a)
	if most := paintedOn(img, key); most > 0 {
		solid, behind = unkey(img, key, most)
		tinted(solid, w, h, thing)
		cleanRim(img, asPainted, solid, behind)
		if veiled(solid, w, h) > layerVeil {
			return solid, "clouds"
		}
		return solid, "colour"
	}
	if solid, behind = offEven(img, thing); solid != nil {
		cleanRim(img, asPainted, solid, behind)
		return solid, "even"
	}
	return nil, ""
}

// cutThing takes a thing out of its painting. img is that painting, or the part of it that the thing is cut out of. solid is nil
// when it can't be done: the thing was painted into a scene, or on a slab of one, and nothing here can tell what's the thing.
func cutThing(painting *image.NRGBA, a assetAsk, find thingsFinder) (img *image.NRGBA, solid []float64, how string) {
	w, h := painting.Rect.Dx(), painting.Rect.Dy()
	img, _ = insideOf(painting, nil, painting.Rect)
	solid, how = cutFlat(img, a)
	at, there, more, disc := painting.Rect, []float64(nil), solid == nil, false // more: there's more in it than the thing
	if how == "colour" || how == "even" {
		dropAfloat(solid, w, h)
		paper := how == "even" && plain(painting, solid)
		var own []float64
		if own, disc = offSecond(img, painting, solid, a, find); own != nil {
			if solid = own; how == "colour" { // on paper it's painted once more all the same
				how = "second"
			}
		}
		if box, scene := inAScene(painting, solid, squareThing(a)); scene {
			if at, more = box, true; clearIn(solid, w, box) > 0.01 { // else what's like the flat colour in there is paint
				there = solid
			}
		} else if !disc && (how != "even" || paper) {
			softEnds(solid, w, h)
			return img, solid, how
		}
	}
	scene, _ := insideOf(painting, nil, at)
	cut, left := insideOf(img, there, at)
	left = liftedOut(scene, left, severalThings.MatchString(a.Look), find)
	if _, all := insideOf(painting, solid, at); disc && left != nil && mostOf(left, all) { // that's the disc
		left = nil
	}
	if left != nil {
		unsure := make([]bool, len(left))
		for i, s := range left {
			unsure[i] = s < keySure
		}
		bleed(cut, unsure, 3) // its rim gets the thing's colour, not that of what was behind it
		softEnds(left, at.Dx(), at.Dy())
		return cut, left, "lifted"
	}
	if more {
		return nil, nil, ""
	}
	if disc {
		softEnds(solid, w, h)
		return img, solid, "disc"
	}
	softEdge(solid, w, h, true) // clouds go on to its edges, and so may what's left of a calm sky
	return img, solid, how
}

// cutLand takes a stretch of land out of its painting, from its left to its right edge. Where a sky of its own can't be told
// from it, its top fades out.
func cutLand(painting *image.NRGBA, a assetAsk) (img *image.NRGBA, solid []float64, how string) {
	w, h := painting.Rect.Dx(), painting.Rect.Dy()
	img, _ = insideOf(painting, nil, painting.Rect)
	at, own := painting.Rect, true // own: it has a sky of its own
	switch solid, how = cutFlat(img, a); {
	case how == "colour":
		dropAfloat(solid, w, h)
		at, own = ownSky(solid, w, h, a.Size)
	case how == "even": // a calm sky is as even as paper, but there's a better way for it
		own = !plain(painting, solid)
	}
	if !own {
		return img, solid, how
	}
	scene, _ := insideOf(painting, nil, at)
	if left, behind := landAlone(scene); left != nil {
		cleanRim(scene, slices.Clone(scene.Pix), left, behind)
		return scene, left, "outline"
	} else if how == "clouds" {
		softEdge(solid, w, h, false)
		return img, solid, how
	}
	return scene, fadeAbove(at.Dx(), at.Dy(), 1-a.Size), "fade"
}

// bandBox is the part of a picture that a band takes, of what box says there is in it: all of its width, since it goes from
// edge to edge. But asked for a cut-out, some tools paint an island, with backdrop left and right of it and under it. That's
// taken from where it begins to where it ends, and down to where it's whole, or its page would show a gap at its sides and foot.
func bandBox(solid []float64, box image.Rectangle, w, h int) image.Rectangle {
	left, right := box.Min.X, w-box.Max.X
	if min(left, right) < w/100 || max(left, right) > w/4 { // it reaches an edge, or it's no stretch of land at all
		box.Min.X, box.Max.X = 0, w
	}
	if h-box.Max.Y < h/50 {
		return box
	}
	for y := box.Max.Y - 1; y > box.Min.Y+box.Dy()/2; y-- {
		n := 0
		for x := box.Min.X; x < box.Max.X; x++ {
			if solid[y*w+x] >= 0.9 {
				n++
			}
		}
		if n*100 > box.Dx()*95 {
			box.Max.Y = y + 1
			break
		}
	}
	return box
}

// paintedOn is how much of its colour a picture's flat part has, in the middle, when it was painted on it as asked (0: it
// wasn't). It goes by that colour alone: a wide green meadow or dark water has more of its own than the magenta above it has
// room. A part of the picture is enough, since one may look out through an arch. But half of all paintings have a good deal of
// blue, so that has to be along the top as well: of 900 paintings with skies of their own one is taken for one on magenta,
// and 17 for one on blue.
func paintedOn(img *image.NRGBA, key *colourKey) float64 {
	w, n := img.Rect.Dx(), img.Rect.Dx()*img.Rect.Dy()
	at := func(i int) float64 {
		return key.in(float64(img.Pix[4*i]), float64(img.Pix[4*i+1]), float64(img.Pix[4*i+2]))
	}
	var has []float64
	for i := 0; i < n; i += 3 {
		if v := at(i); v >= layerKeyed {
			has = append(has, v)
		}
	}
	top := 0
	for x := range w {
		if at(x) >= layerKeyed {
			top++
		}
	}
	if float64(len(has)) < layerKeyArea*float64(n)/3 || *key == (colourKey{}) && 2*top < w {
		return 0
	}
	slices.Sort(has)
	return has[len(has)/2]
}

// veiled is how much of a picture is half there once its backdrop is off, but for what's only a rim: the clouds of a sky that
// was painted where a flat colour was asked for.
func veiled(solid []float64, w, h int) float64 {
	const by = 4 // further in than any rim
	half := func(i int) bool { return solid[i] > 0.05 && solid[i] < 0.8 }
	n := 0
	for y := by; y < h-by; y++ {
		for x := by; x < w-by; x++ {
			if i := y*w + x; half(i) && half(i-by) && half(i+by) && half(i-by*w) && half(i+by*w) {
				n++
			}
		}
	}
	return float64(n) / float64(w*h)
}

// tinted makes a layer whole again that has a little of the backdrop's colour all over, as hills at dusk have on magenta: what
// is there at its foot, or in the middle of a thing, is all there. Mist isn't, which has more of it than that.
func tinted(solid []float64, w, h int, thing bool) {
	var sure []float64
	for i, s := range solid {
		if x, y := i%w, i/w; thing && abs(2*x-w) < w/5 && abs(2*y-h) < h/5 || !thing && y >= h*9/10 {
			sure = append(sure, s)
		}
	}
	slices.Sort(sure)
	if by := sure[len(sure)/2]; by >= 0.7 {
		for i, s := range solid {
			solid[i] = min(1, s/by)
		}
	}
}

// softEdge lets a layer end softly at the upper edge of its picture, or a thing at every edge: the clouds of a painted sky would
// be cut off there in a straight line.
func softEdge(solid []float64, w, h int, thing bool) {
	for i := range solid {
		x, y := i%w, i/w
		in := y
		if thing {
			in = min(x, y, w-1-x, h-1-y)
		}
		solid[i] *= min(1, float64(in)/(float64(h)/8))
	}
}

// cleanRim gives an outline the colour of what's wholly there beside it, where it's a mix of that and what's behind, and as
// much of it as there is in the mix. In a picture tool's paintings the backdrop spills over an outline by two points: a house had
// a violet line round it, a lamp a pink ring. What's no such mix stays as it is, like a needle beside a patch of snow.
func cleanRim(img *image.NRGBA, asPainted []uint8, solid []float64, behind func(i int) (r, g, b float64)) {
	const (
		apart = 60 // two colours that are nearer to one another than this tell nothing of a mix
		stray = 26 // and a mix may be this far off the line between them
	)
	rim := make([]bool, len(solid))
	for i := range rim {
		rim[i] = nearClear(solid, img.Rect.Dx(), img.Rect.Dy(), i, 2)
	}
	beside := &image.NRGBA{Pix: slices.Clone(img.Pix), Stride: img.Stride, Rect: img.Rect}
	bleed(beside, rim, 5)
	for i, is := range rim {
		own := beside.Pix[4*i : 4*i+3]
		if !is || bytes.Equal(own, img.Pix[4*i:4*i+3]) { // nothing's wholly there so near
			continue
		}
		var back, to, at [3]float64
		back[0], back[1], back[2] = behind(i)
		long, along := 0.0, 0.0
		for c := range own {
			to[c], at[c] = float64(own[c])-back[c], float64(asPainted[4*i+c])-back[c]
			long, along = long+to[c]*to[c], along+to[c]*at[c]
		}
		if long < apart*apart {
			continue
		}
		much, off := min(1, max(0, along/long)), 0.0
		for c := range own {
			off = max(off, math.Abs(at[c]-much*to[c]))
		}
		if off <= stray {
			copy(img.Pix[4*i:], own)
			solid[i] = min(1, max(0, (much-0.06)/0.88))
		}
	}
}

// unkey says how much of each point is the layer's, by how much of the key it has against how much the backdrop has there,
// and gives a rim its own colour back. Something of that colour in the middle of the layer stays: only what's as strong as
// the backdrop is seen through. behind is the backdrop at a point.
func unkey(img *image.NRGBA, key *colourKey, most float64) (solid []float64, behind func(i int) (r, g, b float64)) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	n, px := w*h, img.Pix
	at := func(i int) (r, g, b float64) { return float64(px[4*i]), float64(px[4*i+1]), float64(px[4*i+2]) }
	isBack := func(i int) bool { return key.in(at(i)) > 0.75*most }
	fit := fitBackdrop(w, h, at, isBack)
	// Below where any backdrop is seen, it's guessed as it was there: worked out from the top, it runs away further down.
	low := 0
	for y := range h {
		seen := 0
		for x := range w {
			if isBack(y*w + x) {
				seen++
			}
		}
		if seen > w/50 {
			low = y
		}
	}
	behind = func(i int) (r, g, b float64) { return fit.at(min(i/w, low)*w + i%w) }
	own := make([]float64, n) // how much of its colour is the layer's
	solid = make([]float64, n)
	for i := range n {
		br, bg, bb := behind(i)
		s := 1 - key.in(at(i))/max(layerKeyed/2, key.in(br, bg, bb))
		own[i], solid[i] = min(1, max(0.1, s)), min(1, max(0, (s-0.12)/0.76)) // a flat colour is never quite flat, and paint never quite pure
	}
	// What's partly there with no backdrop in it is a violet coat, not a gap. A small place that's mostly gone somewhere is one
	// all the same: between two leaves the backdrop is seldom seen quite clear.
	for _, piece := range pieces(solid, w, h) {
		clear, least := 0, 1.0
		for _, i := range piece {
			if least = min(least, solid[i]); solid[i] < 0.05 {
				clear++
			}
		}
		if clear*8 < len(piece) && (least > 0.4 || len(piece) > n/1000) {
			for _, i := range piece {
				solid[i], own[i] = 1, 1
			}
		}
	}
	for i, s := range own {
		if solid[i] <= 0.02 || !nearClear(solid, w, h, i, 2) {
			continue
		}
		r, g, b := at(i)
		if s < 1 {
			br, bg, bb := behind(i)
			r, g, b = (r-(1-s)*br)/s, (g-(1-s)*bg)/s, (b-(1-s)*bb)/s
		}
		if over := key.in(r, g, b); over > 0 { // what it mirrors of the backdrop
			switch {
			case key.magenta:
				r, b = r-over, b-over
			case key.green:
				g -= over
			default:
				b -= over
			}
		}
		px[4*i], px[4*i+1], px[4*i+2] = to8(r), to8(g), to8(b)
	}
	return solid, behind
}

// nearClear says whether a point is see-through, or so many steps from one that is.
func nearClear(solid []float64, w, h, i, by int) bool {
	x, y := i%w, i/w
	for yy := max(0, y-by); yy <= min(h-1, y+by); yy++ {
		for xx := max(0, x-by); xx <= min(w-1, x+by); xx++ {
			if solid[yy*w+xx] < 0.95 && abs(xx-x)+abs(yy-y) <= by {
				return true
			}
		}
	}
	return false
}

// pieces are the places that aren't wholly there and hang together.
func pieces(solid []float64, w, h int) (out [][]int) {
	seen := make([]bool, len(solid))
	for start := range solid {
		if seen[start] || solid[start] >= 0.95 {
			continue
		}
		seen[start] = true
		piece := []int{start}
		for q := 0; q < len(piece); q++ {
			i := piece[q]
			x, y := i%w, i/w
			for _, j := range [4]int{i - 1, i + 1, i - w, i + w} {
				if j == i-1 && x == 0 || j == i+1 && x == w-1 || j == i-w && y == 0 || j == i+w && y == h-1 || seen[j] || solid[j] >= 0.95 {
					continue
				}
				seen[j] = true
				piece = append(piece, j)
			}
		}
		out = append(out, piece)
	}
	return out
}

// offEven takes a layer off a backdrop of one even colour, white or grey as often as not: from the top edge, or from all
// round, as far as it goes on. nil: that edge isn't even, or hardly any of the picture is backdrop. behind is its colour.
func offEven(img *image.NRGBA, all bool) (solid []float64, behind func(i int) (r, g, b float64)) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	px := img.Pix
	var edge []int
	for i := range w * h {
		if x, y := i%w, i/w; y == 0 || all && (x == 0 || x == w-1 || y == h-1) {
			edge = append(edge, i)
		}
	}
	var mid [3]int
	for c := range mid {
		v := make([]int, len(edge))
		for k, i := range edge {
			v[k] = int(px[4*i+c])
		}
		slices.Sort(v)
		if v[len(v)*9/10]-v[len(v)/10] > 2*cutTight {
			return nil, nil
		}
		mid[c] = v[len(v)/2]
	}
	off := func(i, j int) (d int) { // against the middle (j < 0) or another point
		for c := range mid {
			o := mid[c]
			if j >= 0 {
				o = int(px[4*j+c])
			}
			d = max(d, abs(int(px[4*i+c])-o))
		}
		return d
	}
	back := reachedFrom(w, h, slices.DeleteFunc(edge, func(i int) bool { return off(i, -1) > cutTight }), func(i, j int) bool {
		d := off(j, -1)
		return d <= cutTight || d <= cutShadow && off(j, i) <= cutSmooth
	})
	n := 0
	for _, is := range back {
		if is {
			n++
		}
	}
	if n < w*h/12 {
		return nil, nil
	}
	return besideBackdrop(back, w, h), func(int) (r, g, b float64) { return float64(mid[0]), float64(mid[1]), float64(mid[2]) }
}

// besideBackdrop is what's left beside a backdrop, its rim softened over the points next to it.
func besideBackdrop(back []bool, w, h int) []float64 {
	solid := make([]float64, w*h)
	for i := range solid {
		n, of := 0, 0
		for yy := max(0, i/w-1); yy <= min(h-1, i/w+1); yy++ {
			for xx := max(0, i%w-1); xx <= min(w-1, i%w+1); xx++ {
				if of++; !back[yy*w+xx] {
					n++
				}
			}
		}
		if !back[i] {
			solid[i] = max(0, 2*float64(n)/float64(of)-1)
		}
	}
	return solid
}

// fadeAbove fades a picture out above from, as a share of its height.
func fadeAbove(w, h int, from float64) []float64 {
	solid := make([]float64, w*h)
	a, b := min(0.7, max(0.05, from-0.1)), min(0.95, max(0.25, from+0.12))
	for i := range solid {
		t := min(1, max(0, (float64(i/w)/float64(h)-a)/(b-a)))
		solid[i] = t * t * (3 - 2*t)
	}
	return solid
}

// layerMade is a finished layer from its picture. again: it should be drawn once more, since what was asked for isn't cut out of
// it cleanly; it's made as well as it can be all the same, or err says why it can't. find: see cutLayer.
func layerMade(made assetMade, find thingsFinder) (out assetMade, again bool, err error) {
	out = made
	if made.Layer == layerBack {
		var w, h int
		if out.Data, w, h, err = pageJPEG(made.Picture); err != nil {
			return out, false, err
		}
		out.MIME, out.Facts.Pixels = "image/jpeg", [2]int{w, h}
		if img, _, derr := image.Decode(bytes.NewReader(made.Picture)); derr == nil {
			out.Facts.Air = airOf(img)
		}
		return out, false, nil
	}
	img, how, err := cutLayer(made.Picture, made.assetAsk, find)
	if out.Cut = how; err != nil {
		return out, true, err
	}
	if out.Data, err = encodePNG(img); err != nil {
		return out, false, err
	}
	out.MIME, out.Facts.Pixels = "image/png", [2]int{img.Rect.Dx(), img.Rect.Dy()}
	if out.Lamps { // looked for in what's left: a lamp's place is a share of that
		out.Facts.Lights = lightsIn(img)
	}
	if out.Layer == layerBand {
		out.Facts.Edge = edgeOf(img)
	}
	switch how {
	case "fade":
		out.Warning = "It was painted with a background of its own, so its upper part fades out."
	case "clouds":
		out.Warning = "It was painted with a sky of its own, and some of its clouds may still be there."
	case "disc":
		out.Warning = "It may still be in a round patch of the background it was painted with."
	}
	return out, how == "even" || how == "clouds" || how == "fade" || how == "disc", nil
}

// Lamps are looked for where something in a layer gives light, and in every layer of a painting by night, when windows are lit
// without a word. Bright leaves in a garden in the morning aren't any: seven of 24 plants had some that blinked.
var (
	moreLights = regexp.MustCompile(`(?i)\b(?:lights|(?:street|head|tail|flood|search|port|fairy|signal|traffic|gas|fire|candle)-?light|lamp\w*|streetlamps?|bonfires?|shining|beacons?|bulbs?)\b`)
	byNight    = regexp.MustCompile(`(?i)\b(?:nights?|nightfall|night-?time|midnight|moonlit|moonlight|after dark|dusk|evening|twilight)\b`)
)

func givesLight(look string) bool { return shinesRe.MatchString(look) || moreLights.MatchString(look) }

// edgeOf is a band's upper edge: for each 24th of its width how far down the picture it begins, from 0 (at its top) to z (not
// at all). By that a page puts the middle of its land where it belongs, however high a mast sticks up, and finds the gap
// between two houses where a boat is seen.
func edgeOf(img *image.NRGBA) string {
	const parts, digits = 24, "0123456789abcdefghijklmnopqrstuvwxyz"
	w, h := img.Rect.Dx(), img.Rect.Dy()
	var b strings.Builder
	for p := range parts {
		var first []int
		for x := p * w / parts; x < (p+1)*w/parts; x++ {
			y := 0
			for y < h && img.Pix[img.PixOffset(x, y)+3] < 128 {
				y++
			}
			first = append(first, y)
		}
		slices.Sort(first)
		b.WriteByte(digits[int(math.Round(float64(first[len(first)/2])/float64(h)*float64(len(digits)-1)))])
	}
	return b.String()
}

// airOf is the colour of the air: what the sky has at the horizon.
func airOf(img image.Image) string {
	small := resample(img, 32, 32)
	var sum [3]int
	n := 0
	for y := 16; y < 22; y++ {
		for x := range 32 {
			c := small.NRGBAAt(x, y)
			sum[0], sum[1], sum[2], n = sum[0]+int(c.R), sum[1]+int(c.G), sum[2]+int(c.B), n+1
		}
	}
	return fmt.Sprintf("#%02x%02x%02x", sum[0]/n, sum[1]/n, sum[2]/n)
}

// layerLight is a light in a layer: where, as shares of its picture, and its colour.
type layerLight struct {
	X, Y   float64
	Colour string
}

const (
	lightsMost = 5 // of one layer
	lightReach = 7 // how far round a spot it's compared, in cells of 8 points
)

// lightsIn finds the lamps and lit windows of a layer painted at night: small spots, far brighter than what's round them.
func lightsIn(img *image.NRGBA) (out []layerLight) {
	const cell = 8
	w, h := img.Rect.Dx()/cell, img.Rect.Dy()/cell
	if w < 8 || h < 4 {
		return nil
	}
	light, whole, cols := make([]float64, w*h), make([]bool, w*h), make([][3]float64, w*h)
	all, seen := 0.0, 0
	for i := range light {
		var c [3]float64
		n := 0.0
		for y := range cell {
			for x := range cell {
				o := img.PixOffset(i%w*cell+x, i/w*cell+y)
				if img.Pix[o+3] < 200 {
					continue
				}
				n++
				for k := range c {
					c[k] += float64(img.Pix[o+k])
				}
			}
		}
		if n < cell*cell/3 {
			continue
		}
		for k := range c {
			c[k] /= n
		}
		whole[i], cols[i], light[i] = true, c, 0.3*c[0]+0.59*c[1]+0.11*c[2]
		all, seen = all+light[i], seen+1
	}
	if seen == 0 || all/float64(seen) > 105 { // by day nothing glows
		return nil
	}
	type spot struct {
		i    int
		over float64
	}
	var spots []spot
	for i, l := range light {
		if x := float64(i%w) / float64(w); !whole[i] || l < 120 || cols[i][0] < cols[i][2]+45 || cols[i][1] > cols[i][0] || x < 0.03 || x > 0.97 {
			continue // the moon on water isn't a lamp, nor is a pale wall or a sunlit leaf
		}
		round, n, top := 0.0, 0, true
		for y := max(0, i/w-lightReach); y <= min(h-1, i/w+lightReach); y++ {
			for x := max(0, i%w-lightReach); x <= min(w-1, i%w+lightReach); x++ {
				j := y*w + x // what's see-through there counts as dark: it's the night sky
				if abs(x-i%w) <= lightReach/2 && abs(y-i/w) <= lightReach/2 {
					top = top && (light[j] < l || light[j] == l && j >= i)
				} else {
					round, n = round+light[j], n+1
				}
			}
		}
		if round /= math.Max(1, float64(n)); top && l > 2*round {
			spots = append(spots, spot{i, l - round})
		}
	}
	slices.SortFunc(spots, func(a, b spot) int { return int(b.over - a.over) })
	for _, s := range spots[:min(len(spots), lightsMost)] {
		c := cols[s.i]
		up := 255 / max(c[0], c[1], c[2])
		out = append(out, layerLight{(float64(s.i%w) + .5) / float64(w), (float64(s.i/w) + .5) / float64(h), fmt.Sprintf("#%02x%02x%02x", to8(c[0]*up), to8(c[1]*up), to8(c[2]*up))})
	}
	return out
}

// ---------- what the page's writer is told ----------

// layersCant goes with such a skill in a chat whose tools can't have anything painted.
const layersCant = "[Chimera: nothing can be painted in this chat, so don't build this page here: tell the person to call the skill in a new chat, or with a model in Ollama.]"

// layersWords is what a model is told, after such a skill's notes and template, of the layers it asks for: with a block
// after which it stops, or with make_assets when it has tools, which with waits comes back once they're there.
func (a *App) layersWords(detail string, scope pluginScope, folder string, tools, waits bool) string {
	picture, _, _, names := assetAbilities(a.assetMakers(scope))
	have := assetsInFolder(folder)
	if detailOf(detail) == "off" || !picture {
		if len(have) > 0 {
			return fmt.Sprintf("[Chimera: nothing can be painted now. This chat's folder has %s: use those by their paths.]", andList(have))
		}
		return "[Chimera: nothing can be painted now, so don't write a page: say in one sentence that this needs a picture tool, which Models → Browse installs.]"
	}
	var s strings.Builder
	s.WriteString("[Chimera: the layers are painted for you and cut out before you write the page.")
	switch {
	case len(have) > 0:
		fmt.Fprintf(&s, " This chat's folder already has %s. For a change to the page, use those by their paths. To have a layer painted again ask for that one alone, by the name it has. For that, or for another scene,", andList(have))
		if tools {
			s.WriteString(" call make_assets with a list like this:")
		} else {
			s.WriteString(" answer with one sentence and one block like this, and then stop, with no page yet:")
		}
	case tools:
		s.WriteString(" Ask for all of them in one call of make_assets, first of all, with a list like this:")
	default:
		s.WriteString(" So answer with one sentence and one block like this, and then stop, with no page yet:")
	}
	fmt.Fprintf(&s, "\n\n```%s\n", assetsFence)
	s.WriteString(`[{"name": "sky", "kind": "sky", "look": "a wide desert sky at first light, a thin moon, long streaks of cloud", "style": "loose oil painting, calm, cold blue shadows and warm light from the right"},
 {"name": "mesas", "kind": "picture", "look": "a chain of far red mesas and buttes in the haze", "size": 0.5},
 {"name": "ruins", "kind": "picture", "look": "the broken walls and towers of an old mud-brick town with a few lit windows", "size": 0.45},
 {"name": "camel", "kind": "object", "look": "a camel with a rider in a dark cloak, seen from the side, walking to the right", "size": 0.25},
 {"name": "dunes", "kind": "picture", "look": "a dark sand dune with dry thorn bushes and a leaning fence post", "size": 0.3}]`)
	s.WriteString("\n```\n\n")
	fmt.Fprintf(&s, "Four to six, %d at the most, from the farthest to the nearest. The first is the sky, the whole picture behind all. "+
		"A `picture` is a stretch of the place that goes from the left edge to the right one. An `object` is one thing or somebody, whole, by itself: at most one or two, or none. Its look has nothing of what's round it, neither water nor ground. It stands behind the stretches that come after it, so keep those low (`size` 0.3 or less), or they hide it. "+
		"`look` says in one line what's on that layer alone, and nothing of the others. `size` is how much of the picture's height it fills, less the nearer it is. "+
		"`style`, on the first one, is how all of them are painted: the medium, the light, two or three colours. No rain, snow or mist in a look or in the style: the page makes those.", layersMost)
	if len(names) > 0 {
		fmt.Fprintf(&s, " Chimera has them painted on %s.", andList(names))
	}
	if waits {
		s.WriteString("\nIt comes back with the list of layers for the page, once they're there. Then write the page.")
	} else if tools {
		s.WriteString("\nThen call asset_status with wait_seconds, which gives you the list of layers for the page, and only then write the page.")
	}
	s.WriteString("]")
	return s.String()
}

// layersList is the made layers as the page takes them, from the farthest to the nearest, and the colour of their air.
func layersList(made []assetMade) string {
	made = slices.Clone(made)
	slices.SortStableFunc(made, func(a, b assetMade) int { return cmp.Compare(a.Depth, b.Depth) })
	var b strings.Builder
	b.WriteString("```js\nParallax({\n")
	if i := slices.IndexFunc(made, func(m assetMade) bool { return m.Facts.Air != "" }); i >= 0 {
		fmt.Fprintf(&b, "  air: '%s',\n", made[i].Facts.Air)
	}
	b.WriteString("  layers: [\n")
	for _, m := range made {
		fmt.Fprintf(&b, "    { src: '%s', depth: %s", m.Path, hundredths(m.Depth))
		switch m.Layer {
		case layerThing:
			fmt.Fprintf(&b, ", thing: true, height: %s", hundredths(m.Size))
		case layerBand:
			fmt.Fprintf(&b, ", top: %s, edge: '%s'", hundredths(1-m.Size), m.Facts.Edge)
		}
		if len(m.Facts.Lights) > 0 {
			var at []string
			for _, l := range m.Facts.Lights {
				at = append(at, fmt.Sprintf("[%s, %s, '%s']", hundredths(l.X), hundredths(l.Y), l.Colour))
			}
			fmt.Fprintf(&b, ", lamps: [%s]", strings.Join(at, ", "))
		}
		b.WriteString(" },\n")
	}
	b.WriteString("  ],\n});\n```")
	return b.String()
}

// hundredths is a number as it's written for a page, to two places.
func hundredths(v float64) string { return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64) }

// layersSheet is Chimera's message once a painting's layers are there, or, if they aren't a whole one, those that were asked for
// to go into the one there is.
func layersSheet(made []assetMade, failed []string, whole bool) string {
	var b strings.Builder
	b.WriteString("[Chimera: the layers are painted and cut out. They lie in this chat's folder, beside your page. This is their list, from the farthest to the nearest, with what was measured in them (`edge` is a layer's upper outline, `lamps` are the lights painted in it, which flicker):\n\n" + layersList(made))
	for _, m := range made {
		if m.Warning != "" {
			fmt.Fprintf(&b, "\n- `%s`: %s", m.Path, m.Warning)
		}
	}
	for _, f := range failed {
		b.WriteString("\n- " + f)
	}
	if !whole {
		b.WriteString("\n\n" + layersInto(made) + " Now write the whole page again, with nothing else changed, as one complete HTML file in a single ```html code block.]")
		return b.String()
	}
	b.WriteString("\n\nNow write the whole page, as one complete HTML file in a single ```html code block: the template with your title, this list as it stands, and what the scene needs of `rain`, `snow`, `mist`, `dust`, `embers` and `wind`. The page finds a free place for an object by itself; give it `moves` where that fits.]")
	return b.String()
}

// layered makes a layer from its picture; errLayerAgain asks for it to be drawn once more. If the second picture gives none, or one
// that something's to be said against and the first one hadn't, that one will do.
func (r *assetRun) layered(j *assetJob, made assetMade) (assetMade, error) {
	r.mu.Lock()
	redrawn, before := j.redrawn, j.before
	r.mu.Unlock()
	var find thingsFinder
	if r.things != nil {
		find = func(img *image.NRGBA) [][]float64 {
			things, err := r.things(cmp.Or(r.ctx, context.Background()), img)
			if err != nil {
				log.Printf("assets: nothing could be found in the painting of %s: %v", made.Name, err)
			}
			return things
		}
	}
	made, again, err := layerMade(made, find)
	if came := cameAs[made.Cut]; err != nil {
		log.Printf("assets: the painting of the layer %s gives none: %v", made.Name, err)
	} else {
		log.Printf("assets: the layer %s was painted %s", made.Name, came)
	}
	switch {
	case again && !redrawn:
		if err == nil {
			r.mu.Lock()
			j.before = &made
			r.mu.Unlock()
		}
		return made, errLayerAgain
	case before != nil && (err != nil || made.Warning != "" && before.Warning == ""):
		return *before, nil
	}
	return made, err
}

// cameAs is how a layer came, by what it was cut (cutLayer), for the log: nobody sees the painting itself afterwards.
var cameAs = map[string]string{"": "whole, as asked", "colour": "on its flat colour, as asked", "even": "on another even backdrop", "clouds": "under clouds in its flat colour",
	"second": "with a second backdrop, and cut out of both", "disc": "in a disc of its own, or is one, and left in it",
	"lifted": "in surroundings of its own, and lifted out", "outline": "under a sky of its own, and cut along its outline", "fade": "under a sky of its own, and fades out"}

var errLayerAgain = errors.New("it came with a backdrop of its own")
