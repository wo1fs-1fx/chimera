package main

import (
	"encoding/binary"
	"syscall"
	"unsafe"
)

// appNumber is the number macOS counts a program's app by (0: unknown), its coalition's. Everything an app starts has
// the same one, whatever becomes of its session, its parent and its environment. (proc_pidinfo of libproc.)
func appNumber(pid int) uint64 {
	const pidInfo, coalitionInfo = 2, 20
	var b [40]byte
	n, _, e := syscall.Syscall6(syscall.SYS_PROC_INFO, pidInfo, uintptr(pid), coalitionInfo, 0, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	if e != 0 || n < 16 {
		return 0
	}
	return binary.LittleEndian.Uint64(b[:])
}
