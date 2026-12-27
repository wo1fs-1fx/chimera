//go:build !windows

package main

import (
	"context"
	"encoding/json"
	"os/exec"
	"runtime"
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
	pids := renderersOf(r.h)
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

// A Chrome that goes silent (it waits for a lock that never comes) isn't its page's fault: another takes its place, and
// the page is run once more in that one.
func TestAPageWhoseChromeGoesSilentIsRunInAnother(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 110*time.Second)
	defer cancel()
	r, why := startPageRig(ctx, false, playSwitches...)
	if why != "" {
		t.Fatal(why)
	}
	defer r.stop()
	r.asPlay(ctx)
	drop := r.before(ctx, `window.mine = "there"`)
	first := r.h
	// Its page's process is held as soon as the page asks for it, and never let go.
	held := make(chan int, 1)
	go func() {
		for ctx.Err() == nil {
			if l := r.cur.Load(); l != nil {
				select {
				case <-l.loaded:
					n := 0
					for _, pid := range renderersOf(first) {
						syscall.Kill(pid, syscall.SIGSTOP)
						n++
					}
					held <- n
					return
				case <-time.After(20 * time.Millisecond):
				}
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	t0 := time.Now()
	run := r.run(ctx, `<!doctype html><title>x</title><canvas id=c width=300 height=200></canvas><script>const g=document.getElementById("c").getContext("2d");let n=0;(function f(){g.fillStyle="hsl("+(n++)+",80%,50%)";g.fillRect(0,0,300,200);requestAnimationFrame(f)})()</script>`, "", "", `await T.frames(3); return mine + " " + (n > 2);`, "its test")
	if n := <-held; n == 0 {
		t.Fatal("no process of its page to hold")
	}
	if run.Silent || run.Said != "there true" || len(run.Problems) > 0 || r.h == first {
		t.Errorf("after %s: %+v (another Chrome: %v)", time.Since(t0), run, r.h != first)
	}
	if silentUntil.Load() < time.Now().Unix() {
		t.Error("the next ones go on with the store it waited for")
	}
	if e := strings.Join(r.h.cmd.Env, "\n"); runtime.GOOS == "darwin" && !strings.Contains(e, "MTL_SHADER_CACHE_SIZE=0") {
		t.Error("the one in its place has that store too")
	}
	silentUntil.Store(0)
	drop()
	if run = r.run(ctx, "<!doctype html><title>y</title><p>words", "", "", `return typeof mine;`, "its test"); run.Said != "undefined" {
		t.Errorf("a script that's to be left out still runs: %+v", run)
	}
}

// renderersOf are the processes that draw a hidden Chrome's pages.
func renderersOf(h *headless) (all []int) {
	out, _ := exec.Command("ps", "-axo", "pid=,pgid=,command=").Output()
	for _, l := range strings.Split(string(out), "\n") {
		if f := strings.Fields(l); len(f) > 3 && f[1] == strconv.Itoa(h.cmd.Process.Pid) && strings.Contains(l, "--type=renderer") {
			pid, _ := strconv.Atoi(f[0])
			all = append(all, pid)
		}
	}
	return all
}
