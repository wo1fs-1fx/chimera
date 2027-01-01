package main

// A long job goes on by itself (1.6.4, Dec 31 2026), when it's written by a model in Ollama with tools. Such a reply used to stop
// where all its person could say was "Go on.": once it had gone back to its tools 60 times. Now the same reply goes on there, for as
// long as it gets somewhere: since the last time it has to have changed a file or had something made (isNew). New results are no
// sign of that: one read its own page piece by piece, in 50 steps with 50 different results, and changed nothing in it.
//
// Nothing is said to the model: its next call simply runs, and what "Go on." gave a reply anew it has anew (limitsAnew). The
// line under the reply says how often it went on, and after what. It happens goesMost times at most, never later than goesFor,
// and a reply that has gone on is over after goesEnd. One that goes in circles still ends at once (after, in ollama_slips.go).

import (
	"slices"
	"strings"
	"time"
)

const (
	goesMost = 4 // times one reply goes on

	// Why it did, for the line under the reply.
	onSteps = "after %d steps"
)

// goesFor is how long after it began a reply may still go on, and goesEnd when one that has gone on is asked for its last word
// (variables, for tests).
var goesFor, goesEnd = 90 * time.Minute, 2 * time.Hour

// goesOn says whether a reply goes on where it would have stopped, why saying where that is, and counts it.
func (l *ollamaLoop) goesOn(why string) bool {
	if l == nil || l.last || l.newer == 0 || len(l.on) >= goesMost || time.Since(l.began) >= goesFor {
		return false
	}
	l.on, l.from, l.newer = append(l.on, why), l.rounds, 0
	if l.anew != nil {
		l.anew()
	}
	return true
}

// isNew says whether a call that went well brought the work further: it changed a file, other than back to what that had held before
// in this reply, or had something made. Asking somebody, opening an app and a command that changed no file don't.
func (l *ollamaLoop) isNew(c ToolCall) bool {
	switch {
	case slices.Contains(goBeside, c.Name), c.Name == "computer", c.Name == "run_command" && !strings.Contains(c.Result, "\nFiles: "):
		return false
	case c.Sum == "":
		return true
	}
	had := l.sums[c.Sum]
	l.sums[c.from], l.sums[c.Sum] = true, true
	return !had
}

// limitsAnew gives a reply that goes on what a new one would have: its calls, its writes, and its searches and pages on the web.
// What has graphics chips at work or fills the drive (materials, downloads) holds for the whole reply, and so do messages,
// reminders, things opened, and every no of the person's.
func (ts *toolSet) limitsAnew() {
	if ts == nil {
		return
	}
	ts.calls, ts.writes, ts.webSearches, ts.webReads, ts.picSearches = 0, 0, 0, 0, 0
	delete(ts.toldOnce, "few calls left")
}
