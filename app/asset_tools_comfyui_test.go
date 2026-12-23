package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// newComfyInstall is newInstallRig with a stand-in ComfyUI on the stand-in GitHub and small stand-ins for the model files
// on the stand-in Hugging Face, each at the path, revision and folder of the real one.
func newComfyInstall(t *testing.T) *installRig {
	t.Helper()
	if runtime.GOOS != "darwin" || !canSandbox() {
		t.Skip("starts a stand-in ComfyUI in macOS's sandbox")
	}
	r := newInstallRig(t)
	for _, k := range []string{"CHIMERA_COMFYUI_DIR", "COMFYUI_DIR"} {
		t.Setenv(k, "")
	}
	t.Setenv("COMFYUI_URL", "http://127.0.0.1:1") // none of the person's own is running
	t.Cleanup(r.app.comfy.Stop)
	serveComfyUI(t, r, nil)
	old := comfyModels
	t.Cleanup(func() { comfyModels = old })
	comfyModels = map[string][]comfyModel{}
	r.host.mu.Lock()
	defer r.host.mu.Unlock()
	for row, ms := range old {
		for i, m := range ms {
			b := filler(40_000+1000*i, byte(len(row)*16+i))
			if same := r.host.files[m.Repo+"/"+m.Rev+"/"+m.Path]; same != nil { // two rows bring it
				b = same
			}
			r.host.files[m.Repo+"/"+m.Rev+"/"+m.Path] = b
			m.Size, m.SHA256 = int64(len(b)), sha256Hex(b)
			comfyModels[row] = append(comfyModels[row], m)
		}
	}
	return r
}

// serveComfyUI puts a ComfyUI on the stand-in GitHub: the stand-in's main.py (told what to do), and a file or two.
func serveComfyUI(t *testing.T, r *installRig, told map[string]any, more ...string) {
	t.Helper()
	main, err := os.ReadFile(filepath.Join("testdata", "fake_comfyui_main.py"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(told)
	files := map[string]string{"main.py": string(main), "standin.json": string(b), "nodes.py": "# the nodes\n", "comfy/model.py": "# a model\n", "custom_nodes/example.py.example": "# an example\n"}
	for _, f := range more {
		files[f] = "# " + f + "\n"
	}
	dir := t.TempDir()
	for n, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(n))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	old := comfyTree
	t.Cleanup(func() { comfyTree = old })
	comfyTree = treeSum(dir, nil)
	r.host.mu.Lock()
	r.host.paths["/"+comfyRepo+"/tar.gz/"+comfyCommit] = tarGz(t, "ComfyUI-"+comfyCommit, files, map[string]string{"link-out": "/etc/hosts"})
	r.host.mu.Unlock()
}

func (r *installRig) installed(t *testing.T, id string) AssetToolView {
	t.Helper()
	if err := r.app.assetTools.Install(id); err != nil {
		t.Fatal(err)
	}
	return r.waitFor(t, id, "ready", "failed", "stopped", "allow")
}

// ollamaThatSees is an Ollama with a model that reads pictures, for the 3D scene Head's probe.
func ollamaThatSees(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/api/tags":
			w.Write([]byte(`{"models": [{"name": "qwen3.5:9b"}]}`))
		case "/api/show":
			w.Write([]byte(`{"capabilities": ["completion", "vision"]}`))
		default:
			http.NotFound(w, q)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// From nothing, "3D models with textures" gets ComfyUI at its commit, a Python of its own with the pinned packages, its
// fixes for Apple's GPU, its five model files and its Head, starts it once to see that it works, and the Head can run.
// A second Install does nothing. "3D scenes from a picture" adds its own seven files to the same ComfyUI.
func TestInstallingModelsWithTextures(t *testing.T) {
	r := newComfyInstall(t)
	isolateBlender(t)
	dir := filepath.Join(r.home, "chimera-tools", "comfyui")
	v := r.view("trellis")
	if v.State != "missing" || v.Name != "3D models with textures" || v.Needs != "ComfyUI, Python 3.12 and its packages, its models (1 MB) and its Head" || v.NeedGB < 1.2 || v.NeedGB > 1.4 {
		t.Fatalf("before: %+v", v)
	}
	if !strings.Contains(v.License, "DINOv3 licence") || !strings.Contains(v.License, "MIT") || !strings.Contains(v.License, "GPL 3.0") {
		t.Errorf("its licences: %s", v.License)
	}
	if v := r.installed(t, "trellis"); v.State != "ready" || v.Needs != "" {
		t.Fatalf("after: %+v", v)
	}
	for _, f := range []string{"ComfyUI/main.py", "ComfyUI/comfy/model.py", "ComfyUI/custom_nodes/chimera_mps_fixes/__init__.py", "venv/bin/python", "venv/.chimera-packages"} {
		if !fileExists(filepath.Join(dir, filepath.FromSlash(f))) {
			t.Errorf("%s isn't there", f)
		}
	}
	if fileExists(filepath.Join(dir, "ComfyUI", "link-out")) {
		t.Error("the archive's link out of it got through")
	}
	for _, m := range comfyModels["trellis"] {
		b, _ := os.ReadFile(m.at(filepath.Join(dir, "models")))
		if sha256Hex(b) != m.SHA256 {
			t.Errorf("%s isn't where ComfyUI looks for it", m.name())
		}
	}
	logged, _ := os.ReadFile(r.log)
	py := filepath.Join(dir, "venv", "bin", "python")
	for _, want := range []string{"venv --seed --managed-python --python 3.12 " + filepath.Join(dir, "venv"), "pip install --python " + py + " -r " + filepath.Join(dir, ".chimera-requirements.txt")} {
		if !strings.Contains(string(logged), want) {
			t.Errorf("uv wasn't asked %q:\n%s", want, logged)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".chimera-requirements.txt")); string(b) != comfyLockMac {
		t.Error("the packages aren't the pinned list")
	}
	p := r.app.tools.Plugin("trellis-3d")
	if p == nil || !p.Probe.Have || !p.Probe.ComfyUI {
		t.Fatalf("its Head: %+v", p)
	}
	if reads := p.Probe.Sandbox.Read; !slices.Contains(reads, dir) {
		t.Errorf("its Head may not read ComfyUI's Python: %v", reads)
	}
	if b, err := os.ReadFile(filepath.Join(r.app.dataDir, "comfyui", "comfyui.log")); err != nil || !bytes.Contains(b, []byte("stand-in for ComfyUI")) {
		t.Errorf("it wasn't started to check it: %v", err)
	}
	if r.app.comfy.port() != 0 || r.app.comfy.working() != 0 {
		t.Error("it was left running")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.partial")); len(left) > 0 {
		t.Errorf("left over: %v", left)
	}

	gets, asked := r.host.gets.Load(), len(logged)
	if v := r.installed(t, "trellis"); v.State != "ready" {
		t.Errorf("again: %+v", v)
	}
	if logged, _ := os.ReadFile(r.log); r.host.gets.Load() != gets || len(logged) != asked {
		t.Error("a second install did something")
	}

	// The scenes: Blender, a model that reads pictures, and its files.
	v = r.view("scenes")
	if v.State != "missing" || v.Needs != "Blender, its models (1 MB) and its Head" || !strings.Contains(v.License, "non-commercial") || !strings.Contains(v.What, "Ollama") {
		t.Fatalf("the scenes before: %+v", v)
	}
	r.app.tools.useBlender(filepath.Join(fakeBlenderApp(t, t.TempDir(), "Blender.app", blenderPinned), "Contents", "MacOS", "Blender"), "Blender "+blenderPinned)
	v = r.installed(t, "scenes") // no Ollama here yet
	if v.State != "failed" || !strings.Contains(v.Note, "Ollama isn't answering") {
		t.Fatalf("the scenes with no Ollama: %+v", v)
	}
	r.app.ollama = NewOllamaMonitor(r.app, ollamaThatSees(t)) // the Head is told where Chimera's is
	gets = r.host.gets.Load()
	if v := r.installed(t, "scenes"); v.State != "ready" || r.host.gets.Load() != gets {
		t.Fatalf("the scenes: %+v", v)
	}
	for _, m := range comfyModels["scenes"] {
		if !sizeIs(m.at(filepath.Join(dir, "models")), m.Size) {
			t.Errorf("%s isn't there", m.name())
		}
	}
	if p := r.app.tools.Plugin("room-3d"); p == nil || !p.Probe.Have || !p.Probe.ComfyUI {
		t.Errorf("the scene Head: %+v", p)
	}
}

// ComfyUI that comes out wrong, or doesn't start, isn't called installed; the next Install puts it right. Code somebody
// changed is fetched again, with nothing of the old left. A folder of that name that isn't Chimera's is left alone.
func TestAComfyUIThatIsntRightIsPutRight(t *testing.T) {
	r := newComfyInstall(t)
	dir := filepath.Join(r.home, "chimera-tools", "comfyui")
	code := filepath.Join(dir, "ComfyUI")

	// Someone's own ComfyUI is in that folder.
	os.MkdirAll(code, 0o755)
	os.WriteFile(filepath.Join(code, "main.py"), []byte("# mine\n"), 0o644)
	if v := r.installed(t, "trellis"); v.State != "failed" || !strings.Contains(v.Note, "Chimera didn't put there") {
		t.Errorf("over someone's own: %+v", v)
	}
	if b, _ := os.ReadFile(filepath.Join(code, "main.py")); string(b) != "# mine\n" {
		t.Fatal("someone's own ComfyUI was changed")
	}
	os.RemoveAll(code)

	// Not the version it should be: thrown away.
	right := comfyTree
	comfyTree = strings.Repeat("0", 64)
	if v := r.installed(t, "trellis"); v.State != "failed" || !strings.Contains(v.Note, "isn't the version it should be") || fileExists(filepath.Join(code, "main.py")) {
		t.Errorf("a wrong archive: %+v", v)
	}
	comfyTree = right

	// It doesn't start: its last words, and not ready.
	serveComfyUI(t, r, map[string]any{"starts": filepath.Join(t.TempDir(), "starts"), "refuse": map[string]any{"times": 99, "words": "ImportError: no torch here"}})
	if v := r.installed(t, "trellis"); v.State != "failed" || !strings.Contains(v.Note, "doesn't work here") || !strings.Contains(v.Note, "ImportError: no torch here") {
		t.Errorf("one that doesn't start: %+v", v)
	}
	if v := r.view("trellis"); !strings.Contains(v.Needs, "Python 3.12 and its packages") {
		t.Errorf("one that doesn't start counts as installed: %q", v.Needs)
	}
	// It lacks a node the Heads use.
	serveComfyUI(t, r, map[string]any{"lacks": []string{"RemeshMesh"}})
	if v := r.installed(t, "trellis"); v.State != "failed" || !strings.Contains(v.Note, "lacks RemeshMesh") {
		t.Errorf("one without a node: %+v", v)
	}
	// Another version, all right this time: nothing of the one before stays.
	serveComfyUI(t, r, nil, "new.py")
	os.WriteFile(filepath.Join(code, "old.py"), []byte("# from before\n"), 0o644)
	if v := r.installed(t, "trellis"); v.State != "ready" || !fileExists(filepath.Join(code, "new.py")) || fileExists(filepath.Join(code, "old.py")) {
		t.Fatalf("a right one: %+v", v)
	}
	// Somebody changed its code, and Python left what it compiled.
	os.WriteFile(filepath.Join(code, "nodes.py"), []byte("# changed\n"), 0o644)
	os.MkdirAll(filepath.Join(code, "comfy", "__pycache__"), 0o755)
	os.WriteFile(filepath.Join(code, "comfy", "__pycache__", "x.pyc"), []byte("x"), 0o644)
	if v := r.installed(t, "trellis"); v.State != "ready" {
		t.Fatalf("after a change: %+v", v)
	}
	if b, _ := os.ReadFile(filepath.Join(code, "nodes.py")); string(b) != "# the nodes\n" {
		t.Error("changed code was left as it was")
	}
	// What Python compiled isn't a change.
	os.MkdirAll(filepath.Join(code, "comfy", "__pycache__"), 0o755)
	os.WriteFile(filepath.Join(code, "comfy", "__pycache__", "x.pyc"), []byte("x"), 0o644)
	gets := r.host.gets.Load()
	if v := r.installed(t, "trellis"); v.State != "ready" || r.host.gets.Load() != gets {
		t.Errorf("what Python compiled counted as a change: %+v", v)
	}
	// Chimera was ended in the middle of putting the code there.
	if err := comfyStartOver(dir); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(code, "main.py"), []byte("# half of it\n"), 0o644)
	if _, err := r.app.tools.refreshPlugin(filepath.Join(r.app.dataDir, "plugins", "trellis-3d")); err != nil { // as Chimera's next start does
		t.Fatal(err)
	}
	if v := r.view("trellis"); comfyDir() != "" || v.State != "missing" || !strings.HasPrefix(v.Needs, "ComfyUI") {
		t.Errorf("one that was cut off counts as there: %+v", v)
	}
	if v := r.installed(t, "trellis"); v.State != "ready" || !fileExists(filepath.Join(code, "comfy", "model.py")) {
		t.Errorf("one that was cut off: %+v", v)
	}
}

// A model file the person's own ComfyUI has isn't downloaded: it's shared with that one, when it's the same file, and
// theirs stays as it is. One of the same size that isn't the same is downloaded. Stop keeps what came, and the next
// Install goes on from there.
func TestTheirModelFilesAreShared(t *testing.T) {
	r := newComfyInstall(t)
	theirs := filepath.Join(r.home, ".local", "share", "comfyui", "models")
	ms := comfyModels["trellis"]
	body := func(m comfyModel) []byte { return r.host.files[m.Repo+"/"+m.Rev+"/"+m.Path] }
	// All five: one linked in from elsewhere, one in the folder's old name, one that only has the size, and one in the
	// Documents folder, which isn't looked in before Install is clicked (macOS may ask the person about it).
	put := func(at string, b []byte) {
		os.MkdirAll(filepath.Dir(at), 0o755)
		if err := os.WriteFile(at, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(theirs, "unet", ms[0].name()), body(ms[0]))
	elsewhere := filepath.Join(t.TempDir(), "dino.safetensors")
	put(elsewhere, body(ms[1]))
	os.MkdirAll(filepath.Join(theirs, ms[1].Dir), 0o755)
	os.Symlink(elsewhere, ms[1].at(theirs))
	put(ms[2].at(theirs), body(ms[2]))
	wrong := bytes.Repeat([]byte("x"), int(ms[3].Size))
	put(ms[3].at(theirs), wrong)
	put(ms[4].at(filepath.Join(r.home, "Documents", "ComfyUI", "models")), body(ms[4]))
	stamp := time.Now().Add(-time.Hour).Truncate(time.Second)
	os.Chtimes(ms[2].at(theirs), stamp, stamp)

	v := r.view("trellis")
	if v.Needs != "ComfyUI, Python 3.12 and its packages, its models (1 MB), 4 model files your own ComfyUI has already (no download) and its Head" {
		t.Errorf("before: %q", v.Needs)
	}
	if v := r.installed(t, "trellis"); v.State != "ready" {
		t.Fatalf("after: %+v", v)
	}
	mine := filepath.Join(r.home, "chimera-tools", "comfyui", "models")
	for _, m := range ms {
		if b, _ := os.ReadFile(m.at(mine)); sha256Hex(b) != m.SHA256 {
			t.Errorf("%s is wrong", m.name())
		}
	}
	// the archive of the code, and the model that wasn't the same
	if n := r.host.gets.Load(); n != 2 {
		t.Errorf("%d downloads, want 2", n)
	}
	if st, err := os.Lstat(ms[1].at(mine)); err != nil || !st.Mode().IsRegular() {
		t.Errorf("a link of theirs was linked to: %v", err)
	}
	// Changing Chimera's leaves theirs alone.
	put(ms[2].at(mine), []byte("changed"))
	if b, _ := os.ReadFile(ms[2].at(theirs)); !bytes.Equal(b, body(ms[2])) {
		t.Error("their file is Chimera's too")
	}
	if st, _ := os.Stat(ms[2].at(theirs)); !st.ModTime().Equal(stamp) {
		t.Error("their file was touched")
	}
	if b, _ := os.ReadFile(ms[3].at(theirs)); !bytes.Equal(b, wrong) {
		t.Error("their other file was changed")
	}

	// Stopped in the middle of a download, and gone on with.
	os.RemoveAll(filepath.Join(r.home, ".local"))
	os.Remove(ms[2].at(mine))
	if _, err := r.app.tools.refreshPlugin(filepath.Join(r.app.dataDir, "plugins", "trellis-3d")); err != nil { // its Head notices
		t.Fatal(err)
	}
	slow := make(chan struct{})
	r.host.mu.Lock()
	r.host.slow = slow
	r.host.mu.Unlock()
	if err := r.app.assetTools.Install("trellis"); err != nil {
		t.Fatal(err)
	}
	part := ms[2].at(mine) + ".incomplete"
	for end := time.Now().Add(10 * time.Second); partSize(part, ms[2].Size) == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("no part of it came: %+v", r.view("trellis"))
		}
	}
	if v := r.view("trellis"); v.State != "running" || !strings.Contains(v.Job.Phase, "Downloading its models from Hugging Face (1 file)") {
		t.Errorf("as it downloads: %+v", v.Job)
	}
	r.app.assetTools.Stop("trellis")
	v = r.waitFor(t, "trellis", "stopped", "failed")
	had := partSize(part, ms[2].Size)
	if v.State != "stopped" || had == 0 {
		t.Fatalf("stopped: %+v, %d bytes kept", v, had)
	}
	r.host.mu.Lock()
	r.host.slow = nil
	r.host.mu.Unlock()
	close(slow)
	put(ms[2].at(theirs), body(ms[2])) // theirs has it by now: the download is still gone on with, not started over
	ranges := r.host.ranges.Load()
	if v := r.installed(t, "trellis"); v.State != "ready" || r.host.ranges.Load() != ranges+1 {
		t.Errorf("gone on with: %+v, %d Range requests", v, r.host.ranges.Load()-ranges)
	}
}

// A room-3d of the person's own is left as it is, and nothing is downloaded for it. A copy of an older one from the repo
// that nobody changed (put in by hand before Chimera carried it) isn't theirs: Install brings it up to date, and nothing
// does before that.
func TestTheScenesRowLeavesTheirOwnHeadAlone(t *testing.T) {
	r := newComfyInstall(t)
	isolateBlender(t)
	dir := filepath.Join(r.app.dataDir, "plugins", "room-3d")
	os.MkdirAll(dir, 0o755)
	old := map[string]string{"plugin.json": `{"chimera_plugin": 1, "id": "room-3d", "name": "Rooms", "version": "0.2.5", "summary": "rooms", "accepts": ["image/png"], "produces": ["model/gltf-binary"], "entry": "run.py", "interpreter": "python3"}`,
		"run.py": "import json, sys\nprint(json.dumps({'have': False, 'missing': ['ComfyUI is not there']}))\nsys.exit(3)\n"}
	for n, b := range old {
		os.WriteFile(filepath.Join(dir, n), []byte(b), 0o644)
	}
	r.app.tools.scan()
	v := r.view("scenes")
	if v.State != "missing" || v.Needs != "" || !strings.Contains(v.Note, "Your own room-3d Head is installed here, which Chimera leaves as it is") || !strings.Contains(v.Note, "ComfyUI is not there") {
		t.Errorf("with their own: %+v", v)
	}
	if v := r.installed(t, "scenes"); v.State != "failed" || !strings.Contains(v.Note, "leaves as it is") || r.host.gets.Load() != 0 {
		t.Errorf("Install with their own: %+v, %d downloads", v, r.host.gets.Load())
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "run.py")); string(b) != old["run.py"] {
		t.Fatal("their own Head was changed")
	}

	// The same files, were they a copy handed out from the repo.
	was := handedOut["room-3d"]
	defer func() { handedOut["room-3d"] = was }()
	handedOut["room-3d"] = append(slices.Clone(was), dirHeadSum(dir))
	r.app.assetTools.UpdateHeads() // at a start of Chimera's: only what it put there itself
	if b, _ := os.ReadFile(filepath.Join(dir, "run.py")); string(b) != old["run.py"] {
		t.Fatal("a copy put in by hand was changed with nobody asking")
	}
	if v := r.view("scenes"); !strings.Contains(v.Needs, "3D models with textures") {
		t.Errorf("with a copy from the repo: %+v", v)
	}
	if _, err := r.app.installBuiltinHead("room-3d"); err != nil {
		t.Fatal(err)
	}
	if have, want := dirHeadSum(dir), embeddedHeadSum("room-3d"); have != want || r.app.ownHead("room-3d") {
		t.Errorf("the copy from the repo wasn't brought up to date (%s, want %s, own %v)", have, want, r.app.ownHead("room-3d"))
	}
	// One of them, changed by the person, is theirs.
	handedOut["room-3d"] = was
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0o644)
	if !r.app.ownHead("room-3d") {
		t.Error("a changed copy doesn't count as theirs")
	}
}

// What the two rows install is what the two Heads' workflows ask for: every model file, in the folder its loader reads,
// and nothing else.
func TestTheComfyRowsBringWhatTheHeadsAskFor(t *testing.T) {
	folders := map[string]string{"UNETLoader": "diffusion_models", "CLIPLoader": "text_encoders", "VAELoader": "vae", "CLIPVisionLoader": "clip_vision",
		"LoadBackgroundRemovalModel": "background_removal", "LoadMoGeModel": "geometry_estimation"}
	asks := func(head string) map[string]bool {
		files, err := builtinHeadFiles(head)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for name, b := range files {
			if !strings.HasPrefix(name, "workflows/") {
				continue
			}
			var wf map[string]struct {
				Class  string         `json:"class_type"`
				Inputs map[string]any `json:"inputs"`
			}
			if err := json.Unmarshal(b, &wf); err != nil {
				t.Fatalf("%s %s: %v", head, name, err)
			}
			for _, n := range wf {
				for _, v := range n.Inputs {
					if s, ok := v.(string); ok && strings.HasSuffix(s, ".safetensors") {
						if folders[n.Class] == "" {
							t.Errorf("%s: this test doesn't know where %s reads its files", name, n.Class)
						}
						out[folders[n.Class]+"/"+s] = true
					}
				}
			}
		}
		return out
	}
	brings := func(rows ...string) map[string]bool {
		out := map[string]bool{}
		for _, row := range rows {
			for _, m := range comfyModels[row] {
				if len(m.SHA256) != 64 || len(m.Rev) != 40 || m.Size < 1<<20 || path.Ext(m.Path) != ".safetensors" {
					t.Errorf("%s isn't pinned: %+v", m.name(), m)
				}
				out[m.Dir+"/"+m.name()] = true
			}
		}
		return out
	}
	one, all := asks("trellis-3d"), asks("room-3d")
	if got := brings("trellis"); len(one) != 5 || !mapsAlike(got, one) {
		t.Errorf("3D models with textures brings %v, and its Head asks for %v", got, one)
	}
	for f := range one { // the scenes build on the first row
		all[f] = true
	}
	if got := brings("trellis", "scenes"); !mapsAlike(got, all) {
		t.Errorf("the two rows bring %v, and the Heads ask for %v", got, all)
	}
	for id, most := range map[string]float64{"trellis": 9.1e9, "scenes": 29e9} {
		if n := sizeOf(comfyModels[id]); float64(n) > most {
			t.Errorf("%s downloads %s", id, gbWords(n))
		}
	}
	if classes := comfyClasses("trellis-3d", "room-3d"); !slices.Contains(classes, "RemeshMesh") || !slices.Contains(classes, "LoadMoGeModel") || slices.Contains(classes, "") {
		t.Errorf("the nodes they use: %v", classes)
	}
	// PyTorch is in the Mac's list, and never in a PC's, where it would come without the card's CUDA.
	if !strings.Contains(comfyLockMac, "\ntorch==") || strings.Contains(comfyLockPC, "\ntorch==") || strings.Contains(comfyLockPC, "\ntorchvision==") {
		t.Error("PyTorch is in the wrong list")
	}
	for name, lock := range map[string]string{"Mac": comfyLockMac, "PC": comfyLockPC} {
		if strings.Contains(lock, "\ncomfyui-workflow-templates") || strings.Contains(lock, "\ncomfyui-embedded-docs") {
			t.Errorf("the %s's list has ComfyUI's templates or docs", name)
		}
	}
	// The client of the two Heads is one file.
	a, _ := builtinHeads.ReadFile("builtin-heads/trellis-3d/comfy.py")
	b, _ := builtinHeads.ReadFile("builtin-heads/room-3d/comfy.py")
	if len(a) == 0 || !bytes.Equal(a, b) {
		t.Error("trellis-3d/comfy.py and room-3d/comfy.py differ: they're the same file")
	}
}

func mapsAlike(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

// On a PC with an NVIDIA card: a Python 3.12 with PyTorch for CUDA first, then the rest of the PC's list, whether PyTorch
// sees the card, and no fixes for Apple's GPU.
func TestInstallingModelsWithTexturesOnAPC(t *testing.T) {
	for _, platform := range []string{"windows/amd64", "linux/amd64"} {
		t.Run(platform, func(t *testing.T) {
			r := newComfyInstall(t)
			old, oldIdx := assetPlatform, torchIndexWin
			assetPlatform, torchIndexWin = platform, r.host.srv.URL+"/whl/cu126"
			t.Cleanup(func() { assetPlatform, torchIndexWin = old, oldIdx })
			t.Setenv("FAKE_CUDA_JSON", fakeCUDA)
			script := strings.ReplaceAll(fakeUVWin, `"$FAKE_PY"`, os.Getenv("FAKE_PY")) // ComfyUI gets none of the test's environment
			if platform == "linux/amd64" {
				script = strings.NewReplacer("Scripts", "bin", "python.exe", "python").Replace(script)
			}
			if err := os.WriteFile(r.app.assetTools.uvOverride, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(r.home, "chimera-tools", "comfyui")
			v := r.view("trellis")
			if v.Needs != "ComfyUI, Python 3.12 with PyTorch for CUDA and its packages, its models (1 MB) and its Head" || v.Where != "this PC" || v.SizeGB != 16 {
				t.Errorf("before: %+v", v)
			}
			if err := r.app.assetTools.Install("trellis"); err != nil {
				t.Fatal(err)
			}
			v = r.waitFor(t, "trellis", "ready", "failed")
			logged, _ := os.ReadFile(r.log)
			py := pcVenvPython(dir)
			for _, want := range []string{
				"venv --seed --managed-python --python 3.12 " + filepath.Join(dir, "venv"),
				"pip install --python " + py + " --index-url " + torchIndexWin + " torch==",
				"pip install --python " + py + " -r " + filepath.Join(dir, ".chimera-requirements.txt"),
			} {
				if !strings.Contains(string(logged), want) {
					t.Errorf("uv wasn't asked %q:\n%s", want, logged)
				}
			}
			if b, _ := os.ReadFile(filepath.Join(dir, ".chimera-requirements.txt")); string(b) != comfyLockPC {
				t.Error("the packages aren't the PC's list")
			}
			if fileExists(filepath.Join(dir, "ComfyUI", "custom_nodes", comfyNode)) {
				t.Error("a PC got the fixes for Apple's GPU")
			}
			for _, m := range comfyModels["trellis"] {
				if !sizeIs(m.at(filepath.Join(dir, "models")), m.Size) {
					t.Errorf("%s isn't there", m.name())
				}
			}
			// The Head itself asks for the Mac's fixes here, as this is a Mac: all but that is installed.
			if v.State != "ready" && !strings.Contains(v.Note, "Chimera's fix for 3D convolutions") {
				t.Errorf("after: %+v", v)
			}
		})
	}
}

// A Mac with neither Homebrew nor the developer tools has no Python to run a Head's run.py on, until an install fetches
// uv's: that one is found then. (findPython passes over /usr/bin/python3 without those tools: it only asks the person to
// install them.)
func TestAMacWithNoPythonUsesTheOneAnInstallFetched(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if got := macPythons(); len(got) != 3 || got[2] != applesPython {
		t.Errorf("before an install: %v", got)
	}
	all := filepath.Join(home, ".local", "share", "uv", "python")
	real := filepath.Join(all, "cpython-3.12.15-macos-aarch64-none", "bin", "python3.12")
	os.MkdirAll(filepath.Dir(real), 0o755)
	os.WriteFile(real, []byte("#!/bin/sh\n"), 0o755)
	os.Symlink("python3.12", filepath.Join(filepath.Dir(real), "python3"))
	os.Symlink(filepath.Join(all, "cpython-3.12.15-macos-aarch64-none"), filepath.Join(all, "cpython-3.12-macos-aarch64-none")) // as uv makes one
	if got := macPythons(); len(got) != 4 || got[3] != resolved(real) {
		t.Errorf("after an install: %v, want %s once, last", got, resolved(real))
	}
}

// The Python packages of the picture and 3D tools want macOS 14 on a Mac: on an older one their rows say so rather than
// fail at the download, but for one that works there already.
func TestTheComfyRowsWantMacOS14(t *testing.T) {
	r := newInstallRig(t)
	on := func(version string) {
		r.app.sysMu.Lock()
		r.app.sys.OSVersion = version
		r.app.sysMu.Unlock()
	}
	for version, ok := range map[string]bool{"13.6.1": false, "14.0": true, "26.2": true, "": true} {
		on(version)
		for _, id := range []string{"zimage", "hunyuan3d", "trellis", "rig", "scenes"} {
			if v := r.view(id); (v.State != "unsupported") != ok || !ok && !strings.Contains(v.Note, "macOS 14 or newer, and this Mac has macOS "+version) {
				t.Errorf("%s on macOS %q: %+v", id, version, v)
			}
		}
		if v := r.view("rembg"); v.State == "unsupported" { // one file, and no program with it
			t.Errorf("the background remover on macOS %q: %+v", version, v)
		}
	}
	if v := r.installed(t, "zimage"); v.State != "ready" {
		t.Fatalf("Z-Image: %+v", v)
	}
	on("13.6.1")
	if v := r.view("zimage"); v.State != "ready" {
		t.Errorf("one that works, on macOS 13: %+v", v)
	}
}

// ComfyUI's Python is made anew after a Stop as its packages went in. And a ComfyUI of the person's own that stands where
// Chimera's goes, a folder further out than Chimera's code, is left as it is.
func TestComfyUIsPythonAndSomebodyElses(t *testing.T) {
	r := newComfyInstall(t)
	dir := filepath.Join(r.home, "chimera-tools", "comfyui")
	theirs := map[string]string{"main.py": "# mine\n", "venv/bin/python": "#!/bin/sh\nexit 1\n", "models/checkpoints/mine.safetensors": "my model"}
	for rel, body := range theirs {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o755)
	}
	if v := r.installed(t, "trellis"); v.State != "failed" || !strings.Contains(v.Note, "there's a ComfyUI in "+dir+" that Chimera didn't put there") {
		t.Errorf("one of the person's own: %+v", v)
	}
	files := 0
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files++
		}
		return nil
	})
	for rel, body := range theirs {
		if b, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel))); string(b) != body {
			t.Errorf("%s is %q now", rel, b)
		}
	}
	if b, _ := os.ReadFile(r.log); files != len(theirs) || len(b) > 0 {
		t.Errorf("%d files in it, and uv was asked for\n%s", files, b)
	}
	os.RemoveAll(dir)
	if got := r.stopsAsPackagesGoIn(t, "trellis", "pip install"); !strings.Contains(got, " --clear "+filepath.Join(dir, "venv")+"\n") {
		t.Errorf("after a Stop uv was asked for\n%s", got)
	}
}
