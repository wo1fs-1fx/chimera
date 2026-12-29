package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// cardApp is an app on a computer with a graphics card of its own (FX4) that lends two engines,
// "one" and "two", Ollama's models and a Head that needs the GPU. logs is what each engine was asked.
func cardApp(t *testing.T) (a *App, logs map[string]string, o *thinkOllama) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := t.TempDir()
	logs = map[string]string{}
	var specs []EngineSpec
	for _, id := range []string{"one", "two"} {
		model := filepath.Join(dir, id+".gguf")
		if err := os.WriteFile(model, []byte("not really a model: "+id), 0o644); err != nil {
			t.Fatal(err)
		}
		logs[id] = filepath.Join(dir, id+".jsonl")
		specs = append(specs, EngineSpec{ID: id, Name: "Engine " + strings.ToUpper(id[:1]) + id[1:], Port: freePort(t), Context: 32768, ModelPaths: []string{model}, Lend: true,
			Command:  []string{os.Args[0], "-test.run=^TestFakeEngineServer$", "--", "fake-engine", "{port}", logs[id], "{context}"},
			Thinking: []string{"off", "high"}, DefaultThinking: "high", StartSeconds: 30})
	}
	b, _ := json.Marshal(specs)
	if err := os.WriteFile(filepath.Join(dir, "engines.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	a = NewApp(dir, 0, 0, "http://127.0.0.1:1")
	t.Cleanup(a.engines.StopAll)
	o = newThinkOllama(t)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = roomySys
	a.sysMu.Unlock()
	a.ollama.check()
	a.updateConfig(func(c *Config) { c.DeviceName, c.MaxSlots = "FX4", 1 })
	installHead(t, a, "paints", "Paints", true)
	lend(a)
	return a, logs, o
}

// asLent has engine id answer a step for another computer; told is what it said on the way.
func asLent(a *App, id, words string) (final genEvent, told string) {
	none := ""
	var mu sync.Mutex
	var said []string
	final = a.engines.RunWith(context.Background(), id, []ChatMessage{{Role: "user", Content: words}}, engineRun{Lent: true, Note: &none, NoTools: true, Thinking: "off"}, func(ev genEvent) {
		if ev.Type == "status" {
			mu.Lock()
			said = append(said, ev.Reason)
			mu.Unlock()
		}
	})
	return final, strings.Join(said, " | ")
}

// handedBack is a stand-in hub that only hears what becomes of the steps a computer runs.
type handedBack struct {
	c *HubClient

	mu     sync.Mutex
	fails  map[string]failReq
	lines  []string
	beside int // how many replies an engine there wrote at once, at most
}

func newHandedBack(t *testing.T) *handedBack {
	t.Helper()
	h := &handedBack{fails: map[string]failReq{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/steps/"), "/")[0]
		h.mu.Lock()
		defer h.mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/fail"):
			var f failReq
			_ = json.NewDecoder(r.Body).Decode(&f)
			h.fails[id] = f
		case strings.HasSuffix(r.URL.Path, "/progress"):
			var p progressReq
			_ = json.NewDecoder(r.Body).Decode(&p)
			if h.beside = max(h.beside, p.Beside); p.Status != "" {
				h.lines = append(h.lines, p.Status)
			}
		}
		w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	c, err := NewHubClient(srv.URL, "tok")
	if err != nil {
		t.Fatal(err)
	}
	h.c = c
	return h
}

// run has a run the step and says how it was handed back (an empty failReq: it was done).
func (h *handedBack) run(t *testing.T, a *App, s *Assignment) failReq {
	t.Helper()
	a.node.runStep(h.c, s)
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		a.node.mu.Lock()
		_, on := a.node.running[s.StepID]
		a.node.mu.Unlock()
		if !on {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("step %s never ended", s.StepID)
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.fails[s.StepID]
}

func (h *handedBack) said() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.lines)
}

// On a computer with a graphics card of its own, an engine that only another computer's step used
// doesn't keep the rest off the network while it sits idle: everything is offered, and it stops
// for whatever comes next. At work, it has the card: a Head isn't offered behind it, and a model
// is, for when it's done (one step runs at a time there). (Dec 21 2026: FX4's idle Flash Next kept
// its picture and 3D Heads off the network through both rounds of a night's model-making.)
func TestAnEngineLeftIdleByAnotherComputerGivesWay(t *testing.T) {
	a, logs, _ := cardApp(t)
	offers := func(when string, want ...string) {
		t.Helper()
		got := names(a.node.lentModels())
		for _, w := range want {
			if !slices.Contains(got, w) {
				t.Fatalf("%s: offered %v, not %s", when, got, w)
			}
		}
	}
	head := func() bool { pi, _ := headIn(a.node.lentProfile(), "paints"); return pi.Have }

	// At work on a step.
	ctx, cancel := context.WithCancel(context.Background())
	none, ended := "", make(chan genEvent, 1)
	go func() {
		ended <- a.engines.RunWith(ctx, "one", []ChatMessage{{Role: "user", Content: "slow please"}}, engineRun{Lent: true, Note: &none, NoTools: true}, func(genEvent) {})
	}()
	waitFor(t, "engine one at work", func() bool { return len(requestsIn(t, logs["one"])) == 1 })
	offers("while it works", "one", "two", "qwen3:14b")
	if head() {
		t.Fatal("a Head that needs the GPU is offered behind a working engine")
	}
	if n := a.buildState().Lending.Note; !strings.Contains(n, "While Engine One works for another computer it has the GPU, so the Heads that need the GPU wait until it's done.") {
		t.Fatalf("the lending line: %q", n)
	}
	if _, why := a.useGPU("Paints"); !strings.Contains(why, "FX4 is running Engine One") {
		t.Fatalf("a Head beside a working engine: %q", why)
	}
	a.updateConfig(func(c *Config) { c.MaxSlots = 2 }) // two steps at a time: nothing else beside it
	if got := names(a.node.lentModels()); !slices.Equal(got, []string{"one"}) {
		t.Fatalf("with two steps at a time, offered %v", got)
	}
	a.updateConfig(func(c *Config) { c.MaxSlots = 1 })
	cancel()
	<-ended

	// Idle: all of it, and the next engine's step has it stop.
	waitEngine(t, a, "one", "ready")
	offers("idle", "one", "two", "qwen3:14b")
	if lv := a.buildState().Lending; !head() || lv.Note != "" {
		t.Fatalf("idle: the Head offered %v, the lending line %q", head(), lv.Note)
	}
	ev, told := asLent(a, "two", "echo hello")
	if ev.Type != "done" || !strings.Contains(told, "Stopping Engine One, which is idle, so Engine Two can start…") {
		t.Fatalf("the other engine's step: %+v, told %q", ev, told)
	}
	if engineStatus(a, "one") != "stopped" || engineStatus(a, "two") != "ready" {
		t.Fatalf("one is %s, two %s", engineStatus(a, "one"), engineStatus(a, "two"))
	}
	// A Head has it stop too, before it runs (this one has no program to run).
	a.runPlugin(context.Background(), "s1", "paints", []byte(`{}`), nil)
	if engineStatus(a, "two") != "stopped" || len(a.runningGPUHeads()) != 0 {
		t.Fatalf("after a Head: two is %s, running %v", engineStatus(a, "two"), a.runningGPUHeads())
	}
}

// An engine this computer uses itself keeps its card: while a chat here is on it and for a while
// after, nothing else is offered, and a step that was on its way goes back. Then it gives way to
// the network's work as well, but a chat here on another engine doesn't stop it.
func TestAnEngineUsedHereKeepsItsCard(t *testing.T) {
	a, _, o := cardApp(t)
	if ev := a.engines.Run(context.Background(), "one", []ChatMessage{{Role: "user", Content: "echo hi"}}, "off", func(genEvent) {}); ev.Type != "done" {
		t.Fatalf("%+v", ev)
	}
	asLent(a, "one", "echo a step in between")
	if got := names(a.node.lentModels()); !slices.Equal(got, []string{"one"}) {
		t.Fatalf("just used here, offered %v", got)
	}
	if pi, _ := headIn(a.node.lentProfile(), "paints"); pi.Have || pi.Note != "paused while Engine One has the GPU" {
		t.Fatalf("the Head: %+v", pi)
	}
	if n := a.buildState().Lending.Note; !strings.Contains(n, "While Engine One runs it has the GPU, so your Ollama models and the Heads that need the GPU are paused") {
		t.Fatalf("the lending line: %q", n)
	}
	hub := newHandedBack(t)
	for _, model := range []string{"two", "qwen3:14b"} {
		if f := hub.run(t, a, &Assignment{StepID: "s-" + model, Kind: "chat", Model: model, Messages: []ChatMessage{{Role: "user", Content: "hello"}}}); f.Error != "FX4 is running Engine One, which has its GPU" || !f.Retryable {
			t.Fatalf("a step for %s that was on its way: %+v", model, f)
		}
	}
	a.engines.GiveWay(context.Background(), headRoom, nil)
	if engineStatus(a, "one") != "ready" {
		t.Fatal("it gave way while it's this computer's own")
	}

	was := engineKeep
	engineKeep = time.Millisecond
	t.Cleanup(func() { engineKeep = was })
	time.Sleep(5 * time.Millisecond)
	if got := names(a.node.lentModels()); !slices.Contains(got, "two") || !slices.Contains(got, "qwen3:14b") {
		t.Fatalf("a while after, offered %v", got)
	}
	a.engines.Wanted("one") // its Start button: used here last
	time.Sleep(5 * time.Millisecond)
	if ids := a.engines.idleLeft("two", false); len(ids) != 0 {
		t.Fatalf("a chat here on the other engine would stop %v", ids)
	}
	// A step on Ollama has it stop, and says so.
	if f := hub.run(t, a, &Assignment{StepID: "s-ollama", Kind: "chat", Model: "qwen3:14b", Messages: []ChatMessage{{Role: "user", Content: "hello"}}}); f.Error != "" {
		t.Fatalf("the step on Ollama: %+v", f)
	}
	if last, _ := o.sent(); engineStatus(a, "one") != "stopped" || last["model"] != "qwen3:14b" || !slices.Contains(hub.said(), "Stopping Engine One, which is idle, to free the GPU…") {
		t.Fatalf("one is %s, Ollama was asked %v, the hub heard %v", engineStatus(a, "one"), last["model"], hub.said())
	}
}

// Work of this computer's own needs the card too: a chat on Ollama here has an engine that another
// computer's step left idle stop first. On a Mac, whose memory is shared, it stays up beside it;
// another engine's start still has it stop there, since two of them seldom fit.
func TestWorkHereStopsAnEngineLeftIdle(t *testing.T) {
	a, _, _ := cardApp(t)
	var said []string
	say := func(s string) { said = append(said, s) }
	mac := func(on bool) {
		a.sysMu.Lock()
		a.sys = roomySys
		if on {
			a.sys = SysInfo{OS: "macOS", Chip: "Apple M3 Ultra", RAMGB: 96, Cores: 28}
		}
		a.sysMu.Unlock()
	}
	mac(true)
	asLent(a, "one", "echo hi")
	a.engines.StopAllTyped(context.Background(), say, true)
	a.engines.GiveWay(context.Background(), 0, say)
	if engineStatus(a, "one") != "ready" || len(said) != 0 {
		t.Fatalf("on a Mac: one is %s, said %q", engineStatus(a, "one"), said)
	}
	if ev := a.engines.Run(context.Background(), "two", []ChatMessage{{Role: "user", Content: "echo hi"}}, "off", func(genEvent) {}); ev.Type != "done" || engineStatus(a, "one") != "stopped" {
		t.Fatalf("another engine's start on a Mac: %+v, one is %s", ev, engineStatus(a, "one"))
	}
	a.engines.Stop("two")
	mac(false)
	asLent(a, "one", "echo hi")
	a.engines.StopAllTyped(context.Background(), say, false) // a chat that goes to another computer needs nothing here
	if engineStatus(a, "one") != "ready" {
		t.Fatal("stopped for a chat that runs elsewhere")
	}
	a.engines.StopAllTyped(context.Background(), say, true)
	if engineStatus(a, "one") != "stopped" || !slices.Equal(said, []string{"Stopping Engine One, which is idle, to free the GPU…"}) {
		t.Fatalf("one is %s, said %q", engineStatus(a, "one"), said)
	}
}

// A Mac's GPU shares the computer's memory: there an engine another computer's step left idle stays up
// beside work that has room, and stops for work that hasn't. One a chat there used last stays. (Dec 22
// 2026: FX1's idle Qwen4 held most of its 24 GB, so its picture Head wouldn't load, and its 3D Head was
// killed after a minute and a half.)
func TestAnEngineLeftIdleOnAMacGivesUpItsMemory(t *testing.T) {
	a, _, o := cardApp(t)
	a.sysMu.Lock()
	a.sys = SysInfo{OS: "macOS", Chip: "Apple M4 Pro", RAMGB: 24, Cores: 12}
	a.sysMu.Unlock()
	free, known, was := int64(0), true, freeMemoryNow
	freeMemoryNow = func() (int64, bool) { return free, known }
	t.Cleanup(func() { freeMemoryNow = was })
	installHead(t, a, "shapes", "Shapes", false) // made before Heads could say they need the GPU
	installHead(t, a, "speaks", "Speaks", false)
	a.tools.mu.Lock()
	m := &a.tools.plugins["shapes"].Manifest
	m.TaskKinds, m.Accepts, m.Produces = []string{"mesh-generation"}, []string{"image/png"}, []string{"model/gltf-binary"}
	m = &a.tools.plugins["speaks"].Manifest
	m.TaskKinds, m.Produces = []string{"speech"}, []string{"audio/aiff"}
	a.tools.mu.Unlock()
	hub := newHandedBack(t)

	const said = "Stopping Engine One, which is idle, to free its memory…"
	head := func(id string) func(func(string)) {
		return func(say func(string)) {
			a.runPlugin(context.Background(), "s-"+id, id, []byte(`{}`), func(s string, _ float64) { say(s) })
		}
	}
	for _, c := range []struct {
		what  string
		free  int64
		known bool
		stops bool
		do    func(say func(string))
	}{
		{"a Head with room", 40 << 30, true, false, head("paints")},
		{"a Head with too little", 5 << 30, true, true, head("paints")},
		{"one that makes 3D and doesn't say it needs the GPU", 5 << 30, true, true, head("shapes")},
		{"one that needs neither", 5 << 30, true, false, head("speaks")},
		{"a Head where free memory can't be told", 0, false, true, head("paints")},
		{"a Head's step for the network", 5 << 30, true, true, func(say func(string)) {
			hub.run(t, a, &Assignment{StepID: "s-net", Kind: "run_plugin", Plugin: "paints", Input: []byte(`{"options":{}}`)})
			say(said) // it's over within the second its words are posted after
		}},
		{"a model that has room", 20 << 30, true, false, func(func(string)) {
			hub.run(t, a, &Assignment{StepID: "s-fits", Kind: "chat", Model: "qwen3:14b", Messages: []ChatMessage{{Role: "user", Content: "hello"}}})
		}},
		{"a model that hasn't", 10 << 30, true, true, func(say func(string)) {
			hub.run(t, a, &Assignment{StepID: "s-big", Kind: "chat", Model: "qwen3:14b", Messages: []ChatMessage{{Role: "user", Content: "hello"}}})
			for _, s := range hub.said() {
				say(s)
			}
		}},
	} {
		if ev, _ := asLent(a, "one", "echo hi"); ev.Type != "done" {
			t.Fatalf("%s: the step before it: %+v", c.what, ev)
		}
		hub.mu.Lock()
		hub.lines = nil
		hub.mu.Unlock()
		free, known = c.free, c.known
		var mu sync.Mutex
		var heard []string
		c.do(func(s string) { mu.Lock(); heard = append(heard, s); mu.Unlock() })
		want := map[bool]string{true: "stopped", false: "ready"}[c.stops]
		if got := engineStatus(a, "one"); got != want || slices.Contains(heard, said) != c.stops {
			t.Fatalf("%s: the engine is %s, want %s; heard %q", c.what, got, want, heard)
		}
	}
	if last, _ := o.sent(); last["model"] != "qwen3:14b" {
		t.Fatalf("Ollama was asked %v", last["model"])
	}

	// One that's loaded wants no more room; and work that wants none stops nothing.
	if n := a.node.ollamaRoom("qwen3:14b"); n != roomFor(9e9) {
		t.Fatalf("a model of 9 GB wants %d", n)
	}
	a.ollama.mu.Lock()
	for i := range a.ollama.state.Models {
		a.ollama.state.Models[i].Loaded = a.ollama.state.Models[i].Name == "qwen3:14b"
	}
	a.ollama.mu.Unlock()
	if n := a.node.ollamaRoom("qwen3:14b"); n != 0 {
		t.Fatalf("a loaded one wants %d", n)
	}
	asLent(a, "one", "echo hi")
	free, known = 1<<30, true
	a.engines.GiveWay(context.Background(), 0, nil)
	if engineStatus(a, "one") != "ready" {
		t.Fatal("stopped for work that wants no memory")
	}

	// A chat on this Mac used it last, a while ago: it would have to read the chat again.
	if ev := a.engines.Run(context.Background(), "one", []ChatMessage{{Role: "user", Content: "echo hi"}}, "off", func(genEvent) {}); ev.Type != "done" {
		t.Fatalf("%+v", ev)
	}
	keep := engineKeep
	engineKeep = time.Millisecond
	t.Cleanup(func() { engineKeep = keep })
	time.Sleep(5 * time.Millisecond)
	a.engines.GiveWay(context.Background(), headRoom, nil)
	if engineStatus(a, "one") != "ready" {
		t.Fatal("stopped one that a chat here used last")
	}
}

// For real, through a hub: one computer asks for FX4's first engine, then its second, then an
// Ollama model there, each answered as it's asked rather than when the one before it has sat idle
// for its 20 minutes.
func TestStepsForDifferentModelsFollowEachOtherOnOneCard(t *testing.T) {
	a, logs, _ := cardApp(t)
	hub := helperTestHub(t)
	srv := httptest.NewServer(hub.routes())
	defer srv.Close()
	me := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	me.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = srv.URL, "tok-a", "Studio", "Sam" })
	a.node.mu.Lock()
	a.node.lending = false // Connect turns it on, and starts asking for work
	a.node.mu.Unlock()
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.Owner = srv.URL, "tok-w", "Sam" })
	hub.mu.Lock()
	hub.st.Devices["a"] = &hubDevice{ID: "a", Name: "Studio", Owner: "Sam", Token: "tok-a", online: true, lastSeen: time.Now()}
	hub.st.Devices["w"] = &hubDevice{ID: "w", Name: "FX4", Owner: "Sam", Token: "tok-w", lastSeen: time.Now()}
	hub.tokens["tok-a"], hub.tokens["tok-w"] = "a", "w"
	hub.mu.Unlock()
	go a.node.membershipLoop()
	t.Cleanup(func() { a.quitOnce.Do(func() { close(a.quit) }) })
	if err := a.node.Connect(); err != nil {
		t.Fatal(err)
	}
	defer a.node.Disconnect("now")
	offered := func(model string) func() bool {
		return func() bool {
			hub.mu.Lock()
			defer hub.mu.Unlock()
			w := hub.st.Devices["w"]
			return w.lending && hasModel(w.models, model)
		}
	}
	waitFor(t, "the hub to hear of FX4's models", offered("two"))
	for _, model := range []string{"one", "two", "qwen3:14b", "one"} {
		waitFor(t, model+" offered", offered(model))
		t0 := time.Now()
		var words strings.Builder
		ev := me.runPrompt(context.Background(), submitReq{Model: model, Target: "w", NotHere: true, NoShift: true, NeedCtx: 5000, Think: "off",
			Messages: []ChatMessage{{Role: "user", Content: "hello there"}}}, func(e genEvent) { words.WriteString(e.Content) }, nil)
		if ev.Type != "done" || words.Len() == 0 || time.Since(t0) > 20*time.Second {
			t.Fatalf("%s: %+v %q after %s", model, ev, words.String(), time.Since(t0))
		}
	}
	if len(requestsIn(t, logs["one"])) != 2 || len(requestsIn(t, logs["two"])) != 1 {
		t.Fatalf("one was asked %d times, two %d", len(requestsIn(t, logs["one"])), len(requestsIn(t, logs["two"])))
	}
}

// The engine someone here picks gets the room: another that a chat here left idle stops when the two can't
// be up together, and one still writing is waited for. (Dec 22 2026: Flash Next kept its 48 GB for its idle
// minutes after a chat, so a 60 GB model picked next loaded beside it on 96 GB, and the Mac swapped; another
// of InferSSD's would have failed on the device lock they share.)
func TestTheEnginePickedHereGetsTheRoom(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a symlink to the stand-in needs rights there")
	}
	free, known, was := int64(0), true, freeBesideEngineNow
	freeBesideEngineNow = func() (int64, bool) { return free, known }
	t.Cleanup(func() { freeBesideEngineNow = was })
	const stopped = "Stopping Engine One, which is idle, so Engine Two can start…"
	engines := func(t *testing.T, size int64, program string) *App {
		dir := t.TempDir()
		a, _ := standInEngines(t, func(s *EngineSpec) {
			if size > 0 { // a sparse file: it takes no room on the disk
				p := filepath.Join(dir, s.ID+".gguf")
				if err := os.WriteFile(p, []byte("GGUF"), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.Truncate(p, size); err != nil {
					t.Fatal(err)
				}
				s.ModelPaths = []string{p}
			}
			if program != "" {
				p := filepath.Join(dir, program+"-"+s.ID)
				if err := os.Symlink(os.Args[0], p); err != nil {
					t.Fatal(err)
				}
				s.Command[0] = p
			}
		}, "one", "Engine One", "two", "Engine Two")
		return a
	}
	chat := func(t *testing.T, a *App, ctx context.Context, id, words string) (genEvent, []string) {
		var mu sync.Mutex
		var said []string
		ev := a.engines.Run(ctx, id, []ChatMessage{{Role: "user", Content: words}}, "off", func(ev genEvent) {
			if ev.Type == "status" {
				mu.Lock()
				said = append(said, ev.Reason)
				mu.Unlock()
			}
		})
		mu.Lock()
		defer mu.Unlock()
		return ev, said
	}
	for _, c := range []struct {
		what    string
		size    int64
		program string
		free    int64
		known   bool
		card    bool
		stops   bool
	}{
		{"no room for both", 40 << 30, "", 45 << 30, true, false, true},
		{"room for both", 40 << 30, "", 60 << 30, true, false, false},
		{"free memory can't be told", 40 << 30, "", 0, false, false, true},
		{"how much it takes isn't known", 0, "", 1 << 30, true, false, false},
		{"InferSSD's share a device lock", 4, "inferssd-fast", 90 << 30, true, false, true},
		{"a graphics card holds one", 4, "", 90 << 30, true, true, true},
	} {
		t.Run(c.what, func(t *testing.T) {
			a := engines(t, c.size, c.program)
			if c.card {
				a.sysMu.Lock()
				a.sys = roomySys
				a.sysMu.Unlock()
			}
			free, known = c.free, c.known
			if ev, _ := chat(t, a, context.Background(), "one", "echo hi"); ev.Type != "done" {
				t.Fatalf("the first: %+v", ev)
			}
			ev, said := chat(t, a, context.Background(), "two", "echo hi")
			if ev.Type != "done" || slices.Contains(said, stopped) != c.stops || engineStatus(a, "one") != map[bool]string{true: "stopped", false: "ready"}[c.stops] {
				t.Fatalf("%+v; one is %s; said %q", ev, engineStatus(a, "one"), said)
			}
		})
	}

	// InferSSD reads its model from the drive as it goes: its cache takes half of the memory at most, however big the model.
	a := engines(t, 300<<30, "inferssd")
	a.sysMu.Lock()
	a.sys = SysInfo{OS: "macOS", Chip: "Apple M3 Ultra", RAMGB: 96}
	a.sysMu.Unlock()
	spec, _ := a.engines.Spec("one")
	if got := a.engineWants(spec); got != 48<<30 {
		t.Errorf("a 300 GB model read from the drive on 96 GB wants %d GB", got>>30)
	}

	// One that's starting counts as at work, with the memory that it's still to take; one whose start is called off doesn't.
	a, known = engines(t, 40<<30, ""), true
	for _, c := range []struct {
		free       int64
		callingOff bool
		busy       []string
	}{{100 << 30, false, nil}, {90 << 30, false, []string{"one"}}, {90 << 30, true, nil}} {
		free = c.free
		a.engines.mu.Lock()
		one, _ := a.engines.getLocked("one")
		one.status, one.starting, one.callingOff = "starting", make(chan struct{}), c.callingOff
		a.engines.mu.Unlock()
		if idle, busy := a.engines.inItsWay("two"); idle != nil || !slices.Equal(busy, c.busy) {
			t.Errorf("beside one that's starting (called off: %t), with %d GB free: idle %q, at work %q", c.callingOff, c.free>>30, idle, busy)
		}
		a.engines.mu.Lock()
		one.status, one.starting, one.callingOff = "stopped", nil, false
		a.engines.mu.Unlock()
	}

	// Another computer's step doesn't stop the engine a chat here uses.
	a, free, known = engines(t, 40<<30, ""), 45<<30, true
	chat(t, a, context.Background(), "one", "echo hi")
	if ev, told := asLent(a, "two", "echo hi"); ev.Type != "done" || engineStatus(a, "one") != "ready" {
		t.Fatalf("a step for another computer: %+v (%s), one is %s", ev, told, engineStatus(a, "one"))
	}
	a.engines.Stop("two")

	// One at work is waited for, not cut off; a message that's stopped meanwhile starts nothing.
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan genEvent, 1)
	go func() {
		ev, _ := chat(t, a, ctx, "one", "slow please")
		first <- ev
	}()
	for end := time.Now().Add(20 * time.Second); !engineView(t, a, "one").Busy; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the first reply never began")
		}
	}
	const waits = "Waiting for Engine One to finish what it's writing, so Engine Two can start…"
	short, enough := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer enough()
	if ev, said := chat(t, a, short, "two", "echo hi"); ev.Type != "cancelled" || !slices.Contains(said, waits) || engineStatus(a, "two") != "stopped" || !engineView(t, a, "one").Busy {
		t.Fatalf("stopped while it waited: %+v, said %q, two is %s", ev, said, engineStatus(a, "two"))
	}
	time.AfterFunc(1200*time.Millisecond, cancel) // the first reply ends
	if ev, said := chat(t, a, context.Background(), "two", "echo hi"); ev.Type != "done" || !slices.Contains(said, waits) || !slices.Contains(said, stopped) || engineStatus(a, "one") != "stopped" {
		t.Fatalf("after the first reply: %+v, said %q, one is %s", ev, said, engineStatus(a, "one"))
	}
	if ev := <-first; ev.Type != "cancelled" {
		t.Fatalf("the first reply: %+v", ev)
	}

	// Its Start button does the same.
	a.engines.Stop("two")
	chat(t, a, context.Background(), "one", "echo hi")
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/engines/two/start", nil)
	req.Host = "127.0.0.1:7470"
	req.Header.Set("X-Chimera", "1")
	a.routes().ServeHTTP(w, req)
	waitEngine(t, a, "two", "ready")
	if s := engineStatus(a, "one"); s != "stopped" {
		t.Fatalf("after two's Start button one is %s", s)
	}
}

// So does a model in Ollama that's picked here: Ollama loads it whatever else is up, so an engine that a chat here
// left idle, holding up to half of a Mac's memory for its idle minutes, stops when the model has no room beside it.
func TestAnOllamaModelPickedHereGetsTheRoom(t *testing.T) {
	a, _, o := cardApp(t)
	mac := SysInfo{OS: "macOS", Chip: "Apple M4 Pro", RAMGB: 24, Cores: 12}
	on := func(sys SysInfo) { a.sysMu.Lock(); a.sys = sys; a.sysMu.Unlock() }
	free, known, was := int64(0), true, freeMemoryNow
	freeMemoryNow = func() (int64, bool) { return free, known }
	t.Cleanup(func() { freeMemoryNow = was })
	const words, stopped = "echo hi", "Stopping Engine One, which is idle, so qwen3:14b has room…"
	routes := map[string]func(emit func(genEvent)) genEvent{
		"its own chat": func(emit func(genEvent)) genEvent {
			return a.runLocalPrompt(context.Background(), submitReq{Model: "qwen3:14b", Messages: []ChatMessage{{Role: "user", Content: words}}, NoShift: true}, "", emit)
		},
		"with tools": func(emit func(genEvent)) genEvent {
			return a.engines.Run(context.Background(), "ollama:qwen3:14b", []ChatMessage{{Role: "user", Content: words}}, "off", emit)
		},
	}
	loaded := func(yes bool) {
		a.ollama.mu.Lock()
		defer a.ollama.mu.Unlock()
		for i := range a.ollama.state.Models {
			a.ollama.state.Models[i].Loaded = yes
		}
	}
	for _, c := range []struct {
		what   string
		sys    SysInfo
		free   int64
		known  bool
		loaded bool
		stops  bool
	}{
		{"no room beside it", mac, 10 << 30, true, false, true},
		{"room beside it", mac, 20 << 30, true, false, false},
		{"free memory can't be told", mac, 0, false, false, false},
		{"it's loaded already", mac, 10 << 30, true, true, false},
		{"a graphics card has its own rules", roomySys, 10 << 30, true, false, false},
	} {
		for route, ask := range routes {
			on(mac)
			if ev := a.engines.Run(context.Background(), "one", []ChatMessage{{Role: "user", Content: words}}, "off", func(genEvent) {}); ev.Type != "done" {
				t.Fatalf("%s: the engine's own chat: %+v", c.what, ev)
			}
			on(c.sys)
			free, known = c.free, c.known
			loaded(c.loaded)
			var mu sync.Mutex
			var said []string
			ev := ask(func(ev genEvent) {
				if ev.Type == "status" {
					mu.Lock()
					said = append(said, ev.Reason)
					mu.Unlock()
				}
			})
			want := map[bool]string{true: "stopped", false: "ready"}[c.stops]
			if got := engineStatus(a, "one"); ev.Type != "done" || got != want || slices.Contains(said, stopped) != c.stops {
				t.Errorf("%s, %s: %s %q; the engine is %s, want %s; said %q", c.what, route, ev.Type, ev.Error, got, want, said)
			}
		}
	}
	if last, _ := o.sent(); last["model"] != "qwen3:14b" {
		t.Fatalf("Ollama was asked %v", last["model"])
	}

	// One at work goes on, for another program too: no answer is cut off.
	on(mac)
	free, known = 10<<30, true
	loaded(false)
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`[{"is_processing":true}]`)) }))
	defer other.Close()
	a.engines.Run(context.Background(), "one", []ChatMessage{{Role: "user", Content: words}}, "off", func(genEvent) {})
	port := func(p int) int {
		a.engines.mu.Lock()
		defer a.engines.mu.Unlock()
		e := a.engines.engines["one"]
		was := e.spec.Port
		e.spec.Port = p
		return was
	}
	its := port(other.Listener.Addr().(*net.TCPAddr).Port)
	if ev := routes["its own chat"](func(genEvent) {}); ev.Type != "done" || engineStatus(a, "one") != "ready" {
		t.Errorf("beside one another program uses: %+v; it's %s", ev, engineStatus(a, "one"))
	}
	port(its)
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan genEvent, 1)
	go func() {
		first <- a.engines.Run(ctx, "one", []ChatMessage{{Role: "user", Content: "slow please"}}, "off", func(genEvent) {})
	}()
	for end := time.Now().Add(20 * time.Second); !engineView(t, a, "one").Busy; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the reply never began")
		}
	}
	if ev := routes["its own chat"](func(genEvent) {}); ev.Type != "done" || !engineView(t, a, "one").Busy {
		t.Errorf("beside one at work: %+v; it's %s", ev, engineStatus(a, "one"))
	}
	cancel()
	<-first
}
