package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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
