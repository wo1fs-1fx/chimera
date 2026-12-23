package main

// "Have a model file (GGUF)? Use it where it is": a person points at a model on one of their drives, and Chimera runs
// it from there like the ones it downloads (bigmodels.go). Its file is read first, so that one that can't work is said
// to be that before anything is set up. Nothing of it is copied, changed or, later, deleted.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// bigAdded is what came of pointing at a model: it's here (ID), or there's a question first (Ask), or it's a page on
// Hugging Face, and this is what's on it (Look).
type bigAdded struct {
	ID   string     `json:"id,omitempty"`
	Name string     `json:"name,omitempty"`
	Ask  string     `json:"ask,omitempty"`
	Look *bigLooked `json:"look,omitempty"`
}

// Why a file can't be used, in words for the person.
var (
	errBigNoGGUF = errors.New("This isn't a model file Chimera can run. It needs a file that ends in .gguf.")
	errBigHelper = errors.New("This is only a helper file of a model. Pick the model's own file.")
	errBigCutOff = errors.New("InferSSD can't read this file. It may be made for another program, or cut short.")
	errBigTable  = errors.New("This build keeps a part of the model, its table, in a file apart, and Chimera can't use one like that yet. Look for a build that has it inside.")
)

// Add takes what a person put in the field: a model's file on this computer, or a page on Hugging Face (then build is
// the one of its builds they picked, if they did).
func (b *BigModels) Add(ctx context.Context, what, build string, anyway bool) (bigAdded, error) {
	page, is, err := bigPageOf(what)
	if !is {
		return b.AddFile(ctx, what, anyway)
	}
	if err != nil {
		return bigAdded{}, err
	}
	if why := b.whyNot(); why != "" {
		return bigAdded{}, errors.New(why)
	}
	if build != "" {
		page.At = build
	}
	look, err := b.lookAt(ctx, page)
	if errors.Is(err, errBigTable) {
		for _, o := range bigOffers() { // the list knows how the files of its own go together
			if slices.ContainsFunc(o.Builds, func(b bigBuild) bool { return strings.EqualFold(b.Files[0].Repo, page.Repo) }) {
				err = fmt.Errorf("That page's model is %s, which is in the list above.", o.Name)
			}
		}
	}
	if err != nil {
		return bigAdded{}, err
	}
	return bigAdded{Name: look.Card.Name, Look: &look}, nil
}

// AddFile has Chimera run a model file the person has, where it is. One that would be too slow to be of use is asked
// about first; anyway says that they want it nonetheless.
func (b *BigModels) AddFile(ctx context.Context, path string, anyway bool) (bigAdded, error) {
	if why := b.whyNot(); why != "" {
		return bigAdded{}, errors.New(why)
	}
	first, err := ownModelFile(path)
	if err != nil {
		return bigAdded{}, err
	}
	if name := b.app.engines.usesFile(first); name != "" {
		return bigAdded{}, fmt.Errorf("%s uses that file already.", name)
	}
	var at *fs.PathError
	if l, err := readGGUFFile(first); errors.As(err, &at) {
		return bigAdded{}, readErr(first, err)
	} else if err != nil {
		return bigAdded{}, errBigCutOff
	} else if l.Kind == "mmproj" || l.Arch == "clip" {
		return bigAdded{}, errBigHelper
	}
	if err := b.app.ssd.Ready(ctx, func(string) {}); err != nil {
		return bigAdded{}, err
	}
	if tableApart(first) {
		return bigAdded{}, errBigTable
	}
	facts, err := b.app.ssd.Facts(ctx, first)
	if err != nil {
		return bigAdded{}, err
	}
	m := &bigModel{Own: true, Made: true, State: bigReady, Asked: time.Now(), Dir: filepath.Dir(first), Drive: bigMountOf(first)}
	m.Files = ownFiles(first)
	m.Name = b.nameFor(facts.Name, m.Files[0].SaveAs)
	m.bigTraits = traitsOf(facts, m.Name, m.Files[0].SaveAs)
	if m.ExpertsGB <= 0 {
		return bigAdded{}, noExperts(m.bytes())
	}
	sys := b.app.sysInfo()
	if fit := bigFitOf(m.size(), bigBudget(sys), b.driveSpeed(first, sys)); fit.State == "too_big" && !anyway {
		return bigAdded{Name: m.Name, Ask: tooSlowAsk(m.Name, fit)}, nil
	}
	m.ID = b.idFor(m.Name, "")
	m.Port = b.freePort("")
	m.Have = m.bytes()
	b.mu.Lock()
	if b.closed || b.findLocked(m.ID) != nil {
		b.mu.Unlock()
		return bigAdded{}, errors.New("Chimera is busy with that one already.")
	}
	b.models = append(b.models, m)
	b.ver++
	b.saveLocked()
	b.mu.Unlock()
	b.app.engines.forgetEngine(m.ID)
	b.app.engines.changed()
	return bigAdded{ID: m.ID, Name: m.Name}, nil
}

func tooSlowAsk(name string, fit bigFit) string {
	if fit.Have < fit.Need {
		return strings.Replace(bigTooBig(fit), "Too big for this computer: it", name+" is too big for this computer: it", 1) + " Use it anyway?"
	}
	return name + " would write only " + bigWords(fit.Tokens) + " here. Use it anyway?"
}

func noExperts(bytes int64) error {
	return fmt.Errorf("This model needs all of itself for every word, so the SSD can't help. It needs %s of memory: try it in Ollama.", gbWords(bytes+int64(bigWorkGB*1e9)))
}

// ownModelFile is the first file of the model a person points at, or why there's none there. They may name the file,
// or a folder that holds one model.
func ownModelFile(path string) (string, error) {
	path = strings.Trim(strings.TrimSpace(path), `"'`)
	if rest, ok := strings.CutPrefix(path, "file://"); ok { // as a file dragged into the field comes
		if path = strings.TrimPrefix(rest, "localhost"); strings.Contains(path, "%") {
			if p, err := url.PathUnescape(path); err == nil {
				path = p
			}
		}
	}
	path = homePath(path)
	if path == "" {
		return "", errors.New("Pick a model's file first.")
	}
	if !filepath.IsAbs(path) {
		return "", errors.New("Give the file's whole path, from the top of the drive on.")
	}
	path = filepath.Clean(path)
	st, err := os.Stat(path)
	if err != nil {
		return "", readErr(path, err)
	}
	if st.IsDir() {
		if path, err = onlyModelIn(path); err != nil {
			return "", err
		}
		if st, err = os.Stat(path); err != nil {
			return "", readErr(path, err)
		}
	}
	base := filepath.Base(path)
	if !strings.EqualFold(filepath.Ext(base), ".gguf") || !st.Mode().IsRegular() {
		return "", errBigNoGGUF
	}
	if helperName(base) {
		return "", errBigHelper
	}
	if !bigFileName(base) {
		return "", errors.New("Chimera can't use a file with that name. Give it another one, then pick it again.")
	}
	if m := ggufSplitRe.FindStringSubmatch(base); m != nil {
		of, _ := strconv.Atoi(m[3])
		if n, _ := strconv.Atoi(m[2]); n != 1 {
			return "", fmt.Errorf("This is part %d of %d. Pick part 1, with the others beside it.", n, of)
		}
		for i := 2; i <= of; i++ {
			name := fmt.Sprintf("%s-%05d-of-%s%s", m[1], i, m[3], filepath.Ext(base))
			if st, err := os.Stat(filepath.Join(filepath.Dir(path), name)); err != nil || !st.Mode().IsRegular() {
				return "", fmt.Errorf("Part %d of %d is missing: %s.", i, of, name)
			}
		}
	}
	return path, nil
}

// tableApart says whether a model is made to run with a table that isn't in any of its parts.
func tableApart(first string) bool {
	parts, err := modelParts(first)
	if err != nil {
		return false
	}
	madeFor := false
	for _, p := range parts {
		l, err := readGGUFFile(p)
		if err != nil || l.Table {
			return false
		}
		madeFor = madeFor || l.MadeFor
	}
	return madeFor
}

func readErr(path string, err error) error {
	switch {
	case errors.Is(err, os.ErrNotExist):
		if mt := bigMountOf(path); mt != "" && !bigMounted(mt) {
			return fmt.Errorf("%s isn't plugged in.", bigDriveName(mt))
		}
		return errors.New("There's no file at that place.")
	case errors.Is(err, os.ErrPermission):
		return errors.New("macOS doesn't let Chimera read that file. Allow it in System Settings, under Privacy & Security, Files and Folders, then try again.")
	}
	return fmt.Errorf("That file can't be read: %v.", err)
}

// helperName says whether a file goes with a model rather than being one, by its name: a projector (its eyes), or a
// small model that writes ahead.
func helperName(base string) bool {
	low := strings.ToLower(base)
	return strings.HasPrefix(low, "mmproj") || strings.HasPrefix(low, "mtp-")
}

// onlyModelIn is the one model in a folder.
func onlyModelIn(dir string) (string, error) {
	list, err := os.ReadDir(dir)
	if err != nil {
		return "", readErr(dir, err)
	}
	var found []string
	for _, e := range list {
		m := ggufSplitRe.FindStringSubmatch(e.Name())
		if strings.HasPrefix(e.Name(), ".") || !strings.EqualFold(filepath.Ext(e.Name()), ".gguf") || helperName(e.Name()) || m != nil && m[2] != "00001" {
			continue
		}
		found = append(found, filepath.Join(dir, e.Name()))
	}
	switch len(found) {
	case 0:
		return "", errors.New("There's no model file in that folder. It needs one that ends in .gguf.")
	case 1:
		return found[0], nil
	}
	return "", errors.New("There are several models in that folder. Pick the file of the one you want.")
}

// ownFiles are a model's files where the person has them: its parts, and beside them its projector and its draft head.
func ownFiles(first string) (out []bigFile) {
	dir := filepath.Dir(first)
	add := func(name, role string) {
		if st, err := os.Stat(filepath.Join(dir, name)); err == nil && st.Mode().IsRegular() && st.Size() > 0 && bigFileName(name) {
			out = append(out, bigFile{bigFileSpec: bigFileSpec{SaveAs: name, Role: role, Size: st.Size()}, OK: true})
		}
	}
	parts, err := modelParts(first)
	if err != nil {
		parts = []string{first}
	}
	for _, p := range parts {
		add(filepath.Base(p), "model")
	}
	list, _ := os.ReadDir(dir)
	var names []string
	for _, e := range list {
		names = append(names, e.Name())
	}
	stem := bigName(filepath.Base(first))
	if p := beside(names, stem, "mmproj"); p != "" {
		add(p, "projector")
	}
	if p := beside(names, stem, "mtp-"); p != "" {
		add(p, "draft")
	}
	return out
}

// beside is the helper file that goes with a model, of those that begin with prefix: the only one, else the one whose
// name goes on longest like the model's; "" when none of several does.
func beside(names []string, stem, prefix string) string {
	var all []string
	for _, n := range names {
		if strings.HasPrefix(strings.ToLower(n), prefix) && strings.EqualFold(filepath.Ext(n), ".gguf") {
			all = append(all, n)
		}
	}
	if len(all) == 1 {
		return all[0]
	}
	slices.Sort(all)
	best, long := "", 5
	for _, n := range all {
		a, b := lettersOf(stem), strings.TrimPrefix(lettersOf(n), lettersOf(prefix))
		k := 0
		for k < len(a) && k < len(b) && a[k] == b[k] {
			k++
		}
		if k > long {
			best, long = n, k
		}
	}
	return best
}

// traitsOf is what InferSSD says of a file, as running the model goes by it.
func traitsOf(f ssdFacts, names ...string) bigTraits {
	t := bigTraits{Context: f.Context, Thinking: f.Thinking, Start: f.DefaultLevel, AlwaysGB: float64(f.Always) / 1e9, ExpertsGB: float64(f.Experts) / 1e9,
		TablesGB: float64(f.Tables) / 1e9, TokenGB: float64(f.PerToken) / 1e9, KVKB: float64(f.ChatToken) / 1e3}
	if len(t.Thinking) > 0 && !slices.Contains(t.Thinking, t.Start) {
		t.Start = t.Thinking[len(t.Thinking)-1]
		if i := slices.Index(t.Thinking, "medium"); i >= 0 {
			t.Start = "medium"
		}
	}
	for _, n := range names {
		if t.ParamsB == 0 {
			t.ParamsB = sizeInName(strings.TrimSuffix(n, ".gguf"))
		}
	}
	return t
}

// bigLabel is a name somebody else wrote as one line of up to 60 letters.
func bigLabel(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || !unicode.IsPrint(r) }), " ")
	if r := []rune(s); len(r) > 60 {
		s = strings.TrimSpace(string(r[:60]))
	}
	return s
}

// nameFor is what a model is called here: as its file calls it, else as its file is called, and not as another one.
func (b *BigModels) nameFor(own, file string) string {
	name := bigLabel(own)
	if len(name) < 3 {
		name = firstOf(bigLabel(bigName(file)), "Model")
	}
	names := b.app.engines.names()
	for _, m := range b.all() { // also one on its way: it isn't an engine yet
		names = append(names, m.Name)
	}
	taken := func(n string) bool {
		return slices.ContainsFunc(names, func(x string) bool { return strings.EqualFold(x, n) })
	}
	if out := bigLabel(bigName(file)); taken(name) && out != "" {
		name = out
	}
	for n, base := 2, name; taken(name); n++ {
		name = fmt.Sprintf("%s %d", base, n)
	}
	return name
}

// idFor is a new engine's id for a model's name. first is its first file's SHA-256 ("" when that isn't known).
func (b *BigModels) idFor(name, first string) string {
	id := strings.Map(func(r rune) rune {
		switch {
		case r >= 'A' && r <= 'Z':
			return r + 'a' - 'A'
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.':
			return r
		}
		return '-'
	}, name)
	for strings.Contains(id, "--") {
		id = strings.ReplaceAll(id, "--", "-")
	}
	if len(id) > 40 {
		id = id[:40]
	}
	if id = strings.Trim(id, "-."); id == "" {
		id = "model"
	}
	taken := func(id string) bool {
		_, listed := bigOfferOf(id)
		return listed || b.app.engines.hasID(id) || b.find(id) != nil || b.lookedAnother(id, first)
	}
	for n, base := 2, id; taken(id); n++ {
		id = fmt.Sprintf("%s-%d", base, n)
	}
	return id
}

func (m *EngineManager) hasID(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadLocked()
	return slices.ContainsFunc(m.specs, func(s EngineSpec) bool { return s.ID == id })
}

func (m *EngineManager) names() (out []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadLocked()
	for _, s := range m.specs {
		out = append(out, s.Name)
	}
	return out
}

// usesFile is the engine that runs from a file already ("" when none does).
func (m *EngineManager) usesFile(path string) string {
	is, err := os.Stat(path)
	if err != nil {
		return ""
	}
	for _, em := range m.Models() {
		for _, p := range em.Paths {
			if p == path {
				return em.Name
			}
			if filepath.Base(p) == filepath.Base(path) {
				if st, err := os.Stat(p); err == nil && os.SameFile(st, is) {
					return em.Name
				}
			}
		}
	}
	return ""
}
