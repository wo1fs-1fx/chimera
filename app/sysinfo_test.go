package main

import "testing"

// A PC's case, as its maker names it (SMBIOS), decides between the laptop's icon and the desktop's.
func TestPortableChassis(t *testing.T) {
	for out, want := range map[string]bool{"10\n": true, "9": true, "31": true, "3 10": true, "3": false, "7\n": false, "35": false, "": false, "unknown": false} {
		if got := portableChassis(out); got != want {
			t.Errorf("portableChassis(%q) = %v", out, got)
		}
	}
}
