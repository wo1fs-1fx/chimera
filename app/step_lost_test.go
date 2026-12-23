package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// When the network's host is started again while a reply is written elsewhere, the reply says so at once. It
// used to go on as if it were being written for 21 seconds, and then say "unknown step". A long task's step
// waits until the computers can be back, since it's tried once more.
func TestAReplyLostWithItsHostSaysSoAtOnce(t *testing.T) {
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch {
		case q.URL.Path == "/v1/steps":
			writeJSON(w, 200, map[string]string{"id": "one"})
		case strings.HasSuffix(q.URL.Path, "/events"):
			writeErr(w, 404, "unknown step")
		default:
			w.WriteHeader(204)
		}
	}))
	t.Cleanup(hub.Close)
	r := newReachRig(t)
	r.app.updateConfig(func(c *Config) { c.HubAddress = addrOf(hub) })
	old := backAfter
	backAfter = 1500 * time.Millisecond
	t.Cleanup(func() { backAfter = old })
	ask := func(req submitReq) (genEvent, time.Duration) {
		req.Messages = []ChatMessage{{Role: "user", Content: "hello"}}
		start := time.Now()
		return r.app.runPrompt(context.Background(), req, func(genEvent) {}, nil), time.Since(start)
	}
	if ev, took := ask(submitReq{}); ev.Type != "error" || !strings.Contains(ev.Error, "host was started again") || took > time.Second {
		t.Errorf("a chat got %q, %q after %s", ev.Type, ev.Error, took)
	}
	if ev, took := ask(submitReq{TaskWork: true}); ev.Type != "error" || took < backAfter || took > 3*backAfter {
		t.Errorf("a long task's step got %q, %q after %s", ev.Type, ev.Error, took)
	}
}
