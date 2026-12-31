package main

// A long task's own computer does its share of it (Dec 24 2026). The hub hands a task's pieces to the computers that
// lend, each with the models it shares. The computer that asked is one of them, but its best model often isn't among
// those: it's too big to lend (Settings, Lending), or kept to itself. Then it sat out its own task. On a computer with
// the quickest model of the network, a task of ten minutes had 20 seconds of its time.
//
// So while this computer lends and has nothing else to do, that model takes pieces here too, one at a time, and what
// asks for the biggest model (the combine, a repair) when the network has no bigger one. Everything else goes by the
// hub, as before; a piece that still waits there for a computer when this one is free again is taken back and done
// here. While somebody uses this computer all of it is the network's. Whoever turns to it has it within a second: the
// piece is given up, and goes to the network, as one does that comes to nothing here.
//
// With nothing left to take it does one too that another computer is at, when that takes much longer there: whichever
// is done first counts, and the other is called off. A task is done when its last piece is, and with 96 mails in six
// pieces the quickest computer had done four and stood idle while the slowest was still at its first.

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"
)

// How many times as long as the network's quickest model this computer's may take to write a piece and still get it: a
// task is done when its last piece is. One that waits there anyway comes here also when this one is slower than that.
// Only the writing counts. Loading a big model may take half a minute, but it's loaded once, for all its pieces and
// the combine.
const (
	ownWorth     = 1.5
	ownWorthLate = 3.0
)

// ownRest is how long this computer keeps out of its long tasks once a piece has failed here.
const ownRest = 10 * time.Minute

// askedLong is how long a question stays open before nobody seems to be there to answer it (repliesHere, and repliesWith in
// ollama_queue.go). Whoever is there answers sooner, and finds the model as the reply left it.
const askedLong = 30 * time.Second

// asksInVain says whether a reply has waited that long for its person's answer. With its lock held.
func (gen *generation) asksInVain() bool {
	return gen.ask != nil && time.Until(gen.ask.ask.Until) < askWait-askedLong
}

// secondLeast is how long another computer has to have been at a piece before this one does it too (a variable, for
// tests), and pieceLikely how many tokens a piece takes, as long as this computer hasn't done one of the same task.
var secondLeast = 30 * time.Second

const pieceLikely = 3000

// ownLook is how often a piece that's done here looks whether somebody needs the computer, and one that waits in the
// network whether this computer is free (a variable, for tests).
var ownLook = time.Second

// handsIn is how long a piece waits for the last one this computer did for the network to be handed in: a plan made
// here is answered a moment before that.
const handsIn = time.Second

// prompt sends a part of a long task where it's done best: to this computer's own model that the network doesn't get,
// or to the network.
func (t *TaskManager) prompt(ctx context.Context, req submitReq, emit func(genEvent)) genEvent {
	if !t.app.config().Joined() { // all of it is done here anyway
		return t.app.runPrompt(ctx, req, emit, nil)
	}
	m, here := t.takeHere(req, false)
	for end := time.Now().Add(handsIn); !here && t.app.node.onlyOwnSteps() && time.Now().Before(end) && rest(ctx, handsIn/50) == nil; {
		m, here = t.takeHere(req, false)
	}
	for {
		var ev genEvent
		if here {
			ev = t.doHere(ctx, m, req, emit)
			if ev.Type == "done" || ctx.Err() != nil {
				return ev
			}
			why := "This computer is needed for something else"
			if ev.Type == "error" {
				why = firstOf(ev.Error, "It didn't work out on this computer")
			}
			emit(genEvent{Type: "requeued", Reason: why})
		}
		if ev, m, here = t.doElsewhere(ctx, req, emit); !here {
			return ev
		}
		emit(genEvent{Type: "requeued", Reason: "This computer is free first"})
	}
}

// herePiece is a piece of a long task that the network was asked to do.
type herePiece struct {
	req   submitReq
	asked time.Time
	stop  func()    // calls it off there
	begun bool      // a computer is at it
	since time.Time // from then on
	speed float64   // with a model that writes so many tokens a second (0: this computer's, or not known)
	taken bool      // it was taken back
	own   ModelInfo // for this model here
	too   chan ModelInfo
	again bool // this computer does it too, or has tried to
	atIt  bool // it's at it now, and nobody has heard yet what came of that
}

// atStake is how much sooner p may be done if this computer's model m does it too, going by how long its last piece
// took (0: it did none yet): it would be done here first, or it should have been done there by now.
func (p *herePiece) atStake(m ModelInfo, took time.Duration) time.Duration {
	at := time.Since(p.since)
	if !p.begun || p.again || p.req.Prefer != "worker" || at < secondLeast || p.speed <= 0 || m.Speed() < p.speed {
		return 0
	}
	if took == 0 {
		took = time.Duration(pieceLikely / m.Speed() * float64(time.Second))
	}
	there := time.Duration(float64(took) * m.Speed() / p.speed)
	return max(there-at-took, at-there, 0)
}

// hears keeps up with what becomes of p in the network; me is this computer. A piece that's given to a model this
// computer lends still counts as waiting. While this computer is at a piece of its own it never even gets here: its
// question for work was called off in that very moment, and the hub finds that out only after a while.
func (p *herePiece) hears(ev genEvent, me string) {
	switch ev.Type {
	case "assigned":
		p.begun, p.since = ev.Local || ev.Device != me, time.Now()
	case "queued", "requeued":
		p.begun = false
	}
}

// doElsewhere has the network do req. As long as it waits there for a computer it's this one's too: as soon as that is
// free it's called off there, and here is true, with the model to do it. When a slow computer has it and this one has
// nothing else to do, both are at it, and the first to be done has done it.
func (t *TaskManager) doElsewhere(ctx context.Context, req submitReq, emit func(genEvent)) (ev genEvent, m ModelInfo, here bool) {
	there, stop := context.WithCancel(ctx)
	defer stop()
	p := &herePiece{req: req, asked: time.Now(), stop: stop, too: make(chan ModelInfo, 1)}
	t.hereMu.Lock()
	t.waiting = append(t.waiting, p)
	t.hereMu.Unlock()
	look := time.NewTicker(ownLook)
	go func() { // it may be somebody here, or a step for the network, that it waits for
		defer look.Stop()
		for {
			select {
			case <-there.Done():
				return
			case <-look.C:
				t.takeBack()
			}
		}
	}()
	me := t.app.config().DeviceID
	var line sync.Mutex
	left := false // nobody listens to the network any more
	tell := func(ev genEvent) {
		line.Lock()
		defer line.Unlock()
		if !left {
			emit(ev)
		}
	}
	over := make(chan genEvent, 1)
	go func() {
		over <- t.app.runPrompt(there, req, func(ev genEvent) {
			t.hereMu.Lock()
			if p.hears(ev, me); ev.Type == "assigned" {
				p.speed = t.app.node.speedOf(ev.Device, ev.Model)
			}
			t.hereMu.Unlock()
			tell(ev)
		}, nil)
	}()
	mine, drop := context.WithCancel(ctx)
	defer drop()
	var second secondGo
	tried := make(chan secondGo, 1)
	for atIt, failed, going := false, false, true; going; {
		select {
		case ev = <-over:
			failed = ev.Type == "error"
			going = failed && atIt // nobody there can do it: this one may
		case <-there.Done():
			if ctx.Err() != nil {
				ev = <-over // all of it was stopped: once that has been passed on
			}
			going = false
		case m := <-p.too:
			atIt = true
			tell(genEvent{Type: "too", Local: true})
			go func() { tried <- t.doToo(mine, m, req) }()
		case second = <-tried:
			atIt, going = false, !second.done() && !failed
			tell(genEvent{Type: "too"})
			if going {
				t.hereMu.Lock()
				p.atIt, p.again = false, second.ev.Type != "cancelled" // somebody needed this computer: later, perhaps
				t.hereMu.Unlock()
			}
		}
		if !going {
			t.hereMu.Lock()
			t.waiting = slices.DeleteFunc(t.waiting, func(q *herePiece) bool { return q == p })
			t.hereMu.Unlock()
			if drop(); atIt {
				<-tried // before anything else is to be done here
			}
			select {
			case <-p.too: // it was to be done here too in that very moment
				t.endHere()
			default:
			}
		}
	}
	line.Lock()
	left = true
	line.Unlock()
	if second.done() {
		emit(second.given)
		emit(genEvent{Type: "replay", Content: second.text})
		return second.ev, ModelInfo{}, false
	}
	// Taken back, it isn't waited for there: a computer that had been given it just then may take a while to hear so.
	return ev, p.own, p.taken
}

// secondGo is what became of a piece that this computer did too while another was at it.
type secondGo struct {
	ev, given genEvent
	text      string
}

// done says whether it can stand for the other computer's: all of it is there.
func (g secondGo) done() bool {
	return g.ev.Type == "done" && g.ev.DoneReason != "length" && strings.TrimSpace(g.text) != ""
}

// doToo has m do req here while another computer is at it. Nobody hears of it until it's done.
func (t *TaskManager) doToo(ctx context.Context, m ModelInfo, req submitReq) (g secondGo) {
	var text strings.Builder
	g.ev = t.doHere(ctx, m, req, func(ev genEvent) {
		switch ev.Type {
		case "assigned":
			g.given = ev
		case "replay", "requeued":
			text.Reset()
			fallthrough
		case "delta":
			text.WriteString(ev.Content)
		}
	})
	g.text = text.String()
	return g
}

// takeBack gives this computer, if it's free, to the first piece that waits in the network, else to the one at another
// computer for which that's worth most, and says whether one took it.
func (t *TaskManager) takeBack() bool {
	t.hereMu.Lock()
	defer t.hereMu.Unlock()
	for _, p := range t.waiting {
		if p.begun || p.atIt {
			continue
		}
		if m, ok := t.takeHere(p.req, time.Since(p.asked) > handsIn); ok {
			p.own, p.taken = m, true
			p.stop()
			return true
		}
	}
	var late *herePiece
	most := time.Duration(0)
	for _, p := range t.waiting {
		if !p.begun || p.again || time.Since(p.since) < secondLeast {
			continue
		}
		took := time.Duration(0)
		if t.last.task == p.req.TaskID {
			took = t.last.took
		}
		if m, ok := t.app.ownModel(p.req.NeedCtx+taskThinkRoom, p.req.NeedCaps); ok && p.atStake(m, took) > most {
			late, most = p, p.atStake(m, took)
		}
	}
	if late != nil {
		if m, ok := t.takeHere(late.req, true); ok {
			late.again, late.atIt = true, true
			late.too <- m
			return true
		}
	}
	return false
}

// endHere ends this computer's piece. One that waits in the network has it next, before the hub hears that it's free
// and gives it something for a smaller model.
func (t *TaskManager) endHere() {
	t.app.node.endOwn()
	if !t.takeBack() {
		signal1(t.app.node.wake)
	}
}

// doHere has m answer req here. It ends as cancelled when somebody turns to this computer meanwhile.
func (t *TaskManager) doHere(ctx context.Context, m ModelInfo, req submitReq, emit func(genEvent)) genEvent {
	defer t.endHere()
	req.Model = m.Name
	if req.Think == "" {
		req.Think = "low" // left to itself such a model may think its window full
		req.NeedCtx += taskThinkRoom
	}
	here, stop := context.WithCancel(ctx)
	defer stop()
	look := time.NewTicker(ownLook)
	go func() {
		defer look.Stop()
		for {
			select {
			case <-here.Done():
				return
			case <-look.C:
				if t.app.wantedHere() {
					stop()
					return
				}
			}
		}
	}()
	if !m.Loaded { // an engine that was left idle makes room, as for a step for the network
		t.app.engines.GiveWay(here, roomFor(m.SizeBytes), nil)
	}
	began := time.Now()
	ev := t.app.runLocalPrompt(here, req, "", emit)
	switch ev.Type {
	case "error":
		t.app.node.ownFailed() // before the next in line gets the computer
	case "done":
		t.hereMu.Lock()
		t.last.task, t.last.took = req.TaskID, time.Since(began)
		t.hereMu.Unlock()
	}
	return ev
}

// wantedHere says whether somebody turns to this computer's models now: a reply is being written here, or an engine
// starts or is at work.
func (a *App) wantedHere() bool {
	return a.repliesHere() || a.engines.atWork()
}

// repliesHere says whether a reply is being written here. One that has waited a while for its person's answer isn't: on
// Dec 24 2026 such a question kept this computer out of a long task while a third of it waited for somebody. With the
// answer the reply goes on, and whatever this computer does for the task meanwhile gives way to it as to any other.
func (a *App) repliesHere() bool {
	return a.gens.anyLocalBut((*generation).asksInVain)
}

func (m *EngineManager) atWork() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range m.engines {
		if e.starting != nil || e.busy > 0 {
			return true
		}
	}
	return false
}

// takeHere says whether req, which may be waiting in the network, is for this computer's own model, and has this
// computer count as at work if so: endHere ends that.
func (t *TaskManager) takeHere(req submitReq, waits bool) (ModelInfo, bool) {
	a := t.app
	if req.Model != "" || req.PreferModel != "" || req.Target != "" || req.NotHere {
		return ModelInfo{}, false
	}
	m, ok := a.ownModel(req.NeedCtx+taskThinkRoom, req.NeedCaps)
	if ok && req.Prefer == "part" { // a tiny one would be the quickest, and write most of a pile
		for _, l := range append(a.node.lentModels(), a.node.othersModels()...) {
			if l.ForChat() && autoPick(l) && l.CtxMax >= req.NeedCtx && tooSmallBeside(m.ParamsB, l.ParamsB) {
				return ModelInfo{}, false
			}
		}
	}
	if !ok || !ownIsWorthIt(m, a.node.othersModels(), req, waits) || req.Prefer == "part" && a.lendsAsGood(m, req) || a.usedHere(m) || !a.node.beginOwn() {
		return ModelInfo{}, false
	}
	return m, true
}

// lendsAsGood says whether a model this computer lends does a pile's part about as quickly as m, its own that the
// network doesn't get: then the parts come to it as to any computer, and no second big model is loaded for them. On
// Dec 27 2026 the bigger of two such models did 96 mails no better than the one that was lent, in 14 minutes instead of 10.
func (a *App) lendsAsGood(m ModelInfo, req submitReq) bool {
	return slices.ContainsFunc(a.node.lentModels(), func(l ModelInfo) bool {
		return l.ForChat() && autoPick(l) && l.CtxMax >= req.NeedCtx && l.ParamsB >= workerMinParams && 2*l.ParamsB >= m.ParamsB && l.Speed()*ownWorth >= m.Speed()
	})
}

// ownModel is the best chat model of this computer that the network doesn't get, with a window of need tokens.
func (a *App) ownModel(need int, caps []string) (ModelInfo, bool) {
	cfg := a.config()
	var own []ModelInfo
	for _, m := range a.annotate(a.ollama.State().Models) {
		if (m.OverLimit || cfg.IsUnshared(m.Name)) && m.Remote == "" && m.Away == "" && m.CtxMax >= need {
			own = append(own, m)
		}
	}
	return pickLocalModel(own, "", caps, "", "")
}

// ownIsWorthIt weighs this computer's model against those the others lend: a piece goes to it when it writes about as
// quickly as the quickest of them (waits: nobody there is free for it); the combine, a repair or a plan's only step,
// which go by quality, when none is bigger.
func ownIsWorthIt(m ModelInfo, others []ModelInfo, req submitReq, waits bool) bool {
	biggest, quickest := 0.0, 0.0
	for _, o := range others {
		if !o.ForChat() || !autoPick(o) || o.CtxMax < req.NeedCtx {
			continue
		}
		biggest = max(biggest, o.ParamsB)
		if o.ParamsB >= workerMinParams { // smaller ones are a last resort (hub_workers.go)
			quickest = max(quickest, o.Speed())
		}
	}
	if req.Prefer != "worker" && req.Prefer != "part" {
		return m.ParamsB >= biggest
	}
	worth := ownWorth
	if waits {
		worth = ownWorthLate
	}
	return m.Speed()*worth >= quickest
}

// usedHere says whether something else goes on here that m would get in the way of: a reply is being written, other
// programs are at the graphics chip, or an engine in use holds the memory m needs.
func (a *App) usedHere(m ModelInfo) bool {
	if l := a.load.Now(); a.repliesHere() || l != nil && l.Others >= loadMinds {
		return true
	}
	if m.Loaded {
		return false
	}
	kept, idle := a.engines.upHere()
	if !kept && len(idle) == 0 {
		return false
	}
	if free, known := freeMemoryNow(); known && free >= roomFor(m.SizeBytes) && !a.separateGPU() {
		return false // there's room for both
	}
	return kept || slices.ContainsFunc(idle, func(port int) bool {
		busy, mute := othersAsk(port)
		return busy || mute
	})
}

// upHere says whether an engine is up that this computer uses itself, now or a moment ago (keepsGPU), and where the
// others are: idle as far as Chimera knows, they stop for m, unless another program uses them (engine_busy.go).
func (m *EngineManager) upHere() (kept bool, idle []int) {
	if m == nil {
		return false, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range m.engines {
		switch {
		case e.status == "" || e.status == "stopped" || e.status == "missing":
		case !e.idle() || e.keepsGPU():
			kept = true
		default:
			idle = append(idle, e.answersAt())
		}
	}
	return kept, idle
}

// othersModels are the models the other computers of the network lend now.
func (n *Node) othersModels() []ModelInfo {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.snap == nil {
		return nil
	}
	var out []ModelInfo
	me := n.app.config().DeviceID
	for _, d := range n.snap.Devices {
		if d.ID != me && d.Online && d.Lending {
			out = append(out, d.Models...)
		}
	}
	return out
}

// speedOf is how many tokens a second that model of another computer writes, as that lends it now: 0 if it isn't known.
func (n *Node) speedOf(device, model string) float64 {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.snap == nil || device == n.app.config().DeviceID {
		return 0
	}
	for _, d := range n.snap.Devices {
		if d.ID != device {
			continue
		}
		for _, m := range d.Models {
			if m.Name == model {
				return m.Speed()
			}
		}
	}
	return 0
}

// onlyOwnSteps says whether all this computer does for the network now is something it asked for itself.
func (n *Node) onlyOwnSteps() bool {
	me := n.app.config().DeviceName
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, rs := range n.running {
		if rs.RequesterDevice != me {
			return false
		}
	}
	return len(n.running) > 0
}

// beginOwn has this computer do a piece of its own long task, if it lends and is free: until endOwn it takes nothing
// from the hub, whose steps would load another model beside it.
func (n *Node) beginOwn() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.lending || n.draining || n.pausedReason != "" || n.own || len(n.running) > 0 || time.Since(n.ownFail) < ownRest {
		return false
	}
	n.own = true
	if n.pollCancel != nil {
		n.pollCancel() // it's asking the hub for work right now
	}
	return true
}

func (n *Node) busyWithOwn() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.own
}

func (n *Node) ownFailed() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.ownFail = time.Now()
}

func (n *Node) endOwn() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.own = false
}
