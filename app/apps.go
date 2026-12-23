package main

// Which of the person's apps are here, and which a model may use. Cards (apps_card.go) come from three places:
//
//   - Chimera carries one for each of the person's own Chimera apps (apps/<id>/card.json). Those are on from the
//     start, where the app is in one of the places the card says it's kept at.
//   - An app may hold one itself (Contents/Resources/chimera-card.json). For an app Chimera has a card for, it
//     takes that card's place, so the app's maker can change it without a new Chimera.
//   - The person may put one in <data>/apps/<id>/card.json.
//
// A card runs programs, so one of another app, or an app that turned up somewhere it isn't usually kept, counts
// only once the person switched it on in Settings. What was switched is in <data>/apps.json.
//
// Nothing is started to find an app, and nothing in Desktop, Documents or Downloads is opened: that would bring up
// macOS's own question whether Chimera may, at a moment nobody asked for anything.

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed apps/*/*.json apps/*/*.py apps/*/*.mjs
var ownCardFiles embed.FS

const (
	appsLookEvery = 15 * time.Second // how old what was found may be when it's asked for
	appToolsMost  = 12               // apps a chat gets as tools
)

// AppStore is the apps found here and what the person switched.
type AppStore struct {
	app *App
	dir string // the person's own cards

	mu      sync.Mutex
	set     appsSet
	here    []appHere
	looked  time.Time
	looking chan struct{} // closed when the look that goes on is done
	started bool          // tests that don't look have none
	turns   map[string]chan struct{}
}

// appsSet is what the person switched, in <data>/apps.json.
type appsSet struct {
	Off []string          `json:"off,omitempty"` // apps that would be on
	On  map[string]string `json:"on,omitempty"`  // apps that wouldn't be: each with where it was when they said so
}

// appHere is an app found on this computer.
type appHere struct {
	card    *appCard
	path    string // where it is
	version string
	odd     bool     // it isn't where it's usually kept: off until the person switches it on
	open    bool     // it runs now
	works   []string // the actions that work here
	why     string   // why the rest don't
}

func NewAppStore(a *App, dataDir string) *AppStore {
	s := &AppStore{app: a, dir: filepath.Join(dataDir, "apps"), turns: map[string]chan struct{}{}}
	if b, err := os.ReadFile(s.setPath()); err == nil {
		_ = json.Unmarshal(b, &s.set)
	}
	return s
}

func (s *AppStore) setPath() string { return s.dir + ".json" }

// Start has the apps looked for, now and from then on when they're asked for.
func (s *AppStore) Start() {
	s.mu.Lock()
	s.started = true
	s.mu.Unlock()
	s.lookSoon(0)
	go func() { // what a call left when Chimera was ended in the middle of it
		runs := filepath.Join(s.app.dataDir, "app-runs")
		left, _ := os.ReadDir(runs)
		for _, d := range left {
			if fi, err := d.Info(); err == nil && time.Since(fi.ModTime()) > 24*time.Hour {
				_ = os.RemoveAll(filepath.Join(runs, d.Name()))
			}
		}
	}()
}

// lookSoon has the apps looked for again in the background, when the last look is a while ago. A chat that starts
// waits for it a moment.
func (s *AppStore) lookSoon(wait time.Duration) {
	if s == nil {
		return
	}
	s.mu.Lock()
	done := s.looking
	if s.started && done == nil && time.Since(s.looked) > appsLookEvery {
		done = make(chan struct{})
		s.looking = done
		go s.lookAgain(done)
	}
	s.mu.Unlock()
	if done == nil || wait <= 0 {
		return
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
	}
}

func (s *AppStore) lookAgain(done chan struct{}) {
	here := s.look()
	s.mu.Lock()
	changed := !slices.EqualFunc(here, s.here, sameApp)
	s.here, s.looked, s.looking = here, time.Now(), nil
	s.mu.Unlock()
	close(done)
	if changed {
		s.app.notify()
	}
}

func sameApp(a, b appHere) bool {
	return a.card == b.card && a.path == b.path && a.version == b.version && a.odd == b.odd && a.open == b.open && a.why == b.why && slices.Equal(a.works, b.works)
}

// ---------- the cards ----------

// ownCards are the cards Chimera carries.
var ownCards = sync.OnceValue(func() []*appCard {
	cards, err := cardsIn(ownCardFiles)
	if err != nil {
		log.Printf("apps: %v", err) // a test keeps this from ever being said
	}
	return cards
})

// cardsIn reads the cards of a folder with one folder an app, each with the scripts beside it.
func cardsIn(files embed.FS) (out []*appCard, failed error) {
	dirs, err := files.ReadDir("apps")
	if err != nil {
		return nil, err
	}
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		b, err := files.ReadFile(path.Join("apps", d.Name(), "card.json"))
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		c, err := readCard(b)
		if err == nil && c.ID != d.Name() {
			err = fmt.Errorf("its id is %q", c.ID)
		}
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("the card in apps/%s: %w", d.Name(), err))
			continue
		}
		c.known, c.files = true, map[string][]byte{}
		beside, _ := files.ReadDir(path.Join("apps", d.Name()))
		for _, f := range beside {
			if f.Name() != "card.json" && !f.IsDir() {
				c.files[f.Name()], _ = files.ReadFile(path.Join("apps", d.Name(), f.Name()))
			}
		}
		out = append(out, c)
	}
	return out, failed
}

// cardSeen is a card's file as it was read last.
type cardSeen struct {
	mod  time.Time
	size int64
	card *appCard
}

var cardsSeen sync.Map // a file's path → cardSeen

// cardAt reads the card in a file, again only when the file changed. nil: there's none that can be used, which is
// said in the log once.
func cardAt(file string) *appCard {
	fi, err := os.Stat(file)
	if err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	if v, ok := cardsSeen.Load(file); ok {
		if was := v.(cardSeen); was.mod.Equal(fi.ModTime()) && was.size == fi.Size() {
			return was.card
		}
	}
	var c *appCard
	if fi.Size() > cardMax {
		err = fmt.Errorf("it's over %s", humanBytes(cardMax))
	} else if b, e := os.ReadFile(file); e != nil {
		err = e
	} else {
		c, err = readCard(b)
	}
	if err != nil {
		log.Printf("apps: the card %s isn't used: %v", file, err)
		c = nil
	} else {
		c.dir = filepath.Dir(file)
	}
	cardsSeen.Store(file, cardSeen{fi.ModTime(), fi.Size(), c})
	return c
}

// ---------- finding them ----------

// look finds the apps that are here: Chimera's cards' first, then other apps that hold a card, then the person's
// own cards.
func (s *AppStore) look() []appHere {
	sys := thisSystem()
	var ids []string
	for _, c := range ownCards() {
		ids = append(ids, c.Find[sys].Bundle...)
	}
	indexed := spotlight(ids)
	running := runningPrograms()
	var out []appHere
	taken := map[string]bool{} // ids
	at := map[string]bool{}    // where one of Chimera's cards found its app
	for _, c := range ownCards() {
		taken[c.ID] = true
		h, ok := s.findApp(c, indexed)
		if !ok {
			continue
		}
		if theirs := cardOf(h.path); theirs != nil && theirs.ID == c.ID {
			mine := *theirs
			mine.known, mine.Find = true, c.Find
			mine.Actions = slices.Clone(theirs.Actions)
			mine.noLess(c)
			h.card = s.sameCard(&mine, h.path)
			h.works, h.why = s.worksAt(h.card, h.path)
		}
		out = append(out, h)
		at[h.path] = true
	}
	for _, dir := range applicationFolders() {
		apps, _ := os.ReadDir(dir)
		for _, d := range apps {
			app := filepath.Join(dir, d.Name())
			if !strings.HasSuffix(d.Name(), ".app") || at[app] {
				continue
			}
			if c := cardOf(app); c != nil && !taken[c.ID] && plistNames(app, c.Find[sys].Bundle) {
				taken[c.ID] = true
				h := appHere{card: c, path: app, version: appVersion(c, app)}
				h.works, h.why = s.worksAt(c, app)
				out = append(out, h)
			}
		}
	}
	mine, _ := os.ReadDir(s.dir)
	for _, d := range mine {
		if c := cardAt(filepath.Join(s.dir, d.Name(), "card.json")); c != nil && !taken[c.ID] {
			if h, ok := s.findApp(c, spotlight(c.Find[sys].Bundle)); ok {
				taken[c.ID] = true
				out = append(out, h)
			}
		}
	}
	for i := range out {
		in := out[i].path + string(filepath.Separator)
		out[i].open = slices.ContainsFunc(running, func(p string) bool { return p == out[i].path || strings.HasPrefix(p, in) })
	}
	return out
}

// sameCard is the card an app holds as it was made ready last time, so an app that didn't change isn't taken for
// another at every look.
func (s *AppStore) sameCard(c *appCard, at string) *appCard {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, h := range s.here {
		if h.path == at && h.card.dir == c.dir && h.card.def(nil) == c.def(nil) && plainJSON(h.card) == plainJSON(c) {
			return h.card
		}
	}
	return c
}

// findApp is where a card's app is: at one of the places the card names, the first where all of it works, else
// where macOS's index has it.
func (s *AppStore) findApp(c *appCard, indexed []indexedApp) (appHere, bool) {
	find, ok := c.Find[thisSystem()]
	if !ok || c.Program.here() == "" {
		return appHere{}, false
	}
	var best *appHere
	for _, p := range appPlaces(find.Paths) {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		if len(find.Bundle) > 0 && strings.HasSuffix(p, ".app") && !macAsksToo(p) && !plistNames(p, find.Bundle) {
			continue // another app by that name
		}
		h := appHere{card: c, path: p}
		h.works, h.why = s.worksAt(c, p)
		if best == nil || len(h.works) > len(best.works) {
			best = &h
		}
		if len(h.works) == len(c.Actions) {
			break
		}
	}
	if best == nil {
		for _, x := range indexed {
			if slices.Contains(find.Bundle, x.id) && !neverApp(x.path, s.app.dataDir) {
				h := appHere{card: c, path: x.path, version: x.version, odd: true}
				h.works, h.why = s.worksAt(c, x.path)
				return h, true
			}
		}
		return appHere{}, false
	}
	best.version = appVersion(c, best.path)
	for _, x := range indexed {
		if best.version == "" && x.path == best.path {
			best.version = x.version
		}
	}
	return *best, true
}

// worksAt are the actions of a card that work with the app at this place, and why the others don't.
func (s *AppStore) worksAt(c *appCard, at string) (works []string, why string) {
	switch {
	case c.Fence != nil && !s.canFence():
		if sandboxOS == "windows" {
			return nil, "This computer has no fence to run it in. Settings, Heads can let it run without one."
		}
		return nil, "This computer has no fence to run it in: " + firstOf(bwrapStuck(), "it needs bwrap or unshare") + "."
	case c.Program.here() == "{node}" && findNode(c.Node) == "":
		return nil, fmt.Sprintf("It needs Node.js %d or newer, from nodejs.org.", max(c.Node, 1))
	case c.Program.here() == "{python}" && s.app.tools != nil && s.app.tools.looked() && s.app.tools.Path("python") == "":
		return nil, "It needs Python 3."
	case strings.HasPrefix(c.Program.here(), "{app}") && !appPart(c.Program.here(), at):
		return nil, "Its program for this isn't in it: it may be an older version."
	}
	for _, a := range c.Actions {
		missing := ""
		for _, n := range c.Needs {
			if (len(n.For) == 0 || slices.Contains(n.For, a.Name)) && !appPart(n.Path, at) {
				missing = n.Why
				if missing == "" {
					missing = "A part of it isn't there."
				}
			}
		}
		if missing != "" {
			why = missing
			continue
		}
		works = append(works, a.Name)
	}
	return works, why
}

// canFence says whether an app that needs a fence can run here: in one, or on a computer without any where the
// person chose to run Heads without.
func (s *AppStore) canFence() bool {
	return canSandbox() || s.app.config().UnsandboxedHeads
}

// appPlaces are the places a card's paths stand for, in order: {applications} is each folder a Mac keeps apps in,
// {clones} each folder people keep copies of code in, ~ the home folder, and $NAME a setting of this computer's.
func appPlaces(paths []string) []string {
	var out []string
	add := func(dir, rest string) {
		if p := filepath.Join(dir, filepath.FromSlash(rest)); filepath.IsAbs(dir) && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	for _, p := range paths {
		first, rest, _ := strings.Cut(p, "/")
		switch {
		case first == "{applications}":
			for _, d := range applicationFolders() {
				add(d, rest)
			}
		case first == "{clones}":
			for _, d := range cloneFolders {
				add(homeDir(), d+"/"+rest)
			}
		case first == "~":
			add(homeDir(), rest)
		case strings.HasPrefix(first, "$"):
			add(strings.TrimSpace(os.Getenv(first[1:])), rest)
		case filepath.IsAbs(filepath.FromSlash(p)):
			add(filepath.FromSlash(p), "")
		}
	}
	return out
}

// applicationFolders are where a Mac's apps are.
func applicationFolders() []string {
	if runtime.GOOS != "darwin" {
		return nil
	}
	return []string{systemApplications, filepath.Join(homeDir(), "Applications")}
}

// cloneFolders are where people keep copies of code, in their home folder.
var cloneFolders = []string{"chimera-tools", "", "Desktop", "Developer", "Documents", "code", "Projects", "src", "GitHub", "dev"}

// appPath is a path of a card on this computer: {app} is where the app is, and a * in the card's own part of the
// path is the first that's there.
func appPath(p, app string) string {
	rest, inApp := strings.CutPrefix(p, "{app}")
	if !inApp {
		return filepath.Clean(filepath.FromSlash(p))
	}
	full := filepath.Join(app, filepath.FromSlash(rest))
	if strings.Contains(rest, "*") {
		pattern := filepath.Join(globPlain(app), filepath.FromSlash(rest))
		if found, _ := filepath.Glob(pattern); len(found) > 0 {
			return found[0]
		}
	}
	return full
}

// appPart says whether a part of an app is there. In a folder macOS asks about, one with a * in its name is taken for
// there when the folder it's in is: finding it would list that folder, which is what brings the question up.
func appPart(p, app string) bool {
	if i := strings.Index(p, "*"); i >= 0 && macAsksToo(app) {
		p = p[:strings.LastIndex(p[:i], "/")+1]
	}
	return fileExists(appPath(p, app))
}

// globPlain is a path as filepath.Glob takes it literally.
func globPlain(p string) string {
	if runtime.GOOS == "windows" { // where nothing can be escaped, and none of these can be in a name but [
		return p
	}
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(p)
}

// neverApp says whether a place is one no app is taken from, whoever wants it: the Trash, what's thrown away, and
// folders a model's own tools may have put it in.
func neverApp(p, dataDir string) bool {
	home := homeReal()
	never := []string{"/private/tmp", "/tmp", "/private/var", "/var", dataDir}
	if inDirFold(home, p) {
		never = []string{filepath.Join(home, "Downloads"), filepath.Join(home, "Library"), filepath.Join(home, "Documents", "Chimera"), filepath.Join(home, "Chimera"), dataDir}
	}
	for _, d := range never {
		if d != "" && inDirFold(d, p) {
			return true
		}
	}
	for _, part := range strings.Split(filepath.ToSlash(p), "/") {
		if part == ".Trash" || part == ".Trashes" || part == "DerivedData" || strings.HasPrefix(part, ".") {
			return true
		}
	}
	return false
}

// cardOf is the card an app holds itself. In a folder macOS asks about before a program opens it, the card isn't
// looked at: Chimera's own stands.
func cardOf(app string) *appCard {
	if !strings.HasSuffix(app, ".app") || macAsksToo(app) {
		return nil
	}
	return cardAt(filepath.Join(app, "Contents", "Resources", "chimera-card.json"))
}

// plistNames says whether a Mac app is one of these, by its Info.plist (as text or packed: an id stands in either
// as it is).
func plistNames(app string, ids []string) bool {
	b := readHead(filepath.Join(app, "Contents", "Info.plist"), 1<<20)
	return slices.ContainsFunc(ids, func(id string) bool { return id != "" && strings.Contains(string(b), id) })
}

var appVersionRe = regexp.MustCompile(`(?i)version[\W_]{0,12}(\d+\.\d+(?:\.\d+)*)`)

// appVersion is an app's version, from its Info.plist or the file its card names, without starting it ("": it
// doesn't say, or it can't be looked at without macOS asking).
func appVersion(c *appCard, at string) string {
	if macAsksToo(at) {
		return ""
	}
	if strings.HasSuffix(at, ".app") {
		return bundleVersion(at)
	}
	if c.Version == "" {
		return ""
	}
	if m := appVersionRe.FindSubmatch(readHead(appPath(c.Version, at), 64<<10)); m != nil {
		return string(m[1])
	}
	return ""
}

// indexedApp is an app as macOS's index has it.
type indexedApp struct{ path, id, version string }

var indexLineRe = regexp.MustCompile(`^(/.*\.app)\s+kMDItemCFBundleIdentifier = (\S+)\s+kMDItemVersion = (.*)$`)

// spotlight asks a Mac's index where the apps with these ids are. It opens nothing of theirs. Tests have their own.
var spotlight = func(ids []string) []indexedApp {
	if runtime.GOOS != "darwin" || len(ids) == 0 {
		return nil
	}
	var ask []string
	for _, id := range ids {
		ask = append(ask, "kMDItemCFBundleIdentifier == '"+id+"'") // bundleIDRe: letters, digits, dots and dashes
	}
	return readIndex(runOut(3*time.Second, "/usr/bin/mdfind", "-attr", "kMDItemCFBundleIdentifier", "-attr", "kMDItemVersion", strings.Join(ask, " || ")))
}

func readIndex(out string) (apps []indexedApp) {
	for _, l := range strings.Split(out, "\n") {
		if m := indexLineRe.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			v := strings.TrimSpace(m[3])
			if v == "(null)" {
				v = ""
			}
			apps = append(apps, indexedApp{m[1], m[2], v})
		}
	}
	slices.SortFunc(apps, func(a, b indexedApp) int { return len(a.path) - len(b.path) }) // a copy lies deeper
	return apps
}

// runningPrograms are the programs that run here, by their full paths. Tests have their own.
var runningPrograms = func() []string {
	if runtime.GOOS == "windows" {
		return nil
	}
	return strings.Split(runOut(3*time.Second, "ps", "-axo", "comm="), "\n")
}

// ---------- Node.js ----------

type nodeSeenAt struct {
	mod   time.Time
	size  int64
	major int
}

var nodeSeen sync.Map // a program's path → nodeSeenAt

var nodeVersionRe = regexp.MustCompile(`^v(\d+)\.`)

// nodePlaces are where Node.js is (tests have their own).
var nodePlaces = func() []string {
	if runtime.GOOS == "windows" {
		return []string{filepath.Join(os.Getenv("ProgramFiles"), "nodejs", "node.exe"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "nodejs", "node.exe")}
	}
	out := []string{"/opt/homebrew/bin/node", "/usr/local/bin/node", "/usr/bin/node", filepath.Join(homeDir(), ".local", "bin", "node"), "/snap/bin/node"}
	own, _ := filepath.Glob(filepath.Join(homeDir(), ".nvm", "versions", "node", "*", "bin", "node"))
	slices.Reverse(own)
	return append(out, own...)
}

// findNode is a Node.js of this version or newer ("": there's none). Each is asked its version once.
func findNode(least int) string {
	for _, p := range nodePlaces() {
		fi, err := os.Stat(p)
		if err != nil || fi.IsDir() {
			continue
		}
		v, ok := nodeSeen.Load(p)
		if was, _ := v.(nodeSeenAt); !ok || !was.mod.Equal(fi.ModTime()) || was.size != fi.Size() {
			now := nodeSeenAt{mod: fi.ModTime(), size: fi.Size()}
			if m := nodeVersionRe.FindStringSubmatch(runOut(5*time.Second, p, "--version")); m != nil {
				now.major, _ = strconv.Atoi(m[1])
			}
			nodeSeen.Store(p, now)
			v = now
		}
		if m := v.(nodeSeenAt).major; m > 0 && m >= least {
			return p
		}
	}
	return ""
}

// ---------- what the person lets models use ----------

// onLocked says whether models may use an app: Chimera's own cards' unless the person switched it off, any other
// once they switched it on, where it is.
func (s *AppStore) onLocked(h appHere) bool {
	if h.card.known && !h.odd {
		return !slices.Contains(s.set.Off, h.card.ID)
	}
	return s.set.On[h.card.ID] == h.path
}

// Switch lets models use an app, or not.
func (s *AppStore) Switch(id string, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.here, func(h appHere) bool { return h.card.ID == id })
	if i < 0 {
		return errors.New("that app isn't on this computer")
	}
	set := appsSet{Off: slices.DeleteFunc(slices.Clone(s.set.Off), func(x string) bool { return x == id }), On: map[string]string{}}
	for k, v := range s.set.On {
		if k != id {
			set.On[k] = v
		}
	}
	switch h := s.here[i]; {
	case !on:
		set.Off = append(set.Off, id)
	case !h.card.known || h.odd:
		set.On[id] = h.path
	}
	b, err := json.MarshalIndent(set, "", "  ")
	if err == nil {
		err = writeFileAtomic(s.setPath(), b)
	}
	if err == nil {
		s.set = set
	}
	return err
}

// tools are the cards a chat that starts now gets: the apps that are here, work and may be used.
func (s *AppStore) tools() []ToolCard {
	if s == nil {
		return nil
	}
	s.lookSoon(0)
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []ToolCard
	for _, h := range s.here {
		if s.onLocked(h) && len(h.works) > 0 && len(out) < appToolsMost {
			out = append(out, ToolCard{ID: h.card.ID, Def: h.card.def(h.works)})
		}
	}
	return out
}

// get is the app a chat's tool is of, as it is now. off: the person switched it off since.
func (s *AppStore) get(id string) (h appHere, off, ok bool) {
	if s == nil {
		return appHere{}, false, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.here, func(h appHere) bool { return h.card.ID == id })
	if i < 0 {
		return appHere{}, false, false
	}
	return s.here[i], !s.onLocked(s.here[i]), true
}

// AppView is an app for Settings and Session.
type AppView struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	What    string   `json:"what"`
	Version string   `json:"version,omitempty"`
	Where   string   `json:"where"`
	On      bool     `json:"on"`
	Open    bool     `json:"open,omitempty"`
	Odd     bool     `json:"odd,omitempty"`   // not where it's usually kept
	Known   bool     `json:"known,omitempty"` // Chimera has a card for it
	Free    []string `json:"free,omitempty"`  // what a model does with it without asking
	Asks    []string `json:"asks,omitempty"`  // what it asks for first
	Each    []string `json:"each,omitempty"`  // and what it asks for every time
	Why     string   `json:"why,omitempty"`   // why some of it, or all, doesn't work here
	Fenced  bool     `json:"fenced"`
}

// View is the apps for the page.
func (s *AppStore) View() []AppView {
	s.lookSoon(0)
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []AppView{}
	for _, h := range s.here {
		v := AppView{ID: h.card.ID, Name: h.card.Name, What: h.card.What, Version: h.version, Where: tellPath(h.path), On: s.onLocked(h), Open: h.open, Odd: h.odd,
			Known: h.card.known, Why: h.why, Fenced: h.card.Fence != nil}
		for _, a := range h.card.Actions {
			switch {
			case !slices.Contains(h.works, a.Name):
			case a.Effect == appTells || a.Effect == appMakes:
				v.Free = append(v.Free, a.Name)
			case a.Effect == appSends:
				v.Each = append(v.Each, a.Name)
			default:
				v.Asks = append(v.Asks, a.Name)
			}
		}
		out = append(out, v)
	}
	return out
}

// turn waits until no other call uses an app: one at a time, for some keep a scene or a song open in a folder of
// their own. Waiting is said once.
func (s *AppStore) turn(done <-chan struct{}, id string, waiting func()) (leave func(), ok bool) {
	s.mu.Lock()
	t := s.turns[id]
	if t == nil {
		t = make(chan struct{}, 1)
		s.turns[id] = t
	}
	s.mu.Unlock()
	select {
	case t <- struct{}{}:
		return func() { <-t }, true
	default:
	}
	waiting()
	select {
	case t <- struct{}{}:
		return func() { <-t }, true
	case <-done:
		return nil, false
	}
}
