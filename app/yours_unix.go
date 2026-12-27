//go:build !windows

package main

import (
	"os"
	"os/exec"
	"slices"
	"strconv"
	"syscall"
)

// standStill stops programs where they are, a group by its number below zero, and says which it could: another person's it can't.
func standStill(pids []int) (still []int) {
	for _, pid := range pids {
		if (pid > 1 || pid < -1) && syscall.Kill(pid, syscall.SIGSTOP) == nil {
			still = append(still, pid)
		}
	}
	return still
}

func runnersNow() []int { return ollamaRunners(programTable()) }

func goOn(pids []int) {
	for _, pid := range pids {
		_ = syscall.Kill(pid, syscall.SIGCONT)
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
