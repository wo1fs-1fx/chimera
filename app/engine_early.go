package main

import (
	"encoding/json"
	"maps"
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

// Nor does it wait behind the web (Dec 24 2026). Asked for a history of 45 games, Qwen 4 wrote three calls for their
// pictures and then four jobs, and three computers had nothing to do for the minutes the pictures took. All the calls of
// a turn were settled before any of them gave something back, so the jobs go first when what they take with them is there.

// goesEarly are the calls that may run while the rest of a turn is written: quick ones, whose results wait.
// handsOver are the ones worth it, and goesApart those that take their time and that nothing in the turn waits for, but
// for the files they bring.
var (
	handsOver = []string{"start_jobs", "make_assets"}
	goesEarly = append([]string{"write_file", "edit_file", "read_file", "list_files", "search_files"}, handsOver...)
	goesApart = []string{"web_search", "read_url", "look_up", "find_pictures", "download_file"}
)

// earlyCalls is a turn's calls as they come in, and those run before its end.
type earlyCalls struct {
	run  func(engineCall) (ToolCall, bool) // false: it was stopped
	free func(engineCall) bool             // whether all that a call which hands work over takes with it is there

	mu    sync.Mutex
	seen  []engineCall // the turn's complete calls, in order
	began map[int]bool // which of them have been set going
	recs  map[int]ToolCall
	last  chan struct{}
}

// complete takes a call as the next one begins: with it, when it hands work over, those before it go, but for the ones
// it needn't wait for.
func (x *earlyCalls) complete(c engineCall) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.seen = append(x.seen, c)
	if !slices.Contains(handsOver, c.name) {
		return
	}
	var todo []int
	apart := false
	for i, s := range x.seen {
		switch {
		case x.began[i]:
		case slices.Contains(goesEarly, s.name):
			todo = append(todo, i)
		case slices.Contains(goesApart, s.name) && x.free != nil:
			apart = true
		default:
			return
		}
	}
	if x.began == nil {
		x.began, x.recs = map[int]bool{}, map[int]ToolCall{}
	}
	for _, i := range todo {
		x.began[i] = true
	}
	seen, before, done := slices.Clone(x.seen), x.last, make(chan struct{})
	x.last = done
	go func() {
		defer close(done)
		if before != nil {
			<-before
		}
		for _, i := range todo {
			if apart && slices.Contains(handsOver, seen[i].name) && !x.free(seen[i]) {
				continue // a file it takes comes from a call before it: it goes in its order, once the turn is over
			}
			rec, ok := x.run(seen[i])
			if !ok {
				return
			}
			x.mu.Lock()
			x.recs[i] = rec
			x.mu.Unlock()
		}
	}()
}

// wait is what the calls run early came to, by their places in the turn, once they're all done.
func (x *earlyCalls) wait() map[int]ToolCall {
	x.mu.Lock()
	last := x.last
	x.mu.Unlock()
	if last != nil {
		<-last
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.recs == nil {
		return map[int]ToolCall{}
	}
	return x.recs
}

// inTurn is what a turn's calls came to, in the order they were written.
func inTurn(recs map[int]ToolCall) (out []ToolCall) {
	for _, i := range slices.Sorted(maps.Keys(recs)) {
		out = append(out, recs[i])
	}
	return out
}

// nextCall is which of a turn's calls that are left (their places, in order) runs next: the first, but work for others
// goes before calls that take their time (goesApart), and so does what's written for it.
func nextCall(calls []engineCall, left []int, free func(engineCall) bool) int {
	if !slices.Contains(goesApart, calls[left[0]].name) {
		return 0
	}
	first := -1 // the first of the calls before the hand-over that goes with it
	for k, i := range left {
		switch name := calls[i].name; {
		case slices.Contains(handsOver, name):
			if first >= 0 {
				return first
			}
			if free(calls[i]) {
				return k
			}
			return 0
		case slices.Contains(goesApart, name):
		case slices.Contains(goesEarly, name):
			if first < 0 {
				first = k
			}
		default:
			return 0
		}
	}
	return 0
}

// takesOnlyWhatsThere says whether every file a hand-over takes with it is in the chat's folder already.
func (ts *toolSet) takesOnlyWhatsThere(c engineCall) bool {
	if c.name != "start_jobs" {
		return true
	}
	var a struct {
		Jobs json.RawMessage `json:"jobs"`
	}
	if json.Unmarshal(c.args, &a) != nil {
		return false
	}
	asks, err := readJobAsks(a.Jobs)
	if err != nil {
		return false
	}
	for _, k := range asks {
		files, err1 := wordList(k.Files)
		show, err2 := wordList(k.Show)
		if err1 != nil || err2 != nil {
			return false
		}
		for _, p := range append(files, show...) {
			p, _, _ = jobSightOf(p)
			if _, _, err := ts.where(p); err != nil {
				return false
			}
		}
	}
	return true
}
