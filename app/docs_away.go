package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// docs_away.go: a collection's folder that can't be read just now, as its drive isn't plugged in or the system keeps
// Chimera out, keeps what was indexed from it. Index again used to empty it, and everything had to be read and
// numbered anew once the drive was back.

// mountRoots is where a system puts drives that come and go, and how many folders down each has its own.
var mountRoots = map[string]int{"/Volumes": 1, "/mnt": 1, "/media": 2, "/run/media": 2}

// driveAway names the drive p is on when it isn't there now ("" when it is, or when p is on none that comes and goes).
func driveAway(p string) string {
	if v := filepath.VolumeName(p); v != "" { // Windows: E: or \\server\share
		if fileExists(v + string(filepath.Separator)) {
			return ""
		}
		return v
	}
	for root, deep := range mountRoots {
		rest, ok := strings.CutPrefix(p, root+"/")
		if !ok {
			continue
		}
		parts := strings.Split(rest, "/")
		if len(parts) < deep {
			continue
		}
		if in, err := os.ReadDir(filepath.Join(root, filepath.Join(parts[:deep]...))); os.IsNotExist(err) || err == nil && len(in) == 0 {
			return parts[deep-1] // its folder is gone, or left there with nothing in it
		}
	}
	return ""
}

// awayWhy is why p, a collection's folder or one in it, can't be read just now, as err says; "" when it's gone for good.
func awayWhy(p string, err error) string {
	if d := driveAway(p); d != "" {
		return d + " isn't plugged in"
	}
	if err == nil || os.IsNotExist(err) {
		return ""
	}
	if letIn(p, err) != "" {
		return "macOS doesn't let Chimera read " + filepath.Base(p)
	}
	return "Chimera couldn't read " + filepath.Base(p) + " (" + osWords(err) + ")"
}

// letIn is what to do about p when it's macOS itself that keeps Chimera out of it ("" otherwise).
func letIn(p string, err error) string {
	if macDoor(p, err) == "" {
		return ""
	}
	return " Let it in under System Settings, Privacy & Security, Files and Folders."
}

// filesUnder is which of the files an index has are p or in it, in order.
func filesUnder(recs map[string]docFileRec, p string) []string {
	var out []string
	in := strings.TrimSuffix(p, string(filepath.Separator)) + string(filepath.Separator)
	for f := range recs {
		if f == p || strings.HasPrefix(f, in) {
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out
}
