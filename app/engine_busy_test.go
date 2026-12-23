package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// An engine that has written nothing for Chimera is asked what it's at before it's stopped: another program may
// be using its port. (Dec 23 2026: a program's long job on an engine was cut off after 20 minutes.)
func TestAnEngineAnotherProgramUsesIsntStoppedAsIdle(t *testing.T) {
	was := slotsWait
	slotsWait = 200 * time.Millisecond
	t.Cleanup(func() { slotsWait = was })
	var says atomic.Value // what /slots answers; "" is nothing at all
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/slots" {
			t.Errorf("asked for %s %s", r.Method, r.URL.Path)
		}
		asked.Add(1)
		switch s := says.Load().(string); {
		case s == "":
			<-r.Context().Done()
		case strings.HasPrefix(s, "["):
			_, _ = w.Write([]byte(s))
		default:
			http.Error(w, s, 501)
		}
	}))
	defer srv.Close()
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	m := a.engines
	long := time.Now().Add(-time.Hour)
	e := &engine{spec: EngineSpec{ID: "x", IdleMinutes: 20, Port: srv.Listener.Addr().(*net.TCPAddr).Port}, status: "ready", cmd: fakeCmd()}
	m.engines = map[string]*engine{"x": e}
	look := func(what, answer string, want bool) {
		t.Helper()
		e.lastUsed = long
		says.Store(answer)
		if got := m.inUse("x"); got != want {
			t.Errorf("%s: in use %v, want %v", what, got, want)
		}
		if used := !e.lastUsed.Equal(long); used != want {
			t.Errorf("%s: counted as used %v, want %v", what, used, want)
		}
	}
	look("one that's idle", `[{"id":0,"is_processing":false},{"id":1,"is_processing":false}]`, false)
	look("one that writes for another program", `[{"id":0,"is_processing":false},{"id":1,"is_processing":true}]`, true)
	look("a server that doesn't say such a thing", "This server does not support slots endpoint.", false)
	// One that reads a long text answers when it's done with it; one that hangs never does.
	look("no answer", "", true)
	look("no answer again", "", true)
	look("no answer a third time", "", false)
	look("an answer", `[{"is_processing":true}]`, true)
	look("no answer after one", "", true)
	if n := asked.Load(); n != 8 {
		t.Errorf("asked %d times, want 8", n)
	}
	e.lastUsed, e.busy = long, 1
	says.Store(`[]`)
	if !m.inUse("x") {
		t.Error("a reply of Chimera's own began while it was asked")
	}
	if m.inUse("gone") {
		t.Error("an engine that isn't there is in use")
	}
	srv.Close()
	e.busy = 0
	look("a server that's gone", "x", false)
}

// A big model whose port another program had as it started has another one: it's asked there, not that program.
func TestABigModelIsAskedAtThePortItHas(t *testing.T) {
	a, _ := ssdApp(t)
	var asked atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/slots" {
			http.NotFound(w, r)
			return
		}
		asked.Add(1)
		_, _ = w.Write([]byte(`[{"is_processing":true}]`)) // at work, on something of its own
	}))
	defer other.Close()
	addSSD(a, ssdModel{ID: "m", Name: "Big One", First: writeFakeModel(t, filepath.Join(t.TempDir(), "m.gguf"), fakeModel{}), Port: other.Listener.Addr().(*net.TCPAddr).Port, Context: 32768})
	if final := talk(context.Background(), a, "m", "hello", "", newTalk()); final.Type != "done" {
		t.Fatalf("%+v", final)
	}
	if uses := a.engines.inUse("m"); uses || asked.Load() != 0 {
		t.Errorf("used by somebody: %v; the other program was asked %d times", uses, asked.Load())
	}
}
