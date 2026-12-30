package main

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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
		w.only(message, p)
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

// What asks for something new, for another game, for an answer or for something else isn't a clear change to the game, though
// it has the words of one: a model is asked which way it is. Each of these had been taken for a change.
func TestAMessageThatIsNoChange(t *testing.T) {
	p := standGame(t, gameWant{worlds: exactly(2), monsters: exactly(3), weapons: exactly(1), pickups: exactly(2), bosses: "last"}, nil)
	for what, list := range map[string][]string{
		"something new":  {"Give every world a boss at its end", "Put a boss at the end of the first world", "Put a shop between the worlds", "The first world needs a boss, too", "Put three dragons into the second world", "There should be a boss at the end of every world", "The game is too short, it needs a third world", "Mach einen Laden zwischen die Welten"},
		"another game":   {"Make a pixel game with three worlds, six monsters and two weapons, and a boss at the end of the last world", "Now make a completely different game about the sea, with a diver as the hero", "Mach ein Pixelspiel mit drei Welten, sechs Monstern und zwei Waffen, der Endgegner soll ein Drache sein"},
		"a question":     {"Give me a list of all monsters", "Give me some tips for the last boss", "I can't beat the boss, what should I do", "Tell me which keys I need for the second world", "Gib mir eine Liste der Monster"},
		"only said":      {"I like the music too!", "The second level is great, too", "The boss is too cool!", "Don't change the hero, he's perfect"},
		"something else": {"The music is great. Now make me a website for my band", "Make a poster with the hero on it", "Turn the story of the hero into a poem", "Make a copy of the game where the hero is a girl, and leave this one as it is", "Make that e-mail to my boss friendlier"},
	} {
		for _, message := range list {
			if changesGame(message, p) {
				t.Errorf("%s: %q is taken for a change to the game, and nobody is asked", what, message)
			}
		}
	}
	// and what's clear stays so, whatever else is in it
	for _, message := range []string{"Make the two bosses easier", "Make all monsters blue", "Make the first two worlds easier", "The boss is far too hard, and all the rest of the game is too easy", "Take the second world out", "Give the hero a red scarf", "Put a hat on the hero", "The boss should roar when it is hit", "Turn the boss into a dragon", "Mach die Musik ruhiger"} {
		if !changesGame(message, p) {
			t.Errorf("%q isn't taken for one any more", message)
		}
	}
	shop := standGame(t, gameWant{worlds: exactly(2), monsters: exactly(3), weapons: exactly(1), pickups: exactly(2), bosses: "each", shop: true, wares: exactly(6)}, nil)
	if message := "Make the shop darker"; !changesGame(message, shop) || changesGame(message, p) {
		t.Error("the shop is one that's there, or it isn't")
	}
}

// gameChat is a chat of the app with a small game from a message, as the app does it. Its models are the stand-in.
func gameChat(t *testing.T) (a *App, o *toolsOllama, stand *gameStand, chat, dir string) {
	t.Helper()
	noChrome(t)
	a, o = switchApp(t)
	stand = &gameStand{}
	o.answers = func(said string) string {
		stand.mu.Lock()
		defer stand.mu.Unlock()
		_, reply := stand.answer(said, said, 1)
		return reply
	}
	gen := hydraSends(t, a, chatReq{Message: "Make me a pixel art game with two worlds, three monsters and one weapon."})
	s, r := gameDone(t, a, gen.sessionID)
	if r == nil || r.State != "done" {
		t.Fatalf("there's no game: %+v", r)
	}
	return a, o, stand, s.ID, r.Folder
}

func (s *gameStand) wants(wish string) {
	s.mu.Lock()
	s.wish = []string{wish}
	s.mu.Unlock()
}

// A boss for every world is more for the game. Where a change came to nothing the message can be sent again, or changed, and
// the page has the same rule.
func TestAGameThatStaysAsItWas(t *testing.T) {
	a, o, stand, chat, dir := gameChat(t)
	o.next(toolsSay(`{"way": "more", "why": "The first world gets a boss."}`))
	hydraSends(t, a, chatReq{SessionID: chat, Message: "Give every world a boss at its end"})
	_, r := gameDone(t, a, chat)
	g, err := readGame(dir)
	if err != nil {
		t.Fatal(err)
	}
	if r.Kind != "hydra-more" || len(g.plan.allBosses()) != 2 {
		t.Errorf("%s: the game has %d bosses", r.Kind, len(g.plan.allBosses()))
	}
	stand.wants(`{"parts": [], "why not": "The hero has no coat."}`)
	o.next()
	hydraSends(t, a, chatReq{SessionID: chat, Message: "Make the hero's coat blue"})
	s, r := gameDone(t, a, chat)
	if r.Kind != "hydra-change" || r.Made != 0 || gameReply(s) != "The game stays as it was: the hero has no coat." {
		t.Fatalf("%+v: %s", r, gameReply(s))
	}
	n := len(s.Messages)
	at := n - 2
	for i, again := range []chatReq{{Regenerate: true}, {Message: "Make Alba Beast A blue", EditAt: &at}} {
		stand.wants(`{"parts": [{"key": "` + []string{"hero", "monster-alba-beast-a"}[i] + `", "different": "It is blue."}]}`)
		again.SessionID, again.Model, again.Here, again.Hydra = chat, "eyes:12b", true, true
		gen, err := a.gens.Start(again)
		if err != nil {
			t.Fatalf("%+v: %v", again, err)
		}
		for a.gens.writes(gen) {
			_, ch := gen.Subscribe()
			for range ch {
			}
		}
		if s, r = gameDone(t, a, chat); len(s.Messages) != n || r.Made != 1 {
			t.Fatalf("%d messages, not %d: %s", len(s.Messages), n, gameReply(s))
		}
		// for the second round it's as if nothing had come of it
		if _, err := a.sessions.Edit(chat, func(s *Session) { longRunOf(s).Made = 0 }); err != nil {
			t.Fatal(err)
		}
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	js, _ := os.ReadFile(filepath.Join("web", "long-run.js"))
	rule := regexp.MustCompile(`(?m)^const lrNothing = .*$`).Find(js)
	var all []*SessionMessage
	var want []bool
	for _, kind := range []string{"hydra-change", "hydra-more", "hydra-pieces", "scene"} {
		for _, said := range []string{"", "The game stays as it was."} {
			for _, made := range []int{0, 2} {
				m := &SessionMessage{Role: "assistant", Content: said, LongRun: &LongRun{Hydra: kind != "scene", Kind: kind, State: "done", Made: made}}
				all, want = append(all, m), append(want, m.ranForNothing())
			}
		}
	}
	list, _ := json.Marshal(all)
	out, err := exec.Command(node, "-e", string(rule)+"\nconsole.log(JSON.stringify("+string(list)+".map(lrNothing)))").CombinedOutput()
	if b, _ := json.Marshal(want); err != nil || strings.TrimSpace(string(out)) != string(b) {
		t.Errorf("the page says %s, and here it's %s (%v)", out, b, err)
	}
}

// "Make it easier" behind another reply is about that one. And who's asked which parts are meant is told what was said before
// when the message alone doesn't say it.
func TestWhatThatIsAbout(t *testing.T) {
	a, o, stand, chat, dir := gameChat(t)
	was := readAll(t, dir)
	stand.wants(`{"numbers": [{"of": "game", "make it": "easier"}]}`)
	one := func(why, says string) { o.next(toolsSay(`{"way": "one", "why": "`+why+`"}`), toolsSay(says)) }
	one("It's a question.", "Recursion is when a function calls itself.")
	hydraSends(t, a, chatReq{SessionID: chat, Message: "What is recursion? My daughter has a test tomorrow"})
	one("It's about the explanation.", "A box in a box in a box.")
	hydraSends(t, a, chatReq{SessionID: chat, Message: "Make it a bit easier, she's ten"})
	if s, _ := a.sessions.Get(chat); s.Messages[len(s.Messages)-1].LongRun != nil || readAll(t, dir)["tune.js"] != was["tune.js"] {
		t.Errorf("the game was changed instead of the explanation: %s", gameReply(s))
	}
	asks := func(message string, asked bool) (words string) { // asked: somebody has to say which way that is
		t.Helper()
		if o.next(); asked {
			o.next(toolsSay(`{"way": "change", "why": "It's a change to the game."}`))
		}
		hydraSends(t, a, chatReq{SessionID: chat, Message: message})
		if _, r := gameDone(t, a, chat); r.Kind != "hydra-change" {
			t.Fatalf("%q: %+v", message, r)
		}
		got, _, _ := o.got()
		for _, x := range got {
			if said := lastOf(x); strings.Contains(said, "These are its parts, each with its key") {
				words = said
			}
		}
		return words
	}
	stand.wants(`{"parts": [{"key": "hero", "different": "His coat is dark green."}]}`)
	asks("The hero should wear dark green instead of that awful red", false) // also behind another reply that's clear
	for _, message := range []string{"Undo that", "A bit darker still", "And the first monster the same way"} {
		if words := asks(message, true); !strings.Contains(words, "that awful red") || !strings.Contains(words, `The person who plays it says: "`+message+`"`) {
			t.Errorf("%q: who says which parts are meant isn't told of the message before it", message)
		}
	}
	if words := asks("Make the first monster slower", false); words == "" || strings.Contains(words, "Earlier in this chat") {
		t.Error("a message that says it all comes with what was said before")
	}
	if words := asks("Make it a bit easier", false); !strings.Contains(words, "Make the first monster slower") { // right after the game nobody has to be asked
		t.Error("it's about what was said before, and that's missing")
	}
}

// What's named by itself has the last word over "all the rest", and nobody is made harder twice. How fast a weapon shoots is in
// its piece: the number for it says how hard it hits.
func TestTheBossIsTooHardAndTheRestTooEasy(t *testing.T) {
	noChrome(t)
	a := gameApp(t)
	chat, dir := smallGame(t, a)
	byHand(t, dir, "tune.js", `"boss": {"alba-giant-a":{"hp":35,"ease":0.8}}`, `"boss": {"alba-giant-a":{"hp":200,"ease":1.3}}`)
	s, _ := gameChanges(t, a, &gameStand{wish: []string{`{"numbers": [{"of": "boss-alba-giant-a", "make it": "easier"}, {"of": "game", "make it": "harder"}]}`}}, chat, "The boss is far too hard, and all the rest of the game is too easy")
	g, err := readGame(dir)
	if err != nil {
		t.Fatal(err)
	}
	if b, says := g.tune.boss["alba-giant-a"], gameReply(s); b.HP >= 200 || b.Ease >= 1.3 || g.tune.hard[0] <= .85 || strings.Count(says, "Alba Giant A is easier now") != 1 || strings.Contains(says, "Alba Giant A is harder") {
		t.Errorf("the boss had hp 200 and ease 1.3, and has %+v now, the worlds are %v hard: %s", b, g.tune.hard, says)
	}
	was := g.tune.power["alba-tool-a"]
	byHand(t, dir, "pieces/weapon-alba-tool-a.js", "#f09ac0", "#d04a3a") // (the stand-in makes blue what's red)
	stand := &gameStand{wish: []string{`{"numbers": [{"of": "weapon-alba-tool-a", "make it": "quicker"}]}`}}
	s, _ = gameChanges(t, a, stand, chat, "Alba Tool A should shoot faster")
	if g, err = readGame(dir); err != nil {
		t.Fatal(err)
	}
	if x := stand.of("weapon-alba-tool-a"); len(x) == 0 || !strings.Contains(x[0].q.Words, "WHAT IS TO BE DIFFERENT ABOUT THIS PIECE: It shoots faster.") || g.tune.power["alba-tool-a"] != was || !strings.Contains(gameReply(s), "- The weapon Alba Tool A: it shoots faster.") {
		t.Errorf("it was to shoot faster, and hits %v times as hard: %s", g.tune.power["alba-tool-a"], gameReply(s))
	}
}

// Which worlds a message is about: of two it had taken only one, and a right answer about the other was thrown away without a
// word.
func TestTwoWorldsInOneMessage(t *testing.T) {
	p := standGame(t, gameWant{worlds: exactly(4), monsters: exactly(4), weapons: exactly(1), pickups: exactly(2), bosses: "last"}, nil)
	for i, m := range p.Monsters {
		m.Worlds = []string{p.Worlds[i].ID}
	}
	p.Monsters[1].Name, p.Monsters[1].ID = "Ember Crab", "ember-crab"
	for _, x := range []struct{ message, named, stays string }{ // what the model names, and what's left of it
		{"Make the first and the last world darker", "world-alba-place-a world-alba-place-d", ""},
		{"Make level 2 and 3 darker", "world-alba-place-b world-alba-place-c", ""},
		{"Welt 1 und 3 sind zu dunkel", "world-alba-place-a world-alba-place-c", ""},
		{"worlds 2 to 4 are too dark", "world-alba-place-b world-alba-place-c world-alba-place-d", ""},
		{"Make worlds 1, 2, and 4 darker", "world-alba-place-a world-alba-place-b world-alba-place-d", ""},
		{"Give the last boss the colors of the first world", "boss-alba-giant-a", ""},
		{"Make the monster from the first world and the boss blue", "monster-alba-beast-a boss-alba-giant-a", ""},
		{"Give the crab and the hero the colors of the first world", "hero monster-ember-crab", ""},
		{"make everything in the second world darker", "world-alba-place-a world-alba-place-b monster-ember-crab", "world-alba-place-b monster-ember-crab"},
		{"make everything in level 2 and 3 darker", "world-alba-place-a world-alba-place-b world-alba-place-c", "world-alba-place-b world-alba-place-c"},
		{"The boss of the second world is too dark, make the world brighter as well", "world-alba-place-b world-alba-place-c", "world-alba-place-b"},
	} {
		w := &gameWish{}
		for _, k := range strings.Fields(x.named) {
			w.parts = append(w.parts, gamePartWish{k, "x"})
		}
		w.only(x.message, p)
		var got []string
		for _, y := range w.parts {
			got = append(got, y.key)
		}
		if want := strings.Fields(firstOf(x.stays, x.named)); !slices.Equal(got, want) || len(got)+len(w.other) != len(strings.Fields(x.named)) {
			t.Errorf("%q: the model named %s, and it's %q, without %q", x.message, x.named, got, w.other)
		}
	}
	// and what's left out all the same is said
	noChrome(t)
	a := gameApp(t)
	chat, dir := smallGame(t, a)
	before := readAll(t, dir)
	s, _ := gameChanges(t, a, &gameStand{wish: []string{`{"parts": [{"key": "world-alba-place-a", "different": "It is darker."}, {"key": "world-alba-place-b", "different": "It is darker."}]}`}}, chat, "Make everything in the second world darker")
	if after := readAll(t, dir); after["pieces/world-alba-place-a.js"] != before["pieces/world-alba-place-a.js"] || after["pieces/world-alba-place-b.js"] == before["pieces/world-alba-place-b.js"] || !strings.Contains(gameReply(s), "- Not touched, since you speak of Alba Place B: the world Alba Place A.") {
		t.Error(gameReply(s))
	}
}

// A world that's taken out: who ends the game still does, whoever else went with it or lives somewhere else now is said, and
// what goes isn't changed. A boss that was tried without being in the plan any more had ended Chimera itself.
func TestAWorldTakenOut(t *testing.T) {
	noChrome(t)
	a := gameApp(t)
	chat, dir := smallGame(t, a)
	g, err := readGame(dir)
	if err != nil {
		t.Fatal(err)
	}
	c := g.plan.monster("alba-beast-c")
	byHand(t, dir, "plan.js", strings.Join([]string{`"attacks": "` + c.Attacks + `",`, `   "worlds": [`, `    "` + c.Worlds[0] + `",`, `    "` + c.Worlds[1] + `"`, `   ]`}, "\n"), `"attacks": "`+c.Attacks+`", "worlds": ["alba-place-b"]`) // it lives in the second world alone
	s, _ := gameChanges(t, a, &gameStand{wish: []string{`{"parts": [{"key": "boss-alba-giant-a", "different": "It is bigger."}], "out": ["world-alba-place-b"]}`}}, chat, "Take the second world out, and make the boss bigger")
	if g, err = readGame(dir); err != nil {
		t.Fatal(err)
	}
	if b := g.plan.bossOf("alba-giant-a"); b == nil || b.World != "alba-place-a" || len(g.plan.Worlds) != 1 || !slices.Equal(g.plan.monster("alba-beast-c").Worlds, []string{"alba-place-a"}) {
		t.Errorf("what's there now: %s", g.plan.inWords())
	}
	for _, want := range []string{"- The world Alba Place B is out of the game.", "- Alba Giant A stands at the end of Alba Place A now.", "- Alba Beast C lives in Alba Place A now.", "- The boss Alba Giant A: it is bigger."} {
		if !strings.Contains(gameReply(s), want) {
			t.Errorf("it doesn't say %q:\n%s", want, gameReply(s))
		}
	}
	// a boss of its own goes with its world, and nobody works on it any more
	gameAsksFor(t, a, &gameStand{}, chat, chatReq{Message: "One more world, with a boss"}, nil)
	stand := &gameStand{wish: []string{`{"parts": [{"key": "boss-alba-giant-a", "different": "It stands at the end of the second world."}], "numbers": [{"of": "boss-alba-giant-a", "make it": "easier"}], "out": ["world-alba-place-a"]}`}}
	s, _ = gameChanges(t, a, stand, chat, "Take the first world out, but keep its boss and put it at the end of the second one, and make him easier")
	if g, err = readGame(dir); err != nil {
		t.Fatal(err)
	}
	if says := gameReply(s); len(stand.of("boss-alba-giant-a")) > 0 || len(g.plan.allBosses()) != 1 || g.plan.Bosses[0].World != "brix-place-a" || !strings.Contains(says, "- The boss Alba Giant A is out as well, with its world.") || strings.Contains(says, "easier") || strings.Contains(says, "- The boss Alba Giant A:") {
		t.Errorf("%s\n%s", g.plan.inWords(), says)
	}
	// somebody has the same world in it twice, and nothing else: it isn't taken out
	w := &gameWorld{gameNamed: gameNamed{Name: "Dune", ID: "dune"}}
	twice := &gameWork{plan: &gamePlan{Worlds: []*gameWorld{w, w}}, old: &gameLaid{plan: &gamePlan{Worlds: []*gameWorld{w, w}}}}
	if twice.renamed(&gameWish{out: []string{"world-dune"}}); len(twice.plan.Worlds) != 2 || !slices.Equal(twice.told, []string{"The world Dune is still there: without it there would be no game."}) {
		t.Errorf("%d worlds: %q", len(twice.plan.Worlds), twice.told)
	}
	// tried or pictured by itself, a piece that's in the plan no more is only read
	js := codeIn(g.pieces["boss-alba-giant-a"].file)
	if r := tryPiece(t.Context(), g.plan, "boss-alba-giant-a", js, g.pieces, 2); r.err != nil || !usable(r) {
		t.Errorf("%+v", r)
	}
	if b, err := pictureOf(t.Context(), g.plan, "boss-alba-giant-a", js, g.pieces, 2); err == nil {
		t.Errorf("a picture of %d bytes", len(b))
	}
}

// Whoever takes a monster out of plan.js while the game is still made better keeps Chimera running, and the monster stays out.
func TestAMonsterTakenOutWhileItIsMade(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a := gameApp(t)
	stand := &gameStand{}
	l := a.newHydraLead(a.sessions.New().ID, chatReq{Better: true}, "x")
	l.lanes, l.send = func() []hydraLane { return gameLanes }, stand.send
	g := newGameWork(l)
	defer g.close()
	g.plan = standGame(t, gameWant{worlds: exactly(2), monsters: exactly(3), weapons: exactly(1), pickups: exactly(2), bosses: "last"}, nil)
	code := map[string]string{}
	for _, k := range []string{"world-alba-place-a", "monster-alba-beast-c"} {
		kind, id := gamePieceOf(k)
		code[k] = standCode(kind, id, g.plan.brief(k, 1), "")
	}
	g.keep(&gameMade{key: "world-alba-place-a", js: code["world-alba-place-a"], try: 1})
	now := g.plan.clone() // as it's taken over with the next version (hands)
	now.Monsters = slices.DeleteFunc(now.Monsters, func(m *gameMonster) bool { return m.ID == "alba-beast-c" })
	g.planMu.Lock()
	g.plan = now
	g.planMu.Unlock()
	m := g.tried(t.Context(), gameJob{"monster-alba-beast-c", 2}, code["monster-alba-beast-c"], 3)
	if m.err != nil || !usable(m.gameTried) {
		t.Errorf("%+v", m)
	}
	g.oneGround(map[string][]*gameMade{"monster-alba-beast-c": {m, {key: m.key, js: m.js, try: 1}}})
}

// What of a message isn't done is said: more parts than go at once, what's to be new, and what's to be different where only
// something new is made.
func TestWhatIsNotDoneIsSaid(t *testing.T) {
	noChrome(t)
	a := gameApp(t)
	s, r := gameAsksFor(t, a, &gameStand{}, "", chatReq{Message: "A pixel game with four worlds, fourteen monsters and two weapons."}, nil)
	g, err := readGame(r.Folder)
	if err != nil {
		t.Fatal(err)
	}
	var parts []string
	for _, m := range g.plan.Monsters {
		parts = append(parts, `{"key": "monster-`+m.ID+`", "different": "It is blue."}`)
	}
	s, _ = gameChanges(t, a, &gameStand{wish: []string{`{"parts": [` + strings.Join(parts, ", ") + `]}`}}, s.ID, "Make all the monsters blue")
	if want := "- Not changed yet: the monster Alba Beast M and the monster Alba Beast N. In one go it's twelve parts at most"; len(parts) != 14 || !strings.Contains(gameReply(s), want) {
		t.Errorf("of %d monsters it doesn't say %q:\n%s", len(parts), want, gameReply(s))
	}
	const both = "Make the hero blue and add two more worlds"
	wish := []string{`{"parts": [{"key": "hero", "different": "His coat is blue."}]}`}
	chat, _ := smallGame(t, a)
	if s, _ = gameChanges(t, a, &gameStand{wish: wish}, chat, both); !strings.Contains(gameReply(s), "- Not added yet: more worlds. That's a message of its own.") {
		t.Errorf("not a word of the two worlds:\n%s", gameReply(s))
	}
	chat, _ = smallGame(t, a)
	if s, _ = gameAsksFor(t, a, &gameStand{wish: wish}, chat, chatReq{Message: both}, nil); !strings.Contains(gameReply(s), "What's to be different about what was there (“Make the hero blue”) isn't done yet: write that in a message of its own.") {
		t.Errorf("not a word of the hero:\n%s", gameReply(s))
	}
	if s, _ = gameAsksFor(t, a, &gameStand{}, chat, chatReq{Message: "One more weapon, please"}, nil); strings.Contains(gameReply(s), "isn't done yet") {
		t.Errorf("all of it was done:\n%s", gameReply(s))
	}
	chat, _ = smallGame(t, a)
	if s, _ = gameChanges(t, a, &gameStand{wish: []string{`{"out": ["weapon-alba-tool-a"]}`}}, chat, "Take the weapon out, he should only jump"); !strings.HasPrefix(gameReply(s), "The game stays as it was: the weapon Alba Tool A is still there: without it there would be no game.") {
		t.Errorf("the reason isn't said: %s", gameReply(s))
	}
}

// "One more heart": who says what number that is knows how many there are now.
func TestHowManyHeartsThereAre(t *testing.T) {
	noChrome(t)
	a := gameApp(t)
	chat, dir := smallGame(t, a)
	for _, hearts := range []string{"3", "5"} {
		stand := &gameStand{wish: []string{`{"numbers": [{"of": "hearts", "make it": 5}]}`}}
		gameChanges(t, a, stand, chat, "Give the hero two more hearts")
		if x := stand.of("which"); len(x) != 1 || !strings.Contains(x[0].q.Words, "now it's "+hearts+".") {
			t.Errorf("nobody says that there are %s: %+v", hearts, x)
		}
	}
	if !strings.Contains(readAll(t, dir)["tune.js"], `"hearts": 5`) {
		t.Error("there aren't five")
	}
}
