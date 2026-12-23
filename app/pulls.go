package main

// pulls.go: the models being downloaded into Ollama (Models → Browse, a name typed there, Help wanted), one after the
// other. They're Chimera's rather than the page's that asked: closing it, or opening it anew, ends none, and every
// window shows the same ones. Stop keeps what has come so far: Ollama goes on from there when the model is asked for
// again.

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// PullView is one of them, for the page.
type PullView struct {
	ID      int64  `json:"id"`
	Model   string `json:"model"`
	Waiting bool   `json:"waiting,omitempty"` // for the one before it
	Status  string `json:"status,omitempty"`  // Ollama's words, while there's no figure
	Done    int64  `json:"done,omitempty"`
	Total   int64  `json:"total,omitempty"`
}

// PullEnd is one that's over, for the windows that showed it.
type PullEnd struct {
	ID      int64  `json:"id"`
	Model   string `json:"model"`
	Error   string `json:"error,omitempty"`
	Stopped bool   `json:"stopped,omitempty"`
	at      time.Time
}

type PullsView struct {
	Now   []PullView `json:"now,omitempty"`
	Ended []PullEnd  `json:"ended,omitempty"`
}

type modelPull struct {
	PullView
	ctx    context.Context
	cancel context.CancelFunc
}

// modelPulls is the list: the first is under way.
type modelPulls struct {
	app *App

	mu    sync.Mutex
	next  int64
	list  []*modelPull
	ended []PullEnd
	shut  bool // Chimera is quitting
}

// How often the pages are told how far it is, and how long an end is kept for them.
var (
	pullsPace  = 500 * time.Millisecond
	pullsEnded = time.Hour // a window that isn't looked at says it once it is
)

func (p *modelPulls) View() (v PullsView) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, m := range p.list {
		m.Waiting = i > 0
		v.Now = append(v.Now, m.PullView)
	}
	for _, e := range p.ended {
		if time.Since(e.at) < pullsEnded {
			v.Ended = append(v.Ended, e)
		}
	}
	return v
}

// Add downloads a model once those before it are done, or says that it's on the list already.
func (p *modelPulls) Add(model string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.shut || slices.ContainsFunc(p.list, func(m *modelPull) bool { return normModel(m.Model) == normModel(model) }) {
		return
	}
	p.next = max(p.next+1, time.Now().UnixMilli()) // never one from before Chimera was opened again
	m := &modelPull{PullView: PullView{ID: p.next, Model: model}}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	p.list = append(p.list, m)
	if len(p.list) == 1 {
		go p.run()
	}
}

// Stop takes one off the list, and ends its download if that's under way.
func (p *modelPulls) Stop(model string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := slices.IndexFunc(p.list, func(m *modelPull) bool { return normModel(m.Model) == normModel(model) })
	if i < 0 {
		return false
	}
	p.list[i].cancel()
	if i > 0 { // the first one's end is seen to by run
		p.list = slices.Delete(p.list, i, i+1)
	}
	return true
}

func (p *modelPulls) StopAll() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.shut = true
	for _, m := range p.list {
		m.cancel()
	}
}

// run downloads what's on the list, until there's nothing on it.
func (p *modelPulls) run() {
	for {
		p.mu.Lock()
		if len(p.list) == 0 {
			p.mu.Unlock()
			return
		}
		m := p.list[0]
		p.mu.Unlock()
		p.app.notifyPages()

		err := p.pull(m)
		stopped := m.ctx.Err() != nil
		m.cancel()
		end := PullEnd{ID: m.ID, Model: m.Model, Stopped: stopped, at: time.Now()}
		switch {
		case stopped:
			log.Printf("the download of %s was stopped", m.Model)
		case err != nil:
			end.Error = sentence(err.Error())
			log.Printf("couldn't download %s: %v", m.Model, err)
		default:
			log.Printf("Pulled %s", m.Model)
			go p.app.tools.reprobeNotReady() // a Head may have waited for a model like it (room-3d wants one that reads pictures)
		}
		p.mu.Lock()
		p.list = slices.Delete(p.list, 0, 1)
		p.ended = slices.DeleteFunc(append(p.ended, end), func(e PullEnd) bool { return time.Since(e.at) > pullsEnded })
		p.mu.Unlock()
		p.app.ollama.Refresh()
		p.app.notifyPages()
	}
}

func (p *modelPulls) pull(m *modelPull) error {
	if err := m.ctx.Err(); err != nil {
		return err
	}
	defer p.app.underWay(m.Model + " is being downloaded")()
	if err := p.app.ollama.wake(m.ctx); err != nil {
		return errors.New(offWords(err, "Ollama isn't running"))
	}
	var told time.Time
	return p.app.ollama.Client().Pull(m.ctx, m.Model, func(at PullProgress) {
		p.mu.Lock()
		m.Status, m.Done, m.Total = at.Status, at.Completed, at.Total
		p.mu.Unlock()
		if time.Since(told) >= pullsPace {
			told = time.Now()
			p.app.notifyPages()
		}
	})
}

// pullRoutes are the page's: {"model": "qwen3:8b"} to download it, and to stop that.
func (a *App) pullRoutes(mux *http.ServeMux) {
	read := func(w http.ResponseWriter, r *http.Request) string {
		var req struct {
			Model string `json:"model"`
		}
		if err := readJSON(r, &req, 4096); err != nil || strings.TrimSpace(req.Model) == "" {
			writeErr(w, 400, "which model?")
			return ""
		}
		return strings.TrimSpace(req.Model)
	}
	mux.HandleFunc("POST /api/ollama/pull", func(w http.ResponseWriter, r *http.Request) {
		model := read(w, r)
		if model == "" {
			return
		}
		if err := a.ollama.wake(r.Context()); err != nil {
			writeErr(w, 409, offWords(err, "Ollama isn't running"))
			return
		}
		a.pulls.Add(model)
		a.notifyPages()
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/ollama/pull/stop", func(w http.ResponseWriter, r *http.Request) {
		model := read(w, r)
		if model == "" {
			return
		}
		if !a.pulls.Stop(model) {
			writeErr(w, 409, "That model isn't being downloaded now.")
			return
		}
		a.notifyPages()
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
}
