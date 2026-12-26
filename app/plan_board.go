package main

// plan_board.go: the drawing board a plan is changed on (plan-board/, opened by web/plans.js over the chat).
//
// The board is Excalidraw (MIT), packed by packaging/excalidraw into one script that loads nothing. Like a model's page and
// the 3D preview it runs as a sandbox on an origin of its own: it gets the plan from the chat's page, tells it what was
// drawn, and can reach neither Chimera nor the internet. What a person changed is worked out in the chat's own page.
//
// A drawing is kept with the reply its plan is in (SessionMessage.Drawing), so it's there when the board is opened again.

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
)

var (
	//go:embed plan-board/board.html
	planBoardHTML []byte
	//go:embed plan-board/board.js
	planBoardJS []byte
	//go:embed plan-board/excalidraw.js
	excalidrawJS []byte
	//go:embed plan-board/excalidraw.css
	excalidrawCSS []byte
	//go:embed plan-board/LICENSES.txt
	planBoardLicences []byte
)

const planBoardCSP = "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; font-src data:"

// planBoard is the board as one page: a page on an origin of its own can't load a script from Chimera's.
var planBoard = sync.OnceValues(func() (page []byte, tag string) {
	read, _ := webFS.ReadFile("web/plan-read.js")
	page = planBoardHTML
	for mark, part := range map[string][]byte{"/*excalidraw.css*/": excalidrawCSS, "/*excalidraw.js*/": excalidrawJS, "/*plan-read.js*/": read, "/*board.js*/": planBoardJS} {
		page = bytes.Replace(page, []byte(mark), part, 1)
	}
	sum := sha256.Sum256(page)
	return page, `"` + hex.EncodeToString(sum[:8]) + `"`
})

func servePlanBoard(w http.ResponseWriter, r *http.Request) {
	page, tag := planBoard()
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", planBoardCSP)
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", tag)
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(page)
}

func servePlanBoardLicences(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write(planBoardLicences)
}

const planDrawingMax = 2 << 20 // a drawing's size: forty steps take 60 KB, the rest is for what's drawn by hand

// PlanDrawing is a plan's drawing as it was left.
type PlanDrawing struct {
	Of       string          `json:"of"`       // the reply it was made from, as a short hash: another reply's drawing is of no use
	Elements json.RawMessage `json:"elements"` // Excalidraw's
}

// handlePlanDrawing keeps the drawing of a reply's plan, or drops it ({"elements": null}).
func (a *App) handlePlanDrawing(w http.ResponseWriter, r *http.Request) {
	var req PlanDrawing
	idx, err := strconv.Atoi(r.PathValue("index"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "no such message")
		return
	}
	if err := readJSON(r, &req, planDrawingMax); err != nil {
		writeErr(w, http.StatusBadRequest, "That drawing is too large to keep.")
		return
	}
	drop := len(req.Elements) == 0 || string(req.Elements) == "null"
	if !drop && (req.Elements[0] != '[' || len(req.Of) > 64) {
		writeErr(w, http.StatusBadRequest, "That isn't a drawing.")
		return
	}
	id := r.PathValue("id")
	if _, err := a.sessions.Get(id); err != nil {
		writeErr(w, http.StatusNotFound, "no such chat")
		return
	}
	found := false
	// Edit, not Update: a drawing leaves the chat where it is in the list.
	_, err = a.sessions.Edit(id, func(s *Session) {
		if idx < 0 || idx >= len(s.Messages) || s.Messages[idx].Role != "assistant" || s.Messages[idx].Status == "pending" {
			return
		}
		found = true
		if s.Messages[idx].Drawing = &req; drop {
			s.Messages[idx].Drawing = nil
		}
	})
	switch {
	case err != nil:
		writeErr(w, http.StatusInternalServerError, refusedWords(err))
	case !found:
		writeErr(w, http.StatusConflict, "That reply isn't there any more.")
	default:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}
