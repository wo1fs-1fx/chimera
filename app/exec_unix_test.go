//go:build !windows

package main

import "syscall"

func groupGone(pgid int) bool { return syscall.Kill(-pgid, 0) != nil }

func programRuns(pid int) bool { return syscall.Kill(pid, 0) == nil }
