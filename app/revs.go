package main

import (
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Every open window shows what changed, wherever it was changed, without being opened again
// (web/live.js). Most of what a window draws comes with the state (live.go). The rest it asks for by
// itself: the chats, the open chat, the groups, the skills, the styles, Docs, the shelf, the library,
// the paired phones and a folder's notes file. revs counts the changes to those: a window hears that
// a count moved ("event: rev") and asks again for what it's showing.

// What's counted, besides each chat by itself.
const (
	revChats   = "chats"
	revGroups  = "groups"
	revSkills  = "skills"
	revStyles  = "styles"
	revDocs    = "docs"
	revShelf   = "shelf"
	revLibrary = "library" // changed from this computer; another computer's changes come with the state
	revPhones  = "phones"
	revNotes   = "notes"  // a folder's notes file, written here
	revGrants  = "grants" // what models may do without asking, in every chat (permit.go)
	revApps    = "apps"   // the person's other apps, switched on or off for models
	revUndos   = "undos"  // what a model did to files, put back (files_undo.go)

	revPrograms = "programs" // open programs a chat can work in: switched on or off, or listening elsewhere (programs.go)
)

// revs keeps the counts. The zero one works, and a nil one counts nothing (a store in a test).
type revs struct {
	mu    sync.Mutex
	boot  string
	seq   int64            // goes up by one with every change
	kinds map[string]int64 // where it stood at each kind's newest change
	chats map[string]int64 // and at each chat's
	subs  map[chan struct{}]struct{}

	watching int           // the windows that listen (watchFolders)
	unwatch  chan struct{} // closed when the last one stops
	pace     watchPace     // the usual one when it's empty
	dirs     []*watchedDir // how these looked last: kept while nobody listens, for what comes meanwhile

	heard func(kind, chat string) // a test looks on at the moment of the change
}

// revSays is what a window hears.
type revSays struct {
	Boot  string `json:"boot"`            // this run of Chimera: with another, every count has begun again
	Built string `json:"built,omitempty"` // the build that runs: a page from another one opens itself again
	// All: every kind's count, as a window starts to listen. Otherwise only what moved since the last time.
	All   bool             `json:"all,omitempty"`
	N     map[string]int64 `json:"n,omitempty"`
	Chats map[string]int64 `json:"chats,omitempty"` // the chats that changed
}

// changed counts a change to one of the kinds above.
func (a *App) changed(kind string) {
	if a != nil {
		a.revs.bump(kind)
	}
}

func (r *revs) bump(kind string) { r.count(kind, "") }

// chat counts a change to one chat: written to, renamed, moved, deleted or new.
func (r *revs) chat(id string) { r.count(revChats, id) }

func (r *revs) count(kind, chat string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.kinds == nil {
		r.kinds, r.chats = map[string]int64{}, map[string]int64{}
	}
	r.seq++
	r.kinds[kind] = r.seq
	if chat != "" {
		r.chats[chat] = r.seq
	}
	if r.heard != nil {
		r.heard(kind, chat)
	}
	for ch := range r.subs {
		select {
		case ch <- struct{}{}:
		default: // it hasn't looked since the last one: it finds this one then
		}
	}
}

func (r *revs) bootLocked() string {
	if r.boot == "" {
		r.boot = randomID(8)
	}
	return r.boot
}

// since is what changed after seq (all of it with a seq below 0), and where the counts stand now.
func (r *revs) since(seq int64) (revSays, int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	says := revSays{Boot: r.bootLocked(), Built: builtWords(), N: map[string]int64{}}
	if seq < 0 {
		says.All = true
	}
	for kind, n := range r.kinds {
		if n > seq {
			says.N[kind] = n
		}
	}
	if !says.All {
		for id, n := range r.chats {
			if n > seq {
				if says.Chats == nil {
					says.Chats = map[string]int64{}
				}
				says.Chats[id] = n
			}
		}
	}
	return says, r.seq
}

func (r *revs) subscribe() chan struct{} {
	ch := make(chan struct{}, 1)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.subs == nil {
		r.subs = map[chan struct{}]struct{}{}
	}
	r.subs[ch] = struct{}{}
	return ch
}

func (r *revs) unsubscribe(ch chan struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.subs, ch)
}

// ---------- the folders others put things into ----------

// watchPace is how often the folders are looked at while a window listens, and which of those looks
// goes over every file in them too: one written over where it is doesn't change its folder's time.
type watchPace struct {
	every time.Duration
	whole int
}

var usualWatch = watchPace{every: 5 * time.Second, whole: 12}

// watchFolders looks at the folders someone may put things into from outside Chimera (chats, style
// rounds and skills copied in) while a window listens, and counts what changed there. The windows
// share one look; it ends with the last of them. What it finds first is only kept: a window that
// starts to listen asks for everything anyway, so it's here before that window hears the counts.
func (a *App) watchFolders() (done func()) {
	r := &a.revs
	r.mu.Lock()
	r.watching++
	first := r.watching == 1
	if first {
		r.unwatch = make(chan struct{})
		if r.pace == (watchPace{}) {
			r.pace = usualWatch
		}
		if r.dirs == nil {
			r.dirs = []*watchedDir{{path: a.styles.dir, kind: revStyles}, {path: a.skills.dir, kind: revSkills, forget: a.skills.forget}}
		}
	}
	stop, pace, dirs := r.unwatch, r.pace, r.dirs
	r.mu.Unlock()
	if first { // what was put there while nobody listened is counted now
		a.sessions.look(true)
		for _, d := range dirs {
			r.lookInto(d, true)
		}
		go func() {
			tick := time.NewTicker(pace.every)
			defer tick.Stop()
			for n := 1; ; n++ {
				select {
				case <-tick.C:
				case <-stop:
					return
				}
				whole := n%pace.whole == 0
				a.sessions.look(whole)
				for _, d := range dirs {
					r.lookInto(d, whole)
				}
			}
		}()
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			if r.watching--; r.watching == 0 {
				close(r.unwatch)
			}
		})
	}
}

// lookInto counts what changed in a folder. What was kept of it goes first: a window that hears of the change asks at once,
// and got the skills as they had been until Dec 25 2026, with nobody to tell it a second time.
func (r *revs) lookInto(d *watchedDir, whole bool) {
	if !d.look(whole) {
		return
	}
	if d.forget != nil {
		d.forget()
	}
	r.bump(d.kind)
}

// watchedDir is a folder others put things into: rounds of styles, skills. The folders in it and their
// times say that something was added, taken out or put into one of them; a whole look also goes over
// every file under it. A change of Chimera's own shows too: a window then asks once more than it had to.
type watchedDir struct {
	path, kind string
	forget     func() // what was read of it before doesn't hold any more

	mu        sync.Mutex
	seen      bool
	near, all uint64 // how it looked last, each way
}

func (d *watchedDir) look(whole bool) (moved bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	near := folderMark(d.path, false)
	moved = near != d.near
	d.near = near
	if whole {
		all := folderMark(d.path, true)
		moved = moved || all != d.all
		d.all = all
	}
	moved, d.seen = moved && d.seen, true // the first look only sees how it is
	return moved
}

func folderMark(root string, whole bool) uint64 {
	h := fnv.New64a()
	_ = filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		if strings.HasPrefix(e.Name(), ".") { // a skill on its way in, say
			if e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !whole && !e.IsDir() {
			return nil
		}
		if info, err := e.Info(); err == nil {
			fmt.Fprintf(h, "%s\x00%d\x00%d\n", p, info.ModTime().UnixNano(), info.Size())
		}
		if !whole {
			return fs.SkipDir
		}
		return nil
	})
	return h.Sum64()
}

// fileMark is how a file looked: when it was last written, and its size.
type fileMark struct {
	mod  time.Time
	size int64
}

// chatWatch is the chats' folder as Chimera last wrote or saw it, from the first window that listened on.
type chatWatch struct {
	files map[string]fileMark
	dir   time.Time
	fresh bool // a file was only just written: look at every file next time (a copy may still be going on)
}

// freshFor: a file written this recently may still be being written.
const freshFor = 3 * time.Second

// look finds the chats, and the groups, that someone other than Chimera changed, and counts them. A
// whole look goes over every file; the others stop when the folder's own time hasn't moved.
func (s *SessionStore) look(whole bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := os.Stat(s.dir)
	if err != nil {
		return // away for a moment (or for good: nothing to say about it either way)
	}
	was := s.watch
	if was != nil && !whole && !was.fresh && st.ModTime().Equal(was.dir) {
		return
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	now := &chatWatch{files: make(map[string]fileMark, len(entries)), dir: st.ModTime()}
	for _, e := range entries {
		if e.IsDir() || !isWatchedChatFile(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue // gone since the list was read
		}
		now.files[e.Name()] = fileMark{mod: info.ModTime(), size: info.Size()}
	}
	s.watch = now
	if was == nil {
		return
	}
	for name, mark := range now.files {
		if old, ok := was.files[name]; !ok || !old.mod.Equal(mark.mod) || old.size != mark.size {
			now.fresh = now.fresh || time.Since(mark.mod) < freshFor
			s.tellLocked(name)
		}
	}
	for name := range was.files {
		if _, ok := now.files[name]; !ok {
			s.tellLocked(name)
		}
	}
}

func isWatchedChatFile(name string) bool { return name == "groups.json" || isChatFile(name) }

// wroteLocked is said after Chimera itself wrote a file of the chats' folder, or took one out. The
// windows hear of it, unless it's quiet: a reply being written is saved every so often, and the
// window that shows it has its words already.
func (s *SessionStore) wroteLocked(name string, quiet bool) {
	if s.watch != nil {
		if info, err := os.Lstat(filepath.Join(s.dir, name)); err == nil {
			s.watch.files[name] = fileMark{mod: info.ModTime(), size: info.Size()}
		} else {
			delete(s.watch.files, name)
		}
	}
	if !quiet {
		s.tellLocked(name)
	}
}

func (s *SessionStore) tellLocked(name string) {
	if name == "groups.json" {
		s.revs.bump(revGroups)
		return
	}
	s.revs.chat(strings.TrimSuffix(name, ".json"))
}
