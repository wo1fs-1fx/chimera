package main

// Who does which part of a pile, and when (hydra_pile.go). The parts are many and small, and nobody gets one before
// it's free: whoever is takes the next. Once none waits, a computer with nothing to do also does what another one is
// still at, when it would be done with it sooner; the first whole answer counts, and the other is called off. So a slow
// computer helps and never holds the others up: in the night of Dec 27 2026 the slowest of five had one part of twelve,
// and the last of them came from somebody else.
//
// Which computer gets a part is the hub's choice as for every step (Prefer "part", hub_workers.go), and this computer's
// own model takes its share as it does of other long tasks (hydra_here.go). A part whose answers come back with
// something missing goes back to its own model first, in the same conversation, which its computer has read already.
// What's still missing then is begun anew by another computer, twice at most; after that the result goes without it, and
// the person is told which things have no answer.

import (
	"context"
	"fmt"
	"log"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	pilePartTokens = 3500    // tokens a part's answers come to, thinking included: under a minute on a quick computer
	pilePartLeast  = 400     // fewer aren't worth another computer's loading a model
	pilePartsEach  = 2.4     // parts for each computer, at least: with fewer the last one of a slow one is what all wait for
	pilePartMost   = 30      // things in a part: a model loses count in a longer list
	pilePartText   = 24_000  // characters of its things
	pilePartRoom   = 4096    // tokens its answers have room for, at least
	pileCodeRoom   = 16_000  // and for programs, whose length nobody knows before
	pileWindow     = 30_000  // tokens of a question and its answers that the usual window of 32K holds (ctxBucket)
	pileGoes       = 3       // times a part is begun before it's given up
	pileMends      = 2       // times its answers go back to their model
	pileMendsLoop  = 4       // and in looping mode
	pilePlacesMost = 64      // parts under way at once
	pileMoreRoom   = 3072    // tokens for what's wanted about all of them together
	pileMoreText   = 200_000 // characters of the answers its model reads
)

// Variables, for tests.
var (
	pileLook    = time.Second      // how often it looks whether a computer came, or one takes too long
	pileSecond  = 4 * time.Second  // how long a computer has a part before another may do it too
	pileWorth   = 3 * time.Second  // and how much sooner it has to be done there
	pileAgainIn = 2 * time.Second  // before a part that came to nothing is begun anew
	pileBackIn  = 8 * time.Second  // how long answers wait for their own model before any other gets them back
	pileWaits   = 30 * time.Second // how long a part waits for a computer where it hasn't been yet
	pileStale   = time.Minute      // and how long it's there before one where it has been may do it too
)

// pilePart is a few of a pile's things, which one computer does in one go.
type pilePart struct {
	step  int       // its place among the task's steps
	all   []int     // its things
	left  []int     // those of them that have no answer yet
	goes  []*pileGo // who is at it now
	began int       // how often it came to nothing, or to less than all of it
	not   []string  // the computers where it did
	after time.Time // it isn't begun anew before then
	still bool      // without thinking: a model had thought its room full
	over  bool
}

// pileGo is a computer's go at a part. What changes in it is pileRun.mu's.
type pileGo struct {
	part   *pilePart
	things []int
	ctx    context.Context
	stop   context.CancelFunc
	too    bool // another computer was at it already
	look   bool // it's the last look at all of them (hydra_pile_looks.go)

	device, name, owner, model string
	local                      bool
	asked                      time.Time // since when it waits for a computer
	since                      time.Time // since when one has it, zero while it waits
	first                      time.Time // when its answers began
	written                    int       // how many of them have
	text                       string    // what it has written so far
	again                      int       // answers that went back to it, 0 for none
}

// pileRun is a pile being done.
type pileRun struct {
	t     *TaskManager
	run   *taskRun   // the long task it is, whose card shows it (pileCard);
	seen  pileSeen   // or who shows it instead (hydra_alike.go)
	id    string     // what the hub and the log know it by
	like  string     // the model its person picked: whoever lends that one does its parts with it
	alone func() int // how many parts this computer does at once while there's no other, 0 while there is; nil: one
	req   taskReq
	p     *pile
	mends int
	need  int // the window a part asks for: the same for all of them, or Ollama loads its model anew

	mu    sync.Mutex
	parts []*pilePart
	got   map[int]pileAnswer // the answers there are, by thing
	spare map[int]pileAnswer // and what came and wasn't taken: a part's before it was put right, a stopped computer's (takeSpare)
	pace  map[string]float64 // seconds a thing took, by computer
	long  int                // tokens a thing took, the most so far
	watch ruleWatch
	twice bool      // what comes in a wrong language is asked for once more at the end (again)
	anew  time.Time // when that was
	shut  bool      // the task goes on without whoever is still at something

	saving sync.Mutex // held while the chat is written: by one at a time, and by nobody once it's shut (keep)
	trying sync.Mutex // held while a program that came back is run (tryOut)
}

// pileSeen is where a pile shows while it's done, and where what's done is kept: the card of a long task (pileCard), or a
// run of Hydra's, which has a step with a chat of its own for each go at a part (hydra_alike.go). A go without a part is
// at what's wanted about all things together. back and went are called with pileRun.mu held.
type pileSeen interface {
	asks(g *pileGo, msgs []ChatMessage)                               // a message goes out, the last of these
	hears(g *pileGo, ev genEvent)                                     // and what comes back, to its end
	back(g *pileGo, bad []int, said []string) int                     // the answers for these go back, for what was said of them: its place, for
	cameBack(at int, left []int)                                      // what's still wrong after that
	went(g *pileGo, got map[int]pileAnswer, why string) (then func()) // a go is over; then: what's to be done without the lock
	saves()                                                           // what's done so far is kept, in case Chimera closes now
}

// shown is where it shows.
func (r *pileRun) shown() pileSeen {
	if r.seen != nil {
		return r.seen
	}
	return pileCard{r}
}

// perThing is about how many tokens an answer takes, with the thinking that goes with it.
func (p *pile) perThing() int {
	n := p.perAnswer()
	if p.hard {
		n += 250
	}
	return n
}

func (p *pile) perAnswer() int {
	if p.form == pileCode {
		return 10 + max(p.words, 200)*5/2 // models take a program for shorter than it gets
	}
	return 10 + p.words*7/5 + 7*len(p.fields)
}

// room is the tokens the answers for so many things have: twice what they're thought to take. A program is taken for 80
// words and has 3000 tokens, so it gets three times that.
func (p *pile) room(things int, thinks bool) int {
	n := max(pilePartRoom, 2*things*p.perAnswer()+1000)
	if p.form == pileCode {
		n = max(n, min(3*n, pileCodeRoom))
	}
	if thinks {
		n += taskThinkRoom
	}
	return n
}

// roomLocked is the room for so many answers after what's been said, and the window it takes. Once some answers are there,
// the longest says how much one needs: else what's cut off in the middle would be so every time (Dec 27 2026: of four small
// shops in JavaScript the first try had two, the next one more). It keeps to a window that every computer has, if it can
// (fits), and never goes back to a smaller one, for which Ollama would load the model anew.
func (r *pileRun) roomLocked(msgs []ChatMessage, things int, thinks bool) (room, need int, fits bool) {
	said, most := chatTokens(msgs), max(pileWindow, r.need)
	room = max(r.p.room(things, thinks), things*r.long*3/2+1000)
	room = min(room, max(pilePartRoom, most-said))
	need = max(r.need, said+room)
	if fits = need <= most; fits {
		r.need = need
	}
	return room, need, fits
}

// lasted learns from an answer how many tokens one thing takes. One that was cut off in its first was too long for its room.
func (r *pileRun) lasted(ev genEvent, got map[int]pileAnswer) {
	whole := 0
	for _, a := range got {
		if a.whole() {
			whole++
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case whole > 0:
		r.long = max(r.long, ev.Tokens/whole)
	case ev.DoneReason == "length":
		r.long = max(r.long, 2*ev.Tokens)
	}
}

// cut shares a pile's things out over parts of about the same size, for so many computers.
func (p *pile) cut(places int) [][]int {
	n, all, text := len(p.things), len(p.things)*p.perThing(), 0
	for _, th := range p.things {
		text += len(th.text)
	}
	parts := max(all/pilePartTokens, int(math.Ceil(max(p.each, pilePartsEach)*float64(places))))
	parts = min(parts, max(1, all/pilePartLeast), n)
	size := clampInt((n+parts/2)/parts, 1, min(pilePartMost, max(1, pilePartTokens/p.perThing()), max(1, pilePartText*n/max(1, text))))
	parts = (n + size - 1) / size
	out := make([][]int, parts)
	for i := range n {
		k := i * parts / n
		out[k] = append(out[k], i)
	}
	return out
}

// places is how many steps can run at once: one for each computer that lends now, and each of its places.
func (a *App) places(private bool) int {
	_, _, _, snap := a.node.view(true)
	n := 0
	if snap != nil && a.config().Joined() {
		for _, d := range snap.Devices {
			if d.Lending && !d.Draining && d.runsModels() && (!private || sameOwner(d.Owner, a.config().Owner)) {
				n += d.atOnce()
			}
		}
	}
	return max(n, 1)
}

// newPileRun is a pile ready to be done, cut into its parts.
func (t *TaskManager) newPileRun(id string, req taskReq, p *pile, alone func() int) *pileRun {
	r := &pileRun{t: t, id: id, alone: alone, req: req, p: p, mends: pileMends, got: map[int]pileAnswer{}, spare: map[int]pileAnswer{}, pace: map[string]float64{}}
	if req.Loop {
		r.mends = pileMendsLoop
	}
	for k, things := range p.cut(r.places()) {
		r.parts = append(r.parts, &pilePart{step: k, all: things, left: slices.Clone(things)})
		r.need = max(r.need, chatTokens(pileMessages(p, things))+p.room(len(things), p.thinks(things))+p.room(len(things), false)/2)
	}
	return r
}

// places is how many parts can be under way at once.
func (r *pileRun) places() int {
	n := 0
	if r.alone != nil {
		n = r.alone()
	}
	if n == 0 {
		n = r.t.app.places(r.req.Private)
	}
	return clampInt(n, 1, pilePlacesMost)
}

// pileEnd is what came of a pile: the text ("" when nothing did), and what there is to say of it.
type pileEnd struct {
	stopped    bool
	text, note string
	lost       []int // the things without an answer
}

// does has the pile done, to its end.
func (r *pileRun) does(ctx context.Context) pileEnd {
	r.work(ctx)
	r.takeSpare()

	p := r.p
	text, lost := p.join(r.got), r.lost()
	if ctx.Err() != nil {
		note := fmt.Sprintf("Stopped: %s of the %s %s are here.", fmtNum(len(p.things)-len(lost)), fmtNum(len(p.things)), p.many)
		if text == "" {
			note = fmt.Sprintf("Stopped before any of the %s %s was done.", fmtNum(len(p.things)), p.many)
		}
		return pileEnd{true, text, note, lost}
	}
	if text == "" {
		return pileEnd{false, "", "None of the parts came back.", lost}
	}
	note := ""
	if len(lost) > 0 {
		have, them := "have", "them"
		if len(lost) == 1 {
			have, them = "has", "it"
		}
		note = fmt.Sprintf("%s of the %s %s %s no answer: %s. The tries at %s came to nothing.", fmtNum(len(lost)), fmtNum(len(p.things)), p.many, have, p.which(lost), them)
	}
	note = strings.Join(strings.Fields(note+" "+r.stillStops()+" "+p.took), " ")
	if p.also != "" {
		more, ok := r.more(ctx, text)
		switch {
		case ctx.Err() != nil:
			return pileEnd{true, text, fmt.Sprintf("Stopped: all of the %s are here, but not what you wanted about them together.", p.many), lost}
		case !ok:
			note = strings.TrimSpace(note + " What you wanted about all of them together didn't come: " + sentence(p.also))
		case p.first:
			text = more + "\n\n" + text
		default:
			text += "\n\n" + more
		}
	}
	return pileEnd{false, text, note, lost}
}

// sparesLocked keeps answers that may not make it into the result, for the case that nothing better comes.
func (r *pileRun) sparesLocked(got map[int]pileAnswer) {
	for i, a := range got {
		if was, had := r.spare[i]; !had || better(a, was, had, r.p) || !was.whole() && len(a.broken) < len(was.broken) {
			r.spare[i] = a
		}
	}
}

// takeSpare gives the things that have no answer what there was of one, when all is over or was stopped: the two right answers of
// a part whose third was being put right (Dec 29 2026: all three were gone, "the tries at them came to nothing"), what a computer
// had written when it was stopped, and one that lacks a field. What it lacks is said below the result.
func (r *pileRun) takeSpare() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, part := range r.parts {
		for _, g := range part.goes { // still writing
			r.sparesLocked(r.p.read(g.text, g.things, true))
		}
	}
	for i, a := range r.spare {
		if _, ok := r.got[i]; ok {
			continue
		}
		if !a.whole() {
			said := 0
			for name, v := range a.fields {
				if name != r.p.number && strings.TrimSpace(valueWords(v)) != "" {
					said++
				}
			}
			if a.text == "" || 2*said < len(r.p.fields) { // next to nothing isn't an answer
				continue
			}
			a.lacks, a.broken = a.broken, nil
		}
		r.got[i] = a
	}
}

// stillStops says what's still wrong with answers that are there and no rule tells of: a program that stops when it's run, a
// field that's missing. The first three with what it is.
func (r *pileRun) stillStops() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var said []string
	for i := range r.p.things {
		switch a := r.got[i]; {
		case a.fails != "":
			said = append(said, r.p.call(i)+" still "+sentence(a.fails))
		case len(a.lacks) > 0 && strings.HasPrefix(a.lacks[0], "has no "):
			said = append(said, r.p.call(i)+" "+sentence(a.lacks[0]))
		case len(a.lacks) > 0:
			said = append(said, r.p.call(i)+": "+sentence(a.lacks[0]))
		}
	}
	more := ""
	if n := len(said) - 3; n > 0 {
		more, said = fmt.Sprintf(" And %d more like this.", n), said[:3]
	}
	return strings.Join(said, " ") + more
}

// summary is the line under the card's title.
func (p *pile) summary(parts, places int) string {
	switch {
	case p.made:
		return fmt.Sprintf("%s %s by one description. A list of what each one is came first, so that no two are alike. Now %s.", fmtNum(len(p.things)), p.many,
			map[bool]string{true: "whoever is free takes the next part", false: "they're written part by part"}[places > 1])
	case parts == 1:
		return fmt.Sprintf("The same job for every %s, and little enough for one computer.", p.one)
	case places == 1:
		return fmt.Sprintf("The same job for every %s, so it's done in %d parts, one after the other.", p.one, parts)
	}
	return fmt.Sprintf("The same job for every %s, so it's cut into %d parts. Whoever is free takes the next one.", p.one, parts)
}

// partTitle is what a part is called: "Mails 17 to 24", or for one thing what that is.
func (p *pile) partTitle(things []int) string {
	if len(things) == 1 {
		if name := p.things[things[0]].name; name != "" {
			return p.call(things[0]) + ": " + name
		}
		return p.call(things[0])
	}
	if p.things[things[0]].under != "" && p.things[things[0]].own != "" { // "Mains 3 to 6"
		return p.names(things)
	}
	return upperFirst(p.many) + " " + p.names(things)
}

// lost is the things without an answer.
func (r *pileRun) lost() (out []int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.p.things {
		if _, ok := r.got[i]; !ok {
			out = append(out, i)
		}
	}
	return out
}

// ---------- handing the parts out ----------

// work has all parts done, or as many of them as can be. It doesn't wait for whoever is called off, only for the chat, if
// that's just being written: from here on what it holds is the end's to say.
func (r *pileRun) work(ctx context.Context) {
	ended := make(chan struct{})
	left := make(chan struct{})
	defer func() {
		r.mu.Lock()
		r.shut = true
		for _, part := range r.parts {
			for _, g := range part.goes {
				g.stop()
			}
		}
		r.mu.Unlock()
		close(left)
		r.saving.Lock()
		defer r.saving.Unlock()
	}()
	look := time.NewTicker(pileLook)
	defer look.Stop()
	for under := 0; (!r.over() || r.again()) && ctx.Err() == nil; {
		r.forgive()
		for places := r.places(); under < places; under++ {
			g := r.next(ctx)
			if g == nil {
				break
			}
			go func() {
				if hydraGuarded("a part of a pile", func() { r.do(g) }) != nil {
					r.endGo(g, nil, genEvent{Type: "error", Error: "Something in it broke off, and Chimera's log says where."})
				}
				select {
				case ended <- struct{}{}:
				case <-left:
				}
			}()
		}
		select {
		case <-ended:
			under--
		case <-look.C:
		case <-ctx.Done():
		}
	}
}

// again asks once more, when all is done, for the answers that are in a wrong language: those that never went back for it, since while the
// first ones came nobody could know (a whole part in German, of 24 in English, Dec 30 2026), and those whose model stood by them. What
// there is of them stays until one comes in a language that will do (endGo), and it's no matter if none does (tired). Not for any other
// rule: some aren't the request's ("free", since returns are).
func (r *pileRun) again() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.twice || !r.anew.IsZero() {
		return false
	}
	r.anew = time.Now()
	any := false
	for _, part := range r.parts {
		var bad []int
		for _, i := range part.all {
			if a, ok := r.got[i]; ok && r.watch.astray(r.p, i, a) {
				bad = append(bad, i)
			}
		}
		if len(bad) > 0 {
			part.left, part.over, part.began, part.not, part.after, any = bad, false, 0, nil, time.Time{}, true
		}
	}
	return any
}

// tiredLocked ends what's asked for once more where nobody gets to it, or somebody takes long over it: there's an answer already, and the
// person is waiting for the end.
func (r *pileRun) tiredLocked() {
	if r.anew.IsZero() {
		return
	}
	for _, part := range r.parts {
		still := part.over || time.Since(r.anew) < pileWaits
		for _, g := range part.goes {
			still = still || time.Since(g.asked) < pileWaits || !g.since.IsZero() && time.Since(g.since) < 3*pileStale
		}
		if !still {
			part.over = true
			for _, g := range part.goes {
				g.stop()
			}
			part.goes = nil
		}
	}
}

func (r *pileRun) over() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return !slices.ContainsFunc(r.parts, func(p *pilePart) bool { return !p.over })
}

// next is what a free computer does: the first part that nobody is at, else one that somebody else is at and that would
// be done sooner here (nil: nothing). Parts that came to nothing somewhere come after all others: they may wait for a
// computer that isn't free, and hold up what anybody could do.
func (r *pileRun) next(ctx context.Context) *pileGo {
	free := r.free()
	r.mu.Lock()
	defer r.mu.Unlock()
	begin := func(part *pilePart, too bool) *pileGo {
		g := &pileGo{part: part, things: slices.Clone(part.left), too: too, asked: time.Now()}
		g.ctx, g.stop = context.WithCancel(ctx)
		part.goes = append(part.goes, g)
		return g
	}
	var first *pilePart
	waits := false
	for _, part := range r.parts {
		if part.over || len(part.goes) > 0 {
			continue
		}
		if waits = true; time.Now().After(part.after) && (first == nil || len(part.not) < len(first.not)) {
			first = part
		}
	}
	if first != nil {
		return begin(first, false)
	}
	if waits {
		return nil
	}
	if part := r.lateLocked(free); part != nil {
		return begin(part, true)
	}
	signal1(r.t.app.node.beatNow) // so that it's known in a second who is free
	return nil
}

// forgive lets a part go back to a computer where it came to nothing when that one has nothing to do and nobody else gets
// it done: the others may be somebody else's for an hour, or stand still while their person plays. What it wrote that time
// was of no use, but it may well be now, and after its last go the pile ends without it.
func (r *pileRun) forgive() {
	free := r.free()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tiredLocked()
	soon := func(p *pilePart) bool { // a computer where it hasn't been yet is at another part of this pile
		return slices.ContainsFunc(r.parts, func(o *pilePart) bool {
			return slices.ContainsFunc(o.goes, func(g *pileGo) bool {
				return g.device != "" && !slices.Contains(p.not, g.device) && time.Since(g.since) < pileStale
			})
		})
	}
	for _, part := range r.parts {
		if part.over || len(part.goes) != 1 || !slices.ContainsFunc(free, func(d DeviceView) bool { return slices.Contains(part.not, d.ID) }) {
			continue
		}
		switch g := part.goes[0]; {
		case g.since.IsZero() && time.Since(g.asked) >= pileWaits && !soon(part): // nobody takes it: it's begun anew
			part.not = nil
			g.stop()
		case !g.since.IsZero() && time.Since(g.since) >= pileStale: // whoever has it takes long: they may do it too (lateLocked)
			part.not = nil
		}
	}
}

// free is the computers that could take a part now. One that was at a part a moment ago counts as busy in what the hub
// said last, and one that somebody else's step runs on does in truth: it's told apart by the next heartbeat.
func (r *pileRun) free() []DeviceView {
	_, _, _, snap := r.t.app.node.view(true)
	cfg := r.t.app.config()
	if snap == nil || !cfg.Joined() {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	at := map[string]int{}
	for _, part := range r.parts {
		for _, g := range part.goes {
			at[g.device]++
		}
	}
	var out []DeviceView
	for _, d := range snap.Devices {
		if d.Online && d.Lending && !d.Draining && !d.GivesWay && r.hasPlace(d, at[d.ID]) && d.runsModels() && (!r.req.Private || sameOwner(d.Owner, cfg.Owner)) {
			out = append(out, d)
		}
	}
	return out
}

// hasPlace says whether a computer that's at so many parts of this pile could take one more now. In a run of Hydra's one of
// its places is enough: a computer that writes four answers at once needn't be done with all of them before it does over
// what a slow one is at. In a long task it has nothing to do, as ever.
func (r *pileRun) hasPlace(d DeviceView, at int) bool {
	if r.seen == nil {
		return d.Busy == 0 && at == 0
	}
	return max(d.Busy, at) < d.atOnce()
}

// lateLocked is the part it's worth most to do over at one of the free computers: the one that saves the most time.
func (r *pileRun) lateLocked(free []DeviceView) (late *pilePart) {
	most := pileWorth.Seconds()
	for _, part := range r.parts {
		if part.over || len(part.goes) != 1 || time.Now().Before(part.after) {
			continue
		}
		g := part.goes[0]
		if g.since.IsZero() || time.Since(g.since) < pileSecond {
			continue
		}
		here := math.Inf(1)
		for _, d := range free {
			if d.ID != g.device && !slices.Contains(part.not, d.ID) {
				here = min(here, r.secsLocked(d, len(part.left)))
			}
		}
		if saves := r.leftLocked(g) - here; saves > most {
			late, most = part, saves
		}
	}
	return late
}

// leftLocked is how many seconds a go still takes, as its answers so far show it, else going by how long one takes there.
func (r *pileRun) leftLocked(g *pileGo) float64 {
	things := len(g.things)
	if g.again > 0 {
		things = g.again
	} else if done := g.written - 1; done > 0 && !g.first.IsZero() { // the one it's writing isn't done
		return max(time.Since(g.first).Seconds()/float64(done)*float64(len(g.things)-done), 0)
	}
	likely := math.Inf(1)
	if d, ok := r.device(g.device); ok {
		likely = r.secsLocked(d, things)
	}
	at := time.Since(g.since).Seconds()
	if math.IsInf(likely, 1) || at > likely { // it should have been done: the longer it's overdue, the longer it may take
		return at / 2
	}
	return likely - at
}

func (r *pileRun) device(id string) (DeviceView, bool) {
	for _, d := range r.t.app.node.devices() {
		if d.ID == id {
			return d, true
		}
	}
	return DeviceView{}, false
}

// secsLocked is how many seconds so many things take on a computer: as they have taken there, else by what it says of
// the quickest model it could do them with (endless without one).
func (r *pileRun) secsLocked(d DeviceView, things int) float64 {
	if s, ok := r.pace[d.ID]; ok {
		return s * float64(things)
	}
	secs := math.Inf(1)
	for _, m := range d.Models {
		if !m.ForChat() || !autoPick(m) || m.Fits == "too_big" || m.CtxMax > 0 && m.CtxMax < r.need || m.Speed() <= 0 || m.ParamsB < workerMinParams {
			continue
		}
		s := loadSecs(m) + float64(things*r.p.perThing())/m.Speed()
		if m.ReadS > 0 {
			s += float64(len(r.p.common)) / 4 / m.ReadS
		}
		secs = min(secs, s)
	}
	return secs
}

// ---------- one part on one computer ----------

// do has a part answered by one computer, gone over, and put right where it's wrong.
func (r *pileRun) do(g *pileGo) {
	defer g.stop()
	msgs := pileMessages(r.p, g.things)
	r.mu.Lock()
	thinks := r.p.thinks(g.things) && !g.part.still
	room, need, _ := r.roomLocked(msgs, len(g.things), thinks)
	ask := submitReq{Private: r.req.Private, Messages: msgs, Prefer: "part", PreferModel: r.like, TaskWork: true, TaskID: r.id, NeedCtx: need, Think: "off",
		Options: map[string]any{"num_predict": room}, Purpose: fmt.Sprintf("Hydra: part %d of %d", g.part.step+1, len(r.parts)), alone: g.too}
	ask.Except = slices.Clone(g.part.not)
	for _, o := range g.part.goes {
		if o != g && o.device != "" {
			ask.Except = append(ask.Except, o.device)
		}
	}
	r.mu.Unlock()
	if thinks {
		ask.Think = "low"
	}
	text, ev := r.say(g, ask, false)
	var got map[int]pileAnswer
	if ev.Type != "done" { // what was whole by then is
		whole := r.p.read(text, g.things, true)
		r.mu.Lock()
		r.sparesLocked(whole)
		r.mu.Unlock()
	}
	if ev.Type == "done" {
		r.pacedBy(g)
		got = r.p.read(text, g.things, ev.DoneReason == "length")
		r.lasted(ev, got)
		if len(got) > 0 || strings.TrimSpace(text) != "" && ev.DoneReason != "length" {
			got = r.mend(g, ask, text, got)
		}
	}
	r.endGo(g, got, ev)
}

// say sends one message of a part and gives the words that come back. Everybody who looks hears who has it.
func (r *pileRun) say(g *pileGo, req submitReq, again bool) (string, genEvent) {
	var text strings.Builder
	looked := 0
	hear := func(ev genEvent) {
		switch ev.Type {
		case "assigned":
			r.mu.Lock()
			g.device, g.name, g.owner, g.model, g.local = ev.Device, ev.DeviceName, ev.Owner, ev.Model, ev.Local
			if !again {
				g.since, g.first, g.written = time.Now(), time.Time{}, 0
			}
			r.mu.Unlock()
		case "queued", "requeued":
			text.Reset()
			text.WriteString(ev.Content)
			if r.mu.Lock(); !again {
				g.asked, g.since, g.device = time.Now(), time.Time{}, ""
			}
			r.mu.Unlock()
		case "replay":
			text.Reset()
			text.WriteString(ev.Content)
		case "delta":
			text.WriteString(ev.Content)
		}
		if !again && text.Len() >= looked+200 {
			looked = text.Len()
			n := r.p.begun(text.String())
			r.mu.Lock()
			if g.written = n; g.first.IsZero() {
				g.first = time.Now()
			}
			r.mu.Unlock()
		}
		if !again {
			r.mu.Lock()
			g.text = text.String()
			r.mu.Unlock()
		}
		r.shown().hears(g, ev)
	}
	r.shown().asks(g, req.Messages)
	var ev genEvent
	if again {
		ev = r.t.promptAgain(g.ctx, req, g.device, g.model, g.local, hear)
	} else {
		ev = r.t.prompt(g.ctx, req, hear)
	}
	r.shown().hears(g, ev)
	return text.String(), ev
}

// promptAgain asks the model that has answered already, whose computer has read all that came before. When it isn't to
// be had, whoever is free gets the whole conversation.
func (t *TaskManager) promptAgain(ctx context.Context, req submitReq, device, model string, local bool, emit func(genEvent)) genEvent {
	req.Except = nil
	if m, ok := t.app.bestLocalModel(model, nil, "", ""); local && ok && t.app.config().Joined() && normModel(m.Name) == normModel(model) {
		for end := time.Now().Add(handsIn); time.Now().Before(end) && ctx.Err() == nil; time.Sleep(handsIn / 50) {
			if t.app.node.beginOwn() {
				if ev := t.doHere(ctx, m, req, emit); ev.Type == "done" || ctx.Err() != nil {
					return ev
				}
				break
			}
		}
		return t.prompt(ctx, req, emit)
	}
	one, stop := context.WithCancel(ctx)
	defer stop()
	late := time.AfterFunc(pileBackIn, stop) // somebody else has that computer
	same := req
	same.Target, same.Model, same.alone = device, model, true
	ev := t.app.runPrompt(one, same, func(ev genEvent) {
		if ev.Type == "assigned" {
			late.Stop()
		}
		emit(ev)
	}, nil)
	late.Stop()
	if ev.Type == "done" || ctx.Err() != nil {
		return ev
	}
	emit(genEvent{Type: "requeued"})
	return t.prompt(ctx, req, emit)
}

// mend goes over a part's answers and sends back what's wrong with them, into the same conversation, as often as that
// may be.
func (r *pileRun) mend(g *pileGo, ask submitReq, text string, got map[int]pileAnswer) map[int]pileAnswer {
	r.mu.Lock()
	r.watch.saw(r.p, got)
	r.mu.Unlock()
	r.tryOut(g.ctx, got)
	for round := 0; round < r.mends; round++ {
		r.mu.Lock()
		bad, said := r.p.faults(g.things, got, &r.watch)
		for _, i := range bad {
			r.watch.strays[i] = r.watch.strays[i] || r.watch.astray(r.p, i, got[i])
		}
		then, over := r.watch.now(), g.part.over
		r.mu.Unlock()
		if len(bad) == 0 || over || g.ctx.Err() != nil {
			return got
		}
		ask.Messages = append(slices.Clone(ask.Messages), ChatMessage{Role: "assistant", Content: text}, ChatMessage{Role: "user", Content: r.p.backWords(bad, said, got)})
		r.mu.Lock()
		room, need, fits := r.roomLocked(ask.Messages, len(bad), false)
		r.mu.Unlock()
		if !fits && slices.ContainsFunc(bad, func(i int) bool { return !got[i].whole() }) { // too much has been written here: what's missing is begun anew (endGo)
			return got
		}
		at := r.goesBack(g, bad, said)
		if at < 0 {
			return got
		}
		r.mu.Lock()
		r.sparesLocked(got) // whatever comes after this
		g.again, g.since = len(bad), time.Now()
		r.mu.Unlock()
		ask.Think, ask.alone, ask.Options, ask.NeedCtx = "off", false, map[string]any{"num_predict": room}, need
		again, ev := r.say(g, ask, true)
		if ev.Type != "done" {
			r.shown().cameBack(at, bad)
			return got
		}
		taken, fresh := false, r.p.read(again, bad, ev.DoneReason == "length")
		r.lasted(ev, fresh)
		r.tryOut(g.ctx, fresh)
		r.mu.Lock()
		r.watch.saw(r.p, fresh) // those that couldn't be read before
		r.mu.Unlock()
		for i, a := range fresh {
			if was, had := got[i]; had {
				r.mu.Lock()
				r.watch.cameBack(r.p, was, a)
				r.mu.Unlock()
			}
			if was, had := got[i]; better(a, was, had, r.p) && (!had || a.text != was.text) {
				if got[i], taken = a, true; had {
					r.mu.Lock()
					r.watch.count(r.p, was, -1)
					r.watch.count(r.p, a, 1)
					r.mu.Unlock()
				}
			}
		}
		left, _ := r.p.faults(bad, got, then)     // by the rules it went back for: one that stays as it was isn't mended, though its rule may have been let go for that
		if r.shown().cameBack(at, left); !taken { // it stands by what it wrote
			return got
		}
		text = again
	}
	return got
}

// tryOut runs the programs that came back, in looping mode, as the usual way does with its result there (checkResult):
// here, sandboxed, with nothing typed. What one stops with goes back to its model, and so does a test of its own that
// doesn't hold: one of twelve small programs took Christmas 2023 for a Sunday. What this computer can't judge, a window, a
// server, a file that isn't there, says nothing against it.
func (r *pileRun) tryOut(ctx context.Context, got map[int]pileAnswer) {
	if r.p.form != pileCode || !r.req.Loop {
		return
	}
	for i, a := range got {
		if ctx.Err() != nil {
			return
		}
		if kind, script, why := pickScript(map[string]bool{"code": true}, "````"+a.lang+"\n"+a.text+"\n````"); kind != "" && why == "" {
			if runner, blocked := r.t.app.scriptBlocker(kind, script); blocked == "" {
				r.trying.Lock()
				c := judgeRun(kind, runner, r.req.Goal, script, r.t.app.checkScript(ctx, kind, r.req.Goal, script))
				r.trying.Unlock()
				if c.Outcome == "failed" || c.Outcome == "unsure" && strings.HasPrefix(c.Error, "AssertionError") {
					a.fails = fmt.Sprintf("stops at line %d of its code when it's run in %s, %q: %s", c.Line, runner, c.Source, c.Error)
				}
			}
		}
		got[i] = a
	}
}

// pacedBy learns from a go that has just been answered how long a thing takes on its computer.
func (r *pileRun) pacedBy(g *pileGo) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if g.since.IsZero() {
		return
	}
	secs := time.Since(g.since).Seconds() / float64(len(g.things))
	if was, ok := r.pace[g.device]; ok {
		secs = (was + secs) / 2
	}
	r.pace[g.device] = secs
}

// keep writes what's there into the chat, in case Chimera closes now. Not after the last part: a state from a moment
// before would take the place of the whole (Dec 27 2026: in one of 36 runs on a crowded computer three mails of 24 were
// missing from the finished reply, and nothing said so).
func (r *pileRun) keep() {
	r.saving.Lock()
	defer r.saving.Unlock()
	r.mu.Lock()
	shut := r.shut
	r.mu.Unlock()
	if !shut {
		r.shown().saves()
	}
}

// endGo takes in what a go came to. A part is done when all its things have an answer, whoever gave it. All that changes
// with it changes in one go: the task may be over right after.
func (r *pileRun) endGo(g *pileGo, got map[int]pileAnswer, ev genEvent) {
	part := g.part
	r.mu.Lock()
	wanted := slices.Contains(part.goes, g) // or the part was done by somebody else, and may have been begun anew since
	part.goes = slices.DeleteFunc(part.goes, func(o *pileGo) bool { return o == g })
	r.sparesLocked(got)
	if r.shut || part.over || !wanted || ev.Type != "done" && g.ctx.Err() != nil { // it was called off
		r.mu.Unlock()
		return
	}
	came := 0
	for i, a := range got {
		was, had := r.got[i]
		if a.whole() && (!had || !r.anew.IsZero() && r.p.speaksRight(a, was)) { // asked for once more only the language counts
			r.got[i] = a
			came++
		}
	}
	part.left = slices.DeleteFunc(part.left, func(i int) bool {
		a, ok := r.got[i]
		if !r.anew.IsZero() { // it has one all the time, and this is about another
			a, ok = got[i]
		}
		return ok && a.whole()
	})
	why := ""
	if len(part.left) > 0 {
		if why = r.p.partTitle(part.left) + " came back without an answer."; ev.Type == "error" {
			why = sentence(firstOf(ev.Error, "it didn't work out"))
		}
	}
	switch {
	case len(part.left) == 0:
		part.over = true
		for _, o := range part.goes {
			o.stop()
		}
		part.goes = nil
	case len(part.goes) > 0: // somebody else is at it as well
		part.after = time.Now().Add(pileSecond) // and it isn't tried a third time at once
	default:
		part.began++
		part.over, part.after = part.began >= pileGoes && came == 0, time.Now().Add(pileAgainIn) // with some of them each time it gets there
		part.over = part.over || !r.anew.IsZero() && ev.Type != "done"
		part.still = part.still || len(got) == 0 && ev.Type == "done"
		if g.device != "" && !slices.Contains(part.not, g.device) {
			part.not = append(part.not, g.device)
		}
		log.Printf("hydra: task %s, part %d on %s: %s", r.id, part.step+1, firstOf(g.name, "no computer"), why)
	}
	over := part.over
	then := r.shown().went(g, got, why)
	r.mu.Unlock()
	if then(); over {
		r.keep()
	}
}

// goesBack has it shown that answers go back to their model, and gives its place there (-1: nobody wants them any more).
func (r *pileRun) goesBack(g *pileGo, bad []int, said []string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.shut || g.part.over {
		return -1
	}
	return r.shown().back(g, bad, said)
}

// ---------- about all of them together ----------

// more has a model write what the request wants beside the answers: a total, a summary. It reads them all and writes
// none of them again.
func (r *pileRun) more(ctx context.Context, answers string) (string, bool) {
	p := r.p
	where := "after"
	if p.first {
		where = "before"
	}
	msgs := []ChatMessage{{Role: "system", Content: p.tells(fmt.Sprintf(pileMorePrompt, len(p.things), p.many, p.also, where))},
		{Role: "user", Content: fmt.Sprintf(pileMoreAsk, p.request(), middleOut(answers, pileMoreText*2/3, pileMoreText/3), p.counted(r.got), where, p.also)}}
	r.mu.Lock()
	need := max(r.need, chatTokens(msgs)+pileMoreRoom)
	r.mu.Unlock()
	req := r.t.bySize(submitReq{Private: r.req.Private, Messages: msgs, Prefer: "part", PreferModel: r.like, TaskWork: true, Think: "off", NeedCtx: need,
		Options: map[string]any{"num_predict": pileMoreRoom}, Purpose: "Hydra: about all of the " + p.many})
	g := &pileGo{asked: time.Now()}
	g.ctx, g.stop = context.WithCancel(ctx)
	defer g.stop()
	for try := 0; try < 2 && g.ctx.Err() == nil; try++ {
		var text strings.Builder
		r.shown().asks(g, req.Messages)
		ev := r.t.prompt(g.ctx, req, func(ev genEvent) {
			switch ev.Type {
			case "delta":
				text.WriteString(ev.Content)
			case "replay", "requeued":
				text.Reset()
				text.WriteString(ev.Content)
			}
			r.shown().hears(g, ev)
		})
		r.shown().hears(g, ev)
		s := strings.TrimSpace(text.String())
		if ev.Type != "done" || s == "" {
			continue
		}
		if s = p.onlyNew(s, answers, r.got); s != "" {
			return s, true
		}
		req.Messages = []ChatMessage{msgs[0], {Role: "user", Content: msgs[1].Content + pileMoreAgain}}
	}
	return "", false
}
