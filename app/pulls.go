package main

// pulls.go: the models being downloaded into Ollama (Models → Browse, a name typed there, Help wanted), one after the
// other. They're Chimera's rather than the page's that asked: closing it, or opening it anew, ends none, and every
// window shows the same ones. Stop keeps what has come so far: Ollama goes on from there when the model is asked for
// again.

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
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

	running bool // run is at work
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
	if !p.running {
		p.running = true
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
			p.running = false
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
			end.Error = sentence(pullWords(err))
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

// pullWords is why a model's download failed, for the page. Ollama hands on what its own requests ran into, with links
// several lines long in it: the log has that.
func pullWords(err error) string {
	switch s := strings.ToLower(err.Error()); {
	case errors.As(err, new(*url.Error)), errors.Is(err, io.ErrUnexpectedEOF): // Chimera's request to Ollama
		return "Ollama stopped in the middle of it. Try again: it goes on from what it has."
	case strings.Contains(s, "no space left on device"), strings.Contains(s, "not enough space on the disk"):
		return "The disk is full. Make some room and try again: it goes on from what it has."
	case strings.HasSuffix(s, "manifest: file does not exist"):
		return "There's no model of that name to download. Look it up on ollama.com."
	case pullNoWay.MatchString(s):
		from := "Ollama's library"
		if strings.Contains(s, "://huggingface.co") || strings.Contains(s, "://hf.co") {
			from = "Hugging Face"
		}
		return from + " can't be reached from this computer now. Try again once it's on the internet: it goes on from what it has."
	}
	return err.Error()
}

var pullNoWay = regexp.MustCompile(`(dial|read) tcp|tls handshake timeout|timeout exceeded while|: (unexpected )?eof$`)

// follow tells who asked for a download how it goes, to its end: a page from before 1.3.0, left open since, or a
// script made for one. Today's page has the list.
func (p *modelPulls) follow(w http.ResponseWriter, r *http.Request, model string) {
	fl, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(200)
	tell := func(ev map[string]any) {
		writeSSE(w, "", ev)
		if fl != nil {
			fl.Flush()
		}
	}
	var id int64
	for {
		v := p.View()
		i := slices.IndexFunc(v.Now, func(m PullView) bool { return normModel(m.Model) == normModel(model) && (id == 0 || m.ID == id) })
		if i < 0 {
			end := map[string]any{"type": "done"}
			if j := slices.IndexFunc(v.Ended, func(e PullEnd) bool { return e.ID == id }); id != 0 && j >= 0 {
				if e := v.Ended[j]; e.Error != "" {
					end = map[string]any{"type": "error", "error": e.Error}
				} else if e.Stopped {
					end = map[string]any{"type": "error", "error": "its download was stopped"}
				}
			}
			tell(end)
			return
		}
		m := v.Now[i]
		id = m.ID
		tell(map[string]any{"type": "progress", "status": m.Status, "completed": m.Done, "total": m.Total})
		select {
		case <-r.Context().Done():
			return // it goes on without them
		case <-p.app.quit:
			return
		case <-time.After(pullsPace):
		}
	}
}

// pullRoutes are the page's: {"model": "qwen3:8b"} to download it, and to stop that. The page says it goes by the
// list; whoever doesn't hears how it goes (follow).
func (a *App) pullRoutes(mux *http.ServeMux) {
	read := func(w http.ResponseWriter, r *http.Request) (model string, list bool) {
		var req struct {
			Model string `json:"model"`
			List  bool   `json:"list"`
		}
		if err := readJSON(r, &req, 4096); err != nil || strings.TrimSpace(req.Model) == "" {
			writeErr(w, 400, "which model?")
			return "", false
		}
		return strings.TrimSpace(req.Model), req.List
	}
	mux.HandleFunc("POST /api/ollama/pull", func(w http.ResponseWriter, r *http.Request) {
		model, list := read(w, r)
		if model == "" {
			return
		}
		if err := a.ollama.wake(r.Context()); err != nil {
			writeErr(w, 409, offWords(err, "Ollama isn't running"))
			return
		}
		a.pulls.Add(model)
		a.notifyPages()
		if !list {
			a.pulls.follow(w, r, model)
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/ollama/pull/stop", func(w http.ResponseWriter, r *http.Request) {
		model, _ := read(w, r)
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
