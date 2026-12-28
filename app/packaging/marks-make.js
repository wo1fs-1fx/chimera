"use strict";

// marks-make.js: makes web/marks-frames.js, the frames web/marks.js plays. The three plates of the 3D logo (and, for "making
// 3D", a cube) are turned in 3D and drawn on a grid of blocks. Needs nothing but Node: node app/packaging/marks-make.js
// (with "check" it only says whether the file is as it would make it)

const MK_W = 16, MK_H = 14;      // the grid: the mark is 12 × 10 blocks, with two more all around for what flies out
const MK_X = 2, MK_Y = 2;        // where the mark begins in it
const MK_THICK = .75;            // half a plate's thickness, in blocks
const MK_FAR = 35;               // how far away the eye is, in blocks: nearer parts look a little larger

// ---------- a plate: a rounded triangle, u from its flat side (0) to its tip (5), v to both sides ----------
const MK_TRI = { side: 1.7, flat: 1.1, tip: 4.1, r: 1.2 };
// mkIn is how far a point is outside a plate's shape (below 0: inside).
function mkIn(u, v) {
  const { side, flat, tip, r } = MK_TRI, x = Math.abs(v), L = Math.hypot(tip - flat, side);
  const nx = (tip - flat) / L, nu = side / L;                 // the slanted side's outward normal
  const dSlant = (x - side) * nx + (u - flat) * nu, dFlat = flat - u;
  if (dSlant <= 0 && dFlat <= 0) return Math.max(dSlant, dFlat) - r;
  const along = ((x - side) * -side + (u - flat) * (tip - flat)) / (L * L), t = Math.min(1, Math.max(0, along)); // the nearest point on the slant
  const toSlant = Math.hypot(x - side * (1 - t), u - (flat + (tip - flat) * t));
  const toFlat = Math.hypot(Math.max(0, x - side), u - flat);
  return Math.min(toSlant, toFlat) - r;
}
// The three plates at rest: where the middle of the flat side is, which way the tip points, and the side direction. Their
// faces lie in the picture (z = 0), so the mark at rest is the design kit's block mark, drawn three quarters as large.
const MK_PLATES = [
  { name: "left", o: [0, 7, -MK_THICK], u: [1, 0, 0], v: [0, 1, 0] },
  { name: "top", o: [6, 0, -MK_THICK], u: [0, 1, 0], v: [1, 0, 0] },
  { name: "right", o: [12, 7, -MK_THICK], u: [-1, 0, 0], v: [0, 1, 0] },
];
const MK_MID = [6, 5, -MK_THICK];

// ---------- a little 3D ----------
const mkDot = (a, b) => a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
const mkUnit = (a) => { const l = Math.hypot(...a) || 1; return a.map((x) => x / l); };
const mkCross = (a, b) => [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]];
// mkTurn turns a vector about an axis (Rodrigues).
function mkTurn(p, axis, a) {
  const c = Math.cos(a), s = Math.sin(a), k = mkDot(axis, p) * (1 - c), x = mkCross(axis, p);
  return p.map((q, i) => q * c + x[i] * s + axis[i] * k);
}

// ---------- the motions, after the 3D clips: where each plate is at t (0 to 1), and how it's lit ----------
const TAU = 2 * Math.PI, HALF = Math.PI;
const mkEase = (x) => { x = Math.min(1, Math.max(0, x)); return x * x * (3 - 2 * x); };
const mkPart = (t, from, long) => mkEase((t - from) / long);
const mkBump = (t, from, long) => { const x = Math.min(1, Math.max(0, (t - from) / long)); return Math.sin(x * Math.PI) ** 1.4; };
const MK_LIGHT = mkUnit([-.5, -.55, .67]);
const mkWay = [1, -1, -1]; // which way a plate rolls so that its face meets the light first
// Each begins and ends with the mark at rest, so any of them can follow any other.
const MK_MOVES = {
  // logo_roll_loop: the plates roll over one after another.
  roll: { n: 26, ms: 84, plate: (i, t) => ({ roll: mkWay[i] * HALF * mkPart(t, .04 + .24 * i, .44) }) },
  // logo_spin_loop: the whole mark turns round. The side that turns outward catches the light.
  turn: { n: 26, ms: 88, all: (t) => ({ axis: [0, 1, 0], a: HALF * mkPart(t, 0, 1) }), light: (p) => [(p[0] - 6) / 6 * .8, -.1, .66] },
  // sw_busy_loop: each plate tips toward the light and back.
  rock: { n: 26, ms: 88, plate: (i, t) => ({ roll: mkWay[i] * .92 * mkBump(t, .02 + .28 * i, .4) }) },
  // sw_draining_loop: the plates part, opening like petals, and come together again.
  breathe: { n: 24, ms: 96, plate: (i, t) => { const b = mkBump(t, .04, .92); return { out: Math.round(2 * b), nod: .74 * b }; },
    light: (p) => { const x = p[0] - 6, y = p[1] - 5, l = Math.hypot(x, y) || 1; return [x / l * .56, y / l * .56, .66]; } },
  // logo_glint_loop: a band of light goes over it.
  glint: { n: 24, ms: 80, paint: (x, y, t, v) => { const d = x + y * .55 - (t * 26 - 4); return Math.abs(d) < 1.25 ? 4 : d > 0 && d < 2.8 ? 2 : v; } },
  // setup_gather: all three turn over at once, out and in again.
  gather: { n: 24, ms: 88, plate: (i, t) => ({ roll: mkWay[i] * HALF * mkPart(t, .06, .8), out: Math.round(2 * mkBump(t, .04, .84)) }) },
  // The design kit's Orbit, the keeper of the loaders: light runs round the mark and wipes it dark, then round again and lights it.
  orbit: { n: 40, ms: 72, paint: (x, y, t) => { const a = (Math.atan2(y - 5.5, x - 6) / TAU + 1.25) % 1, second = t >= .5, d = (second ? t - .5 : t) * 2.24 - a; return d < 0 ? (second ? 1 : 3) : d < .12 ? 4 : second ? 3 : d < .3 ? 2 : 1; } },
  // The whole mark goes head over heels.
  tumble: { n: 38, ms: 84, all: (t) => ({ axis: [1, 0, 0], a: -TAU * mkPart(t, 0, 1) }) },
};
const MK_NAMES = Object.keys(MK_MOVES);

// ---------- a frame ----------
// A block is one number: how lit it is (0 nothing, 1 faint, 2 half, 3 the computer's colour, 4 white), plus 8 for each
// plate after the first, plus 32 when it's the plate's other side that shows.
const mkLevel = (b) => (b >= .8 ? 4 : b >= .47 ? 3 : b >= .2 ? 2 : 1);
const MK_SUB = 4; // samples a block, each way
function mkFrame(move, k) {
  const m = MK_MOVES[move], t = (k % m.n) / m.n, all = m.all && m.all(t), out = new Uint8Array(MK_W * MK_H);
  const plates = MK_PLATES.map((p, i) => {
    const s = m.plate ? m.plate(i, t) : {}, away = s.out || 0;
    let o = p.o.map((q, j) => q - p.u[j] * away), u = p.u, v = p.v, w = [0, 0, 1];
    if (s.roll) { v = mkTurn(v, u, s.roll); w = mkTurn(w, u, s.roll); }
    if (s.nod) { // about its middle, the tip toward the eye
      const c = Math.cos(s.nod), z = Math.sin(s.nod), was = u; u = was.map((q, j) => q * c + w[j] * z); w = w.map((q, j) => q * c - was[j] * z);
      o = o.map((q, j) => q + 2.4 * (was[j] - u[j]));
    }
    if (all) { [u, v, w] = [u, v, w].map((d) => mkTurn(d, all.axis, all.a)); o = mkTurn(o.map((q, j) => q - MK_MID[j]), all.axis, all.a).map((q, j) => q + MK_MID[j]); }
    return { i, o, u, v, w };
  });
  for (let gy = 0; gy < MK_H; gy++) for (let gx = 0; gx < MK_W; gx++) {
    const seen = new Map();
    let hits = 0;
    for (let sy = 0; sy < MK_SUB; sy++) for (let sx = 0; sx < MK_SUB; sx++) {
      const x = gx - MK_X + (sx + .5) / MK_SUB, y = gy - MK_Y + (sy + .5) / MK_SUB, h = mkRay(plates, x, y, m.light);
      if (!h) continue;
      hits++;
      const id = h.level + 8 * h.plate + 32 * h.back;
      seen.set(id, (seen.get(id) || 0) + 1);
    }
    if (hits < MK_SUB * MK_SUB * .5) continue;
    let id = [...seen].sort((a, b) => b[1] - a[1] || b[0] % 8 - a[0] % 8)[0][0];
    if (m.paint) id = id - id % 8 + m.paint(gx - MK_X + .5, gy - MK_Y + .5, t, id % 8);
    out[gy * MK_W + gx] = id;
  }
  return out;
}
// mkRay is what one looks at through a point of the grid: the nearest plate there, its face or its edge.
function mkRay(plates, x, y, light) {
  const B = [-(x - MK_MID[0]) / MK_FAR, -(y - MK_MID[1]) / MK_FAR, 1];
  let best = null;
  for (const p of plates) {
    const A = [x - p.o[0], y - p.o[1], -p.o[2]], u0 = mkDot(A, p.u), u1 = mkDot(B, p.u), v0 = mkDot(A, p.v), v1 = mkDot(B, p.v), w0 = mkDot(A, p.w), w1 = mkDot(B, p.w);
    let from = 14, to = -14; // from the eye's side to the far one
    if (Math.abs(w1) > 1e-4) { const a = (MK_THICK - w0) / w1, b = (-MK_THICK - w0) / w1; from = Math.min(from, Math.max(a, b)); to = Math.max(to, Math.min(a, b)); }
    else if (Math.abs(w0) > MK_THICK) continue;
    if (from <= to || (best && from <= best.s)) { if (from <= to) continue; }
    let s = from, n = null;
    if (mkIn(u0 + s * u1, v0 + s * v1) <= 0) n = p.w.map((q) => q * Math.sign(w1 || 1));
    else {
      for (s = from - .18; s > to; s -= .18) if (mkIn(u0 + s * u1, v0 + s * v1) <= 0) {
        const u = u0 + s * u1, v = v0 + s * v1, e = .05, gu = mkIn(u + e, v) - mkIn(u - e, v), gv = mkIn(u, v + e) - mkIn(u, v - e);
        n = mkUnit(p.u.map((q, j) => q * gu + p.v[j] * gv));
        break;
      }
      if (!n) continue;
    }
    if (best && s <= best.s) continue;
    const at = [x + s * B[0], y + s * B[1], s], edge = Math.abs(mkDot(n, p.w)) < .5, b = mkDot(n, light ? light(at) : MK_LIGHT);
    best = { s, plate: p.i, back: +(p.w[2] < 0), level: mkLevel(edge ? .42 + .6 * Math.max(0, b) : b) };
  }
  return best;
}


// ---------- the cube, for "making 3D": a quarter turn looks like where it began ----------
const MK_CUBE = { n: 18, half: 3.3, tilt: .55 };
function mkCubeFrame(k) {
  const out = new Uint8Array(MK_W * MK_H), a = (k / MK_CUBE.n) * HALF / 2 + .12, up = (d) => mkTurn(mkTurn(d, [0, 1, 0], a), [1, 0, 0], -MK_CUBE.tilt);
  const X = up([1, 0, 0]), Y = up([0, 1, 0]), Z = up([0, 0, 1]), h = MK_CUBE.half;
  for (let gy = 0; gy < MK_H; gy++) for (let gx = 0; gx < MK_W; gx++) {
    const seen = new Map();
    let hits = 0;
    for (let sy = 0; sy < MK_SUB; sy++) for (let sx = 0; sx < MK_SUB; sx++) {
      const p = [gx - MK_X + (sx + .5) / MK_SUB - 6, gy - MK_Y + (sy + .5) / MK_SUB - 5, 0];
      let from = -99, to = 99, face = 0, out_ = false;
      [X, Y, Z].forEach((ax, i) => { // the ray comes from the eye (z = +) along -z
        const o = mkDot(p, ax), d = -ax[2];
        if (Math.abs(d) < 1e-6) { if (Math.abs(o) > h) out_ = true; return; }
        const t1 = (-h - o) / d, t2 = (h - o) / d, near = Math.min(t1, t2), far = Math.max(t1, t2);
        if (near > from) { from = near; face = i; }
        to = Math.min(to, far);
      });
      if (out_ || from > to) continue;
      hits++;
      const n = [X, Y, Z][face], s = Math.sign(n[2]) || 1, b = n[0] * s; // the face that looks left is lighter than the one that looks right
      const level = face === 1 ? 4 : b < 0 ? 3 : b < .5 ? 3 : 2, id = level + 8 * (face === 1 ? 0 : (b < 0 ? 1 : 2));
      seen.set(id, (seen.get(id) || 0) + 1);
    }
    if (hits >= MK_SUB * MK_SUB * .5) out[gy * MK_W + gx] = [...seen].sort((p, q) => q[1] - p[1])[0][0];
  }
  return out;
}

// ---------- written down ----------
// A frame is its blocks from the top left on, as pairs: which block, and how many of it in a row, a letter each.
const MK_ABC = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_";
function mkPack(g) {
  let s = "";
  for (let i = 0; i < g.length;) { let n = 1; while (i + n < g.length && g[i + n] === g[i] && n < 63) n++; s += MK_ABC[g[i]] + MK_ABC[n]; i += n; }
  return s.replace(/(A[A-Za-z0-9_-])+$/, "");
}
// The mark at rest, block for block: a frame maker that draws it another way stops here.
const MK_ATREST = ["...######...", "...######...", "....####....", "....####....", "##...##...##", "####....####", "#####..#####", "#####..#####", "####....####", "##........##"];
function atRest() {
  const f = mkFrame("roll", 0), rows = Array.from({ length: MK_H }, (_, y) => Array.from({ length: MK_W }, (_, x) => (f[y * MK_W + x] ? "#" : ".")).join(""));
  const want = Array.from({ length: MK_H }, (_, y) => `..${MK_ATREST[y - MK_Y] || ".".repeat(12)}..`);
  if (rows.join() !== want.join()) throw new Error(`the mark at rest isn't as drawn:\n${rows.join("\n")}`);
}
if (require.main === module) {
  atRest();
  const fs = require("fs"), path = require("path"), all = {};
  for (const [m, d] of Object.entries(MK_MOVES)) all[m] = { ms: d.ms, frames: Array.from({ length: d.n }, (_, k) => mkPack(mkFrame(m, k))) };
  const cube = { ms: 90, frames: Array.from({ length: MK_CUBE.n }, (_, k) => mkPack(mkCubeFrame(k))) };
  const row = (n, d) => `  ${n}: { ms: ${d.ms}, frames: "${d.frames.join(" ")}" },\n`;
  const out = path.join(__dirname, "..", "web", "marks-frames.js");
  const text = `"use strict";\n\n// marks-frames.js: the frames of the marks (marks.js), 16 × 14 blocks each. Made by packaging/marks-make.js: change them there.\n// Loaded before marks.js.\nconst MK_MOVES = {\n${Object.entries(all).map(([n, d]) => row(n, d)).join("")}};\nconst MK_CUBE = ${row("x", cube).trim().slice(3).replace(/,$/, "")};\n`;
  if (process.argv[2] === "check") { // the page has them as they're made here
    if (fs.readFileSync(out, "utf8") !== text) { console.log("marks-frames.js isn't what this makes: run node app/packaging/marks-make.js"); process.exit(1); }
  } else fs.writeFileSync(out, text);
  console.log("marks-frames.js", fs.statSync(out).size, "bytes");
}
if (typeof module !== "undefined") module.exports = { MK_W, MK_H, MK_X, MK_Y, MK_MOVES, MK_NAMES, mkFrame, mkIn, MK_TRI, MK_CUBE, mkCubeFrame };
