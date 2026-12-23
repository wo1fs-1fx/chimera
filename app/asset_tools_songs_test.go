package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// showUntried has the picture-edit and songs rows in the app for a test, as they are once a real run has shown they work.
func showUntried(t *testing.T) {
	t.Helper()
	old := untried
	untried = "show"
	t.Cleanup(func() { untried = old })
}

// Until a real run has shown that they work, the two rows and their Heads aren't in the app: no row on the Models page or
// in the state, on a Mac or a PC, nothing to install by hand, nothing written to the Heads folder (not even over a copy a
// try left there), ComfyUI started as it was before, and its install asking for no node of theirs. (One that has been
// tried is there, and this test says so too.)
func TestTheTwoRowsStayOutUntilTheyreTried(t *testing.T) {
	if untried != "" {
		t.Skip("built with the rows shown")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CHIMERA_CHROME", os.Args[0])
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	h := a.routes()
	do := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.Host = "127.0.0.1:7470"
		req.Header.Set("X-Chimera", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	old := assetPlatform
	t.Cleanup(func() { assetPlatform = old })
	rows := []struct {
		id, head string
		tried    bool
	}{{"edit", "picture-edit", editTried}, {"songs", "songs", songsTried}}
	for _, platform := range []string{"darwin/arm64", "windows/amd64", "linux/amd64"} {
		assetPlatform = platform
		all := len(assetToolSpecs)
		if assetOnPC() {
			all = len(assetToolSpecsPC)
		}
		for _, r := range rows {
			if !r.tried {
				all--
			}
			if _, there := assetToolSpecOf(r.id); there != r.tried {
				t.Errorf("%s: a row called %s: %v", platform, r.id, there)
			}
			if shown := slices.ContainsFunc(a.assetTools.Views(), func(v AssetToolView) bool { return v.ID == r.id }); shown != r.tried {
				t.Errorf("%s: %s shown: %v", platform, r.id, shown)
			}
		}
		if got := len(toolSpecs()); got != all {
			t.Errorf("%s: %d rows, want %d", platform, got, all)
		}
	}
	assetPlatform = old
	state := do("GET", "/api/state").Body.String()
	plugins := filepath.Join(a.dataDir, "plugins")
	for _, r := range rows {
		if r.tried {
			continue
		}
		if w := do("POST", "/api/asset-tools/"+r.id+"/install"); w.Code != 400 || !strings.Contains(w.Body.String(), "no tool called") {
			t.Errorf("installing %s by hand: %d %s", r.id, w.Code, w.Body)
		}
		if strings.Contains(state, r.head) {
			t.Errorf("the state speaks of %s", r.head)
		}
		if _, err := a.installBuiltinHead(r.head); err == nil {
			t.Errorf("the %s Head can be put into the Heads folder", r.head)
		}
		// A copy a try left there, which Chimera knows as its own, stays as it is at the next start.
		dir := filepath.Join(plugins, r.head)
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "plugin.json"), []byte("{}"), 0o644)
		a.saveBuiltinHeadsRecord(map[string]string{r.head: dirHeadSum(dir)})
		a.assetTools.UpdateHeads()
		if left, _ := os.ReadDir(dir); len(left) != 1 {
			t.Errorf("a start wrote %d files into %s", len(left), r.head)
		}
		os.RemoveAll(dir)
	}
	if left, _ := os.ReadDir(plugins); slices.ContainsFunc(left, func(e os.DirEntry) bool { return e.IsDir() }) {
		t.Errorf("Heads were written: %v", left)
	}
	if !editTried && !songsTried {
		if got := comfyHeads(); !slices.Equal(got, []string{"trellis-3d", "room-3d"}) {
			t.Errorf("an install looks for the nodes of %v", got)
		}
	}
	if !editTried {
		work := t.TempDir()
		if args, err := comfyPathsFor(work); len(args) > 0 || err != nil || fileExists(filepath.Join(work, "paths.yaml")) {
			t.Errorf("ComfyUI is started with %v (%v)", args, err)
		}
	}
}

// "Changing a picture" from nothing: ComfyUI with its Python, the three files of FLUX.2 klein and its Head; then "Songs" adds
// its one file and its Head to the same ComfyUI, and the scenes find FLUX.2 klein there already. Each starts ComfyUI once to
// look for its nodes, and none of the 3D models comes with them.
func TestInstallingPictureChangesAndSongs(t *testing.T) {
	showUntried(t)
	r := newComfyInstall(t)
	isolateBlender(t)
	models := filepath.Join(r.home, "chimera-tools", "comfyui", "models")
	v := r.view("edit")
	if v.State != "missing" || v.Name != "Changing a picture" || v.Needs != "ComfyUI, Python 3.12 and its packages, its models (1 MB) and its Head" || !strings.Contains(v.License, "Apache 2.0") || !strings.Contains(v.License, "GPL 3.0") || !strings.Contains(v.What, "memory free") {
		t.Fatalf("before: %+v", v)
	}
	if v := r.view("songs"); v.State != "missing" || v.Needs != "ComfyUI, Python 3.12 and its packages, its models (1 MB) and its Head" || !strings.Contains(v.License, "MIT") {
		t.Fatalf("songs before: %+v", v)
	}
	// An older macOS: they say so as the 3D ones do. Songs need a newer one than pictures.
	set := func(version string) (was string) {
		r.app.sysMu.Lock()
		defer r.app.sysMu.Unlock()
		was, r.app.sys.OSVersion = r.app.sys.OSVersion, version
		return was
	}
	now := set("13.6")
	for version, want := range map[string][2]string{
		"13.6": {"This needs macOS 14 or newer, and this Mac has macOS 13.6.", "This needs macOS 15.1 or newer, and this Mac has macOS 13.6."},
		"14.7": {"", "This needs macOS 15.1 or newer, and this Mac has macOS 14.7."}, "15.0": {"", "This needs macOS 15.1 or newer, and this Mac has macOS 15.0."},
		"15.1": {}, "26.2": {}, "": {}} {
		set(version)
		for i, id := range []string{"edit", "songs"} {
			if v := r.view(id); (v.State == "unsupported") != (want[i] != "") || want[i] != "" && v.Note != want[i] {
				t.Errorf("%s on macOS %q: %s, %q", id, version, v.State, v.Note)
			}
		}
	}
	set(now)

	if v := r.installed(t, "edit"); v.State != "ready" || v.Needs != "" {
		t.Fatalf("after: %+v", v)
	}
	if b, err := os.ReadFile(filepath.Join(r.app.dataDir, "comfyui", "comfyui.log")); err != nil || !strings.Contains(string(b), "To see the GUI go to") {
		t.Errorf("the first row to bring ComfyUI didn't start it once to check it: %v, %q", err, b)
	}
	there := func(row string, want bool) {
		t.Helper()
		for _, m := range comfyModels[row] {
			if have := sizeIs(m.at(models), m.Size); have != want {
				t.Errorf("%s's %s is there: %v", row, m.name(), have)
			}
		}
	}
	there("edit", true)
	there("trellis", false)
	there("songs", false)
	p := r.app.tools.Plugin("picture-edit")
	if p == nil || !p.Probe.Have || !p.Probe.ComfyUI || !slices.Equal(p.Probe.Caps, []string{"image-edit"}) {
		t.Fatalf("its Head: %+v", p)
	}
	if r.app.comfy.port() != 0 || r.app.comfy.working() != 0 {
		t.Error("ComfyUI was left running")
	}

	gets := r.host.gets.Load()
	v = r.view("songs")
	if v.State != "missing" || v.Needs != "its models (1 MB) and its Head" {
		t.Errorf("songs after the first row: %+v", v)
	}
	if v := r.installed(t, "songs"); v.State != "ready" || r.host.gets.Load() != gets+1 {
		t.Fatalf("songs: %+v, %d downloads", v, r.host.gets.Load()-gets)
	}
	there("songs", true)
	if p := r.app.tools.Plugin("songs"); p == nil || !p.Probe.Have || !p.Probe.ComfyUI {
		t.Errorf("the songs Head: %+v", p)
	}
	// The scenes bring the same three files: they're there.
	if got, want := r.app.comfyNeed("scenes", r.app.assetToolPaths()).bytes, sizeOf(comfyModels["scenes"])-sizeOf(comfyModels["edit"]); got != want {
		t.Errorf("the scenes would download %d bytes, want %d", got, want)
	}
	gets = r.host.gets.Load()
	for _, id := range []string{"edit", "songs"} {
		if v := r.installed(t, id); v.State != "ready" || r.host.gets.Load() != gets {
			t.Errorf("a second install of %s did something: %+v", id, v)
		}
	}

	// A model file that's gone: the row says what it lacks, and Install brings it back.
	gone := comfyModels["songs"][0]
	os.Remove(gone.at(models))
	if _, err := r.app.tools.refreshPlugin(filepath.Join(r.app.dataDir, "plugins", "songs")); err != nil {
		t.Fatal(err)
	}
	if v := r.view("songs"); v.State != "missing" || v.Needs != "its models (1 MB)" {
		t.Errorf("without its model: %+v", v)
	}
	if v := r.installed(t, "songs"); v.State != "ready" {
		t.Errorf("and back: %+v", v)
	}
}

// The person's own ComfyUI has them: FLUX.2 klein and ACE-Step aren't downloaded again.
func TestPictureChangesAndSongsShareWhatsThere(t *testing.T) {
	showUntried(t)
	r := newComfyInstall(t)
	theirs := filepath.Join(r.home, ".local", "share", "comfyui", "models")
	for _, row := range []string{"edit", "songs"} {
		for _, m := range comfyModels[row] {
			at := m.at(theirs)
			os.MkdirAll(filepath.Dir(at), 0o755)
			os.WriteFile(at, r.host.files[m.Repo+"/"+m.Rev+"/"+m.Path], 0o644)
		}
	}
	if v := r.view("edit"); v.Needs != "ComfyUI, Python 3.12 and its packages, 3 model files your own ComfyUI has already (no download) and its Head" {
		t.Errorf("before: %q", v.Needs)
	}
	for _, id := range []string{"edit", "songs"} {
		if v := r.installed(t, id); v.State != "ready" {
			t.Fatalf("%s: %+v", id, v)
		}
	}
	if n := r.host.gets.Load(); n != 1 { // ComfyUI's own code
		t.Errorf("%d downloads, want 1", n)
	}
}

// On a PC with an NVIDIA card both go the way the 3D rows go: a Python with PyTorch for CUDA, the PC's list, their files
// and their Heads, each with a PC's size and place names. (Nobody has run them on one.)
func TestPictureChangesAndSongsOnAPC(t *testing.T) {
	showUntried(t)
	for _, platform := range []string{"windows/amd64", "linux/amd64"} {
		t.Run(platform, func(t *testing.T) {
			r := newComfyInstall(t)
			old, oldIdx := assetPlatform, torchIndexWin
			assetPlatform, torchIndexWin = platform, r.host.srv.URL+"/whl/cu126"
			t.Cleanup(func() { assetPlatform, torchIndexWin = old, oldIdx })
			t.Setenv("FAKE_CUDA_JSON", fakeCUDA)
			script := strings.ReplaceAll(fakeUVWin, `"$FAKE_PY"`, os.Getenv("FAKE_PY"))
			if platform == "linux/amd64" {
				script = strings.NewReplacer("Scripts", "bin", "python.exe", "python").Replace(script)
			}
			if err := os.WriteFile(r.app.assetTools.uvOverride, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			models := filepath.Join(r.home, "chimera-tools", "comfyui", "models")
			for id, size := range map[string]float64{"edit": 23, "songs": 17} {
				v := r.view(id)
				if !strings.HasPrefix(v.Needs, "ComfyUI, Python 3.12 with PyTorch for CUDA and its packages, its models") || v.Where != "this PC" || v.SizeGB != size || strings.Contains(v.What, "Mac") {
					t.Errorf("before: %+v", v)
				}
			}
			for _, id := range []string{"edit", "songs"} {
				if err := r.app.assetTools.Install(id); err != nil {
					t.Fatal(err)
				}
				// The Heads themselves ask for the Mac's fixes here, as this is a Mac: all but that is installed.
				if v := r.waitFor(t, id, "ready", "failed"); v.State != "ready" && !strings.Contains(v.Note, "Chimera's fix for 3D convolutions") {
					t.Errorf("after: %+v", v)
				}
				for _, m := range comfyModels[id] {
					if !sizeIs(m.at(models), m.Size) {
						t.Errorf("%s isn't there", m.name())
					}
				}
			}
		})
	}
}

// What the two rows install is what their Heads' workflows ask for, each file pinned and in the folder its loader reads;
// FLUX.2 klein's are the scenes' own entries; and what the Heads carry alike is alike.
func TestTheTwoRowsBringWhatTheirHeadsAskFor(t *testing.T) {
	folders := map[string]string{"UNETLoader": "diffusion_models", "CLIPLoader": "text_encoders", "VAELoader": "vae", "CheckpointLoaderSimple": "checkpoints"}
	for row, head := range map[string]string{"edit": "picture-edit", "songs": "songs"} {
		asks, brings := map[string]bool{}, map[string]bool{}
		for name, wf := range headWorkflows(t, head) {
			for _, n := range wf {
				for _, v := range n.Inputs {
					if s, ok := v.(string); ok && strings.HasSuffix(s, ".safetensors") {
						if folders[n.Class] == "" {
							t.Errorf("%s: this test doesn't know where %s reads its files", name, n.Class)
						}
						asks[folders[n.Class]+"/"+s] = true
					}
				}
			}
		}
		for _, m := range comfyModels[row] {
			if len(m.SHA256) != 64 || len(m.Rev) != 40 || m.Size < 1<<20 {
				t.Errorf("%s isn't pinned: %+v", m.name(), m)
			}
			brings[m.Dir+"/"+m.name()] = true
		}
		if len(asks) == 0 || !mapsAlike(asks, brings) {
			t.Errorf("%s brings %v, and its Head asks for %v", row, brings, asks)
		}
	}
	for _, m := range comfyModels["edit"] {
		if !slices.Contains(comfyModels["scenes"], m) {
			t.Errorf("%s isn't the scenes' own", m.name())
		}
	}
	for row, most := range map[string]float64{"edit": 16.2e9, "songs": 10.1e9} {
		if n := sizeOf(comfyModels[row]); float64(n) > most {
			t.Errorf("%s downloads %s", row, gbWords(n))
		}
	}
	read := func(name string) []byte {
		b, err := builtinHeads.ReadFile("builtin-heads/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if !bytes.Equal(read("songs/kit.py"), read("picture-edit/kit.py")) {
		t.Error("songs/kit.py and picture-edit/kit.py differ: they're the same file")
	}
	for _, h := range []string{"songs", "picture-edit"} {
		if !bytes.Equal(read(h+"/comfy.py"), read("trellis-3d/comfy.py")) {
			t.Errorf("%s/comfy.py isn't trellis-3d's: they're the same file", h)
		}
	}
}

// headWorkflows are a carried Head's workflows, by name.
func headWorkflows(t *testing.T, head string) map[string]map[string]comfyStep {
	t.Helper()
	files, err := builtinHeadFiles(head)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]comfyStep{}
	for name, b := range files {
		if strings.HasPrefix(name, "workflows/") {
			var wf map[string]comfyStep
			if err := json.Unmarshal(b, &wf); err != nil {
				t.Fatalf("%s %s: %v", head, name, err)
			}
			out[name] = wf
		}
	}
	return out
}

type comfyStep struct {
	Class  string         `json:"class_type"`
	Inputs map[string]any `json:"inputs"`
}

// comfyNodeSpec is what ComfyUI takes at one of its nodes (testdata/comfyui-nodes-0.47.2.json, read out of its source by
// testdata/comfyui_nodes.py).
type comfyNodeSpec struct {
	From   string `json:"from"`
	Saves  bool   `json:"saves"`
	Inputs map[string]struct {
		Type     string   `json:"type"`
		Min      *float64 `json:"min"`
		Max      *float64 `json:"max"`
		Options  []any    `json:"options"`
		Files    string   `json:"files"`
		Optional bool     `json:"optional"`
	} `json:"inputs"`
	Outputs []string `json:"outputs"`
}

func comfyNodeTable(t *testing.T) map[string]comfyNodeSpec {
	t.Helper()
	nodes, _ := comfyTables(t)
	return nodes
}

// comfyTables is that table, and what ComfyUI's main.py can be started with: the file and line it's from, and whether
// nothing, one value or some follow it.
func comfyTables(t *testing.T) (map[string]comfyNodeSpec, map[string]struct{ From, Takes string }) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "comfyui-nodes-0.47.2.json"))
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw["_"]), comfyCommit) {
		t.Fatalf("the table isn't of the ComfyUI Chimera installs (%s): make it again with testdata/comfyui_nodes.py", comfyCommit)
	}
	var options map[string]struct{ From, Takes string }
	if err := json.Unmarshal(raw["_options"], &options); err != nil || len(options) < 50 {
		t.Fatalf("its options: %v, %d", err, len(options))
	}
	delete(raw, "_")
	delete(raw, "_options")
	out := map[string]comfyNodeSpec{}
	for k, v := range raw {
		var s comfyNodeSpec
		if err := json.Unmarshal(v, &s); err != nil {
			t.Fatal(err)
		}
		out[k] = s
	}
	return out, options
}

// Every node, input, link and value of the two Heads' workflows is one ComfyUI has, at the version Chimera installs: a slip
// in a name fails here and not in front of somebody. Placeholders are filled in when they run, against the stand-in that
// holds them to the same table.
func TestTheirWorkflowsFitComfyUI(t *testing.T) {
	table := comfyNodeTable(t)
	placeholder := regexp.MustCompile(`\{\{\w+\}\}`)
	used := map[string]bool{}
	for _, head := range []string{"picture-edit", "songs"} {
		for name, wf := range headWorkflows(t, head) {
			saves := 0
			for id, n := range wf {
				at := fmt.Sprintf("%s %s, %s", head, name, id)
				spec, ok := table[n.Class]
				if !ok {
					t.Errorf("%s: there's no node %s in the table", at, n.Class)
					continue
				}
				used[n.Class] = true
				if spec.Saves {
					saves++
				}
				for in, s := range spec.Inputs {
					if _, given := n.Inputs[in]; !given && !s.Optional {
						t.Errorf("%s: %s is missing (%s)", at, in, spec.From)
					}
				}
				for in, v := range n.Inputs {
					s, ok := spec.Inputs[in]
					if !ok {
						t.Errorf("%s: %s takes no %s (%s)", at, n.Class, in, spec.From)
						continue
					}
					switch v := v.(type) {
					case []any:
						from, _ := v[0].(string)
						i, _ := v[1].(float64)
						if outs := table[wf[from].Class].Outputs; int(i) >= len(outs) || outs[int(i)] != s.Type {
							t.Errorf("%s: %s wants %s, and %s gives %v", at, in, s.Type, from, outs)
						}
					case float64:
						if s.Type != "INT" && s.Type != "FLOAT" || s.Type == "INT" && v != float64(int64(v)) || s.Min != nil && v < *s.Min || s.Max != nil && v > *s.Max {
							t.Errorf("%s: %s is %v, and it's %+v", at, in, v, s)
						}
					case bool:
						if s.Type != "BOOLEAN" {
							t.Errorf("%s: %s is %v, and it's %s", at, in, v, s.Type)
						}
					case string:
						if placeholder.MatchString(v) || s.Type == "STRING" || s.Files != "" {
							continue
						}
						if s.Type != "COMBO" || !slices.Contains(s.Options, any(v)) {
							t.Errorf("%s: %s is %q, which isn't one of %v", at, in, v, s.Options)
						}
					}
				}
			}
			if saves == 0 {
				t.Errorf("%s %s saves nothing", head, name)
			}
		}
	}
	for class := range table {
		if !used[class] {
			t.Errorf("the table has %s, which neither Head uses", class)
		}
	}
}

// ComfyUI is told where to find a change's words again, by a file and an option of its own; and what's said while it works
// names what it makes: a song, a picture, a 3D model.
func TestWhatComfyUIIsToldForThem(t *testing.T) {
	showUntried(t)
	work := t.TempDir()
	args, err := comfyPathsFor(work)
	if err != nil || len(args) != 2 || args[0] != "--extra-model-paths-config" {
		t.Fatalf("%v, %v", args, err)
	}
	if b, _ := os.ReadFile(args[1]); string(b) != "chimera:\n  embeddings: output/words\n" {
		t.Errorf("its paths: %q", b)
	}
	// The folder it names is where the workflow keeps the words.
	kept := headWorkflows(t, "picture-edit")["workflows/words_api.json"]["kept"]
	if kept.Class != "SaveConditioning" || kept.Inputs["filename_prefix"] != comfyWords+"/{{prefix}}" {
		t.Errorf("the words are kept at %v", kept)
	}
	for produces, want := range map[string]string{"model/gltf-binary": "Starting ComfyUI, which makes the model…", "audio/mpeg": "Starting ComfyUI, which makes the song…", "image/png": "Starting ComfyUI, which makes the picture…"} {
		if got := comfySays(PluginManifest{Produces: []string{produces}}, "Starting ComfyUI, which makes the model…"); got != want {
			t.Errorf("for %s: %q", produces, got)
		}
	}
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	if got := a.comfyMaking(); got != "3D model" {
		t.Errorf("with nothing at work: %s", got)
	}
	for _, id := range []string{"songs", "picture-edit"} {
		m, _, err := readManifest(filepath.Join("..", "heads", id))
		if err != nil {
			t.Fatal(err)
		}
		a.tools.mu.Lock()
		a.tools.plugins = map[string]*installedPlugin{id: {Dir: t.TempDir(), Probe: pluginProbe{Have: true, ComfyUI: true}, Manifest: m}}
		a.tools.mu.Unlock()
		done, why := a.useGPU(m.Name)
		if why != "" {
			t.Fatal(why)
		}
		if got, want := a.comfyMaking(), map[string]string{"songs": "song", "picture-edit": "picture"}[id]; got != want {
			t.Errorf("as %s works: %s, want %s", id, got, want)
		}
		done()
	}

	// The songs Head reaches the Ollama Chimera uses, and no other port than its own and ComfyUI's.
	songs, _, err := readManifest(filepath.Join("..", "heads", "songs"))
	if err != nil {
		t.Fatal(err)
	}
	pictures, _, _ := readManifest(filepath.Join("..", "heads", "picture-edit"))
	a.ollama = NewOllamaMonitor(a, "http://127.0.0.1:27299")
	if got := a.ollamaPort(songs); !slices.Equal(got, []int{27299}) {
		t.Errorf("the songs Head reaches %v", got)
	}
	if got := a.ollamaPort(pictures); len(got) != 0 {
		t.Errorf("the picture Head reaches %v", got)
	}
	a.ollama = NewOllamaMonitor(a, "http://192.0.2.7:11434")
	if got := a.ollamaPort(songs); len(got) != 0 {
		t.Errorf("an Ollama on another computer opens %v", got)
	}
	nw := pluginNet{Local: true, Only: []int{27298}}
	a.ollama = NewOllamaMonitor(a, "http://127.0.0.1:27299")
	a.comfyPorts(&installedPlugin{Manifest: songs}, &comfyUse{c: a.comfy, r: &comfyRun{port: 27297}}, &nw)
	if !slices.Equal(nw.Only, []int{27298, 27297, 27299}) {
		t.Errorf("a run of it reaches %v", nw.Only)
	}
}
