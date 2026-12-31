package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// Set 6 goes out as it did before set 7 came: definitions, notes and its seeing twin, byte for
// byte (hashed from the tree before Dec 9's change), so chats that started with it aren't read
// again by their servers.
func TestToolSetSixStaysAsItWent(t *testing.T) {
	s := EngineSpec{Name: "Fake Flash"}
	notes := "Notes the person keeps for their chats follow.\n\nAbout the person (their memory, written by them):\n- I model machines in Blender 5.2"
	skills := []string{"- platformer: a side view platform game"}
	for name, c := range map[string]struct{ got, want string }{
		"set 6's definitions":                       {sha(string(toolDefsFor(toolSetWeb))), "a40b4bee017e9731c0e02f00a800d5b94799dd4807aa2abb3c720adc50410435"},
		"set 6's note":                              {sha(s.modelNoteWith(toolSetWeb, skills, notes)), "54b975ee526004bdd09142a3c3b01f61a475ebcc8b26774dd5b5653481467deb"},
		"set 6's note, no notes":                    {sha(s.modelNoteWith(toolSetWeb, nil, "")), "a17a016f8d05328778e72586be69e2e8d03ba04f76008957de351cbb998d5ab3"},
		"set 6's seeing definitions":                {sha(string(toolDefsOf(toolSetWeb, true))), "854a87bfac64c8763c4e170b05cdf0e6094032db4fa23c096ff34b4928bf7d65"},
		"set 6's seeing note":                       {sha(s.modelNoteSees(toolSetWeb, true, skills, notes)), "35e566ba3c5452cded0814b2cf5a90f6039bfd614712a60806413814bdbb1111"},
		"set 6's seeing note, no notes":             {sha(s.modelNoteSees(toolSetWeb, true, nil, "")), "52bca830422c6132dff3f5501943442560416dcb384fe33e322f9160d7f1ba45"},
		"set 6's note, skills when called":          {sha(s.modelNoteStart(toolSetWeb, false, true, skills, notes)), "586ade977bfbba5b14d08e0c08daad928e69a0c03890441a0569c80500881b88"},
		"set 6's seeing note, skills when called":   {sha(s.modelNoteStart(toolSetWeb, true, true, skills, notes)), "5dc281565c64d5664e3479ec2508864107680007e8466d812825c0baf8f3d026"},
		"set 6's definitions, by its sight":         {sha(string(toolDefsOf(toolSetWeb, false))), "a40b4bee017e9731c0e02f00a800d5b94799dd4807aa2abb3c720adc50410435"},
		"set 6's seeing definitions, by its var":    {sha(string(engineToolDefsSeesWeb)), "854a87bfac64c8763c4e170b05cdf0e6094032db4fa23c096ff34b4928bf7d65"},
		"set 6's note, the words a set 7 one keeps": {sha(s.modelNoteSkillsFor(toolSetWeb, skills, notes)), "54b975ee526004bdd09142a3c3b01f61a475ebcc8b26774dd5b5653481467deb"},
	} {
		if c.got != c.want {
			t.Errorf("%s changed: %s", name, c.got)
		}
	}
	if toolSetOfNote(s.modelNoteWith(toolSetWeb, skills, notes)) != toolSetWeb || toolSetOfNote(s.modelNoteSees(toolSetWeb, true, nil, "")) != toolSetWeb {
		t.Error("set 6's notes don't read as set 6")
	}
}

// Set 7 is set 6's fourteen, the same bytes but for check_page's, which scrolls and says how tall
// the page is; its seeing twin swaps look_at's and check_page's; its note counts the same fourteen
// in words of its own, which no older note holds. New chats got it until set 8 (Dec 16). Fixed from
// its first release.
func TestToolSetSeven(t *testing.T) {
	s := EngineSpec{Name: "Fake Flash"}
	notes := "Notes the person keeps for their chats follow.\n\nAbout the person (their memory, written by them):\n- I model machines in Blender 5.2"
	skills := []string{"- platformer: a side view platform game"}
	if !slices.Equal(toolSetNames[toolSetScroll], toolSetNames[toolSetWeb]) {
		t.Fatalf("set 7's names: %v", toolSetNames[toolSetScroll])
	}
	type def struct {
		Function struct {
			Name       string `json:"name"`
			Parameters struct {
				Properties map[string]json.RawMessage `json:"properties"`
				Required   []string                   `json:"required"`
			} `json:"parameters"`
		} `json:"function"`
	}
	lines := func(b json.RawMessage) []string { return strings.Split(string(b), "\n") }
	six, seven, twin6, twin7 := lines(engineToolDefsWeb), lines(toolDefsFor(toolSetScroll)), lines(toolDefsOf(toolSetWeb, true)), lines(toolDefsOf(toolSetScroll, true))
	if len(seven) != len(six) || len(twin7) != len(six) {
		t.Fatalf("set 7 has %d lines, set 6 %d", len(seven), len(six))
	}
	for i := range six {
		isCheck := strings.Contains(six[i], `"name":"check_page"`)
		if (six[i] == seven[i]) == isCheck || (twin6[i] == twin7[i]) == isCheck {
			t.Errorf("line %d: set 7 should differ from set 6 only in check_page's: %.80s", i, seven[i])
		}
	}
	for name, b := range map[string]json.RawMessage{"set 7": toolDefsFor(toolSetScroll), "its seeing twin": toolDefsOf(toolSetScroll, true)} {
		var defs []def
		if err := json.Unmarshal(b, &defs); err != nil {
			t.Fatalf("%s isn't JSON: %v", name, err)
		}
		var names []string
		for _, d := range defs {
			names = append(names, d.Function.Name)
			if d.Function.Name != "check_page" {
				continue
			}
			p := d.Function.Parameters
			_, q := p.Properties["question"]
			if p.Properties["scroll_to"] == nil || p.Properties["full_page"] == nil || !slices.Equal(p.Required, []string{"path"}) || q == (name == "its seeing twin") {
				t.Errorf("%s's check_page: %v, required %v", name, p.Properties, p.Required)
			}
		}
		if !slices.Equal(names, toolSetNames[toolSetScroll]) {
			t.Errorf("%s offers %v", name, names)
		}
	}
	for _, d := range []string{checkPageScrollDef, checkPageScrollSeeingDef} {
		for _, want := range []string{"how tall it is", "1280 × 800 window at the top of the page", "#id", `\"index.html#pricing\"`, "3,200 pixels", "below any header fixed there"} {
			if !strings.Contains(d, want) {
				t.Errorf("set 7's check_page lacks %q", want)
			}
		}
	}
	// Its note: the count in its own words, what check_page does now, and the rest as set 6 says it.
	for _, sees := range []bool{false, true} {
		note := s.modelNoteSees(toolSetScroll, sees, skills, notes)
		if toolSetOfNote(note) != toolSetScroll || strings.Contains(note, toolsSentenceWeb) || !strings.Contains(note, toolsSentenceScroll+": list_files") ||
			!strings.Contains(note, "how tall it is") || !strings.Contains(note, "scrolled to any part of it, or as much of the page as fits in one picture") ||
			!strings.Contains(note, "web_search searches the web") || noteSees(note) != sees {
			t.Errorf("set 7's note (sees %v):\n%s", sees, note)
		}
		old := s.modelNoteSees(toolSetWeb, sees, skills, notes)
		if strings.Contains(old, toolsSentenceScroll) || strings.Contains(old, "how tall it is") || toolSetOfNote(old) != toolSetWeb {
			t.Errorf("set 6's note took set 7's words (sees %v)", sees)
		}
	}
	// Fixed from its first release (Dec 9).
	for name, c := range map[string]struct{ got, want string }{
		"set 7's definitions":           {sha(string(toolDefsFor(toolSetScroll))), "b35c8196da03b332da543f5d7c3b8a3b768167da6cb1536108452fd6fb2115d1"},
		"set 7's seeing definitions":    {sha(string(toolDefsOf(toolSetScroll, true))), "09bc429474c26fb989af7419c3b716a0aebe624e2ae9827975a6299729e019c9"},
		"set 7's note":                  {sha(s.modelNoteWith(toolSetScroll, skills, notes)), "d11045eda5a46674e80a756e60f0c72bef52b859193ec54a80da889976ef0e7d"},
		"set 7's note, no notes":        {sha(s.modelNoteWith(toolSetScroll, nil, "")), "14eca9e09016e616389f9eebf12faa53423570fd34584c035578332d240c483c"},
		"set 7's seeing note":           {sha(s.modelNoteSees(toolSetScroll, true, skills, notes)), "a7e03014409bb7482179147b8e09a8424d2a73540bc534613d061a62d0aaf29b"},
		"set 7's seeing note, no notes": {sha(s.modelNoteSees(toolSetScroll, true, nil, "")), "9b7ee359ea60b3e2f0624f48a51bbf9feb597e33da1dad28d219025c7d2dba53"},
	} {
		if c.got != c.want {
			t.Errorf("%s changed: %s", name, c.got)
		}
	}
	// A chat with set 6 can call check_page as it did; one with set 7 is told when it can't read
	// what it asked for, where set 6 takes no notice of it.
	folder := t.TempDir()
	for set, want := range map[int]string{toolSetWeb: "There's no `gone.html` in this chat's folder.", toolSetScroll: "Not checked: scroll_to is where to scroll"} {
		ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "Fake Flash", folder: folder, set: set}
		if res, _, bad := toolCall(t, ts, "check_page", `{"path": "gone.html", "scroll_to": {"y": 3}, "full_page": "maybe"}`); !bad || !strings.HasPrefix(res, want) {
			t.Errorf("set %d: %q", set, res)
		}
	}
}

// What set 7's check_page is asked for: scroll_to as a selector or pixels (a number, or a string of
// one), the words top and bottom, full_page as a yes or no, and a #id on the path, unless the
// file's own name has the #.
func TestCheckPageScrollArgs(t *testing.T) {
	folder := t.TempDir()
	os.WriteFile(filepath.Join(folder, "c#d.html"), []byte("<p>hi</p>"), 0o644)
	ts := &toolSet{folder: folder, set: toolSetScroll}
	for args, want := range map[string]struct {
		path string
		ask  scrollAsk
		bad  string
	}{
		`{"path": "a.html"}`:                                    {path: "a.html"},
		`{"path": "a.html#pricing"}`:                            {path: "a.html", ask: scrollAsk{id: "pricing"}},
		`{"path": "site/a.html#%E2%9C%93 "}`:                    {path: "site/a.html", ask: scrollAsk{id: "✓"}},
		`{"path": "c#d.html"}`:                                  {path: "c#d.html"},
		`{"path": "a.html#"}`:                                   {path: "a.html"},
		`{"path": "a.html", "scroll_to": 2400}`:                 {path: "a.html", ask: scrollAsk{y: 2400, hasY: true}},
		`{"path": "a.html", "scroll_to": "2400px"}`:             {path: "a.html", ask: scrollAsk{y: 2400, hasY: true}},
		`{"path": "a.html", "scroll_to": "1e3"}`:                {path: "a.html", ask: scrollAsk{y: 1000, hasY: true}},
		`{"path": "a.html", "scroll_to": -5}`:                   {path: "a.html", ask: scrollAsk{hasY: true}},
		`{"path": "a.html", "scroll_to": " #pricing .x "}`:      {path: "a.html", ask: scrollAsk{sel: "#pricing .x"}},
		`{"path": "a.html", "scroll_to": "Top"}`:                {path: "a.html", ask: scrollAsk{hasY: true}},
		`{"path": "a.html", "scroll_to": "bottom"}`:             {path: "a.html", ask: scrollAsk{y: 1<<31 - 1, hasY: true, bottom: true}},
		`{"path": "a.html", "scroll_to": ""}`:                   {path: "a.html"},
		`{"path": "a.html", "scroll_to": null}`:                 {path: "a.html"},
		`{"path": "a.html", "full_page": "yes"}`:                {path: "a.html", ask: scrollAsk{full: true}},
		`{"path": "a.html", "full_page": false}`:                {path: "a.html"},
		`{"path": "a.html#x", "scroll_to": "#y"}`:               {path: "a.html", ask: scrollAsk{id: "x", sel: "#y", idToo: true}},
		`{"path": "a.html", "scroll_to": true}`:                 {path: "a.html", bad: "Not checked: scroll_to is where to scroll"},
		`{"path": "a.html", "full_page": "maybe"}`:              {path: "a.html", bad: "Not checked: full_page is true or false."},
		`{"path": "a.html", "scroll_to": ["#a"]}`:               {path: "a.html", bad: "Not checked: scroll_to is where to scroll"},
		`{"path": "a.html", "scroll_to": "#a", "full_page": 1}`: {path: "a.html", ask: scrollAsk{sel: "#a", full: true}},
	} {
		var a toolArgs
		if err := json.Unmarshal([]byte(args), &a); err != nil {
			t.Fatalf("%s: %v", args, err)
		}
		sa, p, bad := ts.scrollArgs(a)
		if want.bad != "" {
			if !strings.HasPrefix(bad, want.bad) {
				t.Errorf("%s: bad %q", args, bad)
			}
			continue
		}
		if bad != "" || p != want.path || sa != want.ask {
			t.Errorf("%s: %q %+v %q, want %q %+v", args, p, sa, bad, want.path, want.ask)
		}
	}
	for ask, want := range map[scrollAsk]string{{sel: "#pricing"}: " at `#pricing`", {id: "faq"}: " at `#faq`", {y: 2400, hasY: true, full: true}: " at 2,400 px (full page)",
		{hasY: true}: "", {bottom: true, hasY: true}: " at its bottom", {full: true}: " (full page)"} {
		if got := ask.at(); got != want {
			t.Errorf("%+v: %q", ask, got)
		}
	}
}

// full_page's copy for a model is as big as fits in one picture's budget, each side a multiple of
// 32: half size for all 3,200 pixels, larger for less, smaller for an engine that takes less.
func TestWholeCopyFitsOnePicture(t *testing.T) {
	pl := &pagePlace{from: 0, to: 3200}
	for _, c := range []struct{ h, budget, w2, h2 int }{{3200, 1000, 640, 1600}, {2400, 1000, 736, 1376}, {1400, 1000, 960, 1056}, {3200, 512, 448, 1152}} {
		img := image.NewRGBA(image.Rect(0, 0, 1280, c.h))
		got := wholeCopy(img, pl, c.budget)
		if got == nil || got.w != c.w2 || got.h != c.h2 || got.w%32 != 0 || got.h%32 != 0 || (got.w/32)*(got.h/32) > c.budget {
			t.Fatalf("1280 × %d in %d: %+v", c.h, c.budget, got)
		}
		if cfg, err := jpeg.DecodeConfig(bytes.NewReader(got.data)); err != nil || cfg.Width != got.w || cfg.Height != got.h {
			t.Fatalf("its JPEG: %v %+v", err, cfg)
		}
		if pictureTokens(got.w, got.h, 1024) > pageFullTokens+2 {
			t.Fatalf("it takes %d tokens", pictureTokens(got.w, got.h, 1024))
		}
	}
	if c := wholeCopy(image.NewRGBA(image.Rect(0, 0, 1280, 3200)), pl, 1000); !strings.Contains(c.says, "0 to 3,200 pixels down the page, at half its size") {
		t.Fatalf("it says %q", c.says)
	}
}

// A long page, as the Dec 8 test chat's site was: a header fixed to the top of the window, a part
// that fades in when it's scrolled to, and a magenta marker 2,100 pixels down, well below the
// window's 800.
const belowTheFoldPage = `<!doctype html><html><head><meta charset="utf-8"><title>Long page</title><style>
*{box-sizing:border-box}
body{margin:0;font:22px sans-serif;color:#111;background:#fff}
header{position:fixed;top:0;left:0;right:0;height:60px;background:#202020;color:#fff;z-index:5;padding:14px 40px}
section,footer{padding:100px 40px 0}
section{height:1000px}
#fleet{background:#dde6f3}
#pricing{background:#0a7d32;color:#fff}
footer{height:500px;background:#303030;color:#fff}
#marker{width:400px;height:200px;background:#ff00ff;color:#000}
.reveal{width:300px;height:100px;background:#ff8800;opacity:0;transition:opacity .2s}
.reveal.in{opacity:1}
h1,h2,p{margin:0}
</style></head><body>
<header>Acme Rentals</header>
<section id="top"><h1>Boom lifts and loaders</h1></section>
<section id="fleet"><div class="reveal">Forty machines</div></section>
<section id="pricing"><div id="marker">MARKER BELOW THE FOLD</div></section>
<footer id="contact">Call us any day.</footer>
<script>
const io = new IntersectionObserver((es) => es.forEach((e) => { if (e.isIntersecting) e.target.classList.add("in"); }), { threshold: 0.5 });
document.querySelectorAll(".reveal").forEach((x) => io.observe(x));
</script></body></html>
`

// pngAt decodes a PNG screenshot.
func pngAt(t *testing.T, file string) image.Image {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// near says whether a pixel is about a colour (a JPEG's are only about).
func near(c color.Color, r, g, b uint8) bool {
	cr, cg, cb, _ := c.RGBA()
	d := func(x uint32, y uint8) bool { v := int(x>>8) - int(y); return v > -48 && v < 48 }
	return d(cr, r) && d(cg, g) && d(cb, b)
}

// magentaIn counts the marker's pixels in a picture.
func magentaIn(img image.Image) int {
	n := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y += 2 {
		for x := b.Min.X; x < b.Max.X; x += 2 {
			if near(img.At(x, y), 255, 0, 255) {
				n++
			}
		}
	}
	return n
}

// newestShot is the newest screenshot check_page kept.
func newestShot(t *testing.T, data string) string {
	t.Helper()
	shots, _ := filepath.Glob(filepath.Join(data, "page-checks", "*.png"))
	if len(shots) == 0 {
		t.Fatal("no screenshot was kept")
	}
	slices.Sort(shots)
	return shots[len(shots)-1]
}

// Set 7's check_page sees below the fold, in a real headless Chrome: scrolled to a selector, to a
// #id on the path or a number of pixels, the marker 2,100 pixels down is in its screenshot, below
// the fixed header; full_page puts the page's windows together with the header once and the part
// that fades in shown; and it says how tall the page is. Set 6 goes on as before Dec 9: the same
// page gives what it gave then, word for word, scroll_to and full_page unread and a #id not taken.
func TestCheckPageSeesBelowTheFold(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here: check_page needs one")
	}
	folder := t.TempDir()
	os.WriteFile(filepath.Join(folder, "long.html"), []byte(belowTheFoldPage), 0o644)
	before := chromeProcesses()
	norm := func(s string) string {
		s = regexp.MustCompile(`it loaded in [0-9.]+ m?s`).ReplaceAllString(s, "it loaded in …")
		return regexp.MustCompile("at `/[^`]+\\.png`").ReplaceAllString(s, "at `…`")
	}

	// Set 6, as the tree before Dec 9 answered it.
	old := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "Fake Flash", folder: folder, set: toolSetWeb}
	const was = "Opened `long.html` in a hidden Chrome on this computer (1280 × 800), as the chat shows pages: it loaded in …, then it ran for 1 second.\nTitle: \"Long page\"\n" +
		"On it: 89 characters of text (\"Acme Rentals Boom lifts and loaders Forty machines MARKER BELOW THE FOLD Call us any day.\"); 15 elements in all.\n" +
		"No script errors, console errors or failed loads.\nNothing looked at the screenshot: there's no vision model on this computer (Chimera looks with a qwen3.8, or a Qwen 4 that sees, from Ollama).\n" +
		"The screenshot is kept outside the chat's folder, at `…`."
	for _, args := range []string{`{"path": "long.html", "wait_seconds": 0.5}`, `{"path": "long.html", "wait_seconds": 0.5, "scroll_to": "#marker", "full_page": true}`} {
		res, shown, bad := toolCall(t, old, "check_page", args)
		if bad || norm(res) != was || shown != "Checked `long.html`: no errors" {
			t.Fatalf("set 6, %s (%s):\n%s", args, shown, res)
		}
		if n := magentaIn(pngAt(t, newestShot(t, old.app.dataDir))); n != 0 {
			t.Fatalf("set 6's screenshot shows the marker (%d pixels)", n)
		}
	}
	if res, shown, bad := toolCall(t, old, "check_page", `{"path": "long.html#marker"}`); !bad || res != "There's no `long.html#marker` in this chat's folder. Close to it: `long.html`." || shown != "Couldn't check `long.html#marker`" {
		t.Fatalf("set 6 and a #id: %q (%s)", res, shown)
	}

	// Set 7, looking at the top: how tall it is, and that there's more below.
	data := t.TempDir()
	ts := &toolSet{app: &App{dataDir: data}, engine: "Fake Flash", folder: folder, set: toolSetScroll}
	var said []string
	ts.status = func(s string) { said = append(said, s) }
	res, shown, bad := toolCall(t, ts, "check_page", `{"path": "long.html", "wait_seconds": 0.5}`)
	if bad || shown != "Checked `long.html`: no errors" || !strings.Contains(res, "It's 3,500 pixels tall.\nThe screenshot is of the window at its top, 0 to 800. "+
		"Below that there's 2,700 pixels more: scroll_to (a selector, or pixels down) or full_page shows it.\n") || strings.Contains(res, "The text in the screenshot") {
		t.Fatalf("the top (%s):\n%s", shown, res)
	}
	if n := magentaIn(pngAt(t, newestShot(t, data))); n != 0 {
		t.Fatalf("the top's screenshot shows the marker (%d pixels)", n)
	}

	// Scrolled to it by a selector, and by the #id on its path: just below the fixed header.
	for args, who := range map[string]string{`{"path": "long.html", "scroll_to": "#marker", "wait_seconds": 0.5}`: "scroll_to `#marker`",
		`{"path": "long.html#marker", "wait_seconds": 0.5}`: "The #marker on its path"} {
		said = nil
		res, shown, bad := toolCall(t, ts, "check_page", args)
		for _, want := range []string{"It's 3,500 pixels tall.\n" + who + " took it to `div#marker`, 200 pixels tall, now 60 pixels down the window, just below `header`, which is fixed there " +
			"(a link to it would leave `header` over its top 60 pixels).\nThe screenshot shows 2,040 to 2,840. Below that there's 660 pixels more.\n",
			`The text in the screenshot: "Acme Rentals MARKER BELOW THE FOLD"`} {
			if !strings.Contains(res, want) {
				t.Errorf("%s lacks %q:\n%s", args, want, res)
			}
		}
		if bad || shown != "Checked `long.html` at `#marker`: no errors" || !slices.Contains(said, "Scrolling long.html at `#marker`…") {
			t.Fatalf("%s: %s, said %q", args, shown, said)
		}
		shot := pngAt(t, newestShot(t, data))
		if b := shot.Bounds(); b.Dx() != 1280 || b.Dy() != 800 || !near(shot.At(200, 150), 255, 0, 255) || !near(shot.At(200, 70), 255, 0, 255) || !near(shot.At(640, 30), 0x20, 0x20, 0x20) || magentaIn(shot) < 15000 {
			t.Fatalf("%s: its screenshot (%v) doesn't show the marker below the header", args, shot.Bounds())
		}
	}

	// A number of pixels, as a string: the marker 100 pixels down the window.
	res, shown, _ = toolCall(t, ts, "check_page", `{"path": "long.html", "scroll_to": "2000", "wait_seconds": 0.5}`)
	if !strings.Contains(res, "It was scrolled 2,000 pixels down.\nThe screenshot shows 2,000 to 2,800. Below that there's 700 pixels more.\n") || shown != "Checked `long.html` at 2,000 px: no errors" {
		t.Fatalf("2,000 pixels (%s):\n%s", shown, res)
	}
	if shot := pngAt(t, newestShot(t, data)); !near(shot.At(200, 150), 255, 0, 255) || near(shot.At(200, 90), 255, 0, 255) {
		t.Fatal("2,000 pixels down, the marker isn't where it should be")
	}

	// Nothing there: said so, with the ids it has.
	res, _, bad = toolCall(t, ts, "check_page", `{"path": "long.html", "scroll_to": "#pricng", "wait_seconds": 0.5}`)
	if bad || !strings.Contains(res, "scroll_to `#pricng` matches nothing on the page. Its ids: #top, #fleet, #pricing, #marker, #contact.\nThe screenshot is of the window at its top, 0 to 800.") {
		t.Fatalf("a selector that matches nothing:\n%s", res)
	}

	// The whole page: 3,200 pixels of it from five windows, the header once, the faded-in part shown.
	said = nil
	res, shown, bad = toolCall(t, ts, "check_page", `{"path": "long.html", "full_page": true, "wait_seconds": 0.5}`)
	if bad || shown != "Checked `long.html` (full page): no errors" || !strings.Contains(res, "It's 3,500 pixels tall.\nThe screenshot shows 0 to 3,200 pixels down, put together from 5 windows taken as it was scrolled down. Below that there's 300 pixels more.\n") ||
		!slices.Contains(said, "Taking 3,200 pixels of long.html a window at a time…") {
		t.Fatalf("the whole page (%s, said %q):\n%s", shown, said, res)
	}
	whole := pngAt(t, newestShot(t, data))
	switch b := whole.Bounds(); {
	case b.Dx() != 1280 || b.Dy() != 3200:
		t.Fatalf("the whole page's screenshot is %v", b)
	case !near(whole.At(200, 2200), 255, 0, 255) || near(whole.At(200, 2050), 255, 0, 255):
		t.Fatal("the whole page's screenshot doesn't show the marker where it is")
	case !near(whole.At(640, 30), 0x20, 0x20, 0x20):
		t.Fatal("the header isn't at its top")
	case !near(whole.At(640, 1230), 0xdd, 0xe6, 0xf3) || !near(whole.At(640, 630), 255, 255, 255) || !near(whole.At(640, 2430), 0x0a, 0x7d, 0x32):
		t.Fatal("the header shows again where windows meet")
	case !near(whole.At(100, 1150), 0xff, 0x88, 0x00):
		t.Fatal("the part that fades in as it's scrolled to isn't shown")
	}
	// From where it's scrolled to: the rest of it.
	res, _, _ = toolCall(t, ts, "check_page", `{"path": "long.html", "full_page": true, "scroll_to": 1500, "wait_seconds": 0.5}`)
	if !strings.Contains(res, "It was scrolled 1,500 pixels down.\nThe screenshot shows 1,500 to 3,500 pixels down, put together from 3 windows taken as it was scrolled down.\n") ||
		!strings.Contains(res, `The text in the screenshot: "Acme Rentals MARKER BELOW THE FOLD Call us any day."`) {
		t.Fatalf("the rest of it:\n%s", res)
	}
	if b := pngAt(t, newestShot(t, data)).Bounds(); b.Dx() != 1280 || b.Dy() != 2000 {
		t.Fatalf("the rest of it is %v", b)
	}

	// An engine that sees is shown the screenshot itself: a window at 1024 × 640 (642 tokens, as
	// before), the whole page at half size in one picture (1,002 tokens).
	a := &App{dataDir: t.TempDir()}
	a.sessions = NewSessionStore(a.dataDir)
	sess := a.sessions.New()
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	sts := &toolSet{app: a, engine: "Fake Flash", folder: folder, set: toolSetScroll, sees: true, pictures: a.picturesOf(sess.ID), limit: 1024}
	shownCopy := func(what string, w, h, tokens int) image.Image {
		t.Helper()
		p := sts.lastPic
		if p == nil || p.W != w || p.H != h || p.Tokens != tokens {
			t.Fatalf("%s: shown %+v", what, p)
		}
		b, err := a.sessions.Copy(sess.ID, p.Sum)
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	res, _, _ = toolCall(t, sts, "check_page", `{"path": "long.html#marker", "wait_seconds": 0.5}`)
	if !strings.Contains(res, "Above is a screenshot of it, shown to you at 1024 × 640 pixels (the page ran at 1280 × 800).") || strings.Contains(res, "Nothing looked") {
		t.Fatalf("seen, a window:\n%s", res)
	}
	if img := shownCopy("a window", 1024, 640, 642); !near(img.At(160, 120), 255, 0, 255) {
		t.Fatal("the window shown doesn't have the marker")
	}
	sts.lastPic = nil
	res, _, _ = toolCall(t, sts, "check_page", `{"path": "long.html", "full_page": true, "wait_seconds": 0.5}`)
	if !strings.Contains(res, "Above is a screenshot of it, shown to you at 640 × 1600 pixels: 0 to 3,200 pixels down the page, at half its size (it ran in a 1280 × 800 window).") {
		t.Fatalf("seen, the whole page:\n%s", res)
	}
	if img := shownCopy("the whole page", 640, 1600, 1002); !near(img.At(100, 1100), 255, 0, 255) || !near(img.At(50, 575), 0xff, 0x88, 0x00) {
		t.Fatal("the whole page shown doesn't have the marker, or the part that fades in")
	}
	// With no screenshot kept (where they go is a file), a chat that doesn't see hears of the window
	// and of no screenshot, as before.
	nowhere := &App{dataDir: t.TempDir()}
	os.WriteFile(filepath.Join(nowhere.dataDir, "page-checks"), []byte("in the way"), 0o644)
	nts := &toolSet{app: nowhere, engine: "Fake Flash", folder: folder, set: toolSetScroll}
	for args, want := range map[string]string{`{"path": "long.html#marker", "wait_seconds": 0.5}`: "The window showed 2,040 to 2,840. Below that there's 660 pixels more.\nThe text there: \"Acme Rentals MARKER BELOW THE FOLD\"",
		`{"path": "long.html", "full_page": true, "wait_seconds": 0.5}`: "It was scrolled down from 0 to 3,200 pixels a window at a time. Below that there's 300 pixels more."} {
		if res, _, _ := toolCall(t, nts, "check_page", args); strings.Contains(res, "screenshot") || !strings.Contains(res, want) {
			t.Errorf("none kept, %s:\n%s", args, res)
		}
	}
	time.Sleep(300 * time.Millisecond)
	if n := chromeProcesses(); n > before {
		t.Fatalf("%d hidden Chromes are still running", n-before)
	}
}

// check_page opens a page with a query on its path, as a link to it would, for the page's own
// scripts to read (Dec 21 2026: Qwen3.8 Flash Next tried index.html?nopost twice that night and was
// refused), in every set that has check_page; set 10's definition says so. A #id after the query
// still goes to the page in the sets that scroll.
func TestCheckPageTakesAQuery(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here: check_page needs one")
	}
	folder := t.TempDir()
	os.WriteFile(filepath.Join(folder, "q.html"), []byte(`<!doctype html><title>q</title><body><div id="top">Query page</div>`+
		`<script>document.title = "query " + location.search + " hash " + location.hash;</script>`), 0o644)
	for _, set := range []int{toolSetMake, toolSetThink} {
		ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "Fake Flash", folder: folder, set: set}
		res, shown, bad := toolCall(t, ts, "check_page", `{"path": "q.html?nopost", "wait_seconds": 0.5}`)
		if bad || !strings.Contains(res, "Opened `q.html?nopost` in a hidden Chrome") || !strings.Contains(res, `Title: "query ?nopost hash"`) || shown != "Checked `q.html?nopost`: no errors" {
			t.Fatalf("set %d (%s):\n%s", set, shown, res)
		}
	}
	ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "Fake Flash", folder: folder, set: toolSetThink}
	if res, _, bad := toolCall(t, ts, "check_page", `{"path": "q.html?level=2 b#top", "wait_seconds": 0.5}`); bad || !strings.Contains(res, `Title: "query ?level=2%20b hash #top"`) {
		t.Fatalf("with a #id too:\n%s", res)
	}
	if res, _, bad := toolCall(t, ts, "check_page", `{"path": "gone.html?x"}`); !bad || !strings.Contains(res, "gone.html") || strings.Contains(res, "gone.html?x") {
		t.Fatalf("a page that isn't there: %s", res)
	}
}
