package main

import (
	"strings"
	"testing"
)

// What a thing is made of, from the words it's asked for with. Most of these are how five models asked for the things on
// the user's shelf.
func TestWhatAThingIsMadeOf(t *testing.T) {
	for look, want := range map[string]string{ // "": nobody says; with a ? it isn't of that all over
		"a statue of white marble":         "white marble",
		"an iron gate":                     "iron",
		"A rusty iron gate with two wings": "rusty iron",
		"a headless marble statue of a man in a toga, on a pedestal":                                                                      "marble",
		"a tall round column of green and white marble with a carved capital, old and worn":                                               "green and white old worn marble",
		"headless classical marble statue torso of a draped man on a plain square marble plinth, weathered white stone with grey streaks": "weathered white marble with grey streaks",
		"a small classical Greek marble shrine, an open aedicule with four columns, stepped base, weathered white marble":                 "weathered white marble",
		"a cracked gothic stone column with carved spires, leaning at an angle and broken at the top, dark grey with pale lichen":         "cracked dark grey stone with pale lichen",
		"a broken gothic cathedral spire of dark stone, jagged cracked summit, tall and leaning":                                          "dark stone",
		"a single standing pointed gothic archway, cracked and leaning slightly, carved stone":                                            "cracked stone",
		"a cracked sandstone water tower, a rounded tank on a tapered pillar, stained with age":                                           "cracked stained sandstone",
		"a stone sarcophagus coffin with a carved lid, cracked and moss-stained":                                                          "cracked moss-stained stone",
		"a big old wrought-iron key with a round bow and a long shaft":                                                                    "old wrought iron",
		"an old, weathered sandstone block":                   "old weathered sandstone",
		"a throne carved from black obsidian":                 "black obsidian",
		"a small bronze statue of a fox":                      "bronze",
		"a chess king of ebony":                               "ebony",
		"a table of oak":                                      "oak",
		"a wooden statue of a saint, old and cracked":         "old cracked wood",
		"a wooden table":                                      "?wood", // planks, which its paint shows
		"a metal door":                                        "?metal",
		"a heavy black iron anvil on a scorched wooden stump": "?black iron",
		"a wooden supply crate, planks and iron banding":      "?wood",
		"an old brass dungeon lantern with glass panes and a ring on top, warm glow":             "?old brass",
		"a stone gate covered in signs, its left side a giant solemn face":                       "?stone",
		"a crooked weathered grey gravestone with worn carved runes":                             "?weathered grey stone",
		"a jagged black obsidian rock cluster with faint purple glowing veins":                   "?black obsidian",
		"a stone well with a wooden roof":                                                        "?stone",
		"a battered tin pot of dried glue with three worn brushes standing in it":                "?battered tin",
		"a heavy old oak workbench, stained top with glue spots, worn edges, a shelf underneath": "?old oak",
		"a silver chalice with rubies":                                                           "?silver",
		"a painted clay pot":                                                                     "?clay",
		"a glass vase":                                                                           "",
		"a cat asleep on a stone wall":                                                           "",
		"a gate":                                                                                 "",
		"a slate grey car":                                                                       "",
		"a golden retriever":                                                                     "",
		"a snow globe":                                                                           "",
		"a water tower":                                                                          "",
		"a rusty wrecked sedan with a broken windshield and crumpled hood":                       "",
		"a shattered arched stained-glass window, a few panes glowing deep red":                  "",
	} {
		s, ok := stuffOfThing(look)
		got := ""
		if ok {
			if got = s.words; !s.all {
				got = "?" + got
			}
		}
		if got != want {
			t.Errorf("%s\n     is of %q, and should be of %q", look, got, want)
		}
	}
}

// Which orders get a material from the start: a thing all of one stuff. People and animals never, nor a sword, whose grip is
// of something else, unless whoever asks says so.
func TestWhichOrdersAreCovered(t *testing.T) {
	for _, c := range []struct {
		kind, look, material string
		sure, known          bool
		words                string
	}{
		{kindObject, "a statue of white marble", "", true, true, "white marble"},
		{kindObject, "a stone lion", "", true, true, "stone"},
		{kindObject, "a lion", "", false, false, ""},
		{kindObject, "a man in iron armour", "", false, false, ""},
		{kindObject, "a bronze bust of an old man", "", true, true, "old bronze"},
		{kindCharacter, "a knight of bronze", "bronze", false, false, ""},
		{kindGround, "white marble slabs", "", false, false, ""},
		{kindWeapon, "an iron sword", "", false, true, "iron"},
		{kindWeapon, "an iron sword", "dark iron", true, true, "dark iron"},
		{kindVehicle, "an oak rowing boat", "", false, true, "oak"},
		{kindObject, "a lion on its pedestal", "worn sandstone", true, true, "worn sandstone"},
		{kindObject, "a heavy desk with papers and a quill on it", "oak", false, true, "oak"},
		{kindObject, "a gate with stone posts", "iron", false, true, "iron"},
		{kindObject, "a goblet", "glass", false, false, ""},
		{kindObject, "a goblet", "dragon scales", true, true, "dragon scales"},
	} {
		s, sure, known := coverFor(assetAsk{Kind: c.kind, Look: c.look, Material: c.material})
		if sure != c.sure || known != c.known || known && s.words != c.words {
			t.Errorf("%s %q (%s): sure %v, known %v, %q; want %v, %v, %q", c.kind, c.look, c.material, sure, known, s.words, c.sure, c.known, c.words)
		}
	}
	asks := assetsFrom([]map[string]any{{"name": "gate", "kind": "object", "look": "a gate", "material": "  rusty   iron "}, {"name": "guard", "kind": "character", "look": "a guard", "material": "steel"}})
	if len(asks) != 2 || asks[0].Material != "rusty iron" || asks[1].Material != "" {
		t.Errorf("read as %+v", asks)
	}
}

// However somebody says it, it's the same material, and so it's made only once.
func TestTheSameStuffIsKnownAgain(t *testing.T) {
	for _, same := range [][]string{{"white marble", "marble, white", "a white marble", "some solid white marble", "White Marble"}, {"rusty iron", "iron, rusty"}, {"oak", "oak wood", "solid oak"}, {"old grey stone", "grey old stone"}} {
		for _, s := range same[1:] {
			if a, b := stuffNamed(same[0]).key(), stuffNamed(s).key(); a != b {
				t.Errorf("%q is known as %q and %q as %q", same[0], a, s, b)
			}
		}
	}
	for _, other := range [][2]string{{"white marble", "black marble"}, {"marble", "white marble"}, {"rusty iron", "iron"}, {"stone", "wood"}} {
		if stuffNamed(other[0]).key() == stuffNamed(other[1]).key() {
			t.Errorf("%q and %q are taken for one", other[0], other[1])
		}
	}
	// said by its name alone it's asked for as it usually looks, and else in the words that were given
	if a := stuffNamed("marble").surfaceAsked(); !strings.HasPrefix(a, "white marble with soft grey veins, ") {
		t.Errorf("marble is asked for as %q", a)
	}
	if a := stuffNamed("black marble").surfaceAsked(); !strings.HasPrefix(a, "black marble, one solid slab") || strings.Contains(a, "white") {
		t.Errorf("black marble is asked for as %q", a)
	}
	if s := stuffNamed("lava"); s.words != "lava" || s.kin != kinOther || s.every <= 0 || !strings.HasPrefix(s.surfaceAsked(), "lava, ") {
		t.Errorf("something with no name here: %+v", s)
	}
	for i, s := range stuffs {
		if s.kin != kinClear && (s.ask == "" || s.usual == "" || s.every <= 0 || s.dark <= 0 || s.metal > 0 != (s.kin == kinMetal)) {
			t.Errorf("stuff %d, %s, lacks something", i, s.name)
		}
		if got := stuffNamed(s.name); got.name != s.name {
			t.Errorf("%s is read as %s", s.name, got.name)
		}
	}
}
