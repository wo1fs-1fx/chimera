package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// gameSoon has newer versions come as soon as enough is new, and nobody wait long.
func gameSoon(t *testing.T, newer, waits, hears time.Duration) {
	t.Helper()
	n, w, h := gameNewer, gameWaits, gameHears
	gameNewer, gameWaits, gameHears = newer, waits, hears
	t.Cleanup(func() { gameNewer, gameWaits, gameHears = n, w, h })
}

// gameWaitsFor waits until something is so, for a minute at most.
func gameWaitsFor(t *testing.T, what string, so func() bool) {
	t.Helper()
	for end := time.Now().Add(time.Minute); !so(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Errorf("it never came: %s", what)
			return
		}
	}
}

// While one piece takes long, all that's finished meanwhile is in the game one can play: the version with it isn't the second.
func TestAPixelGameGrowsWhileItIsMade(t *testing.T) {
	noChrome(t)
	a := gameApp(t)
	gameSoon(t, 50*time.Millisecond, time.Minute, time.Minute)
	last := make(chan bool)
	var mu sync.Mutex
	held := 0
	stand := &gameStand{before: func(ctx context.Context, _ hydraLane, q hydraPrompt) error {
		if strings.Contains(q.Title, "Alba Beast L") {
			mu.Lock()
			held++
			mu.Unlock()
			select {
			case <-last:
			case <-ctx.Done():
			}
			return ctx.Err()
		}
		time.Sleep(15 * time.Millisecond) // so that they don't all come at once
		return nil
	}}
	var made int
	s, r := gameAsksFor(t, a, stand, "", chatReq{Message: "A pixel game with four worlds, twelve monsters, five weapons and a boss at the end."}, func(l *hydraLead) {
		defer close(last)
		gameWaitsFor(t, "a version with all that's finished", func() bool {
			now, _ := a.sessions.Get(l.run)
			run := longRunOf(now)
			if run.Folder == "" || run.Made < 2 {
				return false
			}
			g, err := readGame(run.Folder)
			made = run.Made
			return err == nil && len(g.plan.Worlds) == 4 && len(g.plan.Monsters) == 11 && len(g.plan.Weapons) == 5 && g.plan.Boss != nil
		})
		now, _ := a.sessions.Get(l.run)
		if x := longRunOf(now); x.State != "working" || !strings.HasPrefix(x.Says, "A newer version can be played: four worlds and eleven monsters") && !strings.HasPrefix(x.Says, "A newer version can be played: 4 worlds and 11 monsters") {
			t.Errorf("%s: %q", x.State, x.Says)
		}
		mu.Lock()
		defer mu.Unlock()
		if held == 0 {
			t.Error("nobody was at the last monster")
		}
	})
	if r.State != "done" || r.Made <= made || !strings.Contains(s.Messages[1].Content, "12 monsters") {
		t.Errorf("%s, brought %d times: %s", r.State, r.Made, s.Messages[1].Content)
	}
}

// Not every piece makes a version: enough has to be new, a while has to be over since the one before, and they come one at a
// time.
func TestWhenANewerVersionIsDue(t *testing.T) {
	p := standGame(t, gameWant{worlds: exactly(4), monsters: exactly(8), weapons: exactly(3), pickups: exactly(2), bosses: "last"}, nil)
	piece := func() *gameMade { return &gameMade{gameTried: gameTried{stage: 2}} }
	with := func(in map[string]*gameMade, keys ...string) map[string]*gameMade {
		out := map[string]*gameMade{}
		for k, m := range in {
			out[k] = m
		}
		for _, k := range keys {
			out[k] = piece()
		}
		return out
	}
	was := with(nil, "hero", "world-"+p.Worlds[0].ID, "world-"+p.Worlds[1].ID, "weapon-"+p.Weapons[0].ID)
	for _, m := range p.Monsters {
		if slices.Contains(m.Worlds, p.Worlds[0].ID) || slices.Contains(m.Worlds, p.Worlds[1].ID) {
			was["monster-"+m.ID] = piece()
		}
	}
	third, lives := "world-"+p.Worlds[2].ID, []string{}
	for _, m := range p.Monsters {
		if k := "monster-" + m.ID; slices.Contains(m.Worlds, p.Worlds[2].ID) && was[k] == nil {
			lives = append(lives, k)
		}
	}
	broke := with(was, "weapon-"+p.Weapons[1].ID)
	broke["weapon-"+p.Weapons[1].ID].faults = []gameFault{{key: "breaks", text: gameBrokeJoined + " in fire(): no"}}
	for _, x := range []struct {
		what      string
		was, now  map[string]*gameMade
		last, due bool
	}{
		{what: "nothing new", was: was, now: was},
		{what: "nothing new at the end", was: was, now: was, last: true},
		{what: "three small things", was: was, now: with(was, "music-"+p.Worlds[0].ID, "effects", "pickup-"+p.Pickups[0].ID)},
		{what: "four things", was: was, now: with(was, "music-"+p.Worlds[0].ID, "effects", "pickup-"+p.Pickups[0].ID, "weapon-"+p.Weapons[1].ID), due: true},
		{what: "a world with who lives there", was: was, now: with(was, append(lives, third)...), due: true},
		{what: "the last thing of all", was: was, now: with(was, "weapon-"+p.Weapons[1].ID), last: true, due: true},
		{what: "the boss before its world", was: was, now: with(was, "boss-"+p.allBosses()[0].ID)},
		{what: "a piece that only broke", was: was, now: broke, last: true},
		{what: "one that broke and is mended", was: broke, now: with(broke, "weapon-"+p.Weapons[1].ID), last: true, due: true},
	} {
		g := &gameWork{plan: p, newest: x.was}
		if got := g.grownLocked(x.now, x.last); got != x.due {
			t.Errorf("%s: due %v", x.what, got)
		}
	}
	// the last world comes, whose monsters are there, and then its boss
	end := with(was)
	for _, m := range p.Monsters {
		end["monster-"+m.ID] = piece()
	}
	end["world-"+p.Worlds[3].ID] = piece()
	if g := (&gameWork{plan: p, newest: end}); !g.grownLocked(with(end, "boss-"+p.allBosses()[0].ID), false) {
		t.Error("the boss, with its world and its monsters, makes no version")
	}
}

// A second version of something waits for the first one of everything, also for one that a computer took and says nothing of. But
// nobody waits for good, nor for what came to nothing several times. The pieces are over when all that a game needs is there or
// given up: what's small gets a while longer where somebody writes it.
func TestFirstOnesComeFirst(t *testing.T) {
	ago := func(d time.Duration) time.Time { return time.Now().Add(-d) }
	for _, x := range []struct {
		what        string
		doing       map[gameJob]*gameDoing
		waits, over bool
		needed      time.Duration // since when there's all that a game needs
	}{
		{what: "nobody is at the first one yet", doing: map[gameJob]*gameDoing{{"world-a", 1}: {since: time.Now()}, {"hero", 2}: {}}, waits: true},
		{what: "a computer has it and says nothing", doing: map[gameJob]*gameDoing{{"world-a", 1}: {at: 1, since: ago(time.Minute)}, {"hero", 2}: {}}, waits: true},
		{what: "it's being written", doing: map[gameJob]*gameDoing{{"world-a", 1}: {at: 1, heard: true, since: ago(time.Minute)}, {"hero", 2}: {}}},
		{what: "it says nothing for five minutes, and nobody else has taken it", doing: map[gameJob]*gameDoing{{"world-a", 1}: {at: 1, since: ago(5 * time.Minute)}, {"hero", 2}: {}}},
		{what: "nobody has taken it for two minutes", doing: map[gameJob]*gameDoing{{"world-a", 1}: {since: ago(2 * time.Minute)}, {"hero", 2}: {}}},
		{what: "it came to nothing three times", doing: map[gameJob]*gameDoing{{"weapon-a", 1}: {fails: 3, since: time.Now()}, {"hero", 2}: {at: 1, heard: true}}},
		{what: "only the second ones are left", doing: map[gameJob]*gameDoing{{"hero", 1}: {there: true}, {"hero", 2}: {at: 1, heard: true}}},
		{what: "a small first one is open", doing: map[gameJob]*gameDoing{{"music-a", 1}: {since: time.Now()}, {"hero", 2}: {}}, waits: true},
		{what: "all is there", doing: map[gameJob]*gameDoing{{"hero", 1}: {there: true}, {"weapon-a", 1}: {fails: 3}}, over: true},
		{what: "music at a computer that says nothing", doing: map[gameJob]*gameDoing{{"hero", 1}: {there: true}, {"music-a", 1}: {at: 1, since: ago(40 * time.Second)}}, waits: true, over: true},
		{what: "music that has just been begun", doing: map[gameJob]*gameDoing{{"hero", 1}: {there: true}, {"music-a", 1}: {at: 1, since: ago(5 * time.Second)}}, waits: true},
		{what: "music that's being written", doing: map[gameJob]*gameDoing{{"hero", 1}: {there: true}, {"music-a", 1}: {at: 1, heard: true, since: ago(time.Minute)}}},
		{what: "music that takes too long", doing: map[gameJob]*gameDoing{{"hero", 1}: {there: true}, {"music-a", 1}: {at: 1, heard: true, since: ago(3 * time.Minute)}}, needed: 100 * time.Second, over: true},
		{what: "music nobody is at", doing: map[gameJob]*gameDoing{{"hero", 1}: {there: true}, {"music-a", 1}: {since: ago(time.Hour)}}},
		{what: "music nobody takes", doing: map[gameJob]*gameDoing{{"hero", 1}: {there: true}, {"music-a", 1}: {since: ago(time.Hour)}}, needed: 40 * time.Second, over: true},
		{what: "a better hero at a computer that says nothing", doing: map[gameJob]*gameDoing{{"hero", 1}: {there: true}, {"hero", 2}: {at: 1, since: ago(2 * time.Minute)}}, over: true},
	} {
		g := &gameWork{doing: x.doing}
		if x.needed > 0 {
			g.needed = ago(x.needed)
		}
		if got := g.firstsWait(); got != x.waits {
			t.Errorf("%s: the second ones wait: %v", x.what, got)
		}
		if got := g.enough(); got != x.over {
			t.Errorf("%s: it's over: %v", x.what, got)
		}
	}
}

// Four small pieces at a computer that says nothing: until Dec 30 2026 all others waited for them, and wrote everything a second
// and a third time meanwhile. Now nobody begins a second one of anything before the first ones are there, and the game is done
// without what's small.
func TestNobodyWaitsForTheSmallThings(t *testing.T) {
	noChrome(t)
	a := gameApp(t)
	gameSoon(t, 50*time.Millisecond, time.Minute, 300*time.Millisecond)
	stand := &gameStand{before: func(ctx context.Context, _ hydraLane, q hydraPrompt) error {
		if strings.HasPrefix(q.Title, "The music of") || strings.HasPrefix(q.Title, "To pick up") {
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}}
	at := time.Now()
	s, r := gameAsksFor(t, a, stand, "", chatReq{Message: "A pixel game with two worlds, four monsters, one weapon and a boss."}, nil)
	m := s.Messages[1].Content
	if took := time.Since(at); r.State != "done" || took > 30*time.Second || !strings.Contains(m, "2 worlds") || !strings.Contains(m, "4 monsters") || !strings.Contains(m, "1 boss") || !strings.Contains(m, "Planned and not there: Alba Gift A") {
		t.Errorf("%s after %v: %s", r.State, took, m)
	}
}

// With Keep improving nobody writes a second version while a computer sits on a first one and says nothing. As soon as it
// writes, the others go on.
func TestASecondVersionWaitsForTheFirstOnes(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a := gameApp(t)
	gameSoon(t, time.Minute, time.Minute, time.Minute)
	var mu sync.Mutex
	silent, early, second := true, []string{}, 0
	write := gameWriting
	defer func() { gameWriting = write }()
	gameWriting = func(*hydraLead) map[string]bool {
		mu.Lock()
		defer mu.Unlock()
		return map[string]bool{"The boss Alba Giant A": !silent}
	}
	goes, came := make(chan bool), make(chan bool, 1)
	stand := &gameStand{before: func(ctx context.Context, _ hydraLane, q hydraPrompt) error {
		mu.Lock()
		if strings.HasSuffix(q.Title, "(2)") {
			if second++; silent {
				early = append(early, q.Title)
			}
			select {
			case came <- true:
			default:
			}
		}
		mu.Unlock()
		if q.Title == "The boss Alba Giant A" && q.Phase == "pieces" {
			select {
			case <-goes:
			case <-ctx.Done():
			}
		}
		return ctx.Err()
	}}
	_, r := gameAsksFor(t, a, stand, "", chatReq{Message: "A pixel game with one world, two monsters, one weapon and a boss.", Better: true}, func(l *hydraLead) {
		gameWaitsFor(t, "every other first one", func() bool {
			for _, k := range []string{"hero", "effects", "music-boss", "world-alba-place-a", "monster-alba-beast-b"} {
				if len(stand.of(k)) == 0 {
					return false
				}
			}
			return true
		})
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) { // the others have nothing to do now
			mu.Lock()
			n := len(early)
			mu.Unlock()
			if n > 0 {
				break
			}
		}
		mu.Lock()
		silent = false
		mu.Unlock()
		select {
		case <-came:
		case <-time.After(30 * time.Second):
			t.Error("nobody goes on once it writes")
		}
		close(goes)
	})
	if len(early) > 0 || second == 0 || r.State != "done" {
		t.Errorf("%s, %d second ones, too early: %q", r.State, second, early)
	}
}

// At Stop a piece that works alone and breaks in the joined game stays out, and the rest goes in. When nothing new holds
// together, the last version stays, and the reply says so.
func TestStopLeavesOutWhatBreaks(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a := gameApp(t)
	stand := &gameStand{
		wrong: func(key string, n int) string { return map[string]string{"monster-alba-beast-e": "breaks late"}[key] },
		before: func(ctx context.Context, _ hydraLane, q hydraPrompt) error {
			if strings.Contains(q.Title, "Alba Beast F") {
				<-ctx.Done()
				return ctx.Err()
			}
			return nil
		}}
	s, r := gameAsksFor(t, a, stand, "", chatReq{Message: "A pixel game with two worlds, six monsters and one weapon."}, func(l *hydraLead) {
		gameWaitsFor(t, "a first version, and the pieces after it", func() bool {
			now, _ := a.sessions.Get(l.run)
			return longRunOf(now).Made > 0 && len(stand.of("monster-alba-beast-e")) > 0 && len(stand.of("effects")) > 0
		})
		time.Sleep(3 * time.Second) // (they're being tried)
		if err := a.stopRun(l.run); err != nil {
			t.Error(err)
		}
	})
	m := s.Messages[1].Content
	files := readAll(t, r.Folder)
	if r.State != "stopped" || r.Made != 2 || !strings.Contains(m, "4 monsters") || !strings.Contains(m, "1 boss") || !strings.Contains(m, "Planned and not there: The monster Alba Beast E and The monster Alba Beast F.") || files["pieces/boss-alba-giant-a.js"] == "" {
		t.Errorf("%s, brought %d times: %s", r.State, r.Made, m)
	}
	for name, b := range files {
		if strings.Contains(b, "m.legs") {
			t.Errorf("%s is in the game, and it breaks there", name)
		}
	}
}

// A chat whose game was stopped can be deleted at once, also while what was finished still goes into it: that waited for up to 15
// seconds, for a game nobody will play.
func TestDeletingAChatDoesntWaitForItsGame(t *testing.T) {
	a := gameApp(t)
	slow := filepath.Join(t.TempDir(), "chrome") // a hidden browser that never says a word
	if err := os.WriteFile(slow, []byte("#!/bin/sh\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CHIMERA_CHROME", slow)
	p := standGame(t, gameWant{worlds: exactly(1), monsters: exactly(2), weapons: exactly(1), bosses: "last"}, nil)
	s, now := a.sessions.New(), time.Now()
	s.Messages = []SessionMessage{{Role: "user", Content: "A game", At: now}, {Role: "assistant", At: now, LongRun: &LongRun{Hydra: true, State: "stopped", Began: now}}}
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	g := newGameWork(a.newHydraLead(s.ID, chatReq{}, "A game"))
	t.Cleanup(func() { _ = os.RemoveAll(g.dir) })
	g.plan = p
	for _, k := range p.keys() {
		g.made[k] = []*gameMade{{key: k, gameTried: gameTried{stage: 2}}}
	}
	g.l.stop()
	a.hydraGoing.Store(s.ID, g.l)
	go func() {
		defer a.hydraGoing.Delete(s.ID)
		g.l.over(g.end(nil))
	}()
	waitFor(t, "what was finished goes into it", func() bool {
		s, err := a.sessions.Get(s.ID)
		return err == nil && longRunOf(s).Says == gameEnds
	})
	time.Sleep(300 * time.Millisecond)
	at := time.Now()
	if err := a.deleteChat(s.ID); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(at); took > 5*time.Second || a.hydraLeads(s.ID) {
		t.Errorf("it took %v, and somebody still leads it: %v", took, a.hydraLeads(s.ID))
	}
	if _, err := a.sessions.Get(s.ID); err == nil {
		t.Error("the chat is there again")
	}
}

// Whoever closes Chimera or deletes the chat doesn't wait for a last version, and at Stop there's none when nothing is new.
func TestStopWithNothingNew(t *testing.T) {
	a := gameApp(t)
	p := standGame(t, gameWant{worlds: exactly(1), monsters: exactly(2), weapons: exactly(1), bosses: "last"}, nil)
	made := map[string]*gameMade{}
	for _, k := range p.keys() {
		made[k] = &gameMade{key: k, gameTried: gameTried{stage: 2}}
	}
	work := func(state string, shown map[string]*gameMade, quits bool) *gameWork {
		s := a.sessions.New()
		now := time.Now()
		s.Messages = []SessionMessage{{Role: "user", Content: "A game", At: now}, {Role: "assistant", At: now, LongRun: &LongRun{Hydra: true, State: state, Began: now, Says: "as it was"}}}
		if err := a.sessions.Save(s); err != nil {
			t.Fatal(err)
		}
		l := a.newHydraLead(s.ID, chatReq{}, "A game")
		l.stop()
		l.quits.Store(quits)
		g := newGameWork(l)
		t.Cleanup(func() { _ = os.RemoveAll(g.dir) })
		g.plan, g.shown = p, &gameVersion{plan: p, made: shown}
		for k, m := range made {
			g.made[k] = []*gameMade{m}
		}
		return g
	}
	says := func(g *gameWork) string {
		s, _ := a.sessions.Get(g.l.run)
		return longRunOf(s).Says
	}
	t.Setenv("CHIMERA_CHROME", filepath.Join(t.TempDir(), "none"))
	for i, x := range []struct {
		state string
		shown map[string]*gameMade
		quits bool
	}{{state: "stopped", shown: made}, {state: "working"}, {state: "stopped", quits: true}} {
		g := work(x.state, x.shown, x.quits)
		if g.putsIn(); says(g) != "as it was" {
			t.Errorf("%d: it begins a last version: %s", i, says(g))
		}
	}
	if g := work("stopped", nil, false); g != nil {
		if g.putsIn(); says(g) == "as it was" {
			t.Error(fmt.Sprint("something is new, and nothing is done with it"))
		}
	}
}
