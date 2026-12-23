package main

// Which of a Linux computer's browsers Chimera can open its hidden pages in (cdp.go), and what it says there when
// there's none. On a Mac or a PC that's elsewhere: Windows always has Edge.

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// linuxChromes is where they are on the PATH, best first. A Chromium that's a snap, as Ubuntu's own is, isn't one
// of them (snap says it's there): over /tmp, where Chimera makes a hidden page's profile, snapd mounts another folder
// for every snap, one that only root can look into (snap-confine's setup_private_tmp). So the file that says how to
// reach the page would be written where Chimera never sees it, and each check would wait until its time was up.
func linuxChromes(look func(string) (string, error)) (tries []string, snap bool) {
	for _, n := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge"} {
		p, err := look(n)
		switch {
		case err != nil:
		case isSnap(p):
			snap = true
		default:
			tries = append(tries, p)
		}
	}
	return tries, snap
}

// isSnap says whether a program starts a snap: the ones in /snap/bin are links to the snap command, and Ubuntu's
// chromium-browser is a script that starts the one there.
func isSnap(p string) bool {
	if real, err := filepath.EvalSymlinks(p); strings.HasPrefix(p, "/snap/") || err == nil && (filepath.Base(real) == "snap" || strings.HasPrefix(real, "/snap/")) {
		return true
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 4096)
	n, _ := io.ReadFull(f, head)
	return bytes.HasPrefix(head[:n], []byte("#!")) && bytes.Contains(head[:n], []byte("/snap/bin/"))
}

// getChrome goes after a sentence that says there's no Chrome here: on Linux, where to get one that works.
func getChrome() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	_, snap := linuxChromes(exec.LookPath)
	return chromeWords(snap)
}

func chromeWords(snap bool) string {
	if snap {
		return " (Ubuntu's own Chromium can't do this; Google Chrome, from google.com/chrome, can)"
	}
	return " (Google Chrome, from google.com/chrome, does it)"
}
