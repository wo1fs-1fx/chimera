//go:build !darwin && !windows

package main

import "io/fs"

// inCloudOnly says whether a file's bytes aren't on this computer: never on Linux.
func inCloudOnly(info fs.FileInfo) bool { return false }
