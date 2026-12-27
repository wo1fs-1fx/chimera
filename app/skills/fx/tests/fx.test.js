// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
T.assert(typeof window.fx === "function" && window.fxLooks, "fx.js and looks.js lie beside the page"); const { NUMBERS, PALETTES, SIGNS, readCube } = fx, looks = fxLooks, picture = fx();
const names = Object.keys(looks), began = { look: picture.look(), values: JSON.stringify(picture.values()) }; if (!picture.active()) picture.set({ vignette: 0.3 }); // the looks are the person's to change: what's tested here goes by none of them
await T.until(() => picture.shown, 15000, "it draws above the page's canvas"); T.assert(picture.panel && (began.look === "Film" || !looks.Film), "with the look the page asked for, and a panel");

// Everything it says in the console is caught here: nothing, unless a check asks for it.
const said = [], real = {};
for (const k of ["warn", "error"]) { real[k] = console[k]; console[k] = (...a) => said.push(k + ": " + a.join(" ")); }
const quiet = (what) => T.assert(!said.length, what + " without a word in the console: " + said.join(" | "));
const told = (what, ...words) => { T.assert(said.length === 1 && said[0].startsWith("warn: fx: ") && words.every((w) => said[0].includes(w)), what + " is said once: " + (said.join(" | ") || "nothing")); said.length = 0; };

// A canvas with a picture on it, or something else to look at, in a corner of the page above all the rest.
function stage(w, h, css = "", tag = "canvas") {
  const c = document.createElement(tag); c.width = w; c.height = h;
  c.style.cssText = `position:fixed;left:10px;top:10px;width:${w}px;height:${h}px;z-index:50;${css}`; document.body.append(c); return c;
}
const W = 160, H = 120, scene = stage(W, H), g = scene.getContext("2d");
const grey = g.createLinearGradient(0, 0, W, 0); grey.addColorStop(0, "#000"); grey.addColorStop(1, "#fff");
function paint() { // a grey ramp, soft colours, plain colours, small light words on dark
  g.fillStyle = grey; g.fillRect(0, 0, W, 30);
  for (let x = 0; x < W; x += 4) { g.fillStyle = `hsl(${x * 2.25} 70% 55%)`; g.fillRect(x, 30, 4, 30); }
  ["#808080", "#e8825a", "#2040c0", "#38a060", "#c02020", "#f0d040", "#101418", "#f4f4f4"].forEach((c, i) => { g.fillStyle = c; g.fillRect(i * 20, 60, 20, 30); });
  g.fillStyle = "#101820"; g.fillRect(0, 90, W, 30); g.fillStyle = "#fff"; g.font = "14px sans-serif"; g.fillText("SCORE 120", 8, 110); g.fillRect(110, 98, 14, 14);
}
paint();
const sheet = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
const read = (c, w = c.width, h = c.height) => { sheet.canvas.width = w; sheet.canvas.height = h; sheet.drawImage(c, 0, 0, w, h); return sheet.getImageData(0, 0, w, h).data; };
const seen = (p, t = 1) => read(p.draw(t)); // what it shows, drawn for the moment t
const px = (a, x, y, w = W) => [...a.slice((y * w + x) * 4, (y * w + x) * 4 + 3)];
const most = (a, b) => a.reduce((m, v, i) => Math.max(m, Math.abs(v - b[i])), 0), mean = (a, b) => a.reduce((s, v, i) => s + Math.abs(v - b[i]), 0) / a.length;
const json = JSON.stringify, near = (a, b, by) => a.every((v, i) => Math.abs(v - b[i]) <= by), light = (c) => c[0] * 0.2126 + c[1] * 0.7152 + c[2] * 0.0722;

// ---- off, it's the page's own picture
const p = fx(scene, { panel: false }), plain = read(scene).slice();
const off = seen(p);
T.assert(p.canvas.width === W && p.canvas.height === H, "it has a pixel for each of the canvas's");
T.assert(most(off, plain) <= 1, "with nothing set it's the same picture, within 1 of 255: " + most(off, plain));
p.set({ exposure: 1, print: 1, glow: 0.5, strength: 0 });
T.assert(most(seen(p), plain) <= 1, "and with no strength");
await T.frames(3);
T.assert(!p.shown, "then the page's own canvas is what one sees");

// ---- every number does what it says, and nothing else than that number is needed for it
const only = (o, t) => { p.look("none"); p.set(o); return seen(p, t); };
const changed = {};
for (const k of Object.keys(NUMBERS)) {
  if (/strength|dotSize|lutStrength|letterSize|letterEdges/.test(k)) continue;
  const [, least, , usual] = NUMBERS[k], now = only({ [k]: true });
  T.assert(p.values()[k] === usual, k + ": true gives its usual value");
  T.assert((changed[k] = mean(now, plain)) > 0.35, k + " changes the picture: " + changed[k].toFixed(2));
  if (least < 0) T.assert(mean(only({ [k]: -usual }), plain) > 0.35 && mean(seen(p), now) > 0.7, k + " goes both ways");
  // on a still picture only the grain and the tape move
  const later = only({ [k]: true }, 7.3), moves = mean(later, only({ [k]: true }, 1));
  T.assert(/grain|tape/.test(k) ? moves > 0.35 : moves === 0, k + (/grain|tape/.test(k) ? " moves" : " stands still") + ": " + moves.toFixed(3));
  T.assert(most(only({}), plain) <= 1, k + " leaves nothing behind");
}
const A = (o, x, y, t) => px(only(o, t), x, y), G = [10, 75], ORANGE = [30, 75], GREEN = [70, 75], NIGHT = [130, 75], SNOW = [150, 75];
T.assert(near(A({ exposure: 1 }, ...G), [175, 175, 175], 6), "exposure 1 is twice the light: " + A({ exposure: 1 }, ...G));
T.assert(near(A({ exposure: -1 }, ...G), [92, 92, 92], 6), "exposure -1 is half of it");
T.assert(light(A({ contrast: 0.6 }, 40, 15)) < 40 && light(A({ contrast: 0.6 }, 120, 15)) > 215, "contrast parts dark and light");
{ const c = A({ saturation: -1 }, ...ORANGE); T.assert(Math.max(...c) - Math.min(...c) <= 2, "saturation -1 leaves greys: " + c); }
{ const warm = A({ warmth: 0.5 }, ...G), cold = A({ warmth: -0.5 }, ...G); T.assert(warm[0] > warm[2] + 15 && cold[2] > cold[0] + 15 && Math.abs(light(warm) - 128) < 12, "warmth goes from blue to orange, as light as before: " + warm + " / " + cold); }
{ const c = A({ tint: 0.6 }, ...G), d = A({ tint: -0.6 }, ...G); T.assert(c[0] > c[1] + 12 && d[1] > d[0] + 12, "tint goes from green to magenta: " + d + " / " + c); }
T.assert(light(A({ fade: 1 }, 1, 15)) > 20 && light(A({ fade: 1 }, 158, 15)) < 245, "fade lifts the blacks and dims the whites");
{ const o = { tone: 1, shadows: "#102040", highlights: "#ffe080" }, a = A(o, 1, 15), b = A(o, 158, 15); T.assert(near(a, [16, 32, 64], 8) && near(b, [255, 224, 128], 8), "two colours, whole: " + a + " / " + b); }
{ const a = only({ glow: 0.8 }); T.assert(light(px(a, 117, 94)) > light(px(plain, 117, 94)) + 12 && light(px(a, 60, 118)) < 60, "light shines out round a white square"); }
{ const a = only({ vignette: 0.8 }); T.assert(light(px(a, 158, 2)) < 170 && near(px(a, 78, 55), px(plain, 78, 55), 2), "the corners get dark, the middle doesn't"); }
{ const a = only({ fringe: 1 }), b = px(a, 157, 61); T.assert(mean(a.filter((_, i) => i % 4 === 1), plain.filter((_, i) => i % 4 === 1)) < 0.5, "the fringe moves red and blue, green stays: " + b); }
{ const a = only({ pixels: 8 }); let same = 0; for (let y = 32; y < 88; y++) for (let x = 0; x < W; x++) same += near(px(a, x, y), px(a, x - x % 8 + 1, y - y % 8 + 1), 1); T.assert(same === 56 * W, "pixels are squares of one colour, 8 wide: " + same); }
{ const a = only({ halftone: 1, dotSize: 6 }); let ink = 0; for (let y = 60; y < 90; y++) for (let x = 2; x < 18; x++) ink += light(px(a, x, y)) < 128; ink /= 30 * 16; T.assert(ink > 0.4 && ink < 0.75 && light(px(a, 150, 75)) > 200, "a grey place is half dots, a white one paper: " + ink.toFixed(2)); }
{ const a = only({ print: 1, dotSize: 4 }), c = [0, 0, 0]; for (let y = 62; y < 88; y++) for (let x = 22; x < 38; x++) px(a, x, y).forEach((v, i) => { c[i] += ((v / 255) ** 2.2) / (26 * 16); }); const m = c.map((v) => 255 * v ** (1 / 2.2)); T.assert(near(m, [232, 130, 90], 26), "four inks make the colour again: " + m.map(Math.round)); }
{ const a = only({ outline: 1, outlineColor: "#ff00ff" }); let line = 0; for (let y = 92; y < 118; y++) line += near(px(a, 108, y), [255, 0, 255], 60) || near(px(a, 109, y), [255, 0, 255], 60); T.assert(line > 10 && line < 20 && near(px(a, 117, 105), [255, 255, 255], 3) && light(px(a, 111, 105)) > 225, "an outline runs beside the white square and leaves it white: " + line + ", " + px(a, 111, 105)); }
{ const tones = (a) => { const s = new Set(); for (let x = 0; x < W; x++) s.add(Math.round(light(px(a, x, 15)) / 4)); return s.size; }, n = tones(only({ bands: 4 })), all = tones(plain); T.assert(n < all / 2, `a ramp falls into steps: ${n} tones of ${all}`); }
{ const a = only({ scanlines: 1 }), rows = [0, 1, 2, 3, 4, 5].map((y) => light(px(a, 150, 66 + y))); T.assert(Math.max(...rows) > Math.min(...rows) + 40, "lines run across: " + rows.map(Math.round)); }
{ const a = only({ curve: 1 }); T.assert(light(px(a, 157, 1)) < 3 && near(px(a, 80, 55), px(plain, 80, 55), 12), "a curved screen has dark corners"); }
{ // dither: the palette's colours and no others, in any pattern
  for (const name of Object.keys(PALETTES).slice(1)) {
    const list = PALETTES[name].replace("/", "").split(" ").map((h) => [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16))), a = only({ palette: name }), used = new Set(); let odd = 0;
    for (let i = 0; i < a.length; i += 4) { const k = list.findIndex((c) => near(c, [a[i], a[i + 1], a[i + 2]], 1)); if (k < 0) odd++; else used.add(k); }
    T.assert(odd === 0 && used.size >= Math.min(list.length, 4) - (name === "cga" ? 1 : 0), `the palette ${name} gives only its colours, and uses them: ${odd} others, ${used.size} of ${list.length}`);
  }
  const by = ["bayer", "fine", "noise", "lines"].map((pattern) => only({ palette: "1bit", pattern }).slice()); T.assert(by.every((a, i) => by.every((b, j) => i === j || mean(a, b) > 1)), "four patterns, each its own");
}
{ // letters: one sign for each place of 6 by 10, that covers as much of it as the place is light
  const o = { letters: 1, letterSize: 10, letterEdges: 0, letterColor: "#00ff00", ground: "#200000" }, a = only(o).slice(), ink = (a, x0, y0, x1, y1, i = 1) => { let n = 0; for (let y = y0; y < y1; y++) for (let x = x0; x < x1; x++) n += px(a, x, y)[i]; return n / 255 / (x1 - x0) / (y1 - y0); };
  const by = [0, 42, 84, 120].map((x) => ink(a, x, 0, x + 36, 30)); T.assert(by.every((v, i) => !i || v > by[i - 1] + 0.03) && by[3] > 0.25, "the lighter the more ink: " + by.map((v) => v.toFixed(2)));
  T.assert(near(px(a, 2, 5), [32, 0, 0], 1) && a.every((v, i) => i % 4 !== 2 || v < 3), "on its ground, and in no colour but its own");
  const own = only({ ...o, letterColor: "own" }), hue = [0, 1, 2].map((i) => ink(own, 24, 60, 36, 90, i)); T.assert(hue[0] > hue[1] + 0.05 && hue[1] > hue[2], "or in the picture's: orange is written in orange: " + hue.map((v) => v.toFixed(2)));
  const cells = (a, w = W) => { const all = new Set(); for (let r = 0; r < 12; r++) for (let c = 0; c < 26; c++) { let k = ""; for (let y = 0; y < 10; y++) for (let x = 0; x < 6; x++) k += px(a, c * 6 + x, r * 10 + y, w)[1] > 60 ? 1 : 0; all.add(k); } return all.size; };
  const two = cells(only({ ...o, letterColor: "#ffffff", signs: " #" })), ten = cells(only({ ...o, letterColor: "#ffffff" })); T.assert(two <= 3 && ten > 6, `its signs can be chosen: two of them make ${two} kinds of places, the usual ones ${ten}`);
  for (const n of Object.keys(SIGNS)) T.assert(mean(only({ signs: n }), plain) > 1 && p.values().letters === 1 && p.values().signs === n, "the signs called " + n);
  // on paper: a light picture's dark is written, and a dark one's light, so that most of the page stays paper
  for (const [back, mark] of [["#f4f4f4", "#101010"], ["#0c0e12", "#ffffff"]]) {
    const c = stage(120, 120, "left:200px"), x = c.getContext("2d"); x.fillStyle = back; x.fillRect(0, 0, 120, 120); x.fillStyle = mark; x.fillRect(36, 40, 36, 40); const q = fx(c, { letters: 1, letterSize: 10, letterEdges: 0, letterColor: "#000000", ground: "#ffffff", panel: false }), b = seen(q);
    T.assert(near(px(b, 6, 15, 120), [255, 255, 255], 2) && 1 - ((b) => { let n = 0; for (let y = 50; y < 70; y++) for (let x = 42; x < 66; x++) n += px(b, x, y, 120)[1]; return n / 255 / 480; })(b) > 0.25, `${mark} on ${back} is written on paper, and what's round it stays blank`); q.remove(); c.remove();
  }
  for (const [name, at, line] of [["an upright", [33, 0, 87, 120], (k) => [0, 1, 2, 3, 4, 5].some((x) => k.every((r) => r[x]))], ["a level", [0, 45, 120, 75], (k) => k.some((r) => r.every(Boolean))]]) { // an edge gets the line that runs along it
    const c = stage(120, 120, "left:200px"), x = c.getContext("2d"); x.fillStyle = "#000"; x.fillRect(0, 0, 120, 120); x.fillStyle = "#fff"; x.fillRect(at[0], at[1], at[2], at[3]); const q = fx(c, { letters: 1, letterSize: 10, letterEdges: 1, signs: " .", letterColor: "#ffffff", panel: false }), b = seen(q);
    const cell = (cx, cy) => Array.from({ length: 10 }, (_, y) => Array.from({ length: 6 }, (_, x) => px(b, cx * 6 + x, cy * 10 + y, 120)[1] > 100)); T.assert(line(name === "a level" ? cell(9, 4) : cell(5, 6)), name + " edge is a line of its kind"); q.remove(); c.remove();
  }
  p.look("none"); p.set({ ascii: true, charset: "@%#*+=-:. ", textColor: "lime", fontSize: "9px" }); T.assert(p.letters === 1 && p.signs === "@%#*+=-:. " && p.letterColor === "#00ff00" && p.letterSize === 9, "and called by other names: " + json([p.letters, p.signs, p.letterColor, p.letterSize]));
}
quiet("letters are written");
p.set({ signs: "x" }); told("signs that are only one", "two different ones", "blocks");
{ p.look("none"); p.set({ exposure: 1, strength: 0.5 }); const half = seen(p), whole = only({ exposure: 1 }); T.assert(most(half, whole.map((v, i) => (v + plain[i]) / 2)) <= 1.6, "half the strength is half the change"); }
quiet("every number is set");

// ---- the looks: in looks.js only slips are looked for
for (const n of names) { p.look(n); await p.ready; T.assert(p.look() === n, n + " is on"); if (p.active()) T.assert(most(seen(p), plain) > 1, n + " changes the picture"); }
quiet("every look in looks.js is read and goes on");
const GREY = { exposure: 0.22, contrast: 0.42, saturation: -1, glow: 0.12, vignette: 0.45, grain: 0.3 };
p.set({ looks: { "Test Grey": GREY, "My look": { exposure: 0.5, glow: 0.2 } }, look: "My look" }); T.assert(p.values().exposure === 0.5 && p.values().grain === 0, "a page brings looks of its own, whole");
p.look("test-grey"); T.assert(p.look() === "Test Grey", "a look's name in other letters does it too"); { const a = seen(p).slice(); p.set(p.values()); T.assert(most(seen(p), a) === 0, "set(values()) changes nothing"); }

// ---- names as people write them; numbers held; one word about what isn't known
p.look("none"); p.set({ bloom: 0.3, "chromatic-aberration": 0.2, brightness: 1.5, Contrast: 1.2, saturate: "50%", temperature: 9, vignetteStrength: 0.4, scanLines: true, ditherPalette: "game-boy", inkColour: "red", grain: { amount: 0.1 }, pixelSize: "4px" });
{ const v = p.values(); T.assert(v.glow === 0.3 && v.fringe === 0.2 && Math.abs(v.exposure - 0.585) < 0.01 && Math.abs(v.contrast - 0.2) < 1e-6 && v.saturation === 0.5 && v.warmth === 1 && v.vignette === 0.4 && v.scanlines === 0.5 && v.palette === "gameboy" && v.dither === 1 && v.outlineColor === "#ff0000" && v.grain === 0.1 && v.pixels === 4, "other words for the same things: " + JSON.stringify(v)); }
quiet("they're understood");
p.set({ sparkle: 1, wobble: 2, glow: 0.25 }); T.assert(p.values().glow === 0.25, "what's known is set all the same"); told("what isn't known", '"sparkle", "wobble"', "exposure", "dither");
p.look("zzz-42"); told("an unknown look", names[0], "Test Grey"); T.assert(p.values().glow === 0.25, "and nothing changes");
p.glow = 0.6; T.assert(p.values().glow === 0.6 && p.glow === 0.6, "picture.glow = 0.6 does it too");
{ // fx called again for the same canvas: the same picture, only what's given changes, and no panel comes up by itself
  const v = p.values(); T.assert(fx(scene, { saturation: -0.6 }) === p && !p.panel && json({ ...p.values(), saturation: v.saturation }) === json(v) && p.saturation === -0.6, "asked again it changes what it's given, and nothing else");
  const was = picture.look(), other = fx({ vignette: 0.7 }); T.assert(other === picture && picture.vignette === 0.7 && picture.look() === was, "with no canvas named it's the page's biggest"); p.look(names[0]); fx(names[0]); T.assert(picture.look() === names[0] && json(picture.values()) === json(p.values()), "and a look's name alone is that look"); fx("none"); T.assert(!picture.active(), "or none"); fx({ look: was || "none", vignette: 0.3 });
}
quiet("that goes");

// ---- colour tables
const cube = (n, f, head = "") => { const rows = []; for (let b = 0; b < n; b++) for (let a = 0; a < n; a++) for (let r = 0; r < n; r++) rows.push(f([r, a, b].map((v) => v / (n - 1))).map((v) => v.toFixed(6)).join(" ")); return `# made for a test\nTITLE "Test"\n${head}LUT_3D_SIZE ${n}\n\n${rows.join("\n")}\n`; };
const curve = (n, f, head = "") => `TITLE "Test"\r\nLUT_1D_SIZE ${n}\r\n${head}${Array.from({ length: n }, (_, i) => Array(3).fill(f(i / (n - 1)).toFixed(6)).join("\t")).join("\r\n")}`;
const with_ = async (lut) => { p.look("none"); p.set({ lut }); await p.ready; return seen(p); };
for (const n of [2, 17, 65]) T.assert(most(await with_(cube(n, (c) => c)), plain) <= 1, `a table of ${n} that changes nothing changes nothing`);
T.assert(most(await with_(curve(1024, (v) => v)), plain) <= 1, "nor does a curve");
const not = plain.map((v, i) => (i % 4 === 3 ? 255 : 255 - v));
T.assert(most(await with_(cube(33, (c) => c.map((v) => 1 - v))), not) <= 1 && most(await with_(curve(2, (v) => 1 - v)), not) <= 1, "one that turns the colours round does, to the step");
{ // whatever is straight comes out exact: red, green and blue in the right order, no shift by half a step, nothing between lost
  const f = ([r, a, b]) => [0.1 + 0.6 * a + 0.2 * b, 0.7 * b + 0.2 * r, 0.9 * r - 0.1 * a + 0.1], want = plain.map((v, i) => (i % 4 === 3 ? 255 : 255 * f([plain[i - i % 4] / 255, plain[i - i % 4 + 1] / 255, plain[i - i % 4 + 2] / 255])[i % 4])), got = await with_(cube(5, f));
  T.assert(most(got, want) <= 1.6, "a table that mixes the colours is read right: " + most(got, want).toFixed(2));
  p.set({ lutStrength: 0.5 }); T.assert(most(seen(p), want.map((v, i) => (v + plain[i]) / 2)) <= 1.6, "and half of it is half");
  const wide = await with_(cube(9, (c) => f(c.map((v) => v * 2 - 0.5)), "DOMAIN_MIN -0.5 -0.5 -0.5\nDOMAIN_MAX 1.5 1.5 1.5\n")); T.assert(most(wide, want) <= 1.6, "also one with a DOMAIN of its own: " + most(wide, want).toFixed(2));
}
{ const url = URL.createObjectURL(new Blob([cube(2, (c) => c.map((v) => 1 - v))])); T.assert(most(await with_(url), not) <= 1, "a table is read from its address"); }
quiet("they're read");
for (const [text, why] of [["LUT_3D_SIZE 2\n0 0 0\n1 1 1\n", "should have 8"], ["LUT_3D_SIZE 2\n0 0 zero\n", "three numbers"], ["<!doctype html>\n<p>no</p>\n", "isn't a line"], ["TITLE x\n0 0 0\n", "no LUT_1D_SIZE"], [cube(2, (c) => c, "DOMAIN_MIN 1 1 1\n"), "DOMAIN"],
  ["cube:17:Test:" + "A".repeat(16000), "should have 4913 rows of colours, and has 4000"], ["cube:2:Test:AAAA*AAA", "damaged"], ["cube:2:AAAA", "isn't a line"], ["cube:200:Test:AAAA", "its size (200)"]]) { T.assert(most(await with_(text), plain) <= 1, "a bad table changes nothing"); T.assert(said.join().length < 300, "nor does its whole text go into the console: " + said.join().length); told("a bad table", why); }
T.assert(readCube(cube(2, (c) => c)).m === 2, "readCube gives what's in one");

// ---- it's there in the very frame the page draws in: a colour of its own for every frame, on canvases that keep nothing
const same_ = cube(2, (c) => c), kinds = {
  "a 2D canvas": (c) => { const x = c.getContext("2d"); return (k) => { x.fillStyle = `rgb(${k})`; x.fillRect(0, 0, 40, 30); }; },
  "a WebGL canvas": (c) => { const x = c.getContext("webgl"); return (k) => { x.clearColor(k[0] / 255, k[1] / 255, k[2] / 255, 1); x.clear(x.COLOR_BUFFER_BIT); }; },
  "a WebGL 2 canvas that draws by way of a picture of its own": (c) => {
    const x = c.getContext("webgl2", { antialias: false }), t = x.createTexture(), f = x.createFramebuffer(); x.bindTexture(x.TEXTURE_2D, t); x.texStorage2D(x.TEXTURE_2D, 1, x.RGBA8, 40, 30); x.bindFramebuffer(x.FRAMEBUFFER, f); x.framebufferTexture2D(x.FRAMEBUFFER, x.COLOR_ATTACHMENT0, x.TEXTURE_2D, t, 0);
    return (k) => { x.bindFramebuffer(x.FRAMEBUFFER, null); x.clearColor(0, 0, 0, 0); x.clear(x.COLOR_BUFFER_BIT); x.bindFramebuffer(x.FRAMEBUFFER, f); x.clearColor(k[0] / 255, k[1] / 255, k[2] / 255, 1); x.clear(x.COLOR_BUFFER_BIT); x.bindFramebuffer(x.READ_FRAMEBUFFER, f); x.bindFramebuffer(x.DRAW_FRAMEBUFFER, null); x.blitFramebuffer(0, 0, 40, 30, 0, 0, 40, 30, x.COLOR_BUFFER_BIT, x.NEAREST); };
  },
};
const ways = {
  "that asks for its next frame first": (draw) => { let id; const f = () => { id = requestAnimationFrame(f); draw(); }; f(); return () => cancelAnimationFrame(id); },
  "that asks for it last, as three.js does": (draw) => { let id; const f = () => { draw(); id = requestAnimationFrame(f); }; f(); return () => cancelAnimationFrame(id); },
  "that asks for it late, behind us": (draw) => { let id, on = true; const f = () => { draw(); setTimeout(() => { if (on) id = requestAnimationFrame(f); }, 6); }; f(); return () => { on = false; cancelAnimationFrame(id); }; },
};
const tone = (n) => [(n * 67 + 40) % 256, (n * 151 + 90) % 256, 60 + (n * 29) % 190];
const watch = (q) => { const all = []; q.drawn = () => all.push([...read(q.canvas, 4, 3).slice(20, 24)]); return all; };
for (const [what, make] of Object.entries(kinds)) for (const [way, go] of Object.entries(ways)) {
  const c = stage(40, 30, "left:200px"), draw = make(c); let n = 0, last = null; const stop = go(() => { last = tone(n++); draw(last); });
  const q = fx(c, { lut: same_, panel: false }); await q.ready; await T.until(() => q.shown, 4000, `${what} ${way} is caught`);
  const shown = watch(q); let good = 0, bad = 0; const start = n;
  while (n < start + 24) { // after each frame: what we've drawn last is what the page has drawn last (a 2D canvas behind us: what it drew just before)
    await new Promise((r) => requestAnimationFrame(() => { const m = new MessageChannel(); m.port1.onmessage = r; m.port2.postMessage(0); }));
    if (!shown.length) continue; const s = shown.at(-1).slice(0, 3), late = what === "a 2D canvas" && way.endsWith("us"); if (near(s, last, 2) || (late && near(s, tone(n - 2), 2))) good++; else bad++;
  }
  T.assert(good > 15 && bad === 0, `${what} ${way}: every frame is there at once, ${good} right and ${bad} wrong`);
  T.assert(shown.every((s) => s[3] === 255 && s[2] > 50), "none of them black or empty"); stop();
  await T.wait(80); const held = shown.length; await T.wait(120); T.assert(q.shown && shown.length - held <= (what === "a 2D canvas" ? 99 : 0) && near(shown.at(-1).slice(0, 3), last, 2), "when the page stops drawing its last picture stays"); q.remove(); c.remove();
}
{ // a page that draws only now and then, at any moment
  const c = stage(40, 30, "left:200px"), draw = kinds["a WebGL canvas"](c), q = fx(c, { lut: same_, panel: false }); draw(tone(0)); await q.ready; await T.until(() => q.shown, 3000, "a page that has drawn once is caught");
  const shown = watch(q); for (let i = 1; i < 6; i++) { await T.wait(35 + i * 13); draw(tone(i)); await T.frames(3); T.assert(near(shown.at(-1).slice(0, 3), tone(i), 2), "each of its drawings is shown: " + shown.at(-1) + " for " + tone(i)); }
  p.look("none"); q.look("none"); await T.frames(3); T.assert(!q.shown, "off it's hidden"); draw(tone(9)); await T.wait(60); q.set({ lut: same_ }); await T.until(() => q.shown, 2000, "and on again without the page drawing anew"); T.assert(near(shown.at(-1).slice(0, 3), tone(9), 2), "with what the page drew meanwhile"); q.remove(); c.remove();
}
{ // a page that draws in every frame, but on its canvas only in every fourth
  const c = stage(40, 30, "left:200px"), draw = kinds["a WebGL 2 canvas that draws by way of a picture of its own"](c), x = c.getContext("webgl2"), own_ = x.createFramebuffer(), t = x.createTexture(); x.bindTexture(x.TEXTURE_2D, t); x.texStorage2D(x.TEXTURE_2D, 1, x.RGBA8, 8, 8);
  let n = 0, id; const f = () => { id = requestAnimationFrame(f); if (n++ % 4 === 0) return draw(tone(n)); x.bindFramebuffer(x.FRAMEBUFFER, own_); x.framebufferTexture2D(x.FRAMEBUFFER, x.COLOR_ATTACHMENT0, x.TEXTURE_2D, t, 0); x.clear(x.COLOR_BUFFER_BIT); }; f();
  const q = fx(c, { lut: same_, panel: false }), shown = watch(q); await T.until(() => shown.length > 8, 4000, "a page that draws in every fourth frame is caught"); cancelAnimationFrame(id); T.assert(shown.every((s) => s[3] === 255 && s[2] > 50), "with never an empty frame between: " + shown.map((s) => s.join()).join(" | ")); q.remove(); c.remove();
}
{ // one that was drawn before we came, and draws again only when the window changes
  const c = stage(40, 30, "left:200px"), draw = kinds["a WebGL canvas"](c), again = () => draw(tone(3)); again(); addEventListener("resize", again); await T.wait(120);
  const q = fx(c, { lut: same_, panel: false }), shown = watch(q); await T.until(() => q.shown && shown.length, 5000, "a scene drawn before we came is asked to draw again"); T.assert(near(shown.at(-1).slice(0, 3), tone(3), 2), "and shown: " + shown.at(-1)); removeEventListener("resize", again); q.remove(); c.remove();
}
{ // one that draws a single time, while the graphics chip still learns the shader
  const c = stage(40, 30, "left:200px"), draw = kinds["a WebGL canvas"](c), q = fx(c, { lut: same_, panel: false }), shown = watch(q); q.built = () => false; await T.frames(3); draw(tone(6)); await T.wait(150); delete q.built; await T.until(() => q.shown, 3000, "it's shown once that's done"); T.assert(near(shown.at(-1).slice(0, 3), tone(6), 2), "and not an empty canvas: " + shown.at(-1)); q.remove(); c.remove();
}
{ // no canvas yet: it's waited for
  const box = stage(10, 10, "", "div"), q = fx("#later", { lut: same_, panel: false }); await T.frames(4); T.assert(!q.shown, "nothing to draw on yet"); const c = stage(40, 30, "left:200px"); c.id = "later"; kinds["a 2D canvas"](c)(tone(5));
  await T.until(() => q.shown, 4000, "a canvas that comes later is found"); q.remove(); c.remove(); box.remove();
}
{ // one in a shadow root, as a web component has it
  const box = stage(40, 30, "left:200px", "div"), c = document.createElement("canvas"); c.width = 40; c.height = 30; box.attachShadow({ mode: "open" }).append(c); kinds["a 2D canvas"](c)(tone(2));
  const q = fx(c, { lut: same_, panel: false }), shown = watch(q); await T.until(() => q.shown, 3000, "a canvas in a shadow root is caught"); T.assert(near(shown.at(-1).slice(0, 3), tone(2), 2), "and shown: " + shown.at(-1)); q.remove(); box.remove();
}
{ // a still scene, when the graphics chip has let go of our canvas: it has to be drawn again
  const c = stage(40, 30, "left:200px"), draw = kinds["a WebGL canvas"](c), again = () => draw(tone(8)), q = fx(c, { lut: same_, panel: false }), shown = watch(q); again(); addEventListener("resize", again); await T.until(() => q.shown, 3000, "a still scene is caught");
  const l = q.gl.getExtension("WEBGL_lose_context"); l.loseContext(); await T.wait(80); T.assert(!q.shown, "without our canvas it shows as it is"); l.restoreContext(); await T.until(() => q.shown, 5000, "and gets its effects back"); T.assert(near(shown.at(-1).slice(0, 3), tone(8), 2), "as it was drawn: " + shown.at(-1)); removeEventListener("resize", again); q.remove(); c.remove();
}
{ // where the browser takes long to hand a canvas over, no more of it is taken than the page shows
  const c = stage(400, 300, "left:200px;width:100px;height:75px"), x = c.getContext("2d"), q = fx(c, { lut: same_, panel: false }), real = q.gl.texSubImage2D; let slow = false; x.fillStyle = "#e08030"; x.fillRect(0, 0, 200, 300); x.fillStyle = "#3060c0"; x.fillRect(200, 0, 200, 300);
  q.gl.texSubImage2D = function (...a) { if (slow && a.at(-1) === c) { const t = performance.now(); while (performance.now() - t < 8); } return real.apply(this, a); };
  await T.until(() => q.shown, 3000, "a canvas shown smaller than it is"); await T.frames(40); T.assert(q.w === 400 || q.pace > 5, "all of its pixels are taken while that's quick: " + q.w); slow = true; await T.until(() => q.w === 100 && q.h === 75, 5000, "and no more than the page shows once it isn't"); await T.frames(2);
  const a = seen(q), o = [px(a, 20, 40, q.canvas.width), px(a, q.canvas.width - 20, 40, q.canvas.width)]; T.assert(near(o[0], [224, 128, 48], 2) && near(o[1], [48, 96, 192], 2), "with the same picture: " + o.join(" | "));
  q.remove(); c.remove();
}
{ // a name that nothing on the page has: its biggest canvas, until something is called that
  const none = fx("#nowhere", { exposure: 1, panel: false }); none.born -= 3000; await T.frames(6); T.assert(!none.el && !none.shown && picture.shown, "a canvas that has effects already gets no second layer"); none.remove();
  const big = stage(innerWidth * 1.1, innerHeight * 1.1, "left:0;top:0"); kinds["a 2D canvas"](big)(tone(7)); const q = fx("#board", { lut: same_, panel: false }); await T.frames(4); T.assert(!q.el && !said.length, "it's waited for a little"); q.born -= 3000;
  await T.until(() => q.shown, 3000, "then it's the page's biggest canvas"); T.assert(q.el === big && picture.el !== big, "one that has no effects yet"); told("that", '"#board" is no canvas'); T.assert(fx("#board") === q && fx(big) === q && !q.panel, "and asked for again it's the same picture");
  const c = stage(40, 30, "left:200px"); c.id = "board"; kinds["a 2D canvas"](c)(tone(5)); await T.until(() => q.el === c && q.shown, 3000, "once there's one of that name, it goes there"); q.remove(); c.remove(); big.remove();
}
if (navigator.gpu && await navigator.gpu.requestAdapter()) { // where the browser has WebGPU
  const d = await (await navigator.gpu.requestAdapter()).requestDevice(), c = stage(40, 30, "left:200px"), x = c.getContext("webgpu"); x.configure({ device: d, format: navigator.gpu.getPreferredCanvasFormat() }); let n = 0, last, id;
  (function f() { last = tone(n++); const e = d.createCommandEncoder(); e.beginRenderPass({ colorAttachments: [{ view: x.getCurrentTexture().createView(), clearValue: [...last.map((v) => v / 255), 1], loadOp: "clear", storeOp: "store" }] }).end(); d.queue.submit([e.finish()]); id = requestAnimationFrame(f); })();
  const q = fx(c, { lut: same_, panel: false }); let good = 0, bad = 0; q.drawn = () => { if (near([...read(q.canvas, 4, 3).slice(20, 23)], last, 2)) good++; else bad++; }; await T.until(() => good + bad > 20, 5000, "a WebGPU canvas is caught"); T.assert(bad === 0, `every frame of it is there at once, ${good} right and ${bad} wrong`); cancelAnimationFrame(id); q.remove(); c.remove(); d.destroy();
}
// a page of its own, in a frame: what it says in its console, and what it sends back
const elsewhere = async (html) => {
  const frame = stage(300, 200, "left:200px;border:0", "iframe"); let back; const answer = new Promise((r) => { back = (e) => { if (e.source === frame.contentWindow) r(e.data); }; addEventListener("message", back); });
  frame.srcdoc = `<!doctype html><head><script>const said = [], had = new Set(Object.getOwnPropertyNames(window)), send = (o) => parent.postMessage({ ...o, said: said.join(" | ") }, "*"); for (const k of ["warn", "error"]) console[k] = (...a) => said.push(k + ": " + a.join(" ")); addEventListener("error", (e) => said.push("error: " + e.message));</script>${html}`;
  const o = await Promise.race([answer, T.wait(12000).then(() => ({ said: "no answer" }))]); removeEventListener("message", back); frame.remove(); return o;
};
{ // nothing but the three lines, in its head, and after them a scene in a module, as three.js has it, that makes its canvas when its library has come
  const o = await elsewhere(`<script src="fx.js"></script><script src="looks.js"></script><script>fx({ look: ${json(names[0])}, vignette: 0.5, panel: "folded" });</script></head><body style="margin:0;background:#123"><script type="module">
const wait = (ms) => new Promise((r) => setTimeout(r, ms)), out = { more: Object.getOwnPropertyNames(window).filter((k) => !had.has(k)).sort().join() }; await wait(500);
const c = document.body.appendChild(document.createElement("canvas")), x = c.getContext("webgl"), tone = ${tone}; let n = 0, last; c.width = 40; c.height = 30; (function f() { last = tone(n++); x.clearColor(last[0] / 255, last[1] / 255, last[2] / 255, 1); x.clear(x.COLOR_BUFFER_BIT); requestAnimationFrame(f); })();
const p = fx(), s = document.createElement("canvas").getContext("2d", { willReadFrequently: true }), until = async (f) => { for (let i = 0; i < 100 && !f(); i++) await wait(50); }; await until(() => p.shown); out.shown = p.shown && p.el === c && p.look() === ${json(names[0])}; out.panel = document.querySelectorAll("fx-panel").length === 1 && p.panel.$("section").hidden;
for (const name in fxLooks) fx({ look: name }); fx({ look: "none", lut: ${json(cube(2, (c) => c))} }); await p.ready; out.right = out.wrong = 0; p.drawn = () => { s.drawImage(p.canvas, 0, 0, 40, 30, 0, 0, 4, 3); const o = s.getImageData(1, 1, 1, 1).data; if (last.every((v, i) => Math.abs(v - o[i]) <= 2)) out.right++; else out.wrong++; }; await until(() => out.right + out.wrong > 20); send(out);
</script>`);
  T.assert(o.more === "fx,fxLooks", "the page gets no names but fx and fxLooks: " + o.more); T.assert(o.shown && o.panel, "a canvas that a module makes after the three lines is found, called from the page's head too, with one panel: " + json(o)); T.assert(o.right > 15 && o.wrong === 0, `and every frame of it is there at once, ${o.right} right and ${o.wrong} wrong`); T.assert(o.said === "", "a page that hasn't heard it before reads every look without a word: " + o.said);
}
{ // what else can meet it on a page
  const lines = '<script src="looks.js"></script><script src="fx.js"></script>', one = (o, word) => o.said.startsWith("warn: fx: ") && !o.said.includes(" | ") && o.said.includes(word); let o = await elsewhere(`<script>var fx = [1, 2];</script>${lines}<script>send({ mine: fx.length === 2 });</script>`); T.assert(o.mine && one(o, 'called "fx" already'), "an fx of the page's own stays, with a word about it: " + json(o));
  o = await elsewhere(`${lines}<script>const was = fx;</script>${lines}<script>send({ same: fx === was });</script>`); T.assert(o.same && !o.said, "loaded twice it's there once: " + json(o));
  o = await elsewhere(`<script src="fx.js"></script><script>const p = fx({ look: "Film", glow: 0.2, panel: false }); send({ glow: p.glow });</script>`); T.assert(o.glow === 0.2 && one(o, 'no look "Film". looks.js isn\'t'), "without looks.js, or with a slip of the pen in it, only the looks are missing: " + json(o));
  o = await elsewhere(`${lines}<script>fx();</script></head><body><canvas id="c"></canvas><script>c.getContext("2d").fillRect(0, 0, 9, 9); setTimeout(() => send({ panels: document.querySelectorAll("fx-panel").length, shown: !!fx().shown }), 400);</script>`); T.assert(o.panels === 1 && !o.shown && !o.said, "called from a page's head, with nothing set, there's a panel to set something with: " + json(o));
}
quiet("they're all caught");

// ---- it lies on the canvas wherever that goes, over it and under what the page lays on top
const box = stage(10, 10, "left:300px;top:300px;width:400px;height:300px;background:#223", "div"), c = document.createElement("canvas"), hud = document.createElement("b"); c.width = 100; c.height = 50; box.append(c, hud); hud.textContent = "HUD"; hud.style.cssText = "position:absolute;left:4px;top:4px;width:120px;height:80px"; const x = c.getContext("2d"); x.fillStyle = "#c84"; x.fillRect(0, 0, 100, 50);
const q = fx(c, { exposure: 0.4, panel: false }), on = async (what, css, parent = "", inner = [0, 0, 0, 0]) => {
  c.style.cssText = css; box.style.transform = parent; await T.frames(4); const r = c.getBoundingClientRect(), o = q.canvas.getBoundingClientRect(), k = parent ? 0.5 : 1;
  T.assert(q.shown && near([o.left, o.top, o.right, o.bottom], [r.left + inner[3] * k, r.top + inner[0] * k, r.right - inner[1] * k, r.bottom - inner[2] * k], 0.6), `${what}: it lies on the picture: ${[o.left, o.top, o.width, o.height].map((v) => v.toFixed(1))} on ${[r.left, r.top, r.width, r.height].map((v) => v.toFixed(1))}`);
  T.assert(Math.abs(q.canvas.width - o.width * Math.max(1, Math.min(devicePixelRatio, 2))) <= 1, what + ": with as many pixels as it's shown in: " + q.canvas.width);
  // in this order from the top, once it can be hit: the page's words, ours, the canvas
  q.host.style.setProperty("pointer-events", "auto", "important"); const h = hud.getBoundingClientRect(), all = document.elementsFromPoint((Math.max(h.left, r.left) + Math.min(h.right, r.right)) / 2, (Math.max(h.top, r.top) + Math.min(h.bottom, r.bottom)) / 2), order = [hud, q.host, c].map((e) => all.indexOf(e)); q.host.style.setProperty("pointer-events", "none", "important");
  T.assert(order[1] >= 0 && order[2] > order[1] && order[0] >= 0 && order[0] < order[1], what + ": above the canvas, below the words on it: " + order);
};
await T.until(() => q.shown, 5000, "a canvas in a box is caught"); await on("as it stands", "display:block;width:auto;height:auto"); await on("stretched by CSS", "display:block;width:333px;height:200px"); await on("moved", "display:block;width:200px;height:100px;margin:31px 0 0 47px"); await on("with a place of its own", "position:absolute;left:1px;top:2px;width:220px;height:110px");
await on("in the middle by a transform", "position:absolute;left:50%;top:50%;transform:translate(-50%,-50%) scale(1.5);width:260px;height:180px"); await on("with a border", "display:block;border:solid red;border-width:7px 3px 2px 11px;padding:3px 5px;width:200px;height:100px", "", [10, 8, 5, 16]); await on("in a box half as big", "display:block;width:300px;height:200px;margin:22px 0 0 34px", "scale(0.5)");
c.width = 200; c.height = 120; x.fillStyle = "#48c"; x.fillRect(0, 0, 200, 120); await on("with more pixels", "display:block;width:auto;height:auto"); { const o = px(seen(q), 100, 60, q.canvas.width); T.assert(o[2] > o[0] + 60, "and the new picture on it: " + o); }
c.style.display = "none"; await T.frames(3); T.assert(!q.shown, "hidden with it"); c.style.cssText = "display:block;width:auto;height:auto"; await T.frames(3); T.assert(q.shown, "and back with it");
{ // a canvas one can see through: what's behind it gets the effect too, or, if that can't be known, the page's own canvas makes way meanwhile
  x.clearRect(0, 0, 200, 120); x.fillStyle = "#f00"; x.fillRect(0, 0, 40, 120); q.look("none"); q.set({ saturation: -1, exposure: 0.01 }); box.style.background = "#00c060"; await T.frames(24); let o = px(seen(q), 150, 60, 200); T.assert(Math.max(...o) - Math.min(...o) <= 2 && light(o) > 60 && q.canvas && getComputedStyle(c).opacity === "1", "one colour behind it gets grey with it: " + o);
  box.style.background = "linear-gradient(90deg, #000 0%, #00f 100%)"; await T.frames(24); o = [60, 190].map((at_) => light(px(seen(q), at_, 60, 200))); T.assert(o[1] > o[0] + 6 && Math.abs(px(seen(q), 190, 60, 200)[2] - px(seen(q), 190, 60, 200)[0]) <= 2, "a gradient too: " + o);
  const under = document.createElement("i"); under.style.cssText = "position:absolute;left:0;top:0;width:200px;height:120px;background:#fa0"; box.prepend(under); c.style.position = "relative"; await T.frames(24); T.assert(q.shown && getComputedStyle(c).opacity === "0", "with something else behind it the page's canvas makes way"); q.off(); await T.frames(3); T.assert(getComputedStyle(c).opacity === "1" && !c.getAttribute("style").includes("opacity"), "and is back when it's off"); q.on();
  under.remove(); await T.frames(24); T.assert(q.shown && getComputedStyle(c).opacity === "1", "with that gone it's known again");
}
{ const l = q.gl.getExtension("WEBGL_lose_context"); await T.frames(3); l.loseContext(); await T.wait(80); T.assert(!q.shown, "when the graphics chip lets go of it, the page shows as it is"); l.restoreContext(); await T.until(() => q.shown, 4000, "and it comes back by itself"); quiet("that goes"); }
q.remove(); box.remove();

// ---- a picture on the page, not only a canvas
{ const img = stage(W, H, "left:400px", "img"); img.src = scene.toDataURL(); await img.decode(); const r = fx(img, { saturation: -1, panel: false }); await T.until(() => r.shown, 3000, "an img gets them too"); const o = px(seen(r), ...ORANGE); T.assert(Math.max(...o) - Math.min(...o) <= 2, "it's grey: " + o); r.remove(); img.remove(); }

// ---- a click still reaches the page's canvas
const own = document.querySelector("#scene"), was = lanterns.length; T.assert(picture.el === own, "the page's picture is still the one on its biggest canvas");
await T.tap(...T.at(0.3, 0.3)); T.assert(lanterns.length === was + 1, "a click goes through to the canvas beneath");

// ---- the panel, on the picture that stands still
fx(scene, { look: "Test Grey", panel: "bottom left, open" }); { const h = p.panel.host; fx(scene, { panel: "bottom left, open", look: "none" }); T.assert(p.panel.host === h, "a panel asked for again stays the one it is"); }
const panel = p.panel, find = (sel) => panel.root.querySelector(sel), at0 = panel.host.getBoundingClientRect(), top0 = picture.panel.host.getBoundingClientRect();
T.assert(top0.right > innerWidth - 20 && top0.top < 20 && top0.bottom <= innerHeight && at0.left < 20 && at0.bottom > innerHeight - 20 && at0.top >= 0, "a panel stands in its corner, all of it on the page");
T.assert(!find("section").hidden && picture.panel.$("section").hidden && !picture.panel.$(".tab").hidden, "open where that's asked for, else its small button, as long as it would lie on the picture");
const press = async (el, from = 0.5, ...to) => { // as a mouse does: down, moves, up, click
  const r = el.getBoundingClientRect(), ev = (type, k, C = MouseEvent) => el.dispatchEvent(new C(type, { clientX: r.left + r.width * k, clientY: r.top + r.height / 2, bubbles: true, cancelable: true, composed: true, pointerId: 1, pointerType: "mouse", buttons: /up|click/.test(type) ? 0 : 1 })), end = to.at(-1) ?? from;
  ev("pointerdown", from, PointerEvent); const stays = !ev("mousedown", from); for (const k of to) ev("pointermove", k, PointerEvent); await T.frames(3); const shown = p.shown; ev("pointerup", end, PointerEvent); ev("mouseup", end); ev("click", end); await T.frames(3); return { stays, shown };
};
{ // it moves the picture; the page's keys, focus and shots aren't touched
  let keys = 0, hits = 0; const k = () => keys++, h = () => hits++, all = ["pointerdown", "mousedown", "click"]; addEventListener("keydown", k); all.forEach((t) => addEventListener(t, h)); own.tabIndex = 0; own.focus();
  const before = seen(p), a = await press(find('[data-k="exposure"] a'), 0.5, 0.6, 0.8); T.assert(Math.abs(p.exposure - 1.2) < 0.03, "a slider is dragged: " + p.exposure); T.assert(mean(seen(p), before) > 10, "and the picture goes with it");
  T.assert(a.stays && document.activeElement === own, "the focus stays with the page"); await T.key("Space"); await T.key("ArrowRight"); T.assert(keys === 2 && Math.abs(p.exposure - 1.2) < 0.03, "and so do its keys"); T.assert(hits === 0, "a press on the panel is no shot in the game");
  removeEventListener("keydown", k); all.forEach((t) => removeEventListener(t, h)); own.blur(); own.removeAttribute("tabindex");
  await press([...find(".looks").children].find((b) => b.textContent === "Test Grey")); T.assert(p.look() === "Test Grey", "a look is picked"); { const b0 = find(".looks button"); p.set({ glow: 0.31 }); await T.frames(2); T.assert(find(".looks button") === b0, "the buttons stay while a page changes numbers"); p.look("Test Grey"); } await press(find('[data-p="amber"]')); T.assert(p.palette === "amber" && p.dither === 1, "and a palette");
  const b = await press(find(".was")); T.assert(!b.shown && p.shown, "held, the button shows the picture without them"); await press(find("details:not([open]) summary")); T.assert(find("details:nth-of-type(2)").open, "a group of sliders opens"); await press(find(".fold")); T.assert(find("section").hidden && !find(".tab").hidden, "it folds up"); await press(find(".tab")); T.assert(!find("section").hidden, "and out");
}
{ // by itself it opens only beside a picture, and what somebody did with it stays
  const small = stage(300, 200, "left:200px"), x = small.getContext("2d"), wide = innerWidth; x.fillStyle = "#c84"; x.fillRect(0, 0, 300, 200); let q = fx(small, { vignette: 0.3 }); const open = () => !q.panel.$("section").hidden, tap = async (sel) => { await press(q.panel.$(sel)); };
  T.assert(!open(), "it starts as its button"); await T.until(open, 3000, "with room beside the picture it opens by itself"); T.assert(q.panel.host.getBoundingClientRect().left >= small.getBoundingClientRect().right, "and lies beside it");
  small.style.width = wide - 220 + "px"; await T.until(() => !open(), 2000, "when the picture grows below it it folds up"); small.style.width = "300px"; await T.wait(700); T.assert(!open(), "and doesn't jump up again"); await tap(".tab"); small.style.width = wide - 220 + "px"; await T.wait(300); T.assert(open(), "opened by hand it stays, on the picture too");
  q.remove(); small.style.width = "300px"; q = fx(small, { vignette: 0.3 }); await T.until(open, 3000, "another opens too"); await tap(".fold"); await T.wait(700); T.assert(!open(), "folded by hand it stays folded"); fx(small, { panel: "folded" }); await T.wait(700); T.assert(!open(), "as does one that's asked for folded"); q.remove(); small.remove();
}
{ // Copy gives a block for looks.js that brings the same picture back
  let copied = ""; const clip = (f) => Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: f } }); clip(async (t) => { copied = t; }); await press(find('[data-k="vignette"] a'), 0.3); await press(find(".copy"));
  const mine = new Function(`return {\n${copied}\n};`)(), name = Object.keys(mine)[0], had = seen(p); T.assert(name === "Test Grey 2" && mine[name].saturation === -1 && mine[name].palette === "amber" && !("pixels" in mine[name]) && !("strength" in mine[name]), "it holds what has been changed, and no more: " + copied);
  p.look("none"); p.set({ looks: mine, look: name }); T.assert(most(seen(p), had) === 0, "and brings the same picture back");
  clip(async () => { throw new Error("refused"); }); document.execCommand = () => false; await press(find(".copy")); const t = find("textarea"); T.assert(!t.hidden && t.value === panel.block() && t.selectionStart === 0 && t.selectionEnd === t.value.length, "where the clipboard is refused the block stands there, marked"); await press(find(".looks button")); T.assert(t.hidden, "until something else is pressed"); delete document.execCommand; delete navigator.clipboard;
  await press(find(".reset")); T.assert(!p.look() && !p.active(), "Reset brings back what the page began with: here nothing"); fx({ look: "none" }); fx({ exposure: 1 }); await press(picture.panel.$(".reset")); T.assert(picture.look() === began.look && json(picture.values()) === began.values, "and there its look, not what the page changed since");
}
{ // a colour table goes into the block itself, in few letters, and comes back out of it as it was: whatever its steps, curves and range
  const c = stage(190, 190, "left:200px"), x = c.getContext("2d"), all = x.createImageData(190, 190); all.data.forEach((_, i) => { all.data[i] = i % 4 === 3 ? 255 : Math.floor(i / 4 / 33 ** (i % 4)) % 33 * 255 / 32; }); x.putImageData(all, 0, 0); // colours from everywhere
  const q = fx(c, { panel: "open" }), there = async (o) => { q.look("none"); q.set(o); await q.ready; return seen(q); }, block = () => { const text = q.panel.block(), mine = new Function(`return {\n${text}\n};`)(), name = Object.keys(mine)[0]; return { text, mine, name, lut: mine[name].lut }; };
  let seed = 7; const wild = () => [0, 0, 0].map(() => (seed = seed * 16807 % 2147483647) / 2147483647), soft = (c) => c.map((v, i) => 0.9 * v * v * (3 - 2 * v) + 0.1 * c[(i + 1) % 3]), bend = [0, 0.1, 0.7, 0.9, 1], three = (v) => Array(3).fill(v.toFixed(6)).join(" ");
  const curved = `LUT_1D_SIZE 64\n${curve(64, (t) => 2 * Math.max(0, t * 1.75 - 0.25) ** 1.4 / 1.5 ** 1.4).split("\r\n").slice(2).join("\n")}\n${cube(5, ([r, g, b]) => [bend[r * 4] * 0.9 + bend[g * 4] * 0.1, bend[g * 4], bend[b * 4] * 0.8 + bend[r * 4] * 0.2], `DOMAIN_MIN ${three(-0.25)}\nDOMAIN_MAX ${three(1.5)}\nLUT_3D_INPUT_RANGE 0 2\n`)}`;
  for (const [what, lut, steps, long] of [["a soft one of 65 steps", cube(65, soft), 17, 20000], ["a wild one of 21 steps", cube(21, wild), 21, 38000], ["a wild one of 33 steps", cube(33, wild), 33, 144000], ["one with curves and a DOMAIN", curved, 33, 144000]]) {
    const had = await there({ lut, lutStrength: 0.9 }), { text, mine, name, lut: line } = block(); T.assert(line.startsWith(`cube:${steps}:Test:`) && line.length < long && /,\n    lut: "cube:\d+:Test:[\w+/]+=*",\n  },$/.test(text) && text.split("lut:").length === 2 && !text.includes("Coarser"), `${what} is a line of ${steps} steps, by itself at the block's end: ${line.length} letters, ${text.slice(0, 90)}`);
    T.assert(/^Test( \d+)?$/.test(name) && !(name in q.looks) && mine[name].lutStrength === 0.9, "its look has the table's name, one that isn't taken: " + name); const now = await there({ looks: mine, look: name }); T.assert(q.lut === line && most(now, had) <= 2 && mean(now, had) < 0.4, `${what} is the same there and back: ${most(now, had)} of 255 at most, ${mean(now, had).toFixed(3)} in the mean`);
    T.assert(mean(now, read(c)) > 3 && block().lut === line, "it shows, and copied again it's the same line"); await T.frames(2); T.assert(q.panel.$("header i").textContent === name, "and the panel calls it by its name, unchanged: " + q.panel.$("header i").textContent);
  }
  { await there({ lut: cube(40, wild) }); const { text } = block(); T.assert(/\n    \/\/ Coarser than its file, and up to 1\d\d of 255 off in places\. .*lut: "Test\.cube".*\n    lut: "cube:33:/.test(text), "one that's finer than fits says so in the block: " + text.slice(0, 200)); }
  { const odd = new File([cube(2, (c) => c.map((v) => 1 - v))], names[0].toUpperCase() + '.cube'), worse = new File([cube(2, wild)], 'My "odd": \\ `été`</script>.cube'); await there({ lut: odd }); let b = block(); await there({ looks: b.mine, look: b.name }); T.assert(q.look() === b.name && b.name !== names[0].toUpperCase(), `a table called as a look is gets a name of its own: ${b.name}`);
    await there({ look: names[0], lut: worse }); b = block(); T.assert(b.name === "My odd été script" && b.lut.startsWith("cube:2:My odd été script:"), "nothing in a file's name breaks the line: " + b.lut); await there({ looks: b.mine, look: b.name }); await T.frames(2); T.assert(q.panel.$(".file").textContent === b.name, "and the panel shows it: " + q.panel.$(".file").textContent); q.set({ grain: 0.2 }); T.assert(block().name === b.name + " 2" && block().lut === b.lut, "changed it's a second one with the same table"); }
  { // pressed while the table is still on its way
    const real_ = window.fetch; let copied = "", come; Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async (t) => { copied = t; } } }); window.fetch = () => new Promise((r) => { come = () => r(new Response(cube(2, (c) => c))); }); q.look("none"); q.set({ lut: "looks/late one.cube" }); await press(q.panel.$(".copy")); T.assert(!copied, "Copy waits for it"); come(); await T.until(() => copied, 3000, "and then gives it"); T.assert(copied.includes('"late one": {') && copied.includes('lut: "cube:2:late one:'), "whole: " + copied); window.fetch = real_; delete navigator.clipboard;
  }
  { // pasted into looks.js it's a look like the others, on a page that has never seen the file, and asks for none
    const had = await there({ lut: cube(21, wild), exposure: 0.2 }), { text, name } = block(), at_ = [95, 60], o = await elsewhere(`<script src="looks.js"></script><script>Object.assign(fxLooks, {\n${text}\n}); window.fetch = () => said.push("a fetch");</script><script src="fx.js"></script></head><body><canvas id="c" width="190" height="190"></canvas><script>const x = c.getContext("2d"), all = x.createImageData(190, 190); all.data.set(${json([...px(all.data, ...at_, 190), 255])}, 0); for (let i = 4; i < all.data.length; i++) all.data[i] = all.data[i - 4]; x.putImageData(all, 0, 0);
const p = fx({ look: ${json(name)}, panel: "folded" }); p.ready.then(() => { const s = document.createElement("canvas").getContext("2d"); s.drawImage(p.draw(1), 0, 0); send({ look: p.look(), listed: [...p.panel.$(".looks").children].some((b) => b.textContent === ${json(name)}), px: [...s.getImageData(${at_}, 1, 1).data].slice(0, 3) }); });</script>`);
    T.assert(o.said === "" && o.look === name && o.listed && near(o.px, px(had, ...at_, 190), 2), "a look with a table in it, pasted into looks.js, shows it without the file: " + json(o) + " for " + px(had, ...at_, 190));
  }
  q.remove(); c.remove();
}
quiet("the panel works");

// ---- taken away, it leaves the page as it was
p.remove(); scene.remove(); T.assert(document.querySelectorAll("fx-picture, fx-panel").length === 2, "what belongs to one picture goes with it, the other's stays"); picture.remove();
T.assert(!document.querySelector("fx-picture, fx-panel") && own.getAttributeNames().sort().join() === "height,id,width" && !own.getAnimations().length, "nothing of it is left on the page");
T.assert([WebGLRenderingContext, WebGL2RenderingContext].every((C) => /native code/.test(C.prototype.clear) && /native code/.test(C.prototype.drawArrays)), "nor in the browser's own functions");
const one = read(own, 64, 40).slice(); await T.wait(300); T.assert(mean(read(own, 64, 40), one) > 0.05, "and the page draws on"); quiet("all of it goes");
{ // should it ever fail, it goes, isn't tried again, and the page's own code goes on
  const q = fx(own, { grain: 0.2, panel: false }); await T.until(() => q.shown, 3000, "it can begin anew"); q.turn = () => { throw new Error("made up"); }; T.assert(q.draw() === q.canvas && !q.host.isConnected, "a fault doesn't reach the page"); told("that", "made up");
  T.assert(fx({ glow: 0.3 }) === q && !document.querySelector("fx-picture, fx-panel") && getComputedStyle(own).opacity === "1", "and the page shows as it is"); quiet("later calls pass");
}
{ // the scene makes room for a picture of the person's own
  const c = document.createElement("canvas"), x = c.getContext("2d"), pick = document.querySelector("input[type=file]"), had = new DataTransfer(); c.width = 60; c.height = 40; x.fillStyle = "#20c040"; x.fillRect(0, 0, 60, 40);
  had.items.add(new File([await new Promise((ok) => c.toBlob(ok))], "mine.png", { type: "image/png" })); pick.files = had.files; pick.dispatchEvent(new Event("change", { bubbles: true }));
  const middle = () => px(read(own, 64, 40), 32, 20, 64); await T.until(() => near(middle(), [32, 192, 64], 3), 4000, "a picture that's opened takes the scene's place: " + middle()); T.assert(document.querySelector("p").textContent === "mine.png. Open another", "and is named");
  had.items.clear(); had.items.add(new File(["no picture"], "odd.png", { type: "image/png" })); pick.files = had.files; pick.dispatchEvent(new Event("change")); await T.until(() => /^odd\.png can't be shown/.test(document.querySelector("p").textContent), 4000, "one that isn't a picture is said to be none"); T.assert(near(middle(), [32, 192, 64], 3), "and the one before stays"); quiet("a picture of one's own is shown");
}
Object.assign(console, real); return `${names.length} looks, ${Object.keys(NUMBERS).length} numbers, ${Object.keys(PALETTES).length} palettes; the plain picture differs by ${most(off, plain)} of 255 at most`;
