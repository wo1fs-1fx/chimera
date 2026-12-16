//go:build !windows

package main

import (
	"errors"
	"os"
	"syscall"
)

// vmcTryLockFile takes an exclusive flock on f if no one holds one. A flock belongs to the open file, not
// the process: another open of the same file in this process is another holder, so two snaps in one
// process take turns too. The kernel lets it go when the process ends, however it ends.
func vmcTryLockFile(f *os.File) (bool, error) {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, syscall.EWOULDBLOCK), errors.Is(err, syscall.EAGAIN), errors.Is(err, syscall.EINTR):
		return false, nil
	}
	return false, err
}

func vmcUnlockFile(f *os.File) { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }
