//go:build darwin || linux

package main

import (
	"io/fs"
	"os"
	"runtime"
	"syscall"
	"time"
)

// openPlain opens a file or a folder and waits for nobody: a pipe that nobody writes to would hold whoever opens it for ever.
func openPlain(full string) (*os.File, error) {
	f, err := os.OpenFile(full, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err == nil && !st.Mode().IsRegular() && !st.IsDir() {
		err = &fs.PathError{Op: "open", Path: full, Err: errNoFile}
	}
	if err == nil {
		err = syscall.SetNonblock(int(f.Fd()), false) // from here on it's like any other
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// setTime gives an open file its date.
func setTime(f *os.File, at time.Time) {
	t := syscall.NsecToTimeval(at.UnixNano())
	_ = syscall.Futimes(int(f.Fd()), []syscall.Timeval{t, t})
	runtime.KeepAlive(f)
}

func dated(string, time.Time) {} // it has its date already

// numberOnDisk is a file's number on its disk.
func numberOnDisk(st fs.FileInfo) uint64 {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return s.Ino
	}
	return 0
}

// onlyRead says whether the disk a folder is on can only be read.
func onlyRead(dir string) bool {
	var st syscall.Statfs_t
	return syscall.Statfs(dir, &st) == nil && st.Flags&1 != 0 // MNT_RDONLY, ST_RDONLY
}
