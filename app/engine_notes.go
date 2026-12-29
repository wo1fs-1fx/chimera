package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Notes before room is made. Once a reply's steps fill its engine's window, what it was given and what it thought are
// taken out of what's sent (engine_compact.go), and its model went on from the names of its calls alone. On Dec 24 2026
// the maker of a book had worked out fourteen corrections in its thinking, each with its new words, and had read the four
// files they were for. Then 87,000 tokens made way, and in its next step it made up other corrections instead: two real
// games left the book, and two that never existed stayed. So, with all of it still there, its model writes down what it
// needs to go on, and those notes stay.
//
// It takes telling that it doesn't know them any more, too. Asked to put a checker's findings into the book, it went by
// what it took for its memory of them ("already read it") and listed a dozen that were in no file.

const (
	selfNotesMost  = 4096 // tokens its notes may take, and
	selfNotesLeast = 1024 // in a small window

	selfNotesAskMark = "[Chimera: your window is nearly full."
	selfNotesMark    = "[Chimera: your window was nearly full, so what the tools had given you before this and what you had thought were taken out of it."
	selfNotesLine    = selfNotesMark + " Below are the notes you wrote for yourself just before, with all of it there: go on from them. " +
		"You don't have the words of the files and pages you read then any more, so read a part again before you change it or quote it.]\n\n%s\n%s\n%s"
	selfNotesAsk = selfNotesAskMark + " Before you go on, room is made in it: what the tools have given you in this reply and what you have thought so far are taken out%s. " +
		"The person's messages, your own words and which calls you made stay. So write down now, as notes for yourself, what you'll need from here on. Don't go on with the work yet, and don't call any tools.\n" +
		"- what is done, and in which files\n" +
		"- what is still to do, in its order. Every change you have worked out: its file, its place there, and its new words exactly as they're to be\n" +
		"- the facts, figures, names and decisions the rest hangs on, and where each comes from\n" +
		"Leave out what you can simply read again: name its file or page. Plain notes, at most about %s words, nothing before or after them.]"
	selfNotesNone  = selfNotesMark + " So you don't know any more what was in those files, pages and results, also where it seems that you do: read again what you need of them before you build on it.]"
	selfNotesAgain = ", and so are your earlier notes, so take over what still counts of them"
)

// forgotLine goes with the person's message when a chat's earlier replies no longer fit whole.
const forgotLine = "[Chimera: this chat doesn't fit your window whole any more. Of your earlier replies you have your own words and which calls you made, but not what your tools gave you then, nor what you thought. " +
	"So you don't know any more what was in those files, pages and results, also where it seems that you do: read again what you need of them before you build on it.]"

// selfNotesRoom is how many tokens a model's notes may take of its window.
func selfNotesRoom(window int) int { return min(max(window/16, selfNotesLeast), selfNotesMost) }

func isNotes(r ToolRound) bool { return strings.HasPrefix(r.PickUp, selfNotesMark) }

// writeNotes has an engine's model write down what it needs from its rounds before they're made smaller, and gives the
// round that says so, with those notes when there are any (ok). sent is all that the window holds now, the newest round
// last, and left what it has left: earlier rounds may have been made smaller in it before. (The second time in a reply
// they went whole again, on Dec 24 2026, 178,000 tokens into a window of 131,072, and nothing was written down.)
func (m *EngineManager) writeNotes(ctx context.Context, e *engine, s *seat, spec EngineSpec, sent []map[string]any, rounds []ToolRound, toolDefs json.RawMessage,
	sampling map[string]any, adopted bool, window, left int, pics *picLoader) (rec ToolRound, ok bool) {
	rec.PickUp = selfNotesNone
	again := ""
	for _, r := range rounds {
		if isNotes(r) {
			again = selfNotesAgain
		}
	}
	most := selfNotesRoom(window)
	ask := fmt.Sprintf(selfNotesAsk, again, fmtNum(most/2/100*100))
	need := most + estimateTokens(ask)
	if left < need { // what the newest calls gave stays where it is after this, so it can be left out here
		newest := rounds[len(rounds)-1]
		small, n := compactRound(newest, false), len(roundMessagesWith(newest, pics))
		if left += roundTokensWith(newest, pics) - roundTokensWith(small, pics); left < need || n > len(sent) {
			return rec, false
		}
		sent = append(slices.Clone(sent[:len(sent)-n]), roundMessagesWith(small, pics)...)
	}
	notes, failed := m.askSelf(ctx, e, s, window-left-512, spec, sent, toolDefs, sampling, adopted, ask, most)
	if failed != "" || len(notes) < 40 {
		return rec, false
	}
	fence := tickFence(notes)
	return ToolRound{PickUp: fmt.Sprintf(selfNotesLine, fence, notes, fence)}, true
}
