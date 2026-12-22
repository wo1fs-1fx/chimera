package main

import (
	"slices"
	"sync"
)

// Work for others goes as soon as it's written (Dec 22 2026). A model writes the calls of a turn one after
// another, and Chimera ran them once the turn was over. Handing over jobs, Qwen3.8 Flash Next went on in the
// same turn with a file of its own, both times it had the freedom to: its three jobs were written at 6.8
// minutes and handed over at 11.7, once it had written a style sheet of 1,067 lines, with three computers idle
// meanwhile.
//
// So a call that hands work over runs as the next one begins, which says it's complete, after the calls
// before it in the turn (a brief the jobs take with them, say). The rest run once the turn is over, as before,
// and the model has every call's result then, in its order: the turn reads the same.

// goesEarly are the calls that may run while the rest of a turn is written: quick ones, whose results wait.
// handsOver are the ones worth it.
var (
	handsOver = []string{"start_jobs", "make_assets"}
	goesEarly = append([]string{"write_file", "edit_file", "read_file", "list_files", "search_files"}, handsOver...)
)

// earlyCalls is a turn's calls as they come in, and those run before its end.
type earlyCalls struct {
	run func(engineCall) (ToolCall, bool) // false: it was stopped

	mu    sync.Mutex
	seen  []engineCall // the turn's complete calls, in order
	began int          // how many of them have been set going
	recs  []ToolCall   // what those came to
	last  chan struct{}
}

// complete takes a call as the next one begins: with it, when it hands work over, those before it go.
func (x *earlyCalls) complete(c engineCall) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.seen = append(x.seen, c)
	if !slices.Contains(handsOver, c.name) || slices.ContainsFunc(x.seen, func(c engineCall) bool { return !slices.Contains(goesEarly, c.name) }) {
		return
	}
	todo, before, done := slices.Clone(x.seen[x.began:]), x.last, make(chan struct{})
	x.began, x.last = len(x.seen), done
	go func() {
		defer close(done)
		if before != nil {
			<-before
		}
		for _, c := range todo {
			rec, ok := x.run(c)
			if !ok {
				return
			}
			x.mu.Lock()
			x.recs = append(x.recs, rec)
			x.mu.Unlock()
		}
	}()
}

// wait is what the calls run early came to, once they're all done: the turn's first ones.
func (x *earlyCalls) wait() []ToolCall {
	x.mu.Lock()
	last := x.last
	x.mu.Unlock()
	if last != nil {
		<-last
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.recs
}
