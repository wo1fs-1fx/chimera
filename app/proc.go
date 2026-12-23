package main

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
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
