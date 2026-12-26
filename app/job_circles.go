package main

import (
	"errors"
	"strings"
)

// A job's model that goes round in circles. On Dec 24 2026 one of 9 billion parameters was done trying out a small game
// after half a minute, and then wrote its findings for ten more, the same ones over and over, until its window was full;
// the engine that had asked waited for all of it. It's stopped now when it says something for the third time, and what
// it had said by then is its answer.

const (
	circleLook  = 1_500  // characters written between two looks at them
	circleLine  = 25     // characters a line needs to count: short ones come again in any text
	circleLines = 20     // lines in a row that were all there twice before
	circleRun   = 1_500  // characters that repeat with one period, where there are no lines
	circleMost  = 600    // the longest such period
	circleCode  = 20     // times as much of it in code, where rows of a board or a table may well be alike
	circleTail  = 60_000 // characters of the end that are looked at
)

// errJobCircles ends a job's request whose model says the same things over again.
var errJobCircles = errors.New("it went round in circles")

// circlesFrom is where a text begins to say again what stands before it, once it has done so for long (-1: it doesn't).
// code: it's to be a file of code, where the same lines may stand many times.
func circlesFrom(s string, code bool) int {
	times := 1
	if code {
		times = circleCode
	}
	if at := linesAgain(s, circleLines*times); at >= 0 {
		return at
	}
	return wordsAgain(s, circleRun*times)
}

// linesAgain is where the lines begin that all stand further up already, once the last most of them are there for the
// third time at least.
func linesAgain(s string, most int) int {
	type line struct{ at, before int }
	var lines []line
	seen := map[string]int{}
	at := max(len(s)-circleTail, 0)
	for at < len(s) {
		end := strings.IndexByte(s[at:], '\n')
		if end < 0 {
			break // still being written
		}
		if l := strings.TrimSpace(s[at : at+end]); len(l) >= circleLine {
			lines = append(lines, line{at, seen[l]})
			seen[l]++
		}
		at += end + 1
	}
	if len(lines) < most {
		return -1
	}
	for _, l := range lines[len(lines)-most:] {
		if l.before < 2 {
			return -1
		}
	}
	from := len(lines) - most
	for from > 0 && lines[from-1].before > 0 {
		from--
	}
	return lines[from].at
}

// wordsAgain is the same of a text without line breaks: its last most characters repeat what stands a short way before.
func wordsAgain(s string, most int) int {
	const probe = 40
	if len(s) < most+circleMost+probe {
		return -1
	}
	tail := s[len(s)-probe:]
	back := s[len(s)-probe-circleMost : len(s)-1]
	i := strings.LastIndex(back, tail)
	if i < 0 {
		return -1
	}
	period := circleMost - i
	from := len(s)
	for from > period && s[from-1] == s[from-1-period] {
		from--
	}
	if len(s)-from < most {
		return -1
	}
	return from
}

// A chat's reply, or a long task's step, that goes round in circles. On Dec 26 2026 a model of 2 billion parameters wrote
// a page for twelve minutes, 61,000 tokens, the same forty lines again and again with a number that went up in each
// round, and one of 9 billion wrote the same six until its window was full. Whoever sits before it can press Stop; a long
// task has nobody who does. What's let through here is far more than for a job, since it's somebody's own answer: a board
// of a hundred rows alike, a list of platforms by their places. Of the 6,198 replies and thoughts kept on that Mac this
// finds six, all of them such circles.
const (
	roundsMost   = 8      // times the same lines have come, one after the other
	roundsChars  = 6_000  // characters they make up together
	roundsLine   = 12     // characters a line needs to be more than a bracket
	roundsAlike  = 3      // such lines in a round, when each is the same to the last digit
	roundsRow    = 200    // times for a round of fewer: rows of a board are alike
	roundsStill  = 8      // lines in a round that never change, when others count something
	roundsNumber = 10_000 // characters of such rounds
	roundsLong   = 150    // the most lines a round has
)

// roundsFrom is where a text begins to say its last lines over again and again (the end of the first round), -1 when it
// doesn't.
func roundsFrom(s string) int {
	if len(s) < roundsChars {
		return -1
	}
	if from := strings.LastIndexByte(s, '\n') + 1; len(s)-from > roundsChars+circleMost+40 { // a line without an end
		if at := wordsAgain(s[from:], roundsChars); at >= 0 {
			return from + at
		}
	}
	type line struct {
		at           int
		text, number string // number: with # for each number in it
	}
	var lines []line
	for at := max(len(s)-circleTail, 0); at < len(s); {
		end := strings.IndexByte(s[at:], '\n')
		if end < 0 {
			break // still being written
		}
		if l := strings.TrimSpace(s[at : at+end]); l != "" {
			lines = append(lines, line{at, l, digitsRe.ReplaceAllString(l, "#")})
		}
		at += end + 1
	}
	n := len(lines)
	for p := 1; p <= roundsLong && p*roundsMost <= n; p++ {
		k := 0 // lines at the end that are the same as those one round before them
		for i := n - 1; i >= p && lines[i].number == lines[i-p].number; i-- {
			k++
		}
		if k < p*(roundsMost-1) {
			continue
		}
		first := n - k - p
		times, chars := (k+p)/p, len(s)-lines[first].at
		still, all := map[string]bool{}, true
		for i := n - p; i < n; i++ {
			same := true
			for j := i - p; j >= first && same; j -= p {
				same = lines[j].text == lines[i].text
			}
			all = all && same
			if same && len(lines[i].text) >= roundsLine {
				still[lines[i].text] = true
			}
		}
		if all && chars >= roundsChars && (len(still) >= roundsAlike || times >= roundsRow) || len(still) >= roundsStill && chars >= roundsNumber {
			return lines[first+p].at
		}
	}
	return -1
}

// circleWatch looks at a text as it's written.
type circleWatch struct {
	said   strings.Builder
	looked int
}

// add takes what was just written and says whether the text goes round in circles.
func (w *circleWatch) add(s string) bool {
	w.said.WriteString(s)
	if w.said.Len() < w.looked+circleLook {
		return false
	}
	w.looked = w.said.Len()
	return roundsFrom(w.said.String()) >= 0
}

// withoutRounds is a text that went round in circles up to where it began to.
func withoutRounds(s string) string {
	if at := roundsFrom(s); at >= 0 {
		return strings.TrimRight(s[:at], " \t\r\n")
	}
	return s
}

// withoutCircles asks for a text and passes it on as it comes. When its model was stopped going round in circles, the
// repeats are left out at its end; and what it thought in the middle of its answer goes to its thinking.
func withoutCircles(emit func(genEvent), ask func(func(genEvent)) genEvent) genEvent {
	var said, thought strings.Builder
	final := ask(func(ev genEvent) {
		switch ev.Type {
		case "replay", "requeued":
			said.Reset()
			thought.Reset()
		}
		if ev.Type == "replay" || ev.Type == "delta" {
			said.WriteString(ev.Content)
			thought.WriteString(ev.Thinking)
		}
		emit(ev)
	})
	if final.Circles {
		emit(genEvent{Type: "replay", Content: withoutRounds(said.String()), Thinking: thought.String()})
	} else if more, answer, is := answerAfterThinking(said.String()); is && final.Type == "done" {
		emit(genEvent{Type: "replay", Content: answer, Thinking: strings.TrimSpace(thought.String() + "\n\n" + more)})
	}
	return final
}

// circlesNote is what a person reads under such a reply.
const circlesNote = "It went round in circles, writing the same lines over and over, so Chimera stopped it and left the repeats out. Send it again, or give it to a larger model."
