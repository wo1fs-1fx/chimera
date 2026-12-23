//go:build windows

package main

import (
	"io/fs"
	"syscall"
)

// inCloudOnly says whether a file's bytes aren't on this computer: OneDrive keeps them and fetches them when
// it's read.
func inCloudOnly(info fs.FileInfo) bool {
	const offline, recall = 0x1000, 0x400000 // FILE_ATTRIBUTE_OFFLINE, FILE_ATTRIBUTE_RECALL_ON_DATA_ACCESS
	st, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && st.FileAttributes&(offline|recall) != 0
}
