// Run by web_icons_test.go with Node. The page's pixel icons (web/icons.js, drawn from the design kit by
// packaging/make_pixels.py): every name the page asks for is there (one that isn't would draw nothing and
// say nothing), each is only a drawing, and the pictures the styles move are in the app.
"use strict";
const fs = require("fs"), path = require("path");
const web = path.join(__dirname, "..", "web"), read = (f) => fs.readFileSync(path.join(web, f), "utf8");
const { CHI, chi } = new Function(read("icons.js") + "\nreturn { CHI, chi };")();
let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };

for (const [name, d] of Object.entries(CHI)) check(/^(<path( opacity="0\.\d+"| class="chi-a")? d="[\dMhvz .-]+"\/>)+$/.test(d), `${name} is a drawing and nothing else: ${d.slice(0, 80)}`);
check(chi("gpu") === `<svg class="chi" viewBox="0 0 16 16" aria-hidden="true">${CHI.gpu}</svg>` && chi("gpu", "big").startsWith('<svg class="chi big" '), "drawn as the styles expect");

// The names asked for: chi("name"), data-chi="name class", and the lists that hold names.
const used = new Map(), use = (name, where) => used.set(name, where);
for (const f of ["app.js", "cable.js", "phone.js", "asset-tools.js"]) {
  const src = read(f);
  for (const m of src.matchAll(/\bchi\("([^"]+)"/g)) if (!m[1].endsWith("-")) use(m[1], f); // chi("arrow-" + …) below
}
for (const m of read("index.html").matchAll(/data-chi="([^" ]+)/g)) use(m[1], "index.html");
const app = read("app.js");
const list = (from, to) => { const i = app.indexOf(from), j = app.indexOf(to, i); if (i < 0 || j < i) throw new Error(`app.js has moved: no ${from}`); return app.slice(i, j); };
for (const m of list("const CALL_ICONS = {", "};").matchAll(/: "([a-z0-9-]+)"/g)) use(m[1], "CALL_ICONS");
for (const m of list("const FILE_KINDS = [", "]];").matchAll(/\["([a-z]+)", \//g)) use("file-" + m[1], "FILE_KINDS");
for (const m of app.matchAll(/\breading\("([a-z]+)"/g)) use(m[1], "a computer's load");
for (const m of list("function deviceIcon(d) {", "\n}\n").matchAll(/"([a-z]+)"/g)) use(m[1], "deviceIcon");
for (const m of app.matchAll(/\bicon: "([a-z0-9-]+)"/g)) use(m[1], "a helper's row");
for (const side of ["left", "right"]) use("arrow-" + side, "a visual memory's rounds");
use("file", "a file of a kind of its own");
for (const [name, where] of used) check(CHI[name], `${where} asks for "${name}", which isn't an icon`);

// A cable pair's computers are the icons every other computer has (the user's ask, Dec 21 2026): the same
// drawing, size and grey at rest, nothing behind it, its screen filling block by block while the two work.
const zlib = require("zlib");
const pixels = (file) => { // an 8-bit RGBA PNG, as make_pixels.py writes them
  const b = fs.readFileSync(path.join(web, "icons", file)), w = b.readUInt32BE(16), h = b.readUInt32BE(20), parts = [];
  if (b[24] !== 8 || b[25] !== 6) throw new Error(`${file} isn't 8-bit RGBA`);
  for (let at = 8; at < b.length;) { const n = b.readUInt32BE(at); if (b.toString("latin1", at + 4, at + 8) === "IDAT") parts.push(b.subarray(at + 8, at + 8 + n)); at += n + 12; }
  const raw = zlib.inflateSync(Buffer.concat(parts)), px = Buffer.alloc(w * h * 4), row = w * 4;
  for (let y = 0; y < h; y++) for (let x = 0; x < row; x++) {
    const f = raw[y * (row + 1)], l = x > 3 ? px[y * row + x - 4] : 0, u = y ? px[(y - 1) * row + x] : 0, c = x > 3 && y ? px[(y - 1) * row + x - 4] : 0;
    const p = l + u - c, near = [l, u, c].reduce((m, v) => (Math.abs(p - v) < Math.abs(p - m) ? v : m), l);
    px[y * row + x] = raw[y * (row + 1) + 1 + x] + [0, l, u, (l + u) >> 1, near][f];
  }
  return { w, h, at: (x, y) => { const i = (y * w + x) * 4; return px[i + 3] ? px.subarray(i, i + 3).join() : ""; } };
};
const styles = read("app.css") + read("cable.css") + read("pixels.css"), rule = (sel) => { const i = styles.indexOf(`\n${sel} {`); if (i < 0) throw new Error(`no ${sel} in the styles`); return styles.slice(i, styles.indexOf("}", i)); };
const own = rule(".chi.unit-ic"), grey = own.match(/color: #(..)(..)(..)/).slice(1).map((v) => parseInt(v, 16)).join();
for (const kind of ["laptop", "computer"]) {
  const strip = pixels(`px-tether-${kind}.png`), frames = strip.w / 16;
  const drawn = Array.from({ length: 256 }, () => 0);
  for (const [, x, y, w, h] of CHI[kind].matchAll(/M(\d+) (\d+)h(\d+)v(\d+)h-\d+z/g)) for (let j = 0; j < h; j++) for (let i = 0; i < w; i++) drawn[(+y + j) * 16 + +x + i] = 1;
  const cells = (k) => Array.from({ length: 256 }, (_, i) => strip.at(k * 16 + (i % 16), i >> 4));
  check(strip.h === 16 && frames === 13 && cells(0).every((c, i) => c === (drawn[i] ? grey : "")), `a resting ${kind} of a pair is the icon itself, with nothing behind it`);
  const filled = Array.from({ length: 12 }, (_, k) => cells(k + 1).filter((c, i) => c && !drawn[i]).length);
  check(filled.every((n, k) => n > 0 && (!k || n > filled[k - 1])) && cells(5).every((c, i) => !drawn[i] || c), `and its screen fills as the two work: ${filled}`);
}
const size = (r) => [r.match(/width: (\d+)px/)[1], r.match(/height: (\d+)px/)[1]].join();
check(size(rule(".px.tether")) === size(own) && size(rule(".px.cable")) === "88,26" && pixels("px-cable-out.png").w === 44, "as big as the other computers', two pixels a block, the cable between two of them too");
check(!/gradient|background-color|padding|#/.test(rule(".px.tether") + rule(".px.cable")), "no panel behind either");
check(used.size > 40, `only ${used.size} names were found: this check reads the page wrongly`);
for (const name of Object.keys(CHI)) check(used.has(name), `"${name}" is made and never asked for: take it out of make_pixels.py's list`);

// The pictures the styles and the page name are there, and nothing old is still asked for.
const pics = new Set();
for (const f of ["pixels.css", "app.css", "cable.css", "phone.css", "app.js", "cable.js", "phone.js", "asset-tools.js", "index.html"]) {
  for (const m of read(f).matchAll(/icons\/([\w-]+\.(?:svg|png))/g)) pics.add(m[1]);
  check(!/chimera-hd-(chevron|close|image)/.test(read(f)), `${f} still asks for a smooth icon`);
}
for (const p of pics) check(fs.existsSync(path.join(web, "icons", p)), `icons/${p} isn't there`);
check(pics.size >= 6, `only ${pics.size} pictures were found`);
// A slider's blocks are lit up to where it is (slideFill): the styles can't tell by themselves.
{
  const slide = new Function(list("function slideFill(r) {", "\n}\n") + "\n}\nreturn slideFill;")(), at = (r) => { let v; slide({ ...r, style: { setProperty: (k, x) => { v = `${k} ${x}`; } } }); return v; };
  const got = [at({ min: "0", max: "12", value: "3" }), at({ min: "5", max: "95", value: "95" }), at({ min: "", max: "", value: "40" }), at({ min: "0", max: "0", value: "0" })];
  check(JSON.stringify(got) === JSON.stringify(["--at 25%", "--at 100%", "--at 40%", "--at 0%"]), `a slider lit as far as it is: ${got}`);
}
// A light has a shape of its own for each state, not only a color, and holds still when motion is turned off.
const css = read("pixels.css");
check(/prefers-reduced-motion: reduce/.test(css), "nothing holds still for people who turn motion off");
check(!/box-shadow:[^;]*\b\d+px \d+px \d*[1-9]px/.test(css), "a glow in the pixel styles");

console.log(`${checks - fails} of ${checks} checks passed`);
process.exit(fails ? 1 : 0);
