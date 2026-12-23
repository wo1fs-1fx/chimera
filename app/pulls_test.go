package main

import (
	"context"
	"encoding/json"
	"errors"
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
	if got := ends(); !slices.Equal(got, []string{`slow:1b "" false`, `next "" false`, `bad:1b "There's no model of that name to download. Look it up on ollama.com." false`}) {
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

// Why one failed is said for a person: Ollama's own words for it have links in them that are several lines long.
func TestWhyAModelsDownloadFailedIsSaidPlainly(t *testing.T) {
	const at, goes = "Ollama's library can't be reached from this computer now. Try again once it's on the internet", ": it goes on from what it has."
	const link = `Get "https://dd20bb89.r2.cloudflarestorage.com/ollama/docker/registry/v2/blobs/sha256/7f/7f40/data?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Expires=86400": `
	for says, want := range map[string]string{
		`pull model manifest: Get "https://registry.ollama.ai/v2/library/qwen3/manifests/0.6b": dial tcp: lookup registry.ollama.ai: no such host`: at + goes,
		"max retries exceeded: " + link + "dial tcp 192.0.2.7:443: connect: network is unreachable":                                                at + goes,
		"max retries exceeded: " + link + "net/http: TLS handshake timeout":                                                                        at + goes,
		"max retries exceeded: " + link + "EOF":                                                                                                    at + goes,
		"write /Users/alex/.ollama/models/blobs/sha256-7f40-partial: no space left on device":                                                      "The disk is full. Make some room and try again" + goes,
		`write D:\models\blobs\sha256-7f40-partial: There is not enough space on the disk.`:                                                        "The disk is full. Make some room and try again" + goes,
		`pull model manifest: Get "https://hf.co/v2/acme/Tiny-GGUF/manifests/Q4_K_M": dial tcp: lookup hf.co: no such host`:                        "Hugging Face" + strings.TrimPrefix(at, "Ollama's library") + goes,
		"pull model manifest: file does not exist":                                                                                                 "There's no model of that name to download. Look it up on ollama.com.",
		"model requires ollama version v0.41.0 or newer (current version is v0.40.21)":                                                             "model requires ollama version v0.41.0 or newer (current version is v0.40.21)",
		"pull model manifest: " + link + "tls: failed to verify certificate: x509: certificate signed by unknown authority":                        "pull model manifest: " + link + "tls: failed to verify certificate: x509: certificate signed by unknown authority",
	} {
		if got := pullWords(errors.New(says)); got != want {
			t.Errorf("%s\nis said as %q", says, got)
		}
	}

	// Ollama itself going in the middle isn't the internet's doing.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, `{"status":"pulling manifest"}`)
		w.(http.Flusher).Flush()
		c, _, _ := w.(http.Hijacker).Hijack()
		c.Close()
	}))
	for range 2 { // the second time there's none
		err := NewOllamaClient(srv.URL).Pull(context.Background(), "tiny:1b", func(PullProgress) {})
		if err == nil || pullWords(err) != "Ollama stopped in the middle of it. Try again"+goes {
			t.Errorf("Ollama went: %v", err)
		}
		srv.Close()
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
