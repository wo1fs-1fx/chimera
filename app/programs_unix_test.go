//go:build !windows

package main

import (
	"net"
	"syscall"
	"testing"
	"time"
)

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

// fullLine is a port of a program that picks nobody up and has as many callers waiting as it lets.
func fullLine(t *testing.T) int {
	t.Helper()
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Close(fd) })
	if err = syscall.Bind(fd, &syscall.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}}); err == nil {
		err = syscall.Listen(fd, 1)
	}
	at, err2 := syscall.Getsockname(fd)
	if err != nil || err2 != nil {
		t.Fatal(err, err2)
	}
	addr := net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: at.(*syscall.SockaddrInet4).Port}
	for range 20 {
		c, err := net.DialTimeout("tcp", addr.String(), 300*time.Millisecond)
		if err != nil {
			return addr.Port
		}
		t.Cleanup(func() { c.Close() })
	}
	t.Fatal("its line of callers is never full")
	return 0
}
