//go:build !darwin

package main

func systemMemory() (memoryRead, bool) { return memoryRead{}, false }

func programsHold(int) int64 { return 0 }

func treeHolds(int) int64 { return 0 }
