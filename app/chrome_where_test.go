//go:build !windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

// On Linux the browser for hidden pages is Google Chrome, or a Chromium that isn't a snap: Ubuntu's own is one, and
// what it's told to keep in /tmp it keeps where nobody else sees it, so a check would wait for it until its time was up.
func TestUbuntusOwnChromiumIsPassedOver(t *testing.T) {
	root := t.TempDir()
	put := func(name, what string) string {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(what), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	link := func(name, to string) string {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	snapd := put("usr/bin/snap", "\x7fELF snapd's command")
	ubuntu := link("snap/bin/chromium", snapd)
	// Ubuntu's chromium-browser package, which only starts that one.
	wrapper := put("usr/bin/chromium-browser", "#!/bin/sh\n\nif ! [ -x /snap/bin/chromium ]; then\n    echo \"Command '$0' requires the chromium snap to be installed.\" >&2\n    exit 1\nfi\n\nexec /snap/bin/chromium \"$@\"\n")
	debian := put("debian/chromium", "#!/bin/sh\n\n# Chromium launcher\nLIBDIR=/usr/lib/chromium\nexec $LIBDIR/chromium \"$@\"\n")
	google := link("usr/bin/google-chrome", put("opt/google/chrome/google-chrome", "#!/bin/bash\nexec \"$HERE/chrome\" \"$@\"\n"))
	pipe := filepath.Join(root, "gone")

	for _, c := range []struct {
		what string
		path map[string]string
		want []string
		snap bool
	}{
		{"none", nil, nil, false},
		{"Ubuntu's alone", map[string]string{"chromium": ubuntu, "chromium-browser": wrapper}, nil, true},
		{"its script, with the snap gone", map[string]string{"chromium-browser": wrapper}, nil, true},
		{"Google's beside it", map[string]string{"google-chrome": google, "chromium": ubuntu}, []string{google}, true},
		{"Debian's own", map[string]string{"chromium": debian}, []string{debian}, false},
		{"one that's gone since", map[string]string{"microsoft-edge": pipe}, []string{pipe}, false},
	} {
		start := time.Now()
		got, snap := linuxChromes(func(n string) (string, error) {
			if p := c.path[n]; p != "" {
				return p, nil
			}
			return "", errors.New("not found")
		})
		if !slices.Equal(got, c.want) || snap != c.snap || time.Since(start) > time.Second {
			t.Errorf("%s: %q, a snap %v (want %q, %v)", c.what, got, snap, c.want, c.snap)
		}
	}
}

// Where there's none the sentence says what to get on Linux. On a Mac there's a button for it, and Windows has Edge.
func TestWithNoChromeLinuxIsToldWhichToGet(t *testing.T) {
	if s := chromeWords(false); s != " (Google Chrome, from google.com/chrome, does it)" {
		t.Errorf("none at all: %q", s)
	}
	if s := chromeWords(true); s != " (Ubuntu's own Chromium can't do this; Google Chrome, from google.com/chrome, can)" {
		t.Errorf("Ubuntu's own there: %q", s)
	}
	if s := getChrome(); (s != "") != (runtime.GOOS == "linux") {
		t.Errorf("on %s: %q", runtime.GOOS, s)
	}
}
