// pixel.js: Chimera's kit for pixel art. Shapes that shade themselves, real dithering, tiles without a seam. SKILL.md says how to use it.
window.Pixel = (() => { // on window, since a page that asks "if (window.Pixel)" wouldn't find a const
  const BAYER = [0, 8, 2, 10, 12, 4, 14, 6, 3, 11, 1, 9, 15, 7, 13, 5], bayer = (x, y) => (BAYER[(y & 3) * 4 + (x & 3)] + .5) / 16;
  const RAMP = { // four shades each, from dark to light
    stone: '23262f 444b5a 737d8c aab3ba', iron: '17181f 34363f 5c606b 9498a1', brass: '3a2410 7a4f1c b98a36 f0d27a', wood: '2a160d 54301a 865229 b98045', straw: '4a3112 80601f b8923c e8cf7d', brick: '3a120e 6e2a1f a04a34 cf7f5c',
    red: '3d0d14 7c1a1f c03a2b f07a4a', orange: '5a1f0c a8461a e07b2a ffc060', amber: '5e2a08 a85a14 ee9c2c ffdc84', yellow: '7a4a10 c98a1e f5c93b fff2a0', green: '10251a 22502f 4a8a3c 9cc653', teal: '0b2530 175060 2f8f93 8fd9c4',
    blue: '10173a 223a7a 3f72c0 8fc0f0', purple: '21123a 4a2a72 8050a8 c79ae0', pink: '3f1430 8a2f5c d8628f ffb9cf', skin: '43231d 8a5240 cb8d68 f3caa2', bone: '4a4234 8b8067 cdc2a0 f6efd8',
    ice: '24405c 5189ab 9ad0e4 eefaff', white: '5a6478 98a2b3 d3d9de ffffff', black: '08090d 14161d 262a35 454b5a' };
  const SAME = { grey: 'stone', gray: 'stone', steel: 'stone', silver: 'stone', metal: 'iron', brown: 'wood', bark: 'wood', gold: 'yellow', golden: 'yellow', bronze: 'brass', copper: 'brass', cyan: 'teal', turquoise: 'teal', violet: 'purple', cream: 'bone', beige: 'bone', sand: 'straw', grass: 'green', moss: 'green', leaf: 'green', snow: 'white', rock: 'stone', slate: 'stone', concrete: 'stone', darkgrey: 'iron', darkgray: 'iron', dark: 'black', ink: 'black', shadow: 'black', charcoal: 'black', paper: 'bone', parchment: 'bone', glass: 'ice', mist: 'ice', fog: 'ice', water: 'blue', flame: 'orange', fire: 'orange', rust: 'brick', blood: 'red', flesh: 'skin' };
  const LEAN = { dark: [[8, 10, 26], .42], deep: [[8, 10, 26], .42], light: [[255, 246, 214], .4], pale: [[255, 250, 240], .5], bright: [[255, 246, 214], .2], warm: [[240, 150, 60], .25], cold: [[90, 150, 230], .25], cool: [[90, 150, 230], .25] }; // words that bend a colour
  // a colour's six digits, and how much of it there is: from a code, rgb(…) or a page's own name for it, like crimson
  let probe; const read = (c) => {
    const d = (String(c).trim().match(/^#?([0-9a-f]{3,8})$/i) || [])[1]; if (d && (d.length === 6 || d.length === 7)) return [d.slice(0, 6), 1];
    const g = probe ??= paper(1, 1).getContext('2d'); g.fillStyle = '#010203'; g.fillStyle = d ? '#' + d : c; const s = g.fillStyle, m = s.match(/^rgba\((\d+), (\d+), (\d+), ([\d.]+)/);
    return m ? [m.slice(1, 4).map((v) => (+v).toString(16).padStart(2, '0')).join(''), +m[4]] : /^#[0-9a-f]{6}$/.test(s) && s !== '#010203' ? [s.slice(1), 1] : null;
  };
  const num = (v, or = 0) => { v = Number(v); return Number.isFinite(v) ? v : or; }, hex = (h) => { const r = read(h); if (!r) { const four = inWords(h); if (four) return four[2]; throw new Error(`"${String(h).trim().replace('#', '')}" is no colour: write six digits, like c03a2b`); } return [0, 2, 4].map((i) => parseInt(r[0].slice(i, i + 2), 16)); };
  const list0 = (c) => Array.isArray(c) ? c : String(c).trim().split(/[\s,]+/), list = (c) => list0(c).map(hex), mix = (a, b, t) => a.map((v, i) => Math.round(v + (b[i] - v) * t));
  const mixed = new Map(), shades = {}; for (const k in RAMP) shades[k] = list(RAMP[k]);
  const colour = (name, four) => { const c = list(four); if (c.length !== 4) throw new Error(`the colour "${name}" needs four shades, from dark to light, and got ${c.length}`); shades[String(name).toLowerCase()] = c; mixed.clear(); };
  const from = (m) => [mix(m, [8, 10, 26], .74), mix(m, [8, 10, 26], .42), m, mix(m, [255, 246, 214], Math.min(.5, Math.max(...m) / 283))]; // what's nearly black stays dark on its light side
  // the shades of a name: one of these, or one of several words, like "stone-dark", "pinkish white" or "stormRock": what's known of it, mixed
  const inWords = (c) => {
    const n = String(c).toLowerCase().trim().replace('#', ''), own = (w) => shades[w] || shades[SAME[w]]; if (own(n)) return own(n);
    const found = [], bent = []; for (const w of String(c).replace(/([a-z])([A-Z])/g, '$1 $2').toLowerCase().split(/[^a-z]+/)) {
      if (LEAN[w]) bent.push(LEAN[w]); else for (const v of [w, w.replace(/d?ish$/, ''), w.replace(/ish$/, 'e')]) { const four = own(v) || (/[^0-9a-f]/.test(v) && read(v) ? from(hex(v)) : 0); if (four) { found.push(four); break; } }
    }
    if (!found.length) return null; if (found.length < 2 && !bent.length) return found[0];
    return from(bent.reduce((m, [to, much]) => mix(m, to, much), [0, 1, 2].map((i) => Math.round(found.reduce((a, four) => a + four[2][i], 0) / found.length))));
  };
  const ink = (c) => {
    const k = String(c).toLowerCase().trim(), n = k.replace('#', ''); if (shades[n]) return shades[n]; if (mixed.has(k)) return mixed.get(k);
    const r = SAME[n] ? null : read(k), four = r ? from(hex(r[0])) : inWords(c); if (!four) throw new Error(`there is no colour "${c}": use ${Object.keys(shades).join(', ')}, or a code like #c03a2b`);
    if (r && r[1] < 1) four.thin = Math.round(r[1] * 16) / 16; if (mixed.size > 4000) mixed.clear(); mixed.set(k, four); return four;
  };
  const paper = (w, h) => { const c = document.createElement('canvas'); c.width = w; c.height = h; return c; };

  // A drawing that calls rand(n), noise, bricks or cells by their plain names means the kit's. Most games have a rand(a, b) of their own, often further down: then the kit's is put into the drawing
  const known = (k) => { try { return (0, eval)(k); } catch { return null; } };
  const own = (f) => {
    const s = String(f), kit = { noise, rand, bricks, cells }, names = Object.keys(kit).filter((k) => new RegExp(`(?<![.\\w$])${k}\\(${k === 'rand' ? '(?:[^(),]|\\([^()]*\\))+\\)' : ''}`).test(s) && known(k) !== kit[k]); if (!names.length) return f;
    try { const g = new Function(...names, 'return ' + (/^(?:async\b|function\b|\(|[\w$]+\s*=>)/.test(s) ? `(${s})` : `({ ${s} })[${JSON.stringify(f.name)}]`))(...names.map((k) => kit[k])); return (...a) => { try { return g(...a); } catch (e) { if (e instanceof ReferenceError) return f(...a); throw e; } }; } catch { return f; }
  };
  // A thing is written as an object, { size, draw(p) { … } }, { size, frames, secs, draw(p, t) { … } } or { colours, tone(x, y) { … } }, as the function alone, or as a pair of what's said of it and the function
  const spec = (v) => v && typeof v === 'object' && !Array.isArray(v) && !v.getContext && !v.at ? ['draw', 'tone', 'paint', 'render'].find((k) => typeof v[k] === 'function' || (Array.isArray(v[k]) && typeof v[k][0] === 'function')) : undefined;
  const pair = (a) => { const k = a.length === 1 && spec(a[0]); return k ? [a[0].colours ?? a[0].colors ?? a[0], a[0][k]] : a; };
  // Everything takes its function and its size, colours or options in either order, or as one list
  const both = (a, what) => { a = pair(a); if (a.length === 1 && Array.isArray(a[0])) a = a[0]; if (typeof a[0] === 'number' && typeof a[1] === 'number') a = [[a[0], a[1]], ...a.slice(2)]; const f = a.find((v) => typeof v === 'function'); if (!f) throw new Error(`${what} needs a function`); const rest = a.filter((v) => v !== f && v !== undefined && v !== null); return [own(f), rest[0], rest]; };
  const sized = (s) => s && typeof s === 'object' && !Array.isArray(s) ? s.size ?? (s.width ? [s.width, s.height ?? s.width] : null) : s ?? null;
  // the size of pictures that were given none: 32 x 32, or as large as what's drawn in them when that goes well beyond
  const grown = (pics) => { const far = [0, 1].map((k) => Math.max(...pics.map((c) => c.far[k]))); return far.some((v) => v >= 40) ? far.map((v) => v >= 40 ? v + 1 : 32) : null; };

  // several drawings in one list are the frames of a picture that moves
  const poses = (a) => {
    const all = (v) => Array.isArray(v) && v.length > 0 && v.every((f) => typeof f === 'function'); a = pair(a); if (a.length === 1 && Array.isArray(a[0]) && !all(a[0])) a = a[0]; const l = a.find(all); if (!l) return a;
    const rest = a.filter((v) => v !== l), o = rest[0], each = l.map(own); return l.length < 2 ? [l[0], ...rest] : [(p, t) => each[Math.round(t * each.length)](p, t), { ...(o && typeof o === 'object' && !Array.isArray(o) ? o : { size: o }), frames: each.length }];
  };

  // ---- pictures made of shapes ----
  function sprite(...a) { a = poses(a); if (a.some((v) => v && v.frames)) return moving(...a); const [draw, given] = both(a, 'a picture'), size = sized(given), c = paint(draw, size ?? 32), more = size === null && grown([c]); return more ? paint(draw, more) : c; }
  // a colour that lets light through is set on its share of the points; a line or a dot of it in a picture is whole, or not there
  const gap = (k, x, y) => k.thin <= bayer(x, y), solid = (k) => k.thin === undefined ? k : k.thin ? k.whole ??= k.slice() : null, soft = (k) => k.thin === undefined ? k.soft ??= Object.assign(k.slice(), { thin: 1 }) : k; // soft: all of it, but without an outline
  const edged = (i, j, w, h) => (h > 2 && j === h - 1) || (w > 2 && i === w - 1) ? .12 : (h > 2 && j === 0) || (w > 2 && i === 0) ? .9 : .58 - .18 * (i / w + j / h) / 2, boxed = (k) => k.thin === undefined ? edged : () => .67;
  function paint(draw, size, bare) {
    const [W, H] = (Array.isArray(size) ? size : [size, size]).map((v) => Math.max(1, Math.round(num(v, 32)))); if (W * H > 2e6) throw new Error(`a picture of ${W} x ${H} points is too large: draw it smaller, and make it larger where it's shown`);
    const col = new Array(W * H).fill(null), lum = new Float32Array(W * H), glows = [], far = [0, 0], reach = (x, y) => { if (x > far[0]) far[0] = Math.ceil(x); if (y > far[1]) far[1] = Math.ceil(y); };
    const put = (x, y, k, l) => { x = Math.floor(x); y = Math.floor(y); reach(x + 1, y + 1); if (x < 0 || y < 0 || x >= W || y >= H) return; col[y * W + x] = k; lum[y * W + x] = Math.max(0, Math.min(1, l)); };
    const area = (x, y, w, h, c, f) => { x = Math.round(num(x)); y = Math.round(num(y)); w = Math.round(num(w, 1)); h = Math.round(num(h, 1)); const k = ink(c); for (let j = 0; j < h; j++) for (let i = 0; i < w; i++) { const l = f(i, j, w, h); if (l !== null && !gap(k, x + i, y + j)) put(x + i, y + j, k, l); } };
    const p = {
      width: W, height: H,
      box: (x, y, w, h, c) => area(x, y, w, h, c, boxed(ink(c))),
      ball: (x, y, w, h, c) => area(x, y, w, h, c, (i, j, w, h) => { const u = (i + .5) / w * 2 - 1, v = (j + .5) / h * 2 - 1, d = u * u + v * v; return d > 1 ? null : .4 - .5 * u - .55 * v + .28 * Math.sqrt(1 - d); }),
      tube: (x, y, w, h, c) => area(x, y, w, h, c, (i, j, w) => { const u = (i + .5) / w; return u < .12 ? .5 : .95 - Math.abs(u - .3) * 1.35; }),
      roof: (x, y, w, h, c) => area(x, y, w, h, c, (i, j, w, h) => { const u = i + .5 - w / 2; return Math.abs(u) > (j + 1) / h * w / 2 ? null : j === h - 1 ? .1 : u < 0 ? .8 - .25 * (j % 3 === 2) : .34 - .16 * (j % 3 === 2); }),
      poly: (pts, c, light = .55) => { const k = ink(c), q = pts.map((a) => [num(a[0]), num(a[1])]), l = num(light, .55), ys = q.map((a) => a[1]); for (const v of q) reach(...v); for (let y = Math.max(0, Math.floor(Math.min(...ys))); y < Math.min(H, Math.max(...ys) + 1); y++) { const cut = []; for (let a = 0, b = q.length - 1; a < q.length; b = a++) if ((q[a][1] > y + .5) !== (q[b][1] > y + .5)) cut.push((q[b][0] - q[a][0]) * (y + .5 - q[a][1]) / (q[b][1] - q[a][1]) + q[a][0]); cut.sort((a, b) => a - b); for (let i = 0; i + 1 < cut.length; i += 2) for (let x = Math.max(0, Math.ceil(cut[i] - .5)); x < Math.min(W, cut[i + 1] - .5); x++) if (!gap(k, x, y)) put(x, y, k, l); } },
      line: (x0, y0, x1, y1, c, thick = 1, light = .55) => { const k = solid(ink(c)); if (!k) return; const t = Math.max(1, Math.round(num(thick, 1))), l = num(light, .55); [x0, y0, x1, y1] = [x0, y0, x1, y1].map((v) => num(v)); const n = Math.max(1, Math.ceil(Math.hypot(x1 - x0, y1 - y0) * 2)); for (let s = 0; s <= n; s++) for (let j = 0; j < t; j++) for (let i = 0; i < t; i++) put(Math.round(x0 + (x1 - x0) * s / n) + i - (t >> 1), Math.round(y0 + (y1 - y0) * s / n) + j - (t >> 1), k, l); },
      dots: (pts, c, light = .9) => { const k = solid(ink(c)); if (k) for (const a of (Array.isArray(pts[0]) ? pts : [pts])) put(num(a[0]), num(a[1]), k, num(light, .9)); },
      fade: (x, y, w, h, c, from = .2, to = .8, second) => { const k2 = second === undefined ? null : ink(second ?? 'transparent'), k = k2 && k2.thin !== undefined ? soft(ink(c)) : ink(c); x = Math.round(num(x)); y = Math.round(num(y)); w = Math.round(num(w, 1)); h = Math.round(num(h, 1)); for (let j = 0; j < h; j++) for (let i = 0; i < w; i++) { const t = (j + .5) / h, a = k2 && t > bayer(x + i + 1, y + j + 2) ? k2 : k; if (!gap(a, x + i, y + j)) put(x + i, y + j, a, num(from, .2) + (num(to, .8) - num(from, .2)) * t); } },
      glow: (x, y, r, c) => glows.push([num(x), num(y), num(r, 6), ink(c)]),
      clear: (x, y, w = 1, h = 1) => { for (let j = 0; j < h; j++) for (let i = 0; i < w; i++) { const a = Math.floor(x + i), b = Math.floor(y + j); if (a >= 0 && b >= 0 && a < W && b < H) col[b * W + a] = null; } },
      mirror: () => { for (let y = 0; y < H; y++) for (let x = 0; x < W / 2; x++) { col[y * W + W - 1 - x] = col[y * W + x]; lum[y * W + W - 1 - x] = lum[y * W + x]; } },
    };
    draw(p);
    const im = new ImageData(W, H), set = (i, rgb) => im.data.set([rgb[0], rgb[1], rgb[2], 255], i * 4), hard = (i) => col[i] && col[i].thin === undefined;
    for (let y = 0; y < H; y++) for (let x = 0; x < W; x++) {
      const i = y * W + x, b = bayer(x, y); if (col[i]) { set(i, col[i][Math.min(3, Math.floor(Math.min(.9999, lum[i]) * 3 + b / (col[i].thin ?? 1)))]); continue; }
      if (!bare && ((x > 0 && hard(i - 1)) || (x < W - 1 && hard(i + 1)) || (y > 0 && hard(i - W)) || (y < H - 1 && hard(i + W)))) { set(i, [10, 10, 16]); continue; } // the dark outline
      for (const [gx, gy, r, k] of glows) if ((1 - Math.hypot(x + .5 - gx, y + .5 - gy) / r) * .75 * (k.thin ?? 1) > b) { set(i, k[2]); break; }
    }
    if (bare) return im; const c = paper(W, H); c.getContext('2d').putImageData(im, 0, 0); let low = W * H - 1; while (low > 0 && !col[low]) low--; c.feet = Math.min(H, Math.floor(low / W) + 2); c.far = far; c.w = W; c.h = H; return c; // feet: where its lowest shape ends, its outline too; far: how far its shapes reach
  }
  // a picture that moves: draw(p, t) is called for each of its frames, with t from 0 to just under 1
  function moving(...a) {
    const [draw, o] = both(poses(a), 'a moving picture'), { frames = 8, secs = 1 } = o && typeof o === 'object' ? o : {}, size = sized(o), n = Math.max(2, Math.min(32, Math.round(num(frames, 8)))), row = (size) => Array.from({ length: n }, (_, i) => paint((p) => draw(p, i / n), size)), first = row(size ?? 32), more = size === null && grown(first), all = more ? row(more) : first;
    return { frames: all, secs: num(secs, 1), width: all[0].width, height: all[0].height, w: all[0].width, h: all[0].height, feet: Math.max(...all.map((c) => c.feet)), at: (s = 0) => all[Math.floor(((num(s) / num(secs, 1)) % 1 + 1) % 1 * n) % n] };
  }

  // ---- shapes straight into a scene ----
  // p in a scene: the same shapes, painted where they're called, over what's there, without an outline. Each is worked out once for its size, its colour and its place in the dither's grid, and what a scene still uses is kept as plain pixels. They all go through one canvas: a browser that's given thousands of them loses them all. What's thin (rain, stars, waves) is set point by point and not kept
  const PLAIN = { willReadFrequently: true }, sheets = {}, spare = (name, w, h) => { const o = sheets[name]; if (o && o.width >= w && o.height >= h) return o.g; const c = sheets[name] = paper(Math.max(w, o ? o.width : 1), Math.max(h, o ? o.height : 1)); return c.g = c.getContext('2d', PLAIN); };
  const lay = (g, im, x, y) => { const s = im.width > 40 || im.height > 64 ? spare('large', im.width, im.height) : spare('small', 40, 64); /* what's drawn from is copied whole each time */ s.putImageData(im, 0, 0); g.drawImage(s.canvas, 0, 0, im.width, im.height, x, y, im.width, im.height); };
  let kept = new Map(), before = new Map(), load = 0, here = null;
  const keep = (key, make) => { let c = kept.get(key); if (c) return c; c = before.get(key) || make(); if (load > 5e6) { before = kept; kept = new Map(); load = 0; } kept.set(key, c); load += 500 + c.width * c.height; return c; };
  const mark = (v) => typeof v === 'number' ? Math.round(v * 16) + ',' : Array.isArray(v) ? '[' + v.map(mark).join('') + ']' : `${v};`;
  const points = (v) => (Array.isArray(v[0]) ? v : [v]).map((a) => [num(a[0]), num(a[1])]), span = (v, more = 0) => [0, 1].map((k) => Math.min(...v.map((a) => a[k])) - more).concat([0, 1].map((k) => Math.max(...v.map((a) => a[k])) + more));
  const full4 = (a) => [Math.round(num(a[0])), Math.round(num(a[1])), Math.round(num(a[2], 1)), Math.round(num(a[3], 1))], block = [(a) => { const [x, y, w, h] = full4(a); return [x, y, x + w, y + h]; }, (a, x, y) => { const b = full4(a); return [b[0] - x, b[1] - y, b[2], b[3], ...a.slice(4)]; }], cloud = [(a) => span(points(a[0]), 1), (a, x, y) => [points(a[0]).map((v) => [v[0] - x, v[1] - y]), ...a.slice(1)]];
  const SHAPES = { box: block, ball: block, tube: block, roof: block, fade: block, poly: cloud, glow: [(a) => span([[num(a[0]), num(a[1])]], num(a[2], 6) + 1), (a, x, y) => [num(a[0]) - x, num(a[1]) - y, ...a.slice(2)]] };
  function on(g) {
    const W = g.canvas.width, H = g.canvas.height, p = { width: W, height: H };
    for (const [k, [where, moved]] of Object.entries(SHAPES)) p[k] = (...a) => {
      const [x0, y0, x1, y1] = where(a); if (!(x1 > 0 && y1 > 0 && x0 < W && y0 < H)) return; const X = Math.floor(x0 / 4) * 4, Y = Math.floor(y0 / 4) * 4, b = moved(a, X, Y);
      lay(g, keep(k + mark(b), () => paint((q) => q[k](...b), [x1 - X + 1, y1 - Y + 1], true)), X, Y);
    };
    const spot = (x, y, k, l) => { k.css ??= k.map((c) => `rgba(${c}, ${k.thin ?? 1})`); g.fillStyle = k.css[Math.min(3, Math.floor(Math.max(0, Math.min(.9999, l)) * 3 + bayer(x, y)))]; g.fillRect(x, y, 1, 1); };
    p.dots = (pts, c, light = .9) => { const k = ink(c), l = num(light, .9); for (const v of points(pts)) spot(Math.floor(v[0]), Math.floor(v[1]), k, l); };
    p.line = (x0, y0, x1, y1, c, thick = 1, light = .55) => {
      [x0, y0, x1, y1] = [x0, y0, x1, y1].map((v) => num(v)); const k = ink(c), t = Math.max(1, Math.round(num(thick, 1))), l = num(light, .55), n = Math.max(1, Math.ceil(Math.hypot(x1 - x0, y1 - y0) * 2)), h = t >> 1; if (Math.max(x0, x1) < -t || Math.max(y0, y1) < -t || Math.min(x0, x1) > W + t || Math.min(y0, y1) > H + t) return; const set = new Set();
      for (let s = 0; s <= n; s++) { const x = Math.round(x0 + (x1 - x0) * s / n) - h, y = Math.round(y0 + (y1 - y0) * s / n) - h; for (let j = 0; j < t; j++) for (let i = 0; i < t; i++) if (x + i >= 0 && y + j >= 0 && x + i < W && y + j < H) set.add((y + j) * W + x + i); } for (const v of set) spot(v % W, Math.floor(v / W), k, l);
    };
    const large = p.box; p.box = (...a) => { const [x, y, w, h] = full4(a), c = ink(a[4]), k = solid(c), l = boxed(c); if (w * h > 16) return large(...a); if (k) for (let j = 0; j < h; j++) for (let i = 0; i < w; i++) if (!gap(c, x + i, y + j)) spot(x + i, y + j, k, l(i, j, w, h)); };
    p.clear = (x, y, w = 1, h = 1) => g.clearRect(Math.round(x), Math.round(y), Math.round(w), Math.round(h));
    p.mirror = () => { g.save(); g.translate(W, 0); g.scale(-1, 1); g.drawImage(g.canvas, 0, 0, W / 2, H, 0, 0, W / 2, H); g.restore(); };
    // a ray of light from a lamp at x0, y0 to x1, y1, where it's as wide as said and has faded
    p.beam = (x0, y0, x1, y1, wide = 40, c = 'yellow', strong = .7) => {
      [x0, y0, x1, y1, wide, strong] = [num(x0), num(y0), num(x1), num(y1), num(wide, 40), num(strong, .7)]; const dx = x1 - x0, dy = y1 - y0, L = Math.hypot(dx, dy); if (L < 1) return; const k = ink(c); strong *= k.thin ?? 1; const [a, b, e, f] = span([[x0, y0], [x1, y1]], wide / 2 + 1), X = Math.max(0, Math.floor(a)), Y = Math.max(0, Math.floor(b)), w = Math.min(W, Math.ceil(e)) - X, h = Math.min(H, Math.ceil(f)) - Y; if (w < 1 || h < 1) return;
      const im = new ImageData(w, h);
      for (let j = 0; j < h; j++) for (let i = 0; i < w; i++) { const px = X + i + .5 - x0, py = Y + j + .5 - y0, u = (px * dx + py * dy) / L / L; if (u <= 0 || u >= 1) continue; const v = Math.abs(px * dy - py * dx) / L / (1 + (wide / 2 - 1) * u); if (v >= 1) continue; const s = strong * (1 - u) ** .8 * (1 - v * v * .6), d = bayer(X + i, Y + j), r = k[s > .55 ? 3 : 2]; if (s > d * .9) im.data.set([r[0], r[1], r[2], 70 + 130 * s], (j * w + i) * 4); }
      lay(g, im, X, Y);
    };
    // water from y down: what stands above it, upside down and a little shorter, broken by small waves, weaker towards the front
    p.reflect = (y, h = H - y, seconds = 0, strong = .55) => {
      y = Math.round(num(y)); h = Math.min(H - y, y, Math.round(num(h, H - y))); if (h < 1) return; const tall = Math.min(1.6, y / h), up = Math.floor(h * tall), t = spare('mirror', W, up), s = num(seconds); t.clearRect(0, 0, W, up); t.drawImage(g.canvas, 0, y - up, W, up, 0, 0, W, up); g.save();
      for (let j = 0; j < h; j++) { const far = j / h; g.globalAlpha = num(strong, .55) * (1 - far * .7) * (bayer(j, Math.floor(s * 3)) > .12 + far * .1 ? 1 : .35); g.drawImage(t.canvas, 0, up - 1 - Math.floor(j * tall), W, 1, Math.round(Math.sin(j * .7 - s * 2.4) * (.6 + far * 2.6)), y + j, W, 1); } g.restore();
    };
    return p;
  }

  // ---- tiles: 64 x 64 points that repeat without a seam ----
  const N = 64, wrap = (v) => ((v % N) + N) % N, whole = (v) => Math.max(1, Math.round(num(v, 8)));
  const rand = (n) => { let h = Math.imul(Math.round(n * 64) ^ 0x9e3779b9, 0x85ebca6b); h = Math.imul(h ^ (h >>> 13), 0xc2b2ae35); return ((h ^ (h >>> 16)) >>> 0) / 4294967296; };
  const noise = (x, y, across = 8, down = across) => {
    across = whole(across); down = whole(down); const u = wrap(x) / N * across, v = wrap(y) / N * down, a = Math.floor(u), b = Math.floor(v), s = (t) => t * t * (3 - 2 * t);
    const at = (i, j) => rand((i % across) + (j % down) * 101 + across * 7919 + down * 104729), p = s(u - a), q = s(v - b);
    return (at(a, b) * (1 - p) + at(a + 1, b) * p) * (1 - q) + (at(a, b + 1) * (1 - p) + at(a + 1, b + 1) * p) * q;
  };
  const bricks = (x, y, across = 4, down = 8, shift = .5) => {
    across = whole(across); down = whole(down); const h = N / down, w = N / across, py = wrap(y), row = Math.min(down - 1, Math.floor(py / h)), px = wrap(x + (row % 2 ? shift * w : 0)), c = Math.min(across - 1, Math.floor(px / w)), a = px - c * w, b = py - row * h;
    return { id: row * across + c, row, col: c, u: a / w, v: b / h, edge: Math.max(0, Math.min(a, b, w - 1 - a, h - 1 - b)) };
  };
  const cells = (x, y, across = 6) => {
    const n = Math.max(2, Math.round(num(across, 6))), u = wrap(x) / N * n, v = wrap(y) / N * n, a = Math.floor(u), b = Math.floor(v); let one = 9, two = 9, id = 0, dx = 0, dy = 0;
    for (let j = -2; j <= 2; j++) for (let i = -2; i <= 2; i++) {
      const k = (a + i + n * 2) % n + ((b + j + n * 2) % n) * n, px = a + i + .5 + (rand(k * 2 + n * 977) - .5) * .75, py = b + j + .5 + (rand(k * 2 + 1 + n * 977) - .5) * .75, d = Math.hypot(u - px, v - py);
      if (d < one) { two = one; one = d; id = k; dx = u - px; dy = v - py; } else if (d < two) two = d;
    }
    const c = (t) => Math.max(-1, Math.min(1, t * 1.5)); return { id, edge: Math.min(1, (two - one) * 1.5), dx: c(dx), dy: c(dy) };
  };
  function tile(...a) {
    const [tone, first, rest] = both(a, 'a tile'), given = list0(rest.length > 1 && rest.every((v) => typeof v === 'string') ? rest : first ?? '1a1c22 3a3f4a 646b78 959da8 ccd2d8'), c = given.length > 1 ? list(given) : ink(given[0]), last = c.length - 1, tones = new Float32Array(N * N), out = paper(N, N), g = out.getContext('2d'), im = g.createImageData(N, N);
    const light = (x, y) => { const v = Number(tone(x, y)); if (!Number.isFinite(v)) throw new Error(`its tone(${x}, ${y}) gives ${v}`); return Math.max(0, Math.min(1, v)); };
    for (let y = 0; y < N; y++) for (let x = 0; x < N; x++) tones[y * N + x] = light(x, y);
    for (const [dx, dy] of [[1, 0], [0, 1]]) { // a seam: far more change over the edge than anywhere inside. Its last 16 points are led over into its beginning
      const place = (k, i) => (dy ? k : i) * N + (dx ? k : i), step = (k) => { let s = 0; for (let i = 0; i < N; i++) s += Math.abs(tones[place(k, i)] - tones[place((k + 1) % N, i)]); return s / N; };
      const over = step(N - 1); if (over < 2.2 * (.02 + Math.max(...Array.from({ length: N - 1 }, (_, k) => step(k))))) continue;
      try { for (let k = N - 16; k < N; k++) for (let i = 0; i < N; i++) { const w = (k - N + 16.5) / 16, s = w * w * (3 - 2 * w), p = place(k, i); tones[p] = tones[p] * (1 - s) + light((dx ? k : i) - dx * N, (dy ? k : i) - dy * N) * s; } } catch { /* it can't be asked beyond its edge: it stays as it is */ }
    }
    for (let y = 0; y < N; y++) for (let x = 0; x < N; x++) { const i = y * N + x, k = c[Math.min(last, Math.floor(Math.min(.9999, tones[i]) * last + bayer(x, y)))]; im.data.set([k[0], k[1], k[2], 255], i * 4); }
    g.putImageData(im, 0, 0); out.tones = tones; out.w = out.h = N; return out;
  }
  // a tile's light and dark as a normal map: its light parts stand out in a 3D scene's light
  function bumps(t, strength = 1) {
    if (!t.tones) throw new Error('bumps() takes a tile made by Pixel.tile()'); const out = paper(N, N), g = out.getContext('2d'), im = g.createImageData(N, N), at = (x, y) => t.tones[wrap(y) * N + wrap(x)];
    const soft = (x, y) => (at(x, y) * 4 + 2 * (at(x - 1, y) + at(x + 1, y) + at(x, y - 1) + at(x, y + 1)) + at(x - 1, y - 1) + at(x + 1, y - 1) + at(x - 1, y + 1) + at(x + 1, y + 1)) / 16;
    for (let y = 0; y < N; y++) for (let x = 0; x < N; x++) { const a = (soft(x - 1, y) - soft(x + 1, y)) * 3 * strength, b = (soft(x, y + 1) - soft(x, y - 1)) * 3 * strength, l = Math.hypot(a, b, 1); im.data.set([(a / l + 1) * 127.5, (b / l + 1) * 127.5, (1 / l + 1) * 127.5, 255], (y * N + x) * 4); }
    g.putImageData(im, 0, 0); out.isBumps = true; return out;
  }

  // ---- using them ----
  const recipes = new WeakMap(), there = (pic, by) => { if (raw(pic)) { if (!recipes.has(pic)) recipes.set(pic, kinds[kindOf(pic)](pic)); return recipes.get(pic); } /* what a page's list says of a picture, in place of the picture: it's made then */ if (pic && pic.width) return pic; throw new Error(`Pixel.${by}() got no picture: there is none by that name`); };
  const now = () => performance.now() / 1000, pick = (pic, s) => pic.frames ? pic.at(s ?? now()) : pic;
  const frame = (pic, i = 0) => { pic = there(pic, 'frame'); const l = pic.frames; return l ? l[(Math.floor(num(i)) % l.length + l.length) % l.length] : pic; }; // one frame of a moving picture, by its number
  // in a 2D canvas: x, y is the picture's upper left corner; a moving picture shows the frame of its moment
  function draw(g, pic, x, y, scale = 3, flip = false, seconds) {
    const c = pick(there(pic, 'draw'), seconds), w = c.width * scale, h = c.height * scale; g.save(); g.imageSmoothingEnabled = false; g.translate(Math.round(x) + (flip ? w : 0), Math.round(y)); if (flip) g.scale(-1, 1); g.drawImage(c, 0, 0, w, h); g.restore();
  }
  // the same by its feet: x is its middle, ground the height it stands on, whatever room its drawing left below
  const stand = (g, pic, x, ground, scale = 3, flip = false, seconds) => { pic = there(pic, 'stand'); draw(g, pic, x - pic.width * scale / 2, ground - (pic.feet ?? pic.height) * scale, scale, flip, seconds); };
  const patterns = new WeakMap();
  function fill(g, t, x, y, w, h, scale = 3) { // a rectangle covered with a tile; rectangles side by side join
    t = there(t, 'fill'); let p = patterns.get(t); if (!p) patterns.set(t, p = g.createPattern(t, 'repeat')); p.setTransform(new DOMMatrix([scale, 0, 0, scale, 0, 0])); g.save(); g.imageSmoothingEnabled = false; g.fillStyle = p; g.fillRect(x, y, w, h); g.restore();
  }
  function three(THREE, pic, across = 1, down = across) { // a texture for a three.js material
    const c = pick(there(pic, 'three'), 0), m = new THREE.CanvasTexture(c); m.wrapS = m.wrapT = THREE.RepeatWrapping; m.repeat.set(across, down); m.anisotropy = 4; if (c.isBumps) return m;
    m.magFilter = THREE.NearestFilter; m.minFilter = THREE.NearestMipmapLinearFilter; m.colorSpace = THREE.SRGBColorSpace; return m;
  }

  // ---- saving them ----
  const strip = (pic) => { if (!pic.frames) return pic; const c = paper(pic.width * pic.frames.length, pic.height), g = c.getContext('2d'); pic.frames.forEach((f, i) => g.drawImage(f, i * pic.width, 0)); return c; };
  const bytes = (pic) => { const b = atob(strip(pic).toDataURL('image/png').split(',')[1]); return Uint8Array.from(b, (c) => c.charCodeAt(0)); };
  const hand = (data, name, type) => { const a = document.createElement('a'), u = URL.createObjectURL(new Blob([data], { type })); a.href = u; a.download = name; document.body.append(a); a.click(); a.remove(); setTimeout(() => URL.revokeObjectURL(u), 20000); };
  const save = (pic, name = 'picture') => hand(bytes(pic), name + '.png', 'image/png');
  const TABLE = Uint32Array.from({ length: 256 }, (_, n) => { for (let k = 0; k < 8; k++) n = n & 1 ? 0xedb88320 ^ (n >>> 1) : n >>> 1; return n; });
  function zip(files) { // [name, bytes] …, stored as they are
    const text = new TextEncoder(), parts = [], book = []; let at = 0;
    const words = (...v) => { const b = new DataView(new ArrayBuffer(v.reduce((n, [, s]) => n + s, 0))); let o = 0; for (const [x, s] of v) { s === 2 ? b.setUint16(o, x, true) : b.setUint32(o, x, true); o += s; } return new Uint8Array(b.buffer); };
    for (const [name, data] of files) {
      const n = text.encode(name); let crc = -1; for (const b of data) crc = TABLE[(crc ^ b) & 255] ^ (crc >>> 8); crc = (crc ^ -1) >>> 0;
      const same = [[20, 2], [0x800, 2], [0, 2], [0, 2], [0x5b99, 2], [crc, 4], [data.length, 4], [data.length, 4], [n.length, 2], [0, 2]], head = words([0x04034b50, 4], ...same);
      parts.push(head, n, data); book.push(words([0x02014b50, 4], [20, 2], ...same, [0, 2], [0, 2], [0, 2], [0, 4], [at, 4]), n); at += head.length + n.length + data.length;
    }
    const size = book.reduce((n, b) => n + b.length, 0); return new Blob([...parts, ...book, words([0x06054b50, 4], [0, 2], [0, 2], [files.length, 2], [files.length, 2], [size, 4], [at, 4], [0, 2])], { type: 'application/zip' });
  }

  // ---- a page that shows them all: Pixel.sheet({ title, sprites, moving, tiles, scene }) ----
  const CSS = `*{box-sizing:border-box}body{margin:0;background:var(--paper);color:var(--ink);font:14px/1.4 Archivo,Inter,system-ui,sans-serif}
.px-top{display:flex;flex-wrap:wrap;gap:12px 32px;align-items:end;justify-content:space-between;padding:clamp(20px,4vw,48px) clamp(16px,4vw,48px) 20px}.px-top h1{margin:0;font-size:clamp(38px,8vw,112px);line-height:.92;letter-spacing:-.045em;font-weight:750;max-width:14ch;text-wrap:balance}.px-top button{background:var(--accent);color:var(--on);border:0;font:600 15px/1 Archivo,Inter,system-ui,sans-serif;padding:0 22px;min-height:46px;cursor:pointer}
.px-scene{display:block;width:100%;height:max(var(--h)*2px,min(64vh,100vw*var(--h)/var(--w)));object-fit:cover;object-position:50% 100%;image-rendering:pixelated}
.px-grid{display:flex;flex-wrap:wrap;gap:1px;padding-block:1px}.px-grid figure{flex:1 1 min(46%,208px);margin:0;box-shadow:0 0 0 1px var(--line)}
.px-pic{height:208px;display:grid;place-items:center;overflow:hidden}.px-pic canvas{image-rendering:pixelated;display:block}.px-pic p{padding:16px;color:var(--ink);overflow-wrap:anywhere}figcaption{display:flex;align-items:center;gap:8px;min-height:44px;padding:2px 8px 2px 14px}figcaption span{color:var(--soft)}figcaption button{margin-left:auto;background:none;border:0;color:var(--link);font:inherit;min-height:40px;padding:0 8px;cursor:pointer}
button:hover{filter:brightness(1.12)}button:focus-visible{outline:2px solid var(--accent);outline-offset:2px}`;
  // the page's own --paper and --accent, as far as they can be read, and the other colours so that everything stands out against them
  function dress() {
    const root = document.documentElement, has = (k) => getComputedStyle(root).getPropertyValue(k).trim(), set = (k, v) => root.style.setProperty(k, v);
    const read = (k, or) => { const v = has(k), c = v && CSS_supports(v) ? v : (v.match(/#([0-9a-f]{6}|[0-9a-f]{3})\b/i) || [or])[0], g = paper(1, 1).getContext('2d'); g.fillStyle = c; g.fillRect(0, 0, 1, 1); set(k, c); return [...g.getImageData(0, 0, 1, 1).data].slice(0, 3); };
    const shine = (c) => { const [r, g, b] = c.map((v) => (v / 255) ** 2.2); return .2126 * r + .7152 * g + .0722 * b; }, apart = (a, b) => (Math.max(a, b) + .05) / (Math.min(a, b) + .05);
    const ground = shine(read('--paper', '#15171c')), accent = shine(read('--accent', '#ffb44a')), day = ground > .2;
    for (const [k, v] of Object.entries({ '--ink': day ? '#1c1a17' : '#eceae4', '--soft': day ? '#5c5850' : '#9aa0ab', '--line': day ? '#1c1a1733' : '#ffffff1f' })) if (!has(k)) set(k, v);
    set('--on', accent > .2 ? '#17130b' : '#ffffff'); set('--link', apart(accent, ground) < 3 ? 'var(--ink)' : 'var(--accent)'); root.style.colorScheme = day ? 'light' : 'dark';
  }
  const CSS_supports = (v) => window.CSS.supports('color', v);
  // where in the page an error came from, by the calls that led to it, in the words Chimera's play of a page has for it
  function cameFrom(e) {
    const row = String(e.stack || '').split('\n').map((l) => l.match(/((?:https?|file):[^\s()]*):(\d+):(\d+)\)?$/)).find((m) => m && !/\/pixel\.js$/.test(m[1])); if (!row) return '';
    const end = (u) => u.split(/[?#]/)[0].split('/').pop(), name = end(row[1]); return ` (${name === end(location.href) ? 'the page' : '`' + name + '`'}, line ${row[2]}, column ${row[3]})`;
  }
  // ---- whole lists at once: { sprites: { … }, moving: { … }, tiles: { … } }, as a sheet has them ----
  const full = (c) => { const d = c.getContext('2d').getImageData(0, 0, c.width, c.height).data; let n = 0; for (let i = 3; i < d.length; i += 4) if (d[i]) n++; return n / (d.length / 4); };
  const raw = (v) => typeof v === 'function' || Array.isArray(v) || !!spec(v), WHAT = { sprites: 'picture', moving: 'moving picture', tiles: 'tile' }, wrong = (kind, name, e) => console.error(`The ${WHAT[kind]} "${name}" can't be drawn: ${e.message}${cameFrom(e)}`);
  const past = (pics) => { const far = [0, 1].map((k) => Math.max(...pics.map((c) => c.far?.[k] || 0))), { width: w, height: h } = pics[0]; return far[0] > w * 1.25 || far[1] > h * 1.25 ? `. It's drawn as far as ${far[0]} x ${far[1]}, and its size is ${w} x ${h}` : ''; };
  const kinds = {
    sprites: (v, least = 1e-6) => { const c = raw(v) ? sprite(v) : v; if (c.frames) return kinds.moving(c, least); if (full(c) < least) throw new Error('it is nearly empty' + past([c])); return c; },
    moving: (v, least = 1e-6) => { const m = raw(v) ? moving(v) : v, u = m.frames.map((f) => f.toDataURL()); if (full(m.frames[0]) < least && full(m.frames[m.frames.length >> 1]) < least) throw new Error('it is nearly empty' + past(m.frames)); if (least > .01 && new Set(u).size < 2) throw new Error('all its pictures are alike, so nothing moves' + past(m.frames)); return m; },
    tiles: (v) => raw(v) ? tile(v) : v,
  };
  // what a thing in one list of everything is: a tile begins with its colours, a moving one takes p and t
  const kindOf = (v) => { const a = pair([v]).flat(), f = a.find((x) => typeof x === 'function'); return typeof a[0] === 'string' ? 'tiles' : f && f.length > 1 ? 'moving' : 'sprites'; };
  // the pictures of a game by their names. One that can't be drawn is told in the console, and a box stands in its place, so that the game goes on
  function make(art) {
    const out = {}, put = (kind, name, v) => { try { out[name] = kinds[kind](v); } catch (e) { wrong(kind, name, e); out[name] = kind === 'tiles' ? tile(() => .5) : sprite((p) => p.box(4, 4, 24, 24, 'purple')); } };
    for (const [k, v] of Object.entries(art)) if (kinds[k] && v && !raw(v) && !v.frames && !v.getContext) for (const [name, x] of Object.entries(v)) put(k, name, x); else put(kindOf(v), k, v);
    return out;
  }
  // a scene in its canvas, drawn again as time goes on: scene(g, seconds, art, p)
  function stage(cv, art, made, [w, h]) {
    cv.width = w; cv.height = h; const g = cv.getContext('2d', PLAIN), p = on(g), all = { ...made.sprites, ...made.moving, ...made.tiles }; let bad = false;
    return (s) => {
      if (bad) return; g.setTransform(1, 0, 0, 1, 0, 0); g.globalAlpha = 1; g.globalCompositeOperation = 'source-over'; g.imageSmoothingEnabled = false; g.clearRect(0, 0, w, h); const lent = !('p' in window); here = p; if (lent) window.p = p;
      try { art.scene(g, s, all, p); } catch (e) { bad = true; console.error(`The scene can't be drawn: ${e.message}${cameFrom(e)}`); } finally { here = null; if (lent) delete window.p; }
    };
  }
  const run = (live) => { const t0 = now(); let last = -1; const step = () => { const s = now() - t0, k = Math.floor(s * 30); if (k !== last) { last = k; for (const f of live) f(s); } requestAnimationFrame(step); }; requestAnimationFrame(step); };
  // one picture that fills the window: Pixel.scene({ sprites, moving, tiles, scene, sceneSize }), as a sheet has them
  function scene(art) {
    art = typeof art === 'function' ? { scene: art } : { ...art, scene: art.scene || art.draw }; if (typeof art.scene !== 'function') throw new Error('Pixel.scene() needs its scene: Pixel.scene({ sprites, moving, tiles, scene(g, t, art, p) { … } })');
    const made = {}; for (const k of ['sprites', 'moving', 'tiles']) made[k] = make({ [k]: art[k] || {} }); const size = (art.sceneSize || art.size || [320, 180]).map((v) => Math.max(16, Math.min(960, Math.round(num(v, 180)))));
    dress(); if (art.title && !document.title) document.title = art.title; const cv = document.createElement('canvas'), css = document.createElement('style'), wide = size[0] / size[1];
    css.textContent = `html,body{margin:0;height:100%;overflow:hidden;background:var(--paper)}.px-whole{display:block;width:100vw;height:100vh;object-fit:cover;object-position:50% 60%;image-rendering:pixelated}@media (max-aspect-ratio:${Math.round(wide * 70)}/100){.px-whole{object-fit:contain;object-position:50% 50%}}`; cv.className = 'px-whole'; if (art.title) cv.setAttribute('aria-label', art.title); cv.setAttribute('role', 'img');
    document.head.append(css); document.body.append(cv); const show = stage(cv, art, made, size); show(0); if (!matchMedia('(prefers-reduced-motion: reduce)').matches) run([show]); return { ...made.sprites, ...made.moving, ...made.tiles };
  }
  function sheet(art, into = document.body) {
    const el = (tag, cls, text) => { const e = document.createElement(tag); if (cls) e.className = cls; if (text !== undefined) e.textContent = text; return e; }, still = matchMedia('(prefers-reduced-motion: reduce)').matches, live = [], made = { sprites: {}, moving: {}, tiles: {} }, files = [];
    const css = el('style'); css.textContent = CSS; document.head.prepend(css); dress(); if (art.title && !document.title) document.title = art.title;
    const top = el('header', 'px-top'), all = el('button', '', 'Save all'); all.type = 'button'; all.onclick = () => hand(zip(files), (art.title || 'pixel-art').toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '') + '.zip', 'application/zip'); top.append(el('h1', '', art.title || 'Pixel art'), all); into.append(top);
    const place = el('canvas', 'px-scene'); if (art.scene) into.append(place);
    const grid = el('main', 'px-grid'); into.append(grid);
    for (const kind of ['sprites', 'moving', 'tiles']) {
      for (const [name, v] of Object.entries(art[kind] || {})) {
        const f = el('figure'), pic = el('div', 'px-pic'), cap = el('figcaption', '', name); if (kind !== 'sprites') cap.append(el('span', '', kind === 'tiles' ? 'tile' : 'moves')); f.append(pic, cap); grid.append(f);
        try {
          const m = made[kind][name] = kinds[kind](v, .03), w = m.width, h = m.height, k = Math.max(1, Math.floor(184 / Math.max(w, h)));
          if (kind === 'tiles') { pic.style.cssText = `background:url(${m.toDataURL()}) 0 0/192px;image-rendering:pixelated`; } else { const c = paper(w, h); c.style.width = w * k + 'px'; pic.append(c); const g = c.getContext('2d'), show = (s) => { g.clearRect(0, 0, w, h); g.drawImage(pick(m, s), 0, 0); }; show(0); if (m.frames && !still) live.push(show); }
          files.push([name + '.png', bytes(m)]); const b = el('button', '', 'PNG'); b.type = 'button'; b.setAttribute('aria-label', `Save ${name} as a PNG`); b.onclick = () => save(m, name); cap.append(b);
        } catch (e) { wrong(kind, name, e); pic.append(el('p', '', e.message)); }
      }
    }
    if (art.scene) {
      const [w, h] = art.sceneSize || [320, 112]; place.style.setProperty('--w', w); place.style.setProperty('--h', h); const show = stage(place, art, made, [w, h]); show(0); if (!still) live.push(show);
    }
    if (live.length) run(live);
    return made;
  }
  const inside = (k) => (...a) => { if (here && here[k]) return here[k](...a); throw new Error(`Pixel.${k}() isn't there: shapes belong in a picture, as p.${k}(…) in Pixel.sprite((p) => { … }, size), or in a scene(g, t, art, p)`); };
  return { ...Object.fromEntries('box ball tube roof poly line dots fade glow mirror clear beam reflect'.split(' ').map((k) => [k, inside(k)])), make, sprite, moving, frame, tile, bumps, colour, on, scene, draw, stand, fill, three, save, zip, sheet, noise, rand, bricks, cells, colours: () => Object.keys(shades) };
})();
// a tile may call these by their plain names, also in a page that forgot to take them out of the kit; the page's own come first
for (const [k, v] of Object.entries({ noise: Pixel.noise, rand: Pixel.rand, bricks: Pixel.bricks, cells: Pixel.cells, TURN: Math.PI * 2 })) if (!(k in window)) window[k] = v;
