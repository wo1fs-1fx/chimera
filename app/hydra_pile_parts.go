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

	device, name, owner, model string
	local                      bool
	asked                      time.Time // since when it waits for a computer
	since                      time.Time // since when one has it, zero while it waits
	first                      time.Time // when its answers began
	written                    int       // how many of them have
	again                      int       // answers that went back to it, 0 for none
}

// pileRun is a pile being done.
type pileRun struct {
	t     *TaskManager
	run   *taskRun
	req   taskReq
	p     *pile
	mends int
	need  int // the window a part asks for: the same for all of them, or Ollama loads its model anew

	mu    sync.Mutex
	parts []*pilePart
	got   map[int]pileAnswer // the answers there are, by thing
	pace  map[string]float64 // seconds a thing took, by computer
	long  int                // tokens a thing took, the most so far
	watch ruleWatch
	shut  bool // the task goes on without whoever is still at something

	saving sync.Mutex // held while the chat is written: by one at a time, and by nobody once it's shut (keep)
	trying sync.Mutex // held while a program that came back is run (tryOut)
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
	said, most := historyTokens(msgs), max(pileWindow, r.need)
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
	parts := max(all/pilePartTokens, int(math.Ceil(pilePartsEach*float64(places))))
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
				n += max(1, d.Slots)
			}
		}
	}
	return max(n, 1)
}

// runPile does the task as a pile, to its end.
func (t *TaskManager) runPile(ctx context.Context, run *taskRun, req taskReq, p *pile) {
	r := &pileRun{t: t, run: run, req: req, p: p, mends: pileMends, got: map[int]pileAnswer{}, pace: map[string]float64{}}
	if req.Loop {
		r.mends = pileMendsLoop
	}
	places := clampInt(t.app.places(req.Private), 1, pilePlacesMost)
	cut := p.cut(places)
	plan := hydraPlan{Title: p.title, Kind: "general", Summary: p.summary(len(cut), places)}
	if p.form == pileCode {
		plan.Kind = "code"
	}
	for k, things := range cut {
		r.parts = append(r.parts, &pilePart{step: k, all: things, left: slices.Clone(things)})
		r.need = max(r.need, historyTokens(pileMessages(p, things))+p.room(len(things), p.hard)+p.room(len(things), false)/2)
		plan.Steps = append(plan.Steps, hydraStep{ID: fmt.Sprintf("s%d", k+1), Title: p.partTitle(things), Kind: plan.Kind, Status: "waiting", Things: len(things)})
	}
	run.mu.Lock()
	run.rec.hydraPlan, run.rec.Phase, run.rec.Round, run.rec.Rounds = plan, "working", 1, 1 // the check of its parts takes the place of a review
	run.rec.Pile = &TaskPile{One: p.one, Many: p.many, Count: len(p.things), Made: p.made}
	run.mu.Unlock()
	run.push(true)
	t.save(run, false)

	r.work(ctx)

	text, lost := p.join(r.got), r.lost()
	if ctx.Err() != nil {
		note := fmt.Sprintf("Stopped: %s of the %s %s are here.", fmtNum(len(p.things)-len(lost)), fmtNum(len(p.things)), p.many)
		if text == "" {
			note = fmt.Sprintf("Stopped before any of the %s %s was done.", fmtNum(len(p.things)), p.many)
		}
		r.ends("cancelled", text, note)
		return
	}
	if text == "" {
		run.mu.Lock()
		why := firstFailure(run.rec.Steps)
		run.mu.Unlock()
		t.fail(run, strings.TrimSpace("None of the parts came back. "+why))
		return
	}
	note := ""
	if len(lost) > 0 {
		have, them, which := "have", "them", p.names(lost)
		if len(lost) == 1 {
			have, them = "has", "it"
		}
		if len(lost) > 12 {
			which = fmt.Sprintf("%s and %d more", strings.ReplaceAll(p.names(lost[:11]), " and ", ", "), len(lost)-11)
		}
		note = fmt.Sprintf("%s of the %s %s %s no answer: %s. The tries at %s came to nothing.", fmtNum(len(lost)), fmtNum(len(p.things)), p.many, have, which, them)
	}
	note = strings.TrimSpace(note + " " + r.stillStops())
	if p.also != "" {
		more, ok := r.more(ctx, text)
		switch {
		case ctx.Err() != nil:
			r.ends("cancelled", text, fmt.Sprintf("Stopped: all of the %s are here, but not what you wanted about them together.", p.many))
			return
		case !ok:
			note = strings.TrimSpace(note + " What you wanted about all of them together didn't come: " + sentence(p.also))
		case p.first:
			text = more + "\n\n" + text
		default:
			text += "\n\n" + more
		}
	}
	r.ends("done", text, note)
}

// stillStops says which of a pile's programs still stop when they're run, the first three with where.
func (r *pileRun) stillStops() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var said []string
	for i := range r.p.things {
		if a := r.got[i]; a.fails != "" {
			said = append(said, r.p.call(i)+" still "+sentence(a.fails))
		}
	}
	more := ""
	if n := len(said) - 3; n > 0 {
		more, said = fmt.Sprintf(" And %d more like this.", n), said[:3]
	}
	return strings.Join(said, " ") + more
}

// ends puts the result in the reply.
func (r *pileRun) ends(phase, text, note string) {
	r.t.showResult(r.run, text)
	r.run.mu.Lock()
	r.run.saved, r.run.rec.Phase, r.run.rec.Note = text, phase, note
	for i := range r.run.rec.Pile.Back {
		r.run.rec.Pile.Back[i].Open = false
	}
	for i := range r.run.rec.Steps {
		if s := &r.run.rec.Steps[i]; s.Status == "waiting" || s.Status == "running" { // it was stopped
			s.Status, s.Error, s.Also = "failed", "cancelled", ""
		}
	}
	r.run.mu.Unlock()
	r.run.push(true)
	r.t.save(r.run, false)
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
	for under := 0; !r.over() && ctx.Err() == nil; {
		r.forgive()
		for places := clampInt(r.t.app.places(r.req.Private), 1, pilePlacesMost); under < places; under++ {
			g := r.next(ctx)
			if g == nil {
				break
			}
			go func() {
				r.do(g)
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
	at := map[string]bool{}
	for _, part := range r.parts {
		for _, g := range part.goes {
			at[g.device] = true
		}
	}
	var out []DeviceView
	for _, d := range snap.Devices {
		if d.Online && d.Lending && !d.Draining && !d.GivesWay && d.Busy == 0 && d.runsModels() && !at[d.ID] && (!r.req.Private || sameOwner(d.Owner, cfg.Owner)) {
			out = append(out, d)
		}
	}
	return out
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
	thinks := r.p.hard && !g.part.still
	room, need, _ := r.roomLocked(msgs, len(g.things), thinks)
	ask := submitReq{Private: r.req.Private, Messages: msgs, Prefer: "part", TaskWork: true, TaskID: r.run.id, NeedCtx: need, Think: "off",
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
	if ev.Type == "done" {
		r.pacedBy(g)
		r.took(g, ev)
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
			r.show(g.part)
		case "queued", "requeued":
			text.Reset()
			text.WriteString(ev.Content)
			if r.mu.Lock(); !again {
				g.asked, g.since, g.device = time.Now(), time.Time{}, ""
			}
			r.mu.Unlock()
			r.show(g.part)
		case "note":
			r.step(g.part, func(s *hydraStep) { s.Note = ev.Reason })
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
	}
	var ev genEvent
	if again {
		ev = r.t.promptAgain(g.ctx, req, g.device, g.model, g.local, hear)
	} else {
		ev = r.t.prompt(g.ctx, req, hear)
	}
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
		over := g.part.over
		r.mu.Unlock()
		if len(bad) == 0 || over || g.ctx.Err() != nil {
			return got
		}
		ask.Messages = append(slices.Clone(ask.Messages), ChatMessage{Role: "assistant", Content: text}, ChatMessage{Role: "user", Content: r.p.backWords(bad, said)})
		r.mu.Lock()
		room, need, fits := r.roomLocked(ask.Messages, len(bad), false)
		r.mu.Unlock()
		if !fits && slices.ContainsFunc(bad, func(i int) bool { return !got[i].whole() }) { // too much has been written here: what's missing is begun anew (endGo)
			return got
		}
		at := r.goesBack(g, said)
		if at < 0 {
			return got
		}
		r.mu.Lock()
		g.again, g.since = len(bad), time.Now()
		r.mu.Unlock()
		ask.Think, ask.alone, ask.Options, ask.NeedCtx = "off", false, map[string]any{"num_predict": room}, need
		again, ev := r.say(g, ask, true)
		if ev.Type != "done" {
			r.cameBack(at, false)
			return got
		}
		r.took(g, ev)
		taken, fresh := false, r.p.read(again, bad, ev.DoneReason == "length")
		r.lasted(ev, fresh)
		r.tryOut(g.ctx, fresh)
		for i, a := range fresh {
			if was, had := got[i]; had {
				r.mu.Lock()
				r.watch.cameBack(r.p, was, a)
				r.mu.Unlock()
			}
			if was, had := got[i]; better(a, was, had, r.p) && (!had || a.text != was.text) {
				got[i], taken = a, true
			}
		}
		r.mu.Lock()
		left, _ := r.p.faults(bad, got, &r.watch)
		r.mu.Unlock()
		if r.cameBack(at, len(left) == 0); !taken { // it stands by what it wrote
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

// took counts what an answer took.
func (r *pileRun) took(g *pileGo, ev genEvent) {
	r.mu.Lock()
	shut := r.shut || g.part.over
	r.mu.Unlock()
	if shut {
		return
	}
	r.run.mu.Lock()
	defer r.run.mu.Unlock()
	s := &r.run.rec.Steps[g.part.step]
	s.Tokens, s.Credits, s.Free = s.Tokens+ev.Tokens, s.Credits+ev.Credits, ev.Free
	if ev.TokPerSec > 0 {
		s.TokS = ev.TokPerSec
	}
	r.run.rec.Tokens += ev.Tokens
	r.run.rec.Credits += ev.Credits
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
		r.t.save(r.run, false)
	}
}

// endGo takes in what a go came to. A part is done when all its things have an answer, whoever gave it. All that changes
// with it changes in one go: the task may be over right after.
func (r *pileRun) endGo(g *pileGo, got map[int]pileAnswer, ev genEvent) {
	part := g.part
	r.mu.Lock()
	part.goes = slices.DeleteFunc(part.goes, func(o *pileGo) bool { return o == g })
	if r.shut || part.over || ev.Type != "done" && g.ctx.Err() != nil { // it was called off
		r.mu.Unlock()
		return
	}
	came := 0
	for i, a := range got {
		if _, had := r.got[i]; !had && a.whole() {
			r.got[i] = a
			came++
		}
	}
	part.left = slices.DeleteFunc(part.left, func(i int) bool { _, ok := r.got[i]; return ok })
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
		part.still = part.still || len(got) == 0 && ev.Type == "done"
		if g.device != "" && !slices.Contains(part.not, g.device) {
			part.not = append(part.not, g.device)
		}
		log.Printf("hydra: task %s, part %d on %s: %s", r.run.id, part.step+1, firstOf(g.name, "no computer"), why)
	}
	over := part.over
	r.run.mu.Lock()
	r.run.rec.Pile.Done = len(r.got)
	if over {
		s := &r.run.rec.Steps[part.step]
		s.Status, s.Output, s.Finished, s.Also, s.AlsoModel, s.Error = "done", r.partTextLocked(part), time.Now(), "", "", ""
		s.Device, s.Owner, s.Model, s.Local = g.name, g.owner, g.model, g.local
		if len(part.left) > 0 {
			s.Status, s.Error = "failed", why
		}
		r.run.saved = r.p.join(r.got) // what's there if Chimera closes now
	}
	r.run.mu.Unlock()
	r.mu.Unlock()
	if !over {
		r.show(part)
		return
	}
	r.run.push(true)
	r.keep()
}

// partTextLocked is a part's answers, for whoever opens its light on the card.
func (r *pileRun) partTextLocked(part *pilePart) string {
	mine := map[int]pileAnswer{}
	for _, i := range part.all {
		if a, ok := r.got[i]; ok {
			mine[i] = a
		}
	}
	return r.p.join(mine)
}

// ---------- the card ----------

// step changes a part's step, for the card.
func (r *pileRun) step(part *pilePart, change func(s *hydraStep)) {
	r.mu.Lock()
	if r.shut || part.over {
		r.mu.Unlock()
		return
	}
	r.run.mu.Lock()
	change(&r.run.rec.Steps[part.step])
	r.run.mu.Unlock()
	r.mu.Unlock()
	r.run.push(true)
}

// show has the card say who is at a part.
func (r *pileRun) show(part *pilePart) {
	r.step(part, func(s *hydraStep) { // under r.mu
		s.Status, s.Device, s.Owner, s.Model, s.Local, s.Also, s.AlsoModel = "waiting", "", "", "", false, "", ""
		for _, g := range part.goes {
			switch {
			case g.device == "":
			case s.Device == "":
				s.Status, s.Device, s.Owner, s.Model, s.Local = "running", g.name, g.owner, g.model, g.local
				if s.Started.IsZero() {
					s.Started = time.Now()
				}
			default:
				s.Also, s.AlsoModel = g.name, g.model
			}
		}
	})
}

// goesBack notes on the card what went back to its model, and gives its place there (-1: nobody wants it any more).
func (r *pileRun) goesBack(g *pileGo, said []string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.shut || g.part.over {
		return -1
	}
	what := strings.Join(said[:min(2, len(said))], " ")
	if len(said) > 2 {
		what += fmt.Sprintf(" And %d more like this.", len(said)-2)
	}
	r.run.mu.Lock()
	at := len(r.run.rec.Pile.Back)
	r.run.rec.Pile.Back = append(r.run.rec.Pile.Back, TaskPileBack{Step: r.run.rec.Steps[g.part.step].ID, Device: g.name, What: what, Open: true})
	r.run.rec.Steps[g.part.step].Back++
	r.run.mu.Unlock()
	r.run.push(true)
	return at
}

func (r *pileRun) cameBack(at int, mended bool) {
	r.run.mu.Lock()
	b := &r.run.rec.Pile.Back[at]
	b.Mended, b.Open = mended, false
	r.run.mu.Unlock()
	r.run.push(true)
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
	msgs := []ChatMessage{{Role: "system", Content: fmt.Sprintf(pileMorePrompt, len(p.things), p.many, p.also, where)},
		{Role: "user", Content: fmt.Sprintf(pileMoreAsk, p.common, middleOut(answers, pileMoreText*2/3, pileMoreText/3), p.counted(r.got), where, p.also)}}
	r.mu.Lock()
	need := max(r.need, historyTokens(msgs)+pileMoreRoom)
	r.mu.Unlock()
	req := r.t.bySize(submitReq{Private: r.req.Private, Messages: msgs, Prefer: "part", TaskWork: true, Think: "off", NeedCtx: need,
		Options: map[string]any{"num_predict": pileMoreRoom}, Purpose: "Hydra: about all of the " + p.many})
	r.run.mu.Lock()
	r.run.rec.Phase = "combining"
	r.run.mu.Unlock()
	r.run.push(true)
	for try := 0; try < 2 && ctx.Err() == nil; try++ {
		var text strings.Builder
		ev := r.t.prompt(ctx, req, func(ev genEvent) {
			switch ev.Type {
			case "assigned":
				r.run.mu.Lock()
				r.run.rec.SynthDevice, r.run.rec.SynthOwner, r.run.rec.SynthModel = deviceLabelGo(ev), ev.Owner, ev.Model
				r.run.mu.Unlock()
				r.run.push(true)
			case "delta":
				text.WriteString(ev.Content)
			case "replay", "requeued":
				text.Reset()
				text.WriteString(ev.Content)
			}
		})
		r.run.mu.Lock()
		r.run.rec.Tokens += ev.Tokens
		r.run.rec.Credits += ev.Credits
		r.run.mu.Unlock()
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

// mostOfAll is the model that did the most parts, and its computer.
func mostOfAll(steps []hydraStep) (model, device, owner string) {
	n, most := map[string]int{}, 0
	for _, s := range steps {
		if s.Status != "done" {
			continue
		}
		if n[s.Device+"\x00"+s.Model]++; n[s.Device+"\x00"+s.Model] > most {
			most, model, device, owner = n[s.Device+"\x00"+s.Model], s.Model, s.Device, s.Owner
		}
	}
	return model, device, owner
}
