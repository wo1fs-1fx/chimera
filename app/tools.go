package main

// Detects the "tools" a computer has beyond plain chat: models with vision,
// audio, image generation or embeddings in Ollama, and apps like Blender,
// ComfyUI (images, video, 3D meshes, audio), ffmpeg, Whisper and Python.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

type ToolInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Label    string `json:"label,omitempty"` // short "best for" tag when present
	Have     bool   `json:"have"`
	Via      string `json:"via,omitempty"`
	Note     string `json:"note,omitempty"`
	Lendable bool   `json:"lendable"`
	GetURL   string `json:"get_url,omitempty"`
	Path     string `json:"-"`
	Version  string `json:"-"` // "Blender 5.2.2", "Python 3.13.12" (blender and python only)
}

type ToolScanner struct {
	app     *App
	mu      sync.Mutex
	ext     map[string]ToolInfo         // apps found on disk / running
	plugins map[string]*installedPlugin // plugins installed here (see plugins.go)
	last    time.Time
	kick    chan struct{}
}

func NewToolScanner(app *App) *ToolScanner {
	return &ToolScanner{app: app, ext: map[string]ToolInfo{}, plugins: map[string]*installedPlugin{}, kick: make(chan struct{}, 1)}
}

func (t *ToolScanner) Kick() {
	select {
	case t.kick <- struct{}{}:
	default:
	}
}

func (t *ToolScanner) loop() {
	for {
		t.scan()
		select {
		case <-t.app.quit:
			return
		case <-time.After(60 * time.Second):
		case <-t.kick:
		}
	}
}

func (t *ToolScanner) scan() {
	found := map[string]ToolInfo{}
	if p, v := findBlender(); p != "" {
		found["blender"] = ToolInfo{ID: "blender", Name: "Blender", Have: true, Via: v, Path: p, Version: v}
	}
	for id, info := range scanComfy() {
		found[id] = info
	}
	if p := findBinary([]string{"ffmpeg"}, []string{"/opt/homebrew/bin/ffmpeg", "/usr/local/bin/ffmpeg"}); p != "" {
		found["ffmpeg"] = ToolInfo{ID: "ffmpeg", Name: "ffmpeg", Have: true, Via: filepath.Base(p), Path: p}
	}
	if p := findBinary([]string{"whisper-cli", "whisper-cpp", "mlx_whisper", "whisper"}, []string{"/opt/homebrew/bin/whisper-cli", "/opt/homebrew/bin/whisper-cpp"}); p != "" {
		found["whisper"] = ToolInfo{ID: "whisper", Name: "Speech to text", Have: true, Via: filepath.Base(p), Path: p}
	}
	if p := findBinary([]string{"piper", "kokoro-tts"}, nil); p != "" {
		found["tts"] = ToolInfo{ID: "tts", Name: "Text to speech", Have: true, Via: filepath.Base(p), Path: p}
	}
	if p := findPython(); p != "" {
		found["python"] = ToolInfo{ID: "python", Name: "Python", Have: true, Via: p, Path: p,
			Version: strings.TrimSpace(runOut(5*time.Second, p, "--version"))}
	}
	t.mu.Lock()
	changed := len(found) != len(t.ext)
	for k, v := range found {
		if old, ok := t.ext[k]; !ok || old.Via != v.Via {
			changed = true
		}
	}
	t.ext = found
	t.last = time.Now()
	t.mu.Unlock()
	// Plugins last: their probes use the Python and Blender found above.
	plugins := t.scanPlugins()
	t.mu.Lock()
	if len(plugins) != len(t.plugins) {
		changed = true
	}
	for id, p := range plugins {
		if old, ok := t.plugins[id]; !ok || old.Probe.Have != p.Probe.Have || old.Manifest.Version != p.Manifest.Version || old.Err != p.Err {
			changed = true
		}
	}
	t.plugins = plugins
	t.mu.Unlock()
	if changed {
		t.app.notify()
	}
	// Ollama may have started answering while this scan probed a Head that failed for want
	// of it: the monitor's word (OllamaAnswers) came before the Head was stored, so scan again.
	if t.waitingForOllama() {
		t.Kick()
	}
}

// OllamaAnswers is told by the Ollama monitor when this computer's Ollama starts answering:
// once Chimera has started it (after every start, on a computer where Chimera starts
// Ollama itself, the Heads' first probes have run before that), or when it comes back. A
// scan then asks again the Heads whose probe failed while it wasn't answering; every other
// Head keeps its probe, so a blip asks again only what failed during it.
func (t *ToolScanner) OllamaAnswers() {
	if t.waitingForOllama() {
		t.Kick()
	}
}

// waitingForOllama says whether a Head here last failed its probe while Ollama wasn't
// answering, and Ollama answers now.
func (t *ToolScanner) waitingForOllama() bool {
	if !t.ollamaAnswering() {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, p := range t.plugins {
		if p.failedWithoutOllama() {
			return true
		}
	}
	return false
}

// ollamaUpSince is when this computer's Ollama was last seen to start answering: zero while
// it isn't (or there's no monitor, in tests).
func (t *ToolScanner) ollamaUpSince() time.Time {
	if t.app == nil || t.app.ollama == nil {
		return time.Time{}
	}
	return t.app.ollama.UpSince()
}

func (t *ToolScanner) ollamaAnswering() bool { return !t.ollamaUpSince().IsZero() }

// refreshBlender looks for Blender now, rather than at the next scan: an install has just put
// one in place.
func (t *ToolScanner) refreshBlender() {
	p, v := findBlender()
	t.mu.Lock()
	defer t.mu.Unlock()
	if p != "" {
		t.ext["blender"] = ToolInfo{ID: "blender", Name: "Blender", Have: true, Via: v, Path: p, Version: v}
	}
}

// useBlender makes Chimera use a Blender an install has just put in place and checked, until
// the next look finds one (tests on a Mac stand in for a PC's).
func (t *ToolScanner) useBlender(p, version string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ext["blender"] = ToolInfo{ID: "blender", Name: "Blender", Have: true, Via: version, Path: p, Version: version}
}

// reprobeNotReady asks the Heads that couldn't run here again, now that something they need
// (Blender, say) is in place.
func (t *ToolScanner) reprobeNotReady() {
	for _, p := range t.installed() {
		if !p.Probe.Have {
			_, _ = t.refreshPlugin(p.Dir)
		}
	}
}

// refreshPython looks for a Python now, rather than at the next scan, when there was none:
// an install may have just put uv's in place.
func (t *ToolScanner) refreshPython() {
	if t.Path("python") != "" {
		return
	}
	if p := findPython(); p != "" {
		t.mu.Lock()
		t.ext["python"] = ToolInfo{ID: "python", Name: "Python", Have: true, Via: p, Path: p, Version: strings.TrimSpace(runOut(5*time.Second, p, "--version"))}
		t.mu.Unlock()
	}
}

func (t *ToolScanner) Path(id string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.ext[id].Path
}

// Info is what was found for an app on disk (empty if it wasn't).
func (t *ToolScanner) Info(id string) ToolInfo {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.ext[id]
}

// List merges what Ollama's models can do with the apps found on disk.
func (t *ToolScanner) List() []ToolInfo {
	models := t.app.ollama.State().Models
	byCap := func(test func(ModelInfo) bool) string {
		var names []string
		for _, m := range models {
			if test(m) {
				names = append(names, m.Name)
			}
		}
		return strings.Join(names, ", ")
	}
	t.mu.Lock()
	ext := map[string]ToolInfo{}
	for k, v := range t.ext {
		ext[k] = v
	}
	t.mu.Unlock()
	comfy := ext["comfyui"]
	isMac := runtime.GOOS == "darwin"
	ollamaModel := func(id, name, label string, test func(ModelInfo) bool, get string) ToolInfo {
		via := byCap(test)
		return ToolInfo{ID: id, Name: name, Label: label, Have: via != "", Via: via, Lendable: true, GetURL: get}
	}
	out := []ToolInfo{
		ollamaModel("vision", "Vision (understands images)", "Vision", func(m ModelInfo) bool { return m.HasCap("vision") }, ""),
		ollamaModel("audio", "Audio input", "Audio", func(m ModelInfo) bool { return m.HasCap("audio") }, ""),
		ollamaModel("coding", "Coding models", "Coding", isCoder, ""),
		ollamaModel("embeddings", "Embeddings (search)", "Embeddings", func(m ModelInfo) bool { return m.HasCap("embedding") }, ""),
	}
	img := ollamaModel("image_gen", "Image generation", "Images", func(m ModelInfo) bool { return m.HasCap("image") }, "")
	if !img.Have && comfy.Have && strings.Contains(comfy.Note, "images") {
		img.Have, img.Via = true, "ComfyUI"
	}
	if !img.Have {
		if isMac {
			img.Note = "Download x/z-image-turbo (13 GB) in Models, or run ComfyUI."
		} else {
			img.Note = "Run ComfyUI with an image model. Ollama's image models are Mac-only for now."
			img.GetURL = "https://www.comfy.org/download"
		}
	}
	out = append(out, img)
	comfyTool := func(id, name, label, word string) ToolInfo {
		ti := ToolInfo{ID: id, Name: name, Label: label, Lendable: true}
		if comfy.Have && strings.Contains(comfy.Note, word) {
			ti.Have, ti.Via = true, "ComfyUI"
		} else {
			ti.Note = "Needs ComfyUI with " + word + " nodes, running on this computer."
			ti.GetURL = "https://www.comfy.org/download"
		}
		return ti
	}
	out = append(out,
		comfyTool("video_gen", "Video generation", "Video", "video"),
		comfyTool("mesh_gen", "3D mesh generation", "3D meshes", "3D"),
		comfyTool("audio_gen", "Audio generation", "Audio generation", "audio"),
	)
	if tts, ok := ext["tts"]; ok {
		for i := range out {
			if out[i].ID == "audio_gen" && !out[i].Have {
				out[i].Have, out[i].Via, out[i].Note, out[i].GetURL = true, tts.Via, "", ""
			}
		}
	}
	blender := ext["blender"]
	blender.ID, blender.Name, blender.Label, blender.Lendable = "blender", "Blender", "Blender", true
	if !blender.Have {
		blender.GetURL = "https://www.blender.org/download/"
		blender.Note = "Install Blender to let Chimera test and build Blender scripts here."
	}
	out = append(out, blender)
	cu := ToolInfo{ID: "computer_use", Name: "Computer use", Lendable: false,
		Note: "Never lent to the network: a friend's job should never control your computer."}
	if v := byCap(func(m ModelInfo) bool { return m.HasCap("vision") && m.HasCap("tools") }); v != "" {
		cu.Have, cu.Via = true, v
	}
	out = append(out, cu)
	for _, id := range []string{"comfyui", "ffmpeg", "whisper", "python"} {
		if ti, ok := ext[id]; ok {
			ti.Lendable = id != "python"
			out = append(out, ti)
		}
	}
	lend := t.app.config().LendPlugins
	for _, p := range t.PluginInfos() {
		ti := ToolInfo{ID: "plugin:" + p.ID, Name: p.Name, Label: "Head", Have: p.Have, Lendable: lend && !p.NotLent, Note: p.Summary}
		if p.Version != "" {
			ti.Via = "Head " + p.Version
		}
		if !p.Have {
			ti.Note = "Can't run here: " + p.Note
		}
		out = append(out, ti)
	}
	return out
}

func isCoder(m ModelInfo) bool {
	n := strings.ToLower(m.Name)
	return strings.Contains(n, "coder") || strings.Contains(n, "codestral") || strings.Contains(n, "devstral") ||
		strings.Contains(n, "-coding") || strings.Contains(n, "codegemma") || strings.Contains(n, "starcoder")
}

func findBinary(names, extra []string) string {
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	for _, p := range extra {
		if fileExists(p) {
			return p
		}
	}
	return ""
}

var blenderVersion = regexp.MustCompile(`Blender (\d+\.\d+(\.\d+)?)`)

// systemApplications is where a Mac keeps its apps (tests point it elsewhere).
var systemApplications = "/Applications"

// findBlender is the Blender on the PATH when it says it's 5.0 or newer (blenderOldest: someone
// put it there, and it can do what Chimera asks of one), else the newest on this computer that
// says its version (the first one found when none does): the PATH's, the usual places', and the
// one Chimera's install put in ~/Applications or ~/chimera-tools/blender (asset_tools_blender.go).
func findBlender() (path, version string) {
	var cands []string
	home := homeDir()
	glob := func(parts ...string) {
		m, _ := filepath.Glob(filepath.Join(parts...))
		cands = append(cands, m...)
	}
	switch runtime.GOOS {
	case "darwin":
		// Versions can sit side by side ("Blender.app", "Blender 2.app", "Blender 4.2.app").
		for _, root := range []string{systemApplications, filepath.Join(home, "Applications")} {
			m, _ := filepath.Glob(filepath.Join(root, "Blender*.app"))
			for _, app := range m {
				cands = append(cands, filepath.Join(app, "Contents/MacOS/Blender"))
			}
		}
	case "windows":
		glob(os.Getenv("ProgramFiles"), "Blender Foundation", "Blender*", "blender.exe")
		glob(home, "chimera-tools", "blender", "blender-*-windows-*", "blender.exe")
	default:
		cands = []string{"/snap/bin/blender", "/usr/bin/blender", "/usr/local/bin/blender"}
		// Blender for Linux comes as a folder to unpack anywhere: where people do, and Chimera's.
		glob("/opt", "blender*", "blender")
		glob(home, "Downloads", "blender-*-linux-*", "blender")
	}
	if runtime.GOOS != "windows" {
		glob(home, "chimera-tools", "blender", "blender-*", "blender")
	}
	if p, err := exec.LookPath("blender"); err == nil {
		if app := launcherTarget(p); app != "" {
			p = app // a launcher script (Homebrew's): use the app it starts
		}
		if v := blenderVersionOf(p); v != "" && blenderAtLeast(v, blenderOldest) {
			return p, "Blender " + v
		}
		cands = append([]string{p}, cands...)
	}
	seen := map[string]bool{}
	for _, p := range cands {
		if seen[p] || !fileExists(p) {
			continue
		}
		seen[p] = true
		v := blenderVersionOf(p)
		if path == "" || v != "" && (version == "" || versionLess(version, v)) {
			path, version = p, v
		}
	}
	switch {
	case path == "":
		return "", ""
	case version == "":
		return path, "Blender"
	}
	return path, "Blender " + version
}

type blenderSeenAt struct {
	mod     time.Time
	size    int64
	version string
}

var blenderSeen sync.Map // a Blender's path → its version, while the program is the same file

// blenderVersionOf is a Blender's version ("5.2.2"; "" when it doesn't say): an app's own
// Info.plist on a Mac, else what --version prints, asked once per program.
func blenderVersionOf(p string) string {
	if i := strings.Index(p, ".app/"); i >= 0 {
		if v := bundleVersion(p[:i+4]); v != "" {
			return v
		}
	}
	fi, err := os.Stat(p)
	if err != nil {
		return ""
	}
	if v, ok := blenderSeen.Load(p); ok {
		if s := v.(blenderSeenAt); s.mod.Equal(fi.ModTime()) && s.size == fi.Size() {
			return s.version
		}
	}
	m := blenderVersion.FindStringSubmatch(runOut(8*time.Second, p, "--version"))
	if m == nil {
		return "" // asked again at the next look: it may only have been slow to start
	}
	blenderSeen.Store(p, blenderSeenAt{fi.ModTime(), fi.Size(), m[1]})
	return m[1]
}

var bundleVersionRe = regexp.MustCompile(`<key>CFBundleShortVersionString</key>\s*<string>([0-9.]+)</string>`)

// bundleVersion reads a macOS app's version from its Info.plist without starting it ("" if unknown).
func bundleVersion(app string) string {
	b, err := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if err != nil {
		return ""
	}
	if m := bundleVersionRe.FindSubmatch(b); m != nil {
		return string(m[1])
	}
	return ""
}

// findPython returns a Python 3 that actually works (not a store/installer stub).
func findPython() string {
	var cands []string
	switch runtime.GOOS {
	case "darwin":
		cands = []string{"/opt/homebrew/bin/python3", "/usr/local/bin/python3"}
		if runOut(3*time.Second, "xcode-select", "-p") != "" {
			cands = append(cands, "/usr/bin/python3") // only real when the developer tools are installed
		}
	case "windows":
		if p, err := exec.LookPath("py"); err == nil {
			if strings.HasPrefix(runOut(5*time.Second, p, "-3", "--version"), "Python 3") {
				return p
			}
		}
		cands = []string{"python3", "python"}
		// uv's own Pythons, which the picture and 3D tools' installs fetch on a PC with none
		// (asset_tools_win.go): the Heads' run.py needs one to start
		if ad := os.Getenv("APPDATA"); ad != "" {
			found, _ := filepath.Glob(filepath.Join(ad, "uv", "python", "cpython-3.*-windows-x86_64-none", "python.exe"))
			cands = append(cands, found...)
		}
	default:
		cands = []string{"python3"}
		// uv's own Pythons, which the installs fetch (asset_tools_win.go), on a PC with none
		found, _ := filepath.Glob(filepath.Join(homeDir(), ".local", "share", "uv", "python", "cpython-3.*-linux-x86_64-gnu", "bin", "python3"))
		cands = append(cands, found...)
	}
	for _, c := range cands {
		p := c
		if !filepath.IsAbs(c) {
			lp, err := exec.LookPath(c)
			if err != nil {
				continue
			}
			p = lp
		} else if !fileExists(c) {
			continue
		}
		if strings.HasPrefix(runOut(5*time.Second, p, "--version"), "Python 3") {
			return p
		}
	}
	return ""
}

// scanComfy looks for a running ComfyUI and guesses what it can make from its nodes.
func scanComfy() map[string]ToolInfo {
	out := map[string]ToolInfo{}
	c := http.Client{Timeout: 1500 * time.Millisecond, Transport: sharedTransport}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:8188/system_stats", nil)
	resp, err := c.Do(req)
	if err != nil {
		return out
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return out
	}
	req2, _ := http.NewRequestWithContext(ctx, "GET", "http://127.0.0.1:8188/object_info", nil)
	c.Timeout = 4 * time.Second
	resp2, err := c.Do(req2)
	var nodes map[string]json.RawMessage
	if err == nil {
		b, _ := io.ReadAll(io.LimitReader(resp2.Body, 64<<20))
		resp2.Body.Close()
		_ = json.Unmarshal(b, &nodes)
	}
	var can []string
	has := func(words ...string) bool {
		for name := range nodes {
			ln := strings.ToLower(name)
			for _, w := range words {
				if strings.Contains(ln, w) {
					return true
				}
			}
		}
		return false
	}
	if has("ksampler", "samplercustom") {
		can = append(can, "images")
	}
	if has("wanimagetovideo", "wanvideo", "ltxv", "hunyuanvideo", "savevideo", "savewebm", "createvideo", "cosmos") {
		can = append(can, "video")
	}
	if has("hunyuan3d", "triposr", "trellis", "saveglb", "stablefast3d") {
		can = append(can, "3D")
	}
	if has("stableaudio", "acestep", "emptylatentaudio", "saveaudio") {
		can = append(can, "audio")
	}
	out["comfyui"] = ToolInfo{ID: "comfyui", Name: "ComfyUI", Have: true, Via: "running on port 8188", Note: strings.Join(can, ", ")}
	return out
}
