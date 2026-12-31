package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
)

// How Hydra shares a pile of jobs out (hydra_lead.go): whoever is free takes the next one. A job that came to nothing goes
// to another computer. Once nothing waits any more, the quick ones do over what a slow one is still at, and the first
// answer counts. A computer that goes away in the middle gives its job back, one that comes later joins in. All of it as
// the scripts did it in the nights to Dec 27 and 29 2026. And one that says nothing at all for a minute, or that it has to wait,
// holds nobody up: another one does its job as well, and it gets nothing else until it has said something (hydraWord).

// hydraJob is one thing to be made by one computer, in one turn or several.
type hydraJob[T any] struct {
	Key  string                                             // what it's known by in what comes back
	Fit  func(on hydraLane) bool                            // whether a computer may take it; nil: any may
	Do   func(ctx context.Context, on hydraLane) (T, error) // ctx is over when somebody else was quicker, or the run was stopped
	Done func(v T)                                          // told what came of it, once, one job at a time
}

// hydraPool is how a pile is done.
type hydraPool struct {
	Tries  int              // how often a job that comes to nothing is begun; hydraTries when 0
	Alone  bool             // no job is ever at two computers
	Until  time.Time        // what isn't done then is called off
	Over   context.Context  // and what isn't when this is, for whoever sees by itself that it's enough (nil: nobody does)
	Enough float64          // once this share of them is done and nothing waits, whoever is late is called off: 0.9
	Late   float64          // and late is this many times what the middle one took: 2.5 when 0
	Done   func(key string) // told of each that's done, one at a time
}

// Tests shorten these.
var (
	hydraLook   = 2 * time.Second  // how often it's looked who is there
	hydraSecond = 8 * time.Second  // a job is done over once somebody has been at it for this long
	hydraLate   = 25 * time.Second // and nobody is late before this
	hydraGone   = 20 * time.Second // a computer that's away for this long doesn't bring its answer any more
	hydraNobody = 3 * time.Minute  // and when nobody is there who could do what's left, it ends without it after this
	hydraRefuse = 3 * time.Second  // an answer that breaks off sooner was refused: that computer gets nothing for a while,
	hydraRests  = 10 * time.Second // this long, and twice as long each further time
	hydraSilent = time.Minute      // a computer that has said nothing of a prompt for this long is silent,
	hydraLoads  = 3 * time.Minute  // or for this long, as long as its model isn't known to be loaded
)

const (
	hydraTries     = 3 // how often a job is given out,
	hydraMoreTries = 5 // and that many times more while a computer is there that hasn't tried it
	hydraAways     = 6 // and how often because its computer went away
)

// errHydraAway is what an answer ends with whose computer went away, or was needed by its person: it's nobody's fault.
var errHydraAway = errors.New("its computer went away")

// errHydraSilent is why a prompt that nobody else does meanwhile is called off, with another computer free for it.
var errHydraSilent = errors.New("it said nothing")

type hydraRest struct {
	until time.Time
	times int
}

type hydraGo struct {
	on    hydraLane
	at    time.Time
	stop  context.CancelFunc
	word  hydraWord
	quiet bool // its computer is silent about it, as last looked
}

// ---------- a word from whoever has a prompt ----------

// hydraTold is what's heard of a prompt that's out.
type hydraTold int

const (
	hydraAsked hydraTold = iota // it goes out
	hydraMoves                  // something happens: a computer has it now, or goes on with it
	hydraWaits                  // its computer says that it has to wait (stepWaits)
	hydraSpoke                  // a word of the answer, or of the thinking before it
	hydraBack                   // it isn't out any more
)

// hydraWord is what has been heard of a prompt.
type hydraWord struct {
	out   time.Time // since when nothing has come of it; zero once something has
	ready time.Time // since when its model is known to be loaded
	waits bool
}

func (w *hydraWord) told(what hydraTold) {
	switch now := time.Now(); {
	case what == hydraWaits:
		w.waits = true
	case what == hydraAsked, what == hydraMoves && !w.out.IsZero():
		w.out, w.waits = now, false
	case what == hydraMoves:
		w.waits = false
	default:
		w.out, w.waits = time.Time{}, false
	}
}

// silent is whether whoever has it says nothing: for a minute (after), or for as long as loading its model may take while that
// isn't known to be loaded.
func (w *hydraWord) silent(now time.Time, after, loads time.Duration) bool {
	since, most := w.out, after
	if w.ready.IsZero() {
		most = loads
	} else if w.ready.After(since) {
		since = w.ready
	}
	return w.waits || !w.out.IsZero() && now.Sub(since) >= most
}

// loads notes that a computer has its model loaded, once it's so in the list of who is there.
func (w *hydraWord) loads(on hydraLane, lanes []hydraLane) {
	if w.ready.IsZero() && (on.loaded || slices.ContainsFunc(lanes, func(o hydraLane) bool { return o.loaded && o.computer() == on.computer() && o.model == on.model })) {
		w.ready = time.Now()
	}
}

// hydraEar is under what a job's context has whoever is told of its prompts: a func(hydraTold).
type hydraEar struct{}

// tellHydra passes on what an event of a step says of how its computer gets on with it.
func (ev genEvent) tellHydra(tells func(hydraTold)) {
	switch ev.Type {
	case "assigned":
		tells(hydraMoves)
	case "status":
		if strings.HasPrefix(ev.Reason, stepWaits) {
			tells(hydraWaits)
		} else {
			tells(hydraMoves)
		}
	case "delta", "replay":
		if ev.Content+ev.Thinking != "" {
			tells(hydraSpoke)
		}
	}
}

// ---------- the sharing ----------

type hydraWork[T any] struct {
	hydraJob[T]
	tries, aways int
	tried        time.Time // when the last try that counts came to nothing
	not          []string  // the computers it came to nothing on
	goes         []*hydraGo
	done, over   bool
}

// hydraShare has the computers do the jobs, and gives what came of each. What came to nothing isn't in it.
func hydraShare[T any](l *hydraLead, how hydraPool, jobs []hydraJob[T]) map[string]T {
	ctx, stop := context.WithCancel(l.ctx)
	if !how.Until.IsZero() {
		stop()
		ctx, stop = context.WithDeadline(l.ctx, how.Until)
	}
	defer stop()
	p := &hydraSharing[T]{l: l, how: how, ctx: ctx, got: map[string]T{}, at: map[string]bool{}, rests: map[string]hydraRest{}, mute: map[string]bool{},
		silent: hydraSilent, loads: hydraLoads} // (read here: a test puts them back while somebody who was called off is still ending)
	p.change = sync.NewCond(&p.mu)
	if p.how.Tries == 0 {
		p.how.Tries = hydraTries
	}
	if p.how.Late == 0 {
		p.how.Late = 2.5
	}
	for _, j := range jobs {
		p.jobs = append(p.jobs, &hydraWork[T]{hydraJob: j})
	}
	if how.Over != nil {
		defer context.AfterFunc(how.Over, stop)()
	}
	p.run()
	return p.got
}

type hydraSharing[T any] struct {
	l   *hydraLead
	how hydraPool
	ctx context.Context

	mu      sync.Mutex
	change  *sync.Cond
	jobs    []*hydraWork[T]
	lanes   []hydraLane          // who is there, as last looked
	at      map[string]bool      // the lanes somebody works in
	rests   map[string]hydraRest // the computers that refused, or were silent
	mute    map[string]bool      // the ones that owe a word: they get nothing else until then
	silent  time.Duration        // hydraSilent
	loads   time.Duration        // hydraLoads
	took    []time.Duration      // what the jobs that are done took
	got     map[string]T
	telling sync.Mutex
	tells   int // jobs that are done and still being told of (Done)
}

// run has a worker for every lane that's there, and ends when the last job has. It doesn't wait for whoever was called off.
func (p *hydraSharing[T]) run() {
	look := time.NewTicker(hydraLook)
	defer look.Stop()
	over, busy := make(chan struct{}), time.Now() // when somebody was last at one of them
	go func() {
		p.mu.Lock()
		// (the jobs, not the context: run marks them as over itself when that is, and until then an answer may still count)
		for p.tells > 0 || slices.ContainsFunc(p.jobs, func(j *hydraWork[T]) bool { return !j.over }) {
			p.change.Wait()
		}
		p.mu.Unlock()
		close(over)
	}()
	for {
		p.mu.Lock()
		p.lanes = p.l.lanes() // under the lock: else somebody who leaves just now would be back in the list
		for _, on := range p.lanes {
			if k := on.key(); !p.at[k] && !p.overLocked() {
				p.at[k] = true
				go p.work(on)
			}
		}
		p.hearLocked()
		p.lateLocked()
		if slices.ContainsFunc(p.jobs, func(j *hydraWork[T]) bool { return len(j.goes) > 0 }) {
			busy = time.Now()
		} else if time.Since(busy) > hydraNobody {
			for _, j := range p.jobs {
				j.over = true
			}
		}
		p.change.Broadcast()
		p.mu.Unlock()
		select {
		case <-over:
			return
		case <-look.C:
		case <-p.ctx.Done():
			p.mu.Lock()
			for _, j := range p.jobs { // what comes from here on is nobody's any more
				j.over = true
			}
			p.change.Broadcast()
			p.mu.Unlock()
			<-over
			return
		}
	}
}

func (p *hydraSharing[T]) overLocked() bool {
	return p.ctx.Err() != nil || !slices.ContainsFunc(p.jobs, func(j *hydraWork[T]) bool { return !j.over })
}

// work is one lane's: it takes jobs until none is left for it.
func (p *hydraSharing[T]) work(on hydraLane) {
	for {
		j, g, ctx := p.next(on)
		if j == nil {
			return
		}
		var v T
		var err error
		if broke := hydraGuarded("a step", func() { v, err = j.Do(ctx, g.on) }); broke != nil { // hydra_net.go
			err = broke
		}
		g.stop()
		p.ended(j, g, v, err)
	}
}

// next is the first job that waits, else one somebody slower is at. nil once there's nothing more for this lane, or its
// computer is gone: then its place is free for when it's back.
func (p *hydraSharing[T]) next(on hydraLane) (*hydraWork[T], *hydraGo, context.Context) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for !p.overLocked() {
		i := slices.IndexFunc(p.lanes, func(o hydraLane) bool { return o.key() == on.key() })
		if i < 0 {
			break
		}
		on = p.lanes[i] // its model may be another one by now
		var j *hydraWork[T]
		if key := on.computer(); !time.Now().Before(p.rests[key].until) && !(p.mute[key] && p.worksLocked(key)) {
			if j = p.waitsLocked(on); j == nil && !p.how.Alone {
				j = p.slowLocked(on)
			}
		}
		if j != nil {
			if now := p.l.lanes(); !slices.ContainsFunc(now, func(o hydraLane) bool { return o.key() == on.key() && o.model == on.model }) {
				p.lanes = now // an engine its person has just stopped must not be started again for this
				continue
			}
			ctx, stop := context.WithCancel(p.ctx)
			g := &hydraGo{on: on, at: time.Now(), stop: stop}
			g.word.loads(on, nil)
			j.goes = append(j.goes, g)
			return j, g, context.WithValue(ctx, hydraEar{}, func(what hydraTold) { p.told(g, what) })
		}
		p.change.Wait()
	}
	delete(p.at, on.key())
	return nil, nil, nil
}

// told hears how a go's computer gets on with its prompt.
func (p *hydraSharing[T]) told(g *hydraGo, what hydraTold) {
	p.mu.Lock()
	defer p.mu.Unlock()
	key := g.on.computer()
	if what == hydraSpoke && g.word.out.IsZero() && !g.word.waits && !p.mute[key] {
		return // it's writing
	}
	if g.word.told(what); what == hydraSpoke {
		delete(p.mute, key)
		delete(p.rests, key)
	}
	p.quietLocked(g)
	p.change.Broadcast()
}

// quietLocked looks whether a go's computer is silent. One that has just become so owes a word from then on.
func (p *hydraSharing[T]) quietLocked(g *hydraGo) {
	was := g.quiet
	if g.quiet = g.word.silent(time.Now(), p.silent, p.loads); g.quiet && !was {
		p.mute[g.on.computer()] = true
	}
}

// hearLocked looks who is silent. Their jobs wait for somebody else then (waitsLocked).
func (p *hydraSharing[T]) hearLocked() {
	for _, j := range p.jobs {
		for _, g := range j.goes {
			g.word.loads(g.on, p.lanes)
			p.quietLocked(g)
		}
	}
}

// worksLocked is whether a computer is at one of the jobs.
func (p *hydraSharing[T]) worksLocked(computer string) bool {
	return slices.ContainsFunc(p.jobs, func(j *hydraWork[T]) bool {
		return slices.ContainsFunc(j.goes, func(g *hydraGo) bool { return g.on.computer() == computer })
	})
}

func (j *hydraWork[T]) fits(on hydraLane) bool { return j.Fit == nil || j.Fit(on) }

// waitsLocked is the first job nobody is at that this computer may do, or only computers that say nothing. Where one came to
// nothing it isn't tried again as long as there's another computer for it.
func (p *hydraSharing[T]) waitsLocked(on hydraLane) *hydraWork[T] {
	for _, j := range p.jobs {
		if j.over || !j.fits(on) || len(j.goes) > 0 && p.how.Alone ||
			slices.ContainsFunc(j.goes, func(g *hydraGo) bool { return !g.quiet || g.on.computer() == on.computer() }) {
			continue
		}
		if slices.Contains(j.not, on.device) && p.elsewhereLocked(j) {
			continue
		}
		return j
	}
	return nil
}

// elsewhereLocked is whether a computer is there on which a job hasn't come to nothing yet.
func (p *hydraSharing[T]) elsewhereLocked(j *hydraWork[T]) bool {
	return slices.ContainsFunc(p.lanes, func(o hydraLane) bool { return !slices.Contains(j.not, o.device) && j.fits(o) })
}

// slowLocked is a job to do over: the one another computer has been at the longest, by itself, when this one is quicker or
// that one takes much longer than the others did.
func (p *hydraSharing[T]) slowLocked(on hydraLane) (slow *hydraWork[T]) {
	mid := p.middleLocked()
	for _, j := range p.jobs {
		if j.over || len(j.goes) != 1 || !j.fits(on) || slices.Contains(j.not, on.device) {
			continue
		}
		g := j.goes[0]
		if at := time.Since(g.at); g.on.device == on.device || at < hydraSecond || on.speed <= g.on.speed*1.1 && (mid == 0 || at < 2*mid) {
			continue
		}
		if slow == nil || g.at.Before(slow.goes[0].at) {
			slow = j
		}
	}
	return slow
}

func (p *hydraSharing[T]) middleLocked() time.Duration {
	if len(p.took) == 0 {
		return 0
	}
	t := slices.Clone(p.took)
	slices.Sort(t)
	return t[len(t)/2]
}

// lateLocked gives up what's late once enough is done (Enough).
func (p *hydraSharing[T]) lateLocked() {
	if p.how.Enough == 0 || float64(len(p.got)) < p.how.Enough*float64(len(p.jobs)) {
		return
	}
	late := max(time.Duration(p.how.Late*float64(p.middleLocked())), hydraLate)
	for _, j := range p.jobs {
		if j.over || len(j.goes) == 0 { // one that nobody is at isn't late
			continue
		}
		if !slices.ContainsFunc(j.goes, func(g *hydraGo) bool { return time.Since(g.at) < late }) {
			j.over = true
			for _, g := range j.goes {
				g.stop()
			}
		}
	}
}

// ended takes what came of a go.
func (p *hydraSharing[T]) ended(j *hydraWork[T], g *hydraGo, v T, err error) {
	p.mu.Lock()
	j.goes = slices.DeleteFunc(j.goes, func(o *hydraGo) bool { return o == g })
	won := false
	key := g.on.computer()
	others := slices.ContainsFunc(p.lanes, func(o hydraLane) bool { return o.computer() != key })
	if others && p.mute[key] && !p.worksLocked(key) { // nobody waits for its word any more: it may try one after a rest (alone it goes on)
		r := p.rests[key]
		p.rests[key] = hydraRest{until: time.Now().Add(min(p.silent<<min(r.times, 3), hydraNobody*2/3)), times: r.times + 1} // (longer, and the run would end without it: hydraNobody)
	}
	switch {
	case j.over: // somebody else was quicker, or it was given up
	case errors.Is(err, errHydraTold):
		j.over = len(j.goes) == 0 // whoever stopped it doesn't want it: not begun again
	case err == nil:
		delete(p.rests, key)
		won, j.done, j.over = true, true, true
		p.got[j.Key] = v
		p.took = append(p.took, time.Since(g.at))
		p.tells++
		for _, o := range j.goes {
			o.stop()
		}
	case errors.Is(err, errHydraAway) && j.aways < hydraAways:
		j.aways++
		p.lanes = slices.DeleteFunc(slices.Clone(p.lanes), func(o hydraLane) bool { return o.device == g.on.device && o.here == g.on.here }) // until it's looked again who is there
	default:
		if time.Since(g.at) >= hydraRefuse || time.Since(j.tried) >= hydraRests { // refused by everybody in the same moment, it came to nothing once
			j.tries, j.tried = j.tries+1, time.Now()
		}
		if !slices.Contains(j.not, g.on.device) {
			j.not = append(j.not, g.on.device)
		}
		if r := p.rests[key]; time.Since(g.at) < hydraRefuse && !time.Now().Before(r.until) { // several places refused together count once
			p.rests[key] = hydraRest{until: time.Now().Add(min(hydraRests<<min(r.times, 5), 2*time.Minute)), times: r.times + 1}
		}
		p.lanes = p.l.lanes() // an engine its person has stopped isn't there any more: it must not be started again
		if j.tries >= p.how.Tries && len(j.goes) == 0 && (!p.elsewhereLocked(j) || j.tries >= p.how.Tries+hydraMoreTries) {
			j.over = true
		}
	}
	p.change.Broadcast()
	p.mu.Unlock()
	if !won {
		return
	}
	p.telling.Lock()
	_ = hydraGuarded("the end of a step", func() {
		if j.Done != nil {
			j.Done(v)
		}
		if p.how.Done != nil {
			p.how.Done(j.Key)
		}
	})
	p.telling.Unlock()
	p.mu.Lock()
	p.tells--
	p.change.Broadcast()
	p.mu.Unlock()
}
