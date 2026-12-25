package main

import (
	"net/http"
	"strings"
)

// eyesRoutes are what the page asks for about vision files: this computer's own models by their keys, and, on the
// host's page, other computers by their ids.
func (a *App) eyesRoutes(mux *http.ServeMux) {
	on := func(path string, do func(r *http.Request, model string, devices []string) error) {
		mux.HandleFunc("POST /api/eyes/"+path, func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Model   string   `json:"model"`
				Devices []string `json:"devices"`
			}
			if err := readJSON(r, &req, 1<<16); err != nil {
				writeErr(w, 400, "bad request")
				return
			}
			if err := do(r, strings.TrimSpace(req.Model), req.Devices); err != nil {
				writeErr(w, 409, sentence(capFirst(err.Error())))
				return
			}
			a.notifyPages()
			writeJSON(w, 200, map[string]bool{"ok": true})
		})
	}
	on("add", func(r *http.Request, model string, _ []string) error { // no model: every one that lacks its file
		if strings.HasPrefix(model, eyesOllama) {
			if err := a.ollama.wake(r.Context()); err != nil {
				return err
			}
		}
		_, err := a.eyes.Add(model, "")
		return err
	})
	on("stop", func(_ *http.Request, model string, _ []string) error {
		if model == "" || !a.eyes.Stop(model, "") {
			return errNoEyes
		}
		return nil
	})
	on("take", func(r *http.Request, model string, _ []string) error { return a.eyes.Take(r.Context(), model) })
	on("send", func(_ *http.Request, _ string, devices []string) error {
		h := a.hubHere()
		if h == nil {
			return errNotHost
		}
		n, err := h.OrderEyes(devices)
		signal1(a.node.beatNow) // its answer is what the page shows
		if n > 0 {
			return nil
		}
		return err
	})
	on("cancel", func(_ *http.Request, _ string, devices []string) error {
		if h := a.hubHere(); h != nil {
			h.CancelEyes(devices)
			signal1(a.node.beatNow)
			return nil
		}
		return errNotHost
	})
}
