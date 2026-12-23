package main

// What a Linux desktop knows of Chimera: its entry among the apps (chimera.desktop) and its icon, in the
// person's own folders (~/.local/share). The dock ties Chimera's window (linux_window.go) to that entry by its
// name, shows its icon, and opens Chimera with it.
//
// They're put there the first time such a window opens. After that an entry of Chimera's own is only kept up
// with where its program is; one that someone changed, or that was there before, is theirs and stays as it is.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// deskName is the entry's name and the window's (chimera-window.py's NAME).
const deskName = "chimera"

// deskIcons are the icons' sizes and where each is in the page's files.
var deskIcons = []struct {
	size int
	file string
}{{192, "web/img/icon-192.png"}, {512, "web/img/icon-512.png"}}

// The last two lines of an entry Chimera wrote: the sums of the icons it put there with it, and of the
// entry's own text up to that line. An entry whose sum doesn't fit was changed by someone.
const (
	deskIconSums = "X-Chimera-Icons="
	deskSum      = "X-Chimera-Entry="
)

var deskMu sync.Mutex

// putDesktopEntry keeps Chimera's entry among this desktop's apps right. A window has opened: anew, the entry is
// made if there's none. As Chimera starts, only one of its own is brought up to date: it moved, or it's from a
// time when Chimera opened in the browser here.
func (a *App) putDesktopEntry(anew bool) {
	if !onLinux || !a.holdsFolder || realDir(a.dataDir) != realDir(defaultDataDir()) {
		return // a copy on another folder, for a test say, isn't the one to open from there
	}
	exe, err := os.Executable()
	if err != nil || !lastingPlace(exe) || !fileExists(exe) {
		return
	}
	share := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(share) {
		if homeDir() == "" {
			return
		}
		share = filepath.Join(homeDir(), ".local", "share")
	}
	wrote, err := writeDesktopEntry(share, exe, anew)
	switch {
	case err != nil:
		log.Printf("Chimera's entry among the apps: %v", err)
	case wrote:
		log.Printf("Chimera's entry among the apps opens %s", exe)
	}
}

// lastingPlace says whether a program will still be where it is tomorrow: one opened out of an archive
// is in a folder that goes away.
func lastingPlace(exe string) bool {
	for _, d := range []string{os.TempDir(), "/tmp", "/var/tmp", "/run", "/proc", os.Getenv("XDG_CACHE_HOME"), filepath.Join(homeDir(), ".cache")} {
		if filepath.IsAbs(d) && strings.HasPrefix(exe, filepath.Clean(d)+"/") {
			return false
		}
	}
	return true
}

// writeDesktopEntry writes the entry for the program at exe, and its icons, into share (~/.local/share): whether
// there was anything to write.
func writeDesktopEntry(share, exe string, anew bool) (bool, error) {
	deskMu.Lock()
	defer deskMu.Unlock()
	path := filepath.Join(share, "applications", deskName+".desktop")
	old, err := readOwnFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if !anew {
			return false, nil
		}
	case err != nil:
		return false, err
	case !ownDesktopEntry(string(old), share):
		return false, nil // someone else's
	}
	sums := entryLine(string(old), deskIconSums)
	theme := filepath.Join(share, "icons", "hicolor")
	var now []string
	drawn := false
	for _, icon := range deskIcons {
		b, err := webFS.ReadFile(icon.file)
		if err != nil {
			return false, err
		}
		size := strconv.Itoa(icon.size)
		at := filepath.Join(theme, size+"x"+size, "apps", deskName+".png")
		there, err := readOwnFile(at)
		switch {
		case err == nil && bytes.Equal(there, b):
		case errors.Is(err, fs.ErrNotExist), err == nil && slices.Contains(strings.Split(sums, ","), shortSum(there)):
			if err := writeFileAtomic(at, b); err != nil {
				return false, err
			}
			drawn = true
		default:
			continue // another program's icon of that name
		}
		now = append(now, shortSum(b))
	}
	if drawn {
		// The desktop looks through its icons again when their folder has changed.
		_ = os.Chtimes(theme, time.Now(), time.Now())
	}
	text, err := desktopEntry(exe, now)
	if err != nil {
		return false, err
	}
	if text == string(old) {
		return drawn, nil
	}
	return true, writeFileAtomic(path, []byte(text))
}

// readOwnFile reads a plain file: a link somebody made there isn't Chimera's to write through or replace.
func readOwnFile(path string) ([]byte, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > 4<<20 {
		return []byte(path), nil // whatever it is, it isn't Chimera's
	}
	return os.ReadFile(path)
}

// desktopEntry is the entry's text for the program at exe.
func desktopEntry(exe string, icons []string) (string, error) {
	if !filepath.IsAbs(exe) || strings.ContainsFunc(exe, func(c rune) bool { return c < ' ' || c == 0x7f }) {
		return "", fmt.Errorf("can't name the program %q in it", exe)
	}
	text := "[Desktop Entry]\n" +
		"Type=Application\n" +
		"Name=Chimera\n" +
		"Comment=Open Chimera\n" +
		"Exec=" + deskString(deskArgument(exe)) + "\n" +
		"TryExec=" + deskString(exe) + "\n" +
		"Icon=" + deskName + "\n" +
		"Terminal=false\n" +
		"Categories=Utility;\n" +
		"StartupNotify=true\n" +
		"StartupWMClass=" + deskName + "\n" +
		"SingleMainWindow=true\n" +
		deskIconSums + strings.Join(icons, ",") + "\n"
	return text + deskSum + shortSum([]byte(text)) + "\n", nil
}

// deskArgument is a program's path as an entry's Exec takes it: quoted if it has to be, with the characters
// that would mean something else held back.
func deskArgument(path string) string {
	path = strings.ReplaceAll(path, "%", "%%")
	if !strings.ContainsAny(path, " \"'\\><~|&;$*?#()`") {
		return path
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", "$", `\$`).Replace(path) + `"`
}

// deskString is a text as an entry holds it.
func deskString(s string) string { return strings.ReplaceAll(s, `\`, `\\`) }

// ownDesktopEntry says whether Chimera wrote an entry and nobody has changed it since. The setup script for
// Linux made one, too, before Chimera had a window here: it opens the page in the browser.
func ownDesktopEntry(text, share string) bool {
	if text == "[Desktop Entry]\nType=Application\nName=Chimera\nComment=Open Chimera\nExec=xdg-open http://127.0.0.1:7470\n"+
		"Icon="+filepath.Join(share, "icons", deskName+".png")+"\nCategories=Utility;\n" {
		return true
	}
	at := strings.LastIndex(text, "\n"+deskSum)
	return at >= 0 && text[at+1:] == deskSum+shortSum([]byte(text[:at+1]))+"\n"
}

// entryLine is what follows a key at the start of a line, "" when there's no such line.
func entryLine(text, key string) string {
	for line := range strings.Lines(text) {
		if rest, ok := strings.CutPrefix(line, key); ok {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

func shortSum(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}
