package main

// Remus tries it out (twins.go). Reading alone, he misses what matters most: in the first real game (Dec 23 2026) a
// caught crate never landed on the forks, nothing threw, and three minutes of thinking over its code gave the width of
// the forks instead. Asked for checks of what the person had asked for, the same model wrote eight in half a minute,
// without thinking, and one of them was that very thing.
//
// So for a page that runs code, and for a Python script, he writes a few short checks. Chimera runs each one, on a page
// loaded afresh in its hidden browser or beside the script in its sandbox, and what comes out wrong goes back to Romulus
// with the check that found it, who may find the check wrong. After every change the same checks run again, which costs
// no model anything, so a change that breaks what worked is seen at once.

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	twinChecksMost = 10    // checks he may write,
	twinChecksRoom = 6_144 // in this many tokens
	twinNames      = 40    // of the page's own names, that many are told for them
	twinChecksDo   = 3     // with this many that ran nobody needs to read it through as well
	twinCheckSecs  = 10    // seconds a check may take on a page, and
	twinCheckPy    = 2     // beside a script
	twinDeadSecs   = 4     // and once more with the keys dead: one that waits longer for something then doesn't come out right anyway
	twinCheckShow  = 1_100 // characters of a check that go to Romulus
	twinTryAtOnce  = 6     // hidden browsers at work on them at a time (a 3D game still had its 60 pictures a second with 7)
)

// twinTryTime is how long all of a page's checks may take (a variable, for tests).
var twinTryTime = 100 * time.Second

// twinCheck is one of his checks, and how it went.
type twinCheck struct {
	Name string `json:"name"`
	Code string `json:"code,omitempty"`
	OK   bool   `json:"ok,omitempty"`
	Said string `json:"said,omitempty"` // what came out wrong,
	Was  string `json:"was,omitempty"`  // and what the things it names held just then,
	Its  string `json:"its,omitempty"`  // and the page's own variables
	// First is what those did in the page's first second, before anybody did anything. The same for all of a page's checks.
	First string `json:"-"`
	Cant  bool   `json:"cant,omitempty"` // it couldn't be made: it's wrong itself, or can't reach what it's about
	// Broke: it came out right the time before.
	Broke bool `json:"-"`
	// Why: what he saw when he looked again at one that came out wrong (twins_doubt.go). Saw is what the things held that he
	// asked to see in it: their names, and what each held as it began and when it went wrong. He has put it right anew
	// times, and asked to see something looks times.
	Why         string     `json:"-"`
	Saw         [][]string `json:"saw,omitempty"`
	anew, looks int
	note        string      // what he's told of it besides
	hollow      bool        // it comes out right when nothing is pressed in it, too
	like        []twinCheck // of those that came out right, the ones that go by the same thing (alike)
	got         int         // of the things it wants, one after the other, that many were so
	// InWay is what kept from happening what it wanted to see (twins_why.go), and of the condition that wasn't so.
	InWay string `json:"-"`
	of    string
	fair  *twinCheck // as he had put it right: that came out right, and no longer looks at what had come out wrong (droppedPart)
	told  string     // what he had written about it as he asked to see something
}

// twinHead begins every question about a piece of work: what was asked for, and the code. It's the same each time, so a
// model that keeps what it has read goes through the code once, and through a few lines from then on.
func twinHead(p twinPiece, asked string) string {
	return "Someone asked for the " + map[bool]string{true: "page", false: "code"}[p.page] + " below in these words:\n\n\"\"\"\n" + askedShort(asked) + "\n\"\"\"" + filesShown(p.files) + "\n\n"
}

const twinPageChecks = `You didn't write it: you try it out. Write checks that use the page the way it was asked for and look at what comes of it. They are run in a real browser, each on a page loaded afresh, a second after it has loaded. If it opens with a start screen, Chimera has pressed its button by then, so a game is running as your check begins.

Answer with one ` + "```js" + ` block and nothing else, at most 6 checks, each like these two:

check("a star that falls into the basket counts and stays in it", async (T) => {
  const was = score;
  basket.x = 200;
  stars.length = 0;
  stars.push({ x: basket.x + 20, y: basket.y - 60, vy: 90 }); // right above it, made the way the page makes its own
  await T.until(() => stars.length === 0, 4000);
  T.assert(score === was + 1 && basket.held.length === 1, "one fell in: the score went from " + was + " to " + score + ", and the basket holds " + basket.held.length);
});

check("P stops everything, and P goes on", async (T) => {
  const move = async () => { const was = basket.x; T.down("ArrowRight"); await T.wait(300); T.up("ArrowRight"); return basket.x - was; };
  const before = await move();
  await T.key("p");
  const paused = await move();
  await T.key("p");
  const after = await move();
  T.assert(before > 0 && paused === 0 && after > 0, "it moved by " + before + ", paused by " + paused + ", and then by " + after);
});

- await T.key(k) presses a key and lets it go, T.down(k) and T.up(k) hold one ("ArrowLeft", "a", "Space", "Alt+ArrowDown"). await T.type(css, words) fills in a field, await T.click(css) clicks an element, await T.drag(css, css) drags one onto another, await T.tap(x, y) taps there, await T.wait(ms) lets time pass, await T.until(() => condition, ms) waits until something is so. T.assert(ok, words) says what was wrong, with the numbers.
- The variables and functions of the page's script (score, stars and basket above) can be read and set by their names. localStorage works, and is empty as each check begins.
- A check takes 10 seconds at most, so set things up rather than play: put the one thing it's about where the rule matters, and what it meets there too, by the numbers in the page's own code. Leave nothing to chance: what the page places at random you place yourself. Then let the page's own code run, and look.
- What the page itself has set since your check began, a pause after a hit, a lock, you never set back by hand. Wait until the page has let it run out: await T.until(() => pause <= 0). A ghost that could touch only once had passed for one that takes all three lives that way.
- One thing in each check, in a few lines: one that goes through everything says nothing of what is wrong. First of all what the page is for: that what is caught, typed, bought or hit really gets where it should and counts. Then the other things that were asked for, one each.
- Two keys that belong together (left and right, up and down) go into one check, each from the same beginning, and each is held against that beginning: one makes it more, the other less. Held only against each other, two that both turn left by 0.74 and 0.72 look like opposites.
- Check what comes out, not how it's written or how it looks. Compare (more, fewer, the same as before) unless the exact number was asked for.
- Take from the code how things are named, placed and set up. What should come of it you take from what was asked for, worked out by yourself: the code may have it wrong, and that's what the checks are for. One that's wrong itself sends the writer the wrong way, so leave out what you can't be sure of.`

const twinScriptChecks = `You didn't write it: you try it out. Write checks that use it the way it was asked for and look at what comes back. They are run with Python beside the code, once it has run to its end.

Answer with one ` + "```python" + ` block and nothing else, 5 to 10 checks, like these two:

def check_examples():
    "the examples in the request"
    for text, want in [("2 days", 172800), ("90 s", 90)]:
        got = seconds(text)
        assert got == want, f"{text!r} gave {got!r}, not {want}"

def check_nonsense():
    "it refuses what isn't a duration"
    assert raises(ValueError, seconds, "banana")

- The code's own functions and variables are there by their names. raises(ValueError, seconds, "nonsense") checks that a call raises that error, and printed is all that the code printed.
- The examples in the request go first, all of them in one check. Then one check for each other thing that was asked for. Then at least three for what the request doesn't spell out and people will do all the same: the other ways to write the same thing, nothing, one or very many of something, the first and the last, and what has to be refused.
- Work out what should come back by yourself, from what was asked for, and never from what the code does: it may have it wrong, and that's what the checks are for. A check that's wrong itself sends the writer the wrong way, so leave out what you can't be sure of.`

var (
	jsCheckRe = regexp.MustCompile(`(?m)\bcheck\(\s*["'` + "`" + `]`)
	pyCheckRe = regexp.MustCompile(`(?m)^(?:async )?def (check\w*)\(\s*\)\s*(?:->[^:\n]*)?:`)
)

// checksIn is the checks in Remus's answer ("": none). He may write them out with no fence round them.
func checksIn(answer string, page bool) string {
	re := pyCheckRe
	if page {
		re = jsCheckRe
	}
	best := ""
	for _, b := range codeBlocks(answer) {
		if len(b.Body) > len(best) && re.MatchString(b.Body) {
			best = b.Body
		}
	}
	if best == "" && !strings.Contains(answer, "```") && re.MatchString(answer) {
		best = answer
	}
	return strings.TrimSpace(best)
}

// twinPromises is what he's asked before he sees a page: what must be so, from the person's words alone. With the code
// before him he tests what it does: where a game lost the night with the fourth wreck instead of the third, his check
// was called "losing four ships ends the night", and it came out right (Dec 26 2026).
const twinPromises = `You're going to try out a page that was made for someone. You haven't seen it yet. They had asked for it in these words:

"""
%s
"""

Before you see it, write down what must be so when it does what they asked for: 8 lines at most, one thing in each, that a person would notice when it's wrong, with what exactly comes of it, by those words: how many, which way, what ends it. For another page they were:

- all twelve stars in the basket win the game, and eleven don't
- the third star that falls past the basket loses it: not the second, not the fourth
- the right arrow moves the basket to the right, and the left arrow to the left
- a star that falls into the basket counts one, and stays in it
- a new game begins with no points and three lives

First, of a game, how it's won and how it's lost. Then what one can do there, each thing in a line of its own: "I can walk, jump, dig and build" makes four lines. Only what the words ask for, and what goes without saying. What they leave open you leave open: what a touched wall does, how fast it all goes. What's only to be seen or heard (rain, a night sky, a glow) gets no line. No page and no code: only these lines, and not a word besides.`

// twinPromised is what the checks are asked for with then.
const twinPromised = `

Before you saw it, you wrote down what must be so:

%s

Write one check for each of these lines, in this order, as far as it can be checked. It has to come out wrong when its line isn't so, any part of it: where the line says that a ship turns away and counts as saved, it looks at where the ship goes and at the count, both, never at one or the other (||). Where the line gives a number, it brings about just that many: where the fifth crate fills the truck, it loads five and looks, and no sixth to be safe. Where the code does something else than a line says, the line is right and the code is wrong: write the check by the line.`

// promisesIn are the lines of his answer, eight at most ("": none). The dashes are left out now and then, and the ends of
// the lines too: then each sentence is one.
func promisesIn(answer string) string {
	answer, _, _ = strings.Cut(answer, "```") // one wrote the lines and then a page
	for i, re := range []*regexp.Regexp{promiseRe, barePromiseRe, barePromiseRe} {
		if i == 2 {
			answer = promiseEndRe.ReplaceAllString(answer, "$1\n$2")
		}
		var lines []string
		for _, l := range strings.Split(answer, "\n") {
			if m := re.FindStringSubmatch(l); m != nil && len(lines) < 8 && !promiseTalkRe.MatchString(m[1]) {
				lines = append(lines, "- "+strings.TrimSpace(m[1]))
			}
		}
		if len(lines) > 1 {
			return strings.Join(lines, "\n")
		}
	}
	return ""
}

var (
	promiseRe     = regexp.MustCompile(`^\s*(?:[-*•]|\d{1,2}[.)])\s+(\S.{8,300})$`)
	barePromiseRe = regexp.MustCompile(`^\s*([A-Za-z].{10,300}[^:\s])\s*$`)
	promiseEndRe  = regexp.MustCompile(`([a-z0-9)][.;])\s+([A-Z])`)
	promiseTalkRe = regexp.MustCompile(`(?i)^(?:let me|let's|I'll|I will|I need to|I'm going to|looking at|okay|ok|sure)\b`)
)

// twinChecksAsk is how he's asked for them. promises are what he wrote down before ("": nothing).
func twinChecksAsk(p twinPiece, asked, near, promises string) string {
	task := twinScriptChecks
	if p.page {
		task = twinPageChecks
	}
	if promises != "" {
		task = strings.Replace(task, "at most 6 checks, each like these two:", "one check for each line at the end of this, 8 at most, each like these two:", 1) + fmt.Sprintf(twinPromised, promises)
	}
	if near != "" {
		task += "\n\n" + near
	}
	if p.page {
		task += namesToGoBy(p)
	}
	return twinHead(p, asked) + task + twinBlockOnly
}

// namesToGoBy tells him which of the page's own variables and functions his checks can go by. It was one of the rules, and
// a model wrote "we can't access rocks or positions from outside the module" into eight checks of a boat, which then only
// looked whether there was a clock on the screen: all eight came out right, and the game can't be won (Dec 26 2026).
func namesToGoBy(p twinPiece) string {
	var first, then, last, all []string
	for _, f := range p.files {
		for _, n := range ownNames(f.Text) {
			switch n[1] {
			case "let", "var":
				first = append(first, n[0])
			case "const":
				then = append(then, n[0])
			default:
				last = append(last, n[0]+"()")
			}
		}
	}
	for _, n := range slices.Concat(first, then, last) {
		if n = "`" + n + "`"; !slices.Contains(all, n) && len(all) < twinNames {
			all = append(all, n)
		}
	}
	if len(all) == 0 {
		return ""
	}
	return "\n\nYour checks run inside the page's own script, in its module too. What it makes outside its functions is there for them by its name, to read and to set, without window in front: " + strings.Join(all, ", ") +
		". So a check can bring about the very thing it's about, and look at what came of it. One that only finds that there's something on the screen has tried nothing."
}

// twinBlockOnly stands last: he'd write his way through all the code first.
const twinBlockOnly = "\n\nNow the block with the checks, and not a word before it."

// twinTriable is what of a reply can be tried out: its page, when that's one to test, or its Python script.
func twinTriable(content string, p twinPiece) (text string, page bool) {
	if html, ok := pageInReply(content); ok {
		if p.page {
			return html, true
		}
		return "", false
	}
	if kind, script, why := pickScript(map[string]bool{"code": true, "general": true}, content); kind == "run_python" && why == "" && len(p.files) > 0 {
		return script, false
	}
	return "", false
}

// twinNoChecks asks for them again when what he answered holds none.
const twinNoChecks = "\n\n[Chimera: this is what you answered, and there isn't a check in it. Give the block with the checks now, from what you had worked out.]\n\n"

// twinTries runs checks (code), those want takes by their names (nil: all), and says why when it can't.
type twinTries func(ctx context.Context, code string, want func(name string) bool) (list []twinCheck, why string)

// tries has Remus try a piece out. He writes his checks the first time (once asks him), and Chimera runs them every time
// (run). wrong are those that came out wrong. ok is false when it can't be tried out, so it's to be read.
func (t *twins) tries(ctx context.Context, p twinPiece, once twinOnce, run twinTries) (wrong []twinCheck, ok bool) {
	if t.noTry {
		return nil, false
	}
	t.turn = time.Now()
	begin := func(ctx context.Context, code string, want func(name string) bool) ([]twinCheck, string) {
		return run(context.WithValue(ctx, deadToo{}, true), code, want)
	}
	var list []twinCheck
	why := ""
	if t.checks == "" {
		t.doing("writes", "Remus is writing checks of what you asked for…")
		promises := t.promises(ctx, p, once)
		ask := twinChecksAsk(p, t.asked, t.near, promises)
		for try := range 2 { // one more go when what he wrote holds no checks, or they don't run
			said, no := t.answer(ctx, once, ask, twinChecksRoom)
			code := checksIn(said, p.page)
			if no || code == "" && try > 0 {
				t.noTry = true
				return nil, false
			}
			if code == "" { // he looked the work over, said what he saw, and left it at that
				ask = twinChecksAsk(p, t.asked, t.near, promises) + twinNoChecks + outBlock(said, twinSays*3)
				continue
			}
			t.doing("tries", "Trying it out with his checks…")
			if list, why = begin(ctx, code, nil); why == "" {
				t.checks = code
				list = t.unstuck(ctx, p, once, begin, list)
				list = t.more(ctx, p, once, begin, list, promises)
				list = t.emptied(ctx, p, once, run, list)
				break
			}
			ask = twinChecksAsk(p, t.asked, t.near, promises) + "\n\n[Chimera: these are the checks you wrote, and they can't be run. " + sentence(capFirst(why)) + " Give the whole block again with that put right, and nothing else.]\n\n" + outBlock(code, twinChecksRoom*3)
		}
	} else {
		t.doing("tries", "Trying it out again with Remus's checks…")
		list, why = run(ctx, t.checks, t.wanted)
	}
	var right []string
	var late, took []twinCheck // right after all, mostly once he had put a mistake of his own right, and taken back (twins_doubt.go)
	var fine, gone []twinCheck // right at once, and never run to their end
	was := t.went
	t.went = map[string]bool{}
	for _, c := range list {
		switch {
		case c.Cant:
			gone = append(gone, c)
			t.went[c.Name] = false
		default:
			t.went[c.Name] = c.OK
			if c.OK {
				right = append(right, c.Name)
				fine = append(fine, c)
				continue
			}
			c.Broke = was[c.Name]
			wrong = append(wrong, c)
		}
	}
	if len(wrong) > 0 && ctx.Err() == nil {
		if fixed := t.inVain(wrong); fixed != "" {
			for i, c := range wrong {
				delete(t.sure, c.key())
				wrong[i].note = "You had looked at this one, and it was the " + map[bool]string{true: "page", false: "code"}[p.page] + ". That has been changed since, by whoever wrote it, who says: “" + sentence(shortLine(fixed, 400)) + "” What you see here is how it is now, and it comes out wrong all the same. So the check may be wrong as well"
			}
		}
		for i := range wrong {
			wrong[i].like = wrong[i].alike(fine)
		}
		wrong, late, took = t.doubts(ctx, p, once, run, wrong, p.page)
	}
	if less := t.lesser(ctx, p, once, begin, append(slices.Clone(gone), took...), slices.Concat(fine, late, wrong)); len(less) > 0 {
		var ill []twinCheck
		for _, c := range less {
			switch {
			case c.Cant || c.hollow && !stillRe.MatchString(c.Name): // that says nothing either: enough of it
				t.off[c.Name] = true
			case c.OK:
				late = append(late, c)
			default:
				c.like = c.alike(fine)
				ill = append(ill, c)
			}
		}
		if len(ill) > 0 && ctx.Err() == nil {
			w, l, k := t.doubts(ctx, p, once, run, ill, p.page)
			wrong, late, took = append(wrong, w...), append(late, l...), append(took, k...)
		}
		tried := func(c twinCheck) bool {
			is := func(x twinCheck) bool { return x.Name == c.Name }
			return slices.ContainsFunc(wrong, is) || slices.ContainsFunc(late, is)
		}
		took, gone = slices.DeleteFunc(took, tried), slices.DeleteFunc(gone, tried) // (their lines are tried out after all)
	}
	own := 0
	for _, c := range late {
		t.went[c.Name] = true
		if right = append(right, c.Name); c.anew > 0 {
			own++
		}
	}
	if t.tried = len(right) + len(wrong); t.tried == 0 || ctx.Err() != nil { // nothing that says anything
		t.noTry = true
		return nil, false
	}
	x := t.add("tries", checkFinds(wrong), len(gone))
	x.Right, x.Own = right, own
	for _, c := range took {
		x.Took = append(x.Took, c.Name)
	}
	return wrong, true
}

// unstuck has him put right, once and all together, those of his checks that couldn't be run at all: of eight checks of a
// boat five went by a name he had only made in the first of them, and what they'd have found nobody would have heard.
func (t *twins) unstuck(ctx context.Context, p twinPiece, once twinOnce, run twinTries, list []twinCheck) []twinCheck {
	var b strings.Builder
	names, known := map[string]bool{}, map[string]bool{}
	lang := map[bool]string{true: "js", false: "python"}[p.page]
	for _, c := range list {
		if known[c.Name] = true; !c.Cant || twinTooLateRe.MatchString(c.Said) {
			continue
		}
		names[c.Name] = true
		b.WriteString(fmt.Sprintf("\n\n%d. %s", len(names), c.Name) + codeShown(c.Code, lang) + "\nIt stopped on: " + sentence(c.Said))
	}
	if len(names) == 0 || ctx.Err() != nil {
		return list
	}
	t.doing("writes", "Remus is putting right the checks that couldn't be run…")
	ask := twinHead(p, t.asked) + "You wrote checks for it, and " + map[bool]string{true: "this one", false: "these"}[len(names) == 1] + " couldn't be run:" + b.String()
	if p.page {
		ask += namesToGoBy(p)
	}
	ask += "\n\nGive " + map[bool]string{true: "it", false: "each of them"}[len(names) == 1] + " anew under the same name, whole, so that it can be run and tests the same thing. Each stands alone: what one makes isn't there in another. One ```" + lang + " block, and not a word besides."
	return t.added(ctx, p, once, run, list, ask, func(name string) bool { return names[name] || !known[name] })
}

// more has him write the checks that are missing when there are too few of a page to say anything: one of a balloon's game
// looked at its start screen, and that was all. Then he read the code instead, and found five faults that weren't any.
func (t *twins) more(ctx context.Context, p twinPiece, once twinOnce, run twinTries, list []twinCheck, promises string) []twinCheck {
	known, ran := map[string]bool{}, 0
	for _, c := range list {
		if known[c.Name] = true; !c.Cant {
			ran++
		}
	}
	if !p.page || ran >= twinChecksDo || promises != "" && strings.Count(promises, "\n")+1 <= len(list) || ctx.Err() != nil {
		return list
	}
	t.doing("writes", "Remus is writing more checks…")
	ask := twinChecksAsk(p, t.asked, t.near, promises) + "\n\n[Chimera: this is what you wrote, and it tries out next to nothing of what they asked for. Give the checks for all the rest now, one for each thing, and leave out what's here.]\n\n" + outBlock(t.checks, twinSays*3)
	return t.added(ctx, p, once, run, list, ask, func(name string) bool { return !known[name] })
}

// emptied has him write those anew that come out right with the keys dead, too: "placing a block" was right when there was
// one there or anywhere near, and the ground is always near. Of 64 that pressed something and came out right 12 were such,
// and they had let two of the faults through that were put into games to be found (Dec 26 2026).
func (t *twins) emptied(ctx context.Context, p twinPiece, once twinOnce, run twinTries, list []twinCheck) []twinCheck {
	var b strings.Builder
	names := map[string]bool{}
	for _, c := range list {
		if c.hollow && !stillRe.MatchString(c.Name) {
			names[c.Name] = true
			b.WriteString(fmt.Sprintf("\n\n%d. %s", len(names), c.Name) + codeShown(c.Code, "js"))
		}
	}
	if len(names) == 0 || ctx.Err() != nil {
		return list
	}
	t.doing("writes", "Remus is writing the checks anew that prove nothing yet…")
	return t.added(ctx, p, once, run, list, twinHead(p, t.asked)+fmt.Sprintf(twinEmpty, b.String()), func(name string) bool { return names[name] })
}

// stillRe is a check of something that doesn't happen: with nothing pressed it doesn't, and that's no news.
var stillRe = regexp.MustCompile(`(?i)\b(?:stop|pause|keep|stay|remain|prevent|ignore)(?:s|d|ed|ped|ping|ing)?\b|\bblocked\b|\bblocks (?:me|you|it|the)\b|\b(?:no|not|never|nothing|none|without|only|cannot)\b|n't\b`)

// lesser has him write smaller checks for the lines that are left without one: he had taken theirs back, or what he put in
// its place couldn't be run, or it never came to its end. 30 of 70 games had passed for good with such a line in them, and
// mostly it was what the game is about. In a crypt his check had fought its way through two of the three waves when its
// ten seconds were over, and so nobody heard that the door behind the third lets no one out (Dec 26 2026).
func (t *twins) lesser(ctx context.Context, p twinPiece, once twinOnce, run twinTries, gone, stay []twinCheck) (list []twinCheck) {
	if t.less == nil {
		t.less = map[string]bool{}
	}
	var b strings.Builder
	names := map[string]bool{}
	for _, c := range gone {
		if !t.less[c.Name] {
			t.less[c.Name], names[c.Name] = true, true
			b.WriteString(fmt.Sprintf("\n\n%d. %s", len(names), c.Name) + codeShown(c.Code, "js") + "\nWhat became of it: " + sentence(c.Said))
		}
	}
	if len(names) == 0 || !p.page || ctx.Err() != nil || time.Since(t.began) > twinTime/2 {
		return nil
	}
	t.knows()
	t.doing("writes", "Remus is writing smaller checks for what's still untried…")
	had := t.checks
	list = t.added(ctx, p, once, run, stay, twinHead(p, t.asked)+fmt.Sprintf(twinLesser, b.String()), func(name string) bool { return names[name] || !t.known[name] })
	list = slices.DeleteFunc(slices.Clone(list), func(c twinCheck) bool { return t.known[c.Name] && !names[c.Name] })
	if t.checks != had { // those take the place of the ones that came to nothing
		for name := range names {
			t.off[name] = true
		}
		for _, c := range list {
			delete(t.off, c.Name)
			t.known[c.Name] = true
		}
	}
	return list
}

const twinLesser = `You wrote checks for it, and these came to nothing: they were wrong themselves, or never got to their end. So nobody knows yet whether the page does what their lines say:%s

Write a smaller check for each, by the shortest way to the one thing in it that counts most. That's mostly just what it came out wrong at, since nobody has answered that yet. A check has 10 seconds in all, so it doesn't play its way there: it begins right before the end of it, with everything the way the page itself has it by then. The last skeleton of the last wave stands before the player with one hit left. Nine of ten crates are counted, and the boat lies beside the tenth. The door is open, and the player two steps from it. Then it does the one thing that's left, as the person would, gives the page a second or two, and looks at what came of it. Where a line holds two such things (when the last one falls the door opens, and whoever walks through it has won), that's two checks, each with a name of its own. Read in the page's code what it goes by at that very place, all of it, and set up just that. Leave a line out when they never asked for it. One ` + "```js" + ` block, each check whole as check("its name", async (T) => { … }), and not a word besides.`

const twinEmpty = `You wrote checks for it, and these came out right. But they come out right just the same when nobody does anything: Chimera ran them once more with every key, click and touch in them left out. So they don't show that it works:%s

Where the line is about something that a person brings about, write that check anew under the same name, whole. It has to come out wrong when nothing is pressed, so look at the very thing that should change, before it and after it, and leave out what would let anything through ("or some other one nearby"). Leave out those where it really goes by itself, a clock that runs. One ` + "```js" + ` block, and not a word besides.`

// codeShown is a check's code as he's shown it.
func codeShown(code, lang string) string {
	if len(code) > doubtShows {
		code = strings.ToValidUTF8(code[:doubtShows], "") + "\n…"
	}
	f := tickFence(code)
	return "\n" + f + lang + "\n" + code + "\n" + f
}

// written is a page's check as it's written down.
func (c twinCheck) written() string {
	name, _ := json.Marshal(c.Name)
	return "check(" + string(name) + ", " + c.Code + ");"
}

// added asks him for checks and runs those that takes takes. The last of a name is the one that counts.
func (t *twins) added(ctx context.Context, p twinPiece, once twinOnce, run twinTries, list []twinCheck, ask string, takes func(name string) bool) []twinCheck {
	said, no := t.answer(ctx, once, ask, twinChecksRoom)
	code := checksIn(said, p.page)
	if no || code == "" {
		return list
	}
	t.doing("tries", "Trying those out…")
	more, why := run(ctx, t.checks+"\n\n"+code, func(name string) bool { // (not the ones he had been asked for and left out)
		return takes(name) && (strings.Contains(code, name) || !strings.Contains(t.checks, name))
	})
	if why != "" {
		return list
	}
	t.checks += "\n\n" + code
	for _, c := range list { // one that he gives once more unasked stays as it was
		if p.page && !takes(c.Name) && strings.Contains(code, c.Name) {
			t.checks += "\n\n" + c.written()
		}
	}
	for _, c := range more {
		if i := slices.IndexFunc(list, func(was twinCheck) bool { return was.Name == c.Name }); i >= 0 {
			list[i] = c
		} else {
			list = append(list, c)
		}
	}
	return list
}

// twinTooLateRe is what's said of a check that ran, and couldn't come to its end.
var twinTooLateRe = regexp.MustCompile(`it wasn't done after \d+ seconds|loads itself again there`)

// promises has him write down what must be so on a page before he sees it ("": he didn't, or it's a script, where the
// examples in the request say as much).
func (t *twins) promises(ctx context.Context, p twinPiece, once twinOnce) string {
	if !p.page {
		return ""
	}
	ask := fmt.Sprintf(twinPromises, askedShort(t.asked))
	for range 2 { // (one said he'd wait for the page to appear, and left it at that)
		said, no := t.answer(ctx, once, ask, 1_024)
		if lines := promisesIn(said); no || lines != "" {
			return lines
		}
		ask = fmt.Sprintf(twinPromises, askedShort(t.asked)) + twinNoLines + outBlock(said, twinSays)
	}
	return ""
}

// twinNoLines asks for those lines again.
const twinNoLines = "\n\n[Chimera: this is what you answered, and there's none of those lines in it. There's nothing to look at yet and nothing to wait for: you're shown the page after this. Write the lines now, by their words alone, and begin with the first.]\n\n"

// answer is what he says to something, all of it; no when he couldn't be asked.
func (t *twins) answer(ctx context.Context, once twinOnce, ask string, room int) (said string, no bool) {
	var b strings.Builder
	n, _, why := once(ctx, ask, twinAtOnce, room, func(ev genEvent) {
		if ev.Type == "requeued" || ev.Type == "replay" {
			b.Reset()
		}
		b.WriteString(ev.Content)
	})
	t.work.Tokens += n
	return b.String(), why != "" || ctx.Err() != nil
}

// checkFinds is checks that came out wrong, as the finds they are.
func checkFinds(wrong []twinCheck) (finds []twinFind) {
	for _, c := range wrong {
		finds = append(finds, twinFind{Wrong: strings.TrimRight(strings.ReplaceAll(c.Name, ": ", ", "), ".:") + ": " + c.Said})
	}
	return finds
}

// checkOf is which check such a find is of: what it said has numbers in it, which move without anything getting better.
func checkOf(f twinFind) string {
	name, _, _ := strings.Cut(f.Wrong, ": ")
	return name
}

// itsSaid comes before what the page's own variables did in a check that came out wrong.
const itsSaid = "\nThe page's own variables, from when the check began to just then: "

// triedWhat is what Romulus is told of the checks that came out wrong, and triedAsk what he's to do about them.
func triedWhat(wrong []twinCheck, ran int, page bool) string {
	var b strings.Builder
	work, lang := "code", "python"
	if page {
		work, lang = "page", "js"
	}
	fmt.Fprintf(&b, "Remus, who didn't write it, tried your %s out with checks of what was asked for, and Chimera ran them for real, on the %s just as it stands in your answer%s. ", work, work,
		map[bool]string{true: ", each on one loaded afresh and past its start screen"}[page])
	if right := ran - len(wrong); right > 0 {
		fmt.Fprintf(&b, "%d of %d came out right. ", right, ran)
	}
	b.WriteString(map[bool]string{true: "This one didn't:", false: "These didn't:"}[len(wrong) == 1])
	for i, c := range wrong {
		fmt.Fprintf(&b, "\n\n%d. %s\nIt came out wrong: %s", i+1, c.Name, sentence(c.Said))
		if c.Broke {
			b.WriteString(" It had come out right before your last change.")
		}
		if c.Was != "" {
			b.WriteString("\nJust then: " + c.Was)
		}
		if c.Its != "" {
			b.WriteString(itsSaid + c.Its)
		}
		b.WriteString(inWaySaid(c))
		if c.Why != "" {
			b.WriteString("\nWhat he saw when he followed it through your " + work + ": " + sentence(c.Why))
		}
		if c.Code != "" && i < 5 {
			code := c.Code
			if len(code) > twinCheckShow {
				code = strings.ToValidUTF8(code[:twinCheckShow], "") + "\n…"
			}
			f := tickFence(code)
			b.WriteString("\n" + f + lang + "\n" + code + "\n" + f)
		}
	}
	return b.String()
}

// mostWrong says whether so many came out wrong that it's hardly the checks.
func mostWrong(wrong, ran int) bool { return wrong >= 3 && wrong*2 >= ran }

// allSure says whether he has looked again at every one of them and still finds the work wrong.
func allSure(wrong []twinCheck) bool {
	return len(wrong) > 0 && !slices.ContainsFunc(wrong, func(c twinCheck) bool { return c.Why == "" })
}

// triedAsk is what he's to do about them; most: it's most of them; sure: Remus has looked at them again (allSure). mend:
// he may put a check right too, and it runs again as he leaves it, so what he says of a check is tried rather than
// believed: in half a minute's look he calls a right one wrong as easily.
func triedAsk(page, mend, most, sure bool) string {
	work := map[bool]string{true: "page", false: "code"}[page]
	s := "Where only a few come out wrong, about every second one is wrong itself: it sets something up wrongly, looks in the wrong place or expects the wrong number. "
	switch {
	case sure:
		s = "He has left out the checks that were wrong themselves. About the cause he can be mistaken all the same. "
	case most:
		s = "When so many come out wrong there's mostly one cause, and it's in the WORK: look for that first. A check can be wrong itself too. "
	}
	s += "So follow each one through your code first, and go by what was asked for, not by the check. " +
		"Where the WORK does it wrong, put that right, with as few changes as that takes; what came out right must go on doing so. "
	if mend {
		s += "Where the check is wrong, never bend the WORK to it: put the check right instead, with an edit to its own lines, so that it tests the same thing rightly. It runs again as you leave it."
	} else {
		s += "Where the check is wrong, leave the WORK as it is: never bend it to a check."
	}
	return strings.ReplaceAll(s, "WORK", work)
}

// checksMended is his checks with what an answer of Romulus's changes in them: its edits that fit there and nowhere in
// the work, or checks he wrote out anew. Those take the place of the ones of the same name, or, when he gives only what a
// check does, of the ones he was shown (wrong), by the number he gives or in their order.
func checksMended(checks, work, answer string, page bool, wrong []twinCheck) (string, bool) {
	was := checks
	edits, _ := parsePageEdits(answer)
	for _, e := range edits {
		if r := editPage(work, []pageEdit{e}); r.Applied > 0 && len(r.Misses) == 0 {
			continue
		}
		for _, e := range []pageEdit{e, checkEdit(e)} {
			if r := editPage(checks, []pageEdit{e}); r.Applied > 0 && len(r.Misses) == 0 {
				checks = r.Page
				break
			}
		}
	}
	rest := strings.ReplaceAll(pageEditRe.ReplaceAllString(evenMarks(strings.ReplaceAll(answer, "\r\n", "\n")), ""), "\r", "")
	if anew := checksIn(rest, page); anew != "" && !strings.Contains(was, anew) {
		return checks + "\n\n" + anew, true
	}
	next, from := 0, 0
	for _, b := range codeBlocks(rest) {
		body := strings.TrimSpace(b.Body)
		if !page || !checkBodyRe.MatchString(body) {
			continue
		}
		at := next
		if i := strings.Index(rest[from:], body); i >= 0 { // the last number in the words before it
			if ms := checkNumberRe.FindAllStringSubmatch(rest[from:from+i], -1); ms != nil {
				at, _ = strconv.Atoi(ms[len(ms)-1][1])
				at--
			}
			from += i + len(body)
		}
		if next = at + 1; at >= 0 && at < len(wrong) && wrong[at].Code != "" {
			checks = strings.Replace(checks, wrong[at].Code, body, 1)
		}
	}
	return checks, checks != was
}

var (
	checkBodyRe   = regexp.MustCompile(`(?s)^(?:async\s*)?(?:\(\s*T?\s*\)|T)\s*=>\s*\{.*\}$`)
	checkNumberRe = regexp.MustCompile(`(?mi)(?:\bcheck\s*#?|^\W*)(\d)\b`)
)

// checkEdit is an edit of a whole check as he was shown it, for the checks as they're written: without the fence round it,
// and without the function's first line and last bracket, which stand in a call there.
func checkEdit(e pageEdit) pageEdit {
	lines := func(s string) []string {
		return slices.DeleteFunc(strings.Split(s, "\n"), func(l string) bool { return strings.HasPrefix(strings.TrimSpace(l), "```") })
	}
	find, repl := blankTrimmed(lines(e.Find)), blankTrimmed(lines(e.Replace))
	if len(find) > 2 && len(repl) > 2 && checkHeadRe.MatchString(find[0]) && checkHeadRe.MatchString(repl[0]) {
		find, repl = find[1:], repl[1:]
		if a, b := len(find)-1, len(repl)-1; strings.TrimSpace(find[a]) == "}" && strings.TrimSpace(repl[b]) == "}" {
			find, repl = find[:a], repl[:b]
		}
	}
	e.Find, e.Replace = strings.Join(find, "\n"), strings.Join(repl, "\n")
	return e
}

var checkHeadRe = regexp.MustCompile(`^\s*(?:async\s*)?(?:\(\s*T?\s*\)|T)\s*=>\s*\{\s*$`)

// ---------- on a page ----------

var (
	inlineScriptRe = regexp.MustCompile(`(?is)(<script\b([^>]*)>)(.*?)(</script\s*>)`)
	wrapEndRe      = regexp.MustCompile(`\}\s*\)?\s*(?:\(\s*\)\s*\)?|\))?\s*;?\s*$`)
)

// openNames lets a check reach the names in a page's script where they're inside a module, or a function that wraps it
// all: as it ends, the script leaves a way to run code among them. The names of an ordinary script are there anyway.
func openNames(html string) string {
	const way = `;(globalThis.__chimeraIn=globalThis.__chimeraIn||[]).push([%d,(c)=>eval(c)]);`
	return inlineScriptRe.ReplaceAllStringFunc(html, func(s string) string {
		m := inlineScriptRe.FindStringSubmatch(s)
		attrs, body := m[2], m[3]
		if scriptSrcRe.MatchString(attrs) || strings.TrimSpace(body) == "" {
			return s
		}
		typ := ""
		if t := scriptTypeRe.FindStringSubmatch(attrs); t != nil {
			typ = strings.ToLower(t[1])
		}
		add := fmt.Sprintf(way, len(body))
		switch {
		case typ == "module":
			body = strings.TrimRight(body, " \t\r\n") + "\n" + add + "\n"
		case typ != "" && !strings.Contains(typ, "javascript"):
			return s
		default:
			at := wrapEndRe.FindStringIndex(body)
			if at == nil || !wrapsAll(body) {
				return s
			}
			body = body[:at[0]] + "\n" + add + "\n" + body[at[0]:]
		}
		return m[1] + body + m[4]
	})
}

// ownNames are the names a page's own scripts make outside their functions, each with how (let, const, function …), as far
// as they can be told from the text: the declarations that stand furthest to the left, where one line may make several and
// one of them may go on over many. His checks can read and set these, inside a module too.
func ownNames(html string) (names [][2]string) {
	for _, m := range inlineScriptRe.FindAllStringSubmatch(html, -1) {
		if t := scriptTypeRe.FindStringSubmatch(m[2]); scriptSrcRe.MatchString(m[2]) || t != nil && t[1] != "" && !strings.EqualFold(t[1], "module") && !strings.Contains(strings.ToLower(t[1]), "javascript") {
			continue
		}
		code := blankScript(m[3])
		all := ownDeclRe.FindAllStringSubmatchIndex(code, -1)
		least := math.MaxInt
		for _, d := range all {
			least = min(least, d[3]-d[2])
		}
		for _, d := range all {
			if d[3]-d[2] > least {
				continue
			}
			how := strings.Fields(code[d[4]:d[5]])[0]
			for i, next := d[1], true; i < len(code); i++ {
				c, n := code[i], ""
				if next {
					n = ownNameRe.FindString(code[i:])
				}
				if n != "" {
					names = append(names, [2]string{n, how})
					i, next = i+len(n)-1, false
					continue
				}
				if strings.IndexByte("([{", c) >= 0 {
					for open := 0; i < len(code); i++ {
						if strings.IndexByte("([{", code[i]) >= 0 {
							open++
						} else if strings.IndexByte(")]}", code[i]) >= 0 {
							if open--; open == 0 {
								break
							}
						}
					}
					next = false
					continue
				}
				if c == ';' || c == '\n' && !next && !goesOnRe.MatchString(code[max(0, i-20):i]) && !comesOnRe.MatchString(code[i+1:]) {
					break
				}
				next = c == ',' || next && (c == ' ' || c == '\t' || c == '\n' || c == '\r')
			}
		}
	}
	return names
}

var (
	ownDeclRe = regexp.MustCompile(`(?m)^([ \t]*)(let|var|const|class|function\*?|async function\*?)[ \t]+`)
	ownNameRe = regexp.MustCompile(`^[A-Za-z_$][\w$]*`)
	goesOnRe  = regexp.MustCompile(`[,=+\-*/&|?:(]\s*$`)
	comesOnRe = regexp.MustCompile(`^\s*[,.?:+\-*/&|=]`)
)

var (
	scriptSrcRe = regexp.MustCompile(`(?i)\bsrc\s*=`)
	wrapHeadRe  = regexp.MustCompile(`^(?:;|!|\+)?\s*(?:\(\s*(?:async\s*)?(?:function\b[^{]*|\([^)]*\)\s*=>\s*)\{|(?:window|document|self|globalThis)?\.?(?:addEventListener\s*\(\s*["'](?:load|DOMContentLoaded)["']\s*,|onload\s*=|\$\()\s*(?:async\s*)?(?:function\b[^{]*|\([^)]*\)\s*=>\s*)\{)`)
	jsCommentRe = regexp.MustCompile(`(?s)^(?:\s+|//[^\n]*\n|/\*.*?\*/|["']use strict["'];?)+`)
)

// wrapsAll says whether a script is one function from its first line to its last.
func wrapsAll(body string) bool {
	return wrapHeadRe.MatchString(jsCommentRe.ReplaceAllString(body, ""))
}

// twinTryJS runs one of his checks (or none, -1, and says which there are). @CODE@ is his code as a string. With @PAST@ the
// page is past its start screen first, as a person would get past it: of six checks on a game about a balloon five came
// out wrong for one reason, that nobody had pressed "Launch" (Dec 26 2026). Its T is the
// skills' tests' (skillTestKit) with keys by any name a person would use, a field typed into as a browser would have it,
// and waits that aren't given up too soon.
const twinTryJS = "\n" + startScreenJS + `
let wereSo = 0; // of what a check wants, how much was so before it came to what isn't
const mine = (msg, of) => Object.assign(new Error(msg), { isCheck: true, of: of && String(of).slice(0, 2000) });
const words = (fn) => String(fn).replace(/^\s*(async\s*)?\(\s*\)\s*=>\s*/, "").replace(/\s+/g, " ").slice(0, 160);
const NAMES = { space: " ", spacebar: " ", esc: "Escape", left: "ArrowLeft", right: "ArrowRight", up: "ArrowUp", down: "ArrowDown", return: "Enter", del: "Delete", ctrl: "Control", option: "Alt", cmd: "Meta", command: "Meta", plus: "+" };
const CODES = { " ": "Space", "/": "Slash", "?": "Slash", ".": "Period", ",": "Comma", "-": "Minus", "=": "Equal", "+": "Equal", ";": "Semicolon", "'": "Quote", "[": "BracketLeft", "]": "BracketRight", "\\": "Backslash" };
const NUMS = { " ": 32, Enter: 13, Escape: 27, Tab: 9, Backspace: 8, Delete: 46, ArrowLeft: 37, ArrowUp: 38, ArrowRight: 39, ArrowDown: 40, Shift: 16, Control: 17, Alt: 18, Meta: 91, Home: 36, End: 35, PageUp: 33, PageDown: 34 };
const keyOf = (k) => { // "a", "KeyA", "Space", "Alt+ArrowDown"
  const parts = String(k).length > 1 ? String(k).split("+") : [String(k)], held = {};
  let key = parts.pop() || "+";
  for (const m of parts) held[{ alt: "altKey", option: "altKey", ctrl: "ctrlKey", control: "ctrlKey", meta: "metaKey", cmd: "metaKey", command: "metaKey", shift: "shiftKey" }[m.trim().toLowerCase()] || "none"] = true;
  key = NAMES[key.toLowerCase()] || (key.length > 1 ? key.replace(/^(Key|Digit)(?=.$)/, "") : key);
  let code = CODES[key] || key;
  if (/^[a-z]$/i.test(key)) { code = "Key" + key.toUpperCase(); key = held.shiftKey ? key.toUpperCase() : key.toLowerCase(); }
  else if (/^[0-9]$/.test(key)) code = "Digit" + key;
  else if (/^(Shift|Control|Alt|Meta)(Left|Right)?$/.test(key)) { code = /t$|l$|a$/.test(key) && !/(Left|Right)$/.test(key) ? key + "Left" : key; key = key.replace(/(Left|Right)$/, ""); }
  return { key, code, num: NUMS[key] || (key.length === 1 ? key.toUpperCase().charCodeAt(0) : 0), held };
};
const onto = () => (document.activeElement && document.activeElement !== document.body ? document.activeElement : document);
const press = (type, k) => {
  const { key, code, num, held } = keyOf(k), el = onto(), ev = new KeyboardEvent(type, { key, code, bubbles: true, cancelable: true, composed: true, ...held });
  for (const name of ["keyCode", "which"]) Object.defineProperty(ev, name, { get: () => num });
  const goes = el.dispatchEvent(ev);
  if (type !== "keydown" || !goes || !el.tagName || held.altKey || held.ctrlKey || held.metaKey) return;
  if (key === "Enter" && el.tagName === "INPUT" && el.form) el.form.requestSubmit(); // as a browser does with a person's key
  else if (key === "Enter" && /^(BUTTON|A|SUMMARY)$/.test(el.tagName) || key === " " && (el.tagName === "BUTTON" || /^(checkbox|radio)$/.test(el.type))) el.click();
};
// at is where a person would click something, or why nobody can ("": it lies outside the window).
const at = (el) => {
  const all = [el.getBoundingClientRect(), ...el.getClientRects()].filter((r) => r.width > 0 && r.height > 0);
  if (!all.length || (el.checkVisibility && !el.checkVisibility({ visibilityProperty: true }))) return "it isn't shown";
  let over = null, spot = null;
  for (const r of all) {
    const x = r.left + r.width / 2, y = r.top + r.height / 2, top = document.elementFromPoint(x, y);
    if (top && el.contains(top)) return [x, y];
    if (top && !over) { over = top; spot = [x, y]; }
  }
  if (!over || over.contains(el)) return spot || "";
  return "<" + over.tagName.toLowerCase() + (over.id ? ' id="' + over.id + '"' : "") + "> lies over it";
};
const slow = @SLOW@; // how much longer he waits than he wrote
const kit = { ...T,
  wait: (ms) => T.wait(Math.min(ms * slow, Math.max(ms, 3000))),
  click: async (what) => { // of several that match, the first that can be clicked; and it may take a moment to come
    const all = typeof what === "string" ? [...document.querySelectorAll(what)] : what && what.getBoundingClientRect ? [what] : [], its = typeof what === "string" ? what : "that";
    if (!all.length) throw new Error("nothing on the page matches " + what);
    const can = (e) => Array.isArray(at(e)), label = (e) => e.labels && [...e.labels].find(can);
    let el = null;
    for (const t0 = performance.now(); ; await T.wait(30)) {
      if ((el = all.find(can) || all.map(label).find(Boolean))) break;
      const far = all.find((e) => at(e) === "");
      if (far) { far.scrollIntoView({ block: "center", inline: "center" }); await T.frames(2); if (can(el = far)) break; }
      if (performance.now() - t0 < 1000) continue;
      throw mine("nobody could click " + its + " then: " + (at(all[0]) || "it's out of the window"));
    }
    await T.tap(...at(el));
  },
  key: async (k, ms = 60) => { press("keydown", k); await (ms > 60 ? kit : T).wait(ms); press("keyup", k); await T.frames(2); }, down: (k) => press("keydown", k), up: (k) => press("keyup", k),
  type: async (at, text) => {
    const el = typeof at === "string" ? document.querySelector(at) : at;
    if (!el) throw new Error("nothing on the page matches " + at);
    el.focus();
    if (el.isContentEditable) el.textContent = text;
    else Object.getOwnPropertyDescriptor(Object.getPrototypeOf(el), "value").set.call(el, String(text));
    for (const name of ["input", "change"]) el.dispatchEvent(new Event(name, { bubbles: true }));
    await T.frames(2);
  },
  drag: async (from, to) => { // one element onto another, as a mouse would: with the browser's own dragging where it's draggable
    const [a, b] = [from, to].map((x) => (typeof x === "string" ? document.querySelector(x) : x));
    if (!a || !b) throw new Error("nothing on the page matches " + (a ? to : from));
    const mid = (e) => { const r = e.getBoundingClientRect(); return [r.left + r.width / 2, r.top + Math.min(r.height / 2, 40)]; };
    const [[x0, y0], [x1, y1]] = [mid(a), mid(b)], under = (x, y) => document.elementFromPoint(x, y) || document.body;
    const say = (C, type, el, x, y, more) => el.dispatchEvent(new C(type, { clientX: x, clientY: y, bubbles: true, cancelable: true, composed: true, button: 0, buttons: 1, ...more }));
    const both = (what, el, x, y, more) => { say(PointerEvent, "pointer" + what, el, x, y, { pointerId: 1, pointerType: "mouse", isPrimary: true, ...more }); say(MouseEvent, "mouse" + what, el, x, y, more); };
    const src = a.contains(under(x0, y0)) ? under(x0, y0) : a, own = src.closest("[draggable=true]");
    let holds = null; // what the page has the pointer kept to, which a browser does only for a real one
    const E = Element.prototype, was = [E.setPointerCapture, E.releasePointerCapture, E.hasPointerCapture];
    E.setPointerCapture = function () { holds = this; };
    E.releasePointerCapture = function () { holds = null; };
    E.hasPointerCapture = function () { return holds === this; };
    try {
    both("down", src, x0, y0); await T.wait(30);
    if (own) {
      const data = new DataTransfer(), D = (type, el, x, y) => say(DragEvent, type, el, x, y, { dataTransfer: data });
      D("dragstart", own, x0, y0); await T.wait(30);
      for (const k of [0.5, 0.9, 1]) { const x = x0 + (x1 - x0) * k, y = y0 + (y1 - y0) * k, el = under(x, y); D("dragenter", el, x, y); D("dragover", el, x, y); await T.wait(30); }
      D("drop", under(x1, y1), x1, y1); D("dragend", own, x1, y1);
    } else {
      for (let k = 1; k <= 10; k++) { const x = x0 + (x1 - x0) * k / 10, y = y0 + (y1 - y0) * k / 10; both("move", holds || under(x, y), x, y); await T.wait(16); }
      both("up", holds || under(x1, y1), x1, y1, { buttons: 0 });
    }
    } finally { [E.setPointerCapture, E.releasePointerCapture, E.hasPointerCapture] = was; }
    await T.wait(60);
  },
  assert: (ok, msg) => { if (!ok) throw mine(msg || "it isn't so"); wereSo++; },
  soon: async (ok, msg) => { // assert, once the page has had a moment to get there
    for (const t0 = performance.now(); ;) {
      let bad = null;
      try { if (await ok()) { wereSo++; return; } } catch (e) { bad = e; }
      if (performance.now() - t0 > 700 * slow) { if (bad) throw bad; let m; try { m = msg && await msg(); } catch (e) {} throw mine(m || "it isn't so that " + words(ok), ok); }
      await T.wait(30);
    }
  },
  until: async (fn, ms = 0, msg) => { ms = Math.max(ms, 4000); const t0 = performance.now(); let bad = null; for (;;) { let v = false; bad = null; try { v = await fn(); } catch (e) { bad = e; } if (v) { wereSo++; return v; } if (performance.now() - t0 > ms) { if (bad) throw bad; throw mine(typeof msg === "string" ? msg : "waited " + ms + " ms in vain for " + words(fn), fn); } await T.wait(25); } } };
// look is what the things he asked to see hold (twins_doubt.go): names, "#again", or "#again.hidden".
const pick = (n) => {
  const m = /^#([\w-]+)((?:\.[A-Za-z_$][\w$]*)+)$/.exec(n);
  if (m) { let v = document.getElementById(m[1]); for (const k of m[2].slice(1).split(".")) v = v == null ? undefined : v[k]; if (v !== undefined) return v; }
  if (!/^[#.][A-Za-z_-]/.test(n)) return read("(" + named(n) + "\n)");
  const e = document.querySelector(n);
  if (!e) throw new Error("nothing on the page matches it");
  return e;
};
kit.look = (names) => names.map((n) => {
  let v; try { v = pick(n); } catch (e) { return "(" + String((e && e.message) || e) + ")"; }
  return typeof v === "number" ? String(Number(v.toPrecision(4))) : typeof v === "function" ? "a function" : show(v, 2).slice(0, 300);
});
const spot = (v) => [v.x, v.y, v.z].filter((x) => x !== undefined).map((x) => Math.round(x * 100) / 100).join(", ");
// asWas is what the things a check names held as it came out wrong: "caught: 1, st: 0 items" says more than any reading.
const show = (v, deep) => {
  if (typeof v === "string") return JSON.stringify(v.length > 40 ? v.slice(0, 40) + "…" : v);
  if (typeof v === "number") return String(Math.round(v * 100) / 100);
  if (v === null || typeof v !== "object") return String(v);
  if (v.isObject3D) return "a thing at " + spot(v.position);
  if (v.isVector3 || v.isVector2) return "(" + spot(v) + ")";
  if (v instanceof Element) return "<" + v.tagName.toLowerCase() + "> " + show((v.value || v.textContent || "").trim().replace(/\s+/g, " ")) + (v.isConnected && v.checkVisibility && !v.checkVisibility({ opacityProperty: true, visibilityProperty: true }) ? ", not shown" : "");
  const n = Array.isArray(v) ? v.length : v instanceof Map || v instanceof Set ? v.size : -1;
  if (n >= 0) return n === 0 ? "none" : Array.isArray(v) && n <= 6 && v.every((x) => x === null || typeof x !== "object") ? "[" + v.map((x) => show(x)).join(", ") + "]" : n + (n === 1 ? " item" : " items") + (deep > 0 ? (n > 1 ? ", the first " : " ") + show(v.values().next().value, deep - 1) : "");
  if (deep <= 0) return "{…}";
  const all = [];
  for (const k of Object.keys(v)) { let x; try { x = v[k]; } catch (e) { continue; } if (typeof x !== "function" && !(x instanceof Node)) all.push(k + ": " + show(x, deep - 1)); if (all.length >= 24) { all.push("…"); break; } }
  return "{" + all.join(", ") + "}";
};
const asWas = (src) => {
  const seen = new Set(["T", "true", "false", "null", "this"]), out = [];
  for (const m of src.replace(/"(\\.|[^"\\\n])*"|'(\\.|[^'\\\n])*'|\/\/[^\n]*/g, " ").matchAll(/(?<![\w$.])([A-Za-z_$][\w$]*)(?!\s*[\w$(:])/g)) {
    const n = m[1];
    if (seen.has(n) || (globalThis.__chimeraNative || seen).has(n)) continue;
    seen.add(n);
    try { const v = read(n); const s = v === undefined || typeof v === "function" ? "{}" : show(v, 2); if (s !== "{}") out.push(n + " = " + s); } catch (e) {} // (a name of the check's own)
  }
  return out.join("; ").slice(0, 700);
};
// past is the end of the string, comment or pattern that begins there in a piece of code (0: none does), shut the end of
// the bracket that opens there.
const past = (s, i) => {
  const c = s[i], end = (j) => (j < 0 ? s.length : j);
  if (c === "/" && s[i + 1] === "/") return end(s.indexOf("\n", i));
  if (c === "/" && s[i + 1] === "*") return end(s.indexOf("*/", i + 2)) + 2;
  if (c === '"' || c === "'") { let j = i + 1; while (j < s.length && s[j] !== c) j += s[j] === "\\" ? 2 : 1; return j + 1; }
  if (c === "\x60") { let j = i + 1; while (j < s.length && s[j] !== c) j = s[j] === "\\" ? j + 2 : s[j] === "$" && s[j + 1] === "{" ? shut(s, j + 1) : j + 1; return j + 1; }
  if (c === "/" && /(^|[(,=:[!&|?{};\n]|=>|\breturn)\s*$/.test(s.slice(Math.max(0, i - 20), i))) { let j = i + 1, set = false; while (j < s.length && (s[j] !== "/" || set) && s[j] !== "\n") { if (s[j] === "\\") j++; else if (s[j] === "[") set = true; else if (s[j] === "]") set = false; j++; } return j + 1; }
  return 0;
};
const shut = (s, i) => {
  for (let n = 0; i < s.length;) { const j = past(s, i); if (j) { i = j; continue; } if ("([{".includes(s[i])) n++; else if (")]}".includes(s[i]) && --n === 0) return i + 1; i++; }
  return s.length;
};
// its is what the page's own variables hold, those its scripts make outside their functions, each in a few words: a number,
// a word, how many there are, where a thing of its scene stands. Of a check that came out wrong those that changed since it
// began say most: "speed 5.4 -> -2.5", and the boat does go backwards, where the model that judged it had followed the
// code four times and found that it can't (Dec 26 2026).
const its = () => {
  const all = new Map();
  // rank: 0 for a variable of its own, 1 for what an object or a list holds, 2 for where a thing stands.
  const put = (n, v, rank, deep) => {
    if (v === undefined || typeof v === "function" || typeof v === "symbol" || typeof v === "bigint") return;
    if (v === null || typeof v !== "object") { all.set(n, [show(v), rank]); return; }
    if (v.isObject3D) { all.set(n + ".position", [spot(v.position), 2]); all.set(n + ".rotation", [spot(v.rotation), 2]); return; }
    if (v.isVector3 || v.isVector2) { all.set(n, [spot(v), 2]); return; }
    if (Array.isArray(v) || v instanceof Map || v instanceof Set) {
      all.set(n + (Array.isArray(v) ? ".length" : ".size"), [String(Array.isArray(v) ? v.length : v.size), 1]);
      if (deep > 0 && Array.isArray(v) && v[0] && typeof v[0] === "object") put(n + "[0]", v[0], 1, deep - 1);
      return;
    }
    const of = Object.getPrototypeOf(v); // a plain object, or one of a class of the page's own: not a renderer, a node or a sound
    if (deep <= 0 || of && of !== Object.prototype && !MADE.has(v.constructor && v.constructor.name)) return;
    for (const k of Object.keys(v).slice(0, 60)) { let x; try { x = v[k]; } catch (e) { continue; } put(n + "." + k, x, 1, deep - 1); }
  };
  for (const [n, made] of MADE) try { const v = read(n); if (made !== "const" || v && typeof v === "object") put(n, v, 0, 2); } catch (e) {}
  return all;
};
const itsWords = (was, now, all = true) => { // what changed goes first, then what could have
  const moved = [[], [], []], still = [[], [], []];
  for (const [n, [v, rank]] of now) {
    const old = was.get(n);
    if (old && old[0] === v) still[rank].push(n + " " + v);
    else moved[rank].push(n + " " + (old ? old[0] : "(not there)") + " \u2192 " + v);
  }
  const some = (list, room) => { let out = "", n = 0; for (const x of list) { if (out && out.length + x.length > room) return out + "; and " + (list.length - n) + " more"; out += (out ? "; " : "") + x; n++; } return out; };
  const a = some(moved.flat(), 600), b = all ? some([...still[0], ...still[1]], 300) : "";
  return a || b ? (a || "none of them changed") + (b ? ". As before: " + b : "") : "";
};
// back notes what he sets back by hand (invuln = 0) that the page had set since the check began: a pause after a hit, a
// lock. Gone over patiently it waits first, whether the page lets it run out by itself. A ghost that could touch only once
// had passed for one that takes all three lives: before each touch he had set the pause after the last one to 0.
const setBackRe = /(^|[;{}\n]\s*)((?:[A-Za-z_$][\w$]*)(?:\.[A-Za-z_$][\w$]*)*)(\s*=\s*)(0|false)(?=\s*;)/g, patient = @PATIENT@;
const began = new Map(), byHand = new Set(), stuck = [];
const setsBack = (s) => s.replace(setBackRe, (all, before, path, is, to) => {
  if (/(?:^|\.)(?:x|y|z|length)$|^T\.|^this\b/.test(path) || new RegExp("\\b(?:const|let|var)\\s+[^;=]*\\b" + path.split(".")[0].replace(/\$/g, "\\$") + "\\b").test(s)) return all;
  if (!began.has(path)) { let v; try { v = read(path); } catch (e) {} began.set(path, v); }
  return before + "await T.back(" + JSON.stringify(path) + ", () => " + path + ", " + to + "); " + path + is + to;
});
kit.back = async (path, get, to) => {
  let v; try { v = get(); } catch (e) { return; }
  if (v === to || began.get(path) !== to || typeof v !== typeof to || stuck.some((x) => x[0] === path)) return;
  byHand.add(path);
  if (!patient) return;
  for (const t0 = performance.now(); performance.now() - t0 < 5000; await T.wait(30)) if (get() === to || (to === 0 && get() <= 0)) return;
  stuck.push([path, show(v), show(get())]);
};
// eased is his code with what he forgot to wait for waited for, and what he asserts given a moment to come true: a page
// takes a key or a click in its next frame, and he looks at once.
const eased = (s) => {
  let out = "";
  for (let i = 0; i < s.length;) {
    const j = past(s, i);
    if (j) { out += s.slice(i, j); i = j; continue; }
    const m = /^T\.(assert|key|click|tap|type|drag|wait|until|frames)\(/.exec(s.slice(i, i + 12));
    if (m && !/[\w$.]$/.test(out)) {
      const wait = /\bawait\s*$|\breturn\s*$|=>\s*$/.test(out) ? "" : "await ";
      if (m[1] === "assert") {
        const from = i + m[0].length, to = shut(s, from - 1) - 1;
        let k = from;
        while (k < to && s[k] !== ",") k = past(s, k) || ("([{".includes(s[k]) ? shut(s, k) : k + 1);
        const msg = s.slice(k + 1, to).trim();
        out += wait + "T.soon(async () => (" + s.slice(from, Math.min(k, to)) + "\n)" + (msg ? ", async () => (" + msg.replace(/,$/, "") + "\n)" : "") + ")";
        i = to + 1;
        continue;
      }
      out += wait;
    }
    out += s[i++];
  }
  return out;
};
// Events he makes himself reach the page as a person's would: up to the window, where most games listen, and with both
// names of a key. new KeyboardEvent("keydown", { code: "Space" }) stops at the element it's sent to, and has no key.
kit.KeyboardEvent = function (type, o = {}) {
  const k = keyOf(o.code || o.key || ""), ev = new window.KeyboardEvent(type, { bubbles: true, cancelable: true, composed: true, key: k.key, code: k.code, ...o });
  for (const name of ["keyCode", "which"]) if (!o[name]) Object.defineProperty(ev, name, { get: () => k.num });
  return ev;
};
for (const name of ["MouseEvent", "PointerEvent", "Event"]) kit[name] = function (type, o = {}) { return new window[name](type, { bubbles: true, cancelable: true, composed: true, ...o }); };
const whole = (code) => "(async (T, __at, __ms) => { const { KeyboardEvent, MouseEvent, PointerEvent, Event } = T; const __list = []; const check = (name, fn) => { const at = __list.findIndex((c) => c[0] === String(name)); __list[at < 0 ? __list.length : at] = [String(name), fn]; };\n" + code + "\n;if (__at < 0) return __list.map((c) => ({ name: c[0], code: String(c[1]) })); const __c = __list[__at]; if (!__c) return null; let __t; const __late = new Promise((_, no) => { __t = setTimeout(() => no(Object.assign(new Error(\"it wasn't done after \" + __ms / 1000 + \" seconds\"), { name: \"\" })), __ms); }); try { await Promise.race([__c[1](T), __late]); } finally { clearTimeout(__t); } return true; })";
const ways = (globalThis.__chimeraIn || []).slice().sort((a, b) => a[0] - b[0]);
const read = ways.length ? ways[ways.length - 1][1] : (0, eval);
// MADE are the page's own names, as its scripts make them outside their functions (ownNames). "window.score" is one of those too,
// unless the page has put something of that name there: it had read nothing, and what it set nobody saw.
const MADE = new Map(@NAMES@), named = (s) => s.replace(/\b(?:window|globalThis|self)\.([A-Za-z_$][\w$]*)/g, (all, n) => (MADE.has(n) && !(n in window) ? n : all));
const code = named(@CODE@), own = named(@OWN@);
// begin gets the page past its start screen, when there is one: its button, or else a click, Enter or Space.
const begin = async () => {
  const title = () => { for (const n of ["game.state", "state", "game.mode", "mode"]) try { const v = read("typeof " + n.split(".")[0] + ' === "undefined" ? "" : ' + n); if (typeof v === "string" && v) return /^(title|start|menu|intro|ready|idle|attract|splash|home|wait|waiting|begin)([ _-]?screen)?$/i.test(v); } catch (e) {} return false; };
  const pressed = [];
  for (let b; pressed.length < 3 && (b = startScreen.button(pressed)); await T.wait(150)) { pressed.push(b); await T.click(b); }
  let did = pressed.length > 0;
  for (const go of [() => T.tap(innerWidth / 2, innerHeight / 2), () => kit.key("Enter"), () => kit.key(" ")]) {
    if (!startScreen.cover() && !title()) break;
    did = true; await go(); await T.wait(150);
  }
  return did;
};
let titled = false, first = "";
// The page's first second, as nobody has touched it (twins_first.go; heldFramesJS held its first frame until now), or from
// its start screen on.
if (@AT@ < 0) try { const a = its(); if (window.__chimeraGo) __chimeraGo(); titled = await begin(); await T.wait(1000); first = itsWords(a, its(), false); } catch (e) {}
if (@PAST@) try { titled = await begin(); } catch (e) {}
let run, was0 = new Map();
if (own) try { run = read(whole(code.replace(own, () => setsBack(eased(own))))); } catch (e) {}
if (own && !run) try { run = read(whole(code.replace(own, () => eased(own)))); } catch (e) {} // (a call he makes in a function of its own can't be waited for)
if (!run) try { run = read(whole(code)); } catch (e) { return JSON.stringify({ broken: String((e && e.message) || e) }); }
try {
  if (@AT@ >= 0) try { was0 = its(); __chimeraSeen(true); } catch (e) {}
  // With the keys dead, the check is the same but for what the person does in it.
  if (@DEAD@) {
    for (const k of ["key", "down", "up", "tap", "click", "drag", "type"]) kit[k] = async () => {};
    for (const k of ["KeyboardEvent", "MouseEvent", "PointerEvent"]) kit[k] = function () { return new window.Event("nothing-at-all"); };
  }
  const v = await run(kit, @AT@, @MS@);
  return JSON.stringify(@AT@ < 0 ? { list: v, first, begun: titled } : { ok: true, begun: titled, hand: [...byHand], stuck });
} catch (e) {
  const said = e && e.isCheck ? String(e.message) : (e && e.name ? e.name + ": " : "") + String((e && e.message) || e);
  let was = "", since = "";
  try { was = asWas(own); } catch (e) {}
  try { since = itsWords(was0, its()); } catch (e) {}
  return JSON.stringify({ said: said.slice(0, 400), is: e && e.isCheck ? "check" : "error", was, its: since, saw: (e && e.saw) || undefined, begun: titled, of: (e && e.of) || undefined, got: wereSo, seen: globalThis.__chimeraSeen ? __chimeraSeen() : undefined });
}`

// heldFramesJS holds a page's first picture until it's asked for: what its variables hold then is what its script gave them.
const heldFramesJS = `{ const raf = window.requestAnimationFrame.bind(window), all = []; let on = true;
window.requestAnimationFrame = (f) => (on ? all.push(f) : raf(f)); window.__chimeraGo = () => { on = false; all.splice(0).forEach((f) => raf(f)); }; }`

// twinStoreJS runs before a page's own code. It notes which names are the browser's own (asWas), and gives a page that
// can't reach the browser's storage (it's sandboxed) one that's empty and lasts as long as the page, so that what it
// keeps can be checked.
const twinStoreJS = `Object.defineProperty(window, "__chimeraNative", { value: new Set(Object.getOwnPropertyNames(window)) });
for (const name of ["localStorage", "sessionStorage"]) {
  try { void window[name].length; } catch (e) {
    const kept = new Map(), own = { getItem: (k) => (kept.has(String(k)) ? kept.get(String(k)) : null), setItem: (k, v) => { kept.set(String(k), String(v)); }, removeItem: (k) => { kept.delete(String(k)); }, clear: () => kept.clear(), key: (i) => [...kept.keys()][i] ?? null };
    Object.defineProperty(window, name, { configurable: true, value: new Proxy(own, {
      get: (o, k) => (k === "length" ? kept.size : k in o ? o[k] : kept.get(k)), set: (o, k, v) => { kept.set(String(k), String(v)); return true; },
      has: (o, k) => k in o || kept.has(k), deleteProperty: (o, k) => { kept.delete(k); return true; }, ownKeys: () => [...kept.keys()], getOwnPropertyDescriptor: (o, k) => (kept.has(k) ? { value: kept.get(k), enumerable: true, configurable: true } : undefined) }) });
  }
}`

// startsItRe is a check that gets a game past its start screen by itself.
var startsItRe = regexp.MustCompile(`\bT\.(?:click|tap)\(|\bT\.key\(\s*["'](?:Enter|Space| )["']|\b(?:start|begin|go|play)\w*\(\s*\)`)

// setsIts says of a check that it sets something of the page's own by hand: a variable, or what's in one.
func setsIts(code, html string) bool {
	code = blankScript(code)
	for _, n := range ownNames(html) {
		if n[1] == "class" || strings.Contains(n[1], "function") || !strings.Contains(code, n[0]) {
			continue
		}
		name := regexp.QuoteMeta(n[0])
		its := regexp.MustCompile(`(?:^|[^\w$.])` + name + itsSetEnd + `|(?:\+\+|--)\s*` + name + `\b`)
		if its.MatchString(code) && !regexp.MustCompile(`\b(?:const|let|var)\s+`+name+`\b`).MatchString(code) {
			return true
		}
	}
	return false
}

// itsSetEnd is what follows a name whose thing is set: `.fuel = 1`, `[0].x += 2`, `.ships.push(…)`, `++`.
const itsSetEnd = `(?:\.[\w$]+|\[[^\[\]\n]*\])*(?:\s*(?:=(?:[^=>]|$)|[-+*/%|&^]=|\*\*=|\+\+|--)|\.(?:push|pop|shift|unshift|splice|fill|sort|set|add|delete|clear|copy)\()`

// tryRig is a hidden browser for his checks.
func tryRig(ctx context.Context, held bool) (*pageRig, string) {
	rig, why := startPageRig(ctx, held, playSwitches...)
	if rig == nil {
		return nil, why
	}
	rig.asPlay(ctx)
	rig.before(ctx, twinStoreJS+twinSeeJS)
	rig.said, rig.brief = 40_000, true
	return rig, ""
}

// pageChecks runs his checks (code) on a page, each on one loaded afresh. why says why none could be run. A few run side
// by side, each in a hidden browser of its own: they mostly wait.
func pageChecks(ctx context.Context, code, html, folder string, held bool) (list []twinCheck, why string) {
	return pageChecksOf(ctx, code, html, folder, held, nil)
}

// tryHow is how a check is run: past the page's start screen, with its waits that many times as long, waiting for what the
// page has set (twins_first.go), or with everything that a person does in it left out.
type tryHow struct {
	past, patient, dead bool
	slow                int
}

// deadToo, in a context, has those that come out right run once more with the keys dead (hollow).
type deadToo struct{}

// pageChecksOf runs those that want takes (nil: all).
func pageChecksOf(ctx context.Context, code, html, folder string, held bool, want func(name string) bool) (list []twinCheck, why string) {
	cctx, cancel := context.WithTimeout(ctx, twinTryTime)
	defer cancel()
	rig, why := tryRig(cctx, held)
	if rig == nil {
		return nil, why
	}
	defer rig.stop()
	names, _ := json.Marshal(ownNames(html))
	html = openNames(html)
	his, _ := json.Marshal(code)
	type answer struct {
		Broken string      `json:"broken"`
		List   []twinCheck `json:"list"`
		OK     bool        `json:"ok"`
		Said   string      `json:"said"`
		Is     string      `json:"is"`
		Was    string      `json:"was"`
		Its    string      `json:"its"`
		Saw    [][]string  `json:"saw"`
		Begun  bool        `json:"begun"`
		First  string      `json:"first"`
		Of     string      `json:"of"`
		Got    int         `json:"got"`
		Seen   []*placeSaw `json:"seen"`
		Hand   []string    `json:"hand"`
		Stuck  [][3]string `json:"stuck"`
	}
	var first answer
	var run pageRun
	var ok bool
	try := func(rig *pageRig, html string, at int, how tryHow) (a answer, run pageRun, ok bool) {
		own := []byte(`""`)
		if at >= 0 {
			own, _ = json.Marshal(first.List[at].Code)
		}
		slow, secs := max(how.slow, 1), twinCheckSecs
		if how.dead {
			secs = twinDeadSecs
		}
		js := strings.NewReplacer("@CODE@", string(his), "@OWN@", string(own), "@AT@", fmt.Sprint(at), "@PAST@", fmt.Sprint(how.past), "@NAMES@", string(names), "@SLOW@", fmt.Sprint(slow), "@PATIENT@", fmt.Sprint(how.patient), "@DEAD@", fmt.Sprint(how.dead), "@MS@", fmt.Sprint(secs*slow*1000)).Replace(twinTryJS)
		run = rig.run(cctx, html, folder, folder, js, "Remus's check")
		return a, run, json.Unmarshal([]byte(run.Said), &a) == nil
	}
	drop := rig.before(cctx, heldFramesJS)
	first, run, ok = try(rig, html, -1, tryHow{})
	drop()
	switch {
	case ctx.Err() != nil:
		return nil, "stopped"
	case run.Offline:
		return nil, "something the page loads from the internet couldn't be reached"
	case run.Silent:
		return nil, silentWords
	case !ok:
		return nil, "his checks couldn't be run"
	case first.Broken != "":
		return nil, "his checks don't run: " + first.Broken
	}
	var at []int // where each of those that are to run stands among all of them
	for i, c := range first.List {
		if (want == nil || want(c.Name)) && len(list) < twinChecksMost {
			list, at = append(list, c), append(at, i)
		}
	}
	// once is one of them on a page loaded afresh, past its start screen (past), with its waits that many times as long
	// (slow); begun says that it had one, broke that the page itself broke.
	once := func(rig *pageRig, was twinCheck, i int, past bool, slow int) (c twinCheck, begun, broke bool) {
		c = twinCheck{Name: was.Name, Code: was.Code}
		if first.First != "" {
			c.First = map[bool]string{true: "from its start screen to a second into it, with nothing pressed but that button: ", false: "in its first second, with nobody touching a key: "}[first.Begun] + first.First
		}
		if cctx.Err() != nil { // the time is up: the rest weren't made
			c.Cant = true
			return c, false, false
		}
		a, run, ok := try(rig, html, at[i], tryHow{past: past, slow: slow})
		c.Was, c.Its, c.Saw, c.of, c.got = a.Was, a.Its, a.Saw, a.Of, a.Got
		threw := ""
		for _, p := range run.Problems { // the page's own, as the check used it
			if strings.HasPrefix(p, "script error: ") {
				threw = quoteLines([]string{p}, html)[0]
				break
			}
		}
		switch {
		case !a.OK && slices.Contains(run.Left, "reloading"): // where that isn't let; it starts everything afresh, as "Play again" often does
			c.Cant, c.Said = true, "the page loads itself again there"
		case threw != "":
			c.Said = "the page itself threw " + strings.TrimPrefix(threw, "script error: ")
		case !ok:
			c.Cant = true
		case a.OK:
			if c.Said = setsBack(was.Code, html, c.First); c.Said == "" && slices.ContainsFunc(a.Hand, scriptOf(html).holdsUp) && cctx.Err() == nil {
				a, _, _ = try(rig, html, at[i], tryHow{past: past, slow: 2 * slow, patient: true})
				c.Said = neverRunsOut(a.Stuck, html)
			}
			c.OK = c.Said == ""
		case a.Is == "check":
			c.Said = a.Said
		default: // the check's own mistake, a name it can't reach, or it wanted more time than there is
			c.Cant, c.Said = true, a.Said
		}
		return c, a.Begun, threw != ""
	}
	asked, title := make([]bool, len(list)), make([]bool, len(list))
	one := func(rig *pageRig, i int) {
		c, begun, broke := once(rig, list[i], i, true, 1)
		if strings.HasPrefix(c.Said, onlySetBack) {
			list[i] = c
			return
		}
		past := true
		// What came out wrong gets another go. On a page with a start screen that's the page as it loads: he may have pressed
		// the button himself, or it's about that screen. One that sets things in a game nobody has begun says nothing of the
		// game: put to "playing" by hand, it had begun its first wave right then, with a little more fire for it, and wood that
		// feeds no fire passed.
		if !c.OK && !broke && begun && cctx.Err() == nil {
			begins := startsItRe.MatchString(c.Code)
			if as, _, _ := once(rig, list[i], i, false, 1); as.OK && (begins || !setsIts(c.Code, html)) || c.Cant && !as.Cant && begins {
				c, past = as, false
			}
		}
		// Then with all its waits three times as long. A balloon that goes on rising for a moment once its flame is out
		// "didn't sink" within 0.8 seconds, and Romulus made it three times as heavy for that. And with three browsers at work
		// a game's frames come late now and then: a boat that moves two meters in a second had moved thirty centimeters.
		if !c.OK && !c.Cant && !broke && cctx.Err() == nil {
			if as, _, _ := once(rig, list[i], i, past, 3); as.OK {
				c = as
			}
		}
		list[i], asked[i] = c, !c.OK && !c.Cant && !broke
		title[i] = past
	}
	// And what stood in the way of one that stays wrong (twins_why.go), once they've all had their turn.
	inWay := func(rig *pageRig, i int) {
		s := scriptOf(html)
		ways := s.waysOf(inIts(cmp.Or(list[i].of, assertsIn(list[i].Code)), list[i].Code))
		if len(ways) == 0 || cctx.Err() != nil {
			return
		}
		page, places := s.telling(ways)
		if a, _, ok := try(rig, page, at[i], tryHow{past: title[i]}); ok && !a.OK && a.Is == "check" {
			list[i].InWay = whySaw{s, a.Seen, places}.words(ways)
		}
	}
	todo := make(chan func(*pageRig))
	var all sync.WaitGroup
	for w := range max(1, min(twinTryAtOnce, runtime.NumCPU()/4, len(list))) {
		all.Add(1)
		go func() {
			defer all.Done()
			rig := rig
			if w > 0 {
				if rig, _ = tryRig(cctx, held); rig == nil {
					return // the first goes through them all by itself
				}
				defer rig.stop()
			}
			for do := range todo {
				do(rig)
			}
		}()
	}
	var some sync.WaitGroup
	each := func(do func(*pageRig, int)) {
		for i := range list {
			some.Add(1)
			todo <- func(rig *pageRig) {
				defer some.Done()
				do(rig, i)
			}
		}
		some.Wait()
	}
	each(one)
	each(func(rig *pageRig, i int) {
		if asked[i] {
			inWay(rig, i)
		} else if ctx.Value(deadToo{}) != nil && list[i].OK && pressesRe.MatchString(blankScript(list[i].Code)) && cctx.Err() == nil {
			a, _, ok := try(rig, html, at[i], tryHow{past: title[i], dead: true})
			list[i].hollow = ok && a.OK
		}
	})
	close(todo)
	all.Wait()
	return list, ""
}

// ---------- beside a script ----------

const twinTryMark = "@@chimera-checks "

// twinTryPy runs the script, then his checks among its names. SCRIPT and CHECKS are strings of Python.
const twinTryPy = `import contextlib, io, json, sys, traceback
def _run(script, checks, most, secs):
    try:
        import signal
        def late(*_): raise TimeoutError("it wasn't done after %d seconds" % secs)
        signal.signal(signal.SIGALRM, late)
        clock = lambda s: signal.alarm(s)
    except Exception:
        clock = lambda s: None
    here = {"__name__": "__main__", "__file__": "script.py", "__builtins__": __builtins__}
    sys.argv = ["script.py"]
    said = io.StringIO()
    out = {}
    try:
        with contextlib.redirect_stdout(said):
            exec(compile(script, "script.py", "exec"), here)
    except SystemExit:
        pass
    except BaseException as e:
        return {"broken": "the code itself stopped on " + type(e).__name__}
    def raises(kind, call, *a, **k):
        try: got = call(*a, **k)
        except kind: return True
        except Exception as e: raise AssertionError("it raised %s: %s" % (type(e).__name__, e)) from None
        raise AssertionError("it raised nothing and gave %r" % (got,))
    names = dict(here); names.update(raises=raises, printed=said.getvalue(), __name__="checks")
    try:
        exec(compile(checks, "checks.py", "exec"), names)
    except BaseException as e:
        return {"broken": type(e).__name__ + ": " + str(e)}
    todo = [(n, f) for n, f in names.items() if n.startswith("check") and callable(f) and n not in here][:most]
    lines = checks.split("\n")
    out["list"] = []
    for n, f in todo:
        c = {"name": " ".join((getattr(f, "__doc__", None) or n.replace("_", " ")).split())[:160], "fn": n}
        try:
            clock(secs)
            with contextlib.redirect_stdout(io.StringIO()): f()
            clock(0); c["ok"] = True
        except BaseException as e:
            clock(0)
            tb = traceback.extract_tb(e.__traceback__)
            at = [x for x in tb if x.filename == "script.py"]
            what = str(e)
            if isinstance(e, AssertionError) and not at:
                if not what and tb and tb[-1].filename == "checks.py": what = "it isn't so that " + lines[tb[-1].lineno - 1].strip().removeprefix("assert ")
                c["said"] = what or "it isn't so"
            elif at:
                c["said"] = "%s: %s (line %d of the code)" % (type(e).__name__, what, at[-1].lineno)
            else:
                c["said"], c["cant"] = "%s: %s" % (type(e).__name__, what), True
            c["said"] = c["said"][:300]
            f, t = None, e.__traceback__ # what the names held where it went wrong
            while t:
                file = t.tb_frame.f_code.co_filename
                if file == "script.py" or file == "checks.py" and not at: f = t.tb_frame
                t = t.tb_next
            try: c["was"] = "; ".join("%s = %.80r" % (k, v) for k, v in f.f_locals.items() if not callable(v) and type(v) is not type(json))[:500]
            except Exception: pass
        out["list"].append(c)
    return out
_got = _run(SCRIPT, CHECKS, MOST, SECS)
print("\n" + "MARK" + json.dumps(_got))
`

// scriptChecksOf runs those of his checks that want takes (nil: all) beside a script.
func (a *App) scriptChecksOf(ctx context.Context, code, script string, want func(name string) bool) (list []twinCheck, why string) {
	if list, why = a.scriptChecks(ctx, code, script); want != nil {
		list = slices.DeleteFunc(list, func(c twinCheck) bool { return !want(c.Name) })
	}
	return list, why
}

// scriptChecks runs his checks beside a script in its sandbox.
func (a *App) scriptChecks(ctx context.Context, code, script string) (list []twinCheck, why string) {
	if _, blocked := a.scriptBlocker("run_python", script); blocked != "" {
		return nil, blocked
	}
	lit := func(s string) string { // a JSON string is one of Python's, but for the halves of an emoji, which it writes out whole
		b, _ := json.Marshal(s)
		return "json.loads(" + pyString(string(b)) + ")"
	}
	py := strings.NewReplacer("SCRIPT", lit(script), "CHECKS", lit(code), "MOST", fmt.Sprint(twinChecksMost), "SECS", fmt.Sprint(twinCheckPy), "MARK", twinTryMark).Replace(twinTryPy)
	res := a.runSandboxed(ctx, "run_python", py, true, nil)
	i := strings.LastIndex(res.Output, twinTryMark)
	if i < 0 {
		return nil, "his checks couldn't be run"
	}
	line, _, _ := strings.Cut(res.Output[i+len(twinTryMark):], "\n")
	var got struct {
		Broken string `json:"broken"`
		List   []struct {
			twinCheck
			Fn string `json:"fn"`
		} `json:"list"`
	}
	if json.Unmarshal([]byte(line), &got) != nil {
		return nil, "his checks couldn't be run"
	}
	if got.Broken != "" {
		return nil, "his checks don't run: " + got.Broken
	}
	for _, g := range got.List {
		c := g.twinCheck
		c.Code = pyDef(code, g.Fn)
		list = append(list, c)
	}
	return list, ""
}

// pyString is text as a string of Python's, whatever is in it.
func pyString(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`, "\n", `\n`, "\r", `\r`).Replace(s) + "'"
}

// pyDef is a function as it's written in Python code: from its def to the next line that isn't in it. Of two with one name
// it's the last, as Python has it.
func pyDef(code, name string) string {
	lines := strings.Split(strings.ReplaceAll(code, "\r\n", "\n"), "\n")
	from := -1
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimPrefix(l, "async "), "def "+name+"(") {
			from = i
		}
	}
	if from < 0 {
		return ""
	}
	to := from + 1
	for to < len(lines) && (strings.TrimSpace(lines[to]) == "" || strings.HasPrefix(lines[to], " ") || strings.HasPrefix(lines[to], "\t")) {
		to++
	}
	return strings.TrimSpace(strings.Join(lines[from:to], "\n"))
}
