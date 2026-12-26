package main

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// cratesPage is a little game whose code forgets one step, as the first real one did (Dec 23 2026): a caught crate is
// counted and never lands on the forks. Nothing throws. script is how its code is wrapped.
func cratesPage(open, end string) string {
	return "<!doctype html><html><head><meta charset=\"utf-8\"><title>Forks</title></head><body style=\"margin:0;background:#235\">\n<canvas id=\"c\" width=\"320\" height=\"200\"></canvas>\n" + open + `
let caught = 0, lives = 3, paused = false, x = 10;
const forks = [];
const ctx = document.getElementById("c").getContext("2d");
function landed(crate) {
  caught++;
}
function missed() { lives--; }
addEventListener("keydown", (e) => {
  if (e.key === "p") paused = !paused;
  if (e.key === "ArrowRight" && !paused) x += 5;
  if (e.code === "Space") ctx.fillRect(x, 20, 30, 30);
});
ctx.fillStyle = "#e92"; ctx.fillRect(20, 20, 120, 80);
` + manyFunctions(40) + end + "\n</body></html>"
}

// manyFunctions is code that does nothing but make a page one to test, each with a name of its own (a module takes no
// name twice).
func manyFunctions(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "function nothing%d() { return %d; }\n", i, i)
	}
	return b.String()
}

const cratesChecks = "```js\n" + `check("a caught crate lands on the forks", async (T) => {
  landed({});
  T.assert(forks.length === 1, "the forks hold " + forks.length);
});
check("a missed one costs a life", async (T) => {
  missed();
  await T.until(() => lives === 2, 50);
});
check("P stops it", async (T) => {
  T.key("p");
  const was = x;
  T.down("ArrowRight"); await T.wait(60); T.up("ArrowRight");
  T.assert(x === was, "it moved from " + was + " to " + x);
});
check("a count that isn't there", async (T) => {
  T.assert(tally === 1, "never said");
});
` + "```"

func inHTML(page string) string { return "Here's your game.\n\n```html\n" + page + "\n```" }

// What Remus wrote is run for real: each check on a page loaded afresh, with the names at the top of its script in reach
// also when they're in a module or in a function round it all.
func TestRemussChecksRunOnAPage(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	for name, page := range map[string]string{
		"an ordinary script": cratesPage("<script>", "</script>"),
		"a module":           cratesPage(`<script type="module">`, "</script>"),
		"wrapped up":         cratesPage("<script>\n// all of it\n(() => {\n\"use strict\";", "})();\n</script>"),
		"as it has loaded":   cratesPage("<script>\nwindow.addEventListener('load', function () {", "});\n</script>"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			list, why := pageChecks(context.Background(), checksIn("Here they are:\n\n"+cratesChecks, true), page, "", false)
			if why != "" || len(list) != 4 {
				t.Fatalf("%q, %s", why, mustJSON(list))
			}
			if c := list[0]; c.OK || c.Cant || c.Said != "the forks hold 0" || c.Was != "forks = none" || !strings.HasPrefix(c.Code, "async (T) => {\n  landed({});") {
				t.Errorf("one that comes out wrong: %s", mustJSON(c))
			}
			if !list[1].OK || !list[2].OK {
				t.Errorf("two that come out right, on a page of their own each: %s", mustJSON(list[1:3]))
			}
			if c := list[3]; c.OK || !c.Cant || !strings.HasPrefix(c.Said, "ReferenceError: tally") {
				t.Errorf("one that's wrong itself: %s", mustJSON(c))
			}
		})
	}
	t.Run("what else can come of one", func(t *testing.T) {
		t.Parallel()
		page := strings.Replace(cratesPage("<script>", "</script>"), "function missed() { lives--; }", "function missed() { lives--; setTimeout(() => { nobody.home(); }, 10); }", 1)
		code := `check("it breaks as it's used", async (T) => { missed(); await T.wait(80); });
check("something that never comes", async (T) => { await T.until(() => lives === 9, 100); });
check("keys by any name", async (T) => { T.key(" "); T.key("Space"); T.key("P"); T.assert(paused === false || paused === true); T.key("ArrowRight"); });`
		list, why := pageChecks(context.Background(), code, page, "", false)
		if why != "" || len(list) != 3 || !strings.HasPrefix(list[0].Said, "the page itself threw Uncaught ReferenceError: nobody is not defined (the page, line ") || list[0].Cant ||
			list[1].Said != "waited 4000 ms in vain for lives === 9" || !list[2].OK {
			t.Errorf("%q, %s", why, mustJSON(list))
		}
		late := `check("too long", async (T) => { await T.wait(60000); });
check("too long a wait", async (T) => { await T.wait(7000); await T.until(() => lives === 9); });`
		if list, why = pageChecks(context.Background(), late, page, "", false); why != "" || len(list) != 2 || !list[0].Cant || list[0].Said != "it wasn't done after 10 seconds" || !list[1].Cant || list[1].Said != list[0].Said {
			t.Errorf("checks that take too long: %q, %s", why, mustJSON(list))
		}
		// A game that starts again by loading its page again: that isn't let here, so there's nothing to say of it.
		page = strings.Replace(page, "function missed() {", "function again() { location.reload(); }\nfunction missed() {", 1)
		twice := `check("it starts again", async (T) => { landed({}); again(); await T.wait(300); T.assert(caught === 0, "still " + caught); });
check("and can", async (T) => { again(); await T.wait(300); T.assert(typeof again === "function"); });`
		if list, why = pageChecks(context.Background(), twice, page, "", false); why != "" || len(list) != 2 || !list[0].Cant || list[0].Said != "the page loads itself again there" || !list[1].OK || list[1].Cant {
			t.Errorf("a page that loads itself again: %q, %s", why, mustJSON(list))
		}
		if _, why = pageChecks(context.Background(), `check("x", async (T) => { T.assert(; });`, page, "", false); !strings.HasPrefix(why, "his checks don't run: ") {
			t.Errorf("checks that don't run: %q", why)
		}
	})
}

// A script's own functions and variables are beside his checks, which run in its sandbox.
func TestRemussChecksRunBesideAScript(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := appWithPython(t, o)
	script := `import json, sys
UNITS = {"m": 1, "cm": 0.01}
def length(text):
    number, unit = text.split()
    if unit not in UNITS:
        raise ValueError("no such unit: " + unit)
    return float(number) * UNITS[unit]
print("3 m is", length("3 m"), "é😀")
if __name__ == "__main__":
    print("done", len(sys.argv))
    sys.exit(0)`
	checks := "```python\n" + `def check_metres():
    "3 m is 3"
    assert length("3 m") == 3

def check_km():
    "5 km is 5000"
    got = length("5 km")
    assert got == 5000, f"it gave {got}"

def check_inches():
    assert length("20 cm") == 20

def check_nonsense():
    "nonsense is refused: 'é😀'"
    raises(ValueError, length, "3 apples")
    raises(ValueError, length, "3 m")

def check_printed():
    assert "3 m is 3.0 é😀" in printed and "done 1" in printed

def check_itself():
    assert lenght("3 m") == 3

def check_slow():
    while True: pass

def helper(): raise SystemExit
` + "```"
	list, why := a.scriptChecks(context.Background(), checksIn(checks, false), script)
	want := []twinCheck{
		{Name: "3 m is 3", OK: true},
		{Name: "5 km is 5000", Said: "ValueError: no such unit: km (line 6 of the code)"},
		{Name: "check inches", Said: "it isn't so that length(\"20 cm\") == 20"},
		{Name: "nonsense is refused: 'é😀'", Said: "it raised nothing and gave 3.0"},
		{Name: "check printed", OK: true},
		{Name: "check itself", Said: "NameError: name 'lenght' is not defined", Cant: true},
		{Name: "check slow", Said: "TimeoutError: it wasn't done after 2 seconds", Cant: true},
	}
	if why != "" || len(list) != len(want) {
		t.Fatalf("%q, %s", why, mustJSON(list))
	}
	if a, b := list[1].Was, list[2].Was; a != "text = '5 km'; number = '5'; unit = 'km'" || b != "" {
		t.Errorf("what the names held: %q, %q", a, b)
	}
	for i, w := range want {
		got := list[i]
		code := got.Code
		got.Code, got.Was = "", ""
		if strings.HasPrefix(got.Said, "NameError") {
			got.Said, _, _ = strings.Cut(got.Said, ".")
		}
		if !reflect.DeepEqual(got, w) || !strings.HasPrefix(code, "def check_") || strings.Contains(code[5:], "\ndef ") {
			t.Errorf("%s\nwanted %s\nits code: %s", mustJSON(got), mustJSON(w), code)
		}
	}
	if _, why = a.scriptChecks(context.Background(), "def check_a():\n  assert (", script); !strings.HasPrefix(why, "his checks don't run: SyntaxError: ") {
		t.Errorf("checks that don't run: %q", why)
	}
	if _, why = a.scriptChecks(context.Background(), "def check_a(): pass", "raise ValueError('no')"); why != "his checks don't run: the code itself stopped on ValueError" {
		t.Errorf("a script that stops: %q", why)
	}
}

// What his checks have to work with: keys by any name, with others held, that reach a page as a person's would; a field
// typed into; one thing dragged onto another, in both the ways pages have; and storage that works. What he forgot to
// wait for is waited for.
func TestTheKitOfRemussChecks(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	page := `<!doctype html><html><head><title>Kit</title></head><body>
<form id="f"><input id="q"><select id="s"><option>one</option><option>two</option></select><button id="go">Add</button></form><ul id="list"></ul>
<div style="display:flex;gap:40px"><div id="a" class="col" style="width:120px;height:120px"><p id="card" draggable="true">card</p></div><div id="b" class="col" style="width:120px;height:120px"></div></div>
<div id="box" style="position:absolute;left:10px;top:400px;width:40px;height:40px;background:#e92"></div><div id="spot" style="position:absolute;left:300px;top:420px;width:80px;height:80px;background:#29e"></div>
<script>
const $ = (q) => document.querySelector(q), keys = [];
let chosen = "", moving = null, frames = 0;
addEventListener("keydown", (e) => { keys.push([e.altKey ? "alt" : "", e.ctrlKey ? "ctrl" : "", e.shiftKey ? "shift" : "", e.key, e.code, e.keyCode].join("|")); });
$("#f").onsubmit = (e) => { e.preventDefault(); const text = $("#q").value; setTimeout(() => { $("#list").innerHTML += "<li>" + text + "</li>"; localStorage.setItem("list", $("#list").innerHTML); localStorage.last = text; }, 200); };
$("#s").onchange = (e) => { chosen = e.target.value; };
$("#card").ondragstart = (e) => { e.dataTransfer.setData("text/plain", "card"); };
for (const c of document.querySelectorAll(".col")) { c.ondragover = (e) => e.preventDefault(); c.ondrop = (e) => c.append(document.getElementById(e.dataTransfer.getData("text/plain"))); }
$("#box").onpointerdown = (e) => { e.target.setPointerCapture(e.pointerId); moving = e.clientX - e.target.offsetLeft; };
$("#box").onpointermove = (e) => { if (moving !== null) { $("#box").style.left = e.clientX - moving + "px"; $("#box").style.top = e.clientY - 20 + "px"; } };
$("#box").onpointerup = () => { moving = null; };
</script></body></html>`
	code := `check("keys", async (T) => {
  T.key("a"); T.key("KeyB"); T.key(" "); T.key("esc"); T.key("Alt+ArrowDown"); T.key("Ctrl+Shift+z"); T.key("/"); T.key("7"); T.key("Enter"); T.key("Shift"); T.key("+");
  const want = ["|||a|KeyA|65", "|||b|KeyB|66", "||| |Space|32", "|||Escape|Escape|27", "alt|||ArrowDown|ArrowDown|40", "|ctrl|shift|Z|KeyZ|90", "|||/|Slash|47", "|||7|Digit7|55", "|||Enter|Enter|13", "|||Shift|ShiftLeft|16", "|||+|Equal|43"];
  T.assert(JSON.stringify(keys) === JSON.stringify(want), keys.join("  "));
});
check("typing, and Enter sends the form", async (T) => {
  T.type("#q", "milk"); T.key("Enter");
  T.assert($("#list").children.length === 1, "the list has " + $("#list").children.length);
  T.assert(localStorage.getItem("list") === "<li>milk</li>" && localStorage.last === "milk" && localStorage.length === 2 && "last" in localStorage, "kept: " + localStorage.getItem("list"));
});
check("a button and a choice", async (T) => {
  T.assert(localStorage.length === 0 && localStorage.getItem("list") === null, "it's the next check's own page");
  T.type("#s", "two"); T.type("#q", "eggs"); T.click("#go");
  T.assert(chosen === "two" && $("#list").textContent === "eggs", chosen + " " + $("#list").textContent);
});
check("a card dragged over", async (T) => { T.drag("#card", "#b"); T.assert($("#b").contains($("#card")), "it's in " + $("#card").parentElement.id); });
check("a box moved", async (T) => { await T.drag("#box", "#spot"); T.assert(Math.abs($("#box").offsetLeft - 320) < 3 && moving === null, "it's at " + $("#box").offsetLeft); });
check("a call where nothing can be waited for", async (T) => { ["x", "y"].forEach((k) => { T.key(k); }); await T.until(() => keys.length === 2); T.assert(keys.length === 2); });
check("nothing there", async (T) => { await T.click("#nowhere"); });
check("said in its own words", async (T) => { T.assert(keys.length > 3 || innerWidth < 9); });`
	list, why := pageChecks(context.Background(), code, page, "", false)
	if why != "" || len(list) != 8 {
		t.Fatalf("%q, %s", why, mustJSON(list))
	}
	for i, c := range list[:6] {
		if !c.OK {
			t.Errorf("%d, %s: %q", i, c.Name, c.Said)
		}
	}
	if c := list[6]; !c.Cant || c.Said != "Error: nothing on the page matches #nowhere" {
		t.Errorf("a wrong selector: %s", mustJSON(c))
	}
	if c := list[7]; c.Was != "keys = none" || c.OK || c.Cant || c.Code != "async (T) => { T.assert(keys.length > 3 || innerWidth < 9); }" {
		t.Errorf("one that comes out wrong, with what's the page's own, and its code as he wrote it: %s", mustJSON(c))
	}
}

// What he changes in a check fits it as he was shown it, whole and in its fence too; what's for the work goes there.
func TestRomulussChangesReachACheck(t *testing.T) {
	checks := "check(\"a jump\", async (T) => {\n  await T.key(\"Space\");\n  T.assert(up, \"down\");\n});\ncheck(\"b\", async (T) => { T.assert(up); });"
	edit := func(was, is string) string { return "<<<<<<< FIND\n" + was + "\n=======\n" + is + "\n>>>>>>> END\n" }
	work := "```html\n<script>\nlet up = false;\nlet lives = 3;\n</script>\n```"
	for _, c := range []struct{ name, answer, want string }{
		{"a line", edit(`  await T.key("Space");`, `  await T.key("ArrowUp");`), strings.Replace(checks, "Space", "ArrowUp", 1)},
		{"the whole of it, in a fence", edit("```js\nasync (T) => {\n  await T.key(\"Space\");\n  T.assert(up, \"down\");\n}\n```", "```js\nasync (T) => {\n  await T.key(\"Space\"); await T.key(\"Space\");\n  T.assert(up, \"down\");\n}\n```"),
			strings.Replace(checks, `await T.key("Space");`, `await T.key("Space"); await T.key("Space");`, 1)},
		{"both", edit("let up = false;", "let up = true;") + edit(`  T.assert(up, "down");`, `  T.assert(up, "still down");`), strings.Replace(checks, `"down"`, `"still down"`, 1)},
		{"the work alone", edit("let up = false;", "let up = true;"), checks},
		{"written anew", "Here:\n```js\ncheck(\"b\", async (T) => { T.assert(!up); });\n```", checks + "\n\ncheck(\"b\", async (T) => { T.assert(!up); });"},
		{"nothing", "The page is right.", checks},
		{"what one does alone, by its number", "Check 2: it's up at once.\n```js\nasync (T) => { T.assert(!up, \"it's up\"); }\n```\nCheck 1 needs a moment:\n```js\nasync (T) => {\n  await T.until(() => up);\n}\n```",
			"check(\"a jump\", async (T) => {\n  await T.until(() => up);\n});\ncheck(\"b\", async (T) => { T.assert(!up, \"it's up\"); });"},
		{"in their order, beside an edit of the work", edit("let up = false;", "let up = true;") + "```js\nasync (T) => {\n  T.assert(up);\n}\n```", strings.Replace(checks, "  await T.key(\"Space\");\n  T.assert(up, \"down\");", "  T.assert(up);", 1)},
		{"one quoted as it is", "It does this:\n```js\ncheck(\"b\", async (T) => { T.assert(up); });\n```\nand that's right.", checks},
	} {
		wrong := []twinCheck{{Name: "a jump", Code: "async (T) => {\n  await T.key(\"Space\");\n  T.assert(up, \"down\");\n}"}, {Name: "b", Code: "async (T) => { T.assert(up); }"}}
		if got, did := checksMended(checks, work, c.answer, true, wrong); got != c.want || did != (c.want != checks) {
			t.Errorf("%s: %v\n%s", c.name, did, got)
		}
	}
	// One of two that begin alike, whole as he was shown it (from a real run). And a line that the work has too is the work's.
	one := "async (T) => {\n  await T.key(\"Space\");\n  game.lives = 3;\n  await T.wait(100);\n  T.assert(game.on,\n    \"over\");\n}"
	checks = "check(\"low\", " + one + ");\n\ncheck(\"high\", " + strings.Replace(one, "100", "200", 1) + ");"
	const wait, more = "  await T.wait(100);", "  await T.wait(100);\n  await T.key(\"Space\");"
	if got, did := checksMended(checks, work, edit(one, strings.Replace(one, wait, more, 1)), true, nil); !did || got != strings.Replace(checks, wait, more, 1) {
		t.Errorf("one of two alike: %v\n%s", did, got)
	}
	work = "```html\n<script>\nfunction again() {\n  game.lives = 3;\n}\n</script>\n```"
	if got, did := checksMended("check(\"low\", "+one+");", work, edit("  game.lives = 3;", "  game.lives = 5;"), true, nil); did {
		t.Errorf("a line the work has too:\n%s", got)
	}
}

func TestWhatHeSaysOfItIsKeptShort(t *testing.T) {
	long := strings.Repeat("Following the first check through the code, step by step. ", 8)
	for said, want := range map[string]string{
		"**The bug:** nothing is stacked.":   "The bug: nothing is stacked.",
		"Two things.\n\nBoth are right now.": "Two things. Both are right now.",
		long + "\n\n---\n\n**Check 1** was wrong.\n\nOne fix in the page (a caught crate is stacked) and one in the check:\n\n---\n\n": "One fix in the page (a caught crate is stacked) and one in the check:",
		long: shortLine(strings.TrimSpace(long), 300), "": "",
	} {
		if got := saidShort(said); got != want {
			t.Errorf("%q\n%q, wanted\n%q", said, got, want)
		}
	}
}

func TestWhichAnswersHoldChecks(t *testing.T) {
	for _, c := range []struct {
		said string
		page bool
		want string
	}{
		{"Sure:\n```js\ncheck(\"a\", async (T) => {});\n```\nDone.", true, "check(\"a\", async (T) => {});"},
		{"check('a', async (T) => {});", true, "check('a', async (T) => {});"},
		{"```js\nconst a = 1;\n```", true, ""},
		{"I'd check(this) and that.", true, ""},
		{"```python\ndef check_a():\n    assert True\n```", false, "def check_a():\n    assert True"},
		{"```python\ndef test_a():\n    assert True\n```", false, ""},
		{"```python\ndef check_a(x):\n    assert x\n```", false, ""},
		{"", false, ""},
	} {
		if got := checksIn(c.said, c.page); got != c.want {
			t.Errorf("%q: %q", c.said, got)
		}
	}
}

// allWork is Remus, looking again at what came out wrong: it's the work, each time.
var allWork = toolsSay("landed() only counts, so nothing is ever put on the forks.\n\nVERDICT 1: PAGE `  caught++;` the crate is gone once it's caught\n\nThe same here.\n\nVERDICT 2: PAGE\nVERDICT 3: PAGE")

// forksGame is what the tests below have made: the game, the request, and the game with the step it lacks.
func forksGame(t *testing.T) (page, fixed string, ask chatReq, o *toolsOllama, send func(chatReq) (*Session, SessionMessage)) {
	t.Helper()
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	page = cratesPage("<script>", "</script>")
	fixed = strings.Replace(page, "  caught++;", "  caught++;\n  forks.push(crate);", 1)
	o = newToolsOllama(t)
	_, send = toolsApp(t, o)
	return page, fixed, chatReq{Message: "make a game that catches crates on its forks", Model: "eyes:12b", Here: true, Twins: true}, o, send
}

// The whole of it, on the first real game's fault: Remus writes checks, one comes out wrong, Romulus puts it right, the
// checks run again without any model being asked, and nobody needs to read it.
func TestRemusTriesAPageOut(t *testing.T) {
	page, fixed, ask, o, send := forksGame(t)
	o.promises = "Here they are:\n\n- a crate that's caught lands on the forks, and stays there\n2. one that's missed costs a life\n* P stops it\n- ok\nThat's all."
	o.next(toolsSay(inHTML(page)), toolsSay(cratesChecks), allWork, editing("They land on the forks now.", "  caught++;", "  caught++;\n  forks.push(crate);"), toolsSay("never asked"))
	_, m := send(ask)
	// Before he sees the page he writes down what must be so, from the person's words alone; the checks are asked for by that.
	if len(o.promised) != 1 || strings.Contains(o.promised[0], "caught++") || !strings.Contains(o.promised[0], "They had asked for it in these words:\n\n\"\"\"\nmake a game that catches crates on its forks\n\"\"\"\n\nBefore you see it") {
		t.Errorf("asked what must be so: %q", o.promised)
	}
	reqs, _, left := o.got()
	if q := lastOf(reqs[1]); !strings.Contains(q, "Before you saw it, you wrote down what must be so:\n\n- a crate that's caught lands on the forks, and stays there\n- one that's missed costs a life\n- P stops it\n\nWrite one check for each of these lines") || !strings.Contains(q, "one check for each line at the end of this, 8 at most, each like these two:") {
		t.Errorf("the checks aren't asked for by it:\n%s", q)
	}
	w := m.Twins
	if left != 1 || len(reqs) != 4 || m.Content != inHTML(fixed) || w == nil || w.Over != "clean" || w.Wrong != 0 || w.Back || w.First != inHTML(page) || len(w.Turns) != 3 || m.PageCheck == nil || !m.PageCheck.OK {
		t.Fatalf("%d requests, %d left: %s", len(reqs), left, mustJSON(w))
	}
	if a, b := w.Turns[1], w.Turns[2]; w.Turns[0].By != "run" || a.By != "tries" || len(a.Right) != 2 || a.Out != 1 || len(a.Finds) != 1 || a.Finds[0].Wrong != "a caught crate lands on the forks: the forks hold 0" ||
		a.Fixed != "They land on the forks now." || b.By != "tries" || len(b.Right) != 3 || len(b.Finds) != 0 {
		t.Errorf("the turns: %s", mustJSON(w.Turns))
	}
	if q := lastOf(reqs[1]); reqs[1]["think"] != false || reqs[1]["format"] != nil || !strings.HasPrefix(q, "Someone asked for the page below in these words:\n\n\"\"\"\nmake a game that catches crates on its forks\n\"\"\"") || !strings.Contains(q, "function landed(crate)") || !strings.Contains(q, "check(\"P stops everything") {
		t.Errorf("how he's asked for checks (thinking %v):\n%s", reqs[1]["think"], q)
	}
	q := lastOf(reqs[3])
	for _, say := range []string{"Remus, who didn't write it, tried your page out with checks", "2 of 3 came out right. This one didn't:\n\n1. a caught crate lands on the forks\nIt came out wrong: the forks hold 0.\nJust then: forks = none\nWhat he saw when he followed it through your page: `  caught++;` the crate is gone once it's caught.\n```js\nasync (T) => {\n  landed({});",
		"He has left out the checks that were wrong themselves. About the cause he can be mistaken", "follow each one through your code first", "never bend the page to it: put the check right instead", "copied from the check or the page, with their indentation"} {
		if !strings.Contains(q, say) {
			t.Errorf("Romulus isn't told %q:\n%s", say, q)
		}
	}
	if strings.Contains(q, "before your last change") {
		t.Errorf("he's told of a change he didn't make:\n%s", q)
	}
}

// A check can be wrong: Romulus says so, the work stays as it is, and that's the end of that check.
func TestRomulusMaySayACheckIsWrong(t *testing.T) {
	page, _, ask, o, send := forksGame(t)
	for says, want := range map[string]string{"NOTHING": ".", "The page is right: the forks only hold what lands on them.": ": The page is right: the forks only hold what lands on them."} {
		o.next(toolsSay(inHTML(page)), toolsSay(cratesChecks), allWork, toolsSay(says), toolsSay("never asked"))
		_, m := send(ask)
		_, _, left := o.got()
		if w := m.Twins; left != 1 || m.Content != inHTML(page) || w.Over != "kept" || w.Wrong != 0 || w.Turns[1].Not != "Romulus says that check is wrong, and the work is right"+want {
			t.Errorf("%d left: %s", left, mustJSON(w))
		}
	}
}

// Or he puts it right, and then it runs as he left it. Where he was right about it that's all; where he wasn't, it comes
// out wrong again, and he's sent to the page.
func TestRomulusMayPutACheckRight(t *testing.T) {
	page, fixed, ask, o, send := forksGame(t)
	check := `  T.assert(forks.length === 1, "the forks hold " + forks.length);`
	o.next(toolsSay(inHTML(page)), toolsSay(cratesChecks), allWork, editing("A caught crate only counts.", check, `  T.assert(caught === 1, "caught " + caught);`), toolsSay("never asked"))
	_, m := send(ask)
	_, _, left := o.got()
	if w := m.Twins; left != 1 || m.Content != inHTML(page) || w.Over != "clean" || w.Wrong != 0 || w.Back || w.First != "" || len(w.Turns) != 3 || w.Turns[1].Fixed != "A caught crate only counts." || len(w.Turns[2].Right) != 3 {
		t.Errorf("he was right about it: %d left, %s", left, mustJSON(w))
	}
	anew := "It takes a moment to land.\n\n```js\ncheck(\"a caught crate lands on the forks\", async (T) => {\n  landed({});\n  await T.until(() => forks.length === 1);\n});\n```"
	o.next(toolsSay(inHTML(page)), toolsSay(cratesChecks), allWork, toolsSay(anew), allWork, editing("They land there now.", "  caught++;", "  caught++;\n  forks.push(crate);"), toolsSay("never asked"))
	_, m = send(ask)
	reqs, _, left := o.got()
	w := m.Twins
	if left != 1 || m.Content != inHTML(fixed) || w.Over != "clean" || w.Wrong != 0 || len(w.Turns) != 4 || w.Turns[1].Fixed != "It takes a moment to land." || w.Turns[2].Finds[0].Wrong != "a caught crate lands on the forks: waited 4000 ms in vain for forks.length === 1" || len(w.Turns[3].Right) != 3 {
		t.Fatalf("he was wrong about it: %d left, %s", left, mustJSON(w))
	}
	if q := lastOf(reqs[5]); !strings.HasPrefix(q, "You took a check for wrong and changed it. It ran as you left it,") || strings.Contains(q, "before your last change") || strings.Contains(q, "taken out again") {
		t.Errorf("what he's told then:\n%s", q)
	}
}

// He changes the page and, now or later, a check: only what made no difference goes out again.
func TestAChangeBesideACheck(t *testing.T) {
	page, fixed, ask, o, send := forksGame(t)
	const anew = "It takes a moment to land.\n\n```js\ncheck(\"a caught crate lands on the forks\", async (T) => {\n  landed({});\n  await T.until(() => forks.length === 1);\n});\n```"
	// A change that did help stays when he then changes a check in vain.
	two := strings.Replace(cratesChecks, "lives === 2", "lives === 1", 1)
	o.next(toolsSay(inHTML(page)), toolsSay(two), allWork, editing("They land there now.", "  caught++;", "  caught++;\n  forks.push(crate);"), editing("None then.", "() => lives === 1", "() => lives === 0"), allWork, toolsSay("NOTHING"), toolsSay("never asked"))
	_, m := send(ask)
	reqs, _, left := o.got()
	w := m.Twins
	if left != 1 || m.Content != inHTML(fixed) || w.Over != "kept" || len(w.Turns) != 4 || w.Turns[1].Undone || w.Turns[2].Undone || strings.Contains(lastOf(reqs[6]), "taken out again") {
		t.Fatalf("a check changed in vain after a change that helped: %d left, %s", left, mustJSON(w))
	}
	// He had changed the page too, and that didn't help either: it's out again and stays out, and he's shown the check as
	// he left it.
	both := editing("Both.", "  caught++;", "  caught += 1;").lines[0]["message"].(map[string]any)["content"].(string)
	o.next(toolsSay(inHTML(page)), toolsSay(cratesChecks), allWork, toolsSay(both+"\n\n"+anew), allWork, toolsReply{status: 500, err: "model runner has unexpectedly stopped"})
	_, m = send(ask)
	reqs, _, left = o.got()
	if w = m.Twins; left != 0 || m.Content != inHTML(page) || w.Over != "kept" || w.Wrong != 1 || w.Back || w.First != "" || len(w.Turns) != 3 || !w.Turns[1].Undone {
		t.Fatalf("a check and the page: %d left, %s", left, mustJSON(w))
	}
	if q := lastOf(reqs[5]); !strings.HasPrefix(q, twinCheckAgain+" What you changed in the work made no difference either, and has been taken out again.\n\nRemus") || !strings.Contains(q, "await T.until(() => forks.length === 1);") {
		t.Errorf("what he's told after both:\n%s", q)
	}
}

// His change breaks what came out right: he's told so, and the version with the fewest wrong stays when nothing better
// comes of it.
func TestAChangeThatMakesItWorseIsTakenBack(t *testing.T) {
	page, _, ask, o, send := forksGame(t)
	o.next(toolsSay(inHTML(page)), toolsSay(cratesChecks), allWork, editing("There.", "function missed() { lives--; }", "function missed() { }"), toolsReply{status: 500, err: "model runner has unexpectedly stopped"})
	_, m := send(ask)
	reqs, _, left := o.got()
	w := m.Twins
	if left != 0 || m.Content != inHTML(page) || !w.Back || w.Wrong != 1 || w.Over != "kept" || w.First != "" || len(w.Turns) != 3 || !strings.HasPrefix(w.Turns[2].Not, "Romulus couldn't: ") {
		t.Fatalf("%d left: %s", left, mustJSON(w))
	}
	// One thing mended and another broken: no better, so that goes back too.
	o.next(toolsSay(inHTML(page)), toolsSay(cratesChecks), allWork, editing("Both.", "  caught++;\n}\nfunction missed() { lives--; }", "  caught++;\n  forks.push(crate);\n}\nfunction missed() { }"), toolsReply{status: 500, err: "model runner has unexpectedly stopped"})
	_, m = send(ask)
	if w := m.Twins; m.Content != inHTML(page) || !w.Back || w.Wrong != 1 || len(w.Turns) != 3 || len(w.Turns[2].Finds) != 1 || !strings.HasPrefix(w.Turns[2].Finds[0].Wrong, "a missed one costs a life: ") {
		t.Errorf("one mended, one broken: %s", mustJSON(w))
	}
	if q := lastOf(reqs[4]); strings.Count(q, "It had come out right before your last change.") != 1 || !strings.Contains(q, "1 of 3 came out right. These didn't:") || !strings.Contains(q, "2. a missed one costs a life\nIt came out wrong: waited 4000 ms in vain for lives === 2. It had come out right") {
		t.Errorf("he isn't told what his change broke:\n%s", q)
	}
}

// The same check comes out wrong however often he's at it: once more, with thinking, told that it didn't help and what
// it was, and that's it. What didn't help is taken out again each time.
func TestACheckThatStaysWrongIsLeft(t *testing.T) {
	page, _, ask, o, send := forksGame(t)
	o.next(toolsSay(inHTML(page)), toolsSay(cratesChecks), allWork, editing("Hm.", "  caught++;", "  forks.push(crate, crate);"), editing("Hm.", "  caught++;", "  caught = caught + 1;"), toolsSay("never asked"))
	_, m := send(ask)
	reqs, _, left := o.got()
	w := m.Twins
	if left != 1 || m.Content != inHTML(page) || w.Back || w.Wrong != 1 || w.Over != "turns" || w.First != "" || len(w.Turns) != 4 || !w.Turns[1].Undone || !w.Turns[2].Undone || w.Turns[3].Undone || m.PageCheck == nil || !m.PageCheck.OK {
		t.Fatalf("%d left: %s", left, mustJSON(w))
	}
	const told = twinAgain + " It has been taken out again, so the work is as it was before. This is what you had changed; give it again only if it's needed as well:\n\n<<<<<<< FIND\n  caught++;\n=======\n  forks.push(crate, crate);\n>>>>>>> END\n\nRemus, who"
	if q := lastOf(reqs[4]); w.Turns[2].Finds[0].Wrong != "a caught crate lands on the forks: the forks hold 2" || !strings.Contains(q, "It came out wrong: the forks hold 0.\nJust then: forks = none\n") {
		t.Errorf("he isn't told of the work as it is again: %s\n%s", w.Turns[2].Finds[0].Wrong, q)
	}
	if reqs[3]["think"] != false || reqs[4]["think"] != nil || strings.HasPrefix(lastOf(reqs[3]), "Your last") || !strings.HasPrefix(lastOf(reqs[4]), told) {
		t.Errorf("the second time (thinking %v, then %v):\n%s", reqs[3]["think"], reqs[4]["think"], lastOf(reqs[4])[:200])
	}
}

// Checks that don't run are asked for once more. With only one or two that say anything Remus reads it as well.
func TestFewChecksAndHeReadsItToo(t *testing.T) {
	page, _, ask, o, send := forksGame(t)
	one := "```js\ncheck(\"a missed one costs a life\", async (T) => { missed(); T.assert(lives === 2); });\n```"
	o.next(toolsSay(inHTML(page)), toolsSay("```js\ncheck(\"x\", async (T) => { T.assert(; });\n```"), toolsSay(one), toolsSay("[]"))
	_, m := send(ask)
	reqs, _, left := o.got()
	w := m.Twins
	if left != 0 || len(reqs) != 4 || w.Over != "clean" || len(w.Turns) != 3 || len(w.Turns[1].Right) != 1 || w.Turns[2].By != "remus" || w.Wrong != 0 {
		t.Fatalf("%d requests, %d left: %s", len(reqs), left, mustJSON(w))
	}
	if q := lastOf(reqs[2]); !strings.Contains(q, "and they can't be run. His checks don't run: ") || !strings.Contains(q, "T.assert(; });") {
		t.Errorf("how he's asked again:\n%s", q)
	}
	// None of them could be made: that says nothing of the page, and isn't shown as a try.
	o.next(toolsSay(inHTML(page)), toolsSay("```js\ncheck(\"a\", async (T) => { T.assert(tally === 1); });\ncheck(\"b\", async (T) => { await T.click(\"#nowhere\"); });\n```"), toolsSay("[]"))
	_, m = send(ask)
	if reqs, _, left := o.got(); left != 0 || len(reqs) != 3 || m.Twins.Over != "clean" || len(m.Twins.Turns) != 2 || m.Twins.Turns[1].By != "remus" || m.Twins.Wrong != 0 {
		t.Errorf("none could be made: %d requests, %d left, %s", len(reqs), left, mustJSON(m.Twins))
	}
}

// A script is tried out in the same way, and a check that came out right and doesn't any more is named.
func TestRemusTriesAScriptOut(t *testing.T) {
	o := newToolsOllama(t)
	_, send := appWithPython(t, o)
	script := `UNITS = {"m": 1, "cm": 0.01}

def length(text):
    number, unit = text.split()
    if unit not in UNITS:
        raise ValueError("no such unit: " + unit)
    return float(number) * UNITS[unit]

def nothing():
    return 0

def much():
    return 1

def many():
    return [nothing(), much()]

for text in ("3 m", "20 cm"):
    print(text, "is", length(text))

print("done", many())`
	checks := "```python\n" + `def check_km():
    "5 km is 5000"
    assert length("5 km") == 5000

def check_m():
    "3 m is 3"
    assert length("3 m") == 3

def check_nonsense():
    raises(ValueError, length, "3 apples")
` + "```"
	o.next(toolsSay(inPython(script)), toolsSay(checks), toolsSay(""), editing("It knows km.", `UNITS = {"m": 1, "cm": 0.01}`, `UNITS = {"m": 1, "cm": 0.01, "km": 1000}`), toolsSay("never asked"))
	_, m := send(chatReq{Message: "Write a Python function that reads lengths like 5 km", Model: "eyes:12b", Here: true, Twins: true})
	reqs, _, left := o.got()
	w := m.Twins
	if left != 1 || len(reqs) != 4 || w == nil || w.Over != "clean" || len(w.Turns) != 3 || w.Turns[1].Finds[0].Wrong != "5 km is 5000: ValueError: no such unit: km (line 6 of the code)" || len(w.Turns[2].Right) != 3 {
		t.Fatalf("%d requests, %d left: %s", len(reqs), left, mustJSON(w))
	}
	if q := lastOf(reqs[1]); !strings.Contains(q, "def check_examples():") || !strings.Contains(q, "The file `the code`:\n```\nUNITS = {") {
		t.Errorf("how he's asked for checks:\n%s", q)
	}
	// He looks it over and writes no check: he's asked for them once more.
	o.next(toolsSay(inPython(script)), toolsSay("Looking at the code, length splits at the space."), toolsSay(strings.Replace(checks, "5000", "3000", 1)), allWork, toolsSay("NOTHING"), toolsSay("never asked"))
	_, m = send(chatReq{Message: "Write a Python function that reads lengths like 5 km", Model: "eyes:12b", Here: true, Twins: true})
	asked, _, left := o.got()
	if left != 1 || len(asked) != 5 || !strings.HasPrefix(lastOf(asked[2]), lastOf(asked[1])+twinNoChecks) || !strings.HasSuffix(lastOf(asked[2]), "\n```\nLooking at the code, length splits at the space.\n```") || m.Twins.Over != "kept" {
		t.Errorf("no check in it: %d requests, %d left, %s", len(asked), left, mustJSON(m.Twins))
	}
	// What he changes doesn't fit: he goes at it once more, and may think now.
	o.next(toolsSay(inPython(script)), toolsSay(checks), allWork, editing("It knows km.", `UNITS = dict(metres=1)`, `UNITS = dict(metres=1, km=1000)`), editing("Now it does.", `UNITS = {"m": 1, "cm": 0.01}`, `UNITS = {"m": 1, "cm": 0.01, "km": 1000}`), toolsSay("never asked"))
	_, m = send(chatReq{Message: "Write a Python function that reads lengths like 5 km", Model: "eyes:12b", Here: true, Twins: true})
	asked, _, left = o.got()
	if w := m.Twins; left != 1 || len(asked) != 5 || w.Over != "clean" || len(w.Turns) != 4 || w.Turns[1].Not != twinNoFit || w.Turns[2].Fixed != "Now it does." || !strings.HasPrefix(lastOf(asked[4]), twinUnfitAgain) || asked[4]["think"] != nil {
		t.Errorf("a change that doesn't fit: %d requests, %d left, %s", len(asked), left, mustJSON(m.Twins))
	}
	// All of them come out wrong, and he says that's the checks: they ran on what he wrote, he's told, and he goes at it once more, with thinking.
	most := strings.NewReplacer("== 5000", "== 5", "== 3\n", "== 4\n", `"3 apples"`, `"3 m"`).Replace(checks)
	o.next(toolsSay(inPython(script)), toolsSay(most), toolsSay(""), toolsSay("My code was already right; all of the checks are wrong."), toolsSay("NOTHING"), toolsSay("never asked"))
	_, m = send(chatReq{Message: "Write a Python function that reads lengths like 5 km", Model: "eyes:12b", Here: true, Twins: true})
	asked, _, left = o.got()
	if w := m.Twins; left != 1 || len(asked) != 5 || w.Over != "kept" || len(w.Turns) != 3 || w.Turns[1].Not != twinLeftIt || !strings.HasPrefix(w.Turns[2].Not, "Romulus says those checks are wrong") ||
		!strings.Contains(lastOf(asked[3]), "When so many come out wrong there's mostly one cause, and it's in the code") || !strings.HasPrefix(lastOf(asked[4]), twinUnfitAgain) || asked[3]["think"] != false || asked[4]["think"] != nil {
		t.Errorf("most of them wrong: %d requests, %d left, %s", len(asked), left, mustJSON(m.Twins))
	}
	if q := lastOf(reqs[3]); !strings.Contains(q, "Where only a few come out wrong, about every second one is wrong itself") || !strings.Contains(q, "tried your code out with checks") || !strings.Contains(q, "```python\ndef check_km():") || !strings.Contains(q, "never bend the code to it") {
		t.Errorf("what Romulus is told:\n%s", q)
	}
}

// A model that works with tools has its page tried out in its folder, and goes on from what came out wrong.
func TestRemusTriesOutWhatAModelWithToolsWrote(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	write, _ := json.Marshal(map[string]string{"path": "game.html", "content": cratesPage("<script>", "</script>")})
	change, _ := json.Marshal(map[string]string{"path": "game.html", "old_string": "  caught++;", "new_string": "  caught++;\n  forks.push(crate);"})
	folder := chatFolderWith(t, nil)
	o.next(callsTool("write_file", string(write)), toolsSay("It's in `game.html`."), toolsSay(cratesChecks), allWork, callsTool("edit_file", string(change)), toolsSay("It's in `game.html`, and crates stack."), toolsSay("never asked"))
	_, m := send(chatReq{Message: "make a game that catches crates on its forks", Model: "eyes:12b", Here: true, Folder: folder, ToolsOn: true, Twins: true})
	reqs, _, left := o.got()
	w := m.Twins
	if left != 1 || len(reqs) != 6 || w == nil || w.Over != "clean" || w.Wrong != 0 || len(w.Turns) != 2 || w.Turns[0].By != "tries" || w.Turns[0].Fixed != "He changed game.html." || len(w.Turns[1].Right) != 3 || m.Content != "It's in `game.html`, and crates stack." {
		t.Fatalf("%d requests, %d left: %s", len(reqs), left, mustJSON(m))
	}
	if q := m.Rounds[1].PickUp; !strings.HasPrefix(q, twinLineMark+"Remus, who didn't write it, tried your page out") || !strings.Contains(q, "leave the page as it is: never bend it to a check. Do it with your tools and see that it works") || !strings.HasSuffix(q, "give your answer again as it was.]") {
		t.Errorf("what it's told: %s", q)
	}
	// A page it opened itself since it wrote it isn't played again before Remus gets it (with the full wording's tools, as
	// an engine has).
	set := newChatSet
	newChatSet = toolSetSite
	defer func() { newChatSet = set }()
	works, _ := json.Marshal(map[string]string{"path": "game.html", "content": strings.Replace(cratesPage("<script>", "</script>"), "caught++;", "caught++; forks.push(crate);", 1)})
	for i, look := range []toolsReply{callsTool("check_page", `{"path":"game.html"}`), callsTool("list_files", `{}`)} {
		o.next(callsTool("write_file", string(works)), look, toolsSay("It's in `game.html`."), toolsSay(noChecks), toolsSay(noChecks), toolsSay("[]"))
		_, m = send(chatReq{Message: "make a game that catches crates on its forks", Model: "eyes:12b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true, Twins: true})
		reqs, _, left := o.got()
		if left != 0 || len(reqs) != 6 || m.Twins == nil || m.Twins.Over != "clean" || strings.Contains(lastOf(reqs[5]), "When Chimera opened the page in a hidden browser") != (i == 1) {
			t.Errorf("a page it opened itself (%d): %d requests, %d left, %s", i, len(reqs), left, mustJSON(m.Twins))
		}
	}
	newChatSet = set
	// What it changes doesn't help: it's told of the same check once, and the reply says it's still wrong.
	change, _ = json.Marshal(map[string]string{"path": "game.html", "old_string": "  caught++;", "new_string": "  caught += 1;"})
	o.next(callsTool("write_file", string(write)), toolsSay("It's in `game.html`."), toolsSay(cratesChecks), allWork, callsTool("edit_file", string(change)), toolsSay("It's in `game.html`, and crates count."), toolsSay("never asked"))
	_, m = send(chatReq{Message: "make a game that catches crates on its forks", Model: "eyes:12b", Here: true, Folder: chatFolderWith(t, nil), ToolsOn: true, Twins: true})
	if _, _, left := o.got(); left != 1 || m.Twins == nil || m.Twins.Over != "turns" || m.Twins.Wrong != 1 || len(m.Twins.Turns) != 2 || len(m.Twins.Turns[1].Finds) != 1 {
		t.Errorf("a change that doesn't help: %d left, %s", left, mustJSON(m.Twins))
	}
}

// All of his checks together have a time, and stopping them ends it at once.
func TestCheckingAPageHasAnEnd(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	was := twinTryTime
	twinTryTime = 14 * time.Second
	defer func() { twinTryTime = was }()
	var code strings.Builder
	for i := range 9 {
		fmt.Fprintf(&code, "check(\"wait %d\", async (T) => { await T.wait(3000); });\n", i)
	}
	t0 := time.Now()
	list, why := pageChecks(context.Background(), code.String(), cratesPage("<script>", "</script>"), "", false)
	if n := len(list); why != "" || n != 9 || !list[0].OK || !list[8].Cant || time.Since(t0) > 21*time.Second {
		t.Errorf("%q in %v: %s", why, time.Since(t0), mustJSON(list))
	}
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	t0 = time.Now()
	if pageChecks(ctx, code.String(), cratesPage("<script>", "</script>"), "", false); time.Since(t0) > 7*time.Second {
		t.Errorf("stopped after 3 s, it ended after %v", time.Since(t0))
	}
}

func TestWhatMustBeSoIsRead(t *testing.T) {
	for said, want := range map[string]string{
		"- the third star ends it\n- the right arrow goes right":                                                           "- the third star ends it\n- the right arrow goes right",
		"Here is my list:\n\n1. the third star ends it\n2) the right arrow goes right\n\n```html\n- not this one, no\n```": "- the third star ends it\n- the right arrow goes right",
		"The third star ends it.\nThe right arrow goes right.\n":                                                           "- The third star ends it.\n- The right arrow goes right.",
		"What must be so:\nThe third star ends it.\nok\nThe right arrow goes right.":                                       "- The third star ends it.\n- The right arrow goes right.",
		"The third star ends it. The right arrow goes right, and 2.5 s later it stops. A star counts one.":                 "- The third star ends it.\n- The right arrow goes right, and 2.5 s later it stops.\n- A star counts one.",
		"I can't say yet.": "", "": "", "```html\n<p>a page that nobody asked for</p>\n<p>and more of it here</p>\n```": "",
		strings.Repeat("- one more thing that's so\n", 11): strings.TrimSpace(strings.Repeat("- one more thing that's so\n", 8)),
	} {
		if got := promisesIn(said); got != want {
			t.Errorf("%q:\n%s", said, got)
		}
	}
}
