//go:build !windows

package main

import (
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"
	"time"
)

func hideWindow(cmd *exec.Cmd) {}

func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

// newProcessGroup starts cmd in a process group of its own, so stopping it
// can reach everything it started (a plugin's Blender, for example).
func newProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// terminateGroup asks cmd's whole process group to stop (SIGTERM); the
// caller's WaitDelay kills it if it doesn't.
func terminateGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM); err != nil {
		return cmd.Process.Signal(syscall.SIGTERM)
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGCONT) // one that stands still (yours.go) hears of it only when it goes on
	return nil
}

// killGroup stops whatever is left of cmd's process group.
func killGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

// interruptGroup sends Ctrl-C (SIGINT) to cmd's process group: a server
// started with newProcessGroup shuts down cleanly on it.
func interruptGroup(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGINT); err != nil {
		return cmd.Process.Signal(syscall.SIGINT)
	}
	return nil
}

// childWatch is a small shell, in a process group of its own, that waits for its standard input to close
// and then stops a program's process group (Ctrl-C, then a kill if it's still there 10 s later), and
// removes the folder that was for it alone. Chimera holds the other end of that pipe, so what it started
// can't outlive it, even if Chimera crashes or is killed.
type childWatch struct {
	once sync.Once
	sh   *exec.Cmd
	pipe *os.File
}

// (kill -0 -- -5 is no kill to dash, which is sh on Ubuntu.)
const watchScript = `trap '' INT HUP
read _
if kill -s INT -- -"$1" 2>/dev/null; then
i=0
while [ $i -lt 20 ] && kill -s 0 -- -"$1" 2>/dev/null; do sleep 0.5; i=$((i+1)); done
kill -s KILL -- -"$1" 2>/dev/null
fi
[ -n "$2" ] || exit
s=$(readlink -- "$2/SingletonSocket")
case $s in
*/SingletonSocket) rm -f -- "$s" "${s%/*}/SingletonCookie"; rmdir -- "${s%/*}";;
esac
rm -rf -- "$2"`

// startWatchdog watches over cmd, which has just been started with newProcessGroup; drop is the folder
// that's for it alone ("" for none). Call the watchdog off (stop) before stopping cmd yourself.
func startWatchdog(cmd *exec.Cmd, drop string) *childWatch {
	r, w, err := os.Pipe()
	if err != nil {
		return nil
	}
	sh := exec.Command("/bin/sh", "-c", watchScript, "chimera-watch", strconv.Itoa(cmd.Process.Pid), drop)
	sh.Stdin = r
	sh.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	err = sh.Start()
	r.Close()
	if err != nil {
		w.Close()
		return nil
	}
	go func() { _ = sh.Wait() }()
	return &childWatch{sh: sh, pipe: w}
}

// stop calls the watchdog off: its program has ended or is being stopped here, and that program's
// number may come to belong to another. Again, or on none, it does nothing.
func (w *childWatch) stop() {
	if w == nil {
		return
	}
	w.once.Do(func() {
		_ = w.sh.Process.Kill()
		w.pipe.Close()
	})
}

// ownFile says whether a file is this person's.
func ownFile(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}

// runningCommands is every running program's command line. (Linux's ps knows no x beside an A.)
func runningCommands() string {
	return runOut(10*time.Second, "ps", "-axww", "-o", "command=")
}

// programTable is every running program, one a line: its number, its parent's, its group's and its command line.
func programTable() string {
	return runOut(10*time.Second, "ps", "-axww", "-o", "pid=,ppid=,pgid=,command=")
}

// endLeftChromes ends the hidden Chromes that nobody looks after any more (leftChromes) and removes their profiles.
func endLeftChromes(tmp string) (n int) {
	for pid, profile := range leftChromes(programTable(), tmp) {
		if syscall.Kill(-pid, syscall.SIGTERM) != nil {
			continue
		}
		for end := time.Now().Add(1500 * time.Millisecond); time.Now().Before(end) && syscall.Kill(-pid, 0) == nil; {
			time.Sleep(20 * time.Millisecond)
		}
		_ = syscall.Kill(-pid, syscall.SIGKILL) // its helpers too
		_ = dropProfile(profile)
		n++
	}
	return n
}
