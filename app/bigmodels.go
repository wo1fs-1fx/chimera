package main

// The big models this computer has, or is getting: more than fits in its memory, so InferSSD (ssd_program.go)
// reads them from the drive as they write. A person presses Download on one of the list's (bigmodels_list.go),
// or points at a model file they have, and it's in the model picker like any other: each one that's ready is an
// engine (engineSpecs), beside engines.json, which stays the person's own.
//
// Everything about them is kept in big-models.json. A download that isn't done goes on by itself when Chimera is
// opened again, whatever ended it, unless the person stopped it (bigmodels_get.go).

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Where a model stands (bigModel.State). One that's to be here is getting, whether it's its turn or not and
// whether its drive is there or not.
const (
	bigGetting = "getting"
	bigStopped = "stopped" // by a person
	bigFailed  = "failed"  // Why says what a person has to do first
	bigReady   = "ready"
)

// bigFile is one of a model's files.
type bigFile struct {
	bigFileSpec
	OK    bool `json:"ok,omitempty"`    // it has its name, and was checked
	Wrong int  `json:"wrong,omitempty"` // how often it came out wrong
}

// bigModel is one model here, or on its way.
type bigModel struct {
	ID    string    `json:"id"` // its engine's
	Name  string    `json:"name"`
	Offer string    `json:"offer,omitempty"` // which of the list it is ("": from elsewhere)
	Build string    `json:"build,omitempty"`
	Page  string    `json:"page,omitempty"`  // the page on Hugging Face it's from, for one that isn't in the list
	Dir   string    `json:"dir"`             // the folder its files are in, side by side
	Drive string    `json:"drive,omitempty"` // where the drive that's on is mounted ("": this computer's own)
	Made  bool      `json:"made,omitempty"`  // its folder was made: one that isn't there any more is on a drive that's away
	Files []bigFile `json:"files"`           // the model's first part first
	Port  int       `json:"port,omitempty"`
	Have  int64     `json:"have,omitempty"` // how much of it was on its drive when its download last ended, in bytes
	State string    `json:"state"`
	Why   string    `json:"why,omitempty"`
	Asked time.Time `json:"asked"`         // when its download was last asked for: that's the order they come in
	Own   bool      `json:"own,omitempty"` // a file the person has, used where it is: never deleted
	bigTraits

	removing bool // somebody pressed Remove
	off      bool // its server has stopped for that: it's none of the engines any more
}

func (m *bigModel) copy() *bigModel {
	c := *m
	c.Files = slices.Clone(m.Files)
	return &c
}

func (m *bigModel) path(f bigFile) string { return filepath.Join(m.Dir, f.SaveAs) }

// first is the file InferSSD is given: the others are found beside it.
func (m *bigModel) first() string { return m.path(m.Files[0]) }

// role is the path of the file with that job ("" when there's none).
func (m *bigModel) role(job string) string {
	for _, f := range m.Files {
		if f.Role == job {
			return m.path(f)
		}
	}
	return ""
}

func (m *bigModel) bytes() (n int64) {
	for _, f := range m.Files {
		n += f.Size
	}
	return n
}

// onDisk is how much of it is on its drive, as far as was written down.
func (m *bigModel) onDisk() (n int64) {
	if !m.Made {
		return 0
	}
	for _, f := range m.Files {
		if f.OK || sizeIs(m.path(f), f.Size) {
			n += f.Size
		} else {
			n += bigPartHas(m.path(f), f.Size, f.SHA256)
		}
	}
	return n
}

// bigLook is a model on Hugging Face that somebody has just looked at.
type bigLook struct {
	model *bigModel
	at    time.Time
}

// BigModels keeps them.
type BigModels struct {
	app  *App
	path string // big-models.json

	mu     sync.Mutex
	drive  string      // where the last one went ("": this computer's own drive)
	models []*bigModel // in the order they were added
	ver    int         // goes up when what the engines are made of changes
	open   bool        // Chimera is up: downloads may go on
	closed bool        // it quits
	run    *bigRun     // the download under way, one at a time (bigmodels_get.go)
	look   *time.Timer // set while one waits for its drive
	held   map[string]int
	looks  map[string]bigLook // pages somebody has just looked at (bigmodels_add.go)
}

// bigSaved is big-models.json.
type bigSaved struct {
	Drive  string      `json:"drive,omitempty"`
	Models []*bigModel `json:"models"`
}

func NewBigModels(app *App, dataDir string) *BigModels {
	b := &BigModels{app: app, path: filepath.Join(dataDir, "big-models.json"), held: map[string]int{}, looks: map[string]bigLook{}}
	raw, err := os.ReadFile(b.path)
	if err != nil {
		return b
	}
	var s bigSaved
	if err := json.Unmarshal(raw, &s); err != nil { // the models stay on the drive, and Download finds them there
		log.Printf("big models: big-models.json can't be read, so it's put aside: %v", err)
		_ = os.Rename(b.path, b.path+".unreadable")
		return b
	}
	b.drive = s.Drive
	for _, m := range s.Models {
		if m == nil || !m.sound() || b.findLocked(m.ID) != nil {
			log.Printf("big models: an entry of big-models.json makes no sense, and is left out")
			continue
		}
		b.models = append(b.models, m)
	}
	return b
}

// sound says whether an entry is one that Chimera writes: its files' names lead nowhere but into its folder.
func (m *bigModel) sound() bool {
	if !validEngineID(m.ID) || m.Name == "" || !filepath.IsAbs(m.Dir) || len(m.Files) == 0 ||
		!slices.Contains([]string{bigGetting, bigStopped, bigFailed, bigReady}, m.State) {
		return false
	}
	for _, f := range m.Files {
		if !bigFileName(f.SaveAs) || f.Size <= 0 {
			return false
		}
	}
	return true
}

// bigFileName says whether a name is one a model's file may have in its folder.
func bigFileName(s string) bool {
	return s != "" && len(s) <= 200 && !strings.HasPrefix(s, ".") && !strings.ContainsAny(s, "/\\:") && !strings.ContainsFunc(s, unicode.IsControl) &&
		strings.EqualFold(filepath.Ext(s), ".gguf")
}

func (b *BigModels) saveLocked() {
	raw, _ := json.MarshalIndent(bigSaved{Drive: b.drive, Models: b.models}, "", "  ")
	err := writeFileAtomic(b.path, raw)
	if err == nil { // and the drive keeps it, or a crash could leave an empty file and nobody knew of the downloads
		var f *os.File
		if f, err = os.OpenFile(b.path, os.O_RDWR, 0); err == nil {
			err = bigKeep(f)
			f.Close()
		}
	}
	if err != nil {
		log.Printf("big models: big-models.json can't be written: %v", err)
	}
}

func (b *BigModels) findLocked(id string) *bigModel {
	for _, m := range b.models {
		if m.ID == id {
			return m
		}
	}
	return nil
}

func (b *BigModels) find(id string) *bigModel {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if m := b.findLocked(id); m != nil {
		return m.copy()
	}
	return nil
}

// change changes one that's still here, and writes it down.
func (b *BigModels) change(id string, fn func(*bigModel)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if m := b.findLocked(id); m != nil {
		fn(m)
		b.saveLocked()
	}
}

// all is a copy of every one of them.
func (b *BigModels) all() []*bigModel {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]*bigModel, len(b.models))
	for i, m := range b.models {
		out[i] = m.copy()
	}
	return out
}

// whyNot says why this computer can't run a big model ("" when it can). It's asked all the time.
func (b *BigModels) whyNot() string {
	if b.app.ssd == nil {
		return "This build of Chimera came without InferSSD, the program that runs these models."
	}
	return b.app.ssd.WhyNot()
}

// ---------- as engines ----------

// bigsOf is the big models, for the parts that also run in an app without any (runDrivesCLI, tests): nil then, and
// everything those ask of it does nothing.
func (a *App) bigsOf() *BigModels {
	if a == nil {
		return nil
	}
	return a.bigs
}

// version changes whenever what engineSpecs gives does. The engines ask with their lock held (reloadLocked), so
// neither of the two may ever ask the engines anything.
func (b *BigModels) version() int {
	if b == nil {
		return 0
	}
	n := 0
	if b.app.sysInfo().RAMGB > 0 { // how big a window it starts with goes by the memory
		n++
	}
	if b.whyNot() == "" {
		n += 2
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ver*4 + n
}

// engineSpecs are the engines of those that are ready.
func (b *BigModels) engineSpecs() []EngineSpec {
	if b == nil || b.whyNot() != "" {
		return nil
	}
	sys := b.app.sysInfo()
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []EngineSpec
	for _, m := range b.models {
		if m.State != bigReady || m.off {
			continue
		}
		start, most, answer := bigWindows(sys.RAMGB, bigBudget(sys), m.KVKB*1000, m.Context, m.Stretch)
		s := b.app.ssd.Spec(ssdModel{ID: m.ID, Name: m.Name, First: m.first(), Vision: m.role("projector"), Port: m.Port,
			Context: start, MaxContext: most, MaxTokens: answer, Thinking: m.Thinking, DefaultThinking: m.Start, ThinkingOff: m.Off,
			ChatToken: int64(m.KVKB * 1000)})
		s.ID, s.Name, s.Port, s.Installed = m.ID, m.Name, m.Port, true
		s.MaxContext, s.ParamsB = most, m.ParamsB
		out = append(out, s)
	}
	return out
}

// freePort is one for a model's server that nothing else has: well away from the ones people give theirs, and a
// cable pair's. The engines are asked, so it's never called with b.mu held.
func (b *BigModels) freePort(but string) int {
	taken := b.app.engines.Ports()
	for _, m := range b.all() {
		if m.ID != but {
			taken[m.Port] = true
		}
	}
	p := bigFirstPort
	for taken[p] || portBusy(p) {
		p++
	}
	return p
}

var bigFirstPort = 8120 // a variable, for tests

// newPort gives a model's server another port, when something else sits on the one it had.
func (b *BigModels) newPort(id string) int {
	p := b.freePort("") // not the one it has either
	b.change(id, func(m *bigModel) { m.Port = p; b.ver++ })
	log.Printf("big models: %s's port was taken; it has %d now", id, p)
	return p
}

// ---------- the one the person set up themselves ----------

// isBig says whether engine id is one of these, rather than one of engines.json's.
func (m *EngineManager) isBig(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.getLocked(id)
	return ok && e.spec.Installed
}

// setUpAs is the engine in engines.json that is an offer's model already, by its name, id or files' names ("" when
// none is). Only names are held against each other: no drive is asked.
func (m *EngineManager) setUpAs(same []string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadLocked()
	for _, s := range m.fileSpecs {
		names := []string{s.ID, s.Name}
		for _, p := range s.ModelPaths {
			names = append(names, filepath.Base(p), filepath.Base(filepath.Dir(p)))
		}
		for _, n := range names {
			if sameModel(n, same) {
				return firstOf(s.Name, s.ID)
			}
		}
	}
	return ""
}

// runsFrom is the engine in engines.json that runs from a file of that name ("" when none does).
func (m *EngineManager) runsFrom(name string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadLocked()
	for _, s := range m.fileSpecs {
		if slices.ContainsFunc(s.ModelPaths, func(p string) bool { return strings.EqualFold(filepath.Base(p), name) }) {
			return firstOf(s.Name, s.ID)
		}
	}
	return ""
}

// theirsOn are the engines in engines.json that load one of these files now.
func (m *EngineManager) theirsOn(files []string) (out []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadLocked()
	for _, s := range m.specs {
		if p, _ := s.modelPath(); !s.Installed && slices.Contains(files, p) {
			out = append(out, s.Name)
		}
	}
	return out
}

// copiesOf are the copies of an engine's model that Chimera made (drives.go), the newest first.
func (m *EngineManager) copiesOf(id string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadLocked()
	return slices.Clone(m.settings[bigKey(id)].Copies)
}

// dropCopy forgets one of them.
func (m *EngineManager) dropCopy(id, path string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadLocked()
	if err := m.changeSettingLocked(bigKey(id), func(s *engineSetting) {
		s.Copies = slices.DeleteFunc(s.Copies, func(p string) bool { return p == path })
	}); err != nil {
		log.Printf("engines: %s's settings couldn't be changed: %v", id, err)
	}
}

// copiesOn are the names of the drives with one, and which of them aren't plugged in.
func (m *EngineManager) copiesOn(id string) (on, away []string) {
	for _, p := range m.copiesOf(id) {
		mount := bigMountOf(p)
		name := bigDriveName(mount)
		if slices.Contains(on, name) {
			continue
		}
		if on = append(on, name); mount != "" && !bigMounted(mount) {
			away = append(away, name)
		}
	}
	return on, away
}

func sameModel(name string, same []string) bool {
	name = lettersOf(name)
	return slices.ContainsFunc(same, func(s string) bool { return strings.Contains(name, s) })
}

// ---------- asked for, stopped, removed ----------

// Download gets a model of the list, onto the drive mounted at to ("": this computer's own), or goes on with one
// that was stopped or couldn't.
func (b *BigModels) Download(id, to string) error {
	if why := b.whyNot(); why != "" {
		return errors.New(why)
	}
	if m := b.find(id); m != nil {
		return b.goOn(m)
	}
	m, err := b.planned(id)
	if err != nil {
		return err
	}
	return b.add(m, to)
}

// planned is the model an id stands for before it's here: one of the list, in the build for this computer, or one
// whose page somebody has just looked at (bigmodels_add.go).
func (b *BigModels) planned(id string) (*bigModel, error) {
	if m := b.find(id); m != nil {
		return m, nil
	}
	b.mu.Lock()
	look, ok := b.looks[id]
	b.mu.Unlock()
	if ok {
		m := look.model.copy()
		m.Name = b.nameFor(m.Name, m.Files[0].SaveAs) // another build of it may have come since
		return m, nil
	}
	o, ok := bigOfferOf(id)
	if !ok {
		return nil, errors.New("Chimera has forgotten that one. Press Add to look at its page again.")
	}
	if name := b.app.engines.setUpAs(o.Same); name != "" {
		return nil, fmt.Errorf("%s is set up on this computer already, in engines.json.", name)
	}
	build := o.buildFor(b.app.sysInfo().RAMGB)
	m := &bigModel{ID: o.ID, Name: o.Name, Offer: o.ID, Build: build.Build, bigTraits: build.bigTraits}
	for _, f := range build.Files {
		m.Files = append(m.Files, bigFile{bigFileSpec: f})
	}
	return m, nil
}

// add puts a model that isn't here yet on its way.
func (b *BigModels) add(m *bigModel, to string) error {
	if why := b.noRoom(to, m.bytes(), m.ID, m.biggest()); why != "" {
		return errors.New(why)
	}
	root := to
	if to == "" {
		root = b.home()
	}
	m.Drive, m.Dir, m.State, m.Asked = to, filepath.Join(root, bigFolderName(m.Name)), bigGetting, time.Now()
	b.mu.Lock()
	if b.closed || b.findLocked(m.ID) != nil {
		b.mu.Unlock()
		return nil // a second click
	}
	b.models = append(b.models, m)
	b.drive = to
	b.saveLocked()
	b.mu.Unlock()
	log.Printf("big models: getting %s: %s to %s", m.Name, gbWords(m.bytes()), firstOf(to, "this computer's drive"))
	b.kick()
	b.app.notifyPages()
	return nil
}

func (b *BigModels) goOn(m *bigModel) error {
	lost := m.lost() // then it begins again, in a new folder
	if m.State == bigReady || m.State == bigGetting && !lost {
		return nil
	}
	if m.Drive == "" || bigMounted(m.Drive) { // one that's away has its room looked at when it's back
		if why := b.noRoom(m.Drive, m.bytes()-m.onDisk(), m.ID, 0); why != "" {
			b.change(m.ID, func(m *bigModel) {
				if m.State == bigFailed {
					m.Why = why // its card had how much was missing then
				}
			})
			return errors.New(why)
		}
	}
	b.change(m.ID, func(m *bigModel) {
		if m.State == bigReady || m.removing {
			return
		}
		m.State, m.Why, m.Asked = bigGetting, "", time.Now()
		m.Made = m.Made && !lost
		for i := range m.Files {
			m.Files[i].Wrong = 0
		}
	})
	b.kick()
	b.app.notifyPages()
	return nil
}

func (m *bigModel) biggest() (n int64) {
	for _, f := range m.Files {
		n = max(n, f.Size)
	}
	return n
}

// withHoles lets a file have parts that aren't written yet and take no room. Elsewhere than on Windows every file may
// (bigmodels_windows.go).
var withHoles = func(*os.File) {}

// home is the folder for the models on this computer's own drive.
func (b *BigModels) home() string { return filepath.Join(b.app.dataDir, "models") }

// bigFolderName is a model's name as a folder can have it.
func bigFolderName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, name)
	return firstOf(strings.Trim(name, ". -"), "Model")
}

// StopGetting stops a download: what came of it stays, for when a person presses Go on.
func (b *BigModels) StopGetting(id string) {
	b.mu.Lock()
	m, r := b.findLocked(id), b.run
	if m == nil || m.State != bigGetting {
		b.mu.Unlock()
		return
	}
	mine := r != nil && r.id == id
	if mine && r.past() { // everything is here: only the getting ready is called off
		b.mu.Unlock()
		r.stepAside()
		return
	}
	m.State = bigStopped
	b.saveLocked()
	b.mu.Unlock()
	if mine {
		r.end(errBigStop)
	}
	log.Printf("big models: %s's download was stopped", id)
	b.app.notifyPages()
}

// bigGone is what Remove did.
type bigGone struct {
	Name  string `json:"name"`
	Freed int64  `json:"freed"`          // bytes there's room for again
	Left  string `json:"left,omitempty"` // the drives files of it are still on: not plugged in, or Chimera may not delete them
	Own   bool   `json:"own,omitempty"`  // the person's own file: it stays
}

// goes are the files of it that Remove deletes, as an engine loads them: the copies Chimera made, and the model itself
// unless the person picked it.
func (m *bigModel) goes(copies []string) []string {
	if m.Own {
		return copies
	}
	return append(slices.Clone(copies), m.first())
}

var errBigBusy = errors.New("The drives have something to do just now. Wait until that's done.")

// Remove takes a model off this computer: its server first, since nothing could stop that once the engine is
// gone; then its files, the copies Chimera made of it (drives.go), its settings, and what InferSSD keeps of its
// chats. A file the person picked stays where it is.
func (b *BigModels) Remove(id string) (bigGone, error) {
	if b.app.drives.busy() { // it may be copied just now
		return bigGone{}, errBigBusy
	}
	b.mu.Lock()
	m, r := b.findLocked(id), b.run
	if m == nil || m.removing {
		b.mu.Unlock()
		return bigGone{}, errors.New("It's gone already.")
	}
	m.removing = true
	b.mu.Unlock()
	if r != nil && r.id == id {
		r.end(errBigStop)
	}
	m = b.find(id)
	gone := bigGone{Name: m.Name, Own: m.Own}
	copies := b.app.engines.copiesOf(id)
	// The person may have given an engine of their own that id since: theirs goes on, unless it's still Chimera's server.
	if m.State == bigReady && (b.app.engines.isBig(id) || slices.Contains(m.goes(copies), b.app.engines.RunningFrom()[id])) {
		b.stopForGood(id)
	}
	b.app.engines.forgetEngine(id)
	var left []string
	from := func(dir, drive string) {
		away := func() bool { return drive != "" && !bigMounted(drive) }
		stays := away()
		if !stays {
			var n int64
			n, stays = m.deleteFiles(dir)
			gone.Freed += n
			stays = stays || away() // pulled out meanwhile
		}
		if name := bigDriveName(drive); stays && !slices.Contains(left, name) {
			left = append(left, name)
		}
	}
	if !m.Own && m.Made { // (one that never began has no folder yet: what's in one of its name is somebody else's)
		from(m.Dir, m.Drive)
	}
	for _, c := range copies {
		if dir := filepath.Dir(c); dir != m.Dir {
			from(dir, bigMountOf(c))
		}
	}
	gone.Left = strings.Join(left, " and ")
	if b.app.ssd != nil && m.State == bigReady {
		b.app.ssd.Forget(m.first())
	}
	b.mu.Lock()
	b.models = slices.DeleteFunc(b.models, func(x *bigModel) bool { return x.ID == id })
	b.ver++
	b.saveLocked()
	b.mu.Unlock()
	log.Printf("big models: %s is removed (%d MB free again, files of it left on %q)", m.Name, gone.Freed/1e6, gone.Left)
	b.app.engines.changed()
	b.kick()
	return gone, nil
}

// stopForGood stops a model's server and takes its engine off the list, so that nobody starts it again. Somebody may
// have just then.
func (b *BigModels) stopForGood(id string) {
	for range 5 {
		b.app.engines.Stop(id)
		if b.offList(id, true); !b.app.engines.up(id) {
			return
		}
		b.offList(id, false)
	}
	log.Printf("big models: %s keeps being started while it's removed", id)
}

func (b *BigModels) offList(id string, off bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if m := b.findLocked(id); m != nil {
		m.off = off
	}
	b.ver++
}

// RemoveCopy deletes a model's files in one of the places it's in, when it's whole in another that's there now: that's
// how one is moved, once Drives has copied it (drives.go). path is its first file there.
func (b *BigModels) RemoveCopy(id, path string) (freed int64, err error) {
	m := b.find(id)
	if m == nil || m.State != bigReady || m.removing || !b.app.engines.isBig(id) {
		return 0, errors.New("It's gone already.")
	}
	if b.app.drives.busy() {
		return 0, errBigBusy
	}
	known, other := false, ""
	for _, p := range append([]string{m.first()}, b.app.engines.copiesOf(id)...) {
		if p == path {
			known = true
		} else if other == "" && m.wholeIn(filepath.Dir(p)) {
			other = p
		}
	}
	home := path == m.first()
	switch {
	case !known:
		return 0, errors.New("There's no copy of it in that place any more.")
	case home && m.Own:
		return 0, errors.New("That's your own file: it stays where it is.")
	case other == "":
		return 0, fmt.Errorf("%s is nowhere else that Chimera can reach now, so this one stays.", m.Name)
	}
	dir, drive := filepath.Dir(path), bigMountOf(path)
	if drive != "" && !bigMounted(drive) {
		return 0, fmt.Errorf("%s isn't plugged in any more.", bigDriveName(drive))
	}
	b.stopForGood(id)
	freed, left := m.deleteFiles(dir)
	whole := left && m.wholeIn(dir)
	switch {
	case whole: // it stays one of its places
	case home:
		b.app.engines.dropCopy(id, other) // that's where it's at from now on
		b.change(id, func(m *bigModel) { m.Dir, m.Drive = filepath.Dir(other), bigMountOf(other) })
	default:
		b.app.engines.dropCopy(id, path)
	}
	b.offList(id, false)
	b.app.engines.changed()
	switch {
	case whole:
		return 0, fmt.Errorf("Chimera couldn't delete %s on %s, so it stays there.", m.Name, bigDriveName(drive))
	case left:
		return 0, fmt.Errorf("Chimera couldn't delete all of %s on %s. What's left of it is in %s.", m.Name, bigDriveName(drive), dir)
	}
	log.Printf("big models: %s's files in %s are removed (%s free again); it's loaded from %s", m.Name, dir, gbWords(freed), other)
	return freed, nil
}

// wholeIn says whether all of a model's files are in a folder.
func (m *bigModel) wholeIn(dir string) bool {
	return !slices.ContainsFunc(m.Files, func(f bigFile) bool { return !sizeIs(filepath.Join(dir, f.SaveAs), f.Size) })
}

// up says whether an engine's server runs or is being started, on the list or not.
func (m *EngineManager) up(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadLocked()
	e := m.engines[id]
	return e != nil && (e.cmd != nil || e.starting != nil)
}

// deleteFiles deletes the model's files in a folder, whole or not, and the folder when nothing else is in it. It
// says how many bytes that gave back, and whether something with one of their names is there still: what can't be
// deleted, and what isn't of this model. That's a whole file of another size, and one that was never checked, as it was
// there before the model's download came to it.
func (m *bigModel) deleteFiles(dir string) (freed int64, left bool) {
	there := func(p string) bool { _, err := os.Lstat(p); return !errors.Is(err, fs.ErrNotExist) }
	for _, f := range m.Files {
		if !bigFileName(f.SaveAs) {
			continue
		}
		path := filepath.Join(dir, f.SaveAs)
		part := bigPartName(path)
		all := append(bigNotes(part), part, filepath.Join(dir, "._"+filepath.Base(part)))
		if !there(path) || sizeIs(path, f.Size) && (f.OK || m.State == bigReady) {
			all = append(all, path, filepath.Join(dir, "._"+f.SaveAs))
		}
		for _, p := range all {
			st, err := os.Lstat(p)
			if err != nil || !st.Mode().IsRegular() {
				continue
			}
			n := onDrive(st)
			if err := os.Remove(p); err != nil {
				log.Printf("big models: %s couldn't be deleted: %v", p, err)
				continue
			}
			freed += n
		}
		left = left || there(path) || there(part)
	}
	if rest, err := os.ReadDir(dir); err == nil {
		for _, e := range rest {
			if !findersOwn(e.Name()) {
				return freed, left
			}
		}
		for _, e := range rest {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
		_ = os.Remove(dir)
	}
	return freed, left
}

// forgetEngine clears what a person had set for a big model (its window, who may use it, the copies of it on other
// drives) and how fast it was here: the next one of that name is another. Nothing of an engine of theirs with that id
// goes.
func (m *EngineManager) forgetEngine(id string) {
	m.mu.Lock()
	m.reloadLocked()
	if _, ok := m.settings[bigKey(id)]; ok {
		if err := m.changeSettingLocked(bigKey(id), func(s *engineSetting) { *s = engineSetting{} }); err != nil {
			log.Printf("engines: %s's settings couldn't be cleared: %v", id, err)
		}
	}
	e, ok := m.getLocked(id)
	theirs := ok && !e.spec.Installed
	m.mu.Unlock()
	if m.app.perf != nil && !theirs {
		m.app.perf.forget(enginePrefix + id)
	}
}

// forget drops what's known of a model's speed.
func (p *PerfStore) forget(model string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.m[normModel(model)]; !ok {
		return
	}
	delete(p.m, normModel(model))
	if raw, err := json.MarshalIndent(p.m, "", "  "); err == nil {
		_ = writeFileAtomic(p.path, raw)
	}
}

// ---------- what else happens to drives (drives.go) ----------

// besides are the files a model needs beside its parts, for whoever copies it from where first is: its projector and its
// draft head.
func (m *bigModel) besides(first string) (out []string) {
	for _, f := range m.Files {
		if p := filepath.Join(filepath.Dir(first), f.SaveAs); (f.Role == "projector" || f.Role == "draft") && fileExists(p) {
			out = append(out, p)
		}
	}
	return out
}

// copyFolder is the folder a copy of a model gets on the drive mounted at root: a new one, or the one an earlier copy of
// it was made in. Whatever else has that name there stays as it is, this very model too, since Remove deletes a copy.
func (b *BigModels) copyFolder(m *bigModel, root string) (string, error) {
	all, copies := b.all(), b.app.engines.copiesOf(m.ID)
	for n := 1; ; n++ {
		dir := filepath.Join(root, bigFolderName(m.Name))
		if n > 1 {
			dir = fmt.Sprintf("%s %d", dir, n)
		}
		if slices.ContainsFunc(copies, func(p string) bool { return filepath.Dir(p) == dir }) {
			return dir, nil
		}
		if slices.ContainsFunc(all, func(o *bigModel) bool { return o.Dir == dir }) {
			continue
		}
		if free, err := unusedFolder(dir); err != nil || free {
			return dir, err
		}
	}
}

// unusedFolder says whether there's no folder at a place, or one with nothing in it but hidden files.
func unusedFolder(dir string) (bool, error) {
	st, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil || !st.IsDir() {
		return false, err
	}
	list, err := os.ReadDir(dir)
	return err == nil && !slices.ContainsFunc(list, func(e os.DirEntry) bool { return !strings.HasPrefix(e.Name(), ".") }), err
}

// erased is told that everything on the drives mounted there is gone: a model that was on one of them is loaded
// from the copy there still is of it, else it's off Chimera.
func (b *BigModels) erased(mounts []string) {
	if b == nil {
		return
	}
	on := func(path string) bool {
		return slices.ContainsFunc(mounts, func(mt string) bool { return mt != "/" && inside(path, mt) })
	}
	for _, m := range b.all() {
		if !on(m.Dir) {
			continue
		}
		b.mu.Lock()
		r := b.run
		if x := b.findLocked(m.ID); x != nil && x.State != bigReady {
			x.removing = true // so that its download isn't begun again
		}
		b.mu.Unlock()
		if r != nil && r.id == m.ID {
			r.end(errBigGone)
		}
		var left string
		if m.State == bigReady {
			if b.app.engines.isBig(m.ID) {
				b.app.engines.Stop(m.ID)
			}
			left = b.app.engines.takeCopy(m.ID)
		}
		b.mu.Lock()
		if left != "" {
			if x := b.findLocked(m.ID); x != nil {
				x.Dir, x.Drive = filepath.Dir(left), bigMountOf(left)
			}
			log.Printf("big models: %s was on a drive that's erased; it's loaded from %s now", m.Name, left)
		} else {
			b.models = slices.DeleteFunc(b.models, func(x *bigModel) bool { return x.ID == m.ID })
			log.Printf("big models: %s was on a drive that's erased, so it's off Chimera", m.Name)
		}
		b.ver++
		b.saveLocked()
		b.mu.Unlock()
		if left == "" && m.State == bigReady {
			b.app.engines.forgetEngine(m.ID)
			if b.app.ssd != nil {
				b.app.ssd.Forget(m.first())
			}
		}
		b.app.engines.changed()
	}
}

// takeCopy is the newest copy of an engine's model that's there: it stops being a copy, since it's the one its
// model is at from now on ("" when there's none).
func (m *EngineManager) takeCopy(id string) (copy string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadLocked()
	for _, p := range m.settings[bigKey(id)].Copies {
		if fileExists(p) {
			copy = p
			break
		}
	}
	if copy == "" { // else one on a drive that isn't plugged in now: the model waits for that
		for _, p := range m.settings[bigKey(id)].Copies {
			if mt := bigMountOf(p); mt != "" && !bigMounted(mt) {
				copy = p
				break
			}
		}
	}
	if copy != "" {
		_ = m.changeSettingLocked(bigKey(id), func(s *engineSetting) {
			s.Copies = slices.DeleteFunc(s.Copies, func(p string) bool { return p == copy })
		})
	}
	return copy
}

// hold keeps downloads off the drives mounted there, while they're ejected or erased: the one under way ends first, so
// that no file of it is open. It goes on by itself when they're back, or when release is called and they still are there.
func (b *BigModels) hold(mounts []string) (release func()) {
	if b == nil || len(mounts) == 0 {
		return func() {}
	}
	b.mu.Lock()
	for _, mt := range mounts {
		b.held[mt]++
	}
	r := b.run
	var m *bigModel
	if r != nil {
		m = b.findLocked(r.id)
	}
	onIt := m != nil && slices.Contains(mounts, m.Drive)
	b.mu.Unlock()
	if onIt {
		log.Printf("big models: %s's download waits while its drive is ejected or erased", r.id)
		r.end(errBigGone)
	}
	return sync.OnceFunc(func() {
		b.mu.Lock()
		for _, mt := range mounts {
			if b.held[mt]--; b.held[mt] <= 0 {
				delete(b.held, mt)
			}
		}
		b.mu.Unlock()
		b.kick()
	})
}

// ---------- when an engine starts (EngineManager.launch) ----------

const bigMeasuring = "Getting it ready: measuring this computer and the drive (a few minutes)…"

// stepAside ends a measuring that's under way: an engine is about to start.
func (b *BigModels) stepAside() {
	if b == nil {
		return
	}
	b.mu.Lock()
	r := b.run
	b.mu.Unlock()
	if r != nil && r.past() {
		r.stepAside()
	}
}
