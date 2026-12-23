//go:build !windows

package main

import "os"

// cpuTicks is the ticks a Linux PC's processor worked since it started, and all of them.
func cpuTicks() (busy, total uint64, ok bool) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	return parseProcStat(string(b))
}

// memInUse is how much of a Linux PC's memory is in use, 0 to 100, -1 when it can't be read.
func memInUse() int {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return -1
	}
	return parseMeminfo(string(b))
}

// procs is what asks about running programs, for one look.
func procs() func(pid int) (ppid int, name string, ok bool) { return procOf }
