//go:build !darwin

package main

// What load_darwin.go asks of a Mac: there's none here.

func macGPUTimes() (map[int]uint64, bool)     { return nil, false }
func macGPUBusy() int                         { return -1 }
func macTicks() (busy, total uint64, ok bool) { return 0, 0, false }
func macMemUsed() float64                     { return -1 }
