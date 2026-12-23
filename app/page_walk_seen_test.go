package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/jpeg"
	"slices"
	"strings"
	"testing"
)

// The faults two judges found on the overnight test's sites and the walk had passed over (Dec 22 2026), each as
// the site had it, and beside them what only looks like one.

const seenCSS = walkTestCSS + `
.top{position:relative;z-index:20;height:72px;background:#fff} .menu{display:none;position:absolute;right:14px;top:14px;width:44px;height:44px;padding:0}
.shots{display:grid;grid-template-columns:repeat(3,1fr);gap:16px} .shots figure{position:relative} .shots img{width:100%;aspect-ratio:21/10;object-fit:cover}
.over{position:absolute;left:0;right:0;bottom:0;color:#fff;padding:52px 16px 14px;background:linear-gradient(180deg,rgba(8,10,11,0) 0%,rgba(8,10,11,.78) 26%,rgba(8,10,11,.96) 55%)}
.edge{position:absolute;left:0;right:0;bottom:0;color:#fff;padding:105px 12px 6px;background:linear-gradient(to top,rgba(8,10,11,.9),rgba(8,10,11,0) 45%)}
.seer{position:fixed;inset:0;z-index:90;background:rgba(5,7,6,.94);display:flex;align-items:center;justify-content:center;opacity:0;transition:opacity .2s} .seer.on{opacity:1}
.well[hidden]{display:none} .name{font-weight:700} .plate,.raw{color:#246} .inside,.shade{display:none}
.tick input{appearance:none;width:20px;height:20px;border:1px solid #888} .drawn input{position:absolute;opacity:0;width:20px;height:20px} .drawn i{display:inline-block;width:18px;height:18px;border:1px solid #888} .drawn input:checked+i{background:#246}
.wall{display:grid;grid-template-columns:repeat(3,1fr);gap:16px} .wall img{width:100%;aspect-ratio:21/10;object-fit:cover;display:block} .wall .wide{grid-column:span 2} .wall.even figure{height:170px} .wall.even img{height:100%;aspect-ratio:auto} .shot{overflow:hidden} .full input{width:100%;display:block} .menuish a{padding:6px 0} .menuish .b{border:1px solid #246}
.big{font-size:60px;letter-spacing:.14em;text-indent:.14em;margin:0} .mid{text-align:center}
.row{display:grid;grid-template-columns:1fr 1fr;gap:24px;align-items:start} .cards{display:grid;grid-template-columns:repeat(3,1fr);gap:16px} .cards a{display:block;padding:16px;background:#eee;color:#222}
.pair{display:grid;grid-template-columns:1fr 1fr;gap:64px}
@media(max-width:700px){.menu,.inside{display:block} .cards,.shots,.row{grid-template-columns:1fr}
.hang nav{position:absolute;left:0;right:0;top:72px;z-index:21;background:#fff;transform:translateY(-118%)} .hang nav.on{transform:none}
.cover nav{display:none} .cover nav.on{display:block;position:fixed;top:0;right:0;bottom:0;width:80%;background:#fff;z-index:30;padding:80px 20px}
.dim nav.on+.shade{display:block;position:fixed;inset:0;z-index:25;background:rgba(0,0,0,.6)}
.shut nav{position:absolute;left:0;right:0;top:0;z-index:-1;max-height:0;overflow:hidden;background:#fff} .shut nav.on{max-height:400px;top:72px;z-index:30}
.pair.kind{grid-template-columns:1fr}}`

const seenJS = `const all = (q) => [...document.querySelectorAll(q)];
all(".menu").forEach((b) => b.addEventListener("click", () => { document.querySelector("nav").classList.toggle("on"); }));
all(".inside,.shade").forEach((b) => b.addEventListener("click", () => document.querySelector("nav").classList.remove("on")));
const seer = (id) => { const s = document.createElement("div"); s.id = id; s.className = "seer"; s.innerHTML = '<img src="one.png" alt="plate one, large" style="width:300px">'; document.body.append(s); return s; };
all("[data-see]").forEach((a) => a.addEventListener("click", (e) => { e.preventDefault(); const s = document.getElementById(a.dataset.see) || seer(a.dataset.see); s.hidden = false; requestAnimationFrame(() => s.classList.add("on")); }));
const shut = () => all(".seer.on").forEach((s) => { s.classList.remove("on"); setTimeout(() => { s.hidden = true; }, 220); });
addEventListener("keydown", (e) => { if (e.key === "Escape") shut(); });
addEventListener("hashchange", () => { const v = location.hash.slice(1) || "rent"; if (document.querySelector('[data-view="' + v + '"]')) all("[data-view]").forEach((e) => { if (e.hidden !== (e.dataset.view !== v)) e.hidden = !e.hidden; }); });
all(".rite").forEach((f) => f.addEventListener("submit", (e) => { e.preventDefault(); f.querySelector("div").hidden = true; f.querySelector("p").hidden = false; }));
all("form:not(.rite)").forEach((f) => f.addEventListener("submit", (e) => { e.preventDefault(); f.querySelector("output").textContent = f.checkValidity() ? "Thank you: it's noted." : "Please fill in every field."; }));`

func seenPage(name, head, body string) string {
	return strings.Replace(walkTestHead, "%s", name, 1) + `<header class="top ` + head + `"><a class="name" href="index.html">The Mill</a><button class="menu" type="button" aria-label="Menu">☰</button><nav>` +
		map[bool]string{true: `<button class="inside" type="button">×</button>`}[strings.Contains(head, "inner")] +
		`<a href="index.html">Home</a> <a href="plates.html">Plates</a> <a href="boxes.html">Boxes</a></nav><div class="shade"></div></header><main>` + body + `</main><script src="site.js"></script></body></html>`
}

func seenSite(t *testing.T, pages map[string]string) (siteWalk, string) {
	t.Helper()
	dot, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAoAAAAKCAYAAACNMs+9AAAAFUlEQVR42mNk+M9Qz0AEYBxVSF+FABJADveWkH6oAAAAAElFTkSuQmCC")
	files := map[string]string{"s.css": seenCSS, "site.js": seenJS, "one.png": string(dot), "two.png": string(dot), "three.png": string(dot), "more/two.png": string(dot)}
	for k, v := range pages {
		files[k] = v
	}
	s := walkedSite(t, files)
	told := ""
	for _, f := range s.Faults {
		told += f.Kind + " `" + f.Page + "`: " + f.Say + "\n"
	}
	return s, told
}

// People told of in cards of words alone are named, as pictures the site could do with; features aren't, nor
// people who have a picture, nor whole sections of a page.
func TestTheWalkSaysWhoCouldHaveAPicture(t *testing.T) {
	words := strings.Repeat("the mill by the river and the weir above it ", 4)
	cards := func(class, pic string, names ...string) (s string) {
		for _, n := range names {
			s += `<article class="` + class + `">` + pic + `<h3>` + n + `</h3><p>` + words + `</p></article>`
		}
		return `<div class="cards">` + s + `</div>`
	}
	const pic = `<img src="one.png" alt="a face" style="width:120px">`
	s, _ := seenSite(t, map[string]string{
		"index.html":      seenPage("Home", "", `<h1>Home</h1><h2>The cast</h2>`+cards("card", "", "Ann", "Ben", "Cyd", "Dee")+`<h2>What it does</h2>`+cards("card", "", "It grinds", "It turns", "It floods")),
		"characters.html": seenPage("Who", "", `<h1>Who</h1>`+cards("card", "", "Eve", "Finn", "Gil")),
		"plates.html":     seenPage("Plates", "", `<h1>Plates</h1><h2>The people</h2>`+cards("card", pic, "Hal", "Ida", "Jon")+`<h2>Places</h2>`+cards("card", "", "The mill", "The weir")),
		"boxes.html":      seenPage("Boxes", "", `<h1>The people</h1><div><section><h2>The people of the mill</h2><p>`+words+`</p></section><section><h2>Its places</h2><p>`+words+`</p></section><section><h2>Its regions</h2><p>`+words+`</p></section></div>`),
	})
	const want = "`index.html` tells of “Ann”, “Ben”, “Cyd” and 1 more in words alone; `characters.html` tells of “Eve”, “Finn”, “Gil” in words alone"
	if got := s.wantsPictures(); got != want {
		t.Errorf("%s\nnot %s", got, want)
	}
	s.Faults = append(s.Faults, walkFault{Kind: "twice"})
	if got := s.wantsPictures(); got != want+"; a picture is shown twice where another could be" {
		t.Error(got)
	}
	if got := (siteWalk{}).wantsPictures(); got != "" {
		t.Errorf("a site that wants for none: %s", got)
	}
}

// A few pictures cut up to fill a whole site are told of; as many places with pictures enough of their own aren't,
// nor a small site's few.
func TestTheWalkSaysWhenAFewPicturesFillASite(t *testing.T) {
	shots := func(srcs ...string) (s string) {
		for i, src := range srcs {
			s += fmt.Sprintf(`<figure class="shot"><img src="%s" alt="the weir, %d" style="object-position:%d%% 0"></figure>`, src, i+1, i*30)
		}
		return `<h1>The mill</h1><div class="wall">` + s + `</div>`
	}
	site := func(a, b, c []string) siteWalk {
		s, _ := seenSite(t, map[string]string{"index.html": seenPage("Home", "", shots(a...)), "plates.html": seenPage("Plates", "", shots(b...)), "boxes.html": seenPage("Boxes", "", shots(c...))})
		return s
	}
	three := []string{"one.png", "two.png", "three.png"}
	s := site(three, three, []string{"one.png", "one.png", "two.png"})
	const want = "the same 3 pictures fill 9 places on 3 pages, where people and places could each have their own"
	if got := s.wantsPictures(); got != want {
		t.Errorf("three pictures in nine places: %q (%v)", got, s.pics)
	}
	s.Faults = append(s.Faults, walkFault{Kind: "twice"})
	if got := s.wantsPictures(); got != want { // said once
		t.Error(got)
	}
	if got := site(three, three, []string{"one.png", "two.png", "more/two.png"}).wantsPictures(); got != "" { // two of one name
		t.Errorf("four pictures in nine places: %q", got)
	}
	if got := site(three, three, nil).wantsPictures(); got != "" {
		t.Errorf("a small site: %q", got)
	}
	if got := (siteWalk{pics: map[string]int{"a.png": 9}, picsOn: 1}).wantsPictures(); got != "one picture fills 9 places on 1 page, where people and places could each have their own" {
		t.Error(got)
	}
}

// wall is a gallery's pictures, wide ones and small ones, each another part of one picture.
func wall(sizes ...string) (s string) {
	for i, size := range sizes {
		s += fmt.Sprintf(`<figure class="%s"><img src="three.png" alt="the weir, %d" style="object-position:%d%% 0"></figure>`, strings.TrimSpace("shot "+size), i+1, i*20)
	}
	return s
}

func TestTheWalkFindsWhatTwoJudgesSaw(t *testing.T) {
	words := strings.Repeat("The mill stands where the river turns, and has done since before the town had a name. ", 14)
	fig := func(src, caption string) string {
		return `<figure><img src="` + src + `" alt="the mill by the river">` + caption + `</figure>`
	}
	s, told := seenSite(t, map[string]string{
		"index.html": seenPage("Home", "hang", `<h1>Home</h1><p>Words.</p><div class="cards"><a href="plates.html">The mill</a><a href="plates.html">The river</a><a href="plates.html">The weir</a></div>
<div class="row"><img src="one.png" alt="the mill from the bridge" style="width:100%;aspect-ratio:21/9;object-fit:cover"><div><p>`+words+words+`</p></div></div>`),
		"plates.html": seenPage("Plates", "cover", `<h1>Plates</h1><div class="shots">`+fig("one.png", `<figcaption class="over"><b>Plate one</b><p>The mill from the bridge, painted in the year the weir was built, by a hand nobody has put a name to since.</p></figcaption>`)+fig("three.png", `<figcaption class="over"><b>Plate two</b><p>The weir from the mill, painted in the same year and by the same hand, or by one that had learned from it.</p></figcaption>`)+fig("two.png", "")+fig("two.png", "")+`</div>
<p><a class="plate" data-see="seer" href="one.png">See plate one large</a></p>`),
		"veil.html": seenPage("Veil", "", `<h1>Veil</h1><p>Nothing here can be pressed.</p><p><a class="plate" href="index.html">Home</a></p><div id="veil" class="seer" hidden>A plate</div>`),
		"boxes.html": seenPage("Boxes", "cover dim", `<h1 class="big">Boxes</h1><p class="lead">What stands under it starts further out.</p><p><a class="plate" href="#cellar">The cellar</a> <a class="plate" href="#loft">The loft</a></p><p data-view="loft" hidden>Up there it's dry.</p><p class="menuish"><a href="index.html">Home</a> <a class="b" href="plates.html">Order</a></p>
<form class="tick"><p><label>Name <input name="who" required style="appearance:auto;width:auto;height:auto"></label></p><p><label><input type="checkbox" name="yes"> I have read it</label></p><button>Send</button><output></output></form>
<form class="full"><p><label>Name <input name="who" required style="display:inline;width:auto"></label></p><p><label><input type="checkbox" name="mail"> Write to me</label></p><button>Send</button><output></output></form>
<div class="pair"><p>`+words[:260]+`</p><p>`+words[:240]+`</p></div><div class="wall">`+wall("wide", "wide", "wide", "", "", "")+`</div>`),
	})
	want := []string{"beside", "same", "hid", "hid", "buried", "ghost", "ghost", "alone", "lost", "lost", "twice", "tick", "apart", "close", "uneven", "narrow", "gaps", "link", "short"}
	var got []string
	for _, f := range s.Faults {
		if f.Kind != "small" { // the plain menu's links are small on a phone, as they may be
			got = append(got, f.Kind)
		}
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("%v, not %v", got, want)
	}
	for _, w := range []string{
		"hid `index.html`: `header.top.hang > nav` lies over all of `button.menu` (“☰”) at the top of the page in windows from 360 to 640 pixels wide: a closed menu has to be out of sight whole",
		"same `index.html`: 3 cards that name different things (“The mill”, “The river”, “The weir”) all go to the top of `plates.html`",
		"beside `index.html`: the picture `div.row > img` (“the mill from the bridge”) is ", "buried `plates.html`: `figcaption.over` (“Plate ", " of the picture it's laid over in windows 360, 390, 480, 768, 900, 1024, 1180, 1440 and 1920 pixels wide: put it under",
		"ghost `plates.html`: once `div#seer`, which `a.plate` (“See plate one large”) opens, is closed, it goes on lying over the page unseen", "twice `plates.html`: `two.png` shows 2 times on this page, cut the same way",
		"ghost `veil.html`: `div#veil` lies over the whole page unseen and takes every click", "lost `plates.html`: `button.menu` (“☰”) opens its menu over itself on a phone (`header.top.cover > nav` lies over it)", "lost `boxes.html`: `button.menu` (“☰”) opens its menu over itself on a phone (`header.top.cover > nav` lies over it), so only a tap on the dimmed page beside it closes it", "tick `boxes.html`: ticking `label` (“I have read it”) shows nothing",
		"apart `boxes.html`: the box to tick of `label` (“Write to me”) stands on a line of its own above its words", "close `boxes.html`: the words of `a.b` (“Order”) touch its sides",
		"uneven `boxes.html`: `h1.big` starts further in than the `p.lead` beside it", "narrow `boxes.html`: on a phone `div.pair` keeps its columns side by side",
		"link `boxes.html`: `a.plate` (“The cellar”) goes to `#cellar`, and nothing on the page has that id",
		"gaps `boxes.html`: the pictures of `div.wall`'s grid leave 2 holes among them, the largest ",
		"short `boxes.html`: the pictures in `div.wall` end before their places do, in 1 of 6"} {
		if !strings.Contains(told, w) {
			t.Errorf("%q isn't in it", w)
		}
	}
	if t.Failed() {
		t.Log(told)
	}
}

// Their likes, which are as they should be.
func TestTheWalkKnowsThemFromTheirLikes(t *testing.T) {
	words := strings.Repeat("The mill stands where the river turns, and has done since before the town had a name. ", 6)
	s, told := seenSite(t, map[string]string{
		"index.html": seenPage("Home", "shut", `<h1 class="big mid">Home</h1><p class="mid">Under it, centred.</p><div class="cards"><a href="plates.html#a">The mill</a><a href="plates.html#b">The river</a><a href="boxes.html">The boxes</a></div>
<div class="row"><img src="one.png" alt="the mill from the bridge" style="width:100%;aspect-ratio:4/3;object-fit:cover"><div><p>`+words+`</p></div></div>
<div class="pair"><p>Open</p><p>Nine to five, every day but Monday.</p></div><div class="wall even">`+wall("wide", "", "", "wide", "", "")+`</div><h2 style="position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)">For a screen reader alone</h2>
<p><img src="two.png" alt="the river" style="width:200px;height:100px;object-fit:cover"> <img src="more/two.png" alt="another river" style="width:200px;height:100px;object-fit:cover"></p>
<p><a class="plate" href="#rent">Rent</a> <a class="plate" href="#buy">Buy</a></p><p data-view="rent">Two mills to rent, by the week.</p><p data-view="buy" hidden>None to buy just now.</p><div class="pair kind"><p>`+words[:260]+`</p><p>`+words[:240]+`</p></div>`),
		"plates.html": seenPage("Plates", "cover inner", `<h1>Plates</h1><div class="shots"><figure id="a"><img src="one.png" alt="the mill"><figcaption class="edge">The mill by the river</figcaption></figure>
<figure id="b"><img src="two.png" alt="the river, its left bank" style="object-position:0 50%"></figure><figure><img src="two.png" alt="the river, its right bank" style="object-position:100% 50%"></figure></div>
<div style="position:relative"><img src="three.png" alt="" style="position:absolute;inset:0;width:300px;height:140px;object-fit:cover"><div style="position:relative;background:rgba(0,0,0,.8);color:#fff;padding:20px;width:300px;height:140px"><p style="margin:0">Words over a picture that's only a backdrop.</p></div></div>
<p><a class="plate" data-see="seer" href="one.png">See plate one large</a> <a class="raw" href="two.png">The river alone</a> <a class="raw" target="_blank" href="three.png">The weir in a tab of its own</a></p><form class="rite"><div><label>Name <input name="who" required></label> <button>Enter the rite</button></div><p hidden>Your name is counted, and the ferry must pass you twice before you need a coin.</p></form><div id="seer" class="seer well" hidden><img src="one.png" alt="plate one, large" style="width:300px"></div>`),
		"boxes.html": seenPage("Boxes", "", `<h1>Boxes</h1><p>The <b style="font-size:27px">weir</b> above the mill.</p><div style="width:140px"><h2 class="mid">Weir</h2><p>Words to the left under a title in the middle.</p></div><p class="menuish"><a href="index.html">Home</a> <a class="b" href="plates.html" style="padding:6px 14px">Order</a></p>
<form class="drawn"><p><label>Name <input name="who" required style="position:static;opacity:1;width:auto;height:auto"></label></p><p><label><input type="checkbox" name="yes"><i></i> I have read it</label></p><p><label style="display:block"><input type="checkbox" name="own" style="position:static;opacity:1"> Write to me, now and then, when there's something to say about the mill, the river that it stands on, or the weir above the two of them</label></p><button>Send</button><output></output></form>`),
	})
	for _, f := range s.Faults {
		if f.Kind != "small" {
			t.Errorf("%s %s (%s): %s", f.Page, f.Kind, f.At, f.Say)
		}
	}
	if t.Failed() {
		t.Log(told)
	}
}

// What the next two judges saw on six more of them, and only then the walk.
const seenCSS2 = `<style>.stuck{position:sticky;top:0} .tabs nav{display:inline-flex;gap:28px;letter-spacing:.3em;margin-left:20px} .tabs nav a{flex:0 1 auto}
@media(max-width:700px){.tabs nav{display:none} .tabs nav.on{display:block;position:static}}
.open{position:relative;overflow:hidden;padding:20px} .open h1{font-size:84px;margin:0} .cue{position:absolute;left:20px;top:150px;margin:0;font-size:14px}
.band{position:relative;min-height:300px;padding:30px;color:#fff;background:#222} .band>img{position:absolute;inset:0;width:100%;height:100%;object-fit:cover} .band>div{position:relative;z-index:3}
.under::before{content:"";position:absolute;inset:0;background:linear-gradient(rgba(0,0,0,.7),rgba(0,0,0,.9))}
.box>div::before{content:"";position:absolute;z-index:-1;left:0;top:0;width:min(100%,500px);height:100%;background:linear-gradient(90deg,rgba(0,0,0,.85),rgba(0,0,0,.6) 55%,rgba(0,0,0,0))}
.said::after{content:"”"} .said cite{display:block} .mid2{text-align:center} .thin{max-width:300px}
.deal{display:grid;grid-template-columns:repeat(3,1fr);gap:12px} .deal article{padding:12px;background:#eee} @media(max-width:700px){.deal{grid-template-columns:1fr}} .tall{height:1500px}</style>`

const seenOrder = `<section id="order"><h2>Order</h2><form class="quiet"><p><label>Name <input name="who"></label></p><p><label>Which <select name="which"><option value="">Choose one</option><option value="a">The Miller's Edition, 20</option><option value="b">Weir Edition, 40</option><option value="c">River, 60</option></select></label></p><p><label><input type="checkbox" name="known"> I know the mill is made up</label></p><button>Order</button><p class="ok" hidden></p><output hidden></output></form></section>`

// seenPic is a picture of that shape, light at one side and dark at the other.
func seenPic(w, h int) string {
	m := image.NewGray(image.Rect(0, 0, w, h))
	for i := range m.Pix {
		m.Pix[i] = uint8(60 + 150*(i%w)/w)
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, m, nil)
	return b.String()
}

func seenDeals(more string) (s string) {
	for _, n := range []string{"The Miller's Edition", "Weir Edition", "River Edition"} {
		s += `<article><h3>` + n + `</h3><p>What comes with it.</p><p><a class="plate" href="#order"` + more + `>Order it</a></p></article>`
	}
	return `<div class="deal">` + s + `</div>`
}

func TestTheWalkFindsWhatTheNextTwoSaw(t *testing.T) {
	words := strings.Repeat("The mill stands where the river turns, and has done since before the town had a name. ", 4)
	s, told := seenSite(t, map[string]string{
		"tall.jpg": seenPic(60, 96), "wide.jpg": seenPic(160, 60),
		"index.html": strings.Replace(seenPage("Home", "tabs", seenCSS2+`<section class="open"><h1>WATERMILLS</h1><div style="position:relative"><p>Forty mills on one river, and who kept them.</p><p style="position:absolute;left:30px;top:2px;margin:0">Scroll down to the weir</p></div></section>
<p><a class="plate" href="boxes.html#sluice">The sluice</a></p><img src="tall.jpg" alt="Ann, who kept the mill" style="display:block;width:100%;height:190px;object-fit:cover">
<article><h3>The weir gives way</p><p>`+words+`</p></article><h2 class="mid2">Come and see it</h2><p class="mid2 thin">Every day but Monday, from nine until the light goes.</p>`), ">Plates</a> <a href=\"boxes.html\">Boxes</a></nav>", ">The plates of the mill</a> <a href=\"boxes.html\">The boxes in the loft</a></nav>", 1),
		"plates.html": seenPage("Plates", "", seenCSS2+`<h1>Plates</h1><section class="band under"><img src="wide.jpg" alt="the mill from the bridge"><div><h2>Pay the miller</h2><p>`+words+`</p></div></section>
<blockquote class="said">It turns, whatever they say.<cite>The miller</cite></blockquote><section class="band box"><img src="wide.jpg" alt="" ><div style="margin-top:60px;height:180px"><h2>The river</h2><p>In flood.</p></div></section>`),
		"boxes.html": seenPage("Boxes", "stuck", seenCSS2+`<h1>Boxes</h1>`+seenDeals("")+seenOrder+`<div class="tall"><p>A long way down.</p></div><section id="sluice"><h2 style="margin:0">The sluice</h2><p>`+words+`</p></section><div class="tall"></div>
<script>document.querySelector(".quiet").addEventListener("submit", (e) => { e.preventDefault(); const f = e.target, ok = f.querySelector(".ok"); if (!f.who.value || !f.which.value || !f.known.checked) { (f.who.value ? f.which.value ? f.known : f.which : f.who).focus(); if (!f.who.value) { ok.hidden = false; ok.textContent = "Please give a name."; } return; } ok.hidden = false; ok.textContent = "The line is written"; const p = document.createElement("p"); p.textContent = "Your name is counted. The keeper must pass you twice on the nightly round and find you legible, both times, before the wheel is let go."; ok.after(p); });</script>`),
	})
	want := []string{"asks", "beneath", "both", "crop", "edge", "lands", "middle", "mute", "open", "past", "quote", "split"}
	var got []string
	for _, f := range s.Faults {
		if f.Kind != "small" {
			got = append(got, f.Kind)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("%v, not %v", got, want)
	}
	for _, w := range []string{
		"asks `boxes.html`: the buttons in the cards of “The Miller's Edition”, “Weir Edition”, “River Edition” (`a.plate` (“Order it”), say) go to the form, which then asks which one all over again",
		"beneath `plates.html`: the shade over the picture in `section.band.under` (its ::before) lies under the picture (`section.band.under > img`)",
		"both `index.html`: `p` (“Forty mills on one river, and who kept t”) and `p` (“Scroll down to the weir”) are written over each other at every width",
		"crop `index.html`: the upright picture `img` (“Ann, who kept the mill”) is cut to a strip of its middle at every width, 11% of it",
		"edge `plates.html`: the shade of `section.band.box > div::before` stops across the picture it lies on, so it shows as a dark box with a hard edge at its left, top and bottom",
		"lands `boxes.html`: a link to a place on it lands with the place's first line under the bar that stays at the top of the window: give html a scroll-padding-top of 88 pixels",
		"middle `index.html`: `p.mid2.thin` is set in the middle, but its box isn't: its words stand 380 pixels to the left of the `h2.mid2` above them",
		"mute `boxes.html`: the form `form.quiet` (with `input`) says nothing when only its box to tick is left empty",
		"open `index.html`: the heading h3 “The weir gives way", "past `index.html`: the end of `section > h1` (“WATERMILLS”) is cut off in windows from 360 to 480 pixels wide: it runs 249 pixels past",
		"quote `plates.html`: the closing quotation mark of `blockquote.said` stands alone on a line, after the `blockquote.said > cite` in it",
		"split `index.html`: the menu's “The plates of the mill” breaks onto two lines in a window 768 pixels wide"} {
		if !strings.Contains(told, w) {
			t.Errorf("%q isn't in it", w)
		}
	}
	if t.Failed() {
		t.Log(told)
	}
}

// Their likes: a title that breaks onto two lines, names that run past on purpose, a picture held by its top, a mark
// on the words' own element, a panel, a shade that covers the picture or ends at its edge, a form that says so.
func TestTheWalkKnowsThoseFromTheirLikes(t *testing.T) {
	words := strings.Repeat("The mill stands where the river turns, and has done since before the town had a name. ", 4)
	s, told := seenSite(t, map[string]string{
		"tall.jpg": seenPic(60, 96), "wide.jpg": seenPic(160, 60),
		"index.html": strings.Replace(seenPage("Home", "tabs", seenCSS2+`<section class="open"><h1>THE OLD MILLS</h1><div style="position:relative"><p>Forty mills on one river, and who kept them.</p><p style="position:absolute;left:30px;top:2px;margin:0;background:#fff">Ann, Ben and Cyd</p></div>
<p style="white-space:nowrap;animation:run 30s linear infinite"><span>`+words+`</span></p><p style="white-space:nowrap;overflow:hidden;text-overflow:ellipsis">`+words+`</p></section><style>@keyframes run{to{transform:translateX(-50%)}}</style>
<p><a class="plate" href="boxes.html#sluice">The sluice</a></p><img src="tall.jpg" alt="Ann, who kept the mill" style="display:block;width:100%;height:190px;object-fit:cover;object-position:50% 12%"><img src="tall.jpg" alt="Ben, who kept it after" style="width:120px;height:160px;object-fit:cover">
<article><h3>The weir <span>gives way</span></h3><p>`+words+`</p></article><h2 class="mid2">Come and see it</h2><p class="mid2 thin" style="margin-inline:auto">Every day but Monday, from nine until the light goes.</p>`), ">Boxes</a></nav>", ">The<br>boxes</a></nav>", 1),
		"plates.html": seenPage("Plates", "", seenCSS2+`<h1>Plates</h1><section class="band under"><img src="wide.jpg" alt="the mill from the bridge" style="z-index:-1"><div><h2>Pay the miller</h2><p>`+words+`</p></div></section>
<section class="band under"><img src="wide.jpg" alt="the mill from the weir" style="position:static;height:240px;object-position:0 0"><div><p>A picture that stands in its place, and the shade over it.</p></div></section>
<blockquote><p class="said">It turns, whatever they say.</p><cite>The miller</cite></blockquote><blockquote class="said">It turns, <em>whatever they say.</em></blockquote><blockquote class="said"><b style="display:block">Of the wheel</b> It turns, and turns.</blockquote>
<section class="band"><img src="wide.jpg" alt=""><div style="margin-top:60px;height:180px;background:linear-gradient(90deg,rgba(0,0,0,.85),rgba(0,0,0,0));border:1px solid #888;padding:10px"><h2>The river</h2><p>A panel with a line round it.</p></div></section>
<section class="band" style="padding:0"><img src="wide.jpg" alt=""><div style="height:300px;padding:30px;background:linear-gradient(rgba(0,0,0,0),rgba(0,0,0,.9))"><h2>The bank</h2><p>In flood.</p></div></section>`),
		"boxes.html": seenPage("Boxes", "stuck", seenCSS2+`<style>html{scroll-padding-top:90px}</style><h1>Boxes</h1>`+seenDeals(` onclick="const s = document.querySelector('select'), n = this.closest('article').querySelector('h3').textContent.split(' ').slice(-2)[0]; s.value = [...s.options].find((o) => o.text.includes(n)).value"`)+strings.Replace(seenOrder, "</label></p><button>", `</label> <b class="no" role="alert"></b></p><button>`, 1)+`<div class="tall"><p>A long way down.</p></div><section id="sluice"><h2 style="margin:0">The sluice</h2><p>`+words+`</p></section><div class="tall"></div>
<script>document.querySelector(".quiet").addEventListener("submit", (e) => { e.preventDefault(); const f = e.target, ok = f.querySelector(".ok"), no = f.querySelector(".no"); no.textContent = f.known.checked ? "" : "Tick this one"; if (!f.who.value || !f.which.value || !f.known.checked) return; ok.hidden = false; ok.textContent = "The line is written"; const p = document.createElement("p"); p.textContent = "Your name is counted. The keeper must pass you twice on the nightly round and find you legible, both times, before the wheel is let go."; ok.after(p); });</script>`),
	})
	for _, f := range s.Faults {
		if f.Kind != "small" {
			t.Errorf("%s %s (%s): %s", f.Page, f.Kind, f.At, f.Say)
		}
	}
	if t.Failed() {
		t.Log(told)
	}
}

func TestWhatAFormSaysTurnsAnswersAway(t *testing.T) {
	for said, want := range map[string]bool{
		"Please fill in every field.": true, "This field is required": true, "Choose an edition": true, "Enter your e-mail": true, "": false,
		"Your answers, all nine of them, have been looked at with care by the keeper, and one of them is missing.":                                true,
		"The line is written / Your name is counted. The keeper must pass you twice on the nightly round and find you legible, both times.":       false,
		"Thank you. You must bring the letter with you.":                                                                                          false,
		"Your place at the wheel / We need nothing more from you than this, and will write when the river is low enough for the crossing to open": false,
	} {
		if got := refusal(said); got != want {
			t.Errorf("%q: %v", said, got)
		}
	}
}

// What the last two judges saw on one more: cards whose picture takes the whole box, so that their title and words are
// pushed out of it, and a link that names a part of a page and goes to the page's top. And their likes: words that wait
// to be moved in, a list folded to nothing, slides beside the one that shows, words for a screen reader, a text cut
// with some of it to be seen, a part near the top, a page that's called what its part is.
func TestTheWalkFindsWhatTheLastTwoSaw(t *testing.T) {
	const css = `<style>.tiles{display:grid;grid-template-columns:repeat(3,1fr);gap:16px} .tiles a{display:block;height:220px;overflow:hidden;background:#eee;color:#111;text-decoration:none} .tiles img{display:block;width:100%;height:100%;object-fit:cover}
.good a{height:auto} .good img{height:120px} .hover a{position:relative} .hover b{position:absolute;left:0;right:0;top:100%;padding:10px;transition:top .2s} .hover a:hover b{top:60%}
.slides{width:600px;height:90px;overflow:hidden;white-space:nowrap} .slides div{display:inline-block;width:600px;white-space:normal} .fold{height:0;overflow:hidden} .thumb{width:200px;height:120px;overflow:hidden;position:relative} .thumb img{width:200px;height:120px;display:block}
.sr{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)} .more{height:80px;overflow:hidden} .long{height:1300px}</style>`
	words := strings.Repeat("The mill stands where the river turns, and has done since before the town had a name. ", 5)
	tile := func(name string) string {
		return `<a href="mills.html#millers"><img src="wide.jpg" alt="` + name + `"><h3>` + name + `</h3><p>What it ground, and for whom.</p></a>`
	}
	page := func(title, body string) string {
		return strings.Replace(seenPage(title, "", css+body), "</body>", `<footer><p><a href="index.html">Home</a> &middot; <a href="index.html">News &amp; notes</a> &middot; <a href="index.html">The mills</a> &middot; <a href="mills.html">The millers</a> &middot; <a href="mills.html#top">What they left</a> &middot; <a href="mills.html#left">What they built</a> &middot; <a href="mills.html#top">Who came after</a> &middot; <a href="mills.html#who">Who they were</a></p></footer></body>`, 1)
	}
	s, told := seenSite(t, map[string]string{"wide.jpg": seenPic(160, 60),
		"index.html": page("Home", `<h1>Home</h1><h2>The mills</h2><div class="tiles">`+tile("The mill at the weir")+tile("The tide mill")+tile("The windmill")+`</div><div class="long"><p>`+words+`</p></div><h2>News &amp; notes</h2><p>The weir was mended in May.</p>`),
		"mills.html": page("Mills", `<h1>Mills</h1><h2>What they built</h2><h2 id="who">Who they were</h2><div class="tiles good">`+tile("One")+tile("Two")+tile("Three")+`</div><div class="tiles hover"><a href="index.html"><img src="wide.jpg" alt="the weir"><b>What the weir holds back</b></a></div>
<div class="slides"><div><p>The first miller, who built it.</p></div><div><p>The second, who let it fall.</p></div></div><div class="fold"><p>Folded away until it's asked for.</p></div><div class="thumb"><img src="wide.jpg" alt="the tide"><span class="sr">For a screen reader alone, this.</span></div>
<div class="more"><p>`+words+`</p></div><div class="long" id="top"></div><h2>The millers</h2><p>`+words+`</p><h2>What they left</h2><p>`+words+`</p><section id="left"><h2>What they built</h2><p>`+words+`</p></section><h2>Who came after</h2><p>`+words+`</p><h2>Who they were</h2><p>`+words+`</p>
<div style="height:120px;overflow:hidden"><div style="height:120px;overflow:auto"><div style="height:400px"></div><p>Further down the list.</p></div></div><p style="display:block;width:1px;height:1px;overflow:hidden;white-space:nowrap">For a screen reader again.</p>
<a href="index.html" style="display:block;width:200px;height:80px;overflow:hidden;text-indent:-9999px;background:#ccc">The Mill Museum</a><p style="width:36px;height:36px;padding-top:60px;box-sizing:content-box;overflow:hidden;background:#ccc"><i style="display:block;margin-top:120px">Facebook page</i></p>`),
	})
	var got []string
	for _, f := range s.Faults {
		if f.Kind == "gone" || f.Kind == "part" {
			got = append(got, f.Page+" "+f.Kind)
		}
	}
	slices.Sort(got)
	if want := []string{"index.html gone", "index.html gone", "index.html gone", "index.html part", "index.html part"}; !slices.Equal(got, want) {
		t.Errorf("%q, not %q", got, want)
	}
	for _, w := range []string{"nothing of the words in `div.tiles > a` (“The mill at the weir What it ground, and”) is to be seen at every width: what's above them fills the box",
		"the link “News & notes” goes to `index.html`, and the part of that name is 1", " pixels away from there: give that part an id, and put it in the link", "2 links (“What they left”, “Who came after”) go to `mills.html#top`, and the parts of those names are up to 1", " away from there: give each part an id, and put it in its link"} {
		if !strings.Contains(told, w) {
			t.Errorf("%q isn't in it", w)
		}
	}
	if t.Failed() {
		t.Log(told)
	}
}

// A form that says in one line that several fields are empty, and shows none of them to be one, even when it takes one
// to the first; and its likes: words beside each, a red edge, a form that doesn't say which fields it needs.
func TestTheWalkFindsAFormThatMarksNoField(t *testing.T) {
	form := func(kind, attrs string) string {
		return `<form class="` + kind + `" novalidate><p><label>Name <input name="who" ` + attrs + `></label><em></em></p><p><label>E-mail <input name="mail" type="email" ` + attrs + `></label><em></em></p>
<p><label><input type="radio" name="size" value="a" ` + attrs + `> Small</label> <label><input type="radio" name="size" value="b" ` + attrs + `> Large</label><em></em></p><p><label><input type="checkbox" name="yes" ` + attrs + `> I have read it</label><em></em></p><p class="told"></p><p><button>Send it</button></p></form>`
	}
	const js = `<style>.reds .bad{border:2px solid #c00}</style><script>document.querySelectorAll("form").forEach((f) => f.addEventListener("submit", (e) => { e.preventDefault();
const gaps = [f.who, f.mail].filter((x) => !x.value), told = f.querySelector(".told"); if (!f.size.value) gaps.push(f.querySelector("[name=size]")); if (!f.yes.checked) gaps.push(f.yes);
if (!gaps.length) { f.innerHTML = "<p>Thank you, it's on its way.</p>"; return; } told.textContent = "Please give your name, an e-mail address and a size, and tick the box.";
if (f.className === "beside") gaps.forEach((x) => { x.closest("p").querySelector("em").textContent = "Needed"; }); if (f.className === "reds") gaps.forEach((x) => x.classList.add("bad")); if (f.className === "leads") gaps[0].focus(); }))</script>`
	pages := map[string]string{"site.js": "", "index.html": seenPage("Home", "", `<h1>Write to the mill</h1>`+form("quiet", "required")+js)}
	for _, k := range []string{"beside", "reds", "leads"} {
		pages[k+".html"] = seenPage(k, "", `<h1>Write to the mill</h1>`+form(k, "required")+js)
	}
	pages["free.html"] = seenPage("Free", "", `<h1>Write to the mill</h1>`+form("free", "")+js) // it doesn't say which it needs
	s, told := seenSite(t, pages)
	var got []string
	for _, f := range s.Faults {
		if f.Kind == "unmarked" {
			got = append(got, f.Page)
		}
	}
	if !slices.Equal(got, []string{"index.html", "leads.html"}) || !strings.Contains(told, "says so in one place (“Please give your name, an e-mail address and a size, and tick the box.”), and none of the 4 fields it needs shows that it's one of them") {
		t.Errorf("%q\n%s", got, told)
	}
}
