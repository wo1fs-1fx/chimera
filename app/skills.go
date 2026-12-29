package main

// Skills (docs/hermes-features-roadmap.md, Milestone 6; the user's yes, Nov 27): tested
// starting points that models pull from, so a game or a page starts from code that's
// known to run, as the library keeps code from replies that worked. A skill is a folder
// in the data folder's skills/, in the open format Claude Code and Hermes Agent use:
// SKILL.md, a header with its name and description (and, for Chimera, keywords under
// metadata) and then when to use it, the procedure, its pitfalls and how it was
// verified; beside it templates/ (what a model copies), tests/ (what checks them,
// skills_check.go) and assets/ (what those load). Chimera's own are built in
// (app/skills) and copied there when it starts; one the person changed stays as they
// left it. A skill is offered to models only when it's switched on, its SKILL.md reads,
// and its templates passed their test on this computer (or it's one of Chimera's own,
// unchanged, whose tests passed before it was built). Ollama chats, which have no
// tools, get one picked for them with their message (skills_pick.go); engines get the
// list in their note and read_skill (tool set 3, engine_tools_skill.go).

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

//go:embed skills
var builtinSkills embed.FS

const (
	skillMDMax     = 100_000 // characters of a SKILL.md (Hermes's cap)
	skillFileMax   = 6 << 20 // bytes of any other file in a skill: /fx's looks.js holds colour tables, up to 144 KB each
	skillFilesMax  = 200
	skillDescMax   = 1024 // characters of a description (Claude Code's cap)
	skillIndexDesc = 60   // characters of a description in an engine's list (Hermes's width)
	skillIndexMax  = 4500 // characters of that whole list (Chimera's own 34 take about 2,700)
	skillListFresh = 2 * time.Second
)

var (
	skillNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	swatchRe    = regexp.MustCompile(`^#[0-9a-fA-F]{3,8}$`)
)

// Skill is a skill as Chimera sees it now.
type Skill struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Keywords    []string `json:"keywords,omitempty"`
	// It asks Chimera for 3D characters (characters.go), so it's only given to chats
	// whose computer can make them.
	Characters bool `json:"characters,omitempty"`
	// It asks Chimera for game assets (assets.go): props, plants, the ground and sky.
	Assets bool `json:"assets,omitempty"`
	// Scene is a skill whose scenes are filled with things Chimera makes, when two computers can or more ("assets: scene",
	// assets_scene.go).
	Scene bool `json:"scene,omitempty"`
	// Layers is a skill whose pages are made of painted layers ("assets: layers", assets_layers.go).
	Layers bool `json:"layers,omitempty"`
	// A starting point for a game (metadata.game): a chat that started from one gets no
	// other picked by its words later (skills_pick.go).
	Game bool `json:"game,omitempty"`
	// What a game's pictures are drawn with (metadata.with_games: pixel-art): when a message's words
	// point at it and at a game as well, both go (skills_pick.go).
	WithGames bool `json:"with_games,omitempty"`
	// What it brings goes onto a page rather than being one (metadata.adds: fx): beside another
	// skill, or in a chat that has a page, its sample page stays out, and a call of it is answered
	// with a change to that page (skills_command.go).
	Adds bool `json:"adds,omitempty"`
	// A look rather than a starting point (metadata.style): given only when the person
	// calls it with /name (skills_command.go), never picked or listed by itself.
	Style bool `json:"style,omitempty"`
	// Files of its assets/ its pages load from beside them (metadata.beside: duo.js), put
	// into the chat's folder whenever it's given (skills_beside.go).
	Beside []string `json:"beside,omitempty"`
	// Those of them that are the person's to change (metadata.yours: fx's looks.js). In a chat's
	// folder one that was changed stays as it is (skills_beside.go).
	Yours []string `json:"yours,omitempty"`
	// Mostly a look already (metadata.look): not picked beside a style the person calls.
	Look     bool        `json:"look,omitempty"`
	Title    string      `json:"title,omitempty"`  // how the / menu names it (metadata.title)
	About    string      `json:"about,omitempty"`  // and what it says it is (metadata.about)
	Colors   []string    `json:"colors,omitempty"` // a style's swatches (metadata.colors)
	From     string      `json:"from,omitempty"`   // the style lab page it was made from (round-3/signal)
	Files    []SkillFile `json:"files"`
	Hash     string      `json:"hash"`
	Builtin  bool        `json:"builtin,omitempty"` // one of Chimera's own
	Edited   bool        `json:"edited,omitempty"`  // ... that the person changed
	Off      bool        `json:"off,omitempty"`
	Problem  string      `json:"problem,omitempty"` // why it can't be read as a skill
	Check    *SkillCheck `json:"check,omitempty"`   // its newest test, for this Hash
	Checking bool        `json:"checking,omitempty"`
	Used     int         `json:"used,omitempty"`
	UsedAt   time.Time   `json:"used_at,omitempty"`
	Offered  bool        `json:"offered"`
	Why      string      `json:"why,omitempty"` // why it isn't offered
	Dir      string      `json:"dir"`
	body     string      // SKILL.md after its header
}

// SkillFile is one of a skill's files.
type SkillFile struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

type skillUse struct {
	N  int       `json:"n"`
	At time.Time `json:"at"`
}

// skillState is skills.json, beside skills/ in the data folder.
type skillState struct {
	AllOff   bool                   `json:"all_off,omitempty"` // "Use skills" switched off
	Off      []string               `json:"off,omitempty"`
	Removed  []string               `json:"removed,omitempty"`  // Chimera's own that the person removed
	Builtins map[string]string      `json:"builtins,omitempty"` // name: the hash of the copy of Chimera's own put there
	Checks   map[string]*SkillCheck `json:"checks,omitempty"`
	Used     map[string]skillUse    `json:"used,omitempty"`
}

// SkillStore keeps the skills folder and skills.json.
type SkillStore struct {
	app  *App
	dir  string
	path string

	mu       sync.Mutex
	st       skillState
	cache    []*Skill
	cacheAt  time.Time
	reads    map[string]*skillRead // each folder as it was last read (skills_cache.go)
	checking map[string]bool
	queued   map[string]bool
	queue    chan string
	tried    string                  // of those that couldn't be tested, the one tried again first, and
	waiting  []string                // the others (skills_due.go)
	test     func(string) SkillCheck // stands in for checkSkillDir in tests
}

func NewSkillStore(app *App, dataDir string) *SkillStore {
	s := &SkillStore{app: app, dir: filepath.Join(dataDir, "skills"), path: filepath.Join(dataDir, "skills.json"),
		checking: map[string]bool{}, queued: map[string]bool{}, queue: make(chan string, 256)}
	readKept(s.path, &s.st)
	return s
}

func (s *SkillStore) saveLocked() {
	b, err := json.MarshalIndent(s.st, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(s.path), 0o755)
	_ = writeSaved(s.path, b, 0o644)
	s.app.changed(revSkills)
}

// ---------- SKILL.md ----------

// parseSkillMD reads a SKILL.md: its header's name, description and keywords (under
// metadata, or at the top), and the words after the header.
func parseSkillMD(text string) (name, desc string, keywords []string, body string, err error) {
	t := strings.ReplaceAll(strings.TrimPrefix(text, "\uFEFF"), "\r\n", "\n")
	if !strings.HasPrefix(t, "---\n") {
		return "", "", nil, "", errors.New("SKILL.md has to start with a header between two --- lines, with name: and description: in it")
	}
	end := strings.Index(t[3:], "\n---")
	if end < 0 {
		return "", "", nil, "", errors.New("SKILL.md's header has no closing --- line")
	}
	head := t[4:max(4, 3+end)]
	rest := t[3+end+4:]
	if i := strings.IndexByte(rest, '\n'); i >= 0 {
		rest = rest[i+1:]
	} else {
		rest = ""
	}
	f := parseHeader(head)
	name, desc = strings.TrimSpace(f["name"]), strings.TrimSpace(oneLine(f["description"]))
	kw := f["metadata.keywords"]
	if kw == "" {
		kw = f["keywords"]
	}
	for _, k := range strings.Split(kw, ",") {
		if k = strings.ToLower(strings.TrimSpace(k)); k != "" {
			keywords = append(keywords, k)
		}
	}
	body = strings.TrimSpace(rest)
	switch {
	case name == "":
		err = errors.New("SKILL.md's header has no name:")
	case !skillNameRe.MatchString(name):
		err = fmt.Errorf("%q can't be a skill's name: use lowercase letters, digits, dots, _ and -, up to 64", name)
	case desc == "":
		err = errors.New("SKILL.md's header has no description: (it says when the skill is for)")
	case utf8.RuneCountInString(desc) > skillDescMax:
		err = fmt.Errorf("its description is %d characters; keep it to %d", utf8.RuneCountInString(desc), skillDescMax)
	case utf8.RuneCountInString(t) > skillMDMax:
		err = fmt.Errorf("SKILL.md is %s characters; keep it to %s", fmtNum(utf8.RuneCountInString(t)), fmtNum(skillMDMax))
	}
	return name, desc, keywords, body, err
}

// skillHeader is the header of a SKILL.md, read like parseSkillMD's (nil without one).
func skillHeader(text string) map[string]string {
	t := strings.ReplaceAll(strings.TrimPrefix(text, "\uFEFF"), "\r\n", "\n")
	end := -1
	if strings.HasPrefix(t, "---\n") {
		end = strings.Index(t[3:], "\n---")
	}
	if end < 0 {
		return nil
	}
	return parseHeader(t[4:max(4, 3+end)])
}

// parseHeader reads the YAML that skill headers use: key: value lines, quoted values,
// > and | blocks, [a, b] and "- a" lists (joined with ", "), and one level of nesting
// (metadata: then indented keys, read as "metadata.keywords"). Not all of YAML.
func parseHeader(head string) map[string]string {
	out := map[string]string{}
	lines := strings.Split(head, "\n")
	indent := func(s string) int { return len(s) - len(strings.TrimLeft(s, " \t")) }
	parent, parentIndent := "", -1
	for i := 0; i < len(lines); i++ {
		raw := lines[i]
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		ind := indent(raw)
		if parent != "" && ind <= parentIndent {
			parent, parentIndent = "", -1
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok || strings.HasPrefix(line, "- ") {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		key := k
		if parent != "" {
			key = parent + "." + k
		}
		switch {
		case v == "|" || v == ">" || v == "|-" || v == ">-" || v == "|+" || v == ">+":
			var parts []string
			for i+1 < len(lines) && (strings.TrimSpace(lines[i+1]) == "" || indent(lines[i+1]) > ind) {
				i++
				parts = append(parts, strings.TrimSpace(lines[i]))
			}
			sep := " "
			if strings.HasPrefix(v, "|") {
				sep = "\n"
			}
			out[key] = strings.TrimSpace(strings.Join(parts, sep))
		case v == "":
			var items []string
			j := i
			for j+1 < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[j+1]), "- ") && indent(lines[j+1]) >= ind {
				j++
				items = append(items, unquoteYAML(strings.TrimSpace(strings.TrimSpace(lines[j])[2:])))
			}
			if len(items) > 0 {
				out[key], i = strings.Join(items, ", "), j
				continue
			}
			if parent == "" {
				parent, parentIndent = k, ind
			}
		case strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]"):
			var items []string
			for _, x := range strings.Split(v[1:len(v)-1], ",") {
				if x = unquoteYAML(strings.TrimSpace(x)); x != "" {
					items = append(items, x)
				}
			}
			out[key] = strings.Join(items, ", ")
		default:
			out[key] = unquoteYAML(v)
		}
	}
	return out
}

func unquoteYAML(v string) string {
	if len(v) >= 2 {
		switch {
		case v[0] == '"' && v[len(v)-1] == '"':
			r := strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\n`, "\n", `\t`, "\t")
			return r.Replace(v[1 : len(v)-1])
		case v[0] == '\'' && v[len(v)-1] == '\'':
			return strings.ReplaceAll(v[1:len(v)-1], "''", "'")
		}
	}
	return v
}

// ---------- reading a skill's folder ----------

// readSkillDir reads a skill's folder: its SKILL.md and the list of its files (hidden
// files and links left out), with a hash of all of it.
func readSkillDir(dir string) (*Skill, error) { return readSkillDirMarked(dir, nil) }

// readSkillDirMarked is readSkillDir, telling mark (when given) each file and folder it reads as
// it is just before (skills_cache.go).
func readSkillDirMarked(dir string, mark func(p string, fi fs.FileInfo)) (*Skill, error) {
	md, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return nil, errors.New("it has no SKILL.md")
	}
	sk := &Skill{Dir: dir, Name: filepath.Base(dir)}
	name, desc, kw, body, perr := parseSkillMD(string(md))
	if name != "" {
		sk.Name = name
	}
	sk.Description, sk.Keywords, sk.body = desc, kw, body
	head := skillHeader(string(md))
	sk.Game, sk.WithGames = head["metadata.game"] == "true", head["metadata.with_games"] == "true"
	sk.Adds = head["metadata.adds"] == "true"
	sk.Characters = head["metadata.characters"] == "true"
	sk.Assets, sk.Scene, sk.Layers = head["metadata.assets"] == "true", head["metadata.assets"] == "scene", head["metadata.assets"] == "layers"
	sk.Style, sk.Look = head["metadata.style"] == "true", head["metadata.look"] == "true"
	for _, n := range strings.Split(head["metadata.beside"], ",") {
		if n = strings.TrimSpace(n); n != "" {
			sk.Beside = append(sk.Beside, n)
		}
	}
	for _, n := range strings.Split(head["metadata.yours"], ",") {
		if n = strings.TrimSpace(n); n != "" {
			sk.Yours = append(sk.Yours, n)
		}
	}
	sk.Title, sk.About, sk.From = oneLine(head["metadata.title"]), oneLine(head["metadata.about"]), head["metadata.from"]
	for _, c := range strings.Split(head["metadata.colors"], ",") {
		if c = strings.TrimSpace(c); swatchRe.MatchString(c) { // they go into the page's styles
			sk.Colors = append(sk.Colors, c)
		}
	}
	if perr != nil {
		sk.Problem = perr.Error()
	} else if name != filepath.Base(dir) {
		sk.Problem = fmt.Sprintf("its SKILL.md names it %q, but its folder is %q", name, filepath.Base(dir))
	}
	files, hash, ferr := skillFilesMarked(os.DirFS(dir), mark)
	sk.Files, sk.Hash = files, hash
	if ferr != nil && sk.Problem == "" {
		sk.Problem = ferr.Error()
	}
	if n := missingBeside(sk); n != "" && sk.Problem == "" {
		sk.Problem = fmt.Sprintf("its SKILL.md puts %s beside its pages, but its assets/ has no file of that name", n)
	}
	return sk, nil
}

// skillFiles lists a skill's files (regular, not hidden) and hashes their paths and bytes.
func skillFiles(fsys fs.FS) ([]SkillFile, string, error) { return skillFilesMarked(fsys, nil) }

func skillFilesMarked(fsys fs.FS, mark func(p string, fi fs.FileInfo)) ([]SkillFile, string, error) {
	var files []SkillFile
	var problem error
	h := sha256.New()
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p != "." && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if mark != nil && d.IsDir() {
			if info, err := d.Info(); err == nil {
				mark(p, info)
			}
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		if len(files) >= skillFilesMax {
			if problem == nil {
				problem = fmt.Errorf("it has over %d files", skillFilesMax)
			}
			return fs.SkipAll
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.Size() > skillFileMax && p != "SKILL.md" && problem == nil {
			problem = fmt.Errorf("%s is %s, over the %s a skill's file may be", p, humanBytes(info.Size()), humanBytes(skillFileMax))
		}
		if mark != nil {
			mark(p, info)
		}
		files = append(files, SkillFile{Path: p, Bytes: info.Size()})
		f, err := fsys.Open(p)
		if err == nil {
			fmt.Fprintf(h, "%s\x00", p)
			_, _ = io.Copy(h, io.LimitReader(f, skillFileMax+1))
			f.Close()
			h.Write([]byte{0})
		}
		return nil
	})
	if err != nil && problem == nil {
		problem = err
	}
	sort.Slice(files, func(i, j int) bool { return skillFileOrder(files[i].Path) < skillFileOrder(files[j].Path) })
	return files, hex.EncodeToString(h.Sum(nil))[:16], problem
}

// skillFileOrder lists SKILL.md first, then templates, then the rest.
func skillFileOrder(p string) string {
	switch {
	case p == "SKILL.md":
		return "0"
	case strings.HasPrefix(p, "templates/"):
		return "1" + p
	}
	return "2" + p
}

// ---------- Chimera's own skills ----------

// builtinNames are the skills built into Chimera (app/skills).
func builtinNames() []string {
	entries, err := fs.ReadDir(builtinSkills, "skills")
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && skillNameRe.MatchString(e.Name()) {
			names = append(names, e.Name())
		}
	}
	return names
}

func builtinFS(name string) fs.FS {
	sub, err := fs.Sub(builtinSkills, "skills/"+name)
	if err != nil {
		return nil
	}
	return sub
}

// installBuiltins puts Chimera's own skills in the skills folder: each that isn't
// there, and a newer version of each that is and wasn't changed since it was put
// there. One the person changed, one they removed, and a skill of their own with that
// name are left as they are.
func (s *SkillStore) installBuiltins() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.Builtins == nil {
		s.st.Builtins = map[string]string{}
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return
	}
	changed := false
	for _, name := range builtinNames() {
		if contains(s.st.Removed, name) {
			continue
		}
		src := builtinFS(name)
		_, want, _ := skillFiles(src)
		dst := filepath.Join(s.dir, name)
		rec := s.st.Builtins[name]
		if _, err := os.Stat(dst); err == nil {
			_, have, _ := skillFiles(os.DirFS(dst))
			if rec == "" || have != rec || have == want {
				if have == want && rec != want {
					s.st.Builtins[name], changed = want, true
				}
				continue // the person's own, changed by them, or up to date
			}
		}
		if err := copySkillFS(src, s.dir, name); err != nil {
			continue
		}
		s.st.Builtins[name], changed = want, true
	}
	if changed {
		s.saveLocked()
	}
	s.cache = nil
}

// copySkillFS writes a skill's files into dir/name, replacing what's there whole: into
// a hidden folder beside it first, then moved into place.
func copySkillFS(src fs.FS, dir, name string) error {
	tmp, err := os.MkdirTemp(dir, "."+name+".new-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	err = fs.WalkDir(src, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p != "." && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		to := filepath.Join(tmp, filepath.FromSlash(p))
		if d.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		b, err := fs.ReadFile(src, p)
		if err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o644)
	})
	if err != nil {
		return err
	}
	dst := filepath.Join(dir, name)
	old := ""
	if _, err := os.Stat(dst); err == nil {
		old = filepath.Join(dir, "."+name+".old-"+randomID(4))
		if err := os.Rename(dst, old); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp, dst); err != nil {
		if old != "" {
			_ = os.Rename(old, dst)
		}
		return err
	}
	if old != "" {
		os.RemoveAll(old)
	}
	return nil
}

// ---------- the list ----------

// List is every skill in the folder, with whether it's offered and why not.
// forget has the next look at the skills go through their folders again, though the list is only just made.
func (s *SkillStore) forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cache = nil
}

func (s *SkillStore) List() []Skill {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listLocked()
}

func (s *SkillStore) listLocked() []Skill {
	if s.cache == nil || time.Since(s.cacheAt) > skillListFresh {
		s.cache = nil
		entries, _ := os.ReadDir(s.dir)
		reads := map[string]*skillRead{}
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			dir := filepath.Join(s.dir, e.Name())
			r, err := s.readSkill(dir)
			if err != nil {
				continue // a folder without SKILL.md isn't a skill
			}
			reads[dir] = r
			s.cache = append(s.cache, r.sk)
		}
		s.reads = reads
		sort.Slice(s.cache, func(i, j int) bool { return s.cache[i].Name < s.cache[j].Name })
		s.cacheAt = time.Now()
	}
	out := make([]Skill, 0, len(s.cache))
	for _, c := range s.cache {
		sk := *c
		folder := filepath.Base(sk.Dir)
		if rec := s.st.Builtins[folder]; rec != "" {
			sk.Builtin, sk.Edited = true, rec != sk.Hash
		}
		sk.Off = s.st.AllOff || contains(s.st.Off, sk.Name)
		if c := s.st.Checks[sk.Name]; c != nil && c.Hash == sk.Hash {
			cc := *c
			sk.Check = &cc
		}
		sk.Checking = s.checking[sk.Name] || s.queued[sk.Name]
		if u, ok := s.st.Used[sk.Name]; ok {
			sk.Used, sk.UsedAt = u.N, u.At
		}
		sk.Why = skillWhyNot(&sk, s.st.AllOff, contains(s.st.Off, sk.Name))
		sk.Offered = sk.Why == ""
		out = append(out, sk)
	}
	return out
}

// skillWhyNot says why a skill isn't offered to models ("" when it is).
func skillWhyNot(sk *Skill, allOff, off bool) string {
	switch {
	case sk.Problem != "":
		return sk.Problem
	case allOff:
		return "skills are switched off"
	case off:
		return "switched off"
	}
	trusted := sk.Builtin && !sk.Edited // Chimera's own as it came: its tests passed before it was built
	if c := sk.Check; c != nil {
		switch c.Status {
		case "passed", "none":
			return ""
		case "failed":
			return "its test failed: " + c.Why
		}
		if trusted {
			return ""
		}
		return "not tested on this computer: " + c.Why
	}
	if trusted {
		return ""
	}
	if sk.Checking {
		return "being tested"
	}
	return "not tested yet"
}

// Get is one skill by name.
func (s *SkillStore) Get(name string) (Skill, bool) {
	for _, sk := range s.List() {
		if sk.Name == name {
			return sk, true
		}
	}
	return Skill{}, false
}

// Offered is the skills models may be given now.
func (s *SkillStore) Offered() []Skill {
	var out []Skill
	for _, sk := range s.List() {
		if sk.Offered {
			out = append(out, sk)
		}
	}
	return out
}

// IndexLinesFor is the list an engine's chat with this tool set starts with: one line a
// skill, its description cut to 60 characters, at most skillIndexMax in all. A style is
// only given when called; the skills that ask for characters or assets need set 5's
// make_assets.
func (s *SkillStore) IndexLinesFor(set int) []string {
	var lines []string
	n := 0
	for _, sk := range s.Offered() {
		if sk.Style || (sk.Characters || sk.Assets || sk.Layers) && set < toolSetAssets {
			continue
		}
		line := "- " + sk.Name + ": " + capRunes(sk.Description, skillIndexDesc)
		if n+len(line)+1 > skillIndexMax {
			break
		}
		lines = append(lines, line)
		n += len(line) + 1
	}
	return lines
}

// Read is a skill's SKILL.md (whole) or one of its files, for read_skill and the page.
func (s *SkillStore) Read(name, rel string) (string, error) {
	sk, ok := s.Get(name)
	if !ok {
		return "", fmt.Errorf("there's no skill called %q", name)
	}
	if rel == "" {
		rel = "SKILL.md"
	}
	rel = strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(strings.TrimSpace(rel), "\\", "/")), "/")
	for _, f := range sk.Files {
		if f.Path == rel {
			b, err := os.ReadFile(filepath.Join(sk.Dir, filepath.FromSlash(rel)))
			if err != nil {
				return "", err
			}
			if !utf8.Valid(b) {
				return "", fmt.Errorf("%s isn't text (%s)", rel, humanBytes(int64(len(b))))
			}
			return string(b), nil
		}
	}
	return "", fmt.Errorf("the skill %s has no file %s", name, rel)
}

// Body is a skill's SKILL.md after its header.
func (s *SkillStore) Body(name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listLocked()
	for _, c := range s.cache {
		if c.Name == name {
			return c.body
		}
	}
	return ""
}

// MarkUsed counts that skills were given to a model.
func (s *SkillStore) MarkUsed(names ...string) {
	if len(names) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.Used == nil {
		s.st.Used = map[string]skillUse{}
	}
	for _, n := range names {
		u := s.st.Used[n]
		u.N++
		u.At = time.Now()
		s.st.Used[n] = u
	}
	s.saveLocked()
}

// ---------- changes the person makes ----------

// SetOff switches a skill off or on again; name "" is all of them ("Use skills").
func (s *SkillStore) SetOff(name string, off bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if name == "" {
		s.st.AllOff = off
	} else {
		s.st.Off = without(s.st.Off, name)
		if off {
			s.st.Off = append(s.st.Off, name)
		}
	}
	s.saveLocked()
}

func (s *SkillStore) AllOff() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.AllOff
}

// cleanSkillPath is a file's path in a skill as given: relative, with slashes, no
// "..", no hidden parts.
func cleanSkillPath(p string) (string, error) {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	p = strings.TrimPrefix(p, "./")
	if p == "" || strings.HasPrefix(p, "/") {
		return "", fmt.Errorf("%q isn't a file's path in a skill", p)
	}
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." || part == ".." || strings.HasPrefix(part, ".") {
			return "", fmt.Errorf("%q isn't a file's path in a skill (no .., hidden or empty parts)", p)
		}
	}
	return p, nil
}

// Save writes a skill's files (SKILL.md and any others, by their paths in it): a new
// skill (named by its SKILL.md), or changes to one that's there (name). Files not
// given are left as they are; remove lists files to take out. It's tested again after.
func (s *SkillStore) Save(name string, files map[string]string, remove []string) (string, error) {
	md, ok := files["SKILL.md"]
	isNew := name == ""
	if isNew && !ok {
		return "", errors.New("a new skill needs its SKILL.md")
	}
	if ok {
		n, _, _, _, err := parseSkillMD(md)
		if err != nil {
			return "", err
		}
		if isNew {
			name = n
		} else if n != name {
			return "", fmt.Errorf("its SKILL.md names it %q: a skill's name can't change (make a new skill instead)", n)
		}
	}
	if !skillNameRe.MatchString(name) {
		return "", fmt.Errorf("%q can't be a skill's name", name)
	}
	total := 0
	for p, text := range files {
		if _, err := cleanSkillPath(p); err != nil {
			return "", err
		}
		if p != "SKILL.md" && len(text) > skillFileMax {
			return "", fmt.Errorf("%s is %s, over the %s a skill's file may be", p, humanBytes(int64(len(text))), humanBytes(skillFileMax))
		}
		total += len(text)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := filepath.Join(s.dir, name)
	_, err := os.Stat(dir)
	switch {
	case isNew && err == nil:
		return "", fmt.Errorf("there's already a skill called %s", name)
	case !isNew && err != nil:
		return "", fmt.Errorf("there's no skill called %s", name)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	for p, text := range files {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return "", err
		}
		if fi, err := os.Lstat(full); err == nil && !fi.Mode().IsRegular() {
			return "", fmt.Errorf("%s is in the way: it isn't a plain file", p)
		}
		if err := writeSaved(full, []byte(text), 0o644); err != nil {
			return "", err
		}
	}
	for _, p := range remove {
		if p, err := cleanSkillPath(p); err == nil && p != "SKILL.md" {
			full := filepath.Join(dir, filepath.FromSlash(p))
			if fi, err := os.Lstat(full); err == nil && fi.Mode().IsRegular() {
				os.Remove(full)
			}
		}
	}
	s.st.Removed = without(s.st.Removed, name)
	s.saveLocked()
	s.cache = nil
	s.queueLocked(name)
	return name, nil
}

// Import copies a folder with a SKILL.md into the skills folder, as a new skill
// (named by its SKILL.md), and tests it.
func (s *SkillStore) Import(src string) (string, error) {
	src = filepath.Clean(src)
	fi, err := os.Stat(src)
	if err != nil || !fi.IsDir() {
		return "", fmt.Errorf("%s isn't a folder", src)
	}
	md, err := os.ReadFile(filepath.Join(src, "SKILL.md"))
	if err != nil {
		return "", errors.New("that folder has no SKILL.md, so it isn't a skill")
	}
	name, _, _, _, err := parseSkillMD(string(md))
	if err != nil {
		return "", err
	}
	if _, _, err := skillFiles(os.DirFS(src)); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Stat(filepath.Join(s.dir, name)); err == nil {
		return "", fmt.Errorf("there's already a skill called %s: remove it first, or change the name in this one's SKILL.md", name)
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return "", err
	}
	if err := copySkillFS(os.DirFS(src), s.dir, name); err != nil {
		return "", err
	}
	s.st.Removed = without(s.st.Removed, name)
	s.saveLocked()
	s.cache = nil
	s.queueLocked(name)
	return name, nil
}

// Remove takes a skill out of the folder. One of Chimera's own stays out (it isn't put
// back when Chimera starts) until Restore.
func (s *SkillStore) Remove(name string) error {
	if !skillNameRe.MatchString(name) {
		return fmt.Errorf("there's no skill called %q", name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := filepath.Join(s.dir, name)
	if _, err := os.Stat(filepath.Join(dir, "SKILL.md")); err != nil {
		return fmt.Errorf("there's no skill called %s", name)
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if _, ok := s.st.Builtins[name]; ok || contains(builtinNames(), name) {
		s.st.Removed = append(without(s.st.Removed, name), name)
		delete(s.st.Builtins, name)
	}
	s.st.Off = without(s.st.Off, name)
	delete(s.st.Checks, name)
	s.saveLocked()
	s.cache = nil
	return nil
}

// Restore puts one of Chimera's own skills back as it came, over the person's changes.
func (s *SkillStore) Restore(name string) error {
	if !contains(builtinNames(), name) {
		return fmt.Errorf("%s isn't one of Chimera's own skills", name)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	src := builtinFS(name)
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	if err := copySkillFS(src, s.dir, name); err != nil {
		return err
	}
	_, want, _ := skillFiles(src)
	if s.st.Builtins == nil {
		s.st.Builtins = map[string]string{}
	}
	s.st.Builtins[name] = want
	s.st.Removed = without(s.st.Removed, name)
	s.saveLocked()
	s.cache = nil
	s.queueLocked(name)
	return nil
}

// ---------- tests ----------

// QueueCheck has a skill tested again in the background (skills_check.go).
func (s *SkillStore) QueueCheck(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queueLocked(name)
}

func (s *SkillStore) queueLocked(name string) {
	if s.queued[name] {
		return
	}
	select {
	case s.queue <- name:
		s.queued[name] = true
		s.cache = nil
		s.app.changed(revSkills)
	default:
	}
}

// checkLoop tests skills one at a time: first those not tested as they are now.
func (s *SkillStore) checkLoop(startDelay time.Duration) {
	go func() {
		time.Sleep(startDelay)
		s.queueDue() // skills_due.go
	}()
	for name := range s.queue {
		s.mu.Lock()
		delete(s.queued, name)
		s.checking[name] = true
		s.mu.Unlock()
		s.app.changed(revSkills)
		if s.app != nil {
			s.app.notify()
		}
		s.wentThrough(name, s.runCheck(name))
		s.mu.Lock()
		delete(s.checking, name)
		s.mu.Unlock()
		s.app.changed(revSkills)
		if s.app != nil {
			s.app.notify()
		}
	}
}

// runCheck tests a skill as it is now and keeps the result with its hash.
func (s *SkillStore) runCheck(name string) *SkillCheck {
	sk, ok := s.Get(name)
	if !ok || sk.Problem != "" {
		return nil
	}
	c := s.testDir(sk.Dir)
	if s.app != nil && s.app.vmcChatQuitting() {
		return nil // its Chrome was stopped with Chimera: it's tested at the next start
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Keep it only if the skill didn't change while it was tested.
	if _, now, _ := skillFiles(os.DirFS(sk.Dir)); now != c.Hash {
		s.queueLocked(name)
		return &c
	}
	if s.st.Checks == nil {
		s.st.Checks = map[string]*SkillCheck{}
	}
	s.st.Checks[name] = &c
	s.saveLocked()
	s.cache = nil
	return &c
}

// ---------- small helpers ----------

// without is a list with s taken out (contains is in catalog.go).
func without(list []string, s string) []string {
	out := list[:0:0]
	for _, x := range list {
		if x != s {
			out = append(out, x)
		}
	}
	return out
}
