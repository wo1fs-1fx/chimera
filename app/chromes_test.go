package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// Every Windows has Edge; a Chrome comes before it.
func TestWindowsEdgeWillDo(t *testing.T) {
	env := map[string]string{"ProgramFiles": "P", "ProgramFiles(x86)": "P86", "LocalAppData": "L"}
	got := windowsChromes(func(k string) string { return env[k] })
	edge := func(in string) string { return filepath.Join(in, "Microsoft", "Edge", "Application", "msedge.exe") }
	want := []string{filepath.Join("P", "Google", "Chrome", "Application", "chrome.exe"), filepath.Join("P86", "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join("L", "Google", "Chrome", "Application", "chrome.exe"), edge("P"), edge("P86"), edge("L")}
	if !slices.Equal(got, want) {
		t.Errorf("looked for in %q", got)
	}
	if got := windowsChromes(func(string) string { return "" }); len(got) != 0 {
		t.Errorf("with no such folders: %q", got)
	}
}

// Of what lies in the temporary folder, only profiles that hidden Chromes left there go.
func TestOnlyLeftBehindProfilesAreRemoved(t *testing.T) {
	tmp, now := t.TempDir(), time.Now()
	old := now.Add(-3 * time.Hour)
	make := func(name string, at time.Time, files ...string) string {
		dir := filepath.Join(tmp, name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			p := filepath.Join(dir, f)
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("12345"), 0o600); err != nil {
				t.Fatal(err)
			}
			for d := p; d != dir; d = filepath.Dir(d) {
				if err := os.Chtimes(d, at, at); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := os.Chtimes(dir, at, at); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	gone := []string{make("chimera-chrome-101", old, "Default/Cookies", "Local State"), make("chimera-chrome-102", old)}
	kept := []string{
		make("chimera-chrome-201", now, "Default/Cookies"),   // one that has just been used
		make("chimera-chrome-208", now),                      // one another copy is about to start a Chrome with
		make("chimera-chrome-202", old, "Default/Cookies"),   // one a Chrome still runs with
		make("chimera-chrome-203", old, "My novel/one.txt"),  // not a Chrome's
		make("chimera-chrome-mine", old, "Default/Cookies"),  // not named by Chimera
		make("chrome-204", old, "Default/Cookies"),           // another program's
		make("chimera-run-205", old, "Default/DevToolsList"), // another of Chimera's
	}
	busy := make("chimera-chrome-206", old, "Default/Cookies") // written in a moment ago, though begun long ago
	if err := os.Chtimes(filepath.Join(busy, "Default"), now, now); err != nil {
		t.Fatal(err)
	}
	elsewhere := make("somewhere", old, "Default/Cookies")
	link := filepath.Join(tmp, "chimera-chrome-207")
	if err := os.Symlink(elsewhere, link); err != nil {
		t.Skip("no links here")
	}
	kept = append(kept, busy, elsewhere, link)
	asked := 0
	running := func() string {
		asked++
		return "/Applications/Chrome --user-data-dir=" + filepath.Join(tmp, "chimera-chrome-202")
	}
	if n, size := sweepChromes(tmp, now, running); n != 2 || size != 10 || asked != 1 {
		t.Errorf("removed %d with %d bytes, having asked what runs %d times", n, size, asked)
	}
	for _, d := range gone {
		if fileExists(d) {
			t.Errorf("%s is still there", filepath.Base(d))
		}
	}
	for _, d := range kept {
		if _, err := os.Lstat(d); err != nil {
			t.Errorf("%s was removed", filepath.Base(d))
		}
	}
	if !fileExists(filepath.Join(elsewhere, "Default", "Cookies")) {
		t.Error("what a link led to was removed")
	}
	if n, _ := sweepChromes(tmp, now, running); n != 0 || asked != 2 { // 202 is still a candidate
		t.Errorf("again: %d, asked %d", n, asked)
	}
	if n, _ := sweepChromes(filepath.Join(tmp, "nowhere"), now, running); n != 0 {
		t.Error("removed something from a folder that isn't there")
	}
}

// A hidden Chrome whose Chimera was ended before its watchdog was there is known by its profile and by having lost
// its parent; everybody else's Chromes are left alone.
func TestAHiddenChromeNobodyLooksAfterIsEnded(t *testing.T) {
	const chrome = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome --headless=new --user-data-dir="
	table := strings.Join([]string{
		"    1     0     1 /sbin/launchd",
		"  300     1   300 /usr/lib/systemd/systemd --user",
		"  400     1   400 /Applications/Chimera.app/Contents/MacOS/chimera",
		"  501     1   501 " + chrome + "/tmp/x/chimera-chrome-1 about:blank",
		"  502   501   501 " + chrome + "/tmp/x/chimera-chrome-1 --type=renderer", // the first one's helper
		"  503   300   503 " + chrome + "/tmp/x/chimera-chrome-3",
		"  504   400   504 " + chrome + "/tmp/x/chimera-chrome-4 about:blank", // Chimera's, at work
		"  505     1   505 " + chrome + "/tmp/y/chimera-chrome-5 about:blank", // in another temporary folder
		"  506     1   506 " + chrome + "/tmp/x/chimera-chrome-mine about:blank",
		"  507     1   507 /Applications/Google Chrome.app/Contents/MacOS/Google Chrome --user-data-dir=/tmp/x/chimera-chrome-7", // one that shows
		"  508     1   508 /Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"  509   999   509 " + chrome + "/tmp/x/chimera-chrome-9", // its parent went as ps looked
		"nonsense", "",
	}, "\n")
	want := map[int]string{501: "/tmp/x/chimera-chrome-1", 503: "/tmp/x/chimera-chrome-3", 509: "/tmp/x/chimera-chrome-9"}
	for _, tmp := range []string{"/tmp/x", "/tmp/x/"} { // macOS's ends in one
		if got := leftChromes(table, tmp); !maps.Equal(got, want) {
			t.Errorf("in %s: %v", tmp, got)
		}
	}
	if runtime.GOOS == "windows" {
		return
	}
	// For real, with a shell for a Chrome: one that lost its parent, one whose parent is here.
	tmp := t.TempDir()
	profile := func(name string) string {
		dir := filepath.Join(tmp, name)
		if err := os.MkdirAll(filepath.Join(dir, "Default"), 0o700); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	lost, kept := profile("chimera-chrome-11"), profile("chimera-chrome-12")
	const sh = `sh -c "sleep 60; :" chrome --headless=new "--user-data-dir=$1"`
	if out, err := exec.Command("/bin/sh", "-c", "set -m; "+sh+" >/dev/null 2>&1 & echo $!", "x", lost).Output(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	ours := exec.Command("/bin/sh", "-c", "sleep 60; :", "chrome", "--headless=new", "--user-data-dir="+kept)
	newProcessGroup(ours)
	if err := ours.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { killGroup(ours); _ = ours.Wait() }()
	waitFor(t, "both to run", func() bool { return strings.Count(runningCommands(), tmp) == 2 })
	if n := endLeftChromes(tmp); n != 1 || fileExists(lost) || !fileExists(kept) {
		t.Errorf("ended %d; their profiles are there: %v %v", n, fileExists(lost), fileExists(kept))
	}
	if now := runningCommands(); strings.Contains(now, lost) || !strings.Contains(now, kept) {
		t.Error("the wrong one was ended, or neither")
	}
	if n := endLeftChromes(tmp); n != 0 {
		t.Errorf("again: %d", n)
	}
}

// A Head's run ends with a Chimera that is killed.
func TestAHeadsRunEndsWithChimera(t *testing.T) {
	py := findPython()
	if py == "" || !canSandbox() || runtime.GOOS == "windows" {
		t.Skip("needs Python and a sandbox")
	}
	if dir := os.Getenv("CHIMERA_TEST_DIES_IN"); dir != "" { // the Chimera that is killed
		a := NewApp(dir, 0, 0, "http://127.0.0.1:1")
		a.tools.scan()
		a.runPlugin(context.Background(), "s1", "sleeper", []byte("{}"), nil)
		return
	}
	dir := t.TempDir()
	run := `import json, os, sys, time
if "--probe" in sys.argv:
    print(json.dumps({"have": True, "caps": [], "missing": []}))
    sys.exit(0)
cache = os.environ["CHIMERA_CACHE"]
with open(os.path.join(cache, "pid.part"), "w") as f:
    f.write(str(os.getpid()))
os.rename(os.path.join(cache, "pid.part"), os.path.join(cache, "pid"))
time.sleep(60)
`
	writeStandInHead(t, dir, "sleeper", run)
	me := exec.Command(os.Args[0], "-test.run=^TestAHeadsRunEndsWithChimera$")
	me.Env = append(os.Environ(), "CHIMERA_TEST_DIES_IN="+dir)
	if err := me.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { _ = me.Wait(); close(ended) }()
	defer func() { _ = me.Process.Kill(); <-ended }()
	file := filepath.Join(dir, "plugin-cache", "sleeper", "pid")
	waitWithin(t, "the Head to run", time.Minute, func() bool { return fileExists(file) })
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	pid := atoiDefault(strings.TrimSpace(string(b)), 0)
	if pid == 0 || !programRuns(pid) {
		t.Fatalf("the Head isn't running as %q", b)
	}
	_ = me.Process.Kill()
	<-ended
	waitWithin(t, "the Head to end", 20*time.Second, func() bool { return !programRuns(pid) })
}

// The hidden Chromes that run are known: quitting stops them all, and one that isn't a skill's test is
// something Chimera is in the middle of.
func TestQuittingStopsHiddenChromes(t *testing.T) {
	chrome := chromePath()
	if chrome == "" {
		t.Skip("no Chrome here")
	}
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	test, err := startHeadless(aSkillsTest(ctx), chrome, 400, 300)
	if err != nil {
		t.Fatal(err)
	}
	defer test.stop()
	if w := a.inTheWay(); len(w) != 0 {
		t.Errorf("a skill's test is in the way: %+v", w)
	}
	page, err := startHeadless(ctx, chrome, 400, 300)
	if err != nil {
		t.Fatal(err)
	}
	defer page.stop()
	if w := a.inTheWay(); len(w) != 1 || w[0].What != "a page is being checked" {
		t.Errorf("in the way: %+v", w)
	}
	done := a.underWay("a model is being downloaded")
	if w := a.inTheWay(); len(w) != 1 || w[0].What != "a model is being downloaded" {
		t.Errorf("what it's for is known, and in the way is %+v", w)
	}
	done()
	a.Quit()
	start := time.Now()
	a.Shutdown()
	if took := time.Since(start); took > 6*time.Second {
		t.Errorf("quitting took %s", took)
	}
	for _, h := range []*headless{test, page} {
		select {
		case <-h.exited:
		default:
			t.Error("a hidden Chrome still runs")
		}
		if fileExists(h.profile) {
			t.Error("its profile is still there")
		}
	}
	if n := chromesAtWork(); n != 0 {
		t.Errorf("%d still counted", n)
	}

	// And none starts any more.
	chromes.Lock()
	chromes.closed = true
	chromes.Unlock()
	defer func() { chromes.Lock(); chromes.closed = false; chromes.Unlock() }()
	place, err := os.MkdirTemp("", "own") // of its own: other tests may be starting theirs beside this one
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(place)
	t.Setenv("TMPDIR", place)
	before, _ := filepath.Glob(filepath.Join(os.TempDir(), "chimera-chrome-*"))
	if h, err := startHeadless(ctx, chrome, 400, 300); err == nil {
		h.stop()
		t.Error("one started while Chimera quits")
	}
	if after, _ := filepath.Glob(filepath.Join(os.TempDir(), "chimera-chrome-*")); len(after) != len(before) {
		t.Error("it left a folder")
	}
}

// A page that's to be opened just as Chimera quits is told no, and nothing of it crashes the program on its way out.
func TestAPageOpenedWhileQuittingIsToldNo(t *testing.T) {
	t.Setenv("CHIMERA_CHROME", os.Args[0]) // it's never started
	chromes.Lock()
	chromes.closed = true
	chromes.Unlock()
	defer func() { chromes.Lock(); chromes.closed = false; chromes.Unlock() }()
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1)) // what's started beside it gets its turn only after it's back
	for range 400 {
		if r, why := startPageRig(context.Background(), false); r != nil || !strings.Contains(why, "Chimera is quitting") {
			t.Fatalf("%v, %q", r, why)
		}
	}
	time.Sleep(50 * time.Millisecond) // what was started beside it has had its turn
}

// A skill's test that's cut off as Chimera quits isn't kept as how the skill is.
func TestATestCutOffByQuittingIsntKept(t *testing.T) {
	s, tested := skillsToTest(t, func(string) string { return "failed" })
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	s.app = a
	a.Quit()
	if c := s.runCheck("one"); c != nil || len(tested()) != 1 {
		t.Errorf("kept %+v", c)
	}
	if skillStatusOf(s, "one") != "" {
		t.Error("the skill counts as failed")
	}
}

// socketFolder is the folder a running hidden Chrome keeps its socket in, in the temporary folder.
func socketFolder(t *testing.T, profile string) string {
	t.Helper()
	at := ""
	waitFor(t, "Chrome's link to its socket", func() bool {
		at, _ = os.Readlink(filepath.Join(profile, "SingletonSocket"))
		return at != ""
	})
	if in := filepath.Dir(at); fileExists(in) {
		return in
	}
	t.Fatalf("no folder for %q", at)
	return ""
}

// usbOpenedBy counts the USB devices a program has open on this Mac.
func usbOpenedBy(t *testing.T, pid int) int {
	t.Helper()
	out, err := exec.Command("ioreg", "-r", "-l", "-w0", "-c", "AppleUSBHostDeviceUserClient").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(out), fmt.Sprintf(`"IOUserClientCreator" = "pid %d, `, pid))
}

// A hidden Chrome leaves nothing in the temporary folder: not its profile, nor the folder of its socket, which Chrome
// itself never removes.
func TestAHiddenChromeLeavesNothingBehind(t *testing.T) {
	chrome := chromePath()
	if chrome == "" || runtime.GOOS == "windows" {
		t.Skip("no Chrome here, or one that keeps no socket")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h, err := startHeadless(ctx, chrome, 400, 300)
	if err != nil {
		t.Fatal(err)
	}
	defer h.stop()
	off := ""
	for _, a := range h.cmd.Args { // Chrome goes by the last such switch alone
		if s, ok := strings.CutPrefix(a, "--disable-features="); ok {
			off = s
		}
	}
	for name, does := range map[string]string{
		"MacAppCodeSignClone":   "it copies its whole app at each start",
		"WebUsbDeviceDetection": "it opens every USB device at each start, and macOS never closes them again",
	} {
		if !slices.Contains(strings.Split(off, ","), name) {
			t.Errorf("on a Mac %s: %q is off", does, off)
		}
	}
	if !slices.Contains(h.cmd.Args, "--disable-updater-scheduler") {
		t.Error("half a minute after its start it wakes Google's updater")
	}
	if runtime.GOOS == "darwin" { // and it looks for them only once it has been up for a second or two
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
			if n := usbOpenedBy(t, h.cmd.Process.Pid); n > 0 {
				t.Fatalf("it has opened %d USB devices", n)
			}
		}
	}
	beside := socketFolder(t, h.profile)
	h.stop()
	stopChromes(false) // waits for what's still being removed
	for _, p := range []string{h.profile, beside} {
		if fileExists(p) {
			t.Errorf("%s stayed", p)
		}
	}
}

// One that stops as it starts is started once more, and no more than that.
func TestAChromeThatStopsAsItStartsIsStartedAgain(t *testing.T) {
	chrome := chromePath()
	if chrome == "" || runtime.GOOS == "windows" {
		t.Skip("no Chrome here, or no scripts to stand in for one")
	}
	dir := t.TempDir()
	standIn := func(name, then string) (path, starts string) {
		path, starts = filepath.Join(dir, name), filepath.Join(dir, name+".starts")
		script := "#!/bin/sh\necho >> '" + starts + "'\n" + then + "\n"
		if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		return path, starts
	}
	started := func(file string) int { b, _ := os.ReadFile(file); return strings.Count(string(b), "\n") }
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	once, starts := standIn("once", `[ $(wc -l < "$0.starts") -gt 1 ] && exec '`+chrome+`' "$@"; exit 6`)
	h, err := startHeadless(ctx, once, 400, 300)
	if err != nil || started(starts) != 2 {
		t.Fatalf("%v, after %d starts", err, started(starts))
	}
	h.stop()
	never, starts := standIn("never", "exit 6")
	if _, err := startHeadless(ctx, never, 400, 300); err == nil || err.Error() != "Chrome stopped as it started" || started(starts) != 2 {
		t.Errorf("one that never starts: %v, after %d starts", err, started(starts))
	}
}

// Of what a profile's link leads to, only what Chrome puts there goes, and its folder only when nothing else is in it.
func TestOnlyChromesOwnGoesWithAProfile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Chrome makes no such link there")
	}
	tmp := t.TempDir()
	profile := func(name, to string) string {
		dir := filepath.Join(tmp, name)
		if err := errors.Join(os.Mkdir(dir, 0o700), os.Symlink(to, filepath.Join(dir, "SingletonSocket"))); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	folder := func(name string, files ...string) string {
		dir := filepath.Join(tmp, name)
		err := os.Mkdir(dir, 0o700)
		for _, f := range files {
			err = errors.Join(err, os.WriteFile(filepath.Join(dir, f), nil, 0o600))
		}
		if err != nil {
			t.Fatal(err)
		}
		return dir
	}
	alone, shared, other := folder("a.Chrome.Abc123", "SingletonSocket", "SingletonCookie"), folder("b.Chrome.Abc123", "SingletonSocket", "SingletonCookie", "letter.txt"), folder("mine", "letter.txt")
	for _, dir := range []string{profile("1", filepath.Join(alone, "SingletonSocket")), profile("2", filepath.Join(shared, "SingletonSocket")),
		profile("3", filepath.Join(other, "letter.txt")), profile("4", filepath.Join(tmp, "nowhere", "SingletonSocket"))} {
		if err := dropProfile(dir); err != nil || fileExists(dir) {
			t.Errorf("%s: %v, there: %v", filepath.Base(dir), err, fileExists(dir))
		}
	}
	if fileExists(alone) {
		t.Error("the socket's folder stayed")
	}
	for _, p := range []string{filepath.Join(shared, "letter.txt"), filepath.Join(other, "letter.txt")} {
		if !fileExists(p) {
			t.Errorf("%s went", p)
		}
	}
	if fileExists(filepath.Join(shared, "SingletonSocket")) || fileExists(filepath.Join(shared, "SingletonCookie")) {
		t.Error("Chrome's own stayed beside the letter")
	}
}

// A profile that can't be removed at once (something still writes there) is tried again.
func TestAProfileThatWontGoIsTriedAgain(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("goes by a folder's rights")
	}
	dir := filepath.Join(t.TempDir(), "chimera-chrome-1")
	inside := filepath.Join(dir, "Crashpad")
	if err := os.MkdirAll(filepath.Join(inside, "pending"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(inside, 0o500); err != nil { // nothing in it can be removed
		t.Fatal(err)
	}
	h := &headless{profile: dir}
	start := time.Now()
	chromeEnded(h)
	if took := time.Since(start); took > time.Second {
		t.Errorf("whoever stopped it waited %s", took)
	}
	if !fileExists(dir) {
		t.Fatal("it went all the same")
	}
	go func() { time.Sleep(200 * time.Millisecond); _ = os.Chmod(inside, 0o700) }()
	stopChromes(false) // waits for it
	if fileExists(dir) {
		t.Error("it's still there")
	}
}
