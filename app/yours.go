package main

import (
	"context"
	"log"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A person's own programs go first on their computer (the user's wish, Dec 27 2026: "try to throttle or wait if a computers GPU
// starts to spike mid run", "some sort of monitor control to not overload computers since people and i myself will sometimes be
// using computers in middle of runs"). While a computer lends, two things happen when another program there wants its graphics
// chip:
//
//   - What the network has running there gives way. A model that writes takes all of the chip, so what another program gets
//     beside it says little of what it would like. So once one takes a noticeable share, Chimera has the model stand still for a
//     moment and sees what the others take when they may. Is it much, the model waits until they're done; is it some, they take
//     turns; is it nothing, the model goes on, and isn't stopped for that again so soon (yoursWatch).
//   - Nothing new begins there. Its lending stays switched on, as its person has it, but a step goes to another computer
//     meanwhile, or waits for this one (heartbeatReq.LendsSoon).
//
// A model stands still by stopping its program (SIGSTOP) and goes on where it was (SIGCONT): it keeps its place and its memory,
// and whoever asked reads why no words come. What can't be stopped (somebody else's Ollama on Linux, any program on Windows)
// writes to its end, and then, before the next step is asked for, comes the look that it couldn't stand still for (look). Heads
// aren't stopped: many work through a server of their own (ComfyUI), whose work looks like another program's. Nor is a model that
// a chat here uses at the same time: its person is waiting for it.
//
// Each step has a look-out of its own, and many are over in seconds. So what one has found out the next goes on from (yoursKnows),
// until nothing has run here for a while (heard).

const (
	yoursNotices = 12 // the others' share of the chip beside a model at work, in percent: more than a desktop being drawn
	yoursSome    = 35 // what they take while the model stands still: from here on they take turns
	yoursMuch    = 55 // and from here on they have it alone

	yoursLook     = time.Second             // how long a look takes
	yoursListen   = 1500 * time.Millisecond // and one with the model standing still
	yoursTurn     = time.Second
	yoursCalm     = 4                // that many looks in a row with next to nothing, and they're done
	yoursRest     = 20 * time.Second // after a look that found nothing, none for this long; twice as long each time,
	yoursRestMost = 2 * time.Minute  // up to this
	yoursAgain    = 5 * time.Second  // it couldn't be stopped, since a chat here uses it, say: asked again after this
	yoursBlind    = time.Minute      // where nobody can say who uses the chip while a model does: one such look every so often
	yoursDeaf     = 10 * time.Minute // and where nobody can say it even then (a card that Chimera can't read)
	yoursBreath   = 30 * time.Second // waiting, the model goes on for a moment every so often: some programs never end
	yoursBreathes = 3 * time.Second
)

// yoursMovesOn: a step that has waited this long goes to another computer, if one is free for it (hub.go; a variable, for tests).
var yoursMovesOn = 2 * time.Minute

// What the network's work here does meanwhile.
const (
	yoursTurns = "turns"
	yoursWaits = "waits"
)

// yoursWatch looks out for the person's programs while a model here works for the network.
type yoursWatch struct {
	// see takes a look for so long and says how much of the chip programs other than Chimera's used, -1 when it can't be said.
	// still: the model stands still, so whatever is used is theirs.
	see  func(ctx context.Context, d time.Duration, still bool) int
	hold func(still bool) bool // has the model stand still, or go on; false: it can't be stopped
	tell func(how string)      // what it does now: "" when it works
	now  func() time.Time
	keep func(yoursKnows) // what it knows now, for the next one
}

// yoursKnows is what a look-out has found out about the person's programs.
type yoursKnows struct {
	ask  time.Time     // where nobody can say who uses the chip: the next look with the model standing still comes then
	next time.Time     // and where they can: none before this, since the last one found nothing
	rest time.Duration // how long that was
}

// looked is what's known after a look at what they take with no model in their way: n, and whether they went on wanting it.
func (k yoursKnows) looked(n int, went bool, now time.Time) yoursKnows {
	if k.ask = now.Add(yoursBlind); n < 0 {
		k.ask = now.Add(yoursDeaf)
	}
	if k.rest = min(max(2*k.rest, yoursRest), yoursRestMost); went {
		k.rest = 0
	}
	k.next = now.Add(k.rest)
	return k
}

// run goes on until ctx ends, from what the last one knew, and leaves the model at work.
func (w yoursWatch) run(ctx context.Context, k yoursKnows) {
	defer w.hold(false)
	noticed := 0
	for {
		n := w.see(ctx, yoursLook, false)
		if ctx.Err() != nil {
			return
		}
		switch {
		case n < 0 && !w.now().Before(k.ask): // nobody can say: ask with it standing still
		case n >= yoursNotices && w.now().After(k.next):
			if noticed++; noticed < 2 { // one look may catch a window that opens
				continue
			}
		default:
			noticed = 0
			continue
		}
		noticed = 0
		if !w.hold(true) {
			k.ask, k.next = w.now().Add(yoursBlind), w.now().Add(yoursAgain)
			w.keep(k)
			continue
		}
		went := false
		if n = w.see(ctx, yoursListen, true); n < yoursSome {
			w.hold(false)
		} else { // over as soon as they had room (false), it isn't looked at again so soon either
			went = w.give(ctx, n)
		}
		if ctx.Err() != nil { // the step ended meanwhile: such a look says nothing
			return
		}
		k = k.looked(n, went, w.now())
		w.keep(k)
	}
}

// give lets them have the chip until they're done with it, and says whether they went on wanting it: n is what they took at the
// last look. It tells of it from the second look on: a desktop catches up for a moment when it has room again, and then it's over.
func (w yoursWatch) give(ctx context.Context, n int) (went bool) {
	defer func() { w.hold(false); w.tell("") }()
	calm, some, breath := 0, 0, w.now()
	for ctx.Err() == nil && calm < yoursCalm {
		ours, how := yoursTurn, ""
		switch {
		case n >= yoursMuch:
			some, how = 3, yoursWaits
			if ours = yoursBreathes; w.now().Sub(breath) < yoursBreath {
				ours = 0
			}
		case n >= yoursSome: // a look or two of it, on the way from much to nothing or back, say nothing new
			if some--; some <= 0 {
				how = yoursTurns
			}
		}
		if went && how != "" {
			w.tell(how)
		}
		if ours > 0 {
			w.hold(false)
			w.see(ctx, ours, false)
			breath = w.now()
		}
		if !w.hold(true) { // a chat here has begun, say, and its person waits for that
			return true
		}
		if n = w.see(ctx, yoursTurn, true); n < yoursSome {
			calm++
		} else {
			calm, went = 0, true
		}
	}
	return went
}

// yoursFirst is this computer's side of it.
type yoursFirst struct {
	app *App

	mu    sync.Mutex
	works map[*runningStep]func(how, words string) // the steps on a model here, and how each tells whoever asked
	end   context.CancelFunc                       // ends the look-out for them
	how   string                                   // what they do now: "", yoursTurns or yoursWaits
	alone bool                                     // with nothing of the network's here: the person's programs have the chip
	knows yoursKnows                               // what the last look-out knew, or a look between two steps
	cant  bool                                     // it wanted a look with the model standing still, and that can't be stopped (look)
	saw   time.Time                                // when a look between two steps found them at it
	still []int                                    // the programs that stand still now
	guard *stillGuard                              // has them go on should Chimera end meanwhile
	users loadMeter                                // asks a PC's card who uses it, one look at a time (asks)
	asks  sync.Mutex
	since time.Time
	held  time.Duration // how long it has stood still so far, in all
}

func (y *yoursFirst) on() bool { return !y.app.config().YoursLast }

// begin looks out for a step's sake while a model here works on it: say is how it tells whoever asked. What it returns ends
// that, and says for how long the model stood still meanwhile.
func (y *yoursFirst) begin(rs *runningStep, say func(how, words string)) (done func() time.Duration) {
	if y == nil {
		return func() time.Duration { return 0 }
	}
	y.mu.Lock()
	defer y.mu.Unlock()
	before := y.heldLocked()
	if y.works == nil {
		y.works = map[*runningStep]func(how, words string){}
	}
	y.works[rs] = say
	if y.end == nil && y.on() {
		ctx, cancel := context.WithCancel(context.Background())
		y.end = cancel
		if y.knows.ask.IsZero() {
			y.knows.ask = time.Now().Add(yoursBlind)
		}
		go yoursWatch{see: y.see, hold: y.hold, tell: y.tell, now: time.Now, keep: y.keep}.run(ctx, y.knows)
	}
	return func() time.Duration {
		y.mu.Lock()
		delete(y.works, rs)
		y.alone = y.alone || y.how == yoursWaits // nothing new either, until they're done (heard)
		end := y.end
		if len(y.works) > 0 {
			end = nil
		} else {
			y.end = nil
		}
		took := y.heldLocked() - before
		y.mu.Unlock()
		if end != nil {
			end()
			y.hold(false) // now, not when the look-out has noticed
			y.mu.Lock()
			guard := y.guard
			y.guard = nil
			y.mu.Unlock()
			guard.stop()
		}
		return took
	}
}

func (y *yoursFirst) heldLocked() time.Duration {
	if y.still != nil {
		return y.held + time.Since(y.since)
	}
	return y.held
}

func (y *yoursFirst) keep(k yoursKnows) {
	y.mu.Lock()
	y.knows = k
	y.mu.Unlock()
}

// look is for a model that can't stand still. What its person's programs want shows between two steps all the same: so before the
// next one is asked for (lendLoop), it's looked at then, with nothing of the network's at work here (running, the Heads' steps
// among them). It says whether it was. Where several steps run at once there's hardly ever such a moment.
func (y *yoursFirst) look(running int) bool {
	if y == nil || running > 0 {
		return false
	}
	y.mu.Lock()
	wanted := y.cant && y.on()
	y.mu.Unlock()
	if !wanted || y.app.gens != nil && y.app.gens.anyLocal() { // a chat here has the chip
		return false
	}
	n := y.see(context.Background(), yoursListen, true) // for a second a card still shows the last step
	y.mu.Lock()
	defer y.mu.Unlock()
	now := time.Now()
	if y.alone = n >= yoursMuch; y.alone { // until they're done (heard)
		y.saw = now
	}
	y.cant, y.knows = false, y.knows.looked(n, y.alone, now)
	return true
}

// hold has the models at work here stand still, or go on.
func (y *yoursFirst) hold(still bool) bool {
	y.mu.Lock()
	programs, already := y.still, y.still != nil
	y.mu.Unlock()
	if still && y.app.gens != nil && y.app.gens.anyLocal() { // a chat here is being answered: its person waits for that
		still = false
	}
	if still && !already {
		programs = y.app.node.modelPrograms()
	}
	wanted := still
	still = still && len(programs) > 0
	y.mu.Lock()
	defer y.mu.Unlock()
	defer func() {
		if wanted && len(y.works) > 0 {
			y.cant = y.still == nil
		}
	}()
	if y.still != nil && (!still || len(y.works) == 0) {
		goOn(y.still)
		y.held += time.Since(y.since)
		y.still = nil
	}
	if !still || len(y.works) == 0 {
		return false
	}
	if y.still == nil {
		if !y.guard.covers(programs) {
			y.guard.stop()
			if y.guard = guardStill(programs); y.guard == nil {
				return false
			}
		}
		if y.still = standStill(programs); y.still == nil {
			return false
		}
		y.since = time.Now()
	}
	return true
}

// tell keeps what the network's work here does, and says so to whoever asked for it.
func (y *yoursFirst) tell(how string) {
	y.mu.Lock()
	changed := y.how != how
	y.how = how
	says := make([]func(how, words string), 0, len(y.works))
	for _, say := range y.works {
		says = append(says, say)
	}
	y.mu.Unlock()
	if !changed {
		return
	}
	name := y.app.config().DeviceName
	words := map[string]string{
		"":         "Goes on",
		yoursTurns: "Takes turns with other programs on " + name,
		yoursWaits: "Waits: other programs on " + name + " need its graphics chip",
	}[how]
	log.Printf("The network's work here: %s", words)
	for _, say := range says {
		say(how, words)
	}
	y.app.node.interruptPoll() // the hub hears it at once, and nothing new is asked for
	y.app.notify()
}

// heard follows this computer's load while nothing of the network's runs here: whatever its chip does then is its person's.
func (y *yoursFirst) heard(l *Load) {
	if y == nil || l == nil || l.Timing {
		return
	}
	n := l.Others
	if runtime.GOOS != "darwin" || n < 0 { // only a Mac counts each program's time
		n = l.strength(l.GPU)
	}
	idle := y.app.node.idleFor() > loadSettles // its chip still shows the last step for a while
	y.mu.Lock()
	if idle && n >= 0 { // it shows by itself now, and what a look-out knew is over
		y.cant, y.knows = false, yoursKnows{ask: time.Now().Add(yoursBlind)}
	}
	was := y.alone
	switch {
	case !y.on():
		y.alone = false
	case len(y.works) > 0 || !idle:
		// what runs here has its own look-out; a pause that began before it goes on until the chip is free. Just after a look
		// between two steps, the load, an average, still has the time before it in it: a model that works mostly on the processor.
		y.alone = y.alone && (n >= yoursSome || time.Since(y.saw) < loadSmooth*loadEvery)
	case n >= yoursMuch:
		y.alone = true
	case n < yoursSome:
		y.alone = false
	}
	changed := y.alone != was
	y.mu.Unlock()
	if changed {
		y.app.node.interruptPoll()
		y.app.notify()
	}
}

// waits is why nothing new begins here now, "" when it may.
func (y *yoursFirst) waits() string {
	if y == nil {
		return ""
	}
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.on() && (y.how != "" || y.alone) {
		return "Your own programs are using this computer's graphics chip. Lending goes on by itself when they're done."
	}
	return ""
}

// see takes a look at the graphics chip for d.
func (y *yoursFirst) see(ctx context.Context, d time.Duration, still bool) int {
	wait := func() {
		select {
		case <-ctx.Done():
		case <-time.After(d):
		}
	}
	if path := os.Getenv("CHIMERA_SYSINFO"); path != "" { // a made-up computer has the load it says (load.go)
		wait()
		l, _ := (&loadMeter{}).read(SysInfo{})
		if still {
			return l.strength(l.GPU)
		}
		return l.Others
	}
	if runtime.GOOS == "darwin" {
		was, ok := macGPUTimes()
		at := time.Now()
		wait()
		now, known := macGPUTimes()
		if !ok || !known || len(now) == 0 {
			return -1
		}
		_, others := gpuShares(was, now, time.Since(at), nobodysWork(working(was, now), os.Getpid(), procs()))
		return others
	}
	wait()
	y.asks.Lock() // a step's look-out may still be at its last one when the next step's begins
	defer y.asks.Unlock()
	if still {
		g, ok := cardLoad()
		if !ok {
			return -1
		}
		n := g.GPU
		if g.nvidia { // the card's own figure still has some of the model's work in it for a moment
			if o := y.users.nvidiaOthers(n, time.Now()); o >= 0 {
				n = min(n, o)
			}
		}
		return g.strength(n)
	}
	return y.users.nvidiaOthers(1, time.Now())
}

// stoodStill is how long the models here have stood still so far, in all: a speed measured over a time in which that grew much is
// none (hardlyHeld).
func (y *yoursFirst) stoodStill() time.Duration {
	if y == nil {
		return 0
	}
	y.mu.Lock()
	defer y.mu.Unlock()
	return y.heldLocked()
}

// hardlyHeld says whether a model stood still for so little of its time that its speed counts all the same. Where a desktop is drawn
// beside it, it's asked about every two minutes (yoursRestMost): no reply there would ever tell how fast the model is.
func hardlyHeld(held, took time.Duration) bool { return held <= took/20 }

// modelPrograms is the programs of the models that work for the network here now: an engine's as its group (below zero), and
// Ollama's runners.
func (n *Node) modelPrograms() (pids []int) {
	n.mu.Lock()
	var engines, models []string
	for _, rs := range n.running {
		if rs.engine != "" {
			engines = append(engines, rs.engine)
		}
		if rs.ollama {
			models = append(models, rs.Model)
		}
	}
	n.mu.Unlock()
	for _, id := range engines {
		if pid := n.app.engines.program(id); pid > 1 {
			pids = append(pids, -pid)
		}
	}
	if len(models) > 0 {
		pids = append(pids, n.runnersOf(models)...)
	}
	return pids
}

// program is the number of an engine's server that Chimera started, 0 for any other.
func (m *EngineManager) program(id string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e := m.engines[id]; e != nil && e.cmd != nil && e.cmd.Process != nil {
		return e.cmd.Process.Pid
	}
	return 0
}

// ollamaRe finds Ollama in a command line, whatever folder it's in ("Application Support" has a space).
var ollamaRe = regexp.MustCompile(`(?i)(?:^|/)ollama(?:_[\w-]+)?(?: |$)`)

// ollamaRunner is a program with which an Ollama runs a model.
type ollamaRunner struct {
	pid     int
	command string
}

// ollamaRunners is all of them by the number of their Ollama, from programTable's lines: what an Ollama started with a model's
// file. (Its server is one's child too where its app started it, and must never stand still.)
func ollamaRunners(table string) map[int][]ollamaRunner {
	type one struct {
		ppid    int
		command string
	}
	all := map[int]one{}
	for _, line := range strings.Split(table, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		ppid, err2 := strconv.Atoi(f[1])
		if err == nil && err2 == nil {
			all[pid] = one{ppid, strings.Join(f[3:], " ")}
		}
	}
	by := map[int][]ollamaRunner{}
	for pid, p := range all {
		if pid > 1 && strings.Contains(p.command, " --model ") && ollamaRe.MatchString(all[p.ppid].command) {
			by[p.ppid] = append(by[p.ppid], ollamaRunner{pid, p.command})
		}
	}
	for _, r := range by {
		slices.SortFunc(r, func(a, b ollamaRunner) int { return a.pid - b.pid })
	}
	return by
}

// runnersOf is the programs with which the Ollama that Chimera uses here runs these models. A computer can have a second Ollama,
// and Chimera's own can run a model for another program at the same time: neither is the network's work.
func (n *Node) runnersOf(models []string) (pids []int) {
	oc := n.app.ollama.Client()
	u, err := url.Parse(oc.Base)
	if err != nil || !loopbackURL(oc.Base) {
		return nil
	}
	port, _ := strconv.Atoi(u.Port())
	for server, runners := range runnersNow() {
		if !listensOn(server, port) {
			continue
		}
		if len(runners) == 1 { // whatever its command line says
			return []int{runners[0].pid}
		}
		marks := modelMarks(oc, models)
		for _, r := range runners {
			if slices.ContainsFunc(marks, func(m string) bool { return strings.Contains(r.command, m) }) {
				pids = append(pids, r.pid)
			}
		}
	}
	return pids
}

// modelMarks is what the command line of a program that runs one of these models has in it: the digest of one of the model's
// files, or the start of the whole model's, after which Ollama names the folder where it puts a model of several files together.
func modelMarks(oc *OllamaClient, models []string) (marks []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, name := range models {
		m, _ := ollamaMadeOf(ctx, oc, name)
		for _, f := range m.Files {
			marks = append(marks, strings.TrimPrefix(f.Digest, "sha256:"))
		}
	}
	loaded, _ := oc.PS(ctx)
	for _, p := range loaded {
		if len(p.Digest) >= 12 && slices.ContainsFunc(models, func(m string) bool { return normModel(m) == normModel(p.Name) }) {
			marks = append(marks, p.Digest[:12])
		}
	}
	return slices.DeleteFunc(marks, func(m string) bool { return len(m) < 12 })
}

// idleFor is how long nothing of the network's has run here, 0 while something does.
func (n *Node) idleFor() time.Duration {
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.running) > 0 {
		return 0
	}
	return time.Since(n.ranAt)
}
