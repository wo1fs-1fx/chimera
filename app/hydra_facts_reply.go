package main

import (
	"context"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
)

// Facts by the others (hydra_facts.go) as their reply goes through them. A reply has to say that it takes what comes (hydraMessage.facts): GenManager.Start
// does, for a message sent with Hydra on.
//
//	factsBegin  as the page is begun: its model hears of the facts with the person's message, its tools know the folder and the file, and the panel
//	            under the reply has a row for each list
//	factsFirst  once the model has given its answer, and before anything else goes over it: the person gets the page with its rows, held against them
//	factsOver   at the end, whatever that was (Stop, an error, its last word): nobody looks up any more, and the person hears how it went
//	factsLeft   and of what no reply ever took up nothing stays: a Head made it, say, or it was stopped before it began
//
// The chat keeps the line its model was told with the message (SessionMessage.OrchLine), and how the lists stood on the reply (SessionMessage.Orchestra), as
// it does with an orchestrator's pieces (orchestra_chat.go). So what's true of those is true here: later messages are sent the line again, the chat has read
// the web, and its model knows the file for its own. The lists' own chats show only through the reply, and go with it (factsOf).

// factsBegin has the model that builds hear what's being looked up, and its tools know of it. It gives the chat as the reply is to be sent it.
func (g *GenManager) factsBegin(ctx context.Context, gen *generation, history []ChatMessage, run *engineRun) []ChatMessage {
	f := gen.facts
	if f == nil || ctx.Err() != nil || len(history) == 0 {
		return history
	}
	f.begun = true
	line, now := f.line(), f.work()
	run.Facts, run.Folder, run.ReadWeb = f, f.home(), true
	gen.mu.Lock()
	gen.hydra = f.why(gen.hydra)
	gen.mu.Unlock()
	if _, err := g.app.sessions.Update(gen.sessionID, func(s *Session) {
		for i := range s.Messages {
			if s.Messages[i].GenID == gen.id && i > 0 && s.Messages[i-1].Role == "user" {
				s.Messages[i-1].OrchLine, s.Messages[i].Orchestra = line, now // both at once (orchestrate)
			}
		}
	}); err != nil {
		log.Printf("hydra: what a reply was told of its facts isn't kept with it: %v", err)
	}
	var one sync.Mutex // whoever tells last tells how it stands then
	f.hears(func() {
		one.Lock()
		defer one.Unlock()
		gen.emit(genEvent{Type: "orchestra", Orchestra: f.work()})
	})
	history[len(history)-1].Content = withNotesLine(history[len(history)-1].Content, line) // (in place: whoever is asked beside the reply to mend its page knows of them too, mendsBeside)
	return history
}

// work is how the lists stand, as their reply shows and keeps it.
func (f *hydraFacts) work() *OrchWork {
	w := &OrchWork{Web: true, Links: f.links()}
	for _, n := range f.now() {
		p := OrchPart{ID: n.Key, Title: n.Name, Chat: n.Chat, By: n.Who, State: n.State, Says: n.Says, Files: f.wrote()}
		if n.Ended.IsZero() {
			p.Began = n.Began.UnixMilli()
		} else {
			p.Secs = n.Ended.Sub(n.Began).Seconds()
		}
		w.Pieces = append(w.Pieces, p)
	}
	return w
}

// factsSays is the reply's status as it goes on from what it was told of its facts.
const factsSays = "Taking in what your other computers looked up…"

// waits has the reply wait until all of it is there, and say so.
func (f *hydraFacts) waits(ctx context.Context) {
	if f.over() {
		return
	}
	f.gen.emit(genEvent{Type: "status", Reason: "Waiting for what your other computers are still looking up…"})
	f.gen.standBy(true)
	defer f.gen.standBy(false)
	f.stands(true)
	defer f.stands(false)
	f.wait(ctx)
}

// stands says that the page is there and waits for its rows, or no longer does.
func (f *hydraFacts) stands(by bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stood = by
}

// standsBy is whether it does: then nobody is held up for what only makes sure of what's there (figuresTwice).
func (f *hydraFacts) standsBy() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stood
}

// looksAgain is whether a call is made although it was made before, with nothing changed since (ollamaLoop.again): its model has its page, and looks whether the facts are there. Told that nothing
// has changed it asks for the same again, which ended the reply, and the lookup with it. So it waits for them here as it would at its end, and what the call gives then says that they're there (back).
// Without a page it has enough to do meanwhile.
func (f *hydraFacts) looksAgain(ctx context.Context, c engineCall) bool {
	if f == nil || f.page(f.gen.Rounds(), "") == "" {
		return false
	}
	f.mu.Lock()
	heard, file := f.heard, f.file
	f.mu.Unlock()
	if heard || c.name != "check_page" && c.name != "list_files" && (c.name == "write_file" || c.name == "edit_file" || !strings.Contains(string(c.args), file)) {
		return false
	}
	f.waits(ctx)
	return ctx.Err() == nil
}

// factsFirst is engineRun.Twin for a reply that may have facts: they're there, and its page is held against them, before anything else goes over it (then).
func (g *GenManager) factsFirst(gen *generation, then func(context.Context, string, []ToolRound, string, int, twinOnce) string) func(context.Context, string, []ToolRound, string, int, twinOnce) string {
	return func(ctx context.Context, folder string, rounds []ToolRound, answer string, room int, self twinOnce) string {
		if line := gen.facts.before(ctx, rounds, answer, room); line != "" || ctx.Err() != nil || then == nil {
			return line
		}
		return then(ctx, folder, rounds, answer, room, self)
	}
}

// factsOver ends them with the reply, however that ended, and says how it went. One that was sent back for its facts and never came to a new answer has the
// one it had given: that was all there. Its page may not be, unless it ended by itself.
func (g *GenManager) factsOver(ctx context.Context, gen *generation, final genEvent) genEvent {
	f := gen.facts
	if f == nil || !f.begun {
		return final
	}
	f.ends()
	content, thinking, _ := gen.Snapshot()
	how := ""
	if f.answered() != "" && (strings.TrimSpace(content) == "" || final.Type != "done" || final.DoneReason == "length") {
		for _, r := range slices.Backward(gen.Rounds()) {
			if r.goneOver() { // the newest answer: Remus may have gone over one since (twinKeep)
				content = r.Text
				break
			}
		}
		switch {
		case ctx.Err() != nil || final.Type == "cancelled":
			how = "It was stopped as it took them into its page"
		case final.Type == "error":
			how = "It broke off as it took them into its page: " + strings.TrimSuffix(final.Error, ".")
		case final.DoneReason == "length":
			how = "It ran out of room as it took them into its page"
		}
		gen.emit(genEvent{Type: "replay", Content: content, Thinking: thinking})
		final.Type, final.Error, final.DoneReason, final.Circles = "done", "", "", false
	}
	gen.addNote(f.note())
	if how != "" {
		gen.addNote(how + ". Look at the page before you count on it.")
	}
	if line := f.left(); line != "" && final.Type != "error" { // (later messages leave out one that's an error, with its steps: factsLater)
		gen.emit(genEvent{Type: "round", Round: &ToolRound{PickUp: line}})
		gen.emit(genEvent{Type: "replay", Content: content, Thinking: thinking})
	}
	return final
}

// factsLeft ends what's looked up for a reply that's over, and has nothing stay of what none took up.
func (gen *generation) factsLeft() {
	if f := gen.facts; f != nil && !f.begun {
		gen.facts = nil
		f.undone()
	} else {
		f.ends()
	}
}

// ---------- what the chat keeps ----------

// factsOf is the chats with what was looked up for a reply of this chat. They show nowhere but on it, so they're deleted with it. (Another chat's stay that one's, as
// with a run's steps: stepsOf.)
func (a *App) factsOf(id string, m *SessionMessage) (chats []string) {
	for _, c := range m.Orchestra.chats() {
		if s, err := a.sessions.Get(c); err == nil && s.StepOf == id {
			chats = append(chats, c)
		}
	}
	return chats
}

// chats is the chats of a reply's own lists.
func (w *OrchWork) chats() (ids []string) {
	if w != nil {
		for _, p := range w.Pieces {
			if p.Chat != "" {
				ids = append(ids, p.Chat)
			}
		}
	}
	return ids
}

// stood is how a reply's lists stood in the end, and the file they're in: "parks: 15 of 15 values; reserves: nothing was found".
func (w *OrchWork) stood() (lists, file string) {
	var all []string
	for _, p := range w.Pieces {
		says := p.Says
		if slices.Contains([]string{"planning", "waiting", "working"}, p.State) { // Chimera was ended in the middle of it
			rows, some := strings.CutSuffix(says, " so far")
			says = map[bool]string{true: rows + ", and it wasn't done yet", false: "it wasn't done yet"}[some]
		}
		all = append(all, p.Title+": "+says)
		for _, name := range slices.Sorted(maps.Keys(p.Files)) {
			file = name
		}
	}
	return strings.Join(all, "; "), file
}

// factsLater is the line a message went with, as later messages send it. Where the reply to it doesn't go along with its steps, since it broke off or another
// model writes on in the chat, nothing else would say that nobody looks anything up any more.
func factsLater(m, reply SessionMessage, names []string, since time.Time) string {
	if m.OrchLine == "" || reply.Orchestra.chats() == nil || reply.Status == "pending" || reply.Status != "error" && keepsReplyWork(reply, names, since) {
		return m.OrchLine
	}
	lists, file := reply.Orchestra.stood()
	return withNotesLine(m.OrchLine, fmt.Sprintf("[Chimera: that was then. Nobody looks up any more of it by now, and `%s` holds what was found (%s). "+factsYours, file, lists))
}

// factsSummed is how a reply's facts go into the summary of its chat, whose first message goes without its line from then on (compactedMessages): what there
// is, and how the page reads it (told: the line behind its first paragraph). "" for a reply without any.
func factsSummed(told string, w *OrchWork) string {
	if w.chats() == nil {
		return ""
	}
	how, _, _ := strings.Cut(strings.TrimSpace(told), "\n\n") // after that it's told how to begin
	lists, file := w.stood()
	return fmt.Sprintf("[Other computers looked facts up for its page on the web while it built that (%s). They're in `%s`, which the page reads as it runs, so they aren't written into the page itself. %s]",
		lists, file, shortenForSummary(how, compactJobsMax))
}
