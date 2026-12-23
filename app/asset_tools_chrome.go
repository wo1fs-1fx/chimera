package main

// asset_tools_chrome.go: a browser for checking pages, for a Mac that has none. Chimera plays the pages models write,
// tests skills, opens pages for check_page and makes PDFs in a hidden Chrome (cdp.go): the person's own Google Chrome,
// Chromium or Microsoft Edge, which always comes first. A Mac with Safari alone has none of them, and all of that stood
// still there. One click now gets Google's Chrome for Testing, which Google makes for this use. It doesn't bring itself
// up to date, so each Chimera names one version, by its size and SHA-256.
//
// It's in Chimera's data folder, for Chimera alone, and nothing of it shows on the Mac:
//
//   - It's only ever started hidden: no window, no icon in the Dock.
//   - Its main process runs in a fence that keeps it out of the Library, where it would leave its settings and crash
//     records; those go in its profile, which goes when it ends. The processes that show pages keep the sandbox Chrome
//     gives them: a fence around everything would take that away.
//   - macOS puts every app that starts in its list of apps, this one as a browser, for links and pages to be opened
//     with. Once the last one has ended, it's taken out again.
//
// Linux and Windows get no such row. Ubuntu lets only a Chrome installed in its own place make its sandbox, so there the
// page says to install Google Chrome; and every Windows has Edge.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

const (
	ownChromeVersion = "159.0.8154.112"
	ownChromeProgram = "chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing"
	ownChromeRoom    = 396_000_000 // unpacked, besides its download
	ownChromeStart   = 90 * time.Second
)

// What's fetched, and where from (tests stand in their own). Google gives an md5 with it, no SHA-256: this one is of a
// download that had that md5 (63d55f11cdebbaa5068d774411095bb3, Dec 23 2026).
var (
	ownChromeBase         = "https://storage.googleapis.com/chrome-for-testing-public"
	ownChromeSize   int64 = 201509367
	ownChromeSHA256       = "5e17989f49537c43cc79c976d395f59fdae24d3e5c819922fd7ead662d9ad743"
	lsregister            = "/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister"
)

var chromeSpec = assetToolSpec{ID: "chrome", Name: "Browser for checking pages", SizeGB: 0.4, Anywhere: true, From: "Google",
	What:    "Chimera plays the pages and games that models write, tests skills and makes PDFs in a hidden browser: your own Google Chrome, Chromium or Microsoft Edge, or this one on a Mac without them. It's for Chimera alone: it has no window, and it isn't put with your apps.",
	License: "It's Google's Chrome for Testing. You get it from Google, under Google's terms: google.com/chrome/terms.",
	WhyNot:  ownChromeUnsupported, Offered: (*App).ownChromeOffered, Now: (*App).ownChromeNow}

// ownChromeUnsupported says why Chimera gets none for this computer ("" when it does).
func ownChromeUnsupported() string {
	if assetPlatform == "darwin/arm64" {
		return ""
	}
	return "Chimera gets a browser of its own only on Macs with Apple silicon. Install Google Chrome here (google.com/chrome), and Chimera uses it."
}

// ownChromeAt is the folder Chimera's own browser is in, once a Chimera with a data folder has started.
var ownChromeAt atomic.Pointer[string]

// ownChromeDir is that folder; for what's run from a terminal, which has no data folder of its own, the usual one's.
func ownChromeDir() string {
	if d := ownChromeAt.Load(); d != nil {
		return *d
	}
	return filepath.Join(defaultDataDir(), "chrome")
}

func keepOwnChromeIn(dataDir string) {
	dir := filepath.Join(dataDir, "chrome")
	ownChromeAt.Store(&dir)
}

func ownChromeIn(dir string) string { return filepath.Join(dir, filepath.FromSlash(ownChromeProgram)) }

var ownChromeVersionRe = regexp.MustCompile(`^\d+(\.\d+){3}$`)

// ownChrome is Chimera's own browser and its version ("" when it has none): the version this Chimera wants, else the
// newest that another Chimera got.
func ownChrome() (exe, version string) {
	dir := ownChromeDir()
	if exe = ownChromeIn(filepath.Join(dir, ownChromeVersion)); fileExists(exe) {
		return exe, ownChromeVersion
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if v := e.Name(); ownChromeVersionRe.MatchString(v) && (version == "" || versionLess(version, v)) && fileExists(ownChromeIn(filepath.Join(dir, v))) {
			version = v
		}
	}
	if version == "" {
		return "", ""
	}
	return ownChromeIn(filepath.Join(dir, version)), version
}

// ownChromePath is Chimera's own browser, for chromePath when there's none of the person's.
func ownChromePath() string {
	exe, _ := ownChrome()
	return exe
}

// ownChromeApp is the app a program is in when it's Chimera's own browser ("" for the person's).
func ownChromeApp(exe string) string {
	rest, ok := strings.CutPrefix(exe, ownChromeDir()+string(filepath.Separator))
	if !ok || !strings.HasSuffix(filepath.ToSlash(rest), "/"+ownChromeProgram) {
		return ""
	}
	return filepath.Dir(filepath.Dir(filepath.Dir(exe)))
}

// ownChromeOffered says whether its row shows: on a Mac with no browser to check pages with, or with Chimera's own.
func (a *App) ownChromeOffered() bool {
	if ownChromeUnsupported() != "" {
		return false
	}
	t := a.assetTools
	t.mu.Lock()
	r := t.jobs["chrome"]
	coming := r != nil && (r.state == "running" || r.state == "waiting")
	t.mu.Unlock()
	return coming || ownChromePath() != "" || chromePath() == ""
}

// ownChromeNow is what its row says of it.
func (a *App) ownChromeNow() (ready bool, note string) {
	exe, version := ownChrome()
	switch used := chromePath(); {
	case exe == "":
		return false, ""
	case used != "" && ownChromeApp(used) == "":
		return true, "Chimera uses your own browser now, so this one isn't needed. You can delete its folder: " + tildePath(ownChromeDir()) + "."
	case version != ownChromeVersion:
		return true, "This Chimera has a newer one. This one works as it is until then."
	}
	return true, ""
}

func ownChromeNeed() toolNeed {
	exe, version := ownChrome()
	if used := chromePath(); version == ownChromeVersion || exe != "" && ownChromeApp(used) == "" {
		return toolNeed{}
	}
	what := "Google's Chrome for Testing " + majorVersion(ownChromeVersion)
	if exe != "" {
		what = "its newer version"
	}
	if sizeIs(ownChromeZip(), ownChromeSize) { // from a try that failed later on
		return toolNeed{parts: []string{what + ", which is downloaded already"}, room: ownChromeRoom}
	}
	return toolNeed{parts: []string{what + " (" + gbWords(ownChromeSize) + " download)"}, room: ownChromeRoom,
		bytes: ownChromeSize - partSize(ownChromeZip()+".incomplete", ownChromeSize)}
}

func majorVersion(v string) string { major, _, _ := strings.Cut(v, "."); return major }

func ownChromeZip() string {
	return filepath.Join(ownChromeDir(), "chrome-"+ownChromeVersion+".zip")
}

// installOwnChrome gets the browser: downloaded and checked, unpacked out of the way and started once, and only then
// put where Chimera looks for it.
func (t *AssetTools) installOwnChrome(ctx context.Context, r *assetJobRun) error {
	dir, zip := ownChromeDir(), ownChromeZip()
	if fileExists(ownChromeIn(filepath.Join(dir, ownChromeVersion))) {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if !sizeIs(zip, ownChromeSize) || checkSum(zip, ownChromeSize, ownChromeSHA256, false) != nil {
		t.setPhase(r, "Downloading Google's Chrome for Testing "+majorVersion(ownChromeVersion))
		r.prog.reset(ownChromeSize)
		if err := fetchChecked(ctx, ownChromeBase+"/"+ownChromeVersion+"/mac-arm64/chrome-mac-arm64.zip", zip, ownChromeSize, ownChromeSHA256, false, &r.prog); err != nil {
			return fmt.Errorf("it couldn't be downloaded: %w", err)
		}
	}
	next := filepath.Join(dir, ".next")
	if err := os.RemoveAll(next); err != nil {
		return err
	}
	defer os.RemoveAll(next)
	t.setPhase(r, "Unpacking it")
	if out, err := exec.CommandContext(ctx, "/usr/bin/ditto", "-xk", zip, next).CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("it couldn't be unpacked: %v: %s", err, lastLines(string(out), 3))
	}
	t.setPhase(r, "Starting it once, hidden, to check it")
	if err := ownChromeStarts(ctx, ownChromeIn(next)); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if why := "it's downloaded, but it didn't work here: " + err.Error(); !driveFull(err) {
			return errors.New(why) // (a connection it lost is to the browser itself: fetchWords would blame the internet)
		}
		return err // the download stays, for Try again
	}
	place := filepath.Join(dir, ownChromeVersion)
	if err := os.RemoveAll(place); err != nil {
		return err
	}
	if err := stubborn(func() error { return os.Rename(next, place) }); err != nil { // it has just run
		return err
	}
	_ = os.Remove(zip)
	dropOldChromes()
	t.app.browserCame()
	return nil
}

// ownChromeStarts starts a browser once, hidden, and has it work something out in a page, as every check does.
func ownChromeStarts(ctx context.Context, exe string) error {
	if !fileExists(exe) {
		return errors.New("the browser isn't in what was downloaded")
	}
	ctx, cancel := context.WithTimeout(ctx, ownChromeStart)
	defer cancel()
	h, err := startHeadless(ctx, exe, 800, 600)
	if err != nil {
		return err
	}
	defer h.stop()
	broke := func(err error) error {
		select {
		case <-h.exited:
			return errChromeStopped
		case <-time.After(300 * time.Millisecond): // (its end is seen a moment after its connection's)
			return err
		}
	}
	ws, err := h.pageSocket(ctx)
	if err != nil {
		return err
	}
	cc, err := cdpDial(ctx, ws)
	if err != nil {
		return broke(err)
	}
	defer cc.close()
	go func() {
		for range cc.events {
		}
	}()
	res, err := cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": "6 * 7", "returnByValue": true})
	if err != nil {
		return broke(err)
	}
	var v struct {
		Result struct {
			Value float64 `json:"value"`
		} `json:"result"`
	}
	if json.Unmarshal(res, &v) != nil || v.Result.Value != 42 {
		return errors.New("a page didn't work in it")
	}
	return nil
}

// browserCame is called once there's a browser: what couldn't be done without one goes on.
func (a *App) browserCame() {
	a.deskNow.mu.Lock()
	a.deskNow.can = nil
	a.deskNow.mu.Unlock()
	if a.skills != nil {
		a.skills.queueDue() // skills_due.go
		a.changed(revSkills)
	}
}

// dropOldChromes removes what the browser in use took the place of: older versions, and what's left of their downloads.
// Not while one of them runs: a little after the next start, then.
func dropOldChromes() {
	dir := ownChromeDir()
	entries, _ := os.ReadDir(dir)
	_, used := ownChrome()
	if used == "" {
		if chromePath() == "" {
			return // what came of it is gone on from
		}
		for _, e := range entries { // the person has a browser of their own by now, and nothing offers to go on with this one
			if n := e.Name(); n == ".next" || strings.HasPrefix(n, "chrome-") {
				if err := os.RemoveAll(filepath.Join(dir, n)); err == nil {
					log.Printf("Removed what an unfinished install of the browser for checking pages left (%s)", n)
				}
			}
		}
		return
	}
	for _, e := range entries {
		v := e.Name()
		if z, ok := strings.CutPrefix(v, "chrome-"); ok {
			v, _, _ = strings.Cut(z, ".zip")
		}
		if v == used || v == ownChromeVersion || !ownChromeVersionRe.MatchString(v) || ownChromesOn(ownChromeIn(filepath.Join(dir, v))) > 0 {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err == nil {
			log.Printf("Removed an older browser for checking pages (%s)", e.Name())
		}
	}
}

// ---------- hidden for good ----------

// chromeCommand is how a hidden browser is started: the person's own as it is, Chimera's own out of the Library.
func chromeCommand(exe, profile string, args []string) *exec.Cmd {
	app := ownChromeApp(exe)
	fence, err := exec.LookPath("sandbox-exec")
	if app == "" || err != nil {
		return exec.Command(exe, args...)
	}
	cmd := exec.Command(fence, append([]string{"-p", ownChromeFence(app, profile), exe}, args...)...)
	cmd.Env = append(os.Environ(), "CFFIXED_USER_HOME="+profile) // where it takes the home folder to be, for its crash records
	return cmd
}

// ownChromeFence is what its main process runs in: all may go on as it does, but for writing in the Library. What it
// starts from its own framework, the processes that show pages, isn't in it: Chrome puts each in a stricter one.
func ownChromeFence(app, profile string) string {
	var b strings.Builder
	b.WriteString("(version 1)(allow default)(deny user-preference-write)")
	homes := []string{homeDir()}
	if u, err := user.Current(); err == nil {
		homes = append(homes, u.HomeDir)
	}
	for _, home := range homes {
		if home != "" {
			fmt.Fprintf(&b, "(deny file-write* (subpath %s))", sbplQuote(filepath.Join(resolved(home), "Library")))
		}
	}
	fmt.Fprintf(&b, "(allow file-write* (subpath %s))", sbplQuote(resolved(profile)))
	fmt.Fprintf(&b, "(allow process-exec* (with no-sandbox) (subpath %s))", sbplQuote(filepath.Join(resolved(app), "Contents", "Frameworks")))
	return b.String()
}

// ownChromeOf is the program h runs when it's Chimera's own browser ("" when it isn't).
func ownChromeOf(h *headless) string {
	if h.cmd == nil { // it was never started
		return ""
	}
	for _, arg := range h.cmd.Args {
		if ownChromeApp(arg) != "" {
			return arg
		}
	}
	return ""
}

// ownChromesOn is how many hidden browsers run that program now.
func ownChromesOn(exe string) (n int) {
	chromes.Lock()
	defer chromes.Unlock()
	for h := range chromes.on {
		if ownChromeOf(h) == exe {
			n++
		}
	}
	return n
}

// ownChromeEnded takes Chimera's own browser out of macOS's list of apps once the last one that ran has ended, so it's
// never offered for links and pages.
func ownChromeEnded(h *headless) {
	exe := ownChromeOf(h)
	if exe == "" || ownChromesOn(exe) > 0 || !fileExists(lsregister) {
		return
	}
	app := ownChromeApp(exe)
	args := []string{"-u", app}
	if inside, err := filepath.EvalSymlinks(filepath.Join(app, "Contents", "Frameworks", "Google Chrome for Testing Framework.framework", "Helpers")); err == nil {
		entries, _ := os.ReadDir(inside) // it has apps of its own, one of which goes on the list too
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".app") {
				args = append(args, filepath.Join(inside, e.Name()))
			}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, lsregister, args...).Run()
}
