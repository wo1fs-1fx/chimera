//go:build !windows

package main

import (
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// mayStop says whether a number names a program, or a group of them below zero. Below them are the system's first program,
// one's own group (0) and all that a person has running (-1): a signal to that one would stop the whole computer.
func mayStop(pid int) bool { return pid > 1 || pid < -1 }

// standStill stops programs where they are, a group by its number below zero, and says which it could: another person's it can't.
func standStill(pids []int) (still []int) {
	for _, pid := range pids {
		if mayStop(pid) && syscall.Kill(pid, syscall.SIGSTOP) == nil {
			still = append(still, pid)
		}
	}
	return still
}

var runnersNow = func() map[int][]ollamaRunner { return ollamaRunners(programTable()) } // a variable, for tests

// listensOn says whether a program is the one that answers at a port of this computer.
func listensOn(pid, port int) bool {
	if runtime.GOOS == "linux" {
		its := procSockets(strconv.Itoa(pid))
		return len(its) > 0 && slices.Contains(procPorts("self", its), port)
	}
	return strings.HasPrefix(runOut(4*time.Second, "/usr/sbin/lsof", "-nP", "-a", "-p", strconv.Itoa(pid), "-iTCP:"+strconv.Itoa(port), "-sTCP:LISTEN", "-Fp"), "p")
}

func goOn(pids []int) {
	for _, pid := range pids {
		if mayStop(pid) {
			_ = syscall.Kill(pid, syscall.SIGCONT)
		}
	}
}

// stillGuard has programs go on should Chimera end while they stand still: Ollama's would stand there for good, and Ollama with
// them. It's a shell that waits on a line to Chimera, which breaks when Chimera ends, however it ends.
type stillGuard struct {
	pids []int
	sh   *exec.Cmd
	line *os.File
}

const guardScript = `read -r _; for p; do kill -s CONT -- "$p" 2>/dev/null; done`

func guardStill(pids []int) *stillGuard {
	r, w, err := os.Pipe()
	if err != nil {
		return nil
	}
	args := []string{"-c", guardScript, "chimera-goes-on"}
	for _, pid := range pids {
		args = append(args, strconv.Itoa(pid))
	}
	sh := exec.Command("/bin/sh", args...)
	sh.Stdin = r
	sh.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // what ends Chimera's group doesn't end this
	err = sh.Start()
	r.Close()
	if err != nil {
		w.Close()
		return nil
	}
	return &stillGuard{pids: slices.Clone(pids), sh: sh, line: w}
}

func (g *stillGuard) covers(pids []int) bool { return g != nil && slices.Equal(g.pids, pids) }

// stop calls it off, once they've gone on.
func (g *stillGuard) stop() {
	if g != nil {
		_ = g.sh.Process.Kill()
		g.line.Close()
		_ = g.sh.Wait()
	}
}
