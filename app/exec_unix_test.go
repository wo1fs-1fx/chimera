//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func groupGone(pgid int) bool { return syscall.Kill(-pgid, 0) != nil }

func programRuns(pid int) bool { return syscall.Kill(pid, 0) == nil }

// What Chimera starts ends with it, with what that started, and its folder goes; what it ends itself
// is left to it.
func TestAWatchdogEndsWhatChimeraStarted(t *testing.T) {
	start := func() (cmd *exec.Cmd, folder string, over chan struct{}) {
		folder = filepath.Join(t.TempDir(), "it's its own; $(touch x)")
		if err := os.MkdirAll(filepath.Join(folder, "sub"), 0o700); err != nil {
			t.Fatal(err)
		}
		cmd = exec.Command("/bin/sh", "-c", "sleep 60 | sleep 60")
		newProcessGroup(cmd)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		over = make(chan struct{})
		go func() { _ = cmd.Wait(); close(over) }()
		return cmd, folder, over
	}
	cmd, folder, over := start()
	w := startWatchdog(cmd, folder)
	if w == nil {
		t.Fatal("no watchdog")
	}
	w.pipe.Close() // as when Chimera is killed
	select {
	case <-over:
	case <-time.After(20 * time.Second):
		t.Fatal("the program outlived Chimera")
	}
	waitFor(t, "its folder to go", func() bool { return !fileExists(folder) })
	waitFor(t, "what it started to end", func() bool { return groupGone(cmd.Process.Pid) })

	cmd, folder, over = start()
	w = startWatchdog(cmd, folder)
	w.stop()
	w.stop()
	(*childWatch)(nil).stop()
	time.Sleep(300 * time.Millisecond)
	select {
	case <-over:
		t.Error("a watchdog that was called off ended its program")
	default:
	}
	if !fileExists(folder) {
		t.Error("and removed its folder")
	}
	killGroup(cmd)
	<-over
}
