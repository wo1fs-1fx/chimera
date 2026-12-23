package main

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestStandInBrowser isn't a test: it's the browser these tests install, which Chimera starts as it starts a Chrome. It
// says which port it listens on, answers over DevTools, and writes down how it was started and what it may write.
func TestStandInBrowser(t *testing.T) {
	log := os.Getenv("STANDIN_BROWSER_LOG")
	if log == "" {
		t.Skip("the stand-in browser of the tests below")
	}
	if os.Getenv("STANDIN_BROWSER") == "dies" {
		os.Exit(3)
	}
	args := os.Args[slices.Index(os.Args, "--")+1:]
	profile := ""
	for _, a := range args {
		if p, ok := strings.CutPrefix(a, "--user-data-dir="); ok {
			profile = p
		}
	}
	wrote := func(p string) bool { return os.WriteFile(p, []byte("x"), 0o644) == nil }
	line, _ := json.Marshal(standInStart{Args: args, Home: os.Getenv("CFFIXED_USER_HOME"), Profile: profile,
		Library: wrote(filepath.Join(os.Getenv("HOME"), "Library", "main.txt")), InProfile: wrote(filepath.Join(profile, "main.txt"))})
	f, err := os.OpenFile(log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		fmt.Fprintf(f, "%s\n", line)
		f.Close()
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(4)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	mux := http.NewServeMux()
	mux.HandleFunc("/json/list", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `[{"type": "page", "webSocketDebuggerUrl": "ws://127.0.0.1:%d/page"}]`, port)
	})
	mux.HandleFunc("/page", standInDevTools)
	if os.WriteFile(filepath.Join(profile, "DevToolsActivePort"), fmt.Appendf(nil, "%d\n/browser\n", port), 0o644) != nil {
		os.Exit(5)
	}
	if os.Getenv("STANDIN_BROWSER") == "ends" { // once it's up
		os.Exit(3)
	}
	go func() { _ = http.Serve(ln, mux) }()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	select {
	case <-stop:
	case <-time.After(time.Minute):
	}
	os.Exit(0)
}

// standInStart is what the stand-in browser wrote down as it started.
type standInStart struct {
	Args               []string
	Home, Profile      string
	Library, InProfile bool // whether it could write there
}

const ownFramework = "Google Chrome for Testing Framework.framework"

// standInDevTools answers each call over a WebSocket: 42 to what's worked out in a page, nothing much to the rest.
func standInDevTools(w http.ResponseWriter, r *http.Request) {
	sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	c, rw, err := w.(http.Hijacker).Hijack()
	if err != nil {
		return
	}
	defer c.Close()
	fmt.Fprintf(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", base64.StdEncoding.EncodeToString(sum[:]))
	for {
		op, b, err := readClientFrame(rw.Reader)
		if err != nil || op == 8 {
			return
		}
		var m struct {
			ID     int    `json:"id"`
			Method string `json:"method"`
		}
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		result := `{}`
		if m.Method == "Runtime.evaluate" {
			if os.Getenv("STANDIN_BROWSER") == "ends in a page" {
				os.Exit(3)
			}
			result = `{"result": {"type": "number", "value": 42}}`
			if os.Getenv("STANDIN_BROWSER") == "blank" {
				result = `{"result": {"type": "undefined"}}`
			}
		}
		out := fmt.Appendf(nil, `{"id": %d, "result": %s}`, m.ID, result)
		if _, err := c.Write(append([]byte{0x81, byte(len(out))}, out...)); err != nil {
			return
		}
	}
}

func readClientFrame(r *bufio.Reader) (op byte, b []byte, err error) {
	head := make([]byte, 2)
	if _, err = io.ReadFull(r, head); err != nil {
		return 0, nil, err
	}
	n := int(head[1] & 0x7f)
	if n == 126 {
		var l [2]byte
		if _, err = io.ReadFull(r, l[:]); err != nil {
			return 0, nil, err
		}
		n = int(binary.BigEndian.Uint16(l[:]))
	}
	mask := make([]byte, 4)
	if _, err = io.ReadFull(r, mask); err != nil {
		return 0, nil, err
	}
	b = make([]byte, n)
	_, err = io.ReadFull(r, b)
	for i := range b {
		b[i] ^= mask[i%4]
	}
	return head[0] & 0x0f, b, err
}

// standInBrowser puts one, laid out as Google's is, in dir.
func standInBrowser(t *testing.T, dir string) {
	t.Helper()
	exe := ownChromeIn(dir)
	in := filepath.Join(filepath.Dir(filepath.Dir(exe)), "Frameworks", ownFramework)
	helpers := filepath.Join(in, "Versions", ownChromeVersion, "Helpers")
	must(t, os.MkdirAll(filepath.Dir(exe), 0o755))
	must(t, os.MkdirAll(filepath.Join(helpers, "Google Chrome for Testing Helper (Alerts).app"), 0o755))
	must(t, os.Symlink(ownChromeVersion, filepath.Join(in, "Versions", "Current")))
	must(t, os.Symlink("Versions/Current/Helpers", filepath.Join(in, "Helpers")))
	must(t, os.WriteFile(exe, []byte("#!/bin/sh\nexec \"$STANDIN_BROWSER_RUNS\" '-test.run=^TestStandInBrowser$' -- \"$@\"\n"), 0o755))
}

type chromeInstall struct {
	*installRig
	dir   string // where Chimera's own browser goes
	log   string
	lsreg string // what macOS's list of apps was asked
}

// newChromeInstall is newInstallRig on a Mac with no browser to check pages with, and a stand-in one to download.
func newChromeInstall(t *testing.T) *chromeInstall {
	t.Helper()
	oldAt := ownChromeAt.Load()
	t.Cleanup(func() { ownChromeAt.Store(oldAt) })
	r := &chromeInstall{installRig: newInstallRig(t), log: filepath.Join(t.TempDir(), "browser.log"), lsreg: filepath.Join(t.TempDir(), "lsregister.log")}
	r.dir = filepath.Join(r.app.dataDir, "chrome")
	t.Setenv("CHIMERA_CHROME", "")
	t.Setenv("STANDIN_BROWSER", "")
	t.Setenv("STANDIN_BROWSER_LOG", r.log)
	t.Setenv("STANDIN_BROWSER_RUNS", os.Args[0])
	must(t, os.MkdirAll(filepath.Join(r.home, "Library"), 0o755))
	oldApps, oldBase, oldSize, oldSum, oldLS := systemApplications, ownChromeBase, ownChromeSize, ownChromeSHA256, lsregister
	t.Cleanup(func() {
		systemApplications, ownChromeBase, ownChromeSize, ownChromeSHA256, lsregister = oldApps, oldBase, oldSize, oldSum, oldLS
	})
	systemApplications = t.TempDir()
	lsregister = filepath.Join(t.TempDir(), "lsregister")
	must(t, os.WriteFile(lsregister, []byte("#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\" >> '"+r.lsreg+"'; done\n"), 0o755))
	tree, zip := t.TempDir(), filepath.Join(t.TempDir(), "chrome.zip")
	standInBrowser(t, tree)
	if out, err := exec.Command("/usr/bin/ditto", "-ck", "--keepParent", filepath.Join(tree, "chrome-mac-arm64"), zip).CombinedOutput(); err != nil {
		t.Fatalf("the stand-in's zip: %v: %s", err, out)
	}
	b, err := os.ReadFile(zip)
	must(t, err)
	ownChromeBase, ownChromeSize, ownChromeSHA256 = r.host.srv.URL+"/cft", int64(len(b)), sha256Hex(b)
	r.serve(b)
	return r
}

func (r *chromeInstall) serve(b []byte) {
	r.host.mu.Lock()
	r.host.paths["/cft/"+ownChromeVersion+"/mac-arm64/chrome-mac-arm64.zip"] = b
	r.host.mu.Unlock()
}

func (r *chromeInstall) starts(t *testing.T) (all []standInStart) {
	t.Helper()
	b, _ := os.ReadFile(r.log)
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var s standInStart
		if json.Unmarshal([]byte(line), &s) == nil {
			all = append(all, s)
		}
	}
	return all
}

// personsBrowser is a Chrome of the person's own, put with their apps.
func personsBrowser(t *testing.T) string {
	t.Helper()
	p := filepath.Join(systemApplications, "Google Chrome.app", "Contents", "MacOS", "Google Chrome")
	must(t, os.MkdirAll(filepath.Dir(p), 0o755))
	must(t, os.WriteFile(p, []byte("#!/bin/sh\nexit 1\n"), 0o755))
	return p
}

func dirNames(t *testing.T, dir string) (names []string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	must(t, err)
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// One click gets a Mac without a Chrome a browser to check pages with. It's started once before it counts as there, always
// hidden, kept out of the Library, and taken out of macOS's list of apps when it ends.
func TestABrowserForCheckingPagesInstallsWithOneClick(t *testing.T) {
	r := newChromeInstall(t)
	if p := chromePath(); p != "" {
		t.Fatalf("a browser before: %s", p)
	}
	size := gbWords(ownChromeSize)
	before := r.view("chrome")
	if before.State != "missing" || before.Needs != "Google's Chrome for Testing 159 ("+size+" download)" || before.NeedGB != float64(ownChromeSize+ownChromeRoom)/1e9 ||
		before.SizeGB != 0.4 || before.From != "Google" || before.Note != "" || before.Where != "this Mac" {
		t.Fatalf("before: %+v", before)
	}
	if v := r.installed(t, "chrome"); v.State != "ready" || v.Note != "" || v.Needs != "" {
		t.Fatalf("after: %+v", v)
	}
	exe := ownChromeIn(filepath.Join(r.dir, ownChromeVersion))
	if p := chromePath(); p != exe {
		t.Fatalf("Chimera uses %q, not %s", p, exe)
	}
	if got := dirNames(t, r.dir); !slices.Equal(got, []string{ownChromeVersion}) {
		t.Errorf("in its folder: %v", got)
	}
	if to, err := os.Readlink(filepath.Join(ownChromeApp(exe), "Contents", "Frameworks", ownFramework, "Versions", "Current")); err != nil || to != ownChromeVersion {
		t.Errorf("its links didn't come along: %q, %v", to, err)
	}

	// How it was started.
	all := r.starts(t)
	if len(all) != 1 {
		t.Fatalf("it was started %d times: %+v", len(all), all)
	}
	s := all[0]
	for _, want := range []string{"--headless=new", "--use-mock-keychain", "--password-store=basic", "--no-default-browser-check", "--user-data-dir=" + s.Profile} {
		if !slices.Contains(s.Args, want) {
			t.Errorf("started without %s: %v", want, s.Args)
		}
	}
	if s.Profile == "" || s.Home != s.Profile {
		t.Errorf("its home folder is %q, not its profile %q", s.Home, s.Profile)
	}
	if s.Library || !s.InProfile {
		t.Errorf("it could write in the Library: %v, in its profile: %v", s.Library, s.InProfile)
	}
	if _, err := os.Stat(s.Profile); err == nil {
		t.Error("its profile is still there")
	}
	app := ownChromeApp(ownChromeIn(filepath.Join(r.dir, ".next")))
	b, _ := os.ReadFile(r.lsreg)
	want := "-u\n" + app + "\n" + filepath.Join(resolved(filepath.Dir(app)), filepath.Base(app), "Contents", "Frameworks", ownFramework, "Versions", ownChromeVersion, "Helpers", "Google Chrome for Testing Helper (Alerts).app") + "\n"
	if got := string(b); got != want && !strings.HasPrefix(got, "-u\n"+app+"\n") {
		t.Errorf("macOS's list of apps was asked\n%s\nnot\n%s", got, want)
	}
	if strings.Count(string(b), "\n") != 3 {
		t.Errorf("both its apps should be off the list: %s", b)
	}

	// A page check with it: the same, and off the list only once the last one has ended.
	must(t, os.Remove(r.lsreg))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	one, err := startHeadless(ctx, chromePath(), 640, 480)
	must(t, err)
	two, err := startHeadless(ctx, chromePath(), 640, 480)
	if err != nil {
		one.stop()
		t.Fatal(err)
	}
	one.stop()
	if b, err := os.ReadFile(r.lsreg); err == nil {
		t.Errorf("taken off the list while another one runs: %s", b)
	}
	two.stop()
	if b, _ := os.ReadFile(r.lsreg); !strings.HasPrefix(string(b), "-u\n"+ownChromeApp(exe)+"\n") {
		t.Errorf("after the last one: %s", b)
	}
}

// The fence is around the browser's main process alone. What that starts from its framework is out of it, so Chrome can
// put each process that shows pages in a sandbox of its own, which one in a fence can't do.
func TestTheFenceAroundChimerasBrowser(t *testing.T) {
	r := newChromeInstall(t)
	app := filepath.Join(r.dir, "1.2.3.4", "chrome-mac-arm64", "Google Chrome for Testing.app")
	exe := ownChromeIn(filepath.Join(r.dir, "1.2.3.4"))
	helper := filepath.Join(app, "Contents", "Frameworks", ownFramework, "Helpers", "helper")
	must(t, os.MkdirAll(filepath.Dir(exe), 0o755))
	must(t, os.MkdirAll(filepath.Dir(helper), 0o755))
	program, err := os.ReadFile(os.Args[0]) // a real program: of a script, macOS looks at what runs it
	must(t, err)
	must(t, os.WriteFile(helper, program, 0o755))
	library, profile := filepath.Join(r.home, "Library"), t.TempDir()
	must(t, os.WriteFile(exe, []byte(`#!/bin/sh
echo x > "$1/main.txt"; echo "the Library: $?"
echo x > "$2/main.txt"; echo "its profile: $?"
echo x > "$HOME/main.txt"; echo "elsewhere: $?"
STANDIN_WRITES="$1/helper.txt" "$3" '-test.run=^TestStandInWrites$' > /dev/null; echo "its own processes: $?"
echo "home: $CFFIXED_USER_HOME"
`), 0o755))
	out, err := chromeCommand(exe, profile, []string{library, profile, helper}).Output()
	if want := "the Library: 1\nits profile: 0\nelsewhere: 0\nits own processes: 0\nhome: " + profile + "\n"; err != nil || string(out) != want {
		t.Errorf("%v\n%s\nnot\n%s", err, out, want)
	}
	if fence := ownChromeFence(app, profile); !strings.Contains(fence, `(deny user-preference-write)`) || strings.Count(fence, "(deny file-write* ") < 1 {
		t.Errorf("the fence: %s", fence)
	}
}

func TestStandInWrites(t *testing.T) {
	p := os.Getenv("STANDIN_WRITES")
	if p == "" {
		t.Skip("a program for the test above")
	}
	must(t, os.WriteFile(p, []byte("x"), 0o644))
}

// The person's own browser always comes first, and the row shows only where there's none, or where Chimera's own is.
func TestThePersonsOwnBrowserComesFirst(t *testing.T) {
	r := newChromeInstall(t)
	theirs := personsBrowser(t)
	if p := chromePath(); p != theirs {
		t.Fatalf("Chimera uses %q", p)
	}
	if v := r.view("chrome"); v.ID != "" {
		t.Errorf("a row with a browser of the person's own here: %+v", v)
	}
	if cmd := chromeCommand(theirs, t.TempDir(), []string{"--headless=new"}); cmd.Path != theirs || !slices.Equal(cmd.Args, []string{theirs, "--headless=new"}) || cmd.Env != nil {
		t.Errorf("theirs isn't started as it is: %v %v", cmd.Args, cmd.Env)
	}
	must(t, os.RemoveAll(filepath.Join(systemApplications, "Google Chrome.app")))
	r.installed(t, "chrome")
	personsBrowser(t)
	if p := chromePath(); p != theirs {
		t.Errorf("with both, Chimera uses %q", p)
	}
	v := r.view("chrome")
	if v.State != "ready" || v.Needs != "" || !strings.HasPrefix(v.Note, "Chimera uses your own browser now, so this one isn't needed. You can delete its folder: ") || !strings.HasSuffix(v.Note, "/chrome.") {
		t.Errorf("the row with both: %+v", v)
	}
	// Named with CHIMERA_CHROME, that one and no other.
	t.Setenv("CHIMERA_CHROME", "/no/chrome/here")
	if p := chromePath(); p != "" {
		t.Errorf("one was asked for that isn't there, and Chimera uses %q", p)
	}
	for _, system := range []string{"linux/amd64", "windows/amd64", "darwin/amd64"} {
		old := assetPlatform
		assetPlatform = system
		if r.app.ownChromeOffered() || system != "darwin/amd64" && slices.ContainsFunc(toolSpecs(), func(s assetToolSpec) bool { return s.ID == "chrome" }) {
			t.Errorf("a row on %s", system)
		}
		assetPlatform = old
	}
}

// Stopped, failed, no room: its row says which, nothing half done counts as there, and what's downloaded isn't
// downloaded again.
func TestABrowsersInstallThatDoesntGoThrough(t *testing.T) {
	r := newChromeInstall(t)
	zip := ownChromeZip()

	oldFree := freeSpace
	freeSpace = func(string) int64 { return 1_000_000_000 }
	if err := r.app.assetTools.Install("chrome"); err == nil || err.Error() != "Browser for checking pages needs about 2.4 GB free on this Mac, and it has 1.0 GB. Make some room and try again." {
		t.Errorf("no room: %v", err)
	}
	freeSpace = oldFree

	r.host.mu.Lock()
	r.host.slow = make(chan struct{})
	r.host.mu.Unlock()
	must(t, r.app.assetTools.Install("chrome"))
	for end := time.Now().Add(20 * time.Second); partSize(zip+".incomplete", ownChromeSize) < ownChromeSize/2; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the download never began")
		}
	}
	if v := r.view("chrome"); v.State != "running" || v.Job.Phase != "Downloading Google's Chrome for Testing 159" || v.Job.Total != ownChromeSize {
		t.Errorf("on its way: %+v %+v", v, v.Job)
	}
	r.app.assetTools.Stop("chrome")
	v := r.waitFor(t, "chrome", "stopped")
	if left := float64(ownChromeSize-ownChromeSize/2+ownChromeRoom) / 1e9; v.NeedGB > left+1e-9 {
		t.Errorf("stopped, it still needs %v GB, not %v", v.NeedGB, left)
	}
	r.host.mu.Lock()
	r.host.slow = nil
	r.host.mu.Unlock()

	// It goes on from there; then the browser doesn't start.
	t.Setenv("STANDIN_BROWSER", "dies")
	must(t, r.app.assetTools.Install("chrome"))
	v = r.waitFor(t, "chrome", "failed")
	if v.Note != "it's downloaded, but it didn't work here: Chrome stopped as it started" || v.Needs != "Google's Chrome for Testing 159, which is downloaded already" {
		t.Errorf("one that doesn't start: %+v", v)
	}
	if r.host.ranges.Load() != 1 || chromePath() != "" || !slices.Equal(dirNames(t, r.dir), []string{filepath.Base(zip)}) {
		t.Errorf("after it: %d ranges, Chimera uses %q, its folder holds %v", r.host.ranges.Load(), chromePath(), dirNames(t, r.dir))
	}
	gets := r.host.gets.Load()
	t.Setenv("STANDIN_BROWSER", "blank")
	must(t, r.app.assetTools.Install("chrome"))
	if v = r.waitFor(t, "chrome", "failed"); v.Note != "it's downloaded, but it didn't work here: a page didn't work in it" {
		t.Errorf("one whose pages don't work: %+v", v)
	}
	for _, when := range []string{"ends", "ends in a page"} { // its connection breaks off, which isn't the internet's
		t.Setenv("STANDIN_BROWSER", when)
		must(t, r.app.assetTools.Install("chrome"))
		if v = r.waitFor(t, "chrome", "failed"); !strings.HasPrefix(v.Note, "it's downloaded, but it didn't work here: Chrome stopped as it ") {
			t.Errorf("one that %s: %+v", when, v)
		}
	}
	t.Setenv("STANDIN_BROWSER", "")
	r.installed(t, "chrome")
	if r.host.gets.Load() != gets {
		t.Error("what was downloaded and checked was downloaded again")
	}

	// What comes isn't what it should be.
	must(t, os.RemoveAll(r.dir))
	r.serve(filler(int(ownChromeSize), 9))
	must(t, r.app.assetTools.Install("chrome"))
	if v = r.waitFor(t, "chrome", "failed"); !strings.HasPrefix(v.Note, "it couldn't be downloaded: ") || len(dirNames(t, r.dir)) != 0 || chromePath() != "" {
		t.Errorf("the wrong bytes: %+v, its folder holds %v", v, dirNames(t, r.dir))
	}
}

// Each Chimera names one version. An older one that Chimera got works until Update, and goes once nothing runs it.
func TestAnOlderBrowserOfChimerasIsBroughtUpToDate(t *testing.T) {
	r := newChromeInstall(t)
	const older = "158.0.8000.99"
	standInBrowser(t, filepath.Join(r.dir, older))
	standInBrowser(t, filepath.Join(r.dir, "99.0.1.2"))
	must(t, os.WriteFile(filepath.Join(r.dir, "chrome-"+older+".zip.incomplete"), []byte("half"), 0o644))
	must(t, os.MkdirAll(filepath.Join(r.dir, "notes"), 0o755))
	exe := ownChromeIn(filepath.Join(r.dir, older))
	if p := chromePath(); p != exe {
		t.Fatalf("Chimera uses %q, not the newest there", p)
	}
	v := r.view("chrome")
	if v.State != "ready" || v.Needs != "its newer version ("+gbWords(ownChromeSize)+" download)" || v.Note != "This Chimera has a newer one. This one works as it is until then." {
		t.Fatalf("its row: %+v", v)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	h, err := startHeadless(ctx, exe, 640, 480) // a page is being checked meanwhile
	must(t, err)
	must(t, r.app.assetTools.Install("chrome"))
	for end := time.Now().Add(60 * time.Second); r.view("chrome").Needs != "" || r.view("chrome").State != "ready"; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			h.stop()
			t.Fatalf("no newer one: %+v", r.view("chrome"))
		}
	}
	if got := dirNames(t, r.dir); !slices.Equal(got, []string{older, ownChromeVersion, "chrome-" + older + ".zip.incomplete", "notes"}) {
		t.Errorf("while the older one runs: %v", got)
	}
	h.stop()
	dropOldChromes()
	if got := dirNames(t, r.dir); !slices.Equal(got, []string{ownChromeVersion, "notes"}) {
		t.Errorf("once it has ended: %v", got)
	}
}

// What an install that didn't end leaves is gone on from, until the person has a browser of their own: its row is gone
// then, so it goes.
func TestAnUnfinishedBrowserMakesRoomForTheirOwn(t *testing.T) {
	r := newChromeInstall(t)
	must(t, os.MkdirAll(filepath.Join(r.dir, ".next", "half"), 0o755))
	must(t, os.MkdirAll(filepath.Join(r.dir, "notes"), 0o755))
	must(t, os.WriteFile(ownChromeZip()+".incomplete", []byte("half"), 0o644))
	all := func() (names []string) {
		entries, _ := os.ReadDir(r.dir)
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return names
	}
	dropOldChromes()
	if got := all(); len(got) != 3 {
		t.Errorf("with no browser here: %v", got)
	}
	personsBrowser(t)
	dropOldChromes()
	if got := all(); !slices.Equal(got, []string{"notes"}) {
		t.Errorf("with one of their own: %v", got)
	}
}

// What couldn't be done for want of a browser goes on once there's one: the skills not tested for it, and the tools a new
// chat is offered.
func TestWhatWaitedForABrowserGoesOn(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CHIMERA_CHROME", "/no/chrome/here")
	old := ownChromeAt.Load()
	t.Cleanup(func() { ownChromeAt.Store(old) })
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	dir := filepath.Join(a.skills.dir, "tiny-page")
	must(t, os.MkdirAll(filepath.Join(dir, "templates"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: tiny-page\ndescription: A tiny page to start from.\n---\n\nNotes.\n"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "templates", "tiny.html"), []byte("<!doctype html><p>Hi</p>"), 0o644))
	a.skills.queueDue()
	if sk, ok := a.skills.Get("tiny-page"); !ok || sk.Check == nil || !strings.Contains(sk.Check.Why, "there's no Chrome") || len(a.skills.queue) != 0 {
		t.Fatalf("with no browser: %+v", sk)
	}
	if a.deskCanView()["check_page"] {
		t.Fatal("check_page is offered with no browser")
	}
	t.Setenv("CHIMERA_CHROME", os.Args[0])
	a.browserCame()
	if len(a.skills.queue) != 1 {
		t.Errorf("%d skills wait for their test", len(a.skills.queue))
	}
	if !a.deskCanView()["check_page"] {
		t.Error("check_page isn't offered now that there's a browser")
	}
}

// A Chromium in a snap can't open Chimera's pages, however it's named.
func TestAChromiumInASnapIsPassedOver(t *testing.T) {
	dir := t.TempDir()
	put := func(name, body string) string {
		p := filepath.Join(dir, name)
		must(t, os.WriteFile(p, []byte(body), 0o755))
		return p
	}
	ubuntu := put("chromium-browser", "#!/bin/sh\n\nif ! [ -x /snap/bin/chromium ]; then\n  echo 'needs the chromium snap' >&2\n  exit 1\nfi\nexec /snap/bin/chromium \"$@\"\n")
	debian := put("chromium", "#!/bin/sh\nexec /usr/lib/chromium/chromium \"$@\"\n")
	google := put("google-chrome", "\x7fELF binary that names /snap/bin/ somewhere")
	link := filepath.Join(dir, "chromium-link")
	must(t, os.Symlink(ubuntu, link))
	for p, want := range map[string]bool{"/snap/bin/chromium": true, ubuntu: true, link: true, debian: false, google: false, filepath.Join(dir, "none"): false} {
		if got := isSnap(p); got != want {
			t.Errorf("%s: %v, want %v", p, got, want)
		}
	}
}
