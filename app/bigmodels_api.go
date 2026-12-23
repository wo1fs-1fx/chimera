package main

import (
	"context"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// The page's side of the big models (bigmodels.go).
func (a *App) bigModelRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/big-models/{id}/places", func(w http.ResponseWriter, r *http.Request) {
		need, places, err := a.bigs.places(r.Context(), r.PathValue("id"))
		if err != nil {
			writeErr(w, 404, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"need": need, "places": places})
	})
	mux.HandleFunc("POST /api/big-models/{id}/download", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			To string `json:"to"` // where the drive is mounted ("": this computer's own)
		}
		if err := readJSON(r, &req, 1<<12); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		if req.To != "" && !a.bigs.isPlace(r.Context(), req.To) {
			writeErr(w, 409, "That drive isn't plugged in any more.")
			return
		}
		if err := a.bigs.Download(r.PathValue("id"), req.To); err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/big-models/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		a.bigs.StopGetting(r.PathValue("id"))
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("DELETE /api/big-models/{id}", func(w http.ResponseWriter, r *http.Request) {
		gone, err := a.bigs.Remove(r.PathValue("id"))
		if err != nil {
			writeErr(w, 404, err.Error())
			return
		}
		writeJSON(w, 200, gone)
	})
	mux.HandleFunc("POST /api/big-models/{id}/uncopy", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Path string `json:"path"` // its first file there, as Drives has it
		}
		if err := readJSON(r, &req, 1<<14); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		freed, err := a.bigs.RemoveCopy(r.PathValue("id"), req.Path)
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, map[string]int64{"freed": freed})
	})
	mux.HandleFunc("POST /api/big-models/add", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Path   string `json:"path"`   // a model's file here, or a page on Hugging Face
			Build  string `json:"build"`  // which of the page's
			Anyway bool   `json:"anyway"` // though it would be too slow
		}
		if err := readJSON(r, &req, 1<<14); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		added, err := a.bigs.Add(r.Context(), req.Path, req.Build, req.Anyway)
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, added)
	})
	// The system's own dialog for a model's file, on the window when Chimera has one of its own.
	mux.HandleFunc("POST /api/pick-file", func(w http.ResponseWriter, r *http.Request) {
		const prompt = "A model's file: one that ends in .gguf"
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
		defer cancel()
		if path, ok := a.pickFileInWindow(ctx, prompt); ok {
			writeJSON(w, 200, map[string]string{"path": path})
			return
		}
		if runtime.GOOS != "darwin" {
			writeErr(w, 501, "Type the file's path instead.")
			return
		}
		out, err := exec.CommandContext(ctx, "osascript", "-e", `POSIX path of (choose file with prompt "`+prompt+`")`).Output()
		if err != nil {
			writeJSON(w, 200, map[string]string{"path": ""}) // cancelled
			return
		}
		writeJSON(w, 200, map[string]string{"path": strings.TrimSpace(string(out))})
	})
}
