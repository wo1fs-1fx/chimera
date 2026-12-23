//go:build !windows

package main

import (
	"errors"
	"io/fs"
	"syscall"
)

// diskNumber is the disk a file is on, by its number.
func diskNumber(st fs.FileInfo) (uint64, bool) {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return uint64(s.Dev), true
	}
	return 0, false
}

func trashOnWindows(string) (string, error) { return "", errors.ErrUnsupported }

func forgetInBin(string) {}
