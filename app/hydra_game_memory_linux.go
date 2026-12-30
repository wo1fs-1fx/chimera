package main

import "os"

var gameProcs = gameProc{dir: "/proc", read: os.ReadFile}

// gameHolds is what a Chrome and its helpers hold: of each program in its group what's its own, also when it was written out.
func gameHolds(group int) int64 { return gameProcs.holds(group) }
