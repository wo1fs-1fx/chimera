package main

// What the page remembers (the section you were in, the models you picked, how much each thinks, how wide the
// chat's sides are…), kept by Chimera as well as by the browser. A browser keeps such things for one address and
// for itself alone, so without this they'd be gone in Chimera's own window, on another port and in another browser.
// The page (web/page-settings.js) takes Chimera's as it opens, then tells it what changes there. A phone keeps
// its own (phone.go refuses this). In page-settings.json in the data folder; nothing in it is needed to start.

import (
	"encoding/json"
	"errors"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	pageSettingsMax  = 200 << 10   // the file, at most
	pageSettingName  = 300         // a name, at most: a model's can be in it
	pageSettingsWait = time.Second // the page is held up this long at most while a slow disk reads the file
)

// pageSettings keeps the page's own settings by name; nil says the page took one away, so that a browser that
// still has it doesn't bring it back.
type pageSettings struct {
	path string
	read chan struct{} // closed once the file has been read
	disk sync.Mutex    // one change at a time, until its file is written
	mu   sync.Mutex    // kept alone, never held while the disk works: a page that opens waits for it
	kept map[string]*string
}

type pageSettingsFile struct {
	Settings map[string]*string `json:"settings"`
}

func newPageSettings(dataDir string, readFile func(string) ([]byte, error)) *pageSettings {
	s := &pageSettings{path: filepath.Join(dataDir, "page-settings.json"), read: make(chan struct{})}
	go func() {
		defer close(s.read)
		var f pageSettingsFile
		b, err := readFile(s.path)
		if err == nil {
			err = json.Unmarshal(b, &f)
		}
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				log.Printf("page settings: %v: starting afresh", err)
			}
			return
		}
		s.kept = f.Settings
	}()
	return s
}

// all is a copy of what's kept, or false while its file is still being read.
func (s *pageSettings) all() (map[string]*string, bool) {
	select {
	case <-s.read:
	case <-time.After(pageSettingsWait):
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := maps.Clone(s.kept)
	if out == nil {
		out = map[string]*string{}
	}
	return out, true
}

// change keeps the settings given and leaves the others as they are, or, with onlyNew (a browser handing over
// what it had), keeps only those there's nothing about yet.
func (s *pageSettings) change(settings map[string]*string, onlyNew bool) error {
	for k, v := range settings {
		if !isPageSetting(k) || v != nil && !utf8.ValidString(*v) {
			return errors.New("that isn't a setting of Chimera's page")
		}
	}
	s.disk.Lock()
	defer s.disk.Unlock()
	now, ok := s.all()
	if !ok {
		return errors.New("what the page kept is still being read")
	}
	changed := false
	for k, v := range settings {
		was, there := now[k]
		if there && (onlyNew || was == v || was != nil && v != nil && *was == *v) {
			continue
		}
		now[k], changed = v, true
	}
	if !changed {
		return nil
	}
	b, err := json.MarshalIndent(pageSettingsFile{now}, "", " ")
	if err != nil {
		return err
	}
	if len(b) > pageSettingsMax {
		return errors.New("that's more than Chimera keeps for its page")
	}
	if err := writeFileAtomic(s.path, b); err != nil {
		return err
	}
	s.mu.Lock()
	s.kept = now
	s.mu.Unlock()
	return nil
}

// isPageSetting: the page's own names begin with "chimera." and hold nothing but plain characters.
func isPageSetting(k string) bool {
	return len(k) <= pageSettingName && len(k) > len("chimera.") && strings.HasPrefix(k, "chimera.") && utf8.ValidString(k) &&
		!strings.ContainsFunc(k, func(r rune) bool { return !unicode.IsPrint(r) })
}

func (a *App) pageSettingsRoutes(mux *http.ServeMux) {
	s := newPageSettings(a.dataDir, a.pageSettingsReader()) // picks.go
	mux.HandleFunc("POST /api/page-settings/bring", a.bringPicks(s))
	mux.HandleFunc("GET /api/page-settings", func(w http.ResponseWriter, r *http.Request) {
		kept, ok := s.all()
		if !ok {
			writeErr(w, 503, "what the page kept is still being read")
			return
		}
		writeJSON(w, 200, pageSettingsFile{kept})
	})
	mux.HandleFunc("PUT /api/page-settings", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			pageSettingsFile
			OnlyNew bool `json:"only_new"`
		}
		if err := readJSON(r, &req, 2*pageSettingsMax); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		if err := s.take(r, req.Settings, req.OnlyNew); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
}
