//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// cantReplace is why what lies at place can't be replaced by this person's programs, "" when it can.
func cantReplace(place string) string {
	dir := filepath.Dir(place)
	try, err := os.MkdirTemp(dir, ".Chimera-try-")
	if err != nil {
		return dir + " can't be written to"
	}
	_ = os.Remove(try)
	return ""
}

func programsIn(string) []int { return nil }

// endProcess ends a process: Windows has no way to ask one that has no window.
func endProcess(pid int, _ bool) {
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
		_ = p.Release()
	}
}

// hideFolder keeps a folder out of what the Explorer shows.
func hideFolder(dir string) {
	if name, err := syscall.UTF16PtrFromString(dir); err == nil {
		_ = syscall.SetFileAttributes(name, syscall.FILE_ATTRIBUTE_DIRECTORY|syscall.FILE_ATTRIBUTE_HIDDEN)
	}
}

// leaveJob has a program start outside the job object this one is in: what's in a job can end with it.
func leaveJob(cmd *exec.Cmd) {
	const breakaway = 0x01000000 // CREATE_BREAKAWAY_FROM_JOB
	cmd.SysProcAttr.CreationFlags |= breakaway
}
