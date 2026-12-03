//go:build linux

package main

import "syscall"

// diskFreeBytes is the room a user can use on the volume a path is on (statfs's free blocks for
// unprivileged users), 0 where it isn't known.
func diskFreeBytes(path string) int64 {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0
	}
	return int64(st.Bavail) * int64(st.Bsize)
}
