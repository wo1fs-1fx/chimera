package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// lends has a computer of the rig lend the model of a stand-in Ollama, and gives what says whether it does.
func (r *updateRig) lends(t *testing.T, a *App) func() bool {
	t.Helper()
	a.ollama.SetURL(slowOllama(t).URL)
	a.sys = SysInfo{OS: "linux", RAMGB: 64}
	a.ollama.check()
	if err := a.node.Connect(); err != nil {
		t.Fatal(err)
	}
	return func() bool { on, stopping := a.node.Lending(); return on && !stopping }
}

// finishers is how often what puts the new build in its place was started.
func (r *waitRig) finishers() int {
	b, _ := os.ReadFile(filepath.Join(filepath.Dir(r.u.runs().Place), "finishers"))
	return strings.Count(string(b), "x")
}

// comesAndGoes is a stand-in Ollama that can be away for a while.
func comesAndGoes(t *testing.T, a *App) (away func(yes bool)) {
	t.Helper()
	var gone atomic.Bool
	real := slowOllama(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if gone.Load() {
			panic(http.ErrAbortHandler)
		}
		real.Config.Handler.ServeHTTP(w, q)
	}))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })
	a.ollama.SetURL(srv.URL)
	a.ollama.check()
	return func(yes bool) {
		gone.Store(yes)
		a.ollama.check()
		a.notify()
	}
}

// works has a computer work on a step of FX3's until the function it gives is called, or the step is stopped.
func works(a *App) (done func()) {
	n := a.node
	ctx, stop := context.WithCancel(context.Background())
	n.mu.Lock()
	n.running["s1"] = &runningStep{ID: "s1", RequesterDevice: "FX3", cancel: stop, Started: time.Now()}
	n.mu.Unlock()
	over := make(chan bool)
	go func() { // (what the end of a step does)
		<-ctx.Done()
		n.mu.Lock()
		delete(n.running, "s1")
		n.mu.Unlock()
		signal1(n.wake)
		close(over)
	}()
	return func() { stop(); <-over }
}

// goesOff counts how often lending stops until the function it gives is called.
func goesOff(lends func() bool) (times func() int) {
	stop, off := make(chan bool), make(chan int)
	go func() {
		n, was := 0, true
		for {
			select {
			case <-stop:
				off <- n
				return
			case <-time.After(time.Millisecond):
			}
			now := lends()
			if was && !now {
				n++
			}
			was = now
		}
	}()
	return func() int { close(stop); return <-off }
}

// The host's update waits for the network's work, which may be work for the host's own models.
func TestTheHostLendsUntilItsNetworkIsQuiet(t *testing.T) {
	r := newUpdateRig(t)
	updateQuiet = 1500 * time.Millisecond
	fx2 := r.app(t, stampA)
	r.join(t, fx2, "FX2")
	lends := r.lends(t, r.host)
	r.put(t, r.host, stampB)
	step := func(status string) {
		r.hub.mu.Lock()
		r.hub.steps["s1"] = &hubStep{ID: "s1", Status: status, Finished: time.Now()}
		r.hub.mu.Unlock()
	}
	step("running") // FX1 works on it, say, and it's a long task's of FX2
	off := goesOff(lends)
	if err := r.host.updates.Install(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it waits for the step", func() bool {
		st := r.status(r.host)
		return st.State == updWaiting && st.Waiting[0] == "the network it hosts is working on 1 step"
	})
	time.Sleep(1200 * time.Millisecond)
	step("done") // the next one comes a moment later
	time.Sleep(700 * time.Millisecond)
	step("queued")
	time.Sleep(1200 * time.Millisecond)
	if n := off(); n > 0 || r.host.updates.holding() {
		t.Errorf("the host stopped lending %d times while its network was at work", n)
	}
	step("done")
	eventually(t, "it stops lending then", func() bool { on, _ := r.host.node.Lending(); return !on && r.host.updates.holding() })
	// (Its new build is no finisher: the update gets that far and gives up.)
	eventually(t, "it lends again when nothing comes of the update", func() bool { return r.status(r.host).State == updFailed && lends() })
}

func TestLendingGoesOnWhileTheWindowIsInTheWay(t *testing.T) {
	r := newWaitRig(t)
	r.join(t, r.a, "FX2")
	lends := r.lends(t, r.a)
	line := newLineRig(t)
	r.a.shell = line.shellLine
	answer := func(words string) {
		t.Helper()
		if m := hears(t, line); m.Type != "updating" {
			t.Fatalf("the window hears %+v", m)
		}
		fmt.Fprintln(line.in, "updating "+words)
	}
	off := goesOff(lends)
	r.u.begin(updateJob{order: "o7", built: stampB})
	for _, c := range [][2]string{
		{`{"front":true,"idle":2}`, "someone is using it"},
		{`{"lost":"a second window that's open","idle":900}`, "a second window that's open"},
		{`not json`, "its window doesn't answer"},
		{`{"front":true,"idle":3}`, "someone is using it"},
	} {
		answer(c[0])
		r.waits(t, c[1])
	}
	hears(t, line) // asked once more
	if n := off(); n > 0 || r.u.holding() {
		t.Errorf("lending stopped %d times though the update couldn't go anyway", n)
	}
	fmt.Fprintln(line.in, `updating {"front":true,"idle":61}`)
	hears(t, line) // and at the last moment
	if on, _ := r.a.node.Lending(); on || !r.u.holding() {
		t.Error("it still lends at the last moment")
	}
	fmt.Fprintln(line.in, `updating {"front":true,"idle":62}`)
	if p := r.quits(t); !p.Lending {
		t.Error("the new build wouldn't lend")
	}
}

// Its Ollama is away just as an update lets go of lending: that's no different from when it goes away otherwise,
// and lending goes on once it's back.
func TestLendingComesBackThoughItsOllamaIsAway(t *testing.T) {
	r := newWaitRig(t)
	r.join(t, r.a, "FX2")
	lends := r.lends(t, r.a)
	away := comesAndGoes(t, r.a)
	line := newLineRig(t)
	r.a.shell = line.shellLine
	r.u.begin(updateJob{order: "o7", built: stampB})
	hears(t, line)
	fmt.Fprintln(line.in, `updating {"idle":900}`)
	hears(t, line) // lending has stopped, and at the last moment somebody is at the window after all
	away(true)
	fmt.Fprintln(line.in, `updating {"front":true,"idle":1}`)
	r.waits(t, "someone is using it")
	eventually(t, "it lends again", lends)
	if v := r.a.workNow(); !v.Lending {
		t.Error("a newer copy would be told that it wasn't lending")
	}
	r.u.callOff()
	asked := r.seen.count("GET /v1/work")
	away(false)
	eventually(t, "it asks the network for work", func() bool { return r.seen.count("GET /v1/work") > asked })
	if !lends() {
		t.Error("nobody switched lending off, and it's off")
	}
}

func TestLendingSwitchedOffByHandStaysOffAfterAnUpdate(t *testing.T) {
	for _, how := range []string{"now", "finish"} {
		t.Run(how, func(t *testing.T) {
			r := newWaitRig(t)
			r.join(t, r.a, "FX2")
			r.lends(t, r.a)
			n, done := r.a.node, works(r.a)
			r.press(t)
			r.waits(t, "it's working for FX3")
			eventually(t, "it finishes up", func() bool { _, stopping := n.Lending(); return stopping })
			if !r.a.workNow().Lending || !n.says(r.a.config()).LendsSoon {
				t.Error("nobody has switched it off yet")
			}
			n.byHand()
			n.Disconnect(how)
			if r.a.workNow().Lending || n.says(r.a.config()).LendsSoon {
				t.Error("its person switched it off, and others hear that it lends again")
			}
			done()
			if p := r.quits(t); p.Lending || r.finishers() != 1 {
				t.Errorf("its person switched it off, and the new build would lend: %v (looked at %d times)", p.Lending, r.finishers())
			}
		})
	}
}

// What puts the new build in its place is just starting, and its plan is written already.
func TestLendingSwitchedInTheLastMoment(t *testing.T) {
	for _, c := range []struct {
		name            string
		before, by, now bool // it lends; its person switches it, or it does that by itself; and how it is then
	}{{"off", true, true, false}, {"on", false, true, true}, {"on by itself", true, false, true}} {
		t.Run(c.name, func(t *testing.T) {
			r := newWaitRig(t)
			r.join(t, r.a, "FX2")
			r.lends(t, r.a)
			n := r.a.node
			if !c.before {
				n.byHand()
				n.Disconnect("now")
			}
			runs, once := r.u.runs, atomic.Bool{}
			r.u.runs = func() ownPlace {
				if fileExists(planPath(realDir(r.a.dataDir))) && !once.Swap(true) {
					if c.by {
						n.byHand()
					}
					if c.now {
						_ = n.Connect()
					} else {
						n.Disconnect("now")
					}
				}
				return runs()
			}
			r.press(t)
			if p := r.quits(t); p.Lending != c.now {
				t.Errorf("the new build would lend: %v", p.Lending)
			}
			if n := r.finishers(); n != 2 {
				t.Errorf("it was looked at %d times", n)
			}
		})
	}
}

// A new step for a computer that restarts just then waits for it too, instead of being refused; and so does one for
// a computer that the host, which has just restarted itself, hasn't heard from yet.
func TestANewStepWaitsForAComputerThatRestarts(t *testing.T) {
	r := newWaitRig(t)
	r.join(t, r.a, "FX2")
	r.lends(t, r.a)
	n, fx2 := r.a.node, r.a.config().DeviceID
	n.heartbeat()
	ask := func(target, model string) (id, refused string) {
		t.Helper()
		c, err := r.host.node.client()
		if err != nil {
			t.Fatal(err)
		}
		id, err = c.Submit(t.Context(), submitReq{Model: model, Target: target, Messages: []ChatMessage{{Role: "user", Content: "hello"}}})
		if err != nil {
			return "", err.Error()
		}
		return id, ""
	}
	taken := func(when string) (id string) {
		t.Helper()
		id, no := ask(fx2, "qwen3:14b")
		if no != "" {
			t.Errorf("%s it's refused: %s", when, no)
		}
		return id
	}
	refused := func(when, target, model, says string) {
		t.Helper()
		if _, no := ask(target, model); !strings.Contains(no, says) || no == "" {
			t.Errorf("%s %s for %q gets %q, want %q", when, model, target, no, says)
		}
	}

	// FX2 has stopped lending and is about to restart.
	r.u.windDown()
	eventually(t, "it stops lending", func() bool { lending, _ := n.Lending(); return !lending })
	n.heartbeat()
	taken("while FX2 restarts")
	refused("while FX2 restarts", fx2, "other:1b", "FX2 isn't lending right now.")
	refused("while FX2 restarts", "", "qwen3:14b", "No device is lending qwen3:14b right now.") // the asker's own computer can do it
	r.hub.mu.Lock()
	r.hub.steps["s2"] = &hubStep{ID: "s2", Status: "running", Assigned: fx2, LastProgress: time.Now()}
	r.hub.mu.Unlock()
	refused("while FX2 finishes a step first", fx2, "qwen3:14b", "FX2 isn't lending right now.")
	r.hub.mu.Lock()
	delete(r.hub.steps, "s2")
	r.hub.st.Devices[fx2].lastSeen = time.Now().Add(-offlineAfter)
	r.hub.mu.Unlock()
	refused("when FX2 takes long to come back", fx2, "qwen3:14b", "FX2 is offline.")

	// The host has restarted, and its hub is a new one that knows its computers from hub.json.
	r.hub.mu.Lock()
	r.hub.st.Devices["fx4"] = &hubDevice{ID: "fx4", Name: "FX4", Owner: "Alex"} // (that one is off)
	r.hub.saveLocked()
	r.hub.mu.Unlock()
	h := NewHub(r.hub.path, 0)
	r.serveUpdates(h)
	r.hubNow.Store(h)
	id := taken("before the host has heard from FX2")
	refused("before the host has heard from FX2", "", "qwen3:14b", "No device is lending qwen3:14b right now.")
	r.u.takeUp() // (FX2 lends, as it did all the time)
	n.heartbeat()
	eventually(t, "FX2 does it", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.steps[id] != nil && h.steps[id].Assigned == fx2
	})
	h.mu.Lock()
	h.upd.since = time.Now().Add(-offlineAfter)
	h.mu.Unlock()
	refused("a while later", "fx4", "qwen3:14b", "FX4 is offline.")
}

// Chimera has only just started and is about to lend, as the one before it did, when an update comes: that waits for
// what comes of the update, and then goes on as it was, a try at a time.
func TestStartingToLendWaitsForAnUpdate(t *testing.T) {
	was := lendTries
	lendTries = []time.Duration{20 * time.Millisecond, 400 * time.Millisecond}
	defer func() { lendTries = was }()
	r := newWaitRig(t)
	r.join(t, r.a, "FX2")
	lends := r.lends(t, r.a)
	r.a.node.Disconnect("now")
	away := comesAndGoes(t, r.a)
	r.a.lendSoon.Store(true)
	r.u.windDown()
	over := make(chan bool)
	go func() { r.a.lendAtStart(true); close(over) }()
	time.Sleep(200 * time.Millisecond)
	if lends() || !r.a.workNow().Lending || !r.a.node.says(r.a.config()).LendsSoon {
		t.Error("it doesn't wait, or has forgotten that it's to lend")
	}
	away(true)
	r.u.takeUp()
	time.Sleep(200 * time.Millisecond)
	if lends() || !r.a.node.says(r.a.config()).LendsSoon {
		t.Error("it lends before its Ollama has ever been there, or nobody hears that it's about to")
	}
	away(false)
	select {
	case <-over:
	case <-time.After(10 * time.Second):
		t.Fatal("it waits for ever")
	}
	if !lends() || r.a.lendSoon.Load() {
		t.Error("the update is off, and it doesn't lend")
	}
	// Whoever switches it off meanwhile has the last word.
	r.a.node.Disconnect("now")
	r.a.lendSoon.Store(true)
	r.a.node.byHand()
	if r.a.workNow().Lending {
		t.Error("its person switched it off, and a newer copy would hear that it's about to lend")
	}
}

// Its person has just pressed Connect, and its Ollama is still starting.
func TestLendingThatIsJustStartingComesBackAfterAnUpdate(t *testing.T) {
	r := newWaitRig(t)
	r.join(t, r.a, "FX2")
	n := r.a.node
	starting := func(yes bool) { n.mu.Lock(); n.connecting = yes; n.mu.Unlock() }
	n.byHand()
	starting(true)
	r.u.windDown()
	if !r.a.workNow().Lending || !r.u.lendsAfter() {
		t.Error("the next Chimera wouldn't lend")
	}
	r.u.takeUp()
	if on, _ := n.Lending(); on {
		t.Error("it lends before that is through")
	}
	starting(false)
}

// Lending is switched on again in the very moment in which its last step ends: it's really on then, and asks the
// network for work.
func TestLendingSwitchedOnAgainAsTheLastStepEnds(t *testing.T) {
	r := newUpdateRig(t)
	a := r.app(t, stampA)
	r.join(t, a, "FX2")
	lends := r.lends(t, a)
	n, done := a.node, works(a)
	n.Disconnect("finish")
	now := make(chan bool, 1)
	log.SetOutput(logHook(func(line string) {
		if strings.Contains(line, "Finished the last step") {
			n.lendOn(n.handLent())
			now <- true
		}
	}))
	defer log.SetOutput(os.Stderr)
	done()
	<-now
	asked := r.seen.count("GET /v1/work")
	eventually(t, "it asks for work", func() bool { return r.seen.count("GET /v1/work") > asked })
	if !lends() {
		t.Error("it's off")
	}
}

type logHook func(line string)

func (h logHook) Write(b []byte) (int, error) { h(string(b)); return len(b), nil }

// ---------- the steps that wait for it ----------

// A chat that waits its turn on FX2 isn't given up because FX2 updates: it waits until FX2 lends again, over its
// restart too. Not for one that doesn't come back, or whose person has stopped lending.
func TestAStepWaitsForAComputerThatUpdates(t *testing.T) {
	r := newWaitRig(t)
	r.join(t, r.a, "FX2")
	lends := r.lends(t, r.a)
	n, done := r.a.node, works(r.a) // it writes a longer answer
	n.heartbeat()
	r.hub.mu.Lock()
	r.hub.stop = make(chan struct{})
	r.hub.mu.Unlock()
	over := make(chan bool)
	go func() { r.hub.monitor(); close(over) }()
	defer func() { close(r.hub.stop); <-over }()
	host, err := r.host.node.client()
	if err != nil {
		t.Fatal(err)
	}
	ask := func(target string) *hubStep {
		t.Helper()
		id, err := host.Submit(t.Context(), submitReq{Model: "qwen3:14b", Target: target, Messages: []ChatMessage{{Role: "user", Content: "hello"}}})
		if err != nil {
			t.Fatal(err)
		}
		r.hub.mu.Lock()
		defer r.hub.mu.Unlock()
		return r.hub.steps[id]
	}
	fx2 := r.a.config().DeviceID
	waits := func(st *hubStep, seen time.Duration) bool { // half a minute later, with FX2's last word so long ago
		t.Helper()
		r.hub.mu.Lock()
		st.unrunnable = time.Now().Add(-31 * time.Second)
		r.hub.st.Devices[fx2].lastSeen = time.Now().Add(-seen)
		r.hub.mu.Unlock()
		status := ""
		eventually(t, "the hub's next look", func() bool {
			r.hub.mu.Lock()
			defer r.hub.mu.Unlock()
			status = st.Status
			return st.unrunnable.IsZero() || isTerminal(status)
		})
		return status == "queued"
	}
	named, any := ask(fx2), ask("")
	r.press(t)
	eventually(t, "it finishes up", func() bool { _, stopping := n.Lending(); return stopping })
	n.heartbeat()
	if !waits(named, 0) || !waits(any, 0) {
		t.Error("they're given up while it finishes the step it's at")
	}
	if !waits(named, 2*offlineAfter) || !waits(any, 2*offlineAfter) {
		t.Error("they're given up while it restarts")
	}
	// It's back (the update was called off, here), and takes them.
	n.heartbeat()
	r.u.callOff()
	eventually(t, "it lends again", lends)
	n.heartbeat()
	done()
	eventually(t, "it's at the first of them", func() bool {
		r.hub.mu.Lock()
		defer r.hub.mu.Unlock()
		return named.Status == "running" || any.Status == "running"
	})

	// Its person stops lending by hand: it doesn't come back by itself.
	last := ask(fx2)
	n.byHand()
	n.Disconnect("finish")
	n.heartbeat()
	if waits(last, 0) {
		t.Error("it waits for a computer whose person has stopped lending")
	}
	// And one that has gone for good, in the middle of its update.
	n.Disconnect("now")
	eventually(t, "not a word comes from it any more", func() bool { n.mu.Lock(); defer n.mu.Unlock(); return len(n.running) == 0 })
	r.hub.mu.Lock()
	r.hub.st.Devices[fx2].lendsSoon = true
	last = &hubStep{ID: "s9", Status: "queued", Model: "qwen3:14b", Target: fx2, Created: time.Now(), Exclude: map[string]bool{}, subs: map[chan hubEvent]struct{}{}}
	r.hub.steps["s9"], r.hub.queue = last, append(r.hub.queue, last)
	r.hub.st.Devices[fx2].models = nil // (it had only just started, and hadn't said what it lends)
	r.hub.mu.Unlock()
	if !waits(last, updateGoneAfter-time.Minute) || waits(last, updateGoneAfter+time.Second) {
		t.Error("it's waited for too short, or for ever")
	}
}
