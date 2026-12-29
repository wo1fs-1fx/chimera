package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// What a message says about how much there's to be.
func TestHowMuchAMessageAsksFor(t *testing.T) {
	for say, want := range map[string]string{
		"A pixel game with four worlds and twelve monsters":                                          "worlds 4, monsters 12",
		"four more worlds, a boss at the end of each, and a shop":                                    "worlds 4, bosses 1, each, shop",
		"Make it with 3 different snowy worlds, a dozen monsters, six cool new weapons and 2 bosses": "worlds 3, monsters 12, weapons 6, bosses 2",
		"hey can you create a game that is like that one? It should have detailed pixel art":         "",
		"a game with monsters": "monsters -1",
		"a lot of monsters, a few different worlds and one of the weapons is a net":                                               "worlds -1, monsters -1",
		"a 16 bit world with a big scary boss at the end":                                                                         "bosses 1",
		"Lots of different sea creatures, a few different places on the way, things to pick up and a giant boss at the end":       "worlds -1, monsters -1, pickups -1, bosses 1",
		"more worlds after these, a smaller boss at the end of each world, and something to spend what I collect on between them": "worlds -1, bosses 1, each, shop",
		"another two worlds without a boss":                                                                                       "worlds 2, bosses 0",
		"every level has its own boss":                                                                                            "each",
		"make the monsters quicker and add weapons, and two dozen new enemies":                                                    "monsters 24, weapons -1",
		"five different kinds of monsters, a couple of worlds, a new weapon":                                                      "worlds 2, monsters 5, weapons -1",
		"three worlds without a shop, I don't want to spend long on it":                                                           "worlds 3",
		"coins, and a shop to spend them in":                                                                                      "shop",
		"I want upgrades I can buy":                                                                                               "wares -1, shop",
		"Make it deeper":                                                                                                          "",
	} {
		a := readAsks(say)
		var out []string
		for _, x := range gameNouns {
			if n, ok := a.n[x.what]; ok {
				out = append(out, fmt.Sprint(x.what, " ", n))
			}
		}
		if a.each {
			out = append(out, "each")
		}
		if a.shop {
			out = append(out, "shop")
		}
		if got := strings.Join(out, ", "); got != want {
			t.Errorf("%q\n  gave %q\n  not  %q", say, got, want)
		}
	}
}

// How large a game is goes by what the message says, and by the computers there are where it doesn't.
func TestHowLargeAGameIs(t *testing.T) {
	says := func(w gameWant) string {
		s := fmt.Sprintf("%s worlds, %s monsters, %s weapons, %s to pick up", w.worlds.words(), w.monsters.words(), w.weapons.words(), w.pickups.words())
		if w.bosses != "" {
			s += ", boss " + w.bosses
		}
		if w.shop {
			s += ", a shop with " + w.wares.words()
		}
		return s
	}
	for _, x := range []struct {
		say    string
		rate   float64
		better bool
		want   string
	}{
		{"A pixel game", 12, false, "two worlds, four or five monsters, two weapons, two to pick up, boss last"},
		{"A pixel game", 45, false, "three worlds, seven or eight monsters, three or four weapons, three to pick up, boss last"},
		{"A pixel game", 75, false, "four or five worlds, twelve to fourteen monsters, five or six weapons, four or five to pick up, boss last"},
		{"A pixel game", 240, false, "five worlds, fourteen or fifteen monsters, six weapons, five to pick up, boss each, a shop with six to eight"},
		{"A pixel game", 75, true, "four worlds, ten to twelve monsters, five weapons, three or four to pick up, boss last"},
		// what's said is so on any computer, and the rest is in proportion
		{"two worlds, three monsters, one weapon", 240, false, "two worlds, three monsters, one weapons, two to pick up, boss last"},
		{"four worlds, twelve monsters", 12, false, "four worlds, twelve monsters, two weapons, two to pick up, boss last"},
		{"four worlds and a boss for each world, with a shop", 100, false, "four worlds, ten to twelve monsters, five weapons, three or four to pick up, boss each, a shop with six to eight"},
		{"four worlds and no boss", 100, false, "four worlds, ten to twelve monsters, five weapons, three or four to pick up"},
	} {
		if got := says(firstWant(x.say, x.rate, x.better)); got != x.want {
			t.Errorf("%q at %v:\n  %s\n  not %s", x.say, x.rate, got, x.want)
		}
	}
	if w := firstWant("a game with twenty worlds", 240, false); w.worlds.most != gameWorldsMost || len(w.less) != 1 || w.less[0] != "twenty worlds" {
		t.Errorf("twenty worlds: %+v", w)
	}
	old := standGame(t, gameWant{worlds: exactly(2), monsters: exactly(4), weapons: exactly(2), pickups: exactly(2), bosses: "last"}, nil)
	for say, want := range map[string]string{
		"four more worlds, a boss at the end of each, and a shop": "four worlds, ten to twelve monsters, no weapons, no to pick up, boss each, a shop with six to eight",
		"make it much deeper":                       "four worlds, ten to twelve monsters, four or five weapons, no to pick up, boss each, a shop with six to eight",
		"one more world":                            "one worlds, three monsters, no weapons, no to pick up, boss last",
		"six more monsters and three weapons":       "no worlds, six monsters, three weapons, no to pick up",
		"add a shop":                                "no worlds, no monsters, no weapons, no to pick up, a shop with six to eight",
		"a boss for the first world":                "no worlds, no monsters, no weapons, no to pick up, boss one",
		"a boss at the end of every world, please.": "no worlds, no monsters, no weapons, no to pick up, boss each",
	} {
		if got := says(moreWant(say, old, 240, false)); got != want {
			t.Errorf("%q:\n  %s\n  not %s", say, got, want)
		}
	}
	// nothing that's there already, and no more than the shop has room for
	full := standGame(t, gameWant{worlds: exactly(2), monsters: exactly(4), weapons: exactly(2), wares: exactly(6), bosses: "each", shop: true}, nil)
	if w := moreWant("a shop, a boss for each world and ten things to buy", full, 240, false); w.shop || w.bosses != "" || w.wares.most != 2 {
		t.Errorf("a game with all that: %+v", w)
	}
}

// A diagram before the plan, and a last line that's forgotten: both happened.
func TestTheBlocksOfAnAnswer(t *testing.T) {
	d2 := "```d2\nhero: \"Wren\" { shape: person }\n```\n\nHere it is:\n\n"
	if p := gameJSON(d2 + "```json\n{\"title\": \"x\"}\n```"); p["title"] != "x" {
		t.Errorf("behind a diagram: %v", p)
	}
	code := "monster(\"a\", {\n  hp: 2,\n});"
	for answer, want := range map[string]string{d2 + "```js\n" + code + "\n```\nDone.": code, "```javascript\n" + code: code, "```js\n" + code[:20]: "", code: code, "I'd call monster(x) next.": "", "```js\nimport x from 'y';\n" + code + "\n```": code} {
		if got := gameCodeOf(answer); got != want {
			t.Errorf("%q gave %q", answer, got)
		}
	}
}

func TestTheFormOfAPlan(t *testing.T) {
	want := gameWant{worlds: exactly(2), monsters: exactly(4), weapons: exactly(2), pickups: exactly(2), bosses: "last"}
	good := func() map[string]any {
		b, _ := json.Marshal(standPlan(gamePlanAsk("A game", "", nil, want, ""), ""))
		return gameJSON("```json\n" + string(b) + "\n```")
	}
	item := func(p map[string]any, part string, i int) map[string]any { return p[part].([]any)[i].(map[string]any) }
	for name, x := range map[string]struct {
		do     func(p map[string]any)
		faults []string
		part   string
	}{
		"nothing wrong": {func(map[string]any) {}, nil, ""},
		"a known title": {func(p map[string]any) { p["title"] = "Example Run II" }, []string{"copied title"}, "title"},
		"a known name":  {func(p map[string]any) { item(p, "monsters", 1)["name"] = "Exámpleman" }, []string{"copied exampleman"}, "monsters"},
		"twice":         {func(p map[string]any) { item(p, "weapons", 1)["name"] = "Alba Beast A" }, []string{"twice alba-beast-a"}, "weapons"},
		"no title":      {func(p map[string]any) { delete(p, "title") }, []string{"title"}, "title"},
		"colors":        {func(p map[string]any) { item(p, "worlds", 0)["colours"] = []any{"blue", "#112233"} }, []string{"colours alba-place-a"}, "worlds"},
		"a world less":  {func(p map[string]any) { p["worlds"] = p["worlds"].([]any)[:1] }, []string{"worlds"}, "worlds"},
		"another word":  {func(p map[string]any) { item(p, "monsters", 0)["moves"] = "teleports" }, []string{"moves alba-beast-a"}, "monsters"},
		"the same twice": {func(p map[string]any) {
			item(p, "monsters", 2)["moves"], item(p, "monsters", 2)["attacks"] = "flies", "shoots"
		}, []string{"same alba-beast-c"}, "monsters"},
		"drops":          {func(p map[string]any) { item(p, "monsters", 0)["attacks"] = "drops" }, []string{"drops alba-beast-a"}, "monsters"},
		"lives nowhere":  {func(p map[string]any) { item(p, "monsters", 3)["worlds"] = "the moon" }, []string{"lives alba-beast-d"}, "monsters"},
		"both straight":  {func(p map[string]any) { item(p, "weapons", 1)["shoots"] = "straight" }, []string{"same alba-tool-b"}, "weapons"},
		"no healing":     {func(p map[string]any) { item(p, "pickups", 0)["does"] = "points" }, []string{"heals"}, "pickups"},
		"no boss":        {func(p map[string]any) { delete(p, "boss"); delete(p, "bosses") }, []string{"boss"}, "boss"},
		"its one attack": {func(p map[string]any) { p["bosses"] = nil; p["boss"].(map[string]any)["attacks"] = "shooting" }, []string{"boss attacks alba-giant-b"}, "boss"},
	} {
		p := good()
		x.do(p)
		plan, faults := readGamePlan(p, want, nil, []string{"Exampleman", "Example Run"})
		got := faultKeys(faults)
		slices.Sort(got)
		if !slices.Equal(got, x.faults) {
			t.Errorf("%s: %q, not %q: %+v", name, got, x.faults, faults)
		}
		if len(faults) > 0 && faults[0].part != x.part {
			t.Errorf("%s: it's in %q, not %q", name, faults[0].part, x.part)
		}
		// whatever is left a program puts right, without an idea of its own
		s := plan.settled(want, faults)
		if s == nil {
			t.Errorf("%s: nothing can be made of it", name)
			continue
		}
		for _, w := range s.Worlds {
			if len(w.colours()) != 5 || s.livingIn(w.ID) < 3 {
				t.Errorf("%s: %s has %d colors, and %d monsters", name, w.Name, len(w.Colours), s.livingIn(w.ID))
			}
		}
		if name == "a known name" && (len(s.Monsters) != 3 || s.monster("exampleman") != nil) {
			t.Errorf("%s: it's still there", name)
		}
		ids := map[string]bool{}
		for _, k := range s.keys() {
			if ids[k] {
				t.Errorf("%s: %s twice", name, k)
			}
			ids[k] = true
		}
	}
	for answer, ok := range map[string]bool{
		"no": false, "{\"title\": \"x\", \"worlds\": [": false, "<think>{}</think>": false,
		"Sure.\n```d2\na: {b}\n```\n```json\n{\"title\": \"a\\nb\", // one\n \"n\": [1, 2,],}\n```": true, "{title: 'It\\'s', size: .5, /* two */ 'b': true}": true,
	} {
		if got := gameJSON(answer); (got != nil) != ok {
			t.Errorf("%q: %v", answer, got)
		}
	}
	if p := gameJSON("{title: 'It\\'s \"it\"', size: .5, more: [0.85, -1.25, 10.5,]}"); p["title"] != `It's "it"` || p["size"] != .5 || fmt.Sprint(p["more"]) != "[0.85 -1.25 10.5]" {
		t.Errorf("%v", p)
	}
	tune := newGameTune(2)
	tune.hard, tune.boss["x"], tune.more["hearts"] = []float64{.85, 1.2}, gameBossTune{34, .7}, 5
	_, says, _ := strings.Cut(string(tune.file()), "window.TUNE")
	if q := readGameTune(gameJSON(says), &gamePlan{Worlds: make([]*gameWorld, 2)}); q.js() != tune.js() || q.hard[1] != 1.2 || q.boss["x"].HP != 34 {
		t.Errorf("the numbers come back as %s, not %s", q.js(), tune.js())
	}
}

// Asked for three monsters for two worlds, a model gave six, three for each: a program takes one from each world in turn,
// and shares out what's too few without asking again.
func TestMoreMonstersThanAskedFor(t *testing.T) {
	want := gameWant{worlds: exactly(2), monsters: exactly(3), weapons: exactly(1), pickups: exactly(2), bosses: "last"}
	b, _ := json.Marshal(standPlan(gamePlanAsk("A game", "", nil, gameWant{worlds: exactly(2), monsters: exactly(6), weapons: exactly(1), pickups: exactly(2), bosses: "last"}, ""), ""))
	raw := gameJSON(string(b))
	for i, m := range raw["monsters"].([]any) {
		m.(map[string]any)["worlds"] = []any{"Alba Place " + string(rune('A'+i/3))}
	}
	p, faults := readGamePlan(raw, want, nil, nil)
	if len(faults) != 0 || len(p.Monsters) != 3 || p.livingIn("alba-place-a") != 2 || p.livingIn("alba-place-b") != 1 {
		t.Errorf("%+v: %s", faults, p.inWords())
	}
	if p = p.settled(want, nil); p.livingIn("alba-place-a") != 3 || p.livingIn("alba-place-b") != 3 {
		t.Errorf("not shared out: %+v", p.Monsters[0])
	}
	ask := gamePlanAsk("x", "", nil, want, "")
	if !strings.Contains(ask, "Not more than three monsters in all, for all worlds together: every world has at least two of them, so some live in two worlds.") {
		t.Error("the order asks for more than it wants")
	}
}

// What's planned for a game that's there: held against it, and joined with it.
func TestThePlanForMore(t *testing.T) {
	first := gameWant{worlds: exactly(2), monsters: exactly(4), weapons: exactly(2), pickups: exactly(2), bosses: "last"}
	old := standGame(t, first, nil)
	old.old()
	want := gameWant{worlds: exactly(2), monsters: exactly(5), weapons: exactly(1), wares: exactly(6), bosses: "each", shop: true}
	p := standGame(t, want, old)
	if old.deep() || len(old.Worlds) != 2 {
		t.Error("the plan that's there was changed")
	}
	if len(p.Worlds) != 4 || len(p.Bosses) != 4 || p.Bosses[1].Name != "Alba Giant A" || p.Bosses[1].isNew || !p.Bosses[0].isNew || p.greatest(p.Bosses[1]) || !p.greatest(p.Boss) || p.Boss.World != p.Worlds[3].ID || p.Title != old.Title {
		t.Errorf("%s", p.inWords())
	}
	ask := gameMoreAsk("a game", "more", old, []string{"Example Run"}, want, "")
	for _, has := range []string{`Somebody asked for a game: "a game"`, "two new worlds after the last one, five new monsters, one new weapon, three bosses (exactly one for each of these worlds: Alba Place A, and one for each of your new worlds), what one collects, the shop and six things to buy there", "use none of them: Example Run", "take none of them: walks and touch, flies and shoots, hops and lobs, runs and guards", `The boss at the end of "Alba Place B"`} {
		if !strings.Contains(ask, has) {
			t.Errorf("the order doesn't say %q:\n%s", has, ask)
		}
	}
	if strings.Contains(ask, `"pickups"`) || strings.Contains(ask, `"title"`) || strings.Contains(ask, `  - "straight"`) {
		t.Error("it asks for what isn't wanted, or what's there already")
	}
	// a name and a pair of the old game
	b, _ := json.Marshal(standPlan(ask, ""))
	raw := gameJSON(string(b))
	m := raw["monsters"].([]any)[0].(map[string]any)
	m["name"], m["moves"], m["attacks"] = "Alba Beast A", "walks", "touch"
	if _, faults := readGamePlan(raw, want, old, nil); !slices.Equal(faultKeys(faults), []string{"there alba-beast-a", "old pair alba-beast-a-2"}) {
		t.Errorf("%+v", faults)
	}
	// only monsters: they live in the worlds that are there, and the game stays the plain one it was
	want = gameWant{monsters: exactly(3)}
	if p = standGame(t, want, old); p.deep() || len(p.Worlds) != 2 || len(p.Monsters) != 7 || len(p.Monsters[6].Worlds) == 0 {
		t.Errorf("%s", p.inWords())
	}
}
