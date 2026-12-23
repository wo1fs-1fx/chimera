package main

// A Chimera that hangs mustn't keep the next one out. Only one runs on a data folder (instance.go), so a
// program that never came to its end after it was asked to quit left its lock and its ports taken: every start
// after it showed nothing for a minute and then gave up, until somebody ended it in Activity Monitor. So
// stopping has a limit, a start that waits for another copy can be called off, and the window offers to end a
// copy that doesn't answer.

import (
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// stopLimit is how long Chimera gives itself to stop its parts (Shutdown). What it waits for on purpose comes to
// 40 seconds at most: 3 each for the replies, the long tasks and the steps on other computers, then its parts side
// by side, the engines being the slowest with 25 (stopAllWait; ComfyUI has 10, its own Ollama 10 with a start being
// called off, Chimera3D Studio 5), then 2 each for the memory given back, the hub and the interface. A newer copy
// that takes its place waits 60 (takeOverWait), and so does the window program (AppDelegate.swift's patience): it
// has to be over before either gives up.
const stopLimit = 50 * time.Second

// endAfter ends this program if it's still there after limit, with what it was doing in the log. Its engines, its
// Ollama and whatever else it runs end with it: their watchdogs see that it has gone (startWatchdog). done calls it off.
func endAfter(limit time.Duration) (done func()) {
	t := time.AfterFunc(limit, func() {
		said := make(chan struct{})
		go func() { // apart: the log itself may be what hangs
			defer close(said)
			log.Printf("Stopping took longer than %s, so Chimera ends as it is. What it was doing:", limit)
			b := make([]byte, 1<<20)
			_, _ = log.Writer().Write(append(b[:runtime.Stack(b, true)], '\n'))
		}()
		select {
		case <-said:
		case <-time.After(2 * time.Second):
		}
		os.Exit(1)
	})
	return func() { t.Stop() }
}

// placeSoon is how long a start waits for its place before its window says what it's waiting for (a variable, for tests).
var placeSoon = 3 * time.Second

// untilPlace looks after a start while it waits for another copy to go (claimFolder): its window says so when it
// takes a while, and closing that ends this one at once. Nothing of its own runs yet, and the other copy goes on as
// it is. placed is for when the wait is over.
func (s *shellLine) untilPlace() (placed func()) {
	over := make(chan struct{})
	if s != nil {
		go func() {
			select {
			case <-over:
				return
			case <-s.quitAsked:
			case <-s.lost:
			case <-time.After(placeSoon):
				s.say(shellSays{Type: "waiting"})
				select {
				case <-over:
					return
				case <-s.quitAsked:
				case <-s.lost:
				}
			}
			log.Printf("The window was closed while this waited for another copy to end")
			s.say(shellSays{Type: "quitting", Why: "asked"})
			os.Exit(0)
		}()
	}
	return func() { close(over) }
}

// stuckSays is why this copy can't start, for its window.
func stuckSays(dir string, err error) shellSays {
	m := shellSays{Type: "stuck", Text: upperFirst(sentence(err.Error()))}
	if errors.Is(err, errFolderHeld) {
		m.PID = folderHolder(dir)
	}
	return m
}

// folderHolder is the Chimera that has a data folder's lock and doesn't answer (errFolderHeld), 0 when it isn't
// clear which program that is: the window offers to end it.
func folderHolder(dir string) int {
	r, ok := readRunFile(dir)
	if !ok || r.PID <= 0 || r.PID == os.Getpid() || !pidAlive(r.PID) || runtime.GOOS == "windows" {
		return 0
	}
	// The number may have gone to another program since.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ps", "-ww", "-p", strconv.Itoa(r.PID), "-o", "comm=")
	cmd.Env = psEnv()
	b, err := cmd.Output()
	if name := filepath.Base(strings.TrimSpace(string(b))); err != nil || !strings.Contains(strings.ToLower(name), "chimera") {
		return 0
	}
	return r.PID
}

// fullDataDir makes the data folder on a command line a full path, for a Chimera that's started in another folder.
func fullDataDir(args []string) []string {
	out := slices.Clone(args)
	for i, arg := range out {
		name, value, joined := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if !strings.HasPrefix(arg, "-") || name != "data-dir" {
			continue
		}
		if joined {
			if full, err := filepath.Abs(value); err == nil && value != "" {
				out[i] = "--data-dir=" + full
			}
		} else if i+1 < len(out) {
			if full, err := filepath.Abs(out[i+1]); err == nil {
				out[i+1] = full
			}
		}
	}
	return out
}
