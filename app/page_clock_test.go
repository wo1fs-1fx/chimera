package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

// clockPage is a page that draws a field of bars, by what says the time.
func clockPage(loop string) string {
	return `<!doctype html><html><body style="margin:0"><canvas id="c" width="640" height="360" style="width:100vw;height:100vh"></canvas><script>
const g = document.getElementById("c").getContext("2d");
function scene(t) { g.fillStyle = "#123"; g.fillRect(0, 0, 640, 360); g.fillStyle = "#fc6"; for (let i = 0; i < 12; i++) g.fillRect((i * 57 + t * 40) % 640, 40 + i * 20 + Math.sin(t + i) * 12, 40, 14); }
` + loop + `
</script></body></html>`
}

func TestAPageWhoseClockBeginsAnewIsTold(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	rig, why := startPageRig(ctx, false, playSwitches...)
	if rig == nil {
		t.Fatal(why)
	}
	defer rig.stop()
	rig.asPlay(ctx)
	dir := t.TempDir()
	stands := func(html string) string {
		t.Helper()
		run := rig.run(ctx, html, dir, dir, "", "")
		for _, p := range quoteLines(run.Problems, html) {
			if !strings.HasPrefix(p, stillClock) {
				t.Fatal(run.Problems)
			}
			return p
		}
		return ""
	}
	got := stands(clockPage("let last = performance.now();\nfunction loop(now) {\n  const t = (now - last) / 1000; last = now;\n  scene(t);\n  requestAnimationFrame(loop);\n}\nrequestAnimationFrame(loop);"))
	if !strings.HasSuffix(got, "It's worked out in `loop` (the page, line 6, column 14). Line 6 is `const t = (now - last) / 1000; last = now;`") {
		t.Errorf("its clock begins anew with every frame, and it says %q", got)
	}
	for what, loop := range map[string]string{ // whatever tells it the time
		"performance.now()": "let last = performance.now();\nfunction loop() { const now = performance.now(), t = (now - last) / 1000; last = now; scene(t); requestAnimationFrame(loop); }\nloop();",
		"Date.now()":        "let last = Date.now();\nfunction loop() { const now = Date.now(), t = (now - last) / 1000; last = now; scene(t); requestAnimationFrame(loop); }\nloop();",
	} {
		if got := stands(clockPage(loop)); !strings.Contains(got, "It's worked out in `loop` (the page, line 5,") {
			t.Errorf("by %s: %q", what, got)
		}
	}
	// the page has its own clock and frames back after it, and one that's slow isn't asked twice
	const slip = "let last = performance.now();\nfunction loop(now) { const t = (now - last) / 1000; last = now; scene(t);"
	asked := func(loop, check string) {
		t.Helper()
		run := rig.run(ctx, clockPage(loop), dir, dir, "const had = [requestAnimationFrame, performance.now, Date.now], from = performance.now(), name = await (\n"+clockJS+"\n), took = performance.now() - from, own = [requestAnimationFrame, performance.now, Date.now].every((f, i) => f === had[i]);\nT.assert("+check+", JSON.stringify([name, own, took]));", "ask.js")
		for _, p := range run.Problems {
			if !strings.HasPrefix(p, stillClock) {
				t.Errorf("%s: %s", check, p)
			}
		}
	}
	asked(slip+" requestAnimationFrame(loop); }\nrequestAnimationFrame(loop);", "name === 'loop' && own")
	asked(slip+" const till = performance.now() + 420; while (performance.now() < till); requestAnimationFrame(loop); }\nrequestAnimationFrame(loop);", "name === '' && own && took > 2500 && took < 5500")
	for what, loop := range map[string]string{
		"it says once that it was away": "let last = 0, told = 0;\nfunction loop(now) { const gap = now - last; last = now; scene(0); if (gap > 1000 && last > 3000 && !told++) { g.fillStyle = \"#fff\"; g.fillRect(0, 0, 640, 200); } requestAnimationFrame(loop); }\nrequestAnimationFrame(loop);",
		"by the time since the start":   "function loop(now) { scene(now / 1000); requestAnimationFrame(loop); }\nrequestAnimationFrame(loop);",
		"by small steps added up":       "let last = 0, t = 0;\nfunction loop(now) { t += Math.min(.05, (now - last) / 1000); last = now; scene(t); requestAnimationFrame(loop); }\nrequestAnimationFrame(loop);",
		"by whole steps, unlimited":     "let last = 0, t = 0;\nfunction loop(now) { const dt = (now - last) / 1000; last = now; t += dt; scene(t); requestAnimationFrame(loop); }\nrequestAnimationFrame(loop);",
		"still, for a hand to turn":     "let turn = 0; onpointermove = (e) => { turn = e.clientX; };\nfunction loop() { scene(turn); requestAnimationFrame(loop); }\nloop();",
		"drawn once":                    "scene(3);",
		"by a clock of its own":         "const t0 = Date.now(); setInterval(() => scene((Date.now() - t0) / 1000), 33);",
	} {
		if got := stands(clockPage(loop)); got != "" {
			t.Errorf("%s: %s", what, got)
		}
	}
}

func TestWhereAFramesTimeIsWorkedOut(t *testing.T) {
	for page, want := range map[string][2]int{
		"let last;\nfunction loop(now) {\n  const dt = now - last;\n  last = now;\n}":                            {3, 14},
		"const tick = (ms) => {\n  scene((ms - before) / 1000);\n  before = ms;\n};":                             {2, 10},
		"function loop(now) {\n  const w = right - left, t = (now - prev) / 1e3; prev = now;\n}":                 {2, 32},
		"function loop(now) {\n  scene(now - start);\n}":                                                         {},
		"function loop(now) { a = now - last; last = now; }\nfunction loop(now) { a = now - last; last = now; }": {},
		strings.Repeat("// words\n", 40) + "function loop(now) { a = now - last; last = now; }":                  {41, 26},
		"function other(now) { a = now - last; last = now; }":                                                    {},
		"function loop(now) {" + strings.Repeat("\n  a();", 24) + "\n  b(now - last); last = now;\n}":            {},
	} {
		name := "loop"
		if strings.Contains(page, "tick") {
			name = "tick"
		}
		if l, c := sinceTheLast(name, page); l != want[0] || c != want[1] {
			t.Errorf("%q: line %d, column %d, not %v", page, l, c, want)
		}
	}
	if l, _ := sinceTheLast("?", "function ? (now)"); l != 0 {
		t.Error("a function without a name")
	}
	if s := stillClockWords("?", ""); strings.Contains(s, "line") || !strings.HasPrefix(s, stillClock) {
		t.Error(s)
	}
}
