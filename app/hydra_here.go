package main

// A long task's own computer does its share of it (Dec 24 2026). The hub hands a task's pieces to the computers that
// lend, each with the models it shares. The computer that asked is one of them, but its best model often isn't among
// those: it's too big to lend (Settings, Lending), or kept to itself. Then it sat out its own task. On a computer with
// the quickest model of the network, a task of ten minutes had 20 seconds of its time.
//
// So while this computer lends and has nothing else to do, that model takes pieces here too, one at a time, and what
// asks for the biggest model (the combine, a repair) when the network has no bigger one. Everything else goes by the
// hub, as before, and so does all of it while somebody uses this computer. Whoever turns to it has it within a second:
// the piece is given up, and goes to the network, as one does that comes to nothing here.

import (
	"context"
	"time"
)

// ownWorth is how many times as long as the network's quickest computer this one's model may take for a piece and
// still get one: a task is done when its last piece is.
const ownWorth = 1.5

// ownRest is how long this computer keeps out of its long tasks once a piece has failed here.
const ownRest = 10 * time.Minute

// ownLook is how often a piece that's done here looks whether somebody needs the computer (a variable, for tests).
var ownLook = time.Second

// prompt sends a part of a long task where it's done best: to this computer's own model that the network doesn't get,
// or to the network.
func (t *TaskManager) prompt(ctx context.Context, req submitReq, emit func(genEvent)) genEvent {
	if m, ok := t.takeHere(req); ok {
		ev := t.doHere(ctx, m, req, emit)
		if ev.Type == "done" || ctx.Err() != nil {
			return ev
		}
		why := "This computer is needed for something else"
		if ev.Type == "error" {
			why = firstOf(ev.Error, "It didn't work out on this computer")
			t.app.node.ownFailed()
		}
		emit(genEvent{Type: "requeued", Reason: why})
	}
	return t.app.runPrompt(ctx, req, emit, nil)
}

// doHere has m answer req here. It ends as cancelled when somebody turns to this computer meanwhile.
func (t *TaskManager) doHere(ctx context.Context, m ModelInfo, req submitReq, emit func(genEvent)) genEvent {
	defer t.app.node.endOwn()
	req.Model = m.Name
	if req.Think == "" {
		req.Think = "low" // left to itself such a model may think its window full
		req.NeedCtx += taskThinkRoom
	}
	here, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		look := time.NewTicker(ownLook)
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
	return t.app.runLocalPrompt(here, req, "", emit)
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

// takeHere says whether req is for this computer's own model, and has this computer count as at work if so: endOwn
// ends that.
func (t *TaskManager) takeHere(req submitReq) (ModelInfo, bool) {
	a := t.app
	if req.Model != "" || req.PreferModel != "" || req.Target != "" || req.NotHere || !a.config().Joined() {
		return ModelInfo{}, false
	}
	m, ok := a.ownModel(req.NeedCtx+taskThinkRoom, req.NeedCaps)
	if !ok || !ownIsWorthIt(m, a.node.othersModels(), req.Prefer, req.NeedCtx) || a.usedHere(m) || !a.node.beginOwn() {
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

// ownIsWorthIt weighs this computer's model against those the others lend: a piece goes to it when it's about as quick
// as the quickest of them; the combine, a repair or a plan's only step, which go by quality, when none is bigger.
func ownIsWorthIt(m ModelInfo, others []ModelInfo, prefer string, need int) bool {
	biggest, quickest := 0.0, 0.0
	for _, o := range others {
		if !o.ForChat() || !autoPick(o) || o.CtxMax < need {
			continue
		}
		biggest = max(biggest, o.ParamsB)
		if g := workerGuess(o); quickest == 0 || g < quickest {
			quickest = g
		}
	}
	if prefer == "worker" {
		return quickest == 0 || workerGuess(m) <= ownWorth*quickest
	}
	return m.ParamsB >= biggest
}

// usedHere says whether something else goes on here that m would get in the way of: a reply is being written, other
// programs are at the graphics chip, or an engine somebody here has just used holds the memory m needs.
func (a *App) usedHere(m ModelInfo) bool {
	if l := a.load.Now(); a.gens.anyLocal() || l != nil && l.Others >= loadMinds {
		return true
	}
	if m.Loaded || !a.engines.keptHere() {
		return false
	}
	free, known := freeMemoryNow()
	return a.separateGPU() || !known || free < roomFor(m.SizeBytes)
}

// keptHere says whether an engine is up that this computer uses itself, now or a moment ago (keepsGPU).
func (m *EngineManager) keptHere() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range m.engines {
		if e.status != "" && e.status != "stopped" && e.status != "missing" && (!e.idle() || e.keepsGPU()) {
			return true
		}
	}
	return false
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
	n.own = false
	n.mu.Unlock()
	signal1(n.wake)
}
