package main

import (
	"fmt"
	"os/exec"
	"time"
)

// markFromWeb marks a file as from the internet, as a browser does: macOS checks a program with that mark, and asks,
// before it ever runs.
func markFromWeb(full, link string) error {
	return exec.Command("/usr/bin/xattr", "-w", "com.apple.quarantine", fmt.Sprintf("0081;%08x;Chimera;", time.Now().Unix()), full).Run()
}
