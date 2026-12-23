package main

// Undo for organize_files (engine_tools_files.go): what each call did is kept, the newest twenty, in Chimera's
// data folder, and the Undo button under the call puts it back, last change first. Each thing is looked at first:
// what has been changed since, is gone, or whose old place is taken now is left as it is and told.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const undoKept = 20

// doneStep is one change as it was made.
type doneStep struct {
	Do    string    `json:"do"` // move, copy, trash, folder, zip or unzip
	From  string    `json:"from,omitempty"`
	To    string    `json:"to,omitempty"` // where it is now; of what's in the Trash, there ("" where that isn't known)
	Dir   bool      `json:"dir,omitempty"`
	Way   bool      `json:"way,omitempty"`   // a folder made for the others, which nobody counts
	Was   bool      `json:"was,omitempty"`   // unzip: into a folder that was there, with nothing in it
	Files int       `json:"files,omitempty"` // what was made, as it was: to see whether it has changed since
	Bytes int64     `json:"bytes,omitempty"`
	At    time.Time `json:"at"`
}

// fileUndo is what one call did.
type fileUndo struct {
	ID    string     `json:"id"`
	Chat  string     `json:"chat,omitempty"`
	At    time.Time  `json:"at"`
	Words string     `json:"words"` // "Moved 30 and renamed 5"
	Steps []doneStep `json:"steps"`
	Gone  time.Time  `json:"undone,omitzero"` // when it was undone
}

// undoStore is the file they're kept in.
type undoStore struct{ path string }

var undoMu sync.Mutex // one at a time reads, writes and undoes them

func (a *App) undos() *undoStore { return &undoStore{filepath.Join(a.dataDir, "file-undo.json")} }

func (s *undoStore) loadLocked() (list []fileUndo) {
	if b, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(b, &list)
	}
	return list
}

// keep saves what a call has done so far: again and again while it's at it, so a crash loses little.
func (s *undoStore) keep(u fileUndo) error {
	undoMu.Lock()
	defer undoMu.Unlock()
	list := s.loadLocked()
	if i := slices.IndexFunc(list, func(x fileUndo) bool { return x.ID == u.ID }); i >= 0 {
		list[i] = u
	} else {
		list = append(list, u)
	}
	b, err := json.Marshal(list[max(len(list)-undoKept, 0):])
	if err != nil {
		return err
	}
	return writeFileAtomic(s.path, b)
}

// newest is a chat's newest one that isn't undone yet.
func (s *undoStore) newest(chat string) fileUndo {
	undoMu.Lock()
	defer undoMu.Unlock()
	list := s.loadLocked()
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].Chat == chat && list[i].Gone.IsZero() {
			return list[i]
		}
	}
	return fileUndo{}
}

// state is what the page asks: which can still be undone, and which are.
func (s *undoStore) state() (open, gone []string) {
	undoMu.Lock()
	defer undoMu.Unlock()
	for _, u := range s.loadLocked() {
		if u.Gone.IsZero() {
			open = append(open, u.ID)
		} else {
			gone = append(gone, u.ID)
		}
	}
	return open, gone
}

// undone is how an undo went.
type undone struct {
	Back int      // things put back
	Not  []string // what wasn't, and why
}

func (u undone) words() string {
	out := "Nothing was put back"
	if u.Back > 0 {
		out = "Put back " + countOf(u.Back, "thing", "things")
	}
	if len(u.Not) == 0 {
		return out + "."
	}
	out += ". Not put back: "
	for i, n := range u.Not[:min(len(u.Not), 5)] {
		if i > 0 {
			out += "; "
		}
		out += n
	}
	if more := len(u.Not) - 5; more > 0 {
		out += fmt.Sprintf("; and %d more", more)
	}
	return out + "."
}

// undo puts back what one call did.
func (s *undoStore) undo(ctx context.Context, id string) (undone, error) {
	undoMu.Lock()
	defer undoMu.Unlock()
	list := s.loadLocked()
	i := slices.IndexFunc(list, func(x fileUndo) bool { return x.ID == id })
	if i < 0 {
		return undone{}, fmt.Errorf("That can't be undone any more: Chimera keeps the last %d.", undoKept)
	}
	if !list[i].Gone.IsZero() {
		return undone{}, errors.New("That's undone already.")
	}
	var out undone
	steps := list[i].Steps
	for k := len(steps) - 1; k >= 0; k-- {
		back, err := undoStep(ctx, filepath.Dir(s.path), steps[k])
		switch {
		case err != nil:
			out.Not = append(out.Not, fmt.Sprintf("%s (%s)", tellPath(firstNonEmpty(steps[k].From, steps[k].To)), err))
		case back:
			out.Back++
		}
	}
	slices.Reverse(out.Not)
	if out.Back == 0 && len(out.Not) > 0 { // nothing was, so it can be tried again once what's in the way has gone
		return out, nil
	}
	list[i].Gone = time.Now()
	b, err := json.Marshal(list)
	if err == nil {
		err = writeFileAtomic(s.path, b)
	}
	if err != nil {
		return out, nil // it's done, and only its note isn't
	}
	return out, nil
}

// undoStep takes one change back. back: something was put back (a folder that's left isn't counted).
func undoStep(ctx context.Context, dataDir string, d doneStep) (back bool, err error) {
	there := func(p string) bool { _, err := os.Lstat(p); return err == nil }
	same := func() error { // what was made is as it was made
		if !there(d.To) {
			return errors.New("it isn't there any more")
		}
		t, _ := lookOver(ctx, d.To, nil)
		if !t.whole || t.files != d.Files || t.bytes != d.Bytes || t.newest.After(d.At.Add(2*time.Second)) {
			return errors.New("it's been changed since")
		}
		return nil
	}
	switch d.Do {
	case "folder": // only while nothing is in it
		if !there(d.To) {
			return false, nil
		}
		if es, err := os.ReadDir(d.To); err != nil || len(es) > 1 || len(es) == 1 && es[0].Name() != ".DS_Store" {
			return false, errors.New("there's something in the folder now")
		}
		os.Remove(filepath.Join(d.To, ".DS_Store"))
		return !d.Way, os.Remove(d.To)
	case "copy", "zip", "unzip":
		if err := same(); err != nil {
			return false, err
		}
		to, err := putInTrash(ctx, d.To)
		if err != nil {
			return false, err
		}
		webMoved(dataDir, "trash", d.To, to, nil)
		if d.Was {
			_ = os.Mkdir(d.To, 0o755)
		}
		return true, nil
	case "trash":
		if there(d.From) {
			return false, errors.New("something has its name now")
		}
		if err := os.MkdirAll(filepath.Dir(d.From), 0o755); err != nil {
			return false, errors.New(osWords(err))
		}
		if err := fromTrash(d.To, d.From); err != nil {
			return false, plainly(err)
		}
		webMoved(dataDir, "move", d.To, d.From, nil)
		return true, nil
	}
	if !there(d.To) {
		return false, errors.New("it isn't there any more")
	}
	if there(d.From) {
		if a, e1 := os.Lstat(d.From); e1 == nil {
			if b, e2 := os.Lstat(d.To); e2 != nil || !os.SameFile(a, b) {
				return false, errors.New("something has its old name now")
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(d.From), 0o755); err != nil {
		return false, errors.New(osWords(err))
	}
	if err := moveThing(ctx, d.To, d.From); err != nil {
		return false, plainly(err)
	}
	webMoved(dataDir, "move", d.To, d.From, nil)
	return true, nil
}

// plainly is an error in words, whoever gave it.
func plainly(err error) error {
	var pe *os.PathError
	var le *os.LinkError
	if errors.As(err, &pe) || errors.As(err, &le) || errors.Is(err, os.ErrExist) {
		return errors.New(osWords(err))
	}
	return err
}

func (a *App) filesRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/files-undo", func(w http.ResponseWriter, r *http.Request) {
		open, gone := a.undos().state()
		writeJSON(w, 200, map[string][]string{"open": open, "undone": gone})
	})
	mux.HandleFunc("POST /api/files-undo", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID string `json:"id"`
		}
		if err := readJSON(r, &req, 1<<10); err != nil || req.ID == "" {
			writeErr(w, 400, "which one?")
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 30*time.Minute) // a window closed in the middle doesn't leave it half done
		defer cancel()
		defer a.underWay("files are being put back where they were")()
		u, err := a.undos().undo(ctx, req.ID)
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		a.logAction(action{Tool: "undo", What: u.words(), Answer: "the person"})
		a.changed(revUndos)
		writeJSON(w, 200, map[string]any{"words": u.words(), "back": u.Back, "left": len(u.Not)})
	})
}
