package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// shelf.go: the assets made before (assets.go), kept in <data>/shelf so a later game can
// use them again without waiting. A model is told what's there and asks for one by its
// shelf id.

const (
	shelfMax     = 500      // items (one scene brings twenty: assets_scene.go); the least used, oldest go first
	shelfListed  = 30       // items a model is told about
	shelfFileMax = 64 << 20 // a file kept
)

type shelfItem struct {
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	Kind  string     `json:"kind"`
	Look  string     `json:"look"`
	Size  float64    `json:"size,omitempty"`
	Facts assetFacts `json:"facts"`
	// Warning is what was said about it when it was made (not looked at, say), said again when reused.
	Warning string `json:"warning,omitempty"`
	// Rig is what's off with a character's rig, measured in its file (assets_rig.go); nil for one from before that was
	// measured (measureRigs), and for whatever has none.
	Rig   *string   `json:"rig,omitempty"`
	File  string    `json:"file"`            // in the shelf folder
	Thumb string    `json:"thumb,omitempty"` // the picture it was made from
	Also  []string  `json:"also,omitempty"`  // the ends of the files that go with it, which lie beside it (a surface's relief and roughness)
	Of    string    `json:"of,omitempty"`    // the material a thing is covered with, or that a surface was made to cover things with (assets_covered.go)
	Bytes int       `json:"bytes"`
	Made  time.Time `json:"made"`
	Used  time.Time `json:"used"`
	Uses  int       `json:"uses"`
}

type Shelf struct {
	dir   string
	mu    sync.Mutex
	items []shelfItem
	read  bool
	revs  *revs // tells the open windows (revs.go)

	measuring atomic.Bool // measureRigs is at it
}

func newShelf(dataDir string) *Shelf { return &Shelf{dir: filepath.Join(dataDir, "shelf")} }

func (s *Shelf) loadLocked() {
	if s.read {
		return
	}
	s.read = true
	var items []shelfItem
	readKept(filepath.Join(s.dir, "shelf.json"), &items)
	for _, it := range items {
		if it.ID != "" && filepath.Base(it.File) == it.File && it.File != "" {
			s.items = append(s.items, it)
		}
	}
}

func (s *Shelf) saveLocked() error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s.items, "", " ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.dir, ".shelf.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	s.revs.bump(revShelf)
	return renameOver(tmp, filepath.Join(s.dir, "shelf.json"))
}

func lookKey(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.Trim(s, " .!"))), " ")
}

// Add keeps a made asset. One of the same kind and look replaces the one before.
func (s *Shelf) Add(m assetMade) (shelfItem, error) {
	if len(m.Data) == 0 || len(m.Data) > shelfFileMax {
		return shelfItem{}, errors.New("it's too large for the shelf")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	ext := ".glb"
	switch m.MIME {
	case "image/png":
		ext = ".png"
	case "image/jpeg":
		ext = ".jpg"
	}
	it := shelfItem{ID: m.Name + "-" + randomID(3), Name: m.Name, Kind: m.Kind, Look: m.Look, Size: m.Size, Facts: m.Facts,
		Warning: m.Warning, Of: m.Of, Bytes: len(m.Data), Made: time.Now(), Used: time.Now()}
	if m.Kind == kindCharacter {
		off := rigTrouble(m.Data)
		it.Rig = &off
	}
	it.File = it.ID + ext
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return it, err
	}
	if err := os.WriteFile(filepath.Join(s.dir, it.File), m.Data, 0o600); err != nil {
		return it, err
	}
	for _, f := range m.Also {
		if err := os.WriteFile(filepath.Join(s.dir, it.ID+f.End), f.Data, 0o600); err != nil {
			return it, err
		}
		it.Also = append(it.Also, f.End)
	}
	if len(m.Picture) > 0 && m.MIME != "image/png" && !isSurface(m.Kind) {
		it.Thumb = it.ID + "-from.png"
		if err := os.WriteFile(filepath.Join(s.dir, it.Thumb), m.Picture, 0o600); err != nil {
			it.Thumb = ""
		}
	}
	s.items = slices.DeleteFunc(s.items, func(o shelfItem) bool {
		same := o.Kind == it.Kind && lookKey(o.Look) == lookKey(it.Look) && strings.EqualFold(o.Of, it.Of)
		if same {
			s.removeFiles(o)
		}
		return same
	})
	s.items = append(s.items, it)
	for len(s.items) > shelfMax {
		old := 0
		for i, o := range s.items {
			if o.Uses < s.items[old].Uses || o.Uses == s.items[old].Uses && o.Used.Before(s.items[old].Used) {
				old = i
			}
		}
		s.removeFiles(s.items[old])
		s.items = slices.Delete(s.items, old, old+1)
	}
	return it, s.saveLocked()
}

func (s *Shelf) removeFiles(it shelfItem) {
	files := []string{it.File, it.Thumb}
	for _, end := range it.Also {
		files = append(files, it.ID+end)
	}
	for _, f := range files {
		if f != "" && filepath.Base(f) == f {
			_ = os.Remove(filepath.Join(s.dir, f))
		}
	}
}

// List is the shelf, newest first.
func (s *Shelf) List() []shelfItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	out := slices.Clone(s.items)
	slices.SortStableFunc(out, func(a, b shelfItem) int { return b.Made.Compare(a.Made) })
	return out
}

func (s *Shelf) Get(id string) (shelfItem, bool) {
	for _, it := range s.List() {
		if it.ID == id {
			return it, true
		}
	}
	return shelfItem{}, false
}

// Find is the shelf item an ask names. Only an id counts: the same look asked again
// without one means "make it again".
func (s *Shelf) Find(a assetAsk) (shelfItem, bool) {
	if a.Shelf == "" {
		return shelfItem{}, false
	}
	it, ok := s.Get(a.Shelf)
	if !ok || budgetClass(it.Kind) != budgetClass(a.Kind) {
		return shelfItem{}, false
	}
	return it, true
}

// Use reads an item's files for a game and counts the use.
func (s *Shelf) Use(it shelfItem) (data, thumb []byte, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	data, err = readPlainFile(filepath.Join(s.dir, it.File), shelfFileMax)
	if err != nil {
		return nil, nil, err
	}
	if it.Thumb != "" {
		thumb, _ = readPlainFile(filepath.Join(s.dir, it.Thumb), shelfFileMax)
	}
	for i := range s.items {
		if s.items[i].ID == it.ID {
			s.items[i].Uses++
			s.items[i].Used = time.Now()
		}
	}
	return data, thumb, s.saveLocked()
}

// shelfMIME is what one of the shelf's files is.
func shelfMIME(file string) string {
	switch filepath.Ext(file) {
	case ".png":
		return "image/png"
	case ".jpg":
		return "image/jpeg"
	}
	return "model/gltf-binary"
}

// told is how an item looks, for a list: with its material, where its words don't name that.
func (it shelfItem) told(most int) string {
	s := capRunes(it.Look, most)
	if it.Of != "" && !strings.Contains(strings.ToLower(s), strings.ToLower(it.Of)) {
		s += " (all of " + it.Of + ")"
	}
	return s
}

// offShelf is what a chat gets of an item: as it is, but a sky from before Dec 26 2026 is a strip, and is made into one of
// all directions first (assets_sky.go), and a model from before is marked to be drawn from outside (assets_skin.go).
func offShelf(a assetAsk, it shelfItem, data, thumb []byte, also ...assetFile) (m assetMade, err error) {
	m = assetMade{assetAsk: a, Data: data, MIME: shelfMIME(it.File), Picture: thumb, Facts: it.Facts, ShelfID: it.ID, Reused: true, Warning: it.Warning, Of: it.Of}
	m.Kind, m.Size = it.Kind, it.Size
	if m.Look == "" {
		m.Look = it.Look
	}
	switch {
	case m.Kind == kindSky && m.MIME == "image/png":
		m.Picture, m.MIME = data, "image/jpeg"
		m.Data, err = skyAround(data)
	case isSurface(m.Kind) && m.MIME == "image/png": // from before Dec 26 2026: a picture alone, whose edges don't meet
		m.MIME = "image/jpeg"
		m.Data, m.Also, m.Facts.Every, err = surfaceDrawn(data)
	case isSurface(m.Kind):
		m.Also = also
	case m.MIME == "model/gltf-binary":
		m.Data = oneSided(data)
		if it.Kind == kindCharacter && it.Rig == nil {
			it.rigIs(rigTrouble(data))
			m.Warning = it.Warning
		}
	}
	return m, err
}

// With reads the files that go with an item's own.
func (s *Shelf) With(it shelfItem) (also []assetFile, err error) {
	for _, end := range it.Also {
		b, err := readPlainFile(filepath.Join(s.dir, filepath.Base(it.ID+end)), shelfFileMax)
		if err != nil {
			return nil, err
		}
		also = append(also, assetFile{end, b})
	}
	return also, nil
}

func (s *Shelf) Remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	i := slices.IndexFunc(s.items, func(o shelfItem) bool { return o.ID == id })
	if i < 0 {
		return fs.ErrNotExist
	}
	s.removeFiles(s.items[i])
	s.items = slices.Delete(s.items, i, i+1)
	return s.saveLocked()
}

// Replace puts a model edited by hand in an item's place (edit3d.go), so later games get it, with its size
// and triangles measured again.
func (s *Shelf) Replace(id string, data []byte, size [3]float64, tris int) error {
	if len(data) == 0 || len(data) > shelfFileMax {
		return errors.New("it's too large for the shelf")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	i := slices.IndexFunc(s.items, func(o shelfItem) bool { return o.ID == id })
	if i < 0 {
		return fs.ErrNotExist
	}
	it := &s.items[i]
	tmp := filepath.Join(s.dir, "."+it.File+".tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(s.dir, it.File)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	it.Bytes = len(data)
	if it.Kind == kindCharacter {
		it.rigIs(rigTrouble(data))
	}
	if tris > 0 {
		it.Facts.Triangles = tris
	}
	if size != ([3]float64{}) && it.Kind != kindCharacter {
		it.Facts.Size = size
		switch { // as it was asked for: a plant's height, else the longest side
		case it.Size > 0 && it.Kind == kindPlant:
			it.Size = math.Round(size[1]*100) / 100
		case it.Size > 0:
			it.Size = math.Round(max(size[0], size[1], size[2])*100) / 100
		}
	}
	return s.saveLocked()
}

// Restore puts an item's file back with the record it had (Put back after an edit by hand, edit3d.go).
func (s *Shelf) Restore(id string, data []byte, size float64, facts assetFacts) error {
	if err := s.Replace(id, data, [3]float64{}, 0); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.items, func(o shelfItem) bool { return o.ID == id })
	if i < 0 {
		return fs.ErrNotExist
	}
	s.items[i].Size, s.items[i].Facts = size, facts
	return s.saveLocked()
}

// rigIs keeps what's off with an item's rig now, in its warning too, in the place of what was.
func (it *shelfItem) rigIs(off string) {
	if it.Rig != nil && *it.Rig != "" {
		it.Warning = strings.Join(strings.Fields(strings.Replace(it.Warning, *it.Rig, "", 1)), " ")
	}
	if it.Rig = &off; off != "" && !strings.Contains(it.Warning, off) {
		it.Warning = strings.TrimSpace(it.Warning + " " + off)
	}
}

// measureRigs measures the characters that came onto the shelf before rigs were: once each, a tenth of a second or less.
func (s *Shelf) measureRigs() {
	if !s.measuring.CompareAndSwap(false, true) {
		return
	}
	defer s.measuring.Store(false)
	found := map[string]string{} // by file, since an edit by hand may come between
	for _, it := range s.List() {
		if it.Kind != kindCharacter || it.Rig != nil {
			continue
		}
		if b, err := readPlainFile(filepath.Join(s.dir, it.File), shelfFileMax); err == nil {
			found[it.ID] = rigTrouble(b)
		}
	}
	if len(found) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if off, ok := found[s.items[i].ID]; ok && s.items[i].Rig == nil {
			s.items[i].rigIs(off)
		}
	}
	if err := s.saveLocked(); err != nil {
		log.Printf("shelf: %v", err)
	}
}

// Path is a shelf item's file or thumbnail, for the window to show.
func (s *Shelf) Path(id string, thumb bool) (string, bool) {
	it, ok := s.Get(id)
	if !ok {
		return "", false
	}
	f := it.File
	if thumb && it.Thumb != "" {
		f = it.Thumb
	}
	return filepath.Join(s.dir, f), true
}

// shelfLines is what a model is told about the shelf, newest first.
func shelfLines(items []shelfItem) string {
	if len(items) > shelfListed {
		items = items[:shelfListed]
	}
	var lines []string
	for _, it := range items {
		size := ""
		if it.Size > 0 && it.Kind != kindCharacter && it.Kind != kindSky && !isSurface(it.Kind) {
			size = fmt.Sprintf(", %.2g m", it.Size)
		}
		off := ""
		if it.Rig != nil && *it.Rig != "" {
			off = ", its rig is off"
		}
		lines = append(lines, fmt.Sprintf("- %s (%s%s%s): %s", it.ID, it.Kind, size, off, it.told(70)))
	}
	return strings.Join(lines, "\n")
}

// ---------- the window's shelf (Library → Shelf) ----------

func (a *App) shelfRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/shelf", func(w http.ResponseWriter, r *http.Request) {
		items := a.shelf.List()
		if items == nil {
			items = []shelfItem{}
		}
		writeJSON(w, 200, map[string]any{"items": items})
		go a.shelf.measureRigs()
	})
	mux.HandleFunc("GET /api/shelf/{id}/file", func(w http.ResponseWriter, r *http.Request) {
		thumb := r.URL.Query().Get("thumb") == "1"
		path, ok := a.shelf.Path(r.PathValue("id"), thumb)
		if !ok {
			http.NotFound(w, r)
			return
		}
		data, err := readPlainFile(path, shelfFileMax)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", shelfMIME(path))
		w.Header().Set("Content-Security-Policy", "sandbox")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Write(data)
	})
	mux.HandleFunc("DELETE /api/shelf/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := a.shelf.Remove(r.PathValue("id")); err != nil {
			writeErr(w, 404, "That isn't on the shelf any more.")
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
}
