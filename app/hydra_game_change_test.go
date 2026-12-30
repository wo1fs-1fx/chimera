package main

import (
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
		wish: []string{`{"parts": [{"key": "the hero", "different": "red"}]}`, `{"parts": [{"key": "hero", "different": "His coat is blue instead of red."}], "numbers": [{"of": "boss-alba-giant-a", "make it": "easier"}, {"of": "hearts", "make it": 5}], "names": [{"key": "monster-alba-beast-a", "name": "Bert"}], "out": []}`},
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
	if b := g.tune.boss["alba-giant-a"]; b.HP >= 400 || b.Ease >= 1.8 || g.plan.monster("alba-beast-a").Name != "Bert" || g.tune.more["hearts"] != 5.0 || !strings.Contains(g.plan.Hero.What, "His coat is blue instead of red") {
		t.Errorf("the boss %+v, hearts %v, %s", b, g.tune.more["hearts"], g.plan.inWords())
	}
	stamps, kept := keptIn(t, dir)
	if len(stamps) != 1 || kept["pieces/hero.js"] != before["pieces/hero.js"] || kept["tune.js"] != before["tune.js"] {
		t.Errorf("no copy of what was there: %q", stamps)
	}
	for _, want := range []string{"**Alba Run** is changed.", "- The hero, Alba: his coat is blue instead of red.", "- Alba Giant A is easier now: of 100 tries a program with a person's hands gets past in ", "- Alba Beast A is called Bert now.", "- The hero begins with 5 hearts now.",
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
	if _, faults = readGameWish(gameJSON(`{"parts": [], "why not": ""}`), laid); len(faults) != 1 || !strings.Contains(faults[0], "All four lists are empty") {
		t.Errorf("nothing, and nobody says why: %q", faults)
	}
}
