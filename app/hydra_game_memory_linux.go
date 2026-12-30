package main

import (
	"os"
	"strconv"
	"strings"
)

// gameHolds is what a Chrome and its helpers hold: of each program in its group what's its own, also when it was written out.
func gameHolds(group int) (n int64) {
	list, err := os.ReadDir("/proc")
	if err != nil {
		return 0
	}
	for _, d := range list {
		if _, err := strconv.Atoi(d.Name()); err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + d.Name() + "/stat")
		if err != nil {
			continue
		}
		_, rest, _ := strings.Cut(string(b[strings.LastIndexByte(string(b), ')')+1:]), " ") // its name may have spaces and brackets
		if f := strings.Fields(rest); len(f) < 3 || f[2] != strconv.Itoa(group) {
			continue
		}
		if b, err = os.ReadFile("/proc/" + d.Name() + "/status"); err != nil {
			continue
		}
		for _, l := range strings.Split(string(b), "\n") {
			if name, v, _ := strings.Cut(l, ":"); name == "RssAnon" || name == "VmSwap" {
				kb, _ := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(v), " kB"), 10, 64)
				n += kb << 10
			}
		}
	}
	return n
}
