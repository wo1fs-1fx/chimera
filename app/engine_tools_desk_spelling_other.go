//go:build !darwin

package main

// diskSpelling is a path as the disk itself writes it: Windows gives it with the links followed, and on Linux a name
// has one spelling.
func diskSpelling(string) string { return "" }
