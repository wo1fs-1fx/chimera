package main

// ollama_builtin.go: Chimera's own Ollama, so nobody has to install or open one. When nothing answers
// at Ollama's usual address, Chimera starts one itself: its own (ollama_runtime.go), or a newer one
// that's installed here, with the same models either way (Ollama keeps them in one place). It stops
// with Chimera, however Chimera ends, and is started again when it stops by itself.
//
// An Ollama that answers already is used as it is and never stopped, whoever started it. And when
// the person opens Ollama's own app while Chimera's own runs, Chimera's gives way as soon as nothing
// uses it: the app tries the port again every second until it's free.
//
// It's only ever started at the usual address (127.0.0.1:11434), with the switch in Settings on, and
// never when Chimera was started with --ollama or with CHIMERA_NO_BUILTIN_OLLAMA set: tests and test
// copies would otherwise start one on a port that a person's own Chimera uses.
// CHIMERA_TEST_OLLAMA_PORT makes another port the usual one.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Tests shorten these.
var (
	ownStartWait  = 60 * time.Second       // how long a start may take: macOS may be asking whether Chimera may read the drive its models are on
	ownHangs      = 20 * time.Second       // one that has answered and doesn't for this long hangs
	ownWarmWait   = 3 * time.Minute        // and what macOS does for a program's first use of the graphics chip (warmUp)
	ownStopWait   = 5 * time.Second        // from asking it to stop to stopping it
	ownSecondLook = 800 * time.Millisecond // nothing answered: a second look before one is started
	ownAppWait    = 20 * time.Second       // how long Ollama's own app gets to have its server up (again)
	ownDoorFresh  = 5 * time.Second        // its app tries every second: a try older than this isn't one any more
	ownIgnoreDoor = 10 * time.Minute       // after giving way for nothing, its app is left at the door this long
	ownIdle       = 10 * time.Second       // nothing has used it for this long: it may be stopped
	ownStoreWait  = 5 * time.Second        // for a look into the folder of models
	ownOthersWait = 3 * time.Minute        // Ollama's own app waits at most this long for other programs that use Chimera's
	ownUnitFresh  = 10 * time.Second       // what its service on Linux is at is asked no more often than this
	ownTheirsFor  = time.Minute            // an Ollama that isn't Chimera's has answered this long: it's noted

	// How long it waits before it starts one again that stopped by itself or wouldn't start: by how
	// many times that happened in the last ownEndedFor.
	ownWaits    = []time.Duration{2 * time.Second, 10 * time.Second, time.Minute, time.Minute, 10 * time.Minute}
	ownEndedFor = 10 * time.Minute
	fetchWaits  = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}

	ownLogMax  = int64(8 << 20) // its log is cut to its last part past this
	ownLogKeep = int64(1 << 20)
)

// ollamaPort is Ollama's usual port.
func ollamaPort() string {
	if p := os.Getenv("CHIMERA_TEST_OLLAMA_PORT"); p != "" {
		if n, err := strconv.Atoi(p); err == nil && n > 0 && n < 65536 {
			return p
		}
	}
	return "11434"
}

// usualOllama says whether an address is Ollama's usual one on this computer.
func usualOllama(base string) bool {
	u, err := url.Parse(base)
	return err == nil && u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost") && u.Port() == ollamaPort()
}

// loopbackURL says whether an address is this computer's own.
func loopbackURL(base string) bool {
	u, err := url.Parse(base)
	if err != nil {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
}

// ollamaAway is the computer an address leads to when that isn't this one ("" for this one). A name is another
// computer's: it isn't looked up, since that can take seconds.
func ollamaAway(base string) string {
	u, err := url.Parse(base)
	if err != nil || loopbackURL(base) || strings.EqualFold(u.Hostname(), "localhost") {
		return ""
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil {
		own, _ := net.InterfaceAddrs()
		for _, o := range own {
			if n, ok := o.(*net.IPNet); ok && n.IP.Equal(ip) {
				return ""
			}
		}
	}
	return u.Hostname()
}

// ollamaPlan is what Chimera could do about an Ollama that doesn't answer.
type ollamaPlan int

const (
	ollamaNone  ollamaPlan = iota // nothing itself: opening an installed one (startOllama), as before 1.3.0
	ollamaRun                     // start one: its own, or one that's installed
	ollamaFetch                   // download its own first: there's none on this computer
)

type builtinOllama struct {
	app    *App
	mon    *OllamaMonitor
	root   string // <data>/ollama: its versions, downloads and log
	system string // "darwin-arm64"; tests try another system's way
	pins   ollamaPins
	exe    string // this program: a packed one is found from it

	// What's installed on this computer: the newest Ollama Chimera could run, and whether there's any
	// at all (tests stand in their own answers).
	installed    func() (ollamaRuntime, bool)
	anyInstalled func() bool

	prog dlProgress // of the download or the unpacking under way

	mu       sync.Mutex
	proc     *ownServer  // its server, from its start until its end is seen to
	turn     *ollamaTurn // the start under way
	getting  string      // what that turn is at: "download", "unpack", or ""
	plan     ollamaPlan  // as last looked
	misses   int         // looks in a row that found nothing answering
	downAt   time.Time   // the first of them
	ended    []time.Time // lately: ends nobody asked for, and starts that failed
	fetched  int         // downloads that failed in a row
	next     time.Time   // it isn't started by itself before then
	why      string      // why there's none, for the page
	doubt    bool        // the last start failed: its files are read whole before the next one
	skip     string      // an installed one that wouldn't start: Chimera's own is used instead
	quitting bool        // Chimera is: nothing is started any more
	gaveWay  time.Time   // when it last stopped for Ollama's own app
	ignore   time.Time   // that app is left at the door until then
	versions map[string]seenOllama
	written  string // the models as they were when olderToo last looked at them
	away     string // the folder of models set in Ollama's own app, which wasn't there at the last start

	unit             string // what Ollama's service on Linux is at, as of unitAt
	unitOn           bool   // it starts with the computer
	unitAt           time.Time
	left             bool      // that service is stopped: none is started by itself in its place
	atDoor, doorSeen time.Time // since when, and when last, something else was to have the port
	theirsSince      time.Time // since when an Ollama that isn't Chimera's has answered
	placesFor        int       // it was started again to give so many answers at once
}

// ollamaTurn is one start under way: finding the program, getting it ready, starting it.
type ollamaTurn struct {
	done   chan struct{} // closed when it's over
	err    error         // set before done closes
	cancel context.CancelFunc
}

// ownServer is a server Chimera started.
type ownServer struct {
	rt      ollamaRuntime
	cmd     *exec.Cmd
	log     *os.File
	started time.Time
	watch   *childWatch
	exited  chan struct{} // closed once its end is recorded
	up      bool          // it has answered
	asked   bool          // its end was asked for
	lookAt  time.Time     // when its log's size was last looked at
	places  int           // how many answers at once it was told to give, 0: nothing said (ollama_places.go)
}

func newBuiltinOllama(app *App, mon *OllamaMonitor) *builtinOllama {
	b := &builtinOllama{app: app, mon: mon, system: runtime.GOOS + "-" + runtime.GOARCH, versions: map[string]seenOllama{}}
	if app != nil {
		b.root = filepath.Join(app.dataDir, "ollama")
	}
	b.exe, _ = os.Executable()
	b.installed, b.anyInstalled = b.installedOllama, ollamaInstalled
	var err error
	if b.pins, err = readOllamaPins(ollamaRuntimeList); err != nil {
		log.Printf("ollama: %v", err) // a test reads the list: it can't get this far
	}
	return b
}

// allowed says whether Chimera may start an Ollama itself.
func (b *builtinOllama) allowed() bool {
	return b.app != nil && b.app.ollamaOverride == "" && os.Getenv("CHIMERA_NO_BUILTIN_OLLAMA") == "" &&
		b.app.config().AutoStartOllama && usualOllama(b.mon.Client().Base)
}

// look says what Chimera could do now if no Ollama answered, and keeps it for the page.
func (b *builtinOllama) look() ollamaPlan {
	plan := ollamaNone
	if b.allowed() {
		if _, ok := b.pick(false); ok {
			plan = ollamaRun
		} else if _, ok := b.pins.Releases[b.system]; ok && !strings.HasPrefix(b.system, "darwin") && !b.anyInstalled() {
			plan = ollamaFetch
		}
	}
	b.mu.Lock()
	b.plan = plan
	b.mu.Unlock()
	return plan
}

// pick is the Ollama that Chimera would start: its own (unpacked, or still packed: Exe is "" then),
// unless a newer one is installed, which made or got the newest models here. On Linux an installed
// one is used where Chimera has none of its own; on a Mac or on Windows its app is opened instead,
// as before (ollamaNone). whole has Chimera's own files read through.
func (b *builtinOllama) pick(whole bool) (ollamaRuntime, bool) {
	own, have := b.ownReady(whole)
	if !have && strings.HasPrefix(b.system, "darwin") && macOSAtLeast(14) && ollamaPackAt(b.exe, b.pins) != "" {
		own, have = ollamaRuntime{Version: b.pins.Version, Own: true}, true
	}
	installed, ok := b.installed()
	switch {
	case !ok:
	case have:
		b.mu.Lock()
		skip := b.skip == installed.words()
		b.mu.Unlock()
		if versionLess(own.Version, installed.Version) && !skip {
			return installed, true
		}
	case strings.HasPrefix(b.system, "linux"):
		return installed, true
	}
	return own, have
}

// macOSAtLeast says whether this Mac's system is new enough (Ollama needs macOS 14).
func macOSAtLeast(major int) bool {
	macOSMajorOnce.Do(func() {
		v, _, _ := strings.Cut(runOut(3*time.Second, "/usr/bin/sw_vers", "-productVersion"), ".")
		macOSMajor, _ = strconv.Atoi(v)
	})
	return macOSMajor == 0 || macOSMajor >= major
}

var (
	macOSMajorOnce sync.Once
	macOSMajor     int
)

// ---------- after each look (the monitor's loop) ----------

// tend is called after each of the monitor's looks: it starts one when there's none, and minds the
// one it started.
func (b *builtinOllama) tend() {
	up, allowed := b.mon.Running(), b.allowed()
	b.mu.Lock()
	p, t, quitting := b.proc, b.turn, b.quitting
	loading := b.getting == "download"
	if up {
		b.misses, b.downAt, b.gaveWay = 0, time.Time{}, time.Time{}
	} else if b.downAt.IsZero() {
		b.downAt = time.Now()
	}
	hangs := !up && allowed && p != nil && p.up && time.Since(b.downAt) > ownHangs // else mind stops it
	b.mu.Unlock()
	b.theirsAnswers(up && p == nil)
	switch {
	case t != nil && loading && up && p == nil:
		log.Printf("ollama: another Ollama answers now, so Chimera's own isn't downloaded any further")
		t.cancel() // what it has of it is kept
	case quitting || t != nil:
	case hangs && (ollamaIdleFor() > ownIdle || ollamaSilentFor() > 3*ownHangs):
		// Nothing waits for it, so nothing else would have it started again (bring); or what does would wait for ever.
		b.begin(false)
	case p != nil:
		b.mind(p)
	case !up:
		b.missing()
	}
}

// missing is a look that found no Ollama, with none of Chimera's own under way.
func (b *builtinOllama) missing() {
	plan := b.look()
	if plan == ollamaNone {
		return
	}
	b.mu.Lock()
	b.misses++
	misses, next, gave, since := b.misses, b.next, !b.gaveWay.IsZero(), time.Since(b.downAt)
	b.mu.Unlock()
	if time.Now().Before(next) || plan == ollamaFetch && b.leftToThem() {
		return
	}
	// One look isn't enough: an Ollama that's being restarted, or a computer that has just started
	// and opens several things at once.
	if misses < 2 {
		time.AfterFunc(ownSecondLook, b.mon.Kick)
		return
	}
	if b.theirTurn() || !gave && b.theirsComes(since) || b.serviceStopped() {
		return
	}
	b.begin(false)
}

// theirsComes: Ollama's own app is running but its server isn't, so it's starting that (they may both have been
// opened with the computer), or starting it again, and has the port to itself for a while. The same for the system's
// own service on Linux, which would find the port taken and try again for ever.
func (b *builtinOllama) theirsComes(since time.Duration) bool {
	return since < ownAppWait && ollamaAppRuns()
}

// serviceStopped says whether this computer has Ollama as a service that starts with it and somebody has stopped: it's
// left that way, since one started here would run as another user, with none of its models. Asked for (a chat, Connect,
// the button) Chimera does start one.
func (b *builtinOllama) serviceStopped() bool {
	at, starts := b.service()
	left := starts && at == "inactive"
	b.mu.Lock()
	b.left = left
	b.mu.Unlock()
	return left
}

// service is what Ollama's service on Linux is at, as of a few seconds ago at most ("": there's none), and whether it
// starts with the computer.
func (b *builtinOllama) service() (at string, starts bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if time.Since(b.unitAt) > ownUnitFresh {
		b.unit, b.unitOn = ollamaUnit()
		b.unitAt = time.Now()
	}
	return b.unit, b.unitOn
}

// theirTurn says whether Chimera's own stopped for Ollama's own app, whose server may still come up in
// a moment. When it hasn't come after a while, that app is left at the door.
func (b *builtinOllama) theirTurn() bool {
	b.mu.Lock()
	gaveWay := b.gaveWay
	b.mu.Unlock()
	if gaveWay.IsZero() {
		return false
	}
	if time.Since(gaveWay) < ownAppWait && ollamaAppRuns() {
		return true
	}
	b.mu.Lock()
	b.gaveWay, b.ignore = time.Time{}, time.Now().Add(ownIgnoreDoor)
	b.mu.Unlock()
	log.Printf("ollama: Ollama's own app didn't come up, so Chimera starts its own again")
	return false
}

// mind looks after the server Chimera started.
func (b *builtinOllama) mind(p *ownServer) {
	if !b.runs() {
		return
	}
	b.trimLog(p)
	b.olderToo(false)
	if ollamaIdleFor() <= ownIdle {
		return
	}
	off := !b.allowed() // switched off in Settings, or another address
	back := !off && b.storeBack()
	door := !off && !back && b.appAtTheDoor(p.started)
	places := 0
	if !off && !back && !door {
		if places = b.otherPlaces(p); places == 0 || !b.mon.places.free(b.mon.places.now()) { // that's nothing to cut anybody off for
			return
		}
	}
	if (places == 0 || runtime.GOOS == "windows") && b.othersUse(p) { // (whether a model works for another program Windows doesn't say)
		return
	}
	// It goes, unless something has just begun to use it. What begins from here on waits until it's gone,
	// and has one started again or goes on with the app's: nothing is asked of a server on its way out.
	ollamaUse.gate.Lock()
	defer ollamaUse.gate.Unlock()
	if ollamaIdleFor() <= ownIdle || places > 0 && b.mon.places.usedNow(b.mon.places.now()) {
		return
	}
	if off {
		b.stopServer(p, "it was switched off in Settings, or another address was set")
	} else if back {
		b.stopServer(p, "the folder with its models is there now, and it's started again with that")
	} else if places > 0 {
		b.mu.Lock()
		b.placesFor = places
		b.mu.Unlock()
		b.stopServer(p, "it's started again, so that it gives "+answersAtOnce(places))
	} else {
		b.mu.Lock()
		b.gaveWay = time.Now()
		b.mu.Unlock()
		b.stopServer(p, "Ollama's own app was opened, and gets the port")
		for _, d := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second} {
			time.AfterFunc(d, b.mon.Kick)
		}
	}
	b.mon.check()
}

// startedWith is Chimera's own Ollama as it was started, while it runs or comes up.
func (b *builtinOllama) startedWith() (ollamaStart, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.proc == nil {
		return ollamaStart{}, false
	}
	return ollamaStart{PID: b.proc.cmd.Process.Pid, By: startedHere, Set: b.proc.places, Known: true, Version: b.proc.rt.Version}, true
}

// otherPlaces is how many answers at once Chimera's own should give, when that's another number than it was started with, 0
// when it isn't, or can't be said now. It isn't started twice for the same number, should it not have come of the first time.
func (b *builtinOllama) otherPlaces(p *ownServer) int {
	want, _ := b.mon.places.wantOf(true)
	b.mu.Lock()
	defer b.mu.Unlock()
	switch {
	case want == max(1, p.places):
		b.placesFor = 0
	case want > 0 && want != b.placesFor && theirPlaces(b.app) == 0:
		return want
	}
	return 0
}

// theirPlaces is how many answers at once a person's own environment, which Chimera was opened with, has Ollama give, 0 when
// it says nothing. What Chimera put into their session itself isn't theirs (Config.OllamaPlaces).
func theirPlaces(a *App) int {
	n := placesOf(os.Environ())
	if n == a.config().OllamaPlaces {
		return 0
	}
	return n
}

// storeBack says whether the folder of models that wasn't there at the last start is there now: its drive was plugged in.
func (b *builtinOllama) storeBack() bool {
	b.mu.Lock()
	away := b.away
	b.mu.Unlock()
	if away == "" {
		return false
	}
	there, _ := inTime(ownStoreWait, func() bool { return storeThere(away) })
	return there
}

// othersUse says whether other programs are at work with Chimera's own (an editor's assistant, "ollama pull" in a
// terminal): they get some time to finish before it goes, and a download as long as it goes on.
func (b *builtinOllama) othersUse(p *ownServer) bool {
	now := time.Now()
	b.mu.Lock()
	if now.Sub(b.doorSeen) > time.Minute { // it's a new one that wants the port
		b.atDoor = now
	}
	b.doorSeen = now
	since := now.Sub(b.atDoor)
	b.mu.Unlock()
	if portClients(ollamaPort(), p.cmd.Process.Pid) == 0 {
		return false
	}
	dir := b.storeInUse()
	loading, _ := inTime(ownStoreWait, func() bool { return pullUnderWay(dir, now) })
	return loading || since < ownOthersWait
}

// olderToo writes down the models made while Chimera's own runs for older Ollamas as well (keepForOlder): after each
// change in what's there, and before it stops (last).
func (b *builtinOllama) olderToo(last bool) {
	var now strings.Builder
	for _, m := range b.mon.State().Models {
		fmt.Fprintln(&now, m.Name, m.Digest)
	}
	b.mu.Lock()
	same := b.written == now.String()
	b.mu.Unlock()
	if (same || now.Len() == 0) && !last {
		return
	}
	dir := b.storeInUse()
	n, ok := inTime(ownStoreWait, func() int { return keepForOlder(dir) })
	if !ok {
		return // again at the next look
	}
	if n > 0 {
		log.Printf("ollama: wrote down %s for older Ollamas too, which would delete what they don't know of", countOf(n, "model", "models"))
	}
	b.mu.Lock()
	b.written = now.String()
	b.mu.Unlock()
}

// downFor is how long no Ollama has answered: 0 while one does.
func (b *builtinOllama) downFor() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.downAt.IsZero() {
		return 0
	}
	return time.Since(b.downAt)
}

// ---------- one start at a time ----------

// begin starts an Ollama, or joins the start under way. byHand: the person asked for it (the button),
// which also takes back a download they had stopped.
func (b *builtinOllama) begin(byHand bool) *ollamaTurn {
	if byHand {
		_ = os.Remove(b.declinedFile())
		_ = os.Remove(b.theirsFile())
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.turn != nil {
		return b.turn
	}
	ctx, cancel := context.WithCancel(context.Background())
	t := &ollamaTurn{done: make(chan struct{}), cancel: cancel}
	if b.quitting {
		cancel()
		t.err = errors.New("Chimera is quitting")
		close(t.done)
		return t
	}
	b.turn = t
	if byHand {
		b.ended, b.fetched, b.next = nil, 0, time.Time{}
	}
	go func() {
		fetching := false
		err := b.bring(ctx, &fetching)
		stopped := ctx.Err() != nil
		cancel()
		if err == nil {
			b.mon.check() // what it has is known before anyone goes on
		}
		b.mu.Lock()
		b.turn, b.getting = nil, ""
		switch {
		case err == nil:
			b.why, b.doubt, b.fetched = "", false, 0
		case stopped:
			t.err = errors.New("Ollama's start was called off")
			if fetching {
				t.err = errors.New("Ollama's download was stopped")
			}
		case fetching:
			b.next = time.Now().Add(fetchWaits[min(b.fetched, len(fetchWaits)-1)])
			b.fetched++
			b.why = "Chimera couldn't download Ollama: " + strings.TrimSuffix(err.Error(), " (install again to fetch it again)")
			if w := fetchWords(err); w != "" {
				b.why = "Chimera couldn't download Ollama. " + strings.TrimSuffix(w, ".")
			}
			t.err = errors.New(b.why)
		default:
			b.doubt = true
			b.endedLocked("Ollama didn't start: " + err.Error())
			t.err = errors.New(b.why)
		}
		next := b.next
		b.mu.Unlock()
		if err != nil && !stopped {
			log.Printf("ollama: %s", t.err)
			time.AfterFunc(time.Until(next)+50*time.Millisecond, b.mon.Kick)
		}
		close(t.done)
		b.mon.Kick()
		b.app.notify()
	}()
	return t
}

// endedLocked notes an end nobody asked for, or a start that failed: why there's no Ollama now, and
// how long until it's started again by itself.
func (b *builtinOllama) endedLocked(why string) {
	now := time.Now()
	lately := []time.Time{now}
	for _, t := range b.ended {
		if now.Sub(t) < ownEndedFor {
			lately = append(lately, t)
		}
	}
	b.ended, b.why = lately, strings.TrimRight(why, ". ")
	b.next = now.Add(ownWaits[min(len(lately), len(ownWaits))-1])
}

// bring has an Ollama answer at the usual address: one that does already, or one it starts.
func (b *builtinOllama) bring(ctx context.Context, fetching *bool) error {
	if b.answers(ctx, 2*time.Second) {
		return nil
	}
	// Something needs one just as Ollama's own app starts its own, or was given the port.
	for began := time.Now(); b.mon.places.opening() || b.theirTurn() || b.theirsComes(max(time.Since(began), b.downFor())); {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(ownSecondLook):
		}
		if b.answers(ctx, 2*time.Second) {
			return nil
		}
	}
	b.mu.Lock()
	p, doubt := b.proc, b.doubt
	b.mu.Unlock()
	if p != nil { // Chimera's own runs and doesn't answer: a busy moment, or it hangs
		if b.waitAnswer(ctx, p, ownHangs) {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		log.Printf("ollama: Chimera's own stopped answering, so it's started again")
		b.stopServer(p, "it stopped answering")
	}
	rt, ok := b.pick(doubt)
	if !ok || rt.Exe == "" { // not here yet, or not as a program
		done := b.app.underWay("getting Ollama ready")
		defer done()
		var err error
		if strings.HasPrefix(b.system, "darwin") {
			pack := ollamaPackAt(b.exe, b.pins)
			if pack == "" {
				return errors.New("Chimera's own isn't whole any more, and this Chimera came without another copy of it")
			}
			err = b.unpackMac(ctx, pack)
		} else {
			*fetching = true
			err = b.fetchOwn(ctx)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return err
		}
		if rt, ok = b.pick(false); !ok || rt.Exe == "" {
			return errors.New("its files aren't where they were just put")
		}
		*fetching = false
		b.showGetting("", 0)
		if b.answers(ctx, 2*time.Second) { // getting it ready may have taken a while
			return nil
		}
	}
	err := b.run(ctx, rt)
	if err != nil && ctx.Err() == nil && !rt.Own && !errors.As(err, new(errOllamaPort)) && !errors.As(err, new(errOllamaSlow)) {
		b.mu.Lock()
		b.skip = rt.words()
		b.mu.Unlock()
	}
	return err
}

// showGetting says what the start under way is at, for the page, and starts counting its bytes.
func (b *builtinOllama) showGetting(what string, total int64) {
	b.prog.reset(total)
	b.mu.Lock()
	b.getting = what
	t := b.turn
	b.mu.Unlock()
	b.app.notify()
	if what != "download" || t == nil {
		return
	}
	go func() { // the page follows it
		for {
			select {
			case <-t.done:
				return
			case <-time.After(time.Second):
				b.app.notify()
			}
		}
	}()
}

// warmUp has macOS compile the programs that models run in on the graphics chip, before the server
// needs them. The first time takes 10 seconds and more, longer on an older Mac; macOS keeps them, and
// then it's a tenth of a second. Ollama gives its own first look at the graphics chip 30 seconds, and
// when that isn't enough it goes on without one: every model runs on the processor, many times slower,
// until it's started again.
func (b *builtinOllama) warmUp(ctx context.Context, rt ollamaRuntime) {
	exe := filepath.Join(rt.Dir, "llama-server")
	if !strings.HasPrefix(b.system, "darwin") || !fileExists(exe) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, ownWarmWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "--list-devices")
	cmd.Dir, cmd.Env, cmd.WaitDelay = rt.Dir, engineEnv(), 5*time.Second
	newProcessGroup(cmd)
	started := time.Now()
	err := cmd.Run()
	if took := time.Since(started); err != nil && ctx.Err() == nil {
		log.Printf("ollama: its model program couldn't look at the graphics chip: %v", err)
	} else if took > 2*time.Second {
		log.Printf("ollama: macOS got the graphics chip's programs ready in %.1f s", took.Seconds())
	}
}

// run starts the server and waits until it answers.
func (b *builtinOllama) run(ctx context.Context, rt ollamaRuntime) error {
	b.warmUp(ctx, rt)
	if err := ctx.Err(); err != nil {
		return err
	}
	// The port has to be free. One that's open and doesn't answer may be an Ollama that's busy
	// starting, so it gets a moment; anything else there is said plainly.
	addr, began := "127.0.0.1:"+ollamaPort(), time.Now()
	for i := 0; portOpen(addr); i++ {
		if b.answers(ctx, 2*time.Second) {
			return nil
		}
		// Ollama's own opens its port first and answers once it has seen to the graphics chip, up to 30 seconds later.
		if i >= 4 && (time.Since(began) > ownStartWait || !ollamaAppRuns()) {
			return errPortTaken
		}
		select {
		case <-time.After(ownSecondLook):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := os.MkdirAll(b.root, 0o755); err != nil {
		return err
	}
	logPath := b.logPath()
	_ = os.Rename(logPath, logPath+".1")
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	cmd := exec.Command(rt.Exe, "serve")
	cmd.Args[0] = ollamaExeName // an installed one too: Ollama's own app stops others by their name
	cmd.Dir = rt.Dir
	cmd.Env = b.env()
	if err := ctx.Err(); err != nil { // called off meanwhile
		logf.Close()
		return err
	}
	cmd.Stdout, cmd.Stderr = logf, logf
	newProcessGroup(cmd)
	hideWindow(cmd)
	p := &ownServer{rt: rt, cmd: cmd, log: logf, started: time.Now(), exited: make(chan struct{}), places: placesOf(cmd.Env)}
	if err := cmd.Start(); err != nil {
		logf.Close()
		return fmt.Errorf("its program couldn't be run (%v)", err)
	}
	p.watch = startWatchdog(cmd, "")
	b.mu.Lock()
	b.proc = p
	b.mu.Unlock()
	go b.follow(p)
	log.Printf("ollama: started %s (pid %d)", rt.words(), cmd.Process.Pid)
	if b.waitAnswer(ctx, p, ownStartWait) {
		b.mu.Lock()
		p.up = true
		b.mu.Unlock()
		log.Printf("ollama: %s is ready after %.1f s", rt.words(), time.Since(p.started).Seconds())
		if rt.Own {
			b.dropOlder()
		}
		return nil
	}
	select {
	case <-p.exited:
		if b.answers(ctx, 2*time.Second) { // another one took the port first
			log.Printf("ollama: another Ollama came first, so that one is used")
			return nil
		}
		why := ollamaEndWords(logPath, p.cmd.ProcessState)
		if strings.Contains(why, "address already in use") || strings.Contains(why, "Only one usage of each socket address") {
			return errPortTaken
		}
		return errors.New(firstOf(why, "it ended at once"))
	default:
	}
	b.stopServer(p, "its start was called off, or took too long")
	if err := ctx.Err(); err != nil {
		return err
	}
	return errOllamaSlow{fmt.Sprintf("it wasn't ready after %s%s", durWords(ownStartWait), driveWords(b.storeInUse()))}
}

// Why a start failed that says nothing of the program that was started.
type (
	errOllamaPort struct{}
	errOllamaSlow struct{ words string }
)

var errPortTaken = errOllamaPort{}

func (errOllamaPort) Error() string {
	return "another program on this computer is using port " + ollamaPort() + ", which is Ollama's"
}
func (e errOllamaSlow) Error() string { return e.words }

// words names it, for the log: "Chimera's own Ollama 0.40.21", "the installed Ollama 0.41.0".
func (rt ollamaRuntime) words() string {
	if rt.Own {
		return "Chimera's own Ollama " + rt.Version
	}
	return "the installed Ollama " + rt.Version + " (" + rt.Exe + ")"
}

// driveWords is what may hold up a start when the models are on an external drive.
func driveWords(store string) string {
	at, _ := inTime(ownStoreWait, func() string { return realDir(store) })
	if runtime.GOOS == "darwin" && strings.HasPrefix(firstOf(at, store), "/Volumes/") {
		return " (its models are on an external drive: if macOS asks whether Chimera may access it, click Allow)"
	}
	return ""
}

// ollamaEndWords is why a server ended: an error it wrote last, or the signal that ended it. "" when
// neither says. Most of its log is a line for each request, and what its models' programs do.
func ollamaEndWords(logPath string, end *os.ProcessState) string {
	lines, _ := logTail(logPath)
	for i := len(lines) - 1; i >= 0; i-- {
		l := lines[i]
		if strings.HasPrefix(l, "Error: ") || strings.HasPrefix(l, "panic: ") || strings.HasPrefix(l, "fatal error: ") {
			return cutLine(strings.TrimPrefix(l, "Error: "))
		}
		if strings.HasPrefix(l, "time=") && strings.Contains(l, " level=ERROR ") {
			say := map[string]string{}
			for _, m := range slogValueRe.FindAllStringSubmatch(l, -1) {
				if v, err := strconv.Unquote(m[2]); err == nil {
					m[2] = v
				}
				say[m[1]] = m[2]
			}
			return cutLine(strings.Trim(say["msg"]+": "+say["error"], ": "))
		}
		if strings.HasPrefix(l, "time=") || strings.HasPrefix(l, "[GIN]") {
			break // it was at its work then
		}
	}
	if end == nil {
		return ""
	}
	switch sig, ok := strings.CutPrefix(end.String(), "signal: "); {
	case !ok:
		return ""
	case strings.HasPrefix(sig, "killed"), strings.HasPrefix(sig, "terminated"), strings.HasPrefix(sig, "interrupt"), strings.HasPrefix(sig, "hangup"):
		return "something else on this computer ended it"
	default:
		return "it crashed (" + sig + ")"
	}
}

var slogValueRe = regexp.MustCompile(`\b(msg|error)=("(?:[^"\\]|\\.)*"|\S+)`)

// follow waits for the server's end and records it.
func (b *builtinOllama) follow(p *ownServer) {
	_ = p.cmd.Wait()
	killGroup(p.cmd) // one that was killed leaves the programs its models ran in, with all their memory
	p.log.Close()
	b.mu.Lock()
	p.watch.stop() // so it can't later stop a group whose number was given to another
	byItself := p.up && !p.asked
	if b.proc == p {
		b.proc = nil
	}
	why := "Ollama stopped by itself"
	if byItself {
		if r := ollamaEndWords(b.logPath(), p.cmd.ProcessState); r != "" {
			why = "Ollama stopped: " + r
		}
	}
	var next time.Time
	if byItself && !b.quitting {
		b.misses = 1 // it's known to be gone: the next look may start it
		b.doubt = true
		b.endedLocked(why)
		next = b.next
	}
	b.mu.Unlock()
	close(p.exited)
	if byItself {
		log.Printf("ollama: %s was up for %s, then: %s", p.rt.words(), time.Since(p.started).Round(time.Second), why)
		if !next.IsZero() {
			time.AfterFunc(time.Until(next)+50*time.Millisecond, b.mon.Kick)
		}
	}
	b.mon.Kick()
}

// stopServer stops a server Chimera started, and waits until it's gone: Ollama lets its models go and
// ends within a moment of being asked.
func (b *builtinOllama) stopServer(p *ownServer, why string) {
	b.mu.Lock()
	first, up := !p.asked, p.up
	p.asked = true
	b.mu.Unlock()
	if first && up {
		b.olderToo(true)
	}
	if first {
		log.Printf("ollama: stopping %s: %s", p.rt.words(), why)
		if !endTree(p.cmd) {
			_ = interruptGroup(p.cmd)
		}
	}
	select {
	case <-p.exited:
		return
	case <-time.After(ownStopWait):
		killGroup(p.cmd)
	}
	select {
	case <-p.exited:
	case <-time.After(ownStopWait): // it's held by a drive that's gone, say, and goes once the system lets it
		log.Printf("ollama: %s was ended and isn't gone yet", p.rt.words())
	}
}

// endTree stops a server and the programs its models run in, on Windows: ending the server alone, which
// is all interruptGroup can do there, leaves those with the graphics card's memory. Elsewhere it does
// nothing (false): the server is asked to stop, and lets its models go itself.
func endTree(cmd *exec.Cmd) bool {
	if runtime.GOOS != "windows" || cmd.Process == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), ownStopWait)
	defer cancel()
	k := exec.CommandContext(ctx, windowsTool("taskkill"), "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
	hideWindow(k)
	return k.Run() == nil
}

// windowsTool is one of Windows' own programs, by its full path.
func windowsTool(name string) string {
	return filepath.Join(os.Getenv("SystemRoot"), "System32", name+".exe")
}

// stop stops what Chimera started, for good: it's quitting.
func (b *builtinOllama) stop() {
	b.mu.Lock()
	b.quitting = true
	t := b.turn
	b.mu.Unlock()
	if t != nil {
		t.cancel()
		select {
		case <-t.done:
		case <-time.After(ownStopWait): // it's held up by something nobody can call off: it goes with Chimera
		}
	}
	b.mu.Lock()
	p := b.proc
	b.mu.Unlock()
	if p != nil {
		b.stopServer(p, "Chimera is quitting")
	}
}

// answers says whether an Ollama answers at the address in use.
func (b *builtinOllama) answers(ctx context.Context, wait time.Duration) bool {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	_, err := b.mon.Client().Version(ctx)
	return err == nil
}

// waitAnswer waits until p's server answers: false when it ended, or took too long.
func (b *builtinOllama) waitAnswer(ctx context.Context, p *ownServer, wait time.Duration) bool {
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		if b.answers(ctx, 2*time.Second) {
			select {
			case <-p.exited: // it was another one that answered
				return false
			default:
				return true
			}
		}
		pause := 100 * time.Millisecond
		if time.Since(p.started) > 5*time.Second {
			pause = 500 * time.Millisecond
		}
		select {
		case <-p.exited:
			return false
		case <-ctx.Done():
		case <-time.After(pause):
		}
	}
	return false
}

func portOpen(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// ---------- for whoever needs Ollama ----------

// errOllamaOff says that none answers and that Chimera isn't to start one (its texts are the
// callers' own).
var errOllamaOff = errors.New("Ollama isn't running")

// stillGetting says that Ollama is being downloaded, and how far that is.
type stillGetting struct{ g *ollamaGetting }

func (e stillGetting) Error() string { return e.g.words() + ". Try again when it's done" }

// want waits until Chimera has an Ollama up, for something that needs one now. A download isn't
// waited for: the error says how far it is.
func (b *builtinOllama) want(ctx context.Context, byHand bool) error {
	switch b.look() {
	case ollamaNone:
		return errOllamaOff
	case ollamaFetch:
		size := decimalBytes(b.pins.Releases[b.system].Size)
		switch {
		case byHand:
		case b.declined():
			return fmt.Errorf("Ollama isn't on this computer yet, and its download was stopped. Get it from Network (%s)", size)
		case b.leftToThem():
			return fmt.Errorf("The Ollama that Chimera uses on this computer doesn't answer. Start it, or get Chimera's own from Network (%s)", size)
		}
	}
	t := b.begin(byHand)
	for {
		select {
		case <-t.done:
			if t.err != nil && b.mon.Running() { // another came meanwhile
				return nil
			}
			return t.err
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(150 * time.Millisecond):
			if g := b.gettingNow(); g != nil && g.What == "download" {
				return stillGetting{g}
			}
		}
	}
}

func (b *builtinOllama) declinedFile() string { return filepath.Join(b.root, "download-stopped") }

// declined says whether the person stopped the download: then it isn't started again by itself.
func (b *builtinOllama) declined() bool { return fileExists(b.declinedFile()) }

func (b *builtinOllama) theirsFile() string { return filepath.Join(b.root, "another-answers") }

// theirsAnswers notes, once one has answered for a while, that this computer has an Ollama Chimera can't see installed
// (in Docker, say): when that one is away for a moment, none is downloaded in its place.
func (b *builtinOllama) theirsAnswers(now bool) {
	b.mu.Lock()
	since := b.theirsSince
	switch {
	case !now:
		b.theirsSince = time.Time{}
	case since.IsZero():
		b.theirsSince = time.Now()
	case time.Since(since) > ownTheirsFor:
		b.theirsSince = time.Now().Add(1000 * time.Hour) // once is enough
	}
	b.mu.Unlock()
	if !now || since.IsZero() || time.Since(since) <= ownTheirsFor {
		return
	}
	if _, ok := b.pins.Releases[b.system]; !ok || !usualOllama(b.mon.Client().Base) || fileExists(b.theirsFile()) || b.anyInstalled() {
		return
	}
	if os.MkdirAll(b.root, 0o755) == nil {
		_ = os.WriteFile(b.theirsFile(), []byte("Another Ollama than Chimera's own has answered on this computer: Chimera's own isn't downloaded by itself.\n"), 0o644)
	}
}

// leftToThem says whether Chimera's own is downloaded only when somebody asks for it.
func (b *builtinOllama) leftToThem() bool { return b.declined() || fileExists(b.theirsFile()) }

// stopGetting stops the download, until the person asks for it again. What it has so far is kept.
func (b *builtinOllama) stopGetting() bool {
	b.mu.Lock()
	t := b.turn
	going := t != nil && b.getting == "download"
	soon := t == nil && b.plan == ollamaFetch // the page shows it already (describe)
	b.mu.Unlock()
	if !going && (!soon || b.leftToThem()) {
		return false
	}
	_ = os.MkdirAll(b.root, 0o755)
	_ = os.WriteFile(b.declinedFile(), []byte("Ollama's download was stopped in Chimera: it isn't started again by itself.\n"), 0o644)
	if going {
		t.cancel()
		<-t.done
	}
	log.Printf("ollama: its download was stopped")
	return true
}

func (b *builtinOllama) gettingNow() *ollamaGetting {
	b.mu.Lock()
	what := b.getting
	b.mu.Unlock()
	if what == "" {
		return nil
	}
	done, total, rate := b.prog.get()
	return &ollamaGetting{What: what, Done: done, Total: total, Rate: rate}
}

// runs says whether the Ollama that answers is one Chimera started.
func (b *builtinOllama) runs() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.proc != nil && b.proc.up
}

// describe adds to the state what Chimera is doing about Ollama itself.
func (b *builtinOllama) describe(st *OllamaState) {
	g := b.gettingNow()
	if st.Status == "missing" && strings.HasPrefix(b.system, "darwin") && !macOSAtLeast(14) { // the one on ollama.com doesn't open there either
		st.Error = fmt.Sprintf("Ollama needs macOS 14 or newer, and this Mac has macOS %d", macOSMajor)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if st.Status == "running" {
		if st.Ours = b.proc != nil && b.proc.up; st.Ours {
			st.Away = b.away
		}
		return
	}
	switch {
	case g != nil:
		st.Status, st.Getting, st.CanStart = "installing", g, true
	case b.turn != nil:
		st.Status, st.CanStart = "starting", true
	case st.Status == "checking":
	case b.plan == ollamaRun:
		st.Status, st.Installed, st.CanStart, st.Error = "stopped", true, true, b.why
		if !b.left && (b.why == "" || time.Until(b.next) <= ownWaits[0]) { // it's started in a moment
			st.Status, st.Error = "starting", ""
		}
	case b.plan == ollamaFetch:
		size := b.pins.Releases[b.system].Size
		st.Status, st.GetBytes, st.Error = "missing", size, b.why
		if b.why == "" && !b.leftToThem() {
			st.Status, st.Getting = "installing", &ollamaGetting{What: "download", Total: size}
		}
	}
}

// ollamaRoutes are the page's: start one (or have it downloaded), and stop the download.
func (a *App) ollamaRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/ollama/start", func(w http.ResponseWriter, r *http.Request) {
		err := a.ollama.Start(30*time.Second, true)
		if errors.As(err, new(stillGetting)) { // its download has begun: the page follows it
			writeJSON(w, 200, map[string]bool{"ok": true, "getting": true})
			return
		}
		if err != nil {
			writeErr(w, 409, sentence(err.Error()))
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/ollama/stop-download", func(w http.ResponseWriter, r *http.Request) {
		if !a.ollama.builtin.stopGetting() {
			writeErr(w, 409, "Ollama isn't being downloaded now.")
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
}

// ---------- what it's started with ----------

// env is the server's environment: a plain one (engineEnv), with what the person set for Ollama and
// for their graphics card, the address it's reached at, and what Ollama's own app would tell it.
func (b *builtinOllama) env() []string {
	env := engineEnv()
	own := map[string]bool{}
	theirs := theirPlaces(b.app) > 0
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if passesToOllama(strings.ToUpper(k)) && (strings.ToUpper(k) != placesVar || theirs) {
			env = append(env, kv)
			own[strings.ToUpper(k)] = true
		}
	}
	if n := b.placesWanted(); n > 1 && !theirs {
		env = append(env, placesVar+"="+strconv.Itoa(n))
	}
	app := readOllamaAppSettings()
	store := ownStore(app)
	chosenStore.Store(store)
	b.mu.Lock()
	b.away = ""
	if store != "" {
		env = append(env, "OLLAMA_MODELS="+store)
	} else if b.away = app.Models; b.away != "" {
		log.Printf("ollama: the folder of models set in Ollama's own app isn't there (%s), so it starts with the usual one", b.away)
	}
	b.mu.Unlock()
	if !own["OLLAMA_CONTEXT_LENGTH"] {
		if n := b.windowFor(b.contextLength(app), placesOf(env)); n > 0 {
			env = append(env, "OLLAMA_CONTEXT_LENGTH="+strconv.Itoa(n))
		}
	}
	if !own["OLLAMA_NOPRUNE"] {
		// macOS holds whoever looks into a folder on an external drive until its question is answered, and a network
		// drive that's gone never answers: the server is started all the same, and what it waits for is said.
		dir := b.storeInUse()
		why, known := inTime(ownStoreWait, func() string { return lookAtStore(dir, time.Now()) })
		if !known {
			why = "it can't be looked into now"
		}
		if why != "" {
			log.Printf("ollama: its folder of models isn't tidied at this start: %s", why)
			env = append(env, "OLLAMA_NOPRUNE=1")
		}
	}
	return append(env, "OLLAMA_HOST=127.0.0.1:"+ollamaPort()) // this computer only
}

// passesToOllama says whether a variable of Chimera's own environment goes to its Ollama: what's
// Ollama's (but not its address), a proxy's, a graphics card's, and what programs on Windows need.
func passesToOllama(k string) bool {
	switch k {
	case "OLLAMA_HOST":
		return false
	case "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "SSL_CERT_FILE", "SSL_CERT_DIR", "LD_LIBRARY_PATH",
		"TEMP", "TMP", "HOMEDRIVE", "HOMEPATH", "SYSTEMDRIVE", "PROGRAMDATA", "PROGRAMFILES", "PROGRAMFILES(X86)", "COMMONPROGRAMFILES",
		"PUBLIC", "PATHEXT", "OS", "NUMBER_OF_PROCESSORS", "PROCESSOR_ARCHITECTURE", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_DIRS":
		return true
	}
	for _, p := range []string{"OLLAMA_", "CUDA_", "NVIDIA_", "HIP_", "ROCR_", "ROCM_", "HSA_", "GGML_", "VK_", "MLX_", "GPU_"} {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	return false
}

// contextLength is the window a model gets from a request that names none (Chimera's chats name
// theirs): what the person set in Ollama's own app, else 32K. Left to Ollama itself that's 256K on a
// computer with 48 GB for models. On a graphics card with less than 24 GB, Ollama's own choice (4K)
// stands (0): 32K more often than not would push part of the model out of the card.
func (b *builtinOllama) contextLength(app ollamaAppSettings) int {
	if app.ContextLength > 0 {
		return app.ContextLength
	}
	if !strings.HasPrefix(b.system, "darwin") {
		best := 0.0
		b.waitSysInfo()
		for _, g := range b.app.sysInfo().GPUs {
			best = max(best, g.VRAMGB)
		}
		if best < 23 {
			return 0
		}
	}
	return 32768
}

// waitSysInfo waits for what this computer has, which is still being found out right after Chimera's start.
func (b *builtinOllama) waitSysInfo() {
	for i := 0; i < 20 && b.app.sysInfo().OS == ""; i++ {
		time.Sleep(250 * time.Millisecond)
	}
}

// placesWanted is how many answers at once it's started to give: Steps at once, or as many as this computer's memory holds.
func (b *builtinOllama) placesWanted() int {
	steps := b.app.config().MaxSlots
	if steps < 2 {
		return 1
	}
	b.waitSysInfo()
	if n, _ := b.mon.places.wantOf(true); n > 0 {
		return n
	}
	return steps
}

// windowFor is that window where several answers are given at once: Ollama makes one for each of them, so it's a shorter one
// when they'd take too much of the memory with any model here, down to what a look at a picture needs.
func (b *builtinOllama) windowFor(window, places int) int {
	usable, _ := usableMemory(b.app.sysInfo())
	tooLong := func(m ModelInfo) bool {
		w := window
		if m.Context > 0 {
			w = min(w, m.Context)
		}
		return m.CanChat() && m.Remote == "" && placesRoom(m, usable, w) < places
	}
	for places > 1 && window > lookWindow && slices.ContainsFunc(b.mon.lastModels(), tooLong) {
		window = max(window/2, lookWindow)
	}
	return window
}

// chosenStore is the folder of models the person chose, as Chimera's own Ollama was last started
// with it ("": the usual one).
var chosenStore atomic.Value

// storeInUse is the folder of models an Ollama of Chimera's uses.
func (b *builtinOllama) storeInUse() string {
	if s, ok := chosenStore.Load().(string); ok && s != "" {
		return s
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".ollama", "models")
}

// ollamaAppSettings are the settings of Ollama's own app that its server is told of.
type ollamaAppSettings struct {
	Models        string `json:"models"`
	ContextLength int    `json:"context_length"`
}

// readOllamaAppSettings reads them, on a Mac: Chimera's own Ollama is to do as the app's would. None
// where there's no such app, or its file can't be read.
func readOllamaAppSettings() (s ollamaAppSettings) {
	if runtime.GOOS != "darwin" {
		return s
	}
	db := filepath.Join(ollamaAppFolder(), "db.sqlite")
	if !fileExists(db) {
		return s
	}
	// Without the two files its app leaves beside it (when it was closed properly, or put back from a backup) it can only
	// be read as one that nobody changes.
	for _, at := range []string{db, "file:" + (&url.URL{Path: db}).EscapedPath() + "?immutable=1"} {
		var rows []ollamaAppSettings
		out := runOut(3*time.Second, "/usr/bin/sqlite3", "-readonly", "-json", at, "SELECT models, context_length FROM settings LIMIT 1")
		if json.Unmarshal([]byte(out), &rows) == nil && len(rows) == 1 {
			return rows[0]
		}
	}
	return s
}

// ollamaAppFolder is where Ollama's own app keeps its settings, and the number of the server it last
// started.
func ollamaAppFolder() string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(homeDir(), "Library", "Application Support", "Ollama")
	case "windows":
		return filepath.Join(os.Getenv("LOCALAPPDATA"), "Ollama")
	}
	return ""
}

// appAtTheDoor says whether Ollama's own app wants the port that Chimera's own has had since then.
// The app writes down the number of each server it starts, and starts one every second while the
// port is taken; or once, when it's set to be reachable from the network, since its address is then
// another than Chimera's.
//
// On Linux the system's own service, refused its port, is started again every 3 seconds: "activating" meanwhile. So is
// Homebrew's on a Mac.
func (b *builtinOllama) appAtTheDoor(since time.Time) bool {
	b.mu.Lock()
	ignore := b.ignore
	b.mu.Unlock()
	if time.Now().Before(ignore) {
		return false
	}
	if at, _ := b.service(); at == "activating" {
		return true
	}
	dir := ollamaAppFolder()
	if dir == "" {
		return false
	}
	file := filepath.Join(dir, "ollama.pid")
	st, err := os.Stat(file)
	if err != nil || !st.ModTime().After(since) {
		return false
	}
	if time.Since(st.ModTime()) < ownDoorFresh {
		return true
	}
	text, err := os.ReadFile(file)
	if err != nil || runtime.GOOS == "windows" {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(text)))
	return err == nil && pid > 1 && strings.HasSuffix(runOut(2*time.Second, "/bin/ps", "-o", "comm=", "-p", strconv.Itoa(pid)), "/ollama")
}

// ollamaUnit asks Linux what the service that Ollama's installer makes is at (active, inactive, activating…), and
// whether it starts with the computer; or a Mac the same of Homebrew's. "" where there's no such service: nothing is
// started to ask then (tests stand in their own answer).
var ollamaUnit = func() (at string, starts bool) {
	if ollamaPort() != "11434" {
		return "", false
	}
	if runtime.GOOS == "darwin" && fileExists(filepath.Join(homeDir(), "Library", "LaunchAgents", brewOllama+".plist")) {
		return brewServiceAt(runOut(2*time.Second, "/bin/launchctl", "list", brewOllama)), false
	}
	if runtime.GOOS != "linux" || !slices.ContainsFunc(ollamaUnitFiles, fileExists) {
		return "", false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, "systemctl", "is-active", "ollama").Output()
	wanted, _ := filepath.Glob("/etc/systemd/system/*.wants/ollama.service")
	return strings.TrimSpace(string(out)), len(wanted) > 0
}

// brewOllama is the service that "brew services start ollama" makes on a Mac, which starts with the computer too. Refused
// its port, it's started again every 10 seconds.
const brewOllama = "homebrew.mxcl.ollama"

// brewServiceAt reads what launchctl lists of it, in the words for Linux's: it has a number while it runs.
func brewServiceAt(list string) string {
	switch {
	case !strings.Contains(list, `"Label" = "`+brewOllama+`";`):
		return "" // stopped, it isn't there at all
	case strings.Contains(list, `"PID" = `):
		return "active"
	}
	return "activating"
}

var ollamaUnitFiles = []string{"/etc/systemd/system/ollama.service", "/usr/lib/systemd/system/ollama.service", "/lib/systemd/system/ollama.service"}

// ollamaAppRuns says whether Ollama's own app is running, or the service that its installer makes on Linux, or Homebrew
// on a Mac, also while that's still starting (tests stand in their own answer). It never comes to a test's port.
var ollamaAppRuns = func() bool {
	if ollamaPort() != "11434" {
		return false
	}
	switch runtime.GOOS {
	case "darwin":
		at, _ := ollamaUnit()
		return at != "" || runOut(2*time.Second, "/usr/bin/pgrep", "-f", "/Ollama.app/Contents/MacOS/Ollama") != ""
	case "linux":
		at, _ := ollamaUnit()
		return slices.Contains([]string{"active", "activating", "reloading", "refreshing", "deactivating"}, at) // the last: it may be started again
	case "windows":
		return strings.Contains(strings.ToLower(runOut(5*time.Second, windowsTool("tasklist"), "/FI", "IMAGENAME eq ollama app.exe", "/NH")), "ollama app.exe")
	}
	return false
}

// ---------- its log ----------

func (b *builtinOllama) logPath() string { return filepath.Join(b.root, "ollama.log") }

// trimLog cuts the server's log to its last part once it's long: Ollama writes a line for every
// request, and Chimera asks it every few seconds how it is. The server writes at the file's end
// wherever that is, so it can go on writing meanwhile.
func (b *builtinOllama) trimLog(p *ownServer) {
	if time.Since(p.lookAt) < time.Minute {
		return
	}
	p.lookAt = time.Now()
	st, err := p.log.Stat()
	if err != nil || st.Size() <= ownLogMax {
		return
	}
	tail := make([]byte, ownLogKeep)
	r, err := os.Open(b.logPath())
	if err != nil {
		return
	}
	n, err := r.ReadAt(tail, st.Size()-ownLogKeep)
	r.Close()
	if err != nil && err != io.EOF {
		return
	}
	if os.WriteFile(b.logPath()+".1", tail[:n], 0o644) == nil {
		_ = os.Truncate(b.logPath(), 0) // (not through p.log: Windows lets one that only appends cut nothing)
	}
}

// ---------- whether anything uses Ollama ----------

// ollamaUse counts the requests this Chimera has with Ollama that do something: replies, pictures
// looked at, numbers for documents, downloads. Asking what's there or how it is doesn't count.
var ollamaUse struct {
	gate sync.RWMutex // held while one that nothing uses is stopped: what would use it waits for that
	now  atomic.Int64
	last atomic.Int64 // when one last began or ended, in Unix nanoseconds
	word atomic.Int64 // when something last came back for one
}

// ollamaWanted says that something is about to use Ollama, which isn't idle from here on.
func ollamaWanted() {
	ollamaUse.gate.RLock()
	defer ollamaUse.gate.RUnlock()
	ollamaUse.last.Store(time.Now().UnixNano())
}

// ollamaIdleFor is how long nothing here has used Ollama: 0 while something does.
func ollamaIdleFor() time.Duration {
	if ollamaUse.now.Load() > 0 {
		return 0
	}
	last := ollamaUse.last.Load()
	if last == 0 {
		return 24 * time.Hour
	}
	return time.Since(time.Unix(0, last))
}

// ollamaSilentFor is how long nothing has come back for what uses it.
func ollamaSilentFor() time.Duration {
	return time.Since(time.Unix(0, max(ollamaUse.last.Load(), ollamaUse.word.Load())))
}

// countedTransport passes requests on, and counts those that use Ollama until their answer is read.
type countedTransport struct{ rt http.RoundTripper }

func (t countedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	switch req.URL.Path {
	case "/api/version", "/api/tags", "/api/ps", "/api/show":
		return t.rt.RoundTrip(req)
	}
	ollamaUse.gate.RLock()
	ollamaUse.last.Store(time.Now().UnixNano())
	ollamaUse.now.Add(1)
	ollamaUse.gate.RUnlock()
	var once sync.Once
	over := func() {
		once.Do(func() {
			ollamaUse.last.Store(time.Now().UnixNano())
			ollamaUse.now.Add(-1)
		})
	}
	res, err := t.rt.RoundTrip(req)
	if err != nil {
		over()
		return nil, err
	}
	res.Body = countedBody{res.Body, over}
	return res, nil
}

type countedBody struct {
	io.ReadCloser
	over func()
}

func (c countedBody) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	if n > 0 {
		ollamaUse.word.Store(time.Now().UnixNano())
	}
	if err != nil {
		c.over()
	}
	return n, err
}

func (c countedBody) Close() error {
	c.over()
	return c.ReadCloser.Close()
}
