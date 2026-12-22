package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// walkedSite writes a site into a folder of its own and walks through it.
func walkedSite(t *testing.T, files map[string]string) siteWalk {
	t.Helper()
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := walkSite(context.Background(), dir, sitePages(dir), false, nil)
	if s.Why != "" || len(s.Short) > 0 {
		t.Fatalf("the walk: %q, %q", s.Why, s.Short)
	}
	return s
}

const (
	walkTestCSS = `body::after{content:"";position:fixed;inset:0;background:linear-gradient(#fff,#999);opacity:.05;pointer-events:none}
.sky{position:relative;background:#14181c;color:#fff;padding:20px} .sky::before{content:"";position:absolute;inset:0;background:linear-gradient(#eef3f6,#dfe6ea)} .sky p{position:relative}
*{box-sizing:border-box} body{font:17px/1.5 sans-serif;margin:0;color:#222;background:#fff} main,header{padding:20px;max-width:1100px;margin:0 auto}
nav a,.b,button{display:inline-block;padding:12px 16px;min-height:44px;min-width:44px;font:inherit} .b,button{background:#134;color:#fff;border:0;border-radius:6px}
input,select,textarea{font:inherit;padding:10px;border:1px solid #888;border-radius:4px;max-width:100%} figure{margin:0} img{max-width:100%;height:auto;display:block}`
	walkTestHead = `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>%s</title><link rel="stylesheet" href="s.css"></head><body>`
	walkTestNav  = `<header><nav><a href="index.html">Home</a> <a href="looks.html">Looks</a> <a href="press.html">Press</a> <a href="forms.html">Forms</a> <a href="waits.html">Waits</a></nav></header>`
)

func walkTestPage(name, body string) string {
	return fmt.Sprintf(walkTestHead, name) + walkTestNav + "<main><h1>" + name + "</h1>" + body + "</main></body></html>"
}

// Each fault a visitor would meet is found, on its page, and nothing else is said of it.
func TestTheWalkFindsWhatAVisitorWould(t *testing.T) {
	dot, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAoAAAAKCAYAAACNMs+9AAAAFUlEQVR42mNk+M9Qz0AEYBxVSF+FABJADveWkH6oAAAAAElFTkSuQmCC") // 10 x 10
	five := func(cell string, n int) string { return strings.Repeat(cell, n) }
	s := walkedSite(t, map[string]string{
		"s.css":    walkTestCSS,
		"dot.png":  string(dot),
		"dot2.png": string(dot),
		"index.html": walkTestPage("Home", `<p>Welcome to the valley.</p><p><a href="nowhere.html">The mill</a> and <a href="looks.html#cellar">the cellar</a></p>
<h2 id="twice">One</h2><p id="twice">Two</p><p>The river is <em>high</em> &lt;em&gt;tonight&lt;/em&gt;.</p>`),
		"looks.html": walkTestPage("Looks", `<img src="gone.png" alt="a mill"><img src="dot.png" alt="a dot" style="width:300px;height:120px">
<p style="color:#ddd">These words can hardly be read at all.</p><button></button><p><input type="text" aria-label="Your town" style="all:revert"></p>
<figure style="margin:0 40px"><img src="dot2.png" alt="a dot" style="width:200px"></figure>
<ul style="list-style:none;padding:0">`+five(`<li class="news" style="display:grid;grid-template-columns:170px 1fr;gap:20px"><p style="grid-column:2">Dec 1</p><p style="grid-column:2">The mill opens.</p></li>`, 3)+`</ul>
<div class="tiles" style="display:grid;grid-template-columns:repeat(3,1fr);gap:16px">`+five(`<div class="tile" style="background:#eee;padding:20px">A tile</div>`, 7)+`</div>
<p title="the mill's <b>wheel</b>">A wheel.</p><p data-say="turns all day>and all night" class="note" data-of="the mill" "x">A quote too many.</p>
<div style="background:linear-gradient(90deg,#e8e8e8,#334);padding:20px;color:#fff"><p class="pale">White words over a light sky that goes dark at its far end, where they can be read again</p></div>
<div style="position:relative;background:#14181c;padding:20px;color:#fff"><div aria-hidden="true" style="position:absolute;inset:0"><img src="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='600' height='400'%3E%3Crect width='600' height='400' fill='%23dde6ea'/%3E%3C/svg%3E" alt="" style="width:100%;height:100%;object-fit:cover"></div><div style="position:relative;z-index:2"><p class="laid">White words on a pale picture that's laid over a dark colour</p></div></div>
<button class="go" type="button" onclick="this.textContent='Thank you'" style="background:#246;color:#fff;border:0;padding:12px 20px">Send it to us</button><p class="note" style="margin:0">We read every letter, and answer within a week.</p>
<div><blockquote style="margin:0;padding:12px;border-left:3px solid #246;background:#e8edf0">The mill was here before the town.</blockquote></div><p class="after" style="margin:0;line-height:1.8">It was built for the river, and the river has moved since.</p>
<div class="sky"><p class="under">White words under a pale sky painted before them</p></div><div class="ledger">`+five(`<div>One line of it</div>`, 4)+`</div>`),
		"press.html": walkTestPage("Press", `<button class="idle" type="button">Show the map</button> <button id="bad" type="button" onclick="openMap()">Open the map</button>
<div style="position:relative;height:60px"><button id="low" type="button" onclick="this.textContent='Pressed'">Lower one</button><div class="veil" style="position:absolute;inset:0;background:rgba(0,0,0,.01)"></div></div>
<button class="more" type="button" aria-expanded="false" onclick="this.setAttribute('aria-expanded','true');document.getElementById('file').hidden=false">Open the file</button><p id="file" hidden>All there is about her.</p>
<button id="plate" type="button" onclick="document.getElementById('box').style.display='block'">Plate one</button><div id="box" class="lightbox" style="display:none;position:fixed;inset:0;background:#111;color:#fff">A plate</div>`),
		"forms.html": walkTestPage("Forms", `<form id="order"><label>Name <input name="who"></label><div data-v="radios">Which</div><button>Order</button></form>
<div style="height:1400px"></div><form id="news" class="late"><label>E-mail <input name="mail" type="text"></label><label>Leave this field empty <input name="town2"></label><button>Sign up</button><p class="said"></p></form>
<form id="ask"><label>Question <input name="q" required></label><button>Ask</button></form>
<form id="away" action="/take" method="post"><label>Town <input name="town" required></label><button>Send it</button></form>
<script>
document.getElementById("order").addEventListener("submit", (e) => { e.preventDefault(); document.querySelector("[data-v]").value.trim(); });
document.getElementById("news").addEventListener("submit", (e) => { e.preventDefault(); e.target.querySelector(".said").textContent = "Thank you, you're on the list."; });
const late = document.querySelector(".late"); late.style.cssText = "opacity:0;transition:opacity .5s"; new IntersectionObserver((es) => { if (es[0].isIntersecting) late.style.opacity = 1; }).observe(late);
document.getElementById("ask").addEventListener("submit", (e) => e.preventDefault());
</script>`),
		"waits.html": walkTestPage("Waits", `<p>The first lines show.</p><section class="late" style="opacity:0"><h2>Later</h2><p>These words wait for a script that shows them as the page is scrolled, and nobody wrote it.</p></section>
<div class="band" style="width:700px;background:#eee">A band wider than a phone.</div>`),
		"phone.html": `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Phone</title><link rel="stylesheet" href="s.css">
<style>@media(max-width:700px){nav{display:none}} .menu{display:none} @media(max-width:700px){.menu{display:inline-block}}</style></head><body>` + strings.Replace(walkTestNav, "<nav>", `<button class="menu" type="button" onclick="this.blur()">Menu</button><nav>`, 1) + `<div aria-hidden="true" class="grain" style="position:fixed;inset:-50%;opacity:.05;background:repeating-linear-gradient(#000 0 1px,#fff 1px 3px);pointer-events:none"></div><main><h1 style="font-size:84px">Katabasis</h1><p>Words.</p></main></body></html>`,
	})
	want := map[string][]string{
		"index.html": {"link", "link", "raw", "dup"},
		"looks.html": {"missing", "raw", "stretched", "faint", "blank", "plain", "margins", "hole", "orphan", "torn", "class", "backdrop", "backdrop", "backdrop", "tight", "tight"},
		"press.html": {"dead", "press", "under", "still", "stays"},
		"forms.html": {"form", "emptyok", "trap", "formdead", "formgoes"},
		"waits.html": {"never", "wide"},
		"phone.html": {"menu", "dead", "alone", "wide"},
	}
	got := map[string][]string{}
	for _, f := range s.Faults {
		got[f.Page] = append(got[f.Page], f.Kind)
	}
	for page, w := range want {
		slices.Sort(w)
		slices.Sort(got[page])
		if !slices.Equal(w, got[page]) {
			t.Errorf("%s: %v, not %v", page, got[page], w)
		}
	}
	told := ""
	for _, f := range s.Faults {
		told += "`" + f.Page + "`: " + f.Say + "\n"
	}
	if short := s.told(); !strings.Contains(short, " more, smaller ones.") || strings.Count(short, "\n") > walkToldMax+3 {
		t.Errorf("not kept to %d:\n%s", walkToldMax, short)
	}
	for _, w := range []string{"goes to `nowhere.html`, which isn't there", "`button.idle` (“Show the map”) does nothing", "openMap is not defined", "`div.veil` lies over it", "opens `div#box` over the page",
		"goes on saying “Open the file” once it's open", "a trap for spam, shows to visitors", "`p.pale` (“White words over a light sky that goes d”) is hard to read in a wide window and on a phone: its 17 px words lie over a picture or a gradient",
		"`p.laid` (“White words on a pale picture that's lai”) is hard to read in a wide window and on a phone", "`p.under` (“White words under a pale sky painted bef”) is hard to read in a wide window and on a phone", "`p.note` (“We read every letter, and answer within ”) sticks to the bottom of the `button.go` above it, 0 pixels between them", "`p.after` (“It was built for the river, and the rive”) sticks to the bottom of the `blockquote` above it", "no style sheet has a rule for a class, on so many elements here that nothing else draws: `ledger` (1)", "`p's title` shows `<b>` as words", "the first column of `li.news`'s grid, 170 pixels wide, stays empty (in 3 of them)", "`div.tiles`'s grid holds 7 in rows of 3, so the last one stands alone",
		"stays invisible, scrolled all the way through", "none of its menu's 5 links show", "the word “Katabasis” is too long for it at 84 px"} {
		if !strings.Contains(told, w) {
			t.Errorf("%q isn't in:\n%s", w, told)
		}
	}
	if t.Failed() {
		for _, f := range s.Faults {
			t.Logf("%s %s (%s): %s", f.Page, f.Kind, f.At, f.Say)
		}
	}
}

// What only looks like a fault isn't one.
func TestTheWalkLeavesAGoodPageAlone(t *testing.T) {
	pic := `data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='600' height='400'%3E%3Crect width='600' height='400' fill='%23456'/%3E%3C/svg%3E`
	page := func(name, body string) string {
		return fmt.Sprintf(walkTestHead, name) + `<header class="top"><button class="menu" type="button" aria-label="Menu" aria-expanded="false">☰</button><nav id="nav"><a href="index.html">Home</a> <a href="more.html">More</a></nav></header><main>` + body + `</main><script src="site.js"></script></body></html>`
	}
	s := walkedSite(t, map[string]string{
		"s.css": walkTestCSS + `
.menu{display:none} .reveal{opacity:0;transition:opacity .2s} .reveal.in{opacity:1} .tiles{display:grid;grid-template-columns:repeat(auto-fit,minmax(200px,1fr));gap:16px} .tiles button{width:100%;padding:0}
.box{position:fixed;inset:0;background:#111;color:#fff;opacity:0;pointer-events:none;padding:40px} .box.on{opacity:1;pointer-events:auto} .side{display:grid;grid-template-columns:1fr minmax(0,60ch) 1fr} .side>*{grid-column:2} .hint{color:#b00020}
.hero{position:relative;background:#eee;color:#fff;padding:40px 20px} .hero .art{position:absolute;inset:0} .hero img{width:100%;height:100%;object-fit:cover} .hero .in{position:relative;z-index:2}
.split{display:grid;grid-template-columns:1fr 1fr;gap:20px} .code{overflow-x:auto;white-space:pre} .sr{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)}
@media(max-width:700px){.menu{display:inline-block} #nav{display:none} #nav.on{display:block} .split{grid-template-columns:1fr}}`,
		"site.js": `const $ = (q, e = document) => [...e.querySelectorAll(q)];
const see = new IntersectionObserver((es) => es.forEach((e) => { if (e.isIntersecting) e.target.classList.add("in"); }));
$(".reveal").forEach((e) => see.observe(e));
$(".menu").forEach((b) => b.addEventListener("click", () => { const on = document.getElementById("nav").classList.toggle("on"); b.setAttribute("aria-expanded", on); }));
const box = document.querySelector(".box");
if (box) { $(".tiles button").forEach((b) => b.addEventListener("click", () => box.classList.add("on"))); addEventListener("keydown", (e) => { if (e.key === "Escape") box.classList.remove("on"); }); }
$(".more").forEach((b) => b.addEventListener("click", () => { const on = b.getAttribute("aria-expanded") !== "true"; b.setAttribute("aria-expanded", on); b.textContent = on ? "Close the file" : "Open the file"; b.nextElementSibling.hidden = !on; }));
$("form").forEach((f) => f.addEventListener("submit", (e) => { e.preventDefault(); const m = f.mail, ok = /.+@.+\..+/.test(m.value) && f.which.value; const p = f.querySelector(".hint"); p.textContent = ok ? "Thank you: your place is kept." : "Give an e-mail address and pick one of the two."; }));`,
		"index.html": page("Home", `<div><button type="button" class="menu" style="display:inline-block" aria-label="Sound" onclick="this.setAttribute('aria-pressed','true')">♪</button><button type="button" style="background:#246;color:#fff;border:0;padding:12px 20px" onclick="this.textContent='Playing'">Play the bell</button><p>It rang at six in the morning, and again at noon.</p></div><div style="background:#e8edf0;padding:16px"><p>A box with words of its own, and room at its end.</p></div><p>And words after it, a line further down than the box.</p><figure style="margin:0"><img src="`+pic+`" alt="The mill" style="width:100%"><figcaption>The mill from the bridge, with its caption close under it.</figcaption></figure><div class="hero"><div class="art" aria-hidden="true"><img src="`+pic+`" alt=""></div><div class="in"><p>White words on a dark picture that lies on a pale colour, as heroes are often made.</p></div></div><div style="background:linear-gradient(rgba(0,0,0,.5),rgba(0,0,0,.6)),url(&quot;`+pic+`&quot;);color:#fff;padding:60px 20px"><h1>A quiet valley</h1><p>Words over a picture that's dark enough for them.</p><svg width="80" height="40" style="color:#456"><text x="4" y="24" fill="#fff">83 %</text></svg></div><section class="reveal"><h2>The river</h2><p>It comes down from the hills and turns the mill.</p></section>
<div style="height:1200px"></div><section class="reveal"><button class="b more" type="button" aria-expanded="false">Open the file</button><p hidden>More of it.</p></section><div class="tiles">`+strings.Repeat(`<button type="button"><img src="`+pic+`" alt="the mill by the river" width="600" height="400"></button>`, 6)+`</div><div class="box" role="dialog">A plate, larger <button type="button">Next plate</button></div>
<button class="more" type="button" aria-expanded="false">Open the file</button><p hidden>All there is about her.</p>
<div class="split"><p>One side.</p><p>The other.</p></div><div class="side"><p>A column with room on both sides.</p></div><p class="sr">For a screen reader alone.</p>`),
		"more.html": page("More", `<h1>More</h1><p>Prices from 1 &lt; 2 in <code>&lt;em&gt;</code> tags.</p><pre class="code">a line of code that is far too long for a phone and slides inside its own box, as it should, without the page going along</pre>
<form novalidate><label>E-mail <input name="mail" type="email"></label> <label><input type="radio" name="which" value="a"> One</label> <label><input type="radio" name="which" value="b"> Two</label>
<label>A word for us (or leave it blank) <textarea name="note" placeholder="Ten characters or more, or leave it blank."></textarea></label>
<label style="position:absolute;left:-9999px" aria-hidden="true">Leave this empty <input name="hp" tabindex="-1"></label> <button>Keep my place</button><p class="hint" role="status"></p></form>
<p><a href="index.html#nav">Up to the menu</a></p>`),
	})
	for _, f := range s.Faults {
		t.Errorf("%s %s (%s): %s", f.Page, f.Kind, f.At, f.Say)
	}
	if s.Pressed != 9 || s.Forms != 1 { // the bell's two, three of the tiles, both files, the menu of each page on a phone; not what is in the closed box
		t.Errorf("pressed %d and sent %d", s.Pressed, s.Forms)
	}
}
