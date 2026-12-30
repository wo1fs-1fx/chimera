package main

// Testing a skill (skills.go) before a model is given it. Each page in its templates/
// is opened in a hidden Chrome exactly as a chat shows pages (previewStore and
// servePreview: an origin of its own, sandboxed, with the skill's assets/ folder behind
// it as a chat's folder would be, and the internet for libraries), left to run, and
// driven by its test if it has one: tests/<page's name>.test.js, run in the page after
// it loads, with a small kit (T) for keys, taps, waiting and checks. A page passes when
// it loads, throws nothing, logs no console error, gets every file it asks for, isn't
// blank, and its test passes. A skill with no pages has nothing to test.

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	skillCheckTime = 5 * time.Minute  // a whole skill
	skillTestTime  = 60 * time.Second // one page's test
	skillSettle    = 800 * time.Millisecond
)

// SkillCheck is how a skill's test went.
type SkillCheck struct {
	Hash   string            `json:"hash"` // of the skill as tested
	At     time.Time         `json:"at"`
	Status string            `json:"status"` // passed, failed, untested (couldn't be), none (nothing to test)
	Why    string            `json:"why,omitempty"`
	Pages  []SkillPageResult `json:"pages,omitempty"`
	Secs   float64           `json:"secs,omitempty"`
}

// SkillPageResult is one page's test.
type SkillPageResult struct {
	Path     string   `json:"path"`
	OK       bool     `json:"ok"`
	Offline  bool     `json:"offline,omitempty"` // something it loads from the internet couldn't be reached
	Test     string   `json:"test,omitempty"`    // its test file, when it has one
	Said     string   `json:"said,omitempty"`    // what the test gave back
	Problems []string `json:"problems,omitempty"`
	Secs     float64  `json:"secs,omitempty"`
	silent   bool     // its Chrome gave no sign of life
}

// shopHadNoStorage is a line of the storefront's test as Chimera brought it until 1.5.5, when a page here had no storage. A shop
// that somebody changed keeps that test (installBuiltins), and nothing is wrong with it for that (page_storage.go).
const shopHadNoStorage = `T.assert((() => { try { localStorage.length; return false; } catch (e) { return true; } })() && save() === false, "here the sandbox refuses storage, and the shop works without it");`

// skillTestKit is what a page's test gets as T.
const skillTestKit = `const T = (() => {
  const wait = (ms) => new Promise((r) => setTimeout(r, ms));
  const frames = (n = 1) => new Promise((r) => { let k = 0; const f = () => (++k >= n ? r() : requestAnimationFrame(f)); requestAnimationFrame(f); });
  const NAMED = { Space: " ", Enter: "Enter", Escape: "Escape", Tab: "Tab", Backspace: "Backspace", ArrowLeft: "ArrowLeft", ArrowRight: "ArrowRight", ArrowUp: "ArrowUp", ArrowDown: "ArrowDown", ShiftLeft: "Shift", ShiftRight: "Shift" };
  const keyOf = (code) => NAMED[code] || (code.startsWith("Key") ? code.slice(3).toLowerCase() : code.startsWith("Digit") ? code.slice(5) : code);
  const target = () => document.activeElement || document.body || document; // an element, as a person's key goes to: pages ask e.target.matches("input")
  const fire = (type, code) => target().dispatchEvent(new KeyboardEvent(type, { key: keyOf(code), code, bubbles: true, cancelable: true }));
  const down = (code) => fire("keydown", code);
  const up = (code) => fire("keyup", code);
  const key = async (code, ms = 60) => { down(code); await wait(ms); up(code); await frames(2); };
  const at = (fx, fy, sel = "canvas") => { const el = document.querySelector(sel); if (!el) throw new Error("there's no " + sel + " on the page"); const r = el.getBoundingClientRect(); return [r.left + r.width * fx, r.top + r.height * fy]; };
  const pointer = (type, x, y, el) => el.dispatchEvent(new PointerEvent(type, { clientX: x, clientY: y, bubbles: true, cancelable: true, composed: true, pointerId: 1, pointerType: "mouse", isPrimary: true, button: type === "pointermove" ? -1 : 0, buttons: type === "pointerup" ? 0 : 1 }));
  const mouse = (type, x, y, el) => el.dispatchEvent(new MouseEvent(type, { clientX: x, clientY: y, bubbles: true, cancelable: true, composed: true, button: 0, buttons: type === "mousedown" ? 1 : 0 }));
  const tap = async (x, y, ms = 60) => { const el = document.elementFromPoint(x, y) || document.body; pointer("pointerdown", x, y, el); mouse("mousedown", x, y, el); await wait(ms); pointer("pointerup", x, y, el); mouse("mouseup", x, y, el); mouse("click", x, y, el); await frames(2); };
  const move = (x, y) => { const el = document.elementFromPoint(x, y) || document.body; pointer("pointermove", x, y, el); mouse("mousemove", x, y, el); };
  const click = async (sel) => { const el = typeof sel === "string" ? document.querySelector(sel) : sel; if (!el) throw new Error("nothing on the page matches " + sel); const r = el.getBoundingClientRect(); await tap(r.left + r.width / 2, r.top + r.height / 2); };
  const assert = (ok, msg) => { if (!ok) throw new Error(msg || "a check failed"); };
  // It looks at every frame, so that nothing the page shows passes unseen, and its time is the page's, not the clock's: on
  // a busy computer a second may hold two frames, and a game goes on only in those. A frame counts for 50 ms at most.
  const until = async (fn, ms = 3000, msg) => {
    let had = 0, raf = 0, timer = 0;
    const t0 = performance.now(), most = Math.min(10 * ms, ms + 15000);
    const got = await new Promise((done) => {
      const look = () => {
        let v; try { v = fn(); } catch (e) {}
        const took = performance.now() - t0;
        if (v) done([v]); else if (took > ms && (had > ms || took > most)) done(null);
      };
      let last = t0;
      const frame = () => { const now = performance.now(); had += Math.min(now - last, 50); last = now; raf = requestAnimationFrame(frame); look(); };
      raf = requestAnimationFrame(frame);
      timer = setInterval(look, 25);
      look();
    });
    cancelAnimationFrame(raf); clearInterval(timer);
    if (!got) throw new Error(msg || "waited " + ms + " ms in vain");
    return got[0];
  };
  return { wait, frames, down, up, key, at, tap, move, click, assert, until };
})();
`

// skillPages are a skill's pages to test: the .html files in its templates/.
func skillPages(dir string) []string {
	var pages []string
	_ = filepath.WalkDir(filepath.Join(dir, "templates"), func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() && d.Type().IsRegular() {
			if e := strings.ToLower(filepath.Ext(p)); e == ".html" || e == ".htm" {
				if rel, err := filepath.Rel(dir, p); err == nil {
					pages = append(pages, filepath.ToSlash(rel))
				}
			}
		}
		return nil
	})
	sort.Strings(pages)
	return pages
}

// skillTestFor is a page's test file, "" when it has none.
func skillTestFor(dir, page string) string {
	name := strings.TrimSuffix(path.Base(page), path.Ext(page))
	rel := "tests/" + name + ".test.js"
	if fi, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); err == nil && fi.Mode().IsRegular() {
		return rel
	}
	return ""
}

// pageRig is a hidden Chrome and a server of its own that serves pages the way the
// chat's previews do (servePreview: sandboxed, an origin of their own, a folder behind
// them, the internet for libraries). Skills' tests and the play of a reply's page
// (page_play.go) use one.
type pageRig struct {
	h    *headless
	cc   *cdpConn
	cur  atomic.Pointer[pageLog]
	pa   *App // a preview store of the rig's own
	srv  *http.Server
	port int
	// held: its pages reach only their own folder and code libraries (heldChrome, web_guard.go),
	// for a page from a chat that has read the web; unhold ends what keeps them there.
	held   bool
	unhold func()
	// play: it runs the play of a page (asPlay, page_play.go), which keeps the page where it
	// is (keep: its dialogs answered, a page its frame goes to called off), plays it as a
	// person's keys and clicks would, and stands in for what a hidden Chrome can't give.
	// Skills' tests run without it.
	play atomic.Bool
	// tried: its page is used with real clicks (hydra_tried_round.go), so nothing goes out that would really do something.
	tried atomic.Bool
	// walks: check_site goes through a page and sends its forms (page_walk.go). What a script would send to somebody gets an
	// "ok" here, and goes nowhere. presses: it has begun to press things. What a page asked a program here or a computer at home for
	// until then (atHome), like the lists of a site that's being built, it may ask for again; anything else may be a lamp.
	walks, presses atomic.Bool
	atHome         sync.Map
	// said is how much of what a script gives back is kept, when that's more than a skill's
	// test has to say (0): Remus's checks (twins_try.go).
	said int
	// brief: only what the script gives back is wanted, and what the page threw meanwhile. The page isn't looked at after
	// it, which takes a second: Remus's checks open it fifty times (twins_try.go).
	brief bool
	// loads is how long a page may take to load, when that isn't pageLoadWait (0): a test's.
	loads time.Duration
	// What a Chrome that takes a silent one's place starts with (renew): its switches, and the scripts that run before
	// each page's own (before). heard ends with what listens to the one there now; quiet: that one has gone silent.
	switches []string
	scripts  []*rigScript
	heard    chan struct{}
	quiet    bool
}

type rigScript struct{ js, id string }

// before has a script run before the page's own, on every page from here on, until drop.
func (r *pageRig) before(ctx context.Context, js string) (drop func()) {
	x := &rigScript{js: js}
	x.id = r.addScript(ctx, js)
	r.scripts = append(r.scripts, x)
	return func() {
		r.scripts = slices.DeleteFunc(r.scripts, func(y *rigScript) bool { return y == x })
		if r.cc == nil || r.quiet {
			return
		}
		_, _ = r.cc.call(ctx, "Page.removeScriptToEvaluateOnNewDocument", map[string]any{"identifier": x.id})
	}
}

func (r *pageRig) addScript(ctx context.Context, js string) string {
	var v struct {
		ID string `json:"identifier"`
	}
	if res, err := r.cc.call(ctx, "Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": js}); err == nil {
		_ = json.Unmarshal(res, &v)
	}
	return v.ID
}

// renew has another Chrome take a silent one's place (chromeSilent, page_stuck.go), and says whether it could.
func (r *pageRig) renew(ctx context.Context) bool {
	r.cc.close()
	<-r.heard
	r.h.stop()
	r.h, r.cc = nil, nil
	if r.open(ctx) != "" {
		return false
	}
	if r.play.Load() {
		r.focus(ctx)
	}
	for _, x := range r.scripts {
		x.id = r.addScript(ctx, x.js)
	}
	r.quiet = false
	return true
}

// startPageRig starts one; why says why it couldn't ("" when it could). held keeps its pages
// off the internet but for their own folder and code libraries (web_guard.go); switches are
// more of Chrome's (the play's, playSwitches).
func startPageRig(ctx context.Context, held bool, switches ...string) (*pageRig, string) {
	return startRigWith(ctx, held, nil, switches...)
}

// startRigWith is startPageRig, with more code libraries that a held page may load from.
func startRigWith(ctx context.Context, held bool, libraries []string, switches ...string) (*pageRig, string) {
	chrome := chromePath()
	if chrome == "" {
		return nil, "there's no Chrome (or Chromium, or Edge) on this computer to open pages in" + getChrome()
	}
	r := &pageRig{pa: &App{}, held: held} // (no named result: what goes on beside this would find it nil after a return)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "Chimera couldn't serve pages (" + err.Error() + ")"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /preview/{token}/{path...}", func(w http.ResponseWriter, q *http.Request) {
		if !r.tried.Load() && !r.walks.Load() {
			r.pa.servePlayed(w, q)
			return
		}
		held := &noMail{ResponseWriter: w}
		r.pa.servePlayed(held, q)
		held.done()
	})
	r.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = r.srv.Serve(ln) }()
	r.port = ln.Addr().(*net.TCPAddr).Port
	fail := func(why string) (*pageRig, string) {
		r.stop()
		return nil, why
	}
	if held {
		if r.switches, r.unhold, err = heldChrome(r.port, libraries...); err != nil {
			return fail("Chimera couldn't keep the page off the internet (" + err.Error() + ")")
		}
	}
	r.switches = append(r.switches, switches...)
	if why := r.open(ctx); why != "" {
		return fail(why)
	}
	return r, ""
}

// open starts the rig's Chrome and readies it for pages. why says why it couldn't.
func (r *pageRig) open(ctx context.Context) (why string) {
	var err error
	if r.h, err = startHeadless(ctx, chromePath(), pageW, pageH, r.switches...); err != nil {
		return "Chrome couldn't start here (" + err.Error() + ")"
	}
	ws, err := r.h.pageSocket(ctx)
	if err != nil {
		return err.Error()
	}
	cc, err := cdpDial(ctx, ws)
	if err != nil {
		return "Chimera couldn't talk to Chrome (" + err.Error() + ")"
	}
	r.cc, r.heard = cc, make(chan struct{})
	go func(heard chan struct{}) {
		defer close(heard)
		for m := range cc.events {
			if r.play.Load() && r.keep(cc, m) {
				continue
			}
			if l := r.cur.Load(); l != nil && !l.debugEvent(cc, m) {
				l.take(m)
			}
		}
	}(r.heard)
	for _, x := range []struct {
		method string
		params any
	}{
		{"Page.enable", nil}, {"Runtime.enable", nil}, {"Log.enable", nil}, {"Network.enable", nil},
		{"Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": pageInstrument + "\n" + pageStorageJS}},
		{"Emulation.setDeviceMetricsOverride", map[string]any{"width": pageW, "height": pageH, "deviceScaleFactor": 1, "mobile": false}},
	} {
		if _, err := r.cc.call(ctx, x.method, x.params); err != nil {
			return "Chrome didn't do what was asked (" + err.Error() + ")"
		}
	}
	watchScripts(ctx, r.cc)
	// No downloads: a page's download link, which a test or the play's tap may click, put its
	// file in the person's Downloads folder (Dec 9). Older Chromes know only Page's.
	deny := map[string]any{"behavior": "deny"}
	if _, err := r.cc.call(ctx, "Browser.setDownloadBehavior", deny); err != nil {
		_, _ = r.cc.call(ctx, "Page.setDownloadBehavior", deny)
	}
	return ""
}

func (r *pageRig) stop() {
	if r == nil {
		return
	}
	if r.cc != nil {
		r.cc.close()
	}
	r.h.stop()
	if r.srv != nil {
		r.srv.Close()
	}
	if r.unhold != nil {
		r.unhold()
	}
}

// pageRun is how one page went: what its script gave back, and what went wrong.
type pageRun struct {
	Said     string
	Problems []string   // with "not in the chat's folder" for a file that isn't there
	Hints    []string   // what looks off in a page that's played, and may be meant so
	View     cameraView // which of its things the camera of a page that's played sees (page_unseen.go)
	Slow     string     // how slowly it draws, should its play not have come to its end (page_loops.go)
	Offline  bool       // something it loads from the internet couldn't be reached
	Silent   bool       // its Chrome gave no sign of life, and neither did another (silentWords)
	Kept     []string   // held: the sites it was kept from (web_guard.go)
	// play: what its dialogs said, where it tried to go (keep, page_play.go), and what it
	// was given that a hidden Chrome can't give (playStandIns)
	Dialogs []string
	Left    []string
	Gave    []string
}

// run opens html with folder behind it (logFolder is where a missing file was looked
// for, which may not exist), lets it settle, runs script with T in it if there is one,
// and says what went wrong: script and console errors, failed loads, pictures that
// didn't show, a blank screen. One whose Chrome goes silent is run once more in another.
func (r *pageRig) run(ctx context.Context, html, folder, logFolder, script, scriptName string) pageRun {
	out := r.runOnce(ctx, html, folder, logFolder, script, scriptName)
	if out.Silent && ctx.Err() == nil && r.renew(ctx) {
		out = r.runOnce(ctx, html, folder, logFolder, script, scriptName)
	}
	return out
}

func (r *pageRig) runOnce(ctx context.Context, html, folder, logFolder, script, scriptName string) (out pageRun) {
	if r.cc == nil { // the one that was to take a silent one's place couldn't be started
		return pageRun{Silent: true}
	}
	tok := r.pa.previews.add(html, folder)
	base := fmt.Sprintf("http://127.0.0.1:%d/preview/%s/", r.port, tok)
	log := &pageLog{base: base, page: html, folder: logFolder, loaded: make(chan struct{}), requests: map[string]string{}, seenFail: map[string]bool{}, held: r.held}
	r.cur.Store(log)
	stuck := false
	defer func() {
		r.cur.Store(nil)
		if log.silent.Load() { // whatever it's asked now waits for its time to run out
			r.quiet = true
			out = pageRun{Silent: true}
			return
		}
		_, _ = r.cc.call(ctx, "Page.navigate", map[string]any{"url": "about:blank"})
		if stuck { // its scripts are off (halt): the next page's run again
			_, _ = r.cc.call(ctx, "Emulation.setScriptExecutionDisabled", map[string]any{"value": false})
		}
	}()
	var problems []string
	froze := func(where string) {
		stuck = true
		s := "script error: a script on it runs without end, so the page froze and nobody can use it"
		if where != "" {
			s += ": it was stopped in " + where
		}
		problems = append(problems, s)
	}
	if r.play.Load() { // the page's documents are asked about from here on (keep)
		pattern := map[string]any{"urlPattern": "*", "resourceType": "Document", "requestStage": "Request"}
		if _, err := r.cc.call(ctx, "Fetch.enable", map[string]any{"patterns": []any{pattern}}); err == nil {
			defer func() {
				if !log.silent.Load() {
					_, _ = r.cc.call(ctx, "Fetch.disable", nil)
				}
			}()
		}
	}
	navRes, err := r.cc.call(ctx, "Page.navigate", map[string]any{"url": base})
	if err != nil {
		out.Problems = []string{"Chrome couldn't open it (" + err.Error() + ")"}
		return out
	}
	var nav struct {
		ErrorText string `json:"errorText"`
	}
	_ = json.Unmarshal(navRes, &nav)
	if nav.ErrorText != "" {
		out.Problems = []string{"Chrome couldn't open it: " + nav.ErrorText}
		return out
	}
	wait := cmp.Or(r.loads, pageLoadWait)
	for again := false; ; again = true {
		select {
		case <-log.loaded:
		case <-time.After(wait):
			where, is := log.unstick(ctx, r.cc)
			switch far := log.waitsFor(); {
			case log.silent.Load():
				return out
			case is:
				froze(where)
			case far != "" && !again: // the internet is slow, not the page: as long again
				continue
			case far != "":
				out.Offline = true
				return out
			default:
				problems = append(problems, fmt.Sprintf("it hadn't finished loading after %s", durWords(wait)))
			}
		case <-ctx.Done():
			out.Problems = []string{"it ran out of time"}
			return out
		}
		break
	}
	time.Sleep(skillSettle)
	begins := wedged{} // where its camera stood before a key was pressed (page_wedged.go)
	if script != "" && !stuck {
		// One that freezes while it's used never lets the test end: it's asked for a sign of life meanwhile.
		tctx, cancel := context.WithCancel(ctx)
		at := make(chan string, 1)
		go func() {
			defer close(at)
			for {
				select {
				case <-tctx.Done():
					return
				case <-time.After(2 * time.Second):
				}
				if where, is := log.unstick(tctx, r.cc); is {
					at <- where
					cancel()
					return
				}
			}
		}()
		if r.play.Load() && !r.brief { // (watched as well: one that has frozen by now never answers)
			begins = cameraWedged(tctx, r.cc)
		}
		said, why := runSkillTest(tctx, r.cc, script, scriptName, r.play.Load(), max(r.said, 400))
		cancel()
		if where, is := <-at; log.silent.Load() {
			return out
		} else if is {
			froze(where)
		} else if out.Said = said; why != "" {
			problems = append(problems, why)
		}
		time.Sleep(map[bool]time.Duration{true: 50, false: 300}[r.brief] * time.Millisecond)
	}
	if !stuck { // from here on it's asked for more, and what's asked of a page that doesn't answer waits for good
		if where, is := log.unstick(ctx, r.cc); log.silent.Load() {
			return out
		} else if is {
			froze(where)
		}
	}
	if r.brief {
		log.mu.Lock()
		defer log.mu.Unlock()
		for _, s := range log.exceptions {
			problems = append(problems, "script error: "+s)
		}
		for _, s := range log.failed {
			out.Offline = out.Offline || strings.HasPrefix(s, "http") && offlineRe.MatchString(s)
		}
		out.Problems, out.Left = problems, log.left
		return out
	}
	var facts pageFacts
	if res, err := r.cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": pageState, "returnByValue": true, "timeout": 5000}); err == nil {
		var v struct {
			Result struct {
				Value string `json:"value"`
			} `json:"result"`
		}
		if json.Unmarshal(res, &v) == nil {
			_ = json.Unmarshal([]byte(v.Result.Value), &facts)
		}
	}
	dark, seen := "", image.Image(nil) // hardly anything is to be seen in it (page_dark.go)
	if res, err := r.cc.call(ctx, "Page.captureScreenshot", map[string]any{"format": "png"}); err == nil {
		var v struct {
			Data string `json:"data"`
		}
		if json.Unmarshal(res, &v) == nil {
			if shot, err := base64.StdEncoding.DecodeString(v.Data); err == nil && len(shot) > 0 {
				if seen = decoded(shot); seen != nil {
					dark = nothingSeen(seen)
				}
				drawn := 0
				for _, cv := range facts.Canvases {
					if cv.Shown && cv.Ctx != "" {
						drawn++
					}
				}
				if b := blankWords(shot, facts.TextLen > 0 || facts.Images > len(facts.Broken) || drawn > 0); b != "" {
					problems = append(problems, "it "+b)
				}
			}
		}
	}
	var three threeLook // what's in its 3D scene, and where that's told among the problems
	threeAt := -1
	if r.play.Load() { // what no error tells of (page_three.go)
		if v, has := lookIntoThree(ctx, r.cc); has {
			three, threeAt = v, len(problems)
			for _, s := range v.faults(true) {
				problems = append(problems, inScene+s)
			}
			if len(begins.Things) == 0 || dark != "" { // a player who walked up to a wall; and why it's dark is told below
				v.Wedged = wedged{}
			}
			out.Hints = append(out.Hints, v.hints()...)
			if dark != "" && !stuck {
				if why, fault := whyDark(ctx, r.cc, dark, seen); fault {
					problems = append(problems, darkWords(dark, why))
				}
			}
		}
	}
	if r.play.Load() && !stuck && !r.brief {
		out.View = whatItSees(ctx, r.cc)
	}
	if r.play.Load() && !stuck { // page_loops.go
		frames := watchedFrames(ctx, r.cc)
		out.Slow = frames.slowly()
		if why := frames.multiplies(log.short); why != "" {
			problems = append([]string{"script error: " + why}, problems...)
		}
	}
	if r.play.Load() && !stuck { // it draws all the time, and nothing moves (page_clock.go)
		if why := clockStands(ctx, r.cc, html); why != "" {
			problems = append(problems, why)
		} else if why = clockTwice(html, "the page"); why != "" {
			problems = append(problems, why)
		}
	}
	if r.play.Load() { // what the play gave it that a hidden Chrome can't (playStandIns)
		if res, err := r.cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": "JSON.stringify(window.__chimeraGave || [])", "returnByValue": true}); err == nil {
			var v struct {
				Result struct {
					Value string `json:"value"`
				} `json:"result"`
			}
			if json.Unmarshal(res, &v) == nil {
				_ = json.Unmarshal([]byte(v.Result.Value), &out.Gave)
			}
		}
	}
	facts.Broken = log.heldBack(facts.Broken)
	if len(facts.Broken) > 0 {
		problems = append(problems, "pictures that didn't show: "+strings.Join(facts.Broken, ", "))
	}
	log.mu.Lock()
	out.Kept = log.keptHosts()
	out.Dialogs, out.Left = log.dialogs, log.left
	for _, s := range log.exceptions {
		problems = append(problems, "script error: "+s)
	}
	failed := append([]string(nil), log.failed...)
	for _, s := range log.errors {
		if !onlyOfFiles(s, failed) {
			problems = append(problems, "console error: "+s)
		}
	}
	log.mu.Unlock()
	for _, s := range whereLibrariesAre(ctx, failed) {
		problems = append(problems, "didn't load: "+s)
		if strings.HasPrefix(s, "http") && offlineRe.MatchString(s) {
			out.Offline = true
		}
	}
	if radius := slices.IndexFunc(problems, radiusNaN); r.play.Load() && !stuck && (three.wrongNumbers() || radius >= 0) { // which line that began with (page_nan.go)
		r.cur.Store(nil) // the page's second opening is no part of what it did
		if whence := whenceNaN(ctx, r.cc, base); whence != "" && three.wrongNumbers() {
			three.Whence = whence
			for i, s := range three.faults(true) {
				problems[threeAt+i] = inScene + s
			}
		} else if whence != "" {
			problems[radius] += ". " + whence
		}
	}
	if problems = causeFirst(problems); len(problems) > 6 {
		problems = append(problems[:6], fmt.Sprintf("and %d more", len(problems)-6))
	}
	out.Problems = problems
	return out
}

// onlyOfFiles says whether an error the page wrote says no more than that a file didn't load, which is said of that file
// too, and better: with the names of those that are there.
func onlyOfFiles(said string, failed []string) bool {
	if !didntLoadRe.MatchString(said) {
		return false
	}
	return slices.ContainsFunc(failed, func(f string) bool {
		file, _, ok := strings.Cut(strings.TrimPrefix(f, "`"), "`: ")
		return ok && strings.HasPrefix(f, "`") && strings.Contains(said, file)
	})
}

var didntLoadRe = regexp.MustCompile(`(?i)\b(?:404|not found|(?:couldn't|could not|failed to|can't|cannot|error) (?:be )?(?:load\w*|fetch\w*|open\w*|find))\b`)

// inScene begins what's wrong with a page's 3D scene.
const inScene = "in its 3D scene: "

// causeFirst puts what's wrong with a page's 3D scene behind its script errors, since it mostly comes of them: of a page
// that had stopped at its first picture it was said first that everything is drawn 60% too wide (Dec 26 2026).
func causeFirst(problems []string) []string {
	last := -1
	for i, p := range problems {
		if strings.HasPrefix(p, "script error: ") {
			last = i
		}
	}
	var out, scene []string
	for i, p := range problems {
		if i < last && strings.HasPrefix(p, inScene) {
			scene = append(scene, p)
			continue
		}
		if out = append(out, p); i == last {
			out = append(out, scene...)
		}
	}
	return out
}

// checkSkillDir tests a skill's folder. previews may be nil: the pages are served by
// a rig of the check's own either way.
func checkSkillDir(_ *previewStore, dir string) (c SkillCheck) {
	t0 := time.Now()
	_, hash, _ := skillFiles(os.DirFS(dir))
	c = SkillCheck{Hash: hash, At: t0}
	defer func() { c.Secs = time.Since(t0).Seconds() }()
	pages := skillPages(dir)
	if len(pages) == 0 {
		c.Status, c.Why = "none", "it has no pages in templates/ to test"
		return c
	}
	ctx, cancel := context.WithTimeout(aSkillsTest(context.Background()), skillCheckTime)
	defer cancel()
	rig, why := startPageRig(ctx, false)
	if rig == nil {
		c.Status, c.Why = "untested", why
		return c
	}
	defer rig.stop()
	ok, offline, silent := true, "", ""
	for _, p := range pages {
		r := checkSkillPage(ctx, rig, dir, p)
		c.Pages = append(c.Pages, r)
		if !r.OK {
			ok = false
			if c.Why == "" {
				c.Why = p + ": " + strings.Join(r.Problems, "; ")
			}
			if r.Offline && offline == "" {
				offline = p
			}
			if r.silent && silent == "" {
				silent = p
			}
		}
	}
	c.Status = "passed"
	switch {
	case offline != "": // what follows from a library that didn't load says nothing about the skill
		c.Status = "untested"
		c.Why = offline + " loads something from the internet, which couldn't be reached, so it couldn't be tested now: it's tested again when Chimera starts, or with Test again"
	case silent != "":
		c.Status = "untested"
		c.Why = silent + " couldn't be tested now: " + silentWords + ". It's tested again when Chimera starts, or with Test again"
	case !ok:
		c.Status = "failed"
	}
	return c
}

// checkSkillPage opens one page, runs its test and says what went wrong, if anything.
func checkSkillPage(ctx context.Context, rig *pageRig, dir, rel string) (r SkillPageResult) {
	t0 := time.Now()
	r = SkillPageResult{Path: rel}
	defer func() { r.Secs = time.Since(t0).Seconds() }()
	html, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
	if err != nil {
		r.Problems = []string{"it can't be read: " + err.Error()}
		return r
	}
	// The skill's assets/ stand for the chat's folder the page will be saved in.
	assets := filepath.Join(dir, "assets")
	folder := assets
	if fi, err := os.Stat(folder); err != nil || !fi.IsDir() {
		folder = ""
	}
	script := ""
	if test := skillTestFor(dir, rel); test != "" {
		r.Test = test
		code, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(test)))
		if err != nil {
			r.Problems = []string{"its test can't be read: " + err.Error()}
			return r
		}
		script = strings.Replace(string(code), shopHadNoStorage, "", 1)
	}
	run := rig.run(ctx, string(html), folder, assets, script, r.Test)
	r.Said, r.Offline, r.silent = run.Said, run.Offline, run.Silent
	for _, p := range run.Problems {
		r.Problems = append(r.Problems, strings.ReplaceAll(p, "not in the chat's folder", "not in the skill's assets/ folder"))
	}
	r.OK = len(r.Problems) == 0 && !run.Silent
	return r
}

// offlineRe is Chrome's word for an address it couldn't reach at all.
var offlineRe = regexp.MustCompile(`net::ERR_(INTERNET_DISCONNECTED|NAME_NOT_RESOLVED|NAME_RESOLUTION_FAILED|CONNECTION_(REFUSED|RESET|CLOSED|TIMED_OUT|FAILED)|TIMED_OUT|NETWORK_CHANGED|ADDRESS_UNREACHABLE|NETWORK_ACCESS_DENIED|PROXY_CONNECTION_FAILED)`)

// stackLineRe finds "<anonymous>:29:3" in a stack: a line of the evaluated test.
var stackLineRe = regexp.MustCompile(`<anonymous>:(\d+):\d+`)

// runSkillTest runs a page's test in it: what it gave back, and why it failed ("" when
// it didn't). gesture runs it as a person's doing (the play's): what a page may do only after
// a person's key or click, it may do while it runs.
func runSkillTest(ctx context.Context, cc *cdpConn, code, name string, gesture bool, most int) (said, why string) {
	limit := skillTestTime
	if end, has := ctx.Deadline(); has { // something has to be left for looking at the page after it
		left := time.Until(end)
		limit = min(limit, left-min(12*time.Second, left/3))
	}
	tctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	prefix := "(async () => {\n" + skillTestKit
	expr := prefix + code + "\n})()"
	res, err := cc.call(tctx, "Runtime.evaluate", map[string]any{"expression": expr, "awaitPromise": true, "returnByValue": true, "userGesture": gesture})
	if err != nil {
		if tctx.Err() != nil {
			return "", fmt.Sprintf("its test (%s) didn't finish in %s", name, durWords(limit.Round(time.Second)))
		}
		return "", "its test couldn't run (" + err.Error() + ")"
	}
	var v struct {
		Result struct {
			Type  string `json:"type"`
			Value any    `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text       string `json:"text"`
			LineNumber int    `json:"lineNumber"`
			Exception  *struct {
				Description string `json:"description"`
				Value       any    `json:"value"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(res, &v); err != nil {
		return "", "its test's result couldn't be read"
	}
	if d := v.ExceptionDetails; d != nil {
		msg := d.Text
		if d.Exception != nil {
			switch {
			case d.Exception.Description != "":
				msg, _, _ = strings.Cut(d.Exception.Description, "\n")
			case d.Exception.Value != nil:
				msg = fmt.Sprint(d.Exception.Value)
			}
		}
		msg = strings.TrimPrefix(strings.TrimPrefix(msg, "Uncaught "), "Error: ")
		// The test's own line: the first place in the stack that's in the test, not the kit.
		skip, lines := strings.Count(prefix, "\n"), strings.Count(code, "\n")+1
		where := name
		// Chrome's lineNumber is where the error was made, in the page's own script too when
		// the test called a function of the page's that threw (a long test then got the page's
		// line 307 as its own, Nov 28); the stack's <anonymous> frames are the test's.
		var cands []int
		if d.Exception == nil || !strings.Contains(d.Exception.Description, "\n    at ") {
			cands = append(cands, d.LineNumber)
		}
		if d.Exception != nil {
			for _, m := range stackLineRe.FindAllStringSubmatch(d.Exception.Description, -1) {
				var n int
				fmt.Sscan(m[1], &n)
				cands = append(cands, n-1)
			}
		}
		for _, n := range cands {
			if l := n - skip + 1; l >= 1 && l <= lines {
				where = fmt.Sprintf("%s, line %d", name, l)
				break
			}
		}
		return "", fmt.Sprintf("its test failed: %s (%s)", capRunes(msg, 300), where)
	}
	switch x := v.Result.Value.(type) {
	case nil:
	case string:
		said = x
	default:
		b, _ := json.Marshal(x)
		said = string(b)
	}
	return capRunes(said, most), ""
}

// runSkillCheckCLI is chimera --check-skill <folder>: the test Chimera runs before a
// skill is offered, from a terminal.
func runSkillCheckCLI(dir string) int {
	sk, err := readSkillDir(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, dir+": "+err.Error())
		return 2
	}
	if sk.Problem != "" {
		fmt.Printf("%s: %s\n", sk.Name, sk.Problem)
		return 1
	}
	fmt.Printf("%s: %s\n", sk.Name, sk.Description)
	c := checkSkillDir(nil, dir)
	for _, p := range c.Pages {
		state := "passed"
		if !p.OK {
			state = "FAILED"
		}
		line := fmt.Sprintf("  %s: %s in %.1f s", p.Path, state, p.Secs)
		if p.Test != "" {
			line += " (" + p.Test + ")"
		}
		fmt.Println(line)
		if p.Said != "" {
			fmt.Println("    it said: " + p.Said)
		}
		for _, x := range p.Problems {
			fmt.Println("    - " + x)
		}
	}
	fmt.Printf("%s: %s in %.1f s", sk.Name, c.Status, c.Secs)
	if c.Why != "" && c.Status != "failed" {
		fmt.Printf(" (%s)", c.Why)
	}
	fmt.Println()
	if c.Status == "passed" || c.Status == "none" {
		return 0
	}
	return 1
}
