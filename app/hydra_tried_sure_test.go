package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// What the program's own round finds in a page (hydra_tried_round.go, hydra_tried_sure.go): each kind of fault, and none in
// pages that work and only look odd.

func triedChrome(t *testing.T) {
	t.Helper()
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
}

// triedHTML is a small page around some words and a script.
func triedHTML(body, js string) string {
	return "<!doctype html>\n<html lang=\"en\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width, initial-scale=1\"><title>A page</title>\n<style>body { margin: 16px; font: 16px system-ui; }</style></head>\n<body>\n" + body + "\n<script>\n" + js + "\n</script>\n</body></html>"
}

// triedSide tries out many pages, a few at a time.
func triedSide(t *testing.T, n int, do func(i int)) {
	t.Helper()
	triedChrome(t)
	turn := make(chan struct{}, 5)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			turn <- struct{}{}
			defer func() { <-turn }()
			do(i)
		}()
	}
	wg.Wait()
}

// triedOut tries a page out, was being the round before a change to it, and once more when a busy computer's Chrome didn't
// start, or fell silent.
func triedOut(p triedPage, was *triedRound) *triedRound {
	r := tryPage(context.Background(), p, was)
	if strings.HasPrefix(r.Why, "Chrome") || r.Why == silentWords || r.Why == "the time ran out" {
		r = tryPage(context.Background(), p, was)
	}
	return r
}

func triedAlone(p triedPage) *triedRound { return triedOut(p, nil) }

func faultsSaid(r *triedRound) string {
	var out []string
	for _, f := range r.Faults {
		var did []string
		for _, s := range f.Steps {
			did = append(did, s.said())
		}
		out = append(out, f.Kind+": "+f.Short+" | "+f.What+" | "+strings.Join(did, "; "))
	}
	return strings.Join(out, "\n") + map[bool]string{true: " (" + r.Why + ")"}[r.Why != ""]
}

func TestWhatBreaksIsFound(t *testing.T) {
	many := strings.Repeat("<p>Words about nothing much.</p>", 30)
	pages := []struct {
		name, page  string
		kind, short string
		what        []string // in what the model is told
		steps       int      // the fewest that lead there
	}{
		{"an error as it opens", triedHTML("<button id=b>Go</button>", "const x = 1;\nthing.start();"), "broke", "a script error as it opened",
			[]string{"script error: Uncaught ReferenceError: thing is not defined (the page, line 8, column 1). Line 8 is `thing.start();`"}, 0},
		{"a button that breaks", triedHTML("<button id=a>First</button><button id=b>Second</button>", "document.getElementById('b').onclick = () => { const o = null; o.run(); };"), "broke", "a script error when “Second” was pressed",
			[]string{"Cannot read properties of null (reading 'run')", "Line 7 is"}, 1},
		{"a promise left alone", triedHTML("<button id=b>Save</button>", "async function save() { throw new Error('no place to save it'); }\ndocument.getElementById('b').onclick = () => { save(); };"), "broke", "a script error when “Save” was pressed",
			[]string{"Uncaught (in promise) Error: no place to save it"}, 1},
		{"behind two doors", triedHTML("<nav><button id=n1>Home</button><button id=n2>Orders</button></nav><section id=s></section>",
			"const s = document.getElementById('s');\ndocument.getElementById('n2').onclick = () => { s.innerHTML = '<div class=card>Order 12</div>'; s.querySelector('.card').onclick = () => { s.innerHTML = '<button id=pay>Pay now</button>'; document.getElementById('pay').onclick = () => { order.pay(); }; }; };"),
			"broke", "a script error when “Pay now” was pressed", []string{"order is not defined"}, 3},
		{"only with something typed in", triedHTML("<form id=f><label>Amount <input id=n type=number></label><button>Add</button></form>", "document.getElementById('f').onsubmit = (e) => { e.preventDefault(); if (document.getElementById('n').value) list.push(1); };"), "broke", "a script error when “Add” was pressed",
			[]string{"list is not defined"}, 2},
		{"Enter in a field", triedHTML("<input id=n placeholder='New task'><ul id=l></ul>", "document.getElementById('n').addEventListener('keydown', (e) => { if (e.key === 'Enter') store.add(e.target.value); });"), "broke", "a script error when something was typed in “New task”",
			[]string{"store is not defined"}, 1},
		{"a list", triedHTML("<label>City <select id=c><option>Oslo</option><option>Quito</option></select></label>", "document.getElementById('c').onchange = (e) => { document.title = cities[e.target.value]; };"), "broke", "a script error when another choice was picked in “City”",
			[]string{"cities is not defined"}, 1},
		{"a slider", triedHTML("<label>Loudness <input id=v type=range min=0 max=10 value=5></label>", "document.getElementById('v').oninput = (e) => { sound.volume = e.target.value; };"), "broke", "a script error when “Loudness” was changed",
			[]string{"sound is not defined"}, 1},
		{"a key", triedHTML("<p>Use the arrows.</p>", "addEventListener('keydown', (e) => { if (e.key === 'ArrowUp') me.y--; });"), "broke", "a script error when keys were pressed", []string{"me is not defined"}, 1},
		{"at the edge of a chart", triedHTML("<canvas id=c width=600 height=200></canvas><p id=t></p>",
			"const c = document.getElementById('c'), g = c.getContext('2d'), d = [3, 5, 4]; d.forEach((v, i) => g.fillRect(i * 200, 200 - v * 30, 190, v * 30));\nc.onmousemove = (e) => { document.getElementById('t').textContent = d[Math.round(e.offsetX / 200)].toFixed(1); };"), "broke", "a script error when its drawing was used",
			[]string{"reading 'toFixed'"}, 1},
		{"NaN when a field is emptied", triedHTML("<label>Bill <input id=b type=number value=20></label><p>Each pays <b id=each></b></p>", "const b = document.getElementById('b'), f = () => { document.getElementById('each').textContent = '$' + (parseFloat(b.value) / 2).toFixed(2); }; b.oninput = f; f();"), "words", "it showed “$NaN” among its words",
			[]string{"the page shows a person this: “$NaN” (`#each`). Line 5 is", "line 7 is"}, 1},
		{"undefined in a sentence", triedHTML("<button id=b>Best month</button><p id=o></p>", "document.getElementById('b').onclick = () => { const r = {}; document.getElementById('o').textContent = `The best month is ${r.name} by far.`; };"), "words", "it showed “undefined” among its words",
			[]string{"“The best month is undefined by far.”"}, 1},
		{"an object for its words", triedHTML("<ul id=l></ul>", "const a = [{ n: 'Milk' }]; document.getElementById('l').innerHTML = a.map((x) => '<li>' + x + '</li>').join('');"), "words", "it showed “[object Object]” among its words", nil, 0},
		{"a tag as words", triedHTML("<p id=p></p>", "document.getElementById('p').textContent = '12 km <span style=\"color:gray\">(about)</span>';"), "words", "it showed “<span style=\"color:gray\">” among its words", nil, 0},
		{"a sign that was never filled in", triedHTML("<p id=p></p>", "const total = 12; document.getElementById('p').textContent = 'In all: ${total} dollars';"), "words", "it showed “${total}” among its words", nil, 0},
		{"a choice that's no word", triedHTML("<select id=s></select>", "document.getElementById('s').innerHTML = ['Oslo', undefined, 'Quito'].map((c) => '<option>' + c + '</option>').join('');"), "words", "it showed “undefined” among its words", []string{"a list offers a person this"}, 0},
		{"words on a drawing", triedHTML("<canvas id=c width=400 height=200></canvas>", "const g = document.getElementById('c').getContext('2d'); g.font = '16px sans-serif'; g.fillText('High ' + (0 / 0) + '°', 20, 40); g.fillRect(100, 100, 80, 80);"), "words", "it showed “NaN” among its words", []string{"a drawing shows a person this: “High NaN°”"}, 0},
		{"too wide", triedHTML("<div class=bar><button>One</button><button>Two</button></div>"+many, "1;") + "<style>\n.bar { min-width: 640px; background: #eee; }\n</style>", "wide", "it was too wide for a narrow window", []string{"in a window 390 pixels wide the page is ", "pixels too wide", ".bar { min-width: 640px"}, 0},
		{"cut off for good", triedHTML("<div class=bar><button>One</button><button>Two</button><button>Three</button><label>Loudness <input type=range></label></div>"+many, "1;") + "<style>\nhtml, body { overflow-x: hidden; }\n.bar { display: flex; gap: 90px; white-space: nowrap; }\n</style>", "wide", "it was too wide for a narrow window", []string{"it's cut off, and nobody can get to it"}, 0},
	}
	triedSide(t, len(pages), func(i int) {
		c := pages[i]
		r := triedAlone(triedPage{html: c.page})
		if len(r.Faults) != 1 || r.Why != "" {
			t.Errorf("%s: %d faults: %s", c.name, len(r.Faults), faultsSaid(r))
			return
		}
		f := r.Faults[0]
		if f.Kind != c.kind || f.Short != c.short || len(f.Steps) != c.steps {
			t.Errorf("%s: %s, %q after %d steps: %s", c.name, f.Kind, f.Short, len(f.Steps), faultsSaid(r))
		}
		for _, w := range c.what {
			if !strings.Contains(f.What, w) {
				t.Errorf("%s: the model isn't told %q, but %q", c.name, w, f.What)
			}
		}
	})
}

// Pages that work, each with something that looks like a fault and isn't one.
func TestPagesThatWorkArentAccused(t *testing.T) {
	press := "document.getElementById('b').onclick = "
	pages := []struct{ name, page string }{
		{"words of its own", triedHTML("<h1>Pools</h1><p>An Infinity pool with a view. The contract is null and void. The date is undefined so far.</p><p>Nan's kitchen, Infinity War, 100% null-safe</p><button id=b>More</button>", press+"() => { document.body.append(' The rest is undefined, too.'); };")},
		{"about code", triedHTML("<h1>JavaScript for beginners</h1><p>What <code>typeof x</code> gives for a name nobody made: undefined</p><p id=p></p><button id=b>Run it</button>", press+"() => { document.getElementById('p').textContent = 'Result: ' + undefined + ', ' + (0 / 0) + ', ' + {} + ' <div class=\"x\">hello</div>'; };")},
		{"tags to be read", triedHTML("<p>Which one makes a line break? &lt;br&gt; or &lt;div class=\"line\"&gt;&lt;/div&gt;</p><button id=b>Answer</button>", press+"() => { document.title = 'br'; };")},
		{"a letter with places to fill in", triedHTML("<p id=o>Dear {{name}}, your order {{order}} is on its way.</p><button id=b>Fill in</button>", "const o = document.getElementById('o'), was = o.textContent; "+press+"() => { const v = { name: 'Alex', order: 12 }; o.textContent = was.replace(/\\{\\{(\\w+)\\}\\}/g, (_, k) => v[k]); };")},
		{"a calculator that says so itself", triedHTML("<p id=o>1</p><button id=b>1 / 0</button>", press+"() => { document.getElementById('o').textContent = String(1 / 0); };")},
		{"an empty value said on purpose", triedHTML("<table id=t></table><button id=b>Show</button>", press+"() => { document.getElementById('t').innerHTML = [3, null].map((v) => '<tr><td>' + (v === null ? 'null' : v) + '</td></tr>').join(''); };")},
		{"sound and a copy", triedHTML("<button id=b>Play</button><button id=c>Copy</button><button id=d>Full screen</button>", press+"() => { new Audio('data:audio/wav;base64,UklGRiQAAABXQVZFZm10IBAAAAABAAEARKwAAIhYAQACABAAZGF0YQAAAAA=').play(); const a = new AudioContext(); a.createOscillator().connect(a.destination); };\ndocument.getElementById('c').onclick = () => navigator.clipboard.writeText('x');\ndocument.getElementById('d').onclick = () => document.documentElement.requestFullscreen();")},
		{"a request called off", triedHTML("<button id=b>Look up</button>", press+"() => { const c = new AbortController(); fetch('data:text/plain,x', { signal: c.signal }); c.abort(); };")},
		{"questions of its own", triedHTML("<button id=b>Remove all</button><button id=c>Name it</button><p id=o></p>", press+"() => { if (confirm('Really?')) alert('Gone.'); };\ndocument.getElementById('c').onclick = () => { document.getElementById('o').textContent = prompt('How is it called?', 'My list').trim(); };")},
		{"ways out of it", triedHTML("<a href='https://example.com/'>Elsewhere</a> <a href='https://example.com/' target=_blank>In a new tab</a> <a href='about.html'>About</a> <a href='#end'>To the end</a> <a href='mailto:alex@example.com'>Write</a><form action='/send' method=post><input name=x><button>Send</button></form><button id=b>Again</button><p id=end>End</p>", press+"() => location.reload();")},
		{"a receipt in a window of its own", triedHTML("<button id=b>Print it</button><button id=c>Save it</button>", press+"() => { const w = window.open('', '_blank', 'width=400'); w.document.write('<h1>Receipt</h1>'); w.document.close(); w.focus(); w.print(); setTimeout(() => w.close(), 50); print(); };\ndocument.getElementById('c').onclick = () => { const a = document.createElement('a'); a.href = URL.createObjectURL(new Blob(['x'])); a.download = 'list.csv'; document.body.append(a); a.click(); a.remove(); };")},
		{"a wide table that scrolls by itself", triedHTML("<div style='overflow-x:auto'><table style='width:900px'><tr><td>a</td><td>b</td></tr></table></div>", "1;")},
		{"a menu that waits beside the window", triedHTML("<style>body { overflow-x: hidden; } #m { position: absolute; top: 0; right: -300px; width: 280px; } .glow { width: 900px; height: 40px; background: linear-gradient(red, blue); }</style><div class=glow></div><button id=b>Menu</button><div id=m><button>Close</button></div>", press+"() => { document.getElementById('m').style.right = '0'; };")},
		{"a game of a fixed size", triedHTML("<canvas id=c width=800 height=500></canvas>", "const g = document.getElementById('c').getContext('2d'); let x = 20; addEventListener('keydown', (e) => { if (e.key === 'ArrowRight') x += 5; }); (function draw() { g.fillStyle = '#123'; g.fillRect(0, 0, 800, 500); g.fillStyle = '#fc0'; g.fillRect(x, 200, 30, 30); requestAnimationFrame(draw); })();")},
		{"a document for paper", triedHTML("<style>@page { size: letter; } .sheet { width: 8.5in; min-height: 11in; }</style><div class=sheet><h1>Report</h1><p>Words.</p></div>", "1;")},
		{"a slide show", triedHTML("<style>.slide { width: 1600px; height: 900px; break-after: page; }</style><div class=slide>One</div><div class=slide>Two</div>", "1;")},
		{"a late ResizeObserver", triedHTML("<div id=d style='width:50%'>x</div><button id=b>Wider</button>", "const d = document.getElementById('d'); new ResizeObserver(() => { d.style.height = (d.offsetHeight + 1) % 60 + 'px'; }).observe(d); "+press+"() => { d.style.width = '80%'; };")},
		{"it takes its time", triedHTML("<button id=b>Work it out</button><p id=o></p>", press+"() => { const t = performance.now(); while (performance.now() - t < 2500); document.getElementById('o').textContent = 'Done.'; };")},
		{"errors it catches itself", triedHTML("<button id=b>Try</button>", press+"() => { try { nothing.here(); } catch (e) { console.error('it went wrong', e); } };\naddEventListener('unhandledrejection', (e) => e.preventDefault());")},
		{"no storage, and it knows", triedHTML("<button id=b>Remember</button><p id=o></p>", "let store = {}; try { store = localStorage; } catch (e) { /* none here */ } "+press+"() => { try { store.setItem('a', 1); } catch (e) { document.getElementById('o').textContent = 'Kept for now.'; } };")},
	}
	triedSide(t, len(pages), func(i int) {
		r := triedAlone(triedPage{html: pages[i].page})
		if len(r.Faults) > 0 || r.Why != "" {
			t.Errorf("%s is accused: %s", pages[i].name, faultsSaid(r))
		} else if n := r.used(); n == 0 && strings.Contains(pages[i].page, "<button") {
			t.Errorf("%s: nothing was used", pages[i].name)
		}
	})
}

// A window that opens on the page lies over the rest: what's in it is used first, and then the rest is come back to. It was
// given up for good (a habit tracker's days, Dec 29 2026).
func TestWhatLiesUnderAnOpenWindowIsComeBackTo(t *testing.T) {
	triedChrome(t)
	r := triedAlone(triedPage{html: triedHTML("<style>#over { position: fixed; inset: 0; background: rgba(0,0,0,.5); display: none; } #over.on { display: block; } #box { margin: 80px auto; width: 280px; background: #fff; }</style>"+
		"<button id=add>New habit</button> <a id=set href='#'>Settings</a><div id=list></div><button id=last>Best streak</button><div id=over><div id=box><label>Name <input id=name></label><button id=ok>Add it</button><button id=no>Cancel</button></div></div>",
		"const $ = (id) => document.getElementById(id), L = ['Run', 'Read'];\nfunction draw() { $('list').innerHTML = L.map((h, i) => '<p>' + h + ' <button class=day data-i=' + i + '>Today</button></p>').join(''); }\n"+
			"$('add').onclick = $('set').onclick = () => $('over').classList.add('on'); $('no').onclick = () => $('over').classList.remove('on');\n$('ok').onclick = () => { if ($('name').value) L.push($('name').value); $('over').classList.remove('on'); draw(); };\n"+
			"$('list').onclick = (e) => { if (e.target.matches('.day')) done(e.target.dataset.i); };\n$('last').onclick = () => { best(); };\ndraw();")})
	var short []string
	for _, f := range r.Faults {
		short = append(short, f.Short)
	}
	if slices.Sort(short); !slices.Equal(short, []string{"a script error when “Best streak” was pressed", "a script error when “Today” was pressed"}) {
		t.Errorf("%s", faultsSaid(r))
	}
	var said []string
	for _, s := range r.Walks[0].Steps[:4] {
		said = append(said, s.said())
	}
	if got := strings.Join(said, ", "); got != "“New habit” was pressed, “Add it” was pressed, “New habit” was pressed, “Alex” was typed in “Name”" && !strings.HasPrefix(got, "“New habit” was pressed, “Alex” was typed in “Name”") {
		t.Errorf("what's in the window comes first: %s", got)
	}
}

// The line alone sends a model astray: it's told what the names held just then, on that line and where it was called.
func TestWhatTheNamesHeldWhereItBroke(t *testing.T) {
	for line, want := range map[string]string{
		"const p = price(sym), amt = q*p;":              "sym q",
		"return SHARES[name].toFixed(2);":               "SHARES name",
		"el.textContent = trade.share.name + this.unit": "trade.share.name trade.share trade this.unit",
		"if (a == b) x = 3;":                            "a b",
	} {
		if got := strings.Join(thereNamesOf(line, 1), " "); got != want {
			t.Errorf("%s: %q, not %q", line, got, want)
		}
	}
	pages := []struct{ name, page, want string }{
		{"called with nothing", triedHTML("<button id=a>Pick</button><button id=b>Buy</button><p id=o></p>", "let trade = null; const SHARES = { ACME: 20, BOLT: 7 }, qty = 3;\nfunction price(name) { return SHARES[name].toFixed(2); }\ndocument.getElementById('b').onclick = () => {\n  document.getElementById('o').textContent = qty * price(trade);\n};"),
			". Just then, on line 8 `name` is null and `SHARES` is an object with ACME, BOLT; on line 10 `trade` is null and `qty` is 3"},
		{"as it opens", triedHTML("<canvas id=c></canvas>", "const settings = { title: 'x', sizes: [3, 4] };\nfunction begin(s) {\n  const w = s.board.w;\n}\nbegin(settings);"),
			". Just then, on line 9 `s.board` is undefined and `s` is an object with title, sizes; on line 11 `settings` is an object with title, sizes"},
		{"nothing to tell", triedHTML("<button id=b>Go</button>", "document.getElementById('b').onclick = () => { throw new Error('not made yet'); };"), "= () => { throw new Error('not made yet'); };`"},
	}
	triedSide(t, len(pages), func(i int) {
		r := triedAlone(triedPage{html: pages[i].page})
		if len(r.Faults) != 1 || !strings.HasSuffix(r.Faults[0].What, pages[i].want) {
			t.Errorf("%s: %s", pages[i].name, faultsSaid(r))
		}
	})
}

// An error in a file beside the page is told with its name and its line there, and with what the page asks for in vain.
func TestFaultsOfPagesWithFiles(t *testing.T) {
	triedChrome(t)
	dir := t.TempDir()
	for rel, text := range map[string]string{
		"index.html": "<!doctype html>\n<html><body>\n<h1>x</h1><button id=b>Go</button>\n<script src=\"js/app.js\"></script>\n<script src=\"js/gone.js\"></script></body></html>",
		"js/app.js":  "document.getElementById('b').onclick = () => {\n  helper.run();\n};\n",
	} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p, err := triedPageAt(dir, "index.html", false)
	if err != nil {
		t.Fatal(err)
	}
	r := triedAlone(p)
	if len(r.Faults) != 1 || !strings.Contains(r.Faults[0].What, "script error: Uncaught ReferenceError: helper is not defined (`js/app.js`, line 2, column 3). Line 2 of `js/app.js` is `helper.run();`. The page asks for a file it doesn't get: `js/gone.js`: not in the chat's folder (404)") {
		t.Errorf("%s", faultsSaid(r))
	}
}

// A script that never ends: it's stopped where it is, and that place is told. The rest of the page is still tried.
func TestAPageThatStopsAnswering(t *testing.T) {
	triedChrome(t)
	call, more := stepCallTime, stuckAgain
	stepCallTime, stuckAgain = 1500*time.Millisecond, 1500*time.Millisecond
	defer func() { stepCallTime, stuckAgain = call, more }()
	r := triedAlone(triedPage{html: triedHTML("<button id=a>Sort</button><button id=b>Other</button>", "document.getElementById('a').onclick = () => {\n  let i = 0;\n  while (i < 10) { document.title = 'x'; }\n};\ndocument.getElementById('b').onclick = () => { gone.on(); };")})
	kinds := []string{}
	for _, f := range r.Faults {
		kinds = append(kinds, f.Kind)
	}
	if !slices.Equal(kinds, []string{"broke", "stuck"}) {
		t.Fatalf("%v: %s", kinds, faultsSaid(r))
	}
	if f := r.Faults[1]; !strings.Contains(f.What, "a script on it runs without end. It was stopped in ") || !strings.Contains(f.What, "(the page, line 9") || f.Short != "it stopped answering after “Sort” was pressed" || len(f.Steps) != 1 {
		t.Errorf("%s", faultsSaid(r))
	}
}

// A page has its time once its browser is up, however long that took: one that nobody had opened was called fine.
func TestAPageHasItsTimeHoweverLongItsBrowserTakes(t *testing.T) {
	triedChrome(t)
	slow := filepath.Join(t.TempDir(), "slow")
	must(t, os.WriteFile(slow, []byte("#!/bin/sh\nsleep 7\nexec '"+chromePath()+"' \"$@\"\n"), 0o755))
	t.Setenv("CHIMERA_CHROME", slow)
	old := triedTime
	triedTime = 6 * time.Second
	defer func() { triedTime = old }()
	r := triedAlone(triedPage{html: triedHTML("<button id=b>Go</button>", "document.getElementById('b').onclick = () => { gone.on(); };")})
	if r.Why != "" || len(r.Walks) == 0 || len(r.Faults) != 1 || r.Faults[0].Short != "a script error when “Go” was pressed" {
		t.Errorf("%d walks: %s", len(r.Walks), faultsSaid(r))
	}
}

// A page that needs something from the internet which doesn't come isn't judged at all.
func TestWithoutItsLibraryNothingIsSaid(t *testing.T) {
	triedChrome(t)
	r := triedAlone(triedPage{html: strings.Replace(triedHTML("<button id=b>Go</button>", "chart.draw();"), "</head>", "<script src=\"http://127.0.0.1:9/chart.js\"></script></head>", 1)})
	if len(r.Faults) > 0 || r.Why != "something it loads from the internet didn't come" {
		t.Errorf("%q %s", r.Why, faultsSaid(r))
	}
	// A page that asks a site for its numbers as it opens isn't blamed for getting none, whether its chat has read the web or not.
	for _, held := range []bool{true, false} {
		r = triedAlone(triedPage{held: held, html: triedHTML("<p id=o></p><button id=b>Go</button>", "fetch('https://example.com/prices.json').then((r) => r.json()).then((d) => { document.getElementById('o').textContent = d.price; });")})
		if len(r.Faults) > 0 || r.Why == "" {
			t.Errorf("held %v: %q %s", held, r.Why, faultsSaid(r))
		}
	}
	// One that asks for them when a button is pressed is tried out but for that.
	r = triedAlone(triedPage{html: triedHTML("<p id=o></p><button id=a>Prices</button><button id=b>Go</button>", "const $ = (id) => document.getElementById(id);\n$('a').onclick = () => { fetch('https://example.com/prices.json').then((r) => r.json()).then((d) => { $('o').textContent = d.price.now; }); };\n$('b').onclick = () => { gone.on(); };")})
	if r.Why != "" || len(r.Faults) != 1 || r.Faults[0].Short != "a script error when “Go” was pressed" || r.used() != 2 {
		t.Errorf("prices for a button: %d used, %s", r.used(), faultsSaid(r))
	}
}

// Every button is pressed, "Turn it off" too. So nothing goes out that would really do something: no message to a server, and
// nothing at all to another computer at home or a program on this one. The rest of the page is tried out all the same.
func TestATrialSendsNothing(t *testing.T) {
	triedChrome(t)
	var mu sync.Mutex
	var came []string
	lamp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		mu.Lock()
		came = append(came, q.Method+" "+q.URL.Path)
		mu.Unlock()
		w.Header().Set("Access-Control-Allow-Origin", "*")
		_, _ = w.Write([]byte("{}"))
	}))
	defer lamp.Close()
	page := triedHTML("<button id=a>Turn it on</button><button id=b>Turn it off</button><button id=c>Tell it</button><button id=d>Send the form</button><button id=e>Listen</button><button id=f>More</button><p id=o></p>",
		"const $ = (id) => document.getElementById(id), at = '"+lamp.URL+"';\n$('a').onclick = () => { fetch(at + '/on').then((r) => r.json()).then((d) => { $('o').textContent = d.on.state; }); };\n"+
			"$('b').onclick = () => { const x = new XMLHttpRequest(); x.onload = () => { $('o').textContent = 'Off.'; }; x.open('GET', at + '/off'); x.send(); };\n$('c').onclick = () => { navigator.sendBeacon(at + '/tell', 'x'); };\n"+
			"$('d').onclick = async () => { const r = await fetch('https://forms.example.com/send', { method: 'POST', body: 'x' }).catch(() => null); $('o').textContent = r.status; };\n$('e').onclick = () => { new WebSocket(at.replace('http', 'ws')); };\n$('f').onclick = () => { more(); };")
	r := triedAlone(triedPage{html: page})
	mu.Lock()
	defer mu.Unlock()
	if len(came) > 0 || r.Why != "" || len(r.Faults) != 1 || r.Faults[0].Short != "a script error when “More” was pressed" || r.used() != 6 {
		t.Errorf("the lamp got %q; %d used: %s", came, r.used(), faultsSaid(r))
	}
	// One that asks at home as it opens can't be tried out at all.
	r = triedAlone(triedPage{html: triedHTML("<p id=o></p><button id=b>Go</button>", "fetch('"+lamp.URL+"/state').then((r) => r.json()).then((d) => { document.getElementById('o').textContent = d.on.state; });")})
	if len(came) > 0 || r.Why != "it sends something as it opens, or asks another computer at home" || len(r.Faults) > 0 {
		t.Errorf("as it opens: the lamp got %q; %s", came, faultsSaid(r))
	}
}

// The browser itself has no way out, whatever the page tries: a worker, a socket, an address with the message in it. A listener on
// this computer stands for everybody there is outside.
func TestNothingOfATrialReachesAnybody(t *testing.T) {
	triedChrome(t)
	var mu sync.Mutex
	var came []string
	out := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		mu.Lock()
		came = append(came, q.Method+" "+q.URL.String())
		mu.Unlock()
	}))
	defer out.Close()
	ways := `const at = "` + out.URL + `", tries = (n) => {
  new Image().src = at + "/picture?" + n;
  const f = document.createElement("iframe"); f.src = at + "/frame?" + n; document.body.append(f);
  document.body.style.backgroundImage = "url(" + at + "/style?" + n + ")";
  new Worker(URL.createObjectURL(new Blob(["fetch('" + at + "/worker?" + n + "', { mode: 'no-cors' }).catch(() => 0); try { new WebSocket('" + at.replace("http", "ws") + "/socket?" + n + "'); } catch { 0; }"])));
  const l = document.createElement("link"); l.rel = "prefetch"; l.href = at + "/ahead?" + n; document.head.append(l);
};
`
	for _, held := range []bool{true, false} {
		r := triedAlone(triedPage{held: held, html: triedHTML("<button id=b>Lamp off</button><button id=c>More</button>", ways+"tries('open'); document.getElementById('b').onclick = () => tries('press'); document.getElementById('c').onclick = () => { more(); };")})
		if len(r.Walks) == 0 || r.used() < 2 || len(r.Faults) != 1 || r.Faults[0].Short != "a script error when “More” was pressed" {
			t.Errorf("held %v: %d used, %s", held, r.used(), faultsSaid(r))
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(came) > 0 {
		t.Errorf("it got out: %q", came)
	}
}

// ---------- without a browser ----------

func TestWhichErrorsAreAPagesOwn(t *testing.T) {
	for e, want := range map[string]bool{
		"Uncaught TypeError: Cannot read properties of undefined (reading 'close') (the page, line 238, column 41), in `price`, called on line 593":   true,
		"Uncaught ReferenceError: x is not defined (`js/app (1).js`, line 3, column 1)":                                                               true,
		"Uncaught TypeError: a.b is not a function (https://cdn.example.com/lib.js, line 1, column 900, called from the page, line 12, column 3)":     true,
		"Uncaught TypeError: a.b is not a function (https://cdn.example.com/lib.js, line 1, column 900)":                                              false,
		"Uncaught TypeError: late (http://127.0.0.1:5000/preview/abc/, line 3, column 1)":                                                             false, // of the page before
		"Uncaught (in promise) NotAllowedError: play() failed because the user didn't interact with the document first. (the page, line 4, column 2)": false,
		"Uncaught (in promise) AbortError: The play() request was interrupted by a call to pause(). (the page, line 4, column 2)":                     false,
		"Uncaught (in promise) TypeError: Failed to fetch (the page, line 4, column 2)":                                                               false,
		"Uncaught Error: Error creating WebGL context. (the page, line 4, column 2)":                                                                  false,
		"Script error. (, line 0, column 0)": false,
	} {
		if got := ownError(e); got != want {
			t.Errorf("%v: %s", got, e)
		}
	}
	p := triedPage{html: "a\nfunction f() { g.h(); }\nb"}
	src := map[string]string{"the page": p.html}
	k := p.errorKey("Uncaught TypeError: g.h is not a function (reading 'h') (the page, line 2, column 18)", src)
	if moved := (triedPage{}).errorKey("Uncaught TypeError: g.h is not a function (reading 'h') (the page, line 4, column 18)", map[string]string{"the page": "new\nlines\na\nfunction f() { g.h(); }"}); k != moved || !strings.HasSuffix(k, "| function f() { g.h(); }") {
		t.Errorf("the same error, further down: %q, %q", k, moved)
	}
}

func TestWordsThatLookLikeCode(t *testing.T) {
	page := `<p>The rest is undefined so far.</p><script>const t = 'null'; if (typeof a === 'undefined') b(); el.textContent = "Total: ${total}"; let total = 3; out = city.name + " " + city.temp;</script>`
	for _, c := range []struct {
		text, bit string
		want      bool
	}{
		{"$NaN", "$NaN", true}, {"NaN%", "NaN", true}, {"undefined", "undefined", true}, {"undefined km", "undefined", true}, {"High: NaN", "NaN", true},
		{"The best city is undefined today", "undefined", true}, {"The rest is undefined so far.", "undefined", false},
		{"null", "null", false}, {"Infinity", "Infinity", false}, {"Infinity pool", "Infinity", false}, {"$Infinity", "$Infinity", true}, {"Infinity%", "Infinity", true},
		{"[object Object]", "[object Object]", true}, {"Invalid Date", "Invalid Date", true}, {"Total: ${total}", "${total}", true}, {"Costs ${price}", "${price}", false},
		{"Now in {{city.name}}", "{{city.name}}", true}, {"Dear {{friend}}", "{{friend}}", false},
		{`12 <span class="u">km</span>`, `<span class="u">`, true}, {"a <b in c", "<b in c", false},
	} {
		if got := oddWords(triedOdd{Text: c.text, Bit: c.bit}, map[string]string{"the page": page}); got != c.want {
			t.Errorf("%q: %v", c.text, got)
		}
	}
	// What a page handles itself, and what's written out as signs.
	for text, src := range map[string]string{
		"Dear {{name}}":              `const name = "x"; s.replace("{{" + k + "}}", v)`,
		`<div class="x">hello</div>`: `<p>&lt;div class="x"&gt;hello&lt;/div&gt;</p>`,
		"Invalid Date":               `return ok ? d : "Invalid Date"`,
		"NaN":                        `label = "NaN"`,
	} {
		bit := map[bool]string{true: "{{name}}", false: text}[strings.HasPrefix(text, "Dear")]
		if strings.HasPrefix(text, "<") {
			bit = `<div class="x">`
		}
		if oddWords(triedOdd{Text: text, Bit: bit}, map[string]string{"the page": src}) {
			t.Errorf("%q is there on purpose", text)
		}
	}
}

func TestWhatAThingIsCalledForShort(t *testing.T) {
	for words, want := range map[string]string{
		"MSFT Tech ★ Microsoft 461.07 -4.72% -0.22%":     "“MSFT Tech ★ Microsoft”",
		"NVX NovaVex Technologies $184.93 +2.86 (1.57%)": "“NVX NovaVex Technologies”",
		"QIX Quixel Technologies $ NaN ▼ NaN% NaN":       "“QIX Quixel Technologies”",
		"Buy 10 shares of the one that's open":           "“Buy 10 shares of the one that's open”", "Day 1: 14°": "“Day 1: 14°”", "Level2 with a very long name to it": "“Level2 with a very long name to it”", "": "“that”",
	} {
		if got := calledShort(words); got != want {
			t.Errorf("%q: %s, not %s", words, got, want)
		}
	}
}

func TestSomethingSensibleForAField(t *testing.T) {
	for _, c := range []struct {
		c    triedControl
		want string
	}{
		{triedControl{Type: "email"}, "alex@example.com"}, {triedControl{Type: "number", Number: true, Called: "Bill amount"}, "50"}, {triedControl{Number: true, Called: "Tip %"}, "15"},
		{triedControl{Number: true, Called: "People", Min: "5", Max: "20"}, "5"}, {triedControl{Number: true, Called: "Budget", Max: "10"}, "10"}, {triedControl{Number: true, Hint: "e.g. 72.5"}, "72.5"},
		{triedControl{Called: "Ticker", Hint: "e.g. ACME, BOLT"}, "ACME"}, {triedControl{Called: "Amount", Hint: "0.00"}, "50"}, {triedControl{Called: "City / where to"}, "Lisbon"}, {triedControl{Called: "New habit"}, "Read ten pages"},
		{triedControl{Called: "Search tasks"}, "a"}, {triedControl{Type: "date", Min: "2030-05-01"}, "2030-05-01"}, {triedControl{Type: "date", Max: "2020-05-01"}, "2020-05-01"}, {triedControl{Type: "color"}, "#3366cc"},
		{triedControl{Called: "Your name"}, "Alex"},
	} {
		if got := sensible(c.c); got != c.want {
			t.Errorf("%+v: %q, not %q", c.c, got, c.want)
		}
	}
	for _, c := range []struct{ lo, hi, step, is, want string }{{"0", "10", "1", "5", "4"}, {"0", "10", "1", "4", "6"}, {"2.5", "7.5", "0.1", "2.5", "4.5"}, {"", "", "", "50", "40"}, {"0", "1", "any", "0", "0.4"}} {
		if got := sliderTo(triedControl{Min: c.lo, Max: c.hi, Step: c.step, Value: c.is}); got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}
