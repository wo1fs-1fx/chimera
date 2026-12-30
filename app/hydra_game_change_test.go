package main

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// gameChanges has a message change something in the game a chat has.
func gameChanges(t *testing.T, a *App, stand *gameStand, chat, message string) (*Session, *LongRun) {
	t.Helper()
	return gameAsksBy(t, a, stand, chat, chatReq{Message: message}, hydraChangeGameWay, nil)
}

// A coat, a boss, a name: the piece goes to one computer with its code, the boss gets easier until a robot feels it, the name
// is only in the plan. All the rest stays as it is, byte for byte, and what was there is kept beside it.
func TestHydraChangesAGame(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a := gameApp(t)
	chat, dir := smallGame(t, a)
	byHand(t, dir, "tune.js", `"boss": {"alba-giant-a":{"hp":35,"ease":0.8}}`, `"boss": {"alba-giant-a":{"hp":400,"ease":1.8}}`)
	before := readAll(t, dir)
	stand := &gameStand{
		wish: []string{`{"parts": [{"key": "the hero", "different": "red"}]}`, `{"parts": [{"key": "hero", "different": "His coat is blue instead of red."}], "numbers": [{"of": "boss-alba-giant-a", "make it": "easier"}, {"of": "hearts", "make it": 5}], "names": [{"key": "monster-alba-beast-a", "name": "Bert"}], "lives": [{"key": "monster-alba-beast-b", "in": ["world-alba-place-b"]}], "out": []}`},
		wrong: func(key string, n int) string {
			return map[bool]string{true: "same"}[key == "hero" && n == 1]
		},
	}
	s, r := gameChanges(t, a, stand, chat, "Make the hero's coat blue, Alba Giant A is too hard, five hearts, and call Alba Beast A Bert")
	says := gameReply(s)
	t.Log(says)
	after := readAll(t, dir)
	if r.State != "done" || r.Made != 1 || r.Folder != dir || !strings.Contains(after["pieces/hero.js"], "#2040e0") || !strings.HasPrefix(after["pieces/hero.js"], "/* The hero, Alba.") {
		t.Fatalf("%s, brought %d times: %s", r.State, r.Made, says)
	}
	for name, b := range before {
		if strings.HasPrefix(name, "pieces/") && name != "pieces/hero.js" && after[name] != b {
			t.Errorf("%s was changed as well", name)
		}
	}
	for name := range after {
		if _, was := before[name]; !was && !strings.HasPrefix(name, gameBefore+"/") {
			t.Errorf("%s is new", name)
		}
	}
	g, err := readGame(dir)
	if err != nil {
		t.Fatal(err)
	}
	if b := g.tune.boss["alba-giant-a"]; b.HP >= 400 || b.Ease >= 1.8 || g.plan.monster("alba-beast-a").Name != "Bert" || !slices.Equal(g.plan.monster("alba-beast-b").Worlds, []string{"alba-place-b"}) || g.tune.more["hearts"] != 5.0 || !strings.Contains(g.plan.Hero.What, "His coat is blue instead of red") {
		t.Errorf("the boss %+v, hearts %v, %s", b, g.tune.more["hearts"], g.plan.inWords())
	}
	stamps, kept := keptIn(t, dir)
	if len(stamps) != 1 || kept["pieces/hero.js"] != before["pieces/hero.js"] || kept["tune.js"] != before["tune.js"] {
		t.Errorf("no copy of what was there: %q", stamps)
	}
	for _, want := range []string{"**Alba Run** is changed.", "- The hero, Alba: his coat is blue instead of red.", "- Alba Giant A is easier now: of 100 tries a program with a person's hands gets past in ", "- Alba Beast A is called Bert now.", "- Alba Beast B lives in Alba Place B now.", "- The hero begins with 5 hearts now.",
		"Everything else in it is as it was.", "**Tried out:**", "`pieces/hero.js` is new. As it was before, it's in `before/" + stamps[0] + "`"} {
		if !strings.Contains(says, want) {
			t.Errorf("the reply doesn't say %q", want)
		}
	}
	if x := stand.of("which"); len(x) != 2 || !strings.Contains(x[1].q.Words, `"the hero" is none of the keys.`) || !strings.Contains(x[0].q.Words, "- boss-alba-giant-a: The boss Alba Giant A") {
		t.Errorf("who was asked which parts it is: %+v", x)
	}
	if x := stand.of("hero"); len(x) != 2 || !strings.Contains(x[1].q.Words, "It is the same as before, word for word") || !strings.Contains(x[0].q.Words, "THE PERSON SAID: \"Make the hero's coat blue") {
		t.Errorf("the hero: %+v", x)
	}
	if len(stand.asked) != 4 {
		t.Errorf("%d answers", len(stand.asked))
	}
}

// What doesn't work after a change leaves that piece as it was, and what's taken out is out of the plan alone.
func TestAChangeThatDoesNotWork(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a := gameApp(t)
	chat, dir := smallGame(t, a)
	before := readAll(t, dir)
	stand := &gameStand{wrong: func(string, int) string { return "breaks" }, wish: []string{`{"parts": [{"key": "monster-alba-beast-a", "different": "It is blue."}]}`}}
	s, r := gameChanges(t, a, stand, chat, "Make Alba Beast A blue")
	if says := gameReply(s); r.Made != 0 || !strings.Contains(says, "The game stays as it was: no change came that works in it.") {
		t.Errorf("%s: %s", r.State, says)
	}
	if after := readAll(t, dir); after["pieces/monster-alba-beast-a.js"] != before["pieces/monster-alba-beast-a.js"] || after["plan.js"] != before["plan.js"] {
		t.Error("the game was changed")
	}
	if x := stand.of("monster-alba-beast-a"); len(x) < 4 || !strings.Contains(x[1].q.Words, "nobody is not a function") {
		t.Errorf("it wasn't told what breaks: %d answers", len(x))
	}
	// one is changed, one is as it was
	stand = &gameStand{wrong: func(key string, _ int) string {
		return map[bool]string{true: "breaks"}[key == "monster-alba-beast-a"]
	}, wish: []string{`{"parts": [{"key": "monster-alba-beast-a", "different": "It is blue."}, {"key": "monster-alba-beast-b", "different": "It is blue."}], "out": ["monster-alba-beast-c", "world-alba-place-a", "hero"]}`, `{"parts": [{"key": "monster-alba-beast-a", "different": "It is blue."}, {"key": "monster-alba-beast-b", "different": "It is blue."}], "out": ["monster-alba-beast-c"]}`}}
	s, r = gameChanges(t, a, stand, chat, "Make Alba Beast A and Alba Beast B blue, and take Alba Beast C out")
	says := gameReply(s)
	for _, want := range []string{"The monster Alba Beast A is as it was: no change to it came that works.", "The monster Alba Beast B: it is blue.", "The monster Alba Beast C is out of the game."} {
		if !strings.Contains(says, want) {
			t.Errorf("it doesn't say %q:\n%s", want, says)
		}
	}
	after := readAll(t, dir)
	if r.Made != 1 || strings.Contains(after["plan.js"], "Alba Beast C") || after["pieces/monster-alba-beast-c.js"] == "" || after["pieces/monster-alba-beast-a.js"] != before["pieces/monster-alba-beast-a.js"] || after["pieces/monster-alba-beast-b.js"] == before["pieces/monster-alba-beast-b.js"] {
		t.Errorf("brought %d times", r.Made)
	}
	// and what isn't about the game at all
	s, r = gameChanges(t, a, &gameStand{}, chat, "Make my homework shorter")
	if says := gameReply(s); r.Made != 0 || says != "The game stays as it was: it's about nothing in it." {
		t.Error(says)
	}
}

// How hard a world is goes for that world, up as well as down, also where no robot can play.
func TestAWorldGetsEasier(t *testing.T) {
	for _, chrome := range []bool{true, false} {
		if chrome && chromePath() == "" {
			continue
		}
		a := gameApp(t)
		chat, dir := smallGame(t, a)
		byHand(t, dir, "tune.js", `"hard": [0.85,0.85]`, `"hard": [2.6,0.4]`)
		if !chrome {
			noChrome(t)
		}
		wish := `{"numbers": [{"of": "world-alba-place-a", "make it": "easier"}, {"of": "world-alba-place-b", "make it": "harder"}]}`
		s, r := gameChanges(t, a, &gameStand{wish: []string{wish}}, chat, "The first world is too hard, the second too easy")
		g, err := readGame(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range r.Phases {
			if p.Began == nil || p.Ended == nil {
				t.Errorf("the block says that %q was never reached", p.Name)
			}
		}
		if h := g.tune.hard; r.Made != 1 || h[0] >= 2.2 || h[1] <= .45 || !strings.Contains(gameReply(s), "- Alba Place A is easier now") || !strings.Contains(gameReply(s), "- Alba Place B is harder now") {
			t.Errorf("with Chrome %v: brought %d times, %v: %s", chrome, r.Made, h, gameReply(s))
		}
	}
}

// What a clear change to a game is, that a program can say so without asking anybody.
func TestAMessageThatClearlyChangesTheGame(t *testing.T) {
	p := standGame(t, gameWant{worlds: exactly(2), monsters: exactly(3), weapons: exactly(2), pickups: exactly(2), bosses: "last"}, nil)
	p.Monsters[0].Name, p.Monsters[0].ID, p.Weapons[0].Name, p.Weapons[0].ID, p.Hero.ID = "Ember Crab", "ember-crab", "Frost Lance", "frost-lance", "wick"
	for _, message := range []string{"make the hero red", "the crab should be slower", "that boss is too hard", "Make the hero's coat blue", "Change the music of the first world", "The Ember Crab is too fast", "give the frost lance more power",
		"make the second world darker", "Wick should wear a hat", "Mach den Helden rot", "Der Endgegner ist zu schwer", "Take the crab out", "The boss needs to be bigger", "rends le héros bleu", "The monsters should be quicker", "it's too hard", "make the game a bit easier", "Das Spiel ist zu schwer"} {
		if !changesGame(message, p) {
			t.Errorf("%q isn't taken for one", message)
		}
	}
	for _, message := range []string{"Add two worlds", "make another boss", "one more weapon", "How do I make the hero red?", "Thanks, I like the hero!", "Make me a website about crabs in the sea", "Is the boss too hard?", "make two more worlds after these",
		"Noch zwei Welten, bitte", "Write a story about the hero", "a new monster should live in the first world", "What does the crab do", "Make a table of the largest cities", "The weather is too hot", "Make it a poem"} {
		if changesGame(message, p) {
			t.Errorf("%q is taken for one", message)
		}
	}
	// a piece's own code out of its file, whoever wrote it
	js := standCode("hero", "", p.brief("hero", 1), "")
	if got := codeIn(gamePieceFile(p, "hero", gameCode{js: js})); got != strings.TrimSpace(js) {
		t.Errorf("not the same code:\n%s", got)
	}
	if got := codeIn([]byte("hero({});\n")); got != "hero({});" {
		t.Error(got)
	}
	laid := standLaid(p)
	w, faults := readGameWish(gameJSON(`{"parts": [{"key": "hero", "different": "red"}, {"key": "nobody", "different": "x"}, {"key": "world-alba-place-a"}], "numbers": [{"of": "weapon-frost-lance", "make it": "stronger"}, {"of": "pickup-alba-gift-a", "make it": "easier"}, {"of": "game", "make it": "nicer"}, {"of": "hearts", "make it": "five"}], "names": [{"key": "hero", "name": "ワ"}, {"key": "hero", "name": "Окно"}], "out": ["hero", "monster-ember-crab"]}`), laid)
	if len(faults) != 7 || len(w.parts) != 1 || len(w.numbers) != 1 || w.names["hero"] != "Okno" || !slices.Equal(w.out, []string{"monster-ember-crab"}) {
		t.Errorf("%d faults: %q, %+v", len(faults), faults, w)
	}
	// each world is called by its place, since that's how people speak of it
	if s := laid.listed(); !strings.Contains(s, "- world-alba-place-a: Alba Place A, the first world. ") || !strings.Contains(s, "- world-alba-place-b: Alba Place B, the second world. ") || !strings.Contains(s, "(at the end of Alba Place B, the second world)") {
		t.Errorf("the parts:\n%s", s)
	}
	// what's said of one world isn't about another
	p = standGame(t, gameWant{worlds: exactly(3), monsters: exactly(3), weapons: exactly(1), pickups: exactly(2), bosses: "each"}, nil)
	for i, m := range p.Monsters {
		m.Worlds = []string{p.Worlds[i].ID}
	}
	all := `{"parts": [{"key": "hero", "different": "x"}`
	for _, k := range p.keys() {
		if k != "hero" && k != "effects" {
			all += `, {"key": "` + k + `", "different": "x"}`
		}
	}
	for message, want := range map[string]string{
		"make everything in the second world darker":         "world-alba-place-b monster-alba-beast-b boss-alba-giant-b music-alba-place-b",
		"Alles in Welt 3 dunkler":                            "world-alba-place-c monster-alba-beast-c boss-alba-giant-c music-alba-place-c",
		"The monsters of Alba Place A should be blue":        "world-alba-place-a monster-alba-beast-a boss-alba-giant-a music-alba-place-a",
		"die letzte Welt soll heller sein":                   "world-alba-place-c monster-alba-beast-c boss-alba-giant-c music-alba-place-c",
		"make the first world like the second world":         "world-alba-place-a monster-alba-beast-a boss-alba-giant-a music-alba-place-a world-alba-place-b monster-alba-beast-b boss-alba-giant-b music-alba-place-b",
		"make everything in both worlds and all monsters":    "",
		"the first world is too dark, the second too bright": "",
	} {
		w, _ := readGameWish(gameJSON(all+"]}"), standLaid(p))
		w.only(worldsSaid(message, p), p)
		var got []string
		for _, x := range w.parts {
			if kind, id := gamePieceOf(x.key); (kind == "world" || kind == "monster" || kind == "boss" || kind == "music") && id != "boss" {
				got = append(got, x.key)
			}
		}
		if want := strings.Fields(want); len(want) > 0 && (len(got) == 0 || slices.ContainsFunc(got, func(k string) bool { return !slices.Contains(want, k) })) || len(want) == 0 && len(got) < 7 {
			t.Errorf("%q is about %q", message, got)
		}
	}
	if _, faults = readGameWish(gameJSON(`{"parts": [], "why not": ""}`), laid); len(faults) != 1 || !strings.Contains(faults[0], "All five lists are empty") {
		t.Errorf("nothing, and nobody says why: %q", faults)
	}
}

// In a chat with a game a message that wants something new in it, another game or something else altogether isn't a change to
// what's there, even if it speaks of the boss: this way can only change that, and it doesn't go back to one computer.
func TestAWishForSomethingNewIsNoChange(t *testing.T) {
	p := standGame(t, gameWant{worlds: exactly(2), monsters: exactly(3), weapons: exactly(2), pickups: exactly(2), bosses: "last"}, nil)
	p.Monsters[0].Name, p.Monsters[0].ID, p.Weapons[0].Name, p.Weapons[0].ID, p.Hero.ID = "Ember Crab", "ember-crab", "Frost Lance", "frost-lance", "wick"
	for _, message := range []string{
		"Put a boss at the end of every world.", "There should be a shop between the worlds where I can buy things.", "Give the hero a second weapon", "The first world needs a boss", "Give every world a boss of its own", "The second world needs flying monsters", "The worlds are too few, make five",
		"Please make a pixel game about pirates: 3 worlds, 8 monsters, and the last boss is a kraken", "Make a card game with the monsters", "Now make a completely different game about the sea, with a diver as the hero",
		"Give me tips for the last boss", "Tell me how to beat the last boss, he is too strong for me", "Make a poster with the hero and the last boss", "Make a mug with the last boss on it", "Make a list of all the monsters", "Give me the code of the hero", "Take a screenshot of the first world", "Put the names of the monsters into a table",
		"Thanks! The music is great, I could listen to it all day.", "I like it, the last boss is hard but not too hard.", "The boss is too cool!", "Don't change the hero, he's perfect", "The first world is perfect, don't make it harder", "Leave the monsters as they are, they don't need any change",
		"My boss is too strict, how should I tell him that I need a day off", "Make that e-mail to my boss friendlier", "Plan a hike for Sunday. It should be easy.", "It's too hard to find the folder with the game, where is it", "make it easier to read please", "Make me a crab costume", "My son says the boss should be called Rex, what do you think",
	} {
		if changesGame(message, p) {
			t.Errorf("%q is taken for a change", message)
		}
	}
	for _, message := range []string{ // and these are some, however they're said
		"Please make the hero red", "Make all monsters red", "Turn the crab into a lobster", "Let the boss shoot faster", "Give Wick a blue scarf", "Rename Wick to Bo", "The boss should be called Rex", "Take the frost lance out of the game", "Slow down the monsters", "Slow the crab down", "Turn down the music",
		"The last boss is still too hard for me", "The boss's fireballs are too fast", "The hero's jump should be higher", "The music in the second world is too loud", "I love it! Make the hero red", "Nice! The hero should have a longer coat.", "The enemies shoot too often", "Put the hero in a red coat", "Hey, the game is way too fast!",
		"Die Monster sollen langsamer sein", "Gib dem Helden einen roten Mantel", "Le boss est trop dur", "El jefe es demasiado difícil", "Il gioco è troppo difficile",
	} {
		if !changesGame(message, p) {
			t.Errorf("%q isn't taken for one", message)
		}
	}
	p.Shop = &gameShop{gameNamed: gameNamed{Name: "The Den"}}
	if !changesGame("The shop is too dark", p) || !changesGame("make the shop brighter", p) {
		t.Error("the shop that's there can't be changed")
	}
}

// The whole way: a model says that a shop is more for the game, and it gets one; and a new game leaves the old one alone.
func TestAShopComesAndAnotherGameDoesNot(t *testing.T) {
	noChrome(t)
	a, o := switchApp(t)
	stand := &gameStand{wish: []string{`{"parts": [{"key": "hero", "different": "He is a pirate now."}]}`}}
	o.answers = func(said string) string {
		stand.mu.Lock()
		defer stand.mu.Unlock()
		_, reply := stand.answer(said, said, 1)
		return reply
	}
	gen := hydraSends(t, a, chatReq{Message: "Make me a pixel art game with two worlds, three monsters and one weapon."})
	s, r := gameDone(t, a, gen.sessionID)
	dir := r.Folder
	o.next(toolsSay(`{"way": "more", "why": "The game gets a shop."}`))
	hydraSends(t, a, chatReq{SessionID: s.ID, Message: "There should be a shop between the worlds where I can buy things."})
	if s, r = gameDone(t, a, s.ID); r == nil || r.Kind != "hydra-more" || !strings.Contains(gameReply(s), "a shop between two worlds") {
		t.Fatalf("%+v: %s", r, gameReply(s))
	}
	before := readAll(t, dir)
	o.next(toolsSay(`{"way": "one", "why": "It's another game."}`), toolsSay("Here it is."))
	hydraSends(t, a, chatReq{SessionID: s.ID, Message: "Please make a pixel game about pirates: 3 worlds, 8 monsters, and the last boss is a kraken"})
	if s, _ = gameDone(t, a, s.ID); gameReply(s) != "Here it is." || !maps.Equal(before, readAll(t, dir)) {
		t.Errorf("the old game was changed: %s", gameReply(s))
	}
}
