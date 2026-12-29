//go:build !darwin && !linux

package main

import (
	"io/fs"
	"os"
	"syscall"
	"time"
)

// openedAt: Windows isn't asked. No program of a model's is kept to a folder there, so none has to go round.
func openedAt(*os.File) (string, bool) { return "", false }

// openPlain: a pipe isn't in a folder on Windows.
func openPlain(full string) (*os.File, error) { return os.Open(full) }

func renameIn(a *heldFolder, from string, b *heldFolder, to string) error {
	return renameOver(a.at(from), b.at(to)) // util.go
}

func linkIn(a *heldFolder, name string, b *heldFolder, as string) error {
	leads, err := os.Readlink(a.at(name))
	if err != nil {
		return err
	}
	return os.Symlink(leads, b.at(as))
}

func setTime(*os.File, time.Time) {}

// dated gives a file its date once it's closed: closing it would give it another.
func dated(full string, at time.Time) { _ = os.Chtimes(full, at, at) }

func keepsNumbers(string) bool { return false }

func numberOnDisk(fs.FileInfo) uint64 { return 0 }

func bornAt(st fs.FileInfo) time.Time {
	if s, ok := st.Sys().(*syscall.Win32FileAttributeData); ok {
		return time.Unix(0, s.CreationTime.Nanoseconds())
	}
	return time.Time{}
}

func onlyRead(string) bool { return false }
