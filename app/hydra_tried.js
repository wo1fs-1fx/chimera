// What a page that's being tried out has on it to use, what it shows, and what it holds, so that a change that took something
// away can be told (hydra_tried_round.go). It runs before the page's own scripts, in the hidden browser alone: nobody gets a
// page with it. Port of eyes.js from the night to Dec 29 2026.
(() => {
  if (window.__tried) return;
  const T = {}; Object.defineProperty(window, "__tried", { value: T });
  const tidy = (t) => String(t ?? "").replace(/\s+/g, " ").trim(), cut = (t, n) => (t.length > n ? t.slice(0, n - 1) + "…" : t), box = (e) => e.getBoundingClientRect(), now = () => performance.now();
  const later = window.setTimeout.bind(window), frame = window.requestAnimationFrame.bind(window), every = window.setInterval;
  const rest = (ms) => new Promise((r) => later(r, ms)), drawnAgain = () => new Promise((r) => { frame(r); later(r, 150); }); // a tab that isn't drawn has no frames

  // ---------- what a page does that nobody can see on it
  const hears = new WeakSet(); // what waits for a click
  let keys = false, ticks = false, stirs = 0, stirred = now(), restless = false, lacks = false, sends = false, pressed = null, clicked = null;
  let acts = 0; const act = () => { acts++; }; // it does something that doesn't show on it: a sound, a copy, a question
  const tells = (o, ...names) => { for (const k of names) if (o && typeof o[k] === "function") { const was = o[k]; o[k] = function (...a) { act(); return was.apply(this, a); }; } };
  tells(HTMLMediaElement.prototype, "play"); for (const k of ["AudioScheduledSourceNode", "AudioBufferSourceNode"]) tells(window[k] && window[k].prototype, "start");
  tells(window.Clipboard && Clipboard.prototype, "writeText", "write"); tells(Document.prototype, "execCommand"); tells(Storage.prototype, "setItem", "removeItem", "clear"); tells(History.prototype, "pushState", "replaceState"); tells(Element.prototype, "animate", "requestFullscreen"); tells(HTMLElement.prototype, "click");
  const listen = EventTarget.prototype.addEventListener;
  EventTarget.prototype.addEventListener = function (type, ...more) {
    if (/^(click|dblclick|mousedown|mouseup|pointerdown|pointerup|touchstart|touchend)$/.test(type) && this instanceof Element) hears.add(this);
    if (/^key(down|up|press)$/.test(type)) keys = true;
    return listen.call(this, type, ...more);
  };
  const stir = (l) => { if (l.length) { stirs += l.length; stirred = now(); } }, watch = new MutationObserver(stir);
  watch.observe(document, { subtree: true, childList: true, characterData: true, attributes: true });
  window.setInterval = function (f, ms, ...more) { // what a clock of the page's changes is no answer to anything
    if (typeof f !== "function") { ticks = true; return every.call(window, f, ms, ...more); }
    return every.call(window, (...a) => { stir(watch.takeRecords()); try { return f.apply(window, a); } finally { watch.takeRecords(); } }, ms, ...more);
  };
  listen.call(window, "mousedown", (ev) => { pressed = ev.target; }, true); listen.call(window, "click", (ev) => { if (ev.isTrusted) clicked = ev.target; }, true); // (and not a script's own click, on a field for files, say)
  let awake = false; listen.call(window, "mousemove", () => { awake = true; }, true); // until it's drawn for the first time, a page feels no mouse
  T.awake = () => String(awake);
  // The same chance each time, so that what broke once can be brought about again.
  let dice = 20261229;
  Math.random = function random() {
    dice = (dice + 0x6d2b79f5) | 0; let t = Math.imul(dice ^ (dice >>> 15), 1 | dice);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t; return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
  // A window it opens, to print a receipt, say, takes whatever is done to it.
  const nowhere = new Proxy(function () {}, { get: (_, k) => (k === Symbol.toPrimitive ? () => "" : k === "closed" ? false : k === "then" ? undefined : nowhere), apply: () => nowhere, construct: () => nowhere, set: () => true });
  window.open = () => { act(); return nowhere; }; window.print = act;
  listen.call(window, "beforeunload", (ev) => ev.stopImmediatePropagation(), true); // the next page is opened in its place: it isn't asked whether it may be left
  // Its questions are answered here, and at once: OK, and a number when one is asked for, each time the next. One that's asked
  // until the answer is right would be asked for ever. After many in a row that's ended, and isn't its fault (AbortError).
  let asked = 0; const answer = (v) => { act(); if (++asked > 40) throw new DOMException("asked again and again", "AbortError"); return v; };
  window.alert = act; window.confirm = () => answer(asked < 4);
  window.prompt = (what, had) => answer(had != null ? String(had) : /\d|\bnumber\b|\bhow (many|much|old)\b/i.test(String(what)) ? String(asked + 1) : "");
  // The voice that reads aloud is the computer's own, which --mute-audio leaves alone. Here it has come to its end in a moment.
  if (window.SpeechSynthesis) { const say = SpeechSynthesis.prototype.speak; SpeechSynthesis.prototype.speak = function (u) { act(); if (!(u instanceof SpeechSynthesisUtterance)) return say.call(this, u); for (const [k, ms] of [["start", 30], ["end", 300]]) later(() => u.dispatchEvent(new SpeechSynthesisEvent(k, { utterance: u })), ms); }; }
  listen.call(window, "click", (ev) => { // a link out of the page, or to a file to keep, leads nowhere here
    const a = ev.target instanceof Element && ev.target.closest("a[href]"); if (!a || a.protocol === "javascript:") return;
    if (a.hasAttribute("download") || !/^https?:$/.test(a.protocol) || a.host !== location.host) { act(); ev.preventDefault(); } else if (a.target) a.target = "_self";
  }, true);
  // And a form goes where the page itself would, not into a new tab or a frame on it: then it's called off like any other (pageLog.leaving).
  const stay = (f, by) => { stir(watch.takeRecords()); f.setAttribute("target", "_self"); if (by) by.removeAttribute("formtarget"); watch.takeRecords(); };
  listen.call(window, "submit", (ev) => { stay(ev.target, ev.submitter); later(() => { if (!ev.defaultPrevented) act(); }, 0); }, true);
  const goes = HTMLFormElement.prototype.submit; HTMLFormElement.prototype.submit = function () { act(); stay(this); return goes.call(this); };
  // Something it needs from the internet didn't come: what goes wrong then isn't its doing.
  const far = (u) => { try { const x = new URL(u, location.href); return /^(https?|wss?):$/.test(x.protocol) && x.host !== location.host; } catch { return false; } };
  // Nor does what only a program has that serves the page where it belongs (/api/orders, send.php, /static/app.js): here it's a page of a folder.
  const reads = (how) => /^(get|head)$/i.test(how || "get"), mine = location.pathname.split("/").slice(0, 3).join("/") + "/";
  const served = (u, how) => { try { const x = new URL(u, location.href), p = x.pathname; return x.host === location.host && /^https?:$/.test(x.protocol) && !(reads(how) && (p === mine || p.startsWith(mine) && /\.(?!(php\d?|py|cgi|pl|aspx?|jsp)$)\w+$/i.test(p))); } catch { return false; } };
  listen.call(window, "error", (ev) => { const e = ev.target; if (e instanceof Element && e.tagName === "SCRIPT" && (e.type === "module" && !e.src || far(e.src) || e.src && served(e.src))) lacks = true; }, true);
  // What it would send to somebody stays here, and so does all it asks of another computer at home or of a program on this one
  // (a lamp, a door, a server being built): "Turn it off", pressed to see whether it breaks, would really do that.
  const home = (u) => { try { const x = new URL(u, location.href), h = x.hostname; return far(u) && (!h.includes(".") || /^(127|10|192\.168|169\.254|172\.(1[6-9]|2\d|3[01])|100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7]))\.|\.(local|localhost|lan|home|internal|ts\.net)$/.test(h)); } catch { return false; } };
  const stays = (u, how) => { act(); const s = home(u) || served(u, how) || (far(u) && !reads(how)); if (s) sends = true; return s; }, NOWHERE = "://127.0.0.1:9/"; // no browser goes to that port
  if (window.fetch) { const get = window.fetch; window.fetch = function (what, ...more) { const u = (what && what.url) || what; if (stays(u, (more[0] && more[0].method) || (what && what.method))) return Promise.reject(new TypeError("Failed to fetch")); const p = get.call(window, what, ...more); if (far(u)) p.then((r) => { if (!r.ok) lacks = true; }, () => { lacks = true; }); return p; }; }
  if (navigator.sendBeacon) { const send = navigator.sendBeacon.bind(navigator); Navigator.prototype.sendBeacon = (u, d) => stays(u, "post") || send(u, d); }
  if (window.WebSocket) WebSocket.prototype.send = () => { act(); sends = true; }; // it may listen, and says nothing
  for (const k of ["WebSocket", "EventSource"]) if (window[k]) window[k] = new Proxy(window[k], { construct: (t, [u, ...more], n) => Reflect.construct(t, [home(u) && stays(u) ? (k === "WebSocket" ? "ws" : "http") + NOWHERE : u, ...more], n) });
  const open = XMLHttpRequest.prototype.open;
  XMLHttpRequest.prototype.open = function (how, u, ...more) { if (stays(u, how)) u = "http" + NOWHERE; else if (far(u)) listen.call(this, "loadend", () => { if (!(this.status >= 200 && this.status < 400)) lacks = true; }); return open.call(this, how, u, ...more); };

  // ---------- words that are drawn on a canvas
  const drawn = new WeakMap(), C2 = CanvasRenderingContext2D.prototype;
  for (const k of ["fillText", "strokeText"]) {
    const was = C2[k]; C2[k] = function (t, x, y, ...more) {
      try { const M = this.getTransform(), at = `${Math.round((M.a * x + M.c * y + M.e) / 4)},${Math.round((M.b * x + M.d * y + M.f) / 4)}`; if (!drawn.has(this.canvas)) drawn.set(this.canvas, new Map()); const m = drawn.get(this.canvas); m.delete(at); m.set(at, tidy(t)); if (m.size > 300) m.delete(m.keys().next().value); } catch { /* only looking */ }
      return was.call(this, t, x, y, ...more);
    };
  }
  for (const k of ["clearRect", "fillRect"]) {
    const was = C2[k]; C2[k] = function (x, y, w, h) {
      if (w > 50 && h > 50 && drawn.has(this.canvas)) { const M = this.getTransform(), c = this.canvas; if (M.a * x + M.e <= 2 && M.d * y + M.f <= 2 && M.a * (x + w) + M.e >= c.width - 2 && M.d * (y + h) + M.f >= c.height - 2) drawn.delete(c); }
      return was.call(this, x, y, w, h);
    };
  }
  for (const k of ["width", "height"]) { const d = Object.getOwnPropertyDescriptor(HTMLCanvasElement.prototype, k); Object.defineProperty(HTMLCanvasElement.prototype, k, { ...d, set(v) { drawn.delete(this); d.set.call(this, v); } }); }
  const onCanvas = (c) => [...(drawn.get(c) || new Map()).values()].filter(Boolean);

  // ---------- what shows, and what can be used
  const sees = (e) => !e.checkVisibility || e.checkVisibility({ opacityProperty: true, visibilityProperty: true });
  const apart = (e) => { const w = document.createTreeWalker(e, NodeFilter.SHOW_TEXT), L = []; while (w.nextNode()) { const p = w.currentNode.parentElement; if (tidy(w.currentNode.data) && !/^(script|style|option|noscript)$/i.test(p.tagName) && sees(p)) L.push(w.currentNode.data); } return tidy(L.join(" ")); };
  function away(e) { // cut off by something around it that can't be scrolled
    let r = box(e), fixed = false;
    for (let a = e; a && a !== document.body && a !== document.documentElement; a = a.parentElement) {
      const s = getComputedStyle(a);
      if (a !== e && s.overflow !== "visible") { const q = box(a); if (/auto|scroll/.test(s.overflowX + s.overflowY)) r = q; else if (r.right <= q.left + 1 || r.left >= q.right - 1 || r.bottom <= q.top + 1 || r.top >= q.bottom - 1) return true; }
      if (s.position === "fixed") { fixed = true; break; }
    }
    const d = document.documentElement, still = fixed || /hidden|clip/.test(getComputedStyle(d).overflowY + getComputedStyle(document.body).overflowY);
    if (r.right + scrollX <= 0 || r.left >= Math.max(innerWidth, fixed ? 0 : d.scrollWidth) || r.bottom + scrollY <= 0) return true;
    return still && (r.top >= innerHeight - 1 || r.bottom <= 1);
  }
  const shown = (e) => { if (!e || !e.isConnected) return false; const r = box(e); return r.width >= 1 && r.height >= 1 && sees(e) && !away(e); };
  const FIELD = "input:not([type=button]):not([type=submit]):not([type=reset]):not([type=image]):not([type=hidden]),select,textarea,[contenteditable=''],[contenteditable=true]";
  const USES = "button,a[href],input:not([type=hidden]),select,textarea,summary,canvas,[role=button],[role=tab],[role=link],[role=switch],[role=slider],[role=checkbox],[role=option],[role=menuitem],[contenteditable=''],[contenteditable=true],[onclick]";
  const off = (e) => e.matches(":disabled") || e.getAttribute("aria-disabled") === "true" || (e.matches("input,textarea") && e.readOnly);
  function kind(e) {
    const t = e.tagName, y = (e.type || "").toLowerCase(), r = e.getAttribute("role") || "";
    if (t === "CANVAS") return "drawing"; if (t === "SELECT") return "list"; if (t === "TEXTAREA" || e.isContentEditable) return "field"; if (t === "A") return "link";
    if (t === "INPUT") return y === "file" ? "file" : /^(button|submit|reset|image)$/.test(y) ? "button" : y === "range" ? "slider" : /^(checkbox|radio)$/.test(y) ? "box" : "field";
    return t === "BUTTON" || t === "SUMMARY" || /^(button|tab|switch|checkbox|menuitem|option)$/.test(r) ? "button" : "thing";
  }
  function things(anywhere) { // anywhere: also what has moved out of sight just now, as on a ticker that runs
    const out = [], most = 0.55 * innerWidth * innerHeight; let n = 0;
    for (const e of document.body ? document.body.querySelectorAll("*") : []) {
      if (++n > 9000) break;
      if (/^(script|style|option|optgroup|br|template|noscript)$/i.test(e.tagName)) continue;
      let ok = e.matches(USES);
      if (!ok) {
        const p = e.parentElement; ok = hears.has(e) || e.onclick || e.onmousedown || e.onpointerdown || (getComputedStyle(e).cursor === "pointer" && p && getComputedStyle(p).cursor !== "pointer");
        if (ok) { const r = box(e); ok = r.width * r.height < most && !(e.tagName === "LABEL" && e.control) && !e.closest("button,a[href]"); }
      }
      if (!ok || !(anywhere ? sees(e) && box(e).width >= 1 && box(e).height >= 1 : shown(e))) continue;
      if (e.tagName === "CANVAS") { const r = box(e); if (r.width < 160 || r.height < 80 || out.some((x) => x.contains(e))) continue; }
      out.push(e);
    }
    return out.filter((e) => !(kind(e) === "thing" && getComputedStyle(e).cursor !== "pointer" && out.some((x) => x !== e && e.contains(x)))); // a box that only listens for clicks on what's in it
  }
  function before(e) { // the words right before something: what a person would call it
    for (let a = e, up = 0; a && up < 3; a = a.parentElement, up++) {
      for (let s = a.previousSibling; s; s = s.previousSibling) {
        if (s.nodeType === 3 && tidy(s.data)) return tidy(s.data);
        if (s.nodeType !== 1 || /^(script|style)$/i.test(s.tagName)) continue;
        if (s.matches(USES) || s.querySelector(USES) || hears.has(s)) return "";
        const t = tidy(s.innerText); if (t) return t.length <= 40 ? t : "";
      }
      if (!a.parentElement || a.parentElement.querySelectorAll(FIELD).length > 1) return "";
    }
    return "";
  }
  function names(e) {
    const N = [], put = (t) => { t = tidy(t); if (t && !N.includes(t)) N.push(t); };
    if (e.matches(FIELD)) {
      put(e.getAttribute("aria-label"));
      for (const l of e.labels || []) { const w = document.createTreeWalker(l, NodeFilter.SHOW_TEXT); let t = ""; while (w.nextNode()) if (!w.currentNode.parentElement.closest("select,button")) t += " " + w.currentNode.data; put(t); }
      put(before(e)); put(e.placeholder); put(e.title); put(e.name); put(e.id); if (e.tagName === "SELECT") put((e.selectedOptions[0] || {}).text); return N;
    }
    put(apart(e) || (e.tagName === "INPUT" ? e.value : "")); put(e.getAttribute("aria-label")); put(e.title);
    for (const i of e.querySelectorAll("img[alt],svg title")) put(i.alt || i.textContent); put(e.id); return N;
  }
  // What's the same for all of a sort: a card, a chip, a row's button.
  const like = (e) => { const c = (x) => (typeof x.className === "string" ? x.className.split(/\s+/).filter((k) => k && !/^(on|active|selected|current|sel|cur|up|dn|down|w|open|hover|done|checked)$/.test(k)).sort().join(".") : ""); return cut(`${kind(e)} ${e.tagName.toLowerCase()}.${c(e)} in ${e.parentElement ? e.parentElement.tagName.toLowerCase() + "." + c(e.parentElement) : ""}`, 110); };
  const plain = (s) => String(s).replace(/[0-9a-f]{8}-[0-9a-f-]{20,}/gi, "#").replace(/\d+/g, "#");
  function css(e) {
    const only = (s) => { try { return document.querySelectorAll(s).length === 1; } catch { return false; } }, tag = e.tagName.toLowerCase();
    if (e.id && only("#" + CSS.escape(e.id))) return "#" + CSS.escape(e.id);
    const data = [...e.attributes].filter((a) => a.name.startsWith("data-") && a.value && a.value.length < 40).map((a) => `[${a.name}=${JSON.stringify(a.value)}]`).join(""), cls = typeof e.className === "string" ? e.className.split(/\s+/).filter((k) => /^[a-z_-][\w-]*$/i.test(k)).slice(0, 2).map((k) => "." + k).join("") : "";
    for (const s of [tag + data, tag + cls + data]) if (s !== tag && only(s)) return s;
    let path = "";
    for (let a = e; a && a !== document.body && a.parentElement; a = a.parentElement) { if (a !== e && a.id) { path = `#${CSS.escape(a.id)} > ${path}`; break; } path = `${a.tagName.toLowerCase()}:nth-of-type(${[...a.parentElement.children].filter((x) => x.tagName === a.tagName).indexOf(a) + 1})${path ? " > " + path : ""}`; }
    return path.replace(/ > $/, "");
  }
  // The fields a button belongs to: those of its form, or of the smallest box around both, unless that's half the page.
  const near = (e) => {
    for (let a = e.form || e.parentElement, up = 0; a && a !== document.body && up < 5; a = a.parentElement, up++) {
      const f = [...a.querySelectorAll(FIELD)].filter((x) => kind(x) === "field" && shown(x)); if (!f.length) continue;
      return a.tagName === "FORM" || a.querySelectorAll("button,input,select,textarea,a[href]").length <= 18 ? f.slice(0, 6).map(css) : [];
    }
    return [];
  };
  // What lies under a window that's open on the page: nobody gets to it before that's closed.
  function lies() {
    const fixed = (e) => { for (let a = e; a && a !== document.body && a !== document.documentElement; a = a.parentElement) if (a.matches(":modal") || getComputedStyle(a).position === "fixed") return a; return null; };
    const all = [[.5, .5], [.01, .5], [.5, .99]].map(([x, y]) => fixed(document.elementFromPoint(innerWidth * x, innerHeight * y))).some((a) => a && (a.matches(":modal") || (box(a).width > .9 * innerWidth && box(a).height > .9 * innerHeight)));
    return (e) => {
      if (all && !fixed(e)) return true;
      const r = box(e), x = r.left + r.width / 2, y = r.top + r.height / 2; if (x < 0 || y < 0 || x >= innerWidth || y >= innerHeight) return false;
      const on = document.elementFromPoint(x, y), over = on && !e.contains(on) && !on.contains(e) && fixed(on); return !!over && !over.contains(e);
    };
  }
  T.controls = () => { const under = lies(); return JSON.stringify({ keys: keys || !!(window.onkeydown || window.onkeyup || document.onkeydown || document.onkeyup), list: things().filter((e) => e.tagName !== "CANVAS" && !off(e) && kind(e) !== "file" && !(kind(e) === "link" && e.protocol !== "javascript:" && (!/^https?:$/.test(e.protocol) || e.host !== location.host))).slice(0, 400).map((e) => {
    const k = kind(e), n = names(e), sort = like(e), w = cut(plain(tidy(n[0]).toLowerCase()), 24), bare = tidy((n[0] || "").replace(/[^\p{L}\s×✕←]/gu, " "));
    return { kind: k, sort, sig: `${sort}|${w}`, under: under(e), near: k === "button" ? near(e) : [], css: css(e), words: cut(n[0] || "", 60), called: cut(n.join(" / "), 200), type: (e.type || "").toLowerCase(), empty: e.matches(FIELD) && !tidy(e.value ?? e.innerText), value: cut(String(e.value ?? ""), 80), hint: e.placeholder || "",
      min: e.min || "", max: e.max || "", step: e.step || "", number: e.type === "number" || /decimal|numeric/.test(e.inputMode || ""), lines: e.tagName === "TEXTAREA" || e.isContentEditable, form: !!e.form, leaves: /^(back|close|cancel|reset|clear|clear all|home|delete|remove|restart|start over|new game|log ?out|sign ?out|quit|exit|← .*|×|✕|x)$/i.test(bare) || /reset|start over|delete all|clear all|←/i.test(n[0] || ""),
      options: e.options ? [...e.options].slice(0, 40).map((o) => (o.disabled || (o.value === "" && o.index === 0) ? "" : tidy(o.text))) : null, at: e.selectedIndex ?? -1 };
  }) }); };

  // ---------- a person's hands
  let stood = {}, stirsAt = 0, wordsAt = "", heldAt = "", actsAt = 0, picsAt = ""; // how things stood right before something was done
  const values = () => [...document.querySelectorAll("input,select,textarea")].slice(0, 200).map((e) => (/^(checkbox|radio)$/.test(e.type) ? e.checked : e.value)).join("|");
  T.ready = () => { stood = stands(); stirsAt = stirs; heldAt = values() + location.hash; actsAt = acts; picsAt = onPics(); asked = 0; };
  const spotOf = (e) => {
    let r = box(e); if (!(r.top >= 0 && r.bottom <= innerHeight && r.left >= 0 && r.right <= innerWidth)) { e.scrollIntoView({ block: "center", inline: "nearest", behavior: "instant" }); r = box(e); }
    const l = Math.max(r.left, 0), t = Math.max(r.top, 0), w = Math.min(r.right, innerWidth) - l, h = Math.min(r.bottom, innerHeight) - t; let on = null;
    for (const [fx, fy] of [[.5, .5], [.3, .5], [.7, .5], [.5, .25], [.5, .75], [.12, .3], [.88, .8], [.08, .9]]) {
      const x = l + w * fx, y = t + h * fy; on = document.elementFromPoint(x, y);
      const mine = on && (on === e || e.contains(on)), inner = mine && on !== e && on.closest(USES) && on.closest(USES) !== e && e.contains(on.closest(USES)); // the star on a card is another thing
      if ((mine && !inner) || (on && on.tagName === "LABEL" && on.control === e)) return { x, y, left: r.left, top: r.top, w: r.width, h: r.height };
    }
    return { under: on ? css(on) : "nothing" };
  };
  // Where the mouse has to go for something that was found before, on this page or on the one before its change: by where it
  // stands, else by what it says.
  T.spot = (sel, words, sort) => {
    let e = null; try { e = document.querySelector(sel); } catch { /* by its words then */ }
    const says = (x) => cut(names(x)[0] || "", 60), same = (x) => plain(says(x)).toLowerCase() === plain(words).toLowerCase();
    if (!e || !shown(e) || (words && !same(e) && !/^(field|list|slider|box) /.test(sort))) { const L = things().filter((x) => x.tagName !== "CANVAS"); e = L.find((x) => same(x) && like(x) === sort) || L.find((x) => words && same(x) && kind(x) === sort.split(" ")[0]) || (e && shown(e) ? e : null); }
    if (!e) return JSON.stringify({ gone: true });
    if (off(e)) return JSON.stringify({ off: true });
    const s = spotOf(e); T.it = e; pressed = clicked = null; T.ready();
    return JSON.stringify({ ...s, value: String(e.type === "checkbox" || e.type === "radio" ? e.checked : e.value ?? ""), min: e.min || "", max: e.max || "" });
  };
  // Whether the last press came to a click on it. A page may shift between pressing and letting go, and a person would press
  // again. What answers to the press alone, or is gone by the click, has had it too.
  const its = (e, on) => on instanceof Node && (e === on || e.contains(on) || on.contains(e) && !on.matches("body,html") || !!(on.closest && on.closest("label") && on.closest("label").control === e));
  T.hit = () => { const e = T.it; return JSON.stringify({ ok: !e || its(e, clicked) || its(e, pressed) && (stirs > stirsAt || !e.isConnected) }); };
  T.empty = () => { const e = T.it; if (document.activeElement !== e && !e.contains(document.activeElement)) e.focus(); if (e.select) try { e.select(); } catch { /* a date has nothing to select */ } else getSelection().selectAllChildren(e); return JSON.stringify({ ok: document.activeElement === e || e.isContentEditable }); };
  T.holds = () => { const e = T.it; return JSON.stringify({ value: String(e.type === "checkbox" || e.type === "radio" ? e.checked : e.value ?? e.innerText ?? "").slice(0, 200) }); };
  T.put = (v) => { // a list, a slider, a date: what isn't typed
    const e = T.it, tell = () => { for (const k of ["input", "change"]) if (e.isConnected) e.dispatchEvent(new Event(k, { bubbles: true })); };
    if (e.tagName === "SELECT") { const o = [...e.options].find((x) => tidy(x.text) === v); if (!o) return JSON.stringify({ gone: true }); e.focus(); e.selectedIndex = o.index; } else { e.focus(); Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set.call(e, v); }
    tell(); return JSON.stringify({ value: String(e.value) });
  };
  // The drawings, and the places on them that stand out, the way they catch a person's eye.
  const standOut = (c) => {
    const r = box(c), W = Math.max(8, Math.round(r.width / 4)), H = Math.max(8, Math.round(r.height / 4)); let d;
    try { const s = document.createElement("canvas"); s.width = W; s.height = H; const g = s.getContext("2d", { willReadFrequently: true }); g.drawImage(c, 0, 0, W, H); d = g.getImageData(0, 0, W, H).data; } catch { return []; }
    const mid = [0, 1, 2].map((k) => { const v = []; for (let i = k; i < d.length; i += 28) v.push(d[i]); return v.sort((a, b) => a - b)[v.length >> 1]; }), P = [];
    for (let y = 1; y < H - 1; y++) for (let x = 1; x < W - 1; x++) { const i = 4 * (y * W + x), away = Math.abs(d[i] - mid[0]) + Math.abs(d[i + 1] - mid[1]) + Math.abs(d[i + 2] - mid[2]); if (away > 150) P.push([away, (x + .5) / W, (y + .5) / H]); }
    const out = []; for (const p of P.sort((a, b) => b[0] - a[0])) { if (out.length > 5) break; if (out.every((o) => Math.hypot((o[1] - p[1]) * r.width, (o[2] - p[2]) * r.height) > 70)) out.push(p); }
    return out.map((p) => [+p[1].toFixed(3), +p[2].toFixed(3)]);
  };
  const pictures = () => [...document.querySelectorAll("canvas,svg")].filter((e) => { const r = box(e); return r.width >= 160 && r.height >= 80 && !(e.parentElement && e.parentElement.closest("svg")) && shown(e); });
  T.drawings = async () => { await drawnAgain(); return JSON.stringify(pictures().slice(0, 6).map((e) => ({ css: css(e), svg: e.tagName !== "CANVAS", id: e.id || "", out: e.tagName === "CANVAS" ? standOut(e) : [] }))); };
  T.drawing = (sel) => { let e = null; try { e = document.querySelector(sel); } catch { /* it's gone */ } if (!e || !shown(e)) return JSON.stringify({ gone: true }); e.scrollIntoView({ block: "nearest", behavior: "instant" }); const r = box(e); T.it = e; T.ready(); return JSON.stringify({ left: r.left, top: r.top, w: r.width, h: r.height }); };

  // ---------- what it holds
  const things2 = (e) => e.getElementsByTagName("*").length;
  const small = (c) => { const s = document.createElement("canvas"); s.width = 40; s.height = 24; const g = s.getContext("2d", { willReadFrequently: true }); g.drawImage(c, 0, 0, 40, 24); return g.getImageData(0, 0, 40, 24).data; };
  const isDrawn = (c) => { try { const d = small(c); for (let i = 4; i < d.length; i += 4) if (Math.abs(d[i] - d[0]) + Math.abs(d[i + 1] - d[1]) + Math.abs(d[i + 2] - d[2]) + Math.abs(d[i + 3] - d[3]) > 12) return 1; return 0; } catch { return -1; } };
  const onPics = () => [...document.querySelectorAll("canvas")].slice(0, 8).map((c) => { const kind = window.__chimeraCtx && __chimeraCtx.get(c); try { return kind && kind !== "2d" ? now() : small(c).join(); } catch { return ""; } }).join("|"); // (nobody can tell of a scene in 3D: it may have changed)
  function stands() { // where its lists stand, and the window
    const out = { "the page": [Math.round(scrollY), document.documentElement.scrollHeight - innerHeight] };
    for (const e of document.body ? document.body.querySelectorAll("*") : []) {
      if (e.clientHeight < 40 || e.scrollHeight < e.clientHeight + 24 || /^(textarea|select)$/i.test(e.tagName)) continue;
      if (!/auto|scroll/.test(getComputedStyle(e).overflowY) || !shown(e)) continue;
      const k = e.id ? "#" + plain(e.id) : like(e).slice(6); if (!(k in out)) out[k] = [Math.round(e.scrollTop), e.scrollHeight - e.clientHeight];
    }
    return out;
  }
  // What a person would call a part: by its label or its heading, by all that it says when that's a few words ("="), else by
  // what stands right before it.
  const callIt = (e) => {
    if (e.matches(FIELD)) return cut(names(e)[0] || "", 40);
    const h = tidy(e.getAttribute("aria-label") || (e.querySelector("h1,h2,h3,h4,legend,caption") || {}).innerText); if (h && h.length <= 40) return h.replace(/:$/, "");
    const own = tidy(e.innerText); if (own.length > 1 && own.length <= 32 && !e.querySelector("button,input,select,a")) return "=" + own;
    const b = tidy(before(e)); return b && b.length <= 40 ? b.replace(/:$/, "") : "";
  };
  // The words that are there and don't show, by what hides them.
  function hidden() {
    const out = {}, w = document.createTreeWalker(document.body || document, NodeFilter.SHOW_TEXT); let n = 0;
    while (w.nextNode() && ++n < 9000) { const p = w.currentNode.parentElement, t = tidy(w.currentNode.data); if (!t || !p || p.closest("script,style,option,noscript,template") || sees(p)) continue; let a = p; while (a.parentElement && a.parentElement !== document.body && !sees(a.parentElement)) a = a.parentElement; const k = a.id ? "#" + plain(a.id) : like(a); (out[k] = out[k] || { n: 0, says: cut(tidy(a.textContent), 40) }).n += t.length; }
    return out;
  }
  // How much is said, without what's there by mistake: a list of "[object Object]", or of tags, is shorter once it's put right.
  const said = (t) => tidy(String(t ?? "").replace(/<\/?[a-z][^<>]*>|\[object \w+\]|Invalid Date|\b(undefined|NaN|null)\b/gi, "")).length;
  function marks(named) {
    const m = { parts: {}, lists: {}, uses: {}, drawn: {}, words: document.body ? said(document.body.innerText) : 0 }, bad = /^(undefined|null|NaN|\[object.*)?$/; let n = 0;
    if (named) m.names = {};
    for (const e of document.querySelectorAll("body [id]")) {
      if (++n > 1500) break;
      if (/^(script|style|link|meta|template|option|noscript)$/i.test(e.tagName) || (e.parentElement && e.parentElement.closest("svg"))) continue;
      const k = "#" + plain(e.id), p = m.parts[k] || (m.parts[k] = [0, 0, 0, 0]), holds = !!e.matches("input,select,textarea,canvas,img,video,audio,iframe,hr");
      p[0]++; if (shown(e)) p[1]++; p[2] += holds ? 1 : things2(e); p[3] += holds ? 1 : said(e.textContent);
      if (named && !m.names[k]) m.names[k] = callIt(e);
    }
    n = 0;
    for (const e of document.querySelectorAll("select")) { if (++n > 200) break; const k = e.id || e.name ? "#" + plain(e.id || e.name) : like(e); m.lists[k] = (m.lists[k] || 0) + [...e.options].filter((o) => !bad.test(tidy(o.text))).length; if (named && !m.names[k]) m.names[k] = names(e)[0] || ""; }
    for (const e of things(true)) { const k = like(e) + (off(e) ? " off" : ""); m.uses[k] = (m.uses[k] || 0) + 1; }
    [...document.querySelectorAll("canvas")].filter((c) => c.width > 30 && c.height > 20 && shown(c)).slice(0, 8).forEach((c, i) => { m.drawn[c.id ? "#" + plain(c.id) : `canvas ${i + 1}`] = isDrawn(c); });
    m.stands = stands(); m.moved = {}; for (const [k, v] of Object.entries(m.stands)) if (stood[k]) m.moved[k] = v[0] - stood[k][0];
    m.did = stirs > stirsAt || values() + location.hash !== heldAt || Object.values(m.moved).some((d) => Math.abs(d) > 4);
    if (named) { m.pictures = [...document.querySelectorAll("img,svg,video")].filter((e) => !(e.parentElement && e.parentElement.closest("svg")) && box(e).width >= 16 && sees(e)).length; m.hidden = hidden(); }
    else m.idle = !m.did && acts === actsAt && onPics() === picsAt && (document.activeElement === document.body || document.activeElement === T.it || !T.it || T.it.contains(document.activeElement));
    return m;
  }

  // ---------- what nobody should read on a page, and what sticks out of it. What's sure of it is decided outside
  const ODD = /(^|[^\p{L}\p{N}_.$'"“‘`-]|\$)(undefined|NaN|null|Infinity)(?![\p{L}\p{N}_'"”’`(-])|\[object \w+\]|Invalid Date|<\/?(span|div|b|i|br|p|small|strong|em|a|td|tr|th|table|li|ul|ol|button|svg|img|h[1-6])(\s[^<>]*)?\/?>|\$\{[^{}]{1,80}\}|\{\{[^{}]{1,80}\}\}/u;
  const CODEY = /\b(javascript|typescript|html5?|css3?|python|regex|regular expression|programming|coding|markdown|syntax|code (editor|playground|viewer|snippet)|source code|web dev\w*|IEEE ?754|json (formatter|viewer|validator|editor|tool))\b/i;
  function wrong() {
    const out = [], add = (text, e, where) => { const m = ODD.exec(text); if (m && out.length < 8) out.push({ text: cut(text, 200), bit: tidy(m[0]), css: css(e), id: (e.closest("[id]") || {}).id || "", where }); };
    const w = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    while (w.nextNode() && out.length < 8) { const p = w.currentNode.parentElement, t = tidy(w.currentNode.data); if (!t || !ODD.test(t) || p.closest("script,style,option,code,pre,kbd,samp,textarea,noscript,template,[contenteditable]") || !shown(p)) continue; add(t, p, "text"); }
    for (const e of document.querySelectorAll("select")) if (shown(e)) { const o = [...e.options].find((x) => ODD.test(tidy(x.text))); if (o) add(tidy(o.text), e, "list"); }
    for (const e of document.querySelectorAll("input:not([type=hidden]):not([type=password])")) if (/^(undefined|NaN|null|\[object \w+\])$/.test(e.value) && shown(e)) add(e.value, e, "field");
    for (const c of document.querySelectorAll("canvas")) if (shown(c)) { const t = onCanvas(c).find((x) => ODD.test(x)); if (t) add(t, c, "drawing"); }
    return out;
  }
  T.codey = () => JSON.stringify({ codey: CODEY.test(document.title + " " + (document.body ? document.body.innerText.slice(0, 60000) : "")) || [...document.querySelectorAll("code,pre,kbd,samp")].some((e) => shown(e) && tidy(e.innerText).length > 1) });
  // A page that's laid out for paper, or as slides, has the width of its sheets.
  const paper = () => { try { return [...document.styleSheets].some((s) => { try { return [...s.cssRules].some((r) => r instanceof CSSPageRule || (r.style && /^(page|left|right|always)$/.test(r.style.breakAfter || r.style.breakBefore || ""))); } catch { return false; } }); } catch { return false; } };
  function wide() {
    const d = document.documentElement, b = document.body, over = b ? Math.max(d.scrollWidth, b.scrollWidth) - innerWidth : 0; if (over < 3) return null;
    // Where nobody can go sideways, what's cut off may be a menu that waits beside the window, or a glow. Something to use, or
    // small words, that stand in the page's own flow aren't.
    const shut = /hidden|clip/.test(getComputedStyle(d).overflowX + getComputedStyle(b).overflowX); let most = null, x = innerWidth + (shut ? 9 : 2);
    const flows = (e) => { for (let a = e; a && a !== b; a = a.parentElement) { const s = getComputedStyle(a); if (/fixed|absolute|sticky/.test(s.position) || s.transform !== "none" || s.translate !== "none" || a.getAttribute("aria-hidden") === "true") return false; } return true; };
    const edge = (e) => { let r = box(e).right; for (let a = e.parentElement; a && a !== b; a = a.parentElement) if (getComputedStyle(a).overflowX !== "visible") r = Math.min(r, box(a).right); return r + scrollX; };
    const small = (e) => { if (![...e.childNodes].some((c) => c.nodeType === 3 && tidy(c.data).length > 2) || /^(script|style|option|title)$/i.test(e.tagName)) return false; const r = box(e); return r.right > innerWidth + 30 && parseFloat(getComputedStyle(e).fontSize) <= 26 && sees(e); };
    for (const e of shut ? [...b.querySelectorAll("*")].filter((e) => box(e).right > x && (e.matches(USES) ? sees(e) && box(e).height > 1 : small(e)) && flows(e)) : b.querySelectorAll("*")) { const r = box(e); if (r.width && r.right + scrollX > x && !(e.parentElement && e.parentElement.closest("svg")) && (shut || !away(e)) && edge(e) > x) { x = edge(e); most = e; } }
    if (!most) return null;
    let tight = null; for (let a = most.parentElement; a && a !== b && a !== d; a = a.parentElement) if (a.scrollWidth > a.clientWidth + 2) { tight = a; break; }
    const cls = (e) => (typeof e.className === "string" ? e.className.split(/\s+/).filter(Boolean) : []);
    const drawing = [...b.querySelectorAll("canvas,video,iframe")].some((e) => { const r = box(e); return r.width > 60 && r.right + scrollX > innerWidth + 8 && edge(e) > innerWidth + 8 && shown(e); });
    return { over: shut ? Math.round(x - innerWidth) : over, shut, css: css(most), text: cut(tidy(most.innerText), 60), drawing, paper: paper(), tight: tight ? css(tight) : "", in: tight ? tight.clientWidth : 0, needs: tight ? tight.scrollWidth : 0, marks: [...(tight ? [tight.id, ...cls(tight)] : []), most.id, ...cls(most)].filter(Boolean).slice(0, 5) };
  }

  // Many pages have parts that fade in once they're scrolled to: whoever stays at its top never sees them. So they're gone to
  // once, and it's back at the top.
  const fadedIn = async () => {
    if (!document.body) return false;
    const faint = [...document.body.querySelectorAll("*")].slice(0, 9000).filter((e) => { const r = box(e); return r.bottom > innerHeight && r.height > 8 && getComputedStyle(e).opacity < .05; }).slice(0, 40), stood = new Map();
    for (const e of faint) { for (let a = e.parentElement; a; a = a.parentElement) if (a.scrollHeight > a.clientHeight && !stood.has(a)) stood.set(a, a.scrollTop); e.scrollIntoView({ block: "center", behavior: "instant" }); await drawnAgain(); await rest(20); }
    for (const [a, top] of stood) a.scrollTo({ top, behavior: "instant" });
    return faint.length > 0;
  };
  // What there is once the page has done what it does after something was done to it.
  T.after = async (least, most, first) => {
    const quiet = async (by) => { while (now() < by && now() - stirred < 110) await rest(30); }, t0 = now();
    await rest(least); await quiet(t0 + most);
    if (first) { if (await fadedIn()) await quiet(now() + 900); restless = now() - stirred < 110; }
    let on = 0; for (const a of document.getAnimations ? document.getAnimations() : []) try { // what slides in or fades has come to its place
      if (a.playState === "running" && a.effect.getComputedTiming().endTime < 4000) { a.finish(); on++; }
    } catch { /* one that goes on for ever */ }
    if (on) { await rest(20); await quiet(t0 + most); }
    await drawnAgain();
    return JSON.stringify({ marks: marks(first), wrong: wrong(), wide: wide(), lacks, sends, restless: restless || ticks });
  };
})();
