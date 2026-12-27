package main

import (
	"errors"
	"log"
	"os/exec"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// A program that takes more and more memory takes a whole Mac down with it: macOS writes everything else out to the
// disk, and starts again when there's nowhere left to put it. A script a model wrote, a command, Blender or a picture
// tool could do that to someone's computer. So while one of those runs, Chimera looks once a second how much has been
// written out since it began, and when that's half of all the memory there is, ends the one that holds the most.
// Linux ends such a program by itself and Windows gives it no more, so there Chimera leaves it to them.

// memoryRead is how the computer's memory is doing, in bytes.
type memoryRead struct {
	all   int64 // what the computer has
	out   int64 // what's been written out to the disk
	short bool  // the system says it's running out
}

// A test puts its own in.
var (
	readMemory = systemMemory
	groupHolds = programsHold
	hogLook    = time.Second
)

// hog is a program that's watched, with what it started.
type hog struct {
	cmd   *exec.Cmd
	out   int64 // what was written out when it began
	ended atomic.Bool
}

var hogs struct {
	sync.Mutex
	list    []*hog
	looking bool
}

// watchMemory watches a program that has just been started in a process group of its own, until stop.
func watchMemory(cmd *exec.Cmd) *hog {
	now, ok := readMemory()
	if !ok || cmd == nil || cmd.Process == nil {
		return nil
	}
	h := &hog{cmd: cmd, out: now.out}
	hogs.Lock()
	defer hogs.Unlock()
	hogs.list = append(hogs.list, h)
	if !hogs.looking {
		hogs.looking = true
		go lookForHogs()
	}
	return h
}

// stop ends the watch, and says whether the program was ended for the memory it took.
func (h *hog) stop() bool {
	if h == nil {
		return false
	}
	hogs.Lock()
	defer hogs.Unlock()
	hogs.list = slices.DeleteFunc(hogs.list, func(x *hog) bool { return x == h })
	return h.ended.Load()
}

var errTooBig = errors.New("it took more memory than this computer has, so it was stopped")

// runWatched runs cmd, in a process group of its own, to its end: errTooBig when it was ended for its memory.
// It's for a program that ends with Chimera already (watchedCommand); any other goes through runGuarded.
func runWatched(cmd *exec.Cmd) error { return runToEnd(cmd, false) }

// runGuarded is runWatched with a watchdog put beside the program, so that it can't outlive Chimera either.
func runGuarded(cmd *exec.Cmd) error { return runToEnd(cmd, true) }

func runToEnd(cmd *exec.Cmd, guard bool) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	var watch *childWatch
	if guard {
		watch = startWatchdog(cmd, "")
	}
	mem := watchMemory(cmd)
	err := cmd.Wait()
	watch.stop()
	if mem.stop() {
		return errTooBig
	}
	return err
}

func lookForHogs() {
	for {
		time.Sleep(hogLook)
		hogs.Lock()
		if len(hogs.list) == 0 {
			hogs.looking = false
			hogs.Unlock()
			return
		}
		if now, ok := readMemory(); ok && now.short {
			endBiggestHog(now)
		}
		hogs.Unlock()
	}
}

// endBiggestHog ends the watched program that holds the most, when it's the one that filled the memory up.
func endBiggestHog(now memoryRead) {
	var most *hog
	var holds int64
	for _, h := range hogs.list {
		if h.ended.Load() || now.out-h.out < now.all/2 {
			continue
		}
		if n := groupHolds(h.cmd.Process.Pid); n > holds {
			most, holds = h, n
		}
	}
	if most == nil || holds < now.all/4 { // something else of the person's did
		return
	}
	most.ended.Store(true)
	killGroup(most.cmd)
	log.Printf("memory: %s of it had been written out to the disk, so Chimera ended the program that held the most, %s", humanBytes(now.out), humanBytes(holds))
}

// torchLimits keep PyTorch from taking more of a Mac's memory than there is: by itself it goes on to a quarter more,
// and some programs take the limit away. The numbers are shares of what macOS advises for the graphics chip, two
// thirds to three quarters of the memory: over the first it gives back what it only keeps, over the second it fails.
var torchLimits = []string{"PYTORCH_MPS_LOW_WATERMARK_RATIO=1.0", "PYTORCH_MPS_HIGH_WATERMARK_RATIO=1.3"}
