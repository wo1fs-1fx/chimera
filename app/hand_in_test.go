package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// handInRig is a hub with a step that runs on another computer, and a line between them that a test can spoil.
type handInRig struct {
	hub  *Hub
	step *hubStep
	out  *relay
	c    *HubClient
	line func(w http.ResponseWriter, r *http.Request, on http.Handler) // nil: a good one
	mu   sync.Mutex
}

func newHandInRig(t *testing.T) *handInRig {
	t.Helper()
	pause, alive := handInPause, handInAlive
	handInPause, handInAlive = time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() { handInPause, handInAlive = pause, alive })
	r := &handInRig{hub: helperTestHub(t)}
	d := lender("dev2", "FX2", "Alex", midM)
	r.step = &hubStep{ID: "s1", Status: "assigned", Assigned: d.ID, Kind: "chat", Created: time.Now(), LastProgress: time.Now(), RequesterID: "dev1", RequesterOwner: "Alex"}
	r.hub.mu.Lock()
	r.hub.st.Devices = map[string]*hubDevice{d.ID: d}
	r.hub.tokens = map[string]string{"tok": d.ID}
	r.hub.steps = map[string]*hubStep{"s1": r.step}
	r.hub.mu.Unlock()
	routes := r.hub.routes()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		line := r.line
		r.mu.Unlock()
		if line == nil {
			routes.ServeHTTP(w, req)
			return
		}
		line(w, req, routes)
	}))
	t.Cleanup(srv.Close)
	c, err := NewHubClient(addrOf(srv), "tok")
	if err != nil {
		t.Fatal(err)
	}
	r.c, r.out = c, &relay{c: c, id: "s1"}
	return r
}

// dropLine ends a connection without an answer.
func dropLine(w http.ResponseWriter) {
	if c, _, err := http.NewResponseController(w).Hijack(); err == nil {
		c.Close()
	}
}

func (r *handInRig) has() (words, thinking, status string) {
	r.hub.mu.Lock()
	defer r.hub.mu.Unlock()
	return r.step.Text.String(), r.step.Thinking.String(), r.step.Status
}

// Words the hub got, and whose answer was lost, are sent again and stand in the reply once.
func TestWordsWhoseAnswerIsLostStandOnce(t *testing.T) {
	r := newHandInRig(t)
	var n atomic.Int32
	r.line = func(w http.ResponseWriter, req *http.Request, on http.Handler) {
		if n.Add(1)%3 != 0 { // two in three reach the hub, and nothing comes back
			on.ServeHTTP(httptest.NewRecorder(), req)
			dropLine(w)
			return
		}
		on.ServeHTTP(w, req)
	}
	words, thinking := "\uFFFDne: ", ""
	r.out.add("\xffne: ", "") // half a letter, as a model may write one
	r.out.post()
	for i, w := range strings.SplitAfter("Eine Tür, 作品 and a 🦊: every word of it stands there once, whatever the line does. ", " ") {
		words += w
		if i < 5 {
			thinking += "hm " + w
			r.out.add(w, "hm "+w)
		} else {
			r.out.add(w, "")
		}
		r.out.post()
	}
	if err := r.c.handIn("s1", ChatStats{EvalCount: 12}, nil, r.out); err != nil {
		if _, _, status := r.has(); status != "done" { // its answer was lost, and the next try was told that the step is over
			t.Errorf("handing it in: %v", err)
		}
	}
	got, gotT, status := r.has()
	if got != words || gotT != thinking || status != "done" {
		t.Errorf("the hub has\n%q\n%q (%s), want\n%q\n%q", got, gotT, status, words, thinking)
	}
}

// The end of a reply is tried again: one without its last words had counted as whole.
func TestTheLastWordsGetThrough(t *testing.T) {
	r := newHandInRig(t)
	r.out.add("The first words", "")
	r.out.post()
	var lost atomic.Int32
	r.line = func(w http.ResponseWriter, req *http.Request, on http.Handler) {
		if lost.Add(1)%3 != 0 { // two tries of each don't arrive
			_, _ = io.Copy(io.Discard, req.Body)
			dropLine(w)
			return
		}
		on.ServeHTTP(w, req)
	}
	r.out.add(" and the last ones.", "")
	if err := r.c.handIn("s1", ChatStats{EvalCount: 7}, nil, r.out); err != nil {
		t.Errorf("handing it in: %v", err)
	}
	if got, _, status := r.has(); got != "The first words and the last ones." || status != "done" {
		t.Errorf("the hub has %q (%s)", got, status)
	}
}

// A step isn't said to be done while its last words are still on their way: a reply that ended in the middle, or a
// tool's answer with nothing in it, had passed as whole.
func TestAStepIsNotDoneWithoutItsLastWords(t *testing.T) {
	r := newHandInRig(t)
	r.step.Kind, r.step.Status = "run_plugin", "running" // a tool that answers in words, and makes a file too
	var done, no atomic.Int32
	var never atomic.Bool
	r.line = func(w http.ResponseWriter, req *http.Request, on http.Handler) { // the first three words don't arrive, or none
		if strings.HasSuffix(req.URL.Path, "/complete") {
			done.Add(1)
		} else if n := no.Add(1); never.Load() || n < 4 {
			_, _ = io.Copy(io.Discard, req.Body)
			dropLine(w)
			return
		}
		on.ServeHTTP(w, req)
	}
	never.Store(true)
	r.out.add("High tide is at 16:42.", "")
	if err := r.c.handIn("s1", ChatStats{}, nil, r.out); err == nil || done.Load() != 0 {
		t.Errorf("with a line that never lets them through: %v, said to be done %d times", err, done.Load())
	}
	no.Store(0)
	never.Store(false)
	if err := r.c.handIn("s1", ChatStats{}, []StepFile{{Name: "tides.txt", MIME: "text/plain", Bytes: 5, Data: []byte("16:42")}}, r.out); err != nil || done.Load() != 1 {
		t.Errorf("once it does: %v, said to be done %d times", err, done.Load())
	}
	if got, _, status := r.has(); got != "High tide is at 16:42." || status != "done" {
		t.Errorf("the hub has %q (%s)", got, status)
	}
	// A hub for which the step is over takes no more words, and isn't sent them twice.
	no.Store(3)
	late := &relay{c: r.c, id: "s1"}
	late.add("And one more thing.", "")
	_ = r.c.handIn("s1", ChatStats{}, nil, late)
	if got, _, _ := r.has(); no.Load() != 4 || got != "High tide is at 16:42." {
		t.Errorf("a step that's over: sent %d times, the hub has %q", no.Load()-3, got)
	}
}

// A big file takes its time to arrive: the hub hears meanwhile that its computer is at it, and doesn't have it made again.
// What the hub says no to isn't sent again.
func TestABigFileOnItsWay(t *testing.T) {
	r := newHandInRig(t)
	r.step.Kind, r.step.Status = "run_plugin", "running"
	var alive, tries atomic.Int32
	r.line = func(w http.ResponseWriter, req *http.Request, on http.Handler) {
		if strings.HasSuffix(req.URL.Path, "/progress") {
			alive.Add(1)
		} else {
			tries.Add(1)
			time.Sleep(300 * time.Millisecond)
		}
		on.ServeHTTP(w, req)
	}
	data := make([]byte, 2<<20)
	if err := r.c.handIn("s1", ChatStats{}, []StepFile{{Name: "scene.glb", MIME: "model/gltf-binary", Bytes: len(data), Data: data}}, r.out); err != nil {
		t.Fatal(err)
	}
	if _, _, status := r.has(); status != "done" || alive.Load() < 3 || tries.Load() != 1 {
		t.Errorf("%s; the hub heard from it %d times in %d tries", status, alive.Load(), tries.Load())
	}
	tries.Store(0)
	if err := r.c.handIn("s1", ChatStats{}, nil, r.out); err == nil || tries.Load() != 1 {
		t.Errorf("a step that's over: %v after %d tries", err, tries.Load())
	}
}

// A computer on an older version sends its words as it did, and what it sends is taken as it comes.
func TestAnOlderComputersWordsAreTakenAsTheyCome(t *testing.T) {
	r := newHandInRig(t)
	for range 2 {
		if _, err := r.c.Report(t.Context(), "s1", progressReq{Content: "ha "}); err != nil {
			t.Fatal(err)
		}
	}
	if got, _, _ := r.has(); got != "ha ha " {
		t.Errorf("the hub has %q", got)
	}
}

// The biggest file a Head may give back reaches the one who asked for it.
func TestTheBiggestFileOfAHeadArrives(t *testing.T) {
	made := bytes.Repeat([]byte{'x', 0, 200}, pluginFileMax/3)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, ev := range []hubEvent{{Type: "file", File: &StepFile{Name: "castle.glb", MIME: "model/gltf-binary", Bytes: len(made), Data: made}}, {Type: "done"}} {
			b, _ := json.Marshal(ev)
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
	}))
	defer srv.Close()
	c, err := NewHubClient(srv.URL, "t")
	if err != nil {
		t.Fatal(err)
	}
	var got []byte
	done := false
	err = c.Events(context.Background(), "s1", func(ev hubEvent) bool {
		if ev.File != nil {
			got = ev.File.Data
		}
		done = ev.Type == "done"
		return !done
	})
	if err != nil || !done || !bytes.Equal(got, made) {
		t.Errorf("%v; done %v; %d of %d bytes", err, done, len(got), len(made))
	}
}
