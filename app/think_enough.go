package main

// Thinking that ends in writing (Dec 30 2026). Left to itself a model may think for minutes before its first word or
// call: Qwen 4 did for up to 12, with most of a page's program in its thinking, which it then wrote once more into a
// file, and in an open program there was nothing to see meanwhile. A message says nothing about thinking unless the
// person picked a level, with tools, without them and in an open program alike, and the model goes by its own setting
// then, "high" for Qwen 4 in Ollama. Without thinking it built pages as well, in a third of the time (Dec 27 and 29).
//
// So where nobody picked how much a model in Ollama thinks, every step of its reply may think for so long and no longer
// (thinkMost, thinkLong). Then Chimera ends that request and sends it again with thinking off and what it had thought
// after the chat (enoughLine), so nothing is lost and it writes, or makes its next call. The step after that thinks
// again, up to the same limit. A level the person picked is left alone. "Answer now", beside the status line, does the
// same at once, at any level.
//
// What it had thought stays with the reply as a step of its own (a ToolRound with PickUp, as in pickup.go), which the
// page shows folded. Later turns are sent the line without that thinking (enoughAlone), as they are every reply's, and
// not even the line of a reply that was stopped right after it (sentRounds).
//
// Left as they were: engines, a run's own steps (whoever leads it says how much they think) and edits to a page, which
// go without thinking on a big model anyway (page_edit.go).

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// The limits, by 215 steps of Qwen 4 in chats where nobody had picked a level: half of them thought for under 300 tokens
// and 6 seconds, three of four for under 2,200 and 32 seconds, and those are never cut. One in five went past the
// limits, up to 23,000 tokens and 12 minutes, and what they thought beyond was six of every ten seconds of it all.
const (
	thinkMost = 2500             // tokens, as estimateTokens counts them
	thinkLong = 45 * time.Second // and about as long as they take that model on a Mac Studio
	// On a slow computer, or with several replies at once, 45 seconds are a few hundred tokens, which is an ordinary
	// thought: the time only counts once it has thought this much.
	thinkFew = 1000
	// thinkLeast is the room a request needs to be cut: what it thinks until then goes along again, and its answer has
	// to fit behind that. With less, a reply that fills its room is summed up as before (pickup.go).
	thinkLeast = thinkMost + 1536
	// answerLeast is the room an answer has at least after thinking that was ended, also where the longest reply set in
	// Settings, thinking included, leaves less.
	answerLeast = 1024
	// thinkPause is how long a model with tools may say nothing before it's taken to be past its thinking: Ollama sends a
	// call once it's written to its end, and Answer now would throw away half a file.
	thinkPause = 3 * time.Second
)

const (
	enoughMark = "[Chimera: that was enough thinking for this step"
	enoughSays = "Enough thinking: having it go on from there…"
)

// enoughLine is what a step goes on from whose thinking was ended: what it had thought (at most so many tokens of it,
// thinkingExcerpt), and what to do with it.
func enoughLine(thought string, tools, asked bool, most int) string {
	why, now := "", "write your answer, whole"
	if asked {
		why = ", and the person would like the answer now"
	}
	if tools {
		now = "make your next tool call, or write your answer, whole"
	}
	excerpt := thinkingExcerpt(thought, most)
	fence := tickFence(excerpt)
	return enoughMark + why + ". Go on from what you had worked out, and don't think it through again: " + now + ". " +
		"What you had thought is only that: nothing of it was sent or saved, so a text or a program you had begun there is still to be written.]\n\n" +
		"What you had thought:\n" + fence + "\n" + excerpt + "\n" + fence
}

// enoughAlone is a step's line without the thinking behind it, for whatever comes later: a new message, or a step that's
// short of room. So is the one for a call that was cut off (asksOn). Any other line is as it was.
func enoughAlone(line string) string {
	if asksOn(line) {
		if head, _, ok := strings.Cut(line, "]\n\n"); ok {
			return head + "]"
		}
	}
	return line
}

// sentRounds are a reply's steps as later messages send them. When nothing came any more after a line that has it go on (asksOn),
// the person had stopped the reply: that line went on asking for its answer, or for that call, over their next message. An
// answer it had given before the line stays, and so does what its last step says of the facts that were being looked up for it
// (factsLeftMark), which asks for nothing. The page counts the same way (sentRounds in web/app.js).
func sentRounds(m SessionMessage) []ToolRound {
	n := len(m.Rounds)
	if strings.TrimSpace(m.Content) != "" || n == 0 {
		return m.Rounds
	}
	if last := m.Rounds[n-1:]; strings.HasPrefix(last[0].PickUp, factsLeftMark) {
		m.Rounds = m.Rounds[:n-1]
		return slices.Concat(sentRounds(m), last)
	}
	for n > 0 && asksOn(m.Rounds[n-1].PickUp) {
		n--
		if was := m.Rounds[n]; was.goneOver() {
			was.PickUp = ""
			return append(slices.Clone(m.Rounds[:n]), was)
		}
	}
	return m.Rounds[:n]
}

// thinkWatch watches a reply's requests think, one after another, and ends that: by itself at the limit, or when the
// person says so. The methods of none (nil) do nothing.
type thinkWatch struct {
	limited bool // nobody picked how much it thinks

	mu    sync.Mutex
	end   func()    // stops the request under way (nil: there's none that could go on without thinking)
	calls bool      // it has tools
	since time.Time // when it began to think
	last  time.Time // and when it last did
	chars int       // how much it has thought
	past  bool      // it has begun its answer, or made a call
	cut   bool      // its thinking was ended
	asked bool      // by the person
}

// begin is told of a new request: end stops it, and calls says whether it has tools. With no end it's one that has to
// think on.
func (w *thinkWatch) begin(end func(), calls bool) {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.end, w.calls, w.since, w.last, w.chars, w.past, w.cut, w.asked = end, calls, time.Time{}, time.Time{}, 0, false, false, false
	w.mu.Unlock()
}

// over is told that the request has ended.
func (w *thinkWatch) over() {
	if w != nil {
		w.mu.Lock()
		w.end = nil
		w.mu.Unlock()
	}
}

// heard is told of what came, and ends its thinking at the limit.
func (w *thinkWatch) heard(thinking, words string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if strings.TrimSpace(words) != "" {
		w.past = true
	}
	if w.end == nil || w.past || w.cut || thinking == "" {
		return
	}
	w.last = time.Now()
	if w.chars == 0 {
		w.since = w.last
	}
	w.chars += len(thinking)
	if n := w.chars / 3; w.limited && (n >= thinkMost || n >= thinkFew && w.last.Sub(w.since) >= thinkLong) {
		w.cut = true
		w.end()
	}
}

// called is told that it made a call.
func (w *thinkWatch) called() {
	if w != nil {
		w.mu.Lock()
		w.past = true
		w.mu.Unlock()
	}
}

// ended says whether the request's thinking was ended, and by the person.
func (w *thinkWatch) ended() (cut, asked bool) {
	if w == nil {
		return false, false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cut, w.asked
}

// can says whether the request under way could go on without thinking.
func (w *thinkWatch) can() bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.end != nil && !w.past
}

// answerNow ends the thinking of the request under way.
func (w *thinkWatch) answerNow() error {
	if w == nil {
		return errors.New("this reply can't be told to stop thinking")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	switch {
	case w.cut:
		return nil // it goes on already
	case w.end == nil || w.past || w.chars == 0, w.calls && time.Since(w.last) > thinkPause:
		return errors.New("it isn't thinking any more: its answer is on the way")
	}
	w.cut, w.asked = true, true
	w.end()
	return nil
}

// AnswerNow ends the thinking of the reply gen, which goes on with its answer.
func (g *GenManager) AnswerNow(id string) error {
	gen := g.Get(id)
	if gen == nil {
		return errors.New("that reply already finished")
	}
	gen.mu.Lock()
	w := gen.thinks
	gen.mu.Unlock()
	return w.answerNow()
}

func (a *App) thinkRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/chat/{gen}/answer-now", func(w http.ResponseWriter, r *http.Request) {
		if err := a.gens.AnswerNow(r.PathValue("gen")); err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
}

// thinksHere has a reply's thinking watched, for a message of the person's to a model in Ollama. It has a limit where
// they picked no level: the page sends one only when they did.
func (gen *generation) thinksHere(req chatReq) {
	if gen.led || req.plain || gen.edit != nil {
		return
	}
	gen.mu.Lock()
	gen.thinks = &thinkWatch{limited: req.Thinking == ""}
	gen.mu.Unlock()
}

// canStopThinking says whether a model in Ollama, here or on the computer target, can be told there not to think at all.
func (a *App) canStopThinking(model, target string, here bool) bool {
	m, where, ok := a.chatModel(chatReq{Model: model, Target: target, Here: here})
	return ok && !m.Engine && m.HasCap("thinking") && ollamaThinkWith(m.ThinkLevels, model, "off") == "off" && (where == "" || slices.Contains(a.deviceCan(target), "think"))
}

// promptThinking is promptOn for a chat's reply without tools, whose thinking may be ended on its way: it's asked again
// then where it was being written, by the same model in the same window.
func (g *GenManager) promptThinking(ctx context.Context, gen *generation, r submitReq, local bool, emit func(genEvent)) genEvent {
	w := gen.thinks
	most, capped := r.Options["num_predict"].(int) // the longest reply set in Settings, its thinking included
	if w == nil || r.Think == "off" || capped && most < thinkLeast {
		return g.promptOn(ctx, gen, r, local, emit)
	}
	rctx, end := context.WithCancel(ctx)
	defer end()
	w.begin(nil, false)
	defer w.over()
	pieces, thinks := 0, false
	final := g.promptOn(rctx, gen, r, local, func(ev genEvent) {
		switch ev.Type {
		case "assigned": // with Best available only this says who writes it
			here := ev.Local || ev.Device == g.app.config().DeviceID
			w.begin(nil, false)
			if g.app.canStopThinking(ev.Model, ev.Device, here) {
				w.begin(end, false)
			}
			pieces, thinks = 0, false
		case "requeued":
			w.begin(nil, false)
		case "delta":
			if cut, _ := w.ended(); cut {
				return // on its way as it was ended: it's asked again without
			}
			if ev.Thinking != "" {
				if pieces++; !thinks {
					thinks = true
					gen.emit(genEvent{Type: "status", Reason: thinkingSays, CanAnswer: w.can()})
				}
			}
			w.heard(ev.Thinking, ev.Content)
		}
		emit(ev)
	})
	cut, asked := w.ended()
	if ctx.Err() != nil && cut { // stopped just then
		return genEvent{Type: "cancelled", Local: final.Local}
	}
	_, thought, meta := gen.Snapshot()
	if !cut || final.Type == "error" || meta.Model == "" {
		return final
	}
	gen.mu.Lock()
	secs := 0.0
	if !gen.thinkAt.IsZero() {
		secs = round1(time.Since(gen.thinkAt).Seconds())
	}
	gen.stepID = "" // its step is over: Stop stops what follows here
	gen.mu.Unlock()
	next, was := r, local
	if next.Model, next.Target = meta.Model, ""; meta.Local || meta.Device == g.app.config().DeviceID {
		local = true
	} else {
		next.Target, pieces = meta.Device, len(thought)/3 // what comes over the network comes many tokens at a time
		// Unless the person had picked that computer, only Chimera binds the message to it. One that's busy by now with something else
		// gives it back after a while then, and whoever else can goes on (below).
		next.Person = r.Person && r.Target != ""
	}
	line := enoughLine(thought, false, asked, carryOnRead)
	next.Think, next.Messages = "off", withLastUser(r.Messages, line)
	if capped {
		next.Options = maps.Clone(r.Options)
		next.Options["num_predict"] = max(most-pieces, answerLeast)
	}
	emit(genEvent{Type: "round", Round: &ToolRound{Thinking: thought, ThinkSecs: secs, PickUp: line}})
	gen.emit(genEvent{Type: "status", Reason: enoughSays})
	said := false
	tell := func(ev genEvent) {
		said = said || ev.Type == "delta" && ev.Content != ""
		emit(ev)
	}
	final = g.promptOn(ctx, gen, next, local, tell)
	if final.Type == "error" && !said && ctx.Err() == nil && next.Target != "" && r.Target == "" {
		// That computer has left the network since, say, or has no time: whoever else can goes on from there. Bound to nobody, the
		// message may wait for its turn again: the host hands it on as soon as somebody else is free (movesOnLocked).
		next.Model, next.Target, next.Person = r.Model, "", r.Person
		final = g.promptOn(ctx, gen, next, was, tell)
	}
	final.Tokens += pieces // what it thought before counts
	return final
}

// watched is a model in Ollama for one request of a reply with tools, whose thinking w may end: not when it goes
// without, or couldn't, or there's too little room to go on in.
func (s EngineSpec) watched(w *thinkWatch, level string, room int) EngineSpec {
	if s.Ollama == nil {
		return s
	}
	r := *s.Ollama
	r.Watch = nil
	if r.Thinks && room >= thinkLeast && ollamaThinkWith(r.Levels, r.Model, "off") == "off" && ollamaThinkWith(r.Levels, r.Model, level) != "off" {
		r.Watch = w
	}
	s.Ollama = &r
	return s
}
