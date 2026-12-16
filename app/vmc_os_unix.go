//go:build !windows

package main

// The visual memory's per-OS parts besides its lock (vmc_lock_unix.go): a round's files put down on disk at
// once, whether a process still runs, and which file on disk a name is.

import (
	"errors"
	"io/fs"
	"os"
	"runtime"
	"syscall"
)

// vmcSyncSoon hands a state's file's data to the drive before the file is closed: on a Mac a plain fsync,
// quick because it doesn't wait for the drive's own flush, which vmcSyncNow asks for once a round.
// Elsewhere nothing: vmcSyncNow syncs everything at once.
func vmcSyncSoon(f *os.File) error {
	if runtime.GOOS == "darwin" {
		return syscall.Fsync(int(f.Fd())) // fsync(2) itself, not Go's Sync (F_FULLFSYNC)
	}
	return nil
}

// vmcSyncNow puts down for good what vmcSyncSoon handed over, once a round: on a Mac the drive's flush
// (F_FULLFSYNC, Go's Sync) through the last file written, which flushes everything before it; elsewhere
// sync(2), which Linux waits on. last is "" when nothing was written.
func vmcSyncNow(last string) error {
	if last == "" {
		return nil
	}
	if runtime.GOOS != "darwin" {
		syscall.Sync()
		return nil
	}
	f, err := os.Open(last)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// vmcProcessGone says a process doesn't run any more (what it left in the temporary folder can go). Not
// knowing is "no".
func vmcProcessGone(pid int) bool {
	return pid > 0 && errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
}

// vmcFileID is which file on disk a file is (its device and inode): two hard links to one file have one.
func vmcFileID(fi fs.FileInfo) ([2]uint64, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return [2]uint64{}, false
	}
	return [2]uint64{uint64(st.Dev), uint64(st.Ino)}, true
}
