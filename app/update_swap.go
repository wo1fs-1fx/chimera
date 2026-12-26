package main

// Putting a new build in the running one's place. Chimera can't do that to itself, so a copy of the
// new build does it (chimera --finish-update <plan>), started before Chimera quits and going on after:
// it waits until the old one has ended, puts the new one where it was, starts it the way the old one
// ran, and waits for it to answer. If it doesn't, or stops by itself soon after, the old one goes back
// and is started again.
//
// The new build lies ready in a folder beside the app, on the same disk, so that each step is a rename
// and there's no moment without a whole Chimera in its place. Every step is written down (plan.json)
// before it's taken, and can be taken again from wherever an earlier try was cut off: the finisher runs
// in two parts, and the one starts the other again if that dies halfway.
//
//	<beside the app>/.Chimera-update-<id>/
//	    new      the new build; after the swap it's gone from here
//	    old      the one before, until the new one has run for a while
//	    finish   the copy that does all this
//	    up, go   it's ready; Chimera quits now

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	planFormat = 1
	finishGoOn = "go-on" // the finisher's second part
	finishMost = 4       // how often that one is started again
)

// The steps of a plan.
const (
	stepReady  = "ready"  // nothing has stopped yet
	stepStop   = "stop"   // the old build is ending
	stepPlace  = "place"  // the new one goes where it was
	stepStart  = "start"  // and is started
	stepProve  = "prove"  // it answers; it's watched for a while
	stepBack   = "back"   // it didn't: the old one goes back
	stepReturn = "return" // and is started
	stepDone   = "done"   // over, one way or the other
)

// updateTimes is how long the finisher gives each step. (CHIMERA_TEST_UPDATE_SECONDS makes them short,
// for tests/updates.)
type updateTimes struct {
	Stop  time.Duration // for the old one to end
	Up    time.Duration // for the new one to answer
	Prove time.Duration // how long it's watched after that
	Away  time.Duration // how long it may be gone in that time
	End   time.Duration // for a new one that's no good to end by itself
	Keep  time.Duration // how long the old build stays beside the new one
}

func updatePace() updateTimes {
	if s, err := strconv.ParseFloat(os.Getenv("CHIMERA_TEST_UPDATE_SECONDS"), 64); err == nil && s > 0 {
		d := time.Duration(s * float64(time.Second))
		return updateTimes{Stop: 30 * time.Second, Up: d, Prove: d, Away: d / 2, End: 2 * time.Second, Keep: 3 * d}
	}
	return updateTimes{Stop: 2 * time.Minute, Up: 90 * time.Second, Prove: 3 * time.Minute, Away: 45 * time.Second, End: 10 * time.Second, Keep: 10 * time.Minute}
}

// planBuild tells one of the two builds by its program.
type planBuild struct {
	Program string `json:"program,omitempty"` // in a Mac app: Contents/MacOS/chimera
	Sum     string `json:"sum"`
}

type swapPlan struct {
	Format  int       `json:"format"`
	ID      string    `json:"id"`
	Order   string    `json:"order,omitempty"`
	From    string    `json:"from"` // the build stamps
	To      string    `json:"to"`
	Version string    `json:"version"`
	At      time.Time `json:"at"`

	Data  string    `json:"data"` // the data folder
	Port  int       `json:"port"` // where the interface was
	Place string    `json:"place"`
	Stage string    `json:"stage"`
	Old   planBuild `json:"old"`
	New   planBuild `json:"new"`

	How    string   `json:"how"` // how Chimera runs here (ownPlace)
	Unit   string   `json:"unit,omitempty"`
	Args   []string `json:"args,omitempty"`
	Dir    string   `json:"dir,omitempty"`
	PID    int      `json:"pid"`              // Chimera's program
	Window int      `json:"window,omitempty"` // and its window's, on a Mac

	Lending bool `json:"lending"`
	Hidden  bool `json:"hidden,omitempty"` // its window was put away
	Behind  bool `json:"behind,omitempty"` // or open behind others
	Full    bool `json:"full,omitempty"`   // or it filled the screen

	Step   string `json:"step"`
	Why    string `json:"why,omitempty"`    // what went wrong with the new one
	Child  int    `json:"child,omitempty"`  // the program it started, when it started one itself
	Others []int  `json:"others,omitempty"` // programs of the same app that aren't its business: a copy on another folder
	Ran    bool   `json:"ran,omitempty"`    // the new build got as far as being started

	file string
	pace updateTimes
}

// swapResult is how it went, for the Chimera that runs after it.
type swapResult struct {
	ID    string    `json:"id"`
	Order string    `json:"order,omitempty"`
	From  string    `json:"from"`
	To    string    `json:"to"`
	OK    bool      `json:"ok"`
	Why   string    `json:"why,omitempty"`
	At    time.Time `json:"at"`
}

func planPath(dataDir string) string      { return filepath.Join(dataDir, "updates", "plan.json") }
func resultPath(dataDir string) string    { return filepath.Join(dataDir, "updates", "result.json") }
func finishLock(dataDir string) string    { return filepath.Join(dataDir, "updates", "finish.lock") }
func (p *swapPlan) in(name string) string { return filepath.Join(p.Stage, name) }

// build is a build's place in the stage folder: with the ending Windows wants for a program.
func (p *swapPlan) build(name string) string { return p.in(name + programExt(p.Place)) }

func programExt(place string) string {
	if strings.EqualFold(filepath.Ext(place), ".exe") {
		return ".exe"
	}
	return ""
}

func readSwapPlan(file string) (*swapPlan, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	p := &swapPlan{file: file, pace: updatePace()}
	if err := json.Unmarshal(b, p); err != nil {
		return nil, fmt.Errorf("the update's plan can't be read: %w", err)
	}
	if p.Format != planFormat || p.Place == "" || p.New.Sum == "" || p.Old.Sum == "" || !p.stageOK() {
		return nil, errors.New("the update's plan isn't one this Chimera can follow")
	}
	return p, nil
}

var stageRe = regexp.MustCompile(`^\.Chimera-update-[0-9a-f]{12}$`)

// stageOK says the plan's folder is one an update made, beside what it replaces: it's cleared away in
// the end, so it had better be.
func (p *swapPlan) stageOK() bool {
	return stageRe.MatchString(filepath.Base(p.Stage)) && filepath.Dir(p.Stage) == filepath.Dir(p.Place) && filepath.Base(p.Stage) == ".Chimera-update-"+p.ID
}

func (p *swapPlan) save() error {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return writeSynced(p.file, b)
}

// writeSynced is writeFileAtomic for what has to be right after the power went.
func writeSynced(file string, b []byte) error {
	tmp := file + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	return stubborn(func() error { return os.Rename(tmp, file) })
}

func (p *swapPlan) to(step string) error {
	p.Step = step
	return p.save()
}

// clear takes the stage folder and the plan away. The folder has to be one of ours, whatever the plan
// says; and the plan that's written down may be a later update's by now.
func (p *swapPlan) clear() {
	if id, _ := stageMark(p.Stage); p.stageOK() && id == p.ID {
		_ = os.RemoveAll(p.Stage)
	}
	if now, err := readSwapPlan(p.file); err != nil || now.ID == p.ID {
		_ = os.Remove(p.file)
	}
}

// stageMark is what's written in a stage folder: the plan's id, and whose Chimera made it (dataMark).
func stageMark(stage string) (id, data string) {
	b, err := os.ReadFile(filepath.Join(stage, "id"))
	if err != nil {
		return "", ""
	}
	id, data, _ = strings.Cut(strings.TrimSpace(string(b)), " ")
	return id, data
}

// ---------- the two builds ----------

// at says which build lies somewhere: "new", "old", "" (nothing), or "other".
func (p *swapPlan) at(where string) string {
	if _, err := os.Lstat(where); errors.Is(err, os.ErrNotExist) {
		return ""
	}
	for name, b := range map[string]planBuild{"new": p.New, "old": p.Old} {
		file := where
		if b.Program != "" {
			file = filepath.Join(where, filepath.FromSlash(b.Program))
		}
		if fileSum(file) == b.Sum {
			return name
		}
	}
	return "other"
}

// putNew puts the new build in Chimera's place and keeps the one before beside it.
func (p *swapPlan) putNew() error {
	fresh, aside := p.build("new"), p.build("old")
	switch p.at(p.Place) {
	case "new": // an earlier try got this far
	case "old":
		if p.at(fresh) != "new" {
			return errors.New("the new build isn't there any more")
		}
		if err := replaceWith(p.Place, fresh, aside); err != nil {
			return fmt.Errorf("the new build couldn't be put in its place: %w", err)
		}
	case "": // between two renames
		if p.at(fresh) != "new" {
			return errors.New("the new build isn't there any more")
		}
		if err := os.Rename(fresh, p.Place); err != nil {
			return fmt.Errorf("the new build couldn't be put in its place: %w", err)
		}
	default:
		return errors.New("something else was put in Chimera's place meanwhile")
	}
	if p.at(fresh) == "old" && p.at(aside) == "" { // the two were exchanged
		_ = os.Rename(fresh, aside)
	}
	return nil
}

// putBack puts the build before in its place again. Something that somebody else has put there
// meanwhile stays.
func (p *swapPlan) putBack() error {
	aside := p.build("old")
	if p.at(aside) != "old" && p.at(p.build("new")) == "old" { // exchanged, and cut off there
		aside = p.build("new")
	}
	switch now := p.at(p.Place); now {
	case "new", "":
		if p.at(aside) != "old" {
			return errors.New("the build before isn't there any more")
		}
		if now == "" {
			return os.Rename(aside, p.Place)
		}
		if err := replaceWith(p.Place, aside, p.build("bad")); err != nil {
			return err
		}
	}
	if p.at(p.build("old")) == "new" { // the two were exchanged
		_ = os.Rename(p.build("old"), p.build("bad"))
	}
	return nil
}

// replaceWith puts what lies at fresh where place is, and place at aside or (exchanged) at fresh: in one
// step where the disk can, so that whatever happens a whole Chimera is there.
func replaceWith(place, fresh, aside string) error {
	fi, err := os.Lstat(place)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		if exchange(place, fresh) == nil {
			return nil
		}
		return twoSteps(place, fresh, aside) // a disk that can't
	}
	// One file: a second name for the old one, or a copy, and then the new one over it.
	_ = os.Remove(aside)
	if os.Link(place, aside) != nil {
		if err := copyFileMode(place, aside, fi.Mode().Perm()); err != nil {
			return err
		}
	}
	return stubborn(func() error {
		err := rename(fresh, place)
		// Windows puts nothing over a program that runs: somebody has just opened Chimera again, and that one waits
		// (claimFolder). It can be given another name, though.
		if err != nil && twoSteps(place, fresh, aside+".was") == nil {
			return nil
		}
		return err
	})
}

// twoSteps moves what lies at place aside, and then fresh there. (putNew and putBack go on from between the two.)
func twoSteps(place, fresh, aside string) error {
	_ = os.RemoveAll(aside)
	if err := rename(place, aside); err != nil {
		return err
	}
	if err := rename(fresh, place); err != nil {
		return errors.Join(err, rename(aside, place))
	}
	return nil
}

// rename is os.Rename. (Tests stand in a disk that doesn't let everything be replaced.)
var rename = os.Rename

// exchange is exchangeFiles. (Tests stand in a disk that can't.)
var exchange = exchangeFiles

func copyFileMode(from, to string, mode os.FileMode) error {
	r, err := os.Open(from)
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, r)
	return errors.Join(err, w.Sync(), w.Close())
}

// stubborn tries something again for a while on Windows, where a program that has just ended, or a
// virus scanner that reads it, can hold a file a little longer.
func stubborn(do func() error) error {
	err := do()
	for i := 0; i < 40 && err != nil && holdsOpen; i++ {
		time.Sleep(500 * time.Millisecond)
		err = do()
	}
	return err
}

// ---------- the finisher ----------

// runFinishUpdate is chimera --finish-update <plan>. Its first part only starts the second, again if it
// has to: Chimera isn't running while this goes on, and nobody else would bring it back.
func runFinishUpdate(file string, second bool) int {
	p, err := readSwapPlan(file)
	if err != nil {
		return 1
	}
	if f, err := os.OpenFile(filepath.Join(p.Data, "chimera.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		log.SetOutput(f)
		log.SetFlags(log.LstdFlags | log.Lmsgprefix)
		log.SetPrefix("update: ")
	}
	if second {
		p.finish()
		return 0
	}
	exe, err := os.Executable()
	if err != nil {
		return 1
	}
	for i := 0; i < finishMost; i++ {
		cmd := exec.Command(exe, "--finish-update", file, finishGoOn)
		hideWindow(cmd)
		err := cmd.Run()
		if err == nil {
			return 0
		}
		log.Printf("the part that puts the new build in place stopped (%v); starting it again", err)
		time.Sleep(300 * time.Millisecond)
	}
	// Nothing helps. A Chimera has to run all the same: the one before, unless the new one is up already.
	if p, err = readSwapPlan(file); err == nil && !slices.Contains([]string{stepReady, stepProve, stepDone}, p.Step) {
		p.Why = firstOf(p.Why, "what puts the new build in its place stopped again and again")
		_ = p.to(stepBack)
		p.finish()
	}
	return 1
}

// finish takes the plan's steps from where it stands.
func (p *swapPlan) finish() {
	unlock, ok := lockFolder(finishLock(p.Data))
	for i := 0; !ok && i < 40; i++ { // (one that only looks whether there's a finisher holds it for a moment)
		time.Sleep(50 * time.Millisecond)
		unlock, ok = lockFolder(finishLock(p.Data))
	}
	if !ok {
		return // another one is at it
	}
	defer unlock()
	for {
		var next string
		switch p.Step {
		case stepReady:
			if !p.waitGo() {
				return // Chimera went on instead, or is gone: it clears this away itself
			}
			_ = os.Remove(p.in("up")) // Chimera quits once it's gone
			next = stepStop
		case stepStop:
			next = stepPlace
			if err := p.waitStopped(); err != nil { // it goes on running, and hears of it
				p.Why, next = err.Error(), stepDone
				p.result(false)
			}
		case stepPlace:
			next = stepStart
			if err := p.locked(p.putNew); err != nil {
				p.Why, next = err.Error(), stepBack
			}
			p.Ran = next == stepStart
		case stepStart:
			next = stepProve
			if err := p.bringUp(p.To, p.pace.Up); err != nil {
				p.Why, next = "the new build "+err.Error(), stepBack
			} else {
				log.Printf("the new Chimera (built %s) is up", p.To)
				p.result(true)
			}
		case stepProve:
			next = stepDone
			if why := p.prove(); why != "" {
				p.Why, next = "the new build "+why, stepBack
			} else {
				_ = os.Remove(windowLeftIn(p.Data)) // its window has that
				_ = os.Remove(besideLeftIn(p.Data)) // and opened those
			}
		case stepBack:
			log.Printf("going back to the Chimera built %s: %s", p.From, p.Why)
			if p.Ran { // else whatever runs there isn't the new one
				p.stopNew()
			}
			p.Child = 0
			if err := p.locked(p.putBack); err != nil {
				log.Printf("the build before couldn't be put back: %v", err)
			}
			next = stepReturn
		case stepReturn:
			p.result(false)
			if err := p.bringUp(p.From, p.pace.Up); err != nil {
				log.Printf("the Chimera built %s %v", p.From, err)
			} else {
				log.Print("a Chimera runs again")
			}
			next = stepDone
		default:
			return
		}
		// A step that can't be written down (the disk is full) is taken all the same: Chimera has to come
		// back, and any step can be taken twice.
		if err := p.to(next); err != nil {
			log.Printf("%v", err)
		}
	}
}

// waitGo says it's there and waits for Chimera to quit: false when it didn't come to that.
func (p *swapPlan) waitGo() bool {
	if err := os.WriteFile(p.in("up"), []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
		log.Printf("%v", err)
		return false
	}
	for end := time.Now().Add(5 * time.Minute); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if fileExists(p.in("go")) {
			return true
		}
		if !fileExists(p.file) || !pidAlive(p.PID) {
			return false
		}
	}
	return false
}

// takenOver waits, in the Chimera that's about to quit, until the finisher has heard that: it takes its "up" away
// and writes down that it goes on (one of the two will do: a disk can be full). False when there's no finisher any
// more: then Chimera stays, since nobody would bring it back.
func (p *swapPlan) takenOver() bool {
	var gone time.Time
	for ; ; time.Sleep(20 * time.Millisecond) {
		if now, err := readSwapPlan(p.file); !fileExists(p.in("up")) || err == nil && now.ID == p.ID && now.Step != stepReady {
			return true
		}
		switch {
		case !finisherGone(p.Data, 0):
			gone = time.Time{}
		case gone.IsZero():
			gone = time.Now()
		case time.Since(gone) > 2*time.Second: // (its first part starts the second again much sooner)
			return false
		}
	}
}

// waitStopped waits for the old Chimera to end, and its window with it. It stops its engines on the way,
// which can take most of a minute; one that hangs there is ended. A service is stopped by systemd: when
// that won't, nothing else is done.
func (p *swapPlan) waitStopped() error {
	if p.How == runsAsUnit {
		ctx, cancel := context.WithTimeout(context.Background(), p.pace.Stop)
		defer cancel()
		if out, err := exec.CommandContext(ctx, "systemctl", "--user", "stop", p.Unit).CombinedOutput(); err != nil && pidAlive(p.PID) {
			return fmt.Errorf("systemctl --user stop %s: %v %s", p.Unit, err, strings.TrimSpace(string(out)))
		}
	}
	if !waitGone(p.PID, p.pace.Stop) {
		log.Print("the Chimera that ran took too long to stop; ending it")
		endProcess(p.PID, true)
		waitGone(p.PID, 10*time.Second)
	}
	if p.Window > 0 && !waitGone(p.Window, 20*time.Second) {
		endProcess(p.Window, false)
		if !waitGone(p.Window, 10*time.Second) {
			endProcess(p.Window, true)
			waitGone(p.Window, 5*time.Second)
		}
	}
	return nil
}

func waitGone(pid int, most time.Duration) bool {
	for end := time.Now().Add(most); ; time.Sleep(50 * time.Millisecond) {
		if pid <= 0 || !pidAlive(pid) {
			return true
		}
		if time.Now().After(end) {
			return false
		}
	}
}

// locked does something while no Chimera can start on the data folder (instance.go): one that's opened
// just now waits, and then finds the new build in its place.
func (p *swapPlan) locked(do func() error) error {
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if unlock, ok := lockFolder(runLockPath(p.Data)); ok {
			defer unlock()
			return do()
		}
		if time.Now().After(end) {
			return errors.New("another Chimera runs on the same folder")
		}
	}
}

// bringUp starts the Chimera that's in place now, the way it ran, and waits until the build made at
// stamp answers. Its error goes on from "the new build".
func (p *swapPlan) bringUp(stamp string, most time.Duration) error {
	up := func() bool {
		c, ok := findRunning(p.Data, p.Port)
		// (Going back, whatever else somebody has put in its place is as good.)
		return ok && !c.Ending && (c.Built == stamp || stamp == p.From && c.Built != p.To)
	}
	if up() {
		return nil // an earlier try started it, or somebody did
	}
	var ended <-chan struct{}
	logged, _ := os.Stat(p.windowLog())
	if p.Child == 0 || !pidAlive(p.Child) {
		saveResume(p.Data, resumeState{Why: "update", From: p.From, Lending: p.Lending, Hidden: p.Hidden, Behind: p.Behind, Full: p.Full})
		var err error
		if ended, err = p.start(); err != nil {
			return fmt.Errorf("couldn't be started: %w", err)
		}
		_ = p.save() // (which process it is)
	}
	var over time.Time
	fell := p.unitFalls()
	for end := time.Now().Add(most); time.Now().Before(end); time.Sleep(150 * time.Millisecond) {
		if up() {
			return nil
		}
		select {
		case <-ended:
			ended, over = nil, time.Now()
		default:
		}
		if !over.IsZero() && time.Since(over) > 3*time.Second || p.How == runsAsApp && p.crashes(logged) >= 3 || fell() {
			return errors.New("stopped as soon as it was started")
		}
	}
	return fmt.Errorf("didn't answer within %s", fmtSecs(most.Seconds()))
}

func (p *swapPlan) windowLog() string { return filepath.Join(p.Data, "window.log") }

// crashes is how often a Mac app's program has stopped by itself since its log was as it's given: the window
// starts it, again and again when it crashes, and says so there (Program.swift).
func (p *swapPlan) crashes(before os.FileInfo) int {
	f, err := os.Open(p.windowLog())
	if err != nil {
		return 0
	}
	defer f.Close()
	if now, err := f.Stat(); err == nil && before != nil && before.Size() <= now.Size() { // else it was begun anew
		_, _ = f.Seek(before.Size(), io.SeekStart)
	}
	b, _ := io.ReadAll(io.LimitReader(f, 1<<20))
	return strings.Count(string(b), ", by itself)")
}

// unitFalls gives what looks, once a second, at whether systemd has given the service up that was just
// started, or starts it again and again.
func (p *swapPlan) unitFalls() func() bool {
	first, asked := -1, time.Now()
	return func() bool {
		if p.How != runsAsUnit || time.Since(asked) < time.Second {
			return false
		}
		asked = time.Now()
		out, err := exec.Command("systemctl", "--user", "show", "-p", "ActiveState", "-p", "NRestarts", p.Unit).Output()
		if err != nil {
			return false // it doesn't say: then only the clock counts
		}
		var state string
		restarts := 0
		for _, l := range strings.Split(string(out), "\n") {
			switch k, v, _ := strings.Cut(strings.TrimSpace(l), "="); k {
			case "ActiveState":
				state = v
			case "NRestarts":
				restarts, _ = strconv.Atoi(v)
			}
		}
		if first < 0 {
			first = restarts
		}
		return state == "failed" || state == "inactive" || restarts-first >= 3
	}
}

// macOpen opens a Mac's apps, and openPause is how long it's left before it's asked again. (Tests stand in others.)
var (
	macOpen   = "/usr/bin/open"
	openPause = time.Second
)

// start starts Chimera: ended closes when the program does, for one that's started from here.
func (p *swapPlan) start() (ended <-chan struct{}, err error) {
	p.Child = 0
	args := p.Args
	switch p.How {
	case runsAsUnit:
		for i := 0; ; i++ {
			// (After a build that crashed at every start, systemd wouldn't start any for a while.)
			_ = exec.Command("systemctl", "--user", "reset-failed", p.Unit).Run()
			out, err := exec.Command("systemctl", "--user", "start", p.Unit).CombinedOutput()
			if err == nil {
				return nil, nil
			}
			if i == 10 {
				return nil, fmt.Errorf("systemctl --user start %s: %v %s", p.Unit, err, strings.TrimSpace(string(out)))
			}
			time.Sleep(time.Second)
		}
	case runsAsApp:
		p.Others = programsIn(p.Place)
		for i := 0; i <= 10; i++ {
			out, err := exec.Command(macOpen, p.openArgs()...).CombinedOutput()
			if err == nil {
				return nil, nil
			}
			if i == 10 && p.Step != stepReturn {
				return nil, fmt.Errorf("%v %s", err, strings.TrimSpace(string(out)))
			}
			time.Sleep(openPause)
		}
		// macOS won't open the build before either: better that one without a window than none.
		log.Printf("macOS doesn't open %s; starting its program without a window", p.Place)
		args = append([]string{"--no-open"}, args...)
	}
	program := p.Place
	if b := p.placed(); b.Program != "" {
		program = filepath.Join(p.Place, filepath.FromSlash(b.Program))
	}
	cmd := exec.Command(program, args...)
	if fi, err := os.Stat(p.Dir); err == nil && fi.IsDir() {
		cmd.Dir = p.Dir
	}
	detach(cmd)
	if err := stubborn(cmd.Start); err != nil {
		return nil, err
	}
	p.Child = cmd.Process.Pid
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	return done, nil
}

// openArgs has Launch Services start the app as when its icon is clicked: what macOS asks the person about is
// then about Chimera, not about this. It comes to the front only where it was.
func (p *swapPlan) openArgs() []string {
	args := []string{"-n", p.Place}
	if p.Hidden || p.Behind {
		args = append([]string{"-g"}, args...)
	}
	if len(p.Args) > 0 {
		args = append(append(args, "--args"), p.Args...)
	}
	return args
}

// placed is the build that's in place now.
func (p *swapPlan) placed() planBuild {
	if p.at(p.Place) == "old" {
		return p.Old
	}
	return p.New
}

// prove watches the new build for a while after it came up: "" when it goes on running. One that its
// person quits, or that another build takes the place of, has done well enough.
func (p *swapPlan) prove() string {
	falls, seen, last := 0, 0, time.Now()
	for end := time.Now().Add(p.pace.Prove); time.Now().Before(end); time.Sleep(min(5*time.Second, p.pace.Prove/10)) {
		c, ok := findRunning(p.Data, p.Port)
		if ok {
			if seen != 0 && c.PID != seen {
				if falls++; falls >= 3 {
					return "stopped by itself again and again"
				}
			}
			seen, last = c.PID, time.Now()
			continue
		}
		if r, ok := readRunFile(p.Data); ok && r.Ended != "" {
			return ""
		}
		if time.Since(last) > p.pace.Away {
			return "stopped by itself soon after it was started"
		}
	}
	return ""
}

// stopNew ends the new build, whatever it's doing.
func (p *swapPlan) stopNew() {
	if p.How == runsAsUnit {
		_ = exec.Command("systemctl", "--user", "stop", p.Unit).Run()
	}
	mine := func() []int { // its window starts the program again when that stops by itself, so both go
		if p.How != runsAsApp {
			return nil
		}
		return slices.DeleteFunc(programsIn(p.Place), func(pid int) bool { return slices.Contains(p.Others, pid) })
	}
	pids := []int{p.Child}
	if c, ok := findRunning(p.Data, p.Port); ok && c.Built == p.To {
		pids = append(pids, c.PID)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = localCall(ctx, c.Port, "POST", "/api/quit", map[string]string{"why": "update"}, nil)
		cancel()
		waitGone(c.PID, 30*time.Second)
	}
	pids = append(mine(), pids...)
	for _, force := range []bool{false, true} {
		for _, pid := range pids {
			if pid > 0 && pidAlive(pid) {
				endProcess(pid, force)
			}
		}
		for _, pid := range pids {
			waitGone(pid, p.pace.End)
		}
		pids = append(pids, mine()...) // one it started meanwhile
	}
}

func (p *swapPlan) result(ok bool) {
	r := swapResult{ID: p.ID, Order: p.Order, From: p.From, To: p.To, OK: ok, At: time.Now()}
	if !ok {
		r.Why = firstOf(p.Why, "the new build didn't come up")
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err == nil {
		err = writeSynced(resultPath(p.Data), b)
	}
	if err != nil {
		log.Printf("result.json: %v", err)
	}
}
