package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

func diskNumber(fs.FileInfo) (uint64, bool) { return 0, false }

// shFileOp is SHFILEOPSTRUCTW as 64-bit Windows lays it out.
type shFileOp struct {
	hwnd    uintptr
	do      uint32
	_       uint32
	from    *uint16
	to      *uint16
	flags   uint16
	_       uint16
	aborted int32
	names   uintptr
	title   *uint16
}

var shFileOperation = syscall.NewLazyDLL("shell32.dll").NewProc("SHFileOperationW")

// trashOnWindows puts a thing in the Recycle Bin. Where Windows would delete it for good instead (too big for the
// Bin, a disk with none), it asks the person itself.
func trashOnWindows(full string) (string, error) {
	const (
		foDelete          = 3
		fofSilent         = 0x4
		fofNoConfirmation = 0x10
		fofAllowUndo      = 0x40
		fofNoErrorUI      = 0x400
		fofWantNukeWarn   = 0x4000
	)
	if strings.HasPrefix(filepath.VolumeName(full), `\\`) {
		return "", errNoTrash
	}
	name, err := syscall.UTF16FromString(full)
	if err != nil {
		return "", err
	}
	name = append(name, 0) // a list of names ends with an empty one
	at := time.Now()
	op := shFileOp{do: foDelete, from: &name[0], flags: fofSilent | fofNoConfirmation | fofAllowUndo | fofNoErrorUI | fofWantNukeWarn}
	r, _, _ := shFileOperation.Call(uintptr(unsafe.Pointer(&op)))
	if r != 0 || op.aborted != 0 {
		return "", errors.New("Windows wouldn't put it in the Recycle Bin")
	}
	if _, err := os.Lstat(full); err == nil {
		return "", errors.New("Windows wouldn't put it in the Recycle Bin")
	}
	return inBin(full, at.Add(-5*time.Second)), nil
}

// inBin finds what was just put in the Recycle Bin from a path: beside each thing's $R file there's a $I file that
// says where it came from.
func inBin(full string, since time.Time) string {
	notes, _ := filepath.Glob(filepath.Join(filepath.VolumeName(full)+`\`, "$Recycle.Bin", "*", "$I*"))
	best, when := "", since
	for _, n := range notes {
		b, err := os.ReadFile(n)
		if err != nil {
			continue
		}
		if from, at := binNote(b); strings.EqualFold(from, full) && !at.Before(when) {
			best, when = filepath.Join(filepath.Dir(n), "$R"+strings.TrimPrefix(filepath.Base(n), "$I")), at
		}
	}
	return best
}

func forgetInBin(from string) {
	if base, ok := strings.CutPrefix(filepath.Base(from), "$R"); ok {
		os.Remove(filepath.Join(filepath.Dir(from), "$I"+base))
	}
}
