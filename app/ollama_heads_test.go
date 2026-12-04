package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// lateOllama is a stand-in Ollama that doesn't answer (it drops every connection, as a
// computer with nothing listening yet would) until up is set; then it answers like an
// Ollama with one model that sees pictures.
func lateOllama(t *testing.T) (*httptest.Server, *atomic.Bool) {
	t.Helper()
	up := new(atomic.Bool)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up.Load() {
			if hj, ok := w.(http.Hijacker); ok {
				if c, _, err := hj.Hijack(); err == nil {
					c.Close()
					return
				}
			}
			http.Error(w, "not answering yet", http.StatusServiceUnavailable)
			return
		}
		switch r.URL.Path {
		case "/api/version":
			io.WriteString(w, `{"version":"0.40.1"}`)
		case "/api/tags":
			io.WriteString(w, `{"models":[{"name":"seer:2b","model":"seer:2b","digest":"d1","size":2000000000,"details":{"parameter_size":"2B"}}]}`)
		case "/api/show":
			io.WriteString(w, `{"capabilities":["completion","vision"]}`)
		case "/api/ps":
			io.WriteString(w, `{"models":[]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, up
}

// pyText is s as a Python string literal.
func pyText(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// ollamaHeadRun is the run.py of a stand-in Head whose probe needs Ollama, as room-3d's
// does (it asks Ollama for a model that sees pictures). Each probe adds a line to count.
// A test holds one probe where it says (where: "start", before it asks Ollama, or
// "failed", once Ollama didn't answer) by making gate/hold: the probe then takes hold
// away, makes gate/<where> and waits for gate/go.
func ollamaHeadRun(url, count, gate, where string) string {
	return `import json, os, sys, time, urllib.request
URL, COUNT, GATE, WHERE = ` + pyText(url) + `, ` + pyText(count) + `, ` + pyText(gate) + `, ` + pyText(where) + `
def hold(at):
    if WHERE != at or not os.path.exists(os.path.join(GATE, "hold")):
        return
    os.remove(os.path.join(GATE, "hold"))
    open(os.path.join(GATE, at), "w").close()
    for _ in range(300):
        if os.path.exists(os.path.join(GATE, "go")):
            return
        time.sleep(0.1)
with open(COUNT, "a") as f:
    f.write("probe\n")
hold("start")
try:
    with urllib.request.urlopen(URL + "/api/tags", timeout=5) as r:
        names = [m["name"] for m in json.load(r).get("models", [])]
except Exception:
    hold("failed")
    print(json.dumps({"have": False, "caps": [], "missing": ["Ollama isn't answering at " + URL]}))
    sys.exit(3)
print(json.dumps({"have": bool(names), "caps": ["plan"], "missing": [] if names else ["no model in Ollama can read pictures"]}))
sys.exit(0 if names else 3)
`
}

// holdProbe makes the next probe of an ollamaHeadRun Head wait where it was told to.
func holdProbe(t *testing.T, gate string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(gate, "hold"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func letProbeGo(t *testing.T, gate string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(gate, "go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

// plainHeadRun is the run.py of a stand-in Head that doesn't need Ollama: its probe says
// it can run, or that it can't for want of something else.
func plainHeadRun(count string, have bool) string {
	verdict := `{"have": True, "caps": [], "missing": []}`
	if !have {
		verdict = `{"have": False, "caps": [], "missing": ["ComfyUI isn't answering at http://127.0.0.1:8188"]}`
	}
	return `import json
with open(` + pyText(count) + `, "a") as f:
    f.write("probe\n")
print(json.dumps(` + verdict + `))
`
}

func writeStandInHead(t *testing.T, dataDir, id, run string) {
	t.Helper()
	dir := filepath.Join(dataDir, "plugins", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"chimera_plugin":1,"id":"` + id + `","name":"` + id + `","version":"1","summary":"x","entry":"run.py","interpreter":"python3"}`
	for f, b := range map[string]string{"plugin.json": manifest, "run.py": run} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// runToolsAndOllama starts the tools scan's loop and the Ollama monitor's, as Chimera's
// start does, and stops both when the test ends (before its folders go).
func runToolsAndOllama(t *testing.T, a *App) {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); a.ollama.loop() }()
	go func() { defer wg.Done(); a.tools.loop() }()
	t.Cleanup(func() { a.Quit(); wg.Wait() })
}

func waitWithin(t *testing.T, what string, d time.Duration, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(d); !ok(); time.Sleep(25 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%s: not within %s", what, d)
		}
	}
}

func probesIn(count string) int {
	b, _ := os.ReadFile(count)
	return strings.Count(string(b), "\n")
}

// On a computer where Chimera starts Ollama itself (a PC that restarts every night, say),
// the Heads' first probes run before Ollama answers, and a Head that needs it was marked unable to
// run until its next probe, up to pluginProbeEvery (10 minutes) later. Now a Head whose
// probe failed while Ollama wasn't answering is asked again as soon as the monitor sees
// it answer; a Head that could run isn't, and an Ollama that stops and starts again
// asks again nothing that didn't fail while it was away.
func TestAHeadThatNeedsOllamaIsAskedAgainOnceItAnswers(t *testing.T) {
	if findPython() == "" {
		t.Skip("the stand-in Heads' probes are Python")
	}
	srv, up := lateOllama(t)
	a := NewApp(t.TempDir(), 0, 0, srv.URL)
	counts := t.TempDir()
	count := func(id string) string { return filepath.Join(counts, id) }
	writeStandInHead(t, a.dataDir, "room-plan", ollamaHeadRun(srv.URL, count("room-plan"), "", ""))
	writeStandInHead(t, a.dataDir, "steady", plainHeadRun(count("steady"), true))
	writeStandInHead(t, a.dataDir, "needs-comfy", plainHeadRun(count("needs-comfy"), false))
	runToolsAndOllama(t, a)
	probes := func() [3]int {
		return [3]int{probesIn(count("room-plan")), probesIn(count("steady")), probesIn(count("needs-comfy"))}
	}

	// Chimera's first scan, with Ollama not answering yet.
	waitWithin(t, "the first scan", time.Minute, func() bool {
		return a.tools.Plugin("room-plan") != nil && a.tools.Plugin("steady") != nil && a.tools.Plugin("needs-comfy") != nil
	})
	p := a.tools.Plugin("room-plan")
	if p.Probe.Have || !strings.Contains(strings.Join(p.Probe.Missing, "; "), "Ollama isn't answering at "+srv.URL) {
		t.Fatalf("before Ollama answers the Head's probe said %+v", p.Probe)
	}
	if got := probes(); got != [3]int{1, 1, 1} {
		t.Fatalf("probes (room-plan, steady, needs-comfy) before Ollama answers: %v", got)
	}

	// Ollama answers: the Head that needs it is asked again at once. The one that failed for
	// want of something else is too (its probe ran while Ollama wasn't answering, so it
	// may have failed for want of it), once; the one that could run isn't.
	up.Store(true)
	a.ollama.Kick()
	waitWithin(t, "the Head to be asked again once Ollama answers", 20*time.Second, func() bool {
		p := a.tools.Plugin("room-plan")
		return p != nil && p.Probe.Have
	})
	if got := probes(); got != [3]int{2, 1, 2} {
		t.Fatalf("probes (room-plan, steady, needs-comfy) once Ollama answers: %v", got)
	}
	if infos := a.tools.PluginInfos(); len(infos) != 3 || infos[1].ID != "room-plan" || strings.Contains(infos[1].Note, "Ollama") {
		t.Fatalf("the network is told %+v", infos)
	}

	// A blip: Ollama stops answering and starts again. Every Head's last probe ran while it
	// answered, so none is asked again: not by the monitor's word, nor by the next scan.
	up.Store(false)
	a.ollama.Kick()
	waitWithin(t, "the monitor to see Ollama stop", 10*time.Second, func() bool { return a.ollama.UpSince().IsZero() })
	up.Store(true)
	a.ollama.Kick()
	waitWithin(t, "the monitor to see Ollama answer again", 10*time.Second, func() bool { return !a.ollama.UpSince().IsZero() })
	time.Sleep(500 * time.Millisecond) // a scan its word kicked would have started
	a.tools.scan()
	if got := probes(); got != [3]int{2, 1, 2} {
		t.Fatalf("probes (room-plan, steady, needs-comfy) after Ollama stopped and started again: %v", got)
	}
	if p := a.tools.Plugin("room-plan"); !p.Probe.Have {
		t.Fatalf("after the blip the Head's probe is %+v", p.Probe)
	}
}

// Ollama may start answering while the first scan still probes a Head that needs it: the
// monitor's word then comes before the Head is stored, and the scan asks again itself once
// it has stored it, rather than leaving it to the next scan a minute later.
func TestAHeadProbedAsOllamaStartsAnsweringIsAskedAgain(t *testing.T) {
	if findPython() == "" {
		t.Skip("the stand-in Head's probe is Python")
	}
	srv, up := lateOllama(t)
	a := NewApp(t.TempDir(), 0, 0, srv.URL)
	count, gate := filepath.Join(t.TempDir(), "room-plan"), t.TempDir()
	writeStandInHead(t, a.dataDir, "room-plan", ollamaHeadRun(srv.URL, count, gate, "failed"))
	holdProbe(t, gate)
	runToolsAndOllama(t, a)

	waitWithin(t, "the first probe to find Ollama not answering", time.Minute, func() bool {
		return fileExists(filepath.Join(gate, "failed"))
	})
	up.Store(true)
	a.ollama.Kick()
	waitWithin(t, "the monitor to see Ollama answer", 10*time.Second, func() bool { return !a.ollama.UpSince().IsZero() })
	time.Sleep(300 * time.Millisecond) // its word has come, with no Head stored yet
	if a.tools.Plugin("room-plan") != nil {
		t.Fatal("the Head was stored before its first probe ended")
	}
	letProbeGo(t, gate)
	waitWithin(t, "the Head to be asked again", 20*time.Second, func() bool {
		p := a.tools.Plugin("room-plan")
		return p != nil && p.Probe.Have
	})
	if n := probesIn(count); n != 2 {
		t.Fatalf("the Head was probed %d times, want 2", n)
	}
}

// Ollama may stop answering while a Head's probe runs that began while it answered: that
// probe may have failed for want of it too, and is asked again once Ollama answers.
func TestAHeadProbedAsOllamaStopsAnsweringIsAskedAgain(t *testing.T) {
	if findPython() == "" {
		t.Skip("the stand-in Head's probe is Python")
	}
	srv, up := lateOllama(t)
	up.Store(true)
	a := NewApp(t.TempDir(), 0, 0, srv.URL)
	count, gate := filepath.Join(t.TempDir(), "room-plan"), t.TempDir()
	writeStandInHead(t, a.dataDir, "room-plan", ollamaHeadRun(srv.URL, count, gate, "start"))
	runToolsAndOllama(t, a)
	waitWithin(t, "Ollama answering and the Head able to run", time.Minute, func() bool {
		p := a.tools.Plugin("room-plan")
		return !a.ollama.UpSince().IsZero() && p != nil && p.Probe.Have
	})

	// Its plugin.json changes, so the next scan asks it again; Ollama stops answering after
	// that probe begins and before it asks Ollama.
	manifest := filepath.Join(a.dataDir, "plugins", "room-plan", "plugin.json")
	b, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	holdProbe(t, gate)
	if err := os.WriteFile(manifest, []byte(strings.Replace(string(b), `"version":"1"`, `"version":"2"`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	a.tools.Kick()
	waitWithin(t, "the probe to begin", 20*time.Second, func() bool { return fileExists(filepath.Join(gate, "start")) })
	up.Store(false)
	a.ollama.Kick()
	waitWithin(t, "the monitor to see Ollama stop", 10*time.Second, func() bool { return a.ollama.UpSince().IsZero() })
	letProbeGo(t, gate)
	waitWithin(t, "the probe to find Ollama not answering", 20*time.Second, func() bool {
		p := a.tools.Plugin("room-plan")
		return p != nil && p.Manifest.Version == "2" && !p.Probe.Have
	})

	up.Store(true)
	a.ollama.Kick()
	waitWithin(t, "the Head to be asked again once Ollama answers", 20*time.Second, func() bool {
		p := a.tools.Plugin("room-plan")
		return p != nil && p.Probe.Have
	})
	if n := probesIn(count); n != 3 {
		t.Fatalf("the Head was probed %d times, want 3", n)
	}
}
