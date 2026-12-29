package main

// assets_layers_words.go: what the picture tools are asked for a layer that's cut out (assets_layers.go). At first the order was a
// page's picture (pageWords) with a sentence after it: "Loose oil painting: a fishing trawler at anchor … rain-soaked night. A cut-out on
// a perfectly flat, solid, pure magenta background. A square picture." What came in the first real run (Dec 29 2026) was a square oil
// painting of a harbour at night, hung on a magenta wall, and so it was with all four layers.
//
// So now the flat colour comes first, as what the whole image is, and the layer is the one thing on it. The style tells how that's
// done, not what the image is. What isn't on the layer is taken out of its words: the weather and the hour, of which only the light
// is left, and for a thing also the water, the ground and the place it's in, since a tool that's told of an anchorage paints one. If
// it all comes with surroundings of its own even so, the second order is plainer: what it is, the medium and the colours.
//
// Two of the first five things that were ordered like that came with a disc (assets_layers_second.go): the order had "a wide margin all
// round" in it, and "Round it … is nothing but that one flat colour". Now it says neither round nor circle, unless the thing is one.

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
)

// layerWords is what the picture tool is asked for a layer. What isn't to be there stays unnamed: naming a sky to a picture
// tool puts one there. again: it came with surroundings of its own.
func layerWords(a assetAsk, again bool) (string, map[string]any) {
	if a.Layer == layerBack {
		return pageWords(a)
	}
	thing, wh := a.Layer == layerThing, pictureShapes[a.Shape]
	_, on := layerColour(a)
	look, style := a.Look, a.Style
	if m := styleRe.FindStringIndex(look); m != nil && m[0] > 0 { // it wrote the style into the look
		look, style = look[:m[0]], cmp.Or(style, look[m[1]:])
	}
	medium, rest := pictureStyle(style)
	manner := layerManner(medium+", "+rest, look, again)
	look = bareLook(strings.Trim(notsRe.ReplaceAllString(look, ""), " .;,"), thing)
	if again {
		look, _, _ = strings.Cut(look, ", ")
	}
	look = strings.TrimRight(dressChildren(keyArtRe.ReplaceAllString(lowerArticle(look), "concept art")), ".")
	flat, image := "a perfectly flat, solid, "+on, "A "+shapeSays[a.Shape]+" image"
	var words string
	switch {
	case thing && again:
		words = image + ". All of it is " + flat + ", and on that is one single thing, cut out, in the middle: " + look + "."
	case thing:
		words = image + " with " + flat + ", one even colour from edge to edge and into all four corners. On it, by itself, whole, in the middle and with a wide margin on every side: " + look + "."
	case again:
		words = image + ". " + upperFirst(lowerShare(a.Size)) + " of it is " + look + ", from the left edge to the right edge. All the rest, above that, is " + flat + "."
	default:
		words = image + " with " + flat + ", one even colour from edge to edge. Across " + lowerShare(a.Size) + " of it, from the left edge to the right edge: " + look + "."
	}
	if manner != "" {
		words += " Style: " + manner + "."
	}
	switch {
	case again:
	case thing:
		words += " Behind it and beside it, right up to its outline, is nothing but that one flat colour."
	default:
		words += " Above its outline, and in every gap one sees through, is nothing but that one flat colour."
	}
	return words, map[string]any{"shape": a.Shape, "width": wh[0], "height": wh[1]}
}

// layerNever is what a layer isn't to have, for a picture tool that takes such words by themselves (assetMaker.Avoids). Z-Image and
// FLUX.2 klein take none.
func layerNever(a assetAsk) string {
	never := "sky, clouds, moon, stars, rain, snow, fog, picture frame, canvas, paper, border, text, watermark, blurry, low quality"
	if a.Layer == layerThing {
		never = "scenery, landscape, water, waves, reflection, ground, floor, shadow, circular backdrop, badge, vignette, " + never
	}
	return never
}

// ---------- the manner ----------

var (
	// What names a painting as an object, which a tool then hangs on the flat colour, and how it's done instead.
	asAnObject = []struct {
		is  *regexp.Regexp
		say string
	}{
		{regexp.MustCompile(`(?i)\s+on (?:\w+ ){0,2}(?:canvas|paper|linen|panel|board|wood|parchment|vellum)\b`), ""},
		{regexp.MustCompile(`(?i)\b(?:paintings?|canvas(?:es)?|murals?|frescos?|frescoes)\b`), "brushwork"},
		{regexp.MustCompile(`(?i)\b(?:drawings?|sketch(?:es)?)\b`), "lines"},
		{regexp.MustCompile(`(?i)\bposters?\b`), "graphics"},
		{regexp.MustCompile(`(?i)\b(?:prints?|postcards?|scrolls?)\b`), "inks"},
	}
	// The light of an hour, which is all of it that a layer has.
	hourLight = []struct {
		is    *regexp.Regexp
		light string
	}{
		{regexp.MustCompile(`(?i)\b(?:nights?|nightfall|night-?time|midnight|moon\w*|starl\w+|after dark)\b`), "dim light with deep shadows"},
		{regexp.MustCompile(`(?i)\b(?:dusk|twilight|evenings?|blue hour)\b`), "dim soft light"},
		{regexp.MustCompile(`(?i)\b(?:sunsets?|golden hour)\b`), "warm low light"},
		{regexp.MustCompile(`(?i)\b(?:dawn|sunrise|mornings?|first light)\b`), "soft pale light"},
	}
	colourWord = regexp.MustCompile(`(?i)\b(?:\w+[- ])?(?:black|white|gr[ea]y|blue|green|red|yellow|orange|amber|ochre|umber|sienna|gold(?:en)?|silver|bronze|copper|brown|pink|purple|violet|teal|turquoise|indigo|navy|cream|ivory|sepia|slate|rust|crimson|scarlet|colou?rs?|palette|tones?|dark|light|pale|muted|pastels?|vivid|dim|warm|cold|cool)s?\b`)
	onlyAir    = regexp.MustCompile(`(?i)^(?:(?:a|an|the|of|in|with|and|very|light|lights|lighting|mood|moods|atmosphere|air|scene|scenes|look|feel|feeling|tones?|palette|colou?rs?|weather|sheen|shine)\s*)*$`)
)

// layerManner is how a layer is painted, from its style: not as a painting that hangs somewhere, and with neither weather nor hour,
// but for their light. plain: only what begins it, which is the medium, and its colours.
func layerManner(style, look string, plain bool) string {
	var out []string
	for n, part := range partsOf(style) {
		part = strings.Join(bareOf(strings.Fields(part), false, true), " ")
		for _, o := range asAnObject {
			part = o.is.ReplaceAllString(part, o.say)
		}
		part = strings.TrimSpace(part)
		if onlyAir.MatchString(part) || plain && n > 0 && !colourWord.MatchString(part) {
			continue
		}
		out = append(out, strings.TrimPrefix(lowerArticle(part), "a "))
	}
	for _, h := range hourLight {
		if h.is.MatchString(look + " " + style) {
			out = append(out, h.light)
			break
		}
	}
	return strings.Join(out, ", ")
}

// ---------- what isn't on the layer ----------

var (
	partEnd    = regexp.MustCompile(`\s*[,;:]\s*|\.\s+`)
	whereWords = wordSet("at in on upon under beneath below amid among amidst through by beside near against before over above across along off during after into")
	// The weather and the hour, which no layer but the sky has. A thing by itself has no water round it either, and isn't anywhere. (Each
	// stands here once: plainWord takes a plural's s off.)
	airWords   = wordSet("rain raindrop rainfall downpour drizzle storm thunderstorm thunder lightning snowfall snowstorm blizzard fog mist haze wind gale breeze cloud sky skies night nightfall midnight dusk dawn twilight evening sunset sunrise morning noon moon moonlight starlight weather")
	seaWords   = wordSet("water sea ocean lake river wave swell surf spray puddle reflection shore shoreline beach")
	placeWords = wordSet("harbour harbor bay stream canal lagoon shallow anchor anchorage mooring tide quay quayside dock pier jetty wharf street road alley pavement sidewalk cobble cobblestone ground grass field meadow sand mud snow forest hill hillside valley desert dune background foreground distance landscape sun")
	// What a place is over with, so that "in a rain coat" isn't one.
	thenWords  = wordSet("and or with that which who whose as while when seen lit hung held made tied its his her their above below behind beyond around round beneath everywhere overhead")
	ownWords   = wordSet("its his her their my your of with and or that")
	airQuality = regexp.MustCompile(`(?i)^(?:(?:rain|storm|wind|fog|mist|moon|star)(?:y|-?(?:soaked|swept|tossed|lashed|beaten|drenched|washed|slick|wet|lit|streaked|filled))|hazy|cloudy|overcast|drizzly|nocturnal|night-?time)$`)
	wetQuality = regexp.MustCompile(`(?i)^(?:wet|damp|soaked|drenched|dripping|soaking)$`)
	inPicture  = regexp.MustCompile(`(?i),?\s*\b(?:at|on|in|near|along|towards?|from) the (?:\w+ ){0,2}(?:edge|side|corner|half|third|part|middle|cent(?:er|re)|left|right|top|bottom|foreground|background) of the (?:picture|image|frame|scene|view|painting|composition|window)\b`)
)

func partsOf(text string) (out []string) {
	for _, p := range partEnd.Split(text, -1) {
		if p = strings.Trim(p, " ."); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// bareLook is what's on a layer, without its weather and its hour, and for a thing without where it is: "a fishing trawler at anchor
// in the rain, its lamps lit, rain running down it" is a fishing trawler, its lamps lit. What it is stays, also a snowman.
func bareLook(look string, thing bool) string {
	if thing {
		look = inPicture.ReplaceAllString(look, "")
	}
	var out []string
	for n, part := range partsOf(look) {
		w := bareOf(strings.Fields(part), thing, false)
		if len(w) == 0 || n > 0 && isOf(w, thing) {
			continue
		}
		out = append(out, strings.Join(w, " "))
	}
	if len(out) == 0 {
		return look
	}
	return strings.Join(out, ", ")
}

// bareOf takes out of some words where and when it all is, and that it's wet. style: they tell how it's painted, so the weather's own
// words go as well.
func bareOf(w []string, thing, style bool) []string {
	for i := 0; i < len(w); i++ {
		if n := placeIn(w[i:], thing, style); n > 0 {
			w = slices.Delete(w, i, i+n)
			i--
		}
	}
	return slices.DeleteFunc(w, func(s string) bool {
		s = plainWord(s)
		return airQuality.MatchString(s) || (thing || style) && wetQuality.MatchString(s) || style && airWords[s]
	})
}

// placeIn is how many words at the beginning of these say where or when it all is (0: none), like "in the rain and the wind", "at
// anchor", "on the waters of a bay".
func placeIn(w []string, thing, style bool) int {
	if first := plainWord(w[0]); !whereWords[first] && !(style && first == "of") {
		return 0
	}
	is := func(i int) bool {
		s := plainWord(w[min(i, len(w)-1)])
		return i < len(w) && (airWords[s] || thing && (seaWords[s] || placeWords[s]))
	}
	for i := 1; i < min(len(w), 5); i++ {
		if !is(i) {
			if s := plainWord(w[i]); whereWords[s] || ownWords[s] {
				return 0
			}
			continue
		}
		for more := true; more; {
			more = false
			for is(i + 1) { // "a night sky"
				i++
			}
			if i+1 < len(w) && (w[i+1] == "and" || w[i+1] == "or") {
				for j := i + 2; j <= i+4 && !more; j++ {
					if is(j) {
						i, more = j, true
					}
				}
			}
		}
		if i+1 < len(w) && w[i+1] == "of" {
			for i++; !placeOver(w, i+1); i++ {
			}
		}
		if placeOver(w, i+1) {
			return i + 1
		}
		return 0
	}
	return 0
}

// placeOver says whether what's said of a place is over before a word: "at anchor seen from the side" is, "in a rain coat" isn't.
func placeOver(w []string, i int) bool {
	if i >= len(w) {
		return true
	}
	s := plainWord(w[i])
	return thenWords[s] || whereWords[s] || len(s) > 5 && strings.HasSuffix(s, "ed") || strings.HasSuffix(s, "ing") && i+1 < len(w)
}

// isOf says whether words are about nothing but what's round a layer: "rain running down it", "its reflection below", "a stormy
// sky above". A storm lantern isn't, nor an anchor at its bow.
func isOf(w []string, thing bool) bool {
	for i := range min(len(w), 4) {
		if s := plainWord(w[i]); (airWords[s] || thing && seaWords[s]) && placeOver(w, i+1) {
			return true
		}
	}
	return false
}
