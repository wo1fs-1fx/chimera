package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A model's download is Chimera's: it goes on when the page that asked for it is closed or opened anew, one after the
// other, and every window sees the same.
func TestDownloadsGoOnWithoutThePage(t *testing.T) {
	var asked, cutOff atomic.Int32
	hold := make(chan struct{})
	ollama := http.NewServeMux()
	ollama.HandleFunc("/api/version", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]string{"version": "0.40.21"})
	})
	ollama.HandleFunc("/api/tags", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]any{"models": []any{}}) })
	ollama.HandleFunc("/api/pull", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Model string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		asked.Add(1)
		if req.Model == "bad:1b" {
			fmt.Fprintln(w, `{"error":"pull model manifest: file does not exist"}`)
			return
		}
		fmt.Fprintln(w, `{"status":"pulling manifest"}`)
		fmt.Fprintln(w, `{"status":"pulling abc","digest":"sha256:abc","total":4000,"completed":1000}`)
		w.(http.Flusher).Flush()
		if req.Model == "slow:1b" {
			select {
			case <-hold:
			case <-r.Context().Done():
				cutOff.Add(1)
				return
			}
		}
		fmt.Fprintln(w, `{"status":"success"}`)
	})
	srv := httptest.NewServer(ollama)
	defer srv.Close()
	oldPace := pullsPace
	defer func() { pullsPace = oldPace }()
	pullsPace = 0

	a := NewApp(t.TempDir(), 0, 0, srv.URL)
	defer a.Quit()
	a.ollama.check()
	post := func(what, model string) (int, string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/ollama/pull"+what, strings.NewReader(`{"model": "`+model+`", "list": true}`))
		r.Header.Set("X-Chimera", "1")
		a.handler().ServeHTTP(w, r) // over once it's answered: no page is needed from here on
		return w.Code, w.Body.String()
	}
	now := func() (out []string) {
		for _, m := range a.pulls.View().Now {
			out = append(out, fmt.Sprintf("%s %v %d/%d", m.Model, m.Waiting, m.Done, m.Total))
		}
		return out
	}
	is := func(want ...string) {
		t.Helper()
		waitFor(t, strings.Join(want, ", "), func() bool { return slices.Equal(now(), want) })
	}
	ends := func() (out []string) {
		for _, e := range a.pulls.View().Ended {
			out = append(out, fmt.Sprintf("%s %q %v", e.Model, e.Error, e.Stopped))
		}
		return out
	}

	if code, body := post("", "slow:1b"); code != 200 {
		t.Fatal(code, body)
	}
	is("slow:1b false 1000/4000")
	if w := strings.Join(a.workNow().words(), "; "); w != "slow:1b is being downloaded" {
		t.Errorf("under way: %q", w)
	}
	if st := a.buildState(); len(st.Pulls.Now) != 1 || st.Pulls.Now[0].Model != "slow:1b" {
		t.Errorf("a window that opens is told %+v", st.Pulls)
	}
	for _, m := range []string{"next", "bad:1b", "SLOW:1b", "next:latest", "gone:1b"} {
		if code, body := post("", m); code != 200 {
			t.Fatal(code, body)
		}
	}
	is("slow:1b false 1000/4000", "next true 0/0", "bad:1b true 0/0", "gone:1b true 0/0") // each once
	if code, _ := post("/stop", "gone:1b"); code != 200 {
		t.Error("one that waits can't be taken off")
	}
	if code, body := post("/stop", "gone:1b"); code != 409 || !strings.Contains(body, "isn't being downloaded now") {
		t.Error("stopped twice:", code, body)
	}
	if asked.Load() != 1 {
		t.Errorf("%d at once", asked.Load())
	}
	close(hold)
	is()
	if got := ends(); !slices.Equal(got, []string{`slow:1b "" false`, `next "" false`, `bad:1b "Pull model manifest: file does not exist." false`}) && !slices.Equal(got, []string{`slow:1b "" false`, `next "" false`, `bad:1b "pull model manifest: file does not exist." false`}) {
		t.Errorf("they ended as %q", got)
	}

	// Stop ends Ollama's work on it as well, and so does quitting.
	hold = make(chan struct{})
	defer close(hold)
	post("", "slow:1b")
	is("slow:1b false 1000/4000")
	first := a.pulls.View().Now[0].ID
	post("/stop", "slow:1b")
	is()
	waitFor(t, "Ollama to be told", func() bool { return cutOff.Load() == 1 })
	if got := ends(); got[len(got)-1] != `slow:1b "" true` {
		t.Errorf("stopped by hand: %q", got)
	}
	post("", "slow:1b")
	post("", "next")
	is("slow:1b false 1000/4000", "next true 0/0")
	if id := a.pulls.View().Now[0].ID; id <= first {
		t.Errorf("a page would take %d for the one before it (%d)", id, first)
	}
	n := asked.Load()
	a.pulls.StopAll()
	is()
	post("", "next")
	time.Sleep(50 * time.Millisecond)
	if asked.Load() != n || cutOff.Load() != 2 {
		t.Error("a download goes on, or begins, while Chimera quits")
	}

	// With no Ollama it's said at once.
	srv.Close()
	a.ollama.check()
	if code, body := post("", "next"); code != 409 || !strings.Contains(body, "Ollama") {
		t.Errorf("without Ollama: %d %s", code, body)
	}
}

// The page's part of it, run with Node.
func TestThePageShowsWhatIsBeingDownloaded(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_pulls_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
