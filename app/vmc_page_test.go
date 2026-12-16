package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ---------- helpers ----------

// vmcPageProject is a project folder holding files (path to contents).
func vmcPageProject(t *testing.T, files map[string]string) string {
	t.Helper()
	proj := t.TempDir()
	for rel, body := range files {
		p := filepath.Join(proj, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return proj
}

func vmcPageNeedsChrome(t *testing.T) {
	t.Helper()
	if chromePath() == "" {
		t.Skip("there's no Chrome here to picture pages in")
	}
}

// vmcPageDesktopOnly is a rig of one view, the desktop window (pages render faster so).
func vmcPageRig(subject string, views ...VMCView) VMCRig {
	if len(views) == 0 {
		views = []VMCView{{Name: "desktop", Kind: "viewport", Width: vmcPageDesktopW, Height: vmcPageDesktopH}}
	}
	return VMCRig{Version: vmcVersion, Kind: "page", Subject: subject, Views: views, Main: views[0].Name, Passes: []string{"clay"}, Seed: 7, Size: 1024}
}

// vmcPageRendered keeps proj's page and renders it as a round would: its facts and its views' folder.
func vmcPageRendered(t *testing.T, proj string, rig VMCRig) (VMCFacts, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	dir := t.TempDir()
	state, views := filepath.Join(dir, "state"), filepath.Join(dir, "views")
	for _, d := range []string{state, views} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	r := vmcPageRenderer{}
	if _, err := r.Keep(ctx, proj, rig, state); err != nil {
		t.Fatalf("keep: %v", err)
	}
	t0 := time.Now()
	f, err := r.Render(ctx, state, rig, views)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	t.Logf("rendered %d view(s) in %v", len(rig.Views), time.Since(t0).Round(time.Millisecond))
	return f, views
}

func vmcPagePicture(t *testing.T, views, view string) *image.NRGBA {
	t.Helper()
	img, err := vmcReadPNG(filepath.Join(views, view+".clay.png"))
	if err != nil {
		t.Fatalf("the %s view's picture: %v", view, err)
	}
	return img
}

func vmcPagePartIn(t *testing.T, f VMCFacts, name string) VMCPart {
	t.Helper()
	for _, p := range f.Parts {
		if p.Name == name {
			return p
		}
	}
	var names []string
	for _, p := range f.Parts {
		names = append(names, p.Name)
	}
	t.Fatalf("there's no part %q; there are %s", name, strings.Join(names, ", "))
	return VMCPart{}
}

func vmcPageSamePixels(a, b *image.NRGBA) bool {
	return a.Rect == b.Rect && bytes.Equal(a.Pix, b.Pix)
}

// vmcPageColourAt says whether the picture is c at (x, y), within 3 levels a channel.
func vmcPageColourAt(img *image.NRGBA, x, y int, c color.NRGBA) bool {
	got := img.NRGBAAt(x, y)
	near := func(a, b uint8) bool { return a >= b-min(b, 3) && a <= b+min(255-b, 3) }
	return near(got.R, c.R) && near(got.G, c.G) && near(got.B, c.B)
}

func vmcPageNotesSay(f VMCFacts, words string) bool {
	return slices.ContainsFunc(f.Notes, func(n string) bool { return strings.Contains(n, words) })
}

// vmcPageStill is a page that moves in every way a page can: an animation that never ends, one that
// fades something in, a transition, a canvas game drawn from Math.random and the clock, a web font and
// text that shows the time.
const vmcPageStill = `<!doctype html><html><head><meta charset="utf-8"><style>
@font-face { font-family: "Shown"; src: url("fonts/shown.woff") format("woff"); }
body { margin: 0; font-family: "Shown", serif; background: #f4f1ea; color: #222; }
h1 { font-size: 48px; margin: 20px; }
#spinner { width: 120px; height: 120px; margin: 20px; background: linear-gradient(90deg, #c33, #33c); animation: spin 3s linear infinite; }
@keyframes spin { to { transform: rotate(360deg); } }
#faded { opacity: 0; animation: fade 1.5s 0.2s forwards; margin: 0 20px; }
@keyframes fade { to { opacity: 1; } }
#slider { transition: transform 4s; margin: 0; } #slider.go { transform: translateX(400px); }
canvas { display: block; margin: 20px; }
#progress { animation: sway 4s linear infinite alternate; }
@keyframes sway { to { letter-spacing: 4px; } }
</style></head><body>
<h1 id="title">Every round the same</h1>
<div id="spinner"></div>
<p id="faded">It fades in</p>
<p id="slider">It slides</p>
<canvas id="game" width="600" height="200"></canvas>
<p id="clock"></p><p id="dice"></p><p id="progress">0</p><p id="where"></p>
<script>
const c = document.getElementById("game").getContext("2d");
let last = performance.now();
function step(ts) {
  const now = performance.now(), dt = now - last;
  last = now;
  c.fillStyle = "hsl(" + Math.floor(Math.random() * 360) + ", 70%, 50%)";
  c.fillRect(Math.random() * 580, (Date.now() / 7) % 180, 6 + dt / 3, 8);
  document.getElementById("clock").textContent = new Date(Date.now()).toISOString() + " " + Math.round(ts);
  requestAnimationFrame(step);
}
requestAnimationFrame(step);
document.getElementById("dice").textContent = "dice " + Math.random().toFixed(6) + " " + crypto.randomUUID();
document.getElementById("where").textContent = Intl.DateTimeFormat().resolvedOptions().timeZone + " " + navigator.language + " " +
  (matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light") + " " + new Date().toString().slice(16, 24);
setTimeout(() => document.getElementById("slider").classList.add("go"), 300);
setTimeout(() => { const p = document.getElementById("progress"); p.textContent = String(Math.round(p.getAnimations()[0].currentTime)); }, 1000);
setInterval(() => document.title = "tick " + Date.now(), 250);
</script></body></html>`

func vmcPageStillProject(t *testing.T) string {
	t.Helper()
	proj := vmcPageProject(t, map[string]string{"index.html": vmcPageStill})
	font, err := os.ReadFile(filepath.Join("web", "fonts", "archivo-var.woff"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(proj, "fonts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "fonts", "shown.woff"), font, 0o644); err != nil {
		t.Fatal(err)
	}
	return proj
}

// ---------- the same picture every time ----------

func TestAVMCPageIsPicturedTheSameEveryTime(t *testing.T) {
	vmcPageNeedsChrome(t)
	proj := vmcPageStillProject(t)
	rig := vmcPageRig("index.html")
	f1, v1 := vmcPageRendered(t, proj, rig)
	f2, v2 := vmcPageRendered(t, proj, rig)
	if !vmcPageSamePixels(vmcPagePicture(t, v1, "desktop"), vmcPagePicture(t, v2, "desktop")) {
		t.Error("the same page rendered twice gave different pictures")
	}
	vmcJSONEqual(t, "the second render's facts", f2, f1)

	// Its clock started at 2026-01-01 12:00:00 UTC and ran 2 s, a frame every 1/60 s.
	if got := vmcPagePartIn(t, f1, "p#clock").Text; got != "2026-01-01T12:00:02.000Z 2000" {
		t.Errorf("the page's clock said %q, not 2026-01-01T12:00:02.000Z 2000", got)
	}
	// Wherever this computer is and however it's set, the page is in UTC, in American English, light.
	if got := vmcPagePartIn(t, f1, "p#where").Text; got != "UTC en-US light 12:00:00" {
		t.Errorf("the page found itself in %q, not UTC en-US light 12:00:00", got)
	}
	// Its CSS animations ran on its frames' time, not the computer's: at 1,000 ms of its time an
	// animation had been moved on by its frames up to the one at 983 ms.
	if got := vmcPagePartIn(t, f1, "p#progress").Text; got != "983" {
		t.Errorf("at 1,000 ms of the page's time its animation had run %s ms, not 983", got)
	}
	// What fades in is shown, finished; what never ends is held at its start (not turned); a transition
	// is at its end.
	if !vmcPagePartIn(t, f1, "p#faded").Render {
		t.Error("what fades in wasn't shown: its animation should be finished when the page is taken")
	}
	if d := vmcPagePartIn(t, f1, "div#spinner").Dims; d[0] != 120 || d[1] != 120 {
		t.Errorf("the spinner is %v: held at its start it's 120 × 120, not turned", d)
	}
	if x := vmcPagePartIn(t, f1, "p#slider").Box[0][0]; x != 400 {
		t.Errorf("the transition left its paragraph at x %v, not at its end, 400", x)
	}
	if got := vmcPagePartIn(t, f1, "h1#title").Font; got != "Shown 48px 700" {
		t.Errorf("the heading's font is %q, not Shown 48px 700", got)
	}

	// Another seed, other random numbers.
	rig.Seed = 8
	f3, _ := vmcPageRendered(t, proj, rig)
	if vmcPagePartIn(t, f3, "p#dice").Text == vmcPagePartIn(t, f1, "p#dice").Text {
		t.Error("another seed gave the page the same random numbers")
	}
}

// ---------- the landmarks ----------

const vmcPageLandmarksBase = `<!doctype html><html><head><meta charset="utf-8"><style>
body { margin: 0; font: 18px/1.4 sans-serif; background: #fff; }
header { height: 80px; background: #223; color: #fff; }
.btn { display: inline-block; padding: 8px 16px; background: #fc0; color: #000; }
section { padding: 40px; }
h1 { font-size: 40px; margin: 0; color: #aa1122; }
/*EXTRA*/
</style></head><body>
<header id="top"><nav><a href="#more" class="btn">Go</a> <a href="#more">plain link</a></nav></header>
<main><section id="hero"><h1>Hello there</h1><p>Words under it.</p><button>Press</button></section>
<section id="more"><h2>More</h2><p>Other words.</p></section></main>
<footer>Bottom</footer>
</body></html>`

func TestAVMCPageNamesWhatChangedOnIt(t *testing.T) {
	vmcPageNeedsChrome(t)
	render := func(page string) VMCFacts {
		f, _ := vmcPageRendered(t, vmcPageProject(t, map[string]string{"index.html": page}), vmcPageRig("index.html"))
		return f
	}
	base := render(vmcPageLandmarksBase)
	h1 := "section#hero > h1"
	for _, want := range []string{"header#top", "header#top > nav > a(Go)", "main", "section#hero", h1, "section#hero > button", "section#more > h2", "footer"} {
		vmcPagePartIn(t, base, want)
	}
	for _, p := range base.Parts {
		if p.Name == "header#top > nav > a(plain link)" {
			t.Error("a plain link was taken as a landmark: only links that look like buttons are")
		}
	}
	if p := vmcPagePartIn(t, base, h1); p.Parent != "section#hero" || p.Text != "Hello there" || p.Color != "#aa1122" || p.Bg != "#ffffff" {
		t.Errorf("the heading reads %+v", p)
	}
	if p := vmcPagePartIn(t, base, "header#top > nav > a(Go)"); p.Color != "#000000" || p.Bg != "#ffcc00" {
		t.Errorf("the button-like link's colours are %s on %s, not #000000 on #ffcc00", p.Color, p.Bg)
	}
	changed := func(f VMCFacts) map[string][]VMCChange {
		byName := map[string]VMCPart{}
		for _, p := range base.Parts {
			byName[p.Name] = p
		}
		out := map[string][]VMCChange{}
		for _, p := range f.Parts {
			was, ok := byName[p.Name]
			if !ok {
				t.Errorf("%s is new", p.Name)
				continue
			}
			if cs := vmcPartChanges(was, p, vmcSceneScale(f), f.Units); len(cs) > 0 {
				out[p.Name] = cs
			}
		}
		return out
	}

	// Moved 40 px down: its box, and nothing else's.
	moved := changed(render(strings.Replace(vmcPageLandmarksBase, "/*EXTRA*/", "h1 { position: relative; top: 40px; }", 1)))
	if len(moved) != 1 || len(moved[h1]) != 1 || moved[h1][0].Kind != "moved" || moved[h1][0].Words != "moved 40 px down" {
		t.Errorf("a heading moved 40 px down was measured as %+v", moved)
	}
	// Another colour: its Color.
	recoloured := changed(render(strings.Replace(vmcPageLandmarksBase, "color: #aa1122", "color: #1122aa", 1)))
	if len(recoloured) != 1 || len(recoloured[h1]) != 1 || recoloured[h1][0].Words != "restyled: colour #aa1122 to #1122aa" {
		t.Errorf("a heading in another colour was measured as %+v", recoloured)
	}
	// Other words: its TextHash, and not the sections' and main's around it.
	retexted := changed(render(strings.Replace(vmcPageLandmarksBase, "Hello there", "Hello again", 1)))
	if len(retexted) != 1 || len(retexted[h1]) != 1 || retexted[h1][0].Kind != "retexted" || retexted[h1][0].Words != `text now "Hello again"` {
		t.Errorf("a heading with other words was measured as %+v", retexted)
	}
	// A paragraph's words belong to the landmark it's in.
	para := changed(render(strings.Replace(vmcPageLandmarksBase, "Words under it.", "Other words under it.", 1)))
	if len(para) != 1 || len(para["section#hero"]) != 1 || para["section#hero"][0].Kind != "retexted" {
		t.Errorf("a paragraph with other words was measured as %+v", para)
	}
}

// A landmark's name holds when another of its kind is added before it, or the others are put in another
// order: one known only by its place would take the next one's name, and a settled one would read as changed.
func TestAVMCLandmarkKeepsItsNameWhenOneIsAddedBeforeIt(t *testing.T) {
	vmcPageNeedsChrome(t)
	card := func(title, words string) string {
		return `<section class="card"><h2>` + title + `</h2><p>` + words + `</p><a class="btn" href="#">More</a></section>`
	}
	page := func(cards ...string) string {
		return `<!doctype html><html><head><meta charset="utf-8"><style>body { margin: 0; font: 18px sans-serif; } header { padding: 30px; }
section { padding: 40px; height: 200px; border-bottom: 1px solid #ccc; } .btn { display: inline-block; padding: 8px 16px; background: #36c; color: #fff; }
</style></head><body><header id="top"><h1>Shop</h1></header><main>` + strings.Join(cards, "") + `</main><footer><p>Made here</p></footer></body></html>`
	}
	speed, price, team := card("Speed", "Fast pages for everyone."), card("Price", "Plans from 5 a month."), card("Team", "Five people in one room.")
	proj := vmcPageProject(t, map[string]string{"index.html": page(speed, price, team)})
	if code, _, errs := runVMC(t, "init", proj, "--subject", "index.html", "--view", "desktop"); code != 0 {
		t.Fatalf("init: %s", errs)
	}
	l, err := OpenVMC(proj, "")
	if err != nil {
		t.Fatal(err)
	}
	f0, _ := l.Facts(0)
	named := func(f VMCFacts, text string) VMCPart {
		t.Helper()
		for _, p := range f.Parts {
			if p.Type == "section" && strings.HasPrefix(p.Text, text) {
				return p
			}
		}
		t.Fatalf("no section says %q", text)
		return VMCPart{}
	}
	// The person settles the price card by hand.
	price0 := named(f0, "Price")
	if code, out, errs := runVMC(t, "settle", proj, price0.Name, "--why", "the price card is right now"); code != 0 {
		t.Fatalf("settle: %s %s", out, errs)
	}
	// A card added in front of the others, and the others in another order.
	news := card("News", "We moved to a new office.")
	if err := os.WriteFile(filepath.Join(proj, "index.html"), []byte(page(news, team, speed, price)), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errs := runVMC(t, "snap", proj, "--asked", "add a news card at the top, and the team card before speed")
	if code != 0 || strings.Contains(out, "BROKEN") {
		t.Fatalf("a card added before the settled one broke it (exit %d):\n%s%s", code, out, errs)
	}
	f1, _ := l.Facts(1)
	for _, title := range []string{"Speed", "Price", "Team"} {
		a, b := named(f0, title), named(f1, title)
		if a.Name != b.Name || a.TextHash != b.TextHash {
			t.Errorf("the %s card was %q and is %q now", title, a.Name, b.Name)
		}
		if !strings.Contains(a.Name, "("+title+")") {
			t.Errorf("the %s card's name doesn't say what it is: %q", title, a.Name)
		}
	}
	if n := named(f1, "News"); slices.ContainsFunc(f0.Parts, func(p VMCPart) bool { return p.Name == n.Name }) {
		t.Errorf("the new card took the name of one before it: %q", n.Name)
	}
	r1, err := l.Round(1)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range r1.Changes {
		if c.Kind == "retexted" || c.Kind == "removed" {
			t.Errorf("a change that isn't one: %s %s", c.Part, c.Words)
		}
	}
}

// ---------- the whole page ----------

var vmcPageBands = []color.NRGBA{{220, 40, 40, 255}, {240, 150, 20, 255}, {230, 220, 40, 255}, {20, 160, 160, 255}, {40, 80, 220, 255},
	{130, 50, 200, 255}, {230, 90, 170, 255}, {140, 90, 40, 255}, {120, 120, 120, 255}, {20, 30, 90, 255}}

// vmcPageBanded is a page of n bands 500 px tall, each its own colour, under a green header fixed to
// the top of the window (taller than what a later window is drawn from: pageFullCut) and over a black
// bar fixed to its bottom.
func vmcPageBanded(n int) string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html><head><style>body { margin: 0; } div { height: 500px; }
header { position: fixed; top: 0; left: 0; right: 0; height: 150px; background: rgb(0, 200, 0); }
footer { position: fixed; bottom: 0; left: 0; right: 0; height: 40px; background: rgb(0, 0, 0); }</style></head><body><header id="bar"></header><footer id="foot"></footer>`)
	for i := 0; i < n; i++ {
		c := vmcPageBands[i]
		fmt.Fprintf(&b, `<div style="background: rgb(%d, %d, %d)"></div>`, c.R, c.G, c.B)
	}
	b.WriteString(`</body></html>`)
	return b.String()
}

func TestAVMCFullViewIsTheWholePageUpToItsMost(t *testing.T) {
	vmcPageNeedsChrome(t)
	full := VMCView{Name: "full", Kind: "full", Width: vmcPageDesktopW, Height: vmcPageFullMost}
	green := color.NRGBA{0, 200, 0, 255}

	f, views := vmcPageRendered(t, vmcPageProject(t, map[string]string{"index.html": vmcPageBanded(5)}), vmcPageRig("index.html", full))
	img := vmcPagePicture(t, views, "full")
	if img.Rect.Dx() != 1440 || img.Rect.Dy() != 2500 {
		t.Errorf("the full view of a page 2,500 px tall is %v", img.Rect.Size())
	}
	if vmcPageNotesSay(f, "takes its top") {
		t.Errorf("a page that fits was said to be cut: %q", f.Notes)
	}
	// The header fixed to the top shows once, at the top, not where each later window starts (700 px
	// down, drawn from 800); the bar fixed to the bottom shows at the page's bottom.
	if !vmcPageColourAt(img, 700, 100, green) || !vmcPageColourAt(img, 700, 825, vmcPageBands[1]) || !vmcPageColourAt(img, 700, 1525, vmcPageBands[3]) {
		t.Errorf("the fixed header shows where it shouldn't, or not where it should: %v at 100, %v at 825, %v at 1525",
			img.NRGBAAt(700, 100), img.NRGBAAt(700, 825), img.NRGBAAt(700, 1525))
	}
	if !vmcPageColourAt(img, 700, 2490, color.NRGBA{0, 0, 0, 255}) || !vmcPageColourAt(img, 700, 880, vmcPageBands[1]) {
		t.Errorf("the bar fixed to the bottom should show once, at the page's bottom: %v at 2490, %v at 880", img.NRGBAAt(700, 2490), img.NRGBAAt(700, 880))
	}

	f, views = vmcPageRendered(t, vmcPageProject(t, map[string]string{"index.html": vmcPageBanded(10)}), vmcPageRig("index.html", full))
	img = vmcPagePicture(t, views, "full")
	if img.Rect.Dx() != 1440 || img.Rect.Dy() != 4000 {
		t.Errorf("the full view of a page 5,000 px tall is %v, not 1440 × 4000", img.Rect.Size())
	}
	if !vmcPageNotesSay(f, "The page is 5,000 px tall at 1,440 px wide: the full view takes its top 4,000 px.") {
		t.Errorf("the cut wasn't noted: %q", f.Notes)
	}
	// The header fixed to the window shows once, at the top; each band where it is on the page, also
	// where two windows meet.
	if !vmcPageColourAt(img, 700, 30, green) {
		t.Errorf("the fixed header isn't at the top: %v", img.NRGBAAt(700, 30))
	}
	for _, y := range []int{250, 825, 1005, 1250, 1525, 2225, 2925, 3625, 3990} {
		if want := vmcPageBands[y/500]; !vmcPageColourAt(img, 700, y, want) {
			t.Errorf("at %d px down the full view is %v, not the band there (%v)", y, img.NRGBAAt(700, y), want)
		}
	}
	if b := f.Views["full"].Boxes["header#bar"]; b != [4]int{0, 0, 1440, 150} {
		t.Errorf("the header's box in the full view is %v", b)
	}
}

// What fades in as it's scrolled to (through an IntersectionObserver, as the landing page's cards do) shows
// in the full view, also in the middle of a window: the page heard the card came into view in a task its
// held clock let run only after the window was taken, which left the landing page's testimonials blank.
func TestAVMCFullViewShowsWhatFadesInAsItsScrolledTo(t *testing.T) {
	vmcPageNeedsChrome(t)
	page, err := os.ReadFile(filepath.Join("skills", "landing-page", "templates", "landing-page.html"))
	if err != nil {
		t.Fatal(err)
	}
	full := VMCView{Name: "full", Kind: "full", Width: vmcPageDesktopW, Height: vmcPageFullMost}
	f, views := vmcPageRendered(t, vmcPageProject(t, map[string]string{"index.html": string(page)}), vmcPageRig("index.html", full))
	img := vmcPagePicture(t, views, "full")
	var section, heading VMCPart
	for _, p := range f.Parts {
		switch p.Name {
		case "section#testimonials":
			section = p
		case "section#testimonials > h2":
			heading = p
		}
	}
	if section.Name == "" || heading.Name == "" {
		t.Fatal("the landing page has no testimonials to look at")
	}
	// Under the heading, in the first card: the cards' colour (--surface), not the page's (--bg).
	x, y := int(section.Box[0][0])+190, int(heading.Box[1][1]+section.Box[1][1])/2
	if !vmcPageColourAt(img, x, y, color.NRGBA{0x15, 0x18, 0x1d, 255}) {
		t.Errorf("the first testimonial is %v at %d, %d in the full view, not shown", img.NRGBAAt(x, y), x, y)
	}
}

// ---------- sections ----------

func TestVMCPageSectionsAreFoundOnALandingPage(t *testing.T) {
	vmcPageNeedsChrome(t)
	page, err := os.ReadFile(filepath.Join("skills", "landing-page", "templates", "landing-page.html"))
	if err != nil {
		t.Fatal(err)
	}
	proj := vmcPageProject(t, map[string]string{"index.html": string(page)})
	rig := VMCRig{Kind: "page", Subject: "index.html", Size: 1024, Seed: 1}
	if err := (vmcPageRenderer{}).Setup(context.Background(), proj, &rig); err != nil {
		t.Fatal(err)
	}
	if rig.Main != "desktop" || !slices.Equal(rig.Passes, []string{"clay"}) {
		t.Errorf("main %q, passes %v", rig.Main, rig.Passes)
	}
	var names, froms []string
	for _, v := range rig.Views {
		names = append(names, v.Name)
		if v.Kind == "section" {
			froms = append(froms, v.From)
			if v.Width != 1440 || v.Height != 900 {
				t.Errorf("%s is taken in a %d × %d window", v.Name, v.Width, v.Height)
			}
		}
	}
	if !slices.Equal(names[:3], []string{"desktop", "phone", "full"}) || len(froms) != vmcPageSectionsMost {
		t.Fatalf("the views are %v", names)
	}
	for _, want := range []string{"section#features", "section#pricing", "section#faq"} {
		if !slices.Contains(froms, want) {
			t.Errorf("%s isn't among the sections found: %v", want, froms)
		}
	}
	// Each section's picture is its box.
	f, views := vmcPageRendered(t, proj, rig)
	for _, v := range rig.Views[3:] {
		img := vmcPagePicture(t, views, v.Name)
		if img.Rect.Dx() < 600 || img.Rect.Dy() < 200 {
			t.Errorf("%s (%s) is only %v", v.Name, v.From, img.Rect.Size())
		}
		if len(f.Views[v.Name].Boxes) == 0 {
			t.Errorf("%s has no landmarks in it", v.Name)
		}
	}
	if len(f.Notes) > 1 || len(f.Notes) == 1 && !strings.Contains(f.Notes[0], "the full view takes its top") {
		t.Errorf("notes on a page that went well: %q", f.Notes)
	}
}

func TestAVMCSectionViewShowsItsOwnPartOfThePage(t *testing.T) {
	vmcPageNeedsChrome(t)
	page := `<!doctype html><html><head><style>body { margin: 0; } section { position: relative; height: 400px; margin: 0 100px; background: #ddd; }
#badge { position: absolute; top: -150px; right: 0; width: 80px; height: 40px; background: #c33; }</style></head><body>
<div style="height: 300px"></div><section id="offer"><h2 id="deal">Deal</h2><div id="badge"></div></section><div style="height: 1200px"></div>
<section id="long" style="height: 1600px; background: linear-gradient(rgb(200, 30, 30) 50%, rgb(30, 30, 200) 50%)"></section><div style="height: 300px"></div></body></html>`
	views := []VMCView{{Name: "section-1", Kind: "section", From: "#offer", Width: 1440, Height: 900}, {Name: "section-2", Kind: "section", From: "#pricing", Width: 1440, Height: 900},
		{Name: "section-3", Kind: "section", From: "#long", Width: 1440, Height: 900}}
	f, pics := vmcPageRendered(t, vmcPageProject(t, map[string]string{"index.html": page}), vmcPageRig("index.html", views...))
	img := vmcPagePicture(t, pics, "section-1")
	if img.Rect.Dx() != 1240 || img.Rect.Dy() != 400 || !vmcPageColourAt(img, 600, 200, color.NRGBA{221, 221, 221, 255}) {
		t.Errorf("the section's picture is %v, %v in its middle: it should be its 1,240 × 400 box", img.Rect.Size(), img.NRGBAAt(600, 200))
	}
	vf := f.Views["section-1"]
	if b := vf.Boxes["h2#deal"]; b[0] != 0 || b[2] != 1240 {
		t.Errorf("the heading's box in the section's view is %v", b)
	}
	if _, in := vf.Boxes["div#badge"]; in || !slices.Contains(vf.Out, "div#badge") {
		t.Errorf("the section's own badge, outside its box, should be in Out: boxes %v, out %v", vf.Boxes, vf.Out)
	}
	if slices.Contains(vf.Out, "h2#deal") || len(vf.Out) != 1 {
		t.Errorf("Out holds what the picture shows, or what isn't the section's: %v", vf.Out)
	}
	// A section taller than the window is cut from the windows put together.
	long := vmcPagePicture(t, pics, "section-3")
	if long.Rect.Dx() != 1240 || long.Rect.Dy() != 1600 || !vmcPageColourAt(long, 600, 40, color.NRGBA{200, 30, 30, 255}) ||
		!vmcPageColourAt(long, 600, 1560, color.NRGBA{30, 30, 200, 255}) {
		t.Errorf("a section 1,600 px tall came out %v, %v at its top and %v at its bottom", long.Rect.Size(), long.NRGBAAt(600, 40), long.NRGBAAt(600, 1560))
	}
	// A section that's gone: a blank picture, and why.
	gone := vmcPagePicture(t, pics, "section-2")
	if gone.Rect.Dx() != 1440 || !vmcPageNotesSay(f, "section-2 (`#pricing`) matches nothing on the page now, so its picture is blank.") {
		t.Errorf("a section that's gone: %v, notes %q", gone.Rect.Size(), f.Notes)
	}
}

func TestAVMCPagesGivenViewsAreKeptAndChecked(t *testing.T) {
	proj := vmcPageProject(t, map[string]string{"index.html": vmcPageLandmarksBase})
	// Without sections, nothing needs a look at the page.
	rig := VMCRig{Kind: "page", Subject: "index.html", Views: []VMCView{{Name: "full", Kind: "full"}, {Name: "phone", Kind: "viewport", Width: 390, Height: 844},
		{Name: "tablet", Kind: "viewport", Width: 768, Height: 1024}}}
	if err := (vmcPageRenderer{}).Setup(context.Background(), proj, &rig); err != nil {
		t.Fatal(err)
	}
	if v := rig.Views[0]; v.Width != 1440 || v.Height != vmcPageFullMost {
		t.Errorf("the full view was filled in as %d × %d", v.Width, v.Height)
	}
	if w := vmcPageWindowFor(rig.Views[1]); !w.mobile || vmcPageWindowFor(rig.Views[2]).mobile {
		t.Errorf("a 390 px window should be a phone's and a 768 px one not")
	}
	for _, bad := range []VMCView{{Name: "hero", Kind: "camera", From: "hero"}, {Name: "three-quarter", Kind: "persp"}, {Name: "picture", Kind: "picture"}} {
		r := VMCRig{Kind: "page", Subject: "index.html", Views: []VMCView{bad}}
		if err := (vmcPageRenderer{}).Setup(context.Background(), proj, &r); err == nil || !strings.Contains(err.Error(), "a page's views are") {
			t.Errorf("a %s view was taken for a page: %v", bad.Kind, err)
		}
	}
	r := VMCRig{Kind: "page", Subject: "notes.txt"}
	if err := (vmcPageRenderer{}).Setup(context.Background(), proj, &r); err == nil {
		t.Error("a .txt was taken as a page")
	}

	vmcPageNeedsChrome(t)
	for sel, want := range map[string]string{
		"#nowhere":    "matches nothing on the page (its ids: #top, #hero, #more)",
		"section[[":   "isn't a selector Chrome can read",
		"#more > div": "matches nothing",
	} {
		r := VMCRig{Kind: "page", Subject: "index.html", Views: []VMCView{{Name: "section-1", Kind: "section", From: sel}}}
		err := (vmcPageRenderer{}).Setup(context.Background(), proj, &r)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("section=%s: %v (want it to say %q)", sel, err, want)
		}
	}
	ok := VMCRig{Kind: "page", Subject: "index.html", Views: []VMCView{{Name: "section-1", Kind: "section", From: "#more"}}}
	if err := (vmcPageRenderer{}).Setup(context.Background(), proj, &ok); err != nil {
		t.Fatal(err)
	}
	if v := ok.Views[0]; v.Width != 1440 || v.Height != 900 {
		t.Errorf("a section given is taken in a %d × %d window", v.Width, v.Height)
	}
}

// ---------- held to its own files ----------

func TestAVMCPageReachesNothingButItsOwnFiles(t *testing.T) {
	vmcPageNeedsChrome(t)
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/svg+xml")
		fmt.Fprint(w, `<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"/>`)
	}))
	defer other.Close()
	port := other.Listener.Addr().(*net.TCPAddr).Port
	page := strings.ReplaceAll(`<!doctype html><html><body><h1 id="said">waiting</h1>
<img id="theirs" src="http://127.0.0.1:PORT/pic.svg"><img id="mine" src="pic.svg">
<script src="https://example.com/lib.js"></script>
<script>
fetch("http://127.0.0.1:PORT/fetch").catch(() => {});
fetch("http://localhost:PORT/fetch").catch(() => {});
fetch("https://example.com/").catch(() => {});
navigator.sendBeacon("http://127.0.0.1:PORT/beacon", "x");
try { new WebSocket("ws://127.0.0.1:PORT/ws"); } catch (e) {}
document.getElementById("said").textContent = "still here";
</script></body></html>`, "PORT", fmt.Sprint(port))
	proj := vmcPageProject(t, map[string]string{"index.html": page, "pic.svg": `<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40"><rect width="40" height="40" fill="red"/></svg>`})
	f, views := vmcPageRendered(t, proj, vmcPageRig("index.html"))
	if n := hits.Load(); n != 0 {
		t.Errorf("the page reached another port of this computer %d times", n)
	}
	if got := vmcPagePartIn(t, f, "h1#said").Text; got != "still here" {
		t.Errorf("the page's own script didn't run on: its heading says %q", got)
	}
	if !vmcPagePartIn(t, f, "img#mine").Render {
		t.Error("the page's own picture didn't show")
	}
	if !vmcPageNotesSay(f, "kept from loading from") || !vmcPageNotesSay(f, "example.com") {
		t.Errorf("what it was kept from isn't noted: %q", f.Notes)
	}
	vmcPagePicture(t, views, "desktop")
}

func TestAVMCPagesServerGivesOnlyThePagesOwnFiles(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "site")
	for rel, body := range map[string]string{"site/index.html": "<p>hi", "site/app.js": "1", "site/style.css": "p{}", "site/sub/pic.svg": "<svg/>",
		"site/mod.mjs": "export {}", "site/.secret": "no", "site/.git/config": "no", "outside.txt": "no", "site/data.bin": "x"} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
	}
	if err := os.Symlink(filepath.Join(dir, "outside.txt"), filepath.Join(root, "out.txt")); err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(root)
	srv := httptest.NewServer(vmcPageFiles{root: real})
	defer srv.Close()
	for path, want := range map[string]string{
		"/": "text/html; charset=utf-8", "/index.html": "text/html; charset=utf-8", "/app.js": "text/javascript; charset=utf-8", "/mod.mjs": "text/javascript; charset=utf-8",
		"/style.css": "text/css; charset=utf-8", "/sub/pic.svg": "image/svg+xml", "/data.bin": "application/octet-stream",
	} {
		res, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != want || res.Header.Get("Last-Modified") != "" {
			t.Errorf("%s: %d %q, last modified %q", path, res.StatusCode, res.Header.Get("Content-Type"), res.Header.Get("Last-Modified"))
		}
	}
	for _, path := range []string{"/sub/", "/sub", "/.secret", "/.git/config", "/../outside.txt", "/sub/../../outside.txt", "/%2e%2e/outside.txt", "/out.txt", "/missing.png"} {
		req, _ := http.NewRequest("GET", srv.URL, nil)
		req.URL.Opaque = path // as asked, not cleaned on the way
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 404 {
			t.Errorf("%s was served (%d)", path, res.StatusCode)
		}
	}
	res, err := http.Post(srv.URL+"/index.html", "text/plain", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 405 {
		t.Errorf("a POST was answered %d", res.StatusCode)
	}
}

// ---------- keeping the page ----------

// A page keeps what it names and what those name: its stylesheet and the picture the stylesheet names (beside
// itself), its pictures, its script and the model the script loads, the files of a folder its code puts names
// together in, a link that stays in the project; never a file nothing names, a hidden one, a link out or a
// visual memory's folder.
func TestAVMCPageKeepsWhatItNamesAndNothingElse(t *testing.T) {
	proj := vmcPageProject(t, map[string]string{
		"site/index.html":           `<link rel="stylesheet" href="css/look.css"><img src="/img/big.png"><img srcset="img/a.png 1x, img/b.png 2x"><script src="js/game.js"></script><a href="linked.txt">x</a><img src="out.txt">`,
		"site/js/game.js":           `loader.load("models/ship.glb"); const run = n => "sprites/run_" + n + ".png";`,
		"site/models/ship.glb":      strings.Repeat("s", 400),
		"site/css/look.css":         "p{background:url(../img/paper.png)}",
		"site/img/big.png":          strings.Repeat("b", 600),
		"site/img/a.png":            "a",
		"site/img/b.png":            "b",
		"site/img/paper.png":        "paper",
		"site/img/unused.png":       "nothing names it",
		"site/sprites/run_0.png":    strings.Repeat("0", 50),
		"site/sprites/run_1.png":    strings.Repeat("1", 50),
		"site/notes/long.txt":       strings.Repeat("n", 300),
		"site/.secret":              "hidden",
		"site/.git/config":          "hidden",
		"site/node_modules/x/x.js":  "dependency",
		"site/old/vmc.json":         "{}",
		"site/old/rounds/0000/x":    "another visual memory",
		"site/renders/vmc/vmc.json": "{}",
		"other/elsewhere.txt":       "not the page's folder",
	})
	if err := os.Symlink(filepath.Join(proj, "other", "elsewhere.txt"), filepath.Join(proj, "site", "linked.txt")); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.txt")
	os.WriteFile(outside, []byte("outside the project"), 0o644)
	if err := os.Symlink(outside, filepath.Join(proj, "site", "out.txt")); err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(proj)
	rig := VMCRig{Kind: "page", Subject: "site/index.html", Dir: filepath.Join(real, "site", "renders", "vmc")}
	keep := func() (string, []string) {
		state := t.TempDir()
		sum, err := (vmcPageRenderer{}).Keep(context.Background(), proj, rig, state)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		filepath.WalkDir(state, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				rel, _ := filepath.Rel(state, p)
				got = append(got, filepath.ToSlash(rel))
			}
			return nil
		})
		slices.Sort(got)
		if s, _ := vmcStateSum(state); s != sum {
			t.Errorf("the state's sum isn't the one Keep gave")
		}
		return sum, got
	}
	sum1, got := keep()
	want := []string{"site/css/look.css", "site/img/a.png", "site/img/b.png", "site/img/big.png", "site/img/paper.png", "site/index.html", "site/js/game.js",
		"site/linked.txt", "site/models/ship.glb", "site/sprites/run_0.png", "site/sprites/run_1.png"}
	if !slices.Equal(got, want) {
		t.Errorf("kept %v\nwant %v", got, want)
	}
	if sum2, _ := keep(); sum2 != sum1 {
		t.Error("the same folder kept twice has two sums")
	}
	// A file nothing names, added or changed, changes nothing.
	os.WriteFile(filepath.Join(proj, "site", "notes", "new.txt"), []byte("more notes"), 0o644)
	os.WriteFile(filepath.Join(proj, "site", "img", "unused.png"), []byte("changed"), 0o644)
	if sum3, _ := keep(); sum3 != sum1 {
		t.Error("a file the page doesn't name changed its sum")
	}

	// Past what a page keeps: the page and what it names first, in the order named, the rest left out and
	// noted. Here the sprites (named last, as a folder) don't fit.
	size := func(rel string) int64 {
		st, err := os.Stat(filepath.Join(proj, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		return st.Size()
	}
	was := vmcPageKeepMost
	vmcPageKeepMost = 0
	for _, rel := range want[:9] {
		vmcPageKeepMost += size(rel)
	}
	vmcPageKeepMost += 20
	defer func() { vmcPageKeepMost = was }()
	_, got = keep()
	if want := append([]string{".vmc-page.json"}, want[:9]...); !slices.Equal(got, want) {
		t.Errorf("kept %v past the most\nwant %v", got, want)
	}
	state := t.TempDir()
	if _, err := (vmcPageRenderer{}).Keep(context.Background(), proj, rig, state); err != nil {
		t.Fatal(err)
	}
	var left vmcPageLeft
	if err := vmcReadJSON(filepath.Join(state, vmcPageKeptNote), &left); err != nil || left.Files != 2 || left.Bytes != 100 {
		t.Errorf("what was left out: %+v (%v)", left, err)
	}
}

// The folders a page's code puts names together in: a quoted folder, a name's start, a template's literal
// part; never a file's own folder, a link elsewhere or a bare slash.
func TestVMCPageFolderRefsAreWhereItsCodePutsNamesTogether(t *testing.T) {
	got := vmcPageFolderRefs(`const base = "assets/"; img.src = 'frames/run_' + i + '.png'; load(` + "`levels/${n}.json`" + `);
load("models/ship.glb"); fetch("https://example.com/api/"); s.split("/"); x = "./"; y = "../shared/";`)
	want := []string{"assets/", "frames/", "levels/", "../shared/"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestVMCPageQuotedAreThePathsInItsCode(t *testing.T) {
	got := vmcPageQuoted(`loader.load("models/ship.glb"); fetch('./data/levels.json?v=3'); const u = "https://example.com/a.png";
const s = ` + "`sprites/hero.png`" + `; const w = "two words.png"; el.className = "btn.primary-x";`)
	want := []string{"models/ship.glb", "data/levels.json", "sprites/hero.png"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestVMCPageRefsAreTheFilesItNames(t *testing.T) {
	got := vmcPageRefs(`<link href="css/a.css?v=2"><script src='/js/app.js'></script><img src=pic.png>
<img srcset="s/1.png 1x, s/2.png 2x"><a href="#top"></a><a href="https://example.com/x"></a><a href="//cdn.x/y.js"></a>
<div style="background: url('bg/sky%20blue.jpg')"></div><video poster="../poster.jpg"></video><a href="mailto:x@example.com"></a>`)
	want := []string{"css/a.css", "js/app.js", "pic.png", "s/1.png", "s/2.png", "poster.jpg", "bg/sky blue.jpg"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// ---------- pages that don't stop ----------

func TestAVMCPageThatNeverStopsIsTakenAfterItsTime(t *testing.T) {
	vmcPageNeedsChrome(t)
	busy := `<!doctype html><html><body><canvas id="c" width="300" height="150"></canvas><p id="n">0</p>
<style>p { animation: pulse 1s infinite alternate; } @keyframes pulse { to { opacity: 0.2; } }</style>
<script>let n = 0; const c = document.getElementById("c").getContext("2d");
(function f() { n++; c.fillStyle = "#" + Math.floor(Math.random() * 16777215).toString(16).padStart(6, "0"); c.fillRect(Math.random() * 290, Math.random() * 140, 10, 10);
document.getElementById("n").textContent = n; requestAnimationFrame(f); })();
setInterval(() => {}, 1);</script></body></html>`
	proj := vmcPageProject(t, map[string]string{"index.html": busy})
	t0 := time.Now()
	f1, v1 := vmcPageRendered(t, proj, vmcPageRig("index.html"))
	if d := time.Since(t0); d > 30*time.Second {
		t.Errorf("a page that never stops animating took %v", d)
	}
	f2, v2 := vmcPageRendered(t, proj, vmcPageRig("index.html"))
	if !vmcPageSamePixels(vmcPagePicture(t, v1, "desktop"), vmcPagePicture(t, v2, "desktop")) {
		t.Error("a page that never stops animating gave two pictures")
	}
	// Its first frame it ran itself; then 120, 2 s of its time.
	if a, b := vmcPagePartIn(t, f1, "p#n").Text, vmcPagePartIn(t, f2, "p#n").Text; a != "121" || b != "121" {
		t.Errorf("it ran %s and %s frames, not 1 and 120 more each time", a, b)
	}

	// A script that never stops working is stopped after the page's time, and the page taken.
	was := vmcPageSettleMost
	vmcPageSettleMost = 2 * time.Second
	defer func() { vmcPageSettleMost = was }()
	hang := `<!doctype html><html><body><h1 id="h">Before</h1><script>setTimeout(() => { document.getElementById("h").textContent = "Stuck"; for (;;) {} }, 400);</script></body></html>`
	t0 = time.Now()
	f, v := vmcPageRendered(t, vmcPageProject(t, map[string]string{"index.html": hang}), vmcPageRig("index.html"))
	if d := time.Since(t0); d > 25*time.Second {
		t.Errorf("a page whose script never stops took %v", d)
	}
	if !vmcPageNotesSay(f, "the page's script didn't stop working, so Chimera stopped it") {
		t.Errorf("it isn't noted that the script was stopped: %q", f.Notes)
	}
	vmcPagePicture(t, v, "desktop")
}

func TestAVMCPageWithAVideoThatPlaysByItselfIsPictured(t *testing.T) {
	vmcPageNeedsChrome(t)
	// A 2 s clip of a turning cube (Blender's, 320 × 180, H.264), kept as text.
	b64, err := os.ReadFile(filepath.Join("testdata", "vmc", "page", "cube.mp4.base64"))
	if err != nil {
		t.Fatal(err)
	}
	clip, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(string(b64)), ""))
	if err != nil {
		t.Fatal(err)
	}
	// A muted video that plays by itself, and one that only loads. Chrome draws nothing of a page whose
	// playing video has no frame yet, and the page takes in its first frame only as its time runs: held,
	// it was never pictured. Four at once, as on a busy computer, where the first frame comes late.
	page := `<!doctype html><html><body style="margin:0;background:#fff"><h1 id="title">A video</h1>
<video id="hero" src="cube.mp4" autoplay muted loop playsinline width="640" height="360"></video>
<video id="second" src="cube.mp4" muted preload="auto" width="320" height="180"></video>
<p id="clock"></p><script>setInterval(() => { document.getElementById("clock").textContent = Date.now(); }, 10);</script></body></html>`
	proj := vmcPageProject(t, map[string]string{"index.html": page, "cube.mp4": string(clip)})
	rig := vmcPageRig("index.html")
	const n = 4
	pics := make([]*image.NRGBA, n)
	facts := make([]VMCFacts, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	t0 := time.Now()
	for i := range n {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			state, views := filepath.Join(t.TempDir(), "state"), t.TempDir()
			r := vmcPageRenderer{}
			if _, errs[i] = r.Keep(ctx, proj, rig, state); errs[i] != nil {
				return
			}
			if facts[i], errs[i] = r.Render(ctx, state, rig, views); errs[i] != nil {
				return
			}
			pics[i], errs[i] = vmcReadPNG(filepath.Join(views, "desktop.clay.png"))
		}(i)
	}
	wg.Wait()
	t.Logf("%d renders at once took %v", n, time.Since(t0).Round(time.Millisecond))
	for i := range n {
		if errs[i] != nil {
			t.Fatalf("render %d of %d: %v", i+1, n, errs[i])
		}
		if i > 0 && !vmcPageSamePixels(pics[0], pics[i]) {
			t.Errorf("render %d of the page with videos differs from the first", i+1)
		}
		if len(facts[i].Notes) > 0 {
			t.Errorf("render %d has notes: %q", i+1, facts[i].Notes)
		}
	}
	// The video shows its first frame (the cube on black), and the page's clock stood still for it.
	hero := facts[0].Views["desktop"].Boxes["video#hero"]
	lit := 0
	for y := hero[1]; y < hero[1]+hero[3]; y++ {
		for x := hero[0]; x < hero[0]+hero[2]; x++ {
			if c := pics[0].NRGBAAt(x, y); c.R > 60 && c.R < 200 && c.G > 60 && c.B > 60 {
				lit++
			}
		}
	}
	if hero[2] != 640 || lit < 20000 {
		t.Errorf("the video shows no cube: its box %v, %d grey pixels", hero, lit)
	}
	if got := vmcPagePartIn(t, facts[0], "p#clock").Text; got != "1767268802000" {
		t.Errorf("the page's clock says %s at the end, not 2 s after its start", got)
	}
}

// An animated picture holds its first frame, and idle callbacks run with the page's frames: Chrome would
// move both on in real time, so each round showed another frame and counted other idle calls.
func TestAVMCPagesAnimatedPicturesAndIdleCallbacksHoldStill(t *testing.T) {
	vmcPageNeedsChrome(t)
	// 30 frames of their own colours, 20 ms each (a browser runs one of 10 ms or less at 100 ms).
	anim := &gif.GIF{LoopCount: 0}
	for i := range 30 {
		pal := color.Palette{color.NRGBA{uint8(40 + i*7), uint8(200 - i*5), uint8(i * 8), 255}}
		frame := image.NewPaletted(image.Rect(0, 0, 200, 120), pal)
		anim.Image, anim.Delay = append(anim.Image, frame), append(anim.Delay, 2)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, anim); err != nil {
		t.Fatal(err)
	}
	page := `<!doctype html><html><body style="margin:0;background:#fff"><img id="spin" src="spin.gif" width="200" height="120" alt="spinning">
<p id="idle">idle 0</p><script>let n = 0; (function idle() { n++; document.getElementById("idle").textContent = "idle " + n; requestIdleCallback(idle); })();
let worked = 0; requestIdleCallback((d) => { while (d.timeRemaining() > 0) worked++; document.title = worked; });</script></body></html>`
	proj := vmcPageProject(t, map[string]string{"index.html": page, "spin.gif": buf.String()})
	var first *image.NRGBA
	var idle string
	for i := range 3 {
		f, views := vmcPageRendered(t, proj, vmcPageRig("index.html"))
		pic := vmcPagePicture(t, views, "desktop")
		if i == 0 {
			first, idle = pic, vmcPagePartIn(t, f, "p#idle").Text
			if !vmcPageColourAt(pic, 100, 60, color.NRGBA{40, 200, 0, 255}) {
				t.Errorf("the animated picture shows %v, not its first frame", pic.NRGBAAt(100, 60))
			}
			continue
		}
		if !vmcPageSamePixels(first, pic) {
			t.Errorf("render %d of the page with an animated picture differs from the first", i+1)
		}
		if got := vmcPagePartIn(t, f, "p#idle").Text; got != idle {
			t.Errorf("the page's idle calls came to %q, then %q", idle, got)
		}
	}
}

// A page that always has a task waiting (a scheduler posting to itself through a MessageChannel, as some
// frameworks' do) never let its time run by itself, so it was never pictured: its time is moved on after a
// count of tasks. Chrome's own work on the page's thread counts too and runs in real time, so the page gets
// about as far each time, not always to the task: its count is compared within 10%, not its pictures.
func TestAVMCPageThatAlwaysHasWorkWaitingIsPictured(t *testing.T) {
	vmcPageNeedsChrome(t)
	page := `<!doctype html><html><body style="margin:0"><h1 id="count">0</h1><section style="height:1500px"><h2>Below</h2></section>
<script>let n = 0; const ch = new MessageChannel();
ch.port1.onmessage = () => { n++; if (n % 1000 === 0) document.getElementById("count").textContent = String(n); ch.port2.postMessage(0); };
ch.port2.postMessage(0);</script></body></html>`
	proj := vmcPageProject(t, map[string]string{"index.html": page})
	rig := vmcPageRig("index.html", VMCView{Name: "desktop", Kind: "viewport", Width: 1440, Height: 900}, VMCView{Name: "full", Kind: "full", Width: 1440, Height: 4000})
	t0 := time.Now()
	f1, v1 := vmcPageRendered(t, proj, rig)
	if d := time.Since(t0); d > 20*time.Second {
		t.Errorf("a page that always has work waiting took %v", d)
	}
	t0 = time.Now()
	f2, v2 := vmcPageRendered(t, proj, rig)
	if d := time.Since(t0); d > 20*time.Second {
		t.Errorf("a page that always has work waiting took %v the second time", d)
	}
	for _, v := range []string{"desktop", "full"} {
		vmcPagePicture(t, v1, v)
		vmcPagePicture(t, v2, v)
	}
	a, _ := strconv.Atoi(vmcPagePartIn(t, f1, "h1#count").Text)
	b, _ := strconv.Atoi(vmcPagePartIn(t, f2, "h1#count").Text)
	if a < 1000 || b < 1000 || math.Abs(float64(a-b)) > 0.1*float64(max(a, b)) {
		t.Errorf("its work came to %d, then %d", a, b)
	}
}

func TestEveryVMCPageLoadIsAFirstVisit(t *testing.T) {
	vmcPageNeedsChrome(t)
	// An app opened at its folder's top, as a site's server opens index.html; each window's load finds
	// nothing another stored.
	page := `<!doctype html><html><head><meta name="viewport" content="width=device-width, initial-scale=1"></head><body>
<h1 id="where"></h1><p id="visits"></p><script>
const n = Number(localStorage.getItem("visits") || 0) + 1; localStorage.setItem("visits", n); document.cookie = "seen=" + n;
document.getElementById("where").textContent = location.pathname;
document.getElementById("visits").textContent = "visit " + n + " " + (document.cookie.includes("seen=1") ? "first cookie" : "old cookie");
document.getElementById("visits").style.height = (n * 100) + "px"; document.getElementById("visits").style.margin = "0";
</script></body></html>`
	views := []VMCView{{Name: "desktop", Kind: "viewport", Width: 1440, Height: 900}, {Name: "phone", Kind: "viewport", Width: 390, Height: 844},
		{Name: "tablet", Kind: "viewport", Width: 820, Height: 1180}}
	f, _ := vmcPageRendered(t, vmcPageProject(t, map[string]string{"index.html": page}), vmcPageRig("index.html", views...))
	if got := vmcPagePartIn(t, f, "h1#where").Text; got != "/" {
		t.Errorf("index.html was opened at %q, not at its folder's top", got)
	}
	if got := vmcPagePartIn(t, f, "p#visits").Text; got != "visit 1 first cookie" {
		t.Errorf("the desktop's load says %q", got)
	}
	for _, v := range []string{"phone", "tablet"} {
		if b := f.Views[v].Boxes["p#visits"]; b[3] != 100 {
			t.Errorf("the %s's load found what an earlier load stored: its paragraph is %d px tall, not 100", v, b[3])
		}
	}
}

func TestAVMCPageThatOpensADialogIsAnswered(t *testing.T) {
	vmcPageNeedsChrome(t)
	page := `<!doctype html><html><body><h1 id="h">Before</h1><script>
setTimeout(() => { alert("Welcome back"); document.getElementById("h").textContent = confirm("Stay?") ? "Answered" : "Refused"; }, 200);
</script></body></html>`
	t0 := time.Now()
	f, _ := vmcPageRendered(t, vmcPageProject(t, map[string]string{"index.html": page}), vmcPageRig("index.html"))
	if d := time.Since(t0); d > 10*time.Second {
		t.Errorf("a page with dialogs took %v", d)
	}
	if got := vmcPagePartIn(t, f, "h1#h").Text; got != "Answered" {
		t.Errorf("the page's dialogs weren't answered OK: its heading says %q", got)
	}
	if !vmcPageNotesSay(f, `The page opened a dialog, answered OK: "Welcome back" and "Stay?".`) {
		t.Errorf("the dialogs aren't noted: %q", f.Notes)
	}
}

// ---------- the phone ----------

func TestThePhoneViewsBoxesDifferFromTheDesktops(t *testing.T) {
	vmcPageNeedsChrome(t)
	page := `<!doctype html><html><head><meta name="viewport" content="width=device-width, initial-scale=1"><style>
body { margin: 0; } .row { display: flex; } .row > div { flex: 1; height: 200px; }
@media (max-width: 600px) { .row { display: block; } }
#ua { height: 50px; } .phone #ua { height: 300px; }</style></head><body>
<div class="row"><div id="left" style="background: #c33"></div><div id="right" style="background: #33c"></div></div>
<div id="ua"></div>
<script>if (/iPhone/.test(navigator.userAgent) && navigator.maxTouchPoints > 0) document.body.classList.add("phone");</script></body></html>`
	views := []VMCView{{Name: "desktop", Kind: "viewport", Width: 1440, Height: 900}, {Name: "phone", Kind: "viewport", Width: 390, Height: 844}}
	f, pics := vmcPageRendered(t, vmcPageProject(t, map[string]string{"index.html": page}), vmcPageRig("index.html", views...))
	if b := f.Views["desktop"].Boxes["div#right"]; b != [4]int{720, 0, 720, 200} {
		t.Errorf("the right column on the desktop is %v", b)
	}
	if b := f.Views["phone"].Boxes["div#right"]; b != [4]int{0, 200, 390, 200} {
		t.Errorf("the right column on the phone is %v, not stacked under the left one", b)
	}
	// The phone's page knows it's on a phone with a touch screen; the desktop's doesn't.
	if d, p := f.Views["desktop"].Boxes["div#ua"], f.Views["phone"].Boxes["div#ua"]; d[3] != 50 || p[3] != 300 {
		t.Errorf("the page told by its user agent and touch is %d px tall on the desktop and %d on the phone, not 50 and 300", d[3], p[3])
	}
	if img := vmcPagePicture(t, pics, "phone"); img.Rect.Dx() != 390 || img.Rect.Dy() != 844 {
		t.Errorf("the phone's picture is %v", img.Rect.Size())
	}

	// Below the phone's window, something that fades in as it's scrolled to (see-through for now) is
	// outside the view all the same.
	fades := `<!doctype html><html><head><meta name="viewport" content="width=device-width, initial-scale=1"><style>body { margin: 0; }
#top { height: 1200px; } #later { height: 100px; opacity: 0; } #later.in { opacity: 1; }</style></head><body><div id="top"></div><div id="later"></div>
<script>new IntersectionObserver((es) => es.forEach((e) => e.isIntersecting && e.target.classList.add("in"))).observe(document.getElementById("later"));</script></body></html>`
	f, _ = vmcPageRendered(t, vmcPageProject(t, map[string]string{"index.html": fades}), vmcPageRig("index.html", views[1]))
	if _, in := f.Views["phone"].Boxes["div#later"]; in || !slices.Contains(f.Views["phone"].Out, "div#later") {
		t.Errorf("what fades in below the phone's window should be out of its view: boxes %v, out %v", f.Views["phone"].Boxes, f.Views["phone"].Out)
	}
	if !vmcPagePartIn(t, f, "div#later").Render {
		t.Error("what fades in as it's scrolled to wasn't shown in the facts: the desktop load scrolls through the page first")
	}

	// A page made for a computer only (no viewport line): a phone lays it out 980 px wide and shows it
	// smaller, and its boxes are in the picture's pixels.
	wide := `<!doctype html><html><head><style>body { margin: 0; } header { height: 100px; background: #222; }</style></head><body><header id="bar"></header></body></html>`
	f, _ = vmcPageRendered(t, vmcPageProject(t, map[string]string{"index.html": wide}), vmcPageRig("index.html", views[1]))
	if b := f.Views["phone"].Boxes["header#bar"]; b != [4]int{0, 0, 390, 40} {
		t.Errorf("a wide page's header on the phone is %v, not [0 0 390 40]", b)
	}
}

// ---------- through the command ----------

func TestAVMCPageGoesThroughTheCommand(t *testing.T) {
	vmcPageNeedsChrome(t)
	page, err := os.ReadFile(filepath.Join("skills", "landing-page", "templates", "landing-page.html"))
	if err != nil {
		t.Fatal(err)
	}
	proj := vmcPageProject(t, map[string]string{"site/index.html": string(page)})
	t0 := time.Now()
	code, out, errs := runVMC(t, "init", proj, "--subject", "site/index.html", "--json")
	if code != 0 {
		t.Fatalf("init exited %d: %s", code, errs)
	}
	t.Logf("init (setup and round 0) took %v", time.Since(t0).Round(time.Millisecond))
	l, err := OpenVMC(proj, "")
	if err != nil {
		t.Fatal(err)
	}
	if l.Rig.Kind != "page" || l.Rig.Main != "desktop" || len(l.Rig.Views) != 3+vmcPageSectionsMost {
		t.Fatalf("the rig: %+v", l.Rig)
	}
	for _, v := range l.Rig.Views {
		if !fileExists(l.ViewPath(0, v.Name, "clay")) {
			t.Errorf("round 0 has no picture of %s", v.Name)
		}
	}
	_ = out

	// Nothing changed and nothing asked: no round.
	code, out, errs = runVMC(t, "snap", proj, "--json")
	if code != 0 || !strings.Contains(out, `"fresh": false`) {
		t.Fatalf("a snap of the same page: %d %s %s", code, out, errs)
	}

	// Its heading's words changed.
	p := filepath.Join(proj, "site", "index.html")
	if err := os.WriteFile(p, bytes.Replace(page, []byte("<h1>Plan, ship and measure"), []byte("<h1>Plan and ship"), 1), 0o644); err != nil {
		t.Fatal(err)
	}
	t0 = time.Now()
	code, out, errs = runVMC(t, "snap", proj, "--asked", "make the heading shorter", "--json")
	if code != 0 {
		t.Fatalf("snap exited %d: %s", code, errs)
	}
	t.Logf("a snap took %v", time.Since(t0).Round(time.Millisecond))
	var r vmcRoundJSON
	if err := json.Unmarshal([]byte(out), &r); err != nil || r.N != 1 {
		t.Fatalf("snap gave %s (%v)", out, err)
	}
	f0, _ := l.Facts(0)
	f1, _ := l.Facts(1)
	h1 := "main > section > h1" // the one section without an id: its name holds whatever its heading says
	if vmcPagePartIn(t, f0, h1).TextHash == vmcPagePartIn(t, f1, h1).TextHash || !strings.HasPrefix(vmcPagePartIn(t, f1, h1).Text, "Plan and ship") {
		t.Error("the heading's new words weren't measured")
	}
	a, _ := vmcReadPNG(l.ViewPath(0, "desktop", "clay"))
	b, _ := vmcReadPNG(l.ViewPath(1, "desktop", "clay"))
	if vmcPageSamePixels(a, b) {
		t.Error("the desktop picture didn't change with the heading")
	}
}
