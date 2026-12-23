//go:build windows

package main

import (
	"os/exec"
	"strconv"
	"time"
)

func commandGroup(cmd *exec.Cmd) { newProcessGroup(cmd) }

// groupThere says whether a command still runs: what it started can't be told from here once it's gone.
func groupThere(cmd *exec.Cmd) bool {
	return cmd != nil && cmd.Process != nil && cmd.ProcessState == nil
}

// killTree stops a command and what it started.
func killTree(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = runOut(10*time.Second, "taskkill.exe", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
		_ = cmd.Process.Kill()
	}
}

func stopStrays(r *cmdRun) {}

func fewer(argv []string) []string { return argv }
