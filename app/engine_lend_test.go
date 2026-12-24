package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// FX4's Qwen3.8-Flash-Next on InferSSD, lent: 125B, 97.7 GB, 12.7 tokens a second
// through Chimera, about 15 seconds to start.
var flashM = ModelInfo{Name: "qwen3.8-flash-next", ParamsB: 125, ParamSize: "125B", SizeBytes: 97.7e9, Quant: "IQ4_XS",
	Caps: []string{"completion", "thinking"}, Context: 65536, CtxMax: 65536, Fits: "comfortable", TokS: 12.7, Engine: true, StartSecs: 15}

// A computer with room for the stand-in Ollama's models, so they're shared.
var roomySys = SysInfo{OS: "linux", RAMGB: 64, GPUs: []GPUInfo{{Name: "NVIDIA GeForce RTX 4090", VRAMGB: 24}}}

// The hub sends a lent engine the steps it suits: asked for by name, and "any good
// model" when it's the best fit, as for Ollama's models. It needs no Ollama, can't
// promise a JSON answer and holds only its own window.
func TestTheHubRoutesStepsToALentEngine(t *testing.T) {
	route := func(body string, edit func(fx4, fx2 *hubDevice)) (*hubStep, string) {
		t.Helper()
		h := helperTestHub(t)
		fx4 := lender("fx4", "FX4", "Ana", flashM, qwen359M)
		fx2 := lender("fx2", "FX2", "Ana", gptossM)
		if edit != nil {
			edit(fx4, fx2)
		}
		asker := &hubDevice{ID: "a", Name: "Asker", Owner: "Ana", online: true, lastSeen: time.Now()}
		h.st.Devices["fx4"], h.st.Devices["fx2"], h.st.Devices["a"] = fx4, fx2, asker
		for _, id := range []string{"fx4", "fx2"} {
			h.waiters[id] = &waiter{deviceID: id, ch: make(chan *hubStep, 1)}
		}
		st, rr := submitStep(t, h, asker, body)
		if rr.Code != 200 {
			return nil, rr.Body.String()
		}
		return st, ""
	}
	const hi = `{"role":"user","content":"hi"}`
	for _, c := range []struct {
		what, body       string
		edit             func(fx4, fx2 *hubDevice)
		device, model    string
		refused, notWant string
	}{
		{what: "best available", body: `{"messages":[` + hi + `]}`, device: "fx4", model: flashM.Name},
		{what: "asked for by name", body: `{"model":"qwen3.8-flash-next","messages":[` + hi + `]}`, device: "fx4", model: flashM.Name},
		{what: "the largest", body: `{"prefer":"largest","messages":[` + hi + `]}`, device: "fx4", model: flashM.Name},
		{what: "the fastest", body: `{"prefer":"fastest","messages":[` + hi + `]}`, notWant: flashM.Name},
		{what: "a JSON answer", body: `{"prefer":"largest","format":"json","messages":[` + hi + `]}`, device: "fx2", model: gptossM.Name},
		{what: "a JSON answer from it by name", body: `{"model":"qwen3.8-flash-next","format":"json","messages":[` + hi + `]}`, refused: "No device is lending qwen3.8-flash-next"},
		{what: "more than its window", body: `{"model":"qwen3.8-flash-next","need_ctx":100000,"messages":[` + hi + `]}`, refused: "has room for this much text"},
		{what: "more than its window, there by name", body: `{"model":"qwen3.8-flash-next","target":"fx4","need_ctx":100000,"messages":[` + hi + `]}`,
			refused: "FX4 doesn't lend qwen3.8-flash-next with enough room for this much text."},
		{what: "one that isn't lent there any more", body: `{"model":"qwen3.8-flash-next","target":"fx2","need_ctx":3000,"messages":[` + hi + `]}`,
			refused: "FX2 doesn't lend qwen3.8-flash-next."},
		{what: "its computer's Ollama not ready", body: `{"model":"qwen3.8-flash-next","messages":[` + hi + `]}`,
			edit: func(fx4, _ *hubDevice) { fx4.ollamaOK = false }, device: "fx4", model: flashM.Name},
		{what: "best available, its Ollama not ready", body: `{"prefer":"fastest","messages":[` + hi + `]}`,
			edit: func(fx4, _ *hubDevice) { fx4.ollamaOK = false }, device: "fx2", model: gptossM.Name},
		{what: "an Ollama model there, its Ollama not ready", body: `{"model":"qwen3.5:9b","target":"fx4","messages":[` + hi + `]}`,
			edit: func(fx4, _ *hubDevice) { fx4.ollamaOK = false }, refused: "FX4's Ollama isn't running."},
		{what: "a computer with neither", body: `{"prefer":"fastest","messages":[` + hi + `]}`,
			edit: func(fx4, fx2 *hubDevice) {
				fx4.models = []ModelInfo{qwen359M}
				fx4.ollamaOK, fx2.ollamaOK = false, false
			},
			refused: "No device is lending a model"},
	} {
		st, refused := route(c.body, c.edit)
		switch {
		case c.refused != "":
			if !strings.Contains(refused, c.refused) {
				t.Errorf("%s: want it refused with %q, got %q (%+v)", c.what, c.refused, refused, st)
			}
		case st == nil:
			t.Errorf("%s: refused: %s", c.what, refused)
		case c.notWant != "" && st.RunModel == c.notWant:
			t.Errorf("%s: went to %s", c.what, st.RunModel)
		case c.device != "" && (st.Assigned != c.device || st.RunModel != c.model):
			t.Errorf("%s: went to %s %s, want %s %s", c.what, st.Assigned, st.RunModel, c.device, c.model)
		}
	}

	// It's weighed by the time its server takes to start, not by its size.
	if got, want := eta(flashM), 15+500/12.7; got != want {
		t.Errorf("eta %v, want %v", got, want)
	}
	unknown := flashM
	unknown.StartSecs = 0
	if got, want := eta(unknown), 97.7/2.5+500/12.7; got != want {
		t.Errorf("eta with no start timed %v, want %v", got, want)
	}
	running := flashM
	running.Loaded = true
	if got, want := eta(running), 500/12.7; got != want {
		t.Errorf("eta while it runs %v, want %v", got, want)
	}
	if workerLoad(flashM) != 15 {
		t.Errorf("a worker step waits %v for it to start", workerLoad(flashM))
	}
}

// fakeSplitModel makes a model in parts, as InferSSD's are, as sparse files of these
// sizes, and returns the first part's path.
func fakeSplitModel(t *testing.T, sizes ...int64) string {
	t.Helper()
	dir := t.TempDir()
	var first string
	for i, n := range sizes {
		p := filepath.Join(dir, "Flash-Next-IQ4_XS-0000"+string(rune('1'+i))+"-of-0000"+string(rune('0'+len(sizes)))+".gguf")
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(n); err != nil {
			t.Fatal(err)
		}
		f.Close()
		if i == 0 {
			first = p
		}
	}
	return first
}

// lendingApp is an app with the stand-in Ollama and one engine, "fake", which edit
// can lend.
func lendingApp(t *testing.T, edit func(*EngineSpec)) (*App, string, *thinkOllama) {
	t.Helper()
	o := newThinkOllama(t)
	a, logPath := engineApp(t, edit)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = roomySys
	a.sysMu.Unlock()
	a.ollama.check()
	return a, logPath, o
}

func names(models []ModelInfo) []string {
	var out []string
	for _, m := range models {
		out = append(out, m.Name)
	}
	return out
}

// The engine is offered with Ollama's models, as one more model with what the
// network weighs it by. While any engine runs it has the GPU: then only that
// engine is offered, if it's lent, and none of Ollama's models.
func TestALentEngineIsOfferedLikeAModel(t *testing.T) {
	model := fakeSplitModel(t, 39_662_884_992, 18_419_167_360)
	a, _, _ := lendingApp(t, func(s *EngineSpec) {
		s.Lend, s.ParamsB, s.ModelPaths = true, 125, []string{model}
	})
	a.perf.Record("engine:fake", ChatStats{EvalCount: 127, EvalDuration: 10e9})
	a.perf.RecordLoad("engine:fake", 15.2)

	lent := a.node.lentModels()
	if got := names(lent); !slices.Contains(got, "qwen3:14b") || !slices.Contains(got, "fake") {
		t.Fatalf("offered %v, want Ollama's models and the engine", got)
	}
	e := lent[slices.IndexFunc(lent, func(m ModelInfo) bool { return m.Name == "fake" })]
	want := ModelInfo{Name: "fake", SizeBytes: 39_662_884_992 + 18_419_167_360, ParamSize: "125B", ParamsB: 125, Quant: "IQ4_XS",
		Caps: []string{"completion", "thinking"}, Context: 32768, CtxMax: 32768, Fits: "comfortable", TokS: 12.7, Engine: true, StartSecs: 15.2,
		ThinkLevels: []string{"off", "low", "medium", "high", "max"}, ThinkDefault: "high"} // its levels, since Dec 21 (engine_tools_jobs.go)
	if b, w := mustJSON(e), mustJSON(want); b != w {
		t.Fatalf("the engine as the network sees it:\n%s\nwant\n%s", b, w)
	}
	if id, ok := a.engines.LentID("FAKE"); !ok || id != "fake" {
		t.Fatalf("LentID: %q %v", id, ok)
	}
	if !a.node.offersOllama("qwen3:14b") {
		t.Fatal("an Ollama model isn't offered while no engine runs")
	}

	// While it runs: the engine alone, running, and the window says why.
	if err := a.engines.Start(context.Background(), "fake", nil); err != nil {
		t.Fatal(err)
	}
	lent = a.node.lentModels()
	if len(lent) != 1 || lent[0].Name != "fake" || !lent[0].Loaded {
		t.Fatalf("while it runs, offered %v (%+v)", names(lent), lent)
	}
	if a.node.offersOllama("qwen3:14b") {
		t.Fatal("an Ollama model is still offered while the engine has the GPU")
	}
	lend(a)
	lv := a.buildState().Lending
	if lv.State != "connected" || lv.Shared != 1 || !strings.Contains(lv.Note, "While Fake Flash runs it has the GPU, so your Ollama models are paused") {
		t.Fatalf("the lending line while it runs: %+v", lv)
	}

	// Stopped, everything is offered again.
	a.engines.Stop("fake")
	if got := names(a.node.lentModels()); !slices.Contains(got, "qwen3:14b") || !slices.Contains(got, "fake") {
		t.Fatalf("after it stopped, offered %v", got)
	}
	if lv := a.buildState().Lending; lv.Note != "" {
		t.Fatalf("a note left after it stopped: %+v", lv)
	}
}

// An engine that isn't lent is never offered, but while it runs it has the GPU
// all the same: lending pauses, saying why. Without params_b its size is guessed
// from its files, as for an Ollama model that doesn't say.
func TestAnEngineThatIsntLentStillPausesOllamasModels(t *testing.T) {
	a, _, _ := lendingApp(t, nil)
	if got := names(a.node.lentModels()); slices.Contains(got, "fake") || len(got) == 0 {
		t.Fatalf("offered %v: Ollama's models and no engine", got)
	}
	if _, ok := a.engines.LentID("fake"); ok {
		t.Fatal("an engine that isn't lent has a network name")
	}
	if err := a.engines.Start(context.Background(), "fake", nil); err != nil {
		t.Fatal(err)
	}
	if got := a.node.lentModels(); len(got) != 0 {
		t.Fatalf("offered %v while an engine has the GPU", names(got))
	}
	if why := a.node.nothingToLend(); !strings.Contains(why, "Fake Flash is running on this computer and has its GPU") {
		t.Fatalf("paused because %q", why)
	}

	b, _, _ := lendingApp(t, func(s *EngineSpec) { s.Lend, s.ModelPaths = true, []string{fakeSplitModel(t, 60e9)} })
	if lent := b.node.lentModels(); !hasModel(lent, "fake") {
		t.Fatalf("offered %v", names(lent))
	}
	for _, m := range b.node.lentModels() {
		if m.Name == "fake" && (m.ParamsB != 100 || m.ParamSize != "") {
			t.Fatalf("a guessed size: %+v", m)
		}
	}

	// Its model on a drive that's unplugged: it couldn't start, so it isn't offered.
	c, _, _ := lendingApp(t, func(s *EngineSpec) { s.Lend, s.ModelPaths = true, []string{"/Volumes/NoSuchDrive/model.gguf"} })
	if lent := c.node.lentModels(); hasModel(lent, "fake") || len(lent) == 0 {
		t.Fatalf("offered %v with the engine's model missing", names(lent))
	}
}

// A step for the network that runs on Ollama has the GPU: an engine starting
// waits for it, and meanwhile counts as having the GPU, so no more come.
func TestAnEngineStartWaitsForTheNetworksOllamaSteps(t *testing.T) {
	a, _, _ := lendingApp(t, func(s *EngineSpec) { s.Lend = true })
	spec, _ := a.engines.Spec("fake")
	step := func(id string) {
		a.node.mu.Lock()
		a.node.running[id] = &runningStep{ID: id, Model: "qwen3:14b", ollama: true, cancel: func() {}}
		a.node.mu.Unlock()
	}
	finish := func(id string) {
		a.node.mu.Lock()
		delete(a.node.running, id)
		a.node.mu.Unlock()
	}
	step("s1")
	var mu sync.Mutex
	var said []string
	done := make(chan error, 1)
	go func() {
		done <- a.engines.Start(context.Background(), "fake", func(s string) { mu.Lock(); said = append(said, s); mu.Unlock() })
	}()
	time.Sleep(800 * time.Millisecond)
	if v := a.engines.Views()[0]; v.Status != "starting" || portBusy(spec.Port) {
		t.Fatalf("started while a step had the GPU: %+v", v)
	}
	mu.Lock()
	first := strings.Join(said, " | ")
	mu.Unlock()
	if !strings.Contains(first, "Waiting for the step this computer is running for the network to finish") {
		t.Fatalf("said %q", first)
	}
	if got := names(a.node.lentModels()); len(got) != 1 || got[0] != "fake" {
		t.Fatalf("while it waits, offered %v", got)
	}
	finish("s1")
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("it never started once the step finished")
	}
	if v := a.engines.Views()[0]; v.Status != "ready" {
		t.Fatalf("after the step: %+v", v)
	}

	// Stopped while it waits, it never starts, and nothing is wrong with it.
	a.engines.Stop("fake")
	step("s2")
	ctx, cancel := context.WithCancel(context.Background())
	go func() { done <- a.engines.Start(ctx, "fake", nil) }()
	time.Sleep(400 * time.Millisecond)
	cancel()
	if err := <-done; !errors.Is(err, errGaveUpWaiting) {
		t.Fatalf("stopped while waiting: %v", err)
	}
	if v := a.engines.Views()[0]; v.Status != "stopped" || v.Error != "" || portBusy(spec.Port) {
		t.Fatalf("after giving up: %+v", v)
	}
}

// A Mac's GPU shares the computer's memory (separateGPU is false there): a running
// engine doesn't take Ollama's models off the network, and its start doesn't wait
// for the network's steps on Ollama, as before engines could be lent. Only a
// computer with a graphics card of its own pauses them (the tests above, on roomySys).
func TestAMacLendsOllamasModelsBesideARunningEngine(t *testing.T) {
	a, _, _ := lendingApp(t, func(s *EngineSpec) { s.Lend = true })
	setSys := func(s SysInfo) {
		a.sysMu.Lock()
		a.sys = s
		a.sysMu.Unlock()
	}
	setSys(SysInfo{OS: "macOS", Chip: "Apple M3 Ultra", RAMGB: 96, Cores: 28})
	lend(a)
	before := names(a.node.lentModels())
	if !slices.Contains(before, "qwen3:14b") || !slices.Contains(before, "fake") {
		t.Fatalf("offered %v, want Ollama's models and the engine", before)
	}

	// A step for the network runs on Ollama here as the engine starts: it starts all the same.
	a.node.mu.Lock()
	a.node.running["s1"] = &runningStep{ID: "s1", Model: "qwen3:14b", ollama: true, cancel: func() {}}
	a.node.mu.Unlock()
	t.Cleanup(func() {
		a.node.mu.Lock()
		delete(a.node.running, "s1")
		a.node.mu.Unlock()
	})
	done := make(chan error, 1)
	go func() { done <- a.engines.Start(context.Background(), "fake", nil) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("on a Mac its start waited for the network's step on Ollama")
	}
	defer a.engines.Stop("fake")

	// Running: everything is still offered, and nothing says it has the GPU.
	if got := names(a.node.lentModels()); !slices.Equal(got, before) {
		t.Fatalf("while it runs on a Mac, offered %v; before, %v", got, before)
	}
	if !a.node.offersOllama("qwen3:14b") {
		t.Fatal("an Ollama model isn't offered beside the running engine")
	}
	if why := a.node.nothingToLend(); strings.Contains(why, "GPU") {
		t.Fatalf("the pause's words on a Mac: %q", why)
	}
	if lv := a.buildState().Lending; lv.State != "connected" || lv.Note != "" {
		t.Fatalf("the lending line on a Mac: %+v", lv)
	}
	if v := a.engines.Views()[0]; v.Status != "ready" || v.HoldsGPU {
		t.Fatalf("the engine on a Mac: %+v", v)
	}

	// The same computer with a graphics card of its own: the running engine has it.
	setSys(roomySys)
	if got := names(a.node.lentModels()); len(got) != 1 || got[0] != "fake" {
		t.Fatalf("with a card of its own, offered %v", got)
	}
	if v := a.engines.Views()[0]; !v.HoldsGPU {
		t.Fatalf("the engine on a card of its own: %+v", v)
	}
	if lv := a.buildState().Lending; !strings.Contains(lv.Note, "While Fake Flash runs it has the GPU") {
		t.Fatalf("the lending line with a card of its own: %+v", lv)
	}
}

// Heads that need the GPU (gpu_heads.go) take turns with an engine only where Ollama's
// models do: on a Mac they run, and are offered, beside a running engine, and an
// engine's start doesn't wait for one; with a graphics card of its own they pause.
func TestAMacRunsGPUHeadsBesideARunningEngine(t *testing.T) {
	a, _, _ := lendingApp(t, func(s *EngineSpec) { s.Lend = true })
	setSys := func(s SysInfo) {
		a.sysMu.Lock()
		a.sys = s
		a.sysMu.Unlock()
	}
	setSys(SysInfo{OS: "macOS", Chip: "Apple M3 Ultra", RAMGB: 96, Cores: 28})
	a.updateConfig(func(c *Config) { c.DeviceName = "FX3" })
	installHead(t, a, "paints", "Paints", true)
	lend(a)

	// A Head that needs the GPU runs here as the engine starts: it starts all the same.
	head, why := a.useGPU("Paints")
	if why != "" {
		t.Fatal(why)
	}
	defer head()
	done := make(chan error, 1)
	go func() { done <- a.engines.Start(context.Background(), "fake", nil) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("on a Mac its start waited for a Head that needs the GPU")
	}
	defer a.engines.Stop("fake")

	// Running: the Head is still offered and still runs here.
	if pi, ti := headIn(a.node.lentProfile(), "paints"); !pi.Have || !ti.Have || pi.Note != "" || strings.Contains(ti.Note, "aused") {
		t.Fatalf("on a Mac beside the running engine, the network hears %+v %+v", pi, ti)
	}
	if why := a.gpuTaken("Paints"); why != "" {
		t.Fatalf("on a Mac a GPU Head is turned away: %q", why)
	}
	second, why := a.useGPU("Paints")
	if why != "" {
		t.Fatalf("on a Mac a second GPU Head beside the engine: %q", why)
	}
	second()
	if lv := a.buildState().Lending; lv.State != "connected" || lv.Note != "" {
		t.Fatalf("the lending line on a Mac: %+v", lv)
	}

	// The same computer with a graphics card of its own: they pause.
	setSys(roomySys)
	if pi, _ := headIn(a.node.lentProfile(), "paints"); pi.Have || pi.Note != "paused while Fake Flash has the GPU" {
		t.Fatalf("with a card of its own, the network hears %+v", pi)
	}
	if why := a.gpuTaken("Paints"); why != "FX3 is running Fake Flash, which has its GPU until it stops, so Paints can't run there now." {
		t.Fatalf("with a card of its own: %q", why)
	}
	if lv := a.buildState().Lending; !strings.Contains(lv.Note, "your Ollama models and the Heads that need the GPU are paused") {
		t.Fatalf("the lending line with a card of its own: %+v", lv)
	}
}

// How a lent engine answers a step: the asker's Thinking choice where the engine
// has that level (else its own default), the longest reply and the sampling; no
// note of Chimera's and no tools; and not a step that wants a JSON answer.
func TestALentEngineAnswersAsTheAskerChose(t *testing.T) {
	a, _, _ := lendingApp(t, func(s *EngineSpec) {
		s.Lend, s.Thinking, s.DefaultThinking = true, []string{"off", "low", "medium", "xhigh"}, "xhigh"
	})
	run, why := a.node.engineRunFor("fake", &Assignment{Think: "off", Options: map[string]any{"num_predict": 2048.0, "temperature": 0, "num_ctx": 8192.0}})
	if why != "" || run.Thinking != "off" || run.MaxTokens != 2048 || run.Sampling["temperature"] != 0.0 || len(run.Sampling) != 1 ||
		!run.NoTools || run.Note == nil || *run.Note != "" || !run.Lent {
		t.Fatalf("%q %+v", why, run)
	}
	if run, _ := a.node.engineRunFor("fake", &Assignment{Think: "high"}); run.Thinking != "" {
		t.Fatalf("a level it doesn't have: %q, want its default", run.Thinking)
	}
	if _, why := a.node.engineRunFor("fake", &Assignment{Format: json.RawMessage(`"json"`)}); !strings.Contains(why, "format") {
		t.Fatalf("a JSON answer: %q", why)
	}
	// A long task's step that names no Thinking goes with the engine's least; one that names a
	// level keeps it, and a chat naming none (Thinking "on" is sent as none) keeps its default.
	if run, _ := a.node.engineRunFor("fake", &Assignment{TaskWork: true}); run.Thinking != "off" {
		t.Fatalf("a long task's step: %q, want off", run.Thinking)
	}
	if run, _ := a.node.engineRunFor("fake", &Assignment{TaskWork: true, Think: "low"}); run.Thinking != "low" {
		t.Fatalf("a long task's step naming low: %q", run.Thinking)
	}
	if run, _ := a.node.engineRunFor("fake", &Assignment{}); run.Thinking != "" {
		t.Fatalf("a chat naming none: %q, want its default", run.Thinking)
	}
	// And the hub tells a worker which steps are a long task's.
	h := helperTestHub(t)
	d := &hubDevice{ID: "d1", Name: "FX2"}
	if as := h.assignmentFor(&hubStep{ID: "s1", Kind: "chat", RunModel: "m", TaskWork: true}, d); !as.TaskWork {
		t.Fatal("a long task's step reached its worker without task_work")
	}
	if as := h.assignmentFor(&hubStep{ID: "s2", Kind: "chat", RunModel: "m"}, d); as.TaskWork {
		t.Fatal("a chat reached its worker as a long task's step")
	}
}

// For real: one computer's chat, through a real hub, answered by another's lent
// engine, which starts for it.
func TestAnotherComputersChatRunsOnALentEngine(t *testing.T) {
	hub := helperTestHub(t)
	hubSrv := httptest.NewServer(hub.routes())
	defer hubSrv.Close()
	me := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	me.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceName, c.Owner, c.ReplyMax = hubSrv.URL, "tok-a", "Studio", "Sam", 2048
	})
	lendApp, logPath, _ := lendingApp(t, func(s *EngineSpec) { s.Lend, s.ParamsB = true, 125 })
	lendApp.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-w", "FX4", "Ana" })
	hub.mu.Lock()
	hub.st.Devices["a"] = &hubDevice{ID: "a", Name: "Studio", Owner: "Sam", Token: "tok-a", online: true, lastSeen: time.Now()}
	hub.st.Devices["w"] = &hubDevice{ID: "w", Name: "FX4", Owner: "Ana", Token: "tok-w", lastSeen: time.Now()}
	hub.tokens["tok-a"], hub.tokens["tok-w"] = "a", "w"
	hub.mu.Unlock()
	go lendApp.node.membershipLoop()
	t.Cleanup(func() { lendApp.quitOnce.Do(func() { close(lendApp.quit) }) })
	if err := lendApp.node.Connect(); err != nil {
		t.Fatal(err)
	}
	defer lendApp.node.Disconnect("now")
	offered := func() []ModelInfo {
		hub.mu.Lock()
		defer hub.mu.Unlock()
		d := hub.st.Devices["w"]
		if !d.lending { // it says so in a heartbeat of its own
			return nil
		}
		return append([]ModelInfo(nil), d.models...)
	}
	waitOffered := func(what string, ok func([]ModelInfo) bool) {
		t.Helper()
		for end := time.Now().Add(15 * time.Second); !ok(offered()); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("the hub never saw %s: %v", what, names(offered()))
			}
		}
	}
	waitOffered("the engine with Ollama's models", func(ms []ModelInfo) bool {
		return hasModel(ms, "qwen3:14b") && slices.ContainsFunc(ms, func(m ModelInfo) bool { return m.Name == "fake" && m.Engine && !m.Loaded })
	})

	gen, err := me.gens.Start(chatReq{Message: "hello there", Model: "fake", Target: "w", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	_, ch := gen.Subscribe()
	var said []string
	for end := time.After(60 * time.Second); ch != nil; {
		select {
		case ev, ok := <-ch:
			if ev.Type == "status" {
				said = append(said, ev.Reason)
			}
			if !ok || ev.Type == "done" || ev.Type == "error" || ev.Type == "cancelled" {
				ch = nil
			}
		case <-end:
			t.Fatalf("the reply never finished: told %q", said)
		}
	}
	waitSaved(t, me, gen)
	s, _ := me.sessions.Get(gen.sessionID)
	m := s.Messages[len(s.Messages)-1]
	if m.Status != "" || m.Content != "Hello there." || m.Device != "FX4" || m.Model != "fake" {
		t.Fatalf("the reply: %+v", m)
	}
	all := strings.Join(said, " | ")
	if !strings.Contains(all, "Starting Fake Flash…") || strings.Contains(all, " from ") {
		t.Fatalf("what the asker was told: %q", all)
	}
	req := lastRequest(t, logPath)
	if _, tools := req["tools"]; tools || req["max_tokens"] != 2048.0 || strings.Contains(mustJSON(req["messages"]), "You are Fake Flash") {
		t.Fatalf("the engine was asked %v", req)
	}
	if kw, _ := req["chat_template_kwargs"].(map[string]any); kw == nil || kw["enable_thinking"] != false {
		t.Fatalf("Thinking off didn't reach it: %v", req)
	}

	// Left idle, it keeps nothing back: the hub hears of everything there, the engine loaded, since
	// it would stop for the next step (engine_giveway.go). Used by a chat there, it's the only one;
	// stopped, Ollama's are back.
	waitOffered("everything, with the engine loaded", func(ms []ModelInfo) bool {
		return hasModel(ms, "qwen3:14b") && slices.ContainsFunc(ms, func(m ModelInfo) bool { return m.Name == "fake" && m.Loaded })
	})
	if ev := lendApp.engines.Run(context.Background(), "fake", []ChatMessage{{Role: "user", Content: "hi"}}, "off", func(genEvent) {}); ev.Type != "done" {
		t.Fatalf("a chat there: %+v", ev)
	}
	waitOffered("the engine alone, in use there", func(ms []ModelInfo) bool { return len(ms) == 1 && ms[0].Name == "fake" && ms[0].Loaded })
	lendApp.engines.Stop("fake")
	waitOffered("Ollama's models again", func(ms []ModelInfo) bool { return hasModel(ms, "qwen3:14b") && hasModel(ms, "fake") })
}

// A lent engine that fails hands the step back: the hub tries it elsewhere and
// not on this computer again.
func TestALentEngineThatFailsHandsTheStepBack(t *testing.T) {
	hub := helperTestHub(t)
	hubSrv := httptest.NewServer(hub.routes())
	defer hubSrv.Close()
	lendApp, _, _ := lendingApp(t, func(s *EngineSpec) { s.Lend, s.Command = true, []string{"/nonexistent/engine-server", "{port}"} })
	lendApp.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-w", "FX4", "Ana" })
	asker := &hubDevice{ID: "a", Name: "Studio", Owner: "Sam", Token: "tok-a", online: true, lastSeen: time.Now()}
	hub.mu.Lock()
	hub.st.Devices["a"] = asker
	hub.st.Devices["w"] = &hubDevice{ID: "w", Name: "FX4", Owner: "Ana", Token: "tok-w", lastSeen: time.Now()}
	hub.tokens["tok-w"] = "w"
	hub.mu.Unlock()
	go lendApp.node.membershipLoop()
	t.Cleanup(func() { lendApp.quitOnce.Do(func() { close(lendApp.quit) }) })
	if err := lendApp.node.Connect(); err != nil {
		t.Fatal(err)
	}
	defer lendApp.node.Disconnect("now")
	for end := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		hub.mu.Lock()
		d := hub.st.Devices["w"]
		ok := d.lending && hasModel(d.models, "fake") // it says so in a heartbeat of its own
		hub.mu.Unlock()
		if ok {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the hub never saw the engine")
		}
	}
	st, rr := submitStep(t, hub, asker, `{"model":"fake","messages":[{"role":"user","content":"hi"}]}`)
	if rr.Code != 200 || st == nil {
		t.Fatalf("submit: %d %s", rr.Code, rr.Body)
	}
	for end := time.Now().Add(15 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		hub.mu.Lock()
		back, status, attempts := st.Exclude["w"], st.Status, st.Attempts
		hub.mu.Unlock()
		if back {
			if status != "queued" || attempts != 1 {
				t.Fatalf("handed back as %s after %d tries", status, attempts)
			}
			break
		}
		if time.Now().After(end) {
			t.Fatalf("the step was never handed back: %s", status)
		}
	}
	if v := lendApp.engines.Views()[0]; v.Status != "error" || !strings.Contains(v.Error, "can't find /nonexistent/engine-server") {
		t.Fatalf("the engine: %+v", v)
	}
}

// While an engine has the GPU, a model Ollama can't load proves nothing: the run
// check waits until it stops.
func TestTheRunCheckWaitsWhileAnEngineHasTheGPU(t *testing.T) {
	fastRunChecks(t)
	o := newRunCheckOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	lend(a)
	if err := a.engines.Start(context.Background(), "fake", nil); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		a.ollama.check()
		time.Sleep(5 * time.Millisecond)
	}
	if tries := o.tries(); len(tries) != 0 || !a.ollama.CanRun() {
		t.Fatalf("Ollama was made to load %v while the engine had the GPU", tries)
	}
	a.engines.Stop("fake")
	pollUntil(t, a, "the run check, once the engine stopped", func() bool { return len(o.tries()) > 0 })
}

// With an Ollama that can't run models, a computer that lends an engine still
// lends that, and says it's all it lends.
func TestALentEngineIsStillLentWhenOllamaCantRunModels(t *testing.T) {
	fastRunChecks(t)
	o := newRunCheckOllama(t)
	a, _ := engineApp(t, func(s *EngineSpec) { s.Lend = true })
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = roomySys
	a.sysMu.Unlock()
	lend(a)
	pollUntil(t, a, "the run check fails", func() bool { return a.ollama.State().Error != "" })
	lv := a.buildState().Lending
	if lv.State != "connected" || lv.Shared != 1 || !strings.Contains(lv.Note, "Ollama isn't ready, so only Fake Flash is lent") {
		t.Fatalf("the lending line: %+v", lv)
	}
}

func TestQuantAndSizeOfAnEnginesModel(t *testing.T) {
	for name, want := range map[string]string{"Qwen3.8-Flash-Next-IQ4_XS-00001-of-00003.gguf": "IQ4_XS", "llama-3.1-8b-instruct-q4_k_m.gguf": "Q4_K_M",
		"DeepSeek-V4.1-Flash-UD-IQ3_XXS.gguf": "IQ3_XXS", "model-BF16.gguf": "BF16", "Qwen3.8-Flash-Next.gguf": "", "q8_0.gguf": "Q8_0"} {
		if got := quantInName(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	first := fakeSplitModel(t, 1000, 2000, 3000)
	if got := modelFilesSize(first); got != 6000 {
		t.Errorf("a model in 3 parts: %d bytes", got)
	}
	if got := modelFilesSize(filepath.Join(t.TempDir(), "gone.gguf")); got != 0 {
		t.Errorf("a model that isn't there: %d bytes", got)
	}
}
