//go:build windows

package main

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

// On Windows a ledger's lock is LockFileEx on its lock file (from kernel32 directly: the standard library's
// syscall package doesn't wrap it). Windows lets it go when the process ends, however it ends.
var (
	vmcKernel32     = syscall.NewLazyDLL("kernel32.dll")
	vmcLockFileEx   = vmcKernel32.NewProc("LockFileEx")
	vmcUnlockFileEx = vmcKernel32.NewProc("UnlockFileEx")
)

const (
	vmcLockfileFailImmediately = 0x1
	vmcLockfileExclusiveLock   = 0x2
	vmcErrorLockViolation      = syscall.Errno(33) // ERROR_LOCK_VIOLATION
)

// vmcLockRange is the byte locked: one at 4 GiB, past anything written there, so the holder's line at the
// start of the file stays readable to the others (Windows refuses reads of a locked range).
func vmcLockRange() *syscall.Overlapped { return &syscall.Overlapped{OffsetHigh: 1} }

func vmcTryLockFile(f *os.File) (bool, error) {
	r1, _, err := vmcLockFileEx.Call(f.Fd(), vmcLockfileExclusiveLock|vmcLockfileFailImmediately, 0, 1, 0,
		uintptr(unsafe.Pointer(vmcLockRange())))
	if r1 != 0 {
		return true, nil
	}
	if errors.Is(err, vmcErrorLockViolation) {
		return false, nil
	}
	return false, err
}

func vmcUnlockFile(f *os.File) {
	_, _, _ = vmcUnlockFileEx.Call(f.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(vmcLockRange())))
}
