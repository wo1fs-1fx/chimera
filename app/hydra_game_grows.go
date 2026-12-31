package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// A pixel game grows while one watches (hydra_game.go). Its first version is there as soon as it can be played, and a newer one
// each time enough of it is new, while the pieces are still being made. At Stop all that's finished goes in. Until Dec 30 2026
// the second version came when everything was there: that evening one waited ten minutes for four small pieces on a computer that
// said nothing, with twelve monsters and a boss long finished, and of those a game that was stopped had four and none.
//
// For that it's known of every piece who is at it and whether there's anything of it yet: a second version of something waits for
// the first one of everything (firstsWait), and music, sounds and what lies on the way hold nobody up (enough).

const (
	gameNewThings = 4 // so many finished things make a newer version,
	gameGivesUp   = 3 // and what came to nothing so often isn't waited for: it's tried once more at the end (mend)
)

// Tests shorten these.
var (
	gameNewer = time.Minute      // from the beginning of one version to that of the next
	gameFirst = 4 * time.Minute  // a second version waits so long at most for a first one of something whose computer says nothing: longer than it takes until another one has it
	gameWaits = 90 * time.Second // and so long for one that nobody has taken, and the end of the pieces for what's small
	gameHears = 30 * time.Second // what's small isn't waited for where nothing has been heard for so long
	gameStuck = time.Minute      // and what's large may be made by a slow computer, too, once a quick one has said nothing for so long
	gameStops = 20 * time.Second // how long it takes at most, after Stop, until what's finished is in the game
)

// gameDoing is how it stands with something that's to be made (gameJob).
type gameDoing struct {
	title string    // its step's
	at    int       // how many computers are at it,
	heard bool      // one of them has begun to write,
	since time.Time // or since when nobody has
	fails int       // how often nothing came of it,
	last  time.Time // and when that was counted last
	there bool
	stuck bool // it was with a computer that said nothing
}

func (d *gameDoing) over() bool  { return d.there || d.fails >= gameGivesUp }
func (d *gameDoing) quiet() bool { return d.at > 0 && !d.heard }

// gameSmall is whether a game does without a piece: the frame has sounds of its own.
func gameSmall(key string) bool {
	kind, _ := gamePieceOf(key)
	return slices.Contains([]string{"music", "effects", "pickup"}, kind)
}

// noted has a piece made, and keeps the book on it.
func (g *gameWork) noted(ctx context.Context, j gameJob, do func() (*gameMade, error)) (m *gameMade, err error) {
	began, done := time.Now(), false
	g.mu.Lock()
	d := g.doing[j]
	if d.at++; d.at == 1 {
		d.heard, d.since = false, began
	}
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		d.at--
		d.heard, d.since = false, time.Now() // (whether somebody else who's at it writes is heard at the next look)
		switch {
		case done && err == nil:
			d.there = true
		case ctx.Err() != nil, errors.Is(err, errHydraAway), errors.Is(err, errHydraSilent): // somebody else was quicker, or it's nobody's fault
		case errors.Is(err, errHydraTold): // whoever stopped it doesn't want it
			d.fails = gameGivesUp
		case time.Since(began) >= hydraRefuse || time.Since(d.last) >= hydraRests: // refused by all in the same moment it came to nothing once, as in hydraShare
			d.fails, d.last = d.fails+1, time.Now()
		}
	}()
	m, err = do()
	done = true
	return m, err
}

// spoke notes that a computer has answered for a piece.
func (g *gameWork) spoke(j gameJob) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if d := g.doing[j]; d != nil && d.at > 0 {
		d.heard = true
	}
}

// gameWriting is which steps of a run a computer has begun to write, by their titles. (A var for tests: their models write
// nothing one could look at.)
var gameWriting = func(l *hydraLead) map[string]bool {
	out := map[string]bool{}
	s, err := l.app.sessions.Get(l.run)
	if err != nil {
		return out
	}
	if r := longRunOf(s); r != nil {
		now := l.app.runNow(l.run)
		for _, st := range r.Steps {
			if st.Status == "running" && now[st.Chat].Tokens > 0 {
				out[st.Title] = true
			}
		}
	}
	return out
}

// listens looks who has begun to write.
func (g *gameWork) listens() {
	g.mu.Lock()
	quiet := false
	for _, d := range g.doing {
		quiet = quiet || d.quiet()
	}
	g.mu.Unlock()
	if !quiet {
		return
	}
	writes := gameWriting(g.l)
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, d := range g.doing {
		if d.quiet() {
			d.heard = writes[d.title]
			d.stuck = d.stuck || !d.heard && time.Since(d.since) > gameStuck
		}
	}
}

// wasStuck is whether a piece was with a computer that said nothing.
func (g *gameWork) wasStuck(j gameJob) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	d := g.doing[j]
	return d != nil && d.stuck
}

// firstsWait is whether a first one of anything is still open, or with a computer that hasn't said a word: that comes before a
// second one of something. Not for good, though: after a while it looks as if nobody here could make it.
func (g *gameWork) firstsWait() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for j, d := range g.doing {
		most := gameWaits
		if d.at > 0 {
			most = gameFirst
		}
		if j.try == 1 && !d.over() && !d.heard && time.Since(d.since) < most {
			return true
		}
	}
	return false
}

// comes is which first ones may still come: of what a game is made of, and of what's small.
func (g *gameWork) comes() (large, small bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for j, d := range g.doing {
		if j.try == 1 && !d.over() {
			if gameSmall(j.key) {
				small = true
			} else {
				large = true
			}
		}
	}
	return large, small
}

// enough is whether the pieces are over: the hero, the worlds, monsters, weapons and bosses, and a shop, are there or given up,
// with Keep improving as often as they're to be made. What's small gets a while longer, where somebody is writing it or is
// free to.
func (g *gameWork) enough() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	open, writes := false, false // of what's small
	for j, d := range g.doing {
		switch {
		case d.over():
		case gameSmall(j.key):
			open = open || d.at == 0
			writes = writes || d.heard || d.at > 0 && time.Since(d.since) < gameHears
		case j.try > 1 && d.quiet() && time.Since(d.since) > gameWaits: // nobody waits there for a better one
		default:
			g.needed = time.Time{}
			return false
		}
	}
	if g.needed.IsZero() {
		g.needed = time.Now()
	}
	after := time.Since(g.needed)
	return !(open && after < gameHears || writes && after < gameWaits)
}

// watches looks after the pieces while they're made, and ends it once there's enough.
func (g *gameWork) watches(ctx context.Context, over context.CancelFunc) {
	look := time.NewTicker(hydraLook)
	defer look.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-look.C:
		}
		if g.listens(); g.enough() {
			over()
			return
		}
		g.ripe()
	}
}

// ---------- newer versions ----------

// ripe has a version joined beside the pieces: a first one as soon as it can be played, with a hero, two worlds, four
// monsters and a weapon, or with one whole world more; then a newer one each time enough is new (grown), not more often than
// about once a minute and one at a time; and one when every piece is there while others are made again.
func (g *gameWork) ripe() {
	best := g.best()
	first, all := g.canBegin(best), !slices.ContainsFunc(g.newKeys(), func(k string) bool { return best[k] == nil })
	large, small := g.comes()
	again := g.l.req.Better && !g.blind.Load() // the pieces go on when each is there once
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.l.stopped() || g.pieced || g.growing || g.early > 0 && time.Since(g.begun) < gameNewer {
		return // whoever watches asks again
	}
	rank, name := 0, "A newer version"
	switch {
	case all && !again || !large && !small && !again: // the version with everything comes at once
		return
	case all && g.early < 2:
		g.early, rank, name = 2, 1, "A version with everything in it"
	case all, g.early == 0 && !first:
		return
	case g.early == 0:
		g.early, name = 1, "A first version"
	case !g.grownLocked(best, !large):
		return
	}
	ctx, off := context.WithCancel(g.l.ctx)
	if g.callsOff = nil; g.shown != nil {
		g.callsOff = off
	}
	g.growing, g.begun, g.newest = true, time.Now(), best
	g.aside(func() {
		defer func() {
			off()
			g.mu.Lock()
			g.growing = false
			g.mu.Unlock()
		}()
		g.joins(ctx, rank, name, false)
	})
}

// canBegin is whether there's enough for a first version, or for a first one with more in it.
func (g *gameWork) canBegin(best map[string]*gameMade) (enough bool) {
	n := func(kind string) (n int) {
		for k := range best {
			if strings.HasPrefix(k, kind+"-") {
				n++
			}
		}
		return n
	}
	worlds, monsters, _, _, _ := g.thePlan().counts(true)
	if g.old == nil {
		return best["hero"] != nil && n("world") >= min(2, worlds) && n("monster") >= min(4, monsters) && n("weapon") >= 1
	}
	if worlds == 0 {
		return len(best) >= gameNewThings
	}
	for _, w := range g.thePlan().Worlds { // one of the new worlds, with somebody in it and its boss
		boss := true
		for _, b := range g.thePlan().allBosses() {
			if b.isNew && b.World == w.ID {
				boss = best["boss-"+b.ID] != nil
			}
		}
		enough = enough || w.isNew && boss && g.lives(w, best)
	}
	return enough
}

// lives is whether a new world is there with somebody in it.
func (g *gameWork) lives(w *gameWorld, in map[string]*gameMade) bool {
	n, all := 0, 0
	for _, m := range g.thePlan().Monsters {
		if m.isNew && slices.Contains(m.Worlds, w.ID) {
			if all++; in["monster-"+m.ID] != nil {
				n++
			}
		}
	}
	return in["world-"+w.ID] != nil && n >= min(2, all)
}

// grownLocked is whether enough is new since the version that was begun last: four finished things, a world with somebody in it,
// a boss whose world is there; and anything at all once nothing large is still to come.
func (g *gameWork) grownLocked(best map[string]*gameMade, last bool) bool {
	p, n := g.thePlan(), 0
	for k, m := range best {
		if was := g.newest[k]; p.names(k) && !m.brokeJoined() && (was == nil || was != m && was.brokeJoined()) {
			n++
		}
	}
	if n >= gameNewThings || n > 0 && last {
		return true
	}
	for _, w := range p.Worlds {
		if w.isNew && g.lives(w, best) && !g.lives(w, g.newest) {
			return true
		}
	}
	return slices.ContainsFunc(p.allBosses(), func(b *gameBoss) bool {
		there := func(in map[string]*gameMade) bool {
			w := p.world(b.World)
			return in["boss-"+b.ID] != nil && (w == nil || !w.isNew || g.lives(w, in))
		}
		return b.isNew && there(best) && !there(g.newest)
	})
}

// ---------- Stop ----------

// gameEnds stands under the block's title meanwhile. The page knows by it what a message waits for that's sent then (hydraEnding in
// web/hydra.js).
const gameEnds = "Stopped. What's finished is being put into the game"

// putsIn has all that's finished and works by itself go into the game once somebody has pressed Stop, after a short look at it
// (brief) instead of the long games. If it doesn't work together, or it takes too long, the last version stays.
func (g *gameWork) putsIn() {
	if g.thePlan() == nil || g.asWas || g.l.hurries() || !g.wasStopped() {
		return
	}
	best := g.best()
	if !slices.ContainsFunc(slices.Collect(maps.Keys(best)), func(k string) bool {
		return !best[k].brokeJoined() && g.thePlan().names(k) && (g.shown == nil || g.shown.made[k] != best[k])
	}) {
		return
	}
	_ = g.l.app.tellRun(g.l.run, func(r *LongRun, _ *SessionMessage) error {
		r.Says = gameEnds
		return nil
	})
	ctx, over := context.WithTimeout(context.Background(), gameStops)
	defer over()
	go func() { // when Chimera is closed meanwhile, the reply has to be written in a moment, and for a chat that's deleted nobody needs it
		defer hydraNet("the look whether Chimera is closed", nil)
		for ctx.Err() == nil {
			if g.l.hurries() {
				over()
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
	g.last = ""
	g.joins(ctx, 0, "What was finished", true)
	if ctx.Err() != nil {
		g.last = firstOf(g.last, "there was no time to try it")
	}
}

// wasStopped is whether somebody has pressed Stop.
func (g *gameWork) wasStopped() bool {
	s, err := g.l.app.sessions.Get(g.l.run)
	if err != nil {
		return false
	}
	r := longRunOf(s)
	return r != nil && r.State == "stopped"
}

// soFar is the numbers of a version nobody plays through: those the one in the chat has, and easy ones for what's new (even).
func (g *gameWork) soFar(laid *gameLaid) map[string]any {
	out := map[string]any{}
	if v := g.shown; v != nil && v.played != nil && v.played.tune != nil {
		out = numbersOf(gameJSON(v.played.tune.js()), gameWorldIDs(v.plan))
		delete(out, "secs") // that goes by how many worlds there are
	}
	maps.Copy(out, laid.hand)
	for name, x := range numbersOf(gameJSON(g.even(laid).js()), gameWorldIDs(laid.plan)) {
		if _, ok := out[name]; !ok {
			out[name] = x
		}
	}
	return out
}

func gameWorldIDs(p *gamePlan) (ids []string) {
	for _, w := range p.Worlds {
		ids = append(ids, w.ID)
	}
	return ids
}

const gameBriefly = 2 // so often each world and each boss is played for a short look

// brief is a short look at a joined game: every weapon is fired, every world and every boss played twice. Only what breaks is
// said. How hard it is isn't looked for.
func (g *gameLaid) brief(ctx context.Context, tabs int) (*gamePlayed, error) {
	out := &gamePlayed{}
	err := g.robot(ctx, tabs, time.Now(), func(r *gameRobot) error {
		out.tune = r.tune
		if err := errors.Join(r.weapons(out), r.outlines(out)); err != nil {
			return err
		}
		if err := r.crew.each(len(g.plan.Worlds), func(t *gameTab, i int) error {
			for _, js := range []string{fmt.Sprintf("TRY.level(%d, %d)", i, gameBriefly), fmt.Sprintf("TRY.bossfight(%d, %d)", i, gameBriefly)} {
				if err := t.ask(r.with(nil)+js, gamePlayTime, nil); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return err
		}
		return r.broken(out)
	})
	return out, err
}
