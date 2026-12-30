//go:build !darwin && !linux

package main

// gameHolds: nobody measures it here, so only the page's own limit holds (gameHeap).
func gameHolds(int) int64 { return 0 }
