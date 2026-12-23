package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// With nothing under way, quitting takes no time.
func TestQuittingAtRestIsQuick(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.Quit()
	start := time.Now()
	a.Shutdown()
	if took := time.Since(start); took > 250*time.Millisecond {
		t.Errorf("it took %s", took)
	}
}

// A step that runs here for the network is handed back before the hub's own computer goes.
func TestQuittingHandsBackWhatItRuns(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	var back atomic.Bool
	stopped := make(chan struct{})
	a.node.mu.Lock()
	a.node.lending = true
	a.node.running["s"] = &runningStep{ID: "s", cancel: func() { close(stopped) }}
	a.node.mu.Unlock()
	go func() { // as runStep's goroutine does
		<-stopped
		time.Sleep(400 * time.Millisecond) // the hub is far away
		back.Store(true)
		a.node.mu.Lock()
		delete(a.node.running, "s")
		a.node.mu.Unlock()
	}()
	a.Quit()
	start := time.Now()
	a.Shutdown()
	if !back.Load() {
		t.Error("Chimera was gone before the step was handed back")
	}
	if took := time.Since(start); took > 1500*time.Millisecond {
		t.Errorf("quitting took %s", took)
	}

	// One that doesn't end holds it up for two seconds, no longer.
	a.node.mu.Lock()
	a.node.running["t"] = &runningStep{ID: "t", cancel: func() {}}
	a.node.mu.Unlock()
	start = time.Now()
	a.node.waitGivenBack(300 * time.Millisecond)
	if took := time.Since(start); took < 250*time.Millisecond || took > 2*time.Second {
		t.Errorf("it waited %s", took)
	}
}

// The models that lending used are let go of before Chimera is gone.
func TestQuittingLetsGoOfTheModelsItLent(t *testing.T) {
	var unloaded atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.1"}`))
		case "/api/tags":
			w.Write([]byte(`{"models":[{"name":"small:2b","model":"small:2b","digest":"d1","size":2000000000,"details":{"parameter_size":"2B"}}]}`))
		case "/api/show":
			w.Write([]byte(`{"capabilities":["completion"]}`))
		case "/api/ps":
			w.Write([]byte(`{"models":[{"name":"small:2b","model":"small:2b","digest":"d1","size":2000000000}]}`))
		case "/api/generate", "/api/chat":
			time.Sleep(400 * time.Millisecond)
			unloaded.Store(true)
			w.Write([]byte(`{"done":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	a := NewApp(t.TempDir(), 0, 0, srv.URL)
	a.updateConfig(func(c *Config) { c.FreeMemoryOnDisconnect = true })
	a.ollama.check()
	a.node.mu.Lock()
	a.node.lending = true
	a.node.usedModels["small:2b"] = true
	a.node.mu.Unlock()
	a.Quit()
	a.Shutdown()
	if !unloaded.Load() {
		t.Error("the model is still in memory")
	}
}

// A hub that stops doesn't wait for the computers that wait for work from it, or follow a step.
func TestAHubStopsAtOnceWithComputersWaiting(t *testing.T) {
	h := helperTestHub(t)
	h.stop = make(chan struct{})
	srv := httptest.NewServer(h.routes())
	defer srv.Close()
	const token = "a-token-for-this-test"
	c, err := NewHubClient(strings.TrimPrefix(srv.URL, "http://"), token)
	if err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	id := "w"
	h.tokens[token] = id
	h.st.Devices[id] = &hubDevice{ID: id, Name: "FX2", Owner: "Sam", Token: token, lending: true, ollamaOK: true, online: true, lastSeen: time.Now(), slots: 1}
	st := &hubStep{ID: "s1", RequesterID: id, Status: "queued", Created: time.Now(), subs: map[chan hubEvent]struct{}{}, Exclude: map[string]bool{}, NeedCaps: []string{"nobody has this"}}
	h.steps["s1"] = st
	h.mu.Unlock()
	over := make(chan string, 2)
	go func() {
		a, err := c.Poll(context.Background(), 25)
		if a != nil || err != nil {
			over <- "the wait for work ended with " + errWords(err)
			return
		}
		over <- ""
	}()
	go func() {
		req, _ := http.NewRequest("GET", srv.URL+"/v1/steps/s1/events", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			over <- err.Error()
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Content-Type"), "event-stream") {
			over <- "following a step: " + resp.Status
			return
		}
		for buf := make([]byte, 1024); ; {
			if _, err := resp.Body.Read(buf); err != nil {
				break
			}
		}
		over <- ""
	}()
	waitFor(t, "both to wait", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return len(h.waiters) == 1 && len(st.subs) == 1
	})
	start := time.Now()
	close(h.stop)
	for range 2 {
		select {
		case why := <-over:
			if why != "" {
				t.Error(why)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("somebody still waits")
		}
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("they waited %s more", took)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.waiters) != 0 || len(st.subs) != 0 {
		t.Error("the hub still counts them")
	}
}

func errWords(err error) string {
	if err == nil {
		return "work"
	}
	return err.Error()
}
