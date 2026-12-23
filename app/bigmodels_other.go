//go:build !darwin

package main

import (
	"errors"
	"os"
	"runtime"
	"syscall"
)

// driveFull says whether a write failed because the drive has no room left.
func driveFull(err error) bool {
	if runtime.GOOS == "windows" { // ERROR_HANDLE_DISK_FULL, ERROR_DISK_FULL
		return errors.Is(err, syscall.Errno(39)) || errors.Is(err, syscall.Errno(112))
	}
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}

// Other drives than the computer's own are offered on a Mac only (bigmodels_places.go), so nothing needs to know
// this of one.
func smallFilesOnly(string) bool { return false }
func canWrite(string) bool       { return true }

// onDrive is the room a file takes on its drive.
func onDrive(st os.FileInfo) int64 { return st.Size() }

// noBackup keeps a folder out of the backups: only a Mac's Time Machine takes everything by itself.
var noBackup = func(string) {}
