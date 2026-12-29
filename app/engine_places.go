package main

// Several replies side by side on one engine (Dec 29 2026). A computer takes as many steps at once as it's set to (Steps at
// once), but an engine wrote one reply at a time, and the others only stood in line: measured through the app, one step at a
// time wrote 67 tokens a second, two at once 73 in all, three 68. llama.cpp's server, which runs most engines, has places
// for several: it works on all of them in the same moment, which takes hardly longer than one of them. How many it has it
// says itself (GET /props), and only that counts here, never its version or its command (engine_stretch.go).
//
// A reply has its place on the server until it's done, its tools' time included, as it had all of the server until now. It
// goes on beside others only when the server is up as this reply wants it: the version of its model, the window, the vision
// file. And only when there's room, since the places share one window, and a server whose window is full ends every reply
// on it. So each has some of that window kept for it, what it reads and an answer's room, and takes more as it writes, for as
// long as nobody else has it. One that needs more than there is stops, and is written anew once it has the server to itself. For
// a step of another computer's the hub takes back the words that have gone out (relay.startOver, node.go); an older hub can't,
// and such a step ends there, as at any window's end.
//
// One that's at its tools, or asks its person something, needs its part for nothing meanwhile, and that may take hours: another
// one that comes to the end of its room in the middle of an answer goes on in that. The first takes it again before it goes on,
// or waits for it.
//
// Whatever starts a server, stops it, starts it again, moves a chat to another version of its model or sums up its middle
// has the server to itself meanwhile. Who came first goes first, so nobody who needs that is passed by for ever; one that
// was on the server and had to get off it stands where it came. But the person at this computer is waiting: a step for another
// computer never goes on beside a reply of this one's own, which would be written more slowly for it, and one that waits lets
// those by for a while (placePassed).

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// placeAnswer is the least that's kept for an answer, its thinking included, beside others: a page or a story takes about
	// that. One that's held to less has less kept; one that thinks deeply (growRoom), or whose asker counted on more
	// (engineRun.Answer), has more.
	placeAnswer = 16384
	placeSpare  = 512  // left between what a reply takes, as Chimera counts it, and what's kept for it
	placeStep   = 2048 // how much more it gets at a time as it writes on
)

// placeWeighs is how long a server may take to say what it holds as an answer begins beside others.
const placeWeighs = 2 * time.Second

// placePassed is for how long replies of this computer's own may go before a step for another computer that waits: until others
// of its own are done, say, or for want of room. After that they stand behind it. A variable, for tests.
var placePassed = 2 * time.Minute

// places is who is on an engine's server, or on the one of its model's versions that's up, and who waits for it.
type places struct {
	mu   *sync.Mutex // the engines' own: who is on a server and what it's like are looked at together
	on   []*seat
	line []*seat // in the order they came
	came int     // how many have, so far
	pool int     // the tokens those on it share

	asked    atomic.Int32  // the requests it's at now
	since    time.Time     // when there came to be two of them
	together time.Duration // and for how long there have been, before that
}

// seat is a reply's place there.
type seat struct {
	at   *places
	lent bool   // for another computer
	id   string // the engine it's on, or asks for
	end  func() // ends the reply: its server has died

	no    int  // which it was to come
	alone bool // nobody else may come on for now
	room  int  // the tokens that are kept for it
	reads int  // and what it's asked takes of them, before its answer
	takes int  // what it takes by now, as far as that has been counted (0: its server isn't asked for it)
	rests bool // its last request is over, and it says what the next one takes before that (keep): it's at its tools, or asks its person something

	say   func(short bool) // tells that it waits (join)
	again func() error     // has its server up again, once others have had that: another version of its model may have been started, or it has died

	// While it stands in line: what the server that's up has for it beside the others, nil for one that has to be alone. Asked
	// with mu held.
	plan  func() company
	since time.Time
	short bool          // there would be a place, but no room
	let   chan struct{} // closed as it's let on
	news  chan struct{} // short has changed
}

// company is what a server has for a reply beside others: how many it takes at once (under two: one at a time), the tokens
// they share, and how many of those this one wants kept.
type company struct{ most, pool, wants int }

// join waits until s may go on the server: beside others, as plan has it, or by itself (s.alone). say is told that it waits,
// and whether that's for want of room.
func (p *places) join(ctx context.Context, s *seat, plan func() company, say func(short bool)) error {
	p.mu.Lock()
	p.came++
	s.at, s.no, s.say = p, p.came, say
	p.standLocked(s, plan)
	p.nextLocked()
	p.mu.Unlock()
	return p.wait(ctx, s, say)
}

// leave gets s off the server, or out of the line.
func (p *places) leave(s *seat) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.offLocked(s)
	p.nextLocked()
}

// keep has room for what's next kept for s, and lets others on again. It says whether s stayed: when there isn't as much as
// now says it wants, or somebody who came before it waits, it gets off, and waits for its turn as plan has it. Others may
// have had the server meanwhile.
func (p *places) keep(ctx context.Context, s *seat, now company, plan func() company, say func(short bool)) (stayed bool, err error) {
	p.mu.Lock()
	if now.pool > 0 {
		p.pool = now.pool
	}
	if !p.olderLocked(s) && (len(p.on) == 1 || now.wants-s.room <= p.pool-p.keptLocked()) {
		s.alone, s.room, s.rests = false, now.wants, false
		p.nextLocked()
		p.mu.Unlock()
		return true, nil
	}
	return false, p.backLocked(ctx, s, plan, say)
}

// solo has s on the server by itself, once the others are off it, or beside them once plan says that will do (nil: never). It
// says whether s stayed, as keep does.
func (p *places) solo(ctx context.Context, s *seat, plan func() company, say func(short bool)) (stayed bool, err error) {
	p.mu.Lock()
	if len(p.on) == 1 && p.on[0] == s && !p.olderLocked(s) {
		s.alone = true
		p.mu.Unlock()
		return true, nil
	}
	return false, p.backLocked(ctx, s, plan, say)
}

// share lets others on beside s again, with room tokens kept for it.
func (p *places) share(s *seat, room int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s.alone, s.room, s.rests = false, room, false
	p.nextLocked()
}

// backLocked gets s off the server and in line where it came, and waits until it's let on again. It unlocks mu.
func (p *places) backLocked(ctx context.Context, s *seat, plan func() company, say func(short bool)) error {
	p.offLocked(s)
	p.standLocked(s, plan)
	p.nextLocked()
	p.mu.Unlock()
	return p.wait(ctx, s, say)
}

func (p *places) offLocked(s *seat) {
	it := func(o *seat) bool { return o == s }
	p.on, p.line = slices.DeleteFunc(p.on, it), slices.DeleteFunc(p.line, it)
	s.alone = false
}

func (p *places) standLocked(s *seat, plan func() company) {
	s.rests = false
	s.plan, s.since, s.short, s.let, s.news = plan, time.Now(), false, make(chan struct{}), make(chan struct{}, 1)
	i := 0
	for i < len(p.line) && p.line[i].no < s.no {
		i++
	}
	p.line = slices.Insert(p.line, i, s)
}

func (p *places) wait(ctx context.Context, s *seat, say func(short bool)) error {
	for told, was := false, false; ; {
		select {
		case <-s.let: // as it came, mostly
			return nil
		default:
		}
		p.mu.Lock()
		short := s.short
		p.mu.Unlock()
		if !told || short != was {
			say(short)
			told, was = true, short
		}
		select {
		case <-s.let:
			return nil
		case <-s.news:
		case <-ctx.Done():
			p.leave(s)
			return ctx.Err()
		}
	}
}

// nextLocked lets on whoever may go now, in the order they came. Nobody goes before one that can't yet, but for this: a step for
// another computer that waits, for whatever reason, lets replies of this computer's own by for a while.
func (p *places) nextLocked() {
	stands := false // such a step does: those that came after it don't go before it
	for i := 0; i < len(p.line); {
		s := p.line[i]
		was := s.short
		if stands && s.lent {
			s.short = false
		} else if p.letsLocked(s) {
			p.line = slices.Delete(p.line, i, i+1)
			p.on = append(p.on, s)
			close(s.let)
			continue
		}
		if s.short != was {
			select {
			case s.news <- struct{}{}:
			default:
			}
		}
		if !s.lent || time.Since(s.since) > placePassed {
			return
		}
		stands = true
		i++
	}
}

// letsLocked says whether s may go on the server now, and has it as it's to be there.
func (p *places) letsLocked(s *seat) bool {
	s.short = false
	if len(p.on) == 0 { // whatever it needs of the server it can do
		s.alone = true
		return true
	}
	if p.on[0].alone || s.plan == nil {
		return false
	}
	c := s.plan()
	if len(p.on) >= c.most || s.lent && p.oursLocked() {
		return false
	}
	if p.pool = c.pool; c.wants > p.pool-p.keptLocked() {
		s.short = true
		return false
	}
	s.alone, s.room = false, c.wants
	return true
}

// olderLocked says whether somebody waits who came before s. A step for another computer is nobody that a reply of this
// computer's own gets off the server for.
func (p *places) olderLocked(s *seat) bool {
	return slices.ContainsFunc(p.line, func(o *seat) bool { return o.no < s.no && (!o.lent || s.lent) })
}

// oursLocked says whether a reply of this computer's own is on the server.
func (p *places) oursLocked() bool {
	return slices.ContainsFunc(p.on, func(s *seat) bool { return !s.lent })
}

func (p *places) keptLocked() (n int) {
	for _, s := range p.on {
		n += s.room
	}
	return n
}

// moreLocked keeps as many more tokens for s as it wants, or as there are: what nobody has, and then, since s is in the middle of
// something, what's kept for others that rest. Those take it again when they're done with their tools, or wait for it. (A server
// lets go of what it still holds of such a chat when it needs the room, and reads it again.) A step for another computer takes
// nothing from a reply of this computer's own. With nobody else at work s goes on as one by itself does, to its window's end.
func (p *places) moreLocked(s *seat, wants int) {
	free, work := max(p.pool-p.keptLocked(), 0), false
	for _, o := range p.on {
		switch {
		case o == s:
		case o.rests && (o.lent || !s.lent):
			n := min(o.room, max(wants-free, 0))
			o.room -= n
			free += n
		default:
			work = true
		}
	}
	if work {
		wants = min(wants, free)
	}
	s.room += wants
}

// more is told how many tokens the reply has written, and says whether it may go on: past what's kept for it, it gets of what
// nobody has, or needs just now.
func (s *seat) more(wrote int) bool {
	takes := s.reads + wrote
	wants := takes + placeSpare
	if s.alone || wants <= s.room && takes < s.takes+placeSpare/4 {
		return true
	}
	p := s.at
	p.mu.Lock()
	defer p.mu.Unlock()
	if s.takes = takes; wants <= s.room {
		return true
	}
	p.moreLocked(s, max(wants-s.room, placeStep))
	return wants <= s.room
}

// aside is for something the server is asked for s beside its rounds, which takes that many tokens and as many as most for its
// answer: as many are kept for it as there are. It says whether that will do.
func (s *seat) aside(takes, most int) bool {
	p := s.at
	p.mu.Lock()
	defer p.mu.Unlock()
	s.reads, s.rests = takes, false
	wants := takes + placeSpare + most
	if wants > s.room {
		p.moreLocked(s, wants-s.room)
	}
	return wants <= s.room
}

// setAside is aside, once the others are off the server when they leave too little room for it.
func (s *seat) setAside(ctx context.Context, takes, most int) error {
	if s.aside(takes, most) {
		return nil
	}
	stayed, err := s.at.solo(ctx, s, nil, s.say)
	if err == nil && !stayed && s.again != nil {
		err = s.again()
	}
	if err != nil {
		return err
	}
	s.aside(takes, most)
	return nil
}

// notAside is why nothing could be asked aside, for who's told.
func notAside(ctx context.Context, err error) string {
	if ctx.Err() != nil {
		return "it was stopped"
	}
	return err.Error()
}

// asks notes that the server is asked something for s. What it gives back is told when that's over, and says for how long the
// server was at something else as well: how fast it was then says nothing of how fast it is.
func (s *seat) asks() (over func() time.Duration) {
	p := s.at
	p.mu.Lock()
	defer p.mu.Unlock()
	before := p.togetherLocked()
	if p.asked.Add(1) == 2 {
		p.since = time.Now()
	}
	s.takes, s.rests = s.reads, false
	return func() time.Duration {
		p.mu.Lock()
		defer p.mu.Unlock()
		s.takes, s.rests = 0, true
		all := p.togetherLocked()
		if p.asked.Add(-1) == 1 {
			p.together = all
		}
		return all - before
	}
}

func (p *places) togetherLocked() time.Duration {
	if p.asked.Load() > 1 {
		return p.together + time.Since(p.since)
	}
	return p.together
}

// weigh is told what the server holds, by its own count, as it has read what it was asked for s: Chimera goes by a text's length,
// and one full of figures takes far more. What there is more than was counted is put down to s, whose text is the newest there, and
// as much more is kept for it, as far as there is. Also when nobody is beside it yet: whoever comes is let on by that.
func (s *seat) weigh(holds int) {
	p := s.at
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, o := range p.on {
		holds -= o.takes
	}
	if holds <= placeSpare {
		return
	}
	s.reads += holds
	if len(p.on) > 1 {
		holds = min(holds, max(p.pool-p.keptLocked(), 0))
	}
	s.room += holds
}

// beside is how many replies the server is at now, s among them (0: only s).
func (s *seat) beside() int {
	if n := int(s.at.asked.Load()); n > 1 {
		return n
	}
	return 0
}

// ---------- the engines' ----------

// placesLocked is who is on engine id's server and waits for it (with m.mu held): the same for the versions of one model, which
// run one at a time (engine_ladder.go).
func (m *EngineManager) placesLocked(id string) *places {
	if _, ok := ollamaEngineModel(id); ok {
		return &places{mu: &m.mu} // Ollama has its replies wait their turn by itself
	}
	key := "engine:" + id
	for _, s := range m.specs {
		if s.ID == id {
			if k := familyKey(s); k != "" {
				key = k
			}
		}
	}
	p := m.places[key]
	if p == nil {
		p = &places{mu: &m.mu}
		m.places[key] = p
	}
	return p
}

// toldPlaces is what an engine's server said of its places when it last started, with that command.
type toldPlaces struct {
	places  int
	shares  bool // they share its window
	command string
}

func (e *engine) tells() toldPlaces {
	return toldPlaces{places: e.slots, shares: e.slots > 1 && e.pool < e.slots*e.ctx, command: strings.Join(e.spec.Command, " ")}
}

// placesViewLocked is what the page shows of that (EngineView; with m.mu held), and how many replies are on engine e's server now.
func (m *EngineManager) placesViewLocked(e *engine, s EngineSpec) (places int, shares bool, writes int) {
	if s.onePlace() {
		return 1, false, 0
	}
	if e.told.command == strings.Join(s.Command, " ") {
		places, shares = e.told.places, e.told.shares
	}
	for _, o := range m.placesLocked(s.ID).on {
		if o.id == s.ID && e.status == "ready" {
			writes++
		}
	}
	if writes < 2 {
		writes = 0
	}
	return places, shares, writes
}

// placesChanged looks who may go on a server now that this computer does more steps at once.
func (m *EngineManager) placesChanged() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.places {
		p.nextLocked()
	}
}

// companyLocked is what engine e's server has for a reply that wants so many tokens kept (with m.mu held): as many places as it
// says, and no more than this computer takes steps at once.
func (m *EngineManager) companyLocked(e *engine, wants int) company {
	c := company{most: 1, pool: e.pool, wants: wants}
	if m.app != nil && !e.callingOff {
		c.most = min(max(e.slots, 1), m.app.config().MaxSlots)
	}
	return c
}

// takesSeveral says whether engine e's server may write others beside a reply that's on it.
func (m *EngineManager) takesSeveral(e *engine) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.companyLocked(e, 0).most > 1
}

// upLocked is the version of engine id's model whose server is up with a window of need tokens (with m.mu held), for a reply
// that would go on it beside others rather than wait to have a faster one started. lent: only the versions lent.
func (m *EngineManager) upLocked(id string, lent bool, need int) (*engine, rung) {
	e, ok := m.getLocked(id)
	if !ok {
		return nil, rung{}
	}
	vers, top := m.versionsLocked(id, lent), 0
	if lad := m.ladderLocked(id, lent); len(lad) > 0 {
		top = lad[len(lad)-1].Window
	}
	if e.external && e.status == "ready" { // it keeps the window it has, and its chats stay there
		vers, top = []EngineSpec{e.spec}, m.runningWindowLocked(id)
	}
	for _, s := range vers {
		if w := m.runningWindowLocked(s.ID); w > 0 && w >= need && w <= top {
			return m.engines[s.ID], rung{ID: s.ID, Name: s.Name, Window: w}
		}
	}
	return nil, rung{}
}

// endedLocked ends the replies that were on engine id's server as it died (with m.mu held). Those that only wait for it go on:
// the first of them starts it again.
func (m *EngineManager) endedLocked(id string) {
	for _, p := range m.places {
		for _, s := range p.on {
			if s.id == id {
				s.end()
			}
		}
	}
}

// waitsFor is what's said of a reply that waits for others on an engine to finish, short for want of room beside them.
func waitsFor(name string, short bool) string {
	if short {
		return fmt.Sprintf("Waiting for %s to finish another reply: there isn't room for this one beside it yet…", name)
	}
	return "Waiting for " + name + " to finish another reply…"
}
