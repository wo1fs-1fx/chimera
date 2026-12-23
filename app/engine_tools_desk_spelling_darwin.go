package main

import (
	"bytes"
	"encoding/binary"
	"syscall"
	"unsafe"
)

// diskSpelling is a path as the disk itself writes it ("": it can't say): ~/documents is ~/Documents there, and an
// accent is the one it was made with. Of a link it's the link's own name. It's asked for as a file's size is
// (getattrlist), so nothing is opened and macOS asks nobody.
func diskSpelling(p string) string {
	name, err := syscall.BytePtrFromString(p)
	if err != nil {
		return ""
	}
	// struct attrlist (sys/attr.h): which facts are wanted, here the whole path alone.
	want := struct {
		groups, _                          uint16
		common, volume, folder, file, fork uint32
	}{groups: 5, common: 0x08000000} // ATTR_BIT_MAP_COUNT, ATTR_CMN_FULLPATH
	var got [4 + 8 + 4*1024]byte // how long it all is; where the path is, and how long; the path
	const noFollow = 1           // FSOPT_NOFOLLOW
	if _, _, e := syscall.Syscall6(syscall.SYS_GETATTRLIST, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&want)), uintptr(unsafe.Pointer(&got[0])), uintptr(len(got)), noFollow, 0); e != 0 {
		return ""
	}
	at, n := 4+int(int32(binary.LittleEndian.Uint32(got[4:]))), int(binary.LittleEndian.Uint32(got[8:]))
	if at < 12 || n < 1 || at+n > len(got) {
		return ""
	}
	return string(bytes.TrimRight(got[at:at+n], "\x00"))
}
