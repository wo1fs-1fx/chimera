package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// A joined pixel game (hydra_game.go) is played before anybody gets it. The robot (hydra_game/robot.js) has a person's
// hands: it sees what was there a quarter of a second ago and presses eight times a second at most. What it earns sets the
// prices, then every world is made as hard as somebody can take who bought sensibly up to there, its boss after it, and
// at last whole games are played, with and without buying. Then the finished page is opened as the chat shows it, in three
// sizes, and begun with a key, a click and a finger (gameOpens).

// gamePlayed is what the robot found.
type gamePlayed struct {
	tune   *gameTune
	past   []float64 // for each world, the share of tries that got past it, by somebody who buys sensibly
	bare   []float64 // and by somebody who buys nothing; nil without a shop
	won    int       // whole games, out of so many
	of     int
	middle float64 // seconds a whole game takes
	unseen []string
	broke  []gameBroke // pieces that broke only now
	eased  []string    // the worlds that were there and had to get easier for who is new in them
	counts []bool      // which worlds say whether it can be played: one where nothing is new is as hard as it was
	ms     float64     // a step and a picture, in thousandths of a second
	secs   float64     // what the playing took
}

// plays is whether somebody can get through it.
func (p *gamePlayed) plays() bool {
	if p == nil || len(p.broke) > 0 || p.of == 0 {
		return false
	}
	for i, x := range p.past {
		if x < .5 && (i >= len(p.counts) || p.counts[i]) {
			return false
		}
	}
	return true
}

// worst is how many get past the hardest world, 1 when nobody has played.
func (p *gamePlayed) worst() float64 {
	if p == nil || len(p.past) == 0 {
		return 1
	}
	return slices.Min(p.past)
}

// gameCrew is some tabs with the same game in them: whichever is free plays the next part.
type gameCrew struct {
	free chan *gameTab
	all  []*gameTab
	ctx  context.Context
}

// crewIn opens the first tab, and as many more as there's room for.
func crewIn(ctx context.Context, dir string, most int) (*gameCrew, error) {
	c := &gameCrew{free: make(chan *gameTab, most), ctx: ctx}
	first, err := gameTabIn(ctx, dir, true)
	if err != nil {
		return nil, err
	}
	c.all = append(c.all, first)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for range most - 1 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer hydraNet("the robot's tab", nil)
			if t, err := gameTabIn(ctx, dir, false); err == nil && t != nil {
				if t.open("try.html", gameDesk) != nil {
					t.close()
					return
				}
				mu.Lock()
				c.all = append(c.all, t)
				mu.Unlock()
			}
		}()
	}
	err = first.open("try.html", gameDesk)
	wg.Wait()
	if err != nil {
		c.close()
		return nil, err
	}
	for _, t := range c.all {
		c.free <- t
	}
	return c, nil
}

func (c *gameCrew) close() {
	for _, t := range c.all {
		t.close()
	}
}

// with has a free tab do something.
func (c *gameCrew) with(do func(t *gameTab) error) error {
	select {
	case t := <-c.free:
		defer func() { c.free <- t }()
		return do(t)
	case <-c.ctx.Done():
		return c.ctx.Err()
	}
}

// each has the tabs do n things side by side, and gives the first thing that went wrong.
func (c *gameCrew) each(n int, do func(t *gameTab, i int) error) error {
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer hydraNet("the robot's try", &errs[i])
			errs[i] = c.with(func(t *gameTab) error { return do(t, i) })
		}()
	}
	wg.Wait()
	return errors.Join(errs...)
}

// ---------- the measures ----------

type levelPlayed struct {
	Past, Of, Hearts, Got float64
	HurtBy, Met           map[string]float64
}

type fightPlayed struct {
	Threw           string
	Rate, Won, Secs float64
}

type wholePlayed struct {
	Threw  string
	Worlds []struct{ Tries, Past int }
	Won    int
	Runs   []struct {
		State string
	}
	Middle, Longest  float64
	Had, Met, Bosses []string
}

// gamePlayTime is how long one measure of the joined game may take.
var gamePlayTime = 60 * time.Second

// How often a world, a boss, and the whole game are played for one measure of it (tests take fewer).
var gameLevels, gameFights, gameWholes = 24, 18, 12

// played has the robot play a game that's joined, and sets its numbers until each world can be got past. g.tune are those
// of the game it was before (nil: it's new). It ends by until with what it has.
func (g *gameLaid) played(ctx context.Context, tabs int, until time.Time) (*gamePlayed, error) {
	began, p := time.Now(), g.plan
	var out *gamePlayed
	err := g.robot(ctx, tabs, until, func(r *gameRobot) error {
		t := r.tune
		out = &gamePlayed{tune: t}
		for _, w := range p.Worlds {
			out.counts = append(out.counts, g.hand == nil || p.newIn(w.ID))
		}
		for _, step := range []func(*gamePlayed) error{r.weapons, r.outlines, r.income, r.levels, r.whole, r.rest} {
			if err := step(out); err != nil {
				return err
			}
		}
		for i, h := range t.hard {
			if !t.hand["hard:"+p.Worlds[i].ID] {
				t.hard[i] = round2(min(1.9, max(.35, h)))
			}
		}
		out.eased, out.secs = r.eased, time.Since(began).Seconds()
		return nil
	})
	return out, err
}

// robot opens a joined game in some tabs, and has a robot do something with it there.
func (g *gameLaid) robot(ctx context.Context, tabs int, until time.Time, do func(r *gameRobot) error) error {
	dir, err := os.MkdirTemp("", "chimera-game-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	t := g.begins()
	if err := g.with(g.plan, t).write(ctx, dir, true); err != nil {
		return err
	}
	crew, err := crewIn(ctx, dir, tabs)
	if err != nil {
		return err
	}
	defer crew.close()
	r := &gameRobot{plan: g.plan, redone: g.redone, tune: t, crew: crew, until: until, kits: make([]map[string]int, len(g.plan.Worlds))}
	for i := range r.kits {
		r.kits[i] = map[string]int{}
	}
	return do(r)
}

// begins is the numbers it's played with first: those it had, and what somebody has set (hydra_game_hands.go), as they are.
func (g *gameLaid) begins() *gameTune {
	t := newGameTune(len(g.plan.Worlds))
	t.hand = map[string]bool{}
	for name, v := range g.hand {
		t.put(g.plan, name, v)
	}
	if g.hand == nil {
		return t
	}
	for _, m := range g.plan.Monsters { // who was there before is as quick as before, also one somebody made who has no number yet,
		if !m.isNew {
			t.hand["slow:"+m.ID] = true
		}
	}
	for _, w := range g.plan.Weapons { // and so is how hard a weapon hits, and what a boss takes
		if !w.isNew {
			t.hand["power:"+w.ID] = true
		}
	}
	for _, b := range g.plan.allBosses() {
		if !b.isNew {
			t.hand["boss:"+b.ID] = true
		}
	}
	return t
}

// gameRobot sets the numbers of one game.
type gameRobot struct {
	plan   *gamePlan
	redone map[string]bool // the pieces that were changed
	crew   *gameCrew
	until  time.Time
	kits   []map[string]int // what somebody has bought who comes to each world

	mu    sync.Mutex // tune is changed from several tabs
	tune  *gameTune
	eased []string // the worlds that were there and had to get easier for who is new in them
}

func (r *gameRobot) late() bool { return time.Now().After(r.until) }

// with has the game's numbers set, with a change that's only tried, before a measure.
func (r *gameRobot) with(change func(t *gameTune)) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	t := r.tune.clone()
	if change != nil {
		change(t)
	}
	return "Object.assign(FRAME.tune, " + t.js() + "), "
}

// weapons sets how hard each hits: the first is the weakest, and none is of no use.
func (r *gameRobot) weapons(*gamePlayed) error {
	return r.crew.each(len(r.plan.Weapons), func(t *gameTab, i int) error {
		w := r.plan.Weapons[i]
		r.mu.Lock()
		_, there := r.tune.power[w.ID]
		r.mu.Unlock()
		if there && !w.isNew || r.tune.hand["power:"+w.ID] {
			return nil
		}
		var m weaponTried
		if err := t.ask("TRY.weapon("+jsArg(w.ID)+")", gamePlayTime, &m); err != nil {
			return err
		}
		dps := max(m.DPS, m.High, m.Down)
		for _, v := range m.Both {
			dps = max(dps, v)
		}
		want := min(max(dps, 6), 11)
		if i == 0 {
			want = min(max(dps, 3.5), 5)
		}
		if dps > 0 {
			r.mu.Lock()
			r.tune.power[w.ID] = math.Round(want/dps*1000) / 1000
			r.mu.Unlock()
		}
		return nil
	})
}

// outlines gives a light line around to whoever the background would swallow.
func (r *gameRobot) outlines(*gamePlayed) error {
	type pair struct {
		key, name, world string
		least            float64
	}
	var pairs []pair
	for _, w := range r.plan.Worlds {
		if w.isNew || r.redone["hero"] || r.redone["world-"+w.ID] {
			pairs = append(pairs, pair{"hero", "hero", w.ID, 45})
		}
		for _, m := range r.plan.Monsters {
			if slices.Contains(m.Worlds, w.ID) && (w.isNew || m.isNew || r.redone["monster-"+m.ID] || r.redone["world-"+w.ID]) {
				pairs = append(pairs, pair{"monster-" + m.ID, m.ID, w.ID, 40})
			}
		}
	}
	return r.crew.each(len(pairs), func(t *gameTab, i int) error {
		x := pairs[i]
		var m struct{ D *float64 }
		if err := t.ask("TRY.apart("+jsArg(x.key)+", "+jsArg(x.world)+")", gamePlayTime, &m); err != nil {
			return err
		}
		if m.D != nil && *m.D < x.least && !r.tune.hand["rim:"+x.name+"@"+x.world] {
			r.mu.Lock()
			r.tune.rim[x.name+"@"+x.world] = true
			r.mu.Unlock()
		}
		return nil
	})
}

// income sets the prices by what the robot picks up on its way: about two things a shop.
func (r *gameRobot) income(*gamePlayed) error {
	p := r.plan
	if len(p.Wares) == 0 {
		return nil
	}
	gains := make([]float64, len(p.Worlds))
	if err := r.crew.each(len(gains), func(t *gameTab, i int) error {
		var m levelPlayed
		if err := t.ask(r.with(nil)+fmt.Sprintf("TRY.level(%d, 12, 900)", i), gamePlayTime, &m); err != nil {
			return err
		}
		if gains[i] = m.Got; m.Got == 0 {
			gains[i] = 25
		}
		if slices.ContainsFunc(p.allBosses(), func(b *gameBoss) bool { return b.World == p.Worlds[i].ID }) {
			gains[i] += float64(14 + 2*i)
		}
		return nil
	}); err != nil {
		return err
	}
	var prices []int
	for _, w := range p.Wares {
		prices = append(prices, w.Price)
	}
	slices.Sort(prices)
	before, sum := gains[:max(1, len(gains)-1)], 0.0 // after the last world there's no shop
	for _, g := range before {
		sum += g
	}
	if !r.tune.hand["price"] {
		r.tune.price = math.Round(max(.2, sum/float64(len(before))/(1.9*float64(prices[len(prices)/2])))*1000) / 1000
	}
	return r.crew.with(func(t *gameTab) error {
		return t.ask(r.with(nil)+"TRY.kits("+jsArg(gains)+")", gamePlayTime, &r.kits)
	})
}

// levels makes every world as hard as it may be, and its boss.
func (r *gameRobot) levels(*gamePlayed) error {
	return r.crew.each(len(r.plan.Worlds), func(t *gameTab, i int) error {
		if err := r.level(t, i); err != nil {
			return err
		}
		return r.fight(t, i)
	})
}

func (r *gameRobot) level(t *gameTab, i int) error {
	type seen struct{ hard, past float64 }
	var all []seen
	h, kit, w := r.tune.hard[i], jsArg(r.kits[i]), r.plan.Worlds[i]
	set, enough := r.tune.hand["hard:"+w.ID], .88
	if set {
		if enough = .5; !r.plan.newIn(w.ID) {
			return nil
		}
	}
	for k := range 5 {
		var m levelPlayed
		if err := t.ask(r.with(func(t *gameTune) { t.hard[i] = h })+fmt.Sprintf("TRY.level(%d, %d, %d, %s)", i, gameLevels, k*gameLevels, kit), gamePlayTime, &m); err != nil {
			return err
		}
		all = append(all, seen{h, m.Past})
		r.mu.Lock()
		for key, hurt := range m.HurtBy { // one that hits nearly everybody it meets is made slower, wherever it lives
			if id, ok := strings.CutPrefix(key, "monster-"); ok && m.Met[id] >= 5 && hurt/m.Met[id] > .35 && !r.tune.hand["slow:"+id] {
				was, there := r.tune.slow[id]
				if !there {
					was = 1
				}
				r.tune.slow[id] = round2(max(.6, was*.85))
			}
		}
		r.mu.Unlock()
		if m.Past < enough*m.Of {
			h *= .88
		} else if !set && m.Past == m.Of && m.Hearts >= .7*float64(3+r.kits[i]["heart"]) && h < 1.8 {
			h *= 1.13
		} else {
			break
		}
		if r.late() {
			break
		}
	}
	if set && len(all) == 1 { // as it was, somebody still gets past it
		return nil
	}
	best, least := 0.0, h
	for _, s := range all {
		least = min(least, s.hard*.88)
		if s.past >= enough*float64(gameLevels) {
			best = max(best, s.hard)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tune.hard[i] = round2(best); best == 0 {
		r.tune.hard[i] = round2(least)
	}
	if set {
		r.eased = append(r.eased, w.Name)
	}
	return nil
}

// newIn is whether anybody new lives in a world, or it's new itself.
func (p *gamePlan) newIn(world string) bool {
	w := p.world(world)
	return w != nil && w.isNew || slices.ContainsFunc(p.Monsters, func(m *gameMonster) bool { return m.isNew && slices.Contains(m.Worlds, world) }) ||
		slices.ContainsFunc(p.allBosses(), func(b *gameBoss) bool { return b.isNew && b.World == world })
}

// fight sets what the boss of a world takes, and how quick it is.
func (r *gameRobot) fight(t *gameTab, i int) error {
	all := r.plan.allBosses()
	at := slices.IndexFunc(all, func(b *gameBoss) bool {
		return b.World == r.plan.Worlds[i].ID || b.World == "" && i == len(r.plan.Worlds)-1
	})
	if at < 0 {
		return nil
	}
	b, kit := all[at], jsArg(r.kits[i])
	if r.tune.hand["boss:"+b.ID] {
		return nil
	}
	want := 8.0 // about how many seconds it takes
	switch {
	case i == len(r.plan.Worlds)-1 && len(all) == 1:
		want = 20
	case i == len(r.plan.Worlds)-1:
		want = 17
	case !b.isNew:
		want = 12
	}
	var m fightPlayed
	if err := t.ask(r.with(nil)+fmt.Sprintf("TRY.bossrate(%d, %s)", i, kit), gamePlayTime, &m); err != nil {
		return err
	}
	rate := m.Rate
	if rate == 0 {
		rate = 3
	}
	now := gameBossTune{HP: math.Round(max(12, rate*want)), Ease: 1}
	for k := range 11 {
		m = fightPlayed{}
		if err := t.ask(r.with(func(t *gameTune) { t.boss[b.ID] = now })+fmt.Sprintf("TRY.bossfight(%d, %d, %s, 1)", i, gameFights, kit), gamePlayTime, &m); err != nil {
			return err
		}
		if m.Won < .88*float64(gameFights) {
			now = gameBossTune{HP: math.Round(max(8, now.HP*.9)), Ease: round2(max(.5, now.Ease*.87))} // rather calmer than over at once
		} else if k < 3 && m.Secs < want*.75 && m.Won == float64(gameFights) {
			now.HP = math.Round(now.HP * 1.25)
		} else {
			break
		}
		if r.late() {
			break
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tune.boss[b.ID] = now
	return nil
}

// whole plays the game from its beginning to its end, and makes easier where too many fall.
func (r *gameRobot) whole(out *gamePlayed) error {
	p, n := r.plan, len(r.plan.Worlds)
	ways := []string{"sensible", "sensible"}
	if len(p.Wares) > 0 {
		ways = append(ways, "nothing", "nothing")
	}
	had, met, fought := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for k := range 4 {
		runs := make([]wholePlayed, len(ways))
		if err := r.crew.each(len(ways), func(t *gameTab, i int) error {
			return t.ask(r.with(nil)+fmt.Sprintf("TRY.whole(%d, \"robot\", %d, %q)", gameWholes, k*20+300*(i%2), ways[i]), gamePlayTime, &runs[i])
		}); err != nil {
			return err
		}
		past := map[string][]float64{}
		for _, way := range []string{"sensible", "nothing"} {
			tries, over := make([]int, n), make([]int, n)
			for i, m := range runs {
				for w, x := range m.Worlds {
					if ways[i] == way && w < n {
						tries[w], over[w] = tries[w]+x.Tries, over[w]+x.Past
					}
				}
			}
			for w := range n {
				rate := 1.0 // nobody came to it: the one before says why
				if tries[w] > 0 {
					rate = round2(float64(over[w]) / float64(tries[w]))
				}
				past[way] = append(past[way], rate)
			}
		}
		out.won, out.of, out.past, out.bare = 0, 0, past["sensible"], nil
		if len(ways) > 2 {
			out.bare = past["nothing"]
		}
		for i, m := range runs {
			if m.Threw != "" {
				return errors.New(m.Threw)
			}
			for _, x := range m.Had {
				had[x] = true
			}
			for _, x := range m.Met {
				met[x] = true
			}
			for _, x := range m.Bosses {
				fought[x] = true
			}
			if ways[i] == "sensible" {
				out.won, out.of, out.middle = out.won+m.Won, out.of+len(m.Runs), m.Middle
			}
		}
		hardest := false
		for w, x := range out.past {
			if x >= .78 {
				continue
			}
			hardest = true
			ease := .92 // the more fall, the more easier it gets
			if x < .4 {
				ease = .8
			} else if x < .6 {
				ease = .86
			}
			if !r.tune.hand["hard:"+p.Worlds[w].ID] {
				r.tune.hard[w] = round2(r.tune.hard[w] * ease)
			}
			for _, b := range p.allBosses() {
				if q, ok := r.tune.boss[b.ID]; ok && b.World == p.Worlds[w].ID && !r.tune.hand["boss:"+b.ID] {
					r.tune.boss[b.ID] = gameBossTune{HP: math.Round(q.HP * (ease - .04)), Ease: round2(max(.5, q.Ease*(ease+.02)))}
				}
			}
		}
		easy := false // whoever buys nothing gets as far: then nobody needs the shop
		if out.bare != nil {
			easy = addUp(out.bare)/float64(n) > addUp(out.past)/float64(n)-.06
		}
		if r.late() || !hardest && !easy {
			break
		}
		if !hardest && k < 3 {
			for i, h := range r.tune.hard {
				if r.tune.hand["hard:"+p.Worlds[i].ID] {
					continue
				}
				r.tune.hard[i] = round2(h * (1 + .1*float64(i)/float64(n)))
			}
		}
	}
	for _, m := range p.Monsters {
		if !met[m.ID] {
			out.unseen = append(out.unseen, m.Name)
		}
	}
	for _, w := range p.Weapons {
		if !had[w.ID] {
			out.unseen = append(out.unseen, w.Name)
		}
	}
	for _, x := range p.Pickups {
		if !had[x.ID] {
			out.unseen = append(out.unseen, x.Name)
		}
	}
	for _, b := range p.allBosses() {
		if !fought[b.ID] {
			out.unseen = append(out.unseen, b.Name)
		}
	}
	return nil
}

func addUp(l []float64) (s float64) {
	for _, x := range l {
		s += x
	}
	return s
}

// rest looks how somebody does who does nothing, how long a picture takes, and what broke in all that.
func (r *gameRobot) rest(out *gamePlayed) error {
	if err := r.crew.with(func(t *gameTab) error {
		var idle wholePlayed
		if err := t.ask(r.with(nil)+`TRY.whole(4, "idle")`, gamePlayTime, &idle); err != nil {
			return err
		}
		if idle.Longest > 25 && !r.tune.hand["hard:"+r.plan.Worlds[0].ID] { // who only stands there must not get far
			r.tune.hard[0] = round2(min(1.9, r.tune.hard[0]*1.1))
		}
		var pace struct{ Ms float64 }
		if err := t.ask(r.with(nil)+"TRY.pace()", gamePlayTime, &pace); err != nil {
			return err
		}
		out.ms = pace.Ms
		return nil
	}); err != nil {
		return err
	}
	return r.broken(out)
}

// broken notes what broke in the tabs.
func (r *gameRobot) broken(out *gamePlayed) error {
	for _, t := range r.crew.all {
		var left struct{ Breaks []gameBroke }
		if err := t.ask("TRY.left()", 10*time.Second, &left); err != nil {
			return err
		}
		for _, b := range left.Breaks {
			if !slices.ContainsFunc(out.broke, func(o gameBroke) bool { return o.Key == b.Key }) {
				out.broke = append(out.broke, b)
			}
		}
	}
	return nil
}

// ---------- the finished page ----------

// gameSizes are the windows it's opened in: a wide one, the chat's, a phone.
var gameSizes = []struct {
	name string
	gameScreen
}{{"a wide window", gameScreen{w: 1400, h: 800, scale: 1}}, {"the chat", gameScreen{w: 900, h: 600, scale: 1}}, {"a phone", gameScreen{w: 390, h: 844, scale: 3, phone: true}}}

// gameOpens opens the finished game as the chat shows it and plays it with real keys, clicks and a finger: does it begin,
// jump, shoot, fill the window; does its shop sell something and let one go on. What's wrong is said, by its window. shot
// gets a picture of each moment, for a test (nil: none).
func gameOpens(ctx context.Context, dir string, shot func(name string, jpeg []byte)) (faults []string, err error) {
	found, errs := make([][]string, len(gameSizes)), make([]error, len(gameSizes))
	var wg sync.WaitGroup
	for i, s := range gameSizes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer hydraNet("the look at the game", &errs[i])
			t, err := gameTabIn(ctx, dir, true)
			if err != nil {
				errs[i] = err
				return
			}
			defer t.close()
			v := &gameVisit{tab: t, scr: s.gameScreen, shot: func(moment string) {
				if shot != nil {
					if b, err := t.picture(0, 0); err == nil {
						shot(s.name+", "+moment, b)
					}
				}
			}}
			errs[i] = v.look()
			for _, f := range v.faults {
				found[i] = append(found[i], "in "+s.name+": "+f)
			}
		}()
	}
	wg.Wait()
	for i := range gameSizes {
		var stuck *gameHangs
		switch {
		case errors.As(errs[i], &stuck):
			faults = append(faults, "in "+gameSizes[i].name+": "+stuck.Error())
		case errs[i] != nil:
			err = errors.Join(err, errs[i])
		}
		faults = append(faults, found[i]...)
	}
	return faults, err
}

const gameShowsNothing, gameNoBegin = "it shows nothing", "it doesn't begin on a tap"

// gameVisit is one look at the finished page.
type gameVisit struct {
	tab    *gameTab
	scr    gameScreen
	shot   func(moment string)
	faults []string
}

func (v *gameVisit) bad(format string, args ...any) {
	v.faults = append(v.faults, fmt.Sprintf(format, args...))
}

// until waits until the page says so. A busy computer takes longer over it: that's not the game's fault.
func (v *gameVisit) until(js string, most time.Duration) (bool, error) {
	for end := time.Now().Add(most); ; {
		ok := false
		if err := v.tab.ask("!!("+js+")", 10*time.Second, &ok); err != nil {
			return false, err
		}
		if ok || time.Now().After(end) {
			return ok, nil
		}
		if err := v.tab.wait(40 * time.Millisecond); err != nil {
			return false, err
		}
	}
}

func (v *gameVisit) look() error {
	t, w, h := v.tab, float64(v.scr.w), float64(v.scr.h)
	if err := t.open("index.html", v.scr); err != nil {
		return err
	}
	if ok, err := v.until(`window.FRAME && FRAME.mode === "title"`, 10*time.Second); err != nil {
		return err
	} else if !ok {
		v.bad(gameShowsNothing)
		v.errors()
		return nil
	}
	if err := t.wait(300 * time.Millisecond); err != nil { // its first pictures
		return err
	}
	v.shot("the start")
	if err := t.tap(w*.5, h*.5, v.scr.phone); err != nil {
		return err
	}
	if ok, err := v.until(`FRAME.mode === "play" && FRAME.run.t > 0`, 6*time.Second); err != nil {
		return err
	} else if !ok {
		v.bad(gameNoBegin)
		v.errors()
		return nil
	}
	hold := func(down bool) error { return t.key("KeyX", down) }
	if v.scr.phone { // the left half jumps, the right one shoots
		if err := t.tap(w*.2, h*.6, true); err != nil {
			return err
		}
		hold = func(down bool) error {
			kind, points := "touchEnd", []any{}
			if down {
				kind, points = "touchStart", []any{map[string]any{"x": w * .8, "y": h * .6}}
			}
			_, err := t.call("Input.dispatchTouchEvent", map[string]any{"type": kind, "touchPoints": points})
			return err
		}
	} else if err := errors.Join(t.key("Space", true), t.wait(120*time.Millisecond), t.key("Space", false)); err != nil {
		return err
	}
	if ok, err := v.until(`FRAME.run.log.includes("jump") || FRAME.mode !== "play"`, 4*time.Second); err != nil {
		return err
	} else if !ok && !v.scr.phone {
		v.bad("the key doesn't jump")
	}
	if err := hold(true); err != nil {
		return err
	}
	if ok, err := v.until(`FRAME.run.fired > 0 || FRAME.run.bullets.length > 0 || FRAME.mode !== "play"`, 5*time.Second); err != nil {
		return err
	} else if !ok {
		v.bad("nothing shoots")
	}
	if err := t.wait(500 * time.Millisecond); err != nil {
		return err
	}
	v.shot("playing")
	if err := hold(false); err != nil {
		return err
	}
	fills := false
	if err := t.ask(`document.querySelector("canvas").getBoundingClientRect().width >= innerWidth - 1`, 10*time.Second, &fills); err != nil {
		return err
	}
	if !fills {
		v.bad("it doesn't fill the width")
	}
	if err := v.shop(); err != nil {
		return err
	}
	v.errors()
	return nil
}

func (v *gameVisit) errors() {
	if broke := v.tab.broke(); len(broke) > 0 {
		v.bad("%s", broke[0])
	}
}

type gameSpot struct {
	X, Y, W float64
	In      bool
}

// spot is where a card or a button of the shop is on the page.
func (v *gameVisit) spot(what string) (s gameSpot, err error) {
	err = v.tab.ask(`(() => { const b = FRAME.lay().`+what+`, c = document.querySelector("canvas"), r = c.getBoundingClientRect(), k = r.width / c.width; return { X: r.left + (b.x + b.w / 2) * k, Y: r.top + (b.y + b.h / 2) * k, W: b.w * k, In: b.x >= 0 && b.x + b.w <= c.width }; })()`, 10*time.Second, &s)
	return s, err
}

func (v *gameVisit) shop() error {
	t := v.tab
	sells := 0
	if err := t.ask(`FRAME.DEEP && FRAME.WARES.length && FRAME.run && FRAME.BOSSES ? (FRAME.run.state = "play", FRAME.run.world = 0, FRAME.run.money = 500, FRAME.run.worlds.length > 1 ? (FRAME.run.past(), FRAME.WARES.length) : 0) : 0`, 10*time.Second, &sells); err != nil || sells == 0 {
		return err
	}
	if ok, err := v.until(`FRAME.mode === "shop"`, 4*time.Second); err != nil {
		return err
	} else if !ok {
		v.bad("the shop doesn't open")
		return nil
	}
	if err := t.wait(650 * time.Millisecond); err != nil { // a tap meant for the game before doesn't buy anything
		return err
	}
	for i := range sells {
		s, err := v.spot(fmt.Sprintf("card(%d)", i))
		if err != nil {
			return err
		}
		if !s.In {
			v.bad("the shop is wider than the picture")
			break
		}
	}
	at := min(1, sells-1)
	if v.scr.phone || v.scr.w < 1000 {
		for _, what := range []string{fmt.Sprintf("card(%d)", at), "buy"} {
			s, err := v.spot(what)
			if err != nil {
				return err
			}
			if err := errors.Join(t.tap(s.X, s.Y, v.scr.phone), t.wait(150*time.Millisecond)); err != nil {
				return err
			}
		}
	} else {
		for _, k := range []string{"ArrowRight", "Space"} {
			if err := errors.Join(t.key(k, true), t.key(k, false), t.wait(80*time.Millisecond)); err != nil {
				return err
			}
		}
	}
	if ok, err := v.until(`FRAME.run.money < 500 && Object.keys(FRAME.run.kit).length > 0`, 3*time.Second); err != nil {
		return err
	} else if !ok {
		v.bad("nothing can be bought")
	}
	v.shot("the shop")
	s, err := v.spot("go")
	if err != nil {
		return err
	}
	if err := t.tap(s.X, s.Y, v.scr.phone); err != nil {
		return err
	}
	if ok, err := v.until(`FRAME.mode === "play" && FRAME.run.world === 1`, 4*time.Second); err != nil {
		return err
	} else if !ok {
		v.bad("it doesn't go on from the shop")
		return nil
	}
	if err := t.wait(400 * time.Millisecond); err != nil {
		return err
	}
	v.shot("the next world")
	return nil
}
