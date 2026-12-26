package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The windows beside Chimera's own: a picture, or a chat's page, opened in one of its own on a Mac. They
// close with Chimera when it's brought up to date, so for as long as one was open an update waited, with
// nobody at the computer too: one left open in the afternoon held up an evening's update. Now the window
// program says which there are when it's asked whether it may close (update_window.go), and the new build has
// them opened again, each in its place. A page there begins anew, as those in a chat do. One that only
// another page knows (blob:) can't be opened again, and still holds an update up.

var besidePreviewsMax = 64 << 20 // of pages in all: more isn't written down

// besideWindow is one of them: its address from Chimera's own on, its place on the screen (none: it filled
// the screen), whether it was in the Dock, and its zoom.
type besideWindow struct {
	At   string  `json:"at"`
	X    float64 `json:"x,omitempty"`
	Y    float64 `json:"y,omitempty"`
	W    float64 `json:"w,omitempty"`
	H    float64 `json:"h,omitempty"`
	Dock bool    `json:"dock,omitempty"`
	Zoom float64 `json:"zoom,omitempty"`
}

// besideLeft is what's kept of them until the new build runs. A page's preview is there only in memory.
type besideLeft struct {
	Windows  []besideWindow          `json:"windows"`
	Previews map[string]previewAsNow `json:"previews,omitempty"`
}

type previewAsNow struct {
	HTML   string    `json:"html,omitempty"`
	File   string    `json:"file,omitempty"`
	Folder string    `json:"folder,omitempty"`
	At     time.Time `json:"at"`
}

func besideLeftIn(dir string) string { return filepath.Join(dir, "windows-beside.json") }

// previewAt is the preview an address shows, "" for anything else of Chimera's.
func previewAt(at string) string {
	rest, ok := strings.CutPrefix(at, "/preview/")
	if !ok {
		return ""
	}
	tok, _, _ := strings.Cut(rest, "/")
	return tok
}

// leaveBeside keeps the windows that were open beside Chimera's for the build that comes next.
func (a *App) leaveBeside(open []besideWindow) {
	path := besideLeftIn(a.dataDir)
	left := besideLeft{Previews: map[string]previewAsNow{}}
	size := 0
	for _, w := range open {
		if !strings.HasPrefix(w.At, "/") || strings.HasPrefix(w.At, "//") {
			continue
		}
		if tok := previewAt(w.At); tok != "" {
			pg := a.previews.get(tok)
			if pg == nil {
				continue // it's a day old: the page couldn't be loaded again here either
			}
			if size+len(pg.html) > besidePreviewsMax {
				continue
			}
			size += len(pg.html)
			left.Previews[tok] = previewAsNow{HTML: pg.html, File: pg.file, Folder: pg.folder, At: pg.at}
		}
		left.Windows = append(left.Windows, w)
	}
	if len(left.Windows) == 0 {
		_ = os.Remove(path)
		return
	}
	b, err := json.Marshal(left)
	if err == nil {
		err = writeFileAtomic(path, b)
	}
	if err != nil {
		log.Printf("the windows beside Chimera's can't be kept: %v", err)
	}
}

// takeBeside gives the windows that were open beside the last Chimera's, when that quit for an update, with
// their pages there again. While this build is still watched the file stays: should the one before come back,
// its window needs it too (update_swap.go).
func (a *App) takeBeside(updated bool) []besideWindow {
	path := besideLeftIn(a.dataDir)
	st, err := os.Stat(path)
	if err != nil {
		return nil
	}
	var left besideLeft
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &left) != nil || time.Since(st.ModTime()) > windowLeftFor {
		updated = false
	}
	if !updated || !a.updates.watched() {
		_ = os.Remove(path)
	}
	if !updated {
		return nil
	}
	for tok, pg := range left.Previews {
		a.previews.again(tok, &previewPage{html: pg.HTML, file: pg.File, folder: pg.Folder, at: pg.At})
	}
	return left.Windows
}
