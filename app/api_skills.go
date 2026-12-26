package main

// The skills' routes (skills.go): the Library page lists them, opens one with its files,
// and changes, adds, imports, tests, switches off, removes and restores them. Kept off
// the state stream (rules of docs/hermes-features-roadmap.md): the page asks.

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// skillFileView is one of a skill's files as the page shows it: text up to 200 KB.
type skillFileView struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
	Text  string `json:"text,omitempty"`
	Kind  string `json:"kind"` // notes, template, test, asset, other
}

func skillFileKind(p string) string {
	switch {
	case p == "SKILL.md":
		return "notes"
	case strings.HasPrefix(p, "templates/"):
		return "template"
	case strings.HasPrefix(p, "tests/"):
		return "test"
	case strings.HasPrefix(p, "assets/"):
		return "asset"
	}
	return "other"
}

func (a *App) skillRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/skills", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"skills": a.skills.List(), "all_off": a.skills.AllOff(), "chrome": chromePath() != "",
			"builtins": builtinNames(), "folder": a.skills.dir})
	})
	// The skill a message being typed points at, for the page to suggest, since skills go only
	// when called by /name unless Settings says otherwise (Dec 2): {"skills": [name]} or none.
	mux.HandleFunc("POST /api/skills/suggest", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Text    string `json:"text"`
			Session string `json:"session_id"`
			Detail  string `json:"detail"`
			Offline bool   `json:"offline"`
		}
		if err := readJSON(r, &req, 256<<10); err != nil {
			writeErr(w, 400, "That couldn't be read.")
			return
		}
		writeJSON(w, 200, map[string]any{"skills": a.suggestSkills(req.Session, req.Text, chatReq{Detail: req.Detail, Offline: req.Offline})})
	})
	mux.HandleFunc("GET /api/skills/{name}", func(w http.ResponseWriter, r *http.Request) {
		sk, ok := a.skills.Get(r.PathValue("name"))
		if !ok {
			writeErr(w, 404, "There's no skill of that name.")
			return
		}
		var files []skillFileView
		for _, f := range sk.Files {
			v := skillFileView{Path: f.Path, Bytes: f.Bytes, Kind: skillFileKind(f.Path)}
			if f.Bytes <= skillFileMax {
				if b, err := os.ReadFile(filepath.Join(sk.Dir, filepath.FromSlash(f.Path))); err == nil && utf8.Valid(b) {
					v.Text = string(b)
				}
			}
			files = append(files, v)
		}
		writeJSON(w, 200, map[string]any{"skill": sk, "files": files})
	})
	// A new skill ({files: {"SKILL.md": …, …}}), or one imported from a folder ({import: path}).
	mux.HandleFunc("POST /api/skills", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Files  map[string]string `json:"files"`
			Import string            `json:"import"`
		}
		if err := readJSON(r, &req, 8<<20); err != nil {
			writeErr(w, 400, "That couldn't be read.")
			return
		}
		var name string
		var err error
		if req.Import != "" {
			p := strings.TrimSpace(req.Import)
			if strings.HasPrefix(p, "~/") {
				if home, e := os.UserHomeDir(); e == nil {
					p = filepath.Join(home, p[2:])
				}
			}
			name, err = a.skills.Import(p)
		} else {
			name, err = a.skills.Save("", req.Files, nil)
		}
		if err != nil {
			writeErr(w, 409, upperFirst(err.Error())+".")
			return
		}
		a.notify()
		writeJSON(w, 200, map[string]string{"name": name})
	})
	mux.HandleFunc("PUT /api/skills/{name}", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Files  map[string]string `json:"files"`
			Remove []string          `json:"remove"`
		}
		if err := readJSON(r, &req, 2*skillFileMax); err != nil || len(req.Files)+len(req.Remove) == 0 {
			writeErr(w, 400, "Nothing to change.")
			return
		}
		name, err := a.skills.Save(r.PathValue("name"), req.Files, req.Remove)
		if err != nil {
			writeErr(w, 409, upperFirst(err.Error())+".")
			return
		}
		a.notify()
		writeJSON(w, 200, map[string]string{"name": name})
	})
	mux.HandleFunc("DELETE /api/skills/{name}", func(w http.ResponseWriter, r *http.Request) {
		if err := a.skills.Remove(r.PathValue("name")); err != nil {
			writeErr(w, 404, upperFirst(err.Error())+".")
			return
		}
		a.notify()
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/skills/{name}/restore", func(w http.ResponseWriter, r *http.Request) {
		if err := a.skills.Restore(r.PathValue("name")); err != nil {
			writeErr(w, 409, upperFirst(err.Error())+".")
			return
		}
		a.notify()
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/skills/{name}/test", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := a.skills.Get(r.PathValue("name")); !ok {
			writeErr(w, 404, "There's no skill of that name.")
			return
		}
		a.skills.QueueCheck(r.PathValue("name"))
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	// Switch one skill off or on ({off}), or all of them with the name "all".
	mux.HandleFunc("POST /api/skills/{name}/off", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Off bool `json:"off"`
		}
		if err := readJSON(r, &req, 1<<10); err != nil {
			writeErr(w, 400, "Say off: true or false.")
			return
		}
		name := r.PathValue("name")
		if name == "all" {
			name = ""
		} else if _, ok := a.skills.Get(name); !ok {
			writeErr(w, 404, "There's no skill of that name.")
			return
		}
		a.skills.SetOff(name, req.Off)
		a.notify()
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
}
