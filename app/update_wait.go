package main

// When an update may stop Chimera. Nothing a person here is in the middle of is cut off: it waits for
// that, looking now and then, and says on the computer's row what it waits for. Once nothing of theirs
// is going on, the computer takes no more work for the network and finishes what it has; the window is
// asked whether something in it isn't saved; and at the very end, with the door shut for whatever would
// start now, everything is looked at once more. If the person has started something meanwhile, it all goes
// on as before, and the update waits again.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// How long somebody has to have left a window that's in front alone before an update closes it.
const (
	updateBusyFor = 60 * time.Second // when nobody here asked for it
	updatePause   = 3 * time.Second  // when they did, but some time ago: not in the middle of a word
	updateJustNow = 30 * time.Second // until then they've only just pressed it, and it goes at once
)

func (j *updateJob) pause() time.Duration {
	switch {
	case !j.hand:
		return updateBusyFor
	case time.Since(j.pressed) > updateJustNow:
		return updatePause
	}
	return 0
}

// handOver waits until this computer is free, has the finisher take over, and ends Chimera. It returns
// without an error only when Chimera is ending.
func (u *Updater) handOver(ctx context.Context, job *updateJob, plan *swapPlan) error {
	u.mu.Lock()
	tried := u.note.Tries[job.order]
	u.mu.Unlock()
	defer u.takeUp()
	if tried >= updateTries {
		return fmt.Errorf("it was cut off %d times before it was done", tried)
	}
	for {
		if err := u.untilFree(ctx, job); err != nil {
			return err
		}
		why, err := u.leave(ctx, job, plan)
		if err != nil {
			return err
		}
		if why == "" {
			return u.leavingNow(plan)
		}
		u.takeUp()
		u.show(job, UpdateStatus{State: updWaiting, Waiting: []string{why}})
		if err := rest(ctx, updateLook); err != nil {
			return err
		}
	}
}

// leavingNow waits for Chimera's end. A service is stopped by the finisher: it says so when systemd won't.
func (u *Updater) leavingNow(plan *swapPlan) error {
	for {
		select {
		case <-u.app.quit:
			return nil
		case <-time.After(300 * time.Millisecond):
		}
		if r := readSwapResult(plan.Data); r != nil && r.ID == plan.ID && !r.OK {
			u.mu.Lock()
			u.leaving = false
			u.mu.Unlock()
			u.open()
			return errors.New(r.Why)
		}
	}
}

func rest(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// untilFree waits until nothing here would be cut off, and this computer has stopped lending.
func (u *Updater) untilFree(ctx context.Context, job *updateJob) error {
	var quiet time.Time // since when the network this computer hosts has had nothing to do
	since := time.Now()
	for {
		var mine, others []string
		for _, it := range u.app.inTheWay() {
			if it.Others {
				others = append(others, it.What)
			} else {
				mine = append(mine, it.What)
			}
		}
		h := u.hub()
		busy := u.app.hubBusy() > 0
		if h != nil && h.updatesGoing() > 0 {
			busy, others = true, append(others, "other computers are getting the update from it")
		}
		if busy {
			quiet = time.Time{}
		} else if quiet.IsZero() {
			quiet = time.Now()
		}
		// A long task of another computer goes through this one's hub, one step after the other: a moment
		// without any isn't the end of it. All that time the host lends too, since the next step may need
		// the model that only it has.
		serving := busy || h != nil && u.app.hubServes() > 0 && time.Since(quiet) < updateQuiet
		if lending, draining := u.app.node.Lending(); lending && !draining && !serving && len(mine) == 0 {
			// The window is asked before lending stops: that goes on for as long as somebody is at it.
			if why, _ := u.atWindow(job); why != "" {
				mine = []string{why}
			}
		}
		pause := time.Second
		if time.Since(since) > time.Minute { // others' work: it's nearly over, or it goes on for long
			pause = updateLook
		}
		if len(mine) > 0 {
			u.takeUp() // it can go on lending meanwhile
			pause = updateLook
		} else if serving {
			u.takeUp()
		} else if again := u.windDown(); again {
			mine, pause = []string{"lending was switched on again"}, updateLook
		}
		if waits := append(mine, others...); len(waits) > 0 {
			u.show(job, UpdateStatus{State: updWaiting, Waiting: waits})
		} else if lending, _ := u.app.node.Lending(); !serving && !lending { // (one that still lends is just letting go of its last step)
			return nil
		}
		if err := rest(ctx, pause); err != nil {
			return err
		}
	}
}

// ---------- lending, meanwhile ----------

// lentHold is how lending was before an update stopped it.
type lentHold struct {
	on    bool      // it's stopped for an update
	lent  bool      // and it was on before
	hand  int       // how often it had been switched by hand then (Node.handLent)
	later time.Time // its person wants it on: not before this
}

// windDown stops lending after what this computer is working on. True when its person has switched it on
// again since: then the update leaves it be for a while.
func (u *Updater) windDown() (again bool) {
	n := u.app.node
	lending, draining := n.Lending()
	n.mu.Lock()
	helping := n.autoHelped // for a long task of its owner's: it does that by itself again
	n.mu.Unlock()
	u.mu.Lock()
	defer u.mu.Unlock()
	if time.Now().Before(u.lending.later) {
		return true
	}
	if !u.lending.on {
		u.lending = lentHold{on: true, lent: u.app.lendingWish() && !helping, hand: n.handLent()}
		// (What a newer copy that's opened by hand meanwhile is told: work.go's lendingWish.)
		u.app.aloneLending.Store(u.lending.lent)
	} else if n.handLent() != u.lending.hand && lending && !draining {
		u.lending = lentHold{later: time.Now().Add(updateLeaveBe)}
		u.app.aloneLending.Store(false)
		return true
	}
	if lending && !draining {
		go n.Disconnect("finish")
	}
	return false
}

var updateLeaveBe = 5 * time.Minute

// takeUp goes on lending if an update stopped it.
func (u *Updater) takeUp() {
	u.mu.Lock()
	was := u.lending
	if !was.on || u.leaving {
		u.mu.Unlock()
		return
	}
	u.lending = lentHold{later: was.later}
	u.mu.Unlock()
	if was.lent && !u.app.lendSoon.Load() { // (one that was only about to lend still is: lendAtStart)
		u.app.node.lendOn(was.hand)
	}
	u.app.aloneLending.Store(false)
}

// lendOn has this computer lend as if an update had never stopped it, unless its person has switched lending
// since (hand is how often they had by then). Without its Ollama too, which may be away just now: lending waits
// for that, as it always does (lendLoop).
func (n *Node) lendOn(hand int) {
	joined := n.app.config().Joined()
	n.mu.Lock()
	if !joined || n.handled != hand || n.connecting {
		n.mu.Unlock()
		return
	}
	n.lending, n.draining, n.pausedReason, n.lendErr = true, false, "", ""
	n.mu.Unlock()
	n.app.noteRunning()
	n.app.notify()
	signal1(n.beatNow)
	n.ensureLoop()
}

// lendsAfter is whether a computer that has stopped lending for an update lends again after it: if it did before,
// unless its person has switched lending since.
func (u *Updater) lendsAfter() bool {
	if u == nil {
		return false
	}
	u.mu.Lock()
	was := u.lending
	u.mu.Unlock()
	if was.on && u.app.node.handLent() != was.hand {
		return u.app.lendingWish()
	}
	return was.on && was.lent
}

// holding says that lending is off for an update that's about to restart Chimera: nothing switches it on
// by itself then.
func (u *Updater) holding() bool {
	if u == nil {
		return false
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.lending.on
}

// ---------- the last moment ----------

// atWindow asks the window whether an update may close it, and looks whether the last update is quite done. why
// is what's in the way there, "" for nothing.
func (u *Updater) atWindow(job *updateJob) (why string, says closeSays) {
	says, ok := u.app.shell.askUpdate(5 * time.Second)
	u.mu.Lock()
	pause := job.pause()
	u.mu.Unlock()
	switch {
	case !ok:
		why = "its window doesn't answer"
	case says.Lost != "":
		why = cutWords(says.Lost, 100)
	case says.Front && says.Idle < pause.Seconds():
		why = "someone is using it"
	case !finisherGone(realDir(u.app.dataDir), 3*time.Second):
		why = "the last update isn't quite done"
	}
	return why, says
}

// leave asks the window, starts the finisher and ends Chimera. why says what's in the way after all.
func (u *Updater) leave(ctx context.Context, job *updateJob, plan *swapPlan) (why string, err error) {
	why, says := u.atWindow(job)
	if why != "" {
		return why, nil
	}
	u.mu.Lock()
	plan.Order = job.order
	u.mu.Unlock()
	plan.Lending = u.lendsAfter()
	plan.Hidden, plan.Behind, plan.Full = u.app.shell.hidden(), !says.Front, says.Full
	u.app.leaveBeside(says.Beside)
	if u.app.shell.kindNow() != "" {
		plan.Window = os.Getppid()
	}
	_ = os.Remove(resultPath(plan.Data))
	_ = os.Remove(plan.in("up"))
	_ = os.Remove(plan.in("go"))
	if err := plan.to(stepReady); err != nil {
		return "", err
	}
	if err := u.startFinisher(ctx, plan); err != nil {
		_ = os.Remove(plan.file)
		return "", fmt.Errorf("the new build couldn't take over: %w", err)
	}
	if !u.shut(1500 * time.Millisecond) {
		why = "something is being saved"
	} else if work := u.app.inTheWay(); len(work) > 0 {
		why = work[0].What
	} else if lending, _ := u.app.node.Lending(); lending || u.lendsAfter() != plan.Lending {
		why = "lending was switched on or off just now"
	}
	if why != "" || ctx.Err() != nil {
		_ = os.Remove(plan.file) // the finisher goes away by itself then
		u.open()
		return why, ctx.Err()
	}
	u.mu.Lock()
	if u.job != job {
		u.mu.Unlock()
		_ = os.Remove(plan.file)
		u.open()
		return "", context.Canceled
	}
	u.leaving = true
	if u.note.Tries == nil {
		u.note.Tries = map[string]int{}
	}
	u.note.Tries[job.order]++
	u.keepNoteLocked()
	u.mu.Unlock()
	u.show(job, UpdateStatus{State: updRestarting})
	u.lastWord()
	err = os.WriteFile(plan.in("go"), nil, 0o600)
	if err == nil && !plan.takenOver() {
		err = errors.New("the new build couldn't take over: what puts it in place has gone")
	}
	if err != nil {
		u.mu.Lock()
		u.leaving = false
		u.mu.Unlock()
		_ = os.Remove(plan.file)
		_ = os.Remove(plan.in("go"))
		u.open()
		return "", err
	}
	log.Printf("updates: quitting for the Chimera built %s", plan.To)
	if plan.How != runsAsUnit { // the finisher has systemd stop that one
		u.quit(plan)
	}
	return "", nil
}

// endsFor is why Chimera quits, when it hears why: a service is stopped for its update by systemd, with a
// signal like any other.
func (u *Updater) endsFor(why string) string {
	if u == nil || why != "signal" {
		return why
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.leaving {
		return "update"
	}
	return why
}

// lastWord tells the network that this computer is restarting, if its host answers soon.
func (u *Updater) lastWord() {
	told := make(chan struct{})
	go func() { u.app.node.heartbeat(); close(told) }()
	select {
	case <-told:
	case <-time.After(3 * time.Second):
	}
}

// finisher starts the copy of the new build that puts it in place, outside of anything that ends with this
// Chimera.
func (own ownPlace) finisher(plan *swapPlan) (*exec.Cmd, error) {
	finish := []string{plan.build("finish"), "--finish-update", plan.file}
	switch {
	case own.How == runsAsUnit:
		finish = append([]string{"systemd-run", "--user", "--collect", "--quiet", "--unit=chimera-update-" + plan.ID, "--"}, finish...)
	case own.Scope:
		finish = append([]string{"systemd-run", "--user", "--scope", "--collect", "--quiet", "--"}, finish...)
	}
	return startAlone(func() *exec.Cmd {
		c := exec.Command(finish[0], finish[1:]...)
		c.Dir = plan.Data
		return c
	})
}

// takeUpUpdate goes on with an update that stopped while this build, the new one, was still being tried: the
// power went, or its person restarted the computer because no window came. Nobody else would put the build
// before back if this one is no good, so main does this before anything that can go wrong. window says that a
// window program started this one.
func takeUpUpdate(dir string, window bool) {
	data := realDir(dir)
	p, err := readSwapPlan(planPath(data))
	if err != nil || buildStamp == "" || p.To != buildStamp || slices.Contains([]string{stepReady, stepReturn, stepDone}, p.Step) || !finisherGone(data, 0) {
		return
	}
	if p.Step != stepBack {
		p.Step = stepStart // it's in its place, and is watched from its start again
	}
	// What ran then is gone, and its numbers may be other programs' now: this one is watched, with its window.
	p.Child = os.Getpid()
	if window {
		p.Child = os.Getppid()
	}
	p.Others, p.Ran = slices.DeleteFunc(programsIn(p.Place), func(pid int) bool { return pid == p.Child || pid == os.Getpid() }), true
	cmd, err := (*exec.Cmd)(nil), p.save()
	if err == nil {
		cmd, err = whereItRuns(window).finisher(p)
	}
	if err != nil {
		log.Printf("updates: this build was still being tried, and what watches it can't go on: %v", err)
		return
	}
	go func() { _ = cmd.Wait() }()
	log.Printf("updates: this build was still being tried when it was cut off; what watches it goes on")
}

// startFinisher starts the finisher and waits until it says it's there.
func (u *Updater) startFinisher(ctx context.Context, plan *swapPlan) error {
	own := u.runs()
	cmd, err := own.finisher(plan)
	if err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	for end := time.Now().Add(updateUpWait); time.Now().Before(end); {
		if fileExists(plan.in("up")) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-ended:
			if err == nil && own.How == runsAsUnit { // systemd-run has handed it on
				ended = nil
				continue
			}
			return fmt.Errorf("it ended at once (%v)", err)
		case <-time.After(30 * time.Millisecond):
		}
	}
	return errors.New("it didn't start")
}

// finisherGone waits until no finisher is at work on a data folder.
func finisherGone(data string, most time.Duration) bool {
	for end := time.Now().Add(most); ; time.Sleep(50 * time.Millisecond) {
		if unlock, ok := lockFolder(finishLock(data)); ok {
			unlock()
			return true
		}
		if time.Now().After(end) {
			return false
		}
	}
}

// doorway lets the interface's requests through, and has the ones that change something wait while Chimera
// is about to restart: a message sent in that very moment would be cut off, or lost. Those that come when
// it does restart are the page's to send again.
func (u *Updater) doorway(next http.Handler) http.Handler {
	if u == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == windowLeaves { // it comes while the door is shut, and nothing is over before it has
			u.words.heardOut(next, w, r)
			return
		}
		if r.Method == http.MethodGet || r.Method == http.MethodHead || strings.HasPrefix(r.URL.Path, "/api/updates/") || r.URL.Path == "/api/quit" || r.URL.Path == "/api/show" ||
			strings.HasPrefix(r.URL.Path, "/api/window/") { // (the Linux window's answers, linux_window.go)
			next.ServeHTTP(w, r)
			return
		}
		if !u.enter(r.Context()) {
			writeErr(w, 503, "Chimera is restarting for an update. Try again in a moment.")
			return
		}
		defer func() {
			u.doorMu.Lock()
			u.inside--
			u.doorMu.Unlock()
		}()
		next.ServeHTTP(w, r)
	})
}

func (u *Updater) enter(ctx context.Context) bool {
	late := time.After(20 * time.Second)
	for {
		u.doorMu.Lock()
		shut := u.door
		if shut == nil {
			u.inside++
			u.doorMu.Unlock()
			return true
		}
		u.doorMu.Unlock()
		select {
		case <-shut:
		case <-ctx.Done():
			return false
		case <-late:
			return false
		}
	}
}

// shut has requests that change something wait outside, once the ones that are inside are through: false,
// and open again, when that takes longer than most.
func (u *Updater) shut(most time.Duration) bool {
	u.doorMu.Lock()
	if u.door == nil {
		u.door = make(chan struct{})
	}
	u.doorMu.Unlock()
	for end := time.Now().Add(most); ; time.Sleep(10 * time.Millisecond) {
		u.doorMu.Lock()
		n := u.inside
		u.doorMu.Unlock()
		if n == 0 {
			return true
		}
		if time.Now().After(end) {
			u.open()
			return false
		}
	}
}

func (u *Updater) open() {
	u.doorMu.Lock()
	if u.door != nil {
		close(u.door)
		u.door = nil
	}
	u.doorMu.Unlock()
}

// ---------- after it ----------

func readSwapResult(data string) *swapResult {
	var r swapResult
	b, err := os.ReadFile(resultPath(data))
	if err != nil || json.Unmarshal(b, &r) != nil {
		return nil
	}
	return &r
}

// settle looks at how the last update went, when Chimera starts.
func (u *Updater) settle() {
	data := realDir(u.app.dataDir)
	plan, err := readSwapPlan(planPath(data))
	res := readSwapResult(data)
	if err != nil {
		if fileExists(planPath(data)) {
			log.Printf("updates: %v", err)
			if finisherGone(data, 0) {
				_ = os.Remove(planPath(data))
			}
		}
		return
	}
	job := updateJob{order: plan.Order, built: plan.To}
	switch {
	case plan.To == u.stamp:
		log.Printf("updates: this Chimera took the place of the one built %s", plan.From)
		u.mu.Lock()
		u.note.Status = nil
		if !strings.HasPrefix(plan.Order, pressedHere) {
			u.note.Over = plan.Order
		}
		delete(u.note.Tries, plan.Order)
		u.st = UpdateStatus{}
		u.keepNoteLocked()
		u.mu.Unlock()
		u.tidy(plan, plan.pace.Keep) // the one before stays beside it for a while
	case res != nil && res.ID == plan.ID && !res.OK:
		log.Printf("updates: the Chimera built %s didn't take this one's place: %s", plan.To, res.Why)
		u.mu.Lock()
		backs := map[string]int{plan.To: u.note.Backs[plan.To] + 1} // (an older build's don't matter any more)
		u.note.Backs = backs
		u.mu.Unlock()
		u.over(job, UpdateStatus{State: updFailed, Error: sentence(res.Why)})
		u.tidy(plan, 0)
	case !finisherGone(data, 0):
		// It's being put in place, and somebody opened this one meanwhile, or it goes back just now.
		go func() {
			if finisherGone(data, 5*time.Minute) {
				u.settle()
			}
		}()
	default:
		// Both parts of the finisher were ended, or the power went. A whole Chimera is in place, and it's
		// this one.
		log.Printf("updates: the update to the Chimera built %s was cut off", plan.To)
		plan.clear()
		if strings.HasPrefix(plan.Order, pressedHere) {
			u.over(job, UpdateStatus{State: updFailed, Error: "it was cut off before it was done."})
		} // (the host's order still stands, and starts it again)
	}
}

// watched says whether this is a new build that the finisher still looks at: the one before may yet come back.
func (u *Updater) watched() bool {
	data := realDir(u.app.dataDir)
	plan, err := readSwapPlan(planPath(data))
	return err == nil && plan.To == u.stamp && !finisherGone(data, 0)
}

// tidy clears an update's folder away after a while, once the finisher is through with it.
func (u *Updater) tidy(plan *swapPlan, after time.Duration) {
	go func() {
		for t := time.After(after); ; t = time.After(10 * time.Second) {
			select {
			case <-t:
			case <-u.app.quit:
				return
			}
			if finisherGone(plan.Data, 0) {
				break
			}
		}
		plan.clear()
		if r := readSwapResult(plan.Data); r != nil && r.ID == plan.ID {
			_ = os.Remove(resultPath(plan.Data))
		}
	}()
}

// sweepStages clears away what earlier updates of this data folder left beside the app, but for the last one's:
// a finisher that was ended can't do that itself.
func (u *Updater) sweepStages() {
	own := u.runs()
	if own.Place == "" || own.Why != "" {
		return
	}
	but := ""
	if p, err := readSwapPlan(planPath(realDir(u.app.dataDir))); err == nil {
		but = p.ID
	}
	dir := filepath.Dir(own.Place)
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !e.IsDir() || !stageRe.MatchString(e.Name()) {
			continue
		}
		stage := filepath.Join(dir, e.Name())
		if id, data := stageMark(stage); id != but && id != "" && strings.HasSuffix(e.Name(), id) && data == dataMark(u.app.dataDir) {
			_ = os.RemoveAll(stage)
		}
	}
}

// startAlone starts a program that goes on after this one, whatever ends with it.
func startAlone(make func() *exec.Cmd) (*exec.Cmd, error) {
	cmd := make()
	detach(cmd)
	if runtime.GOOS == "windows" {
		leaveJob(cmd)
		if cmd.Start() == nil {
			return cmd, nil
		}
		cmd = make() // it's in a job that lets nobody go, or in none
		detach(cmd)
	}
	return cmd, cmd.Start()
}
