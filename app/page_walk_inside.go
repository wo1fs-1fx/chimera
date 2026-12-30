package main

// What the walk through a site's pages (page_walk.go) runs in each page, in the hidden Chrome. Each is one
// expression that gives back JSON. They only look, but for walkPressJS and walkFormJS, which use the page.

// walkKitJS goes first, once per page: how the others name an element, tell whether it shows, and hear that
// something changed.
const walkKitJS = `(() => {
  if (window.__chimeraWalk) return "{}";
  const tidy = (s) => String(s == null ? "" : s).replace(/\s+/g, " ").trim();
  const state = /^(is-|has-|js-|in$|on$|show|shown|visible|active|open|opened|reveal|revealed|current|loaded|ready)/;
  const K = { els: [], tidy, state, told: 0 };
  // What a press says through a socket goes nowhere, as whatever else it sends (pageRig.keep sees no sockets): "lamp off" would put it out.
  // One that isn't open yet throws, as it always does: that's the page's own mistake.
  if (window.WebSocket) { const send = WebSocket.prototype.send; WebSocket.prototype.send = function (...a) { if (this.readyState === 0) return send.apply(this, a); K.told++; }; }
  K.name = (el) => {
    let n = el.tagName.toLowerCase();
    if (el.id) return n + "#" + el.id;
    const c = [...el.classList].filter((x) => !state.test(x)).slice(0, 2);
    if (c.length) return n + "." + c.join(".");
    const p = el.parentElement;
    return p && p !== document.body && p !== document.documentElement && (p.id || p.classList.length) ? K.name(p) + " > " + n : n;
  };
  K.words = (el) => tidy(el.innerText || (/^(button|submit|reset)$/.test(el.type || "") ? el.value : "") || el.getAttribute("aria-label") || el.getAttribute("title")
    || el.getAttribute("placeholder") || el.getAttribute("alt") || "").slice(0, 60);
  K.called = (el) => { const w = K.words(el).slice(0, 40); return "\x60" + K.name(el) + "\x60" + (w ? " (“" + w + "”)" : ""); };
  K.shows = (el) => {
    const r = el.getBoundingClientRect();
    if (r.width < 1 || r.height < 1) return false;
    return el.checkVisibility ? el.checkVisibility({ checkVisibilityCSS: true, visibilityProperty: true }) : getComputedStyle(el).visibility !== "hidden";
  };
  K.opacity = (el) => { let o = 1; for (let e = el; e && e !== document.documentElement; e = e.parentElement) o *= +getComputedStyle(e).opacity; return o; };
  // Colours as numbers, whatever way they're written.
  const cv = document.createElement("canvas"); cv.width = cv.height = 1;
  const cx = cv.getContext("2d", { willReadFrequently: true }), known = {};
  const rgba = K.rgba = (c) => { if (known[c]) return known[c]; cx.clearRect(0, 0, 1, 1); cx.fillStyle = "#000"; cx.fillStyle = c; cx.fillRect(0, 0, 1, 1); const d = cx.getImageData(0, 0, 1, 1).data; return known[c] = [d[0], d[1], d[2], d[3] / 255]; };
  K.behind = (el) => { // the plain colour behind it; null when a picture, a see-through layer or something laid over may be there
    for (let e = el; e; e = e.parentElement) {
      const cs = getComputedStyle(e), c = rgba(cs.backgroundColor);
      if (cs.backgroundImage !== "none" || e !== el && drawn(e)) return null;
      if (c[3] > .98) return laid(e, el) ? null : c;
      if (c[3] > .02 || /absolute|fixed|sticky/.test(cs.position) || cs.mixBlendMode !== "normal") return null;
    }
    return laid(document.body, el) ? null : [255, 255, 255, 1];
  };
  // A picture or a gradient of e's that lies between its colour and el, or over both: a hero's picture is a layer of
  // its own as often as its background, beside the words in the page and not around them. layers: those e has.
  const drawn = (e) => ["::before", "::after"].some((p) => {
    const cs = getComputedStyle(e, p);
    return cs.content !== "none" && cs.backgroundImage !== "none" && /absolute|fixed/.test(cs.position) && +cs.opacity > .2 && parseFloat(cs.height) > 20 && parseFloat(cs.width) > 20;
  });
  K.layers = new Map();
  const laid = (e, el) => {
    let l = K.layers.get(e);
    if (!l) K.layers.set(e, l = [...e.querySelectorAll("*")].slice(0, 4000).filter((x) => (/^(IMG|VIDEO|CANVAS)$/.test(x.tagName) || getComputedStyle(x).backgroundImage !== "none") && K.shows(x) && K.opacity(x) > .2));
    if (!l.length) return false;
    const g = document.createRange(); g.selectNodeContents(el);
    const r = g.getBoundingClientRect();
    return l.some((x) => {
      if (x.contains(el) || el.contains(x)) return false;
      const b = x.getBoundingClientRect(), w = Math.min(r.right, b.right) - Math.max(r.left, b.left), h = Math.min(r.bottom, b.bottom) - Math.max(r.top, b.top);
      return w > 0 && h > 0 && w * h > .3 * r.width * r.height;
    });
  };
  K.textBox = (e) => { // where its words are: a box or a picture among them isn't one
    const g = document.createRange(), w = document.createTreeWalker(e, NodeFilter.SHOW_TEXT), l = [];
    for (let t = w.nextNode(); t && l.length < 400; t = w.nextNode()) if (t.data.trim() && K.shows(t.parentElement)) { g.selectNodeContents(t); l.push(...[...g.getClientRects()].filter((x) => x.width > 2 && x.height > 4)); }
    l.sort((x, y) => x.top - y.top); if (!l.length) return null; const end = l[0].top + l[0].height * .7; return { left: Math.min(...l.map((x) => x.left)), right: Math.max(...l.map((x) => x.right)), top: l[0].top, first: l.filter((x) => x.top < end).sort((x, y) => x.left - y.left)[0] };
  };
  K.wait = (ms) => new Promise((r) => setTimeout(r, ms));
  K.CAN = "a[href],button,summary,input:not([type=hidden]),select,textarea,[role=button],[role=tab],[role=switch],[onclick]";
  const s = K.stir = { n: 0 };
  new MutationObserver((l) => { s.n += l.length; }).observe(document, { subtree: true, childList: true, attributes: true, characterData: true });
  for (const t of ["input", "change", "toggle", "submit", "hashchange", "popstate", "play", "pause", "fullscreenchange", "pointerlockchange"]) addEventListener(t, () => { s.n++; }, true);
  // What a hidden Chrome doesn't show it did: printing, copying, sharing.
  window.print = () => { s.n++; };
  try { Clipboard.prototype.writeText = Clipboard.prototype.write = async () => { s.n++; }; Navigator.prototype.share = async () => { s.n++; }; } catch (e) {}
  K.free = (el, h) => !h || h === el || el.contains(h) || h.contains(el) || !!el.labels && [...el.labels].some((l) => l.contains(h)); // h, found at a point of el's, leaves it to be pressed
  K.over = (h) => { for (let e = h; e && e !== document.body && e !== document.documentElement; e = e.parentElement) if (/absolute|fixed|sticky/.test(getComputedStyle(e).position)) return e; return h; }; // the layer it belongs to
  K.kept = (el) => { // what the boxes around it leave of it: a menu closed to no height keeps its links' boxes
    let { left, top, right, bottom } = el.getBoundingClientRect();
    for (let e = el.parentElement; e && e !== document.body && e !== document.documentElement; e = e.parentElement) {
      const cs = getComputedStyle(e); if (cs.overflowX === "visible" && cs.overflowY === "visible" && cs.clipPath === "none") continue;
      const r = e.getBoundingClientRect(), m = /^inset\(([^)]*)\)/.exec(cs.clipPath), i = m ? m[1].split(" round ")[0].trim().split(/\s+/).map((v, k) => /%$/.test(v) ? parseFloat(v) / 100 * (k % 2 ? r.width : r.height) : parseFloat(v) || 0) : [0], [a, b = a, c = a, d = b] = i;
      left = Math.max(left, r.left + d); right = Math.min(right, r.right - b); top = Math.max(top, r.top + a); bottom = Math.min(bottom, r.bottom - c);
    }
    return right - left > 4 && bottom - top > 4;
  };
  K.cover = () => { // what lies over most of the window: a menu, a picture opened large
    for (const at of [[.5, .5], [.3, .7], [.7, .3]]) {
      let h = document.elementFromPoint(innerWidth * at[0], innerHeight * at[1]);
      for (; h && h !== document.body && h !== document.documentElement; h = h.parentElement) {
        const cs = getComputedStyle(h), r = h.getBoundingClientRect();
        if ((cs.position === "fixed" || h.tagName === "DIALOG") && r.width * r.height > innerWidth * innerHeight * .55 && cs.pointerEvents !== "none") return h;
      }
    }
    return null;
  };
  Object.defineProperty(window, "__chimeraWalk", { value: K });
  return "{}";
})()`

// walkScrollJS goes down the page a window at a time, as someone reading it would, so what appears on the
// way has appeared, and says what words never did.
const walkScrollJS = `(async () => {
  const K = window.__chimeraWalk, root = document.documentElement;
  const tall = () => Math.max(root.scrollHeight, document.body ? document.body.scrollHeight : 0);
  for (let y = 0, n = 0; y < tall() - innerHeight && n < 40; n++) { y += innerHeight * .7; scrollTo({ top: y, behavior: "instant" }); await K.wait(90); }
  await K.wait(700);
  const never = new Map();
  const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let t = walk.nextNode(); t; t = walk.nextNode()) {
    const words = K.tidy(t.data);
    if (words.length < 12) continue;
    const el = t.parentElement;
    if (!el || el.closest("script,style,template,noscript,textarea,select,[hidden],[aria-hidden=true],dialog:not([open]),details:not([open])")) continue;
    const r = el.getBoundingClientRect();
    if (r.width < 2 || r.height < 2) continue;
    let top = null, out = false;
    for (let e = el; e && e !== document.body; e = e.parentElement) {
      const cs = getComputedStyle(e);
      if (cs.position === "fixed" || cs.position === "absolute" || cs.display === "none") { out = true; break; }
      if (+cs.opacity < .1) top = e;
    }
    if (out || !top) continue;
    const had = never.get(top) || { chars: 0, words: words.slice(0, 50) };
    had.chars += words.length; never.set(top, had);
  }
  const list = [];
  for (const [el, v] of [...never].slice(0, 14)) { // each is given its own chance: in the middle of the window, for a second
    el.scrollIntoView({ block: "center", behavior: "instant" });
    for (let k = 0; k < 9 && +getComputedStyle(el).opacity < .1; k++) await K.wait(120);
    if (+getComputedStyle(el).opacity < .1) list.push({ at: K.called(el).slice(0, 90), chars: v.chars, words: v.words });
  }
  scrollTo({ top: 0, behavior: "instant" });
  return JSON.stringify({ never: list.slice(0, 6), count: list.length, tall: tall() });
})()`

// walkOverJS lists the words that lie over a picture, or anything else whose colour the style sheet doesn't say:
// where each line of them is on the page, how big and in what colour. What's behind them is then photographed
// with all words hidden (wordsOver, page_walk.go).
const walkOverJS = `(() => {
  const K = window.__chimeraWalk, out = [], had = {}, tidy = K.tidy;
  K.layers.clear(); // the window may have another size
  const walk = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  for (let t = walk.nextNode(); t && out.length < 48; t = walk.nextNode()) {
    const el = t.parentElement;
    if (tidy(t.data).length < 3 || !el || el.closest("svg,script,style,template,noscript,textarea,option,[aria-hidden=true],[disabled],[aria-disabled=true]") || !K.shows(el)) continue;
    const at = K.name(el), cs = getComputedStyle(el), c = K.rgba(cs.color), o = K.opacity(el) * c[3];
    if ((had[at] || 0) > 1 || o < .15 || K.rgba(cs.webkitTextFillColor)[3] < .1 || K.behind(el)) continue;
    let fixed = false; for (let e = el; e; e = e.parentElement) fixed = fixed || getComputedStyle(e).position === "fixed";
    const r = document.createRange(); r.selectNodeContents(t);
    const rects = [...r.getClientRects()].filter((b) => b.width > 6 && b.height > 5 && b.left >= 0 && b.right <= innerWidth + 1).slice(0, 8).map((b) => [b.left, b.top + (fixed ? 0 : scrollY), b.width, b.height]);
    if (!rects.length) continue;
    had[at] = (had[at] || 0) + 1;
    out.push({ at: K.called(el), key: at, c: c.slice(0, 3), o, px: parseFloat(cs.fontSize), bold: +cs.fontWeight >= 700, fixed, rects });
  }
  return JSON.stringify(out);
})()`

// walkLayoutJS measures the page at the window's width now: whether it's wider than the window and what makes it
// so, what the window's edge cuts off, and what can't be reached or lies over something else.
const walkLayoutJS = `(() => {
  const K = window.__chimeraWalk, W = innerWidth, root = document.documentElement, body = document.body;
  const out = { w: W, wide: 0, by: [], cut: [], off: [], over: [], small: [], hid: [], buried: [], narrow: [], lost: [], gone: [], both: [], crop: [], split: [] };
  scrollTo({ top: 0, behavior: "instant" });
  const clipped = (el) => { // an ancestor of its own keeps it inside the window: a carousel, a strip that scrolls
    for (let p = el.parentElement; p && p !== body && p !== root; p = p.parentElement) {
      const o = getComputedStyle(p).overflowX;
      if (o !== "visible" && p.getBoundingClientRect().right <= W + 2) return true;
    }
    return false;
  };
  const parked = (el) => { // a menu kept beside the window until it's opened
    for (let p = el; p && p !== body && p !== root; p = p.parentElement) {
      const pos = getComputedStyle(p).position, r = p.getBoundingClientRect();
      if ((pos === "fixed" || pos === "absolute") && (r.left >= W - 2 || r.right <= 2)) return true;
    }
    return false;
  };
  const why = (el) => {
    const cs = getComputedStyle(el), r = el.getBoundingClientRect(), mh = parseFloat(cs.minHeight), mw = parseFloat(cs.minWidth);
    if (cs.aspectRatio && cs.aspectRatio !== "auto" && mh > 0 && r.height <= mh + 1) return "its min-height (" + cs.minHeight + ") with its aspect-ratio (" + cs.aspectRatio + ") makes it that wide";
    if (mw > W - 40) return "its min-width is " + cs.minWidth;
    if (el.tagName === "IMG" && cs.maxWidth === "none") return "the picture has no max-width";
    if (/nowrap|pre$/.test(cs.whiteSpace) && K.words(el)) return "its words are kept on one line (white-space: " + cs.whiteSpace + ")";
    if (cs.display.includes("grid") && cs.gridTemplateColumns.split(" ").length > 1) return "its " + cs.gridTemplateColumns.split(" ").length + " columns don't fit";
    if (cs.display.includes("flex") && cs.flexWrap === "nowrap" && el.children.length > 1) return "its parts don't wrap (flex-wrap: nowrap)";
    return "";
  };
  out.wide = Math.max(0, Math.max(root.scrollWidth, getComputedStyle(root).overflowX === "visible" && body && getComputedStyle(body).overflowX === "visible" ? body.scrollWidth : 0) - W);
  const sticks = [];
  for (const el of body ? body.querySelectorAll("*") : []) {
    if (/^(SCRIPT|STYLE|TEMPLATE|BR|OPTION)$/.test(el.tagName) || el.closest("svg") && el.tagName.toLowerCase() !== "svg") continue;
    const r = el.getBoundingClientRect();
    if (r.width < 2 || r.height < 2 || r.right <= W + 2 && r.left >= -2) continue;
    if (!K.shows(el) || r.left >= W && !out.wide || r.right <= 0 || parked(el) || clipped(el)) continue;
    const p = el.parentElement, pr = p && p.getBoundingClientRect();
    if (p && p !== body && pr.right >= r.right - 1 && pr.left <= r.left + 1 && (pr.right > W + 2 || pr.left < -2)) continue; // its parent sticks out as far: that one is told
    sticks.push({ el, r });
  }
  const told = new Set();
  for (const { el, r } of sticks.sort((a, b) => b.r.right - a.r.right)) {
    const at = K.name(el);
    if (told.has(at) || told.size >= 4) continue;
    let fixed = false; // fixed to the window, it never makes the page wider
    for (let p = el; p && p !== body; p = p.parentElement) if (getComputedStyle(p).position === "fixed") { fixed = true; break; }
    if ((!out.wide || fixed) && K.words(el).length < 12 && !el.matches(K.CAN) && !el.querySelector(K.CAN)) continue; // a picture or a backdrop that runs off the edge is a look
    told.add(at);
    const x = { at: K.called(el), px: Math.round(r.width), past: Math.round(Math.max(r.right - W, -r.left)), why: why(el), left: r.left < -2 && r.right <= W + 2 };
    (out.wide && !fixed ? out.by : out.cut).push(x);
  }
  if (out.wide && !out.by.length) { // no box sticks out: a word too long for its own does
    let far = null;
    const walk = document.createTreeWalker(body, NodeFilter.SHOW_TEXT);
    for (let t = walk.nextNode(); t; t = walk.nextNode()) {
      const el = t.parentElement;
      if (!t.data.trim() || !el || /^(SCRIPT|STYLE|TEMPLATE)$/.test(el.tagName) || el.closest("svg")) continue;
      const r = document.createRange(); r.selectNodeContents(t);
      for (const b of r.getClientRects()) if (b.width > 2 && b.right > W + 1 && (!far || b.right > far.b.right) && K.shows(el) && !clipped(el)) far = { el, b };
    }
    if (far) {
      const long = K.tidy(far.el.textContent).split(" ").sort((a, b) => b.length - a.length)[0].slice(0, 30), size = parseFloat(getComputedStyle(far.el).fontSize);
      out.by.push({ at: K.called(far.el), px: Math.round(far.b.width), past: Math.round(far.b.right - W), why: "the word “" + long + "” is too long for it at " + Math.round(size) + " px (a smaller size in narrow windows, or clamp() with vw, makes it fit)" });
    }
  }
  // What's made to be pressed.
  const can = [...document.querySelectorAll(K.CAN)].filter((e) => K.shows(e) && K.opacity(e) > .05).slice(0, 220), boxes = [];
  for (const el of can) {
    const r = el.getBoundingClientRect();
    if (r.left >= W - 2 || r.right <= 2) { if (!parked(el) && !clipped(el) && out.off.length < 4) out.off.push({ at: K.called(el), x: Math.round(r.left) }); continue; }
    let fixed = false;
    for (let p = el; p && p !== body; p = p.parentElement) if (/fixed|sticky/.test(getComputedStyle(p).position)) { fixed = true; break; }
    if (!fixed && getComputedStyle(el).display !== "inline") boxes.push({ el, r });
    if (W <= 480 && el.matches("button,summary,[role=button],nav a,header a") && Math.min(r.width, r.height) < 20 && out.small.length < 5) out.small.push({ at: K.called(el), px: Math.round(r.width) + " × " + Math.round(r.height) });
  }
  for (let i = 0; i < boxes.length && out.over.length < 3; i++) for (let j = i + 1; j < boxes.length; j++) {
    const a = boxes[i], b = boxes[j];
    if (a.el.contains(b.el) || b.el.contains(a.el) || a.el.labels && [...a.el.labels].some((l) => l.contains(b.el)) || b.el.labels && [...b.el.labels].some((l) => l.contains(a.el))) continue;
    const w = Math.min(a.r.right, b.r.right) - Math.max(a.r.left, b.r.left), h = Math.min(a.r.bottom, b.r.bottom) - Math.max(a.r.top, b.r.top);
    if (w <= 4 || h <= 4 || w * h < .35 * Math.min(a.r.width * a.r.height, b.r.width * b.r.height)) continue;
    out.over.push({ at: K.called(a.el), on: K.called(b.el) }); break;
  }
  // What stands at the top of the page can't be scrolled clear of what lies over it: a "closed" menu that hangs
  // down over the name and the button that opens it.
  const lid = K.cover();
  for (const el of lid ? [] : can) {
    const box = el.getBoundingClientRect(), g = document.createRange(); g.selectNodeContents(el);
    if (box.top > 150 || box.bottom < 4 || out.hid.length >= 4 || !K.kept(el)) continue;
    let b = g.getBoundingClientRect(), n = 0, hit = 0, by = null;
    if (b.width < 6 || b.height < 6) b = box;
    for (const fx of [.15, .5, .85]) for (const fy of [.2, .5, .8]) {
      const x = b.left + b.width * fx, y = b.top + b.height * fy;
      if (x < 0 || y < 0 || x >= W || y >= innerHeight) continue;
      const h = document.elementFromPoint(x, y); n++;
      if (!K.free(el, h)) { hit++; by = h; }
    }
    if (hit >= 3 && hit / n >= .3) { const o = K.over(by); out.hid.push({ at: K.called(el), by: K.name(o), all: hit === n, menu: /nav|menu/i.test(K.name(o)) || o.querySelectorAll("a[href]").length > 1 }); }
  }
  // Pictures that the caption laid over them hides: how solid it is, tenth by tenth of its height.
  const solid = (x) => {
    const cs = getComputedStyle(x), c = K.rgba(cs.backgroundColor)[3], bg = cs.backgroundImage, ten = Array(10).fill(c), m = /^linear-gradient\((.*)\)$/.exec(bg);
    if (/url\(/.test(bg)) return ten.fill(1);
    if (!m || bg.split("gradient(").length > 2) return ten;
    const parts = m[1].split(/,(?![^(]*\))/).map((s) => s.trim()), d = /^(to |[-\d.]+(deg|turn|rad))/.test(parts[0]) ? parts.shift() : "to bottom";
    const stops = parts.map((p) => { const k = /^(.*?)(?:\s+([-\d.]+)%)?$/.exec(p); return { a: K.rgba(k[1])[3], at: k[2] === undefined ? null : +k[2] / 100 }; });
    if (stops.length < 2 || parts.some((p) => /[\d.](px|r?em|v[wh])\b/.test(p))) return ten;
    if (stops[0].at === null) stops[0].at = 0;
    if (stops[stops.length - 1].at === null) stops[stops.length - 1].at = 1;
    for (let i = 1; i < stops.length; i++) if (stops[i].at === null) { let j = i; while (stops[j].at === null) j++; stops[i].at = stops[i - 1].at + (stops[j].at - stops[i - 1].at) / (j - i + 1); }
    const at = (t) => { if (t <= stops[0].at) return stops[0].a; for (let i = 1; i < stops.length; i++) if (t <= stops[i].at) { const a = stops[i - 1], b = stops[i]; return b.at === a.at ? b.a : a.a + (b.a - a.a) * (t - a.at) / (b.at - a.at); } return stops[stops.length - 1].a; };
    const all = ten.map((_, i) => at((i + .5) / 10)), up = /^(to top|0deg)$/.test(d), down = /^(to bottom|180deg)$/.test(d), mean = all.reduce((a, b) => a + b, 0) / 10;
    return all.map((_, i) => { const a = down ? all[i] : up ? all[9 - i] : mean; return 1 - (1 - c) * (1 - a); });
  };
  for (const i of document.images) {
    const r = i.getBoundingClientRect(), area = r.width * r.height;
    if (r.width < 120 || r.height < 70 || area > .45 * W * innerHeight || !i.alt.trim() || i.closest("[aria-hidden=true]") || !K.shows(i) || K.opacity(i) < .5 || out.buried.length >= 3) continue; // one with no words of its own is a backdrop
    const home = i.closest("figure,li,article") || i.parentElement;
    for (const x of [...home.querySelectorAll("*")].slice(0, 80)) {
      if (x.contains(i) || !/absolute|relative|fixed|sticky/.test(getComputedStyle(x).position) || !(i.compareDocumentPosition(x) & 4) || K.words(x).length < 3 || K.opacity(x) < .6 || !K.shows(x)) continue;
      const b = x.getBoundingClientRect(), tenth = b.height / 10;
      let hidden = 0;
      solid(x).forEach((a, k) => { if (a >= .6) hidden += Math.max(0, Math.min(r.right, b.right) - Math.max(r.left, b.left)) * Math.max(0, Math.min(r.bottom, b.top + (k + 1) * tenth) - Math.max(r.top, b.top + k * tenth)); });
      if (hidden > .65 * area) { out.buried.push({ at: K.called(x), key: K.name(x), by: Math.round(hidden / area * 100) }); break; }
    }
  }
  // Words that run on past the edge of the window, or of a box that shows nothing beyond its own: the page isn't
  // wider for it, and the end of the title is gone.
  const lines = [];
  for (const el of body.querySelectorAll("*")) {
    if (lines.length > 1500 || ![...el.childNodes].some((n) => n.nodeType === 3 && n.data.trim().length > 1) || !K.shows(el) || el.closest("svg,[aria-hidden=true],pre,code,select,textarea,marquee") || K.opacity(el) < .35 || !K.kept(el)) continue;
    const cs = getComputedStyle(el), px = parseFloat(cs.fontSize), g = document.createRange();
    let right = W, left = 0, moves = false, stuck = false, by = null;
    for (let p = el; p && p !== root; p = p.parentElement) {
      const c = getComputedStyle(p), r = p.getBoundingClientRect();
      if (/auto|scroll/.test(c.overflowX) && p !== body || c.animationName !== "none") moves = true;
      if (/fixed|sticky/.test(c.position)) stuck = true;
      if (/hidden|clip/.test(c.overflowX) && p !== body && r.width > 20) { if (r.right < right) { right = r.right; by = p; } left = Math.max(left, r.left); }
    }
    if (cs.textOverflow === "ellipsis" || /^(absolute|fixed)$/.test(cs.position) && (el.getBoundingClientRect().right <= 2 || el.getBoundingClientRect().left >= W - 2)) moves = true;
    let past = 0;
    for (const n of el.childNodes) if (n.nodeType === 3 && n.data.trim()) { g.selectNodeContents(n); for (const r of g.getClientRects()) if (r.width > 3 && r.height > 4) {
      if (!moves && !out.wide && r.left < right && r.right > left) past = Math.max(past, r.right - (parseFloat(cs.letterSpacing) || 0) - right, left - r.left);
      if (!stuck) lines.push({ el, px, l: r.left, r: r.right, y: (r.top + r.bottom) / 2 }); // stuck to the window: elsewhere once it's scrolled
    } }
    if (past > Math.max(5, px * .25) && out.lost.length < 4 && !out.lost.some((x) => x.key === K.name(el))) out.lost.push({ at: K.called(el), key: K.name(el), by: Math.round(past) });
  }
  // A box that shows nothing beyond its own edge, and none of the words it holds is in it: a picture above them
  // takes all of it. Words that wait outside it to be moved in stand on their own (absolute), or are moved already.
  const shut = new Map();
  for (const el of body.querySelectorAll("*")) {
    if (shut.size > 200 || ![...el.childNodes].some((n) => n.nodeType === 3 && n.data.trim().length > 1) || el.closest("svg,[aria-hidden=true],pre,code,select,textarea,marquee,details") || !K.shows(el) || K.opacity(el) < .35) continue;
    let box = null, moved = false;
    for (let p = el; p && p !== body && !box; p = p.parentElement) {
      const c = getComputedStyle(p);
      if (/hidden|clip/.test(c.overflowY) && /hidden|clip/.test(c.overflowX)) box = p;
      if (/auto|scroll/.test(c.overflowX + c.overflowY) || c.transform !== "none" && p !== box || c.animationName !== "none" || /absolute|fixed/.test(c.position) && p !== box) moved = true;
    }
    if (!box || moved || parseFloat(getComputedStyle(el).textIndent) < -200) continue; // indented away: a logo's name, for those who can't see it
    const b = box.getBoundingClientRect(), v = shut.get(box) || { seen: false, say: "" };
    if (b.width < 80 || b.height < 60) continue;
    const g = document.createRange(); g.selectNodeContents(el);
    for (const r of g.getClientRects()) if (r.width > 3 && r.height > 4 && Math.min(r.right, b.right) - Math.max(r.left, b.left) > 3 && Math.min(r.bottom, b.bottom) - Math.max(r.top, b.top) > 3) v.seen = true;
    if (v.say.length < 40) v.say = (v.say + " " + K.words(el)).trim();
    shut.set(box, v);
  }
  for (const [box, v] of shut) if (!v.seen && v.say.length > 5 && out.gone.length < 4 && K.shows(box) && K.kept(box)) out.gone.push({ at: K.called(box) });
  // Two lines of different words written over each other, both to be seen.
  lines.sort((a, b) => a.y - b.y);
  const solidly = (e, to) => { for (; e && e !== to; e = e.parentElement) { const c = getComputedStyle(e); if (K.rgba(c.backgroundColor)[3] > .5 || c.backgroundImage !== "none") return true; } return false; };
  for (let i = 0; i < lines.length && out.both.length < 3; i++) for (let j = i + 1; j < lines.length; j++) {
    const a = lines[i], b = lines[j], near = .3 * (a.px + b.px) * .8;
    if (b.y - a.y > 60) break;
    if (a.el === b.el || b.y - a.y > near || a.el.contains(b.el) || b.el.contains(a.el) || Math.min(a.r, b.r) - Math.max(a.l, b.l) < Math.max(10, .25 * Math.min(a.r - a.l, b.r - b.l))) continue;
    let up = a.el.parentElement; while (!up.contains(b.el)) up = up.parentElement;
    if (solidly(a.el, up) || solidly(b.el, up)) continue; // one lies on the other, whole
    out.both.push({ at: K.called(a.el), on: K.called(b.el) }); break;
  }
  // Labels of the menu at the top that take two lines beside others: they no longer fit in its row.
  for (const el of document.querySelectorAll("header a,nav a,header button,nav button")) {
    const t = K.words(el), r = el.getBoundingClientRect();
    if (out.split.length >= 8 || t.length < 3 || t.length > 28 || r.top > 150 || r.width < 12 || !K.shows(el) || K.opacity(el) < .3 || el.querySelector("img,svg") || parked(el)) continue;
    const g = document.createRange(); g.selectNodeContents(el);
    const tops = [...g.getClientRects()].filter((b) => b.width > 2 && b.height > 4).map((b) => (b.top + b.bottom) / 2), px = parseFloat(getComputedStyle(el).fontSize);
    if (tops.length > 1 && Math.max(...tops) - Math.min(...tops) > .8 * px && [...el.children].every((k) => getComputedStyle(k).display === "inline")) out.split.push(t);
  }
  // An upright picture in a wide box shows its middle: whoever is in it has no head.
  for (const i of document.images) {
    const r = i.getBoundingClientRect(), cs = getComputedStyle(i), own = i.naturalWidth / i.naturalHeight, y = parseFloat(cs.objectPosition.split(" ")[1]);
    if (r.width < 110 || r.height < 60 || !(own < .9) || cs.objectFit !== "cover" || !i.alt.trim() || r.width * r.height > .6 * W * innerHeight || !K.shows(i) || i.closest("[aria-hidden=true]") || !(y > 30 && y < 70)) continue;
    const shown = own / (r.width / r.height);
    if (shown < .56 && out.crop.length < 3 && !out.crop.some((x) => x.key === K.name(i))) out.crop.push({ at: K.called(i), key: K.name(i), by: Math.round(shown * 100) });
  }
  // On a phone, words kept beside others in a column too narrow to read.
  if (W <= 480) for (const el of body.querySelectorAll("p,li,dd,blockquote")) {
    const r = el.getBoundingClientRect();
    if (r.width >= 150 || r.width < 20 || r.height < 130 || out.narrow.length >= 3 || !K.shows(el) || el.closest("table,nav,[aria-hidden=true]") || K.tidy(el.innerText).length < 80 || clipped(el)) continue;
    let e = el, row = null;
    for (; e && e !== body && !row; e = e.parentElement) { const q = e.getBoundingClientRect(); if ([...(e.parentElement ? e.parentElement.children : [])].some((s) => { const b = s.getBoundingClientRect(); return s !== e && b.width > 20 && b.height > 20 && K.shows(s) && (b.left >= q.right - 2 || b.right <= q.left + 2) && b.top < q.bottom && b.bottom > q.top; })) row = e.parentElement; }
    if (row && !out.narrow.some((x) => x.key === K.name(row))) out.narrow.push({ at: K.called(el), key: K.name(row), by: Math.round(r.width) });
  }
  return JSON.stringify(out);
})()`

// walkFactsJS is what the page holds, whatever its width: its links, ids, menu, classes and forms, and what
// reads or looks wrong on it.
const walkFactsJS = `(async () => {
  const K = window.__chimeraWalk, body = document.body, dark = { };
  const out = { title: K.tidy(document.title), viewport: false, links: [], ids: [], nav: [], classes: {}, forms: document.forms.length, torn: [], raw: [], stretched: [], faint: [], plain: [], blank: [], cutHeads: [], broken: [], dup: [], holes: [], margins: [], tight: [], close: [], ticks: [], apart: [], uneven: [], same: [], twice: [], pics: [], beside: [], cast: [], routes: [], open: [], middle: [], landing: {}, bar: 0, beneath: [], quote: [], edges: [], ghost: "" };
  // The page's words in the order they're read, a line for each block of them: what's folded away too, what its
  // pictures and boxes are labelled with, and the captions its scripts take from data- attributes.
  out.desc = K.tidy((document.querySelector('meta[name="description" i]') || {}).content); out.lines = [];
  let cur = "", chars = 0;
  const flush = () => { const t = K.tidy(cur); cur = ""; if (t && !/^#+$/.test(t) && chars < 60000) { out.lines.push(t); chars += t.length; } };
  const read = (n) => {
    if (n.nodeType === 3) { cur += n.data; return; }
    if (n.nodeType !== 1 || /^(script|style|svg|template|noscript|iframe|canvas|video|audio|link|meta)$/i.test(n.tagName)) return;
    const d = getComputedStyle(n).display, block = d === "none" ? !/^(a|b|i|em|strong|span|small|sup|sub|abbr|code|time|cite|q|mark|u|s)$/i.test(n.tagName) : !/^(inline|contents|ruby.*)$/.test(d) || n.tagName === "BR";
    if (block) flush(); else if (!/^(b|i|em|strong|sup|sub|abbr|mark|u|s|q)$/i.test(n.tagName)) cur += " ";
    const h = /^H([1-6])$/.exec(n.tagName); if (h) cur = "#".repeat(+h[1]) + " ";
    if (n.tagName === "IMG" && K.tidy(n.alt)) { const was = cur; flush(); cur = "[picture: " + n.alt + "]"; flush(); if (!block) cur = was ? " " : ""; return; }
    for (const a of n.attributes) if (a.name === "placeholder" || a.name.startsWith("data-") && /\S+\s+\S+\s+\S/.test(a.value) && !/^\s*[{\[]/.test(a.value)) { const keep = cur; cur = "[" + a.value + "]"; flush(); cur = keep; }
    for (const c of n.childNodes) read(c);
    if (block) flush(); else if (!/^(b|i|em|strong|sup|sub|abbr|mark|u|s|q)$/i.test(n.tagName)) cur += " ";
  };
  if (body) { read(body); flush(); }
  const vp = document.querySelector('meta[name="viewport" i]'); out.viewport = !!vp && /width\s*=\s*device-width/i.test(vp.content || "");
  const seen = new Set();
  for (const el of document.querySelectorAll("[id]")) { if (seen.has(el.id)) { if (out.dup.length < 6 && !el.closest("svg")) out.dup.push(el.id); } else { seen.add(el.id); out.ids.push(el.id); } }
  for (const el of document.querySelectorAll("a[name]")) out.ids.push(el.getAttribute("name"));
  out.parts = [...document.querySelectorAll("h2,h3")].filter((h) => K.shows(h)).slice(0, 80).map((h) => ({ t: K.words(h), y: Math.round(h.getBoundingClientRect().top + scrollY) }));
  out.place = {}; for (const el of [...document.querySelectorAll("[id]")].slice(0, 400)) if (!(el.id in out.place)) out.place[el.id] = Math.round(el.getBoundingClientRect().top + scrollY);
  for (const a of document.querySelectorAll("a")) out.links.push({ href: a.getAttribute("href"), t: K.words(a), at: K.called(a), abs: a.href || "", own: a.hasAttribute("onclick") || a.getAttribute("role") === "button" });
  const menu = document.querySelector("header nav") || document.querySelector("nav") || document.querySelector("header");
  if (menu) out.nav = [...menu.querySelectorAll("a[href]")].map((a) => [K.tidy(a.textContent).slice(0, 40), a.getAttribute("href")]);
  // Classes no style sheet has a rule for, where that leaves something undrawn: a link or a button, something
  // there's more of, a box that holds a row of alike ones. One that a rule for its tag or another class draws
  // is well, and so is a class that's a script's or only a name.
  try {
    const rules = [], into = (l) => { for (const r of l) { if (r.selectorText) rules.push(r.selectorText); if (r.cssRules && r.cssRules.length) into(r.cssRules); } };
    for (const sh of document.styleSheets) {
      let l; try { l = sh.cssRules; } catch (e) { // a preview may not read its own sheet's rules, but it may read the file
        const own = new CSSStyleSheet(); own.replaceSync(await (await fetch(sh.href)).text()); l = own.cssRules;
      }
      into(l);
    }
    const told = new Set(rules.join(" ").match(/\.[A-Za-z_][\w-]*/g) || []), own = rules.filter((r) => /[.#[]/.test(r)), drawn = (el, l) => l.some((r) => { try { return el.matches(r); } catch (e) { return false; } });
    for (const el of body.querySelectorAll("[class]")) {
      if (el.closest("svg") || !K.shows(el)) continue;
      const none = [...el.classList].filter((c) => !told.has("." + c));
      if (!none.length || el.style.length || drawn(el, own) || !/^(DIV|SPAN|A|BUTTON|I|B)$/.test(el.tagName) && drawn(el, rules.filter((r) => !/^\s*\*/.test(r)))) continue;
      const kids = {}; for (const k of el.children) kids[k.tagName + k.className] = (kids[k.tagName + k.className] || 0) + 1;
      const row = /^(A|BUTTON)$/.test(el.tagName) || Object.values(kids).some((n) => n >= 3);
      for (const c of none) { const h = out.classes[c] || (out.classes[c] = { n: 0, at: K.name(el), row: false }); h.n++; h.row = h.row || row; }
    }
  } catch (e) { out.classes = {}; } // a sheet from elsewhere, which can't be read
  for (const el of body.querySelectorAll("*")) { // a quote left out turns the words after it into attributes
    if (out.torn.length < 4 && el.getAttributeNames().some((n) => /["'<]/.test(n))) out.torn.push(K.called(el));
    for (const n of ["alt", "title", "aria-label", "placeholder"]) { const v = el.getAttribute(n), m = v && v.match(/<\/?[a-z][^>]*>/i); if (m && out.raw.length < 5) out.raw.push({ at: K.name(el) + "'s " + n, found: m[0].slice(0, 60), words: K.tidy(v).slice(0, 80) }); }
  }
  for (const i of document.images) {
    const src = i.getAttribute("src") || "";
    if (i.complete && !i.naturalWidth && src) { out.broken.push(src.slice(0, 120)); continue; }
    const r = i.getBoundingClientRect();
    if (r.width * r.height < 2500 || !i.naturalWidth || getComputedStyle(i).objectFit !== "fill") continue;
    const by = r.width / r.height / (i.naturalWidth / i.naturalHeight);
    if ((by > 1.12 || by < .89) && out.stretched.length < 4) out.stretched.push({ at: K.called(i), src: src.slice(-60), by: Math.round((by > 1 ? by : 1 / by) * 100 - 100), way: by > 1 ? "wider" : "taller" });
  }
  const rgba = K.rgba, behind = K.behind;
  K.layers.clear();
  const lum = (c) => { const f = (v) => { v /= 255; return v <= .03928 ? v / 12.92 : ((v + .055) / 1.055) ** 2.4; }; return .2126 * f(c[0]) + .7152 * f(c[1]) + .0722 * f(c[2]); };
  const faint = new Set(), raws = new Set();
  const tags = /<\/?(?:em|strong|b|i|u|br|span|a|p|div|small|sup|sub|h[1-6]|li|ul|img)(?:\s[^<>]*)?\/?>/i, left = /\$\{[^}]*\}|\{\{[^}]*\}\}|\[object Object\]|lorem ipsum|&(?:amp|nbsp|quot|lt|gt|mdash|ndash|rsquo|hellip|#\d+);/i;
  const walk = document.createTreeWalker(body, NodeFilter.SHOW_TEXT);
  for (let t = walk.nextNode(); t; t = walk.nextNode()) {
    const words = K.tidy(t.data), el = t.parentElement;
    if (!words || !el || el.closest("script,style,template,noscript,textarea,option")) continue;
    if (!el.closest("pre,code,kbd,samp")) {
      const m = words.match(tags) || words.match(left) || (words.length < 40 && words.match(/(?:^|[\s:>(])(undefined|NaN)(?=$|[\s,.;:%)<])/));
      if (m && raws.size < 5) { const at = K.name(el); if (!raws.has(at)) { raws.add(at); out.raw.push({ at, found: (m[1] || m[0]).slice(0, 60), words: words.slice(0, 80) }); } }
    }
    if (words.length < 3 || faint.size >= 4 || !K.shows(el) || el.closest("[aria-hidden=true],[disabled],[aria-disabled=true]")) continue;
    const at = K.name(el);
    if (faint.has(at)) continue;
    const cs = getComputedStyle(el), bg = behind(el), c = rgba(cs.color), o = K.opacity(el) * c[3];
    if (!bg || o < .15 || cs.webkitTextFillColor && rgba(cs.webkitTextFillColor)[3] < .1) continue;
    const fg = c.slice(0, 3).map((v, k) => v * o + bg[k] * (1 - o)), a = lum(fg) + .05, b = lum(bg) + .05, ratio = Math.max(a, b) / Math.min(a, b), px = parseFloat(cs.fontSize);
    if (ratio < (px >= 24 ? 1.9 : 2.8)) { faint.add(at); out.faint.push({ at: K.called(el), ratio: Math.round(ratio * 10) / 10, px: Math.round(px) }); }
  }
  for (const f of document.querySelectorAll("input,select,textarea,button")) {
    if (/^(hidden|checkbox|radio|range|color|file|image)$/.test(f.type) || !K.shows(f)) continue;
    const cs = getComputedStyle(f);
    if (cs.borderTopStyle === (f.tagName === "BUTTON" || /^(submit|button|reset)$/.test(f.type) ? "outset" : "inset") && out.plain.length < 4) out.plain.push(K.called(f));
  }
  for (const el of document.querySelectorAll("a[href],button,[role=button]")) if (out.blank.length < 4 && K.shows(el) && !K.words(el) && !el.querySelector("img[alt]:not([alt='']),svg title,[aria-label]") && !el.getAttribute("aria-labelledby")) out.blank.push("\x60" + K.name(el) + "\x60");
  for (const el of document.querySelectorAll("h1,h2,h3")) if (K.shows(el) && el.clientWidth > 8 && getComputedStyle(el).overflowX !== "visible" && el.scrollWidth > el.clientWidth + 3 && out.cutHeads.length < 3) out.cutHeads.push(K.called(el));
  // Grids that don't hold what they were laid out for: a first column nothing is ever in, with others that are
  // used (its parts landed elsewhere; an empty one further on may be room left on purpose), one thing left alone
  // in the last row under full ones, and a gallery whose wide and small pictures leave holes among them.
  for (const g of body.querySelectorAll("*")) {
    const cs = getComputedStyle(g);
    if (!/grid$/.test(cs.display) || cs.direction === "rtl" || !K.shows(g) || out.holes.length > 40) continue;
    const box = g.getBoundingClientRect(), n = (v) => parseFloat(v) || 0, tracks = cs.gridTemplateColumns.split(" ").map(parseFloat);
    if (box.width < 300 || tracks.length < 2 || tracks.some(isNaN)) continue;
    const kids = [...g.children].filter(K.shows).map((k) => k.getBoundingClientRect()).filter((r) => r.width > 1 && r.height > 1);
    if (!kids.length) continue;
    const gap = n(cs.columnGap), left = box.left + n(cs.borderLeftWidth) + n(cs.paddingLeft), wide = tracks.reduce((a, b) => a + b, 0) + gap * (tracks.length - 1);
    if (g.clientWidth - n(cs.paddingLeft) - n(cs.paddingRight) - wide > 4 && !/^(normal|start|stretch|left|flex-start)$/.test(cs.justifyContent)) continue;
    let x = left;
    const used = tracks.map((w) => { const a = x, b = x + w; x = b + gap; return kids.some((k) => Math.min(k.right, b) - Math.max(k.left, a) > Math.min(8, w / 2)); });
    if (!used[0] && tracks[0] >= 60 && used[used.length - 1]) { out.holes.push({ at: K.name(g), kind: "empty", px: Math.round(tracks[0]), n: 1, of: tracks.length }); continue; } // both sides empty: margins
    const rows = cs.gridTemplateRows.split(" ").map(parseFloat), gaps = [];
    if (kids.length >= 4 && !rows.some(isNaN) && [...g.children].filter((k) => K.shows(k) && (k.matches("img,picture") || k.querySelector("img"))).length >= .6 * kids.length) {
      const down = n(cs.rowGap), open = [];
      let y = box.top + n(cs.borderTopWidth) + n(cs.paddingTop);
      rows.forEach((h, j) => {
        let x = left, run = 0;
        const end = () => { if (run >= 140 && run >= .24 * wide && h >= 80) open.push({ j, x, w: run, h }); run = 0; };
        for (const w of tracks) {
          const a = x, b = x + w;
          if (kids.some((k) => Math.min(k.right, b) - Math.max(k.left, a) > w / 2 && Math.min(k.bottom, y + h) - Math.max(k.top, y) > Math.min(40, .3 * h))) end(); else run += w + (run ? gap : 0);
          x = b + gap;
        }
        end(); y += h + down;
      });
      const last = rows.length - 1;
      gaps.push(...open.filter((o) => o.j < last || kids.some((k) => k.bottom > y - down - 30 && k.left > o.x - gap - 4))); // room after the last one is no hole
    }
    if (gaps.length) { const most = gaps.sort((a, b) => b.w * b.h - a.w * a.h)[0]; out.holes.push({ at: K.name(g), kind: "gaps", px: Math.round(most.w), of: Math.round(most.h), n: gaps.length }); continue; }
    if (kids.length < 5) continue;
    const low = Math.max(...kids.map((k) => k.top)), end = kids.filter((k) => k.top > low - 8), over = Math.max(...kids.filter((k) => k.top <= low - 8).map((k) => k.top)), prev = kids.filter((k) => Math.abs(k.top - over) <= 8);
    const fills = (row) => (Math.max(...row.map((k) => k.right)) - left) / wide;
    if (end.length === 1 && prev.length >= 3 && fills(prev) > .9 && fills(end) < .45) out.holes.push({ at: K.name(g), kind: "alone", px: Math.round(wide * (1 - fills(end))), n: kids.length, of: prev.length });
  }
  for (const f of body.querySelectorAll("figure")) { const cs = getComputedStyle(f); if (K.shows(f) && cs.marginLeft === "40px" && cs.marginRight === "40px") out.margins.push(K.called(f)); }
  // Words stuck to the bottom edge of the button or the box above them.
  const edge = (e) => { // what's seen of its bottom edge: a colour of its own, a picture or a line
    const cs = getComputedStyle(e);
    if (cs.borderBottomStyle !== "none" && parseFloat(cs.borderBottomWidth) > 0 && rgba(cs.borderBottomColor)[3] > .15 || cs.backgroundImage !== "none") return true;
    const c = rgba(cs.backgroundColor), under = c[3] > .15 && e.parentElement && behind(e.parentElement);
    return c[3] > .15 && !(under && Math.abs(under[0] - c[0]) + Math.abs(under[1] - c[1]) + Math.abs(under[2] - c[2]) < 24);
  };
  const flows = (e) => !/absolute|fixed|sticky/.test(getComputedStyle(e).position);
  for (const b of body.querySelectorAll("button,a,blockquote,figure,pre,div,form,table,img,video")) {
    if (out.tight.length >= 4) break;
    const r = b.getBoundingClientRect();
    if (r.width < 80 || r.height < 28 || !K.shows(b) || getComputedStyle(b).display === "inline" && !/^(IMG|VIDEO)$/.test(b.tagName) || !flows(b) || b.closest("svg,nav,summary,[aria-hidden=true]") || !(/^(IMG|VIDEO)$/.test(b.tagName) || edge(b))) continue;
    let e = b, t = null;
    for (; e && e !== body; e = e.parentElement) { t = e.nextElementSibling; while (t && !K.shows(t)) t = t.nextElementSibling; if (t || e !== b && edge(e) || e.parentElement && parseFloat(getComputedStyle(e.parentElement).paddingBottom) > 2) break; }
    if (!t || !/^(P|H[1-6]|UL|OL|DL|SMALL)$/.test(t.tagName) || !flows(t) || K.tidy(t.innerText).length < 20) continue;
    const g = document.createRange(); g.selectNodeContents(t);
    const w = [...g.getClientRects()].filter((x) => x.width > 2 && x.height > 4).sort((x, y) => x.top - y.top)[0], cs = getComputedStyle(t);
    if (!w || w.right <= r.left || w.left >= r.right || cs.backgroundImage !== "none" || rgba(cs.backgroundColor)[3] > .15) continue;
    const gap = w.top - Math.max(0, ((parseFloat(cs.lineHeight) || 0) - w.height) / 2) - r.bottom, at = K.name(t) + K.name(b); // from the line they're on
    if (gap < -3 || gap > 3 || out.tight.some((x) => x.key === at)) continue;
    out.tight.push({ key: at, at: K.called(t), under: K.name(b), px: Math.max(0, Math.round(gap)) });
  }
  // A button whose words touch its sides.
  const textBox = K.textBox;
  for (const b of body.querySelectorAll("a,button,[role=button]")) {
    const cs = getComputedStyle(b), r = b.getBoundingClientRect();
    if (out.close.length >= 3 || r.width < 40 || r.height < 22 || !K.shows(b) || cs.display === "inline" || b.querySelector("img,svg,picture,video,div,p,h1,h2,h3,h4") || K.words(b).length < 3) continue;
    const line = (s) => cs["border" + s + "Style"] !== "none" && parseFloat(cs["border" + s + "Width"]) > 0 && rgba(cs["border" + s + "Color"])[3] > .15, c = rgba(cs.backgroundColor), under = b.parentElement && behind(b.parentElement);
    if (!(line("Left") && line("Right")) && cs.backgroundImage === "none" && !(c[3] > .3 && !(under && Math.abs(under[0] - c[0]) + Math.abs(under[1] - c[1]) + Math.abs(under[2] - c[2]) < 24))) continue;
    const t = textBox(b), l = t && t.left - r.left, q = t && r.right - t.right;
    if (t && Math.min(l, q) < 3 && l + q < 12 && !out.close.some((x) => x === K.called(b))) out.close.push(K.called(b));
  }
  // A tick that never shows: the box's own look is taken away, and nothing about it changes once it's ticked.
  const still = document.createElement("style"); still.textContent = "*,*::before,*::after{transition:none!important;animation:none!important}"; document.head.append(still);
  const LOOK = ["backgroundColor", "backgroundImage", "backgroundPosition", "backgroundSize", "borderTopColor", "borderTopWidth", "borderBottomWidth", "boxShadow", "color", "content", "opacity", "transform", "display", "visibility", "width", "height", "clipPath", "outlineColor", "outlineStyle", "fill", "stroke", "strokeDashoffset", "scale", "filter"];
  const look = (e) => [null, "::before", "::after"].map((p) => { const c = getComputedStyle(e, p); return LOOK.map((k) => c[k]).join("|"); }).join("/");
  for (const f of [...document.querySelectorAll("input[type=checkbox],input[type=radio]")].filter((f) => !f.disabled).slice(0, 16)) {
    const l = f.labels && [...f.labels].find(K.shows), r = f.getBoundingClientRect(), own = K.shows(f) && K.opacity(f) > .1 && r.width > 5 && r.right > 0;
    if (out.ticks.length >= 2 || own && getComputedStyle(f).appearance !== "none" || !own && !l || f.closest("[aria-hidden=true]")) continue; // the browser draws its tick, or nobody sees it
    const about = [f, ...(l ? [l, ...l.querySelectorAll("*")] : []), ...(f.nextElementSibling ? [f.nextElementSibling, ...f.nextElementSibling.querySelectorAll("*")] : []), f.parentElement, f.parentElement.parentElement].filter(Boolean).slice(-60), now = () => about.map(look).join("\n");
    const was = f.checked, mate = f.type === "radio" && f.name ? [...document.getElementsByName(f.name)].find((x) => x.checked) : null;
    f.checked = false; const a = now(); f.checked = true; let b = now(); f.checked = false;
    if (a === b) { f.click(); b = now(); } // a script may draw it
    f.checked = was; if (mate) mate.checked = true;
    if (a === b) out.ticks.push(K.called(l || f));
  }
  still.remove();
  // A box to tick alone on a line, its words under it.
  for (const f of document.querySelectorAll("input[type=checkbox],input[type=radio]")) {
    const l = f.labels && [...f.labels].find(K.shows), r = f.getBoundingClientRect(), t = l && textBox(l);
    if (t && out.apart.length < 2 && K.shows(f) && K.opacity(f) > .1 && r.width > 8 && r.right > 0 && t.first.top >= r.bottom - 4 && t.first.top < r.bottom + 60 && getComputedStyle(l).textAlign !== "center") out.apart.push(K.called(l));
  }
  // A shade meant to lie over a picture that lies under it: a ::before comes ahead of the picture, which, placed too,
  // is painted after it.
  const over = (c) => { const z = parseInt(c.zIndex); return isNaN(z) ? 0 : z; };
  for (const i of document.querySelectorAll("img,video")) {
    const r = i.getBoundingClientRect(); if (r.width < 200 || r.height < 100 || !K.shows(i) || K.opacity(i) < .5 || out.beneath.length >= 2) continue;
    let top = null; // what's painted as one with the picture: it, or a placed box around it
    for (let e = i; e.parentElement && e !== body; e = e.parentElement) {
      if (getComputedStyle(e).position !== "static") top = e;
      const p = e.parentElement, b = getComputedStyle(p, "::before"), c = rgba(b.backgroundColor)[3], w = p.getBoundingClientRect();
      if (top && b.content !== "none" && /absolute|fixed/.test(b.position) && (/gradient/.test(b.backgroundImage) && !/url\(/.test(b.backgroundImage) || c > .15) && over(getComputedStyle(top)) >= over(b) && parseFloat(b.width) * parseFloat(b.height) > .6 * r.width * r.height && r.width * r.height > .6 * w.width * w.height) { out.beneath.push({ at: K.name(p), on: K.name(i) }); break; }
      if (/^(SECTION|MAIN)$/.test(p.tagName) || top && getComputedStyle(p).position !== "static" && over(getComputedStyle(p))) break;
    }
  }
  // A closing quotation mark drawn after a block: alone on a line of its own, under whoever said it.
  for (const q of body.querySelectorAll("blockquote,q,p,div,figure,li")) {
    const c = getComputedStyle(q, "::after"), l = q.lastElementChild;
    if (out.quote.length >= 2 || !l || !/^"[”"»’]"$|^close-quote$/.test(c.content) || c.position !== "static" || !/^inline/.test(c.display) || c.float !== "none" || !K.shows(q) || /flex|grid/.test(getComputedStyle(q).display)) continue;
    let n = q.lastChild; while (n && n.nodeType === 3 && !n.data.trim()) n = n.previousSibling;
    if (n === l && /^(block|flex|grid|table|list-item)$/.test(getComputedStyle(l).display)) out.quote.push({ at: K.name(q), on: K.name(l) });
  }
  // A shade behind words that starts or ends across the picture it lies on: a dark box with a hard edge.
  for (const e of body.querySelectorAll("*")) for (const p of [null, "::before", "::after"]) {
    const c = getComputedStyle(e, p); if (!/^linear-gradient\(/.test(c.backgroundImage) || p && c.content === "none" || out.edges.length >= 2 || !K.shows(e)) continue;
    const cols = (c.backgroundImage.match(/rgba?\([^)]*\)|color\([^)]*\)/g) || []).map((x) => rgba(x)[3]);
    if (c.backgroundImage.split("gradient(").length > 2 || cols.length < 2 || Math.min(cols[0], cols[cols.length - 1]) > .1 || Math.max(cols[0], cols[cols.length - 1]) < .4 || parseFloat(c.borderTopWidth) > 0 || parseFloat(c.borderRadius) > 6 || c.boxShadow !== "none" || c.maskImage && c.maskImage !== "none") continue;
    let r = e.getBoundingClientRect(); // a pseudo-element's own place isn't told: worked out from where it's put
    if (p) { if (c.position !== "absolute" || getComputedStyle(e).position === "static") continue; const w = parseFloat(c.width), h = parseFloat(c.height), x = r.left + parseFloat(c.left), y = r.top + parseFloat(c.top); if ([w, h, x, y].some(isNaN)) continue; r = { left: x, top: y, right: x + w, bottom: y + h, width: w, height: h }; }
    if (r.width < 160 || r.height < 120) continue;
    const pic = [...document.images].find((i) => { const b = i.getBoundingClientRect(); return b.width * b.height > .2 * innerWidth * innerHeight && b.width > .8 * r.width && b.top < r.bottom - 60 && b.bottom > r.top + 60 && b.left < r.right - 60 && b.right > r.left + 60 && K.shows(i) && K.opacity(i) > .3; }); if (!pic) continue;
    const b = pic.getBoundingClientRect(), d = /^linear-gradient\((to [a-z ]+|[-\d.]+deg)/.exec(c.backgroundImage), way = d ? d[1] : "180deg", dark = cols[0] > cols[cols.length - 1];
    const side = /^(to right|90deg)$/.test(way) ? (dark ? "left" : "right") : /^(to left|270deg)$/.test(way) ? (dark ? "right" : "left") : /^(to bottom|180deg)$/.test(way) ? (dark ? "top" : "bottom") : /^(to top|0deg)$/.test(way) ? (dark ? "bottom" : "top") : "";
    if (!side) continue;
    const ends = { left: r.left - Math.max(b.left, 0), right: Math.min(b.right, innerWidth) - r.right, top: r.top - b.top, bottom: b.bottom - r.bottom }, hard = Object.keys(ends).filter((k) => ends[k] > 14 && (k === side || (/left|right/.test(side) ? /top|bottom/ : /left|right/).test(k)));
    if (hard.length) out.edges.push({ at: K.name(e) + (p || ""), key: K.name(e), sides: hard });
  }
  // A heading whose end tag is missing or another's: what follows is set as part of it.
  for (const h of body.querySelectorAll("h1,h2,h3,h4,h5,h6")) if (out.open.length < 3 && K.shows(h) && h.querySelector("p,ul,ol,h1,h2,h3,h4,h5,h6,section,article,table,form")) out.open.push(h.tagName.toLowerCase() + " “" + K.words(h).slice(0, 40) + "”");
  // Words set in the middle whose block isn't: a width of its own, and no margin at its sides.
  for (const h of body.querySelectorAll("h1,h2,h3")) {
    const s = h.nextElementSibling;
    if (out.middle.length >= 2 || !s || s.tagName !== "P" || !K.shows(h) || !K.shows(s) || !flows(h) || !flows(s) || getComputedStyle(h).textAlign !== "center" || getComputedStyle(s).textAlign !== "center") continue;
    const a = textBox(h), b = textBox(s), d = a && b ? (a.left + a.right - b.left - b.right) / 2 : 0;
    if (Math.abs(d) > 24) out.middle.push({ at: K.name(s), on: K.name(h), px: Math.round(d) });
  }
  // Lines that should share a left edge and don't: a title and what's right above or under it.
  const bare = (e) => /^(none|normal)$/.test(getComputedStyle(e, "::before").content); // with no mark drawn before its words
  for (const h of body.querySelectorAll("h1,h2")) {
    if (out.uneven.length >= 2 || !K.shows(h) || !bare(h) || !/^(start|left|-webkit-auto)$/.test(getComputedStyle(h).textAlign) || !flows(h)) continue;
    const t = textBox(h);
    for (const s of [h.nextElementSibling, h.previousElementSibling]) {
      const cs = s && getComputedStyle(s);
      if (!s || !/^(P|H[1-6])$/.test(s.tagName) || !K.shows(s) || !flows(s) || !/^(start|left|-webkit-auto)$/.test(cs.textAlign) || parseFloat(cs.borderLeftWidth) > 0 || cs.backgroundImage !== "none" || rgba(cs.backgroundColor)[3] > .1 || /inline|flex|grid/.test(cs.display) || !bare(s)) continue;
      const o = textBox(s), d = t && o ? t.first.left - o.first.left : 0;
      if (Math.abs(d) >= 8 && Math.abs(d) <= 60) { out.uneven.push({ at: K.name(h), on: K.name(s), px: Math.round(d) }); break; }
    }
  }
  // Cards that name different places and all go to the same one.
  const goTo = {};
  for (const a of body.querySelectorAll("a[href]")) {
    const href = a.getAttribute("href"), w = K.words(a);
    if (/#|^(https?:|mailto:|tel:|javascript:)/.test(href) || !/\.html?(\?|$)/.test(href) || a.closest("nav,header,footer") || !K.shows(a) || w.length < 3) continue;
    const card = a.closest("li,article") || a, row = card.parentElement, key = K.name(row || body) + " " + [...a.classList].join(".") + " " + href;
    (goTo[key] = goTo[key] || { href, words: new Set() }).words.add(w);
  }
  for (const g of Object.values(goTo)) if (g.words.size >= 3 && out.same.length < 2) out.same.push({ href: g.href, n: g.words.size, words: [...g.words].slice(0, 3).map((w) => w.slice(0, 34)) });
  // One picture shown twice, cut the same way.
  const shown = [];
  for (const i of document.images) {
    const r = i.getBoundingClientRect(), cs = getComputedStyle(i), src = (i.currentSrc || i.src).split(/[?#]/)[0]; // whole: two folders may each have a poster.webp
    if (r.width < 160 || r.height < 90 || !i.alt.trim() || !/\.(jpe?g|png|webp|gif|avif)$/i.test(src) || i.closest("header,footer,nav,[aria-hidden=true]") || !K.shows(i) || K.opacity(i) < .2) continue;
    const of = /cover|none/.test(cs.objectFit), part = { shape: of ? r.width / r.height : i.naturalWidth / i.naturalHeight, at: of ? cs.objectPosition.split(" ").map(parseFloat) : [50, 50], zoom: cs.transform === "none" && cs.scale === "none" ? "" : cs.transform + cs.scale };
    const w = shown.find((o) => o.src === src && Math.abs(Math.log(o.part.shape / part.shape)) < .16 && Math.abs(o.part.at[0] - part.at[0]) < 12 && Math.abs(o.part.at[1] - part.at[1]) < 12 && o.part.zoom === part.zoom);
    if (w) { w.n++; w.on = w.on || K.name(i); } else shown.push({ src, part, n: 1, at: K.name(i) });
  }
  out.twice = shown.filter((w) => w.n > 1).slice(0, 4).map((w) => ({ src: decodeURIComponent(w.src.split("/").pop()), n: w.n, at: w.at, on: w.on }));
  // Which pictures the page shows, however they're cut, and in how many places: by their paths in the site.
  const files = {}; for (const w of shown) files[w.src] = (files[w.src] || 0) + w.n;
  out.pics = Object.entries(files).map(([src, n]) => ({ src: src.replace(/^https?:\/\/127\.0\.0\.1:\d+\/preview\/[^/]+\//, ""), n }));
  // A picture beside words that run on far below it.
  for (const g of body.querySelectorAll("*")) {
    if (out.beside.length >= 2 || !/grid$|flex$/.test(getComputedStyle(g).display) || g.closest("header,footer,nav")) continue;
    const kids = [...g.children].filter((k) => K.shows(k) && flows(k)); if (kids.length !== 2) continue;
    const pic = kids.find((k) => (k.matches("img,picture") || k.querySelector("img")) && K.tidy(k.innerText).length < 140), txt = kids.find((k) => k !== pic); if (!pic || txt.querySelector("img")) continue;
    const i = pic.matches("img") ? pic : pic.querySelector("img"), p = i.getBoundingClientRect(), q = textBox(txt), z = pic.getBoundingClientRect(), y = txt.getBoundingClientRect();
    if (!q || p.width < 200 || Math.min(z.right, y.right) - Math.max(z.left, y.left) > 10 || [...pic.querySelectorAll("*"), pic].some((e) => getComputedStyle(e).position === "sticky")) continue;
    const ground = rgba(getComputedStyle(pic).backgroundColor)[3];
    if (y.height > 2.2 * Math.max(p.height, 1) && y.height - p.height > 320 && ground < .95) out.beside.push({ at: K.called(i), key: K.name(g), px: Math.round(p.height), by: Math.round(y.height) });
  }
  // People, places or creatures told of in cards of words alone: no fault, but each could have a picture.
  const seenIn = (e) => [...e.querySelectorAll("img,video,canvas,picture")].some((x) => x.getBoundingClientRect().width > 60) || [e, ...e.querySelectorAll("*")].some((x) => /url\(/.test(getComputedStyle(x).backgroundImage) && x.getBoundingClientRect().width > 60);
  const ofWhom = /\b(characters?|cast|people|persons|heroes|heroines|crew|faces|figures|voices|bestiary|creatures?|beasts?|monsters?|enemies|gods|places?|regions?|locations?|lands?|realms?|gazetteer|atlas)\b/i;
  for (const row of body.querySelectorAll("*")) {
    if (out.cast.length >= 2 || row.children.length < 3 || row.closest("header,footer,nav,form")) continue;
    const kinds = {}; for (const k of row.children) if (K.shows(k)) (kinds[k.tagName + "." + (k.classList[0] || "")] = kinds[k.tagName + "." + (k.classList[0] || "")] || []).push(k);
    const cards = (Object.values(kinds).sort((a, b) => b.length - a.length)[0] || []).filter((k) => k.tagName !== "SECTION").map((k) => ({ k, h: k.querySelector("h2,h3,h4,h5"), n: K.tidy(k.innerText).split(" ").length })).filter((c) => c.h && c.k.querySelectorAll("h2,h3").length < 2 && K.tidy(c.h.innerText).split(" ").length <= 7 && c.n >= 25 && c.n < 260);
    if (cards.length < 3 || cards.some((c) => seenIn(c.k))) continue;
    let h = null; for (const x of body.querySelectorAll("h1,h2")) if (!row.contains(x) && x.compareDocumentPosition(row) & 4) h = x; // the heading over it
    const file = location.pathname.split("/").pop(), of = [h ? h.innerText : "", [row, ...cards.map((c) => c.k)].map((e) => e.className + " " + e.id).join(" "), file].join(" ").replace(/[-_.]+/g, " ");
    if (ofWhom.test(of)) out.cast.push({ n: cards.length, names: cards.slice(0, 3).map((c) => K.tidy(c.h.innerText).slice(0, 40)) });
  }
  const g = K.cover(); if (g && K.opacity(g) < .05) out.ghost = K.name(g); // unseen, and over everything
  // Places a link can go to that land under the bar kept at the top of the window, their first line hidden.
  if (document.documentElement.scrollHeight > innerHeight * 1.6) {
    scrollTo({ top: innerHeight * .7, behavior: "instant" }); await K.wait(90);
    const e = document.elementFromPoint(innerWidth / 2, 6), o = e && K.over(e), r = o && o.getBoundingClientRect();
    if (o && /fixed|sticky/.test(getComputedStyle(o).position) && r.top < 3 && r.width > .6 * innerWidth && r.height > 24 && r.height < 220 && (K.rgba(getComputedStyle(o).backgroundColor)[3] > .4 || getComputedStyle(o).backgroundImage !== "none" || getComputedStyle(o).backdropFilter !== "none")) out.bar = Math.round(r.bottom);
    if (out.bar) for (const p of [...body.querySelectorAll("[id]")].slice(0, 400)) {
      if (p.closest("header,nav,form,svg,[aria-hidden=true],dialog") || o.contains(p) || !K.shows(p) || !flows(p) || p.contains(o)) continue;
      const t = textBox(p), top = p.getBoundingClientRect().top, room = (parseFloat(getComputedStyle(p).scrollMarginTop) || 0) + (parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 0);
      if (t && room + t.top - top < out.bar - 8) out.landing[p.id] = Math.round(out.bar - room - t.top + top);
    }
    scrollTo({ top: 0, behavior: "instant" }); await K.wait(60);
  }
  // A link to a place no element has the id of may be the script's to follow, on a page of several views: tried last.
  const name = (h) => { try { return decodeURIComponent(h.slice(1)); } catch (e) { return h.slice(1); } };
  const lost = [...new Set([...document.querySelectorAll('a[href^="#"]')].map((a) => a.getAttribute("href").trim()))].filter((h) => /^#[^\/!]/.test(h) && h !== "#top" && !document.getElementById(name(h)) && !document.getElementsByName(name(h)).length).slice(0, 8);
  if (lost.length) {
    const was = location.hash;
    await K.wait(60); let n = K.stir.n; await K.wait(160); const noise = K.stir.n - n;
    const goes = async (h) => { n = K.stir.n; const y = scrollY; location.hash = h; await K.wait(160); return K.stir.n - n > 2 + noise * 2 || Math.abs(scrollY - y) > 40; }; // the change of address itself is two
    const none = [];
    for (const h of lost) if (await goes(h)) out.routes.push(h.slice(1)); else none.push(h);
    if (out.routes.length) for (const h of none) { await goes("#" + out.routes[0]); if (await goes(h)) out.routes.push(h.slice(1)); } // the view that was on already
    location.hash = was; await K.wait(200);
  }
  return JSON.stringify(out);
})()`

// walkListJS lists what can be pressed now, a few of each kind: alike ones (a gallery's tiles) are alike.
// only: just the ones that show at this width and didn't at the wide one (their names in not).
const walkListJS = `((a) => {
  const K = window.__chimeraWalk, had = {}, not = new Set(a.not || []);
  const inForm = (el) => el.form && (el.type === "submit" || el.type === "image" || el.tagName === "BUTTON" && !el.getAttribute("type")) || el.type === "reset";
  const offered = (el) => { // not one of a box laid over the page that's unseen until something opens it; one that appears once it's scrolled to is
    if (getComputedStyle(el).pointerEvents === "none") return false;
    if (K.opacity(el) > .1) return true;
    for (let e = el; e && e !== document.body; e = e.parentElement) if (/fixed|absolute/.test(getComputedStyle(e).position)) return false;
    return true;
  };
  const goes = (el) => el.tagName === "A" && /^(?!#|javascript:)[^#]/.test(el.getAttribute("href") || "") && !/\.(jpe?g|png|webp|gif|avif)([?#].*)?$/i.test(el.getAttribute("href")); // a link to a picture opens it large, mostly by a script
  const pick = [...document.querySelectorAll("button,summary,[role=button],[role=tab],[role=switch],input[type=button],[onclick],a")].filter((el) => K.shows(el) && offered(el) && !el.disabled && !inForm(el) && !goes(el) && !(el.tagName === "A" && /^#./.test(el.getAttribute("href") || "")));
  const made = new Set(pick);
  for (const el of document.querySelectorAll("figure,li,article,div,img,span,picture")) { // whatever says it can be clicked by its pointer
    if (pick.length > 400 || getComputedStyle(el).cursor !== "pointer" || !K.shows(el) || !offered(el) || el.closest("a,button,summary,label,[role=button],[role=tab],[onclick]")) continue;
    if (el.parentElement && getComputedStyle(el.parentElement).cursor === "pointer") continue;
    pick.push(el);
  }
  K.els = [];
  const list = [];
  for (const el of pick) {
    const kind = (e) => e.tagName + "." + [...e.classList].filter((c) => !K.state.test(c)).sort().join("."), sig = kind(el) + "<" + (el.parentElement ? kind(el.parentElement) : ""); // the one chosen already is of its kind, and pressing it does nothing
    if ((had[sig] = (had[sig] || 0) + 1) > (made.has(el) ? 3 : 2) || a.only && not.has(K.name(el) + K.words(el))) continue;
    K.els.push(el);
    const box = el.parentElement && el.parentElement.querySelector("input:not([type=checkbox]):not([type=radio]):not([type=hidden]),textarea"); // one beside an empty field waits for words
    list.push({ at: K.called(el), key: K.name(el) + K.words(el), sig, made: made.has(el) && !(box && !box.value) });
  }
  return JSON.stringify(list.slice(0, a.most));
})`

// walkPressJS presses one of walkListJS's and says what came of it: whether anything changed, what lay over it,
// and, when something opened over the page, how it could be closed again.
const walkPressJS = `(async (a) => {
  const K = window.__chimeraWalk, el = K.els[a.i], out = {};
  if (!el || !el.isConnected || !K.shows(el)) return JSON.stringify({ gone: true });
  el.scrollIntoView({ block: "center", inline: "nearest", behavior: "instant" });
  await K.wait(50);
  const r = el.getBoundingClientRect(), x = r.left + r.width / 2, y = r.top + r.height / 2, was = K.cover();
  if (x > 0 && y > 0 && x < innerWidth && y < innerHeight && !was) {
    const h = document.elementFromPoint(x, y);
    if (h && h !== el && !el.contains(h) && !h.contains(el) && !(el.labels && [...el.labels].some((l) => l.contains(h)))) out.under = K.name(h);
  }
  const links = () => [...document.querySelectorAll("a[href]")].filter((l) => { const b = l.getBoundingClientRect(); return K.shows(l) && K.opacity(l) > .3 && b.right > 2 && b.left < innerWidth - 2 && b.top < innerHeight && b.bottom > 0; }).length;
  let n = K.stir.n; await K.wait(130); const noise = K.stir.n - n, seen = links(), y0 = scrollY, h0 = location.hash;
  const dialogs = new Set(document.querySelectorAll("dialog[open]")), focus = document.activeElement;
  n = K.stir.n; K.told = 0;
  el.click();
  await K.wait(300);
  out.noise = noise; out.more = links() - seen;
  out.changed = K.stir.n - n > noise * 3 + (noise ? 2 : 0) || K.told > 0 || Math.abs(scrollY - y0) > 2 || location.hash !== h0 || document.activeElement !== focus && document.activeElement !== el && document.activeElement !== document.body;
  const drawn = document.querySelector("canvas,video,iframe"); out.drawn = !!drawn;
  // One that says it opens something, and goes on saying so once it has: nothing tells how to close it.
  const says = K.words(el);
  if (out.changed && el.isConnected && el.getAttribute("aria-expanded") === "true" && /^\W*(open|show|read|expand|unfold|view|see)\b/i.test(says) && !/\b(close|hide|less|fold|collapse)\b/i.test(says + " " + (el.getAttribute("aria-label") || ""))) out.still = says.slice(0, 60);
  // A menu that opens over its own button, with no other to close it: at most the page dimmed beside it, to tap.
  if (out.changed && !was && el.isConnected && innerWidth <= 480 && (el.hasAttribute("aria-expanded") || /menu|nav|burger|toggle/i.test(K.name(el) + " " + (el.getAttribute("aria-label") || "")))) {
    await K.wait(300);
    const hit = (e) => { const b = e.getBoundingClientRect(), x = b.left + b.width / 2, y = b.top + b.height / 2; return x > 0 && y > 0 && x < innerWidth && y < innerHeight && { h: document.elementFromPoint(x, y) }; }, on = hit(el);
    const menu = on && on.h && K.over(on.h), dimmed = () => [.05, .5, .95].some((fx) => [.2, .6, .95].some((fy) => {
      const h = document.elementFromPoint(innerWidth * fx, innerHeight * fy), o = h && K.over(h), b = o && o.getBoundingClientRect();
      return o && o !== menu && !menu.contains(o) && b.width > .9 * innerWidth && b.height > .8 * innerHeight && K.rgba(getComputedStyle(o).backgroundColor)[3] > .2;
    }));
    if (on && !K.free(el, on.h) && ![...document.querySelectorAll("button,a,[role=button]")].some((e) => { const p = e !== el && K.shows(e) && hit(e); return p && K.free(e, p.h) && (/close|dismiss/i.test((e.getAttribute("aria-label") || "") + " " + (typeof e.className === "string" ? e.className : "") + " " + e.id) || /^(×|✕|✖|✗|x$|close\b)/i.test(K.words(e))); })) { out.lost = K.name(menu); out.dimmed = dimmed(); }
  }
  const c = K.cover();
  if (c && c !== was) {
    out.opened = K.name(c);
    // Closed is out of the way. One that fades and stays where it was, unseen, takes every click after it.
    const gone = async () => {
      for (const ms of [260, 170, 170]) { await K.wait(ms); if (K.cover() !== c) return true; }
      if (K.opacity(c) > .05) return false;
      await K.wait(350);
      if (K.cover() === c) out.ghost = true;
      return true;
    };
    const esc = () => { for (const t of ["keydown", "keyup"]) (document.activeElement || document.body).dispatchEvent(new KeyboardEvent(t, { key: "Escape", code: "Escape", keyCode: 27, bubbles: true, cancelable: true })); };
    const d = c.closest("dialog"); if (d && d.open) { out.closes = "Escape"; d.close(); await K.wait(100); }
    else {
      esc(); if (await gone()) out.closes = "Escape";
      if (!out.closes) {
        const b = [...document.querySelectorAll("button,a,[role=button],[class*=close i]")].find((e) => K.shows(e) && (/close|dismiss/i.test((e.getAttribute("aria-label") || "") + " " + (typeof e.className === "string" ? e.className : "") + " " + e.id) || /^(×|✕|✖|✗|x|close)$/i.test(K.words(e))));
        if (b) { b.click(); if (await gone()) out.closes = "its button"; }
      }
      if (!out.closes && el.isConnected && K.shows(el)) { el.click(); if (await gone()) out.closes = "the same button"; }
      if (!out.closes) { c.click(); if (await gone()) out.closes = "a click on it"; }
    }
  }
  for (const d of document.querySelectorAll("dialog[open]")) if (!dialogs.has(d)) d.close(); // a smaller one: Escape closes it, as every dialog
  return JSON.stringify(out);
})`

// walkFormJS sends one form, empty or filled in as an ordinary person would, and says what came of it.
const walkFormJS = `(async (a) => {
  const K = window.__chimeraWalk, form = document.forms[a.i], out = { fields: 0 };
  if (!form) return JSON.stringify({ gone: true });
  const lab = (f) => f.labels && [...f.labels].find(K.shows);
  const fields = [...form.elements].filter((f) => /^(INPUT|SELECT|TEXTAREA)$/.test(f.tagName) && !/^(hidden|submit|button|reset|image|file)$/.test(f.type) && !f.disabled && (K.shows(f) || lab(f)));
  out.fields = fields.length; out.at = "\x60" + K.name(form) + "\x60"; out.first = fields[0] ? K.called(fields[0]) : "";
  const sends = form.querySelector("button:not([type=button]):not([type=reset]),input[type=submit],input[type=image]");
  if (!fields.length || !sends && fields.filter((f) => f.tagName === "INPUT" && !/^(checkbox|radio|range|color)$/.test(f.type)).length !== 1) return JSON.stringify({ gone: true });
  form.scrollIntoView({ block: "center", behavior: "instant" });
  form.reset();
  const label = (f) => K.tidy([(lab(f) || {}).innerText, f.name, f.id, f.placeholder, f.autocomplete].join(" ")).toLowerCase();
  const trap = (f) => { // by its label, not its placeholder ("ten characters, or leave it blank"), or by its name
    const l = K.tidy([(lab(f) || {}).innerText, f.getAttribute("aria-label")].join(" ")).toLowerCase();
    return /(^|[^a-z])(leave (this |it )?(field |box )?(empty|blank)|do(n['’]t| not) fill)/.test(l) && !/(^|[^a-z])(or|to|can|may|could) leave /.test(l) || /honey|(^|[^a-z])(trap|hp)([^a-z]|$)/.test((f.name + " " + f.id).toLowerCase());
  };
  const inSight = (f) => { // not parked off the page, shrunk to nothing or cut away, as a trap should be
    const r = f.getBoundingClientRect();
    if (r.width < 4 || r.height < 4 || r.right + scrollX < 4 || r.bottom + scrollY < 4 || r.left > innerWidth || K.opacity(f) < .1) return false;
    for (let e = f; e && e !== document.body; e = e.parentElement) { const cs = getComputedStyle(e), b = e.getBoundingClientRect(); if (/inset\((50|100)%|circle\(0/.test(cs.clipPath) || cs.overflow !== "visible" && (b.width < 4 || b.height < 4)) return false; }
    return true;
  };
  const said = (f) => { for (const e of ["input", "change", "blur"]) f.dispatchEvent(new Event(e, { bubbles: true })); };
  if (a.fill) {
    for (let k = 0; k < 9 && K.opacity(form) < .1; k++) await K.wait(120); // it appears as it's scrolled to
    const groups = new Set();
    for (const f of fields) {
      const w = label(f), set = (v) => { Object.getOwnPropertyDescriptor(Object.getPrototypeOf(f), "value").set.call(f, v); said(f); };
      if (trap(f)) { if (inSight(f)) out.trap = K.called(f); continue; }
      if (f.type === "radio") { if (!groups.has(f.name)) { groups.add(f.name); f.click(); } continue; }
      if (f.type === "checkbox") { out.ticks = (out.ticks || 0) + 1; if (f.checked === !!a.untick) f.click(); continue; }
      if (f.tagName === "SELECT") { const o = [...f.options].find((o) => o.value && !o.disabled && o.index) || f.options[0]; if (o) { f.value = o.value; said(f); } continue; }
      const day = new Date(Date.now() + 864e5 * 30).toISOString();
      const v = { email: "sam.rivers@example.com", tel: "402-555-0142", url: "https://example.com", number: f.min || "2", range: f.value, date: day.slice(0, 10), month: day.slice(0, 7), time: "10:30", "datetime-local": day.slice(0, 16), color: "#8899aa", password: "Quiet-Harbour-42" }[f.type];
      set(v !== undefined ? v : f.tagName === "TEXTAREA" ? "I've waited years for something like this. Thank you for making it, and good luck with the rest." : /e-?mail/.test(w) ? "sam.rivers@example.com" : /phone|tel\b/.test(w) ? "402-555-0142" : /zip|post(al)? ?code/.test(w) ? "68102" : /card/.test(w) ? "4242 4242 4242 4242" : /\byear\b/.test(w) ? "1998" : /\bage\b/.test(w) ? "27" : /last|sur/.test(w) ? "Rivers" : /first|given/.test(w) ? "Sam" : /city|town/.test(w) ? "Omaha" : /name/.test(w) ? "Sam Rivers" : "Sam Rivers");
    }
    await K.wait(120);
  }
  const area = form.closest("section,main,article,dialog") || form.parentElement || form, lines = () => (area.isConnected ? area.innerText : document.body.innerText).split("\n").map(K.tidy).filter(Boolean);
  const rows = fields.filter((f) => f.type === "checkbox").flatMap((f) => [f, ...(f.labels || []), f.parentElement, f.parentElement.parentElement].filter((e) => e && e !== form)), looks = () => rows.map((e) => { const c = getComputedStyle(e); return [c.borderTopColor, c.outlineColor, c.outlineStyle, c.color, c.boxShadow, c.backgroundColor].join("|"); }).join("/");
  // The fields it can't do without that are empty, and how each looks with what's beside it alone: whether they're
  // shown to be the ones, once it's sent. A choice of several counts once.
  const need = a.fill ? [] : fields.filter((f, k) => (f.required || f.getAttribute("aria-required") === "true") && !trap(f) && (f.type === "checkbox" ? !f.checked :
    f.type === "radio" ? fields.findIndex((x) => x.name === f.name) === k && !fields.some((x) => x.name === f.name && x.checked) : !f.value.trim()));
  const own = (f) => { let e = f; while (e.parentElement && e.parentElement !== form && ![...e.parentElement.querySelectorAll("input,select,textarea")].some((x) => x !== f && !(f.type === "radio" && x.name === f.name))) e = e.parentElement; return e; };
  const how = (f) => { const box = own(f); return [f, ...(f.labels || []), box, ...box.querySelectorAll("*")].slice(0, 30).map((e) => { const c = getComputedStyle(e); return [c.borderTopColor, c.borderTopWidth, c.borderBottomColor, c.borderLeftColor, c.outlineColor, c.outlineStyle, c.color, c.boxShadow, c.backgroundColor].join("|"); }).join("/") + (box.innerText || ""); };
  const plain = need.map(how);
  const before = new Set(lines()), n = K.stir.n, look = looks();
  let refused = 0, sent = 0, kept = null; K.told = 0;
  form.addEventListener("invalid", () => { refused++; }, true);
  addEventListener("submit", (e) => { sent++; setTimeout(() => { kept = e.defaultPrevented; }, 0); }, true);
  const b = sends;
  if (b) { out.button = K.called(b); if (b.disabled) out.off = true; else b.click(); } else if (form.requestSubmit) form.requestSubmit();
  await K.wait(700);
  out.refused = refused; out.sent = sent; out.kept = kept !== false; out.changed = K.stir.n - n > 1 || K.told > 0;
  out.said = [...new Set(lines())].filter((l) => !before.has(l)).join(" / ").slice(0, 220);
  const bad = form.isConnected ? [...form.elements].filter((f) => f.getAttribute("aria-invalid") === "true" || refused && f.willValidate && !f.validity.valid) : [];
  const typed = fields.filter((f) => /^(INPUT|TEXTAREA)$/.test(f.tagName) && !/^(checkbox|radio|range|color)$/.test(f.type) && !trap(f)); // it took them: they're gone or empty, or there's nothing left to send with
  if (fields.includes(document.activeElement)) { document.activeElement.blur(); await K.wait(60); } // the browser's ring round it says nothing
  out.gaps = need.length; out.shown = need.filter((f, k) => how(f) !== plain[k]).length;
  out.marked = looks() !== look; // a row to tick stands out now
  out.taken = !form.isConnected || !K.shows(form) || !!b && (!b.isConnected || !K.shows(b)) || typed.length > 0 && typed.every((f) => !f.isConnected || !K.shows(f) || !f.value);
  out.bad = bad.slice(0, 4).map((f) => K.called(f) + (f.validationMessage ? ": " + f.validationMessage : ""));
  if (a.untick && !out.taken && form.isConnected) { // all of it filled in but its boxes to tick
    const since = [...new Set(lines())].filter((l) => !before.has(l)), ticks = fields.filter((f) => f.type === "checkbox"), asks = (f) => K.tidy((lab(f) || {}).innerText);
    const read = document.createTreeWalker(form, NodeFilter.SHOW_TEXT);
    for (let t = read.nextNode(); t && !out.wrong; t = read.nextNode()) {
      const w = K.tidy(t.data), el = t.parentElement; if (w.length < 6 || !since.some((l) => l.includes(w)) || !K.shows(el)) continue;
      const f = fields.find((x) => own(x).contains(el)); if (f && !/^(checkbox|radio)$/.test(f.type)) out.wrong = { at: w.slice(0, 80), on: K.called(f) };
    }
    const letters = /\b(newsletter|e-?mail me|send me|mailing list|letters?|dispatch(es)?|updates?|remind(ers?)?|notify|tell me|keep me)\b/i, terms = /\b(agree|accept|terms|consent|understand|confirm|rules|policy|privacy|charged|years? old|aged?|adult|1[3-8])\b/i;
    const f = ticks.find((x) => letters.test(asks(x)) && !terms.test(asks(x)) && (ticks.length === 1 || x.required || x.getAttribute("aria-required") === "true"));
    if (f && typed.length > 1 && (refused || since.length || out.marked)) out.forced = asks(f).replace(/[\s*]+$/, "").slice(0, 80); // one that only asks for an address is the letter's own
  }
  return JSON.stringify(out);
})`

// walkPicksJS presses the buttons of cards that each name something the page's form lets one choose (the editions of
// a game, the rooms of a house), and says when none of them chooses it.
const walkPicksJS = `(async () => {
  const K = window.__chimeraWalk, plain = (s) => K.tidy(s).toLowerCase().replace(/[^a-z0-9 ]+/g, " ").replace(/\b(the|an?|edition|editions|package|plan|tier|option)\b/g, " ").replace(/\s+/g, " ").trim();
  const of = []; // what can be chosen, and whether it is
  for (const s of document.querySelectorAll("form select")) for (const o of s.options) if (o.value && !o.disabled && plain(o.text)) of.push({ w: plain(o.text), form: s.form, on: () => s.value === o.value, off: () => { s.selectedIndex = 0; } });
  for (const r of document.querySelectorAll("form input[type=radio]")) { const l = r.labels && r.labels[0]; if (l && plain(l.innerText)) of.push({ w: plain(l.innerText), form: r.form, on: () => r.checked, off: () => { r.checked = false; } }); }
  const picks = [], had = new Set();
  for (const b of document.querySelectorAll('a[href^="#"],button,[role=button]')) {
    if (b.closest("form,nav,header,footer") || !K.shows(b) || picks.length >= 8) continue;
    let card = b.parentElement, h = null;
    for (; card && card !== document.body && !h; card = card.parentElement) { const l = [...card.querySelectorAll("h2,h3,h4")]; if (l.length > 1) break; h = l[0]; }
    const n = h && plain(h.innerText), o = n && n.length > 2 && of.find((x) => (" " + x.w + " ").includes(" " + n + " "));
    if (!o || had.has(o) || !b.matches("a") && !/\b(order|reserve|choose|select|pick|book|buy|get|take)\b/i.test(K.words(b))) continue;
    if (b.matches("a")) { const t = document.getElementById(b.getAttribute("href").slice(1)); if (!t || !(t.contains(o.form) || o.form.contains(t) || t.nextElementSibling && t.nextElementSibling.contains(o.form))) continue; } // it leads to the form
    had.add(o); picks.push({ b, o, name: K.tidy(h.innerText).slice(0, 40) });
  }
  if (picks.length < 2) return "{}";
  let chosen = 0;
  for (const p of picks) { p.o.off(); p.b.click(); await K.wait(180); if (p.o.on()) chosen++; }
  return JSON.stringify(chosen ? {} : { at: K.called(picks[0].b), names: picks.map((p) => p.name).slice(0, 3), n: picks.length });
})()`
