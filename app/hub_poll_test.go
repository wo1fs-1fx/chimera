package main

import (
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

// A hub that was just started knows its computers but not yet what they lend. One that asks it for work
// before its heartbeat came isn't answered at once, since an older build asks again at once then, and
// isn't shown as on with an Ollama that isn't ready.
func TestAComputerTheHubHasntHeardYetWaitsForWork(t *testing.T) {
	h := helperTestHub(t)
	d := &hubDevice{ID: "lap", Name: "Laptop", Owner: "Sam", Token: "tok"}
	h.mu.Lock()
	h.st.Devices[d.ID], h.tokens[d.Token] = d, d.ID
	h.mu.Unlock()
	ask := func(query string) (time.Duration, int) {
		r := httptest.NewRequest("GET", "/v1/work"+query, nil)
		r.Header.Set("Authorization", "Bearer "+d.Token)
		w, start := httptest.NewRecorder(), time.Now()
		h.routes().ServeHTTP(w, r)
		return time.Since(start), w.Code
	}
	online := func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return d.online || h.onlineLocked(d)
	}
	if took, code := ask(""); code != 204 || took < 900*time.Millisecond || took > 10*time.Second {
		t.Errorf("answered %d after %s", code, took)
	}
	if online() {
		t.Error("it counts as on before its heartbeat said what it lends")
	}
	d.Token = "gone" // one the hub has no record of, as after its files were lost: an older build asks at once then too
	if took, code := ask(""); code != 401 || took < 900*time.Millisecond {
		t.Errorf("a computer it doesn't know is answered %d after %s", code, took)
	}
	d.Token = "tok"
	if took, _ := ask("?wait=0"); took > 500*time.Millisecond {
		t.Errorf("one that doesn't want to wait waited %s", took)
	}
	// Heard, and with a step the hub still counts there: asked again only a moment later too.
	h.mu.Lock()
	d.lastSeen, d.slots, d.ollamaOK = time.Now(), 1, true
	h.steps["s"] = &hubStep{ID: "s", Status: "running", Assigned: d.ID, LastProgress: time.Now()}
	h.mu.Unlock()
	if took, code := ask(""); code != 204 || took < 900*time.Millisecond || took > 10*time.Second {
		t.Errorf("with a step counted there it's answered %d after %s", code, took)
	}
	if !online() {
		t.Error("asking for work no longer says that it's on")
	}
}

// A computer waits for work while the hub hears that it doesn't lend (a heartbeat from just before it did, which came
// late) or nothing at all for a while: its wait ends, so that it asks again and is given the next step at once.
func TestAComputerThatWaitsForWorkIsntForgotten(t *testing.T) {
	for _, away := range []bool{false, true} {
		h := helperTestHub(t)
		d := lender("lap", "Laptop", "Sam", midM)
		d.Token = "tok"
		h.st.Devices[d.ID], h.tokens[d.Token] = d, d.ID
		h.stop = make(chan struct{})
		over := make(chan struct{})
		go func() { defer close(over); h.monitor() }()
		t.Cleanup(func() { close(h.stop); <-over })
		ask := func(method, path, body string) *httptest.ResponseRecorder {
			r := httptest.NewRequest(method, path, strings.NewReader(body))
			r.Header.Set("Authorization", "Bearer "+d.Token)
			w := httptest.NewRecorder()
			h.routes().ServeHTTP(w, r)
			return w
		}
		answers := make(chan int, 1)
		go func() { answers <- ask("GET", "/v1/work", "").Code }()
		waitWithin(t, "it to wait for work", 5*time.Second, func() bool { h.mu.Lock(); defer h.mu.Unlock(); return h.waiters[d.ID] != nil })
		if away {
			h.mu.Lock()
			d.lastSeen = time.Now().Add(-2 * offlineAfter)
			h.mu.Unlock()
		} else if w := ask("POST", "/v1/heartbeat", `{"lending":false,"slots":1,"ollama_ok":true}`); w.Code != 200 {
			t.Fatalf("a heartbeat: %d %s", w.Code, w.Body)
		}
		select {
		case code := <-answers:
			if code != 204 {
				t.Errorf("away %v: its wait ends with %d", away, code)
			}
		case <-time.After(10 * time.Second):
			t.Errorf("away %v: it still waits, and nobody gives it a step", away)
		}
	}
}

// lendingTo is a computer that lends one model to a hub that counts how often it's asked for work, and
// answers the first time that it isn't ready yet, then at once that there's none.
func lendingTo(t *testing.T) (*Node, *atomic.Int32) {
	r := newReachRig(t)
	n := r.app.node
	old := beatEvery
	beatEvery = time.Hour
	t.Cleanup(func() { beatEvery = old })
	settled(n)
	asked := &atomic.Int32{}
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if strings.HasPrefix(q.URL.Path, "/v1/work") && asked.Add(1) == 1 {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	}))
	t.Cleanup(hub.Close)
	r.app.updateConfig(func(c *Config) { c.HubAddress = addrOf(hub) })
	r.app.sys = roomySys
	r.app.ollama.mu.Lock()
	r.app.ollama.state = OllamaState{Status: "running", Models: []ModelInfo{midM}}
	r.app.ollama.mu.Unlock()
	n.mu.Lock()
	n.lending = true
	n.mu.Unlock()
	t.Cleanup(func() { n.Disconnect("now") })
	return n, asked
}

// A hub from before 1.3.0 answers a computer it has no use for at once. That computer waits a moment
// before it asks again; and when a hub answers after it was gone, it hears at once what's lent here.
func TestAHubWithNothingForThisComputerIsntAskedAllTheTime(t *testing.T) {
	n, asked := lendingTo(t)
	n.ensureLoop()
	waitWithin(t, "the hub to be asked again", 10*time.Second, func() bool { return asked.Load() > 1 })
	select {
	case <-n.beatNow:
	case <-time.After(5 * time.Second):
		t.Error("a hub that answers again isn't told what's lent here")
	}
	was := asked.Load()
	time.Sleep(2500 * time.Millisecond)
	if got := asked.Load() - was; got > 4 {
		t.Errorf("asked %d times in 2.5 seconds", got)
	}
}

// While Ollama answers but can't run models the hub gives this computer no work, so it doesn't ask for
// any, until Ollama can.
func TestNoWorkIsAskedForWhileOllamaCantRunModels(t *testing.T) {
	n, asked := lendingTo(t)
	broken := func(e string) {
		n.app.ollama.mu.Lock()
		n.app.ollama.setRunErrLocked(e)
		n.app.ollama.mu.Unlock()
		n.app.notify()
	}
	broken("Ollama is running but can't run models")
	n.ensureLoop()
	time.Sleep(1500 * time.Millisecond)
	if got := asked.Load(); got > 0 {
		t.Errorf("asked %d times", got)
	}
	if lending, _ := n.Lending(); !lending {
		t.Error("it stopped lending by itself")
	}
	broken("")
	waitWithin(t, "work to be asked for again", 5*time.Second, func() bool { return asked.Load() > 0 })
}

// A hub that doesn't answer is asked for work less and less often, not again at once and all the time;
// and once a heartbeat finds it there again, it's asked at once.
func TestAHubThatDoesntAnswerIsAskedLessAndLess(t *testing.T) {
	r := newBeatRig(t)
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	t.Cleanup(func() { a.quitOnce.Do(func() { close(a.quit) }) })
	if err := a.joinNetwork(addrOf(r.srv), r.hub.Invite(), "Sam", "Laptop"); err != nil {
		t.Fatal(err)
	}
	n := a.node
	settled(n)
	a.sys = roomySys
	a.ollama.mu.Lock()
	a.ollama.state = OllamaState{Status: "running", Models: []ModelInfo{midM}}
	a.ollama.mu.Unlock()
	n.mu.Lock()
	n.lending = true
	n.mu.Unlock()
	t.Cleanup(func() { n.Disconnect("now") })
	var down atomic.Bool
	var asked atomic.Int32
	gone := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			if strings.HasPrefix(q.URL.Path, "/v1/work") {
				asked.Add(1)
			}
			if down.Load() {
				w.WriteHeader(503)
				return
			}
			h.ServeHTTP(w, q)
		})
	}
	r.wrap.Store(&gone)
	down.Store(true)
	n.heartbeat()
	n.ensureLoop()
	time.Sleep(3500 * time.Millisecond) // asked at once, after a second and after two more
	if got := asked.Load(); got < 2 || got > 4 {
		t.Errorf("asked %d times in 3.5 seconds", got)
	}
	select {
	case <-n.beatNow: // the hub may have been started again, and then has to hear first what's lent here
	default:
		t.Error("no heartbeat goes with it")
	}
	down.Store(false)
	was := asked.Load()
	n.heartbeat()
	waitWithin(t, "work to be asked for once the hub is there again", 2*time.Second, func() bool { return asked.Load() > was })
}

// A host whose files can't be written (a full drive, say) tries every two seconds. The log says so once, and
// again when it happens again after a save that worked.
func TestAHostThatCantSaveDoesntFillTheLog(t *testing.T) {
	h := helperTestHub(t)
	var buf strings.Builder
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	was := [2]string{h.path, h.lib.path}
	saves := func(n int) {
		h.mu.Lock()
		defer h.mu.Unlock()
		for range n {
			h.saveLocked()
			h.lib.save()
		}
	}
	inTheWay := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(inTheWay, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for round := 1; round < 3; round++ {
		h.path, h.lib.path = inTheWay+"/hub.json", inTheWay+"/library.json"
		saves(20)
		for _, line := range []string{"hub: saving state:", "library: saving:"} {
			if n := strings.Count(buf.String(), line); n != round {
				t.Errorf("round %d: the log says %d times %q", round, n, line)
			}
		}
		h.path, h.lib.path = was[0], was[1]
		saves(1)
	}
}
