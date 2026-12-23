package main

// Taking an update on this computer (update.go). Its files are fetched from the network's host, or are
// here already; the new build is put together beside this one and tried (it has to say which build it
// is, and on a Mac its signature has to hold); then nothing happens until nothing on this computer would
// be cut off. Only then Chimera quits, and the new build takes its place (update_swap.go).
//
// An update starts because somebody pressed Update: here, or on the page of the network's host.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	updateLook    = 5 * time.Second // how often it looks whether this computer is free, while it isn't
	updateQuiet   = 8 * time.Second // how long a network's host has to have had no work before it goes
	updateAgain   = 5 * time.Second // after a connection broke
	updateLost    = 5 * time.Minute // how long the host may be out of reach before it's left until its next word
	updateUpWait  = 2 * time.Minute // for the finisher to say it's there: macOS looks a new program over first, and has a queue for that
	updateTryMost = 2 * time.Minute // for the new build to say which one it is (likewise)
)

// How often one order's swap is begun, when something other than the new build cuts it off; and how often a
// build that went back here is tried again because the host asks for it.
const updateTries = 3

// updateNote is what this computer remembers of its updates over a restart: updates/state.json.
type updateNote struct {
	Over     string         `json:"over,omitempty"`      // the order that's done with, one way or the other: it isn't taken up again by itself
	Status   *UpdateStatus  `json:"status,omitempty"`    // how it ended, when not well
	Tries    map[string]int `json:"tries,omitempty"`     // by order
	Backs    map[string]int `json:"backs,omitempty"`     // how often each build didn't come up here, and the one before went back
	HostTurn string         `json:"host_turn,omitempty"` // "Update all" was pressed here for this build: this computer goes last
}

type updateJob struct {
	order   string // the host's order, or one of this computer's own
	built   string
	hand    bool      // its person pressed it here
	pressed time.Time // and when
}

// Updater takes updates on this computer, and offers the ones it has to its network.
type Updater struct {
	app   *App
	store *updateStore

	// This build. (Tests stand in others.)
	version, stamp string
	runs           func() ownPlace
	quit           func(plan *swapPlan) // Chimera ends, and the finisher goes on

	mu      sync.Mutex
	st      UpdateStatus // how this computer's own goes: no State when there's none
	job     *updateJob   // the one under way
	stop    context.CancelFunc
	leaving bool // Chimera is about to end: too late to call it off
	note    updateNote
	why     string // why this computer can't take one ("" when it can)
	started bool
	net     *NetUpdate // what the network's host has
	hubCan  bool       // the host's build knows of updates
	offers  string     // the build that was offered to the host already
	allAt   time.Time  // when "Update all" was pressed here
	said    time.Time

	lending lentHold // lending, while an update has stopped it (update_wait.go)

	work sync.WaitGroup // what goes on in the background

	words  windowWords // what the window's page leaves as Chimera quits for a newer one (update_window.go)
	doorMu sync.Mutex
	inside int           // requests under way that change something (doorway)
	door   chan struct{} // new ones wait while it isn't nil, until it's closed
}

func NewUpdater(a *App) *Updater {
	u := &Updater{app: a, store: newUpdateStore(a.dataDir), version: Version, stamp: buildStamp}
	var once sync.Once
	var place ownPlace
	u.runs = func() ownPlace {
		once.Do(func() { place = whereItRuns(a.shell.kindNow() == "mac" || os.Getenv("CHIMERA_DAEMON") != "") })
		return place
	}
	u.quit = func(*swapPlan) { a.QuitFor("update") }
	return u
}

func (u *Updater) notePath() string { return filepath.Join(u.store.dir, "state.json") }

func (u *Updater) keepNoteLocked() {
	b, err := json.MarshalIndent(u.note, "", "  ")
	if err == nil {
		err = writeFileAtomic(u.notePath(), b)
	}
	if err != nil {
		log.Printf("updates: %v", err)
	}
}

// Start looks at what's there: updates to offer, and how the last one went.
func (u *Updater) Start() {
	if b, err := os.ReadFile(u.notePath()); err == nil {
		u.mu.Lock()
		_ = json.Unmarshal(b, &u.note)
		if u.note.Status != nil {
			u.st = *u.note.Status
		}
		u.mu.Unlock()
	}
	u.store.sweep()
	u.store.look()
	why := tildeWords(u.cant())
	u.mu.Lock()
	u.why = why
	u.mu.Unlock()
	if why != "" && len(u.store.keys()) > 0 {
		log.Printf("updates: this Chimera can't take one: %s", why)
	}
	u.sweepStages()
	u.settle()
	u.mu.Lock()
	u.started = true // from now on it takes the next one
	u.mu.Unlock()
	u.app.notify()
}

// cant is why this computer can't take an update, "" when it can.
func (u *Updater) cant() string {
	switch {
	case len(u.store.keys()) == 0:
		return "it was built without an update key"
	case stampTime(u.stamp).IsZero():
		return "it doesn't say when it was built"
	}
	return u.runs().Why
}

// Look takes note of an update that was put into the store (chimera --add-update).
func (u *Updater) Look() {
	if u.store.look() {
		if p := u.store.offered(); p != nil {
			log.Printf("updates: %s, built %s, is here for %s", p.manifest.name(), p.manifest.Built, strings.Join(p.manifest.platforms(), ", "))
		}
		u.app.notify()
	}
}

func (u *Updater) hub() *Hub {
	u.app.hubMu.Lock()
	defer u.app.hubMu.Unlock()
	return u.app.hub
}

// ready is the update this computer has for the others in the network it hosts: the newest whole one,
// unless it runs a later build itself.
func (u *Updater) ready() *updatePackage {
	p := u.store.offered()
	if p == nil || p.manifest.builtTime().Before(stampTime(u.stamp)) {
		return nil
	}
	return p
}

// mayTake is whether this computer, as the network's host, takes an update that another one offers.
func (u *Updater) mayTake(m updateManifest) error {
	if mine := stampTime(u.stamp); !mine.IsZero() && (m.builtTime().Before(mine) || versionLess(m.Version, u.version)) {
		return errors.New("the host runs a later one")
	}
	if p := u.store.offered(); p != nil && !m.builtTime().After(p.manifest.builtTime()) {
		return errors.New("the host has it already, or a later one")
	}
	return nil
}

// ---------- the network ----------

// beat is what this computer's heartbeat says of updates.
func (u *Updater) beat() updateBeat {
	if u == nil {
		return updateBeat{}
	}
	cfg := u.app.config()
	u.mu.Lock()
	defer u.mu.Unlock()
	var b updateBeat
	switch {
	case !u.started: // it doesn't know yet
	case u.why != "":
		b.UpdateNo = u.why
	case cfg.UpdatesOff:
		b.UpdateNo = updatesOffThere
	}
	b.UpdateOver = u.note.Over
	if u.st.State != "" {
		st := u.st
		st.Waiting = nil
		for _, w := range u.st.Waiting {
			st.Waiting = append(st.Waiting, plainWork(w))
		}
		b.Update = &st
	}
	return b
}

// tildeWords is words that can name a place in this person's home folder, and so the person: other computers
// show them too.
func tildeWords(s string) string {
	home, err := os.UserHomeDir()
	if err != nil || len(home) < 2 {
		return s
	}
	sep := string(filepath.Separator)
	for _, h := range []string{realDir(home), home} {
		s = strings.ReplaceAll(s, h+sep, "~"+sep)
	}
	return s
}

// plainWork is a piece of work without the title of the chat or folder it's about: that's nobody else's
// business.
func plainWork(what string) string {
	what, _, _ = strings.Cut(what, " in “")
	what, _, _ = strings.Cut(what, ": ")
	return what
}

// heard takes in what the network's host says with a heartbeat.
func (u *Updater) heard(snap *NetSnapshot) {
	if u == nil {
		return
	}
	u.Look()
	cfg := u.app.config()
	if !cfg.Joined() { // it has left that network while the answer was on its way
		return
	}
	u.mu.Lock()
	u.net, u.hubCan = snap.Network.Update, contains(snap.Network.Can, canUpdate)
	o, job, leaving := snap.Update.clean(), u.job, u.leaving
	over, backs := o != nil && o.ID == u.note.Over, 0
	if o != nil {
		backs = u.note.Backs[o.Built]
	}
	started := u.started
	u.mu.Unlock()
	if !started || leaving {
		return
	}
	switch {
	case o == nil:
		if job != nil && !job.hand {
			log.Printf("updates: the host called it off")
			u.callOff()
		}
		u.mu.Lock()
		if u.job != nil && !strings.HasPrefix(u.job.order, pressedHere) { // its person pressed it too: it goes on as their own
			u.job.order = pressedHere + randomID(4)
			u.st.Order = u.job.order
			signal1(u.app.node.beatNow)
		}
		u.mu.Unlock()
	case job != nil && job.hand && job.built == o.Built: // its person pressed it too: it's the same one
		u.mu.Lock()
		if u.job == job {
			job.order, u.st.Order = o.ID, o.ID
		}
		u.mu.Unlock()
	case job != nil && (job.hand || job.order == o.ID), over:
	case cfg.UpdatesOff:
		u.over(updateJob{order: o.ID, built: o.Built}, UpdateStatus{State: updDeclined})
	case backs >= updateTries: // whoever asks: every try restarts this computer's Chimera twice
		u.over(updateJob{order: o.ID, built: o.Built}, UpdateStatus{State: updFailed,
			Error: fmt.Sprintf("it went back %d times. Try again on the computer itself.", backs)})
	default:
		if job != nil {
			u.callOff() // a later order takes its place
		}
		u.begin(updateJob{order: o.ID, built: o.Built})
	}
	if h := u.hub(); h != nil {
		u.hostTurn(h)
	} else {
		u.offer()
	}
}

// hostTurn updates the network's host itself, after "Update all": when none of the others is fetching
// anything from it or restarting.
func (u *Updater) hostTurn(h *Hub) {
	u.mu.Lock()
	built, busy := u.note.HostTurn, u.job != nil
	u.mu.Unlock()
	if built == "" || busy || h.updatesGoing() > 0 {
		return
	}
	u.mu.Lock()
	u.note.HostTurn = ""
	u.keepNoteLocked()
	at := u.allAt
	u.mu.Unlock()
	if stampTime(built).After(stampTime(u.stamp)) {
		u.begin(updateJob{order: pressedHere + randomID(4), built: built, hand: true, pressed: at})
	}
}

// leftNetwork is for a computer that isn't in the network any more that it was in: an update which that one's host
// asked for is called off (its person's own goes on), and the next network starts afresh.
func (u *Updater) leftNetwork() {
	if u == nil {
		return
	}
	u.mu.Lock()
	theirs := u.job != nil && !u.job.hand
	u.offers = ""
	if u.note.HostTurn != "" { // "Update all" was pressed, and there are no others any more that would go first
		u.note.HostTurn = ""
		u.keepNoteLocked()
	}
	if u.lending.on {
		u.lending.lent = false
		u.app.aloneLending.Store(false)
	}
	u.mu.Unlock()
	if theirs {
		log.Printf("updates: this computer has left the network whose host asked for it")
		u.callOff()
	}
}

// offer sends an update that was put on this computer to the network's host, which has none as new.
func (u *Updater) offer() {
	p := u.store.offered()
	u.mu.Lock()
	defer u.mu.Unlock()
	if p == nil || !u.hubCan || p.from != "" || p.manifest.Built == u.offers || u.net != nil && !p.manifest.builtTime().After(stampTime(u.net.Built)) {
		return
	}
	u.offers = p.manifest.Built
	u.work.Add(1)
	go func() {
		defer u.work.Done()
		err := u.sendToHost(p)
		var ae *apiError
		switch {
		case err == nil:
			log.Printf("updates: sent %s (built %s) to the network's host", p.manifest.name(), p.manifest.Built)
		case errors.As(err, &ae) && ae.Status == 409:
			log.Printf("updates: %v", err)
		default:
			log.Printf("updates: sending %s to the network's host: %v", p.manifest.name(), err)
			select {
			case <-u.app.quit:
			case <-time.After(time.Minute):
			}
			u.mu.Lock()
			if u.offers == p.manifest.Built {
				u.offers = "" // once more, with a later heartbeat
			}
			u.mu.Unlock()
		}
	}()
}

func (u *Updater) sendToHost(p *updatePackage) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Hour)
	defer cancel()
	go func() {
		select {
		case <-u.app.quit:
			cancel()
		case <-ctx.Done():
		}
	}()
	for {
		var needs updateNeeds
		sent := int64(0)
		err := u.persist(ctx, func() int64 { return sent }, func() error {
			c, err := u.app.node.client()
			if err != nil {
				return err
			}
			_, err = c.call(ctx, http.MethodPost, "/v1/update/offer", map[string]string{
				"manifest": base64.StdEncoding.EncodeToString(p.raw), "sig": base64.StdEncoding.EncodeToString(p.sig)}, &needs)
			return err
		})
		if err != nil || len(needs.Need) == 0 {
			return err
		}
		for _, n := range needs.Need {
			if err = u.putFile(ctx, p, n); err != nil {
				break
			}
		}
		var ae *apiError
		if err == nil || ctx.Err() != nil || errors.As(err, &ae) && ae.Status != 409 && ae.Status != 429 {
			return err
		}
		// The connection broke: what's still missing is asked for again.
		log.Printf("updates: %v; going on in a moment", err)
		if err := rest(ctx, updateAgain); err != nil {
			return err
		}
	}
}

func (u *Updater) putFile(ctx context.Context, p *updatePackage, n updateNeed) error {
	if !updateSumRe.MatchString(n.SHA256) {
		return errors.New("the host asked for something that isn't a file")
	}
	f, err := os.Open(p.blob(n.SHA256))
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if n.Have < 0 || n.Have > fi.Size() {
		n.Have = 0
	}
	if _, err := f.Seek(n.Have, io.SeekStart); err != nil {
		return err
	}
	c, err := u.app.node.client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	idle := time.AfterFunc(updateStall, cancel)
	defer idle.Stop()
	req, err := c.newReq(ctx, http.MethodPut, "/v1/update/files/"+n.SHA256+"?from="+strconv.FormatInt(n.Have, 10), nil)
	if err != nil {
		return err
	}
	req.Body = io.NopCloser(&tickReader{r: io.LimitReader(f, fi.Size()-n.Have), tick: func(int) { idle.Reset(updateStall) }})
	if req.ContentLength = fi.Size() - n.Have; req.ContentLength == 0 { // the host has it all, and ended before it was looked over
		req.Body = http.NoBody // (else it goes as a body whose length isn't known)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	return answerErr(resp)
}

type tickReader struct {
	r    io.Reader
	tick func(n int)
}

func (t *tickReader) Read(b []byte) (int, error) {
	n, err := t.r.Read(b)
	t.tick(n)
	return n, err
}

// answerErr reads a hub's answer to the end: its words, when it says no.
func answerErr(resp *http.Response) error {
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	if resp.StatusCode < 400 {
		return nil
	}
	var e struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(b, &e)
	return &apiError{Status: resp.StatusCode, Msg: firstOf(e.Error, resp.Status)}
}

// ---------- pressed here ----------

// Install updates this computer, because its person pressed Update on it.
func (u *Updater) Install() error {
	p, net := u.store.offered(), (*NetUpdate)(nil)
	u.mu.Lock()
	why, started := u.why, u.started
	if u.app.config().Joined() {
		net = u.net
	}
	u.mu.Unlock()
	switch {
	case !started:
		return errors.New("Chimera has only just started. Try again in a moment.")
	case why != "":
		return errors.New("Chimera can't update itself here: " + sentence(why))
	}
	built := ""
	if p != nil && p.have[updateHere] {
		built = p.manifest.Built
	}
	if net.suits(updateHere) && stampTime(net.Built).After(stampTime(built)) {
		built = net.Built
	}
	if !stampTime(built).After(stampTime(u.stamp)) {
		return errors.New("There's no newer Chimera than this one here.")
	}
	u.mu.Lock()
	busy := u.job != nil
	if busy {
		u.job.hand, u.job.pressed = true, time.Now() // the host asked for it, and now its person wants it too
	}
	u.mu.Unlock()
	if !busy {
		u.begin(updateJob{order: pressedHere + randomID(4), built: built, hand: true, pressed: time.Now()})
	}
	return nil
}

// Send asks the network's other computers to update: these, or all of them, and then this one too. Only
// the host's page can.
func (u *Updater) Send(ids []string, all bool) (asked int, err error) {
	h, p := u.hub(), u.ready()
	switch {
	case h == nil:
		return 0, errors.New("Only the computer that hosts the network can update the others.")
	case p == nil:
		return 0, errors.New("There's no update here to send.")
	case !all && len(ids) == 0:
		return 0, errors.New("Which computer?")
	}
	if all {
		ids = nil
	}
	asked, err = h.OrderUpdate(p.manifest, ids)
	if all && stampTime(p.manifest.Built).After(stampTime(u.stamp)) && p.have[updateHere] {
		u.mu.Lock()
		if u.why == "" && u.job == nil {
			u.note.HostTurn, u.allAt = p.manifest.Built, time.Now()
			u.keepNoteLocked()
			asked++
		}
		u.mu.Unlock()
		u.hostTurn(h) // at once when nobody else is to go first
	}
	signal1(u.app.node.beatNow) // its answer is what the page shows
	u.app.notify()
	return asked, err
}

// Cancel calls off what other computers were asked for (all of it, or theirs), and this one's own update
// when it's named or everything is meant.
func (u *Updater) Cancel(ids []string) {
	if h := u.hub(); h != nil {
		h.CancelUpdate(ids)
	}
	if len(ids) == 0 || slices.Contains(ids, u.app.config().DeviceID) {
		u.mu.Lock()
		u.note.HostTurn = ""
		if u.job == nil {
			u.st, u.note.Status = UpdateStatus{}, nil
		} else if !u.leaving && !strings.HasPrefix(u.job.order, pressedHere) {
			u.note.Over = u.job.order // the host asked for it: its next word would begin it again
			delete(u.note.Tries, u.job.order)
		}
		u.keepNoteLocked()
		u.mu.Unlock()
		u.callOff()
	}
	signal1(u.app.node.beatNow)
	u.app.notify()
}

// ---------- one update ----------

func (u *Updater) begin(job updateJob) {
	ctx, cancel := context.WithCancel(context.Background())
	u.mu.Lock()
	if u.job != nil || u.leaving {
		u.mu.Unlock()
		cancel()
		return
	}
	u.job, u.stop = &job, cancel
	u.st = UpdateStatus{Order: job.order, Built: job.built, State: updDownloading}
	u.note.Status = nil
	u.keepNoteLocked()
	u.mu.Unlock()
	log.Printf("updates: taking the Chimera built %s", job.built)
	u.app.notify()
	u.work.Add(1)
	go func() {
		defer u.work.Done()
		defer cancel()
		u.run(ctx, &job)
	}()
}

// callOff stops the update that's under way, unless Chimera is about to end for it.
func (u *Updater) callOff() {
	u.mu.Lock()
	if u.stop != nil && !u.leaving {
		u.stop()
		u.job, u.stop, u.st = nil, nil, UpdateStatus{}
		signal1(u.app.node.beatNow)
	}
	u.mu.Unlock()
	u.app.notify()
}

// errHostAway is an update that waits for the network's host to come back: its next word starts it again
// where it stopped.
var errHostAway = errors.New("the network's host can't be reached")

func (u *Updater) run(ctx context.Context, job *updateJob) {
	p, err := u.fetch(ctx, job)
	var plan *swapPlan
	if err == nil {
		u.show(job, UpdateStatus{State: updChecking})
		plan, err = u.stage(ctx, job, p)
	}
	if err == nil {
		if err = u.handOver(ctx, job, plan); err != nil {
			plan.clear()
		}
	}
	if err == nil {
		return
	}
	u.mu.Lock()
	mine, now := u.job == job, *job
	u.mu.Unlock()
	switch {
	case !mine: // it was called off, or another one took its place
	case errors.Is(err, errHostAway) && !now.hand:
		log.Printf("updates: %v; going on when it's back", err)
		u.callOff()
	default:
		log.Printf("updates: %v", err)
		u.over(now, UpdateStatus{State: updFailed, Error: sentence(err.Error())})
	}
}

// over ends an update without the new build running here.
func (u *Updater) over(job updateJob, st UpdateStatus) {
	st.Order, st.Built, st.Error = job.order, job.built, tildeWords(st.Error)
	u.mu.Lock()
	u.job, u.stop, u.st = nil, nil, st
	u.note.Status = &st
	if !strings.HasPrefix(job.order, pressedHere) {
		u.note.Over = job.order
	}
	delete(u.note.Tries, job.order)
	u.keepNoteLocked()
	u.mu.Unlock()
	signal1(u.app.node.beatNow)
	u.app.notify()
}

// show changes how the update that's under way goes, and has the network told soon when it's a new state.
func (u *Updater) show(job *updateJob, st UpdateStatus) {
	u.mu.Lock()
	if u.job != job {
		u.mu.Unlock()
		return
	}
	st.Order, st.Built = job.order, job.built
	next := u.st.State != st.State || !slices.Equal(u.st.Waiting, st.Waiting)
	u.st = st
	tell := next || time.Since(u.said) > 700*time.Millisecond
	if tell {
		u.said = time.Now()
	}
	u.mu.Unlock()
	if next {
		signal1(u.app.node.beatNow)
	}
	if tell {
		u.app.notify()
	}
}

// fetch gets this computer's files of the update together: those it has already, and the rest from the
// network's host.
func (u *Updater) fetch(ctx context.Context, job *updateJob) (*updatePackage, error) {
	if p := u.store.madeAt(job.built); p != nil && p.have[updateHere] {
		return p, p.manifest.newerThan(u.version, u.stamp)
	}
	if !u.app.config().Joined() {
		return nil, errors.New("the update isn't here any more")
	}
	var got struct{ Manifest, Sig string }
	err := u.persist(ctx, nil, func() error {
		c, err := u.app.node.client()
		if err == nil {
			_, err = c.call(ctx, http.MethodGet, "/v1/update/manifest?built="+url.QueryEscape(job.built), nil, &got)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(got.Manifest)
	if err != nil {
		return nil, errUnsigned
	}
	sig, err := updateSig(got.Sig)
	if err != nil {
		return nil, err
	}
	in, err := u.store.begin(raw, sig, []string{updateHere}, u.hostName(), "getting")
	if err != nil {
		return nil, err
	}
	m := in.manifest
	if m.Built != job.built {
		in.drop()
		return nil, errors.New("the host sent another update than the one it asked for")
	}
	if err := m.newerThan(u.version, u.stamp); err != nil {
		in.drop()
		return nil, err
	}
	u.reuse(in)
	if err := in.room(); err != nil {
		return nil, err
	}
	var total, had int64
	for _, f := range in.files {
		total += f.Size
	}
	for _, f := range in.files {
		if sizeIs(in.blob(f.SHA256), f.Size) {
			had += f.Size
		}
	}
	for _, f := range in.missing() {
		at := in.part(f)
		tell := func(n int64) {
			at += n
			u.show(job, UpdateStatus{State: updDownloading, Done: had + at, Total: total})
		}
		tell(0)
		err := u.persist(ctx, func() int64 { return at }, func() error {
			at = in.part(f)
			return u.getFile(ctx, in, f, at, tell)
		})
		if err != nil {
			return nil, err
		}
		had += f.Size
	}
	if err := in.keep(); err != nil {
		return nil, err
	}
	p := u.store.madeAt(job.built)
	if p == nil || !p.have[updateHere] {
		return nil, errors.New("the update couldn't be kept here")
	}
	return p, nil
}

// hostName is the computer that hosts the network, by name.
func (u *Updater) hostName() string {
	u.app.node.mu.Lock()
	defer u.app.node.mu.Unlock()
	if u.app.node.snap != nil {
		return firstOf(u.app.node.snap.Network.Name, "the network")
	}
	return "the network"
}

// reuse takes the files that are on this computer already: in another update, or in the Chimera that
// runs here (a part that both builds have the same).
func (u *Updater) reuse(in *updateIn) {
	bySize := map[int64][]string{}
	if own := u.runs(); own.Program != "" {
		_ = filepath.WalkDir(own.Place, func(file string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				if fi, err := d.Info(); err == nil {
					bySize[fi.Size()] = append(bySize[fi.Size()], file)
				}
			}
			return nil
		})
	}
	for _, f := range in.missing() {
		from := bySize[f.Size]
		if file, _, ok := u.store.file(f.SHA256); ok {
			from = append([]string{file}, from...)
		}
		for _, file := range from {
			r, err := os.Open(file)
			if err != nil {
				continue
			}
			part := in.part(f)
			if part == 0 {
				err = in.take(f, r)
			}
			r.Close()
			if err == nil && part == 0 {
				break
			}
		}
	}
}

func (u *Updater) getFile(ctx context.Context, in *updateIn, f updateFile, from int64, tell func(int64)) error {
	if from >= f.Size { // its last try stopped before it was looked over
		return in.more(f, from, strings.NewReader(""), func(int64) {})
	}
	c, err := u.app.node.client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	idle := time.AfterFunc(updateStall, cancel)
	defer idle.Stop()
	req, err := c.newReq(ctx, http.MethodGet, "/v1/update/files/"+f.SHA256, nil)
	if err != nil {
		return err
	}
	if from > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", from))
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 400 {
		return answerErr(resp)
	}
	defer resp.Body.Close()
	if from > 0 && (resp.StatusCode != http.StatusPartialContent || resp.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", from, f.Size-1, f.Size)) {
		tell(-from)
		from = 0 // it sends all of it again
		if resp.StatusCode != http.StatusOK {
			return errors.New("the host sent another part than the one that was asked for")
		}
	}
	if resp.ContentLength >= 0 && resp.ContentLength != f.Size-from {
		return errors.New("the host's file has another size than it should")
	}
	return in.more(f, from, resp.Body, func(n int64) {
		idle.Reset(updateStall)
		if n > 0 {
			tell(n)
		}
	})
}

// persist tries something that needs the network's host until it works: the host may be restarting, or
// this computer has only just woken up. moved says how far it has come: any headway starts the clock
// again.
func (u *Updater) persist(ctx context.Context, moved func() int64, do func() error) error {
	const first = 500 * time.Millisecond
	wait, wrong, at := first, 0, int64(-1)
	var since time.Time
	for {
		err := do()
		if err == nil || ctx.Err() != nil {
			return errors.Join(err, ctx.Err())
		}
		var ae *apiError
		switch {
		case errors.Is(err, errWrongFile):
			if wrong++; wrong >= 3 {
				return err
			}
		case errors.Is(err, syscall.ENOSPC):
			return errors.New("the disk is full")
		case onDisk(err):
			return err
		case errors.As(err, &ae) && ae.Status == 429:
			since, wait = time.Time{}, updateAgain
		case errors.As(err, &ae) && ae.Status != 401 && ae.Status < 500:
			return err
		}
		if moved != nil && moved() > at {
			at, since, wait = moved(), time.Time{}, first
		}
		if since.IsZero() {
			since = time.Now()
		} else if time.Since(since) > updateLost {
			return errHostAway
		}
		if err := rest(ctx, wait); err != nil {
			return err
		}
		wait = min(2*wait, 30*time.Second)
	}
}

// onDisk says that an error came from this computer's own disk: trying the network again doesn't help there.
func onDisk(err error) bool {
	var file *fs.PathError
	var rename *os.LinkError
	return errors.As(err, &file) || errors.As(err, &rename)
}

// stage puts the new build together beside the one that runs, and tries it.
func (u *Updater) stage(ctx context.Context, job *updateJob, p *updatePackage) (*swapPlan, error) {
	own := u.runs()
	if own.Why != "" {
		return nil, errors.New(own.Why)
	}
	if why := cantReplace(own.Place); why != "" {
		return nil, errors.New(why)
	}
	sys := p.manifest.Platforms[updateHere]
	if own.Program == "" { // a program without its app, on a Mac: the update's program is all it needs
		sys.Files = slices.Clone(sys.Files)
		sys.Files = slices.DeleteFunc(sys.Files, func(f updateFile) bool { return f.Path != sys.Program })
	}
	id := randomID(6)
	plan := &swapPlan{
		Format: planFormat, ID: id, From: u.stamp, To: p.manifest.Built, Version: p.manifest.Version, At: time.Now(),
		Data: realDir(u.app.dataDir), Port: u.app.uiPort, Place: own.Place, Stage: filepath.Join(filepath.Dir(own.Place), ".Chimera-update-"+id),
		How: own.How, Unit: own.Unit, Args: ownArgs(os.Args[1:]), PID: os.Getpid(), Step: stepReady,
		file: planPath(realDir(u.app.dataDir)), pace: updatePace(),
	}
	plan.Dir, _ = os.Getwd()
	plan.Old = planBuild{Program: own.Program, Sum: fileSum(filepath.Join(own.Place, filepath.FromSlash(own.Program)))}
	if plan.Old.Sum == "" {
		return nil, errors.New("the Chimera that runs isn't where it was started from any more")
	}
	var need int64
	for _, f := range sys.Files {
		need += f.Size
		if f.Path == sys.Program {
			plan.New = planBuild{Sum: f.SHA256}
			need += f.Size
		}
	}
	if err := updateSpace(filepath.Dir(own.Place), need); err != nil {
		return nil, err
	}
	if err := os.Mkdir(plan.Stage, 0o700); err != nil {
		return nil, fmt.Errorf("nothing can be put beside %s: %w", filepath.Base(own.Place), err)
	}
	if err := os.WriteFile(plan.in("id"), []byte(id+" "+dataMark(u.app.dataDir)+"\n"), 0o600); err != nil {
		_ = os.RemoveAll(plan.Stage)
		return nil, err
	}
	hideFolder(plan.Stage)
	if err := u.build(ctx, p, sys, own, plan); err != nil {
		plan.clear()
		return nil, err
	}
	return plan, nil
}

// ownArgs is what Chimera was started with, without what its window program added.
func ownArgs(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		name, _, given := strings.Cut(strings.TrimLeft(args[i], "-"), "=")
		switch {
		case !strings.HasPrefix(args[i], "-"):
			out = append(out, args[i])
		case name == "shell":
			if !given {
				i++
			}
		case name == "again", strings.HasPrefix(name, "psn_"):
		default:
			out = append(out, args[i])
		}
	}
	return out
}

func (u *Updater) build(ctx context.Context, p *updatePackage, sys updatePlatform, own ownPlace, plan *swapPlan) error {
	fresh := plan.build("new")
	program := fresh
	if own.Program != "" {
		plan.New.Program = sys.Program
		program = filepath.Join(fresh, filepath.FromSlash(sys.Program))
		if err := unpackUpdate(ctx, p, sys, fresh); err != nil {
			return err
		}
	} else if err := unpackFile(p, sys.Files[0], fresh); err != nil {
		return err
	}
	// It has to be able to run here, and be the build it's said to be, before anything stops for it. And
	// the running program's own place mustn't hold a later one, put there by hand.
	want := "chimera " + p.manifest.Version + " built " + p.manifest.Built
	if got, err := askBuild(ctx, program); err != nil {
		return fmt.Errorf("the new build doesn't run on this computer: %w", err)
	} else if got != want {
		return fmt.Errorf("the new build isn't the one it should be: it says %q", cutWords(got, 80))
	}
	here := filepath.Join(own.Place, filepath.FromSlash(own.Program))
	if got, err := askBuild(ctx, here); err == nil {
		if _, stamp, ok := strings.Cut(got, " built "); ok && !stampTime(stamp).Before(p.manifest.builtTime()) {
			return errors.New("a Chimera as new as this one was put in its place already: quit Chimera and open it again")
		}
	}
	if own.Program != "" && runtime.GOOS == "darwin" {
		if out, err := exec.CommandContext(ctx, "/usr/bin/codesign", "--verify", "--strict", fresh).CombinedOutput(); err != nil {
			return fmt.Errorf("the new app's signature doesn't hold: %s", cutWords(strings.ReplaceAll(string(out), fresh, "it"), 200))
		}
	}
	return copyFileMode(program, plan.build("finish"), 0o700)
}

// unpackUpdate writes a system's files into a folder that isn't there yet.
func unpackUpdate(ctx context.Context, p *updatePackage, sys updatePlatform, dir string) error {
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	for _, f := range sys.Files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		to := filepath.Join(dir, filepath.FromSlash(f.Path))
		if !filepath.IsLocal(filepath.FromSlash(f.Path)) { // (the manifest's own check has seen to it)
			return errWrongFile
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if f.Link != "" {
			if err := os.Symlink(filepath.FromSlash(f.Link), to); err != nil {
				return err
			}
			continue
		}
		if err := unpackFile(p, f, to); err != nil {
			return err
		}
	}
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			err = os.Chmod(p, 0o755) // whatever this person's umask is, as with the files
		}
		return err
	})
}

func unpackFile(p *updatePackage, f updateFile, to string) error {
	mode := os.FileMode(0o644)
	if f.Run {
		mode = 0o755
	}
	r, err := os.Open(p.blob(f.SHA256))
	if err != nil {
		return err
	}
	defer r.Close()
	if err := writeChecked(to, r, f.Size, f.SHA256, mode); err != nil {
		if errors.Is(err, errWrongFile) { // the disk has spoilt it since it came: the next try gets it anew
			r.Close()
			_ = os.Remove(p.blob(f.SHA256))
		}
		return err
	}
	return os.Chmod(to, mode)
}

// askBuild has a Chimera say which one it is.
func askBuild(ctx context.Context, program string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, updateTryMost)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "--version")
	cmd.WaitDelay = 2 * time.Second
	hideWindow(cmd)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		err = errors.New("it didn't answer")
	}
	return strings.TrimSpace(string(out)), err
}
