package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// loopPage is a page that draws a square that goes to and fro, by the script given.
func loopPage(script string) string {
	return `<!doctype html><html><body style="margin:0"><canvas id="c" width="640" height="360"></canvas><script>
const g = document.getElementById("c").getContext("2d");
let state = "title", at = 0;
function square() { at += 2; g.fillStyle = "#123"; g.fillRect(0, 0, 640, 360); g.fillStyle = "#fc6"; g.fillRect(320 + Math.sin(at / 30) * 200, 100, 60, 60); }
` + script + `
</script></body></html>`
}

// A game whose title screen asks for the next frame, and its loop too: two in each, then four, then eight.
const doubledLoop = `function draw() {
  if (state === "title") {
    square();
    requestAnimationFrame(loop);
    return;
  }
  square();
}
function loop() {
  draw();
  requestAnimationFrame(loop);
}
loop();`

func TestALoopThatStartsItselfTwiceIsTold(t *testing.T) {
	var nowhere frameWatch // from a script that has no place, as one a page puts together itself
	if err := json.Unmarshal([]byte(`{"loops": [{"name": "tick"}]}`), &nowhere); err != nil || !strings.HasSuffix(nowhere.multiplies(nil), "after a second or two the page stands still") {
		t.Errorf("%v, %q", err, nowhere.multiplies(nil))
	}
	if chromePath() == "" {
		t.Skip("no Chrome")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	t0 := time.Now()
	pc := playPage(ctx, loopPage(doubledLoop), t.TempDir(), false)
	const says = "script error: its loop starts itself more than once, so there's more to do in every frame than in the one before, and after a second or two the page stands still: "
	if want := says + "each time, `loop` is asked for in `draw` (the page, line 8, column 5) and in `loop` (the page, line 15, column 3). Leave only one of them. Line 8 is `requestAnimationFrame(loop);`. Line 15 is `requestAnimationFrame(loop);`"; pc.OK || len(pc.Problems) != 1 || pc.Problems[0] != want {
		t.Errorf("a loop that starts itself twice: %q (%s)", pc.Problems, pc.Why)
	}
	if took := time.Since(t0); took > 30*time.Second {
		t.Errorf("and the rest of it was played in %s", took)
	}
	rig, why := startPageRig(ctx, false, playSwitches...)
	if rig == nil {
		t.Fatal(why)
	}
	defer rig.stop()
	rig.asPlay(ctx)
	dir := t.TempDir()
	told := func(script string) string {
		t.Helper()
		html := loopPage(script)
		return strings.Join(quoteLines(rig.run(ctx, html, dir, dir, "", "").Problems, html), " | ")
	}
	if got, want := told("(function () { const step = () => { square(); for (let i = 0; i < 2; i++) requestAnimationFrame(step); }; step(); })();"), says+"`step` is asked for again and again in `step` (the page, line 5, column 75). Ask for it once in a frame. Line 5 is `"; !strings.HasPrefix(got, want) {
		t.Errorf("at one place: %q", got)
	}
	if got := told("requestAnimationFrame(function () { square(); const again = arguments.callee; requestAnimationFrame(again); requestAnimationFrame(again); });"); !strings.HasPrefix(got, says+"each time, the next frame is asked for (the page, line 5, column 79) and (the page, line 5, column 109). Leave only one of them.") {
		t.Errorf("a function without a name: %q", got)
	}
	if got := told("const game = { draw() { square(); requestAnimationFrame(() => this.loop()); }, loop() { this.draw(); requestAnimationFrame(() => this.loop()); } };\ngame.loop();"); !strings.HasPrefix(got, says+"each time, the next frame is asked for in `draw` (the page, line 5, column 35) and in `loop` (the page, line 5, column 102). Leave only one of them. Line 5 is ") || strings.Count(got, "Line 5 is") != 1 {
		t.Errorf("a function made anew each time: %q", got)
	}
	from := rig.run(ctx, loopPage("setTimeout(function loop() { square(); requestAnimationFrame(loop); }, 1500);"), dir, dir, "await T.wait(1800); const w = __chimeraLoops, on = performance.now() / 1000; T.assert(w.frames > 10 && w.secs > .5 && w.secs < on - 1.4, JSON.stringify([w, on]));", "ask.js")
	if len(from.Problems) > 0 {
		t.Errorf("the time it draws is counted from its first frame on: %q", from.Problems)
	}
	for what, script := range map[string]string{ // and these are as they're meant
		"one loop":                          "function loop() { square(); requestAnimationFrame(loop); }\nloop();",
		"forty things that each go along":   "function step() { square(); requestAnimationFrame(step); }\nfor (let i = 0; i < 40; i++) requestAnimationFrame(step);",
		"more and more of them":             "let n = 0; function step() { square(); requestAnimationFrame(step); }\nfunction more() { if (n++ < 60) { requestAnimationFrame(step); requestAnimationFrame(more); } }\nmore();",
		"twice as many all at once":         "function step() { square(); requestAnimationFrame(step); }\nconst forty = () => { for (let i = 0; i < 40; i++) requestAnimationFrame(step); };\nforty(); setTimeout(forty, 400);",
		"a burst, and they're gone":         "let n = 0; function spark() { square(); }\nfunction loop() { if (++n % 20 === 0) for (let i = 0; i < 90; i++) requestAnimationFrame(spark); square(); requestAnimationFrame(loop); }\nloop();",
		"called off and asked for again":    "let id = 0; function loop() { square(); ask(); }\nfunction ask() { cancelAnimationFrame(id); id = requestAnimationFrame(loop); }\nask(); setInterval(ask, 5);",
		"what isn't a function, as it says": "try { requestAnimationFrame(null); } catch (e) { if (!(e instanceof TypeError)) throw e; square(); }",
	} {
		if got := told(script); got != "" {
			t.Errorf("%s: %s", what, got)
		}
	}
}

// A page that only draws slowly isn't broken: what was seen of it ran.
func TestAPageThatDrawsSlowlyIsNotCalledBroken(t *testing.T) {
	for _, c := range []struct {
		frames int
		secs   float64
		says   string
	}{
		{17, 48, "it draws very slowly, about 0.4 frames a second in a hidden Chrome, so only a part of it was played"},
		{48, 48, "it draws very slowly, about one frame a second in a hidden Chrome, so only a part of it was played"},
		{300, 50, "it draws very slowly, about 6 frames a second in a hidden Chrome, so only a part of it was played"},
		{2900, 50, ""}, {2, 50, ""}, {4, 1, ""}, {0, 0, ""},
	} {
		if got := (frameWatch{Frames: c.frames, Secs: c.secs}).slowly(); got != c.says {
			t.Errorf("%d frames in %.0f s: %q", c.frames, c.secs, got)
		}
	}
	if chromePath() == "" {
		t.Skip("no Chrome")
	}
	was := pagePlayTime
	pagePlayTime = 18 * time.Second
	defer func() { pagePlayTime = was }()
	const slow = "function loop() { square(); const till = performance.now() + 450; while (performance.now() < till); requestAnimationFrame(loop); }\nloop();"
	pc := playPage(context.Background(), loopPage(slow), t.TempDir(), false)
	if !pc.OK || len(pc.Hints) == 0 || !strings.HasPrefix(pc.Hints[0], "it draws very slowly, about 2 frames a second in a hidden Chrome") {
		t.Errorf("%q, %q (%s)", pc.Problems, pc.Hints, pc.Why)
	}
}

func TestCheckPageTellsOfALoopThatStartsItselfTwice(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "game.html"), []byte(loopPage(doubledLoop)), 0o644)
	ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "x", folder: dir, set: toolSetSite}
	res, shown, bad := toolCall(t, ts, "check_page", `{"path":"game.html"}`)
	if bad || !strings.HasSuffix(shown, ": 1 script error") || !strings.Contains(res, "Script errors (1):\n- its loop starts itself more than once,") || !strings.Contains(res, "in `draw` (`game.html`, line 8, column 5) and in `loop` (`game.html`, line 15, column 3). Leave only one of them") {
		t.Errorf("(%s) %s", shown, res)
	}
}
