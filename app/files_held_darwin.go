package main

import (
	"bytes"
	"encoding/binary"
	"io/fs"
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// The system's calls that go by an open file or folder and aren't in Go's own list (sys/syscall.h).
const (
	sysRenameat     = 465
	sysReadlinkat   = 473
	sysSymlinkat    = 474
	sysFclonefileat = 517
	atCWD           = -2 // AT_FDCWD: a whole path instead of a name in an open folder
)

// openedAt is where an open file or folder is on the disk now (F_GETPATH), "" for one that's gone since.
func openedAt(f *os.File) (string, bool) {
	var b [1024]byte // MAXPATHLEN
	_, _, e := syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), syscall.F_GETPATH, uintptr(unsafe.Pointer(&b[0])))
	runtime.KeepAlive(f)
	if e != 0 {
		return "", true
	}
	at, _, _ := strings.Cut(string(b[:]), "\x00")
	return at, true
}

// fdAnd is how a call finds a name in the folder: the open folder and the name, or a whole path.
func (h *heldFolder) fdAnd(name string) (uintptr, *byte, error) {
	fd := uintptr(1<<64 + atCWD)
	if h.root != nil {
		fd = h.self.Fd()
	} else {
		name = h.at(name)
	}
	p, err := syscall.BytePtrFromString(name)
	return fd, p, err
}

func renameIn(a *heldFolder, from string, b *heldFolder, to string) error {
	fa, pa, err := a.fdAnd(from)
	if err != nil {
		return err
	}
	fb, pb, err := b.fdAnd(to)
	if err != nil {
		return err
	}
	_, _, e := syscall.Syscall6(sysRenameat, fa, uintptr(unsafe.Pointer(pa)), fb, uintptr(unsafe.Pointer(pb)), 0, 0)
	runtime.KeepAlive(a)
	runtime.KeepAlive(b)
	if e != 0 {
		return &os.LinkError{Op: "rename", Old: a.at(from), New: b.at(to), Err: e}
	}
	return nil
}

// cloneFile makes a file's copy on its own disk, which shares what it holds and takes no room. Not every disk can.
func cloneFile(from *os.File, to *heldFolder, as string) error {
	fd, p, err := to.fdAnd(as)
	if err != nil {
		return err
	}
	_, _, e := syscall.Syscall6(sysFclonefileat, from.Fd(), fd, uintptr(unsafe.Pointer(p)), 0, 0, 0)
	runtime.KeepAlive(from)
	runtime.KeepAlive(to)
	if e != 0 {
		return e
	}
	return nil
}

// linkIn makes a copy of a link: where it leads, in words.
func linkIn(a *heldFolder, name string, b *heldFolder, as string) error {
	fa, pa, err := a.fdAnd(name)
	if err != nil {
		return err
	}
	fb, pb, err := b.fdAnd(as)
	if err != nil {
		return err
	}
	var leads [1025]byte
	n, _, e := syscall.Syscall6(sysReadlinkat, fa, uintptr(unsafe.Pointer(pa)), uintptr(unsafe.Pointer(&leads[0])), uintptr(len(leads)-1), 0, 0)
	if e == 0 {
		leads[n] = 0
		_, _, e = syscall.Syscall(sysSymlinkat, uintptr(unsafe.Pointer(&leads[0])), fb, uintptr(unsafe.Pointer(pb)))
	}
	runtime.KeepAlive(a)
	runtime.KeepAlive(b)
	if e != 0 {
		return &os.LinkError{Op: "symlink", Old: a.at(name), New: b.at(as), Err: e}
	}
	return nil
}

// likeIt gives a copy what else the Mac keeps with a file or a folder: its tags and the like, whether it's hidden, who
// may open it, and its dates. A lock isn't: that's put on one file, not on its copies.
func likeIt(from, to *os.File, st fs.FileInfo, perm fs.FileMode) {
	marksLike(from, to, st, func(string) bool { return true })
	_ = to.Chmod(perm)
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		times := [2]syscall.Timespec{s.Birthtimespec, s.Mtimespec}
		if !setFacts(to, factMade|factChanged, unsafe.Pointer(&times[0]), unsafe.Sizeof(times)) { // a disk that keeps only the last change
			setTime(to, st.ModTime())
		}
	}
}

// marksLike gives a file or a folder those of another's marks that keep says, and hides it when that one is hidden.
func marksLike(from, to *os.File, st fs.FileInfo, keep func(mark string) bool) {
	for _, n := range fileAttrs(from) {
		if b, ok := fileAttr(from, n); ok && keep(n) {
			_ = setFileAttr(to, n, b)
		}
	}
	if s, ok := st.Sys().(*syscall.Stat_t); ok && s.Flags&flagHidden != 0 {
		setFlags(to, flagHidden)
	}
}

// inItsPlace gives a file that's about to have another's name what stays with one that's saved anew: the Finder's tags,
// comments and icon, whether it's hidden, and the day it was made. Not what goes with the words it held. What it gives
// back is who else may do what with it, for setAccess once it has the name: that can forbid to take it away.
func inItsPlace(was, now *os.File) (access []byte) {
	st, err := was.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil
	}
	marksLike(was, now, st, func(n string) bool {
		return strings.HasPrefix(n, "com.apple.metadata:") || n == "com.apple.FinderInfo" || n == "com.apple.ResourceFork"
	})
	made := st.Sys().(*syscall.Stat_t).Birthtimespec
	setFacts(now, factMade, unsafe.Pointer(&made), unsafe.Sizeof(made))
	want, b := factList{groups: 5, common: factAccess}, make([]byte, 4<<10)
	_, _, e := syscall.Syscall6(syscall.SYS_FGETATTRLIST, was.Fd(), uintptr(unsafe.Pointer(&want)), uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0, 0)
	runtime.KeepAlive(was)
	if n := int(binary.NativeEndian.Uint32(b)); e == 0 && n > 12 && n <= len(b) { // how long it all is, where the list begins from there and how long that is
		return b[4:n]
	}
	return nil
}

func setAccess(f *os.File, access []byte) {
	setFacts(f, factAccess, unsafe.Pointer(&access[0]), uintptr(len(access)))
}

// factList is which facts of a file are asked for or given (struct attrlist, sys/attr.h).
type factList struct {
	groups, _                          uint16 // ATTR_BIT_MAP_COUNT
	common, volume, folder, file, fork uint32
}

const (
	factMade    = 0x200    // ATTR_CMN_CRTIME
	factChanged = 0x400    // ATTR_CMN_MODTIME
	factAccess  = 0x400000 // ATTR_CMN_EXTENDED_SECURITY
)

func setFacts(f *os.File, which uint32, facts unsafe.Pointer, size uintptr) bool {
	want := factList{groups: 5, common: which}
	_, _, e := syscall.Syscall6(syscall.SYS_FSETATTRLIST, f.Fd(), uintptr(unsafe.Pointer(&want)), uintptr(facts), size, 0, 0)
	runtime.KeepAlive(f)
	return e == 0
}

// The marks on a file (sys/stat.h).
const (
	flagHidden = 0x8000              // UF_HIDDEN
	flagLocked = 0x2 | 0x4 | 0x20000 // UF_IMMUTABLE, UF_APPEND, SF_IMMUTABLE
)

func setFlags(f *os.File, flags uint32) {
	syscall.Syscall(syscall.SYS_FCHFLAGS, f.Fd(), uintptr(flags), 0)
	runtime.KeepAlive(f)
}

// isLocked says whether a file is locked, as the Finder's Get Info does it: it can't be moved, changed or taken away.
func isLocked(st fs.FileInfo) bool {
	s, ok := st.Sys().(*syscall.Stat_t)
	return ok && s.Flags&flagLocked != 0
}

// unlock takes a lock off something Chimera made.
func unlock(h *heldFolder, name string) {
	st, err := h.lstat(name)
	if err != nil || !isLocked(st) {
		return
	}
	if f, err := h.open(name); err == nil {
		setFlags(f, st.Sys().(*syscall.Stat_t).Flags&^uint32(flagLocked))
		f.Close()
	}
}

// fileAttrs are the names of what's kept with a file beside what it holds: its tags, where it came from.
func fileAttrs(f *os.File) []string {
	n, _, e := syscall.Syscall6(syscall.SYS_FLISTXATTR, f.Fd(), 0, 0, 0, 0, 0)
	if e != 0 || n == 0 {
		return nil
	}
	b := make([]byte, n)
	n, _, e = syscall.Syscall6(syscall.SYS_FLISTXATTR, f.Fd(), uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0, 0, 0)
	runtime.KeepAlive(f)
	if e != 0 {
		return nil
	}
	return strings.Split(string(bytes.TrimRight(b[:n], "\x00")), "\x00")
}

func fileAttr(f *os.File, name string) ([]byte, bool) {
	p, err := syscall.BytePtrFromString(name)
	if err != nil {
		return nil, false
	}
	n, _, e := syscall.Syscall6(syscall.SYS_FGETXATTR, f.Fd(), uintptr(unsafe.Pointer(p)), 0, 0, 0, 0)
	if e != 0 {
		return nil, false
	}
	b := make([]byte, n+1)
	n, _, e = syscall.Syscall6(syscall.SYS_FGETXATTR, f.Fd(), uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&b[0])), n, 0, 0)
	runtime.KeepAlive(f)
	return b[:min(int(n), len(b))], e == 0
}

func setFileAttr(f *os.File, name string, b []byte) error {
	p, err := syscall.BytePtrFromString(name)
	if err != nil {
		return err
	}
	b = append(b, 0) // so there's always a first one to point at
	_, _, e := syscall.Syscall6(syscall.SYS_FSETXATTR, f.Fd(), uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)-1), 0, 0)
	runtime.KeepAlive(f)
	if e != 0 {
		return e
	}
	return nil
}

func keepsNumbers(string) bool { return true }

// diskKind is what kind of disk a folder is on: apfs, hfs, exfat, msdos (FAT) and the like.
func diskKind(dir string) string {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		return ""
	}
	var b strings.Builder
	for _, c := range st.Fstypename {
		if c == 0 {
			break
		}
		b.WriteByte(byte(c))
	}
	return b.String()
}

// datesNames says whether a file on the disk a folder is on gets the day's date with a new name.
func datesNames(dir string) bool { return diskKind(dir) == "msdos" }

// marksBeside says whether the disk a folder is on keeps a file's marks in another one beside it (besideAnother).
func marksBeside(dir string) bool { k := diskKind(dir); return k == "msdos" || k == "exfat" }

func bornAt(st fs.FileInfo) time.Time {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		return time.Unix(s.Birthtimespec.Unix())
	}
	return time.Time{}
}
