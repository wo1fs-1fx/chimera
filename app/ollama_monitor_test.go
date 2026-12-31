package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// runCheckOllama is an Ollama that answers every call but, while broken, can't
// start a model: a half-finished install with its llama-server missing.
type runCheckOllama struct {
	mu        sync.Mutex
	broken    bool
	gone      bool // the model vanished: /api/generate says 404
	loaded    bool // a model sits in /api/ps
	generated []string
	srv       *httptest.Server
}

func newRunCheckOllama(t *testing.T) *runCheckOllama {
	t.Helper()
	o := &runCheckOllama{broken: true}
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		o.mu.Lock()
		defer o.mu.Unlock()
		switch r.URL.Path {
		case "/api/version":
			_ = json.NewEncoder(w).Encode(map[string]string{"version": "0.40.19"})
		case "/api/tags":
			tag := func(name string, size int64) map[string]any {
				return map[string]any{"name": name, "model": name, "digest": name, "size": size,
					"details": map[string]string{"parameter_size": "4B"}}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []any{
				tag("big:27b", 17_000_000_000), tag("embed:1b", 600_000_000), tag("small:4b", 3_000_000_000)}})
		case "/api/show":
			caps := []string{"completion"}
			if req["model"] == "embed:1b" {
				caps = []string{"embedding"}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"capabilities": caps})
		case "/api/ps":
			models := []map[string]string{}
			if o.loaded {
				models = append(models, map[string]string{"name": "big:27b", "model": "big:27b"})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"models": models})
		case "/api/generate":
			name, _ := req["model"].(string)
			o.generated = append(o.generated, name)
			switch {
			case o.gone:
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":"model '` + name + `' not found"}`))
			case o.broken:
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":"error starting llama-server: llama-server binary not found (checked: /usr/local/lib/ollama/llama-server)"}`))
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"response": "H", "done": true})
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(o.srv.Close)
	return o
}

func (o *runCheckOllama) set(f func(o *runCheckOllama)) {
	o.mu.Lock()
	defer o.mu.Unlock()
	f(o)
}

func (o *runCheckOllama) tries() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]string(nil), o.generated...)
}

func fastRunChecks(t *testing.T) {
	retry, gap := runCheckRetry, runRecheckGap
	runCheckRetry, runRecheckGap = 30*time.Millisecond, 0
	t.Cleanup(func() { runCheckRetry, runRecheckGap = retry, gap })
}

// lend marks the computer as lending, as pressing Connect does.
func lend(a *App) {
	a.node.mu.Lock()
	a.node.lending = true
	a.node.mu.Unlock()
}

// pollUntil runs the monitor's checks until ok, as its loop would.
func pollUntil(t *testing.T, a *App, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s; ollama state %+v", what, a.ollama.State())
		}
		a.ollama.check()
		time.Sleep(10 * time.Millisecond)
	}
}

// An Ollama that answers every call but can't start a model must not take work
// from the network: Chimera tries the smallest chat model, says why it failed,
// stops lending, and starts again by itself once Ollama is fixed.
func TestRunCheckCatchesAnOllamaThatCantRunModels(t *testing.T) {
	fastRunChecks(t)
	o := newRunCheckOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)

	// Not lending: nothing to protect, so nothing is loaded.
	for i := 0; i < 10; i++ {
		a.ollama.check()
		time.Sleep(5 * time.Millisecond)
	}
	if tries := o.tries(); len(tries) != 0 || !a.ollama.CanRun() {
		t.Fatalf("a computer that isn't lending shouldn't be checked: tries %v", tries)
	}

	lend(a)
	pollUntil(t, a, "the run check fails", func() bool { return a.ollama.State().Error != "" })
	st := a.ollama.State()
	if st.Status != "running" || !a.ollama.Running() {
		t.Fatalf("Ollama still answers, so it's running (pulls and the Models page keep working): %+v", st)
	}
	if a.ollama.CanRun() {
		t.Fatal("CanRun with an Ollama that can't start a model")
	}
	for _, want := range []string{"can't run models", "small:4b", "llama-server binary not found", "Reinstalling Ollama"} {
		if !strings.Contains(st.Error, want) {
			t.Errorf("the error should say %q: %q", want, st.Error)
		}
	}
	if strings.Contains(st.Error, "\n") {
		t.Errorf("the error should fit on one line: %q", st.Error)
	}
	if tries := o.tries(); len(tries) == 0 || tries[0] != "small:4b" {
		t.Fatalf("the check should load the smallest chat model, not the big one or the embedding model: %v", tries)
	}

	// Lending pauses, saying why.
	lv := a.buildState().Lending
	if lv.State != "paused" || !strings.Contains(lv.Reason, "can't run models") {
		t.Fatalf("lending should pause and say why: %+v", lv)
	}

	// Fixed, say by reinstalling Ollama: the next retry notices.
	o.set(func(o *runCheckOllama) { o.broken = false })
	pollUntil(t, a, "the run check passes", a.ollama.CanRun)
	if e := a.ollama.State().Error; e != "" {
		t.Fatalf("error left over after Ollama was fixed: %q", e)
	}
	if lv := a.buildState().Lending; lv.State != "connected" {
		t.Fatalf("lending should resume: %+v", lv)
	}

	// A passed check isn't repeated on every poll...
	n := len(o.tries())
	for i := 0; i < 20; i++ {
		a.ollama.check()
	}
	time.Sleep(50 * time.Millisecond)
	if len(o.tries()) != n {
		t.Fatalf("passed run check repeated: %v", o.tries())
	}

	// ...but a lent step failing in Ollama asks for another, which catches a
	// breakage that came later (an NVIDIA driver update before a restart).
	o.set(func(o *runCheckOllama) { o.broken = true })
	a.ollama.RunFailed()
	pollUntil(t, a, "the check after a failed step catches it", func() bool { return !a.ollama.CanRun() })
}

// A model that's already loaded proves Ollama can run models, so there's
// nothing to load; and when the check can't tell (the model just went, or no
// answer), Ollama keeps the benefit of the doubt.
func TestRunCheckTrustsALoadedModelAndIgnoresNonAnswers(t *testing.T) {
	fastRunChecks(t)

	o := newRunCheckOllama(t)
	o.set(func(o *runCheckOllama) { o.loaded = true })
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	lend(a)
	for i := 0; i < 10; i++ {
		a.ollama.check()
		time.Sleep(5 * time.Millisecond)
	}
	if !a.ollama.CanRun() || len(o.tries()) != 0 {
		t.Fatalf("a loaded model should be proof enough: can run %v, tries %v", a.ollama.CanRun(), o.tries())
	}

	o2 := newRunCheckOllama(t)
	o2.set(func(o *runCheckOllama) { o.gone = true })
	b, _ := engineApp(t, nil)
	b.ollama = NewOllamaMonitor(b, o2.srv.URL)
	lend(b)
	pollUntil(t, b, "a run check is tried", func() bool { return len(o2.tries()) > 0 })
	time.Sleep(50 * time.Millisecond)
	b.ollama.check()
	if !b.ollama.CanRun() || b.ollama.State().Error != "" {
		t.Fatalf("a 404 says nothing about running models: %+v", b.ollama.State())
	}
}

// A chat that begins right after Chimera has its model loaded for seconds, and meanwhile nothing is loaded yet. The try stood in Ollama's
// line behind it then, with a window of its own, and the next chat behind the try, until the first one was done (Dec 31 2026).
func TestTheRunCheckWaitsWhileAChatLoadsItsModel(t *testing.T) {
	fastRunChecks(t)
	o := newRunCheckOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	lend(a)
	q := a.ollama.Client().queue
	ask := q.begin(context.Background(), nil, "tiny:1b", map[string]any{"num_ctx": 32768})
	for i := 0; i < 10; i++ {
		a.ollama.check()
		time.Sleep(5 * time.Millisecond)
	}
	if got := o.tries(); len(got) != 0 {
		t.Fatalf("tried beside a chat that was loading its model: %v", got)
	}
	q.over(context.Background(), ask, 0)
	pollUntil(t, a, "it's tried once the chat is over", func() bool { return len(o.tries()) > 0 })
}

func TestErrorLine(t *testing.T) {
	if got := errorLine("a\n  b\tc", 10); got != "a b c" {
		t.Fatalf("got %q", got)
	}
	if got := errorLine(strings.Repeat("é", 10), 5); got != "éé…" {
		t.Fatalf("cut through a character: %q", got)
	}
}

// To see whether Ollama can run a model at all, the smallest is loaded with a small window: its usual one can be the longest there
// is, and is made for each of the answers at once.
func TestTheRunCheckAsksForASmallWindow(t *testing.T) {
	var asked map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &asked)
		writeJSON(w, 200, map[string]any{"done": true})
	}))
	defer srv.Close()
	if err := NewOllamaClient(srv.URL).TryRun(context.Background(), "tiny:1b"); err != nil {
		t.Fatal(err)
	}
	if o, _ := asked["options"].(map[string]any); o["num_ctx"] != float64(2048) || o["num_predict"] != float64(1) {
		t.Errorf("asked with %v", asked)
	}
}
