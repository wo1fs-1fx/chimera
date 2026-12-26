package main

import (
	"context"
	"regexp"
	"strings"
	"sync"
	"testing"
)

var manyTimesRe = regexp.MustCompile(`\d{2,} times( of \d+)?`)

// whyPage is a page with that script in it, which has enough on it to be more than a blank one.
func whyPage(code string) string {
	return "<!doctype html><html><head><title>A game</title></head><body><p>Something to look at, and more of it.</p>\n<script type=\"module\">\n" + code + "\n</script></body></html>"
}

// A check that came out wrong brings along what stood in the way of it, whichever way the page comes to that line.
func TestWhatStoodInTheWay(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	var all sync.WaitGroup
	few := make(chan bool, 5)
	for _, c := range []struct{ name, code, check, want string }{
		{"a door nobody can win through", `const HALL = 17, door = { opening: false, open: 0 };
class Game {
  constructor() { this.state = "playing"; this.won = false; this.wave = 0; this.player = { x: 0, z: 0 }; }
  start() { this.state = "playing"; this.won = false; }
  win() {
    this.state = "won";
    this.won = true;
  }
  step(dt) {
    if (this.state !== "playing") return;
    const p = this.player;
    if (door.opening && door.open < 1) door.open = Math.min(1, door.open + dt * 5);
    // the way out
    if (!door.opening && p.z < -(HALL - 0.6) && Math.abs(p.x) < 2.2 && door.open > 0.9) this.win();
    if (this.wave >= 3 && !door.opening) door.opening = true;
  }
}
const game = new Game();
function frame() { game.step(1 / 60); requestAnimationFrame(frame); }
requestAnimationFrame(frame);`,
			`game.wave = 3; await T.wait(99); T.assert(door.open >= 1); game.player.z = -18; await T.wait(200); game.player.z = 0; await T.wait(60); T.assert(game.state === "won" || game.won, "no victory: " + game.state, "no");`,
			"\n- Line 8, `this.state = \"won\";`, never ran. It's in `win`, which line 16 calls: `if (!door.opening && p.z < -(HALL - 0.6) && Math.abs(p.x) < 2.2 && door.open > 0.9) this.win();`. Its condition was looked at N times and was never true. The closest it came: `!door.opening` false; `p.z < -(HALL - 0.6)` true (-18 < -16.4); `Math.abs(p.x) < 2.2` true (0 < 2.2); `door.open > 0.9` true (1 > 0.9). What made `!door.opening` false: line 17, `if (this.wave >= 3 && !door.opening) door.opening = true;`. It ran once; the first time: `this.wave >= 3` true (3 >= 3); `!door.opening` true."},
		{"too many of them wanted", `const CRATES = 10; let collected = 0, playing = true, speed = 1;
const boat = { x: 0 }, crates = Array.from({ length: 12 }, (_, i) => ({ x: i * 5, taken: false }));
function end(won) { playing = false; }
function step() {
  if (!playing) return;
  for (const c of crates) {
    if (c.taken || Math.abs(c.x - boat.x) > 1) continue;
    c.taken = true;
    collected++;
    if (collected > CRATES) end(true);
  }
}
setInterval(step, 16);`,
			`for (const c of crates.slice(0, 10)) { boat.x = c.x; await T.wait(99); T.assert(c.taken); } await T.wait(100); T.assert(!playing, "it goes on with " + collected, "no");`,
			"\n- Line 5, `function end(won) { playing = false; }`, never ran. It's in `end`, which line 12 calls: `if (collected > CRATES) end(true);`. Its condition was looked at 9 times and was never true. The closest it came: `collected > CRATES` false (10 > 10), as every time."},
		{"left behind before it began", `const stations = [{ z: -95, waiting: 3, served: false, missed: false }, { z: -190, waiting: 2, served: false, missed: false }], train = { z: 0, speed: 0 };
let pax = 0;
function step() {
  for (const st of stations) {
    const dz = st.z - train.z;
    if (!st.served && !st.missed) {
      if (Math.abs(dz) < 4 && train.speed < 0.2) {
        st.served = true;
        pax += st.waiting;
      }
    }
    if (!st.served && !st.missed && dz < -20) { st.missed = true; }
  }
}
setInterval(step, 16);`,
			`const was = pax; train.z = -95; train.speed = 0; await T.wait(99); T.assert(pax > was, "no");`,
			"\n- Line 11, `pax += st.waiting;`, never ran. It stands under line 8, `if (!st.served && !st.missed) {`, and that condition was looked at N times and was never true. The closest it came: `!st.missed` false, as every time; `!st.served` true. What made `!st.missed` false: line 14, `if (!st.served && !st.missed && dz < -20) { st.missed = true; }`. It ran twice before the check began, by the page itself; the first time: `!st.served` true; `!st.missed` true; `dz < -20` true (-95 < -20)."},
		{"over before it began", `const game = { state: "playing", lives: 3, x: 0 }; let fuel = 0;
function lose(why) { game.state = "over"; }
function tick() {
  if (game.state !== "playing") return;
  game.x += 0.2;
  if (fuel <= 0) lose("no fuel");
}
setInterval(tick, 16);`,
			`await T.wait(50); T.assert(game.state === "playing", "it's " + game.state);`,
			"\n- Line 4, `function lose(why) { game.state = \"over\"; }`, set it otherwise. It ran once before the check began, by the page itself; the first time: `fuel <= 0` true (0 <= 0)."},
		{"over while it ran", `let t = 0, on = false, over = false;
setInterval(() => { if (on) t += 1; if (t > 5) over = true; }, 16);`,
			`on = true; await T.wait(200); T.assert(!over, "over at " + t);`,
			"\n- Line 4, `setInterval(() => { if (on) t += 1; if (t > 5) over = true; }, 16);`, set it otherwise. It ran N times; the first time: `t > 5` true (6 > 5)."},
		{"it did run, right under its condition", `let hits = 0, t = 0; const start = performance.now();
setInterval(() => { t++; if (hits < 3) hits++; }, 16);`,
			`T.assert(hits > 4, "only " + hits); `,
			"\n- Line 4, `setInterval(() => { t++; if (hits < 3) hits++; }, 16);`, ran 3 times before the check began, by the page itself, and never since. Its condition was looked at N times and was never true. The closest it came: `hits < 3` false (3 < 3), as every time."},
		{"it did run, under its condition", `let hits = 0, on = false;
setInterval(() => { if (on && hits < 3) hits++; }, 16);`,
			`on = true; await T.wait(99); T.assert(hits > 4, "only " + hits);`,
			"\n- Line 4, `setInterval(() => { if (on && hits < 3) hits++; }, 16);`, ran 3 times: by it `hits` went from 0 to 3."},
		{"it ran, and changed nothing", `let gas = 100; const keys = {}, bar = { style: { width: "" } };
addEventListener("keydown", (e) => { keys[e.code] = true; });
function start() { gas = 100; }
function step(dt) {
  const burning = keys.Space && gas > 0;
  if (burning) { bar.on = true; gas = Math.max(gas, gas - 11 * dt); }
  else gas = Math.min(100, gas + 4.5 * dt);
  bar.style.width = gas + "%";
}
setInterval(() => step(0.016), 16);`,
			`gas = 80; T.down("Space"); await T.wait(200); const g1 = gas; T.up("Space"); T.assert(g1 < 80, "gas did not drain: " + g1);`,
			"\n- Line 8, `if (burning) { bar.on = true; gas = Math.max(gas, gas - 11 * dt); }`, ran N times and changed nothing: `gas` was the same after it as before it, every time, 80." +
				"\n- Line 9, `else gas = Math.min(100, gas + 4.5 * dt);`, ran N times before the check began, by the page itself, and never since. Line 8, `if (burning) { bar.on = true; gas = Math.max(gas, gas - 11 * dt); }`, led away from there N times of N. The last time: `burning` true."},
		{"only what happened since it began", `let on = 0, t = 0, last = 0, go = false;
setInterval(() => {
  t++;
  if (t < 4 || go) {
    on = t < 4 ? 1 : 2 // one or two
    last = t
  }
}, 16);`,
			`await T.wait(80); go = true; await T.wait(60); T.assert(on === 3, "it's " + on);`,
			"\n- Line 7, `on = t < 4 ? 1 : 2 // one or two`, ran N times: by it `on` went from 1 to 2."},
		{"the check calls it itself", `let lives = 3; const words = [];
function hurt() { lives = Math.max(0, lives - 1); }
addEventListener("keydown", (e) => { if (e.key === "h") hurt(); });`,
			`hurt(); T.assert(lives === 0, "still " + lives);`,
			"\n- Line 4, `function hurt() { lives = Math.max(0, lives - 1); }`, ran once: by it `lives` went from 3 to 2."},
		{"put there, and taken away again", `const NAMES = ["air", "stone"], blocks = new Uint8Array(64), me = { x: 9 };
const at = (x, y) => y >= 0 ? blocks[y * 8 + x] : 0;
function put(x, y, id) { if (x >= 0) { blocks[y * 8 + x] = id; } }
const getBlock = (x, y) => NAMES[at(x, y)];
const inMe = (x) => x === me.x;
function place(x, y) {
  const was = at(x, y);
  put(x, y, 1);
  if (!inMe(x)) { put(x, y, was); return false; }
  return true;
}
addEventListener("keydown", (e) => { if (e.code === "KeyE") place(2, 3); });`,
			`const was = getBlock(2, 3); T.down("e"); await T.wait(50); T.up("e"); const after = getBlock(2, 3); T.assert(was === "air" && after !== "air", "it went from " + was + " to " + after);`,
			"\n- Line 5, `function put(x, y, id) { if (x >= 0) { blocks[y * 8 + x] = id; } }`, ran twice: by it `blocks[y * 8 + x]` went from 0 to 1, called by line 10 `put(x, y, 1);`; then from 1 to 0, called by line 11 `if (!inMe(x)) { put(x, y, was); return false; }`."},
		{"called from two places", `let y = 0, on = false; const crates = [];
function all() { for (const c of crates) { y += c; } }
function step() {
  if (on) all();
  all();
}
setInterval(step, 16);`,
			`await T.wait(99); T.assert(y > 0, "no");`, ""},
		{"a loop with nothing in it", `let paused = false, y = 0; const crates = [];
function step() {
  if (paused) return;
  for (const c of crates) { y += c; }
}
setInterval(step, 16);`,
			`await T.wait(99); T.assert(y > 0, "no");`, ""},
		{"one condition in another", `const all = [{ y: 3, hit: false }]; let won = false;
setInterval(() => {
  if (all.some((c) => { if (c.y > 9) c.hit = true; return c.hit; })) { won = true; }
}, 16);`,
			`await T.wait(99); T.assert(won && all[0].hit, "no");`,
			"\n- Line 5, `if (all.some((c) => { if (c.y > 9) c.hit = true; return c.hit; })) { won = true; }`, never ran. Its condition was looked at N times and was never true. The closest it came: `all.some((c) => { if (c.y > 9) c.hit = true; return c.hit; })` not looked at."},
		{"too far, and asked with a call", `const ghost = { x: 9, on: false }; let hits = 0; const far = (g) => Math.abs(g.x) > 2 || g.on;
function show() { ghost.on = true; }
function step() {
  if (far(ghost) || ghost.x < -5) return;
  hits++;
}
setInterval(step, 16); show();`,
			`await T.wait(99); T.assert(hits > 0, "no");`,
			"\n- Line 7, `hits++;`, never ran. Line 6, `if (far(ghost) || ghost.x < -5) return;`, led away from there N times of N. The last time: `ghost.x < -5` false (9 < -5); `far(ghost)` true."},
		{"over, so nothing goes on", `const game = { state: "playing", lives: 3, x: 0 }; let fuel = 0;
function lose(why) { game.state = "over"; }
function tick() {
  if (game.state !== "playing") return;
  game.x += 0.2;
  if (fuel <= 0) lose("no fuel");
}
setInterval(tick, 16);`,
			`await T.wait(99); T.assert(game.x > 3, "no");`,
			"\n- Line 7, `game.x += 0.2;`, ran once before the check began, by the page itself, and never since. Line 6, `if (game.state !== \"playing\") return;`, led away from there N times of N. The last time: `game.state !== \"playing\"` true (\"over\" !== \"playing\"). What made `game.state !== \"playing\"` true: line 4, `function lose(why) { game.state = \"over\"; }`. It ran once before the check began, by the page itself; the first time: `fuel <= 0` true (0 <= 0)."},
		{"turned back", `let paused = true, x = 0, lives = 3;
function tick() {
  if (paused) return;
  x += 1;
}
function hurt() { lives--; }
setInterval(tick, 16);
addEventListener("keydown", (e) => { if (e.key === "p") paused = !paused; });`,
			`await T.wait(99); T.assert(x > 3, "no");`,
			"\n- Line 6, `x += 1;`, never ran. Line 5, `if (paused) return;`, led away from there N times of N. The last time: `paused` true."},
		{"the other half", `let score = 0, lost = 0; const kinds = ["rock", "star"];
function take(kind) {
  if (kind === "rock" || kind === "star") { lost++; }
  else { score++; }
}
setInterval(() => { for (const k of kinds) take(k); }, 16);`,
			`await T.wait(99); T.assert(score > 0, "no");`,
			"\n- Line 6, `else { score++; }`, never ran. Line 5, `if (kind === \"rock\" || kind === \"star\") { lost++; }`, led away from there N times of N. The last time: `kind === \"rock\"` false (\"star\" === \"rock\"); `kind === \"star\"` true (\"star\" === \"star\")."},
		{"nobody calls it", `let fuel = 5; const balloon = { y: 0 };
function refuel() { fuel = Math.min(9, fuel + 3); }
setInterval(() => { balloon.y += 0.1; }, 16);`,
			`T.assert(fuel > 5, "no fuel: " + fuel);`,
			"\n- Line 4, `function refuel() { fuel = Math.min(9, fuel + 3); }`, never ran. It's in `refuel`, and nothing on the page calls that."},
		{"it did run", `let fire = 5, wood = 2; const hero = { x: 0, near() { return Math.abs(this.x) < 2; } };
const feed = () => {
  if (wood > 0 && hero.near()) { wood--; fire = Math.min(5, fire + 3); }
};
addEventListener("keydown", (e) => { if (e.key === "e") feed(); });`,
			`await T.key("e"); T.assert(fire > 5, "it's at " + fire);`,
			"\n- Line 5, `if (wood > 0 && hero.near()) { wood--; fire = Math.min(5, fire + 3); }`, ran once and changed nothing: `fire` was the same after it as before it, every time, 5."},
		{"a key it never hears", `let open = false; const door = { x: 3 }, hero = { x: 0 }; let tries = 0;
function reach() { return ++tries > 0; }
addEventListener("keydown", (e) => {
  if (e.key !== "e") return;
  Math.abs(door.x - hero.x) < 1.5 && reach() && (open = true);
});`,
			`await T.key("e"); T.assert(open, "shut");`,
			"\n- Line 7, `Math.abs(door.x - hero.x) < 1.5 && reach() && (open = true);`, never ran. Its condition was looked at once and was never true. The closest it came: `Math.abs(door.x - hero.x) < 1.5` false (3 < 1.5); `reach()` not looked at."},
		{"in a script that wraps it all", `(() => {
  const crates = [{ y: 9, x: 5, caught: false }], forks = { x: 0, load: [] };
  const step = () => {
    crates.forEach((c) => {
      if (c.y > 8 && Math.abs(c.x - forks.x) < 2 /* wide enough */) {
        c.caught = true;
        forks.load.push(c); // it lands on them
      }
    });
    requestAnimationFrame(step);
  };
  step();
})();`,
			`await T.wait(100); T.assert(forks.load.length === 1, "none on them");`,
			"\n- Line 9, `forks.load.push(c); // it lands on them`, never ran. It stands under line 7, `if (c.y > 8 && Math.abs(c.x - forks.x) < 2 /* wide enough */) {`, and that condition was looked at N times and was never true. The closest it came: `Math.abs(c.x - forks.x) < 2` false (5 < 2), as every time; `c.y > 8` true (9 > 8)."},
	} {
		all.Add(1)
		go func() { // (each waits out what it waits for more than once)
			defer all.Done()
			few <- true
			defer func() { <-few }()
			page := whyPage(c.code)
			if strings.HasPrefix(c.code, "(()") {
				page = strings.Replace(page, ` type="module"`, "", 1)
			}
			list, why := pageChecks(context.Background(), "check(\"a\", async (T) => { "+c.check+" });", page, "", false)
			if why != "" || len(list) != 1 || list[0].OK {
				t.Errorf("%s: %q %s", c.name, why, mustJSON(list))
				return
			}
			got := manyTimesRe.ReplaceAllStringFunc(list[0].InWay, func(s string) string {
				return map[bool]string{true: "N times of N", false: "N times"}[strings.Contains(s, "of")]
			})
			if got != c.want {
				t.Errorf("%s:\n%s\nwant\n%s", c.name, got, c.want)
			}
		}()
	}
	all.Wait()
}

// How the way to a place is read from the page's code: past which conditions, in which function, and from where that's
// called.
func TestTheWayToAPlace(t *testing.T) {
	var told func(s script, w way) string
	told = func(s script, w way) string {
		var b strings.Builder
		if w.alone {
			b.WriteString("alone")
		}
		for _, g := range w.gates {
			b.WriteString(map[bool]string{true: " | not ", false: " | "}[g.turns] + strings.Join(strings.Fields(s.said[g.from:g.to]), " "))
		}
		if w.fn != "" {
			b.WriteString(" | in " + w.fn)
		}
		for _, c := range w.calls {
			b.WriteString(" <" + told(s, c) + ">")
		}
		return b.String()
	}
	for code, want := range map[string]string{
		"function f() { @x = 1; }":                                                                                   "alone | in f",
		"function f() { if (a) @x = 1; }":                                                                            " | a | in f",
		"function f() { if (a) { b(); @x = 1; } }":                                                                   "alone | a | in f",
		"function f() { if (a && b) { if (c) @x = 1; } }":                                                            " | c | a && b | in f",
		"function f() { if (a) y(); else @x = 1; }":                                                                  " | not a | in f",
		"function f() { if (a) { y(); } else if (b) { @x = 1; } else z(); }":                                         "alone | b | not a | in f",
		"function f() { if (a) y(); else if (b) z(); else @x = 1; }":                                                 " | not b | not a | in f",
		"function f() { if (p) return; if (q) y(); @x = 1; }":                                                        "alone | not p | in f",
		"function f() { if (p) { say('return'); return; } for (const e of all) { if (e.dead) continue; @e.hp--; } }": "alone | not e.dead | not p | in f",
		"function f() { if (p) { if (q) return; y(); } @x = 1; }":                                                    "alone | in f", // it leaves only sometimes
		"function f() {\n  const { a, b } = c, d = { e: 1 }, g = [1, 2]\n  if (a) return\n  y()\n  @x = 1\n}":        "alone | not a | in f",
		"const f = () => { @x = 1; }":                                                                                "alone | in f", "const o = { f() { @x = 1; } }": "alone | in f", "const o = { f: async (e) => { @x = 1; } }": "alone | in f",
		"class G { f(a = 1) { @this.x = 1; } }": "alone | in f", "const f = function () { @x = 1; }": "alone | in f", "const f = (e) => (@x = e);": " | in f",
		"function f() { all.forEach((c) => { if (c.y > 9) { @c.hit = true; } }); }":                       "alone | c.y > 9 | in f",
		"function f() { if (on) all.forEach((c) => { @c.hit = true; }); }":                                "alone | on | in f",
		"function f() { setTimeout(() => { @x = 1; }, 100); }":                                            "alone",
		"addEventListener('keydown', (e) => { if (e.key === 'p') @x = !x; });":                            " | e.key === 'p'",
		"function f() { near && !busy && (@x = 1); }":                                                     " | near && !busy | in f",
		"function f() { a ? (@x = 1) : 0; }":                                                              " | in f",
		"function f() { switch (k) { case 'a': case 'b': @x = 1; break; } }":                              " | in f",
		"function f() { try { @x = 1; } finally { y(); } }":                                               "alone | in f",
		"function f() { do @x++; while (x < 3); }":                                                        " | in f",
		"function f() { while (x < 3) { @x++; } }":                                                        "alone | in f",
		"function f() { const doc = 1; document.title = 'if (a) return;'; /* if (b) return; */ @x = 1; }": "alone | in f",
		"function win() { @won = true; } function f() { if (n > 9) win(); } setInterval(f, 9);":           "alone | in win < | n > 9 | in f>",
		"class G { win() { @this.won = true; } step() { if (this.n > 9) { this.win(); } } } g.step();":    "alone | in win <alone | this.n > 9 | in step <>>",
		"function f() { hit && @lives--; }":                                                               " | hit | in f",
		"function f() { all.forEach((c) => @c.hit = true); }":                                             " | in f",
		"function f() { ok = near && (@x = 1); }":                                                         " | in f",
		"function f() { a && b ? (@x = 1) : 0; }":                                                         " | in f",
		"function f() { a || b && (@x = 1); }":                                                            " | in f",
		"function f() { return near && (@x = 1); }":                                                       " | in f",
		"function f() { try { y(); } catch (e) { @x = 1; } }":                                             "alone | in f",
		"function f() { if (p) return; if (q) { say(); return; } @x = 1; }":                               "alone | not q | not p | in f",
		"class G { won = 0; f() { @this.won = 1; } }":                                                     "alone | in f",
		"@x = 1;": "",
	} {
		at := strings.Index(code, "@")
		s := scriptOf(whyPage(strings.Replace(code, "@", "", 1)))
		place := strings.Index(s.page, "<script type=\"module\">\n") + len("<script type=\"module\">\n") + at
		if got := told(s, s.wayTo(place, whyDeep)); got != want {
			t.Errorf("%s\n   %q\n   %q", code, got, want)
		}
	}
	// And where the statement begins that it's in: something is put before that.
	for code, want := range map[string]string{
		"a = 1; const { c, d } = e, @f = 2;": "const { c", "const c = { d }, @e = 1": "const c", "y(); @x.y = z(1, [2])": "x.y", "if (a) { b(); } @x = 1": "x = 1", "const f = (a) => { b(a) }\n@x = 1": "x = 1",
		"a = b\n  + c\n@x = 1": "x = 1", "a = b +\n  c, @x = 1": "a = b", "return\n@x": "return", "all\n  .map(f)\n  .forEach(@g)": "g)", "(a)[@b] = 2": "b]", "foo(1)\n@bar(2)": "bar", "const x = a ? b : @c": "const x", "do @x++; while (y)": "x++", "undo\n@x = 1": "x = 1",
	} {
		at := strings.Index(code, "@")
		s := script{code: strings.Replace(code, "@", "", 1)}
		if got := s.begins(at); !strings.HasPrefix(s.code[got:], want) {
			t.Errorf("%q begins with %q, not %q", code, s.code[got:], want)
		}
	}
}

// Which lines of a page could have made it so: of `state === "won"` the one that says "won", of `!paused` one that says false.
func TestTheLinesThatCouldHave(t *testing.T) {
	s := scriptOf(whyPage(`let score = 0, lives = 3, paused = false, over = false, wave = 1;
const door = { open: false }, crates = [], game = { state: "title", won: false, hero: { hp: 3 } };
function start() { game.state = "playing"; score = 0; lives = 3; over = false; door.open = false; }
function hit() { lives -= 1; if (lives <= 0) { over = true; game.state = "over"; } }
function win() { game.state = 'won'; game.won = true; }
function pause() { paused = !paused; }
function go() { paused = false; }
function take(c) { crates.push(c); score += 10; door.open = true; game.hero.hp++; }
function next() { wave = Math.min(9, wave + 1); return wave === 3; }
function crew() { for (const c of game.crew) { c.fit = 1; } for (const e of list) { e.x.done = true; } }
function name(n) { door.name = "the way out"; combo = 0; }
const allDown = () => crates.length > 3 && door.open;`))
	for wants, want := range map[string]string{
		`() => game.state === "won"`:                               `game.state = 'won'`,
		`() => game.state !== "playing"`:                           `game.state = "over"; game.state = 'won'`,
		`() => game.won || game.state === 'over'`:                  `game.won = true; game.state = "over"`,
		`async () => (over\n)`:                                     `over = true`,
		`() => !over && lives > 2`:                                 `over = false; lives -= 1`,
		`() => paused === true`:                                    `paused = !paused`,
		`() => !paused`:                                            `paused = false`,
		`() => door.open === false`:                                `door.open = false`,
		`() => door.open`:                                          `door.open = true`,
		`() => score > was`:                                        `score += 10`,
		`() => crates.length === 1 && crates[0].x > 2`:             `crates.push(c)`,
		`() => wave === 2`:                                         `wave = Math.min(9, wave + 1)`,
		`() => game.hero.hp === 4`:                                 `game.hero.hp++`,
		`() => allDown()`:                                          `crates.push(c); door.open = true`,
		`() => document.title === "x" && T.down && Math.max(1, 2)`: ``,
		`() => "over" === nothing`:                                 ``,
		`() => door.name.length > 3`:                               `door.name = "the way out"`,
		`() => game.crew[0].fit === 1 && list[2].x.done`:           `c.fit = 1; e.x.done = true`,
		`() => combo === 0`:                                        `combo = 0`,
	} {
		var got []string
		for _, at := range s.whySets(strings.ReplaceAll(wants, `\n`, "\n"), 1) {
			line := s.said[s.begins(at):]
			got = append(got, strings.TrimSpace(line[:strings.IndexByte(line, ';')]))
		}
		if strings.Join(got, "; ") != want {
			t.Errorf("%s\n   %s\n   %s", wants, strings.Join(got, "; "), want)
		}
	}
	// What a part of a condition asks can be asked once more only when nothing changes by that.
	s = scriptOf(whyPage(`let n = 0; const near = (a, b) => { const d = Math.hypot(a.x - b.x, a.y - b.y); return d < 2; }, taken = (c) => { n++; return c.t; }, far = (a) => !near(a, a), odd = () => far(1) && taken(2);`))
	for part, want := range map[string]bool{
		"a.x > 3 && !b.y": true, "near(p, q)": true, "far(p)": true, "taken(c)": false, "odd()": false, "all.some((c) => c.on)": true, "all.some((c) => (c.on = 1))": false,
		"n++ < 3": false, "--n": false, "Math.abs(x) <= 2": true, "Math.random() < 0.1": false, "keys.has(k)": true, "clock.getDelta() > 0": false, "this.step(dt)": false, "x >= 1 && y !== 2 && z == 3": true, "(m = re.exec(s))": false, "new Date() > d": false,
	} {
		if got := s.harmless(part, 2); got != want {
			t.Errorf("%s: %v", part, got)
		}
	}
}

// A line that sets one thing and does nothing else is looked at before and after it. Which lines are that, and from where
// to where each of them goes.
func TestALineThatSetsOneThing(t *testing.T) {
	for code, want := range map[string]string{ // the place is at the @
		"function f() { @gas = Math.max(gas, gas - 1); on = true; }": "gas | gas = Math.max(gas, gas - 1);",
		"function f() { this.@fuel -= 0.1 }":                         "this.fuel | this.fuel -= 0.1 ",
		"function f() { if (on) @gas = 1; else gas = 2; }":           "gas | gas = 1;",
		"function f() { if (on) gas = 1; else @gas = 2; }":           "gas | gas = 2;",
		"function f() { for (const s of all) @s.x += 1; }":           "s.x | s.x += 1;",
		"function f() { do @n++; while (n < 3); }":                   "n | n++;",
		"function f() { ++@n; }":                                     "n | ++n;",
		"function f() { @blocks[y * 8 + x] = id; }":                  "blocks[y * 8 + x] | blocks[y * 8 + x] = id;",
		"function f() {\n  go()\n  @gas = 1\n  go()\n}":              "gas | gas = 1",
		"function f() {\n  @gas = 1\n    + 2;\n}":                    "gas | gas = 1\n    + 2;",
		"function f() {\n  @gas = [1,\n 2]\n}":                       "gas | gas = [1,\n 2]\n",
		"function f() { @gas = 1 // empty\n}":                        "gas | gas = 1 // empty\n",
		"const f = () => @gas = 1;":                                  "", // what it gives back
		"function f() { @a = 1, b = 2; }":                            "", // two things
		"function f() { go(@gas = 1); }":                             "",
		"function f() { for (@i = 0; i < 3; i++) go(); }":            "",
		"function f() { for (let i = 0; i < 3; @i++) go(); }":        "",
		"function f() { switch (k) { case 1: @gas = 1; } }":          "",
		"function f() { const @gas = 1; }":                           "",
		"function f() { return @gas = 1; }":                          "",
		"function f() { on && (@gas = 1); }":                         "",
		"function f() { @all.push(1); }":                             "", // that's told by its being run
		"function f() { all[@i++] = 1; }":                            "", // looked at twice it would go on by two
		"function f() { @all[i++] = 1; }":                            "",
		"function f() { a = @b = 1; }":                               "", // that would be a
		"function f() { go().@gas = 1; }":                            "",
		"function f() { @gas === 1; }":                               "",
		"function f() { const o = { @gas: 1 }; }":                    "",
		"@gas = (1": "",
	} {
		at := strings.IndexByte(code, '@')
		page := whyPage(strings.Replace(code, "@", "", 1))
		s := scriptOf(page)
		got := ""
		if from, to, thing := s.sets(strings.Index(page, "\n") + 25 + at); thing != "" {
			got = thing + " | " + page[from:to]
		}
		if got != want {
			t.Errorf("%s:\n%q\nwant\n%q", code, got, want)
		}
	}
}

// What such a line did, in words.
func TestWhatALineDid(t *testing.T) {
	s := scriptOf(whyPage("function put(id) { block = id; }\nfunction place(id) { put(id);\n  if (!mine) put(0); }"))
	at := strings.Index(s.page, "block = id")
	w := way{at: at, stmt: at, end: at + 11, thing: "block"}
	for name, c := range map[string]struct {
		saw     placeSaw
		want    string
		nothing bool
	}{
		"nothing changed":            {placeSaw{Sets: 9, Stays: "80"}, " and changed nothing: `block` was the same after it as before it, every time, 80.", true},
		"nothing, of a thing":        {placeSaw{Sets: 9}, " and changed nothing: `block` was the same after it as before it, every time.", true},
		"it never came to it":        {placeSaw{}, ".", false},
		"many times":                 {placeSaw{Sets: 9, Moved: 9, From: "80", To: "71", Steps: [][]string{{"80", "79"}, {"79", "78"}, {"78", "77"}}}, ": by it `block` went from 80 to 71.", false},
		"many times, from two lines": {placeSaw{Sets: 9, Moved: 9, From: "80", To: "71", Steps: [][]string{{"80", "79", "3", "4"}, {"79", "80", "3", "5"}, {"80", "79", "3", "4"}}}, ": by it `block` went from 80 to 71.", false},
		"many times, of things":      {placeSaw{Sets: 9, Moved: 9, Steps: [][]string{{"", ""}, {"", ""}, {"", ""}}}, ".", false},
		"once":                       {placeSaw{Sets: 1, Moved: 1, From: "0", To: "1", Steps: [][]string{{"0", "1", "3", "4", "9"}}}, ": by it `block` went from 0 to 1, called by line 4 `function place(id) { put(id);`.", false},
		"once, called by nobody":     {placeSaw{Sets: 1, Moved: 1, From: "0", To: "1", Steps: [][]string{{"0", "1", "3", "", ""}}}, ": by it `block` went from 0 to 1.", false},
		"once, called from its line": {placeSaw{Sets: 1, Moved: 1, From: "0", To: "1", Steps: [][]string{{"0", "1", "3", "3"}}}, ": by it `block` went from 0 to 1.", false},
		"put and taken away":         {placeSaw{Sets: 2, Moved: 2, From: "0", To: "0", Steps: [][]string{{"0", "1", "3", "4", "9"}, {"1", "0", "3", "5", "9"}}}, ": by it `block` went from 0 to 1, called by line 4 `function place(id) { put(id);`; then from 1 to 0, called by line 5 `if (!mine) put(0); }`.", false},
		"twice from one line":        {placeSaw{Sets: 2, Moved: 2, From: "0", To: "2", Steps: [][]string{{"0", "1", "3", "4", "9"}, {"1", "2", "3", "4", "9"}}}, ": by it `block` went from 0 to 2.", false},
		"and back, from one line":    {placeSaw{Sets: 2, Moved: 2, From: "0", To: "0", Steps: [][]string{{"0", "1", "3", "4"}, {"1", "0", "3", "4"}}}, ": by it `block` went from 0 to 1; then from 1 to 0.", false},
		"twice, of things":           {placeSaw{Sets: 2, Moved: 2, Steps: [][]string{{"", "1", "3", "4"}, {"1", "", "3", "5"}}}, ".", false},
	} {
		is, nothing := (whySaw{s, []*placeSaw{&c.saw}, map[int]int{at: 0}}).did(w)
		if is != c.want || nothing != c.nothing {
			t.Errorf("%s: %v\n%s\nwant\n%s", name, nothing, is, c.want)
		}
	}
	w.end = 0
	if is, _ := (whySaw{s, []*placeSaw{{Sets: 1, Moved: 1, From: "0", To: "1"}}, map[int]int{at: 0}}).did(w); is != "." {
		t.Errorf("a line that does more: %s", is)
	}
}

// A check's condition speaks of its own names now and then. What they stand for is what it's about.
func TestWhatACheckCallsItStandsForSomething(t *testing.T) {
	code := `await T.wait(9); const g1 = gas; const w = bar.style.width, more = g1 + 1; let to = () => gas; const far = Math.hypot(a.x, a.y);
  const text = "g1 is here"
  T.assert(…);`
	for wants, want := range map[string]string{
		"() => g1 < 80":          "() => gas < 80",
		`g1 < 80, "g1 is " + g1`: `gas < 80, "g1 is " + gas`,
		"more > 3":               "(gas + 1) > 3",
		"far < 2 && !it.far":     "(Math.hypot(a.x, a.y)) < 2 && !it.far",
		"to() > 1":               "to() > 1",
		"text !== other":         `("g1 is here") !== other`,
		"w === \"\"":             "bar.style.width === \"\"",
		"state === \"won\"":      "state === \"won\"",
	} {
		if got := inIts(wants, code); got != want {
			t.Errorf("%s: %s, want %s", wants, got, want)
		}
	}
	long := "const long = " + strings.Repeat("a + ", 50) + "a;"
	if got := inIts("long > 3", long); got != "long > 3" {
		t.Errorf("a long one: %s", got)
	}
}

// Of several lines that set a thing, those that only begin everything anew are left out, unless there's nothing else.
func TestWhichLinesAreLookedAt(t *testing.T) {
	for code, want := range map[string]string{
		"let gas = 1;\nfunction start() { gas = 100; }\nfunction step() { gas -= 1; }":    "step",
		"let gas = 1;\nfunction start() { gas = 100; }\nfunction resetAll() { gas = 9; }": "start resetAll",
		"let gas = 1;\nfunction step() { if (gas > 0) gas -= 1; else gas = 0; }":          "step",
	} {
		var got []string
		for _, w := range scriptOf(whyPage(code)).waysOf("() => gas === 50") {
			got = append(got, w.fn)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s: %q", code, got)
		}
	}
}
