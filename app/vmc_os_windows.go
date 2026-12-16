//go:build windows

package main

// The visual memory's per-OS parts besides its lock (vmc_lock_windows.go), on Windows.

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// vmcSyncSoon puts a state's file down for good before it's closed (FlushFileBuffers): Windows has no flush
// of the drive for many files at once.
func vmcSyncSoon(f *os.File) error { return f.Sync() }

// vmcSyncNow has nothing left to do on Windows (vmcSyncSoon flushed each file).
func vmcSyncNow(last string) error { return nil }

const vmcStillActive = 259 // STILL_ACTIVE: GetExitCodeProcess's word for a process that runs

// vmcProcessGone says a process doesn't run any more (what it left in the temporary folder can go). Not
// knowing is "no".
func vmcProcessGone(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := syscall.OpenProcess(syscall.PROCESS_QUERY_INFORMATION, false, uint32(pid))
	if err != nil {
		return errors.Is(err, syscall.Errno(87)) // ERROR_INVALID_PARAMETER: there's no such process
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if syscall.GetExitCodeProcess(h, &code) != nil {
		return false
	}
	return code != vmcStillActive
}

// vmcFileID can't be told from a file's FileInfo on Windows: a hard-linked file is counted once a link.
func vmcFileID(fi fs.FileInfo) ([2]uint64, bool) { return [2]uint64{}, false }
