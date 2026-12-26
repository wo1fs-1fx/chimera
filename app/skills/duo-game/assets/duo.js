// duo.js: Chimera's Duo block, for the skills duo-game and duo-3d. Chimera puts it beside the page: don't change it.
// It fits a game to the screen it's on and reads the thumbs. The iPhone Duo: its outer screen is 382×580 in Safari
// (594×368 on its side), its inner one 669×867 (951×585), and it folds. duoLayout(W, H, options) says where the game,
// the thumb pads and, folded like a book, the second half's panel go; DUO keeps that current (DUO.on), reads the
// sticks (DUO.stick) and buttons (DUO.button, DUO.pressed, DUO.down), draws them (DUO.draw, once a frame) and plays
// short sounds (DUO.sound). DUO.set({ over: true }) lays the pads over a game that fills the screen.
const duoRect = (x, y, w, h, side) => { const a = Math.round(x), b = Math.round(y); return { x: a, y: b, w: Math.round(x + w) - a, h: Math.round(y + h) - b, side }; };
function duoLayout(W, H, o = {}) {
  const s = o.safe || { t: 0, r: 0, b: 0, l: 0 }, X = s.l, Y = s.t, w = W - s.l - s.r, h = H - s.t - s.b, R = duoRect;
  const two = (a, b, book) => book
    ? { mode: "book", game: a, panel: b, pads: [R(a.x, a.y + a.h / 2, a.w * 0.7, a.h / 2, "left"), R(b.x + b.w * 0.3, b.y + b.h / 2, b.w * 0.7, b.h / 2, "right")] }
    : { mode: "table", game: a, panel: null, pads: [R(b.x, b.y, b.w / 2, b.h, "left"), R(b.x + b.w / 2, b.y, b.w / 2, b.h, "right")] };
  const g = (o.segments || []).filter((q) => q.width > 0 && q.height > 0);
  if (g.length > 1) { // the fold, as the browser tells it: side by side is a book, one above the other a laptop
    const book = Math.abs(g[0].x - g[1].x) > Math.abs(g[0].y - g[1].y), [p, q] = (book ? g[0].x <= g[1].x : g[0].y <= g[1].y) ? g : [g[1], g[0]];
    return two(R(p.x, p.y, p.width, p.height), R(q.x, q.y, q.width, q.height), book);
  }
  if (!o.touch) return { mode: "desk", game: R(X, Y, w, h), panel: null, pads: [] };
  if (o.split || o.posture === "folded") return w >= h ? two(R(X, Y, w, h / 2), R(X, Y + h / 2, w, h / 2), false) : two(R(X, Y, w / 2, h), R(X + w / 2, Y, w / 2, h), true);
  const small = Math.min(w, h) < 500;
  if (small || o.over) return { mode: small ? "cover" : "big", game: R(X, Y, w, h), panel: null, pads: w >= h // the pads over the game
    ? [R(X, Y + h * 0.3, w * 0.42, h * 0.7, "left"), R(X + w * 0.58, Y + h * 0.3, w * 0.42, h * 0.7, "right")] : [R(X, Y + h * 0.45, w / 2, h * 0.55, "left"), R(X + w / 2, Y + h * 0.45, w / 2, h * 0.55, "right")] };
  if (w >= h) { const r = Math.min(190, Math.max(120, w * 0.15)); return { mode: "big", game: R(X + r, Y, w - 2 * r, h), panel: null, pads: [R(X, Y, r, h, "left"), R(X + w - r, Y, r, h, "right")] }; }
  const p = Math.min(300, Math.max(200, h * 0.27));
  return { mode: "big", game: R(X, Y, w, h - p), panel: null, pads: [R(X, Y + h - p, w / 2, p, "left"), R(X + w / 2, Y + h - p, w / 2, p, "right")] };
}
window.DUO = (() => {
  const RAD = 56, ui = document.createElement("canvas"), g = ui.getContext("2d"), probe = document.createElement("div"), framed = window !== window.parent;
  ui.style.cssText = "position:fixed;left:0;top:0;pointer-events:none;z-index:5";
  probe.style.cssText = "position:fixed;inset:0;visibility:hidden;pointer-events:none;padding:env(safe-area-inset-top) env(safe-area-inset-right) env(safe-area-inset-bottom) env(safe-area-inset-left)";
  document.body.append(ui, probe);
  const d = { touch: matchMedia("(pointer: coarse)").matches, split: false, over: false, uses: ["left", "right"], labels: {}, used: {}, buttons: [], sticks: {},
    held: {}, hit: {}, force: {}, fns: [], hidden: document.hidden, muted: false, given: null };
  const inside = (r, x, y) => r && x >= r.x && y >= r.y && x < r.x + r.w && y < r.y + r.h;
  // Where a pad's stick waits for its thumb: near the screen's outer edge, low down.
  const rest = (p) => ({ x: p.side === "left" ? p.x + Math.min(p.w / 2, 120) : p.x + p.w - Math.min(p.w / 2, 120), y: Math.min(p.y + p.h * 0.62, p.y + p.h - 86) });
  function fit() {
    let segs = d.force.segments, pos = d.force.posture || navigator.devicePosture?.type;
    try { if (!("segments" in d.force)) segs = (window.viewport || visualViewport).segments; } catch { /* no fold here */ }
    // The edges the phone keeps (its home bar): Chimera tells a page in its frame how far the frame reaches into them,
    // since a frame sees the whole window's; on its own the page reads them itself.
    const c = getComputedStyle(probe), n = (k) => parseFloat(c[k]) || 0, W = innerWidth, H = innerHeight, k = Math.min(devicePixelRatio || 1, 2);
    const safe = d.given || (framed ? { t: 0, r: 0, b: 0, l: 0 } : { t: n("paddingTop"), r: n("paddingRight"), b: n("paddingBottom"), l: n("paddingLeft") });
    const L = (d.layout = duoLayout(W, H, { touch: d.touch, split: d.split, over: d.over, posture: pos, segments: segs, safe }));
    ui.width = W * k; ui.height = H * k; ui.style.width = W + "px"; ui.style.height = H + "px"; g.setTransform(k, 0, 0, k, 0, 0);
    const [lp, rp] = ["left", "right"].map((s) => L.pads.find((p) => p.side === s)), m = 34;
    const keep = (x, y) => ({ x: Math.min(Math.max(x, m), W - m), y: Math.min(Math.max(y, m), H - m) });
    // Buttons round the right stick, up and to the left of it, where the thumb reaches: never in a top corner.
    const arc = [[0, -1], [-0.72, -0.72], [-1, 0], [-0.3, -1.6]];
    d.buttons.forEach((b, i) => { const c0 = rp && rest(rp), a = arc[i % 4], r = 108 + (i >> 2) * 70; b.at = c0 && keep(c0.x + a[0] * r, c0.y + a[1] * r); });
    const corner = lp ? { x: lp.x + 10, y: lp.y + 10 } : { x: L.game.x + 10, y: L.game.y + L.game.h - 54 };
    d.splitAt = d.touch && lp && (L.mode === "big" || d.split) && !(segs && segs.length > 1) ? duoRect(corner.x, corner.y, 44, 44) : null;
    d.soundAt = d.touch ? duoRect(corner.x + (d.splitAt ? 48 : 0), corner.y, 44, 44) : null;
    d.fns.forEach((f) => f(L));
  }
  // Sound: a browser lets a page play it only once a person has touched it, and Safari counts the end of a touch
  // (pointerup, touchend), a click or a key, not its start. Safari's sound for the web also follows the phone's silent
  // switch unless the page says it's playing (audioSession), which a game the person is playing is. The kit keeps
  // every sound context the page makes, the game's own too: one that hasn't played yet (fresh) is started at the
  // end of a touch, as are the kit's own and one the kit paused (muted, or the page hidden); a game's own pause is its own.
  const all = [], fresh = [], held = new Set(), AC = window.AudioContext || window.webkitAudioContext;
  const keep = (c) => {
    all.push(c); fresh.push(c);
    c.addEventListener("statechange", () => { if (c.state === "running") { const i = fresh.indexOf(c); if (i >= 0) fresh.splice(i, 1); held.delete(c); } });
  };
  if (AC) try {
    const Kept = class extends AC { constructor(...a) { super(...a); keep(this); } };
    window.AudioContext = Kept;
    if (window.webkitAudioContext) window.webkitAudioContext = Kept;
  } catch { /* left as it was */ }
  const startAll = () => {
    for (const c of new Set([...fresh, ...held, ...(ac ? [ac] : [])])) if (c.state !== "running" && c.state !== "closed") {
      c.resume().catch(() => {});
      try { const s = c.createBufferSource(); s.buffer = c.createBuffer(1, 1, 22050); s.connect(c.destination); s.start(0); } catch { /* Safari's unlock */ }
    }
  };
  const pauseAll = () => { for (const c of all) if (c.state === "running") { held.add(c); c.suspend().catch(() => {}); } };
  let ac = null, noise = null;
  function wake() {
    if (!ac) {
      try { ac = new (window.AudioContext || AC)(); } catch { return; }
      if (!all.includes(ac)) keep(ac);
      try { if (navigator.audioSession) navigator.audioSession.type = "playback"; } catch { /* not here */ }
      const b = ac.createBuffer(1, ac.sampleRate, ac.sampleRate), x = b.getChannelData(0);
      for (let i = 0; i < x.length; i++) x[i] = Math.random() * 2 - 1;
      noise = b;
    }
    if (!d.muted && !d.hidden) startAll();
  }
  function tone(f0, f1, len, wave, vol, at = 0) {
    const t = ac.currentTime + at, out = ac.createGain();
    out.gain.setValueAtTime(vol, t); out.gain.exponentialRampToValueAtTime(0.001, t + len); out.connect(ac.destination);
    let src;
    if (wave === "noise") {
      src = ac.createBufferSource(); src.buffer = noise;
      const f = ac.createBiquadFilter(); f.type = "bandpass"; f.Q.value = 1.2; f.frequency.setValueAtTime(f0, t); f.frequency.exponentialRampToValueAtTime(f1, t + len);
      src.connect(f); f.connect(out);
    } else {
      src = ac.createOscillator(); src.type = wave; src.frequency.setValueAtTime(f0, t); src.frequency.exponentialRampToValueAtTime(f1, t + len);
      src.connect(out);
    }
    src.start(t); src.stop(t + len + 0.02);
  }
  const SOUNDS = { // from Hz, to Hz, seconds, wave ("noise" is filtered noise), loudness; a list is notes in turn
    shot: [[900, 260, 0.08, "square", 0.07], [1800, 300, 0.06, "noise", 0.12]], hit: [[260, 120, 0.09, "triangle", 0.22]],
    boom: [[900, 60, 0.4, "noise", 0.35], [120, 40, 0.3, "sine", 0.3]], hurt: [[240, 80, 0.22, "sawtooth", 0.1]],
    pick: [[660, 990, 0.08, "triangle", 0.16], [990, 1480, 0.1, "triangle", 0.14, 0.07]], dash: [[400, 2400, 0.2, "noise", 0.16]],
    tap: [[600, 600, 0.04, "square", 0.05]], win: [523, 659, 784, 1047].map((f, i) => [f, f, 0.16, "triangle", 0.16, i * 0.11]),
    lose: [392, 330, 262, 196].map((f, i) => [f, f * 0.98, 0.2, "triangle", 0.15, i * 0.14]),
  };
  addEventListener("pointerdown", (e) => {
    wake();
    if (e.pointerType === "mouse") return;
    if (!d.touch) { d.touch = true; fit(); }
    const x = e.clientX, y = e.clientY, b = d.buttons.find((q) => q.at && Math.hypot(x - q.at.x, y - q.at.y) < 40), p = d.layout.pads.find((q) => inside(q, x, y));
    if (b) { d.held[b.id] = e.pointerId; d.hit[b.id] = true; }
    else if (inside(d.splitAt, x, y)) { d.split = !d.split; fit(); }
    else if (inside(d.soundAt, x, y)) d.mute(!d.muted);
    else if (p && d.uses.includes(p.side) && !d.sticks[p.side]) { d.sticks[p.side] = { id: e.pointerId, ox: x, oy: y, x, y }; d.used[p.side] = true; }
    else return;
    e.preventDefault();
  }, { passive: false });
  addEventListener("keydown", wake);
  for (const t of ["pointerup", "touchend", "click"]) addEventListener(t, wake, { capture: true, passive: true });
  addEventListener("pointermove", (e) => {
    for (const s of Object.values(d.sticks)) if (s && s.id === e.pointerId) {
      s.x = e.clientX; s.y = e.clientY;
      const dx = s.x - s.ox, dy = s.y - s.oy, l = Math.hypot(dx, dy);
      if (l > RAD) { s.ox += dx * (1 - RAD / l); s.oy += dy * (1 - RAD / l); } // the stick follows a thumb that goes further
    }
  });
  const up = (e) => { for (const k in d.sticks) if (d.sticks[k]?.id === e.pointerId) d.sticks[k] = null; for (const k in d.held) if (d.held[k] === e.pointerId) delete d.held[k]; };
  addEventListener("pointerup", up);
  addEventListener("pointercancel", up);
  addEventListener("resize", fit);
  window.visualViewport?.addEventListener("resize", fit);
  addEventListener("message", (e) => { // Chimera's frame: how far it reaches into the edges the phone keeps
    const m = e.data;
    if (e.source !== window.parent || !m || m.type !== "chimera-safe") return;
    d.given = { t: +m.t || 0, r: +m.r || 0, b: +m.b || 0, l: +m.l || 0 }; fit();
  });
  try { navigator.devicePosture.addEventListener("change", fit); } catch { /* no posture here */ }
  for (const q of ["horizontal", "vertical"]) matchMedia(`(${q}-viewport-segments: 2)`).addEventListener?.("change", fit);
  document.addEventListener("gesturestart", (e) => e.preventDefault()); // no pinch zoom in Safari
  document.addEventListener("visibilitychange", () => { d.hidden = document.hidden; d.sticks = {}; d.held = {}; if (d.hidden) pauseAll(); else if (!d.muted) startAll(); });
  const ring = (x, y, r, f, s) => { g.beginPath(); g.arc(x, y, r, 0, 7); if (f) { g.fillStyle = f; g.fill(); } if (s) { g.strokeStyle = s; g.lineWidth = 2; g.stroke(); } };
  Object.assign(d, {
    fit,
    on(f) { d.fns.push(f); f(d.layout); },
    stick(side) { // x and y from -1 to 1 (y down the screen) while a thumb holds it
      const s = d.sticks[side];
      if (!s) return { x: 0, y: 0, on: false, mag: 0 };
      const x = (s.x - s.ox) / RAD, y = (s.y - s.oy) / RAD;
      return { x, y, on: true, mag: Math.min(1, Math.hypot(x, y)) };
    },
    button(id, label) { d.buttons.push({ id, label }); fit(); },
    down: (id) => id in d.held,
    pressed(id) { const p = !!d.hit[id]; d.hit[id] = false; return p; },
    set(o) {
      for (const k in o) if (k === "touch" || k === "split" || k === "over") d[k] = o[k]; else if (k === "labels") d.labels = o[k] || {}; else if (o[k] == null) delete d.force[k]; else d.force[k] = o[k];
      fit(); return d.layout;
    },
    sound(name) { // shot, hit, boom, hurt, pick, dash, tap, win, lose
      if (!ac || d.muted || d.hidden || ac.state !== "running" || !SOUNDS[name]) return;
      try { for (const [f0, f1, len, wave, vol, at] of SOUNDS[name]) tone(f0, f1, len, wave, vol, at); } catch { /* fine without */ }
    },
    mute(on) { d.muted = !!on; if (on) pauseAll(); else startAll(); },
    draw() {
      g.clearRect(0, 0, innerWidth, innerHeight);
      if (!d.touch) return;
      const L = d.layout, a = (n) => `rgba(255,255,255,${n})`;
      g.font = "600 12px system-ui"; g.textAlign = "center"; g.textBaseline = "middle";
      for (const p of L.pads) {
        const s = d.sticks[p.side];
        if (!inside(L.game, p.x + p.w / 2, p.y + p.h / 2)) { g.fillStyle = a(0.035); g.fillRect(p.x, p.y, p.w, p.h); } // pads beside the game
        if (!d.uses.includes(p.side)) continue;
        const v = d.stick(p.side), o = s ? { x: s.ox, y: s.oy } : rest(p), quiet = L.mode === "cover" || inside(L.game, o.x, o.y);
        ring(o.x, o.y, RAD, a(s ? 0.06 : quiet ? 0.03 : 0.05), a(s ? 0.4 : quiet ? 0.13 : 0.16));
        ring(o.x + v.x * RAD, o.y + v.y * RAD, 24, a(s ? 0.55 : quiet ? 0.12 : 0.16));
        const t = d.labels[p.side];
        if (t && !d.used[p.side] && !s) { g.fillStyle = a(0.75); g.fillText(t, o.x, o.y + RAD + 16); }
      }
      for (const b of d.buttons) if (b.at) { ring(b.at.x, b.at.y, 30, a(b.id in d.held ? 0.42 : 0.14), a(0.35)); g.fillStyle = "#fff"; g.fillText(b.label, b.at.x, b.at.y); }
      const r = d.splitAt, across = innerWidth >= innerHeight;
      if (r) {
        g.strokeStyle = a(d.split ? 0.8 : 0.35); g.lineWidth = 2; g.strokeRect(r.x + 10, r.y + 10, 24, 24); g.beginPath();
        g.moveTo(r.x + (across ? 10 : 22), r.y + (across ? 22 : 10)); g.lineTo(r.x + (across ? 34 : 22), r.y + (across ? 22 : 34)); g.stroke();
      }
      const q = d.soundAt;
      if (q && ac) { // a speaker, crossed out while muted
        const x = q.x + 12, y = q.y + 22; g.fillStyle = a(0.5); g.strokeStyle = a(0.5); g.lineWidth = 2;
        g.beginPath(); g.moveTo(x, y - 4); g.lineTo(x + 5, y - 4); g.lineTo(x + 11, y - 10); g.lineTo(x + 11, y + 10); g.lineTo(x + 5, y + 4); g.lineTo(x, y + 4); g.closePath(); g.fill();
        g.beginPath(); if (d.muted) { g.moveTo(x + 15, y - 6); g.lineTo(x + 23, y + 6); g.moveTo(x + 23, y - 6); g.lineTo(x + 15, y + 6); } else g.arc(x + 12, y, 9, -0.8, 0.8); g.stroke();
      }
    },
  });
  fit();
  return d;
})();
