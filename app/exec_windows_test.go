package main

import "os"

// programRuns: a program that's gone can't be opened there.
func programRuns(pid int) bool {
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	_ = p.Release()
	return true
}
