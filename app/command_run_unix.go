//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// commandGroup starts a command in a session of its own: a group everything it starts is in, and no terminal, so
// nothing it runs can ask for a password there.
func commandGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// groupThere says whether anything of a command's group still runs.
func groupThere(cmd *exec.Cmd) bool {
	if cmd == nil || cmd.Process == nil {
		return false
	}
	err := syscall.Kill(-cmd.Process.Pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func killTree(cmd *exec.Cmd) { killGroup(cmd) }

// swarm is how many programs a command may have beside those the person has: a build uses a hundred or two, and one
// that starts itself over and over would leave the person none.
const swarm = 1500

// fewer keeps a command from filling the computer with programs.
func fewer(argv []string) []string {
	n := len(strings.Fields(runOut(3*time.Second, "ps", "-U", strconv.Itoa(os.Getuid()), "-o", "pid=")))
	if n == 0 {
		return argv
	}
	return append([]string{"/bin/sh", "-c", "ulimit -u " + strconv.Itoa(n+swarm) + " 2>/dev/null; exec \"$@\"", "chimera-command"}, argv...)
}

// stopStrays stops what a command started that left its group. It's known by the command's name in its environment.
// The system's own programs hide theirs: one of those counts when it was left alone (its parent is gone) in the
// command's folder while the command ran. On Linux nothing can have left: a command there has programs of its own.
func stopStrays(r *cmdRun) {
	if runtime.GOOS != "darwin" || r.began.IsZero() {
		return
	}
	for _, l := range strings.Split(runOut(3*time.Second, "/bin/ps", "-Eww", "-x", "-o", "pid=,ppid=,lstart=,command="), "\n") {
		f := strings.Fields(l)
		if len(f) < 8 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil || pid < 2 || pid == os.Getpid() {
			continue
		}
		if !strings.Contains(l, "CHIMERA_COMMAND="+r.id) {
			at, err := time.ParseInLocation("Mon Jan 2 15:04:05 2006", strings.Join(f[2:7], " "), time.Local)
			if f[1] != "1" || err != nil || at.Before(r.began.Add(-time.Second)) || !systemsOwn(pid, r.fence.folder, r.fence.tmp) {
				continue
			}
		}
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}

// systemsOwn says whether a program is one of the Mac's own, running in one of dirs.
func systemsOwn(pid int, dirs ...string) bool {
	in, own, what := false, false, ""
	for _, l := range strings.Split(runOut(2*time.Second, "/usr/sbin/lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd,txt", "-Ffn"), "\n") {
		if l == "" {
			continue
		}
		switch at := l[1:]; l[0] {
		case 'f':
			what = at
		case 'n':
			if what == "cwd" {
				for _, d := range dirs {
					in = in || inDir(d, at)
				}
			} else if what == "txt" { // the first is the program itself
				own = own || strings.HasPrefix(at, "/bin/") || strings.HasPrefix(at, "/sbin/") || strings.HasPrefix(at, "/usr/bin/") || strings.HasPrefix(at, "/usr/sbin/") || strings.HasPrefix(at, "/usr/libexec/") || strings.HasPrefix(at, "/System/")
				what = ""
			}
		}
	}
	return in && own
}
