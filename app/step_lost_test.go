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
// used to go on as if it were being written for 21 seconds, and then say "unknown step". What Chimera tries
// again itself (a long task's step, a job, a picture for a game) waits until the computers can be back.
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
	for what, req := range map[string]submitReq{"a long task's step": {TaskWork: true}, "a job for another computer": {NotHere: true}} {
		if ev, took := ask(req); ev.Type != "error" || took < backAfter || took > 3*backAfter {
			t.Errorf("%s got %q, %q after %s", what, ev.Type, ev.Error, took)
		}
	}
	start := time.Now()
	_, _, err := r.app.runHeadStep(context.Background(), assetMaker{Device: "lap"}, "paints", []byte(`{}`), func(string, float64) {})
	if took := time.Since(start); err == nil || took < backAfter || took > 3*backAfter {
		t.Errorf("a picture for a game got %v after %s", err, took)
	}
}

// A chat whose Ollama goes while it writes, or isn't there any more, says so in words: it showed "unexpected
// EOF", and Post "http://127.0.0.1:11434/api/chat": dial tcp and so on.
func TestAnOllamaThatGoesIsToldInWords(t *testing.T) {
	written := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if written {
			_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":"Hel"},"done":false}` + "\n"))
			w.(http.Flusher).Flush()
		}
		panic(http.ErrAbortHandler) // the connection breaks off
	}))
	defer srv.Close()
	ask := func() string {
		_, err := NewOllamaClient(srv.URL).ChatStreamTurn(context.Background(), "small:8b", []ChatMessage{{Role: "user", Content: "hello"}}, chatTurn{}, func(string, string) {})
		if err == nil {
			t.Fatal("a reply that broke off counts as done")
		}
		return err.Error()
	}
	if got := ask(); got != "Ollama ended the reply early" {
		t.Errorf("gone while it wrote: %q", got)
	}
	written = false
	if got := ask(); got != "Ollama ended the reply early" {
		t.Errorf("gone before its first word: %q", got)
	}
	srv.Close()
	if got := ask(); got != "Ollama isn't running" {
		t.Errorf("not there: %q", got)
	}
}
