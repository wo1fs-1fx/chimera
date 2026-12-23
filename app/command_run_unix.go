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

// jobPrograms are Windows' (command_run_windows.go).
func jobPrograms(*exec.Cmd) []string { return nil }

// swarm is how many programs a command may have beside those the person has: a build uses a hundred or two, and one
// that starts itself over and over would leave the person none.
const swarm = 1500

// fewer keeps a command from filling the computer with programs.
func fewer(argv []string) []string {
	me, most := strconv.Itoa(os.Getuid()), swarm
	count := []string{"-U", me, "-o", "pid="}
	if commandOS == "linux" { // its limit is on their threads, of which a program has a few
		count, most = []string{"-L", "-U", me, "-o", "lwp="}, 3*swarm
	}
	n := len(strings.Fields(runOut(3*time.Second, "ps", count...)))
	if n == 0 {
		return argv
	}
	limit := strconv.Itoa(n + most) // (-p is what dash calls it, which is sh on Ubuntu)
	return append([]string{"/bin/sh", "-c", "ulimit -u " + limit + " 2>/dev/null || ulimit -p " + limit + " 2>/dev/null; exec \"$@\"", "chimera-command"}, argv...)
}

// stopStrays stops what a command started that left its group. It's known by the command's name in its environment. A
// program can be given another one, and the system's own hide theirs: such a one counts when it was left alone (its
// parent is gone) in the command's folder while the command ran, it came from Chimera, as macOS counts it, and it isn't
// in another command's group. On Linux a fence's programs all end with it.
func stopStrays(r *cmdRun) {
	if r.began.IsZero() {
		return
	}
	if commandOS == "linux" {
		if r.fence.door == "" {
			for _, pid := range procStarted("CHIMERA_COMMAND=" + r.id) {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
		return
	}
	if runtime.GOOS != "darwin" {
		return
	}
	for _, l := range strings.Split(runOut(3*time.Second, "/bin/ps", "-Eww", "-x", "-o", "pid=,ppid=,pgid=,lstart=,command="), "\n") {
		f := strings.Fields(l)
		if len(f) < 9 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil || pid < 2 || pid == os.Getpid() {
			continue
		}
		if !strings.Contains(l, "CHIMERA_COMMAND="+r.id) {
			at, err := time.ParseInLocation("Mon Jan 2 15:04:05 2006", strings.Join(f[3:8], " "), time.Local)
			if _, others := commandGroups.Load(f[2]); others || f[1] != "1" || err != nil || at.Before(r.began.Add(-time.Second)) || strings.Contains(l, "CHIMERA_COMMAND=") || !leftIn(pid, r.fence.folder, r.fence.tmp) {
				continue
			}
		}
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}

// leftIn says whether a program runs in one of dirs and came from Chimera. Where macOS doesn't say what a program came
// from, it has to be one of the Mac's own: others would have shown whose they are.
func leftIn(pid int, dirs ...string) bool {
	its, ours := appNumber(pid), appNumber(os.Getpid())
	if its != ours {
		return false
	}
	in, own, what := false, its != 0, ""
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
