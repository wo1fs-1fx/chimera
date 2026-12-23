package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// When the network's host is started again while a reply is written elsewhere, the reply says so at once. It
// used to go on as if it were being written for 21 seconds, and then say "unknown step". What Chimera tries
// again itself (a long task's step, a job, a picture for a game) waits until the computers can be back.
func TestAReplyLostWithItsHostSaysSoAtOnce(t *testing.T) {
	var asked atomic.Int32
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch {
		case q.URL.Path == "/v1/steps":
			writeJSON(w, 200, map[string]string{"id": fmt.Sprintf("s%d", asked.Add(1))})
		case strings.HasSuffix(q.URL.Path, "/s6/events"):
			writeSSE(w, "", hubEvent{Type: "delta", Content: "The guide."})
			writeSSE(w, "", hubEvent{Type: "done", Stats: &ChatStats{}})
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
	// A long task's combine that's lost once is asked for again, and what was written of it goes.
	asked.Store(4)
	words := ""
	ev := r.app.runPrompt(context.Background(), submitReq{TaskWork: true, Messages: []ChatMessage{{Role: "user", Content: "hello"}}}, func(ev genEvent) {
		if ev.Type == "delta" || ev.Type == "requeued" {
			words += ev.Type + " " + ev.Content + ";"
		}
	}, nil)
	if ev.Type != "done" || words != "requeued ;delta The guide.;" {
		t.Errorf("a long task's combine ended %q (%q) with %q", ev.Type, ev.Error, words)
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

// A connection that breaks off is told in words too, without the address it was asked at.
func TestABrokenConnectionIsToldInWords(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { panic(http.ErrAbortHandler) }))
	defer srv.Close()
	_, err := http.Get(srv.URL + "/v1/steps/one/events")
	for _, err := range []error{err, io.ErrUnexpectedEOF, &net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET}} {
		if got := friendlyNetErr(err, "the hub"); got != "The connection to the hub broke off." {
			t.Errorf("%v is told as %q", err, got)
		}
	}
}

// A message sent the moment Chimera is open waits for it to find out what this computer is: until then every
// model looks too big, and the chat said that no model here fits.
func TestAChatWaitsForTheHardwareCheck(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, slowOllama(t).URL)
	a.ollama.check()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	done := make(chan genEvent, 1)
	go func() {
		done <- a.runLocalPrompt(ctx, submitReq{Messages: []ChatMessage{{Role: "user", Content: "hello"}}}, "", func(ev genEvent) {
			if ev.Type == "delta" {
				stop()
			}
		})
	}()
	select {
	case ev := <-done:
		t.Fatalf("before the check: %q, %q", ev.Type, ev.Error)
	case <-time.After(300 * time.Millisecond):
	}
	a.sysMu.Lock()
	a.sys = roomySys
	a.sysMu.Unlock()
	select {
	case ev := <-done:
		if ev.Type != "cancelled" {
			t.Errorf("after it: %q, %q", ev.Type, ev.Error)
		}
	case <-time.After(5 * time.Second):
		t.Error("the check is done, and it still waits")
	}
}
