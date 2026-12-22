package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A PC's case, as its maker names it (SMBIOS), decides between the laptop's icon and the desktop's.
func TestPortableChassis(t *testing.T) {
	for out, want := range map[string]bool{"10\n": true, "9": true, "31": true, "3 10": true, "3": false, "7\n": false, "35": false, "": false, "unknown": false} {
		if got := portableChassis(out); got != want {
			t.Errorf("portableChassis(%q) = %v", out, got)
		}
	}
}

// An iMac Pro on Linux says its case is a laptop's, and has no battery but its keyboard's.
func TestALaptopHasABatteryOfItsOwn(t *testing.T) {
	list := func(supplies ...[3]string) string {
		dir := t.TempDir()
		for _, s := range supplies {
			if err := os.MkdirAll(filepath.Join(dir, s[0]), 0o755); err != nil {
				t.Fatal(err)
			}
			for f, v := range map[string]string{"type": s[1], "scope": s[2]} {
				if v != "" {
					if err := os.WriteFile(filepath.Join(dir, s[0], f), []byte(v+"\n"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
		return dir
	}
	mains, keyboard := [3]string{"ADP1", "Mains", ""}, [3]string{"hid-aa:bb-battery", "Battery", "Device"}
	for name, c := range map[string]struct {
		dir  string
		want bool
	}{
		"a laptop":                     {list(mains, [3]string{"BAT0", "Battery", ""}), true},
		"one that says whose it is":    {list(keyboard, [3]string{"BAT1", "Battery", "System"}), true},
		"an iMac with its keyboard":    {list(mains, keyboard), false},
		"a desktop with nothing there": {list(), false},
		"nothing that can be read":     {filepath.Join(t.TempDir(), "none"), true},
	} {
		if got := ownBattery(c.dir); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
