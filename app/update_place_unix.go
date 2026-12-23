//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// cantReplace is why what lies at place can't be replaced by this person's programs, "" when it can: a
// rename needs the folder it's in, and a Mac app's own folder too.
func cantReplace(place string) string {
	const write = 2
	for _, p := range []string{filepath.Dir(place), place} {
		if fi, err := os.Stat(p); err != nil {
			return p + " isn't there any more"
		} else if (fi.IsDir() || p != place) && syscall.Access(p, write) != nil {
			return p + " can't be written to"
		}
	}
	return ""
}

// programsIn is the processes that run from inside a Mac app.
func programsIn(app string) []int {
	cmd := exec.Command("/bin/ps", "-axww", "-o", "pid=,comm=")
	cmd.Env = psEnv()
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	var pids []int
	// (macOS leaves the /private of /private/tmp and /private/var out of some of its paths.)
	plain := func(p string) string { return strings.TrimPrefix(p, "/private") }
	for _, line := range strings.Split(string(out), "\n") {
		pid, path, _ := strings.Cut(strings.TrimSpace(line), " ")
		if strings.HasPrefix(plain(strings.TrimSpace(path)), plain(realDir(app))+"/") {
			if n, err := strconv.Atoi(pid); err == nil && n != os.Getpid() {
				pids = append(pids, n)
			}
		}
	}
	return pids
}

// endProcess asks a process to end, or (force) ends it.
func endProcess(pid int, force bool) {
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	if pid > 1 {
		_ = syscall.Kill(pid, sig)
	}
}

func hideFolder(string) {} // its name begins with a dot

func leaveJob(*exec.Cmd) {}
