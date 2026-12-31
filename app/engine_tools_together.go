package main

// Calls of one step that only ask and wait go at the same time (1.6.3, Dec 31 2026). A model writes several calls in one step,
// and Chimera ran them one after the other. Asked to put a team to work, one put four questions to other computers in one step:
// each was asked once the one before it had come back or its ten minutes were up, with the other computers idle meanwhile, and
// after 25 minutes the fourth had only just begun.
//
// So the calls that change nothing here and only wait for somebody are all begun before the first has come back. The model gets
// what they gave in the order it wrote them, as ever, and what a step may take in is shared out evenly (toolSet.resultMax).
//
// A reply's toolSet was made for one call at a time, and it stays so: only one of these calls works on it at any moment, and lets
// go of it while it waits (aside). What the toolSet keeps of a call is taken along meanwhile (callOwn).

import (
	"slices"
	"sync"
)

// goBeside are the tools whose calls only ask and wait.
var goBeside = []string{"ask_computer"}

// sideWork is a step's calls that go at the same time.
type sideWork struct {
	mu    sync.Mutex // whoever works on the toolSet has it
	out   int        // how many haven't come back yet, the one at work among them,
	gives int        // and how many tokens those may still give between them (shareNow)
	begun func()     // told once the call that began last only waits: then the next one may begin
	asks  *askRound  // the questions among them (engine_tools_ask_who.go)
}

// goWith is which of a step's calls that are left (their places, in order) go together with the first of them: none but itself,
// unless it only asks and waits. Those go along wherever they stand in the step. A call that's there twice needs no second answer:
// it waits for its turn.
func (ts *toolSet) goWith(calls []engineCall, left []int) []int {
	first := calls[left[0]]
	if len(left) < 2 || !slices.Contains(goBeside, first.name) {
		return []int{left[0]}
	}
	var with []int
	had := map[string]bool{}
	for _, i := range left {
		if c := calls[i]; slices.Contains(goBeside, c.name) && !had[callKey(c)] {
			had[callKey(c)] = true
			with = append(with, i)
		}
	}
	return with
}

// atOnce runs some of a step's calls (which: their places) at the same time, and gives what came of those that ended before the
// reply was stopped, by their places. run runs one.
func (ts *toolSet) atOnce(calls []engineCall, which []int, run func(engineCall) (ToolCall, bool)) map[int]ToolCall {
	say := ts.status
	s := &sideWork{out: len(which), gives: ts.between(len(which)), asks: ts.newAskRound(say)}
	ts.side, ts.status = s, nil // the status line is for all of them
	defer func() { ts.side, ts.status = nil, say }()
	got := map[int]ToolCall{}
	var all sync.WaitGroup
	for _, i := range which {
		c, waits := calls[i], make(chan struct{})
		all.Add(1)
		go func() {
			defer all.Done()
			s.mu.Lock()
			defer s.mu.Unlock()
			begun := sync.OnceFunc(func() { close(waits) })
			defer begun()
			s.begun = begun
			ts.putCall(callOwn{})
			var call ToolCall
			ok := false
			if hydraGuarded("a call of "+c.name, func() { call, ok = run(c) }) != nil { // hydra_net.go
				call, ok = ToolCall{ID: c.id, Name: c.name, Args: c.args, Error: true, Result: "That broke off inside Chimera: do this part another way.", Shown: "Broke off: " + c.name}, true
			}
			if ok {
				got[i] = call
			}
			s.out, s.gives = s.out-1, max(s.gives-len(call.Result)/3, 0)
		}()
		<-waits // the next one begins once this one only waits
	}
	s.asks.begin()
	all.Wait()
	s.asks.end()
	return got
}

// ---------- one toolSet for all of them ----------

// aside is for the part of a call in which it only waits: the step's other calls go on meanwhile. wait must leave the toolSet
// alone.
func (ts *toolSet) aside(wait func()) {
	s := ts.side
	if s == nil {
		wait()
		return
	}
	own, begun := ts.takeCall(), s.begun
	s.mu.Unlock()
	begun()
	defer func() { // also when it breaks off
		s.mu.Lock()
		ts.putCall(own)
	}()
	wait()
}

// callOwn is what a toolSet keeps of the call that runs: all that run, and runCall in engines.go, begin anew with each.
type callOwn struct {
	now                                             string
	reached                                         []place
	worked                                          []func()
	lastFile, lastSum, lastFrom, lastKept, lastUndo string
	lastSaved                                       map[string]string
	lastPic, lastSeen                               *SentPicture
	given                                           []Grant
	readNow                                         fileNow
	stays, pastNow, webNow, anew, partly            bool
}

func (ts *toolSet) takeCall() callOwn {
	return callOwn{ts.now, ts.reached, ts.worked, ts.lastFile, ts.lastSum, ts.lastFrom, ts.lastKept, ts.lastUndo, ts.lastSaved,
		ts.lastPic, ts.lastSeen, ts.given, ts.readNow, ts.stays, ts.pastNow, ts.webNow, ts.anew, ts.partly}
}

func (ts *toolSet) putCall(c callOwn) {
	ts.now, ts.reached, ts.worked, ts.lastFile, ts.lastSum, ts.lastFrom, ts.lastKept, ts.lastUndo, ts.lastSaved = c.now, c.reached, c.worked, c.lastFile, c.lastSum, c.lastFrom, c.lastKept, c.lastUndo, c.lastSaved
	ts.lastPic, ts.lastSeen, ts.given, ts.readNow = c.lastPic, c.lastSeen, c.given, c.readNow
	ts.stays, ts.pastNow, ts.webNow, ts.anew, ts.partly = c.stays, c.pastNow, c.webNow, c.anew, c.partly
}

// ---------- the room for what they give ----------

// shareNow is how many tokens the call that's coming back may give. Calls that go at the same time have between them what they'd
// have had one after another (between), each the same part of it, and what one leaves is there for those that are still out.
func (ts *toolSet) shareNow() int {
	if s := ts.side; s != nil && s.out > 0 {
		return s.gives / s.out
	}
	return ts.between(1)
}

// between is what so many calls may give, one after another: each at most a quarter of the room that's left, and in a big window
// all that the next step doesn't need.
func (ts *toolSet) between(calls int) (all int) {
	room := ts.room
	for range calls {
		most := room / 4
		if ts.top >= bigWindow {
			most = max(most, room-workRoom(ts.top))
		}
		most = min(most, toolResultMax/3)
		all, room = all+most, room-most
	}
	return all
}
