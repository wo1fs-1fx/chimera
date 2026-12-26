package main

import (
	"context"
	"strings"
	"testing"
)

// What a page does by itself in its first second is told along with whatever came out wrong, and a check that sets back
// what says there that it's all over didn't come out right.
func TestThePagesFirstSecond(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	page := func(more, loop string) string {
		return `<!doctype html><html><head><title>Train</title></head><body style="background:#246">` + more + `<script type="module">
let running = true, missed = 0, lives = 3, state = document.getElementById("go") ? "title" : "play";
const stations = [{ z: -95, missed: false }, { z: -213, missed: false }];
function step() { ` + loop + ` requestAnimationFrame(step); }
requestAnimationFrame(step);
const go = document.getElementById("go");
if (go) go.onclick = () => { state = "play"; go.parentElement.remove(); };
function reset() { for (const s of stations) s.served = s.missed = false; missed = 0; }
</script></body></html>`
	}
	const start = `<div style="position:fixed;inset:0;background:#123"><h1>The night train</h1><button id="go">All aboard</button></div>`
	for name, c := range map[string]struct{ page, want string }{
		"over in its first frame": {page("", "for (const s of stations) if (!s.missed && s.z < -20) { s.missed = true; missed++; } if (missed === 2) running = false;"),
			"in its first second, with nobody touching a key: running true → false; missed 0 → 2; stations[0].missed false → true"},
		"behind a start screen": {page(start, `if (state === "play" && lives > 0) lives--;`),
			"from its start screen to a second into it, with nothing pressed but that button: lives 3 → 0; state \"title\" → \"play\""},
		"one that waits": {page("", ""), ""},
	} {
		list, why := pageChecks(context.Background(), `check("a", async (T) => { T.assert(running && missed > 9, "no"); });
check("b", async (T) => { await T.frames(3); reset(); T.assert(!stations[0].missed, "no"); });
check("c", async (T) => { running = true; T.assert(running, "no"); });`, c.page, "", false)
		if why != "" || len(list) != 3 || list[0].First != c.want || list[1].First != c.want || list[0].OK {
			t.Errorf("%s: %q %s\n%q", name, why, mustJSON(list), list[0].First)
			continue
		}
		const after = ". The page had changed that by itself in its first second, before anybody did anything, and the person can't set it back"
		over := strings.HasPrefix(c.want, "in its first")
		for i, back := range []string{"`stations[0].missed` back to false", "`running` back to true"} {
			if c := list[1+i]; c.OK == over || over && (c.Said != onlySetBack+back+after || c.Cant) {
				t.Errorf("%s, a check that sets it back: %s", name, mustJSON(c))
			}
		}
	}
	p, wrong := twinPiece{page: true, files: []codeFile{{Name: "page.html", Text: "<script>let a;</script>"}}}, []twinCheck{{Name: "a", Said: "no", Code: "async (T) => {}", First: "in its first second, with nobody touching a key: running true → false"}, {Name: "b", Said: "no"}}
	for _, look := range []bool{true, false} {
		if s := doubtAsk(p, "a train", wrong, true, look); strings.Count(s, "without any check, in its first second, with nobody touching a key: running true → false. (That's what the person begins with.)") != 1 {
			t.Errorf("he isn't told (look: %v):\n%s", look, s)
		}
	}
	if wrong[0].First = ""; strings.Contains(doubtAsk(p, "a train", wrong, true, false), "without any check") {
		t.Error("he's told of nothing")
	}
}

func TestWhatSetsItBack(t *testing.T) {
	const first = "in its first second, with nobody touching a key: running true → false; missed 0 → 6; minutes 1300 → 1301.2; stations[0].missed false → true; ready false → true; hover false → true; game.isOver false → true"
	const html = `<script>
let running = true;
function reset(hard) { if (hard) { v = 0; } for (const st of stations) { st.served = st.missed = false; } say("}"); }
const again = async (how) => { running = true; };
class Game {
  restart() { this.isOver = false; }
}
function look() { if (running === true && missed == false) hover = false; ready = false; }
</script>`
	for code, want := range map[string]string{
		"running = true; T.assert(v > 0);":                          "`running` back to true",
		"window.running=true;":                                      "`running` back to true",
		"reset(); T.assert(1);":                                     "`stations[0].missed` back to false",
		"await again(1); reset(true);":                              "`running` back to true and `stations[0].missed` back to false",
		"game.restart();":                                           "`game.isOver` back to false",
		"for (const s of stations) s.missed = x = false;":           "`stations[0].missed` back to false",
		"look(); T.assert(running === true);":                       "",
		"T.reset(); running = false; notrunning = true; nowhere();": "",
		"ready = false; hover = false;":                             "",
	} {
		got := setsBack(code, html, first)
		if want == "" && got != "" || want != "" && !strings.HasPrefix(got, onlySetBack+want+". The page") {
			t.Errorf("%s\n%q\nwant %q", code, got, want)
		}
	}
	if got := setsBack("running = true; reset();", html, "from its start screen on: running false → true; state \"title\" → \"play\"; stations[0].missed true → false"); got != "" {
		t.Errorf("nothing was lost there: %q", got)
	}
	if got := bodyOf("<script>function a() { if (x) { y = '}'; } z(); }\nfunction b() {}</script>", "a"); got != "{ if (x) { y = '}'; } z(); }" {
		t.Errorf("a function's body: %q", got)
	}
}
