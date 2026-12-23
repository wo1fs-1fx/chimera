//go:build windows

package main

import (
	"strings"
	"syscall"
	"unsafe"
)

// windowsRegion is the country of the person's regional format, "GB": how they write dates (GetLocaleInfoEx).
func windowsRegion() string {
	const itsCountry = 0x5A // LOCALE_SISO3166CTRYNAME; no name of a locale is the person's own
	name := make([]uint16, 16)
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetLocaleInfoEx")
	if n, _, _ := proc.Call(0, itsCountry, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name))); n == 0 {
		return ""
	}
	return strings.ToUpper(syscall.UTF16ToString(name))
}
