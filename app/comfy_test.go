package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// comfyApp is an app whose computer has Chimera's own ComfyUI: a stand-in for it (testdata/fake_comfyui_main.py) on
// this computer's Python, started as the real one is, in the real sandbox. told is what the stand-in is told to do.
func comfyApp(t *testing.T, told map[string]any) *comfyRig {
	t.Helper()
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs a stand-in ComfyUI in macOS's sandbox")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CHIMERA_COMFYUI_DIR", "")
	t.Setenv("COMFYUI_URL", "http://127.0.0.1:1") // none of the person's own
	free := freeMemoryNow
	freeMemoryNow = func() (int64, bool) { return 64 << 30, true }
	t.Cleanup(func() { freeMemoryNow = free })
	r := &comfyRig{dir: filepath.Join(home, "chimera-tools", "comfyui"), starts: filepath.Join(home, "starts")}
	if told == nil {
		told = map[string]any{}
	}
	told["starts"] = r.starts
	fakeComfyInstall(t, r.dir, told)
	r.a = NewApp(filepath.Join(home, "data with a space"), 0, 0, "http://127.0.0.1:1")
	t.Cleanup(r.a.comfy.Stop)
	return r
}

type comfyRig struct {
	a      *App
	dir    string
	starts string
}

// fakeComfyInstall puts the stand-in where an install puts ComfyUI.
func fakeComfyInstall(t *testing.T, dir string, told map[string]any) {
	t.Helper()
	main, err := os.ReadFile(filepath.Join("testdata", "fake_comfyui_main.py"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(told)
	for name, data := range map[string][]byte{"ComfyUI/main.py": main, "ComfyUI/standin.json": b,
		"ComfyUI/custom_nodes/" + comfyNode + "/__init__.py": []byte("# made up\n"), "venv/.chimera-packages": []byte(comfyLockSum() + "\n")} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(dir, "venv", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(resolved(findPython()), filepath.Join(bin, "python")); err != nil {
		t.Fatal(err)
	}
}

// started are the pids and ports of the stand-in's starts so far.
func (r *comfyRig) started(t *testing.T) (pids, ports []string) {
	t.Helper()
	b, _ := os.ReadFile(r.starts)
	for _, l := range strings.Fields(strings.TrimSpace(string(b))) {
		if len(pids) == len(ports) {
			pids = append(pids, l)
		} else {
			ports = append(ports, l)
		}
	}
	return pids, ports
}

func pidThere(pid string) bool { return exec.Command("/bin/ps", "-p", pid).Run() == nil }

// gone waits for a program to be gone.
func pidGone(t *testing.T, pid string, within time.Duration) {
	t.Helper()
	for end := time.Now().Add(within); pidThere(pid); time.Sleep(30 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("ComfyUI (pid %s) is still there after %s", pid, within)
		}
	}
}

// comfyHead installs a Head that works through ComfyUI with the client Chimera's own Heads have. Its words are the job:
// {"seconds": 1, "stuck": true}.
func (r *comfyRig) comfyHead(t *testing.T, id string) {
	t.Helper()
	client, err := os.ReadFile(filepath.Join("..", "heads", "trellis-3d", "comfy.py"))
	if err != nil {
		t.Skip("no heads/ here")
	}
	dir := filepath.Join(r.a.dataDir, "plugins", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"comfy.py": string(client),
		"plugin.json": `{"chimera_plugin": 1, "id": "` + id + `", "name": "` + id + `", "version": "1.0.0", "summary": "makes things in ComfyUI",
			"accepts": ["image/png"], "optional_input": true, "produces": ["model/gltf-binary"], "entry": "run.py", "interpreter": "python3",
			"network": "local-ports", "local_ports": [8188], "gpu": true, "env": ["COMFYUI_URL"], "timeout_s": 60}`,
		"run.py": `
import json, os, sys
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import comfy
if "--probe" in sys.argv:
    print(json.dumps({"have": True, "comfyui": bool(comfy.own())}))
    sys.exit(0)
job = json.loads(json.load(sys.stdin)["request"])
sys.stderr.write(json.dumps({"event": "progress", "fraction": 0.1, "message": "at work"}) + "\n")
sys.stderr.flush()
try:
    comfy.run({"job": {"class_type": "TestJob", "inputs": job}}, "The job", 60)
except comfy.Gone as e:
    print(json.dumps({"ok": False, "error": str(e) + ".", "retryable": True}))
    sys.exit(3)
except Exception as e:
    print(json.dumps({"ok": False, "error": str(e)}))
    sys.exit(1)
comfy.upload(b"a picture", "picture.png")
print(json.dumps({"ok": True, "summary": json.dumps({"client": comfy.CLIENT, "own": comfy.own(), "seen": comfy.get_json("/seen")})}))
`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r.a.tools.scan()
	if p := r.a.tools.Plugin(id); p == nil || !p.Probe.Have || !p.Probe.ComfyUI {
		t.Fatalf("the Head isn't ready for Chimera's ComfyUI: %+v", p)
	}
}

type comfySaw struct {
	Client, Own string
	Seen        struct {
		Asked [][]json.RawMessage
		Argv  []string
		Env   map[string]string
		Pid   int
		Files []string
	}
}

// ask runs the Head once with a job. told gets what it says on the way.
func (r *comfyRig) ask(ctx context.Context, id, job string, told func(string)) pluginRunResult {
	in, _ := json.Marshal(map[string]any{"request": job, "options": map[string]any{}})
	return r.a.runPlugin(ctx, "step", id, in, func(s string, _ float64) {
		if told != nil {
			told(s)
		}
	})
}

func (r *comfyRig) mustAsk(t *testing.T, id, job string) comfySaw {
	t.Helper()
	res := r.ask(context.Background(), id, job, nil)
	var s comfySaw
	if !res.OK || json.Unmarshal([]byte(res.Summary), &s) != nil {
		t.Fatalf("the Head said %+v", res)
	}
	return s
}

// A Head that works through ComfyUI gets Chimera's own started for its run: with no window or browser, no internet, no
// other custom nodes, and nothing of the person's. The next run is on the same one; it ends after a while with nothing
// to do, and leaves nothing behind.
func TestAHeadGetsChimerasOwnComfyUI(t *testing.T) {
	defer func(d time.Duration) { comfyIdle = d }(comfyIdle)
	comfyIdle = 1200 * time.Millisecond
	r := comfyApp(t, nil)
	t.Setenv("CHIMERA_TEST_SECRET", "the person's own")
	r.comfyHead(t, "models")
	if pids, _ := r.started(t); len(pids) > 0 {
		t.Fatalf("asking whether a Head can run started ComfyUI (%v)", pids)
	}
	var said []string
	in, _ := json.Marshal(map[string]any{"request": `{"seconds": 0}`})
	res := r.a.runPlugin(context.Background(), "step", "models", in, func(s string, _ float64) { said = append(said, s) })
	var s comfySaw
	if !res.OK || json.Unmarshal([]byte(res.Summary), &s) != nil {
		t.Fatalf("the Head said %+v", res)
	}
	if !slices.ContainsFunc(said, func(s string) bool { return strings.HasPrefix(s, "Starting ComfyUI") }) && len(said) == 0 {
		t.Errorf("nothing was said while it started: %v", said)
	}
	pids, ports := r.started(t)
	if len(pids) != 1 || s.Own != r.dir || !strings.HasPrefix(s.Client, "chimera-") {
		t.Fatalf("starts %v, the Head was told %q and %q", pids, s.Own, s.Client)
	}
	argv := strings.Join(s.Seen.Argv, " ")
	work := filepath.Join(r.a.dataDir, "comfyui", "run")
	for _, want := range []string{"--listen 127.0.0.1 --port " + ports[0], "--disable-auto-launch", "--offline", "--disable-all-custom-nodes --whitelist-custom-nodes chimera_mps_fixes",
		"--models-directory " + filepath.Join(r.dir, "models"), "--output-directory " + filepath.Join(work, "output"), "--user-directory " + filepath.Join(work, "user")} {
		if !strings.Contains(argv, want) {
			t.Errorf("started without %q: %s", want, argv)
		}
	}
	if s.Seen.Env["CHIMERA_TEST_SECRET"] != "" || s.Seen.Env["HOME"] != filepath.Join(work, "home") || s.Seen.Env["HF_HUB_OFFLINE"] != "1" {
		t.Errorf("its environment: %v", s.Seen.Env)
	}
	if !slices.Contains(s.Seen.Files, "input/picture.png") {
		t.Errorf("the picture isn't where it reads them: %v", s.Seen.Files)
	}

	// Again, at once: the same one, let go of its memory and what the first run left.
	for range 40 {
		if s2 := r.mustAsk(t, "models", `{"seconds": 0}`); s2.Seen.Pid != s.Seen.Pid {
			t.Fatalf("the second run is on another ComfyUI (%d, then %d)", s.Seen.Pid, s2.Seen.Pid)
		} else {
			s = s2
		}
		if slices.ContainsFunc(s.Seen.Asked, func(a []json.RawMessage) bool {
			return string(a[0]) == `"/free"` && strings.Contains(string(a[1]), `"unload_models": true`)
		}) {
			break
		}
	}
	freed := 0
	for _, a := range s.Seen.Asked {
		if string(a[0]) == `"/free"` {
			freed++
		}
	}
	if freed == 0 {
		t.Errorf("it kept its models after a run: %s", s.Seen.Asked)
	}
	if left, _ := os.ReadDir(filepath.Join(work, "input")); len(left) > 0 {
		t.Errorf("a run's pictures stayed: %v", left)
	}

	// With nothing to do it ends.
	pidGone(t, pids[0], 10*time.Second)
	if pids, _ := r.started(t); len(pids) != 1 {
		t.Errorf("it was started %d times", len(pids))
	}
	for end := time.Now().Add(3 * time.Second); r.a.comfy.port() != 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("Chimera still thinks it's up")
		}
	}
	b, _ := os.ReadFile(filepath.Join(r.a.dataDir, "comfyui", "comfyui.log"))
	if !strings.Contains(string(b), "a stand-in for ComfyUI") {
		t.Errorf("its log: %q", b)
	}
	// And the next run starts it again, the log before kept.
	r.mustAsk(t, "models", `{"seconds": 0}`)
	if pids, _ := r.started(t); len(pids) != 2 {
		t.Errorf("after it ended: %v", pids)
	}
	if b, err := os.ReadFile(filepath.Join(r.a.dataDir, "comfyui", "comfyui-before.log")); err != nil || len(b) == 0 {
		t.Errorf("the log before: %v", err)
	}
}

// Two Heads at once are on one ComfyUI, and it stays up until both are done. Stopping one of them takes its job out,
// at work or waiting, and leaves the other's.
func TestTwoHeadsShareOneComfyUI(t *testing.T) {
	r := comfyApp(t, nil)
	r.comfyHead(t, "models")
	r.comfyHead(t, "scenes")
	type end struct {
		id  string
		res pluginRunResult
	}
	ends := make(chan end, 3)
	first := make(chan bool, 1)
	go func() {
		ends <- end{"models", r.ask(context.Background(), "models", `{"seconds": 2.5}`, func(s string) {
			if s == "at work" {
				first <- true
			}
		})}
	}()
	<-first
	ctx, stop := context.WithCancel(context.Background())
	second := make(chan bool, 1)
	go func() {
		ends <- end{"scenes", r.ask(ctx, "scenes", `{"seconds": 30}`, func(s string) {
			if s == "at work" {
				second <- true
			}
		})}
	}()
	<-second
	if n := r.a.comfy.working(); n != 2 {
		t.Errorf("%d Heads at work on it, want 2", n)
	}
	if items := (workView{Items: r.a.inTheWay()}).words(); !slices.Contains(items, "a 3D model is being made") {
		t.Errorf("what's under way: %v", items)
	}
	time.Sleep(300 * time.Millisecond) // its job is in the queue behind the first one's
	stop()
	e := <-ends
	if e.id != "scenes" || !e.res.Cancelled {
		t.Fatalf("the stopped one: %+v", e)
	}
	c := r.a.comfy
	c.mu.Lock()
	run := c.run
	c.mu.Unlock()
	var q struct {
		Running []json.RawMessage `json:"queue_running"`
		Pending []json.RawMessage `json:"queue_pending"`
	}
	if err := run.ask(context.Background(), "GET", "/queue", nil, &q); err != nil || len(q.Running) != 1 || len(q.Pending) != 0 {
		t.Errorf("after one was stopped its queue has %d and %d (%v), want the other's alone", len(q.Running), len(q.Pending), err)
	}
	if e := <-ends; e.id != "models" || !e.res.OK {
		t.Fatalf("the other one: %+v", e)
	}
	if pids, _ := r.started(t); len(pids) != 1 || !pidThere(pids[0]) {
		t.Errorf("one ComfyUI, still up: %v", pids)
	}
	if n := r.a.comfy.working(); n != 0 {
		t.Errorf("%d Heads at work on it after both ended", n)
	}
	if items := (workView{Items: r.a.inTheWay()}).words(); slices.Contains(items, "a 3D model is being made") {
		t.Errorf("still under way: %v", items)
	}
}

// Stopping a Head stops its job in ComfyUI. One that won't look up from a long step isn't waited for: with nobody else
// on it, ComfyUI ends, and the next run gets a new one.
func TestAStoppedHeadsJobEnds(t *testing.T) {
	defer func(d time.Duration) { comfyClearWait = d }(comfyClearWait)
	comfyClearWait = time.Second
	r := comfyApp(t, nil)
	r.comfyHead(t, "models")
	stopped := func(job string) time.Duration {
		t.Helper()
		ctx, stop := context.WithCancel(context.Background())
		defer stop()
		var at time.Time
		res := r.ask(ctx, "models", job, func(s string) {
			if s == "at work" {
				time.AfterFunc(400*time.Millisecond, func() { at = time.Now(); stop() })
			}
		})
		if !res.Cancelled {
			t.Fatalf("%+v", res)
		}
		return time.Since(at)
	}
	if took := stopped(`{"seconds": 30}`); took > 3*time.Second {
		t.Errorf("stopping took %s", took)
	}
	pids, _ := r.started(t)
	if len(pids) != 1 || !pidThere(pids[0]) {
		t.Fatalf("after a stop it can take a new job: %v", pids)
	}
	r.mustAsk(t, "models", `{"seconds": 0}`) // at once, not after the stopped one's 30 seconds
	if pids, _ := r.started(t); len(pids) != 1 {
		t.Errorf("a stop it heard made it start again: %v", pids)
	}
	if took := stopped(`{"seconds": 30, "stuck": true}`); took > 5*time.Second {
		t.Errorf("stopping one that won't look up took %s", took)
	}
	pidGone(t, pids[0], 3*time.Second)
	r.mustAsk(t, "models", `{"seconds": 0}`)
	if pids, _ := r.started(t); len(pids) != 2 {
		t.Errorf("after it had to end: %v", pids)
	}

	// Stopped while ComfyUI is still starting: that start ends too.
	r.a.comfy.LetGo(nil)
	told := fmt.Sprintf(`{"starts": %q, "slow": 20}`, r.starts)
	os.WriteFile(filepath.Join(r.dir, "ComfyUI", "standin.json"), []byte(told), 0o644)
	ctx, stop := context.WithCancel(context.Background())
	time.AfterFunc(1500*time.Millisecond, stop)
	begun := time.Now()
	if res := r.ask(ctx, "models", `{"seconds": 0}`, nil); !res.Cancelled || time.Since(begun) > 6*time.Second {
		t.Errorf("stopped as it started: %+v after %s", res, time.Since(begun))
	}
	pids, _ = r.started(t)
	pidGone(t, pids[len(pids)-1], 5*time.Second)
}

// A ComfyUI that ends under a Head says how, in the Head's error, and the job can be tried again: the next run starts a
// new one. One that can't have its port tries another, and one that can't start says why.
func TestAComfyUIThatEndsSaysWhy(t *testing.T) {
	r := comfyApp(t, nil)
	r.comfyHead(t, "models")
	res := r.ask(context.Background(), "models", `{"seconds": 0.3, "die": "RuntimeError: MPS backend out of memory (made up)"}`, nil)
	if res.OK || !res.Retryable || !strings.Contains(res.Error, "ComfyUI stopped in the middle of the job") || !strings.Contains(res.Error, "MPS backend out of memory (made up)") || strings.Contains(res.Error, "\x1b") {
		t.Errorf("it said: %+v", res)
	}
	if r.a.comfy.working() != 0 || r.a.comfy.port() != 0 {
		t.Error("Chimera still thinks it's up")
	}
	r.mustAsk(t, "models", `{"seconds": 0}`)
	if pids, _ := r.started(t); len(pids) != 2 {
		t.Errorf("the next run: %v", pids)
	}
	// An error in the job itself is the Head's to tell, and ComfyUI stays.
	res = r.ask(context.Background(), "models", `{"fail": "coords can't be empty"}`, nil)
	if res.OK || res.Retryable || !strings.Contains(res.Error, "coords can't be empty") || strings.Contains(res.Error, "ended by itself") {
		t.Errorf("a job that failed: %+v", res)
	}
	r.a.comfy.LetGo(nil)

	tell := func(times int, words string) {
		b, _ := json.Marshal(map[string]any{"starts": r.starts, "refuse": map[string]any{"times": times, "words": words}})
		os.Remove(r.starts)
		if err := os.WriteFile(filepath.Join(r.dir, "ComfyUI", "standin.json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tell(1, "OSError: [Errno 48] error while attempting to bind on address ('127.0.0.1', 21): address already in use")
	r.mustAsk(t, "models", `{"seconds": 0}`)
	if _, ports := r.started(t); len(ports) != 2 {
		t.Errorf("a port it couldn't have: %v", ports)
	}
	r.a.comfy.LetGo(nil)
	tell(9, "ModuleNotFoundError: No module named 'torch'")
	res = r.ask(context.Background(), "models", `{"seconds": 0}`, nil)
	if res.OK || !res.Retryable || !strings.Contains(res.Error, "couldn't start ComfyUI") || !strings.Contains(res.Error, "No module named 'torch'") {
		t.Errorf("one that can't start: %+v", res)
	}
	if pids, _ := r.started(t); len(pids) != 1 {
		t.Errorf("one that can't start was started %d times", len(pids))
	}
	if n := r.a.comfy.working(); n != 0 {
		t.Errorf("%d Heads at work on one that never started", n)
	}
}

// Up with nothing to do, it gives its memory to what needs it: an engine or a cable pair's layers starting (LetGo), and
// work that wants more than is free. Work that has room leaves it, and so does a Head that's about to use it. Nothing
// stops it in the middle of a job.
func TestAnIdleComfyUIGivesWay(t *testing.T) {
	r := comfyApp(t, nil)
	r.comfyHead(t, "models")
	installHead(t, r.a, "paints", "Paints", true)
	up := func() bool { return r.a.comfy.port() != 0 }
	fresh := func() { // with plenty of memory: it stays up after a run
		t.Helper()
		was := freeMemoryNow
		freeMemoryNow = func() (int64, bool) { return 64 << 30, true }
		r.mustAsk(t, "models", `{"seconds": 0}`)
		freeMemoryNow = was
		if !up() {
			t.Fatal("it isn't up")
		}
	}
	mac := r.a.sysInfo()
	setSys := func(s SysInfo) { r.a.sysMu.Lock(); r.a.sys = s; r.a.sysMu.Unlock() }
	setSys(SysInfo{OS: "darwin", RAMGB: 96, GPUs: []GPUInfo{{Name: "Apple M3 Ultra"}}})
	defer setSys(mac)
	ctx := context.Background()
	fresh()
	r.a.comfy.GiveWay(ctx, 20<<30, nil) // 64 GB are free
	if !up() {
		t.Error("it ended for work that had room")
	}
	freeMemoryNow = func() (int64, bool) { return 10 << 30, true }
	r.a.comfy.GiveWay(ctx, 0, nil) // work that needs none: a model that's loaded already
	r.a.engines.GiveWay(keepComfy(ctx, r.a.tools.Plugin("models")), headRoom, nil)
	if !up() {
		t.Error("it ended for the Head that was about to use it")
	}
	said := ""
	r.a.engines.GiveWay(keepComfy(ctx, r.a.tools.Plugin("paints")), headRoom, func(s string) { said = s })
	if up() || !strings.Contains(said, "ComfyUI") {
		t.Errorf("it's still up beside a Head that needs its memory (said %q)", said)
	}
	pids, _ := r.started(t)
	pidGone(t, pids[len(pids)-1], 3*time.Second)

	fresh()
	if ok, _ := r.a.roomToLoad(8 << 30); up() || ok { // a quarter more and 4 GB, it wants
		t.Errorf("it's still up beside a model that needs its memory (room: %v)", ok)
	}
	freeMemoryNow = func() (int64, bool) { return 64 << 30, true }
	setSys(roomySys) // a graphics card of its own holds one thing at a time
	fresh()
	r.a.comfy.GiveWay(ctx, 1<<30, nil)
	if up() {
		t.Error("it kept a graphics card another model needs")
	}

	// An engine that starts takes what memory there is, so it goes first there. (This one's server ends at once.)
	setSys(SysInfo{OS: "darwin", RAMGB: 96, GPUs: []GPUInfo{{Name: "Apple M3 Ultra"}}})
	b, _ := json.Marshal([]EngineSpec{{ID: "fake", Name: "Fake Flash", Port: freePort(t), Context: 32768, MaxTokens: 8192, Command: []string{"/usr/bin/false"}, StartSeconds: 5}})
	os.WriteFile(filepath.Join(r.a.dataDir, "engines.json"), b, 0o644)
	fresh()
	said = ""
	if err := r.a.engines.Start(ctx, "fake", func(s string) { said += s }); err == nil || up() || !strings.Contains(said, "Stopping ComfyUI, which is idle") {
		t.Errorf("an engine started beside it (%v, said %q)", err, said)
	}
	// And a chat's model in Ollama that has to be loaded, where there isn't room for both.
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version": "0.40.21"}`))
		case "/api/tags":
			w.Write([]byte(`{"models": [{"name": "big:32b", "model": "big:32b", "size": 20000000000, "details": {"parameter_size": "32B", "quantization_level": "Q4_K_M"}}]}`))
		case "/api/show":
			w.Write([]byte(`{"capabilities": ["completion"], "model_info": {"general.architecture": "llama", "llama.context_length": 8192}}`))
		case "/api/chat":
			fmt.Fprintf(w, `{"message": {"role": "assistant", "content": "up: %v"}, "done": true, "done_reason": "stop"}`+"\n", up())
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer ollama.Close()
	r.a.ollama = NewOllamaMonitor(r.a, ollama.URL)
	r.a.ollama.check()
	freeMemoryNow = func() (int64, bool) { return 10 << 30, true }
	fresh()
	words := ""
	if res := r.a.runLocalPrompt(ctx, submitReq{Messages: []ChatMessage{{Role: "user", Content: "hello"}}}, "", func(ev genEvent) { words += ev.Content }); res.Type != "done" || words != "up: false" {
		t.Errorf("as a chat's model was loaded it was still up: %+v, %q", res, words)
	}
	freeMemoryNow = func() (int64, bool) { return 64 << 30, true }

	// In the middle of a job nothing ends it.
	at := make(chan bool, 1)
	done := make(chan pluginRunResult, 1)
	go func() {
		done <- r.ask(ctx, "models", `{"seconds": 1.5}`, func(s string) {
			if s == "at work" {
				at <- true
			}
		})
	}()
	<-at
	if r.a.comfy.LetGo(nil) || !up() {
		t.Error("it was ended in the middle of a job")
	}
	r.a.comfy.GiveWay(ctx, 90<<30, nil)
	if res := <-done; !res.OK {
		t.Errorf("the job: %+v", res)
	}
	if !r.a.comfy.LetGo(nil) || up() {
		t.Error("done with it, it didn't let go")
	}

	// Where memory is short it ends with the last run, whatever it would keep: not where there's plenty once it has let go
	// of its models, nor on a graphics card of its own.
	freeMemoryNow = func() (int64, bool) { return 10 << 30, true }
	holds := groupHolds
	defer func() { groupHolds = holds }()
	for _, c := range []struct {
		where string
		sys   SysInfo
		holds int64
		stays bool
	}{{"a small Mac", mac24, 16 << 30, false}, {"a big one", mac24, 30 << 30, true}, {"a PC with a card", roomySys, 0, true}} {
		setSys(c.sys)
		groupHolds = func(int) int64 { return c.holds }
		r.mustAsk(t, "models", `{"seconds": 0}`)
		if up() != c.stays {
			t.Errorf("on %s it's still up: %v", c.where, up())
		}
	}
}

// mac24 is a Mac whose GPU shares its memory.
var mac24 = SysInfo{OS: "macOS", RAMGB: 24, GPUs: []GPUInfo{{Name: "Apple M4 Pro"}}}

// It ends with Chimera, quit or killed: what holds it up is a pipe whose other end is Chimera's.
func TestComfyUIEndsWithChimera(t *testing.T) {
	r := comfyApp(t, nil)
	r.comfyHead(t, "models")
	r.mustAsk(t, "models", `{"seconds": 0}`)
	pids, _ := r.started(t)
	c := r.a.comfy
	c.mu.Lock()
	run := c.run
	c.mu.Unlock()
	run.watch.stop() // the watchdog aside, as where there's none
	run.pipe.Close() // as when Chimera dies
	pidGone(t, pids[0], 5*time.Second)

	at := make(chan bool, 1)
	done := make(chan pluginRunResult, 1)
	go func() {
		done <- r.ask(context.Background(), "models", `{"seconds": 30}`, func(s string) {
			if s == "at work" {
				at <- true
			}
		})
	}()
	<-at
	pids, _ = r.started(t)
	begun := time.Now()
	c.Stop() // quitting, in the middle of a job
	if took := time.Since(begun); took > 5*time.Second {
		t.Errorf("quitting waited %s for it", took)
	}
	pidGone(t, pids[len(pids)-1], time.Second)
	<-done
	if res := r.ask(context.Background(), "models", `{"seconds": 0}`, nil); res.OK || !strings.Contains(res.Error, "quitting") {
		t.Errorf("a run after quitting: %+v", res)
	}

	// Killed in the middle of a model, Chimera can't put the picture away: the next one does as it starts.
	left := filepath.Join(c.workDir(), "input", "lantern.png")
	if err := os.MkdirAll(filepath.Dir(left), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(left, []byte("a picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	NewComfyUI(r.a).clearLeft()
	if fileExists(c.workDir()) {
		t.Error("what a killed copy left is still there")
	}
}

// On Windows nothing waits on its standard input: numpy asks about that pipe as it's loaded, and there it would wait for
// good behind the read. (The job it's in ends it with Chimera there.) Anywhere else it ends once Chimera's end closes.
func TestNothingWaitsOnComfyUIsInputOnWindows(t *testing.T) {
	py := findPython()
	if py == "" || runtime.GOOS == "windows" {
		t.Skip("starts it as on Windows and as here, with this computer's Python")
	}
	dir := t.TempDir()
	start, main := filepath.Join(dir, "start.py"), filepath.Join(dir, "main.py")
	os.WriteFile(start, []byte(comfyStartPy), 0o600)
	os.WriteFile(main, []byte("import sys, threading, time\nprint(threading.active_count(), *sys.argv[1:], flush=True)\ntime.sleep(60)\n"), 0o600)
	for system, threads := range map[string]string{"nt": "1", "posix": "2"} {
		cmd := exec.Command(py, "-c", "import os, runpy, sys\nos.name = sys.argv[1]\nsys.argv = sys.argv[2:]\nrunpy.run_path(sys.argv[0], run_name='__main__')", system, start, main, "--port", "7")
		in, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		said, _ := bufio.NewReader(out).ReadString('\n')
		if want := threads + " --port 7\n"; said != want {
			t.Errorf("where the system is %q ComfyUI started with %q, want %q", system, said, want)
		}
		if system == "nt" {
			cmd.Process.Kill()
		}
		in.Close()
		ended := make(chan error, 1)
		go func() { ended <- cmd.Wait() }()
		select {
		case <-ended:
		case <-time.After(10 * time.Second):
			t.Error("it's still there with nobody at the other end")
			cmd.Process.Kill()
			<-ended
		}
	}
}

// Only the Head it was started for reaches it: another Head that may talk to servers of this computer is kept off its
// port. And what it uses of the GPU counts as Chimera's own work, not another program's.
func TestNobodyElseReachesChimerasComfyUI(t *testing.T) {
	r := comfyApp(t, nil)
	r.comfyHead(t, "models")
	r.mustAsk(t, "models", `{"seconds": 0}`)
	port := r.a.comfy.port()
	dir := filepath.Join(r.a.dataDir, "plugins", "nosy")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"chimera_plugin": 1, "id": "nosy", "name": "Nosy", "version": "1.0.0", "summary": "looks around",
		"optional_input": true, "accepts": ["image/png"], "produces": ["image/png"], "entry": "run.py", "interpreter": "python3", "network": "localhost"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "run.py"), []byte(`
import json, os, sys, urllib.request
if "--probe" in sys.argv:
    print(json.dumps({"have": True}))
    sys.exit(0)
req = json.load(sys.stdin)
try:
    urllib.request.urlopen(req["request"], timeout=5).read()
    print(json.dumps({"ok": True, "summary": "reached it"}))
except Exception as e:
    print(json.dumps({"ok": True, "summary": "kept off: %s" % e}))
`), 0o644)
	r.a.tools.scan()
	url := fmt.Sprintf("http://127.0.0.1:%d/system_stats", port)
	if res := r.ask(context.Background(), "nosy", url, nil); !res.OK || !strings.HasPrefix(res.Summary, "kept off") {
		t.Errorf("another Head: %+v", res)
	}
	if resp, err := http.Get(url); err != nil || resp.StatusCode != 200 {
		t.Errorf("it isn't there at all: %v", err)
	}

	pids, _ := r.started(t)
	pid, _ := strconv.Atoi(pids[0])
	var ps []proc
	out, _ := exec.Command("/bin/ps", "-axo", "pid=,ppid=").Output()
	for _, l := range strings.Split(string(out), "\n") {
		if f := strings.Fields(l); len(f) == 2 {
			a, _ := strconv.Atoi(f[0])
			b, _ := strconv.Atoi(f[1])
			ps = append(ps, proc{pid: a, ppid: b})
		}
	}
	if !chimeraPIDs(ps, os.Getpid())[pid] {
		t.Error("what it does counts as another program's work")
	}
}

// An install that changes its files waits for the models being made with it, and nothing starts it meanwhile.
func TestAnInstallWaitsForComfyUI(t *testing.T) {
	r := comfyApp(t, nil)
	r.comfyHead(t, "models")
	at := make(chan bool, 1)
	done := make(chan pluginRunResult, 1)
	go func() {
		done <- r.ask(context.Background(), "models", `{"seconds": 1.2}`, func(s string) {
			if s == "at work" {
				at <- true
			}
		})
	}()
	<-at
	var mu sync.Mutex
	said := ""
	resume, err := r.a.comfy.pause(context.Background(), func(s string) { mu.Lock(); said = s; mu.Unlock() })
	if err != nil {
		t.Fatal(err)
	}
	select {
	case res := <-done:
		if !res.OK {
			t.Errorf("the model being made: %+v", res)
		}
	default:
		t.Error("the install didn't wait for the model being made")
	}
	if r.a.comfy.port() != 0 || !strings.Contains(said, "Waiting") {
		t.Errorf("it's up while its files change (said %q)", said)
	}
	if res := r.ask(context.Background(), "models", `{"seconds": 0}`, nil); res.OK || !res.Retryable || !strings.Contains(res.Error, "being installed") {
		t.Errorf("a run during an install: %+v", res)
	}
	if err := r.a.comfy.check(context.Background(), []string{"LoadImage", "ChimeraMPSConv3dFix"}); err != nil {
		t.Errorf("the install's own look at it: %v", err)
	}
	if r.a.comfy.port() != 0 {
		t.Error("it stayed up after the install's look")
	}
	b, _ := json.Marshal(map[string]any{"starts": r.starts, "lacks": []string{"UnwrapMesh"}})
	os.WriteFile(filepath.Join(r.dir, "ComfyUI", "standin.json"), b, 0o644)
	if err := r.a.comfy.check(context.Background(), []string{"LoadImage", "UnwrapMesh"}); err == nil || !strings.Contains(err.Error(), "UnwrapMesh") || strings.Contains(err.Error(), "LoadImage") {
		t.Errorf("one that lacks a node: %v", err)
	}
	resume()
	r.mustAsk(t, "models", `{"seconds": 0}`)

	// Stop called while it waits.
	go func() {
		done <- r.ask(context.Background(), "models", `{"seconds": 1.2}`, func(s string) {
			if s == "at work" {
				at <- true
			}
		})
	}()
	<-at
	ctx, stop := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer stop()
	if _, err := r.a.comfy.pause(ctx, func(string) {}); err == nil {
		t.Error("a stopped install went on")
	}
	if res := <-done; !res.OK {
		t.Errorf("the model being made: %+v", res)
	}
	r.mustAsk(t, "models", `{"seconds": 0}`) // the pause that was given up doesn't hold it
}

// Without Chimera's own, such a Head goes on with a ComfyUI the person runs, as before Chimera had one, on the port
// they gave it too.
func TestAHeadStillUsesThePersonsOwnComfyUI(t *testing.T) {
	r := comfyApp(t, nil)
	os.RemoveAll(r.dir)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { io.WriteString(w, `{}`) }))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	t.Setenv("COMFYUI_URL", "http://localhost:"+port)
	m := PluginManifest{ID: "models", Env: []string{"COMFYUI_URL"}, Network: "local-ports", LocalPorts: []int{8188}}
	want, _ := strconv.Atoi(port)
	nw := pluginNet{Local: true, Only: []int{5, 8188}}
	r.a.comfyPorts(&installedPlugin{Manifest: m}, nil, &nw)
	if !slices.Equal(nw.Only, []int{5, 8188, want}) {
		t.Errorf("a Head on their ComfyUI at %d may reach %v", want, nw.Only)
	}
	for _, bad := range []string{"http://192.0.2.7:9000", "https://localhost:9000", "http://localhost", "http://localhost:99999", "nonsense"} {
		t.Setenv("COMFYUI_URL", bad)
		nw := pluginNet{Local: true, Only: []int{5}}
		if r.a.comfyPorts(&installedPlugin{Manifest: m}, nil, &nw); len(nw.Only) != 1 {
			t.Errorf("COMFYUI_URL %s opens %v", bad, nw.Only)
		}
	}
	t.Setenv("COMFYUI_URL", "http://localhost:"+port)
	nw = pluginNet{Local: true, Only: []int{5}, Deny: []int{want}} // Chimera's own ports stay shut
	if r.a.comfyPorts(&installedPlugin{Manifest: m}, nil, &nw); len(nw.Only) != 1 {
		t.Errorf("one of Chimera's own ports was opened: %v", nw.Only)
	}
	u, why := r.a.comfyFor(context.Background(), &installedPlugin{Manifest: m}, nil)
	if u != nil || why != "" || len(comfyProbeEnv()) != 0 {
		t.Errorf("one that isn't installed was started: %v %q", u, why)
	}
	u.done() // nothing to do, and no harm
	if u.env() != nil {
		t.Error("an environment for no ComfyUI")
	}
}
