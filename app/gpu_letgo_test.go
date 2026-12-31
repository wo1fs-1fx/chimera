package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeComfy is ComfyUI as far as its memory goes: what it holds of the card, what it's making, and what it
// was asked, in order. It lets go a moment after it's asked.
type fakeComfy struct {
	mu      sync.Mutex
	holds   int64 // what its PyTorch owns up to
	hides   int64 // what it has beside that
	others  int64 // what others have of the card
	tells   bool  // it says how much of the card is free
	running int
	job     string // the id of what's at work, when it says so
	asked   []string
	when    time.Time // when it was asked to let go
}

func newFakeComfy(t *testing.T, holds int64) *fakeComfy {
	t.Helper()
	c := &fakeComfy{holds: holds}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		defer c.mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		c.asked = append(c.asked, r.Method+" "+r.URL.Path+" "+string(b))
		switch r.URL.Path {
		case "/system_stats":
			card := map[string]any{"name": "cuda:0", "vram_total": 16 << 30, "torch_vram_total": c.holds}
			if c.tells {
				card["vram_free"] = int64(16<<30) - c.holds - c.hides - c.others
			}
			json.NewEncoder(w).Encode(map[string]any{"devices": []any{card}})
		case "/queue":
			var at any = make([]int, c.running)
			if c.job != "" {
				at = [][]any{{1, c.job}}
			}
			json.NewEncoder(w).Encode(map[string]any{"queue_running": at, "queue_pending": []int{}})
		case "/free":
			c.when = time.Now()
			time.AfterFunc(300*time.Millisecond, func() { c.mu.Lock(); c.holds, c.hides = min(c.holds, 40<<20), 0; c.mu.Unlock() })
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("COMFYUI_URL", srv.URL)
	return c
}

func (c *fakeComfy) freed() (n int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, a := range c.asked {
		if a == `POST /free {"unload_models": true, "free_memory": true}` {
			n++
		}
	}
	return n
}

// On a computer whose card has memory of its own, what ComfyUI holds of it since its last picture is let go
// before anything else starts there: an engine for a job, a model of Ollama's, a Head of another kind. Not
// while it makes something, not when it holds next to nothing, and not on a Mac.
func TestComfyUILetsGoOfTheCard(t *testing.T) {
	gb := func(n int64) int64 { return n << 30 }
	for _, c := range []struct {
		name    string
		sys     SysInfo
		holds   int64
		running int
		want    int
	}{
		{"it holds the card", roomySys, gb(12), 0, 1},
		{"it's making something", roomySys, gb(12), 1, 0},
		{"it holds next to nothing", roomySys, 200 << 20, 0, 0},
		{"a Mac", SysInfo{OS: "macOS", Arch: "arm64", RAMGB: 36}, gb(12), 0, 0},
	} {
		comfy := newFakeComfy(t, c.holds)
		comfy.running = c.running
		a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
		a.sysMu.Lock()
		a.sys = c.sys
		a.sysMu.Unlock()
		var said []string
		a.comfyLetGo(context.Background(), func(s string) { said = append(said, s) })
		if comfy.freed() != c.want || len(said) != c.want {
			t.Errorf("%s: asked to let go %d times, said %q", c.name, comfy.freed(), said)
		}
		comfy.mu.Lock()
		if c.want == 1 && comfy.holds > comfyHolds {
			t.Errorf("%s: it still holds %d when what needs the card starts", c.name, comfy.holds)
		}
		comfy.mu.Unlock()
	}
	// What its PyTorch doesn't count shows on the card: a picture that was called off had left 6.7 GB there, and FX4's model
	// didn't start for a quarter of an hour (the night to Dec 31 2026). What somebody else has there costs one question, and no
	// more than a moment.
	for _, c := range []struct {
		name          string
		hides, others int64
		want          int
	}{
		{"it hides seven gigabytes", gb(7), 200 << 20, 1},
		{"it hides seven beside somebody else's five", gb(7), gb(5), 1},
		{"it's all somebody else's", 0, gb(9), 1},
		{"the desktop alone", 0, gb(1), 0},
	} {
		comfy := newFakeComfy(t, 200<<20)
		comfy.hides, comfy.others, comfy.tells = c.hides, c.others, true
		a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
		a.sys = roomySys
		t0 := time.Now()
		a.comfyLetGo(context.Background(), nil)
		took := time.Since(t0)
		comfy.mu.Lock()
		left := comfy.hides
		comfy.mu.Unlock()
		if comfy.freed() != c.want || left != 0 || took > comfyShows+2*time.Second {
			t.Errorf("%s: asked to let go %d times, %d still there, after %v", c.name, comfy.freed(), left, took)
		}
	}
	// A job that was called off is waited for: it ends at its next step, and what needs the card begins right after it. One of
	// somebody else's isn't.
	for _, off := range []bool{true, false} {
		comfy := newFakeComfy(t, gb(12))
		comfy.job = "one"
		time.AfterFunc(500*time.Millisecond, func() { comfy.mu.Lock(); comfy.job = ""; comfy.mu.Unlock() })
		a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
		a.sys = roomySys
		if off {
			a.comfyWork.off = []string{"one"}
		}
		a.comfyLetGo(context.Background(), nil)
		if want := map[bool]int{true: 1}[off]; comfy.freed() != want {
			t.Errorf("a job called off %v: asked to let go %d times", off, comfy.freed())
		}
	}
	// Nothing there, or an address that isn't this computer's: nothing is asked, and nothing waits.
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.sys = roomySys
	for _, at := range []string{"http://127.0.0.1:1", "http://192.0.2.7:8188"} {
		t.Setenv("COMFYUI_URL", at)
		t0 := time.Now()
		a.comfyLetGo(context.Background(), nil)
		if time.Since(t0) > time.Second {
			t.Errorf("%s: waited %v", at, time.Since(t0))
		}
	}
	if t.Setenv("COMFYUI_URL", "http://192.0.2.7:8188"); comfyAt() != "" {
		t.Error("another computer's ComfyUI would be asked")
	}

	// A lent engine's start, and a step on a model Ollama hasn't loaded.
	comfy := newFakeComfy(t, gb(12))
	b, _, _ := lendingApp(t, func(s *EngineSpec) { s.Lend = true })
	if final, told := asLent(b, "fake", "hello there"); final.Type != "done" || comfy.freed() != 1 || !strings.Contains(told, "Having ComfyUI let go of the graphics card…") {
		t.Errorf("the engine: %+v, asked %d times, said %q", final, comfy.freed(), told)
	}
	b.engines.mu.Lock()
	ready := b.engines.engines["fake"].readyAt
	b.engines.mu.Unlock()
	if !comfy.when.Before(ready) {
		t.Errorf("it was asked at %v, after the engine was up at %v", comfy.when, ready)
	}
}

// Before a Head that makes pictures or 3D models starts, Ollama lets go of what nobody is using: always on a graphics card
// with memory of its own, else when there's little free. FX4's picture tool ran out of memory beside Hydra 1.0, which had
// been asked a moment before whether that tool should take the request.
func TestOllamaMakesRoomForAPictureTool(t *testing.T) {
	a, _, _ := cardApp(t)
	o := newKeepsOllama(t)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.ollama.check()
	installHead(t, a, "reads", "Reads", false)
	a.tools.mu.Lock()
	a.tools.plugins["reads"].Manifest.TaskKinds, a.tools.plugins["reads"].Manifest.Produces = []string{"summary"}, []string{"text/plain"}
	a.tools.mu.Unlock()
	free, was := int64(64<<30), freeMemoryNow
	freeMemoryNow = func() (int64, bool) { return free, true }
	t.Cleanup(func() { freeMemoryNow = was })
	a.node.mu.Lock()
	a.node.running["s0"] = &runningStep{ID: "s0", Model: "small:4b", ollama: true, cancel: func() {}} // at work for somebody
	a.node.mu.Unlock()
	mac := SysInfo{OS: "macOS", Chip: "Apple M3 Ultra", RAMGB: 96, Cores: 28}
	for _, c := range []struct {
		name, head string
		sys        SysInfo
		free       int64
		gone       string
	}{
		{"a card of its own", "paints", roomySys, 64 << 30, "hydra:1.0"},
		{"a tool that needs no card", "reads", roomySys, 64 << 30, ""},
		{"a Mac with room", "paints", mac, 64 << 30, ""},
		{"a Mac without", "paints", mac, 20 << 30, "hydra:1.0"},
	} {
		o.has("hydra:1.0", "small:4b")
		a.sysMu.Lock()
		a.sys = c.sys
		a.sysMu.Unlock()
		free = c.free
		a.runPlugin(context.Background(), "s1", c.head, []byte(`{}`), nil) // (there's nothing in its folder to run)
		if _, gone := o.said(); gone != c.gone {
			t.Errorf("%s: %q was let go, want %q", c.name, gone, c.gone)
		}
	}
}

// It waits for what was let go to be gone, not for what stays.
func TestAModelLetGoIsGoneBeforeTheToolStarts(t *testing.T) {
	a, _, _ := cardApp(t)
	var mu sync.Mutex
	var asked time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.21"}`))
		case "/api/generate":
			asked = time.Now()
			w.Write([]byte(`{"done":true}`))
		case "/api/ps":
			if asked.IsZero() || time.Since(asked) < 700*time.Millisecond { // its program takes a moment to end
				w.Write([]byte(`{"models":[{"name":"hydra:1.0","model":"hydra:1.0"}]}`))
				return
			}
			w.Write([]byte(`{"models":[]}`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)
	a.ollama = NewOllamaMonitor(a, srv.URL)
	a.ollama.check()
	t0 := time.Now()
	a.ollamaMakesRoom(context.Background(), headRoom)
	if took := time.Since(t0); took < 700*time.Millisecond || took > 2500*time.Millisecond {
		t.Errorf("it came back after %v", took)
	}
}

// How busy a computer's processor is with its own work counts too, by what its heartbeats say while none of
// the network's runs there, and goes on counting while a step does. A program that starts, or a step's own
// work, isn't it.
func TestAComputersBusyProcessorCounts(t *testing.T) {
	h := helperTestHub(t)
	d := lender("b", "Laptop", "Bob", midM)
	h.st.Devices["b"] = d
	d.Info.OS = "macOS"
	at := time.Now().Add(-5 * time.Minute)
	beats := func(cpu, n int) {
		for range n {
			d.load = &Load{GPU: 9, CPU: cpu, Others: 8}
			d.ownAt = d.ownAt.Add(-3 * time.Second) // as if 3 seconds had gone by
			h.ownWorkLocked(d)
		}
	}
	d.lastWork, d.ownAt = at, time.Time{}
	d.load = &Load{GPU: 9, CPU: 10, Others: 8}
	h.ownWorkLocked(d)
	if beats(95, 2); h.elsewhereLocked(d) != 0 {
		t.Errorf("a program starting: %d", h.elsewhereLocked(d))
	}
	if beats(75, 30); h.elsewhereLocked(d) < 70 || h.elsewhereLocked(d) > 75 {
		t.Errorf("another program at it for a while: %d, want about 75", h.elsewhereLocked(d))
	}
	// A step of the network's begins there: its own work still counts, and the step's doesn't add to it.
	h.steps = map[string]*hubStep{"s": {ID: "s", Assigned: "b", Status: "running"}}
	d.lastWork = time.Now()
	was := h.elsewhereLocked(d)
	beats(100, 30)
	if h.elsewhereLocked(d) != was {
		t.Errorf("while a step runs: %d, was %d", h.elsewhereLocked(d), was)
	}
	d.ownAt = time.Now().Add(-loadOwnKeeps - time.Second)
	if h.elsewhereLocked(d) != 0 {
		t.Error("what it did long ago still counts")
	}
	// Quiet again once the step is over.
	h.steps = map[string]*hubStep{}
	d.lastWork = at
	if beats(9, 30); h.elsewhereLocked(d) != 0 {
		t.Errorf("quiet: %d", h.elsewhereLocked(d))
	}
	// A computer working only for the network: nothing of it is its own's.
	d.lastWork, d.ownCPU, d.ownAt = time.Now(), 0, time.Time{}
	if beats(98, 10); h.elsewhereLocked(d) != 0 || !d.ownAt.Equal(time.Time{}.Add(-30*time.Second)) {
		t.Errorf("the network's work counted as its own: %d", h.elsewhereLocked(d))
	}
}

// A job that names neither a computer nor a model waits for a computer with a bigger model rather than go to
// one whose only model is small; where all are small, or the job names it, it goes there.
func TestASmallModelGetsNoJobWhileABiggerOneCould(t *testing.T) {
	small := ModelInfo{Name: "tiny:2b", ParamsB: 2.2, CtxMax: 262144, Caps: []string{"completion"}}
	for _, c := range []struct {
		size, beside float64
		small        bool
	}{{2.2, 35, true}, {9, 35, true}, {14, 35, false}, {8, 27, true}, {8, 14, false}, {4, 8, true}, {2.2, 2.2, false}, {0, 35, false}, {35, 35, false}} {
		if got := smallModel(ModelInfo{ParamsB: c.size}, c.beside); got != c.small {
			t.Errorf("%vB beside %vB is small: %v", c.size, c.beside, got)
		}
	}
	ts, b := newJobBench(t, pc("a", "FX1", j27), pc("b", "FX0", small))
	hold := make(chan struct{})
	b.gate["a"] = hold
	res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"one","task":"first"},{"name":"two","task":"second"},{"name":"three","task":"third","computer":"FX0"}]}`)
	if bad {
		t.Fatal(res)
	}
	waitFor(t, "the two that can start", func() bool { return len(b.targets()) == 2 })
	time.Sleep(100 * time.Millisecond)
	b.mu.Lock()
	for _, r := range b.got {
		if r.Target == "b" && r.Messages[1].Content != "third" {
			t.Errorf("%q went to the small model", r.Messages[1].Content)
		}
	}
	b.mu.Unlock()
	close(hold)
	if res, _, _ = toolCall(t, ts, "job_results", `{"wait_seconds":20,"wait_for":"all"}`); !strings.HasPrefix(res, "3 of 3 jobs are over.") || !strings.Contains(res, "two: done by m-a on FX1") {
		t.Fatal(res)
	}
	if words := rosterWords([]DeviceView{pc("b", "FX0", small), pc("a", "FX1", j27)}, nil); !strings.Contains(words, "small: for short, simple jobs that name it") || strings.Count(words, "small:") != 1 {
		t.Errorf("the list:\n%s", words)
	}
	// Only small ones there: they take it.
	ts, b = newJobBench(t, pc("b", "FX0", small))
	toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"one","task":"first"}]}`)
	if res, _, _ = toolCall(t, ts, "job_results", `{"wait_seconds":20}`); !strings.Contains(res, "one: done by m-b on FX0") {
		t.Fatal(res)
	}
	// A big model held out for writing far too slowly isn't put off on its computer's small one while another has a big one.
	slow := ModelInfo{Name: "qwen4", ParamsB: 35, CtxMax: 65536, TokS: 42, Caps: []string{"completion"}}
	two := pc("c", "FX2", slow, small)
	pace := NewJobPaceStore(t.TempDir())
	pace.markSlow(two, slow, 2)
	if m, _ := jobModelOn(two, pace); m.Name != "qwen4" {
		t.Errorf("in place of its slow 35B: %s", m.Name)
	}
}

// A Head that's stopped leaves nothing behind in the person's own ComfyUI: the job it had at work is told to stop, and the
// one that waited goes. What stood in the queue before stays, and so does what the person put there themselves meanwhile.
func TestAStoppedHeadLeavesNoJobInComfyUI(t *testing.T) {
	if findPython() == "" || !canSandbox() || runtime.GOOS == "windows" {
		t.Skip("needs Python and a sandbox")
	}
	type job struct {
		id    string
		extra map[string]any
	}
	var mu sync.Mutex
	queue := []job{{"before", map[string]any{"client_id": "x"}}}
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		if r.Method == "POST" && r.URL.Path != "/prompt" {
			asked = append(asked, r.URL.Path+" "+string(b))
		}
		switch r.URL.Path {
		case "/prompt":
			var in struct {
				ID    string         `json:"prompt_id"`
				Extra map[string]any `json:"extra_data"`
			}
			json.Unmarshal(b, &in)
			if strings.HasSuffix(in.ID, "first") && in.ID != "late-first" { // the one before is done as the Head's first one comes
				queue = nil
			}
			if in.Extra == nil {
				in.Extra = map[string]any{}
			}
			in.Extra["client_id"] = "head"
			queue = append(queue, job{in.ID, in.Extra})
			w.Write([]byte(`{}`))
		case "/queue":
			var in struct {
				Delete []string `json:"delete"`
			}
			json.Unmarshal(b, &in)
			queue = slices.DeleteFunc(queue, func(j job) bool { return slices.Contains(in.Delete, j.id) })
			var all [2][]any
			for i, j := range queue {
				n := min(i, 1)
				all[n] = append(all[n], []any{i, j.id, map[string]any{}, j.extra, []any{}})
			}
			json.NewEncoder(w).Encode(map[string]any{"queue_running": all[0], "queue_pending": all[1]})
		case "/interrupt": // it ends at its next step
			var in struct {
				ID string `json:"prompt_id"`
			}
			json.Unmarshal(b, &in)
			time.AfterFunc(400*time.Millisecond, func() {
				mu.Lock()
				queue = slices.DeleteFunc(queue, func(j job) bool { return j.id == in.ID })
				mu.Unlock()
			})
			w.Write([]byte(`{}`))
		case "/free":
			if len(queue) > 0 {
				t.Errorf("told to let go of its models with %v in its queue", queue)
			}
			w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	t.Setenv("COMFYUI_URL", srv.URL)
	dir := t.TempDir()
	writeStandInHead(t, dir, "models", `
import json, os, sys, time, urllib.request
if "--probe" in sys.argv:
    print(json.dumps({"have": True, "caps": [], "missing": []}))
    sys.exit(0)
def put(id, extra=None):
    urllib.request.build_opener(urllib.request.ProxyHandler({})).open(urllib.request.Request(os.environ["COMFYUI_URL"] + "/prompt", json.dumps({"prompt_id": id, "extra_data": extra}).encode()), timeout=10).read()
job = json.load(sys.stdin)["request"]
put(job + "-first")
put(job + "-second")
if job != "lone":
    put(job + "-theirs", {"extra_pnginfo": {"workflow": {"nodes": []}}})
sys.stderr.write(json.dumps({"event": "progress", "fraction": 0.5, "message": "at work"}) + "\n")
sys.stderr.flush()
if job != "short":
    time.sleep(60)
print(json.dumps({"ok": True, "summary": "made"}))
`)
	a := NewApp(dir, 0, 0, "http://127.0.0.1:1")
	a.tools.scan()
	p := a.tools.Plugin("models")
	if p == nil || !p.Probe.Have {
		t.Fatalf("the Head isn't there: %+v", p)
	}
	p.Manifest.Network, p.Manifest.Env = "localhost", []string{"COMFYUI_URL"}
	run := func(request string) pluginRunResult {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		return a.runPlugin(ctx, "s1", "models", []byte(`{"request": "`+request+`", "options": {}}`), func(s string, _ float64) {
			if s == "at work" && request != "short" {
				cancel()
			}
		})
	}
	if res := run("short"); res.Error != "" {
		t.Fatalf("the Head: %+v", res)
	}
	if mu.Lock(); asked != nil {
		t.Errorf("one that's done: %q", asked)
	}
	mu.Unlock()
	if res := run("long"); !res.Cancelled {
		t.Fatalf("not stopped: %+v", res)
	}
	mu.Lock()
	defer mu.Unlock()
	if slices.Sort(asked); strings.Join(asked, "\n") != `/interrupt {"prompt_id":"long-first"}`+"\n"+`/queue {"delete":["long-second"]}` {
		t.Errorf("ComfyUI was told %q", asked)
	}
	// With nobody else there ComfyUI lets go of the models it had for the Head, once its job has ended: the Head does that
	// itself as its last act, and this one never came to it. Else they keep the card from whatever starts there next.
	a.sysMu.Lock()
	a.sys = roomySys
	a.sysMu.Unlock()
	asked, queue = nil, nil
	mu.Unlock()
	res := run("lone")
	waitWithin(t, "its models are let go of", 5*time.Second, func() bool { mu.Lock(); defer mu.Unlock(); return len(asked) >= 3 })
	mu.Lock()
	if want := []string{`/interrupt {"prompt_id":"lone-first"}`, `/queue {"delete":["lone-second"]}`, `/free {"unload_models": true, "free_memory": true}`}; !res.Cancelled || len(asked) != 3 || asked[2] != want[2] || !slices.Contains(asked, want[0]) || !slices.Contains(asked, want[1]) {
		t.Errorf("with nobody else there: %+v, ComfyUI was told %q", res, asked)
	}
	// One of somebody else's is at work all the while: it isn't touched, and the Head's own only waited.
	asked, queue = nil, []job{{"before", map[string]any{"client_id": "x"}}}
	mu.Unlock()
	t0 := time.Now()
	res = run("late")
	if took := time.Since(t0); took > comfyWait {
		t.Errorf("it waited %v for somebody else's job", took)
	}
	mu.Lock()
	if !res.Cancelled || strings.Join(asked, "\n") != `/queue {"delete":["late-first","late-second"]}` && strings.Join(asked, "\n") != `/queue {"delete":["late-second","late-first"]}` {
		t.Errorf("beside another's job: %+v, ComfyUI was told %q", res, asked)
	}
}

// Two Heads are at the person's own ComfyUI, for two chats. Stop in one of them leaves the other one's picture alone.
func TestStopOnOnePictureLeavesAnothers(t *testing.T) {
	var mu sync.Mutex
	var queue, told []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		if r.Method == "POST" && r.URL.Path != "/prompt" {
			told = append(told, r.URL.Path+" "+string(b))
		}
		switch r.URL.Path {
		case "/prompt":
			queue = append(queue, string(b))
		case "/interrupt":
			queue = queue[1:]
		case "/queue":
			all := [2][]any{{}, {}}
			for i, id := range queue {
				all[min(i, 1)] = append(all[min(i, 1)], []any{i, id, map[string]any{}, map[string]any{"client_id": id}, []any{}})
			}
			json.NewEncoder(w).Encode(map[string]any{"queue_running": all[0], "queue_pending": all[1]})
			return
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	t.Setenv("COMFYUI_URL", srv.URL)
	dir := t.TempDir()
	writeStandInHead(t, dir, "models", `
import json, os, sys, time, urllib.request
if "--probe" in sys.argv:
    print(json.dumps({"have": True, "caps": [], "missing": []}))
    sys.exit(0)
job = json.load(sys.stdin)["request"]
urllib.request.build_opener(urllib.request.ProxyHandler({})).open(urllib.request.Request(os.environ["COMFYUI_URL"] + "/prompt", job.encode()), timeout=10).read()
sys.stderr.write(json.dumps({"event": "progress", "fraction": 0.5, "message": "at work"}) + "\n")
sys.stderr.flush()
time.sleep(60)
`)
	a := NewApp(dir, 0, 0, "http://127.0.0.1:1")
	a.tools.scan()
	p := a.tools.Plugin("models")
	if p == nil || !p.Probe.Have {
		t.Fatalf("the Head isn't there: %+v", p)
	}
	p.Manifest.Network, p.Manifest.Env, p.Manifest.GPU = "localhost", []string{"COMFYUI_URL"}, true
	draws := func(job string) (stop func()) {
		ctx, cancel := context.WithCancel(context.Background())
		at, over := make(chan bool, 9), make(chan bool)
		go func() {
			defer close(over)
			a.runPlugin(ctx, job, "models", []byte(`{"request": "`+job+`", "options": {}}`), func(s string, _ float64) {
				if s == "at work" {
					at <- true
				}
			})
		}()
		select {
		case <-at:
		case <-time.After(20 * time.Second):
			t.Fatal("it never began")
		}
		return func() { cancel(); <-over }
	}
	stopFox, stopOwl := draws("the-fox"), draws("the-owl")
	defer stopOwl()
	stopFox()
	mu.Lock()
	defer mu.Unlock()
	if s := strings.Join(told, "\n"); strings.Contains(s, "the-owl") {
		t.Errorf("only the fox was stopped, and ComfyUI was told:\n%s", s)
	}
}

// Whoever presses Stop on a picture isn't kept waiting for ComfyUI, whose step (a texture, a film's) may go on for a while.
func TestStopDoesntWaitForComfyUIsStep(t *testing.T) {
	job := "[]"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/prompt":
			job = `[[1, "one", {}, {"client_id": "head"}, []]]`
		case "/queue":
			w.Write([]byte(`{"queue_running": ` + job + `, "queue_pending": []}`))
			return
		}
		w.Write([]byte(`{}`)) // told to stop, it does so at the end of its step
	}))
	defer srv.Close()
	t.Setenv("COMFYUI_URL", srv.URL)
	dir := t.TempDir()
	writeStandInHead(t, dir, "models", `
import json, os, sys, time, urllib.request
if "--probe" in sys.argv:
    print(json.dumps({"have": True, "caps": [], "missing": []}))
    sys.exit(0)
urllib.request.build_opener(urllib.request.ProxyHandler({})).open(urllib.request.Request(os.environ["COMFYUI_URL"] + "/prompt", b"{}"), timeout=10).read()
sys.stderr.write(json.dumps({"event": "progress", "fraction": 0.5, "message": "at work"}) + "\n")
sys.stderr.flush()
time.sleep(60)
`)
	a := NewApp(dir, 0, 0, "http://127.0.0.1:1")
	a.tools.scan()
	p := a.tools.Plugin("models")
	if p == nil || !p.Probe.Have {
		t.Fatalf("the Head isn't there: %+v", p)
	}
	p.Manifest.Network, p.Manifest.Env = "localhost", []string{"COMFYUI_URL"}
	a.sysMu.Lock()
	a.sys = roomySys // a graphics card with memory of its own
	a.sysMu.Unlock()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var at time.Time
	a.runPlugin(ctx, "s1", "models", []byte(`{"request": "x", "options": {}}`), func(s string, _ float64) {
		if s == "at work" {
			at = time.Now()
			stop()
		}
	})
	if took := time.Since(at); at.IsZero() || took > 5*time.Second {
		t.Errorf("its reply is over %.1f s after Stop", took.Seconds())
	}
}
