//go:build windows

package main

// driveOf isn't known this way on Windows: sameDrive goes by the paths' drive letters.
func driveOf(string) (uint64, bool) { return 0, false }
