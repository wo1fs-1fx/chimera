// Run by web_marks_test.go with Node. The computers' marks (web/marks.js), over an hour of five computers whose tasks keep
// changing: no two go through the same motion at once, a new task soon shows as its icon, and what several computers do,
// which comes to the page at one moment, isn't taken up by all of them at the same one. Then what they draw on the page.
"use strict";
const fs = require("fs"), path = require("path"), read = (f) => fs.readFileSync(path.join(__dirname, "..", "web", f), "utf8").replace(/^"use strict";/, "");
let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };
const names = ["mkSet", "mkLook", "mkWho", "MK_MOVES", "MK_ICONS", "MK_STILL", "MK_REST", "MK_W", "MK_H", "mkIconStill", "markHTML", "drawMarks", "playMarks", "mkInks", "MK_APART", "MK_PX", "mkComputer"];
// load is marks.js on a page of its own: its clock, what's on it, and whether it wants less motion.
function load({ still = false } = {}) {
  const page = { now: 0, all: [], hidden: false, drawn: 0, every: null };
  const env = { esc: (s) => String(s).replace(/"/g, "&quot;"), performance: { now: () => page.now }, window: { devicePixelRatio: 2, matchMedia: () => ({ matches: still }) }, view: "chat",
    document: { get hidden() { return page.hidden; }, querySelectorAll: () => page.all, body: {} }, setInterval: (f) => { page.every = f; return 1; }, clearInterval: () => { page.every = null; } };
  const lib = new Function(...Object.keys(env), `${read("marks-frames.js")}\n${read("marks.js")}\nreturn { ${names.join(", ")} };`)(...Object.values(env));
  // canvas is one as markHTML writes it, in a message.
  page.canvas = (html, msg = {}, seen = true) => {
    const d = Object.fromEntries([...html.matchAll(/data-(\w+)="([^"]*)"/g)].map((m) => [m[1], m[2]])), cv = { dataset: d, style: {}, offsetParent: seen ? {} : null, closest: () => msg, ink: new Set(), blocks: 0 };
    cv.getContext = () => ({ clearRect() { cv.blocks = 0; cv.ink.clear(); }, set fillStyle(v) { cv.ink.add(v); }, fillRect() { cv.blocks++; page.drawn++; } });
    page.all.push(cv);
    return cv;
  };
  return { ...lib, page };
}

// ---------- five computers at work ----------
{
  const M = load(), P = ["FX1", "FX2", "FX3", "FX4", "FX0"], T = Object.keys(M.MK_ICONS), hues = ["#5fc4b4"];
  let s = 7, clock = 1000;
  const r = () => (s = (s * 16807) % 2147483647) / 2147483647, doing = P.map(() => ""), next = P.map(() => 0), step = (f) => { P.forEach((p, i) => { const w = M.mkSet(p, { doing: doing[i], hues }, clock); w.seen = clock; w.grid = M.mkLook(w, clock); f && f(w, i); }); clock += 50; };
  let twice = 0, broken = 0, moving = 0, icons = 0, n = 0;
  const shown = new Set(), motions = new Set(), late = [], told = new Map(), runs = P.map(() => []), was = P.map(() => ""), between = [];
  for (; clock < 60 * 60e3;) {
    P.forEach((p, i) => { if (clock >= next[i]) { const d = r() < .12 ? "" : T[Math.floor(r() * T.length)]; if (d && d !== doing[i] && clock > 60e3) told.set(i, [d, clock]); // (the very first time, half of them begin with their motions)
      else told.delete(i); doing[i] = d; next[i] = clock + 6000 + r() * 16000; } });
    const at = [];
    step((w, i) => {
      n++;
      if (!(w.grid && w.grid.length === M.MK_W * M.MK_H)) broken++;
      if (w.stage === "move") { moving++; motions.add(w.m); at.push(w.m); }
      if (w.stage === "icon") { icons++; shown.add(w.shows); const t = told.get(i); if (t && w.shows === t[0]) { late.push(clock - t[1]); told.delete(i); } }
      const id = w.stage + w.since;
      if (id !== was[i]) { was[i] = id; if (w.stage === "move") runs[i].push(w.m); if (w.stage === "in" && runs[i].length) between.push(runs[i]); if (w.stage === "in" || w.stage === "home") runs[i] = []; }
    });
    if (new Set(at).size < at.length) twice++;
  }
  late.sort((a, b) => a - b);
  same([twice, broken], [0, 0], "no two in the same motion at once, and every picture whole");
  same([shown.size, motions.size], [T.length, Object.keys(M.MK_MOVES).length], "every icon and every motion had its turn");
  same([late[late.length >> 1] < 2500, late[late.length - 1] < 5500], [true, true], `a new task shows soon: ${late[late.length >> 1]} ms as a rule, ${late[late.length - 1]} at most`);
  same([between.every((x) => new Set(x).size === x.length), Math.max(...between.map((x) => x.length))], [true, 3], "up to three motions before an icon, each another");
  same([moving / n > .2, icons / n > .3], [true, true], `the mark moves ${Math.round(100 * moving / n)}% of the time, and is an icon ${Math.round(100 * icons / n)}%`);
  // All five are told the same thing in the same moment.
  for (let i = 0; i < 400; i++) step();
  doing.fill("reading"); for (let i = 0; i < 400; i++) step();
  doing.fill("fixing");
  const at = new Map(), from = clock;
  for (let i = 0; i < 80; i++) step((w, k) => { if (w.doing === "fixing" && !at.has(k)) at.set(k, clock - from); });
  same([new Set(at.values()).size, Math.max(...at.values()) <= 4 * M.MK_APART + 50], [5, true], `each takes it up at a moment of its own: ${[...at.values()].join(", ")} ms`);
}

// ---------- how it ends ----------
{
  const M = load(), hues = ["#5fc4b4"], end = (at, was) => { const w = M.mkSet("x" + at + was, { doing: was, hues }, 0); let t = 0; for (; t < 3000; t += 50) { M.mkSet(w.key, { doing: was, hues }, t); w.grid = M.mkLook(w, t); } for (; t < 9000; t += 50) { M.mkSet(w.key, { doing: "", at, hues }, t); w.grid = M.mkLook(w, t); } return [w.stage, w.grid === (M.MK_STILL[at] || M.MK_REST)]; };
  same([end("done", "writing"), end("failed", "reading"), end("", "drawing")], [["still", true], ["still", true], ["still", true]], "done is a tick, failed a cross, free the mark at rest, and then it stands still");
  const w = M.mkSet("y", { doing: "", at: "", hues }, 0); M.mkLook(w, 0);
  M.mkSet("y", { doing: "", at: "done", hues }, 100); let g = M.mkLook(w, 150); const grows = g !== M.MK_STILL.done && g !== M.MK_REST; for (let t = 150; t < 2000; t += 50) g = M.mkLook(w, t);
  same([grows, g === M.MK_STILL.done], [true, true], "one that waited and was done elsewhere gets its tick too, out of a dot");
}

// ---------- minimized to a line ----------
{
  const M = load(), hues = ["#5fc4b4"], seen = [], look = (doing, from, to) => { for (let t = from; t < to; t += 50) { const w = M.mkSet("line:a", { doing, hues, kind: "laptop" }, t); w.seen = t; w.grid = M.mkLook(w, t); if (seen[seen.length - 1] !== w.stage) seen.push(w.stage); } return M.mkWho.get("line:a"); };
  let w = look("writing", 1000, 5000);
  same([w.stage, [...Array(24).keys()].some((k) => M.mkComputer("laptop", "writing", k) === w.grid)], ["icon", true], "the computer itself, with what it's doing on its screen");
  w = look("thinking", 5000, 5400);
  same([w.stage, [...Array(24).keys()].some((k) => M.mkComputer("laptop", "thinking", k) === w.grid)], ["icon", true], "at something else, only its screen changes");
  look("thinking", 5400, 40000);
  same([seen.includes("move"), seen.filter((s) => s === "icon").length > 1], [true, true], "and it takes turns with the mark: " + seen.slice(0, 9).join(", "));
  for (let t = 40000; t < 46000; t += 50) { w = M.mkSet("line:a", { doing: "", hues, kind: "laptop" }, t); w.grid = M.mkLook(w, t); }
  same([w.stage, w.grid === M.mkComputer("laptop", "")], ["still", true], "free: it stands still, its screen off");
  same(M.mkComputer("laptop", "").join() === M.mkComputer("computer", "").join(), false, "a laptop isn't a desktop");
}

// ---------- what a panel writes ----------
{
  const M = load();
  same(M.markHTML('job:a"b', "running", "#e2b062", "drawing", true), '<canvas class="mk" data-mk="job:a&quot;b" data-doing="drawing" data-at="" data-hue="#e2b062" aria-hidden="true"></canvas>', "one at work");
  same(M.markHTML("k", "running", "", "whittling", true).match(/data-doing="(\w*)"|data-hue="([^"]*)"/g), ['data-doing="reading"', 'data-hue="#8f969d"'], "with nothing known it reads, in grey");
  same(["waiting", "done", "failed", "ended"].map((st) => M.markHTML("k", st, "#e2b062", "writing", true).match(/data-doing="(\w*)" data-at="(\w*)" data-hue="([^"]*)"/).slice(1).join()), [",,#e2b062", ",done,#e2b062", ",failed,#dc7462", ",,#e2b062"], "how each stands while the reply goes on");
  same(["done", "failed", "ended"].map((st) => M.markHTML("k", st, "#e2b062", "", false).match(/data-icon="(\w*)"/)[1]), ["done", "failed", "rest"], "and once it's over");
}

// ---------- on the page ----------
{
  const M = load(), msg = {}, row = (doing, st = "running") => M.markHTML("job:a", st, "#e2b062", doing, true), a = M.page.canvas(row("writing"), msg), off = M.page.canvas(row("writing"), {}, false), icon = M.page.canvas(M.markHTML("", "done", "#e2b062,#b39ddb", "", false), msg);
  M.playMarks();
  same([a.width, a.height, a.style.width, a.style.margin, a.blocks > 20, off.width, icon.blocks > 10], [Math.round(16 * M.MK_PX * 2), Math.round(14 * M.MK_PX * 2), "18.5px", "-2.5px", true, undefined, true], "14 px and its two empty blocks all around, and one that's out of sight isn't drawn");
  same([a.ink.has(M.mkInks("#e2b062")[3]), icon.ink.size > 1], [true, true], "in its colour, a still one of two computers in both");
  const before = M.page.drawn, drawn = icon._mark;
  for (let i = 0; i < 100; i++) { M.page.now += 50; M.page.every && M.page.every(); }
  same([M.page.drawn > before, icon._mark === drawn, off.width], [true, true, undefined], "it goes on by itself, and the still one isn't drawn again");
  // The panel is drawn anew: the canvas is another, the mark goes on where it was.
  M.page.all = []; const b = M.page.canvas(row("writing"), msg), w = [...M.mkWho.values()][0], was = w.stage + w.since; M.playMarks();
  same([M.mkWho.size, w.stage + w.since === was, b.blocks > 5], [1, true, true], "drawn anew it goes on where it was");
  M.page.all = []; M.page.canvas(row("", "done"), msg); M.playMarks();
  for (let i = 0; i < 200 && M.page.every; i++) { M.page.now += 50; M.page.every(); }
  same([M.page.every, w.grid === M.MK_STILL.done], [null, true], "and when nothing moves any more, nothing runs");
  M.page.canvas(row("writing").replace("job:a", "job:b"), msg); M.page.hidden = true; M.playMarks();
  same(M.page.every, null, "nor while the page is out of sight");
  // A panel drawn out of sight: its still marks are there when it's seen. And whatever WebKit let go of meanwhile comes back.
  const rest = M.page.canvas(M.markHTML("", "done", "#e2b062", "", false, { still: "rest" }), msg); M.playMarks();
  same([rest.blocks > 20, M.page.every], [true, null], "a still one is drawn out of sight as well");
  for (const cv of M.page.all) cv.blocks = 0; // the canvas is empty, and nothing says so
  M.page.hidden = false; M.playMarks();
  same(rest.blocks, 0, "drawn once, as long as nobody says that it was away");
  M.playMarks(true);
  same(M.page.all.map((cv) => cv.blocks > 5), M.page.all.map(() => true), "seen again, all are drawn anew");
  M.page.hidden = false; M.page.now += 70000; M.playMarks();
  same([...M.mkWho.keys()].length, 2, "a mark whose panel is there is kept"); M.page.all = []; M.page.now += 70000; M.drawMarks();
  same(M.mkWho.size, 0, "and forgotten a minute after its message has gone");
}
{ // A block opened again after it was minimized for a while, with its computer at something new by then.
  const M = load(), msg = {}, row = (doing, st) => M.markHTML("job:a", st, "#e2b062", doing, true);
  M.page.canvas(row("", "waiting"), msg); M.playMarks();
  M.page.now += 5000; M.page.all = [];
  const cv = M.page.canvas(row("writing", "running"), msg);
  let why = ""; try { M.playMarks(); } catch (e) { why = e.message; }
  same([why, cv.blocks > 0], ["", true], "a mark that was out of sight begins what's new now, not in the future");
}
{
  const M = load({ still: true }), a = M.page.canvas(M.markHTML("job:a", "running", "#e2b062", "thinking", true));
  M.playMarks();
  same([M.page.every, [...M.mkWho.values()][0].grid === M.mkIconStill("thinking"), a.blocks > 20], [null, true, true], "with less motion wanted it stands still, as its task's icon");
}
console.log(`${checks - fails} of ${checks} checks passed`);
process.exit(fails ? 1 : 0);
