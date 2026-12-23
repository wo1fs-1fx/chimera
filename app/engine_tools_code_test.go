package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// Code a small model escaped once too often, or put in a fence, is taken as it was meant. What reads as Python, and
// what can't be put right, stays as it came.
func TestCodeIsTakenAsItWasMeant(t *testing.T) {
	for in, want := range map[string]string{
		"```python\nprint(1)\n```":                           "print(1)\n",
		"```\nx = 1\nprint(x)\n```\n":                        "x = 1\nprint(x)\n",
		`x = 1\ny = 2\nprint(x + y)`:                         "x = 1\ny = 2\nprint(x + y)",
		`import csv\n# don't stop\nprint(\"a\")`:             "import csv\n# don't stop\nprint(\"a\")",
		"a = [1, 2]\nb = a[0] \\n    \\u0026 a[1]":           "",
		"data = \\n\"\"\"\\nx,y\\n1,2\\n\"\"\"\nprint(data)": "",
		"rows = [\\n    [\"a\", \"1\\n2\"],\n]\nprint(rows)": "rows = [\n    [\"a\", \"1\\n2\"],\n]\nprint(rows)",
		`print(\"one\\ntwo\")`:                               `print("one\ntwo")`,
		"ok = (x == 1) \\\n    and y":                        "ok = (x == 1) \\\n    and y", // Python as it is
		`print("a\nb")`:                                      `print("a\nb")`,
		"def f(:":                                            "def f(:",
		`x = \`:                                              `x = \`,
		"":                                                   "",
		"t = (df['what'] == 'food') \\& (df['x'].str.len() \\> 2)": "t = (df['what'] == 'food') & (df['x'].str.len() > 2)",
	} {
		got := mendCode(in)
		if want == "" && in != "" { // its lines can't be put right, or can: either way nothing breaks
			if _, bad := pyParse(got); bad != nil && got != in {
				t.Errorf("%q became %q, which isn't Python either", in, got)
			}
			continue
		}
		if got != want {
			t.Errorf("%q\ngave %q\nwant %q", in, got, want)
		}
	}
}

func TestAScriptsErrorSaysHowToPutItRight(t *testing.T) {
	files := map[string]runStamp{"expenses.csv": {}, "old/expenses.csv": {}, "notes.md": {}}
	for _, c := range [][3]string{
		{"FileNotFoundError", "[Errno 2] No such file or directory: 'tmp/Documents/Home/expenses.csv'", `A script runs in this chat's folder, so open it as "expenses.csv" or "old/expenses.csv".`},
		{"FileNotFoundError", "[Errno 2] No such file or directory: '~/Documents/Notes.md'", `so open it as "notes.md".`},
		{"FileNotFoundError", "[Errno 2] No such file or directory: '/Users/you/Downloads/tax.csv'", "no file there has that name. Read a file from elsewhere with read_file"},
		{"ModuleNotFoundError", "No module named 'pandas'", "pandas isn't installed here and can't be added: use Python's own modules, like csv for a table."},
		{"ModuleNotFoundError", "No module named 'requests'", "requests isn't installed here and can't be added: use Python's own modules."},
		{"NameError", "name 'x' is not defined", ""},
		{"FileNotFoundError", "", ""},
	} {
		if got := codeHint(pyError{Type: c[0], Msg: c[1]}, files); !strings.Contains(got, c[2]) || c[2] == "" && got != "" {
			t.Errorf("%s: %q", c[1], got)
		}
	}
}

// Code runs as a notebook's cell does, and finds the chat's folder by any name a model has for it.
func TestCodeRunsAsAModelWritesIt(t *testing.T) {
	if !canSandbox() || findPython() == "" {
		t.Skip("runs Python in the sandbox")
	}
	b := newDeskBench(t)
	b.a.tools.scan()
	b.put("Documents/Chimera/My chat/spent.csv", "what,amount\ngroceries,41.35\nbus,2.80\ngroceries,18.90\n")
	b.put("Documents/Chimera/My chat/in/it's.txt", "7\n")
	run := func(code string) (string, bool) {
		t.Helper()
		args, _ := json.Marshal(map[string]string{"code": code})
		res, _, bad, _ := b.call("run_script", string(args))
		return res, bad
	}
	sum := "import csv\nsum(float(r['amount']) for r in csv.DictReader(open('%s')) if r['what'] == 'groceries')"
	for code, want := range map[string]string{
		"spent = [41.35, 18.90]\nsum(spent)":                                                              "What it printed (the end of it):\n```\n60.25\n```",
		strings.Replace(sum, "%s", "spent.csv", 1):                                                        "```\n60.25\n```",
		strings.Replace(sum, "%s", "~/Documents/Chimera/My chat/spent.csv", 1):                            "```\n60.25\n```",
		strings.Replace(sum, "%s", b.folder+"/spent.csv", 1):                                              "```\n60.25\n```",
		strings.Replace(sum, "%s", "/Users/you/Documents/Chimera/My chat/spent.csv", 1):                   "```\n60.25\n```",
		"import os\nopen(os.path.expanduser('~/Documents/Chimera/My chat/in/it\\'s.txt')).read().strip()": "```\n7\n```",
		"def f():\n    return 'yes'\nf()":                                                                 "```\nyes\n```",
		"print('once')\n'''a note'''":                                                                     "```\nonce\n```",
		"print(1)":                                                                                        "```\n1\n```",
		"x = 3":                                                                                           "It printed nothing. To see a result, print it.",
		"open('out.txt', 'w').write('abc')":                                                               "It printed nothing.",
		"import sys\nprint(sys.argv[0].split('/')[-2], __file__.split('/')[-2], __name__)":                "```\nruns runs __main__\n```",
		"import dataclasses, pickle\n@dataclasses.dataclass\nclass P:\n    x: int\npickle.loads(pickle.dumps(P(4)))": "```\nP(x=4)\n```",
		"print(os.getcwd())":     "NameError: name 'os' is not defined",
		"def f(:":                "SyntaxError: invalid syntax, at `runs/script-",
		"a = 1\nb = a / 0\nb":    "ZeroDivisionError: division by zero, at `runs/script-",
		"open('nope/spent.csv')": `A script runs in this chat's folder, so open it as "spent.csv".`,
		"import nosuchmodule":    "nosuchmodule isn't installed here and can't be added",
	} {
		if res, _ := run(code); !strings.Contains(res, want) {
			t.Errorf("%q gave: %s", code, res)
		}
	}
	// What's kept in the folder is the code that ran, readable.
	if _, bad := run(`total = 1 + 2\nprint(total)`); bad {
		t.Error("code with its line ends written out didn't run")
	}
	kept := ""
	for n := 60; n > 0 && kept == ""; n-- {
		kept = b.read("Documents/Chimera/My chat/runs/script-" + jsonNum(n) + ".py")
	}
	if kept != "total = 1 + 2\nprint(total)" {
		t.Errorf("kept as %q", kept)
	}
}

func jsonNum(n int) string { b, _ := json.Marshal(n); return string(b) }
