package main

// The picture and 3D tools' installs when something goes wrong on the way: a download that hangs or keeps dropping, no
// internet, a full disk, an install stopped or Chimera ended in the middle.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// quickTries makes a download's waits short for a test.
func quickTries(t *testing.T) {
	oldStall, oldAgain := dlStall, dlAgain
	dlStall, dlAgain = 400*time.Millisecond, time.Millisecond
	t.Cleanup(func() { dlStall, dlAgain = oldStall, oldAgain })
}

// A source archive (ComfyUI's code, Hunyuan3D's, Chimera3D's) whose connection goes quiet or drops is asked for again, and
// what came before doesn't stay behind. One that isn't there isn't asked for twice, nor one that only comes slowly.
func TestAnArchiveThatHangsOrDropsIsAskedForAgain(t *testing.T) {
	quickTries(t)
	body := tarGz(t, "top", map[string]string{"main.py": "# main\n", "big.bin": string(filler(300_000, 7))}, nil)
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		n := asked.Add(1)
		if q.URL.Path == "/gone" {
			http.NotFound(w, q)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		if q.URL.Path == "/slow" { // all of it takes longer than a download may be quiet for
			for i := range 8 {
				w.Write(body[len(body)*i/8 : len(body)*(i+1)/8])
				w.(http.Flusher).Flush()
				time.Sleep(200 * time.Millisecond)
			}
			return
		}
		if n > 2 {
			w.Write(body)
			return
		}
		w.Write(body[:len(body)/2])
		w.(http.Flusher).Flush()
		if n == 1 { // it goes quiet
			<-q.Context().Done()
		}
		panic(http.ErrAbortHandler) // it drops
	}))
	defer srv.Close()
	dst := filepath.Join(t.TempDir(), "code")
	done := make(chan error, 1)
	go func() { done <- fetchTree(context.Background(), srv.URL+"/x", dst, nil) }()
	select {
	case err := <-done:
		if err != nil || asked.Load() != 3 || !fileExists(filepath.Join(dst, "main.py")) || fileExists(dst+".partial") {
			t.Errorf("after %d tries: %v", asked.Load(), err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("it hangs")
	}
	asked.Store(0)
	if err := fetchTree(context.Background(), srv.URL+"/gone", dst+"2", nil); err == nil || asked.Load() != 1 || !strings.Contains(err.Error(), "said 404") {
		t.Errorf("not there: %v after %d tries", err, asked.Load())
	}
	asked.Store(0)
	dlStall = time.Second
	if err := fetchTree(context.Background(), srv.URL+"/slow", dst+"3", nil); err != nil || asked.Load() != 1 {
		t.Errorf("a slow line: %v after %d tries", err, asked.Load())
	}
}

// A long download goes on however often its connection drops, as long as more of it comes each time. One that gets no
// further ends after its six tries.
func TestALongDownloadGoesOnThroughManyDrops(t *testing.T) {
	quickTries(t)
	body := filler(12<<20, 9)
	each := 3 << 19 // 1.5 MB a connection
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		asked.Add(1)
		from := 0
		fmt.Sscanf(q.Header.Get("Range"), "bytes=%d-", &from)
		w.Header().Set("Content-Length", fmt.Sprint(len(body)-from))
		w.WriteHeader(map[bool]int{false: http.StatusOK, true: http.StatusPartialContent}[from > 0])
		if q.URL.Path != "/stuck" {
			w.Write(body[from:min(from+each, len(body))])
			if from+each >= len(body) {
				return
			}
		}
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}))
	defer srv.Close()
	dst := filepath.Join(t.TempDir(), "model.safetensors")
	if err := fetchChecked(context.Background(), srv.URL+"/x", dst, int64(len(body)), sha256Hex(body), false, nil); err != nil || asked.Load() != 8 {
		t.Errorf("after %d tries: %v", asked.Load(), err)
	}
	asked.Store(0)
	if err := fetchChecked(context.Background(), srv.URL+"/stuck", dst+"2", int64(len(body)), sha256Hex(body), false, nil); err == nil || asked.Load() != 6 {
		t.Errorf("stuck: %v after %d tries", err, asked.Load())
	}
}

// Once nothing comes, how fast it came isn't told any more, nor how long it still takes.
func TestADownloadThatStandsStillHasNoSpeed(t *testing.T) {
	var p dlProgress
	p.reset(100 << 20)
	p.at = time.Now().Add(-3 * time.Second)
	p.add(30 << 20)
	if done, _, rate := p.get(); done != 30<<20 || rate < 5<<20 {
		t.Errorf("as it comes: %d at %.0f", done, rate)
	}
	p.at = time.Now().Add(-dlQuiet - time.Second)
	if done, _, rate := p.get(); done != 30<<20 || rate != 0 {
		t.Errorf("standing still: %d at %.0f", done, rate)
	}
}

// Why an install ended is in plain words where it's the internet or the disk, whether Chimera's own download says so or uv.
func TestWhyAnInstallEndedInPlainWords(t *testing.T) {
	away := func(url string) error {
		_, err := dlClient.Get(url)
		return fmt.Errorf("model.safetensors: %w", err)
	}
	full := "The disk is full. Make some room and try again: it goes on from what it has."
	noNet := " can't be reached from this computer now. Try again once it's on the internet: it goes on from what it has."
	for _, c := range []struct {
		err  error
		want string
	}{
		{away("https://huggingface.co.invalid/x"), "huggingface.co.invalid" + noNet},
		{away("http://127.0.0.1:1/x"), "127.0.0.1" + noNet},
		{fmt.Errorf("ComfyUI: %w", io.ErrUnexpectedEOF), "What it downloads from" + noNet},
		{errors.New("mflux didn't install: uv tool: exit status 2: error: Request failed after 3 retries / cause: Failed to fetch: https://pypi.org/simple/mflux/ / cause: error sending request for url (https://pypi.org/simple/mflux/) / cause: dns error"), "What it downloads from" + noNet},
		{fmt.Errorf("vae/x: %w", &os.LinkError{Op: "rename", Old: "/a", New: "/b", Err: syscall.ENOSPC}), full},
		{errors.New("its Python packages didn't install: uv pip: exit status 2: error: failed to write / No space left on device (os error 28)"), full},
		// what isn't either stays as it is
		{fmt.Errorf("ComfyUI: %w", &os.PathError{Op: "mkdir", Path: "/x", Err: syscall.EACCES}), "ComfyUI: mkdir /x: permission denied"},
		{errors.New("its Python packages didn't install: uv pip: exit status 2: error: no wheels for pymeshlab"), "its Python packages didn't install: uv pip: exit status 2: error: no wheels for pymeshlab"},
		{errBadDownload{"huggingface.co said 404 Not Found"}, "huggingface.co said 404 Not Found"},
	} {
		if got := installWords(c.err); got != c.want {
			t.Errorf("%v\n got %q\nwant %q", c.err, got, c.want)
		}
	}
	for host, want := range map[string]string{"huggingface.co": "Hugging Face", "cdn-lfs-us-1.hf.co": "Hugging Face", "codeload.github.com": "GitHub", "objects.githubusercontent.com": "GitHub", "storage.googleapis.com": "Google", "nothf.co": "nothf.co", "download.blender.org": "download.blender.org"} {
		if got := siteName(host); got != want {
			t.Errorf("%s is %q", host, got)
		}
	}
}

// Two installs asked for at once, with room for one: the second looks at the room again as its turn comes, and says so
// rather than filling the disk. One that has nothing left to add needs no room.
func TestAWaitingInstallLooksAtTheRoomAgain(t *testing.T) {
	r := newInstallRig(t)
	var free atomic.Int64
	free.Store(200e9)
	old := freeSpace
	freeSpace = func(string) int64 { return free.Load() }
	defer func() { freeSpace = old }()
	slow := make(chan struct{})
	r.host.slow = slow
	for _, id := range []string{"zimage", "hunyuan3d"} {
		if err := r.app.assetTools.Install(id); err != nil {
			t.Fatal(err)
		}
	}
	waitWithin(t, "the first one's download", 60*time.Second, func() bool {
		j := r.view("zimage").Job
		return j != nil && strings.HasPrefix(j.Phase, "Downloading") && j.Done > 0
	})
	free.Store(1_900_000_000) // the first took the rest
	r.host.mu.Lock()
	r.host.slow = nil
	r.host.mu.Unlock()
	close(slow)
	if v := r.waitFor(t, "hunyuan3d", "ready", "failed"); v.State != "failed" || !strings.HasPrefix(v.Note, "Hunyuan3D 3D shapes needs about ") || !strings.Contains(v.Note, "and it has 1.9 GB. Make some room and try again.") {
		t.Errorf("the second: %+v", v)
	}
	if fileExists(r.app.assetToolPaths().port) {
		t.Error("it began all the same")
	}
	if v := r.waitFor(t, "zimage", "ready", "failed"); v.State != "ready" {
		t.Fatalf("the first: %+v", v)
	}
	if err := r.app.assetTools.Install("zimage"); err != nil {
		t.Errorf("nothing to add, and it wants room: %v", err)
	}
	r.waitFor(t, "zimage", "ready")
}

// ComfyUI is started once by its install, to see that it works here, also when the install was stopped after its packages
// went in and went on later.
func TestAnInstallGoneOnWithStillTriesComfyUI(t *testing.T) {
	r := newComfyInstall(t)
	starts := filepath.Join(t.TempDir(), "starts")
	serveComfyUI(t, r, map[string]any{"starts": starts})
	slow := make(chan struct{})
	r.host.slow, r.host.slowAt = slow, "cdn/" // its models come slowly
	tools := r.app.assetTools
	if err := tools.Install("trellis"); err != nil {
		t.Fatal(err)
	}
	waitWithin(t, "its models", 60*time.Second, func() bool {
		j := r.view("trellis").Job
		return j != nil && strings.HasPrefix(j.Phase, "Downloading its models") && j.Done > 0
	})
	tools.Stop("trellis")
	if v := r.waitFor(t, "trellis", "stopped", "ready", "failed"); v.State != "stopped" {
		t.Fatalf("stopped: %+v", v)
	}
	if n := probesIn(starts); n != 0 {
		t.Fatalf("started %d times before", n)
	}
	r.host.mu.Lock()
	r.host.slow = nil
	r.host.mu.Unlock()
	close(slow)
	if v := r.installed(t, "trellis"); v.State != "ready" {
		t.Fatalf("after going on: %+v", v)
	}
	if n := probesIn(starts); n != 1 {
		t.Errorf("ComfyUI was started %d times by the install that went on, not once", n)
	}
	if v := r.installed(t, "trellis"); v.State != "ready" || probesIn(starts) != 1 {
		t.Errorf("and once more by one with nothing to do: %d starts, %+v", probesIn(starts), v)
	}

	// Taken off this computer by hand: its row says so at once, though its Head isn't asked again for minutes.
	os.RemoveAll(comfyHome())
	if v := r.view("trellis"); v.State != "missing" || !strings.HasPrefix(v.Needs, "ComfyUI, Python 3.12 and its packages") {
		t.Errorf("with its folder gone: %+v", v)
	}
}

// Chimera ending as Blender is copied out of its disk image leaves the image attached, and macOS attaches none twice: the
// next install lets go of it first. Quitting waits until an install has put such things away.
func TestBlendersDiskImageIsLetGoOf(t *testing.T) {
	if _, err := exec.LookPath("hdiutil"); err != nil {
		t.Skip("needs hdiutil for the stand-in Blender's disk image")
	}
	r := newInstallRig(t)
	isolateBlender(t)
	src := t.TempDir()
	fakeBlenderApp(t, src, "Blender.app", blenderPinned)
	p := r.app.assetToolPaths()
	dmg := p.blenderArchive(blenderBuilds["darwin/arm64"])
	os.MkdirAll(filepath.Dir(dmg), 0o755)
	if out, err := exec.Command("hdiutil", "create", "-quiet", "-volname", "Blender", "-srcfolder", src, "-format", "UDZO", "-ov", dmg).CombinedOutput(); err != nil {
		t.Skipf("hdiutil can't make a disk image here: %v %s", err, out)
	}
	body, _ := os.ReadFile(dmg)
	serveBlender(t, r.host, "darwin/arm64", body)
	mnt, err := os.MkdirTemp(t.TempDir(), "chimera-blender-")
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("hdiutil", "attach", "-nobrowse", "-readonly", "-noverify", "-mountpoint", mnt, dmg).CombinedOutput(); err != nil {
		t.Skipf("hdiutil can't attach it here: %v %s", err, out)
	}
	t.Cleanup(func() { exec.Command("hdiutil", "detach", mnt, "-force").Run() })
	if v := r.installed(t, "blender"); v.State != "ready" {
		t.Fatalf("with its image still attached: %+v", v)
	}
	if fileExists(mnt) {
		t.Error("the folder the image was at is left")
	}
	if out, _ := exec.Command("hdiutil", "info").Output(); bytes.Contains(out, []byte(dmg)) {
		t.Error("the image is still attached")
	}
}

// Quitting waits for the install it stops, so that nothing it was in the middle of is left behind.
func TestQuittingWaitsForAnInstallToStop(t *testing.T) {
	r := newInstallRig(t)
	tools := r.app.assetTools
	ended := make(chan struct{})
	tools.mu.Lock()
	tools.run = "blender"
	tools.cancel = func() {
		go func() { // it takes a moment to put its things away
			time.Sleep(300 * time.Millisecond)
			close(ended)
			tools.mu.Lock()
			tools.run, tools.cancel = "", nil
			tools.mu.Unlock()
		}()
	}
	tools.mu.Unlock()
	r.app.Shutdown()
	select {
	case <-ended:
	default:
		t.Error("Chimera was gone before the install had stopped")
	}
}

// What a tool's Install downloads from has the tools it gets first in it, and one that waited for a tool that didn't come
// says why, once.
func TestAnInstallSaysWhereAllOfItComesFrom(t *testing.T) {
	r := newInstallRig(t)
	isolateBlender(t)
	r.app.tools.ext["blender"] = ToolInfo{ID: "blender", Name: "Blender"}
	for id, want := range map[string]string{
		"zimage":  "Hugging Face, GitHub and the Python package index",
		"rig":     "blender.org, Hugging Face, GitHub and the Python package index",
		"scenes":  "blender.org, Hugging Face, GitHub and the Python package index",
		"blender": "blender.org",
	} {
		if v := r.view(id); v.From != want {
			t.Errorf("%s comes from %q, not %q", id, v.From, want)
		}
	}
	size := func(id string) float64 { d, _ := assetToolSpecOf(id); return d.SizeGB }
	if v, want := r.view("rig"), size("rig")+size("blender")+size("hunyuan3d"); math.Abs(v.SizeGB-want) > 0.001 { // not the 4 MB of its own part alone
		t.Errorf("Rigged characters says it takes %.3f GB, not %.3f", v.SizeGB, want)
	}
	tools := r.app.assetTools
	rig, _ := assetToolSpecOf("rig")
	if err := tools.depsReady(rig); err == nil || err.Error() != "Rigged characters needs Blender, which isn't installed. Try again gets it first." {
		t.Errorf("a stopped one: %v", err)
	}
	tools.jobs["blender"] = &assetJobRun{state: "failed", err: "The disk is full. Make some room and try again: it goes on from what it has."}
	if err := tools.depsReady(rig); err == nil || err.Error() != "Rigged characters needs Blender, which isn't installed: The disk is full. Make some room and try again: it goes on from what it has." {
		t.Errorf("one that failed: %v", err)
	}
}

// A tool whose Head has all it needs from an install and still says no shows what that Head says now, not what it said when
// the install ended.
func TestARowSaysWhatItsHeadSaysNow(t *testing.T) {
	r := newInstallRig(t)
	if v := r.installed(t, "zimage"); v.State != "ready" {
		t.Fatalf("installed: %+v", v)
	}
	tools := r.app.tools
	says := func(words string) {
		tools.mu.Lock()
		p := *tools.plugins["zimage-mac"]
		p.Probe.Have, p.Probe.Missing = false, []string{words}
		tools.plugins["zimage-mac"] = &p
		tools.mu.Unlock()
	}
	r.app.assetTools.jobs["zimage"] = &assetJobRun{state: "failed", err: headSaysNo + "Ollama isn't answering"}
	says("no model in Ollama can read pictures yet")
	if v := r.view("zimage"); v.State != "failed" || v.Note != headSaysNo+"no model in Ollama can read pictures yet" {
		t.Errorf("what it says now: %+v", v)
	}
	r.app.assetTools.jobs["zimage"].err = "the disk is full"
	if v := r.view("zimage"); v.Note != "the disk is full" {
		t.Errorf("another reason stays: %+v", v)
	}
}

// A Head that waited for a model (3D scenes from a picture want one that reads pictures) is asked again once one was
// downloaded from the Models page, not ten minutes later.
func TestAHeadIsAskedAgainOnceAModelHasCome(t *testing.T) {
	if findPython() == "" {
		t.Skip("the stand-in Head's probe is Python")
	}
	var here atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version": "0.40.21"}`))
		case "/api/tags":
			if here.Load() {
				w.Write([]byte(`{"models": [{"name": "qwen3.5:9b", "model": "qwen3.5:9b", "size": 5}]}`))
				return
			}
			w.Write([]byte(`{"models": []}`))
		case "/api/pull":
			here.Store(true)
			w.Write([]byte(`{"status": "success"}` + "\n"))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	a := NewApp(t.TempDir(), 0, 0, srv.URL)
	writeStandInHead(t, a.dataDir, "room-plan", ollamaHeadRun(srv.URL, filepath.Join(t.TempDir(), "probes"), "", ""))
	runToolsAndOllama(t, a)
	can := func() bool { p := a.tools.Plugin("room-plan"); return p != nil && p.Probe.Have }
	waitWithin(t, "its first probe", 30*time.Second, func() bool { p := a.tools.Plugin("room-plan"); return p != nil && !p.Probe.Have })
	waitWithin(t, "Ollama", 30*time.Second, a.ollama.Running)
	time.Sleep(500 * time.Millisecond) // it's asked again as Ollama answers: that's not what's looked at here
	if can() {
		t.Fatal("it can run without a model")
	}
	req := httptest.NewRequest("POST", "/api/ollama/pull", strings.NewReader(`{"model": "qwen3.5:9b", "list": true}`))
	req.Host = "127.0.0.1:7470"
	req.Header.Set("X-Chimera", "1")
	w := httptest.NewRecorder()
	a.routes().ServeHTTP(w, req)
	if w.Code != 200 { // it goes on by itself (pulls.go)
		t.Fatalf("the pull: %d %s", w.Code, w.Body)
	}
	waitWithin(t, "it can run once the model has come", 20*time.Second, can)
}

// The list of what this computer can do (Models → Advanced → Tools) goes by its Heads too: it doesn't send people for the
// picture and 3D tools they've installed.
func TestTheToolsListKnowsThePictureAnd3DHeads(t *testing.T) {
	r := newInstallRig(t)
	of := func(id string) ToolInfo {
		t.Helper()
		l := r.app.tools.List()
		i := slices.IndexFunc(l, func(ti ToolInfo) bool { return ti.ID == id })
		if i < 0 {
			t.Fatalf("no %s in the list", id)
		}
		return l[i]
	}
	if img, mesh := of("image_gen"), of("mesh_gen"); img.Have || !strings.Contains(img.Note, "Get Z-Image Turbo in Models → Browse") || mesh.Have || !strings.Contains(mesh.Note, "Get Hunyuan3D in Models → Browse") {
		t.Errorf("before: %+v %+v", img, mesh)
	}
	r.app.updateConfig(func(c *Config) { c.LendPlugins = true })
	for _, id := range []string{"zimage", "hunyuan3d"} {
		if v := r.installed(t, id); v.State != "ready" {
			t.Fatalf("%s: %+v", id, v)
		}
	}
	if img, mesh := of("image_gen"), of("mesh_gen"); !img.Have || img.Via != "Z-Image Turbo pictures" || img.Note != "" || !img.Lendable || !mesh.Have || mesh.Via != "Hunyuan3D textured 3D model from a picture" {
		t.Errorf("after: %+v %+v", img, mesh)
	}
	r.app.updateConfig(func(c *Config) { c.LendPlugins = false }) // and the network isn't told of what it doesn't get
	if img := of("image_gen"); !img.Have || img.Lendable {
		t.Errorf("not lent: %+v", img)
	}
}
