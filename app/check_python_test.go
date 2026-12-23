//go:build !windows

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A long task's Python script is checked on a computer with no Python of its own once Chimera has brought one for
// scripts, as run_script runs there. A computer that has one goes on as it did.
func TestALongTasksScriptIsCheckedInChimerasOwnPython(t *testing.T) {
	if !canGetScriptPython() {
		t.Skip("none to get here")
	}
	theirs := realPython(t)
	fakeScriptPython(t, theirs)
	a := checkApp(t, Config{CheckResults: true})
	delete(a.tools.ext, "python")
	a.assetTools = NewAssetTools(a)
	check := func(script string) (string, resultCheck, runResult) {
		t.Helper()
		runner, why := a.scriptBlocker("run_python", script)
		if why != "" {
			return why, resultCheck{}, runResult{}
		}
		res := a.checkScript(context.Background(), "run_python", "a script", script)
		return "", judgeRun("run_python", runner, "a script", script, res), res
	}
	// None there and none brought yet: nothing is fetched for a check, and it says what it always said.
	if why, _, _ := check("print(1)\n"); why != "Python isn't installed on this computer" || a.ownScriptPython() != "" {
		t.Fatalf("with no Python at all: %q", why)
	}
	if err := a.getScriptPython(context.Background(), func(string) {}); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(a.dataDir, "config.json")
	if err := os.WriteFile(secret, []byte("THE KEYS"), 0o600); err != nil {
		t.Fatal(err)
	}
	// It runs with what that Python has, in the same sandbox: nothing else of Chimera's data can be read.
	why, c, res := check(`import os, zz_lamps
print(zz_lamps.light())
print(os.environ["MPLBACKEND"], os.path.isdir(os.environ["MPLCONFIGDIR"]))
open(os.path.join(os.environ["MPLCONFIGDIR"], "x"), "w").close()
try:
    print(open(` + inJSON(secret) + `).read())
except OSError:
    print("the rest is hidden")
`)
	if why != "" || c.Outcome != "passed" || c.Runner != "Python "+scriptPythonVersion || !strings.HasSuffix(res.Summary, "(sandboxed: no network or home folder)") ||
		!strings.Contains(res.Output, "the lamps are lit\nAgg True\nthe rest is hidden") {
		t.Fatalf("in Chimera's own: %q %+v\n%s\n%s", why, c, res.Summary, res.Output)
	}
	if _, c, _ = check("import zz_lamps\nprint(zz_lamps.lihgt())\n"); c.Outcome != "failed" || c.Line != 2 || !strings.Contains(c.Error, "AttributeError") ||
		!strings.Contains(crashCritique("run_python", c.Runner, c), "Running the script with Python "+scriptPythonVersion+" ") {
		t.Errorf("a crash there: %+v", c)
	}
	// The person's own Python is used as before, whatever Chimera has brought, also one that's too old for a check.
	a.tools.ext["python"] = ToolInfo{ID: "python", Have: true, Path: theirs, Version: "Python 3.13.12"}
	why, c, res = check("import os\nprint('MPLBACKEND' in os.environ, 'MPLCONFIGDIR' in os.environ)\nimport zz_lamps\n")
	if why != "" || c.Runner != "Python 3.13.12" || c.Outcome != "unsure" || !strings.Contains(res.Output, "False False") || !strings.Contains(res.Output, "No module named 'zz_lamps'") {
		t.Errorf("in the person's own: %q %+v\n%s", why, c, res.Output)
	}
	a.tools.ext["python"] = ToolInfo{ID: "python", Have: true, Path: theirs, Version: "Python 3.9.6"}
	if why, _, _ = check("print(1)\n"); why != "Python 3.9.6 here is older than Python 3.10" {
		t.Errorf("an old one of the person's: %q", why)
	}
	// The library's test runs, which go through the same place, have it too.
	delete(a.tools.ext, "python")
	a.cfg.RunTests = true
	if res := a.runScript(context.Background(), "run_python", "print(6 * 7)\n"); !res.OK || !strings.Contains(res.Output, "42") {
		t.Errorf("a library entry's test: %+v", res)
	}
}
