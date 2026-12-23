package main

// Programs from the web stay known as that wherever organize_files puts them. download_file keeps a list of those it
// saved, and no tool opens or runs one (engine_tools_download.go): one that's moved, copied, put in the Trash and
// taken back, or put in a zip and out again, is on it still.

import (
	"io/fs"
	"path/filepath"
	"slices"
)

// webMoved keeps the list right after a change: what was at from is at to now, or there as well. things is what
// went into a zip.
func webMoved(dataDir, do, from, to string, things []zipThing) {
	if dataDir == "" || to == "" {
		return
	}
	switch do {
	case "move", "copy", "trash":
		movedSaved(dataDir, from, to)
	case "zip":
		if slices.ContainsFunc(savedPrograms(dataDir), func(p string) bool {
			return slices.ContainsFunc(things, func(x zipThing) bool { return inDir(x.full, p) })
		}) {
			noteSavedProgram(dataDir, to)
		}
	case "unzip":
		if !isSavedProgram(dataDir, from) {
			return
		}
		n := 0
		_ = filepath.WalkDir(to, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			if _, _, runs := whatItIs(d.Name(), "", readHead(p, 4096)); runs {
				if noteSavedProgram(dataDir, p); n == 200 {
					return fs.SkipAll
				}
				n++
			}
			return nil
		})
	}
}
