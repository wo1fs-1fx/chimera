package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// keepsOllama is a stand-in Ollama that keeps its models in memory as it's asked to, and says so.
type keepsOllama struct {
	srv    *httptest.Server
	mu     sync.Mutex
	loaded map[string]bool
	kept   []string // the keep_alive each chat came with
	gone   []string // what was asked to go
}

func newKeepsOllama(t *testing.T) *keepsOllama {
	o := &keepsOllama{loaded: map[string]bool{}}
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o.mu.Lock()
		defer o.mu.Unlock()
		var req map[string]any
		if r.Method == "POST" {
			json.NewDecoder(r.Body).Decode(&req)
		}
		model, _ := req["model"].(string)
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.21"}`))
		case "/api/tags":
			w.Write([]byte(`{"models":[{"name":"small:4b","model":"small:4b","size":2900000000,"digest":"d","details":{"parameter_size":"4B"}}]}`))
		case "/api/show":
			w.Write([]byte(`{"capabilities":["completion"],"model_info":{"general.architecture":"x","x.context_length":8192}}`))
		case "/api/ps":
			var l []string
			for m := range o.loaded {
				l = append(l, fmt.Sprintf(`{"name":%q,"model":%q,"size":2900000000}`, m, m))
			}
			fmt.Fprintf(w, `{"models":[%s]}`, strings.Join(l, ","))
		case "/api/generate":
			if req["keep_alive"] == float64(0) {
				o.gone = append(o.gone, model)
				delete(o.loaded, model)
			}
			w.Write([]byte(`{"done":true}`))
		case "/api/chat":
			keep := fmt.Sprint(req["keep_alive"])
			o.kept = append(o.kept, keep)
			if o.loaded[model] = true; keep == "0s" {
				delete(o.loaded, model)
			}
			w.Write([]byte(`{"message":{"role":"assistant","content":"{\"use\": true}"},"done":true,"eval_count":5,"eval_duration":100000000}` + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(o.srv.Close)
	return o
}

func (o *keepsOllama) has(models ...string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.loaded = map[string]bool{}
	for _, m := range models {
		o.loaded[m] = true
	}
	o.kept, o.gone = nil, nil
}

func (o *keepsOllama) said() (kept, gone string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return strings.Join(o.kept, " "), strings.Join(o.gone, " ")
}

// macWithEngines is cardApp on a Mac that shares its memory with its GPU, as FX2 does.
func macWithEngines(t *testing.T) (*App, *keepsOllama) {
	t.Helper()
	a, _, _ := cardApp(t)
	o := newKeepsOllama(t)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = SysInfo{OS: "macOS", Chip: "Apple M4 Max", RAMGB: 36, Cores: 14}
	a.sysMu.Unlock()
	a.ollama.check()
	free, was := freeMemoryNow, freeBesideWait
	freeMemoryNow = func() (int64, bool) { return 20 << 30, true } // an engine's own files count as free there
	freeBesideWait = 100 * time.Millisecond
	t.Cleanup(func() { freeMemoryNow, freeBesideWait = free, was })
	return a, o
}

// A small model that had to be loaded beside an engine for another computer's step goes again with the step: on Dec 25 2026
// Hydra 1.0 stayed beside FX2's Qwen 4 for its usual quarter of an hour, and the engine could compute nothing meanwhile.
func TestAModelLoadedBesideAnEngineGoesWithItsStep(t *testing.T) {
	a, o := macWithEngines(t)
	hub := newHandedBack(t)
	n := 0
	step := func(keep string) string {
		n++
		if f := hub.run(t, a, &Assignment{StepID: fmt.Sprint("s-", n), Kind: "chat", Model: "small:4b", KeepAlive: keep, Messages: []ChatMessage{{Role: "user", Content: "is this a job for the tool?"}}}); f.Error != "" {
			t.Fatalf("the step came back: %q", f.Error)
		}
		kept, _ := o.said()
		return kept
	}
	o.has()
	if kept := step(""); kept != "15m" {
		t.Errorf("with no engine up its model is kept for %q, want the usual 15m", kept)
	}
	if final, _ := asLent(a, "one", "hello"); final.Type != "done" {
		t.Fatalf("the engine: %+v", final)
	}
	for _, c := range []struct {
		what, asks, want string
		has              []string
	}{
		{"loaded for the step alone", "", "0s", nil},
		{"loaded already", "", "15m", []string{"small:4b"}},
		{"what the step asks for", "1m0s", "1m0s", nil},
		{"what the step asks for, but it was loaded already", "1m0s", "15m", []string{"small:4b"}},
	} {
		o.has(c.has...)
		if kept := step(c.asks); kept != c.want {
			t.Errorf("beside an engine, %s: kept for %q, want %q", c.what, kept, c.want)
		}
	}
	a.sysMu.Lock()
	a.sys = roomySys // a graphics card of its own: they take turns there anyway
	a.sysMu.Unlock()
	o.has()
	if got := a.node.stepKeep(&Assignment{Model: "small:4b"}); got != "15m" {
		t.Errorf("with a graphics card of its own: kept for %q", got)
	}
}

// An engine whose graphics chip has no room to compute has what sits idle beside it let go, is started anew and asked once
// more; one that had begun to write, or that never has room, says plainly what's wrong, and starts anew for the next reply.
func TestAnEngineWithNoRoomToComputeIsAskedOnceMore(t *testing.T) {
	a, o := macWithEngines(t)
	none := ""
	ask := func(words string) (final genEvent, told, wrote string) { // as another computer's step
		final = a.engines.RunWith(context.Background(), "one", []ChatMessage{{Role: "user", Content: words}}, engineRun{Lent: true, Note: &none, NoTools: true, Thinking: "off"}, func(ev genEvent) {
			switch ev.Type {
			case "status":
				told += ev.Reason + " | "
			case "delta":
				wrote += ev.Content
			}
		})
		return
	}
	for _, how := range []string{"noroom ", "noroom refused "} { // said in the middle of the stream, or before it begins to answer
		o.has("small:4b")
		final, told, wrote := ask(how + o.srv.URL)
		if _, gone := o.said(); final.Type != "done" || wrote != "there was room" || gone != "small:4b" {
			t.Fatalf("%s: it ended as %s (%s) and wrote %q; let go of %q", how, final.Type, final.Error, wrote, gone)
		}
		if !strings.Contains(told, "Engine One's graphics chip has no room to compute. Freeing what sits idle beside it… | Restarting Engine One, whose graphics chip had no room to compute… | ") || !strings.Contains(told, " | Asking Engine One once more… | ") {
			t.Errorf("%s: what it said on the way: %s", how, told)
		}
	}
	o.has("small:4b")
	final, told, wrote := ask("noroom ever")
	if final.Type != "error" || !strings.Contains(final.Error, "Compute error: its graphics chip had no room to compute. Something else there may hold its memory") {
		t.Errorf("one that never has room: %s %q", final.Type, final.Error)
	}
	o.has("small:4b")
	final, told, wrote = ask("noroom midway")
	if _, gone := o.said(); final.Type != "error" || !strings.Contains(final.Error, "had no room to compute") || gone != "" || wrote != "Half of it" || strings.Contains(told, "Freeing") {
		t.Errorf("one that had begun to write: %s %q, wrote %q, let go of %q, said %s", final.Type, final.Error, wrote, gone, told)
	}
	if final, told, wrote = ask("echo and on it goes"); final.Type != "done" || !strings.Contains(wrote, "and on it goes") || !strings.HasPrefix(told, "Restarting Engine One, whose graphics chip had no room to compute… | ") {
		t.Errorf("the reply after it: %+v, wrote %q, said %s", final, wrote, told)
	}
	if final, told, _ = ask("echo and on"); final.Type != "done" || strings.Contains(told, "Restarting") {
		t.Errorf("and the one after that: %+v, said %s", final, told)
	}
}

// What's let go of is named, for the log, and waited for: Ollama answers before its program has ended.
func TestWhatSitsIdleBesideAnEngineIsNamedAsItGoes(t *testing.T) {
	a, o := macWithEngines(t)
	o.has("small:4b")
	if gone := a.freeBeside(context.Background(), func(string) {}); strings.Join(gone, " ") != "small:4b" {
		t.Errorf("let go of %q", gone)
	}
	o.has()
	if gone := a.freeBeside(context.Background(), func(string) {}); len(gone) != 0 {
		t.Errorf("with nothing there: let go of %q", gone)
	}
}

func TestWhatAServerSaysWhenItHasNoRoomToCompute(t *testing.T) {
	for _, s := range []string{"Qwen4: Compute error.", "CUDA error: out of memory", "ggml_vulkan: Device memory allocation failed: ErrorOutOfDeviceMemory", "kIOGPUCommandBufferCallbackErrorOutOfMemory", "command buffer 0 failed with status 5: Insufficient Memory (00000008)", "failed to allocate compute buffers"} {
		if !noRoomToComputeRe.MatchString(s) {
			t.Errorf("%q isn't read as no room to compute", s)
		}
	}
	for _, s := range []string{"image input is not supported", "the request exceeds the available context size", "said 500: computed errors in the template", "a page about memory and errors"} {
		if noRoomToComputeRe.MatchString(s) {
			t.Errorf("%q is read as no room to compute", s)
		}
	}
}
