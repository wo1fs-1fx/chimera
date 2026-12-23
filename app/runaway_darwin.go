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

// programsHold is what a process group's programs hold.
func programsHold(group int) (n int64) {
	for _, pid := range programsOf(2, group) {
		n += programHolds(pid)
	}
	return n
}

// treeHolds is what a program and all it started hold, also what's in a group of its own.
func treeHolds(pid int) (n int64) {
	tree := []int{pid}
	for i := 0; i < len(tree) && i < 1000; i++ {
		n += programHolds(tree[i])
		tree = append(tree, programsOf(6, tree[i])...)
	}
	return n
}

// programsOf are the programs in a process group (2), or those that a program started (6): proc_listpids of libproc.
func programsOf(kind, of int) (pids []int) {
	const listPIDs = 1
	list := make([]int32, 1024)
	got, _, e := syscall.Syscall6(syscall.SYS_PROC_INFO, listPIDs, uintptr(kind), uintptr(of), 0, uintptr(unsafe.Pointer(&list[0])), uintptr(len(list)*4))
	if e != 0 {
		return nil
	}
	for _, pid := range list[:min(int(got)/4, len(list))] {
		if pid > 1 {
			pids = append(pids, int(pid))
		}
	}
	return pids
}

// programHolds is what one program holds: compressed, written out and the graphics chip's too, which ps doesn't count
// (proc_pid_rusage of libproc).
func programHolds(pid int) int64 {
	const pidUsage, usageV2 = 9, 2
	var usage [512]byte
	if _, _, e := syscall.Syscall6(syscall.SYS_PROC_INFO, pidUsage, uintptr(pid), usageV2, 0, uintptr(unsafe.Pointer(&usage[0])), 0); e != 0 {
		return 0
	}
	return int64(binary.LittleEndian.Uint64(usage[16+7*8:])) // ri_phys_footprint
}
