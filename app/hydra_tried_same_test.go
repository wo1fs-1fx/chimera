package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// A page held against itself before a change and after it (hydra_tried_same.go).

// triedPlanner is a page with a bit of everything: tabs, lists that are filled by script, a list that scrolls, a drawing, a
// clock that ticks, and "Best day", which breaks.
const triedPlanner = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Weather planner</title>
<style>
body { margin: 0; padding: 12px; font: 15px system-ui; }
section { display: none; } section.on { display: block; }
#log { height: 120px; overflow-y: auto; border: 1px solid #999; }
.row { padding: 6px; cursor: pointer; }
.bar { display: flex; flex-wrap: wrap; gap: 6px; }
</style></head><body>
<h1>Weather planner</h1> <span id="clock"></span>
<nav class="bar"><button id="t1">Days</button><button id="t2">Two cities</button><button id="t3">Finder</button> <button id="dark">Dark</button></nav>
<section id="days" class="on"><canvas id="chart" width="320" height="120"></canvas><div id="log"></div></section>
<section id="cities"><p>First city</p><div id="first" class="bar"></div><p>Second city</p><div id="second" class="bar"></div><p id="both"></p></section>
<section id="finder"><label>Month <select id="month"></select></label> <button id="best">Best day</button> <button id="worst">Worst day</button><p id="found"></p></section>
<script>
const $ = (id) => document.getElementById(id), CITIES = ["Lisbon", "Oslo", "Quito", "Perth", "Cairo"], days = Array.from({ length: 30 }, (_, i) => ({ day: i + 1, high: 14 + ((i * 7) % 11) }));
let a = 0, b = 1, picked = null;
function open(id) { for (const s of document.querySelectorAll("section")) s.classList.toggle("on", s.id === id); }
$("t1").onclick = () => open("days"); $("t2").onclick = () => { open("cities"); cities(); }; $("t3").onclick = () => open("finder");
function chips(host, at, pick) { host.innerHTML = ""; CITIES.forEach((c, i) => { const x = document.createElement("button"); x.className = "chip" + (i === at ? " on" : ""); x.textContent = c; x.onclick = () => pick(i); host.append(x); }); }
function cities() {
  chips($("first"), a, (i) => { a = i; cities(); });
  chips($("second"), b, (i) => { b = i; cities(); });
  $("both").textContent = CITIES[a] + " and " + CITIES[b] + ", side by side.";
}
function list() {
  $("log").innerHTML = days.map((d) => "<div class='row' data-day='" + d.day + "'>Day " + d.day + ": " + d.high + "°</div>").join("");
  for (const r of document.querySelectorAll(".row")) r.onclick = () => { picked = +r.dataset.day; list(); };
}
function draw() { const g = $("chart").getContext("2d"); g.fillStyle = "#eef"; g.fillRect(0, 0, 320, 120); g.fillStyle = "#36c"; days.forEach((d, i) => g.fillRect(i * 10 + 4, 120 - d.high * 4, 7, d.high * 4)); }
$("month").innerHTML = ["May", "June", "July"].map((m) => "<option>" + m + "</option>").join("");
const top1 = () => days.slice().sort((x, y) => y.high - x.high)[0];
$("best").onclick = () => { $("found").textContent = "Best: day " + result.day; };
$("worst").onclick = () => { $("found").textContent = "Worst: day " + days.slice().sort((x, y) => x.high - y.high)[0].day; };
list(); draw(); cities();
$("dark").onclick = () => document.body.classList.toggle("dark");
setInterval(() => { $("clock").textContent = new Date().toLocaleTimeString(); }, 400);
</script></body></html>`

const triedGoodPlan = "result.day|||top1().day"

// changedPage is a page with parts of it changed: "from|||to".
func changedPage(t *testing.T, page string, how ...string) string {
	t.Helper()
	for _, h := range how {
		from, to, ok := strings.Cut(h, "|||")
		if !ok || strings.Count(page, from) != 1 {
			t.Fatalf("%q is on the page %d times", from, strings.Count(page, from))
		}
		page = strings.Replace(page, from, to, 1)
	}
	return page
}

func TestAChangeIsHeldAgainstTheWholePage(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name string
		how  []string
		kept bool
		lost []string // what's gone, by its kind and place
		came int
	}{
		{"the mend alone", []string{triedGoodPlan}, true, nil, 0},
		{"with a word changed besides", []string{triedGoodPlan, "side by side.|||next to each other."}, true, nil, 0},
		{"its list comes a moment later", []string{triedGoodPlan, "list(); draw(); cities();|||setTimeout(list, 800); draw(); cities();"}, true, nil, 0},
		{"the second city's choices are gone", []string{triedGoodPlan, "  chips($(\"second\"), b, (i) => { b = i; cities(); });\n|||"}, false, []string{"part #second", "uses uses"}, 0},
		{"its list jumps to its end whenever it's drawn", []string{triedGoodPlan, "picked = +r.dataset.day; list(); };\n|||picked = +r.dataset.day; list(); };\n  $(\"log\").scrollTop = 1e6;\n"}, false, []string{"stands #log"}, 0},
		{"or only once a day was picked", []string{triedGoodPlan, "picked = +r.dataset.day; list(); };|||picked = +r.dataset.day; list(); $(\"log\").scrollTop = 1e6; };"}, false, []string{"stands #log"}, 0},
		{"a choice is missing", []string{triedGoodPlan, "[\"May\", \"June\", \"July\"]|||[\"May\", \"June\"]"}, false, []string{"list #month"}, 0},
		{"the drawing is empty", []string{triedGoodPlan, "list(); draw(); cities();|||list(); cities();"}, false, []string{"drawing #chart"}, 0},
		{"most of the list is gone", []string{triedGoodPlan, "$(\"log\").innerHTML = days.map(|||$(\"log\").innerHTML = days.slice(0, 5).map("}, false, []string{"part #log"}, 0},
		{"a button does nothing any more", []string{triedGoodPlan, "$(\"worst\").onclick = () => { $(\"found\").textContent = |||const never = () => { $(\"found\").textContent = "}, false, []string{"part #found"}, 0},
		{"or only its colors don't change", []string{triedGoodPlan, "$(\"dark\").onclick|||$(\"dark\").onhover"}, false, []string{"dead #dark"}, 0},
		{"what broke can't be pressed any more", []string{"<button id=\"best\">|||<button id=\"best\" disabled>"}, false, []string{"cant #best"}, 0},
		{"or isn't there", []string{"<button id=\"best\">Best day</button>|||", "$(\"best\").onclick = () => { $(\"found\").textContent = \"Best: day \" + result.day; };\n|||"}, false, []string{"cant #best"}, 0},
		{"hidden in a narrow window", []string{triedGoodPlan, ".row { padding: 6px; cursor: pointer; }|||.row { padding: 6px; cursor: pointer; } @media (max-width: 500px) { #chart { display: none; } }"}, false, []string{"part #chart"}, 0},
		{"something else breaks now", []string{triedGoodPlan, "$(\"worst\").onclick = () => {|||$(\"worst\").onclick = () => { worst.is();"}, false, nil, 1},
		{"it breaks as before", []string{"side by side.|||next to each other."}, false, nil, 0},
	}
	was := triedOut(triedPage{html: triedPlanner}, nil)
	if was.Why != "" || len(was.Faults) != 1 || was.Faults[0].Short != "a script error when “Best day” was pressed" {
		t.Fatalf("the page as it was: %s", faultsSaid(was))
	}
	triedSide(t, len(cases), func(i int) {
		c := cases[i]
		is := triedOut(triedPage{html: changedPage(t, triedPlanner, c.how...)}, was)
		v := compareTried(was, is, lookAgain(ctx, was, is, nil))
		var lost, said []string
		for _, l := range v.Lost {
			lost, said = append(lost, l.key()), append(said, l.Said)
		}
		for _, want := range c.lost {
			if !slices.Contains(lost, want) {
				t.Errorf("%s: %s isn't missed, but %v", c.name, want, lost)
			}
		}
		if v.kept() != c.kept || len(v.Came) != c.came || len(c.lost) == 0 && len(lost) > 0 {
			t.Errorf("%s: kept %v, %d gone, %d still, %d came, lost %v", c.name, v.kept(), len(v.Gone), len(v.Still), len(v.Came), said)
		}
	})
}

// A page that broke as it opened never got to its first view: both its tabs show, and "Chart" has something left to do. Once
// it's mended neither is so, and nothing is lost by that. What it holds is missed all the same.
func TestAMendOfAPageThatBrokeAsItOpened(t *testing.T) {
	triedChrome(t)
	page := triedHTML(`<nav><button id="t1">Chart</button> <button id="t2">Orders</button></nav>
<section id="chart"><h2>Chart</h2><select id="share"><option>ACME</option><option>BOLT</option></select><p>What it was worth in the last thirty days, a line for each of them, and the average below.</p></section>
<section id="orders"><h2>Orders</h2><p>All you have bought and sold, the newest first. Nothing is kept once you close the page.</p><button id="reset">Reset</button></section>`,
		`const $ = (id) => document.getElementById(id);
function show(id) { $("chart").hidden = id !== "chart"; $("orders").hidden = id !== "orders"; }
$("t1").onclick = () => show("chart"); $("t2").onclick = () => show("orders");
const save = () => localStorage.setItem("orders", "[]");
$("reset").onclick = () => { save(); show("chart"); };
const had = localStorage.getItem("orders");
show("chart");`)
	mend := []string{`const save = () => localStorage.setItem("orders", "[]");|||const save = () => { try { localStorage.setItem("orders", "[]"); } catch { /* none here */ } };`,
		`const had = localStorage.getItem("orders");|||let had = null; try { had = localStorage.getItem("orders"); } catch { /* none here */ }`}
	was := triedAlone(triedPage{html: page})
	if len(was.Faults) != 2 || was.Faults[0].Short != "a script error as it opened" {
		t.Fatalf("the page as it was: %s", faultsSaid(was))
	}
	for _, c := range []struct {
		name string
		how  []string
		lost string
	}{{"mended", mend, ""}, {"with a list that's empty now", append(slices.Clone(mend), `<option>ACME</option><option>BOLT</option>|||`), "list #share"}} {
		is := triedOut(triedPage{html: changedPage(t, page, c.how...)}, was)
		v := compareTried(was, is, lookAgain(context.Background(), was, is, nil))
		var lost []string
		for _, l := range v.Lost {
			lost = append(lost, l.key())
		}
		if v.kept() != (c.lost == "") || c.lost != "" && !slices.Contains(lost, c.lost) || c.lost == "" && len(lost)+len(v.Still) > 0 {
			t.Errorf("%s: kept %v, %d gone, %d still, %d came, lost %v", c.name, v.kept(), len(v.Gone), len(v.Still), len(v.Came), lost)
		}
	}
}

// What lies behind something that broke is seen for the first time once it's mended, and tried out then. What breaks there may
// have been so all along: the mend stays, and it's told. So at both sizes: the list of days is too wide for a narrow window.
func TestWhatLiesBehindAMendIsTriedOut(t *testing.T) {
	triedChrome(t)
	page := triedHTML(`<button id="new">New habit</button><p id="count">None yet.</p><div id="form" hidden><label>Name <input id="name"></label> <button id="add">Add it</button> <button id="no">Not now</button></div><div id="days"></div>`,
		`const $ = (id) => document.getElementById(id);
$("new").onclick = () => { reset(); $("form").hidden = false; };
$("add").onclick = () => { habits.push($("name").value); }; $("no").onclick = () => { $("form").hidden = true; $("days").innerHTML = "<div style='width:700px'><button>Monday</button><button style='float:right'>Sunday</button></div>"; };`)
	was := triedAlone(triedPage{html: page})
	is := triedOut(triedPage{html: changedPage(t, page, `reset(); |||$("name").value = ""; `)}, was)
	v := compareTried(was, is, lookAgain(context.Background(), was, is, nil))
	var still []string
	for _, f := range v.Still {
		still = append(still, f.Short)
	}
	if !v.kept() || !slices.Equal(still, []string{"a script error when “Add it” was pressed", "it was too wide for a narrow window"}) || is.used() < 4 {
		t.Errorf("kept %v, %d gone, %d still, %d came, %d lost, %d used: %s", v.kept(), len(v.Gone), len(v.Still), len(v.Came), len(v.Lost), is.used(), faultsSaid(is))
	}
}

// Behind the first thing that breaks lies the next: that's no worse, and no mend yet either.
func TestBehindAFaultLiesTheNext(t *testing.T) {
	triedChrome(t)
	was := triedOut(triedPage{html: triedPlanner}, nil)
	is := triedOut(triedPage{html: changedPage(t, triedPlanner, "\"Best: day \" + result.day;|||\"Best: day \" + top1().day; mark(top1());")}, was)
	v := compareTried(was, is, nil)
	if v.kept() || !v.further() || len(v.Came) > 0 || len(v.Still) != 1 || !strings.Contains(v.Still[0].What, "mark is not defined") {
		t.Errorf("kept %v, further %v: %d gone, %d still, %d came", v.kept(), v.further(), len(v.Gone), len(v.Still), len(v.Came))
	}
}

// ---------- without a browser ----------

func TestWhatsGoneFromAPage(t *testing.T) {
	a := triedMarks{
		Parts: map[string][4]int{"#list": {1, 1, 24, 90}, "#hidden": {1, 0, 5, 40}, "#empty": {1, 1, 0, 0}, "#sum": {1, 1, 0, 6}},
		Lists: map[string]int{"#city": 12}, Uses: map[string]int{"button button.chip in div.chips": 24, "button button.on in nav.": 3, "field input. in p. off": 1},
		Drawn: map[string]int{"#chart": 1, "#other": -1}, Words: 900,
		Stands: map[string][2]int{"the page": {0, 400}, "#log": {0, 500}}, Moved: map[string]int{"the page": 0, "#log": 0},
	}
	same := func(change func(m *triedMarks)) triedMarks {
		b := triedMarks{Parts: map[string][4]int{}, Lists: map[string]int{}, Uses: map[string]int{}, Drawn: map[string]int{}, Words: a.Words, Stands: map[string][2]int{}, Moved: map[string]int{}}
		for k, v := range a.Parts {
			b.Parts[k] = v
		}
		for k, v := range a.Lists {
			b.Lists[k] = v
		}
		for k, v := range a.Uses {
			b.Uses[k] = v
		}
		for k, v := range a.Drawn {
			b.Drawn[k] = v
		}
		for k, v := range a.Stands {
			b.Stands[k] = v
		}
		for k, v := range a.Moved {
			b.Moved[k] = v
		}
		change(&b)
		return b
	}
	for _, c := range []struct {
		name string
		b    triedMarks
		load bool
		want string
	}{
		{"nothing", same(func(*triedMarks) {}), true, ""},
		{"more of everything", same(func(m *triedMarks) {
			m.Parts["#list"] = [4]int{1, 1, 40, 300}
			m.Lists["#city"] = 14
			m.Words = 2000
			m.Uses["button button.new in nav."] = 2
		}), true, ""},
		{"a part is empty", same(func(m *triedMarks) { m.Parts["#list"] = [4]int{1, 1, 0, 0} }), true, "`#list` is empty: it held 24 elements and 90 characters"},
		{"a part is gone", same(func(m *triedMarks) { delete(m.Parts, "#hidden") }), true, "`#hidden` isn't there any more: it held 5 elements and 40 characters"},
		{"a part doesn't show", same(func(m *triedMarks) { m.Parts["#sum"] = [4]int{1, 0, 0, 6} }), true, "`#sum` doesn't show any more: it held 6 characters"},
		{"what was hidden and still is", same(func(m *triedMarks) { m.Parts["#hidden"] = [4]int{1, 0, 4, 38} }), true, ""},
		{"half of a part", same(func(m *triedMarks) { m.Parts["#list"] = [4]int{1, 1, 8, 30} }), true, "`#list` holds 8 elements and 30 characters, where it held 24 elements and 90 characters"},
		{"fewer choices", same(func(m *triedMarks) { m.Lists["#city"] = 11 }), true, "the list `#city` has 11 choices, where it had 12"},
		{"fewer things to use", same(func(m *triedMarks) { m.Uses["button button.chip in div.chips"] = 12 }), true, "there are 15 things to use, where there were 27: fewer of `button.chip` in `div.chips` (24 before, 12 now)"},
		{"one thing under another name", same(func(m *triedMarks) {
			delete(m.Uses, "button button.on in nav.")
			m.Uses["button button.tab in nav."] = 3
		}), true, ""},
		{"an empty drawing", same(func(m *triedMarks) { m.Drawn["#chart"] = 0 }), true, "nothing is drawn on `#chart` any more"},
		{"a drawing nobody can tell of", same(func(m *triedMarks) { m.Drawn["#chart"] = -1; m.Drawn["#other"] = 0 }), true, ""},
		{"hardly any words", same(func(m *triedMarks) { m.Words = 300 }), true, "the page shows 300 characters, where it showed 900"},
		{"a list at its end", same(func(m *triedMarks) { m.Stands["#log"] = [2]int{500, 500} }), true, "`#log` stands at its end as the page opens, where it stood at its beginning"},
		{"a list that jumps", same(func(m *triedMarks) { m.Moved["#log"] = 480 }), false, "`#log` jumps by 480 pixels by itself, where it stayed where it was"},
		{"further down since something was clicked there", same(func(m *triedMarks) { m.Stands["the page"] = [2]int{300, 400} }), false, ""},
	} {
		var got []string
		for _, l := range lossesAt(a, c.b, c.load) {
			got = append(got, l.Said)
		}
		if s := strings.Join(got, "; "); s != c.want {
			t.Errorf("%s: %q, not %q", c.name, s, c.want)
		}
	}
	// What a page does differently by itself says nothing of the change.
	some := func(words int) *triedWalk {
		return &triedWalk{Load: triedMarks{Words: words, Stands: map[string][2]int{}}}
	}
	was := &triedRound{Walks: []*triedWalk{some(900), some(200)}}
	is := &triedRound{Walks: []*triedWalk{{of: was.Walks[0], Load: triedMarks{Words: 210}}, {of: was.Walks[1], Load: triedMarks{Words: 210}}}}
	if v := compareTried(was, is, nil); len(v.Lost) > 0 {
		t.Errorf("a page that changes by itself: %+v", v.Lost)
	}
	was.Walks[1].Load.Words = 880
	if v := compareTried(was, is, nil); len(v.Lost) != 1 || v.Lost[0].Kind != "words" {
		t.Errorf("one that doesn't: %+v", v.Lost)
	}
	// And what's only gone once isn't either.
	if v := compareTried(was, is, func(old bool, _ *triedWalk) *triedWalk { return some(890) }); len(v.Lost) > 0 {
		t.Errorf("there again the second time: %+v", v.Lost)
	}
}

// What's gone, what's still there and what came, as far as that's sure.
func TestWhatAChangeDidToTheFaults(t *testing.T) {
	press := func(css string) triedStep { return triedStep{Do: "press", Css: css, Words: css, Sort: "button"} }
	fault := func(kind, key string, steps ...triedStep) *triedFault {
		return &triedFault{Kind: kind, Key: key, Steps: steps}
	}
	walk := func(of *triedWalk, steps int, found ...string) *triedWalk {
		w := &triedWalk{of: of, Steps: []triedStep{press("#a"), press("#buy")}[:steps], Marks: make([]triedMarks, steps), Found: found}
		for range found {
			w.FoundAt = append(w.FoundAt, steps)
		}
		return w
	}
	buy := fault("broke", "buy", press("#buy"))
	was := &triedRound{Walks: []*triedWalk{walk(nil, 2, "buy")}, Faults: []*triedFault{buy}}
	first := was.Walks[0]
	for _, c := range []struct {
		name  string
		is    *triedRound
		again []string // what the old page shows when that walk is done on it once more
		want  string   // gone, still, came, lost, and whether it's kept
	}{
		{"mended", &triedRound{Walks: []*triedWalk{walk(first, 2)}}, nil, "1 0 0 0 true"},
		{"there as before", &triedRound{Walks: []*triedWalk{walk(first, 2, "buy")}, Faults: []*triedFault{buy}}, nil, "0 1 0 0 false"},
		{"there when it's brought about by itself", &triedRound{Walks: []*triedWalk{walk(&triedWalk{}, 1, "buy"), walk(first, 2)}, Faults: []*triedFault{buy}}, nil, "0 1 0 0 false"},
		{"never got to again", &triedRound{Walks: []*triedWalk{walk(first, 1)}}, nil, "0 1 0 0 false"},
		{"another way there broke", &triedRound{Walks: []*triedWalk{walk(first, 2, "sell")}, Faults: []*triedFault{fault("broke", "sell", press("#a"))}}, nil, "1 0 1 0 false"},
		{"that came now and then before as well", &triedRound{Walks: []*triedWalk{walk(first, 2, "sell")}, Faults: []*triedFault{fault("broke", "sell", press("#a"))}}, []string{"sell"}, "1 1 0 0 true"},
		{"behind it lies the next", &triedRound{Walks: []*triedWalk{walk(first, 2, "next")}, Faults: []*triedFault{fault("broke", "next", press("#buy"))}}, nil, "0 1 0 0 false"},
		{"one on new ground", &triedRound{Walks: []*triedWalk{walk(first, 2), walk(nil, 1, "new")}, Faults: []*triedFault{fault("words", "new", press("#a"))}}, nil, "1 1 0 0 true"},
	} {
		v := compareTried(was, c.is, func(old bool, w *triedWalk) *triedWalk { return walk(nil, 2, c.again...) })
		if got := fmt.Sprint(len(v.Gone), len(v.Still), len(v.Came), len(v.Lost), v.kept()); got != c.want {
			t.Errorf("%s: %s, not %s", c.name, got, c.want)
		}
	}
}
