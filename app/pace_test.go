package main

import (
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A computer that slept, or whose addresses changed, looks for its network at once.
func TestAComputerNoticesThatItSleptOrMoved(t *testing.T) {
	var r surroundings
	addrs, asked := "home", 0
	look := func(at time.Time) bool { return r.moved(at, func() string { asked++; return addrs }) }
	now := time.Now()
	if look(now) {
		t.Error("the first look is news")
	}
	for i := 1; i <= 12; i++ { // two minutes of heartbeats
		if look(now.Add(time.Duration(i) * 10 * time.Second)) {
			t.Errorf("nothing changed by the %dth look", i)
		}
	}
	if asked < 4 || asked > 6 {
		t.Errorf("its addresses were looked at %d times in two minutes", asked)
	}
	now = now.Add(2 * time.Minute)
	addrs = "a hotel's"
	if look(now.Add(5*time.Second)) || !look(now.Add(35*time.Second)) || look(now.Add(70*time.Second)) {
		t.Error("another network has to be noticed, within half a minute and once")
	}
	if !look(now.Add(time.Hour)) || look(now.Add(time.Hour+10*time.Second)) {
		t.Error("an hour without a look: it slept")
	}
}

// How often the hub hears from a computer: as it always did while somebody looks or something runs, less
// at rest and while the hub is gone.
func TestHowOftenTheHubIsTold(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	n := a.node
	check := func(what string, want time.Duration) {
		t.Helper()
		if got := n.beatPace(); got != want {
			t.Errorf("%s: every %s, want %s", what, got, want)
		}
	}
	down := func(ago time.Duration) {
		n.mu.Lock()
		defer n.mu.Unlock()
		n.downAt = time.Time{}
		if ago > 0 {
			n.downAt = time.Now().Add(-ago)
		}
	}
	check("in no network", beatOut)
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token = "192.0.2.7:7480", "secret" })
	n.beats.watched.Store(true)
	check("somebody looks somewhere in the network", 3*time.Second)
	n.beats.watched.Store(false)
	check("nobody looks", 5*time.Second)
	ch := a.subscribe()
	check("a window is open here", 3*time.Second)
	a.unsubscribe(ch)
	n.mu.Lock()
	n.running["s"] = &runningStep{}
	n.mu.Unlock()
	check("a step runs here", 3*time.Second)
	n.mu.Lock()
	delete(n.running, "s")
	n.mu.Unlock()
	down(10 * time.Second)
	check("the hub hasn't answered for ten seconds", 3*time.Second)
	down(time.Hour)
	check("nor for an hour", 10*time.Second)
	if beatRest()+2*beatShortWait >= offlineAfter {
		t.Errorf("two heartbeats lost at rest (every %s) and the hub takes a computer for off (after %s)", beatRest(), offlineAfter)
	}
}

// settled has a computer and its hub know all of each other, with no heartbeat asked for.
func settled(n *Node) {
	for range 3 {
		n.heartbeat()
	}
	for _, c := range []chan struct{}{n.beatNow, n.stirred} {
		select {
		case <-c:
		default:
		}
	}
}

// A heartbeat that gets no answer is followed by the next at once: the hub has to hear from this computer
// before it takes it for off.
func TestALostHeartbeatIsMadeUpForAtOnce(t *testing.T) {
	r := newBeatRig(t)
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	if err := a.joinNetwork(addrOf(r.srv), r.hub.Invite(), "Sam", "Laptop"); err != nil {
		t.Fatal(err)
	}
	settled(a.node)
	var mu sync.Mutex
	var came []time.Time
	lost := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			mu.Lock()
			came = append(came, time.Now())
			first := len(came) == 1
			mu.Unlock()
			if first {
				<-q.Context().Done() // it gets lost: no answer ever comes
				return
			}
			h.ServeHTTP(w, q)
		})
	}
	r.wrap.Store(&lost)
	done := make(chan struct{})
	go func() { defer close(done); a.node.membershipLoop() }()
	waitWithin(t, "the next heartbeat", 4*beatShortWait, func() bool { mu.Lock(); defer mu.Unlock(); return len(came) > 1 })
	a.quitOnce.Do(func() { close(a.quit) })
	<-done
	if gap := came[1].Sub(came[0]); gap > beatShortWait+beatEvery/2 {
		t.Errorf("the next one came after %s", gap)
	}
}

// What changes here is told at once, however long the next heartbeat would take; and a change that's
// nothing to the network doesn't bring it forward.
func TestWhatsNewHereIsToldAtOnce(t *testing.T) {
	r := newReachRig(t)
	n := r.app.node
	old := beatEvery
	beatEvery = time.Hour
	t.Cleanup(func() { beatEvery = old })
	settled(n)
	told := make(chan bool, 1)
	go func() { told <- n.waitBeat(time.Now()) }()
	r.app.notify() // the page has something new: nothing the hub doesn't know
	select {
	case <-told:
		t.Fatal("the hub is told of nothing")
	case <-time.After(3 * beatGather):
	}
	r.app.updateConfig(func(c *Config) { c.DeviceName = "The one in the attic" })
	select {
	case <-told:
	case <-time.After(20 * beatGather):
		t.Fatal("its new name waits for the next heartbeat")
	}
	settled(n)
	r.hub.mu.Lock()
	defer r.hub.mu.Unlock()
	if got := r.hub.st.Devices[r.app.config().DeviceID].Name; got != "The one in the attic" {
		t.Errorf("the hub knows it as %q", got)
	}
}

// An open page is told of a heartbeat only when the network changed.
func TestThePageHearsOnlyOfWhatChangedInTheNetwork(t *testing.T) {
	r := newReachRig(t)
	for range 3 {
		r.beat(t)
	}
	ch := r.app.subscribe()
	defer r.app.unsubscribe(ch)
	for range 5 {
		r.beat(t)
	}
	select {
	case <-ch:
		t.Error("it's told of heartbeats that changed nothing")
	default:
	}
	r.hub.mu.Lock()
	r.hub.st.Name = "Acme"
	r.hub.mu.Unlock()
	r.beat(t)
	select {
	case <-ch:
	default:
		t.Error("the network has another name, and the page isn't told")
	}
	waitFor(t, "the name kept with the membership", func() bool { return r.app.config().NetworkName == "Acme" }) // (its folder goes with the test)
}

// staleHubWatch rests while there's nothing for it to do, and never longer than until its next job.
func TestHowLongTheHubWatchRests(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	ago := func(d time.Duration) time.Time { return time.Now().Add(-d) }
	join := func(addr string, hosting bool) {
		a.updateConfig(func(c *Config) {
			c.HubAddress, c.Token, c.HubID, c.Hosting = addr, "secret", "h1", hosting
			c.HubAddrs = []HubAddr{{Addr: "100.101.102.103:7480", Kind: "tailscale"}, {Addr: "192.0.2.7:7480", Kind: "lan"}}
		})
	}
	down := func(d time.Duration) {
		a.node.mu.Lock()
		defer a.node.mu.Unlock()
		a.node.downAt = time.Time{}
		if d > 0 {
			a.node.downAt = ago(d)
		}
	}
	never := time.Time{}
	check := func(what string, got, want time.Duration) {
		t.Helper()
		if got > want || got < want-time.Second {
			t.Errorf("%s: it rests %s, want %s", what, got, want)
		}
	}
	check("in no network, just started", a.watchRest(never, never, never), watchTick)
	check("in no network, tried 10 s ago", a.watchRest(ago(10*time.Second), never, never), 20*time.Second)
	join("127.0.0.1:7480", true)
	check("hosting", a.watchRest(never, never, never), 5*time.Minute)
	join("100.101.102.103:7480", false)
	check("over Tailscale", a.watchRest(never, never, never), 5*time.Minute)
	join("192.0.2.7:7480", false)
	check("at the home address, Tailscale not tried yet", a.watchRest(never, never, never), watchTick)
	check("tried half a minute ago", a.watchRest(never, never, ago(30*time.Second)), 90*time.Second)
	down(4 * time.Second)
	check("the hub hasn't answered for 4 s", a.watchRest(never, never, never), 16*time.Second)
	down(time.Minute)
	check("nor for a minute, looked for 10 s ago", a.watchRest(never, ago(10*time.Second), never), 20*time.Second)
	down(time.Hour)
	check("nor for an hour, looked for 10 s ago", a.watchRest(never, ago(10*time.Second), never), 110*time.Second)
	check("nor for an hour, looked for 3 minutes ago", a.watchRest(never, ago(3*time.Minute), never), watchTick)

	old := watchTick
	watchTick = 20 * time.Millisecond
	defer func() { watchTick = old }()
	select { // what join told it
	case <-a.hubWatch.C():
	default:
		t.Error("a change of the network isn't told")
	}
	start := time.Now()
	a.hubWatch.give()
	if !a.waitWatch(time.Hour) || time.Since(start) > 5*time.Second {
		t.Error("told of something, it rests on")
	}
	a.Quit()
	if a.waitWatch(time.Hour) {
		t.Error("it waits on after Chimera quits")
	}
}

// The hub's own loop looks every two seconds only while it has a step to look after; a step that comes
// brings it back.
func TestTheHubsLoopRestsWithNothingToDo(t *testing.T) {
	h := NewHub(t.TempDir()+"/hub.json", 0)
	h.stop = make(chan struct{})
	pace := func() time.Duration { h.mu.Lock(); defer h.mu.Unlock(); return h.monitorPaceLocked() }
	h.dirty, h.lib.dirty = false, false
	if got := pace(); got != monitorRest {
		t.Errorf("at rest: %s", got)
	}
	h.dirty = true
	if got := pace(); got != monitorEvery {
		t.Errorf("with something to save: %s", got)
	}
	h.dirty = false
	h.steps["s"] = &hubStep{ID: "s", Status: "done"}
	if got := pace(); got != monitorRest {
		t.Errorf("with a step that's over: %s", got)
	}
	h.steps["s"].Status = "queued"
	if got := pace(); got != monitorEvery {
		t.Errorf("with a step that waits: %s", got)
	}
	start := time.Now()
	h.rest.stepIn.give()
	if !h.waitMonitor(start.Add(time.Hour)) || time.Since(start) > 2*monitorEvery {
		t.Errorf("a step came, and it looked after %s", time.Since(start))
	}
	close(h.stop)
	if h.waitMonitor(start.Add(time.Hour)) {
		t.Error("it goes on after the hub stopped")
	}
}

// An open host looks for another one soon after it starts, and again when it hears one look; its own
// probes, which come back to it, don't count.
func TestAnOpenHostLooksAgainWhenItHearsAnother(t *testing.T) {
	h := NewHub(t.TempDir()+"/hub.json", 0)
	h.stop = make(chan struct{})
	start := time.Now()
	if !h.waitMerge() || time.Since(start) < mergeFirst-time.Second || time.Since(start) > mergeFirst+5*time.Second {
		t.Fatalf("its first look came after %s", time.Since(start))
	}
	h.heardProbe() // its own
	select {
	case <-h.rest.lookOut.C():
		t.Fatal("its own probe has it look again")
	default:
	}
	h.rest.looked.Store(time.Now().Add(-time.Minute).UnixNano())
	h.rest.since = time.Now().Add(-time.Hour)
	h.heardProbe() // another one's, a while later
	start = time.Now()
	if !h.waitMerge() || time.Since(start) > 5*time.Second {
		t.Fatal("another host's probe doesn't have it look")
	}
	if time.Since(h.rest.since) < time.Minute {
		t.Error("a probe has it look often again: two hosts would keep each other at it")
	}
	if got := h.rest.mergeWait(); got != 5*time.Minute {
		t.Errorf("an hour after it started it looks every %s", got)
	}
	h.rest.since = time.Now().Add(-time.Minute)
	if got := h.rest.mergeWait(); got != 20*time.Second {
		t.Errorf("a minute after it started it looks every %s", got)
	}
	h.rest.moved.Store(true)
	h.rest.lookOut.give()
	if !h.waitMerge() || time.Since(h.rest.since) > time.Minute {
		t.Error("on another network it has to look often for a while")
	}
	close(h.stop)
	if h.waitMerge() {
		t.Error("it goes on after the hub stopped")
	}
}

// The whole way for that: a probe on the discovery port reaches the hub's loop, and is answered.
func TestAProbeIsHeard(t *testing.T) {
	h := NewHub(t.TempDir()+"/hub.json", 7480)
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); h.discoveryLoop(conn) }()
	defer func() { conn.Close(); <-done }()
	from, err := net.Dial("udp4", conn.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer from.Close()
	if _, err := from.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if _, err := from.Write([]byte(discoProbe)); err != nil {
		t.Fatal(err)
	}
	_ = from.SetReadDeadline(time.Now().Add(5 * time.Second))
	if n, err := from.Read(make([]byte, 2048)); err != nil || n == 0 {
		t.Fatalf("no answer: %v", err)
	}
	select {
	case <-h.rest.lookOut.C():
	default:
		t.Error("the host didn't notice")
	}
}

func TestEnginesAreLookedAtOnlyWhileOneRuns(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	m := a.engines
	near := func(what string, want time.Duration) {
		t.Helper()
		if got := m.untilIdle(); got > want+2*time.Second || got < want-2*time.Second {
			t.Errorf("%s: the next look in %s, want %s", what, got, want)
		}
	}
	near("with none", 24*time.Hour)
	spec := EngineSpec{ID: "x", IdleMinutes: 20}
	e := &engine{spec: spec, status: "ready", lastUsed: time.Now().Add(-18 * time.Minute)}
	m.engines = map[string]*engine{"x": e}
	near("with one started outside Chimera, which it doesn't stop", 24*time.Hour)
	e.cmd = fakeCmd()
	near("two minutes before it's idle", 2*time.Minute)
	e.lastUsed = time.Now()
	near("just used", idleLook)
	e.lastUsed = time.Now().Add(-time.Hour)
	near("long idle", time.Second)
	e.busy = 1
	near("writing", idleLook)
	select {
	case <-m.turned.C():
		t.Fatal("nothing has started")
	default:
	}
	m.changed()
	select {
	case <-m.turned.C():
	default:
		t.Error("an engine that starts isn't told to the loop that stops idle ones")
	}
}

// A cable is looked for often while there's one or while somebody looks.
func TestHowOftenACableIsLookedFor(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	c := a.cable
	if got := c.rest(); got != cableRest {
		t.Errorf("without one: %s", got)
	}
	ch := a.subscribe()
	if got := c.rest(); got != cableEvery {
		t.Errorf("with a window open: %s", got)
	}
	select {
	case <-c.kick:
	default:
		t.Error("the page was opened, and no look came")
	}
	a.unsubscribe(ch)
	c.addrs = []cableAddr{{IP: "169.254.1.1", Iface: "bridge0"}}
	if got := c.rest(); got != cableEvery {
		t.Errorf("with one: %s", got)
	}
	var tests atomic.Int32
	c.addrsF = func() []cableAddr { tests.Add(1); return nil }
	done := make(chan struct{})
	go func() { defer close(done); c.loop() }()
	waitFor(t, "a look", func() bool { return tests.Load() > 0 })
	c.Stop()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("its loop goes on after it was stopped")
	}
}

// Lending that's paused goes on as soon as what paused it is over, without asking every two seconds.
func TestPausedLendingGoesOnAtOnce(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	defer a.Quit()
	for len(a.node.wake) > 0 {
		<-a.node.wake
	}
	select {
	case <-a.node.paused.C():
	default:
	}
	over := make(chan time.Duration, 1)
	start := time.Now()
	go func() { a.node.waitChange(); over <- time.Since(start) }()
	time.Sleep(50 * time.Millisecond)
	a.notify()
	select {
	case took := <-over:
		if took < 40*time.Millisecond {
			t.Errorf("it didn't wait: %s", took)
		}
	case <-time.After(5 * time.Second):
		t.Error("a change here isn't noticed")
	}
}
