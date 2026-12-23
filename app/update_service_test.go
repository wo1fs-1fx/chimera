package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// standInSystemd puts a systemctl and a systemd-run on the PATH that know one service, chimera.service:
// it runs program with args. What they were asked for is in the file asked.
func standInSystemd(t *testing.T, program string, args []string) (dir string) {
	t.Helper()
	dir = t.TempDir()
	quoted := "'" + program + "'"
	for _, a := range args {
		quoted += " '" + a + "'"
	}
	writeScript(t, filepath.Join(dir, "systemctl"), `#!/bin/sh
cd '`+dir+`' || exit 4
if [ "$1 $2" = "--user show" ]; then
	[ -f falls ] && { echo ActiveState=activating; echo NRestarts=$(($(wc -l < falls))); echo again >> falls; exit 0; }
	kill -0 "$(cat pid)" 2>/dev/null && echo ActiveState=active || echo ActiveState=failed
	echo NRestarts=0
	exit 0
fi
echo "systemctl $*" >> asked
[ "$1 $3" = "--user chimera.service" ] || exit 5
case "$2" in
stop)
	[ -f refuse ] && { echo "Failed to stop chimera.service: Access denied" >&2; exit 1; }
	pid=$(cat pid) && kill "$pid" 2>/dev/null
	while kill -0 "$pid" 2>/dev/null; do sleep 0.02; done ;;
reset-failed) : > forgot ;;
start) # one that failed isn't started again so soon, unless systemd is told to forget it
	[ -f pid ] && [ ! -f stopped ] && [ ! -f forgot ] && { echo "Start request repeated too quickly." >&2; exit 1; }
	rm -f stopped forgot
	`+quoted+` </dev/null >/dev/null 2>&1 &
	echo $! > pid ;;
esac
`)
	writeScript(t, filepath.Join(dir, "systemd-run"), `#!/bin/sh
echo "systemd-run $*" >> '`+dir+`/asked'
while [ "$1" != -- ]; do [ "$1" = --scope ] && scope=1; shift; done
shift
[ "$scope" ] && exec "$@"
"$@" </dev/null >/dev/null 2>&1 &
`)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

func askedOf(dir string) string {
	b, _ := os.ReadFile(filepath.Join(dir, "asked"))
	return strings.TrimSpace(string(b))
}

func TestAServiceIsStoppedAndStartedBySystemd(t *testing.T) {
	service := func(t *testing.T, fresh string) (*swapRig, string) {
		r := newSwapRig(t, false, playChimera(t, "good", stampA), fresh)
		r.How, r.Unit = runsAsUnit, "chimera.service"
		dir := standInSystemd(t, r.Place, r.Args)
		r.runs(stampA)
		if err := os.WriteFile(filepath.Join(dir, "pid"), []byte(fmt.Sprint(r.PID)), 0o600); err != nil {
			t.Fatal(err)
		}
		return r, dir
	}
	const stop, forget, start = "systemctl --user stop chimera.service", "systemctl --user reset-failed chimera.service", "systemctl --user start chimera.service"

	t.Run("it goes well", func(t *testing.T) {
		r, dir := service(t, playChimera(t, "good", stampB))
		r.goes()
		if res := r.ends(); !res.OK {
			t.Errorf("the result: %+v", res)
		}
		r.is("new", stampB, "old")
		if got := askedOf(dir); got != strings.Join([]string{stop, forget, start}, "\n") {
			t.Errorf("systemd was asked for:\n%s", got)
		}
	})
	t.Run("the new one crashes", func(t *testing.T) {
		r, dir := service(t, playChimera(t, "crash", stampB))
		r.goes()
		if res := r.ends(); res.OK || !strings.Contains(res.Why, "stopped as soon as it was started") {
			t.Errorf("the result: %+v", res)
		}
		r.is("old", stampA, "")
		if got := askedOf(dir); got != strings.Join([]string{stop, forget, start, stop, forget, start}, "\n") {
			t.Errorf("systemd was asked for:\n%s", got)
		}
	})
	t.Run("systemd starts the new one again and again", func(t *testing.T) { // Restart=on-failure, as the guide has it
		r, dir := service(t, playChimera(t, "crash", stampB))
		_ = os.WriteFile(filepath.Join(dir, "falls"), nil, 0o600)
		r.goes()
		if res := r.ends(); res.OK || !strings.Contains(res.Why, "stopped as soon as it was started") {
			t.Errorf("the result: %+v", res)
		}
		r.is("old", stampA, "")
	})
	t.Run("systemd won't stop it", func(t *testing.T) {
		r, dir := service(t, playChimera(t, "good", stampB))
		_ = os.WriteFile(filepath.Join(dir, "refuse"), nil, 0o600)
		if err := r.save(); err != nil {
			t.Fatal(err)
		}
		r.done = make(chan bool, 1)
		_ = os.WriteFile(r.in("go"), nil, 0o600)
		go func() { r.finish(); r.done <- true }()
		if res := r.ends(); res.OK || !strings.Contains(res.Why, "Access denied") {
			t.Errorf("the result: %+v", res)
		}
		r.is("old", stampA, "")
		if got := r.started(); got != "good A" {
			t.Errorf("it isn't the one that ran before: %s", got)
		}
	})
}

// The finisher has to outlive the service that Chimera is: systemd ends all of it with Chimera.
func TestTheFinisherLeavesChimerasService(t *testing.T) {
	r := newWaitRig(t)
	own := r.u.runs()
	own.How, own.Unit = runsAsUnit, "chimera.service"
	r.u.runs = func() ownPlace { return own }
	dir := standInSystemd(t, own.Place, nil)
	r.press(t)
	eventually(t, "it goes to restart", func() bool { return r.status(r.a).State == updRestarting })
	p, err := readSwapPlan(planPath(realDir(r.a.dataDir)))
	if err != nil {
		t.Fatal(err)
	}
	if want := "systemd-run --user --collect --quiet --unit=chimera-update-" + p.ID + " -- " + p.build("finish") + " --finish-update " + p.file; askedOf(dir) != want {
		t.Errorf("it was started with\n%s, want\n%s", askedOf(dir), want)
	}
	eventually(t, "the finisher is told", func() bool { return fileExists(p.in("go")) })
	r.stays(t) // systemd stops it, not Chimera itself
	if why := r.u.endsFor("signal"); why != "update" {
		t.Errorf("stopped by systemd for its update, it would say that it quits because of %q", why)
	}

	// And when systemd won't, it all goes on as before, and says why.
	res := swapResult{ID: p.ID, Why: "systemctl --user stop chimera.service: exit status 1 Access denied"}
	b, _ := json.Marshal(res)
	if err := os.WriteFile(resultPath(p.Data), b, 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, "it gives up", func() bool { return r.status(r.a).State == updFailed })
	if st := r.status(r.a); !strings.Contains(st.Error, "Access denied") {
		t.Errorf("why: %q", st.Error)
	}
	r.u.doorMu.Lock()
	shut := r.u.door != nil
	r.u.doorMu.Unlock()
	if shut || r.u.holding() || r.u.endsFor("signal") != "signal" || r.u.endsFor("asked") != "asked" {
		t.Error("it doesn't go on as before")
	}

	// A program in a service that has no name to start it again by only leaves it.
	own.How, own.Unit, own.Scope = runsPlain, "", true
	_ = os.Remove(filepath.Join(dir, "asked"))
	r.press(t)
	p = r.quits(t)
	if want := "systemd-run --user --scope --collect --quiet -- " + p.build("finish") + " --finish-update " + p.file; askedOf(dir) != want {
		t.Errorf("it was started with\n%s, want\n%s", askedOf(dir), want)
	}
}
