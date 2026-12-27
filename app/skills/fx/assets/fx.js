// fx.js: Chimera's picture effects, for the skill fx. Chimera puts it beside the page: don't change it.
// It draws the page's canvas (2D, WebGL, WebGPU), picture or video once more, through one shader, on a canvas of its own
// right above it. The page draws, and takes clicks and keys, as before. A plain script, so that it also runs where a page is
// opened by its file; all it gives the page is the function fx. How to use it stands in the skill "fx", the looks in looks.js.
// Random numbers after pcg3d (Jarzynski and Olano), colours compared in OKLab (Björn Ottosson).
(() => {
'use strict';
const there = typeof fx === 'undefined' ? null : fx;
if (there && !there.nodeType) { // loaded twice, or the page has something of that name, which it needs
  if (!there.NUMBERS) console.warn('fx: something of the page\'s own is called "fx" already, so the effects can\'t be reached by that name. Give the page\'s own another one.'); return;
}

// ---- what can be set
/** Every number: its name in the panel, the least, the most, what `true` means, and other words for it. */
const NUMBERS = {
  strength: ['Strength', 0, 1, 1, 'amount intensity opacity mix blend'], // of the whole look
  exposure: ['Exposure', -2, 2, .5, 'brightness brighten gain ev'], contrast: ['Contrast', -1, 1, .3], saturation: ['Saturation', -1, 1, .3, 'saturate sat vibrance'], warmth: ['Warmth', -1, 1, .4, 'warm temperature temp whitebalance'], tint: ['Green, magenta', -1, 1, .3, 'magenta greenmagenta'],
  fade: ['Faded blacks', 0, 1, .4, 'faded matte lift liftedblacks'], tone: ['Two colours', 0, 1, .3, 'splittone splittoning duotone toning'], lutStrength: ['Colour table', 0, 1, 1, 'lutamount lutmix lutintensity lutopacity'],
  glow: ['Glow', 0, 1, .4, 'bloom halo halation'], soft: ['Soft focus', 0, 1, .4, 'softness softfocus blur diffusion'], fringe: ['Colour fringe', 0, 1, .3, 'chromatic chromaticaberration aberration rgbshift rgbsplit colorfringe'], vignette: ['Dark corners', 0, 1, .4, 'vignetting darkcorners'], grain: ['Grain', 0, 1, .3, 'noise filmgrain'],
  pixels: ['Pixel size', 0, 24, 4, 'pixelsize pixelate pixelation pixel pixelated mosaic'], dither: ['Dither', 0, 1, 1, 'dithering'], halftone: ['Black dots', 0, 1, 1, 'dots blackdots newspaper'], print: ['Colour print', 0, 1, 1, 'cmyk cmykhalftone colorhalftone fourcolor fourcolorprint risograph'],
  dotSize: ['Dot size', 3, 20, 6, 'cellsize cell dotpitch halftonesize'], outline: ['Ink outlines', 0, 1, .8, 'outlines ink inkoutline inkoutlines edge edges'], bands: ['Flat colours', 0, 12, 5, 'posterize posterise levels celshading cel'],
  letters: ['Letters', 0, 1, 1, 'ascii asciiart textart textmode'], letterSize: ['Letter size', 5, 32, 12, 'fontsize charsize charactersize asciisize'], letterEdges: ['On edges', 0, 1, .6, 'edgeletters asciiedges'],
  scanlines: ['Scan lines', 0, 1, .5, 'scanline crt'], curve: ['Curved screen', 0, 1, .4, 'curvature barrel bulge screencurve'], tape: ['Video tape', 0, 1, .5, 'vhs glitch tracking'],
};
const GROUPS = { 'Light and colour': 'exposure contrast saturation warmth tint fade tone', Lens: 'glow soft fringe vignette grain', 'Pixels, print and ink': 'pixels dither halftone print dotSize outline bands', 'Letters (ASCII)': 'letters letterSize letterEdges', 'Old screens': 'scanlines curve tape' };
/** The picture as the page draws it. */
const PLAIN = { ...Object.fromEntries(Object.keys(NUMBERS).map((k) => [k, 0])), strength: 1, lutStrength: 1, dotSize: 6, letterSize: 12, letterEdges: .6, signs: 'classic', letterColor: 'own', ground: '#0b0d10', shadows: '#16233c', highlights: '#ffe2b0', outlineColor: '#14161a', palette: 'own', pattern: 'bayer', lut: '' };
/** The dither's colours. A / before the first: one ramp from dark to light, picked by brightness alone. */
const PALETTES = {
  own: '', '1bit': '/111111 f4f1ea', gameboy: '/0f380f 306230 7f9f17 c2d24a', pocket: '/1a1c1a 52584c 98a18e dce2d3', amber: '/120902 5c2d06 c86e0c ffbe4f', 'green-crt': '/041208 0d4a1e 26a34a 9dff9e',
  blueprint: '/0a1d37 17467a 4f8fc0 eaf4fc', sepia: '/1f1610 5c4130 a98567 efe4d2', noir: '/0d0e0f 3a3c40 8c8d88 e8e8e4', 'noir-red': '0d0e0f 2d2f33 9a9a95 e8e8e4 d83226', paper: '1b1a18 d8432e 2c5aa0 e8b339 f2ebd9',
  thermal: '/080620 4f127b c92a55 f78d1e fcf7b0', sunset: '120a24 4a154b b8255f f46036 ffd166 fff5d6', vapor: '14102b 412e6e ff6ec7 4deeea f6f2ff', cga: '000000 55ffff ff55ff ffffff',
  pico8: '000000 1d2b53 7e2553 008751 ab5236 5f574f c2c3c7 fff1e8 ff004d ffa300 ffec27 00e436 29adff 83769c ff77a8 ffccaa',
};
const PATTERNS = ['bayer', 'fine', 'noise', 'lines'];
const light = (c) => c[0] * .2126 + c[1] * .7152 + c[2] * .0722;
/** The letters' signs, in any order: each picture's shade gets the one that covers as much of its place. */
const SIGNS = { classic: ' .,:;-~=+*oxO#%8&@', blocks: ' \u2591\u2592\u2593\u2588', binary: ' 01', hex: ' 0123456789abcdef', dots: ' \u00b7\u2022\u25cf', lines: ' \u00b7-=\u2261#', stars: ' \u00b7+*\u2736\u2605', maths: ' \u00b7\u2212+\u00d7\u00f7=\u2260\u221e\u2211\u220f\u222b\u221a' };
const ALSO = {
  shadows: 'shadow shadowcolor shadowscolor shadowtint darkcolor', highlights: 'highlight highlightcolor highlightscolor highlighttint lightcolor', outlineColor: 'inkcolor edgecolor', lut: 'cube lutfile luturl',
  palette: 'colors palettename ditherpalette', pattern: 'method ditherpattern algorithm',
  signs: 'chars characters charset characterset glyphs ramp sign', letterColor: 'lettercolour asciicolor textcolor charcolor', ground: 'groundcolor background backgroundcolor papercolor',
};
const plainName = (s) => String(s).toLowerCase().replace(/colour/g, 'color').replace(/[^a-z0-9]/g, ''), NAMES = {};
for (const k in PLAIN) for (const w of `${k} ${(NUMBERS[k] || [])[4] || ALSO[k] || ''}`.split(' ')) NAMES[plainName(w)] = k;
const find = (list, name) => { // a name among others, whatever its capitals, spaces and dashes; else one it's part of
  const n = plainName(name), all = Object.keys(list);
  return all.find((k) => plainName(k) === n) || (n.length > 2 && all.find((k) => { const m = plainName(k); return m.length > 2 && (m.includes(n) || n.includes(m)); })) || '';
};
const told = new Set(), tell = (s) => { if (!told.has(s)) { told.add(s); console.warn('fx: ' + s); } }; // each thing once
const hold = (v, a, b) => Math.min(b, Math.max(a, v)), json = JSON.stringify;

const dab = document.createElement('canvas').getContext('2d', { willReadFrequently: true }); dab.canvas.width = dab.canvas.height = 256;
/** Any CSS colour, or [r, g, b], as [r, g, b, a] from 0 to 255; null when it's none. */
function colour(c) {
  if (Array.isArray(c)) { const k = Math.max(...c) <= 1 ? 255 : 1; c = `rgb(${c.slice(0, 3).map((v) => Math.round(v * k))})`; }
  dab.fillStyle = '#000'; dab.fillStyle = c; const a = dab.fillStyle; dab.fillStyle = '#fff'; dab.fillStyle = c; if (a !== dab.fillStyle) return null;
  dab.setTransform(1, 0, 0, 1, 0, 0); dab.clearRect(0, 0, 1, 1); dab.fillRect(0, 0, 1, 1); return [...dab.getImageData(0, 0, 1, 1).data];
}
const hex = (c) => '#' + c.slice(0, 3).map((v) => v.toString(16).padStart(2, '0')).join(''), rgb = (h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16) / 255);

/** What a page or a look asks for, in our own names and within what's possible. */
function read(asked) {
  const out = {}, odd = [];
  for (let [name, v] of Object.entries(asked || {})) {
    const p = plainName(name); let k = NAMES[p] || NAMES[p.replace(/(strength|amount|intensity|level|value|effect)$/, '')];
    if (!k) { odd.push(`"${name}"`); continue; }
    if (v === undefined || v === null) continue;
    if (typeof v === 'object' && !Array.isArray(v) && !(v instanceof Blob)) v = v.strength ?? v.amount ?? v.intensity ?? v.value ?? v.size ?? true; // { vignette: { amount: 0.4 } }
    if (k === 'outline' && typeof v === 'string' && isNaN(parseFloat(v))) k = 'outlineColor'; // ink: "#fff"
    const N = NUMBERS[k];
    if (N) {
      if (v === true) v = N[3]; else if (v === false) v = PLAIN[k]; else if (typeof v === 'string') v = parseFloat(v) / (v.trim().endsWith('%') ? 100 : 1);
      if (!Number.isFinite(v)) { tell(`${name} needs a number from ${N[1]} to ${N[2]}.`); continue; }
      if (v > 1 && /contrast|saturation/.test(k)) v -= 1; else if (v > .5 && /^bright/.test(p)) v = Math.log2(v); // as CSS filters count: 1.2 is a fifth more
      out[k] = hold(v, N[1], N[2]);
    } else if (k === 'palette') {
      if (Array.isArray(v)) { v = v.map(colour).filter(Boolean).slice(0, 32).map(hex); if (v.length > 1) out[k] = v; else tell('a palette needs two colours or more.'); }
      else { v = v === false || /^(none|off)$/i.test(v) ? 'own' : find(PALETTES, v) || tell(`there's no palette "${v}". They are: ${Object.keys(PALETTES).join(', ')}, or a list of colours.`); if (v) out[k] = v; }
    } else if (k === 'pattern') out[k] = PATTERNS.find((w) => plainName(v).includes(w)) || 'bayer';
    else if (k === 'signs') { v = Array.isArray(v) ? v.join('') : String(v); out[k] = SIGNS[v.toLowerCase()] ? v.toLowerCase() : [...new Set(v)].length > 1 ? v : tell('signs needs two different ones or more, or one of these names: ' + Object.keys(SIGNS).join(', ') + '.') || 'classic'; }
    else if (k === 'letterColor' && (v === true || v === false || /^(own|picture|original|colou?r|none|)$/i.test(v))) out[k] = 'own';
    else if (k === 'lut') out[k] = !v ? '' : /\n/.test(v) ? new File([v], (/^\s*TITLE\s+"?([^"\r\n]+)/m.exec(v) || [0, 'colours'])[1].replace(/\.cube$/i, '') + '.cube') : v; // its text, its address or a file
    else { const c = colour(v); if (c) out[k] = hex(c); else tell(`${name}: "${v}" isn't a colour.`); }
  }
  if (odd.length) tell(`${odd.join(', ')}: no such effect, so it's left out. They are: ${Object.keys(PLAIN).join(', ')}.`);
  if (out.palette && out.palette !== 'own' && !('dither' in out)) out.dither = 1; // a palette alone means: use it
  if ((out.signs || out.letterColor) && !('letters' in out)) out.letters = 1;
  return out;
}

// ---- colour tables (.cube)
const SHORT = /^\s*cube:(\d+):([^:]*):([^]*)$/i, itself = (v) => /^\s*cube:/i.test(v); // "cube:", its steps, its name, its colours (see short)
/** Reads a colour table: a .cube file's text, with curves (1D), a cube (3D) or curves before a cube, and DOMAIN or INPUT_RANGE lines; or the short form that Copy writes. */
function readCube(text) {
  const brief = SHORT.exec(text), size = { 1: 0, 3: brief ? +brief[1] : 0 }, rows = [], no = (s) => { throw new Error(s); }; let lo = [0, 0, 0], hi = [1, 1, 1], range = [0, 1];
  if (brief) try { for (const c of atob(brief[3])) rows.push(c.charCodeAt(0) / 255); } catch { no('its long line of letters is damaged'); }
  for (const line of brief ? [] : String(text).split(/[\r\n]+/)) {
    const [word, ...rest] = line.replace(/#.*/, '').trim().toUpperCase().split(/\s+/), n = rest.map(Number), all = [n[0], n[1] ?? n[0], n[2] ?? n[0]]; if (!word) continue;
    if (/^[-+.\d]/.test(word)) { const c = [+word, n[0], n[1]]; if (!c.every(Number.isFinite)) no(`"${line.trim().slice(0, 40)}" isn't three numbers`); rows.push(...c); }
    else if (/^LUT_[13]D_SIZE$/.test(word)) size[word[4]] = n[0]; else if (word === 'DOMAIN_MIN') lo = all; else if (word === 'DOMAIN_MAX') hi = all;
    else if (word === 'LUT_1D_INPUT_RANGE') { lo = Array(3).fill(n[0]); hi = Array(3).fill(n[1]); } else if (word === 'LUT_3D_INPUT_RANGE') range = n;
    else if (!/^[A-Z_\d]+$/.test(word)) no(`"${line.trim().slice(0, 40)}" isn't a line of a .cube file`);
  }
  const n = size[1], m = size[3], count = n + m ** 3, fits = (v, most) => v === 0 || (Number.isInteger(v) && v > 1 && v <= most);
  if (!n && !m) no('it has no LUT_1D_SIZE or LUT_3D_SIZE line'); if (!fits(n, 16384) || !fits(m, 129)) no(`its size (${n || m}) isn't one a colour table can have`); if (rows.length !== count * 3) no(`it should have ${count} rows of colours, and has ${Math.floor(rows.length / 3)}`);
  if (!n && range.join() !== '0,1') { lo = Array(3).fill(range[0]); hi = Array(3).fill(range[1]); } if (![...hi, range[1]].every((v, i) => v > [...lo, range[0]][i])) no('its DOMAIN lines give no range');
  const four = (from, k, f) => { const out = new Float32Array(Math.max(k, 1) * 4); for (let i = 0; i < k * 3; i++) out[Math.floor(i / 3) * 4 + i % 3] = f(rows[from * 3 + i]); return out; };
  return { lo, hi, n, m, curves: four(0, n, (v) => (m ? (v - range[0]) / (range[1] - range[0]) : v)), cube: four(n, m ** 3, (v) => v) }; // what curves give before a cube is counted in the cube's own range
}
const part = [0, 0, 0];
/** What a table makes of the colour c, worked out as the shader does it (see looked, there), written into to. */
function made({ lo, hi, n, m, curves, cube }, c, to) {
  let at = 0, left = 1;
  for (let i = 0; i < 3; i++) {
    let v = hold((c[i] - lo[i]) / (hi[i] - lo[i]), 0, 1);
    if (n) { const q = v * (n - 1), k = Math.min(Math.floor(q), n - 2), a = curves[k * 4 + i]; v = hold(a + (curves[k * 4 + 4 + i] - a) * (q - k), 0, 1); }
    if (m) { const q = v * (m - 1), k = Math.min(Math.floor(q), m - 2); part[i] = q - k; at += 4 * k * m ** i; v = 0; } to[i] = v;
  }
  for (let j = 0; m && j < 4; j++) { // from corner to corner, each time along the side with the most left to go
    const a = part[1] > part[0] ? (part[2] > part[1] ? 2 : 1) : part[2] > part[0] ? 2 : 0, next = Math.max(part[a], 0);
    for (let i = 0; i < 3; i++) to[i] += (left - next) * cube[at + i]; left = next; part[a] = -1; at += 4 * m ** a;
  }
  for (let i = 0; i < 3; i++) to[i] = hold(to[i], 0, 1);
}
/**
 * A table as a line of text for looks.js: "cube:21:My grade:" and its colours over 0 to 1, three bytes each, in base64. In 17 steps
 * where that's within 1.5 of 255 at all of the table's own points. Else a plain cube of up to 33 steps keeps its own, since any
 * others lie beside the places where it bends; a finer one, or one with curves or a DOMAIN, gets 33. off: by how much of 255 it's off.
 */
function short(l, name) {
  const own = !l.n && l.m < 34 && json([l.lo, l.hi]) === '[[0,0,0],[1,1,1]]', a = [0, 0, 0], b = [0, 0, 0]; let text, off = 0;
  const each = (k, lo, hi, f) => { const c = [0, 0, 0]; for (let i = 0; i < k ** 3; i++) { for (let j = 0; j < 3; j++) c[j] = hold(lo[j] + Math.floor(i / k ** j) % k / (k - 1) * (hi[j] - lo[j]), 0, 1); f(c); } };
  for (const m of [17, own ? l.m : 33]) {
    if (own && m > l.m) continue; let s = ''; each(m, [0, 0, 0], [1, 1, 1], (c) => { made(l, c, a); for (const v of a) s += String.fromCharCode(Math.round(v * 255)); });
    const t = readCube(text = `cube:${m}:${name}:${btoa(s)}`); off = 0; each(l.n ? 65 : l.m, l.lo, l.hi, (c) => { made(l, c, a); made(t, c, b); for (let i = 0; i < 3; i++) off = Math.max(off, Math.abs(a[i] - b[i]) * 255); });
    if (off <= 1.5) break;
  }
  return { text, off };
}
const lutName = (v) => v.name || (itself(v) ? v.slice(0, 99).split(':')[2] || 'colours' : String(v).split('/').pop());
/** A table's name without what would break the line it goes into, whatever quotes stand around that. */
const cleaned = (name) => name.replace(/\.(cube|txt)$/i, '').replace(/[^\p{L}\p{N}._()&+%#-]+/gu, ' ').trim().slice(0, 60) || 'colours';
const tables = new Map(); // read so far
function table(v) { if (!tables.has(v)) { tables.set(v, load(v)); tables.get(v).catch(() => tables.delete(v)); } return tables.get(v); }
async function load(v) {
  if (v instanceof Blob || itself(v)) return readCube(v.text ? await v.text() : v);
  const at = new URL(v, document.baseURI); if (at.protocol === 'file:') throw new Error('a page that is opened by its file may not read the files beside it. Load it with the panel\'s button and press Copy: what that gives has the table itself in it, and works there too');
  const r = await fetch(at); if (!r.ok) throw new Error(`the server says ${r.status}`); return readCube(await r.text());
}
// ---- the shaders
const LAB = [[.4122214708, .2119034982, .0883024619, .5363325363, .6806995451, .2817188376, .0514459929, .1073969566, .6299787005], [.2104542553, 1.9779984951, .0259040371, .793617785, -2.428592205, .7827717662, -.0040720468, .4505937099, -.8086757660]];
const by = (m, v) => [0, 1, 2].map((i) => m[i] * v[0] + m[i + 3] * v[1] + m[i + 6] * v[2]), lab = (c) => by(LAB[1], by(LAB[0], c.map((x) => (x <= .04045 ? x / 12.92 : ((x + .055) / 1.055) ** 2.4))).map(Math.cbrt)); // as the shader's
const ORDER = Object.keys(NUMBERS), SEEN = `uniform sampler2D uS, uBd; uniform bool uSee; // the page's picture; what lies behind it where it's see-through, if that's known
vec4 full(vec4 c, vec2 p) { return uSee && c.a < 1. ? c + textureLod(uBd, p, 0.) * (1. - c.a) : c; }
`, HEAD = `#version 300 es
precision highp float; precision highp int; precision highp sampler2D; precision highp sampler3D;
float luma(vec3 c) { return dot(c, vec3(.2126, .7152, .0722)); }
vec3 lin(vec3 c) { return mix(c / 12.92, pow((max(c, 0.) + .055) / 1.055, vec3(2.4)), step(.04045, c)); }
vec3 dis(vec3 c) { return mix(c * 12.92, 1.055 * pow(max(c, 0.), vec3(1. / 2.4)) - .055, step(.0031308, c)); }
`, EACH = `#version 300 es
void main() { gl_Position = vec4(vec2(gl_VertexID & 1, gl_VertexID >> 1) * 4. - 1., 0., 1.); }`;

// The glow: what's bright in the picture (and for the soft focus all of it), made smaller and softer step by step...
const DOWN = HEAD + SEEN + `uniform sampler2D uB; uniform vec2 uPx; uniform vec4 uTake; out vec4 o; // glow, soft focus, how small the picture is read, whether it's the picture
vec3 take(vec2 p) {
  if (uTake.w < .5) return textureLod(uB, p, 0.).rgb;
  vec3 l = lin(full(textureLod(uS, p, uTake.z), p).rgb); return l * (uTake.x * smoothstep(.28, .95, max(l.r, max(l.g, l.b))) + uTake.y);
}
void main() { vec2 p = gl_FragCoord.xy * uPx, h = uPx * .5; o = vec4((take(p) * 4. + take(p - h) + take(p + h) + take(p + vec2(h.x, -h.y)) + take(p + vec2(-h.x, h.y))) / 8., 1.); }`;
// ... and put together again from the smallest up.
const UP = HEAD + `uniform sampler2D uB; uniform vec2 uPx, uSmall; out vec4 o;
void main() {
  vec2 p = gl_FragCoord.xy * uPx; vec3 s = vec3(0.);
  for (int y = -1; y < 2; y++) for (int x = -1; x < 2; x++) s += textureLod(uB, p + vec2(x, y) * uSmall, 0.).rgb * float((2 - abs(x)) * (2 - abs(y)));
  o = vec4(s / 16., 1.);
}`;

const MAIN = HEAD + SEEN + ORDER.map((k, i) => `#define ${k} V[${i >> 2}].${'xyzw'[i & 3]}\n`).join('') + `
uniform vec4 V[${Math.ceil(ORDER.length / 4)}]; uniform sampler2D uB, uL1; uniform sampler3D uL3; // the glow, the colour table's curves and its cube
uniform vec2 uSize, uSrc; uniform float uK, uT; uniform bool uSharp; // our size and the picture's in pixels, how many of ours make a CSS pixel, seconds; whether its pixels are to stay squares
uniform vec3 uShadow, uLight, uInk, uLo, uHi, uPal[32], uLab[32]; uniform vec4 uMany; uniform float uPattern; out vec4 o; // uMany: the palette's colours, whether it's a ramp, the curves' and the cube's size
uniform sampler2D uGl; uniform vec4 uCell; uniform vec3 uGround, uLetter, uSign[32]; uniform float uDark; // the signs side by side; a letter's width and height, how many there are, whether they have the picture's colours; how much of its place each covers; whether a light ground has a dark picture
#define uN ivec4(uMany)

uvec3 pcg(uvec3 v) { v = v * 1664525u + 1013904223u; v.x += v.y * v.z; v.y += v.z * v.x; v.z += v.x * v.y; v ^= v >> 16u; v.x += v.y * v.z; v.y += v.z * v.x; v.z += v.x * v.y; return v; }
vec3 rnd(vec2 p, float t) { return vec3(pcg(uvec3(ivec3(floor(vec3(p, t)) + 4096.)))) / 4294967295.; }

// ---- reading the picture: p from 0 to 1, from its top left; size in our pixels
vec4 at(vec2 p, float size) {
  float lod = log2(max(1., size * max(uSrc.x / uSize.x, uSrc.y / uSize.y))); if (uSharp && lod < .01) p = (floor(p * uSrc) + .5) / uSrc;
  return full(textureLod(uS, p, lod), p);
}
vec4 mean(vec2 p, float size) { // of a square this wide
  if (size < 1.5) return at(p, 1.);
  vec2 h = size * .25 / uSize; float s = size * .5; return .25 * (at(p - h, s) + at(p + h, s) + at(p + vec2(h.x, -h.y), s) + at(p + vec2(-h.x, h.y), s));
}
const vec3 GREY = vec3(.299, .587, .114); // a television's
const mat3 YIQ = mat3(.299, .596, .211, .587, -.274, -.523, .114, -.322, .312), RGB = mat3(1., 1., 1., .956, -.272, -1.106, .621, -.647, 1.703);
vec4 seen(vec2 p, vec2 d, float size) { // through the lens, and off the tape
  vec4 c = mean(p, size);
  if (fringe > 0.) { vec2 f = d * dot(d, d) * fringe * 5. * uK / uSize; c.r = mean(p - f, size).r; c.b = mean(p + f, size).b; }
  if (tape > 0.) { // brightness a little soft with a hard edge drawn after it, colour smeared to the right
    vec2 s = vec2(uK / uSize.x, 0.); float y = dot(c.rgb, GREY), l = dot(at(p - s * 1.6, uK).rgb, GREY), l2 = dot(at(p - s * 3.4, uK).rgb, GREY); vec3 q = vec3(0.); float w = 0.;
    for (int i = 0; i < 9; i++) { float f = float(i), k = exp(-f * f * .035); q += k * at(p - s * (f * 2.1 - 3.) * tape * 1.5, uK * 2.).rgb; w += k; }
    q = YIQ * (q / w); y = mix(y, mix((y + l) * .5, y, .35) + (y - l2) * .38, tape); c.rgb = max(RGB * vec3(y, q.yz * (1. + .1 * tape)), 0.);
  }
  return c;
}
// lines that tremble, a fold that wanders up the picture, and the torn lines at its foot where the tape's heads change
float shaken(vec2 p) {
  float line = floor(p.y * uSize.y / (2. * uK)), f = floor(uT * 24.), foot = smoothstep(.972, .985, p.y), fold = exp(-pow((fract(uT * .11) * 1.4 - .2 - (1. - p.y)) * 60., 2.));
  return (sin(p.y * 7. + uT * 1.3) * .5 + sin(p.y * 31. - uT * 5.) * .22 + (rnd(vec2(line, 1.), f).x - .5) * (.9 + 16. * fold + 9. * foot) + foot * 16. * (.6 + rnd(vec2(7.), f).y) + fold * 5.) * tape * uK / uSize.x;
}

// ---- colour
vec3 roll(vec3 x, float most) { // light beyond white bends over softly rather than being cut off; nothing changes while most is 1
  const float k = .5; float s = (most - k) / (1. - k); vec3 t = clamp((x - k) / (most - k), 0., 1.); return mix(x, k + (1. - k) * t * s / (1. + (s - 1.) * t), step(k, x));
}
vec3 curves(ivec3 i) { return vec3(texelFetch(uL1, ivec2(i.r, 0), 0).r, texelFetch(uL1, ivec2(i.g, 0), 0).g, texelFetch(uL1, ivec2(i.b, 0), 0).b); }
vec3 looked(vec3 c) { // up in the colour table: in its cube by the four corners nearest to the colour (tetrahedral)
  vec3 x = clamp((c - uLo) / (uHi - uLo), 0., 1.);
  if (uN.z > 0) { vec3 q = x * float(uN.z - 1); ivec3 i = ivec3(min(q, float(uN.z - 2))); x = mix(curves(i), curves(i + 1), q - vec3(i)); }
  if (uN.w > 0) { vec3 q = clamp(x, 0., 1.) * float(uN.w - 1), i = min(floor(q), float(uN.w - 2)), f = q - i, g = step(f.yzx, f), l = 1. - g; ivec3 b = ivec3(i);
    float hi = max(f.x, max(f.y, f.z)), lo = min(f.x, min(f.y, f.z)), mid = f.x + f.y + f.z - hi - lo;
    x = texelFetch(uL3, b, 0).rgb * (1. - hi) + texelFetch(uL3, b + ivec3(min(g, l.zxy)), 0).rgb * (hi - mid) + texelFetch(uL3, b + ivec3(max(g, l.zxy)), 0).rgb * (mid - lo) + texelFetch(uL3, b + 1, 0).rgb * lo; }
  return x;
}
vec3 graded(vec3 c, vec2 p) {
  vec3 l = lin(c), wb = vec3(1. + (warmth > 0. ? .30 : .34) * warmth, 1. + .03 * warmth, 1. - (warmth > 0. ? .42 : .30) * warmth) * vec3(1. + .14 * tint, 1. - .34 * tint, 1. + .14 * tint);
  if (glow + soft > 0.) l = l * (1. - .5 * soft) + textureLod(uB, p, 0.).rgb;
  float v = 1. - .72 * vignette * smoothstep(.42, 1.08, length(p - .5) * 1.4142), gain = exp2(exposure); wb /= luma(wb);
  l *= gain * wb * v * v; c = dis(roll(l, max(1., gain * max(wb.r, max(wb.g, wb.b)) * (1. + .7 * glow + .1 * soft))));
  if (contrast > 0.) { vec3 a = .5 * pow(2. * min(c, 1. - c), vec3(1. + 1.5 * contrast)); c = mix(a, 1. - a, step(.5, c)); } else c = mix(c, vec3(.45), -.75 * contrast);
  c = mix(c, .11 + c * .81, fade);
  float y = luma(c), chroma = max(c.r, max(c.g, c.b)) - min(c.r, min(c.g, c.b)); c = clamp(y + (c - y) * (1. + saturation * (saturation > 0. ? 1. - .5 * chroma : 1.)), 0., 1.);
  if (tone > 0.) { y = luma(c); vec3 duo = mix(uShadow, uLight, y); c = mix(clamp(c + (duo - luma(duo)) * .8 * min(1., tone * 2.), 0., 1.), duo, max(0., tone * 2. - 1.)); }
  if (uN.z + uN.w > 0) c = mix(c, clamp(looked(c), 0., 1.), lutStrength);
  return c;
}

// ---- ink and dots
float edges(vec2 p, float w) { // how much of an outline runs here, w our pixels wide: on an edge's darker side, so that small light things keep their light (with a light ink, on its lighter side)
  vec3 x = vec3(0.), y = x; float around = 0.;
  for (int j = -1; j < 2; j++) for (int i = -1; i < 2; i++) { vec3 c = at(p + vec2(i, j) * w / uSize, w).rgb; x += c * float(i * (2 - abs(j))); y += c * float(j * (2 - abs(i))); around += luma(c) / 9.; }
  x = sqrt(x * x + y * y); float side = (luma(at(p, 1.).rgb) - around) * (luma(uInk) > .5 ? -1. : 1.);
  return smoothstep(.5, 1.2, max(x.r, max(x.g, x.b)) / (.35 + .85 * around)) * (1. - smoothstep(0., .07, side));
}
// how much of a place a screen of dots covers with ink: dots that grow from the middle, then holes that shrink
float dots(vec2 px, float angle, float size, float cover) {
  float s = sin(angle), c = cos(angle), a = min(cover, 1. - cover), u = 1.5708 * a - 1.1416 * a * a; if (cover > .5) u = 1. - u;
  vec2 q = mat2(c, -s, s, c) * px * 6.28318 / size; float v = .5 + .25 * (cos(q.x) + cos(q.y)), w = (length(sin(q)) * 1.5708 + .25) / size;
  return clamp((v - 1. + u) / w + u, 0., 1.);
}
const vec3 PAPER = vec3(.965, .95, .915);
vec3 printed(vec3 c, vec2 px, float size) { // cyan, magenta, yellow and black, each on a screen at its own angle, as much of each as gives the colour again
  vec3 l = pow(lin(c), vec3(.74)), i = 1. - l, x = PAPER; float k = 1. - max(l.r, max(l.g, l.b)); k *= k; l = min(l / (1. - .98 * k), 1.);
  for (int n = 0; n < 3; n++) i = clamp(1. - l / vec3(1. - .23 * i.g, (1. - .64 * i.r) * (1. - .19 * i.b), (1. - .25 * i.r) * (1. - .78 * i.g)), 0., 1.); // each ink also takes a little of the others' light
  i *= vec3(.94, .97, .98); x *= mix(vec3(1.), vec3(.0, .63, .88), dots(px, .2618, size, i.r)); x *= mix(vec3(1.), vec3(.89, .08, .5), dots(px, 1.309, size, i.g));
  x *= mix(vec3(1.), vec3(1., .91, .1), dots(px, 0., size, i.b)); return x * mix(vec3(1.), vec3(.13, .13, .15), dots(px, .7854, size, k));
}

// ---- few colours
vec3 lab(vec3 c) { return mat3(${LAB[1]}) * pow(max(mat3(${LAB[0]}) * lin(c), 0.), vec3(1. / 3.)); }
float two(vec2 a) { a = floor(a); return fract(a.x / 2. + a.y * a.y * .75); }
float threshold(vec2 n) { // of a cell, from 0 to 1: the order in which its neighbourhood fills up
  if (uPattern == 1.) return two(n / 4.) / 16. + two(n / 2.) / 4. + two(n) + .0078;
  if (uPattern == 2.) return fract(52.9829189 * fract(dot(n, vec2(.06711056, .00583715))));
  if (uPattern == 3.) return (mod(n.x + n.y, 4.) + .5) / 4.;
  return two(n / 2.) / 4. + two(n) + .031;
}
vec3 dithered(vec3 c, float t) {
  t = t * .84 + .08; // a flat place that is nearly one of the colours stays flat
  if (uN.x < 2) return floor(c * 3. + t) / 3.; // four steps of each colour
  vec3 q = lab(c);
  if (uN.y > 0) { float y = mix(uLab[0].x, uLab[uN.x - 1].x, clamp(q.x, 0., 1.)); int i = 0; for (int j = 1; j < uN.x - 1; j++) if (uLab[j].x <= y) i = j; return (y - uLab[i].x) / (uLab[i + 1].x - uLab[i].x) > t ? uPal[i + 1] : uPal[i]; }
  // the nearest colour, and the one that best makes up what's missing when some cells take it; two that differ much look restless side by side
  int a = 0, b; float best = 9., part = 0.; for (int j = 0; j < uN.x; j++) { vec3 r = q - uLab[j]; float e = dot(r, r); if (e < best) { best = e; a = j; } } b = a;
  for (int j = 0; j < uN.x; j++) if (j != a) { vec3 v = uLab[j] - uLab[a]; float l = dot(v, v), f = clamp(dot(q - uLab[a], v) / l, 0., .5); vec3 r = q - uLab[a] - f * v; float e = dot(r, r) + .18 * f * (1. - f) * l; if (e < best) { best = e; b = j; part = f; } }
  return part > (b > a ? t : 1. - t) ? uPal[b] : uPal[a];
}

// ---- letters: each place gets the sign that covers as much of it as its shade asks for, and on an edge one that runs along it
vec3 lettered(vec2 px) {
  vec2 n = floor(px / uCell.xy), g = min((n + .5) * uCell.xy / uSize, 1. - .5 / uSize), h = uCell.xy / uSize; float size = uCell.y; bool paper = luma(uGround) > .5;
  vec4 m = .5 * (mean(g - vec2(0., h.y * .22), size * .55) + mean(g + vec2(0., h.y * .22), size * .55)); vec3 c = m.a > 0. ? graded(m.rgb / m.a, g) : vec3(0.);
  float y = luma(c), most = max(c.r, max(c.g, c.b)), cover = m.a * (paper && uDark < .5 ? max(0., .94 - y) / .94 : pow(max(0., y - .035) / .965, .62)); int i = 0, all = int(uCell.z);
  float best = 9.; for (int j = 0; j < all; j++) { float d = abs(uSign[j].x - cover); if (d < best) { best = d; i = j; } }
  if (letterEdges > 0.) { // which way the light changes here, from four places: the edge runs across that
    float xx = 0., yy = 0., xy = 0.; for (int k = 0; k < 4; k++) { vec2 q = g + h * (vec2(k & 1, k >> 1) - .5) * .8, a = vec2(uCell.y * .5) / uSize; vec4 l = at(q - vec2(a.x, 0.), size * .5), r = at(q + vec2(a.x, 0.), size * .5), t = at(q - vec2(0., a.y), size * .5), b = at(q + vec2(0., a.y), size * .5);
      vec2 v = vec2(luma(r.rgb) - luma(l.rgb) + .5 * (r.a - l.a), luma(b.rgb) - luma(t.rgb) + .5 * (b.a - t.a)); xx += v.x * v.x; yy += v.y * v.y; xy += v.x * v.y; }
    float one = length(vec2(xx - yy, 2. * xy)), sum = xx + yy; // one of them alone says which way; where they disagree it's no edge
    if (one > .55 * sum && sqrt(sum * .25) > mix(.5, .1, letterEdges)) { float turn = atan(2. * xy, xx - yy) * .5 / 3.14159265 * 4.; i = all + int(mod(floor(turn + .5) + 4., 4.)); cover = max(cover, .5); }
  }
  float ink = texelFetch(uGl, ivec2(px - n * uCell.xy) + ivec2(i * int(uCell.x), 0), 0).a;
  vec3 own = paper ? c * min(1., .42 / max(y, .001)) : c * mix(1., 1. / max(most, .16), .62); return mix(uGround, clamp(uCell.w > .5 ? own : uLetter * (paper ? 1. : .35 + .65 * smoothstep(0., .8, cover)), 0., 1.), ink);
}

void main() {
  vec2 px = vec2(gl_FragCoord.x, uSize.y - gl_FragCoord.y), p = px / uSize, d = p * 2. - 1.; float glass = 1.;
  if (curve > 0.) { // a tube: its sides stay where they are, its corners come in
    d *= 1. + curve * strength * .2 * d.yx * d.yx; p = d * .5 + .5; px = p * uSize;
    float r = 90. * uK * curve; vec2 e = (1. - abs(d)) * uSize * .5, q = max(r - e, 0.); glass = smoothstep(0., 1.5 * uK, r - length(q) + max(0., min(e.x, e.y) - r)) * smoothstep(-.5 * uK, 0., min(e.x, e.y));
  }
  float s = pixels > 1. ? pixels : dither > 0. ? 2. : 0.; s = s > 0. ? max(1., floor(s * uK + .5)) : 0.;
  vec2 n = floor(px / max(s, 1.)), g = s > 1. ? min((n + .5) * s / uSize, 1. - .5 / uSize) : p; if (tape > 0.) g.x += shaken(g);
  vec4 was = at(p, 1.), now = seen(g, d, s); vec3 c = now.a > 0. ? now.rgb / now.a : vec3(0.);
  if (tape > 0.) { vec3 r = rnd(vec2(px.x / (3. * uK), px.y / (1.5 * uK)), uT * 24.), l = rnd(vec2(3., px.y / (1.5 * uK)), uT * 24.); float foot = smoothstep(.972, .985, p.y); c += tape * ((r.x - .5) * (.07 + .5 * foot) + step(.9988 - .02 * foot, l.x) * step(l.y, p.x) * step(p.x, l.y + .05 + .2 * l.z) * r.y * .75); c = max(c, 0.); }
  c = graded(c, g);
  if (bands > 1.5) { // flat steps of brightness, the darkest a little above black
    float y = luma(c), k = floor(bands), f = y * k, w = clamp(fwidth(f) * .8, .02, .5); f = floor(f) + smoothstep(.5 - w, .5 + w, fract(f)); c = min(c * min(3., (.35 + f * (1. - .35 / k)) / k / max(y, .02)), 1.);
  }
  if (halftone + print > 0.) {
    float size = dotSize * uK; vec4 m = mean(p, size * .5); vec3 t = graded(m.rgb / max(m.a, .001), p);
    if (print > 0.) c = mix(c, printed(t, px, size), print);
    if (halftone > 0.) c = mix(mix(c, PAPER, halftone * halftone), vec3(.075, .075, .09), halftone * dots(px, .7854, size, 1. - pow(luma(lin(t)), .6)));
  }
  if (outline > 0.) c = mix(c, uInk, outline * edges(g, max(1.6 * uK, s)));
  if (letters > 0.) { c = mix(c, lettered(px), letters); now.a = max(now.a, letters); }
  if (grain > 0.) { float f = floor(uT * 24.), y = luma(c); vec3 a = rnd(px / max(1., uK), f), b = rnd(px / (2. * max(1., uK)) + 900., f); c += ((a.x + a.y - 1.) * .75 + (b.x - .5) * .5) * grain * .34 * (.35 + 2.6 * y * (1. - y)); }
  if (dither > 0.) c = mix(c, dithered(clamp(c, 0., 1.), threshold(n)), dither);
  if (scanlines > 0.) {
    float y = luma(c), b = .5 - .5 * cos(6.28318 * px.y / (3. * uK)), m = mod(floor(px.x / max(1., uK)), 3.);
    c *= mix(1., .38 + .98 * mix(b, 1., .3 * y), scanlines) * mix(vec3(1.), .7 + .9 * vec3(m < .5, abs(m - 1.) < .5, m > 1.5), scanlines * .45);
  }
  c = mix(was.a > 0. ? was.rgb / was.a : c, clamp(c, 0., 1.), strength); float a = mix(was.a, now.a, strength);
  if (dither + print + halftone < .5) c += (rnd(px, 0.).x - .5) / 255. * step(.001, strength); // too little to see: it keeps soft shades from standing in steps
  vec3 light = a < .999 && glow + soft > 0. ? dis(textureLod(uB, g, 0.).rgb) * strength * (1. - a) : vec3(0.); // glow over nothing
  o = mix(vec4(0., 0., 0., 1.), vec4(clamp(c, 0., 1.) * a + light, a), glass);
}`;

// ---- our turn, after the page's
// A WebGL canvas can be read only in the frame it was drawn in: once that's on the screen the browser empties it. So our
// turn is asked for anew in a task between two frames, behind whatever the page asked for in the last one. A page that
// draws after it all the same is noticed by its drawing calls, and read as soon as its own turn is over.
const live = new Set(), byCanvas = new WeakMap(), bell = new MessageChannel();
let next = 0, over = false, unhook = null, without = null; // our place in the next frame; whether our turn in this one is over; a picture that can't be drawn here, and none after it
bell.port1.onmessage = () => { over = false; cancelAnimationFrame(next); next = live.size ? requestAnimationFrame(turns) : 0; };
function turns() { next = requestAnimationFrame(turns); over = true; for (const p of live) p.go(); bell.port2.postMessage(0); }
function hook() {
  const undo = [], after = (proto, name) => {
    const was = proto && proto[name]; if (!was) return;
    const own = function (...a) { const r = was.apply(this, a), p = byCanvas.get(this.canvas); if (p) p.drew(this); return r; };
    proto[name] = own; undo.push(() => { if (proto[name] === own) proto[name] = was; });
  };
  for (const C of [window.WebGL2RenderingContext, window.WebGLRenderingContext]) for (const n of ['clear', 'drawArrays', 'drawElements', 'drawArraysInstanced', 'drawElementsInstanced', 'drawRangeElements', 'blitFramebuffer']) after(C && C.prototype, n);
  after(window.GPUCanvasContext && GPUCanvasContext.prototype, 'getCurrentTexture'); after(window.ImageBitmapRenderingContext && ImageBitmapRenderingContext.prototype, 'transferFromImageBitmap'); unhook = () => { for (const u of undo) u(); unhook = null; };
}

const PICTURES = 'canvas, video, img', area = (e) => { const r = e.getBoundingClientRect(); return r.width * r.height; }, alone = () => document.fullscreenElement || document.webkitFullscreenElement;
const biggest = (root, what) => [...root.querySelectorAll(what)].reduce((a, b) => (!a || area(b) > area(a) ? b : a), null);
/** The canvas, picture or video meant by an element, a selector, a renderer, a 2D context or a list. */
function meant(t) {
  if (typeof t === 'string') try { t = document.querySelector(t); } catch { t = null; }
  if (t && !t.nodeType) t = t.domElement || t.canvas || t[0];
  return !t || !t.matches ? null : t.matches(PICTURES) ? t : biggest(t, 'canvas') || biggest(t, PICTURES);
}
// whether an element is painted over what merely stands on the page, as everything with a place of its own is
const lifts = (s) => s.position !== 'static' || s.opacity < 1 || ['transform', 'translate', 'rotate', 'scale', 'filter', 'backdropFilter', 'perspective', 'clipPath', 'maskImage'].some((k) => s[k] && s[k] !== 'none') || s.isolation === 'isolate' || s.mixBlendMode !== 'normal' || /transform|opacity|filter|perspective/.test(s.willChange) || /paint|layout|strict|content/.test(s.contain);
const LIKE = 'width height box-sizing padding border-radius opacity mix-blend-mode filter transform translate rotate scale transform-origin'.split(' ');
/** CSS's linear gradient over a box of this size, for a 2D canvas; null when it's something else. */
function gradient(css, w, h) {
  const m = /^linear-gradient\((.*)\)$/.exec(css), parts = m ? m[1].split(/,\s*(?![^()]*\))/) : [], to = /deg|^to /.test(parts[0]) ? parts.shift() : 'bottom', a = to.includes('deg') ? parseFloat(to) * Math.PI / 180 : Math.atan2(to.includes('right') - to.includes('left'), to.includes('top') - to.includes('bottom'));
  const x = Math.sin(a) / 2, y = -Math.cos(a) / 2, long = Math.abs(w * x * 2) + Math.abs(h * y * 2); if (!parts.length || !long) return null;
  const g = dab.createLinearGradient(w / 2 - x * long, h / 2 - y * long, w / 2 + x * long, h / 2 + y * long);
  try { parts.forEach((s, i) => { const p = /([-\d.]+)%/.exec(s.slice(s.lastIndexOf(')'))); g.addColorStop(p ? hold(p[1] / 100, 0, 1) : i / (parts.length - 1), s.slice(0, s.lastIndexOf(')') + 1)); }); return g; } catch { return null; }
}

class Picture {
  constructor(target) {
    Object.assign(this, { asked: target, v: { ...PLAIN }, name: '', own: {}, isOn: true, n: 0, x: 0, y: 0, copies: 0, pace: 0, born: performance.now(), ready: Promise.resolve(this) });
    const c = this.canvas = document.createElement('canvas'); this.host = document.createElement('fx-picture'); this.host.style = 'all:initial!important;position:absolute!important;pointer-events:none!important'; this.host.attachShadow({ mode: 'open' }).append(c); // in there the page's own code and CSS don't meet it
    this.gl = c.getContext('webgl2', { antialias: false, depth: false }); if (!this.gl) { tell('this browser has no WebGL 2, so the page shows as it is.'); without = this; return; }
    c.addEventListener('webglcontextlost', (e) => { e.preventDefault(); this.ok = this.have = false; }); c.addEventListener('webglcontextrestored', () => { this.build(); this.begin(); });
    this.build(); this.find(); if (!unhook) hook(); live.add(this); if (!next) next = requestAnimationFrame(turns);
  }

  // -- what the page calls
  get looks() { return { ...window.fxLooks, ...this.own }; } // looks.js's, and the page's own
  /** picture.set({ glow: 0.4, vignette: 0.3 }) or picture.set("glow", 0.4) */
  set(o, value) {
    const { look, looks, panel, ...rest } = typeof o !== 'string' ? o || {} : value === undefined ? { look: o } : { [o]: value };
    Object.assign(this.own, looks); if (look !== undefined) this.look(look); if (panel !== undefined) this.showPanel(panel);
    Object.assign(this.v, read(rest)); return this.changed();
  }
  /** picture.look("Film"): all the numbers of a look; picture.look("none"): the picture as it is; picture.look() gives its name. */
  look(name) {
    if (name === undefined) return this.name;
    const own = name && typeof name === 'object', none = !name || /^(none|off|plain|normal|original|as it is)$/i.test(name), k = none || own ? '' : find(this.looks, name);
    if (!none && !own && !k) { const all = Object.keys(this.looks).join(', '); tell(`there's no look "${name}". ${all ? `They are: ${all}.` : 'looks.js isn\'t on the page before this, or has a slip of the pen in it.'}`); return this; }
    this.v = { ...PLAIN, ...read(own ? name : this.looks[k]) }; this.name = k; return this.changed();
  }
  /** All its numbers and colours now. */
  values() { return { ...this.v }; }
  off() { this.isOn = false; return this.changed(); }
  on() { this.isOn = true; return this.changed(); }
  /** Takes it away and leaves the page as it was. */
  remove() {
    this.show(false); live.delete(this); byCanvas.delete(this.el); this.host.remove(); this.showPanel(false); if (!live.size && unhook) unhook();
    const l = this.gl && this.gl.getExtension('WEBGL_lose_context'); this.gl = null; if (l) l.loseContext();
  }
  /** Draws it now, whatever is set, and gives its canvas, to be read or saved at once; seconds: the moment its grain and tape are drawn for. */
  draw(seconds = performance.now() / 1000) { this.go(seconds); if (!this.isOn || !this.active()) this.show(false); return this.canvas; }
  showPanel(where) { if (where === this.where) return; this.where = where; if (this.panel) this.panel.host.remove(); this.panel = where === false || !this.gl ? null : new Panel(this, where); }

  changed() {
    const { lut } = this.v; this.dirty = this.turned = true; if (lut === this.lutAsked) return this; this.lutAsked = lut; this.lutNow = null;
    if (lut) this.ready = table(lut).then((t) => { if (this.v.lut === lut) { this.lutNow = t; this.dirty = true; } }, (e) => { tell(`the colour table ${lutName(lut)} can't be used: ${e.message}.`); if (this.v.lut === lut) this.v.lut = this.lutAsked = ''; }).then(() => this);
    return this;
  }
  active() { const v = this.v; return v.strength > 0 && ((!!this.lutNow && v.lutStrength > 0) || Object.keys(NUMBERS).some((k) => v[k] && !/trength|dotSize|letterSize|letterEdges/.test(k) && !(/pixels|bands/.test(k) && v[k] <= 1))); }

  // -- the page's picture
  find() {
    const { el, asked } = this, there = el && el.isConnected, late = performance.now() - this.born; if (there && (this.sure || this.n % 30)) return el;
    let b = asked ? meant(asked) : null; this.sure = !!b;
    if (!b && (!asked || late > 3000)) { // where nothing is called that, the page's biggest canvas; where there's none, its biggest picture or video
      b = biggest(document, 'canvas') || (late > 1200 ? biggest(document, 'video, img') : null);
      if (b !== el && ((there && b && !b.getContext === !el.getContext && area(b) < area(el) * 1.3) || byCanvas.has(b))) b = there ? el : null; // not for one that's hardly bigger, nor one that has effects
      if (b ? asked : late > 5000) tell(`${asked ? (typeof asked === 'string' ? `"${asked}"` : 'what it was given') + ' is no canvas, picture or video of this page' : 'there\'s no canvas, picture or video on this page yet'}${b ? ', so the biggest one has the effects' : ''}.`);
    }
    if (b !== el) { this.show(false); byCanvas.delete(el); this.el = b; if (b) byCanvas.set(b, this); this.begin(); }
    return b;
  }
  begin() { this.src = this.key = null; this.once = this.have = this.fresh = false; this.tries = 0; this.known = !!this.el && !this.el.getContext; }
  // The page has drawn on its canvas with WebGL (and not into a picture of its own): it can be read only now.
  drew(c) {
    if (this.fresh || (c.getParameter && c.getParameter(c.FRAMEBUFFER_BINDING))) return;
    this.known = this.once = this.fresh = true; if (over) queueMicrotask(() => { if (this.fresh) this.go(); });
  }
  // Whether anything is on a canvas yet that hasn't told us so: a 2D one, or a scene that was drawn before we came, and only once.
  probe(el) {
    if (++this.tries === 60) dispatchEvent(new Event('resize')); if ((this.tries > 60 && this.tries % 6) || !el.width || !el.height) return; // has most scenes draw again
    const c = document.createElement('canvas').getContext('2d'); c.imageSmoothingQuality = 'high'; try { c.drawImage(el, 0, 0, 128, 128); this.known = c.getImageData(0, 0, 128, 128).data.some((v, i) => i % 4 === 3 && v); } catch { this.known = true; }
    if (this.known) try { this.once = this.fresh = !el.getContext('2d'); } catch { /* a worker draws it */ } // what has something on it has its context: asking can't give it a wrong one
  }
  grab(el) {
    const gl = this.gl; let w = el.videoWidth || el.naturalWidth || el.width, h = el.videoHeight || el.naturalHeight || el.height, from = el; if (!w || !h || el.readyState < 2 || el.complete === false || gl.isContextLost()) return false;
    try {
      if (this.slow && w > this.wide) { // no more of it than the page shows, made smaller on the graphics chip
        const c = from = this.less ||= document.createElement('canvas'), x = c.getContext('2d'); h = Math.max(1, Math.round(h * this.wide / w)); w = this.wide; if (c.width !== w || c.height !== h) { c.width = w; c.height = h; } x.globalCompositeOperation = 'copy'; x.drawImage(el, 0, 0, w, h);
      }
      if (this.w !== w || this.h !== h || !this.t[0]) { this.w = w; this.h = h; this.store(0, 'RGBA8', [w, h], null, 1 + Math.floor(Math.log2(Math.max(w, h)))); }
      gl.activeTexture(gl.TEXTURE0); gl.pixelStorei(gl.UNPACK_PREMULTIPLY_ALPHA_WEBGL, true); const began = performance.now(); gl.texSubImage2D(gl.TEXTURE_2D, 0, 0, 0, gl.RGBA, gl.UNSIGNED_BYTE, from);
      if (el.getContext && ++this.copies > 10) { this.pace += (Math.min(10, performance.now() - began) - this.pace) * .1; if (this.pace > 5) this.slow = true; } // some browsers hand a canvas over by way of the processor
      this.small = false; this.src = el.currentSrc; this.time = el.currentTime; return this.have = true;
    } catch { this.have = false; this.blind = performance.now() + 2000; this.foreign(el); return false; }
  }
  // The browser doesn't let a page read a picture from another site, and in Chimera's frame the chat's own files count as
  // such unless they were asked for openly: a picture or a video is asked for once more that way, if its server allows it.
  foreign(el) {
    const file = location.protocol === 'file:', no = () => tell(`the browser doesn't let the page read this picture, since it, or one drawn on it, ${file ? 'is a file of its own and the page was opened by its file: it shows as it is. From Chimera or a server it works.' : 'comes from elsewhere: it shows as it is. Give every picture and video crossOrigin = "anonymous" before its src.'}`);
    if (el.getContext || el.crossOrigin || this.openly === el || file) return no(); this.openly = el;
    fetch(el.currentSrc, { method: 'HEAD' }).then((r) => { if (!r.ok) return no(); const t = el.currentTime, on = el.paused === false; el.crossOrigin = 'anonymous'; if (el.load) { el.load(); el.currentTime = t; if (on) el.play().catch(() => {}); } this.blind = 0; }, no);
  }

  // -- where it lies: right above the picture, and under all that the page lays over it
  lie(el) {
    const r = el.getBoundingClientRect(), key = [r.x, r.y, r.width, r.height, this.w, this.h, devicePixelRatio].join(); if (key === this.key && this.n % 20) return this.seen; this.key = key; this.veil(false);
    const cs = getComputedStyle(el), h = this.host, c = this.canvas, full = alone() === el; this.seen = r.width * r.height > 0 && cs.visibility === 'visible'; if (!this.seen) return false;
    // A picture that merely stands on the page is painted before all that has a place of its own: we come first among those. One with a place of its own we follow directly.
    let z = cs.zIndex, home = el.parentNode, first = el.nextSibling, cut = 'none'; const real = (e) => e.host || e; // an element in the place of a shadow root
    if (!lifts(cs) && (z === 'auto' || !/flex|grid/.test(getComputedStyle(real(home)).display))) {
      z = 'auto'; for (; home !== document.body && home.parentElement; home = home.parentElement) {
        const s = getComputedStyle(home), q = home.getBoundingClientRect(); if (lifts(s)) break; // a box in between that cuts the picture doesn't cut us
        if (s.overflowX !== 'visible' && cut === 'none') cut = `inset(${[q.y - r.y, r.right - q.right, r.bottom - q.bottom, q.x - r.x].map((v) => Math.max(0, v) + 'px').join(' ')} round ${s.borderRadius})`;
      }
      first = home.firstChild; while (first && first !== h && first.localName === 'fx-picture') first = first.nextSibling;
    }
    if (first !== h) home.insertBefore(h, first); this.back = this.behind(el, r);
    h.style.cssText = Object.entries({
      all: 'initial', ...Object.fromEntries(LIKE.map((k) => [k, cs.getPropertyValue(k)])), display: 'block', position: cs.position === 'fixed' || full ? 'fixed' : 'absolute', left: this.x + 'px', top: this.y + 'px', 'z-index': z, border: 'solid transparent',
      'border-width': cs.borderWidth, background: this.back ? 'none' : cs.background, 'clip-path': cut, overflow: 'hidden', 'pointer-events': 'none', visibility: this.shown ? 'visible' : 'hidden',
    }).map(([k, v]) => `${k}:${v}!important`).join(';');
    if (h.showPopover && full !== !!h.popover) { h.popover = full ? 'manual' : null; if (full) h.showPopover(); } // alone on the whole screen: above it there too
    const by = real(home).getBoundingClientRect().width / real(home).offsetWidth || 1; for (let i = 0; i < 3; i++) { // its middle to the picture's
      const q = h.getBoundingClientRect(), dx = (r.x + r.right - q.x - q.right) / 2 / by, dy = (r.y + r.bottom - q.y - q.bottom) / 2 / by; if (Math.abs(dx) + Math.abs(dy) < .01) break;
      h.style.setProperty('left', (this.x += dx) + 'px', 'important'); h.style.setProperty('top', (this.y += dy) + 'px', 'important');
    }
    // as many pixels as the screen shows, two for a CSS pixel at most unless the page has more, and no more than a big screen has
    c.style.cssText = `display:block;width:100%;height:100%;object-fit:${cs.objectFit};object-position:${cs.objectPosition}`; let { width: a, height: b } = c.getBoundingClientRect(); const { w, h: t } = this, dpr = devicePixelRatio || 1;
    if (/contain|cover/.test(cs.objectFit)) { const s = Math[cs.objectFit === 'cover' ? 'max' : 'min'](a / w, b / t); a = w * s; b = t * s; } this.wide = Math.ceil(a);
    const f = this.K = Math.min(Math.max(Math.min(dpr, 2), Math.min(w / a, dpr)), Math.sqrt(15e6 / (a * b))); this.W = Math.max(1, Math.round(a * f)); this.H = Math.max(1, Math.round(b * f));
    this.sharp = /pixelated|crisp/.test(cs.imageRendering); if (this.panel) this.panel.home(full);
    const now = [this.W, this.H, this.sharp, this.back, this.backFor].join(); if (now !== this.lay) { this.lay = now; this.dirty = true; } return true;
  }
  // What lies behind a see-through picture, if it's one colour or a plain gradient: painted small, so that the effects reach it too.
  behind(el, r) {
    let a = el, s; for (; a; a = a.parentElement) { s = getComputedStyle(a); if (s.backgroundImage !== 'none' || (colour(s.backgroundColor) || [0, 0, 0, 1])[3]) break; } if (!a || getComputedStyle(el).opacity < 1) return false;
    for (const x of [.1, .5, .9]) for (const y of [.1, .5, .9]) { const all = document.elementsFromPoint(r.x + r.width * x, r.y + r.height * y), i = all.indexOf(el); if (all.length && (i < 0 || all.slice(i, all.indexOf(a)).some((e) => !e.contains(el)))) return false; }
    const b = (a.matches('body') ? document.documentElement : a).getBoundingClientRect(), k = 256, key = [s.backgroundImage, s.backgroundColor, r.x - b.x, r.y - b.y, r.width, r.height, b.width, b.height].join(); if (key === this.backFor) return this.flat;
    this.backFor = key; this.flat = false; dab.setTransform(1, 0, 0, 1, 0, 0); dab.clearRect(0, 0, k, k); dab.setTransform(k / r.width, 0, 0, k / r.height, (b.x - r.x) * k / r.width, (b.y - r.y) * k / r.height);
    for (const f of [s.backgroundColor, s.backgroundImage === 'none' ? '#0000' : gradient(s.backgroundImage, b.width, b.height)]) { if (!f) return false; dab.fillStyle = f; dab.fillRect(-1e5, -1e5, 2e5, 2e5); }
    if (dab.getImageData(k / 2, k / 2, 1, 1).data[3] < 255) return false; this.store(4, 'RGBA8', [k, k], dab.canvas); return this.flat = true;
  }
  show(on) {
    if (on !== !!this.shown) { this.shown = on; this.host.style.setProperty('visibility', on ? 'visible' : 'hidden', 'important'); }
    this.veil(on && !this.back); // where we don't know what's behind a see-through picture, the page's own is hidden meanwhile, or both would show
  }
  veil(on) { if (on === !!this.veiled) return; if (on) this.veiled = this.el.animate({ opacity: [0, 0] }, { duration: 1, fill: 'forwards' }); else { this.veiled.cancel(); this.veiled = null; } }

  // -- a frame
  go(at) { try { this.turn(at); } catch (e) { tell(`it stopped, and the page shows as it is (${e.message}).`); this.remove(); without = this; } }
  /** Our turn in a frame. at: the moment to draw it for, whatever is set (draw). */
  turn(at) {
    const el = this.gl && this.find(), now = performance.now(), force = at !== undefined, t = force ? at : now / 1000, beat = Math.floor(t * 24); this.n++; if (!el) return this.show(false);
    if (!this.known) this.probe(el); const on = force || (this.isOn && this.active()); let got = false;
    if (this.known && (this.once ? this.fresh : on && (el.getContext || !this.have || el.currentSrc !== this.src || el.currentTime !== this.time)) && !(this.blind > now)) { this.fresh = false; got = this.grab(el); }
    if (this.panel) this.panel.follow(); if (!on || !this.have || !this.built(force) || !this.lie(el)) return this.show(false);
    if (got || this.dirty || force || (this.v.grain + this.v.tape > 0 && beat !== this.beat)) { this.beat = beat; this.paint(t); if (this.drawn) this.drawn(this); } this.show(true);
  }
  build() {
    const gl = this.gl; if (!gl) return; this.quick = gl.getExtension('KHR_parallel_shader_compile'); this.fine = gl.getExtension('EXT_color_buffer_float') || gl.getExtension('EXT_color_buffer_half_float');
    this.parts = [DOWN, UP, MAIN].map((src) => { const p = gl.createProgram(); for (const [type, text] of [[gl.VERTEX_SHADER, EACH], [gl.FRAGMENT_SHADER, src]]) { const s = gl.createShader(type); gl.shaderSource(s, text); gl.compileShader(s); gl.attachShader(p, s); } gl.linkProgram(p); return p; });
    const s = gl.createSampler(); gl.samplerParameteri(s, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR); for (const k of ['S', 'T']) gl.samplerParameteri(s, gl['TEXTURE_WRAP_' + k], gl.CLAMP_TO_EDGE);
    this.t = []; for (let i = 0; i < 6; i++) { gl.bindSampler(i, s); if (i) this.store(i, 'RGBA8', i === 3 ? [1, 1, 1] : [1, 1]); } this.steps = []; this.stepsFor = this.lutIn = this.backFor = this.palFor = this.key = this.signsFor = null; this.ok = this.have = false;
  }
  /** The signs drawn side by side, as large as they'll stand there, the four for edges after them; and how much of its place each covers. */
  letter(v) {
    const h = Math.max(4, Math.round(v.letterSize * this.K)), w = Math.max(3, Math.round(h * .56)), key = [w, h, v.signs].join(); if (key === this.signsFor) return; this.signsFor = key;
    let all = [...new Set(SIGNS[v.signs] || v.signs)]; const c = document.createElement('canvas'), x = c.getContext('2d', { willReadFrequently: true }), edge = 4;
    const draw = () => { c.width = w * (all.length + edge); c.height = h; x.fillStyle = x.strokeStyle = '#fff'; x.textAlign = 'center'; x.textBaseline = 'middle'; x.font = `700 ${Math.round(h * .92)}px ui-monospace, Menlo, Consolas, "DejaVu Sans Mono", monospace`; all.forEach((s, i) => { x.save(); x.beginPath(); x.rect(i * w, 0, w, h); x.clip(); if (/[\u2591-\u2593\u2588]/.test(s)) { x.globalAlpha = { '\u2591': .25, '\u2592': .5, '\u2593': .75, '\u2588': 1 }[s]; x.fillRect(i * w, 0, w, h); } else x.fillText(s, (i + .5) * w, h * .53, w * 1.15); x.restore(); }); };
    draw(); const px = x.getImageData(0, 0, c.width, h).data, sum = all.map((_, i) => { let n = 0; for (let y = 0; y < h; y++) for (let j = 0; j < w; j++) n += px[(y * c.width + i * w + j) * 4 + 3]; return n / 255 / w / h; });
    let by = all.map((s, i) => [s, sum[i]]).sort((a, b) => a[1] - b[1]); if (by[0][1] > .01) by.unshift([' ', 0]); by = by.filter((a, i) => !i || a[1] - by[i - 1][1] > .004); while (by.length > 32) by.splice(1 + by.slice(1, -1).reduce((m, a, i, l) => (by[i + 2][1] - by[i][1] < by[m + 2][1] - by[m][1] ? i : m), 0), 1);
    all = by.map((a) => a[0]); draw(); const top = by[by.length - 1][1] || 1; this.weights = new Float32Array(96); by.forEach((a, i) => { this.weights[i * 3] = a[1] / top; }); this.cell = [w, h, all.length];
    x.lineWidth = Math.max(1, h * .1); x.lineCap = 'square'; for (const [i, a, b, d, e] of [[0, .5, 0, .5, 1], [1, 1, 0, 0, 1], [2, 0, .5, 1, .5], [3, 0, 0, 1, 1]]) { const o = (all.length + i) * w; x.save(); x.beginPath(); x.rect(o, 0, w, h); x.clip(); x.beginPath(); x.moveTo(o + a * w, b * h); x.lineTo(o + d * w, e * h); x.stroke(); x.restore(); }
    this.store(5, 'RGBA8', [c.width, h], c);
  }
  built(now) { // the browser makes them meanwhile, so that the page doesn't stand still: some 150 frames long at most
    const gl = this.gl; if (this.ok || gl.isContextLost()) return this.ok; if (!now && this.quick && this.n < 150 && !this.parts.every((p) => gl.getProgramParameter(p, this.quick.COMPLETION_STATUS_KHR))) return false;
    for (const p of this.parts) {
      if (!gl.getProgramParameter(p, gl.LINK_STATUS)) throw new Error('its shader doesn\'t run here: ' + (gl.getProgramInfoLog(p) || gl.getAttachedShaders(p).map((s) => gl.getShaderInfoLog(s)).join(' ')));
      p.at = {}; gl.useProgram(p); ['uS', 'uB', 'uL1', 'uL3', 'uBd', 'uGl'].forEach((k, i) => gl.uniform1i(gl.getUniformLocation(p, k), i)); // the places of store()
    }
    return this.ok = true;
  }
  // Whether the picture is a dark one: on a light ground its light is written then, or most of the page would be black with letters. Asked now and then, ever less often.
  dark() {
    if (this.n < (this.askDark || 0) && !this.turned) return this.isDark; this.askDark = this.n * 2 + 10; this.turned = false; const gl = this.gl, L = Math.max(0, Math.floor(Math.log2(Math.max(this.w, this.h))) - 4), w = this.w >> L || 1, h = this.h >> L || 1, a = new Uint8Array(w * h * 4), to = gl.createFramebuffer(); // a copy of it some 20 points wide: the smallest isn't the middle of them all in every browser
    gl.bindFramebuffer(gl.FRAMEBUFFER, to); gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, this.t[0], L); gl.readPixels(0, 0, w, h, gl.RGBA, gl.UNSIGNED_BYTE, a); gl.deleteFramebuffer(to);
    let l = 0; for (let i = 0; i < a.length; i += 4) l += light(a.subarray(i)) + 255 - a[i + 3]; l /= w * h; return this.isDark = l < (this.isDark ? 140 : 95); // see-through counts as light, and near the middle it stays as it was
  }
  // A picture for the shader, in one of its six places: 0 the page's, 1 the glow, 2 and 3 the colour table's curves and cube, 4 what lies behind, 5 the letters.
  store(i, format, size, data, levels = 1) {
    const gl = this.gl, D = size.length + 'D', kind = gl['TEXTURE_' + D], own = data && data.getContext; gl.deleteTexture(this.t[i]); const t = this.t[i] = gl.createTexture(); gl.activeTexture(gl.TEXTURE0 + i); gl.bindTexture(kind, t); gl['texStorage' + D](kind, levels, gl[format], ...size);
    gl.pixelStorei(gl.UNPACK_PREMULTIPLY_ALPHA_WEBGL, false); if (data) gl['texSubImage' + D](kind, 0, ...size.map(() => 0), ...(own ? [] : size), gl.RGBA, own ? gl.UNSIGNED_BYTE : gl.FLOAT, data); return t;
  }
  run(p, set, to, w, h) { // one program over a whole picture; set: its uniforms by name
    const gl = this.gl; gl.bindFramebuffer(gl.FRAMEBUFFER, to); gl.viewport(0, 0, w, h); gl.useProgram(p);
    for (const k in set) { const v = set[k], at = p.at[k] ??= gl.getUniformLocation(p, k); if (v.length) gl[`uniform${k === 'V' ? 4 : v.length > 4 ? 3 : v.length}fv`](at, v); else gl.uniform1f(at, v); }
    gl.drawArrays(gl.TRIANGLES, 0, 3);
  }
  paint(t) {
    const { gl, v, W, H, w, h, canvas: c, parts: [down, up, main], lutNow: l } = this, D2 = gl.TEXTURE_2D, uSee = +this.back, per = Math.max(w / W, h / H), px = (s) => [1 / s.w, 1 / s.h]; this.dirty = false; if (c.width !== W || c.height !== H) { c.width = W; c.height = H; }
    if (!this.small && (v.pixels > 1 || v.dither + v.halftone + v.print + v.outline + v.tape + v.glow + v.soft + v.letters > 0 || per > 1.2)) { gl.activeTexture(gl.TEXTURE0); gl.generateMipmap(D2); this.small = true; }
    if (v.glow + v.soft > 0) {
      const size = W + ',' + H; if (this.stepsFor !== size) { // each step half as big as the one before
        this.stepsFor = size; for (const s of this.steps) { gl.deleteTexture(s.tex); gl.deleteFramebuffer(s.to); } this.steps = [];
        for (let i = 1; i <= Math.max(3, Math.round(Math.log2(Math.min(W, H) / 18))); i++) { const s = { w: Math.max(2, W >> i), h: Math.max(2, H >> i), to: gl.createFramebuffer() }; this.t[1] = null; s.tex = this.store(1, this.fine ? 'RGBA16F' : 'SRGB8_ALPHA8', [s.w, s.h]); gl.bindFramebuffer(gl.FRAMEBUFFER, s.to); gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, D2, s.tex, 0); this.steps.push(s); }
      }
      const S = this.steps, far = .62; gl.activeTexture(gl.TEXTURE1); S.forEach((s, i) => { gl.bindTexture(D2, i ? S[i - 1].tex : null); this.run(down, { uSee, uPx: px(s), uTake: [v.glow * 1.15, v.soft * .5, Math.max(0, Math.log2(per * 1.01)), +!i] }, s.to, s.w, s.h); });
      gl.enable(gl.BLEND); gl.blendColor(far, far, far, far); gl.blendFunc(gl.CONSTANT_COLOR, gl.ONE_MINUS_CONSTANT_COLOR);
      for (let i = S.length - 2; i >= 0; i--) { gl.bindTexture(D2, S[i + 1].tex); this.run(up, { uPx: px(S[i]), uSmall: px(S[i + 1]) }, S[i].to, S[i].w, S[i].h); } gl.disable(gl.BLEND); gl.bindTexture(D2, S[0].tex);
    }
    if (l && this.lutIn !== l) { this.lutIn = l; const m = l.m || 1; this.store(2, 'RGBA16F', [l.curves.length / 4, 1], l.curves); this.store(3, 'RGBA16F', [m, m, m], l.cube); }
    if (this.palFor !== v.palette) { // a ramp is one by its /, or when all its colours are of one hue
      this.palFor = v.palette; const own = Array.isArray(v.palette) ? v.palette : PALETTES[v.palette].split(' ').filter(Boolean), all = own.map((x) => rgb('#' + x.replace(/[/#]/g, ''))).map((c) => [c, lab(c)]);
      const ramp = own.length > 1 && (own[0][0] === '/' || all.every(([, a]) => all.every(([, b]) => Math.hypot(a[1] - b[1], a[2] - b[2]) < .12))); if (ramp) all.sort((a, b) => a[1][0] - b[1][0]);
      this.pal = [0, 1].map((k) => { const f = new Float32Array(96); all.forEach((x, i) => f.set(x[k], i * 3)); return f; }); this.many = [all.length, +ramp];
    }
    if (v.letters > 0) this.letter(v); const own = v.letterColor === 'own', cell = [...(this.cell || [1, 1, 1]), +own];
    const V = new Float32Array(Math.ceil(ORDER.length / 4) * 4); ORDER.forEach((k, i) => { V[i] = v[k]; });
    this.run(main, { V, uSee, uSize: [W, H], uSrc: [w, h], uK: this.K, uT: t % 3600, uSharp: +this.sharp, uShadow: rgb(v.shadows), uLight: rgb(v.highlights), uInk: rgb(v.outlineColor), uLo: l ? l.lo : [0, 0, 0], uHi: l ? l.hi : [1, 1, 1], uPal: this.pal[0], uLab: this.pal[1], uMany: [...this.many, l ? l.n : 0, l ? l.m : 0], uPattern: PATTERNS.indexOf(v.pattern), uCell: cell, uDark: +(v.letters > 0 && light(rgb(v.ground)) > .5 && this.dark()), uGround: rgb(v.ground), uLetter: own ? [1, 1, 1] : rgb(v.letterColor), uSign: this.weights || new Float32Array(96) }, null, W, H);
  }
}
for (const k in PLAIN) Object.defineProperty(Picture.prototype, k, { get() { return this.v[k]; }, set(x) { this.set(k, x); } }); // picture.glow = 0.4 does it too

// ---- the panel
// It never takes the keyboard: a press on it doesn't move the focus, so a game's keys go on reaching the game.
const CSS = `*{box-sizing:border-box}[hidden]{display:none!important}section,.tab{font:12px/1.3 system-ui,sans-serif;color:#dfe3e6;background:#1e2124f2;border:1px solid #ffffff20;border-radius:10px;box-shadow:0 8px 28px #0008;user-select:none;-webkit-user-select:none;-webkit-tap-highlight-color:transparent}
button,label{all:unset;box-sizing:border-box;cursor:pointer;text-align:center}.tab{width:38px;height:38px;display:grid;place-items:center}
section{width:256px;max-width:calc(100vw - 24px);max-height:calc(100dvh - 24px);display:flex;flex-direction:column;overflow:hidden}
header{display:flex;justify-content:space-between;align-items:center;padding:7px 6px 7px 12px;font-weight:600}header i{font:inherit;font-weight:400;color:#8d969c;margin-left:6px}.fold{padding:3px 10px;color:#8d969c}
main{overflow:auto;overscroll-behavior:contain;padding:0 12px 10px;scrollbar-width:thin;scrollbar-color:#ffffff30 transparent}summary{margin:9px 0 3px;font-weight:600;color:#aeb6bb;cursor:pointer}
.looks{display:grid;grid-template-columns:1fr 1fr;gap:4px;margin-bottom:6px}.looks button,footer button,.file{padding:5px 8px;border-radius:6px;background:#ffffff12;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}button:hover,.file:hover{background:#ffffff24}.looks .on{background:#9fc3dc;color:#15191c}
.row{display:grid;grid-template-columns:100px 1fr 34px;align-items:center;height:22px}.row a{height:100%;display:flex;align-items:center;cursor:ew-resize;touch-action:pan-y}.row a b{position:relative;flex:1;height:4px;border-radius:2px;background:#ffffff28}
.row i{position:absolute;height:4px;border-radius:2px;background:#9fc3dc}.row u{position:absolute;top:-4px;width:12px;height:12px;margin-left:-6px;border-radius:50%;background:#dfe3e6}.row em{font-style:normal;text-align:right;color:#8d969c}.row.set em{color:inherit}
.few{display:flex;flex-wrap:wrap;gap:4px;align-items:center;padding:3px 0}.pal{width:42px;height:16px;border-radius:4px;overflow:hidden;display:flex}.pal.on{outline:2px solid #9fc3dc;outline-offset:1px}.pal s{flex:1}.sg{height:20px;padding:0 6px;border-radius:4px;background:#ffffff12;font:11px/20px ui-monospace,monospace}.sg.on{background:#9fc3dc;color:#15191c}.dot{display:flex;align-items:center;gap:5px;margin-right:9px}.dot input{width:24px;height:18px;padding:0;border:0;background:none}
footer{display:grid;grid-template-columns:4fr 3fr 3fr;gap:5px;padding:8px 12px 10px;border-top:1px solid #ffffff18}textarea{width:100%;height:112px;margin-top:6px;padding:6px;border:1px solid #9fc3dc;border-radius:6px;background:#15181a;color:inherit;font:11px/1.4 ui-monospace,monospace;resize:none}
@media (pointer:coarse){.row{height:34px}.row u{top:-7px;width:18px;height:18px;margin-left:-9px}.looks button,footer button,.file{padding:9px 8px}.pal,.dot input{height:26px}.fold{padding:9px 14px}}`;

class Panel {
  constructor(p, where) {
    const w = String(where).toLowerCase(), side = /bottom/.test(w) ? 'bottom' : 'top', h = this.host = document.createElement('fx-panel'), root = h.attachShadow({ mode: 'open' }), $ = this.$ = (s) => root.querySelector(s), on = (e, types, f) => types.split(' ').forEach((t) => e.addEventListener(t, f)); this.p = p; this.root = root;
    h.style = `all:initial;position:fixed;z-index:2147483000;${side}:calc(12px + env(safe-area-inset-${side}, 0px));${/left/.test(w) ? 'left' : 'right'}:12px;`.replace(/;/g, '!important;');
    const row = (k) => { const [name, a, b] = NUMBERS[k]; return `<div class="row" data-k="${k}" title="Double-click: back to nothing"><span>${name}</span><a role="slider" aria-label="${name}" aria-valuemin="${a}" aria-valuemax="${b}"><b><i></i><u></u></b></a><em></em></div>`; }, dot = (k, name) => `<label class="dot"><input type="color" tabindex="-1" data-c="${k}">${name}</label>`;
    const more = { fade: '', tone: `<div class="few">${dot('shadows', 'Shadows')}${dot('highlights', 'Lights')}</div>${row('lutStrength')}<div class="few"><label class="file"><input type="file" accept=".cube,.txt" hidden>Load a .cube file</label></div>`, bands: `<div class="few">${Object.entries(PALETTES).map(([n, c]) => `<button class="pal" data-p="${n}" title="${n}">${(c || 'e06c5a e8b339 4fa86a 4f8fc0').replace('/', '').split(' ').slice(0, 8).map((x) => `<s style="background:#${x}"></s>`).join('')}</button>`).join('')}</div>${dot('outlineColor', 'Ink')}`, letters: `<div class="few">${Object.keys(SIGNS).map((n) => `<button class="sg" data-s="${n}" title="${n}">${[...SIGNS[n]].slice(-4).join('')}</button>`).join('')}</div><div class="few">${dot('letterColor', 'Letters')}${dot('ground', 'Ground')}<button class="sg" data-o="1">Own colours</button></div>` };
    root.innerHTML = `<style>${CSS}</style><button class="tab" title="Picture effects"><svg width="18" height="18" fill="#1e2124" stroke="#9fc3dc" stroke-width="1.8" stroke-linecap="round"><path d="M2 5h14M2 13h14"/><circle cx="6" cy="5" r="2.2"/><circle cx="12" cy="13" r="2.2"/></svg></button><section aria-label="Picture effects"><header><div>Effects<i></i></div><button class="fold" title="Fold it up">&#8211;</button></header>
<main tabindex="-1"><div class="looks"></div>${row('strength')}${Object.entries(GROUPS).map(([t, ks], i) => `<details${i ? '' : ' open'}><summary tabindex="-1">${t}</summary>${ks.split(' ').map((k) => row(k) + (more[k] || '')).join('')}</details>`).join('')}<textarea readonly hidden></textarea></main><footer><button class="was">Hold: before</button><button class="reset">Reset</button><button class="copy">Copy</button></footer></section>`;
    for (const b of root.querySelectorAll('button')) b.tabIndex = -1; this.left = /left/.test(w); this.auto = !/open|fold|closed/.test(w); this.fold(!/open/.test(w));
    // what's pressed here is meant for here: the page's own shots, jumps and zooms don't hear of it, and the focus stays where it was
    on(h, 'pointerdown mousedown touchstart click dblclick contextmenu wheel', (e) => e.stopPropagation()); const words = (e) => e.composedPath()[0] === $('textarea'); on(h, 'mousedown', (e) => { if (!words(e)) e.preventDefault(); }); on(h, 'keydown keyup', (e) => { if (words(e)) e.stopPropagation(); });
    on(root, 'click', (e) => { const b = e.target.closest('button'), d = b && b.dataset; if (e.target !== $('textarea')) $('textarea').hidden = true; if (!b) return; if ('l' in d) p.look(d.l); else if (d.p) p.set({ palette: d.p, dither: p.v.dither || 1 }); else if (d.s) p.set({ signs: d.s, letters: p.v.letters || 1 }); else if (d.o) p.set({ letterColor: 'own', letters: p.v.letters || 1 }); else if (b.matches('.tab, .fold')) { this.auto = false; this.fold(b.matches('.fold')); } else if (b.matches('.copy')) this.copy(); else if (b.matches('.reset')) { p.v = { ...p.first.v }; p.name = p.first.name; p.changed(); } });
    on(root, 'input change', (e) => { const t = e.target, k = t.dataset.c; if (k) p.set({ [k]: t.value, ...(/shadows|highlights/.test(k) && !p.v.tone ? { tone: .3 } : /letterColor|ground/.test(k) ? { letters: p.v.letters || 1 } : {}) }); if (t.files && t.files[0]) { p.set({ lut: t.files[0], lutStrength: p.v.lutStrength || 1 }); t.value = ''; } if (e.type === 'change') t.blur(); });
    // a slider: a press sets it, a finger only once it goes sideways, so that the list can be pushed up and down
    let held = null, from = null; const slide = (e) => { const b = held.getBoundingClientRect(), k = held.parentNode.dataset.k, [, lo, hi] = NUMBERS[k], x = lo + (hi - lo) * hold((e.clientX - b.left) / b.width, 0, 1); from = null; p.set(k, hi > 2 ? Math.round(x) : Math.abs(x) < .02 ? 0 : Math.round(x * 100) / 100); };
    on(root, 'pointerdown', (e) => { this.auto = false; const b = e.target.closest('a, .was'); if (!b) return; try { b.setPointerCapture(e.pointerId); } catch { /* a script's */ } if (b.matches('.was')) { p.off(); return; } held = b; from = e; if (e.pointerType !== 'touch') slide(e); });
    on(root, 'pointermove', (e) => { if (held && (!from || Math.abs(e.clientX - from.clientX) > 6 + Math.abs(e.clientY - from.clientY))) slide(e); });
    on(root, 'pointerup pointercancel', (e) => { if (held && e.type === 'pointerup') slide(e); held = null; if (e.target.closest('.was')) p.on(); });
    on(root, 'dblclick', (e) => { const r = e.target.closest('.row'); if (r) p.set(r.dataset.k, PLAIN[r.dataset.k]); }); on($('textarea'), 'blur', () => { $('textarea').hidden = true; }); this.home(); this.follow();
  }
  fold(v) { this.$('section').hidden = v; this.$('.tab').hidden = !v; }
  // It starts as its small button. By itself it opens only where there's room for it beside the picture, once that has stood still for a
  // moment, and folds up again when the picture grows below it. As soon as somebody has touched it, it stays as they left it.
  beside(r) {
    const now = performance.now(), open = !this.$('section').hidden, room = r.width > 0 && innerWidth >= 760 && innerHeight >= 420 && (this.left ? r.left : innerWidth - r.right) > 256; this.since ??= this.none = now; if (!room) this.none = now;
    if (open && !room) { this.auto = false; this.fold(true); } else if (!open && now - this.none > 400) this.fold(false); else if (!open && now - this.since > 3000) this.auto = false;
  }
  home(full) { const h = this.host, f = alone(), box = f && !f.matches(PICTURES) ? f : document.body; if (h.parentNode !== box) box.append(h); if (h.showPopover && !!full !== !!h.popover) { h.popover = full ? 'manual' : null; if (full) h.showPopover(); } }
  follow() { // what's set, also by the page itself; a call from the page's head comes before its body
    if (!this.host.isConnected) this.home(); if (this.auto && this.p.el) this.beside(this.p.el.getBoundingClientRect());
    const p = this.p, names = Object.keys(p.looks), all = (v) => json([{ ...v, lut: 0 }, lutName(v.lut)]), key = json([all(p.v), p.name, names]), $ = this.$; if (key === this.key) return; this.key = key; // a table goes by its name here: it can be long
    if (json(names) !== this.names) { this.names = json(names); $('.looks').replaceChildren(...['', ...names].map((n) => { const b = document.createElement('button'); b.textContent = n || 'As it is'; b.dataset.l = n; b.tabIndex = -1; return b; })); }
    const same = all({ ...PLAIN, ...(p.name ? read(p.looks[p.name]) : {}) }) === all(p.v); for (const b of $('.looks').children) b.classList.toggle('on', b.dataset.l === p.name && (!!p.name || same)); $('header i').textContent = p.name ? p.name + (same ? '' : ', changed') : same ? '' : 'your own';
    for (const r of this.root.querySelectorAll('.row')) {
      const k = r.dataset.k, [, lo, hi] = NUMBERS[k], v = p.v[k], at = (x) => (hold(x, lo, hi) - lo) / (hi - lo) * 100, [a, b] = [at(0), at(v)].sort((x, y) => x - y);
      r.querySelector('i').style.cssText = `left:${a}%;width:${b - a}%`; r.querySelector('u').style.left = at(v) + '%'; r.querySelector('em').textContent = +v.toFixed(2); r.querySelector('a').setAttribute('aria-valuenow', v); r.classList.toggle('set', v !== PLAIN[k]); r.hidden = k === 'lutStrength' && !p.v.lut;
    }
    for (const c of this.root.querySelectorAll('[data-c]')) c.value = p.v[c.dataset.c] === 'own' ? '#ffffff' : p.v[c.dataset.c]; for (const b of this.root.querySelectorAll('.sg')) b.classList.toggle('on', p.v.letters > 0 && (b.dataset.o ? p.v.letterColor === 'own' : b.dataset.s === p.v.signs)); for (const b of this.root.querySelectorAll('.pal')) b.classList.toggle('on', p.v.dither > 0 && b.dataset.p === p.v.palette); $('.file').lastChild.textContent = p.v.lut ? lutName(p.v.lut) : 'Load a .cube file';
  }
  /** What's set now and does something, as a block for looks.js. A colour table goes in whole, on a line of its own: the look needs no file beside the page. */
  block() {
    const { v, name, looks, lutNow } = this.p, file = lutName(v.lut), uses = { shadows: v.tone, highlights: v.tone, outlineColor: v.outline, palette: v.dither, pattern: v.dither, dotSize: v.print + v.halftone, letterSize: v.letters, letterEdges: v.letters, signs: v.letters, letterColor: v.letters, ground: v.letters, lutStrength: v.lut, lut: 0 };
    const own = Object.keys(PLAIN).filter((k) => json(v[k]) !== json(PLAIN[k]) && uses[k] !== 0 && uses[k] !== '').map((k) => `${k}: ${json(v[k])}`), lines = []; while (own.length) lines.push(`    ${own.splice(0, 5).join(', ')},\n`);
    if (lutNow) { const { text, off } = itself(v.lut) ? { text: v.lut } : short(lutNow, cleaned(file)); lines.push(off > 4 ? `    // Coarser than its file, and up to ${Math.round(off)} of 255 off in places. The exact one: lut: ${json(file)}, with that file beside the page.\n` : '', `    lut: ${json(text)},\n`); }
    const from = lutNow && file !== (name ? lutName(read(looks[name]).lut || '') : '') ? cleaned(file) : name || 'My look'; let title = from; for (let i = 2; Object.keys(looks).some((k) => plainName(k) === plainName(title)); i++) title = `${from} ${i}`; // a table that was loaded gives it its name; none comes twice
    return `  ${json(title)}: {\n${lines.join('')}  },`;
  }
  async copy() {
    if (this.p.v.lut && !this.p.lutNow) await this.p.ready; // its table is still on the way
    const text = this.block(), t = this.$('textarea'), b = this.$('.copy'), had = document.activeElement; let ok = true;
    try { await navigator.clipboard.writeText(text); } catch { t.hidden = false; t.value = text; t.focus(); t.select(); try { ok = document.execCommand('copy'); } catch { ok = false; } if (ok) { t.hidden = true; if (had && had.focus) had.focus({ preventScroll: true }); } } // where that's refused too it stands there, marked, to be copied by hand
    b.textContent = ok ? 'Copied' : 'Copy it above'; setTimeout(() => { b.textContent = 'Copy'; }, 1800);
  }
}

/**
 * Puts effects on the page's biggest canvas, or on the canvas, picture or video named: fx({ look: "Film" }), fx("#game", { glow: 0.4 }).
 * Called again for the same one it changes what it's given, and nothing else: fx({ saturation: -0.6 }).
 */
const effects = (target, options) => {
  const plain = (o) => !!o && Object.getPrototypeOf(o) === Object.prototype;
  if (plain(target)) { options = target; target = options.target ?? options.canvas; }
  else if (typeof target === 'string' && ['none', ...Object.keys(window.fxLooks || {})].some((k) => plainName(k) === target.toLowerCase().replace(/[ -]/g, ''))) { options = { look: target, ...options }; target = undefined; } // fx("Film")
  const { target: _, canvas: __, ...rest } = plain(options) ? options : typeof options === 'string' ? { look: options } : {}, all = [...live], el = () => (target ? meant(target) : biggest(document, 'canvas'));
  let p = without || all.find((q) => q.asked == target); if (!p && all.length) { const e = el(); p = e && all.find((q) => q.el === e); } if (p) return p.set(rest);
  p = new Picture(target); p.set({ panel: !window.__chimeraTools, ...rest }); p.first = { v: p.values(), name: p.name }; return p; // what Reset goes back to. (In Chimera's chat the panel is a tab over the page)
};
window.fx = Object.assign(effects, { NUMBERS, PALETTES, SIGNS, readCube });
})();
