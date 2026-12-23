//go:build !windows

package main

import (
	"os"
	"syscall"
)

// driveOf is the volume a path is on, by its device number.
func driveOf(path string) (uint64, bool) {
	fi, err := os.Stat(path)
	if err != nil {
		return 0, false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return uint64(st.Dev), true
}
