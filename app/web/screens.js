// screens.js: the small screens in a chat's Helpers panel (the user's ask, Dec 21 2026), 25 × 11 blocks. Each
// plays what its helper is doing a few times, shrinks into the helper's 3 × 3 status light (pixels.css), lets
// that go round a few times, and opens again. Whatever moves steps a whole block at a time. What a helper does
// comes from Chimera as it changes (helper_now.go). Loaded before app.js.

const SCR_W = 25, SCR_H = 11; // both odd, so the light sits in the very middle
const SCR_N = 16; // the frames of a picture's round, 100 ms each
// How lit a block is: 0 unlit, 1 faint, 2 half, 3 its helper's colour, 4 white; 5 and 6 are the light's own.
const SCR_LIT = [0, .24, .5, 1, 1, .4, .3];

// ---------- the pictures: each draws its frame k on a grid ----------
const scrGrid = () => new Uint8Array(SCR_W * SCR_H);
const scrPut = (g, x, y, v) => { if (x >= 0 && x < SCR_W && y >= 0 && y < SCR_H && v > g[y * SCR_W + x]) g[y * SCR_W + x] = v; };
const SCR_LINES = ["#### ###### ### #####", "## ##### #### ###### ##", "###### ### ####", "### #### ## ##### ####",
  "##### ## ###### ### ###", "#### ### #####", "## ###### ### #### ####", "##### #### ## ######"];
const SCR_PAGES = ["#### ###### ### ####", "### ##### ####", "###### ## #### ###", "## #### ######", "##### ### ## #####", "#### ######",
  "### ## ##### ####", "###### ####", "## ##### ### ######", "#### ### ####", "##### ######", "### #### ## ###"];
// A picture's own noise: the same every time it's drawn.
const SCR_NOISE = (() => { let s = 7; return Array.from({ length: SCR_W * SCR_H }, () => (s = (s * 16807) % 2147483647) / 2147483647); })();

const SCR_DRAW = {
  // Lines of text, the last one being typed; the page moves up a line when it's full.
  writing(g, k) {
    const on = Math.floor(k / SCR_N), rows = (SCR_H + 1) / 2;
    for (let r = 0; r < rows; r++) {
      const s = SCR_LINES[(on + r) % SCR_LINES.length], typed = r < rows - 1 ? s.length : Math.ceil(((k % SCR_N) + 1) / SCR_N * s.length);
      for (let x = 0; x < typed; x++) if (s[x] === "#") scrPut(g, x, 2 * r, r < rows - 1 ? 2 : 3);
      if (r === rows - 1) scrPut(g, typed, 2 * r, 4);
    }
  },
  // A page of lines with a bright row going down it; what it has read stays lit, with a mark beside some of it.
  reading(g, k) {
    const at = Math.floor((k % SCR_N) / SCR_N * SCR_H), page = Math.floor(k / SCR_N) * 6;
    for (let y = 0; y < SCR_H; y += 2) {
      const s = SCR_PAGES[(page + y / 2) % SCR_PAGES.length];
      for (let x = 0; x < s.length; x++) if (s[x] === "#") scrPut(g, x, y, y === at || y === at - 1 ? 4 : y < at ? 2 : 1);
      if (y % 4 === 2 && y <= at) { scrPut(g, SCR_W - 2, y, 3); scrPut(g, SCR_W - 1, y, 3); }
    }
  },
  // A row of columns that rise and fall.
  thinking(g, k) {
    for (let x = 0; x < SCR_W; x++) {
      const a = .5 + .32 * Math.sin(x * .55 + 2 * Math.PI * k / SCR_N) + .18 * Math.sin(x * .21 - 4 * Math.PI * k / SCR_N), t = Math.max(1, Math.round(a * SCR_H));
      for (let j = 0; j < t; j++) scrPut(g, x, SCR_H - 1 - j, j === t - 1 ? 4 : j > t - 4 ? 3 : 2);
    }
  },
  // A picture coming out of noise: a sun, hills, water.
  drawing(g, k) {
    const t = Math.min(1, (k % SCR_N) / (SCR_N * 2 / 3));
    for (let y = 0; y < SCR_H; y++) for (let x = 0; x < SCR_W; x++) {
      const u = x / (SCR_W - 1), v = y / (SCR_H - 1), hill = .58 - .22 * Math.exp(-(((u - .3) / .16) ** 2)) - .3 * Math.exp(-(((u - .66) / .2) ** 2));
      const sun = Math.hypot((u - .82) * SCR_W / SCR_H, v - .24) < .17;
      const is = sun ? 1 : v > hill && v < .78 ? .62 : v <= hill ? 0 : y % 2 === 0 && (x + y / 2) % 3 ? .42 : .12;
      const q = is * t + SCR_NOISE[y * SCR_W + x] * .8 * (1 - t);
      scrPut(g, x, y, q > .8 ? 3 : q > .5 ? 2 : q > .3 ? 1 : 0);
    }
  },
  // A wire box turning: a 3D shape being made. A quarter turn looks like where it began.
  modeling(g, k) {
    const s = SCR_H / 2, t = (k % SCR_N) / SCR_N * Math.PI / 2, tilt = .5, p = [];
    for (let i = 0; i < 8; i++) {
      const [x, y, z] = [i & 4 ? 1 : -1, i & 2 ? 1 : -1, i & 1 ? 1 : -1];
      const X = x * Math.cos(t) - z * Math.sin(t), Z = x * Math.sin(t) + z * Math.cos(t);
      p.push([(SCR_W - 1) / 2 + X * s * .74, (SCR_H - 1) / 2 + (y * Math.cos(tilt) - Z * Math.sin(tilt)) * s * .66, y * Math.sin(tilt) + Z * Math.cos(tilt)]);
    }
    for (let a = 0; a < 8; a++) for (const bit of [1, 2, 4]) {
      if (a & bit) continue;
      const [P, Q] = [p[a], p[a | bit]], back = P[2] + Q[2] < -.35, n = Math.max(1, Math.round(Math.max(Math.abs(P[0] - Q[0]), Math.abs(P[1] - Q[1]))));
      for (let i = 0; i <= n; i++) scrPut(g, Math.round(P[0] + (Q[0] - P[0]) * i / n), Math.round(P[1] + (Q[1] - P[1]) * i / n), back ? 2 : 3);
    }
    for (const [x, y, z] of p) if (z > .6) scrPut(g, Math.round(x), Math.round(y), 4);
  },
  // Three blocks, one lit in turn.
  waiting(g, k) {
    for (let i = 0; i < 3; i++) for (let j = 0; j < 4; j++) scrPut(g, 8 + 3 * i + (j & 1), 5 + (j >> 1), Math.floor(k / 2) % 4 === i ? 3 : 1);
  },
  done(g, k) { [3, 4, 5, 4, 3, 2, 1].slice(0, k + 1).forEach((y, x) => { scrPut(g, 9 + x, y + 1, 3); scrPut(g, 9 + x, y + 2, 3); }); },
  failed(g, k) { for (let i = 0; i < 7 && i <= k; i++) { scrPut(g, 9 + i, 2 + i, 3); scrPut(g, 15 - i, 2 + i, 3); } },
};
const scrPicture = (doing, k) => { const g = scrGrid(); SCR_DRAW[doing](g, k); return g; };

// ---------- the light: pixels.css's 3 × 3, frame by frame ----------
// What's lit in the middle, at the sides and at the corners, and how long a frame stays.
const SCR_LIGHTS = {
  busy: { ms: 250, frames: [[3, 6, 6], [2, 3, 6], [6, 2, 3], [6, 6, 2]] },
  wait: { ms: 300, frames: [[3, 5, 5], [3, 5, 5], [0, 5, 5], [0, 5, 5]] },
  on: { ms: 0, frames: [[3, 3, 3]] },
  err: { ms: 0, frames: [[3, 1, 3]] },
};
const scrLightOf = (doing) => SCR_LIGHTS[{ waiting: "wait", done: "on", failed: "err" }[doing] || "busy"];
function scrLight(doing, i) {
  const g = scrGrid(), f = scrLightOf(doing).frames[i], cx = (SCR_W - 1) / 2, cy = (SCR_H - 1) / 2;
  for (let y = -1; y <= 1; y++) for (let x = -1; x <= 1; x++) scrPut(g, cx + x, cy + y, f[Math.abs(x) + Math.abs(y)]);
  return g;
}

// ---------- between the two: the whole screen closes in on its middle ----------
const SCR_SIZES = [[SCR_W, SCR_H], [21, 11], [17, 9], [13, 9], [9, 7], [7, 5], [5, 5], [3, 3]];
// scrShrink is a picture s steps in: every lit block nearer the middle, the brightest on top where they meet.
function scrShrink(g, s) {
  const [w, h] = SCR_SIZES[s], out = scrGrid(), cx = (SCR_W - 1) / 2, cy = (SCR_H - 1) / 2;
  const to = (v, c, n, all) => c + Math.round((v - c) * (n - 1) / (all - 1));
  for (let y = 0; y < SCR_H; y++) for (let x = 0; x < SCR_W; x++) if (g[y * SCR_W + x]) scrPut(out, to(x, cx, w, SCR_W), to(y, cy, h, SCR_H), g[y * SCR_W + x]);
  return out;
}

// ---------- what shows when ----------
const SCR_LOOPS = 3, SCR_LIGHT_LOOPS = 4, SCR_STEP_MS = 70; // the picture's rounds, the light's, and a step between them
const SCR_PLAY = { waiting: { n: 8, ms: 250 } };
const scrPlay = (doing) => SCR_PLAY[doing] || { n: SCR_N, ms: 100 };
const SCR_SHUT = (SCR_SIZES.length - 1) * SCR_STEP_MS;

// scrAt says what a screen shows ms after it opened: a frame of its picture (k), s steps shrunk, or a frame of
// its light (i). What's done, or failed, is drawn once and then stays a light.
function scrAt(doing, ms) {
  const step = (t) => Math.min(SCR_SIZES.length - 1, 1 + Math.floor(t / SCR_STEP_MS));
  if (doing === "done" || doing === "failed") {
    const t = ms - 2400;
    return t < 0 ? { k: Math.min(6, Math.floor(ms / 80)), s: 0 } : t < SCR_SHUT ? { k: 6, s: step(t) } : { i: 0 };
  }
  const { n, ms: each } = scrPlay(doing), light = scrLightOf(doing), open = SCR_LOOPS * n * each, lit = SCR_LIGHT_LOOPS * light.frames.length * light.ms;
  const round = open + SCR_SHUT + lit + SCR_SHUT, c = Math.floor(ms / round), first = c * SCR_LOOPS * n;
  let t = ms - c * round;
  if (t < open) return { k: first + Math.floor(t / each), s: 0 };
  if ((t -= open) < SCR_SHUT) return { k: first + SCR_LOOPS * n - 1, s: step(t) };
  if ((t -= SCR_SHUT) < lit) return { i: Math.floor(t / light.ms) % light.frames.length };
  return { k: first + SCR_LOOPS * n, s: SCR_SIZES.length - step(t - lit) };
}
// How far into its round a screen begins that opens out of its light.
const scrOpening = (doing) => (doing === "done" || doing === "failed" ? 0 : (({ n, ms }, l) => SCR_LOOPS * n * ms + SCR_SHUT + SCR_LIGHT_LOOPS * l.frames.length * l.ms)(scrPlay(doing), scrLightOf(doing)));
// With reduced motion, the frame that says most.
const SCR_STILL = { writing: { k: 13, s: 0 }, reading: { k: 9, s: 0 }, thinking: { k: 4, s: 0 }, drawing: { k: 15, s: 0 }, modeling: { k: 5, s: 0 }, waiting: { k: 2, s: 0 }, done: { i: 0 }, failed: { i: 0 } };

function scrCells(doing, at) {
  if (at.i !== undefined) return { grid: scrLight(doing, at.i), size: SCR_SIZES[SCR_SIZES.length - 1] };
  const g = scrPicture(doing, at.k);
  return { grid: at.s ? scrShrink(g, at.s) : g, size: SCR_SIZES[at.s] };
}

// ---------- on the page ----------
// Where each panel's rows are in their rounds, by row, so a panel that's drawn again goes on where it was.
const scrRows = new WeakMap();
let scrTimer = 0;
const scrStill = () => !!(window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches);

// drawScreens draws every screen on the page whose frame has changed, and says how many there are.
function drawScreens(now = performance.now()) {
  const all = document.querySelectorAll("canvas.hl-screen"), still = scrStill();
  all.forEach((cv, i) => {
    const box = cv.closest(".helpers"), key = cv.dataset.row, doing = cv.dataset.doing;
    if (!scrRows.has(box)) scrRows.set(box, new Map());
    const rows = scrRows.get(box), was = rows.get(key);
    if (!was || was.doing !== doing) {
      const at = was && scrAt(was.doing, now - was.since), over = doing === "done" || doing === "failed";
      // New to this window: over already, it's a light; else rows that begin together shrink one after another.
      // One that does something else now opens out of its light, if that's where it was.
      let into = was ? 0 : over ? 1e9 : (i % SCR_LOOPS) * scrPlay(doing).n * scrPlay(doing).ms;
      if (at && !over && (at.i !== undefined || at.s > SCR_SIZES.length / 2)) into = scrOpening(doing);
      rows.set(key, { doing, since: now - into });
    }
    const at = still ? SCR_STILL[doing] : scrAt(doing, now - rows.get(key).since);
    const id = [doing, at.i, at.k, at.s, cv.clientWidth].join();
    if (cv._drawn !== id && cv.clientWidth) { cv._drawn = id; scrDraw(cv, scrCells(doing, at)); }
  });
  return all.length;
}

function scrDraw(cv, { grid, size: [w, h] }) {
  const cell = Math.round((cv.clientWidth + 1) / SCR_W), dpr = window.devicePixelRatio || 1, px = (v) => Math.round(v * dpr);
  cv.width = px(SCR_W * cell - 1); cv.height = px(SCR_H * cell - 1);
  const c = cv.getContext("2d"), colour = getComputedStyle(cv).color;
  for (let y = 0; y < SCR_H; y++) for (let x = 0; x < SCR_W; x++) {
    const v = grid[y * SCR_W + x], inside = Math.abs(x - (SCR_W - 1) / 2) <= w / 2 && Math.abs(y - (SCR_H - 1) / 2) <= h / 2;
    if (!v && !(inside && w > 3)) continue; // unlit blocks show while the screen is open around them
    c.globalAlpha = v ? SCR_LIT[v] : 1;
    c.fillStyle = v === 4 ? "#fff" : v ? colour : "#2c3136";
    c.fillRect(px(x * cell), px(y * cell), px(x * cell + cell - 1) - px(x * cell), px(y * cell + cell - 1) - px(y * cell));
  }
}

// playScreens draws a panel's screens at once and keeps the page's going while there are any and the chat can be
// seen. app.js calls it as a panel is drawn, and as the chat is seen again.
const scrSeen = () => !document.hidden && (typeof view === "undefined" || view === "chat");
function playScreens() {
  if (!scrSeen() || !drawScreens() || scrTimer || scrStill()) return;
  scrTimer = setInterval(() => {
    if (!scrSeen() || !drawScreens()) { clearInterval(scrTimer); scrTimer = 0; }
  }, 50);
}
