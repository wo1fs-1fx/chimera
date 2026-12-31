package main

// Undo for organize_files (engine_tools_files.go): what each call did is kept, the newest twenty, in Chimera's
// data folder, and the Undo button under the call puts it back, last change first. Each thing is looked at first:
// what has been changed since, is gone, or whose old place is taken now is left as it is and told. What could still
// be put back another time (its disk isn't there now, say) stays in the list, and the button with it.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const undoKept = 20

var undoEvery = time.Second // so often a call that takes a while keeps what it has done

// doneStep is one change as it was made.
type doneStep struct {
	Do     string    `json:"do"` // move, copy, trash, folder, zip or unzip
	From   string    `json:"from,omitempty"`
	To     string    `json:"to,omitempty"` // where it is now; of what's in the Trash, there ("" where that isn't known)
	Dir    bool      `json:"dir,omitempty"`
	Way    bool      `json:"way,omitempty"`   // a folder made for the others, which nobody counts
	Was    bool      `json:"was,omitempty"`   // unzip: into a folder that was there, with nothing in it
	Rest   bool      `json:"rest,omitempty"`  // some of it couldn't be taken away where it was, and is there still
	Files  int       `json:"files,omitempty"` // what was made, as it was: to see whether it has changed since
	Bytes  int64     `json:"bytes,omitempty"`
	Newest time.Time `json:"newest,omitzero"`
	Is     *fileNote `json:"is,omitempty"` // the thing itself, as it was then: by now another may have its name
	At     time.Time `json:"at"`
}

// fileUndo is what one call did.
type fileUndo struct {
	ID    string     `json:"id"`
	Chat  string     `json:"chat,omitempty"`
	At    time.Time  `json:"at"`
	Words string     `json:"words"` // "Moved 30 and renamed 5"
	Steps []doneStep `json:"steps"`
	Gone  time.Time  `json:"undone,omitzero"` // when it was undone
	Tried time.Time  `json:"tried,omitzero"`  // when an undo left some of it
}

// undoStore is the file they're kept in.
type undoStore struct{ path string }

var undoMu sync.Mutex           // one at a time reads and writes them
var undoing = map[string]bool{} // those being undone now, by their ids; undoMu guards it

func (a *App) undos() *undoStore { return &undoStore{filepath.Join(a.dataDir, "file-undo.json")} }

func (s *undoStore) loadLocked() (list []fileUndo) {
	readKept(s.path, &list)
	return list
}

// keep saves what a call has done so far: again and again while it's at it, so a crash loses little.
func (s *undoStore) keep(u fileUndo) error {
	undoMu.Lock()
	defer undoMu.Unlock()
	list := s.loadLocked()
	if i := slices.IndexFunc(list, func(x fileUndo) bool { return x.ID == u.ID }); i >= 0 {
		list[i] = u
	} else {
		list = append(list, u)
	}
	b, err := json.Marshal(list[max(len(list)-undoKept, 0):])
	if err != nil {
		return err
	}
	return writeFileAtomic(s.path, b)
}

// savedOver has save put new words in a file. Where nothing tells afterwards that it's the file it was (a system that
// doesn't say when one was made), what's kept for Undo is brought up to date.
func (a *App) savedOver(full string, save func() error) error {
	was, _ := os.Lstat(full)
	if err := save(); err != nil || was == nil || a == nil {
		return err
	}
	in, err := holdFolder(filepath.Dir(full))
	if err != nil {
		return nil // it's saved
	}
	defer in.close()
	if st, err := in.lstat(filepath.Base(full)); err == nil && !in.noteOf(was).isIt(st) {
		a.undos().savedAnew(full, was, in.noteOf(st))
	}
	return nil
}

// savedAnew gives a file its new note in the changes that put it somewhere: the last one, and any before that. (Another
// disk may have a file of the same number.)
func (s *undoStore) savedAnew(full string, was fs.FileInfo, now fileNote) {
	undoMu.Lock()
	defer undoMu.Unlock()
	list, disk, known := s.loadLocked(), diskOf(full), false
	for i := range list {
		for k := range list[i].Steps {
			if d := &list[i].Steps[k]; d.Is != nil && d.Is.isIt(was) && diskOf(d.To) == disk {
				d.Is, known = &now, true
			}
		}
	}
	if !known {
		return
	}
	b, err := json.Marshal(list)
	if err == nil {
		err = writeFileAtomic(s.path, b)
	}
	if err != nil {
		log.Printf("file-undo.json: %v", err)
	}
}

// newest is a chat's newest one that isn't undone yet. One that an undo has left some of stays the newest while any of
// that can go back now, its disk having come back say; else it's passed over, and it's u only when there's none before it.
func (s *undoStore) newest(ctx context.Context, chat string) (u, passed fileUndo) {
	undoMu.Lock()
	list := s.loadLocked()
	undoMu.Unlock()
	for _, x := range slices.Backward(list) {
		if x.Chat != chat || !x.Gone.IsZero() {
			continue
		}
		if x.Tried.IsZero() || slices.ContainsFunc(x.Steps, func(d doneStep) bool {
			back, _ := undoStep(ctx, filepath.Dir(s.path), d, true)
			return back
		}) {
			return x, passed
		}
		if passed.ID == "" {
			passed = x
		}
	}
	return passed, passed
}

// untold are a chat's changes that can still be put back and that none of its messages tells of: Chimera ended while
// the call was at it.
func (s *undoStore) untold(chat *Session) (out []fileChange) {
	undoMu.Lock()
	defer undoMu.Unlock()
	told := changesIn(chat.Messages)
	for _, u := range s.loadLocked() {
		if u.Chat == chat.ID && u.Gone.IsZero() && !slices.ContainsFunc(told, func(c fileChange) bool { return c.Undo == u.ID }) {
			out = append(out, fileChange{u.Words, u.ID})
		}
	}
	return out
}

// now are those being undone at this moment.
func (s *undoStore) now() []string {
	undoMu.Lock()
	defer undoMu.Unlock()
	return slices.Sorted(maps.Keys(undoing))
}

// state is what the page asks: which can still be undone, and which are.
func (s *undoStore) state() (open, gone []string) {
	undoMu.Lock()
	defer undoMu.Unlock()
	for _, u := range s.loadLocked() {
		if u.Gone.IsZero() {
			open = append(open, u.ID)
		} else {
			gone = append(gone, u.ID)
		}
	}
	return open, gone
}

// undone is how an undo went.
type undone struct {
	Back    int      // things put back
	Not     []string // what wasn't, and why
	Stopped bool     // before all of it was tried
	names   []string // of what's in Not, the files alone
}

// told is words as a model gets them, each file's name in backticks.
func (u undone) told() string {
	u.Not = slices.Clone(u.Not)
	for i, n := range u.names {
		if i < len(u.Not) {
			u.Not[i] = ticked(u.Not[i], n)
		}
	}
	return u.words()
}

func (u undone) words() string {
	out := "Nothing was put back"
	if u.Back > 0 {
		out = "Put back " + countOf(u.Back, "thing", "things")
	} else if len(u.Not) == 0 && !u.Stopped {
		out = "Nothing had to be put back"
	}
	if u.Stopped {
		out += ", then it was stopped: the rest can still be put back"
	}
	if len(u.Not) == 0 {
		return out + "."
	}
	out += ". Not put back: "
	for i, n := range u.Not[:min(len(u.Not), 5)] {
		if i > 0 {
			out += "; "
		}
		out += n
	}
	if more := len(u.Not) - 5; more > 0 {
		out += fmt.Sprintf("; and %d more", more)
	}
	return out + "."
}

// undo puts back what one call did. Something big takes its time to go back to its disk: meanwhile the list is free for
// what other chats change, and for the page.
func (s *undoStore) undo(ctx context.Context, id string) (undone, error) {
	is := func(x fileUndo) bool { return x.ID == id }
	begin := func() ([]doneStep, error) {
		undoMu.Lock()
		defer undoMu.Unlock()
		list := s.loadLocked()
		switch i := slices.IndexFunc(list, is); {
		case i < 0:
			return nil, fmt.Errorf("That can't be undone any more: Chimera keeps the last %d.", undoKept)
		case !list[i].Gone.IsZero():
			return nil, errors.New("That's undone already.")
		case undoing[id]:
			return nil, errors.New("That's being undone right now.")
		default:
			undoing[id] = true
			return list[i].Steps, nil
		}
	}
	steps, err := begin()
	if err != nil {
		return undone{}, err
	}
	defer func() {
		undoMu.Lock()
		defer undoMu.Unlock()
		delete(undoing, id)
	}()
	var out undone
	var later []int // what may be put back another time
	for k := len(steps) - 1; k >= 0; k-- {
		if ctx.Err() != nil { // stopped: the rest can go on from here
			later = append(later, k)
			continue
		}
		back, err := undoStep(ctx, filepath.Dir(s.path), steps[k], false)
		if back {
			out.Back++
		}
		if err == nil {
			// The folder something may still go back from is there again by then, perhaps, and goes with it.
			if d := steps[k]; d.Do == "folder" && slices.ContainsFunc(later, func(n int) bool { return inDir(d.To, steps[n].To) }) {
				later = append(later, k)
			}
			continue
		}
		var never forGood
		if !errors.As(err, &never) {
			later = append(later, k)
		}
		if ctx.Err() == nil {
			out.names = append(out.names, tellPath(firstNonEmpty(steps[k].From, steps[k].To)))
			out.Not = append(out.Not, fmt.Sprintf("%s (%s)", tellPath(firstNonEmpty(steps[k].From, steps[k].To)), err))
		}
	}
	out.Stopped = ctx.Err() != nil && len(later) > 0
	slices.Reverse(out.Not)
	slices.Reverse(out.names)
	slices.Reverse(later)

	undoMu.Lock()
	defer undoMu.Unlock()
	list := s.loadLocked() // as it is by now: others are in it, and a file of this one may have been saved anew (savedAnew)
	i := slices.IndexFunc(list, is)
	if i < 0 {
		return out, nil // so many have come meanwhile
	}
	var left []doneStep
	for _, k := range later {
		if k < len(list[i].Steps) {
			left = append(left, list[i].Steps[k])
		}
	}
	if slices.ContainsFunc(left, func(d doneStep) bool { return !d.Way }) { // a folder on the way alone is nothing to put back
		list[i].Steps, list[i].Tried = left, time.Now()
	} else {
		list[i].Gone = time.Now()
	}
	b, err := json.Marshal(list)
	if err == nil {
		err = writeFileAtomic(s.path, b)
	}
	if err != nil {
		log.Printf("file-undo.json: %v", err) // it's done, and only its note isn't
	}
	return out, nil
}

// forGood is why a thing is never put back: what may change by itself, or by the person's hand, isn't one.
type forGood struct{ error }

var (
	errNotThere = errors.New("it isn't there any more")
	errAnother  = errors.New("something else has its name now")
)

// undoStep takes one change back. back: something was put back (a folder that's left isn't counted). look: only say
// whether it would be, as far as that can be seen, and change nothing.
func undoStep(ctx context.Context, dataDir string, d doneStep, look bool) (back bool, err error) {
	for _, p := range []string{d.To, d.From} {
		if disk := diskAway(p); disk != "" {
			return false, fmt.Errorf("the disk `%s` isn't there now", disk)
		}
	}
	defer workIn(filepath.Dir(firstNonEmpty(d.To, d.From)))() // looked in only where that leads now what it led to then
	mine := func(st fs.FileInfo) bool { return d.Is == nil || d.Is.isIt(st) }
	there := func(p string) (fs.FileInfo, error) { // what has its name now
		in, err := holdFolder(filepath.Dir(p))
		if err != nil {
			return nil, err
		}
		defer in.close()
		return in.lstat(filepath.Base(p))
	}
	switch d.Do {
	case "folder": // only while nothing is in it
		in, err := holdFolder(filepath.Dir(d.To))
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, plainly(err)
		}
		defer in.close()
		name := filepath.Base(d.To)
		st, err := in.lstat(name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return false, nil
		case err != nil:
			return false, plainly(err)
		case !st.IsDir():
			return false, errAnother
		}
		own, err := in.folder(name)
		if err != nil {
			return false, plainly(err)
		}
		empty, err := own.empty(!look)
		if own.close(); err != nil {
			return false, plainly(err)
		}
		if !empty {
			return false, forGoodUnless(d.Way, errors.New("there's something in the folder now"))
		}
		if look {
			return !d.Way, nil
		}
		if err := in.remove(name); err != nil {
			return false, plainly(err)
		}
		return !d.Way, nil
	case "copy", "zip", "unzip":
		st, err := there(d.To)
		if err != nil {
			return false, notThere(err)
		}
		if !mine(st) {
			return false, errAnother
		}
		switch t, _ := lookOver(ctx, d.To, nil); {
		case !t.whole:
			return false, errors.New("it's too much to look through")
		case t.files != d.Files || t.bytes != d.Bytes || !t.newest.Equal(d.Newest):
			return false, forGood{errors.New("it's been changed since")}
		case look:
			return true, nil
		}
		to, err := putInTrash(ctx, d.To)
		if err != nil {
			return false, plainly(err)
		}
		webMoved(dataDir, "trash", d.To, to, nil)
		if d.Was {
			_ = makeFolder(d.To)
		}
		return true, nil
	}
	// A move, or a thing in the Trash: it goes to where it was.
	trash := d.Do == "trash"
	now, gone := there(d.To)
	if trash { // by its path: macOS lets no program look in the Trash
		now, gone = os.Lstat(d.To)
	}
	here := gone == nil && mine(now)
	switch was, err := there(d.From); {
	case err == nil && here && os.SameFile(was, now): // only its capitals change
	case err == nil && !here && d.Is != nil && d.Is.isIt(was): // the person has put it there already
		return false, nil
	case err == nil && trash:
		return false, errors.New("something has its name now")
	case err == nil && d.Rest:
		return false, errors.New("some of it stayed there, and is in its way")
	case err == nil:
		return false, errors.New("something has its old name now")
	case !errors.Is(err, fs.ErrNotExist):
		return false, plainly(err)
	}
	switch {
	case trash && d.To == "":
		return false, forGood{errors.New("macOS doesn't say where in the Trash it is: it can be put back from there")}
	case trash && gone == nil && !here:
		return false, errors.New("it isn't in the Trash any more")
	case !trash && gone != nil:
		return false, notThere(gone)
	case !trash && !here:
		return false, errAnother
	case trash && gone != nil: // told as it's taken out
		if look {
			return false, plainly(gone)
		}
	case look:
		return true, nil
	}
	made := missingFolders(filepath.Dir(d.From))
	if err := makeFolder(filepath.Dir(d.From)); err != nil {
		return false, plainly(err)
	}
	if trash {
		if err = fromTrash(d.To, d.From); err == nil && d.Is != nil { // it may have got the day's date as it went in
			if in, e := holdFolder(filepath.Dir(d.From)); e == nil {
				in.datedAs(filepath.Base(d.From), d.Is.Size, d.Is.Time)
				in.close()
			}
		}
	} else {
		err = moveThing(ctx, d.To, d.From)
	}
	var too *staysToo
	if back = err == nil || errors.As(err, &too); back {
		webMoved(dataDir, "move", d.To, d.From, nil)
	} else {
		removeEmpty(made)
	}
	if too != nil {
		stayed := map[bool]string{true: "some of it", false: "a copy"}[too.some]
		return true, forGood{fmt.Errorf("it's back, and %s stayed in `%s`: %s", stayed, tellPath(filepath.Dir(d.To)), too.why)}
	}
	return back, plainly(err)
}

// missingFolders are the folders of a path that aren't there, the last one first.
func missingFolders(dir string) (out []string) {
	for at := dir; at != filepath.Dir(at); at = filepath.Dir(at) {
		if _, err := os.Lstat(at); !errors.Is(err, fs.ErrNotExist) {
			break
		}
		out = append(out, at)
	}
	return out
}

// removeEmpty takes folders away again that were made for something that didn't come, up to the first with something in it.
func removeEmpty(made []string) {
	for _, dir := range made {
		in, err := holdFolder(filepath.Dir(dir))
		if err == nil {
			err = in.remove(filepath.Base(dir))
			in.close()
		}
		if err != nil {
			return
		}
	}
}

func forGoodUnless(not bool, err error) error {
	if not {
		return err
	}
	return forGood{err}
}

func notThere(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return errNotThere
	}
	return plainly(err)
}

// diskAway is the disk a path is on when that isn't there ("" when it is).
func diskAway(p string) string {
	for at := p; p != "" && at != filepath.Dir(at); at = filepath.Dir(at) {
		if up := filepath.Dir(at); up != filepath.Dir(up) && diskTop(at) {
			if _, err := os.Lstat(at); errors.Is(err, fs.ErrNotExist) {
				return filepath.Base(at)
			}
		}
	}
	return ""
}

// plainly is an error in words, whoever gave it.
func plainly(err error) error {
	var pe *os.PathError
	var le *os.LinkError
	if errors.As(err, &pe) || errors.As(err, &le) || errors.Is(err, os.ErrExist) {
		return errors.New(osWords(err))
	}
	return err
}

func (a *App) filesRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/files-undo", func(w http.ResponseWriter, r *http.Request) {
		open, gone := a.undos().state()
		writeJSON(w, 200, map[string][]string{"open": open, "undone": gone, "now": a.undos().now()})
	})
	mux.HandleFunc("POST /api/files-undo", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID string `json:"id"`
		}
		if err := readJSON(r, &req, 1<<10); err != nil || req.ID == "" {
			writeErr(w, 400, "which one?")
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 30*time.Minute) // a window closed in the middle doesn't leave it half done
		defer cancel()
		defer a.underWay("files are being put back where they were")()
		u, err := a.undos().undo(ctx, req.ID)
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		a.logAction(action{Tool: "undo", What: u.words(), Answer: "the person"})
		a.changed(revUndos)
		writeJSON(w, 200, map[string]any{"words": u.words(), "back": u.Back, "left": len(u.Not)})
	})
}
