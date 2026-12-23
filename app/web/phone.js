"use strict";

/* Chimera on a phone (phone.go). What changes when this page is opened from a phone on the
   Wi-Fi rather than on the Mac itself; the chat filling the screen down to the keyboard on a
   phone or a narrow window; and Settings → Your phone, where the Mac pairs phones and a
   phone can forget itself. Loaded after app.js, whose globals (view, S, $, api…) it uses. */

const PHONE = (() => {
  const h = location.hostname;
  const ua = navigator.userAgent;
  return {
    // opened from another device: through the phone listener, not this computer's own page
    remote: !(h === "127.0.0.1" || h === "localhost" || h === "[::1]" || h === "::1"),
    ios: /iP(hone|ad|od)/.test(ua) || (navigator.maxTouchPoints > 1 && /Macintosh/.test(ua)),
  };
})();
const phoneTouch = () => { try { return matchMedia("(pointer: coarse)").matches; } catch { return false; } };
document.documentElement.classList.toggle("remote", PHONE.remote);
document.documentElement.classList.toggle("touch", phoneTouch());

// iOS zooms into a box under 16 px when it's tapped; maximum-scale stops that, and iOS
// still lets you zoom with two fingers.
if (PHONE.ios) {
  const m = $('meta[name="viewport"]');
  if (m && !/maximum-scale/.test(m.content)) m.content += ", maximum-scale=1";
}

// ---------- the chat fills the screen ----------
// On a phone (or a window narrower than 900 px) the chat is the screen: the messages scroll
// between the header and the message box, which stays just above the keyboard. The page is
// pinned to the window's edges (phone.css), so a fold, a turn or a page going full screen
// resizes it with the window. Only while you type does it follow the visible part's size and
// place (--vv-h, --vv-top): the keyboard shrinks that, not the page. An iPhone can report the
// visible part late or from the screen before when it changes, so those are only taken while
// a box you type in has the focus, kept inside the window, and read again as a change settles.
const phoneNarrow = (() => { try { return matchMedia("(max-width: 900px)"); } catch { return null; } })();
const phoneTyping = () => {
  const a = document.activeElement;
  return !!a && (a.tagName === "TEXTAREA" || a.isContentEditable || (a.tagName === "INPUT" && !/^(checkbox|radio|range|button|submit|reset|file|color|image|hidden)$/i.test(a.type)));
};
function phoneFit() {
  const vv = window.visualViewport, root = document.documentElement, st = root.style, full = root.clientHeight || innerHeight;
  const kb = !!vv && Math.abs(vv.scale - 1) < 0.01 && phoneTyping() && vv.height > 120 && vv.height < full - 120;
  if (kb) {
    const h = Math.round(Math.min(vv.height, full));
    st.setProperty("--vv-h", `${h}px`);
    st.setProperty("--vv-top", `${Math.round(Math.min(Math.max(0, vv.offsetTop), full - h))}px`);
  } else {
    st.removeProperty("--vv-h");
    st.removeProperty("--vv-top");
  }
  root.classList.toggle("kb-open", kb);
}
let phoneFitTimers = [];
function phoneFitSoon() {
  phoneFit();
  phoneFitTimers.forEach(clearTimeout);
  phoneFitTimers = [90, 300, 700, 1500].map((ms) => setTimeout(() => { phoneFit(); phoneStrip(); if (ms >= 700) pfSweep(); }, ms));
}
function phoneShell() {
  const on = view === "chat" && (!!(phoneNarrow && phoneNarrow.matches) || phoneTouch());
  document.documentElement.classList.toggle("shell", on);
  phoneFit();
}
// A narrow header's sections are one button: the one you're on, with a menu of them all.
const modePick = (() => {
  const nav = $(".modes");
  if (!nav) return null;
  const b = document.createElement("button");
  b.type = "button"; b.className = "mode-pick";
  b.setAttribute("aria-haspopup", "menu"); b.setAttribute("aria-expanded", "false");
  b.innerHTML = `<span></span>${CHEVRON}`;
  nav.after(b);
  b.addEventListener("pointerdown", () => { b._wasOpen = !!$("#menu"); }, true); // a tap that closes the menu doesn't open it again
  b.addEventListener("click", (e) => {
    e.stopPropagation();
    const was = b._wasOpen || !!$("#menu");
    b._wasOpen = false;
    closeMenu();
    if (was) { b.setAttribute("aria-expanded", "false"); return; }
    openMenu(b, $$(".mode").map((m) => mi(m.textContent.trim(), () => setView(m.dataset.view), { on: m.dataset.view === view })));
    const menu = $("#menu");
    if (menu) { // under the button, from its left
      const r = b.getBoundingClientRect();
      menu.style.left = `${Math.max(8, Math.min(innerWidth - menu.offsetWidth - 8, r.left))}px`;
      b.setAttribute("aria-expanded", "true");
      new MutationObserver((_, o) => { if (!menu.isConnected) { b.setAttribute("aria-expanded", "false"); o.disconnect(); } }).observe(document.body, { childList: true });
    }
  });
  return b;
})();
function modePickSync() {
  if (!modePick) return;
  const m = $(`.mode[data-view="${view}"]`);
  $("span", modePick).textContent = m ? m.textContent.trim() : "Sections";
  modePick.title = "Sections: Network, Models, Chat, Library, Activity, Settings";
}
// The message box's hint is one line on a narrow screen: the long one is set again when the
// width changes (folding a Duo from its inner screen to its outer).
function phoneHint() {
  const p = $("#prompt");
  if (p && /^Message (the pool|this computer)/.test(p.placeholder)) p.placeholder = idlePlaceholder();
}
{
  const before = setView;
  setView = function (v) { before(v); phoneShell(); modePickSync(); };
}
try { if (phoneNarrow) phoneNarrow.addEventListener("change", phoneShell); } catch { /* old browser */ }
if (window.visualViewport) {
  visualViewport.addEventListener("resize", phoneFit);
  visualViewport.addEventListener("scroll", phoneFit);
}
addEventListener("resize", () => { phoneFitSoon(); phoneStrip(); phoneHint(); });
addEventListener("orientationchange", phoneFitSoon);
addEventListener("pageshow", phoneFitSoon);
document.addEventListener("visibilitychange", () => { if (!document.hidden) phoneFitSoon(); });
document.addEventListener("focusin", phoneFitSoon);
document.addEventListener("focusout", phoneFitSoon);
try { if (navigator.devicePosture) navigator.devicePosture.addEventListener("change", phoneFitSoon); } catch { /* not there */ }

// ---------- the Duo's outer screen: the strip beside the page ----------
// The outer screen keeps a strip down its trailing edge for the phone's own status and camera,
// outside the page: the page is narrower than the screen across (382 of 466 upright, 594 of 678
// on its side), while the inner screen is wider than that. On it (html.side-strip) the page's
// edge is one colour, the chat's, which is also the colour the page asks the phone to use
// (theme-color); in full screen a page asks for black.
const phoneThemeMeta = $('meta[name="theme-color"]');
function phoneTheme() {
  if (!phoneThemeMeta) return;
  const root = document.documentElement;
  phoneThemeMeta.content = $(".preview.pseudo-full.immersive") ? "#000000" : root.classList.contains("side-strip") ? "#1e2124" : "#1b1e21";
}
function phoneStrip() {
  const sw = screen.width || 0, sh = screen.height || 0, upright = innerHeight >= innerWidth;
  const across = upright ? Math.min(sw, sh) : Math.max(sw, sh), along = upright ? Math.max(sw, sh) : Math.min(sw, sh);
  const strip = across - innerWidth;
  document.documentElement.classList.toggle("side-strip", phoneTouch() && strip >= 24 && strip <= 200 && Math.abs(along - innerHeight) < 140);
  phoneTheme();
}
// A phone opens on the chat the first time.
if (PHONE.remote) {
  let saved = null;
  try { saved = localStorage.getItem("chimera.view"); } catch { /* private mode */ }
  if (!saved) setView("chat");
}
phoneShell();
modePickSync();
phoneStrip();
phoneHint();

// On a phone the keyboard's return key makes a new line: Send sends (on the Mac, Enter sends).
$("#prompt").addEventListener("keydown", (e) => {
  if (e.key !== "Enter" || e.shiftKey || e.isComposing || e.defaultPrevented) return;
  try { if (!matchMedia("(pointer: coarse) and (hover: none)").matches) return; } catch { return; }
  e.stopImmediatePropagation();
}, true);

// ---------- a phone that can't reach Chimera, or isn't paired any more ----------
if (PHONE.remote) {
  const gone = $("#gone");
  if (gone) {
    const t = $(".dialog-title", gone), p = $("p", gone);
    if (t) t.textContent = "Can't reach Chimera";
    if (p) p.textContent = "Is Chimera open on your Mac, and is this phone on the same Wi-Fi? This page connects again by itself.";
    new MutationObserver(async () => {
      if (gone.hidden) return;
      try {
        const me = await (await fetch("/api/phone/me", { cache: "no-store" })).json();
        if (me && me.paired === false) location.replace("/pair");
      } catch { /* not reachable: the note says so */ }
    }).observe(gone, { attributes: true, attributeFilter: ["hidden"] });
  }
}

// ---------- the sizes this phone shows Chimera at ----------
// A paired phone tells the Mac the sizes its page is seen at (and the fold, when Safari says
// where it is), so the Duo skills can be checked against a real phone's screens: Settings →
// Your phone lists them. Sent when the size settles, not while the keyboard is up.
let phoneSent = "", phoneSizeTimer = 0;
function phoneScreen() {
  const segs = (window.viewport && window.viewport.segments) || null;
  let s = "";
  if (segs && segs.length > 1 && segs.length <= 4) {
    const side = Math.abs(segs[0].top - segs[1].top) < 1;
    s = Array.from(segs, (r) => `${Math.round(r.width)}x${Math.round(r.height)}`).join(side ? "+" : "/");
  }
  const posture = (navigator.devicePosture && navigator.devicePosture.type) || "";
  let app = false;
  try { app = matchMedia("(display-mode: standalone)").matches || navigator.standalone === true; } catch {}
  const e = pfInsets();
  return { w: Math.round(innerWidth), h: Math.round(innerHeight), sw: screen.width, sh: screen.height,
    dpr: Math.round(devicePixelRatio * 100) / 100, segs: s, posture: posture === "folded" || posture === "continuous" ? posture : "", app,
    edges: e.t || e.r || e.b || e.l ? [e.t, e.r, e.b, e.l].map((v) => Math.min(999, v)).join(",") : "" };
}
function phoneReportSize() {
  if (!PHONE.remote || document.hidden || document.documentElement.classList.contains("kb-open")) return;
  const body = JSON.stringify(phoneScreen());
  if (body === phoneSent) return;
  phoneSent = body;
  fetch("/api/phone/me", { method: "POST", headers: { "X-Chimera": "1", "Content-Type": "application/json" }, body }).catch(() => { phoneSent = ""; });
}
function phoneSizeSoon() {
  clearTimeout(phoneSizeTimer);
  phoneSizeTimer = setTimeout(phoneReportSize, 1200);
}
if (PHONE.remote) {
  addEventListener("resize", phoneSizeSoon);
  addEventListener("orientationchange", phoneSizeSoon);
  document.addEventListener("visibilitychange", phoneSizeSoon);
  try { if (navigator.devicePosture) navigator.devicePosture.addEventListener("change", phoneSizeSoon); } catch {}
  phoneSizeSoon();
}

// ---------- a reply being written while the phone slept ----------
// iOS stops a page's connections while it's in the background (the screen off, another app),
// and Safari may keep a dead one open. Back on the page, a chat whose reply was still being
// written is opened again, which follows the reply where it is now or shows it done.
let phoneHiddenAt = 0;
document.addEventListener("visibilitychange", () => {
  if (!PHONE.remote && !phoneTouch()) return;
  if (document.hidden) { phoneHiddenAt = Date.now(); return; }
  const away = phoneHiddenAt ? Date.now() - phoneHiddenAt : 0;
  phoneHiddenAt = 0;
  if (away < 3000 || view !== "chat" || !chat.current) return;
  const last = $$(".msg.assistant", $("#messages")).pop();
  if (chat.busy || (last && last._m && last._m.status === "pending")) openSession(chat.current);
});

// ---------- full screen on a phone: the page gets the whole screen ----------
// An iPhone has no full screen for a part of a page, so a preview covers the window instead
// (pseudoFull in app.js). On a touch screen its page gets all of it, to the edges: Chimera's
// bar lies over the top and slides away after a moment, leaving a small handle that brings it
// back. The page is told how far its frame reaches into the edges the phone keeps (its home
// bar), and a game played with keys gets thumb controls.
{
  const before = pseudoFull;
  pseudoFull = function (p, on) { before(p, on); if (p && p.classList.contains("preview")) pfImmersive(p, on); };
}
function pfImmersive(p, on) {
  clearTimeout(p._barT);
  if (!on || !phoneTouch()) {
    p.classList.remove("immersive", "bar-away", "grab-held");
    pfPadShow(p, false);
    requestAnimationFrame(pfTellSafe);
    phoneTheme();
    pfLookAgain(); // the pages paused meanwhile that are near the screen run again
    return;
  }
  p.classList.add("immersive");
  pfWake($(":scope > iframe", p));
  for (const f of $$(".preview > iframe")) if (!p.contains(f)) pfPark(f); // the page in full screen has the phone to itself
  phoneTheme();
  if (!$(".pf-grab", p)) {
    const g = document.createElement("button");
    g.type = "button"; g.className = "pf-grab"; g.title = "Chimera's buttons";
    g.setAttribute("aria-label", "Show Chimera's buttons: exit full screen, reload");
    p.appendChild(g);
  }
  pfBarFor(p, 2600);
  requestAnimationFrame(pfTellSafe);
  setTimeout(() => { if (p.classList.contains("immersive")) pfAsk(p); }, 400); // asked once the page has fitted itself to the whole screen: before, its canvas can read as small
  pfPadSync(p);
}
function pfBarFor(p, ms) {
  if (!p) return;
  p.classList.remove("bar-away");
  clearTimeout(p._barT);
  p._barT = setTimeout(() => { if (p.classList.contains("immersive")) p.classList.add("bar-away"); }, ms);
}
document.addEventListener("click", (e) => {
  const g = e.target.closest(".pf-grab");
  if (g) { e.preventDefault(); pfBarFor(g.closest(".preview"), 4500); return; }
  const t = e.target.closest("[data-pf-pad]");
  if (t) { const p = t.closest(".preview"); p._padOff = !p._padOff; pfPadSync(p); pfBarFor(p, 2500); }
});
document.addEventListener("pointerdown", (e) => {
  const bar = e.target.closest(".preview.immersive > .preview-bar");
  if (bar) pfBarFor(bar.parentElement, 4500);
}, true);
// The handle also answers a touch's end: a tap at the top of the screen often drifts a little,
// which stops its click. It's held there a moment after (grab-held), so the tap's own click
// lands on it rather than on the bar sliding in or the game under it.
document.addEventListener("pointerup", (e) => {
  const g = e.target.closest && e.target.closest(".pf-grab"), p = g && g.closest(".preview.immersive");
  if (!p) return;
  pfBarFor(p, 4500);
  p.classList.add("grab-held");
  clearTimeout(p._holdT);
  p._holdT = setTimeout(() => p.classList.remove("grab-held"), 450);
});

// ---------- pages in a chat on a phone: only those near the screen run ----------
// A page in a chat goes on running after it scrolls away, and a few games, each sized again at
// once when the phone folds or turns or a page goes full screen, can be more than a phone's
// memory holds: the page then goes blank. So on a touch screen a page more than two screens
// away from what's shown is paused (its frame emptied) and opens again from its start once it's
// within a screen; and while one page is full screen, the others are paused.
let pfNear = null, pfFar = null;
const pfWatched = new Set();
function pfPark(f) {
  if (!f || f.dataset.parked !== undefined || f.closest(".pseudo-full")) return;
  const p = f.parentElement;
  f.dataset.parked = f.getAttribute("src") || "";
  f.src = "about:blank";
  if (p) { p.classList.add("parked"); p.style.setProperty("--parked-top", `${f.offsetTop}px`); }
}
function pfWake(f) {
  if (!f || f.dataset.parked === undefined) return;
  const src = f.dataset.parked;
  f.removeAttribute("data-parked");
  if (f.parentElement) f.parentElement.classList.remove("parked");
  if (src) f.src = src;
}
// How far a page is from the chat's visible part, in heights of it (0: in sight). Measured when
// it's asked, so a page is paused only if it's far away now, whatever order the watchers spoke in.
function pfAway(f) {
  const box = $("#messages");
  if (!box) return 0;
  const r = box.getBoundingClientRect(), q = f.getBoundingClientRect(), h = Math.max(1, r.height);
  if (!q.height) return 0; // not laid out (its code shown instead): left as it is
  return q.top > r.bottom ? (q.top - r.bottom) / h : q.bottom < r.top ? (r.top - q.bottom) / h : 0;
}
function pfSweep() { // a paused page near the screen runs again; one far away is paused
  if ($(".pseudo-full")) return;
  for (const f of pfWatched) {
    if (!f.isConnected) continue;
    const d = pfAway(f);
    if (d <= 1) pfWake(f); else if (d > 2) pfPark(f);
  }
}
function pfWatch() {
  if (!phoneTouch() || typeof IntersectionObserver !== "function") return;
  const box = $("#messages");
  if (!box) return;
  if (!pfNear) {
    pfNear = new IntersectionObserver((es) => { for (const e of es) if (e.isIntersecting && !$(".pseudo-full")) pfWake(e.target); }, { root: box, rootMargin: "100% 0px" });
    pfFar = new IntersectionObserver((es) => { for (const e of es) if (!e.isIntersecting && pfAway(e.target) > 2) pfPark(e.target); }, { root: box, rootMargin: "200% 0px" });
    let t = 0;
    box.addEventListener("scroll", () => { clearTimeout(t); t = setTimeout(pfSweep, 250); }, { passive: true });
  }
  for (const f of [...pfWatched]) if (!f.isConnected) { pfNear.unobserve(f); pfFar.unobserve(f); pfWatched.delete(f); }
  for (const f of $$(".preview > iframe", box)) if (!pfWatched.has(f)) { pfWatched.add(f); pfNear.observe(f); pfFar.observe(f); }
  setTimeout(pfSweep, 400);
}
function pfLookAgain() { // out of full screen: the pages near the screen run again (the watchers don't speak for one that stayed near)
  setTimeout(pfSweep, 60);
  setTimeout(pfSweep, 600);
}
{
  const box = $("#messages");
  let t = 0;
  if (box) new MutationObserver(() => { clearTimeout(t); t = setTimeout(pfWatch, 150); }).observe(box, { childList: true, subtree: true });
}
document.addEventListener("click", (e) => { // a paused page that's in sight after all: a tap runs it
  const p = e.target.closest && e.target.closest(".preview.parked");
  if (p && !e.target.closest(".preview-bar")) pfWake($("iframe", p));
});
document.addEventListener("click", (e) => { // Reload on a paused page runs it again
  const t = e.target.closest && e.target.closest('[data-code-act="reload"]'), p = t && t.closest(".preview"), f = p && $("iframe", p);
  if (f && f.dataset.parked !== undefined) { e.stopImmediatePropagation(); pfWake(f); }
}, true);

// Where the phone keeps the screen's edges (its home bar, a notch, a camera): a preview's page
// is told how far into those its frame reaches, all of them in full screen and none in the
// chat, so the Duo skills' duo.js keeps its thumb pads out of them once (Safari gives a frame
// the window's own, which in a box that already keeps them is twice).
const pfProbe = (() => {
  const d = document.createElement("div");
  d.style.cssText = "position:fixed;left:0;top:0;width:0;height:0;visibility:hidden;pointer-events:none;padding:env(safe-area-inset-top) env(safe-area-inset-right) env(safe-area-inset-bottom) env(safe-area-inset-left)";
  document.body.appendChild(d);
  return d;
})();
function pfInsets() {
  const c = getComputedStyle(pfProbe), n = (k) => Math.max(0, Math.round(parseFloat(c[k]) || 0));
  return { t: n("paddingTop"), r: n("paddingRight"), b: n("paddingBottom"), l: n("paddingLeft") };
}
function pfTellSafe() {
  const s = pfInsets(), W = innerWidth, H = innerHeight;
  for (const f of $$(".preview iframe")) {
    let m = { type: "chimera-safe", t: 0, r: 0, b: 0, l: 0 };
    if (f.closest(".pseudo-full")) {
      const r = f.getBoundingClientRect();
      m = { type: "chimera-safe", t: Math.max(0, Math.round(s.t - r.top)), l: Math.max(0, Math.round(s.l - r.left)),
        b: Math.max(0, Math.round(r.bottom - (H - s.b))), r: Math.max(0, Math.round(r.right - (W - s.r))) };
    }
    try { f.contentWindow.postMessage(m, "*"); } catch { /* not loaded yet */ }
  }
}
document.addEventListener("load", (e) => { if (e.target.tagName === "IFRAME" && e.target.closest(".preview")) pfTellSafe(); }, true);
addEventListener("resize", () => requestAnimationFrame(pfTellSafe));
addEventListener("orientationchange", () => setTimeout(pfTellSafe, 300));

// ---------- thumb controls for a game played with keys ----------
// A page Chimera shows a phone carries a small script of Chimera's (phone_preview.go): it says
// whether the page listens for keys and draws on a big canvas, and turns the keys sent here
// into the page's own key events. In full screen such a game gets a stick (the arrow keys)
// and two buttons (Space and Enter), unless it brings its own thumb pads (the Duo skills).
addEventListener("message", (e) => {
  const m = e.data;
  if (!m || m.type !== "chimera-page") return;
  const f = $$(".preview iframe").find((x) => x.contentWindow === e.source);
  if (!f) return;
  const p = f.closest(".preview");
  p._page = { keys: !!m.keys, canvas: !!m.canvas, duo: !!m.duo };
  pfPadSync(p);
});
function pfAsk(p) { const f = $("iframe", p); try { f.contentWindow.postMessage({ type: "chimera-ask" }, "*"); } catch { /* not loaded yet */ } }
const pfWantsPad = (p) => !!(p._page && p._page.keys && p._page.canvas && !p._page.duo);
function pfPadSync(p) {
  const want = p.classList.contains("immersive") && pfWantsPad(p), bar = $(".preview-bar", p);
  let sw = $("[data-pf-pad]", p);
  if (want && !sw && bar) {
    sw = document.createElement("button");
    sw.type = "button"; sw.className = "btn small quiet"; sw.dataset.pfPad = "1";
    bar.appendChild(sw);
  }
  if (sw) { sw.hidden = !want; sw.textContent = p._padOff ? "Show thumb controls" : "Hide thumb controls"; }
  pfPadShow(p, want && !p._padOff);
}
const PF_KEYS = { left: ["ArrowLeft", "ArrowLeft", 37], right: ["ArrowRight", "ArrowRight", 39], up: ["ArrowUp", "ArrowUp", 38],
  down: ["ArrowDown", "ArrowDown", 40], Space: [" ", "Space", 32], Enter: ["Enter", "Enter", 13] };
function pfKey(p, name, down) {
  const f = $("iframe", p), [key, code, keyCode] = PF_KEYS[name];
  try { f.contentWindow.postMessage({ type: "chimera-key", key, code, keyCode, down }, "*"); } catch { /* gone */ }
}
function pfPadShow(p, on) {
  let pad = $(".tpad", p);
  if (!on) { if (pad) { pad._release(); pad.remove(); } return; }
  if (pad) return;
  pad = document.createElement("div");
  pad.className = "tpad";
  pad.innerHTML = `<div class="tpad-stick" role="group" aria-label="Arrow keys"><i></i></div>
<button type="button" class="tpad-b tpad-a" data-key="Space" aria-label="Space">Space</button>
<button type="button" class="tpad-b tpad-e" data-key="Enter" aria-label="Enter">Enter</button>`;
  p.appendChild(pad);
  pfWirePad(p, pad);
}
function pfWirePad(p, pad) {
  const zone = $(".tpad-stick", pad), ring = $("i", zone), held = new Set(), R = 46;
  let id = null, ox = 0, oy = 0;
  const set = (want) => {
    for (const k of [...held]) if (!want.has(k)) { held.delete(k); pfKey(p, k, false); }
    for (const k of want) if (!held.has(k)) { held.add(k); pfKey(p, k, true); }
  };
  const at = (e) => { const r = zone.getBoundingClientRect(); return [e.clientX - r.left, e.clientY - r.top]; };
  const put = (x, y, kx, ky) => { const st = ring.style; st.left = x + "px"; st.top = y + "px"; st.setProperty("--kx", kx + "px"); st.setProperty("--ky", ky + "px"); };
  zone.addEventListener("pointerdown", (e) => {
    if (id !== null) return;
    id = e.pointerId; [ox, oy] = at(e);
    try { zone.setPointerCapture(id); } catch { /* fine */ }
    zone.classList.add("on"); put(ox, oy, 0, 0);
    e.preventDefault();
  });
  zone.addEventListener("pointermove", (e) => {
    if (e.pointerId !== id) return;
    const [x, y] = at(e);
    let dx = x - ox, dy = y - oy, l = Math.hypot(dx, dy);
    if (l > R) { ox += dx * (1 - R / l); oy += dy * (1 - R / l); dx = x - ox; dy = y - oy; l = R; } // the stick follows a thumb that goes further
    put(ox, oy, dx, dy);
    const want = new Set();
    if (l > 14) { // eight ways: each arrow held within 67.5° of its own way
      const c = dx / l, s = dy / l;
      if (c > 0.38) want.add("right"); if (c < -0.38) want.add("left"); if (s > 0.38) want.add("down"); if (s < -0.38) want.add("up");
    }
    set(want);
  });
  const end = (e) => {
    if (e.pointerId !== id) return;
    id = null; set(new Set()); zone.classList.remove("on");
    ring.style.left = ring.style.top = ""; ring.style.setProperty("--kx", "0px"); ring.style.setProperty("--ky", "0px");
  };
  for (const t of ["pointerup", "pointercancel", "lostpointercapture"]) zone.addEventListener(t, end);
  for (const b of $$(".tpad-b", pad)) {
    const name = b.dataset.key;
    b.addEventListener("pointerdown", (e) => { try { b.setPointerCapture(e.pointerId); } catch { /* fine */ } if (!b.classList.contains("on")) { b.classList.add("on"); pfKey(p, name, true); } e.preventDefault(); });
    const up = () => { if (b.classList.contains("on")) { b.classList.remove("on"); pfKey(p, name, false); } };
    for (const t of ["pointerup", "pointercancel", "lostpointercapture"]) b.addEventListener(t, up);
    b.addEventListener("click", (e) => e.preventDefault());
  }
  pad._release = () => { id = null; set(new Set()); for (const b of $$(".tpad-b.on", pad)) { b.classList.remove("on"); pfKey(p, b.dataset.key, false); } };
}

// ---------- Settings → Your phone ----------
const phoneUI = { data: null, at: 0, busy: false, err: "", left: 0, leftAt: 0, addr: 0, me: null, drawn: "", timer: 0, pace: 0 };

function renderPhoneSettings() {
  const box = $("#settings-phone");
  if (!box) return;
  if (PHONE.remote) { renderThisPhone(box); return; }
  if (!phoneUI.busy && Date.now() - phoneUI.at > 3000) loadPhone();
  drawPhone(box);
}
async function loadPhone() {
  phoneUI.busy = true;
  try {
    phoneUI.data = await api("GET", "/api/phone");
    phoneUI.err = "";
    phoneUI.left = phoneUI.data.left || 0;
    phoneUI.leftAt = Date.now();
  } catch (e) { phoneUI.err = e.message; }
  phoneUI.busy = false;
  phoneUI.at = Date.now();
  drawPhone($("#settings-phone"));
}
function phoneLeft() {
  const left = Math.max(0, Math.round(phoneUI.left - (Date.now() - phoneUI.leftAt) / 1000));
  return { left, text: `${Math.floor(left / 60)}:${String(left % 60).padStart(2, "0")}` };
}
const phoneKind = { name: "Name", lan: "Address", tailscale: "Tailscale" };
function drawPhone(box) {
  if (!box) return;
  phoneWatch();
  const d = phoneUI.data;
  let html = `<h2 class="section-title">Your phone</h2>`;
  if (!d) {
    html += `<p class="fine">${phoneUI.err ? esc(phoneUI.err) : "Looking…"}</p>`;
    if (phoneUI.drawn !== html) { box.innerHTML = html; phoneUI.drawn = html; }
    return;
  }
  const waiting = d.on && d.listening && d.code && phoneLeft().left > 0;
  html += `<label class="row toggle"><span>Use Chimera from my phone</span><input type="checkbox" id="phone-on"${d.on ? " checked" : ""}></label>
<p class="fine">Your phone opens Chimera over your Wi-Fi: the same chats, models and engines, running on this computer and the others in your network. Only phones you pair here get in. It's plain http, so for your own Wi-Fi, not a café's.</p>`;
  if (d.on && d.error) html += `<p class="fine phone-warn">${esc(d.error)}</p>`;
  if (d.on && d.listening) {
    const addrs = d.addresses || [];
    if (phoneUI.addr >= addrs.length) phoneUI.addr = 0;
    const a = addrs[phoneUI.addr];
    if (waiting && a) {
      const code = `${d.code.slice(0, 3)} ${d.code.slice(3)}`;
      html += `<div class="phone-pair">
  <div class="phone-qr">${a.qr || ""}</div>
  <div class="phone-how">
    <p>Point your phone's camera at the code and open the link. Or open <b class="mono">${esc(a.url.replace(/^http:\/\//, ""))}</b> in Safari and type</p>
    <div class="phone-code mono" aria-label="The code">${esc(code)}</div>
    <p class="fine">Good for <span id="phone-left">${phoneLeft().text}</span> more${d.tries ? `, after ${plural(d.tries, "wrong try", "wrong tries")}` : ""}. <button type="button" class="btn small" data-phone="code">New code</button></p>
    ${addrs.length > 1 ? `<div class="seg phone-addrs" role="group" aria-label="Which address the code opens">${addrs.map((x, i) => `<button type="button" data-phone-addr="${i}" aria-pressed="${i === phoneUI.addr}" title="${esc(x.url)}">${esc(phoneKind[x.kind] || x.kind)}: ${esc(x.url.replace(/^http:\/\//, "").replace(/:\d+$/, ""))}</button>`).join("")}</div>
    <p class="fine">If the phone can't open ${esc(addrs[0].url.replace(/^http:\/\//, "").replace(/:\d+$/, ""))}, pick an address.</p>` : ""}
  </div>
</div>`;
    } else {
      html += `<div class="btn-row"><button type="button" class="btn" data-phone="code">Pair a phone</button><span class="fine">Shows a code to scan or type, good for 10 minutes.</span></div>`;
    }
    const devs = d.devices || [];
    html += `<h3 class="small-head phone-head">${devs.length ? "Paired" : "No phones paired yet"}</h3>`;
    if (devs.length) {
      html += `<div class="phone-devs">${devs.map((x) => `<div class="phone-dev"><div class="grow"><b>${esc(x.name)}</b><span class="fine">Paired ${esc(ago(x.paired))}${x.seen ? `, last here ${esc(ago(x.seen))}` : ""}${x.addr ? ` from ${esc(x.addr)}` : ""}</span>${phoneScreensLine(x.screens)}</div><button type="button" class="btn small danger" data-phone-remove="${esc(x.id)}" data-phone-name="${esc(x.name)}">Remove</button></div>`).join("")}</div>`;
    }
    html += `<p class="fine">On the phone, Safari's Share button → Add to Home Screen keeps Chimera there as an app with the whole screen. It pairs once more with a new code from here: the Home Screen app keeps its own cookies apart from Safari's.</p>`;
    if (addrs.length) html += `<p class="fine mono phone-urls">${addrs.map((x) => esc(x.url)).join(" · ")}</p>`;
  } else if (d.on && !d.error) {
    html += `<p class="fine">Starting…</p>`;
  }
  if (phoneUI.err) html += `<p class="fine phone-warn">${esc(phoneUI.err)}</p>`;
  if (phoneUI.drawn === html) return;
  const focus = document.activeElement && box.contains(document.activeElement) ? document.activeElement : null;
  const again = focus && (focus.id ? `#${focus.id}` : focus.dataset.phone ? `[data-phone="${focus.dataset.phone}"]` : focus.dataset.phoneAddr ? `[data-phone-addr="${focus.dataset.phoneAddr}"]` : "");
  box.innerHTML = html;
  phoneUI.drawn = html;
  if (again) { const el = $(again, box); if (el) el.focus(); }
}
// The sizes a phone showed Chimera at: the page's own, then the fold's halves when Safari said.
function phoneScreensLine(list) {
  if (!list || !list.length) return "";
  const edges = (e) => { const [t, r, b, l] = e.split(",").map(Number), w = []; if (t) w.push(`${t} top`); if (r) w.push(`${r} right`); if (b) w.push(`${b} bottom`); if (l) w.push(`${l} left`); return w.length ? `, edges kept: ${w.join(", ")}` : ""; };
  const one = (s) => `${s.w} × ${s.h}${s.segs ? ` (${s.segs.includes("+") ? "halves side by side" : "halves stacked"}: ${s.segs.replace(/x/g, " × ").replace(/[+/]/g, ", ")})` : ""}${s.posture === "folded" ? ", folded" : ""}${s.app ? ", Home Screen app" : ""}${s.edges ? edges(s.edges) : ""}`;
  return `<span class="fine phone-sizes" title="The page's size in CSS pixels as the phone showed it (screen ${esc(String(list[0].sw))} × ${esc(String(list[0].sh))} at ${esc(String(list[0].dpr))}×)">Seen at ${list.slice(0, 6).map((s) => esc(one(s))).join(" · ")}</span>`;
}
// The countdown, and what's new (a phone that paired), while Settings can be seen: every second while a code counts
// down, every 4 seconds while phones may use Chimera, and now and then while they may not.
function phoneWatch() {
  const seen = !PHONE.remote && view === "settings" && awake(), d = phoneUI.data;
  const pace = !seen ? 0 : d && d.on && d.code && phoneLeft().left > 0 ? 1000 : d && !d.on ? 15000 : 4000;
  if (pace === phoneUI.pace) return;
  phoneUI.pace = pace;
  clearInterval(phoneUI.timer);
  phoneUI.timer = pace ? setInterval(phoneTick, pace) : 0;
}
function phoneTick() {
  const el = $("#phone-left");
  if (el && phoneUI.data && phoneUI.data.code) {
    const l = phoneLeft();
    el.textContent = l.text;
    if (l.left <= 0) drawPhone($("#settings-phone"));
  }
  if (!phoneUI.busy && Date.now() - phoneUI.at > 3900) loadPhone();
}
{
  const before = setView;
  setView = function (v) { before(v); phoneWatch(); };
}
onAwake((on) => { phoneWatch(); if (on && view === "settings" && !PHONE.remote && !phoneUI.busy) loadPhone(); });

async function renderThisPhone(box) {
  if (!phoneUI.me && !phoneUI.busy) {
    phoneUI.busy = true;
    try { phoneUI.me = await (await fetch("/api/phone/me", { cache: "no-store" })).json(); } catch { phoneUI.me = null; }
    phoneUI.busy = false;
  }
  const me = phoneUI.me || {}, mac = (S && S.device && S.device.name) || "your Mac";
  const html = `<h2 class="section-title">This phone</h2>
<p class="phone-me">Paired with <b>${esc(mac)}</b>${me.name ? ` as <b>${esc(me.name)}</b>` : ""}${me.since ? `, ${esc(ago(me.since))}` : ""}.</p>
<p class="fine">It reaches Chimera on ${esc(mac)} over your Wi-Fi, so ${esc(mac)} has to be on with Chimera open. Phones are paired and removed on the Mac, in Settings → Your phone. What only works at the Mac (its folder dialog, the Finder, drives, quitting) isn't offered here.</p>
<div class="btn-row"><button type="button" class="btn danger" data-phone="forget">Forget this phone</button></div>`;
  setHTML(box, html);
}

document.addEventListener("change", async (e) => {
  if (e.target.id !== "phone-on") return;
  const on = e.target.checked;
  try {
    phoneUI.data = await api("POST", "/api/phone", { on });
    phoneUI.left = phoneUI.data.left || 0;
    phoneUI.leftAt = Date.now();
    phoneUI.at = Date.now();
    toast(on ? "Phones can pair now" : "Phones can't reach Chimera now");
  } catch (err) { toast(err.message, true); e.target.checked = !on; }
  drawPhone($("#settings-phone"));
});
document.addEventListener("click", async (e) => {
  const t = e.target.closest("[data-phone], [data-phone-addr], [data-phone-remove]");
  if (!t) return;
  if (t.dataset.phoneAddr !== undefined) { phoneUI.addr = Number(t.dataset.phoneAddr) || 0; drawPhone($("#settings-phone")); return; }
  try {
    if (t.dataset.phone === "code") {
      phoneUI.data = await api("POST", "/api/phone/code");
      phoneUI.left = phoneUI.data.left || 0;
      phoneUI.leftAt = Date.now();
      phoneUI.at = Date.now();
      drawPhone($("#settings-phone"));
    } else if (t.dataset.phoneRemove) {
      if (!confirm(`Remove ${t.dataset.phoneName || "this phone"}? It has to pair again with a new code to use Chimera.`)) return;
      phoneUI.data = await api("DELETE", `/api/phone/devices/${encodeURIComponent(t.dataset.phoneRemove)}`);
      phoneUI.at = Date.now();
      drawPhone($("#settings-phone"));
      toast("Removed");
    } else if (t.dataset.phone === "forget") {
      if (!confirm("Forget this phone? To use Chimera here again, pair it with a new code from your Mac.")) return;
      await api("POST", "/api/phone/forget");
      location.replace("/pair");
    }
  } catch (err) { toast(err.message, true); }
});
