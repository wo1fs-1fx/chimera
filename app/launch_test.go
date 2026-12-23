//go:build !windows

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// asAService has this test's Chimera be a service of its person's systemd, on Linux.
func asAService(t *testing.T) {
	t.Helper()
	was, scope := inService, ownScope
	inService, ownScope = func() bool { return true }, &scopeTry{}
	t.Cleanup(func() { inService, ownScope = was, scope })
}

// systemd-run as it is with --scope: it turns into the program.
const standInScope = `[ "$1 $2 $3 $4 $5" = "--user --scope --collect --quiet --" ] || exit 9
[ ! -f "$OUT/no-manager" ] || { echo "Failed to connect to bus: No medium found" >&2; exit 1; }
shift 5; exec "$@"`

const scope = "systemd-run [--user] [--scope] [--collect] [--quiet] [--] "

// letGone waits until n stand-ins were started, and gives with what: letGo doesn't wait for them.
func letGone(calls func() []string, n int) []string {
	for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if b, _ := os.ReadFile(filepath.Join(os.Getenv("CHIMERA_DESK_PROGRAMS"), "calls.log")); strings.Count(string(b), "\n") >= n {
			break
		}
	}
	return calls()
}

// Everything in a systemd service ends with it: what Chimera opens for its person has to leave it first.
func TestWhatChimeraOpensOutlivesItsService(t *testing.T) {
	b := newDeskBench(t)
	linuxDesktop(t, true)
	calls := deskPrograms(t, "linux", map[string]string{"systemd-run": standInScope, "xdg-open": "", "gio": "", "wl-copy": `cat > "$OUT/given"; sleep 5 &`, "chromium": ""})
	dir := os.Getenv("CHIMERA_DESK_PROGRAMS")
	at := func(name string) string { return "[" + filepath.Join(dir, name) + "] " }
	b.answer = "once"
	b.ts.webLinks = map[string]bool{webKeyOf("https://example.com/"): true}

	// A Chimera that isn't a service starts them itself.
	if b.comp("open", "firefox"); !slices.Equal(calls(), []string{"gio [launch] [" + linuxAppFolders()[0] + "/firefox.desktop]"}) {
		t.Fatal("not a service")
	}
	asAService(t)
	// An app, a file, a link; and what holds the clipboard, which would be empty again. It's asked once whether systemd
	// gives a program a scope.
	for _, what := range []string{"firefox", "notes.md", "https://example.com/"} {
		if res, _, bad, _ := b.comp("open", what); bad {
			t.Fatalf("%s: %s", what, res)
		}
	}
	if res, _, bad, _ := b.comp("copy", "for later"); bad || given() != "for later" {
		t.Fatalf("copy: %s %q", res, given())
	}
	app := linuxAppFolders()[0] + "/firefox.desktop"
	want := []string{scope + "[true]",
		scope + at("gio") + "[launch] [" + app + "]", "gio [launch] [" + app + "]",
		scope + at("xdg-open") + "[" + b.folder + "/notes.md]", "xdg-open [" + b.folder + "/notes.md]",
		scope + at("xdg-open") + "[https://example.com/]", "xdg-open [https://example.com/]",
		scope + at("wl-copy") + "[--type] [text/plain;charset=utf-8]", "wl-copy [--type] [text/plain;charset=utf-8]"}
	if got := calls(); !slices.Equal(got, want) {
		t.Fatalf("started\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Chimera's page in a browser, and a folder.
	openURL("http://127.0.0.1:30800/", false)
	if got := letGone(calls, 2); !slices.Equal(got, []string{scope + at("xdg-open") + "[http://127.0.0.1:30800/]", "xdg-open [http://127.0.0.1:30800/]"}) {
		t.Errorf("a page: %q", got)
	}
	openURL("http://127.0.0.1:30800/", true)
	if got := letGone(calls, 2); len(got) != 2 || !strings.HasPrefix(got[0], scope+at("chromium")) || !strings.HasPrefix(got[1], "chromium [--app=http://127.0.0.1:30800/]") {
		t.Errorf("a page in a window: %q", got)
	}
	openFolder(b.folder)
	if got := letGone(calls, 2); !slices.Equal(got, []string{scope + at("xdg-open") + "[" + b.folder + "]", "xdg-open [" + b.folder + "]"}) {
		t.Errorf("a folder: %q", got)
	}
}

// Without systemd-run, or without a user's systemd that answers it, things open as they always did.
func TestAServiceWithoutScopesOpensThingsItself(t *testing.T) {
	b := newDeskBench(t)
	linuxDesktop(t, true)
	calls := deskPrograms(t, "linux", map[string]string{"systemd-run": standInScope, "xdg-open": "exit 4"})
	asAService(t)
	dir := os.Getenv("CHIMERA_DESK_PROGRAMS")
	os.WriteFile(filepath.Join(dir, "no-manager"), nil, 0o644)
	d := b.a.desk(context.Background())
	for range 2 { // asked once in a while, not each time
		if err := d.open(context.Background(), "/x"); err == nil || err.Error() != "xdg-open couldn't open it" {
			t.Errorf("the program's own trouble: %v", err)
		}
	}
	if got := calls(); !slices.Equal(got, []string{scope + "[true]", "xdg-open [/x]", "xdg-open [/x]"}) {
		t.Errorf("no manager: %q", got)
	}
	// It's asked again later: whoever starts Chimera very early may be ahead of it.
	os.Remove(filepath.Join(dir, "no-manager"))
	ownScope.tried = time.Now().Add(-2 * time.Minute)
	if err := d.open(context.Background(), "/x"); err == nil || err.Error() != "xdg-open couldn't open it" {
		t.Errorf("the program's own status comes through: %v", err)
	}
	if got := calls(); len(got) != 3 || got[1] != scope+"["+dir+"/xdg-open] [/x]" {
		t.Errorf("later: %q", got)
	}
	os.Remove(filepath.Join(dir, "systemd-run"))
	if d.open(context.Background(), "/x"); !slices.Equal(calls(), []string{"xdg-open [/x]"}) {
		t.Error("no systemd-run here")
	}
}

// Chimera's own window goes on too: after an update nobody would open it again.
func TestTheLinuxWindowOutlivesTheService(t *testing.T) {
	r := newWindowRig(t, saysStarting+"\n"+saysUp+"\nexec sleep 60")
	calls := deskPrograms(t, "linux", map[string]string{"systemd-run": standInScope})
	asAService(t)
	openChimera(r.dir, 30800, true)
	got := calls()
	if len(r.opened) > 0 || len(r.started()) != 1 || len(got) != 2 || !strings.HasPrefix(got[1], scope+"["+linuxPython+"] [-I]") {
		t.Errorf("%q, the window %q, the browser %q", got, r.started(), r.opened)
	}
}

func TestWhichServiceAProgramIsIn(t *testing.T) {
	for cgroup, want := range map[string]string{
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/chimera.service\n":               "chimera.service true",
		"12:pids:/x\n1:name=systemd:/user.slice/user-1000.slice/user@1000.service/chimera.service\n": "chimera.service true",
		"0::/system.slice/chimera.service\n":                                                         "chimera.service false",
		"0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-gnome-chimera-4711.scope\n":  " false",
		"0::/user.slice/user-1000.slice/session-2.scope\n":                                           " false",
		"0::/\n": " false", "": " false", "0::/a/-.service\n": " false",
	} {
		if unit, own := serviceIn(cgroup); unit+map[bool]string{true: " true", false: " false"}[own] != want {
			t.Errorf("%q: %s %v, want %s", cgroup, unit, own, want)
		}
	}
}

// What was started and has ended is cleared away: nothing of it is left in the list of programs.
func TestWhatWasLetGoIsClearedAway(t *testing.T) {
	calls := deskPrograms(t, "linux", map[string]string{"xdg-open": `echo $$ > "$OUT/pid"`})
	openURL("http://127.0.0.1:30800/", false)
	letGone(calls, 1)
	var pid string
	for end := time.Now().Add(time.Minute); pid == "" && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		b, _ := os.ReadFile(filepath.Join(os.Getenv("CHIMERA_DESK_PROGRAMS"), "pid"))
		pid = strings.TrimSpace(string(b))
	}
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		out, _ := exec.Command("/bin/ps", "-o", "stat=", "-p", pid).Output()
		if strings.TrimSpace(string(out)) == "" {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("%s is still there: %s", pid, out)
		}
	}
}
