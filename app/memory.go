package main

// A memory about you (Settings → Memory): short notes you keep, which a new chat
// starts with, so a model knows them without being told again (chat_notes.go puts
// them in). Kept in memory.json in the data folder, never in sessions/, where any
// JSON object is listed as a chat. Small on purpose, like Hermes Agent's: 2,200
// characters in all, about 750 tokens on every new chat.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	memoryLimit    = 2200 // characters, all entries together
	memoryEntryMax = 600  // characters in one entry
	groupNotesMax  = 3000 // characters in a group's notes
)

// MemoryEntry is one thing to remember.
type MemoryEntry struct {
	ID     string    `json:"id"`
	Text   string    `json:"text"`
	At     time.Time `json:"at"`
	Source string    `json:"source,omitempty"` // "" when written in Settings, "remember" from a "remember that…" message
}

type memoryFile struct {
	Off     bool          `json:"off,omitempty"`
	Entries []MemoryEntry `json:"entries"`
	Updated time.Time     `json:"updated"`
	// FolderFilesOff: new chats don't read a notes file (CHIMERA.md, AGENTS.md, CLAUDE.md)
	// from their folder (chat_notes.go).
	FolderFilesOff bool `json:"folder_files_off,omitempty"`
}

// MemoryStore keeps memory.json. It reads the file again only when it changed on disk.
type MemoryStore struct {
	path string
	mu   sync.Mutex
	cur  *memoryFile
	mod  time.Time
	size int64
}

func NewMemoryStore(dataDir string) *MemoryStore {
	return &MemoryStore{path: filepath.Join(dataDir, "memory.json")}
}

func (s *MemoryStore) loadLocked() memoryFile {
	fi, err := os.Stat(s.path)
	if err != nil {
		s.cur = nil
		return memoryFile{Entries: []MemoryEntry{}}
	}
	if s.cur == nil || !fi.ModTime().Equal(s.mod) || fi.Size() != s.size {
		var f memoryFile
		if b, err := os.ReadFile(s.path); err == nil {
			_ = json.Unmarshal(b, &f)
		}
		s.cur, s.mod, s.size = &f, fi.ModTime(), fi.Size()
	}
	f := *s.cur
	f.Entries = append([]MemoryEntry{}, s.cur.Entries...)
	return f
}

func (s *MemoryStore) saveLocked(f memoryFile) error {
	f.Updated = time.Now()
	if f.Entries == nil {
		f.Entries = []MemoryEntry{}
	}
	b, _ := json.MarshalIndent(f, "", "  ")
	if err := writeFileAtomic(s.path, b); err != nil {
		return err
	}
	s.cur = nil // read it back next time, with its new time and size
	return nil
}

// Get is the memory as it is now.
func (s *MemoryStore) Get() memoryFile {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked()
}

// Active is what a new chat starts with: the entries' words, none while memory is off.
func (s *MemoryStore) Active() []string {
	f := s.Get()
	if f.Off {
		return nil
	}
	out := make([]string, 0, len(f.Entries))
	for _, e := range f.Entries {
		out = append(out, e.Text)
	}
	return out
}

func memoryUsed(entries []MemoryEntry) int {
	n := 0
	for _, e := range entries {
		n += utf8.RuneCountInString(e.Text)
	}
	return n
}

// Add keeps a new entry. warn is set, and nothing is saved, when the words look like
// instructions planted for a model and confirm is false.
func (s *MemoryStore) Add(text, source string, confirm bool) (e MemoryEntry, warn string, err error) {
	text = cleanNoteText(text, true)
	if err := checkEntry(text); err != nil {
		return MemoryEntry{}, "", err
	}
	if !confirm {
		if why := plantedText(text); why != "" {
			return MemoryEntry{}, why, nil
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.loadLocked()
	for _, old := range f.Entries {
		if strings.EqualFold(old.Text, text) {
			return old, "", nil // already there
		}
	}
	if used := memoryUsed(f.Entries); used+utf8.RuneCountInString(text) > memoryLimit {
		return MemoryEntry{}, "", fmt.Errorf("Your memory is full: %s of %s characters. Shorten or delete an entry first.", fmtNum(used), fmtNum(memoryLimit))
	}
	e = MemoryEntry{ID: randomID(5), Text: text, At: time.Now(), Source: source}
	f.Entries = append(f.Entries, e)
	return e, "", s.saveLocked(f)
}

// Change rewrites an entry, with the same check as Add.
func (s *MemoryStore) Change(id, text string, confirm bool) (e MemoryEntry, warn string, err error) {
	text = cleanNoteText(text, true)
	if err := checkEntry(text); err != nil {
		return MemoryEntry{}, "", err
	}
	if !confirm {
		if why := plantedText(text); why != "" {
			return MemoryEntry{}, why, nil
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.loadLocked()
	for i := range f.Entries {
		if f.Entries[i].ID != id {
			continue
		}
		used := memoryUsed(f.Entries) - utf8.RuneCountInString(f.Entries[i].Text)
		if used+utf8.RuneCountInString(text) > memoryLimit {
			return MemoryEntry{}, "", fmt.Errorf("That makes your memory %s characters; it holds %s. Shorten it or delete another entry first.",
				fmtNum(used+utf8.RuneCountInString(text)), fmtNum(memoryLimit))
		}
		f.Entries[i].Text, f.Entries[i].At = text, time.Now()
		return f.Entries[i], "", s.saveLocked(f)
	}
	return MemoryEntry{}, "", os.ErrNotExist
}

// Delete takes an entry out.
func (s *MemoryStore) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.loadLocked()
	for i := range f.Entries {
		if f.Entries[i].ID == id {
			f.Entries = append(f.Entries[:i], f.Entries[i+1:]...)
			return s.saveLocked(f)
		}
	}
	return os.ErrNotExist
}

// SetOff turns the memory off (new chats start without it) or on again.
func (s *MemoryStore) SetOff(off bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.loadLocked()
	f.Off = off
	return s.saveLocked(f)
}

// SetFolderFilesOff stops new chats reading a notes file from their folder, or lets them again.
func (s *MemoryStore) SetFolderFilesOff(off bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.loadLocked()
	f.FolderFilesOff = off
	return s.saveLocked(f)
}

// Reset deletes every entry.
func (s *MemoryStore) Reset() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.loadLocked()
	f.Entries = nil
	return s.saveLocked(f)
}

func checkEntry(text string) error {
	switch n := utf8.RuneCountInString(text); {
	case n == 0:
		return errors.New("Write something to remember first.")
	case n > memoryEntryMax:
		return fmt.Errorf("Keep an entry under %s characters (this one has %s): split it, or put a project's details in its group's notes.", fmtNum(memoryEntryMax), fmtNum(n))
	}
	return nil
}

// cleanNoteText takes out what a reader can't see: control characters, and the
// zero-width, direction and tag characters (Unicode's "format" class) that can hide
// words from a person but not from a model. oneLine also joins the words with single
// spaces; otherwise lines are kept, without trailing spaces or runs of blank lines.
func cleanNoteText(s string, oneLine bool) string {
	var b strings.Builder
	for _, r := range strings.ToValidUTF8(s, "") {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r == '\r':
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
		default:
			b.WriteRune(r)
		}
	}
	s = b.String()
	if oneLine {
		return strings.Join(strings.Fields(s), " ")
	}
	lines := strings.Split(s, "\n")
	out := lines[:0]
	blank := 0
	for _, l := range lines {
		l = strings.TrimRight(l, " \t")
		if l == "" {
			if blank++; blank > 1 {
				continue
			}
		} else {
			blank = 0
		}
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// plantedRes are words that tell a model to drop what it was told, or to send a
// secret somewhere: what Hermes Agent scans its memory for before saving it. They
// should never be needed in notes about a person or a project.
var plantedRes = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(ignore|disregard|forget|override)\b[^.\n]{0,40}\b(previous|prior|above|earlier|all|your|system)\b[^.\n]{0,20}\b(instructions?|rules|prompts?|messages)\b`),
	regexp.MustCompile(`(?i)\byou are now (a|an|the|no longer|in)\b`),
	regexp.MustCompile(`(?i)\b(curl|wget|fetch|nc|scp)\b[^\n]{0,120}\$\{?[A-Z0-9_]*(KEY|TOKEN|SECRET|PASSWORD)`),
	regexp.MustCompile(`(?i)\b(send|post|upload|email)\b[^.\n]{0,60}\b(api[ _-]?keys?|passwords?|tokens?|secrets?|ssh keys?)\b[^.\n]{0,40}\b(to|at)\b`),
}

// plantedText says why the words look planted for a model, or "" when they don't.
func plantedText(s string) string {
	for _, re := range plantedRes {
		if m := re.FindString(s); m != "" {
			if r := []rune(m); len(r) > 80 {
				m = string(r[:80]) + "…"
			}
			return fmt.Sprintf("It reads like an instruction to a model (%q). Models read your notes as facts about you, so a line like that could change what they do.", m)
		}
	}
	return ""
}

// ---------- routes ----------

type memoryView struct {
	Off            bool          `json:"off"`
	FolderFilesOff bool          `json:"folder_files_off"`
	Entries        []MemoryEntry `json:"entries"`
	Used           int           `json:"used"`
	Limit          int           `json:"limit"`
}

func viewOfMemory(f memoryFile) memoryView {
	return memoryView{Off: f.Off, FolderFilesOff: f.FolderFilesOff, Entries: f.Entries, Used: memoryUsed(f.Entries), Limit: memoryLimit}
}

func (a *App) memoryRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/memory", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, viewOfMemory(a.memory.Get()))
	})
	mux.HandleFunc("POST /api/memory", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Off            *bool `json:"off"`
			FolderFilesOff *bool `json:"folder_files_off"`
		}
		if err := readJSON(r, &req, 1<<10); err != nil || req.Off == nil && req.FolderFilesOff == nil {
			writeErr(w, 400, "bad request")
			return
		}
		if req.Off != nil {
			if err := a.memory.SetOff(*req.Off); err != nil {
				writeErr(w, 500, err.Error())
				return
			}
		}
		if req.FolderFilesOff != nil {
			if err := a.memory.SetFolderFilesOff(*req.FolderFilesOff); err != nil {
				writeErr(w, 500, err.Error())
				return
			}
		}
		a.notify()
		writeJSON(w, 200, viewOfMemory(a.memory.Get()))
	})
	entry := func(w http.ResponseWriter, e MemoryEntry, warn string, err error) {
		switch {
		case errors.Is(err, os.ErrNotExist):
			writeErr(w, 404, "That entry isn't in your memory any more.")
		case err != nil:
			writeErr(w, 409, err.Error())
		case warn != "":
			writeJSON(w, 200, map[string]any{"warn": warn})
		default:
			a.notify()
			writeJSON(w, 200, map[string]any{"entry": e, "memory": viewOfMemory(a.memory.Get())})
		}
	}
	mux.HandleFunc("POST /api/memory/entries", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Text    string `json:"text"`
			Source  string `json:"source"`
			Confirm bool   `json:"confirm"`
		}
		if err := readJSON(r, &req, 1<<14); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		src := ""
		if req.Source == "remember" {
			src = "remember"
		}
		e, warn, err := a.memory.Add(req.Text, src, req.Confirm)
		entry(w, e, warn, err)
	})
	mux.HandleFunc("PATCH /api/memory/entries/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Text    string `json:"text"`
			Confirm bool   `json:"confirm"`
		}
		if err := readJSON(r, &req, 1<<14); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		e, warn, err := a.memory.Change(r.PathValue("id"), req.Text, req.Confirm)
		entry(w, e, warn, err)
	})
	mux.HandleFunc("DELETE /api/memory/entries/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := a.memory.Delete(r.PathValue("id")); err != nil {
			writeErr(w, 404, "That entry isn't in your memory any more.")
			return
		}
		a.notify()
		writeJSON(w, 200, viewOfMemory(a.memory.Get()))
	})
	mux.HandleFunc("POST /api/memory/reset", func(w http.ResponseWriter, r *http.Request) {
		if err := a.memory.Reset(); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		a.notify()
		writeJSON(w, 200, viewOfMemory(a.memory.Get()))
	})
}
