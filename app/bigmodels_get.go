package main

// Getting a big model (bigmodels.go): its files one after another (bigmodels_fetch.go), then the check of what
// came, then its first getting ready. One model at a time; the others wait their turn. What a person sees of it is
// the row the page has for it (bigmodels_view.go).

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Variables, for tests.
var (
	bigBegin   = 6 * time.Second  // after Chimera's start, the downloads that weren't done go on
	bigLookOut = 20 * time.Second // between two looks for a drive that a download waits for
	bigQuit    = 3 * time.Second  // quitting waits for a download to write down where it is
	bigSettle  = 3 * time.Second  // a drive that has trouble may be on its way out: how long until it's looked at again
	bigOnePage = 20 * time.Second // for a page to say whether it has a file, before the first byte of a model is asked for
	bigGlance  = time.Second      // between two looks whether the computer is wanted for something else
)

// Why a download ends that hasn't come to its end by itself.
var (
	errBigStop  = errors.New("stopped by a person")
	errBigQuit  = errors.New("Chimera quits")
	errBigAside = errors.New("something else wants the computer")
)

// bigRun is the download under way.
type bigRun struct {
	id   string
	stop context.CancelCauseFunc
	done chan struct{} // closed when it has let go of everything
	line *bigLine

	mu      sync.Mutex
	phase   string // place, get, check, ready, measure
	since   time.Time
	say     string
	get     *bigGet
	there   int64                   // of the other files, on the drive already
	aside   context.CancelCauseFunc // ends the measuring
	checked atomic.Int64
	toCheck int64
}

// end ends it and waits until it has.
func (r *bigRun) end(why error) {
	r.stop(why)
	<-r.done
}

func (r *bigRun) at(phase, say string) {
	r.mu.Lock()
	if r.phase != phase {
		r.phase, r.since = phase, time.Now()
	}
	r.say = say
	r.mu.Unlock()
}

// past says whether all its files are here and right.
func (r *bigRun) past() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.phase == "ready" || r.phase == "measure"
}

// stepAside ends a measuring and waits for that: InferSSD measures nothing beside a model.
func (r *bigRun) stepAside() {
	r.mu.Lock()
	aside := r.aside
	r.mu.Unlock()
	if aside == nil {
		return
	}
	aside(errBigAside)
	select {
	case <-r.done:
	case <-time.After(5 * time.Second):
	}
}

// Start has the downloads that weren't done go on, a moment after Chimera is up.
func (b *BigModels) Start() {
	time.AfterFunc(bigBegin, func() {
		b.mu.Lock()
		b.open = true
		b.mu.Unlock()
		b.kick()
	})
}

// StopAll ends the download under way as Chimera quits: it goes on from there next time.
func (b *BigModels) StopAll() {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.closed = true
	if b.look != nil {
		b.look.Stop()
	}
	r := b.run
	b.mu.Unlock()
	if r == nil {
		return
	}
	r.stop(errBigQuit)
	select {
	case <-r.done:
	case <-time.After(bigQuit):
		log.Printf("big models: quitting without waiting longer for %s's download", r.id)
	}
}

// kick starts the next download that can go on, when none is under way. While all that are left wait for a drive
// that isn't plugged in, it's called again now and then.
func (b *BigModels) kick() {
	var next *bigModel
	waiting := false
	todo := b.all()
	slices.SortStableFunc(todo, func(x, y *bigModel) int { return x.Asked.Compare(y.Asked) })
	for _, m := range todo {
		if m.State != bigGetting || m.removing {
			continue
		}
		if next == nil && m.there() && !b.isHeld(m.Drive) {
			next = m
		}
		waiting = true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.look != nil {
		b.look.Stop()
		b.look = nil
	}
	if b.closed || !b.open || b.run != nil || !waiting {
		return
	}
	if next == nil {
		b.look = time.AfterFunc(bigLookOut, b.kick)
		return
	}
	if m := b.findLocked(next.ID); m == nil || m.State != bigGetting || m.removing { // changed while the drives were looked at
		b.look = time.AfterFunc(bigGlance, b.kick)
		return
	}
	ctx, stop := context.WithCancelCause(context.Background())
	b.run = &bigRun{id: next.ID, stop: stop, done: make(chan struct{}), line: newBigLine(), phase: "place", since: time.Now()}
	go b.work(ctx, b.run)
}

// coming is the name of the model whose files are on their way ("": none are).
func (b *BigModels) coming() string {
	if b == nil {
		return ""
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.run == nil || b.run.past() {
		return ""
	}
	if m := b.findLocked(b.run.id); m != nil {
		return m.Name
	}
	return ""
}

func (b *BigModels) isHeld(mount string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held[mount] > 0
}

func (b *BigModels) work(ctx context.Context, r *bigRun) {
	err := b.fetchAndCheck(ctx, r)
	if err == nil {
		b.getReady(ctx, r)
		if errors.Is(context.Cause(ctx), errBigQuit) {
			err = errBigQuit // it's put among the engines when Chimera is back
		}
	}
	b.settle(r, err)
	close(r.done)
	b.app.notifyPages()
	b.kick()
}

// settle notes how a run ended.
func (b *BigModels) settle(r *bigRun, err error) {
	m := b.find(r.id)
	port := 0
	if m != nil && err == nil {
		if !b.app.engines.hasOwn(m.ID) {
			b.app.engines.forgetEngine(m.ID) // what was set for one that was here before
		}
		port = b.freePort(m.ID)
	}
	why, have := "", int64(-1)
	if m != nil && err != nil {
		why = b.words(m, err)
		if m.there() {
			have = m.onDisk()
		}
	}
	b.mu.Lock()
	b.run = nil
	x := b.findLocked(r.id)
	switch {
	case x == nil || x.removing:
	case err == nil:
		x.State, x.Why, x.Port, x.Have = bigReady, "", port, x.bytes()
		b.ver++
		log.Printf("big models: %s is here", x.Name)
	case why != "" && x.State == bigGetting:
		x.State, x.Why = bigFailed, why
		log.Printf("big models: %s's download can't go on: %s (%v)", x.Name, why, err)
	}
	if x != nil && have >= 0 {
		x.Have = have
	}
	b.saveLocked()
	b.mu.Unlock()
	if err == nil {
		b.app.engines.changed()
	}
}

// words are why a download can't go on until a person has done something, or "" when it goes on by itself.
func (b *BigModels) words(m *bigModel, err error) string {
	drive := capFirst(bigDriveName(m.Drive))
	var page errBigPage
	switch {
	case errors.Is(err, errBigStop), errors.Is(err, errBigQuit), errors.Is(err, errBigGone):
		return ""
	case errors.Is(err, errBigFull):
		need := m.bytes() - m.onDisk() + copyMargin(m.bytes())
		if m.Drive == "" {
			need = m.bytes() - m.onDisk() + bigSpare
		}
		if free, known := b.free(m.Drive); known {
			need -= free
		}
		return fmt.Sprintf("%s is full: it needs %s more. Make some room, then press Go on.", drive, gbWords(max(need, 1e6)))
	case errors.Is(err, errBigFormat):
		return drive + "'s format can't hold files over 4 GB. Remove it here, then download it to another drive."
	case errors.Is(err, errBigWrong):
		return "A part of it came out wrong twice. Press Go on to fetch that part again. If it happens once more, try another drive."
	case errors.As(err, &page):
		return page.msg
	case errors.Is(err, fs.ErrPermission):
		if m.Drive != "" {
			return "macOS doesn't let Chimera write on " + drive + ". Allow it in System Settings, under Privacy & Security, Files and Folders, then press Go on."
		}
		return "Chimera isn't allowed to write in " + filepath.Dir(m.Dir) + "."
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err // the folder's whole path is in the log
	}
	return drive + " has trouble: " + strings.TrimSuffix(err.Error(), ".") + ". Look after it, then press Go on."
}

// fetchAndCheck gets all of a model's files, right and with their names.
func (b *BigModels) fetchAndCheck(ctx context.Context, r *bigRun) error {
	if err := b.place(ctx, r); err != nil {
		return err
	}
	if err := b.askPages(ctx, r); err != nil {
		return err
	}
	for {
		if err := b.fetchAll(ctx, r); err != nil {
			return err
		}
		wrong, err := b.checkAll(ctx, r)
		if err != nil || !wrong {
			return err
		}
	}
}

// place makes the model's folder, once. A folder of its name that holds something else isn't touched: then it's
// "<name> 2". On another drive this is the first time Chimera reaches for it, and macOS may ask the person about
// that and hold it up until they answer.
func (b *BigModels) place(ctx context.Context, r *bigRun) error {
	m := b.find(r.id)
	if m == nil {
		return errBigStop
	}
	if m.Made && (m.Drive != "" || fileExists(m.Dir)) {
		return nil
	}
	root := filepath.Dir(m.Dir)
	if m.Drive == "" && !fileExists(root) {
		if err := os.MkdirAll(root, 0o755); err != nil {
			return placeErr(err)
		}
		go noBackup(root)
	}
	for n := 1; ; n++ {
		dir := filepath.Join(root, bigFolderName(m.Name))
		if n > 1 {
			dir = fmt.Sprintf("%s %d", dir, n)
		}
		if free, err := b.canUse(m, dir); err != nil {
			return placeErr(err)
		} else if !free && n < 100 {
			continue
		}
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		if !m.there() { // it went while the person was asked
			return errBigGone
		}
		if err := os.Mkdir(dir, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return placeErr(err)
		}
		b.change(m.ID, func(m *bigModel) { m.Dir, m.Made = dir, true })
		return nil
	}
}

// freeFolder is the folder for a model on the drive mounted at root: its name, or "<name> 2" when that one holds
// something else.
func (b *BigModels) freeFolder(m *bigModel, root string) (string, error) {
	for n := 1; ; n++ {
		dir := filepath.Join(root, bigFolderName(m.Name))
		if n > 1 {
			dir = fmt.Sprintf("%s %d", dir, n)
		}
		if free, err := b.canUse(m, dir); err != nil {
			return "", err
		} else if free || n >= 100 {
			return dir, nil
		}
	}
}

func placeErr(err error) error {
	if driveFull(err) {
		return errBigFull
	}
	return fmt.Errorf("%w (%w)", errBigDrive, err)
}

// canUse says whether a folder is free for a model: it isn't there, or holds nothing but this model's files, whole
// or not, that no other of them has (from before, or put there by hand: they're checked like any).
func (b *BigModels) canUse(m *bigModel, dir string) (bool, error) {
	for _, o := range b.all() {
		if o.ID != m.ID && o.Dir == dir {
			return false, nil
		}
	}
	list, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if st, serr := os.Lstat(dir); serr == nil && !st.IsDir() {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, e := range list {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		ours := slices.ContainsFunc(m.Files, func(f bigFile) bool {
			if part := bigPartName(f.SaveAs); e.Name() == part || slices.Contains(bigNotes(part), e.Name()) {
				return true
			}
			return e.Name() == f.SaveAs && sizeIs(filepath.Join(dir, f.SaveAs), f.Size)
		})
		if !ours || !e.Type().IsRegular() {
			return false, nil
		}
	}
	return true, nil
}

// askPages asks, before the first byte of a model, whether its pages have its files: one that's gone, or wants a
// sign-in, is said at once rather than after hours. A page that can't be reached now is no reason to wait.
func (b *BigModels) askPages(ctx context.Context, r *bigRun) error {
	m := b.find(r.id)
	if m == nil || m.onDisk() > 0 {
		return nil
	}
	r.at("get", "")
	for _, f := range m.Files {
		actx, cancel := context.WithTimeout(ctx, bigOnePage)
		s := span{0, 1}
		res, err := bigAsk(actx, f.url(), s, false)
		if err == nil {
			err = bigAnswerOK(res, f.url(), s, false, f.Size)
			res.Body.Close()
		}
		cancel()
		var page errBigPage
		switch {
		case ctx.Err() != nil:
			return context.Cause(ctx)
		case errors.As(err, &page):
			return err
		case err != nil && !errors.Is(err, errBigWhole):
			return nil
		}
	}
	return nil
}

// fetchAll fetches what's missing of the files.
func (b *BigModels) fetchAll(ctx context.Context, r *bigRun) error {
	for i := 0; ; i++ {
		m := b.find(r.id)
		if m == nil {
			return errBigStop
		}
		if i == 0 {
			had := m.onDisk()
			r.mu.Lock()
			r.get, r.there = nil, had
			r.mu.Unlock()
		}
		if i >= len(m.Files) {
			return nil
		}
		there := int64(0) // of the others
		for j, f := range m.Files {
			if p := m.path(f); j == i {
				continue
			} else if sizeIs(p, f.Size) {
				there += f.Size
			} else {
				there += bigPartHas(p, f.Size, f.SHA256)
			}
		}
		f := m.Files[i]
		dst := m.path(f)
		g := &bigGet{url: f.url(), part: bigPartName(dst), size: f.Size, sum: f.SHA256, line: r.line, there: m.there}
		if m.Drive == "" {
			g.full = func() bool { free, known := b.free(""); return known && free < bigLeast }
		}
		if st, err := os.Lstat(dst); err == nil {
			if st.Mode().IsRegular() && st.Size() == f.Size {
				continue
			}
			return errBigPage{fmt.Sprintf("Another file called %s is in %s. Move it away, then press Go on.", f.SaveAs, m.Dir)}
		}
		r.at("get", "")
		r.mu.Lock()
		r.get, r.there = g, there
		r.mu.Unlock()
		if f.OK { // it was here and right, and somebody took it away
			b.change(m.ID, func(m *bigModel) { m.Files[i].OK = false })
		}
		err := b.fetchOne(ctx, m, g)
		r.mu.Lock()
		if err == nil {
			r.get, r.there = nil, there+f.Size
		}
		r.mu.Unlock()
		if err != nil {
			return err
		}
	}
}

// fetchOne gets one file. A drive's trouble may be that it's being pulled out, so it's looked at again a moment
// later; it counts once it has come three times with nothing between.
func (b *BigModels) fetchOne(ctx context.Context, m *bigModel, g *bigGet) error {
	for tries, had := 0, int64(-1); ; {
		err := g.fetch(ctx)
		if !errors.Is(err, errBigDrive) || errors.Is(err, fs.ErrPermission) {
			return err
		}
		if err := rest(ctx, bigSettle); err != nil {
			return context.Cause(ctx)
		}
		if n := g.have.Load(); n > had {
			had, tries = n, 0
		}
		if tries++; tries >= 3 {
			return err
		}
	}
}

// checkAll reads back every file that wasn't checked yet, and gives the right ones their names. It says whether one
// was wrong: that one is thrown away, to be fetched once more. Wrong twice, it ends the download.
func (b *BigModels) checkAll(ctx context.Context, r *bigRun) (wrong bool, err error) {
	m := b.find(r.id)
	if m == nil {
		return false, errBigStop
	}
	todo := int64(0)
	for _, f := range m.Files {
		if !f.OK {
			todo += f.Size
		}
	}
	if todo == 0 {
		return false, nil
	}
	r.at("check", "")
	r.mu.Lock()
	r.toCheck = todo
	r.mu.Unlock()
	r.checked.Store(0)
	easy := b.wantedElsewhere()
	for i, f := range m.Files {
		if f.OK {
			continue
		}
		dst := m.path(f)
		path := dst
		if !fileExists(dst) {
			path = bigPartName(dst)
		}
		err := checkBigFile(ctx, path, f.Size, f.SHA256, func(n int64) { r.checked.Add(n) }, easy)
		switch {
		case errors.Is(err, errBigWrong):
			wrong = true
			log.Printf("big models: %s came out wrong; it's fetched again", path)
			_ = os.Remove(path)
			dropBigNotes(path)
			times := 0
			b.change(m.ID, func(m *bigModel) { m.Files[i].Wrong++; times = m.Files[i].Wrong })
			if times >= 2 {
				return false, errBigWrong
			}
			continue
		case err != nil && ctx.Err() != nil:
			return false, context.Cause(ctx)
		case err != nil && !m.there():
			return false, errBigGone
		case err != nil:
			return false, placeErr(err)
		}
		if path != dst {
			if err := os.Rename(path, dst); err != nil {
				if !m.there() {
					return false, errBigGone
				}
				return false, placeErr(err)
			}
			dropBigNotes(path)
		}
		syncDir(m.Dir)
		b.change(m.ID, func(m *bigModel) { m.Files[i].OK = true })
	}
	return wrong, nil
}

func dropBigNotes(part string) {
	for _, note := range bigNotes(part) {
		_ = os.Remove(note)
	}
}

// wantedElsewhere says whether the person's computer has something better to do than reading files back quickly.
func (b *BigModels) wantedElsewhere() func() bool {
	var at time.Time
	busy := false
	return func() bool {
		if time.Since(at) > bigGlance {
			at, busy = time.Now(), !b.quiet()
		}
		return busy
	}
}

// quiet says whether nothing else is going on here: no reply, no job, no engine that's up.
func (b *BigModels) quiet() bool { return !b.app.engines.AnyRunning() && len(b.app.inTheWay()) == 0 }

// measured says whether InferSSD knows the drive a model is on. It may have to look that up first, which takes it a
// second or two (DriveSpeed).
func (b *BigModels) measured(ctx context.Context, first string) bool {
	for range 5 {
		if b.app.ssd.DriveSpeed(first) > 0 {
			return true
		}
		if rest(ctx, bigGlance) != nil {
			break
		}
	}
	return false
}

// getReady does what can be done before the first message: InferSSD is put in its place, and learns how fast this
// computer and the drive are when nothing else is going on. Neither has to work now, since the model's first start does
// what's missing of it; anything that wants the computer ends it.
func (b *BigModels) getReady(ctx context.Context, r *bigRun) {
	m := b.find(r.id)
	if m == nil || b.whyNot() != "" {
		return
	}
	ctx, aside := context.WithCancelCause(ctx)
	defer aside(nil)
	r.mu.Lock()
	r.aside = aside
	r.mu.Unlock()
	r.at("ready", "")
	if err := b.app.ssd.Ready(ctx, func(s string) { r.at("ready", s) }); err != nil {
		if ctx.Err() == nil {
			log.Printf("big models: InferSSD couldn't be put in its place: %v", err)
		}
		return
	}
	if b.measured(ctx, m.first()) || !b.quiet() || ctx.Err() != nil {
		return
	}
	r.at("measure", bigMeasuring)
	log.Printf("big models: measuring this computer for %s", m.Name)
	measured := make(chan struct{})
	defer func() { aside(nil); <-measured }()
	go func() {
		defer close(measured)
		for rest(ctx, bigGlance) == nil {
			if !b.quiet() {
				aside(errBigAside)
			}
		}
	}()
	if err := b.app.ssd.Measure(ctx, m.first(), func(string) {}); err != nil {
		log.Printf("big models: this computer isn't measured yet (%v): the first message does it", cmp.Or(context.Cause(ctx), err))
	}
}
