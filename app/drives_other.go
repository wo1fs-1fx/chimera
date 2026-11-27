//go:build !darwin

package main

import "os"

// Drives are set up on macOS only (drives.go); elsewhere these do nothing.

func noCache(f *os.File) {}

func volumeSpace(mount string) (size, free int64) { return 0, 0 }
