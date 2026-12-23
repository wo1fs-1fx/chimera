package main

import (
	"testing"
	"time"
)

// Let my devices help: a computer that a long task switched on, and its person switched off, stays off for
// the rest of that task, through the moments between its steps, and helps with the next one again. One
// switched on by hand goes on lending after it.
func TestALongTaskLeavesAComputerItsPersonSwitchedOff(t *testing.T) {
	n, _ := lendingTo(t)
	old := taskOver
	taskOver = 300 * time.Millisecond
	t.Cleanup(func() { taskOver = old })
	n.Disconnect("now")
	cfg := n.app.config()
	cfg.AutoHelp = true
	on := func() bool { l, draining := n.Lending(); return l && !draining }
	stays := func(what string, want bool) {
		t.Helper()
		if time.Sleep(100 * time.Millisecond); on() != want {
			t.Errorf("%s: lending is %v", what, on())
		}
	}
	n.autoHelp(cfg, true)
	waitFor(t, "it helps with the long task", on)
	n.byHand()
	n.Disconnect("now")
	n.autoHelp(cfg, true)
	stays("switched off by hand while the task runs", false)
	n.autoHelp(cfg, false) // between two steps
	n.autoHelp(cfg, true)
	stays("after a moment between two steps", false)
	n.byHand()
	if err := n.Connect(); err != nil {
		t.Fatal(err)
	}
	n.autoHelp(cfg, true)
	n.autoHelp(cfg, false)
	stays("switched on by hand, after the task", true)
	n.byHand()
	n.Disconnect("now")
	time.Sleep(2 * taskOver)
	n.autoHelp(cfg, false)
	n.autoHelp(cfg, true)
	waitFor(t, "it helps with the next long task", on)
	n.autoHelp(cfg, false)
	waitFor(t, "and stands down after it", func() bool { return !on() })
}

// A computer that shares nothing isn't told to turn a model on because a long task runs elsewhere.
func TestALongTaskDoesntAskAComputerThatSharesNothing(t *testing.T) {
	n, _ := lendingTo(t)
	n.Disconnect("now")
	n.autoHelp(n.app.updateConfig(func(c *Config) { c.AutoHelp, c.Unshared = true, []string{midM.Name} }), true)
	time.Sleep(200 * time.Millisecond)
	if v, _, _, _ := n.view(true); v.Error != "" || v.State != "disconnected" {
		t.Errorf("it shows %q, %q", v.State, v.Error)
	}
}
