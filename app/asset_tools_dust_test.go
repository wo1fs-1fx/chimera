//go:build !windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Dust's row (asset_tools_dust.go), with stand-ins for everything it downloads. The Head's own jobs are in
// dust_head_test.go, which requests it takes in dust_words_test.go.

const dustArchivePath = "/ggml-org/llama.cpp/releases/download/" + llamaRelease + "/llama-" + llamaRelease + "-bin-macos-arm64.tar.gz"

// newDustRig is an install rig with the row switched on, on a Mac with 96 GB and a Blender.
func newDustRig(t *testing.T) *installRig {
	t.Helper()
	r := newInstallRig(t)
	if assetPlatform != "darwin/arm64" {
		t.Skip("the row is for Macs with Apple silicon")
	}
	isolateBlender(t)
	for _, k := range []string{"DUST_DIR", "DUST_MODEL", "DUST_MMPROJ", "DUST_LLAMA_SERVER", "SAND3D_DIR"} {
		t.Setenv(k, "")
	}
	switchDustOn(t)
	models, tree, size, sum := dustModels, sand3dTree, llamaSize, llamaSHA256
	t.Cleanup(func() { dustModels, sand3dTree, llamaSize, llamaSHA256 = models, tree, size, sum })

	dustModels = slices.Clone(models)
	for i, kind := range []string{"9b", "4b"} {
		m := &dustModels[i]
		m.files.Files = slices.Clone(m.files.Files)
		for k, head := range []string{`GGUF{"dust": "` + kind + `"}`, `GGUF{"mmproj": "` + kind + `"}`} {
			f := &m.files.Files[k]
			b := append([]byte(head), filler(300_000>>k, byte(10*i+k))...)
			f.Size, f.SHA256 = int64(len(b)), sha256Hex(b)
			r.host.files[m.files.Repo+"/"+m.files.Rev+"/"+f.Path] = b
		}
	}
	r.serveSand3D(t, `__version__ = "1.7.0"`+"\n")
	sand3dTree = unpackedSum(t, r.host.paths["/"+sand3dRepo+"/tar.gz/"+sand3dCommit])
	r.serveLlamaCpp(t, "#!/bin/sh\necho 'version: 13642 (b580dc116)'\n")

	app := fakeBlenderApp(t, t.TempDir(), "Blender.app", blenderPinned)
	r.app.tools.useBlender(filepath.Join(app, "Contents", "MacOS", "Blender"), "Blender "+blenderPinned)
	r.ram(96)
	return r
}

func (r *installRig) serveSand3D(t *testing.T, init string) {
	b := tarGz(t, "sand3d-"+sand3dCommit, map[string]string{"src/sand3d/__init__.py": init, "LICENSE": "Apache License 2.0\n", "docs/api.md": "# Sand3D\n"}, nil)
	r.host.mu.Lock()
	r.host.paths["/"+sand3dRepo+"/tar.gz/"+sand3dCommit] = b
	r.host.mu.Unlock()
}

func (r *installRig) serveLlamaCpp(t *testing.T, server string) {
	h := &llamaHost{}
	h.make(t, server, "#!/bin/sh\necho usage\n")
	r.host.mu.Lock()
	r.host.paths[dustArchivePath] = h.body
	r.host.mu.Unlock()
}

func unpackedSum(t *testing.T, archive []byte) string {
	t.Helper()
	dir := t.TempDir()
	if err := untarStrip(bytes.NewReader(archive), dir, nil); err != nil {
		t.Fatal(err)
	}
	return treeSum(dir, nil)
}

func (r *installRig) ram(gb float64) {
	r.app.sysMu.Lock()
	r.app.sys.RAMGB = gb
	r.app.sysMu.Unlock()
}

func (r *installRig) dustPlace(parts ...string) string {
	return filepath.Join(append([]string{r.home, "chimera-tools", "dust-3d"}, parts...)...)
}

// One click brings all of it: llama.cpp, Sand3D, the Dust for this Mac's memory and the Head, which finds them and can run.
func TestDustComesWithOneClick(t *testing.T) {
	r := newDustRig(t)
	v := r.view("dust")
	if v.State != "missing" || v.Name != "3D models from words" || v.Needs != "llama.cpp, Sand3D, Dust 9B (1 MB) and its Head" || v.SizeGB != 10.6 || v.Where != "this Mac" ||
		!strings.Contains(v.License, "for non-commercial use only: Sandflow gives its weights under CC BY-NC 4.0") {
		t.Fatalf("before: %+v", v)
	}
	var order []string
	for _, v := range r.app.assetTools.Views() {
		order = append(order, v.ID)
	}
	if i := slices.Index(order, "dust"); i < 1 || order[i+1] != "rig" || slices.Index(order, "hunyuan3d") > i {
		t.Errorf("its row isn't after those that make 3D models from pictures: %v", order)
	}
	// Half of one, from when Chimera ended in the middle of an earlier install, isn't built on.
	if err := os.MkdirAll(r.dustPlace(".sand3d-new", "src", "old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if v := r.installed(t, "dust"); v.State != "ready" || v.Needs != "" || v.Note != "" {
		t.Fatalf("after: %+v", v)
	}
	if fileExists(r.dustPlace("sand3d", "src", "old")) {
		t.Error("what an earlier install had left was put in place too")
	}
	for _, f := range []string{"gguf/dust-research-v1-9b.Q8_0.gguf", "gguf/dust-research-v1-9b.mmproj-f16.gguf", "sand3d/src/sand3d/__init__.py", "sand3d/LICENSE", "llama.cpp/llama-server", "llama.cpp/libggml.dylib"} {
		if !fileExists(r.dustPlace(f)) {
			t.Errorf("%s isn't there", f)
		}
	}
	left, _ := os.ReadDir(r.dustPlace())
	var names []string
	for _, e := range left {
		names = append(names, e.Name())
	}
	if strings.Join(names, " ") != "gguf llama.cpp sand3d" {
		t.Errorf("it left more than what it needs: %v", names)
	}
	if fileExists(filepath.Join(r.app.dataDir, "llama.cpp")) {
		t.Error("it put a llama.cpp where cable pairs look for theirs")
	}
	p := r.app.tools.Plugin(dustHead)
	if p == nil || !p.Probe.Have || r.app.builtinHeadsRecord()[dustHead] != embeddedHeadSum(dustHead) || r.app.ownHead(dustHead) {
		t.Fatalf("the Head: %+v", p)
	}
	if !p.Manifest.GPU || !p.needsRoom() {
		t.Error("the Head doesn't take turns with engines, as others that need the GPU do")
	}
	reads := strings.Join(p.Probe.Sandbox.Read, "\n")
	for _, d := range []string{"gguf", "llama.cpp", "sand3d/src"} {
		if !strings.Contains(reads, r.dustPlace(filepath.FromSlash(d))) {
			t.Errorf("its sandbox doesn't read %s:\n%s", d, reads)
		}
	}
	gets := r.host.gets.Load()
	if v := r.installed(t, "dust"); v.State != "ready" || r.host.gets.Load() != gets {
		t.Errorf("a second install: %+v, and it asked %d times for something", v, r.host.gets.Load()-gets)
	}
	// Something that goes missing is what it needs again, and only that.
	os.RemoveAll(r.dustPlace("sand3d"))
	if _, err := r.app.tools.refreshPlugin(p.Dir); err != nil {
		t.Fatal(err)
	}
	if v := r.view("dust"); v.State != "missing" || v.Needs != "Sand3D" {
		t.Errorf("without Sand3D: %+v", v)
	}
	if v := r.installed(t, "dust"); v.State != "ready" || r.host.gets.Load() != gets+1 {
		t.Errorf("Sand3D again: %+v, after %d downloads", v, r.host.gets.Load()-gets)
	}
	// One that an earlier Chimera had put there makes way for this one's.
	if err := os.WriteFile(r.dustPlace("llama.cpp", dustMark), []byte("b10001\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if n := r.app.dustNeed(r.app.assetToolPaths()); strings.Join(n.parts, ", ") != "llama.cpp" || n.bytes != llamaSize {
		t.Errorf("with an older llama.cpp of Chimera's: %+v", n)
	}
	if v := r.installed(t, "dust"); v.State != "ready" || r.host.gets.Load() != gets+2 {
		t.Errorf("the newer llama.cpp: %+v, after %d downloads", v, r.host.gets.Load()-gets)
	}
	if b, _ := os.ReadFile(r.dustPlace("llama.cpp", dustMark)); string(b) != llamaRelease+"\n" {
		t.Errorf("it's marked %q", b)
	}
}

// Parts somebody put there by hand (they have no mark of Chimera's) are used as they are.
func TestDustUsesPartsPutThereByHand(t *testing.T) {
	r := newDustRig(t)
	for name, text := range map[string]string{"llama.cpp/llama-server": "#!/bin/sh\necho mine\n", "sand3d/src/sand3d/__init__.py": "__version__ = \"1.7.0\"  # mine\n"} {
		if err := os.MkdirAll(filepath.Dir(r.dustPlace(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(r.dustPlace(name), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if v := r.installed(t, "dust"); v.State != "ready" || r.host.gets.Load() != 2 {
		t.Fatalf("%+v, after %d downloads", v, r.host.gets.Load())
	}
	for _, name := range []string{"llama.cpp/llama-server", "sand3d/src/sand3d/__init__.py"} {
		if b, _ := os.ReadFile(r.dustPlace(name)); !strings.Contains(string(b), "mine") {
			t.Errorf("%s was replaced: %q", name, b)
		}
	}
}

// A Mac with 16 GB gets the smaller Dust, one with less none, and a PC is told it's for Macs. What's there already is used,
// whatever the Mac's memory.
func TestWhichDustAComputerGets(t *testing.T) {
	r := newDustRig(t)
	for _, c := range []struct {
		ram                float64
		state, needs, note string
		size               float64
	}{
		{23, "missing", "llama.cpp, Sand3D, Dust 4B (1 MB) and its Head", "", 5.9},
		{24, "missing", "llama.cpp, Sand3D, Dust 9B (1 MB) and its Head", "", 10.6},
		{8, "unsupported", "", "This needs a Mac with 16 GB of memory or more, and this one has 8 GB.", 10.6},
	} {
		r.ram(c.ram)
		if v := r.view("dust"); v.State != c.state || v.Needs != c.needs || v.Note != c.note || v.SizeGB != c.size {
			t.Errorf("%v GB: %+v", c.ram, v)
		}
	}
	// In the first seconds the memory comes from the system itself.
	r.ram(0)
	read := readMemory
	t.Cleanup(func() { readMemory = read })
	for all, size := range map[int64]float64{16: 5.9, 64: 10.6} {
		readMemory = func() (memoryRead, bool) { return memoryRead{all: all << 30}, true }
		if v := r.view("dust"); v.SizeGB != size {
			t.Errorf("%d GB, before Chimera has looked at the computer: %+v", all, v)
		}
	}
	r.ram(16)
	if v := r.installed(t, "dust"); v.State != "ready" || !fileExists(r.dustPlace("gguf", "dust-research-v1-4b.Q8_0.gguf")) || fileExists(r.dustPlace("gguf", "dust-research-v1-9b.Q8_0.gguf")) {
		t.Fatalf("a 16 GB Mac: %+v", v)
	}
	r.ram(96)
	if v := r.view("dust"); v.State != "ready" || v.Needs != "" {
		t.Errorf("the smaller one on a bigger Mac: %+v", v)
	}
	os.RemoveAll(r.dustPlace("sand3d"))
	if n := r.app.dustNeed(r.app.assetToolPaths()); strings.Join(n.parts, ", ") != "Sand3D" {
		t.Errorf("the smaller one is enough there too: %+v", n)
	}
	gets := r.host.gets.Load()
	if v := r.installed(t, "dust"); v.State != "ready" || r.host.gets.Load() != gets+1 || fileExists(r.dustPlace("gguf", "dust-research-v1-9b.Q8_0.gguf")) {
		t.Errorf("it got the bigger one as well: %+v, after %d downloads", v, r.host.gets.Load()-gets)
	}

	old := assetPlatform
	t.Cleanup(func() { assetPlatform = old })
	fresh := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	for _, on := range []string{"darwin/amd64", "windows/amd64", "linux/amd64", "linux/arm64"} {
		assetPlatform = on
		i := slices.IndexFunc(fresh.assetTools.Views(), func(v AssetToolView) bool { return v.ID == "dust" })
		if i < 0 {
			t.Fatalf("%s: no row", on)
		}
		if v := fresh.assetTools.Views()[i]; v.State != "unsupported" || v.Note != "Chimera installs this on Macs with Apple silicon for now." {
			t.Errorf("%s: %+v", on, v)
		}
		if err := fresh.assetTools.Install("dust"); err == nil || !strings.Contains(err.Error(), "on Macs with Apple silicon") {
			t.Errorf("%s: Install said %v", on, err)
		}
	}
}

// A llama.cpp that Chimera has for cable pairs already is copied, not downloaded again; the pairs' own stays as it is.
func TestDustCopiesThePairsLlamaCpp(t *testing.T) {
	r := newDustRig(t)
	theirs := ownLlamaDir(r.app.dataDir, llamaRelease)
	need := func() int64 { return r.app.dustNeed(r.app.assetToolPaths()).bytes }
	all := need()
	have := func(dir string) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, n := range []string{"llama-server", "ggml-rpc-server"} {
			if err := os.WriteFile(filepath.Join(dir, n), []byte("#!/bin/sh\necho 'the one of the pairs'\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	have(ownLlamaDir(r.app.dataDir, "b10001"))
	if r.app.llamaHere() != "" || need() != all {
		t.Error("another release of it counts as this one")
	}
	have(theirs)
	if need() != all-llamaSize {
		t.Errorf("it would download %d with it there, and %d without", need(), all)
	}
	r.host.mu.Lock()
	delete(r.host.paths, dustArchivePath)
	r.host.mu.Unlock()
	if v := r.installed(t, "dust"); v.State != "ready" {
		t.Fatalf("%+v", v)
	}
	b, _ := os.ReadFile(r.dustPlace("llama.cpp", "llama-server"))
	if !strings.Contains(string(b), "the one of the pairs") || !fileExists(filepath.Join(theirs, "llama-server")) || fileExists(filepath.Join(theirs, dustMark)) {
		t.Errorf("the copy: %q", b)
	}
}

// An install that's stopped goes on from there, and one that fails says why and leaves nothing half done.
func TestDustsInstallThatStopsOrFails(t *testing.T) {
	r := newDustRig(t)
	fails := func(want string) {
		t.Helper()
		if v := r.installed(t, "dust"); v.State != "failed" || !strings.Contains(v.Note, want) {
			t.Errorf("want %q: %+v", want, v)
		}
		if left, _ := filepath.Glob(r.dustPlace(".*-new")); len(left) > 0 {
			t.Errorf("half of one is left: %v", left)
		}
	}
	// No room on the disk.
	room := freeSpace
	freeSpace = func(string) int64 { return 1_900_000_000 }
	if err := r.app.assetTools.Install("dust"); err == nil || !strings.Contains(err.Error(), "3D models from words needs about 2.1 GB free on this Mac") {
		t.Errorf("no room: %v", err)
	}
	freeSpace = room

	// A llama.cpp that doesn't start here, and one that isn't what it should be.
	good := r.host.paths[dustArchivePath]
	size, sum := llamaSize, llamaSHA256
	r.serveLlamaCpp(t, "#!/bin/sh\necho 'dyld: symbol not found' >&2\nexit 1\n")
	fails("llama.cpp: It's downloaded, but its llama-server doesn't start here (exit status 1): dyld: symbol not found")
	if fileExists(r.dustPlace("llama.cpp")) {
		t.Error("a llama.cpp that doesn't start was put in place")
	}
	// Stopped while it's tried, it's stopped: that isn't a failure.
	r.serveLlamaCpp(t, "#!/bin/sh\nexec sleep 60\n")
	if err := r.app.assetTools.Install("dust"); err != nil {
		t.Fatal(err)
	}
	waitWithin(t, "the try", 20*time.Second, func() bool {
		j := r.view("dust").Job
		return j != nil && j.Phase == "Starting llama.cpp once to check it"
	})
	r.app.assetTools.Stop("dust")
	if v := r.waitFor(t, "dust", "stopped", "failed"); v.State != "stopped" || v.Note != "" {
		t.Errorf("stopped in the middle of the try: %+v", v)
	}
	llamaSize, llamaSHA256 = size, sum
	r.host.mu.Lock()
	r.host.paths[dustArchivePath] = filler(int(size), 9)
	r.host.mu.Unlock()
	fails("llama.cpp: it came out different from the published file")
	r.host.mu.Lock()
	r.host.paths[dustArchivePath] = good
	r.host.mu.Unlock()

	// Another Sand3D than the one it should be.
	r.serveSand3D(t, `__version__ = "1.7.0"  # and something nobody asked for`)
	fails("Sand3D: what came isn't the version it should be, so it was thrown away")
	if fileExists(r.dustPlace("sand3d")) {
		t.Error("the wrong Sand3D was put in place")
	}
	// A folder of the person's own where it goes.
	if err := os.MkdirAll(r.dustPlace("sand3d", "my own"), 0o755); err != nil {
		t.Fatal(err)
	}
	fails("Sand3D: there's a folder of your own at ~/chimera-tools/dust-3d/sand3d, where Sand3D goes. Move it somewhere else, then install this")
	if !fileExists(r.dustPlace("sand3d", "my own")) {
		t.Error("the person's own folder is gone")
	}
	os.RemoveAll(r.dustPlace("sand3d"))
	r.serveSand3D(t, `__version__ = "1.7.0"`+"\n")

	// Stopped in the middle of the model, it goes on from there.
	llamaGets := r.host.gets.Load()
	r.host.mu.Lock()
	r.host.slow = make(chan struct{})
	r.host.mu.Unlock()
	if v := r.view("dust"); v.Needs != "Sand3D, Dust 9B (1 MB) and its Head" {
		t.Errorf("llama.cpp is there by now: %+v", v)
	}
	// Sand3D is a small file the slow host never finishes: put it in place first, as an earlier install had.
	r.host.slow = nil
	if err := r.dustSand3DOnly(t); err != nil {
		t.Fatal(err)
	}
	r.host.mu.Lock()
	r.host.slow = make(chan struct{})
	r.host.mu.Unlock()
	if err := r.app.assetTools.Install("dust"); err != nil {
		t.Fatal(err)
	}
	part := r.dustPlace("gguf", "dust-research-v1-9b.Q8_0.gguf.incomplete")
	whole := dustModels[0].files.Files[0].Size
	waitWithin(t, "half of the model", 20*time.Second, func() bool { return partSize(part, whole) >= whole/2 })
	if v := r.view("dust"); v.State != "running" || v.Job.Phase != "Downloading Dust 9B from Hugging Face" || v.Job.Total != dustModels[0].files.size() {
		t.Errorf("while it downloads: %+v %+v", v, v.Job)
	}
	r.app.assetTools.Stop("dust")
	if v := r.waitFor(t, "dust", "stopped"); !strings.HasPrefix(v.Needs, "Dust 9B (") {
		t.Errorf("stopped: %+v", v)
	}
	r.host.mu.Lock()
	r.host.slow = nil
	r.host.mu.Unlock()
	ranges := r.host.ranges.Load()
	if v := r.installed(t, "dust"); v.State != "ready" || r.host.ranges.Load() == ranges {
		t.Errorf("it didn't go on from where it was: %+v (%d, %d)", v, ranges, llamaGets)
	}
}

// dustSand3DOnly puts Sand3D in its place as the install does.
func (r *installRig) dustSand3DOnly(t *testing.T) error {
	t.Helper()
	p := r.app.assetToolPaths()
	return p.dustSand3D().put("Sand3D", func(next string) error {
		return fetchTree(context.Background(), codeloadBase+"/"+sand3dRepo+"/tar.gz/"+sand3dCommit, next, nil)
	})
}

// Until a real Dust has run through all of it, nothing of it shows: no row, no install, no Head written, and no request goes
// another way, also where the person has a Head of that name of their own.
func TestDustStaysOffUntilItsTried(t *testing.T) {
	if dustTried {
		t.Skip("it has been tried")
	}
	if dustOn {
		t.Fatal("it's on without having been tried")
	}
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	for _, on := range []string{"darwin/arm64", "windows/amd64", "linux/amd64"} {
		old := assetPlatform
		assetPlatform = on
		for _, v := range a.assetTools.Views() {
			if v.ID == "dust" || v.Head() || strings.Contains(strings.ToLower(v.Name+v.What+v.License), "dust") {
				t.Errorf("%s: %+v", on, v)
			}
		}
		if err := a.assetTools.Install("dust"); err == nil || err.Error() != `there's no tool called "dust"` {
			t.Errorf("%s: Install said %v", on, err)
		}
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/asset-tools/dust/install", nil)
		req.Header.Set("X-Chimera", "1")
		req.Host = "127.0.0.1"
		a.handler().ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: the page's Install said %d %s", on, w.Code, w.Body)
		}
		assetPlatform = old
	}
	a.assetTools.UpdateHeads()
	if fileExists(filepath.Join(a.dataDir, "plugins", dustHead)) {
		t.Error("its Head was written")
	}

	// The person's own Dust among the network's Heads: ranked as it always was, by its words alone.
	heads := append(poolHeads(t), poolHead{Device: "FX3", PluginInfo: headInRepo(t, dustHead)}, poolHead{Device: "FX3", PluginInfo: headInRepo(t, "trellis-3d")})
	h, asker := poolHub(t, heads, true)
	for _, q := range append(slices.Clone(dustNamedRequests), "make a 3d model of a chair", "turn this into 3d", "a cad part with two holes") {
		for _, mime := range []string{"", "image/jpeg"} {
			cs := h.pluginCandidatesLocked(asker, q, mime, false, pluginScope{})
			by := slices.Clone(cs)
			rankPluginCandidates(by)
			local := pluginCandidatesFrom(headsOn(heads, "FX3"), q, mime)
			byLocal := slices.Clone(local)
			rankPluginCandidates(byLocal)
			if showRanked(cs) != showRanked(by) || showRanked(local) != showRanked(byLocal) {
				t.Errorf("%q is ranked another way: %s, and by the words alone %s", q, showRanked(cs), showRanked(by))
			}
		}
	}
}

// Head is whether a row says anything of Dust's Head.
func (v AssetToolView) Head() bool { return strings.Contains(v.Needs+v.Note, dustHead) }

// A Dust somebody set up by hand is theirs: the row has nothing to add to it, and its Install never replaces it.
func TestAnOwnDustStaysAsItIs(t *testing.T) {
	r := newDustRig(t)
	own := filepath.Join(r.app.dataDir, "plugins", dustHead)
	if err := os.MkdirAll(own, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"plugin.json": `{"chimera_plugin": 1, "id": "dust-3d", "name": "Dust 3D models written as Sand3D programs", "version": "0.1.1", "summary": "my own",
			"accepts": ["image/png"], "optional_input": true, "produces": ["model/gltf-binary"], "entry": "run.py", "interpreter": "python3", "gpu": true}`,
		"run.py": "import json\nprint(json.dumps({\"have\": True, \"missing\": []}))\n",
	}
	put := func() {
		for n, text := range files {
			if err := os.WriteFile(filepath.Join(own, n), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := r.app.tools.refreshPlugin(own); err != nil {
			t.Fatal(err)
		}
	}
	put()
	if v := r.view("dust"); v.State != "ready" || v.Needs != "" {
		t.Errorf("one that works: %+v", v)
	}
	files["run.py"] = "import json\nprint(json.dumps({\"have\": False, \"missing\": [\"the drive with the model isn't plugged in\"]}))\n"
	put()
	if v := r.view("dust"); v.State != "missing" || v.Needs != "" || v.Note != "Your own dust-3d Head is installed here, which Chimera leaves as it is. It says: the drive with the model isn't plugged in" {
		t.Errorf("one that can't run now: %+v", v)
	}
	gets := r.host.gets.Load()
	if v := r.installed(t, "dust"); v.State != "failed" || !strings.Contains(v.Note, "your own dust-3d Head is installed here, which Chimera leaves as it is") {
		t.Errorf("its Install: %+v", v)
	}
	r.app.assetTools.UpdateHeads()
	for n, text := range files {
		if b, _ := os.ReadFile(filepath.Join(own, n)); string(b) != text {
			t.Errorf("their %s was changed", n)
		}
	}
	if r.host.gets.Load() != gets || fileExists(r.dustPlace()) {
		t.Error("something was downloaded for a Head that doesn't use it")
	}
	r.ram(8)
	if v := r.view("dust"); v.State == "unsupported" {
		t.Errorf("their own on a Mac Chimera would give none: %+v", v)
	}
}

// What an install without Blender asks for: Blender first, by its own row.
func TestDustNeedsBlender(t *testing.T) {
	r := newDustRig(t)
	r.app.tools.useBlender("", "")
	r.app.tools.mu.Lock()
	r.app.tools.ext["blender"] = ToolInfo{ID: "blender", Name: "Blender"}
	r.app.tools.mu.Unlock()
	if v := r.view("dust"); !strings.HasPrefix(v.Needs, "Blender, llama.cpp, Sand3D, Dust 9B (") || v.NeedGB < r.view("blender").NeedGB {
		t.Errorf("%+v", v)
	}
	serveBlender(t, r.host, "darwin/arm64", []byte("not a disk image"))
	if err := r.app.assetTools.Install("dust"); err != nil {
		t.Fatal(err)
	}
	if v := r.waitFor(t, "dust", "failed", "ready"); v.State != "failed" || !strings.Contains(v.Note, "3D models from words needs Blender, which isn't installed") {
		t.Errorf("%+v", v)
	}
	if fileExists(r.dustPlace()) {
		t.Error("it downloaded its own parts for nothing")
	}
}

// Before Dust starts, Ollama lets go of what nobody is using, when there isn't memory for both; else its models stay.
func TestOllamasIdleModelsMakeRoomForDust(t *testing.T) {
	var mu sync.Mutex
	var gone []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/api/version":
			io.WriteString(w, `{"version": "0.40.21"}`)
		case "/api/tags", "/api/ps":
			io.WriteString(w, `{"models": [{"name": "small:4b", "model": "small:4b", "size": 4000000000}]}`)
		case "/api/show":
			io.WriteString(w, `{"capabilities": ["completion"]}`)
		case "/api/generate":
			var req map[string]any
			_ = json.NewDecoder(q.Body).Decode(&req)
			if req["keep_alive"] == float64(0) {
				mu.Lock()
				gone = append(gone, fmt.Sprint(req["model"]))
				mu.Unlock()
			}
			io.WriteString(w, `{"done": true}`)
		default:
			http.NotFound(w, q)
		}
	}))
	defer srv.Close()
	r := newDustRig(t)
	a := NewApp(t.TempDir(), 0, 0, srv.URL)
	a.ollama.check()
	if !a.ollama.Running() {
		t.Fatal("the stand-in Ollama doesn't count as running")
	}
	free, wait := freeMemoryNow, freeBesideWait
	freeBesideWait = 25 * time.Millisecond // this Ollama never says that a model has gone
	t.Cleanup(func() { freeMemoryNow, freeBesideWait = free, wait })
	at := func(gb float64, head string) string {
		freeMemoryNow = func() (int64, bool) { return int64(gb * 1e9), true }
		mu.Lock()
		gone = nil
		mu.Unlock()
		a.ollamaMakesRoom(context.Background(), a.roomFor(head))
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(gone, " ")
	}
	// Nothing of Chimera's is there: whatever Dust there is, it's the person's own, and may be big.
	if got := at(30, dustHead) + "|" + at(50, dustHead) + "|" + at(30, "zimage-mac"); got != "small:4b||small:4b" {
		t.Errorf("a Dust of their own: %q", got)
	}
	if err := os.MkdirAll(r.dustPlace("gguf"), 0o755); err != nil {
		t.Fatal(err)
	}
	big := dustModels[0].files.Files
	for _, f := range big {
		if err := os.WriteFile(r.dustPlace("gguf", f.Path), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(r.dustPlace("gguf", f.Path), f.Size); err != nil {
			t.Fatal(err)
		}
	}
	if got := at(3, dustHead) + "|" + at(4, dustHead); got != "small:4b|" {
		t.Errorf("Chimera's own, which wants 3 GB and its files: %q", got)
	}
	// It does so before each of its jobs (this one ends at once: the llama.cpp here is only good for a try).
	if v := r.installed(t, "dust"); v.State != "ready" {
		t.Fatalf("%+v", v)
	}
	if _, err := a.installBuiltinHead(dustHead); err != nil {
		t.Fatal(err)
	}
	dustTools(t, a, filepath.Join(fakeBlenderApp(t, t.TempDir(), "Blender.app", blenderPinned), "Contents", "MacOS", "Blender"), resolved(findPython()))
	freeMemoryNow = func() (int64, bool) { return 1e9, true }
	mu.Lock()
	gone = nil
	mu.Unlock()
	res := a.runPlugin(context.Background(), "s", dustHead, dustAsk("a stool"), nil)
	mu.Lock()
	if strings.Join(gone, " ") != "small:4b" {
		t.Errorf("before a job it let go of %q (the job: %+v)", gone, res)
	}
	mu.Unlock()
	// One of the person's own may be bigger than Chimera's files beside it.
	if err := os.WriteFile(filepath.Join(a.dataDir, "plugins", dustHead, "run.py"), []byte("print('mine')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := at(20, dustHead); got != "small:4b" || !a.ownHead(dustHead) {
		t.Errorf("their own Head with Chimera's files there: %q", got)
	}
	dustOn = false
	if got := at(30, dustHead) + "|" + at(50, dustHead); got != "small:4b|" {
		t.Errorf("switched off, one of their own is a Head as any other: %q", got)
	}
}

// The pins, against Hugging Face's own pages at their revisions (each file's name, size and SHA-256 stand in a few lines of
// text there), and the real Sand3D as it unpacks. CHIMERA_TEST_NET=1 asks the pages; CHIMERA_TEST_SAND3D names a folder
// Sand3D 1.7.0's archive was unpacked into.
func TestDustsPins(t *testing.T) {
	for _, m := range dustModels {
		if n := float64(m.files.size()+llamaRoom+sand3dRoom) / 1e9; n > m.sizeGB+0.1 || n < m.sizeGB-0.1 {
			t.Errorf("%s takes %.2f GB, and its row says %v", m.name, n, m.sizeGB)
		}
		if len(m.files.Rev) != 40 || len(m.files.Files) != 2 || strings.Contains(m.files.Files[0].Path, "mmproj") || !strings.Contains(m.files.Files[1].Path, "mmproj") {
			t.Errorf("%s: %+v", m.name, m.files)
		}
	}
	if dir := os.Getenv("CHIMERA_TEST_SAND3D"); dir != "" {
		if got := treeSum(dir, nil); got != sand3dTree {
			t.Errorf("Sand3D in %s has the sum %s, want %s", dir, got, sand3dTree)
		}
		if b, _ := os.ReadFile(filepath.Join(dir, "src", "sand3d", "__init__.py")); !strings.Contains(string(b), `__version__ = "`+sand3dVersion+`"`) {
			t.Error("its version isn't " + sand3dVersion)
		}
	}
	if os.Getenv("CHIMERA_TEST_NET") != "1" {
		t.Skip("looks at pages on Hugging Face and asks GitHub for sizes; CHIMERA_TEST_NET=1 runs it")
	}
	// Every address answers, with the size it should have (a HEAD, so nothing is downloaded).
	head := func(url string, size int64) {
		resp, err := http.Head(url)
		if err != nil {
			t.Errorf("%s: %v", url, err)
			return
		}
		resp.Body.Close()
		if resp.StatusCode != 200 || size > 0 && resp.ContentLength != size {
			t.Errorf("%s says %d, %d bytes, want %d", url, resp.StatusCode, resp.ContentLength, size)
		}
	}
	head(githubBase+dustArchivePath, llamaSize)
	head(codeloadBase+"/"+sand3dRepo+"/tar.gz/"+sand3dCommit, 0) // GitHub doesn't say how big it is before it's made
	for _, m := range dustModels {
		for _, f := range m.files.Files {
			head(m.files.url(f), f.Size)
		}
	}
	for _, m := range dustModels {
		for _, f := range m.files.Files {
			resp, err := http.Get(strings.Replace(m.files.url(f), "/resolve/", "/raw/", 1))
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 1000))
			resp.Body.Close()
			if want := fmt.Sprintf("oid sha256:%s\nsize %d\n", f.SHA256, f.Size); resp.StatusCode != 200 || !strings.Contains(string(b), want) {
				t.Errorf("%s says %d: %q, want %q in it", f.Path, resp.StatusCode, b, want)
			}
		}
	}
}

// The room the row asks for is what a Dust and the rest take: the Head's own figure for the memory stands in its program.
func TestWhatTheRowSaysOfDustsMemory(t *testing.T) {
	py := findPython()
	if py == "" {
		t.Skip("no Python here")
	}
	cmd := exec.Command(py, "-c", "import sys\nsys.path.insert(0, sys.argv[1])\nimport run\nprint(run.WORKS_WITH)", absPath(filepath.Join("..", "heads", dustHead)))
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1", "HOME="+t.TempDir())
	out, err := cmd.Output()
	var with float64
	if _, scan := fmt.Sscan(string(out), &with); err != nil || scan != nil {
		t.Fatalf("%v %q", err, out)
	}
	small, big := float64(dustModels[len(dustModels)-1].files.Files[0].Size)/1e9+with, float64(dustModels[0].files.size())/1e9+with
	if !strings.Contains(dustSpec.What, fmt.Sprintf("It wants %.0f to %.0f GB of memory free while it works.", small+0.499, big+0.499)) {
		t.Errorf("the smaller Dust wants %.1f GB for words, the bigger one %.1f with a picture, and the row says: %s", small, big, dustSpec.What)
	}
}
