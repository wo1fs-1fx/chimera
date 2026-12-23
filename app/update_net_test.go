package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// eventually waits for something that takes a while when this computer is busy with other things: macOS
// alone looks at a new program for a second or more before it starts.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited 30 s for %s", what)
		}
	}
}

// updateRig is a network of one host and the computers a test adds. Nobody's Chimera is replaced in it: a
// computer that would quit says so in quit.
type updateRig struct {
	key  ed25519.PrivateKey
	hub  *Hub
	host *App
	srv  *httptest.Server
	seen *seenReqs
	// between is what stands between the computers and the hub: nil lets everything through.
	between atomic.Pointer[func(w http.ResponseWriter, r *http.Request, next http.Handler)]
	hubNow  atomic.Pointer[Hub]
}

// fastUpdates makes what an update waits for short.
func fastUpdates(t *testing.T) {
	t.Helper()
	was := []time.Duration{updateLook, updateQuiet, updateLost, updateLeaveBe, updateAgain}
	updateLook, updateQuiet, updateLost, updateLeaveBe, updateAgain = 50*time.Millisecond, 100*time.Millisecond, 20*time.Second, 300*time.Millisecond, 50*time.Millisecond
	here := updateHere
	updateHere = "linux/amd64" // where Chimera is one program, whatever runs the tests
	t.Cleanup(func() {
		updateLook, updateQuiet, updateLost, updateLeaveBe, updateAgain = was[0], was[1], was[2], was[3], was[4]
		updateHere = here
	})
}

func newUpdateRig(t *testing.T) *updateRig {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("its stand-in programs are shell scripts")
	}
	fastUpdates(t)
	r := &updateRig{key: newTestKey(t), hub: helperTestHub(t), seen: &seenReqs{}}
	r.host = r.app(t, stampA)
	r.hubNow.Store(r.hub)
	r.srv = httptest.NewServer(r.seen.wrap(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		next := r.hubNow.Load().routes()
		if f := r.between.Load(); f != nil && *f != nil {
			(*f)(w, q, next)
			return
		}
		next.ServeHTTP(w, q)
	})))
	t.Cleanup(func() { r.srv.CloseClientConnections(); r.srv.Close() })
	r.serveUpdates(r.hub)
	r.host.hub = r.hub
	r.join(t, r.host, "FX3")
	return r
}

func (r *updateRig) serveUpdates(h *Hub) {
	u := r.host.updates
	h.SetUpdates(r.host.config().DeviceID, u.store, u.ready, u.mayTake, u.Look)
}

// app is a computer whose Chimera was built at stamp, with a stand-in program in a folder of its own.
func (r *updateRig) app(t *testing.T, stamp string) *App {
	t.Helper()
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.cfg.AutoStartOllama = false // nothing here opens the Ollama of whoever runs the tests
	u := a.updates
	t.Cleanup(func() { a.QuitFor("test"); u.callOff(); u.work.Wait() })
	u.version, u.stamp, u.store.keys = "1.3.0", stamp, onlyKey(r.key)
	place := filepath.Join(t.TempDir(), "chimera")
	writeScript(t, place, scriptChimera("1.3.0", stamp))
	u.runs = func() ownPlace { return ownPlace{Place: place, How: runsPlain} }
	u.Start()
	return a
}

func scriptChimera(version, stamp string) string {
	return "#!/bin/sh\n[ \"$1\" = --version ] && echo chimera " + version + " built " + stamp + "\n"
}

func writeScript(t *testing.T, file, body string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func (r *updateRig) join(t *testing.T, a *App, name string) {
	t.Helper()
	if err := a.joinNetwork(addrOf(r.srv), r.hub.Invite(), "Alex", name); err != nil {
		t.Fatal(err)
	}
	r.beat(a)
}

// says is a computer's heartbeat, for the build it stands in for.
func (r *updateRig) says(a *App) heartbeatReq {
	return heartbeatReq{Name: a.config().DeviceName, AppVersion: a.updates.version, Built: a.updates.stamp, Platform: updateHere, Can: chimeraCan, updateBeat: a.updates.beat()}
}

func (r *updateRig) beat(a *App) {
	hb := r.says(a)
	c, err := a.node.client()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	snap, err := a.node.beats.exchange(ctx, c, hb, true)
	if err != nil {
		return
	}
	a.node.mu.Lock()
	a.node.snap = snap
	a.node.mu.Unlock()
	a.updates.heard(snap)
}

// put gives a computer an update made at stamp, and returns the new program's bytes.
func (r *updateRig) put(t *testing.T, a *App, stamp string) []byte {
	t.Helper()
	prog := []byte(scriptChimera("1.3.1", stamp) + "#" + strings.Repeat("x", 3<<20) + "\n")
	from := writeUpdate(t, r.key, testManifest(stamp, map[string]updatePlatform{updateHere: oneProgram("chimera", prog)}), prog)
	if _, err := a.updates.store.add(from, a.updates.version, a.updates.stamp); err != nil {
		t.Fatal(err)
	}
	return prog
}

// row is what a computer's row says on another's page.
func (r *updateRig) row(on, of *App) updateRow {
	r.beat(on)
	on.node.mu.Lock()
	snap := on.node.snap
	on.node.mu.Unlock()
	return on.updates.view(snap).Rows[of.config().DeviceID]
}

func (r *updateRig) status(a *App) UpdateStatus {
	a.updates.mu.Lock()
	defer a.updates.mu.Unlock()
	return a.updates.st
}

func TestAComputerGetsItsUpdateFromTheNetworksHost(t *testing.T) {
	r := newUpdateRig(t)
	fx2 := r.app(t, stampA)
	r.join(t, fx2, "FX2")
	prog := r.put(t, r.host, stampB)
	release := fx2.underWay("a model is being downloaded") // so it goes no further than waiting
	defer release()

	// It's offered on both pages, and nothing happens by itself.
	if row := r.row(r.host, fx2); row.State != updOld || row.Press != "update" || row.Words != "Chimera 1.3.0" {
		t.Fatalf("FX2's row on the host: %+v", row)
	}
	r.beat(fx2)
	if row := r.row(fx2, fx2); row.Press != "update" {
		t.Errorf("its own row on its own page: %+v", row)
	}
	if row := r.row(fx2, r.host); row.State != updOld || row.Press != "" {
		t.Errorf("the host's row on another computer's page: %+v", row)
	}
	time.Sleep(100 * time.Millisecond)
	if n := r.seen.count("GET /v1/update/"); n != 0 || r.status(fx2).State != "" {
		t.Fatalf("it fetched %d things without being asked", n)
	}
	// Only the host's page can ask.
	if _, err := fx2.updates.Send(nil, true); err == nil || !strings.Contains(err.Error(), "Only the computer that hosts") {
		t.Errorf("another computer's page: %v", err)
	}

	if n, err := r.host.updates.Send([]string{fx2.config().DeviceID}, false); n != 1 || err != nil {
		t.Fatalf("asked %d: %v", n, err)
	}
	if row := r.row(r.host, fx2); row.State != updAsked || row.Words != "Starting" || row.Press != "cancel" {
		t.Errorf("just asked: %+v", row)
	}
	eventually(t, "FX2 has it and waits", func() bool { r.beat(fx2); return r.status(fx2).State == updWaiting })
	r.beat(fx2) // (the last one may have gone a moment before it began to wait)
	if p := fx2.updates.store.madeAt(stampB); p == nil || !p.have[updateHere] || fileSum(p.blob(sumOf(prog))) != sumOf(prog) {
		t.Fatalf("what it got: %+v", p)
	} else if p.from == "" {
		t.Error("it doesn't know that the network gave it")
	}
	if row := r.row(r.host, fx2); row.Words != "Waiting: a model is being downloaded" || row.Press != "cancel" {
		t.Errorf("while it waits: %+v", row)
	}
	if n := r.seen.count("GET /v1/update/files/"); n != 1 {
		t.Errorf("it asked for the file %d times", n)
	}
	// It doesn't offer the host what came from there.
	r.beat(fx2)
	if n := r.seen.count("POST /v1/update/offer"); n != 0 {
		t.Error("it offered the host its own update")
	}

	// Called off: nothing is left of it, and the update stays for the next time.
	r.host.updates.Cancel([]string{fx2.config().DeviceID})
	r.beat(fx2)
	eventually(t, "FX2 lets go", func() bool { return r.status(fx2).State == "" })
	if row := r.row(r.host, fx2); row.State != updOld {
		t.Errorf("called off, and the host still shows what it said before: %+v", row)
	}
	r.beat(fx2)
	if row := r.row(r.host, fx2); row.State != updOld || row.Press != "update" {
		t.Errorf("after calling it off: %+v", row)
	}
	eventually(t, "nothing beside the program", func() bool {
		left, _ := filepath.Glob(filepath.Join(filepath.Dir(fx2.updates.runs().Place), ".Chimera-update-*"))
		return len(left) == 0
	})
	if n, _ := r.host.updates.Send([]string{fx2.config().DeviceID}, false); n != 1 {
		t.Fatal("it can't be asked again")
	}
	r.beat(fx2)
	eventually(t, "FX2 waits again", func() bool { return r.status(fx2).State == updWaiting })
	if n := r.seen.count("GET /v1/update/files/"); n != 1 {
		t.Errorf("it fetched the file again (%d)", n)
	}
}

func TestADownloadGoesOnWhereItStopped(t *testing.T) {
	r := newUpdateRig(t)
	fx2 := r.app(t, stampA)
	defer fx2.underWay("something")()
	r.join(t, fx2, "FX2")
	prog := r.put(t, r.host, stampB)
	var ranges []string
	var mu sync.Mutex
	n := 0
	stop := func(w http.ResponseWriter, q *http.Request, next http.Handler) {
		if !strings.HasPrefix(q.URL.Path, "/v1/update/files/") {
			next.ServeHTTP(w, q)
			return
		}
		mu.Lock()
		ranges = append(ranges, q.Header.Get("Range"))
		n++
		k := n
		mu.Unlock()
		switch k {
		case 1: // the connection breaks after a megabyte
			next.ServeHTTP(&brokenPipe{ResponseWriter: w, most: 1 << 20}, q)
		case 2: // the host has restarted, and its hub is a new one, read from hub.json
			r.hub.mu.Lock()
			r.hub.saveLocked()
			r.hub.mu.Unlock()
			h := NewHub(r.hub.path, 0)
			r.serveUpdates(h)
			r.hubNow.Store(h)
			w.WriteHeader(http.StatusBadGateway)
		case 3: // it sends the whole file though a part was asked for
			q.Header.Del("Range")
			next.ServeHTTP(&brokenPipe{ResponseWriter: w, most: 2 << 20}, q)
		case 4: // it's busy with others
			w.WriteHeader(429)
		default:
			next.ServeHTTP(w, q)
		}
	}
	r.between.Store(&stop)
	r.host.updates.Send([]string{fx2.config().DeviceID}, false)
	r.beat(fx2)
	eventually(t, "FX2 has it", func() bool { return r.status(fx2).State == updWaiting })
	mu.Lock()
	defer mu.Unlock()
	if want := " bytes=1048576- bytes=1048576- bytes=2097152- bytes=2097152-"; strings.Join(ranges, " ") != want {
		t.Errorf("it asked for %q, want %q", strings.Join(ranges, " "), want)
	}
	if p := fx2.updates.store.madeAt(stampB); p == nil || fileSum(p.blob(sumOf(prog))) != sumOf(prog) {
		t.Error("what it put together isn't the file")
	}
	// The order was kept over the hub's restart.
	h := r.hubNow.Load()
	h.mu.Lock()
	defer h.mu.Unlock()
	if o := h.st.Devices[fx2.config().DeviceID].orderLocked(); o == nil || o.Built != stampB {
		t.Errorf("the order after a restart: %+v", o)
	}
}

// brokenPipe lets so many bytes through, and then the connection ends.
type brokenPipe struct {
	http.ResponseWriter
	most int
}

func (b *brokenPipe) Unwrap() http.ResponseWriter { return b.ResponseWriter }
func (b *brokenPipe) Write(p []byte) (int, error) {
	if len(p) > b.most {
		_, _ = b.ResponseWriter.Write(p[:b.most])
		b.ResponseWriter.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}
	b.most -= len(p)
	return b.ResponseWriter.Write(p)
}

func TestAFileChangedOnTheWayIsNeverUsed(t *testing.T) {
	r := newUpdateRig(t)
	fx2 := r.app(t, stampA)
	r.join(t, fx2, "FX2")
	r.put(t, r.host, stampB)
	n := 0
	change := func(w http.ResponseWriter, q *http.Request, next http.Handler) {
		if !strings.HasPrefix(q.URL.Path, "/v1/update/files/") {
			next.ServeHTTP(w, q)
			return
		}
		n++
		rec := httptest.NewRecorder()
		next.ServeHTTP(rec, q)
		b := rec.Body.Bytes()
		b[1000] ^= 1
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		w.Write(b)
	}
	r.between.Store(&change)
	r.host.updates.Send([]string{fx2.config().DeviceID}, false)
	r.beat(fx2)
	eventually(t, "FX2 gives up", func() bool { return r.status(fx2).State == updFailed })
	if st := r.status(fx2); !strings.Contains(st.Error, "isn't the one that was signed") || n != 3 {
		t.Errorf("after %d tries: %+v", n, st)
	}
	if p := fx2.updates.store.madeAt(stampB); p != nil {
		t.Error("it's in the store")
	}
	row := r.row(r.host, fx2)
	r.beat(fx2)
	row = r.row(r.host, fx2)
	if row.State != updFailed || !strings.HasPrefix(row.Words, "Failed: a file in it") || row.Press != "again" {
		t.Errorf("its row: %+v", row)
	}
	// The same order isn't taken up again by itself; a new press is.
	r.beat(fx2)
	time.Sleep(50 * time.Millisecond)
	if n != 3 || r.status(fx2).State != updFailed {
		t.Errorf("it went on trying (%d)", n)
	}
	r.between.Store(nil)
	defer fx2.underWay("something")()
	if n, err := r.host.updates.Send([]string{fx2.config().DeviceID}, false); n != 1 || err != nil {
		t.Fatalf("again: %d %v", n, err)
	}
	r.beat(fx2)
	eventually(t, "FX2 has it", func() bool { return r.status(fx2).State == updWaiting })
}

// What a hub that isn't to be trusted could send.
func TestAComputerTakesNothingItShouldnt(t *testing.T) {
	r := newUpdateRig(t)
	fx2 := r.app(t, stampB)
	r.join(t, fx2, "FX2")
	r.put(t, r.host, stampC)
	prog := []byte(scriptChimera("1.3.1", stampC))
	send := func(raw, sig []byte) {
		f := func(w http.ResponseWriter, q *http.Request, next http.Handler) {
			if q.URL.Path == "/v1/update/manifest" {
				writeJSON(w, 200, map[string]string{"manifest": base64.StdEncoding.EncodeToString(raw), "sig": base64.StdEncoding.EncodeToString(sig)})
				return
			}
			next.ServeHTTP(w, q)
		}
		r.between.Store(&f)
	}
	try := func(name, says string) {
		t.Helper()
		files := r.seen.count("GET /v1/update/files/")
		r.host.updates.Cancel(nil)
		r.beat(fx2)
		if n, err := r.host.updates.Send([]string{fx2.config().DeviceID}, false); n != 1 {
			t.Fatalf("%s: %v", name, err)
		}
		r.beat(fx2)
		eventually(t, name, func() bool { return r.status(fx2).State == updFailed })
		if st := r.status(fx2); !strings.Contains(st.Error, says) {
			t.Errorf("%s: %q, want %q", name, st.Error, says)
		}
		if r.seen.count("GET /v1/update/files/") != files {
			t.Errorf("%s: it fetched files", name)
		}
		if fx2.updates.store.madeAt(stampC) != nil {
			t.Errorf("%s: it's in the store", name)
		}
		if left, _ := filepath.Glob(filepath.Join(filepath.Dir(fx2.updates.runs().Place), ".Chimera-update-*")); len(left) > 0 {
			t.Errorf("%s: something lies beside the program", name)
		}
	}
	good := testManifest(stampC, map[string]updatePlatform{updateHere: oneProgram("chimera", prog)})
	raw, _ := signed(t, r.key, good)
	send(raw, nil)
	try("unsigned", "isn't signed")
	send(signed(t, newTestKey(t), good))
	try("signed with another key", "isn't signed")
	bad := testManifest(stampC, map[string]updatePlatform{updateHere: oneProgram("../chimera", prog)})
	send(signed(t, r.key, bad))
	try("a file outside of its folder", "isn't a name a file here can have")
	send(signed(t, r.key, testManifest(stampA, good.Platforms)))
	try("an older one", "another update than the one it asked for")
	older := good
	older.Version = "1.2.9"
	send(signed(t, r.key, older))
	try("an older version", "older Chimera")
	send(signed(t, r.key, testManifest(stampC, map[string]updatePlatform{"windows/amd64": oneProgram("Chimera.exe", prog)})))
	try("nothing for this system", "holds no Chimera for this computer")
	gone := func(w http.ResponseWriter, q *http.Request, next http.Handler) {
		if q.URL.Path == "/v1/update/manifest" {
			writeErr(w, 404, "The network's host doesn't have that update any more.")
			return
		}
		next.ServeHTTP(w, q)
	}
	r.between.Store(&gone)
	try("gone from the host", "doesn't have that update any more")
}

func TestTheNewBuildIsTriedBeforeAnythingStops(t *testing.T) {
	r := newUpdateRig(t)
	fx2 := r.app(t, stampA)
	r.join(t, fx2, "FX2")
	place := fx2.updates.runs().Place
	before, _ := os.ReadFile(place)
	try := func(stamp, prog, says string) {
		t.Helper()
		from := writeUpdate(t, r.key, testManifest(stamp, map[string]updatePlatform{updateHere: oneProgram("chimera", []byte(prog))}), []byte(prog))
		if _, err := r.host.updates.store.add(from, "1.3.0", stampA); err != nil {
			t.Fatal(err)
		}
		if n, err := r.host.updates.Send([]string{fx2.config().DeviceID}, false); n != 1 {
			t.Fatal(err)
		}
		r.beat(fx2)
		eventually(t, says, func() bool { st := r.status(fx2); return st.State == updFailed && st.Built == stamp })
		if st := r.status(fx2); !strings.Contains(st.Error, says) {
			t.Errorf("%q, want %q", st.Error, says)
		}
		if after, _ := os.ReadFile(place); !bytes.Equal(before, after) {
			t.Fatal("the program was touched")
		}
		if left, _ := os.ReadDir(filepath.Dir(place)); len(left) != 1 {
			t.Errorf("%d things lie beside the program", len(left)-1)
		}
		select {
		case <-fx2.quit:
			t.Fatal("Chimera quit")
		default:
		}
	}
	try(stampB, "#!/bin/sh\nexit 7\n", "doesn't run on this computer")
	try(stampC, scriptChimera("1.3.1", stampB), "isn't the one it should be")
	// A later one was put in its place by hand while this one runs.
	writeScript(t, place, scriptChimera("1.3.1", "2027-01-01T00:00:00Z"))
	before, _ = os.ReadFile(place)
	try(stampD, scriptChimera("1.3.1", stampD), "put in its place already")
	// No room beside it.
	writeScript(t, place, scriptChimera("1.3.0", stampA))
	before, _ = os.ReadFile(place)
	was := diskFree
	defer func() { diskFree = was }()
	diskFree = func(dir string) int64 {
		if dir == filepath.Dir(place) {
			return 1000
		}
		return 1 << 40
	}
	try("2026-12-23T11:00:00Z", scriptChimera("1.3.1", "2026-12-23T11:00:00Z"), "isn't room on the disk")
	diskFree = was
	if os.Getuid() != 0 {
		_ = os.Chmod(filepath.Dir(place), 0o555)
		defer os.Chmod(filepath.Dir(place), 0o755)
		try("2026-12-23T12:00:00Z", scriptChimera("1.3.1", "2026-12-23T12:00:00Z"), "can't be written to")
	}
}

func TestWhatAComputerSaysOfWhyItCant(t *testing.T) {
	r := newUpdateRig(t)
	r.put(t, r.host, stampB)
	say := func(name string, change func(a *App), words, tip string) {
		t.Helper()
		a := r.app(t, stampA)
		change(a)
		a.updates.why = a.updates.cant()
		r.join(t, a, name)
		row := r.row(r.host, a)
		if row.Words != words || row.Press != "" || !strings.Contains(row.Tip, tip) {
			t.Errorf("%s: %+v", name, row)
		}
		if n, err := r.host.updates.Send([]string{a.config().DeviceID}, false); n != 0 || err == nil {
			t.Errorf("%s can be asked: %v", name, err)
		}
	}
	say("nokey", func(a *App) { a.updates.store.keys = func() []ed25519.PublicKey { return nil } }, "Can't update itself: it was built without an update key", "without an update key.")
	say("nostamp", func(a *App) { a.updates.stamp = "" }, "Can't update itself: it doesn't say when it was built", "when it was built.")
	say("off", func(a *App) { a.updateConfig(func(c *Config) { c.UpdatesOff = true }) }, "Takes no updates from the network", "switched off there")
	say("locked", func(a *App) {
		a.updates.runs = func() ownPlace { return ownPlace{Place: "/x", Why: "/usr/local/bin can't be written to"} }
	}, "Can't update itself: /usr/local/bin can't be written to", "/usr/local/bin")
}

func TestSwitchingUpdatesOffDeclinesTheHostsOrder(t *testing.T) {
	r := newUpdateRig(t)
	fx2 := r.app(t, stampA)
	defer fx2.underWay("something")()
	r.join(t, fx2, "FX2")
	r.put(t, r.host, stampB)
	r.host.updates.Send([]string{fx2.config().DeviceID}, false)
	r.beat(fx2)
	eventually(t, "FX2 waits", func() bool { return r.status(fx2).State == updWaiting })
	h := fx2.routes()
	call := func(path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		q := httptest.NewRequest("POST", "http://127.0.0.1"+path, strings.NewReader(body))
		q.Host = "127.0.0.1"
		q.Header.Set("X-Chimera", "1")
		h.ServeHTTP(w, q)
		return w
	}
	if w := call("/api/updates/take", `{"on":false}`); w.Code != 200 || !fx2.config().UpdatesOff {
		t.Fatalf("the switch: %d %s", w.Code, w.Body)
	}
	if st := r.status(fx2); st.State != updDeclined {
		t.Errorf("the order that waited: %+v", st)
	}
	r.beat(fx2)
	if row := r.row(r.host, fx2); row.State != updDeclined || row.Press != "" {
		t.Errorf("its row on the host: %+v", row)
	}
	// Its own person can still press it.
	if w := call("/api/updates/install", `{}`); w.Code != 200 {
		t.Errorf("pressed here: %d %s", w.Code, w.Body)
	}
	eventually(t, "it waits again", func() bool { return r.status(fx2).State == updWaiting })
	call("/api/updates/cancel", fmt.Sprintf(`{"devices":[%q]}`, fx2.config().DeviceID))
	eventually(t, "it's called off", func() bool { return r.status(fx2).State == "" })
	if w := call("/api/updates/take", `{"on":true}`); w.Code != 200 || fx2.config().UpdatesOff {
		t.Error("the switch, on again")
	}

	// Asked while it was off, and switched off before it heard of that: the order is declined as it comes.
	r.beat(fx2)
	if n, err := r.host.updates.Send([]string{fx2.config().DeviceID}, false); n != 1 {
		t.Fatalf("it can't be asked again: %v", err)
	}
	call("/api/updates/take", `{"on":false}`)
	got := r.seen.count("GET /v1/update/")
	r.beat(fx2)
	if st := r.status(fx2); st.State != updDeclined || r.seen.count("GET /v1/update/") != got {
		t.Errorf("an order that came after the switch: %+v", st)
	}
}

func TestAnUpdatePutOnAnotherComputerComesToTheHost(t *testing.T) {
	r := newUpdateRig(t)
	fx2 := r.app(t, stampA)
	r.join(t, fx2, "FX2")
	cut := int32(0)
	slow := func(w http.ResponseWriter, q *http.Request, next http.Handler) {
		if q.Method == "PUT" && atomic.AddInt32(&cut, 1) == 1 { // the first try breaks off after a while
			q.Body = io.NopCloser(io.MultiReader(io.LimitReader(q.Body, 1<<20+5), brokenReader{}))
		}
		next.ServeHTTP(w, q)
	}
	r.between.Store(&slow)
	prog := r.put(t, fx2, stampB)
	r.beat(fx2) // it hears that the host has none
	eventually(t, "the host has it", func() bool { return r.host.updates.store.madeAt(stampB) != nil })
	p := r.host.updates.store.madeAt(stampB)
	if !p.whole() || p.from != "FX2" || fileSum(p.blob(sumOf(prog))) != sumOf(prog) {
		t.Fatalf("what came: %+v", p)
	}
	if n := r.seen.count("PUT /v1/update/files/"); n != 2 {
		t.Errorf("%d times, with one break", n)
	}
	v := func() UpdatesView {
		r.beat(r.host)
		r.host.node.mu.Lock()
		defer r.host.node.mu.Unlock()
		return r.host.updates.view(r.host.node.snap)
	}()
	if v.Ready == nil || v.Ready.From != "FX2" || v.All != 2 {
		t.Errorf("the host's page: %+v", v)
	}
	// It waits there for a press, and isn't sent again.
	r.beat(fx2)
	r.beat(fx2)
	time.Sleep(50 * time.Millisecond)
	if n := r.seen.count("POST /v1/update/offer"); n != 2 || r.status(fx2).State != "" || r.status(r.host).State != "" {
		t.Errorf("offered %d times", n)
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestWhatTheHostTakesFromOthers(t *testing.T) {
	r := newUpdateRig(t)
	fx2, fx1 := r.app(t, stampA), r.app(t, stampA)
	r.join(t, fx2, "FX2")
	r.join(t, fx1, "FX1")
	r.put(t, r.host, stampB)
	call := func(a *App, method, path string, body io.Reader) (int, string) {
		q, _ := http.NewRequest(method, r.srv.URL+path, body)
		if a != nil {
			q.Header.Set("Authorization", "Bearer "+a.config().Token)
		}
		resp, err := http.DefaultClient.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	prog := []byte("a program of FX2's")
	offer := func(key ed25519.PrivateKey, stamp string) io.Reader {
		raw, sig := signed(t, key, testManifest(stamp, map[string]updatePlatform{updateHere: oneProgram("chimera", prog)}))
		b, _ := json.Marshal(map[string]string{"manifest": base64.StdEncoding.EncodeToString(raw), "sig": base64.StdEncoding.EncodeToString(sig)})
		return bytes.NewReader(b)
	}
	put := "/v1/update/files/" + sumOf(prog)
	for _, c := range []struct {
		name string
		a    *App
		path string
		body io.Reader
		code int
	}{
		{"nobody's", nil, "/v1/update/offer", offer(r.key, stampC), 401},
		{"unsigned", fx2, "/v1/update/offer", offer(newTestKey(t), stampC), 409},
		{"the one it has", fx2, "/v1/update/offer", offer(r.key, stampB), 409},
		{"older than its own", fx2, "/v1/update/offer", offer(r.key, "2026-12-01T10:00:00Z"), 409},
		{"no update", fx2, "/v1/update/offer", strings.NewReader("{"), 400},
	} {
		if code, body := call(c.a, "POST", c.path, c.body); code != c.code {
			t.Errorf("%s: %d %s", c.name, code, body)
		}
	}
	if code, _ := call(fx2, "PUT", put, bytes.NewReader(prog)); code != 404 {
		t.Errorf("a file nobody offered: %d", code)
	}
	if code, body := call(fx2, "POST", "/v1/update/offer", offer(r.key, stampC)); code != 200 || !strings.Contains(body, sumOf(prog)) {
		t.Fatalf("a good one: %d %s", code, body)
	}
	if code, _ := call(fx1, "POST", "/v1/update/offer", offer(r.key, stampD)); code != 429 {
		t.Errorf("a second one at the same time: %d", code)
	}
	for name, c := range map[string]struct {
		a    *App
		path string
		body string
		code int
	}{
		"from another computer":    {fx1, put, string(prog), 404},
		"a file it doesn't name":   {fx2, "/v1/update/files/" + sumOf([]byte("x")), "x", 404},
		"a path":                   {fx2, "/v1/update/files/..%2f..%2fhub.json", "x", 404},
		"too long":                 {fx2, put, string(prog) + "!", 400},
		"too short":                {fx2, put, "a", 400},
		"from the middle":          {fx2, put + "?from=5", string(prog)[5:], 409},
		"other bytes of that size": {fx2, put, strings.Repeat("y", len(prog)), 409},
	} {
		if code, body := call(c.a, "PUT", c.path, strings.NewReader(c.body)); code != c.code {
			t.Errorf("%s: %d %s, want %d", name, code, body, c.code)
		}
	}
	if r.host.updates.store.madeAt(stampC) != nil {
		t.Fatal("it's in the store before its files are")
	}
	if code, body := call(fx2, "PUT", put, bytes.NewReader(prog)); code != 200 || r.host.updates.store.madeAt(stampC) == nil {
		t.Errorf("the file: %d %s", code, body)
	}

	// Nothing over the network orders an update: there's no such way.
	for _, path := range []string{"/v1/update/send", "/v1/update/order", "/v1/updates/send", "/api/updates/send"} {
		if code, _ := call(fx2, "POST", path, strings.NewReader(`{"all":true}`)); code != 404 && code != 405 {
			t.Errorf("%s: %d", path, code)
		}
	}
}

func TestTheHostSendsOnlyAnUpdatesFiles(t *testing.T) {
	r := newUpdateRig(t)
	var others []*App
	for i := range 4 {
		a := r.app(t, stampA)
		r.join(t, a, fmt.Sprint("PC", i))
		others = append(others, a)
	}
	prog := r.put(t, r.host, stampB)
	get := func(a *App, path, rng string) *http.Response {
		q, _ := http.NewRequest("GET", r.srv.URL+path, nil)
		q.Header.Set("Authorization", "Bearer "+a.config().Token)
		if rng != "" {
			q.Header.Set("Range", rng)
		}
		resp, err := http.DefaultClient.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}
	file := "/v1/update/files/" + sumOf(prog)
	// (One that lies there and that no update names, as big as one that is.)
	stray := bytes.Repeat([]byte("s"), len(prog))
	if err := os.WriteFile(r.host.updates.store.madeAt(stampB).blob(sumOf(stray)), stray, 0o600); err != nil {
		t.Fatal(err)
	}
	resp := get(others[0], file, "bytes=100-")
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 206 || !bytes.Equal(b, prog[100:]) || resp.Header.Get("Content-Range") != fmt.Sprintf("bytes 100-%d/%d", len(prog)-1, len(prog)) {
		t.Errorf("a part: %d, %d bytes, %s", resp.StatusCode, len(b), resp.Header.Get("Content-Range"))
	}
	for path, code := range map[string]int{
		file[:len(file)-1]:                        404,
		"/v1/update/files/" + sumOf(stray):        404,
		"/v1/update/files/" + sumOf([]byte("")):   404,
		"/v1/update/files/manifest.json":          404,
		"/v1/update/files/%2e%2e%2fmanifest.json": 404,
	} {
		if resp := get(others[0], path, ""); resp.StatusCode != code {
			t.Errorf("%s: %d", path, resp.StatusCode)
		}
	}
	for _, rng := range []string{"bytes=0-5", "bytes=-5", "bytes=5-6,8-9", "bytes=99999999-", "bytes=x-"} {
		if resp := get(others[0], file, rng); resp.StatusCode != 416 {
			t.Errorf("Range %s: %d", rng, resp.StatusCode)
		}
	}
	if resp, _ := http.Get(r.srv.URL + file); resp.StatusCode != 401 {
		t.Errorf("a stranger: %d", resp.StatusCode)
	}

	// Three at a time. (A reader that stops after a little: the file is bigger than what lies between.)
	big := bytes.Repeat([]byte("big"), 20<<20)
	from := writeUpdate(t, r.key, testManifest(stampC, map[string]updatePlatform{updateHere: oneProgram("chimera", big)}), big)
	if _, err := r.host.updates.store.add(from, "1.3.0", stampA); err != nil {
		t.Fatal(err)
	}
	file = "/v1/update/files/" + sumOf(big)
	first := get(others[0], file, "")
	get(others[1], file, "")
	get(others[2], file, "")
	if resp := get(others[3], file, ""); resp.StatusCode != 429 || resp.Header.Get("Retry-After") == "" {
		t.Errorf("a fourth at the same time: %d", resp.StatusCode)
	}
	if n := r.hub.updatesGoing(); n != 3 {
		t.Errorf("%d are at it", n)
	}
	// The first computer asks again: its connection broke. It gets its place back at once.
	if resp := get(others[0], file, "bytes=1000-"); resp.StatusCode != 206 {
		t.Errorf("the first one again: %d", resp.StatusCode)
	}
	if n, err := io.Copy(io.Discard, first.Body); err == nil || n == int64(len(big)) {
		t.Errorf("its first connection went on (%d bytes, %v)", n, err)
	}
}
