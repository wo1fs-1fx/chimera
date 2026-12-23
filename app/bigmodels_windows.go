package main

import (
	"os"
	"syscall"
)

// On Windows a file is made one with holes by a call of its own. Without it, writing far into a new file first fills
// everything before with zeros: some minutes for a model's part, whose pieces come side by side.
func init() {
	withHoles = func(f *os.File) {
		if c, err := f.SyscallConn(); err == nil {
			_ = c.Control(func(h uintptr) {
				var n uint32
				_ = syscall.DeviceIoControl(syscall.Handle(h), 0x900c4, nil, 0, nil, 0, &n, nil) // FSCTL_SET_SPARSE
			})
		}
	}
}
