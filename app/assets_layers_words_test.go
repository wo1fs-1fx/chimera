package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// The order of the first real run (Dec 29 2026), as it goes to the tools now: the flat colour first, as what the whole image is, no
// oil painting that could hang on it, neither the anchorage nor the rain, and of the night only its light. The second order is
// plainer.
func TestTheFirstRunsOrders(t *testing.T) {
	const style = "loose oil painting, wet light, dark blue-black and sodium amber, thick strokes, rain-soaked night"
	boat := assetAsk{Name: "trawler", Kind: kindPicture, Layer: layerThing, Shape: "square", Size: .32, Style: style,
		Look: "a fishing trawler at anchor seen from the side, bow to the right, its wheelhouse and mast lit, a warm lamp on the deck"}
	quay := assetAsk{Name: "quay", Kind: kindPicture, Layer: layerBand, Shape: "landscape", Size: .52, Style: style,
		Look: "the wet stone quay and the sheds along it in the rain, iron lampposts, a puddled surface that catches the lamps"}
	const flat = "a perfectly flat, solid, pure magenta background (#FF00FF)"
	for _, c := range []struct {
		a     assetAsk
		again bool
		want  string
	}{
		{boat, false, "A square image with " + flat + ", one even colour from edge to edge and into all four corners. On it, by itself, whole, in the middle and with a wide margin on every side: a fishing trawler seen from the side, bow to the right, its wheelhouse and mast lit, a warm lamp on the deck. " +
			"Style: loose oil brushwork, dark blue-black and sodium amber, thick strokes, dim light with deep shadows. Behind it and beside it, right up to its outline, is nothing but that one flat colour."},
		{boat, true, "A square image. All of it is " + flat + ", and on that is one single thing, cut out, in the middle: a fishing trawler seen from the side. Style: loose oil brushwork, dark blue-black and sodium amber, dim light with deep shadows."},
		{quay, false, "A horizontal image with " + flat + ", one even colour from edge to edge. Across the lower half of it, from the left edge to the right edge: the wet stone quay and the sheds along it, iron lampposts, a puddled surface that catches the lamps. " +
			"Style: loose oil brushwork, dark blue-black and sodium amber, thick strokes, dim light with deep shadows. Above its outline, and in every gap one sees through, is nothing but that one flat colour."},
		{quay, true, "A horizontal image. The lower half of it is the wet stone quay and the sheds along it, from the left edge to the right edge. All the rest, above that, is " + flat + ". Style: loose oil brushwork, dark blue-black and sodium amber, dim light with deep shadows."},
	} {
		if got, opts := layerWords(c.a, c.again); got != c.want || opts["shape"] != c.a.Shape || opts["negative"] != nil {
			t.Errorf("%s, again %v: %v\n%s\nnot\n%s", c.a.Name, c.again, opts, got, c.want)
		}
	}
	sky := assetAsk{Name: "sky", Kind: kindPicture, Layer: layerBack, Shape: "landscape", Look: "a low night sky over the sea", Style: style}
	if got, _ := layerWords(sky, false); !strings.HasPrefix(got, "Loose oil painting: a low night sky over the sea. Wet light, dark blue-black") {
		t.Errorf("the sky is a painting like any other: %s", got)
	}
	// A style that was written into the look isn't what's on the layer.
	boat.Look, boat.Style = "a rowing boat. Style: ink drawing, two greys", ""
	if got, _ := layerWords(boat, false); !strings.Contains(got, "on every side: a rowing boat. Style: ink lines, two greys. Behind it") {
		t.Errorf("a style in the look: %s", got)
	}
}

// What a layer is asked for with has neither weather nor hour in it, and a thing nothing of where it is. What it is itself stays,
// also when that's of snow, or has a word of the weather in its name.
func TestWhatIsntOnALayerIsLeftOut(t *testing.T) {
	for look, want := range map[string][2]string{ // as a thing, and as a stretch of land
		"a close iron bollard with a thick rope, rain running down it, at the left edge of the picture": {"a close iron bollard with a thick rope", "a close iron bollard with a thick rope, at the left edge of the picture"},
		"a man in a rain coat in the rain, holding a storm lantern, his reflection in the puddles":      {"a man in a rain coat, holding a storm lantern", "a man in a rain coat, holding a storm lantern, his reflection in the puddles"},
		"a ghost ship under a night sky and torn clouds with ragged sails":                              {"a ghost ship with ragged sails", "a ghost ship with ragged sails"},
		"a heron in shallow water on one leg":                                                           {"a heron on one leg", "a heron in shallow water on one leg"},
		"a boat on a lake at dusk":                                                                      {"a boat", "a boat on a lake"},
		"a rain-soaked tram in the street, its windows lit":                                             {"a tram, its windows lit", "a tram in the street, its windows lit"},
		"a crane at the waters of a harbour, dark water behind it":                                      {"a crane", "a crane at the waters of a harbour, dark water behind it"},
		"a horse in a field of red flowers beside a fence":                                              {"a horse beside a fence", "a horse in a field of red flowers beside a fence"},
		"a swan on the water, its reflection below":                                                     {"a swan", "a swan on the water, its reflection below"},
		"a rowing boat tied to a post in the harbour, two oars in it":                                   {"a rowing boat tied to a post, two oars in it", "a rowing boat tied to a post in the harbour, two oars in it"},
		"a snowman with a red scarf":                                                                    {"a snowman with a red scarf", "a snowman with a red scarf"},
		"a hut with snow on its roof":                                                                   {"a hut with snow on its roof", "a hut with snow on its roof"},
		"an old fisherman by the harbour shed with a pipe":                                              {"an old fisherman by the harbour shed with a pipe", "an old fisherman by the harbour shed with a pipe"},
		"a camel with a rider in a dark cloak, seen from the side":                                      {"a camel with a rider in a dark cloak, seen from the side", "a camel with a rider in a dark cloak, seen from the side"},
		"a chain of misty hills, a stormy sky above, a village with its lights on":                      {"a chain of hills, a village with its lights on", "a chain of hills, a village with its lights on"},
		"a fishing boat in the sun, an anchor at its bow, a red star on its funnel, waves round it":     {"a fishing boat, an anchor at its bow, a red star on its funnel", "a fishing boat in the sun, an anchor at its bow, a red star on its funnel, waves round it"},
		"a sea serpent": {"a sea serpent", "a sea serpent"},
		"rain":          {"rain", "rain"}, // then that's what's wanted
	} {
		if thing, land := bareLook(look, true), bareLook(look, false); thing != want[0] || land != want[1] {
			t.Errorf("%s\n is %q as a thing and %q as land", look, thing, land)
		}
	}
	for style, want := range map[string][2]string{ // in full, and for the plainer order
		"gouache painting, quiet, deep blues with warm lamp light":                  {"gouache brushwork, quiet, deep blues with warm lamp light", "gouache brushwork, deep blues with warm lamp light"},
		"oil on canvas, stormy mood; deep blues of a rainy night":                   {"oil, deep blues, dim light with deep shadows", "oil, deep blues, dim light with deep shadows"},
		"vintage travel poster, bold shapes, sunset":                                {"vintage travel graphics, bold shapes, warm low light", "vintage travel graphics, warm low light"},
		"watercolour on rough paper, soft morning light, pale greens":               {"watercolour, soft light, pale greens, soft pale light", "watercolour, soft light, pale greens, soft pale light"},
		"a misty pastel painting":                                                   {"pastel brushwork", "pastel brushwork"},
		"loose oil painting, calm, cold blue shadows and warm light from the right": {"loose oil brushwork, calm, cold blue shadows and warm light from the right", "loose oil brushwork, cold blue shadows and warm light from the right"},
		"photograph": {"photograph", "photograph"},
		"":           {"", ""},
	} {
		if full, plain := layerManner(style, "a boat", false), layerManner(style, "a boat", true); full != want[0] || plain != want[1] {
			t.Errorf("%s\n is %q and plainer %q", style, full, plain)
		}
	}
}

// A picture tool that takes what isn't to be in a picture by itself is told that of a layer that's cut out, and no other tool. A thing has
// no water and no ground; land may have both.
func TestWhatALayerIsntToHave(t *testing.T) {
	var m, plain assetMaker
	tool := PluginInfo{ID: "comfy", Have: true, OptionalInput: true, TaskKinds: []string{"image-generation"}, Produces: []string{"image/png"},
		Options: json.RawMessage(`{"type":"object","properties":{"negative":{"type":"string"},"width":{"type":"integer"}}}`)}
	m.add([]PluginInfo{tool})
	tool.Options = json.RawMessage(`{"type":"object","properties":{"shape":{"type":"string"}}}`)
	plain.add([]PluginInfo{tool})
	if m.Image != "comfy" || !m.Avoids || plain.Image != "comfy" || plain.Avoids {
		t.Errorf("one that takes them: %+v, one that doesn't: %+v", m, plain)
	}
	thing, land := layerNever(assetAsk{Layer: layerThing}), layerNever(assetAsk{Layer: layerBand})
	if !strings.Contains(thing, "water") || !strings.Contains(thing, "ground") || strings.Contains(land, "water,") || strings.Contains(land, "ground") || !strings.Contains(land, "sky") || !strings.Contains(land, "picture frame") {
		t.Errorf("a thing isn't to have %q, land %q", thing, land)
	}
}
