package main

import (
	"fmt"
	"io/fs"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

// openedAt is where an open file or folder is on the disk now, as the system tells of it.
func openedAt(f *os.File) (string, bool) {
	at, err := os.Readlink(fmt.Sprintf("/proc/self/fd/%d", f.Fd()))
	runtime.KeepAlive(f)
	return at, err == nil
}

// fdAnd is how a call finds a name in the folder: the open folder and the name, or a whole path.
func (h *heldFolder) fdAnd(name string) (int, string) {
	if h.root == nil {
		return -100, h.at(name) // AT_FDCWD
	}
	return int(h.self.Fd()), name
}

func renameIn(a *heldFolder, from string, b *heldFolder, to string) error {
	fa, na := a.fdAnd(from)
	fb, nb := b.fdAnd(to)
	err := syscall.Renameat(fa, na, fb, nb)
	runtime.KeepAlive(a)
	runtime.KeepAlive(b)
	if err != nil {
		return &os.LinkError{Op: "rename", Old: a.at(from), New: b.at(to), Err: err}
	}
	return nil
}

// linkIn makes a copy of a link: where it leads, in words.
func linkIn(a *heldFolder, name string, b *heldFolder, as string) error {
	fa, na := a.fdAnd(name)
	fb, nb := b.fdAnd(as)
	pa, e1 := syscall.BytePtrFromString(na)
	pb, e2 := syscall.BytePtrFromString(nb)
	if e1 != nil || e2 != nil {
		return syscall.EINVAL
	}
	var leads [4097]byte
	n, _, e := syscall.Syscall6(syscall.SYS_READLINKAT, uintptr(fa), uintptr(unsafe.Pointer(pa)), uintptr(unsafe.Pointer(&leads[0])), uintptr(len(leads)-1), 0, 0)
	if e == 0 {
		leads[n] = 0
		_, _, e = syscall.Syscall(syscall.SYS_SYMLINKAT, uintptr(unsafe.Pointer(&leads[0])), uintptr(fb), uintptr(unsafe.Pointer(pb)))
	}
	runtime.KeepAlive(a)
	runtime.KeepAlive(b)
	if e != 0 {
		return &os.LinkError{Op: "symlink", Old: a.at(name), New: b.at(as), Err: e}
	}
	return nil
}

// keepsNumbers says whether the disk a folder is on gives a file a number that stays: Linux makes them up for a
// stick (FAT, exFAT) and for what a program shows as a disk (FUSE), anew each time.
func keepsNumbers(dir string) bool {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		return false
	}
	switch uint32(st.Type) {
	case 0x4d44, 0x2011bab0, 0x65735546:
		return false
	}
	return true
}

func bornAt(fs.FileInfo) time.Time { return time.Time{} }
