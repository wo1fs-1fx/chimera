//go:build !windows && !linux

package main

// diskFreeBytes is the room on the volume a path is on (0 where it isn't known).
func diskFreeBytes(path string) int64 {
	_, free := volumeSpace(path)
	return free
}
