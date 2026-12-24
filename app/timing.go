package main

// What each model really does on this computer (the user's idea, Dec 23 2026: "before sharing a model on the
// network a computer has to run a set benchmark prompt and it measures the t/s and the output? then when an
// agent wants to use another computer it has the model info for that specific device").
//
// A computer that lends times each model it shares once: the same page to read, with a question about a few lines
// of it, and some words to write, for every model on every computer, so the figures compare. That's done while the
// computer has nothing else to do, one model at a time, and it gives way at once to anything that comes. A model
// that fits is lent meanwhile, by a guess as before. What came of it is kept (perf.json) and goes to the network
// with the model: how fast it writes and reads there, how long it takes to start, and whether it could read the page.
// Real work keeps the writing and starting true after that (PerfStore.Record). It's timed again when the model, its
// Ollama or the computer changes.
//
// Loading a big model can bring a small computer to its knees, and Chimera, which does it by itself, may not do that
// twice. So it's kept on the drive that a model is about to be timed (PerfStore.Begin) until that's over. One whose
// timing never ended is only tried again by hand, or once something about it has changed.
//
// What a model did here counts for more than what its size says. One that's too big for a graphics card's memory
// runs partly on the processor, and how well can't be told by its size: on FX0, with 8 GB on its card, four models
// of 19 to 36 GB wrote 17 to 31 tokens a second (Dec 22 2026), and Chimera called them all too big to lend. Such a
// one is timed before it's shared, and shared when it's quick enough (spillLeast). A Mac has one memory for both,
// so there a model that doesn't fit stays home, as before.
//
// An engine (a model outside Ollama, such as one read from the SSD as it runs) is timed the same way once its
// Shared switch is on, if it has never answered here; the ones that have are known already.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math/rand"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	// timingWindow is the window a model is timed with: the smallest a step gets (ctxBucket).
	timingWindow = 8192
	// timingWords is the most it writes, in tokens.
	timingWords = 300
	// spillLeast is how many tokens a second a model has to write to be shared when it runs partly on the processor.
	spillLeast = 5.0
	// readsTell is how many tokens an engine has to have read in one go for its speed to say something (engines.go).
	readsTell = 256
	// spillCtxMost is the longest window such a one gets: its cache takes the card's memory from its layers.
	spillCtxMost = 32768
)

var ( // tests shorten these
	timingFirst   = time.Minute      // after Chimera starts, before the first
	timingRests   = 45 * time.Second // how long the computer has had nothing to do before one starts
	timingLooks   = 30 * time.Second // how often it's looked whether it has, while a model waits to be timed
	timingWrites  = time.Minute      // a slow one has written enough after this long
	timingMost    = 6 * time.Minute  // the longest one takes, starting and reading included
	timingWatches = 200 * time.Millisecond
	timingAgain   = []time.Duration{10 * time.Minute, 24 * time.Hour} // after one that failed, once and again
	// timingPatience is how long another model somebody left in Ollama's memory keeps one from being timed while the
	// computer has nothing to do: loading a second pushes it out, and its person waits for it with their next message.
	timingPatience = 2 * time.Hour
	timingCharges  = 10 * time.Minute // how often it's looked whether a laptop is plugged in again,
	timingNaps     = 15 * time.Minute // and whether there's a model to time that nobody has told it of
)

// modelTest is what timing a model gave.
type modelTest struct {
	At time.Time `json:"at"`
	// Of is what was timed: the model's own file, on which Ollama and which computer. Any of them new: it's due again.
	Of    string  `json:"of"`
	TokS  float64 `json:"tok_s,omitempty"`  // it wrote this many tokens a second (0: too few to tell)
	ReadS float64 `json:"read_s,omitempty"` // and read this many
	LoadS float64 `json:"load_s,omitempty"` // the seconds it took to be ready (0: it was in memory)
	OnGPU int     `json:"on_gpu,omitempty"` // how much of it was in the graphics card's memory, in percent (0: not known)
	// Missed: it answered, but with hardly any of the lines it was asked for, twice in a row. Page is the question it
	// was asked with (timingPageNow).
	Missed bool   `json:"missed,omitempty"`
	Page   int    `json:"page,omitempty"`
	Said   string `json:"said,omitempty"` // how the answer began that missed them
	cut    bool   // it was stopped before it had said much,
	full   bool   // or before it was done,
	found  int    // or gave this many of the lines it was asked for (-1: there's no telling)
	// Fault is why it didn't work at all, in Ollama's words or Chimera's, and Tries how often in a row. After the
	// second it isn't shared until a try, or a chat here, works (sharedModels).
	Fault string `json:"fault,omitempty"`
	Tries int    `json:"tries,omitempty"`
}

// fits says whether it's a test of this very file, and not of one that had its name before (nil: there's none).
func (t *modelTest) fits(m ModelInfo) *modelTest {
	if t == nil || !strings.HasPrefix(t.Of, shortDigest(m)) {
		return nil
	}
	return t
}

func shortDigest(m ModelInfo) string {
	d := strings.TrimPrefix(m.Digest, "sha256:")
	return d[:min(len(d), 12)]
}

// unfair says whether a model was said to miss things by a question that has been put better since.
func (t *modelTest) unfair() bool { return t != nil && t.Missed && t.Page != timingPageNow }

// again is when a model with this test is timed again without anything having changed: zero for never.
func (t *modelTest) again() time.Time {
	if t == nil || t.Fault == "" {
		return time.Time{}
	}
	return t.At.Add(timingAgain[min(max(t.Tries, 1), len(timingAgain))-1])
}

// timingJob is one model to time: Ollama's, or an engine.
type timingJob struct {
	model  ModelInfo
	engine string // an engine's id
	of     string
}

// modelTimer times this computer's models.
type modelTimer struct {
	turn nudge // there may be one to time

	one sync.Mutex // held while one is timed

	mu     sync.Mutex
	now    string    // the model being timed, as the page names it
	ended  time.Time // when the last one was done
	stop   context.CancelFunc
	later  map[string]time.Time // one that had to give way for lack of memory, not before this
	others time.Time            // since when another model in Ollama's memory has been all that's in the way
}

// Now is the model being timed at this moment, "" for none.
func (t *modelTimer) Now() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.now
}

// lately says whether one is being timed, or was a moment ago: the computer's load, an average of its last readings,
// still shows it then, and isn't its person's work.
func (t *modelTimer) lately() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.now != "" || time.Since(t.ended) < loadSmooth*loadRest
}

// giveWay stops one that's being timed by itself.
func (t *modelTimer) giveWay() {
	t.mu.Lock()
	if t.stop != nil {
		t.stop()
	}
	t.mu.Unlock()
}

// ---------- which, and when ----------

// timedOf names what a model is timed as: its file, the Ollama that runs it and the computer.
func timedOf(m ModelInfo, ollama string, s SysInfo) string {
	return strings.TrimSpace(shortDigest(m) + " " + ollama + " " + computerOf(s))
}

// computerOf names a computer by what decides how fast it runs a model.
func computerOf(s SysInfo) string {
	out := []string{s.Chip}
	for _, g := range s.GPUs {
		out = append(out, g.Name)
	}
	return strings.Join(append(out, strconv.Itoa(int(s.RAMGB+.5))+" GB"), ", ")
}

// timingNext is the model to time next, and when there's none, when there may be one again (zero: once something
// changes).
func (a *App) timingNext(now time.Time) (job timingJob, due bool, next time.Time) {
	lending, draining := a.node.Lending()
	sys := a.sysInfo()
	if !lending || draining || sys.OS == "" {
		return job, false, next
	}
	var jobs []timingJob
	add := func(j timingJob, name string, t *modelTest) {
		at := t.again()
		a.timing.mu.Lock()
		if l := a.timing.later[name]; l.After(at) {
			at = l
		}
		a.timing.mu.Unlock()
		switch {
		case !at.After(now):
			jobs = append(jobs, j)
		case next.IsZero() || at.Before(next):
			next = at
		}
	}
	if st := a.ollama.State(); st.Status == "running" && a.ollama.CanRun() {
		cfg := a.config()
		for _, m := range a.annotate(st.Models) {
			if !m.HasCap("completion") || m.Remote != "" || m.Away != "" || cfg.IsUnshared(m.Name) || m.OverLimit || m.Fits == "too_big" && m.Spill == "" {
				continue
			}
			of := timedOf(m, st.Version, sys)
			switch p := a.perf.Get(m.Name); {
			case p.begunAs(of):
			case p.Test == nil || p.Test.Of != of || p.Test.unfair():
				add(timingJob{model: m, of: of}, m.Name, nil)
			case p.Test.Fault != "":
				add(timingJob{model: m, of: of}, m.Name, p.Test)
			}
		}
		// The one in memory first (it's ready, and will soon be let go), then those nobody knows anything about,
		// then those that fit, and small ones before big ones.
		rank := func(m ModelInfo) (r int) {
			for i, no := range []bool{!m.Loaded, m.TokS > 0, m.Spill != ""} {
				if no {
					r += 4 >> i
				}
			}
			return r
		}
		sort.SliceStable(jobs, func(i, k int) bool {
			if x, y := rank(jobs[i].model), rank(jobs[k].model); x != y {
				return x < y
			}
			return jobs[i].model.SizeBytes < jobs[k].model.SizeBytes
		})
	}
	if a.engines != nil {
		for _, m := range a.engines.Lent() {
			p := a.perf.Get(enginePrefix + m.Name)
			spec, ok := a.engines.Spec(m.Name)
			of := computerOf(sys)
			if !ok || spec.Pair != nil || p.begunAs(of) || (p.TokS > 0 || p.Test != nil && p.Test.Fault == "") && !p.Test.unfair() {
				continue // two computers' (cable_pair.go), or it's known
			}
			add(timingJob{model: m, engine: m.Name, of: of}, enginePrefix+m.Name, p.Test)
		}
	}
	if len(jobs) == 0 {
		return job, false, next
	}
	return jobs[0], true, next
}

// overLendLimit says whether a model is bigger than what this computer lends (Settings, Largest model to lend). The
// limit a computer starts with is its graphics card's memory: one that was timed though it's bigger than that isn't
// held to it. A limit the person set is.
func overLendLimit(cfg Config, s SysInfo, m ModelInfo) bool {
	return cfg.MaxModelGB > 0 && m.SizeGB() > cfg.MaxModelGB && !(m.Spill != "" && cfg.MaxModelGB == defaultLendLimitGB(s))
}

// atWorkHere is what this computer is doing that a model being timed would slow down, or be slowed by ("": nothing).
// engine is one that's being timed itself.
func (a *App) atWorkHere(engine string) string {
	for _, it := range a.inTheWay() {
		if !it.Elsewhere {
			return it.What
		}
	}
	if a.engines != nil {
		for _, s := range a.engines.Holding() {
			if s.ID != engine {
				return s.Name + " is up"
			}
		}
	}
	return ""
}

// itsBattery is what speaks against timing a model on a laptop that isn't plugged in.
const itsBattery = "it runs on its battery"

// notResting says what speaks against timing a model now ("": nothing does).
func (a *App) notResting() string {
	if w := a.atWorkHere(""); w != "" {
		return w
	}
	if a.comfy != nil && a.comfy.port() != 0 {
		return "ComfyUI is up"
	}
	if l := a.load.Now(); l != nil && max(l.GPU, l.CPU) >= loadMinds {
		return "the computer is busy with something else"
	}
	if a.sysInfo().Laptop && onBattery(a) {
		return itsBattery
	}
	return ""
}

// onBattery says whether a laptop isn't plugged in (a variable, for tests).
var onBattery = func(a *App) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return strings.Contains(a.desk(ctx).battery(ctx), "on battery")
}

// timingLoop times the models this computer shares, whenever it has nothing else to do. A copy that keeps to itself
// (a scripted test's) times none, unless it's asked to.
func (a *App) timingLoop() {
	if keepsToItself() {
		v := os.Getenv("CHIMERA_TIME_MODELS")
		if v == "" {
			return
		}
		if d, err := time.ParseDuration(v); err == nil && d > 0 { // a test hasn't got minutes to wait (tests/timing)
			timingFirst, timingRests, timingLooks = d, d, d
		}
	}
	var idle time.Time // since when there has been nothing to do here
	wait := func(d time.Duration) bool {
		tm := time.NewTimer(d)
		defer tm.Stop()
		select {
		case <-a.quit:
			return false
		case <-tm.C:
		}
		return true
	}
	if !wait(timingFirst) {
		return
	}
	for {
		job, due, next := a.timingNext(time.Now())
		if !due {
			idle = time.Time{}
			nap := timingNaps
			if !next.IsZero() {
				nap = max(min(time.Until(next), nap), time.Second)
			}
			tm := time.NewTimer(nap)
			select {
			case <-a.quit:
				tm.Stop()
				return
			case <-a.timing.turn.C():
			case <-tm.C:
			}
			tm.Stop()
			if !wait(min(timingLooks, 2*time.Second)) { // what changes comes in bursts
				return
			}
			continue
		}
		look := timingLooks
		if why := a.notResting(); why != "" {
			idle = time.Time{}
			a.timing.mu.Lock()
			a.timing.others = time.Time{}
			a.timing.mu.Unlock()
			if why == itsBattery {
				look = timingCharges
			}
		} else if idle.IsZero() {
			idle = time.Now()
		}
		if idle.IsZero() || time.Since(idle) < timingRests {
			if !wait(look) {
				return
			}
			continue
		}
		if why := a.timeOne(job); why != "" {
			idle = time.Time{}
		}
	}
}

// ---------- one of them ----------

var errTimingGaveWay = errors.New("something else came first")

// timeOne times one model by itself, and keeps what came of it. why is what it gave way to, if it did.
func (a *App) timeOne(job timingJob) (why string) {
	a.timing.one.Lock()
	defer a.timing.one.Unlock()
	select {
	case <-a.quit:
		return "Chimera quits"
	default:
	}
	ctx, cancel := context.WithTimeout(context.Background(), timingMost)
	defer cancel()
	key := job.model.Name
	if job.engine != "" {
		key = enginePrefix + job.engine
	}
	if why = a.noRoomToTime(ctx, job); why != "" {
		a.timing.put(key, 10*time.Minute)
		return why
	}
	a.timing.begin(a.timedName(job), cancel)
	a.perf.Begin(key, job.of)
	a.notify()
	defer func() {
		a.perf.Begin(key, "")
		a.timing.begin("", nil)
		a.notify()
	}()

	var mu sync.Mutex
	over, tk := make(chan struct{}), time.NewTicker(timingWatches)
	defer close(over)
	go func() { // whatever comes has the computer at once
		defer tk.Stop()
		for {
			select {
			case <-over:
				return
			case <-a.quit:
				cancel()
				return
			case <-tk.C:
			}
			if w := a.atWorkHere(job.engine); w != "" {
				mu.Lock()
				why = w
				mu.Unlock()
				cancel()
				return
			}
		}
	}()
	t, st, err := a.timeIt(ctx, job)
	mu.Lock()
	defer mu.Unlock()
	if why == "" && errors.Is(err, context.Canceled) {
		why = errTimingGaveWay.Error() // by hand, or Chimera quits
	}
	if why != "" {
		return why
	}
	if err != nil {
		a.timing.put(key, 10*time.Minute) // Ollama wasn't there any more: nothing was learned
		return err.Error()
	}
	a.keepTest(key, t, st)
	return ""
}

// timingBroke is what's said of a model that's too big for the graphics card when timing it never came to an end.
const timingBroke = "this computer or Chimera stopped in the middle of timing it, so it isn't tried again by itself"

// stopTiming ends what's being timed as Chimera quits: nothing froze then, so it may be tried again.
func (a *App) stopTiming() {
	a.timing.giveWay()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if a.timing.one.TryLock() {
			a.timing.one.Unlock()
			return
		}
	}
}

func (t *modelTimer) begin(name string, stop context.CancelFunc) {
	t.mu.Lock()
	if t.now, t.stop = name, stop; name == "" {
		t.ended = time.Now()
	}
	t.mu.Unlock()
}

// put has a model wait before it's tried again.
func (t *modelTimer) put(key string, d time.Duration) {
	t.mu.Lock()
	if t.later == nil {
		t.later = map[string]time.Time{}
	}
	t.later[key] = time.Now().Add(d)
	t.mu.Unlock()
}

// timedName is the model as the page names it.
func (a *App) timedName(job timingJob) string {
	if job.engine != "" {
		return a.engines.Name(job.engine)
	}
	return job.model.Name
}

// noRoomToTime says why a model can't be loaded now just to time it: another is in Ollama's memory that somebody may go
// on with, or there's too little memory left for it without pushing the person's programs out.
func (a *App) noRoomToTime(ctx context.Context, job timingJob) string {
	loaded, err := a.ollama.Client().PS(ctx)
	if err != nil && job.engine == "" {
		return "Ollama doesn't answer"
	}
	other := ""
	for _, l := range loaded {
		if job.engine == "" && normModel(l.Name) == normModel(job.model.Name) {
			return "" // it's there
		}
		other = l.Name
	}
	a.timing.mu.Lock()
	if other == "" {
		a.timing.others = time.Time{}
	} else if a.timing.others.IsZero() {
		a.timing.others = time.Now()
	}
	since := a.timing.others
	a.timing.mu.Unlock()
	if other != "" && time.Since(since) < timingPatience {
		return other + " is in memory"
	}
	need := 0.0
	switch spec, _ := a.engines.Spec(job.engine); {
	case job.engine == "" && a.sysInfo().OS == "macOS":
		need = needGB(job.model)
	case job.engine == "": // Ollama weighs a graphics card's memory and the computer's itself, and says no if they're too small
	case isInferSSD(spec) || !a.separateGPU(): // any other has the card's
		need = float64(a.engineWants(spec)) / 1e9
	}
	if free, known := freeMemoryNow(); known && need > 0 && float64(free) < (need+2)*1e9 {
		return fmt.Sprintf("it needs about %.0f GB and %.0f GB is free", need+2, float64(free)/1e9)
	}
	return ""
}

// keepTest keeps what timing a model gave, and tells the page and the network.
func (a *App) keepTest(key string, t modelTest, st ChatStats) {
	if old := a.perf.Get(key).Test; old != nil && old.Of == t.Of && t.Fault != "" {
		t.Tries = old.Tries
	}
	if t.Fault != "" {
		t.Tries++
	}
	a.perf.RecordTest(key, t, st)
	name := strings.TrimPrefix(key, enginePrefix)
	if t.Fault != "" {
		log.Printf("timing %s: %s", name, t.Fault)
	} else {
		log.Printf("timed %s: writes %.1f tokens a second, reads %.0f, ready in %.1f s, found %d of %d lines", name, t.TokS, t.ReadS, t.LoadS, max(t.found, 0), timingAsks)
	}
	a.notify()
	signal1(a.node.beatNow)
}

// timeIt runs a model with a page made for it and says how it went. One that misses what's on it has a second go, with
// other numbers and an example of a line, since agents on other computers hear of it. An error is of something that
// says nothing about the model: it was called off, or Ollama went away.
func (a *App) timeIt(ctx context.Context, job timingJob) (modelTest, ChatStats, error) {
	t, st, err := a.timeOnce(ctx, job, false)
	if err != nil || !t.Missed || t.Fault != "" {
		return t, st, err
	}
	u, _, err := a.timeOnce(ctx, job, true)
	if err != nil {
		return t, st, err
	}
	t.found, t.Missed, t.Said = max(t.found, u.found), u.Missed, u.Said
	return t, st, nil
}

func (a *App) timeOnce(ctx context.Context, job timingJob, example bool) (t modelTest, st ChatStats, err error) {
	page := newTimingPage(example)
	msgs := []ChatMessage{{Role: "user", Content: page.text}}
	t = modelTest{At: time.Now(), Of: job.of, Page: timingPageNow}
	var said, thought strings.Builder
	if job.engine != "" {
		st, err = a.timeEngine(ctx, job.engine, msgs, &said, &thought, &t)
	} else {
		st, err = a.timeOllama(ctx, job.model, msgs, &said, &thought, &t)
	}
	if err != nil && ctx.Err() == context.DeadlineExceeded { // and it wrote too little to go by
		t.Fault = "it had hardly written a word after " + minutesWords(timingMost)
		return t, st, nil
	}
	if err != nil {
		if ctx.Err() != nil || ollamaWent(err) {
			return t, st, err
		}
		t.Fault = errorLine(err.Error(), 240)
		return t, st, nil
	}
	if gibberish(thought.String() + "\n" + said.String()) {
		t.Fault = "what it wrote was no language: “" + shortLine(strings.TrimSpace(firstOf(said.String(), thought.String())), 80) + "”"
	}
	if t.found = -1; !t.cut && strings.TrimSpace(said.String()) != "" {
		found, told := page.found(said.String())
		if found >= timingRight || told >= timingRight || !t.full { // else it hadn't come to them yet
			t.found, t.Missed = found, found < timingRight
		}
	}
	if t.Missed {
		t.Said = shortLine(said.String(), 160)
		log.Printf("timing %s: it found %d of %d lines; its answer begins “%s”", a.timedName(job), t.found, timingAsks, t.Said)
	}
	return t, st, nil
}

func minutesWords(d time.Duration) string {
	if d < time.Minute {
		return countOf(int(d.Seconds()), "second", "seconds")
	}
	return countOf(int(d.Minutes()), "minute", "minutes")
}

// ollamaWent says whether an error means that Ollama wasn't there to be asked. One that goes in the middle of it is
// the model's fault once it happens twice.
func ollamaWent(err error) bool { return err.Error() == "Ollama isn't running" }

// timedWords counts what comes of a model while it's timed: when, how much, and that it's enough after timingWrites.
type timedWords struct {
	mu     sync.Mutex
	first  time.Time
	pieces int
	stop   context.CancelFunc
	limit  *time.Timer
}

// came counts one piece, and says whether it was the first.
func (w *timedWords) came() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pieces++; w.pieces > 1 {
		return false
	}
	w.first, w.limit = time.Now(), time.AfterFunc(timingWrites, w.stop)
	return true
}

// slowly is how fast it wrote by this count, for one that was stopped just now, before it was done: a piece is a token,
// near enough. ok: it had begun.
func (w *timedWords) slowly(t *modelTest) (st ChatStats, ok bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pieces == 0 {
		return st, false
	}
	took := max(time.Since(w.first), time.Millisecond)
	t.TokS, t.cut, t.full = max(round1(float64(w.pieces-1)/took.Seconds()), 0.1), w.pieces < 60, true
	return ChatStats{EvalCount: w.pieces - 1, EvalDuration: int64(took)}, true
}

func (w *timedWords) done() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stop(); w.limit != nil {
		w.limit.Stop()
	}
}

func (a *App) timeOllama(ctx context.Context, m ModelInfo, msgs []ChatMessage, said, thought *strings.Builder, t *modelTest) (ChatStats, error) {
	c := a.ollama.Client()
	window, keep, loaded := timingWindow, "0s", false
	if m.Spill != "" && m.Fits != "too_big" {
		window = min(window, m.CtxMax)
	}
	look := func() (ollamaPS, bool) {
		pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		ps, _ := c.PS(pctx)
		for _, p := range ps {
			if normModel(p.Name) == normModel(m.Name) {
				return p, true
			}
		}
		return ollamaPS{}, false
	}
	if p, ok := look(); ok { // as it is, for whoever has it: another window would load it anew
		loaded, keep = true, "15m"
		if p.Context > 0 {
			window = p.Context
		}
	}
	wctx, stop := context.WithCancel(ctx)
	w := &timedWords{stop: stop}
	defer w.done()
	began, onGPU := time.Now(), make(chan int, 1)
	turn := chatTurn{Options: map[string]any{"num_ctx": window, "num_predict": timingWords, "temperature": 0}, KeepAlive: keep}
	if m.HasCap("thinking") || len(m.ThinkLevels) > 0 {
		turn.Think = ollamaThinkWith(m.ThinkLevels, m.Name, "off")
	}
	st, err := c.ChatStreamTurn(wctx, m.Name, msgs, turn, func(content, thinking string) {
		if w.came() { // the first
			go func() {
				p, ok := look()
				if ok && p.Size > 0 && p.SizeVRAM > 0 {
					onGPU <- percent(float64(p.SizeVRAM), float64(p.Size))
				} else {
					onGPU <- 0
				}
			}()
		}
		said.WriteString(content)
		thought.WriteString(thinking)
	})
	slow, ok := ChatStats{}, false
	if err != nil {
		slow, ok = w.slowly(t)
	}
	if said.Len()+thought.Len() > 0 {
		select {
		case t.OnGPU = <-onGPU:
		case <-time.After(4 * time.Second):
		}
	}
	if err != nil {
		if !ok || wctx.Err() == nil || ctx.Err() == context.Canceled {
			return st, err
		}
		if loaded {
			t.ReadS = round1(float64(len(msgs[0].Content)) / 3 / w.first.Sub(began).Seconds())
		}
		return slow, nil
	}
	t.full = st.DoneReason == "length"
	if t.TokS = st.TokPerSec(); st.EvalCount < 8 {
		t.TokS = 0 // too short a reply to go by
	}
	if st.PromptEvalCount > 0 && st.PromptEvalDuration > 0 {
		t.ReadS = round1(float64(st.PromptEvalCount) / (float64(st.PromptEvalDuration) / 1e9))
	}
	if !loaded {
		t.LoadS = round1(float64(st.LoadDuration) / 1e9)
	}
	return st, nil
}

// timeEngine has an engine answer as it would a step for the network, and lets it go again, unless somebody uses it by
// then.
func (a *App) timeEngine(ctx context.Context, id string, msgs []ChatMessage, said, thought *strings.Builder, t *modelTest) (ChatStats, error) {
	spec, ok := a.engines.Spec(id)
	if !ok {
		return ChatStats{}, errors.New("it isn't one of this computer's engines any more")
	}
	defer func() { go a.letGoTimed(id, timingRests/15) }() // notResting: it wasn't up
	none := ""
	run := engineRun{Lent: true, Note: &none, NoTools: true, MaxTokens: timingWords}
	if slices.Contains(spec.Thinking, "off") {
		run.Thinking = "off"
	}
	wctx, stop := context.WithCancel(ctx)
	w := &timedWords{stop: stop}
	defer w.done()
	final := a.engines.RunWith(wctx, id, msgs, run, func(ev genEvent) {
		if ev.Type == "delta" {
			w.came()
			said.WriteString(ev.Content)
			thought.WriteString(ev.Thinking)
		}
	})
	if final.Type == "done" {
		// RunWith has kept how fast it wrote, read and started (PerfStore), as it does for every reply.
		p := a.perf.Get(enginePrefix + id)
		t.TokS, t.ReadS, t.LoadS, t.full = final.TokPerSec, p.PromptTokS, p.LoadS, final.DoneReason == "length"
		return ChatStats{}, nil
	}
	if ctx.Err() == context.Canceled {
		return ChatStats{}, ctx.Err()
	}
	if slow, ok := w.slowly(t); ok && wctx.Err() != nil {
		return slow, nil
	}
	return ChatStats{}, errors.New(firstOf(final.Error, "it was stopped"))
}

// letGoTimed stops an engine that was only started to be timed: at once, or when it's up if it was still starting as
// something else came. Not once somebody here has turned to it, nor in the middle of a step. It looks every so often.
func (a *App) letGoTimed(id string, every time.Duration) {
	for range 200 {
		switch holding := slices.ContainsFunc(a.engines.Holding(), func(s EngineSpec) bool { return s.ID == id }); {
		case !holding, !a.engines.GivesWay(id, true):
			return
		case a.engines.GivesWay(id, false):
			a.engines.stopLeft(id)
			return
		}
		select {
		case <-a.quit:
			return
		case <-time.After(every):
		}
	}
}

// ---------- what it reads and writes ----------

// timingPage is the page a model is timed with: a warehouse's list of what stands where, a question about five lines of
// it, and something to write.
type timingPage struct {
	text  string
	lines []timingLine // what it's asked for
}

type timingLine struct{ crate, bay, weight int }

const (
	timingBays = 120
	timingAsks = 5
	// timingRight is how many of those a model has to find. Good ones miss one now and then (Dec 23 2026: Qwen4 and
	// Hydra 1.0 one in four each); one that can't read a page this long finds none (the same Qwen4 on another engine
	// of Ollama's, Dec 4).
	timingRight = 2
	// timingPageNow counts the ways this has been asked and judged. By the first, three models that find things well were
	// said to miss them (Dec 24 2026: qwen3.5 2B and 9B and Nemotron Cascade 30B, each right about 4 or 5 of 5 in a chat).
	timingPageNow = 2
)

// newTimingPage makes one, with an example of how to write a line or without. Small models take the example for a part of
// what they're asked, so it isn't there at first.
func newTimingPage(example bool) timingPage {
	r := rand.New(rand.NewSource(time.Now().UnixNano())) // new numbers each time: nothing Ollama kept of the last one fits
	goods := []string{"floor tiles", "copper pipe", "paint", "door handles", "cable reels", "roof slates", "work gloves", "hinges", "light bulbs", "sandpaper", "water pumps", "brackets"}
	// No crate weighs what a bay's number could be: one would be taken for the other (found).
	crates, weights := r.Perm(9000)[:timingBays], r.Perm(899 - timingBays)[:timingBays]
	for i := range weights {
		weights[i] += timingBays + 1
	}
	var p timingPage
	var b, asks strings.Builder
	fmt.Fprintf(&b, "List %d of what stands in a warehouse, one line for each bay:\n\n", 1000+r.Intn(9000))
	for i := range timingBays {
		fmt.Fprintf(&b, "Bay %d: crate K-%d, %d kg, %s\n", i+1, 1000+crates[i], weights[i], goods[r.Intn(len(goods))])
	}
	for n, i := range r.Perm(timingBays)[:timingAsks] {
		p.lines = append(p.lines, timingLine{crate: 1000 + crates[i], bay: i + 1, weight: weights[i]})
		fmt.Fprintf(&asks, "%sK-%d", []string{"", ", "}[min(n, 1)], 1000+crates[i])
	}
	like := ""
	if example { // like none in the list
		like = ", each written like “K-12345: bay 999, 50 kg”"
	}
	fmt.Fprintf(&b, "\nFirst, one short line for each of these crates, with its bay and its weight%s: %s.\n"+
		"Then write about 120 words, in plain sentences and without a list, on how the people who run a warehouse keep track of where everything is.", like, asks.String())
	p.text = b.String()
	return p
}

// crateNamed is a crate's name as a reply writes it.
var crateNamed, aNumber = regexp.MustCompile(`K ?[-‐‑–] ?(\d+)`), regexp.MustCompile(`\d+`)

// found is how many of the lines it was asked for a reply gives, and of how many of those crates it gives two numbers,
// right or wrong (one that thinks aloud first names them all and says nothing of them). What it says of one stands
// beside its name, or on the few lines below it, up to where it comes to the next. A line that names none may give a
// bay and its weight too.
func (p timingPage) found(reply string) (right, told int) {
	says := strings.Split(reply, "\n")
	has := func(s string, n int) bool {
		return regexp.MustCompile(`(^|\D)` + strconv.Itoa(n) + `(\D|$)`).MatchString(s)
	}
	for _, l := range p.lines {
		gives, tells := false, false
		for i, s := range says {
			at := crateNamed.FindAllStringSubmatchIndex(s, -1)
			gives = gives || len(at) == 0 && has(s, l.bay) && has(s, l.weight)
			for k, m := range at {
				if s[m[2]:m[3]] != strconv.Itoa(l.crate) {
					continue
				}
				before, after := s[:m[0]], s[m[1]:]
				if k > 0 {
					before = s[at[k-1][1]:m[0]]
					before = before[strings.LastIndexAny(before, ".;")+1:]
				}
				if k+1 < len(at) {
					after = s[m[1]:at[k+1][0]]
					if end := strings.LastIndexAny(after, ".;"); end >= 0 {
						after = after[:end]
					}
				} else {
					for _, below := range says[i+1 : min(i+6, len(says))] {
						if crateNamed.MatchString(below) {
							break
						}
						after += "\n" + below
					}
				}
				about := before + " " + after
				gives = gives || has(about, l.bay) && has(about, l.weight)
				tells = tells || len(aNumber.FindAllString(about, 2)) == 2
			}
		}
		if gives {
			right++
		}
		if tells {
			told++
		}
	}
	return right, told
}

// gibberish says whether what a model wrote is no language at all: hardly a letter in it, or one scrap over and
// over. It claims little: a model it's wrong about isn't shared.
func gibberish(s string) bool {
	rs := []rune(strings.Join(strings.Fields(s), " "))
	if len(rs) < 200 {
		return false // too little to tell
	}
	letters, others := 0, 0
	for _, r := range rs {
		switch {
		case unicode.IsLetter(r):
			letters++
		case r != ' ':
			others++
		}
	}
	if letters*3 < others { // under a quarter of what isn't a space
		return true
	}
	end := rs[len(rs)-160:]
	for p := 1; p <= 20; p++ {
		same := true
		for i := p; i < len(end) && same; i++ {
			same = end[i] == end[i-p]
		}
		if same {
			return true
		}
	}
	return false
}

// ---------- by hand ----------

// timeByHand times a model now, as the Test speed button asks.
func (a *App) timeByHand(ctx context.Context, m ModelInfo) (modelTest, error) {
	a.timing.giveWay()
	a.timing.one.Lock()
	defer a.timing.one.Unlock()
	ctx, cancel := context.WithTimeout(ctx, timingMost)
	defer cancel()
	job := timingJob{model: m, of: timedOf(m, a.ollama.State().Version, a.sysInfo())}
	a.timing.begin(m.Name, nil)
	a.perf.Begin(m.Name, job.of)
	a.notify()
	defer func() {
		a.perf.Begin(m.Name, "")
		a.timing.begin("", nil)
		a.notify()
	}()
	t, st, err := a.timeIt(ctx, job)
	if err != nil {
		return t, err
	}
	a.keepTest(m.Name, t, st)
	return t, nil
}

// ---------- too big for the graphics card ----------

// spillCtx is the window a model gets here that's bigger than the graphics card's memory, with the rest of it on the
// processor's side: the longest whose cache takes a quarter of the card's memory at most, which it takes from the
// model's own layers. 0 when it doesn't fit the card's memory and the computer's together, or there's only one (a
// Mac: what doesn't fit there pushes everything else out).
func spillCtx(m ModelInfo, s SysInfo) int {
	usable, accel := usableMemory(s)
	if s.OS == "" || accel == "Apple GPU" || m.SizeBytes <= 0 {
		return 0
	}
	both := s.RAMGB * gibToGB * 0.95
	if accel != "CPU only" {
		both += usable
	}
	if needGB(m) > both {
		return 0
	}
	ctx := max(min(pow2Floor(int(usable/4*1e9/kvBytes(m))), spillCtxMost), timingWindow)
	if m.Context > 0 {
		ctx = min(ctx, pow2Floor(m.Context))
	}
	return ctx
}

// spill puts right what a model's size says about one that's too big for the graphics card, by what it did here
// (annotate): "untimed", "slow", or "runs", when it's lent as one that fits tightly.
func (m *ModelInfo) spill(s SysInfo, t *modelTest) {
	if m.Fits != "too_big" || m.Remote != "" || !m.CanChat() {
		return
	}
	ctx := spillCtx(*m, s)
	switch {
	case ctx == 0:
	case t == nil || t.TokS <= 0:
		m.Spill = "untimed"
	case t.TokS < spillLeast:
		m.Spill = "slow"
	default:
		m.Spill, m.Fits, m.CtxMax, m.CtxRoomy = "runs", "tight", ctx, ctx
	}
}
