//go:build !windows

package main

import "syscall"

// nilSignal asks a program whether it's there.
const nilSignal = syscall.Signal(0)
