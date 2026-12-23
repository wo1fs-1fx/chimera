//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

// cpuTicks is the ticks a Windows PC's processor worked since it started, and all of them (GetSystemTimes).
func cpuTicks() (busy, total uint64, ok bool) {
	var idle, kernel, user syscall.Filetime
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemTimes")
	if r, _, _ := proc.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user))); r == 0 {
		return 0, 0, false
	}
	n := func(f syscall.Filetime) uint64 { return uint64(f.HighDateTime)<<32 | uint64(f.LowDateTime) }
	total = n(kernel) + n(user) // the kernel's time counts the idle time in
	return total - n(idle), total, true
}

// memInUse is how much of a Windows PC's memory is in use, 0 to 100, -1 when it can't be read (GlobalMemoryStatusEx).
func memInUse() int {
	var s struct {
		length, load                                                                     uint32
		totalPhys, availPhys, totalPage, availPage, totalVirtual, availVirtual, extended uint64
	}
	s.length = uint32(unsafe.Sizeof(s))
	if r, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&s))); r == 0 {
		return -1
	}
	return int(s.load)
}

// procs is every running program's parent and name as they are now, for one look (Toolhelp's list).
func procs() func(pid int) (ppid int, name string, ok bool) {
	type one struct {
		ppid int
		name string
	}
	all := map[int]one{}
	if h, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0); err == nil {
		defer syscall.CloseHandle(h)
		var e syscall.ProcessEntry32
		e.Size = uint32(unsafe.Sizeof(e))
		for err = syscall.Process32First(h, &e); err == nil; err = syscall.Process32Next(h, &e) {
			all[int(e.ProcessID)] = one{int(e.ParentProcessID), syscall.UTF16ToString(e.ExeFile[:])}
		}
	}
	return func(pid int) (int, string, bool) {
		p, ok := all[pid]
		return p.ppid, p.name, ok
	}
}
