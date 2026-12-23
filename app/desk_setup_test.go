package main

import "os"

// No test of this package touches the clipboard, screen, messages or apps of the computer it runs on: the programs
// that would (desk.go) aren't there for it, nor are the apps. A test that needs some puts stand-ins in a folder
// (deskPrograms).
func init() {
	os.Setenv("CHIMERA_DESK_PROGRAMS", "")
	macAppFolders = func() []string { return nil }
	linuxAppFolders = func() []string { return nil }
	procNames = func() []string { return nil }
}
