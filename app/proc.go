package main

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// What Linux tells about programs and their ports, in the files of /proc.

var procDir = "/proc" // tests have one of their own

// procPorts are the ports something listens on in the network a program is in ("self": Chimera's own). With sockets
// (/proc/<number>/fd) only those of these programs count.
func procPorts(of string, sockets map[string]bool) (out []int) {
	for _, name := range []string{"tcp", "tcp6"} {
		b, _ := os.ReadFile(filepath.Join(procDir, of, "net", name))
		for _, l := range strings.Split(string(b), "\n") {
			// 0: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000 1000 0 31230 …: its number, this end, the
			// other end, what it does (0A: it listens), and at the end the socket's own number.
			f := strings.Fields(l)
			if len(f) < 10 || f[3] != "0A" || sockets != nil && !sockets["socket:["+f[9]+"]"] {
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

// procGroupPorts are the ports a command's programs listen on: group is the number of its first. In its fence they have
// a network of their own, and what the first one started is in there.
func procGroupPorts(group int, fenced bool) (out []int) {
	its := map[string]bool{}
	for pid, s := range procStats() {
		at := strconv.Itoa(pid)
		switch {
		case fenced && s.parent == group:
			out = append(out, procPorts(at, nil)...)
		case !fenced && s.group == group:
			maps.Copy(its, procSockets(at))
		}
	}
	if len(its) > 0 {
		out = procPorts("self", its)
	}
	return out
}

// procSockets is what a program has open, sockets by their numbers ("socket:[31230]") among them. Nobody can read another person's.
func procSockets(pid string) map[string]bool {
	its := map[string]bool{}
	dir := filepath.Join(procDir, pid, "fd")
	open, _ := os.ReadDir(dir)
	for _, o := range open {
		if to, err := os.Readlink(filepath.Join(dir, o.Name())); err == nil {
			its[to] = true
		}
	}
	return its
}

// procGoesOn says whether anything else is in the group of programs this one is in. The first program there is, inside a
// fence, the fence's own.
func procGoesOn() bool {
	all := procStats()
	me := all[os.Getpid()]
	for pid, s := range all {
		if pid != 1 && pid != os.Getpid() && me.group > 0 && s.group == me.group {
			return true
		}
	}
	return false
}

// procStarted are the programs that were started with this in their environment. (Nobody can read another person's.)
func procStarted(with string) (pids []int) {
	entries, _ := os.ReadDir(procDir)
	for _, e := range entries {
		if pid, err := strconv.Atoi(e.Name()); err == nil && pid != os.Getpid() {
			if b, _ := os.ReadFile(filepath.Join(procDir, e.Name(), "environ")); slices.Contains(strings.Split(string(b), "\x00"), with) {
				pids = append(pids, pid)
			}
		}
	}
	return pids
}

// procStats are all programs, by their numbers.
func procStats() map[int]procStat {
	out := map[int]procStat{}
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
		s := procStat{name: string(b[from+1 : to])}
		s.parent, _ = strconv.Atoi(f[1])
		s.group, _ = strconv.Atoi(f[2])
		own, _ := strconv.ParseUint(f[11], 10, 64)
		forIt, _ := strconv.ParseUint(f[12], 10, 64) // what the system did for it
		s.ticks = own + forIt
		out[pid] = s
	}
	return out
}

type procStat struct {
	name          string
	parent, group int
	ticks         uint64 // how long it has worked since it started, in hundredths of a second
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
	was := procStats()
	if len(was) == 0 {
		return ""
	}
	over := procPause(ctx).Seconds()
	var lines []string
	for pid, now := range procStats() {
		if n := now.ticks - min(now.ticks, was[pid].ticks); n > 0 && over > 0 {
			lines = append(lines, fmt.Sprintf("%.1f %s", float64(n)/over, now.name))
		}
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}
