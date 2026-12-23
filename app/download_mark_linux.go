package main

import (
	"fmt"
	"syscall"
)

// markFromWeb notes where a file came from, as browsers do on Linux. Nothing there checks it before a program runs:
// that it isn't runnable is what holds.
func markFromWeb(full, link string) error {
	f, err := openReal(full)
	if err != nil {
		return err
	}
	defer f.Close()
	return syscall.Setxattr(fmt.Sprintf("/proc/self/fd/%d", f.Fd()), "user.xdg.origin.url", []byte(link), 0)
}
