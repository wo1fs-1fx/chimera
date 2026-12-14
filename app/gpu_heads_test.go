package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// installHead puts a Head in the app's list as a scan that found it able to run
// would, without running its probe. gpu says it needs the GPU.
func installHead(t *testing.T, a *App, id, name string, gpu bool) {
	t.Helper()
	a.tools.mu.Lock()
	defer a.tools.mu.Unlock()
	if a.tools.plugins == nil {
		a.tools.plugins = map[string]*installedPlugin{}
	}
	a.tools.plugins[id] = &installedPlugin{Dir: t.TempDir(), Probe: pluginProbe{Have: true},
		Manifest: PluginManifest{Format: 1, ID: id, Name: name, Version: "1", Summary: "makes " + id, TaskKinds: []string{"image-generation"},
			Produces: []string{"image/png"}, Entry: "run.py", Interpreter: "python3", TimeoutS: 60, GPU: gpu}}
}

// headIn is a Head as a profile tells the network about it: its entry and its tool.
func headIn(p DeviceProfile, id string) (PluginInfo, ToolInfo) {
	var pi PluginInfo
	var ti ToolInfo
	for _, x := range p.Plugins {
		if x.ID == id {
			pi = x
		}
	}
	for _, x := range p.Tools {
		if x.ID == "plugin:"+id {
			ti = x
		}
	}
	return pi, ti
}

// While an engine has the GPU, the Heads that need it aren't offered to the
// network, and the others still are; the hub sends their jobs to another
// computer. When it stops, they're offered again.
func TestGPUHeadsPauseWhileAnEngineHasTheGPU(t *testing.T) {
	a, _, _ := lendingApp(t, func(s *EngineSpec) { s.Lend = true })
	installHead(t, a, "paints", "Paints", true)
	installHead(t, a, "words", "Words", false)
	offered := func(when string, want bool) DeviceProfile {
		t.Helper()
		p := a.node.lentProfile()
		pi, ti := headIn(p, "paints")
		if pi.ID == "" || ti.ID == "" {
			t.Fatalf("%s: the GPU Head isn't in the profile: %+v", when, p.Plugins)
		}
		if pi.Have != want || ti.Have != want {
			t.Fatalf("%s: the GPU Head offered %v (tool %v), want %v: %+v %+v", when, pi.Have, ti.Have, want, pi, ti)
		}
		if !want && (pi.Note != "paused while Fake Flash has the GPU" || ti.Note != "Paused while Fake Flash has this computer's GPU") {
			t.Fatalf("%s: notes %q, %q", when, pi.Note, ti.Note)
		}
		if wi, wt := headIn(p, "words"); !wi.Have || !wt.Have {
			t.Fatalf("%s: a Head that doesn't need the GPU isn't offered: %+v %+v", when, wi, wt)
		}
		return p
	}
	if p := offered("before", true); !p.Plugins[0].GPU || p.Plugins[1].GPU {
		t.Fatalf("the network isn't told which Heads need the GPU: %+v", p.Plugins)
	}

	if err := a.engines.Start(context.Background(), "fake", nil); err != nil {
		t.Fatal(err)
	}
	p := offered("while it runs", false)
	if pi, _ := headIn(a.profile(), "paints"); !pi.Have {
		t.Fatal("the window's own list of Heads changed: only what the network sees pauses")
	}
	lend(a)
	if lv := a.buildState().Lending; !strings.Contains(lv.Note, "While Fake Flash runs it has the GPU, so your Ollama models and the Heads that need the GPU are paused") {
		t.Fatalf("the lending line: %+v", lv)
	}

	// The hub, hearing that, has the Head on the other computer only.
	h := helperTestHub(t)
	fx4, fx2 := lender("fx4", "FX4", "Ana", flashM), lender("fx2", "FX2", "Ana", gptossM)
	fx4.lendPlugins, fx2.lendPlugins = true, true
	fx4.profile = p
	fx2.profile = a.profile()
	asker := &hubDevice{ID: "a", Name: "Asker", Owner: "Bo", online: true, lastSeen: time.Now()}
	h.mu.Lock()
	h.st.Devices["fx4"], h.st.Devices["fx2"], h.st.Devices["a"] = fx4, fx2, asker
	all := h.pluginCandidatesLocked(asker, "paint a picture", "", true, pluginScope{})
	onFX4 := h.pluginCandidatesLocked(asker, "paint a picture", "", true, pluginScope{Target: "fx4"})
	h.mu.Unlock()
	devices := map[string]int{}
	for _, c := range all {
		devices[c.ID] = c.Devices
	}
	if devices["paints"] != 1 || devices["words"] != 2 {
		t.Fatalf("the hub has %v computers for each Head, want paints on FX2 only", devices)
	}
	for _, c := range onFX4 {
		if c.ID == "paints" {
			t.Fatalf("the hub would send the GPU Head to FX4 while its engine runs: %+v", c)
		}
	}

	a.engines.Stop("fake")
	offered("after it stopped", true)
	if lv := a.buildState().Lending; lv.Note != "" {
		t.Fatalf("a note left after it stopped: %+v", lv)
	}
}

// The heartbeat is how the hub hears it: the profile it carries has the GPU Head
// paused while the engine runs, and back when it stops.
func TestTheHeartbeatCarriesThePausedGPUHeads(t *testing.T) {
	a, _, _ := lendingApp(t, func(s *EngineSpec) { s.Lend = true })
	installHead(t, a, "paints", "Paints", true)
	var mu sync.Mutex
	var beats []heartbeatReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/heartbeat" {
			var hb heartbeatReq
			_ = json.NewDecoder(r.Body).Decode(&hb)
			mu.Lock()
			beats = append(beats, hb)
			mu.Unlock()
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token = srv.URL, "tok" })
	beat := func(when string, want bool) {
		t.Helper()
		a.node.heartbeat()
		mu.Lock()
		defer mu.Unlock()
		if len(beats) == 0 {
			t.Fatalf("%s: no heartbeat reached the hub", when)
		}
		pi, ti := headIn(beats[len(beats)-1].Profile, "paints")
		if pi.ID == "" || pi.Have != want || ti.Have != want {
			t.Fatalf("%s: the hub heard %+v (tool %+v), want it offered %v", when, pi, ti, want)
		}
	}
	beat("before", true)
	if err := a.engines.Start(context.Background(), "fake", nil); err != nil {
		t.Fatal(err)
	}
	beat("while it runs", false)
	a.engines.Stop("fake")
	beat("after it stopped", true)
}

// Without such Heads, the lending line says only what it said before.
func TestTheLendingLineMentionsGPUHeadsOnlyWhenThereAreSome(t *testing.T) {
	held := []EngineSpec{{ID: "fake", Name: "Fake Flash"}}
	if got := lendNote(held, held, true, false); got != "While Fake Flash runs it has the GPU, so your Ollama models are paused until it stops." {
		t.Fatalf("no GPU Heads: %q", got)
	}
	if got := lendNote(nil, held, true, true); got != "" {
		t.Fatalf("no engine running: %q", got)
	}
}

// An engine that starts waits for the Heads running here that need the GPU, and
// meanwhile has the GPU, so no more of them start. Once it runs they don't
// either; when it stops they do again.
func TestAnEngineStartWaitsForAGPUHead(t *testing.T) {
	a, _, _ := lendingApp(t, nil)
	a.updateConfig(func(c *Config) { c.DeviceName = "FX4" })
	spec, _ := a.engines.Spec("fake")
	done, why := a.useGPU("Paints")
	if why != "" {
		t.Fatal(why)
	}
	var mu sync.Mutex
	var said []string
	started := make(chan error, 1)
	go func() {
		started <- a.engines.Start(context.Background(), "fake", func(s string) { mu.Lock(); said = append(said, s); mu.Unlock() })
	}()
	time.Sleep(800 * time.Millisecond)
	if v := a.engines.Views()[0]; v.Status != "starting" || portBusy(spec.Port) {
		t.Fatalf("started while a Head had the GPU: %+v", v)
	}
	mu.Lock()
	first := strings.Join(said, " | ")
	mu.Unlock()
	if !strings.Contains(first, "Waiting for a Head (Paints) to finish: it has the GPU until then") {
		t.Fatalf("said %q", first)
	}
	if _, why := a.useGPU("Paints"); why != "FX4 is running Fake Flash, which has its GPU until it stops, so Paints can't run there now." {
		t.Fatalf("another GPU Head while the engine waits: %q", why)
	}
	if got := a.runningGPUHeads(); len(got) != 1 || got[0] != "Paints" {
		t.Fatalf("running %v", got)
	}
	done()
	done() // a second call changes nothing
	select {
	case err := <-started:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("it never started once the Head finished")
	}
	if v := a.engines.Views()[0]; v.Status != "ready" {
		t.Fatalf("after the Head: %+v", v)
	}
	if _, why := a.useGPU("Paints"); why == "" {
		t.Fatal("a GPU Head started while the engine runs")
	}
	a.engines.Stop("fake")
	done, why = a.useGPU("Paints")
	if why != "" {
		t.Fatalf("after it stopped: %q", why)
	}
	done()
	if got := a.runningGPUHeads(); len(got) != 0 {
		t.Fatalf("still running %v", got)
	}

	// With an Ollama step for the network as well, it says how many.
	a.node.mu.Lock()
	a.node.running["s1"] = &runningStep{ID: "s1", Model: "qwen3:14b", ollama: true, cancel: func() {}}
	a.node.mu.Unlock()
	done, _ = a.useGPU("Paints")
	mu.Lock()
	said = nil
	mu.Unlock()
	go func() {
		started <- a.engines.Start(context.Background(), "fake", func(s string) { mu.Lock(); said = append(said, s); mu.Unlock() })
	}()
	time.Sleep(600 * time.Millisecond)
	mu.Lock()
	first = strings.Join(said, " | ")
	mu.Unlock()
	if !strings.Contains(first, "Waiting for the 2 jobs this computer is running to finish: they have the GPU until then") {
		t.Fatalf("said %q", first)
	}
	done()
	a.node.mu.Lock()
	delete(a.node.running, "s1")
	a.node.mu.Unlock()
	if err := <-started; err != nil {
		t.Fatal(err)
	}
}

// A Head that needs the GPU doesn't run while an engine has it, wherever the job
// comes from: runPlugin says why, and that it's worth trying again.
func TestAGPUHeadDoesntRunWhileAnEngineHasTheGPU(t *testing.T) {
	a, _, _ := lendingApp(t, nil)
	a.updateConfig(func(c *Config) { c.DeviceName = "FX4" })
	installHead(t, a, "paints", "Paints", true)
	if err := a.engines.Start(context.Background(), "fake", nil); err != nil {
		t.Fatal(err)
	}
	res := a.runPlugin(context.Background(), "s1", "paints", []byte(`{}`), nil)
	if res.OK || !res.Retryable || res.Error != "FX4 is running Fake Flash, which has its GPU until it stops, so Paints can't run there now." {
		t.Fatalf("%+v", res)
	}
	if got := a.runningGPUHeads(); len(got) != 0 {
		t.Fatalf("still counted as running: %v", got)
	}
}

// A GPU Head's step for the network that arrives while an engine has the GPU
// (the hub sent it before it heard) goes straight back, for another computer,
// before its options are read or the Head starts.
func TestAGPUHeadStepGoesBackWhileAnEngineHasTheGPU(t *testing.T) {
	a, _, o := lendingApp(t, func(s *EngineSpec) { s.Lend = true })
	a.updateConfig(func(c *Config) { c.DeviceName = "FX4" })
	installHead(t, a, "paints", "Paints", true)
	a.tools.mu.Lock()
	a.tools.plugins["paints"].Manifest.Options = json.RawMessage(`{"type":"object","properties":{"seed":{"type":"integer","description":"a fixed seed"}}}`)
	a.tools.mu.Unlock()
	if err := a.engines.Start(context.Background(), "fake", nil); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var paths []string
	var fails []failReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		paths = append(paths, r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "/fail") {
			var f failReq
			_ = json.NewDecoder(r.Body).Decode(&f)
			fails = append(fails, f)
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c, err := NewHubClient(srv.URL, "tok")
	if err != nil {
		t.Fatal(err)
	}
	a.node.runStep(c, &Assignment{StepID: "st1", Kind: "run_plugin", Plugin: "paints", Input: json.RawMessage(`{"request":"a red fox"}`),
		Requester: "Bo", RequesterDevice: "FX2"})
	deadline := time.Now().Add(10 * time.Second)
	for {
		a.node.mu.Lock()
		_, on := a.node.running["st1"]
		a.node.mu.Unlock()
		if !on {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the step never finished")
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(fails) != 1 || !fails[0].Retryable || fails[0].Error != "FX4 is running Fake Flash, which has its GPU until it stops, so Paints can't run there now." {
		t.Fatalf("handed back %+v", fails)
	}
	if len(paths) != 1 || paths[0] != "/v1/steps/st1/fail" {
		t.Fatalf("the hub heard %v, want only the step handed back", paths)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.got) != 0 {
		t.Fatalf("a model was asked to read the options of a step that went back: %v", o.got)
	}
}

// For real: a GPU Head running in its sandbox (for 4 seconds) holds an engine back
// until it's done, and then the engine starts.
func TestARunningGPUHeadHoldsAnEngineBack(t *testing.T) {
	if findPython() == "" || !canSandbox() {
		t.Skip("runs a stand-in Head in the sandbox")
	}
	a, _, _ := lendingApp(t, nil)
	spec, _ := a.engines.Spec("fake")
	dir := filepath.Join(a.dataDir, "plugins", "slow-paints")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"chimera_plugin":1,"id":"slow-paints","name":"Slow Paints","version":"1","summary":"x","task_kinds":["image-generation"],` +
		`"produces":["text/plain"],"entry":"run.py","interpreter":"python3","gpu":true}`
	run := `import json, os, sys, time
if "--probe" in sys.argv:
    print(json.dumps({"have": True, "caps": [], "missing": []})); sys.exit(0)
json.load(sys.stdin)
time.sleep(4)
open(os.path.join(sys.argv[1], "p.txt"), "w").write("made")
print(json.dumps({"ok": True, "summary": "made", "files": [{"path": "p.txt"}]}))
`
	for f, b := range map[string]string{"plugin.json": manifest, "run.py": run} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a.tools.scan()
	if p := a.tools.Plugin("slow-paints"); p == nil || !p.Manifest.GPU || !p.Probe.Have {
		t.Fatalf("the Head: %+v", p)
	}
	ran := make(chan pluginRunResult, 1)
	go func() {
		ran <- a.runPlugin(context.Background(), "s1", "slow-paints", []byte(`{"request":"x","options":{}}`), nil)
	}()
	for deadline := time.Now().Add(5 * time.Second); len(a.runningGPUHeads()) == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the Head never started")
		}
	}
	started := make(chan error, 1)
	go func() { started <- a.engines.Start(context.Background(), "fake", nil) }()
	time.Sleep(1500 * time.Millisecond) // the stand-in engine is up in about a second once launched
	if v := a.engines.Views()[0]; v.Status != "starting" || portBusy(spec.Port) {
		t.Fatalf("launched while the Head runs: %+v", v)
	}
	if res := <-ran; !res.OK {
		t.Fatalf("the Head: %+v", res)
	}
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	if v := a.engines.Views()[0]; v.Status != "ready" {
		t.Fatalf("after the Head: %+v", v)
	}
}

// While a cable pair has a computer's memory it lends none of its Heads, whether a Head says it
// needs the GPU or not: the helper holding the pair's layers and the host running the pair (Dec
// 14 2026). An engine that isn't a pair pauses only the Heads that need the GPU, and with
// nothing running none is paused.
func TestAPairsComputersLendNoHeadsWhileItRuns(t *testing.T) {
	base := DeviceProfile{
		Plugins: []PluginInfo{{ID: "zimage", Have: true, GPU: true}, {ID: "own3d", Have: true}, {ID: "broken", Note: "its model isn't downloaded"}},
		Tools:   []ToolInfo{{ID: "plugin:zimage", Have: true}, {ID: "plugin:own3d", Have: true}, {ID: "plugin:broken"}},
	}
	with := func(holding string, held []EngineSpec) DeviceProfile {
		p := base
		p.Plugins, p.Tools = append([]PluginInfo(nil), base.Plugins...), append([]ToolInfo(nil), base.Tools...)
		pauseLentHeads(&p, holding, held)
		return p
	}
	check := func(p DeviceProfile, id string, have bool, note string) {
		t.Helper()
		pi, ti := headIn(p, id)
		if pi.Have != have || ti.Have != have || pi.Note != note {
			t.Fatalf("%s: %+v %+v, want have %v and %q", id, pi, ti, have, note)
		}
	}
	p := with("FX2", nil)
	check(p, "zimage", false, "paused while it holds FX2's layers")
	check(p, "own3d", false, "paused while it holds FX2's layers")
	check(p, "broken", false, "its model isn't downloaded")
	if _, ti := headIn(p, "own3d"); ti.Note != "Paused while it holds FX2's layers" {
		t.Fatalf("the tool's note: %q", ti.Note)
	}
	p = with("", []EngineSpec{{Name: "Fake Flash"}, {Name: "Qwen4 (FX2 + FX1)", Pair: &PairLink{Peer: "fx1"}}})
	check(p, "zimage", false, "paused while Qwen4 (FX2 + FX1) runs")
	check(p, "own3d", false, "paused while Qwen4 (FX2 + FX1) runs")
	p = with("", []EngineSpec{{Name: "Fake Flash"}})
	check(p, "zimage", false, "paused while Fake Flash has the GPU")
	check(p, "own3d", true, "")
	p = with("", nil)
	check(p, "zimage", true, "")
	check(p, "own3d", true, "")
}

// And what the network hears from a computer holding a pair's layers: its heartbeat's profile.
func TestAComputerHoldingAPairsLayersLendsNoHeads(t *testing.T) {
	a, _, _ := lendingApp(t, func(s *EngineSpec) { s.Lend = true })
	installHead(t, a, "own3d", "Own 3D", false)
	if pi, _ := headIn(a.node.lentProfile(), "own3d"); !pi.Have {
		t.Fatalf("before: %+v", pi)
	}
	exited := make(chan struct{})
	a.cable.mu.Lock()
	a.cable.layers = &layerServer{host: "fx2", hostName: "FX2", exited: exited}
	a.cable.mu.Unlock()
	if pi, _ := headIn(a.node.lentProfile(), "own3d"); pi.Have || pi.Note != "paused while it holds FX2's layers" {
		t.Fatalf("holding FX2's layers, the network hears %+v", pi)
	}
	close(exited) // the layer server ended: the Head is offered again
	if pi, _ := headIn(a.node.lentProfile(), "own3d"); !pi.Have {
		t.Fatalf("after: %+v", pi)
	}
}
