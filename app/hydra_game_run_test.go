package main

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// A small game from one sentence, by stand-ins: a plan with faults mended by its parts, a piece sent back with its line, a
// first version while the others are made, the whole one after it, the reply.
func TestHydraMakesAPixelGame(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a := gameApp(t)
	stand := &gameStand{wrong: func(key string, n int) string {
		switch {
		case key == "plan" && n == 1:
			return "faults"
		case key == "monster-alba-beast-c" && n == 1:
			return "breaks"
		case key == "monster-alba-beast-b" && n <= 2:
			return "sleeps"
		}
		return ""
	}}
	s, r := gameAsksFor(t, a, stand, "", chatReq{Message: "A pixel game with three worlds, five monsters and two weapons, please."}, nil)
	m := s.Messages[1]
	t.Logf("%s\n%+v", m.Content, r.Phases)
	if r.State != "done" || r.Title != "Alba Run" || r.Made < 1 || len(m.Pages) != 1 || m.Pages[0] != "index.html" {
		t.Fatalf("the run: %s %q, brought %d times, pages %v, %s", r.State, r.Title, r.Made, m.Pages, r.Says)
	}
	for _, want := range []string{"**Alba Run** is a pixel art game", "3 worlds (Alba Place A, Alba Place B and Alba Place C)", "5 monsters", "2 weapons", "1 boss (Alba Giant A)", "Space jumps", "got to the end", "`pieces/monster-alba-beast-a.js` is Alba Beast A"} {
		if !strings.Contains(m.Content, want) {
			t.Errorf("the reply doesn't say %q:\n%s", want, m.Content)
		}
	}
	// what was asked: a plan's faulty parts alone, a piece with its line
	plans := stand.of("plan")
	if n := len(plans); n < 4 {
		t.Errorf("%d answers for the plans", n)
	}
	if !slices.ContainsFunc(plans, func(x gameAsked) bool {
		return strings.Contains(x.q.Words, `only these parts of the plan, each of them whole again: "worlds", "monsters"`)
	}) {
		t.Error("the faulty parts of a plan weren't asked for again by themselves")
	}
	if b := stand.of("monster-alba-beast-c"); len(b) < 2 || !strings.Contains(b[1].q.Words, "It breaks in move(): Cannot read properties of undefined") || !strings.Contains(b[1].q.Words, "(line ") || b[1].q.Chat == "" {
		t.Errorf("the broken monster didn't go back with its line: %+v", b)
	}
	if b := stand.of("monster-alba-beast-b"); len(b) < 3 || !strings.Contains(b[1].q.Words, "What is not so: G.shoot was never called in the ") || strings.Contains(b[1].q.Words, "Still so") || !strings.Contains(b[2].q.Words, "- Still so, what was changed didn't help: It should be one whose attack") {
		t.Errorf("the monster that never shoots wasn't told: %+v", b)
	}
	// its folder: everything to go on with, and no robot
	files := []string{}
	_ = filepath.WalkDir(r.Folder, func(p string, d os.DirEntry, _ error) error {
		if !d.IsDir() {
			rel, _ := filepath.Rel(r.Folder, p)
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	for _, want := range []string{"index.html", "plan.js", "tune.js", "frame.js", "pixel.js", "pieces/hero.js", "pieces/world-alba-place-c.js", "pieces/monster-alba-beast-e.js", "pieces/weapon-alba-tool-b.js", "pieces/boss-alba-giant-a.js", "pieces/music-boss.js", "pieces/effects.js"} {
		if !slices.Contains(files, want) {
			t.Errorf("%s isn't in the folder: %v", want, files)
		}
	}
	if slices.ContainsFunc(files, func(f string) bool { return strings.Contains(f, "robot") || strings.Contains(f, "try") }) {
		t.Errorf("what tries it is in the finished game: %v", files)
	}
	if left, _ := filepath.Glob(filepath.Join(os.TempDir(), "chimera-game-*")); len(left) > 0 {
		t.Logf("left in the temporary folder (another test's, or this one's): %v", left)
	}
}

// smallGame is a finished small game in a new chat. Nobody has played it: that's quicker.
func smallGame(t *testing.T, a *App) (chat, folder string) {
	t.Helper()
	chrome := os.Getenv("CHIMERA_CHROME")
	os.Setenv("CHIMERA_CHROME", filepath.Join(t.TempDir(), "none"))
	defer os.Setenv("CHIMERA_CHROME", chrome)
	s, r := gameAsksFor(t, a, &gameStand{}, "", chatReq{Message: "A pixel game with two worlds, three monsters and one weapon."}, nil)
	if r.State != "done" || r.Folder == "" || r.Made == 0 {
		t.Fatalf("there's no game: %+v", r)
	}
	return s.ID, r.Folder
}

func readAll(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, _ error) error {
		if !d.IsDir() {
			b, _ := os.ReadFile(p)
			rel, _ := filepath.Rel(dir, p)
			out[filepath.ToSlash(rel)] = string(b)
		}
		return nil
	})
	return out
}

// More for the game that's there: it goes on from the folder as it is then, with what somebody changed by hand, makes only
// what's added, and the old pieces stay as they are, byte for byte.
func TestHydraPutsMoreIntoAGame(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a := gameApp(t)
	chat, dir := smallGame(t, a)
	// somebody has given the hero a green coat, a monster another name, and the page another color
	change := func(name, from, to string) {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !strings.Contains(string(b), from) {
			t.Fatalf("%s doesn't have %q: %v", name, from, err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Replace(string(b), from, to, 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	change("pieces/hero.js", "#e8d8a0", "#40c060")
	change("plan.js", `"name": "Alba Beast A",`, `name: 'Bert, the "first"', // mine`)
	change("index.html", "background: #07080d", "background: #102030")
	change("tune.js", `"hearts": 3`, "hearts: 5 /* I need them */")
	change("plan.js", "A made-up line on how it goes.", "My own words.")
	before := readAll(t, dir)

	stand := &gameStand{}
	s, r := gameAsksFor(t, a, stand, chat, chatReq{Message: "I like it! Two more worlds, a boss at the end of every world, and a shop."}, nil)
	m := s.Messages[len(s.Messages)-1]
	t.Log(m.Content)
	if r.State != "done" || r.Made < 1 || r.Folder != dir || len(m.Pages) != 1 || m.Pages[0] != "index.html" || r.Title != "Alba Run, more of it" {
		t.Fatalf("the run: %+v, pages %v", r, m.Pages)
	}
	for _, want := range []string{"**Alba Run** has more in it now. And then it goes on.\n", "2 worlds (Brix Place A and Brix Place B)", "a shop between two worlds, The Den", "What was there is as it was", "Between two worlds the arrows and Space buy something"} {
		if !strings.Contains(m.Content, want) {
			t.Errorf("the reply doesn't say %q", want)
		}
	}
	after := readAll(t, dir)
	for name, was := range before {
		if strings.HasPrefix(name, "pieces/") && after[name] != was {
			t.Errorf("%s was changed", name)
		}
	}
	for name, want := range map[string]string{"plan.js": `"name": "Bert, the \"first\""`, "index.html": "background: #102030", "tune.js": `"hearts": 5`, "pieces/world-brix-place-b.js": "world(", "pieces/shop.js": "shop("} {
		if !strings.Contains(after[name], want) {
			t.Errorf("%s doesn't have %q", name, want)
		}
	}
	if n := strings.Count(after["index.html"], "hero.js"); n != 1 || !strings.Contains(after["index.html"], "pieces/world-brix-place-b.js") {
		t.Errorf("the page: hero.js %d times", n)
	}
	for _, x := range stand.asked {
		if strings.Contains(x.key, "alba") || x.key == "hero" || x.key == "effects" {
			t.Errorf("an old piece was made again: %s", x.key)
		}
	}
	// it goes on from what was there: the director knew the game, and the first message
	if d := stand.of("plan")[0].q.Words; !strings.Contains(d, "Bert, the") || !strings.Contains(d, `Somebody asked for a game: "A pixel game with two worlds`) || !strings.Contains(d, "walks and touch") {
		t.Errorf("the director wasn't told what's there:\n%s", d)
	}
	g, err := readGame(dir)
	if err != nil {
		t.Fatal(err)
	}
	if g.plan.Story != "My own words." || !slices.Equal(g.plan.Later, []string{"And then it goes on"}) || r.Says != "2 more worlds, 5 more monsters, 3 more bosses and a shop" {
		t.Errorf("its story: %q, then %q; %q", g.plan.Story, g.plan.Later, r.Says)
	}
	worlds, _, _, bosses, wares := g.plan.counts(false)
	if worlds != 4 || !g.plan.deep() || bosses != 4 || wares < 6 || g.plan.Bosses[1].Name != "Alba Giant A" || len(g.tune.hard) != 4 {
		t.Errorf("%d worlds, %d bosses, %d things to buy, %v", worlds, bosses, wares, g.tune.hard)
	}
}

// noChrome has a test go without one: quicker, where nothing is played.
func noChrome(t *testing.T) {
	t.Helper()
	t.Setenv("CHIMERA_CHROME", filepath.Join(t.TempDir(), "none"))
}

// The message of Dec 29 2026 whose two worlds got one boss between them. A plan with less than was asked for goes back, with
// just that, and what comes of it has what was said of each world.
func TestEachNewWorldGetsWhatWasAskedFor(t *testing.T) {
	noChrome(t)
	a := gameApp(t)
	chat, dir := smallGame(t, a)
	stand := &gameStand{wrong: func(key string, n int) string {
		return map[bool]string{true: "one boss"}[key == "plan" && n == 1]
	}}
	s, r := gameAsksFor(t, a, stand, chat, chatReq{Message: "Add two more worlds after these, one deep under the ice and one high in the clouds, each with its own monsters and a boss at its end, and a shop between the worlds where I can buy things for what I collect."}, nil)
	g, err := readGame(dir)
	if err != nil {
		t.Fatal(err)
	}
	plans := stand.of("plan")
	if first := plans[0].q.Words; !strings.Contains(first, "two new worlds after the last one, five or six new monsters (at least two for each new world), two bosses (exactly one for each of your new worlds), what one collects, the shop") {
		t.Errorf("the order doesn't say what was asked for:\n%s", first)
	}
	i := slices.IndexFunc(plans, func(x gameAsked) bool { return strings.Contains(x.q.Words, "only these parts") })
	if i < 0 || !strings.Contains(plans[i].q.Words, `These worlds have no boss yet: Brix Place A. Each needs exactly one, whose "world" is its name.`) || !strings.Contains(plans[i].q.Words, `each of them whole again: "bosses".`) {
		t.Errorf("a plan with one boss for two worlds: %+v", plans)
	}
	if r.State != "done" || len(onlyNew(g.plan.allBosses())) != 0 || len(g.plan.allBosses()) != 3 || !strings.Contains(s.Messages[len(s.Messages)-1].Content, "2 bosses (Brix Giant A and Brix Giant B)") {
		t.Errorf("%s: %s\n%s", r.State, g.plan.inWords(), s.Messages[len(s.Messages)-1].Content)
	}
	for _, w := range g.plan.Worlds[2:] {
		if n := g.plan.livingIn(w.ID); n < 2 {
			t.Errorf("%s has %d monsters", w.Name, n)
		}
	}
	// a plan that never gets there: the reply says what's missing
	stand = &gameStand{wrong: func(key string, n int) string { return map[bool]string{true: "one boss"}[key == "plan"] }}
	s, _ = gameAsksFor(t, a, stand, chat, chatReq{Message: "Two more worlds, each with a boss"}, nil)
	if m := s.Messages[len(s.Messages)-1].Content; !strings.Contains(m, "No plan had all you asked for: one boss less than that. Write that you want more of them, and they're added.") {
		t.Errorf("it doesn't say what's missing:\n%s", m)
	}
}

// Two right plans are enough: whoever is still at the third isn't waited for. The block says meanwhile what's going on.
func TestTwoRightPlansAreEnough(t *testing.T) {
	noChrome(t)
	a := gameApp(t)
	var mu sync.Mutex
	lines, held := []string{}, false
	var l *hydraLead
	ready := make(chan bool)
	stand := &gameStand{}
	stand.before = func(ctx context.Context, on hydraLane, q hydraPrompt) error {
		<-ready
		if s, err := a.sessions.Get(l.run); err == nil {
			mu.Lock()
			if x := longRunOf(s).Says; !slices.Contains(lines, x) {
				lines = append(lines, x)
			}
			mu.Unlock()
		}
		if on.device == "c" && strings.HasPrefix(q.Title, "Plan ") {
			mu.Lock()
			held = true
			mu.Unlock()
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}
	lanes := gameLanes
	gameLanes = append(slices.Clone(gameLanes[:1]), gameLanes[2:]...) // three computers, one of them slow
	defer func() { gameLanes = lanes }()
	gameGraceLeast = time.Minute // so it's the second right one that ends it
	at := time.Now()
	_, r := gameAsksFor(t, a, stand, "", chatReq{Message: "A pixel game with two worlds, three monsters and one weapon."}, func(x *hydraLead) { l = x; close(ready) })
	if r.State != "done" || time.Since(at) > 40*time.Second || !held {
		t.Errorf("%s after %v, the third was held up: %v", r.State, time.Since(at), held)
	}
	for _, want := range []string{"Three plans are being written, then the best one is taken", "Two plans are there and are compared"} {
		if !slices.Contains(lines, want) {
			t.Errorf("the block never said %q: %q", want, lines)
		}
	}
	// and one right plan waits for the others only for a while
	gameGraceLeast = 300 * time.Millisecond
	stand = &gameStand{before: func(ctx context.Context, on hydraLane, q hydraPrompt) error {
		if on.device != "a" && strings.HasPrefix(q.Title, "Plan ") {
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}}
	at = time.Now()
	if _, r = gameAsksFor(t, a, stand, "", chatReq{Message: "A pixel game with two worlds, three monsters and one weapon."}, nil); r.State != "done" || time.Since(at) > 40*time.Second || slices.ContainsFunc(stand.asked, func(x gameAsked) bool { return x.key == "vote" }) {
		t.Errorf("%s after %v", r.State, time.Since(at))
	}
}

// A message in a language no program here reads: those who are asked for the names say the numbers in it too, and only what
// both say counts.
func TestNumbersAProgramCannotRead(t *testing.T) {
	noChrome(t)
	a := gameApp(t)
	stand := &gameStand{counts: `{"worlds": 3, "monsters": 7, "weapons": 2, "bosses": 0, "in each world": {"bosses": 1}}`}
	_, r := gameAsksFor(t, a, stand, "", chatReq{Message: "Gra pixel art: trzy światy, siedem potworów, dwie bronie i boss w każdym świecie"}, nil)
	g, err := readGame(r.Folder)
	if err != nil {
		t.Fatal(err)
	}
	if worlds, monsters, weapons, bosses, _ := g.plan.counts(false); worlds != 3 || monsters != 7 || weapons != 2 || bosses != 3 {
		t.Errorf("%s", g.plan.inWords())
	}
	x := readAsks("Gra pixel art: trzy światy", false)
	if !x.open || x.heard([]gameAsks{{n: map[string]int{"worlds": 3}}, {n: map[string]int{"worlds": 4}}}) || !x.heard([]gameAsks{{n: map[string]int{"worlds": 3}}, {n: map[string]int{"worlds": 3}}}) || x.n["worlds"] != 3 {
		t.Errorf("%+v", x)
	}
	for message, open := range map[string]bool{"A big pixel art game with lots of monsters": false, "Ein Pixel-Spiel mit 3 Welten": false, "a 16-bit game in 2D, 60 fps, 4 worlds": false, "a pixel game, and 12 of the round ones": true, "ピクセルアートのゲームを作って。世界は4つ、敵は10体、最後にボス": true} {
		if got := readAsks(message, false); got.open != open {
			t.Errorf("%q: %v, %s", message, got.open, got.inWords())
		}
	}
}

// Stop ends it within seconds. What was finished after the first version goes in, and the reply says what's in it and what isn't.
func TestHydraStopsAPixelGame(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a := gameApp(t)
	// the last monster never comes, so a first version is there and the others wait
	stand := &gameStand{before: func(ctx context.Context, _ hydraLane, q hydraPrompt) error {
		if strings.Contains(q.Title, "Alba Beast F") {
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}}
	var took time.Duration
	s, r := gameAsksFor(t, a, stand, "", chatReq{Message: "A pixel game with two worlds, six monsters and one weapon."}, func(l *hydraLead) {
		for end := time.Now().Add(60 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			now, _ := a.sessions.Get(l.run)
			if run := longRunOf(now); run.Made > 0 {
				break
			} else if time.Now().After(end) {
				t.Error("no first version came")
				break
			}
		}
		at := time.Now()
		if err := a.stopRun(l.run); err != nil {
			t.Error(err)
		}
		for a.hydraLeads(l.run) {
			time.Sleep(10 * time.Millisecond)
		}
		took = time.Since(at)
	})
	if took > 12*time.Second {
		t.Errorf("it took %v to stop", took)
	}
	if m := s.Messages[1].Content; r.Made != 2 || !strings.Contains(m, "5 monsters") || !strings.Contains(m, "1 boss (Alba Giant A). Planned and not there: The monster Alba Beast F.") || !strings.Contains(m, "**Tried out:** only shortly, since it was stopped") || strings.Contains(m, "played it from the beginning") {
		t.Errorf("what was finished isn't in it: %s", m)
	}
	if g, err := readGame(r.Folder); err != nil || len(g.plan.Monsters) != 5 || g.plan.Boss == nil || g.pieces["boss-alba-giant-a"].file == nil || g.tune.boss["alba-giant-a"].HP == 0 {
		t.Errorf("its folder: %+v, %v", g, err)
	}
	if m := s.Messages[1]; r.State != "stopped" || !strings.HasPrefix(m.Content, "It was stopped, so this is as far as it came. **Alba Run** is a pixel art game") || !strings.Contains(m.Content, "Planned and not there: ") || !isGame(r.Folder) {
		t.Errorf("%s, brought %d times: %s", r.State, r.Made, m.Content)
	}
	if n := len(gameGate); n != 0 {
		t.Errorf("%d hidden Chromes are still open", n)
	}
}

// Stopped before there's anything to play, it says so.
func TestHydraStopsAPixelGameBeforeItPlays(t *testing.T) {
	t.Setenv("CHIMERA_CHROME", filepath.Join(t.TempDir(), "none"))
	a := gameApp(t)
	begun := make(chan bool, 9)
	stand := &gameStand{before: func(ctx context.Context, _ hydraLane, q hydraPrompt) error {
		if strings.HasPrefix(q.Title, "The hero") {
			begun <- true
			<-ctx.Done()
		}
		return ctx.Err()
	}}
	s, r := gameAsksFor(t, a, stand, "", chatReq{Message: "A pixel game with two worlds, three monsters and one weapon."}, func(l *hydraLead) {
		<-begun
		if err := a.stopRun(l.run); err != nil {
			t.Error(err)
		}
	})
	if r.State != "stopped" || r.Made != 0 || r.Says != "It was stopped before anything could be played" || s.Messages[1].Content != "" {
		t.Errorf("%+v: %q", r, s.Messages[1].Content)
	}
}

// Without a Chrome nothing can be tried: the game is made all the same, and the reply says that nobody has checked it.
func TestAPixelGameWithoutAChrome(t *testing.T) {
	t.Setenv("CHIMERA_CHROME", filepath.Join(t.TempDir(), "none"))
	a := gameApp(t)
	stand := &gameStand{wrong: func(key string, n int) string {
		return map[string]string{"monster-alba-beast-a 1": "cut off", "monster-alba-beast-b 1": "page"}[fmt.Sprint(key, " ", n)]
	}}
	s, r := gameAsksFor(t, a, stand, "", chatReq{Message: "A pixel game with two worlds, three monsters and one weapon."}, nil)
	m := s.Messages[1]
	if r.State != "done" || len(m.Pages) != 1 || !strings.Contains(m.Content, "**Not tried out:** there's no Chrome on this computer") || strings.Contains(m.Content, "played it from the beginning") {
		t.Errorf("%s, %v: %s", r.State, m.Pages, m.Content)
	}
	for _, k := range []string{"monster-alba-beast-a", "monster-alba-beast-b"} { // what can be seen without trying goes back all the same
		if n := len(stand.of(k)); n != 2 {
			t.Errorf("%s was asked for %d times", k, n)
		}
	}
	g, err := readGame(r.Folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.tune.hard) != 2 || g.tune.hard[0] >= 1 || len(g.plan.Monsters) != 3 {
		t.Errorf("%v, %d monsters", g.tune.hard, len(g.plan.Monsters))
	}
}

// A computer that leaves in the middle costs only its piece: another one makes it.
func TestAComputerLeavesAPixelGame(t *testing.T) {
	t.Setenv("CHIMERA_CHROME", filepath.Join(t.TempDir(), "none"))
	a := gameApp(t)
	var mu sync.Mutex
	left := map[string]bool{}
	stand := &gameStand{before: func(_ context.Context, on hydraLane, q hydraPrompt) error {
		mu.Lock()
		defer mu.Unlock()
		if on.device == "b" && q.Phase == "pieces" && !left[q.Title] {
			left[q.Title] = true
			return errHydraAway
		}
		return nil
	}}
	_, r := gameAsksFor(t, a, stand, "", chatReq{Message: "A pixel game with two worlds, four monsters and one weapon."}, nil)
	if r.State != "done" || len(left) == 0 {
		t.Fatalf("%+v, left %v", r, left)
	}
	g, err := readGame(r.Folder)
	if err != nil {
		t.Fatal(err)
	}
	if worlds, monsters, weapons, _, _ := g.plan.counts(false); worlds != 2 || monsters != 4 || weapons != 1 {
		t.Errorf("%d worlds, %d monsters, %d weapons", worlds, monsters, weapons)
	}
}

// What breaks only in the joined game is left out of the version, goes back with its line, and is in the next one.
func TestAPieceThatBreaksInTheJoinedGame(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a := gameApp(t)
	stand := &gameStand{wrong: func(key string, n int) string {
		switch key { // once a run is half a minute old: nobody sees that when it's tried alone
		case "monster-alba-beast-c":
			return "breaks late"
		case "monster-alba-beast-b":
			return "fills late"
		}
		return ""
	}}
	var once sync.Once
	var run string
	stand.before = func(_ context.Context, _ hydraLane, q hydraPrompt) error {
		if strings.HasPrefix(q.Title, "Mending: ") {
			once.Do(func() {
				stand.mu.Lock()
				stand.wrong = nil
				stand.mu.Unlock()
				if s, err := a.sessions.Get(run); err == nil { // the version that's in the chat until then
					for name, b := range readAll(t, longRunOf(s).Folder) {
						if strings.Contains(b, "while (k <= m.t)") || strings.Contains(b, "m.legs") {
							t.Errorf("%s is in the chat as it was", name)
						}
					}
				}
			})
		}
		return nil
	}
	_, r := gameAsksFor(t, a, stand, "", chatReq{Message: "A pixel game with two worlds, four monsters and one weapon."}, func(l *hydraLead) { run = l.run })
	last := func(key string) string {
		x := stand.of(key)
		return x[len(x)-1].q.Words
	}
	if s := last("monster-alba-beast-c"); !strings.Contains(s, "In the joined game it breaks in move(): Cannot read properties of undefined") || !strings.Contains(s, "(line ") || !strings.Contains(s, "m.legs.move()") {
		t.Errorf("the one that breaks: %s", s)
	}
	if s := last("monster-alba-beast-b"); !strings.Contains(s, "In the joined game it breaks in a loop without an end: it takes more and more memory") || !strings.Contains(s, "while (k <= m.t)") {
		t.Errorf("the one that fills the memory: %s", s)
	}
	g, err := readGame(r.Folder)
	if err != nil {
		t.Fatal(err)
	}
	if r.State != "done" || len(g.plan.Monsters) != 4 || strings.Contains(string(g.pieces["monster-alba-beast-c"].file), "m.legs") {
		t.Errorf("%s, %d monsters", r.State, len(g.plan.Monsters))
	}
}

// More that doesn't work leaves the game as it was, and the reply says so.
func TestMoreThatDoesNotWorkLeavesTheGame(t *testing.T) {
	t.Setenv("CHIMERA_CHROME", filepath.Join(t.TempDir(), "none"))
	a := gameApp(t)
	chat, dir := smallGame(t, a)
	before := readAll(t, dir)
	stand := &gameStand{before: func(_ context.Context, _ hydraLane, q hydraPrompt) error {
		if q.Phase != "plan" {
			return errStandIn
		}
		return nil
	}}
	s, r := gameAsksFor(t, a, stand, chat, chatReq{Message: "One more world, please."}, nil)
	m := s.Messages[len(s.Messages)-1]
	if r.State != "done" || r.Made != 0 || len(m.Pages) != 0 || !strings.HasPrefix(m.Content, "The game stays as it was: ") {
		t.Errorf("%+v: %q", r, m.Content)
	}
	if after := readAll(t, dir); !maps.Equal(before, after) {
		t.Error("something in the folder was changed")
	}
	// a plan.js that can't be read is said, and nothing is begun
	if err := os.WriteFile(filepath.Join(dir, "plan.js"), []byte("window.PLAN = { title: "), 0o644); err != nil {
		t.Fatal(err)
	}
	stand = &gameStand{}
	s, r = gameAsksFor(t, a, stand, chat, chatReq{Message: "One more world, please."}, nil)
	if len(stand.asked) != 0 || r.State != "stopped" || !strings.Contains(r.Says, "its plan.js can't be read") {
		t.Errorf("%d asked, %+v: %q", len(stand.asked), r, s.Messages[len(s.Messages)-1].Content)
	}
}

// A chat that has got another folder since: all of the game goes there with what's new, and the old folder stays as it is.
func TestMoreForAGameWhoseChatHasAnotherFolder(t *testing.T) {
	t.Setenv("CHIMERA_CHROME", filepath.Join(t.TempDir(), "none"))
	a := gameApp(t)
	chat, dir := smallGame(t, a)
	before, other := readAll(t, dir), t.TempDir()
	if _, err := a.sessions.Edit(chat, func(s *Session) { s.setFolder(other) }); err != nil {
		t.Fatal(err)
	}
	s, r := gameAsksFor(t, a, &gameStand{}, chat, chatReq{Message: "One more world, please."}, nil)
	g, err := readGame(r.Folder)
	if err != nil {
		t.Fatal(err)
	}
	if real, _ := filepath.EvalSymlinks(other); !insideRoot(real, r.Folder) || len(g.plan.Worlds) != 3 || len(g.pieces) < 18 || len(s.Messages[3].Pages) != 1 {
		t.Errorf("in %s: %d worlds, %d pieces", r.Folder, len(g.plan.Worlds), len(g.pieces))
	}
	if !maps.Equal(before, readAll(t, dir)) {
		t.Error("the old folder was changed")
	}
	// and the next one goes on from the new place
	if _, r = gameAsksFor(t, a, &gameStand{}, chat, chatReq{Message: "Two more weapons."}, nil); r.State != "done" || len(r.Phases) != 4 {
		t.Errorf("%+v", r)
	}
	if g, _ = readGame(r.Folder); len(g.plan.Weapons) != 3 || len(g.plan.Worlds) != 3 {
		t.Errorf("%d weapons, %d worlds", len(g.plan.Weapons), len(g.plan.Worlds))
	}
}

// Keep improving makes what one sees most several times, and models that see pick from pairs of pictures.
func TestKeepImprovingPicksTheBetterPieces(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a := gameApp(t)
	// the stand-in's heroes are all the same, so their pictures are too when they stand in front of the same world
	var mu sync.Mutex
	alike, other := 0, 0
	stand := &gameStand{before: func(_ context.Context, _ hydraLane, q hydraPrompt) error {
		if q.Phase == "pick" && strings.HasPrefix(q.Title, "The hero") && len(q.Pics) == 2 {
			one, err1 := os.ReadFile(q.Pics[0])
			two, err2 := os.ReadFile(q.Pics[1])
			mu.Lock()
			defer mu.Unlock()
			if err1 == nil && err2 == nil && len(one) > 0 && bytes.Equal(one, two) {
				alike++
			} else {
				other++
			}
		}
		return nil
	}}
	s, r := gameAsksFor(t, a, stand, "", chatReq{Message: "A pixel game with two worlds, three monsters and one weapon.", Better: true}, nil)
	if alike < 6 || other > 0 {
		t.Errorf("of the pairs of heroes %d were in front of the same world and %d weren't", alike, other)
	}
	if r.State != "done" || r.phase("pick") == nil || r.phase("pick").Ended == nil || len(s.Messages[1].Pages) != 1 {
		t.Fatalf("%+v", r)
	}
	for key, times := range map[string]int{"hero": 3, "world-alba-place-a": 3, "boss-alba-giant-a": 3, "monster-alba-beast-b": 2, "weapon-alba-tool-a": 1, "effects": 1} {
		if n := len(stand.of(key)); n < times || n > times+2 { // (a quick computer may do over what a slow one is at)
			t.Errorf("%s was made %d times, not %d", key, n, times)
		}
	}
	looks := 0
	for _, x := range stand.of("vote") {
		if x.q.Phase != "pick" {
			continue
		}
		looks++
		if len(x.q.Pics) != 2 || filepath.Base(x.q.Pics[0]) != "number-1.jpg" || filepath.Base(x.q.Pics[1]) != "number-2.jpg" || !x.on.sees {
			t.Errorf("a pick with %v on %s", x.q.Pics, x.on.name)
		}
	}
	if looks < 2*(3+3+3+3+3) { // three pairs each of the hero, two worlds and the boss, one of each monster, both ways round
		t.Errorf("only %d looks", looks)
	}
}

// A piece somebody broke by hand is theirs: it doesn't keep new ones out, it's left as it is, and the reply says where it
// breaks. A game that doesn't even begin gets nothing added.
func TestMoreForAGameWithABrokenPiece(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a := gameApp(t)
	chat, dir := smallGame(t, a)
	at := filepath.Join(dir, "pieces", "monster-alba-beast-b.js")
	was, err := os.ReadFile(at)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, []byte(strings.Replace(string(was), "m.wait -= dt;", "m.wait -= dt; m.wings.flap();", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	broken := readAll(t, dir)["pieces/monster-alba-beast-b.js"]
	s, r := gameAsksFor(t, a, &gameStand{}, chat, chatReq{Message: "Two more monsters."}, nil)
	m := s.Messages[len(s.Messages)-1]
	if r.State != "done" || r.Made == 0 || !strings.Contains(m.Content, "2 monsters") || !strings.Contains(m.Content, "Something that was there before breaks, and was left as it is: `pieces/monster-alba-beast-b.js`, line ") {
		t.Errorf("%+v: %s", r, m.Content)
	}
	if readAll(t, dir)["pieces/monster-alba-beast-b.js"] != broken {
		t.Error("the broken one was changed")
	}
	if err := os.WriteFile(filepath.Join(dir, "frame.js"), []byte("// mine\nthrow new Error('no');"), 0o644); err != nil {
		t.Fatal(err)
	}
	stand := &gameStand{}
	if _, r = gameAsksFor(t, a, stand, chat, chatReq{Message: "Two more monsters."}, nil); len(stand.asked) != 0 || !strings.HasPrefix(r.Says, "The game doesn't begin as it is now: Uncaught Error: no (`frame.js`, line 2") || r.Made != 0 {
		t.Errorf("%d asked, %+v", len(stand.asked), r)
	}
}

// What somebody changes in a piece while the run still goes on isn't written over by the next version.
func TestAHandInTheGameWhileItIsMade(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a := gameApp(t)
	go_ := make(chan bool)
	stand := &gameStand{before: func(ctx context.Context, _ hydraLane, q hydraPrompt) error {
		if strings.Contains(q.Title, "The boss") { // it waits until somebody has changed the hero
			select {
			case <-go_:
			case <-ctx.Done():
			}
		}
		return ctx.Err()
	}}
	_, r := gameAsksFor(t, a, stand, "", chatReq{Message: "A pixel game with two worlds, three monsters and one weapon."}, func(l *hydraLead) {
		defer close(go_)
		for end := time.Now().Add(60 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			now, _ := a.sessions.Get(l.run)
			if run := longRunOf(now); run.Made > 0 {
				at := filepath.Join(run.Folder, "pieces", "hero.js")
				b, err := os.ReadFile(at)
				if err == nil {
					err = os.WriteFile(at, []byte(strings.Replace(string(b), "#e8d8a0", "#40c060", 1)), 0o644)
				}
				if err != nil {
					t.Error(err)
				}
				return
			}
		}
		t.Error("no first version came")
	})
	files := readAll(t, r.Folder)
	if r.State != "done" || r.Made < 2 || !strings.Contains(files["pieces/hero.js"], "#40c060") || files["pieces/boss-alba-giant-a.js"] == "" {
		t.Errorf("brought %d times, the hero is as it was made", r.Made)
	}
}

// The first games lay in one folder without another in it: what's new goes beside the old pieces there, and an old kit
// nobody has changed gets the newest one.
func TestMoreForAGameThatLiesFlat(t *testing.T) {
	t.Setenv("CHIMERA_CHROME", filepath.Join(t.TempDir(), "none"))
	a := gameApp(t)
	chat, dir := smallGame(t, a)
	files, err := filepath.Glob(filepath.Join(dir, "pieces", "*.js"))
	if err != nil || len(files) < 10 {
		t.Fatal(files, err)
	}
	for _, f := range files {
		if err := os.Rename(f, filepath.Join(dir, filepath.Base(f))); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(dir, "pieces")); err != nil {
		t.Fatal(err)
	}
	page, _ := os.ReadFile(filepath.Join(dir, "index.html"))
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(strings.ReplaceAll(string(page), `"pieces/`, `"`)), 0o644); err != nil {
		t.Fatal(err)
	}
	was := gameKits["frame.js"]
	defer func() { gameKits["frame.js"] = was }()
	gameKits["frame.js"] = append(slices.Clone(was), gameSum([]byte("// an old one")))
	if err := os.WriteFile(filepath.Join(dir, "frame.js"), []byte("// an old one"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := readAll(t, dir)
	_, r := gameAsksFor(t, a, &gameStand{}, chat, chatReq{Message: "One more monster and another weapon."}, nil)
	after := readAll(t, dir)
	g, err := readGame(dir)
	if err != nil {
		t.Fatal(err)
	}
	if r.State != "done" || len(g.plan.Monsters) != 4 || len(g.plan.Weapons) != 2 || g.in != "" || after["frame.js"] != gameFile("frame.js") {
		t.Errorf("%+v: %d monsters, %d weapons, in %q", r, len(g.plan.Monsters), len(g.plan.Weapons), g.in)
	}
	fresh := 0
	for name, b := range after {
		if strings.HasPrefix(name, gameBefore+"/") { // the copies of what was there
			continue
		}
		if strings.Contains(name, "/") {
			t.Errorf("%s isn't beside the others", name)
		}
		switch was, there := before[name]; {
		case !there:
			fresh++
			if !strings.Contains(after["index.html"], `<script src="`+name+`"></script>`) {
				t.Errorf("the page doesn't load %s", name)
			}
		case was != b && !slices.Contains([]string{"frame.js", "plan.js", "tune.js", "index.html"}, name):
			t.Errorf("%s was changed", name)
		}
	}
	if fresh != 2 {
		t.Errorf("%d new files", fresh)
	}
}

// From the message to the game as the app does it: the question how it's done, the steps' chats, the block, the later
// message in the same chat.
func TestAMessageBecomesAPixelGame(t *testing.T) {
	t.Setenv("CHIMERA_CHROME", filepath.Join(t.TempDir(), "none"))
	a, o := switchApp(t)
	stand := &gameStand{}
	o.answers = func(said string) string {
		stand.mu.Lock()
		defer stand.mu.Unlock()
		_, reply := stand.answer(said, said, 1)
		return reply
	}
	looked := func() (n int) { // how often a model was asked how it's done, since the last o.next
		asked, _, _ := o.got()
		for _, x := range asked {
			if strings.Contains(lastOf(x), "Several computers stand ready") {
				n++
			}
		}
		return n
	}
	// one that counts them is known by a program
	gen := hydraSends(t, a, chatReq{Message: "Make me a pixel art game with two worlds, three monsters and one weapon."})
	s, r := gameDone(t, a, gen.sessionID)
	if n := looked(); n > 0 {
		t.Errorf("somebody was asked %d times", n)
	}
	if r == nil || r.Kind != "hydra-game" || r.State != "done" || r.Title != "Alba Run" || len(s.Messages) != 2 || len(s.Messages[1].Pages) != 1 || !strings.HasPrefix(s.Messages[1].Content, "**Alba Run** is a pixel art game") {
		t.Fatalf("%+v: %+v", r, s.Messages)
	}
	if real, _ := filepath.EvalSymlinks(s.Folder); !insideRoot(real, r.Folder) || !isGame(r.Folder) {
		t.Errorf("the game is in %s, the chat's folder is %s", r.Folder, s.Folder)
	}
	for _, st := range r.Steps {
		x, err := a.sessions.Get(st.Chat)
		if st.Phase == "plan" && st.Status == "stopped" && st.Says == "" { // two others were right before it
			continue
		}
		if err != nil || len(x.Messages) < 2 || st.Status != "done" || st.Says == "" {
			t.Errorf("a step: %+v (%v)", st, err)
		}
	}
	if hydraMoreGameWay(a, a.sessions.New()) != nil {
		t.Error("a chat without a game could have more of it")
	}
	// The later message in the chat goes on with that game.
	o.next(toolsSay(`{"way": "more", "why": "The game gets two weapons more."}`))
	hydraSends(t, a, chatReq{SessionID: s.ID, Message: "Two more weapons, please."})
	s, now := gameDone(t, a, s.ID)
	if now == nil || now.Kind != "hydra-more" || now.State != "done" || now.Folder != r.Folder || len(s.Messages) != 4 || !strings.Contains(s.Messages[3].Content, "**What's new:** 2 weapons (") {
		t.Fatalf("%+v: %+v", now, s.Messages)
	}
	if g, err := readGame(r.Folder); err != nil || len(g.plan.Weapons) != 3 {
		t.Errorf("%v: %d weapons", err, len(g.plan.Weapons))
	}
	// a clear change to what's in it is known as well, and is made in the game
	stand.mu.Lock()
	stand.wish = []string{`{"parts": [{"key": "monster-alba-beast-a", "different": "It is blue."}]}`}
	stand.mu.Unlock()
	o.next()
	was := readAll(t, r.Folder)
	hydraSends(t, a, chatReq{SessionID: s.ID, Message: "Make Alba Beast A blue"})
	s, now = gameDone(t, a, s.ID)
	if n := looked(); now == nil || now.Kind != "hydra-change" || now.State != "done" || n > 0 || !strings.Contains(gameReply(s), "- The monster Alba Beast A: it is blue.") {
		t.Fatalf("asked %d times: %+v: %s", n, now, gameReply(s))
	}
	for name, b := range readAll(t, r.Folder) {
		if changed := was[name] != b; strings.HasPrefix(name, "pieces/") && changed != (name == "pieces/monster-alba-beast-a.js") {
			t.Errorf("%s: changed %v", name, changed)
		}
	}
	// A question about it goes to one computer, whose model can't open the game's files: that's said once in the chat, when
	// Hydra has decided, and with Hydra on nobody is told to switch it on.
	for _, m := range s.Messages {
		if strings.Contains(m.Note, gameShut) {
			t.Errorf("said of a message that all computers did: %q", m.Note)
		}
	}
	// The model is told what's in the game instead, once, and again when something about it has changed.
	for i, message := range []string{"Which boss has the most health?", "And why is that?", "And now?"} {
		if i == 2 {
			byHand(t, r.Folder, "tune.js", `"boss": {"alba-giant-a":{"hp":`, `"boss": {"alba-giant-a":{"hp":7`)
		}
		o.next(toolsSay(`{"way": "one", "why": "It's a question."}`), toolsSay("Alba Giant A."))
		hydraSends(t, a, chatReq{SessionID: s.ID, Message: message})
		if s, _ = a.sessions.Get(s.ID); strings.Contains(s.Messages[len(s.Messages)-1].Note, gameShut) != (i == 0) || strings.Contains(s.Messages[len(s.Messages)-1].Note, "switch on Hydra") {
			t.Errorf("%q has the note %q", message, s.Messages[len(s.Messages)-1].Note)
		}
		asked, _, _ := o.got()
		sent := fmt.Sprint(asked[len(asked)-1])
		if line := s.Messages[len(s.Messages)-2].GameLine; (line != "") != (i != 1) || strings.Count(sent, "[Chimera: this chat has a pixel game") != 1+i/2 || !strings.Contains(sent, "- Alba Giant A, at the end of Alba Place B: health ") || !strings.Contains(sent, "- Alba Beast A: health 2.") {
			t.Errorf("%q went with %q, and the model got %s", message, line, sent)
		}
	}
	for i := range s.Messages {
		if s.Messages[i].LongRun != nil && s.Messages[i-1].GameLine != "" {
			t.Errorf("a message that all computers did keeps it: %q", s.Messages[i-1].Content)
		}
	}
	// and of any other a model says it
	o.next(toolsSay(`{"way": "game", "why": "It's a big pixel game."}`), toolsSay("Action."))
	gen = hydraSends(t, a, chatReq{Message: "Make me a pixel art game with a few worlds and one weapon."})
	if _, r = gameDone(t, a, gen.sessionID); r == nil || r.Kind != "hydra-game" || r.State != "done" || looked() != 1 {
		t.Errorf("asked %d times: %+v", looked(), r)
	}
}

// A new version takes the place of the one before only when it's as good.
func TestAVersionThatIsWorseStaysOut(t *testing.T) {
	good, hard, hopeless := &gamePlayed{of: 24, won: 22, past: []float64{.9, .8}}, &gamePlayed{of: 24, won: 9, past: []float64{.9, .4}}, &gamePlayed{of: 24, past: []float64{.9, .1}}
	three, two := gamePieces{"a": {}, "b": {}, "c": {}}, gamePieces{"a": {}, "b": {}}
	for _, x := range []struct {
		what         string
		old          bool
		shown        *gameVersion
		now          *gameVersion
		faults       []string
		stays, beats bool
	}{
		{what: "the first of a new game, hard as it is", now: &gameVersion{played: hard, pieces: two}},
		{what: "a page with a fault", now: &gameVersion{played: good, pieces: two}, faults: []string{"it shows nothing"}, stays: true},
		{what: "nobody could play the first", now: &gameVersion{pieces: two}},
		{what: "no Chrome starts any more for the second", shown: &gameVersion{played: good, pieces: two}, now: &gameVersion{pieces: three}},
		{what: "no Chrome starts for what was added to a game", old: true, now: &gameVersion{pieces: three}},
		{what: "a game that's there gets a world nobody gets through", old: true, now: &gameVersion{played: hard, pieces: three}, stays: true},
		{what: "a game that's there gets a good world", old: true, now: &gameVersion{played: good, pieces: three}},
		{what: "a second one nobody gets through", shown: &gameVersion{played: good, pieces: two}, now: &gameVersion{played: hopeless, pieces: three}, stays: true},
		{what: "a second one with less in it", shown: &gameVersion{played: good, pieces: three}, now: &gameVersion{played: good, pieces: two}, stays: true},
		{what: "a second one with more in it", shown: &gameVersion{played: good, pieces: two}, now: &gameVersion{played: good, pieces: three}},
	} {
		g := &gameWork{shown: x.shown}
		if x.old {
			g.old = &gameLaid{}
		}
		if why := g.worse(x.now, x.faults); (why != "") != x.stays {
			t.Errorf("%s: %q", x.what, why)
		}
	}
}

// What a model wrote is tried on an origin of its own, and reaches nothing but its folder: not the internet, and not what
// else runs on this computer.
func TestAPieceReachesNothingOutside(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	hits := make(chan string, 99)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits <- r.URL.Path
		w.Header().Set("Access-Control-Allow-Origin", "*")
	}))
	defer srv.Close()
	dir := t.TempDir()
	page := `<!doctype html><title>x</title><script>
const at = "` + srv.URL + `", till = (how) => new Promise((ok) => { how(ok); setTimeout(ok, 1500); }), tag = (name, src) => (ok) => { const e = document.createElement(name); e.onload = e.onerror = ok; e.src = src; document.documentElement.append(e); };
Promise.allSettled([fetch(at + "/fetch"), fetch("own.json").then((r) => r.json()).then((v) => { window.own = v.ok; }), till(tag("img", at + "/image")), till(tag("script", at + "/script")), till(tag("iframe", at + "/frame")),
  till((ok) => { const s = new WebSocket(at.replace("http", "ws") + "/socket"); s.onerror = s.onopen = ok; }), till(tag("img", "https://cdn.jsdelivr.net/npm/three/package.json"))]).then(() => { window.done = true; });
</script>`
	if err := writeGameFiles(dir, map[string][]byte{"index.html": []byte(page), "own.json": []byte(`{"ok": true}`)}); err != nil {
		t.Fatal(err)
	}
	tab, err := gameTabIn(t.Context(), dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer tab.close()
	if err := tab.open("index.html", gameDesk); err != nil {
		t.Fatal(err)
	}
	var seen struct {
		Done, Own bool
		Origin    string
	}
	for end := time.Now().Add(20 * time.Second); !seen.Done && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if err := tab.ask("({ done: !!window.done, own: !!window.own, origin: self.origin })", 5*time.Second, &seen); err != nil {
			t.Fatal(err)
		}
	}
	if !seen.Done || !seen.Own || seen.Origin != "null" {
		t.Errorf("%+v", seen)
	}
	for {
		select {
		case at := <-hits:
			t.Errorf("it reached %s", at)
			continue
		default:
		}
		break
	}
}

// Where a message has several numbers for one kind a program can't say which counts, or whether they go together. The models
// are asked, and what they agree on is taken: "kill 20 monsters to reach the boss" had twenty kinds of monsters made.
func TestSeveralNumbersForOneKind(t *testing.T) {
	noChrome(t)
	for message, want := range map[string]int{
		"Pixel game. World 1: forest with 3 monsters. World 2: desert with 4 monsters. World 3: a castle with 5 monsters and a boss.": 12,
		"A pixel art game with 3 worlds, 5 monsters in the first, 6 in the second and 7 in the third.":                                18,
		"A pixel art game with 3 worlds, 6 small monsters, 3 big monsters and 2 bosses":                                               9,
		"A pixel art game with 3 worlds, 6 monsters and 1 boss. You need to kill 20 monsters to reach the boss.":                      6,
	} {
		stand := &gameStand{counts: fmt.Sprintf(`{"worlds": 0, "monsters": %d, "weapons": 0, "bosses": 0}`, want)}
		_, r := gameAsksFor(t, gameApp(t), stand, "", chatReq{Message: message}, nil)
		g, err := readGame(r.Folder)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(g.plan.Monsters); n != want {
			t.Errorf("%q: %d monsters", message, n)
		}
	}
	// nobody is asked where all of it goes together, and where the models don't agree the largest counts
	for message, asked := range map[string]bool{"three ice monsters and two fire monsters in two worlds": false, "3 worlds. 6 monsters. The 6 monsters are fish.": false, "3 worlds, 6 monsters and a boss. One boss is enough.": false, "3 worlds, 6 monsters, 9 monsters": true} {
		if a := readAsks(message, false); a.open != asked {
			t.Errorf("%q: somebody is asked %v, %s", message, a.open, a.inWords())
		}
	}
	x := readAsks("3 worlds, 6 monsters, 9 monsters", false)
	if x.heard([]gameAsks{{n: map[string]int{"monsters": 6}}, {n: map[string]int{"monsters": 15}}}); x.n["monsters"] != 9 {
		t.Errorf("%+v", x)
	}
}

// Somebody wants something there can't be more of: the game stays as it was, and the reply says what can be had. It had got
// four worlds, ten monsters and a shop for "a double jump".
func TestAWishForSomethingElseAddsNothing(t *testing.T) {
	noChrome(t)
	a := gameApp(t)
	chat, dir := smallGame(t, a)
	before := readAll(t, dir)
	for _, message := range []string{"Add a double jump", "Add 2 more hearts", "I'd like more music"} {
		s, r := gameAsksFor(t, a, &gameStand{}, chat, chatReq{Message: message}, nil)
		if says := gameReply(s); r.Made != 0 || !strings.HasPrefix(says, "The game stays as it was: it can get more worlds, monsters, weapons, bosses, things to pick up and a shop, and it isn't clear which of these you want.") {
			t.Fatalf("%q: %s", message, says)
		}
	}
	if !maps.Equal(before, readAll(t, dir)) {
		t.Error("the game was changed")
	}
	// but a model may know what a program can't read
	stand := &gameStand{counts: `{"bosses": 1}`}
	gameAsksFor(t, a, stand, chat, chatReq{Message: "Let something huge wait where the first place ends"}, nil)
	if g, err := readGame(dir); err != nil || len(g.plan.allBosses()) != 2 || len(g.plan.Worlds) != 2 {
		t.Fatalf("%v: %s", err, g.plan.inWords())
	}
	before = readAll(t, dir)
	if s, _ := gameAsksFor(t, a, stand, chat, chatReq{Message: "Let something huge wait where the first place ends"}, nil); !strings.HasPrefix(gameReply(s), "The game stays as it was: there's no room in it for more of that") || !maps.Equal(before, readAll(t, dir)) {
		t.Errorf("there was no room for it: %s", gameReply(s))
	}
	stand = &gameStand{counts: `{"monsters": 3}`}
	gameAsksFor(t, a, stand, chat, chatReq{Message: "Put three dragons into the second world"}, nil)
	if g, err := readGame(dir); err != nil || len(g.plan.Monsters) != 6 || len(g.plan.Worlds) != 2 {
		t.Errorf("%v: %s", err, g.plan.inWords())
	}
}
