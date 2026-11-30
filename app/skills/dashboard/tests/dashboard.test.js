// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
T.assert(window.dash && ["setRange", "render", "sortBy", "rows", "value", "makeData", "fmt"].every((f) => typeof dash[f] === "function"), "window.dash has its functions");
T.assert(getComputedStyle(document.body).backgroundColor === "rgb(16, 18, 21)", "the page is dark");
T.assert(document.documentElement.scrollWidth <= innerWidth, "no sideways scrolling at 1280 px");

// The colours read well: WCAG contrast of the tokens.
const tok = (n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim();
const lum = (hex) => {
  const v = hex.replace("#", "").match(/../g).map((x) => parseInt(x, 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2];
};
const contrast = (a, b) => { const [x, y] = [lum(tok(a)), lum(tok(b))].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
T.assert(contrast("--text", "--surface") >= 7 && contrast("--muted", "--surface") >= 4.5, "text and muted text read on a card");
T.assert(contrast("--accent-ink", "--accent") >= 4.5 && contrast("--ok", "--surface") >= 4.5 && contrast("--danger", "--surface") >= 4.5, "the range switch and the change colours read");
T.assert(["--c1", "--c2", "--c3", "--c4", "--c5"].every((c) => contrast(c, "--surface") >= 3), "the donut's colours stand out from a card");

// The data: seeded, so the same every time; 180 days of everything, ending today.
const D = dash.DATA, again = dash.makeData(180, 27), now = new Date();
const today = [now.getFullYear(), now.getMonth() + 1, now.getDate()].map((v) => String(v).padStart(2, "0")).join("-");
T.assert(D.dates.length === 180 && D.dates[179] === today && Object.values(D.series).every((a) => a.length === 180), "180 days of every series, ending today");
T.assert(D.sources.every((s) => s.days.length === 180) && D.products.every((p) => p.units.length === 180 && p.price > 0), "every source and product has a number a day");
T.assert(JSON.stringify(again) === JSON.stringify(D), "the seeded data comes out the same every time");

// The tiles: sums over the range, a rate, and the change against the days before with its arrow.
const sum = (a, n, back = 0) => a.slice(a.length - n - back, a.length - back).reduce((s, v) => s + v, 0);
const tiles = () => [...document.querySelectorAll("#kpis .card")], tile = (k) => tiles()[k].querySelector(".value").textContent;
T.assert(dash.range === 30 && tiles().length === 4, "it opens on 30 days with four tiles");
T.assert(tile(0) === dash.fmt(sum(D.series.revenue, 30), "money") && tile(2) === dash.fmt(sum(D.series.visitors, 30), "int"), "a tile sums its series over the range: " + tile(0));
T.assert(tile(3) === dash.fmt(sum(D.series.orders, 30) / sum(D.series.visitors, 30), "pct"), "the conversion rate is orders over visitors: " + tile(3));
const arrows = new Set();
dash.METRICS.forEach((m, k) => {
  const c = dash.value(m, 30) / dash.value(m, 30, 30) - 1, delta = tiles()[k].querySelector(".delta");
  arrows.add(c > 0);
  T.assert(delta.textContent.startsWith(c > 0 ? "▲" : "▼") && delta.classList.contains(c > 0 ? "good" : "bad") && delta.textContent.includes(Math.abs(c * 100).toFixed(1) + "%"),
    m.label + "'s arrow, colour and change follow the numbers: " + delta.textContent);
});
const up0 = tiles()[0].querySelector(".delta").classList.contains("good");
dash.METRICS[0].good = "down";
dash.render();
T.assert(tiles()[0].querySelector(".delta").classList.contains(up0 ? "bad" : "good"), "good: \"down\" turns the colour round");
delete dash.METRICS[0].good;
dash.render();

// The range switch changes everything.
const points = () => document.querySelector("#line .ln").getAttribute("d").split("L").length;
T.assert(points() === 30, "the line has a point a day");
await T.click('#ranges [data-range="7"]');
T.assert(dash.range === 7 && document.querySelector('#ranges [aria-pressed="true"]').textContent === "7 days", "the 7 days button picks 7 days");
T.assert(tile(0) === dash.fmt(sum(D.series.revenue, 7), "money") && points() === 7, "the tiles and the line follow it");
const share = () => [...document.querySelectorAll("#legend b")].map((b) => b.textContent).join();
const share7 = share();
dash.setRange(90);
T.assert(points() === 90 && tile(1) === dash.fmt(sum(D.series.orders, 90), "int") && share() !== share7, "90 days: 90 points, the tiles and the donut again");
T.assert(document.querySelectorAll("#line .xl").length <= 7, "the line's dates are thinned out to fit");
await T.click('#ranges [data-range="30"]');
T.assert(dash.range === 30 && points() === 30, "and back to 30 days");

// The bar chart: an average day of each weekday, Monday first, heights in proportion.
const wd = [0, 0, 0, 0, 0, 0, 0], cnt = [0, 0, 0, 0, 0, 0, 0];
for (let i = 150; i < 180; i++) { const w = (new Date(D.dates[i] + "T00:00").getDay() + 6) % 7; wd[w] += D.series.orders[i]; cnt[w]++; }
const avg = wd.map((s, w) => s / cnt[w]), bars = [...document.querySelectorAll("#bars .col")];
const h = bars.map((b) => b.querySelector("i").getBoundingClientRect().height);
T.assert(bars.length === 7 && bars[0].textContent === "Mon" && bars[6].textContent === "Sun", "seven bars, Monday to Sunday");
T.assert(h.indexOf(Math.max(...h)) === avg.indexOf(Math.max(...avg)) && Math.abs(h[0] / h[4] - avg[0] / avg[4]) < 0.03, "the bars' heights follow the averages");
T.assert(bars.every((b) => b.querySelector("i").getBoundingClientRect().width <= 24.5), "no bar is wider than 24 px");

// The donut: five parts that add up to the whole, with a legend.
const legend = [...document.querySelectorAll("#legend li")], whole = D.sources.reduce((s, x) => s + sum(x.days, 30), 0);
T.assert(document.querySelectorAll("#donut path").length === 5 && legend.length === 5, "five parts and a legend line each");
T.assert(legend.every((li, i) => li.textContent.startsWith(D.sources[i].name) && li.textContent.endsWith(((sum(D.sources[i].days, 30) / whole) * 100).toFixed(1) + "%")), "each legend line gives its share");
T.assert(Math.abs([...document.querySelectorAll("#legend b")].reduce((s, b) => s + parseFloat(b.textContent), 0) - 100) < 0.3, "the shares add up to 100%");

// Tooltips: the line's nearest day, a bar, a part of the donut; leaving hides them.
const tip = document.getElementById("tip"), label = (i) => new Date(D.dates[i] + "T00:00").toLocaleDateString("en-US", { month: "short", day: "numeric" });
document.getElementById("line").scrollIntoView({ block: "center" });
let r = document.querySelector("#line .plot").getBoundingClientRect();
T.move(r.right - 2, r.top + r.height / 2);
T.assert(tip.checkVisibility() && tip.textContent === label(179) + dash.fmt(D.series.revenue[179], "money"), "the line's right end shows the newest day: " + tip.textContent);
T.assert(document.querySelector("#line .cross").checkVisibility(), "with a crosshair");
T.move(r.left + 2, r.top + r.height / 2);
T.assert(tip.textContent.startsWith(label(150)), "its left end shows the range's first day: " + tip.textContent);
document.getElementById("line").dispatchEvent(new PointerEvent("pointerleave"));
T.assert(!tip.checkVisibility() && !document.querySelector("#line .cross").checkVisibility(), "leaving the chart hides them");
document.getElementById("bars").scrollIntoView({ block: "center" });
r = bars[3].getBoundingClientRect();
T.move(r.left + r.width / 2, r.bottom - 4);
T.assert(tip.checkVisibility() && tip.textContent === dash.fmt(avg[3], "int") + " Thu on average", "a bar's tooltip: " + tip.textContent);
document.getElementById("donut").scrollIntoView({ block: "center" });
const svg = document.querySelector("#donut svg").getBoundingClientRect(), seg = document.querySelector('#donut path[data-i="2"]');
let spot = null;
const cx = svg.left + svg.width / 2, cy = svg.top + svg.height / 2, ring = svg.width * 0.405;
for (let a = 0; a < 6.3 && !spot; a += 0.02) { const x = cx + ring * Math.sin(a), y = cy - ring * Math.cos(a); if (document.elementFromPoint(x, y) === seg) spot = [x, y]; }
T.assert(spot, "the donut's third part can be pointed at");
T.move(spot[0], spot[1]);
T.assert(tip.checkVisibility() && tip.textContent.includes(D.sources[2].name) && tip.textContent.includes(dash.fmt(sum(D.sources[2].days, 30), "int") + " visitors"), "a part's tooltip: " + tip.textContent);
T.move(cx, cy);
T.assert(!tip.checkVisibility(), "the hole in the middle shows nothing");

// The table: sorted by revenue, then by any header, and round again.
const names = () => [...document.querySelectorAll("#table tbody td:first-child")].map((td) => td.textContent);
const col = (k) => [...document.querySelectorAll("#table tbody tr")].map((tr) => tr.children[k].textContent);
const sortOf = (k) => document.querySelector(`#table [data-sort="${k}"]`).parentElement.getAttribute("aria-sort");
const ordered = (a, dir) => a.every((v, i) => !i || dir * (v - a[i - 1]) >= 0);
document.getElementById("table").scrollIntoView({ block: "center" });
T.assert(sortOf("revenue") === "descending" && ordered(dash.rows().map((x) => x.revenue), -1) && names().join() === dash.rows().map((x) => x.name).join(), "it opens sorted by revenue, biggest first");
await T.click('#table [data-sort="units"]');
T.assert(sortOf("units") === "descending" && ordered(col(1).map((t) => +t.replace(/,/g, "")), -1), "a click sorts by units, biggest first");
await T.click('#table [data-sort="units"]');
T.assert(sortOf("units") === "ascending" && ordered(col(1).map((t) => +t.replace(/,/g, "")), 1), "the same header again turns it round");
await T.click('#table [data-sort="name"]');
T.assert(sortOf("name") === "ascending" && names().join() === [...names()].sort((a, b) => a.localeCompare(b)).join(), "names sort A to Z");
const p0 = D.products.find((p) => p.name === names()[0]), c0 = sum(p0.units, 30) / sum(p0.units, 30, 30) - 1;
T.assert(col(3)[0].endsWith(Math.abs(c0 * 100).toFixed(1) + "%") && col(3)[0].startsWith(c0 > 0 ? "▲" : "▼"), "the change column compares units with the 30 days before");
dash.sortBy("revenue", -1);

// The grid folds: four tiles a row, then two, and one column of cards on a phone, with nothing sticking out.
const cols = (s) => getComputedStyle(document.querySelector(s)).gridTemplateColumns.split(" ").length, main = document.querySelector("main");
T.assert(cols(".kpis") === 4 && cols(".grid") === 3, "wide: four tiles a row, cards in three columns");
main.style.width = "760px";
await T.frames(2);
T.assert(cols(".kpis") === 2 && cols(".grid") === 2, "a tablet: two and two");
main.style.width = "380px";
await T.frames(2);
T.assert(cols(".kpis") === 2 && cols(".grid") === 1, "a phone: two tiles a row, one column of cards");
T.assert([...document.querySelectorAll(".card")].every((c) => c.scrollWidth <= c.clientWidth + 1), "nothing sticks out of a card on a phone");
main.style.width = "";

// Labels for screen readers.
T.assert(document.querySelector("#ranges").getAttribute("aria-label") && document.querySelector("#line svg").getAttribute("aria-label").startsWith("From ") &&
  document.querySelector("#bars .plot").getAttribute("aria-label").startsWith("Mon ") && D.sources.every((s) => document.querySelector("#donut svg").getAttribute("aria-label").includes(s.name)), "the charts and the switch have labels");
return "tiles (sums, a rate, arrows" + (arrows.size > 1 ? " up and down" : "") + ", good: down), 7/30/90 days, line " + points() + " points, 7 bars, donut shares, tooltips on all three, table sorted 3 ways, grid 4/2/1";
