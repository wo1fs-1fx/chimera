package main

// Who answers what ask_computer asks (engine_tools_ask.go), since 1.6.3 (Dec 31 2026).
//
// Until then a question went where its model said, and one that named nobody where the network's host sent it. Left to choose, a
// model goes by the names: of four questions one evening two went to the slowest computer there was, for models it had to load
// first, with three quick ones idle that had theirs loaded. And both came to nothing. That computer's log wasn't at hand, but how
// they were asked explains it: with room for 4,096 tokens, their thinking in them. Most models think unless they're told not to.
// That fills a window of 8K, the question itself goes out of it, and they think on: one till it stopped without an answer after
// five minutes, the other till its ten minutes were up.
//
// So:
//
//   - The questions of one step are looked at together. Each goes where its answer is likely to be there first, by what's loaded,
//     how fast it writes and what's going on there. That's a computer for each as long as the free ones aren't far slower than the
//     others, and as many side by side as a computer answers at once; the rest wait for whoever is done first.
//   - A name that the person asked for is kept. One the model has chosen is a wish: another computer that would be done in less
//     than half the time is asked instead, and the model is told so.
//   - Where every computer stays at somebody else's work, a run's say, a question gets in line at the network's host after two minutes
//     and has its turn. Its time begins with that.
//   - A question goes out as a job of start_jobs does: with as little thinking as its model can (job_think.go), with room for a
//     whole answer, and it ends when its window is full.
//   - A computer that says nothing for minutes, breaks off or answers with nothing loses the question to another one, and so does one
//     that stands still for its own person for longer than it had been writing, or till the other one would hardly get it done any
//     more. When only a small model is free, that one has it after two minutes. Whoever a question is called off for is taken from that
//     moment on. When nobody else can have it, it stays where it is: only a computer that says nothing at all, not even that its own
//     person comes first, is given up before the question's time is. When nobody gives a whole answer, the longest there is of one is
//     the answer. Nobody else waits for it meanwhile.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	askTries   = 3      // computers a question is tried on
	askUsual   = 2000.0 // tokens of a usual answer, for who would be done first
	askUnknown = 15.0   // tokens a second, for a model nobody has timed
	askOthers  = 120.0  // seconds that a step of somebody else's is taken for
	askWish    = 30.0   // seconds that a computer the model named may take longer, besides twice as long as the best one
	// What's held against a computer or a model, in seconds, when it's weighed against others: a model smaller than the biggest is
	// asked if it's sooner done by its share of askSize (one of half the size: by a minute); whoever comes free only later, by
	// askQueue, since that's a guess; and askLast is for whoever is asked when there's nobody else: a small model beside a real one,
	// one that has given nothing in this reply before, a computer whose person's own programs need it now.
	askSize  = 120.0
	askQueue = 20.0
	askLast  = 900.0
)

// Tests shorten these.
var (
	askTime   = 10 * time.Minute // for one question, from when a computer first has it; and how long it waits for one
	askTicks  = time.Second      // how often it's looked how they get on
	askNet    = 3 * time.Second  // and how the network stands, while one of them waits for a computer or is in line for one
	askStands = 20 * time.Second // how long a question may stand still for its computer's own person, with another computer free: longer once there's something of an answer (ask)
	askMulls  = 4 * time.Minute  // and how long a model may only think about it, with one free
	askLetsGo = 5 * time.Second  // how long one that was called off is waited for
	askHears  = 2 * time.Second  // and how long the network's word on who is free
)

// Why a computer lost a question.
var (
	errAskLate   = errors.New("its time was up")
	errAskSilent = errors.New("it hadn't said a word")
	errAskStands = errors.New("it stood still for its own person")
	errAskMulled = errors.New("it had only thought")
	errAskLine   = errors.New("it hadn't had it yet, and another computer is free")
)

// askedOthers is what a reply keeps of its questions to other computers.
type askedOthers struct {
	n    int             // how many there were: the page knows each by its number
	mute map[string]bool // the computers, and models of theirs (muteKey), that gave nothing
}

// askOne is one question.
type askOne struct {
	n    int
	task string
	est  int // tokens of it, with what's said before it
	// Whom the call names: a model, by a test for its name (nil: none), and a computer's id. What the person has asked for
	// themselves holds: a model of that name (sureModel), that computer.
	model        string
	names        func(string) bool
	computer     string
	sureModel    func(string) bool
	sureComputer bool
	said         string // what the model is told before the answer: that the computer it named doesn't have the model, say
	over         string // or that somebody else was asked than whom it named ("": they were)

	waits, runs bool
	at          askSeat   // who has it, while it runs,
	next        askSeat   // and whom it has been called off for, till it's let go there (leaves)
	whom        string    // that computer's name, and its model's, as the host gave it out ("": not yet)
	ran         string    //
	since       time.Time // when that one was asked, or got it, and when the first one did
	first       time.Time
	not, left   map[string]bool // computers where nothing came of it, and those whose line it has left (inLineLocked)
	nobody      bool            // there's none that could have it
	tries       []askTry
}

// askSeat is a computer with the model that would answer there. The zero one is whoever the network's host picks.
type askSeat struct {
	d      DeviceView
	m      ModelInfo
	starts float64 // in how many seconds it could begin (0: now),
	takes  float64 // how long it's at it then, its model's loading with it,
	held   float64 // and what's held against it
}

func (s askSeat) score() float64 { return s.starts + s.takes + s.held }

// askTry is what came of asking one computer.
type askTry struct {
	device, owner, model string
	took                 time.Duration
	text                 string // its answer ("": none)
	cut                  string // why that isn't whole ("": it is), or what there is of one (part)
	why                  string // and why there's none, in words that go after its name
	part                 string // what there was of one when it ended early ("": text is whole): better than nothing, once nobody else can have the question
	final                genEvent
	reached              bool // a computer had it
	silent               bool // and never said a word
	lost                 bool // its network lost it, so that computer may be asked again
	moves                bool // it was called off for another computer, which has the question next
	line                 bool // no computer had it: it was in line at the network's host for one till then
}

// askRound is the questions of one step, and who has them.
type askRound struct {
	app     *App
	me      string // whose computers' owner goes unsaid
	private bool   // only that owner's are asked
	purpose string
	say     func(string) // the reply's status line
	tell    func(genEvent)
	mute    map[string]bool // askedOthers.mute

	mu    sync.Mutex
	open  bool // all of the step's questions are in
	asks  []*askOne
	seen  []askSeen     // who lent when they were handed out
	news  chan struct{} // closed when something has changed
	came  time.Time     // when a computer was last done with one
	began time.Time
	line  string // what the status line says
	stop  chan struct{}
	over  chan struct{}
}

// askSeen is a computer that lent when a step's questions were handed out, and since when it doesn't any more (zero: it does).
type askSeen struct {
	d    DeviceView
	gone time.Time
}

func (ts *toolSet) newAskRound(say func(string)) *askRound {
	if ts.others == nil {
		ts.others = &askedOthers{mute: map[string]bool{}}
	}
	r := &askRound{app: ts.app, private: ts.private, purpose: "A job " + ts.engine + " handed over", say: say, tell: ts.tell, mute: ts.others.mute, news: make(chan struct{})}
	if ts.app != nil {
		r.me = ts.app.config().Owner
	}
	return r
}

// ---------- who can be asked ----------

// lenders is the computers that can be asked now, as this one last saw the network.
func (r *askRound) lenders() []DeviceView {
	return slices.DeleteFunc(slices.Clone(jobLenders(r.app)), func(d DeviceView) bool { return r.private && !sameOwner(d.Owner, r.me) || d.holdsLayers() })
}

// look asks the network how it stands now. When it doesn't say so soon, it's as last heard: Stop mustn't wait for it.
func (r *askRound) look() {
	if r.app == nil || r.app.node == nil || !r.app.askHub(false) {
		return
	}
	heard := make(chan struct{})
	go func() {
		defer close(heard)
		r.app.node.heartbeat()
	}()
	select {
	case <-heard:
	case <-time.After(askHears):
	}
}

// askable is whether a computer's model can be asked anything.
func askable(d DeviceView, m ModelInfo) bool {
	return m.ForChat() && m.Remote == "" && m.Fault == "" && m.Fits != "too_big" && (d.OllamaOK || m.Engine)
}

// askSecs is about how long a computer's model is at a question of est tokens, beside so many others there. Two at once are
// hardly sooner done than one after the other, so a free computer goes first unless it takes twice as long.
func askSecs(d DeviceView, m ModelInfo, est, beside int, pace *JobPaceStore) float64 {
	secs := askUsual/askSpeed(d, m, pace)*float64(1+beside) + loadSecs(m)
	if m.ReadS > 0 {
		secs += float64(est) / m.ReadS
	}
	if m.Fits == "tight" {
		secs += workerTightCost
	}
	return slowedBy(secs, d.Elsewhere)
}

func askSpeed(d DeviceView, m ModelInfo, pace *JobPaceStore) float64 {
	speed := pace.speed(d, m)
	if was, slow := pace.slowNow(d, m); slow {
		speed = cmp.Or(was.SlowTokS, speed/4)
	}
	if speed <= 0 {
		return askUnknown
	}
	return speed
}

// askTop is the size of the biggest of these models (of) that writes fast enough to be waited for: beside that one others are small.
func askTop(ds []DeviceView, pace *JobPaceStore, of func(DeviceView, ModelInfo) bool) (top float64) {
	for _, slow := range []bool{false, true} {
		for _, d := range ds {
			for _, m := range d.Models {
				if askable(d, m) && of(d, m) && (slow || askSpeed(d, m, pace) >= askSlow) {
					top = max(top, m.ParamsB)
				}
			}
		}
		if top > 0 {
			break
		}
	}
	return top
}

// askPlaces is when a computer's places come free, in seconds from now and the soonest first, and which models this step's
// questions have at work there.
type askPlaces struct {
	in     []float64
	models []string
}

// outLong is whether this step's questions have been out for two minutes.
func (r *askRound) outLong() bool { return time.Since(r.began) > askTime/5 }

// theirsNow is how many seconds somebody else's step is taken for. How long it has gone on isn't known, and once this step's questions
// have been out for two minutes, a computer that's still at such work may be at a run, whose next step is there at once: any that's
// free goes first then, a slow or a small one too.
func (r *askRound) theirsNow() float64 {
	if r.outLong() {
		return 2 * askLast
	}
	return askOthers
}

// placesLocked is that for each of these computers, where a step of somebody else's is taken for so many seconds. A question that's on
// its way to one has its place there already.
func (r *askRound) placesLocked(ds []DeviceView, theirs float64) map[string]*askPlaces {
	places := map[string]*askPlaces{}
	for _, d := range ds {
		places[d.ID] = r.placesOnLocked(d, theirs)
	}
	for _, q := range r.asks {
		if p := places[q.next.d.ID]; p != nil {
			p.take(q.next)
		}
	}
	return places
}

func (r *askRound) placesOnLocked(d DeviceView, theirs float64) *askPlaces {
	p := &askPlaces{in: make([]float64, max(d.Slots, 1))}
	taken := 0
	for _, q := range r.asks {
		if !q.runs || q.at.d.ID != d.ID {
			continue
		}
		p.models = append(p.models, q.at.m.Name)
		if taken < len(p.in) {
			been := time.Since(q.since).Seconds()
			p.in[taken] = max(q.at.takes-been, q.at.takes/4, been/2) // the longer it takes, the longer it may take still
			if q.at.starts > 0 && q.inLineLocked() {
				p.in[taken] = theirs + q.at.takes // somebody else's step is before it
			}
		}
		taken++
	}
	for ; taken < min(d.Busy, len(p.in)); taken++ {
		p.in[taken] = theirs
	}
	slices.Sort(p.in)
	return p
}

// begins is in how many seconds model m could begin there, and beside how many others it would write. One that has to be loaded
// waits for all that's going on there: seldom do two models have room beside each other.
func (p *askPlaces) begins(m ModelInfo) (secs float64, beside int) {
	at, same := len(p.in)-1, !slices.ContainsFunc(p.models, func(n string) bool { return normModel(n) != normModel(m.Name) })
	if same && (m.Loaded || len(p.models) > 0) {
		if at = 0; m.Places > 0 {
			at = max(len(p.in)-m.Places, 0)
		}
	}
	secs = p.in[at]
	for _, t := range p.in {
		if t > secs {
			beside++
		}
	}
	return secs, beside
}

// take has a question at one of the places.
func (p *askPlaces) take(s askSeat) {
	p.in[0] = s.starts + s.takes
	slices.Sort(p.in)
	p.models = append(p.models, s.m.Name)
}

// wishes is whether a question names a computer's model: by its own name, by its computer's, or by both.
func (q *askOne) wishes(d DeviceView, m ModelInfo) bool {
	return (q.names != nil || q.computer != "") && (q.names == nil || q.names(m.Name)) && (q.computer == "" || q.computer == d.ID)
}

// pick is who should have a question, now or as soon as it can begin there, and whom it named when that's somebody else.
func (q *askOne) pick(ds []DeviceView, places map[string]*askPlaces, pace *JobPaceStore, mute map[string]bool) (best askSeat, passed *askSeat, ok bool) {
	top, named := askTop(ds, pace, func(_ DeviceView, m ModelInfo) bool { return autoPick(m) }), askTop(ds, pace, q.wishes)
	var wish askSeat
	wished := false
	for _, d := range ds {
		if q.not[d.ID] || q.sureComputer && d.ID != q.computer {
			continue
		}
		for _, m := range d.Models {
			byName := q.names != nil && q.names(m.Name)
			if !askable(d, m) || q.sureModel != nil && !q.sureModel(m.Name) || m.ByNameOnly && !byName || m.CtxMax > 0 && m.CtxMax < q.est+jobRoomLeast {
				continue
			}
			s := askSeat{d: d, m: m}
			beside := 0
			s.starts, beside = places[d.ID].begins(m)
			s.takes = askSecs(d, m, q.est, beside, pace)
			if s.starts > 0 {
				s.held += askQueue
			}
			biggest := top
			if byName { // a small one is asked by its name, but "gemma4" is the 26B rather than the 4B
				biggest = named
			}
			if m.ParamsB > 0 && m.ParamsB < biggest {
				s.held += askSize * (1 - m.ParamsB/biggest)
			}
			for _, last := range []bool{smallModel(m, biggest), mute[d.ID] || mute[muteKey(d, m)] || q.left[d.ID], d.GivesWay} {
				if last {
					s.held += askLast
				}
			}
			if !ok || s.score() < best.score() {
				best, ok = s, true
			}
			if q.wishes(d, m) && (!wished || s.score() < wish.score()) {
				wish, wished = s, true
			}
		}
	}
	switch {
	case !wished:
		return best, nil, ok
	case wish.score() <= best.score() || wish.starts <= 0 && wish.score() <= 2*best.score()+askWish:
		return wish, nil, true
	}
	return best, &wish, true
}

// against is what speaks against a computer and its model, in words that go after the model's name.
func (s askSeat) against(pace *JobPaceStore, mute map[string]bool) string {
	var why []string
	if mute[s.d.ID] || mute[muteKey(s.d, s.m)] {
		why = append(why, "gave no answer earlier in this reply")
	}
	if s.starts > 0 || s.d.GivesWay || s.d.Elsewhere > 0 {
		why = append(why, "is at something else now")
	}
	if loadSecs(s.m) >= 5 {
		why = append(why, "has to be loaded first")
	}
	if askSpeed(s.d, s.m, pace) < askSlow {
		why = append(why, "writes slowly")
	}
	if len(why) == 0 {
		return "would have taken much longer"
	}
	return andList(why)
}

// ---------- handing them out ----------

func (r *askRound) add(q *askOne) {
	r.mu.Lock()
	defer r.mu.Unlock()
	q.waits, q.not, q.left = true, map[string]bool{}, map[string]bool{}
	r.asks = append(r.asks, q)
}

// begin is told that all of the step's questions are in: from now on they're handed out.
func (r *askRound) begin() {
	r.mu.Lock()
	none := len(r.asks) == 0
	r.began = time.Now()
	r.mu.Unlock()
	if none {
		return
	}
	r.look()
	r.mu.Lock()
	r.open = true
	r.handOutLocked()
	r.mu.Unlock()
	r.stop, r.over = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(r.over)
		tick, looked := time.NewTicker(askTicks), time.Now()
		defer tick.Stop()
		for {
			select {
			case <-r.stop:
				return
			case <-tick.C:
			}
			r.mu.Lock()
			waits := slices.ContainsFunc(r.asks, func(q *askOne) bool { return q.waits || q.inLineLocked() })
			r.sayLocked()
			r.mu.Unlock()
			if waits && time.Since(looked) >= askNet {
				r.look()
				looked = time.Now()
				r.mu.Lock()
				r.handOutLocked()
				r.mu.Unlock()
			}
		}
	}()
}

// end is told that all of them are over.
func (r *askRound) end() {
	if r.stop != nil {
		close(r.stop)
		<-r.over
	}
}

// pausedLocked is who has stopped lending since this step's questions went out, and only just now, as long as start_jobs waits for one
// (jobsNoneFor). A computer whose person's own program needs its graphics chip does so, though it goes on with what it has
// (yours.go), and most are back in a moment. ds is who lends now.
func (r *askRound) pausedLocked(ds []DeviceView) (paused []DeviceView) {
	var seen []askSeen
	for _, d := range ds {
		seen = append(seen, askSeen{d: d})
	}
	for _, s := range r.seen {
		if slices.ContainsFunc(ds, func(d DeviceView) bool { return d.ID == s.d.ID }) {
			continue
		}
		if s.gone.IsZero() {
			s.gone = time.Now()
		}
		if time.Since(s.gone) < jobsNoneFor {
			seen, paused = append(seen, s), append(paused, s.d)
		}
	}
	r.seen = seen
	return paused
}

func (r *askRound) changedLocked() {
	close(r.news)
	r.news = make(chan struct{})
}

// handOutLocked gives out the questions that wait, each to whoever would be done with it first: those with a name that the person
// asked for go before the others, then those whose own wish can be had right now. One that would be done sooner behind another
// question than on a computer that's free now waits for that, and one that nobody can have but a computer that has just paused waits
// for that one.
func (r *askRound) handOutLocked() {
	if !r.open {
		return
	}
	var waiting []*askOne
	for _, q := range r.asks {
		if q.waits {
			waiting = append(waiting, q)
		}
	}
	if len(waiting) > 0 {
		ds, pace := r.lenders(), r.app.jobPaceOf()
		paused := r.pausedLocked(ds)
		places := r.placesLocked(slices.Concat(ds, paused), r.theirsNow())
		back := func(q *askOne) bool { // somebody who can have it is, in a moment
			_, _, ok := q.pick(paused, places, pace, r.mute)
			return ok
		}
		for turn := range 3 {
			waiting = slices.DeleteFunc(waiting, func(q *askOne) bool {
				if len(ds) == 0 { // nobody that this computer knows of: the network's host says who can, or why nobody can
					if !back(q) {
						r.giveLocked(q, askSeat{})
					}
					return true
				}
				if turn == 0 && !q.named() {
					return false
				}
				s, passed, ok := q.pick(ds, places, pace, r.mute)
				if turn == 1 && (passed != nil || s.starts > 0 || !ok || q.names == nil && q.computer == "") {
					return false
				}
				if q.nobody = !ok && !back(q); !ok {
					return true
				}
				if places[s.d.ID].take(s); s.starts > 0 {
					return true // it waits for that one
				}
				if passed != nil {
					q.passes(passed.against(pace, r.mute), passed, "the quickest computer that's free")
				}
				r.giveLocked(q, s)
				return true
			})
		}
		if r.outLong() {
			r.lineUpLocked(ds, pace)
		}
	}
	r.sayLocked()
	r.changedLocked()
}

// named is whether the person has asked for whom a question names.
func (q *askOne) named() bool { return q.sureModel != nil || q.sureComputer }

// meant is whether a computer is the one the person has asked for, or has the model that they have.
func (q *askOne) meant(d DeviceView) bool {
	return (!q.sureComputer || d.ID == q.computer) && (q.sureModel == nil || slices.ContainsFunc(d.Models, func(m ModelInfo) bool { return q.sureModel(m.Name) }))
}

// wish is whom a question names, as its model wrote it, and the beginning of what's to be said of that.
func (q *askOne) wish(s *askSeat) string {
	switch {
	case q.names == nil:
		return s.d.Name + ". Its " + s.m.Name
	case q.computer == "":
		return s.m.Name + ". It"
	}
	return s.m.Name + " on " + s.d.Name + ". It"
}

// passes notes, for its model, that somebody else is asked than whom a question named, and why.
func (q *askOne) passes(why string, wish *askSeat, who string) {
	q.over = fmt.Sprintf("[Chimera: you named %s %s, so %s was asked. If you say who wrote this, name the one below.]\n", q.wish(wish), why, who)
}

// lineUpLocked is for the questions that still wait after two minutes, since nobody is free: they go to a computer that's at somebody
// else's step all the same, to be next in line there. A run sends its next step the moment one ends, so this computer, which looks
// every three seconds, never sees such a one free, but the network's host gives out what has waited longest. One goes where it's
// likely done first, and stays out of line when that's behind another question of this step. So there's one in line at a time.
func (r *askRound) lineUpLocked(ds []DeviceView, pace *JobPaceStore) {
	places := r.placesLocked(ds, askOthers)
	for _, named := range []bool{true, false} {
		for _, q := range r.asks {
			if !q.waits || q.nobody || q.named() != named {
				continue
			}
			s, passed, ok := q.pick(ds, places, pace, r.mute)
			if !ok { // whoever could have it has just paused
				continue
			}
			if places[s.d.ID].take(s); slices.ContainsFunc(r.asks, func(o *askOne) bool { return o.runs && o.at.d.ID == s.d.ID }) {
				continue
			}
			if passed != nil {
				q.passes(passed.against(pace, r.mute), passed, "the quickest computer")
			}
			r.giveLocked(q, s)
		}
	}
}

// inLineLocked is whether the computer that a question went to hasn't got it from the network's host yet.
func (q *askOne) inLineLocked() bool { return q.runs && q.whom == "" && q.ran == "" }

func (r *askRound) giveLocked(q *askOne, s askSeat) {
	q.waits, q.runs, q.nobody, q.at, q.since = false, true, false, s, time.Now()
	q.whom, q.ran = "", ""
	if q.first.IsZero() {
		q.first = q.since
	}
	if q.wishes(s.d, s.m) { // whom it named after all: that one came free, or the other one gave nothing
		q.over = ""
	}
}

// mayMove is whether a question that so many computers have had, the first one from then on, may go to one more: in less than half of
// its time hardly anybody would get it done.
func mayMove(tries int, first time.Time) bool {
	return tries < askTries && time.Since(first) < askTime/2
}

// elsewhere is whether another computer could begin a question right now that has been held up for so long where it is.
func (r *askRound) elsewhere(q *askOne, held time.Duration) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.freeLocked(q, held)
	return ok
}

// leaves is that too, for a question that's called off then: the computer is its own from this very moment on. Two questions that stood
// still at one computer were both called off for the only one that was free, and the second had lost its place for nothing.
func (r *askRound) leaves(q *askOne, held time.Duration) (ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	q.next, ok = r.freeLocked(q, held)
	return ok
}

// freeLocked is the computer that could begin a question right now, other than the one that has it. One that the step's next question
// gets in a moment isn't free: whoever is on its way to a computer goes first, then who waits for one, then those in line, in their
// order. One of the last to be asked (askLast) counts only after two minutes: a small model doesn't take over because a big one pauses
// for half a minute, nor does a computer that has given nothing in this reply. After that either is better than waiting till the
// question's time is up.
func (r *askRound) freeLocked(q *askOne, held time.Duration) (askSeat, bool) {
	ds, pace := r.lenders(), r.app.jobPaceOf()
	places := r.placesLocked(ds, r.theirsNow())
	after := false
	for _, w := range r.asks {
		if w == q {
			after = q.inLineLocked()
		} else if w.waits || w.inLineLocked() && !after {
			if s, _, ok := w.pick(ds, places, pace, r.mute); ok {
				places[s.d.ID].take(s)
			}
		}
	}
	o := *q
	o.not = map[string]bool{q.at.d.ID: true}
	for id := range q.not {
		o.not[id] = true
	}
	s, _, ok := o.pick(ds, places, pace, r.mute)
	if !ok || s.starts > 0 || s.held >= askLast && held <= askTime/5 {
		return askSeat{}, false
	}
	return s, true
}

// answer has a question answered, and comes back when it is, when nobody can, or when the reply was stopped (ctx): what came of
// it is in its tries.
func (r *askRound) answer(ctx context.Context, q *askOne) {
	defer func() {
		r.mu.Lock()
		q.runs, q.waits, q.next = false, false, askSeat{} // also when this breaks off
		r.mu.Unlock()
		q.takePart()
		r.tell(genEvent{Type: "asking", Asking: &askNow{ID: q.n, Over: true}})
	}()
	for {
		s, ok := r.turn(ctx, q)
		if !ok {
			r.freed(ctx, q, false)
			return
		}
		t := r.ask(ctx, q, s)
		r.mu.Lock()
		if !t.line { // (else nobody was asked)
			q.tries = append(q.tries, t)
		}
		again := ctx.Err() == nil && t.text == "" && r.againLocked(q, s, t)
		r.mu.Unlock()
		if r.freed(ctx, q, again); !again {
			return
		}
	}
}

// takePart makes an answer of what there was of one, when nobody has given a whole one: the longest there is, whoever wrote it. One
// that another computer had only just begun when the time was up doesn't push out the many words of the first.
func (q *askOne) takePart() {
	n, most := len(q.tries), -1
	if n == 0 || q.tries[n-1].text != "" && q.tries[n-1].part == "" {
		return
	}
	for i, t := range q.tries {
		if t.part != "" && (most < 0 || len(t.part) >= len(q.tries[most].part)) {
			most = i
		}
	}
	if most >= 0 {
		t := q.tries[most]
		t.text = t.part
		q.tries = append(slices.Delete(q.tries, most, most+1), t)
	}
}

// freed is told that nobody is at a question any more, and whether it waits for another computer now. The one that had it may
// have the next.
func (r *askRound) freed(ctx context.Context, q *askOne, again bool) {
	r.mu.Lock()
	q.runs, q.waits, q.next, r.came = false, again, askSeat{}, time.Now()
	waits := slices.ContainsFunc(r.asks, func(o *askOne) bool { return o.waits })
	r.mu.Unlock()
	if waits && ctx.Err() == nil {
		r.look() // until it's asked, the network still counts it as busy
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if ctx.Err() == nil {
		r.handOutLocked()
	}
}

// againLocked is whether another computer is to have a question that nothing came of. The one that had it is out of it, unless its
// network lost it.
func (r *askRound) againLocked(q *askOne, s askSeat, t askTry) bool {
	if t.line { // that computer is none the worse for it, but this question goes back there last
		q.left[s.d.ID] = true
		return t.moves
	}
	if s.d.ID != "" && !t.lost {
		q.not[s.d.ID] = true
		if t.silent {
			r.mute[s.d.ID] = true
		} else if t.reached { // another model of its may do
			r.mute[muteKey(s.d, s.m)] = true
		}
	}
	said := t.final.Error
	its := s.d.ID != "" && (t.reached || strings.Contains(said, s.d.Name) || strings.HasPrefix(said, "That device") || strings.HasPrefix(said, askNobodyLends)) // else it's the way there that's broken
	return t.moves || (its || t.lost) && mayMove(len(q.tries), q.first)
}

// askNobodyLends is what the network's host says of a question in line when its computer has stopped lending (hub.go).
const askNobodyLends = "No device that can run this is lending"

// turn waits until a computer has been found for a question. false: the reply was stopped, or there's none.
func (r *askRound) turn(ctx context.Context, q *askOne) (askSeat, bool) {
	since := time.Now()
	for {
		r.mu.Lock()
		s, has, nobody, news := q.at, q.runs, q.nobody, r.news
		if since.Before(r.came) { // whoever is done with one of them may have the next: that's not waiting in vain
			since = r.came
		}
		left := askTime - time.Since(since)
		if len(q.tries) > 0 { // it has been somewhere already,
			left = askTime/2 - time.Since(q.first)
		} else if !q.first.IsZero() { // or in line
			left = askTime - time.Since(q.first)
		}
		r.mu.Unlock()
		switch {
		case ctx.Err() != nil, nobody:
			return s, false
		case has:
			return s, true
		case left <= 0:
			return s, false
		}
		select {
		case <-ctx.Done():
		case <-time.After(left):
		case <-news:
		}
	}
}

// ---------- asking one ----------

// askHeard is what comes back from a computer that was asked.
type askHeard struct {
	mu                   sync.Mutex
	off                  bool // nobody listens any more
	device, owner, model string
	answer               strings.Builder
	thought              int       // characters of its thinking
	had                  time.Time // when its computer got it, or went on with it after it stood still (zero: it's in line at the network's host)
	word                 time.Time // when its first word came
	stands               time.Time // since when it stands still for that computer's own person, till it says that it goes on,
	standsFor            string    // and what it says of that
	now                  nowDoing  // what it does, for the Helpers panel (helper_now.go)
}

// event takes what comes back, and says whether somebody still listens.
func (h *askHeard) event(ev genEvent) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.off {
		return false
	}
	switch ev.Type {
	case "assigned":
		h.device, h.owner, h.model = ev.DeviceName, ev.Owner, ev.Model
		if h.had.IsZero() { // (it's said again when the network was away for a moment)
			h.had = time.Now()
		}
		h.now.set(nowReading)
	case "status":
		switch why, stands := strings.CutPrefix(ev.Reason, stepWaits); {
		case stands:
			if h.standsFor = why; h.stands.IsZero() {
				h.stands = time.Now()
			}
		case !h.stands.IsZero(): // it goes on: only now it begins to read, perhaps
			h.had, h.stands, h.standsFor = time.Now(), time.Time{}, ""
		}
	case "requeued": // its computer lost it: it's answered from its start again, and whoever takes it next reads it first
		h.answer.Reset()
		h.had, h.word, h.thought = time.Time{}, time.Time{}, 0
		h.stands, h.standsFor = time.Time{}, "" // (a pause was that computer's)
		h.now.is = ""
	case "delta", "replay":
		if ev.Type == "replay" {
			h.answer.Reset()
			h.thought = 0
		}
		h.answer.WriteString(ev.Content)
		h.thought += len(ev.Thinking)
		if ev.Content+ev.Thinking != "" && h.word.IsZero() { // (a model that stands still writes for three seconds every half minute)
			h.word = time.Now()
		}
		h.now.heard(ev.Content, ev.Thinking)
	}
	return true
}

// ask puts a question to one computer and waits for what comes of it, for as long as that computer may take.
func (r *askRound) ask(ctx context.Context, q *askOne, s askSeat) (t askTry) {
	req := submitReq{Model: q.model, NotHere: true, NoShift: true, Private: r.private, Think: "off", NeedCtx: q.est + jobRoomLeast, Purpose: r.purpose,
		Messages: []ChatMessage{{Role: "system", Content: askSystem}, {Role: "user", Content: q.task}}}
	room, silent := jobRoom, silentFor(s.m, q.est) // for its answer, and how long it may say nothing
	if s.d.ID != "" {
		req.Model, req.Target, req.Think = s.m.Name, s.d.ID, jobThinkFor(s.m, "off")
		room = jobRoomFor(s.m, req.Think)
		if s.m.CtxMax > 0 {
			room = max(min(room, s.m.CtxMax-q.est), jobRoomLeast)
		}
		req.NeedCtx, req.Answer = q.est+room, room
		silent += min(time.Duration(1.5*loadSecs(s.m)*float64(time.Second)), 3*time.Minute)
	}
	req.Options = map[string]any{"num_predict": room} // longer, and it wouldn't fit into what a call gives back
	actx, call := context.WithCancelCause(ctx)
	defer call(nil)
	h := &askHeard{}
	h.now.say = func(doing string) {
		r.tell(genEvent{Type: "asking", Asking: &askNow{ID: q.n, On: deviceOf(h.device, h.owner, r.me), Model: h.model, Task: q.task, Doing: doing}})
	}
	began := time.Now()
	done := make(chan genEvent, 1)
	go func() {
		final := genEvent{Type: "error", Error: "it broke off inside Chimera"}
		_ = hydraGuarded("a question to another computer", func() {
			final = askRunPrompt(r.app, actx, req, func(ev genEvent) {
				if h.event(ev) && ev.Type == "assigned" {
					r.mu.Lock()
					if q.inLineLocked() {
						if q.since = time.Now(); len(q.tries) == 0 {
							q.first = q.since // its time begins now, however long it was in line
						}
					}
					q.whom, q.ran = deviceOf(ev.DeviceName, ev.Owner, r.me), ev.Model
					r.sayLocked()
					r.mu.Unlock()
				}
			})
		})
		done <- final
	}()
	tick := time.NewTicker(askTicks)
	defer tick.Stop()
	off, final := actx.Done(), genEvent{Type: "cancelled"}
	var gone <-chan time.Time
	var first time.Time // q.first, as last looked
	// goes is whether another computer can have it instead, held up here for so long: that one has it next then. One that says nothing,
	// thinks or stands still is called off only for that: with the question on its last computer, or half of its time gone, what it's
	// at would be thrown away for nobody.
	moves := false
	goes := func(held time.Duration) bool {
		moves = mayMove(len(q.tries)+1, first) && r.leaves(q, held)
		return moves
	}
	stood := "" // what it stood still for, when that ended it
wait:
	for {
		select {
		case final = <-done:
			break wait
		case <-off: // it was called off, here or by Stop: it isn't waited for if it doesn't end
			off, gone = nil, time.After(askLetsGo)
		case <-gone:
			break wait
		case <-tick.C:
			r.mu.Lock()
			first = q.first
			r.mu.Unlock()
			h.mu.Lock()
			had, stands, still, paused := h.had, "", askStands, time.Since(h.stands)
			// It has said nothing at all: neither a word of the answer nor that its own person comes first there. One that says so is
			// alive, and keeps a question that nobody else can have for all of its time.
			quiet := h.word.IsZero() && h.stands.IsZero()
			// What it has written is worth waiting for, and for as long as it took: another one has to begin anew. But not past the
			// moment at which that one could still have it (mayMove), or the pause uses up all of the question's time.
			if h.answer.Len() > 0 && time.Since(first) < askTime*9/20 {
				still = max(still, h.stands.Sub(h.word))
			}
			if !h.stands.IsZero() && paused > still {
				stands = h.standsFor
			}
			mulls := !h.word.IsZero() && h.answer.Len() == 0 && time.Since(h.word) > askMulls
			h.mu.Unlock()
			switch been := time.Since(had); {
			case actx.Err() != nil: // it's called off already (asked again, goes would find the new computer taken, by this very question)
			case time.Since(first) >= askTime:
				call(errAskLate)
			case had.IsZero(): // in line: nobody is at it, so any that's free may have it
				if in := time.Since(began); in > askStands && r.leaves(q, in) {
					moves = true
					call(errAskLine)
				}
			case quiet && (been > silent && goes(been) || been > 2*silent): // it's most likely dead: that's soon enough known
				call(errAskSilent)
			case stands != "" && goes(paused):
				stood = stands
				call(errAskStands)
			case mulls && goes(askMulls):
				call(errAskMulled)
			}
		}
	}
	r.mu.Lock()
	since := q.since
	r.mu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.off = true
	t = askTry{device: firstOf(h.device, s.d.Name), owner: firstOf(h.owner, s.d.Owner), model: firstOf(h.model, req.Model), took: time.Since(since), final: final,
		reached: h.device != "" || h.model != "", lost: final.Error == stepLost, moves: moves}
	text, why := strings.TrimSpace(h.answer.String()), context.Cause(actx)
	t.part, t.cut = enoughWords(wholeLines(text)), "cut off there" // whatever ended it: what it has written isn't thrown away
	if errors.Is(why, errAskLate) || errors.Is(why, errAskSilent) {
		stood = h.standsFor
	}
	t.line = h.word.IsZero() && (errors.Is(why, errAskLine) || errors.Is(why, errAskLate) && !t.reached)
	switch called := why != nil; {
	case ctx.Err() != nil:
	case final.Type == "done" && text != "":
		t.text, t.part, t.cut = text, "", ""
		switch {
		case final.Circles:
			t.cut = "stopped where it began to say the same things over again"
		case final.DoneReason == "length":
			t.cut = "cut off at its length limit"
		}
	case errors.Is(why, errAskLate) && t.part != "":
		t.text, t.why, t.cut = t.part, "wasn't done when the "+durWords(askTime)+" were up", "cut off, since its "+durWords(askTime)+" were up"
	case stood != "" && h.word.IsZero():
		t.why, t.silent = "couldn't begin: "+stood, true
	case stood != "":
		t.why, t.cut = "stood still: "+stood, "cut off there: "+stood
	case called && h.word.IsZero():
		t.why, t.silent = "didn't say a word", true
	case called && text == "", final.Type == "done" && h.thought > 0:
		t.why = "only thought, and wrote no answer"
	case called:
		t.why = "had hardly begun to answer"
	case final.Type == "done":
		t.why = "ended without writing anything"
	case final.Type == "cancelled":
		t.why, t.cut = "was stopped there", "cut off there: it was stopped"
	case !t.reached && strings.HasPrefix(final.Error, askNobodyLends):
		t.why = "stopped lending before it could begin"
	default:
		said := strings.TrimSuffix(firstOf(final.Error, "it doesn't say why"), ".")
		t.why, t.cut = "couldn't do it: "+said, "cut off there: "+said
	}
	return t
}

// ---------- what the status line says ----------

// sayLocked puts up who is at work and for how long, when that's something new.
func (r *askRound) sayLocked() {
	if r.say == nil || !r.open {
		return
	}
	if line := r.lineLocked(); line != "" && line != r.line {
		r.line = line
		r.say(line)
	}
}

func (r *askRound) lineLocked() string {
	var at []string // the computers at work, each once
	var one *askOne
	runs, waits := 0, 0
	for _, q := range r.asks {
		if q.waits {
			waits++
		}
		if !q.runs {
			continue
		}
		runs++
		one = q
		if name := firstOf(q.whom, deviceOf(q.at.d.Name, q.at.d.Owner, r.me), "another computer"); !slices.Contains(at, name) {
			at = append(at, name)
		}
	}
	line := ""
	switch {
	case runs == 0 && waits == 0:
		return ""
	case runs == 0:
		line = "Waiting for a computer that's free…"
	case runs == 1 && one.ran != "":
		line = "Waiting for " + at[0] + "'s " + one.ran + " to answer…"
	case runs == 1 && one.at.starts > 0:
		line = "Waiting for a turn at " + at[0] + "…"
	case runs == 1:
		line = "Handing the job to " + at[0] + "…"
	case len(at) == 1:
		line = "Waiting for " + at[0] + " to answer " + numberWord(runs) + " questions…"
	default:
		line = "Waiting for " + numberWord(len(at)) + " computers: " + andList(at) + "…"
	}
	if runs > 0 && waits > 0 {
		line = strings.TrimSuffix(line, "…") + ", with " + numberWord(waits) + " more to ask…"
	}
	switch been := time.Since(r.began); {
	case been >= time.Minute:
		line += fmt.Sprintf(" %d min", int(been/time.Minute))
	case been >= 5*time.Second:
		line += fmt.Sprintf(" %d s", int(been/(5*time.Second))*5)
	}
	return line
}

// ---------- whom the person asked for ----------

// askWantsModels is somebody who wants the work of several models, or of another one, whichever those are: then each stays the one
// its question names. notThose are the models that are things.
var (
	askWantsModels = regexp.MustCompile(`\b(?:different|other|another|separate|several|various|multiple|each|every|all|both|two|three|four|five|six|\d+|verschieden\w*|ander\w*|mehrere\w*|zwei|drei|vier|autres?|différents?|plusieurs|deux|trois|quatre|otr[oa]s?|distint[oa]s?|vari[oae]s?|dos|tres|cuatro|altr[oiae]|divers[ie]|due|tre)` +
		`(?:\s+(?:of|the|my|your|our|these|those|other|different|separate|local|language|ai|open|big|bigger|small|free|lokale\w*|meine[rn]?|der|die|locaux|des|mes|locales|los|mis|locali|dei|miei)){0,3}\s+(?:models?|llms?|ais?|modelle?n?|modèles?|modelos?|modell[oi])\b`)
	notThose = regexp.MustCompile(`\b(?:3-?d|mesh(?:es)?|glb|blender|sculpt\w*|figurines?|statues?)\b`)
)

// askWantsComputers is somebody who wants each of their computers asked, or so many of them, in the languages askWantsModels knows:
// then each stays the one its question names, a slow one too. In English they're said to be theirs, or a word of asking stands right
// before them: "it has to look right on every computer", "a story about two computers" and "I have two computers" ask for nobody.
// Machines and Macs only when they're theirs: "render each machine" is about something else. In the other languages any computers will
// do, though that takes in such a story too: the word of asking may stand far off there, or behind them ("alle Rechner fragen").
var askWantsComputers = regexp.MustCompile(`(?:` +
	`(?:\b(?:ask|let|give|tell)|(?:(?m:^)|[^\w\s]|\b(?:and|then|please|now|also|just|you(?:\s+to)?))\s*(?:have|use))\s+(?:(?:my|our|the|other)\s+){0,2}` +
	`(?:each|every|all|both|two|three|four|five|[2-9])\s+(?:(?:one|single|of|the|other|different|two|three|four|five|[2-9])\s+){0,5}computers?|` +
	`\b(?:(?:each|every|all|both|two|three|four|five|[2-9])\s+(?:(?:one|single|of|the|other)\s+){0,3}(?:my|our)|(?:my|our)\s+(?:other\s+)?(?:two|three|four|five|[2-9]))\s+` +
	`(?:(?:other|different|two|three|four|five|[2-9])\s+){0,2}(?:computers?|machines?|macs?|pcs?|laptops?)|` +
	`\b(?:jede[mnrs]?|alle[nr]?|beiden?|zwei|drei|vier|fünf)\s+(?:(?:einzelnen?|meine[nr]?|unsere[nr]?|de[rn]|die|anderen?|zwei|drei|vier|fünf|[2-9])\s+){0,4}(?:computer[ns]?|rechnern?)|` +
	`\b(?:chaque|chacune?|tous|toutes|deux|trois|quatre|cinq)\s+(?:(?:de|mes|nos|les|autres|deux|trois|quatre|cinq|[2-9])\s+){0,4}ordinateurs?|` +
	`\b(?:cada|tod[oa]s|amb[oa]s|dos|tres|cuatro|cinco)\s+(?:(?:un[oa]|de|los|las|mis|nuestr[oa]s|otr[oa]s|dos|tres|cuatro|cinco|[2-9])\s+){0,4}(?:ordenador(?:es)?|computador(?:as?|es))|` +
	`\b(?:ogni|ciascuno|ognuno|tutti|entrambi|due|tre|quattro|cinque)\s+(?:(?:dei|i|miei|nostri|altri|due|tre|quattro|cinque|[2-9])\s+){0,4}computer)\b`)

// askFamily is what a model is called for short, and its number: "gemma" and "4" for gemma4:26b.
var askFamily = regexp.MustCompile(`^([a-z]{3,})[-_. ]?(\d+(?:\.\d+)?)?`)

// modelBase is a model's name without who made it and without its tag.
func modelBase(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	name = name[strings.LastIndex(name, "/")+1:]
	base, _, _ := strings.Cut(name, ":")
	return base
}

// saidModel is which models the person's own words mean when a question names this one (nil: they don't speak of it): that one by
// its whole name, or, as people say it, all that are called so, "gemma" or "qwen 4".
func saidModel(words, model string) func(string) bool {
	words = strings.ToLower(words)
	base := modelBase(model)
	for _, n := range []string{strings.ToLower(strings.TrimSpace(model)), base} {
		if len(n) > 3 && saysName(words, n) {
			return func(name string) bool { return normModel(name) == normModel(model) }
		}
	}
	f := askFamily.FindStringSubmatch(base)
	if f == nil {
		return nil
	}
	called := regexp.MustCompile(`(?:^|[^\p{L}\d])` + f[1] + `(?:[-_ ]?(\d+(?:\.\d+)?))?(?:$|[^\p{L}])`)
	number, said := "", false
	for _, m := range called.FindAllStringSubmatch(words, -1) {
		if m[1] == "" || m[1] == f[2] {
			number, said = m[1], true
			break
		}
	}
	if !said {
		return nil
	}
	return func(name string) bool {
		o := askFamily.FindStringSubmatch(modelBase(name))
		return o != nil && o[1] == f[1] && (number == "" || o[2] == number)
	}
}

// saysName is whether words (in small letters) have a name in them, as a word of its own.
func saysName(words, name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	return name != "" && regexp.MustCompile(`(?:^|[^\p{L}\d])`+regexp.QuoteMeta(name)+`(?:$|[^\p{L}\d])`).MatchString(words)
}

// personAsks is what the person has asked for in this chat, each message as the rules read it (askText).
func (ts *toolSet) personAsks() string {
	said := []string{askText(firstOf(ts.newest, ts.asked))}
	if s := ts.chatNow(); s != nil {
		for _, m := range s.Messages {
			if m.Role == "user" && m.By == "" {
				said = append(said, askText(m.Content))
			}
		}
	}
	return strings.Join(said, "\n")
}
