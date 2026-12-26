package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/color"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Beside a running engine only free, speculative and purgeable pages count: the inactive ones are
// mostly the engine's own expert cache (Nov 30: a look counted 44 GB of them as free, loaded an
// 18 GB vision model and pushed the engine from 70 to 16 GB resident).
func TestMemoryBesideAnEngineLeavesItsPagesOut(t *testing.T) {
	out := `Mach Virtual Memory Statistics: (page size of 16384 bytes)
Pages free:                               57344.
Pages active:                           3000000.
Pages inactive:                         2703360.
Pages speculative:                         2048.
Pages throttled:                              0.
Pages wired down:                        450000.
Pages purgeable:                           1024.
"Translation faults":                 123456789.
Pages copy-on-write:                    1234567.
File-backed pages:                       885000.
Anonymous pages:                        4528000.
`
	lenient, ok := vmStatFree(out)
	if !ok || lenient != (57344+2703360+2048+1024)*16384 {
		t.Fatalf("free, inactive, speculative and purgeable: %d %v", lenient, ok)
	}
	strict, ok := vmStatBesideEngine(out)
	if !ok || strict != (57344+2048+1024)*16384 {
		t.Fatalf("beside an engine, free, speculative and purgeable only: %d %v", strict, ok)
	}
	// qwen3.8:27b: 18.2 GB on disk. Counting the engine's idle pages it seemed to fit; it doesn't.
	if room, _ := roomBeside(18.2e9, lenient, true); !room {
		t.Fatal("the old reading should have said yes here (that was the trouble)")
	}
	if room, why := roomBeside(18.2e9, strict, true); room || !strings.Contains(why, "is free") {
		t.Fatalf("beside an engine: room %v (%s)", room, why)
	}
	if _, ok := vmStatPages("no page size here", "Pages free"); ok {
		t.Fatal("vm_stat output without a page size read as known")
	}
}

// engines writes an engines.json of stand-in engines (TestFakeEngineServer), as many as
// names, and makes the App: ids "fake" (Fake Flash) and "other" (Other Engine), say.
func standInEngines(t *testing.T, edit func(*EngineSpec), names ...string) (*App, string) {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "requests.jsonl")
	var specs []EngineSpec
	for i := 0; i+1 < len(names); i += 2 {
		s := EngineSpec{ID: names[i], Name: names[i+1], Port: freePort(t), Context: 32768, MaxTokens: 8192,
			Command:  []string{os.Args[0], "-test.run=^TestFakeEngineServer$", "--", "fake-engine", "{port}", logPath},
			Thinking: []string{"off", "high"}, DefaultThinking: "off", StartSeconds: 30}
		if edit != nil {
			edit(&s)
		}
		specs = append(specs, s)
	}
	b, _ := json.Marshal(specs)
	if err := os.WriteFile(filepath.Join(dir, "engines.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	a := NewApp(dir, 0, 0, "http://127.0.0.1:1")
	t.Cleanup(a.engines.StopAll)
	return a, logPath
}

func engineStatus(a *App, id string) string {
	for _, v := range a.engines.Views() {
		if v.ID == id {
			return v.Status
		}
	}
	return ""
}

func engineView(t *testing.T, a *App, id string) EngineView {
	t.Helper()
	for _, v := range a.engines.Views() {
		if v.ID == id {
			return v
		}
	}
	t.Fatalf("no engine %s", id)
	return EngineView{}
}

func waitEngine(t *testing.T, a *App, id, want string) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); engineStatus(a, id) != want; time.Sleep(25 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%s didn't get to %s: it's %s", id, want, engineStatus(a, id))
		}
	}
}

// setStatus puts an engine in a state for a moment, as if it were starting or stopping.
func setStatus(a *App, id, status string) {
	a.engines.mu.Lock()
	if e, ok := a.engines.getLocked(id); ok {
		e.status = status
	}
	a.engines.mu.Unlock()
}

func enginePID(a *App, id string) int {
	a.engines.mu.Lock()
	defer a.engines.mu.Unlock()
	if e, ok := a.engines.getLocked(id); ok && e.cmd != nil && e.cmd.Process != nil {
		return e.cmd.Process.Pid
	}
	return 0
}

// Typing to a stopped engine starts it, unless it was stopped by hand, another engine is starting,
// running or stopping (they'd share InferSSD's device lock, and both want most of the memory), or
// its model file isn't there. A start for any other reason is as before. A start from typing that
// nothing has used stops when another model is picked.
func TestTypingStartsAStoppedEngineOnlyWhenNothingIsInItsWay(t *testing.T) {
	model := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(model, []byte("GGUF"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, _ := standInEngines(t, func(s *EngineSpec) {
		switch s.ID {
		case "fake":
			s.ModelPaths = []string{model}
		case "gone":
			s.ModelPaths = []string{filepath.Join(filepath.Dir(model), "missing.gguf")}
		}
	}, "fake", "Fake Flash", "other", "Other Engine", "gone", "Gone Engine")

	if why := a.engines.TypingStartBlocked("fake"); why != "" {
		t.Fatalf("a stopped engine with its model there: %q", why)
	}
	if why := a.engines.TypingStartBlocked("other"); why != "" {
		t.Fatalf("an engine with no model file named: %q", why)
	}
	if why := a.engines.TypingStartBlocked("gone"); why != "its model file isn't there" {
		t.Fatalf("an engine whose model file is missing: %q", why)
	}
	if why := a.engines.TypingStartBlocked("nope"); why == "" {
		t.Fatal("an engine engines.json doesn't have")
	}
	for _, s := range []string{"starting", "stopping", "ready"} {
		setStatus(a, "other", s)
		if why := a.engines.TypingStartBlocked("fake"); why != "Other Engine is "+s {
			t.Fatalf("while another engine is %s: %q", s, why)
		}
		setStatus(a, "other", "stopped")
	}

	h := a.routes()
	post := func(path string) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", path, nil)
		req.Host = "127.0.0.1:7470"
		req.Header.Set("X-Chimera", "1")
		h.ServeHTTP(w, req)
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return out
	}
	typing := func(id string) map[string]any { return post("/api/engines/" + id + "/start?when=typing") }

	// Typing to the stopped one starts it, and the state says it started from typing.
	if out := typing("fake"); out["ok"] != true || out["started"] != true {
		t.Fatalf("typing to a stopped engine: %v", out)
	}
	waitEngine(t, a, "fake", "ready")
	if v := engineView(t, a, "fake"); !v.Typed || v.HandStop {
		t.Fatalf("started from typing: %+v", v)
	}

	// While it runs, typing to it again or to another engine starts nothing.
	if out := typing("fake"); out["started"] != false || out["why"] != "it's ready" {
		t.Fatalf("typing to the running engine: %v", out)
	}
	if out := typing("other"); out["started"] != false || out["why"] != "Fake Flash is ready" {
		t.Fatalf("typing to another engine while one runs: %v", out)
	}
	time.Sleep(200 * time.Millisecond)
	if s := engineStatus(a, "other"); s != "stopped" {
		t.Fatalf("the other engine was started beside the running one: %s", s)
	}
	if out := typing("gone"); out["started"] != false || out["why"] != "its model file isn't there" {
		t.Fatalf("typing to an engine whose model is missing: %v", out)
	}

	// Another model picked: the start from typing that nothing used stops (not by hand).
	if out := post("/api/engines/fake/stop?when=unpicked"); out["stopped"] != true {
		t.Fatalf("unpicked: %v", out)
	}
	waitEngine(t, a, "fake", "stopped")
	if v := engineView(t, a, "fake"); v.Typed || v.HandStop {
		t.Fatalf("after unpicking: %+v", v)
	}

	// Once nothing runs, typing to the other starts it; a reply that uses it makes it no
	// longer a start from typing, so picking another model leaves it running.
	if out := typing("other"); out["started"] != true {
		t.Fatalf("typing to an engine once the other stopped: %v", out)
	}
	waitEngine(t, a, "other", "ready")
	if f := a.engines.Run(context.Background(), "other", []ChatMessage{{Role: "user", Content: "hi"}}, "off", func(genEvent) {}); f.Type != "done" {
		t.Fatalf("the reply: %+v", f)
	}
	if out := post("/api/engines/other/stop?when=unpicked"); out["stopped"] != false {
		t.Fatalf("an engine a reply used was stopped as unpicked: %v", out)
	}
	if s := engineStatus(a, "other"); s != "ready" || engineView(t, a, "other").Typed {
		t.Fatalf("after its reply: %s %+v", s, engineView(t, a, "other"))
	}

	// A start for another reason is as before: the Start button starts an engine beside a running one.
	post("/api/engines/fake/start")
	waitEngine(t, a, "fake", "ready")

	// A Stop button: typing doesn't start it again until a message goes to it or Start is pressed.
	post("/api/engines/fake/stop")
	post("/api/engines/other/stop")
	waitEngine(t, a, "fake", "stopped")
	waitEngine(t, a, "other", "stopped")
	if v := engineView(t, a, "fake"); !v.HandStop {
		t.Fatalf("a stop by hand isn't shown: %+v", v)
	}
	if out := typing("fake"); out["started"] != false || out["why"] != "it was stopped by hand" {
		t.Fatalf("typing after a stop by hand: %v", out)
	}
	post("/api/engines/fake/start")
	waitEngine(t, a, "fake", "ready")
	if v := engineView(t, a, "fake"); v.HandStop || v.Typed {
		t.Fatalf("started with its button: %+v", v)
	}
	a.engines.Stop("fake") // as the idle stop does: typing starts it again
	waitEngine(t, a, "fake", "stopped")
	if out := typing("fake"); out["started"] != true {
		t.Fatalf("typing after an idle stop: %v", out)
	}
	waitEngine(t, a, "fake", "ready")

	// A message to it after a stop by hand clears it too.
	post("/api/engines/fake/stop")
	waitEngine(t, a, "fake", "stopped")
	if f := a.engines.Run(context.Background(), "fake", []ChatMessage{{Role: "user", Content: "hi"}}, "off", func(genEvent) {}); f.Type != "done" {
		t.Fatalf("the reply: %+v", f)
	}
	if v := engineView(t, a, "fake"); v.HandStop {
		t.Fatalf("a message went to it: %+v", v)
	}
}

// When typing starts an engine and the message then goes to another one, the first gives way:
// the engines share InferSSD's device lock, so the second couldn't start beside it. One a reply
// has used stays as it was.
func TestATypedStartGivesWayToAMessageForAnotherEngine(t *testing.T) {
	a, _ := standInEngines(t, nil, "fake", "Fake Flash", "other", "Other Engine")
	if ok, why := a.engines.TypingStart("fake"); !ok {
		t.Fatal(why)
	}
	if ok, why := a.engines.TypingStart("other"); ok || why != "Fake Flash is starting" {
		t.Fatalf("a second start from typing while one is under way: %v %q", ok, why)
	}
	waitEngine(t, a, "fake", "ready")
	var statuses []string
	var mu sync.Mutex
	msgs := []ChatMessage{{Role: "user", Content: "hi"}}
	f := a.engines.Run(context.Background(), "other", msgs, "off", func(e genEvent) {
		if e.Type == "status" {
			mu.Lock()
			statuses = append(statuses, e.Reason)
			mu.Unlock()
		}
	})
	if f.Type != "done" {
		t.Fatalf("the reply: %+v", f)
	}
	if s := engineStatus(a, "fake"); s != "stopped" {
		t.Fatalf("the engine typing started is %s", s)
	}
	if v := engineView(t, a, "fake"); v.Typed || v.HandStop {
		t.Fatalf("after giving way: %+v", v)
	}
	if !strings.Contains(strings.Join(statuses, " | "), "Stopping Fake Flash, which started as you typed, so Other Engine can start…") {
		t.Fatalf("statuses: %v", statuses)
	}

	// Called off while it's still starting: it ends stopped, not in error.
	a.engines.Stop("other")
	waitEngine(t, a, "other", "stopped")
	if ok, why := a.engines.TypingStart("fake"); !ok {
		t.Fatal(why)
	}
	if !a.engines.StopTyped("fake") {
		t.Fatal("a start from typing under way wasn't called off")
	}
	if s := engineStatus(a, "fake"); s != "stopped" {
		t.Fatalf("called off: %s (%s)", s, engineView(t, a, "fake").Error)
	}

	// One a reply used doesn't give way.
	if f := a.engines.Run(context.Background(), "fake", msgs, "off", func(genEvent) {}); f.Type != "done" {
		t.Fatalf("%+v", f)
	}
	if f := a.engines.Run(context.Background(), "other", msgs, "off", func(genEvent) {}); f.Type != "done" {
		t.Fatalf("%+v", f)
	}
	if s := engineStatus(a, "fake"); s != "ready" {
		t.Fatalf("an engine a reply used was stopped for another: %s", s)
	}
}

// The Context slider moved while a start from typing was under way: the reply restarts the
// server with the new window instead of planning for one it doesn't have.
func TestAWindowChangedWhileATypedStartIsUnderWayIsUsed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in waits through /bin/sh")
	}
	a, logPath := standInEngines(t, func(s *EngineSpec) {
		s.Command = append([]string{"/bin/sh", "-c", `sleep 2; exec "$0" "$@"`}, append(s.Command, "{context}")...)
	}, "fake", "Fake Flash")
	if ok, why := a.engines.TypingStart("fake"); !ok {
		t.Fatal(why)
	}
	if _, err := a.engines.SetContext("fake", 65536); err != nil {
		t.Fatal(err)
	}
	var statuses []string
	var mu sync.Mutex
	f := a.engines.Run(context.Background(), "fake", []ChatMessage{{Role: "user", Content: "hi"}}, "off", func(e genEvent) {
		if e.Type == "status" {
			mu.Lock()
			statuses = append(statuses, e.Reason)
			mu.Unlock()
		}
	})
	if f.Type != "done" {
		t.Fatalf("the reply: %+v", f)
	}
	if got := lastRequest(t, logPath)["_context"]; got != "65536" {
		t.Fatalf("the reply went to a server started with a window of %v", got)
	}
	all := strings.Join(statuses, " | ")
	if !strings.Contains(all, "Waiting for Fake Flash to start… (") || !strings.Contains(all, "Restarting Fake Flash with a 64K-token window (it had 32K)") {
		t.Fatalf("statuses: %v", statuses)
	}
}

// An engine typing started gives way to a message's pictures: they're described with its memory
// free, as before it started, and it starts again for the reply.
func TestPicturesAreDescribedBeforeAnEngineTypingStarted(t *testing.T) {
	a, _, e, up := prepApp(t)
	defer func(f, g func() (int64, bool)) { freeBesideEngineNow, freeMemoryNow = f, g }(freeBesideEngineNow, freeMemoryNow)
	freeBesideEngineNow = func() (int64, bool) { return 3 << 30, true } // beside it: no room
	freeMemoryNow = func() (int64, bool) { return 64 << 30, true }

	if ok, why := a.engines.TypingStart("fake"); !ok {
		t.Fatal(why)
	}
	waitEngine(t, a, "fake", "ready")
	pid := enginePID(a, "fake")
	asked, _ := e.counts()
	gen, err := a.gens.Start(chatReq{Message: "what is this logo?", Model: "engine:fake", Thinking: "off", Turntables: new(bool), WebGLB: new(bool),
		Attachments: []chatAttachment{up("logo.png", pngOf(t, flat(40, 40, color.NRGBA{255, 106, 0, 255})))}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	if n, _ := e.counts(); n != asked+1 {
		t.Fatalf("the picture was looked at %d times", n-asked)
	}
	sess, _ := a.sessions.Get(gen.sessionID)
	if r := sess.Messages[len(sess.Messages)-1]; r.Role != "assistant" || r.Status != "" || r.Content == "" || strings.Contains(r.Note, "not described") {
		t.Fatalf("the reply: %q %q %q", r.Status, r.Content, r.Note)
	}
	if m := sess.Messages[len(sess.Messages)-2]; !strings.Contains(m.FilesNote, "an orange stock picker") {
		t.Fatalf("the files' note: %s", m.FilesNote)
	}
	if p := enginePID(a, "fake"); p == 0 || p == pid || a.engines.TypedUnused("fake") {
		t.Fatalf("the engine wasn't stopped for the pictures and started again: pid %d, then %d", pid, p)
	}

	// A message with only a text file leaves an engine typing started as it is.
	a.engines.Stop("fake")
	waitEngine(t, a, "fake", "stopped")
	if ok, why := a.engines.TypingStart("fake"); !ok {
		t.Fatal(why)
	}
	waitEngine(t, a, "fake", "ready")
	pid = enginePID(a, "fake")
	gen, err = a.gens.Start(chatReq{Message: "read this", Model: "engine:fake", Thinking: "off",
		Attachments: []chatAttachment{up("notes.txt", []byte("hello"))}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	if p := enginePID(a, "fake"); p != pid {
		t.Fatalf("stopped for a text file: pid %d, then %d", pid, p)
	}
}

// An engine typing started made room when it started; whatever loaded into Ollama before the
// message went is let go before its first reply, as a start at the send would.
func TestATypedStartMakesRoomAgainBeforeItsFirstReply(t *testing.T) {
	var mu sync.Mutex
	unloads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.1"}`))
		case "/api/tags":
			w.Write([]byte(`{"models":[{"name":"llama3:8b","model":"llama3:8b","size":4900000000,"digest":"a","details":{"parameter_size":"8B"}}]}`))
		case "/api/ps":
			w.Write([]byte(`{"models":[{"name":"llama3:8b","model":"llama3:8b","size":4900000000}]}`))
		case "/api/show":
			w.Write([]byte(`{"capabilities":["completion"],"model_info":{}}`))
		case "/api/generate":
			var req map[string]any
			json.NewDecoder(r.Body).Decode(&req)
			if req["keep_alive"] == float64(0) {
				mu.Lock()
				unloads++
				mu.Unlock()
			}
			w.Write([]byte(`{"done":true}`))
		}
	}))
	t.Cleanup(srv.Close)
	count := func() int { mu.Lock(); defer mu.Unlock(); return unloads }
	a, _ := standInEngines(t, func(s *EngineSpec) { s.FreeOllama = true }, "fake", "Fake Flash")
	a.ollama = NewOllamaMonitor(a, srv.URL)
	a.ollama.check()

	if ok, why := a.engines.TypingStart("fake"); !ok {
		t.Fatal(why)
	}
	waitEngine(t, a, "fake", "ready")
	if n := count(); n != 1 {
		t.Fatalf("the start from typing unloaded %d models", n)
	}
	msgs := []ChatMessage{{Role: "user", Content: "hi"}}
	if f := a.engines.Run(context.Background(), "fake", msgs, "off", func(genEvent) {}); f.Type != "done" {
		t.Fatalf("%+v", f)
	}
	if n := count(); n != 2 {
		t.Fatalf("before its first reply: %d unloads", n)
	}
	if f := a.engines.Run(context.Background(), "fake", msgs, "off", func(genEvent) {}); f.Type != "done" {
		t.Fatalf("%+v", f)
	}
	if n := count(); n != 2 {
		t.Fatalf("a later reply unloaded again: %d", n)
	}
}

// Every look counts only memory that isn't an engine's while any engine runs here, this chat's
// or another's, one whose command names its own model too (no model_paths); while one is still
// starting there's no room at all. With none running the usual reading holds.
func TestLooksBesideAnyRunningEngine(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "Documents"), 0o755)
	t.Setenv("HOME", home)
	a, _ := standInEngines(t, nil, "fake", "Fake Flash", "other", "Other Engine")
	e := newEyes(t)
	a.ollama = NewOllamaMonitor(a, e.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	if _, ok := a.describeModel(); !ok {
		t.Fatal("the stand-in's qwen3.8:27b should be the one to look")
	}
	defer func(f, g func() (int64, bool)) { freeBesideEngineNow, freeMemoryNow = f, g }(freeBesideEngineNow, freeMemoryNow)
	freeBesideEngineNow = func() (int64, bool) { return 1 << 30, true }
	freeMemoryNow = func() (int64, bool) { return 64 << 30, true } // what the old reading would have let in
	pic := pngOf(t, flat(40, 20, color.NRGBA{255, 106, 0, 255}))
	asked := func() int { n, _ := e.counts(); return n }

	// With no engine running, the usual reading: a look goes ahead.
	if a.engines.AnyRunning() {
		t.Fatal("nothing is running yet")
	}
	n := asked()
	a.lookAtAsset(context.Background(), pluginScope{}, kindWeapon, pic)
	a.lookAt(context.Background(), resultCheck{}, "a red chair", pic)
	if asked() != n+2 {
		t.Fatalf("with no engine running, %d of 2 looks went ahead", asked()-n)
	}
	if m, err := a.compactModel(); err != nil || m.Name != "qwen3.8:27b" {
		t.Fatalf("compact with no engine running: %v %v", m.Name, err)
	}

	// Fake Flash, which has no model_paths, running: no look loads beside it.
	if err := a.engines.Start(context.Background(), "fake", nil); err != nil {
		t.Fatal(err)
	}
	if !a.engines.AnyRunning() || len(a.engines.RunningFrom()) != 0 {
		t.Fatal("the stand-in should run with no model file of its own")
	}
	n = asked()
	if !a.lookRoom() {
		t.Fatal("beside an engine a look shouldn't wait for the GPU lane: it decides at once")
	}
	if _, ok := a.lookAtAsset(context.Background(), pluginScope{}, kindWeapon, pic); ok {
		t.Fatal("an asset look went ahead beside the engine")
	}
	a.lookAt(context.Background(), resultCheck{}, "a red chair", pic)
	if asked() != n {
		t.Fatal("the vision model was loaded beside the engine")
	}
	if _, err := a.compactModel(); err == nil || !strings.Contains(err.Error(), "no room beside the running engine") {
		t.Fatalf("compact beside the engine: %v", err)
	}

	// A picture for Other Engine (stopped) while Fake Flash runs isn't described either.
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/uploads", a.handleUpload)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/uploads?name="+url.QueryEscape("logo.png"), bytes.NewReader(pic)))
	var upl struct{ ID string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &upl) != nil {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	gen, err := a.gens.Start(chatReq{Message: "what is this?", Model: "engine:other", Thinking: "off", Turntables: new(bool), WebGLB: new(bool),
		Attachments: []chatAttachment{{Upload: upl.ID, Path: "logo.png"}}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	sess, _ := a.sessions.Get(gen.sessionID)
	if r := sess.Messages[len(sess.Messages)-1]; !strings.HasPrefix(r.Note, "Pictures not described: Fake Flash was running and there wasn't room for qwen3.8:27b beside it") {
		t.Fatalf("beside another engine: %q", r.Note)
	}
	if asked() != n {
		t.Fatal("a picture was described beside another engine without room")
	}

	// With room that really is free, looks go ahead beside it.
	freeBesideEngineNow = func() (int64, bool) { return 64 << 30, true }
	a.lookAtAsset(context.Background(), pluginScope{}, kindWeapon, pic)
	a.lookAt(context.Background(), resultCheck{}, "a red chair", pic)
	if asked() != n+2 {
		t.Fatalf("with room beside the engine, %d of 2 looks went ahead", asked()-n)
	}

	// While an engine is starting nothing loads: its cache is about to take what's free.
	a.engines.Stop("fake")
	a.engines.Stop("other")
	waitEngine(t, a, "fake", "stopped")
	waitEngine(t, a, "other", "stopped")
	setStatus(a, "other", "starting")
	if ok, why := a.roomBesideEngines(1); ok || why != "Other Engine is starting, and its cache is about to take the memory that's free" {
		t.Fatalf("while one starts: %v %q", ok, why)
	}
	if ok, _ := a.roomToLoad(1); ok {
		t.Fatal("roomToLoad should say no while an engine starts")
	}
	setStatus(a, "other", "stopped")
	if ok, why := a.roomToLoad(1); !ok {
		t.Fatalf("with nothing running: %q", why)
	}
}

// When typing starts an engine is the page's to decide (testdata/web_typing_test.js, with Node).
func TestThePageDecidesWhenTypingStartsAnEngine(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_typing_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}

// A start that fails says why: the reply that started it gets the reason, and so does the engine,
// whether a reply or typing started it (another engine holding InferSSD's device lock, say).
func TestAStartThatFailsSaysWhy(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in fails through /bin/sh")
	}
	a, _ := standInEngines(t, func(s *EngineSpec) {
		s.Command = []string{"/bin/sh", "-c", "echo 'inferssd: the device is in use by another engine'; exit 1"}
	}, "fake", "Fake Flash")
	f := a.engines.Run(context.Background(), "fake", []ChatMessage{{Role: "user", Content: "hi"}}, "off", func(genEvent) {})
	if f.Type != "error" || !strings.Contains(f.Error, "Fake Flash didn't start: inferssd: the device is in use by another engine") {
		t.Fatalf("the reply: %+v", f)
	}
	if v := engineView(t, a, "fake"); v.Status != "error" || !strings.Contains(v.Error, "the device is in use by another engine") {
		t.Fatalf("the engine: %+v", v)
	}
	a.engines.mu.Lock()
	e, _ := a.engines.getLocked("fake")
	e.status, e.err = "stopped", ""
	a.engines.mu.Unlock()
	if ok, why := a.engines.TypingStart("fake"); !ok {
		t.Fatal(why)
	}
	waitEngine(t, a, "fake", "error")
	if v := engineView(t, a, "fake"); !strings.Contains(v.Error, "the device is in use by another engine") || v.Typed {
		t.Fatalf("a start from typing that failed: %+v", v)
	}
}

// A start called off (a Stop, a stop by hand, a start from typing giving way) ends stopped, not in
// error, and the stop returns only once it has: no second start can claim the engine meanwhile.
func TestAStartCalledOffEndsStoppedAndNothingClaimsItMeanwhile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in waits through /bin/sh")
	}
	a, _ := standInEngines(t, func(s *EngineSpec) {
		s.Command = append([]string{"/bin/sh", "-c", `sleep 2; exec "$0" "$@"`}, s.Command...)
	}, "fake", "Fake Flash")
	for _, stop := range []struct {
		name string
		fn   func()
	}{
		{"Stop", func() { a.engines.Stop("fake") }},
		{"StopByHand", func() { a.engines.StopByHand("fake") }},
		{"StopTyped", func() {
			if !a.engines.StopTyped("fake") {
				t.Error("StopTyped didn't stop it")
			}
		}},
	} {
		if ok, why := a.engines.TypingStart("fake"); !ok {
			t.Fatalf("%s: %s", stop.name, why)
		}
		time.Sleep(300 * time.Millisecond) // its server is waiting to start
		stop.fn()
		v := engineView(t, a, "fake")
		if v.Status != "stopped" || v.Error != "" || v.Typed || enginePID(a, "fake") != 0 {
			t.Fatalf("%s during a start from typing: %+v, pid %d", stop.name, v, enginePID(a, "fake"))
		}
		a.engines.mu.Lock()
		e, _ := a.engines.getLocked("fake")
		left := e.starting != nil
		e.handStop = false
		a.engines.mu.Unlock()
		if left {
			t.Fatalf("%s returned while the start was still under way", stop.name)
		}
	}

	// While a start called off is still ending, typing doesn't claim the engine, and Start waits
	// for it before it does.
	a.engines.mu.Lock()
	e, _ := a.engines.getLocked("fake")
	ch := make(chan struct{})
	e.starting, e.callingOff = ch, true
	a.engines.mu.Unlock()
	if ok, why := a.engines.TypingStart("fake"); ok || why != "it's stopping" {
		t.Fatalf("typing while a start called off ends: %v %q", ok, why)
	}
	done := make(chan error, 1)
	go func() { done <- a.engines.Start(context.Background(), "fake", nil) }()
	time.Sleep(400 * time.Millisecond)
	if s := engineStatus(a, "fake"); s != "stopped" {
		t.Fatalf("Start claimed the engine while a start called off was still ending: %s", s)
	}
	a.engines.mu.Lock()
	e.starting, e.callingOff = nil, false
	a.engines.mu.Unlock()
	close(ch)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if s := engineStatus(a, "fake"); s != "ready" {
		t.Fatalf("after it ended: %s", s)
	}
}

// Typing starts no engine while a message's files are being readied (the vision model or Blender
// would load beside it), nor while a model here is writing a reply.
func TestTypingWaitsWhileFilesAreReadiedOrAModelHereWorks(t *testing.T) {
	a, _ := standInEngines(t, nil, "fake", "Fake Flash")
	release := a.engines.HoldTypingStarts()
	if ok, why := a.engines.TypingStart("fake"); ok || why != "a message's files are being looked at first" {
		t.Fatalf("while files are readied: %v %q", ok, why)
	}
	release()
	release() // twice is fine
	gen := &generation{id: "x", status: "running", meta: genEvent{Type: "assigned", Local: true, Model: "qwen3.8:27b"}}
	a.gens.mu.Lock()
	a.gens.gens[gen.id] = gen
	a.gens.mu.Unlock()
	if ok, why := a.engines.TypingStart("fake"); ok || why != "a reply is being written here" {
		t.Fatalf("while a reply is written here: %v %q", ok, why)
	}
	gen.meta = genEvent{} // not yet sent anywhere: it may still load a model here
	if ok, why := a.engines.TypingStart("fake"); ok || why != "a reply is being written here" {
		t.Fatalf("while a reply is on its way: %v %q", ok, why)
	}
	gen.meta = genEvent{Type: "assigned", Device: "fx4", Model: "qwen3.5:9b"} // on another computer
	if ok, why := a.engines.TypingStart("fake"); !ok {
		t.Fatalf("a reply written on another computer held it back: %q", why)
	}
	a.engines.Stop("fake")
	a.gens.mu.Lock()
	delete(a.gens.gens, gen.id)
	a.gens.mu.Unlock()
	if ok, why := a.engines.TypingStart("fake"); !ok {
		t.Fatalf("with nothing in the way: %q", why)
	}
	waitEngine(t, a, "fake", "ready")
}

// A message that another engine has to answer waits while one that typing started is still
// stopping (it was unpicked just before): they share InferSSD's device lock.
func TestAMessageWaitsForAnEngineStillStopping(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in stops slowly through /bin/sh")
	}
	a, _ := standInEngines(t, func(s *EngineSpec) {
		if s.ID == "fake" { // takes 2 s to stop, as InferSSD takes a while to let its device lock go
			s.Command = append([]string{"/bin/sh", "-c", slowStop}, s.Command...)
		}
	}, "fake", "Fake Flash", "other", "Other Engine")
	if ok, why := a.engines.TypingStart("fake"); !ok {
		t.Fatal(why)
	}
	waitEngine(t, a, "fake", "ready")
	go a.engines.StopTyped("fake") // another model picked
	for end := time.Now().Add(5 * time.Second); engineStatus(a, "fake") != "stopping"; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it never got to stopping")
		}
	}
	var statuses []string
	var mu sync.Mutex
	f := a.engines.Run(context.Background(), "other", []ChatMessage{{Role: "user", Content: "hi"}}, "off", func(e genEvent) {
		if e.Type == "status" {
			mu.Lock()
			statuses = append(statuses, e.Reason)
			mu.Unlock()
		}
	})
	if f.Type != "done" {
		t.Fatalf("the reply: %+v", f)
	}
	if !strings.Contains(strings.Join(statuses, " | "), "Waiting for Fake Flash to stop, so Other Engine can start…") {
		t.Fatalf("statuses: %v", statuses)
	}
	if s := engineStatus(a, "fake"); s != "stopped" {
		t.Fatalf("the engine typing started is %s", s)
	}
}

// Pictures already looked at, or SVGs (which the vision model isn't given), need no memory: an
// engine typing started stays up for them. Compact and a message to another model make it give way.
func TestATypedEngineGivesWayOnlyWhenTheMemoryIsWanted(t *testing.T) {
	a, _, e, up := prepApp(t)
	defer func(f, g func() (int64, bool)) { freeBesideEngineNow, freeMemoryNow = f, g }(freeBesideEngineNow, freeMemoryNow)
	freeBesideEngineNow = func() (int64, bool) { return 3 << 30, true }
	freeMemoryNow = func() (int64, bool) { return 64 << 30, true }
	logo := pngOf(t, flat(40, 40, color.NRGBA{255, 106, 0, 255}))
	send := func(atts ...chatAttachment) {
		t.Helper()
		gen, err := a.gens.Start(chatReq{Message: "what is this?", Model: "engine:fake", Thinking: "off", Turntables: new(bool), WebGLB: new(bool), Attachments: atts})
		if err != nil {
			t.Fatal(err)
		}
		waitSaved(t, a, gen)
	}
	typed := func() int {
		t.Helper()
		a.engines.Stop("fake")
		if ok, why := a.engines.TypingStart("fake"); !ok {
			t.Fatal(why)
		}
		waitEngine(t, a, "fake", "ready")
		return enginePID(a, "fake")
	}

	// A picture never looked at: it gives way (TestPicturesAreDescribedBeforeAnEngineTypingStarted).
	pid := typed()
	send(up("logo.png", logo))
	if enginePID(a, "fake") == pid {
		t.Fatal("it didn't give way for a picture to describe")
	}
	// The same picture again: remembered, so nothing loads and it stays up.
	asked, _ := e.counts()
	pid = typed()
	send(up("again/logo.png", logo))
	if n, _ := e.counts(); n != asked || enginePID(a, "fake") != pid {
		t.Fatalf("a remembered picture: looked at %d more times, pid %d then %d", n-asked, pid, enginePID(a, "fake"))
	}
	// An SVG: not looked at, so it stays up.
	pid = typed()
	send(up("logo.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10" fill="#f60"/></svg>`)))
	if enginePID(a, "fake") != pid {
		t.Fatal("it gave way for an SVG")
	}
	if sess := lastSession(t, a); strings.Contains(sess.Messages[len(sess.Messages)-1].Note, "not described") {
		t.Fatalf("an SVG beside the engine: %q", sess.Messages[len(sess.Messages)-1].Note)
	}

	// Compact: no room beside it, so it gives way and the summary's model is picked.
	typed()
	if m, err := a.compactModelNow(context.Background()); err != nil || m.Name != "qwen3.8:27b" {
		t.Fatalf("compact beside an engine typing started: %v %v", m.Name, err)
	}
	if s := engineStatus(a, "fake"); s != "stopped" {
		t.Fatalf("after compact: %s", s)
	}
	// One a reply has used doesn't give way to Compact.
	if f := a.engines.Run(context.Background(), "fake", []ChatMessage{{Role: "user", Content: "hi"}}, "off", func(genEvent) {}); f.Type != "done" {
		t.Fatalf("%+v", f)
	}
	if _, err := a.compactModelNow(context.Background()); err == nil || engineStatus(a, "fake") != "ready" {
		t.Fatalf("compact beside an engine in use: %v, %s", err, engineStatus(a, "fake"))
	}

	// A message for another model: it gives way.
	typed()
	gen, err := a.gens.Start(chatReq{Message: "hi", Model: "qwen3.8:27b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(30 * time.Second); engineStatus(a, "fake") != "stopped"; time.Sleep(25 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("a message to another model left it %s", engineStatus(a, "fake"))
		}
	}
	_ = a.gens.Cancel(gen.id)
}

// Quitting calls off a start under way: no server comes up after Chimera has stopped its engines.
func TestQuittingCallsOffAStartUnderWay(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in waits through /bin/sh")
	}
	a, _ := standInEngines(t, func(s *EngineSpec) {
		s.Command = append([]string{"/bin/sh", "-c", `sleep 1; exec "$0" "$@"`}, s.Command...)
	}, "fake", "Fake Flash")
	if ok, why := a.engines.TypingStart("fake"); !ok {
		t.Fatal(why)
	}
	time.Sleep(200 * time.Millisecond)
	a.engines.StopAll()
	spec, _ := a.engines.Spec("fake")
	time.Sleep(2 * time.Second) // past when its server would have answered
	if s := engineStatus(a, "fake"); s != "stopped" || portBusy(spec.Port) || enginePID(a, "fake") != 0 {
		t.Fatalf("after quitting: %s, port answering %v", s, portBusy(spec.Port))
	}
}

// slowStop runs a stand-in that takes 2 s to stop, as InferSSD takes a while to let its device
// lock go; in the foreground, so the stand-in ends with it.
const slowStop = `trap 'sleep 2; exit 0' INT; "$0" "$@"`

func lastSession(t *testing.T, a *App) *Session {
	t.Helper()
	list := a.sessions.List()
	if len(list) == 0 {
		t.Fatal("no chats")
	}
	newest := list[0]
	for _, x := range list {
		if x.Updated.After(newest.Updated) {
			newest = x
		}
	}
	sess, err := a.sessions.Get(newest.ID)
	if err != nil {
		t.Fatal(err)
	}
	return sess
}

// A reply stopped while it waited on a start typing began calls the start off, as stopping a
// reply did for a start it had made itself.
func TestStoppingAReplyCallsOffTheTypedStartItWaitedFor(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in waits through /bin/sh")
	}
	a, _ := standInEngines(t, func(s *EngineSpec) {
		s.Command = append([]string{"/bin/sh", "-c", `sleep 2; exec "$0" "$@"`}, s.Command...)
	}, "fake", "Fake Flash")
	if ok, why := a.engines.TypingStart("fake"); !ok {
		t.Fatal(why)
	}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(400*time.Millisecond, cancel)
	if f := a.engines.Run(ctx, "fake", []ChatMessage{{Role: "user", Content: "hi"}}, "off", func(genEvent) {}); f.Type != "cancelled" {
		t.Fatalf("the reply: %+v", f)
	}
	waitEngine(t, a, "fake", "stopped")
	time.Sleep(2500 * time.Millisecond) // past when it would have come up
	if s := engineStatus(a, "fake"); s != "stopped" {
		t.Fatalf("the start went on after its reply was stopped: %s", s)
	}
}

// The Start buttons make way as a message does: an engine typing started gives way, and one
// still stopping is waited for, so the start doesn't run into InferSSD's device lock.
func TestTheStartButtonMakesWay(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in stops slowly through /bin/sh")
	}
	a, _ := standInEngines(t, func(s *EngineSpec) {
		if s.ID == "fake" {
			s.Command = append([]string{"/bin/sh", "-c", slowStop}, s.Command...)
		}
	}, "fake", "Fake Flash", "other", "Other Engine")
	h := a.routes()
	post := func(path string) {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", path, nil)
		req.Host = "127.0.0.1:7470"
		req.Header.Set("X-Chimera", "1")
		h.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	if ok, why := a.engines.TypingStart("fake"); !ok {
		t.Fatal(why)
	}
	waitEngine(t, a, "fake", "ready")
	post("/api/engines/other/start")
	waitEngine(t, a, "other", "ready")
	if s := engineStatus(a, "fake"); s != "stopped" {
		t.Fatalf("the engine typing started is %s beside the one started by hand", s)
	}
}

// Give-ways (pictures, Compact, a message to another model) wait for an engine still stopping,
// one unpicked just before, instead of measuring memory beside it.
func TestGiveWaysWaitForAnEngineStillStopping(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in stops slowly through /bin/sh")
	}
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "Documents"), 0o755)
	t.Setenv("HOME", home)
	a, _ := standInEngines(t, func(s *EngineSpec) {
		s.Command = append([]string{"/bin/sh", "-c", slowStop}, s.Command...)
	}, "fake", "Fake Flash")
	e := newEyes(t)
	a.ollama = NewOllamaMonitor(a, e.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	defer func(f, g func() (int64, bool)) { freeBesideEngineNow, freeMemoryNow = f, g }(freeBesideEngineNow, freeMemoryNow)
	freeBesideEngineNow = func() (int64, bool) { return 3 << 30, true }
	freeMemoryNow = func() (int64, bool) { return 64 << 30, true }

	if ok, why := a.engines.TypingStart("fake"); !ok {
		t.Fatal(why)
	}
	waitEngine(t, a, "fake", "ready")
	go a.engines.StopTyped("fake") // another model picked
	for end := time.Now().Add(5 * time.Second); engineStatus(a, "fake") != "stopping"; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it never got to stopping")
		}
	}
	if m, err := a.compactModelNow(context.Background()); err != nil || m.Name != "qwen3.8:27b" {
		t.Fatalf("compact while it stops: %v %v", m.Name, err)
	}
	if s := engineStatus(a, "fake"); s != "stopped" {
		t.Fatalf("compact didn't wait for it to stop: %s", s)
	}
	var said []string
	a.engines.StopAllTyped(context.Background(), func(s string) { said = append(said, s) }, true)
	if len(said) != 0 {
		t.Fatalf("nothing to stop or wait for, but: %v", said)
	}
}

// A weapon or vehicle the vision model didn't look at (no room beside a running engine) says so
// in its warning: its grip wasn't found and its angle wasn't checked.
func TestAnAssetNotLookedAtSaysSo(t *testing.T) {
	glb, _, err := cardGLB("x", mustCut(t), 2)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeComputers{png: propPicture(t), glb: glb}
	run := &assetRun{
		run:    f.run,
		makers: []assetMaker{{Name: "Studio", Image: "pic", Draw: "pic", Mesh: "mesh", Rig: "rig"}},
		pose:   f.png,
		look:   func(ctx context.Context, kind string, cut []byte) (assetSeen, bool) { return assetSeen{}, false },
		finish: func(ctx context.Context, mesh, photo []byte, job finishJob, line func(string)) ([]byte, finishFacts, error) {
			return mesh, finishFacts{Size: [3]float64{1, 1, job.Size}, Triangles: 100, Outline: 0.9}, nil
		},
	}
	jobs := run.Make(context.Background(), []assetAsk{
		{Name: "rifle", Kind: kindWeapon, Look: "a rifle", Size: 0.9},
		{Name: "car", Kind: kindVehicle, Look: "a car", Size: 4},
		{Name: "crate", Kind: kindObject, Look: "a crate", Size: 1},
	})
	for _, j := range jobs {
		if j.err != nil || !j.done {
			t.Fatalf("%s: %v", j.made.Name, j.err)
		}
	}
	if w := jobs[0].made.Warning; !strings.Contains(w, "didn't look at it") || !strings.Contains(w, "centred on the origin, not held at its grip") {
		t.Fatalf("the rifle: %q", w)
	}
	if w := jobs[1].made.Warning; !strings.Contains(w, "wasn't checked to be drawn side on") {
		t.Fatalf("the car: %q", w)
	}
	if w := jobs[2].made.Warning; w != "" {
		t.Fatalf("an object isn't looked at anyway: %q", w)
	}
}

// Stop works while a message waits for an engine typing started to give way: the reply ends
// cancelled and the model it was for is never asked. A message pinned to another computer
// doesn't wait for an engine stopping here at all.
func TestStopWorksWhileAMessageWaitsForAGiveWay(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in stops slowly through /bin/sh")
	}
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "Documents"), 0o755)
	t.Setenv("HOME", home)
	a, _ := standInEngines(t, func(s *EngineSpec) {
		s.Command = append([]string{"/bin/sh", "-c", slowStop}, s.Command...)
	}, "fake", "Fake Flash")
	e := newEyes(t)
	a.ollama = NewOllamaMonitor(a, e.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()

	if ok, why := a.engines.TypingStart("fake"); !ok {
		t.Fatal(why)
	}
	waitEngine(t, a, "fake", "ready")
	asked, _ := e.counts()
	gen, err := a.gens.Start(chatReq{Message: "hi", Model: "qwen3.8:27b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); engineStatus(a, "fake") != "stopping"; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the engine typing started never got to stopping")
		}
	}
	if err := a.gens.Cancel(gen.id); err != nil {
		t.Fatal(err)
	}
	if f := waitFinal(t, gen); f.Type != "cancelled" {
		t.Fatalf("stopped while an engine gave way, the reply ended %+v", f)
	}
	if n, _ := e.counts(); n != asked {
		t.Fatalf("the model was asked %d times after Stop", n-asked)
	}

	// Pinned to another computer: an engine stopping here isn't waited for.
	a.engines.Stop("fake")
	if err := a.engines.Start(context.Background(), "fake", nil); err != nil {
		t.Fatal(err)
	}
	go a.engines.StopByHand("fake")
	for end := time.Now().Add(5 * time.Second); engineStatus(a, "fake") != "stopping"; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it never got to stopping")
		}
	}
	t0 := time.Now()
	gen, err = a.gens.Start(chatReq{Message: "hi", Model: "qwen3.5:9b", Target: "fx4-device"})
	if err != nil {
		t.Fatal(err)
	}
	waitFinal(t, gen)
	if took := time.Since(t0); took > 1500*time.Millisecond {
		t.Fatalf("a message for another computer waited %s for an engine stopping here", took)
	}
}

// An engine typing started that turns out to be a server already running (started outside
// Chimera, overnight.sh's say) isn't a start from typing: Chimera can't stop it, so it can't give
// way, and it still counts as running for the looks.
func TestAnAdoptedServerDoesntGiveWay(t *testing.T) {
	a, _ := standInEngines(t, nil, "fake", "Fake Flash")
	spec, _ := a.engines.Spec("fake")
	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(spec.Port))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"status":"ok"}`)) })}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	if ok, why := a.engines.TypingStart("fake"); !ok {
		t.Fatal(why)
	}
	waitEngine(t, a, "fake", "ready")
	if v := engineView(t, a, "fake"); !v.External || v.Typed {
		t.Fatalf("an adopted server: %+v", v)
	}
	a.engines.StopAllTyped(context.Background(), nil, true)
	if !a.engines.AnyRunning() {
		t.Fatal("the adopted server was forgotten by a give-way and no longer counts as running")
	}
}

// The Start button on an engine whose start from typing is under way makes it a start on purpose:
// it no longer gives way to the next message elsewhere. A reply pinned to another computer doesn't
// hold typing starts off here.
func TestAStartOnPurposeAndAReplyElsewhere(t *testing.T) {
	a, _ := standInEngines(t, nil, "fake", "Fake Flash")
	if ok, why := a.engines.TypingStart("fake"); !ok {
		t.Fatal(why)
	}
	h := a.routes()
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/engines/fake/start", nil)
	req.Host = "127.0.0.1:7470"
	req.Header.Set("X-Chimera", "1")
	h.ServeHTTP(w, req)
	waitEngine(t, a, "fake", "ready")
	for end := time.Now().Add(5 * time.Second); engineView(t, a, "fake").Typed; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("still marked as a start from typing after its Start button")
		}
	}
	a.engines.StopAllTyped(context.Background(), nil, true)
	if s := engineStatus(a, "fake"); s != "ready" {
		t.Fatalf("an engine started on purpose gave way: %s", s)
	}

	// Engines of their own: the button's start above may still be waiting to see that it's ready.
	a, _ = standInEngines(t, nil, "fake", "Fake Flash")
	gen := &generation{id: "far", status: "running", elsewhere: true}
	a.gens.mu.Lock()
	a.gens.gens[gen.id] = gen
	a.gens.mu.Unlock()
	if ok, why := a.engines.TypingStart("fake"); !ok {
		t.Fatalf("a reply waiting for another computer held typing off: %q", why)
	}
	a.gens.mu.Lock()
	delete(a.gens.gens, gen.id)
	a.gens.mu.Unlock()
}

// The shelf keeps what was said about an asset when it was made, and says it again when reused.
func TestTheShelfKeepsAnAssetsWarning(t *testing.T) {
	s := newShelf(t.TempDir())
	glb, _, err := cardGLB("x", mustCut(t), 2)
	if err != nil {
		t.Fatal(err)
	}
	w := "the vision model didn't look at it (no room beside a running engine, or no answer), so it's assumed to point right in its picture and is centred on the origin, not held at its grip."
	it, err := s.Add(assetMade{assetAsk: assetAsk{Name: "rifle", Kind: kindWeapon, Look: "a rifle", Size: 0.9}, Data: glb, MIME: "model/gltf-binary", Warning: w})
	if err != nil {
		t.Fatal(err)
	}
	got, ok := s.Get(it.ID)
	if !ok || got.Warning != w {
		t.Fatalf("the shelf's copy: %+v", got)
	}
	a, _ := standInEngines(t, nil, "fake", "Fake Flash")
	a.shelf = s
	ea := &engineAssets{g: a.gens}
	root, _ := filepath.EvalSymlinks(t.TempDir()) // macOS's temporary folder is behind a link
	m, err := ea.fromShelf(assetAsk{Name: "rifle", Kind: kindWeapon, Look: "a rifle", Size: 0.9}, got, root)
	if err != nil || m.Warning != w {
		t.Fatalf("reused for an engine: %q (%v)", m.Warning, err)
	}
}

// Stop is the later word: a Start button pressed while the engine was starting already waits for that start to
// end, and doesn't start it again when Stop was pressed before it looks.
func TestAStopByHandOutlastsAStartThatWaits(t *testing.T) {
	a, _ := standInEngines(t, nil, "fake", "Fake Flash")
	m, under := a.engines, make(chan struct{})
	m.mu.Lock()
	e, _ := m.getLocked("fake")
	e.status, e.starting, e.claimedAt = "starting", under, time.Now() // a start from typing, under way
	m.mu.Unlock()
	over := make(chan error, 1)
	go func() { over <- m.StartByHand(context.Background(), "fake") }()
	for end, pressed := time.Now().Add(10*time.Second), false; !pressed; time.Sleep(5 * time.Millisecond) {
		m.mu.Lock()
		pressed = !e.hereAt.IsZero()
		m.mu.Unlock()
		if time.Now().After(end) {
			t.Fatal("the Start button did nothing")
		}
	}
	m.mu.Lock()
	e.status, e.starting, e.handStop = "stopped", nil, true // ready, then stopped by hand
	close(under)
	m.mu.Unlock()
	select {
	case err := <-over:
		if !errors.Is(err, errStoppedByHand) || engineStatus(a, "fake") != "stopped" {
			t.Fatalf("the engine is %s after Stop, the waiting start said %v", engineStatus(a, "fake"), err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the start still waits")
	}
	if err := m.StartByHand(context.Background(), "fake"); err != nil || engineStatus(a, "fake") != "ready" {
		t.Fatalf("Start pressed after that: %s, %v", engineStatus(a, "fake"), err)
	}
}
