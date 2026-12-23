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
	windowLeaves  = 1500 * time.Millisecond
)

func (a *App) windowLeftPath() string { return filepath.Join(a.dataDir, "window-left.json") }

// quitsForNewer: Chimera is on its way out for a newer build of itself.
func (a *App) quitsForNewer() bool {
	select {
	case <-a.quit:
		return a.quitWhy == "update" || a.quitWhy == "newer"
	default:
		return false
	}
}

// ownWindow counts a window of Chimera's own window program while it listens.
func (a *App) ownWindow() (done func()) {
	f := &a.live
	f.own.Add(1)
	return func() {
		if a.quitsForNewer() {
			f.owed.Store(true)
		}
		f.own.Add(-1)
	}
}

// waitWindowLeaves gives Chimera's own window a moment to leave its words before everything ends. It takes a
// few hundredths of a second; a page that doesn't answer isn't waited for longer than d.
func (a *App) waitWindowLeaves(d time.Duration) {
	if !a.quitsForNewer() {
		return
	}
	f := &a.live
	for end := time.Now().Add(d); (f.own.Load() > 0 || f.owed.Load()) && !f.handed.Load() && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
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
	a.live.handed.Store(true)
	writeJSON(w, 200, map[string]bool{"kept": true})
}

// handleWindowTakes gives what the window before left, once; null when there's nothing.
func (a *App) handleWindowTakes(w http.ResponseWriter, r *http.Request) {
	path := a.windowLeftPath()
	var left json.RawMessage
	if st, err := os.Stat(path); err == nil {
		b, err := os.ReadFile(path)
		if err == nil && time.Since(st.ModTime()) < windowLeftFor && json.Valid(b) {
			left = b
		}
		_ = os.Remove(path)
	}
	writeJSON(w, 200, left)
}
