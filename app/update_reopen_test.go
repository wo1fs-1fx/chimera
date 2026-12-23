package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// asBuild has this program be the build made at stamp for a while.
func asBuild(t *testing.T, stamp string) {
	t.Helper()
	was := buildStamp
	buildStamp, builtOnce = stamp, sync.Once{}
	t.Cleanup(func() { buildStamp, builtOnce = was, sync.Once{} })
}

// atStep has the plan of the rig stand at a step, with the finisher at it until the function it gives is called.
func (r *swapRig) atStep(step string) (gone func()) {
	r.t.Helper()
	if err := r.to(step); err != nil {
		r.t.Fatal(err)
	}
	unlock, ok := lockFolder(finishLock(r.Data))
	if !ok {
		r.t.Fatal("the lock")
	}
	return unlock
}

func TestWhoWaitsWhileAnUpdateSwapsTwoBuilds(t *testing.T) {
	r := newSwapRig(t, false, "old", "new")
	names := map[string]string{stampA: "the one before", stampB: "the new one", stampC: "another"}
	for step, want := range map[string]string{
		stepReady:  "",
		"go":       "the one before, the new one, another", // it stands at ready, and the one that runs is quitting
		stepStop:   "the one before, the new one, another",
		stepPlace:  "the one before, the new one, another",
		stepStart:  "the one before",
		stepProve:  "the one before",
		stepBack:   "the one before, the new one (taken back), another",
		stepReturn: "the new one (taken back)",
		stepDone:   "",
	} {
		if step == "go" {
			step = stepReady
			if err := os.WriteFile(r.in("go"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		gone := r.atStep(step)
		who := func() string {
			var out []string
			for _, stamp := range []string{stampA, stampB, stampC} {
				asBuild(t, stamp)
				waits, back := swapHere(r.Data)
				if name := names[stamp] + map[bool]string{true: " (taken back)"}[back]; waits {
					out = append(out, name)
				} else if back {
					t.Errorf("at %s %s doesn't wait", step, name)
				}
			}
			return strings.Join(out, ", ")
		}
		if got := who(); got != want {
			t.Errorf("at %s these wait: %q, want %q", step, got, want)
		}
		gone()
		if got := who(); got != "" {
			t.Errorf("at %s, and nobody is at it any more, these wait: %q", step, got)
		}
		_ = os.Remove(r.in("go"))
	}
}

// opens is a Chimera that's opened on the rig's folder: what it comes to is there once it has.
func (r *swapRig) opens() chan string {
	came := make(chan string, 1)
	go func() {
		place, other, err := claimFolder(r.Data, r.Port, nil)
		switch {
		case err != nil:
			came <- err.Error()
		case other != nil:
			came <- "shows " + other.Built
		default:
			place.ln.Close()
			place.unlock()
			came <- "starts"
		}
	}()
	return came
}

func TestChimeraOpenedInTheMiddleOfAnUpdate(t *testing.T) {
	still := func(t *testing.T, r *swapRig, came chan string) {
		t.Helper()
		time.Sleep(500 * time.Millisecond)
		select {
		case what := <-came:
			t.Fatalf("it %s", what)
		default:
		}
		unlock, ok := lockFolder(runLockPath(r.Data))
		if !ok {
			t.Fatal("it keeps the folder from what swaps the two")
		}
		unlock()
	}
	comes := func(t *testing.T, came chan string, want string) {
		t.Helper()
		select {
		case what := <-came:
			if what != want {
				t.Errorf("it %s, want %s", what, want)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("it waits for ever")
		}
	}
	up := func(t *testing.T, r *swapRig, built string) *oldCopy {
		t.Helper()
		return startOldCopy(t, r.Port, &oldCopy{ping: fmt.Sprintf(`{"app":"chimera","version":%q,"built":%q,"data":%q}`, Version, built, dataMark(r.Data)), work: `{"items":[]}`})
	}
	t.Run("the one before", func(t *testing.T) {
		r := newSwapRig(t, false, "old", "new")
		asBuild(t, stampA)
		defer r.atStep(stepStop)()
		came := r.opens()
		still(t, r, came)
		if err := r.to(stepStart); err != nil {
			t.Fatal(err)
		}
		still(t, r, came)
		c := up(t, r, stampB)
		comes(t, came, "shows "+stampB)
		if len(c.asked()) > 0 {
			t.Error("the new one was asked to quit")
		}
	})
	t.Run("one that's taken back", func(t *testing.T) {
		r := newSwapRig(t, false, "old", "new")
		asBuild(t, stampB)
		gone := r.atStep(stepBack)
		came := r.opens()
		still(t, r, came)
		if err := r.to(stepReturn); err != nil {
			t.Fatal(err)
		}
		still(t, r, came)
		unlock, _ := lockFolder(runLockPath(r.Data)) // the one before is starting,
		gone()
		_ = os.Remove(r.file) // and all is cleared away by the time it answers
		time.Sleep(500 * time.Millisecond)
		c := up(t, r, stampA)
		defer unlock()
		comes(t, came, "shows "+stampA)
		if len(c.asked()) > 0 {
			t.Error("the build that was no good took the place of the one before again")
		}
	})
	t.Run("nothing comes up", func(t *testing.T) {
		was := takeOverWait
		takeOverWait = 700 * time.Millisecond
		defer func() { takeOverWait = was }()
		r := newSwapRig(t, false, "old", "new")
		asBuild(t, stampA)
		gone := r.atStep(stepStop)
		comes(t, r.opens(), "starts") // better this one than none
		if err := r.to(stepBack); err != nil {
			t.Fatal(err)
		}
		asBuild(t, stampB)
		comes(t, r.opens(), errFolderHeld.Error())
		gone()
		comes(t, r.opens(), "starts")
	})
}

// Its person opens Chimera again just as the update has stopped it: the update goes on, and that one shows the
// new build.
func TestAnUpdateGoesOnThoughChimeraIsOpenedAgain(t *testing.T) {
	r := newSwapRig(t, false, playChimera(t, "good", stampA), playChimera(t, "good", stampB))
	asBuild(t, stampA)
	r.runs(stampA)
	r.goes()
	eventually(t, "the old one to be gone", func() bool { return r.running() == "" })
	came := r.opens()
	if res := r.ends(); res == nil || !res.OK {
		t.Errorf("the result: %+v", res)
	}
	r.is("new", stampB, "old")
	select {
	case what := <-came:
		if what != "shows "+stampB {
			t.Errorf("the one that was opened %s", what)
		}
	case <-time.After(20 * time.Second):
		t.Error("the one that was opened waits for ever")
	}
}

// The new build can't be put in its place, so it never ran: what else runs from the app goes on, a second Chimera on
// another data folder, say.
func TestGoingBackEndsOnlyTheNewBuild(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only a Mac's app is more than one program")
	}
	open, pause := macOpen, openPause
	macOpen, openPause = "/usr/bin/false", time.Millisecond // (the one before is then started without its window)
	defer func() { macOpen, openPause = open, pause }()
	r := newSwapRig(t, true, playChimera(t, "good", stampA), playChimera(t, "good", stampB))
	r.How = runsAsApp
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(r.Place, "Contents", "MacOS", "second")
	if os.Link(exe, second) != nil {
		if err := copyFileMode(exe, second, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(second, "-test.run=^TestStandInChimera$", "--", "--data-dir", t.TempDir())
	cmd.Env = append(os.Environ(), "CHIMERA_STANDIN=hang "+stampC)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	over := make(chan error, 1)
	go func() { over <- cmd.Wait() }()
	defer cmd.Process.Kill()
	eventually(t, "the second one", func() bool { return len(programsIn(r.Place)) == 1 })
	r.runs(stampA)
	dir := filepath.Dir(r.Place)
	if err := os.Chmod(dir, 0o555); err != nil { // so nothing can be put there
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	r.goes()
	if res := r.ends(); res == nil || res.OK || !strings.Contains(res.Why, "couldn't be put in its place") {
		t.Errorf("the result: %+v", res)
	}
	r.is("old", stampA, "")
	select {
	case err := <-over:
		t.Errorf("the second one was ended (%v)", err)
	default:
	}
}

// Windows puts nothing over a program that runs: somebody has just opened Chimera again, say.
func TestAProgramThatRunsIsMovedAside(t *testing.T) {
	was := rename
	rename = func(from, to string) error {
		if fileExists(to) {
			return errors.New("Access is denied.")
		}
		return os.Rename(from, to)
	}
	defer func() { rename = was }()
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	is := func(want string) {
		t.Helper()
		var got []string
		for _, name := range []string{"place", "fresh", "aside"} {
			b, _ := os.ReadFile(at(name))
			got = append(got, string(b))
		}
		if strings.Join(got, "|") != want {
			t.Errorf("there's %q, want %q", strings.Join(got, "|"), want)
		}
	}
	for name, what := range map[string]string{"place": "old", "fresh": "new", "aside": "older"} {
		if err := os.WriteFile(at(name), []byte(what), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := replaceWith(at("place"), at("fresh"), at("aside")); err != nil {
		t.Fatal(err)
	}
	is("new||old")
	if replaceWith(at("place"), at("fresh"), at("aside")) == nil {
		t.Error("there was nothing to put there")
	}
	is("new||new")
}
