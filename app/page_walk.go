package main

// The walk through a site's pages (Dec 22 2026, from the overnight orchestration tests): a hidden Chrome opens
// each page of the chat's folder and does what a careful visitor would. It scrolls each one through, looks at
// it at ten widths from a small phone to a wide screen, presses its buttons, sends its forms empty and then
// filled in, and follows its links, and it says what's wrong as things that can be fixed: which page, which
// element, by how much.
//
// Why: on Dec 21 two blind judges marked down both websites the models made for faults like these, and nearly
// each of them can be measured: a picture 516 pixels wide on a 390 pixel phone, which pushed the menu button
// off the screen; a pre-order form that threw an error every time it was sent; a bare white field on a dark
// page; markup showing in a caption. The model that made them had looked at every page and seen none of it: a
// screenshot is of one width, and of a page nobody has pressed anything on.
//
// Nothing here is a matter of taste, and a model is only told what was measured or happened, since a false
// alarm costs it a fix that can break something. What can't be told for certain is left out: words over a
// picture aren't called faint, a page that moves by itself isn't said to ignore a click.
//
// check_site (engine_tools_site.go) is the walk as a model's tool, and a page another computer's model writes
// is walked before the lead gets it (job_mend.go).

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"maps"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	walkPagesMax = 15               // pages one walk goes through
	walkTime     = 4 * time.Minute  // all of it
	walkPageTime = 75 * time.Second // one page
	walkAtOnce   = 3                // pages at a time, each in a Chrome of its own
	walkPressMax = 26               // things pressed on one page
	walkToldMax  = 24               // faults given back
	walkW, walkH = 1440, 900
	walkPhoneW   = 390
	walkPhoneH   = 844
)

// walkWidths are the windows a page is looked at in: a wide screen, computers, tablets both ways up, phones.
var walkWidths = []int{1920, 1440, 1180, 1024, 900, 768, 640, 480, 390, 360}

// walkFault is one thing wrong.
type walkFault struct {
	Page string `json:"page"` // the file it's on
	Kind string `json:"kind"`
	At   string `json:"at"`           // what it's about, to tell it from another of its kind
	Say  string `json:"say"`          // in words, without the page's name
	Rank int    `json:"rank"`         // 1: something doesn't work or can't be seen; 2: it looks or reads wrong; 3: small
	To   string `json:"to,omitempty"` // a link's, or a load's: the file in the folder that isn't there
}

type walkFacts struct {
	Title    string   `json:"title"`
	Desc     string   `json:"desc"`
	Lines    []string `json:"lines"` // its words, as they're read from top to bottom (proofread.go)
	Viewport bool     `json:"viewport"`
	Links    []struct {
		Href *string `json:"href"`
		T    string  `json:"t"` // its words
		At   string  `json:"at"`
		Abs  string  `json:"abs"`
		Own  bool    `json:"own"`
	} `json:"links"`
	Parts []struct { // the headings of its parts, and how far down they are
		T string `json:"t"`
		Y int    `json:"y"`
	} `json:"parts"`
	Place   map[string]int `json:"place"` // how far down each id is
	IDs     []string       `json:"ids"`
	Nav     [][2]string    `json:"nav"`
	Classes map[string]struct {
		N   int    `json:"n"`
		At  string `json:"at"`
		Row bool   `json:"row"` // a link or a button, or it holds a row of alike ones
	} `json:"classes"` // those no rule in the page's style sheets names, on elements nothing else draws
	Forms int      `json:"forms"`
	Torn  []string // elements whose tag lacks a quote
	Raw   []struct{ At, Found, Words string }
	// pictures drawn out of shape: by is how much in percent, way wider or taller
	Stretched []struct {
		At, Src, Way string
		By           int
	}
	Faint []struct {
		At    string
		Ratio float64
		Px    int
	}
	Plain []string   // fields as the browser draws them, unstyled
	Holes []struct { // grids that don't hold what they were laid out for
		At   string `json:"at"`
		Kind string `json:"kind"` // "empty": a column nothing is in; "alone": one left in the last row; "gaps": holes among its pictures (n of them, the largest px by of)
		Px   int    `json:"px"`   // how wide the hole is
		N    int    `json:"n"`    // how many things the grid holds
		Of   int    `json:"of"`
	}
	Margins []string   // figures with the browser's own margins
	Tight   []struct { // words stuck to the bottom of a button or a box
		At    string `json:"at"`
		Under string `json:"under"`
		Px    int    `json:"px"`
	}
	Close  []string   // buttons whose words touch their sides
	Ticks  []string   // boxes to tick that look the same ticked
	Apart  []string   // and those that stand on a line above their words
	Uneven []struct { // a title that starts further in, or out, than the line beside it
		At string `json:"at"`
		On string `json:"on"`
		Px int    `json:"px"`
	}
	Same []struct { // cards that name different things and all go to one place
		Href  string   `json:"href"`
		N     int      `json:"n"`
		Words []string `json:"words"`
	}
	Pics []struct { // each picture it shows, and in how many places
		Src string `json:"src"`
		N   int    `json:"n"`
	}
	Twice []struct { // one picture more than once, cut the same way
		Src string `json:"src"`
		N   int    `json:"n"`
		At  string `json:"at"`
		On  string `json:"on"`
	}
	Beside []struct { // a picture beside far more words than it's tall
		At string `json:"at"`
		Px int    `json:"px"`
		By int    `json:"by"`
	}
	Open   []string   // headings whose end tag is missing or another's
	Middle []struct { // words set in the middle, in a block that isn't
		At string `json:"at"`
		On string `json:"on"`
		Px int    `json:"px"`
	}
	Bar      int            // how tall what stays at the top of the window is, once it's scrolled
	Landing  map[string]int // places a link can go to that land under it, and how much of them it hides
	Beneath  []walkOn       // a shade that lies under the picture it's meant to cover
	Quote    []walkOn       // a closing quotation mark on a line of its own
	Edges    []walkEdge     // a shade that ends across the picture it lies on
	Ghost    string         // unseen, and over the whole page as it opens
	Cast     []walkCast     // people or places told of in cards of words alone
	Routes   []string       // what no element has the id of, and its script follows a link to
	Blank    []string       // links and buttons with nothing to call them by
	CutHeads []string
	Broken   []string
	Dup      []string
}

// walkOn is one thing and the other it's about.
type walkOn struct {
	At string `json:"at"`
	On string `json:"on"`
}

type walkEdge struct {
	At    string   `json:"at"`
	Key   string   `json:"key"`
	Sides []string `json:"sides"`
}

// walkCast is a row of cards that each tell of someone or somewhere, with no picture in any.
type walkCast struct {
	N     int      `json:"n"`
	Names []string `json:"names"` // the first few
	page  string
}

type walkStick struct {
	At   string `json:"at"`
	Px   int    `json:"px"`
	Past int    `json:"past"`
	Why  string `json:"why"`
	Left bool   `json:"left"`
}

type walkLayout struct {
	W    int         `json:"w"`
	Wide int         `json:"wide"`
	By   []walkStick `json:"by"`
	Cut  []walkStick `json:"cut"`
	Off  []struct {
		At string `json:"at"`
		X  int    `json:"x"`
	} `json:"off"`
	Over []struct {
		At string `json:"at"`
		On string `json:"on"`
	} `json:"over"`
	Small []struct {
		At string `json:"at"`
		Px string `json:"px"`
	} `json:"small"`
	Hid []struct { // at the top of the page, under something else
		At  string `json:"at"`
		By  string `json:"by"`
		All bool   `json:"all"`
		// what lies over it is a menu
		Menu bool `json:"menu"`
	} `json:"hid"`
	Buried []walkPart `json:"buried"` // captions, and how much of their picture they hide
	Narrow []walkPart `json:"narrow"` // words in a column too narrow for them, and how wide it is
	Lost   []walkPart `json:"lost"`   // words that run on past the window's edge, or their box's, and by how much
	Gone   []walkPart `json:"gone"`   // boxes that show none of the words they hold
	Crop   []walkPart `json:"crop"`   // upright pictures cut to a strip of their middle, and how much of them shows
	Both   []walkOn   `json:"both"`   // two lines written over each other
	Split  []string   `json:"split"`  // the menu's labels that take two lines
}

// walkPart is something with a measure of it.
type walkPart struct {
	At  string `json:"at"`
	Key string `json:"key"`
	By  int    `json:"by"`
}

type walkPress struct {
	Gone    bool   `json:"gone"`
	Under   string `json:"under"`
	Changed bool   `json:"changed"`
	Noise   int    `json:"noise"`
	More    int    `json:"more"`
	Drawn   bool   `json:"drawn"`
	Opened  string `json:"opened"`
	Closes  string `json:"closes"`
	Still   string `json:"still"`  // it still says it opens what's open
	Ghost   bool   `json:"ghost"`  // what it opened stays over the page, unseen, once it's closed
	Lost    string `json:"lost"`   // the menu it opened lies over it, with no other button to close it
	Dimmed  bool   `json:"dimmed"` // a tap on the page, dimmed beside it, may close it
}

type walkForm struct {
	Gone    bool     `json:"gone"`
	Fields  int      `json:"fields"`
	At      string   `json:"at"`
	First   string   `json:"first"`
	Button  string   `json:"button"`
	Off     bool     `json:"off"`
	Trap    string   `json:"trap"`
	Refused int      `json:"refused"`
	Sent    int      `json:"sent"`
	Kept    bool     `json:"kept"`
	Taken   bool     `json:"taken"` // what was typed is gone, or there's nothing left to send with
	Changed bool     `json:"changed"`
	Said    string   `json:"said"`
	Bad     []string `json:"bad"`
	Ticks   int      `json:"ticks"`  // boxes to tick
	Marked  bool     `json:"marked"` // a row with one stands out since it was sent
	Gaps    int      `json:"gaps"`   // sent empty: the fields it can't do without
	Shown   int      `json:"shown"`  // and how many of them look different since, or have words beside them
	Wrong   *walkOn  `json:"wrong"`  // sent without its ticks: what it said, and the other field that came under
	Forced  string   `json:"forced"` // a box that signs one up for letters, without which it isn't sent
}

// pageWalk is one page's walk.
type pageWalk struct {
	Rel     string
	Faults  []walkFault
	Facts   walkFacts
	Pressed int
	Forms   int
	Links   int
	Why     string // why it couldn't be walked, or not to its end
}

// siteWalk is a walk through a folder's pages.
type siteWalk struct {
	Pages   []string    `json:"pages"`
	Faults  []walkFault `json:"faults"`
	Links   int         `json:"links"`
	Pressed int         `json:"pressed"`
	Forms   int         `json:"forms"`
	Secs    float64     `json:"secs"`
	Why     string      `json:"why,omitempty"`   // why nothing was walked
	Short   []string    `json:"short,omitempty"` // pages not walked to their end, and why
	More    int         `json:"more,omitempty"`  // pages left out
	Said    []pageSaid  `json:"-"`               // what the pages say
	Cast    []walkCast  `json:"-"`               // who and what they tell of without showing them

	pics   map[string]int // the pictures they show, and in how many places
	picsOn int            // on how many pages
}

// sitePages are the pages of a folder, its index first: not Chimera's own copies (runs/) nor hidden ones.
func sitePages(folder string) []string {
	var out []string
	_ = walkDir(folder, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, rerr := filepath.Rel(folder, p)
		if rerr != nil {
			return nil
		}
		if d.IsDir() {
			if rel != "." && (strings.HasPrefix(d.Name(), ".") || rel == "runs" || d.Name() == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() && !strings.HasPrefix(d.Name(), ".") && isPageFile(rel) {
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if x, y := strings.Count(a, "/"), strings.Count(b, "/"); x != y {
			return x < y
		}
		if x, y := path.Base(a) == "index.html", path.Base(b) == "index.html"; x != y {
			return x
		}
		return a < b
	})
	return out
}

// walkSite walks through pages of folder. held keeps them off the internet but for code libraries (web_guard.go).
func walkSite(ctx context.Context, folder string, pages []string, held bool, say func(string)) (s siteWalk) {
	t0 := time.Now()
	defer func() { s.Secs = time.Since(t0).Seconds() }()
	if len(pages) > walkPagesMax {
		s.More = len(pages) - walkPagesMax
		pages = pages[:walkPagesMax]
	}
	if len(pages) == 0 {
		s.Why = "there's no page to walk through"
		return s
	}
	ctx, cancel := context.WithTimeout(ctx, walkTime)
	defer cancel()
	walked := make([]pageWalk, len(pages))
	next, begun, why := make(chan int), 0, ""
	var mu sync.Mutex
	var wg sync.WaitGroup
	for range min(walkAtOnce, len(pages)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rig, bad := startPageRig(ctx, held, playSwitches...)
			if bad != "" {
				mu.Lock()
				why = bad
				mu.Unlock()
				return
			}
			defer rig.stop()
			rig.asPlay(ctx)
			for i := range next {
				mu.Lock()
				begun++
				if say != nil {
					say(fmt.Sprintf("Walking through %s (%d of %d)…", pages[i], begun, len(pages)))
				}
				mu.Unlock()
				walked[i] = rig.walkPage(ctx, folder, pages[i])
				if rig.quiet && ctx.Err() == nil && rig.renew(ctx) { // page_stuck.go
					walked[i] = rig.walkPage(ctx, folder, pages[i])
				}
			}
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
feed:
	for i := range pages {
		select {
		case next <- i:
		case <-done: // no Chrome could be started
			break feed
		case <-ctx.Done():
			break feed
		}
	}
	close(next)
	<-done
	var all []pageWalk
	for i, w := range walked {
		if w.Rel == "" {
			s.Short = append(s.Short, "`"+pages[i]+"` wasn't walked through: "+firstOf(why, "the time ran out"))
			continue
		}
		if w.Why != "" {
			s.Short = append(s.Short, "`"+w.Rel+"`: "+w.Why)
		}
		all = append(all, w)
		s.Pages = append(s.Pages, w.Rel)
		if len(w.Facts.Lines) > 0 {
			s.Said = append(s.Said, pageSaid{w.Rel, strings.TrimSpace(w.Facts.Title), w.Facts.Desc, w.Facts.Lines})
		}
		for _, c := range w.Facts.Cast {
			c.page = w.Rel
			s.Cast = append(s.Cast, c)
		}
		if len(w.Facts.Pics) > 0 {
			s.picsOn++
		}
		for _, x := range w.Facts.Pics {
			if s.pics == nil {
				s.pics = map[string]int{}
			}
			s.pics[x.Src] += x.N
		}
		s.Pressed, s.Forms = s.Pressed+w.Pressed, s.Forms+w.Forms
	}
	if len(all) == 0 {
		s.Why, s.Short = firstOf(why, "the time ran out"), nil
		return s
	}
	for i := range all {
		all[i].Faults = append(all[i].Faults, all[i].linkFaults(folder, all)...)
		all[i].Faults = append(all[i].Faults, all[i].classFaults(folder)...)
	}
	for _, w := range all {
		s.Faults, s.Links = append(s.Faults, w.Faults...), s.Links+w.Links
	}
	s.Faults = append(s.Faults, betweenPages(all)...)
	s.Faults = append(s.Faults, landFaults(all)...)
	s.Faults = append(s.Faults, partFaults(all)...)
	s.Faults = append(s.Faults, soldTwice(all)...)
	sort.SliceStable(s.Faults, func(i, j int) bool { return s.Faults[i].Rank < s.Faults[j].Rank })
	return s
}

// madeUpRe is what breaks where a page got a made-up answer from its server at home, or may: something isn't in it.
var madeUpRe = regexp.MustCompile(`\(in promise\)|undefined|is not a function|iterable|JSON`)

// walkPage walks one page.
func (r *pageRig) walkPage(ctx context.Context, folder, rel string) (w pageWalk) {
	ctx, cancel := context.WithTimeout(ctx, walkPageTime)
	defer cancel()
	w.Rel = rel
	if r.cc == nil { // the one that was to take a silent one's place couldn't be started
		w.Why = "it couldn't be walked through now: " + silentWords
		return w
	}
	h := &pageHands{cc: r.cc}
	var log *pageLog
	had := map[string]bool{}
	add := func(kind string, rank int, at, format string, args ...any) {
		if k := kind + "\x00" + at; !had[k] {
			had[k] = true
			w.Faults = append(w.Faults, walkFault{Page: rel, Kind: kind, At: at, Rank: rank, Say: fmt.Sprintf(format, args...)})
		}
	}
	eval := func(js string, out any) error { return h.eval(ctx, js, out, 12*time.Second) }
	size := func(width, height int) {
		_, _ = h.call(ctx, "Emulation.setDeviceMetricsOverride", map[string]any{"width": width, "height": height, "deviceScaleFactor": 1, "mobile": false}, 0)
	}
	knownErrs := map[string]bool{} // as it opens: said once, and not again when it's opened anew
	open := func(width, height int) error {
		size(width, height)
		// Under an address of its own each time: it finds nothing of what it saved before (page_storage.js).
		base := fmt.Sprintf("http://127.0.0.1:%d/preview/%s/", r.port, r.pa.previews.addFile(rel, folder))
		scripts, starts := map[string]string{}, map[string]int{} // the page there now may be the one that doesn't answer
		if log != nil {
			log.mu.Lock()
			maps.Copy(scripts, log.scripts)
			maps.Copy(starts, log.starts)
			log.mu.Unlock()
		}
		log = &pageLog{base: base, folder: folder, loaded: make(chan struct{}), requests: map[string]string{}, seenFail: map[string]bool{}, held: r.held, scripts: scripts, starts: starts}
		r.cur.Store(log)
		if _, err := h.call(ctx, "Page.navigate", map[string]any{"url": base + escapePath(rel)}, pageLoadWait); err != nil {
			return err
		}
		select {
		case <-log.loaded:
		case <-time.After(pageLoadWait):
		case <-ctx.Done():
			return ctx.Err()
		}
		time.Sleep(350 * time.Millisecond)
		log.mu.Lock()
		log.went = nil // its own opening isn't something the first button did
		log.mu.Unlock()
		var at struct{ Path string }
		if err := eval(`JSON.stringify({ path: location.pathname.split("/").slice(3).map(decodeURIComponent).join("/") })`, &at); err != nil {
			return err
		}
		if at.Path != rel {
			w.Why = "it goes on to `" + at.Path + "` by itself as it opens" // what's there is that page's
			return fmt.Errorf("it is elsewhere")
		}
		var none struct{}
		return eval(walkKitJS, &none)
	}
	defer func() {
		r.cur.Store(nil)
		if r.quiet {
			return
		}
		_, _ = r.cc.call(context.WithoutCancel(ctx), "Fetch.disable", nil)
		r.walks.Store(false)
		_, _ = r.cc.call(context.WithoutCancel(ctx), "Page.navigate", map[string]any{"url": "about:blank"})
		_, _ = r.cc.call(context.WithoutCancel(ctx), "Emulation.setScriptExecutionDisabled", map[string]any{"value": false}) // off after one that ran without end
	}()
	pattern := map[string]any{"urlPattern": "*", "requestStage": "Request"}
	r.presses.Store(false)
	r.atHome.Clear()
	r.walks.Store(true)                                                                                             // its forms are sent, and nobody gets them
	_, _ = r.cc.call(ctx, "Fetch.enable", map[string]any{"patterns": []any{pattern}})                               // it stays where it is (keep)
	_, _ = r.cc.call(ctx, "Browser.setDownloadBehavior", map[string]any{"behavior": "deny", "eventsEnabled": true}) // a button that gives a file, or asks for one, did something
	_, _ = r.cc.call(ctx, "Page.setInterceptFileChooserDialog", map[string]any{"enabled": true})
	short := func(what string, err error) bool {
		if err == nil {
			return false
		}
		if w.Why == "" {
			w.Why = "it wasn't walked through to its end (" + what + ")"
			if err == errPageStuck {
				if where, stuck := log.holdsUp(ctx, r.cc); log.silent.Load() {
					w.Why, r.quiet = "it couldn't be walked through now: "+silentWords, true
				} else if stuck {
					w.Why = err.Error()
					if where != "" {
						where = " (it was stopped in " + where + ")"
					}
					add("stuck", 1, "", "stops answering as it's %s: a script on it runs without end%s", what, where)
				}
			}
		}
		return true
	}
	// broke is what the page's scripts did wrong since a mark, once each.
	broke := func(m pageMark) (said []string) {
		log.mu.Lock()
		defer log.mu.Unlock()
		// It didn't get what it had asked for, and what broke for that isn't its fault. What breaks without that as well is said then, so this
		// time isn't kept.
		if log.unheard > m.unheard || log.madeUp > m.madeUp {
			at, own := min(m.exceptions, len(log.exceptions)), []string(nil)
			if log.unheard == m.unheard { // it was answered, if not by its server: what no answer can bring about is its own
				own = slices.DeleteFunc(slices.Clone(log.exceptions[at:]), func(x string) bool {
					return madeUpRe.MatchString(x) && !strings.Contains(x, "is not defined")
				})
			}
			log.exceptions, log.errors = append(log.exceptions[:at:at], own...), log.errors[:min(m.errors, len(log.errors))]
		}
		for _, x := range append(append([]string(nil), log.exceptions[min(m.exceptions, len(log.exceptions)):]...), log.errors[min(m.errors, len(log.errors)):]...) {
			if !knownErrs[x] {
				knownErrs[x] = true
				said = append(said, x)
			}
		}
		return said
	}
	storage := func(e string) string {
		if strings.Contains(e, "sandboxed") && strings.Contains(e, "Storage") {
			return e + " (a page shown in the chat has no storage: read and write it inside try/catch)"
		}
		return e
	}

	if short("opened", open(walkW, walkH)) {
		return w
	}
	for _, e := range broke(pageMark{}) {
		add("load", 1, e, "as it opens, a script breaks: %s", capRunes(storage(e), 260))
	}
	log.mu.Lock()
	failed := append([]string(nil), log.failed...)
	log.mu.Unlock()
	for _, f := range failed {
		if strings.HasPrefix(f, "http") { // its own files alone; the internet may be out
			continue
		}
		n := len(w.Faults)
		add("missing", 1, f, "asks for a file it doesn't get: %s", f)
		if p, _, ok := strings.Cut(f, ": "); ok && len(w.Faults) > n {
			p, _, _ = strings.Cut(strings.Trim(p, "`"), "?")
			w.Faults[n].To = path.Clean(p)
		}
	}
	// Read through, as a visitor scrolls.
	through := func(where string) bool {
		var v struct {
			Never []struct {
				At    string `json:"at"`
				Chars int    `json:"chars"`
				Words string `json:"words"`
			} `json:"never"`
		}
		if err := eval(walkScrollJS, &v); short("scrolled", err) {
			return false
		}
		for _, n := range v.Never {
			add("never", 1, n.At, "%s stays invisible%s, scrolled all the way through (%s of words, starting “%s”): it waits for something that shows it, which never comes", n.At, where, countOf(n.Chars, "character", "characters"), n.Words)
		}
		return true
	}
	if !through("") {
		return w
	}
	if err := eval(walkFactsJS, &w.Facts); short("looked at", err) {
		return w
	}
	w.factFaults(add)
	// At every width, with nothing on its way from one place to another.
	var still struct{}
	if short("looked at", eval(`(() => { const s = document.createElement("style"); s.textContent = "*,*::before,*::after{transition:none!important}"; document.head.append(s); return "{}"; })()`, &still)) {
		return w
	}
	var looks []walkLayout
	var over []walkOver
	for _, width := range walkWidths {
		size(width, map[bool]int{true: walkH, false: walkPhoneH}[width >= 768])
		var none struct{}
		if short("made narrower", eval(`new Promise((r) => requestAnimationFrame(() => setTimeout(() => r("{}"), 130)))`, &none)) {
			return w
		}
		var l walkLayout
		if short("measured", eval(walkLayoutJS, &l)) {
			return w
		}
		looks = append(looks, l)
		if width == walkW || width == walkPhoneW {
			if short("photographed", w.wordsOver(ctx, h, eval, map[bool]string{true: "on a phone", false: "in a wide window"}[width == walkPhoneW], map[bool]int{true: walkH, false: walkPhoneH}[width >= 768], &over)) {
				return w
			}
			var b walkBoxes // page_walk_parts.go
			if short("measured", eval(walkBoxesJS, &b)) {
				return w
			}
			b.faults(width == walkPhoneW, add)
		}
	}
	layoutFaults(looks, add)
	overFaults(over, add)

	// Used, at a computer's size and then what only a phone shows.
	r.presses.Store(true)
	type pressable struct {
		At   string `json:"at"`
		Key  string `json:"key"`
		Sig  string `json:"sig"` // alike ones have the same
		Made bool   `json:"made"`
	}
	press := func(width, height int, where string, not []string) (keys []string, links int, ok bool) {
		if short("opened", open(width, height)) {
			return nil, 0, false
		}
		ask := walkListJS + "(" + jsArg(map[string]any{"most": walkPressMax, "only": not != nil, "not": not}) + ")"
		var list []pressable
		if short("looked over", eval(ask, &list)) {
			return nil, 0, false
		}
		works := map[string]bool{} // of its kind, one that did something: another may only not now
		var dead []pressable
		defer func() {
			like := map[string]int{}
			for _, p := range dead {
				like[p.Sig]++
			}
			for _, p := range dead {
				n := like[p.Sig]
				like[p.Sig] = 0
				switch {
				case works[p.Sig] || n == 0:
				case n == 1:
					add("dead", 2, p.At, "pressing %s%s does nothing", p.At, where)
				default: // a pad of numbers, say, waits for a square to be picked
					add("dead", 2, p.At, "pressing %s%s does nothing, nor do the others like it (as it should be if something has to be picked first)", p.At, where)
				}
			}
		}()
		for i, p := range list {
			keys = append(keys, p.Key)
			m := log.mark()
			var v walkPress
			err := h.evalAs(ctx, walkPressJS+"("+jsArg(map[string]any{"i": i})+")", &v)
			if short("used ("+p.At+" was pressed)", err) {
				return keys, links, false
			}
			if v.Gone {
				continue
			}
			w.Pressed++
			links = max(links, v.More)
			bad := broke(m)
			for _, e := range bad {
				add("press", 1, p.At, "pressing %s%s breaks: %s", p.At, where, capRunes(storage(e), 240))
			}
			log.mu.Lock()
			went := len(log.left)+len(log.dialogs)+len(log.went) > 0 || log.stayed > m.stayed
			log.left, log.dialogs, log.went = nil, nil, nil
			log.mu.Unlock()
			works[p.Sig] = works[p.Sig] || v.Changed || went || v.Opened != ""
			switch {
			case len(bad) > 0 || went:
			case v.Under != "" && had["hid\x00"+p.At]: // said already
			case v.Under != "": // whatever a script's own click does: a visitor's lands on what lies over it
				add("under", 1, p.At, "%s can't be pressed%s: `%s` lies over it", p.At, where, v.Under)
			case v.Opened != "" && v.Closes == "":
				add("stays", 1, p.At, "%s opens `%s` over the page%s, and nothing closes it again: not Escape, not a close button, not a click on it", p.At, v.Opened, where)
				if short("opened", open(width, height)) || short("looked over", eval(ask, &list)) { // the page afresh, and the next one
					return keys, links, false
				}
			case v.Ghost:
				add("ghost", 1, v.Opened, "once `%s`, which %s opens, is closed%s, it goes on lying over the page unseen and takes every click after that: a rule such as display: flex keeps it there even when it's hidden, so give `%s[hidden]` display: none, or pointer-events: none while it's closed", v.Opened, p.At, where, v.Opened)
				if short("opened", open(width, height)) || short("looked over", eval(ask, &list)) {
					return keys, links, false
				}
			case v.Lost != "" && v.Dimmed:
				add("lost", 3, p.At, "%s opens its menu over itself%s (`%s` lies over it), so only a tap on the dimmed page beside it closes it: keep the button above the menu, or put one that closes it inside", p.At, where, v.Lost)
			case v.Lost != "":
				add("lost", 2, p.At, "%s opens its menu over itself%s (`%s` lies over it), and nothing there shows how to close it: keep the button above the menu, or put one that closes it inside", p.At, where, v.Lost)
			case p.Made && !v.Changed && v.Noise == 0 && !v.Drawn && v.Opened == "":
				dead = append(dead, p)
			case v.Still != "":
				add("still", 3, "", "%s goes on saying “%s” once it's open%s: nothing says how to close it", p.At, v.Still, where)
			}
		}
		return keys, links, true
	}
	keys, _, ok := press(walkW, walkH, "", nil)
	if !ok {
		return w
	}
	for i := range min(w.Facts.Forms, 4) {
		if !w.sendForm(ctx, h, i, open, short, func() pageMark { return log.mark() }, broke, storage, func() []string {
			log.mu.Lock()
			defer log.mu.Unlock()
			return append([]string(nil), log.left...)
		}, add) {
			return w
		}
	}
	if w.Facts.Forms > 0 && !w.picks(ctx, h, open, short, add) {
		return w
	}
	if keys == nil {
		keys = []string{}
	}
	if _, links, ok := press(walkPhoneW, walkPhoneH, " on a phone", keys); ok {
		if !through(" on a phone") {
			return w
		}
		w.phoneMenu(func(js string, out any) bool { return !short("looked at", eval(js, out)) }, links, add)
		if len(w.Facts.Nav) > 1 && !had["menu\x00"] && !short("opened", open(walkPhoneW, walkPhoneH)) {
			short("used (its menu was opened further down)", w.menuBelow(ctx, h, add))
		}
	}
	return w
}

// evalAs is eval as a person's own click or key would run it: what needs one (sound, copying) is allowed.
func (h *pageHands) evalAs(ctx context.Context, js string, out any) error {
	res, err := h.call(ctx, "Runtime.evaluate", map[string]any{"expression": js, "returnByValue": true, "awaitPromise": true, "userGesture": true}, 6*time.Second)
	if err != nil {
		return err
	}
	var r struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
		Exception *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(res, &r); err != nil {
		return err
	}
	if r.Exception != nil {
		return fmt.Errorf("%s", r.Exception.Text)
	}
	return json.Unmarshal([]byte(r.Result.Value), out)
}

type addFault func(kind string, rank int, at, format string, args ...any)

// factFaults is what's wrong with what the page holds.
func (w *pageWalk) factFaults(add addFault) {
	f := w.Facts
	if !f.Viewport {
		add("viewport", 1, "", "has no viewport tag, so a phone lays it out about 980 pixels wide and shrinks it: put <meta name=\"viewport\" content=\"width=device-width, initial-scale=1\"> in its head")
	}
	if strings.TrimSpace(f.Title) == "" {
		add("title", 3, "", "has no title")
	}
	for _, b := range f.Broken {
		p, _, _ := strings.Cut(b, "?")
		if slices.ContainsFunc(w.Faults, func(x walkFault) bool { return x.To != "" && path.Base(x.To) == path.Base(p) }) {
			continue // said already: the file isn't there
		}
		add("picture", 1, b, "the picture `%s` doesn't show", b)
	}
	for _, x := range f.Torn {
		add("torn", 2, x, "the tag of %s is broken: a quote is missing or out of place in it, so part of its words were read as something else", x)
	}
	for _, x := range f.Raw {
		add("raw", 2, x.At, "`%s` shows `%s` as words (“%s”)", x.At, x.Found, capRunes(x.Words, 70))
	}
	for _, x := range f.Stretched {
		add("stretched", 2, x.At, "the picture %s (`%s`) is drawn %d%% %s than its shape: give it object-fit: cover, or let one side be auto", x.At, x.Src, x.By, x.Way)
	}
	for _, x := range f.Faint {
		add("faint", 2, x.At, "%s is hard to read: %.1f to 1 against what's behind it at %d px (4.5 is the least for small words)", x.At, x.Ratio, x.Px)
	}
	for _, x := range f.Plain {
		add("plain", 2, x, "%s looks like the browser's own, not the site's: no style reaches it", x)
	}
	for _, x := range f.CutHeads {
		add("head", 2, x, "the heading %s is cut off: it's wider than its box", x)
	}
	if len(f.Blank) > 0 {
		add("blank", 3, strings.Join(f.Blank, ","), "%s with no words and no label: %s", map[bool]string{true: "a link or button", false: "links or buttons"}[len(f.Blank) == 1], strings.Join(f.Blank, ", "))
	}
	if len(f.Dup) > 0 {
		add("dup", 3, strings.Join(f.Dup, ","), "the same id is on more than one element: %s", quoted(f.Dup))
	}
	had := map[string]int{} // rows laid out alike have it alike: said once, with how many
	for _, x := range f.Holes {
		had[x.Kind+x.At]++
	}
	for _, x := range f.Holes {
		n := had[x.Kind+x.At]
		if n == 0 {
			continue
		}
		delete(had, x.Kind+x.At)
		many := ""
		if n > 1 {
			many = fmt.Sprintf(" (in %d of them)", n)
		}
		switch {
		case x.Kind == "gaps":
			add("gaps", 2, x.At+" gaps", "the pictures of `%s`'s grid leave %s among them, the largest %d × %d pixels: let the small ones fill the rows (another order, or grid-auto-flow: dense), or give them all one size", x.At, countOf(x.N, "hole", "holes"), x.Px, x.Of)
		case x.Kind == "empty":
			add("hole", 2, x.At, "the first column of `%s`'s grid, %d pixels wide, stays empty%s: what belongs in it lands in the others", x.At, x.Px, many)
		default:
			add("orphan", 3, x.At+" row", "`%s`'s grid holds %d in rows of %d, so the last one stands alone beside a hole %d pixels wide%s", x.At, x.N, x.Of, x.Px, many)
		}
	}
	if n := len(f.Margins); n > 0 {
		more := ""
		if n > 1 {
			more = fmt.Sprintf(" and %d more", n-1)
		}
		add("margins", 3, "", "%s%s %s the browser's own margins, 40 pixels at each side: give figure a margin of 0 in the style sheet", f.Margins[0], more, map[bool]string{true: "keeps", false: "keep"}[n == 1])
	}
	for _, x := range f.Open {
		add("open", 2, x, "the heading %s isn't closed with its own end tag, so the words after it are set as part of the heading", x)
	}
	for _, x := range f.Beneath {
		add("beneath", 2, x.At, "the shade over the picture in `%s` (its ::before) lies under the picture (`%s`), so the words there have none behind them: give the picture z-index: 0 and the shade z-index: 1, with the words above both", x.At, x.On)
	}
	for _, x := range f.Edges {
		add("edge", 2, x.Key, "the shade of `%s` stops across the picture it lies on, so it shows as a dark box with a hard edge at its %s: let it cover the whole picture, or fade out on every side that isn't the picture's own edge", x.At, andList(x.Sides))
	}
	for _, x := range f.Middle {
		add("middle", 3, x.At, "`%s` is set in the middle, but its box isn't: its words stand %d pixels to the %s of the `%s` above them (margin-inline: auto puts the box in the middle)", x.At, max(x.Px, -x.Px), map[bool]string{true: "left", false: "right"}[x.Px > 0], x.On)
	}
	for _, x := range f.Quote {
		add("quote", 3, x.At, "the closing quotation mark of `%s` stands alone on a line, after the `%s` in it: put the mark on the words' own element", x.At, x.On)
	}
	if f.Ghost != "" {
		add("ghost", 1, f.Ghost, "`%s` lies over the whole page unseen and takes every click: while nothing is open give it display: none, or pointer-events: none", f.Ghost)
	}
	for _, x := range f.Ticks {
		add("tick", 1, x, "ticking %s shows nothing: its own look is taken away (appearance: none), and no style draws the tick", x)
	}
	for _, x := range f.Apart {
		add("apart", 3, x, "the box to tick of %s stands on a line of its own above its words: let them stand side by side (a width of 100%% for every input does this)", x)
	}
	for _, x := range f.Close {
		add("close", 2, x, "the words of %s touch its sides: it has no padding there (a rule for the links around it may take it away)", x)
	}
	for _, x := range f.Same {
		add("same", 2, x.Href, "%d cards that name different things (“%s”) all go to the top of `%s`: send each to its own place there, or choose it there", x.N, strings.Join(x.Words, "”, “"), x.Href)
	}
	for _, x := range f.Uneven {
		way := "in"
		if x.Px < 0 {
			way = "out"
		}
		add("uneven", 3, x.At, "`%s` starts further %s than the `%s` beside it: give them one left edge (a text-indent, made for a title in the middle, does this)", x.At, way, x.On)
	}
	for _, x := range f.Twice {
		add("twice", 3, x.Src, "`%s` shows %d times on this page, cut the same way (`%s`, `%s`): show another picture there, or another part of it (object-position)", x.Src, x.N, x.At, x.On)
	}
	for _, x := range f.Beside {
		add("beside", 3, x.At, "the picture %s is %d pixels tall beside %d pixels of words, with an empty place under it: make it larger, or let the words run under it", x.At, x.Px, x.By)
	}
	for _, x := range f.Tight {
		add("tight", 3, x.At, "%s sticks to the bottom of the `%s` above it, %s between them: give it a margin at the top", x.At, x.Under, countOf(x.Px, "pixel", "pixels"))
	}
}

// walkOver is a line or more of words over something whose colour no style sheet says.
type walkOver struct {
	At    string       `json:"at"`
	Key   string       `json:"key"`
	C     [3]float64   `json:"c"` // their colour
	O     float64      `json:"o"` // and how solid it is
	Px    float64      `json:"px"`
	Bold  bool         `json:"bold"`
	Fixed bool         `json:"fixed"`
	Rects [][4]float64 `json:"rects"` // each line of them on the page: left, top, width, height
	where string       // the window it was looked at in
	low   float64      // the share of what's behind them that they hardly stand out from
	mid   float64      // how much they stand out from half of it, to 1
}

// large says whether words count as large ones, which need less to stand out by.
func (o walkOver) large() bool { return o.Px >= 24 || o.Bold && o.Px >= 18.6 }

const (
	overWindows = 7   // windows of a page photographed for the words over its pictures, at each of two widths
	overLow     = 2.5 // small words standing out less than this, to 1, can't be read
	overLowBig  = 1.7
	overShare   = 0.35 // of what's behind them
)

// wordsOver photographs what's behind the words that lie over a picture, with every word hidden, and
// measures how much each stands out from it.
func (w *pageWalk) wordsOver(ctx context.Context, h *pageHands, eval func(string, any) error, where string, tall int, all *[]walkOver) error {
	var list []walkOver
	if err := eval(walkOverJS, &list); err != nil || len(list) == 0 {
		return err
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Fixed != list[j].Fixed {
			return list[i].Fixed
		}
		return !list[i].Fixed && list[i].Rects[0][1] < list[j].Rects[0][1]
	})
	var none struct{}
	if err := eval(`(() => { const s = document.createElement("style"); s.id = "chimera-no-words"; s.textContent = "*,*::before,*::after{color:transparent!important;-webkit-text-fill-color:transparent!important;caret-color:transparent!important;animation-play-state:paused!important}"; document.head.append(s); return "{}"; })()`, &none); err != nil {
		return err
	}
	const room = 120 // above what's looked at: a bar that stays at the top
	for n, i := 0, 0; i < len(list) && n < overWindows; n++ {
		top := 0.0
		if first := list[i]; !first.Fixed && first.Rects[0][1]+first.Rects[0][3] > float64(tall) {
			top = first.Rects[0][1] - room
		}
		var at struct {
			Y float64 `json:"y"`
		}
		if err := eval(fmt.Sprintf(`(async () => { scrollTo({ top: %.0f, behavior: "instant" }); await window.__chimeraWalk.wait(90); return JSON.stringify({ y: scrollY }); })()`, top), &at); err != nil {
			return err
		}
		res, err := h.call(ctx, "Page.captureScreenshot", map[string]any{"format": "png"}, 0)
		if err != nil {
			return err
		}
		var shot struct {
			Data []byte `json:"data"`
		}
		if json.Unmarshal(res, &shot) != nil {
			break
		}
		img, err := png.Decode(bytes.NewReader(shot.Data))
		if err != nil {
			break
		}
		from := i
		for ; i < len(list); i++ {
			o := list[i]
			y := at.Y
			if o.Fixed {
				y = 0
			}
			last := o.Rects[len(o.Rects)-1]
			if last[1]+last[3]-y > float64(tall) && i > from { // the next window has it
				break
			}
			if o.low, o.mid = standsOut(img, o, y); o.low >= 0 {
				o.where = where
				*all = append(*all, o)
			}
		}
	}
	return eval(`(() => { const s = document.getElementById("chimera-no-words"); if (s) s.remove(); scrollTo({ top: 0, behavior: "instant" }); return "{}"; })()`, &none)
}

// standsOut is how much words stand out from what a picture of the page, scrolled down to y, has behind them:
// the share they hardly stand out from, and how much they do from half of it. low is -1 when none was seen.
func standsOut(img image.Image, o walkOver, y float64) (low, mid float64) {
	lum := func(r, g, b float64) float64 {
		f := func(v float64) float64 {
			if v /= 255; v <= .03928 {
				return v / 12.92
			}
			return math.Pow((v+.055)/1.055, 2.4)
		}
		return .2126*f(r) + .7152*f(g) + .0722*f(b)
	}
	need := overLow
	if o.large() {
		need = overLowBig
	}
	var all []float64
	under := 0
	for _, r := range o.Rects {
		x0, x1, y0, y1 := r[0], r[0]+r[2], r[1]-y+r[3]*.18, r[1]-y+r[3]*.82 // the letters, not the room between lines
		for yy := y0; yy < y1; yy += max(1, (y1-y0)/7) {
			for xx := x0; xx < x1; xx += max(1, r[2]/90) {
				p := image.Pt(int(xx), int(yy))
				if !p.In(img.Bounds()) {
					continue
				}
				cr, cg, cb, _ := img.At(p.X, p.Y).RGBA()
				br, bg, bb := float64(cr>>8), float64(cg>>8), float64(cb>>8)
				a := lum(o.C[0]*o.O+br*(1-o.O), o.C[1]*o.O+bg*(1-o.O), o.C[2]*o.O+bb*(1-o.O)) + .05
				b := lum(br, bg, bb) + .05
				q := max(a, b) / min(a, b)
				all = append(all, q)
				if q < need {
					under++
				}
			}
		}
	}
	if len(all) < 20 {
		return -1, 0
	}
	sort.Float64s(all)
	return float64(under) / float64(len(all)), all[len(all)/2]
}

func overFaults(over []walkOver, add addFault) {
	if os.Getenv("CHIMERA_WALK_OVER") != "" {
		for _, o := range over {
			fmt.Fprintf(os.Stderr, "OVER %.2f %.1f %s %.0fpx %v %s\n", o.low, o.mid, o.where, o.Px, o.Rects[0], o.At)
		}
	}
	for i, o := range over {
		if o.low < overShare {
			continue
		}
		where := o.where
		if slices.ContainsFunc(over[i+1:], func(x walkOver) bool { return x.Key == o.Key && x.where != o.where && x.low >= overShare }) {
			where = "in a wide window and on a phone"
		}
		add("backdrop", 2, o.Key, "%s is hard to read %s: its %.0f px words lie over a picture or a gradient, and stand out from %.0f%% of what's behind them by less than %.1f to 1 (4.5 is the least for small words, 3 for large ones). Give them another colour or place, or darken the picture with a shade that covers all of it or fades out (a box that stops across the picture looks like a mistake), and no more than they need: it's what the page shows",
			o.At, where, o.Px, o.low*100, map[bool]float64{true: overLowBig, false: overLow}[o.large()])
	}
}

func quoted(list []string) string { return "`" + strings.Join(list, "`, `") + "`" }

// widthsIn says at which of the widths looked at something was so: "from 360 to 480 pixels wide", "at 1024 pixels wide".
func widthsIn(ws []int) string {
	sort.Ints(ws)
	if len(ws) == 0 {
		return ""
	}
	if len(ws) == len(walkWidths) {
		return "at every width"
	}
	lo, hi := ws[0], ws[len(ws)-1]
	in := 0
	for _, w := range walkWidths {
		if w >= lo && w <= hi {
			in++
		}
	}
	switch {
	case len(ws) == 1:
		return fmt.Sprintf("in a window %d pixels wide", lo)
	case in == len(ws):
		return fmt.Sprintf("in windows from %d to %d pixels wide", lo, hi)
	}
	var s []string
	for _, w := range ws {
		s = append(s, fmt.Sprint(w))
	}
	return "in windows " + andList(s) + " pixels wide"
}

// layoutFaults puts what was measured at each width together, a fault once.
func layoutFaults(looks []walkLayout, add addFault) {
	sayWhy := func(x walkStick) string {
		s := fmt.Sprintf("%s is %d pixels wide", x.At, x.Px)
		if x.Why != "" {
			s += ": " + x.Why
		}
		return s
	}
	var wide []int
	worst := walkLayout{}
	for _, l := range looks {
		if l.Wide > 2 {
			wide = append(wide, l.W)
			if l.W <= 480 && (worst.W == 0 || worst.W > 480 || l.Wide > worst.Wide) || worst.W == 0 || worst.W > 480 && l.Wide > worst.Wide {
				worst = l
			}
		}
	}
	if len(wide) > 0 {
		var by []string
		for _, x := range worst.By {
			by = append(by, sayWhy(x))
		}
		s := ""
		if len(by) > 0 {
			s = " There, " + strings.Join(by[:min(len(by), 3)], "; ") + "."
		}
		phone := ""
		if wide[0] <= 480 || slices.Min(wide) <= 480 {
			phone = " A phone shows it shrunk or cut, with what's fixed at the right, like a menu button, off its screen."
		}
		add("wide", 1, "", "is wider than the window %s, so it slides sideways (%d pixels too wide at %d).%s%s", widthsIn(wide), worst.Wide, worst.W, s, phone)
	}
	type seen struct {
		ws []int
		x  walkStick
	}
	cut, off, over, hid, buried := map[string]*seen{}, map[string]*seen{}, map[string]*seen{}, map[string]*seen{}, map[string]*seen{}
	lost, crop, both, split, gone := map[string]*seen{}, map[string]*seen{}, map[string]*seen{}, map[string]*seen{}, map[string]*seen{}
	var order [10][]string
	oneLine := map[string]bool{} // labels that fit on one line in a wide window
	for _, l := range looks {
		if l.W == walkW {
			for _, t := range l.Split {
				oneLine[t] = true // no: they take two there as well, so it's how they're made
			}
		}
	}
	put := func(k int, m map[string]*seen, key string, w int, x walkStick) {
		if m[key] == nil {
			m[key] = &seen{x: x}
			order[k] = append(order[k], key)
		}
		if !slices.Contains(m[key].ws, w) {
			m[key].ws = append(m[key].ws, w)
		}
		if x.Past > m[key].x.Past {
			m[key].x = x
		}
	}
	for _, l := range looks {
		for _, x := range l.Cut {
			if x.Past > 6 {
				put(0, cut, x.At, l.W, x)
			}
		}
		for _, x := range l.Off {
			put(1, off, x.At, l.W, walkStick{At: x.At, Past: x.X})
		}
		for _, x := range l.Over {
			put(2, over, x.At+"\x00"+x.On, l.W, walkStick{At: x.At, Why: x.On})
		}
		for _, x := range l.Hid {
			say := fmt.Sprintf("`%s` lies over %s of %s at the top of the page %%s: ", x.By, map[bool]string{true: "all", false: "part"}[x.All], x.At)
			if x.Menu {
				say += "a closed menu has to be out of sight whole (visibility: hidden, or display: none), not only slid up"
			} else {
				say += "it can't be read or pressed there"
			}
			put(3, hid, x.At+"\x00"+x.By, l.W, walkStick{At: x.At, Why: say})
		}
		for _, x := range l.Buried {
			put(4, buried, x.Key, l.W, walkStick{At: x.At, Past: x.By})
		}
		for _, x := range l.Lost {
			put(5, lost, x.Key, l.W, walkStick{At: x.At, Past: x.By})
		}
		for _, x := range l.Crop {
			put(6, crop, x.Key, l.W, walkStick{At: x.At, Past: 100 - x.By})
		}
		for _, x := range l.Both {
			put(7, both, x.At+"\x00"+x.On, l.W, walkStick{At: x.At, Why: x.On})
		}
		for _, x := range l.Gone {
			put(9, gone, x.At, l.W, walkStick{At: x.At})
		}
		for _, x := range l.Split {
			if !oneLine[x] {
				put(8, split, "menu", l.W, walkStick{At: x})
			}
		}
	}
	for _, k := range order[0][:min(len(order[0]), 4)] {
		s := cut[k]
		side := "right"
		if s.x.Left {
			side = "left"
		}
		add("cut", 1, k, "the window's %s edge cuts off %s by %d pixels %s (%s)", side, s.x.At, s.x.Past, widthsIn(s.ws), sayWhy(s.x))
	}
	for _, k := range order[1][:min(len(order[1]), 4)] {
		add("off", 1, k, "%s is off the screen %s, where nobody can press it", off[k].x.At, widthsIn(off[k].ws))
	}
	for _, k := range order[2][:min(len(order[2]), 3)] {
		add("over", 2, k, "%s and %s lie over each other %s", over[k].x.At, over[k].x.Why, widthsIn(over[k].ws))
	}
	for _, k := range order[3][:min(len(order[3]), 3)] {
		add("hid", 1, hid[k].x.At, hid[k].x.Why, widthsIn(hid[k].ws))
	}
	for _, k := range order[4][:min(len(order[4]), 3)] {
		x := buried[k].x
		add("buried", 1, k, "%s hides %d%% of the picture it's laid over %s: put it under the picture, or keep it to a line or two along its edge", x.At, x.Past, widthsIn(buried[k].ws))
	}
	for _, k := range order[5][:min(len(order[5]), 3)] {
		x := lost[k].x
		add("past", 1, k, "the end of %s is cut off %s: it runs %d pixels past the edge of what shows it. Let it be smaller there (clamp() with vw), or break onto another line", x.At, widthsIn(lost[k].ws), x.Past)
	}
	for _, k := range order[9][:min(len(order[9]), 3)] {
		x := gone[k].x
		add("gone", 1, k, "nothing of the words in %s is to be seen %s: what's above them fills the box, and it shows nothing beyond its own edge. Give the picture a height or a shape of its own (its wrapper display: block), or let the box grow", x.At, widthsIn(gone[k].ws))
	}
	for _, k := range order[6][:min(len(order[6]), 2)] {
		x := crop[k].x
		add("crop", 2, k, "the upright picture %s is cut to a strip of its middle %s, %d%% of it: whoever is in it loses their head. Give its box an upright shape there (aspect-ratio), or set object-position to where the face is (50%% 15%%, say)", x.At, widthsIn(crop[k].ws), 100-x.Past)
	}
	for _, k := range order[7][:min(len(order[7]), 2)] {
		add("both", 1, k, "%s and %s are written over each other %s", both[k].x.At, both[k].x.Why, widthsIn(both[k].ws))
	}
	if s := split["menu"]; s != nil {
		add("split", 3, "menu", "the menu's “%s” breaks onto two lines %s: its labels don't fit in a row there, so let the small screens' menu begin sooner, or keep each on one line (white-space: nowrap) with less room between them", s.x.At, widthsIn(s.ws))
	}
	for _, l := range looks {
		if l.W != walkPhoneW {
			continue
		}
		for _, x := range l.Narrow {
			add("narrow", 2, x.Key, "on a phone `%s` keeps its columns side by side, so %s has only %d pixels for its words: let them go one under the other there", x.Key, x.At, x.By)
		}
	}
	for _, l := range looks {
		if l.W == walkPhoneW && len(l.Small) > 0 {
			var s []string
			for _, x := range l.Small {
				s = append(s, x.At+" "+x.Px)
			}
			add("small", 3, "", "on a phone some of what's pressed is very small: %s pixels (24 or more is easy to hit)", strings.Join(s, ", "))
		}
	}
}

var (
	formThanksRe  = regexp.MustCompile(`(?i)\b(thank|thanks|success|received|reserved|confirmed|subscribed|signed up|you're in|you are in|welcome|sent|done|accepted|recorded|noted|on the list|we'll be in touch|see you)`)
	formRefusalRe = regexp.MustCompile(`(?i)\b(please|required|enter|choose|select|invalid|must|missing|not a valid|needs?|can't be|cannot|error|fill|check)\b`)
	formRefusesRe = regexp.MustCompile(`(?i)\b(please|required|invalid|missing|not a valid|can't be|error)\b`) // whatever's said around it
)

// refusal says whether what a form said, its lines apart by " / ", turns the answer away: a line that says so
// outright, or a short one with a word of asking. A long one may thank in a story's words ("the ferry must pass
// you twice").
func refusal(said string) bool {
	if formThanksRe.MatchString(said) {
		return false
	}
	for _, l := range strings.Split(said, " / ") {
		if formRefusesRe.MatchString(l) || len([]rune(l)) <= 60 && formRefusalRe.MatchString(l) {
			return true
		}
	}
	return false
}

// sendForm sends form i empty, filled in, and filled in but for its tick, each on the page opened afresh.
func (w *pageWalk) sendForm(ctx context.Context, h *pageHands, i int, open func(int, int) error, short func(string, error) bool, mark func() pageMark,
	broke func(pageMark) []string, storage func(string) string, left func() []string, add addFault) bool {
	broken, ticks, took := "", 0, "" // took: what it says once it's taken
	what := func(v walkForm) string {
		if v.First != "" && !strings.Contains(v.At, "#") {
			return v.At + " (with " + v.First + ")"
		}
		return v.At
	}
	for _, pass := range []string{"empty", "filled in", "without its tick"} {
		fill, untick := pass != "empty", pass == "without its tick"
		if untick && ticks == 0 {
			break
		}
		if short("opened", open(walkW, walkH)) {
			return false
		}
		m := mark()
		var v walkForm
		if short("used (a form was sent)", h.evalAs(ctx, walkFormJS+"("+jsArg(map[string]any{"i": i, "fill": fill, "untick": untick})+")", &v)) {
			return false
		}
		if untick {
			turned := v.Said != took && !formThanksRe.MatchString(v.Said) // without its tick it isn't taken
			if v.Wrong != nil && turned {
				add("wrong", 2, v.At, "with only its box to tick left empty, the form %s says why under another field: “%s” comes under %s. Put it beside the box", what(v), v.Wrong.At, v.Wrong.On)
			}
			if v.Forced != "" && turned {
				add("forced", 3, v.At, "the form %s isn't sent unless the visitor signs up too (“%s”): let that box be theirs to tick or not", what(v), v.Forced)
			}
			// It isn't sent, and nothing says why: not the browser, which says it for a field of its own kind that it can
			// show, and not the page.
			if !v.Gone && v.Fields > 0 && len(broke(m)) == 0 && mark().unheard == m.unheard && mark().madeUp == m.madeUp && v.Refused == 0 && !v.Taken && v.Said == "" && !v.Marked && len(v.Bad) == 0 && len(left()) == 0 {
				add("mute", 2, v.At, "the form %s says nothing when only its box to tick is left empty: it isn't sent, and nothing shows why, so its button seems broken. Say it beside the box", what(v))
			}
			break
		}
		ticks = v.Ticks
		if v.Gone || v.Fields == 0 {
			return true
		}
		if !fill {
			w.Forms++
		} else {
			took = v.Said
		}
		what, how := what(v), pass
		bad := broke(m)
		now := mark()
		again := now.exceptions > m.exceptions || now.errors > m.errors // it broke, if only as it did before
		switch {
		case len(bad) > 0:
			broken = capRunes(storage(bad[0]), 240)
			add("form", 1, v.At+how, "sending the form %s %s breaks: %s", what, how, broken)
			continue
		case again && broken != "": // empty, and now filled in
			w.Faults[slices.IndexFunc(w.Faults, func(f walkFault) bool { return f.Kind == "form" && f.At == v.At+"empty" })].Say = fmt.Sprintf("the form %s breaks every time it's sent, filled in too: %s", what, broken)
			continue
		case again:
			continue
		}
		unheard := now.unheard > m.unheard || now.madeUp > m.madeUp // what it says or doesn't may be for want of its server's answer
		leaves := slices.ContainsFunc(left(), func(s string) bool {
			return strings.HasPrefix(s, "sending") || strings.HasPrefix(s, "going") || s == "reloading"
		})
		if !fill {
			if v.Refused == 0 && !leaves && v.Changed && len(v.Bad) == 0 && formThanksRe.MatchString(v.Said) && !formRefusalRe.MatchString(v.Said) {
				add("emptyok", 2, v.At, "the form %s takes an empty answer: sent with nothing in it, it says “%s”", what, capRunes(v.Said, 90))
			} else if v.Refused == 0 && !leaves && v.Said != "" && v.Gaps > 1 && v.Shown == 0 && len(v.Bad) == 0 {
				add("unmarked", 3, v.At, "sent with nothing in it, the form %s says so in one place (“%s”), and none of the %d fields it needs shows that it's one of them: mark each (a red edge, aria-invalid) with its words beside it", what, capRunes(v.Said, 70), v.Gaps)
			}
			continue
		}
		if v.Trap != "" {
			add("trap", 2, v.Trap, "%s, a trap for spam, shows to visitors: hide it from them", v.Trap)
		}
		switch {
		case v.Off:
			add("formoff", 1, v.At, "the form %s can't be sent: %s stays switched off with everything filled in", what, firstOf(v.Button, "its button"))
		case len(v.Bad) > 0 && (v.Refused > 0 || !formThanksRe.MatchString(v.Said)):
			add("refuses", 2, v.At, "the form %s refuses ordinary answers: %s", what, strings.Join(v.Bad, "; "))
		case v.Changed || v.Said != "":
			if !v.Taken && !unheard && refusal(v.Said) {
				add("refuses", 2, v.At, "the form %s, filled in with ordinary answers, says “%s”", what, capRunes(v.Said, 120))
			} else if leaves {
				add("formgoes", 2, v.At, "sending the form %s takes the visitor off the page: nothing on this site takes it, so stop it (preventDefault) and say it worked", what)
			}
		case leaves:
			add("formgoes", 2, v.At, "sending the form %s only loads a page again: nothing tells the visitor it worked", what)
		case v.Button != "" && !unheard: // with none, its fields may do their work as they're filled in
			add("formdead", 1, v.At, "the form %s does nothing when it's sent filled in: no message, no change", what)
		}
	}
	return true
}

// picks presses the buttons that each say which one, over a form that asks which one.
func (w *pageWalk) picks(ctx context.Context, h *pageHands, open func(int, int) error, short func(string, error) bool, add addFault) bool {
	if short("opened", open(walkW, walkH)) {
		return false
	}
	var v struct {
		At    string   `json:"at"`
		Names []string `json:"names"`
		N     int      `json:"n"`
	}
	if short("used (its choices were pressed)", h.evalAs(ctx, walkPicksJS, &v)) {
		return false
	}
	if v.N > 0 {
		add("asks", 2, v.At, "the buttons in the cards of “%s” (%s, say) go to the form, which then asks which one all over again: have each choose its own there", strings.Join(v.Names, "”, “"), v.At)
	}
	return true
}

// phoneMenu says when a phone shows none of the menu's links and nothing on it brings them out.
func (w *pageWalk) phoneMenu(eval func(string, any) bool, links int, add addFault) {
	if len(w.Facts.Nav) < 2 || links > 0 {
		return
	}
	var v struct {
		Shown int `json:"shown"`
	}
	js := `(() => { const K = window.__chimeraWalk, m = document.querySelector("header nav") || document.querySelector("nav") || document.querySelector("header");
  const seen = m ? [...m.querySelectorAll("a[href]")].filter((a) => { const r = a.getBoundingClientRect(); return K.shows(a) && K.opacity(a) > .1 && r.right > 4 && r.left < innerWidth - 4; }).length : 0;
  return JSON.stringify({ shown: seen }); })()`
	if eval(js, &v) && v.Shown == 0 {
		add("menu", 1, "", "on a phone none of its menu's %d links show, and nothing pressed there brings them out", len(w.Facts.Nav))
	}
}

// linkFaults follows the page's links: to files of the folder, and to places on its pages.
func (w *pageWalk) linkFaults(folder string, all []pageWalk) (out []walkFault) {
	had := map[string]bool{}
	add := func(at, format string, args ...any) {
		if !had[at] {
			had[at] = true
			out = append(out, walkFault{Page: w.Rel, Kind: "link", At: at, Rank: 1, Say: fmt.Sprintf(format, args...)})
		}
	}
	on := func(rel, id string) (there, known bool) {
		for _, p := range all {
			if p.Rel == rel {
				return len(p.Facts.IDs) == 0 && p.Why != "" || slices.Contains(p.Facts.IDs, id) || slices.Contains(p.Facts.Routes, id) || rel != w.Rel && len(p.Facts.Routes) > 0, true
			}
		}
		return false, false
	}
	for _, l := range w.Facts.Links {
		if l.Href == nil {
			continue
		}
		href := strings.TrimSpace(*l.Href)
		w.Links++
		if href == "" || href == "#" || strings.HasPrefix(href, "javascript:") || strings.HasPrefix(href, "//") {
			continue
		}
		u, err := url.Parse(href)
		if err != nil || u.Scheme != "" {
			continue
		}
		if u.Path == "" {
			if u.Fragment != "" && u.Fragment != "top" && !strings.HasPrefix(u.Fragment, "/") && !strings.HasPrefix(u.Fragment, "!") { // #/intro is a place its script knows
				if there, known := on(w.Rel, u.Fragment); known && !there {
					add(href, "%s goes to `%s`, and nothing on the page has that id", l.At, href)
				}
			}
			continue
		}
		if strings.HasPrefix(u.Path, "/") {
			add(href, "%s goes to `%s`: a path from the site's root, which doesn't work from a folder or in the chat (write it from this page)", l.At, href)
			continue
		}
		to := path.Join(path.Dir(w.Rel), u.Path)
		if strings.HasSuffix(u.Path, "/") {
			to = path.Join(to, "index.html")
		}
		full, err := insideFolder(folder, to)
		if err == nil {
			var st os.FileInfo
			if st, err = os.Stat(full); err == nil && st.IsDir() {
				err = os.ErrNotExist
			}
		}
		if err == nil && to != w.Rel && toTopRe.MatchString(l.T) && u.Fragment == "" {
			out = append(out, walkFault{Page: w.Rel, Kind: "totop", Rank: 3, Say: fmt.Sprintf("%s leaves the page for `%s`: send it to this page's own top (`#top`)", l.At, href)})
		}
		if err != nil {
			n := len(out)
			add(href, "%s goes to `%s`, which isn't there", l.At, href)
			if len(out) > n {
				out[n].To = to
			}
			continue
		}
		if u.Fragment != "" && u.Fragment != "top" && !strings.HasPrefix(u.Fragment, "/") && !strings.HasPrefix(u.Fragment, "!") {
			if there, known := on(to, u.Fragment); known && !there {
				add(href, "%s goes to `%s`, and nothing on `%s` has the id `%s`", l.At, href, to, u.Fragment)
			}
		}
	}
	return out
}

var (
	styleTagRe    = regexp.MustCompile(`(?is)<style[^>]*>(.*?)</style>`)
	scriptTagRe   = regexp.MustCompile(`(?is)<script([^>]*)>(.*?)</script>`)
	linkTagRe     = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	hrefAttrRe    = regexp.MustCompile(`(?is)\bhref\s*=\s*["']?([^"'\s>]+)`)
	srcAttrRe     = regexp.MustCompile(`(?is)\bsrc\s*=\s*["']?([^"'\s>]+)`)
	cssCommentRe  = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssClassRe    = regexp.MustCompile(`\.(-?[_a-zA-Z][\w-]*)`)
	fontsSheetRe  = regexp.MustCompile(`(?i)fonts\.(googleapis|bunny|gstatic)|typekit|fontshare`)
	plainClassRe  = regexp.MustCompile(`^-?[_a-zA-Z][\w-]*$`)
	importSheetRe = regexp.MustCompile(`(?i)@import\s+(?:url\()?["']?([^"')\s;]+)`)
)

// classFaults are classes the page's elements have that no style sheet has a rule for and no script knows: a
// page written against a style sheet by name (one another computer wrote, say) shows those parts unstyled.
func (w *pageWalk) classFaults(folder string) []walkFault {
	read := func(from, ref string) (string, string, bool) { // its text, its path; false when it's not the folder's
		u, err := url.Parse(ref)
		if err != nil || u.Scheme != "" || u.Host != "" || u.Path == "" {
			return "", "", false
		}
		rel := path.Join(path.Dir(from), u.Path)
		b, _ := readInside(folder, rel)
		return string(b), rel, true
	}
	html, _, _ := read(w.Rel, path.Base(w.Rel))
	if html == "" || strings.Contains(html, "tailwind") {
		return nil
	}
	var css, js strings.Builder
	sheet := func(from, ref string) bool { // false: a style sheet of someone else's, whose classes aren't known here
		for n := 0; n < 4; n++ {
			text, rel, own := read(from, ref)
			if !own {
				return fontsSheetRe.MatchString(ref)
			}
			css.WriteString(text + "\n")
			m := importSheetRe.FindStringSubmatch(text)
			if m == nil {
				return true
			}
			from, ref = rel, m[1]
		}
		return true
	}
	for _, t := range linkTagRe.FindAllString(html, -1) {
		if m := hrefAttrRe.FindStringSubmatch(t); m != nil && strings.Contains(strings.ToLower(t), "stylesheet") && !sheet(w.Rel, m[1]) {
			return nil
		}
	}
	for _, m := range styleTagRe.FindAllStringSubmatch(html, -1) {
		css.WriteString(m[1] + "\n")
	}
	for _, m := range scriptTagRe.FindAllStringSubmatch(html, -1) {
		js.WriteString(m[2] + "\n")
		if s := srcAttrRe.FindStringSubmatch(m[1]); s != nil {
			text, _, own := read(w.Rel, s[1])
			if !own {
				return nil // a library's may be its own
			}
			js.WriteString(text + "\n")
		}
	}
	known := map[string]bool{}
	for _, m := range cssClassRe.FindAllStringSubmatch(cssCommentRe.ReplaceAllString(css.String(), " "), -1) {
		known[m[1]] = true
	}
	if len(known) == 0 {
		return nil
	}
	scripts := js.String()
	type use struct {
		name, at string
		n        int
	}
	var none []use
	for c, u := range w.Facts.Classes {
		if !known[c] && (u.N > 1 || u.Row) && plainClassRe.MatchString(c) && !strings.Contains(scripts, c) {
			none = append(none, use{c, u.At, u.N})
		}
	}
	if len(none) == 0 {
		return nil
	}
	sort.Slice(none, func(i, j int) bool {
		if none[i].n != none[j].n {
			return none[i].n > none[j].n
		}
		return none[i].name < none[j].name
	})
	var said []string
	for _, u := range none[:min(len(none), 7)] {
		said = append(said, fmt.Sprintf("`%s` (%d)", u.name, u.n))
	}
	more := ""
	if n := len(none) - len(said); n > 0 {
		more = fmt.Sprintf(" and %d more", n)
	}
	return []walkFault{{Page: w.Rel, Kind: "class", At: strings.Join(said, ","), Rank: 3,
		Say: fmt.Sprintf("no style sheet has a rule for %s, on so many elements here that nothing else draws: %s%s", map[bool]string{true: "a class", false: "these classes"}[len(none) == 1], strings.Join(said, ", "), more)}}
}

// landFaults says which pages have places that links go to and that land under the bar kept at the top.
func landFaults(all []pageWalk) (out []walkFault) {
	for _, p := range all {
		var ids []string
		for _, w := range all {
			for _, l := range w.Facts.Links {
				if l.Href == nil {
					continue
				}
				u, err := url.Parse(strings.TrimSpace(*l.Href))
				if err != nil || u.Scheme != "" || u.Fragment == "" || u.Path == "" && w.Rel != p.Rel || u.Path != "" && path.Join(path.Dir(w.Rel), u.Path) != p.Rel {
					continue
				}
				if p.Facts.Landing[u.Fragment] > 0 && !slices.Contains(ids, u.Fragment) {
					ids = append(ids, u.Fragment)
				}
			}
		}
		if len(ids) > 0 { // said without their names: one rule cures it on every page
			sort.Strings(ids)
			out = append(out, walkFault{Page: p.Rel, Kind: "lands", At: "#" + strings.Join(ids, ",#"), Rank: 2,
				Say: fmt.Sprintf("a link to a place on it lands with the place's first line under the bar that stays at the top of the window: give html a scroll-padding-top of %d pixels", p.Facts.Bar+16)})
		}
	}
	return out
}

// partFaults is links that name a part of a page, word for word, and land well over a window's height away from it:
// "News & devlogs" in a footer, going to the top of index.html (as "Home" beside it does) or to a place up there.
func partFaults(all []pageWalk) (out []walkFault) {
	said := map[string]bool{}
	for _, w := range all {
		top := map[string][]string{} // the pages its links go to the top of, and the words of those links
		type goes struct{ to, part, words string }
		var links []goes
		for _, l := range w.Facts.Links {
			if l.Href == nil || l.Own || l.T == "" {
				continue
			}
			u, err := url.Parse(strings.TrimSpace(*l.Href))
			if err != nil || u.Scheme != "" || u.RawQuery != "" || u.Path == "" && u.Fragment == "" {
				continue
			}
			to, t := w.Rel, strings.ToLower(l.T)
			if u.Path != "" {
				to = path.Join(path.Dir(w.Rel), u.Path)
			}
			if u.Fragment == "" && !slices.Contains(top[to], t) {
				top[to] = append(top[to], t)
			}
			links = append(links, goes{to, u.Fragment, t})
		}
		for _, p := range all {
			far, names, most, order := map[string]int{}, map[string][]string{}, map[string]int{}, []string{} // by where they go
			for _, l := range links {
				y, known := 0, l.part == "" && len(top[p.Rel]) > 1 // one link alone to a page: its words may be the page's name
				if l.part != "" {
					y, known = p.Facts.Place[l.part], p.Facts.Place != nil
				}
				if l.to != p.Rel || !known || said[p.Rel+l.words] {
					continue
				}
				near, name := -1, ""
				for _, h := range p.Facts.Parts {
					if strings.ToLower(h.T) == l.words && (near < 0 || max(h.Y-y, y-h.Y) < near) {
						near, name = max(h.Y-y, y-h.Y), h.T
					}
				}
				if near > 1000 {
					said[p.Rel+l.words] = true
					href := p.Rel + map[bool]string{true: "#" + l.part}[l.part != ""]
					if far[href]++; far[href] == 1 {
						order = append(order, href)
					}
					names[href], most[href] = append(names[href], "“"+name+"”"), max(most[href], near)
				}
			}
			for _, href := range order {
				say := fmt.Sprintf("the link %s goes to `%s`, and the part of that name is %d pixels away from there: give that part an id, and put it in the link", names[href][0], href, most[href])
				if n := far[href]; n > 1 {
					say = fmt.Sprintf("%d links (%s) go to `%s`, and the parts of those names are up to %d pixels away from there: give each part an id, and put it in its link", n, strings.Join(names[href][:min(n, 3)], ", "), href, most[href])
				}
				out = append(out, walkFault{Page: w.Rel, Kind: "part", At: href, Rank: 2, Say: say})
			}
		}
	}
	return out
}

// betweenPages is what's wrong between a site's pages: a menu that isn't the same on each, a page nothing leads to.
func betweenPages(all []pageWalk) (out []walkFault) {
	if len(all) < 3 {
		return nil
	}
	menu := func(w pageWalk) (list []string) { // the files its menu goes to
		for _, n := range w.Facts.Nav {
			u, err := url.Parse(strings.TrimSpace(n[1]))
			if err != nil || u.Scheme != "" || u.Path == "" {
				continue
			}
			if to := path.Join(path.Dir(w.Rel), u.Path); !slices.Contains(list, to) {
				list = append(list, to)
			}
		}
		return list
	}
	times, menus := map[string]int{}, map[string][]string{}
	with := 0
	for _, w := range all {
		m := menu(w)
		if len(m) == 0 {
			continue
		}
		with++
		menus[w.Rel] = m
		for _, to := range m {
			times[to]++
		}
	}
	for _, w := range all {
		m, ok := menus[w.Rel]
		if !ok || with < 3 {
			continue
		}
		var lacks []string
		for to, n := range times {
			if to != w.Rel && !slices.Contains(m, to) && n*2 > with {
				lacks = append(lacks, "`"+to+"`")
			}
		}
		if len(lacks) > 0 {
			sort.Strings(lacks)
			out = append(out, walkFault{Page: w.Rel, Kind: "nav", At: strings.Join(lacks, ","), Rank: 2, Say: "its menu isn't the other pages': it lacks " + andList(lacks)})
		}
	}
	for _, w := range all {
		if path.Base(w.Rel) == "index.html" || w.Why != "" && len(w.Facts.Links) == 0 {
			continue
		}
		led := false
		for _, o := range all {
			for _, l := range o.Facts.Links {
				if o.Rel == w.Rel || l.Href == nil {
					continue
				}
				if u, err := url.Parse(strings.TrimSpace(*l.Href)); err == nil && u.Scheme == "" && u.Path != "" && path.Join(path.Dir(o.Rel), u.Path) == w.Rel {
					led = true
				}
			}
		}
		if !led {
			out = append(out, walkFault{Page: w.Rel, Kind: "alone", At: "", Rank: 2, Say: "no other page links to it"})
		}
	}
	return out
}

// told is the walk as a model hears of it.
func (s siteWalk) told() string {
	var b strings.Builder
	if s.Why != "" {
		return "Nothing was walked through: " + s.Why + "."
	}
	fmt.Fprintf(&b, "Walked through %s as a visitor would, in a hidden Chrome (%.0f s): scrolled each one through, looked at it at %d widths from %d to %d pixels, followed its links (%d in all), pressed %s and sent %s, empty and filled in.\n",
		countOf(len(s.Pages), "page", "pages"), s.Secs, len(walkWidths), walkWidths[len(walkWidths)-1], walkWidths[0], s.Links, countOf(s.Pressed, "button or the like", "buttons and the like"), countOf(s.Forms, "form", "forms"))
	for _, x := range s.Short {
		b.WriteString(x + ".\n")
	}
	if s.More > 0 {
		fmt.Fprintf(&b, "%s more %s left out: name them in paths to walk through them.\n", countOf(s.More, "page", "pages"), map[bool]string{true: "was", false: "were"}[s.More == 1])
	}
	list := s.joined()
	if len(list) == 0 {
		b.WriteString("Nothing was wrong with what can be measured.")
		return b.String()
	}
	fmt.Fprintf(&b, "%s to fix, the worst first:\n", countOf(len(list), "thing", "things"))
	for i, f := range list {
		if i == walkToldMax {
			fmt.Fprintf(&b, "…and %d more, smaller ones.\n", len(list)-walkToldMax)
			break
		}
		fmt.Fprintf(&b, "%d. %s\n", i+1, f)
	}
	return strings.TrimRight(b.String(), "\n")
}

// joined is the walk's faults as sentences, one that several pages share said once.
func (s siteWalk) joined() []string {
	type said struct {
		f     walkFault
		pages []string
	}
	var list []*said
	at := map[string]*said{}
	for _, f := range s.Faults {
		k := f.Kind + "\x00" + f.Say
		if x := at[k]; x != nil {
			if !slices.Contains(x.pages, f.Page) {
				x.pages = append(x.pages, f.Page)
			}
			continue
		}
		at[k] = &said{f, []string{f.Page}}
		list = append(list, at[k])
	}
	var out []string
	for _, x := range list {
		where := "`" + x.pages[0] + "`"
		switch n := len(x.pages); {
		case n == len(s.Pages) && n > 2:
			where = "Every page"
		case n > 3:
			where = fmt.Sprintf("%s and %d more pages", quoted(x.pages[:3]), n-3)
		case n > 1:
			where = quoted(x.pages)
		}
		out = append(out, where+": "+x.f.Say)
	}
	return out
}

// runWalkSiteCLI walks through a folder's pages, or one page, from a terminal: chimera --walk-site <folder|page>.
func runWalkSiteCLI(target string) int {
	st, err := os.Stat(target)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	folder, err := filepath.Abs(target)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	var pages []string
	if st.IsDir() {
		pages = sitePages(folder)
	} else {
		pages, folder = []string{filepath.Base(folder)}, filepath.Dir(folder)
	}
	s := walkSite(context.Background(), folder, pages, false, nil)
	switch {
	case os.Getenv("CHIMERA_WALK_JSON") != "":
		b, _ := json.MarshalIndent(s, "", " ")
		fmt.Println(string(b))
	case os.Getenv("CHIMERA_WALK_WORDS") != "": // what a reader is given (proofread.go)
		words, _ := s.reading()
		fmt.Println(words)
	default:
		fmt.Println(s.told())
		if wants := s.wantsPictures(); wants != "" {
			fmt.Println("Pictures the site could do with: " + wants + ".")
		}
	}
	if s.Why != "" {
		return 2
	}
	return min(len(s.Faults), 1)
}
