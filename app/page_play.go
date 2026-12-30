package main

// Playing the page a model wrote (the user's yes, Nov 28). Chimera tests its own templates
// before a model is given one (skills_check.go), but not what the model writes from them: on
// Nov 28 a game qwen3.5:9b wrote on FX4 from the snake template loaded fine and crashed as
// soon as the train moved (dx is not defined). So when a reply holds a whole page, Chimera
// opens it in a hidden Chrome the way the chat shows pages (pageRig: sandboxed, the chat's
// folder behind it), plays it for about four seconds (Space, Enter, a tap, the arrow keys,
// WASD) and says under the reply whether it ran or what broke, before the reply is done.
// Until Dec 9 only a chat that had a skill was played: on Dec 8 qwen3.8:27b wrote a game
// from scratch that died as it started (THREE.FullScreenQuad is not a constructor), and
// nothing said so. Now any Ollama chat's page is, if it runs code (runsCode). Engines check
// their own pages (check_page), so their replies aren't played.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// PageCheck is how the play of a reply's page went.
type PageCheck struct {
	OK       bool     `json:"ok"`
	Problems []string `json:"problems,omitempty"`
	Hints    []string `json:"hints,omitempty"`  // what looks off in it and may be meant so: it's no reason to say that it broke
	Played   string   `json:"played,omitempty"` // what was done to it
	Why      string   `json:"why,omitempty"`    // why it couldn't be played
	Secs     float64  `json:"secs"`
	Chars    int      `json:"chars"`
	Skills   []string `json:"skills,omitempty"` // the skills its message, or its chat, went with
	// Held: played kept to its own folder and code libraries, since the chat had read the web, or files
	// from outside its folder (web_guard.go); Kept are the sites it tried to reach besides.
	Held bool     `json:"held,omitempty"`
	Kept []string `json:"kept,omitempty"`
	// HeldFor is "files" when it was only for files from outside the chat's folder.
	HeldFor string `json:"held_for,omitempty"`

	// Tried is how a program tried the page out, with Hydra on (hydra_tried.go).
	Tried *PageTried `json:"tried,omitempty"`

	view cameraView // what its camera sees of its things, for whoever knows what was asked for (page_unseen.go)
}

var pagePlayTime = 75 * time.Second // what it does itself has a minute of that (runSkillTest); shorter in a test

// startScreenJS finds the button that gets a page past its start screen (startScreen.button), and what
// covers its middle (startScreen.cover).
const startScreenJS = `const startScreen = (() => {
const words = (e) => (e.textContent || e.value || e.getAttribute("aria-label") || "").replace(/[\s"“”]+/g, " ").trim().slice(0, 30);
const shown = (e) => {
  const r = e.getBoundingClientRect(), x = r.left + r.width / 2, y = r.top + r.height / 2, top = r.width > 8 && r.height > 8 && x > 0 && y > 0 && x < innerWidth && y < innerHeight && document.elementFromPoint(x, y);
  return top && !e.disabled && e.contains(top) && (!e.checkVisibility || e.checkVisibility({ opacityProperty: true, visibilityProperty: true }));
};
const cover = (e) => { // the screen or panel of its own that something stands on: over the window's middle, with a heading or a backdrop. A game's own display lies there too, with its "Pause"
  const middle = document.elementFromPoint(innerWidth / 2, innerHeight / 2);
  for (let p = e; p && p !== document.body; p = p.parentElement) {
    if (p.querySelector("canvas")) return null;
    const s = getComputedStyle(p);
    if (/fixed|absolute/.test(s.position) && p.contains(middle)
      && (p.querySelector("h1, h2, h3") || s.backdropFilter !== "none" || s.backgroundImage !== "none" || !/, 0(\.0\d*)?\)$/.test(s.backgroundColor))) return p;
  }
  return null;
};
const starts = /^\W*(start|play|begin|launch|new game)( the)?( game| now)?\W*$/i, aside = /pause|menu|how|help|option|setting|credit|about|mute|sound|music|back|close|cancel|quit|exit|reset|clear|delete|remove|download|copy|share|full|^\W*$/i;
const button = (pressed) => {
  const all = [...document.querySelectorAll('button, [role="button"], input[type="button"], input[type="submit"], a[href="#"]')].filter((e) => !pressed.includes(e) && shown(e)), on = all.filter((e) => cover(e.parentElement));
  return on.find((e) => starts.test(words(e))) || on.find((e) => !aside.test(words(e))) || (!pressed.length && all.find((e) => starts.test(words(e))));
};
return { words, button, cover: () => cover(document.elementFromPoint(innerWidth / 2, innerHeight / 2)) };
})();
`

// pagePlayScript is what the play does once the page has loaded (with skillTestKit's T):
// what starts most games and moves most players. A start screen that's still there after that
// has its button pressed, "Cast off" as well as "Start": a game about a balloon waited for its
// "Launch" below the middle of the window, and what broke behind it nobody would have been told
// (Dec 26 2026). It's the button on what covers the window, or else one that says just "Start",
// "Play" and the like, never "Reset" or "Delete". A page that isn't a game comes to no harm:
// the keys are synthetic, so they don't scroll, type or send a form, and the tap clicks
// whatever is at the middle of the page (its canvas's, when it has one). A link that click
// follows, a form it sends or a reload the page asks for is called off, and a dialog the
// page opens is answered (pageRig.keep), so what the play finds is the page's own. The keys
// and the tap count as a person's, so after them a page may play sound, vibrate, copy or
// share, and it's given full screen and pointer lock when it asks (asPlay). It says what it
// tapped, for the line under the reply and for Ask it to fix that.
const pagePlayScript = startScreenJS + `const press = async (code, ms) => { T.down(code); await T.wait(ms); T.up(code); await T.frames(2); };
await press("Space", 80);
await press("Enter", 80);
let at, tapped = "the middle of its canvas";
try { at = T.at(0.5, 0.5); } catch (e) { at = [innerWidth / 2, innerHeight / 2]; tapped = "the middle of the page"; }
await T.tap(at[0], at[1], 80);
await T.wait(500);
const pressed = [];
for (let n = 0; n < 3; n++) {
  const b = startScreen.button(pressed);
  if (!b) break;
  tapped += ", pressed “" + startScreen.words(b) + "”";
  pressed.push(b);
  await T.click(b);
  await T.wait(400);
}
for (const k of ["ArrowRight", "ArrowUp", "ArrowLeft", "ArrowDown", "KeyD", "KeyW", "KeyA", "KeyS", "Space"]) await press(k, 220);
await T.wait(1200);
return "pressed Space and Enter, tapped " + tapped + ", then held the arrow keys, WASD and Space in turn, for about 4 seconds";`

// pageCodeRe finds what makes a page run code: a script (inline, from a file or a library,
// in an SVG), a canvas (which draws nothing without one) or an event handler written in a
// tag (onclick="…", onload="…").
var pageCodeRe = regexp.MustCompile(`(?i)<script[\s>/]|<canvas[\s>/]|<[a-z][^<>]*\son[a-z]+\s*=`)

// runsCode says whether a page is worth its play (about 6 s of the person's wait and a hidden
// Chrome): only one that runs code. The play is for what breaks as a page runs (script and
// console errors, a crash on a key or a tap), and a page with no script, canvas or handler
// has nothing that runs or answers a key. What the play could still find on one, a picture
// or a stylesheet that isn't in the chat's folder or a blank page, the chat's own preview
// shows as soon as the page appears, and "breaks when it runs" would be the wrong words for
// a résumé's placeholder photo. HTML emails, letters, résumés and invoices are pages like that.
func runsCode(page string) bool {
	return pageCodeRe.MatchString(page)
}

// pageFixAsk begins what Ask it to fix that puts in the message box (fixpage in
// web/app.js; a test keeps the two the same). No skill is picked for such a message
// (asksForFix, skills_pick.go).
const pageFixAsk = "The page you wrote breaks when it runs."

// pageOffAsk begins it for a page that ran, and in which something looks off (PageCheck.Hints).
const pageOffAsk = "The page you wrote runs, but something in it looks off."

// pageLineRe finds where a problem says it happened in the page itself.
var pageLineRe = regexp.MustCompile(`(?:\(|called from )the page, line (\d+)(?:, column (\d+))?\)`)

// quoteLines puts the page's own line after each script error that names one, and for a
// reassigned constant the line that declared it. A model can't count its way to "line
// 414": given only the number, qwen3.8 sent the same page back saying it had fixed
// something else, and given both lines it fixed it (Nov 29). A console error's line is
// only where it was logged (a catch's console.error), so it's left as it is, unless its
// own words name the place, with a column, as the kit of /pixel-art does.
func quoteLines(problems []string, page string) []string {
	lines := strings.Split(strings.ReplaceAll(page, "\r\n", "\n"), "\n")
	out := make([]string, len(problems))
	for i, p := range problems {
		out[i] = p
		if strings.Contains(p, loopMultiplies) { // every place it's started from: one of them has to go
			told := map[int]bool{}
			for _, m := range pageLineRe.FindAllStringSubmatch(p, -1) {
				if n, _ := strconv.Atoi(m[1]); n > 0 && n <= len(lines) && !told[n] {
					told[n] = true
					out[i] += fmt.Sprintf(". Line %d is %s", n, inlineCode(clipLine(lines[n-1], 0)))
				}
			}
			continue
		}
		m := pageLineRe.FindStringSubmatch(p)
		if m == nil || !strings.HasPrefix(p, "script error: ") && !(strings.HasPrefix(p, "console error: ") && m[2] != "") && !strings.HasPrefix(p, stillClock) && !strings.HasPrefix(p, stillSteps) {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		col, _ := strconv.Atoi(m[2]) // a console error's place has no column
		if n < 1 || n > len(lines) || strings.TrimSpace(lines[n-1]) == "" {
			continue
		}
		out[i] = fmt.Sprintf("%s. Line %d is %s", p, n, inlineCode(clipLine(lines[n-1], col))) + missingElement(p, lines, n, col) + callersLines(p, lines, n) + whereItsMade(p, lines, n)
		if strings.Contains(p, "Assignment to constant variable") {
			if name, at := constBehind(lines, n-1, col); at >= 0 && at != n-1 {
				out[i] += fmt.Sprintf(". %s is a const, declared on line %d: %s", inlineCode(name), at+1, inlineCode(clipLine(lines[at], 0)))
			}
		}
	}
	return out
}

// byteAt is where Chrome's column (counted from 1, in UTF-16 units) falls in a line.
func byteAt(line string, col int) int {
	units := 0
	for i, r := range line {
		if units >= col-1 {
			return i
		}
		units += utf16.RuneLen(r)
	}
	return len(line)
}

// clipLine is a line short enough to quote: trimmed, and when long the part round col.
func clipLine(line string, col int) string {
	const most = 160
	r := []rune(line)
	if len(r) > most {
		at := len([]rune(line[:byteAt(line, col)]))
		from := max(0, min(at-most/2, len(r)-most))
		s := strings.TrimSpace(string(r[from : from+most]))
		if from > 0 {
			s = "…" + s
		}
		if from+most < len(r) {
			s += "…"
		}
		return s
	}
	return strings.TrimSpace(line)
}

// inlineCode is text as Markdown code, whatever backticks it holds.
func inlineCode(s string) string {
	ticks := "`"
	for strings.Contains(s, ticks) {
		ticks += "`"
	}
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") {
		s = " " + s + " "
	}
	return ticks + s + ticks
}

var (
	nameAtRe     = regexp.MustCompile(`^[\p{L}_$][\p{L}\p{N}_$]*`)
	nameBeforeRe = regexp.MustCompile(`([\p{L}_$][\p{L}\p{N}_$]*)[ \t]*$`)
	// strings and line comments, whose braces don't count
	notCodeRe = regexp.MustCompile("\"(?:\\\\.|[^\"\\\\])*\"|'(?:\\\\.|[^'\\\\])*'|`(?:\\\\.|[^`\\\\])*`|//.*$")
)

// constBehind is the constant that line at assigns at col, and the line declaring it
// among those in reach (blocks closed in between are passed over); -1 when it can't
// tell. Chrome's column is at the name for ++x and [a] = …, else at the operator.
func constBehind(lines []string, at, col int) (string, int) {
	b := byteAt(lines[at], col)
	name := nameAtRe.FindString(lines[at][b:])
	if name == "" {
		m := nameBeforeRe.FindStringSubmatch(lines[at][:b])
		if m == nil {
			return "", -1
		}
		name = m[1]
	}
	q := regexp.QuoteMeta(name)
	edge := `(?:[^\p{L}\p{N}_$]|$)`
	decl := regexp.MustCompile(`(?:^|[^\p{L}\p{N}_$.])const\s+(?:` + q + edge +
		`|[\[{][^=;]*?(?:^|[^\p{L}\p{N}_$.])` + q + `(?:[^\p{L}\p{N}_$:]|$)|[^;]*?,\s*` + q + `\s*=)`)
	depth := 0
	closing := func(s string) { // right to left: a } shuts a block off, its { opens it again
		for i := len(s) - 1; i >= 0; i-- {
			switch {
			case s[i] == '}':
				depth++
			case s[i] == '{' && depth > 0:
				depth--
			}
		}
	}
	for i := at; i >= 0; i-- {
		text := notCodeRe.ReplaceAllStringFunc(lines[i], func(s string) string { return strings.Repeat(" ", len(s)) })
		if i == at {
			text = text[:min(b, len(text))]
		}
		end := len(text)
		found := decl.FindAllStringIndex(text, -1)
		for k := len(found) - 1; k >= 0; k-- {
			from := found[k][0] + strings.Index(text[found[k][0]:], "const")
			closing(text[from:end])
			if depth == 0 {
				return name, i
			}
			end = from
		}
		closing(text[:end])
	}
	return "", -1
}

// chatSkills is the skills a chat's messages went with, of those it still sends (a
// compacted chat's summed-up part has lost its lines): a later reply in it gets the room to
// write the page again and the characters a skill asks for (characters.go), and the play of
// its page names them.
func chatSkills(sess *Session) []string {
	var names []string
	for _, m := range compactedMessages(sess) {
		if m.Role != "user" {
			continue
		}
		for _, n := range m.Skills {
			if !contains(names, n) {
				names = append(names, n)
			}
		}
	}
	return names
}

// pageInReply is the biggest whole page in a reply: a closed html code block with
// <html, <!doctype html or <body in it. A block cut off before its fence closes isn't one.
// A reply with no code fence at all may hold a page written out bare (qwen3.5:9b did, 2
// of 35 times, Nov 28): the chat shows that as a page (md() in app.js), so it's played as
// one, from <!doctype html to the first </html> as the chat takes it. A block of edits isn't a
// page, in any form, even when what it finds has <body> in it (page_edit.go).
func pageInReply(content string) (string, bool) {
	page, _, _, ok := pageBlock(content)
	return page, ok
}

var (
	pageFenceRe = regexp.MustCompile("(?m)^\\s{0,3}(```|~~~)")
	barePageRe  = regexp.MustCompile(`(?is)<!doctype html.*?</html>`)
)

// fenceInPage says whether a reply's page was cut short by a line of backticks inside it:
// its ```html block has no </html>, and the reply has one after the block. The chat shows
// the page only to that line too (md() in app.js). qwen3.5:9b did it in 2 of 8 docs sites
// (Nov 28), fencing code inside them with three backticks; its play then said only that
// the docs never ran.
func fenceInPage(content, page string) bool {
	low := strings.ToLower(page)
	if strings.Contains(low, "</html>") || !(strings.Contains(low, "<html") || strings.Contains(low, "<!doctype html")) {
		return false
	}
	content = strings.ReplaceAll(content, "\r\n", "\n")
	i := strings.Index(content, page)
	return i >= 0 && strings.Contains(strings.ToLower(content[i+len(page):]), "</html>")
}

// fenceInPageProblem is how the play words it, first among what broke.
func fenceInPageProblem(page string) string {
	return fmt.Sprintf("the page stops after its line %d: a line of three backticks inside it ended its ```html block there, so the chat shows it cut short too. Inside the page, fence code with ~~~ instead",
		strings.Count(page, "\n")+1)
}

func wholePage(s string) bool {
	low := strings.ToLower(s)
	return strings.Contains(low, "<html") || strings.Contains(low, "<!doctype html") || strings.Contains(low, "<body")
}

// runPlayPageCLI is chimera --play-page <file.html>: the play a reply's page gets, from a
// terminal, with the page's own folder behind it.
func runPlayPageCLI(file string) int {
	b, err := os.ReadFile(file)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	html, cut := string(b), false
	if pageFenceRe.MatchString(html) { // a reply saved as Markdown: its page
		if p, ok := pageInReply(html); ok {
			html, cut = p, fenceInPage(html, p)
		}
	}
	dir, err := filepath.Abs(filepath.Dir(file)) // the page's own folder, as a chat's is
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	pc := playPage(context.Background(), html, dir, false)
	pc.missed("")
	if cut && pc.Why == "" {
		pc.OK, pc.Problems = false, append([]string{fenceInPageProblem(html)}, pc.Problems...)
	}
	switch {
	case pc.Why != "":
		fmt.Printf("couldn't play it: %s\n", pc.Why)
		return 2
	case pc.OK:
		fmt.Printf("ran with no errors in %.1f s (%s)\n", pc.Secs, pc.Played)
		for _, h := range pc.Hints {
			fmt.Println("  ? " + h)
		}
		return 0
	}
	fmt.Printf("broke in %.1f s (%s):\n", pc.Secs, pc.Played)
	for _, p := range append(pc.Problems, pc.Hints...) {
		fmt.Println("  - " + p)
	}
	return 1
}

// playPage plays a page, with folder (the chat's, or "") behind it.
func playPage(ctx context.Context, html, folder string, held bool) (pc PageCheck) {
	t0 := time.Now()
	pc.Chars, pc.Held = len(html), held
	defer func() { pc.Secs = time.Since(t0).Seconds() }()
	cctx, cancel := context.WithTimeout(ctx, pagePlayTime)
	defer cancel()
	rig, why := startPageRig(cctx, held, playSwitches...)
	if rig == nil {
		pc.Why = why
		return pc
	}
	defer rig.stop()
	rig.asPlay(cctx)
	run := rig.run(cctx, html, folder, folder, pagePlayScript, "the play")
	if ctx.Err() != nil {
		return PageCheck{Why: "stopped", Chars: len(html)}
	}
	pc.Played, pc.Kept = run.Said, run.Kept
	if kept := keptWords(run.Dialogs, run.Left, run.Gave); kept != "" {
		pc.Played = strings.TrimPrefix(pc.Played+"; "+kept, "; ")
	}
	if run.Offline {
		pc.Why = "something it loads from the internet couldn't be reached, so it couldn't be played now"
		return pc
	}
	if run.Silent {
		pc.Why = silentWords + ", so it couldn't be played now"
		return pc
	}
	for _, p := range quoteLines(run.Problems, html) {
		if strings.HasPrefix(p, "its test (the play) didn't finish") && run.Slow != "" { // nothing broke
			run.Hints = append([]string{run.Slow}, run.Hints...)
			continue
		}
		pc.Problems = append(pc.Problems, playWords(p))
	}
	pc.OK, pc.Hints, pc.view = len(pc.Problems) == 0, run.Hints, run.View
	return pc
}

// playWords is a problem in the play's words, not a skill's test's (runSkillTest): "its test
// couldn't run (…)" was what the play said of a page that only reloaded itself (Dec 9).
func playWords(p string) string {
	for _, w := range [][2]string{
		{"its test failed: ", "the play stopped: "},
		{"its test (the play) didn't finish", "the play didn't finish"},
		{"its test couldn't run", "the play couldn't run"},
		{"its test's result couldn't be read", "the play's result couldn't be read"},
	} {
		if rest, ok := strings.CutPrefix(p, w[0]); ok {
			return w[1] + rest
		}
	}
	return p
}

// keptWords says what the play kept from happening (pageRig.keep), after what it did: the
// dialogs it answered (one may be how the page shows an error it caught), where the page tried
// to go, and what it was given that a hidden Chrome can't give (playStandIns).
func keptWords(dialogs, left, gave []string) string {
	var parts []string
	switch len(dialogs) {
	case 0:
	case 1:
		parts = append(parts, "answered OK to the page's dialog "+quoteList(dialogs))
	default:
		parts = append(parts, "answered OK to the page's dialogs "+quoteList(dialogs))
	}
	if len(left) > 0 {
		parts = append(parts, "kept the page from "+andList(left))
	}
	if len(gave) > 0 {
		parts = append(parts, "gave it "+andList(gave)+" when it asked, as the chat's preview does; a hidden Chrome can't")
	}
	return strings.Join(parts, "; ")
}

// Keeping a played page where it is (pageRig.play). Without it the play's tap followed a
// landing page's link and sent a contact form, a game that restarts with location.reload()
// reloaded, and the play said each broke ("Inspected target navigated or closed"); an
// alert() held it for its whole minute and it said the play never finished (Dec 9). Chrome's
// own way for a page to call off where it goes (the Navigation API) is off on the opaque
// origin a sandboxed preview has, so Chimera does it: once the page's own document is asked
// for, another for the same frame is called off (Fetch), and a dialog is answered.

// playKeepDialogs and playKeepLeft are how many of each the play says it kept.
const playKeepDialogs, playKeepLeft = 3, 3

// playSwitches are the play's Chrome's own: sound plays without a person's key or click
// first, as it does in the chat's preview once they've pressed one.
var playSwitches = []string{"--autoplay-policy=no-user-gesture-required"}

// asPlay makes a rig the play's (pageRig.play): it keeps the page where it is (keep), its
// script runs as a person's doing (runSkillTest's gesture), the page is as focused as one a
// person is playing, and what a hidden Chrome can't give is stood in for (playStandIns).
// Without them the play said a page broke when, after its key or tap, it played a sound,
// vibrated, copied, shared, or asked for full screen or pointer lock (Dec 9: "play() failed
// because the user didn't interact with the document first", "Document is not focused",
// "Must be handling a user gesture", "not granted", "WrongDocumentError: … not valid for
// pointer lock"). In the chat's preview a person's key or click allows each of them.
func (r *pageRig) asPlay(ctx context.Context) {
	r.play.Store(true)
	r.focus(ctx)
	r.before(ctx, playStandIns+"\n"+webgpuHookJS+"\n"+threeHookJS+"\n"+loopsHookJS)
}

func (r *pageRig) focus(ctx context.Context) {
	_, _ = r.cc.call(ctx, "Emulation.setFocusEmulationEnabled", map[string]any{"enabled": true})
}

// playStandIns runs before a played page's own scripts. A hidden Chrome has no screen to fill
// and no mouse to lock, even after a person's gesture, so full screen and pointer lock are
// given the way the chat's preview gives them after a click: the element is the document's
// fullscreenElement or pointerLockElement, its change event fires, the promise resolves, and
// leaving them works. A game that waits for the lock to start (three.js's PointerLockControls)
// then starts, and its keys are played. What was given is noted for what was played.
const playStandIns = `(() => { try {
  const gave = [];
  Object.defineProperty(window, "__chimeraGave", { value: gave });
  const gives = (what) => { if (!gave.includes(what)) gave.push(what); };
  const soon = (fn) => new Promise((done) => setTimeout(() => { fn(); done(); }, 0));
  const D = Document.prototype, E = Element.prototype;
  const shadow = (name, now) => {
    const was = Object.getOwnPropertyDescriptor(D, name);
    if (was && was.get) Object.defineProperty(D, name, { configurable: true, enumerable: was.enumerable, get() { return now(was.get.call(this)); } });
  };
  let full = null, locked = null;
  const changed = (el) => el.dispatchEvent(new Event("fullscreenchange", { bubbles: true, composed: true }));
  const toFull = function () { gives("full screen"); const el = this; return soon(() => { full = el; changed(el); }); };
  for (const name of ["requestFullscreen", "webkitRequestFullscreen", "webkitRequestFullScreen"]) if (name in E) E[name] = toFull;
  for (const name of ["fullscreenElement", "webkitFullscreenElement", "webkitCurrentFullScreenElement"]) shadow(name, (real) => full || real);
  for (const name of ["fullscreen", "webkitIsFullScreen"]) shadow(name, (real) => !!full || real);
  for (const name of ["exitFullscreen", "webkitExitFullscreen", "webkitCancelFullScreen"]) {
    const real = D[name];
    if (typeof real === "function") D[name] = function () { if (!full) return real.call(this); const el = full; return soon(() => { full = null; changed(el); }); };
  }
  E.requestPointerLock = function () { gives("pointer lock"); const el = this; return soon(() => { locked = el; document.dispatchEvent(new Event("pointerlockchange")); }); };
  shadow("pointerLockElement", (real) => locked || real);
  const unlock = D.exitPointerLock;
  D.exitPointerLock = function () { if (!locked) return unlock.call(this); locked = null; setTimeout(() => document.dispatchEvent(new Event("pointerlockchange")), 0); };
} catch (e) {} })();`

// keep answers an event that would take a played page away, and says whether it was one.
func (r *pageRig) keep(cc *cdpConn, m cdpMsg) bool {
	l := r.cur.Load()
	switch m.Method {
	case "Page.javascriptDialogOpening":
		answer, kind, said := dialogAnswer(m)
		answer["accept"] = kind != "beforeunload" // asked whether to leave: it stays
		if l != nil && kind != "beforeunload" {
			l.mu.Lock()
			if len(l.dialogs) < playKeepDialogs {
				l.add(&l.dialogs, said)
			}
			l.mu.Unlock()
		}
		go r.answer(cc, "Page.handleJavaScriptDialog", answer)
		return true
	case "Page.frameRequestedNavigation":
		if l != nil {
			l.mu.Lock()
			l.asks++
			l.mu.Unlock()
		}
	case "Fetch.requestPaused":
		var p struct {
			RequestID string `json:"requestId"`
			FrameID   string `json:"frameId"`
			NetworkID string `json:"networkId"`
			Type      string `json:"resourceType"` // "" from one that's asked about documents alone
			Request   struct {
				URL     string            `json:"url"`
				Method  string            `json:"method"`
				Headers map[string]string `json:"headers"`
			} `json:"request"`
		}
		if json.Unmarshal(m.Params, &p) != nil || p.RequestID == "" {
			return true
		}
		head := func(name string) string {
			for k, v := range p.Request.Headers {
				if strings.EqualFold(k, name) {
					return v
				}
			}
			return ""
		}
		want, first := p.Request.Method, p.Request.Method == "OPTIONS" // Chrome asks first whether a page may send JSON there, or a key
		if first {
			want = firstOf(head("Access-Control-Request-Method"), want)
		}
		if l != nil {
			l.mu.Lock()
			l.asks++
			l.mu.Unlock()
		}
		if l != nil && ((p.Type == "" || p.Type == "Document") && l.leaving(p.FrameID, p.NetworkID, p.Request.URL, p.Request.Method) || r.tried.Load() && staysHome(l.base, p.Request.URL, p.Request.Method)) {
			go r.answer(cc, "Fetch.failRequest", map[string]any{"requestId": p.RequestID, "errorReason": "Aborted"})
		} else if l != nil && r.walks.Load() && staysHome(l.base, p.Request.URL, want) && !r.asItOpens(p.Request.URL, want) {
			asks := want == "GET" || want == "HEAD"
			if !first {
				l.mu.Lock()
				if l.stayed++; asks {
					l.unheard++
				} else if home(p.Request.URL) { // it doesn't hear what its server would say
					l.madeUp++
				}
				l.mu.Unlock()
			}
			if asks && !first {
				go r.answer(cc, "Fetch.failRequest", map[string]any{"requestId": p.RequestID, "errorReason": "Aborted"})
			} else {
				go r.answer(cc, "Fetch.fulfillRequest", map[string]any{"requestId": p.RequestID, "responseCode": 200, "body": base64.StdEncoding.EncodeToString([]byte(`{"ok": true, "success": true}`)),
					"responseHeaders": []map[string]string{{"name": "Content-Type", "value": "application/json"}, {"name": "Access-Control-Allow-Origin", "value": firstOf(head("Origin"), "*")},
						{"name": "Access-Control-Allow-Credentials", "value": fmt.Sprint(head("Origin") != "")}, {"name": "Access-Control-Allow-Methods", "value": firstOf(head("Access-Control-Request-Method"), "*")},
						{"name": "Access-Control-Allow-Headers", "value": firstOf(head("Access-Control-Request-Headers"), "*")}}})
			}
		} else {
			go r.answer(cc, "Fetch.continueRequest", map[string]any{"requestId": p.RequestID})
		}
		return true
	}
	return false
}

// timeInRe is the time in an address, or a number made up, which keeps a browser from giving back what it has: "/state?t=1767078000123".
var timeInRe = regexp.MustCompile(`\d{10,}(?:\.\d+)?|\b0\.\d{8,}`)

// asItOpens is whether a page only asks for what it has asked for before anything was pressed.
func (r *pageRig) asItOpens(u, method string) bool {
	if method != "GET" && method != "HEAD" {
		return false
	}
	u = timeInRe.ReplaceAllString(u, "0")
	if !r.presses.Load() {
		r.atHome.Store(u, true)
		return true
	}
	_, had := r.atHome.Load(u)
	return had
}

// answer sends Chrome what keep decided, off the loop that reads its events.
func (r *pageRig) answer(cc *cdpConn, method string, params any) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _ = cc.call(ctx, method, params)
}

// leaving says whether a document asked for is the page going elsewhere: the first one asked
// for is the page itself (its frame is noted), and another for that frame is it leaving
// (said in keptWords' words, and its failure isn't the page's). A frame inside the page loads
// as it would. One that isn't open yet may still go on, to another page beside it or to itself, a few times: an intro shown
// once, a sign-in. Called off there, it would stand half made for good, since Chrome never says that it has loaded.
func (l *pageLog) leaving(frame, netID, u, method string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.frame == "" {
		l.frame = frame
		return false
	}
	if frame != l.frame {
		return false
	}
	select {
	case <-l.loaded:
	default:
		if l.goesOn++; l.goesOn < 5 && method == "GET" && strings.HasPrefix(u, l.base) {
			return false
		}
	}
	if netID != "" {
		if l.calledOff == nil {
			l.calledOff = map[string]bool{}
		}
		l.calledOff[netID] = true
	}
	if len(l.left) < playKeepLeft {
		where, _, _ := strings.Cut(u, "#")
		where, _, _ = strings.Cut(where, "?") // a form sent by GET: the page it went to
		to := l.short(where)
		switch {
		case method == "POST" && to == "the page":
			l.add(&l.left, "sending a form")
		case method == "POST":
			l.add(&l.left, "sending a form to "+to)
		case to == "the page":
			l.add(&l.left, "reloading")
		default:
			l.add(&l.left, "going to "+to)
		}
	}
	return true
}
