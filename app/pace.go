package main

// How often Chimera looks at things and speaks to the network while nothing is going on. A laptop that
// lends its models all day should hardly notice it: so what can wait for a word waits for it, and what
// has to be looked at is looked at as often as it matters now. Somebody looking at the page, on this
// computer or another one in the network, brings everything back to the pace it always had.

import (
	"sync"
	"time"
)

// nudge is a word to a loop that waits for one. One that isn't taken yet is enough: more don't add up.
// Its zero value is ready.
type nudge struct {
	once sync.Once
	c    chan struct{}
}

// C is where the loop waits.
func (n *nudge) C() chan struct{} {
	n.once.Do(func() { n.c = make(chan struct{}, 1) })
	return n.c
}

func (n *nudge) give() { signal1(n.C()) }

const (
	// hubGone is how long the hub hasn't answered when this computer asks for it less often.
	hubGone = 2 * time.Minute
	// beatOut is how often a computer in no network makes sure that it isn't: joining one says so itself.
	beatOut = time.Minute
	// beatGather is how long what changes here is gathered before the hub is told.
	beatGather = 500 * time.Millisecond
)

// beatRest is the heartbeat's pace (beatEvery, 3 s, while it matters; hub_reach.go) while nobody looks
// at any Chimera in the network, nothing runs here, and the hub is one that says so: 5 s. Two in a row
// may still get lost before the hub takes this computer for off (offlineAfter), and anything new here is
// told at once (stirred).
func beatRest() time.Duration { return beatEvery * 5 / 3 }

// beatAway is its pace once the hub has been gone for a while: 10 s.
func beatAway() time.Duration { return beatEvery * 10 / 3 }

// watching says whether somebody is looking at this computer's Chimera: a window or a phone has its
// page open.
func (a *App) watching() bool {
	a.subMu.Lock()
	defer a.subMu.Unlock()
	return len(a.subs) > 0
}

// looked is called as a window or a phone opens the page: the network's computers are asked for at
// once, and this one's load is read, so what it shows of them is of this moment.
func (a *App) looked() {
	a.load.sooner.give()
	a.tools.looked()
	if a.node != nil {
		signal1(a.node.beatNow)
	}
}

// waitBeat waits until the hub should hear from this computer again: after beatPace, at once when
// asked (beatNow), and when something here changed that it hasn't heard. False: Chimera quits.
func (n *Node) waitBeat() bool {
	t := time.NewTimer(n.beatPace())
	defer t.Stop()
	for {
		select {
		case <-n.app.quit:
			return false
		case <-n.beatNow:
			return true
		case <-t.C:
			return true
		case <-n.stirred:
		}
		select {
		case <-n.app.quit:
			return false
		case <-n.beatNow:
			return true
		case <-time.After(beatGather):
		}
		if n.newToTell() {
			return true
		}
	}
}

// beatPace is how long the hub can go without a word from this computer now.
func (n *Node) beatPace() time.Duration {
	if !n.app.config().Joined() {
		return beatOut
	}
	n.mu.Lock()
	busy, down := len(n.running) > 0 || n.draining || n.connecting, n.downAt
	n.mu.Unlock()
	switch {
	case n.app.watching() || busy:
		return beatEvery
	case !down.IsZero() && time.Since(down) > hubGone:
		return beatAway()
	case !down.IsZero() || n.beats.watched.Load():
		return beatEvery
	}
	return beatRest()
}

// newToTell says whether this computer would tell the hub something it hasn't heard. How hard it's
// working is left out: that changes with every reading, and loadLoop says when it matters.
func (n *Node) newToTell() bool {
	cfg := n.app.config()
	if !cfg.Joined() {
		n.mu.Lock()
		defer n.mu.Unlock()
		return n.hubOK || n.snap != nil || n.hubErr != "" // it left: the heartbeat clears these
	}
	return n.beats.differ(cfg, n.says(cfg))
}
