package main

import (
	"errors"
	"os"
	"syscall"
)

// What the tests ask of other programs, on Windows, so that they can be run there too. (programs_unix_test.go has the
// others'.)

func programRuns(pid int) bool {
	h, err := syscall.OpenProcess(0x1000, false, uint32(pid)) // PROCESS_QUERY_LIMITED_INFORMATION
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	return syscall.GetExitCodeProcess(h, &code) == nil && code == 259 // STILL_ACTIVE
}

func groupGone(pid int) bool { return !programRuns(pid) }

func killProgram(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}

func interruptProgram(pid int) { _ = killProgram(pid) } // no Ctrl-C reaches a program without a window

func holdProgram(t skips, _ int) { t.Skip("nothing lets a program hang on Windows") }

type skips interface{ Skip(...any) }

func pipeFile(string) error { return errors.New("Windows has no such files") }

func loseWatch(w *childWatch) { w.stop() }

func childrenSoFar(t skips) int {
	t.Skip("Windows doesn't tell how many programs were started")
	return 0
}

// procOf is for the systems whose load is read by programs' numbers (load_other.go).
func procOf(int) (int, string, bool) { return 0, "", false }

// fullLine is a program with too many callers waiting: Windows answers them as it does where nobody listens.
func fullLine(t skips) int { t.Skip("Windows doesn't tell a busy program from none"); return 0 }
