//go:build !windows

package main

import (
	"context"
	"encoding/json"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Chrome itself can be busy for a while: its page gives no sign of life then, and nothing on it runs without end. No
// script is at work, and a moment later it answers.
func TestAPageThatIsOnlyKeptWaitingIsntStuck(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	r, why := tryRig(ctx, false)
	if why != "" {
		t.Fatal(why)
	}
	defer r.stop()
	r.cc.call(ctx, "Page.navigate", map[string]any{"url": "data:text/html,<p>still</p>"})
	renderers := func() (all []int) {
		out, _ := exec.Command("ps", "-axo", "pid=,pgid=,command=").Output()
		for _, l := range strings.Split(string(out), "\n") {
			f := strings.Fields(l)
			if len(f) > 3 && f[1] == strconv.Itoa(r.h.cmd.Process.Pid) && strings.Contains(l, "--type=renderer") {
				pid, _ := strconv.Atoi(f[0])
				all = append(all, pid)
			}
		}
		return all
	}
	pids := renderers()
	if len(pids) == 0 {
		t.Fatal("Chrome's page has no process of its own")
	}
	hold := func(sig syscall.Signal) {
		for _, pid := range pids {
			syscall.Kill(pid, sig)
		}
	}
	defer hold(syscall.SIGCONT)
	log := &pageLog{loaded: make(chan struct{}), requests: map[string]string{}, seenFail: map[string]bool{}} // it hears of the halt that comes too late, and lets it go on
	r.cur.Store(log)
	hold(syscall.SIGSTOP)
	time.AfterFunc(5*time.Second, func() { hold(syscall.SIGCONT) })
	t0 := time.Now()
	if where, stuck := log.halt(ctx, r.cc); stuck || where != "" || time.Since(t0) < 3*time.Second {
		t.Errorf("held for a while: %q, %v, after %s", where, stuck, time.Since(t0))
	}
	var two struct {
		Result struct{ Value int }
	}
	if b, err := r.cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": "1 + 1", "returnByValue": true}); err != nil || json.Unmarshal(b, &two) != nil || two.Result.Value != 2 {
		t.Errorf("its scripts don't run any more: %s %v", b, err)
	}
}
