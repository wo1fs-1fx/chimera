package main

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// What a window leaves for the next one. On a Mac, Chimera's window is a program of its own that closes
// with it when Chimera is brought up to date, and the newer app opens a new one. The page hears that it's
// about to ("bye", live.go) and leaves what only it has here: a message half typed, the chat that was open
// and the place in it (liveLeft in web/live.js). The new window's page takes it, once, and puts it back.
// In a browser the page stays, and keeps this itself.

const (
	windowLeftMax = 8 << 20
	windowLeftFor = 10 * time.Minute // older than this it's from another time: nobody waits for it
)

func windowLeftIn(dir string) string { return filepath.Join(dir, "window-left.json") }

func (a *App) windowLeftPath() string { return windowLeftIn(a.dataDir) }

// quitsForNewer: Chimera is on its way out for a newer build of itself.
func (a *App) quitsForNewer() bool {
	select {
	case <-a.quit:
		return a.quitWhy == "update" || a.quitWhy == "newer"
	default:
		return false
	}
}

func (a *App) handleWindowLeaves(w http.ResponseWriter, r *http.Request) {
	if !a.quitsForNewer() {
		writeErr(w, http.StatusConflict, "Chimera isn't being brought up to date.")
		return
	}
	var left map[string]json.RawMessage
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, windowLeftMax))
	if err != nil || json.Unmarshal(b, &left) != nil || left == nil {
		writeErr(w, http.StatusBadRequest, "bad request")
		return
	}
	if err := writeFileAtomic(a.windowLeftPath(), b); err != nil {
		log.Printf("what the window leaves can't be kept: %v", err)
		writeErr(w, http.StatusInternalServerError, "it can't be kept")
		return
	}
	writeJSON(w, 200, map[string]bool{"kept": true})
}

// handleWindowTakes gives what the window before left, once; null when there's nothing. While a new build is
// still watched the file stays: should the one before come back, its window needs it too (update_swap.go).
func (a *App) handleWindowTakes(w http.ResponseWriter, r *http.Request) {
	path := a.windowLeftPath()
	var left json.RawMessage
	if st, err := os.Stat(path); err == nil && !a.windowTook.Swap(true) {
		b, err := os.ReadFile(path)
		if err == nil && time.Since(st.ModTime()) < windowLeftFor && json.Valid(b) {
			left = b
		}
		if left == nil || !a.updates.watched() {
			_ = os.Remove(path)
		}
	}
	writeJSON(w, 200, left)
}
