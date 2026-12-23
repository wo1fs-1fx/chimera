package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const stepsForm = `<!doctype html><html><head><meta name="viewport" content="width=device-width, initial-scale=1"><title>Order</title>
<style>body{margin:20px;font:16px sans-serif} .row{margin:12px 0} #cover{position:absolute;left:0;top:1200px;width:300px;height:200px;background:#fdd}
#under{position:absolute;left:40px;top:1260px} .tick input{display:none} .tick span{display:inline-block;width:20px;height:20px;border:1px solid}</style></head><body>
<form id="f"><div class="row"><input id="name" placeholder="Your name" value="old"></div>
<div class="row"><select id="size"><option value="s">Small</option><option value="l">Large one</option></select></div>
<div class="row"><label class="tick"><input type="checkbox" id="agree"><span></span> I agree</label></div>
<div class="row"><input type="date" id="day"> <input type="range" id="many" min="1" max="9" value="2"> <textarea id="note"></textarea></div>
<button id="send">Send order</button></form>
<div class="row"><button id="dead" type="button">Does nothing</button> <button id="boom" type="button">Break it</button> <button id="off" type="button" disabled>Not yet</button>
<button id="ask" type="button">Ask me</button> <button id="loop" type="button">Loop</button></div>
<div class="row"><a id="about" href="about.html">About us</a> <a id="root" href="/about.html">Root link</a> <a id="away" href="https://example.com/x?y=1">Away</a>
<a id="file" download="list.csv" href="data:text/csv,a">Get the list</a> <a id="tab" target="_blank" href="about.html">New tab</a></div>
<form id="post" method="post" action="send.php"><button id="posts">Post it</button></form>
<p id="out">nothing yet</p>
<div id="cover">cover</div><button id="under" type="button">Under it</button><script>document.body.append(document.getElementById("cover"));</script>
<div class="row" style="margin-top:1500px"><button id="low" type="button">Far down</button></div><p id="hid" hidden>hidden</p>
<script>
const $ = (id) => document.getElementById(id), out = $("out"), seen = [];
$("f").addEventListener("submit", (e) => { e.preventDefault(); out.textContent = [$("name").value, $("size").value, $("agree").checked, $("day").value, $("many").value, $("note").value].join("|"); });
$("name").addEventListener("keydown", (e) => seen.push(e.key));
$("boom").onclick = () => { out.textContent = "breaking"; missing.thing(); };
$("ask").onclick = () => { out.textContent = "said " + confirm("Really order it?"); };
$("loop").onclick = () => { for (;;) {} };
$("low").onclick = () => { out.textContent = "low " + navigator.userActivation.isActive; };
$("low").ondblclick = () => { out.textContent = "twice"; };
</script></body></html>`

func stepsFolder(t *testing.T, pages map[string]string) string {
	t.Helper()
	if chromePath() == "" {
		t.Skip("no Chrome here: check_page needs one")
	}
	folder := t.TempDir()
	for name, html := range pages {
		p := filepath.Join(folder, name)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(html), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return folder
}

const stepsGame = `<!doctype html><title>Yard</title><style>body{margin:0;background:#123;overflow:hidden} #menu{position:absolute;inset:0;background:#0008;color:#fff} canvas{display:block}</style>
<canvas id="c" width="1280" height="800"></canvas><div id="menu"><button id="start">Start game</button></div>
<script>
const keys = {}, g = { x: 0, z: 0, yaw: 0, shots: 0, again: 0, locked: false, down: [] };
window.game = g;
const c = document.getElementById("c"), ctx = c.getContext("2d");
document.getElementById("start").onclick = () => { document.getElementById("menu").remove(); c.requestPointerLock(); };
document.addEventListener("pointerlockchange", () => { g.locked = document.pointerLockElement === c; });
addEventListener("keydown", (e) => { keys[e.code] = true; if (e.repeat) g.again++; else g.down.push(e.key + (e.shiftKey ? "+shift" : "")); if (e.code === "KeyK") broken.now(); });
addEventListener("keyup", (e) => { keys[e.code] = false; });
addEventListener("mousemove", (e) => { if (g.locked) g.yaw += e.movementX * 0.01; });
c.addEventListener("mousedown", () => { g.shots++; });
let last = performance.now();
(function loop(t) { const dt = Math.min(0.1, (t - last) / 1000 || 0); last = t; if (keys.KeyW) g.z -= 4 * dt; if (keys.KeyD) g.x += 4 * dt; ctx.fillStyle = "#4a8"; ctx.fillRect(0, 0, 1280, 800); ctx.fillStyle = "#fff"; ctx.fillRect(600 + g.x * 20, 400 + g.z * 20, 40, 40); requestAnimationFrame(loop); })(last);
</script>`

const stepsBoard = `<!doctype html><title>Board</title><style>.col{position:absolute;top:80px;width:200px;height:300px;background:#ddd} #b{left:300px} #ball{position:absolute;left:600px;top:100px;width:60px;height:60px;background:teal;touch-action:none}</style>
<h1>Board</h1><div class="col" id="a"><div id="card" draggable="true" style="width:100px;height:50px;background:gold">Card</div></div><div class="col" id="b"></div><div id="ball"></div>
<div id="tip" style="position:absolute;top:500px">Hover me<span hidden>Tip shown</span></div>
<script>
const $ = (id) => document.getElementById(id);
$("card").ondragstart = (e) => e.dataTransfer.setData("text", "card");
$("b").ondragover = (e) => e.preventDefault();
$("b").ondrop = (e) => { e.preventDefault(); $("b").append($(e.dataTransfer.getData("text"))); };
let off = null, held = 0;
$("ball").onpointerdown = (e) => { off = [e.clientX - $("ball").offsetLeft, e.clientY - $("ball").offsetTop]; held = performance.now(); $("ball").setPointerCapture(e.pointerId); };
$("ball").onpointermove = (e) => { if (off) { $("ball").style.left = e.clientX - off[0] + "px"; $("ball").style.top = e.clientY - off[1] + "px"; } };
$("ball").onpointerup = () => { off = null; window.heldFor = Math.round(performance.now() - held); };
$("tip").onmouseenter = () => { $("tip").lastChild.hidden = false; };
setTimeout(() => { const p = document.createElement("p"); p.id = "late"; p.textContent = "Loaded"; document.body.append(p); }, 1500);
</script>`

const stepsNarrow = `<!doctype html><title>Shop</title><style>body{margin:0} .bar{display:flex} .wide{width:612px;height:40px;background:#fcc} .scroller{overflow-x:auto} .scroller div{width:900px;height:20px}
.pad{display:none} @media (pointer: coarse){.pad{display:block;width:100px;height:60px;background:#888}}</style>
<h1>Shop</h1><div class="wide">Deals</div><div class="scroller"><div>long</div></div><button class="pad" id="pad">Fire</button><p id="got"></p><p>` + "more words " + `</p>
<script>document.getElementById("pad").addEventListener("touchstart", (e) => { document.getElementById("got").textContent = "touched " + e.touches.length; });
document.getElementById("pad").addEventListener("click", () => { document.getElementById("got").textContent += ", clicked"; });
window.facts = () => [innerWidth, innerHeight, screen.width, navigator.maxTouchPoints, matchMedia("(hover: hover)").matches, /Mobi/.test(navigator.userAgent)];</script>`

const stepsOdd = `<!doctype html><title>Odd</title><style>body{height:3000px}</style>
<form id="f"><input id="q"> <select id="s"><option>One</option><option>Two</option></select> <input type="date" id="d"> <input type="color" id="c"> <input type="file" id="u"></form>
<button id="hold">Hold me</button> <button id="go">Go there</button> <a id="next" href="odd2.html">Next</a><p id="o"></p>
<script>const o = document.getElementById("o"); f.onsubmit = (e) => { e.preventDefault(); o.textContent = "asked " + q.value; };
let t; hold.addEventListener("touchstart", () => t = performance.now()); hold.addEventListener("touchend", () => o.textContent = "held " + (performance.now() - t > 900));
go.onclick = () => o.textContent += "+go"; addEventListener("beforeunload", (e) => { e.preventDefault(); });</script>`

// A game's page: its canvas is drawn all the time, whatever the buttons do.
const stepsArcade = `<!doctype html><title>Arcade</title><button id="shop">Shop</button> <button id="fire">Fire</button> <button id="mute">Mute</button><canvas id="c" width="300" height="200"></canvas>
<script>window.g = { shots: 0 }; fire.onclick = () => { g.shots++; }; mute.onclick = () => { mute.textContent = "Muted"; };
(function loop() { c.getContext("2d").fillRect(Math.random() * 300, 9, 4, 4); requestAnimationFrame(loop); })();</script>`

// A page bigger than its window both ways, so a button has to be scrolled to.
const stepsFar = `<!doctype html><title>Far</title><style>body{width:2000px;height:2600px;margin:0} button{position:absolute;top:2300px} #dead{left:1700px} #live{left:1800px}</style>
<button id="dead">Dead</button><button id="live">Live</button><p id="o"></p><script>live.onclick = () => { o.textContent = "yes"; };</script>`

// stepsCase is a check with set 11 and what its result and its line on the page have to say (want),
// and mustn't (not).
type stepsCase struct {
	name, args string
	set        int
	want, not  []string
	shown      string
}

// stepsAtOnce keeps these tests to a few hidden Chromes at a time.
var stepsAtOnce = make(chan struct{}, 5)

func runStepsCases(t *testing.T, folder string, cases []stepsCase) {
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			stepsAtOnce <- struct{}{}
			defer func() { <-stepsAtOnce }()
			if c.set == 0 {
				c.set = toolSetSteps
			}
			ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "Fake Flash", folder: folder, set: c.set}
			res, shown, bad := toolCall(t, ts, "check_page", c.args)
			if bad || c.shown != "" && shown != c.shown {
				t.Errorf("%q (bad %v), want %q", shown, bad, c.shown)
			}
			at := 0
			for _, w := range c.want { // in this order
				i := strings.Index(res[at:], w)
				if i < 0 {
					t.Errorf("no %q (after what came before it)", w)
					continue
				}
				at += i
			}
			for _, w := range c.not {
				if strings.Contains(res, w) {
					t.Errorf("it says %q", w)
				}
			}
			if t.Failed() {
				t.Log(res)
			}
		})
	}
}

// check_page in set 11 uses a page as a person would before it looks: a form filled in and sent,
// buttons found by what they say, a dead button and a covered one said, the script error a click
// brings beside that click, links to other pages of the folder followed and the rest called off, a
// download not taken, a script that never ends let go of. In real Chrome.
func TestCheckPageUsesAPage(t *testing.T) {
	t.Parallel()
	folder := stepsFolder(t, map[string]string{"form.html": stepsForm, "odd.html": stepsOdd, "odd2.html": "<!doctype html><title>Two</title><p>second</p>",
		"loop.html":  `<!doctype html><title>Loop</title><h1>Hello</h1><script>setTimeout(() => { for (;;) {} }, 200)</script>`,
		"about.html": `<!doctype html><title>About</title><body><h1>About the shop</h1><script>console.error("about broke")</script>`})
	runStepsCases(t, folder, []stepsCase{
		{name: "a form", args: `{"path":"form.html","wait_seconds":0.3,"steps":[{"do":"type","on":"#name","text":"Ann Lee, 日本é!"},{"do":"type","on":"#size","text":"large"},{"do":"click","on":"#agree"},{"do":"click","on":"#size"},
			{"do":"type","on":"#day","text":"2026-12-24"},{"do":"type","on":"#many","text":"7"},{"do":"type","on":"#note","text":"a\nb"},{"do":"click","on":"Send order"},{"do":"read","js":"out.textContent"},{"do":"read","js":"seen.slice(0,5)"}]}`,
			want: []string{"(1280 × 800), as the chat shows pages", "then it ran for 0.3 seconds.\nThen, as a person would:\n1. type \"Ann Lee, 日本é!\" in `#name`: typed in `input#name`\n",
				"2. type \"large\" in `#size`: `select#size` is now \"Large one\"\n3. click `#agree`: clicked `input#agree` (\"I agree\")\n4. click `#size`: clicked `select#size` (", "); its list doesn't open in a hidden Chrome: a type step picks one by its words\n", "`input#day` is now \"2026-12-24\"", "`input#many` is now \"7\"",
				"8. click `Send order`: clicked `button#send` (\"Send order\")\n9. read `out.textContent`: `\"Ann Lee, 日本é!|l|true|2026-12-24|7|a\\nb\"`\n10. read `seen.slice(0,5)`: `[\"A\",\"n\",\"n\",\" \",\"L\"]`\nTitle: \"Order\"",
				"No script errors, console errors or failed loads."},
			not: []string{"nothing on the page changed"}, shown: "Checked `form.html`, after 10 steps: no errors"},
		{name: "buttons", args: `{"path":"form.html","wait_seconds":0.3,"steps":["click #dead","click #boom","click #off","click #ask","click #low","read out.textContent",{"do":"dblclick","on":"#low"},"read out.textContent","click #under","click #strt","click #dead"]}`,
			want: []string{"1. click `#dead`: clicked `button#dead` (\"Does nothing\"); nothing on the page changed (no element, text or address)\n",
				"2. click `#boom`: clicked `button#boom` (\"Break it\"); a script error came with it: Uncaught ReferenceError: missing is not defined (`form.html`, line 21,",
				"3. click `#off`: clicked `button#off` (\"Not yet\"), which is disabled", "4. click `#ask`: clicked `button#ask` (\"Ask me\"); it opened a dialog, answered OK: \"Really order it?\"\n",
				"5. click `#low`: clicked `button#low` (\"Far down\")\n6. read `out.textContent`: `\"low true\"`\n7. double-click `#low`: ", "8. read `out.textContent`: `\"twice\"`\n",
				"9. click `#under`: clicked where `button#under` (\"Under it\") is, but `div#cover` is over it there and got the click\n",
				"10. click `#strt`: not done: nothing on the page matches it, and nothing to click says that. What could be clicked: `input#name` (\"Your name\")", "`button#send` (\"Send order\")",
				"The 1 step after that wasn't done.\n", "Script errors (1):"},
			shown: "Checked `form.html`, after 11 steps: 1 script error, and step 10 of 11 couldn't be done"},
		{name: "a button by other words", args: `{"path":"form.html","wait_seconds":0.3,"steps":["click Send my order now"]}`,
			want:  []string{"nothing to click says that. What could be clicked: `button#send` (\"Send order\"), `input#name` (\"Your name\")"},
			shown: "Checked `form.html`, after 1 step: no errors, but step 1 of 1 couldn't be done"},
		{name: "links", args: `{"path":"form.html","wait_seconds":0.3,"steps":["click #root","click #away","click #file","click #tab","click #posts","click About us","read document.title"]}`,
			want: []string{"it would go to `/about.html`, but an address that starts with / isn't in the chat's folder, so it leads nowhere here: write it without the /\n",
				"it would go to https://example.com/x, away from the chat's folder, so it stayed\n", "it gave a file to download, `list.csv` (not saved here)\n", "it opened `about.html` in a new tab\n",
				"it would send its form to `send.php` (nothing answers that here, so it stayed)\n", "6. click `About us`: clicked `a#about` (\"About us\"); it went to `about.html`; a console error came with it: about broke (`about.html`, line 1)\n7. read `document.title`: `\"About\"`\n",
				"It's on `about.html` now, and that's the page the rest of this is about.\nTitle: \"About\"", "Console errors (1):"},
			not: []string{"Didn't load"}, shown: "Checked `form.html`, after 7 steps: 1 console error"},
		{name: "a script without end", args: `{"path":"form.html","wait_seconds":0.3,"steps":["click #loop","click #dead"]}`,
			want:  []string{"1. click `#loop`: the page stopped answering: a script on it runs without end (Chimera stopped that script)\nThe 1 step after that wasn't done.\n", "Title: \"Order\""},
			shown: "Checked `form.html`, after 2 steps: no errors, but step 1 of 2 couldn't be done"},
		{name: "one without end before any step", args: `{"path":"loop.html","wait_seconds":0.5}`, // which told nothing but "no errors"
			want: []string{"Title: \"Loop\"\nOn it: 5 characters of text (\"Hello\")", "Script errors (1):\n- the page stopped answering: a script on it runs without end (Chimera stopped that script)\n"},
			not:  []string{"No script errors"}, shown: "Checked `loop.html`: 1 script error"},
		{name: "keys and menus", args: `{"path":"odd.html","wait_seconds":0.5,"steps":[{"do":"type","on":"#q","text":"pears"},{"do":"press","key":"Enter"},{"do":"read","js":"o.textContent"},{"do":"click","on":"#s"},{"do":"click","on":"#d"},{"do":"click","on":"#u"},
			{"do":"click","on":"button:has-text('Go there')"},{"do":"press","on":"#go","key":"Enter"},{"do":"click","on":"text=Go there"},{"do":"read","js":"o.textContent"},{"do":"click","on":"#next"},{"do":"read","js":"document.title"},{"do":"click","on":"p"}]}`,
			want: []string{"3. read `o.textContent`: `\"asked pears\"`", "it asked for a file (none was given)", "8. press Enter in `#go`: in `button#go`", "10. read `o.textContent`: `\"asked pears+go+go+go\"`", "it went to `odd2.html`", "12. read `document.title`: `\"Two\"`"}},
		{name: "scrolling", args: `{"path":"odd.html","wait_seconds":0.2,"steps":[{"do":"scroll","to":"600"},{"do":"scroll","to":"-200"},{"do":"press","key":"PageDown"},{"do":"read","js":"scrollY > 700"},{"do":"scroll","to":"#hold"},{"do":"scroll","to":"bottom"}]}`,
			want: []string{"1. scroll 600: the page is 600 pixels down\n2. scroll -200: the page is 400 pixels down\n", "4. read `scrollY > 700`: `true`\n5. scroll #hold: to `button#hold` (\"Hold me\"); the page is 0 pixels down\n6. scroll bottom: the page is 2,216 pixels down\n",
				"The screenshot shows 2,216 to 3,016."}},
		{name: "the older sets", set: toolSetThink, args: `{"path":"form.html","wait_seconds":0.3,"screen":"phone","steps":["click #boom"]}`,
			want: []string{"(1280 × 800), as the chat shows pages", "No script errors"}, not: []string{"as a person would"}, shown: "Checked `form.html`: no errors"},
	})
}

// And plays a page: the mouse locked as the game asks and turned, keys held as long as they're to be,
// one and two at once, a drag by a card's own handlers and by a pointer's, what the page's scripts hold
// read back. At a phone's size it's 390 pixels wide with touch, what sticks out of it is named, and a
// page without the viewport tag is said to be tiny on a real one. A dialog no longer holds the check,
// in any set.
func TestCheckPagePlaysAPageAtAnySize(t *testing.T) {
	t.Parallel()
	folder := stepsFolder(t, map[string]string{"game.html": stepsGame, "arcade.html": stepsArcade, "far.html": stepsFar, "board.html": stepsBoard, "narrow.html": stepsNarrow, "form.html": stepsForm, "odd.html": stepsOdd,
		"alert.html": `<!doctype html><title>Hi</title><p>text</p><script>alert("Welcome!"); document.title = "after";</script>`})
	runStepsCases(t, folder, []stepsCase{
		{name: "a game", args: `{"path":"game.html","wait_seconds":0.3,"steps":[{"do":"read","js":"game.locked"},{"do":"click","on":"Start game"},{"do":"press","key":"w","seconds":1},{"do":"read","js":"[game.locked, game.z < -2.5 && game.z > -7, game.again > 5]"},
			{"do":"press","key":"Shift+w","seconds":0.5},{"do":"press","key":"w+d","seconds":0.6},{"do":"read","js":"game.x > 1"},{"do":"move","to":"+300,0","seconds":0.5},{"do":"read","js":"Math.round(game.yaw * 100)"},{"do":"click"},{"do":"click"},
			{"do":"read","js":"[game.shots, ...game.down]"},{"do":"press","key":"k"},{"do":"read","js":"keys"},{"do":"read","js":"nope.x"},{"do":"read","js":"document.querySelector('canvas')"}]}`,
			want: []string{"1. read `game.locked`: `false`\n2. click `Start game`: clicked `button#start` (\"Start game\")\n3. press w for 1 s: done\n", ": `[true,true,true]`\n", "7. read `game.x > 1`: `true`\n",
				"the page has the mouse locked, so it was moved by +300, +0\n9. read `Math.round(game.yaw * 100)`: `300`\n10. click the middle of the window: clicked `canvas#c`\n",
				"`[2,\"w\",\"Shift+shift\",\"W+shift\",\"w\",\"d\"]`", "13. press k: done; a script error came with it: Uncaught ReferenceError: broken is not defined (`game.html`, line 9,",
				"`{\"KeyW\":false,\"ShiftLeft\":false,\"KeyD\":false,\"KeyK\":false}`", "it threw ReferenceError: nope is not defined (a module script's own names can't be read from outside it: put what you want to read on window)\n",
				"`<canvas id=\"c\" width=\"1280\" height=\"800\"></canvas>`\n"}, shown: "Checked `game.html`, after 16 steps: 1 script error"},
		{name: "an arcade's buttons", args: `{"path":"arcade.html","wait_seconds":0.2,"steps":["click Shop","click Fire","read g.shots","click Mute"]}`,
			want: []string{"1. click `Shop`: clicked `button#shop` (\"Shop\"); no element or text on the page changed; what its canvas shows isn't seen here, so read a value to know whether it did anything\n",
				"2. click `Fire`: clicked `button#fire` (\"Fire\"); no element or text", "3. read `g.shots`: `1`\n4. click `Mute`: clicked `button#mute` (\"Mute\")\n"}, not: []string{"nothing on the page changed"}},
		{name: "a dead button far down", args: `{"path":"far.html","wait_seconds":0.2,"steps":["click Dead","click Live"]}`,
			want: []string{"1. click `Dead`: clicked `button#dead` (\"Dead\"); nothing on the page changed (no element, text or address)\n2. click `Live`: clicked `button#live` (\"Live\")\n"}},
		{name: "a dead button far down on a phone", args: `{"path":"far.html","wait_seconds":0.2,"screen":"phone","steps":["click Dead","click Live"]}`,
			want: []string{"1. click `Dead`: tapped `button#dead` (\"Dead\"); nothing on the page changed (no element, text or address)\n2. click `Live`: tapped `button#live` (\"Live\")\n"}},
		{name: "dragging", args: `{"path":"board.html","wait_seconds":0.2,"steps":[{"do":"drag","on":"#card","to":"#b"},{"do":"read","js":"document.querySelector('#b #card') !== null"},{"do":"drag","on":"#ball","to":"+200,+50"},{"do":"read","js":"[ball.offsetLeft, ball.offsetTop]"},
			{"do":"move","to":"#tip"},{"do":"wait","on":"#late"},{"do":"hold","on":"#ball","seconds":1.2},{"do":"read","js":"heldFor > 1100"},{"do":"wait","on":"#never","seconds":0.5}]}`,
			want: []string{"1. drag `#card` to `#b`: from `div#card` (\"Card\") to 400, 230\n", ": `true`\n", ": `[800,150]`\n", "5. move the mouse to `#tip`: over `div#tip`", "6. wait for `#late`: it showed after ", "7. click `#ball` for 1.2 s: clicked `div#ball`\n8. read `heldFor > 1100`: `true`\n",
				"9. wait for `#never`: not done: nothing on the page matched it in 0.5 s\n", "Tip shown"}},
		{name: "a phone", args: `{"path":"narrow.html","wait_seconds":0.2,"screen":"phone","steps":[{"do":"read","js":"facts()"},{"do":"click","on":"#pad"},{"do":"read","js":"got.textContent"},{"do":"move","to":"10,10"}]}`,
			want: []string{"(390 × 844, a phone's, with touch), as the chat shows pages", "`[390,844,390,5,false,true]`\n2. click `#pad`: tapped `button#pad` (\"Fire\")\n3. read `got.textContent`: `\"touched 1, clicked\"`\n",
				"not done: a touch screen has no mouse to move: drag instead\n", "It's 612 pixels wide, so it scrolls sideways in the 390 window: `div.wide` (to 612 pixels) sticks out on the right.\nIt has no viewport tag, so a real phone would lay it out about 980 pixels wide"},
			shown: "Checked `narrow.html` at a phone's size, after 4 steps: no errors, but step 4 of 4 couldn't be done"},
		{name: "a long press", args: `{"path":"odd.html","wait_seconds":0.2,"screen":"phone","steps":[{"do":"hold","on":"#hold","seconds":1},{"do":"read","js":"o.textContent"},{"do":"scroll","to":"600"}]}`,
			want: []string{"`\"held true\"`\n3. scroll 600: the page is 600 pixels down\n"}},
		{name: "a phone's page as it should be", args: `{"path":"form.html","wait_seconds":0.2,"screen":"phone"}`, want: []string{"(390 × 844, a phone's, with touch)"}, not: []string{"viewport tag", "scrolls sideways", "as a person would"}, shown: "Checked `form.html` at a phone's size: no errors"},
		{name: "a size", args: `{"path":"narrow.html","wait_seconds":0.2,"screen":"1024x768"}`, want: []string{"(1024 × 768), as the chat shows pages"}, not: []string{"viewport tag", "scrolls sideways"}, shown: "Checked `narrow.html` at 1024 × 768: no errors"},
		{name: "a dialog", args: `{"path":"alert.html","wait_seconds":0.2}`, want: []string{"It opened 1 dialog, answered OK: \"Welcome!\".\nTitle: \"after\""}},
		{name: "a dialog in set 2", set: toolSetMake, args: `{"path":"alert.html","wait_seconds":0.2}`, want: []string{"It opened 1 dialog, answered OK: \"Welcome!\".\nTitle: \"after\""}},
	})
}

// What check_page's screen and steps may be written as: a model's own ways are taken, and what can't be
// read is said, before Chrome is started.
func TestStepsAndScreensAsModelsWriteThem(t *testing.T) {
	for in, want := range map[string]pageScreen{
		``: deskScreen, `null`: deskScreen, `"desktop"`: deskScreen, `""`: deskScreen, `"1280x800"`: deskScreen,
		`"phone"`: {390, 844, true, "phone"}, `"Mobile"`: {390, 844, true, "phone"}, `"iPhone 15"`: {390, 844, true, "phone"}, `"phone (360x740)"`: {360, 740, true, "phone"}, `"phone landscape"`: {844, 390, true, "phone"},
		`"tablet"`: {820, 1180, true, "tablet"}, `"1024x768"`: {1024, 768, false, ""}, `"1024 × 768"`: {1024, 768, false, ""}, `"669x951 touch"`: {669, 951, true, ""}, `"844x390"`: {844, 390, true, ""}, `"400x700 mouse"`: {400, 700, false, ""},
		`390`: {390, 844, true, ""}, `"390px"`: {390, 844, true, ""}, `1600`: {1600, 800, false, ""}, `{"width": 414, "height": 896}`: {414, 896, true, ""}, `[768, 1024]`: {768, 1024, false, ""},
	} {
		if got, bad := screenArg(json.RawMessage(in)); got != want || bad != "" {
			t.Errorf("screen %s: %+v %q, want %+v", in, got, bad, want)
		}
	}
	for _, in := range []string{`"sideways"`, `"watch"`, `"100x100"`, `"9000x900"`, `true`} {
		if got, bad := screenArg(json.RawMessage(in)); !strings.HasPrefix(bad, "Not checked: ") {
			t.Errorf("screen %s: %+v %q", in, got, bad)
		}
	}
	for in, want := range map[string]string{
		`[{"do":"click","on":"#a"},{"do":"press","key":"w","seconds":2}]`: "click `#a`; press w for 2 s",
		`"[{\"do\":\"click\",\"on\":\"#a\"}]"`:                            "click `#a`",
		`{"do":"click","on":"#a"}`:                                        "click `#a`",
		`["click #a","hold w for 2","press Space","type hello there into #n","type #n Ann","drag #x to #y","wait 1.5","wait for #late","read a.b + 1","move 10,20"]`: "click `#a`; press w for 2 s; press Space; type \"hello there\" in `#n`; type \"Ann\" in `#n`; drag `#x` to `#y`; wait 1.5 s; wait for `#late`; read `a.b + 1`; move the mouse to `10,20`",
		`"click #a; wait 1\nread x"`: "click `#a`; wait 1 s; read `x`",
		`[{"type":"click","selector":"#a"},{"action":"fill","selector":"#n","value":"Ann"},{"type":"hi","on":"#n"},{"action":"keydown","key":"ArrowUp","duration":"500ms"}]`:                                  "click `#a`; type \"Ann\" in `#n`; type \"hi\" in `#n`; press ArrowUp for 0.5 s",
		`[{"click":"Start"},{"press":"w","seconds":1},{"wait":2},{"read":"score"},{"key":"Enter"},{"click":true,"on":"#b"}]`:                                                                                  "click `Start`; press w for 1 s; wait 2 s; read `score`; press Enter; click `#b`",
		`[{"do":"click","x":10,"y":20},{"do":"click","on":[30,40]},{"do":"click","on":{"x":5,"y":6}},{"do":"click"},{"do":"wait","ms":250},{"do":"scroll","y":400},{"do":"scroll"},{"do":"hover","on":"#m"}]`: "click `10,20`; click `30,40`; click `5,6`; click the middle of the window; wait 0.25 s; scroll 400; scroll down; move the mouse to `#m`",
		`[{"do":"type","on":"#n","text":""},{"do":"type","on":"#n","text":5}]`:                                                                                                                                "type \"\" in `#n`; type \"5\" in `#n`",
		`[]`: "", `""`: "", ``: "", `null`: "",
	} {
		steps, bad := stepsArg(json.RawMessage(in))
		var got []string
		for _, s := range steps {
			got = append(got, s.words())
		}
		if bad != "" || strings.Join(got, "; ") != want {
			t.Errorf("steps %s:\n got %s %q\nwant %s", in, strings.Join(got, "; "), bad, want)
		}
	}
	for in, want := range map[string]string{
		`[{"do":"click"},{"do":"smash","on":"#a"}]`: `step 2 says "smash": a step can click, type, press, drag, move, scroll, wait or read`,
		`["juggle"]`:                              `step 1 says "juggle"`,
		`[{"on":"#a"}]`:                           `step 1 doesn't say what to do`,
		`[{"do":"press"}]`:                        `step 1 presses, but has no key`,
		`[{"do":"press","key":"banana"}]`:         `step 1 presses "banana", which isn't a key`,
		`[{"do":"type","on":"#n"}]`:               `step 1 types, but has no text`,
		`[{"do":"drag","on":"#n"}]`:               `step 1 drags, but doesn't say to where`,
		`[{"do":"read"}]`:                         `step 1 reads, but has no js`,
		`[{"do":"press","key":"w","seconds":60}]`: `step 1 takes 60 seconds, and one step can take 10`,
		`[{"do":"wait","seconds":"soon"}]`:        `step 1 has "soon" for seconds`,
		`[{"do":"wait","seconds":9},{"do":"wait","seconds":9},{"do":"wait","seconds":9},{"do":"wait","seconds":9}]`: `its steps take 36 seconds in all, and it gives them 30 at most`,
		`[` + strings.Repeat(`"click",`, 30) + `"click"]`:                                                           `there are 31 steps, and it does 30 at most`,
		`7`: `steps is a list like`, `[7]`: `step 1 isn't one`,
	} {
		if steps, bad := stepsArg(json.RawMessage(in)); !strings.HasPrefix(bad, "Not checked: ") || !strings.Contains(bad, want) || steps != nil {
			t.Errorf("steps %s: %q, want %q", in, bad, want)
		}
	}
	for in, want := range map[string]string{"w": "KeyW", "W": "ShiftLeft KeyW", "KeyW": "KeyW", "space": "Space", " ": "Space", "Arrow Up": "ArrowUp", "up": "ArrowUp", "Shift+w": "ShiftLeft KeyW", "w+d": "KeyW KeyD", "Ctrl+Shift+z": "ControlLeft ShiftLeft KeyZ",
		"1": "Digit1", "Digit1": "Digit1", "+": "ShiftLeft Equal", "/": "Slash", "?": "ShiftLeft Slash", "F5": "F5", "Esc": "Escape", "Ctrl++": "ControlLeft Equal"} {
		keys, bad := keysOf(in)
		var got []string
		for _, k := range keys {
			got = append(got, k.Code)
		}
		if bad != "" || strings.Join(got, " ") != want {
			t.Errorf("key %q: %v %q, want %s", in, got, bad, want)
		}
	}
	ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "Fake Flash", folder: t.TempDir(), set: toolSetSteps}
	os.WriteFile(filepath.Join(ts.folder, "a.html"), []byte("<p>a"), 0o644)
	if res, shown, bad := toolCall(t, ts, "check_page", `{"path":"a.html","steps":[{"do":"smash"}]}`); !bad || !strings.HasPrefix(res, "Not checked: step 1 says") || shown != "Couldn't read what it asked check_page to do" {
		t.Errorf("%q %q %v", res, shown, bad)
	}
	if res, _, bad := toolCall(t, ts, "check_page", `{"path":"a.html","screen":"watch"}`); !bad || !strings.Contains(res, `screen is "desktop", "phone", "tablet" or a size`) {
		t.Errorf("%q %v", res, bad)
	}
}
