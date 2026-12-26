package main

import (
	"context"
	"reflect"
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
		"and to see":         {"VERDICT 1: PAGE it stands\nIt should turn, though.\nVERDICT 1: SHOW `speed`", map[int]verdict{1: {why: "It should turn, though. `speed`", see: []string{"speed"}}}, 1},
		"said once more":     {"It turns.\nVERDICT 1: CHECK\n```js\nasync (T) => { T.assert(1); }\n```\nSo:\nVERDICT 1: CHECK", map[int]verdict{1: {why: "It turns.", anew: "async (T) => { T.assert(1); }"}}, 1},
		"a long way there":   {long + "\n\nVERDICT 1: PAGE", map[int]verdict{1: {work: true, why: "…" + strings.TrimSpace(long)[len(strings.TrimSpace(long))-doubtTells:]}}, 0},
		"all numbered one":   {"It walks.\nVERDICT 1: CHECK\n\nIt turns.\n\nVERDICT 1: PAGE\n\nVERDICT 1: CHECK", map[int]verdict{1: {why: "It walks."}, 2: {work: true, why: "It turns."}, 3: {}}, 3},
		"to see": {"It should have stopped there.\nVERDICT 1: SHOW `stations[0].missed`, `v`\n\nVERDICT 2: SHOW a[0], f(1, 2), a[0], {x: 1}.x;\n\nVERDICT 3: SHOW\n\nVERDICT 4: CHECK\n```js\ncheck(\"d\", async (T) => {});\n```",
			map[int]verdict{1: {why: "It should have stopped there. `stations[0].missed`, `v`", see: []string{"stations[0].missed", "v"}}, 2: {why: "a[0], f(1, 2), a[0], {x: 1}.x", see: []string{"a[0]", "f(1, 2)", "{x: 1}.x"}}, 4: {anew: "check(\"d\", async (T) => {});"}}, 4},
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
		"\n- `lives / 7`: 0.4286 all along\n- `nowhere.at`: (nowhere is not defined) all along\n- `not a value`: (", "Leave the block out", "You have seen now what things held. Go by that, not by what the code should have done:"} {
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
total--;`}
	for name, want := range map[string]string{
		"stations[0].missed": "line 4: `for (const st of stations) { st.missed = false; }`; line 5: `if (dz < -20) { st.missed = true; missed++; }`",
		"missed":             "line 5: `if (dz < -20) { st.missed = true; missed++; }`",
		"v":                  "line 1: `let v = 0, served = 0;`",
		"stations.length":    "line 2: `const stations = [];`; line 3: `stations.push({ z: -95, missed: false });`",
		"stations[2]":        "line 2: `const stations = [];`; line 3: `stations.push({ z: -95, missed: false });`",
		"train.position.z":   "line 7: `train.position.z -= v * dt;`; line 9: `train.position.set(0, 0, 0);`",
		"s.train.position.z": "line 7: `train.position.z -= v * dt;`; line 9: `train.position.set(0, 0, 0);`",
		"count":              "line 11: `++count;`",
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
