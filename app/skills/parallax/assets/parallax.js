/* parallax.js: a painting in layers that a slow camera moves through, for the skill /parallax. Parallax({ … }) builds the
   whole page: it lays the pictures out behind one another, moves each as far as its depth says, and puts air, rain, snow,
   mist and flickering lamps between them. The camera's way ends where it began, so the loop has no jump.

   Everything is drawn once, onto canvases that only move afterwards. The browser's compositor does that by itself, so the
   page runs no code while it plays. It never reads a picture's points, so it works from a folder too. A picture that didn't
   come is left out, and what's written another way than the notes say is taken as it's meant. */
(() => {
  'use strict';
  const TURN = Math.PI * 2, STEPS = 96;
  const num = (v, or) => { const n = typeof v === 'string' ? parseFloat(v) * (/%\s*$/.test(v) ? 0.01 : 1) : v; return Number.isFinite(n) ? n : or; };
  const clamp = (v, a, b) => Math.min(b, Math.max(a, v));
  const chance = (n) => { const s = Math.sin(n * 127.1 + 11.7) * 43758.5453; return s - Math.floor(s); };
  const make = (kind, css, into) => { const e = document.createElement(kind); e.style.cssText = css; if (into) into.append(e); return e; };
  const paper = (w, h) => Object.assign(document.createElement('canvas'), { width: Math.max(1, Math.round(w)), height: Math.max(1, Math.round(h)) });
  // A colour as it was said, or the usual one where the browser doesn't know it. see gives it another strength.
  const probe = paper(1, 1).getContext('2d');
  const colour = (c, or) => { if (Array.isArray(c)) c = `rgb(${c.slice(0, 3).join()})`; if (typeof c !== 'string') return or; c = c.trim(); if (/^([0-9a-f]{3}|[0-9a-f]{6})$/i.test(c)) c = '#' + c; return CSS.supports('color', c) ? c : or; };
  const rgb = (c) => { probe.fillStyle = '#000'; probe.fillStyle = c; const s = probe.fillStyle; return s[0] === '#' ? [1, 3, 5].map((i) => parseInt(s.slice(i, i + 2), 16)) : s.match(/[\d.]+/g).slice(0, 3).map(Number); };
  const see = (c, a) => `rgba(${rgb(c).join()},${a})`;

  // How strong a kind of weather is: .7, true, 'heavy', '40%'.
  const SAID = { none: 0, off: 0, no: 0, false: 0, faint: 0.2, light: 0.3, soft: 0.3, thin: 0.3, little: 0.3, drizzle: 0.3, medium: 0.55, some: 0.45, on: 0.55, yes: 0.55, true: 0.55, strong: 0.85, heavy: 0.9, thick: 0.85, dense: 0.85, storm: 1 };
  const much = (v) => {
    if (v && typeof v === 'object') v = v.amount ?? v.strength ?? v.density ?? v.level ?? true;
    if (v === true) return 0.55;
    if (typeof v === 'string' && v.trim().toLowerCase() in SAID) return SAID[v.trim().toLowerCase()];
    const n = num(v, v ? 0.55 : 0);
    return clamp(n > 2 ? n / 100 : n, 0, 1); // 40 is meant as a share, too
  };
  const KINDS = { rain: ['rain', 'drizzle', 'storm'], snow: ['snow'], mist: ['mist', 'fog', 'haze', 'smoke'], dust: ['dust', 'pollen', 'motes'], embers: ['embers', 'sparks', 'ash'], fireflies: ['fireflies'] };
  function weatherOf(o) {
    const w = {}, said = o.weather ?? o.effects;
    const from = typeof said === 'string' ? Object.fromEntries(said.split(/[\s,;+]+|\band\b/).filter(Boolean).map((k) => [k.toLowerCase(), true])) : Array.isArray(said) ? Object.fromEntries(said.map((k) => typeof k === 'string' ? [k.toLowerCase(), true] : [String(k?.type ?? k?.kind ?? k?.name).toLowerCase(), k])) : said || {};
    for (const [kind, names] of Object.entries(KINDS)) w[kind] = Math.max(0, ...names.map((n) => much(o[n] ?? from[n])));
    return w;
  }

  // The sky by its name, in whole words: a skyline or a back street is land, and so is whatever has an outline or a top.
  const SKY = /(^|[/_-])(sky|skies|back|backdrop|background)([_-]?\d+)?(\.\w+)?$/i;
  const land = (l) => !!l.edge || num(l.top, 0) > 0;
  // The layers as they're meant: from the farthest to the nearest, each with a depth from 0 to 1.
  function layersOf(list) {
    if (list && !Array.isArray(list)) list = Object.entries(list).map(([name, l]) => typeof l === 'string' ? { name, src: l } : { name, ...l });
    const all = (list || []).map((l, i) => {
      l = typeof l === 'string' ? { src: l } : { ...l };
      l.src = l.src ?? l.image ?? l.url ?? l.file ?? l.path ?? l.picture; l.at = i;
      l.deep = num(l.depth ?? l.z ?? l.distance, NaN);
      l.thing = l.thing === true || l.x != null || l.foot != null || !!l.moves && l.top == null;
      l.sky = !l.thing && !land(l) && (SKY.test(l.src || '') || SKY.test(l.name || ''));
      return l;
    }).filter((l) => typeof l.src === 'string' && l.src);
    const n = all.length, said = all.filter((l) => !Number.isNaN(l.deep));
    if (said.length < n || new Set(said.map((l) => l.deep)).size < Math.min(2, n)) all.forEach((l, i) => { l.deep = n > 1 ? i / (n - 1) : 0; }); // not all of them say it: as they stand in the list
    else {
      const most = Math.max(...all.map((l) => l.deep)), least = Math.min(0, ...all.map((l) => l.deep)), sky = all.find((l) => l.sky);
      const turned = n > 1 && sky && sky.deep === most; // depth as the distance: the sky has the largest
      all.forEach((l) => { l.deep = most > 1 || least < 0 || turned ? (l.deep - least) / (most - least || 1) : l.deep; if (turned) l.deep = 1 - l.deep; });
      all.sort((a, b) => a.deep - b.deep || a.at - b.at);
    }
    all.sort((a, b) => b.sky - a.sky); // whatever its number says, nothing is behind the sky
    if (all.length && (all[0].sky || !all[0].thing && !land(all[0]))) { all[0].sky = true; all[0].thing = false; all[0].deep = 0; }
    return all;
  }

  // Where a stretch of land begins, by its edge ('a872…': for each 24th of its width, 0 at its top to z at its foot): most of
  // it, and all of it. A mast or a chimney sticks up above that.
  function outline(l) {
    const e = typeof l.edge === 'string' ? [...l.edge.toLowerCase()].map((c) => parseInt(c, 36) / 35) : Array.isArray(l.edge) ? l.edge.map((v) => num(v, NaN)) : [];
    l.rim = e.filter((v) => v >= 0 && v <= 1); if (l.rim.length < 6) l.rim = [0, 0, 0, 0, 0, 0];
    const up = [...l.rim].sort((a, b) => a - b); l.most = up[Math.floor(up.length * 0.6)]; l.all = Math.min(0.97, up[Math.floor(up.length * 0.95)]);
  }

  // Small pictures that repeat without a seam: what hangs over an edge is drawn at the other one as well.
  function tile(w, h, dense, draw) {
    const c = paper(w * dense, h * dense), g = c.getContext('2d');
    draw((x, y, r, f) => { for (const a of [-w, 0, w]) for (const b of [-h, 0, h]) if (x + a > -r && x + a < w + r && y + b > -r && y + b < h + r) { g.setTransform(dense, 0, 0, dense, (x + a) * dense, (y + b) * dense); f(g); } });
    return c;
  }
  const blob = (g, r, c, a) => { const s = g.createRadialGradient(0, 0, 0, 0, 0, r); s.addColorStop(0, see(c, a)); s.addColorStop(0.45, see(c, a * 0.45)); s.addColorStop(1, see(c, 0)); g.fillStyle = s; g.fillRect(-r, -r, 2 * r, 2 * r); };

  function Parallax(o = {}) {
    if (Array.isArray(o)) o = { layers: o };
    const LOOP = clamp(num(o.seconds ?? o.loop ?? o.duration, 48), 12, 240) * 1000, move = clamp(num(o.camera ?? o.move ?? o.speed, 1), 0, 2);
    const w = weatherOf(o), wind = clamp(num(o.wind, 0.15), -1, 1), layers = layersOf(o.layers ?? o.images ?? o.pictures);
    const air = colour(o.air ?? o.haze_colour ?? o.color, '#6d7c90'), haze = clamp(num(o.haze, 0.4), 0, 1);
    if (o.title) document.title = o.title;
    const holder = typeof o.into === 'string' ? document.querySelector(o.into) : o.into;
    if (!holder) for (const e of [document.documentElement, document.body]) e.style.cssText += ';margin:0;height:100%;overflow:hidden;background:#07090c';
    const stage = make('div', `position:relative;overflow:hidden;width:100%;height:${holder ? '100%' : '100dvh'};min-height:${holder ? '240px' : '0'};contain:strict;background:linear-gradient(${see(air, 0.25)},${air} 60%,${see(air, 0.3)}),#07090c`, holder || document.body);
    stage.className = 'parallax'; stage.setAttribute('role', 'img'); stage.setAttribute('aria-label', o.title || document.title || 'A painted scene');
    const sheets = [], still = matchMedia('(prefers-reduced-motion: reduce)');
    let runs = [], now = 0, seen = true, held = still.matches, W = 0, H = 0, ready = false;

    // Where the camera is: to one side and to the other, forwards and back again. All of it comes round after one loop.
    const camera = (t) => ({ x: Math.sin(t * TURN), y: Math.sin(t * TURN * 2 + 1), z: (1 - Math.cos(t * TURN)) / 2 });
    const far = (deep) => 1 / (0.05 + 0.95 * deep); // how far away a depth is; the nearest is 1
    function path(deep, F, left, top, plus = '') {
      const d = far(deep), frames = [];
      for (let i = 0; i <= STEPS; i++) {
        const c = camera(i / STEPS), s = d / (d - 0.15 * move * c.z), x = -c.x * 0.07 * move * F / d, y = c.y * 0.006 * move * H / d;
        frames.push({ transform: `translate3d(${x.toFixed(2)}px,${y.toFixed(2)}px,0) scale(${s.toFixed(5)})${plus}` });
      }
      return [frames, `${(W / 2 - left).toFixed(1)}px ${(H * 0.45 - top).toFixed(1)}px`];
    }
    const run = (e, frames, ms = LOOP, more = {}) => { e.style.willChange = 'transform, opacity'; const a = e.animate(frames, { duration: ms, iterations: Infinity, ...more }); a.pause(); a.currentTime = now; runs.push(a); return a; };
    const parts = (ms) => LOOP / Math.max(1, Math.round(LOOP / ms)); // about as long, and a whole number of times in the loop

    // A picture is drawn once, with the air before it: the farther away, the more of it.
    function draw(l) {
      const c = paper(l.img.naturalWidth || 1024, l.img.naturalHeight || 576), g = c.getContext('2d');
      g.drawImage(l.img, 0, 0, c.width, c.height);
      if (l.sky) return c;
      g.globalCompositeOperation = 'source-atop';
      const a = haze * 0.75 * (1 - l.deep) ** 1.6, s = g.createLinearGradient(0, 0, 0, c.height);
      s.addColorStop(0, see(air, a * 0.6)); s.addColorStop(1, see(air, a));
      g.fillStyle = s; g.fillRect(0, 0, c.width, c.height);
      g.fillStyle = `rgba(4,7,12,${(0.34 * clamp((l.deep - 0.45) / 0.55, 0, 1)).toFixed(3)})`; // what's near stands darker before it
      g.fillRect(0, 0, c.width, c.height);
      return c;
    }

    function place(l, i) {
      const F = Math.max(W, H * 1.3), ratio = l.canvas.width / l.canvas.height, wide = F * (1 + 0.16 * move / far(l.deep)) + 8;
      let left, top, bw, bh;
      if (l.sky) {
        bh = Math.max(H * (1 + 0.03 * move), wide / ratio); bw = bh * ratio; left = (W - bw) / 2; top = (H - bh) / 2;
      } else if (l.thing) {
        bh = clamp(num(l.height ?? l.size, 0.32), 0.03, 1.2) * H; bw = bh * ratio;
        if (bw > 0.8 * W) { bw = 0.8 * W; bh = bw / ratio; }
        // It stands behind the next stretch of land, which hides its foot, where that leaves the most of it to be seen. But it stays on
        // the ground, before the outline of the land behind it: a boat behind the houses shows its masts, and doesn't fly over the roofs.
        const lands = layers.slice(i + 1).filter((n) => !n.thing), next = lands[0], past = layers.slice(0, i).reverse().find((n) => !n.thing && !n.sky);
        const ground = past && !/float|hover|fly/i.test(l.moves) ? past.box.top + past.box.high * past.all + 0.03 * H : 0;
        const rim = (x) => Math.min(...lands.map((n) => n.box.top + n.box.high * n.rim[clamp(Math.floor((x - n.box.left) / n.box.wide * n.rim.length), 0, n.rim.length - 1)]));
        const shown = (x, foot) => { let s = 0; for (let k = 0; k < 9; k++) s += clamp((Math.min(foot, rim(x + (k - 4) / 9 * bw)) - (foot - bh)) / bh, 0, 1); return s / 9; };
        let foot = num(l.foot ?? l.y ?? l.bottom, NaN) * H, x = num(l.x, NaN) * W;
        const places = Number.isNaN(x) ? Array.from({ length: 25 }, (_, k) => W * (0.5 + (k % 2 ? 1 : -1) * Math.ceil(k / 2) * 0.026)) : [clamp(x, -0.5 * W, 1.5 * W)];
        if (Number.isNaN(foot)) foot = next ? Math.min(Math.max(next.box.top + next.box.high * next.all + 0.015 * H, ground), 0.98 * H) : 0.95 * H;
        const best = () => places.reduce((a, b) => next && shown(b, foot) > shown(a, foot) + 0.04 ? b : a);
        x = best();
        if (next && l.foot == null) while (shown(x, foot) < (foot > ground ? 0.66 : 0.35) && foot > 0.2 * H) { foot -= 0.02 * H; x = best(); }
        left = x - bw / 2; top = foot - bh;
      } else {
        const low = H * 1.03; // below that nobody sees whether it ends
        bw = wide; bh = bw / ratio;
        if (topOf(l) * H + bh * (1 - l.most) < low) { const k = clamp((low - topOf(l) * H) / (bh * (1 - l.most)), 1, 1.2); bw *= k; bh *= k; }
        top = Math.max(topOf(l) * H - l.most * bh, low - bh);
        left = (W - bw) / 2;
      }
      l.box = { left, top, wide: bw, high: bh };
      l.node.style.cssText = `position:absolute;left:${left.toFixed(1)}px;top:${top.toFixed(1)}px;width:${bw.toFixed(1)}px;height:${bh.toFixed(1)}px;z-index:${i * 10}`;
      l.canvas.style.cssText = 'position:absolute;inset:0;width:100%;height:100%;display:block';
      const [frames, origin] = path(l.deep, F, left, top); l.node.style.transformOrigin = origin; run(l.node, frames);
      const m = l.moves === true ? 'bob' : String(l.moves || '').toLowerCase();
      if (m && l.thing) {
        const on = l.inner, swing = (f, ms) => run(on, Array.from({ length: 25 }, (_, k) => ({ transform: f(Math.sin(k / 24 * TURN)) })), parts(ms));
        if (/drift|cross|sail|walk|fly|pass|left|right/.test(m)) { // right across the picture, out of sight where it begins anew
          const back = /left/.test(m) || /left/i.test(l.direction || ''), a = -left - bw * 1.3 - 0.1 * W, b = W - left + bw * 0.3 + 0.1 * W, from = clamp((0 - a) / (b - a), 0, 1);
          run(on, [{ transform: `translateX(${back ? b : a}px)` }, { transform: `translateX(${back ? a : b}px)` }], LOOP, { iterationStart: back ? 1 - from : from });
        } else if (/sway|swing/.test(m)) { on.style.transformOrigin = '50% 100%'; swing((s) => `rotate(${(1.4 * s).toFixed(3)}deg)`, 7000); }
        else if (/float|hover/.test(m)) swing((s) => `translateY(${(4 * s).toFixed(3)}%)`, 9000);
        else { on.style.transformOrigin = '50% 80%'; swing((s) => `translateY(${(1.1 * s).toFixed(3)}%) rotate(${(0.9 * s).toFixed(3)}deg)`, 6500); }
      }
    }
    const topOf = (l) => clamp(num(l.top, 1 - num(l.size ?? l.height, 0.58 - 0.3 * l.deep)), 0, 0.95);

    // A lamp's glow lies on its layer and moves with it. No two flicker alike.
    function lamps(l, i) {
      const list = (Array.isArray(l.lamps ?? l.lights) ? l.lamps ?? l.lights : []).map((p) => Array.isArray(p) ? { x: p[0], y: p[1], colour: typeof p[2] === 'string' ? p[2] : p[3], size: typeof p[2] === 'number' ? p[2] : p[4] } : p || {});
      list.slice(0, 12).forEach((p, k) => {
        const x = num(p.x, NaN), y = num(p.y, NaN); if (Number.isNaN(x) || Number.isNaN(y)) return;
        const size = clamp(num(p.size, 1), 0.2, 6), r = 64, c = paper(2 * r, 2 * r), g = c.getContext('2d'), hue = colour(p.colour ?? p.color, '#ffb765');
        g.translate(r, r); blob(g, r, hue, 0.62); blob(g, r * 0.22, '#fff3d6', 0.7);
        c.style.cssText = `position:absolute;left:${(x > 1 ? x / 100 : x) * 100}%;top:${(y > 1 ? y / 100 : y) * 100}%;width:${(0.13 * size * H).toFixed(1)}px;height:${(0.13 * size * H).toFixed(1)}px;margin:${(-0.065 * size * H).toFixed(1)}px;pointer-events:none`;
        l.inner.append(c); l.glows.push(c);
        const at = i * 31 + k * 7, f = clamp(num(p.flicker, 0.3), 0, 1), frames = Array.from({ length: 13 }, (_, s) => { const q = chance(at + s % 12); return { opacity: (1 - f * (q > 0.86 ? 1 : 0.55 * q)).toFixed(3) }; });
        run(c, frames, parts(3600 + 2600 * chance(at + 50)));
      });
    }

    // A sheet of rain or snow hangs between two layers and repeats, so that it can fall for ever.
    function fall(z, pic, w1, h1, ms, turn, dx = 0, sway = 0, strength = 1) {
      const e = make('div', `position:absolute;left:${-0.25 * W - w1}px;top:${-0.2 * H - h1}px;width:${1.5 * W + 2 * w1}px;height:${1.4 * H + 2 * h1}px;z-index:${z};pointer-events:none;opacity:${strength};background:url(${pic}) 0 0/${w1}px ${h1}px`, stage);
      const n = sway ? 48 : 1; ms = parts(ms); sheets.push(e);
      run(e, Array.from({ length: n + 1 }, (_, k) => ({ transform: `rotate(${turn}deg) translate3d(${(dx * w1 * k / n + sway * Math.sin(k / n * TURN)).toFixed(2)}px,${(h1 * (k / n)).toFixed(2)}px,0)` })), ms);
    }
    const kept = {}; // the small pictures are drawn once, whatever becomes of the window
    const pic = (name, f) => kept[name] ??= f().toDataURL();
    function weather() {
      const n = layers.length, dense = Math.min(2, devicePixelRatio || 1), behind = Math.max(1, (n - 1) * 10 - 5), middle = Math.max(1, Math.floor(n / 2) * 10 - 5), front = n * 10 + 5;
      if (w.rain) [[middle, 220, 0.9, 11, 1500, 0.34], [behind, 300, 1.2, 22, 980, 0.42], [front, 430, 1.8, 46, 720, 0.4]].forEach(([z, size, thick, long, ms, a], k) => {
        const p = pic('rain' + k, () => tile(size, size, dense, (put) => { for (let i = 0; i < Math.round((k === 2 ? 14 : 44) * (0.35 + w.rain)); i++) { const l = long * (0.6 + 0.8 * chance(i + k * 90)); put(chance(i * 3 + k) * size, chance(i * 5 + k + 9) * size, l + 2, (g) => { const s = g.createLinearGradient(0, -l, 0, 0); s.addColorStop(0, 'rgba(214,228,245,0)'); s.addColorStop(1, `rgba(214,228,245,${a})`); g.fillStyle = s; g.fillRect(-thick / 2, -l, thick, l); }); } }));
        fall(z, p, size, size, ms, -24 * wind); // turned that way it falls to the right
      });
      if (w.snow) [[middle, 260, 1.1, 15000], [behind, 340, 2, 11000], [front, 520, 4.2, 8000]].forEach(([z, size, r, ms], k) => {
        const p = pic('snow' + k, () => tile(size, size, dense, (put) => { for (let i = 0; i < Math.round((k === 2 ? 12 : 46) * (0.3 + w.snow)); i++) { const s = r * (0.6 + 0.9 * chance(i + k * 70)); put(chance(i * 3 + k) * size, chance(i * 7 + k) * size, s * 2, (g) => blob(g, s * 1.8, '#f4f8ff', 0.95)); } }));
        fall(z, p, size, size, ms, 0, Math.sign(Math.round(wind * 4)), 14 + 10 * k, k === 2 ? 0.75 : 0.9);
      });
      for (const [kind, hue, count] of [['dust', '#ffe9c0', 26], ['embers', '#ff9a3c', 20], ['fireflies', '#d8ff7a', 9]]) if (w[kind]) [middle, behind, front].forEach((z, k) => {
        const size = 320 + 120 * k, r = (kind === 'fireflies' ? 3.4 : 1.7) * (1 + k * 0.5);
        const p = pic(kind + k, () => tile(size, size, dense, (put) => { for (let i = 0; i < Math.round(count * (0.35 + w[kind])); i++) put(chance(i * 3 + k * 40) * size, chance(i * 7 + k * 40) * size, r * 2, (g) => blob(g, r * (0.7 + chance(i)), hue, 0.85)); }));
        fall(z, p, size, size, 26000 - 5000 * k, 0, -(Math.sign(wind) || 1), 26, 0.8);
        runs[runs.length - 1].effect.updateTiming({ direction: 'reverse' }); // they rise, and go with the wind all the same
        run(sheets[sheets.length - 1], Array.from({ length: 9 }, (_, i) => ({ opacity: (0.45 + 0.5 * chance(i % 8 + k * 5)).toFixed(2) })), parts(9000 + 2000 * k));
      });
      if (w.mist) for (let i = 1; i < Math.max(2, n); i++) { // a bank before each layer but the last, at the foot of what's behind it
        const p = pic('mist' + (i % 3), () => tile(1100, 260, 0.5, (put) => { for (let q = 0; q < 26; q++) { const r = 60 + 90 * chance(q + i * 40); put(chance(q * 3 + i * 40) * 1100, 130 + (chance(q * 5 + i) - 0.5) * 60, r, (g) => { g.scale(1.9, 1); blob(g, Math.min(r, 96), '#ffffff', 0.17); }); } }));
        const l = layers[i] || { deep: 1 }, next = layers.slice(i).find((q) => !q.thing), wide = 1100 * Math.max(1, H / 700) * (0.8 + 0.7 * l.deep), high = 0.42 * H, y = (next ? topOf(next) : 0.7) * H - 0.3 * high;
        const c = paper(275, 65), g = c.getContext('2d'); // in the colour of the air
        const e = make('div', `position:absolute;left:${-wide}px;top:${y.toFixed(1)}px;width:${W + 2.2 * wide}px;height:${high.toFixed(1)}px;z-index:${i * 10 - 3};pointer-events:none;opacity:${(w.mist * (0.95 - 0.35 * l.deep)).toFixed(3)}`, stage), im = new Image();
        im.onload = () => { g.drawImage(im, 0, 0, 275, 65); g.globalCompositeOperation = 'source-in'; g.fillStyle = `rgb(${rgb(air).map((v) => Math.round(v + (255 - v) * 0.35)).join()})`; g.fillRect(0, 0, 275, 65); e.style.background = `url(${c.toDataURL()}) 0 0/${wide}px 100%`; };
        im.src = p; sheets.push(e);
        const s = i % 2 || Math.abs(wind) > 0.1 ? Math.sign(wind) || 1 : -1; run(e, [{ transform: `translate3d(${s > 0 ? 0 : wide}px,0,0)` }, { transform: `translate3d(${s > 0 ? wide : 0}px,0,0)` }], parts(LOOP * (l.deep > 0.6 ? 0.75 : 1)));
      }
      sheets.push(make('div', `position:absolute;inset:0;z-index:${n * 10 + 8};pointer-events:none;background:radial-gradient(ellipse at 50% 45%,transparent 55%,rgba(3,5,9,${clamp(num(o.vignette, 0.5), 0, 1)}))`, stage)); // dark corners
    }

    function lay() {
      const box = stage.getBoundingClientRect(); if (!ready || box.width < 2 || box.height < 2) return;
      now = at(); clock = 0; runs.forEach((a) => a.cancel()); runs = []; sheets.splice(0).forEach((e) => e.remove());
      W = stage.clientWidth; H = stage.clientHeight;
      for (const thing of [false, true]) layers.forEach((l, i) => { if (!!l.thing === thing) { l.glows.splice(0).forEach((e) => e.remove()); place(l, i); lamps(l, i); } }); // the land first: a thing goes by what's before and behind it
      weather(); go();
    }
    const at = () => clock ? (now + performance.now() - clock) % LOOP : now;
    let clock = 0;
    function go() { // it stands still while nobody sees it, while it's held, and where less movement is asked for
      const on = ready && seen && !document.hidden && !held; now = at(); clock = on ? performance.now() : 0;
      for (const a of runs) if (on) a.play(); else a.pause();
      stage.dataset.playing = on;
    }
    const set = (seconds) => { now = ((num(seconds, 0) * 1000) % LOOP + LOOP) % LOOP; clock = clock && performance.now(); for (const a of runs) a.currentTime = now; };
    const hold = (v = !held) => { held = v; go(); };

    const done = Promise.all(layers.map((l) => new Promise((ok) => { const img = l.img = new Image(); img.decoding = 'async'; img.onload = () => ok(l); img.onerror = () => ok(null); img.src = l.src; setTimeout(() => ok(img.complete && img.naturalWidth ? l : null), 20000); }))).then((came) => {
      for (let i = layers.length; i--;) if (!came[i]) layers.splice(i, 1); // one that didn't come is left out
      layers.forEach((l) => { l.canvas = draw(l); outline(l); l.node = make('div', '', stage); l.node.className = 'layer'; l.inner = make('div', 'position:absolute;inset:0', l.node); l.inner.append(l.canvas); l.glows = []; });
      if (held) now = LOOP * 0.12; // a moment that shows its depth
      ready = true; lay(); stage.animate([{ opacity: 0 }, { opacity: 1 }], { duration: held ? 1 : 900 });
      return scene;
    });
    const scene = { stage, layers, loop: LOOP / 1000, at: set, play: () => hold(false), pause: () => hold(true), get time() { return at() / 1000; }, get playing() { return stage.dataset.playing === 'true'; }, get runs() { return runs; }, ready: done };
    stage.parallax = scene;
    let wait = 0;
    new ResizeObserver(() => { cancelAnimationFrame(wait); wait = requestAnimationFrame(() => { if (stage.clientWidth !== W || stage.clientHeight !== H) lay(); }); }).observe(stage);
    new IntersectionObserver((e) => { seen = e[e.length - 1].isIntersecting; go(); }).observe(stage);
    document.addEventListener('visibilitychange', go);
    still.addEventListener('change', () => hold(still.matches));
    stage.addEventListener('click', () => hold());
    addEventListener('keydown', (e) => { if (e.code === 'Space' && !e.repeat && (e.target === document || e.target === document.body)) { e.preventDefault(); hold(); } });
    return scene;
  }
  globalThis.Parallax = Parallax;
})();
