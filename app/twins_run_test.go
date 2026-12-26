package main

import (
	"context"
	"encoding/json"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// appWithPython is an app that may run a reply's scripts here (nil: this computer can't).
func appWithPython(t *testing.T, o *toolsOllama) (*App, func(chatReq) (*Session, SessionMessage)) {
	t.Helper()
	py := findPython()
	if runtime.GOOS != "darwin" || !checkSandboxOK() || py == "" {
		t.Skip("needs macOS's sandbox and Python")
	}
	a, send := toolsApp(t, o)
	a.updateConfig(func(c *Config) { c.CheckResults = true })
	a.tools.mu.Lock()
	if a.tools.ext == nil {
		a.tools.ext = map[string]ToolInfo{}
	}
	a.tools.ext["python"] = ToolInfo{ID: "python", Have: true, Path: py, Version: "Python 3.13"}
	a.tools.mu.Unlock()
	return a, send
}

const lengthsScript = `# reads lengths as people type them
# and says them in metres
def nothing():
    return 0

def much():
    return 1

def length(text):
    number, unit = text.split()
    if unit not in ("m", "cm"):
        raise ValueError("no such unit: " + unit)
    return float(number) * (1 if unit == "m" else 0.01)

for text, want in (("3 m", 3), ("20 cm", 0.2), ("5 km", 5000)):
    got = length(text)
    assert got == want, (text, got)
    print(text, "is", got)

if nothing() == 0 and much() == 1:
    print("all right")`

// noChecks is Remus with no checks to try a thing out with: he reads it.
const noChecks = "I can't think of any."

// sameJSON says whether two things are the same as JSON.
func sameJSON(a, b any) bool {
	var x, y any
	return json.Unmarshal([]byte(mustJSON(a)), &x) == nil && json.Unmarshal([]byte(mustJSON(b)), &y) == nil && reflect.DeepEqual(x, y)
}

func inPython(script string) string { return "Here it is:\n\n```python\n" + script + "\n```" }

func editing(say, was, is string) toolsReply {
	return toolsSay(say + "\n\n<<<<<<< FIND\n" + was + "\n=======\n" + is + "\n>>>>>>> END")
}

// The first real run (Dec 23 2026): a script's own check stops it on a ValueError, which a long task's check leaves
// open. It goes back to Romulus with where it stopped, how it got there and what it had printed; then Remus reads it,
// and is told what it printed.
func TestAScriptItsOwnCheckStopsIsPutRight(t *testing.T) {
	o := newToolsOllama(t)
	_, send := appWithPython(t, o)
	was, is := `    if unit not in ("m", "cm"):`, `    if unit == "km":
        return float(number) * 1000
    if unit not in ("m", "cm"):`
	o.next(toolsSay(inPython(lengthsScript)), editing("It knows km now.", was, is), toolsSay(noChecks), toolsSay(noChecks), toolsSay("[]"))
	_, m := send(chatReq{Message: "Write a Python function that reads lengths like 5 km", Model: "eyes:12b", Here: true, Twins: true})
	reqs, _, _ := o.got()
	w := m.Twins
	if len(reqs) != 5 || m.Content != inPython(strings.Replace(lengthsScript, was, is, 1)) || w == nil || w.Over != "clean" || len(w.Turns) != 2 || len(w.Turns[0].Finds) != 1 ||
		w.Turns[0].By != "run" || w.Turns[0].Finds[0].Wrong != "ValueError: no such unit: km" || w.Turns[0].Finds[0].Where != "line 12" || w.Turns[0].Fixed != "It knows km now." {
		t.Fatalf("%d requests: %s", len(reqs), mustJSON(w))
	}
	told := lastOf(reqs[1])
	for _, say := range []string{"Chimera ran your script in Python 3.13 (python script.py, with no", "it stopped at line 12:\n    raise ValueError(\"no such unit: \" + unit)\nValueError: no such unit: km",
		"It got there from\n- line 16: got = length(text)", "printed by then ends:\n```\n3 m is 3.0\n20 cm is 0.2\n```", "answer only: NOTHING", "only edits"} {
		if !strings.Contains(told, say) {
			t.Errorf("Romulus isn't told %q:\n%s", say, told)
		}
	}
	if q := lastOf(reqs[4]); !strings.Contains(q, "it ran to its end with no error. It printed:\n```\n3 m is 3.0\n20 cm is 0.2\n5 km is 5000.0\nall right\n```") || strings.Contains(q, "who wrote it says") {
		t.Errorf("Remus isn't told what it printed:\n%s", q)
	}

	// He says it's meant to stop there: that's no fault then, and Remus is told so and reads it. A change of Romulus's
	// moves the line, and it's still meant.
	find := `[{"code":"number, unit = text.split()","happens":"a length without a space throws","fix":"say so"}]`
	o.next(toolsSay(inPython(lengthsScript)), toolsSay("NOTHING"), toolsSay(find), editing("It says so.", "    number, unit = text.split()", "    if \" \" not in text:\n        raise ValueError(\"put a space before the unit\")\n    number, unit = text.split()"), toolsSay("[]"))
	_, m = send(chatReq{Message: "Write a Python function that reads lengths", Model: "eyes:12b", Here: true, Twins: true})
	reqs, _, left := o.got()
	if w = m.Twins; left != 0 || w.Over != "clean" || len(w.Turns) != 3 || w.Turns[0].Not != "Romulus says it's right to stop there." || w.Turns[1].By != "remus" || w.Back {
		t.Fatalf("one that's meant to stop: %d left, %s", left, mustJSON(w))
	}
	if q := lastOf(reqs[2]); !strings.Contains(q, "it stopped at line 12: ValueError: no such unit: km. The one who wrote it says it's right to. It printed:") {
		t.Errorf("Remus isn't told that it stops:\n%s", q)
	}

	// It ran, and what Romulus changed for Remus stops it: that's found, and the version that ran stays.
	good := strings.Replace(lengthsScript, was, is, 1)
	find = `[{"code":"number, unit = text.split()","happens":"a length without a space throws","fix":"say so"}]`
	worse := func(say string) toolsReply {
		return editing(say, `return float(number) * 1000`, `return float(number) * 100`)
	}
	again := func(was, is string) toolsReply {
		return editing("Now.", "# "+was, "# "+is)
	}
	o.next(toolsSay(inPython(good)), toolsSay(noChecks), toolsSay(noChecks), toolsSay(find), worse("Done."), again("reads lengths as people type them", "one"), again("one", "two"), toolsSay("never asked"))
	_, m = send(chatReq{Message: "Write a Python function that reads lengths like 5 km", Model: "eyes:12b", Here: true, Twins: true})
	if _, _, left = o.got(); left != 1 || m.Content != inPython(good) || !m.Twins.Back || m.Twins.Over != "broken" || !strings.Contains(m.Twins.Turns[2].Finds[0].Wrong, "AssertionError") {
		t.Errorf("a change that broke it: %d left, %s", left, mustJSON(m.Twins))
	}
}

// No version comes out right. The one whose own tests fail ran to its end, and the ones after it stop on an error: it
// stays. So does a page with something wrong in its picture, when what came after it doesn't start.
func TestTheVersionThatRanToItsEndStays(t *testing.T) {
	for want, problems := range map[bool][]string{true: {inScene + "16 things are torn", inScene + "it's dark"}, false: {inScene + "16 things are torn", "script error: Uncaught ReferenceError: x is not defined"}} {
		if r := (&GenManager{}).twinFaults(context.Background(), nil, inHTML(cratesPage("<script>", "</script>")), &PageCheck{Problems: problems}); len(r.faults) != 2 || r.whole != want {
			t.Errorf("%q: %+v", problems, r)
		}
	}
	o := newToolsOllama(t)
	_, send := appWithPython(t, o)
	script := func(top, end string) string {
		return inPython("# " + top + "\nimport unittest\n\nclass Week(unittest.TestCase):\n    def test_week(self):\n        self.assertEqual(sum([3, 5]), 9)\n\n" + manyDefs(5) + end)
	}
	first := script("adds up a week", "unittest.main()")
	breaks := editing("Now it's right.", "unittest.main()", "unittest.mian()")
	o.next(toolsSay(first), breaks, editing("Now.", "# adds up a week", "# adds"), editing("Now.", "# adds up a week", "# adds up"), toolsSay("never asked"))
	_, m := send(chatReq{Message: "Write a Python script that adds up my week, with tests", Model: "eyes:12b", Here: true, Twins: true})
	if _, _, left := o.got(); left != 1 || m.Content != first || !m.Twins.Back || m.Twins.Over != "broken" || m.Twins.First != "" || len(m.Twins.Turns) != 3 || !strings.Contains(mustJSON(m.Twins.Turns[1].Finds), "mian") {
		t.Errorf("%d left, %s\n%s", left, mustJSON(m.Twins), m.Content)
	}
	// His last change to it made no difference, so it isn't the one that comes back.
	o.next(toolsSay(first), editing("Now.", "# adds up a week", "# adds"), editing("Now.", "# adds up a week", "# adds up"), toolsSay("never asked"))
	_, m = send(chatReq{Message: "Write a Python script that adds up my week, with tests", Model: "eyes:12b", Here: true, Twins: true})
	if _, _, left := o.got(); left != 1 || m.Content != first || m.Twins.Over != "broken" || m.Twins.First != "" {
		t.Errorf("changes that make no difference: %d left, %s\n%s", left, mustJSON(m.Twins), m.Content)
	}
}

func manyDefs(n int) string {
	return strings.Repeat("def nothing():\n    return 0\n\n", n)
}

// A script too short to be read through is run all the same: one that runs has nobody look at it and nothing said of it,
// and one that breaks is put right.
func TestAShortScriptIsRunToo(t *testing.T) {
	o := newToolsOllama(t)
	_, send := appWithPython(t, o)
	short := "days = [3, 5, 8]\ntotal = sum(days)\nmean = total / len(days)\nprint(total)\nprint(mean)\nprint(max(days))"
	o.next(toolsSay(inPython(short)), toolsSay("never asked"))
	_, m := send(chatReq{Message: "Write a Python script that adds up my week", Model: "eyes:12b", Here: true, Twins: true})
	if _, _, left := o.got(); left != 1 || m.Twins != nil || m.Content != inPython(short) {
		t.Errorf("one that runs: %d left, %s", left, mustJSON(m))
	}
	broken := strings.Replace(short, "len(days)", "len(day)", 1)
	o.next(toolsSay(inPython(broken)), editing("It's days.", "mean = total / len(day)", "mean = total / len(days)"), toolsSay("never asked"))
	_, m = send(chatReq{Message: "Write a Python script that adds up my week", Model: "eyes:12b", Here: true, Twins: true})
	if _, _, left := o.got(); left != 1 || m.Content != inPython(short) || m.Twins == nil || m.Twins.Over != "clean" || len(m.Twins.Turns) != 1 || m.Twins.First != inPython(broken) || m.Twins.Turns[0].Fixed != "It's days." {
		t.Errorf("one that breaks: %d left, %s", left, mustJSON(m))
	}
}

// Remus's answer has to be a list. One in prose is asked for again as a list, in a form Ollama holds the model to;
// a model that thinks isn't held to it, nor is an engine.
func TestRemussAnswerIsAskedForAgain(t *testing.T) {
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	o.next(toolsSay(twinAverage), toolsSay("I went through it. The clearest problem: it divides by the length, which can be nothing."), toolsSay(twinFinding), toolsSay(twinMending), toolsSay("[]"))
	_, m := send(chatReq{Message: twinAsk, Model: "eyes:12b", Here: true, Twins: true})
	reqs, _, left := o.got()
	if left != 0 || len(reqs) != 5 || m.Content != twinMendedAverage || m.Twins.Over != "clean" {
		t.Fatalf("%d requests, %d left: %s", len(reqs), left, mustJSON(m.Twins))
	}
	if reqs[1]["format"] != nil || reqs[1]["think"] != "low" || reqs[2]["think"] != false || !sameJSON(reqs[2]["format"], twinListForm) {
		t.Errorf("held to a list: %v (thinking %v), then %v (thinking %v)", reqs[1]["format"], reqs[1]["think"], reqs[2]["format"], reqs[2]["think"])
	}
	if q := lastOf(reqs[2]); !strings.HasPrefix(q, lastOf(reqs[1])) || !strings.Contains(q, "It has to be the JSON list the job asks for") || !strings.HasSuffix(q, "\n```\nI went through it. The clearest problem: it divides by the length, which can be nothing.\n```") {
		t.Errorf("what he's asked then:\n%s", q)
	}
	for _, c := range []struct {
		how    twinWay
		level  string
		engine bool
		form   bool
	}{{twinAList, "off", false, true}, {twinAList, "", false, true}, {twinAList, "low", false, false}, {twinAList, "off", true, false}, {twinAtOnce, "off", false, false}, {twinThinking, "", false, false}} {
		if got := twinForm(c.how, c.level, c.engine) != nil; got != c.form {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

// What stops a script is its own only when nothing about this computer, the sandbox or an input it isn't given
// explains it; its own tests failing is one too, also where the script then ends well.
func TestWhatStopsAScript(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := appWithPython(t, o)
	pad := "\n" + strings.Repeat("def nothing():\n    return 0\n\n", 4)
	for _, c := range []struct{ name, script, wrong, shown string }{
		{"it runs", "print(sum([1, 2, 3]))", "", "it ran to its end with no error. It printed:\n```\n6\n```"},
		{"it prints nothing", "x = 1", "", "it ran to its end with no error."},
		{"a check of its own", "assert sum([1, 2]) == 4", "AssertionError", ""},
		{"one that says what", "print('one')\nassert sum([1, 2]) == 4, 'three, not four'", "AssertionError: three, not four", ""},
		{"a key that isn't there", "print({'a': 1}['b'])", "KeyError: 'b'", ""},
		{"nothing in a list", "print([][0])", "IndexError: list index out of range", ""},
		{"by nothing", "print(1 / 0)", "ZeroDivisionError: division by zero", ""},
		{"inside Python's library", "import json\nprint(json.loads('{'))", "json.decoder.JSONDecodeError: Expecting property name", ""},
		{"round and round", "def f(n):\n    return f(n + 1)\nf(0)", "RecursionError: maximum recursion depth exceeded", ""},
		{"a wrong name", "print(nome)", "NameError: name 'nome' is not defined", ""},
		{"its unit tests", "import unittest\nclass T(unittest.TestCase):\n    def test_one(self):\n        self.assertEqual(1 + 1, 3)\nunittest.main()", "its own tests fail, the last with AssertionError: 2 != 3", ""},
		{"its unit tests pass", "import unittest\nclass T(unittest.TestCase):\n    def test_one(self):\n        self.assertEqual(1 + 1, 2)\nunittest.main()", "", "it ran to its end"},
		{"its doctests", "def f():\n    '''\n    >>> f()\n    3\n    '''\n    return 2\nimport doctest\ndoctest.testmod()", "its own tests fail: Test Failed 1 failure", ""},
		{"a file that isn't there", "print(open('sales.csv').read())", "", "couldn't be told whether it works: it stopped on FileNotFoundError"},
		{"an argument it wasn't given", "import sys\nprint(int(sys.argv[1]))", "", "couldn't be told whether it works"},
		{"a setting it wasn't given", "import os\nprint(os.environ['API_KEY'])", "", "couldn't be told whether it works"},
		{"typed input", "print(input('Name? '))", "", "couldn't be told whether it works: it waits for typed input"},
		{"a module that isn't here", "import no_such_module_here", "", "it needs the no_such_module_here module"},
		{"the internet", "import urllib.request\nurllib.request.urlopen('http://example.com', timeout=3)", "", "couldn't be told whether it works"},
		{"it ends by itself", "import sys\nprint('usage: ...')\nsys.exit(1)", "", "couldn't be told whether it works"},
	} {
		said := ""
		r := a.scriptRun(context.Background(), "Write a script", inPython(pad+c.script), func(s string) { said = s })
		wrong := ""
		if len(r.faults) > 0 {
			wrong = r.faults[0].Wrong
		}
		if !strings.HasPrefix(wrong, c.wrong) || (wrong == "") != (c.wrong == "") || !strings.Contains(r.shown, c.shown) || r.ran != strings.HasPrefix(c.shown, "it ran") || !strings.HasPrefix(said, "Running the script he wrote in Python") {
			t.Errorf("%s: %q\nshown: %s\n%+v", c.name, wrong, r.shown, r)
		}
		if wrong != "" && (r.what == "" || !strings.Contains(r.told(), "put") && !strings.Contains(r.told(), "Fix")) {
			t.Errorf("%s: what he's told: %s", c.name, r.told())
		}
	}
	// No script, or one that isn't to be run here: nothing's said of it.
	a.updateConfig(func(c *Config) { c.CheckResults = false })
	for _, said := range []string{"It's Paris.", inPython(pad + "print(1 / 0)")} {
		if r := a.scriptRun(context.Background(), "x", said, func(string) { t.Error("it says it runs") }); r.ran || r.faults != nil || r.shown != "" {
			t.Errorf("%q: %+v", said, r)
		}
	}
}

// What a script printed is kept short, and its words can't end the block they're in.
func TestWhatAScriptPrintedIsKeptShort(t *testing.T) {
	long := strings.Repeat("a line of it\n", 1000)
	if got := outBlock(long, ranShows); len(got) > ranShows+40 || !strings.HasPrefix(got, "```\na line of it\n") || !strings.Contains(got, "\n…\n") {
		t.Errorf("%d characters: %s", len(got), got)
	}
	if got := outBlock("```\nthat's it", 100); !strings.HasPrefix(got, "````\n") || !strings.HasSuffix(got, "\n````") {
		t.Errorf("a fence in it: %s", got)
	}
	trace := "Traceback (most recent call last):\n  File \"script.py\", line 1, in <module>\nValueError: no"
	for _, c := range []struct{ out, errs, want string }{
		{trace + "\none\ntwo\n", trace + "\n", "one\ntwo"}, {"one\n" + trace + "\n", trace, "one"}, {"one\n" + trace + "\nx", "other words", "one"}, {"one\n", "", "one"},
	} {
		if got := printed(runResult{Output: c.out, Stderr: c.errs}); got != c.want {
			t.Errorf("%q with %q: %q", c.out, c.errs, got)
		}
	}
}

// A model that works with tools hears the same of the script in its answer.
func TestAScriptInAnAnswerWithToolsIsRun(t *testing.T) {
	o := newToolsOllama(t)
	_, send := appWithPython(t, o)
	good := strings.Replace(lengthsScript, `("m", "cm")`, `("m", "cm", "km")`, 1)
	good = strings.Replace(good, `(1 if unit == "m" else 0.01)`, `{"m": 1, "cm": 0.01, "km": 1000}[unit]`, 1)
	o.next(toolsSay(inPython(lengthsScript)), toolsSay(inPython(good)), toolsSay(noChecks), toolsSay(noChecks), toolsSay("[]"))
	_, m := send(chatReq{Message: "Write a Python function that reads lengths like 5 km", Model: "eyes:12b", Here: true, Twins: true, ToolsOn: true})
	reqs, _, left := o.got()
	w := m.Twins
	if left != 0 || w == nil || w.Over != "clean" || len(w.Turns) != 2 || w.Turns[0].By != "run" || w.Turns[0].Fixed != "He wrote his answer anew." || m.Content != inPython(good) {
		t.Fatalf("%d requests, %d left: %s", len(reqs), left, mustJSON(m))
	}
	q := lastOf(reqs[1])
	for _, say := range []string{twinLineMark + "Chimera ran your script in Python 3.13", "ValueError: no such unit: km", "Give your whole answer again with that put right" + twinOnlyNew, "If the script is right to stop there, give your answer again as it was.]"} {
		if !strings.Contains(q, say) {
			t.Errorf("he isn't told %q:\n%s", say, q)
		}
	}
	if q := lastOf(reqs[4]); !strings.Contains(q, "5 km is 5000.0") {
		t.Errorf("Remus isn't told what it printed:\n%s", q)
	}
}
