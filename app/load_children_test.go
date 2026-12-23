//go:build !windows

package main

import (
	"syscall"
	"testing"
)

// childrenSoFar tells whether a program was started and has ended since the last time it was asked.
func childrenSoFar(t *testing.T) syscall.Rusage {
	t.Helper()
	var u syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_CHILDREN, &u); err != nil {
		t.Fatal(err)
	}
	return u
}
