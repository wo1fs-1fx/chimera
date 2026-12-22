package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Quitting, or leaving the network, calls off what other computers still do for this one.
func TestQuittingCallsOffWhatOthersDo(t *testing.T) {
	asked, called := make(chan string, 4), make(chan string, 4)
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/events"):
			if strings.Contains(r.URL.Path, "/over/") {
				_, _ = w.Write([]byte(`{"type":"done","stats":{}}` + "\n"))
				return
			}
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			asked <- r.URL.Path
			<-r.Context().Done()
		case strings.HasSuffix(r.URL.Path, "/cancel"):
			called <- r.URL.Path
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token = hub.URL, "tok" })
	c, err := a.node.client()
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Now()
	a.callOffSteps() // nothing is out
	if time.Since(t0) > time.Second || len(called) > 0 {
		t.Error("something was called off with nothing out")
	}
	go a.followStep(context.Background(), c, "going", func(genEvent) {})
	select {
	case <-asked:
	case <-time.After(5 * time.Second):
		t.Fatal("the step wasn't followed")
	}
	a.stepsMu.Lock()
	out := len(a.steps)
	a.stepsMu.Unlock()
	a.callOffSteps()
	select {
	case p := <-called:
		if p != "/v1/steps/going/cancel" || out != 1 || len(called) > 0 {
			t.Errorf("called off %s, with %d out", p, out)
		}
	case <-time.After(5 * time.Second):
		t.Error("it wasn't called off")
	}
	// Leaving a network does too, before the hub is told.
	a.leaveNetwork()
	select {
	case p := <-called:
		if p != "/v1/steps/going/cancel" {
			t.Errorf("leaving called off %s", p)
		}
	case <-time.After(5 * time.Second):
		t.Error("leaving didn't call it off")
	}
	hub.CloseClientConnections()
}

// A computer that leaves the network takes its own requests with it: one waiting ends, one at work is stopped
// by its computer's next word. Another's go on.
func TestLeavingCallsOffItsOwnSteps(t *testing.T) {
	h := NewHub(filepath.Join(t.TempDir(), "hub.json"), 0)
	d := &hubDevice{}
	d.ID, d.Name, d.Token = "a", "FX3 tests", "tok-a"
	mine, waits, theirs := &hubStep{ID: "1", RequesterID: "a", Assigned: "b", Status: "running"}, &hubStep{ID: "2", RequesterID: "a", Status: "queued"}, &hubStep{ID: "3", RequesterID: "c", Status: "queued"}
	h.mu.Lock()
	for _, s := range []*hubStep{mine, waits, theirs} {
		h.steps[s.ID] = s
	}
	h.queue = []*hubStep{waits, theirs}
	h.mu.Unlock()
	h.handleLeave(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/leave", nil), d)
	h.mu.Lock()
	defer h.mu.Unlock()
	if !mine.CancelReq || waits.Status != "cancelled" || theirs.Status != "queued" || theirs.CancelReq || len(h.queue) != 1 || h.queue[0] != theirs {
		t.Errorf("at work: %v, waiting: %s, another's: %s; %d waiting", mine.CancelReq, waits.Status, theirs.Status, len(h.queue))
	}
}
