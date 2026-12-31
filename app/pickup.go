package main

// Picking up a reply that ran out of room while it was still thinking (the user's choice, Dec 4
// 2026, after asking "is it possible for some of these models that think in steps like the full
// weight qwen4 or qwen flash next to compact mid thought so they can continue?"). A reply that
// filled its window before it answered used to end there, with a note to turn Thinking off: that
// day Qwen4 at Thinking max thought 59,988 tokens about the user's 2.5D game and never answered.
// Now the same model, on the same computer, is asked with its thinking off to sum up what it had
// worked out (its thinking's start and as much of its end as its window holds), and it goes on in
// a new request with that summary after the message. The cut thinking and the line it went on
// from stay with the reply as a step of its own (a ToolRound with PickUp), which the page shows
// folded; an engine's later turns send that line where it went. A model may carry on from its
// summary, or start its thinking over: at most two pick-ups a reply, and after the second it
// answers without thinking (Dec 26 2026: Qwen 4 Code on FX0 had thought its window full three
// times in 70 minutes, and had room left for a third of its page).

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const (
	pickUpMax   = 2     // pick-ups in one reply
	pickUpRead  = 24000 // the most of its thinking it reads again to sum up, in tokens
	pickUpSum   = 4096  // the room its summary has
	pickUpLeast = 1000  // the least thinking worth summing up, and the least room to read it in
)

// pickUpAskMark begins the request for a summary; pickUpLineMark the line a reply goes on from.
const (
	pickUpAskMark  = "[Chimera: you were answering the message above and ran out of room in your window while you were still thinking"
	pickUpLineMark = "[Chimera: your reply to this ran out of room in your window while you were still thinking"
)

// thinkingExcerpt is a reply's thinking cut to about n tokens: an eighth from its start (the
// plan), the rest from its end (where it was), cut at lines, with a line between saying how much
// was left out. Thinking that fits goes whole.
func thinkingExcerpt(t string, n int) string {
	t = strings.TrimSpace(t)
	if estimateTokens(t) <= n {
		return t
	}
	chars := max(n-64, 64) * 3
	head, tail := chars/8, chars-chars/8
	if i := strings.LastIndex(t[:head], "\n"); i > head*3/4 {
		head = i
	}
	from := len(t) - tail
	if i := strings.Index(t[from:], "\n"); i >= 0 && i < tail/4 {
		from += i + 1
	}
	for from < len(t) && t[from]&0xC0 == 0x80 { // not in the middle of a character
		from++
	}
	for head > 0 && t[head]&0xC0 == 0x80 {
		head--
	}
	return fmt.Sprintf("%s\n\n[… about %s tokens of this thinking left out here …]\n\n%s", strings.TrimSpace(t[:head]), fmtNum((from-head)/3), strings.TrimSpace(t[from:]))
}

// pickUpAsk is what a model is asked, with its thinking off, after its reply filled its window:
// a summary of the thinking given, for itself to go on from.
func pickUpAsk(excerpt string) string {
	fence := tickFence(excerpt)
	return pickUpAskMark + ", so your reply was stopped before you answered. Below is that thinking: its start, then as much of its end as fits. " +
		"Don't answer the message yet, and don't call any tools. Sum up what you had worked out, as notes for yourself to go on from in a new request: " +
		"what the message asks for, what you decided and worked out (every number, name, size, layout, formula and choice that matters), what you had ruled out, " +
		"what was still open, and exactly where you were when it stopped. Plain notes, at most about 600 words, no preamble. " +
		"Not the page or the code itself: you write that in the new request, whole.]\n\n" +
		fence + "\n" + excerpt + "\n" + fence
}

// pickUpLine is the line a reply goes on from: the summary the model wrote of its own thinking.
func pickUpLine(summary string) string {
	fence := tickFence(summary)
	return pickUpLineMark + ", so Chimera stopped it and had you sum up what you'd worked out. Your summary is below. " +
		"Go on from where it leaves off: don't start your thinking over, keep it short, and give your answer.]\n\n" +
		fence + "\n" + summary + "\n" + fence
}

// A reply that stopped after its thinking, with no tool call and no answer (Dec 21 2026: in the
// overnight orchestration test Qwen3.8 Flash Next planned for 4 minutes and stopped there, and a
// nudge to carry on was all it took) is asked once to carry on, in a new request with its thinking
// after the chat as a line of yours, as a pick-up's summary goes (a ToolRound with PickUp: the page
// tells the two apart by the line's start).
const (
	carryOnMark = "[Chimera: your reply to this stopped after your thinking, with no tool call and no answer"
	carryOnRead = 8000 // the most of its thinking that goes with the line, in tokens
	carryOnNote = "It stopped after its thinking, with no tool call and no answer, so Chimera asked it once to carry on from there."
)

// carryOnLine is the line a reply that stopped after its thinking goes on from: that thinking (as
// much as carryOnRead holds of it, thinkingExcerpt) and what to do with it.
func carryOnLine(thinking string) string {
	excerpt := thinkingExcerpt(thinking, carryOnRead)
	fence := tickFence(excerpt)
	return carryOnMark + ", so nothing was done. Your thinking is below. Carry on from it now: make the tool calls you planned, or give your answer.]\n\n" +
		fence + "\n" + excerpt + "\n" + fence
}

// roomBeside is the window a request asks for that is r and more tokens beside, as far as its model has any: one for a
// model that thinks takes all the room there is already (thinkingRoom), and a computer turns down what asks for more
// than its model holds. A reply FX0 had worked at for 25 minutes ended in that error (Dec 26 2026).
func (a *App) roomBeside(r submitReq, model, target string, local bool, more int) int {
	m, _, ok := a.chatModel(chatReq{Model: model, Here: local, Target: target})
	if !ok || m.CtxMax <= 0 {
		return r.NeedCtx
	}
	return max(r.NeedCtx, min(r.NeedCtx+more, m.CtxMax))
}

// pickUpNote is the reply's note once it was picked up.
func pickUpNote(times int) string {
	how := ""
	if times > 1 {
		how = fmt.Sprintf(" This happened %d times.", times)
	}
	return "It filled its window while still thinking, so Chimera had it sum up what it had worked out and go on from there in a new request." + how
}

// withLastUser is msgs (a copy) with each of lines added to its last message of yours.
func withLastUser(msgs []ChatMessage, lines ...string) []ChatMessage {
	out := append([]ChatMessage(nil), msgs...)
	for i := len(out) - 1; i >= 0; i-- {
		if out[i].Role == "user" {
			for _, l := range lines {
				out[i].Content = withNotesLine(out[i].Content, l)
			}
			break
		}
	}
	return out
}

// pickUp has a chat's reply on an Ollama model (here or on another computer) go on when it
// filled its window while still thinking: as long as it's cut with no answer and has thought
// enough to sum up, up to pickUpMax times. ask sends a request here (local) or through the
// network, as the reply's own went. It gives the reply's last event.
func (g *GenManager) pickUp(ctx context.Context, gen *generation, sreq submitReq, final genEvent, emit func(genEvent), ask func(submitReq, bool, func(genEvent)) genEvent) genEvent {
	cfg := g.app.config()
	times, line := 0, ""
	defer func() {
		if times > 0 {
			gen.addNote(pickUpNote(times))
		}
	}()
	for times < pickUpMax {
		content, thinking, meta := gen.Snapshot()
		if final.Type != "done" || final.DoneReason != "length" || ctx.Err() != nil || strings.TrimSpace(content) != "" || meta.Model == "" {
			return final
		}
		if cfg.ReplyMax > 0 && final.Tokens >= cfg.ReplyMax-16 {
			return final // the longest reply set in Settings stopped it: the person's to raise (cutNote)
		}
		// What it can read again: its window, less the chat (as it was sent) and the summary's room.
		read := min(pickUpRead, final.Tokens-pickUpSum-512)
		if read < pickUpLeast || estimateTokens(thinking) < pickUpLeast {
			return final
		}
		gen.mu.Lock()
		secs := 0.0
		if !gen.thinkAt.IsZero() {
			secs = round1(time.Since(gen.thinkAt).Seconds())
		}
		gen.stepID = "" // its step is over: Stop stops what follows here
		gen.mu.Unlock()
		local := meta.Local || meta.Device == cfg.DeviceID
		target := ""
		if !local {
			target = meta.Device
		}
		gen.emit(genEvent{Type: "status", Reason: "It filled its window while still thinking: having it sum up what it had worked out, to go on from there…"})
		// (It's the message's own still: given back by a computer that's busy by now, all the reply had thought would be lost.)
		sum := submitReq{Model: meta.Model, Target: target, Private: sreq.Private, NeedCtx: sreq.NeedCtx, NoShift: true, Person: sreq.Person,
			Messages: withLastUser(sreq.Messages, line, pickUpAsk(thinkingExcerpt(thinking, read))),
			Think:    g.app.chatThink(chatReq{Model: meta.Model, Here: local, Target: target, Thinking: "off"}),
			Options:  map[string]any{"num_predict": pickUpSum}}
		var text strings.Builder
		res := ask(sum, local, func(ev genEvent) {
			if ev.Type == "delta" || ev.Type == "replay" {
				if ev.Type == "replay" {
					text.Reset()
				}
				text.WriteString(ev.Content)
			}
		})
		if ctx.Err() != nil || res.Type == "cancelled" {
			return genEvent{Type: "cancelled", Local: final.Local}
		}
		summary := strings.TrimSpace(text.String())
		if res.Type != "done" || summary == "" {
			why := res.Error
			if why == "" {
				why = "its summary came back empty"
			}
			gen.addNote(fmt.Sprintf("It filled its window while still thinking, and Chimera couldn't have it sum up what it had worked out to go on from there: %s.", strings.TrimSuffix(why, ".")))
			return final
		}
		line = pickUpLine(summary)
		times++
		emit(genEvent{Type: "round", Round: &ToolRound{Thinking: thinking, ThinkSecs: secs, PickUp: line}})
		gen.emit(genEvent{Type: "status", Reason: "Going on from its summary of what it had worked out…"})
		cont := sreq
		cont.Model, cont.Target = meta.Model, target
		cont.Messages = withLastUser(sreq.Messages, line)
		cont.NeedCtx = g.app.roomBeside(sreq, meta.Model, target, local, estimateTokens(line))
		if times == pickUpMax {
			cont.Think = sum.Think // two windows full of thinking are enough: now it answers
		}
		final = ask(cont, local, emit)
	}
	return final
}
