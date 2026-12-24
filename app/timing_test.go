package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// timedOllama is an Ollama that loads, reads and writes as a real one does, with the figures it's given.
type timedOllama struct {
	mu      sync.Mutex
	version string
	models  []timedModel
	loaded  string // the model in memory
	asked   []map[string]any
	hold    chan struct{} // a chat waits here before its first word
	pace    time.Duration // between two words
	gone    int           // chats whose request was given up
	srv     *httptest.Server
}

type timedModel struct {
	name, digest string
	size         int64
	caps         []string
	// "": the right answer; "list": the same over several lines each; "miss": only the first is right; "once": so, the first
	// time; "misscut": so each time, and cut off after them; "late" and "aloud": cut off before it comes to them, the second
	// has thought aloud of them; "junk"; "gone": Ollama goes in the middle; or an error of Ollama's
	says   string
	onCard int    // percent
	params string // "": 4B
}

func newTimedOllama(t *testing.T, models ...timedModel) *timedOllama {
	t.Helper()
	o := &timedOllama{version: "0.40.21", models: models, pace: time.Millisecond}
	line := regexp.MustCompile(`(?m)^Bay (\d+): crate K-(\d+), (\d+) kg`)
	ask := regexp.MustCompile(`its bay and its weight(?:, each written like “K-12345: bay 999, 50 kg”)?: ([^.]+)\.`)
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		o.mu.Lock()
		name, _ := req["model"].(string)
		i := slices.IndexFunc(o.models, func(m timedModel) bool { return m.name == name })
		switch r.URL.Path {
		case "/api/version":
			_ = json.NewEncoder(w).Encode(map[string]string{"version": o.version})
		case "/api/tags":
			tags := []any{}
			for _, m := range o.models {
				tags = append(tags, map[string]any{"name": m.name, "model": m.name, "digest": "sha256:" + m.digest, "size": m.size, "details": map[string]string{"parameter_size": firstOf(m.params, "4B")}})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"models": tags})
		case "/api/show":
			_ = json.NewEncoder(w).Encode(map[string]any{"capabilities": o.models[i].caps, "model_info": map[string]any{"general.architecture": "x", "x.context_length": 131072}})
		case "/api/ps":
			ps := []any{}
			for _, m := range o.models {
				if m.name == o.loaded {
					ps = append(ps, map[string]any{"name": m.name, "model": m.name, "size": 1000, "size_vram": 10 * m.onCard, "context_length": 32768})
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"models": ps})
		case "/api/chat":
			m := o.models[i]
			o.asked = append(o.asked, req)
			hold, pace, was := o.hold, o.pace, o.loaded
			again := slices.ContainsFunc(o.asked[:len(o.asked)-1], func(r map[string]any) bool { return r["model"] == m.name })
			o.mu.Unlock()
			if strings.HasPrefix(m.says, "error: ") {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": strings.TrimPrefix(m.says, "error: ")})
				o.mu.Lock()
				break
			}
			o.mu.Lock()
			o.loaded = m.name
			o.mu.Unlock()
			gone := false
			if hold != nil {
				select {
				case <-hold:
				case <-r.Context().Done():
					gone = true
				}
			}
			page := req["messages"].([]any)[0].(map[string]any)["content"].(string)
			want, reply := ask.FindStringSubmatch(page)[1], ""
			for _, l := range line.FindAllStringSubmatch(page, -1) {
				if !strings.Contains(want, l[2]) {
					continue
				}
				if (strings.HasPrefix(m.says, "miss") || m.says == "once" && !again) && reply != "" { // only the first one is right
					l[3] = "7"
				}
				if m.says == "list" {
					reply += "**K-" + l[2] + "**\n* Bay: " + l[1] + "\n* Weight: " + l[3] + " kg\n\n"
					continue
				}
				reply += "K-" + l[2] + ": bay " + l[1] + ", " + l[3] + " kg\n"
			}
			if m.says == "late" {
				reply = strings.Repeat("A warehouse holds what it is asked to hold. ", 100)
			}
			if m.says == "aloud" {
				reply = "The person wants " + want + ". So:\n1. " + strings.ReplaceAll(want, ", ", "\n2. ") + "\nLet me look for them in the list of 120 bays, one after the other. "
			}
			if m.says == "junk" {
				reply = ""
			}
			reply += strings.Repeat(map[bool]string{true: "geca ", false: "People who run a warehouse write down where each thing stands and check it now and then, bay by bay, so that nothing is lost. "}[m.says == "junk"], map[bool]int{true: 80, false: 4}[m.says == "junk"])
			n := 0
			for _, p := range strings.SplitAfter(reply, " ") {
				if gone || r.Context().Err() != nil {
					gone = true
					break
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"role": "assistant", "content": p}})
				w.(http.Flusher).Flush()
				if n++; m.says == "gone" && n == 5 {
					o.set(func() { o.loaded = "" })
					panic(http.ErrAbortHandler)
				}
				time.Sleep(pace)
			}
			o.mu.Lock()
			if gone {
				o.gone++
			} else {
				load := 4e9
				if was == m.name {
					load = 5e7
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"done": true, "done_reason": map[bool]string{true: "length", false: "stop"}[slices.Contains([]string{"late", "aloud", "misscut"}, m.says)], "message": map[string]string{"role": "assistant"}, "prompt_eval_count": 2400, "prompt_eval_duration": 2e9,
					"eval_count": n, "eval_duration": int64(float64(n) / 20 * 1e9), "load_duration": load})
			}
			if req["keep_alive"] == "0s" {
				o.loaded = ""
			}
		default:
			http.NotFound(w, r)
		}
		o.mu.Unlock()
	}))
	t.Cleanup(o.srv.Close)
	return o
}

func (o *timedOllama) set(f func()) {
	o.mu.Lock()
	defer o.mu.Unlock()
	f()
}

// names is the models it was asked, in order.
func (o *timedOllama) names() (out []string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, r := range o.asked {
		out = append(out, r["model"].(string))
	}
	return out
}

var (
	chatCaps    = []string{"completion", "tools"}
	timingLoops sync.WaitGroup // the loops a test has started: over before anything they read is put back
)

// timingApp is an app that lends the stand-in's models, on a computer as sys says, with everything about timing quick.
func timingApp(t *testing.T, o *timedOllama, sys SysInfo) *App {
	t.Helper()
	first, rests, looks, watches, again, patience, charges, battery, memory := timingFirst, timingRests, timingLooks, timingWatches, timingAgain, timingPatience, timingCharges, onBattery, freeMemoryNow
	writes, most, naps := timingWrites, timingMost, timingNaps
	timingFirst, timingRests, timingLooks, timingWatches = 0, 10*time.Millisecond, 10*time.Millisecond, 10*time.Millisecond
	timingAgain = []time.Duration{20 * time.Millisecond, time.Hour}
	onBattery = func(*App) bool { return false }
	freeMemoryNow = func() (int64, bool) { return 500e9, true }
	model := filepath.Join(t.TempDir(), "fake.gguf") // 3 GB, none of it written
	if err := errors.Join(os.WriteFile(model, nil, 0o644), os.Truncate(model, 3e9)); err != nil {
		t.Fatal(err)
	}
	a, _ := engineApp(t, func(s *EngineSpec) { s.ModelPaths = []string{model} })
	t.Cleanup(func() { // the loop first
		select {
		case <-a.quit:
		default:
			close(a.quit)
		}
		timingLoops.Wait()
		a.timing.one.Lock()
		defer a.timing.one.Unlock()
		timingFirst, timingRests, timingLooks, timingWatches, timingAgain, timingPatience, timingCharges, onBattery, freeMemoryNow = first, rests, looks, watches, again, patience, charges, battery, memory
		timingWrites, timingMost, timingNaps = writes, most, naps
	})
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = sys
	a.sysMu.Unlock()
	a.ollama.check()
	lend(a)
	return a
}

var (
	aMac    = SysInfo{OS: "macOS", Chip: "Apple M9", RAMGB: 64, GPUs: []GPUInfo{{Name: "40-core GPU", VRAMGB: 64}}}
	anIMac  = SysInfo{OS: "Linux", Chip: "Xeon W-2150B", RAMGB: 30.6, GPUs: []GPUInfo{{Name: "AMD Radeon Pro Vega 56", VRAMGB: 8}}}
	noCard  = SysInfo{OS: "Linux", Chip: "Ryzen 5", RAMGB: 32}
	forRows = func(ms []ModelInfo) map[string]ModelInfo {
		out := map[string]ModelInfo{}
		for _, m := range ms {
			out[m.Name] = m
		}
		return out
	}
)

// loopTiming has an app time its models by itself, as it does from its start on.
func loopTiming(a *App) {
	timingLoops.Add(1)
	go func() { defer timingLoops.Done(); a.timingLoop() }()
}

func waitTimed(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting until %s", what)
		}
	}
}

// Each model a computer shares is timed once, by itself: with the same page, in the smallest window, and let go
// after. The network gets what came of it, and it's timed again only once something about it has changed.
func TestSharedModelsAreTimedOnce(t *testing.T) {
	o := newTimedOllama(t, timedModel{name: "big:27b", digest: "aaaa", size: 17e9, caps: chatCaps, onCard: 100}, timedModel{name: "small:4b", digest: "bbbb", size: 3e9, caps: append(chatCaps, "thinking"), onCard: 100},
		timedModel{name: "mine:9b", digest: "cccc", size: 6e9, caps: chatCaps}, timedModel{name: "embed:1b", digest: "dddd", size: 1e9, caps: []string{"embedding"}})
	a := timingApp(t, o, aMac)
	a.updateConfig(func(c *Config) { c.Unshared = []string{"mine:9b"} })
	loopTiming(a)
	waitTimed(t, "both shared chat models are timed", func() bool {
		return a.perf.Get("big:27b").Test != nil && a.perf.Get("small:4b").Test != nil
	})
	if got := o.names(); !slices.Equal(got, []string{"small:4b", "big:27b"}) {
		t.Fatalf("each once, the small one first, and neither the one that isn't shared nor the one that can't chat: %v", got)
	}
	o.set(func() {
		opts := o.asked[0]["options"].(map[string]any)
		if opts["num_ctx"] != float64(timingWindow) || opts["temperature"] != 0.0 || opts["num_predict"] != float64(timingWords) || o.asked[0]["keep_alive"] != "0s" || o.asked[0]["think"] != false {
			t.Errorf("how it was asked: %v, keep_alive %v, think %v", opts, o.asked[0]["keep_alive"], o.asked[0]["think"])
		}
		if _, told := o.asked[1]["think"]; told {
			t.Error("one that doesn't think was told about it")
		}
	})
	lent := forRows(a.node.lentModels())
	if m := lent["big:27b"]; m.TokS != 20 || m.ReadS != 1200 || m.StartSecs != 4 || m.Missed || m.Fault != "" {
		t.Errorf("what the network gets: %+v", m)
	}
	if e := a.perf.Get("big:27b"); e.Runs != 1 || e.Test.OnGPU != 100 || e.LoadS != 4 {
		t.Errorf("what's kept: %+v %+v", e, e.Test)
	}
	// Nothing new: nothing's timed. A newer Ollama: both again, with averages of their own.
	a.perf.Record("big:27b", ChatStats{EvalCount: 100, EvalDuration: 1e9})
	a.timing.turn.give()
	time.Sleep(150 * time.Millisecond)
	if n := len(o.names()); n != 2 {
		t.Fatalf("timed again though nothing changed: %v", o.names())
	}
	o.set(func() { o.version = "0.40.25" })
	a.ollama.check()
	waitTimed(t, "both are timed on the newer Ollama", func() bool { return len(o.names()) == 4 && a.timing.Now() == "" })
	if e := a.perf.Get("big:27b"); e.TokS != 20 || e.Runs != 1 || !strings.Contains(e.Test.Of, "0.40.25") {
		t.Errorf("figures from another Ollama were kept in the average: %+v %+v", e, e.Test)
	}
	// It isn't lending: nothing to time.
	a.node.mu.Lock()
	a.node.lending = false
	a.node.mu.Unlock()
	if _, due, _ := a.timingNext(time.Now()); due {
		t.Error("something's due on a computer that doesn't lend")
	}
}

// Whatever comes has the computer at once, and the model's timed later instead.
func TestTimingGivesWay(t *testing.T) {
	o := newTimedOllama(t, timedModel{name: "small:4b", digest: "bbbb", size: 3e9, caps: chatCaps})
	hold := make(chan struct{})
	o.hold = hold
	a := timingApp(t, o, aMac)
	loopTiming(a)
	waitTimed(t, "it's being timed", func() bool { return len(o.names()) == 1 })
	if a.timing.Now() != "small:4b" || a.buildState().Timing != "small:4b" {
		t.Error("the page isn't told")
	}
	if items := a.inTheWay(); len(items) != 0 {
		t.Errorf("being timed is in nobody's way: %v", items)
	}
	done := a.underWay("a model is downloading")
	began := time.Now()
	waitTimed(t, "its request is given up", func() bool { o.mu.Lock(); defer o.mu.Unlock(); return o.gone == 1 })
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("it took %v to give way", took)
	}
	waitTimed(t, "it has stopped", func() bool { return a.timing.Now() == "" })
	time.Sleep(100 * time.Millisecond)
	if len(o.names()) != 1 || a.perf.Get("small:4b").Test != nil {
		t.Errorf("it went on, or kept something, while the computer had work: %v", o.names())
	}
	o.set(func() { o.hold = nil })
	done()
	waitTimed(t, "it's timed after that", func() bool { return a.perf.Get("small:4b").Test != nil })
	// What other computers do for this one's network takes nothing from it.
	a.hubMu.Lock()
	a.hub = &Hub{steps: map[string]*hubStep{"x": {ID: "x", Status: "running", Assigned: "somewhere else"}}}
	a.hubMu.Unlock()
	if w := a.atWorkHere(""); len(a.inTheWay()) != 1 || w != "" {
		t.Errorf("%d in the way of quitting, and at work here with %q", len(a.inTheWay()), w)
	}
	a.hubMu.Lock()
	a.hub = nil
	a.hubMu.Unlock()
}

// The network hears that a computer times a model, since that isn't its person's work, and then what came of it. It
// begins as soon as the computer lends.
func TestTheNetworkHearsWhatWasTimed(t *testing.T) {
	o := newTimedOllama(t, timedModel{name: "small:4b", digest: "bbbb", size: 3e9, caps: chatCaps})
	hold := make(chan struct{})
	o.hold = hold
	hub := helperTestHub(t)
	srv := httptest.NewServer(hub.routes())
	defer srv.Close()
	a := timingApp(t, o, aMac)
	a.node.mu.Lock()
	a.node.lending = false
	a.node.mu.Unlock()
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = srv.URL, "tok-w", "Den Mac", "Sam" })
	a.load.mu.Lock()
	a.load.last = []loadReading{{Load: Load{GPU: 3, CPU: 3}}}
	a.load.mu.Unlock()
	hub.mu.Lock()
	hub.st.Devices["w"] = &hubDevice{ID: "w", Name: "Den Mac", Owner: "Sam", Token: "tok-w", lastSeen: time.Now()}
	hub.tokens["tok-w"] = "w"
	hub.mu.Unlock()
	loopTiming(a)
	time.Sleep(60 * time.Millisecond)
	if len(o.names()) != 0 {
		t.Fatal("timed before it lends")
	}
	if err := a.node.Connect(); err != nil {
		t.Fatal(err)
	}
	defer a.node.Disconnect("now")
	waitTimed(t, "it's being timed", func() bool { return len(o.names()) == 1 })
	seen := func() (timing bool, m ModelInfo) {
		a.node.heartbeat()
		hub.mu.Lock()
		defer hub.mu.Unlock()
		d := hub.st.Devices["w"]
		if len(d.models) > 0 {
			m = d.models[0]
		}
		return d.load != nil && d.load.Timing, m
	}
	if timing, m := seen(); !timing || m.TokS != 0 {
		t.Errorf("while it's timed the hub hears timing %v, %+v", timing, m)
	}
	close(hold)
	waitTimed(t, "it's timed", func() bool { return a.perf.Get("small:4b").Test != nil })
	if _, m := seen(); m.TokS != 20 || m.ReadS != 1200 || m.StartSecs != 4 {
		t.Errorf("and after that: %+v", m)
	}
}

// Test speed times a model at once, one that's bigger than the graphics card too, and what Chimera was timing by itself
// makes way for it.
func TestTestSpeed(t *testing.T) {
	o := newTimedOllama(t, timedModel{name: "quick:26b", digest: "bbbb", size: 18.7e9, caps: chatCaps, onCard: 31}, timedModel{name: "huge:120b", digest: "dddd", size: 65e9, caps: chatCaps},
		timedModel{name: "bad:8b", digest: "aaaa", size: 5e9, caps: chatCaps, says: "error: unknown model architecture: 'x'"})
	a := timingApp(t, o, anIMac)
	ask := func(model string) (int, map[string]any) {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/benchmark", strings.NewReader(`{"model":"`+model+`"}`))
		w := httptest.NewRecorder()
		a.handleBenchmark(w, r)
		var v map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &v)
		return w.Code, v
	}
	hold := make(chan struct{})
	defer close(hold)
	o.set(func() { o.hold = hold })
	job, _, _ := a.timingNext(time.Now())
	was := make(chan string, 1)
	for job.model.Name != "quick:26b" { // the small one that doesn't work comes first
		a.timing.put(job.model.Name, time.Hour)
		job, _, _ = a.timingNext(time.Now())
	}
	go func() { was <- a.timeOne(job) }()
	waitTimed(t, "Chimera times it by itself", func() bool { return len(o.names()) == 1 })
	o.set(func() { o.hold = nil }) // for the next one: the first still waits
	code, v := ask("quick:26b")
	why := ""
	select {
	case why = <-was:
	case <-time.After(5 * time.Second):
		t.Fatalf("Chimera's own goes on: %d %v", code, v)
	}
	if code != 200 || v["tok_s"] != 20.0 || v["read_s"] != 1200.0 || v["on_gpu"] != 31.0 || v["missed"] != false || why == "" {
		t.Errorf("%d %v, and its own gave way with %q", code, v, why)
	}
	if lent := forRows(a.node.lentModels()); lent["quick:26b"].Name == "" {
		t.Error("it runs well, and isn't lent")
	}
	if code, v = ask("huge:120b"); code != 409 || len(o.names()) != 2 {
		t.Errorf("one that fits nowhere: %d %v", code, v)
	}
	if code, v = ask("bad:8b"); code != 502 || !strings.Contains(fmt.Sprint(v), "unknown model architecture") {
		t.Errorf("one that doesn't work: %d %v", code, v)
	}
}

// Nothing's timed while the computer has something else to do, runs on its battery, or has another model in memory
// that somebody may go on with.
func TestWhatKeepsAModelFromBeingTimed(t *testing.T) {
	o := newTimedOllama(t, timedModel{name: "small:4b", digest: "bbbb", size: 3e9, caps: chatCaps}, timedModel{name: "big:27b", digest: "aaaa", size: 17e9, caps: chatCaps})
	laptop := aMac
	laptop.Laptop = true
	a := timingApp(t, o, laptop)
	job, due, _ := a.timingNext(time.Now())
	if !due || a.notResting() != "" {
		t.Fatalf("nothing's in the way: %v %q", due, a.notResting())
	}
	a.load.mu.Lock()
	a.load.last = []loadReading{{Load: Load{GPU: 90, CPU: 5}}}
	a.load.mu.Unlock()
	if w := a.notResting(); !strings.Contains(w, "busy") {
		t.Errorf("a game is running: %q", w)
	}
	a.load.forget()
	onBattery = func(*App) bool { return true }
	if w := a.notResting(); !strings.Contains(w, "battery") {
		t.Errorf("on its battery: %q", w)
	}
	onBattery = func(*App) bool { return false }

	// Another model's in memory. The one that's there is timed first, as it's loaded, and stays.
	o.set(func() { o.loaded = "big:27b" })
	if why := a.timeOne(job); !strings.Contains(why, "big:27b is in memory") || len(o.names()) != 0 {
		t.Errorf("another model was pushed out of memory: %q", why)
	}
	a.ollama.check()
	a.timing.mu.Lock()
	a.timing.later = nil
	a.timing.mu.Unlock()
	if job, _, _ = a.timingNext(time.Now()); job.model.Name != "big:27b" {
		t.Fatalf("the one in memory goes first: %s", job.model.Name)
	}
	if why := a.timeOne(job); why != "" {
		t.Fatal(why)
	}
	o.set(func() {
		if opts := o.asked[0]["options"].(map[string]any); opts["num_ctx"] != 32768.0 || o.asked[0]["keep_alive"] != "15m" || o.loaded != "big:27b" {
			t.Errorf("one in memory was loaded anew, or let go: %v, keep_alive %v", opts, o.asked[0]["keep_alive"])
		}
	})
	if e := a.perf.Get("big:27b"); e.Test.LoadS != 0 || e.TokS != 20 {
		t.Errorf("it was there, so how long it takes to load isn't known: %+v %+v", e, e.Test)
	}
	// Left there for hours with nothing going on, it doesn't keep the others out for ever. But work in between starts
	// the clock anew.
	timingPatience, timingCharges = 150*time.Millisecond, time.Millisecond
	onBattery = func(*App) bool { return true }
	a.timing.mu.Lock()
	a.timing.later, a.timing.others = nil, time.Now().Add(-time.Hour)
	a.timing.mu.Unlock()
	loopTiming(a) // (on its battery all the while: it times nothing itself)
	waitTimed(t, "the clock starts anew", func() bool { a.timing.mu.Lock(); defer a.timing.mu.Unlock(); return a.timing.others.IsZero() })
	timingPatience = 0
	job, _, _ = a.timingNext(time.Now())
	if why := a.timeOne(job); why != "" || job.model.Name != "small:4b" {
		t.Errorf("%s: %q", job.model.Name, why)
	}
	// On a Mac, one there's no memory for waits.
	freeMemoryNow = func() (int64, bool) { return 2e9, true }
	o.set(func() { o.loaded = "" })
	if why := a.noRoomToTime(t.Context(), job); !strings.Contains(why, "GB is free") {
		t.Errorf("no memory for it: %q", why)
	}
}

// A model bigger than the graphics card's memory runs partly on the processor. How well is measured, and it's lent when
// it's quick enough; before, all such were called too big. On a Mac, whose memory is one, they stay home.
func TestAModelBiggerThanTheGraphicsCard(t *testing.T) {
	o := newTimedOllama(t, timedModel{name: "fits:9b", digest: "aaaa", size: 5e9, caps: chatCaps, onCard: 100}, timedModel{name: "quick:26b", digest: "bbbb", size: 18.7e9, caps: chatCaps, onCard: 31},
		timedModel{name: "slow:70b", digest: "cccc", size: 30e9, caps: chatCaps, onCard: 20}, timedModel{name: "huge:120b", digest: "dddd", size: 65e9, caps: chatCaps})
	a := timingApp(t, o, anIMac)
	a.updateConfig(func(c *Config) { c.MaxModelGB = defaultLendLimitGB(anIMac) }) // 7 GB: as Chimera sets it at first
	all := forRows(a.annotate(a.ollama.State().Models))
	if all["quick:26b"].Spill != "untimed" || all["slow:70b"].Spill != "untimed" || all["huge:120b"].Spill != "" || all["fits:9b"].Spill != "" || all["quick:26b"].Fits != "too_big" {
		t.Fatalf("before any is timed: %+v", all)
	}
	if lent := forRows(a.node.lentModels()); len(lent) != 1 || lent["fits:9b"].Name == "" {
		t.Errorf("one that isn't known to run well is lent: %v", lent)
	}
	var order []string
	for range 3 {
		job, due, _ := a.timingNext(time.Now())
		if !due {
			t.Fatal("not all of them were due")
		}
		if order = append(order, job.model.Name); job.model.Name == "slow:70b" { // 2 tokens a second, as its own count goes
			timingWrites = 400 * time.Millisecond
			o.set(func() { o.pace = 300 * time.Millisecond })
		}
		if why := a.timeOne(job); why != "" {
			t.Fatal(why)
		}
	}
	if _, due, _ := a.timingNext(time.Now()); due || !slices.Equal(order, []string{"fits:9b", "quick:26b", "slow:70b"}) {
		t.Errorf("those that fit first, and never the one that fits nowhere: %v, more due %v", order, due)
	}
	all = forRows(a.annotate(a.ollama.State().Models))
	if m := all["quick:26b"]; m.Spill != "runs" || m.Fits != "tight" || m.CtxMax < 8192 || m.CtxMax > spillCtxMost || m.OverLimit {
		t.Errorf("one that runs well: %+v", m)
	}
	if m := all["slow:70b"]; m.Spill != "slow" || m.Fits != "too_big" || m.TokS >= spillLeast || m.TokS <= 0 {
		t.Errorf("one that crawls: %+v", m)
	}
	lent := forRows(a.node.lentModels())
	if len(lent) != 2 || lent["quick:26b"].TokS != 20 {
		t.Errorf("what's lent now: %v", lent)
	}
	if got := a.perf.Get("quick:26b").Test.OnGPU; got != 31 {
		t.Errorf("how much of it is on the card: %d", got)
	}
	// A limit the person set themself counts for those too.
	a.updateConfig(func(c *Config) { c.MaxModelGB = 10 })
	if lent = forRows(a.node.lentModels()); len(lent) != 1 {
		t.Errorf("over the limit its person set, and lent all the same: %v", lent)
	}

	for _, c := range []struct {
		sys  SysInfo
		size int64
		fits bool
	}{{anIMac, 36.1e9, true}, {anIMac, 45e9, false}, {noCard, 25e9, true}, {noCard, 34e9, false}, {aMac, 60e9, false}, {SysInfo{}, 1e9, false}} {
		if got := spillCtx(ModelInfo{SizeBytes: c.size, KV: 20480, Context: 262144}, c.sys); (got > 0) != c.fits || got > spillCtxMost {
			t.Errorf("%s, %.0f GB: a window of %d", c.sys.Chip, float64(c.size)/1e9, got)
		}
	}
	if got := spillCtx(ModelInfo{SizeBytes: 18.7e9, KV: 300_000, Context: 262144}, anIMac); got != 8192 {
		t.Errorf("one whose cache takes much of the card's memory gets the smallest window: %d", got)
	}
}

// One that doesn't work isn't given to the network once it has failed twice, and is again once it works.
func TestAModelThatDoesntWorkStaysHome(t *testing.T) {
	o := newTimedOllama(t, timedModel{name: "bad:8b", digest: "aaaa", size: 5e9, caps: chatCaps, says: "error: unknown model architecture: 'x'", params: "8B"}, timedModel{name: "junk:8b", digest: "bbbb", size: 6e9, caps: chatCaps, says: "junk", params: "8B"},
		timedModel{name: "miss:2b", digest: "cccc", size: 7e9, caps: chatCaps, says: "miss"})
	a := timingApp(t, o, aMac)
	job, _, _ := a.timingNext(time.Now())
	if why := a.timeOne(job); why != "" || job.model.Name != "bad:8b" {
		t.Fatalf("%s: %s", job.model.Name, why)
	}
	if lent := forRows(a.node.lentModels()); lent["bad:8b"].Name == "" {
		t.Error("one try is held against it")
	}
	loopTiming(a)
	waitTimed(t, "all are tried, the bad ones twice, as is one that misses things", func() bool { return len(o.names()) == 6 && a.timing.Now() == "" })
	time.Sleep(100 * time.Millisecond)
	if n := len(o.names()); n != 6 {
		t.Errorf("a third try within the hour: %v", o.names())
	}
	lent := forRows(a.node.lentModels())
	if len(lent) != 1 || !lent["miss:2b"].Missed || lent["miss:2b"].TokS != 20 {
		t.Errorf("lent: %+v", lent)
	}
	all := forRows(a.annotate(a.ollama.State().Models))
	if !strings.Contains(all["bad:8b"].Fault, "unknown model architecture") || !strings.Contains(all["junk:8b"].Fault, "geca") {
		t.Errorf("why not: %q, %q", all["bad:8b"].Fault, all["junk:8b"].Fault)
	}
	if m, ok := pickLocalModel(a.annotate(a.ollama.State().Models), "", nil, "", ""); !ok || m.Name != "miss:2b" {
		t.Errorf("Chimera picks one that doesn't work itself: %s", m.Name)
	}
	o.set(func() { o.loaded = "bad:8b" }) // the one at hand, and big enough
	a.ollama.check()
	if m, err := a.compactModel(); err != nil || m.Name != "miss:2b" {
		t.Errorf("a summary is asked of one that doesn't work: %s, %v", m.Name, err)
	}
	o.set(func() { o.loaded = "" })
	a.ollama.check()
	// A chat with it works: it's lent again, and timed.
	o.set(func() { o.models[0].says = "" })
	a.perf.Record("bad:8b", ChatStats{EvalCount: 50, EvalDuration: 1e9})
	if lent = forRows(a.node.lentModels()); lent["bad:8b"].Name == "" {
		t.Error("it works, and is still kept from the network")
	}
	a.timing.turn.give()
	waitTimed(t, "it's timed", func() bool { x := a.perf.Get("bad:8b").Test; return x != nil && x.Fault == "" })
}

// An engine is timed once its Shared switch is on, if it has never answered here, and stopped again after.
func TestASharedEngineIsTimed(t *testing.T) {
	o := newTimedOllama(t, timedModel{name: "left:1b", digest: "aaaa", size: 1e9, caps: []string{"embedding"}})
	a := timingApp(t, o, aMac)
	if _, due, _ := a.timingNext(time.Now()); due {
		t.Fatal("one that isn't shared is due")
	}
	yes := true
	for told := true; told; { // what's been said before
		select {
		case <-a.timing.turn.C():
		default:
			told = false
		}
	}
	if _, err := a.engines.SetLend("fake", &yes, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case <-a.timing.turn.C():
	default:
		t.Error("nobody told the one that times them")
	}
	job, due, _ := a.timingNext(time.Now())
	if !due || job.engine != "fake" {
		t.Fatalf("due: %v %+v", due, job)
	}
	// It isn't started beside a model somebody left in Ollama's memory, which it would push out, nor where there's no
	// room for it.
	o.set(func() { o.loaded = "left:1b" })
	if why := a.timeOne(job); why != "left:1b is in memory" {
		t.Errorf("beside a model in memory: %q", why)
	}
	o.set(func() { o.loaded = "" })
	freeMemoryNow = func() (int64, bool) { return 4e9, true }
	if why := a.timeOne(job); why != "it needs about 5 GB and 4 GB is free" {
		t.Errorf("with little memory: %q", why)
	}
	if _, due, next := a.timingNext(time.Now()); due || time.Until(next) < 9*time.Minute || a.perf.Get(enginePrefix+"fake").LoadS != 0 {
		t.Errorf("it's looked again at %v, due %v, or it was started all the same", next, due)
	}
	freeMemoryNow = func() (int64, bool) { return 500e9, true }
	a.timing.mu.Lock()
	a.timing.later = nil
	a.timing.mu.Unlock()
	a.perf.Begin(enginePrefix+"fake", job.of) // the computer froze over it
	if _, due, _ := a.timingNext(time.Now()); due {
		t.Error("an engine that froze the computer is started again")
	}
	a.perf.Begin(enginePrefix+"fake", "")
	if why := a.timeOne(job); why != "" {
		t.Fatal(why)
	}
	e := a.perf.Get(enginePrefix + "fake")
	if e.Test == nil || e.Test.Fault != "" || e.speed() <= 0 || e.LoadS <= 0 {
		t.Fatalf("what came of it: %+v %+v", e, e.Test)
	}
	waitTimed(t, "it's stopped again", func() bool { return len(a.engines.Holding()) == 0 })
	if _, due, _ = a.timingNext(time.Now()); due {
		t.Error("it's due again")
	}
	if m := a.engines.Lent()[0]; m.TokS != e.speed() || m.StartSecs != e.LoadS || m.ReadS != 800 {
		t.Errorf("what the network gets: %+v", m)
	}
	if v := a.engines.Views()[0]; v.TokS != e.speed() {
		t.Errorf("its card says %v tokens a second, it did %v", v.TokS, e.speed())
	}
	// One that was said to miss things by an older question is asked again, and the network hears how its answer began.
	for page, want := range map[int]bool{0: true, timingPageNow: false} {
		x := *e.Test
		x.Missed, x.Page, x.Said = true, page, "K-7: bay 9"
		a.perf.RecordTest(enginePrefix+"fake", x, ChatStats{})
		if _, due, _ := a.timingNext(time.Now()); due != want {
			t.Errorf("page %d: due %v", page, due)
		}
		if m := a.engines.Lent()[0]; !m.Missed || m.Slip != "K-7: bay 9" {
			t.Errorf("page %d: the network gets %+v", page, m)
		}
	}
	a.perf.RecordTest(enginePrefix+"fake", *e.Test, ChatStats{})
	// One that somebody here has turned to by then stays up.
	if err := a.engines.StartByHand(t.Context(), "fake"); err != nil {
		t.Fatal(err)
	}
	waitTimed(t, "it's up", func() bool { return a.engines.Views()[0].Status == "ready" })
	turned := func(ago time.Duration) {
		a.engines.mu.Lock()
		a.engines.engines["fake"].hereAt = time.Now().Add(-ago)
		a.engines.mu.Unlock()
	}
	turned(0)
	over := make(chan struct{})
	go func() { a.letGoTimed("fake", time.Millisecond); close(over) }()
	time.Sleep(30 * time.Millisecond)
	turned(time.Hour) // and an hour later it's still theirs, until it has been idle for as long as any
	select {
	case <-over:
	case <-time.After(3 * time.Second):
		t.Error("it's still waiting for them to be done")
	}
	if len(a.engines.Holding()) != 1 {
		t.Error("the engine somebody uses was stopped")
	}
}

// Other computers' agents hear of a model that misses what's on a page, so that isn't said lightly: not of one that
// writes its answer over several lines, nor of one that hadn't come to it when its room was gone, nor after one slip.
// One that was said to miss things by an older question is asked again, once.
func TestReadingIsJudgedFairly(t *testing.T) {
	says := []string{"", "list", "late", "aloud", "once", "miss", "misscut"}
	var ms []timedModel
	for i, s := range says {
		ms = append(ms, timedModel{name: "m" + s + ":4b", digest: fmt.Sprint(i) + "aaa", size: int64(i+1) * 1e9, caps: chatCaps, says: s})
	}
	o := newTimedOllama(t, ms...)
	a := timingApp(t, o, aMac)
	timed := func() (asked int) {
		t.Helper()
		before := len(o.names())
		for job, due, _ := a.timingNext(time.Now()); due; job, due, _ = a.timingNext(time.Now()) {
			if why := a.timeOne(job); why != "" {
				t.Fatal(job.model.Name, why)
			}
		}
		return len(o.names()) - before
	}
	if n := timed(); n != 10 { // the last three twice
		t.Errorf("asked %d times: %v", n, o.names())
	}
	for _, m := range a.node.lentModels() {
		if m.Missed != strings.HasPrefix(m.Name, "mmiss") || m.TokS != 20 || m.Missed != strings.HasPrefix(m.Slip, "K-") {
			t.Errorf("%s: %+v", m.Name, m)
		}
	}
	for i, r := range o.asked { // only a second go has the example
		text, name := r["messages"].([]any)[0].(map[string]any)["content"].(string), r["model"].(string)
		if again := i > 0 && o.asked[i-1]["model"] == name; strings.Contains(text, "each written like") != again {
			t.Errorf("%s, asked again %v: %s", name, again, text[len(text)-400:])
		}
	}
	if n := timed(); n != 0 {
		t.Errorf("asked %d times more", n)
	}
	for name, page := range map[string]int{"m:4b": 0, "mmiss:4b": timingPageNow} { // what the first question said of one
		x := *a.perf.Get(name).Test
		x.Missed, x.Page = true, page
		a.perf.RecordTest(name, x, ChatStats{})
	}
	if n := timed(); n != 1 || a.perf.Get("m:4b").Test.Missed || !a.perf.Get("mmiss:4b").Test.Missed {
		t.Errorf("asked %d times: %+v, %+v", n, a.perf.Get("m:4b").Test, a.perf.Get("mmiss:4b").Test)
	}
	// One so slow that Chimera stops it was cut off too.
	timingWrites = 300 * time.Millisecond
	known := a.ollama.State().Models
	late := known[slices.IndexFunc(known, func(m ModelInfo) bool { return m.Name == "mlate:4b" })]
	if why := a.timeOne(timingJob{model: late, of: "another"}); why != "" {
		t.Fatal(why)
	}
	if e := a.perf.Get("mlate:4b"); e.Test.Of != "another" || e.Test.Missed || e.Test.Fault != "" || e.Test.found != -1 || e.Test.TokS == 20 {
		t.Errorf("stopped as it wrote: %+v", e.Test)
	}
}

// A computer that froze or crashed while a model was timed isn't put through that again: only a try by hand, a chat
// that works, or a new Ollama, model or computer changes that. Quitting in the middle is nothing of the kind.
func TestAComputerThatFrozeOverAModel(t *testing.T) {
	o := newTimedOllama(t, timedModel{name: "big:26b", digest: "bbbb", size: 18.7e9, caps: chatCaps, onCard: 31}, timedModel{name: "small:4b", digest: "aaaa", size: 3e9, caps: chatCaps})
	a := timingApp(t, o, anIMac)
	hold := make(chan struct{})
	defer close(hold)
	o.set(func() { o.hold = hold })
	next := func(name string) timingJob {
		t.Helper()
		a.timing.mu.Lock()
		a.timing.later = nil
		a.timing.mu.Unlock()
		job, _, _ := a.timingNext(time.Now())
		if job.model.Name != name {
			t.Fatalf("next is %q, not %q", job.model.Name, name)
		}
		return job
	}
	kept := func() perfEntry { return NewPerfStore(a.dataDir).Get("big:26b") }
	a.perf.RecordTest("small:4b", modelTest{Of: next("small:4b").of, TokS: 40}, ChatStats{})
	job := next("big:26b")
	went := make(chan string, 1)
	go func() { went <- a.timeOne(job) }()
	waitTimed(t, "it's being timed", func() bool { return len(o.names()) == 1 })
	frozen := kept()
	if !frozen.begunAs(job.of) {
		t.Fatalf("nothing on the drive says that it was begun: %+v", frozen)
	}
	if m := forRows(a.annotate(a.ollama.State().Models))["big:26b"]; m.Fault != "" {
		t.Errorf("while it's timed: %+v", m)
	}
	a.stopTiming() // Chimera quits
	if why := <-went; why == "" || kept().Begun != "" {
		t.Errorf("gave way with %q, and left %+v", why, kept())
	}
	next("big:26b")

	// The computer froze.
	a.perf.Begin("big:26b", job.of)
	if job, due, _ := a.timingNext(time.Now()); due {
		t.Errorf("it's tried again: %s", job.model.Name)
	}
	if m := forRows(a.annotate(a.ollama.State().Models))["big:26b"]; m.Spill != "untimed" || !strings.Contains(m.Fault, "stopped in the middle") || forRows(a.node.lentModels())["big:26b"].Name != "" {
		t.Errorf("its row doesn't say why it isn't shared: %+v", m)
	}
	a.perf.Begin("small:4b", timedOf(ModelInfo{Digest: "sha256:aaaa"}, "0.40.21", anIMac))
	if m := forRows(a.node.lentModels())["small:4b"]; m.Name == "" || m.Fault != "" {
		t.Errorf("one that fits was well known, and is still shared: %+v", m)
	}
	o.set(func() { o.version = "0.40.22" })
	a.ollama.check()
	next("big:26b") // a new Ollama: it's due again
	o.set(func() { o.version = "0.40.21" })
	a.ollama.check()
	a.perf.Record("big:26b", ChatStats{EvalCount: 50, EvalDuration: 1e9})
	next("big:26b")
	over, second := make(chan error, 1), make(chan struct{})
	o.set(func() { o.hold = second })
	n := len(o.names())
	go func() { _, err := a.timeByHand(t.Context(), job.model); over <- err }()
	waitTimed(t, "it's timed by hand", func() bool { return len(o.names()) == n+1 })
	if !kept().begunAs(job.of) {
		t.Errorf("by hand, nothing says that it was begun: %+v", kept())
	}
	close(second)
	if err := <-over; err != nil || kept().Begun != "" || kept().Test == nil {
		t.Errorf("by hand: %v, %+v", err, kept())
	}
	ctx, cancel := context.WithCancel(t.Context())
	o.set(func() { o.hold = hold })
	n = len(o.names())
	go func() { _, err := a.timeByHand(ctx, job.model); over <- err }()
	waitTimed(t, "it's timed by hand again", func() bool { return len(o.names()) == n+1 })
	cancel() // its window was closed
	if err := <-over; err == nil || kept().Begun != "" {
		t.Errorf("by hand, and called off: %v, %+v", err, kept())
	}
	if m := forRows(a.annotate(a.ollama.State().Models))["big:26b"]; m.Spill != "runs" || m.Fault != "" {
		t.Errorf("after that: %+v", m)
	}
}

// Quitting Chimera in the middle of it leaves no mark, and none is begun after.
func TestQuittingWhileAModelIsTimed(t *testing.T) {
	o := newTimedOllama(t, timedModel{name: "small:4b", digest: "bbbb", size: 3e9, caps: chatCaps})
	a := timingApp(t, o, aMac)
	o.set(func() { o.hold = make(chan struct{}) })
	job, _, _ := a.timingNext(time.Now())
	went := make(chan string, 1)
	go func() { went <- a.timeOne(job) }()
	waitTimed(t, "it's being timed", func() bool { return len(o.names()) == 1 })
	a.Quit()
	a.Shutdown()
	if e := NewPerfStore(a.dataDir).Get("small:4b"); e.Begun != "" || e.Test != nil {
		t.Errorf("it left %+v", e)
	}
	if first, then := <-went, a.timeOne(job); first == "" || then != "Chimera quits" || len(o.names()) != 1 {
		t.Errorf("gave way with %q, and then %q", first, then)
	}
}

// One that brings Ollama itself down is let be after the second time.
func TestOllamaGoesInTheMiddleOfIt(t *testing.T) {
	o := newTimedOllama(t, timedModel{name: "heavy:8b", digest: "aaaa", size: 5e9, caps: chatCaps, says: "gone"})
	a := timingApp(t, o, aMac)
	for i := range 2 {
		job, due, _ := a.timingNext(time.Now())
		if !due {
			t.Fatalf("not due for its try %d", i+1)
		}
		if why := a.timeOne(job); why != "" {
			t.Fatal(why)
		}
		if lent := len(a.node.lentModels()); lent != 1-i {
			t.Errorf("%d models lent after try %d", lent, i+1)
		}
		time.Sleep(30 * time.Millisecond)
	}
	if job, due, _ := a.timingNext(time.Now()); due {
		t.Errorf("%s has a third try within the hour", job.model.Name)
	}
	if m := a.annotate(a.ollama.State().Models)[0]; m.Fault != "Ollama ended the reply early" {
		t.Errorf("why not: %q", m.Fault)
	}
	// One that isn't there at all says nothing about the model.
	a.perf.RecordTest("heavy:8b", modelTest{Of: "another"}, ChatStats{})
	job, _, _ := a.timingNext(time.Now())
	o.srv.Close()
	if why := a.timeOne(job); why != "Ollama doesn't answer" || a.perf.Get("heavy:8b").Test.Fault != "" {
		t.Errorf("%q, %+v", why, a.perf.Get("heavy:8b").Test)
	}
	if got, _, err := a.timeIt(t.Context(), job); err == nil || got.Fault != "" { // it went just now
		t.Errorf("%v, %+v", err, got)
	}
}

// Whatever Chimera isn't told of, it finds by itself after a while; and a model that's switched to Shared is timed soon.
func TestTimingFindsWhatsNew(t *testing.T) {
	unshared := func(t *testing.T, naps time.Duration) *App {
		o := newTimedOllama(t, timedModel{name: "small:4b", digest: "bbbb", size: 3e9, caps: chatCaps})
		a := timingApp(t, o, aMac)
		timingNaps = naps
		a.updateConfig(func(c *Config) { c.Unshared = []string{"small:4b"} })
		loopTiming(a)
		time.Sleep(100 * time.Millisecond)
		if len(o.names()) != 0 {
			t.Fatal("one that isn't shared was timed")
		}
		return a
	}
	timed := func(a *App) func() bool { return func() bool { return a.perf.Get("small:4b").Test != nil } }
	t.Run("by itself", func(t *testing.T) {
		a := unshared(t, 30*time.Millisecond)
		a.updateConfig(func(c *Config) { c.Unshared = nil }) // nobody says so
		waitTimed(t, "it's found", timed(a))
	})
	t.Run("when it's shared", func(t *testing.T) {
		a := unshared(t, time.Hour)
		w := httptest.NewRecorder()
		if a.handleSettings(w, httptest.NewRequest("POST", "/api/settings", strings.NewReader(`{"unshared":[]}`))); w.Code != 200 {
			t.Fatal(w.Body)
		}
		waitTimed(t, "it's timed", timed(a))
	})
}

// One that takes for ever has written enough after a while, and one that never gets going is said to have failed,
// rather than tried again and again.
func TestTimingEnds(t *testing.T) {
	o := newTimedOllama(t, timedModel{name: "slow:4b", digest: "bbbb", size: 3e9, caps: chatCaps})
	a := timingApp(t, o, aMac)
	job, _, _ := a.timingNext(time.Now())
	o.set(func() { o.pace = 100 * time.Millisecond })
	timingWrites, timingMost = time.Hour, 600*time.Millisecond // out of time as it writes, at its first line or so
	if why := a.timeOne(job); why != "" {
		t.Fatal(why)
	}
	if e := a.perf.Get("slow:4b"); e.Test == nil || e.Test.Fault != "" || e.Test.Missed || e.speed() < 2 || e.speed() > 14 {
		t.Fatalf("what it had written says how fast it is, and not that it can't read: %+v %+v", e, e.Test)
	}
	o.set(func() { o.hold, o.version = make(chan struct{}), "0.40.22" })
	a.ollama.check()
	job, due, _ := a.timingNext(time.Now())
	if why := a.timeOne(job); why != "" || !due {
		t.Fatalf("due %v: %s", due, why)
	}
	if e := a.perf.Get("slow:4b"); !strings.Contains(e.Test.Fault, "hardly written a word") || e.Test.Tries != 1 {
		t.Errorf("one that never said a word: %+v", e.Test)
	}
	// Its file is another one now: what the old one did isn't said of it.
	m := ModelInfo{Name: "slow:4b", Digest: "sha256:bbbb", SizeBytes: 3e9, Caps: chatCaps}
	a.perf.RecordTest("slow:4b", modelTest{Of: "bbbb 0.40.22", ReadS: 77, Missed: true}, ChatStats{})
	if got := a.annotate([]ModelInfo{m})[0]; got.ReadS != 77 || !got.Missed {
		t.Errorf("its own test: %+v", got)
	}
	m.Digest = "sha256:ffff"
	if got := a.annotate([]ModelInfo{m})[0]; got.ReadS != 0 || got.Missed {
		t.Errorf("another file's: %+v", got)
	}
}

func TestThePageAModelIsTimedWith(t *testing.T) {
	p := newTimingPage(false)
	q := newTimingPage(true)
	if p.text[:12] == q.text[:12] && strings.SplitN(p.text, "\n", 2)[0] == strings.SplitN(q.text, "\n", 2)[0] {
		t.Error("two pages begin alike: Ollama may still have the first one read")
	}
	if n := strings.Count(p.text, "\nBay "); n != timingBays {
		t.Errorf("%d bays", n)
	}
	for _, kg := range regexp.MustCompile(`, (\d+) kg, `).FindAllStringSubmatch(p.text+q.text, -1) {
		if n, _ := strconv.Atoi(kg[1]); n <= timingBays || n > 899 {
			t.Errorf("a crate of %d kg: that could be a bay", n)
		}
	}
	right, near, half := "", "", ""
	for i, l := range p.lines {
		if !strings.Contains(p.text, fmt.Sprintf("\nBay %d: crate K-%d, %d kg, ", l.bay, l.crate, l.weight)) || strings.Count(p.text, fmt.Sprintf("K-%d", l.crate)) != 2 {
			t.Errorf("line %d of what's asked isn't in the list once: %+v", i, l)
		}
		right += fmt.Sprintf("- **K-%d** is in bay %d and weighs %d kg.\n", l.crate, l.bay, l.weight)
		near += fmt.Sprintf("K-%d: bay %d1, %d kg\n", l.crate, l.bay, l.weight)
		half += fmt.Sprintf("K-%d: bay %d\n", l.crate, l.bay)
	}
	list, table, swapped, bays := "Here they are.\n\n", "| Crate | Bay | Weight |\n|---|---|---|\n", "", ""
	oneLine, oneSwapped, bayFirst, shifted, back := "", "", "", "", ""
	for i, l := range p.lines {
		next, last := p.lines[(i+1)%len(p.lines)], p.lines[(i+len(p.lines)-1)%len(p.lines)]
		list += fmt.Sprintf("**K-%d**\n\n* Bay: %d\n* Weight: %d kg\n\n", l.crate, l.bay, l.weight)
		table += fmt.Sprintf("| K-%d | %d | %d kg |\n", l.crate, l.bay, l.weight)
		swapped += fmt.Sprintf("K-%d:\n- bay %d\n- %d kg\n", l.crate, l.bay, next.weight) // each has another one's weight, the next in the reply
		bays += fmt.Sprintf("%d. Bay %d: %d kg\n", i+1, l.bay, l.weight)
		oneLine += fmt.Sprintf("Bay K-%d: bay %d, %d kg. ", l.crate, l.bay, l.weight)
		oneSwapped += fmt.Sprintf("K‑%d: bay %d, %d kg; ", l.crate, next.bay, next.weight)
		bayFirst += fmt.Sprintf("bay %d: K-%d, %d kg; ", l.bay, l.crate, l.weight)
		shifted += fmt.Sprintf("bay %d: K-%d, %d kg; ", last.bay, l.crate, l.weight)
		back += fmt.Sprintf("K-%d:\n- bay %d\n- %d kg\n", l.crate, l.bay, last.weight)
	}
	names := strings.SplitAfter(strings.SplitN(p.text, "its weight: ", 2)[1], ".")[0]
	aloud := "So it's " + names + " Let me look for each of these in the list.\n1. " + strings.ReplaceAll(names, ", ", "\n2. ")
	for _, c := range []struct {
		what, reply string
		right, told int
	}{{"right", right + "\nPeople write it down.", timingAsks, timingAsks}, {"a list each", list, timingAsks, timingAsks}, {"a table", table, timingAsks, timingAsks}, {"all on one line", oneLine + "Warehouses are big.", timingAsks, timingAsks}, {"so, the bays first", bayFirst, timingAsks, timingAsks}, {"so, each with another one's", oneSwapped, 0, timingAsks}, {"without the names", bays, timingAsks, 0},
		{"nearly right", near, 0, timingAsks}, {"without the weights", half, 0, 0}, {"thinking aloud", aloud, 0, 0}, {"another one's weight", swapped, 0, timingAsks}, {"the last one's weight", back, 0, timingAsks}, {"the last one's bay", shifted, 0, timingAsks}, {"only the example", "K-12345: bay 999, 50 kg", 0, 0}, {"nothing", "", 0, 0}} {
		if right, told := p.found(c.reply); right != c.right || told != c.told {
			t.Errorf("%s: %d right and %d told, not %d and %d, in\n%s", c.what, right, told, c.right, c.told, c.reply)
		}
	}
	if len(p.lines) != timingAsks || !strings.Contains(p.text, "with its bay and its weight: K-") || !strings.Contains(q.text, "with its bay and its weight, each written like “K-12345: bay 999, 50 kg”: K-") {
		t.Errorf("%d lines are asked for: %s\n%s", len(p.lines), p.text[len(p.text)-400:], q.text[len(q.text)-400:])
	}
	good := "Bay 71, 318 kg. " + strings.Repeat("People who run a warehouse number every shelf, and whoever moves something writes down where it went. ", 5)
	for s, want := range map[string]bool{good: false, strings.Repeat("geca", 100): true, strings.Repeat("!!!! ", 100): true, "ok": false, good + strings.Repeat(" gecag", 60): true,
		strings.Repeat("仓库里的每个货架都有编号，搬动货物的人会记下新的位置，", 12) + "以后就能找到。": false, strings.Repeat("0123456789 ", 40): true,
		"| Bay | Weight |\n|---|---|\n" + strings.Repeat("| 71 | 318 kg |\n| 72 | 90 kg, by the door |\n", 9): false} {
		if gibberish(s) != want {
			t.Errorf("gibberish(%.40q…) = %v", s, !want)
		}
	}
}

// What a step has to read counts where a computer has timed it, and a model that runs partly on the processor isn't
// taken for the biggest there is.
func TestTheHubGoesByWhatWasMeasured(t *testing.T) {
	long := &hubStep{Messages: []ChatMessage{{Role: "user", Content: strings.Repeat("abcd", 10_000)}}}
	m := ModelInfo{Name: "x:9b", ParamsB: 9, SizeBytes: 6e9, TokS: 50}
	slow, quick := m, m
	slow.ReadS, quick.ReadS = 100, 2000
	if a, b, c := etaFor(m, long), etaFor(slow, long), etaFor(quick, long); a != eta(m) || round1(b-a) != 100 || round1(c-a) != 5 {
		t.Errorf("unknown %.1f, at 100 a second %.1f, at 2000 %.1f", a, b, c)
	}
	m.StartSecs = 14
	if loadSecs(m) != 14 {
		t.Error("how long it took to load there isn't used")
	}
	if m.Loaded = true; loadSecs(m) != 0 {
		t.Error("it's in memory")
	}
	// So do jobs: what they cost there, and how long one may go without a word.
	pace, dv := NewJobPaceStore(t.TempDir()), DeviceView{ID: "a"}
	if a, b := pace.cost(dv, quick), pace.cost(dv, slow); round1(b-a) != 19 {
		t.Errorf("a job's cost: %.1f and %.1f", a, b)
	}
	if a, b := silentFor(quick, 3000), silentFor(slow, 3000); a != jobSilent+20*time.Second || b != jobSilent+30*time.Second {
		t.Errorf("silent for %v and %v", a, b)
	}
	h := &Hub{st: hubState{Devices: map[string]*hubDevice{}}}
	d := &hubDevice{ID: "a", ollamaOK: true, models: []ModelInfo{{Name: "spills:40b", ParamsB: 40, Fits: "tight", Spill: "runs", TokS: 21, CtxMax: 32768, Caps: chatCaps}, {Name: "fits:27b", ParamsB: 27, Fits: "comfortable", TokS: 60, CtxMax: 32768, Caps: chatCaps}}}
	if got, _, ok := h.fits(d, &hubStep{Prefer: "largest", Created: time.Now()}); !ok || got != "fits:27b" {
		t.Errorf("the biggest: %s", got)
	}
	if got, _, ok := h.fits(d, &hubStep{Model: "spills:40b", Created: time.Now()}); !ok || got != "spills:40b" {
		t.Errorf("by its name: %s", got)
	}
	// While a model is timed there the computer isn't busy with its person's work: it gives way at once.
	d.online, d.lastSeen, d.load = true, time.Now(), &Load{GPU: 95, CPU: 90}
	h.ownWorkLocked(d)
	if h.elsewhereLocked(d) < loadMinds {
		t.Error("a game is running there, and it counts as free")
	}
	d.ownAt, d.ownCPU, d.load.Timing = time.Time{}, 0, true
	if h.ownWorkLocked(d); h.elsewhereLocked(d) != 0 {
		t.Errorf("busy with being timed: %d", h.elsewhereLocked(d))
	}
	var tm modelTimer
	was := tm.lately()
	tm.begin("x", nil)
	during := tm.lately()
	if tm.begin("", nil); was || !during || !tm.lately() {
		t.Error("when its load is its own")
	}
	if tm.ended = time.Now().Add(-time.Hour); tm.lately() {
		t.Error("an hour later it still is")
	}
}

// An agent that hands out jobs hears how fast each model is where it is, and whether that was measured.
func TestJobsHearHowFastEachModelIs(t *testing.T) {
	for want, m := range map[string]ModelInfo{
		"writes 18 tokens a second and reads 118, ready after 28 s": {TokS: 17.6, ReadS: 118, StartSecs: 28},
		"writes 18 tokens a second and reads 118":                   {TokS: 17.6, ReadS: 118, StartSecs: 28, Loaded: true},
		"writes 6.2 tokens a second":                                {TokS: 6.2, StartSecs: 4},
		"likely about 53 tokens a second, not measured yet":         {EstTokS: 53},
		"": {},
		"writes 40 tokens a second, but can't find things in a long text (asked for five lines of a list of 120, it got one right at most)": {TokS: 40, Missed: true},
	} {
		if got := speedWords(m); got != want {
			t.Errorf("got  %q\nwant %q", got, want)
		}
	}
	d := DeviceView{ID: "a", Name: "Den PC", OllamaOK: true, Models: []ModelInfo{{Name: "gemma4:26b", ParamsB: 26, Fits: "tight", Spill: "runs", TokS: 31.2, ReadS: 171, CtxMax: 16384, Caps: chatCaps}}}
	if got := rosterWords([]DeviceView{d}, nil); !strings.Contains(got, "gemma4:26b (26B, writes 31 tokens a second and reads 171, up to 16K of context") {
		t.Errorf("the roster: %s", got)
	}
}

// How fast an engine reads is its own count of what it had to read anew, and only of enough to tell.
func TestWhatIsKeptOfAModelsSpeed(t *testing.T) {
	p := NewPerfStore(t.TempDir())
	old := modelTest{Of: "a", TokS: 50, At: time.Now()}
	p.RecordTest("X:latest", old, ChatStats{EvalCount: 100, EvalDuration: 2e9, LoadDuration: 3e9})
	p.Record("x", ChatStats{EvalCount: 100, EvalDuration: 1e9})
	if e := p.Get("x"); e.TokS != 65 || e.LoadS != 3 || e.Runs != 2 || e.Test.TokS != 50 {
		t.Errorf("a reply after its test: %+v", e)
	}
	p.RecordTest("x", modelTest{Of: "b", TokS: 10, At: time.Now()}, ChatStats{EvalCount: 100, EvalDuration: 10e9})
	if e := NewPerfStore(filepath.Dir(p.path)).Get("x"); e.TokS != 10 || e.Runs != 1 || e.LoadS != 0 || e.Test == nil || e.Test.Of != "b" {
		t.Errorf("another file under its name: %+v", e)
	}
	p.RecordTest("x", modelTest{Of: "b", Fault: "it broke", Tries: 1, At: time.Now()}, ChatStats{})
	if e := p.Get("x"); e.TokS != 10 || e.Test.Fault == "" {
		t.Errorf("one that broke: %+v", e)
	}
	if p.Record("x", ChatStats{EvalCount: 100, EvalDuration: 10e9}); p.Get("x").Test != nil {
		t.Error("it worked since: it's due to be timed again")
	}
}

func TestThePageSaysHowFastModelsAre(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_timing_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}

// TestTimingARealModel times real models in this computer's Ollama, when it's asked to (CHIMERA_TEST_TIMING=<model>,…).
func TestTimingARealModel(t *testing.T) {
	names := os.Getenv("CHIMERA_TEST_TIMING")
	if names == "" {
		t.Skip("CHIMERA_TEST_TIMING names no model")
	}
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:11434")
	a.sys = detectSysInfo()
	a.ollama.check()
	all := forRows(a.annotate(a.ollama.State().Models))
	for _, n := range strings.Split(names, ",") {
		m, ok := all[n]
		if !ok {
			t.Errorf("no %s here", n)
			continue
		}
		for range 3 {
			p, began := newTimingPage(false), time.Now()
			var said, thought strings.Builder
			var r modelTest
			_, err := a.timeOllama(t.Context(), m, []ChatMessage{{Role: "user", Content: p.text}}, &said, &thought, &r)
			found, _ := p.found(said.String())
			t.Logf("%s in %.1f s: writes %.1f, reads %.0f, ready in %.1f, %d%% on the card, found %d of %d, no language %v, %v\n%s", n, time.Since(began).Seconds(),
				r.TokS, r.ReadS, r.LoadS, r.OnGPU, found, timingAsks, gibberish(thought.String()+said.String()), err, shortLine(said.String(), 260))
		}
	}
}
