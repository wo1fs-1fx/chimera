package main

// The program's own round through a page that one computer built (hydra_tried.go). A hidden Chrome opens it in a wide window
// and another in a narrow one, side by side, and each uses every sort of control once, with the real mouse and keys, the way
// somebody would who has just got it: buttons, links in the page, fields, lists, sliders, drawings. After every one of them
// it's looked at what broke (hydra_tried_sure.go), and written down what the page holds, so that the page can be held against
// itself once it has been changed (hydra_tried_same.go).
//
// Things are done one after the other on one page, a walk, since much is only there once something else was pressed. A walk
// ends where the page breaks, or after a dozen steps, and the next begins on a page that's opened anew. The whole of it is
// the port of `sweep` from the night to Dec 29 2026, when a program that pressed everything once found in a minute that one
// couldn't buy in a stock exchange, which its model had looked at and called done.

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed hydra_tried.js
var triedJS string

const (
	triedWide, triedNarrow = 1200, 390  // how wide the two windows are,
	triedHigh              = 800        // and how high
	triedWalkMost          = 14         // steps on one page before it's opened anew
	triedSortMost          = 7          // buttons of one sort that are pressed: ten chips are one sort
	triedThingMost         = 2          // and cards, rows and the like
	triedPointsMost        = 5          // places on a drawing that are clicked,
	triedDrawings          = 6          // and drawings
	triedDrawing           = "drawing " // begins the sort of a step on one: it isn't a button or a field
)

// Using it takes triedTime at most at both sizes, and making sure of what broke triedSureTime more; doing all of it again
// after a change triedAgainTime. (vars for tests)
var triedTime, triedSureTime, triedAgainTime = 26 * time.Second, 14 * time.Second, 40 * time.Second

const triedBareWait = 5 * time.Second // for the first thing to use, on a page that opens without any

// triedPage is a page to try out: the one in a reply, with the chat's folder behind it, or a file in that folder.
type triedPage struct {
	html   string // its words
	rel    string // its path in the folder ("": it's in the reply)
	folder string
	held   bool // the chat has read the web: of the code libraries only some come (startTried)
}

// triedPageAt is a page of a folder as it is now.
func triedPageAt(folder, rel string, held bool) (triedPage, error) {
	b, err := readInside(folder, rel)
	return triedPage{html: string(b), rel: rel, folder: folder, held: held}, err
}

// triedStep is one thing done to it.
type triedStep struct {
	Do    string  // press, fill, enter, pick, slide, tick, keys, over, point or drag
	Css   string  // what it was done to,
	Words string  // what that's called,
	Sort  string  // and its sort (hydra_tried.js, like)
	Put   string  // what was typed, picked or set
	Set   bool    // it goes in at once: a date isn't typed
	Long  bool    // the keys are held, as in a game
	May   bool    // it's passed over when it can't be done
	X, Y  float64 // where on a drawing, in parts of its width and height
}

// triedMarks is what a page holds at one moment.
type triedMarks struct {
	Parts  map[string][4]int `json:"parts"`  // by id: how many there are, how many of them show, and the elements and characters in them
	Lists  map[string]int    `json:"lists"`  // choices
	Uses   map[string]int    `json:"uses"`   // what can be used, by its sort
	Drawn  map[string]int    `json:"drawn"`  // drawings: 1 something is on it, 0 nothing, -1 nobody can tell
	Words  int               `json:"words"`  // characters a person sees
	Stands map[string][2]int `json:"stands"` // how far down its lists are, and how far they go
	Moved  map[string]int    `json:"moved"`  // how far they went by themselves since the last thing that was done
	Did    bool              `json:"did"`    // it answered that at all
	Idle   bool              `json:"idle"`   // and nothing came of it that nobody sees either: no sound, no copy, no question
	Names  map[string]string `json:"names"`  // what a person would call its parts and lists (as it opens)
	// As it opens: how many pictures show, and the words that are there and don't show, by what hides them.
	Pictures int                    `json:"pictures"`
	Hidden   map[string]triedHidden `json:"hidden"`
}

type triedHidden struct {
	N    int    // characters
	Says string // how they begin
}

type triedOdd struct { // words that may be code
	Text, Bit, Css, ID, Where string
}

type triedOver struct { // what sticks out of the window
	Over      int
	Shut      bool // it's cut off: nobody can go there sideways
	Css, Text string
	Drawing   bool // a drawing of a fixed size does as well
	Paper     bool // its sheets have that width
	Tight     string
	In, Needs int
	Marks     []string
}

type triedAfter struct {
	Marks    triedMarks `json:"marks"`
	Wrong    []triedOdd `json:"wrong"`
	Wide     *triedOver `json:"wide"`
	Lacks    bool       `json:"lacks"`    // something it needs from the internet didn't come
	Sends    bool       `json:"sends"`    // it was kept from sending something, or from another computer at home
	Restless bool       `json:"restless"` // it changes by itself
}

// triedWalk is what was done to a page that had just been opened, one thing after the other, and what it held after each.
type triedWalk struct {
	Narrow bool
	Load   triedMarks // as it opened
	Steps  []triedStep
	Marks  []triedMarks
	Broke  bool // it ended there: the last step broke it
	// What was found on it, by its key, and after how many steps.
	Found   []string
	FoundAt []int
	// Done again on the page after a change: which walk it was before, and the step that couldn't be done any more, and why.
	of   *triedWalk
	next triedStep
	Cant string
	// The short ways to what's being used now, on a page that has just been opened: what broke there is brought about again by
	// them first.
	ways [][]triedStep
}

// triedRound is a page tried out.
type triedRound struct {
	Walks    []*triedWalk
	Faults   []*triedFault
	Used     map[string]bool // what was used, both sizes together
	Restless bool
	Why      string // why it couldn't be tried out ("": it was)
	Secs     float64

	mu   sync.Mutex
	page triedPage
	src  map[string]string // the words of the page, and of the files it loads
	odd  bool              // it's about code, so code among its words says nothing
}

// ---------- the browser ----------

// triedRig is a hidden Chrome that has the page open at one size.
type triedRig struct {
	rig    *pageRig
	hands  *pageHands
	log    *pageLog
	page   triedPage
	width  int
	slow   bool                 // the page gets more time after each thing: a second look (hydra_tried_same.go)
	halted bool                 // its scripts were stopped, and are off
	quiet  bool                 // its Chrome has gone silent (page_stuck.go)
	bare   bool                 // there's nothing to use on the page as it opens, however long one waits
	stops  chan json.RawMessage // where the next page stops as it opens (hydra_tried_there.go)
}

// triedLibraries are more places that pages load code from. A chat that has read the web keeps to webLibraries (web_guard.go).
var triedLibraries = []string{"cdn.plot.ly", "d3js.org", "cdn.babylonjs.com", "threejs.org", "aframe.io", "code.highcharts.com", "www.gstatic.com",
	"stackpath.bootstrapcdn.com", "maxcdn.bootstrapcdn.com", "use.fontawesome.com", "cdn.datatables.net", "pixijs.download", "code.createjs.com", "esm.run"}

// startTried starts it. No page that's tried out reaches the internet, another computer or a program on this one, whatever
// asks for that: a program presses its buttons, and "Send" would really send, "Lamp off" really switch. hydra_tried.js and
// staysHome keep it from most of that, so that the page and its script hear of it. But a worker, a socket or an address with
// the message in it goes past them, and so the browser itself has no way out (heldChrome). Only known code libraries come.
func startTried(ctx context.Context, p triedPage, width int) (*triedRig, string) {
	more := triedLibraries
	if p.held {
		more = nil
	}
	p.held = true
	rig, why := startRigWith(ctx, true, more, playSwitches...)
	if rig == nil && ctx.Err() == nil { // on a computer that's busy, the first one may not come up in time
		rig, why = startRigWith(ctx, true, more, playSwitches...)
	}
	if rig == nil {
		return nil, why
	}
	rig.play.Store(true) // it stays where it is, and its dialogs are answered (page_play.go)
	rig.focus(ctx)
	rig.tried.Store(true) // and nothing of it goes out to anybody (staysHome, noMail)
	rig.before(ctx, playStandIns+"\n"+loopsHookJS+"\n"+triedJS)
	x := &triedRig{rig: rig, page: p, width: width, hands: &pageHands{cc: rig.cc, scr: pageScreen{W: width, H: triedHigh}}}
	x.hands.x, x.hands.y = float64(width)/2, 2
	pattern := map[string]any{"urlPattern": "*", "requestStage": "Request"}
	for _, c := range []struct {
		method string
		params map[string]any
	}{
		{"Fetch.enable", map[string]any{"patterns": []any{pattern}}},
		{"Page.setInterceptFileChooserDialog", map[string]any{"enabled": true}},
		{"Emulation.setDeviceMetricsOverride", map[string]any{"width": width, "height": triedHigh, "deviceScaleFactor": 1, "mobile": false}},
	} {
		if _, err := rig.cc.call(ctx, c.method, c.params); err != nil && c.method != "Page.setInterceptFileChooserDialog" {
			rig.stop()
			return nil, "Chrome didn't do what was asked (" + err.Error() + ")"
		}
	}
	return x, ""
}

var homeRe = regexp.MustCompile(`^(?:[^.]+|(?:127|10|192\.168|169\.254|172\.(?:1[6-9]|2\d|3[01])|100\.(?:6[4-9]|[7-9]\d|1[01]\d|12[0-7]))\..*|.*\.(?:local|localhost|lan|home|internal|ts\.net))$`)

// staysHome says of a request of a page that's tried out, whatever asks for it (a picture, a frame, a form), that it isn't
// let out: anything asked of another computer at home or of a program on this one, and whatever would send something to
// somebody. hydra_tried.js has the same for scripts, which hear of it. own is the page's own address.
func staysHome(own, u, method string) bool {
	x, err := url.Parse(u)
	b, berr := url.Parse(own)
	if err != nil || berr != nil || x.Host == "" || x.Host == b.Host {
		return false
	}
	return home(u) || method != "GET" && method != "HEAD" && method != "OPTIONS"
}

// home is whether an address is another computer's in the same house, or a program's on this one.
func home(u string) bool {
	x, err := url.Parse(u)
	return err == nil && homeRe.MatchString(x.Hostname())
}

// noMail serves a page that's tried out, and its scripts, with the addresses in them that begin with "mailto:" as x-mailto:,
// which no program takes. Chrome hands the real ones to the person's own mail program without asking, a hidden one too, so a
// contact form would leave a draft there each time its Send is pressed; and a script that goes to an address can't be stopped
// on the page itself.
type noMail struct {
	http.ResponseWriter
	words, begun bool
	held         []byte
}

var mailtoRe = regexp.MustCompile("(?i)([\"'`=]\\s*)(mail(?:[\"'`]\\s*\\+\\s*[\"'`])?to:)")

func (w *noMail) WriteHeader(status int) {
	if w.begun {
		return
	}
	kind := w.Header().Get("Content-Type")
	w.begun, w.words = true, strings.HasPrefix(kind, "text/") || strings.Contains(kind, "script") || strings.Contains(kind, "json")
	if w.words {
		w.Header().Del("Content-Length")
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *noMail) Write(b []byte) (int, error) {
	if w.WriteHeader(http.StatusOK); !w.words {
		return w.ResponseWriter.Write(b)
	}
	w.held = append(w.held, b...)
	return len(b), nil
}

func (w *noMail) done() {
	_, _ = w.ResponseWriter.Write(mailtoRe.ReplaceAll(w.held, []byte("${1}x-$2")))
}

func (x *triedRig) stop() {
	if x != nil {
		x.rig.cur.Store(nil)
		x.rig.stop()
	}
}

// asked is how often the page has asked for something: another page, a picture, a file of the person's.
func (l *pageLog) asked() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.asks + len(l.went)
}

var errTriedLate = errors.New("it hadn't finished loading in time")

// open opens the page anew, under an address of its own each time: what the one before still says isn't taken for its.
func (x *triedRig) open(ctx context.Context) (a triedAfter, err error) {
	if x.halted {
		_, _ = x.rig.cc.call(ctx, "Emulation.setScriptExecutionDisabled", map[string]any{"value": false})
		x.halted = false
	}
	tok := ""
	if x.page.rel != "" {
		tok = x.rig.pa.previews.addFile(x.page.rel, x.page.folder)
	} else {
		tok = x.rig.pa.previews.add(x.page.html, x.page.folder)
	}
	at := "/preview/" + tok + "/"
	scripts, starts := map[string]string{}, map[string]int{} // the page there now may be the one that doesn't answer
	if x.log != nil {
		x.log.mu.Lock()
		maps.Copy(scripts, x.log.scripts)
		maps.Copy(starts, x.log.starts)
		x.log.mu.Unlock()
	}
	x.log = &pageLog{base: fmt.Sprintf("http://127.0.0.1:%d%s", x.rig.port, at), page: x.page.html, own: escapePath(x.page.rel), folder: x.page.folder, loaded: make(chan struct{}),
		requests: map[string]string{}, seenFail: map[string]bool{}, held: x.page.held, scripts: scripts, starts: starts, pause: x.stops}
	x.hands.log = x.log
	x.rig.cur.Store(x.log)
	if _, err := x.hands.call(ctx, "Page.navigate", map[string]any{"url": x.log.base + escapePath(x.page.rel)}, pageLoadWait); err != nil {
		return a, err
	}
	late := time.NewTimer(min(pageLoadWait, 12*time.Second))
	defer late.Stop()
	select {
	case <-x.log.loaded:
	case <-late.C:
		if x.log.waitsFor() != "" {
			return a, errTriedLate // the internet is slow, not the page
		}
	case <-ctx.Done():
		return a, ctx.Err()
	}
	for until := time.Now().Add(10 * time.Second); ; {
		var there bool
		if err := x.hands.eval(ctx, `String(location.pathname.startsWith(`+jsArg(at)+`) && document.readyState !== "loading" && !!window.__tried)`, &there, 0); err != nil {
			return a, err
		}
		if there {
			break
		}
		if time.Now().After(until) { // one that writes itself anew once it's there never comes to its end
			return a, errTriedLate
		}
		if hold(ctx, 0, 40*time.Millisecond); ctx.Err() != nil {
			return a, ctx.Err()
		}
	}
	for i := range 60 { // Chrome keeps the mouse from a page that hasn't been drawn yet
		if err := x.hands.mouse(ctx, "mouseMoved", float64(2+i%2), 2, false, 0); err != nil {
			return a, err
		}
		var awake bool
		if err := x.hands.eval(ctx, "__tried.awake()", &awake, 0); err != nil {
			return a, err
		}
		if awake || ctx.Err() != nil {
			break
		}
		hold(ctx, 0, 50*time.Millisecond)
	}
	opened := func() error { return x.after(ctx, 200*time.Millisecond, 1500*time.Millisecond, true, &a) }
	if err := opened(); err != nil || x.bare {
		return a, err
	}
	for until, waited := time.Now().Add(triedBareWait), false; ; waited = true { // it may still stand behind its "Loading…"
		var on triedOn // whether there's anything to use that nothing lies over
		if err := x.hands.eval(ctx, "__tried.controls()", &on, 0); err != nil {
			return a, err
		}
		if on.Keys || slices.ContainsFunc(on.List, func(c triedControl) bool { return !c.Under }) {
			if waited {
				return a, opened()
			}
			return a, nil
		}
		if time.Now().After(until) {
			x.bare = true
			return a, nil
		}
		if hold(ctx, 0, 250*time.Millisecond); ctx.Err() != nil {
			return a, ctx.Err()
		}
	}
}

func (x *triedRig) after(ctx context.Context, least, most time.Duration, first bool, a *triedAfter) error {
	if *a = (triedAfter{}); x.slow {
		least, most = map[bool]time.Duration{true: 1200, false: 700}[first]*time.Millisecond, most+time.Second
	}
	return x.hands.eval(ctx, fmt.Sprintf("__tried.after(%d,%d,%t)", least.Milliseconds(), most.Milliseconds(), first), a, most)
}

// hangs looks into a page that didn't answer: whether a script of its runs without end, and where.
func (x *triedRig) hangs(ctx context.Context, err error) (where string, stuck bool) {
	if !errors.Is(err, errPageStuck) || answers(ctx, x.rig.cc, stuckAgain) || ctx.Err() != nil {
		return "", false
	}
	where, stuck = x.log.halt(ctx, x.rig.cc)
	x.halted = true
	if x.log.silent.Load() {
		x.quiet = true
		return "", false
	}
	return where, stuck
}

// ---------- one thing done ----------

type triedSpot struct {
	X, Y, Left, Top, W, H float64
	Value, Min, Max       string
	Gone, Off             bool
	Under                 string
}

// do does one thing the way a person would. cant is why it can't be done.
func (x *triedRig) do(ctx context.Context, s triedStep) (cant string, err error) {
	h := x.hands
	var p triedSpot
	switch s.Do {
	case "keys":
		if err := h.eval(ctx, `(__tried.ready(), "{}")`, &struct{}{}, 0); err != nil {
			return "", err
		}
		for _, name := range strings.Fields(s.Put) {
			keys, bad := keysOf(name)
			if bad != "" || len(keys) == 0 {
				continue
			}
			for _, kind := range []string{"keyDown", "keyUp"} {
				if err := h.key(ctx, kind, keys[len(keys)-1], 0, false); err != nil {
					return "", err
				}
				hold(ctx, 0, map[bool]time.Duration{true: 190 * time.Millisecond, false: 40 * time.Millisecond}[s.Long && kind == "keyDown"])
			}
		}
		if s.Long { // what a game does then takes a moment to show
			hold(ctx, 0, 700*time.Millisecond)
		}
		return "", nil
	case "over", "point", "drag":
		if err := h.eval(ctx, "__tried.drawing("+jsArg(s.Css)+")", &p, 0); err != nil {
			return "", err
		}
		if p.Gone {
			return "it isn't there", nil
		}
		at := func(fx, fy float64) (float64, float64) {
			return min(max(p.Left+fx*p.W, 1), float64(x.width)-2), min(max(p.Top+fy*p.H, 1), triedHigh-2)
		}
		switch s.Do {
		case "point":
			a, b := at(s.X, s.Y)
			return "", h.clickAt(ctx, a, b, 0, false)
		case "over": // from edge to edge: what a chart says at its first and last place is where it goes wrong
			for i := range 13 {
				a, b := at(.004+.992*float64(i)/12, .5)
				if err := h.mouse(ctx, "mouseMoved", a, b, false, 0); err != nil {
					return "", err
				}
				hold(ctx, 0, 14*time.Millisecond)
			}
			return "", nil
		}
		a, b := at(.35, .45)
		c, d := at(.65, .6)
		if err := h.mouse(ctx, "mouseMoved", a, b, false, 0); err != nil {
			return "", err
		}
		if err := h.mouse(ctx, "mousePressed", a, b, true, 1); err != nil {
			return "", err
		}
		if err := h.glide(ctx, c, d, .2, true); err != nil {
			return "", err
		}
		return "", h.mouse(ctx, "mouseReleased", c, d, false, 1)
	}
	if err := h.eval(ctx, "__tried.spot("+jsArg(s.Css)+","+jsArg(s.Words)+","+jsArg(s.Sort)+")", &p, 0); err != nil {
		return "", err
	}
	switch {
	case p.Gone:
		return "it isn't there", nil
	case p.Off:
		return "it's switched off", nil
	case p.Under != "":
		return "`" + p.Under + "` lies over it", nil
	}
	var held struct {
		Value string
		Gone  bool
	}
	switch s.Do {
	case "press", "tick":
		return x.press(ctx, s, p)
	case "pick":
		if err := h.eval(ctx, "__tried.put("+jsArg(s.Put)+")", &held, 0); err != nil {
			return "", err
		}
		if held.Gone {
			return "it hasn't that choice", nil
		}
		return "", nil
	case "slide":
		lo, _ := strconv.ParseFloat(p.Min, 64)
		hi, err := strconv.ParseFloat(p.Max, 64)
		if err != nil {
			hi = 100
		}
		is, _ := strconv.ParseFloat(p.Value, 64)
		to, _ := strconv.ParseFloat(s.Put, 64)
		at := func(v float64) float64 { return p.Left + 8 + (p.W-16)*min(max((v-lo)/max(hi-lo, 1e-9), 0), 1) }
		if err := h.mouse(ctx, "mouseMoved", at(is), p.Top+p.H/2, false, 0); err != nil {
			return "", err
		}
		if err := h.mouse(ctx, "mousePressed", at(is), p.Top+p.H/2, true, 1); err != nil {
			return "", err
		}
		if err := h.glide(ctx, at(to), p.Top+p.H/2, .15, true); err != nil {
			return "", err
		}
		if err := h.mouse(ctx, "mouseReleased", at(to), p.Top+p.H/2, false, 1); err != nil {
			return "", err
		}
		if err := h.eval(ctx, "__tried.holds()", &held, 0); err != nil {
			return "", err
		}
		if v, _ := strconv.ParseFloat(held.Value, 64); v != to { // it stands upright, or goes in larger steps
			return "", h.eval(ctx, "__tried.put("+jsArg(s.Put)+")", &held, 0)
		}
		return "", nil
	case "enter":
		if err := h.eval(ctx, "__tried.empty()", &struct{}{}, 0); err != nil {
			return "", err
		}
		k := namedKeys["enter"]
		if err := h.key(ctx, "keyDown", k, 0, false); err != nil {
			return "", err
		}
		return "", h.key(ctx, "keyUp", k, 0, false)
	}
	if s.Set {
		return "", h.eval(ctx, "__tried.put("+jsArg(s.Put)+")", &held, 0)
	}
	if cant, err := x.press(ctx, s, p); cant != "" || err != nil {
		return cant, err
	}
	if err := h.eval(ctx, "__tried.empty()", &struct{}{}, 0); err != nil {
		return "", err
	}
	if s.Put == "" {
		k := namedKeys["backspace"]
		if err := h.key(ctx, "keyDown", k, 0, false); err != nil {
			return "", err
		}
		return "", h.key(ctx, "keyUp", k, 0, false)
	}
	return "", h.write(ctx, s.Put)
}

// press clicks what was found, and once more where it has gone: a page may shift just then, and a person would press again.
func (x *triedRig) press(ctx context.Context, s triedStep, p triedSpot) (cant string, err error) {
	for try := 0; ; try++ {
		if err := x.hands.clickAt(ctx, p.X, p.Y, 0, false); err != nil {
			return "", err
		}
		var hit struct{ OK bool }
		if err := x.hands.eval(ctx, "__tried.hit()", &hit, 0); err != nil || hit.OK {
			return "", err
		}
		if try == 3 {
			return "a press doesn't reach it", nil
		}
		hold(ctx, 0, 60*time.Millisecond)
		if err := x.hands.eval(ctx, "__tried.spot("+jsArg(s.Css)+","+jsArg(s.Words)+","+jsArg(s.Sort)+")", &p, 0); err != nil || p.Gone || p.Off || p.Under != "" {
			return "", err // it did reach something, and that took it away
		}
	}
}

// said is a step as somebody would tell it.
func (s triedStep) said() string {
	q := func(w string) string { return "“" + shortLine(w, 50) + "”" }
	at := q(firstOf(s.Words, s.Css))
	switch s.Do {
	case "press":
		return at + " was pressed"
	case "tick":
		return at + " was ticked"
	case "pick":
		return q(s.Put) + " was picked in " + at
	case "slide":
		return at + " was set to " + s.Put
	case "enter":
		return "Enter was pressed in " + at
	case "fill":
		if s.Put == "" {
			return at + " was emptied"
		}
		return q(s.Put) + " was typed in " + at
	case "keys":
		return "the arrow keys, Space, Enter, W, A, S, D and Escape were pressed"
	case "over":
		return "the mouse went over the drawing `" + s.Css + "` from edge to edge"
	case "drag":
		return "the drawing `" + s.Css + "` was dragged"
	}
	return fmt.Sprintf("the drawing `%s` was clicked at %.0f%% of its width and %.0f%% of its height", s.Css, 100*s.X, 100*s.Y)
}

// ---------- the round ----------

// tryPage tries a page out at both sizes, side by side. was is the round before a change to it: all that was done then is done
// again first, step for step, and then what it had not come to. used counts for both.
func tryPage(ctx context.Context, p triedPage, was *triedRound) *triedRound {
	t0 := time.Now()
	r := &triedRound{page: p, Used: map[string]bool{}, src: map[string]string{p.name(): p.html}}
	defer func() { r.Secs = time.Since(t0).Seconds() }()
	if was != nil {
		r.Used = maps.Clone(was.Used)
	}
	most := triedTime + triedSureTime + 45*time.Second // a page that hangs has its time (page_stuck.go)
	if was != nil {
		most += triedAgainTime
	}
	ctx, cancel := context.WithTimeout(ctx, most)
	defer cancel()
	widths := []int{triedWide, triedNarrow}
	rigs, whys := make([]*triedRig, len(widths)), make([]string, len(widths))
	defer func() {
		for _, x := range rigs {
			x.stop()
		}
	}()
	both := func(do func(i int)) {
		if !sideBySide(len(widths), do) {
			r.fails("something in it broke off")
		}
	}
	both(func(i int) {
		if rigs[i], whys[i] = startTried(ctx, p, widths[i]); rigs[i] == nil {
			return
		}
		r.goesThrough(ctx, rigs[i], was)
	})
	if rigs[0] == nil || rigs[1] == nil {
		r.fails(firstOf(whys...))
	}
	if ctx.Err() != nil {
		r.fails("the time ran out")
	}
	if r.Why != "" {
		return r
	}
	r.makeSure(ctx, rigs, both, time.Now().Add(triedSureTime))
	return r
}

// sideBySide does n things at a time, and waits for all of them. Whether they all came to their end.
func sideBySide(n int, do func(i int)) (ok bool) {
	var wg sync.WaitGroup
	var broke atomic.Bool
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if hydraGuarded("a page's tryout", func() { do(i) }) != nil {
				broke.Store(true)
			}
		}()
	}
	wg.Wait()
	return !broke.Load()
}

func (r *triedRound) failed() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Why != ""
}

func (r *triedRound) fails(why string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Why = firstOf(r.Why, why, "it couldn't be tried out")
}

// goesThrough is a round at one size. Its time begins now that its browser is up: one that took long to start would have used
// it up, and a page nobody opened would be called fine.
func (r *triedRound) goesThrough(ctx context.Context, x *triedRig, was *triedRound) {
	narrow := x.width == triedNarrow
	u, over := newTriedUsing(), time.Now().Add(triedTime)
	if was != nil {
		for _, f := range was.Faults { // the short way to each thing that was wrong: it has to stay away twice
			here := f.Narrow == narrow || slices.ContainsFunc(was.Walks, func(w *triedWalk) bool { return w.Narrow == narrow && slices.Contains(w.Found, f.Key) })
			if !here || ctx.Err() != nil || r.failed() {
				continue
			}
			w := r.again(ctx, x, &triedWalk{Narrow: narrow, Steps: f.Steps})
			if r.keep(w); w.Cant == "" && !w.Broke { // nobody has seen yet what lies behind it
				u.sees(x.controls(ctx).List, "", f.Steps)
			}
		}
		again := slices.Clone(was.Walks) // the way to what was wrong first: that has to be gone to
		slices.SortStableFunc(again, func(a, b *triedWalk) int { return min(1, len(b.Found)) - min(1, len(a.Found)) })
		until := time.Now().Add(triedAgainTime)
		for _, w := range again {
			if w.Narrow != narrow || ctx.Err() != nil || r.failed() || time.Now().After(until) {
				continue
			}
			r.keep(r.again(ctx, x, w))
			for _, s := range w.Steps {
				if s.Css != "" && strings.HasPrefix(s.Sort, triedDrawing) {
					u.drawings[s.Css] = true
				}
				u.keys = u.keys || s.Do == "keys"
			}
		}
		u.sig = was.sigs()
		over = time.Now().Add(triedTime / 3)
	}
	for begun, done := 0, 0; begun < 16 && done < 130 && time.Now().Before(over) && ctx.Err() == nil && !r.failed(); begun++ {
		w := &triedWalk{Narrow: narrow}
		last, err := x.open(ctx)
		if !r.opened(ctx, x, w, last, err) {
			return
		}
		if was == nil && begun < 2 {
			r.keep(w)
		}
		clear(u.now)
		on := x.controls(ctx)
		u.sees(on.List, "", nil)
		way, some := u.way()
		if begun > 0 && !some && (u.keys || !on.Keys) {
			return // nothing is left that hasn't been used
		}
		there := true
		if len(way) > 0 {
			r.keep(w)
		}
		for _, s := range way {
			cant, broke, err := r.step(ctx, x, w, s, &last)
			if err != nil {
				return
			}
			if done++; cant != "" || broke {
				there = false
				break
			}
		}
		if len(way) > 0 {
			on = x.controls(ctx)
		}
		used := 0
		for most := len(way) + triedWalkMost; there && len(w.Steps) < most && time.Now().Before(over); {
			steps, sig, ok := r.whatNext(ctx, x, u, w, on)
			if !ok {
				break
			}
			by, did := u.seen[sig].by, 0
			w.ways = nil
			if i := slices.IndexFunc(on.List, func(c triedControl) bool { return c.Sig == sig }); i >= 0 && on.List[i].Kind == "button" {
				w.ways = append(w.ways, slices.Concat(by, on.List[i].whole(slices.Clone(on.List))))
			}
			at := len(w.Steps)
			r.keep(w)
			for i, s := range steps {
				if len(w.ways) < 2 {
					w.ways = append([][]triedStep{nil}, w.ways...)
				}
				w.ways[0] = slices.Concat(by, w.Steps[at:], []triedStep{s})
				cant, _, err := r.step(ctx, x, w, s, &last)
				if err != nil {
					return
				}
				if cant != "" {
					if i == 0 {
						if u.now[sig] = true; !slices.ContainsFunc(on.List, func(c triedControl) bool { return c.Sig == sig && c.Under }) {
							u.missed[sig]++
						}
					}
					break
				}
				done++
				if did++; w.Broke {
					break
				}
			}
			if did > 0 {
				used++
				u.sig[sig]++
				u.sort[steps[0].Sort]++
				clear(u.now) // what was out of reach may not be any more
				r.mu.Lock()
				r.Used[sig] = true
				r.mu.Unlock()
			}
			if w.Broke {
				break
			}
			on = x.controls(ctx)
			u.sees(on.List, sig, steps[:did])
		}
		if used == 0 { // what the way was to lead to isn't there
			u.unreachable(way)
		}
	}
}

// triedOn is what there is to use on a page.
type triedOn struct {
	Keys bool
	List []triedControl
}

func (x *triedRig) controls(ctx context.Context) (on triedOn) {
	_ = x.hands.eval(ctx, "__tried.controls()", &on, 0)
	return on
}

// opened takes in how a page opened. ok is false when there's nothing more to do with it.
func (r *triedRound) opened(ctx context.Context, x *triedRig, w *triedWalk, a triedAfter, err error) bool {
	if err != nil {
		if where, stuck := x.hangs(ctx, err); stuck {
			r.finds(x, w, stuckFault(where, w))
			w.Broke = true
			r.keep(w)
		} else if ctx.Err() == nil {
			r.fails(map[bool]string{true: silentWords, false: err.Error()}[x.quiet])
		}
		return false
	}
	w.Load = a.Marks
	r.mu.Lock()
	r.Restless = r.Restless || a.Restless
	r.mu.Unlock()
	if a.Lacks || a.Sends {
		r.fails(map[bool]string{true: "something it loads from the internet didn't come", false: "it sends something as it opens, or asks another computer at home"}[a.Lacks])
		return false
	}
	r.reads(ctx, x)
	r.look(x, w, a, pageMark{})
	return !r.failed()
}

// whatNext is what to do next on a page: a drawing that hasn't been used, the keys, then the control that was used least.
func (r *triedRound) whatNext(ctx context.Context, x *triedRig, u *triedUsing, w *triedWalk, on triedOn) (steps []triedStep, sig string, ok bool) {
	var all []struct {
		Css, ID string
		Svg     bool
		Out     [][2]float64
	}
	if len(u.drawings) < triedDrawings {
		_ = x.hands.eval(ctx, "__tried.drawings()", &all, 0)
	}
	if len(w.Steps) == 0 && on.Keys && !u.keys { // they begin most games
		u.keys = true
		k := triedKeys
		k.Long = len(all) > 0
		return []triedStep{k}, k.Sort, true
	}
	if len(all) > 0 {
		for _, d := range all {
			if u.drawings[d.Css] {
				continue
			}
			u.drawings[d.Css] = true
			s := triedStep{Css: d.Css, Words: d.ID, Sort: triedDrawing + d.Css}
			add := func(do string, a, b float64) { s.Do, s.X, s.Y = do, a, b; steps = append(steps, s) }
			add("over", 0, 0)
			if d.Svg { // what can be clicked in it is a control like any other
				return steps, s.Sort, true
			}
			for _, p := range append(d.Out[:min(len(d.Out), triedPointsMost-2)], [2]float64{.5, .5}, [2]float64{.25, .3}) {
				add("point", p[0], p[1])
			}
			add("drag", 0, 0)
			return steps, s.Sort, true
		}
	}
	for {
		c, ok := u.next(on.List)
		if !ok {
			return nil, "", false
		}
		if steps := c.steps(on.List, on.Keys); len(steps) > 0 {
			return steps, c.Sig, true
		}
		u.sig[c.Sig]++ // a list with one choice
	}
}

// step does one thing and takes in what came of it. err ends the round.
func (r *triedRound) step(ctx context.Context, x *triedRig, w *triedWalk, s triedStep, last *triedAfter) (cant string, broke bool, err error) {
	m, asked := x.log.mark(), x.log.asked()
	cant, err = x.do(ctx, s)
	if err == nil && cant != "" {
		return cant, false, nil
	}
	if err == nil {
		err = x.after(ctx, 50*time.Millisecond, 480*time.Millisecond, false, last)
		last.Marks.Idle = last.Marks.Idle && x.log.asked() == asked
	}
	if err != nil {
		where, stuck := x.hangs(ctx, err)
		w.Steps = append(w.Steps, s)
		w.Marks = append(w.Marks, triedMarks{})
		w.Broke = true
		switch {
		case stuck:
			r.finds(x, w, stuckFault(where, w))
			return "", true, nil
		case ctx.Err() != nil:
			return "", false, ctx.Err()
		case x.quiet:
			r.fails(silentWords)
			return "", false, err
		}
		return "", true, nil // it only took long, or went somewhere: the next begins on a new one
	}
	w.Steps, w.Marks = append(w.Steps, s), append(w.Marks, last.Marks)
	if last.Lacks || last.Sends { // it was kept from that, or didn't get it, so what it does next says nothing: that walk ends here
		w.Broke = true
		return "", true, nil
	}
	if w.Broke = r.look(x, w, *last, m); r.failed() {
		return "", false, errors.New(r.Why)
	}
	return "", w.Broke, nil
}

// again does a walk once more, on the page as it is now.
func (r *triedRound) again(ctx context.Context, x *triedRig, was *triedWalk) *triedWalk {
	w := &triedWalk{Narrow: was.Narrow, of: was}
	a, err := x.open(ctx)
	if !r.opened(ctx, x, w, a, err) {
		w.Broke = true
		return w
	}
	for _, s := range was.Steps {
		cant, broke, err := r.step(ctx, x, w, s, &a)
		if cant != "" && s.May {
			continue
		}
		if cant != "" {
			w.Cant, w.next = cant, s
		}
		if cant != "" || broke || err != nil {
			break
		}
	}
	return w
}

func (r *triedRound) keep(w *triedWalk) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !slices.Contains(r.Walks, w) {
		r.Walks = append(r.Walks, w)
	}
}

// used is how many buttons, fields and the like were used, and sigs which.
func (r *triedRound) used() (n int) {
	for sig := range r.Used {
		if !strings.HasPrefix(sig, triedDrawing) {
			n++
		}
	}
	return n
}

func (r *triedRound) sigs() map[string]int {
	out := map[string]int{}
	for sig := range r.Used {
		out[sig] = 1
	}
	return out
}

// reads takes in the words of the page's own files, once it has loaded them: what's there on purpose stands in them.
func (r *triedRound) reads(ctx context.Context, x *triedRig) {
	var on struct{ Codey bool }
	if x.hands.eval(ctx, "__tried.codey()", &on, 0) == nil && on.Codey {
		r.mu.Lock()
		r.odd = true
		r.mu.Unlock()
	}
	x.log.mu.Lock()
	var rels []string
	for _, u := range x.log.requests {
		if rel, ok := strings.CutPrefix(withoutQuery(u), x.log.base); ok && rel != "" && rel != x.log.own {
			rels = append(rels, rel)
		}
	}
	x.log.mu.Unlock()
	for _, rel := range rels {
		switch strings.ToLower(path.Ext(rel)) {
		case ".js", ".mjs", ".json", ".css", ".html", ".htm", ".csv", ".txt", ".svg":
		default:
			continue
		}
		rel = unescaped(rel)
		r.mu.Lock()
		_, had := r.src[rel]
		r.mu.Unlock()
		if had {
			continue
		}
		b, err := readInside(x.page.folder, rel)
		if err != nil || len(b) > 4<<20 {
			b = nil
		}
		r.mu.Lock()
		r.src[rel] = string(b)
		r.mu.Unlock()
	}
}

// makeSure brings what broke about once more, each time on a page that's opened anew, and finds the fewest steps that do it.
// What doesn't come again is left out: nobody could be told how to get there.
func (r *triedRound) makeSure(ctx context.Context, rigs []*triedRig, both func(func(int)), until time.Time) {
	slices.SortStableFunc(r.Faults, func(a, b *triedFault) int { return a.rank() - b.rank() })
	sure := map[*triedFault]bool{}
	var mu sync.Mutex
	both(func(i int) {
		for n, f := range r.Faults {
			if f.Narrow != (rigs[i].width == triedNarrow) || n > 9 || ctx.Err() != nil || rigs[i].quiet {
				continue
			}
			ok := r.shorten(ctx, rigs[i], f, until)
			if ok && f.Kind == "broke" {
				f.What += r.heldThere(ctx, rigs[i], f)
			}
			mu.Lock()
			sure[f] = ok
			mu.Unlock()
		}
	})
	r.Faults = slices.DeleteFunc(r.Faults, func(f *triedFault) bool { return !sure[f] })
	if slices.ContainsFunc(r.Faults, func(f *triedFault) bool { return f.Kind == "broke" && !strings.HasPrefix(f.Key, lacksKey) }) { // that tells of the file as well (lacksFiles)
		r.Faults = slices.DeleteFunc(r.Faults, func(f *triedFault) bool { return strings.HasPrefix(f.Key, lacksKey) })
	}
}

// shorten says whether a fault comes again, and leaves it with the last steps that are enough for it.
func (r *triedRound) shorten(ctx context.Context, x *triedRig, f *triedFault, until time.Time) bool {
	same := func(steps []triedStep) bool {
		look := &triedRound{page: r.page, Used: map[string]bool{}, src: maps.Clone(r.src), odd: r.odd}
		w := look.again(ctx, x, &triedWalk{Narrow: f.Narrow, Steps: steps})
		return w.Cant == "" && slices.Contains(w.Found, f.Key)
	}
	all := f.Steps
	for _, by := range f.ways {
		if len(by) < len(all) && time.Now().Before(until) && same(by) {
			all = by
			break
		}
	}
	for _, n := range []int{0, 1, 2, 3} {
		if n < len(all) && (n > 0 || f.Kind != "broke" || f.Load) && time.Now().Before(until) && same(all[len(all)-n:]) {
			f.Steps = slices.Clone(all[len(all)-n:])
			return true
		}
	}
	if len(all) == len(f.Steps) && !same(all) && !(time.Now().Before(until) && same(all)) {
		return false
	}
	for part := len(all) / 2; part > 0; part /= 2 {
		for i := 0; i < len(all)-1 && time.Now().Before(until) && ctx.Err() == nil; {
			if less := slices.Concat(all[:i], all[min(i+part, len(all)-1):]); same(less) {
				all = less
			} else {
				i += part
			}
		}
	}
	f.Steps = all
	return true
}
