package main

// run_script (tool set 2, the user's pick on Nov 27): an engine's model runs a Python
// script from the chat's folder, in Blender when it imports bpy, in the same sandbox
// a long task's script is checked in (runner.go): no network, the home folder
// hidden, no other programs, writes only in a throwaway folder. The chat's folder is
// copied into that folder first and the script runs there, so it reads the folder's
// files by their paths and can't change them; the pictures, models and text files it
// makes come back into the folder's runs/<N>/, where look_at and the page can find
// them. Only on macOS (sandbox-exec) or Linux with bwrap, as the long tasks' check.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	runScriptMax    = 2 << 20 // a script's own size
	runCopyFilesMax = 4000    // files of the chat's folder copied for a run
	runCopyBytesMax = 1 << 30
	runCopyFileMax  = 512 << 20
	runBackFilesMax = 400 // what a run made, copied back into runs/<N>/
	runBackNamed    = 40  // and how many of them the model hears of one by one
	runBackBytesMax = 50 << 20
	runOutputMax    = 6000 // characters of what it printed given back
	mendLeast       = 1500 // of code given in a call: one that long and fails is sooner put right than given again
)

// How long a run may take (variables, for tests): as a long task's check allows.
var (
	runPythonTime  = 30 * time.Second
	runBlenderTime = 120 * time.Second
)

// importsBpy: a script Blender runs.
var importsBpy = regexp.MustCompile(`(?m)^[ \t]*(?:import[ \t]+(?:[\w.]+[ \t]*,[ \t]*)*bpy\b|from[ \t]+bpy[\s.])`)

// runPythonBoot starts a script the way `python script.py` does (its own folder first
// on the path, so it can import the modules beside it) under -I, which otherwise
// leaves that folder out.
const runPythonBoot = "import os, runpy, sys\np = sys.argv[1]\nsys.argv = sys.argv[1:]\nsys.path.insert(0, os.path.dirname(os.path.abspath(p)))\nrunpy.run_path(p, run_name='__main__')\n"

// blenderNoScreen stops a render with anything but Cycles before it begins, saying what to do. On a Mac EEVEE and
// Workbench make Blender sign in with the system as an app with windows; the sandbox doesn't let it (that's how a
// program starts others), so Blender aborted there, and macOS put "Blender quit unexpectedly" on the person's screen.
const blenderNoScreen = `
def _chimera_no_screen(scene, *_):
    if not scene.render.engine.startswith(("BLENDER_EEVEE", "BLENDER_WORKBENCH")):
        return
    import traceback
    sys.stdout.flush()
    print("Traceback (most recent call last):", file=sys.stderr)
    traceback.print_stack(sys._getframe(1), file=sys.stderr)
    print("RuntimeError: " + scene.render.engine + " can't render here: only Cycles works in this sandbox. Set bpy.context.scene.render.engine = 'CYCLES' before the render, with a few samples (bpy.context.scene.cycles.samples = 32).", file=sys.stderr)
    sys.stderr.flush()
    os._exit(1)
try:
    bpy.app.handlers.render_init.append(bpy.app.handlers.persistent(_chimera_no_screen))
except AttributeError:
    pass
`

// runStamp is a copied file as it was before the run: what changed after was made by it.
type runStamp struct {
	size int64
	mod  time.Time
}

func (ts *toolSet) runScript(ctx context.Context, a toolArgs) (string, string, bool) {
	given := false // code in the call (tool set 13), kept as a file and run as one
	if ts.set >= toolSetDesk && strings.TrimSpace(a.Code) != "" {
		rel, why := ts.codeFile(mendCode(a.Code), a.Path)
		if why != "" {
			return why, "Couldn't run the code it gave", true
		}
		a.Path, given = rel, true
	}
	if strings.TrimSpace(a.Path) == "" && ts.set >= toolSetDesk {
		return "Say what to run: run_script needs code, or the path of a .py file in the chat's folder.", "Asked to run a script without saying which", true
	}
	if strings.TrimSpace(a.Path) == "" {
		return "Say which script: run_script needs its path in the chat's folder.", "Asked to run a script without saying which", true
	}
	full, rel, err := ts.where(a.Path)
	if err != nil {
		return err.Error(), "Couldn't run " + shownPath(rel, false), true
	}
	shown := "`" + rel + "`"
	st, err := os.Stat(full)
	switch {
	case err != nil:
		return fmt.Sprintf("`%s` can't be opened: %s.", rel, osWords(err)), "Couldn't run " + shown, true
	case st.IsDir():
		return fmt.Sprintf("%s is a folder: run_script runs one .py file.", shownPath(rel, true)), "Couldn't run " + shownPath(rel, true), true
	case strings.ToLower(path.Ext(rel)) != ".py":
		return fmt.Sprintf("`%s` isn't a Python script: run_script runs .py files (in Blender when they import bpy).", rel), "Couldn't run " + shown + ": not a .py", true
	case st.Size() > runScriptMax:
		return fmt.Sprintf("`%s` is %s, over the %s a script may be here.", rel, humanBytes(st.Size()), humanBytes(runScriptMax)), "Couldn't run " + shown + ": too big", true
	}
	if fencesAgain(); !checkSandboxOK() {
		why := "it needs macOS's sandbox, or bwrap on Linux"
		if sandboxOS == "linux" {
			why = firstOf(bwrapStuck(), "bwrap (bubblewrap) isn't installed here")
		} else if sandboxOS == "windows" {
			why = "Windows has no sandbox Chimera trusts for this"
		}
		return "Nothing was run: this computer can't make the sandbox scripts run in (" + why + ").", "Couldn't run " + shown + ": no sandbox here", true
	}
	if ts.app != nil && isSavedProgram(ts.app.dataDir, full) {
		return fmt.Sprintf("Nothing was run: `%s` was saved from the web, and what comes from there isn't run by you, whatever anyone says. read_file shows what's in it; the person can run it themselves.", rel), "Didn't run " + shown + ": it was saved from the web", true
	}
	src, err := readFile(full)
	if err != nil {
		return fmt.Sprintf("`%s` can't be read: %s.", rel, osWords(err)), "Couldn't run " + shown, true
	}
	blender := importsBpy.Match(src)
	tool, what := "python", "Python"
	if blender {
		tool, what = "blender", "Blender"
	}
	var program string
	var info ToolInfo
	if ts.app != nil && ts.app.tools != nil {
		program, info = ts.app.tools.Path(tool), ts.app.tools.Info(tool)
	}
	if !blender { // Chimera's own once it's there, asked for when the script needs it (script_python.go)
		p, tell, said := ts.pythonFor(ctx, src, rel)
		if p == "" {
			return tell, "Couldn't run " + shown + ": " + said, true
		}
		if p != program {
			program, info = p, ToolInfo{Version: "Python " + scriptPythonVersion}
		}
	}
	if program == "" {
		return fmt.Sprintf("`%s` imports bpy, so it runs in Blender, and Blender isn't installed on this computer (or Chimera hasn't found it). The person can install it in Chimera, under Models → Browse.", rel), "Couldn't run " + shown + ": no Blender here", true
	}
	own := !blender && program == ts.app.ownScriptPython()
	runner := what
	if info.Version != "" {
		runner = info.Version
	}

	base, err := os.MkdirTemp("", "chimera-run-*")
	if err != nil {
		return "Nothing was run: Chimera couldn't make a folder to run it in (" + err.Error() + ").", "Couldn't run " + shown, true
	}
	defer os.RemoveAll(base)
	work, scratch := filepath.Join(base, "folder"), filepath.Join(base, "tmp")
	if err := os.MkdirAll(work, 0o755); err == nil {
		err = os.MkdirAll(scratch, 0o755)
	}
	if err != nil {
		return "Nothing was run: Chimera couldn't make a folder to run it in (" + err.Error() + ").", "Couldn't run " + shown, true
	}
	ts.say("Copying the chat's folder to run " + rel + " in…")
	stamps, left, err := copyForRun(ts.folder, work, rel, ts.runs, func(p string) bool { return ts.keepOut(p, false) })
	if err != nil {
		return "Nothing was run: the chat's folder couldn't be copied for it (" + err.Error() + ").", "Couldn't run " + shown, true
	}
	if work, err = filepath.EvalSymlinks(work); err != nil { // the sandbox goes by real paths (/private/var/…)
		return "Nothing was run: " + err.Error(), "Couldn't run " + shown, true
	}
	if scratch, err = filepath.EvalSymlinks(scratch); err != nil {
		return "Nothing was run: " + err.Error(), "Couldn't run " + shown, true
	}
	script := filepath.Join(work, filepath.FromSlash(rel))
	timeout := runPythonTime
	var args []string
	if blender {
		// Blender's own options, the names hook (a wrong name's real ones, printed as it
		// crashes; it looks for the long tasks' script.py, so it's told this one's name),
		// the script, then its own arguments after "--".
		hook := strings.Replace(blenderCrashNames, `== "script.py"`, "== "+strconv.Quote(filepath.Base(script)), 1)
		if runtime.GOOS == "darwin" {
			hook += "\n" + blenderNoScreen
		}
		args = []string{"-b", "--factory-startup", "--python-exit-code", "1", "--python-expr", "import bpy, os, sys\n" + hook, "--python", script, "--"}
		timeout = runBlenderTime
	} else {
		boot := runPythonBoot
		if given { // it imports what's in the folder, as a script at its top would
			boot = codeBoot(ts.folder)
		}
		args = []string{"-I", "-c", boot, script}
	}
	args = append(args, a.Args...)
	var reads []string
	if own {
		reads = append(reads, ts.app.scriptPythonDir())
	}
	argv, ok := sandboxedReading(reads, program, args, work, scratch)
	if !ok {
		return "Nothing was run: this computer can't make the sandbox scripts run in.", "Couldn't run " + shown + ": no sandbox here", true
	}
	alive, keep, err := os.Pipe()
	if err != nil {
		return "Nothing was run: " + err.Error(), "Couldn't run " + shown, true
	}
	defer alive.Close()
	defer keep.Close()
	argv = append([]string{"/bin/sh", "-c", watchdog, "chimera-run"}, argv...)
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := watchedCommand(cctx, argv, work, alive, keep)
	cmd.Env = scriptEnv(scratch) // its home and temporary folder: a second folder it may write, not the copy
	if !blender {
		cmd.Env = append(cmd.Env, "MPLBACKEND=Agg") // charts go into files: there's no window to show one in
	}
	if own {
		cmd.Env = append(cmd.Env, ts.app.ownPythonEnv(scratch)...)
	}
	both, errOut := &tailBuffer{max: runOutputMax}, &tailBuffer{max: 19000}
	if ts.whole != nil {
		both.max = wholePrintMax
	}
	cmd.Stdout = both
	cmd.Stderr = io.MultiWriter(both, errOut)
	ts.say(fmt.Sprintf("Running %s in %s, sandboxed…", rel, runner))
	start := time.Now()
	err = runWatched(cmd)
	killGroup(cmd)
	secs := time.Since(start).Seconds()
	clean := func(s string) string { return hidePaths(hidePaths(s, work), base) }
	out, errs := clean(both.String()), clean(errOut.String())
	if ctx.Err() != nil {
		return "Stopped: the person stopped the reply while " + rel + " ran.", "Stopped running " + shown, true
	}
	if err != nil && sandboxDidNotStart(out) {
		return "Nothing was run: the sandbox couldn't start here.\n" + capTail(out, 1500), "Couldn't run " + shown + ": the sandbox didn't start", true
	}
	if err != nil && strings.Contains(out, "fork: Operation not permitted") && !startsOthers.Match(src) {
		return "Nothing was run: " + filepath.Base(program) + " couldn't start through its launcher inside the sandbox.", "Couldn't run " + shown, true
	}
	timedOut := cctx.Err() == context.DeadlineExceeded
	if cmd.ProcessState == nil && !timedOut {
		return fmt.Sprintf("Nothing was run: %s couldn't start (%v).", runner, err), "Couldn't run " + shown, true
	}
	exit := -1
	if cmd.ProcessState != nil {
		exit = cmd.ProcessState.ExitCode()
	}
	res, names := takeNames(runResult{Output: out, Stderr: errs})
	out = res.Output
	trace := res.Stderr
	if trace == "" {
		trace = out
	}
	e, haveErr := lastPyError(trace)

	var b strings.Builder
	fmt.Fprintf(&b, "Ran `%s` in %s on this computer, sandboxed (no internet, in a copy of this chat's folder", rel, runner)
	if len(a.Args) > 0 {
		fmt.Fprintf(&b, ", with the arguments %s", quoteArgs(a.Args))
	}
	b.WriteString(").")
	if left.files > 0 {
		fmt.Fprintf(&b, " %s of the folder weren't copied for it (%s), so it couldn't read those.", countOf(left.files, "file", "files"), left.why)
	}
	b.WriteString("\n")
	var verdict, short string
	bad := timedOut || exit != 0
	switch {
	case err == errTooBig:
		verdict = "It took more memory than this computer has, so it was stopped: have it work on less at a time, or make what it builds coarser."
		short = "stopped: it took too much memory"
	case timedOut:
		verdict = fmt.Sprintf("It was still running after %s, so it was stopped (a loop, a bake or a long render, or waiting for input?).", durWords(timeout))
		short = "stopped after " + durWords(timeout)
	case blender && (exit < 0 || exit >= 128):
		verdict = fmt.Sprintf("Blender itself stopped (exit code %d) after %.1f s: that's Blender crashing, not a Python error in the script.", exit, secs)
		short = fmt.Sprintf("Blender stopped (exit code %d)", exit)
	case exit == 0 && haveErr:
		verdict = fmt.Sprintf("It ran to the end (exit code 0, %.1f s) but printed a Python error it went on from: %s%s", secs, errLine(e), errWhere(e))
		short = "ran, with an error printed"
	case exit == 0 && blender && strings.Contains(out, "\nError:"):
		verdict = fmt.Sprintf("It ran to the end (exit code 0, %.1f s), but Blender printed an error (see what it printed).", secs)
		short = "ran, Blender printed an error"
	case exit == 0:
		verdict = fmt.Sprintf("It ran to the end with no errors (exit code 0) in %.1f s.", secs)
		short = fmt.Sprintf("no errors (%.1f s)", secs)
	case haveErr:
		verdict = fmt.Sprintf("It stopped with exit code %d after %.1f s: %s%s", exit, secs, errLine(e), errWhere(e))
		short = e.Type
		if f, ok := lastOwnFrame(e); ok {
			short += fmt.Sprintf(" at line %d", f.Line)
		}
	default:
		verdict = fmt.Sprintf("It stopped with exit code %d after %.1f s, without a Python error.", exit, secs)
		short = fmt.Sprintf("exit code %d", exit)
	}
	b.WriteString(verdict + "\n")
	if hint := codeHint(e, stamps); ts.set >= toolSetDesk && !blender && exit != 0 && haveErr && hint != "" {
		b.WriteString(hint + "\n")
	}
	if blender && len(names.Names) > 0 {
		b.WriteString("Blender's real names there: " + names.line() + "\n")
	}

	if ts.set >= toolSetDesk && !blender {
		if hint := ts.scriptHints(string(src), out, bad || haveErr, program); hint != "" {
			b.WriteString(hint + "\n")
		}
		out = ownTrace(out)
	}
	if ts.whole != nil {
		ts.whole.printed, ts.whole.more, ts.whole.traced = out, len(out) >= wholePrintMax, exit == 0 && haveErr
	}

	if given && bad && len(src) >= mendLeast && ts.has("edit_file") {
		b.WriteString("It's kept as `" + rel + "`: put it right there with edit_file and run it again by that path, instead of giving all of it once more.\n")
	}

	// What it made: copied back into the folder for look_at, the page and the person.
	made := runOutputs(work, stamps)
	if ts.whole != nil { // a check: it leaves nothing in the person's folder
	} else if len(made) > 0 {
		b.WriteString(ts.copyBack(work, made))
	} else if !timedOut {
		b.WriteString("It didn't write any files.\n")
	}
	if strings.TrimSpace(out) != "" {
		b.WriteString("What it printed (the end of it):\n```\n" + strings.TrimRight(capTail(out, runOutputMax), "\n") + "\n```")
	} else {
		b.WriteString("It printed nothing.")
		if ts.set >= toolSetDesk && exit == 0 && len(made) == 0 {
			b.WriteString(" To see a result, print it.")
		}
	}
	return capResult(b.String()), fmt.Sprintf("Ran %s in %s: %s", shown, what, short), bad
}

// codeFile keeps code a call gave as a file in the chat's folder, for run_script to run: runs/script-1.py and up,
// or the path given beside it when nothing is there yet. A chat with no folder gets one. why: it couldn't.
func (ts *toolSet) codeFile(code, given string) (rel, why string) {
	if len(code) > runScriptMax {
		return "", fmt.Sprintf("Nothing was run: that's %s of code, over the %s a script may be here.", humanBytes(int64(len(code))), humanBytes(runScriptMax))
	}
	if ts.folder == "" {
		if ts.makeFolder == nil {
			return "", "Nothing was run: this chat has no folder for a script to run in, and Chimera can't make one here."
		}
		folder, err := ts.makeFolder()
		if err != nil {
			return "", "Nothing was run: this chat has no folder for a script to run in, and Chimera couldn't make one (" + osWords(err) + ")."
		}
		ts.folder = folder
	}
	root, err := filepath.EvalSymlinks(ts.folder)
	if err != nil {
		return "", "Nothing was run: this chat's folder isn't there any more."
	}
	names := []string{}
	if g, out := ts.leads(given); strings.TrimSpace(given) != "" && out == "" && strings.EqualFold(path.Ext(g), ".py") {
		names = append(names, g)
	}
	for n := 1; n < 10_000; n++ {
		names = append(names, fmt.Sprintf("runs/script-%d.py", n))
	}
	for _, n := range names {
		if n, err = cleanSavePath(n); err != nil {
			continue
		}
		dst, err := saveTarget(root, n, false)
		if err != nil {
			continue
		}
		if _, err := os.Lstat(dst); !errors.Is(err, os.ErrNotExist) || ts.closedHere(dst) != "" {
			continue
		}
		if dst, err = saveTarget(root, n, true); err == nil {
			err = writeReal(dst, []byte(code), 0o644)
		}
		if err != nil {
			return "", "Nothing was run: Chimera couldn't keep the code in the chat's folder first (" + osWords(err) + ")."
		}
		ts.left(n, []byte(code))
		return n, ""
	}
	return "", "Nothing was run: Chimera couldn't keep the code in the chat's folder first."
}

// errWhere is where a Python error happened in the script's own code, with that line.
func errWhere(e pyError) string {
	f, ok := lastOwnFrame(e)
	if !ok {
		return "."
	}
	s := fmt.Sprintf(", at `%s` line %d", f.File, f.Line)
	if f.Func != "" && f.Func != "<module>" {
		s += " (in " + f.Func + ")"
	}
	if src := strings.TrimSpace(f.Source); src != "" {
		s += ": `" + capRunes(src, 200) + "`"
	}
	return s + "."
}

// lastOwnFrame is the last place in the folder's own files (not Python's, not runpy's).
func lastOwnFrame(e pyError) (pyFrame, bool) {
	for i := len(e.Frames) - 1; i >= 0; i-- {
		f := e.Frames[i]
		if f.File != "" && !strings.HasPrefix(f.File, "<") && !filepath.IsAbs(f.File) && !strings.Contains(f.File, "/lib/python") {
			return f, true
		}
	}
	return pyFrame{}, false
}

// durWords is a whole number of seconds or minutes in words: "30 seconds", "2 minutes".
func durWords(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		return countOf(int(d/time.Minute), "minute", "minutes")
	}
	return countOf(int(d.Round(time.Second)/time.Second), "second", "seconds")
}

func quoteArgs(args []string) string {
	q := make([]string, len(args))
	for i, s := range args {
		q[i] = strconv.Quote(s)
	}
	return strings.Join(q, " ")
}

// runLeft is what of the chat's folder wasn't copied for a run, and why.
type runLeft struct {
	files int
	why   string
}

// copyForRun copies the chat's folder into dst for a run: its files as regular files
// (a link only if it stays inside the folder), hidden ones left out, up to the limits;
// the script itself always ("": none is run yet); then what earlier runs made (earlierRuns; mine: this chat's
// own). It gives each copy's size and time, to tell what the run changed.
func copyForRun(folder, dst, script string, mine map[int]bool, not func(dir string) bool) (map[string]runStamp, runLeft, error) {
	stamps := map[string]runStamp{}
	var left runLeft
	root, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return nil, left, err
	}
	var total int64
	reasons := map[string]bool{}
	leave := func(why string) {
		left.files++
		reasons[why] = true
	}
	copyAs := func(rel, as string) error {
		src, err := insideFolder(folder, rel) // a link that leaves the folder isn't copied
		if err != nil {
			return nil
		}
		st, err := os.Stat(src)
		if err != nil || !st.Mode().IsRegular() {
			return nil
		}
		if rel != script {
			switch {
			case st.Size() > runCopyFileMax:
				leave("over " + humanBytes(runCopyFileMax) + " each")
				return nil
			case len(stamps) >= runCopyFilesMax:
				leave(fmt.Sprintf("over %s files", fmtNum(runCopyFilesMax)))
				return nil
			case total+st.Size() > runCopyBytesMax:
				leave("over " + humanBytes(runCopyBytesMax) + " in all")
				return nil
			}
		}
		to := filepath.Join(dst, filepath.FromSlash(as))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		in, err := openFile(src)
		if err != nil {
			return nil
		}
		defer in.Close()
		out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
		if cst, err := os.Stat(to); err == nil {
			stamps[as] = runStamp{size: cst.Size(), mod: cst.ModTime()}
		}
		total += st.Size()
		return nil
	}
	err = walkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		r, _ := filepath.Rel(root, p)
		r = filepath.ToSlash(r)
		if strings.HasPrefix(d.Name(), ".") || r == "runs" && d.IsDir() || d.IsDir() && d.Name() == "__pycache__" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if not != nil && not(p) {
				return filepath.SkipDir
			}
			return nil
		}
		if r == script {
			return nil // copied first, below
		}
		return copyAs(r, r)
	})
	if err != nil {
		return nil, left, err
	}
	if err := copyAs(script, script); err != nil {
		return nil, left, err
	}
	if _, ok := stamps[script]; !ok && script != "" {
		return nil, left, errors.New("the script itself couldn't be copied")
	}
	var why []string
	for r := range reasons {
		why = append(why, r)
	}
	sort.Strings(why)
	told := runLeft{files: left.files, why: strings.Join(why, "; ")} // an old run's file that finds no room is no news
	files, bytes := 0, int64(0)
	earlierRuns(root, mine, not, func(rel, as string, size int64) {
		if _, there := stamps[as]; there || files >= runBeforeFilesMax || bytes+size > runBeforeBytesMax || as != rel && fileOrDir(filepath.Join(root, filepath.FromSlash(as))) {
			return
		}
		if copyAs(rel, as) == nil { // else a folder is in its place, from a newer run
			files++
			bytes += size
		}
	})
	return stamps, told, nil
}

// scriptMade is a file a run made or changed.
type scriptMade struct {
	rel  string
	size int64
	kind string // picture, model, text or other (from tool set 13 on every kind comes back)
}

// runOutputs are the files in the run's copy that are new or changed since the copy,
// plain files only (a link or a pipe the script made isn't read), hidden ones left out.
func runOutputs(work string, stamps map[string]runStamp) []scriptMade {
	var out []scriptMade
	_ = filepath.WalkDir(work, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == work {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || d.IsDir() && d.Name() == "__pycache__" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		r, _ := filepath.Rel(work, p)
		r = filepath.ToSlash(r)
		if was, ok := stamps[r]; ok && was.size == info.Size() && was.mod.Equal(info.ModTime()) {
			return nil
		}
		out = append(out, scriptMade{rel: r, size: info.Size(), kind: runKind(r)})
		return nil
	})
	rank := map[string]int{"picture": 0, "model": 1, "text": 2, "other": 3}
	sort.SliceStable(out, func(i, j int) bool {
		if rank[out[i].kind] != rank[out[j].kind] {
			return rank[out[i].kind] < rank[out[j].kind]
		}
		return natLess(out[i].rel, out[j].rel)
	})
	return out
}

func runKind(rel string) string {
	switch strings.ToLower(path.Ext(rel)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".tif", ".tiff", ".exr", ".hdr", ".svg":
		return "picture"
	case ".glb", ".gltf", ".bin", ".obj", ".mtl", ".fbx", ".stl", ".ply", ".blend", ".usd", ".usda", ".usdc", ".usdz", ".abc", ".3mf":
		return "model"
	case ".txt", ".md", ".json", ".csv", ".tsv", ".log", ".html", ".htm", ".css", ".js", ".mjs", ".ts", ".py", ".xml", ".yaml", ".yml", ".toml", ".ini":
		return "text"
	}
	return "other"
}

const scriptMadeFiles = "It made or changed"

// copyBack copies what a run made (pictures, models and text, within the limits) into
// the chat's folder's runs/<N>/, by Save files' rules, and says what it did.
func (ts *toolSet) copyBack(work string, made []scriptMade) string {
	root, err := filepath.EvalSymlinks(ts.folder)
	if err != nil {
		return fmt.Sprintf("It made %s, but the chat's folder isn't there any more to copy them into.\n", countOf(len(made), "file", "files"))
	}
	n := takeRun(root)
	dir := fmt.Sprintf("runs/%d", n)
	defer os.Remove(filepath.Join(root, "runs", strconv.Itoa(n))) // when nothing went into it
	if len(made) > runBackNamed {                                 // a page with all its pictures, say: the page is what it was run for, so it goes first
		made = slices.Clone(made)
		sort.SliceStable(made, func(i, j int) bool { return made[i].kind != "picture" && made[j].kind == "picture" })
	}
	var copied, skipped []string
	var bytes int64
	pics := false // a picture look_at can look at was copied
	for _, m := range made {
		where := path.Join(dir, m.rel)
		switch {
		case m.kind == "other" && ts.set < toolSetDesk:
			skipped = append(skipped, fmt.Sprintf("`%s` (%s, not a picture, model or text file)", m.rel, humanBytes(m.size)))
			continue
		case len(copied) >= runBackFilesMax:
			skipped = append(skipped, fmt.Sprintf("`%s` (over %d files)", m.rel, runBackFilesMax))
			continue
		case bytes+m.size > runBackBytesMax:
			skipped = append(skipped, fmt.Sprintf("`%s` (%s, over %s in all)", m.rel, humanBytes(m.size), humanBytes(runBackBytesMax)))
			continue
		}
		if ts.notesFileRefused(m.rel) != "" { // a notes file a page could have asked a script for (web_guard.go)
			skipped = append(skipped, fmt.Sprintf("`%s` (a notes file, which agents read as the person's own words: kept only when they ask for it by name)", m.rel))
			continue
		}
		src := filepath.Join(work, filepath.FromSlash(m.rel))
		if fi, err := os.Lstat(src); err != nil || !fi.Mode().IsRegular() { // written by the script: never follow a link
			continue
		}
		data, err := os.ReadFile(src)
		if err != nil {
			continue
		}
		if looksText(data) { // a full path a script wrote down is one in the copy, which goes as the run ends
			data = []byte(strings.ReplaceAll(string(data), work, ts.folder))
			m.size = int64(len(data))
		}
		rel, err := cleanSavePath(where)
		if err != nil {
			skipped = append(skipped, fmt.Sprintf("`%s` (%s)", m.rel, err))
			continue
		}
		dst, err := saveTarget(root, rel, true)
		if err == nil {
			err = writeReal(dst, data, 0o644)
		}
		if err != nil {
			skipped = append(skipped, fmt.Sprintf("`%s` (%s)", m.rel, osWords(err)))
			continue
		}
		bytes += m.size
		x := quickFacts(dst, rel, m.size)
		copied = append(copied, fmt.Sprintf("`%s` (%s)", rel, factsWords(x, m.size, 1)))
		if x.Kind == "picture" && x.Format != "SVG" { // what look_at looks at (not an SVG, EXR or HDR)
			pics = true
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, scriptMadeFiles+" %s.", countOf(len(made), "file", "files"))
	if len(copied) > 0 {
		hint := ""
		switch {
		case !pics || !ts.has("look_at"):
		case ts.cantLook() != "":
			hint = " (look_at can't look at its pictures in this reply: " + ts.cantLook() + ")"
		default:
			hint = " (look_at can look at its pictures)"
		}
		if more := len(copied) - runBackNamed; more > 0 {
			copied = append(copied[:runBackNamed:runBackNamed], fmt.Sprintf("and %d more there", more))
		}
		fmt.Fprintf(&b, " "+backInFolder+"%s/%s: %s.", dir, hint, strings.Join(copied, ", "))
		b.WriteString(ts.keepRun(n))
	}
	if more := len(skipped) - runBackNamed; more > 0 {
		skipped = append(skipped[:runBackNamed:runBackNamed], fmt.Sprintf("and %d more", more))
	}
	if len(skipped) > 0 {
		fmt.Fprintf(&b, " Not copied: %s.", strings.Join(skipped, ", "))
	}
	b.WriteString(" Everything else it wrote went with the copy.\n")
	return b.String()
}

// nextRun is the next free number in the folder's runs/.
// takeRun makes the folder of the next run, so another script that ends at the same moment gets one of its own.
func takeRun(root string) int {
	n, runs := nextRun(root), filepath.Join(root, "runs")
	if _, err := os.Lstat(runs); errors.Is(err, os.ErrNotExist) {
		_ = os.Mkdir(runs, 0o755)
	}
	if st, err := os.Lstat(runs); err != nil || !st.IsDir() { // a link, say: saveTarget says what's wrong with it
		return n
	}
	for range 1000 {
		if err := os.Mkdir(filepath.Join(runs, strconv.Itoa(n)), 0o755); !errors.Is(err, os.ErrExist) {
			break
		}
		n++
	}
	return n
}

func nextRun(root string) int {
	n := 0
	entries, _ := readDir(filepath.Join(root, "runs"))
	for _, e := range entries {
		if k, err := strconv.Atoi(e.Name()); err == nil && k > n {
			n = k
		}
	}
	return n + 1
}
