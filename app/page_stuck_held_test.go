//go:build !windows

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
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

// A script of Chimera's own that takes long, on a busy computer, is no fault of the page's, though a clock is at work there. A script of the
// page's that never ends is.
func TestAPageThatAnswersMeanwhileIsntStuck(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	call, again := stepCallTime, stuckAgain
	stepCallTime, stuckAgain = 700*time.Millisecond, time.Second
	defer func() { stepCallTime, stuckAgain = call, again }()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	r, why := tryRig(ctx, false)
	if why != "" {
		t.Fatal(why)
	}
	defer r.stop()
	log := &pageLog{loaded: make(chan struct{}), requests: map[string]string{}, seenFail: map[string]bool{}, scripts: map[string]string{}}
	r.cur.Store(log)
	r.cc.call(ctx, "Page.navigate", map[string]any{"url": "data:text/html,<p id=p>0</p><script>let n = 0; setInterval(() => { document.getElementById('p').textContent = ++n; }, 20);</script>"})
	h := &pageHands{cc: r.cc, log: log}
	var none struct{}
	if err := h.eval(ctx, `new Promise((r) => setTimeout(() => r("{}"), 2500))`, &none, 0); err != errPageStuck {
		t.Fatalf("the case isn't what it's meant to be: %v", err)
	}
	if where, stuck := log.holdsUp(ctx, r.cc); stuck {
		t.Errorf("a page with a clock is stuck (%s)", where)
	}
	if err := h.eval(ctx, `(() => { for (;;) {} })()`, &none, 0); err != errPageStuck {
		t.Fatalf("a loop without end: %v", err)
	}
	if _, stuck := log.holdsUp(ctx, r.cc); !stuck {
		t.Error("a loop without end isn't found")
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

// silentMill is a page on whose load the processes that draw a hidden Chrome's pages are held for good, as many times as
// left says; and the folder it's in.
func silentMill(t *testing.T) (page, folder string, left *atomic.Int32) {
	t.Helper()
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a, b := stepCallTime, stuckAgain
	stepCallTime, stuckAgain = time.Second, time.Second
	left = &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if left.Add(-1) >= 0 {
			chromes.Lock()
			for h := range chromes.on {
				for _, pid := range renderersOf(h) {
					syscall.Kill(pid, syscall.SIGSTOP)
				}
			}
			chromes.Unlock()
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(func() { srv.Close(); stepCallTime, stuckAgain = a, b; silentUntil.Store(0) })
	page = `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>The mill</title><meta name="viewport" content="width=device-width"></head>
<body style="font:18px/1.5 sans-serif;margin:40px;background:#fff;color:#222"><h1>The mill</h1><p>It stands by the river, and it has ground flour since 1804.</p><canvas id="c" width="300" height="120"></canvas>
<script>const g = document.getElementById("c").getContext("2d"); let n = 0; (function f() { g.fillStyle = "hsl(" + n++ + ",80%,50%)"; g.fillRect(0, 0, 300, 120); requestAnimationFrame(f); })();
addEventListener("load", () => setTimeout(() => fetch("` + srv.URL + `/here", { mode: "no-cors" }), 60));</script></body></html>`
	folder = t.TempDir()
	os.WriteFile(filepath.Join(folder, "mill.html"), []byte(page), 0o644)
	return page, folder, left
}

// One that goes silent twice says nothing of the page either, whoever was looking at it.
func TestAChromeThatStaysSilentIsntThePagesFault(t *testing.T) {
	page, folder, left := silentMill(t)
	ctx := context.Background()
	t.Run("check_page", func(t *testing.T) {
		ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "Fake Flash", folder: folder, set: toolSetSite}
		for n, want := range map[int32]string{1: "Opened `mill.html` in a hidden Chrome", 2: "Nothing was checked: the hidden browser gave no sign of life, which isn't the page's doing. Go on, and check it again later."} {
			left.Store(n)
			silentUntil.Store(0)
			got, shown, bad := ts.checkPage(ctx, toolArgs{Path: "mill.html"})
			if !strings.HasPrefix(got, want) || strings.Contains(got, "without end") || bad != (n == 2) || n == 2 && shown != "Couldn't check `mill.html`" {
				t.Errorf("silent %d times (%q, %v):\n%s", n, shown, bad, got)
			}
		}
	})
	t.Run("check_page as it's used", func(t *testing.T) {
		left.Store(0)
		ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "Fake Flash", folder: folder, set: toolSetSite}
		late := strings.Replace(page, `addEventListener("load"`, `addEventListener("keydown"`, 1)
		os.WriteFile(filepath.Join(folder, "late.html"), []byte(late), 0o644)
		left.Store(1)
		got, _, bad := ts.checkPage(ctx, toolArgs{Path: "late.html", Steps: json.RawMessage(`[{"do": "press", "key": "a"}, {"do": "wait", "seconds": 0.5}, {"do": "press", "key": "b"}]`)})
		if bad || !strings.HasPrefix(got, "Opened `late.html`") || strings.Contains(got, "without end") || strings.Contains(got, "stopped answering") {
			t.Errorf("silent in a step (%v):\n%s", bad, got)
		}
	})
	t.Run("the play", func(t *testing.T) {
		left.Store(2)
		if pc := playPage(ctx, page, "", false); pc.OK || len(pc.Problems) > 0 || pc.Why != "the hidden browser gave no sign of life, which isn't the page's doing, so it couldn't be played now" {
			t.Errorf("%+v", pc)
		}
	})
}

// Nor the fault of what runs more of them: his checks, a skill's test, the walk through a site.
func TestASilentChromeSpoilsNoVerdict(t *testing.T) {
	page, folder, left := silentMill(t)
	ctx := context.Background()
	t.Run("Remus's checks", func(t *testing.T) {
		left.Store(2)
		if list, why := pageChecks(ctx, `check("it draws", async (T) => { T.assert(n > 0); });`, page, "", false); list != nil || why != silentWords {
			t.Errorf("%q, %s", why, mustJSON(list))
		}
	})
	t.Run("a skill's test", func(t *testing.T) {
		dir := t.TempDir()
		os.MkdirAll(filepath.Join(dir, "templates"), 0o755)
		os.WriteFile(filepath.Join(dir, "templates", "mill.html"), []byte(page), 0o644)
		left.Store(2)
		if c := checkSkillDir(nil, dir); c.Status != "untested" || !strings.HasPrefix(c.Why, "templates/mill.html couldn't be tested now: the hidden browser gave no sign of life") {
			t.Errorf("%+v", c)
		}
	})
	t.Run("the walk", func(t *testing.T) {
		left.Store(1)
		s := walkSite(ctx, folder, []string{"mill.html"}, false, nil)
		if len(s.Faults) > 0 || len(s.Short) > 0 {
			t.Errorf("silent once: %+v", s)
		}
		rig, why := startPageRig(ctx, false, playSwitches...)
		if rig == nil {
			t.Fatal(why)
		}
		defer rig.stop()
		rig.asPlay(ctx)
		left.Store(1)
		if w := rig.walkPage(ctx, folder, "mill.html"); w.Why != "it couldn't be walked through now: "+silentWords || len(w.Faults) > 0 || !rig.quiet {
			t.Errorf("left silent: %+v", w)
		}
	})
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
