package main

import (
	"context"
	"slices"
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
	const first = "in its first second, with nobody touching a key: running true → false; missed 0 → 6; minutes 1300 → 1301.2; stations[0].missed false → true; ready false → true; hover false → true; loading true → false; game.isOver false → true"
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
		"ready = false; hover = false; loading = true;":             "",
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

// A pause that the page sets after a hit and never lets run out: his check comes out right, since he sets it back by hand.
func TestAPauseSkippedByHand(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	game := func(runs string) string {
		return whyPage(`const game = { lives: 3, safe: 0, busy: false, score: 5 }, ghost = { x: 9 }, player = { x: 0 }; let heat = 4, heading = 0, count = 3, hurt = 0; function again() { count = 3; hurt = 1; } const go = () => { if (count > 0) return 1; if (hurt > 0) return 2; };
function step(dt) {
  ` + runs + `
  if (heading > 7) heading = 0;
  if (game.busy) heading += 0.1;
  if (game.safe > 0 || Math.abs(ghost.x - player.x) > 1) return;
  game.lives--; game.safe = 0.6; game.busy = true; ghost.x = 9;
}
setInterval(() => step(0.016), 16);`)
	}
	touch := `ghost.x = 0; await T.until(() => game.lives === %s);`
	checks := `check("three touches cost three lives", async (T) => {
  ` + strings.Replace(touch, "%s", "2", 1) + `
  game.safe = 0;
  ` + strings.Replace(touch, "%s", "1", 1) + `
  game.safe = 0; ` + strings.Replace(touch, "%s", "0", 1) + `
});
check("it's set up by hand", async (T) => { heat = 0; game.score = 0; game.busy = false; await T.wait(100); T.assert(heat === 0 && game.score === 0); });
check("it's let go", async (T) => { ghost.x = 0; await T.until(() => game.busy); game.busy = false; T.assert(!game.busy); });
check("a count that begins with 3 is skipped", async (T) => { await T.wait(20); count = 0; T.assert(count === 0); });
check("his own, of the same name", async (T) => { let hurt = 1; await T.wait(20); hurt = 0; T.assert(hurt === 0); });
check("a boat from the same beginning", async (T) => { ghost.x = 0; await T.until(() => heading > 0.3); heading = 0; T.assert(heading === 0); });
check("a name of its own", async (T) => { let safe = 0; await T.wait(20); safe = 1; safe = 0; T.assert(safe === 0); });`
	for runs, want := range map[string][2]string{
		"game.safe = Math.max(0, game.safe - dt); if (game.safe < 0.1) game.busy = false;": {},
		"game.safe = Math.max(0, game.safe);": {
			"it comes out right only because it sets `game.safe` back by hand. The page had set that to 0.6 while the check ran, and it never runs out: Chimera waited five seconds for it, and it was 0.6. It's set on line 5: `game.safe = Math.max(0, game.safe);`; line 9: `game.lives--; game.safe = 0.6; game.busy = true; ghost.x = 9;`. Somebody who plays can't set it back, and waiting doesn't help them",
			"it comes out right only because it sets `game.busy` back by hand. The page had set that to true while the check ran, and it never runs out: Chimera waited five seconds for it, and it was true. It's set on line 9: `game.lives--; game.safe = 0.6; game.busy = true; ghost.x = 9;`. Somebody who plays can't set it back, and waiting doesn't help them"},
	} {
		list, why := pageChecks(context.Background(), checks, game(runs), "", false)
		if why != "" || len(list) != 7 {
			t.Fatalf("%q: %q %s", runs, why, mustJSON(list))
		}
		if list[0].Said != want[0] || list[2].Said != want[1] || list[0].OK != (want[0] == "") || list[2].OK != (want[1] == "") || slices.ContainsFunc(append(list[3:], list[1]), func(c twinCheck) bool { return !c.OK }) {
			t.Errorf("%q:\n%s", runs, mustJSON(list))
		}
	}
}

func TestWhatHoldsUp(t *testing.T) {
	s := scriptOf(whyPage(`const INVULN = 1.5, game = { safe: 0, fireIn: 0, yaw: 0, hp: 5, lock: false }; let heading = 0, wait = 0, done = false;
function hit() { game.safe = INVULN; game.hp = 5; }
function step(dt) {
  game.fireIn -= dt; game.yaw += dt; heading = heading + 0.5; if (heading > 6) heading = 0;
  if (game.safe > 0) return;
  if (game.fireIn <= 0 && keys.has("f")) { game.fireIn = 0.45; shoot(); }
  if (!game.lock) { game.lock = true; open(); }
  wait = 3; if (hp > 2) done = true;
}`))
	for name, want := range map[string]bool{"game.safe": true, "game.fireIn": true, "game.lock": true, "game.yaw": false, "heading": false, "wait": false, "done": false, "game.hp": true, "nothing": false, "a+b": false} {
		if s.holdsUp(name) != want {
			t.Errorf("%s: %v", name, !want)
		}
	}
}

// On a page with a start screen a check that came out wrong runs once more as the page loads. What it can't do past that
// screen isn't put down to the screen, unless it goes by that itself.
func TestAChecksOwnMistakePastAStartScreen(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	page := strings.Replace(whyPage(`const MOST = 100, game = { state: "title", fuel: 1 };
const start = () => { if (game.state === "title") { game.state = "playing"; document.getElementById("go").remove(); } };
document.querySelector("#go button").onclick = start;
setInterval(() => { if (game.state === "playing") game.fuel -= 0.001; }, 16);`), "<p>", `<div id="go" style="position:fixed;inset:0;background:#123"><h1>The fire</h1><button>Play</button></div><p>`, 1)
	list, why := pageChecks(context.Background(), `check("it burns down", async (T) => { const was = game.fuel; await T.wait(100); T.assert(game.fuel < was, "it didn't"); MOST = 5; });
check("it begins with the button", async (T) => { T.assert(document.querySelector("#go"), "no start screen"); await T.click("#go button"); T.assert(game.state === "playing"); });
check("its button and then a mistake", async (T) => { await T.click("#go button"); T.assert(game.fuel > 5, "it's " + (game.fuel > 0.9)); });`, page, "", false)
	if why != "" || len(list) != 3 || !list[0].Cant || list[0].Said != "TypeError: Assignment to constant variable." || !list[1].OK || list[2].Cant || list[2].OK || list[2].Said != "it's true" {
		t.Errorf("%q %s", why, mustJSON(list))
	}
}
