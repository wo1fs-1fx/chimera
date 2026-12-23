package main

// Chimera's own ComfyUI (Dec 22 2026: "is there a way to bake our own version of comfyUI into the app"). The
// Heads that make textured 3D models (builtin-heads/trellis-3d, room-3d) work through it: TRELLIS.2 and its
// mesh tools run in ComfyUI as nothing else does on a Mac. The person never sees it. Models → Browse →
// Picture and 3D tools installs it (asset_tools_comfyui.go) into ~/chimera-tools/comfyui, a copy of its own
// pinned to one version, apart from any ComfyUI they run themselves, which is never touched.
//
// It has no window and isn't kept running. A Head whose probe says "comfyui": true (it can run on
// Chimera's) gets it started for its run, on a free port of this computer only, in the same sandbox the
// Heads get: it reads its own folder, writes in the data folder's comfyui/run, and has no internet. After
// the last run it lets go of its models, stays up for comfyIdle, and ends at once when something else needs
// the memory: an engine starting, a model of Ollama's, another Head. On a Mac with little memory it ends with
// the last run. It ends with Chimera too, however Chimera ends: it holds the other end of a pipe
// (comfy_start.py), and a watchdog waits beside it (exec_unix.go); on Windows the job it's in ends it
// (exec_windows.go).
//
// What it prints is in the data folder's comfyui/comfyui.log, the last time's in comfyui-before.log.

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed comfy_start.py
var comfyStartPy string

// Variables, for tests.
var (
	comfyIdle      = 3 * time.Minute  // how long it stays up with nothing to do
	comfyStartWait = 15 * time.Minute // for it to answer: its first start on a computer takes a minute or more (five on a busy one), later ones a few seconds
	comfyClearWait = 4 * time.Second  // for a stopped run's job to leave it
)

// ComfyUI is Chimera's own, when it's installed.
type ComfyUI struct {
	app *App

	mu     sync.Mutex
	run    *comfyRun // the one that's up or on its way (nil: none)
	users  int       // the Heads running on it now
	paused int       // installs changing its files: nothing starts it
	idle   *time.Timer
	quit   bool // Chimera is quitting
}

// comfyRun is one start of it.
type comfyRun struct {
	cmd    *exec.Cmd
	pipe   io.Closer // its lifeline: closed, it ends
	watch  *childWatch
	port   int
	url    string
	log    string
	ready  chan struct{} // closed when it answers, or has ended before it did
	gone   chan struct{} // closed when it has ended
	up     bool          // it answered
	halted bool          // Chimera stopped it
	why    string        // why it ended, when Chimera didn't stop it
}

// ended says whether it has.
func (r *comfyRun) ended() bool {
	select {
	case <-r.gone:
		return true
	default:
		return false
	}
}

func NewComfyUI(a *App) *ComfyUI { return &ComfyUI{app: a} }

// comfyDir is where Chimera's own ComfyUI is installed on this computer ("" when it isn't).
func comfyDir() string {
	dir := comfyHome()
	if dir == "" || !fileExists(filepath.Join(dir, "ComfyUI", "main.py")) || comfyCutOff(dir) || !fileExists(pcVenvPython(dir)) || !fileExists(pcPackagesMark(dir)) {
		return ""
	}
	return dir
}

// comfyHome is where its install puts it.
func comfyHome() string {
	if d := os.Getenv("CHIMERA_COMFYUI_DIR"); d != "" {
		return homePath(d)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "chimera-tools", "comfyui")
}

// comfyProbeEnv tells a Head's probe where Chimera's own ComfyUI is, when it's installed.
func comfyProbeEnv() []string {
	if dir := comfyDir(); dir != "" {
		return []string{"CHIMERA_COMFYUI=" + dir}
	}
	return nil
}

// ollamaFor tells a Head that asks Ollama (it reads OLLAMA_HOST) where the one Chimera uses is.
func (a *App) ollamaFor(m PluginManifest) []string {
	if a == nil || a.ollama == nil || !slices.Contains(m.Env, "OLLAMA_HOST") {
		return nil
	}
	if base := a.ollama.Client().Base; base != "http://127.0.0.1:11434" {
		return []string{"OLLAMA_HOST=" + base}
	}
	return nil
}

// comfyUse is one Head's run on it. A nil one (a Head that doesn't work through it) does nothing.
type comfyUse struct {
	c      *ComfyUI
	r      *comfyRun
	client string // what its jobs are marked with
	once   sync.Once
}

// comfyFor starts Chimera's own ComfyUI for a Head's run, or joins the one that's up. nil when the Head
// doesn't work through it; why when it can't be started.
func (a *App) comfyFor(ctx context.Context, p *installedPlugin, progress func(string, float64)) (u *comfyUse, why string) {
	if !p.Probe.ComfyUI {
		return nil, ""
	}
	if a.comfy == nil {
		return nil, "This Chimera can't start its own ComfyUI."
	}
	say := func(s string) {
		if progress != nil {
			progress(comfySays(p.Manifest, s), -1)
		}
	}
	a.comfyLetGo(ctx, say) // one of the person's own may hold a graphics card since its last picture (gpu_letgo.go)
	if a.ollama != nil {
		if free, known := freeMemoryNow(); a.separateGPU() || known && free < headRoom {
			a.unloadIdleOllama(ctx) // and Ollama models nothing uses, where there isn't room for both
		}
	}
	u, err := a.comfy.use(ctx, say)
	if err != nil {
		if ctx.Err() != nil {
			return nil, "cancelled"
		}
		return nil, a.config().DeviceName + " couldn't start ComfyUI, which " + p.Manifest.Name + " works through: " + err.Error()
	}
	return u, ""
}

// env is what the run is told: where it is, and the name its jobs go by.
func (u *comfyUse) env() []string {
	if u == nil {
		return nil
	}
	return []string{"CHIMERA_COMFYUI=" + comfyHome(), "COMFYUI_URL=" + u.r.url, "CHIMERA_COMFYUI_CLIENT=" + u.client}
}

// comfyPorts lets a run reach Chimera's own ComfyUI when it's on it, and no other run. A Head on a ComfyUI of the
// person's own reaches that one where COMFYUI_URL says it is, if the Head reads it.
func (a *App) comfyPorts(p *installedPlugin, u *comfyUse, nw *pluginNet) {
	if !nw.Local {
		return
	}
	if u != nil {
		if len(nw.Only) > 0 {
			nw.Only = append(nw.Only, u.r.port)
			nw.Only = append(nw.Only, a.ollamaPort(p.Manifest)...)
		}
		return
	}
	if port := theirComfyPort(p.Manifest); port > 0 && len(nw.Only) > 0 && !slices.Contains(nw.Deny, port) {
		nw.Only = append(nw.Only, port)
	}
	if port := a.comfy.port(); port > 0 {
		nw.Deny = append(nw.Deny, port)
	}
}

// theirComfyPort is the port of this computer COMFYUI_URL names, for a Head that reads it (0: none).
func theirComfyPort(m PluginManifest) int {
	if !slices.Contains(m.Env, "COMFYUI_URL") {
		return 0
	}
	u, err := url.Parse(strings.TrimSpace(os.Getenv("COMFYUI_URL")))
	if err != nil || u.Scheme != "http" || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1") {
		return 0
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return 0
	}
	return port
}

// explain adds to a run's error that ComfyUI ended under it, and how: the Head knows only that it's gone.
func (u *comfyUse) explain(res *pluginRunResult) {
	if u == nil || res.OK || res.Cancelled {
		return
	}
	select { // it's noticed a moment after the Head is
	case <-u.r.gone:
	case <-time.After(300 * time.Millisecond):
		return
	}
	u.c.mu.Lock()
	why := u.r.why
	u.c.mu.Unlock()
	if why != "" {
		res.Error, res.Retryable = strings.TrimSpace(res.Error)+" ("+why+")", true
	}
}

// watchMemory watches it for as long as a Head's run uses it.
func (u *comfyUse) watchMemory() *hog {
	if u == nil {
		return nil
	}
	return watchMemory(u.r.cmd)
}

// use has it up for a run, starting it if need be. say is told what's going on.
func (c *ComfyUI) use(ctx context.Context, say func(string)) (*comfyUse, error) {
	c.mu.Lock()
	if c.quit {
		c.mu.Unlock()
		return nil, errors.New("Chimera is quitting")
	}
	if c.paused > 0 {
		c.mu.Unlock()
		return nil, errors.New("it's being installed right now: try again once that's done")
	}
	c.users++ // before it's looked at: nothing stops it from here on
	if c.idle != nil {
		c.idle.Stop()
		c.idle = nil
	}
	c.mu.Unlock()
	r, err := c.started(ctx, say, false)
	if err != nil {
		c.release()
		return nil, err
	}
	return &comfyUse{c: c, r: r, client: "chimera-" + randomID(12)}, nil
}

// started is the one that's up, or a new one once it answers. A port it couldn't have is tried once more on
// another. open: its own folder may be written to, for the install's first start.
func (c *ComfyUI) started(ctx context.Context, say func(string), open bool) (*comfyRun, error) {
	for try := 0; ; try++ {
		c.mu.Lock()
		if c.quit {
			c.mu.Unlock()
			return nil, errors.New("Chimera is quitting")
		}
		r := c.run
		if r == nil || r.halted || r.ended() {
			var err error
			if r, err = c.launchLocked(open); err != nil {
				c.mu.Unlock()
				return nil, err
			}
			c.run = r
			go c.awaitReady(r)
		}
		c.mu.Unlock()
		if err := waitComfy(ctx, r, say); err != nil {
			return nil, err
		}
		c.mu.Lock()
		up, why, halted := r.up, r.why, r.halted
		c.mu.Unlock()
		switch {
		case up:
			return r, nil
		case halted:
			return nil, errors.New("it was stopped as it started")
		case try > 0 || !strings.Contains(strings.ToLower(why), "address already in use"):
			return nil, errors.New(firstOf(why, "it stopped as it started"))
		}
	}
}

// waitComfy waits until it answers or has ended, saying so when that takes a while.
func waitComfy(ctx context.Context, r *comfyRun, say func(string)) error {
	begun := time.Now()
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	first := time.After(700 * time.Millisecond)
	for {
		select {
		case <-r.ready:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		case <-first:
			say("Starting ComfyUI, which makes the model…")
		case <-tick.C:
			say(fmt.Sprintf("Starting ComfyUI, which makes the model… %d s so far (its first start can take a few minutes)", int(time.Since(begun).Seconds())))
		}
	}
}

// workDir is what it writes in: pictures it's given, what it makes, its own notes.
func (c *ComfyUI) workDir() string { return filepath.Join(c.app.dataDir, "comfyui", "run") }

// clearLeft removes what a copy of Chimera that was ended in the middle of a model left there (Start).
func (c *ComfyUI) clearLeft() { _ = os.RemoveAll(c.workDir()) }

// launchLocked starts it (with c.mu held).
func (c *ComfyUI) launchLocked(open bool) (*comfyRun, error) {
	dir := comfyDir()
	if dir == "" {
		return nil, errors.New("it isn't installed any more: Models → Browse → Picture and 3D tools → Install")
	}
	py, main := pcVenvPython(dir), filepath.Join(dir, "ComfyUI", "main.py")
	work := c.workDir()
	_ = os.RemoveAll(work) // what a run before left
	for _, d := range []string{"input", "output", "temp", "user", "front", "home"} {
		if err := os.MkdirAll(filepath.Join(work, d), 0o700); err != nil {
			return nil, err
		}
	}
	start := filepath.Join(work, "start.py")
	if err := os.WriteFile(start, []byte(comfyStartPy), 0o600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(work, "front", "index.html"), []byte("Chimera's own ComfyUI. It has no page of its own.\n"), 0o600); err != nil {
		return nil, err
	}
	deny := c.app.ownPorts()
	port, err := takeHeadPort(deny)
	if err != nil {
		return nil, fmt.Errorf("no free port for it: %w", err)
	}
	r := &comfyRun{port: port, url: "http://127.0.0.1:" + strconv.Itoa(port), ready: make(chan struct{}), gone: make(chan struct{}),
		log: filepath.Join(filepath.Dir(work), "comfyui.log")}
	fail := func(err error) (*comfyRun, error) {
		releaseHeadPort(port)
		return nil, err
	}
	in := func(d string) string { return filepath.Join(work, d) }
	args := []string{"-u", start, main, "--listen", "127.0.0.1", "--port", strconv.Itoa(port), "--disable-auto-launch", "--offline",
		"--disable-metadata", "--disable-product-tips",
		"--front-end-root", in("front"), "--models-directory", filepath.Join(dir, "models"), "--input-directory", in("input"),
		"--output-directory", in("output"), "--temp-directory", in("temp"), "--user-directory", in("user"), "--disable-all-custom-nodes"}
	if !assetOnPC() { // on a Mac, all but Chimera's fixes for its GPU
		args = append(args, "--whitelist-custom-nodes", comfyNode)
	}
	paths, err := comfyPathsFor(work) // asset_tools_songs.go
	if err != nil {
		return fail(err)
	}
	args = append(args, paths...)
	reads, writes := append([]string{dir}, pythonLinks(py)...), []string{work}
	if open {
		writes = append(writes, dir)
	}
	stage := ""
	if runtime.GOOS == "linux" { // for the sandbox of a Linux without bubblewrap, outside the folders it hides
		stage, _ = os.MkdirTemp("/tmp", "chimera-stage-*")
	}
	argv, how, ok := pluginSandboxed(py, args, reads, writes, []string{c.app.dataDir}, stage, pluginNet{Local: true, Only: []int{port}, Deny: deny}, true)
	if !ok && c.app.config().UnsandboxedHeads { // the person's own choice for the Heads, which it works for
		argv, how, ok = append([]string{py}, args...), "UNSANDBOXED: this computer can't sandbox Heads and its owner chose to run them anyway", true
	}
	if !ok {
		return fail(errors.New(noSandboxNote()))
	}
	_ = os.Rename(r.log, filepath.Join(filepath.Dir(work), "comfyui-before.log"))
	logf, err := os.OpenFile(r.log, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fail(err)
	}
	defer logf.Close()
	r.cmd = exec.Command(argv[0], argv[1:]...)
	r.cmd.Dir = work
	r.cmd.Env = comfyEnv(work, open)
	r.cmd.Stdout, r.cmd.Stderr = logf, logf
	if r.pipe, err = r.cmd.StdinPipe(); err != nil {
		return fail(err)
	}
	newProcessGroup(r.cmd)
	if err := r.cmd.Start(); err != nil {
		return fail(err)
	}
	r.watch = startWatchdog(r.cmd, "")
	log.Printf("comfyui: started on port %d (%s)", port, how)
	go func() {
		werr := r.cmd.Wait()
		killGroup(r.cmd) // nothing of it stays behind
		r.watch.stop()
		if stage != "" {
			_ = os.RemoveAll(stage)
		}
		c.mu.Lock()
		if !r.halted {
			if r.why == "" {
				r.why = comfyEnd(r.log, werr)
			}
			log.Printf("comfyui: %s", r.why)
		}
		if c.run == r {
			c.run = nil
		}
		c.mu.Unlock()
		releaseHeadPort(port)
		close(r.gone)
	}()
	return r, nil
}

// comfyEnv is its environment: nothing of the person's, no downloads, a home folder of its own.
func comfyEnv(work string, open bool) []string {
	temp := filepath.Join(work, "temp")
	env := []string{"HOME=" + filepath.Join(work, "home"), "LANG=en_US.UTF-8", "TMPDIR=" + temp, "TEMP=" + temp, "TMP=" + temp,
		"PYTHONNOUSERSITE=1", "HF_HUB_OFFLINE=1", "TRANSFORMERS_OFFLINE=1", "HF_HUB_DISABLE_TELEMETRY=1", "DO_NOT_TRACK=1",
		"PYTORCH_ENABLE_MPS_FALLBACK=1"} // the few operations Apple's GPU lacks run on the processor
	env = append(env, torchLimits...)
	if !open {
		env = append(env, "PYTHONDONTWRITEBYTECODE=1")
	}
	for _, k := range []string{"PATH", "SYSTEMROOT", "SystemRoot", "WINDIR", "COMSPEC", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "PROGRAMDATA",
		"CUDA_VISIBLE_DEVICES", "LD_LIBRARY_PATH"} {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// pythonLinks are the folders the links of a venv's Python pass through, to the Python they end at, which
// macOS's sandbox has to let it read (bubblewrap makes the links again, sandboxLinks).
func pythonLinks(py string) []string {
	var out []string
	for p, i := py, 0; i < 16; i++ {
		out = append(out, filepath.Dir(p))
		to, err := os.Readlink(p)
		if err != nil {
			break
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(filepath.Dir(p), to)
		}
		p = filepath.Clean(to)
	}
	return append(out, toolHome(py))
}

// awaitReady waits for a start to answer.
func (c *ComfyUI) awaitReady(r *comfyRun) {
	defer close(r.ready)
	deadline := time.Now().Add(comfyStartWait)
	for {
		if err := r.ask(context.Background(), "GET", "/system_stats", nil, nil); err == nil {
			c.mu.Lock()
			r.up = !r.halted
			c.mu.Unlock()
			return
		}
		select {
		case <-r.gone:
			return
		case <-time.After(250 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			c.mu.Lock()
			r.why = fmt.Sprintf("it didn't answer within %d minutes", int(comfyStartWait.Minutes()))
			c.mu.Unlock()
			r.kill()
			return
		}
	}
}

// ask sends it one request.
func (r *comfyRun) ask(ctx context.Context, method, path string, body, out any) error {
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var in io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		in = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(cctx, method, r.url+path, in)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := comfyHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ComfyUI said %s", resp.Status)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out)
}

var comfyHTTP = &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}

// kill ends it now: it keeps nothing worth a slower goodbye.
func (r *comfyRun) kill() {
	_ = r.pipe.Close()
	killGroup(r.cmd)
}

// done ends a run's use of it. What the run left in its queue goes first: a Head that was stopped can't take
// it out itself.
func (u *comfyUse) done() {
	if u == nil {
		return
	}
	u.once.Do(func() {
		u.clear()
		u.c.release()
	})
}

// clear takes this run's jobs out of its queue and has the one at work stopped. That one looks up only between
// steps, and one can take minutes: with nobody else on it, ComfyUI ends rather than be waited for.
func (u *comfyUse) clear() {
	ctx, cancel := context.WithTimeout(context.Background(), comfyClearWait)
	defer cancel()
	for told := false; !u.r.ended(); {
		running, waiting, err := u.r.jobs(ctx, u.client)
		if err == nil && len(running)+len(waiting) == 0 {
			return
		}
		if len(waiting) > 0 {
			_ = u.r.ask(ctx, "POST", "/queue", map[string]any{"delete": waiting}, nil)
		}
		for _, id := range running {
			if !told {
				_ = u.r.ask(ctx, "POST", "/interrupt", map[string]any{"prompt_id": id}, nil)
			}
		}
		told = told || len(running) > 0
		select {
		case <-time.After(200 * time.Millisecond):
			continue
		case <-ctx.Done():
		}
		u.c.mu.Lock()
		alone := u.c.users <= 1 && u.c.run == u.r
		if alone {
			u.r.halted = true
		}
		u.c.mu.Unlock()
		if alone {
			log.Printf("comfyui: still at a stopped job after %s, so it ends", comfyClearWait)
			u.r.kill()
			<-u.r.gone
		}
		return
	}
}

// jobs are a client's jobs in its queue: the ones at work, and the ones waiting.
func (r *comfyRun) jobs(ctx context.Context, client string) (running, waiting []string, err error) {
	var q struct {
		Running []json.RawMessage `json:"queue_running"`
		Pending []json.RawMessage `json:"queue_pending"`
	}
	if err := r.ask(ctx, "GET", "/queue", nil, &q); err != nil {
		return nil, nil, err
	}
	mine := func(all []json.RawMessage) (ids []string) {
		for _, raw := range all { // [its number, its id, the workflow, {"client_id", …}, …]
			var item []json.RawMessage
			var id string
			var extra struct {
				Client string `json:"client_id"`
			}
			if json.Unmarshal(raw, &item) == nil && len(item) > 3 && json.Unmarshal(item[1], &id) == nil &&
				json.Unmarshal(item[3], &extra) == nil && extra.Client == client {
				ids = append(ids, id)
			}
		}
		return ids
	}
	return mine(q.Running), mine(q.Pending), nil
}

// release counts one run off it. The last one leaves it to end by itself in comfyIdle, or ends it where memory is short.
func (c *ComfyUI) release() {
	short := c.short()
	c.mu.Lock()
	if c.users--; c.users > 0 || c.run == nil {
		c.mu.Unlock()
		return
	}
	r := c.run
	if !r.up { // called off as it started: nobody waits for it
		r.halted = true
		c.mu.Unlock()
		go r.kill()
		return
	}
	for _, d := range []string{"input", "output", "temp"} { // the pictures and models of the runs that are over
		emptyDir(filepath.Join(c.workDir(), d))
	}
	if !short {
		go func() { // and the gigabytes it holds: its models are read again in a few seconds
			_ = r.ask(context.Background(), "POST", "/free", map[string]any{"unload_models": true, "free_memory": true}, nil)
		}()
		c.idle = time.AfterFunc(comfyIdle, func() { c.stopIf(r, "it had nothing to do for "+comfyIdle.String()) })
	}
	c.mu.Unlock()
	if short { // a gigabyte or two it would keep, for which the next model could be refused; ended, it gives back all at once
		c.stopIf(r, "it's done, and memory is short here")
	}
}

// short says whether this computer has less memory for it than a Head may want (headRoom), counting what it holds itself.
// On a graphics card of its own it fits itself in.
func (c *ComfyUI) short() bool {
	c.mu.Lock()
	r := c.run
	c.mu.Unlock()
	if r == nil || c.app.separateGPU() {
		return false
	}
	free, known := freeMemoryNow()
	return known && free+groupHolds(r.cmd.Process.Pid) < headRoom
}

// emptyDir removes what a folder holds, and keeps the folder.
func emptyDir(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		_ = os.RemoveAll(filepath.Join(dir, e.Name()))
	}
}

// stopIf ends r if nothing is using it, and waits until it's gone. It says whether it did.
func (c *ComfyUI) stopIf(r *comfyRun, why string) bool {
	c.mu.Lock()
	if r == nil || c.run != r || c.users > 0 || r.halted {
		c.mu.Unlock()
		return false
	}
	r.halted = true
	if c.idle != nil {
		c.idle.Stop()
		c.idle = nil
	}
	c.mu.Unlock()
	log.Printf("comfyui: stopping (%s)", why)
	r.kill()
	select {
	case <-r.gone:
	case <-time.After(15 * time.Second):
		log.Printf("comfyui: still there 15 seconds after it was stopped")
	}
	return true
}

// LetGo ends it if it's up with nothing to do, for something else that needs the memory: an engine starting, a
// cable pair's layers. It says whether there was one to end. say is told.
func (c *ComfyUI) LetGo(say func(string)) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	r := c.run
	idle := r != nil && c.users == 0 && !r.halted
	c.mu.Unlock()
	if !idle {
		return false
	}
	if say != nil {
		say("Stopping ComfyUI, which is idle, to free its memory…")
	}
	return c.stopIf(r, "something else needs the memory")
}

// GiveWay is LetGo for work that wants need bytes of memory: on a graphics card of its own any such work has it
// end, and where the GPU shares the computer's memory only work that wants more than is free (need 0: none).
// Not for a Head that's about to work through it (keepComfy).
func (c *ComfyUI) GiveWay(ctx context.Context, need int64, say func(string)) {
	if c == nil || need <= 0 || ctx.Value(comfyKept{}) != nil {
		return
	}
	c.mu.Lock()
	idle := c.run != nil && c.users == 0
	c.mu.Unlock()
	if !idle {
		return
	}
	if !c.app.separateGPU() {
		if free, known := freeMemoryNow(); known && free >= need {
			return
		}
	}
	c.LetGo(say)
}

type comfyKept struct{}

// keepComfy marks what's done before a Head's run that works through ComfyUI: it isn't stopped just to be
// started again.
func keepComfy(ctx context.Context, p *installedPlugin) context.Context {
	if p == nil || !p.Probe.ComfyUI {
		return ctx
	}
	return context.WithValue(ctx, comfyKept{}, true)
}

// port is the one it's on (0: none is up).
func (c *ComfyUI) port() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.run == nil {
		return 0
	}
	return c.run.port
}

// working is how many Heads are at work on it now (work.go).
func (c *ComfyUI) working() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.users
}

// Stop ends it as Chimera quits, whatever it's doing.
func (c *ComfyUI) Stop() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.quit = true
	r := c.run
	if r != nil {
		r.halted = true
	}
	if c.idle != nil {
		c.idle.Stop()
	}
	c.mu.Unlock()
	if r == nil {
		return
	}
	r.kill()
	select {
	case <-r.gone:
	case <-time.After(10 * time.Second):
	}
	_ = os.RemoveAll(c.workDir())
}

// pause keeps it stopped while an install changes its files, once the runs on it are over. say is told while
// it waits for them.
func (c *ComfyUI) pause(ctx context.Context, say func(string)) (resume func(), err error) {
	c.mu.Lock()
	c.paused++
	c.mu.Unlock()
	resume = func() {
		c.mu.Lock()
		c.paused--
		c.mu.Unlock()
	}
	for told := false; ; {
		c.mu.Lock()
		r, busy := c.run, c.users > 0
		c.mu.Unlock()
		if !busy {
			c.stopIf(r, "its files are about to change")
			return resume, nil
		}
		if !told {
			say("Waiting for the " + c.app.comfyMaking() + " being made with it now")
			told = true
		}
		select {
		case <-ctx.Done():
			resume()
			return nil, ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// check starts it once, for its install (which has it paused), and says what of nodes it lacks. That first start is
// the slow one, and Python keeps what it compiles beside its code, so the ones after it are quick.
func (c *ComfyUI) check(ctx context.Context, nodes []string) error {
	c.mu.Lock()
	c.users++ // nothing else stops it meanwhile
	c.mu.Unlock()
	r, err := c.started(ctx, func(string) {}, true)
	if err == nil {
		var lacks []string
		for _, n := range nodes {
			var got map[string]json.RawMessage
			if err := r.ask(ctx, "GET", "/object_info/"+n, nil, &got); err != nil || len(got[n]) == 0 {
				lacks = append(lacks, n)
			}
		}
		if len(lacks) > 0 && ctx.Err() == nil {
			err = fmt.Errorf("it starts, but lacks %s", andList(lacks[:min(len(lacks), 3)]))
		}
	}
	c.mu.Lock()
	c.users--
	r = c.run
	c.mu.Unlock()
	c.stopIf(r, "its install has looked at it")
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// ansiRe is a terminal's colours, which ComfyUI writes into its log.
var ansiRe = regexp.MustCompile("\x1b\\[[0-9;]*m")

// comfyEnd is how it ended, in words: from its log's last lines, or its exit.
func comfyEnd(path string, werr error) string {
	lines, _ := logTail(path)
	last := ""
	for i := len(lines) - 1; i >= 0 && last == ""; i-- {
		l := strings.TrimSpace(ansiRe.ReplaceAllString(lines[i], ""))
		if l != "" && !strings.Contains(l, "it/s]") && !strings.Contains(l, "s/it]") { // a progress bar says nothing
			last = truncate(l, 300)
		}
	}
	how := "it ended by itself"
	var ee *exec.ExitError
	if errors.As(werr, &ee) {
		how = "it ended by itself, " + ee.Error()
		if strings.Contains(ee.Error(), "killed") {
			how = "the system ended it, most likely for want of memory"
		}
	}
	if last == "" {
		return "ComfyUI: " + how
	}
	return "ComfyUI: " + how + "; its last words were: " + last
}

// comfyClasses are the node types the workflows of these Heads of Chimera's use.
func comfyClasses(heads ...string) []string {
	var out []string
	for _, h := range heads {
		files, _ := builtinHeadFiles(h)
		for name, b := range files {
			var wf map[string]struct {
				Class string `json:"class_type"`
			}
			if strings.HasPrefix(name, "workflows/") && json.Unmarshal(b, &wf) == nil {
				for _, n := range wf {
					if n.Class != "" && !slices.Contains(out, n.Class) {
						out = append(out, n.Class)
					}
				}
			}
		}
	}
	slices.Sort(out)
	return out
}
