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
	"syscall"
	"testing"
	"time"
)

// hydraHost is a stand-in for GitHub with a small Hydra 1.0 in two files.
type hydraHost struct {
	srv   *httptest.Server
	parts map[string][]byte

	mu     sync.Mutex
	asked  []string      // each request's file, and the bytes it asked for
	hold   chan struct{} // when set, an answer stops after half of what's asked until this closes
	status int           // when set, what it answers instead
}

// newHydraHost puts a small model where Hydra 1.0 is, and has Chimera look for it there.
func newHydraHost(t *testing.T) (*hydraHost, []byte) {
	t.Helper()
	model := append([]byte("GGUF"), filler(3<<20, 7)...)
	h := &hydraHost{parts: map[string][]byte{"model.part-aa": model[:2<<20], "model.part-ab": model[2<<20:]}}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Base(r.URL.Path)
		b, ok := h.parts[name]
		h.mu.Lock()
		h.asked = append(h.asked, strings.TrimSpace(name+" "+r.Header.Get("Range")))
		hold, status := h.hold, h.status
		h.mu.Unlock()
		switch {
		case status != 0:
			w.WriteHeader(status)
			return
		case !ok || filepath.Dir(r.URL.Path)+"/" != hydraRelease.Path:
			http.NotFound(w, r)
			return
		}
		if hold != nil {
			w.Header().Set("Content-Length", fmt.Sprint(len(b)))
			w.Write(b[:len(b)/2])
			w.(http.Flusher).Flush()
			select {
			case <-hold:
			case <-r.Context().Done():
			}
			return
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
	}))
	t.Cleanup(h.srv.Close)
	base, release := githubBase, hydraRelease
	t.Cleanup(func() { githubBase, hydraRelease = base, release })
	githubBase = h.srv.URL
	hydraRelease = hydraFiles{Path: release.Path, Digest: "sha256:" + sha256Hex(model), Parts: []hydraPart{
		{"model.part-aa", 2 << 20, sha256Hex(h.parts["model.part-aa"])},
		{"model.part-ab", int64(len(model) - 2<<20), sha256Hex(h.parts["model.part-ab"])}}}
	return h, model
}

func (h *hydraHost) set(fn func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	fn()
}

func (h *hydraHost) requests() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.asked)
}

// hydraApp is a Chimera with a stand-in Ollama that has one other model, and its data folder's.
func hydraApp(t *testing.T, dataDir string) (*App, *fakeOllama) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("OLLAMA_MODELS", "")
	fo := &fakeOllama{models: []string{"mid:8b"}, blobs: map[string][]byte{}, show: map[string]ollamaShowFull{}}
	srv := httptest.NewServer(fo)
	t.Cleanup(srv.Close)
	a := NewApp(dataDir, 0, 0, srv.URL)
	a.ollama.check()
	return a, fo
}

// ask presses a button of the row; what comes back is the error the page shows.
func hydraPress(t *testing.T, a *App, what string) string {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/helper/"+what, nil)
	req.Header.Set("X-Chimera", "1")
	req.Host = "127.0.0.1"
	rr := httptest.NewRecorder()
	a.handler().ServeHTTP(rr, req)
	var e struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &e)
	if (rr.Code == 200) != (e.Error == "") {
		t.Fatalf("%s: %d %s", what, rr.Code, rr.Body)
	}
	return e.Error
}

// until waits for the row to be as said, and gives it.
func hydraUntil(t *testing.T, a *App, what string, ok func(HelperView) bool) HelperView {
	t.Helper()
	for end := time.Now().Add(60 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		v := a.buildState().Helper
		if ok(v) {
			return v
		}
		if time.Now().After(end) {
			t.Fatalf("never %s: %+v %+v", what, v, v.Get)
		}
	}
}

func hydraOver(v HelperView) bool { return v.Get == nil || v.Get.State != "running" }

// Somebody whose network has no Hydra 1.0, or who has none, gets it with one click: both its files from GitHub,
// checked, put together and given to Ollama with what the release says of it, as a copy from the host is.
func TestHydraComesFromItsReleaseWhereNoHostHasIt(t *testing.T) {
	gh, model := newHydraHost(t)
	a, fo := hydraApp(t, t.TempDir())
	v := a.buildState().Helper
	if v.Installed || v.Offered || v.Get == nil || v.Get.State != "" || v.Get.Done != 0 || v.Get.Total != int64(len(model)) || v.Get.NeedGB != 1 {
		t.Fatalf("before: %+v %+v", v, v.Get)
	}
	if e := hydraPress(t, a, "get"); e != "" {
		t.Fatal(e)
	}
	v = hydraUntil(t, a, "over", hydraOver)
	if !v.Installed || v.Get != nil {
		t.Fatalf("after: %+v %+v", v, v.Get)
	}
	if got := gh.requests(); !slices.Equal(got, []string{"model.part-aa", "model.part-ab"}) {
		t.Errorf("asked GitHub for %q", got)
	}
	fo.mu.Lock()
	defer fo.mu.Unlock()
	if !bytes.Equal(fo.blobs[hydraRelease.Digest], model) || len(fo.creates) != 1 {
		t.Fatalf("Ollama got %d bytes and %d models to make", len(fo.blobs[hydraRelease.Digest]), len(fo.creates))
	}
	c := fo.creates[0]
	params, _ := json.Marshal(c["parameters"])
	if c["model"] != "hydra:1.0" || fmt.Sprint(c["files"]) != "map[hydra-1.0.gguf:"+hydraRelease.Digest+"]" ||
		string(params) != `{"num_predict":4096,"repeat_penalty":1,"stop":["\u003c|im_start|\u003e","\u003c|im_end|\u003e"],"temperature":0.7,"top_k":20,"top_p":0.8}` ||
		sha256Hex([]byte(fmt.Sprint(c["template"]))) != "eade0a07cac7712787bbce23d12f9306adb4781d873d1df6e16f7840fa37afec" ||
		sha256Hex([]byte(fmt.Sprint(c["license"]))) != "d18a5cc71b84bc4af394a31116bd3932b42241de70c77d2b76d69a314ec8aa12" { // as the Hydra 1.0 that was tested has them
		t.Errorf("Ollama was asked to make %v with %s", c["model"], params)
	}
	if fileExists(a.hydraDir()) {
		t.Error("what was downloaded is still there beside the model")
	}
	if e := hydraPress(t, a, "get"); e != "Hydra 1.0 is on this computer already." {
		t.Errorf("once it's here: %q", e)
	}
	if e := hydraPress(t, a, "stop"); e != "Hydra 1.0 isn't being downloaded now." {
		t.Errorf("nothing to stop: %q", e)
	}
}

// The Modelfile Chimera carries is the release's, and is read as Ollama reads it.
func TestHydrasModelfileIsTheReleases(t *testing.T) {
	if got := sha256Hex([]byte(hydraModelfile)); got != "9881134b3a583d6e552bd0a29d86ceffa0aa02f1c0211e29b2a9b89210f1efb9" {
		t.Errorf("helper_hydra.modelfile isn't the release's: %s", got)
	}
	off := hydraOffer()
	if off.Model != helperModel || off.Size != 2889512416 || off.Digest != "sha256:d2e366efe862ddea799db18e042add7162af388f48dfd7d7723d37e7c2e4fe81" || off.System != "" ||
		!strings.HasPrefix(off.Template, "{{- $lastUserIdx := -1 -}}\n") || !strings.HasSuffix(off.Template, "\n{{- end }}") || !strings.HasSuffix(off.License, "limitations under the License.") {
		t.Errorf("read as %+v", off)
	}
	got := readModelfile("# made up\nFROM ./x.gguf\nSYSTEM \"\"\"You are\nkind.\"\"\"\nTEMPLATE {{ .Prompt }}\nPARAMETER stop \"<|end|>\"\nPARAMETER temperature 0.5\nLICENSE \"\"\"MIT\"\"\"")
	if got.System != "You are\nkind." || got.Template != "{{ .Prompt }}" || got.License != "MIT" || fmt.Sprint(got.Parameters) != "map[stop:[<|end|>] temperature:0.5]" {
		t.Errorf("a made-up one: %+v", got)
	}
}

// Stopped, it keeps what has come: the row says so in every window and after Chimera was closed, and the next
// click goes on from there.
func TestHydrasDownloadGoesOnFromWhereItWasStopped(t *testing.T) {
	gh, model := newHydraHost(t)
	data := t.TempDir()
	a, _ := hydraApp(t, data)
	gh.set(func() { gh.hold = make(chan struct{}) })
	if e := hydraPress(t, a, "get"); e != "" {
		t.Fatal(e)
	}
	half := int64(1 << 20)
	hydraUntil(t, a, "half of its first file here", func(v HelperView) bool { return v.Get != nil && v.Get.Doing == "download" && v.Get.Done == half })
	const already = "Hydra 1.0 is already being set up on this computer."
	if e := hydraPress(t, a, "get"); e != already {
		t.Errorf("a second click: %q", e)
	}
	if err := a.installHelper(context.Background(), func(string, int64, int64) {}); err == nil || err.Error() != already {
		t.Errorf("copied from the host meanwhile: %v", err)
	}
	// Quitting names it, and an update doesn't wait for it.
	if w := a.workNow().words(); !slices.Equal(w, []string{"Hydra 1.0 is being downloaded (what has come is kept for next time)"}) || len(a.inTheWay()) != 0 {
		t.Errorf("under way: %q, in an update's way: %v", w, a.inTheWay())
	}
	if e := hydraPress(t, a, "stop"); e != "" {
		t.Fatal(e)
	}
	v := hydraUntil(t, a, "stopped", hydraOver)
	if v.Installed || v.Get.State != "stopped" || v.Get.Done != half || len(a.workNow().Items) != 0 {
		t.Fatalf("stopped: %+v %+v", v, v.Get)
	}

	// Another time: Chimera was closed in the meantime.
	b, fo := hydraApp(t, data)
	if v := b.buildState().Helper; v.Get == nil || v.Get.State != "" || v.Get.Done != half {
		t.Fatalf("opened again: %+v %+v", v, v.Get)
	}
	b.helper.installing = true // a copy from the host is under way
	if e := hydraPress(t, b, "get"); e != already {
		t.Errorf("downloaded while it's copied from the host: %q", e)
	}
	b.helper.installing = false
	gh.set(func() { gh.hold, gh.asked = nil, nil })
	if e := hydraPress(t, b, "get"); e != "" {
		t.Fatal(e)
	}
	if v := hydraUntil(t, b, "over", hydraOver); !v.Installed {
		t.Fatalf("after: %+v %+v", v, v.Get)
	}
	if got := gh.requests(); !slices.Equal(got, []string{fmt.Sprintf("model.part-aa bytes=%d-", half), "model.part-ab"}) {
		t.Errorf("it asked for %q", got)
	}
	fo.mu.Lock()
	defer fo.mu.Unlock()
	if !bytes.Equal(fo.blobs[hydraRelease.Digest], model) {
		t.Error("what Ollama got isn't the model")
	}
}

// Quitting stops it at once, and keeps what has come.
func TestQuittingKeepsWhatHasComeOfHydra(t *testing.T) {
	gh, _ := newHydraHost(t)
	a, _ := hydraApp(t, t.TempDir())
	gh.set(func() { gh.hold = make(chan struct{}) })
	if e := hydraPress(t, a, "get"); e != "" {
		t.Fatal(e)
	}
	hydraUntil(t, a, "under way", func(v HelperView) bool { return v.Get != nil && v.Get.Done == 1<<20 })
	a.Shutdown()
	if v := hydraUntil(t, a, "stopped", hydraOver); v.Get.State != "stopped" || v.Get.Done != 1<<20 {
		t.Errorf("after quitting: %+v", v.Get)
	}
}

// A line that breaks now and then doesn't end it, however often, as long as something comes each time.
func TestHydrasDownloadLivesThroughABadLine(t *testing.T) {
	gh, model := newHydraHost(t)
	a, fo := hydraApp(t, t.TempDir())
	was := fetchHydraFile
	defer func() { fetchHydraFile = was }()
	tries := 0
	fetchHydraFile = func(ctx context.Context, rawURL, dst string, size int64, sum string, gitBlob bool, prog *dlProgress) error {
		if tries++; tries > 12 {
			return was(ctx, rawURL, dst, size, sum, gitBlob, prog)
		}
		b := gh.parts[filepath.Base(dst)] // 1,000 bytes more, and it gave up
		has := partSize(dst+".incomplete", size)
		if err := os.WriteFile(dst+".incomplete", b[:has+1000], 0o644); err != nil {
			t.Error(err)
		}
		prog.add(has + 1000)
		return io.ErrUnexpectedEOF
	}
	if e := hydraPress(t, a, "get"); e != "" {
		t.Fatal(e)
	}
	if v := hydraUntil(t, a, "over", hydraOver); !v.Installed || !slices.Equal(gh.requests(), []string{"model.part-aa bytes=12000-", "model.part-ab"}) || !bytes.Equal(fo.blobs[hydraRelease.Digest], model) {
		t.Errorf("%+v %+v, asked %q", v, v.Get, gh.requests())
	}
	// With nothing coming any more it ends, and says why.
	b, _ := hydraApp(t, t.TempDir())
	fetchHydraFile = func(context.Context, string, string, int64, string, bool, *dlProgress) error {
		return io.ErrUnexpectedEOF
	}
	if e := hydraPress(t, b, "get"); e != "" {
		t.Fatal(e)
	}
	if v := hydraUntil(t, b, "over", hydraOver); v.Get == nil || v.Get.State != "failed" || !strings.HasPrefix(v.Get.Error, "GitHub can't be reached from this computer now.") {
		t.Errorf("%+v %+v", v, v.Get)
	}
}

// What stops it for good is said in words, and the next click starts where it can.
func TestWhyHydraDidntCome(t *testing.T) {
	fails := func(t *testing.T, a *App) *HelperGet {
		t.Helper()
		if e := hydraPress(t, a, "get"); e != "" {
			t.Fatal(e)
		}
		v := hydraUntil(t, a, "over", hydraOver)
		if v.Installed || v.Get.State != "failed" {
			t.Fatalf("it should have failed: %+v %+v", v, v.Get)
		}
		return v.Get
	}
	t.Run("another file than the published one", func(t *testing.T) {
		gh, _ := newHydraHost(t)
		a, fo := hydraApp(t, t.TempDir())
		good := gh.parts["model.part-ab"]
		bad := slices.Clone(good)
		bad[100]++
		gh.parts["model.part-ab"] = bad
		if g := fails(t, a); g.Error != "What came isn't Hydra 1.0 as it was published, so it was thrown away. Try again." || g.Done != 2<<20 {
			t.Errorf("%+v", g) // its first file was right, and stays
		}
		if first, again := a.helperGetView().Try, fails(t, a); again.Try != first+1 || again.Error == "" {
			t.Errorf("a second try that fails the same way: %d, then %+v", first, again)
		}
		gh.parts["model.part-ab"] = good
		gh.set(func() { gh.asked = nil })
		if e := hydraPress(t, a, "get"); e != "" {
			t.Fatal(e)
		}
		if v := hydraUntil(t, a, "over", hydraOver); !v.Installed || !slices.Equal(gh.requests(), []string{"model.part-ab"}) || len(fo.creates) != 1 {
			t.Errorf("again: %+v, asked %q", v, gh.requests())
		}
	})
	t.Run("two files that aren't the model", func(t *testing.T) {
		newHydraHost(t)
		hydraRelease.Digest = "sha256:" + strings.Repeat("a", 64)
		a, fo := hydraApp(t, t.TempDir())
		if g := fails(t, a); g.Error != "Its two files don't make Hydra 1.0 as it was published, so they were thrown away. Try again." || g.Done != 0 || len(fo.creates) != 0 {
			t.Errorf("%+v, %d made", g, len(fo.creates))
		}
	})
	t.Run("GitHub hasn't got it", func(t *testing.T) {
		gh, _ := newHydraHost(t)
		gh.set(func() { gh.status = 404 })
		a, _ := hydraApp(t, t.TempDir())
		host := strings.TrimPrefix(gh.srv.URL, "http://")
		if g := fails(t, a); g.Error != "GitHub didn't give it: "+host+" said 404 Not Found." {
			t.Errorf("%+v", g)
		}
	})
	t.Run("no internet", func(t *testing.T) {
		gh, _ := newHydraHost(t)
		gh.srv.Close()
		err := fetchHydraPartOnce(t)
		if w := hydraWords(err); w != "GitHub can't be reached from this computer now. Try again once it's on the internet: it goes on from what it has." {
			t.Errorf("%v is said as %q", err, w)
		}
	})
	t.Run("a folder that can't be written", func(t *testing.T) {
		if w := hydraWords(&os.PathError{Op: "open", Path: "part", Err: syscall.EACCES}); strings.Contains(w, "internet") { // (it's a net.Error too)
			t.Errorf("said as %q", w)
		}
	})
	t.Run("Ollama can't take it", func(t *testing.T) {
		newHydraHost(t)
		a, fo := hydraApp(t, t.TempDir())
		full := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "POST" && strings.HasPrefix(r.URL.Path, "/api/blobs/") {
				io.CopyN(io.Discard, r.Body, 1<<20)
				writeJSON(w, 500, map[string]string{"error": "no space left on device"})
				return
			}
			fo.ServeHTTP(w, r)
		}))
		defer full.Close()
		a.ollama.client = NewOllamaClient(full.URL)
		g := fails(t, a)
		if !strings.HasPrefix(g.Error, "Ollama couldn't take it in: ") || g.Done != g.Total { // what came needn't come again
			t.Errorf("%+v", g)
		}
	})
	t.Run("Ollama goes away", func(t *testing.T) {
		newHydraHost(t)
		a, fo := hydraApp(t, t.TempDir())
		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "POST" && strings.HasPrefix(r.URL.Path, "/api/blobs/") {
				io.CopyN(io.Discard, r.Body, 1<<20)
				srv.CloseClientConnections()
				return
			}
			fo.ServeHTTP(w, r)
		}))
		defer srv.Close()
		a.ollama.client = NewOllamaClient(srv.URL)
		if g := fails(t, a); g.Error != "Ollama stopped while it was taking it in. Try again once Ollama runs: what was downloaded is still here." || g.Done != g.Total {
			t.Errorf("%+v", g)
		}
	})
	t.Run("no Ollama", func(t *testing.T) {
		gh, _ := newHydraHost(t)
		a, _ := hydraApp(t, t.TempDir())
		a.ollama.client = NewOllamaClient("http://127.0.0.1:1")
		a.ollama.check()
		if g := fails(t, a); g.Error == "" || strings.Contains(g.Error, "dial tcp") || len(gh.requests()) != 0 { // nothing is downloaded that nothing could use
			t.Errorf("%+v, asked %q", g, gh.requests())
		}
	})
}

// fetchHydraPartOnce is one try at its first file, whose error a download ends with once it has tried enough.
func fetchHydraPartOnce(t *testing.T) error {
	t.Helper()
	p, counted := hydraRelease.Parts[0], int64(0)
	return fetchOnce(context.Background(), githubBase+hydraRelease.Path+p.Name, filepath.Join(t.TempDir(), p.Name), p.Size, &counted, nil)
}

// Without the room for it nothing is begun, and how much it takes is said: what's still to come, and the whole
// of it again in Ollama's folder.
func TestHydraNeedsRoom(t *testing.T) {
	gh, _ := newHydraHost(t)
	hydraRelease.Parts[0].Size, hydraRelease.Parts[1].Size = 1572864000, 1316648416 // as big as the real one
	a, _ := hydraApp(t, t.TempDir())
	was := freeSpace
	defer func() { freeSpace = was }()
	freeSpace = func(string) int64 { return 6_700_000_000 }
	if v := a.buildState().Helper; v.Get.NeedGB != 6.8 {
		t.Errorf("the row says it needs %v GB", v.Get.NeedGB)
	}
	if e := hydraPress(t, a, "get"); e != "Hydra 1.0 needs about 6.8 GB free while it's set up, and there's 6.7 GB. Make some room and try again." {
		t.Errorf("it says %q", e)
	}
	if v := a.buildState().Helper; v.Get.State != "" || len(gh.requests()) != 0 {
		t.Errorf("and began anyway: %+v %q", v.Get, gh.requests())
	}
	// What an earlier try left counts.
	if err := os.MkdirAll(a.hydraDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(a.hydraDir(), "model.part-aa.incomplete"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(1_000_000_000); err != nil { // takes no room itself
		t.Fatal(err)
	}
	f.Close()
	if need, short := a.hydraNeeds(); short != nil || need != 2*2889512416-1_000_000_000+hydraSpare {
		t.Errorf("with 1 GB of it here: needs %d, %v", need, short)
	}
}

// With no Ollama up, the click has one started first: nothing is downloaded before there's somewhere to put it.
func TestHydrasDownloadStartsOllama(t *testing.T) {
	gh, _ := newHydraHost(t)
	o := newOwnOllamaApp(t)
	o.packed(t, "99.0.1", nil)
	gh.set(func() { gh.hold = make(chan struct{}) })
	if o.running() || o.starts() != 0 {
		t.Fatalf("one is up before: %+v", o.ollama.State())
	}
	if e := hydraPress(t, o.App, "get"); e != "" {
		t.Fatal(e)
	}
	hydraUntil(t, o.App, "under way", func(v HelperView) bool { return !hydraOver(v) && v.Get.Done == 1<<20 })
	if !o.running() || o.starts() != 1 {
		t.Errorf("it downloads with no Ollama up: %+v, %d starts", o.ollama.State(), o.starts())
	}
	if e := hydraPress(t, o.App, "stop"); e != "" {
		t.Fatal(e)
	}
	hydraUntil(t, o.App, "stopped", hydraOver)
}

// The file may be in Ollama already (the model was removed, or making it failed): it isn't fetched again.
func TestHydraIsntFetchedWhenOllamaHasItsFile(t *testing.T) {
	gh, model := newHydraHost(t)
	a, fo := hydraApp(t, t.TempDir())
	fo.blobs[hydraRelease.Digest] = model
	if e := hydraPress(t, a, "get"); e != "" {
		t.Fatal(e)
	}
	if v := hydraUntil(t, a, "over", hydraOver); !v.Installed || len(gh.requests()) != 0 {
		t.Errorf("%+v, asked %q", v, gh.requests())
	}
}

// What the row goes by in every kind of network. Where the host has it, its copy comes first (the page's part is
// in testdata/web_hydra_test.js).
func TestWhereHydraCanComeFrom(t *testing.T) {
	newHydraHost(t)
	a, fo := hydraApp(t, t.TempDir())
	snap := func(helper bool) *NetSnapshot {
		s := &NetSnapshot{}
		if helper {
			s.Network.Helper = &HelperSummary{Model: helperModel, Size: 2889512416}
		}
		return s
	}
	view := func(s *NetSnapshot, joined bool) HelperView { return a.helperView(a.ollama.Offered(), s, joined) }
	if v := view(nil, false); v.Offered || v.Installed || v.Get == nil {
		t.Errorf("in no network: %+v", v)
	}
	if v := view(snap(false), true); v.Offered || v.Get == nil {
		t.Errorf("a host that hasn't got it: %+v", v)
	}
	if v := view(snap(true), true); !v.Offered || v.SizeGB != 2.9 || v.Get == nil {
		t.Errorf("a host that has it: %+v", v)
	}
	// Here already: nothing to get, also while Chimera's own Ollama is only coming up and says no models yet.
	fo.models = append(fo.models, "hydra:1.0")
	a.ollama.Refresh()
	a.ollama.check()
	if v := view(snap(true), true); !v.Installed || v.Get != nil {
		t.Errorf("here: %+v", v)
	}
	if v := a.helperView([]ModelInfo{{Name: "hydra:1.0"}}, nil, false); !v.Installed || v.Get != nil {
		t.Errorf("one it had when it was last seen: %+v", v)
	}
}

// The row on the Models page, in every case (testdata/web_hydra_test.js, with Node).
func TestThePageSaysWhereHydraComesFrom(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_hydra_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}

// The addresses, sizes and beginnings of the real files on GitHub. Only when asked for: it needs the internet.
func TestHydrasReleaseIsThere(t *testing.T) {
	if os.Getenv("CHIMERA_TEST_NET") == "" {
		t.Skip("set CHIMERA_TEST_NET=1 to ask GitHub for a few hundred bytes of each file")
	}
	for i, p := range hydraRelease.Parts {
		req, _ := http.NewRequest("GET", githubBase+hydraRelease.Path+p.Name, nil)
		req.Header.Set("Range", "bytes=0-299")
		req.Header.Set("User-Agent", "Chimera/"+Version)
		res, err := dlClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		res.Body.Close()
		if want := fmt.Sprintf("bytes 0-299/%d", p.Size); res.StatusCode != 206 || res.Header.Get("Content-Range") != want || len(b) != 300 {
			t.Errorf("%s: %s, %q (want %q), %d bytes", p.Name, res.Status, res.Header.Get("Content-Range"), want, len(b))
		}
		if i == 0 && !bytes.HasPrefix(b, []byte("GGUF")) {
			t.Errorf("%s doesn't begin a model: %q", p.Name, b[:min(len(b), 8)])
		}
		t.Logf("%s: %s, %s", p.Name, res.Header.Get("Content-Range"), sha256Hex(b))
	}
}
