//go:build windows

package main

import "syscall"

// lockFolder takes a data folder's lock (instance.go) for as long as this process lives, unless
// another process has it: the file is open without sharing, so a second open fails.
func lockFolder(path string) (unlock func(), ok bool) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return func() {}, true
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		const sharingViolation = syscall.Errno(32)
		return func() {}, err != sharingViolation
	}
	return func() { _ = syscall.CloseHandle(h) }, true
}

// pidAlive says whether a process is still there.
func pidAlive(pid int) bool {
	const synchronize, waitTimeout = 0x00100000, 0x102
	h, err := syscall.OpenProcess(synchronize, false, uint32(pid))
	if err != nil {
		return err == syscall.ERROR_ACCESS_DENIED
	}
	defer syscall.CloseHandle(h)
	ev, err := syscall.WaitForSingleObject(h, 0)
	return err == nil && ev == waitTimeout
}
