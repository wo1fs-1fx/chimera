package main

import (
	"encoding/binary"
	"syscall"
	"unsafe"
)

// programWrote is what a program has written to files so far, as macOS counts it for the program alone: also what it wrote into one
// that has been taken out of its folder since (ri_logical_writes of libproc's proc_pid_rusage).
func programWrote(pid int) int64 {
	const pidUsage, usageV4 = 9, 4
	var usage [512]byte
	if _, _, e := syscall.Syscall6(syscall.SYS_PROC_INFO, pidUsage, uintptr(pid), usageV4, 0, uintptr(unsafe.Pointer(&usage[0])), 0); e != 0 {
		return 0
	}
	return int64(binary.LittleEndian.Uint64(usage[16+27*8:]))
}
