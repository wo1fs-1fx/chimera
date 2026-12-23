package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// What Linux tells about programs and their ports, in the files of /proc.

var procDir = "/proc" // tests have one of their own

// procPorts are the ports something listens on in the network a program is in ("self": Chimera's own).
func procPorts(of string) (out []int) {
	for _, name := range []string{"tcp", "tcp6"} {
		b, _ := os.ReadFile(filepath.Join(procDir, of, "net", name))
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Fields(l) // 0: 0100007F:1F90 00000000:0000 0A …: its number, this end, the other end, and what it does (0A: it listens)
			if len(f) < 4 || f[3] != "0A" {
				continue
			}
			p, err := strconv.ParseUint(f[1][strings.LastIndexByte(f[1], ':')+1:], 16, 16)
			if err == nil && !slices.Contains(out, int(p)) {
				out = append(out, int(p))
			}
		}
	}
	return out
}

// procTicks is how long each program has worked since it started, in hundredths of a second, and its name.
func procTicks() map[int]procWork {
	out := map[int]procWork{}
	entries, _ := os.ReadDir(procDir)
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, _ := os.ReadFile(filepath.Join(procDir, e.Name(), "stat"))
		from, to := strings.IndexByte(string(b), '('), strings.LastIndexByte(string(b), ')') // 812 (a name (1)) S 1 812 …
		if from < 0 || to < from {
			continue
		}
		f := strings.Fields(string(b[to+1:]))
		if len(f) < 13 {
			continue
		}
		own, _ := strconv.ParseUint(f[11], 10, 64)
		forIt, _ := strconv.ParseUint(f[12], 10, 64) // what the system did for it
		out[pid] = procWork{string(b[from+1 : to]), own + forIt}
	}
	return out
}

type procWork struct {
	name  string
	ticks uint64
}

// procPause is the time between two looks at that. (Tests have none.)
var procPause = func(ctx context.Context) time.Duration {
	began := time.Now()
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
	}
	return time.Since(began)
}

// procBusy is how much of the processor each program uses now, a line each, as a Mac's ps says it: "80.5 blender", where
// 100 is one core. (Linux's ps gives a program's share of all the time since it started: one that began a week ago and
// fills the processor now would come last.)
func procBusy(ctx context.Context) string {
	was := procTicks()
	if len(was) == 0 {
		return ""
	}
	over := procPause(ctx).Seconds()
	var lines []string
	for pid, now := range procTicks() {
		if n := now.ticks - min(now.ticks, was[pid].ticks); n > 0 && over > 0 {
			lines = append(lines, fmt.Sprintf("%.1f %s", float64(n)/over, now.name))
		}
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}
