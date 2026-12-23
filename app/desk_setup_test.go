package main

import (
	"encoding/json"
	"os"
	"testing"
)

// No test of this package touches the clipboard, screen, messages or apps of the computer it runs on: the programs
// that would (desk.go) aren't there for it, nor are the apps. A test that needs some puts stand-ins in a folder
// (deskPrograms).
func init() {
	os.Setenv("CHIMERA_DESK_PROGRAMS", "")
	macAppFolders = func() []string { return nil }
	linuxAppFolders = func() []string { return nil }
	procNames = func() []string { return nil }
}

// runIt calls run_command with a command line, and with more arguments when given (as JSON pairs).
func (b *deskBench) runIt(line string, more ...string) (res, shown string, bad bool, asked []Ask) {
	b.t.Helper()
	j, _ := json.Marshal(line)
	args := `{"command":` + string(j)
	for _, m := range more {
		args += "," + m
	}
	return b.call("run_command", args+"}")
}

// needsFence skips a test of the real fence where this computer has none.
func needsFence(t *testing.T) {
	t.Helper()
	if !canFence() {
		t.Skip("no fence for commands on this computer")
	}
}
