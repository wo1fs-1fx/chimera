package main

// How often Chimera looks at things and speaks to the network while nothing is going on. A laptop that
// lends its models all day should hardly notice it: so what can wait for a word waits for it, and what
// has to be looked at is looked at as often as it matters now. Somebody looking at the page, on this
// computer or another one in the network, brings everything back to the pace it always had.

import (
	"fmt"
	"sync"
	"sync/atomic"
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

// beatShortWait is how long the hub has to answer one that says only what changed: less than a whole
// one's six seconds, so that after one lost on the way at rest there's time for two more before the hub
// takes this computer for off.
var beatShortWait = 4 * time.Second

// beatRest is the heartbeat's pace (beatEvery, 3 s, while it matters; hub_reach.go) while nobody looks
// at any Chimera in the network, nothing runs here, and the hub is one that says so: 5 s. Two in a row
// may still get lost before the hub takes this computer for off (offlineAfter; beatShortWait), and
// anything new here is told at once (stirred).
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
	a.tools.pageOpened()
	a.cable.Kick()
	if a.node != nil {
		signal1(a.node.beatNow)
	}
}

// waitBeat waits until the hub should hear from this computer again: beatPace after the last heartbeat
// began (so one that got no answer is made up for at once), at once when asked (beatNow), and when
// something here changed that the hub hasn't heard. False: Chimera quits.
func (n *Node) waitBeat(last time.Time) bool {
	defer n.app.lookAround(&n.around)
	t := time.NewTimer(n.beatPace() - time.Since(last))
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

// ---------- the other loops ----------

// surroundings are what this computer's were at the last look. Its heartbeats look, since they go on
// whatever else rests.
type surroundings struct {
	at      time.Time // the last look
	addrsAt time.Time // the last one at the addresses
	addrs   string
}

const (
	sleptLeast   = 2 * time.Minute  // no heartbeat for so long: this computer slept
	addrsEvery   = 30 * time.Second // how often its addresses are looked at
	mergeFirst   = 3 * time.Second  // after an open host starts, it looks for another one (mergeLoop), then
	mergeEvery   = 20 * time.Second // so often, for
	mergeQuick   = 5 * time.Minute  // this long after it started, woke or came to another network; and
	mergeRest    = 5 * time.Minute  // how often otherwise
	monitorEvery = 2 * time.Second  // the hub's own look while it has steps, and
	monitorRest  = 5 * time.Second  // while it has none
	cableEvery   = 5 * time.Second  // looking for a cable while there's one or a window is open, and
	cableRest    = 30 * time.Second // otherwise
	pausedLook   = 10 * time.Second // while lending is paused: what ends that says so itself
	idleLook     = 5 * time.Minute  // at engines that run, at most this far apart
	lookSlowly   = 2 * time.Minute  // for a hub that has been gone for
	lookedLong   = 10 * time.Minute // this long

	autoPoolEvery = 30 * time.Second // a computer in no network tries to get into one
)

// moved says whether this computer slept since the last look, or has other addresses than then.
func (r *surroundings) moved(now time.Time, addrs func() string) bool {
	wall := now.Round(0) // the clock on the wall: the other one stands still in its sleep
	slept := !r.at.IsZero() && wall.Sub(r.at) > sleptLeast
	r.at = wall
	if !slept && !r.addrsAt.IsZero() && wall.Sub(r.addrsAt) < addrsEvery {
		return false
	}
	was, first := r.addrs, r.addrsAt.IsZero()
	r.addrs, r.addrsAt = addrs(), wall
	return slept || !first && r.addrs != was
}

// lookAround has the loops that look for other computers look again at once when this one slept or
// came to another network: their clocks stood still, and what they knew may no longer be so.
func (a *App) lookAround(r *surroundings) {
	if !r.moved(time.Now(), func() string { return fmt.Sprint(localAddresses()) }) {
		return
	}
	a.hubMoved.Store(true)
	a.hubWatch.give()
	a.hubMu.Lock()
	h := a.hub
	a.hubMu.Unlock()
	if h != nil {
		h.rest.moved.Store(true)
		h.rest.lookOut.give()
	}
	a.cable.Kick()
}

// watchRest is how long staleHubWatch has nothing to do unless it's told of something (hubWatch); fix,
// look and tailscale are when it last did each of its jobs.
func (a *App) watchRest(fix, look, tailscale time.Time) time.Duration {
	cfg, due := a.config(), 60*watchTick
	down := a.node.hubDownFor()
	switch {
	case cfg.Hosting:
	case !cfg.Joined():
		due = autoPoolEvery - time.Since(fix)
	case down == 0:
		if !viaTailscale(cfg.HubAddress, cfg.HubAddrs) {
			due = tailscaleEvery - time.Since(tailscale)
		}
	case down < hubLookAfter:
		due = hubLookAfter - down
	default:
		due = lookPace(down) - time.Since(look)
	}
	return max(due, watchTick)
}

// lookPace is how often a hub that has been gone for down is looked for.
func lookPace(down time.Duration) time.Duration {
	if down > lookedLong {
		return max(hubLookEvery, lookSlowly)
	}
	return hubLookEvery
}

// waitWatch waits until staleHubWatch has something to do: rest long, or watchTick after it's told of
// something. False: Chimera quits.
func (a *App) waitWatch(rest time.Duration) bool {
	select {
	case <-a.quit:
		return false
	case <-time.After(rest):
		return true
	case <-a.hubWatch.C():
	}
	select {
	case <-a.quit:
		return false
	case <-time.After(watchTick):
		return true
	}
}

// waitChange waits, while lending is paused, for something here to change (notify), for a word to the
// lending loop, or for pausedLook.
func (n *Node) waitChange() {
	select {
	case <-n.wake:
	case <-n.paused.C():
	case <-time.After(pausedLook):
	case <-n.app.quit:
	}
}

// hubRest is when a hub's own loops look next.
type hubRest struct {
	stepIn  nudge        // a step came: monitor looks closely from now on
	lookOut nudge        // mergeLoop should look around now
	moved   atomic.Bool  // because this computer slept, or is on another network
	looked  atomic.Int64 // when mergeLoop last looked around, in nanoseconds
	since   time.Time    // from when on it looks often; its own
}

// waitMonitor waits for the hub's next look at its computers and steps, at next, or two seconds after a
// step came. False: the hub stopped.
func (h *Hub) waitMonitor(next time.Time) bool {
	for {
		select {
		case <-h.stop:
			return false
		case <-time.After(time.Until(next)):
			return true
		case <-h.rest.stepIn.C():
			if soon := time.Now().Add(monitorEvery); soon.Before(next) {
				next = soon
			}
		}
	}
}

// monitorPaceLocked is how long the hub can go without a look: a while when no step waits or runs and
// all is saved. That a computer went away it sees by the time of its last word, whenever it's asked.
func (h *Hub) monitorPaceLocked() time.Duration {
	if h.dirty || h.lib.dirty {
		return monitorEvery
	}
	for _, st := range h.steps {
		if !isTerminal(st.Status) {
			return monitorEvery
		}
	}
	return monitorRest
}

// waitMerge waits until an open host should look for another one: soon after it starts, every 20 seconds
// for five minutes, then every five minutes. It looks at once when this computer slept or came to another
// network, and when another one is heard looking, as a host does that has just come. False: the hub stopped.
func (h *Hub) waitMerge() bool {
	r := &h.rest
	select {
	case <-h.stop:
		return false
	case <-time.After(r.mergeWait()):
	case <-r.lookOut.C():
	}
	if r.moved.Swap(false) {
		r.since = time.Now()
	}
	r.looked.Store(time.Now().UnixNano())
	return true
}

// mergeWait is how long until its next look when nothing brings it forward.
func (r *hubRest) mergeWait() time.Duration {
	switch {
	case r.since.IsZero():
		r.since = time.Now()
		return mergeFirst
	case time.Since(r.since) > mergeQuick:
		return mergeRest
	}
	return mergeEvery
}

// heardProbe is told of each "who's there?" that comes in. This host's own come back to it too, and two
// hosts that look because they heard each other would never stop, so one that has just looked doesn't again.
func (h *Hub) heardProbe() {
	if time.Since(time.Unix(0, h.rest.looked.Load())) > mergeEvery {
		h.rest.lookOut.give()
	}
}

// rest is how long until the next look for a cable.
func (c *CableManager) rest() time.Duration {
	c.mu.Lock()
	cabled := len(c.addrs) > 0 || len(c.servers) > 0
	c.mu.Unlock()
	if cabled || c.app.watching() {
		return cableEvery
	}
	return cableRest
}

// untilIdle is how long until an engine that runs may have been idle long enough to stop, if nobody
// uses it until then; with none running, a word that one has started comes first (changed).
func (m *EngineManager) untilIdle() time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	rest := 24 * time.Hour
	for _, e := range m.engines {
		if e.cmd == nil {
			continue
		}
		left := e.spec.idle()
		if e.status == "ready" && e.busy == 0 {
			left -= time.Since(e.lastUsed)
		}
		rest = min(rest, max(left+time.Second, time.Second), idleLook)
	}
	return rest
}
