// Run by load_test.go with Node. Each computer's load on the Network page (loadHTML, awayWords and
// fillLoads in web/app.js): the two numbers beside its name, the icons that fill with them, when they turn
// orange and red, what their tips say, and what an older Chimera or one that can't read its card shows.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const line = (start) => app.split("\n").find((l) => l.startsWith(start));
const from = app.indexOf("// How hard a computer is working (load.go)"), to = app.indexOf("function bestForLine(d) {");
if (!line("const esc = ") || from < 0 || to < from) throw new Error("app.js has moved: the load's parts aren't where this check looks");
const S = { device: { id: "me" }, network: { devices: [] } }, els = [], drawn = [];
const { loadHTML, awayWords, fillLoads } = new Function("S", "chi", "setHTML", "$$", line("const esc = ") + "\n" + app.slice(from, to) + "\nreturn { loadHTML, awayWords, fillLoads };")(
  S, (name) => `<svg class="chi" data-icon="${name}"></svg>`, (el, html) => { if (el.html !== html) { el.html = html; drawn.push(el.dataset.load); } }, () => els);

let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };
const pc = (load, more = {}) => ({ id: "x", name: "Desk", online: true, lending: true, load, ...more });
const readings = (html) => html.split('<span class="reading').slice(1);
const tip = (r) => r.match(/title="([^"]*)"/)[1].replace(/&#39;/g, "'");
const heat = (r) => r.slice(0, r.indexOf('"')).trim();

check(loadHTML(pc(undefined)) === "", "an older Chimera that sends no load shows none");
check(loadHTML(pc({ gpu: 50, cpu: 5, mem: 5, others: 0 }, { online: false })) === "", "a computer that's off shows none");

let m = readings(loadHTML(pc({ gpu: 88, cpu: 41, mem: 83, others: 64 }, { elsewhere: 64 })));
check(m.length === 2 && ["gpu", "chip"].every((n, i) => m[i].includes(`data-icon="${n}"`)), "its graphics and its processor, each with its icon");
check(m[0].includes("<span>88<small>%</small></span>") && m[1].includes("<span>41<small>%</small></span>"), `each a number: ${m}`);
check(tip(m[0]) === "Graphics: 88% busy, 64% with programs that aren't Chimera's", `other programs' part, in its tip: ${m[0]}`);
check(tip(m[1]) === "Processor: 41% busy; memory 83% in use", `the memory's in the processor's: ${m[1]}`);

// Each one's icon fills with it, from the bottom up and a block at a time: the bar on the card, the core of the
// chip. What fills is exactly what the drawing leaves faint for it.
const { chi, CHI } = new Function(fs.readFileSync(path.join(__dirname, "..", "web", "icons.js"), "utf8") + "\nreturn { chi, CHI };")();
const { loadIcon } = new Function("chi", "esc", app.slice(from, to) + "\nreturn { loadIcon };")(chi, String);
const blocks = (d) => { // the 16 x 16 blocks a drawing's rectangles cover, as "x,y"
  const at = [];
  for (const r of d.split("z").filter(Boolean)) {
    const [, x, y, w, h, back] = r.match(/^M(\d+) (\d+)h(\d+)v(\d+)h-(\d+)$/).map(Number);
    if (w !== back) throw new Error("not a rectangle: " + r);
    for (let i = 0; i < w; i++) for (let j = 0; j < h; j++) at.push(`${x + i},${y + j}`);
  }
  return at;
};
for (const icon of ["gpu", "chip"]) {
  const faint = new Set([...CHI[icon].matchAll(/<path opacity="0\.4" d="([^"]+)"/g)].flatMap((p) => blocks(p[1])));
  const lit = (v) => { const h = loadIcon(icon, v), more = h.slice(chi(icon).length - 6, -6); return more ? blocks(more.match(/^<path d="([^"]+)"\/>$/)[1]) : []; };
  check(faint.size >= 8 && loadIcon(icon, 0) === chi(icon), `${icon}: idle, it's the drawing as it is, with ${faint.size} faint blocks to light`);
  check(lit(100).length === faint.size && lit(100).every((b) => faint.has(b)) && lit(250).length === faint.size, `${icon}: at 100% all of them, and none past them: ${lit(100)}`);
  const wrong = [];
  for (let v = 1, was = new Set(); v <= 100; v++) {
    const now = lit(v), set = new Set(now), row = (b) => +b.split(",")[1];
    const top = Math.min(...now.map(row)), gap = [...faint].some((b) => row(b) > top && !set.has(b));
    if (set.size !== now.length || now.length !== Math.round(v * faint.size / 100) || now.some((b) => !faint.has(b)) || gap || [...was].some((b) => !set.has(b))) wrong.push(v);
    was = set;
  }
  check(!wrong.length, `${icon}: as many as the load says, from the bottom up, each more than the last: wrong at ${wrong}`);
}
check(readings(loadHTML(pc({ gpu: 50, cpu: 50, mem: 1, others: 0 }))).every((r) => /<path d="[^"]+"\/><\/svg><span>50</.test(r)), "both filled beside their numbers");

// Up to 65% it's calm, past that orange, past 75% red.
const heats = [0, 9, 65, 66, 75, 76, 100].map((v) => readings(loadHTML(pc({ gpu: v, cpu: v, mem: 1, others: 0 }))).map(heat).join("/"));
check(JSON.stringify(heats) === JSON.stringify(["/", "/", "/", "warm/warm", "warm/warm", "hot/hot", "hot/hot"]), `when they turn orange and red: ${JSON.stringify(heats)}`);
const css = fs.readFileSync(path.join(__dirname, "..", "web", "pixels.css"), "utf8");
check(/\.reading \{[^}]*color: /.test(css) && /\.reading\.warm[^{]*\{ color: #/.test(css) && /\.reading\.hot[^{]*\{ color: #/.test(css), "a color for each in the styles");

m = readings(loadHTML(pc({ gpu: 97, cpu: 22, mem: 48, vram: 91, temp: 78, others: 0 })));
check(tip(m[0]) === "Graphics: 97% busy, 0% with programs that aren't Chimera's; its own memory 91% full; 78 °C", `a card's own memory and its heat: ${m[0]}`);
m = readings(loadHTML(pc({ gpu: 88, cpu: 1, mem: 0, others: -1 })));
check(tip(m[0]) === "Graphics: 88% busy" && tip(m[1]) === "Processor: 1% busy", `a card that doesn't say whose work it is claims nothing: ${m}`);
m = readings(loadHTML(pc({ gpu: -1, cpu: 12, mem: 34, others: -1 })));
check(m.length === 1 && m[0].includes('data-icon="chip"'), "a card that can't be read has no number");
check(tip(readings(loadHTML(pc({ gpu: 30, cpu: 1, mem: 1, others: 45 }, { elsewhere: 45 })))[0]).includes("30% busy, 30% with"), "others never past the whole");
m = readings(loadHTML(pc({ gpu: 97, cpu: 9, mem: 40, others: 95 }, { busy: 1, elsewhere: 0 })));
check(tip(m[0]).includes("97% busy, 0% with"), `a Head's own server, at the network's work, is Chimera's: ${m[0]}`);

const load = (others, gpu = 90) => ({ gpu, cpu: 1, mem: 1, others });
check(awayWords(pc(load(64), { elsewhere: 64 })) === "Busy with other work", "other programs");
check(awayWords(pc(load(2), { elsewhere: 90 })) === "Busy with own work", "a chat of its own person's");
check(awayWords(pc(load(2), { elsewhere: 0 })) === "" && awayWords(pc(load(2))) === "", "free");
check(awayWords(pc(load(90), { elsewhere: 90, lending: false, gives_way: true })) === "Its own work first", "a computer whose person's programs go first");
check(awayWords(pc(load(90), { online: false, gives_way: true })) === "", "nothing of the kind beside one that's gone");
for (const [what, more] of [["off", { online: false }], ["not lending", { lending: false }], ["finishing up", { draining: true }], ["holding a pair's layers", { pairs: [{ role: "helper", state: "holding" }] }]]) {
  check(awayWords(pc(load(64), { elsewhere: 64, ...more })) === "", `nothing beside its status when it's ${what}`);
}

// Only the numbers are drawn again when a load changes, and nothing when it hasn't.
S.network.devices = [pc(load(0, 10), { id: "a" }), pc(load(0, 20), { id: "b" })];
els.push({ dataset: { load: "a" } }, { dataset: { load: "b" } }, { dataset: { load: "gone" } });
fillLoads();
check(els[0].html.includes(">10<small>") && els[1].html.includes(">20<small>") && els[2].html === "", "each computer's own load, none for one that has left");
drawn.length = 0;
S.network.devices[1].load.gpu = 70;
fillLoads();
check(drawn.join() === "b", `only the one that changed was drawn again: ${drawn}`);

console.log(`${checks - fails} of ${checks} checks passed`);
process.exit(fails ? 1 : 0);
