//go:build !darwin

package main

// programWrote is what a program has written to files so far. (A chat has a Blender of its own on a Mac only.)
func programWrote(int) int64 { return 0 }
