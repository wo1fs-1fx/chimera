package main

import (
	"syscall"
	"unsafe"
)

// exchangeFiles has two files or folders on one disk trade places, in one step (renameatx_np with
// RENAME_SWAP): there's no moment without either.
func exchangeFiles(a, b string) error {
	pa, err := syscall.BytePtrFromString(a)
	if err != nil {
		return err
	}
	pb, err := syscall.BytePtrFromString(b)
	if err != nil {
		return err
	}
	const (
		renameatx  = 488 // SYS_renameatx_np
		renameSwap = 2
	)
	here := -2 // AT_FDCWD
	if _, _, e := syscall.Syscall6(renameatx, uintptr(here), uintptr(unsafe.Pointer(pa)), uintptr(here), uintptr(unsafe.Pointer(pb)), renameSwap, 0); e != 0 {
		return e
	}
	return nil
}
