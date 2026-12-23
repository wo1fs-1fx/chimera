package main

import (
	"os"
	"strconv"
)

// procOf is a running program's parent and its name (15 letters of it), from /proc.
func procOf(pid int) (ppid int, name string, ok bool) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, "", false
	}
	return parseProcPidStat(string(b))
}
