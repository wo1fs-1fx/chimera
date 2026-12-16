package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// A page's landmark that only shows a new background behind it (the hero it's in made dark) hasn't changed
// itself, and a hero is called the hero: two faults the coffee roaster's test chats found on Dec 15, where the
// asked "make the hero background a dark espresso brown" broke the heading settled inside the hero and named a
// coffee called Ember Dark instead.

// bdOwn is a landmark's own colours, as a page measured since they're kept gives them ("" for a round measured
// before: neither).
type bdOwn struct{ color, bg string }

// bdCoffee is a coffee roaster's page as test 1's round 4 measured it: a nav, the hero (a header holding the
// h1, a "Shop beans" button and an "Our story" link), the coffees (Ember Dark among them), the about section and
// the footer. heroBg is what shows behind the hero's contents; heroOwn the hero's own background; own says
// whether the page's own colours were measured.
func bdCoffee(heroBg, heroOwn string, own bool) VMCFacts {
	h := "header#top > div(Fire and grain held in the) > div(Fire and grain held in the)"
	c := "section#coffee > div > div(Ember Dark)"
	lm := func(name, tag, parent, text string, x, y, w, ht float64, color, bg string, o bdOwn) VMCPart {
		p := stLandmark(name, tag, parent, x, y, w, ht)
		p.Text, p.Color, p.Bg = text, color, bg
		if own {
			p.OwnColor, p.OwnBg = o.color, o.bg
		}
		return p
	}
	cream := "#f7eee0"
	f := VMCFacts{Version: 1, Kind: "page", Units: "px", Views: map[string]VMCViewFacts{}, Parts: []VMCPart{
		lm("nav#nav", "nav", "", "Ember & Oak Coffee Our story Visit Shop beans", 0, 0, 1440, 73, "#2a1b14", cream, bdOwn{"#2a1b14", "none"}),
		lm("header#top", "header", "", "SMALL-BATCH ROASTERS · EST. 2014 Fire and grain, held in the", 0, 73, 1440, 846, "#f3e7d4", heroBg, bdOwn{"#f3e7d4", heroOwn}),
		lm(h+" > h1", "h1", "header#top", "Fire and grain, held in the palm.", 4, 217, 801, 400, "#f6ecd9", heroBg, bdOwn{"#f6ecd9", "none"}),
		lm(h+" > div > a(Shop beans →)", "a", "header#top", "Shop beans →", 4, 788, 164, 55, "#ffffff", "#ef6f2e", bdOwn{"#ffffff", "#ef6f2e"}),
		// Its text is see-through white: what shows of it depends on what's behind it.
		lm(h+" > div > a(Our story)", "a", "header#top", "Our story", 184, 787, 125, 57,
			map[string]string{cream: "#f5eee3", "#241610": "#c1bbb6"}[heroBg], heroBg, bdOwn{"#ffffffb3", "none"}),
		lm("section#coffee", "section", "", "THIS SEASON'S SHELVES Three we'd pour for a stranger. Rotate", 0, 972, 1440, 849, "#2a1b14", cream, bdOwn{"#2a1b14", "none"}),
		lm("section#coffee > div > div(Three we'd pour for a stranger.) > h2", "h2", "section#coffee", "Three we'd pour for a stranger.", 158, 1116, 640, 106, "#2a1b14", cream, bdOwn{"#2a1b14", "none"}),
		lm(c+" > article(Ember Dark)", "article", "section#coffee", "HOUSE FAVOURITE Ember Dark SUMATRA · MANDHELING", 158, 1349, 357, 372, "#2a1b14", "#fffaf1", bdOwn{"#2a1b14", "#fffaf1"}),
		lm(c+" > article(Ember Dark) > h3", "h3", "section#coffee", "Ember Dark", 190, 1500, 300, 40, "#2a1b14", "#fffaf1", bdOwn{"#2a1b14", "none"}),
		lm(c+" > article(Oaklight)", "article", "section#coffee", "BRIGHT & NEW Oaklight ETHIOPIA · YIRGACHEFFE", 541, 1349, 357, 372, "#2a1b14", "#fffaf1", bdOwn{"#2a1b14", "#fffaf1"}),
		lm(c+" > article(Oaklight) > h3", "h3", "section#coffee", "Oaklight", 573, 1500, 300, 40, "#2a1b14", "#fffaf1", bdOwn{"#2a1b14", "none"}),
		lm(c+" > article(Espresso Nine)", "article", "section#coffee", "FOR THE MACHINE Espresso Nine BRAZIL · CERRADO", 924, 1349, 357, 372, "#2a1b14", "#fffaf1", bdOwn{"#2a1b14", "#fffaf1"}),
		lm(c+" > article(Espresso Nine) > h3", "h3", "section#coffee", "Espresso Nine", 956, 1500, 300, 40, "#2a1b14", "#fffaf1", bdOwn{"#2a1b14", "none"}),
		lm("section#about", "section", "", "OUR STORY Roasting since 2014", 0, 1821, 1440, 418, "#2a1b14", cream, bdOwn{"#2a1b14", "none"}),
		lm("section#about > div > div > div > h2", "h2", "section#about", "Roasting since 2014", 158, 1900, 640, 106, "#2a1b14", cream, bdOwn{"#2a1b14", "none"}),
		lm("footer#visit", "footer", "", "Ember & Oak 14 Kiln Lane", 0, 2239, 1440, 426, "#2a1b14", cream, bdOwn{"#2a1b14", "none"}),
	}}
	return stEdit(f, bdH1, func(p *VMCPart) { p.Font = "Fraunces 96px 600" })
}

const bdHero, bdH1 = "header#top", "header#top > div(Fire and grain held in the) > div(Fire and grain held in the) > h1"

// bdBigger is f with the hero's heading in a bigger font, as test 1's round 1 asked.
func bdBigger(f VMCFacts) VMCFacts {
	return stEdit(f, bdH1, func(p *VMCPart) { p.Font = "Fraunces 129.6px 600" })
}

// A landmark's background is what shows behind it (the backgrounds behind it laid over each other); its own is
// what its style gives it. Measured in both rounds and the same, a change of what shows is a change behind it,
// not its own, and so is a see-through text colour's over it; with its own not known in both (a round measured
// before they were kept), it counts as before.
func TestALandmarkThatOnlyShowsANewBackgroundHasntChanged(t *testing.T) {
	h1 := VMCPart{Name: "section > h1", Type: "h1", Box: [2][3]float64{{0, 0, 0}, {800, 100, 0}}, Dims: [3]float64{800, 100, 0},
		Render: true, Font: "Georgia 88px 700", Color: "#1e1a16", Bg: "#faf6f0", OwnColor: "#1e1a16", OwnBg: "none"}
	dark := h1
	dark.Bg = "#2c1e12"
	if cs := vmcPartChanges(h1, dark, 1, "px"); len(cs) != 0 {
		t.Errorf("a heading showing a darker section behind it changed: %+v", cs)
	}
	own := dark
	own.OwnBg = "#2c1e12"
	if cs := vmcPartChanges(h1, own, 1, "px"); len(cs) != 1 || cs[0].Words != "restyled: background #faf6f0 to #2c1e12" {
		t.Errorf("a heading given a dark background of its own: %+v", cs)
	}
	// Its text see-through, the colour that shows changes with what's behind it: not its own either.
	glass := h1
	glass.OwnColor, glass.Color = "#ffffffa6", "#f6f4f1"
	glassDark := glass
	glassDark.Bg, glassDark.Color = "#2c1e12", "#aeaaa6"
	if cs := vmcPartChanges(glass, glassDark, 1, "px"); len(cs) != 0 {
		t.Errorf("see-through text over a darker section changed: %+v", cs)
	}
	// Its own colour changed as well: that's its own.
	cream := dark
	cream.Color, cream.OwnColor = "#faf6f0", "#faf6f0"
	if cs := vmcPartChanges(h1, cream, 1, "px"); len(cs) != 1 || cs[0].Words != "restyled: colour #1e1a16 to #faf6f0" {
		t.Errorf("a heading whose own colour changed too: %+v", cs)
	}
	// Measured before own colours were kept, in either round: what shows is all there is to go by.
	old, oldDark := h1, dark
	old.OwnColor, old.OwnBg, oldDark.OwnColor, oldDark.OwnBg = "", "", "", ""
	for _, pair := range [][2]VMCPart{{old, oldDark}, {old, dark}, {h1, oldDark}} {
		if cs := vmcPartChanges(pair[0], pair[1], 1, "px"); len(cs) != 1 || cs[0].Words != "restyled: background #faf6f0 to #2c1e12" {
			t.Errorf("without its own colours in both rounds: %+v", cs)
		}
	}
}

// The landmarks inside the hero showing its new background go with it: their change is said as following it,
// as a section pushed down by the one above it is, and the hero's own change is its own. Their own colours tell
// when both rounds measured them; a round measured before goes by the backgrounds alone, one that changed
// exactly as the hero's did showing it. A button with a background of its own shows nothing new.
func TestALandmarkShowingANewBackgroundGoesWithTheOneBehindIt(t *testing.T) {
	story := "header#top > div(Fire and grain held in the) > div(Fire and grain held in the) > div > a(Our story)"
	want := []string{
		"header#top restyled: restyled: background #f7eee0 to #241610",
		bdH1 + " restyled: restyled: background #f7eee0 to #241610 as header#top's background changed [with header#top]",
		story + " restyled: restyled: colour #f5eee3 to #c1bbb6, background #f7eee0 to #241610 as header#top's background changed [with header#top]",
	}
	for _, c := range []struct {
		name       string
		prev, cur  VMCFacts
		wantChange []string
	}{
		{"own colours measured", bdCoffee("#f7eee0", "none", true), bdCoffee("#241610", "#241610", true), want},
		// Measured before: the heading's background changed exactly as the hero's did, so it shows it; the
		// link's colour may have been its own, so it stays its own.
		{"measured before", bdCoffee("#f7eee0", "none", false), bdCoffee("#241610", "#241610", false), []string{want[0], want[1],
			story + " restyled: restyled: colour #f5eee3 to #c1bbb6",
			story + " restyled: restyled: background #f7eee0 to #241610 as header#top's background changed [with header#top]"}},
		{"the round before measured before", bdCoffee("#f7eee0", "none", false), bdCoffee("#241610", "#241610", true), []string{want[0], want[1],
			story + " restyled: restyled: colour #f5eee3 to #c1bbb6",
			story + " restyled: restyled: background #f7eee0 to #241610 as header#top's background changed [with header#top]"}},
	} {
		changes, _, _ := vmcCompare(c.prev, c.cur, "", "", VMCRig{Kind: "page"}, "")
		if got := vmcCmpWordsOf(changes); got != strings.Join(c.wantChange, "\n") {
			t.Errorf("%s:\n%s\nwant\n%s", c.name, got, strings.Join(c.wantChange, "\n"))
		}
	}

	// Measured before, a background that changed to another colour than the hero's is the heading's own.
	prev, cur := bdCoffee("#f7eee0", "none", false), bdCoffee("#241610", "#241610", false)
	cur = stEdit(cur, bdH1, func(p *VMCPart) { p.Bg = "#3a2a20" })
	changes, _, _ := vmcCompare(prev, cur, "", "", VMCRig{Kind: "page"}, "")
	if i := slices.IndexFunc(changes, func(c VMCChange) bool { return c.Part == bdH1 }); i < 0 || changes[i].Followed != "" ||
		changes[i].Words != "restyled: background #f7eee0 to #3a2a20" {
		t.Errorf("a heading whose background isn't the hero's: %s", vmcCmpWordsOf(changes))
	}
	// Its own measured and changed, though to the hero's colour: its own.
	prev, cur = bdCoffee("#f7eee0", "none", true), bdCoffee("#241610", "#241610", true)
	cur = stEdit(cur, bdH1, func(p *VMCPart) { p.OwnBg = "#241610" })
	changes, _, _ = vmcCompare(prev, cur, "", "", VMCRig{Kind: "page"}, "")
	if i := slices.IndexFunc(changes, func(c VMCChange) bool { return c.Part == bdH1 }); i < 0 || changes[i].Followed != "" {
		t.Errorf("a heading given the hero's colour of its own: %s", vmcCmpWordsOf(changes))
	}
	// A page whose own background changed behind every landmark, none of them its source: nothing is said of
	// the landmarks that only show it (the pictures say the page looks different there).
	prev, cur = bdCoffee("#f7eee0", "none", true), bdCoffee("#f7eee0", "none", true)
	for i := range cur.Parts {
		if cur.Parts[i].Bg == "#f7eee0" {
			cur.Parts[i].Bg = "#ffffff"
		}
	}
	if changes, _, _ := vmcCompare(prev, cur, "", "", VMCRig{Kind: "page"}, ""); len(changes) != 0 {
		t.Errorf("the page's background changed behind its landmarks: %s", vmcCmpWordsOf(changes))
	}
}

// The heading settled in the hero holds when the hero is made dark as asked: it shows the hero's new
// background, which isn't a change of its own, in a ledger measured before own colours were kept as in one
// measured since (the kept states show what's behind them now). Its own font still has to hold, and the hero's
// own background changed unasked still breaks the hero.
func TestAHeadingSettledInAHeroMadeDarkHolds(t *testing.T) {
	for _, own := range []bool{false, true} {
		name := map[bool]string{false: "measured before", true: "own colours measured"}[own]
		run := stSnapStart(t, "page", bdCoffee("#f7eee0", "none", own))
		r1 := run.snap(`Make the "Shop beans" button orange and the hero headline bigger.`, bdBigger(bdCoffee("#f7eee0", "none", own)))
		if !slices.Contains(r1.Asked.Parts, bdH1) {
			t.Fatalf("%s: round 1 asked about %q", name, r1.Asked.Parts)
		}
		run.snap("The footer text is too small: make it bigger and center it.", run.last())
		stSettledIs(t, name+": round 2", run.s, bdH1+" 1 holds")
		dark := bdBigger(bdCoffee("#241610", "#241610", own))
		r3 := run.snap("Make the hero background a dark espresso brown, and keep everything else as it is.", dark)
		if !reflect.DeepEqual(r3.Asked.Parts, []string{bdHero}) {
			t.Errorf("%s: the dark hero asked about %q", name, r3.Asked.Parts)
		}
		stBrokenIs(t, name+": the hero made dark as asked", r3)
		stSettledIs(t, name+": round 3", run.s, bdH1+" 1 holds")
		// The next round as it is: the heading's kept state is the dark one now.
		stBrokenIs(t, name+": the round after", run.snap("The footer looks good.", dark))
		// Its own font changed: that still breaks it.
		r5 := run.snap("The footer is perfect.", stEdit(dark, bdH1, func(p *VMCPart) { p.Font = "Fraunces 96px 600" }))
		stBrokenIs(t, name+": its own font", r5, bdH1+" 1 back")
		if len(r5.Broken) == 1 && strings.Contains(r5.Broken[0].Change, "background") {
			t.Errorf("%s: its break says %q", name, r5.Broken[0].Change)
		}
	}

	// The hero settled, then made dark unasked: its own change breaks it, while the heading in it only shows it.
	run := stSnapStart(t, "page", bdCoffee("#f7eee0", "none", true))
	run.snap("Make the hero headline bigger and the hero taller.", stEdit(bdBigger(bdCoffee("#f7eee0", "none", true)), bdHero,
		func(p *VMCPart) { p.Box[1][1] += 20; p.Dims[1] += 20 }))
	run.snap("The footer text is too small.", run.last())
	stSettledIs(t, "the hero settled", run.s, bdH1+" 1 holds", bdHero+" 1 holds")
	dark := stEdit(bdBigger(bdCoffee("#241610", "#241610", true)), bdHero, func(p *VMCPart) { p.Box[1][1] += 20; p.Dims[1] += 20 })
	r3 := run.snap("Center the footer text.", dark)
	stBrokenIs(t, "the hero made dark unasked", r3, bdHero+" 1")
	if strings.Contains(run.brief(), "BROKEN: "+bdH1) {
		t.Errorf("the brief says the heading broke:\n%s", run.brief())
	}

	// The see-through link's font fixed and settled: the hero made dark changes the colour that shows of it too,
	// which goes with the hero, and its font put back later is said as back toward what the person rejected.
	story := "header#top > div(Fire and grain held in the) > div(Fire and grain held in the) > div > a(Our story)"
	bigger := func(f VMCFacts) VMCFacts { return stEdit(f, story, func(p *VMCPart) { p.Font = "Inter 18px" }) }
	run = stSnapStart(t, "page", bdCoffee("#f7eee0", "none", true))
	run.snap("Make the Our story link bigger.", bigger(bdCoffee("#f7eee0", "none", true)))
	run.snap("The footer looks fine.", run.last())
	stSettledIs(t, "the link settled", run.s, story+" 1 holds")
	stBrokenIs(t, "the link as the hero went dark", run.snap("Make the hero background a dark espresso brown.", bigger(bdCoffee("#241610", "#241610", true))))
	stBrokenIs(t, "the link's font put back", run.snap("The footer is perfect.", bdCoffee("#241610", "#241610", true)), story+" 1 back")

	// Measured before own colours were kept, the heading already broken by a background of its own taken away:
	// the hero made dark behind it after that doesn't make it hold again.
	white := func(f VMCFacts) VMCFacts { return stEdit(f, bdH1, func(p *VMCPart) { p.Bg = "#ffffff" }) }
	run = stSnapStart(t, "page", white(bdCoffee("#f7eee0", "none", false)))
	run.snap("Make the hero headline bigger.", white(bdBigger(bdCoffee("#f7eee0", "none", false))))
	run.snap("The footer is fine.", run.last())
	stBrokenIs(t, "its white taken away", run.snap("Center the footer text.", bdBigger(bdCoffee("#f7eee0", "none", false))), bdH1+" 1")
	r := run.snap("Make the hero background a dark espresso brown.", bdBigger(bdCoffee("#241610", "#241610", false)))
	stBrokenIs(t, "still broken as the hero went dark", r, bdH1+" 1")
	if len(r.Broken) == 1 && r.Broken[0].Change != "restyled: background #ffffff to #241610" {
		t.Errorf("its break says %q", r.Broken[0].Change)
	}

	// A fix waiting in the hero, accepted in the round its background changes behind it, settles as it shows now.
	run = stSnapStart(t, "page", bdCoffee("#f7eee0", "none", false))
	run.snap("Make the hero headline bigger.", bdBigger(bdCoffee("#f7eee0", "none", false)))
	r2 := run.snap("Make the hero background a dark espresso brown.", bdBigger(bdCoffee("#241610", "#241610", false)))
	stBrokenIs(t, "the fix accepted as the hero went dark", r2)
	stSettledIs(t, "the fix accepted as the hero went dark", run.s, bdH1+" 1 holds")
	stBrokenIs(t, "the round after", run.snap("The footer is fine.", run.last()))
}

// The brief says the landmarks that show another's new background in one line, as not changes of their own.
func TestTheBriefSaysWhatShowsANewBackground(t *testing.T) {
	run := stSnapStart(t, "page", bdCoffee("#f7eee0", "none", true))
	r := run.snap("Make the hero background a dark espresso brown, and keep everything else as it is.", bdCoffee("#241610", "#241610", true))
	lines := vmcBriefChangeLines(r, 12)
	want := []string{
		"header#top restyled: background #f7eee0 to #241610 (asked)",
		bdH1 + " and header#top > div(Fire and grain held in the) > div(Fire and grain held in the) > div > a(Our story) show header#top's new background behind them",
	}
	if !slices.Equal(lines, want) {
		t.Errorf("the brief's lines:\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if lines := vmcBriefChangeLines(r, 1); len(lines) != 2 || lines[1] != "and 2 more changes: 2 showing another part's new background." {
		t.Errorf("counted: %q", lines)
	}
}

// bdTest3 is the same page as test 3's FX4 model wrote it: a nav over a hero section known by its heading's words
// (no id, no class in its name), the beans, the people's words, about and the footer.
func bdTest3() []VMCPart {
	lm := func(name, tag, parent, text string, x, y, w, h float64) VMCPart {
		p := stLandmark(name, tag, parent, x, y, w, h)
		p.Text = text
		return p
	}
	hero := "section(Roasted slow.Poured with care.)"
	return []VMCPart{
		lm("nav", "nav", "", "Ember & Oak Beans About", 0, 0, 1440, 64),
		lm(hero, "section", "", "SMALL-BATCH COFFEE ROASTERS Roasted slow. Poured with care.", 0, 0, 1440, 900),
		lm(hero+" > h1", "h1", hero, "Roasted slow. Poured with care.", 173, 274, 1094, 252),
		lm(hero+" > a", "a", hero, "SHOP BEANS", 625, 649, 190, 55),
		lm("section#beans", "section", "", "The Lineup Three beans. Roasted every Tuesday.", 0, 900, 1440, 821),
		lm("section#beans > h2", "h2", "section#beans", "The Lineup", 32, 980, 1376, 51),
		lm("section#beans > div > div(Hollow Creek) > h3", "h3", "section#beans", "Hollow Creek", 233, 1286, 259, 36),
		lm("section#beans > div > div(Ashwood) > h3", "h3", "section#beans", "Ashwood", 590, 1286, 260, 36),
		lm("section(What People Say)", "section", "", "What People Say From the people who drink it", 0, 1721, 1440, 542),
		lm("section(What People Say) > h2", "h2", "section(What People Say)", "What People Say", 32, 1801, 1376, 51),
		lm("section#about", "section", "", "About Us Ember & Oak started in a garage", 0, 2263, 1440, 404),
		lm("footer", "footer", "", "Ember & Oak 412 Alder Street", 0, 2667, 1440, 296),
	}
}

// "The hero" is the page's hero: the innermost header or section round its h1 that's as wide as the page,
// starts in its first screen and is taller than a bar, whatever it's called (header#top in test 1, a section
// known by its heading's words in test 3). What's in it is told apart by being in it ("the hero headline").
// A page whose h1 is in a bar at its top, or whose boxes weren't measured, has no hero by that word.
func TestTheHeroIsCalledTheHero(t *testing.T) {
	coffee := bdCoffee("#f7eee0", "none", true).Parts
	hero3 := "section(Roasted slow.Poured with care.)"
	for _, c := range []struct {
		parts []VMCPart
		words string
		want  []string
	}{
		{coffee, "Make the hero background a dark espresso brown, and keep everything else as it is.", []string{bdHero}},
		{coffee, "the hero is too tall", []string{bdHero}},
		{coffee, "make the hero section taller", []string{bdHero}},
		{coffee, `Make the "Shop beans" button orange and the hero headline bigger.`, []string{
			"header#top > div(Fire and grain held in the) > div(Fire and grain held in the) > div > a(Shop beans →)", bdH1}},
		{coffee, "the hero's heading is too big", []string{bdH1}},
		{bdTest3(), "Make the hero background a dark espresso brown, and keep everything else as it is.", []string{hero3}},
		{bdTest3(), "make the hero headline bigger", []string{hero3 + " > h1"}},
		{bdTest3(), "the about section needs more air", []string{"section#about"}},
	} {
		if got := vmcAskedParts(c.words, c.parts); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q named %q, want %q", c.words, got, c.want)
		}
	}
	// The h1 in a bar at the top (a logo), the big first section holding an h2: no hero by that word.
	bar := []VMCPart{
		stLandmark("header", "header", "", 0, 0, 1440, 80),
		stLandmark("header > h1", "h1", "header", 40, 20, 200, 40),
		stLandmark("section#intro", "section", "", 0, 80, 1440, 700),
		stLandmark("section#intro > h2", "h2", "section#intro", 200, 200, 1000, 80),
	}
	if got := vmcAskedParts("make the hero darker", bar); len(got) != 0 {
		t.Errorf("a page whose h1 is in its top bar: the hero named %q", got)
	}
	// Renamed between the rounds (round 2 knew test 3's hero as "section"), both its names.
	renamed := bdTest3()
	renamed[1].Name, renamed[2].Name, renamed[3].Name = "section", "section > h1", "section > a"
	renamed[2].Parent, renamed[3].Parent = "section", "section"
	if got := vmcAskedParts("the hero is too tall", vmcAllParts(renamed, bdTest3())); !reflect.DeepEqual(got, []string{"section", hero3}) {
		t.Errorf("renamed: %q", got)
	}
}

// Colours and looks say what a part is to look like, not which part: "a dark espresso brown" names no coffee
// called Ember Dark or Espresso Nine, nor "light blue" the scene's light. Said as a thing ("the light is too
// strong", "the orange is too small"), a part of that name is named; said before a part's kind, a colour still
// tells parts of a kind apart ("the red button"), and after it it's how it's to look ("make the heading dark
// red" asks about the heading, not a heading called Red Velvet).
func TestColourWordsSayHowAPartLooksNotWhichOne(t *testing.T) {
	coffee := bdCoffee("#f7eee0", "none", true).Parts
	scene := vmcCmpNamedParts("Cube", "Light", "Camera", "Table", "Orange", "Red_Button", "Green_Button")
	cakes := []VMCPart{
		{Name: "main > h1", Type: "h1", Text: "Our cakes"},
		{Name: "section#cakes > div > div(Red Velvet) > h3", Type: "h3", Text: "Red Velvet"},
		{Name: "section#cakes > div > div(Lemon Drizzle) > h3", Type: "h3", Text: "Lemon Drizzle"},
		{Name: "section#cakes > div > div(Carrot) > h3", Type: "h3", Text: "Carrot"},
		{Name: "section#cakes > h2", Type: "h2", Text: "The cakes"},
	}
	for _, c := range []struct {
		parts []VMCPart
		words string
		want  []string
	}{
		{coffee, "Make the background a dark espresso brown.", nil},
		{coffee, "paint it espresso brown", nil},
		{coffee, "make the Ember Dark card bigger", []string{"section#coffee > div > div(Ember Dark) > article(Ember Dark)",
			"section#coffee > div > div(Ember Dark) > article(Ember Dark) > h3"}},
		{coffee, "the espresso card is too tall", []string{"section#coffee > div > div(Ember Dark) > article(Espresso Nine)",
			"section#coffee > div > div(Ember Dark) > article(Espresso Nine) > h3"}},
		{scene, "make the light brighter", []string{"Light"}},
		{scene, "the light is too strong", []string{"Light"}},
		{scene, "make the cube light blue", []string{"Cube"}},
		{scene, "make the table orange", []string{"Table"}},
		{scene, "the orange is too small", []string{"Orange"}},
		{scene, "make the red button bigger", []string{"Red_Button"}},
		{cakes, "make the heading dark red", []string{"main > h1"}},
	} {
		if got := vmcAskedParts(c.words, c.parts); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q named %q, want %q", c.words, got, c.want)
		}
	}
}

// bdPricing is a pricing page whose cards are titled as given (Gold, Silver, Bronze), each with its heading and a
// "Choose plan" button; as articles, or as plain boxes when cards is false (only their headings and buttons are
// landmarks then, inside "div(Gold plan)").
func bdPricing(cards bool, titles ...string) []VMCPart {
	lm := func(name, tag, parent, text string, x, y, w, h float64) VMCPart {
		p := stLandmark(name, tag, parent, x, y, w, h)
		p.Text = text
		return p
	}
	parts := []VMCPart{
		lm("nav#nav", "nav", "", "Acme Plans Contact", 0, 0, 1440, 64),
		lm("section#pricing", "section", "", "Plans Pick the tier that fits Gold $29 a month Silver $19 a", 0, 64, 1440, 700),
		lm("section#pricing > h2", "h2", "section#pricing", "Plans", 158, 120, 640, 60),
	}
	for i, title := range titles {
		x := 158 + 380*float64(i)
		card, step := "section#pricing > div > article("+title+")", "article"
		if !cards {
			card, step = "section#pricing > div > div("+title+")", ""
		}
		parent := card
		if step != "" {
			parts = append(parts, lm(card, step, "section#pricing", title+" $29 a month Everything you need", x, 220, 357, 480))
		} else {
			parent = "section#pricing"
		}
		parts = append(parts, lm(card+" > h3", "h3", parent, title, x+32, 250, 300, 40), lm(card+" > a", "a", parent, "Choose plan", x+32, 620, 200, 52))
	}
	return parts
}

// A colour that's a part's name names it, said as a name: "the Gold plan" on a page whose cards are Gold, Silver
// and Bronze, "the Silver card", "the gold one", and the gold tier's button among the three; a short title's one
// word of its own too (Gold plan among Silver plan and Bronze plan). Said as how something's to look ("make the
// heading gold"), it names nothing; nor does "dark" name the coffee Ember Dark, whose title has two words of its
// own, even said as a name ("the dark card").
func TestAColourNamesAPartWhoseNameItIs(t *testing.T) {
	gold := "section#pricing > div > article(Gold)"
	tiers := bdPricing(true, "Gold", "Silver", "Bronze")
	plans := bdPricing(false, "Gold plan", "Silver plan", "Bronze plan")
	coffee := bdCoffee("#f7eee0", "none", true).Parts
	for _, c := range []struct {
		parts []VMCPart
		words string
		want  []string
	}{
		{tiers, "the Gold plan is too tall", []string{gold, gold + " > h3"}},
		{tiers, "The Silver card needs more room.", []string{"section#pricing > div > article(Silver)", "section#pricing > div > article(Silver) > h3"}},
		{tiers, "make the gold one bigger", []string{gold, gold + " > h3"}},
		{tiers, "make the Gold bigger", []string{gold, gold + " > h3"}},
		{tiers, "Gold looks too plain.", nil}, // a capital that starts a sentence says nothing
		{tiers, "make the gold tier's button bigger", []string{gold + " > a"}},
		{tiers, "make the heading gold", []string{"section#pricing > h2"}},
		{plans, "the gold card is too tall", []string{"section#pricing > div > div(Gold plan) > h3"}},
		{plans, "make the gold plan's button bigger", []string{"section#pricing > div > div(Gold plan) > a"}},
		{coffee, "the dark card is too tall", nil},
		{coffee, "Make the hero background a dark espresso brown, and keep everything else as it is.", []string{bdHero}},
	} {
		if got := vmcAskedParts(c.words, c.parts); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q named %q, want %q", c.words, got, c.want)
		}
	}
}

// The scene's light, said as a thing, is named again: after "the", a possessive ("the scene's light") or its own
// other word ("the key light", the key light and not the key board), first in what's said; as a colour ("make
// the cube light blue") it isn't.
func TestTheLightIsNamedAsAThing(t *testing.T) {
	scene := vmcCmpNamedParts("Cube", "Light", "Camera")
	rig := vmcCmpNamedParts("Cube", "Key_Light", "Fill_Light")
	studio := vmcCmpNamedParts("Key_Light", "Rim_Light", "Key_Board") // "key" alone names two
	for _, c := range []struct {
		parts []VMCPart
		words string
		want  []string
	}{
		{scene, "the scene's light is too strong", []string{"Light"}},
		{scene, "make the light brighter", []string{"Light"}},
		{scene, "Light is too strong", []string{"Light"}},
		{scene, "make the cube light blue", []string{"Cube"}},
		{scene, "make it light", nil},
		{rig, "the key light is too bright", []string{"Key_Light"}},
		{rig, "make the fill light softer", []string{"Fill_Light"}},
		{rig, "make the cube light blue", []string{"Cube"}},
		{studio, "the key light is too bright", []string{"Key_Light"}},
	} {
		if got := vmcAskedParts(c.words, c.parts); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q named %q, want %q", c.words, got, c.want)
		}
	}
}

// A request to add something new doesn't ask about the parts of that kind already there ("add a testimonials
// section" isn't about the page's sections) but about the one the round added, if it did; the words that say
// what it's to be tell only among those, and a part named as where it's to go ("under the coffees") is spoken of
// to keep, not to change. A part it's to go into is asked about ("add a heading to the about section"), and more
// room under a heading is a change of the heading's. A model's note saying what it added names it (the claims).
func TestARequestToAddSomethingNamesWhatsThereOnlyAsItsPlace(t *testing.T) {
	base := bdCoffee("#f7eee0", "none", true)
	with := func(f VMCFacts, parts ...VMCPart) VMCFacts {
		f.Parts = append(slices.Clone(f.Parts), parts...)
		return f
	}
	voices := with(base, stLandmark("section#voices", "section", "", 0, 1821, 1440, 761),
		stLandmark("section#voices > div > div(What the counter says back.) > h2", "h2", "section#voices", 158, 1966, 640, 105))
	reviews := with(base, stLandmark("section(Reviews)", "section", "", 0, 1821, 1440, 500))
	testimonials := with(base, stLandmark("section#testimonials", "section", "", 0, 2665, 1440, 500))
	for _, c := range []struct {
		words       string
		base, cur   VMCFacts
		asked, kept []string
	}{
		{"Add a testimonials section with three short quotes under the coffees.", base, voices, []string{"section#voices"}, []string{"section#coffee"}},
		// Not made yet: no section is asked about.
		{"Add a testimonials section with three short quotes under the coffees.", base, base, nil, []string{"section#coffee"}},
		{"add a section under the footer", base, base, nil, []string{"footer#visit"}},
		{"add a button under the hero headline", base, base, nil, []string{bdH1}},
		{"add a heading to the about section", base, base, []string{"section#about"}, nil},
		{"add more space under the hero headline", base, base, []string{bdH1}, nil},
		{"make a new section for reviews below the coffees", base, reviews, []string{"section(Reviews)"}, []string{"section#coffee"}},
		// A list goes on asking to add; a clause of its own doesn't.
		{"Add a testimonials section and a footer under the coffees.", base, voices, []string{"section#voices"}, []string{"section#coffee"}},
		{"Add a testimonials section, then make the footer bigger.", base, base, []string{"footer#visit"}, nil},
		// "The new testimonials section" is the one there; "another" asks for one more.
		{"the new testimonials section is too tall", testimonials, testimonials, []string{"section#testimonials"}, nil},
		{"add another testimonials section", testimonials, testimonials, nil, nil},
	} {
		r := vmcCmpReadRoundRequest(c.words, c.base, c.cur)
		if !reflect.DeepEqual(r.asked, c.asked) || !reflect.DeepEqual(r.kept, c.kept) || !r.asks {
			t.Errorf("%q: asked %q kept %q asks %v, want %q %q", c.words, r.asked, r.kept, r.asks, c.asked, c.kept)
		}
	}

	// Test 3's round 3: its hero, renamed as the new section came in, says COFFEE ROASTERS, so "the coffees" find
	// it; as the place the new section goes it's kept, not asked about (asked, its rename made it a fix the next
	// round settled by silence). The section the round added is the one asked about.
	before := VMCFacts{Kind: "page", Units: "px"}
	for _, p := range bdTest3() {
		switch {
		case strings.HasPrefix(p.Name, "section(What People Say)"):
			continue
		case strings.HasPrefix(p.Name, "section(Roasted slow.Poured with care.)"):
			p.Name = "section" + strings.TrimPrefix(p.Name, "section(Roasted slow.Poured with care.)")
			if p.Parent != "" {
				p.Parent = "section"
			}
		}
		before.Parts = append(before.Parts, p)
	}
	after := VMCFacts{Kind: "page", Units: "px", Parts: bdTest3()}
	r := vmcCmpReadRoundRequest("Add a testimonials section with three short quotes under the coffees.", before, after)
	if !reflect.DeepEqual(r.asked, []string{"section(What People Say)"}) || !reflect.DeepEqual(r.kept, []string{"section", "section(Roasted slow.Poured with care.)"}) {
		t.Errorf("test 3's round 3: asked %q kept %q", r.asked, r.kept)
	}

	// A Blender part asked for and made is asked about; one said to have been added already is there to name.
	boat := VMCFacts{Kind: "blend", Units: "m", Parts: vmcCmpNamedParts("Hull", "Mast")}
	sailed := VMCFacts{Kind: "blend", Units: "m", Parts: vmcCmpNamedParts("Hull", "Mast", "Sail")}
	if r := vmcCmpReadRoundRequest("add a sail", boat, sailed); !reflect.DeepEqual(r.asked, []string{"Sail"}) {
		t.Errorf("add a sail: %q", r.asked)
	}
	if r := vmcCmpReadRoundRequest("I added a sail myself, make it red", sailed, sailed); !reflect.DeepEqual(r.asked, []string{"Sail"}) {
		t.Errorf("a sail added already: %q", r.asked)
	}
}

// bdPage is the coffee roaster's page as a real page: the hero a header whose background is a gradient (its
// own background colour none) or, made dark, a flat espresso brown; its heading 64 px or bigger; the link under
// it see-through white text; a coffee called Ember Dark; the footer's text 16 px or bigger; extra, more after
// the coffees.
func bdPage(heroBg string, h1px, footPx int, extra ...string) string {
	return `<!doctype html><html><head><meta charset="utf-8"><style>
body { margin: 0; font: 18px/1.4 sans-serif; background: #f7eee0; color: #2a1b14; }
nav { height: 60px; padding: 0 40px; }
.hero { min-height: 420px; padding: 60px 40px; background: ` + heroBg + `; color: #f3e7d4; }
.hero h1 { margin: 0; font-size: ` + strconv.Itoa(h1px) + `px; }
#story { display: inline-block; margin-top: 20px; color: rgba(255, 255, 255, 0.7); }
.cards { display: flex; gap: 20px; padding: 40px; }
article { padding: 20px; background: #fffaf1; width: 300px; }
footer { padding: 40px; font-size: ` + strconv.Itoa(footPx) + `px; }
</style></head><body>
<nav id="nav">Ember &amp; Oak</nav>
<header id="top" class="hero"><h1>Fire and grain</h1><a href="#coffee" id="story">Our story</a></header>
<section id="coffee"><h2>Three we'd pour</h2><div class="cards"><article><h3>Ember Dark</h3><p>Smoky and slow.</p></article><article><h3>Oaklight</h3><p>Bright.</p></article></div></section>
` + strings.Join(extra, "\n") + `
<footer id="visit"><p>14 Kiln Lane</p></footer>
</body></html>`
}

// The whole of it on a real page in Chrome: each landmark's own colours measured, the hero made dark as asked
// named by "the hero" (not the coffee called Ember Dark), and the heading and link settled in it holding, said
// as showing the hero's new background.
func TestAHeroMadeDarkAsAskedBreaksNothingSettledInIt(t *testing.T) {
	vmcPageNeedsChrome(t)
	ctx := context.Background()
	proj := vmcPageProject(t, map[string]string{"index.html": bdPage("radial-gradient(#3d271b, #1c110c)", 64, 16)})
	write := func(page string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(proj, "index.html"), []byte(page), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	l, err := InitVMC(ctx, proj, "", vmcPageRig("index.html"))
	if err != nil {
		t.Fatal(err)
	}
	f0, err := l.Facts(0)
	if err != nil {
		t.Fatal(err)
	}
	h1, story := "header#top > h1", "a#story"
	if p := vmcPagePartIn(t, f0, "header#top"); p.OwnBg != "none" || p.Bg != "#f7eee0" {
		t.Errorf("the hero with a gradient: own background %q, showing %q", p.OwnBg, p.Bg)
	}
	if p := vmcPagePartIn(t, f0, story); p.OwnColor != "#ffffffb3" || p.OwnBg != "none" || p.Color == p.OwnColor {
		t.Errorf("the see-through link: own %q on %q, showing %q", p.OwnColor, p.OwnBg, p.Color)
	}
	write(bdPage("radial-gradient(#3d271b, #1c110c)", 80, 16))
	r1, err := l.Snap(ctx, VMCSnapOpts{Asked: VMCAsked{Words: "Make the hero headline bigger."}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(r1.Asked.Parts, h1) {
		t.Fatalf("round 1 asked about %q", r1.Asked.Parts)
	}
	write(bdPage("radial-gradient(#3d271b, #1c110c)", 80, 22))
	if _, err := l.Snap(ctx, VMCSnapOpts{Asked: VMCAsked{Words: "The footer text is too small: make it bigger."}}); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(l.Settled.Settled, func(se VMCSettled) bool { return se.Part == h1 }) {
		t.Fatalf("the heading didn't settle: %+v", l.Settled.Settled)
	}
	// The see-through link settled by hand as it is now: what shows of its colour changes with the hero.
	f2, err := l.Facts(2)
	if err != nil {
		t.Fatal(err)
	}
	l.Settled.Settled = append(l.Settled.Settled, VMCSettled{Part: story, Since: 2, Settled: vmcPagePartIn(t, f2, story), By: "hand", State: "holds"})
	if err := l.SaveSettled(); err != nil {
		t.Fatal(err)
	}
	write(bdPage("#241610", 80, 22))
	r3, err := l.Snap(ctx, VMCSnapOpts{Asked: VMCAsked{Words: "Make the hero background a dark espresso brown, and keep everything else as it is."}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r3.Asked.Parts, []string{"header#top"}) {
		t.Errorf("the dark hero asked about %q", r3.Asked.Parts)
	}
	if len(r3.Broken) != 0 {
		t.Errorf("broken: %+v", r3.Broken)
	}
	for _, part := range []string{h1, story} {
		i := slices.IndexFunc(r3.Changes, func(c VMCChange) bool { return c.Part == part })
		if i < 0 || r3.Changes[i].Followed != "header#top" || !strings.HasSuffix(r3.Changes[i].Words, "as header#top's background changed") ||
			slices.ContainsFunc(r3.Changes[i+1:], func(c VMCChange) bool { return c.Part == part }) {
			t.Errorf("%s's change: %+v", part, r3.Changes)
		}
		// The link's see-through white shows the dark behind it as its colour too: that goes with the hero.
		if part == story && i >= 0 && !strings.HasPrefix(r3.Changes[i].Words, "restyled: colour ") {
			t.Errorf("the link's change: %q", r3.Changes[i].Words)
		}
	}
	b, err := l.Brief(VMCBudget{Formula: "words"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.Text, h1+" and "+story+" show header#top's new background behind them") || strings.Contains(b.Text, "BROKEN") {
		t.Errorf("the brief:\n%s", b.Text)
	}

	// A section added under the coffees, as asked: the new section is what's asked about, the coffees where it
	// goes.
	write(bdPage("#241610", 80, 22, `<section id="voices"><h2>What the counter says back</h2><p>"Best beans in town."</p></section>`))
	r4, err := l.Snap(ctx, VMCSnapOpts{Asked: VMCAsked{Words: "Add a testimonials section with three short quotes under the coffees."}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r4.Asked.Parts, []string{"section#voices"}) || !reflect.DeepEqual(r4.Asked.Kept, []string{"section#coffee"}) {
		t.Errorf("the testimonials asked about %q, kept %q", r4.Asked.Parts, r4.Asked.Kept)
	}
}
