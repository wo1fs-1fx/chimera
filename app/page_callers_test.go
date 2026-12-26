package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A page's helper that breaks, and the calls Chrome lists: who's told to have called it, and how it reads in the end.
func TestWhoCalledTheHelper(t *testing.T) {
	const reads = "script error: Uncaught TypeError: Cannot read properties of undefined (reading 'x')"
	const readsZ = "script error: Uncaught TypeError: Cannot read properties of undefined (reading 'z')"
	at := func(problem string, line int) string {
		return problem + " (the page, line " + string(rune('0'+line)) + ", column 5)"
	}
	for name, c := range map[string]struct {
		page    string
		problem string
		calls   []pageCall
		by      string // what's added about the callers
		ends    string // what the quoted lines end in
	}{
		"swapped": {"<script>\nfunction part(geo, mat, x = 0) {\n  const m = new Mesh(geo, mat);\n}\npart(box(1), wood);\npart(stone, box(3)); // that way\n", reads,
			[]pageCall{{"part", 3, 5}, {"", 6, 1}}, ", in `part`, called on line 6", ". Line 6 is `part(stone, box(3)); // that way`: look at what it gives `part(geo, mat, x = 0)`"},
		"an arrow": {"<script>\nconst part = (geo, mat) =>\n  new Mesh(geo, mat);\npart(a, b); part(b, a);\n", reads,
			[]pageCall{{"part", 3, 5}, {"", 4, 13}}, ", in `part`, called on line 4", ": look at what it gives `part(geo, mat)`"},
		"one name without brackets": {"<script>\nconst draw = g => g.fill();\ndraw(a);\ndraw(b);\n", reads,
			[]pageCall{{"draw", 2, 5}, {"", 4, 1}}, ", in `draw`, called on line 4", ". Line 4 is `draw(b);`: look at what it gives `draw(g)`"},
		"a method": {"<script>\nconst kit = {\n  draw(ctx, name) {\n    ctx.drawImage(ART[name], 0, 0);\n  },\n};\nkit.draw(c, 'a');\nkit.draw('b', c);\n", reads,
			[]pageCall{{"draw", 4, 5}, {"", 8, 5}}, ", in `draw`, called on line 8", ". Line 8 is `kit.draw('b', c);`: look at what it gives `draw(ctx, name)`"},
		"a class": {"<script>\nclass Boat {\n  constructor(at) { this.x = at.x; }\n}\nnew Boat({ x: 1 });\nnew Boat();\n", reads,
			[]pageCall{{"Boat", 3, 33}, {"", 6, 1}}, ", in `Boat`, called on line 6 with nothing for `at`", ". Line 6 is `new Boat();`: look at what it gives `Boat(at)`"},
		"what's made of it": {"<script>\nfunction sprite(\n  name = \"oak, pine\", // a tree's\n  x) {\n  const { img } = ART[name];\n  const w = img.width;\n  c.draw(w);\n}\nsprite('a');sprite('b')\n", reads,
			[]pageCall{{"sprite", 7, 5}, {"", 9, 1}}, ", in `sprite`, called on line 9", ": look at what it gives `sprite(name = \"oak, pine\", x)`"},
		"and who called that": {"<script>\nfunction dot(c, x) { c.fill(x); }\nfunction row(c, y) {\n  dot(c, y);\n  dot(c, 2);\n}\nrow(c, 1);\nrow(1, c);\n", reads,
			[]pageCall{{"dot", 2, 23}, {"row", 4, 3}, {"", 8, 1}}, ", in `dot`, called on line 4, in `row`, called on line 8", ". Line 4 is `dot(c, y);`: look at what it gives `dot(c, x)`. Line 8 is `row(1, c);`: look at what it gives `row(c, y)`"},
		"itself": {"<script>\nfunction branch(n) {\n  n.grow();\n  branch(n - 1);\n}\nbranch(5);\nbranch(6);\n", reads,
			[]pageCall{{"branch", 3, 3}, {"branch", 4, 3}, {"branch", 4, 3}, {"", 7, 1}}, ", in `branch`, called on line 4", ": look at what it gives `branch(n)`"},
		"too few": {"<script>\nfunction tint(g, col) { g.c = g.a[1] + col[0]; }\nfunction put(list, geo, x, [y, z], size = 1, col, jit, ...more) {\n  tint(geo, col);\n  list.push(jit);\n}\ntint(a, b); put(L, box(1, 2), 0, [1, 2], 1, RED, .1);\n  put(L,\n    box(1, 2, 3, \"a, b, c\"), // a crate\n    0, [1, 2]);\n", "script error: Uncaught TypeError: Cannot read properties of undefined (reading '0')",
			[]pageCall{{"tint", 2, 43}, {"put", 4, 3}, {"", 8, 3}}, ", in `tint`, called on line 4, in `put`, called on line 8 with nothing for `col`", ". Line 8 is `put(L,`: look at what it gives `put(list, geo, x, [y, z], size = 1, col, jit, ...more)`"},
		"enough, after a comma in words": {"<script>\nfunction put(x = \"a, b\", y) {\n  y.z.w(x);\n}\nput(1);\nput(1, { z: 1,  w: 2 });\n", readsZ,
			[]pageCall{{"put", 3, 3}, {"", 6, 1}}, ", in `put`, called on line 6 with `{ z: 1, w: 2 }` for `y`", ". Line 6 is `put(1, { z: 1,  w: 2 });`: look at what it gives `put(x = \"a, b\", y)`"},
		"words with commas, and no more": {"<script>\nfunction put(x, y) {\n  y.z.w(x);\n}\nput('a, b, c');\nput(1, 2);\n", readsZ,
			[]pageCall{{"put", 3, 3}, {"", 5, 1}}, ", in `put`, called on line 5 with nothing for `y`", ". Line 5 is `put('a, b, c');`: look at what it gives `put(x, y)`"},
		"words, and enough": {"<script>\nfunction put(x, y) {\n  y.z.w(x);\n}\nput(1, 'fox');\nput(1, 2);\n", readsZ,
			[]pageCall{{"put", 3, 3}, {"", 5, 1}}, ", in `put`, called on line 5 with `'fox'` for `y`", ". Line 5 is `put(1, 'fox');`: look at what it gives `put(x, y)`"},
		"nothing at all": {"<script>\nfunction put(x, y) {\n  y.z.w(x);\n}\nput( );\nput(1, 2);\n", readsZ,
			[]pageCall{{"put", 3, 3}, {"", 5, 1}}, ", in `put`, called on line 5 with nothing for `y`", ". Line 5 is `put( );`: look at what it gives `put(x, y)`"},
		"nobody can tell": {"<script>\nfunction put(x, y) {\n  y.z.w(x);\n}\nput(...a);\nput(...b);\n", readsZ,
			[]pageCall{{"put", 3, 3}, {"", 6, 1}}, ", in `put`, called on line 6", ". Line 6 is `put(...b);`: look at what it gives `put(x, y)`"},
		"the second on its line": {"<script>\nfunction put(x, y) {\n  y.z.w(x);\n}\nput(1); input(1); put(3, 4);\n", readsZ,
			[]pageCall{{"put", 3, 3}, {"", 5, 19}}, ", in `put`, called on line 5 with `4` for `y`", "look at what it gives `put(x, y)`"},
		"it lacks what's asked of it": {"<script>\nfunction placeCyl(c, a, b) {\n  a.where(c); b.where(c);\n}\nplaceCyl(P.c, P.a, P.b);\nplaceCyl(P.c, P.a, { x: 1 });\n", "script error: Uncaught TypeError: b.where is not a function",
			[]pageCall{{"placeCyl", 3, 17}, {"", 6, 1}}, ", in `placeCyl`, called on line 6 with `{ x: 1 }` for `b`", ": look at what it gives `placeCyl(c, a, b)`"},
		"deeper in it": {"<script>\nfunction tint(k, m) {\n  c.copy(k.palette.base).lerp(k.palette.patch, m);\n}\ntint(BONES, 1);\ntint(KNIGHT, 1);\n", "script error: Uncaught TypeError: Cannot read properties of undefined (reading 'base')",
			[]pageCall{{"tint", 3, 20}, {"", 6, 1}}, ", in `tint`, called on line 6 with `KNIGHT` for `k`", ": look at what it gives `tint(k, m)`"},
		"it may be left out": {"<script>\nfunction tint(k, m = 1) {\n  m.x.y(k);\n}\ntint(BONES);\ntint(KNIGHT);\n", reads,
			[]pageCall{{"tint", 3, 5}, {"", 6, 1}}, ", in `tint`, called on line 6", ": look at what it gives `tint(k, m = 1)`"},
		"given, though it may be left out": {"<script>\nfunction tint(k, m = {}) {\n  m.x.y(k);\n}\ntint(BONES);\ntint(KNIGHT, 3);\n", reads,
			[]pageCall{{"tint", 3, 5}, {"", 6, 1}}, ", in `tint`, called on line 6 with `3` for `m`", ": look at what it gives `tint(k, m = {})`"},
		"by one without a name": {"<script>\nfunction tint(k, m) { m.x.y(k); }\nboats.forEach(function (b) {\n  tint(1, b);\n});\ntint(1, 2);\n", reads,
			[]pageCall{{"tint", 2, 25}, {"", 4, 3}}, ", in `tint`, called on line 4 with `b` for `m`", ": look at what it gives `tint(k, m)`"},
		"nothing it was given": {"<script>\nfunction tint(k, m) {\n  sea.x.y(k, m);\n}\ntint(BONES);\ntint(KNIGHT);\n", reads,
			[]pageCall{{"tint", 3, 7}, {"", 6, 1}}, ", in `tint`, called on line 6", ": look at what it gives `tint(k, m)`"},
		"called in one place": {"<script>\nfunction update(dt) {\n  boat.x += dt.x;\n}\nupdate(1);\n", reads,
			[]pageCall{{"update", 3, 3}, {"", 5, 1}}, "", "Line 3 is `boat.x += dt.x;`"},
		"nothing given in the line": {"<script>\nfunction part(geo) {\n  scene.add(lamp.x); // geo\n}\npart(1);\npart(2);\n", reads,
			[]pageCall{{"part", 3, 3}, {"", 6, 1}}, "", "Line 3 is `scene.add(lamp.x); // geo`"},
		"a name that isn't there": {"<script>\nfunction part(geo) {\n  goe.draw(geo);\n}\npart(1);\npart(2);\n", "script error: Uncaught ReferenceError: goe is not defined",
			[]pageCall{{"part", 3, 3}, {"", 6, 1}}, "", "Line 3 is `goe.draw(geo);`"},
		"a constant": {"<script>\nfunction part(geo) {\n  size = geo;\n}\npart(1);\npart(2);\n", "script error: Uncaught TypeError: Assignment to constant variable.",
			[]pageCall{{"part", 3, 3}, {"", 6, 1}}, "", "Line 3 is `size = geo;`"},
		"outside any function": {"<script>\nboat.x.y = 1;\n", reads, []pageCall{{"", 2, 1}}, "", "Line 2 is `boat.x.y = 1;`"},
		"too soon, by a call": {"<script>\nfunction tick() {\n  lamp.on = true;\n}\nfunction other() { const lamp = 1; }\ntick();\nlet n = 0, lamp = {};\n", "script error: Uncaught ReferenceError: Cannot access 'lamp' before initialization",
			[]pageCall{{"tick", 3, 3}, {"", 6, 1}}, ", in `tick`, called on line 6", ". Line 6 is `tick();`. `lamp` is made only after that, on line 7: `let n = 0, lamp = {};`"},
		"too soon, and nobody knows from where": {"<script>\n\n\n\n\n\nconst x = lamp.x;\nconst lamp = 1;\n", "script error: Uncaught ReferenceError: Cannot access 'lamp' before initialization",
			nil, "", ". `lamp` is made only after that, on line 8: `const lamp = 1;`"},
		"one without a name": {"<script>\nboats.forEach(function (b) {\n  b.sail.up();\n});\nrun(function (b) { b.x.y(); });\nif (b) c();\nif (d) e();\n", reads,
			[]pageCall{{"", 3, 3}, {"", 2, 7}}, "", "Line 3 is `b.sail.up();`"},
		"all on one line": {"<script>function p(g) { g.x.y(); } p(1); p(2);</script>\n", reads,
			[]pageCall{{"p", 1, 20}, {"", 1, 40}}, "", "p(1); p(2);</script>`"},
		"a short one that goes by nothing given": {"<script>\nfunction lamp(x) { scene.add(y.z); }\nlamp(1);\nlamp(2);\n", reads,
			[]pageCall{{"lamp", 2, 20}, {"", 4, 1}}, "", "Line 2 is `function lamp(x) { scene.add(y.z); }`"},
		"a method in a line": {"<script>\nconst kit = { draw(c) {\n  c.x.y();\n} };\nkit.draw(1);\n", reads,
			[]pageCall{{"draw", 3, 3}, {"", 5, 1}}, "", "Line 3 is `c.x.y();`"},
		"and one called twice": {"<script>\nconst kit = { size: 1, draw(c) {\n  c.x.y();\n} };\nkit.draw(1);\nkit.draw(2);\n", reads,
			[]pageCall{{"draw", 3, 3}, {"", 6, 1}}, ", in `draw`, called on line 6 with `2` for `c`", ". Line 6 is `kit.draw(2);`: look at what it gives `draw(c)`"},
		"itself, before that": {"<script>\nfunction branch(n) {\n  branch(1);\n  n.x.grow();\n}\nbranch(5);\n", reads,
			[]pageCall{{"branch", 4, 3}, {"branch", 3, 3}, {"", 6, 1}}, ", in `branch`, called on line 3 with `1` for `n`", ". Line 3 is `branch(1);`: look at what it gives `branch(n)`"},
		"too soon": {"<script>\nconst x = lamp.x;\nconst { lamp } = kit;\n", "script error: Uncaught ReferenceError: Cannot access 'lamp' before initialization",
			[]pageCall{{"", 2, 1}}, "", ". `lamp` is made only after that, on line 3: `const { lamp } = kit;`"},
		"of itself": {"<script>\nfunction sea(w) {\n  const across = across || w;\n}\nsea(1);\nsea(2);\n", "script error: Uncaught ReferenceError: Cannot access 'across' before initialization",
			[]pageCall{{"sea", 3, 3}, {"", 5, 1}}, "", ". `across` is only being made on that very line, so it can't be used there yet"},
		"twice": {"<script>\nlet a = 1, boat = 2;\nfunction other() {\n  const sail = 1;\n}\nconst sail = 3;\nconst boat = 4;\n", "script error: Uncaught SyntaxError: Identifier 'boat' has already been declared",
			nil, "", ". `boat` is there already, from line 2: `let a = 1, boat = 2;`"},
		"twice, after a longer one": {"<script>\nconst box = (n, m) => ({ n, m }), boat = f(1, 2);\nif (box) {\n  let sail;\n}\n// boat\nclass boat {}\n", "script error: Uncaught SyntaxError: Identifier 'boat' has already been declared",
			nil, "", ". `boat` is there already, from line 2: `const box = (n, m) => ({ n, m }), boat = f(1, 2);`"},
		"twice, and one elsewhere": {"<script>\nfunction sea() {\n  const boat = 1;\n}\nlet x = [0, boat, 1];\nlet y = { boat }; function z() { const boat = 1; }\nconst boat = 2;\n", "script error: Uncaught SyntaxError: Identifier 'boat' has already been declared",
			nil, "", "Line 7 is `const boat = 2;`"},
		"not what's near": {"<script>\npaint(boat);\ntry {\n  const a = 1;\n  b(a);\n\n  const boat = 2;\n} catch (e) {}\n", "script error: Uncaught SyntaxError: Identifier 'boat' has already been declared",
			nil, "", "Line 7 is `const boat = 2;`"},
		"not what an if goes by": {"<script>\nfunction sea(w) {\n  const u = 1;\n  if (\n    w\n  ) {\n    const w = 2, w = 3;\n  }\n}\n", "script error: Uncaught SyntaxError: Identifier 'w' has already been declared",
			nil, "", "Line 7 is `const w = 2, w = 3;`"},
		"an arrow given and made": {"<script>\nconst a = (n) => n;\nconst sea = async (w, across = 1) => {\n  const u = a(2);\n  for (const w of [1]) { a(w); }\n\n  let across = 2;\n};\n", "script error: Uncaught SyntaxError: Identifier 'across' has already been declared",
			nil, "", ". `across` is there already, from line 3: `const sea = async (w, across = 1) => {`"},
		"given and made": {"<script>\nfunction sea(\n  across, down) {\n  if (down) {\n    down = 1;\n  }\n  const across = 2;\n}\n", "script error: Uncaught SyntaxError: Identifier 'across' has already been declared",
			nil, "", ". `across` is there already, from line 3: `across, down) {`"},
	} {
		line := 0
		if c.calls != nil {
			line = c.calls[0].line
		} else {
			line = 7
		}
		p := at(c.problem, line)
		by := calledBy(p, c.calls, c.page)
		if by != c.by {
			t.Errorf("%s: %q, want %q", name, by, c.by)
		}
		if got := quoteLines([]string{p + by}, c.page)[0]; !strings.HasSuffix(got, c.ends) {
			t.Errorf("%s: %s\nshould end in %s", name, got, c.ends)
		}
	}
}

// What a page throws with every picture is worked out once, and only as many as anybody is told of are looked into.
func TestTheSameErrorIsLookedIntoOnce(t *testing.T) {
	const base = "http://127.0.0.1:1/p/"
	l := &pageLog{base: base, page: "<script>\nfunction part(geo, mat) {\n  geo.x.y();\n}\npart(1);\npart(2);\n", loaded: make(chan struct{}), requests: map[string]string{}, seenFail: map[string]bool{}}
	throws := func(what string, line int) {
		p := fmt.Sprintf(`{"exceptionDetails":{"text":"Uncaught","lineNumber":2,"columnNumber":6,"url":%q,"exception":{"description":%q}}}`, base,
			fmt.Sprintf("TypeError: %s\n    at part (%s:3:7)\n    at %s:%d:1", what, base, base, line))
		l.take(cdpMsg{Method: "Runtime.exceptionThrown", Params: json.RawMessage(p)})
	}
	for range 3 {
		throws("Cannot read properties of undefined (reading 'x')", 5)
		throws("Cannot read properties of undefined (reading 'x')", 6) // the same line, by another call
	}
	if len(l.exceptions) != 1 || !strings.HasSuffix(l.exceptions[0], "(the page, line 3, column 7), in `part`, called on line 5 with `1` for `geo`") {
		t.Errorf("%q", l.exceptions)
	}
	for i := range pageListMax + 1 {
		throws(fmt.Sprintf("ship %d is gone", i), 6)
	}
	if n := len(l.exceptions); n != pageListMax+2 || !strings.Contains(l.exceptions[pageListMax-1], "called on line 6") || strings.Contains(l.exceptions[pageListMax], "called on line") {
		t.Errorf("%d: %q", n, l.exceptions[min(n, pageListMax-1):])
	}
}

// The same with a real Chrome: a library's error that comes of the one call with the two the wrong way round, a page's
// own, and one that a file beside a page that runs shut off gives.
func TestThePlaySaysWhoCalledTheHelper(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "kit.js"), []byte("window.Mesh = class {\n  constructor(geo, mat) { this.n = geo.points.length; this.c = mat.colour; }\n};\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	page := func(last string) string {
		return `<!DOCTYPE html><html><body><canvas id="c"></canvas><p>A castle on a cliff</p><script src="kit.js"></script>
<script>
const box = (n) => ({ points: new Array(n) }), stone = { colour: "grey" };
function part(geo, mat, x) {
  const m = new Mesh(geo, mat);
  m.x = x;
  return m;
}
part(box(3), stone, 1);
` + last + `
</script></body></html>`
	}
	for name, c := range map[string]struct {
		page string
		held bool
		said string
	}{
		"a library's": {page("part(stone, box(4), 2);"), false, "called from the page, line 5, column 13), in `part`, called on line 10. Line 5 is `const m = new Mesh(geo, mat);`. Line 10 is `part(stone, box(4), 2);`: look at what it gives `part(geo, mat, x)`"},
		"held":        {page("part(stone, box(4), 2);"), true, "called from the page, line 5, column 13), in `part`, called on line 10. Line 5 is"},
		"its own": {strings.Replace(page("setTimeout(() => { for (const n of [1, 2]) part(null, stone, n); }, 50);\nsetTimeout(() => part(null, stone, 3), 90);"), "const m = new Mesh(geo, mat);", "const m = { n: geo.points.length };", 1), false,
			"(the page, line 5, column 22), in `part`, called on line 10. Line 5 is `const m = { n: geo.points.length };`. Line 10 is `setTimeout"},
		"too soon": {page("function tick() { lamp.on = 1; }\ntick();\nconst lamp = {};"), false, "in `tick`, called on line 11. Line 10 is `function tick() { lamp.on = 1; }`. Line 11 is `tick();`. `lamp` is made only after that, on line 12: `const lamp = {};`"},
		"twice":    {page("let stone = 1;"), false, "`stone` is there already, from line 3: `const box = "},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pc := playPage(context.Background(), c.page, dir, c.held)
			if got := strings.Join(pc.Problems, "\n"); !strings.Contains(got, c.said) || strings.Count(got, "script error") != 1 {
				t.Errorf("%s (%s)\nshould say %s", got, pc.Why, c.said)
			}
		})
	}
}
