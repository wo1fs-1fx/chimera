package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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

// llamaHost stands in for GitHub: it serves llama.cpp's archive for this Chimera's release, made of the programs given.
type llamaHost struct {
	srv *httptest.Server

	mu    sync.Mutex
	body  []byte
	asked []string      // each request's path and Range
	slow  chan struct{} // half of the archive, then nothing until it's closed
}

// serveLlama has every download of this test come from it. llamaServer and layers are the two programs' scripts.
func serveLlama(t *testing.T, llamaServer, layers string) *llamaHost {
	t.Helper()
	if !cableSupported() {
		t.Skip("cable pairs run on Macs with Apple silicon")
	}
	h := &llamaHost{}
	h.make(t, llamaServer, layers)
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		h.asked = append(h.asked, strings.TrimSpace(r.URL.Path+" "+r.Header.Get("Range")))
		body, slow := h.body, h.slow
		h.mu.Unlock()
		if r.URL.Path != "/ggml-org/llama.cpp/releases/download/"+llamaRelease+"/llama-"+llamaRelease+"-bin-macos-arm64.tar.gz" {
			http.NotFound(w, r)
			return
		}
		if slow != nil {
			w.Header().Set("Content-Length", fmt.Sprint(len(body)))
			w.Write(body[:len(body)/2])
			w.(http.Flusher).Flush()
			select {
			case <-slow:
			case <-r.Context().Done():
			}
			return
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
	}))
	t.Cleanup(h.srv.Close)
	base, size, sum, stall := githubBase, llamaSize, llamaSHA256, dlStall
	githubBase = h.srv.URL
	t.Cleanup(func() { githubBase, llamaSize, llamaSHA256, dlStall = base, size, sum, stall })
	return h
}

// make makes the archive as llama.cpp's own is: a folder with the programs, their libraries and links between those.
func (h *llamaHost) make(t *testing.T, llamaServer, layers string) {
	t.Helper()
	dir := t.TempDir()
	in := filepath.Join(dir, "llama-"+llamaRelease)
	if err := os.MkdirAll(in, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"llama-server": llamaServer, "ggml-rpc-server": layers, "libggml.1.dylib": "a library", "LICENSE": "MIT License"} {
		mode := os.FileMode(0o755)
		if name == "LICENSE" {
			mode = 0o644
		}
		if err := os.WriteFile(filepath.Join(in, name), []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("libggml.1.dylib", filepath.Join(in, "libggml.dylib")); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "l.tgz")
	if b, err := exec.Command("/usr/bin/tar", "-czf", out, "-C", dir, filepath.Base(in)).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	h.body = b
	h.mu.Unlock()
	llamaSize, llamaSHA256 = int64(len(b)), sha256Hex(b)
}

func (h *llamaHost) requests() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.asked)
}

// llamaScript is a stand-in for one of llama.cpp's programs: it answers the one question an install asks it, and else
// runs as the cable tests' stand-ins do (TestFakeCablePrograms).
func llamaScript(kind, logPath string, before ...string) string {
	return "#!/bin/sh\nif [ \"$1\" = --version ] || [ \"$1\" = --help ]; then echo 'version: 1.2.0 (a stand-in)'; exit 0; fi\n" + strings.Join(before, "\n") +
		fmt.Sprintf("\nexec %q -test.run='^TestFakeCablePrograms$' -- %s %q \"$@\"\n", os.Args[0], kind, logPath)
}

// hear has the two computers ask each other who they are now, as they do every few seconds.
func (ca *cableApps) hear(t *testing.T) {
	t.Helper()
	for _, x := range []*App{ca.a, ca.b, ca.a, ca.b} {
		x.cable.mu.Lock()
		for id, p := range x.cable.peers {
			p.at = time.Time{}
			x.cable.peers[id] = p
		}
		x.cable.mu.Unlock()
		x.cable.tick()
		x.node.heartbeat()
	}
}

func cableAsk(t *testing.T, a *App, method, path string, body any, out any) int {
	t.Helper()
	b, _ := json.Marshal(body)
	r := httptest.NewRequest(method, path, bytes.NewReader(b))
	r.Header.Set("X-Chimera", "1")
	r.Host = "127.0.0.1"
	w := httptest.NewRecorder()
	a.handler().ServeHTTP(w, r)
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
	}
	return w.Code
}

// A Mac with no llama.cpp gets llama.cpp's own build with one click: from GitHub, checked, started once, in a folder of its own,
// and a pair runs with it on both ends.
func TestLlamaCppForPairsComesWithOneClick(t *testing.T) {
	logs := t.TempDir()
	aLog := filepath.Join(logs, "programs.jsonl")
	h := serveLlama(t, llamaScript("fake-llama", aLog), llamaScript("fake-layers", aLog))
	ca := newCableApps(t, false, func(dir, who string) {}) // neither computer has any
	a, b := ca.a, ca.b
	ctx := context.Background()

	v := a.cable.View(ctx)
	if v.Programs.Server != "" || v.Programs.Layers != "" {
		t.Fatalf("FX2 has %+v", v.Programs)
	}
	if want := "Get llama.cpp (" + gbWords(llamaSize) + ")"; v.Programs.Get != want {
		t.Fatalf("the button says %q, want %q", v.Programs.Get, want)
	}
	if want := "Get llama.cpp brings llama.cpp's own build for Macs from GitHub (MIT licence, 46 MB here) into Chimera's own folder. Press it on both Macs: they need the same version."; v.Programs.GetNote != want {
		t.Fatalf("its note says %q", v.Programs.GetNote)
	}
	if len(v.Peers) != 1 || v.Peers[0].Llama.Gets != llamaRelease || v.Peers[0].Llama.Sends || v.Peers[0].Differs != "" {
		t.Fatalf("FX1, as FX2 sees it: %+v", v.Peers)
	}

	for _, x := range []*App{a, b} {
		var j CableJob
		if code := cableAsk(t, x, "POST", "/api/cable/get-llama", nil, &j); code != 200 || j.Kind != "release" || j.Title != "Getting llama.cpp from GitHub" {
			t.Fatalf("Get llama.cpp: %d %+v", code, j)
		}
		if done := waitCableJob(t, x, j.ID); done.State != "done" || done.Result != "llama.cpp is here now, in Chimera's own folder." {
			t.Fatalf("getting it: %+v", done)
		}
		dir := filepath.Join(x.dataDir, "llama.cpp", llamaRelease)
		if pr := x.cable.programs(); pr.Server != filepath.Join(dir, "llama-server") || pr.Layers != filepath.Join(dir, "ggml-rpc-server") {
			t.Fatalf("the programs now: %+v", pr)
		}
		if to, err := os.Readlink(filepath.Join(dir, "libggml.dylib")); err != nil || to != "libggml.1.dylib" {
			t.Fatalf("the link between its libraries: %q %v", to, err)
		}
		var left []string
		entries, _ := os.ReadDir(filepath.Dir(dir))
		for _, e := range entries {
			left = append(left, e.Name())
		}
		if !slices.Equal(left, []string{llamaRelease}) {
			t.Fatalf("what's in Chimera's llama.cpp folder: %v", left)
		}
		if v := x.cable.View(ctx); v.Programs.Get != "" || v.Programs.GetNote != "" || v.Programs.Servers {
			t.Fatalf("with nothing missing: %+v", v.Programs)
		}
		if s := x.cable.hello().Llama; s != (llamaHello{Gets: llamaRelease, Server: llamaRelease, Layers: llamaRelease, Speaks: llamaSpeaks[llamaRelease]}) {
			t.Fatalf("what it says of its llama.cpp: %+v", s)
		}
	}
	if n := len(h.requests()); n != 2 {
		t.Fatalf("GitHub was asked %d times: %v", n, h.requests())
	}
	if b, _ := os.ReadFile(filepath.Join(a.dataDir, "pairs.json")); strings.Contains(string(b), "own_llama") {
		t.Fatalf("nothing was there to take the place of: %s", b)
	}

	// And a pair runs on the two.
	b.cable.setLend(true)
	ca.meet(t)
	spec, err := a.cable.AddPair(ctx, pairRequest{Model: tinyModel(t, a), Peer: "b", Share: 40})
	if err != nil {
		t.Fatal(err)
	}
	if ok, why := a.cable.helperReady("b"); !ok {
		t.Fatalf("FX1 isn't ready: %s", why)
	}
	if final := a.engines.Run(ctx, spec.ID, []ChatMessage{{Role: "user", Content: "hi"}}, "off", func(genEvent) {}); final.Type != "done" {
		t.Fatalf("the reply: %+v", final)
	}
}

// slowAnswer is an answer that begins to be written only a while after what it says was decided.
type slowAnswer struct {
	*httptest.ResponseRecorder
	once sync.Once
}

func (a *slowAnswer) Header() http.Header {
	a.once.Do(func() { time.Sleep(800 * time.Millisecond) })
	return a.ResponseRecorder.Header()
}

// What the page is told of a download it began is how it stood then: the download goes on while the answer is written, and
// writes about itself in the same place (go test -race sees that without the copy).
func TestACableJobIsAnsweredAsItStoodWhenItBegan(t *testing.T) {
	works := llamaScript("fake-llama", filepath.Join(t.TempDir(), "x"))
	h := serveLlama(t, works, works)
	h.slow = make(chan struct{}) // half of it comes, then nothing more
	t.Setenv("HOME", t.TempDir())
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	t.Cleanup(a.cable.Stop)
	mux := http.NewServeMux()
	a.cable.llamaRoutes(mux)
	w := &slowAnswer{ResponseRecorder: httptest.NewRecorder()}
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/cable/get-llama", nil))
	var j CableJob
	if err := json.Unmarshal(w.Body.Bytes(), &j); err != nil || j.State != "running" || j.Done != 0 {
		t.Fatalf("the answer: %s %v", w.Body, err)
	}
	if now := a.cable.View(context.Background()).Job; now == nil || now.Done == 0 {
		t.Fatalf("it didn't go on meanwhile: %+v", now)
	}
	a.cable.StopJob()
	if done := waitCableJob(t, a, j.ID); done.State != "stopped" {
		t.Fatalf("stopped: %+v", done)
	}
}

// An install that doesn't go through says why, leaves nothing where Chimera looks for programs, and goes on from what it has.
func TestGettingLlamaCppThatDoesntGoThrough(t *testing.T) {
	works := llamaScript("fake-llama", filepath.Join(t.TempDir(), "x"))
	h := serveLlama(t, works, works)
	t.Setenv("HOME", t.TempDir())
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	t.Cleanup(a.cable.Stop)
	get := func() CableJob {
		t.Helper()
		j, err := a.cable.GetLlama()
		if err != nil {
			t.Fatal(err)
		}
		done := waitCableJob(t, a, j.ID)
		if _, r := ownLlama(a.dataDir); (r != "") != (done.State == "done") {
			t.Fatalf("%s, with %q in place", done.State, r)
		}
		return done
	}
	inFolder := func() string {
		var names []string
		entries, _ := os.ReadDir(filepath.Join(a.dataDir, "llama.cpp"))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return strings.Join(names, " ")
	}
	archive := filepath.Base(llamaArchive(a.dataDir))

	// No room for it: nothing begins.
	oldFree := freeSpace
	t.Cleanup(func() { freeSpace = oldFree })
	freeSpace = func(string) int64 { return 1_500_000_000 }
	if _, err := a.cable.GetLlama(); err == nil || err.Error() != "llama.cpp needs about 2.0 GB free on this Mac, and it has 1.5 GB. Make some room and try again." {
		t.Fatalf("no room: %v", err)
	}
	if a.cable.Job() != nil || len(h.requests()) != 0 {
		t.Fatal("something began without room")
	}
	freeSpace = func(string) int64 { return 100_000_000_000 }

	// Stopped halfway: what came stays, and the next one goes on from there. Another can't begin meanwhile.
	h.mu.Lock()
	h.slow = make(chan struct{})
	h.mu.Unlock()
	j, err := a.cable.GetLlama()
	if err != nil {
		t.Fatal(err)
	}
	half := int64(len(h.body) / 2)
	for end := time.Now().Add(10 * time.Second); partSize(llamaArchive(a.dataDir)+".incomplete", llamaSize) < half; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the half never came")
		}
	}
	if _, err := a.cable.GetLlama(); err == nil {
		t.Fatal("two at once")
	}
	if w := a.workNow().words(); !slices.Equal(w, []string{"llama.cpp is being installed"}) {
		t.Fatalf("what's under way: %q", w)
	}
	if code := cableAsk(t, a, "POST", "/api/cable/get-llama", nil, nil); code != 409 {
		t.Fatalf("two at once, by the page: %d", code)
	}
	a.cable.StopJob()
	if done := waitCableJob(t, a, j.ID); done.State != "stopped" || done.Error != "Stopped. What was downloaded stays, and Get llama.cpp goes on from there." || inFolder() != archive+".incomplete" {
		t.Fatalf("stopped: %+v, %q", done, inFolder())
	}
	close(h.slow)

	// What comes is not what was named: it's thrown away.
	h.mu.Lock()
	h.slow = nil
	good := h.body
	h.body = append(slices.Clone(good[:len(good)-1]), good[len(good)-1]^1)
	h.mu.Unlock()
	done := get()
	if done.State != "failed" || !strings.HasPrefix(done.Error, "It couldn't be downloaded: ") || inFolder() != "" {
		t.Fatalf("the wrong bytes: %+v, %q", done, inFolder())
	}
	if asked := h.requests(); asked[len(asked)-1] != asked[0]+fmt.Sprintf(" bytes=%d-", half) {
		t.Fatalf("it didn't go on from what it had: %v", asked)
	}

	// The layer server doesn't start here: it says so, and the download stays for the next try.
	h.make(t, works, "#!/bin/sh\necho 'dyld: Symbol not found: _x' >&2\nexit 6\n")
	done = get()
	if done.State != "failed" || done.Error != "It's downloaded, but its ggml-rpc-server doesn't start here (exit status 6): dyld: Symbol not found: _x" || inFolder() != archive {
		t.Fatalf("a program that doesn't start: %+v, %q", done, inFolder())
	}
	n := len(h.requests())
	if done = get(); done.State != "failed" || len(h.requests()) != n {
		t.Fatalf("again: %+v, asked %v", done, h.requests()[n:])
	}
	// One isn't in it at all.
	h.make(t, "", works)
	if done = get(); done.State != "failed" || !strings.Contains(done.Error, "its llama-server doesn't start here") {
		t.Fatalf("an empty program: %+v", done)
	}
	h.make(t, works, works)
	if done = get(); done.State != "done" || inFolder() != llamaRelease {
		t.Fatalf("at last: %+v, %q", done, inFolder())
	}
}

// What came over the cable, is in the folder the person picked, or was built in ~/chimera-tools goes on being used beside
// Chimera's own copy; programs that only lie around don't take its place; and it takes theirs once the person asked for that.
func TestWhichLlamaCppAPairUses(t *testing.T) {
	data, elsewhere, picked, home := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CHIMERA_LLAMA_CPP", "")
	put := func(dir string, names ...string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, n := range names {
			if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	const server, layers = "llama-server", "ggml-rpc-server"
	cable, own := filepath.Join(data, "llama.cpp"), filepath.Join(data, "llama.cpp", llamaRelease)
	of := func(s, l string) llamaPrograms { return llamaPrograms{Server: s, Layers: l} }
	check := func(what string, pick string, choose bool, found, want llamaPrograms) {
		t.Helper()
		if got := withOwnLlama(data, pick, choose, found); got != want {
			t.Errorf("%s: %+v, want %+v", what, got, want)
		}
	}
	homebrew := of(filepath.Join(elsewhere, server), filepath.Join(elsewhere, layers))
	put(elsewhere, server, layers)
	check("none of its own: as before", "", false, homebrew, homebrew)
	check("none of its own, though it's wanted", "", true, homebrew, homebrew)

	put(own, server) // half there is not there
	check("only half there", "", false, homebrew, homebrew)
	put(own, layers)
	mine := of(filepath.Join(own, server), filepath.Join(own, layers))
	check("nothing else", "", false, llamaPrograms{}, mine)
	check("others that only lie around", "", false, homebrew, mine)

	put(cable, server) // one came over the cable
	check("what came over the cable, and its own for the rest", "", false, of(filepath.Join(cable, server), homebrew.Layers), of(filepath.Join(cable, server), mine.Layers))
	check("asked for", "", true, of(filepath.Join(cable, server), ""), mine)
	put(cable, layers)
	both := of(filepath.Join(cable, server), filepath.Join(cable, layers))
	check("both came over the cable", "", false, both, both)
	check("both, and asked for", "", true, both, mine)

	os.Remove(both.Server)
	os.Remove(both.Layers)
	bin := filepath.Join(picked, "build", "bin")
	put(bin, server, "rpc-server")
	theirs := of(filepath.Join(bin, server), filepath.Join(bin, "rpc-server"))
	check("both in the picked folder", picked, false, theirs, theirs)
	os.Remove(theirs.Layers)
	check("one in the picked folder", picked, false, of(theirs.Server, ""), of(theirs.Server, mine.Layers))

	// Builds of the person's own that pairs run with today.
	built := filepath.Join(home, "chimera-tools", "llama.cpp-abc", "build-rpc", "bin")
	put(built, server)
	check("a llama-server built in ~/chimera-tools", "", false, of(filepath.Join(built, server), homebrew.Layers), of(filepath.Join(built, server), mine.Layers))
	put(built, layers)
	whole := of(filepath.Join(built, server), filepath.Join(built, layers))
	check("both built in ~/chimera-tools", "", false, whole, whole)
	check("both built there, and asked for", "", true, whole, mine)
	os.RemoveAll(filepath.Join(home, "chimera-tools"))
	named := t.TempDir()
	put(named, server, layers)
	t.Setenv("CHIMERA_LLAMA_CPP", named)
	whole = of(filepath.Join(named, server), filepath.Join(named, layers))
	check("CHIMERA_LLAMA_CPP's", "", false, whole, whole)

	// Another Chimera's release goes on being used until this one's is there.
	if r := ownRelease(data, mine.Server); r != llamaRelease {
		t.Errorf("its release: %q", r)
	}
	if r := ownRelease(data, homebrew.Server); r != "" {
		t.Errorf("Homebrew's: %q", r)
	}
	os.RemoveAll(own)
	put(filepath.Join(cable, "b9999"), server, layers)
	put(filepath.Join(cable, "b13001"), server, layers)
	put(filepath.Join(cable, "b99999"), server) // not whole
	if p, r := ownLlama(data); r != "b13001" || p.Server != filepath.Join(cable, "b13001", server) {
		t.Errorf("an older one: %+v %q", p, r)
	}
}

// Picking a folder after Get llama.cpp was pressed has that folder used again, as before.
func TestAPickedFolderIsUsedAfterChimerasOwnLlamaCpp(t *testing.T) {
	works := llamaScript("fake-llama", filepath.Join(t.TempDir(), "x"))
	serveLlama(t, works, works)
	t.Setenv("HOME", t.TempDir())
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	t.Cleanup(a.cable.Stop)
	mine := t.TempDir()
	fakeLlamaPrograms(t, mine, filepath.Join(mine, "log"), false)
	var v CableView
	if code := cableAsk(t, a, "POST", "/api/cable/programs", map[string]string{"folder": mine}, &v); code != 200 || v.Programs.Server != filepath.Join(mine, "llama-server") {
		t.Fatalf("a folder: %d %+v", code, v.Programs)
	}
	if v.Programs.Get != "" {
		t.Fatalf("with nothing missing it offers %q", v.Programs.Get)
	}
	j, err := a.cable.GetLlama() // as when the two Macs' don't fit
	if err != nil {
		t.Fatal(err)
	}
	if done := waitCableJob(t, a, j.ID); done.State != "done" {
		t.Fatalf("getting it: %+v", done)
	}
	if pr := a.cable.programs(); ownRelease(a.dataDir, pr.Server) != llamaRelease || ownRelease(a.dataDir, pr.Layers) != llamaRelease {
		t.Fatalf("asked for in their place: %+v", pr)
	}
	if again := NewCableManager(a, a.dataDir); ownRelease(a.dataDir, again.programs().Server) != llamaRelease {
		t.Fatal("forgotten at the next start")
	}
	if cableAsk(t, a, "POST", "/api/cable/programs", map[string]string{"folder": mine}, &v); v.Programs.Server != filepath.Join(mine, "llama-server") || v.Programs.Layers != filepath.Join(mine, "ggml-rpc-server") {
		t.Fatalf("the folder picked again: %+v", v.Programs)
	}
}

// Two Macs whose llama.cpp don't speak the same version: the pair stops before it loads all of the model on one, both Macs
// say what to press, it isn't offered or started again meanwhile, and pressing it on both, whichever is first, makes the
// pair run.
func TestTwoVersionsOfLlamaCppSayWhatToPress(t *testing.T) {
	for _, first := range []string{"FX1", "FX2"} {
		t.Run(first+" first", func(t *testing.T) { twoVersionsOfLlamaCpp(t, first) })
	}
}

func twoVersionsOfLlamaCpp(t *testing.T, first string) {
	logs := t.TempDir()
	newLog := filepath.Join(logs, "new.jsonl")
	serveLlama(t, llamaScript("fake-llama", newLog), llamaScript("fake-layers", newLog))
	ca := newCableApps(t, false, func(dir, who string) { // the older builds they have: the same as each other's in name only
		fakeLlamaPrograms(t, filepath.Join(dir, "llama.cpp"), filepath.Join(dir, "programs.jsonl"), false)
		os.WriteFile(filepath.Join(dir, "llama.cpp", "llama-server"), []byte(llamaScript("fake-llama-alone", filepath.Join(dir, "x"),
			"echo '0.14.892.997 E RPC server version mismatch: 11.0.0'", "echo '0.14.893.001 E RPC handshake failed for 127.0.0.1:1'")), 0o755)
	})
	a, b := ca.a, ca.b
	ctx := context.Background()
	b.cable.setLend(true)
	ca.meet(t)
	spec, err := a.cable.AddPair(ctx, pairRequest{Model: tinyModel(t, a), Peer: "b", Share: 40})
	if err != nil {
		t.Fatal(err)
	}
	differs := func(x *App) (string, string) {
		t.Helper()
		v := x.cable.View(ctx)
		if len(v.Peers) != 1 {
			t.Fatalf("at the other end: %+v", v.Peers)
		}
		return v.Peers[0].Differs, v.Programs.Get
	}
	pair := func() PairView { return a.cable.View(ctx).Pairs[0].View }
	lent := func() bool {
		return slices.ContainsFunc(a.engines.Lent(), func(m ModelInfo) bool { return m.Name == spec.ID })
	}
	if d, get := differs(a); d != "" || get != "" || !lent() {
		t.Fatalf("before anything was tried: %q %q", d, get)
	}
	run := func() genEvent {
		return a.engines.Run(ctx, spec.ID, []ChatMessage{{Role: "user", Content: "hi"}}, "off", func(genEvent) {})
	}
	const both = llamaDifferent + "Press Get llama.cpp on both."
	if final := run(); final.Type != "error" || final.Error != both+" It's in Models → Advanced → Cable pairs." {
		t.Fatalf("the first try: %+v", final)
	}
	ca.hear(t)
	button := "Get llama.cpp (" + gbWords(llamaSize) + ")"
	for _, x := range []*App{a, b} {
		if d, get := differs(x); d != both || get != button {
			t.Fatalf("%s says %q and offers %q", x.config().DeviceName, d, get)
		}
	}
	if ok, why := a.cable.helperReady("b"); ok || why != both || lent() {
		t.Fatalf("the pair: ready %v (%q), offered to the network %v", ok, why, lent())
	}
	if p := pair(); p.State != "error" || !strings.HasPrefix(p.Why, both) {
		t.Fatalf("its card: %+v", p)
	}
	starts := func() (n int) {
		for _, l := range readLines(t, filepath.Join(b.dataDir, "programs.jsonl")) {
			if l["listening"] != nil {
				n++
			}
		}
		return n
	}
	before := starts()
	if final := run(); final.Type != "error" || !strings.Contains(final.Error, both) || starts() != before {
		t.Fatalf("the second try: %+v, layer servers started %d then %d", final, before, starts())
	}

	// One of them first: each says what's left to do, and the pair's card too.
	get := func(x *App) {
		t.Helper()
		j, err := x.cable.GetLlama()
		if err != nil {
			t.Fatal(err)
		}
		if done := waitCableJob(t, x, j.ID); done.State != "done" {
			t.Fatalf("getting it: %+v", done)
		}
		ca.hear(t)
	}
	one, other := a, b
	if first == "FX1" {
		one, other = b, a
	}
	get(one)
	const here = llamaDifferent + "Press Get llama.cpp here too."
	there := llamaDifferent + "Press Get llama.cpp on " + other.config().DeviceName + " too."
	if d, offer := differs(other); d != here || offer != button {
		t.Fatalf("%s, once %s has it: %q, offers %q", other.config().DeviceName, first, d, offer)
	}
	if d, offer := differs(one); d != there || offer != "" {
		t.Fatalf("%s, once it has it: %q, offers %q", first, d, offer)
	}
	left := llamaDifferent + "Press Get llama.cpp on " + other.config().DeviceName + " too." // by name: the network's other computers show it too
	if p := pair(); p.State != "stopped" || p.Why != left || lent() {
		t.Fatalf("the pair's card, once %s has it: %+v (offered to the network %v)", first, p, lent())
	}
	if final := run(); final.Type != "error" || final.Error != left+llamaWhere {
		t.Fatalf("a chat with it, once %s has it: %+v", first, final)
	}
	ca.hear(t)
	get(other)
	for _, x := range []*App{a, b} {
		if d, offer := differs(x); d != "" || offer != "" {
			t.Fatalf("%s, once both have it: %q, offers %q", x.config().DeviceName, d, offer)
		}
	}
	if p := pair(); p.State != "stopped" || p.Why != "" || !lent() {
		t.Fatalf("the pair's card, once both have it: %+v (offered to the network %v)", p, lent())
	}
	if final := run(); final.Type != "done" {
		t.Fatalf("the pair now: %+v", final)
	}
	if es, _ := a.engines.Spec(spec.ID); ownRelease(a.dataDir, es.Command[0]) != llamaRelease {
		t.Fatalf("it ran %s", es.Command[0])
	}
	a.cable.mu.Lock()
	kept := len(a.cable.unfit)
	a.cable.mu.Unlock()
	if kept != 0 {
		t.Fatal("what didn't fit is still kept")
	}
}

// FX2 has Chimera's own llama.cpp already and FX1 an older one: pressing Get llama.cpp on FX1 is enough. The pair runs then,
// whether FX2 has heard of it yet or not, and what its last start said is gone once FX2 has.
func TestGetLlamaCppOnOneMacIsEnoughWhenTheOtherHasIt(t *testing.T) {
	for _, heard := range []bool{true, false} {
		t.Run(fmt.Sprintf("heard=%v", heard), func(t *testing.T) {
			logs := t.TempDir()
			newLog, old := filepath.Join(logs, "new.jsonl"), filepath.Join(logs, "old")
			if err := os.WriteFile(old, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			serveLlama(t, llamaScript("fake-llama", newLog, fmt.Sprintf("if [ -e %q ]; then echo 'E RPC server version mismatch: 11.0.0'; exec %q -test.run='^TestFakeCablePrograms$' -- fake-llama-alone %q \"$@\"; fi",
				old, os.Args[0], filepath.Join(logs, "x"))), llamaScript("fake-layers", newLog))
			ca := newCableApps(t, false, func(dir, who string) {
				if who == "b" {
					fakeLlamaPrograms(t, filepath.Join(dir, "llama.cpp"), filepath.Join(dir, "programs.jsonl"), false)
				}
			})
			a, b := ca.a, ca.b
			ctx := context.Background()
			get := func(x *App) {
				t.Helper()
				j, err := x.cable.GetLlama()
				if err != nil {
					t.Fatal(err)
				}
				if done := waitCableJob(t, x, j.ID); done.State != "done" {
					t.Fatalf("getting it: %+v", done)
				}
			}
			get(a)
			b.cable.setLend(true)
			ca.meet(t)
			spec, err := a.cable.AddPair(ctx, pairRequest{Model: tinyModel(t, a), Peer: "b", Share: 40})
			if err != nil {
				t.Fatal(err)
			}
			run := func() genEvent {
				return a.engines.Run(ctx, spec.ID, []ChatMessage{{Role: "user", Content: "hi"}}, "off", func(genEvent) {})
			}
			pair := func() PairView {
				t.Helper()
				v := a.cable.View(ctx)
				if len(v.Pairs) != 1 || len(v.Peers) != 1 {
					t.Fatalf("FX2's panel: %+v", v)
				}
				if v.Pairs[0].View.Why != "" && v.Peers[0].Differs == "" {
					t.Fatalf("the pair says %q, and FX1's card nothing", v.Pairs[0].View.Why)
				}
				return v.Pairs[0].View
			}
			lent := func() bool {
				return slices.ContainsFunc(a.engines.Lent(), func(m ModelInfo) bool { return m.Name == spec.ID })
			}
			const there = "The two Macs have different versions of llama.cpp. Press Get llama.cpp on FX1 too."
			if final := run(); final.Type != "error" || final.Error != there+" It's in Models → Advanced → Cable pairs." {
				t.Fatalf("the first try: %+v", final)
			}
			ca.hear(t)
			if v := a.cable.View(ctx); v.Peers[0].Differs != there || v.Programs.Get != "" {
				t.Fatalf("FX2 says %q and offers %q", v.Peers[0].Differs, v.Programs.Get)
			}
			if v := b.cable.View(ctx); v.Peers[0].Differs != "The two Macs have different versions of llama.cpp. Press Get llama.cpp here too." || v.Programs.Get != "Get llama.cpp ("+gbWords(llamaSize)+")" {
				t.Fatalf("FX1 says %q and offers %q", v.Peers[0].Differs, v.Programs.Get)
			}
			if p := pair(); p.State != "error" || !strings.HasPrefix(p.Why, there) || lent() {
				t.Fatalf("the pair: %+v, offered to the network %v", p, lent())
			}

			get(b)
			os.Remove(old)
			if heard {
				ca.hear(t)
				if p := pair(); p.State != "stopped" || p.Why != "" || !lent() {
					t.Fatalf("the pair, once FX1 has it: %+v, offered to the network %v", p, lent())
				}
				if v := b.cable.View(ctx); v.Peers[0].Differs != "" || v.Programs.Get != "" {
					t.Fatalf("FX1 still says %q and offers %q", v.Peers[0].Differs, v.Programs.Get)
				}
			}
			if final := run(); final.Type != "done" {
				t.Fatalf("the pair now: %+v", final)
			}
		})
	}
}

// The llama.cpp another Chimera got here goes once this Chimera's own is in place: not before, not while a pair may be
// running with it (then at the next start), and nothing else goes with it.
func TestAnOlderLlamaCppOfChimerasGoesOnceTheNewerIsThere(t *testing.T) {
	works := llamaScript("fake-llama", filepath.Join(t.TempDir(), "x"))
	serveLlama(t, works, works)
	t.Setenv("HOME", t.TempDir())
	data := t.TempDir()
	start := func() *App {
		a := NewApp(data, 0, 0, "http://127.0.0.1:1")
		a.cable.addrsF = func() []cableAddr { return nil }
		a.cable.Start()
		t.Cleanup(a.cable.Stop)
		return a
	}
	in := filepath.Join(data, "llama.cpp")
	put := func(dir string) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, n := range []string{"llama-server", "ggml-rpc-server"} {
			if err := os.WriteFile(filepath.Join(dir, n), []byte(works), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	there := func() string {
		var names []string
		entries, _ := os.ReadDir(in)
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return strings.Join(names, " ")
	}
	put(filepath.Join(in, "b12000"))
	put(filepath.Join(in, "my-build"))
	put(filepath.Join(in, ".next")) // unpacked by a Chimera that ended in the middle
	a := start()
	if there() != "b12000 my-build" || ownRelease(data, a.cable.programs().Server) != "b12000" {
		t.Fatalf("with no newer one: %q, used: %+v", there(), a.cable.programs())
	}
	get := func(a *App) {
		t.Helper()
		j, err := a.cable.GetLlama()
		if err != nil {
			t.Fatal(err)
		}
		if done := waitCableJob(t, a, j.ID); done.State != "done" {
			t.Fatalf("getting it: %+v", done)
		}
	}
	link := &hostLink{c: a.cable, id: "x", stop: make(chan struct{})}
	a.cable.mu.Lock()
	a.cable.hosting["x"] = link // a pair's server runs
	a.cable.mu.Unlock()
	get(a)
	if there() != "b12000 "+llamaRelease+" my-build" {
		t.Fatalf("while a pair runs: %q", there())
	}
	a.cable.mu.Lock()
	delete(a.cable.hosting, "x")
	a.cable.mu.Unlock()
	a.cable.Stop()
	if start(); there() != llamaRelease+" my-build" {
		t.Fatalf("at the next start: %q", there())
	}

	// And at once when no pair runs.
	os.RemoveAll(filepath.Join(in, llamaRelease))
	put(filepath.Join(in, "b12000"))
	if get(start()); there() != llamaRelease+" my-build" {
		t.Fatalf("with no pair running: %q", there())
	}
}

// What didn't fit is about the two programs that were tried: with another build of the person's own in the place of
// either, the pair is tried again.
func TestAnotherLlamaCppPutThereByHandIsTried(t *testing.T) {
	if !cableSupported() {
		t.Skip("cable pairs run on Macs with Apple silicon")
	}
	ca := newCableApps(t, false, nil)
	a, b := ca.a, ca.b
	b.cable.setLend(true)
	ca.meet(t)
	fail := func(todo string) {
		t.Helper()
		spec := EngineSpec{ID: "x", Command: []string{a.cable.programs().Server}, Pair: &PairLink{Peer: "b", PeerName: "FX1"}}
		if why := a.cable.heardMismatch(spec, "E RPC server version mismatch: 12.0.0"); why != llamaDifferent+todo+llamaWhere {
			t.Fatalf("what the chat says: %q", why)
		}
		ca.hear(t)
		if ok, _ := a.cable.helperReady("b"); ok || b.cable.View(context.Background()).Peers[0].Differs == "" {
			t.Fatal("it isn't kept, or FX1 doesn't hear of it")
		}
	}
	pick := func(x *App) {
		t.Helper()
		dir := t.TempDir()
		fakeLlamaPrograms(t, dir, filepath.Join(dir, "log"), false)
		if err := os.RemoveAll(filepath.Join(x.dataDir, "llama.cpp")); err != nil {
			t.Fatal(err)
		}
		if code := cableAsk(t, x, "POST", "/api/cable/programs", map[string]string{"folder": dir}, nil); code != 200 {
			t.Fatalf("picking a folder: %d", code)
		}
		ca.hear(t)
	}
	fits := func(what string) {
		t.Helper()
		if ok, why := a.cable.helperReady("b"); !ok {
			t.Fatalf("%s: %q", what, why)
		}
		if d := b.cable.View(context.Background()).Peers[0].Differs; d != "" {
			t.Fatalf("%s: FX1 says %q", what, d)
		}
	}
	fail("Press Get llama.cpp on both.")
	pick(a)
	fits("another llama-server on FX2")

	// FX1 had Chimera's own, and goes back to a build of the person's.
	works := llamaScript("fake-llama", filepath.Join(t.TempDir(), "x"))
	serveLlama(t, works, works)
	j, err := b.cable.GetLlama()
	if err != nil {
		t.Fatal(err)
	}
	if done := waitCableJob(t, b, j.ID); done.State != "done" {
		t.Fatalf("%+v", done)
	}
	ca.hear(t)
	fail("Press Get llama.cpp on FX2 too.") // by name: the chat may be another computer's
	pick(b)
	fits("another layer server on FX1")
}

// A llama-server that somebody built without RPC, as llama.cpp is built unless asked for, ends with a word on its usage: what
// to press is said instead, and pressing it has the pair run, though the folder it's in was picked by the person.
func TestALlamaServerBuiltWithoutRPCSaysWhatToPress(t *testing.T) {
	newLog := filepath.Join(t.TempDir(), "new.jsonl")
	serveLlama(t, llamaScript("fake-llama", newLog), llamaScript("fake-layers", newLog))
	var mine string
	ca := newCableApps(t, false, func(dir, who string) {
		at := filepath.Join(dir, "llama.cpp")
		fakeLlamaPrograms(t, at, filepath.Join(dir, "programs.jsonl"), false)
		if who == "a" { // FX2: only a llama-server
			mine = filepath.Join(at, "llama-server")
			os.Remove(filepath.Join(at, "ggml-rpc-server"))
			if err := os.WriteFile(mine, []byte("#!/bin/sh\nprintf 'error while handling argument \"--rpc\": RPC not supported in this build\\n\\nusage:\\n--rpc SERVERS\\n\\nto show complete usage, run with -h\\n' >&2\nexit 1\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	})
	a, b := ca.a, ca.b
	ctx := context.Background()
	b.cable.setLend(true)
	ca.meet(t)
	spec, err := a.cable.AddPair(ctx, pairRequest{Model: tinyModel(t, a), Peer: "b", Share: 40})
	if err != nil {
		t.Fatal(err)
	}
	run := func() genEvent {
		return a.engines.Run(ctx, spec.ID, []ChatMessage{{Role: "user", Content: "hi"}}, "off", func(genEvent) {})
	}
	const todo = "The llama-server on FX2 was built without RPC, which pairs need. Press Get llama.cpp on FX2."
	if final := run(); final.Type != "error" || final.Error != todo+llamaWhere {
		t.Fatalf("the first try: %+v", final)
	}
	ca.hear(t)
	v := a.cable.View(ctx)
	if v.Peers[0].Differs != todo || v.Programs.Get == "" || !strings.HasPrefix(v.Pairs[0].View.Why, todo) {
		t.Fatalf("FX2 says %q, its pair %+v, and it offers %q", v.Peers[0].Differs, v.Pairs[0].View, v.Programs.Get)
	}
	if ok, why := a.cable.helperReady("b"); ok || why != todo {
		t.Fatalf("still offered: %q", why)
	}
	if d := b.cable.View(ctx).Peers[0].Differs; d != "" {
		t.Fatalf("there's nothing to do on FX1, and it says %q", d)
	}
	starts := func() int { return len(readLines(t, filepath.Join(b.dataDir, "programs.jsonl"))) }
	before := starts()
	if final := run(); final.Error != todo+llamaWhere || starts() != before {
		t.Fatalf("the second try: %+v, FX1's layer server started %d then %d", final, before, starts())
	}

	j, err := a.cable.GetLlama()
	if err != nil {
		t.Fatal(err)
	}
	if done := waitCableJob(t, a, j.ID); done.State != "done" {
		t.Fatalf("getting it: %+v", done)
	}
	ca.hear(t)
	if v = a.cable.View(ctx); v.Programs.Server == mine || v.Peers[0].Differs != "" || v.Pairs[0].View.State != "stopped" || v.Pairs[0].View.Why != "" {
		t.Fatalf("once it's here: %+v, %q, %+v", v.Programs, v.Peers[0].Differs, v.Pairs[0].View)
	}
	if final := run(); final.Type != "done" {
		t.Fatalf("the pair now: %+v", final)
	}

	// The words of an older one, and those of any other trouble.
	log := filepath.Join(t.TempDir(), "x.log")
	es := EngineSpec{ID: "x", Command: []string{mine}, Pair: &PairLink{Peer: "b", PeerName: "FX1"}}
	for text, want := range map[string]string{"error: invalid argument: --rpc\n": todo + llamaWhere, "error: failed to load model\n": ""} {
		if err := os.WriteFile(log, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := a.cable.cantRunPairs(es, log); got != want {
			t.Errorf("%q: %q", text, got)
		}
	}
}

// "Check again" has a pair whose programs didn't fit tried again: someone may have changed them by hand.
func TestCheckAgainForgetsThatTwoLlamaCppsDidntFit(t *testing.T) {
	if !cableSupported() {
		t.Skip("cable pairs run on Macs with Apple silicon")
	}
	ca := newCableApps(t, false, nil)
	a := ca.a
	spec := EngineSpec{ID: "x", Command: []string{a.cable.programs().Server}, Pair: &PairLink{Peer: "b", PeerName: "FX1"}}
	if why := a.cable.heardMismatch(spec, "Failed to connect to 127.0.0.1:50052"); why != "" {
		t.Fatalf("a cable that's gone isn't a version: %q", why)
	}
	if ok, _ := a.cable.helperReady("b"); ok { // FX1 hasn't lent its memory
		t.Fatal("ready without FX1's yes")
	}
	ca.b.cable.setLend(true)
	ca.meet(t)
	for _, line := range []string{"E RPC server version mismatch: 12.0.0", "E RPC hello exchange with the server failed", "E RPC handshake failed for 127.0.0.1:50052"} {
		log := filepath.Join(t.TempDir(), "x.log")
		if err := os.WriteFile(log, []byte("llama_model_load: x\n"+line+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := pairStartTrouble(log); got != line { // so its server is stopped before it loads all of the model here
			t.Fatalf("%q in its log: read as %q", line, got)
		}
		if why := a.cable.heardMismatch(spec, line); !strings.HasPrefix(why, llamaDifferent) {
			t.Fatalf("%q: %q", line, why)
		}
		if ok, _ := a.cable.helperReady("b"); ok {
			t.Fatalf("%q: still ready", line)
		}
		if a.cable.hello().Llama.Unfit != "b:" {
			t.Fatalf("it doesn't tell FX1: %+v", a.cable.hello().Llama)
		}
		cableAsk(t, a, "GET", "/api/cable?fresh=1", nil, nil)
		ca.meet(t)
		if ok, why := a.cable.helperReady("b"); !ok {
			t.Fatalf("%q: after Check again: %q", line, why)
		}
	}
	log := filepath.Join(t.TempDir(), "x.log")
	if err := os.WriteFile(log, []byte("error: invalid argument: --rpc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if why := a.cable.cantRunPairs(spec, log); why == "" {
		t.Fatal("one built without RPC isn't known by its words")
	}
	if ok, _ := a.cable.helperReady("b"); ok {
		t.Fatal("still ready with a llama-server that can't run pairs")
	}
	cableAsk(t, a, "GET", "/api/cable?fresh=1", nil, nil)
	ca.meet(t)
	if ok, why := a.cable.helperReady("b"); !ok {
		t.Fatalf("one built without RPC, after Check again: %q", why)
	}
}

func TestVersionsOfLlamaCppThatWorkTogether(t *testing.T) {
	for _, c := range []struct {
		server, layers string
		fit            bool
	}{
		{"12.0.0", "12.0.0", true}, {"12.1.0", "12.0.3", true}, {"12.0.0", "12.1.0", false}, {"12.0.0", "11.0.0", false}, {"11.0.0", "12.0.0", false},
		{"", "12.0.0", true}, {"12.0.0", "", true}, {"12.0.0", "what?", true}, {"12", "11", true},
	} {
		if got := llamaFits(c.server, c.layers); got != c.fit {
			t.Errorf("llama-server %q with layers %q: %v", c.server, c.layers, got)
		}
	}
	if llamaSpeaks[llamaRelease] == "" {
		t.Errorf("what %s speaks isn't in llamaSpeaks", llamaRelease)
	}

	// What to press, by what each Mac has.
	peer := func(gets string) pairHello { return pairHello{ID: "b", Name: "FX1", Llama: llamaHello{Gets: gets}} }
	for _, c := range []struct {
		here, there    bool
		gets, me, want string
	}{
		{false, false, llamaRelease, "", "Press Get llama.cpp on both."},
		{true, false, llamaRelease, "", "Press Get llama.cpp on FX1 too."},
		{false, true, llamaRelease, "", "Press Get llama.cpp here too."},
		{false, true, llamaRelease, "FX2", "Press Get llama.cpp on FX2 too."},
		{true, false, llamaRelease, "FX2", "Press Get llama.cpp on FX1 too."},
		{false, false, "", "", "Put this Chimera on FX1 too, then press Get llama.cpp on both."},
		{true, false, "", "", "Put this Chimera on FX1 too, then press Get llama.cpp there."},
		{true, true, "b99999", "", "Put the same Chimera on both, then press Get llama.cpp on both."},
	} {
		if got := llamaWords(c.here, c.there, peer(c.gets), c.me); got != "The two Macs have different versions of llama.cpp. "+c.want {
			t.Errorf("here %v, there %v, gets %q, by the name %q: %q", c.here, c.there, c.gets, c.me, got)
		}
	}
}

// Two Macs with different Chimeras, each with the llama.cpp its own names: known before anything is tried, when their
// versions don't fit. A Chimera from before this says nothing of its llama.cpp, and isn't said anything of either.
func TestTwoChimerasWithDifferentLlamaCppsAreKnownBeforehand(t *testing.T) {
	works := llamaScript("fake-llama", filepath.Join(t.TempDir(), "x"))
	serveLlama(t, works, works)
	t.Setenv("HOME", t.TempDir())
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	t.Cleanup(a.cable.Stop)
	j, err := a.cable.GetLlama()
	if err != nil {
		t.Fatal(err)
	}
	if done := waitCableJob(t, a, j.ID); done.State != "done" {
		t.Fatalf("%+v", done)
	}
	newer := pairHello{ID: "b", Name: "FX1", Layers: true, Server: true, Llama: llamaHello{Gets: "b99999", Server: "b99999", Layers: "b99999", Speaks: "13.0.0"}}
	const same = "The two Macs have different versions of llama.cpp. Put the same Chimera on both, then press Get llama.cpp on both."
	if d := a.cable.llamaDiffers(newer, true); d != same {
		t.Errorf("a newer Chimera's: %q", d)
	}
	newer.Llama.Speaks = llamaSpeaks[llamaRelease]
	if d := a.cable.llamaDiffers(newer, true); d != "" {
		t.Errorf("a newer release that speaks the same: %q", d)
	}
	own := newer
	own.Llama = llamaHello{Gets: llamaRelease, Speaks: "", Sends: true} // a build of the person's own there
	if d := a.cable.llamaDiffers(own, true); d != "" {
		t.Errorf("a build nothing is known of: %q", d)
	}

	// The other way round: FX1 would run the model, and this Mac holds its layers, only when it lends its memory.
	older := pairHello{ID: "b", Name: "FX1", Server: true, Llama: llamaHello{Gets: llamaRelease, Server: "b12000", Speaks: "11.0.0"}}
	if d := a.cable.llamaDiffers(older, false); d != "" {
		t.Errorf("this Mac's memory isn't lent: %q", d)
	}
	a.cable.setLend(true)
	if d := a.cable.llamaDiffers(older, false); d != "The two Macs have different versions of llama.cpp. Press Get llama.cpp on FX1 too." {
		t.Errorf("this Mac's memory is lent: %q", d)
	}
	if d := a.cable.llamaDiffers(older, true); d != "" {
		t.Errorf("for a pair run here: %q", d)
	}

	var before pairHello // what a Chimera 1.2.0 answers
	if err := json.Unmarshal([]byte(`{"id":"b","name":"FX1","version":"1.2.0","lends_memory":true,"layers":true,"server":true,"usable_gb":17.3,"ram_gb":24,"chip":"Apple M4 Pro"}`), &before); err != nil {
		t.Fatal(err)
	}
	if before.Llama != (llamaHello{}) || a.cable.llamaDiffers(before, false) != "" {
		t.Errorf("an older Chimera: %+v %q", before.Llama, a.cable.llamaDiffers(before, false))
	}
}

// Real programs of llama.cpp over a pretend cable: a small model with part of its layers in the layer server. With
// CHIMERA_TEST_LLAMA=<a folder with llama-server and ggml-rpc-server> and CHIMERA_TEST_GGUF=<a small model>; with
// CHIMERA_TEST_LLAMA_OTHER the other end has that folder's programs. A Chimera that names a newer release is tried so.
func TestARealPairOfLlamaCppOverAPretendCable(t *testing.T) {
	dir, model, other := os.Getenv("CHIMERA_TEST_LLAMA"), os.Getenv("CHIMERA_TEST_GGUF"), os.Getenv("CHIMERA_TEST_LLAMA_OTHER")
	if dir == "" || model == "" {
		t.Skip("only with CHIMERA_TEST_LLAMA and CHIMERA_TEST_GGUF")
	}
	ca := newCableApps(t, false, func(dir, who string) {})
	a, b := ca.a, ca.b
	use := func(x *App, dir string) {
		t.Helper()
		if code := cableAsk(t, x, "POST", "/api/cable/programs", map[string]string{"folder": dir}, nil); code != 200 {
			t.Fatalf("%s: %d", dir, code)
		}
	}
	use(a, dir)
	if other == "" {
		other = dir
	}
	use(b, other)
	a.cable.mu.Lock()
	a.cable.st.Folders = []string{filepath.Dir(model)}
	a.cable.mu.Unlock()
	b.cable.setLend(true)
	ca.meet(t)
	ctx := context.Background()
	for _, m := range a.cable.Models(ctx) {
		t.Logf("a model here: %s %s", m.Name, m.Err)
	}
	spec, err := a.cable.AddPair(ctx, pairRequest{Model: model, Peer: "b", Share: 50, Context: 2048})
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	last, note, wrote := "", "", ""
	final := a.engines.RunWith(ctx, spec.ID, []ChatMessage{{Role: "user", Content: "Once upon a time"}}, engineRun{Thinking: "off", Note: &note, NoTools: true, Lent: true, MaxTokens: 60}, func(e genEvent) {
		if words, _, _ := strings.Cut(e.Reason, "… ("); e.Type == "status" && words != last {
			last = words
			t.Logf("%5.1fs %s", time.Since(started).Seconds(), words)
		}
		if e.Type != "status" {
			wrote += e.Content
		}
	})
	t.Logf("%5.1fs %s %q %s", time.Since(started).Seconds(), final.Type, wrote, final.Error)
	layers, _ := os.ReadFile(filepath.Join(b.dataDir, "engines", "cable-layers.log"))
	version := ""
	for _, l := range strings.Split(string(layers), "\n") {
		if strings.HasPrefix(l, "Starting RPC server v") {
			version = strings.TrimPrefix(l, "Starting RPC server v")
		}
	}
	t.Logf("the layer server speaks %s; at FX2: %q, at FX1: %q", version, a.cable.llamaDiffers(b.cable.hello(), false), b.cable.llamaDiffers(a.cable.hello(), false))
	if other != dir {
		return // what they say of two versions is in the log
	}
	if final.Type != "done" || wrote == "" {
		t.Fatalf("the reply: %q %+v", wrote, final)
	}
	if r := filepath.Base(dir); strings.HasSuffix(r, llamaRelease) && version != llamaSpeaks[llamaRelease] {
		t.Fatalf("%s speaks %s, and llamaSpeaks says %s", r, version, llamaSpeaks[llamaRelease])
	}
}
