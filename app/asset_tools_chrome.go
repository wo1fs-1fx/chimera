package main

// asset_tools_chrome.go: a browser for checking pages, for a Mac. Chimera plays the pages models write, tries the pieces
// of a game, tests skills, opens pages for check_page and makes PDFs in a hidden Chrome (cdp.go). It was made for a Mac
// with Safari alone, where all of that stood still, and there it still does it all. Since Dec 29 2026 it's offered beside
// the person's own Google Chrome, Chromium or Microsoft Edge too, and once it's here it comes before them: while a hidden
// one runs from the person's, macOS takes that app for open and hands it a click in the Dock, and nothing opens. This one
// is another app to macOS (com.google.chrome.for.testing), so it's in nobody's way. When it doesn't start, the person's
// does the work as before.
//
// One click gets Google's Chrome for Testing, which Google makes for this use. It doesn't bring itself up to date, so each
// Chimera names one version, by its size and SHA-256.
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
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

const (
	ownChromeVersion = "159.0.8154.112"
	ownChromeProgram = "chrome-mac-arm64/Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing"
	ownChromeRoom    = 396_000_000 // unpacked, besides its download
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
	What:    "A hidden browser for Chimera alone, to try out the pages and games that models write, test skills and make PDFs. With it your own Chrome always opens when you click it, also while Chimera tests a page or a game. Without it Chimera uses Google Chrome, Chromium or Microsoft Edge if you have one, and a click on that may open nothing for a moment. It has no window, and it isn't put with your apps.",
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

// ownChromePath is Chimera's own browser, for chromePath.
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

// ownChromeOffered says whether its row shows: on every Mac it runs on, whatever browser is there.
func (a *App) ownChromeOffered() bool { return ownChromeUnsupported() == "" }

// ownChromeNow is what its row says of it.
func (a *App) ownChromeNow() (ready bool, note string) {
	exe, version := ownChrome()
	used, theirs := chromePath(), personsChrome()
	switch {
	case exe == "":
		return false, ""
	case ownChromeNotAsked(exe):
		return true, "CHIMERA_CHROME names another browser, and Chimera goes by that, so this one isn't used now."
	case ownChromeIsSlow(exe):
		return true, "It takes long to start just now. Until it has, Chimera uses your own " + browserName(used) + "."
	case ownChromeIsDown(exe) && used != exe:
		return false, "It didn't start the last time, so Chimera uses your own " + browserName(used) + " for now. Install gets it anew."
	case ownChromeIsDown(exe):
		return false, "It didn't start the last time. Install gets it anew."
	case version != ownChromeVersion:
		return true, "This Chimera has a newer one. This one works as it is until then."
	case theirs != "":
		return true, "Chimera uses this one now and leaves your own " + browserName(theirs) + " alone."
	}
	return true, ""
}

// chromeThere says whether there's a browser that starts to check pages with, whosever it is.
func chromeThere() bool {
	used := chromePath()
	return used != "" && (!ownChromeIsDown(used) || personsChrome() != "")
}

// ownChromeNotAsked says whether CHIMERA_CHROME names another browser than exe, Chimera's own.
func ownChromeNotAsked(exe string) bool {
	p := os.Getenv("CHIMERA_CHROME")
	return p != "" && p != exe
}

// browserName is what a browser of the person's is called: its program has the name of its app, "Google Chrome".
func browserName(exe string) string { return filepath.Base(exe) }

func ownChromeNeed() toolNeed {
	exe, version := ownChrome()
	if exe != "" && (ownChromeNotAsked(exe) || version == ownChromeVersion && !ownChromeIsDown(exe)) {
		return toolNeed{}
	}
	what := "Google's Chrome for Testing " + majorVersion(ownChromeVersion)
	if exe != "" && version != ownChromeVersion {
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
	place := filepath.Join(dir, ownChromeVersion)
	if exe := ownChromeIn(place); fileExists(exe) && !ownChromeIsDown(exe) {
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
	if err := os.RemoveAll(place); err != nil {
		return err
	}
	if err := stubborn(func() error { return os.Rename(next, place) }); err != nil { // it has just run
		return err
	}
	ownChromeFell(ownChromeIn(place), nil)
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
	h, err := startThisChrome(ctx, exe, 800, 600)
	if err != nil {
		return err
	}
	defer h.stop()
	return h.opensAPage(ctx)
}

// opensAPage has it work something out in its first page.
func (h *headless) opensAPage(ctx context.Context) error {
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
// Not while one of them runs: a little after the next start, then. What an unfinished install has downloaded of the version
// this Chimera names stays, whichever browsers are here: its row goes on from it. What it had unpacked is no use, once it's
// so old that nobody can be at it.
func dropOldChromes() {
	dir := ownChromeDir()
	entries, _ := os.ReadDir(dir)
	_, used := ownChrome()
	for _, e := range entries {
		v := e.Name()
		if in, err := e.Info(); v == ".next" && err == nil && time.Since(in.ModTime()) > chromeProfileOld {
			_ = os.RemoveAll(filepath.Join(dir, v))
			continue
		}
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

// ---------- one that doesn't start ----------

const ownChromeRest = 10 * time.Minute // until one that didn't start is tried again

// How long its start may take, up to its first page's answer: the install's, and a page's where the person has a browser that
// can open it (shorter in a test).
var (
	ownChromeStart = 90 * time.Second
	ownChromeWait  = 10 * time.Second
)

// startOwnChrome starts Chimera's own browser, once more when it ends right away, as startThisChrome does. It has started
// once its first page answers. One with a part missing may be up for a moment and end with that page, or stay up and never
// show one: that's one that doesn't start, too. Whether its pages do what they should is for those who open them.
func startOwnChrome(ctx context.Context, exe string, width, height int, extra ...string) (h *headless, err error) {
	for range 2 {
		if h, err = tryHeadless(ctx, exe, width, height, extra...); err == nil {
			switch err = h.opensAPage(ctx); {
			case errors.Is(err, errChromeStopped):
				err = errChromeAtStart
			case err != nil && ctx.Err() != nil:
				err = errChromeLate
			default:
				return h, nil
			}
			h.stop()
		}
		if !errors.Is(err, errChromeAtStart) || ctx.Err() != nil {
			break
		}
	}
	return nil, err
}

// ownChromeDown is Chimera's own browser if it didn't start the last time, and when that was.
var ownChromeDown struct {
	sync.Mutex
	exe  string
	at   time.Time
	slow bool // it's being started beside the work (ownChromeSlow)
}

// ownChromeFell notes how a start of Chimera's own browser went, and says whether it was the browser that didn't start: with
// a full disk, or with Chimera quitting, no other would start either.
func ownChromeFell(exe string, err error) bool {
	d := &ownChromeDown
	d.Lock()
	defer d.Unlock()
	if errors.Is(err, errChromeAtStart) || errors.Is(err, errChromeLate) {
		if d.exe != exe {
			log.Printf("The browser for checking pages didn't start: %v (%s)", err, exe)
		}
		d.exe, d.at = exe, time.Now()
		return true
	}
	if err == nil && d.exe == exe {
		d.exe = ""
	}
	return false
}

// ownChromeSlow starts one that took too long once more, beside the work and with all the time it wants, so that it can be
// used again. macOS looks a program over before its first start, and now and then again: that took up to 31 seconds on a busy
// Mac, and began anew each time the start was cut off (Dec 29 2026).
func ownChromeSlow(exe string) {
	d := &ownChromeDown
	d.Lock()
	defer d.Unlock()
	if d.slow {
		return
	}
	d.slow = true
	go func() {
		if ownChromeStarts(aSkillsTest(context.Background()), exe) == nil { // nobody has to wait for it
			ownChromeFell(exe, nil)
		}
		d.Lock()
		d.slow = false
		d.Unlock()
	}()
}

// ownChromeIsDown says whether it didn't start the last time.
func ownChromeIsDown(exe string) bool {
	d := &ownChromeDown
	d.Lock()
	defer d.Unlock()
	return exe != "" && d.exe == exe && !d.slow
}

// ownChromeIsSlow says whether nobody knows that yet: it took too long, and is being started once more.
func ownChromeIsSlow(exe string) bool {
	d := &ownChromeDown
	d.Lock()
	defer d.Unlock()
	return exe != "" && d.exe == exe && d.slow
}

// ownChromeRests says whether that was only a short while ago: another one is used then, if there is one.
func ownChromeRests(exe string) bool {
	d := &ownChromeDown
	d.Lock()
	defer d.Unlock()
	return exe != "" && d.exe == exe && time.Since(d.at) < ownChromeRest
}

// ---------- what a click on the person's does meanwhile ----------

// clickWords is what a pixel game's run says while hidden ones come and go from the person's own browser on a Mac, all
// through its pieces: as long as one is there macOS takes that browser for open, and hands it a click that opens nothing. ""
// where that isn't so: on other systems, and with Chimera's own.
func clickWords() string {
	used := chromePath()
	if used == "" || used == ownChromePath() || ownChromeUnsupported() != "" || os.Getenv("CHIMERA_CHROME") != "" {
		return ""
	}
	return "While pieces are tried, a click on " + browserName(used) + " may open nothing for a moment: Models → Browse has a browser just for this."
}

// withClicks is a line of the run's block with that behind it, no longer than such a line may be (hydraLead.phase).
func withClicks(says string) string {
	clicks := clickWords()
	if clicks == "" || says == "" {
		return firstOf(says, clicks)
	}
	return shortLine(sentence(says), 298-utf8.RuneCountInString(clicks)) + " " + clicks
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
