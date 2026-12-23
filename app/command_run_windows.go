//go:build windows

package main

import (
	"os/exec"
	"strconv"
	"time"
)

func commandGroup(cmd *exec.Cmd) { newProcessGroup(cmd) }

// groupThere says whether a command still runs, or anything it started.
func groupThere(cmd *exec.Cmd) bool {
	return cmd != nil && cmd.Process != nil && (cmd.ProcessState == nil || len(jobPrograms(cmd)) > 0)
}

// killTree stops a command and what it started. (Once its shell has ended the job does that, terminateGroup: the shell's
// number may be another program's by then.)
func killTree(cmd *exec.Cmd) {
	if cmd.Process != nil && cmd.ProcessState == nil {
		_ = runOut(10*time.Second, "taskkill.exe", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
		_ = cmd.Process.Kill()
	}
}

func stopStrays(r *cmdRun) {}

func fewer(argv []string) []string { return argv }
