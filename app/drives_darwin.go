//go:build darwin

package main

import (
	"os"
	"syscall"
)

// noCache has a file's reads and writes skip the file cache (F_NOCACHE): a
// model copied or a drive tested goes to the drive and back, and doesn't push
// everything else out of memory.
func noCache(f *os.File) {
	if rc, err := f.SyscallConn(); err == nil {
		_ = rc.Control(func(fd uintptr) {
			_, _, _ = syscall.Syscall(syscall.SYS_FCNTL, fd, syscall.F_NOCACHE, 1)
		})
	}
}

// volumeSpace is a mounted volume's size and the space free on it, in bytes.
func volumeSpace(mount string) (size, free int64) {
	var st syscall.Statfs_t
	if syscall.Statfs(mount, &st) != nil {
		return 0, 0
	}
	return int64(st.Blocks) * int64(st.Bsize), int64(st.Bavail) * int64(st.Bsize)
}
