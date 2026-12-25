package main

// check_page in tool set 7 (Dec 9): it says how tall the page is, and its screenshot can be of
// any part of it. Until then check_page saw only the window at a page's top, 1280 × 800: on
// Dec 8, in a test chat, Qwen3.8 Flash Next rebuilt a long one-page site and spent about 25
// minutes writing a script that made copies of its page shifted upward, so the lower parts would
// show. Now scroll_to scrolls to a CSS selector or a number of pixels before the screenshot, a
// #id on the page's path scrolls to that element (and the page is opened with it, as a link to
// it would open it), and full_page takes as much of the page as fits in one picture. An element
// goes to the top of the window, as a link takes it there, unless a header fixed (or sticky) to the
// top of the window would cover its top: then it goes just below the header, and the model is told
// how much a link would leave covered. A window is shot once the page has settled where it was
// scrolled to (pageScrollSettle), so what comes in as it's scrolled into view (a section fading
// in, a lazy picture) shows, as it would to the person.
//
// full_page scrolls the page down a window at a time and puts the windows together, as the person
// sees them scrolling, rather than asking Chrome for the whole page at once (captureBeyondViewport):
// tried on Dec 9, Chrome then drew a header fixed to the window only where the page was scrolled
// to, left blank the sections that fade in as they're scrolled to, and loaded no lazy picture
// below the first window. Each later window overlaps the one before it by pageFullOverlap pixels
// and is drawn from pageFullCut pixels down, so a header fixed to the top of the window shows
// once, at the top, and where windows meet the picture comes from the window that had it well
// inside it. Only a page that scrolls itself is put together so: one whose window stays put while
// an element inside it scrolls gets its window's screenshot.
//
// The older sets' check_page reads its arguments, looks and answers as before (checkPage takes
// this file's ways only for set 7), so their chats send what they always sent.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	pageScrollSettle = 700 * time.Millisecond // after a scroll, before its screenshot
	pageFullMax      = 3200                   // pixels of a page full_page takes, from where it's scrolled to
	pageFullOverlap  = 200                    // pixels full_page's windows overlap by
	pageFullCut      = 100                    // a later window is drawn from this far down it (under a header fixed to the top)
	pageFullTokens   = 1000                   // full_page's copy for a model, at most: half size for all of pageFullMax
	pageViewTextMax  = 200                    // characters of the text in a screenshot given back
)

// pageScrollJS measures the page and scrolls it as asked ({sel, id, y, hasY}): to the first
// element a selector matches (else to the element with that id, for a bare word), to the
// element a #id names, or y pixels down. It finds what scrolls: the page, else the biggest
// element in it that scrolls on its own and fills much of the window (kept for the calls after
// as window.__chimeraScroller). An element goes to the top of the window as a link to it would
// take it there (its scroll-margin and the page's scroll-padding kept).
const pageScrollJS = `((a) => {
  const se = document.scrollingElement || document.documentElement, vw = innerWidth, vh = innerHeight;
  let sc = null;
  if (se.scrollHeight <= vh + 1 && document.body) {
    let area = 0;
    for (const el of document.body.querySelectorAll("*")) {
      if (el.scrollHeight <= el.clientHeight + 1 || el.clientHeight < 100) continue;
      const oy = getComputedStyle(el).overflowY;
      if (oy !== "auto" && oy !== "scroll" && oy !== "overlay") continue;
      const r = el.getBoundingClientRect();
      const s = Math.max(0, Math.min(r.right, vw) - Math.max(r.left, 0)) * Math.max(0, Math.min(r.bottom, vh) - Math.max(r.top, 0));
      if (s > area) { sc = el; area = s; }
    }
    if (sc && area < vw * vh * 0.4) sc = null;
  }
  try { Object.defineProperty(window, "__chimeraScroller", { value: sc, configurable: true }); } catch (e) {}
  const name = (el) => {
    const t = el.tagName.toLowerCase();
    if (el.id) return t + "#" + el.id;
    const c = typeof el.className === "string" ? el.className.trim() : "";
    return c ? t + "." + c.split(/\s+/).slice(0, 2).join(".") : t;
  };
  // Something fixed or sticky to the top of the window over an element's top (a header), if any.
  const topBar = (el) => {
    const r = el.getBoundingClientRect();
    const e = document.elementFromPoint(Math.min(Math.max(r.left + 8, 0), vw - 1), Math.min(Math.max(r.top, 0) + 1, vh - 1));
    if (!e || e === el || el.contains(e) || e.contains(el)) return null;
    for (let p = e; p && p !== document.body && p !== document.documentElement; p = p.parentElement) {
      const pos = getComputedStyle(p).position;
      if (pos === "fixed" || pos === "sticky") {
        const b = p.getBoundingClientRect();
        return b.top <= 1 && b.bottom > r.top + 1 && b.height < vh / 2 ? p : null;
      }
    }
    return null;
  };
  const ox = (el) => el ? getComputedStyle(el).overflowX : "";
  const out = { height: Math.round(sc ? sc.scrollHeight : se.scrollHeight), width: Math.round(se.scrollWidth), view: Math.round(sc ? sc.clientHeight : vh), vw,
    inner: sc ? name(sc) : "", sideways: se.scrollWidth > vw + 1 && !/hidden|clip/.test(ox(document.documentElement) + " " + ox(document.body)) };
  let el = null;
  if (a.sel) {
    try { el = document.querySelector(a.sel); out.count = document.querySelectorAll(a.sel).length; } catch (e) { out.badSel = String((e && e.message) || e); }
    if (!el && !out.badSel && /^[A-Za-z][\w-]*$/.test(a.sel)) { el = document.getElementById(a.sel); out.byId = !!el; }
  } else if (a.id) {
    el = document.getElementById(a.id) || document.getElementsByName(a.id)[0] || null;
  }
  if ((a.sel || a.id) && !el && !out.badSel) {
    out.missing = true;
    out.ids = [...new Set([...document.querySelectorAll("[id]")].map((x) => x.id).filter(Boolean))].slice(0, 30);
  }
  if (el) {
    out.el = name(el);
    out.elH = Math.round(el.getBoundingClientRect().height);
    if (!el.getClientRects().length) out.hidden = true;
    else {
      el.scrollIntoView({ block: "start", inline: "nearest", behavior: "instant" });
      const bar = topBar(el);
      if (bar) { // it goes just below the header, which a link would leave over its top
        const over = bar.getBoundingClientRect().bottom - el.getBoundingClientRect().top;
        out.bar = name(bar);
        out.barOver = Math.round(over);
        (sc || window).scrollBy({ top: -over, left: 0, behavior: "instant" });
        out.barStill = Math.max(0, Math.round(bar.getBoundingClientRect().bottom - el.getBoundingClientRect().top));
      }
    }
  } else if (a.hasY) {
    (sc || window).scrollTo({ top: a.y, left: 0, behavior: "instant" });
  }
  out.y = Math.round(sc ? sc.scrollTop : scrollY);
  out.max = Math.max(0, out.height - out.view);
  if (el && !out.hidden) out.elTop = Math.round(el.getBoundingClientRect().top - (sc ? sc.getBoundingClientRect().top : 0));
  return JSON.stringify(out);
})`

// pageWindowToJS scrolls the page itself y pixels down, as full_page goes a window at a time,
// and says where it got to.
const pageWindowToJS = `((y) => { window.scrollTo({ top: y, left: 0, behavior: "instant" }); return Math.round(scrollY); })`

// pageSnapOffJS keeps the page from snapping to its sections while full_page puts it together,
// so each window goes where it's sent.
const pageSnapOffJS = `(() => { for (const el of [document.documentElement, document.body]) if (el) el.style.setProperty("scroll-snap-type", "none", "important"); return true; })()`

// pageViewTextJS is the text a screenshot shows ({from, to, page, max}): that of the window, or,
// with page, of from to to pixels down the page. Text that's hidden, or see-through (a section
// still to fade in), isn't counted.
const pageViewTextJS = `((a) => {
  const sc = window.__chimeraScroller || null;
  const off = a.page ? (sc ? sc.scrollTop - sc.getBoundingClientRect().top : scrollY) : 0;
  const from = a.page ? a.from : 0, to = a.page ? a.to : innerHeight, vw = innerWidth;
  const root = document.body || document.documentElement;
  if (!root) return "";
  const w = document.createTreeWalker(root, NodeFilter.SHOW_TEXT), r = document.createRange(), out = [];
  let n = 0, looked = 0;
  for (let t = w.nextNode(); t && n < a.max && looked < 20000; t = w.nextNode()) {
    looked++;
    const s = t.nodeValue.replace(/\s+/g, " ").trim(), p = t.parentElement;
    if (!s || !p || p.closest("script,style,noscript,template")) continue;
    r.selectNodeContents(t);
    let shows = false;
    for (const b of r.getClientRects()) {
      if (b.width > 0 && b.height > 0 && b.bottom + off > from && b.top + off < to && b.right > 0 && b.left < vw) { shows = true; break; }
    }
    if (!shows) continue;
    if (p.checkVisibility && !p.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true, opacityProperty: true, visibilityProperty: true })) continue;
    out.push(s);
    n += s.length + 1;
  }
  return out.join(" ").slice(0, a.max);
})`

// scrollAsk is where set 7's check_page was asked to look.
type scrollAsk struct {
	sel    string // scroll_to, a CSS selector
	id     string // a #id on the page's path
	y      int    // scroll_to, pixels down
	hasY   bool
	bottom bool // scroll_to "bottom" (or "end"): as far as it scrolls
	full   bool // full_page
	idToo  bool // the path had a #id and scroll_to said where too: scroll_to goes
	short  bool // the chat's check_page is the short wording's, which has no full_page (engine_tools_hands.go)
}

func (sa scrollAsk) asked() bool { return sa.sel != "" || sa.id != "" || sa.hasY }

// at is where it looked, for the call's line on the page: " at `#pricing`", " at 2,400 px".
func (sa scrollAsk) at() string {
	s := ""
	switch {
	case sa.sel != "":
		s = " at `" + shortLine(sa.sel, 60) + "`"
	case sa.bottom:
		s = " at its bottom"
	case sa.hasY && sa.y > 0:
		s = " at " + fmtNum(sa.y) + " px"
	case sa.id != "":
		s = " at `#" + shortLine(sa.id, 60) + "`"
	}
	if sa.full {
		s += " (full page)"
	}
	return s
}

// scrollArgs reads where set 7's check_page is to look: scroll_to, full_page and a #id on the
// path. It gives the path without its #id, or what to tell the model when they can't be read.
func (ts *toolSet) scrollArgs(a toolArgs) (sa scrollAsk, p, bad string) {
	p, sa.short = a.Path, ts.short
	if before, frag, ok := strings.Cut(p, "#"); ok {
		// A file with a # in its name is taken whole.
		if full, _, err := ts.where(p); err != nil || !isFileAt(full) {
			p = before
			if f, err := url.PathUnescape(frag); err == nil {
				frag = f
			}
			sa.id = strings.TrimSpace(frag)
		}
	}
	if raw := bytes.TrimSpace(a.ScrollTo); len(raw) > 0 && string(raw) != "null" {
		var f float64
		var s string
		switch {
		case json.Unmarshal(raw, &f) == nil:
			sa.y, sa.hasY = pixelsDown(f), true
		case json.Unmarshal(raw, &s) == nil:
			s = strings.TrimSpace(s)
			n := strings.TrimSpace(strings.TrimSuffix(strings.ToLower(s), "px"))
			if v, err := strconv.ParseFloat(n, 64); err == nil {
				sa.y, sa.hasY = pixelsDown(v), true
			} else {
				switch strings.ToLower(s) {
				case "":
				case "top":
					sa.hasY = true
				case "bottom", "end":
					sa.y, sa.hasY, sa.bottom = math.MaxInt32, true, true
				default:
					sa.sel = s
				}
			}
		default:
			return sa, p, `Not checked: scroll_to is where to scroll before the screenshot, a CSS selector like "#pricing" or a number of pixels down like 2400, as a string.`
		}
	}
	if raw := bytes.TrimSpace(a.FullPage); len(raw) > 0 && string(raw) != "null" {
		var v flexBool
		if err := json.Unmarshal(raw, &v); err != nil {
			return sa, p, "Not checked: full_page is true or false."
		}
		sa.full = bool(v)
	}
	if sa.id != "" && (sa.sel != "" || sa.hasY) {
		sa.idToo = true
	}
	return sa, p, ""
}

// pixelsDown is scroll_to's number as pixels down: none above the top, and none past what an int
// holds.
func pixelsDown(f float64) int {
	switch {
	case math.IsNaN(f) || f <= 0:
		return 0
	case f > math.MaxInt32:
		return math.MaxInt32
	}
	return int(math.Round(f))
}

func isFileAt(full string) bool {
	st, err := os.Stat(full)
	return err == nil && !st.IsDir()
}

// pagePlace is what pageScrollJS measured and did, and what the screenshot shows.
type pagePlace struct {
	Height   int      `json:"height"` // what scrolls, in pixels: the page, or the element in it that does (Inner)
	Width    int      `json:"width"`
	View     int      `json:"view"` // how much of it the window shows at once
	VW       int      `json:"vw"`
	Inner    string   `json:"inner"`    // the element that scrolls when the page itself doesn't ("": the page does)
	Sideways bool     `json:"sideways"` // it scrolls sideways: something sticks out on the right
	Y        int      `json:"y"`        // where it's scrolled to
	Max      int      `json:"max"`      // the farthest it scrolls
	El       string   `json:"el"`       // what scroll_to or the #id found, like section#pricing
	ElH      int      `json:"elH"`
	ElTop    int      `json:"elTop"`    // its top, down the window, once scrolled to
	Bar      string   `json:"bar"`      // something fixed or sticky to the top of the window that was over its top, like header
	BarOver  int      `json:"barOver"`  // how much of it that covered, as a link to it would leave it
	BarStill int      `json:"barStill"` // how much it still covers (the page couldn't scroll back that far)
	Count    int      `json:"count"`    // how many elements scroll_to's selector matches
	ByID     bool     `json:"byId"`     // it matched nothing as a selector and was taken as an id
	Hidden   bool     `json:"hidden"`   // found, but not showing (display: none, or in something that is)
	Missing  bool     `json:"missing"`  // nothing found
	BadSel   string   `json:"badSel"`   // why the selector couldn't be read
	IDs      []string `json:"ids"`      // the page's ids, when nothing was found
	// What Go makes of it.
	scr      pageScreen // the window it was opened in
	sticks   [][2]any   // what makes it scroll sideways (set 11, pageSticksJS): what, and how far it goes
	ok       bool       // measured (else only why not, in err)
	err      string     // why it couldn't be measured
	from, to int        // what the screenshot shows, in pixels down what scrolls
	windows  int        // full_page: the windows it was put together from (0 or 1: it's one window's)
	cantMore bool       // full_page asked, and the page didn't scroll on after its first window
	text     string     // the text in the screenshot, when it isn't of the top
}

// placePage measures the page, in a window scr, and scrolls it as asked, then lets it settle there.
func (ts *toolSet) placePage(ctx context.Context, cc *cdpConn, sa scrollAsk, rel string, scr pageScreen) *pagePlace {
	pl := &pagePlace{scr: scr}
	ask := map[string]any{"sel": sa.sel, "id": sa.id, "y": sa.y, "hasY": sa.hasY}
	if sa.idToo { // scroll_to goes
		ask["id"] = ""
	}
	if sa.asked() {
		ts.say("Scrolling " + rel + strings.TrimSuffix(sa.at(), " (full page)") + "…")
	}
	arg, _ := json.Marshal(ask)
	res, err := cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": "(" + pageScrollJS + ")(" + string(arg) + ")", "returnByValue": true, "timeout": 5000})
	if err != nil {
		pl.err = "Chrome didn't answer (" + err.Error() + ")"
		return pl
	}
	var r struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
		Exception *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if json.Unmarshal(res, &r) != nil || r.Exception != nil || json.Unmarshal([]byte(r.Result.Value), pl) != nil || pl.View <= 0 {
		pl.err = "Chrome couldn't say"
		return pl
	}
	pl.ok = true
	if pl.Inner != "" && sa.full {
		pl.cantMore = true // full_page puts together only a page that scrolls itself
	}
	if sa.asked() {
		select {
		case <-time.After(pageScrollSettle):
		case <-ctx.Done():
		}
	}
	pl.from, pl.to = pl.Y, min(pl.Height, pl.Y+pl.View)
	if pl.Sideways && ts.set >= toolSetSteps {
		h := &pageHands{cc: cc}
		_ = h.eval(ctx, pageSticksJS, &pl.sticks, 0)
	}
	return pl
}

// wantsWhole says whether full_page is to put windows together: the page scrolls itself and has
// more below the window from where it's scrolled to.
func (pl *pagePlace) wantsWhole(sa scrollAsk) bool {
	return sa.full && pl.ok && pl.Inner == "" && pl.Height-pl.Y > pl.View
}

// wholePage is full_page's screenshot (the top of this file says how): from where the page is
// scrolled to, down to pageFullMax pixels of it or its end, as one picture as wide as the window.
// It notes on pl what that shows and of how many windows; nil when no window could be taken.
func (ts *toolSet) wholePage(ctx context.Context, cc *cdpConn, pl *pagePlace, rel string) *image.RGBA {
	start := pl.Y
	end := min(pl.Height, start+pageFullMax)
	ts.say(fmt.Sprintf("Taking %s of %s a window at a time…", pixelWords(end-start), rel))
	_, _ = cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": pageSnapOffJS, "timeout": 5000})
	var canvas *image.RGBA
	at, covered, n := start, start, 0
	for {
		if n > 0 {
			got, ok := scrollWindowTo(ctx, cc, at+pl.View-pageFullOverlap)
			if !ok {
				break
			}
			if got <= at { // it scrolls no farther (its height changed, or something holds it)
				pl.cantMore = n == 1
				break
			}
			at = got
			select {
			case <-time.After(pageScrollSettle):
			case <-ctx.Done():
			}
		}
		win := windowShot(ctx, cc)
		if win == nil || win.Bounds().Dx() != pl.VW || win.Bounds().Dy() != pl.View {
			break // not a window as measured (or none): what's put together so far
		}
		if canvas == nil {
			canvas = image.NewRGBA(image.Rect(0, 0, pl.VW, end-start))
		}
		cut := 0
		if n > 0 {
			cut = pageFullCut
		}
		wb := win.Bounds()
		draw.Draw(canvas, image.Rect(0, at-start+cut, wb.Dx(), at-start+wb.Dy()), win, image.Pt(wb.Min.X, wb.Min.Y+cut), draw.Src)
		n++
		covered = at + pl.View
		if covered >= end {
			break
		}
	}
	if canvas == nil {
		return nil
	}
	pl.from, pl.to, pl.windows = start, min(end, covered), n
	return canvas.SubImage(image.Rect(0, 0, pl.VW, pl.to-start)).(*image.RGBA)
}

// scrollWindowTo scrolls the page itself y pixels down and says where it got to.
func scrollWindowTo(ctx context.Context, cc *cdpConn, y int) (int, bool) {
	res, err := cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": fmt.Sprintf("(%s)(%d)", pageWindowToJS, y), "returnByValue": true, "timeout": 5000})
	if err != nil {
		return 0, false
	}
	var r struct {
		Result struct {
			Value *float64 `json:"value"`
		} `json:"result"`
	}
	if json.Unmarshal(res, &r) != nil || r.Result.Value == nil {
		return 0, false
	}
	return int(*r.Result.Value), true
}

// windowShot is a screenshot of the window as it is, nil when Chrome gives none.
func windowShot(ctx context.Context, cc *cdpConn) image.Image {
	res, err := cc.call(ctx, "Page.captureScreenshot", map[string]any{"format": "png"})
	if err != nil {
		return nil
	}
	var r struct {
		Data string `json:"data"`
	}
	if json.Unmarshal(res, &r) != nil {
		return nil
	}
	b, err := base64.StdEncoding.DecodeString(r.Data)
	if err != nil {
		return nil
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	return img
}

// viewText is the text the screenshot shows, for a screenshot that isn't of the top.
func viewText(ctx context.Context, cc *cdpConn, pl *pagePlace) string {
	arg, _ := json.Marshal(map[string]any{"from": pl.from, "to": pl.to, "page": pl.windows > 1, "max": pageViewTextMax})
	res, err := cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": "(" + pageViewTextJS + ")(" + string(arg) + ")", "returnByValue": true, "timeout": 5000})
	if err != nil {
		return ""
	}
	var r struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	_ = json.Unmarshal(res, &r)
	return strings.TrimSpace(r.Result.Value)
}

// shotCopy is a screenshot's copy for a model made already (full_page's), and what to say of it.
type shotCopy struct {
	data []byte
	w, h int
	says string
}

// wholeCopy is full_page's screenshot as a model gets it: as big as fits in budget tokens of a
// picture (a token a 32 × 32 pixels, as pictureTokens counts them) and at most describePx across,
// each side a multiple of 32 as engineCopy makes them, as a JPEG. nil when it can't be made.
func wholeCopy(img image.Image, pl *pagePlace, budget int) *shotCopy {
	b := img.Bounds()
	W, H := b.Dx(), b.Dy()
	if W <= 0 || H <= 0 || budget < 8 {
		return nil
	}
	s := math.Min(1, math.Min(float64(describePx)/float64(W), math.Sqrt(float64(budget)*32*32/float64(W*H))))
	var w, h int
	for {
		w, h = side32(int(float64(W)*s)), side32(int(float64(H)*s))
		if (w/32)*(h/32) <= budget || s < 0.05 {
			break
		}
		s *= 0.97
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, resample(img, w, h), &jpeg.Options{Quality: 88}); err != nil {
		return nil
	}
	size := "half its size"
	if w*2 != W {
		size = fmt.Sprintf("%d%% of its size", int(math.Round(100*float64(w)/float64(W))))
	}
	return &shotCopy{data: buf.Bytes(), w: w, h: h,
		says: fmt.Sprintf(": %s to %s pixels down the page, at %s (it ran in a %d × %d window)", fmtNum(pl.from), fmtNum(pl.to), size, pl.scr.W, pl.scr.H)}
}

// pixelWords is a number of pixels in words: "3,200 pixels".
func pixelWords(n int) string { return countOf(n, "pixel", "pixels") }

// words is what set 7's check_page says of the page's size and where the screenshot is of. kept:
// there's a screenshot to speak of; without one it speaks of the window (a chat that doesn't see
// is told nothing of a screenshot it didn't get, as before).
func (pl *pagePlace) words(sa scrollAsk, kept bool) string {
	var b strings.Builder
	line := func(s string) { b.WriteString(s + "\n") }
	if !pl.ok {
		s := "How tall it is couldn't be measured: " + pl.err
		if sa.asked() {
			s += ", so it wasn't scrolled"
			if kept {
				s += ", and the screenshot is of the window at its top"
			}
		}
		line(s + ".")
		return b.String()
	}
	size := "It's " + pixelWords(pl.Height) + " tall."
	switch {
	case pl.Inner != "":
		size = fmt.Sprintf("Its own window doesn't scroll: `%s` in it does, %s of it in a box %s tall (what follows is in its pixels).",
			pl.Inner, pixelWords(pl.Height), fmtNum(pl.View))
	case pl.Max == 0:
		size = "It all fits in the window."
	}
	// Where it was scrolled to (what the screenshot shows comes after).
	where := ""
	who := "scroll_to `" + sa.sel + "`"
	if sa.sel == "" {
		who = "The #" + sa.id + " on its path"
	}
	switch {
	case sa.sel != "" && pl.BadSel != "":
		where = fmt.Sprintf("%s isn't a selector Chrome can read (%s).", who, strings.TrimSuffix(pl.BadSel, "."))
	case (sa.sel != "" || sa.id != "" && !sa.idToo) && pl.Missing:
		where = who + " matches nothing on the page. "
		if len(pl.IDs) > 0 {
			where += "Its ids: #" + strings.Join(pl.IDs, ", #") + "."
		} else {
			where += "Nothing on it has an id."
		}
	case pl.El != "" && pl.Hidden:
		where = fmt.Sprintf("%s found `%s`, but it isn't showing (it, or something it's in, is display: none), so it couldn't be scrolled to.", who, pl.El)
	case pl.El != "":
		what := "`" + pl.El + "`, " + pixelWords(pl.ElH) + " tall"
		if pl.ByID {
			what += ", by its id (it's no selector of anything)"
		} else if pl.Count > 1 {
			what += fmt.Sprintf(", the first of the %d it matches", pl.Count)
		}
		if pl.ElTop >= -2 && pl.ElTop <= 2 { // a pixel's rounding
			pl.ElTop = 0
		}
		switch {
		case pl.ElTop >= pl.View || pl.ElTop+max(pl.ElH, 1) <= 0:
			where = fmt.Sprintf("%s found %s, but the page didn't scroll to it (a script on it may scroll it back).", who, what)
		case pl.Bar != "" && pl.BarStill > 1:
			where = fmt.Sprintf("%s took it to %s, but `%s`, fixed to the top of the window, covers its top %s.", who, what, pl.Bar, pixelWords(pl.BarStill))
		case pl.Bar != "":
			where = fmt.Sprintf("%s took it to %s, now %s down the window, just below `%s`, which is fixed there (a link to it would leave `%s` over its top %s).",
				who, what, pixelWords(pl.ElTop), pl.Bar, pl.Bar, pixelWords(pl.BarOver))
		case pl.ElTop == 0:
			where = fmt.Sprintf("%s took it to %s, now at the top of the window.", who, what)
		case pl.ElTop > 0 && pl.Y >= pl.Max:
			where = fmt.Sprintf("%s took it to %s, now %s down the window: the page scrolls no farther.", who, what, pixelWords(pl.ElTop))
		case pl.ElTop > 0:
			where = fmt.Sprintf("%s took it to %s, now %s down the window.", who, what, pixelWords(pl.ElTop))
		default:
			where = fmt.Sprintf("%s took it to %s, its top %s above the window's.", who, what, pixelWords(-pl.ElTop))
		}
	case sa.hasY && pl.Max == 0:
		if sa.y > 0 {
			where = "There was nowhere to scroll to."
		}
	case sa.hasY && sa.y > 0 && pl.Y == 0:
		where = "It didn't scroll: something on it keeps it at its top (a script that scrolls it back, say)."
	case sa.bottom:
		where = "It was scrolled to its bottom."
	case sa.hasY && sa.y > pl.Max:
		where = fmt.Sprintf("scroll_to %s is past where it scrolls to, so it was scrolled as far as it goes.", fmtNum(sa.y))
	case sa.hasY && pl.Y > 0 && pl.Y != sa.y:
		where = fmt.Sprintf("It was scrolled %s down: asked for %s, it stopped there (it snaps to its sections, say).", pixelWords(pl.Y), fmtNum(sa.y))
	case sa.hasY && pl.Y > 0:
		where = "It was scrolled " + pixelWords(pl.Y) + " down."
	}
	if sa.idToo {
		where = strings.TrimSpace(where + " (scroll_to said where, so the #" + sa.id + " on its path only went with its address.)")
	}
	// What the screenshot shows; with none kept, what the window showed.
	span := fmtNum(pl.from) + " to " + fmtNum(pl.to)
	one, top, all, of := "so the screenshot is of the window, "+span, "The screenshot is of the window at its top, 0 to "+fmtNum(pl.to)+".",
		"The screenshot shows all of it.", "The screenshot shows "+span+"."
	if !kept {
		one, top, all, of = "so the window showed "+span, "The window was at its top, 0 to "+fmtNum(pl.to)+".", "The window showed all of it.", "The window showed "+span+"."
	}
	shows := ""
	switch {
	case pl.windows > 1 && kept:
		shows = fmt.Sprintf("The screenshot shows %s pixels down, put together from %d windows taken as it was scrolled down.", span, pl.windows)
	case pl.windows > 1:
		shows = fmt.Sprintf("It was scrolled down from %s pixels a window at a time.", span)
	case sa.full && pl.Inner != "":
		shows = "full_page puts together only a page that scrolls itself, " + one + "."
	case sa.full && pl.cantMore:
		shows = "full_page: it didn't scroll on from there, " + one + "."
	case sa.full && pl.Max > 0 && pl.to >= pl.Height:
		shows = "full_page: what's left of it from there fits in the window, " + one + "."
	case pl.Max == 0:
		shows = all
	case pl.from == 0:
		shows = top
	default:
		shows = of
	}
	if below := pl.Height - pl.to; below > 0 {
		more := fmt.Sprintf(" Below that there's %s more", pixelWords(below))
		switch {
		case sa.asked() || sa.full:
		case sa.short:
			more += ": scroll_to shows it"
		default:
			more += ": scroll_to (a selector, or pixels down) or full_page shows it"
		}
		shows += more + "."
	}
	line(size)
	if where != "" {
		line(where)
	}
	line(shows)
	if pl.Sideways {
		what := "something sticks out on the right"
		if len(pl.sticks) > 0 {
			var out []string
			for _, x := range pl.sticks {
				out = append(out, fmt.Sprintf("`%v` (to %v pixels)", x[0], x[1]))
			}
			what = andList(out) + map[bool]string{true: " sticks", false: " stick"}[len(out) == 1] + " out on the right"
		}
		line(fmt.Sprintf("It's %s wide, so it scrolls sideways in the %s window: %s.", pixelWords(pl.Width), fmtNum(pl.VW), what))
	}
	if pl.text != "" {
		in := "in the screenshot"
		if !kept {
			in = "there"
		}
		line(fmt.Sprintf("The text %s: %q", in, capRunes(pl.text, 160)))
	}
	return b.String()
}

// lookWords is how the vision model is told what the screenshot is of (askAboutShotAs).
func (pl *pagePlace) lookWords(c *shotCopy) string {
	switch {
	case !pl.ok || pl.Max == 0 && pl.Inner == "":
		return fmt.Sprintf("This is a screenshot of a web page, %d × %d, a few seconds after it loaded.", pl.scr.W, pl.scr.H)
	case pl.windows > 1 && c != nil:
		return fmt.Sprintf("This is a screenshot of a web page %d pixels wide, from %s to %s pixels down it (it's %s tall), shrunk to %d × %d and put together from windows taken as it was scrolled down, a few seconds after it loaded.",
			pl.scr.W, fmtNum(pl.from), fmtNum(pl.to), fmtNum(pl.Height), c.w, c.h)
	case pl.windows > 1:
		return fmt.Sprintf("This is a screenshot of a web page %d pixels wide, from %s to %s pixels down it (it's %s tall), put together from windows taken as it was scrolled down, a few seconds after it loaded.",
			pl.scr.W, fmtNum(pl.from), fmtNum(pl.to), fmtNum(pl.Height))
	case pl.from == 0:
		return fmt.Sprintf("This is a screenshot of the top of a web page, in a window %d × %d (the page is %s pixels tall), a few seconds after it loaded.", pl.scr.W, pl.scr.H, fmtNum(pl.Height))
	}
	return fmt.Sprintf("This is a screenshot of a web page in a window %d × %d, scrolled %s pixels down (the page is %s tall), a few seconds after it loaded.", pl.scr.W, pl.scr.H, fmtNum(pl.from), fmtNum(pl.Height))
}
