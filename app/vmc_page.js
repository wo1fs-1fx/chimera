// The visual memory's code inside a page (vmc_page.go): what makes a page give the same picture every
// round, and what it measures of the page. Installed before the page's own scripts in every frame
// (Page.addScriptToEvaluateOnNewDocument), called with {seed}; it leaves window.__vmc for Chimera's calls.
//
// The same picture every time. Chrome's virtual time (Emulation.setVirtualTimePolicy, set by Chimera)
// starts Date at 2026-01-01 12:00:00 UTC and moves it, and the page's timers, only when Chimera says.
// But in Chrome's headless mode it doesn't hold the page's animation frames (requestAnimationFrame runs
// in real time, as many frames as a second of the computer gives) or its CSS animations (Chimera stops
// their clock, Animation.setPlaybackRate 0), and Chrome blurs performance.now() with a little
// randomness. So here:
//   - Math.random (and crypto's random numbers) come from a generator seeded with the rig's seed;
//   - performance.now() follows Date (whole milliseconds of virtual time since the page began);
//   - requestAnimationFrame only queues: Chimera runs a frame at a time (frame()), stepping virtual time
//     1/60 s between frames, so a canvas game draws the same frames every round, and each frame moves
//     the CSS and script animations on by its time, as a browser's frame does; requestIdleCallback's
//     callbacks run with the frames too (a browser runs them in real time);
//   - animated pictures (GIF, WebP, APNG) show their first frame: Chrome would move them on in real time
//     (Chimera starts it so, vmc_page.go);
//   - freeze() then finishes the CSS and script animations that end and holds the ones that never end
//     at their start, turns transitions off, hides carets and scrollbars, pauses videos at their start,
//     and waits for fonts and pictures. A fade-in held at its start would hide what it fades in: held
//     at their end, finite animations show the page as a person sees it once they're done.
//
// What it measures (landmarks()): the page's landmarks (headings, header, nav, main, section, article,
// aside, footer, buttons and links that look like them, pictures, top-level svg, canvas, video, form
// controls, anything with an id), each with a selector path unique in the page, its box in page pixels,
// its first words, a hash of its own words, its font, colour and background as they show and as its own
// style gives them. sections() picks the page's main sections for the rig's section views.

(function (opts) {
  "use strict";
  if (window.__vmc) return;
  const seed = (opts && opts.seed) >>> 0;

  // ---------- randomness from the rig's seed ----------

  let s = seed;
  const random = () => { // mulberry32
    s = (s + 0x6d2b79f5) >>> 0;
    let t = s;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
  Math.random = random;
  try {
    const fill = function (a) {
      const b = new Uint8Array(a.buffer, a.byteOffset, a.byteLength);
      for (let i = 0; i < b.length; i++) b[i] = (random() * 256) | 0;
      return a;
    };
    Crypto.prototype.getRandomValues = fill;
    Crypto.prototype.randomUUID = function () {
      const b = fill(new Uint8Array(16));
      b[6] = (b[6] & 0x0f) | 0x40;
      b[8] = (b[8] & 0x3f) | 0x80;
      const h = [...b].map((x) => x.toString(16).padStart(2, "0")).join("");
      return h.slice(0, 8) + "-" + h.slice(8, 12) + "-" + h.slice(12, 16) + "-" + h.slice(16, 20) + "-" + h.slice(20);
    };
  } catch (e) {}

  // ---------- a clock that follows virtual time ----------

  const dateNow = Date.now.bind(Date);
  const t0 = dateNow();
  const now = () => dateNow() - t0;
  try { Performance.prototype.now = function () { return now(); }; } catch (e) {}

  // ---------- animation frames, run when Chimera says ----------

  const nativeFrame = window.requestAnimationFrame.bind(window);
  let queue = [];
  let nextID = 0;
  const gone = new Set(); // cancelled while their frame runs
  const request = function (cb) {
    nextID++;
    queue.push([nextID, cb]);
    return nextID;
  };
  const cancel = function (id) {
    queue = queue.filter((e) => e[0] !== id);
    gone.add(id);
  };
  window.requestAnimationFrame = request;
  window.cancelAnimationFrame = cancel;
  window.webkitRequestAnimationFrame = request;
  window.webkitCancelAnimationFrame = cancel;
  // Idle callbacks too: a browser runs them when it has nothing else to do, which in a hidden Chrome is as
  // real time allows (a page counting them counted differently every round). Here each frame runs the ones
  // asked for before it, after its animation frames, each with a little time to spare that runs out as it's
  // asked about (so a loop that works while there's time left ends).
  let idle = [];
  let idleGone = new Set();
  window.requestIdleCallback = function (cb) {
    nextID++;
    idle.push([nextID, cb]);
    return nextID;
  };
  window.cancelIdleCallback = function (id) {
    idle = idle.filter((e) => e[0] !== id);
    idleGone.add(id);
  };
  const report = (e) => {
    if (typeof window.reportError === "function") window.reportError(e);
    else setTimeout(() => { throw e; });
  };
  const childFrames = (fn) => {
    for (const f of document.querySelectorAll("iframe,frame")) {
      try {
        const w = f.contentWindow;
        if (w && w.__vmc) fn(w.__vmc);
      } catch (e) {} // another site's frame
    }
  };
  // frame is one of the page's frames, as a browser's: its CSS and script animations move on by the
  // time since the last frame (Chimera holds the page's animation clock, Animation.setPlaybackRate 0,
  // since in a hidden Chrome it would run in real time), then the animation frames it asked for run.
  // Then its own frames' (on its own site).
  let lastFrame = 0;
  const frame = () => {
    const ts = now();
    const dt = ts - lastFrame;
    lastFrame = ts;
    let all = [];
    try { all = document.getAnimations(); } catch (e) {}
    for (const a of all) {
      try {
        if (a.playState === "running" && a.timeline === document.timeline && a.currentTime !== null) a.currentTime += dt * a.playbackRate;
      } catch (e) {}
    }
    const run = queue;
    queue = [];
    gone.clear();
    for (const [id, cb] of run) {
      if (gone.has(id)) continue;
      try { cb(ts); } catch (e) { report(e); }
    }
    gone.clear();
    const spare = idle;
    idle = [];
    idleGone.clear();
    for (const [id, cb] of spare) {
      if (idleGone.has(id)) continue;
      let left = 10;
      try { cb({ didTimeout: false, timeRemaining: () => Math.max(0, left--) }); } catch (e) { report(e); }
    }
    idleGone.clear();
    childFrames((v) => v.frame());
    return run.length;
  };
  // frames waits for n of Chrome's own frames (these run in real time even while virtual time is held).
  const frames = (n) => new Promise((done) => {
    let k = 0;
    const f = () => (++k >= n ? done() : nativeFrame(f));
    nativeFrame(f);
  });

  // ---------- holding the page still ----------

  const holdStyle = "*,*::before,*::after{transition:none!important;caret-color:transparent!important;scrollbar-width:none!important}" +
    "*::-webkit-scrollbar{display:none!important}html,body{scroll-behavior:auto!important;scroll-snap-type:none!important}";
  let styled = false;
  // A video that plays by itself stays at its start: once one has run for a moment, Chrome's picture of it may be a frame
  // further on even after it's set back.
  for (const what of ["loadstart", "ratechange"]) {
    document.addEventListener(what, (e) => {
      if (e.target instanceof HTMLVideoElement && e.target.playbackRate !== 0) e.target.playbackRate = 0;
    }, true);
  }
  // settle finishes the animations that end and holds the ones that never end at their start. A
  // scroll-driven animation follows the scroll, which Chimera sets, so it's left as it is.
  const settle = () => {
    let n = 0;
    let all = [];
    try { all = document.getAnimations(); } catch (e) {}
    for (const a of all) {
      try {
        if (a.timeline && a.timeline !== document.timeline) continue;
        const t = a.effect && a.effect.getComputedTiming();
        if (t && isFinite(t.endTime)) {
          if (a.playState !== "finished") a.finish();
        } else {
          a.pause();
          a.currentTime = 0;
        }
        n++;
      } catch (e) {}
    }
    if (!styled && document.documentElement) {
      const st = document.createElement("style");
      st.setAttribute("data-chimera-vmc", "");
      st.textContent = holdStyle;
      document.documentElement.appendChild(st);
      styled = true;
    }
    for (const m of document.querySelectorAll("video,audio")) {
      try {
        m.pause();
        if (m.currentTime > 0) m.currentTime = 0;
      } catch (e) {}
    }
    childFrames((v) => v.settle());
    return n;
  };
  const media = () => [...document.querySelectorAll("video,audio")];
  // freeze holds the page still and waits until what it shows is drawn: fonts loaded, pictures
  // decoded, videos at their start. Waits are counted in Chrome's own frames, since the page's
  // timers don't run while virtual time is held.
  const freeze = async () => {
    const n = settle();
    let fonts = true;
    try {
      fonts = await Promise.race([document.fonts.ready.then(() => true), frames(120).then(() => false)]);
    } catch (e) {}
    const pics = [...document.images].filter((i) => i.complete && i.naturalWidth > 0);
    try {
      await Promise.race([Promise.all(pics.map((i) => i.decode().catch(() => {}))), frames(120)]);
    } catch (e) {}
    for (let k = 0; k < 60 && media().some((m) => m.seeking); k++) await frames(1);
    await frames(2);
    return { animations: n, fonts, loading: document.fonts && document.fonts.status === "loading" };
  };
  // waiting counts the videos in the window that can't show a frame yet but will: one that plays (or
  // plays by itself, muted) with no frame yet, or one seeking (settle sets every video back to its start).
  // Chrome draws nothing of a page while such a video has no frame, and the page takes in the frames its
  // videos decode (on a thread of their own, in real time) only as its own time runs: Chimera gives it
  // steps of no time until none is left waiting (vmc_page.go media).
  const waiting = () => {
    let n = 0;
    const vw = window.innerWidth, vh = window.innerHeight;
    for (const v of document.querySelectorAll("video")) {
      try {
        if (v.error || v.networkState === HTMLMediaElement.NETWORK_NO_SOURCE) continue;
        const r = v.getBoundingClientRect();
        if (r.width <= 0 || r.height <= 0 || r.bottom <= 0 || r.right <= 0 || r.top >= vh || r.left >= vw) continue;
        if (v.seeking || (v.readyState < HTMLMediaElement.HAVE_CURRENT_DATA && (!v.paused || (v.autoplay && v.muted)))) n++;
      } catch (e) {}
    }
    childFrames((w) => { n += w.waiting(); });
    return n;
  };
  // again is a later freeze, after a scroll: what started since (a section that fades in as it's
  // scrolled to) is finished too.
  const again = async () => {
    settle();
    for (let k = 0; k < 60 && media().some((m) => m.seeking); k++) await frames(1);
    await frames(2);
    return true;
  };

  // ---------- scrolling and fixed bars ----------

  const scroller = () => document.scrollingElement || document.documentElement;
  // inner is what scrolls when the window doesn't (an app whose panel scrolls): "" when the window does.
  const inner = (se) => {
    if (!document.body || (se && se.scrollHeight > window.innerHeight + 1)) return "";
    const vw = window.innerWidth, vh = window.innerHeight;
    let best = null, area = 0;
    for (const el of document.body.querySelectorAll("*")) {
      if (el.scrollHeight <= el.clientHeight + 1 || el.clientHeight < 100) continue;
      const oy = getComputedStyle(el).overflowY;
      if (oy !== "auto" && oy !== "scroll" && oy !== "overlay") continue;
      const r = el.getBoundingClientRect();
      const a = Math.max(0, Math.min(r.right, vw) - Math.max(r.left, 0)) * Math.max(0, Math.min(r.bottom, vh) - Math.max(r.top, 0));
      if (a > area) { best = el; area = a; }
    }
    return best && area >= vw * vh * 0.4 ? selectorPath(best) : "";
  };
  const metrics = () => {
    const se = scroller();
    const vv = window.visualViewport;
    return {
      height: Math.round(se ? se.scrollHeight : 0), width: Math.round(se ? se.scrollWidth : 0),
      vw: window.innerWidth, vh: window.innerHeight, y: Math.round(window.scrollY),
      scale: vv ? vv.scale : 1, left: vv ? vv.pageLeft : 0, top: vv ? vv.pageTop : 0, inner: inner(se),
    };
  };
  const scrollTo = (y) => {
    window.scrollTo({ top: y, left: 0, behavior: "instant" });
    return Math.round(window.scrollY);
  };
  // hideFixed hides what's fixed to the top of the window (a header) while the full view is put
  // together a window at a time, so it shows once, at the page's top, not at the top of every window.
  // Something fixed lower down stays: a side menu runs down the whole picture, a bar fixed to the
  // window's bottom shows at the page's bottom. Something fixed that fills much of the window is a
  // backdrop: it belongs in every window.
  let hidden = [];
  const hideFixed = (on) => {
    for (const [el, v, p] of hidden) el.style.setProperty("visibility", v, p);
    hidden = [];
    if (!on || !document.body) return 0;
    const area = window.innerWidth * window.innerHeight;
    for (const el of document.body.querySelectorAll("*")) {
      let cs;
      try { cs = getComputedStyle(el); } catch (e) { continue; }
      if (cs.position !== "fixed" || cs.visibility === "hidden") continue;
      const r = el.getBoundingClientRect();
      if (r.top > window.innerHeight * 0.1 || r.bottom <= 0 || r.width * r.height >= area * 0.4) continue;
      hidden.push([el, el.style.getPropertyValue("visibility"), el.style.getPropertyPriority("visibility")]);
      el.style.setProperty("visibility", "hidden", "important");
    }
    return hidden.length;
  };

  // ---------- names ----------

  const idUnique = (id) => {
    try { return document.querySelectorAll("#" + CSS.escape(id)).length === 1; } catch (e) { return false; }
  };
  const plainID = (id) => /^[A-Za-z][\w-]{0,63}$/.test(id);
  // selectorPath is a CSS selector path to el, unique in the page: from the nearest element with an id of
  // its own (section#pricing > h2), else from the page's top (main > section:nth-of-type(2) > h2). A section
  // view keeps it in the rig, for Chrome to find its part of the page by.
  const selectorPath = (el) => {
    const parts = [];
    for (let e = el; e && e.nodeType === 1 && e !== document.body && e !== document.documentElement; e = e.parentElement) {
      const tag = e.localName;
      if (e.id && plainID(e.id) && idUnique(e.id)) {
        parts.unshift(tag + "#" + e.id);
        break;
      }
      const p = e.parentElement;
      const same = p ? [...p.children].filter((c) => c.localName === tag) : [e];
      parts.unshift(same.length > 1 ? tag + ":nth-of-type(" + (same.indexOf(e) + 1) + ")" : tag);
    }
    let name = parts.join(" > ");
    if (!name) return el.localName;
    const one = (sel) => {
      try { const all = document.querySelectorAll(sel); return all.length === 1 && all[0] === el; } catch (e) { return false; }
    };
    if (!one(name) && !parts[0].includes("#")) {
      if (one("body > " + name)) name = "body > " + name;
    }
    return name;
  };

  // Names: a landmark's name is what it's known by from round to round (comparing and settling go by it).
  // It's the path selectorPath takes, but a step that has to be told apart from others of its kind under
  // one parent (those without an id: one with an id is known by it) is named by what it says, its heading's
  // words or its own, rather than by its place among them: a card added in front of the others, or the
  // cards put in another order, renames none of them ("section#features > div > article(Numbers you trust)
  // > h3", where its place would say article:nth-of-type(3)). A step with no other to be told from is its
  // tag alone, so a hero section among sections with ids keeps its name whatever its heading says. A step
  // with nothing to tell it by is named by its place; one whose words another of its kind has too, by its
  // place among those ("(Learn more, 2)"). The words are its text as written (not as a style shows it, so a
  // style that turns a heading to capitals renames nothing), its first six words, cut to 40 characters, with
  // what would read as a step of the path left out. A name like this isn't a selector: section views keep
  // selectorPath's.
  const headings = "h1,h2,h3,h4,h5,h6";
  const ownText = new Set(["h1", "h2", "h3", "h4", "h5", "h6", "button", "a", "summary", "label", "legend", "option", "li", "dt", "dd",
    "th", "td", "p", "span", "strong", "em", "b", "figcaption", "caption"]);
  const fileName = (src) => String(src || "").split(/[?#]/)[0].split("/").pop();
  const labelWords = (t) => first(fold(t).replace(/[()>"#:,\[\]]/g, " ").split(" ").filter(Boolean).slice(0, 6).join(" "), 40).trim();
  // firstText is the first piece of text in el with a letter or a digit in it (not a script's or a style's).
  const firstText = (el) => {
    const w = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    for (let t = w.nextNode(); t; t = w.nextNode()) {
      if (/[\p{L}\p{N}]/u.test(t.nodeValue) && !(t.parentElement && t.parentElement.closest("script,style,noscript,template"))) return t.nodeValue;
    }
    return "";
  };
  const anchored = (e) => !!(e.id && plainID(e.id) && idUnique(e.id));
  const namer = () => {
    const labels = new Map();
    const labelOf = (el) => {
      if (labels.has(el)) return labels.get(el);
      const tag = el.localName;
      const attr = (n) => el.getAttribute(n) || "";
      let t = "";
      try {
        if (ownText.has(tag)) t = el.textContent;
        else if (tag === "img") t = attr("alt") || fileName(attr("src"));
        else if (tag === "input" || tag === "select" || tag === "textarea") t = attr("name") || attr("placeholder") || attr("aria-label") || attr("type");
        else if (tag === "video" || tag === "audio" || tag === "iframe" || tag === "canvas" || tag === "object" || tag === "embed")
          t = attr("aria-label") || attr("title") || fileName(attr("src") || attr("data"));
        else if (tag === "svg") {
          const ti = el.querySelector("title");
          t = attr("aria-label") || (ti ? ti.textContent : "");
        } else {
          const h = el.querySelector(headings);
          const cap = el.querySelector("figcaption,legend,summary,caption");
          const tell = el.querySelector("button,label,dt,strong,b,a,img[alt]");
          t = (h && fold(h.textContent)) || attr("aria-label") || (cap && fold(cap.textContent)) ||
            (tell && fold(tell.localName === "img" ? tell.getAttribute("alt") : tell.textContent)) || firstText(el);
        }
      } catch (e) {}
      const l = labelWords(t || "");
      labels.set(el, l);
      return l;
    };
    // step is e's step in a path: its tag alone when no other of its kind under its parent goes without an
    // id of its own (one with an id is always known by it), else with its words, else with its place.
    const step = (e, tag) => {
      const p = e.parentElement;
      const kind = p ? [...p.children].filter((c) => c.localName === tag) : [e];
      const same = kind.filter((c) => c === e || !anchored(c));
      if (same.length < 2) return tag;
      const mine = labelOf(e);
      if (!mine) return tag + ":nth-of-type(" + (kind.indexOf(e) + 1) + ")";
      const twins = same.filter((c) => labelOf(c) === mine);
      return twins.length === 1 ? tag + "(" + mine + ")" : tag + "(" + mine + ", " + (twins.indexOf(e) + 1) + ")";
    };
    return (el) => {
      const parts = [];
      for (let e = el; e && e.nodeType === 1 && e !== document.body && e !== document.documentElement; e = e.parentElement) {
        const tag = e.localName;
        if (anchored(e)) {
          parts.unshift(tag + "#" + e.id);
          break;
        }
        parts.unshift(step(e, tag));
      }
      return parts.join(" > ") || el.localName;
    };
  };

  // ---------- colours and words ----------

  const paint = (() => {
    let ctx = null;
    const seen = new Map();
    return (css) => {
      if (seen.has(css)) return seen.get(css);
      let out = [0, 0, 0, 0];
      try {
        if (!ctx) ctx = new OffscreenCanvas(1, 1).getContext("2d", { willReadFrequently: true });
        ctx.clearRect(0, 0, 1, 1);
        ctx.fillStyle = "#000";
        ctx.fillStyle = css;
        ctx.fillRect(0, 0, 1, 1);
        out = [...ctx.getImageData(0, 0, 1, 1).data];
      } catch (e) {}
      seen.set(css, out);
      return out;
    };
  })();
  const hex = (c) => "#" + c.slice(0, 3).map((x) => x.toString(16).padStart(2, "0")).join("");
  // asGiven is a colour as a landmark's own style gives it: "#rrggbb", "#rrggbbaa" partly see-through, "none"
  // wholly. A background that changed behind a landmark changes what shows (its backdrop, and a see-through
  // text's colour over it) but not these.
  const asGiven = (c) => (c[3] === 0 ? "none" : c[3] === 255 ? hex(c) : hex(c) + c[3].toString(16).padStart(2, "0"));
  const over = (top, under) => { // top (rgba, alpha 0-255) over an opaque colour
    const a = top[3] / 255;
    return [0, 1, 2].map((i) => Math.round(top[i] * a + under[i] * (1 - a)));
  };
  // backdrop is the colour behind el: the backgrounds up the tree laid over each other, down to the
  // first one that isn't see-through (the page's white when none is).
  const backdrop = (el) => {
    const layers = [];
    for (let e = el; e && e.nodeType === 1; e = e.parentElement) {
      let c;
      try { c = paint(getComputedStyle(e).backgroundColor); } catch (e2) { continue; }
      if (c[3] === 0) continue;
      layers.push(c);
      if (c[3] === 255) break;
    }
    let base = [255, 255, 255];
    for (let i = layers.length - 1; i >= 0; i--) base = layers[i][3] === 255 ? layers[i].slice(0, 3) : over(layers[i], base);
    return base;
  };
  const fold = (t) => String(t || "").replace(/\s+/g, " ").trim();
  const first = (t, n) => Array.from(t).slice(0, n).join("");
  // hash is a 64-bit hash of a text, as 16 hex digits.
  const hash = (t) => {
    let h1 = 0xdeadbeef, h2 = 0x41c6ce57;
    for (let i = 0; i < t.length; i++) {
      const c = t.charCodeAt(i);
      h1 = Math.imul(h1 ^ c, 2654435761);
      h2 = Math.imul(h2 ^ c, 1597334677);
    }
    h1 = Math.imul(h1 ^ (h1 >>> 16), 2246822507) ^ Math.imul(h2 ^ (h2 >>> 13), 3266489909);
    h2 = Math.imul(h2 ^ (h2 >>> 16), 2246822507) ^ Math.imul(h1 ^ (h1 >>> 13), 3266489909);
    return (h2 >>> 0).toString(16).padStart(8, "0") + (h1 >>> 0).toString(16).padStart(8, "0");
  };
  const fontOf = (cs) => {
    const fam = (cs.fontFamily || "").split(",")[0].trim().replace(/^["']|["']$/g, "");
    let f = (fam || "serif") + " " + cs.fontSize + " " + cs.fontWeight;
    if (cs.fontStyle && cs.fontStyle !== "normal") f += " " + cs.fontStyle.split(" ")[0];
    return f;
  };
  // wordsOf is what a landmark says: a picture's alt, a field's value or placeholder, an svg's title,
  // else its text as shown.
  const wordsOf = (el) => {
    switch (el.localName) {
      case "img": return el.getAttribute("alt") || "";
      case "input":
        if (el.type === "checkbox" || el.type === "radio") return el.checked ? "checked" : "";
        if (el.type === "password") return el.getAttribute("placeholder") || ""; // never what's typed in it
        return el.value || el.getAttribute("placeholder") || "";
      case "textarea": return el.value || el.getAttribute("placeholder") || "";
      case "select": return el.selectedOptions && el.selectedOptions[0] ? el.selectedOptions[0].text : "";
      case "svg": {
        const t = el.querySelector("title");
        return el.getAttribute("aria-label") || (t ? t.textContent : "");
      }
    }
    return el.innerText || el.textContent || "";
  };

  // ---------- landmarks ----------

  const landmarkSel = "h1,h2,h3,h4,h5,h6,header,nav,main,section,article,aside,footer,button,a,img,picture,svg,canvas,video,form,input,select,textarea,[id]";
  const notShown = new Set(["html", "head", "body", "script", "style", "template", "noscript", "link", "meta", "title", "base"]);
  const buttonish = (a) => {
    if (a.getAttribute("role") === "button") return true;
    let cs;
    try { cs = getComputedStyle(a); } catch (e) { return false; }
    const r = a.getBoundingClientRect();
    if (r.height < 18 || r.height > 140 || r.width > 640) return false;
    const filled = paint(cs.backgroundColor)[3] > 0 || (cs.backgroundImage && cs.backgroundImage !== "none");
    const edged = parseFloat(cs.borderTopWidth) > 0 && cs.borderTopStyle !== "none" && paint(cs.borderTopColor)[3] > 0;
    const padded = parseFloat(cs.paddingLeft) >= 8 && parseFloat(cs.paddingTop) >= 3;
    const named = /(^|[\s_-])(btn|button|cta)([\s_-]|$)/i.test(typeof a.className === "string" ? a.className : "");
    return padded && (filled || edged || named);
  };
  const isLandmark = (el) => {
    const tag = el.localName;
    if (notShown.has(tag)) return false;
    if (tag !== "svg" && el.closest("svg")) return false; // a shape inside a drawing
    if (tag === "input" && el.type === "hidden") return false;
    if (el.id) return true;
    if (tag === "a") return buttonish(el);
    if (tag === "svg") {
      if (el.parentElement && el.parentElement.closest("a,button,svg,label")) return false;
      const r = el.getBoundingClientRect();
      return Math.min(r.width, r.height) >= 40; // a drawing, not an icon
    }
    return true;
  };
  // shown: it shows now. present: it's laid out and not hidden, though it may be see-through for now (a
  // section that fades in as it's scrolled to).
  const shown = (el) => {
    const r = el.getBoundingClientRect();
    if (r.width <= 0 || r.height <= 0) return false;
    try { return el.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true }); } catch (e) { return true; }
  };
  const present = (el) => {
    const r = el.getBoundingClientRect();
    if (r.width <= 0 || r.height <= 0) return false;
    try { return el.checkVisibility({ checkVisibilityCSS: true }); } catch (e) { return true; }
  };
  const pageBox = (el) => {
    const r = el.getBoundingClientRect();
    const x = window.scrollX, y = window.scrollY;
    const x0 = Math.round(r.left + x), y0 = Math.round(r.top + y);
    return [x0, y0, Math.round(r.right + x) - x0, Math.round(r.bottom + y) - y0];
  };
  // ownWords is the text of each landmark that isn't inside another landmark in it: a heading's words
  // change the heading, not every section around it.
  const ownWords = (set) => {
    const out = new Map();
    const root = document.body || document.documentElement;
    if (!root) return out;
    const vis = new Map();
    const visible = (e) => {
      if (!vis.has(e)) {
        let v = true;
        try { v = e.checkVisibility({ checkVisibilityCSS: true }); } catch (x) {}
        vis.set(e, v);
      }
      return vis.get(e);
    };
    const w = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    for (let t = w.nextNode(); t; t = w.nextNode()) {
      const p = t.parentElement;
      if (!p || !t.nodeValue.trim() || p.closest("script,style,noscript,template")) continue;
      if (!visible(p)) continue;
      let e = p;
      while (e && !set.has(e)) e = e.parentElement;
      if (!e) continue;
      out.set(e, (out.get(e) || "") + " " + t.nodeValue);
    }
    return out;
  };
  // landmarks measures the page's landmarks, at most `most` of them (the biggest when there are more),
  // in the page's order; with sections (selectors), also each section's box and which landmarks are
  // inside it.
  const landmarks = (o) => {
    o = o || {};
    const most = o.most || 300;
    const all = [];
    let i = 0;
    for (const el of document.querySelectorAll(landmarkSel)) {
      if (!isLandmark(el)) continue;
      const box = pageBox(el);
      all.push({ el, i: i++, box, area: shown(el) ? box[2] * box[3] : 0, laid: present(el) });
    }
    let kept = all;
    if (all.length > most) {
      kept = [...all].sort((a, b) => b.area - a.area || a.i - b.i).slice(0, most).sort((a, b) => a.i - b.i);
    }
    const set = new Map(kept.map((k) => [k.el, k]));
    const own = ownWords(set);
    const names = new Map();
    const nameOf = namer();
    for (const k of kept) names.set(k.el, nameOf(k.el));
    const parts = kept.map((k) => {
      const el = k.el;
      let cs;
      try { cs = getComputedStyle(el); } catch (e) {}
      const bg = backdrop(el);
      let color = "", ownColor = "", ownBg = "";
      if (cs) {
        const c = paint(cs.color);
        color = hex(c[3] === 255 ? c : over(c, bg).concat([255]));
        ownColor = asGiven(c);
        ownBg = asGiven(paint(cs.backgroundColor));
      }
      let parent = "";
      for (let e = el.parentElement; e; e = e.parentElement) {
        if (set.has(e)) { parent = names.get(e); break; }
      }
      const words = fold(wordsOf(el));
      const mine = el.localName === "img" || el.localName === "input" || el.localName === "textarea" || el.localName === "select" || el.localName === "svg"
        ? words : fold(own.get(el) || "");
      return {
        name: names.get(el), tag: el.localName, parent, box: k.box, shown: k.area > 0, present: k.laid,
        text: first(words, 60), hash: hash(mine), font: cs ? fontOf(cs) : "", color, bg: hex(bg), own_color: ownColor, own_bg: ownBg,
      };
    });
    const sections = (o.sections || []).map((sel) => {
      let list;
      try { list = document.querySelectorAll(sel); } catch (e) { return { bad: String((e && e.message) || e) }; }
      const el = list[0];
      if (!el) return { count: 0 };
      const inside = kept.filter((k) => k.el !== el && el.contains(k.el)).map((k) => names.get(k.el));
      return { count: list.length, shown: present(el), box: pageBox(el), name: names.get(el) || nameOf(el), inside };
    });
    return { parts, sections, metrics: metrics() };
  };

  // ---------- the page's main sections ----------

  const sections = (o) => {
    const most = (o && o.most) || 6;
    const vw = window.innerWidth;
    const pageH = Math.max(1, scroller().scrollHeight);
    const big = (el) => {
      if (!present(el)) return false;
      const r = el.getBoundingClientRect();
      return r.height >= 40 && r.width >= vw / 3;
    };
    const blocks = "header,nav,section,footer";
    const apart = "article,aside,form,dialog,template";
    let c = [...document.querySelectorAll(blocks)].filter((el) => !(el.parentElement && el.parentElement.closest(blocks + "," + apart)) && big(el));
    for (const m of document.querySelectorAll("main")) {
      if (!c.some((x) => m.contains(x)) && !(m.parentElement && m.parentElement.closest(blocks)) && big(m)) c.push(m);
    }
    if (!c.length && document.body) {
      let box = document.body;
      for (let k = 0; k < 8; k++) {
        const kids = [...box.children].filter(big);
        if (kids.length === 1 && kids[0].getBoundingClientRect().height >= box.getBoundingClientRect().height * 0.8) box = kids[0];
        else break;
      }
      c = [...box.children].filter(big);
    }
    // One block that's nearly the whole page says nothing the full view doesn't: its parts instead.
    c = c.flatMap((el) => {
      if (el.getBoundingClientRect().height < pageH * 0.8) return [el];
      const kids = [...el.children].filter(big);
      return kids.length >= 2 ? kids : [el];
    });
    c = [...new Set(c)].sort((a, b) => (a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING ? -1 : 1));
    if (c.length > most) {
      const area = (el) => { const r = el.getBoundingClientRect(); return r.width * r.height; };
      const keep = new Set([...c].sort((a, b) => area(b) - area(a)).slice(0, most));
      c = c.filter((el) => keep.has(el));
    }
    return c.map((el) => ({ sel: selectorPath(el), tag: el.localName, box: pageBox(el) }));
  };

  // check says what each selector finds (for the views a person gave).
  const check = (sels) => sels.map((sel) => {
    let list;
    try { list = document.querySelectorAll(sel); } catch (e) { return { bad: String((e && e.message) || e) }; }
    return { count: list.length, shown: list.length > 0 && present(list[0]) };
  });
  const ids = () => [...new Set([...document.querySelectorAll("[id]")].map((x) => x.id).filter(Boolean))].slice(0, 30);

  Object.defineProperty(window, "__vmc", {
    value: Object.freeze({ frame, frames, settle, freeze, again, waiting, metrics, scrollTo, hideFixed, landmarks, sections, check, ids }),
  });
})
