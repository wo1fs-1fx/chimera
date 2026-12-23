//go:build windows

package main

import (
	"testing"
	"time"
)

// The country Windows gives is the one PowerShell gives.
func TestTheRegionWindowsIsSetTo(t *testing.T) {
	want := runOut(time.Minute, "powershell.exe", "-NoProfile", "-Command", "[Globalization.RegionInfo]::new((Get-Culture).Name).TwoLetterISORegionName")
	if got := windowsRegion(); got == "" || got != want {
		t.Errorf("it's %q, and PowerShell says %q", got, want)
	}
}
