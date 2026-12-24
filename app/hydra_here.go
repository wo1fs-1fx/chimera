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

import (
	"context"
	"slices"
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
	taken bool      // it was taken back
	own   ModelInfo // for this model here
}

// hears keeps up with what becomes of p in the network; me is this computer. A piece that's given to a model this
// computer lends still counts as waiting. While this computer is at a piece of its own it never even gets here: its
// question for work was called off in that very moment, and the hub finds that out only after a while.
func (p *herePiece) hears(ev genEvent, me string) {
	switch ev.Type {
	case "assigned":
		p.begun = ev.Local || ev.Device != me
	case "queued", "requeued":
		p.begun = false
	}
}

// doElsewhere has the network do req. As long as it waits there for a computer it's this one's too: as soon as that is
// free it's called off there, and here is true, with the model to do it.
func (t *TaskManager) doElsewhere(ctx context.Context, req submitReq, emit func(genEvent)) (ev genEvent, m ModelInfo, here bool) {
	there, stop := context.WithCancel(ctx)
	defer stop()
	p := &herePiece{req: req, asked: time.Now(), stop: stop}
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
	over := make(chan genEvent, 1)
	go func() {
		over <- t.app.runPrompt(there, req, func(ev genEvent) {
			t.hereMu.Lock()
			p.hears(ev, me)
			t.hereMu.Unlock()
			line.Lock()
			defer line.Unlock()
			if !left {
				emit(ev)
			}
		}, nil)
	}()
	select {
	case ev = <-over:
	case <-there.Done():
		if ctx.Err() != nil {
			ev = <-over // all of it was stopped: once that has been passed on
		}
	}
	t.hereMu.Lock()
	t.waiting = slices.DeleteFunc(t.waiting, func(q *herePiece) bool { return q == p })
	t.hereMu.Unlock()
	line.Lock()
	left = true
	line.Unlock()
	// Taken back, it isn't waited for there: a computer that had been given it just then may take a while to hear so.
	return ev, p.own, p.taken
}

// takeBack gives this computer, if it's free, to the first piece that waits in the network, and says whether one took it.
func (t *TaskManager) takeBack() bool {
	t.hereMu.Lock()
	defer t.hereMu.Unlock()
	for _, p := range t.waiting {
		if p.begun {
			continue
		}
		if m, ok := t.takeHere(p.req, time.Since(p.asked) > handsIn); ok {
			p.own, p.taken = m, true
			p.stop()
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
	ev := t.app.runLocalPrompt(here, req, "", emit)
	if ev.Type == "error" {
		t.app.node.ownFailed() // before the next in line gets the computer
	}
	return ev
}

// wantedHere says whether somebody turns to this computer's models now: a reply is being written here, or an engine
// starts or is at work.
func (a *App) wantedHere() bool {
	return a.gens.anyLocal() || a.engines.atWork()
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
	if !ok || !ownIsWorthIt(m, a.node.othersModels(), req, waits) || a.usedHere(m) || !a.node.beginOwn() {
		return ModelInfo{}, false
	}
	return m, true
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
	if req.Prefer != "worker" {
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
	if l := a.load.Now(); a.gens.anyLocal() || l != nil && l.Others >= loadMinds {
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
