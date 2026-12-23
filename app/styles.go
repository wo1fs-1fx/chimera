package main

// The style lab (Nov 28, the user's "Yes, start there" to docs/docs-and-style-plan.md).
// Claude makes rounds of style pages (styles/make_round.py in the repo: every style shows
// the same parts on one set of tokens), a round's folder is copied into the data folder's
// styles/, and Library → Styles shows each style live with stars, likes and dislikes for
// its parts, a note, and a side by side to say which of two is better. The grades, in
// styles/grades.json, are what the next round is made from; the winner becomes the house
// style Chimera's models follow.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type StyleRound struct {
	ID     string      `json:"id"` // its folder, round-1
	Name   string      `json:"name"`
	Made   string      `json:"made,omitempty"`
	About  string      `json:"about,omitempty"`
	Parts  []StylePart `json:"parts"`
	Styles []StyleInfo `json:"styles"`
}

type StylePart struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type StyleInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	File        string `json:"file"`
}

// StyleGrade is what the person said of one style.
type StyleGrade struct {
	Stars int            `json:"stars,omitempty"` // 1 to 5; 0 not given
	Note  string         `json:"note,omitempty"`
	Parts map[string]int `json:"parts,omitempty"` // a part's id: 1 liked, -1 not
	At    time.Time      `json:"at"`
}

// StylePair is one side by side: which of two was better.
type StylePair struct {
	Round  string    `json:"round"`
	A      string    `json:"a"`
	B      string    `json:"b"`
	Winner string    `json:"winner"` // a, b or same
	At     time.Time `json:"at"`
}

type styleGrades struct {
	Grades map[string]StyleGrade `json:"grades"` // "round-1/graphite"
	Pairs  []StylePair           `json:"pairs"`
}

const (
	stylePageMax  = 2 << 20
	styleNoteMax  = 2000
	stylePairsMax = 2000
)

var styleIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

type StyleStore struct {
	dir  string
	mu   sync.Mutex
	revs *revs // tells the open windows (revs.go)
}

func NewStyleStore(dataDir string) *StyleStore {
	return &StyleStore{dir: filepath.Join(dataDir, "styles")}
}

// Rounds is every round in the folder, oldest first (round-2 before round-10).
func (s *StyleStore) Rounds() []StyleRound {
	entries, _ := os.ReadDir(s.dir)
	var out []StyleRound
	for _, e := range entries {
		if !e.IsDir() || !styleIDRe.MatchString(e.Name()) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(s.dir, e.Name(), "round.json"))
		if err != nil {
			continue
		}
		var r StyleRound
		if json.Unmarshal(b, &r) != nil {
			continue
		}
		r.ID = e.Name()
		if r.Name == "" {
			r.Name = r.ID
		}
		kept := r.Styles[:0]
		for _, st := range r.Styles {
			if styleIDRe.MatchString(st.ID) && st.File == st.ID+".html" {
				kept = append(kept, st)
			}
		}
		r.Styles = kept
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ni, nj := roundNumber(out[i].ID), roundNumber(out[j].ID)
		if ni != nj {
			return ni < nj
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func roundNumber(id string) int {
	i := strings.LastIndexByte(id, '-')
	n, err := strconv.Atoi(id[i+1:])
	if err != nil {
		return 1 << 30
	}
	return n
}

func (s *StyleStore) find(round, id string) (StyleRound, StyleInfo, bool) {
	for _, r := range s.Rounds() {
		if r.ID != round {
			continue
		}
		for _, st := range r.Styles {
			if st.ID == id {
				return r, st, true
			}
		}
	}
	return StyleRound{}, StyleInfo{}, false
}

// Page is a style's page: only one listed in its round's round.json, a plain file in it.
func (s *StyleStore) Page(round, id string) ([]byte, error) {
	if !styleIDRe.MatchString(round) || !styleIDRe.MatchString(id) {
		return nil, errors.New("there's no such style")
	}
	if _, _, ok := s.find(round, id); !ok {
		return nil, errors.New("there's no such style")
	}
	p := filepath.Join(s.dir, round, id+".html")
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() || st.Size() > stylePageMax {
		return nil, errors.New("that style's page can't be read")
	}
	return os.ReadFile(p)
}

func (s *StyleStore) load() styleGrades {
	var g styleGrades
	if b, err := os.ReadFile(filepath.Join(s.dir, "grades.json")); err == nil {
		_ = json.Unmarshal(b, &g)
	}
	if g.Grades == nil {
		g.Grades = map[string]StyleGrade{}
	}
	return g
}

func (s *StyleStore) save(g styleGrades) error {
	b, _ := json.MarshalIndent(g, "", " ")
	s.revs.bump(revStyles)
	return writeFileAtomic(filepath.Join(s.dir, "grades.json"), b)
}

func (s *StyleStore) Grades() styleGrades {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

// Grade keeps what the person said of a style: stars 1 to 5 (0 takes them away), a note,
// and a part's 1 or -1 (0 takes it away). A grade with nothing left in it is removed.
func (s *StyleStore) Grade(round, id string, in StyleGrade) (StyleGrade, error) {
	r, _, ok := s.find(round, id)
	if !ok {
		return StyleGrade{}, errors.New("there's no such style")
	}
	if in.Stars < 0 || in.Stars > 5 {
		return StyleGrade{}, errors.New("stars go from 1 to 5")
	}
	in.Note = strings.TrimSpace(in.Note)
	if len([]rune(in.Note)) > styleNoteMax {
		return StyleGrade{}, fmt.Errorf("a note holds %d characters at most", styleNoteMax)
	}
	parts := map[string]int{}
	for k, v := range in.Parts {
		known := false
		for _, p := range r.Parts {
			known = known || p.ID == k
		}
		if !known || v < -1 || v > 1 {
			return StyleGrade{}, fmt.Errorf("%q isn't one of the parts", k)
		}
		if v != 0 {
			parts[k] = v
		}
	}
	in.Parts, in.At = parts, time.Now().UTC()
	if len(parts) == 0 {
		in.Parts = nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.load()
	key := round + "/" + id
	if in.Stars == 0 && in.Note == "" && in.Parts == nil {
		delete(g.Grades, key)
	} else {
		g.Grades[key] = in
	}
	return in, s.save(g)
}

// Compare keeps which of two styles of a round was better.
func (s *StyleStore) Compare(round, a, b, winner string) error {
	if a == b {
		return errors.New("pick two different styles")
	}
	if _, _, ok := s.find(round, a); !ok {
		return errors.New("there's no such style")
	}
	if _, _, ok := s.find(round, b); !ok {
		return errors.New("there's no such style")
	}
	if winner != "a" && winner != "b" && winner != "same" {
		return errors.New("say a, b or same")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.load()
	g.Pairs = append(g.Pairs, StylePair{Round: round, A: a, B: b, Winner: winner, At: time.Now().UTC()})
	if len(g.Pairs) > stylePairsMax {
		g.Pairs = g.Pairs[len(g.Pairs)-stylePairsMax:]
	}
	return s.save(g)
}

func (a *App) styleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/styles", func(w http.ResponseWriter, r *http.Request) {
		g := a.styles.Grades()
		rounds := a.styles.Rounds()
		if rounds == nil {
			rounds = []StyleRound{}
		}
		if g.Pairs == nil {
			g.Pairs = []StylePair{}
		}
		writeJSON(w, 200, map[string]any{"rounds": rounds, "grades": g.Grades, "pairs": g.Pairs, "dir": a.styles.dir})
	})
	mux.HandleFunc("PUT /api/styles/{round}/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in StyleGrade
		if err := readJSON(r, &in, 1<<16); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		g, err := a.styles.Grade(r.PathValue("round"), r.PathValue("id"), in)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, g)
	})
	mux.HandleFunc("POST /api/styles/{round}/compare", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ A, B, Winner string }
		if err := readJSON(r, &in, 1<<12); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		if err := a.styles.Compare(r.PathValue("round"), in.A, in.B, in.Winner); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	// A style's page, sandboxed as a chat's previews are (an origin of its own).
	mux.HandleFunc("GET /styles/{round}/{file}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := strings.CutSuffix(r.PathValue("file"), ".html")
		if !ok {
			http.NotFound(w, r)
			return
		}
		b, err := a.styles.Page(r.PathValue("round"), id)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Security-Policy", previewCSP)
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(b)
	})
}
