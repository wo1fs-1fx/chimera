//go:build darwin

package main

import (
	"io/fs"
	"syscall"
)

// inCloudOnly says whether a file's bytes aren't on this Mac: iCloud keeps them and fetches them when it's read
// (macOS's dataless files).
func inCloudOnly(info fs.FileInfo) bool {
	const dataless = 0x40000000 // SF_DATALESS
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && st.Flags&dataless != 0
}
