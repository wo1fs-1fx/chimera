package main

// Running an app's program for a call (apps_call.go). There's no shell in between: the card says what's started and
// with which arguments, a value of the model's is always one whole argument and never one that reads as an option,
// and the rest goes to the program's standard input. The program works in a throwaway folder; what it makes there
// in out/ comes into the chat's folder, under names nothing there has. It ends with the call: by itself, at its
// time limit, when the reply is stopped, or with Chimera.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	appSeconds    = 120                   // a call's time, when its card doesn't say
	appSecondsMax = 3600                  // and the most a card may give it
	appOutMax     = 4 << 20               // bytes of what a program prints that are read
	appNoteMax    = 600                   // bytes of a note of its, or of what to do next
	appFilesOut   = 40                    // files it may make
	appShowMax    = 64 << 20              // a file that's also shown on the reply
	appShows      = 4                     // and how many are: of more, none
	appLooks      = "looks"               // in out/ and in the chat's folder: pictures made to look at, not results
	appSayGap     = 80 * time.Millisecond // between two words on the status line
)

// appSaid is what came of a run.
type appSaid struct {
	ok    bool
	say   string // its words, or what went wrong
	next  string
	notes []string
	rows  []map[string]any // a list it gave
	files []string         // what it made, by its path in out
	out   string
	done  func() // takes its throwaway folder away
}

// appMade is a file an app made, in the chat's folder.
type appMade struct {
	rel, full string
	size      int64
	look      bool // a picture to look at
}

// do runs one action's program with the call's values. The caller calls done when it has the files.
func (c *appCall) do(ctx context.Context, a *appAction) appSaid {
	fail := func(words string) appSaid { return appSaid{say: words, done: func() {}} }
	app := c.ts.app
	runs := filepath.Join(app.dataDir, "app-runs")
	if err := os.MkdirAll(runs, 0o700); err != nil {
		return fail("Chimera couldn't make a folder for it to work in: " + osWords(err) + ".")
	}
	dir, err := os.MkdirTemp(runs, c.card.ID+"-*")
	if err != nil {
		return fail("Chimera couldn't make a folder for it to work in: " + osWords(err) + ".")
	}
	done := func() { _ = os.RemoveAll(dir) }
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	own := *c // its files may be others for this run (ownFiles)
	own.vals = maps.Clone(c.vals)
	r := &appRun{c: &own, a: a, dir: dir, out: filepath.Join(dir, "out"), tmp: filepath.Join(dir, "tmp"), keep: filepath.Join(app.dataDir, "app-files", c.card.ID)}
	for _, d := range []string{r.out, r.tmp, r.keep} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			done()
			return fail("Chimera couldn't make a folder for it to work in: " + osWords(err) + ".")
		}
	}
	if real, err := filepath.EvalSymlinks(r.keep); err == nil {
		r.keep = real
	}
	said := r.run(ctx)
	said.out, said.done = r.out, done
	if said.ok {
		said.files, err = filesIn(r.out)
		if err != nil {
			said.ok, said.say = false, "what it made can't be used: "+err.Error()
		}
	}
	if !said.ok {
		done()
		said.done = func() {}
	}
	return said
}

// appRun is one run of a program.
type appRun struct {
	c    *appCall
	a    *appAction
	line statusLine
	dir  string // the run's own folder
	out  string // where what it makes goes
	tmp  string
	keep string            // kept for the app between calls
	own  map[string]string // the copies it gets of the files it's given, and what those are called
}

func (r *appRun) run(ctx context.Context) appSaid {
	c, app := r.c, r.c.ts.app
	prog, why := r.program()
	if why != "" {
		return appSaid{say: why}
	}
	if why := r.ownFiles(ctx); why != "" {
		return appSaid{say: why}
	}
	args, why := r.args()
	if why != "" {
		return appSaid{say: why}
	}
	send, why := r.send()
	if why != "" {
		return appSaid{say: why}
	}
	if err := r.scripts(); err != nil {
		return appSaid{say: "Chimera couldn't put its script in place: " + osWords(err) + "."}
	}
	argv, drop, ok := r.fenced(prog, args)
	defer drop()
	if !ok {
		return appSaid{say: "this computer has no fence to run it in."}
	}
	secs := r.a.Seconds
	if secs <= 0 {
		secs = c.card.Seconds
	}
	if secs <= 0 {
		secs = appSeconds
	}
	limit := time.Duration(min(secs, appSecondsMax)) * time.Second
	cctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(cctx, argv[0], argv[1:]...)
	cmd.Dir = r.dir
	cmd.Env = r.env()
	cmd.Stdin = bytes.NewReader(send)
	stdout := &limitedBuffer{max: appOutMax}
	cmd.Stdout = stdout
	errs := &appProgress{say: r.say}
	cmd.Stderr = errs
	ans := c.card.answerOf(r.a)
	if ans.Kind == "text" && ans.Each == "" { // a sentence as it goes along is for the person too
		cmd.Stdout = io.MultiWriter(stdout, &appProgress{say: func(l string, _ float64) { errs.heard(); r.say(l, -1) }, all: true})
	}
	newProcessGroup(cmd)                                     // (on Windows, with no window of its own)
	cmd.Cancel = func() error { return terminateGroup(cmd) } // so it can put things away itself
	cmd.WaitDelay = 5 * time.Second
	r.say("", -1)
	defer r.line.end()
	start := time.Now()
	if err := cmd.Start(); err != nil {
		return appSaid{say: "it couldn't be started: " + osWords(err) + "."}
	}
	watch, mem := startWatchdog(cmd, ""), watchMemory(cmd) // it ends with Chimera, however Chimera ends
	busy := make(chan struct{})
	go func() { // how long it's been, while the program says nothing itself
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-busy:
				return
			case <-t.C:
				if errs.spoke() {
					continue
				}
				been := fmtSecs(time.Since(start).Round(time.Second).Seconds())
				if macAsksToo(c.h.path) {
					been += ". If macOS asks whether Chimera may open the folder it's in, click Allow"
				}
				r.say(been, -1)
			}
		}
	}()
	err := cmd.Wait()
	close(busy)
	watch.stop()
	killGroup(cmd) // what it started ends with it
	tooBig := mem.stop()
	halfway := func(why string) appSaid { // it was ended before it could say what it had done
		if r.a.lasts() {
			why += " It may have done it, or part of it, before that: look, or ask the person, before you try again."
		}
		return appSaid{say: why}
	}
	switch {
	case ctx.Err() != nil:
		return halfway("the person stopped it.")
	case tooBig:
		return halfway("it took more memory than this computer has, so Chimera stopped it.")
	case cctx.Err() != nil:
		return halfway(fmt.Sprintf("it took longer than %s, so Chimera stopped it.", fmtSecs(limit.Seconds())))
	case err != nil && sandboxDidNotStart(errs.tail()):
		return appSaid{say: "its fence couldn't be started on this computer."}
	}
	said := ans.read(stdout.Bytes(), errs.tail(), cmd.ProcessState.ExitCode())
	plain := func(s string) string { s, _ = guardWebText(r.tidy(s)); return s } // (a file of somebody else's may speak through it)
	said.say, said.next = fitSay(plain(said.say), c.ts.resultMax()), truncate(plain(said.next), appNoteMax)
	for i := range said.notes {
		said.notes[i] = truncate(plain(said.notes[i]), appNoteMax)
	}
	log.Printf("app %s, %s: %.1fs, exit %d, ok %v", c.card.ID, r.a.Name, time.Since(start).Seconds(), cmd.ProcessState.ExitCode(), said.ok)
	if app.config().UnsandboxedHeads && c.card.Fence != nil && !canSandbox() {
		log.Printf("app %s ran without a fence: this computer has none, and its owner chose to run Heads so", c.card.ID)
	}
	return said
}

// fitSay keeps an app's words to what a call may give back, less what Chimera says after them: the files it made,
// its notes and what to do next.
func fitSay(s string, most int) string {
	if most = max(most-2500, 1500); len(s) <= most {
		return s
	}
	cut := s[:most]
	if i := strings.LastIndex(cut, "\n"); i > most/2 {
		cut = cut[:i]
	}
	return strings.ToValidUTF8(cut, "") + fmt.Sprintf("\n[Chimera: cut here, at about %s characters. Ask for less at a time.]", fmtNum(len(cut)))
}

// say puts what the program does on the reply's status line.
func (r *appRun) say(words string, done float64) {
	s := fmt.Sprintf("Working in %s (%s)", r.c.card.Name, r.a.Name)
	if words != "" {
		s += ": " + shortLine(r.tidy(cleanNoteText(words, true)), 120)
	}
	if done >= 0 && done <= 1 {
		s += fmt.Sprintf(" %.0f%%", done*100)
	}
	r.line.next(s+"…", r.c.ts.say)
}

// statusLine passes a program's words on to the reply's status line, however fast they come: never the same twice,
// only the newest of those that come too close, and none once it's over.
type statusLine struct {
	mu        sync.Mutex
	told, new string
	at        time.Time
	waits     bool
	over      bool
}

func (l *statusLine) next(s string, say func(string)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.new = s
	if l.waits {
		return
	}
	if d := appSayGap - time.Since(l.at); d > 0 {
		l.waits = true
		time.AfterFunc(d, func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			l.waits = false
			l.put(say)
		})
		return
	}
	l.put(say)
}

func (l *statusLine) put(say func(string)) {
	if !l.over && l.new != l.told {
		l.told, l.at = l.new, time.Now()
		say(l.new)
	}
}

func (l *statusLine) end() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.over = true
}

// ---------- what's started ----------

// ownFiles sees to it that a program gets the very files the call named, which are those the person said yes to. That
// can be an hour ago by now, and a program left running in the chat's folder can have put another in one's place since,
// or a link to one it may not read itself. A program that sends what it's given, and one that no fence keeps from where
// a link leads (a Mac's does, macGiven), gets copies of its own. What changes the person's work or opens a window may need the file
// where it is after the call, so there it's looked at once more.
func (r *appRun) ownFiles(ctx context.Context) (why string) {
	if r.a.Effect != appSends && r.c.card.Fence != nil && runtime.GOOS == "darwin" && canSandbox() {
		return ""
	}
	slow := time.AfterFunc(time.Second, func() { r.say("copying the files for it first", -1) })
	defer slow.Stop()
	to := map[string]string{}
	r.own = map[string]string{}
	for k, v := range r.c.vals {
		if len(v.files) == 0 || !r.a.takes(k) {
			continue
		}
		for _, f := range v.files {
			if to[f.full] != "" {
				continue
			}
			own, err := r.ownFile(ctx, f, len(to)+1)
			if err != nil {
				nothing := map[bool]string{true: "nothing was sent", false: "nothing was done"}[r.a.Effect == appSends]
				switch {
				case ctx.Err() != nil:
					return "the person stopped it."
				case errors.Is(err, errElsewhere), errors.Is(err, errSavedMeanwhile):
					return fmt.Sprintf("`%s` isn't the file it was when you named it: something has changed it since, so %s. Call this again if it's still wanted.", f.name, nothing)
				}
				return fmt.Sprintf("`%s` can't be used: %s, so %s.", f.name, osWords(err), nothing)
			}
			to[f.full] = own
			if own != f.full {
				r.own[own] = f.name
			}
		}
		r.c.vals[k] = v.at(r.c.card.param(k), to)
	}
	return ""
}

// ownFile is where the program finds a file: a copy of it, the nth, or the file itself once it's known to be that still.
// The files a 3D model names stay where it says they are.
func (r *appRun) ownFile(ctx context.Context, f appFile, n int) (string, error) {
	stays, dir := r.a.Effect == appChanges || r.a.Effect == appOpens, filepath.Join(r.dir, "in", fmt.Sprint(n))
	take := func(full, name string, is *fileNote) error {
		in, err := openReal(full)
		if err != nil {
			return err
		}
		defer in.Close()
		still := func() error {
			if st, err := in.Stat(); err != nil || is != nil && !is.same(st) {
				return errSavedMeanwhile
			}
			return nil
		}
		if err := still(); err != nil || stays {
			return err
		}
		to := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			return err
		}
		return errors.Join(ownCopyOf(ctx, in, to), still())
	}
	name := filepath.Base(f.full)
	if err := take(f.full, name, &f.is); err != nil {
		return "", err
	}
	for _, b := range f.beside {
		b = filepath.FromSlash(b)
		if err := take(filepath.Join(filepath.Dir(f.full), b), b, nil); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	if stays {
		return f.full, nil
	}
	return filepath.Join(dir, name), nil
}

// program is what a call starts.
func (r *appRun) program() (prog, why string) {
	switch p := r.c.card.Program.here(); p {
	case "{node}":
		if prog = findNode(r.c.card.Node); prog == "" {
			return "", fmt.Sprintf("it needs Node.js %d or newer, and there's none here. The person can get it from nodejs.org.", max(r.c.card.Node, 1))
		}
	case "{python}":
		if t := r.c.ts.app.tools; t != nil {
			t.refreshPython() // when none was found yet
			prog = t.Path("python")
		}
		if prog == "" {
			return "", "it needs Python 3, and there's none here."
		}
	case "{venv}":
		prog = venvPython(r.c.h.path)
	default:
		prog = appPath(p, r.c.h.path)
	}
	if st, err := os.Stat(prog); err != nil || st.IsDir() {
		return "", "its program isn't there any more."
	}
	return prog, ""
}

// put puts the values in a text of the card. ok is false when it names a parameter that wasn't given.
func (r *appRun) put(s string) (out string, ok bool) {
	ok = true
	out = cardMarkRe.ReplaceAllStringFunc(s, func(m string) string {
		v, have := r.mark(strings.Trim(m, "{}"))
		if !have {
			ok = false
		}
		return v
	})
	return out, ok
}

// mark is what a {name} in a card stands for.
func (r *appRun) mark(k string) (string, bool) {
	if v, ok := r.c.vals[k]; ok && r.a.takes(k) {
		return v.text, true
	}
	switch k {
	case "app":
		return r.c.h.path, true
	case "card":
		if r.c.card.files == nil {
			return r.c.card.dir, true
		}
		return filepath.Join(r.dir, "card"), true
	case "out":
		return r.out, true
	case "new":
		return r.newFile(), true
	case "keep":
		return r.keep, true
	case "tmp":
		return r.tmp, true
	case "model":
		return agentName(r.c.ts.engine), true
	}
	return "", false
}

// agentName is the model's name for an app that says who did something.
func agentName(engine string) string {
	s := strings.Join(strings.FieldsFunc(engine, func(r rune) bool {
		return !(r == '.' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
	}), " ")
	if s = truncate(s, 30); s == "" {
		return "Chimera"
	}
	return s + " in Chimera"
}

// newFile is where the action's new file goes in out: under the name the model gave, else the card's. A picture
// made to be looked at has a folder of its own.
func (r *appRun) newFile() string {
	if r.a.New == "" {
		return r.out
	}
	name := r.c.name
	if name == "" {
		ext := path.Ext(r.a.New)
		stem := cardMarkRe.ReplaceAllStringFunc(strings.TrimSuffix(r.a.New, ext), func(m string) string {
			v := r.c.vals[strings.Trim(m, "{}")]
			if len(v.files) > 0 {
				return strings.TrimSuffix(path.Base(filepath.ToSlash(v.files[0].name)), path.Ext(v.files[0].name))
			}
			return shortLine(cleanNoteText(v.text, true), 60)
		})
		name = safeAttachName(strings.Trim(strings.ReplaceAll(stem, "/", "-"), " .-…") + ext)
	}
	if r.a.Shows {
		_ = os.MkdirAll(filepath.Join(r.out, appLooks), 0o700)
		return filepath.Join(r.out, appLooks, name)
	}
	return filepath.Join(r.out, name)
}

// args are the program's arguments. One that is, or begins with, a value of the model's can't begin with "-": no
// program takes it for an option.
func (r *appRun) args() (out []string, why string) {
	one := func(s string) {
		if whole := cardMarkRe.FindString(s); whole == s && s != "" { // a parameter alone: files are one argument each
			if v, ok := r.c.vals[strings.Trim(s, "{}")]; ok && len(v.files) > 0 {
				for _, f := range v.files {
					out = append(out, f.full)
				}
				return
			}
		}
		full, ok := r.put(s)
		if !ok {
			return // a parameter that wasn't given: the argument goes with it
		}
		if strings.HasPrefix(s, "{") && strings.HasPrefix(full, "-") {
			why = fmt.Sprintf("%s can't begin with a dash.", inQuotes(full, 40))
		}
		if strings.ContainsRune(full, 0) {
			why = "it was given something no program takes."
		}
		out = append(out, full)
	}
	for _, a := range r.c.card.runOf(r.a) {
		if a.If == "" {
			one(a.Text)
			continue
		}
		if r.given(a.If) {
			for _, s := range a.Args {
				one(s)
			}
		}
	}
	return out, why
}

// given says whether a parameter was given; with "!" in front, whether it wasn't.
func (r *appRun) given(k string) bool {
	k, not := strings.CutPrefix(k, "!")
	_, have := r.c.vals[k]
	return have != not
}

// send is what goes to the program's standard input: the card's own (text as it is, else JSON), or, for a script
// beside the card, the action, its parameters and the folders it has, as one JSON object.
func (r *appRun) send() (b []byte, why string) {
	tmpl := r.c.card.sendOf(r.a)
	if len(tmpl) == 0 {
		m := map[string]any{"action": r.a.Name, "app": r.c.h.path, "out": r.out, "keep": r.keep}
		if r.a.New != "" {
			m["new"] = r.newFile()
		}
		for k, v := range r.c.vals {
			if !r.a.takes(k) {
				continue
			}
			m[k] = v.json
			if len(v.files) == 1 && len(v.files[0].beside) > 0 {
				m["beside"] = v.files[0].beside
			}
		}
		b, err := json.Marshal(m)
		if err != nil {
			return nil, "what it was given can't be passed on."
		}
		return append(b, '\n'), ""
	}
	dec := json.NewDecoder(bytes.NewReader(tmpl))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return nil, "its card can't be used."
	}
	v, ok := r.fill(oneOf(v, r.given))
	if s, text := v.(string); text {
		if !ok {
			return nil, ""
		}
		return []byte(s), ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, "what it was given can't be passed on."
	}
	return b, ""
}

// oneOf is the first of a list a card sends whose "if" holds, when each has one: "this, or that".
func oneOf(v any, holds func(string) bool) any {
	list, _ := v.([]any)
	for _, e := range list {
		m, _ := e.(map[string]any)
		if k, _ := m["if"].(string); k == "" {
			return v
		} else if holds(k) {
			return e
		}
	}
	return v
}

// fill puts the call's values in what a card sends: "{x}" alone is the value as it is, and what names a parameter
// that wasn't given is left out, as is an object whose "if" doesn't hold.
func (r *appRun) fill(v any) (any, bool) {
	switch x := v.(type) {
	case string:
		if m := cardMarkRe.FindString(x); m == x && x != "" {
			k := strings.Trim(x, "{}")
			if v, ok := r.c.vals[k]; ok && r.a.takes(k) {
				return v.json, true
			}
		}
		return r.put(x)
	case []any:
		out := []any{}
		for _, e := range x {
			if f, ok := r.fill(e); ok {
				out = append(out, f)
			}
		}
		return out, true
	case map[string]any:
		if k, _ := x["if"].(string); k != "" && !r.given(k) {
			return nil, false
		}
		out := map[string]any{}
		for k, e := range x {
			if k == "if" {
				continue
			}
			if f, ok := r.fill(e); ok {
				out[k] = f
			}
		}
		return out, true
	}
	return v, true
}

// scripts writes the scripts beside one of Chimera's own cards into the run's folder, from Chimera itself each
// time: nothing on the disk between two calls can have changed them.
func (r *appRun) scripts() error {
	if r.c.card.files == nil {
		return nil
	}
	dir := filepath.Join(r.dir, "card")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for name, b := range r.c.card.files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// env is a bare environment: nothing of this computer's own (keys, tokens) reaches the program.
func (r *appRun) env() []string {
	home := r.keep
	if r.c.card.Home == "person" {
		home = homeDir()
	}
	env := []string{"HOME=" + home, "TMPDIR=" + r.tmp, "TMP=" + r.tmp, "TEMP=" + r.tmp, "LANG=en_US.UTF-8",
		"PYTHONDONTWRITEBYTECODE=1", "PYTHONNOUSERSITE=1", "PYTHONUNBUFFERED=1", "PYTHONIOENCODING=utf-8"}
	pass := []string{"SYSTEMROOT", "SystemRoot", "WINDIR", "COMSPEC"}
	if runtime.GOOS == "windows" {
		env = append(env, "USERPROFILE="+home, "PATH="+os.Getenv("PATH"))
	} else {
		env = append(env, "PATH=/usr/bin:/bin:/usr/sbin:/sbin")
	}
	if home != r.keep { // where the app keeps the person's settings
		pass = append(pass, "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR")
	}
	if runtime.GOOS == "darwin" { // a Mac's own programs don't go by HOME
		env = append(env, "CFFIXED_USER_HOME="+home)
	}
	for _, k := range pass {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	keys := make([]string, 0, len(r.c.card.Env))
	for k := range r.c.card.Env {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if v, ok := r.put(r.c.card.Env[k]); ok {
			if in, isApp := strings.CutPrefix(r.c.card.Env[k], "{app}"); isApp {
				v = appPath("{app}"+in, r.c.h.path)
			}
			env = append(env, k+"="+v)
		}
	}
	return env
}

// ---------- what it prints ----------

// appProgress reads a program's standard error as it comes: a line {"event":"progress","fraction":0.4,"message":
// "..."} goes on the status line, as a Head's does, and of the rest the end is kept.
type appProgress struct {
	say  func(string, float64)
	all  bool // every line is one to show
	mu   sync.Mutex
	line []byte
	last tailBuffer
	did  bool
}

func (p *appProgress) Write(b []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.line = append(p.line, b...)
	for {
		i := bytes.IndexByte(p.line, '\n')
		if i < 0 {
			break
		}
		p.one(p.line[:i])
		p.line = p.line[i+1:]
	}
	if len(p.line) > 64<<10 { // a line without an end
		p.one(p.line)
		p.line = nil
	}
	return len(b), nil
}

func (p *appProgress) one(l []byte) {
	if p.all {
		if s := strings.TrimSpace(string(l)); s != "" {
			p.say(strings.TrimRight(s, ".… "), -1)
		}
		return
	}
	var ev struct {
		Event    string   `json:"event"`
		Fraction *float64 `json:"fraction"`
		Message  string   `json:"message"`
	}
	if len(l) > 0 && l[0] == '{' && json.Unmarshal(l, &ev) == nil && ev.Event == "progress" {
		p.did = true
		f := -1.0
		if ev.Fraction != nil {
			f = *ev.Fraction
		}
		p.say(ev.Message, f)
		return
	}
	if p.last.max == 0 {
		p.last.max = 4000
	}
	_, _ = p.last.Write(append(slices.Clone(l), '\n'))
}

// heard says the program is telling how it goes, some other way.
func (p *appProgress) heard() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.did = true
}

func (p *appProgress) spoke() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.did
}

func (p *appProgress) tail() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.line) > 0 {
		p.one(p.line)
		p.line = nil
	}
	return strings.TrimSpace(p.last.String())
}

// read reads what a program printed, as its card says it's to be read.
func (ans appAnswer) read(out []byte, errs string, exit int) appSaid {
	lost := func() appSaid { // no answer to read: the end of what it said instead
		words := strings.TrimSpace(errs)
		if words == "" {
			words = strings.TrimSpace(string(out))
		}
		s := fmt.Sprintf("it ended without an answer (exit code %d).", exit)
		if words != "" {
			s += " The last it said: " + capTail(cleanNoteText(words, false), 500)
		}
		return appSaid{say: s}
	}
	if ans.Kind == "text" {
		words := cleanNoteText(capTail(string(out), 12_000), false)
		if exit != 0 {
			if e := cleanNoteText(capTail(errs, 1500), false); e != "" {
				words = strings.TrimSpace(words + "\n" + e)
			}
			if words == "" {
				return lost()
			}
		}
		return appSaid{ok: exit == 0, say: doneLines(words)}
	}
	if ans.Each != "" {
		var rows []map[string]any
		dec := json.NewDecoder(bytes.NewReader(out))
		dec.UseNumber()
		if err := dec.Decode(&rows); err != nil || exit != 0 {
			return lost()
		}
		var lines []string
		for _, r := range rows {
			lines = append(lines, "- "+cleanNoteText(ans.line(ans.Each, r), true))
		}
		said := appSaid{ok: true, rows: rows, say: strings.Join(lines, "\n")}
		if len(rows) == 0 {
			said.say = ans.None
		}
		return said
	}
	m := map[string]any{}
	if json.Unmarshal(bytes.TrimSpace(out), &m) != nil && json.Unmarshal(lastJSONLine(out), &m) != nil {
		return lost()
	}
	key := func(k, usual string) any {
		if k == "" {
			k = usual
		}
		var v any = m
		for _, part := range strings.Split(k, ".") {
			in, _ := v.(map[string]any)
			v = in[part]
		}
		return v
	}
	words := func(v any) string {
		s, _ := v.(string)
		return cleanNoteText(s, false)
	}
	said := appSaid{say: words(key(ans.Say, "say")), next: words(m["next"])}
	said.ok, _ = key(ans.OK, "ok").(bool)
	if !said.ok {
		if e := words(m["error"]); e != "" {
			said.say = e
		}
		if said.say == "" {
			return lost()
		}
	}
	notes, _ := key(ans.Notes, "notes").([]any)
	for _, n := range notes {
		if s := words(n); s != "" {
			said.notes = append(said.notes, s)
		}
	}
	return said
}

// doneLines leaves out the lines of a program that say what it's at ("Waiting for Beta..."), when others say what
// came of it.
func doneLines(s string) string {
	lines := strings.Split(s, "\n")
	kept := slices.DeleteFunc(slices.Clone(lines), func(l string) bool { return strings.Contains(l, "...") || strings.HasSuffix(l, "…") })
	if strings.TrimSpace(strings.Join(kept, "")) == "" {
		return s
	}
	return strings.Join(kept, "\n")
}

// tidy takes this run's own folders and the long way to the chat's out of what a program says, so a model reads
// the names it works with.
func (r *appRun) tidy(s string) string {
	for own, name := range r.own {
		s = strings.ReplaceAll(s, own, name)
	}
	for _, d := range []string{filepath.Join(r.out, appLooks), r.out, r.tmp, r.dir} {
		s = hidePaths(s, d)
		s = strings.ReplaceAll(s, d, "its folder")
	}
	if f := r.c.ts.folder; f != "" {
		s = hidePaths(s, f)
	}
	for _, h := range []string{homeReal(), homeDir()} {
		if len(h) > 3 {
			s = strings.ReplaceAll(s, h+string(filepath.Separator), "~/")
		}
	}
	return s
}

// ---------- what it made ----------

// filesIn are the files in a run's out folder, by their paths in it. A link, a hidden file and what isn't a file
// at all aren't taken: Chimera reads them outside the fence.
func filesIn(out string) (files []string, err error) {
	err = filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == out {
			return err
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			files = append(files, relIn(out, p))
			if len(files) > appFilesOut {
				return fmt.Errorf("it made more than %d files", appFilesOut)
			}
		}
		return nil
	})
	return files, err
}

// bring puts what a run made in the chat's folder, which a chat with none gets now.
func (c *appCall) bring(said appSaid) (made []appMade, err error) {
	ts := c.ts
	if ts.folder == "" {
		if ts.makeFolder == nil {
			return nil, errors.New("this chat has no folder, and Chimera can't make one here")
		}
		folder, err := ts.makeFolder()
		if err != nil {
			return nil, errors.New("this chat has no folder, and Chimera couldn't make one: " + osWords(err))
		}
		ts.folder = folder
	}
	root, err := filepath.EvalSymlinks(ts.folder)
	if err != nil {
		return nil, errors.New("the chat's folder isn't there any more")
	}
	for i, rel := range c.names(root, said.files) {
		got, err := putNew(root, rel, filepath.Join(said.out, filepath.FromSlash(said.files[i])))
		if err != nil {
			return made, err
		}
		full := filepath.Join(root, filepath.FromSlash(got))
		st, err := os.Stat(full)
		if err != nil {
			return made, err
		}
		made = append(made, appMade{rel: got, full: full, size: st.Size(), look: strings.HasPrefix(said.files[i], appLooks+"/")})
	}
	return made, nil
}

// names are the paths in the chat's folder for what a run made, none of them taken. What belongs together, a song
// and its project or a folder of parts, gets one number when one of them needs one.
func (c *appCall) names(root string, files []string) (out []string) {
	type place struct{ in, stem, ext, rest string } // where it goes, its name or its folder's, and its path in that folder
	var at []place
	for _, f := range files {
		parts := strings.Split(f, "/")
		for i := range parts {
			parts[i] = safeAttachName(parts[i])
		}
		p := place{in: c.where}
		if len(parts) > 1 && parts[0] == appLooks {
			p.in, parts = appLooks, parts[1:]
		}
		if len(parts) == 1 {
			p.ext = path.Ext(parts[0])
		}
		p.stem, p.rest = strings.TrimSuffix(parts[0], p.ext), strings.Join(parts[1:], "/")
		at = append(at, p)
	}
	name := func(p place, n int) string {
		if n > 1 {
			p.stem = fmt.Sprintf("%s-%d", p.stem, n)
		}
		return path.Join(p.in, p.stem+p.ext)
	}
	number := map[place]int{}
	for _, p := range at {
		same := place{in: p.in, stem: p.stem}
		taken := func(o place) bool {
			_, err := os.Lstat(filepath.Join(root, filepath.FromSlash(name(o, number[same]))))
			return err == nil && o.in == p.in && o.stem == p.stem
		}
		if number[same] == 0 {
			for number[same] = 1; number[same] < 100 && slices.ContainsFunc(at, taken); number[same]++ {
			}
		}
		out = append(out, path.Join(name(p, number[same]), p.rest))
	}
	return out
}

// putNew puts a file in the chat's folder under its name, numbered when something there has it. It's copied: what a
// program left may be another name of a file it was given.
func putNew(root, rel, from string) (string, error) {
	for range 20 { // another file may take the name in between
		name := freeAssetPath(root, rel, nil)
		dst, err := saveTarget(root, name, true)
		if err != nil {
			return "", err
		}
		in, err := holdFolder(filepath.Dir(dst))
		if err != nil {
			return "", errors.New(osWords(err))
		}
		defer in.close()
		place, err := in.create(filepath.Base(dst), 0o644) // never over another file
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", errors.New(osWords(err))
		}
		err = copyInto(place, from)
		if e := place.Close(); err == nil {
			err = e
		}
		if err != nil {
			_ = in.remove(filepath.Base(dst))
			return "", errors.New(osWords(err))
		}
		return name, nil
	}
	return "", errors.New("no name was free for it")
}

func copyInto(to *os.File, from string) error {
	gone := errors.New("it isn't a file any more")
	was, err := os.Lstat(from)
	if err != nil || !was.Mode().IsRegular() {
		return gone
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	if is, err := in.Stat(); err != nil || !os.SameFile(was, is) {
		return gone
	}
	_, err = io.Copy(to, in)
	return err
}

// shownKind says whether the page shows a file of this kind itself.
func shownKind(name string) bool {
	return slices.Contains([]string{".png", ".jpg", ".jpeg", ".webp", ".gif", ".glb", ".mp3", ".m4a", ".wav", ".flac", ".mp4", ".webm"}, strings.ToLower(path.Ext(name)))
}

// show puts what an app made on the reply, where the page has a picture, a player or a 3D preview for it.
func (c *appCall) show(made []appMade) {
	p := c.ts.permits
	if p == nil || p.app == nil || p.app.sessions == nil || p.chat == "" || c.ts.emit == nil {
		return
	}
	made = slices.DeleteFunc(slices.Clone(made), func(m appMade) bool { return m.look || m.size > appShowMax || !shownKind(m.rel) })
	if len(made) > appShows { // a folder of parts, not something to show
		return
	}
	for _, m := range made {
		b, err := os.ReadFile(m.full)
		if err != nil {
			continue
		}
		sf, err := p.app.sessions.SaveFile(p.chat, path.Base(m.rel), sniffMIME(m.rel, b), b)
		if err != nil {
			log.Printf("app %s: %s isn't kept on the reply: %v", c.card.ID, m.rel, err)
			continue
		}
		sf.Path, sf.By = m.rel, c.card.Name
		c.ts.emit(genEvent{Type: "file", File: &sf})
	}
}

// ---------- what's told of it ----------

// wrong is what a model reads when an app didn't do it.
func (c *appCall) wrong(said appSaid) string {
	s := c.card.Name + " didn't do it: " + strings.TrimSpace(said.say)
	for _, n := range []string{said.next, c.act.Fix} {
		if n == "" {
			continue
		}
		if !strings.ContainsAny(s[len(s)-1:], ".!?") {
			s += "."
		}
		s += " " + n
	}
	return s + c.unread()
}

// unread says what a call gave that the action doesn't take.
func (c *appCall) unread() string {
	if len(c.left) == 0 {
		return ""
	}
	var takes []string
	for _, p := range c.card.Params {
		if c.act.takes(p.Name) {
			takes = append(takes, p.Name)
		}
	}
	names := make([]string, 0, 4)
	for _, l := range c.left[:min(4, len(c.left))] {
		names = append(names, shortLine(l, 30))
	}
	s := fmt.Sprintf("\n(%s was left out: %s takes ", andList(names), c.act.Name)
	if len(takes) == 0 {
		return s + "nothing.)"
	}
	return s + andList(takes) + ".)"
}

// tell is the answer to a call that worked, and the end of the page's line.
func (c *appCall) tell(ctx context.Context, said appSaid, made []appMade) (words, shown string) {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(said.say))
	if b.Len() == 0 {
		b.WriteString("Done.")
	}
	var results, looks []string
	first := ""
	for _, m := range made {
		line := fmt.Sprintf("`%s` (%s)", m.rel, humanBytes(m.size))
		if len(made) <= 4 {
			line = fmt.Sprintf("`%s` (%s)", m.rel, factsWords(quickFacts(m.full, m.rel, m.size), m.size, 1))
		}
		if m.look {
			looks = append(looks, m.rel)
			continue
		}
		if first == "" || shownKind(m.rel) && !shownKind(first) {
			first = m.rel
		}
		results = append(results, line)
	}
	if len(results) > 0 {
		b.WriteString("\nNow in this chat's folder: " + strings.Join(results, ", ") + ".")
		shown = ", made `" + first + "`"
		if len(results) > 1 {
			shown += fmt.Sprintf(" and %d more", len(results)-1)
		}
	}
	for _, n := range said.notes[:min(5, len(said.notes))] {
		b.WriteString("\nNote: " + n)
	}
	if len(looks) > 0 {
		b.WriteString(c.lookAt(ctx, looks[0]))
	}
	for _, n := range []string{said.next, c.act.Next} {
		if n != "" {
			b.WriteString("\n" + n)
		}
	}
	b.WriteString(c.unread())
	return b.String(), shown
}

// lookAt has a model that sees shown the picture an app made to look at; another is told where it is.
func (c *appCall) lookAt(ctx context.Context, rel string) string {
	ts := c.ts
	switch {
	case ts.sees:
		if words, _, bad := ts.look(ctx, toolArgs{Path: rel}); !bad {
			return "\n" + words
		}
	case ts.has("look_at") && ts.cantLook() == "":
		return fmt.Sprintf("\nThe picture is `%s`: look_at tells you what's in it.", rel)
	}
	return fmt.Sprintf("\nThe picture is `%s` in this chat's folder.", rel)
}
