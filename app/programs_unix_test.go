//go:build !windows

package main

import "syscall"

// What the tests ask of other programs, by their numbers. (programs_windows_test.go has the same for Windows.)

func programRuns(pid int) bool { return syscall.Kill(pid, 0) == nil }

func groupGone(pgid int) bool { return syscall.Kill(-pgid, 0) != nil }

func killProgram(pid int) error { return syscall.Kill(pid, syscall.SIGKILL) }

// interruptProgram asks one to end, as Ctrl-C does.
func interruptProgram(pid int) { _ = syscall.Kill(pid, syscall.SIGINT) }

// holdProgram lets one hang: it's there, and does nothing any more.
func holdProgram(_ skips, pid int) { _ = syscall.Kill(pid, syscall.SIGSTOP) }

type skips interface{ Skip(...any) }

// pipeFile makes a file that never comes to its end.
func pipeFile(path string) error { return syscall.Mkfifo(path, 0o600) }

// loseWatch is Chimera's end, as its watchdog sees it.
func loseWatch(w *childWatch) { w.pipe.Close() }
