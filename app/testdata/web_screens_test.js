// Run by web_screens_test.go with Node. The small screens in the Helpers panel (web/screens.js): each draws what
// a helper does, plays it a few times, closes in on its status light, lets that go round a few times and opens
// again (the user's ask, Dec 21 2026).
"use strict";
const fs = require("fs"), path = require("path");
const web = path.join(__dirname, "..", "web"), read = (f) => fs.readFileSync(path.join(web, f), "utf8");
let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };
const same = (a, b, what) => check(JSON.stringify(a) === JSON.stringify(b), `${what}: ${JSON.stringify(a)}, want ${JSON.stringify(b)}`);

// A page that holds nothing but what the screens touch.
const page = { screens: [], still: false, hidden: false, now: 1000, timers: new Map(), hue: "rgb(1, 2, 3)" };
const document = { querySelectorAll: () => page.screens, get hidden() { return page.hidden; } };
const window = { devicePixelRatio: 2, matchMedia: () => ({ matches: page.still }) };
let timer = 0;
const s = new Function("document", "window", "performance", "getComputedStyle", "setInterval", "clearInterval", 'let view = "chat"; const setView = (v) => { view = v; };\n' + read("screens.js") +
  "\nreturn { SCR_W, SCR_H, SCR_LIT, SCR_SIZES, SCR_DRAW, scrPicture, scrLight, scrShrink, scrAt, scrCells, drawScreens, playScreens, setView };")(
  document, window, { now: () => page.now }, () => ({ color: page.hue }), (f, ms) => { page.timers.set(++timer, { f, ms }); return timer; }, (id) => page.timers.delete(id));
const { SCR_W: W, SCR_H: H } = s, WORK = ["reading", "thinking", "writing", "drawing", "modeling"], cx = (W - 1) / 2, cy = (H - 1) / 2;
const lit = (g) => { const out = []; for (let y = 0; y < H; y++) for (let x = 0; x < W; x++) if (g[y * W + x]) out.push([x, y, g[y * W + x]]); return out; };

// ---------- the pictures ----------
const seen = new Set();
for (const doing of [...WORK, "waiting"]) {
  const frames = Array.from({ length: 16 }, (_, k) => s.scrPicture(doing, k).join(""));
  check(new Set(frames).size >= (doing === "waiting" ? 4 : 6), `${doing} moves: ${new Set(frames).size} different frames`);
  check(frames.every((f) => /[1-4]/.test(f) && !/[5-9]/.test(f)), `${doing} is never blank`);
  check(!seen.has(frames[5]), `${doing} looks like another`);
  seen.add(frames[5]);
  check(s.scrPicture(doing, 5).join("") === frames[5], `${doing}'s frame is the same each time it's drawn`);
}
for (const doing of ["done", "failed"]) check(lit(s.scrPicture(doing, 6)).length >= 13 && lit(s.scrPicture(doing, 0)).length < 4, `${doing} is drawn stroke by stroke`);
check(s.scrPicture("modeling", 0).join("") === s.scrPicture("modeling", 16).join("") && s.scrPicture("thinking", 3).join("") === s.scrPicture("thinking", 19).join(""), "the box and the wave go on without a jump");

// ---------- the light is the one the rest of the page has (pixels.css's --l-…) ----------
const css = read("pixels.css");
const cssLight = (state) => {
  const svg = decodeURIComponent(css.match(new RegExp(`--l-${state}: url\\("data:image/svg\\+xml,([^"]+)"\\)`))[1]), n = +svg.match(/viewBox='0 0 (\d+) 11'/)[1] / 11;
  const out = Array.from({ length: n }, () => Array(9).fill(0));
  for (const [, d, o] of svg.matchAll(/<path d='([^']+)'(?: opacity='([\d.]+)')?\/>/g)) for (const [, x, y] of d.matchAll(/M(\d+) (\d+)h/g)) out[Math.floor(x / 11)][(y / 4) * 3 + (x % 11) / 4] = o ? +o : 1;
  return out;
};
for (const [doing, state] of [["writing", "busy"], ["waiting", "wait"], ["done", "on"], ["failed", "err"]]) {
  const mine = cssLight(state).map((_, i) => { const g = s.scrLight(doing, i); return Array.from({ length: 9 }, (_, k) => s.SCR_LIT[g[(cy - 1 + Math.floor(k / 3)) * W + cx - 1 + k % 3]]); });
  const near = cssLight(state).every((f, i) => f.every((v, k) => Math.abs(v - mine[i][k]) <= .16));
  check(near, `${doing}'s light is the page's ${state}: ${JSON.stringify(mine)}, want about ${JSON.stringify(cssLight(state))}`);
}

// ---------- closing in ----------
for (const doing of WORK) {
  const g = s.scrPicture(doing, 15);
  for (let i = 0; i < s.SCR_SIZES.length; i++) {
    const [w, h] = s.SCR_SIZES[i], cells = lit(s.scrShrink(g, i));
    check(cells.length && cells.every(([x, y]) => Math.abs(x - cx) <= (w - 1) / 2 && Math.abs(y - cy) <= (h - 1) / 2), `${doing}, ${i} steps in: all of it within ${w} × ${h} of the middle`);
  }
  check(s.scrShrink(g, 0).join("") === g.join(""), `${doing} begins closing in from where it was`);
}
check(s.SCR_SIZES.every(([w, h], i) => !i || (w <= s.SCR_SIZES[i - 1][0] && h <= s.SCR_SIZES[i - 1][1] && w % 2 && h % 2)) && s.SCR_SIZES.at(-1).join() === "3,3", "smaller each step, down to the light's own 3 × 3");

// ---------- what shows when ----------
const run = (doing, ms, step = 10) => { const out = []; for (let t = 0; t < ms; t += step) { const a = s.scrAt(doing, t), k = a.i !== undefined ? "light" : a.s ? "closing " + a.s : "open"; if (!out.length || out.at(-1).k !== k) out.push({ k, t, a }); } return out; };
for (const doing of [...WORK, "waiting"]) {
  const r = run(doing, 26000), kinds = r.map((x) => x.k), one = ["open", "closing 1", "closing 2", "closing 3", "closing 4", "closing 5", "closing 6", "closing 7", "light", "closing 7", "closing 6", "closing 5", "closing 4", "closing 3", "closing 2", "closing 1"];
  same(kinds.slice(0, 17), [...one, "open"], `${doing}: its picture, in to the light, and out again`);
  const light = r[8], after = r[9], beat = { waiting: 1200 }[doing] || 1000, picture = { waiting: 2000 }[doing] || 1600;
  check(Math.abs(r[1].t - 3 * picture) <= 10, `${doing}'s picture plays 3 times: ${r[1].t} ms`);
  check(Math.abs(after.t - light.t - 4 * beat) <= 10, `${doing}'s light goes round 4 times: ${after.t - light.t} ms`);
  check(r[16].a.k === r[15].a.k && r[16].a.k > 0, `${doing} opens on the picture it goes on with`);
}
same(run("done", 9000).map((x) => x.k), ["open", "closing 1", "closing 2", "closing 3", "closing 4", "closing 5", "closing 6", "closing 7", "light"], "what's done is drawn once, and stays a light");
check(s.scrAt("done", 1e9).i === 0 && s.scrAt("failed", 1e9).i === 0, "for good");

// ---------- on the page ----------
const box = {}, other = {};
const canvas = (row, doing, of = box) => {
  const c = { dataset: { row, doing }, clientWidth: 99, closest: () => of, draws: 0, blocks: [] };
  c.getContext = () => ({ globalAlpha: 1, fillStyle: "", fillRect(x, y, w, h) { c.blocks.push({ x, y, w, h, a: this.globalAlpha, c: this.fillStyle }); } });
  Object.defineProperty(c, "width", { set() { c.draws++; c.blocks = []; }, get: () => 0 });
  return c;
};
const at = (ms) => { page.now = 1000 + ms; s.drawScreens(); };
const phase = (c) => (c.blocks.length === 9 ? "light" : c.blocks.length === W * H ? "open" : "closing");

let a = canvas("job:a", "writing"), b = canvas("job:b", "writing"), d = canvas("job:c", "done");
page.screens = [a, b, d];
s.playScreens();
same([phase(a), phase(b), phase(d)], ["open", "open", "light"], "a screen each at once; one that was done before is a light");
check(page.timers.size === 1 && [...page.timers.values()][0].ms <= 100, "one timer keeps them going");
s.playScreens();
check(page.timers.size === 1, "still one");
check(a.blocks.every((q) => q.w === 6 && q.h === 6 && q.x + q.w <= 198 && q.y + q.h <= 86), "blocks of 3 px with 1 between, twice that on a Retina screen, within its 99 × 43");
check(a.blocks.some((q) => q.c === "#fff" && q.a === 1) && a.blocks.some((q) => q.c === page.hue), "in the helper's color, with a white cursor");
const drawn = a.draws;
at(20);
check(a.draws === drawn, "drawn again only when its frame changes");
at(120);
check(a.draws === drawn + 1, "and then once");
at(4900);
check(phase(a) === "closing" && phase(b) === "light", `rows that begin together don't move together: ${phase(a)}, ${phase(b)}`);
at(6000);
same([phase(a), phase(d)], ["light", "light"], "in to its light");
const [mx, my] = [Math.min(...a.blocks.map((q) => q.x)), Math.min(...a.blocks.map((q) => q.y))];
same([mx, my, Math.max(...a.blocks.map((q) => q.x + q.w)), Math.max(...a.blocks.map((q) => q.y + q.h))], [88, 32, 110, 54], "in the very middle");

// The panel is drawn again whenever a job moves on: a row that does what it did goes on where it was.
page.screens = [canvas("job:a", "writing"), canvas("job:b", "writing"), canvas("job:c", "done")];
at(6010);
check(phase(page.screens[0]) === "light", "a row drawn again goes on where it was");
// One that does something else opens out of its light, or changes its picture where it stands.
page.screens = [canvas("job:a", "thinking"), canvas("job:b", "writing"), canvas("job:c", "done")];
at(6020);
check(phase(page.screens[0]) === "closing", "one that thinks now opens out of its light");
at(6020 + 600);
check(phase(page.screens[0]) === "open", "into its new picture");
page.screens[0] = canvas("job:a", "writing");
at(6700);
check(phase(page.screens[0]) === "open", "and one that's open changes at once");
page.screens[0] = canvas("job:a", "done");
at(6710);
check(phase(page.screens[0]) === "open", "one that finishes is ticked off");
at(6710 + 3000);
check(phase(page.screens[0]) === "light", "and then stays its light");
page.screens = [canvas("job:a", "writing", other)];
at(10000);
check(phase(page.screens[0]) === "open", "another reply's row of that name is its own");

// Nothing is drawn while the window is hidden or another view shows, and no timer runs; the timer goes with the last
// of them too.
const tick = () => [...page.timers.values()].forEach((x) => x.f());
for (const [what, on] of [["a hidden window", (x) => { page.hidden = x; }], ["another view", (x) => s.setView(x ? "network" : "chat")]]) {
  on(true); page.now += 5000;
  const before = page.screens[0].draws;
  tick();
  check(page.screens[0].draws === before && page.timers.size === 0, `${what}: nothing is drawn, and nothing wakes to see`);
  s.playScreens();
  check(page.screens[0].draws === before && page.timers.size === 0, `${what}: nor when the panel changes meanwhile`);
  on(false);
  s.playScreens();
  check(page.screens[0].draws === before + 1 && page.timers.size === 1, `${what}: it goes on when the chat is seen again`);
}
page.screens = [];
tick();
check(page.timers.size === 0, "with none left the timer ends");

// With motion turned off, one still picture that says what it is, and no timer.
page.still = true;
page.screens = [canvas("job:x", "writing", {}), canvas("job:y", "done", {})];
s.playScreens();
same([phase(page.screens[0]), phase(page.screens[1]), page.timers.size], ["open", "light", 0], "still, with motion turned off");
const [stood] = page.screens, n = stood.draws;
at(20000);
check(stood.draws === n, "and it stays still");

// The styles give a screen its size in whole blocks.
const app = read("app.css"), size = [...app.matchAll(/\.hl-screen \{ width: (\d+)px; height: (\d+)px;/g)].map((m) => [(+m[1] + 1) / W, (+m[2] + 1) / H]);
check(size.length > 0 && size.every(([x, y]) => x === y && Number.isInteger(x)), `whole blocks: ${JSON.stringify(size)}`);

console.log(`${checks - fails} of ${checks} checks passed`);
process.exit(fails ? 1 : 0);
