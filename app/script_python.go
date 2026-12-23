package main

// Chimera's own Python for scripts (run_script). Someone who only downloaded Chimera may have none, and the ones
// people have rarely hold what everyday scripts want: spreadsheets, documents, charts, pictures. So the first time
// a script needs it, Chimera asks once and fetches one of its own: a pinned Python and a short pinned list of
// packages, as wheels alone (nothing is built or run to install them), each held to its hash (script_python.txt).
// It's kept in Chimera's data folder and used by run_script alone, in the sandbox scripts always run in. A Python
// the person has goes on being used until then, and after that for a script that needs something only it has.

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

//go:embed script_python.txt
var scriptPackages string

const (
	scriptPythonVersion = "3.12.15"
	scriptPythonRoom    = 1200 << 20 // free on the disk before it's fetched: it takes about 310 MB, and as much again on the way
)

// scriptModules are the packages of the list by the name a script imports them by, and by the one people know.
var scriptModules = [][2]string{{"PIL", "Pillow"}, {"numpy", "numpy"}, {"pandas", "pandas"}, {"matplotlib", "matplotlib"}, {"openpyxl", "openpyxl"}, {"docx", "python-docx"},
	{"pptx", "python-pptx"}, {"pypdf", "pypdf"}, {"reportlab", "reportlab"}}

// scriptBeside come along with those.
var scriptBeside = []string{"lxml", "xlsxwriter", "dateutil", "fontTools", "charset_normalizer", "tzdata"}

// scriptHas is the list for the model: "Pillow, numpy, … and reportlab".
func scriptHas() string {
	var names []string
	for _, m := range scriptModules {
		names = append(names, m[1])
	}
	return andList(names)
}

// scriptPython keeps what's known of Pythons for scripts.
type scriptPython struct {
	mu   sync.Mutex
	busy chan struct{}   // closed when the one that's being fetched is there, or isn't
	no   map[string]bool // the chats whose person didn't want it
	has  map[string]bool // a Python's program and a module: whether it's there
}

func (a *App) scriptPythonDir() string { return filepath.Join(a.dataDir, "python") }

// ownScriptPython is Chimera's own Python for scripts ("": not there yet).
func (a *App) ownScriptPython() string {
	if a == nil || a.dataDir == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(a.scriptPythonDir(), "ready.json"))
	var r struct {
		Program string `json:"program"`
	}
	if err != nil || json.Unmarshal(b, &r) != nil || r.Program == "" {
		return ""
	}
	if p := filepath.Join(a.scriptPythonDir(), filepath.FromSlash(r.Program)); fileExists(p) {
		return p
	}
	return ""
}

// canGetScriptPython says whether there's a Python for scripts to fetch here: where scripts can run at all, on the
// computers Chimera is built for.
func canGetScriptPython() bool {
	return (runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" || runtime.GOOS == "linux" && runtime.GOARCH == "amd64") && checkSandboxOK()
}

func scriptPythonSize() string {
	if runtime.GOOS == "linux" {
		return "120 MB"
	}
	return "90 MB"
}

// ---------- which one a script runs in ----------

// pythonFor is the Python a script runs in, and what Chimera has to say when there's none (tell, for the model; shown,
// for the page). It asks the person for one when the script needs it.
func (ts *toolSet) pythonFor(ctx context.Context, src []byte, rel string) (program, tell, shown string) {
	a := ts.app
	if a == nil {
		return "", "There's no Python 3 on this computer for run_script to run it with.", "no Python here"
	}
	theirs := ""
	if a.tools != nil {
		theirs = a.tools.Path("python")
	}
	own, needs := a.ownScriptPython(), scriptImports(string(src), ts.folder, path.Dir(rel))
	if own != "" {
		if lacks := a.scriptLacks(ctx, own, needs); len(lacks) > 0 && theirs != "" && len(a.scriptLacks(ctx, theirs, needs)) == 0 {
			return theirs, "", ""
		}
		return own, "", ""
	}
	var want []string // what Chimera's own would have and theirs hasn't
	for _, m := range scriptModules {
		if slices.Contains(needs, m[0]) {
			want = append(want, m[0])
		}
	}
	if theirs != "" {
		want = a.scriptLacks(ctx, theirs, want)
	}
	if theirs != "" && len(want) == 0 || ts.set < toolSetDesk || !canGetScriptPython() {
		if theirs == "" {
			return "", "There's no Python 3 on this computer for run_script to run it with.", "no Python here"
		}
		return theirs, "", ""
	}
	why, err := ts.askForPython(ctx, theirs != "", want)
	if err == nil {
		if err = a.getScriptPython(ctx, ts.say); err == nil {
			ts.did("fetched Python for scripts", why, false)
			return a.ownScriptPython(), "", ""
		}
		ts.did("fetched Python for scripts", why, true)
		if ctx.Err() != nil {
			return "", "Stopped: the person stopped the reply while Python was being fetched.", "stopped"
		}
		if theirs != "" { // the script says what it lacks
			return theirs, "", ""
		}
		return "", "Nothing was run: Python for scripts couldn't be fetched (" + strings.TrimSuffix(err.Error(), ".") + "). Go on without it.", "Python couldn't be fetched"
	}
	if theirs != "" {
		return theirs, "", ""
	}
	return "", "Nothing was run: there's no Python on this computer yet, and " + map[bool]string{true: "the person didn't want one fetched", false: "nobody was there to ask for one"}[ts.permits != nil && ts.permits.gen != nil] +
		". Go on without scripts.", "no Python here"
}

// askForPython asks the person whether Chimera may fetch a Python for scripts. One no holds for the chat.
func (ts *toolSet) askForPython(ctx context.Context, have bool, want []string) (string, error) {
	if ts.permits == nil || ts.permits.gen == nil {
		return "", errNobodyHere
	}
	p := &ts.app.scriptPy
	p.mu.Lock()
	no := p.no[ts.permits.chat]
	p.mu.Unlock()
	if no {
		return "", errSaidNo
	}
	who := ts.engine
	if who == "" {
		who = "the model"
	}
	first := "The script " + who + " wants to run needs Python, and there's none on this computer it can use."
	if have {
		var names []string
		for _, m := range scriptModules {
			if slices.Contains(want, m[0]) {
				names = append(names, m[1])
			}
		}
		first = "The script " + who + " wants to run needs " + andList(names) + ", which the Python on this computer doesn't have."
	}
	how, err := ts.allow(ctx, Grant{What: "Python for scripts", Words: "get Python for scripts"}, Ask{
		Title: "Get Python for scripts?",
		Lines: []string{first, "About " + scriptPythonSize() + ", once, from astral.sh and pypi.org: Python with " + scriptHas() + ". It's kept with Chimera's own files and only runs scripts, in their sandbox."},
		Yes:   "Get it",
	})
	if err != nil && ctx.Err() == nil {
		p.mu.Lock()
		if p.no == nil {
			p.no = map[string]bool{}
		}
		p.no[ts.permits.chat] = true
		p.mu.Unlock()
	}
	return how, err
}

var (
	scriptImport = regexp.MustCompile(`(?m)^[ \t]*import[ \t]+([^\n#;]+)`)
	scriptFrom   = regexp.MustCompile(`(?m)^[ \t]*from[ \t]+([A-Za-z_]\w*)[\w.]*[ \t]+import\b`)
	moduleName   = regexp.MustCompile(`^[A-Za-z_]\w*$`)
)

// scriptImports are the modules a script imports, by their first name, without the ones that are files beside it
// (theirs count too).
func scriptImports(src, folder, dir string) (out []string) {
	seen := map[string]bool{}
	var read func(src string, deep int)
	read = func(src string, deep int) {
		var names []string
		for _, g := range scriptImport.FindAllStringSubmatch(src, -1) {
			for _, part := range strings.Split(g[1], ",") {
				if f := strings.Fields(part); len(f) > 0 {
					n, _, _ := strings.Cut(f[0], ".")
					names = append(names, n)
				}
			}
		}
		for _, g := range scriptFrom.FindAllStringSubmatch(src, -1) {
			names = append(names, g[1])
		}
		for _, n := range names {
			if seen[n] || !moduleName.MatchString(n) || len(seen) > 200 {
				continue
			}
			seen[n] = true
			local := false
			for _, d := range []string{dir, "."} {
				if folder == "" {
					break
				}
				if isDir(filepath.Join(folder, filepath.FromSlash(d), n)) {
					local = true
				} else if b, err := os.ReadFile(filepath.Join(folder, filepath.FromSlash(d), n+".py")); err == nil {
					local = true
					if deep < 4 {
						read(string(b), deep+1)
					}
				}
				if local {
					break
				}
			}
			if !local {
				out = append(out, n)
			}
		}
	}
	read(src, 0)
	return out
}

// scriptLacks are the modules of the list a Python hasn't got.
func (a *App) scriptLacks(ctx context.Context, program string, modules []string) (lacks []string) {
	p := &a.scriptPy
	p.mu.Lock()
	var ask []string
	for _, m := range modules {
		if there, known := p.has[program+"\n"+m]; !known {
			ask = append(ask, m)
		} else if !there {
			lacks = append(lacks, m)
		}
	}
	p.mu.Unlock()
	if len(ask) == 0 {
		return lacks
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// Looks each one up, without importing it.
	cmd := exec.CommandContext(cctx, program, append([]string{"-I", "-c", "import importlib.util as u, sys\nfor m in sys.argv[1:]:\n    try: ok = u.find_spec(m) is not None\n    except Exception: ok = False\n    print(m, ok)"}, ask...)...)
	hideWindow(cmd)
	b, err := cmd.Output()
	if err != nil {
		return lacks // it doesn't say: the script will
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.has == nil {
		p.has = map[string]bool{}
	}
	for _, l := range strings.Split(string(b), "\n") {
		if m, ok, cut := strings.Cut(strings.TrimSpace(l), " "); cut && slices.Contains(ask, m) {
			if p.has[program+"\n"+m] = ok == "True"; ok != "True" {
				lacks = append(lacks, m)
			}
		}
	}
	return lacks
}

// ---------- fetching it ----------

// scriptPythonGet fetches and sets up the Python in dir (tests put a stand-in here).
var scriptPythonGet = (*App).fetchScriptPython

// getScriptPython fetches Chimera's Python for scripts, or waits while another reply does.
func (a *App) getScriptPython(ctx context.Context, say func(string)) error {
	p := &a.scriptPy
	for {
		p.mu.Lock()
		if a.ownScriptPython() != "" {
			p.mu.Unlock()
			return nil
		}
		if p.busy == nil {
			p.busy = make(chan struct{})
			p.mu.Unlock()
			break
		}
		busy := p.busy
		p.mu.Unlock()
		say("Waiting for Python for scripts, which another chat is getting…")
		select {
		case <-busy:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	defer func() {
		p.mu.Lock()
		close(p.busy)
		p.busy = nil
		p.mu.Unlock()
	}()
	defer a.underWay("Python for scripts is being fetched")()
	dir := a.scriptPythonDir()
	if free := diskFreeBytes(a.dataDir); free > 0 && free < scriptPythonRoom {
		return fmt.Errorf("it needs %s free, and there's %s", humanBytes(scriptPythonRoom), humanBytes(free))
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	start := time.Now()
	if err := scriptPythonGet(a, ctx, dir, say); err != nil {
		if ctx.Err() == nil {
			log.Printf("scripts: their Python couldn't be fetched: %v", err)
		}
		return err
	}
	b, _ := json.Marshal(map[string]string{"program": "venv/bin/python", "python": scriptPythonVersion, "packages": shortSum([]byte(scriptPackages))})
	if err := writeFileAtomic(filepath.Join(dir, "ready.json"), b); err != nil {
		return err
	}
	log.Printf("scripts: Python %s with its packages is there (%s)", scriptPythonVersion, time.Since(start).Round(time.Second))
	a.notify()
	return nil
}

func (a *App) fetchScriptPython(ctx context.Context, dir string, say func(string)) error {
	say("Getting Python for scripts…")
	uv, err := a.assetTools.uvPath(ctx, a.assetToolPaths(), &assetJobRun{})
	if err != nil {
		return err
	}
	cache, venv, list := filepath.Join(dir, "fetching"), filepath.Join(dir, "venv"), filepath.Join(dir, "packages.txt")
	if err := os.RemoveAll(venv); err != nil { // half of one, from a stop
		return err
	}
	if err := writeFileAtomic(list, []byte(scriptPackages)); err != nil {
		return err
	}
	run := func(args ...string) error {
		cctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(cctx, uv, args...)
		cmd.Dir = dir
		cmd.Env = []string{"HOME=" + dir, "PATH=/usr/bin:/bin", "LANG=en_US.UTF-8", "TMPDIR=" + os.TempDir(), "NO_COLOR=1", "UV_NO_PROGRESS=1", "UV_NO_CONFIG=1", "UV_CACHE_DIR=" + cache,
			"UV_PYTHON_INSTALL_DIR=" + filepath.Join(dir, "base"), "UV_PYTHON_INSTALL_BIN=0", "UV_PYTHON_PREFERENCE=only-managed", "UV_HTTP_TIMEOUT=60"}
		for _, k := range []string{"https_proxy", "HTTPS_PROXY", "all_proxy", "ALL_PROXY"} { // where the internet is behind one
			if v := os.Getenv(k); v != "" {
				cmd.Env = append(cmd.Env, k+"="+v)
			}
		}
		out := &tailBuffer{max: 4000}
		cmd.Stdout, cmd.Stderr = out, out
		newProcessGroup(cmd)
		cmd.Cancel = func() error { return terminateGroup(cmd) }
		cmd.WaitDelay = 10 * time.Second
		err := cmd.Run()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return errors.New(lastLines(out.String(), 3))
		}
		return nil
	}
	if err := run("python", "install", scriptPythonVersion); err != nil {
		return err
	}
	if err := run("venv", "-q", "--python", scriptPythonVersion, venv); err != nil {
		return err
	}
	say("Getting Python for scripts: its packages…")
	py := filepath.Join(venv, "bin", "python")
	if err := run("pip", "install", "-q", "--python", py, "--require-hashes", "--only-binary", ":all:", "--no-deps", "--compile-bytecode", "-r", list); err != nil {
		return err
	}
	// Tried as scripts run it, which also makes matplotlib's list of fonts: without one it looks at every font again
	// at each run.
	say("Getting Python for scripts: trying it…")
	fonts := filepath.Join(dir, "matplotlib")
	if err := os.MkdirAll(fonts, 0o700); err != nil {
		return err
	}
	var names []string
	for _, m := range scriptModules {
		names = append(names, m[0])
	}
	if err := a.trySandboxed(ctx, py, "import "+strings.Join(names, ", ")+", matplotlib.font_manager, matplotlib.pyplot", fonts); err != nil {
		return fmt.Errorf("it doesn't start here: %w", err)
	}
	if err := os.RemoveAll(cache); err != nil {
		log.Printf("scripts: what fetching their Python left stays: %v", err)
	}
	return nil
}

// trySandboxed runs a line of Python in the scripts' sandbox, with one folder it may write.
func (a *App) trySandboxed(ctx context.Context, py, code, writes string) error {
	tmp, err := os.MkdirTemp("", "chimera-run-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	tmp = resolved(tmp)
	argv, ok := sandboxedReading([]string{a.scriptPythonDir()}, py, []string{"-I", "-c", code}, tmp, writes)
	if !ok {
		return errors.New("there's no sandbox here")
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = tmp, append(scriptEnv(tmp), "MPLBACKEND=Agg", "MPLCONFIGDIR="+resolved(writes))
	out := &tailBuffer{max: 4000}
	cmd.Stdout, cmd.Stderr = out, out
	newProcessGroup(cmd)
	cmd.Cancel = func() error { return terminateGroup(cmd) }
	if err := cmd.Run(); err != nil {
		if s := lastLines(out.String(), 2); s != "" {
			return errors.New(s)
		}
		return err
	}
	return nil
}

// ---------- running a script in it ----------

// sandboxedReading is sandboxedWith with folders the program may read as well: a Python in Chimera's data folder,
// which the sandbox hides with the rest of the home folder.
func sandboxedReading(reads []string, name string, args []string, dir string, rw ...string) ([]string, bool) {
	argv, _, ok := sandboxedWith(name, args, dir, rw...)
	if !ok {
		return nil, false
	}
	switch runtime.GOOS {
	case "darwin": // sandbox-exec -p <profile> <name> …
		var b strings.Builder
		for _, d := range uniquePaths(reads) {
			fmt.Fprintf(&b, " (subpath %s)", sbplQuote(d))
		}
		if b.Len() > 0 {
			argv[2] += "\n(allow file-read*" + b.String() + ")"
		}
	case "linux": // bwrap … --bind <dir> <dir> … -- <name> …
		if filepath.Base(argv[0]) != "bwrap" {
			return nil, len(reads) == 0
		}
		i := slices.Index(argv, "--bind")
		if i < 0 {
			return nil, false
		}
		var in []string
		for _, d := range uniquePaths(reads) {
			in = append(in, "--ro-bind", d, d)
		}
		argv = slices.Insert(argv, i, in...)
	}
	return argv, true
}

// ownPythonEnv is what a script run in Chimera's own Python finds besides: a copy of matplotlib's list of fonts, which
// it wants to be able to write.
func (a *App) ownPythonEnv(scratch string) []string {
	to := filepath.Join(scratch, "matplotlib")
	from := filepath.Join(a.scriptPythonDir(), "matplotlib")
	_ = os.MkdirAll(to, 0o755)
	_ = filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && filepath.Dir(p) == from {
			if b, err := os.ReadFile(p); err == nil && len(b) < 8<<20 {
				_ = os.WriteFile(filepath.Join(to, d.Name()), b, 0o644)
			}
		}
		return nil
	})
	return []string{"MPLCONFIGDIR=" + to}
}

// ---------- what a script's failure likely comes from ----------

var (
	startsOthers = regexp.MustCompile(`\b(?:subprocess|multiprocessing|ProcessPoolExecutor|pexpect|asyncio\.create_subprocess_\w+|os\.(?:system|popen|spawn\w*|exec\w+|fork|posix_spawn\w*))\b`)
	silentStart  = regexp.MustCompile(`\bos\.(?:system|popen)\s*\(`)
	saidNoNet    = regexp.MustCompile(`(?i)gaierror|URLError|ConnectionError|NewConnectionError|nodename nor servname|Name or service not known|Temporary failure in name resolution|Network is unreachable`)
	noModule     = regexp.MustCompile(`ModuleNotFoundError: No module named '([\w.]+)'`)
)

// scriptHints say what the sandbox a script ran in had to do with how it went, and what to do instead: a model
// takes "Operation not permitted" for a fault of its code and tries again.
func (ts *toolSet) scriptHints(src, out string, failed bool, program string) string {
	var hints []string
	has := func(tool string) bool { return ts.names == nil || slices.Contains(ts.names, tool) }
	if runtime.GOOS == "darwin" && (startsOthers.MatchString(src) && failed && strings.Contains(out, "Operation not permitted") || silentStart.MatchString(src)) {
		s := "Scripts can't start other programs here (subprocess, os.system, multiprocessing), so that didn't run. Do it in Python itself"
		if has("run_command") {
			s += ", or start the program with run_command"
		}
		hints = append(hints, s+".")
	}
	if failed && saidNoNet.MatchString(out) {
		s := "Scripts have no internet."
		switch {
		case has("download_file"):
			s += " Get the file with download_file first, then read it here by its path."
		case has("read_url"):
			s += " read_url reads a page."
		}
		hints = append(hints, s)
	}
	if g := noModule.FindStringSubmatch(out); failed && g != nil && program != "" {
		if program == ts.app.ownScriptPython() {
			hints = append(hints, "Beside Python's own modules this Python has "+scriptHas()+", and nothing more can be installed for run_script: do it with those."+ts.documentHint(g[1]))
		} else {
			with := "what comes with Python"
			if strings.HasPrefix(g[1], "pandas") || strings.HasPrefix(g[1], "numpy") {
				with += ", like csv for a table"
			}
			hints = append(hints, "That isn't installed for this Python, and run_script can't install it: do it with "+with+"."+ts.documentHint(g[1]))
		}
	}
	return strings.Join(hints, " ")
}

var (
	traceFrame = regexp.MustCompile(`^  File "([^"]*)", line \d+`)
	traceMarks = regexp.MustCompile(`^\s*[~^]+[~^\s]*$`)
)

// ownTrace is what a script printed with the steps of a Python error that are in Python's own files, or a
// package's, left out: they take most of the room, and the fault is in the script's.
func ownTrace(out string) string {
	if !strings.Contains(out, "Traceback (most recent call last):") {
		return out
	}
	var b strings.Builder
	in, skip, left := false, false, 0
	say := func() {
		if left > 0 {
			fmt.Fprintf(&b, "  (%s in Python's own files)\n", countOf(left, "step", "steps"))
			left = 0
		}
	}
	for _, l := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		switch g := traceFrame.FindStringSubmatch(l); {
		case strings.HasPrefix(strings.TrimSpace(l), "Traceback (most recent call last):"):
			in, skip = true, false
		case in && g != nil:
			if skip = strings.HasPrefix(g[1], "<") || filepath.IsAbs(g[1]); skip {
				left++
			}
		case in && (l == "" || !strings.HasPrefix(l, "  ")):
			in, skip = strings.TrimSpace(l) == "", false
		}
		if skip || in && traceMarks.MatchString(l) {
			continue
		}
		say()
		b.WriteString(l + "\n")
	}
	say()
	return strings.TrimRight(b.String(), "\n")
}
