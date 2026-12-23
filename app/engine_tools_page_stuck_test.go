package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A page whose script never ends answers nothing more: check_page said "No script errors" of it, after a minute, and
// the play that it "didn't finish", with nothing that says where to look.
func TestAPageWhoseScriptNeverEndsIsSaidToBeStuck(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	folder := t.TempDir()
	write := func(name, s string) string {
		os.WriteFile(filepath.Join(folder, name), []byte(s), 0o644)
		return s
	}
	start := write("start.html", `<!doctype html><html><head><title>Counter</title></head><body><h1>Counting</h1><p id="n">0</p>
<script>
function count() {
  let i = 0;
  while (i < 10) {
    document.getElementById("n").textContent = i;
  }
}
count();
</script></body></html>`)
	write("game.js", `const ctx = document.getElementById("c").getContext("2d");
function spawn() {
  for (;;) { if (Math.random() > 2) return; }
}
setInterval(function tick() {
  ctx.fillStyle = "#245"; ctx.fillRect(0, 0, 600, 400);
  if (performance.now() > 900) spawn();
}, 50);
`)
	later := write("later.html", `<!doctype html><html><head><title>Game</title></head><body style="background:#123;color:white"><h1>Star Catcher</h1>
<canvas id="c" width="600" height="400"></canvas>
<script src="game.js"></script></body></html>`)
	slow := write("slow.html", `<!doctype html><html><head><title>World</title></head><body><h1>Built</h1><script>
debugger;
setTimeout(() => { const t = performance.now(); while (performance.now() - t < 10000) {} document.title = "World, built"; debugger; }, 300);
</script></body></html>`)
	check := func(set int, args string) (res, shown string, took time.Duration) {
		t.Helper()
		ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "Fake Flash", folder: folder, set: set}
		t0 := time.Now()
		res, shown, bad := toolCall(t, ts, "check_page", args)
		if bad {
			t.Errorf("%s failed: %s", args, res)
		}
		return res, shown, time.Since(t0)
	}
	has := func(res string, want ...string) {
		t.Helper()
		for _, w := range want {
			if !strings.Contains(res, w) {
				t.Errorf("lacks %q:\n%s", w, res)
			}
		}
	}
	t.Run("as it loads", func(t *testing.T) {
		t.Parallel()
		res, shown, _ := check(toolSetMake, `{"path": "start.html"}`)
		has(res, "it still hadn't finished loading after 20 seconds (a script of its own never let it)", "The page stopped answering: a script on it runs without end",
			"Chimera stopped that script in `count` (`start.html`, line 5, column ", ", called by (`start.html`, line 9, column 1)", `Title: "Counter"`, "Counting", "The screenshot is kept outside")
		if strings.Contains(res, "No script errors") || shown != "Checked `start.html`: a script on it runs without end" {
			t.Errorf("shown %q:\n%s", shown, res)
		}
	})
	t.Run("once it plays, from a timer", func(t *testing.T) {
		t.Parallel()
		res, shown, took := check(toolSetVersion, `{"path": "later.html", "steps": [{"do": "click", "target": "#c"}]}`)
		has(res, "Chimera stopped that script in `spawn` (`game.js`, line 3, column ", ", called by `tick` (`game.js`, line 7, column ", "and none of the steps was done", "1 canvas (600 × 400, 2d)")
		if strings.Contains(res, "No script errors") || strings.Contains(res, "couldn't be measured") || !strings.HasSuffix(shown, ": a script on it runs without end") || took > 45*time.Second {
			t.Errorf("shown %q after %v:\n%s", shown, took, res)
		}
	})
	t.Run("one that only takes long, with a debugger line", func(t *testing.T) {
		t.Parallel()
		res, shown, _ := check(toolSetVersion, `{"path": "slow.html"}`)
		has(res, `Title: "World, built"`, "No script errors")
		if !strings.HasSuffix(shown, ": no errors") {
			t.Errorf("shown %q", shown)
		}
	})
	t.Run("the play", func(t *testing.T) {
		t.Parallel()
		for page, want := range map[string][]string{
			start: {"script error: a script on it runs without end, so the page froze and nobody can use it: it was stopped in `count` (the page, line 5, column ", "Line 5 is `while (i < 10) {`"},
			later: {"it was stopped in `spawn` (`game.js`, line 3, column ", ", called by `tick` (`game.js`, line 7, column "},
		} {
			pc := playPage(context.Background(), page, folder, false)
			if pc.OK || len(pc.Problems) != 1 {
				t.Errorf("the play: %+v", pc)
			}
			has(strings.Join(pc.Problems, "\n"), want...)
		}
		if pc := playPage(context.Background(), slow, folder, false); !pc.OK {
			t.Errorf("one that only takes long: %+v", pc)
		}
	})
	t.Run("the walk, and the page after it", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		rig, why := startPageRig(ctx, false)
		if rig == nil {
			t.Fatal(why)
		}
		defer rig.stop()
		rig.play.Store(true)
		w := rig.walkPage(ctx, folder, "later.html")
		var said []string
		for _, f := range w.Faults {
			said = append(said, f.Say)
		}
		has(strings.Join(said, "\n"), "a script on it runs without end (it was stopped in `spawn` (`game.js`, line 3, column ")
		if w = rig.walkPage(ctx, folder, "slow.html"); w.Why != "" { // its scripts run again
			t.Errorf("the page after it: %+v", w)
		}
		if run := rig.run(ctx, `<!doctype html><title>x</title><p id="p">no</p><script>document.getElementById("p").textContent = "yes"</script>`, "", "", `return document.getElementById("p").textContent`, "t"); run.Said != "yes" {
			t.Errorf("a page after that: %+v", run)
		}
	})
}
