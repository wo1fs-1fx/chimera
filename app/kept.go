package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
)

// Two files say which computer this is and which network it's in: config.json, and hub.json where the network is hosted.
// Each is written whole. But when the power goes, or the system crashes, a file may be left with its name and without its
// words: empty, cut off or full of zeros. Chimera then came up as a new computer, out of its network, and a host as one
// that none of the others knew. So the one that was read at the last start is kept beside it.

// readOrLast reads one of them into v: the file, or when it can't be read, the one of the last start (the other is put aside).
// False when there's nothing to read, as on a new computer.
func readOrLast(path string, v any) bool {
	last := path + ".last"
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	if err != nil || !json.Valid(b) {
		log.Printf("%s can't be read: the one of the last start is taken, and this one is kept as %[1]s.unreadable", filepath.Base(path))
		_ = os.Rename(path, path+".unreadable")
		if b, err = os.ReadFile(last); err != nil || !json.Valid(b) {
			return false
		}
	} else if was, _ := os.ReadFile(last); !bytes.Equal(was, b) && writeFileAtomic(last, b) == nil {
		toDisk(last)
	}
	_ = json.Unmarshal(b, v)
	return true
}

// toDisk has a file's words on the drive before anything else happens to them.
func toDisk(path string) {
	if f, err := os.Open(path); err == nil {
		_ = f.Sync()
		f.Close()
	}
}
