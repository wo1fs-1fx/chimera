package main

import "syscall"

// markFromWeb notes where a file came from, as browsers do on Linux. Nothing there checks it before a program runs:
// that it isn't runnable is what holds.
func markFromWeb(full, link string) error {
	return syscall.Setxattr(full, "user.xdg.origin.url", []byte(link), 0)
}
