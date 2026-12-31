package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// silentGate is a stand-in Ollama that takes the question whether a tool should do something and never answers, as one whose
// queue stands still, or that loads a model for it.
func silentGate(t *testing.T) (url string, asked func() int) {
	o := newPicOllama(t)
	n := make(chan struct{}, 100)
	over := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/chat" {
			b, _ := io.ReadAll(r.Body)
			if strings.Contains(string(b), "Should this tool handle the request?") {
				n <- struct{}{}
				select {
				case <-r.Context().Done():
				case <-over:
				}
				return
			}
			r.Body = io.NopCloser(strings.NewReader(string(b)))
		}
		o.srv.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(func() { close(over); srv.Close() })
	return srv.URL, func() int { return len(n) }
}

// Dec 30 2026, 23:34: Ollama's queue stood still, and every message with Best available waited 45 seconds for the small model
// before anything else happened. All of a message's questions together now wait no longer than gateMost, and the words decide.
func TestNobodyWaitsLongForTheSmallModel(t *testing.T) {
	if gateMost > 8*time.Second {
		t.Errorf("a message may wait %s", gateMost)
	}
	was := gateMost
	gateMost = 400 * time.Millisecond
	t.Cleanup(func() { gateMost = was })
	url, asked := silentGate(t)
	a, _ := pictureApp(t, url)
	gateMeshes(a, 3)
	quick := func(what string, f func()) {
		t.Helper()
		if from := time.Now(); true {
			if f(); time.Since(from) > gateMost+2*time.Second {
				t.Errorf("%s took %s", what, time.Since(from))
			}
		}
	}
	quick("a plain request", func() {
		if c := a.headForText(t.Context(), "make a 3d game asset of a car", pluginScope{}); c == nil || c.ID != "a-mesh" {
			t.Errorf("a plain request went to %+v", c)
		}
	})
	quick("one that only names what's to be made", func() {
		if c := a.headForText(t.Context(), "make a 3d castle", pluginScope{}); c == nil || c.ID != "a-mesh" || c.Relevance >= headWordsSure {
			t.Errorf("a 3D castle went to %+v", c)
		}
	})
	quick("a vague one", func() {
		if c := a.headForText(t.Context(), "something in 3d would be nice", pluginScope{}); c != nil {
			t.Errorf("a vague one went to %s", c.Name)
		}
	})
	if asked() != 3 {
		t.Errorf("%d questions were asked, and each message has time for one", asked())
	}
	// One reply's questions share the time, whoever asks them: what's done with the picture above, then what the words want.
	gen := &generation{id: "g"}
	ctx := gen.gateTime(t.Context())
	quick("both kinds of question", func() {
		if c := a.headForEdit(ctx, "make a 3d mesh of it", "image/png", pluginScope{}, true); c != nil {
			t.Errorf("a change went to %s without an answer", c.Name)
		}
		a.headForText(gen.gateTime(context.Background()), "make a 3d mesh of it", pluginScope{})
	})
	if asked() != 4 {
		t.Errorf("%d questions by now: the second kind had no time left", asked())
	}
	// Whoever stops the reply meanwhile gets no tool.
	stopped, stop := context.WithCancel(t.Context())
	time.AfterFunc(50*time.Millisecond, stop)
	if c := a.headForText(stopped, "make a 3d game asset of a car", pluginScope{}); c != nil {
		t.Errorf("a stopped message went to %s", c.Name)
	}
}
