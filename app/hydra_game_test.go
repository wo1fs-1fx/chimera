package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// pantry is a plan for the samples: a kitchen, to which each of them is a piece.
func pantry() *gamePlan {
	n := func(name, id string) gameNamed { return gameNamed{Name: name, ID: id, What: "x", isNew: true} }
	p := &gamePlan{Title: "Pantry", Story: "x", Look: "x", Hero: &gameHero{n("Cook", "cook")},
		Worlds:   []*gameWorld{{gameNamed: n("Pantry", "pantry"), Colours: []string{"#402a60", "#4a3a5c", "#5e4460", "#6f4a30", "#f0b050"}, Stands: "a shelf", Block: "a tomato"}},
		Monsters: []*gameMonster{{gameNamed: n("Kettle", "kettle"), Moves: "hops", Attacks: "lobs", Worlds: []string{"pantry"}}},
		Weapons:  []*gameWeapon{{gameNamed: n("Salt", "saltshaker"), Shoots: "straight"}},
		Pickups:  []*gamePickup{{gameNamed: n("Honey", "honeyjar"), Does: "points"}},
		Bosses:   []*gameBoss{{gameNamed: n("Oven", "grandoven"), World: "pantry", Attacks: []string{"shoots", "lobs"}}},
		Money:    &gameMoney{n("Coins", "")}, Shop: &gameShop{gameNamed: n("Den", ""), Keeper: "a cook"},
		Wares: []*gameWare{{gameNamed: n("Honey jar", "honeyjar"), Does: "heart", Price: 20}}}
	p.Boss = p.Bosses[0]
	return p
}

var pantryPieces = map[string]string{"hero": "hero", "world-pantry": "world", "monster-kettle": "monster", "weapon-saltshaker": "weapon", "pickup-honeyjar": "pickup", "boss-grandoven": "boss", "music-pantry": "music", "effects": "effects", "ware-honeyjar": "ware", "coin": "coin", "shop": "shop"}

// The samples show the models the form of a piece, so there can't be a fault in one but that it's the sample.
func TestTheSamplesOfAGameAreWhole(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel) // (its parts go on after it)
	worlds := gamePieces{"world-pantry": {js: gameSample("world")}}
	for key, kind := range pantryPieces {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			at := time.Now()
			r := tryPiece(ctx, pantry(), key, gameSample(kind), worlds, map[bool]int{true: 2}[kind != "music" && kind != "effects"])
			t.Logf("%s: stage %d after %v, a picture of %d bytes", key, r.stage, time.Since(at).Round(time.Millisecond), len(r.picture))
			if r.err != nil {
				t.Fatal(r.err)
			}
			if at := os.Getenv("GAME_OUT"); at != "" && len(r.picture) > 0 { // (to look at them)
				_ = os.WriteFile(filepath.Join(at, key+".jpg"), r.picture, 0o644)
			}
			if wide, _ := imageSize(r.picture); wide != map[bool]int{true: 640}[kind != "music" && kind != "effects"] && kind != "shop" {
				t.Errorf("its picture is %d wide", wide)
			}
			for _, f := range r.faults {
				if f.key != "sample" && !(kind == "effects" && f.key == "lacks") { // (three sounds say enough about the form)
					t.Errorf("%s: %s", f.key, f.text)
				}
			}
		})
	}
}

// standGame is a plan of the stand-in's, for a game with that much in it.
func standGame(t *testing.T, want gameWant, old *gamePlan) *gamePlan {
	t.Helper()
	ask := gamePlanAsk("A game", "", nil, want, "")
	if old != nil {
		ask = gameMoreAsk("", "More", old, nil, want, "")
	}
	b, _ := json.Marshal(standPlan(ask, ""))
	p, faults := readGamePlan(gameJSON(string(b)), want, old, nil)
	if len(faults) > 0 {
		t.Fatalf("the stand-in's own plan has faults: %+v", faults)
	}
	return p
}

// Every kind of piece: a good one has no fault, a typical mistake is found, with the line it's on, and what the frame puts
// right by itself doesn't go back.
func TestEachPieceOfAGameIsTried(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	want := gameWant{worlds: exactly(2), monsters: exactly(8), weapons: exactly(3), pickups: exactly(2), wares: exactly(6), bosses: "each", shop: true}
	p := standGame(t, want, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	was := gameTryTime
	gameTryTime = 8 * time.Second // one of them never comes to an end
	t.Cleanup(func() { cancel(); gameTryTime = was })
	code := func(key, wrong string) string {
		kind, id := gamePieceOf(key)
		return standCode(kind, id, p.brief(key, 1), wrong)
	}
	worlds := gamePieces{}
	for _, w := range p.Worlds {
		worlds["world-"+w.ID] = gameCode{js: code("world-"+w.ID, "")}
	}
	// what's tried, its mistake, and the faults it's to have ("": none), and whether the line is known
	list := [][3]string{{"hero", "far out", ""}, {"monster-alba-beast-a", "dot", ""}, {"monster-alba-beast-b", "timer", ""}, {"music-alba-place-a", "half a bar", ""},
		{"monster-alba-beast-c", "breaks", "breaks 1"}, {"monster-alba-beast-a", "no number", "breaks"}, {"monster-alba-beast-a", "loop", "hangs 1"}, {"monster-alba-beast-a", "moves", "moves 1"}, {"monster-alba-beast-d", "still", "still go 1"},
		{"monster-alba-beast-e", "page", "forbidden 1"}, {"monster-alba-beast-f", "none", "no code"}, {"monster-alba-beast-f", "cut off", "no code"}, {"world-alba-place-a", "names", "names 1,far 1"}, {"world-alba-place-b", "paint", "unpainted 1"},
		{"weapon-alba-tool-c", "shoots", "shoots 1"}, {"weapon-alba-tool-a", "silent", "silent 1"}, {"pickup-alba-gift-a", "does", "does 1"}, {"boss-alba-giant-a", "attacks", "attacks 1"}, {"music-alba-place-b", "notes", "notes 1"},
		{"effects", "some", "lacks"}, {"coin", "dark", "dark item 1"}, {"shop", "paint", "unpainted 1"}, {"ware-alba-ware-c", "friend", "lacks go"}}
	for _, k := range p.keys() {
		if !strings.HasPrefix(k, "music-") || k == "music-boss" {
			list = append(list, [3]string{k, "", ""})
		}
	}
	for _, x := range list {
		t.Run(strings.TrimSpace(x[0]+" "+x[1]), func(t *testing.T) {
			t.Parallel()
			js := code(x[0], x[1])
			answer := "```js\n" + js + "\n```"
			if x[1] == "none" {
				answer = "I would begin with the body."
			} else if x[1] == "cut off" {
				answer = "```js\n" + js[:len(js)/2]
			}
			r := tryPiece(ctx, p, x[0], gameCodeOf(answer), worlds, 0)
			if r.err != nil {
				t.Fatal(r.err)
			}
			var got []string
			for _, f := range r.faults {
				s := f.key
				if f.line > 0 {
					s += " 1"
				}
				got = append(got, s)
			}
			wants := []string{}
			if x[2] != "" {
				wants = strings.Split(x[2], ",")
			}
			slices.Sort(got)
			slices.Sort(wants)
			if !slices.Equal(got, wants) {
				t.Errorf("found %q, and it should be %q: %+v", got, wants, r.faults)
			}
			for _, f := range r.faults {
				if f.line > 0 && !strings.Contains(f.text, fmt.Sprintf("(line %d: ", f.line)) {
					t.Errorf("the line isn't quoted: %s", f.text)
				}
			}
		})
	}
}

// On a phone the game's own touch is what counts: Chimera's thumb pad would lie over it. The game says so, the phone's
// script passes it on, and the chat's page heeds it.
func TestAPixelGameHasItsOwnTouch(t *testing.T) {
	page, err := webFS.ReadFile("web/phone.js")
	if err != nil {
		t.Fatal(err)
	}
	for what, in := range map[string]string{"window.ownTouch = true;": gameFile("frame.js"), "own: !!window.ownTouch": phonePageScript, "own: !!m.own": string(page), "!p._page.own": string(page)} {
		if !strings.Contains(in, what) {
			t.Errorf("nobody says %q", what)
		}
	}
}

// Whoever changes the kit writes its new sum down: a game that was made with the one before would keep an old kit for good
// if nobody knew that it's Chimera's own.
func TestTheKitsSumsAreWrittenDown(t *testing.T) {
	pixel, err := gamePixel()
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{"frame.js": []byte(gameFile("frame.js")), "pixel.js": pixel} {
		if sum := gameSum(b); !slices.Contains(gameKits[name], sum) {
			t.Errorf("gameKits (hydra_game_folder.go) doesn't have this %s: add %q", name, sum)
		}
	}
}

// A fight with a boss in the middle of a game is over when it falls, also where no shop comes after it: measured to the end
// of the whole game, the robot fell so often that a boss was made to last three seconds (Dec 29 2026).
func TestABossInTheMiddleIsMeasuredAlone(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	p := standGame(t, gameWant{worlds: exactly(3), monsters: exactly(5), weapons: exactly(1), pickups: exactly(1), bosses: "each"}, nil)
	if !p.deep() || p.Shop != nil || len(p.Bosses) != 3 {
		t.Fatalf("not the game this is about: %d bosses, a shop %v", len(p.Bosses), p.Shop != nil)
	}
	g := standLaid(p)
	for _, b := range p.Bosses {
		g.tune.boss[b.ID] = gameBossTune{HP: 12, Ease: .6}
	}
	tab := gameInATab(t, g)
	for i := range p.Worlds {
		var m fightPlayed
		if err := tab.ask(fmt.Sprintf("TRY.bossfight(%d, 6, {}, 0)", i), time.Minute, &m); err != nil {
			t.Fatal(err)
		}
		if m.Won < 5 || m.Secs > 15 || m.Secs < 2 {
			t.Errorf("the boss of world %d: %+v", i+1, m)
		}
	}
}

// standLaid is a game of the stand-in's pieces.
func standLaid(p *gamePlan) *gameLaid {
	g := &gameLaid{plan: p, pieces: gamePieces{}, tune: newGameTune(len(p.Worlds)), in: gameIn}
	for _, key := range p.keys() {
		kind, id := gamePieceOf(key)
		g.pieces[key] = gameCode{js: standCode(kind, id, p.brief(key, 1), "")}
	}
	return g
}

// gameInATab is a game with the robot in it, open in a hidden Chrome until the test is over.
func gameInATab(t *testing.T, g *gameLaid) *gameTab {
	t.Helper()
	dir := t.TempDir()
	if err := g.write(t.Context(), dir, true); err != nil {
		t.Fatal(err)
	}
	tab, err := gameTabIn(t.Context(), dir, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tab.close)
	if err := tab.open("try.html", gameDesk); err != nil {
		t.Fatal(err)
	}
	return tab
}

// A boss is taller than any jump, and one that rushes at the hero stands over him for a while: it hurts once, as it arrives,
// and not whoever jumps then. A frame somebody has changed may be older than the robot, which gets along with it.
func TestARushCanBeJumpedOver(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	p := standGame(t, gameWant{worlds: exactly(1), monsters: exactly(3), weapons: exactly(1), bosses: "last"}, nil)
	g := standLaid(p)
	key := "boss-" + p.Boss.ID
	g.pieces[key] = gameCode{js: regexp.MustCompile(`(?s)  move\(m, dt, G\) \{.*\n  \},`).ReplaceAllString(g.pieces[key].js, "  move(m, dt, G) { m.vx = m.t > 2 && m.t < 5 ? -200 : clamp((G.W - 60 - m.x) * 2, -90, 90); },")}
	tab := gameInATab(t, g)
	hits := func(hands string) (n float64) {
		if err := tab.ask(`TRY.play({ world: 0, at: 1e6, never: true }, () => `+hands+`, 9, 1).hurtBy["`+key+`"] || 0`, time.Minute, &n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := hits("() => ({})"); n != 1 {
		t.Errorf("whoever stands still is hurt %.0f times", n)
	}
	if n := hits("(R) => ({ jump: !!R.boss && R.boss.x - 62 < 85 })"); n != 0 {
		t.Errorf("whoever jumps as it comes is hurt %.0f times", n)
	}
	old := `delete F.tall; delete F.reach; delete F.painter; delete F.breaks;`
	g.kit = map[string][]byte{"frame.js": []byte(strings.Replace(gameFile("frame.js"), "\n  return F;", "\n  "+old+"\n  return F;", 1))}
	if !strings.Contains(string(g.kit["frame.js"]), old) {
		t.Fatal("the frame isn't an older one")
	}
	played, err := g.played(t.Context(), 1, time.Now().Add(time.Minute))
	if err != nil || played.of == 0 || len(played.broke) > 0 {
		t.Errorf("with an older frame: %+v, %v", played, err)
	}
	if r := tryPiece(t.Context(), p, "world-"+p.Worlds[0].ID, g.pieces["world-"+p.Worlds[0].ID].js, gamePieces{}, 2); r.err != nil || len(r.faults) > 0 {
		t.Errorf("%+v", r)
	}
}

// What goes back says which part of the plan isn't so, and what's right.
func TestWhatIsOffInAMonstersWay(t *testing.T) {
	fine := map[string]monsterTried{
		"walks": {Ground: 1, Begins: -20}, "runs": {Ground: 1, Quickest: -60}, "hops": {Hops: 3}, "flies": {Low: 30, High: 45}, "swoops": {First: 80, High: 80, Low: 10}, "rises": {First: -40, High: 0}, "stays": {Ground: 1},
		"circles": {Low: 20, High: 50, Swing: 140, Turns: 2}, "blinks": {Hidden: 2, Hides: 1, Secs: 2.5}}
	for _, w := range gameMoves {
		m, ok := fine[w.word]
		if off := m.offFrom(&gameMonster{Moves: w.word, Attacks: "touch"}); !ok || len(off) > 0 {
			t.Errorf("%s: %q", w.word, off)
		}
		if off := (monsterTried{Secs: 2, Hides: 1.9, First: 20, High: -9, Low: -9, Own: 40, Begins: 90}).offFrom(&gameMonster{Moves: w.word, Attacks: "touch"}); len(off) == 0 {
			t.Errorf("%s: nothing is wrong with it", w.word)
		}
	}
	m := fine["circles"]
	m.Low = 0
	if off := m.offFrom(&gameMonster{Moves: "circles"}); len(off) != 1 || off[0] != "its feet come down to 0 points above the ground: never lower than 12, so the middle of its way has to be higher" {
		t.Errorf("%q", off)
	}
	for attack, m := range map[string]monsterTried{"touch": {}, "charges": {Begins: -20, Quickest: -150}, "guards": {Guards: .5}, "explodes": {Ends: 4}, "shoots": {Shots: 2, Straight: true}, "lobs": {Shots: 1, Lobbed: true}, "drops": {Shots: 1, Dropped: true}, "bursts": {Shots: 4, Burst: 4}} {
		if off := m.offInAttack(attack); off != "" {
			t.Errorf("%s: %q", attack, off)
		}
		if off := (monsterTried{Shots: 1, Secs: 2}).offInAttack(attack); off == "" && attack != "touch" {
			t.Errorf("%s: nothing is wrong with it", attack)
		}
	}
	m = monsterTried{Ground: 1, Own: -60}
	if off := m.offFrom(&gameMonster{Moves: "stays", Attacks: "charges"}); len(off) != 0 {
		t.Errorf("it stands until it rushes: %q", off)
	}
}

// What a monster's maker is told that works does work: each way to move, and each to attack, in a monster made of nothing else.
func TestTheWaysThatAreSaidToWork(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	list := [][2]string{{"flies", "drops"}, {"flies", "bursts"}, {"blinks", "lobs"}, {"stays", "charges"}, {"walks", "guards"}, {"hops", "explodes"}, {"circles", "shoots"}}
	for _, w := range gameMoves {
		list = append(list, [2]string{w.word, "touch"})
	}
	for _, w := range gameShoots {
		t.Run(w.word, func(t *testing.T) {
			t.Parallel()
			every, fire, _ := strings.Cut(regexp.MustCompile(` \([^()]*\)$`).ReplaceAllString(gameShown[w.word], ""), "; in fire: ")
			p := pantry()
			p.Weapons[0].Shoots = w.word
			js := fmt.Sprintf("weapon(\"saltshaker\", {\n  %s, ammo: 20, sound: [[400, .04], [300, .05]],\n  art: { sprites: { held: { size: [22, 12], draw(p) { p.box(0, 3, 14, 6, 'brass'); p.tube(13, 2, 8, 8, 'iron'); p.dots([[4, 5]], 'white', .9); p.box(2, 8, 4, 4, 'wood'); } }, bullet: { size: [8, 8], draw(p) { p.ball(0, 0, 8, 8, 'yellow'); p.ball(2, 2, 4, 4, 'white'); p.dots([[6, 6]], 'orange', .5); } } } },\n  fire(G, x, y) { %s },\n});", every, fire)
			r := tryPiece(ctx, p, "weapon-saltshaker", js, gamePieces{}, 0)
			if r.err != nil {
				t.Fatal(r.err)
			}
			for _, f := range r.faults {
				if !strings.HasPrefix(f.key, "plain") {
					t.Errorf("%s: %s\n%s", f.key, f.text, js)
				}
			}
		})
	}
	for _, x := range list {
		t.Run(x[0]+" "+x[1], func(t *testing.T) {
			t.Parallel()
			start, move, beside := "", "", ""
			for _, word := range x {
				way := regexp.MustCompile(`\(and another m\.pose [^)]*\)`).ReplaceAllString(gameShown[word], "")
				if fn, ok := strings.CutPrefix(way, "beside move: "); ok {
					beside = fn + ","
					continue
				}
				if first, then, ok := strings.Cut(way, " in move"); ok {
					start += strings.TrimPrefix(first, "in start:")
					_, way, _ = strings.Cut(then, ": ")
				}
				move += "\n    " + way
			}
			p := pantry()
			p.Monsters[0].Moves, p.Monsters[0].Attacks = x[0], x[1]
			js := fmt.Sprintf("monster(\"kettle\", {\n  hp: 2, points: 30, colour: 'red',\n  art: { moving: { go: %s }, sprites: { shot: { size: [10, 10], draw(p) { p.ball(1, 1, 8, 8, 'yellow'); } } } },\n  start(m, G) {%s },\n  move(m, dt, G) {%s\n  },\n  %s\n});", standPic(38, 34, "#e06040", "#f8f0d0", true), start, move, beside)
			r := tryPiece(ctx, p, "monster-kettle", js, gamePieces{}, 0)
			if r.err != nil {
				t.Fatal(r.err)
			}
			for _, f := range r.faults {
				if slices.Contains([]string{"moves", "attacks", "breaks", "no call", "unfair"}, f.key) {
					t.Errorf("%s: %s\n%s", f.key, f.text, js)
				}
			}
		})
	}
}

// What a weapon throws in an arc comes down at one place, and everybody walks through there: it hits when that's in the picture,
// wherever that is. One that flies over all of them goes back with how far it flew and what's right, and that is right.
func TestAWeaponThatThrows(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	p := pantry()
	p.Weapons[0].Shoots = "arc"
	thrown := func(t *testing.T, numbers string) (faults []string) {
		js := fmt.Sprintf("weapon(\"saltshaker\", {\n  every: 0.7, ammo: 20, sound: [[400, .04], [300, .05]],\n  art: { sprites: { held: { size: [22, 12], draw(p) { p.box(0, 3, 14, 6, 'brass'); p.tube(13, 2, 8, 8, 'iron'); p.dots([[4, 5]], 'white', .9); p.box(2, 8, 4, 4, 'wood'); } }, bullet: { size: [12, 12], draw(p) { p.ball(0, 0, 12, 12, 'yellow'); p.ball(3, 3, 6, 6, 'white'); p.dots([[9, 9]], 'orange', .5); } } } },\n  fire(G, x, y) { G.shot({ x, y, %s, damage: 4, art: 'bullet' }); },\n});", numbers)
		r := tryPiece(ctx, p, "weapon-saltshaker", js, gamePieces{}, 0)
		if r.err != nil {
			t.Fatal(r.err)
		}
		for _, f := range r.faults {
			if !strings.HasPrefix(f.key, "plain") {
				faults = append(faults, f.key+": "+f.text)
			}
		}
		return faults
	}
	for _, x := range []struct{ numbers, says string }{
		{"vx: 280, vy: -200, gravity: 500", ""}, // in the picture, near its right edge
		{"vx: 220, vy: -210, gravity: 500", ""},
		{"vx: 180, vy: -200, gravity: 500", ""},
		{"vx: 160, vy: -220, gravity: 480", ""}, // what the next one is told
		{"vx: 380, vy: -220, gravity: 480", "points ahead, beyond the right edge of the picture: it flies over all of them. Let it come down 100 to 200 points ahead: with this vy and this gravity that's a vx of about 160."},
		{"vx: 40, vy: -200, gravity: 500", "It never hits a monster: it comes down about 35 points ahead, before anybody is there. Let it come down 100 to 200 points ahead"},
	} {
		t.Run(x.numbers, func(t *testing.T) {
			t.Parallel()
			switch got := thrown(t, x.numbers); {
			case x.says == "" && len(got) > 0:
				t.Errorf("it hits, and still: %q", got)
			case x.says != "" && (len(got) != 1 || !strings.HasPrefix(got[0], "harmless: ") || !strings.Contains(got[0], x.says)):
				t.Errorf("%q", got)
			}
		})
	}
	// what the words tell a weapon's maker is what hits
	if s := p.brief("weapon-saltshaker", 1); !strings.Contains(s, "comes down 100 to 200 points ahead: vx about 180, vy about -200, gravity about 500") || !strings.Contains(s, "130 to 220 for what is thrown in an arc") {
		t.Errorf("the words: %s", s)
	}
}

// A piece that fills the memory in a loop without an end is stopped long before that hurts, is a fault with its line, and is
// never one that "works": on Dec 29 2026 four hidden Chromes had 24 GB of such a one, and the game got it all the same.
func TestAPieceThatFillsTheMemory(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	p := standGame(t, gameWant{worlds: exactly(2), monsters: exactly(3), weapons: exactly(1), pickups: exactly(2), bosses: "last"}, nil)
	g := &gameWork{plan: p, made: map[string][]*gameMade{}, dir: t.TempDir()}
	stop, most := make(chan bool), make(chan int64)
	go func() { // what all of them hold together
		n := int64(0)
		for {
			select {
			case <-stop:
				most <- n
				return
			case <-time.After(20 * time.Millisecond):
			}
			all := int64(0)
			gameHolders.Lock()
			for h := range gameHolders.list {
				all += h.now.Load()
			}
			gameHolders.Unlock()
			n = max(n, all)
		}
	}()
	for _, x := range [][2]string{{"world-alba-place-a", "fills"}, {"monster-alba-beast-a", "fills"}, {"monster-alba-beast-b", "fills in blocks"}} {
		kind, id := gamePieceOf(x[0])
		js := standCode(kind, id, p.brief(x[0], 1), x[1])
		at := time.Now()
		m := g.tried(t.Context(), gameJob{x[0], 1}, js, 0)
		t.Logf("%s, %s: %v in %.1f s: %s", x[0], x[1], faultKeys(m.faults), time.Since(at).Seconds(), faultLines(m.faults, 3))
		if usable(m.gameTried) || !slices.Contains(faultKeys(m.faults), "hangs") || time.Since(at) > 40*time.Second {
			t.Errorf("%s, %s: usable %v, %v after %v", x[0], x[1], usable(m.gameTried), faultKeys(m.faults), time.Since(at))
		}
		if !strings.Contains(faultLines(m.faults, 3), "fills the memory") || m.faults[len(m.faults)-1].line == 0 {
			t.Errorf("its maker isn't told what's wrong, and where: %s", faultLines(m.faults, 3))
		}
	}
	close(stop)
	if n := <-most; n > 2500<<20 {
		t.Errorf("a hidden Chrome had up to %s", humanBytes(n))
	} else {
		t.Logf("up to %s", humanBytes(n))
	}
	// where nobody can measure it Chrome gives the page up, which is heard at once
	gameHeld = func(int) int64 { return 0 }
	at, x := time.Now(), gameJob{"world-alba-place-a", 2}
	m := g.tried(t.Context(), x, standCode("world", "alba-place-a", p.brief(x.key, 1), "fills"), 0)
	gameHeld = gameHolds
	if t.Logf("unmeasured: %v in %.1f s: %s", faultKeys(m.faults), time.Since(at).Seconds(), faultLines(m.faults, 3)); usable(m.gameTried) || !strings.Contains(faultLines(m.faults, 3), "It fills the memory: Something grows") || time.Since(at) > gameTryTime {
		t.Errorf("unmeasured: %v after %v", faultKeys(m.faults), time.Since(at))
	}
	// and a good one after it is still a good one
	if m := (&gameWork{plan: p, made: map[string][]*gameMade{}, dir: t.TempDir()}).tried(t.Context(), gameJob{"hero", 1}, standCode("hero", "", p.brief("hero", 1), ""), 0); !usable(m.gameTried) || len(m.faults) > 0 {
		t.Errorf("a good one after it: %v", faultKeys(m.faults))
	}
}
