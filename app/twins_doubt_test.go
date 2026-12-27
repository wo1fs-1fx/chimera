package main

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// His own mistakes are taken back before anything is changed: Romulus never hears of them, and they don't run again.
func TestACheckThatsWrongItselfIsTakenBack(t *testing.T) {
	page, fixed, ask, o, send := forksGame(t)
	checks := strings.Replace(cratesChecks, "check(\"P stops it\"", `check("five lives to begin with", async (T) => {
  T.assert(lives === 5, "there are " + lives);
});
check("P stops it"`, 1)
	second := toolsSay("**Check 1** landed() counts the crate and never puts it anywhere.\n\nVERDICT 1: PAGE `  caught++;` a caught crate is gone, so nothing ever stands on the forks\n\n**Check 2** The game begins with three lives. Nobody asked for five.\n\n**VERDICT 2: CHECK**")
	o.next(toolsSay(inHTML(page)), toolsSay(checks), second, editing("They land on the forks now.", "  caught++;", "  caught++;\n  forks.push(crate);"), toolsSay("never asked"))
	_, m := send(ask)
	reqs, _, left := o.got()
	w := m.Twins
	if left != 1 || len(reqs) != 4 || m.Content != inHTML(fixed) || w.Over != "clean" || w.Wrong != 0 || len(w.Turns) != 3 {
		t.Fatalf("%d requests, %d left: %s", len(reqs), left, mustJSON(w))
	}
	if a, b := w.Turns[1], w.Turns[2]; len(a.Finds) != 1 || len(a.Took) != 1 || a.Took[0] != "five lives to begin with" || len(a.Right) != 2 || len(b.Took) != 0 || len(b.Right) != 3 || len(b.Finds) != 0 {
		t.Errorf("the turns: %s", mustJSON(w.Turns))
	}
	q := lastOf(reqs[2])
	if strings.Contains(q, "speaks for a fault") {
		t.Errorf("he hasn't put any right yet:\n%s", q)
	}
	for _, say := range []string{"Someone asked for the page below in these words:\n\n\"\"\"\nmake a game that catches crates on its forks\n\"\"\"", "each one on the page, loaded afresh", "\n\n1. a caught crate lands on the forks\n```js\nasync (T) => {\n  landed({});",
		"It came out wrong: the forks hold 0.\nJust then: forks = none", "\n\n2. five lives to begin with\n", "Who is wrong, the page or the check? Both happen, and the first time it's more often the check.", "moves it on or sets it anew", "\nVERDICT 1: PAGE `the one line of the page that", "\nVERDICT 1: CHECK\n\nwhen the check is wrong. Right under that goes the check anew, whole, written as it stands above, in a ```js block", "\nVERDICT 1: SHOW `speed`, `doors[0].open`\n\nwhen the code says that it should have come out right", "function landed(crate)", "go through the checks, one after the other"} {
		if !strings.Contains(q, say) {
			t.Errorf("he isn't asked %q:\n%s", say, q)
		}
	}
	if strings.Contains(q, "WORK") || reqs[2]["think"] != false {
		t.Errorf("how he's asked (thinking %v):\n%s", reqs[2]["think"], q)
	}
	if q = lastOf(reqs[3]); strings.Contains(q, "five lives") || !strings.Contains(q, "2 of 3 came out right. This one didn't:") || !strings.Contains(q, "What he saw when he followed it through your page: `  caught++;` a caught crate is gone, so nothing ever stands on the forks.\n") {
		t.Errorf("what Romulus is told:\n%s", q)
	}

	// All that came out wrong was his own mistake: the page stays as it is, and Romulus isn't asked.
	o.next(toolsSay(inHTML(page)), toolsSay(cratesChecks+"\n"), toolsSay("VERDICT 1: CHECK"), toolsSay("[]"), toolsSay("never asked"))
	_, m = send(ask)
	if reqs, _, left = o.got(); left != 1 || m.Content != inHTML(page) || m.Twins.Over != "clean" || m.Twins.Wrong != 0 || len(m.Twins.Turns) != 3 || len(m.Twins.Turns[1].Took) != 1 || m.Twins.Turns[2].By != "remus" {
		t.Errorf("only his own mistakes: %d requests, %d left, %s", len(reqs), left, mustJSON(m.Twins))
	}

	// He ran out of room before the second: he's asked for the lines alone. What he leaves out after that goes on as it came.
	o.next(toolsSay(inHTML(page)), toolsSay(checks), toolsSay("It only counts.\n\nVERDICT 1: PAGE\n\nThe second is"), toolsSay("VERDICT 1: CHECK\nVERDICT 2: CHECK"), editing("They land on the forks now.", "  caught++;", "  caught++;\n  forks.push(crate);"), toolsSay("never asked"))
	_, m = send(ask)
	reqs, _, left = o.got()
	if left != 1 || m.Content != inHTML(fixed) || m.Twins.Over != "clean" || len(m.Twins.Turns[1].Took) != 1 || !strings.HasPrefix(lastOf(reqs[3]), lastOf(reqs[2])+doubtOnly) || !strings.Contains(lastOf(reqs[4]), "followed it through your page: It only counts.\n") {
		t.Errorf("the lines alone: %d requests, %d left, %s", len(reqs), left, mustJSON(m.Twins))
	}
	o.next(toolsSay(inHTML(page)), toolsSay(checks), toolsSay("Hard to say."), toolsSay("Both may be."), toolsSay("NOTHING"), toolsSay("never asked"))
	_, m = send(ask)
	reqs, _, left = o.got()
	if q = lastOf(reqs[4]); left != 1 || m.Twins.Over != "kept" || len(m.Twins.Turns[1].Took) != 0 || len(m.Twins.Turns[1].Finds) != 2 || strings.Contains(q, "What he saw") || !strings.Contains(q, "about every second one is wrong itself") {
		t.Errorf("nothing said of them: %d requests, %d left, %s", len(reqs), left, mustJSON(m.Twins))
	}
}

// One that's wrong itself he writes anew, and that one runs in its place. The work is cleared of it only when it comes out
// right; when it doesn't, he looks once more, and then it's the work after all.
func TestACheckPutRightRunsInItsPlace(t *testing.T) {
	page, fixed, ask, o, send := forksGame(t)
	// (It never waits long enough: missed() costs a life three seconds later.)
	slow := func(s string) string {
		return strings.Replace(s, "function missed() { lives--; }", "function missed() { setTimeout(() => { lives--; }, 3000); }", 1)
	}
	page, fixed = slow(page), slow(fixed)
	checks := "```js\n" + `check("a caught crate lands on the forks", async (T) => {
  landed({});
  T.assert(forks.length === 2, "the forks hold " + forks.length);
});
check("a missed one costs a life", async (T) => {
  missed();
  T.assert(lives === 2, "there are " + lives);
});
check("P stops it", async (T) => { await T.key("p"); T.assert(paused); });` + "\n```"
	anew := func(name, body string) string {
		return "```js\ncheck(\"" + name + "\", async (T) => {\n" + body + "\n});\n```"
	}
	first := "Two crates want two catches.\n\nVERDICT 1: CHECK\n\n" + anew("a caught crate lands on the forks", "  landed({}); landed({});\n  T.assert(forks.length === 2, \"two were caught, and the forks hold \" + forks.length);") +
		"\n\nIt takes a moment.\n\nVERDICT 2: CHECK\n\n" + anew("a missed one costs a life, in a while", "  missed();\n  await T.until(() => lives === 2);")
	o.next(toolsSay(inHTML(page)), toolsSay(checks), toolsSay(first), toolsSay("`caught` and `forks.length`"), toolsSay("Two catches, and landed() puts nothing on the forks.\n\nVERDICT 1: PAGE `  caught++;` nothing is ever put on the forks"),
		editing("They land on the forks now.", "  caught++;", "  caught++;\n  forks.push(crate);"), toolsSay("never asked"))
	_, m := send(ask)
	reqs, _, left := o.got()
	w := m.Twins
	if left != 1 || len(reqs) != 6 || m.Content != inHTML(fixed) || w.Over != "clean" || len(w.Turns) != 3 {
		t.Fatalf("%d requests, %d left: %s", len(reqs), left, mustJSON(w))
	}
	if a, b := w.Turns[1], w.Turns[2]; len(a.Finds) != 1 || a.Finds[0].Wrong != "a caught crate lands on the forks: two were caught, and the forks hold 0" || a.Own != 1 || len(a.Took) != 0 || strings.Join(a.Right, "; ") != "P stops it; a missed one costs a life, in a while" ||
		strings.Join(b.Right, "; ") != "a caught crate lands on the forks; P stops it; a missed one costs a life, in a while" {
		t.Errorf("the turns: %s", mustJSON(w.Turns))
	}
	// Put right in vain, he has to look before he says any more of it.
	if q := lastOf(reqs[3]); !strings.Contains(q, "You have put right what was wrong with these, and they came out wrong all the same:\n\n1. a caught crate lands on the forks\n") || !strings.HasSuffix(q, "Chimera runs the check once more and tells you what each held as it began and when it went wrong.") || strings.Contains(q, "Who is wrong") || strings.Contains(q, "a missed one") {
		t.Errorf("how he's asked what he wants to see:\n%s", q)
	}
	if q := lastOf(reqs[4]); !strings.Contains(q, "These came out wrong:\n\n1. a caught crate lands on the forks\n```js\nasync (T) => {\n  landed({}); landed({});") || !strings.Contains(q, "the forks hold 0.\nWhat you asked to see, as the check began") || !strings.Contains(q, "\n- `caught`: 0, then 2. Set on line 4") || !strings.Contains(q, "`const forks = [];`\nThe page's own variables, from when the check began to just then: caught 0 → 2. As before: lives 3; paused false; x 10; forks.length 0\n(That's the check as you put it right, and it came out wrong all the same.)\n\nWho is wrong") || strings.Contains(q, "a missed one") {
		t.Errorf("how he's asked again:\n%s", q)
	}
	if q := lastOf(reqs[5]); !strings.Contains(q, "2 of 3 came out right. This one didn't:\n\n1. a caught crate lands on the forks\nIt came out wrong: two were caught, and the forks hold 0.") {
		t.Errorf("what Romulus is told:\n%s", q)
	}
	// One of the two he put right can't be read: the other counts all the same, and that one is taken back.
	bad := strings.Replace(first, "forks.length === 2, \"two were", "forks.length === ), \"two were", 1)
	o.next(toolsSay(inHTML(page)), toolsSay(checks), toolsSay(bad), toolsSay("[]"), toolsSay("never asked"))
	_, m = send(ask)
	if _, _, left = o.got(); left != 1 || m.Content != inHTML(page) || m.Twins.Over != "clean" || len(m.Twins.Turns) != 3 || strings.Join(m.Twins.Turns[1].Right, "; ") != "P stops it; a missed one costs a life, in a while" || strings.Join(m.Twins.Turns[1].Took, "; ") != "a caught crate lands on the forks" {
		t.Errorf("one that can't be read: %d left, %s", left, mustJSON(m.Twins))
	}
	// However often he puts it right, it comes out wrong, and he still says that's the check: it's taken back then.
	// (Here he gives only what it does, as he was shown it: that's how the real ones mostly answer.)
	never := toolsSay("VERDICT 1: CHECK\n\n```js\nasync (T) => {\n  landed({});\n  T.assert(forks.length === 3);\n}\n```\n")
	o.next(toolsSay(inHTML(page)), toolsSay(strings.Replace(checks, "  T.assert(lives === 2", "  await T.until(() => lives === 2); T.assert(lives === 2", 1)), never, never, never, never, toolsSay("[]"), toolsSay("never asked"))
	_, m = send(ask)
	reqs, _, left = o.got()
	if w = m.Twins; left != 1 || m.Content != inHTML(page) || w.Over != "clean" || len(w.Turns) != 3 || len(w.Turns[1].Took) != 1 || len(w.Turns[1].Right) != 2 || w.Turns[1].Own != 0 || w.Turns[2].By != "remus" {
		t.Errorf("one he can't put right: %d requests, %d left, %s", len(reqs), left, mustJSON(w))
	}
}

func TestVerdictsAreRead(t *testing.T) {
	long := strings.Repeat("It walks on and on. ", 80)
	for name, c := range map[string]struct {
		said string
		want map[int]verdict
		of   int
	}{
		"as asked for": {"It turns.\nVERDICT 1: CHECK\n\nIt opens.\n\nVERDICT 2: PAGE `if (!door.opening)` the door never lets anybody through", map[int]verdict{1: {why: "It turns."}, 2: {work: true, why: "`if (!door.opening)` the door never lets anybody through"}}, 0},
		"put right": {"VERDICT 1: CHECK\n```js\ncheck(\"a\", async (T) => { T.assert(1); });\n```\nThe door:\n\nVERDICT 2: PAGE\n```js\ncheck(\"b\", async (T) => {});\n```\nVERDICT 3: CHECK\n```\nlet x = 1;\n```",
			map[int]verdict{1: {anew: "check(\"a\", async (T) => { T.assert(1); });"}, 2: {work: true, why: "The door:"}, 3: {why: "```js\ncheck(\"b\", async (T) => {});\n```"}}, 0},
		"in bold":            {"## Check 1\nThe key goes to the document.\n\n**VERDICT 1: CHECK** -- the page listens on the window, so it never comes there\n\n**VERDICT 2: CODE**", map[int]verdict{1: {why: "the page listens on the window, so it never comes there"}, 2: {work: true}}, 0},
		"wait, no":           {"It stands.\nVERDICT 1: PAGE\nWait, no: it turns.\nVERDICT 1: CHECK\n```js\nasync (T) => { T.assert(turns); }\n```", map[int]verdict{1: {why: "Wait, no: it turns.", anew: "async (T) => { T.assert(turns); }"}}, 1},
		"it is, after all":   {"It stands.\nVERDICT 1: CHECK\nNo, it's the line below:\nVERDICT 1: PAGE `x = 0;` it never moves", map[int]verdict{1: {work: true, why: "No, it's the line below: `x = 0;` it never moves"}}, 1},
		"written anew twice": {"It turns.\nVERDICT 1: CHECK\n```js\nasync (T) => { T.assert(true); }\n```\nThat's too weak:\n```js\nasync (T) => { T.assert(turns); }\n```\nas `turns` says:\n```js\nturns = true;\n```\nThe door:\nVERDICT 2: PAGE", map[int]verdict{1: {why: "It turns.", anew: "async (T) => { T.assert(turns); }"}, 2: {work: true, why: "as `turns` says:\n```js\nturns = true;\n```\nThe door:"}}, 0},
		"as it was":          {"It stands.\nVERDICT 1: PAGE\n\nVERDICT 1: CHECK\n```js\nasync (T) => {  T.assert(stands);\n}\n```", map[int]verdict{1: {work: true, why: "It stands."}}, 1},
		"and to see":         {"VERDICT 1: PAGE it stands\nIt should turn, though.\nVERDICT 1: SHOW `speed`", map[int]verdict{1: {why: "It should turn, though.", see: []string{"speed"}}}, 1},
		"said once more":     {"It turns.\nVERDICT 1: CHECK\n```js\nasync (T) => { T.assert(1); }\n```\nSo:\nVERDICT 1: CHECK", map[int]verdict{1: {why: "It turns.", anew: "async (T) => { T.assert(1); }"}}, 1},
		"a long way there":   {long + "\n\nVERDICT 1: PAGE", map[int]verdict{1: {work: true, why: "…" + strings.TrimSpace(long)[len(strings.TrimSpace(long))-doubtTells:]}}, 0},
		"all numbered one":   {"It walks.\nVERDICT 1: CHECK\n\nIt turns.\n\nVERDICT 1: PAGE\n\nVERDICT 1: CHECK", map[int]verdict{1: {why: "It walks."}, 2: {work: true, why: "It turns."}, 3: {}}, 3},
		"to see": {"It should have stopped there.\nVERDICT 1: SHOW `stations[0].missed`, `v`\n\nVERDICT 2: SHOW a[0], f(1, 2), a[0], {x: 1}.x;\n\nVERDICT 3: SHOW\n\nVERDICT 4: CHECK\n```js\ncheck(\"d\", async (T) => {});\n```",
			map[int]verdict{1: {why: "It should have stopped there.", see: []string{"stations[0].missed", "v"}}, 2: {see: []string{"a[0]", "f(1, 2)", "{x: 1}.x"}}, 4: {anew: "check(\"d\", async (T) => {});"}}, 4},
		"none": {"The page is right. VERDICT: neither", map[int]verdict{}, 0},
	} {
		of := make([]twinCheck, map[bool]int{true: 2, false: c.of}[c.of == 0])
		of[0].Code = "async (T) => { T.assert(stands); }"
		got := verdictsIn(c.said, of, true)
		if len(got) != len(c.want) {
			t.Errorf("%s: %+v", name, got)
		}
		for n, v := range c.want {
			if !reflect.DeepEqual(got[n], v) {
				t.Errorf("%s, %d: %+v, not %+v", name, n, got[n], v)
			}
		}
	}
}

// He can't tell from the code, so he asks what things held, and that's what tells him: the check runs once more for it.
func TestHeMayAskToSee(t *testing.T) {
	page, fixed, ask, o, send := forksGame(t)
	see := toolsSay("The crate should lie there.\n\nVERDICT 1: SHOW `caught`, `forks.length`, `lives / 7`, `nowhere.at`, `not a value`")
	o.next(toolsSay(inHTML(page)), toolsSay(cratesChecks), see, toolsSay("It only counts.\n\nVERDICT 1: PAGE `  caught++;` the crate is gone"), editing("They land there now.", "  caught++;", "  caught++;\n  forks.push(crate);"), toolsSay("never asked"))
	_, m := send(ask)
	reqs, _, left := o.got()
	w := m.Twins
	if left != 1 || len(reqs) != 5 || m.Content != inHTML(fixed) || w.Over != "clean" || len(w.Turns) != 3 || len(w.Turns[1].Finds) != 1 || w.Turns[1].Own != 0 || len(w.Turns[1].Took) != 0 {
		t.Fatalf("%d requests, %d left: %s", len(reqs), left, mustJSON(w))
	}
	q := lastOf(reqs[3])
	for _, say := range []string{"\n1. a caught crate lands on the forks\n```js\nasync (T) => {\n  landed({});\n", "It came out wrong: the forks hold 0.\nWhat you asked to see, as the check began and when it went wrong (what's already so as it begins is the page's own doing):\n- `caught`: 0, then 1. Set on line 4: `let caught = 0, lives = 3, paused = false, x = 10;`; line 8: `caught++;`\n- `forks.length`: 0 all along. Set on line 5: `const forks = [];`",
		"\n- `lives / 7`: 0.4286 all along\n- `nowhere.at`: (nowhere is not defined) all along\n- `not a value`: (", "Leave the block out", "You have seen now what things held. Go by that, not by what the code should have done:",
		"\nAnd this is what you wrote as you asked for that:\n```text\nThe crate should lie there.\n```"} {
		if !strings.Contains(q, say) {
			t.Errorf("he isn't shown %q:\n%s", say, q)
		}
	}
	if strings.Contains(q, "Just then:") || strings.Contains(q, "T.look") || !strings.Contains(q, "VERDICT 1: SHOW") {
		t.Errorf("how it's shown:\n%s", q)
	}
	// Twice, and then he has to say; nothing said, it goes on as it came.
	o.next(toolsSay(inHTML(page)), toolsSay(cratesChecks), see, see, see, toolsSay("NOTHING"), toolsSay("never asked"))
	_, m = send(ask)
	reqs, _, left = o.got()
	if w = m.Twins; left != 1 || w.Over != "kept" || len(w.Turns[1].Finds) != 1 || strings.Contains(lastOf(reqs[4]), "VERDICT 1: SHOW") || !strings.Contains(lastOf(reqs[3]), "VERDICT 1: SHOW") || strings.Contains(lastOf(reqs[2]), "You have seen now") {
		t.Errorf("he only looks: %d requests, %d left, %s", len(reqs), left, mustJSON(w))
	}
}

// The lines that set what he asked to see, by its name as he writes it.
func TestTheLinesThatSetAValue(t *testing.T) {
	js := codeFile{"page.html", `let v = 0, served = 0;
const stations = [];
stations.push({ z: -95, missed: false });
for (const st of stations) { st.missed = false; }
if (dz < -20) { st.missed = true; missed++; }
if (v === 0 || st.missed == true) go();
train.position.z -= v * dt;
camera.position.z = 4;
train.position.set(0, 0, 0);
const f = (v) => v + 1;
++count;
total += 1; total += 2; total -= 3;
total *= 2;
total /= 2;
total++;
total--;
world.blocks[y * 8 + x] = id;
keys[e.code] = true;`}
	for name, want := range map[string]string{
		"stations[0].missed": "line 4: `for (const st of stations) { st.missed = false; }`; line 5: `if (dz < -20) { st.missed = true; missed++; }`",
		"missed":             "line 5: `if (dz < -20) { st.missed = true; missed++; }`",
		"v":                  "line 1: `let v = 0, served = 0;`",
		"stations.length":    "line 2: `const stations = [];`; line 3: `stations.push({ z: -95, missed: false });`",
		"stations[2]":        "line 2: `const stations = [];`; line 3: `stations.push({ z: -95, missed: false });`",
		"train.position.z":   "line 7: `train.position.z -= v * dt;`; line 9: `train.position.set(0, 0, 0);`",
		"s.train.position.z": "line 7: `train.position.z -= v * dt;`; line 9: `train.position.set(0, 0, 0);`",
		"count":              "line 11: `++count;`",
		"world.blocks":       "line 17: `world.blocks[y * 8 + x] = id;`",
		"world.blocks[3]":    "line 17: `world.blocks[y * 8 + x] = id;`",
		"keys":               "line 18: `keys[e.code] = true;`",
		"total":              "line 12: `total += 1; total += 2; total -= 3;`; line 13: `total *= 2;`; line 14: `total /= 2;`; line 15: `total++;`; 1 more",
		"dz":                 "", "f(1)": "", "a b": "", "v / 7": "", "": "",
	} {
		if got := setOn([]codeFile{js}, name); got != want {
			t.Errorf("%s: %s", name, got)
		}
	}
	if got := setOn([]codeFile{js, {"js/main.js", "count = 3;"}}, "count"); got != "`page.html`, line 11: `++count;`; `js/main.js`, line 1: `count = 3;`" {
		t.Errorf("in two files: %s", got)
	}
}

// He's asked who is wrong, not for the page as it should be: once he begins to write that out he's stopped, and what he
// had said by then counts.
func TestHeIsStoppedWhenHeWritesThePageOut(t *testing.T) {
	tw := &twins{checks: "x", show: func(TwinWork) {}, say: func(string) {}, went: map[string]bool{}}
	page := twinPiece{page: true, files: []codeFile{{Text: whyPage("let x = 1;")}}}
	asked := 0
	wrong, _, took := tw.doubts(context.Background(), page, func(ctx context.Context, _ string, _ twinWay, _ int, emit func(genEvent)) (int, string, string) {
		asked++
		for _, s := range []string{"It never moves.\n\nVERDICT 1: PAGE `let x = 1;` nobody gets anywhere\n\nVERDICT 2: CH", "ECK\n\nHere is the page put right:\n\n``", "`html\n<!doc", "type html>\n<html>", strings.Repeat("<p>more</p>", 50), "\n```\nVERDICT 2: PAGE `<p>`"} {
			if ctx.Err() != nil {
				return 9, "", "stopped"
			}
			emit(genEvent{Type: "delta", Content: s})
		}
		t.Error("it went on")
		return 99, "stop", ""
	}, func(context.Context, string, func(string) bool) ([]twinCheck, string) { return nil, "" }, []twinCheck{{Name: "it moves", Code: "async (T) => { T.assert(x > 1); }", Said: "1"}, {Name: "b", Code: "async (T) => { T.assert(0); }", Said: "0"}}, true)
	if asked != 1 || len(wrong) != 1 || wrong[0].Name != "it moves" || wrong[0].Why != "It never moves. `let x = 1;` nobody gets anywhere" || len(took) != 1 || took[0].Name != "b" || tw.work.Tokens != 9 {
		t.Errorf("asked %d: wrong %s, took %s, %d tokens", asked, mustJSON(wrong), mustJSON(took), tw.work.Tokens)
	}
	// What he hadn't come to by then he's asked for.
	asked = 0
	wrong, _, took = tw.doubts(context.Background(), page, func(ctx context.Context, q string, _ twinWay, _ int, emit func(genEvent)) (int, string, string) {
		if asked++; asked == 2 {
			emit(genEvent{Type: "delta", Content: "VERDICT 2: CHECK"})
			return 1, "stop", ""
		}
		emit(genEvent{Type: "delta", Content: "VERDICT 1: PAGE `let x = 1;` it stands\n\n```html\n<html>"})
		return 1, "", ctx.Err().Error()
	}, func(context.Context, string, func(string) bool) ([]twinCheck, string) { return nil, "" }, []twinCheck{{Name: "c", Code: "async (T) => { T.assert(x > 1); }", Said: "1"}, {Name: "d", Code: "async (T) => { T.assert(0); }", Said: "0"}}, true)
	if asked != 2 || len(wrong) != 1 || wrong[0].Name != "c" || len(took) != 1 || took[0].Name != "d" {
		t.Errorf("the rest: asked %d, wrong %s, took %s", asked, mustJSON(wrong), mustJSON(took))
	}
	// (Quoting a line of it is something else.)
	if writesPageRe.MatchString("```html\n<div id=\"a\"></div>\n```") {
		t.Error("a quoted line")
	}
}

// blocksPage is a small game in which nobody can put a block anywhere: the line after it takes it away again.
const blocksPage = `const NAMES = ["air", "stone"], blocks = new Uint8Array(64), me = { x: 9 };
let fuel = 1, placed = 0;
const at = (x, y) => y >= 0 ? blocks[y * 8 + x] : 0;
function put(x, y, id) { if (x >= 0) { blocks[y * 8 + x] = id; } }
function setBlock(x, y, name) { if (!NAMES.includes(name)) throw new Error("no " + name); put(x, y, NAMES.indexOf(name)); }
const getBlock = (x, y) => NAMES[at(x, y)];
const inMe = (x) => x === me.x;
function start() { fuel = 1; blocks.fill(0); }
function burn() { fuel -= 0.1; }

function place(x, y) {
  const was = at(x, y);
  setBlock(x, y, "stone");
  if (!inMe(x)) { put(x, y, was); return false; }
  placed++;
  return true;
}
document.title = "Press Space or Enter to start";
addEventListener("keydown", (e) => {
  switch (e.code) {
    case "KeyE":
      place(2, 3);
      break;
    case "KeyB": burn();
  }
});
document.querySelector("p").addEventListener("click", start);
const words = (n) => n === 1 ? "one block" : n + " blocks";
function half(x) { x = Math.floor(x / 2); return x; }
function draw() {
  let s = "";
  for (let y = 7; y >= 0; y--) {
    for (let x = 0; x < 8; x++) s += x === me.x ? "@" : getBlock(x, y) === "stone" ? "#" : ".";
    s += "\n";
  }
  document.querySelector("p").textContent = s + words(placed) + ", " + Math.round(fuel * 100) + "% fuel";
}
setInterval(draw, 50);`

// A check he puts right may not do by itself what it had pressed a key for at first: the one it was counts then.
func TestACheckThatDoesItItself(t *testing.T) {
	_, _, ask, o, send := forksGame(t)
	page := whyPage(blocksPage)
	checks := "```js\n" + `check("E puts a block", async (T) => {
  T.down("e"); await T.wait(50); T.up("e");
  const after = getBlock(2, 3);
  T.assert(after !== "air", "there is " + after);
});
check("it begins with fuel", async (T) => { T.assert(fuel === 1); });
check("B burns some", async (T) => { await T.key("b"); T.assert(fuel < 1, "it's " + fuel); });` + "\n```"
	itself := "Building works in normal play.\n\nVERDICT 1: CHECK\n\n```js\nasync (T) => {\n  setBlock(2, 3, \"stone\");\n  const after = getBlock(2, 3);\n  T.assert(after !== \"air\", \"there is \" + after);\n}\n```"
	o.next(toolsSay(inHTML(page)), toolsSay(checks), toolsSay(itself), toolsSay("It's put there and taken away again.\n\nVERDICT 1: PAGE `if (!inMe(x)) { put(x, y, was); return false; }` no block ever stays"),
		editing("They're counted now.", "  placed++;", "  placed += 1;"), toolsSay("It still goes.\n\nVERDICT 1: PAGE `if (!inMe(x)) {` no block ever stays"), editing("Blocks stay now.", "if (!inMe(x)) {", "if (inMe(x)) {"), toolsSay("never asked"))
	_, m := send(ask)
	reqs, _, left := o.got()
	w := m.Twins
	if left != 1 || len(reqs) != 7 || w == nil || w.Over != "clean" || len(w.Turns) != 4 || m.Content != inHTML(strings.Replace(page, "(!inMe(x)", "(inMe(x)", 1)) {
		t.Fatalf("%d requests, %d left: %s", len(reqs), left, mustJSON(w))
	}
	if a := w.Turns[1]; len(a.Finds) != 1 || a.Finds[0].Wrong != "E puts a block: there is air" || a.Own != 0 || len(a.Took) != 0 || len(a.Right) != 2 {
		t.Errorf("the turn: %s", mustJSON(a))
	}
	if q := lastOf(reqs[2]); !strings.Contains(q, "`blocks[y * 8 + x]` went from 0 to 1, called by line 15 `setBlock(x, y, \"stone\");`; then from 1 to 0, called by line 16 `if (!inMe(x)) { put(x, y, was); return false; }`.") || strings.Contains(q, "You had put it right so that") {
		t.Errorf("what he's told first:\n%s", q)
	}
	if q := lastOf(reqs[3]); !strings.Contains(q, "1. E puts a block\n```js\nasync (T) => {\n  T.down(\"e\");") || !strings.Contains(q, "\n(You had put it right so that it calls `setBlock()` by itself, where it has `T.down(\"e\")` here. Of course that came out right") || strings.Contains(q, "as you put it right, and it came out wrong") || !strings.Contains(q, "then from 1 to 0, called by line 16") {
		t.Errorf("what he's told then:\n%s", q)
	}
}

// Nor may it leave out what had come out wrong: wood that feeds no fire still gives its points.
func TestACheckPutRightStillLooksAtWhatWasWrong(t *testing.T) {
	_, _, ask, o, send := forksGame(t)
	page := whyPage(`let fuel = 0.5, score = 0, steps = 0;
const me = { x: 0 }, logs = [{ x: 2 }], WIDE = 12;
function pickUp() {
  const i = logs.findIndex((l) => l.x === me.x);
  if (i < 0) return;
  logs.splice(i, 1);
  score += 5;
  fuel = Math.min(fuel, fuel + 0.2);
}
// The clearing as it lies there: you, the wood, and snow everywhere else. It's drawn anew for each step of the clock, and
// under it stands how much is left of the fire, and how many points there were for the wood.
function draw() {
  let row = "";
  for (let x = 0; x < WIDE; x++) row += x === me.x ? "@" : logs.some((l) => l.x === x) ? "=" : ".";
  document.querySelector("p").textContent = row + " Fire " + Math.round(fuel * 100) + "%, " + score + " points after " + steps + " steps";
}
setInterval(() => { pickUp(); draw(); }, 30);
addEventListener("keydown", (e) => {
  if (e.key === "ArrowRight" && me.x < WIDE - 1) { me.x++; steps++; }
  if (e.key === "ArrowLeft" && me.x > 0) { me.x--; steps++; }
  if (e.key === "r") { fuel = 0.5; score = 0; steps = 0; me.x = 0; logs.splice(0, logs.length, { x: 2 }); }
});`)
	checks := "```js\n" + `check("wood feeds the fire", async (T) => {
  const was = fuel;
  await T.key("ArrowRight"); await T.key("ArrowRight"); await T.wait(100);
  T.assert(fuel > was, "it had " + was + " and has " + fuel);
});
check("it begins without points", async (T) => { T.assert(score === 0); });
check("the wood lies there", async (T) => { T.assert(logs.length === 1); });` + "\n```"
	points := "The fuel is capped, so that isn't told by it.\n\nVERDICT 1: CHECK\n\n```js\nasync (T) => {\n  await T.key(\"ArrowRight\"); await T.key(\"ArrowRight\"); await T.wait(100);\n  T.assert(score === 5, \"there are \" + score);\n}\n```"
	o.next(toolsSay(inHTML(page)), toolsSay(checks), toolsSay(points), toolsSay("It never gets more.\n\nVERDICT 1: PAGE `fuel = Math.min(fuel, fuel + 0.2);` the wood is gone, and the fire has no more of it"),
		editing("Wood feeds it now.", "Math.min(fuel, fuel + 0.2)", "Math.min(1, fuel + 0.2)"), toolsSay("never asked"))
	_, m := send(ask)
	reqs, _, left := o.got()
	w := m.Twins
	if left != 1 || len(reqs) != 5 || w == nil || w.Over != "clean" || m.Content != inHTML(strings.Replace(page, "Math.min(fuel, fuel", "Math.min(1, fuel", 1)) {
		t.Fatalf("%d requests, %d left: %s", len(reqs), left, mustJSON(w))
	}
	if a := w.Turns[1]; len(a.Finds) != 1 || a.Finds[0].Wrong != "wood feeds the fire: it had 0.5 and has 0.5" || a.Own != 0 || len(a.Right) != 2 {
		t.Errorf("the turn: %s", mustJSON(a))
	}
	if q := lastOf(reqs[3]); !strings.Contains(q, "1. wood feeds the fire\n```js\nasync (T) => {\n  const was = fuel;") || !strings.Contains(q, "\nYou have put it right like this, and so it comes out right:\n```js\nasync (T) => {\n  await T.key(") ||
		!strings.Contains(q, "T.assert(score === 5") || !strings.Contains(q, "\nBut that no longer goes by `fuel > was`, which is what had come out wrong") || strings.Contains(q, "as you put it right, and it came out wrong") {
		t.Errorf("what he's told then:\n%s", q)
	}

	// Nobody asked for it: the one he wrote counts, whatever its name, and he isn't asked a third time.
	stands := func(name, second string) (wrong, right, took []twinCheck, tw *twins, asked int) {
		tw = &twins{asked: "a fire", checks: "x", show: func(TwinWork) {}, say: func(string) {}, went: map[string]bool{}}
		first := "It never says so.\n\nVERDICT 1: CHECK\n\n```js\ncheck(\"" + name + "\", async (T) => { T.assert(score === 5); });\n```"
		wrong, right, took = tw.doubts(context.Background(), twinPiece{page: true, files: []codeFile{{Name: "p.html", Text: page}}}, func(_ context.Context, _ string, _ twinWay, _ int, emit func(genEvent)) (int, string, string) {
			asked++
			emit(genEvent{Type: "delta", Content: map[bool]string{true: first, false: second}[asked == 1]})
			return 1, "stop", ""
		}, func(_ context.Context, code string, want func(string) bool) (list []twinCheck, why string) {
			for _, n := range []string{"a", "b"} {
				if want(n) && strings.Contains(code, `check("`+n+`"`) {
					list = append(list, twinCheck{Name: n, Code: "async (T) => { T.assert(score === 5); }", OK: true})
				}
			}
			return list, ""
		}, []twinCheck{{Name: "a", Code: "async (T) => { T.assert(fuel > 1); }", Said: "it's 0.5", of: "async () => (fuel > 1\n)"}}, true)
		return wrong, right, took, tw, asked
	}
	for _, name := range []string{"a", "b"} {
		for _, second := range []string{"Nobody asked for that much.\n\nVERDICT 1: CHECK", "I can't tell."} {
			wrong, right, took, tw, asked := stands(name, second)
			if len(wrong) != 0 || len(took) != 0 || len(right) != 1 || right[0].Name != name || right[0].fair != nil || tw.off[name] || (name != "a") != tw.off["a"] || !strings.HasSuffix(tw.checks, `check("`+name+`", async (T) => { T.assert(score === 5); });`) || asked > 3 {
				t.Errorf("%s, %q: asked %d, wrong %s, right %s, took %s, off %v, checks:\n%s", name, second, asked, mustJSON(wrong), mustJSON(right), mustJSON(took), tw.off, tw.checks)
			}
		}
	}
	for i, x := range []struct{ of, was, is, want string }{
		{"async () => (fuel > was\n)", "async (T) => { const was = fuel; T.assert(fuel > was); }", "async (T) => { T.assert(score > 0); }", "`fuel > was`"},
		{"async () => (fuel > was\n)", "async (T) => { const was = fuel; T.assert(fuel > was); }", "async (T) => { const now = fuel; await T.wait(9); T.assert(now >= 0.5); }", ""},
		{"() => Math.hypot(s.x, s.z) > 65", "async (T) => { await T.until(() => Math.hypot(s.x, s.z) > 65); }", "async (T) => { T.assert(s.saved === true); T.assert(game.saved === was + 1); }", "`Math.hypot(s.x, s.z) > 65`"},
		{"() => Math.hypot(s.x, s.z) > 65", "async (T) => { await T.until(() => Math.hypot(s.x, s.z) > 65); }", "async (T) => { const d = Math.hypot(ship.x, ship.z); T.assert(ship.saved && d > 60); }", ""},
		{"", "async (T) => { await T.click(\"#again\"); }", "async (T) => { T.assert(score > 0); }", ""},
		{"async () => (true\n)", "async (T) => { T.assert(true); }", "async (T) => { T.assert(score > 0); }", ""},
	} {
		if got := droppedPart(twinCheck{Code: x.was, of: x.of}, twinCheck{Code: x.is}); got != x.want {
			t.Errorf("%d: %q, want %q", i, got, x.want)
		}
	}

	// The same thing, and yet no longer what the line says: the third became the fourth.
	third := twinCheck{Name: "the third ship on the rocks ends the night", Code: "async (T) => { lost = 3; await T.wait(99); T.assert(lost >= 3 && over, `over ${over}`); }", of: "async () => (lost >= 3 && over\n)"}
	for is, want := range map[string]string{
		"async (T) => { lost = 4; await T.wait(99); T.assert(lost >= 4 && over); }":                              "the 3 its line names",
		"async (T) => { lost = 2; await T.wait(99); T.assert(lost === 2 && !over); }":                            "the 3 its line names",
		"async (T) => { lost = 3; await T.wait(999); T.assert(lost === 3 && over); }":                            "",
		"async (T) => { lost = 3; await T.wait(999); T.assert(over && lost > 0); }":                              "",
		"async (T) => { for (let i = 0; i < 4; i++) lost++; await T.wait(999); T.assert(over && lost >= 3); }":   "",
		"async (T) => { lost = 3; await T.wait(99); T.assert(over && score === 40 && lost > 0, `4 ${score}`); }": "",
	} {
		if got := droppedPart(third, twinCheck{Name: third.Name, Code: is}); got != want {
			t.Errorf("%s: %q, want %q", is, got, want)
		}
	}
	for s, want := range map[string]string{
		"the third ship, two lamps and 12 crates in 0.5 s": "[3 2 12]", "at 7:30 one of the 3.": "[3]", "lost >= 3 && a[4] === x.y2": "[3 4]", "#333 and $5 and 1": "[]", "a Third time, THREE times": "[3]",
	} {
		if got := fmt.Sprint(numbersIn(s)); got != want {
			t.Errorf("the numbers in %q: %s, want %s", s, got, want)
		}
	}
}

func TestWhatACheckDoesByItself(t *testing.T) {
	p := twinPiece{page: true, files: []codeFile{{Text: whyPage(blocksPage)}}}
	press := `async (T) => { await T.key("e"); T.assert(getBlock(2, 3) !== "air"); }`
	for name, c := range map[string]struct {
		was, is string
		yes     bool
	}{
		"it calls what the key's function calls":  {press, `async (T) => { setBlock(2, 3, "stone"); const b = getBlock(2, 3); T.assert(b !== "air"); }`, true},
		"one function further down":               {press, `async (T) => { put(2, 3, 1); T.assert(getBlock(2, 3) !== "air"); }`, true},
		"what the key itself calls":               {press, `async (T) => { place(2, 3); T.assert(getBlock(2, 3) !== "air"); }`, false},
		"what a click calls":                      {`async (T) => { await T.click("p"); T.assert(fuel === 1); }`, `async (T) => { fuel = 0; start(); T.assert(fuel === 1); }`, false},
		"right under its key":                     {`async (T) => { await T.key("b"); T.assert(fuel < 1); }`, `async (T) => { burn(); T.assert(fuel < 1); }`, false},
		"it still presses":                        {press, `async (T) => { setBlock(2, 3, "stone"); await T.key("e"); T.assert(getBlock(2, 3) !== "air"); }`, false},
		"it had never pressed anything":           {`async (T) => { T.assert(getBlock(2, 3) !== "air"); }`, `async (T) => { setBlock(2, 3, "stone"); T.assert(getBlock(2, 3) !== "air"); }`, false},
		"it had called that before":               {`async (T) => { setBlock(1, 1, "stone"); await T.key("e"); T.assert(getBlock(2, 3) !== "air"); }`, `async (T) => { setBlock(2, 3, "stone"); T.assert(getBlock(2, 3) !== "air"); }`, false},
		"it only goes there":                      {press, `async (T) => { me.x = 2; await T.wait(99); T.assert(getBlock(2, 3) !== "air"); }`, false},
		"it only reckons with one":                {press, `async (T) => { const h = half(4); T.assert(getBlock(h, 3) !== "air"); }`, false},
		"it calls what has nothing to do with it": {press, `async (T) => { setBlock(2, 3, "stone"); T.assert(placed > 0); }`, false},
	} {
		if got := byItself(p, c.was, c.is); (got != "") != c.yes {
			t.Errorf("%s: %q", name, got)
		}
	}
	if got := byItself(p, `async (T) => { again.click(); T.assert(at(1, 1) > 0); }`, `async (T) => { put(1, 1, 1); T.assert(at(1, 1) > 0); }`); !strings.Contains(got, "calls `put()` by itself, where it has `.click()` here.") {
		t.Errorf("a click: %q", got)
	}
}

// A check that comes out right with the keys dead, too, proves nothing: he's asked for a better one, once, and that one
// finds what the first had let through.
func TestAChecksKeysHaveToMatter(t *testing.T) {
	_, _, ask, o, send := forksGame(t)
	page := whyPage(blocksPage)
	checks := "```js\n" + `check("E puts a block", async (T) => {
  await T.key("e");
  let any = getBlock(2, 3) !== "air";
  for (let x = 0; x < 8; x++) any = any || x === me.x || at(x, 0) === 0; // or one nearby
  T.assert(any, "no block");
});
check("no block without a key", async (T) => { await T.key("x"); T.assert(getBlock(2, 3) === "air"); });
check("it begins with fuel", async (T) => { T.assert(fuel === 1); });
check("B burns some", async (T) => { dispatchEvent(new KeyboardEvent("keydown", { code: "KeyB" })); T.assert(fuel < 1, "it's " + fuel); });` + "\n```"
	better := "```js\ncheck(\"E puts a block\", async (T) => {\n  const was = getBlock(2, 3);\n  await T.key(\"e\");\n  T.assert(was === \"air\" && getBlock(2, 3) !== \"air\", \"there is \" + getBlock(2, 3));\n});\ncheck(\"B burns some\", async (T) => { T.assert(false, \"not asked for\"); });\n```"
	o.next(toolsSay(inHTML(page)), toolsSay(checks), toolsSay(better), toolsSay("It's put there and taken away again.\n\nVERDICT 1: PAGE `if (!inMe(x)) { put(x, y, was); return false; }` no block ever stays"),
		editing("Blocks stay now.", "if (!inMe(x)) {", "if (inMe(x)) {"), toolsSay("never asked"))
	_, m := send(ask)
	reqs, _, left := o.got()
	w := m.Twins
	if left != 1 || len(reqs) != 5 || w == nil || w.Over != "clean" || len(w.Turns) != 3 || m.Content != inHTML(strings.Replace(page, "(!inMe(x)", "(inMe(x)", 1)) {
		t.Fatalf("%d requests, %d left: %s", len(reqs), left, mustJSON(w))
	}
	if a, b := w.Turns[1], w.Turns[2]; len(a.Finds) != 1 || a.Finds[0].Wrong != "E puts a block: there is air" || len(a.Right) != 3 || len(b.Right) != 4 {
		t.Errorf("the turns: %s", mustJSON(w.Turns))
	}
	q := lastOf(reqs[2])
	if !strings.Contains(q, "with every key, click and touch in them left out. So they don't show that it works:\n\n1. E puts a block\n```js\nasync (T) => {\n  await T.key(\"e\");") || strings.Contains(q, "2. ") || strings.Contains(q, "B burns some") || strings.Contains(q, "it begins with fuel") || strings.Contains(q, "no block without") || !strings.HasSuffix(q, "One ```js block, and not a word besides.") {
		t.Errorf("how he's asked for better ones:\n%s", q)
	}
	// He can leave it as it is, where it goes by itself. (Nobody asks again after that.)
	right := strings.Replace(page, "(!inMe(x)", "(inMe(x)", 1)
	o.next(toolsSay(inHTML(right)), toolsSay(checks), toolsSay("They're all about what goes by itself."), toolsSay("never asked"))
	_, m = send(ask)
	if reqs, _, left = o.got(); left != 1 || len(reqs) != 3 || m.Twins.Over != "clean" || len(m.Twins.Turns) != 2 || len(m.Twins.Turns[1].Right) != 4 {
		t.Errorf("left as it is: %d requests, %d left: %s", len(reqs), left, mustJSON(m.Twins))
	}
}

func TestWhichChecksAreOfWhatDoesntHappen(t *testing.T) {
	for name, want := range map[string]bool{
		"P stops it": true, "the boat stays in bounds": true, "P pauses the game": true, "I can't walk into the sea": true, "the third one is not lost": true, "a wall blocks me": true, "nothing can be built there": true, "only the first counts": true,
		"placing a block puts it there": false, "Holding Space makes the balloon rise": false, "the notes can be read": false, "a stopwatch shows the time": false, "I can walk through the clearing": false, "a block is placed": false, "a knot is tied": false,
	} {
		if got := stillRe.MatchString(name); got != want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A check that goes through several things stops at the first that isn't so. When a change gets it past that one, it did
// something, though the check is still wrong: it stays, and what comes next is put right on top of it.
func TestACheckThatGetsFurther(t *testing.T) {
	page, _, ask, o, send := forksGame(t)
	checks := "```js\n" + `check("a caught crate lands on the forks and fills them", async (T) => {
  T.assert(caught === 0, "it begins with " + caught);
  landed({});
  await T.until(() => forks.length === 1, 50, "the forks hold none");
  T.assert(forks.full, "they aren't full");
});
check("a missed one costs a life", async (T) => { missed(); T.assert(lives === 2, "there are " + lives); });
check("P stops it", async (T) => { await T.key("p"); T.assert(paused); });` + "\n```"
	o.next(toolsSay(inHTML(page)), toolsSay(checks), allWork, editing("They land on the forks now.", "  caught++;", "  caught++;\n  forks.push(crate);"), editing("And fill them.", "  forks.push(crate);", "  forks.push(crate);\n  forks.full = true;"), toolsSay("never asked"))
	_, m := send(ask)
	_, _, left := o.got()
	w := m.Twins
	if left != 1 || w == nil || w.Over != "clean" || m.Content != inHTML(strings.Replace(page, "  caught++;", "  caught++;\n  forks.push(crate);\n  forks.full = true;", 1)) || len(w.Turns) != 4 || w.Turns[1].Undone || w.Turns[1].Finds[0].Wrong != "a caught crate lands on the forks and fills them: the forks hold none" || w.Turns[2].Finds[0].Wrong != "a caught crate lands on the forks and fills them: they aren't full" {
		t.Errorf("%d left: %s", left, mustJSON(w))
	}
	// Which are further on: the same checks, none less far than before.
	tw, c := &twins{}, func(name string, got int) twinCheck { return twinCheck{Name: name, got: got} }
	for i, x := range []struct {
		wrong []twinCheck
		on    bool
	}{{nil, false}, {[]twinCheck{c("a", 1), c("b", 0)}, false}, {[]twinCheck{c("a", 1), c("b", 0)}, false}, {[]twinCheck{c("a", 1), c("b", 2)}, true}, {[]twinCheck{c("a", 2), c("b", 1)}, false}, {[]twinCheck{c("a", 3)}, false}, {[]twinCheck{c("d", 4)}, false}, {[]twinCheck{{Name: "d", Code: "another", got: 5}}, false}} {
		if on := tw.gotOn(x.wrong); on != x.on {
			t.Errorf("%d: %v", i, on)
		}
	}
}

// Romulus mends what was wrong with the page, and the check comes out wrong all the same, since it's wrong itself as well.
// Remus looks at it again, on the page as it is now, before that repair is taken out.
func TestARepairIsntTakenOutForAWrongCheck(t *testing.T) {
	page, fixed, ask, o, send := forksGame(t)
	checks := "```js\n" + `check("a caught crate lands on the forks", async (T) => {
  landed({});
  T.assert(forks.length === 2, "the forks hold " + forks.length);
});
check("a missed one costs a life", async (T) => { missed(); T.assert(lives === 2, "there are " + lives); });
check("P stops it", async (T) => { await T.key("p"); T.assert(paused); });` + "\n```"
	o.next(toolsSay(inHTML(page)), toolsSay(checks), allWork, editing("They land on the forks now.", "  caught++;", "  caught++;\n  forks.push(crate);"),
		toolsSay("One crate, one on the forks.\n\nVERDICT 1: CHECK\n\n```js\nasync (T) => {\n  landed({});\n  T.assert(forks.length === 1, \"the forks hold \" + forks.length);\n}\n```"), toolsSay("never asked"))
	_, m := send(ask)
	reqs, _, left := o.got()
	w := m.Twins
	if left != 1 || len(reqs) != 5 || w == nil || w.Over != "clean" || m.Content != inHTML(fixed) || len(w.Turns) != 3 || w.Turns[1].Undone || w.Turns[2].Own != 1 || len(w.Turns[2].Right) != 3 {
		t.Fatalf("%d requests, %d left: %s", len(reqs), left, mustJSON(w))
	}
	if q := lastOf(reqs[4]); !strings.Contains(q, "the forks hold 1.") || !strings.Contains(q, "(You had looked at this one, and it was the page. That has been changed since, by whoever wrote it, who says: “They land on the forks now.” What you see here is how it is now, and it comes out wrong all the same. So the check may be wrong as well)") || !strings.Contains(q, "forks.push(crate);") {
		t.Errorf("how he's asked again:\n%s", q)
	}
	// What counts as in vain: something was changed, and the same checks are wrong, none of them further on. Twice at most.
	c := func(name string, got int) twinCheck { return twinCheck{Name: name, got: got} }
	tw := &twins{}
	tw.gotOn([]twinCheck{c("a", 1), c("b", 0)})
	if got := tw.inVain([]twinCheck{c("a", 1), c("b", 0)}); got != "" {
		t.Errorf("nothing was changed: %q", got)
	}
	tw.work.Turns = []twinTurn{{By: "tries", Fixed: "It's right now."}}
	for i, x := range []struct {
		wrong []twinCheck
		want  string
	}{{[]twinCheck{c("a", 1)}, ""}, {[]twinCheck{c("a", 2), c("b", 0)}, ""}, {[]twinCheck{c("a", 1), {Name: "b", Code: "another"}}, ""}, {nil, ""}, {[]twinCheck{c("a", 1), c("b", 0)}, "It's right now."}, {[]twinCheck{c("a", 0), c("b", 0)}, "It's right now."}, {[]twinCheck{c("a", 1), c("b", 0)}, ""}} {
		if got := tw.inVain(x.wrong); got != x.want {
			t.Errorf("%d: %q", i, got)
		}
	}
}

// forksWave is a game with a long way to its end: three waves, and what comes after the last. wins: the door lets one out.
func forksWave(wins string) string {
	return `<!doctype html>
<html><body><canvas width="300" height="200"></canvas><script>
const ctx = document.querySelector("canvas").getContext("2d");
let wave = 1, left = 40, hp = 2, open = false, won = false, z = 10;
function hit() { if (hp > 0 && --hp === 0) fallen(); }
function fallen() {
  left--;
  if (left > 0) { setTimeout(() => { hp = 2; }, 400); return; }
  if (wave < 3) { wave++; left = 40; hp = 2; return; }
  open = true;
}
addEventListener("keydown", (e) => {
  if (e.code === "Space") hit();
  if (e.code === "ArrowUp") { z -= 1; if (` + wins + `) won = true; }
});
(function draw() { ctx.fillStyle = "#345"; ctx.fillRect(0, 0, 300, 200); ctx.fillStyle = "#fc8"; ctx.fillRect(20 + wave * 9, 20, 60 + left, 90); requestAnimationFrame(draw); })();
` + strings.Repeat("function nothing() { return 1; }\n", 30) + `</script></body></html>`
}

// A line whose check he had to give up isn't left untried: he's asked for a smaller one, that begins right before the end.
func TestALineIsntLeftWithoutACheck(t *testing.T) {
	_, _, ask, o, send := forksGame(t)
	ask.Message = "make a game with three waves of skeletons; when the third wave is down the door opens, and who walks out has won"
	page, whole := forksWave("open && z < 9 && left > 0"), forksWave("open && z < 9")
	checks := "```js\n" + `check("three waves, and then out through the door", async (T) => {
  while (wave < 3 || left > 0) { await T.key("Space"); await T.wait(60); }
  await T.key("ArrowUp"); await T.key("ArrowUp");
  T.assert(won, "nobody has won");
});
check("the third wave opens the door", async (T) => { await T.until(() => open === "wide", 50, "it's " + open); });
check("Space hits it", async (T) => { const was = hp; await T.key("Space"); T.assert(hp === was - 1, "it has " + hp); });
check("up walks", async (T) => { const was = z; await T.key("ArrowUp"); T.assert(z < was, "it's at " + z); });
check("it begins with wave one", async (T) => { T.assert(wave === 1); });` + "\n```"
	o.less = "```js\n" + `check("when the last one falls the door opens", async (T) => { wave = 3; left = 1; hp = 1; await T.key("Space"); T.assert(open, "it stays shut"); });
check("whoever walks through the open door has won", async (T) => { wave = 3; left = 0; open = true; z = 9; await T.key("ArrowUp"); T.assert(won, "nobody has won"); });
check("a door is there", async (T) => { T.assert(!won); await T.key("Space"); });
check("one that breaks", async (T) => { T.assert(gate === 1); });
check("Space hits it", async (T) => { T.assert(false, "never run"); });` + "\n```"
	o.next(toolsSay(inHTML(page)), toolsSay(checks), toolsSay("Nobody said how wide.\n\nVERDICT 1: CHECK"), toolsSay("The door is open and z is under 9, but left is none.\n\nVERDICT 1: PAGE `if (open && z < 9 && left > 0) won = true;` nobody can win"),
		editing("Whoever is out has won now.", "z < 9 && left > 0", "z < 9"), toolsSay("never asked"))
	_, m := send(ask)
	reqs, _, left := o.got()
	w := m.Twins
	if left != 1 || len(reqs) != 5 || len(o.small) != 1 || w == nil || w.Over != "clean" || m.Content != inHTML(whole) || len(w.Turns) != 3 {
		t.Fatalf("%d requests, %d left, %d for smaller ones: %s", len(reqs), left, len(o.small), mustJSON(w))
	}
	x := w.Turns[1]
	if len(x.Finds) != 1 || x.Finds[0].Wrong != "whoever walks through the open door has won: nobody has won" || !slices.Equal(x.Right, []string{"Space hits it", "up walks", "it begins with wave one", "when the last one falls the door opens"}) || !slices.Equal(x.Took, []string{"the third wave opens the door"}) || x.Out != 1 {
		t.Errorf("what came of it: %s", mustJSON(x))
	}
	if q := o.small[0]; !strings.Contains(q, "1. three waves, and then out through the door\n```js\nasync (T) => {\n  while (wave < 3") || !strings.Contains(q, "What became of it: it wasn't done after 10 seconds.\n\n2. the third wave opens the door\n```js\n") || !strings.Contains(q, "What became of it: it's false.\n\nWrite a smaller check for each") || !strings.Contains(q, "who walks out has won") {
		t.Errorf("how he's asked:\n%s", q)
	}
	// From then on those run, and the old ones no more.
	if x := w.Turns[2]; len(x.Finds) != 0 || !slices.Equal(x.Right, []string{"Space hits it", "up walks", "it begins with wave one", "when the last one falls the door opens", "whoever walks through the open door has won"}) || x.Out != 0 || x.Secs > 9 {
		t.Errorf("the next time: %s", mustJSON(x))
	}
}

func TestWhatHeAsksToSee(t *testing.T) {
	for said, want := range map[string][]string{
		"`speed`, `doors[0].open`, `speed`":           {"speed", "doors[0].open"},
		"speed, at(1, 2).x; .":                        {"speed", "at(1, 2).x"},
		"`souls[i].x`, `player.x`":                    {"souls[0].x", "player.x", "souls[1].x", "souls[2].x"},
		"`grid[i][j]`, `a`, `b`, `c`, `d`, `e`, `f`":  {"grid[0][0]", "a", "b", "c", "d", "e", "f", "grid[1][1]"},
		"`a`, `b`, `c`, `d`, `e`, `f`, `g`, `h`, `k`": {"a", "b", "c", "d", "e", "f", "g", "h"},
		"": nil,
	} {
		if got := valuesIn(said); !slices.Equal(got, want) {
			t.Errorf("%s: %q", said, got)
		}
	}
}

// A boat that turns left with both arrows: the check of the left one came out right, and he sees it beside the wrong one.
func TestWhatGoesByTheSameThingIsShown(t *testing.T) {
	arrow := func(key, op string) string {
		return "async (T) => {\n  const h0 = heading;\n  T.down(\"" + key + "\"); await T.wait(300); T.up(\"" + key + "\");\n  T.assert(heading " + op + " h0, \"heading went from \" + h0 + \" to \" + heading);\n}"
	}
	left := twinCheck{Name: "left turns it left", Code: arrow("ArrowLeft", ">"), OK: true}
	right := twinCheck{Name: "right turns it right", Code: arrow("ArrowRight", "<"), Said: "heading went from 0 to 0.4"}
	other := func(name, code string) twinCheck {
		return twinCheck{Name: name, Code: "async (T) => { " + code + " }", OK: true}
	}
	some := []twinCheck{
		other("its own of that name", "const heading = 3; T.assert(heading === 3);"),
		other("another thing", "T.assert(boat.x > 0, \"heading\");"),
		other("only read", "const was = heading; T.assert(speed > was);"),
		left,
		other("a long one", "T.assert(heading > 0); "+strings.Repeat("await T.wait(1); ", 90)),
		other("waited for", "await T.until(() => heading !== 0);"),
		other("a third", "T.assert(heading < 9);"),
	}
	var got []string
	for _, c := range right.alike(some) {
		got = append(got, c.Name)
	}
	if !slices.Equal(got, []string{"left turns it left", "waited for"}) {
		t.Errorf("which go by the same thing: %q", got)
	}
	right.like = []twinCheck{left}
	p := twinPiece{page: true, files: []codeFile{{Text: "<script>let heading = 0;</script>"}}}
	if q := doubtAsk(p, "a boat", []twinCheck{right}, true, false); !strings.Contains(q, "It came out wrong: heading went from 0 to 0.4.\nThis one came out right, and it goes by the same thing. On a page that works both are so: left turns it left\n```js\n"+left.Code+"\n```\n\nWho is wrong") {
		t.Errorf("how it's told:\n%s", q)
	}
}
