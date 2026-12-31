package main

// runPrompt sends one prompt to the network and streams the reply back. If
// nobody is lending (or the hub can't be reached) it runs on this computer's
// best model instead, so a chat always gets an answer when Ollama is here.

import (
	"context"
	"errors"
	"log"
	"maps"
	"strings"
	"sync"
	"time"
)

// fallbackWorthy says whether a failed submit should run on this computer
// instead, and why (for the note shown with the reply).
func fallbackWorthy(err error, req submitReq) (bool, string) {
	var ae *apiError
	if errors.As(err, &ae) {
		if ae.Status == 402 { // out of credits
			return true, "You're out of credits, so this ran on your computer."
		}
		if ae.Status != 409 {
			return false, ""
		}
		switch {
		case strings.HasPrefix(ae.Msg, "No device lending"):
			return true, "No device in the network had room for this much text, so this ran on your computer."
		case strings.HasPrefix(ae.Msg, "None of your own devices"):
			return true, "None of your devices was lending, so this ran on your computer."
		case strings.HasPrefix(ae.Msg, "No device"):
			if req.Model != "" {
				return true, "Nobody was lending " + req.Model + ", so this ran on your computer."
			}
			return true, "Nobody was lending, so this ran on your computer."
		}
		return false, ""
	}
	return true, "Couldn't reach the network, so this ran on your computer."
}

// bestLocalModel picks the strongest model here that fits and has the needed
// capabilities. preferModel (the helper, for its own jobs) wins when it's here;
// otherwise the helper is never picked.
func (a *App) bestLocalModel(want string, caps []string, prefer, preferModel string) (ModelInfo, bool) {
	return pickLocalModel(a.annotate(a.ollama.State().Models), want, caps, prefer, preferModel)
}

// notOffline is why a message sent Offline can't go to a model that Ollama has run somewhere else.
func notOffline(m ModelInfo) string {
	return m.Name + " runs on " + m.Remote + ", not on this computer, so an Offline chat can't use it: pick another model, or Network in place of Offline (Session, Model)"
}

func pickLocalModel(models []ModelInfo, want string, caps []string, prefer, preferModel string) (ModelInfo, bool) {
	if want != "" {
		for _, m := range models {
			if normModel(m.Name) == normModel(want) {
				return m, true
			}
		}
	}
	hasCaps := func(m ModelInfo) bool {
		for _, c := range caps {
			if !m.HasCap(c) {
				return false
			}
		}
		return true
	}
	if preferModel != "" {
		for _, m := range models {
			if normModel(m.Name) == normModel(preferModel) && m.CanChat() && autoPick(m) && m.Fits != "too_big" && hasCaps(m) {
				return m, true
			}
		}
	}
	var best ModelInfo
	bestScore := -1e18
	takes := func(m ModelInfo) bool {
		return m.ForChat() && autoPick(m) && m.Fits != "too_big" && m.Fault == "" && hasCaps(m)
	}
	top := 0.0 // the biggest, for a pile's parts: they aren't for a small model beside it
	for _, m := range models {
		if takes(m) {
			top = max(top, m.ParamsB)
		}
	}
	for _, m := range models {
		if !takes(m) {
			continue
		}
		s := m.ParamsB
		if m.Fits == "tight" {
			s *= 0.6 // works, but close to the memory limit: prefer a roomier model of similar size
		}
		switch prefer {
		case "fastest":
			s = m.Speed()
		case "worker":
			s = -workerGuess(m, workerStepTokens)
		case "part": // as the hub does (partScoreLocked)
			if s = -workerGuess(m, workerStepTokens); m.ParamsB < partSmall*top {
				s -= workerUnproven
			}
		}
		if s > bestScore {
			best, bestScore = m, s
		}
	}
	return best, bestScore > -1e18
}

// runPrompt returns the terminal event (done, error or cancelled). stepID is
// told the hub step id so callers can cancel it. A NotHere request never runs
// on this computer: the network or nothing.
func (a *App) runPrompt(ctx context.Context, req submitReq, emit func(genEvent), stepID func(string)) genEvent {
	note := ""
	var serr error
	if a.hubAway() && req.Target == "" && !req.NotHere {
		// The network's hub hasn't answered for a while (a laptop away from home with no
		// connection): run here at once rather than wait on it (hub_reach.go).
		note = "Can't reach your network right now, so this ran on your computer."
	} else if a.config().Joined() {
		c, err := a.node.client()
		if err == nil {
			var id string
			if id, serr = c.HandIn(ctx, req, 15*time.Second); serr != nil && ctx.Err() != nil {
				return genEvent{Type: "cancelled"}
			}
			if serr == nil {
				if stepID != nil {
					stepID(id)
				}
				final := withoutCircles(emit, func(emit func(genEvent)) genEvent { return a.followStep(ctx, c, id, emit) })
				if final.Error != stepLost || !req.TaskWork && !req.NotHere {
					return final
				}
				_ = rest(ctx, backAfter) // Chimera tries such a one again itself: once the computers are back too
				if !req.TaskWork || req.again {
					return final
				}
				if ctx.Err() != nil {
					return genEvent{Type: "cancelled"}
				}
				req.again = true // a long task would end with its combine lost, and its steps' work with it
				emit(genEvent{Type: "requeued", Reason: "The network's host was started again"})
				return a.runPrompt(ctx, req, emit, stepID)
			}
			ok, why := fallbackWorthy(serr, req)
			if !ok || req.Target != "" {
				return genEvent{Type: "error", Error: friendlyNetErr(serr, "the hub")}
			}
			note = why
		}
	}
	if req.NotHere { // the network or nothing
		if serr != nil {
			return genEvent{Type: "error", Error: friendlyNetErr(serr, "the hub")}
		}
		return genEvent{Type: "error", Error: "No other computer could take this."}
	}
	if req.alone && a.config().Joined() {
		return genEvent{Type: "error", Error: "Nobody else could take this."}
	}
	return a.runLocalPrompt(ctx, req, note, emit)
}

// callOffSteps calls off, as Chimera quits, everything other computers are still doing for this one:
// nobody would hear of it. (On Dec 22 2026 a test copy quit with two jobs out, and FX1 and FX4 thought
// on for five minutes, with its next jobs waiting behind them.) It waits 3 seconds at most.
func (a *App) callOffSteps() {
	a.stepsMu.Lock()
	ids := make([]string, 0, len(a.steps))
	for id := range a.steps {
		ids = append(ids, id)
	}
	a.stepsMu.Unlock()
	if len(ids) == 0 {
		return
	}
	c, err := a.node.client()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func() { defer wg.Done(); _ = c.Cancel(ctx, id) }()
	}
	wg.Wait()
	log.Printf("Called off %s on other computers, as Chimera quits or leaves the network", countOf(len(ids), "step", "steps"))
}

// stepLost is said of a step the hub doesn't know any more: what it has given out goes when it's started again,
// and what's done goes ten minutes later.
const stepLost = "This was lost on the way: your network's host was started again, or this computer was asleep for a while. Ask again."

// backAfter is how long a network's computers may take to find a hub that was started again.
var backAfter = 15 * time.Second

func (a *App) followStep(ctx context.Context, c *HubClient, id string, emit func(genEvent)) genEvent {
	a.stepsMu.Lock()
	if a.steps == nil {
		a.steps = map[string]bool{}
	}
	a.steps[id] = true
	a.stepsMu.Unlock()
	defer func() {
		a.stepsMu.Lock()
		delete(a.steps, id)
		a.stepsMu.Unlock()
	}()
	// Cancel the hub step as soon as the context is cancelled, even mid-stream:
	// the event stream itself is detached from ctx (so a brief reconnect doesn't
	// drop it), so this watcher is what actually stops the work on cancel.
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			cctx, cc := context.WithTimeout(context.Background(), 5*time.Second)
			_ = c.Cancel(cctx, id)
			cc()
		case <-done:
		}
	}()
	var final genEvent
	var lastErr error
	for attempt := 0; attempt < 6; attempt++ {
		if ctx.Err() != nil && final.Type == "" {
			cctx, cc := context.WithTimeout(context.Background(), 5*time.Second)
			_ = c.Cancel(cctx, id)
			cc()
			return genEvent{Type: "cancelled"}
		}
		replayed := false
		lastErr = c.Events(context.WithoutCancel(ctx), id, func(ev hubEvent) bool {
			ge := genFromHub(ev)
			if ev.Type == "delta" && attempt > 0 && !replayed {
				ge.Type = "replay" // a reconnect replays the full text so far
				replayed = true
			}
			switch ev.Type {
			case "done", "error", "cancelled":
				final = ge
				return false
			}
			emit(ge)
			return true
		})
		if final.Type != "" {
			return final
		}
		var ae *apiError
		if errors.As(lastErr, &ae) && ae.Status == 404 && ctx.Err() == nil {
			return genEvent{Type: "error", Error: stepLost}
		}
		time.Sleep(time.Duration(attempt+1) * time.Second)
	}
	msg := "Lost the connection to the hub while waiting for the reply."
	if lastErr != nil {
		msg = friendlyNetErr(lastErr, "the hub")
	}
	return genEvent{Type: "error", Error: msg}
}

// genFromHub turns a step's event from the hub into the app's own event.
func genFromHub(ev hubEvent) genEvent {
	ge := genEvent{Type: ev.Type, Content: ev.Content, Thinking: ev.Thinking, Device: ev.Device,
		DeviceName: ev.DeviceName, Owner: ev.Owner, Model: ev.Model, Reason: ev.Reason, Error: ev.Error,
		Credits: ev.Credits, Free: ev.Free, Fraction: ev.Fraction, Beside: ev.Beside, raw: ev.File}
	if ev.Stats != nil {
		ge.Tokens, ge.PromptTokens, ge.TokPerSec = ev.Stats.EvalCount, ev.Stats.PromptEvalCount, ev.Stats.TokPerSec()
		ge.DoneReason, ge.Circles = ev.Stats.DoneReason, ev.Stats.Circles
	}
	return ge
}

func (a *App) runLocalPrompt(ctx context.Context, req submitReq, note string, emit func(genEvent)) genEvent {
	return withoutCircles(emit, func(emit func(genEvent)) genEvent { return a.localPrompt(ctx, req, note, emit) })
}

func (a *App) localPrompt(ctx context.Context, req submitReq, note string, emit func(genEvent)) genEvent {
	if err := a.ollama.wakeFor(ctx, func(s string) { emit(genEvent{Type: "status", Reason: s}) }); err != nil {
		if ctx.Err() != nil {
			return genEvent{Type: "cancelled", Local: true}
		}
		off, before := "Ollama isn't running on this computer, and you're not in a network yet.", ""
		if note != "" {
			before = strings.TrimSuffix(note, ", so this ran on your computer.")
			off, before = before+", and Ollama isn't running on this computer either.", before+". "
		}
		if errors.Is(err, errOllamaOff) {
			return genEvent{Type: "error", Error: strings.TrimSpace(off + " " + a.pickEngine(req))}
		}
		return genEvent{Type: "error", Error: before + sentence(err.Error())}
	}
	m, ok := a.bestLocalModel(req.Model, req.NeedCaps, req.Prefer, req.PreferModel)
	// Right after launch the hardware check may not be done, and until it is every model looks too big.
	for i := 0; !ok && i < 40 && a.sysInfo().OS == "" && rest(ctx, 250*time.Millisecond) == nil; i++ {
		m, ok = a.bestLocalModel(req.Model, req.NeedCaps, req.Prefer, req.PreferModel)
	}
	if !ok {
		return genEvent{Type: "error", Error: "This computer has no chat model that fits. " + firstOf(a.pickEngine(req), "Download one in Models.")}
	}
	if req.offline && m.Remote != "" { // not known to be one as the message was sent: Ollama was still to start
		return genEvent{Type: "error", Error: sentence(notOffline(m))}
	}
	cfg := a.config()
	if note != "" {
		if req.Model != "" && normModel(req.Model) != normModel(m.Name) {
			note = strings.TrimSuffix(note, ".") + " with " + m.Name + ", the best model here."
		}
		emit(genEvent{Type: "note", Reason: note})
	}
	emit(genEvent{Type: "assigned", Device: cfg.DeviceID, DeviceName: cfg.DeviceName, Owner: cfg.Owner, Model: m.Name, Local: true})
	numCtx := ctxBucket(req.NeedCtx, m.CtxMax)
	if req.NoShift && m.CtxRoomy > numCtx { // a chat gets room to spare (roomyCtx), as the hub gives one
		numCtx = m.CtxRoomy
	}
	if !m.Loaded {
		a.comfy.GiveWay(ctx, roomFor(m.SizeBytes), nil) // Chimera's own ComfyUI, idle since its last model, may hold the memory (comfy.go)
		a.engines.roomForOllama(ctx, m.Name, func(s string) { emit(genEvent{Type: "status", Reason: s}) })
	}
	// It goes in the window its model is loaded with when that's big enough, and a step waits while another model is being used here.
	want := queueTurn{model: m.Name, window: numCtx, step: req.TaskWork, led: req.TaskWork || req.Led, reply: !req.TaskWork, says: func(waits bool) {
		emit(genEvent{Type: "status", Reason: map[bool]string{true: queueWaits(cfg.DeviceName), false: "Goes on"}[waits]})
	}}
	if n, ok := optNumber(req.Options["num_ctx"]); ok { // Hydra's question before a reply names the window that will have
		want.window = int(n)
	} else if req.TaskWork {
		want.enough = enoughWindow(numCtx, req.NeedCtx)
	}
	place := a.ollama.queue.turn(ctx, want)
	if place == nil {
		return genEvent{Type: "error", Error: "This computer has been busy with other replies for too long."}
	}
	opts := maps.Clone(req.Options)
	if opts == nil {
		opts = map[string]any{}
	}
	opts["num_ctx"] = place.window
	if req.NoShift { // a chat: it stops at its window even where Ollama doesn't (replyCap)
		opts = withReplyCap(opts, min(numCtx, place.window), req.Messages)
	}
	turn := chatTurn{Options: opts, Format: req.Format, KeepAlive: "15m", Think: req.Think,
		NoShift: req.NoShift && req.NeedCtx <= place.window, place: place} // as the hub does (assignmentFor)
	if !m.HasCap("thinking") {
		turn.Think = ""
	}
	stats, err := a.ollama.Client().ChatStreamTurn(ctx, m.Name, req.Messages, turn, func(c, t string) {
		emit(genEvent{Type: "delta", Content: c, Thinking: t})
	})
	if err != nil {
		if ctx.Err() != nil {
			return genEvent{Type: "cancelled", Local: true}
		}
		return genEvent{Type: "error", Error: err.Error()}
	}
	a.perf.Record(m.Name, stats)
	return genEvent{Type: "done", Tokens: stats.EvalCount, PromptTokens: stats.PromptEvalCount, TokPerSec: stats.TokPerSec(), Free: true, Local: true,
		DoneReason: stats.DoneReason, Circles: stats.Circles}
}

// pickEngine points somebody whose chat found nothing in Ollama at a model of this computer's outside it, a big model
// they have just downloaded, say: Best available doesn't take those ("" when there's none, or it isn't a chat of theirs).
func (a *App) pickEngine(req submitReq) string {
	if req.Model != "" || !req.NoShift {
		return ""
	}
	for _, e := range a.engines.Views() {
		if e.Status != "missing" {
			return "Pick " + e.Name + " under the message box: it doesn't need Ollama."
		}
	}
	return ""
}

func historyTokens(msgs []ChatMessage) int {
	n := 0
	for _, m := range msgs {
		n += estimateTokens(m.Content)
	}
	return n
}
