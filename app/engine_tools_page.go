package main

// check_page (tool set 2, the user's pick on Nov 27): an engine's model opens a page it
// wrote in a hidden Chrome on this computer and is told what happened, instead of the
// person finding a blank screen. The page is served exactly as the chat's previews
// serve it (previewStore and servePreview, api_chat.go: an origin of its own, sandboxed,
// with the chat's folder behind it and the internet for libraries), from a server of
// this call's own on a free port, so it works whatever port the window is on. Chrome
// gets a fresh profile (none of the person's) and is stopped, with everything it
// started, when the call ends. The screenshot is kept in Chimera's data folder
// (page-checks/), not the chat's, and a vision model looks at it only when there's room
// beside the engine, as for look_at. An engine that sees (Dec 1) gets the screenshot
// itself instead, its copy kept with the chat (showShot).

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	pageCheckTime   = 60 * time.Second // the whole call
	pageWaitDefault = 2 * time.Second  // then, letting its scripts run
	pageWaitMax     = 20 * time.Second
	pageW, pageH    = 1280, 800
	pageListMax     = 15 // lines of each kind given back
	pageShotsKeep   = 60 // screenshots kept in page-checks/
)

// pageLoadWait is how long a page has for its load event (tests set their own).
var pageLoadWait = 20 * time.Second

// pageInstrument runs before the page's own scripts: it notes what kind of drawing
// each canvas was asked for (2d, webgl, webgl2), which nothing else can tell after.
const pageInstrument = `(() => { try {
  const m = new WeakMap();
  Object.defineProperty(window, "__chimeraCtx", { value: m });
  const g = HTMLCanvasElement.prototype.getContext;
  HTMLCanvasElement.prototype.getContext = function (t, ...r) {
    const c = g.call(this, t, ...r);
    if (c && !m.has(this)) m.set(this, String(t));
    return c;
  };
} catch (e) {} })();`

// pageState is what the page holds once it has run a while.
const pageState = `JSON.stringify((() => {
  const b = document.body, m = window.__chimeraCtx;
  const text = b ? (b.innerText || "") : "";
  const canv = [...document.querySelectorAll("canvas")].map((c) => {
    const r = c.getBoundingClientRect();
    return { w: c.width, h: c.height, shown: r.width > 0 && r.height > 0, ctx: (m && m.get(c)) || "" };
  });
  const imgs = [...document.images];
  const broken = imgs.filter((i) => i.complete && i.naturalWidth === 0 && (i.getAttribute("src") || "") !== "").map((i) => i.getAttribute("src")).slice(0, 10);
  return { title: document.title || "", textLen: text.trim().length, sample: text.trim().replace(/\s+/g, " ").slice(0, 240),
    elements: document.getElementsByTagName("*").length, canvases: canv.slice(0, 8), canvasCount: canv.length,
    images: imgs.length, broken, height: document.documentElement ? document.documentElement.scrollHeight : 0 };
})())`

type pageFacts struct {
	Title    string `json:"title"`
	TextLen  int    `json:"textLen"`
	Sample   string `json:"sample"`
	Elements int    `json:"elements"`
	Canvases []struct {
		W, H  int
		Shown bool
		Ctx   string
	} `json:"canvases"`
	CanvasCount int      `json:"canvasCount"`
	Images      int      `json:"images"`
	Broken      []string `json:"broken"`
	Height      int      `json:"height"`
}

// pageLog is what the page said while it ran, gathered from Chrome's events.
type pageLog struct {
	mu         sync.Mutex
	base       string // the page's folder address, for paths in it
	own        string // and its own path there, when it's opened by that: errors in it are "the page"'s then (hydra_tried_round.go)
	folder     string // the chat's folder, to tell a missing file from a refused one
	page       string // its own text, to say on which of its lines a shader's mistake stands (page_shader.go)
	badMap     bool   // its import map isn't JSON (importMapWords)
	exceptions []string
	errors     []string
	warnings   []string
	failed     []string
	seenFail   map[string]bool
	logs       int
	requests   map[string]string // request id -> its address
	waits      map[string]string // of those, the scripts that aren't here yet (waitsFor)
	loaded     chan struct{}
	loadOnce   sync.Once
	crash      func() // told when Chrome has given the page up: it filled its memory (nil: nobody asks)
	// held: the page may reach only its own server and code libraries (heldChrome,
	// web_guard.go); kept is what it tried to reach besides, which isn't a fault of its own.
	held bool
	kept []string
	// A page kept where it is (pageRig.play and keep, page_play.go): its frame, what its
	// dialogs said, where it tried to go, and the requests for that, called off.
	frame     string
	dialogs   []string
	left      []string
	goesOn    int // how often it went to another page, or to itself, before it had loaded
	stayed    int // how often something it sent, or asked for, went nowhere (pageRig.walks),
	unheard   int // and how often it got no answer then,
	madeUp    int // or one that isn't its server's
	calledOff map[string]bool
	asks      int // how often it has asked for anything, while it's tried out (asked, hydra_tried_round.go)
	// check_page's steps (engine_tools_page_steps.go): what the page did besides breaking, in
	// words and in order, where it is, whether it's on its way to another page, and whether the
	// last click was on something made to be clicked.
	went       []string
	at         string
	leavingFor bool
	pressed    bool
	// A script that runs without end (page_stuck.go): the scripts' addresses and the lines they begin on, and who waits
	// to hear where it stopped.
	scripts map[string]string
	starts  map[string]int
	pause   chan json.RawMessage
	silent  atomic.Bool // no script of it is at work, and it doesn't answer: its Chrome's doing (chromeSilent)
}

// heldBack takes the pictures a held page was kept from out of broken (they're kept, not
// broken), and says which sites it was kept from.
func (l *pageLog) heldBack(broken []string) []string {
	if !l.held {
		return broken
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, b := range broken {
		if (strings.HasPrefix(b, "http://") || strings.HasPrefix(b, "https://") || strings.HasPrefix(b, "//")) && !heldOK(absLink(b), l.base) {
			l.add(&l.kept, absLink(b))
			continue
		}
		out = append(out, b)
	}
	return out
}

// absLink is a picture's address as the page wrote it, made whole when it starts with //.
func absLink(s string) string {
	if strings.HasPrefix(s, "//") {
		return "https:" + s
	}
	return s
}

// keptHosts are the sites a held page was kept from, each once, in order.
func (l *pageLog) keptHosts() []string {
	var out []string
	seen := map[string]bool{}
	for _, k := range l.kept {
		h := k
		if u, err := url.Parse(k); err == nil && u.Host != "" {
			h = u.Host
		}
		if !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	return out
}

// missing says whether an address of the page's own points at no file in the chat's
// folder. A sandboxed page's 404 for a picture or a script is often reported only as
// blocked (Chrome's ORB), so the folder is asked.
func (l *pageLog) missing(u string) bool {
	rest, ok := strings.CutPrefix(u, l.base)
	if !ok || l.folder == "" {
		return false
	}
	rest, _, _ = strings.Cut(rest, "?")
	rest, _, _ = strings.Cut(rest, "#")
	if p, err := url.PathUnescape(rest); err == nil {
		rest = p
	}
	if rest == "" {
		return false
	}
	full, err := insideFolder(l.folder, rest)
	if err != nil {
		return true // not there, or hidden or outside (served as not found)
	}
	st, err := os.Stat(full)
	return err != nil || st.IsDir()
}

// notThere is why a file the page asks for doesn't come, with those there whose names are like it: a model that had been told
// of assets/crocodile.glb loaded assets/croc.glb (Dec 26 2026).
func (l *pageLog) notThere(u string) string {
	why := "not in the chat's folder (404)"
	rel, _, _ := strings.Cut(strings.TrimPrefix(u, l.base), "?")
	if p, err := url.PathUnescape(rel); err == nil {
		rel = p
	}
	if l.folder == "" || l.base == "" {
		return why
	}
	if filepath.IsLocal(rel) {
		if _, err := os.Stat(filepath.Join(l.folder, filepath.FromSlash(rel))); err == nil { // and wasn't given (insideFolder)
			return "refused (404): it's hidden, or reached by a link that leads out of the chat's folder"
		}
	}
	near := nearNames(l.folder, rel)
	for _, have := range assetsInFolder(l.folder) { // asked for without its folder, or in another one
		if strings.EqualFold(path.Base(have), path.Base(rel)) && !slices.Contains(near, have) {
			near = append(near, have)
		}
	}
	if len(near) == 0 {
		return why
	}
	for i, n := range near {
		near[i] = "`" + n + "`"
	}
	return why + ", which has " + andList(near)
}

func (l *pageLog) short(u string) string {
	if rest, ok := strings.CutPrefix(u, l.base); ok {
		if rest == "" || rest == l.own {
			return "the page"
		}
		if p, err := url.PathUnescape(rest); err == nil {
			rest = p
		}
		return "`" + rest + "`"
	}
	return u
}

// calledFrom is where in the page an error in another file came from: the page's is the line that can be put right. ""
// when the page isn't in it.
func calledFrom(calls []pageCall) string {
	if len(calls) == 0 {
		return ""
	}
	return fmt.Sprintf(", called from the page, line %d, column %d", calls[0].line, calls[0].col)
}

// callFrame is one of the calls an error came through, as Chrome lists them, the innermost first.
type callFrame struct {
	Function     string `json:"functionName"`
	URL          string `json:"url"`
	LineNumber   int    `json:"lineNumber"`
	ColumnNumber int    `json:"columnNumber"`
}

func (l *pageLog) add(list *[]string, s string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return
	}
	for _, x := range *list {
		if x == s {
			return
		}
	}
	*list = append(*list, s)
}

func (l *pageLog) take(m cdpMsg) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stepEvent(m)
	switch m.Method {
	case "Page.loadEventFired":
		l.loadOnce.Do(func() { close(l.loaded) })
	case "Inspector.targetCrashed":
		if l.crash != nil {
			l.crash()
		}
	case "Runtime.exceptionThrown":
		var p struct {
			ExceptionDetails struct {
				Text         string `json:"text"`
				LineNumber   int    `json:"lineNumber"`
				ColumnNumber int    `json:"columnNumber"`
				URL          string `json:"url"`
				Exception    *struct {
					Description string `json:"description"`
				} `json:"exception"`
				StackTrace struct {
					CallFrames []callFrame `json:"callFrames"`
				} `json:"stackTrace"`
			} `json:"exceptionDetails"`
		}
		if json.Unmarshal(m.Params, &p) != nil {
			return
		}
		d := p.ExceptionDetails
		if d.Exception != nil && strings.Contains(d.Exception.Description, "Failed to parse import map") {
			if s := importMapWords(l.page); s != "" {
				l.badMap = true
				l.add(&l.exceptions, s)
				return
			}
		}
		if l.badMap && d.Exception != nil && strings.Contains(d.Exception.Description, "Failed to resolve module specifier") {
			return // what comes of it
		}
		what := d.Text
		if d.Exception != nil && d.Exception.Description != "" {
			first, _, _ := strings.Cut(d.Exception.Description, "\n")
			if strings.HasPrefix(what, "Uncaught") && !strings.Contains(what, first) {
				what = strings.TrimSpace(what + " " + first)
			} else {
				what = first
			}
		}
		// Thrown by what stands in for the browser's own (page_storage.js), which has no address: the page's line that asked is told.
		// (A script that the page made as it opened, as Babel makes one of React, has none either, and it isn't the library that
		// calls it where that breaks.)
		if at := slices.IndexFunc(d.StackTrace.CallFrames, func(f callFrame) bool { return f.URL != "" }); d.URL == "" && at >= 0 && strings.HasPrefix(d.StackTrace.CallFrames[at].URL, l.base) {
			f := d.StackTrace.CallFrames[at]
			d.URL, d.LineNumber, d.ColumnNumber = f.URL, f.LineNumber, f.ColumnNumber
		}
		var calls []pageCall
		if d.URL != "" {
			stack, from := "", ""
			if d.Exception != nil {
				stack = d.Exception.Description
			}
			calls = l.callsOf(stack, d.StackTrace.CallFrames)
			if l.short(d.URL) != "the page" {
				from = calledFrom(calls)
			}
			what += fmt.Sprintf(" (%s, line %d, column %d%s)", l.short(d.URL), d.LineNumber+1, d.ColumnNumber+1, from)
		}
		what = capRunes(what, 400)
		if slices.ContainsFunc(l.exceptions, func(x string) bool { return x == what || strings.HasPrefix(x, what+", in ") }) {
			return // the same again, sixty times a second maybe, or from another caller: the first one's enough
		}
		if len(l.exceptions) < pageListMax { // who called the function it stands in: more than anybody's told of aren't worth the looking
			what += calledBy(what, calls, l.page)
		}
		l.add(&l.exceptions, what)
	case "Runtime.consoleAPICalled":
		var p struct {
			Type string `json:"type"`
			Args []struct {
				Type        string `json:"type"`
				Value       any    `json:"value"`
				Description string `json:"description"`
			} `json:"args"`
			StackTrace *struct {
				CallFrames []struct {
					URL        string `json:"url"`
					LineNumber int    `json:"lineNumber"`
				} `json:"callFrames"`
			} `json:"stackTrace"`
		}
		if json.Unmarshal(m.Params, &p) != nil {
			return
		}
		var parts []string
		for _, a := range p.Args {
			switch v := a.Value.(type) {
			case string:
				parts = append(parts, v)
			case nil:
				if a.Description != "" {
					first, _, _ := strings.Cut(a.Description, "\n")
					parts = append(parts, first)
				} else {
					parts = append(parts, a.Type)
				}
			default:
				b, _ := json.Marshal(v)
				parts = append(parts, string(b))
			}
		}
		text := strings.ReplaceAll(strings.Join(parts, " "), l.base, "")
		if s := webgpuWords(text, l.page); s != "" { // page_webgpu.js's
			l.add(&l.errors, s)
			return
		}
		if s := shaderWords(text, l.page); s != "" && p.Type == "error" { // three.js's page and a half (page_shader.go)
			l.add(&l.errors, s)
			return
		}
		if p.StackTrace != nil && len(p.StackTrace.CallFrames) > 0 && p.StackTrace.CallFrames[0].URL != "" {
			f := p.StackTrace.CallFrames[0]
			text += fmt.Sprintf(" (%s, line %d)", l.short(f.URL), f.LineNumber+1)
		}
		switch p.Type {
		case "error", "assert":
			l.add(&l.errors, capRunes(text, 400))
		case "warning":
			l.add(&l.warnings, capRunes(text, 400))
		default:
			l.logs++
		}
	case "Log.entryAdded":
		var p struct {
			Entry struct {
				Source string `json:"source"`
				Level  string `json:"level"`
				Text   string `json:"text"`
				URL    string `json:"url"`
			} `json:"entry"`
		}
		if json.Unmarshal(m.Params, &p) != nil || p.Entry.Source == "network" || strings.Contains(p.Entry.Text, "'x-mailto:") { // a failed load: Network says it better; and noMail's doing
			return
		}
		text := p.Entry.Text
		if p.Entry.URL != "" && !strings.Contains(text, p.Entry.URL) {
			text += " (" + l.short(p.Entry.URL) + ")"
		}
		switch p.Entry.Level {
		case "error":
			l.add(&l.errors, capRunes(text, 400))
		case "warning":
			l.add(&l.warnings, capRunes(text, 400))
		}
	case "Network.requestWillBeSent":
		var p struct {
			RequestID string `json:"requestId"`
			Type      string `json:"type"`
			Request   struct {
				URL string `json:"url"`
			} `json:"request"`
		}
		if json.Unmarshal(m.Params, &p) == nil {
			l.requests[p.RequestID] = p.Request.URL
			if p.Type == "Script" && strings.HasPrefix(p.Request.URL, "http") {
				if l.waits == nil {
					l.waits = map[string]string{}
				}
				l.waits[p.RequestID] = p.Request.URL
			}
		}
	case "Network.loadingFinished":
		var p struct {
			RequestID string `json:"requestId"`
		}
		if json.Unmarshal(m.Params, &p) == nil {
			delete(l.waits, p.RequestID)
		}
	case "Network.responseReceived":
		var p struct {
			RequestID string `json:"requestId"`
			Response  struct {
				URL        string `json:"url"`
				Status     int    `json:"status"`
				StatusText string `json:"statusText"`
			} `json:"response"`
		}
		if json.Unmarshal(m.Params, &p) != nil || p.Response.Status < 400 || l.seenFail[p.RequestID] || isFavicon(p.Response.URL) {
			return
		}
		l.seenFail[p.RequestID] = true
		why := fmt.Sprintf("%d %s", p.Response.Status, p.Response.StatusText)
		if p.Response.Status == 404 && strings.HasPrefix(p.Response.URL, l.base) {
			why = l.notThere(p.Response.URL)
		}
		l.add(&l.failed, l.short(p.Response.URL)+": "+strings.TrimSpace(why))
	case "Network.loadingFailed":
		var p struct {
			RequestID     string `json:"requestId"`
			ErrorText     string `json:"errorText"`
			Canceled      bool   `json:"canceled"`
			BlockedReason string `json:"blockedReason"`
		}
		if json.Unmarshal(m.Params, &p) == nil {
			delete(l.waits, p.RequestID)
		}
		if p.RequestID == "" || p.Canceled || l.seenFail[p.RequestID] || l.calledOff[p.RequestID] {
			return
		}
		u := l.requests[p.RequestID]
		if u == "" || strings.HasPrefix(u, "data:") || isFavicon(u) {
			return
		}
		l.seenFail[p.RequestID] = true
		if l.held && !heldOK(u, l.base) { // kept off the internet (web_guard.go), not broken
			l.add(&l.kept, u)
			return
		}
		why := p.ErrorText
		switch {
		case l.missing(u):
			why = l.notThere(u)
		case p.BlockedReason != "":
			why += " (blocked: " + p.BlockedReason + ")"
		}
		l.add(&l.failed, l.short(u)+": "+why)
	}
}

// waitsFor is a script the page has asked the internet for and hasn't got yet, "" when there's none. A page whose library
// takes its time isn't broken: on a morning when this computer's Wi-Fi stood still for half a minute, two models were told
// that their pages "hadn't finished loading", and to mend that (Dec 26 2026).
func (l *pageLog) waitsFor() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	first := ""
	for _, u := range l.waits {
		if first == "" || u < first {
			first = u
		}
	}
	return first
}

// pageQuery takes a query off a page's path, as a link to the page would carry one
// ("index.html?nopost"): the page is opened with it, for its own scripts to read, and its file is
// the path before it. A file whose name holds a ? is taken whole. In the sets that don't scroll, a
// #id after the query goes, as such a path was refused before; set 7 and on took it off already
// (scrollArgs).
func (ts *toolSet) pageQuery(p string) (path, query string) {
	before, q, ok := strings.Cut(p, "?")
	if !ok {
		return p, ""
	}
	if full, _, err := ts.where(p); err == nil && isFileAt(full) {
		return p, ""
	}
	q, _, _ = strings.Cut(q, "#")
	return before, "?" + queryEscape(q)
}

// queryEscape is a query as a browser's address bar would send it: what a query may hold stays,
// and so does an escape already in it; anything else (a space, a quote, a letter outside ASCII) is
// escaped.
func queryEscape(q string) string {
	var b strings.Builder
	for i := 0; i < len(q); i++ {
		c := q[i]
		switch {
		case c == '%' && i+2 < len(q) && isHex(q[i+1]) && isHex(q[i+2]):
			b.WriteByte(c)
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', strings.IndexByte("-._~!$&'()*+,;=:@/?", c) >= 0:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func isHex(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }

// anotherLook is check_page once more, its Chrome having gone silent (page_stuck.go); the second time that's said.
func (ts *toolSet) anotherLook(ctx context.Context, a toolArgs, h *headless, shown string) (string, string, bool) {
	h.stop()
	switch {
	case ctx.Err() != nil:
		return "Stopped.", "Stopped checking " + shown, true
	case ctx.Value(lookedAgain{}) != nil:
		return "Nothing was checked: " + silentWords + ". Go on, and check it again later.", "Couldn't check " + shown, true
	}
	return ts.checkPage(context.WithValue(ctx, lookedAgain{}, true), a)
}

type lookedAgain struct{}

func (ts *toolSet) checkPage(ctx context.Context, a toolArgs) (string, string, bool) {
	if strings.TrimSpace(a.Path) == "" {
		return "Say which page: check_page needs its path in the chat's folder.", "Asked to check a page without saying which", true
	}
	// Set 7 scrolls (engine_tools_page_scroll.go): scroll_to, full_page and a #id on the path say
	// where to look. The older sets take the path as it is and look at the top, as they did.
	scrolls := ts.set >= toolSetScroll
	var sa scrollAsk
	pagePath := a.Path
	if scrolls {
		var bad string
		if sa, pagePath, bad = ts.scrollArgs(a); bad != "" {
			return bad, "Couldn't read what it asked check_page for", true
		}
		if strings.TrimSpace(pagePath) == "" {
			return "Say which page: check_page needs its path in the chat's folder, with the #id after it.", "Asked to check a page without saying which", true
		}
	}
	// Set 11 opens it at a phone's size, or another, and uses it (engine_tools_page_steps.go).
	scr, steps := deskScreen, []pageStep(nil)
	if ts.set >= toolSetSteps {
		var bad string
		if scr, bad = screenArg(a.Screen); bad != "" {
			return bad, "Couldn't read what it asked check_page for", true
		}
		if steps, bad = stepsArg(a.Steps); bad != "" {
			return bad, "Couldn't read what it asked check_page to do", true
		}
	}
	// A query on the path goes to the page's own scripts, as a link's would (the tools since Dec 21).
	served, err := (*servedPage)(nil), error(nil) // the address of a server run_command left running (command_left.go)
	if ts.set >= toolSetDesk {
		if served, err = ts.leftPage(pagePath); err != nil {
			return err.Error(), "Couldn't check " + shownPath(shortLine(pagePath, 100), false), true
		}
	}
	query, full, rel := "", "", ""
	if served != nil {
		defer served.done()
		rel = served.name
	} else {
		pagePath, query = ts.pageQuery(pagePath)
		if full, rel, err = ts.where(pagePath); err != nil {
			return err.Error(), "Couldn't check " + shownPath(rel, false), true
		}
	}
	page := rel + query // as it's opened
	shown := "`" + page + "`"
	var st os.FileInfo
	if served == nil {
		st, err = os.Stat(full)
	}
	switch {
	case served != nil:
	case err != nil:
		return fmt.Sprintf("`%s` can't be opened: %v", rel, err), "Couldn't check " + shown, true
	case st.IsDir():
		return fmt.Sprintf("%s is a folder: check_page opens one .html file (its index.html, say).", shownPath(rel, true)), "Couldn't check " + shownPath(rel, true), true
	case fileExt(rel) != ".html" && fileExt(rel) != ".htm":
		return fmt.Sprintf("`%s` isn't a page: check_page opens .html files.", rel), "Couldn't check " + shown + ": not a page", true
	case st.Size() > previewMax:
		return fmt.Sprintf("`%s` is %s, over the %s a page may be here.", rel, humanBytes(st.Size()), humanBytes(previewMax)), "Couldn't check " + shown, true
	}
	chrome := chromePath()
	if chrome == "" {
		return "Nothing was checked: check_page opens pages in a hidden Chrome, and there's no Chrome (or Chromium, or Edge) on this computer" + getChrome() + ".",
			"Couldn't check " + shown + ": no Chrome here", true
	}
	var html []byte
	if served == nil {
		if html, err = readFile(full); err != nil {
			return fmt.Sprintf("`%s` can't be read: %v", rel, err), "Couldn't check " + shown, true
		}
	}
	wait := pageWaitDefault
	if a.WaitSeconds > 0 {
		wait = time.Duration(float64(a.WaitSeconds) * float64(time.Second))
	}
	wait = min(wait, pageWaitMax)

	limit := pageCheckTime
	if len(steps) > 0 {
		limit += stepsTime + 15*time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	// The page, as the chat's preview serves it, from a server of this call's own.
	tok := ts.app.previews.add(string(html), ts.folder)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "Nothing was checked: " + err.Error(), "Couldn't check " + shown, true
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /preview/{token}/{path...}", func(w http.ResponseWriter, q *http.Request) { // a step that presses Send opens nobody's mail program
		held := &noMail{ResponseWriter: w}
		ts.app.servePlayed(held, q)
		held.done()
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()
	base := fmt.Sprintf("http://127.0.0.1:%d/preview/%s/", ln.Addr().(*net.TCPAddr).Port, tok)
	pageURL, only := base+escapePath(rel)+query, ln.Addr().(*net.TCPAddr).Port // the one port of this computer it may reach, when it's held
	if served != nil {
		base, pageURL, only = served.base, served.url, served.port
	}
	if sa.id != "" { // opened with it, as a link to it would: the page's own scripts see it too
		pageURL += "#" + (&url.URL{Fragment: sa.id}).EscapedFragment()
	}

	// After the chat read the web, the page reaches only its own folder and code libraries:
	// what a page told the model can't have it send anything elsewhere (web_guard.go).
	held := ts.holdsPages() || served != nil // a server's page isn't sandboxed as a chat's is: it reaches its own server and no other
	var extra []string
	if held {
		var unhold func()
		if extra, unhold, err = heldChrome(only); err != nil {
			return "Nothing was checked: Chimera couldn't keep the page off the internet (" + err.Error() + ").", "Couldn't check " + shown, true
		}
		defer unhold()
	}
	ts.say("Starting a hidden Chrome to check " + page + "…")
	h, err := startHeadless(cctx, chrome, pageW, pageH, extra...)
	if err != nil {
		if ctx.Err() != nil {
			return "Stopped.", "Stopped checking " + shown, true
		}
		return "Nothing was checked: Chrome couldn't start here (" + err.Error() + ").", "Couldn't check " + shown, true
	}
	defer h.stop()
	ws, err := h.pageSocket(cctx)
	if err != nil {
		return "Nothing was checked: " + err.Error() + ".", "Couldn't check " + shown, true
	}
	cc, err := cdpDial(cctx, ws)
	if err != nil {
		return "Nothing was checked: Chimera couldn't talk to Chrome (" + err.Error() + ").", "Couldn't check " + shown, true
	}
	defer cc.close()
	log := &pageLog{base: base, page: string(html), folder: ts.folder, loaded: make(chan struct{}), requests: map[string]string{}, seenFail: map[string]bool{}, held: held}
	if served != nil {
		log.folder = "" // what its server has isn't what's in the folder
	}
	go func() {
		for m := range cc.events {
			if !log.heed(cc, m) { // a dialog is answered, or it would hold the page, and the check with it
				log.take(m)
			}
		}
	}()
	for _, c := range []struct {
		method string
		params any
	}{
		{"Page.enable", nil}, {"Runtime.enable", nil}, {"Log.enable", nil}, {"Network.enable", nil},
		{"Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": pageInstrument + "\n" + pageStorageJS + "\n" + webgpuHookJS + map[bool]string{true: "\n" + threeHookJS + "\n" + loopsHookJS}[ts.set >= toolSetSite]}},
	} {
		if _, err := cc.call(cctx, c.method, c.params); err != nil {
			return "Nothing was checked: Chrome didn't do what was asked (" + err.Error() + ").", "Couldn't check " + shown, true
		}
	}
	watchScripts(cctx, cc)
	if err := scr.set(cctx, cc); err != nil {
		return "Nothing was checked: Chrome didn't do what was asked (" + err.Error() + ").", "Couldn't check " + shown, true
	}
	// No downloads: a page's would go in the person's Downloads folder.
	deny := map[string]any{"behavior": "deny", "eventsEnabled": true}
	if _, err := cc.call(cctx, "Browser.setDownloadBehavior", deny); err != nil {
		_, _ = cc.call(cctx, "Page.setDownloadBehavior", map[string]any{"behavior": "deny"})
	}
	if len(steps) > 0 {
		readyForSteps(cctx, cc)
	}
	ts.say("Opening " + page + " in the hidden Chrome…")
	t0 := time.Now()
	navRes, err := cc.call(cctx, "Page.navigate", map[string]any{"url": pageURL})
	if err != nil {
		if ctx.Err() != nil {
			return "Stopped.", "Stopped checking " + shown, true
		}
		return "Nothing was checked: Chrome couldn't open it (" + err.Error() + ").", "Couldn't check " + shown, true
	}
	var nav struct {
		ErrorText string `json:"errorText"`
		FrameID   string `json:"frameId"`
	}
	_ = json.Unmarshal(navRes, &nav)
	if nav.ErrorText != "" {
		return fmt.Sprintf("Chrome couldn't open `%s`: %s.", page, nav.ErrorText), "Couldn't check " + shown, true
	}
	loadedIn := ""
	stuckAt, stuck := "", false // a script of its own runs without end, and where
	select {
	case <-log.loaded:
		if d := time.Since(t0); d < time.Second {
			loadedIn = fmt.Sprintf("it loaded in %d ms", d.Milliseconds())
		} else {
			loadedIn = fmt.Sprintf("it loaded in %.1f s", d.Seconds())
		}
	case <-time.After(pageLoadWait):
		why := "something it loads hangs"
		if u := log.waitsFor(); u != "" {
			why = u + " hasn't come yet, so that's the internet, not the page"
		}
		if stuckAt, stuck = log.unstick(cctx, cc); stuck {
			why = "a script of its own never let it"
		}
		loadedIn = fmt.Sprintf("it still hadn't finished loading after %s (%s)", durWords(pageLoadWait), why)
	case <-cctx.Done():
		if ctx.Err() != nil {
			return "Stopped.", "Stopped checking " + shown, true
		}
		loadedIn = "it didn't finish loading in time"
	}
	ts.say(fmt.Sprintf("Letting %s run for %s…", page, durWords(wait)))
	select {
	case <-time.After(wait):
	case <-cctx.Done():
		if ctx.Err() != nil {
			return "Stopped.", "Stopped checking " + shown, true
		}
	}
	if !stuck {
		stuckAt, stuck = log.unstick(cctx, cc)
	}
	if log.silent.Load() {
		return ts.anotherLook(ctx, a, h, shown)
	}
	var told []string
	done, now := 0, rel // the page it's on: the steps may have taken it to another of the folder's
	if len(steps) > 0 && !stuck {
		told, done = ts.doSteps(cctx, cc, log, scr, steps, page, rel, nav.FrameID)
		if ctx.Err() != nil {
			return "Stopped.", "Stopped checking " + shown, true
		}
		if log.silent.Load() {
			return ts.anotherLook(ctx, a, h, shown)
		}
		log.mu.Lock()
		now = strings.Trim(log.at, "`")
		log.mu.Unlock()
	}
	var facts pageFacts
	if res, err := cc.call(cctx, "Runtime.evaluate", map[string]any{"expression": pageState, "returnByValue": true, "timeout": 5000}); err == nil {
		var r struct {
			Result struct {
				Value string `json:"value"`
			} `json:"result"`
		}
		if json.Unmarshal(res, &r) == nil {
			_ = json.Unmarshal([]byte(r.Result.Value), &facts)
		}
	}
	three, unseen := "", 0 // its 3D scene, and what's wrong in it (page_three.go)
	inThree, has := lookIntoThree(cctx, cc)
	if len(steps) > 0 { // they may have taken a player up to a wall
		inThree.Wedged = wedged{}
	} else if has {
		inThree.Missed = whatItSees(cctx, cc).words(ts.asked)
	}
	if has {
		three, unseen = inThree.words()
	}
	// Set 7: how tall it is, scrolled where it was asked to be, and full_page's windows put together.
	var pl *pagePlace
	var shot []byte
	var whole image.Image // full_page's, of more than one window
	if scrolls {
		pl = ts.placePage(cctx, cc, sa, now, scr)
		if pl.wantsWhole(sa) {
			if img := ts.wholePage(cctx, cc, pl, now); img != nil {
				var buf bytes.Buffer
				if png.Encode(&buf, img) == nil {
					shot = buf.Bytes()
					if pl.windows > 1 {
						whole = img
					}
				}
			}
		}
	}
	if shot == nil {
		if res, err := cc.call(cctx, "Page.captureScreenshot", map[string]any{"format": "png"}); err == nil {
			var r struct {
				Data string `json:"data"`
			}
			if json.Unmarshal(res, &r) == nil {
				shot, _ = base64.StdEncoding.DecodeString(r.Data)
			}
		}
	}
	if pl != nil && pl.ok && pl.from > 0 { // of the top, the text on it (below) says as much
		pl.text = viewText(cctx, cc, pl)
	}
	shotPath := ""
	if len(shot) > 0 {
		shotPath = ts.keepShot(rel, shot)
	}
	narrow := "" // a phone's own trouble with it
	if scr.Touch && min(scr.W, scr.H) < 500 {
		narrow = phoneTrouble(cctx, cc, scr)
	}

	// What it said, gathered so far (events still coming in are left out).
	facts.Broken = log.heldBack(facts.Broken)
	log.mu.Lock()
	kept, dialogs := log.keptHosts(), append([]string(nil), log.dialogs...)
	exceptions, errs, warns, failed, logs := append([]string(nil), log.exceptions...), append([]string(nil), log.errors...),
		append([]string(nil), log.warnings...), append([]string(nil), log.failed...), log.logs
	for i := range failed {
		if served != nil {
			failed[i] = strings.Replace(failed[i], "not in the chat's folder (404)", "its server has nothing there (404)", 1)
		}
	}
	log.mu.Unlock()
	failed = whereLibrariesAre(cctx, failed)
	if ts.set >= toolSetSite && !stuck {
		if why := watchedFrames(cctx, cc).multiplies(log.short); why != "" { // page_loops.go
			exceptions = append([]string{why}, exceptions...)
		}
		if why := clocksOf(string(html), ts.folder, rel); why != "" { // page_clock.go
			exceptions = append(exceptions, why)
		}
	}

	dark, why, atFault := "", "", false // hardly anything is to be seen in it, and why (page_dark.go); after its words, which aren't to have any of ours
	if ts.set >= toolSetSite && !stuck && len(shot) > 0 {
		if img := decoded(shot); img != nil {
			if dark = nothingSeen(img); dark != "" {
				why, atFault = whyDark(cctx, cc, dark, img)
			}
		}
	}
	if radius := slices.IndexFunc(errs, radiusNaN); ts.set >= toolSetSite && !stuck && (inThree.wrongNumbers() || radius >= 0) { // which line that began with (page_nan.go); the last thing done with the page, since it opens it again
		if whence := whenceNaN(cctx, cc, pageURL); whence != "" && inThree.wrongNumbers() {
			inThree.Whence = whence
			three, unseen = inThree.words()
		} else if whence != "" {
			errs[radius] += ". " + whence
		}
	}

	var b strings.Builder
	ran := durWords(wait)
	if ts.set >= toolSetSteps && wait%time.Second != 0 { // the older sets' words stay as they were
		ran = fmt.Sprintf("%.1f seconds", wait.Seconds())
	}
	fmt.Fprintf(&b, "Opened `%s` in a hidden Chrome on this computer (%s), as the chat shows pages: %s, then it ran for %s.\n", page, scr.words(), loadedIn, ran)
	if stuck {
		b.WriteString("The page stopped answering: a script on it runs without end, so nobody can use it")
		if stuckAt != "" {
			b.WriteString(". Chimera stopped that script in " + stuckAt)
		}
		b.WriteString(". Put that right first: the rest of this is the page as it was then, with its scripts off")
		if len(steps) > 0 {
			b.WriteString(", and none of the steps was done")
		}
		b.WriteString(".\n")
	} else if len(steps) > 0 {
		b.WriteString(stepsTold(told, done, len(steps)))
		if now != rel {
			fmt.Fprintf(&b, "It's on `%s` now, and that's the page the rest of this is about.\n", now)
		}
	} else if len(dialogs) > 0 {
		fmt.Fprintf(&b, "It opened %s, answered OK: %s.\n", countOf(len(dialogs), "dialog", "dialogs"), quoteList(dialogs))
	}
	if facts.Title != "" {
		fmt.Fprintf(&b, "Title: %q\n", facts.Title)
	}
	// What it drew.
	var drew []string
	if facts.TextLen > 0 {
		s := countOf(facts.TextLen, "character", "characters") + " of text"
		if facts.Sample != "" {
			s += fmt.Sprintf(" (%q)", capRunes(facts.Sample, 160))
		}
		drew = append(drew, s)
	}
	if facts.CanvasCount > 0 {
		var cs []string
		for _, c := range facts.Canvases {
			k := c.Ctx
			if k == "" {
				k = "nothing drawn on it yet"
			}
			s := fmt.Sprintf("%d × %d, %s", c.W, c.H, k)
			if !c.Shown {
				s += ", not showing"
			}
			cs = append(cs, s)
		}
		drew = append(drew, fmt.Sprintf("%s (%s)", countOf(facts.CanvasCount, "canvas", "canvases"), strings.Join(cs, "; ")))
	}
	if facts.Images > 0 {
		drew = append(drew, countOf(facts.Images, "picture", "pictures"))
	}
	if len(drew) > 0 {
		fmt.Fprintf(&b, "On it: %s; %s in all.\n", strings.Join(drew, ", "), countOf(facts.Elements, "element", "elements"))
	} else if facts.Elements > 0 {
		fmt.Fprintf(&b, "On it: no text, canvas or pictures (%s in all).\n", countOf(facts.Elements, "element", "elements"))
	}
	b.WriteString(three)
	if len(facts.Broken) > 0 {
		fmt.Fprintf(&b, "Pictures that didn't show: %s.\n", "`"+strings.Join(facts.Broken, "`, `")+"`")
	}
	if pl != nil {
		b.WriteString(pl.words(sa, shotPath != ""))
	}
	b.WriteString(narrow)
	blank := ""
	if len(shot) > 0 {
		drawn := 0
		for _, c := range facts.Canvases {
			if c.Shown && c.Ctx != "" {
				drawn++
			}
		}
		blank = blankWords(shot, facts.TextLen > 0 || facts.Images > len(facts.Broken) || drawn > 0)
		if why != "" || blank == "" && (dark == "black" || dark == "dark") && drawn > 0 {
			b.WriteString(darkWords(dark, why) + "\n")
		} else if blank != "" {
			b.WriteString("The screenshot " + blank + ".\n")
		}
	}
	list := func(title string, items []string) {
		if len(items) == 0 {
			return
		}
		fmt.Fprintf(&b, "%s (%d):\n", title, len(items))
		for i, s := range items {
			if i == pageListMax {
				fmt.Fprintf(&b, "- …and %d more\n", len(items)-pageListMax)
				break
			}
			b.WriteString("- " + s + "\n")
		}
	}
	list("Script errors", exceptions)
	list("Console errors", errs)
	list("Didn't load", failed)
	list("Warnings", warns)
	if len(kept) > 0 {
		why := heldWhy(kept, ts.webRead(), ts.pastBefore || ts.pastSeen)
		if served != nil && !ts.webRead() {
			why = "a server's page is checked with its own server and code libraries (jsDelivr, unpkg, cdnjs and the like) only, not " + strings.Join(kept, ", ")
		}
		b.WriteString("Kept from loading: " + why + ". That's Chimera's doing, not the page's; it works as before in the person's own window once they show it.\n")
	}
	if len(exceptions)+len(errs)+len(failed) == 0 && !stuck {
		b.WriteString("No script errors, console errors or failed loads.\n")
	}
	if logs > 0 {
		fmt.Fprintf(&b, "It logged %s to the console besides.\n", countOf(logs, "other line", "other lines"))
	}
	// What it looks like: shown to an engine that sees, else when a vision model has room.
	if len(shot) > 0 && shotPath != "" {
		var c *shotCopy // full_page's copy, as big as fits in one picture
		if whole != nil {
			budget := pageFullTokens
			if ts.limit > 0 {
				budget = min(budget, ts.limit)
			}
			c = wholeCopy(whole, pl, budget)
		}
		if ts.showsPictures() {
			if pl != nil {
				b.WriteString(ts.showShotAs(ctx, "`"+page+"`"+sa.at()+scr.at()+stepsAt(steps), shotPath, c, scr) + "\n")
			} else {
				b.WriteString(ts.showShot(ctx, page, shotPath) + "\n")
			}
		} else {
			q := strings.TrimSpace(a.Question)
			if q == "" {
				q = "What does this page show? Does anything look broken, missing, unstyled, cut off or blank?"
			}
			ts.say("Looking at a screenshot of " + page + "…")
			var ans, who, why string
			if pl != nil {
				ans, who, why = ts.askAboutShotAs(ctx, shotPath, c, pl.lookWords(c)+stepsShort(steps, done), q)
			} else {
				ans, who, why = ts.askAboutShot(ctx, shotPath, q)
			}
			switch {
			case ans != "":
				fmt.Fprintf(&b, "%s, a vision model on this computer, looked at a screenshot of it and answered:\n%s\n", who, ans)
			case why != "":
				b.WriteString("Nothing looked at the screenshot: " + why + ".\n")
			}
		}
		fmt.Fprintf(&b, "The screenshot is kept outside the chat's folder, at `%s`.", shotPath)
	} else if ts.showsPictures() {
		// The seeing definition and note promise a screenshot with the result: why none is shown.
		switch {
		case len(shot) > 0: // taken, but it couldn't be kept (keepShot)
			b.WriteString("The screenshot couldn't be shown to you: Chimera couldn't keep it.\n")
		case cctx.Err() != nil:
			b.WriteString("No screenshot could be taken of it: Chrome didn't give one before check_page's time ran out (a script that never stops keeps it from drawing the page), so none is shown to you.\n")
		default:
			b.WriteString("No screenshot could be taken of it: Chrome didn't give one, so none is shown to you.\n")
		}
	}
	problems := len(exceptions) + len(errs) + len(failed)
	short := "no errors"
	switch {
	case problems > 0:
		var bits []string
		if n := len(exceptions); n > 0 {
			bits = append(bits, countOf(n, "script error", "script errors"))
		}
		if n := len(errs); n > 0 {
			bits = append(bits, countOf(n, "console error", "console errors"))
		}
		if n := len(failed); n > 0 {
			bits = append(bits, countOf(n, "load failed", "loads failed"))
		}
		short = strings.Join(bits, ", ")
	case atFault:
		short = "no errors, but its picture is " + map[bool]string{true: "washed out", false: "nearly all " + dark}[dark == "pale"]
	case why == "" && strings.HasPrefix(blank, "looks blank"):
		short = "no errors, but it looks blank"
	}
	if unseen > 0 {
		short += map[bool]string{true: ", but ", false: ", and "}[short == "no errors"] + countOf(unseen, "thing", "things") + " wrong in its 3D scene"
	}
	if stuck {
		problems++
		short = "a script on it runs without end"
	} else if done < len(steps) {
		short += map[bool]string{true: ", and", false: ", but"}[problems > 0] + fmt.Sprintf(" step %d of %d couldn't be done", done+1, len(steps))
	}
	if pl != nil {
		shown += sa.at() + scr.at() + stepsAt(steps)
	}
	read := ts.readCode(rel, problems, a.ReadCode)
	if strings.Contains(read, "\n- ") {
		short += "; another computer reads its code through"
	}
	return capResult(strings.TrimRight(b.String(), "\n") + read), "Checked " + shown + ": " + short, false
}

func fileExt(p string) string { return strings.ToLower(path.Ext(p)) }

// isFavicon: the browser asking for the site's icon itself, not the page asking.
func isFavicon(u string) bool {
	x, err := url.Parse(u)
	return err == nil && x.Path == "/favicon.ico"
}

// escapePath is a folder path as an address's path: each part escaped.
func escapePath(rel string) string {
	parts := strings.Split(rel, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

// keepShot keeps a screenshot in the data folder's page-checks/ (the newest ones
// only) and says where ("" when it couldn't).
func (ts *toolSet) keepShot(rel string, png []byte) string {
	base := os.TempDir()
	if ts.app != nil && ts.app.dataDir != "" {
		base = ts.app.dataDir
	}
	dir := filepath.Join(base, "page-checks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	name := strings.ReplaceAll(strings.TrimSuffix(rel, path.Ext(rel)), "/", "__")
	if strings.Contains(rel, "://") { // a server's page
		name = safeAttachName(strings.ReplaceAll(strings.Trim(rel[strings.Index(rel, "://")+3:], "/"), "/", "__"))
	}
	name = time.Now().Format("20060102-150405.000") + "-" + name + ".png"
	p := filepath.Join(dir, name)
	if err := writeSaved(p, png, 0o644); err != nil {
		return ""
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > pageShotsKeep {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		sort.Strings(names) // by time
		for _, n := range names[:len(names)-pageShotsKeep] {
			os.Remove(filepath.Join(dir, n))
		}
	}
	return p
}

// blankWords says whether a screenshot looks blank: "" when it doesn't. All of it one
// colour is blank whatever the page holds (its text, say, is the colour of its
// background); almost all of it is nearly blank only when the page has no text,
// pictures or drawn canvas, since a little text on a big page is mostly background.
func blankWords(png []byte, hasContent bool) string {
	img, _, err := image.Decode(bytes.NewReader(png))
	if err != nil {
		return ""
	}
	r := img.Bounds()
	counts := map[[3]uint8]int{}
	total := 0
	for y := r.Min.Y; y < r.Max.Y; y += 2 {
		for x := r.Min.X; x < r.Max.X; x += 2 {
			cr, cg, cb, _ := img.At(x, y).RGBA()
			counts[[3]uint8{uint8(cr >> 11), uint8(cg >> 11), uint8(cb >> 11)}]++ // 5 bits a channel
			total++
		}
	}
	if total == 0 {
		return ""
	}
	var top [3]uint8
	best := 0
	for c, n := range counts {
		if n > best {
			top, best = c, n
		}
	}
	share := float64(best) / float64(total)
	hex := fmt.Sprintf("#%02x%02x%02x", top[0]<<3|top[0]>>2, top[1]<<3|top[1]>>2, top[2]<<3|top[2]>>2)
	switch {
	case len(counts) == 1:
		return "looks blank: all of it is one colour (" + hex + ")"
	case share >= 0.99 && !hasContent:
		return fmt.Sprintf("looks nearly blank: %.1f%% of it is one colour (%s), and the page has no text, pictures or drawing on a canvas", share*100, hex)
	}
	return ""
}

// showShot is check_page's screenshot for a chat whose engine sees (Dec 1): it goes to the
// model itself, before the result, as a copy kept with the chat (page-checks/ keeps only the
// newest screenshots, and a later turn sends this one again). It says what was shown, or why
// nothing was; a screenshot this reply showed already isn't sent again.
func (ts *toolSet) showShot(ctx context.Context, rel, file string) string {
	return ts.showShotAs(ctx, "`"+rel+"`", file, nil, deskScreen)
}

// showShotAs is showShot for a screenshot of what (its path, and in set 7 where it was looked at),
// with a copy made already (full_page's: c) or made here from the file (nil), of a window scr.
func (ts *toolSet) showShotAs(ctx context.Context, what, file string, c *shotCopy, scr pageScreen) string {
	if !ts.sees {
		return "The screenshot can't be shown to you in this reply: " + strings.TrimSuffix(ts.blind, ".") + "."
	}
	var data []byte
	var w, h int
	if c != nil {
		data, w, h = c.data, c.w, c.h
	} else {
		st, err := os.Stat(file)
		if err != nil {
			return "The screenshot couldn't be shown to you (" + err.Error() + ")."
		}
		x := readFacts(file, filepath.Base(file), st.Size(), func(string) bool { return false })
		if data, w, h, _, err = engineCopy(ctx, file, x); err != nil {
			return "The screenshot couldn't be shown to you (" + strings.TrimSuffix(err.Error(), ".") + ")."
		}
	}
	p, err := ts.pictures.keep(data, w, h, "", ts.limit)
	if err != nil {
		return "The screenshot couldn't be shown to you: Chimera couldn't keep its copy with the chat (" + err.Error() + ")."
	}
	if ts.shown == nil {
		ts.shown = map[string]string{}
	}
	if was, ok := ts.shown[p.Sum]; ok {
		return "The screenshot looks just like " + was + ", which was shown to you earlier in this reply, above."
	}
	ts.shown[p.Sum] = "the screenshot of " + what
	ts.lastPic = &p
	if c != nil {
		return fmt.Sprintf("Above is a screenshot of it, shown to you at %d × %d pixels%s.", w, h, c.says)
	}
	return fmt.Sprintf("Above is a screenshot of it, shown to you at %d × %d pixels (the page ran at %d × %d).", w, h, scr.W, scr.H)
}

// askAboutShot has the vision model answer a question about a screenshot, on the
// look_at rule: only if Ollama has it loaded now (visionLoaded) or there's room
// beside the engine. It gives the answer and the model, or why nothing looked.
func (ts *toolSet) askAboutShot(ctx context.Context, file, q string) (answer, model, why string) {
	return ts.askAboutShotAs(ctx, file, nil, fmt.Sprintf("This is a screenshot of a web page, %d × %d, a few seconds after it loaded.", pageW, pageH), q)
}

// askAboutShotAs is askAboutShot with what the model is told the screenshot is of, and a copy
// made already (full_page's: c) or made here from the file (nil).
func (ts *toolSet) askAboutShotAs(ctx context.Context, file string, c *shotCopy, what, q string) (answer, model, why string) {
	if ts.app == nil {
		return "", "", "there's no vision model here"
	}
	m, ok := ts.looks()
	if !ok {
		return "", "", "there's no vision model on this computer (Chimera looks with a qwen3.8, or a Qwen 4 that sees, from Ollama)"
	}
	client := ts.app.ollama.Client()
	loaded := visionLoaded(ctx, client, m.Name, ts.looker)
	if !loaded {
		if ok, w := ts.roomToLook(m.SizeBytes); !ok {
			// As look_at says (noRoomToLook): unlikely to change in this reply, so a check of the
			// page again only for a look would be wasted; one after a change still finds its errors.
			ts.noLook = noLookWhy
			return "", "", fmt.Sprintf("the vision model, %s, has no room in memory beside you, %s (%s). "+
				"That's unlikely to change before this reply ends, so don't check the page again only for a look: go by the errors and text above",
				m.Name, ts.engine, w)
		}
	}
	var data []byte
	if c != nil {
		data = c.data
	} else {
		st, err := os.Stat(file)
		if err != nil {
			return "", "", err.Error()
		}
		x := readFacts(file, filepath.Base(file), st.Size(), func(string) bool { return false })
		if data, _, _, err = visionCopy(ctx, file, x); err != nil {
			return "", "", "the screenshot couldn't be read (" + err.Error() + ")"
		}
	}
	prompt := what + " " + q + "\nAnswer in plain words, in at most 150 words."
	lctx, cancel := context.WithTimeout(ctx, lookTime)
	defer cancel()
	ans, err := ts.askEyes(lctx, client, m.Name, prompt, data, 600)
	if !loaded && ts.looker == "" {
		ts.looker = m.Name // loaded now: let go of after the reply
	}
	if err != nil {
		if ctx.Err() != nil {
			return "", "", "stopped"
		}
		return "", "", fmt.Sprintf("%s couldn't answer (%v)", m.Name, err)
	}
	ts.noLook = "" // it's loaded now: looks work again in this reply
	if ans = strings.TrimSpace(ans); ans == "" {
		return "", "", m.Name + " said nothing about it"
	}
	return ans, m.Name, ""
}
