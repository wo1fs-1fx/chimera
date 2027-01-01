package main

// A long job goes on by itself (1.6.4, Dec 31 2026), when it's written by a model in Ollama with tools. Such a reply used to stop
// where all its person could say was "Go on.", and now the same reply goes on there:
//
//   - once it had gone back to its tools 60 times. Nothing is said to the model: its next call simply runs.
//   - when a call it was writing was longer than the room it had left. Ollama hands a call over once it's whole, and throws away one
//     that's cut off without a word, a whole page with it. The model is told, and how to write a long file in parts (lostLine).
//   - when it ended because make_assets had nothing left for it of what one message may have made. It may have as much again, once in
//     a reply: that's what has the graphics chips of all computers at work (againLine, and ranDry in engine_tools_assets.go).
//
// Past 60 steps it goes on for as long as it gets somewhere: since the last time it has to have changed a file or had something made
// (isNew). New results are no sign of that: one read its own page piece by piece, in 50 steps with 50 different results, and changed
// nothing in it. A call that was cut off twice in a row, with nothing of that kind in between, has room made for it first, and a
// third time it's over.
//
// What "Go on." gave a reply anew it has anew (limitsAnew), its calls also as they run out within its 60 steps (toolSet.more). The
// reply's note says how often it went on, and after what. It happens goesMost times at most, never later than goesFor, and a reply that
// has gone on is over after the step it's at once goesEnd has passed. One that goes in circles still ends at once (after, in
// ollama_slips.go). A script's step makes a call again that was cut off, but doesn't go on past its steps and its allowance, and nor
// does a reply whose answer is there, and that's only sent back to put something right (stays).

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	goesMost = 4 // times one reply goes on,
	lostMost = 2 // and times in a row for a call that was cut off, with nothing changed in between

	// Why it did, for the reply's note.
	onSteps = "after %d steps"
	onLost  = "after a step that was too long for its window"
	onMade  = "after it had used up the pictures or 3D models one message can have"
)

// goesFor is how long after it began a reply may still go on, and goesEnd when one that has gone on is asked for its last word
// (variables, for tests).
var goesFor, goesEnd = 90 * time.Minute, 2 * time.Hour

// goesOn says whether a reply goes on where it would have stopped, why saying where that is, and counts it.
func (l *ollamaLoop) goesOn(why string) bool {
	if l == nil || l.last || len(l.on) >= goesMost || time.Since(l.began) >= goesFor {
		return false
	}
	if l.newer > 0 {
		l.lost = 0
	}
	switch why {
	case onLost:
		if l.lost++; l.lost > lostMost {
			return false
		}
	case onMade:
		if slices.Contains(l.on, onMade) {
			return false
		}
	default:
		if l.newer == 0 {
			return false
		}
	}
	stays := l.stays()
	if stays && why != onLost {
		return false
	}
	if l.on, l.newer = append(l.on, why), 0; !stays { // else it makes that call again with the steps and the calls it has left
		l.renews()
	}
	return true
}

// renews has its steps and its limits begin anew.
func (l *ollamaLoop) renews() {
	l.from = l.rounds
	l.forget() // a call that one of its limits turned down may be made again as it was
	if l.anew != nil {
		l.anew()
	}
}

// stays says whether it has to end where its steps and its allowance do: a script's step, one in a chat whose tools the person has
// switched off meanwhile (may), and a reply that only puts something right any more (mends).
func (l *ollamaLoop) stays() bool { return l.mending || l.may != nil && !l.may() }

// mends is told that the reply's answer is there, and that it's sent back to put something right, or to take in what was looked up for
// it. For all of that together it has the steps of one reply, and it doesn't go on after them: the person waits for an answer that's ready.
func (l *ollamaLoop) mends() {
	if l != nil && !l.stays() {
		l.mending = true
		l.renews()
	}
}

// mayGoOn says whether a reply may go on by itself where it would have stopped. A script's step may not: whoever leads its run says how long
// that is, and may have given it a time. Nor may one whose chat has lost its tools since it began (Let it use this computer).
func (g *GenManager) mayGoOn(gen *generation) bool {
	if gen.led {
		return false
	}
	s, err := g.app.sessions.Get(gen.sessionID)
	return err == nil && (s.ToolsOn || gen.tools.run.OnlyPrograms && len(s.WorkIn) > 0)
}

// wentOn says whether it did, so far.
func (l *ollamaLoop) wentOn() bool { return l != nil && len(l.on) > 0 }

// isNew says whether a call that went well brought the work further: it changed a file, other than back to what that had held before
// in this reply, or had something made. Asking somebody, opening an app and a command that changed no file don't.
func (l *ollamaLoop) isNew(c ToolCall) bool {
	switch {
	case slices.Contains(goBeside, c.Name), c.Name == "computer", c.Name == "run_command" && !strings.Contains(c.Result, "\nFiles: "),
		c.Name == "organize_files" && c.Undo == "": // (it was all in place)
		return false
	case c.Sum == "":
		return true
	}
	had := l.sums[c.Sum]
	l.sums[c.from], l.sums[c.Sum] = true, true
	return !had
}

// limitsAnew gives a reply that goes on what a new one would have: its calls, its writes, and its searches and pages on the web.
// What has graphics chips at work or fills the drive holds for the whole reply: new materials, downloads, and pictures and models but
// for the once (allowAnew). So do messages, reminders, things opened, and every no of the person's.
func (ts *toolSet) limitsAnew() {
	if ts == nil {
		return
	}
	ts.calls, ts.writes, ts.webSearches, ts.webReads, ts.picSearches = 0, 0, 0, 0, 0
	delete(ts.toldOnce, "few calls left")
}

// ---------- a call that was cut off ----------

const (
	// lostMark begins the line that has a model make a call again that was cut off. The page knows it by its start.
	lostMark = "[Chimera: your last call was cut off"
	lostSays = "Its last step was too long for the room it had left: having it do that in parts…"

	lostLeast  = 256 // tokens that nobody has seen: so many such a call has at the least
	lineTokens = 25  // about what a line of a page takes
	// lostRoom is the most that call may take the next time. It's to come in parts then, and one that never ends, in a model that writes
	// the same line over and over, would have the computer for another hour each time, with nothing to see (124,000 tokens on a Mac Studio).
	lostRoom = 32_768
)

// lostCall says whether a request ended in the middle of a call. All there is to tell by is that it wrote more tokens than there are
// words: more than one for every two bytes (36 whole replies had 2.6 to 4.4 bytes a token), and more than came. Each token comes in a
// piece of its own, so a table of figures, where each digit is one, has about as many pieces. What came all the same, and not by itself:
// a letter of several bytes may have taken a token for each of them, and comes once it's whole. And Ollama's parsers keep every blank
// back, and a < or [ that may begin a call, until they've seen the next word.
func (p enginePart) lostCall() bool {
	said := p.thinking + p.content
	came := p.pieces + len(said) - utf8.RuneCountInString(said)
	for _, r := range said {
		if unicode.IsSpace(r) || r == '<' || r == '[' {
			came++
		}
	}
	said = strings.TrimSpace(said)
	return p.finish == "length" && len(p.calls) == 0 && !p.circles && (said == "" || p.completion > len(said)/2+lostLeast && p.completion-came > lostLeast)
}

// lostLine has a model make that call again: how a long file goes in parts, with write_file among its tools (names), and what it had
// thought on the way to its call. room is what its window has left.
func lostLine(thought string, names []string, room int) string {
	had := ""
	if strings.TrimSpace(thought) != "" {
		excerpt := thinkingExcerpt(thought, min(carryOnRead, room/2))
		fence := tickFence(excerpt)
		had = "\n\nWhat you had thought:\n" + fence + "\n" + excerpt + "\n" + fence
		room -= estimateTokens(had)
	}
	line := lostMark + ": it was longer than the room you had left in your window. Nothing of it was done. Make it again in smaller parts"
	if !slices.Contains(names, "write_file") {
		return line + ", one call after another.]" + had
	}
	return line + fmt.Sprintf(`. A long file goes in several calls this time: write_file with its first part, about %d lines at most, then write_file with mode "append" for each part after that, until all of it is there. `+
		`In a file that's already there, change only what has to change, with edit_file.]`, max(room/2/lineTokens/50*50, 50)) + had
}

// ---------- its window full, and no answer yet ----------

const (
	// fullMark begins the line that asks a reply for its last word whose window filled up before it had answered (asksLast in engines.go).
	// The page knows it by its start.
	fullMark = lastWordMark + ": your window filled up"
	fullSays = "Its window filled up before it had answered: having it finish with what it has…"
)

// whenFullLine asks for that: it was thinking, or in the middle of a call, which is lost.
func whenFullLine(lost bool) string {
	return fullMark + map[bool]string{true: " in the middle of a call, so nothing of that one was done", false: " while you were still thinking"}[lost] +
		". Answer the person now, in words, with what there is: what you made and where it is, what you found, and plainly what's left to do. " +
		"Don't say anything was done unless a result above says it was. They can ask you to go on.]"
}

// fullNote is the reply's note on that.
func fullNote(name string, lost bool) string {
	if lost {
		return name + " ran out of room in the middle of a call to one of its tools, so nothing of that call was done, and Chimera asked it to finish with what it had. Ask it to go on, in smaller steps."
	}
	return name + "'s window filled up while it was still thinking, so Chimera asked it to finish with what it had. Ask it to go on if there's more to do."
}

// ---------- what one message may have made, used up ----------

const (
	// againMark begins the line that has a reply go on with a new allowance. Its answer goes along, since that says what's still to
	// be made (goneOver). The page knows it by its start.
	againMark = twinLineMark + "go on with it"
	againLine = againMark + ": you can have as many pictures and models made again as this reply has had so far. Do what's still to be done. " +
		"Once all of it is there, give your answer again, whole" + twinOnlyNew + " If nothing is left to do, give your answer again as it was.]"
	againSays = "It had used up the pictures or 3D models one message can have. It gets as many again, and goes on…"
)

// answerStands gives the person the answer that their reply had given before it was sent back, where no whole one came after that: it was
// stopped, it broke off, or it ran out of room. Remus and the facts see to theirs (twinKeep, factsOver), but not in a reply that broke off
// once it had gone on, since that one is done. What was tried out has its answer back by then, whatever its own line says (triedOver).
func (gen *generation) answerStands(final genEvent) {
	content, thinking, _ := gen.Snapshot()
	if final.Type == "done" && !final.broke && final.DoneReason != "length" && strings.TrimSpace(content) != "" {
		return
	}
	for _, r := range slices.Backward(gen.Rounds()) {
		switch {
		case strings.HasPrefix(r.PickUp, triedLineMark), strings.HasPrefix(r.PickUp, triedBackMark):
			return
		case r.goneOver():
			gen.emit(genEvent{Type: "replay", Content: r.Text, Thinking: thinking})
			return
		}
	}
}

// asksOn says whether a step's line has the model go on with what it was at: with its answer, a call that was cut off, or all of it. So does
// the one that asks for its last word: over the next message it would forbid the tools for that one, too.
func asksOn(line string) bool {
	return strings.HasPrefix(line, enoughMark) || strings.HasPrefix(line, lostMark) || strings.HasPrefix(line, againMark) || strings.HasPrefix(line, lastWordMark)
}

// ---------- a chat with such a reply ----------

// manySteps says whether a chat with a model in Ollama has more steps than one reply could have before it went on by itself, in one reply
// or in all of them. Made as small as they go (compactRound) they may still take more than its window, where nothing but its words counted
// for a summary: the next message, and each one after it, would have ended in "too long" (in a 32K window that was so after 72 steps in
// three replies, Jan 1 2027). Every other chat counts as it always did, also one that an engine wrote those in: its steps aren't sent to
// another model (keepsReplyWork). (sumsAlone in web/app.js.)
func manySteps(sess *Session) bool {
	st, n := sess.Start, 0
	if !st.inOllama() {
		return false
	}
	for _, m := range sess.Messages {
		if !keepsReplyWork(m, []string{strings.TrimPrefix(st.Engine, ollamaEngine)}, st.ToolsSince) {
			continue
		}
		for _, r := range m.Rounds {
			if len(r.Calls) > 0 {
				n++
			}
		}
	}
	return n > loopRounds
}
