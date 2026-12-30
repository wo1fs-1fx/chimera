package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// How large a game is goes by what the message says, and by the computers there are where it doesn't.
func TestHowLargeAGameIs(t *testing.T) {
	says := func(w gameWant) string {
		s := fmt.Sprintf("%s worlds, %s monsters, %s weapons, %s to pick up", w.worlds.words(), w.monsters.words(), w.weapons.words(), w.pickups.words())
		if w.own > 0 {
			s += fmt.Sprintf(", %d in each world", w.own)
		}
		if w.bosses != "" {
			s += ", boss " + strings.TrimSuffix(fmt.Sprint(w.bosses, " ", w.some), " 0")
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
		// what's said of each world is so for each
		{"three worlds, each with four monsters and a boss", 12, false, "three worlds, twelve monsters, two weapons, two to pick up, 4 in each world, boss each"},
		{"Every world gets its own boss, three monsters and a weapon. Four worlds, please.", 12, false, "four worlds, twelve monsters, four weapons, two to pick up, 3 in each world, boss each"},
		{"a boss at the end of every world", 45, false, "two worlds, four or five monsters, two weapons, two to pick up, boss each"},
		{"four worlds, each with a boss, twelve monsters and five weapons", 12, false, "four worlds, twelve monsters, five weapons, two to pick up, boss each"},
		{"four worlds, twelve monsters and two bosses", 12, false, "four worlds, twelve monsters, two weapons, two to pick up, boss some 2"},
	} {
		if got := says(firstWant(readAsks(x.say, false), x.rate, x.better)); got != x.want {
			t.Errorf("%q at %v:\n  %s\n  not %s", x.say, x.rate, got, x.want)
		}
	}
	if w := firstWant(readAsks("a game with twenty worlds", false), 240, false); w.worlds.most != gameWorldsMost || len(w.less) != 1 || w.less[0] != "twenty worlds" {
		t.Errorf("twenty worlds: %+v", w)
	}
	old := standGame(t, gameWant{worlds: exactly(2), monsters: exactly(4), weapons: exactly(2), pickups: exactly(2), bosses: "last"}, nil)
	for say, want := range map[string]string{
		"four more worlds, a boss at the end of each, and a shop":                                       "four worlds, ten to twelve monsters, no weapons, no to pick up, boss new, a shop with six to eight",
		"Add two more worlds after these, each with its own monsters and a boss at its end, and a shop": "two worlds, five or six monsters, no weapons, no to pick up, 2 in each world, boss new, a shop with six to eight",
		"Two new levels. Every world gets its own boss, three monsters and a weapon.":                   "two worlds, six monsters, two weapons, no to pick up, 3 in each world, boss each",
		"three more monsters for every world":                                                           "no worlds, six monsters, no weapons, no to pick up, 3 in each world",
		"three more worlds with bosses":                                                                 "three worlds, seven to nine monsters, no weapons, no to pick up, boss new",
		"three more worlds and two bosses":                                                              "three worlds, seven to nine monsters, no weapons, no to pick up, boss some 2",
		"make it much deeper":                                                                           "four worlds, ten to twelve monsters, four or five weapons, no to pick up, boss each, a shop with six to eight",
		"one more world":                                                                                "one worlds, three monsters, no weapons, no to pick up, boss last",
		"six more monsters and three weapons":                                                           "no worlds, six monsters, three weapons, no to pick up",
		"add a shop":                                                                                    "no worlds, no monsters, no weapons, no to pick up, a shop with six to eight",
		"a boss for the first world":                                                                    "no worlds, no monsters, no weapons, no to pick up, boss one",
		"a boss at the end of every world, please.":                                                     "no worlds, no monsters, no weapons, no to pick up, boss each",
	} {
		if got := says(moreWant(readAsks(say, true), old, 240, false)); got != want {
			t.Errorf("%q:\n  %s\n  not %s", say, got, want)
		}
	}
	// nothing that's there already, and no more than the shop has room for
	full := standGame(t, gameWant{worlds: exactly(2), monsters: exactly(4), weapons: exactly(2), wares: exactly(6), bosses: "each", shop: true}, nil)
	if w := moreWant(readAsks("five more bosses", true), old, 240, false); w.bosses != gameBossesEach || len(w.notes) != 1 || w.notes[0] != "You asked for five bosses: a world has one at its end, so there's room for one." {
		t.Errorf("more bosses than worlds: %+v", w)
	}
	if w := moreWant(readAsks("a shop, a boss for each world and ten things to buy", true), full, 240, false); w.shop || w.bosses != "" || w.wares.most != 2 {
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

// Asked for some parts of a plan again, many leave the braces around them away. On Dec 29 2026 that cost a quick computer's
// plan three rounds in which nothing was read.
func TestThePartsOfAPlanWithoutTheirBraces(t *testing.T) {
	for answer, want := range map[string]string{
		"```json\n\"monsters\": [{\"name\": \"a\"}, {\"name\": \"b\"},]\n```":                            "monsters 2",
		"Here:\n\"monsters\": [{\"name\": \"a\"}],\n\"bosses\": [{\"name\": \"c\"}]\nDone.":              "bosses 1, monsters 1",
		"[{\"name\": \"a\"}, {\"name\": \"b\"}]":                                                         "monsters 2 (alone)",
		"{\"monsters\": [{\"name\": \"a\"}]}":                                                            "monsters 1",
		"I can't do that.":                                                                               "",
		"```json\n{\"name\": \"a\", \"moves\": \"walks\"},\n{\"name\": \"b\", \"moves\": \"hops\"}\n```": "",
	} {
		parts := []string{"monsters", "bosses"}
		if strings.HasSuffix(want, " (alone)") {
			parts, want = parts[:1], strings.TrimSuffix(want, " (alone)")
		}
		var got []string
		v := gameJSONOf(answer, parts)
		for _, p := range []string{"bosses", "monsters"} {
			if n := len(gameList(v[p])); n > 0 {
				got = append(got, fmt.Sprint(p, " ", n))
			}
		}
		if s := strings.Join(got, ", "); s != want {
			t.Errorf("%s\ngave %q, not %q", answer, s, want)
		}
	}
}

// The game draws A to Z. Russian and Greek names are written as they sound, others go back, and in no script are two names
// one because neither has a letter for its file.
func TestNamesInOtherScripts(t *testing.T) {
	want := gameWant{worlds: exactly(3), monsters: exactly(7), weapons: exactly(3), pickups: exactly(2), bosses: "each"}
	plan := func(names func(s string) string) (*gamePlan, []gameFault) {
		b, _ := json.Marshal(standPlan(gamePlanAsk("Игра в стиле пиксель-арт", "", nil, want, ""), ""))
		return readGamePlan(gameJSON(names(string(b))), want, nil, nil)
	}
	p, faults := plan(strings.NewReplacer("Alba Place A", "Ледяной город", "Alba Place B", "Красный лес", "Alba Place C", "Жаркое море", "Alba Beast", "Жук", "Alba Tool", "Лук", "Alba Giant", "Царь", "Alba Gift", "Чай", "Alba Run", "Бегущий огонь").Replace)
	if len(faults) != 0 || len(p.Bosses) != 3 || p.Title != "Begushchiy ogon" || p.Worlds[0].Name != "Ledyanoy gorod" || p.Worlds[0].ID != "ledyanoy-gorod" || p.livingIn("krasnyy-les") < 3 {
		t.Errorf("%+v\n%s", faults, p.inWords())
	}
	p, faults = plan(strings.NewReplacer("Alba Place A", "火の世界", "Alba Place B", "氷の城", "Alba Place C", "空の塔", "Alba Beast", "虫", "Alba Run", "炎の道").Replace)
	if len(faults) != 11 || len(p.Bosses) != 3 || !slices.ContainsFunc(faults, func(f gameFault) bool {
		return f.part == "worlds" && f.text == `The name "火の世界" can't be drawn: the game has only the letters A to Z. Write it with them, as it sounds.`
	}) {
		t.Errorf("%d: %+v", len(faults), faults)
	}
	if n := len(p.Worlds[1].ID); p.Worlds[0].ID == p.Worlds[1].ID || n == 0 || p.livingIn(p.Worlds[1].ID) < 3 {
		t.Errorf("%s: %d", p.Worlds[1].ID, p.livingIn(p.Worlds[1].ID))
	}
	if p = p.settled(want, faults); p.Title != "The Run" || p.Worlds[2].Name != "World 3" || p.Monsters[6].Name != "Monster 7" && !strings.HasSuffix(p.Monsters[6].Name, "G") {
		t.Errorf("%s", p.inWords())
	}
	if s := gamePlanAsk("Игра в стиле пиксель-арт", "", nil, want, ""); !strings.Contains(s, `the title and every "name" are written in Latin letters`) || strings.Contains(gamePlanAsk("Ein Spiel für Zoë", "", nil, want, ""), "Latin letters") {
		t.Error("the order says nothing of the letters, or says it to everybody")
	}
	for from, to := range map[string]string{"Café Müller": "cafe-muller", "Лес 2": "les-2", "": "x", "!!": "x", "The very long name of a place far away": "the-very-long-name-of-a-plac"} {
		if s := gameID(from); s != to {
			t.Errorf("%s: %s", from, s)
		}
	}
	if a, b := gameID("火の世界 2"), gameID("氷の城 2"); a == b || !gamePieceRe.MatchString("world-"+a+".js") || a != gameID("火の世界 2") {
		t.Errorf("%s, %s", a, b)
	}
	for from, to := range map[string]string{"Φωτιά": "Fotia", "Île Æther": "Île Aether", "Одеса": "Odesa", "Łódź": "Lódź", "Щука и Ёж": "Shchuka i Yozh"} {
		if s, ok := gameDrawn(from); s != to || !ok {
			t.Errorf("%s: %s", from, s)
		}
	}
}

// What a model has put into one another is put side by side by a program: nobody has to write it again.
func TestAPlanWithItsPartsInOneAnother(t *testing.T) {
	want := gameWant{worlds: exactly(2), monsters: exactly(4), weapons: exactly(1), pickups: exactly(2), wares: exactly(6), bosses: "each", shop: true}
	b, _ := json.Marshal(standPlan(gamePlanAsk("A game", "", nil, want, ""), ""))
	raw := gameJSON(string(b))
	shop := raw["shop"].(map[string]any)
	shop["wares"], shop["money"] = raw["wares"], raw["money"]
	for i, w := range raw["worlds"].([]any) {
		w.(map[string]any)["boss"] = raw["bosses"].([]any)[i]
	}
	raw["worlds"].([]any)[0].(map[string]any)["monsters"] = raw["monsters"]
	for _, k := range []string{"wares", "money", "bosses", "boss", "monsters"} {
		delete(raw, k)
	}
	p, faults := readGamePlan(map[string]any{"plan": raw}, want, nil, nil)
	if len(faults) > 0 || len(p.Wares) != 6 || len(p.Bosses) != 2 || len(p.Monsters) != 4 || p.Money.Name != "bits" || p.Bosses[0].World != "alba-place-a" {
		t.Errorf("%q", faultKeys(faults))
	}
}

// gameAdds holds how much is added to a game with two worlds, four monsters, two weapons and a boss at its end against what
// messages mean.
func gameAdds(t *testing.T, list map[string]string) {
	t.Helper()
	old := standGame(t, gameWant{worlds: exactly(2), monsters: exactly(4), weapons: exactly(2), pickups: exactly(2), bosses: "last"}, nil)
	for say, want := range list {
		w, got := moreWant(readAsks(say, true), old, 240, false), []string{}
		for _, x := range []struct {
			s         gameSpan
			one, many string
		}{{w.worlds, "world", "worlds"}, {w.monsters, "monster", "monsters"}, {w.weapons, "weapon", "weapons"}, {w.pickups, "gift", "gifts"}} {
			if x.s.most > 0 {
				got = append(got, x.s.of(x.one, x.many))
			}
		}
		if n := w.bossesIn(w.worlds.most, len(old.bare())); n > 0 {
			got = append(got, exactly(n).of("boss", "bosses"))
		}
		if w.shop {
			got = append(got, "a shop")
		}
		if s := strings.Join(got, ", "); s != want {
			t.Errorf("%q adds %s, not %s", say, s, want)
		}
	}
}

// A wish for one thing brings one: "a second weapon" was read as nothing, and so the game got four worlds, ten monsters, four
// weapons, five bosses and a shop. Some of everything is for whoever wants more in general.
func TestAWishForOneThingAddsOne(t *testing.T) {
	const all = "four worlds, ten to twelve monsters, four or five weapons, five bosses, a shop"
	gameAdds(t, map[string]string{
		"I'd like a second weapon, please.": "one weapon", "Give the hero a second weapon": "one weapon", "Quiero una segunda arma": "one weapon", "Füge eine zweite Waffe hinzu": "one weapon", "Ajoute un deuxième boss": "one boss",
		"Add a third world under water, with jellyfish.": "one world, three monsters, one boss", "Add world 3 and world 4": "two worlds, five or six monsters, one boss", "Make levels 3 and 4": "two worlds, five or six monsters, one boss", "The boss is great, add another one": "one boss",
		"Can I have a boss for the first world?": "one boss", "Boss for world 1 please": "one boss", "There is no boss in world 1, add one there": "one boss", "Could I have three weapons": "three weapons", "There's no shop. Add one!": "a shop",
		"Double the number of monsters.": "five or six monsters",
		"make it much deeper":            all, "more please": all, "Can we have more?": all, "Mach es noch größer": all, "add more stuff": all,
	})
}

// What's said of the things that are there is no wish for as many more.
func TestWhatIsThereIsNoWish(t *testing.T) {
	gameAdds(t, map[string]string{
		"The two worlds are great, now add a shop":                      "a shop",
		"I like the three monsters. Please add two weapons.":            "two weapons",
		"The two worlds are great, add another one with five monsters":  "one world, five monsters, one boss",
		"I love the two worlds! Could you add two more just like them?": "two worlds, five or six monsters, one boss",
		"Make all monsters quicker and add two weapons":                 "two weapons",
		"3 more monsters in all worlds":                                 "six monsters",
		"Add these two worlds: one in a jungle and one on the moon":     "two worlds, five or six monsters, one boss",
	})
}

// "Four worlds in total" are two more for a game that has two.
func TestSoManyInTotal(t *testing.T) {
	two, three := "two worlds, five or six monsters, one boss", "three worlds, seven to nine monsters, one boss"
	gameAdds(t, map[string]string{
		"I want 4 worlds in total.": two, "Now there are 2 worlds. I want it to have 4 worlds.": two, "There should be four worlds instead of two.": two, "There should be four worlds, not two": two, "Make it 5 worlds.": three, "Insgesamt sollen es 5 Welten sein": three,
		"Ich will 5 Welten statt 2": three, "Je veux 4 mondes en tout": two, "Quiero 4 mundos en total": two, "I want 10 monsters in total.": "six monsters",
		// but what's added is so many
		"Add 3 worlds with 12 monsters in total": "three worlds, twelve monsters, one boss", "Three more worlds, nine monsters in total": "three worlds, nine monsters, one boss", "make it 3 worlds longer": three,
	})
}

// So many monsters in every world are more than are made in one go, and that's said. Before, ten in each of five worlds were
// ten in all, and nobody was told; six in each were twenty.
func TestManyMonstersInEachWorld(t *testing.T) {
	for say, want := range map[string]struct {
		monsters, weapons int
		less              string
	}{
		"A pixel art game with 5 worlds. Every world has 4 monsters and a boss.":                {20, 0, ""},
		"A pixel art game with 5 worlds. Every world has 7 monsters and a boss.":                {20, 0, "seven monsters in each world"},
		"5 levels, 10 enemies per level and a boss at the end of each":                          {20, 0, "ten monsters in each world"},
		"3 worlds with 10 monsters each":                                                        {24, 0, "ten monsters in each world"},
		"6 worlds, 3 weapons per world, 4 monsters per world":                                   {24, 12, "three weapons in each world"},
		"four worlds, each with a boss, twelve monsters and five weapons":                       {12, 5, ""},
		"3 worlds and 6 types of monsters. Each world should have around 15 monsters to fight.": {6, 0, ""},
		"3 worlds, 6 monsters. 50 monsters should run around in each world.":                    {6, 0, ""},
		"5 worlds. 3 monsters per world, plus 2 extra monsters in the last world":               {15, 0, ""},
	} {
		w := firstWant(readAsks(say, false), 60, false)
		if w.monsters != exactly(want.monsters) || want.weapons > 0 && w.weapons != exactly(want.weapons) || strings.Join(w.less, ", ") != want.less {
			t.Errorf("%q: %s monsters, %s weapons, less than %q", say, w.monsters.words(), w.weapons.words(), w.less)
		}
	}
	if w := firstWant(readAsks("8 worlds with 2 power-ups in each world", false), 60, false); w.pickups.most == 0 {
		t.Error("nothing to pick up in any of eight worlds")
	}
	noChrome(t)
	s, r := gameAsksFor(t, gameApp(t), &gameStand{}, "", chatReq{Message: "A pixel art game with 5 worlds. Every world has 10 monsters and a boss."}, nil)
	g, err := readGame(r.Folder)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(g.plan.Monsters); n != 20 || !strings.Contains(gameReply(s), "You asked for ten monsters in each world, and that's more than is made in one go") {
		t.Errorf("%d monsters: %s", n, gameReply(s))
	}
}

// No plan could have what was asked of it for a world with two monsters: at least three of them in it. Each went back three
// times for that, and nobody was ever done.
func TestAWorldWithTwoMonsters(t *testing.T) {
	noChrome(t)
	a := gameApp(t)
	chat, dir := smallGame(t, a)
	stand := &gameStand{}
	gameAsksFor(t, a, stand, chat, chatReq{Message: "Add a world with two new monsters."}, nil)
	if n := len(stand.of("plan")); n > 3 {
		t.Errorf("%d answers for three plans", n)
	}
	if g, err := readGame(dir); err != nil || len(g.plan.Worlds) != 3 || len(g.plan.Monsters) != 5 {
		t.Errorf("%v: %s", err, g.plan.inWords())
	}
	for monsters := 1; monsters <= gameMonstersMost; monsters++ {
		for worlds := 1; worlds <= gameWorldsMost; worlds++ {
			if n := perWorld(monsters, worlds); n > monsters {
				t.Errorf("%d in each of %d worlds, of %d", n, worlds, monsters)
			}
		}
	}
}
