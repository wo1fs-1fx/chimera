package main

// Plugins are tools a person installs on their own computer so the network can
// call them: a folder with a plugin.json manifest and an entry script, such as
// Perspective's studio shadows for pictures of machines. Plugin code never
// comes from the network. A device lends its plugins (unless its owner turns
// that off), and runs each plugin step in the same kind of sandbox as library
// test runs: no network, the home folder hidden except the folders the plugin
// says it reads, and writes only to the step's output folder, the plugin's own
// cache folder and the system temp folders.
//
// One run of a plugin:
//   stdin   one JSON object, the step input (e.g. {"image": {...}, "options": {...}})
//   argv[1] the output folder (also CHIMERA_OUT); finished files go there
//   stdout  one JSON object: {"ok": true, "summary": "...", "files": [{"path": "a.png"}]}
//           or {"ok": false, "error": "...", "retryable": true}
//   stderr  progress, one JSON object per line: {"event": "progress", "fraction": 0.4, "message": "..."}
//   exit    0 done, 1 failed, 2 bad input, 3 not installed on this computer
// and "<entry> --probe", which prints {"have": true, "caps": [...], "missing": [...],
// "sandbox": {"read": [...]}} so Chimera knows whether it can run here and what it reads.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	pluginFileMax    = 32 << 20 // one file a plugin returns
	pluginFilesMax   = 64 << 20 // all the files of one step
	pluginInputMax   = 48 << 20 // the step input (pictures travel as base64)
	pluginProbeEvery = 10 * time.Minute
	pluginOutMax     = 96 << 20 // a plugin's stdout (some put their files inline too)
	maxLocalPorts    = 8        // ports a "local-ports" Head may name in plugin.json
)

var pluginIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,47}$`)
var envNameRe = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,63}$`)

// PluginManifest is the part of plugin.json Chimera reads.
type PluginManifest struct {
	Format       int             `json:"chimera_plugin"`
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Version      string          `json:"version"`
	Summary      string          `json:"summary"`
	WhenToUse    string          `json:"when_to_use"`
	WhenNotToUse string          `json:"when_not_to_use"`
	TaskKinds    []string        `json:"task_kinds"`
	Tags         []string        `json:"tags"`
	Accepts      []string        `json:"accepts"`  // MIME types of the input file, e.g. image/png
	Produces     []string        `json:"produces"` // MIME types of what comes back
	Entry        string          `json:"entry"`
	Interpreter  string          `json:"interpreter"`       // python3 (default) or sh
	Options      json.RawMessage `json:"options,omitempty"` // JSON schema of the options object
	Env          []string        `json:"env,omitempty"`     // environment variables passed through
	TimeoutS     int             `json:"timeout_s,omitempty"`
	// PosePicture: a rig Head's picture of how a character has to stand, in its folder, so
	// Chimera can draw characters for it (characters.go).
	PosePicture string `json:"pose_picture,omitempty"`
	// OptionalInput: the Head can also run from words alone (no file attached), e.g. an
	// image generator that does text-to-image but also takes a picture for image-to-image.
	// A Head with no "accepts" at all is text-only and never needs a file.
	OptionalInput bool `json:"optional_input,omitempty"`
	// Network: "" (none, the default), "localhost" — the Head may talk to servers on this
	// computer only (ComfyUI, a Hunyuan3D server, …), never Chimera's own — or "local-ports":
	// only its run's own port (CHIMERA_PORT, for a server it starts itself) and the ports in
	// LocalPorts, no Unix sockets. Still no internet either way.
	Network string `json:"network,omitempty"`
	// GPU: the Head needs most of this computer's graphics card while it runs (it makes
	// pictures, video or 3D models). It takes turns with an engine (engines.go): it isn't
	// offered or run while an engine has the GPU, and an engine that's starting waits
	// for it to finish (gpu_heads.go).
	GPU bool `json:"gpu,omitempty"`
	// LocalPorts: with "local-ports", the ports of servers on this computer the Head talks to
	// (Ollama's 11434, say).
	LocalPorts []int `json:"local_ports,omitempty"`
	// Lend: false keeps the Head to its owner's own devices until they lend it in Settings →
	// Heads (it lends their GPU time or their files); left out, it's lent with the rest.
	Lend *bool `json:"lend,omitempty"`
	// Maker: what the Head maker asked when it made this Head (see headmaker.go);
	// absent for a Head written by hand.
	Maker json.RawMessage `json:"maker,omitempty"`
}

type pluginProbe struct {
	Have    bool     `json:"have"`
	Caps    []string `json:"caps"`
	Missing []string `json:"missing"`
	Sandbox struct {
		Read []string `json:"read"`
	} `json:"sandbox"`
	// ComfyUI: it can run on Chimera's own ComfyUI, which is started for its runs (comfy.go).
	ComfyUI bool `json:"comfyui"`
}

type installedPlugin struct {
	Dir      string
	Manifest PluginManifest
	Probe    pluginProbe
	Err      string
	modTime  time.Time
	probedAt time.Time
	// noOllama: this computer's Ollama didn't answer all the while its probe ran (it
	// wasn't answering, or not yet checked, or it stopped or started answering meanwhile;
	// probeNow), so a probe that failed may have failed only for want of it.
	noOllama bool
	fails    int  // how many probes in a row said it can't run here
	late     bool // its last probe didn't answer in time
}

// failedWithoutOllama says whether the Head's last probe said it can't run here while
// Ollama wasn't answering: worth asking again once it answers (OllamaAnswers in tools.go).
func (p *installedPlugin) failedWithoutOllama() bool {
	return p.noOllama && !p.Probe.Have
}

// needsRoom says whether the Head needs most of the GPU, or of the memory a Mac's shares: it says so
// ("gpu"), or, made before Heads could, it lists pictures or 3D models as what it makes.
func (p *installedPlugin) needsRoom() bool {
	m := p.Manifest
	i := PluginInfo{Have: true, TaskKinds: m.TaskKinds, Caps: p.Probe.Caps, Accepts: m.Accepts, Produces: m.Produces, OptionalInput: m.OptionalInput}
	words, redraws := pictureHead(i)
	return m.GPU || words || redraws || meshHead(i)
}

// PluginInfo is what a device tells the network about one of its plugins.
type PluginInfo struct {
	ID            string          `json:"id"`
	Name          string          `json:"name"`
	Version       string          `json:"version"`
	Summary       string          `json:"summary"`
	WhenToUse     string          `json:"when_to_use,omitempty"`
	WhenNotToUse  string          `json:"when_not_to_use,omitempty"`
	TaskKinds     []string        `json:"task_kinds,omitempty"`
	Tags          []string        `json:"tags,omitempty"`
	Accepts       []string        `json:"accepts,omitempty"`
	Produces      []string        `json:"produces,omitempty"`
	Caps          []string        `json:"caps,omitempty"`
	Options       json.RawMessage `json:"options,omitempty"`
	Have          bool            `json:"have"`
	Note          string          `json:"note,omitempty"` // what's missing, when it can't run
	OptionalInput bool            `json:"optional_input,omitempty"`
	GPU           bool            `json:"gpu,omitempty"` // needs most of the GPU (PluginManifest.GPU)
	// NotLent: its owner keeps this Head to their own devices (Settings → Heads), even while
	// they lend their other Heads.
	NotLent bool `json:"not_lent,omitempty"`
}

// StepFile is a file a step produced, carried back to whoever asked.
type StepFile struct {
	Name   string `json:"name"`
	MIME   string `json:"mime"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256,omitempty"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	Data   []byte `json:"data,omitempty"` // base64 in JSON
}

func (f StepFile) withoutData() StepFile { f.Data = nil; return f }

// ---------- finding and probing ----------

// pluginDirs lists candidate plugin folders: every folder in the data folder's
// plugins/, plus CHIMERA_PLUGINS (a path list of plugin folders or folders of them).
func pluginDirs(dataDir string) []string {
	var roots []string
	roots = append(roots, filepath.Join(dataDir, "plugins"))
	for _, p := range filepath.SplitList(os.Getenv("CHIMERA_PLUGINS")) {
		if p = strings.TrimSpace(p); p != "" {
			roots = append(roots, p)
		}
	}
	var out []string
	seen := map[string]bool{}
	add := func(d string) {
		if r, err := filepath.EvalSymlinks(d); err == nil {
			d = r
		}
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	for _, r := range roots {
		if fileExists(filepath.Join(r, "plugin.json")) {
			add(r)
			continue
		}
		entries, _ := os.ReadDir(r)
		for _, e := range entries {
			d := filepath.Join(r, e.Name())
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			if fi, err := os.Stat(d); err == nil && fi.IsDir() && fileExists(filepath.Join(d, "plugin.json")) {
				add(d)
			}
		}
	}
	return out
}

func readManifest(dir string) (PluginManifest, time.Time, error) {
	var m PluginManifest
	path := filepath.Join(dir, "plugin.json")
	fi, err := os.Stat(path)
	if err != nil {
		return m, time.Time{}, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return m, time.Time{}, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, time.Time{}, fmt.Errorf("plugin.json: %v", err)
	}
	m.ID = strings.TrimSpace(m.ID)
	if !pluginIDRe.MatchString(m.ID) {
		return m, time.Time{}, fmt.Errorf("plugin.json: id %q must be 2-48 lowercase letters, digits or dashes", m.ID)
	}
	if m.Name == "" {
		m.Name = m.ID
	}
	if m.Entry == "" {
		return m, time.Time{}, errors.New("plugin.json: no entry")
	}
	if !insideDir(dir, filepath.Join(dir, m.Entry)) {
		return m, time.Time{}, errors.New("plugin.json: the entry must be inside the plugin folder")
	}
	if m.TimeoutS <= 0 {
		m.TimeoutS = 1800
	}
	m.TimeoutS = clampInt(m.TimeoutS, 30, 7200)
	m.Network = strings.ToLower(strings.TrimSpace(m.Network))
	switch m.Network {
	case "", "localhost":
		if len(m.LocalPorts) > 0 {
			return m, time.Time{}, errors.New("plugin.json: local_ports go with \"network\": \"local-ports\"")
		}
	case "local-ports":
		if len(m.LocalPorts) > maxLocalPorts {
			return m, time.Time{}, fmt.Errorf("plugin.json: at most %d local_ports", maxLocalPorts)
		}
		for _, p := range m.LocalPorts {
			if p < 1 || p > 65535 {
				return m, time.Time{}, fmt.Errorf("plugin.json: %d isn't a port", p)
			}
		}
	default:
		return m, time.Time{}, fmt.Errorf("plugin.json: network must be \"localhost\", \"local-ports\" or left out, not %q", m.Network)
	}
	return m, fi.ModTime(), nil
}

func insideDir(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)
}

// interpreter returns the program that runs a plugin's entry, and its leading arguments.
func (t *ToolScanner) interpreter(m PluginManifest) (string, []string) {
	switch strings.ToLower(strings.TrimSpace(m.Interpreter)) {
	case "", "python", "python3":
		if p := t.Path("python"); p != "" {
			// Ignore PYTHON* variables and the user's site-packages, and read what Chimera says as the UTF-8 it is:
			// Python on Windows takes a pipe's letters for the old ones of the person's country.
			return p, []string{"-E", "-s", "-X", "utf8"}
		}
	case "sh":
		if runtime.GOOS != "windows" {
			return "/bin/sh", nil
		}
	}
	return "", nil
}

// scanPlugins finds the plugins here and asks those whose turn it is whether they can run; with came,
// something one may have waited for is here now, so those that couldn't are asked too. A few are asked at
// once, and each is listed as soon as it has answered. One that takes long (probeSlow) isn't waited for:
// what hangs, as on a Mac that asks its person something first, holds nobody up. It says whether the list
// changed, but for the Heads it asked: they say so themselves.
func (t *ToolScanner) scanPlugins(came bool) (changed bool) {
	t.mu.Lock()
	listed := slices.Collect(maps.Keys(t.plugins))
	t.mu.Unlock()
	seen := map[string]bool{}
	sandbox := canSandbox()
	places := make(chan struct{}, probesAtOnce)
	var asked sync.WaitGroup
	for _, dir := range pluginDirs(t.app.dataDir) {
		m, mod, err := readManifest(dir)
		if err != nil {
			log.Printf("plugins: skipping %s: %v", dir, err)
			continue
		}
		if seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		t.mu.Lock()
		old := t.plugins[m.ID]
		again, busy := t.asking[m.ID]
		if busy { // since an earlier look
			t.asking[m.ID] = again || came
			t.mu.Unlock()
			continue
		}
		t.mu.Unlock()
		p := &installedPlugin{Dir: dir, Manifest: m, modTime: mod}
		// A probe is kept for pluginProbeEvery, unless it failed while Ollama wasn't
		// answering and Ollama answers now: on a computer where Chimera starts Ollama
		// itself, the first probes run before it answers, and a Head that needs it
		// (room-3d asks it for a vision model) would wait up to 10 minutes for the next.
		awaited := old != nil && old.failedWithoutOllama() && t.ollamaAnswering()
		same := old != nil && old.Dir == dir && old.modTime.Equal(mod)
		if same && time.Since(old.probedAt) < t.probeKept(old) && !awaited && (old.Probe.Have || !came) {
			p.Probe, p.Err, p.probedAt, p.noOllama, p.fails, p.late = old.Probe, old.Err, old.probedAt, old.noOllama, old.fails, old.late
			if strings.HasPrefix(p.Err, noSandbox) { // said anew here, if it's still so
				p.Err = ""
			}
			if !sandbox && p.Err == "" && !t.app.config().UnsandboxedHeads {
				p.Err = noSandboxNote()
			}
			t.mu.Lock()
			if t.plugins[m.ID] == old { // (else it was asked meanwhile: refreshPlugin)
				t.plugins[m.ID] = p
				changed = changed || p.Err != old.Err
			}
			t.mu.Unlock()
			continue
		}
		places <- struct{}{}
		asked.Add(1)
		leave := sync.OnceFunc(func() { <-places; asked.Done() })
		slow := time.AfterFunc(probeSlow, leave)
		t.mu.Lock()
		t.asking[m.ID] = false
		t.mu.Unlock()
		go func() {
			defer leave()
			defer slow.Stop()
			t.probeNow(p)
			if same && !p.Probe.Have {
				p.fails += old.fails
			}
			switch {
			case same && p.Err == old.Err && p.Probe.Have == old.Probe.Have && slices.Equal(p.Probe.Missing, old.Probe.Missing):
				// said already
			case p.Err != "":
				log.Printf("plugins: %s: %s", m.ID, p.Err)
			case !p.Probe.Have:
				log.Printf("plugins: %s can't run here: %s", m.ID, strings.Join(p.Probe.Missing, "; "))
			case awaited:
				log.Printf("plugins: %s can run here now that Ollama answers", m.ID)
			}
			if !sandbox && p.Err == "" && !t.app.config().UnsandboxedHeads {
				p.Err = noSandboxNote()
			}
			t.mu.Lock()
			again := t.asking[m.ID] && !p.Probe.Have // what it may wait for came while it was asked
			delete(t.asking, m.ID)
			if again {
				p.probedAt = time.Time{}
			}
			news := t.plugins[m.ID] == old && fileExists(filepath.Join(dir, "plugin.json")) // not asked, or taken away, meanwhile
			if news {
				t.plugins[m.ID] = p
				news = old == nil || old.Probe.Have != p.Probe.Have || old.Manifest.Version != p.Manifest.Version || old.Err != p.Err
			}
			t.mu.Unlock()
			if news {
				t.app.notify()
			}
			// Ollama may have started answering while this one failed for want of it: the monitor's word
			// (OllamaAnswers) came before it was listed, so it's asked again.
			if again || p.failedWithoutOllama() && t.ollamaAnswering() {
				t.Kick()
			}
		}()
	}
	asked.Wait()
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, id := range listed {
		if !seen[id] {
			delete(t.plugins, id)
			changed = true
		}
	}
	return changed
}

const probesAtOnce = 4 // Heads that are asked whether they can run here

var ( // for tests to change
	probeSlow = 5 * time.Second  // after that a Head isn't waited for
	probeMost = 90 * time.Second // and after that it's ended
	lateAgain = 2 * time.Minute  // then it's asked again: macOS's question goes with whoever it was asked for, and has to be there when its person comes
)

// lateWords is said of a Head that didn't answer in time.
func lateWords() string {
	w := fmt.Sprintf("it didn't answer within %d seconds", int(probeMost.Seconds()))
	if runtime.GOOS == "darwin" {
		w += ". If macOS asks on that Mac whether Chimera may read a folder, click Allow"
	}
	return w
}

// probeNow probes p, noting whether this computer's Ollama answered all the while: the
// same UpSince on both sides of the probe (zero is not answering).
func (t *ToolScanner) probeNow(p *installedPlugin) {
	before := t.ollamaUpSince()
	p.Probe, p.Err = t.probePlugin(p)
	p.probedAt = time.Now()
	after := t.ollamaUpSince()
	p.noOllama = before.IsZero() || !after.Equal(before)
	if !p.Probe.Have {
		p.fails = 1
	}
}

func (t *ToolScanner) probePlugin(p *installedPlugin) (pluginProbe, string) {
	var pr pluginProbe
	interp, lead := t.interpreter(p.Manifest)
	if interp == "" {
		return pr, "needs Python 3 on this computer"
	}
	ctx, cancel := context.WithTimeout(context.Background(), probeMost)
	defer cancel()
	go func() {
		select {
		case <-t.app.quit: // it doesn't outlive Chimera
			cancel()
		case <-ctx.Done():
		}
	}()
	args := append(append([]string{}, lead...), filepath.Join(p.Dir, p.Manifest.Entry), "--probe")
	cmd := exec.CommandContext(ctx, interp, args...)
	cmd.Dir = p.Dir
	cmd.Env = append(append(pluginEnv(p.Manifest, "", "", t.Path("blender"), ""), t.app.ollamaFor(p.Manifest)...), comfyProbeEnv()...)
	newProcessGroup(cmd) // a probe may start programs of its own (its Blender, say), which end with it
	cmd.Cancel = func() error { killGroup(cmd); return nil }
	cmd.WaitDelay = 5 * time.Second
	out, _ := cmd.Output() // a probe exits 3 when the plugin can't run here; its JSON says why
	if err := json.Unmarshal(lastJSONLine(out), &pr); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			p.late = true
			return pr, lateWords()
		}
		return pr, "its --probe didn't print JSON"
	}
	return pr, ""
}

// lastJSONLine returns the last line of out that looks like a JSON object.
func lastJSONLine(out []byte) []byte {
	lines := bytes.Split(bytes.TrimSpace(out), []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		l := bytes.TrimSpace(lines[i])
		if len(l) > 1 && l[0] == '{' {
			return l
		}
	}
	return nil
}

// installed is the plugins installed here, by ID.
func (t *ToolScanner) installed() []*installedPlugin {
	t.mu.Lock()
	defer t.mu.Unlock()
	ids := make([]string, 0, len(t.plugins))
	for id := range t.plugins {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]*installedPlugin, 0, len(ids))
	for _, id := range ids {
		out = append(out, t.plugins[id])
	}
	return out
}

func (t *ToolScanner) Plugin(id string) *installedPlugin {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.plugins[id]
}

// PluginInfos describes the plugins installed here, for the network.
func (t *ToolScanner) PluginInfos() []PluginInfo {
	cfg := t.app.config()
	t.mu.Lock()
	defer t.mu.Unlock()
	var out []PluginInfo
	for _, p := range t.plugins {
		m := p.Manifest
		pi := PluginInfo{ID: m.ID, Name: m.Name, Version: m.Version, Summary: m.Summary, WhenToUse: m.WhenToUse,
			WhenNotToUse: m.WhenNotToUse, TaskKinds: m.TaskKinds, Tags: m.Tags, Accepts: m.Accepts,
			Produces: m.Produces, Caps: p.Probe.Caps, Options: m.Options, Have: p.Probe.Have && p.Err == "",
			OptionalInput: m.OptionalInput, GPU: m.GPU, NotLent: !headLendChoice(cfg, m)}
		switch {
		case p.Err != "":
			pi.Note = p.Err
		case !p.Probe.Have:
			pi.Note = strings.Join(p.Probe.Missing, "; ")
		}
		out = append(out, pi)
	}
	sortPluginInfos(out)
	return out
}

func sortPluginInfos(ps []PluginInfo) {
	for i := 1; i < len(ps); i++ {
		for j := i; j > 0 && ps[j].ID < ps[j-1].ID; j-- {
			ps[j], ps[j-1] = ps[j-1], ps[j]
		}
	}
}

// headLendChoice says whether the owner lends Head m to other people's requests when they
// lend their Heads at all (Settings → Heads): their own choice for it, else its plugin.json's.
func headLendChoice(cfg Config, m PluginManifest) bool {
	if v, ok := cfg.HeadLending[m.ID]; ok {
		return v
	}
	return m.Lend == nil || *m.Lend
}

// headLending is the owner's choice for each Head installed here (Settings → Heads).
func (a *App) headLending(cfg Config) map[string]bool {
	out := map[string]bool{}
	for _, p := range a.tools.installed() {
		out[p.Manifest.ID] = headLendChoice(cfg, p.Manifest)
	}
	return out
}

// headLent says whether this computer runs Head id for someone else.
func (a *App) headLent(id string) bool {
	cfg := a.config()
	p := a.tools.Plugin(id)
	return cfg.LendPlugins && p != nil && headLendChoice(cfg, p.Manifest)
}

// pluginEnv is a bare environment, like a test run's, but with the real home
// folder (a plugin finds its own runtime there; the sandbox still hides the rest).
func pluginEnv(m PluginManifest, out, cache, blender, stepID string) []string {
	env := append([]string{"LANG=en_US.UTF-8", "PYTHONDONTWRITEBYTECODE=1", "PYTHONNOUSERSITE=1", "PYTHONUTF8=1"}, torchLimits...) // (that last one for a Python it starts itself)
	if h := realHome(); h != "" {
		env = append(env, "HOME="+h)
	}
	pass := []string{"PATH", "TMPDIR", "SYSTEMROOT", "SystemRoot", "WINDIR", "COMSPEC",
		"TEMP", "TMP", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "PROGRAMDATA"} // Windows needs these to run Python at all
	for _, k := range m.Env {
		if envNameRe.MatchString(k) && !strings.HasPrefix(k, "CHIMERA_") {
			pass = append(pass, k)
		}
	}
	for _, k := range pass {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	if out != "" {
		env = append(env, "CHIMERA_OUT="+out)
	}
	if cache != "" {
		env = append(env, "CHIMERA_CACHE="+cache)
	}
	if blender != "" {
		env = append(env, "CHIMERA_BLENDER="+blender)
	}
	if stepID != "" {
		env = append(env, "CHIMERA_STEP="+stepID)
	}
	return env
}

// ---------- running ----------

type pluginRunResult struct {
	OK        bool
	Summary   string
	Error     string
	Retryable bool
	Cancelled bool
	Files     []StepFile
	Seconds   float64
}

type pluginOutput struct {
	OK        bool   `json:"ok"`
	Summary   string `json:"summary"`
	Error     string `json:"error"`
	Retryable bool   `json:"retryable"`
	Files     []struct {
		Path string `json:"path"`
		Name string `json:"name"`
	} `json:"files"`
}

// runPlugin runs one plugin step on this computer. progress gets the plugin's
// own progress messages (fraction 0..1, or -1 when it didn't say).
func (a *App) runPlugin(ctx context.Context, stepID, id string, input []byte, progress func(msg string, frac float64)) pluginRunResult {
	name := a.config().DeviceName
	p := a.tools.Plugin(id)
	if p != nil && strings.HasPrefix(p.Err, noSandbox) {
		return pluginRunResult{Error: "The " + id + " Head can't run on " + name + ": " + p.Err, Retryable: true}
	}
	if p == nil || !p.Probe.Have || p.Err != "" {
		return pluginRunResult{Error: "The " + id + " Head can't run on " + name + ".", Retryable: true}
	}
	if len(input) > pluginInputMax {
		return pluginRunResult{Error: "The input is too large for a Head."}
	}
	inUse := headFolder(p.Dir)
	inUse.RLock() // a newer copy waits for it (UpdateHeads)
	defer inUse.RUnlock()
	input, why := childSafeInput(input, drawsOrFilms(p.Manifest.Produces)) // pictures_children.go
	if why != "" {
		return pluginRunResult{Error: why}
	}
	if p.needsRoom() {
		a.engines.GiveWay(keepComfy(ctx, p), headRoom, func(s string) { // an engine another computer's step left idle stops first (engine_giveway.go)
			if progress != nil {
				progress(s, -1)
			}
		})
	}
	if p.Manifest.GPU {
		done, why := a.useGPU(p.Manifest.Name)
		if why != "" {
			return pluginRunResult{Error: why, Retryable: true}
		}
		defer done()
		if p.Manifest.Network == "" { // one that talks to no server here can't be ComfyUI's own: the card may still hold its models (gpu_letgo.go)
			a.comfyLetGo(ctx, func(s string) {
				if progress != nil {
					progress(s, -1)
				}
			})
		}
	}
	if p.needsRoom() && !p.Probe.ComfyUI { // (Chimera's own ComfyUI sees to it as it starts)
		a.ollamaMakesRoom(ctx, a.roomFor(id))
	}
	comfy, why := a.comfyFor(ctx, p, progress) // Chimera's own ComfyUI, for a Head that works through it (comfy.go)
	if why != "" {
		return pluginRunResult{Error: why, Retryable: true, Cancelled: ctx.Err() != nil}
	}
	defer comfy.done()
	interp, lead := a.tools.interpreter(p.Manifest)
	if interp == "" {
		return pluginRunResult{Error: name + " has no Python 3 to run the " + id + " Head.", Retryable: true}
	}
	if err := os.MkdirAll(filepath.Join(a.dataDir, "plugin-runs"), 0o700); err != nil {
		return pluginRunResult{Error: err.Error(), Retryable: true}
	}
	runDir, err := os.MkdirTemp(filepath.Join(a.dataDir, "plugin-runs"), id+"-*")
	if err != nil {
		return pluginRunResult{Error: err.Error(), Retryable: true}
	}
	defer os.RemoveAll(runDir)
	out := filepath.Join(runDir, "out")
	cache := filepath.Join(a.dataDir, "plugin-cache", id)
	for _, d := range []string{out, cache} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return pluginRunResult{Error: err.Error(), Retryable: true}
		}
	}
	outIs := resolved(out)
	entry := filepath.Join(p.Dir, p.Manifest.Entry)
	args := append(append(append([]string{}, lead...), entry), out)
	reads := append([]string{p.Dir}, pluginReadPaths(id, p.Probe.Sandbox.Read, a.dataDir, p.Dir)...)
	var stage string // only used by the Linux namespace sandbox, outside the folders it hides
	if runtime.GOOS == "linux" {
		if stage, _ = os.MkdirTemp("/tmp", "chimera-stage-*"); stage != "" {
			defer os.RemoveAll(stage)
		}
	}
	// A Head that may talk to this computer's servers gets a port of its own for this run
	// (CHIMERA_PORT), and never reaches Chimera's own interface or hub; a "local-ports" Head
	// reaches nothing else but the ports it names.
	var nw pluginNet
	port := 0
	if p.Manifest.Network != "" {
		nw.Local, nw.Deny = true, a.ownPorts()
		if port, err = takeHeadPort(nw.Deny); err != nil {
			return pluginRunResult{Error: "Couldn't find a free port for the " + id + " Head: " + err.Error(), Retryable: true}
		}
		defer releaseHeadPort(port)
		if p.Manifest.Network == "local-ports" {
			nw.Only = append([]int{port}, p.Manifest.LocalPorts...)
		}
		a.comfyPorts(p, comfy, &nw)
	}
	// Chimera's own data folder (its network token, chats, the hub's ledger) is hidden from the
	// plugin wherever it lives, apart from the step's run folder and the plugin's cache inside it.
	argv, how, ok := pluginSandboxed(interp, args, reads, []string{runDir, cache}, []string{a.dataDir}, stage, nw, p.Manifest.GPU)
	if !ok && a.config().UnsandboxedHeads {
		// Windows (no sandbox Chimera trusts): the owner chose to run Heads anyway. Head code is
		// theirs — installed by hand, never received over the network — so what the sandbox would
		// have guarded against is a hostile input abusing a Head. Say so plainly in the log.
		argv, how, ok = append([]string{interp}, args...), "UNSANDBOXED: this computer can't sandbox Heads and its owner chose to run them anyway", true
	}
	if !ok {
		return pluginRunResult{Error: name + " can't sandbox Heads" + inBrackets(firstOf(bwrapStuck(), "it needs macOS, or bwrap or unshare on Linux; on Windows, allow unsandboxed Heads in Settings")) + ".", Retryable: true}
	}

	cctx, cancel := context.WithTimeout(ctx, time.Duration(p.Manifest.TimeoutS)*time.Second)
	defer cancel()
	if comfy == nil && p.Manifest.Network != "" { // it may put jobs into a ComfyUI of the person's own (gpu_letgo.go)
		was, itsOwn := comfyQueued(cctx), slices.Contains(p.Manifest.Env, "COMFYUI_URL")
		h := &comfyHead{was}
		if itsOwn {
			h = a.comfyWork.begin(was)
		}
		defer func() {
			if cctx.Err() != nil && was != nil {
				a.comfyCallOff(h, itsOwn)
			}
			a.comfyWork.end(h)
		}()
	}
	cmd := exec.CommandContext(cctx, argv[0], argv[1:]...)
	cmd.Dir = runDir
	cmd.Env = pluginEnv(p.Manifest, out, cache, a.tools.Path("blender"), stepID)
	if port > 0 {
		cmd.Env = append(cmd.Env, "CHIMERA_PORT="+strconv.Itoa(port))
	}
	cmd.Env = append(append(cmd.Env, a.ollamaFor(p.Manifest)...), comfy.env()...)
	cmd.Stdin = bytes.NewReader(asciiJSON(input))
	var stdout limitedBuffer
	stdout.max = pluginOutMax
	cmd.Stdout = &stdout
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return pluginRunResult{Error: err.Error(), Retryable: true}
	}
	newProcessGroup(cmd)
	cmd.Cancel = func() error { return terminateGroup(cmd) } // let the plugin stop its own children
	cmd.WaitDelay = 20 * time.Second
	hideWindow(cmd)
	start := time.Now()
	if err := cmd.Start(); err != nil {
		return pluginRunResult{Error: "Couldn't start the Head: " + err.Error(), Retryable: true}
	}
	watch := startWatchdog(cmd, "") // it can't outlive Chimera
	mem, served := watchMemory(cmd), comfy.watchMemory()
	var errTail bytes.Buffer
	sc := bufio.NewScanner(stderr)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Bytes()
		var ev struct {
			Event    string   `json:"event"`
			Fraction *float64 `json:"fraction"`
			Message  string   `json:"message"`
		}
		if len(line) > 0 && line[0] == '{' && json.Unmarshal(line, &ev) == nil && ev.Event == "progress" {
			f := -1.0
			if ev.Fraction != nil {
				f = *ev.Fraction
			}
			if progress != nil {
				progress(truncate(ev.Message, 200), f)
			}
			continue
		}
		errTail.Write(line)
		errTail.WriteByte('\n')
		if errTail.Len() > 16<<10 {
			errTail.Next(errTail.Len() - 8<<10)
		}
	}
	werr := cmd.Wait()
	killGroup(cmd) // nothing the plugin started keeps running (or changes its output) after this
	watch.stop()
	itself, through := mem.stop(), served.stop()
	res := pluginRunResult{Seconds: round1(time.Since(start).Seconds())}
	switch {
	case itself || through:
		res.Error, res.Retryable = fmt.Sprintf("The %s plugin took more memory than %s has, so Chimera stopped it.", id, name), true
		return res
	case ctx.Err() != nil:
		res.Cancelled, res.Error = true, "cancelled"
		return res
	case cctx.Err() == context.DeadlineExceeded:
		res.Error, res.Retryable = fmt.Sprintf("The %s Head timed out after %ds.", id, p.Manifest.TimeoutS), true
		return res
	}
	if werr != nil && sandboxDidNotStart(errTail.String()) {
		res.Error, res.Retryable = "Couldn't start the sandbox on "+name+".", true
		return res
	}
	var po pluginOutput
	jerr := json.Unmarshal(lastJSONLine(stdout.Bytes()), &po)
	code := 0
	var ee *exec.ExitError
	if errors.As(werr, &ee) {
		code = ee.ExitCode()
	}
	if jerr != nil || !po.OK || werr != nil {
		msg := strings.TrimSpace(po.Error)
		if msg == "" {
			msg = fmt.Sprintf("The %s Head stopped (exit code %d). %s", id, code, strings.TrimSpace(tail(errTail.String(), 300)))
		}
		res.Error = msg
		res.Retryable = po.Retryable || code == 3 || (jerr != nil && code != 2)
		comfy.explain(&res)
		return res
	}
	res.Summary = strings.TrimSpace(po.Summary)
	files, ferr := []StepFile(nil), errors.New("the plugin put something else in the place of its output folder")
	if resolved(out) == outIs { // with a link there, Chimera would take files the plugin itself may not read
		files, ferr = collectPluginFiles(out, po)
	}
	if ferr != nil {
		res.Error = ferr.Error()
		return res
	}
	res.OK, res.Files = true, files
	log.Printf("plugin %s finished in %.1fs (%s)", id, res.Seconds, how)
	return res
}

// asciiJSON is JSON with every character outside ASCII written as its number. On Windows a Head's Python reads its job
// in the PC's own code page: an accent would come out as other letters, or end the read. Written so, it's the same in any.
func asciiJSON(b []byte) []byte {
	var out []byte
	for {
		i := bytes.IndexFunc(b, func(r rune) bool { return r >= utf8.RuneSelf })
		if i < 0 {
			if out == nil {
				return b
			}
			return append(out, b...)
		}
		out = append(out, b[:i]...)
		r, n := utf8.DecodeRune(b[i:])
		for _, u := range utf16.Encode([]rune{r}) {
			out = fmt.Appendf(out, `\u%04x`, u)
		}
		b = b[i+n:]
	}
}

// collectPluginFiles reads the files a plugin listed (or everything it wrote
// to its output folder) from disk, never trusting paths outside that folder.
func collectPluginFiles(out string, po pluginOutput) ([]StepFile, error) {
	var names []string
	for _, f := range po.Files {
		rel := f.Path
		if rel == "" {
			rel = f.Name
		}
		if rel != "" {
			names = append(names, rel)
		}
	}
	if len(names) == 0 {
		entries, _ := os.ReadDir(out)
		for _, e := range entries {
			if e.Type().IsRegular() && !strings.HasPrefix(e.Name(), ".") {
				names = append(names, e.Name())
			}
		}
	}
	realOut, err := filepath.EvalSymlinks(out)
	if err != nil {
		return nil, err
	}
	var files []StepFile
	total := 0
	for _, rel := range names {
		p := filepath.Join(out, filepath.Clean("/" + rel)[1:])
		if !insideDir(out, p) {
			return nil, fmt.Errorf("the Head listed a file outside its output folder: %s", rel)
		}
		// Chimera reads these files outside the sandbox: a symlinked folder in the output
		// must not carry a file from somewhere the plugin itself was not allowed to read.
		rp, err := filepath.EvalSymlinks(p)
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("the Head didn't write %s", rel)
		}
		if err != nil || !insideDir(realOut, rp) {
			return nil, fmt.Errorf("the Head listed a file outside its output folder: %s", rel)
		}
		p = rp
		fi, err := os.Lstat(p)
		if err != nil || !fi.Mode().IsRegular() {
			return nil, fmt.Errorf("the Head didn't write %s", rel)
		}
		if fi.Size() > pluginFileMax {
			return nil, fmt.Errorf("%s is larger than %d MB", rel, pluginFileMax>>20)
		}
		total += int(fi.Size())
		if total > pluginFilesMax {
			return nil, fmt.Errorf("the Head's files are larger than %d MB together", pluginFilesMax>>20)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(data)
		f := StepFile{Name: filepath.Base(p), MIME: sniffMIME(p, data), Bytes: len(data), SHA256: hex.EncodeToString(sum[:]), Data: data}
		f.Width, f.Height = imageSize(data)
		files = append(files, f)
	}
	return files, nil
}

func sniffMIME(name string, data []byte) string {
	t := http.DetectContentType(data)
	ext := strings.ToLower(filepath.Ext(name))
	switch {
	case ext == ".svg" && isSVG(data): // by its letters alone it's text
		return "image/svg+xml"
	case ext == ".usdz" && t == "application/zip":
		return "model/vnd.usdz+zip"
	case (ext == ".m4a" || ext == ".aac") && t == "video/mp4":
		return "audio/mp4"
	case t == "application/ogg" && ext != ".ogv":
		return "audio/ogg"
	}
	if t == "application/octet-stream" || strings.HasPrefix(t, "text/plain") {
		switch ext {
		case ".json":
			return "application/json"
		case ".glb":
			return "model/gltf-binary"
		case ".gltf":
			return "model/gltf+json"
		case ".obj":
			return "model/obj"
		case ".stl":
			return "model/stl"
		case ".ply":
			return "model/ply"
		case ".fbx":
			return "model/fbx"
		case ".blend":
			return "application/x-blender"
		case ".flac":
			return "audio/flac"
		case ".aiff", ".aif", ".aifc": // the Mac's own sound files are often AIFF-C, which isn't sniffed
			return "audio/aiff"
		case ".txt", ".md":
			return "text/plain; charset=utf-8"
		}
	}
	return t
}

// isSVG is whether a file is an SVG by how it begins: its own tag, with an XML header, comments and a doctype before it at most.
func isSVG(b []byte) bool { return svgBegins.Match(b[:min(len(b), 64<<10)]) }

var svgBegins = regexp.MustCompile(`(?is)^\x{FEFF}?\s*(?:(?:<\?xml[^>]*\?>|<!--.*?-->|<!DOCTYPE\s+svg[^>\[]*(?:\[[^\]]*\]\s*)?>)\s*)*<svg[\s/>]`)

// imageSize reads the size of a PNG, JPEG or WebP without decoding it, and the one an SVG gives itself.
func imageSize(b []byte) (int, int) {
	if isSVG(b) {
		x := svgFacts(b[:min(len(b), 64<<10)], int64(len(b)))
		return x.Width, x.Height
	}
	switch {
	case len(b) > 24 && bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) && string(b[12:16]) == "IHDR":
		return int(binary.BigEndian.Uint32(b[16:20])), int(binary.BigEndian.Uint32(b[20:24]))
	case len(b) > 4 && b[0] == 0xFF && b[1] == 0xD8:
		for i := 2; i+9 < len(b); {
			if b[i] != 0xFF {
				i++
				continue
			}
			m := b[i+1]
			if m == 0xD8 || m == 0x01 || (m >= 0xD0 && m <= 0xD7) {
				i += 2
				continue
			}
			seg := int(binary.BigEndian.Uint16(b[i+2 : i+4]))
			if m >= 0xC0 && m <= 0xCF && m != 0xC4 && m != 0xC8 && m != 0xCC {
				return int(binary.BigEndian.Uint16(b[i+7 : i+9])), int(binary.BigEndian.Uint16(b[i+5 : i+7]))
			}
			i += 2 + seg
		}
	case len(b) > 30 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		switch string(b[12:16]) {
		case "VP8X":
			return 1 + (int(b[24]) | int(b[25])<<8 | int(b[26])<<16), 1 + (int(b[27]) | int(b[28])<<8 | int(b[29])<<16)
		case "VP8L":
			v := binary.LittleEndian.Uint32(b[21:25])
			return int(v&0x3FFF) + 1, int((v>>14)&0x3FFF) + 1
		case "VP8 ":
			return int(binary.LittleEndian.Uint16(b[26:28]) & 0x3FFF), int(binary.LittleEndian.Uint16(b[28:30]) & 0x3FFF)
		}
	}
	return 0, 0
}

type limitedBuffer struct {
	bytes.Buffer
	max  int
	over bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.Len()+len(p) > l.max {
		l.over = true
		return len(p), nil // keep draining so the plugin doesn't block
	}
	return l.Buffer.Write(p)
}

// ReadFrom has io.Copy, which os/exec reads a program with, go through Write: the buffer's own would take everything.
func (l *limitedBuffer) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{l}, r)
}

var _ io.Writer = (*limitedBuffer)(nil)

// ---------- the plugin sandbox ----------

// pluginSandboxed is sandboxed() for a plugin: the same protection, plus the
// folders the plugin reads (its own folder and the runtime its probe named)
// and the folders it may write.
// nw.Local lets the plugin reach servers on this computer only (a Head wrapping
// ComfyUI or a 3D model server); the internet stays blocked on macOS, and on
// Linux the network namespace is shared, so the log says so. gpu (a Head whose
// plugin.json says "gpu": true) lets it use an NVIDIA card on Linux, where
// bubblewrap's own /dev has none (a Mac's GPU needs nothing more).
func pluginSandboxed(name string, args, reads, writes, hide []string, stage string, nw pluginNet, gpu bool) (argv []string, how string, ok bool) {
	switch sandboxOS {
	case "darwin":
		return macPluginSandbox(name, args, reads, writes, hide, nw)
	case "linux":
		return linuxPluginSandbox(name, args, reads, writes, hide, stage, nw.Local, gpu)
	default:
		return nil, "", false
	}
}

// pluginReadPaths keeps the folders a probe asked to read that are specific and outside
// Chimera's own data: not /, a home folder or a folder above one (/Users, /home), which would
// undo the sandbox, and nothing in the data folder except inside the plugin's own folder.
func pluginReadPaths(id string, paths []string, dataDir, own string) []string {
	broad := []string{"/Users", "/Volumes", "/home", "/root", "/private/var/root"}
	if h := realHome(); h != "" {
		broad = append(broad, h, resolved(h))
	}
	data, mine := existingPaths([]string{dataDir}), existingPaths([]string{own})
	in := func(q string, dirs []string) bool {
		for _, d := range dirs {
			if q == d || insideDir(d, q) {
				return true
			}
		}
		return false
	}
	var out []string
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" || !filepath.IsAbs(p) {
			continue
		}
		why := ""
		for _, q := range []string{filepath.Clean(p), resolved(p)} {
			parent := filepath.Dir(q)
			for _, b := range broad {
				if q == "/" || q == b || insideDir(q, b) || parent == "/Users" || parent == "/home" {
					why = "too broad"
				}
			}
			if why == "" && in(q, data) && !in(q, mine) {
				why = "inside Chimera's data folder"
			}
		}
		if why != "" {
			log.Printf("plugins: %s: not letting it read %s (%s)", id, p, why)
			continue
		}
		out = append(out, p)
	}
	return out
}

// existingPaths returns each path and its resolved form, skipping relative and missing ones.
func existingPaths(paths []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" || !filepath.IsAbs(p) {
			continue
		}
		if _, err := os.Stat(p); err != nil {
			continue
		}
		for _, q := range []string{filepath.Clean(p), resolved(p)} {
			if !seen[q] {
				seen[q] = true
				out = append(out, q)
			}
		}
	}
	return out
}

func resolved(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// toolHome is the folder a program's own files live in (its .app bundle, or
// the prefix above bin/), which may sit in a home folder. Of /bin itself it's
// that: the whole disk is no program's.
func toolHome(name string) string {
	dir := filepath.Dir(resolved(name))
	if i := strings.Index(dir, ".app/"); i >= 0 {
		return dir[:i+4]
	}
	if up := filepath.Dir(dir); filepath.Base(dir) == "bin" && up != filepath.Dir(up) {
		return up
	}
	return dir
}

// ancestors lists the folders above each path (not "/"), each once.
func ancestors(paths []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range paths {
		for d := filepath.Dir(p); d != "/" && d != "." && d != ""; d = filepath.Dir(d) {
			if !seen[d] {
				seen[d] = true
				out = append(out, d)
			}
		}
	}
	return out
}

// pluginNet is the network a Head's sandbox lets it use.
type pluginNet struct {
	Local bool  // servers on this computer (never the internet)
	Only  []int // with Local: just these ports on it ("local-ports": the run's own first), no Unix sockets
	Deny  []int // never these ports, whatever else is allowed: Chimera's own interface and hub
}

// netRules is the network part of a Head's macOS sandbox profile. Later rules win, so the
// ports that are never allowed come after the ones that are.
func (nw pluginNet) netRules() string {
	if !nw.Local {
		return "\n(deny network*)"
	}
	var b strings.Builder
	b.WriteString("\n(deny network*)")
	// What it may call is told apart from what it may listen on: a rule for the near end of a
	// connection ("local ip") also holds for one going out, wherever that one goes, so given for
	// everything it let a Head on the internet.
	if len(nw.Only) == 0 { // servers on this computer only; the internet stays off
		b.WriteString("\n(allow network-outbound (remote ip \"localhost:*\"))\n(allow network-bind network-inbound (local ip \"localhost:*\"))\n(allow network* (remote unix-socket))")
	} else {
		// The run's own port: its servers listen there and it talks to them. The others:
		// servers it talks to, never listens on.
		fmt.Fprintf(&b, "\n(allow network-bind network-inbound (local ip \"localhost:%d\"))\n(allow network-outbound (remote ip \"localhost:%d\"))", nw.Only[0], nw.Only[0])
		seen := map[int]bool{nw.Only[0]: true}
		for _, p := range nw.Only[1:] {
			if !seen[p] {
				seen[p] = true
				fmt.Fprintf(&b, "\n(allow network-outbound (remote ip \"localhost:%d\"))", p)
			}
		}
	}
	if len(nw.Deny) > 0 {
		// (By the same operations as above: a rule for network* gives way to one for a kind of it.)
		b.WriteString("\n(deny network-outbound")
		for _, p := range nw.Deny {
			fmt.Fprintf(&b, " (remote ip \"localhost:%d\")", p)
		}
		b.WriteString(")\n(deny network-bind network-inbound")
		for _, p := range nw.Deny {
			fmt.Fprintf(&b, " (local ip \"localhost:%d\")", p)
		}
		b.WriteString(")")
	}
	if len(nw.Only) > 0 {
		b.WriteString("\n(deny network* (remote unix-socket))")
	}
	return b.String()
}

func macPluginSandboxProfile(name string, reads, writes, hide []string, nw pluginNet) string {
	w := existingPaths(writes)
	hd := existingPaths(hide)
	r := existingPaths(append(append(append([]string{}, reads...), toolHome(name)), writes...))
	rule := func(verb, kind string, ps []string, extra string) string {
		if len(ps) == 0 && extra == "" {
			return "" // a rule with no filter would apply to every path
		}
		var b strings.Builder
		fmt.Fprintf(&b, "\n(%s", verb)
		for _, p := range ps {
			fmt.Fprintf(&b, " (%s %s)", kind, sbplQuote(p))
		}
		return b.String() + extra + ")"
	}
	// Later rules win. The home folders are hidden, then what the plugin reads is allowed. Chimera's
	// data folder is hidden after that, so a folder the plugin reads can't contain it, and only the
	// plugin's own folder, the step's run folder and the cache inside it are allowed back.
	// The folders above the allowed ones may be stat-ed but not listed or read: resolving a path
	// (realpath) needs that, and Metal crashes when it can't resolve where it caches GPU kernels.
	profile := `(version 1)
(allow default)` + nw.netRules() + `
(deny mach-lookup (global-name "com.apple.sysmond") ` + macFontWindow + `)` + macOthersShut + `
(deny file-read* (subpath "/Users") (subpath "/Volumes") (subpath "/private/var/root"))` +
		rule("allow file-read*", "subpath", r, "") +
		rule("deny file-read*", "subpath", hd, "") +
		rule("allow file-read*", "subpath", within(r, hd), "") +
		rule("allow file-read-metadata", "literal", ancestors(r), "") +
		"\n(deny file-write*)" +
		rule("allow file-write*", "subpath", w, ` (subpath "/private/var/folders") (subpath "/private/tmp") (literal "/dev/null") (regex #"^/dev/tty") (regex #"^/dev/fd/")`)
	if len(hd) > 0 { // a hidden folder in a temp folder isn't writable either, except the run and cache
		profile += rule("deny file-write*", "subpath", hd, "") + rule("allow file-write*", "subpath", w, "")
	}
	return profile
}

// sandboxHow is the one-line description of the sandbox that goes in the log.
func sandboxHow(localNet bool) string {
	return sandboxHowNet(pluginNet{Local: localNet})
}

func sandboxHowNet(nw pluginNet) string {
	if nw.Local && len(nw.Only) > 0 && runtime.GOOS != "linux" {
		ports := make([]string, len(nw.Only))
		for i, p := range nw.Only {
			ports[i] = strconv.Itoa(p)
		}
		return "sandboxed: this computer's ports " + strings.Join(ports, " and ") + " only (the first its own), no internet, home folder hidden except the plugin's own folders"
	}
	if nw.Local {
		if runtime.GOOS == "linux" {
			return "sandboxed: network shared (Head talks to a local server; on Linux that means any network), home folder hidden except the plugin's own folders"
		}
		return "sandboxed: this computer's servers only, no internet, home folder hidden except the plugin's own folders"
	}
	return "sandboxed: no network, home folder hidden except the plugin's own folders"
}

// within returns the paths that lie inside one of dirs.
func within(paths, dirs []string) []string {
	var out []string
	for _, p := range paths {
		for _, d := range dirs {
			if insideDir(d, p) {
				out = append(out, p)
				break
			}
		}
	}
	return out
}

// outside returns the paths that lie inside none of dirs.
func outside(paths, dirs []string) []string {
	in := map[string]bool{}
	for _, p := range within(paths, dirs) {
		in[p] = true
	}
	var out []string
	for _, p := range paths {
		if !in[p] {
			out = append(out, p)
		}
	}
	return out
}

func macPluginSandbox(name string, args, reads, writes, hide []string, nw pluginNet) ([]string, string, bool) {
	p, err := exec.LookPath("sandbox-exec")
	if err != nil {
		return nil, "", false
	}
	profile := macPluginSandboxProfile(name, reads, writes, hide, nw)
	return append([]string{p, "-p", profile, name}, args...), sandboxHowNet(nw), true
}

// ---------- a Head's own port ----------

// headPorts are the ports handed to running Heads (CHIMERA_PORT), so two at once never share one.
var headPorts = struct {
	sync.Mutex
	used map[int]bool
}{used: map[int]bool{}}

// takeHeadPort finds a free port on this computer for one run of a Head: one nothing listens
// on now, no other running Head has, and not one of deny. releaseHeadPort gives it back.
func takeHeadPort(deny []int) (int, error) {
	for range 50 {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return 0, err
		}
		port := ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		headPorts.Lock()
		if !headPorts.used[port] && !slices.Contains(deny, port) {
			headPorts.used[port] = true
			headPorts.Unlock()
			return port, nil
		}
		headPorts.Unlock()
	}
	return 0, errors.New("every port tried was taken")
}

func releaseHeadPort(port int) {
	headPorts.Lock()
	delete(headPorts.used, port)
	headPorts.Unlock()
}

// ownPorts are Chimera's own ports, which no Head may reach: the interface (the first free
// port from 7470 up, or from --ui-port up) and the hub (7480, or the one set in Settings).
func (a *App) ownPorts() []int {
	var out []int
	add := func(p int) {
		if p > 0 && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	for _, base := range []int{defaultUIPort, a.uiPort} {
		if base > 0 {
			for p := base; p <= base+4; p++ {
				add(p)
			}
		}
	}
	add(defaultHubPort)
	add(a.hubPortFlag)
	add(a.config().HostPort)
	return out
}

// bwrapArgs runs name under bubblewrap: no network, the home folders and /tmp empty, the
// folders the plugin reads (r) bound back read-only and the ones it writes (w) read-write, and
// Chimera's data folder (hd) hidden even inside a folder it reads. gpu passes the NVIDIA card's
// device nodes in (nvidiaNodes).
func bwrapArgs(bwrap, name string, args, r, w, hd []string, localNet, gpu bool) []string {
	argv := []string{bwrap, "--unshare-all", "--die-with-parent", "--new-session"}
	if localNet { // keep this computer's network so the Head can reach its local server
		argv = append(argv, "--share-net")
	}
	argv = append(argv, "--ro-bind", "/", "/", "--dev", "/dev")
	if gpu {
		for _, n := range nvidiaNodes() {
			argv = append(argv, "--dev-bind", n, n)
		}
	}
	argv = append(argv, "--proc", "/proc",
		"--tmpfs", "/home", "--tmpfs", "/root", "--tmpfs", "/tmp")
	if home := realHome(); home != "" && home != "/home" && home != "/root" {
		argv = append(argv, "--tmpfs", home)
	}
	// Mounts apply in order: the folders the plugin reads, then the links on the way to them
	// made again (sandboxLinks), then Chimera's data folder hidden (a folder it reads may contain
	// it), then what it needs inside the data folder bound back.
	links, reads := sandboxLinks(outside(r, hd))
	links, inData := programLinks(name, []string{"/home", "/root", "/tmp", realHome()}, r, links, hd)
	for _, d := range reads {
		argv = append(argv, "--ro-bind", d, d)
	}
	for _, l := range links {
		argv = append(argv, "--symlink", l[0], l[1])
	}
	for _, d := range hd {
		argv = append(argv, "--tmpfs", d)
	}
	for _, d := range within(r, hd) {
		argv = append(argv, "--ro-bind", d, d)
	}
	for _, l := range inData {
		argv = append(argv, "--symlink", l[0], l[1])
	}
	for _, d := range w {
		argv = append(argv, "--bind", d, d)
	}
	argv = append(argv, "--chdir", w[0], "--")
	return append(argv, append([]string{name}, args...)...)
}

// sandboxLinks makes the links on the way to the folders a plugin reads (r) again inside the
// sandbox, where the home folders and /tmp start empty: bubblewrap binds a folder at its path and
// makes the folders above it plain ones, so a link above it became a folder holding only what was
// bound. On FX4 (Dec 3) the 3D Head's venv named its Python by uv's minor-version link,
// ~/.local/share/uv/python/cpython-3.11-linux-x86_64-gnu, which pointed at cpython-3.11.17-…; bound
// as a path through it, bin/ was all the link's folder held, so Python found no standard library
// and stopped. Each such link is made again, pointing where it points (relative, so it reads the
// same before and after bubblewrap moves into the sandbox's root), and a folder read through one is
// bound by its real path instead. A link inside a folder bound whole, or outside the emptied
// folders, is there as it is. Returns the links (target, where) and the folders to bind.
func sandboxLinks(r []string) (links [][2]string, reads []string) {
	var empty []string
	for _, d := range []string{"/home", "/root", "/tmp", realHome()} {
		if d != "" && d != "/" {
			empty = append(empty, d, resolved(d))
		}
	}
	in := func(p string, dirs []string) bool {
		for _, d := range dirs {
			if p == d || insideDir(d, p) {
				return true
			}
		}
		return false
	}
	var bound []string
	for _, d := range r {
		bound = append(bound, d, resolved(d))
	}
	held := func(link string) bool { // inside a folder bound whole, which holds the link itself
		for _, d := range bound {
			if d != link && insideDir(d, link) {
				return true
			}
		}
		return false
	}
	made := map[string]bool{}
	for _, p := range r {
		through := false
		for _, l := range linksOnTheWay(p) {
			link, real := l[0], l[1]
			if !in(link, empty) || slices.Contains(empty, link) {
				continue
			}
			through = true
			if held(link) || made[link] {
				continue
			}
			made[link] = true
			to, err := filepath.Rel(filepath.Dir(link), real)
			if err != nil {
				to = real
			}
			links = append(links, [2]string{to, link})
		}
		if through {
			p = resolved(p)
		}
		if !slices.Contains(reads, p) {
			reads = append(reads, p)
		}
	}
	return links, reads
}

// programLinks adds the links between a program's name and its file that lie in a folder which starts empty in there
// (empty), and in none that's bound: a venv's python leads to ~/.local/bin/python3.12, and that one into uv's folder. It
// has to be started by its name, or a venv's python finds nothing that was installed in it. Those in a folder that's
// hidden after the others are made come apart.
func programLinks(name string, empty, bound []string, links [][2]string, hide []string) (all, inHidden [][2]string) {
	in := func(p string, dirs []string) bool {
		return slices.ContainsFunc(dirs, func(d string) bool { return d != "" && d != "/" && (insideDir(d, p) || insideDir(resolved(d), p)) })
	}
	at, rest := "/", strings.Split(strings.Trim(filepath.Clean(name), "/"), "/")
	for n := 0; len(rest) > 0 && n < 40; {
		next := filepath.Join(at, rest[0])
		rest = rest[1:]
		to, err := os.Readlink(next)
		if err != nil {
			at = next
			continue
		}
		n++
		if !filepath.IsAbs(to) {
			to = filepath.Join(at, to)
		}
		made := func(l [2]string) bool { return l[1] == next }
		if in(next, empty) && !in(next, bound) && !slices.ContainsFunc(links, made) && !slices.ContainsFunc(inHidden, made) {
			from, err := filepath.Rel(filepath.Dir(next), to)
			if err != nil {
				from = to
			}
			if in(next, hide) {
				inHidden = append(inHidden, [2]string{from, next})
			} else {
				links = append(links, [2]string{from, next})
			}
		}
		at, rest = "/", append(strings.Split(strings.Trim(to, "/"), "/"), rest...)
	}
	return links, inHidden
}

// linksOnTheWay are the links met on the way to p, each with the real path it leads to.
func linksOnTheWay(p string) [][2]string {
	var out [][2]string
	cur, rest := "/", strings.Split(strings.Trim(filepath.Clean(p), "/"), "/")
	for len(rest) > 0 && rest[0] != "" && len(out) < 40 {
		next := filepath.Join(cur, rest[0])
		rest = rest[1:]
		fi, err := os.Lstat(next)
		if err != nil {
			break
		}
		if fi.Mode()&os.ModeSymlink == 0 {
			cur = next
			continue
		}
		real, err := filepath.EvalSymlinks(next)
		if err != nil {
			break
		}
		out = append(out, [2]string{next, real})
		cur = real
	}
	return out
}

// devDir is where the device nodes are (tests point it elsewhere).
var devDir = "/dev"

// nvidiaNodes are the NVIDIA driver's device nodes here that exist (nothing inside the sandbox can
// make them): each card's, and the control, memory and mode-setting ones CUDA opens. Checked on
// FX4 (Dec 3, Ubuntu 26.04, driver 620): with these in a bubblewrap sandbox nvidia-smi sees the
// card and PyTorch runs on it; /dev/nvidia-caps isn't needed, and /dev/dri isn't for CUDA (it opens
// only while someone is logged in at the screen).
func nvidiaNodes() []string {
	cards, _ := filepath.Glob(filepath.Join(devDir, "nvidia[0-9]*"))
	var out []string
	for _, p := range append(cards, filepath.Join(devDir, "nvidiactl"), filepath.Join(devDir, "nvidia-uvm"),
		filepath.Join(devDir, "nvidia-uvm-tools"), filepath.Join(devDir, "nvidia-modeset")) {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			out = append(out, p)
		}
	}
	return out
}

func linuxPluginSandbox(name string, args, reads, writes, hide []string, stage string, localNet, gpu bool) ([]string, string, bool) {
	r := existingPaths(append(append([]string{}, reads...), toolHome(name)))
	w := existingPaths(writes)
	hd := existingPaths(hide)
	fencesAgain()
	if p, _ := tryBwrap.here(fenceKept); p != "" && len(w) > 0 {
		how := sandboxHow(localNet)
		if gpu && len(nvidiaNodes()) > 0 {
			how += ", with the NVIDIA card"
		}
		return bwrapArgs(p, name, args, r, w, hd, localNet, gpu), how, true
	}
	// A user + mount + network namespace: no network, the home folders hidden
	// behind empty mounts, and the folders the plugin needs bound back in
	// (through a staging folder, since they live under the hidden ones).
	if p, _ := tryUnshare.here(fenceKept); p != "" && stage != "" {
		sq := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
		var b strings.Builder
		b.WriteString("mount --make-rprivate / 2>/dev/null || true; ")
		homes := existingPaths([]string{"/home", "/root", realHome()})
		links, reads := sandboxLinks(outside(r, hd)) // (as in bwrapArgs)
		links, dataLinks := programLinks(name, homes, r, links, hd)
		r = append(reads, within(r, hd)...)
		makeLinks := func(links [][2]string) {
			for _, l := range links { // (one in /tmp is there: it isn't hidden here)
				fmt.Fprintf(&b, "[ -L %s ] || { mkdir -p %s && ln -s %s %s; } || exit 97; ", sq(l[1]), sq(filepath.Dir(l[1])), sq(l[0]), sq(l[1]))
			}
		}
		// Only what lies in a folder about to be hidden needs binding back in; the rest stays visible.
		keep := within(append(append([]string{}, r...), w...), append(append([]string{}, homes...), hd...))
		// make a mount point of the right kind (folder or file) at path
		point := func(path string, dir bool) string {
			if dir {
				return "mkdir -p " + sq(path)
			}
			return "mkdir -p " + sq(filepath.Dir(path)) + " && touch " + sq(path)
		}
		isDir := make([]bool, len(keep))
		for i, d := range keep {
			fi, err := os.Stat(d)
			isDir[i] = err == nil && fi.IsDir()
			fmt.Fprintf(&b, "%s && mount --bind %s %s/%d || exit 97; ", point(fmt.Sprintf("%s/%d", stage, i), isDir[i]), sq(d), sq(stage), i)
		}
		hideAll := func(dirs []string, must bool) {
			var qs []string
			for _, d := range dirs {
				qs = append(qs, sq(d))
			}
			if len(qs) == 0 {
				return
			}
			if must { // if hiding fails, the plugin doesn't run
				b.WriteString("for d in " + strings.Join(qs, " ") + "; do [ ! -d \"$d\" ] || mount -t tmpfs tmpfs \"$d\" || exit 97; done; ")
			} else {
				b.WriteString("for d in " + strings.Join(qs, " ") + "; do [ -d \"$d\" ] && mount -t tmpfs tmpfs \"$d\" 2>/dev/null; done; ")
			}
		}
		inData := map[string]bool{}
		for _, d := range within(keep, hd) {
			inData[d] = true
		}
		bindBack := func(inside bool) {
			for i, d := range keep {
				if inData[d] == inside {
					fmt.Fprintf(&b, "%s && mount --bind %s/%d %s || exit 97; ", point(d, isDir[i]), sq(stage), i, sq(d))
				}
			}
		}
		// Mounts apply in order: the home folders hidden, the folders the plugin reads in them bound
		// back, then Chimera's data folder hidden (a folder it reads may contain it), then what it
		// needs inside the data folder bound back.
		hideAll(homes, false)
		bindBack(false)
		makeLinks(links)
		hideAll(hd, true)
		bindBack(true)
		makeLinks(dataLinks)
		for _, d := range within(r, append(append([]string{}, homes...), hd...)) {
			fmt.Fprintf(&b, "mount -o remount,bind,ro %s 2>/dev/null || true; ", sq(d))
		}
		b.WriteString(`exec "$@"`)
		flags := "-rnm"
		if localNet {
			flags = "-rm" // keep the network namespace so the Head can reach its local server
		}
		argv := []string{p, flags, "--", "/bin/sh", "-c", b.String(), "chimera-sandbox", name}
		return append(argv, args...), sandboxHow(localNet), true
	}
	return nil, "", false
}
