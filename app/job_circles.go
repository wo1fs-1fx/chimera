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
