"use strict";

// marks.js: the 8-bit mark, one for each computer at work (the user's asks, Dec 27 and 28 2026: "take the current 3d
// animations and kinda make them like an 8bit colored version for each computer and always have the animations offset and
// different", "animate into the different icons based on the current task"). It stands where the Helpers and Computers
// panels had their small screens and lights, 14 px high, the user's pick of six sizes. A mark goes through three of the 3D
// clips' motions, shrinks to a dot that grows back as an icon for what its computer is doing (helper_now.go), and after a
// while back into the mark. No two in a panel go through the same motion at the same time: whoever begins one takes it from
// those nobody has. Whatever moves steps a whole block at a time. The motions' frames are in marks-frames.js. Loaded before
// app.js. The metal 3D logo stays what stands for Chimera itself (syncMark).
//
// On the page a mark is a canvas that says itself what it shows: data-mk its name, data-doing what its computer does,
// data-at how it stands when it does nothing (done, failed, or free), data-hue its colour, and with data-icon it's a still
// picture. playMarks draws them; markHTML writes one.

const MK_W = 16, MK_H = 14; // the grid: the mark is 12 × 10 blocks, with two more all around
const MK_X = 2, MK_Y = 2;   // where it begins in it
// A block is one number: how lit it is (0 nothing, 1 faint, 2 half, 3 the computer's colour, 4 nearly white), plus 8 for
// each part after the first (a still picture of several computers gives each part its own colour).
const MK_ABC = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_";
const mkGrid = () => new Uint8Array(MK_W * MK_H);
function mkUnpack(s) {
  const g = mkGrid();
  for (let i = 0, at = 0; i < s.length; i += 2) { const n = MK_ABC.indexOf(s[i + 1]); g.fill(MK_ABC.indexOf(s[i]), at, at + n); at += n; }
  return g;
}
for (const m of [...Object.values(MK_MOVES), MK_CUBE]) { m.packed = m.frames.split(" "); m.n = m.packed.length; m.frames = []; }
const mkFrame = (m, k) => m.frames[k] || (m.frames[k] = mkUnpack(m.packed[k]));
const MK_NAMES = Object.keys(MK_MOVES), MK_REST = mkFrame(MK_MOVES.roll, 0);

// ---------- the icons: what a computer is doing ----------
function mkPut(g, x, y, v, part = 0) {
  x += MK_X; y += MK_Y;
  if (x < 0 || y < 0 || x >= MK_W || y >= MK_H) return;
  const i = y * MK_W + x;
  if (v > (g[i] & 7)) g[i] = v + 8 * part;
}
// mkArt puts a drawing: # its colour, + nearly white, = half, - faint.
const MK_INK = { "#": 3, "+": 4, "=": 2, "-": 1 };
const mkArt = (g, art, x0 = 0, y0 = 0, part = (x) => (x < 4 ? 0 : x < 8 ? 1 : 2)) => art.forEach((row, y) => { for (let x = 0; x < row.length; x++) if (MK_INK[row[x]]) mkPut(g, x + x0, y + y0, MK_INK[row[x]], part(x, y)); });
// Its own chance, the same every time it's drawn.
const mkChance = (x, y, s = 0) => { const v = Math.sin(x * 127.1 + y * 311.7 + s * 74.7) * 43758.5453; return v - Math.floor(v); };
const MK_LINES = ["####.#####", "#######.####", "###.#####", "######.###", "#####.######", "###.####.##"];
const MK_EYE = [
  ["....####....", "..###..###..", ".##......##.", "##........##", "##........##", ".##......##.", "..###..###..", "....####...."],
  ["............", "............", "..########..", "###......###", "###......###", "..########..", "............", "............"],
  ["............", "............", "............", "############", ".##########.", "............", "............", "............"],
];
const MK_BRAIN = ["...######...", ".##.#..#.##.", "##.##.##.##.", "#.#.#.#..#.#", "##.#.##.##.#", "#.##..#.#.##", "##..#.##.##.", ".####..###..", "....######..", ".......##..."];
// Its folds are what no empty block outside it touches: the thought runs through them, its rim stays.
const MK_FOLDS = (() => {
  const lit = (x, y) => (MK_BRAIN[y] || "")[x] === "#", out = new Set(), todo = [[-1, -1]];
  while (todo.length) { const [x, y] = todo.pop(), k = `${x},${y}`; if (x < -1 || y < -1 || x > 12 || y > 10 || lit(x, y) || out.has(k)) continue; out.add(k); todo.push([x + 1, y], [x - 1, y], [x, y + 1], [x, y - 1]); }
  return MK_BRAIN.map((row, y) => [...row].map((c, x) => c === "#" && ![[1, 0], [-1, 0], [0, 1], [0, -1]].some(([a, b]) => out.has(`${x + a},${y + b}`))));
})();
const MK_FRAME = ["############", ...Array(8).fill("#..........#"), "############"];
const MK_HILLS = ["......++..", "..#...++..", ".###......", "#####..#..", "######.##.", "#########.", "==========", "--==--==--"];
const MK_BOX = [".##########.", ...Array(8).fill(".#........#."), ".##########."];
const MK_TICK = [[3, 5], [4, 6], [5, 7], [6, 6], [7, 5], [8, 4], [9, 3]];
// A wrench as a shape: the middle of its head at (0, 0), its mouth open to the right, its handle to the left. Below 0: inside.
function mkWrench(x, y) {
  const head = Math.hypot(x, y) - 3.3, mouth = Math.max(Math.abs(y) - 1.15, -.5 - x), handle = Math.hypot(Math.max(0, -8.6 - x, x), y) - 1.2;
  return Math.max(Math.min(head, handle), -mouth);
}
const MK_ICONS = {
  // Lines of text, the last one being typed; the page moves up when it's full.
  writing: { n: 36, ms: 74, still: 8, draw(g, k, seed) {
    const at = Math.floor(k / 12), f = k % 12, up = f === 11 ? 2 : 0;
    for (let r = 0; r < 4; r++) {
      const i = (at + r + seed) % MK_LINES.length, s = MK_LINES[i], typed = r < 3 ? s.length : Math.min(s.length, Math.ceil((f + 1) / 10 * s.length));
      for (const y of [0, 1]) {
        for (let x = 0; x < typed; x++) if (s[x] === "#") mkPut(g, x, 3 * r + y - up, 3, i % 3);
        if (r === 3) for (const x of [0, 1]) mkPut(g, Math.min(typed, 10) + x, 9 + y - up, 4, i % 3);
      }
    }
  } },
  // An eye that goes along two lines, and blinks.
  reading: { n: 28, ms: 84, still: 5, draw(g, k) {
    const lid = k < 23 ? 0 : [1, 2, 2, 1, 0][k - 23], at = k < 11 ? k : k < 22 ? k - 11 : 5, dx = Math.round((at - 5) * .34);
    mkArt(g, MK_EYE[lid], 0, 1);
    if (!lid) mkArt(g, [".++.", "++++", "++++", ".++."], 4 + dx, 3, () => 1);
    if (lid === 1) mkArt(g, ["++++", "++++"], 4, 4, () => 1);
  } },
  // A brain: a thought runs through its folds and lights them, and back.
  thinking: { n: 40, ms: 84, still: 15, draw(g, k) {
    const back = k >= 20, at = (back ? 39 - k : k) * .8 - 1.4;
    MK_BRAIN.forEach((row, y) => { for (let x = 0; x < 12; x++) {
      if (row[x] !== "#") continue;
      const d = x + Math.sin(y * 1.2) - at;
      mkPut(g, x, y, !MK_FOLDS[y][x] ? 3 : Math.abs(d) < 1.1 ? 4 : d < 0 ? 3 : 2, x < 4 ? 0 : x < 8 ? 1 : 2);
    } });
  } },
  // A picture coming out of noise.
  drawing: { n: 34, ms: 82, still: 30, draw(g, k) {
    const t = Math.min(1, k / 22);
    mkArt(g, MK_FRAME);
    for (let y = 0; y < 8; y++) for (let x = 0; x < 10; x++) {
      if (mkChance(x, y) < t) { const v = MK_INK[MK_HILLS[y][x]]; if (v) mkPut(g, x + 1, y + 1, v, v === 4 ? 2 : y < 6 ? 0 : 1); }
      else mkPut(g, x + 1, y + 1, Math.floor(mkChance(x, y, 1 + (k >> 1)) * 3.4), x % 3);
    }
  } },
  // A cube turning.
  modeling: { n: 36, ms: 90, still: 7, cube: true },
  // A box ticked off.
  checking: { n: 26, ms: 84, still: 14, draw(g, k) {
    mkArt(g, MK_BOX, 0, 0, (x) => (x < 6 ? 0 : 2));
    MK_TICK.slice(0, Math.max(0, k - 3)).forEach(([x, y]) => { for (const dy of [0, -1]) mkPut(g, x, y + dy, k % 4 < 2 && k > 16 ? 3 : 4, 1); });
  } },
  // A wrench at work.
  fixing: { n: 20, ms: 86, still: 0, draw(g, k) {
    const a = -.72 + .34 * Math.sin(k / 20 * 2 * Math.PI), c = Math.cos(a), s = Math.sin(a);
    for (let y = -2; y < 12; y++) for (let x = -2; x < 14; x++) {
      let in_ = 0;
      for (const oy of [.17, .5, .83]) for (const ox of [.17, .5, .83]) { const px = x + ox - 8.4, py = y + oy - 2.7; if (mkWrench(px * c + py * s, py * c - px * s) <= 0) in_++; }
      if (in_ >= 5) mkPut(g, x, y, Math.hypot(x - 8.4, y - 2.7) < 3.4 && x + y < 10 ? 4 : 3, x > 6 ? 2 : x > 3 ? 1 : 0);
    }
  } },
  // A magnifying glass that goes along a line.
  searching: { n: 28, ms: 84, still: 5, draw(g, k) {
    const cx = Math.round(5.5 - 2 * Math.cos(k / 28 * 2 * Math.PI)), cy = 4;
    [1, 4, 7].forEach((y, r) => { const s = MK_LINES[r + 1]; for (let x = 0; x < s.length; x++) if (s[x] === "#") mkPut(g, x, y, 1, 1); });
    for (let y = -4; y < 9; y++) for (let x = -4; x < 9; x++) {
      const X = cx + x + MK_X, Y = cy + y + MK_Y, d = Math.hypot(x, y), along = (x + y) / Math.SQRT2, off = Math.abs(x - y) / Math.SQRT2;
      if (X < 0 || X >= MK_W || Y < 0 || Y >= MK_H) continue;
      const i = Y * MK_W + X;
      if ((d < 4 && d > 2.6) || (along > 3.4 && along < 7.6 && off < 1.1)) g[i] = 3 + 8 * (x + y < 0 ? 0 : 2);
      else if (d <= 2.6) g[i] = y === 0 && g[i] ? 4 + 8 : 0;
    }
  } },
  // A page that runs.
  trying: { n: 30, ms: 84, still: 12, draw(g, k) {
    mkArt(g, MK_FRAME);
    if (k > 1) mkArt(g, ["##...", "####.", "#####", "####.", "##..."].map((r) => (k < 5 ? r.replace(/#/g, "+") : r)), 4, 1, () => 1);
    for (let x = 0; x < 8; x++) mkPut(g, 2 + x, 7, x < Math.ceil(k / 28 * 8) ? 4 : 1, 2);
  } },
};
const MK_DONE = ["..........##", ".........###", "........###.", ".......###..", "##....###...", "###..###....", ".######.....", "..####......", "...##......."];
const MK_FAILED = [".##......##.", ".###....###.", "..###..###..", "...######...", "....####....", "....####....", "...######...", "..###..###..", ".###....###.", ".##......##."];
const MK_ASKED = [".##########.", "############", "##.......###", "############", "##.....#####", "############", ".##########.", "...###......", "...##.......", "...#........"];
const MK_BACK = ["...##.......", "..##........", ".#########..", "##########..", ".##.....###.", "..##.....##.", "...#.....##.", "........###.", "...#######..", "...#####...."];
const mkOf = (art, y0) => { const g = mkGrid(); mkArt(g, art, 0, y0); return g; };
const MK_STILL = { done: mkOf(MK_DONE, 0), failed: mkOf(MK_FAILED, 0), rest: MK_REST, asked: mkOf(MK_ASKED, 0), back: mkOf(MK_BACK, 0) };
// mkIcon is a frame of an icon. seed: another text for another computer.
const mkDrawn = new Map();
function mkIcon(doing, k, seed = 0) {
  const d = MK_ICONS[doing];
  if (d.cube) return mkFrame(MK_CUBE, k % MK_CUBE.n);
  const id = doing + (k % d.n) + (doing === "writing" ? "/" + seed % MK_LINES.length : "");
  if (!mkDrawn.has(id)) { const g = mkGrid(); d.draw(g, k % d.n, seed); mkDrawn.set(id, g); }
  return mkDrawn.get(id);
}
const mkIconStill = (doing) => MK_STILL[doing] || mkIcon(doing, MK_ICONS[doing].still);

// ---------- a computer: in a line that's minimized, where its name doesn't stand (the user's ask, Dec 28 2026) ----------
// A laptop or a desktop, as the app's icons are, and on its screen, small, what it's doing. Free: its screen is off.
const MK_LAPTOP = [".##########.", ...Array(5).fill(".#........#."), ".##########.", "............", "############", "############"];
const MK_DESKTOP = ["############", ...Array(5).fill("#..........#"), "############", ".....##.....", "...######...", "...######..."];
const MK_SCREEN = { n: 24, ms: 96 };
// A screen is wide × 5 blocks, k of 24 its moment. Each task's picture, put with p(x, y, how lit).
const MK_ON = {
  writing(p, wide, k) { const a = wide - 1, b = wide - 4, t = Math.min(k, a + b + 2); for (const [y, long, from] of [[1, a, 0], [3, b, a + 1]]) for (let x = 0; x < long && x < t - from; x++) p(x, y, x === t - from - 1 ? 4 : 3); if (t > a + b + 1 && k % 4 < 2) p(b, 3, 4); },
  reading(p, wide, k) { const at = Math.floor(k / 4) % 6; [wide, wide - 2, wide - 1].forEach((long, i) => { for (let x = 0; x < long; x++) p(x, 2 * i, at === i || at === i + 3 ? 4 : 2); }); },
  thinking(p, wide, k) { const on = Math.floor(k / 3) % 4, x0 = (wide - 8) / 2; for (let i = 0; i < 3; i++) for (const x of [0, 1]) p(x0 + 3 * i + x, 2, on === i ? 4 : 2); },
  drawing(p, wide, k) { const t = Math.min(1, k / 15); for (let y = 0; y < 5; y++) for (let x = 0; x < wide; x++) { const hill = y > 1 + Math.abs(x - 2.5) * .9 || y === 4, sun = y < 2 && x > wide - 4 && x < wide - 1; p(x, y, mkChance(x, y, 3) < t ? (sun ? 4 : hill ? 3 : 0) : Math.floor(mkChance(x, y, 5 + (k >> 1)) * 3.6)); } },
  modeling(p, wide, k) { const left = 4 - Math.floor(k / 2) % 4, x0 = wide / 2 - 2; for (let y = 0; y < 4; y++) for (let x = 0; x < 4; x++) p(x0 + x, y, y === 0 ? 4 : x < left ? 3 : 2); },
  trying(p, wide, k) { ["#.", "##", "#."].forEach((r, y) => [...r].forEach((c, x) => { if (c === "#") p(wide / 2 - 1 + x, y, 3); })); for (let x = 0; x < wide; x++) p(x, 4, x < k / 22 * wide ? 4 : 1); },
};
MK_ON.fixing = MK_ON.writing; MK_ON.searching = MK_ON.checking = MK_ON.reading;
function mkComputer(kind, doing, k) {
  const id = `${kind}/${doing}/${doing ? k % MK_SCREEN.n : 0}`;
  if (!mkDrawn.has(id)) {
    const g = mkGrid(), wide = kind === "laptop" ? 8 : 10, x0 = kind === "laptop" ? 2 : 1;
    mkArt(g, kind === "laptop" ? MK_LAPTOP : MK_DESKTOP);
    if (doing) (MK_ON[doing] || MK_ON.writing)((x, y, v) => { if (v) mkPut(g, x0 + x, 1 + y, v); }, wide, k % MK_SCREEN.n);
    mkDrawn.set(id, g);
  }
  return mkDrawn.get(id);
}

// ---------- from one picture to another: it shrinks to a dot, and the next one grows out of it ----------
const MK_DOWN = [.88, .74, .58, .42, .26, .14], MK_UP = [.14, .3, .48, .66, .84, 1.1], MK_STEP = 50; // how large, frame by frame, and how long a frame stays
// mkSized is a picture s times as large, about its middle: smaller, every block moves nearer to it, the brightest on top
// where they meet (as a screen closes, screens.js); larger, blocks double.
function mkSized(g, s) {
  const out = mkGrid(), cx = MK_X + 6, cy = MK_Y + 5, to = (v, c, k) => Math.floor(c + (v + .5 - c) * k);
  if (s > 1) {
    for (let y = 0; y < MK_H; y++) for (let x = 0; x < MK_W; x++) { const X = to(x, cx, 1 / s), Y = to(y, cy, 1 / s); out[y * MK_W + x] = g[Y * MK_W + X] || 0; }
    return out;
  }
  for (let y = 0; y < MK_H; y++) for (let x = 0; x < MK_W; x++) {
    const v = g[y * MK_W + x], i = to(y, cy, s) * MK_W + to(x, cx, s);
    if ((v & 7) > (out[i] & 7)) out[i] = v;
  }
  return out;
}
const MK_DOT = (() => { const g = mkGrid(); for (const y of [4, 5]) for (const x of [5, 6]) mkPut(g, x, y, 4, x < 6 ? 0 : 2); return g; })();
const mkChange = (a, b) => { const frames = [...MK_DOWN.map((s) => mkSized(a, s)), MK_DOT, ...MK_UP.map((s) => mkSized(b, s)), b]; return { frames, n: frames.length }; };

// ---------- who shows what ----------
// Each computer that's at work, by its name: what it's doing, and where it is in its round, which goes: the mark, through
// three motions, each another; a change; the icon for what it's doing; a change back. In a line that's minimized (kind:
// laptop or computer) it's the computer itself in place of that icon, and what it's doing is on its screen.
const MK_MOTIONS = 3, MK_ICON_MS = 7000, MK_APART = 260; // how long the mark stays, in motions, and its icon; how far apart two of them change
let mkCount = 0;
const mkWho = new Map();
const MK_BEAT = [1, 1.13, .93, 1.07, .88, 1.18, .97, 1.1]; // no two keep the same beat
const mkStillness = () => !!(window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches);
// mkSet says what a computer is at: doing "" when it's free, or through (at: done or failed).
function mkSet(key, { doing = "", hues, at = "", pool = "", kind = "" }, now = performance.now()) {
  let w = mkWho.get(key);
  if (!w) { w = { key, i: mkCount++, had: new Map(), stage: "still", home: mkHome(kind, at), at, since: now, pool, kind, left: MK_MOTIONS, early: 0, new: true }; w.grid = w.home; mkWho.set(key, w); }
  if (hues && hues.join() !== (w.hues || []).join()) { w.hues = hues; w.inks = null; }
  if (w.at !== at) { // it's through, or begins again
    w.at = at; w.home = mkHome(kind, at);
    if (!doing && !w.doing && w.stage === "still") mkGo(w, "home", now);
  }
  if (w.doing === doing) { w.due = 0; return w; }
  // What several computers do comes to the page at once: each takes it up a little after the one before.
  if (!w.new) { if (!w.due) w.due = now + (w.i % 5) * MK_APART; if (now < w.due) return w; w.due = 0; }
  const was = w.doing;
  w.doing = doing;
  if (!doing) mkGo(w, w.grid === w.home ? "still" : "home", now);
  else if (!was) { // it shows what it's at first; those that begin together begin at different places in their rounds
    w.left = MK_MOTIONS;
    if (w.new && w.i % 2) { mkGo(w, "move", now); w.since -= (w.i * .37 % .8) * w.m.n * w.m.ms * w.beat; } else mkGo(w, "in", now);
    if (w.new) w.early = (w.i * .29) % 1;
    w.new = false;
  } else if (w.stage === "icon" && kind) w.shows = doing; // it's at something else: only its screen changes
  else if (w.stage === "icon") mkGo(w, "in", now); // from one icon straight into the next
  else w.soon = true; // or as soon as the mark's motion is over
  return w;
}
const mkHome = (kind, at) => (kind ? mkComputer(kind, "") : MK_STILL[at] || MK_REST);
function mkGo(w, stage, now) {
  w.stage = stage; w.since = now; w.beat = MK_BEAT[w.i % MK_BEAT.length];
  if (stage === "move") {
    const every = MK_NAMES.map((n) => MK_MOVES[n]).filter((m) => m !== w.m);
    const busy = new Set([...mkWho.values()].filter((o) => o !== w && o.pool === w.pool && o.stage === "move" && !(now - o.seen > 1000)).map((o) => o.m));
    let from = every.filter((m) => !busy.has(m));
    if (!from.length) from = every; // more computers than motions
    const order = (m) => (MK_NAMES.findIndex((n) => MK_MOVES[n] === m) + 8 - (w.i * 3) % 8) % 8; // each begins its own way round
    w.m = from.sort((a, b) => (w.had.get(a) || 0) - (w.had.get(b) || 0) || order(a) - order(b))[0];
    w.had.set(w.m, now);
  } else if (stage === "in") { w.shows = w.doing; w.soon = false; w.change = mkChange(w.grid, mkFace(w, 0)); }
  else if (stage === "out" || stage === "home") w.change = mkChange(w.grid, stage === "out" ? MK_REST : w.home);
}
// mkFace is what stands for what a computer is doing: an icon, or the computer itself with that on its screen.
const mkFace = (w, k) => (w.kind ? mkComputer(w.kind, w.shows, k) : mkIcon(w.shows, k, w.i));
// mkLook is what a computer's mark shows now.
function mkLook(w, now) {
  const t = now - w.since;
  if (mkStillness()) return !w.doing ? w.home : w.kind ? mkComputer(w.kind, w.doing, 15) : mkIconStill(w.doing);
  switch (w.stage) {
    case "move": {
      const k = Math.floor(t / (w.m.ms * w.beat));
      if (k < w.m.n) return mkFrame(w.m, k);
      mkGo(w, --w.left > 0 && !w.soon ? "rest" : "in", now);
      return MK_REST;
    }
    case "in": case "out": case "home": {
      const k = Math.floor(t / MK_STEP), was = w.stage;
      if (k < w.change.n) return w.change.frames[k];
      w.grid = w.change.frames[w.change.n - 1];
      if (was === "out") w.left = MK_MOTIONS;
      mkGo(w, was === "in" ? (w.shows === w.doing ? "icon" : "in") : was === "out" ? "rest" : "still", now);
      return w.grid;
    }
    case "icon": {
      const d = w.kind ? MK_SCREEN : MK_ICONS[w.shows], k = Math.floor(t / (d.ms * w.beat)), long = Math.max(1, Math.round((1 - .5 * w.early) * MK_ICON_MS / d.ms / d.n)) * d.n;
      if (k < long) return mkFace(w, k);
      w.early = 0; // only the first one, so that they don't all change together
      w.grid = mkFace(w, long - 1);
      mkGo(w, "out", now);
      return w.grid;
    }
    case "rest":
      if (t > 180 + 130 * (w.i % 4)) mkGo(w, w.soon ? "in" : "move", now);
      return MK_REST;
  }
  return w.home;
}

// ---------- on the page ----------
// All are one size: MK_PX is how many pixels a block takes: 14 px a mark (the user's pick of six sizes, Dec 28 2026).
// A block here and there is a pixel wider: whole ones stay sharp.
const MK_PX = 14 / 12, MK_GREY = "#8f969d", MK_BRICK = "#dc7462";
const mkRgb = (hex) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
const mkMix = (c, d, a) => `rgb(${c.map((v, i) => Math.round(v + (d[i] - v) * a)).join(",")})`;
const MK_GROUND = [21, 24, 26];
// mkInks is a colour's four shades, on the page's dark ground.
const mkInks = (hex) => { const c = mkRgb(hex); return [null, mkMix(MK_GROUND, c, .28), mkMix(MK_GROUND, c, .58), mkMix(c, c, 0), mkMix(c, [255, 255, 255], .82)]; };

// markHTML is a computer's mark as a panel's row has it: moving while its reply is being written (live), else a still
// picture of how it ended. key: its name in the panel. st: running, waiting, done, failed or ended. still: another picture.
function markHTML(key, st, hue, doing, live, { still = "", kind = "", pool = "" } = {}) {
  const at = { done: "done", failed: "failed" }[st] || "", ink = st === "failed" ? MK_BRICK : hue || MK_GREY, cv = (d) => `<canvas class="mk"${d} aria-hidden="true"></canvas>`;
  if (!live) return cv(` data-icon="${still || at || "rest"}" data-hue="${ink}"`);
  return cv(` data-mk="${esc(key)}" data-doing="${st === "running" ? (MK_ICONS[doing] ? doing : "reading") : ""}" data-at="${still ? "" : at}" data-hue="${ink}"${kind ? ` data-kind="${kind}"` : ""}${pool ? ` data-pool="${esc(pool)}"` : ""}`);
}

function mkDraw(cv, g, inks) {
  const dpr = window.devicePixelRatio || 1, cell = MK_PX * dpr, at = (i) => Math.round(i * cell), w = at(MK_W), h = at(MK_H), c = cv.getContext("2d");
  if (cv.width !== w || cv.height !== h || !cv.style.width) {
    const css = (v) => `${v / dpr}px`;
    cv.width = w; cv.height = h;
    Object.assign(cv.style, { width: css(w), height: css(h), margin: css(-at(MK_X)) }); // its two empty blocks all around lie over what's beside it
  } else c.clearRect(0, 0, w, h);
  g.forEach((v, i) => {
    if (!(v & 7)) return;
    const x = i % MK_W, y = Math.floor(i / MK_W);
    c.fillStyle = inks[((v >> 3) & 3) % inks.length][v & 7];
    c.fillRect(at(x), at(y), at(x + 1) - at(x), at(y + 1) - at(y));
  });
}

// A computer has one mark in each message: a panel that's drawn again goes on where it was.
let mkBoxes = 0, mkTimer = 0;
const mkBoxOf = (cv) => { const box = cv.closest(".msg") || document.body; if (!box._mk) box._mk = ++mkBoxes; return box._mk; };
// drawStills draws those that stand still, each once: out of sight too, since nothing comes by later to do it.
function drawStills() {
  const dpr = window.devicePixelRatio || 1;
  for (const cv of document.querySelectorAll("canvas.mk")) {
    const d = cv.dataset, id = d.icon && `${d.icon} ${d.hue} ${dpr}`;
    if (id && cv._mark !== id) { cv._mark = id; mkDraw(cv, mkIconStill(d.icon), d.hue.split(",").map(mkInks)); }
  }
}
// drawMarks draws every mark on the page whose picture has changed, and says how many are moving.
function drawMarks(now = performance.now()) {
  const dpr = window.devicePixelRatio || 1, shown = [];
  let moving = 0;
  drawStills();
  for (const cv of document.querySelectorAll("canvas.mk")) {
    const d = cv.dataset;
    if (d.mk && !d.icon && cv.offsetParent) { // only what's in sight goes on, and has a motion to itself
      const box = mkBoxOf(cv), w = mkSet(`${box}/${d.mk}`, { doing: d.doing, at: d.at, hues: [d.hue], kind: d.kind, pool: `${box}/${d.pool || ""}` }, now);
      shown.push([cv, w]);
    }
  }
  for (const w of new Set(shown.map(([, w]) => w))) {
    if (now - w.seen > 1000) w.since = Math.min(now, w.since + now - w.seen); // it goes on where it was, or begins now with something new
    w.seen = now;
    w.grid = mkLook(w, now);
    if (!w.inks) w.inks = w.hues.map(mkInks);
    if (w.stage !== "still") moving++;
  }
  for (const [cv, w] of shown) {
    if (cv._grid === w.grid && cv._inks === w.inks && cv._mark === dpr) continue;
    cv._grid = w.grid; cv._inks = w.inks; cv._mark = dpr;
    mkDraw(cv, w.grid, w.inks);
  }
  for (const [key, w] of mkWho) if (now - (w.seen || w.since) > 60000) mkWho.delete(key); // its message is gone
  return moving;
}

// playMarks draws the marks at once and keeps the page's going while any of them moves and the chat can be seen. The page
// calls it as a panel is drawn, and as the chat is seen again. With reduced motion each stands still as its task's icon.
// again: the page was out of sight. WebKit may let go of what a canvas held then, so each is drawn anew (on Dec 28 2026 the
// marks of a finished run were missing in the user's Mac window, with everything around them there).
const mkInSight = () => !document.hidden && (typeof view === "undefined" || view === "chat");
function playMarks(again = false) {
  if (again) for (const cv of document.querySelectorAll("canvas.mk")) cv._mark = cv._grid = undefined;
  if (!mkInSight()) { drawStills(); return; }
  if (!drawMarks() || mkTimer || mkStillness()) return;
  mkTimer = setInterval(() => {
    if (!mkInSight() || !drawMarks()) { clearInterval(mkTimer); mkTimer = 0; }
  }, 50);
}
