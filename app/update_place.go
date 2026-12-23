package main

// Where this Chimera runs from, and how it was started: what an update replaces, and how the new build
// is started after it. A Mac app is opened by Launch Services; on Linux it may be a service of the
// person's own systemd; everything else is a program that's started again as it was.

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

const (
	runsAsApp  = "app"   // a Mac app, opened by the system
	runsAsUnit = "unit"  // a systemd service of the person's own
	runsPlain  = "plain" // a program somebody or something started
)

type ownPlace struct {
	Place   string // what an update replaces: Chimera.app, or the program
	Program string // the program's place in the app; "" when Place is the program
	How     string
	Unit    string
	// Scope: it runs in a service that isn't started again by its name, so whatever has to go on after
	// this program ends has to leave that service first.
	Scope bool
	Why   string // why an update can't replace it, "" when it can
}

// whereItRuns looks at this process. app says that a Mac's window program started it, or Launch
// Services did.
func whereItRuns(app bool) ownPlace {
	exe, err := os.Executable()
	if err != nil {
		return ownPlace{Why: "it can't tell where it runs from"}
	}
	// (Linux says so of a program whose file was replaced while it ran.)
	exe = strings.TrimSuffix(realDir(exe), " (deleted)")
	p := placeOf(exe, app)
	if runtime.GOOS == "linux" {
		b, _ := os.ReadFile("/proc/self/cgroup")
		p.service(string(b), os.Getpid(), func(user bool, unit string) string {
			args := []string{"show", "-p", "MainPID", "-p", "FragmentPath", unit}
			if user {
				args = append([]string{"--user"}, args...)
			}
			out, _ := exec.Command("systemctl", args...).Output()
			return string(out)
		})
	}
	if p.Why == "" {
		p.Why = cantReplace(p.Place)
	}
	return p
}

// placeOf is what's replaced for a program that runs from exe.
func placeOf(exe string, app bool) ownPlace {
	p := ownPlace{Place: exe, How: runsPlain}
	dir := filepath.Dir(exe)
	bundle := filepath.Dir(filepath.Dir(dir))
	if runtime.GOOS == "darwin" && filepath.Base(dir) == "MacOS" && filepath.Base(filepath.Dir(dir)) == "Contents" && filepath.Ext(bundle) == ".app" {
		p.Place, p.Program = bundle, "Contents/MacOS/"+filepath.Base(exe)
		if app {
			p.How = runsAsApp
		}
		if strings.Contains(exe, "/AppTranslocation/") {
			p.Why = "macOS runs it from a place of its own until Chimera is moved to the Applications folder"
		}
	}
	return p
}

// service looks at whether systemd runs this program (pid) as a service, from its /proc/self/cgroup.
// show asks systemctl about a unit. One that only runs somewhere in another program's service, a
// terminal's say, is a plain program.
func (p *ownPlace) service(cgroup string, pid int, show func(user bool, unit string) string) {
	unit, user := serviceIn(cgroup)
	if unit == "" {
		return
	}
	main, file := "", ""
	for _, l := range strings.Split(show(user, unit), "\n") {
		switch k, v, _ := strings.Cut(strings.TrimSpace(l), "="); k {
		case "MainPID":
			main = v
		case "FragmentPath":
			file = v
		}
	}
	switch {
	case main != strconv.Itoa(pid):
	case !user:
		p.Why = "it runs as a service of the whole computer (" + unit + ")"
	case file == "" || strings.Contains(file, "/transient/"):
		p.Scope = true
	default:
		p.How, p.Unit = runsAsUnit, unit
	}
}

// serviceIn is the systemd service that a program is in, from its /proc/<pid>/cgroup ("": none), and whether
// it's one of a person's own.
func serviceIn(cgroup string) (unit string, user bool) {
	for _, line := range strings.Split(cgroup, "\n") {
		parts := strings.SplitN(line, ":", 3)
		if len(parts) != 3 || parts[0] != "0" && parts[1] != "name=systemd" {
			continue
		}
		names := strings.Split(strings.Trim(parts[2], "/"), "/")
		if unit := names[len(names)-1]; strings.HasSuffix(unit, ".service") && !strings.HasPrefix(unit, "-") {
			return unit, slices.ContainsFunc(names[:len(names)-1], func(n string) bool { return strings.HasPrefix(n, "user@") })
		}
	}
	return "", false
}
