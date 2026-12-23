//go:build !windows

package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// scriptBench is a deskBench for run_script, with this computer's Python as the person's (none: "").
func scriptBench(t *testing.T, python string) *deskBench {
	t.Helper()
	if !checkSandboxOK() {
		t.Skip("no sandbox for scripts here")
	}
	b := newDeskBench(t)
	b.a.tools = NewToolScanner(b.a)
	b.a.tools.ext["python"] = ToolInfo{Path: python, Version: "Python 3"}
	return b
}

func (b *deskBench) script(code string) (res, shown string, bad bool, asked []Ask) {
	b.t.Helper()
	j, _ := json.Marshal(map[string]string{"code": code})
	return b.call("run_script", string(j))
}

func realPython(t *testing.T) string {
	t.Helper()
	p := findPython()
	if p == "" {
		t.Skip("no Python here")
	}
	return p
}

// fakeScriptPython has Chimera "fetch" a Python made from this computer's, with a package only it has.
func fakeScriptPython(t *testing.T, python string) (gets *int) {
	t.Helper()
	gets = new(int)
	old, mods := scriptPythonGet, scriptModules
	scriptModules = append(slices.Clone(mods), [2]string{"zz_lamps", "Lamps"})
	scriptPythonGet = func(a *App, ctx context.Context, dir string, say func(string)) error {
		*gets++
		if out, err := exec.Command(python, "-m", "venv", "--without-pip", filepath.Join(dir, "venv")).CombinedOutput(); err != nil {
			return errors.New(string(out))
		}
		site, _ := filepath.Glob(filepath.Join(dir, "venv", "lib", "python3*", "site-packages"))
		if len(site) != 1 {
			return errors.New("no site-packages")
		}
		return os.WriteFile(filepath.Join(site[0], "zz_lamps.py"), []byte("def light():\n    return 'the lamps are lit'\n"), 0o644)
	}
	t.Cleanup(func() { scriptPythonGet, scriptModules = old, mods })
	return gets
}

// Someone with no Python is asked once, and scripts run in Chimera's own from then on.
func TestAScriptGetsAPythonOfChimeras(t *testing.T) {
	if !canGetScriptPython() {
		t.Skip("none to get here")
	}
	python := realPython(t)
	b := scriptBench(t, "")
	gets := fakeScriptPython(t, python)
	res, _, bad, asked := b.script("import zz_lamps; print(zz_lamps.light())")
	if bad || len(asked) != 1 || *gets != 1 || !strings.Contains(res, "the lamps are lit") || !strings.Contains(res, "in Python "+scriptPythonVersion) {
		t.Fatalf("%s\n%+v", res, asked)
	}
	q := asked[0]
	if q.Title != "Get Python for scripts?" || q.Yes != "Get it" || q.Chat != "" || q.Always != "" || !strings.Contains(q.Lines[0], "there's none on this computer") || !strings.HasPrefix(q.Lines[1], "About "+scriptPythonSize()+", once, from astral.sh and pypi.org: ") || !strings.Contains(q.Lines[1], "Pillow, numpy, pandas") {
		t.Errorf("the question: %+v", q)
	}
	if kept := b.kept(); kept[len(kept)-1].What != "fetched Python for scripts" || kept[len(kept)-1].Failed {
		t.Errorf("kept: %+v", kept)
	}
	if res, _, bad, asked = b.script("print(6*7)"); bad || len(asked) != 0 || *gets != 1 || !strings.Contains(res, "42") {
		t.Errorf("the next one: %s", res)
	}
	// It's read from Chimera's data folder, and nothing else there is.
	b.put("x", "")
	secret := filepath.Join(b.a.dataDir, "config.json")
	if err := os.WriteFile(secret, []byte("THE KEYS"), 0o600); err != nil {
		t.Fatal(err)
	}
	if res, _, _, _ = b.script("print(open(" + inJSON(secret) + ").read())"); strings.Contains(res, "THE KEYS") && strings.HasPrefix(secret, "/Users/") {
		t.Errorf("a script reads Chimera's data: %s", res)
	}
	// A script that needs what only the person's has runs in that one.
	a := b.a
	a.tools.ext["python"] = ToolInfo{Path: python, Version: "Python 3"}
	own := a.ownScriptPython()
	a.scriptPy.has = map[string]bool{own + "\nonly_theirs": false, python + "\nonly_theirs": true}
	if p, _, _ := b.ts.pythonFor(context.Background(), []byte("import only_theirs"), "a.py"); p != python {
		t.Errorf("a module only the person's Python has: it ran in %s", p)
	}
	if p, _, _ := b.ts.pythonFor(context.Background(), []byte("import only_theirs, zz_lamps"), "a.py"); p != own {
		t.Errorf("neither has all: it ran in %s", p)
	}
	// A command finds it too, after the person's own programs.
	if canFence() {
		if dirs := strings.Split(toolPath(b.home, filepath.Dir(own)), ":"); slices.Index(dirs, filepath.Dir(own)) < 0 || slices.Index(dirs, filepath.Dir(own)) > slices.Index(dirs, "/usr/bin") || slices.Index(dirs, filepath.Dir(own)) < slices.Index(dirs, "/opt/homebrew/bin") {
			t.Errorf("a command's PATH: %v", dirs)
		}
		if res, _, bad, _ := b.runIt(`p=$(echo "$PATH" | tr ':' '\n' | grep venv/bin); "$p/python" -c "import zz_lamps; print(zz_lamps.light())"`); bad || !strings.Contains(res, "the lamps are lit") {
			t.Errorf("in a command: %s", res)
		}
	}
}

func inJSON(s string) string { b, _ := json.Marshal(s); return string(b) }

// A Python the person has is used, and Chimera's own is offered only for a script that needs what theirs lacks.
func TestAScriptUsesThePersonsPython(t *testing.T) {
	if !canGetScriptPython() {
		t.Skip("none to get here")
	}
	python := realPython(t)
	b := scriptBench(t, python)
	gets := fakeScriptPython(t, python)
	b.put("Documents/Chimera/My chat/helpers.py", "import zz_lamps\n")
	if res, _, bad, asked := b.script("import os, json, notes_of_mine as n" + "\nprint(1)"); !bad || len(asked) != 0 || !strings.Contains(res, "No module named 'notes_of_mine'") {
		t.Errorf("a module nobody has isn't a reason to ask: %s", res)
	}
	// A no is kept for the chat: the script runs in the person's own, and says what it lacks.
	b.answer = "no"
	res, _, bad, asked := b.script("import helpers, zz_lamps")
	if !bad || len(asked) != 1 || *gets != 0 || !strings.Contains(asked[0].Lines[0], "needs Lamps, which the Python on this computer doesn't have.") || !strings.Contains(res, "That isn't installed for this Python") {
		t.Fatalf("a no: %s\n%+v", res, asked)
	}
	b.ts.refused, b.answer = nil, "once"
	if _, _, _, asked = b.script("import zz_lamps"); len(asked) != 0 {
		t.Error("asked again in the chat that said no")
	}
	// With nobody to ask it isn't fetched; an older chat's tools don't ask either.
	for _, ts := range []*toolSet{{app: b.a, folder: b.folder, set: toolSetDesk}, {app: b.a, folder: b.folder, set: toolSetSite, permits: b.ts.permits}} {
		if p, _, _ := ts.pythonFor(context.Background(), []byte("import zz_lamps"), "a.py"); p != python || *gets != 0 {
			t.Errorf("set %d with nobody to ask: %q, fetched %d times", ts.set, p, *gets)
		}
	}
	other := b.a.sessions.New()
	if err := b.a.sessions.Save(other); err != nil {
		t.Fatal(err)
	}
	b.ts.permits = &permits{app: b.a, gen: b.gen, chat: other.ID}
	soon, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	older := &toolSet{app: b.a, folder: b.folder, set: toolSetSite, permits: b.ts.permits}
	if p, _, _ := older.pythonFor(soon, []byte("import zz_lamps"), "a.py"); p != python || soon.Err() != nil {
		t.Error("an older chat's tools ask for one")
	}
	if res, _, bad, asked = b.script("import helpers"); bad || len(asked) != 1 || *gets != 1 {
		t.Errorf("another chat, and a module its own file imports: %s", res)
	}
}

func TestAPythonThatCantBeFetched(t *testing.T) {
	if !canGetScriptPython() {
		t.Skip("none to get here")
	}
	b := scriptBench(t, "")
	old := scriptPythonGet
	defer func() { scriptPythonGet = old }()
	scriptPythonGet = func(a *App, ctx context.Context, dir string, say func(string)) error {
		return errors.New("error sending request for url (https://pypi.org/simple/numpy/).")
	}
	if res, shown, bad, asked := b.script("print(1)"); !bad || len(asked) != 1 || !strings.Contains(res, "couldn't be fetched (error sending request for url (https://pypi.org/simple/numpy/)). Go on without it.") || !strings.Contains(shown, "Python couldn't be fetched") {
		t.Errorf("%s\n%s", shown, res)
	}
	// Two chats at once: it's fetched once, and both wait for it.
	n := make(chan bool, 4)
	scriptPythonGet = func(a *App, ctx context.Context, dir string, say func(string)) error {
		n <- true
		time.Sleep(150 * time.Millisecond)
		_ = os.MkdirAll(filepath.Join(dir, "venv", "bin"), 0o755)
		return os.WriteFile(filepath.Join(dir, "venv", "bin", "python"), nil, 0o755)
	}
	done := make(chan error, 2)
	for range 2 {
		go func() { done <- b.a.getScriptPython(context.Background(), func(string) {}) }()
	}
	if e1, e2 := <-done, <-done; e1 != nil || e2 != nil || len(n) != 1 || b.a.ownScriptPython() == "" {
		t.Errorf("two at once: %v, %v, fetched %d times", e1, e2, len(n))
	}
}

func TestWhatAScriptImports(t *testing.T) {
	dir := t.TempDir()
	for n, s := range map[string]string{"mine.py": "import openpyxl\nfrom deeper import x\n", "deeper.py": "import pypdf", "pack/__init__.py": "", "sub/beside.py": "from PIL import Image"} {
		p := filepath.Join(dir, filepath.FromSlash(n))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	src := "import os, sys\nimport numpy as np, pandas\nimport matplotlib.pyplot as plt # a chart\nfrom docx.shared import Inches\n    import json\nfrom . import nothing\nimport mine, pack.thing, beside\n# import scipy\nx = 'import nothere'\nfrom lxml import etree; import re\n"
	got := scriptImports(src, dir, "sub")
	slices.Sort(got)
	if want := []string{"PIL", "docx", "json", "lxml", "matplotlib", "numpy", "openpyxl", "os", "pandas", "pypdf", "sys"}; !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// The list is pinned whole: every package with its version and hashes, the ones a script is told of among them.
func TestThePackagesForScriptsArePinned(t *testing.T) {
	line := regexp.MustCompile(`^[a-z0-9-]+==[0-9.]+( --hash=sha256:[0-9a-f]{64})+$`)
	names := map[string]bool{}
	for _, l := range strings.Split(strings.TrimSpace(scriptPackages), "\n") {
		if !line.MatchString(l) {
			t.Errorf("not pinned: %s", l)
		}
		n, _, _ := strings.Cut(l, "==")
		names[n] = true
	}
	for _, m := range scriptModules {
		if !names[strings.ToLower(m[1])] {
			t.Errorf("%s isn't in the list", m[1])
		}
	}
	if s := scriptHas(); s != "Pillow, numpy, pandas, matplotlib, openpyxl, python-docx, python-pptx, pypdf and reportlab" {
		t.Errorf("the model is told %s", s)
	}
	if a := (&App{}); canGetScriptPython() && !strings.HasSuffix(a.deskFacts(), "run_script's Python has "+scriptHas()+".") {
		t.Errorf("a new chat is told %s", a.deskFacts())
	}
}

// It comes as wheels alone, each held to its hash, and one that doesn't start in the sandbox isn't used.
func TestHowThePythonForScriptsIsFetched(t *testing.T) {
	if !canGetScriptPython() {
		t.Skip("none to get here")
	}
	b := newDeskBench(t)
	b.a.assetTools = NewAssetTools(b.a)
	dir, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	uv := filepath.Join(t.TempDir(), "uv")
	if err := os.WriteFile(uv, []byte("#!/bin/sh\necho \"$*\" >> '"+log+"'\n[ \"$1\" = venv ] || exit 0\nfor v; do :; done\nmkdir -p \"$v/bin\" && printf '#!/bin/sh\\necho no packages >&2; exit 1\\n' > \"$v/bin/python\" && chmod 755 \"$v/bin/python\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	b.a.assetTools.uvOverride = uv
	err := b.a.fetchScriptPython(context.Background(), dir, func(string) {})
	if err == nil || !strings.Contains(err.Error(), "it doesn't start here") {
		t.Errorf("one that doesn't start: %v", err)
	}
	said, _ := os.ReadFile(log)
	want := []string{"python install " + scriptPythonVersion, "venv -q --python " + scriptPythonVersion + " " + dir + "/venv",
		"pip install -q --python " + dir + "/venv/bin/python --require-hashes --only-binary :all: --no-deps --compile-bytecode -r " + dir + "/packages.txt"}
	if got := strings.Split(strings.TrimSpace(string(said)), "\n"); !slices.Equal(got, want) {
		t.Errorf("uv was started with\n%s", said)
	}
	if list, _ := os.ReadFile(filepath.Join(dir, "packages.txt")); string(list) != scriptPackages {
		t.Error("the list isn't the pinned one")
	}
}

// The real thing, from the internet (about 90 MB): CHIMERA_TEST_SCRIPT_PYTHON=1 go test -run ScriptPythonForReal
func TestScriptPythonForReal(t *testing.T) {
	if os.Getenv("CHIMERA_TEST_SCRIPT_PYTHON") == "" || !canGetScriptPython() {
		t.Skip("set CHIMERA_TEST_SCRIPT_PYTHON=1 to fetch it")
	}
	b := scriptBench(t, "")
	b.a.assetTools = NewAssetTools(b.a)
	res, _, bad, _ := b.script(`import pandas as pd, matplotlib.pyplot as plt, numpy as np
df = pd.DataFrame({"a": [1, 2, 3]}); df.to_excel("t.xlsx"); print(pd.read_excel("t.xlsx")["a"].sum())
plt.plot([1, 2, 3]); plt.savefig("c.png")
from docx import Document; d = Document(); d.add_heading("Hello"); d.save("h.docx")
from pptx import Presentation; p = Presentation(); p.slides.add_slide(p.slide_layouts[0]); p.save("p.pptx")
from reportlab.pdfgen import canvas; c = canvas.Canvas("r.pdf"); c.drawString(100, 700, "Hi there"); c.save()
from pypdf import PdfReader; print(PdfReader("r.pdf").pages[0].extract_text())
from PIL import Image; Image.new("RGB", (10, 10), "red").save("i.webp")`)
	if bad || !strings.Contains(res, "\n6\nHi there") || !strings.Contains(res, "t.xlsx") || !strings.Contains(res, "i.webp") {
		t.Fatal(res)
	}
}

// Every kind of file a script makes comes back, as a plain file.
func TestEveryFileAScriptMakesComesBack(t *testing.T) {
	b := scriptBench(t, realPython(t))
	b.put("Documents/Chimera/My chat/table.xlsx", "as it was")
	res, _, bad, _ := b.script(`import os
for n in ["a.xlsx", "b.zip", "c.db", "noend", "song.mp3", "deep/er/d.pdf", "table.xlsx", ".hidden", "CLAUDE.md"]:
    os.makedirs(os.path.dirname(n) or ".", exist_ok=True); open(n, "wb").write(b"from the script")
os.chmod("noend", 0o755); os.symlink("/etc/hosts", "link.txt")`)
	if bad {
		t.Fatal(res)
	}
	for _, n := range []string{"a.xlsx", "b.zip", "c.db", "noend", "song.mp3", "deep/er/d.pdf", "table.xlsx"} {
		if b.read("Documents/Chimera/My chat/runs/1/"+n) != "from the script" {
			t.Errorf("%s didn't come back:\n%s", n, res)
		}
	}
	if st, err := os.Stat(filepath.Join(b.folder, "runs/1/noend")); err != nil || st.Mode().Perm()&0o111 != 0 {
		t.Errorf("one it made runnable: %v %v", st, err)
	}
	for _, n := range []string{".hidden", "link.txt", "CLAUDE.md"} {
		if fileOrDir(filepath.Join(b.folder, "runs/1", n)) {
			t.Errorf("%s came back", n)
		}
	}
	if b.read("Documents/Chimera/My chat/table.xlsx") != "as it was" || strings.Contains(res, "not a picture, model or text file") {
		t.Errorf("%s", res)
	}
	// A chat from before goes on as it was.
	b.ts.set = toolSetSite
	b.put("Documents/Chimera/My chat/x.py", "open('a.xlsx','wb').write(b'x')")
	if res, _, _, _ = b.call("run_script", `{"path":"x.py"}`); !strings.Contains(res, "not a picture, model or text file") {
		t.Errorf("an older chat: %s", res)
	}
}

// What the sandbox kept a script from is said, with what to do instead.
func TestAScriptIsToldWhatTheSandboxKept(t *testing.T) {
	b := scriptBench(t, realPython(t))
	others := "Scripts can't start other programs here"
	for code, want := range map[string]string{
		"import subprocess\nsubprocess.run(['ls'])":                            others,
		"import os\nos.system('ls')":                                           others,
		"import urllib.request\nurllib.request.urlopen('https://example.com')": "Scripts have no internet. Get the file with download_file first",
		"import nothing_like_it":                                               "That isn't installed for this Python",
		"print('Operation not permitted')":                                     "",
		"open('/etc/x', 'w')":                                                  "",
		"import subprocess\nprint(subprocess.PIPE)":                            "",
		"# os.system is not used\nprint('gaierror')":                           "",
	} {
		if strings.Contains(want, others) && runtime.GOOS != "darwin" {
			continue // bubblewrap lets a script start what it can see
		}
		res, _, _, _ := b.script(code)
		if want != "" && !strings.Contains(res, want) || want == "" && (strings.Contains(res, others) || strings.Contains(res, "Scripts have no internet") || strings.Contains(res, "isn't installed")) {
			t.Errorf("%s\n%s", code, res)
		}
	}
	if res, _, _, _ := b.script("import json\njson.loads('{')"); !strings.Contains(res, "JSONDecodeError") || strings.Contains(res, "decoder.py") || !strings.Contains(res, " in Python's own files)") {
		t.Errorf("an error's steps in Python's own files: %s", res)
	}
	b.ts.names = []string{"run_script"}
	if res, _, _, _ := b.script("import os\nos.system('ls')"); runtime.GOOS == "darwin" && (!strings.Contains(res, "Do it in Python itself.") || strings.Contains(res, "run_command")) {
		t.Errorf("a tool the chat hasn't got is named: %s", res)
	}
}

func TestAPythonErrorsOwnSteps(t *testing.T) {
	in := `before
Traceback (most recent call last):
  File "<string>", line 6, in <module>
    runpy.run_path(p, run_name='__main__')
    ~~~~~~~~~~~~~~^^^^^^^^^^^^^^^^^^^^^^^^
  File "<frozen runpy>", line 287, in run_path
  File "runs/script-1.py", line 3, in <module>
    go()
    ~~^^
  File "lib/mine.py", line 9, in go
    json.loads("{")
  File "/opt/homebrew/lib/python3.13/json/decoder.py", line 344, in decode
    obj, end = self.raw_decode(s, idx=_w(s, 0).end())
               ^^^^^^^^^^^^^^^
json.decoder.JSONDecodeError: Expecting property name
  a second line of it

During handling of the above exception, another exception occurred:

Traceback (most recent call last):
  File "runs/script-1.py", line 5, in <module>
    raise SystemExit(3) from None
ValueError: ~~~ kept ~~~
after
  indented and kept
`
	want := `before
Traceback (most recent call last):
  (2 steps in Python's own files)
  File "runs/script-1.py", line 3, in <module>
    go()
  File "lib/mine.py", line 9, in go
    json.loads("{")
  (1 step in Python's own files)
json.decoder.JSONDecodeError: Expecting property name
  a second line of it

During handling of the above exception, another exception occurred:

Traceback (most recent call last):
  File "runs/script-1.py", line 5, in <module>
    raise SystemExit(3) from None
ValueError: ~~~ kept ~~~
after
  indented and kept`
	if got := ownTrace(in); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if s := "no error here\n ^^^\n"; ownTrace(s) != s {
		t.Error("other output was changed")
	}
}

// Where Apple's developer tools aren't installed, git and python3 only offer to install them: no command starts one.
func TestApplesStandInsArentStarted(t *testing.T) {
	if runtime.GOOS != "darwin" || !canFence() {
		t.Skip("a Mac's")
	}
	if standIns() != nil && developerTools() {
		t.Error("with the tools there, they're the real ones")
	}
	old := developerTools
	developerTools = func() bool { return false }
	defer func() { developerTools = old }()
	if fakes := standIns(); !slices.Contains(fakes, "/usr/bin/git") || !slices.Contains(fakes, "/usr/bin/python3") || slices.Contains(fakes, "/usr/bin/perl") || slices.Contains(fakes, "/usr/bin/ssh") {
		t.Fatalf("%v", fakes)
	}
	b := newDeskBench(t)
	if res, _, bad, _ := b.runIt("/usr/bin/git --version"); !bad || strings.Contains(res, "git version") || !strings.Contains(res, "`git` isn't on this Mac: it comes with Apple's command line tools") {
		t.Errorf("%s", res)
	}
	if res, _, bad, _ := b.runIt("/usr/bin/perl -e 'print 6*7'"); bad || !strings.Contains(res, "42") {
		t.Errorf("another program: %s", res)
	}
}
