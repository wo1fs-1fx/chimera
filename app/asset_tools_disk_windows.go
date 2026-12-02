//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

// diskFreeBytes is the room a user can use on the drive a path is on (GetDiskFreeSpaceExW).
func diskFreeBytes(path string) int64 {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0
	}
	var free, total, all uint64
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")
	if r, _, _ := proc.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&free)), uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&all))); r == 0 {
		return 0
	}
	return int64(free)
}
