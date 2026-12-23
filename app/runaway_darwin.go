package main

import (
	"encoding/binary"
	"syscall"
	"unsafe"
)

func systemMemory() (memoryRead, bool) {
	level, err := syscall.SysctlUint32("kern.memorystatus_vm_pressure_level") // 1 fine, 2 running out, 4 out
	if err != nil {
		return memoryRead{}, false
	}
	all, out := sysctlNumber("hw.memsize", 0), sysctlNumber("vm.swapusage", 16) // (its third number is what's used)
	return memoryRead{all: all, out: out, short: level >= 2}, all > 0
}

func sysctlNumber(name string, at int) int64 {
	s, err := syscall.Sysctl(name) // (without its last byte, when that's 0)
	if err != nil {
		return 0
	}
	return int64(binary.LittleEndian.Uint64(append([]byte(s), make([]byte, at+8)...)[at:]))
}

// programsHold is what a process group's programs hold (proc_listpids of libproc).
func programsHold(group int) (n int64) {
	const listPIDs, inGroup = 1, 2
	pids := make([]int32, 1024)
	got, _, e := syscall.Syscall6(syscall.SYS_PROC_INFO, listPIDs, inGroup, uintptr(group), 0, uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)*4))
	if e != 0 {
		return 0
	}
	for _, pid := range pids[:min(int(got)/4, len(pids))] {
		n += programHolds(int(pid))
	}
	return n
}

// programHolds is what one program holds: compressed, written out and the graphics chip's too, which ps doesn't count
// (proc_pid_rusage of libproc).
func programHolds(pid int) int64 {
	const pidUsage, usageV2 = 9, 2
	var usage [512]byte
	if _, _, e := syscall.Syscall6(syscall.SYS_PROC_INFO, pidUsage, uintptr(pid), usageV2, 0, uintptr(unsafe.Pointer(&usage[0])), 0); pid <= 0 || e != 0 {
		return 0
	}
	return int64(binary.LittleEndian.Uint64(usage[16+7*8:])) // ri_phys_footprint
}
