//go:build darwin

package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// driveFull says whether a write failed because the drive has no room left.
func driveFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}

// smallFilesOnly says whether the drive at a path has a format that can't hold files over 4 GB (FAT, as old
// USB sticks come).
func smallFilesOnly(path string) bool {
	var st syscall.Statfs_t
	if syscall.Statfs(path, &st) != nil {
		return false
	}
	name := []byte{}
	for _, c := range st.Fstypename {
		if c == 0 {
			break
		}
		name = append(name, byte(c))
	}
	return string(name) == "msdos"
}

// canWrite says whether files can be put in a folder.
func canWrite(dir string) bool { return syscall.Access(dir, 2) == nil }

// onDrive is the room a file takes on its drive: one that's on its way has holes.
func onDrive(st os.FileInfo) int64 {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return s.Blocks * 512
	}
	return st.Size()
}

// noBackup keeps a folder out of Time Machine: a model can be downloaded again, and each would be copied whole.
// Just after a restart macOS takes ten seconds and more over it, so no download waits for it. A variable, for tests.
var noBackup = func(dir string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "/usr/bin/tmutil", "addexclusion", dir).CombinedOutput(); err != nil {
		log.Printf("big models: %s stays in Time Machine's backups: %v %s", dir, err, out)
	}
}
