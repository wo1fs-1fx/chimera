package main

import (
	"slices"
	"strings"
	"testing"
)

// The faults the afternoon's judges found on nine websites and the walk had passed over (Dec 22 2026,
// page_walk_parts.go), each as the site had it, and beside them what only looks like one.

const afternoonCSS = `*{box-sizing:border-box} body{margin:0;font:17px/1.5 sans-serif;color:#222;background:#fff} img{display:block;max-width:100%}
.bar{position:sticky;top:0;z-index:50;height:64px;padding:0 24px;display:flex;align-items:center;justify-content:space-between;background:#fff} .bar .burger{display:none;width:44px;height:44px;padding:0}
.bar nav a{margin-left:20px} main{display:block} .in{max-width:1080px;margin:0 auto;padding:24px} .tall{height:1500px} p{margin:0 0 16px} h1,h2,h3{margin:0 0 12px;line-height:1.2}
@media(max-width:700px){.bar .burger{display:block;position:relative;z-index:70}
.bar nav{display:none;position:fixed;inset:0;z-index:60;background:#fff;flex-direction:column;align-items:center;justify-content:center;gap:24px} .bar nav.on{display:flex}}
.bar + nav.out{display:none} @media(max-width:700px){.bar + nav.out{display:none;position:fixed;inset:0;z-index:40;background:#fff;flex-direction:column;align-items:center;justify-content:center;gap:24px} .bar + nav.out.on{display:flex}}
.glass.scrolled{background:rgba(255,255,255,.8);backdrop-filter:blur(6px)}
.mist.scrolled{background:none} .mist.scrolled::before{content:"";position:absolute;inset:0;z-index:-1;background:rgba(255,255,255,.8);backdrop-filter:blur(6px)}
.trio{display:grid;grid-template-columns:repeat(3,1fr);gap:20px} .slab{background:#c9d2d6} .cap{padding:14px;background:#dfe8dc} .cap h3,.cap b{display:block} .cap.whole{display:block}
.who .who-name h3{font-size:30px} .who-name h3{font-size:19px} .who,.lead{margin-bottom:24px}
.btn{display:inline-flex;align-items:center;height:46px;padding:0 20px;border:1px solid #246;color:#246;text-decoration:none;background:#fff;font:inherit} .deal{display:flex;flex-direction:column;padding:16px;border:1px solid #bbb} .mid{justify-content:center}
.split{display:grid;grid-template-columns:1fr 1fr;gap:32px;align-items:start} .stay{position:sticky;top:90px;margin:0} .stay img{width:100%;height:240px;object-fit:cover}
.wall{display:grid;grid-template-columns:repeat(12,1fr);gap:16px} .wall figure{margin:0;grid-column:span 4;aspect-ratio:4/3} .wall .wide{grid-column:span 8} .wall img{width:100%;height:100%;object-fit:cover}
.even figure{aspect-ratio:auto;height:260px} .film{position:relative;margin:0} .film img{width:100%;height:300px;object-fit:cover} .play{position:absolute;left:50%;top:50%;width:64px;height:64px;margin:-32px;border-radius:50%;border:2px solid #fff;background:#0008;color:#fff}
.field{margin-bottom:16px} .field input:not([type=checkbox]),.field select{display:block;width:100%;padding:10px;border:1px solid #888} .err{color:#a22}
.strip{display:flex;overflow-x:auto} .strip p{flex:0 0 500px;margin:0;padding-right:20px} blockquote{margin:0;padding-left:18px;border-left:3px solid #246} mark{padding:0 6px;background:#fe8}
.pick{display:flex;flex-direction:column;gap:8px} .fold::after{content:"+";margin-left:auto}
@media(max-width:700px){.trio,.split{grid-template-columns:1fr} .wall{display:block} .wall figure{margin-bottom:16px}}`

const afternoonJS = `const all = (q) => [...document.querySelectorAll(q)];
addEventListener("scroll", () => all(".bar").forEach((b) => b.classList.toggle("scrolled", scrollY > 40)));
all(".burger").forEach((b) => b.addEventListener("click", () => { const on = document.querySelector("nav").classList.toggle("on"); b.setAttribute("aria-expanded", on); }));
addEventListener("keydown", (e) => { if (e.key === "Escape") document.querySelector("nav").classList.remove("on"); });
all(".chip").forEach((b) => b.addEventListener("click", () => { if (!b.classList.contains("on")) all(".chip").forEach((x) => x.classList.toggle("on", x === b)); }));
all(".fold,.pick button,.play").forEach((b) => b.addEventListener("click", () => { b.dataset.n = 1 + +(b.dataset.n || 0); b.classList.add("used"); }));
all("form").forEach((f) => f.addEventListener("submit", (e) => { e.preventDefault(); all(".err").forEach((x) => { x.textContent = ""; });
  const need = [...f.elements].filter((x) => x.dataset.need !== undefined && !(x.type === "checkbox" ? x.checked : x.value.trim())), out = f.querySelector("output");
  for (const x of need) { const at = document.getElementById(x.dataset.need); at.textContent = x.dataset.say || "Please fill this in."; x.setAttribute("aria-invalid", "true"); }
  out.textContent = need.length ? "" : "Thank you: your place is held."; if (need.length && f.dataset.sum) out.textContent = "Please look at what's marked."; }));`

func afternoonPage(title, bar, body string) string {
	return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>` + title + `</title><link rel="stylesheet" href="s.css"></head><body><header class="bar ` + bar +
		`"><a href="index.html">The Weir</a><button class="burger" type="button" aria-label="Menu" aria-expanded="false">☰</button><nav><a href="index.html">Home</a><a href="cast.html">Cast</a><a href="art.html">Art</a><a href="order.html">Pre-order</a></nav></header><main>` +
		body + `</main><script src="site.js"></script></body></html>`
}

func afternoonSite(t *testing.T, pages map[string]string) (string, []string) {
	t.Helper()
	files := map[string]string{"s.css": afternoonCSS, "site.js": afternoonJS, "a.png": seenPic(900, 600), "b.png": seenPic(600, 600), "c.png": seenPic(600, 900)}
	for k, v := range pages {
		files[k] = v
	}
	told, kinds := "", []string{}
	for _, f := range walkedSite(t, files).Faults {
		told += f.Kind + " `" + f.Page + "`: " + f.Say + "\n"
		if !slices.Contains(kinds, f.Kind) {
			kinds = append(kinds, f.Kind)
		}
	}
	return told, kinds
}

var afternoonWords = strings.Repeat("The mill by the river turns whether anyone is there to see it or not. ", 6)

func TestTheWalkFindsWhatTheAfternoonsJudgesSaw(t *testing.T) {
	who := func(name string) string {
		return `<article class="who"><div class="who-name"><h3>` + name + `</h3></div><p>` + afternoonWords + `</p></article>`
	}
	told, _ := afternoonSite(t, map[string]string{
		"index.html": afternoonPage("The Weir", "glass", `<div class="in"><p>A game of the river · Out now</p><h1>The Weir</h1><p>`+afternoonWords+`</p><p><a class="btn" href="cast.html">Meet the cast</a></p>
<figure class="film"><img src="a.png" alt="the weir at dusk"><button class="play" type="button" aria-label="Play the trailer">▶</button><figcaption>Announcement trailer, two minutes long</figcaption></figure><div class="tall"></div></div>`),
		"cast.html": afternoonPage("Cast", "mist", `<div class="in"><h1>Who walks here</h1><div class="lead"><div class="who-name"><h3>Anna</h3></div><p>`+afternoonWords+`</p></div>`+who("Bruno")+who("Carla")+who("Dario")+who("Elena")+
			`<div class="trio"><a href="art.html#a"><span class="cap"><b>First</b><h3>The mill</h3></span></a><a href="art.html#b"><span class="cap"><b>Second</b><h3>The weir</h3></span></a><a href="art.html#c"><span class="cap"><b>Third</b><h3>The ford</h3></span></a></div><p><a href="index.html">Back to the top</a></p></div>
<h2>The rest of them, who come and go</h2><p>`+afternoonWords+`</p>`),
		"art.html": afternoonPage("Art", "mist", `<div class="in"><h1 id="a">Pictures</h1><div class="wall"><figure class="wide"><img src="a.png" alt="the mill"></figure><figure><img src="b.png" alt="the ford"></figure><figure><img src="b.png" alt="the ferry" style="object-position:0 0"></figure><figure class="wide"><img src="a.png" alt="the weir" style="object-position:0 0"></figure></div>
<div class="split" id="b"><div><figure class="stay"><img src="c.png" alt="the ferryman"></figure></div><div id="c">`+strings.Repeat("<p>"+afternoonWords+"</p>", 5)+`</div></div></div>`),
		"order.html": afternoonPage("Pre-order", "mist", `<div class="in"><h1>Hold a place</h1><div class="trio"><div class="deal"><h3>Plain</h3><a class="btn" href="#f">Hold it</a></div><div class="deal"><h3>Better</h3><a class="btn" href="#f">Hold it</a></div><div class="deal"><h3>Best</h3><a class="btn" href="#f">Hold it</a></div></div>
<div class="slab"><h2>Write your name</h2><p>We write back within the week.</p></div>
<form id="f" novalidate><div class="field"><label for="n">Name</label><input id="n" data-need="en"><p class="err" id="en"></p></div><div class="field"><label for="m">E-mail</label><input id="m" type="email" data-need="em"><p class="err" id="em"></p></div>
<div class="field"><label><input type="checkbox" data-need="en" data-say="The miller insists. Tick the box."> Send me the river letter, once a month.</label></div><button class="btn">Hold my place</button><output></output></form></div>`),
	})
	for _, w := range []string{
		"menubelow `index.html`: on a phone its menu opens broken once the page has been scrolled: of its 4 links, “Home” is above the window's top. `header.bar.glass` has a backdrop-filter by then, and that makes the menu fixed inside it (`header.bar.glass > nav`) measure from the bar instead of the window",
		"sold `index.html`: its first screen says “A game of the river · Out now”, and its menu leads to “Pre-order”",
		"noplay `index.html`: offers a film to play (“",
		"odd `cast.html`: the heading `div.who-name > h3` (“Anna”) is 19 pixels high, and the 4 others of its kind are 30: it stands in `div.lead`, the others in `article.who`",
		"inline `cast.html`: `span.cap` is drawn inline around blocks (`span.cap > b`)",
		"flush `cast.html`: `h2` (“The rest of them, who come and go”) stands hard against the window's edge, with 1 more piece of its words",
		"totop `cast.html`: `a` (“Back to the top”) leaves the page for `index.html`",
		"short `art.html`: the pictures in `div.wall` end before their places do, in 2 of 4",
		"stuck `art.html`: `figure.stay` is meant to stay beside the words",
		"ends `order.html`: the words of `a.btn` (“Hold it”) stand at its left end",
		"boxed `order.html`: words in `div.slab` touch its side, `div.slab > h2` (“Write your name”) for one",
		"wrong `order.html`: with only its box to tick left empty, the form `form#f` says why under another field: “The miller insists. Tick the box.” comes under `input#n`",
		"forced `order.html`: the form `form#f` isn't sent unless the visitor signs up too (“Send me the river letter, once a month.”)",
	} {
		if !strings.Contains(told, w) {
			t.Errorf("not told: %s", w)
		}
	}
	if strings.Count(told, "menubelow ") != 1 {
		t.Error("a bar with its blur on its ::before")
	}
	if t.Failed() {
		t.Log(told)
	}
}

func TestTheWalkKnowsTheAfternoonsFromTheirLikes(t *testing.T) {
	who := func(name string) string {
		return `<article class="who"><div class="who-name"><h3>` + name + `</h3></div><p>` + afternoonWords + `</p></article>`
	}
	tile := func(pic, words string) string {
		return `<div class="deal"><img src="` + pic + `" alt="` + words + `" style="height:140px;object-fit:cover"><p>` + words + `</p></div>`
	}
	told, kinds := afternoonSite(t, map[string]string{
		// A glass bar whose menu isn't in it; the soundtrack is out, not the game; a film that's there.
		"index.html": strings.Replace(strings.Replace(afternoonPage("The Weir", "glass", `<div class="in"><p>A game of the river</p><p>The soundtrack is out now</p><p>Available now for pre-order</p><h1>The Weir</h1><p>`+afternoonWords+`</p></div>
<div class="in"><h2>Out now in the shops along the river</h2><video src="none.mp4" width="300" height="200" controls></video><figure class="film"><img src="a.png" alt="the weir at dusk"><button class="play" type="button" aria-label="Play the trailer">▶</button><figcaption>The trailer</figcaption></figure><div class="tall"></div><p><a href="#top">Back to top</a></p></div>`),
			`<nav>`, `</header><nav class="out">`, 1), `</nav></header>`, `</nav>`, 1),
		// Words at the edge on purpose, or that only seem to be: in the middle, in a strip that scrolls, under a line of their own with room beside it.
		"cast.html": afternoonPage("Cast", "mist", `<h1 style="text-align:center">Who walks here</h1><div class="strip"><p>`+afternoonWords+`</p><p>`+afternoonWords+`</p><p>`+afternoonWords+`</p></div><div class="in"><blockquote><p>`+afternoonWords+`</p></blockquote><p>`+afternoonWords+` <mark>as they say</mark></p>
<article class="who"><div class="who-name"><h3 style="font-size:44px">Anna, first of them</h3></div><p>`+afternoonWords+`</p></article>`+who("Bruno")+who("Carla")+who("Dario")+who("Elena")+
			`<div class="trio"><a href="art.html#a"><b>First</b><h3>The mill</h3></a><a href="art.html#b"><span class="cap whole"><b>Second</b><h3>The weir</h3></span></a><a href="index.html">Top of the river</a></div><div><a href="art.html#c"><h3>The lane behind the mill</h3></a></div></div>`),
		// Pictures that fill their places; cards whose words are of different lengths; one beside its words with room to move.
		"art.html": afternoonPage("Art", "mist", `<div class="in"><h1 id="a">Pictures</h1><p><button class="btn chip on" type="button">All</button> <button class="btn chip" type="button">Mills</button> <button class="btn chip" type="button">Weirs</button></p><div class="wall even"><figure class="wide"><img src="a.png" alt="the mill"></figure><figure><img src="b.png" alt="the ford"></figure><figure><img src="b.png" alt="the ferry" style="object-position:0 0"></figure></div>
<div class="trio">`+tile("a.png", "The bridge")+tile("a.png", afternoonWords+afternoonWords)+tile("a.png", "The lock, and the keeper who opens it when the bell is rung from either bank, and only then")+`</div>
<div class="split" id="b"><figure class="stay"><img src="a.png" alt="the ferryman"></figure><div id="c">`+strings.Repeat("<p>"+afternoonWords+"</p>", 5)+`</div></div>
<div class="split"><div style="align-self:stretch"><figure class="stay"><img src="a.png" alt="the ferry at noon" style="object-position:100% 0"></figure></div><div>`+strings.Repeat("<p>"+afternoonWords+"</p>", 5)+`</div></div></div>`),
		// Wide buttons with their words where they belong; a box to tick that's theirs, or that says what they agree to; a message beside its box.
		"order.html": afternoonPage("Pre-order", "mist", `<div class="in"><h1>Hold a place</h1><div class="trio"><div class="deal"><h3>Plain</h3><a class="btn mid" href="#f">Hold it</a></div><div class="deal"><h3>Better</h3><a class="btn mid" href="#f">Hold it</a></div><div class="deal"><h3>Best</h3><a class="btn mid" href="#f">Hold it</a></div></div>
<div class="pick"><button class="btn" type="button">Walk to the mill</button><button class="btn" type="button">Walk to the ford</button></div><p></p><div class="deal"><button class="btn fold" type="button" aria-expanded="false">What it costs</button></div>
<div class="slab" style="padding:20px"><h2>Write your name</h2><p>We write back within the week.</p></div>
<form id="f" novalidate data-sum="1"><div class="field"><label for="n">Name</label><input id="n" data-need="en"><p class="err" id="en"></p></div><div class="field"><label for="m">E-mail</label><input id="m" type="email" data-need="em"><p class="err" id="em"></p></div>
<div class="field"><label><input type="checkbox" required data-need="et" data-say="Tick the box."> I agree to the rules, and to letters about my place.</label><p class="err" id="et"></p></div><div class="field"><label><input type="checkbox"> Send me the river letter too.</label></div><button class="btn">Hold my place</button><output></output></form></div>`),
		"letter.html": afternoonPage("The letter", "mist", `<div class="in"><h1>The river letter</h1><p>`+afternoonWords+`</p><p><a href="index.html">Home</a></p>
<form id="g" novalidate><div class="field"><label for="k">E-mail</label><input id="k" type="email" data-need="ek"><p class="err" id="ek"></p></div><div class="field"><label><input type="checkbox" data-need="el" data-say="Tick the box."> Send me the river letter, once a month.</label><p class="err" id="el"></p></div><button class="btn">Send it to me</button><output></output></form>
<form id="h" novalidate><div class="field"><label for="p">Name</label><input id="p" data-need="ep"><p class="err" id="ep"></p></div><div class="field"><label for="q">E-mail</label><input id="q" type="email" data-need="eq"><p class="err" id="eq"></p></div><div class="field"><label><input type="checkbox"> Send me the river letter, once a month.</label></div><button class="btn">Write to us</button><output></output></form></div>`),
	})
	for _, k := range []string{"menubelow", "sold", "noplay", "odd", "inline", "flush", "totop", "short", "stuck", "ends", "boxed", "wrong", "forced", "dead"} {
		if slices.Contains(kinds, k) {
			t.Errorf("told of %s", k)
		}
	}
	if t.Failed() {
		t.Log(told)
	}
}
