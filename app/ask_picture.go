package main

// Pictures in questions: a screenshot, or a picture the person copied, which they see before the model does. They're
// in memory alone, and gone with their question.

import (
	"net/http"
	"strconv"
	"sync"
)

type askPictures struct {
	mu   sync.Mutex
	open map[string][]byte
}

// askPicture keeps a PNG for a question (Ask.Picture) until done.
func (a *App) askPicture(png []byte) (id string, done func()) {
	p := &a.askPics
	id = randomID(16)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.open == nil {
		p.open = map[string][]byte{}
	}
	p.open[id] = png
	return id, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.open, id)
	}
}

func (a *App) askPictureRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/ask-picture/{id}", func(w http.ResponseWriter, r *http.Request) {
		a.askPics.mu.Lock()
		png := a.askPics.open[r.PathValue("id")]
		a.askPics.mu.Unlock()
		if png == nil {
			writeErr(w, http.StatusNotFound, "that question isn't open any more")
			return
		}
		h := w.Header()
		h.Set("Content-Type", "image/png")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Length", strconv.Itoa(len(png)))
		_, _ = w.Write(png)
	})
}
