package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestStandInChimera is no test: it's the Chimera that these tests put in place and start (playChimera). Its
// environment says how it behaves and when it was built.
func TestStandInChimera(t *testing.T) {
	how, stamp, _ := strings.Cut(os.Getenv("CHIMERA_STANDIN"), " ")
	if how == "" {
		t.Skip("the tests of the swap start it")
	}
	var data string
	var port int
	args := os.Args[slices.Index(os.Args, "--")+1:]
	for i, a := range args {
		switch a {
		case "--data-dir":
			data = args[i+1]
		case "--ui-port":
			fmt.Sscan(args[i+1], &port)
		}
	}
	started, _ := os.OpenFile(filepath.Join(data, "started"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	fmt.Fprintln(started, how, stamp, strings.Join(args, " "))
	started.Close()
	switch how {
	case "crash":
		os.Exit(3)
	case "hang":
		_ = os.WriteFile(filepath.Join(data, "hangs"), []byte(strconv.Itoa(os.Getpid())), 0o644)
		signal.Ignore(syscall.SIGTERM)
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, ok := lockFolder(runLockPath(data)); ok {
			break
		}
		if time.Now().After(end) {
			os.Exit(5)
		}
	}
	if r := takeResume(data); r != nil {
		b, _ := json.Marshal(r)
		_ = os.WriteFile(filepath.Join(data, "resumed."+updateName(stamp)), b, 0o644)
	}
	run := runFile{PID: os.Getpid(), Port: port, Version: Version, Built: stamp, Started: time.Now()}
	writeRunFile(data, run)
	end := func(why string) {
		run.Ended = why
		writeRunFile(data, run)
		os.Exit(0)
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM)
	go func() { <-sig; end("signal") }()
	if how == "falls" {
		time.AfterFunc(300*time.Millisecond, func() { os.Exit(4) })
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, pingView{App: "chimera", Version: Version, Built: stamp, PID: os.Getpid(), Data: dataMark(data)})
	})
	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]bool{"ok": true})
		go func() { time.Sleep(20 * time.Millisecond); end("asked") }()
	})
	_ = http.ListenAndServe(fmt.Sprintf("127.0.0.1:%d", port), mux)
	os.Exit(6)
}

// playChimera is a program that behaves as TestStandInChimera does.
func playChimera(t *testing.T, how, stamp string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("#!/bin/sh\n[ \"$1\" = --version ] && echo chimera "+Version+" built %s && exit\nCHIMERA_STANDIN='%s %s' exec '%s' -test.run='^TestStandInChimera$' -- \"$@\"\n", stamp, how, stamp, exe)
}

// swapRig is an old Chimera that runs, and a new one that lies ready beside it.
type swapRig struct {
	*swapPlan
	t    *testing.T
	app  bool
	done chan bool
}

func newSwapRig(t *testing.T, app bool, old, fresh string) *swapRig {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("its stand-in programs are shell scripts")
	}
	dir, data := realDir(t.TempDir()), realDir(t.TempDir())
	_ = os.Mkdir(filepath.Join(data, "updates"), 0o755)
	p := &swapPlan{Format: planFormat, ID: randomID(6), Order: "o1", From: stampA, To: stampB, Version: Version, At: time.Now(),
		Data: data, Port: freePorts(t, uiPortTries), Place: filepath.Join(dir, "chimera"), How: runsPlain, Dir: dir,
		Lending: true, Hidden: true, Step: stepReady, file: planPath(data),
		pace: updateTimes{Stop: 5 * time.Second, Up: 25 * time.Second, Prove: time.Second, Away: 400 * time.Millisecond, End: 500 * time.Millisecond}}
	inside := ""
	if app {
		p.Place, inside = filepath.Join(dir, "Chimera Test.app"), "Contents/MacOS/chimera"
	}
	p.Stage = filepath.Join(dir, ".Chimera-update-"+p.ID)
	p.Args = []string{"--no-open", "--ui-port", fmt.Sprint(p.Port), "--data-dir", data}
	put := func(where, body string) planBuild {
		file := filepath.Join(where, filepath.FromSlash(inside))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		writeScript(t, file, body)
		return planBuild{Program: inside, Sum: sumOf([]byte(body))}
	}
	if err := os.Mkdir(p.Stage, 0o700); err != nil {
		t.Fatal(err)
	}
	p.Old, p.New = put(p.Place, old), put(p.build("new"), fresh)
	if err := os.WriteFile(p.in("id"), []byte(p.ID+" "+dataMark(data)), 0o600); err != nil {
		t.Fatal(err)
	}
	r := &swapRig{swapPlan: p, t: t, app: app}
	t.Cleanup(func() {
		if r.done != nil {
			<-r.done
		}
		if c, ok := findRunning(p.Data, p.Port); ok {
			endProcess(c.PID, true)
		}
	})
	return r
}

// runs starts what's in place, as the person did.
func (r *swapRig) runs(stamp string) {
	r.t.Helper()
	cmd := exec.Command(filepath.Join(r.Place, filepath.FromSlash(r.Old.Program)), r.Args...)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		r.t.Fatal(err)
	}
	go func() { _ = cmd.Wait() }()
	eventually(r.t, "the Chimera built "+stamp, func() bool { return r.running() == stamp })
	r.PID = cmd.Process.Pid
}

func (r *swapRig) running() string {
	c, ok := findRunning(r.Data, r.Port)
	if !ok {
		return ""
	}
	return c.Built
}

// goes has the finisher take the plan up from where it stands, with Chimera quitting if it still runs.
func (r *swapRig) goes() {
	r.t.Helper()
	if err := r.save(); err != nil {
		r.t.Fatal(err)
	}
	r.done = make(chan bool, 1)
	ready := r.Step == stepReady
	go func() { r.finish(); r.done <- true }()
	if ready {
		eventually(r.t, "the finisher to be there", func() bool { return fileExists(r.in("up")) })
		if err := os.WriteFile(r.in("go"), nil, 0o600); err != nil {
			r.t.Fatal(err)
		}
		c, _ := findRunning(r.Data, r.Port)
		_ = localCall(r.t.Context(), c.Port, "POST", "/api/quit", nil, nil)
	}
}

func (r *swapRig) ends() *swapResult {
	r.t.Helper()
	select {
	case <-r.done:
		r.done = nil
	case <-time.After(time.Minute):
		r.t.Fatal("the finisher didn't end")
	}
	if p, err := readSwapPlan(r.file); err != nil || p.Step != stepDone {
		r.t.Fatalf("the plan ends at %+v, %v", p, err)
	}
	return readSwapResult(r.Data)
}

// is checks which build is in place, which one runs, and what lies in the stage folder.
func (r *swapRig) is(place, running, old string) {
	r.t.Helper()
	if got := r.at(r.Place); got != place {
		r.t.Errorf("in its place is %q, want %q", got, place)
	}
	eventually(r.t, "the Chimera built "+running, func() bool { return r.running() == running })
	if got := r.at(r.build("old")); got != old {
		r.t.Errorf("kept beside it: %q, want %q", got, old)
	}
}

func (r *swapRig) started() string {
	b, _ := os.ReadFile(filepath.Join(r.Data, "started"))
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		how, rest, _ := strings.Cut(l, " ")
		stamp, args, _ := strings.Cut(rest, " ")
		out = append(out, how+" "+map[string]string{stampA: "A", stampB: "B"}[stamp])
		if args != strings.Join(r.Args, " ") {
			r.t.Errorf("%s was started with %q", how, args)
		}
	}
	return strings.Join(out, ", ")
}

func TestTheNewBuildTakesTheOldOnesPlace(t *testing.T) {
	for name, app := range map[string]bool{"a program": false, "a Mac app": true} {
		t.Run(name, func(t *testing.T) {
			r := newSwapRig(t, app, playChimera(t, "good", stampA), playChimera(t, "good", stampB))
			r.runs(stampA)
			r.goes()
			eventually(t, "the new one", func() bool { return r.running() == stampB })
			eventually(t, "its result", func() bool { return readSwapResult(r.Data) != nil })
			if res := readSwapResult(r.Data); !res.OK || res.ID != r.ID || res.To != stampB || res.Order != "o1" {
				t.Errorf("the result while it's watched: %+v", res)
			}
			if res := r.ends(); !res.OK {
				t.Errorf("the result: %+v", res)
			}
			r.is("new", stampB, "old")
			if got := r.started(); got != "good A, good B" {
				t.Errorf("started: %s", got)
			}
			var note resumeState
			b, _ := os.ReadFile(filepath.Join(r.Data, "resumed."+updateName(stampB)))
			if json.Unmarshal(b, &note) != nil || note.Why != "update" || !note.Lending || !note.Hidden || note.From != stampA {
				t.Errorf("what the new one goes on with: %s", b)
			}
		})
	}
}

func TestABuildThatDoesntComeUpGoesBack(t *testing.T) {
	for _, c := range []struct{ how, says, started string }{
		{"crash", "stopped as soon as it was started", "good A, crash B, good A"},
		{"hang", "didn't answer within", "good A, hang B, good A"},
		{"falls", "stopped by itself soon after", "good A, falls B, good A"},
	} {
		t.Run(c.how, func(t *testing.T) {
			r := newSwapRig(t, c.how == "hang", playChimera(t, "good", stampA), playChimera(t, c.how, stampB))
			if c.how == "hang" {
				r.pace.Up = 3 * time.Second
			}
			r.runs(stampA)
			r.goes()
			res := r.ends()
			if res == nil || res.OK || !strings.Contains(res.Why, c.says) || res.From != stampA || res.To != stampB {
				t.Errorf("the result: %+v", res)
			}
			r.is("old", stampA, map[bool]string{true: "", false: ""}[r.app])
			if got := r.started(); got != c.started {
				t.Errorf("started: %s, want %s", got, c.started)
			}
			if b, err := os.ReadFile(filepath.Join(r.Data, "hangs")); err == nil {
				if pid, _ := strconv.Atoi(string(b)); pidAlive(pid) {
					t.Error("the new one runs on beside it")
				}
			}
			if !fileExists(filepath.Join(r.Data, "resumed."+updateName(stampA))) {
				t.Error("the old one wasn't told how it was")
			}
			if r.Child > 0 && r.running() == stampA {
				if c, _ := findRunning(r.Data, r.Port); c.PID != r.Child {
					t.Errorf("pid %d runs, and the plan says %d", c.PID, r.Child)
				}
			}
		})
	}
}

// Every way in which the power can go, or the finisher be ended, between two steps.
func TestTheSwapGoesOnFromWhereverItStopped(t *testing.T) {
	move := func(t *testing.T, from, to string) {
		t.Helper()
		if err := os.Rename(from, to); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name  string
		app   bool
		how   string // the new build
		step  string
		state func(t *testing.T, r *swapRig)
		ok    bool
	}{
		{"stopping, and Chimera has ended", false, "good", stepStop, func(*testing.T, *swapRig) {}, true},
		{"nothing moved yet", true, "good", stepPlace, func(*testing.T, *swapRig) {}, true},
		{"a second name for the old one", false, "good", stepPlace, func(t *testing.T, r *swapRig) {
			if err := os.Link(r.Place, r.build("old")); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"moved, and not written down", false, "good", stepPlace, func(t *testing.T, r *swapRig) {
			move(t, r.Place, r.build("old"))
			move(t, r.build("new"), r.Place)
		}, true},
		{"exchanged, and the old one still where the new one was", true, "good", stepPlace, func(t *testing.T, r *swapRig) {
			move(t, r.Place, r.build("x"))
			move(t, r.build("new"), r.Place)
			move(t, r.build("x"), r.build("new"))
		}, true},
		{"between two renames", true, "good", stepPlace, func(t *testing.T, r *swapRig) { move(t, r.Place, r.build("old")) }, true},
		{"in its place, not started", true, "good", stepStart, func(t *testing.T, r *swapRig) {
			move(t, r.Place, r.build("old"))
			move(t, r.build("new"), r.Place)
		}, true},
		{"started, and not written down", false, "good", stepStart, func(t *testing.T, r *swapRig) {
			move(t, r.Place, r.build("old"))
			move(t, r.build("new"), r.Place)
			r.runs(stampB)
		}, true},
		{"going back, not moved yet", true, "crash", stepBack, func(t *testing.T, r *swapRig) {
			move(t, r.Place, r.build("old"))
			move(t, r.build("new"), r.Place)
		}, false},
		{"going back, between two renames", true, "crash", stepBack, func(t *testing.T, r *swapRig) {
			move(t, r.Place, r.build("old"))
			move(t, r.build("new"), r.build("bad"))
		}, false},
		{"back, not started", false, "crash", stepReturn, func(*testing.T, *swapRig) {}, false},
		{"the new one is gone", true, "good", stepPlace, func(t *testing.T, r *swapRig) { _ = os.RemoveAll(r.build("new")) }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newSwapRig(t, c.app, playChimera(t, "good", stampA), playChimera(t, c.how, stampB))
			r.Why = map[bool]string{false: "it didn't come up"}[c.ok]
			c.state(t, r)
			r.Step = c.step
			r.goes()
			res := r.ends()
			if res == nil || res.OK != c.ok {
				t.Fatalf("the result: %+v", res)
			}
			if c.ok {
				r.is("new", stampB, "old")
				if got := r.started(); got != "good B" {
					t.Errorf("started: %s", got)
				}
			} else {
				r.is("old", stampA, "")
			}
		})
	}
}

// The power went while the new build was being tried, or its person restarted the computer: the finisher is gone,
// and the new build, however bad it is, starts it again as the first thing it does.
func TestABuildThatWasCutOffWhileItWasTriedIsWatchedAgain(t *testing.T) {
	was := buildStamp
	defer func() { buildStamp = was }()
	for _, c := range []struct {
		name, step, stamp, goesOn string
		there                     bool // its finisher is still at it
	}{
		{"put in place, and not written down", stepPlace, stampB, stepStart, false},
		{"being started", stepStart, stampB, stepStart, false},
		{"being watched", stepProve, stampB, stepStart, false},
		{"going back", stepBack, stampB, stepBack, false},
		{"its finisher is at it", stepStart, stampB, "", true},
		{"over", stepDone, stampB, "", false},
		{"not begun", stepReady, stampB, "", false},
		{"the build before", stepStart, stampA, "", false},
		{"another one, put there by hand", stepProve, stampC, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newSwapRig(t, false, "old", "new")
			said := filepath.Join(r.Data, "said")
			writeScript(t, r.build("finish"), "#!/bin/sh\necho \"$@\" > '"+said+"'\n")
			r.Step, r.Child, r.Others = c.step, 1, []int{1} // (numbers from before, which are other programs' by now)
			if err := r.save(); err != nil {
				t.Fatal(err)
			}
			if c.there {
				unlock, _ := lockFolder(finishLock(r.Data))
				defer unlock()
			}
			buildStamp = c.stamp
			takeUpUpdate(r.Data, false)
			now, err := readSwapPlan(r.file)
			if err != nil {
				t.Fatal(err)
			}
			if c.goesOn == "" {
				if time.Sleep(200 * time.Millisecond); fileExists(said) || now.Step != c.step || now.Child != 1 {
					t.Errorf("it was begun again: %+v", now)
				}
				return
			}
			eventually(t, "the finisher", func() bool { b, _ := os.ReadFile(said); return string(b) == "--finish-update "+r.file+"\n" })
			if now.Step != c.goesOn || now.Child != os.Getpid() || len(now.Others) > 0 || !now.Ran {
				t.Errorf("it goes on at %+v", now)
			}
		})
	}
}

func TestADiskThatCantExchangeTwoFolders(t *testing.T) {
	was := exchange
	defer func() { exchange = was }()
	exchange = func(a, b string) error { return syscall.ENOTSUP }
	r := newSwapRig(t, true, playChimera(t, "good", stampA), playChimera(t, "crash", stampB))
	r.runs(stampA)
	r.goes()
	if res := r.ends(); res.OK {
		t.Errorf("the result: %+v", res)
	}
	r.is("old", stampA, "")
	if got := r.started(); got != "good A, crash B, good A" {
		t.Errorf("started: %s", got)
	}
}

// A disk that filled up meanwhile: nothing can be written down any more, and Chimera comes back all the same.
func TestASwapGoesOnWhenNothingCanBeWrittenDown(t *testing.T) {
	for _, how := range []string{"good", "crash"} {
		t.Run(how, func(t *testing.T) {
			r := newSwapRig(t, true, playChimera(t, "good", stampA), playChimera(t, how, stampB))
			r.runs(stampA)
			updates := filepath.Dir(r.file)
			if err := r.save(); err != nil {
				t.Fatal(err)
			}
			_ = os.WriteFile(finishLock(r.Data), nil, 0o600)
			if err := os.Chmod(updates, 0o500); err != nil {
				t.Fatal(err)
			}
			defer os.Chmod(updates, 0o700)
			_ = os.WriteFile(r.in("go"), nil, 0o600)
			go func() { _ = localCall(t.Context(), r.Port, "POST", "/api/quit", nil, nil) }()
			r.finish()
			if how == "good" {
				r.is("new", stampB, "old")
			} else {
				r.is("old", stampA, "")
			}
		})
	}
}

func TestWhatSomebodyElsePutThereStays(t *testing.T) {
	r := newSwapRig(t, true, playChimera(t, "good", stampA), playChimera(t, "good", stampB))
	theirs := filepath.Join(r.Place, "Contents", "MacOS", "chimera")
	writeScript(t, theirs, playChimera(t, "good", stampC))
	r.Step = stepPlace
	r.goes()
	res := r.ends()
	if res.OK || !strings.Contains(res.Why, "something else was put in Chimera's place") {
		t.Errorf("the result: %+v", res)
	}
	if r.at(r.Place) != "other" || r.running() != stampC {
		t.Errorf("in its place is %q, and %q runs", r.at(r.Place), r.running())
	}
}

func TestTheFinisherDoesNothingUntilItsTold(t *testing.T) {
	r := newSwapRig(t, false, playChimera(t, "good", stampA), playChimera(t, "good", stampB))
	r.runs(stampA)
	if err := r.save(); err != nil {
		t.Fatal(err)
	}
	r.done = make(chan bool, 1)
	unlock, ok := lockFolder(finishLock(r.Data)) // a Chimera that looks whether there's one, at this very moment
	if !ok {
		t.Fatal("the lock")
	}
	time.AfterFunc(200*time.Millisecond, unlock)
	go func() { r.finish(); r.done <- true }()
	eventually(t, "the finisher to be there", func() bool { return fileExists(r.in("up")) })
	if finisherGone(r.Data, 0) {
		t.Error("nobody would know that it's there")
	}
	time.Sleep(100 * time.Millisecond)
	_ = os.Remove(r.file) // Chimera goes on after all
	<-r.done
	r.done = nil
	r.is("old", stampA, "")
	if readSwapResult(r.Data) != nil || !finisherGone(r.Data, 0) {
		t.Error("it did something")
	}
}

// On a Mac the window starts the program: its log says when that crashes.
// However badly it goes, a Chimera runs in the end.
func TestAChimeraRunsWhateverHappensToTheFinisher(t *testing.T) {
	at := log.Flags()
	defer func() { log.SetOutput(os.Stderr); log.SetFlags(at); log.SetPrefix("") }()
	r := newSwapRig(t, false, playChimera(t, "good", stampA), playChimera(t, "good", stampB))
	r.Step = stepPlace // Chimera has quit
	if err := r.save(); err != nil {
		t.Fatal(err)
	}
	// Its first part starts the second again and again, and that one stops each time: here it's this test's own
	// program, which knows no --finish-update.
	unlock, _ := lockFolder(runLockPath(r.Data)) // going back waits for this
	ends := make(chan int, 1)
	go func() { ends <- runFinishUpdate(r.file, false) }()
	eventually(t, "it's written down that it goes back", func() bool { p, err := readSwapPlan(r.file); return err == nil && p.Step == stepBack })
	unlock()
	if code := <-ends; code != 1 {
		t.Errorf("it ends with %d", code)
	}
	r.is("old", stampA, "")
	if res := readSwapResult(r.Data); res == nil || res.OK || !strings.Contains(res.Why, "stopped again and again") {
		t.Errorf("it says %+v", res)
	}
}

func TestAMacAppThatMacOSDoesntOpen(t *testing.T) {
	open, pause := macOpen, openPause
	macOpen, openPause = "/usr/bin/false", time.Millisecond
	defer func() { macOpen, openPause = open, pause }()
	r := newSwapRig(t, true, playChimera(t, "good", stampA), playChimera(t, "good", stampB))
	r.How = runsAsApp
	r.goes()
	if res := r.ends(); res == nil || res.OK || !strings.Contains(res.Why, "the new build couldn't be started") {
		t.Errorf("it says %+v", res)
	}
	r.is("old", stampA, "") // the one before, without its window
	b, _ := os.ReadFile(filepath.Join(r.Data, "started"))
	if want := "good " + stampA + " --no-open " + strings.Join(r.Args, " ") + "\n"; string(b) != want {
		t.Errorf("started: %q, want %q", b, want)
	}
}

// Clearing away what's left of an update, minutes after it, leaves the next one alone.
func TestClearingAnUpdateAwayLeavesTheNextOne(t *testing.T) {
	r := newSwapRig(t, false, "old", "new")
	next := *r.swapPlan
	next.ID = randomID(6)
	next.Stage = filepath.Join(filepath.Dir(r.Place), ".Chimera-update-"+next.ID)
	if err := errors.Join(os.Mkdir(next.Stage, 0o700), os.WriteFile(next.in("id"), []byte(next.ID+" "+dataMark(r.Data)), 0o600), next.save()); err != nil {
		t.Fatal(err)
	}
	r.clear()
	if fileExists(r.Stage) || !fileExists(next.Stage) || !fileExists(next.file) {
		t.Errorf("its own folder is there: %v; the next one's: %v, and its plan: %v", fileExists(r.Stage), fileExists(next.Stage), fileExists(next.file))
	}
	next.clear()
	if fileExists(next.Stage) || fileExists(next.file) {
		t.Error("the next one's stays for ever")
	}
}

func TestAMacAppThatCrashesAgainAndAgainIsNoticed(t *testing.T) {
	p := &swapPlan{Data: t.TempDir()}
	if p.crashes(nil) != 0 {
		t.Error("without a log")
	}
	say := func(lines ...string) {
		t.Helper()
		f, err := os.OpenFile(p.windowLog(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintln(f, strings.Join(lines, "\n"))
		f.Close()
	}
	const crash = "2026/12/22 21:59:54 Chimera's program ended (status 3, by itself)"
	say(crash, crash, crash) // the build before, last week
	before, err := os.Stat(p.windowLog())
	if err != nil || p.crashes(before) != 0 {
		t.Errorf("before it was started: %d, %v", p.crashes(before), err)
	}
	say("2026/12/22 22:00:00 started Chimera's program (pid 4)", crash, "2026/12/22 22:00:03 Chimera's program ended (status 0, update)", crash)
	if n := p.crashes(before); n != 2 {
		t.Errorf("counted %d", n)
	}
	_ = os.Remove(p.windowLog()) // begun anew: it was full
	say(crash)
	if n := p.crashes(before); n != 1 {
		t.Errorf("in a new log: %d", n)
	}
	// The words are the window's.
	swift, err := os.ReadFile("window/mac/Sources/Program.swift")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(swift), `", by itself"`) || !strings.Contains(string(swift), `ended (\(how)`) {
		t.Error("Program.swift says it in other words now")
	}
}

func TestAPlanLeadsNowhereElse(t *testing.T) {
	r := newSwapRig(t, true, "old", "new")
	good := *r.swapPlan
	if err := good.save(); err != nil {
		t.Fatal(err)
	}
	if _, err := readSwapPlan(good.file); err != nil {
		t.Fatal(err)
	}
	papers := filepath.Join(filepath.Dir(r.Place), "papers")
	_ = os.Mkdir(papers, 0o755)
	for name, change := range map[string]func(p *swapPlan){
		"another folder":           func(p *swapPlan) { p.Stage = papers },
		"another update's":         func(p *swapPlan) { p.ID = "0123456789ab" },
		"a folder somewhere else":  func(p *swapPlan) { p.Stage = filepath.Join(t.TempDir(), filepath.Base(p.Stage)) },
		"no place":                 func(p *swapPlan) { p.Place = "" },
		"no word of the old build": func(p *swapPlan) { p.Old.Sum = "" },
		"a later kind of plan":     func(p *swapPlan) { p.Format = 2 },
	} {
		p := good
		change(&p)
		if err := p.save(); err != nil {
			t.Fatal(err)
		}
		if _, err := readSwapPlan(p.file); err == nil {
			t.Errorf("%s: it would be followed", name)
		}
	}
	// And a folder without this plan's mark isn't cleared away.
	p := good
	_ = p.save()
	_ = os.WriteFile(p.in("id"), []byte("somebody else's"), 0o600)
	p.clear()
	if !fileExists(p.Stage) || fileExists(p.file) {
		t.Error("the folder went, or the plan stayed")
	}
	_ = os.WriteFile(p.in("id"), []byte(p.ID+" x"), 0o600)
	p.clear()
	if fileExists(p.Stage) || !fileExists(papers) || !fileExists(p.Place) {
		t.Error("clearing up")
	}
}

// A Mac app comes back as it was: in front only when its window was.
func TestAMacAppComesBackWhereItWas(t *testing.T) {
	p := &swapPlan{Place: "/Applications/Chimera.app"}
	for want, p := range map[string]*swapPlan{
		"-n /Applications/Chimera.app":                             p,
		"-g -n /Applications/Chimera.app":                          {Place: p.Place, Behind: true},
		"-g -n /Applications/Chimera.app --args --data-dir /tmp/x": {Place: p.Place, Hidden: true, Args: []string{"--data-dir", "/tmp/x"}},
	} {
		if got := strings.Join(p.openArgs(), " "); got != want {
			t.Errorf("open %s, want %s", got, want)
		}
	}
}

func TestHowChimeraWasStarted(t *testing.T) {
	got := ownArgs([]string{"--shell", "mac", "--data-dir", "/x y", "--again", "-ui-port=7000", "--shell=mac", "-psn_0_1", "--no-open"})
	if strings.Join(got, "|") != "--data-dir|/x y|-ui-port=7000|--no-open" {
		t.Errorf("its arguments: %q", got)
	}

	const show = "MainPID=%s\nFragmentPath=%s\n"
	for _, c := range []struct {
		name, cgroup, main, file string
		want                     ownPlace
	}{
		{"a service of the person's own", "0::/user.slice/user-1000.slice/user@1000.service/app.slice/chimera.service\n", "42", "/home/alex/.config/systemd/user/chimera.service", ownPlace{How: runsAsUnit, Unit: "chimera.service"}},
		{"with the older kind of groups", "12:pids:/x\n1:name=systemd:/user.slice/user-1000.slice/user@1000.service/chimera.service\n", "42", "/home/alex/.config/systemd/user/chimera.service", ownPlace{How: runsAsUnit, Unit: "chimera.service"}},
		{"a program in a terminal", "0::/user.slice/user-1000.slice/user@1000.service/app.slice/vte-spawn-1.scope\n", "", "", ownPlace{How: runsPlain}},
		{"a program in another program's service", "0::/user.slice/user-1000.slice/user@1000.service/app.slice/tmux.service\n", "7", "/home/alex/.config/systemd/user/tmux.service", ownPlace{How: runsPlain}},
		{"a service that's gone once it ends", "0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-chimera@1.service\n", "42", "/run/user/1000/systemd/transient/app-chimera@1.service", ownPlace{How: runsPlain, Scope: true}},
		{"a service of the computer", "0::/system.slice/chimera.service\n", "42", "/etc/systemd/system/chimera.service", ownPlace{How: runsPlain, Why: "it runs as a service of the whole computer (chimera.service)"}},
		{"in a login", "0::/user.slice/user-1000.slice/session-3.scope\n", "", "", ownPlace{How: runsPlain}},
		{"no systemd", "", "", "", ownPlace{How: runsPlain}},
	} {
		p := ownPlace{How: runsPlain}
		p.service(c.cgroup, 42, func(user bool, unit string) string {
			if user != strings.Contains(c.cgroup, "user@") {
				t.Errorf("%s: asked the wrong systemd", c.name)
			}
			return fmt.Sprintf(show, c.main, c.file)
		})
		if p != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, p, c.want)
		}
	}
	if runtime.GOOS != "darwin" {
		return
	}
	for exe, want := range map[string]ownPlace{
		"/Applications/Chimera.app/Contents/MacOS/chimera":                                 {Place: "/Applications/Chimera.app", Program: "Contents/MacOS/chimera", How: runsAsApp},
		"/usr/local/bin/chimera":                                                           {Place: "/usr/local/bin/chimera", How: runsPlain},
		"/private/var/folders/x/T/AppTranslocation/1/d/Chimera.app/Contents/MacOS/chimera": {Place: "/private/var/folders/x/T/AppTranslocation/1/d/Chimera.app", Program: "Contents/MacOS/chimera", How: runsAsApp, Why: "macOS runs it from a place of its own until Chimera is moved to the Applications folder"},
	} {
		if got := placeOf(exe, true); got != want {
			t.Errorf("%s: %+v", exe, got)
		}
	}
}
