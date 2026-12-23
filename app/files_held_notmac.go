//go:build !darwin

package main

import (
	"errors"
	"io/fs"
	"os"
)

func cloneFile(*os.File, *heldFolder, string) error { return errors.ErrUnsupported }

// likeIt gives a copy who may open the file, and its date.
func likeIt(_, to *os.File, st fs.FileInfo, perm fs.FileMode) {
	_ = to.Chmod(perm)
	setTime(to, st.ModTime())
}

func inItsPlace(_, _ *os.File) []byte { return nil }

func setAccess(*os.File, []byte) {}

func datesNames(string) bool { return false }

func marksBeside(string) bool { return false }

func isLocked(fs.FileInfo) bool { return false }

func unlock(*heldFolder, string) {}

func fileAttr(*os.File, string) ([]byte, bool) { return nil, false }

func setFileAttr(*os.File, string, []byte) error { return nil }
