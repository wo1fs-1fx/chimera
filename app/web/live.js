"use strict";

/* Every open window shows what changed, wherever it was changed: the stream it listens to (live.go),
   what it asks for again when a count moved (revs.go), the open chat brought up to date where it stands,
   and the page opened again for a newer Chimera with everything typed put back. Loaded before app.js,
   whose globals (S, view, chat, $, api…) it uses once the page runs. */

// How long things take, in ms (tests/live makes some of them shorter).
const LIVE = {
  gather: 200, // changes are gathered this long before anything is asked for
  rest: 10000, // a window nobody can see stops listening after this
  quiet: 40000, // Chimera says something every 15 s: with nothing for this long, the connection is dead
  look: 30000, // how often a window that's looked at checks that, and what it draws from the clock
  glance: 4000, // how often one looks in that has no connection of its own (liveGlance)
  calm: 20000, // no key and no click for this long, before the page opens itself again for a newer Chimera
  played: 600000, // and for this long when a page in the chat, or a box, was left with the keys
};
const LIVE_LEFT = "chimera-live-left", LIVE_FOR = "chimera-live-for"; // sessionStorage: what a page leaves the next one, and the build it opened itself again for

const live = {
  // The stream: resting for a window nobody can see; ok once it has said something; heard, when it last did;
  // lost, since when there's none, and tries to get one; bye, why Chimera said it quits; hidden, since when.
  // place: what lets go of the connection it may keep while it rests, or beside many others; brief: it only looks in.
  es: null, resting: false, ok: false, heard: 0, lost: 0, tries: 0, bye: "", hidden: 0, place: null, brief: false,
  retry: 0, watch: 0, gone: 0, sleep: 0, drawn: 0, drawing: false, day: "",
  // The counts as heard last, and which run of Chimera they're from.
  boot: "", n: {},
  // What changed and isn't asked for yet; what's being asked for; when each was last; when to look again. Counted
  // with performance.now(), as pressed and over below: the computer's clock may be put back.
  due: new Set(), asking: new Set(), asked: {}, timer: 0, at: 0,
  // The open chat: which one the page shows, one being opened, what its next look waits for, a reply to follow
  // anew, how often its end was waited for, a chat whose reply this window only followed, and one said to be deleted; the list: which answer is
  // the newest.
  shown: "", opening: "", wait: null, again: false, ends: 0, theirs: "", told: "", listAsk: 0, listGot: 0,
  // A newer Chimera: its build, one this page couldn't be opened again for, when a key or the mouse was last
  // used, when the window was left, and what the page before this one left.
  newer: "", tried: "", turn: 0, touched: 0, left: 0, leaving: false, back: null, given: null,
  // loads: numbers that came while the Network page didn't show; what the mouse is at: a chat being dragged, the
  // computer's own file dialog, a button held down, and when it last moved over a list; late, a draw that waits.
  loads: false, dragging: false, picking: false, pressed: 0, over: -Infinity, late: 0,
};
const liveRemote = () => document.documentElement.classList.contains("remote"); // a phone (phone.js)

// ---------- the stream ----------
// connectStream starts it all, once the page is up (app.js's last line).
function connectStream() {
  live.touched = Date.now();
  livePutBack();
  document.addEventListener("visibilitychange", liveSight);
  addEventListener("pageshow", (e) => { if (e.persisted) liveConnect(); });
  for (const ev of ["online", "focus"]) addEventListener(ev, () => { if ((live.lost || (!live.es && !live.resting)) && !document.hidden) liveConnect(); });
  const yours = (e) => { if (e.isTrusted !== false) live.touched = Date.now(); }; // not words the page puts back itself
  for (const ev of ["pointerdown", "keydown", "wheel", "touchmove", "input"]) addEventListener(ev, yours, { capture: true, passive: true });
  addEventListener("blur", () => { live.left = Date.now(); liveGlance(); }); // to another program, or into a page in the chat: no touch of this one, so what was put back is still held
  document.addEventListener("dragstart", (e) => { live.dragging = !!(e.target.closest && e.target.closest(".chat-row")); });
  for (const ev of ["dragend", "drop", "pointerdown"]) document.addEventListener(ev, () => { live.dragging = false; }, true);
  for (const [ev, on] of [["click", true], ["change", false], ["cancel", false]]) { // the computer's own file dialog is up
    document.addEventListener(ev, (e) => { if (e.target.matches && e.target.matches('input[type="file"]')) live.picking = on; }, true);
  }
  addEventListener("pointerdown", () => { live.pressed = performance.now(); }, true);
  for (const ev of ["pointerup", "pointercancel"]) addEventListener(ev, () => { live.pressed = 0; }, true);
  for (const list of ["#chat-tree", "#view-library"]) if ($(list)) $(list).addEventListener("pointermove", () => { live.over = performance.now(); }, { passive: true });
  addEventListener("focus", () => { if (liveStranded()) liveMark("open"); }); // a reply this window only said was being written
  live.day = new Date().toDateString();
  if (navigator.locks) {
    live.others = new BroadcastChannel("chimera-window");
    live.others.onmessage = liveGlance; // one more was opened
    liveHold("chimera-window", { mode: "shared" }).then(() => live.others.postMessage(1)); // counted as long as it's open
  }
  liveConnect();
  if (document.hidden) liveSight();
}

function liveConnect(rest = false) {
  clearTimeout(live.retry);
  if (!rest && live.place) { live.place.abort(); live.place = null; }
  if (live.es) live.es.close();
  const es = new EventSource(`/api/stream?${rest ? "rest" : "live"}=1`);
  Object.assign(live, { es, resting: rest, ok: false, heard: Date.now() });
  const on = (type, take) => es.addEventListener(type, (e) => {
    if (live.es !== es) return;
    live.heard = Date.now();
    take(JSON.parse(e.data));
  });
  on("state", liveState);
  on("part", (p) => { if (S) { S = livePatch(S, p); liveDraw(); } });
  on("load", liveLoads);
  on("rev", liveRev);
  on("ping", () => {});
  on("bye", (b) => { live.bye = b.why || "asked"; liveHandOver(); });
  es.onerror = () => { if (live.es === es) liveLost(es.readyState === 2); };
  if (!rest) liveWatch();
}
function liveUp() {
  Object.assign(live, { ok: true, lost: 0, tries: 0, bye: "" });
  clearTimeout(live.gone);
  $("#gone").hidden = true;
  if (live.due.size) liveSoon(0); // what changed while the window was hidden, or its connection away
}
// No connection: it's tried again quickly at first, since Chimera may only be starting again, then ever more
// seldom. Refused rather than gone, from a phone: it may not be paired any more.
function liveLost(refused = false) {
  if (live.es) { live.es.close(); live.es = null; }
  live.ok = false;
  live.lost = live.lost || Date.now();
  live.tries++;
  live.again = true; // the stream of a reply it follows may have died too, without a word
  live.due.add("open");
  if (refused && liveRemote()) {
    fetch("/api/phone/me", { cache: "no-store" }).then((r) => r.json()).then((me) => { if (me && me.paired === false) location.replace("/pair"); }).catch(() => {});
  }
  const age = Date.now() - live.lost;
  const wait = live.resting ? Math.min(60000, 5000 * 2 ** Math.min(4, live.tries - 1))
    : live.tries === 1 ? 300 : age < 20000 ? 1000 : age < 300000 ? 3000 : 10000;
  clearTimeout(live.retry);
  live.retry = setTimeout(() => liveConnect(live.resting), wait);
  clearTimeout(live.gone);
  if (!live.resting && $("#gone").hidden) live.gone = setTimeout(() => { if (!live.ok && !live.resting) $("#gone").hidden = false; }, Math.max(0, live.lost + liveGrace() - Date.now()));
}
// How long a window waits before it says that Chimera isn't running: it's back in a few seconds after an update,
// or when its window program starts it again (window.chimeraApp).
const liveGrace = () => (live.bye === "asked" ? 1500 : live.bye === "update" || live.bye === "newer" ? 30000 : window.chimeraApp ? 8000 : 5000);

// While it's looked at: a connection can die without a word (a phone's, when Wi-Fi drops), and what's drawn from
// the clock goes on ("5m ago", Today and Yesterday in the chat list).
function liveWatch() {
  clearTimeout(live.watch);
  live.watch = setTimeout(() => {
    if (!live.es || live.resting) return;
    if (Date.now() - live.heard >= LIVE.quiet) { liveLost(); return; }
    if (S && !document.hidden && Date.now() - live.drawn > 55000) liveDraw();
    liveToday();
    liveWatch();
  }, LIVE.look);
}
function liveToday() {
  const day = new Date().toDateString();
  if (day !== live.day) { live.day = day; liveMark("list"); }
}

// A window nobody can see (hidden, minimized, another tab, or covered) stops listening after a while, and
// catches up as it's seen again: the counts say what changed meanwhile. Until then it holds a connection
// that costs nothing, so Chimera knows it's open; a phone holds none.
function liveSight() {
  clearTimeout(live.sleep);
  if (document.hidden) {
    live.hidden = live.left = Date.now();
    live.sleep = setTimeout(liveRest, LIVE.rest);
    return;
  }
  const away = live.hidden ? Date.now() - live.hidden : 0;
  live.hidden = 0;
  if (live.resting || !live.es || away >= LIVE.rest || Date.now() - live.heard >= LIVE.quiet) { // a phone's timers sleep with it
    for (const k of ["list", "skills", "styles"]) liveMark(k); // the folders weren't looked at meanwhile, if no other window was (revs.go)
    live.lost = live.tries = 0;
    liveConnect();
  } else { liveSoon(0); liveLoadsSeen(); }
  liveToday();
}
async function liveRest() {
  if (!document.hidden) return;
  clearTimeout(live.watch);
  clearTimeout(live.gone);
  if (chat.stream && chat.stream.placed) liveLetGo(chat.stream);
  if (!liveRemote() && await liveRestPlace()) { live.tries = 0; liveConnect(true); return; }
  if (!document.hidden) return; // seen again meanwhile
  clearTimeout(live.retry);
  if (live.es) live.es.close();
  Object.assign(live, { es: null, ok: false, resting: true });
}

// ---------- several windows of one browser ----------
// A browser has six connections to one address, for all its windows together. Each window takes one for the stream
// above and another while it follows a reply, so with three of them on a chat nothing else got through until the reply
// had ended, Stop neither. The browser's own locks count its windows and give out the places: with three windows or
// more only one follows a reply, the one you're at, and the others have it once it's done; and of the hidden ones two
// keep a connection. (A phone's page has no such locks: it's alone in its browser.)
const liveCrowd = async () => {
  try { return (await navigator.locks.query()).held.filter((l) => l.name === "chimera-window").length; } catch { return 1; }
};
// liveHold takes a lock, till the signal is aborted: false when another window has it. gone: another window took it.
function liveHold(name, how, signal = new AbortController().signal, gone = () => {}) {
  return new Promise((ok) => {
    navigator.locks.request(name, how, (lock) => {
      ok(!!lock);
      return lock && !signal.aborted ? new Promise((done) => signal.addEventListener("abort", done)) : null;
    }).catch(() => { ok(false); gone(); });
  });
}
// liveMayFollow: whether a window follows a reply now.
async function liveMayFollow(ctl) {
  if (await liveCrowd() < 3) return true;
  const how = document.hasFocus() ? { steal: true } : { ifAvailable: true };
  return (ctl.placed = await liveHold("chimera-reply", how, ctl.signal, () => liveLetGo(ctl)));
}
// This window leaves the reply it follows to another one. It goes on saying that it's being written.
function liveLetGo(ctl, says = "Being written… Click into this window to follow it.") {
  const busy = chat.busy;
  if (chat.stream !== ctl || !busy) return; // it has ended, or its chat was left
  if (busy.id === "starting") { setTimeout(() => liveLetGo(ctl, says), 300); return; } // its message isn't there yet
  detachStream();
  chat.busy = busy; // Stop is there for it all the same
  setBusy(true);
  ctl.reply.on({ type: "status", reason: says });
}
async function liveRestPlace() {
  if (!navigator.locks) return true;
  if (live.place) live.place.abort();
  const place = live.place = new AbortController();
  for (const n of [1, 2]) if (await liveHold(`chimera-rest-${n}`, { ifAvailable: true }, place.signal)) return live.place === place;
  return false;
}

// Five windows or more would take all six again. The one you're at keeps its connection, and so does one other; the rest
// of those that can be seen let go of theirs once they've heard what's new, and look again in a few seconds.
async function liveGlance() {
  const es = live.es, stays = () => !es || live.es !== es || live.resting || !!live.place || document.hidden || document.hasFocus();
  live.brief = false;
  if (stays() || await liveCrowd() < 5) return;
  const place = new AbortController();
  if (await liveHold("chimera-other", { ifAvailable: true }, place.signal)) {
    if (stays()) place.abort(); else live.place = place;
    return;
  }
  if (stays()) return;
  es.close();
  Object.assign(live, { es: null, brief: true, retry: setTimeout(liveConnect, LIVE.glance) });
}

// A button that's drawn again between press and release loses its click, so what comes by itself waits for the
// release (a moment at most: a browser doesn't always tell of one, on a scroll bar say).
const livePressed = () => !!live.pressed && performance.now() - live.pressed < 1500;
// Nor do a list's rows move while the mouse is on its way to one of them.
const liveOver = () => performance.now() - live.over < 600;

// ---------- the state ----------
function liveState(st) {
  liveUp(); // also for a window at rest: a Chimera from before knows no rest, and sends its state
  liveBuild(st.built);
  if (live.resting) return;
  S = st;
  liveKnows();
  liveDraw();
}
// The network is known from the first state on. The page's first chat waits for that a moment (enterChat): each computer has
// its colour by the network's order, and one drawn before went by the order they were met in, this one among them.
let liveKnows = () => {};
const liveKnown = new Promise((known) => { liveKnows = known; });
const liveNetwork = (most = 1500) => (S ? null : Promise.race([liveKnown, new Promise((r) => setTimeout(r, most))]));
// A page that waits to be opened again for a newer Chimera goes on with its state, as far as it knows it.
function liveDraw() {
  clearTimeout(live.late);
  if (livePressed()) { live.late = setTimeout(liveDraw, 100); return; }
  live.drawn = Date.now();
  live.drawing = true;
  try { render(); } catch (e) { if (!live.newer) throw e; console.warn("the newer Chimera's state:", e); } finally { live.drawing = false; }
}
// livePatch puts a "part" into the state. What didn't change stays the very same object.
function livePatch(st, p) {
  const gone = p.gone || [], next = { ...st, ...(p.set || {}) };
  if (p.network || gone.some((k) => k.startsWith("network."))) next.network = { ...st.network, ...(p.network || {}) };
  for (const k of gone) {
    if (k.startsWith("network.")) delete next.network[k.slice(8)];
    else delete next[k];
  }
  return next;
}
// How hard the computers work, and when they were last seen, by themselves: only their numbers are filled in,
// unless a row's words change with them.
function liveLoads(loads) {
  if (!S || !S.network) return;
  const list = S.network.devices || [], words = () => list.map((d) => `${awayWords(d)}|${deviceStatus(d).text}`).join("\n"), was = words();
  livePutLoads(list, loads);
  if (view !== "network" || document.hidden || livePressed()) live.loads = true; // filled in as it's seen
  else if (live.loads || words() !== was) { live.loads = false; renderRack(); }
  else fillLoads();
}
function liveLoadsSeen() {
  if (live.loads && S && view === "network") { live.loads = false; renderRack(); }
}
function livePutLoads(devices, loads) {
  for (const d of devices) {
    if (!loads[d.id]) continue;
    delete d.load; // left out: none now
    delete d.elsewhere;
    Object.assign(d, loads[d.id]);
  }
}

// ---------- what a window asks for by itself ----------
// on: it's on the screen now (what isn't is asked for as its page is opened); held: asking has to wait, for
// something the person is in the middle of; ask: how; gap: the least time between two, in ms.
const LIVE_ASK = {
  list: { on: () => view === "chat", held: () => !!$(".rename") || live.dragging || !!$("#menu") || liveOver(), ask: () => loadSessions(() => livePressed() || LIVE_ASK.list.held()), gap: 700 }, // an answer that was under way waits too
  open: { on: () => view === "chat" && !!chat.current, held: () => liveSending() || !!(live.wait && live.wait()), ask: () => syncOpenChat(), gap: 400 },
  skills: { on: () => view === "library" || !!skillDlg, held: liveOver, ask: () => loadSkills(), gap: 1000 },
  styles: { on: () => view === "library", held: liveOver, ask: () => loadStyles(), gap: 1000 },
  docs: { on: () => view === "library" || view === "chat", held: liveOver, ask: () => loadDocs(), gap: 900 },
  shelf: { on: () => view === "library", held: liveOver, ask: () => loadShelf(), gap: 700 },
  library: { on: () => view === "library", held: liveOver, ask: () => liveLibrary(), gap: 700 },
  phones: { on: () => view === "settings" && !liveRemote(), ask: () => loadPhone(), gap: 700 },
  notes: { on: () => view === "chat", ask: () => liveNotes(), gap: 700 },
  grants: { on: () => view === "settings", ask: () => loadAllowed(), gap: 700 }, // allowed.js
  apps: { on: () => view === "settings" || (view === "chat" && rail.open && !!myApps.list), held: () => myApps.busy, ask: () => loadApps(), gap: 700 }, // apps.js
  undos: { on: () => view === "chat", ask: () => loadUndos(), gap: 700 }, // files.js
  programs: { on: () => view === "settings" || (view === "chat" && rail.open), held: () => programs.busy, ask: () => loadPrograms(), gap: 700 }, // programs.js
};
const LIVE_KINDS = { chats: ["list"], groups: ["list"], skills: ["skills"], styles: ["styles"], docs: ["docs"], shelf: ["shelf"], library: ["library"], phones: ["phones"], notes: ["notes"], grants: ["grants"], apps: ["apps"], undos: ["undos"], programs: ["programs"] };

// The counts: which kinds moved since they were heard last. With another run of Chimera, or the first time,
// anything may have.
function liveRev(r) {
  if (live.resting) liveUp();
  liveBuild(r.built);
  if (live.resting) return; // compared once the window is seen
  const { kinds, open } = liveMoved(live, r, chat.current);
  live.boot = r.boot;
  live.n = { ...(r.all ? {} : live.n), ...(r.n || {}) };
  for (const k of kinds) (LIVE_KINDS[k] || []).forEach((t) => liveMark(t));
  if (open || r.all && !live.brief && liveStranded()) { live.wait = null; liveMark("open"); }
  if (r.all) for (const [k, set] of [["skills", skills], ["styles", styles], ["docs", docs], ["shelf", shelf], ["library", lib]]) if (set.error) liveMark(k);
  if (r.all) liveGlance();
}
function liveMoved(had, r, current) {
  const n = r.n || {}, other = r.boot !== had.boot;
  const kinds = r.all ? Object.keys(LIVE_KINDS).filter((k) => other || n[k] !== had.n[k]) : Object.keys(n);
  return { kinds, open: !!current && (r.all ? kinds.includes("chats") : !!(r.chats || {})[current]) };
}
// A reply the page shows as being written, and nothing follows it (its stream broke while nobody looked).
function liveStranded() {
  const last = $$("#messages > .msg.assistant").pop();
  return !chat.stream && !!(last && last._m && last._m.status === "pending");
}

function liveMark(k) {
  if (k === "skills" && view === "chat" && !skillDlg) { // the names / calls: read again once one is typed
    skills.loaded = false;
    if ($("#prompt").value.includes("/")) composeCalls();
    return;
  }
  live.due.add(k);
  liveSoon();
}
// liveLater asks again after ms, for one that couldn't be had.
function liveLater(k, ms) {
  live.asked[k] = performance.now() + ms - LIVE_ASK[k].gap;
  liveMark(k);
}
function liveSoon(ms = LIVE.gather) {
  const at = performance.now() + ms;
  if (live.at && live.at <= at) return;
  clearTimeout(live.timer);
  live.at = at;
  live.timer = setTimeout(liveFlush, ms);
}
function liveFlush() {
  live.at = 0;
  if (!live.ok || document.hidden) return; // once Chimera answers again, or the window is seen
  if (livePressed()) { liveSoon(100); return; }
  let again = 0;
  const next = (ms) => { again = Math.min(again || ms, ms); };
  for (const k of [...live.due]) {
    const a = LIVE_ASK[k];
    if (live.asking.has(k) || !a.on()) continue;
    if (a.held && a.held()) { next(500); continue; }
    const wait = (live.asked[k] ?? -Infinity) + a.gap - performance.now();
    if (wait > 0) { next(wait); continue; }
    live.due.delete(k);
    live.asking.add(k);
    live.asked[k] = performance.now();
    const held = livePageHeld();
    Promise.resolve().then(a.ask).then(held).catch((e) => console.warn(`${k}:`, e)).finally(() => { live.asking.delete(k); if (live.due.has(k)) liveSoon(); });
  }
  if (again) liveSoon(again);
}
// A page was opened (setView), and has just asked for all it shows: what else is due on it comes now.
function liveEntered(v) {
  for (const k of { chat: ["list"], library: ["library", "skills", "shelf", "styles", "docs"] }[v] || []) { live.due.delete(k); live.asked[k] = performance.now(); }
  liveLoadsSeen();
  if (live.due.size) liveSoon(0);
}
// The chat list, after something of this window's own. Asked for like the rest when it's connected, so a
// title being typed there isn't lost to it.
function liveList() { if (live.ok) liveMark("list"); else loadSessions(); }
// A list that's shown stays as it is when it couldn't be had again just now.
function liveKept(k, set) {
  if (!live.asking.has(k) || !set.loaded || set.error) return false;
  liveLater(k, 2000);
  return true;
}
// A list that changed elsewhere is drawn again: the same rows stay in sight, and what was folded open is. Called
// before it's drawn; what it gives back, after.
function liveSame(k, box, rows) {
  if (!live.asking.has(k) || !box) return () => {};
  const open = $$("details[open]", box).map((d) => liveName(d, box));
  const top = box.scrollTop, edge = box.getBoundingClientRect().top; // the first rows in sight: one of them may be what went
  const seen = top > 0 && rows ? $$(rows, box).filter((r) => r.getBoundingClientRect().bottom > edge).slice(0, 8).map((r) => ({ name: liveName(r, box), at: r.getBoundingClientRect().top })) : [];
  return () => {
    for (const q of open) { const d = $(q, box); if (d) d.open = true; }
    const still = seen.find((r) => $(r.name, box));
    if (still) box.scrollTop += $(still.name, box).getBoundingClientRect().top - still.at;
    else if (box.scrollTop !== top) box.scrollTop = top;
  };
}
// The page's own place, while a list in it is had again: the first things that begin in sight stay where they are,
// whatever comes in above them and though they're drawn anew. (What only grows, Chrome and webkit.js see to.) Not
// once you've gone on, nor by a card that went to another column.
function livePageHeld() {
  const page = document.scrollingElement, was = view, t = live.touched, v = $(`#view-${was}`), seen = [];
  if (was === "chat" || !v || page.scrollTop <= 0) return () => {};
  for (const el of $$("*", v)) {
    if (!el.id && !Object.keys(el.dataset).length) continue;
    const r = el.getBoundingClientRect(), name = r.height && r.top >= 0 && r.top < innerHeight ? liveName(el, v) : "";
    if (name && $(name, v) === el && seen.push({ name, at: r.top, left: r.left }) === 8) break;
  }
  return () => {
    if (view !== was || live.touched !== t) return;
    for (const { name, at, left } of seen) {
      const now = $(name, v), r = now && now.getBoundingClientRect();
      if (r && r.height && Math.abs(r.left - left) < 1) { page.scrollTop += r.top - at; return; }
    }
  };
}
// How to find something again once its list is drawn anew: by what it's for.
function liveName(el, box) {
  const own = (e) => (e.id ? `#${CSS.escape(e.id)}` : e.tagName.toLowerCase() + [...e.attributes].filter((a) => a.name.startsWith("data-")).map((a) => `[${a.name}="${CSS.escape(a.value)}"]`).join(""));
  let name = own(el);
  for (let up = el.parentElement; up && up !== box; up = up.parentElement) if ([...up.attributes].some((a) => a.name.startsWith("data-"))) return `${own(up)} ${name}`;
  return name;
}
// The control in a part that has the focus has it again once that part is drawn anew.
function liveFocus(box) {
  const a = document.activeElement;
  if (!a || a === document.body || !box.contains(a)) return () => {};
  const name = liveName(a, box);
  return () => { if (!a.isConnected) { const b = $(name, box); if (b) b.focus({ preventScroll: true }); } };
}
// The same for setHTML (app.js), when it's drawn by itself rather than by something you did.
const liveStill = (box) => (live.drawing || live.asking.size ? liveFocus(box) : () => {});
// The words in a part's boxes, for a part that's drawn again under them (your memory, in Settings and Session):
// with the caret and the focus. Called before; what it gives back, after.
function liveWords(box) {
  const had = $$("input[id], textarea[id]", box).filter((x) => !/^(checkbox|radio|range|file)$/.test(x.type))
    .map((x) => ({ x, id: x.id, words: x.value, from: x.selectionStart, to: x.selectionEnd, on: x === document.activeElement }));
  return () => {
    for (const h of had) {
      const now = $(`#${CSS.escape(h.id)}`, box);
      if (!now || now === h.x) continue;
      if (h.words) now.value = h.words;
      if (h.on) { now.focus({ preventScroll: true }); now.setSelectionRange(h.from, h.to); }
    }
  };
}

// The library: its opened entries are read again too, and stay where they were scrolled to.
async function liveLibrary() {
  await Promise.all([...lib.open].map(async (id) => {
    try { lib.full[id] = await api("GET", `/api/library/${encodeURIComponent(id)}`); } catch { /* gone, or not to be had now: as it was */ }
  }));
  const code = () => $$("#lib-review .entry pre, #lib-list .entry pre").map((p) => [$("[data-lib-open]", p.closest(".entry")).dataset.libOpen, p]);
  const tops = new Map(code().map(([id, p]) => [id, p.scrollTop]));
  await loadLibrary();
  for (const [id, p] of code()) if (tops.get(id) && !p.scrollTop) p.scrollTop = tops.get(id);
}
// The notes file in the open chat's folder, as Session shows it (loadNotesFile), without "Loading…" in between.
async function liveNotes() {
  const s = railSess(), key = s && s.folder ? `${s.id}|${s.folder}` : "";
  if (!key || !rail.open || notesFile.for !== key) { notesFile.for = ""; railSoon(); return; }
  try {
    const v = await api("GET", `/api/sessions/${s.id}/notes-file`);
    if (notesFile.for === key && !notesFile.busy) { notesFile.view = v; railSoon(); }
  } catch { liveLater("notes", 2000); }
}

// ---------- the open chat ----------
// A message of yours is on its way, or another chat is being opened: its chat is looked at after that.
const liveSending = () => !!chat.uploadCtl || !!(chat.busy && chat.busy.id === "starting") || !!live.opening;

// syncOpenChat brings the open chat up to date where it stands: what changed in it elsewhere is drawn again, and
// the rest stays as it is, with the pages playing in it, the boxes you type in and your place. again: the stream
// of the reply being followed may have died without a word (a phone that slept), so it's followed anew.
async function syncOpenChat(sid = chat.current, again = false) {
  if (!sid || chat.current !== sid) return;
  live.again = live.again || again;
  const seq = streamSeq;
  let sess = null, lost = null;
  if (!liveSending()) {
    try { sess = await api("GET", `/api/sessions/${encodeURIComponent(sid)}`); } catch (e) { lost = e; }
    if (chat.current !== sid) return;
    if (lost && lost.status === 404) { liveDeleted(sid); return; }
  }
  if (!sess || liveSending() || streamSeq !== seq) { liveLater("open", lost ? 1500 : 500); return; }
  if (live.shown !== sid) { openSession(sid); return; } // it couldn't be opened a moment ago: the page still shows the one before
  if (chat.stream ? live.again : chat.busy && chat.busy.kind !== "run") detachStream(); // busy without one: another window follows the reply (liveLetGo), unless it's a run
  live.again = false;

  const box = $("#messages"), msgs = sess.messages || [], following = chat.stream && chat.busy ? chat.busy.id : "";
  const all = $$(":scope > .msg", box), idOf = (m) => (m && (m.gen_id || m.task_id)) || "";
  let mine = null, upto = msgs.length; // the reply this window follows: only what's before it is looked at
  if (following) {
    mine = all.find((el) => idOf(el._m) === following) || all.filter((el) => el._m && el._m.status === "pending").pop();
    upto = msgs.findIndex((m) => idOf(m) === following);
    if (!mine) return;
    if (upto < 0) { live.again = ++live.ends > 6; liveLater("open", 700); return; } // it has just ended: once its stream has too, or without it when that has died
  }
  live.ends = 0;
  const have = (mine ? all.slice(0, all.indexOf(mine)) : all).filter((el) => !liveUnsaved(el));
  const typed = () => $$(".change-form textarea", box).some((t) => t.value.trim());
  if (have.length !== upto && typed()) { live.wait = typed; liveMark("open"); return; } // Change it's box goes with a newer page: once it's sent or closed

  for (const m of msgs) m._session = sess.id;
  markLaterPages(msgs);
  markHeldPages(msgs);
  const place = livePlace(box), focus = liveFocus(box), last = have[have.length - 1];
  if (msgs.length && $(":scope > .chat-empty", box)) box.innerHTML = "";
  const before = last ? last.nextElementSibling : all[0] || null, held = [];
  let added = 0, changed = 0;
  for (let i = 0; i < Math.max(have.length, upto); i++) {
    const el = have[i], m = i < upto ? msgs[i] : null;
    if (!el) { box.insertBefore(messageEl(m, i), before); added++; continue; }
    if (!m) { if (liveWriting(el)) held.push(el); else { el.remove(); changed++; } continue; }
    el.dataset.index = i;
    const r = liveTake(el, m, i);
    if (r === "held") held.push(el); else if (r) changed++;
  }
  if (added) liveArrived(all, msgs.slice(have.length, upto));
  if (mine) mine.dataset.index = upto;
  chat.count = msgs.length;
  const had = chat.sess || {}, looks = (v) => `${!!(v && v.on)} ${(v && v.round) || 0} ${(v && v.subject) || ""}`;
  chat.sess = sessFields(sess);
  renderChatHead();
  if (added || changed || JSON.stringify(had.compact || null) !== JSON.stringify(sess.compact || null)) drawCompacted(sess);
  if (added) liveCited(box);
  syncRegen();
  hydraBusy(); // all your computers began on its last message, or are done with it
  place(added);
  focus();
  if (chat.vmcPendingFor === sid || looks(had.vmc) !== looks(sess.vmc)) { vmcChatOpened(sess); vmcRefill(); }
  // Another window, or a phone, went on with this chat: so does the picker, once with its message and once with
  // the reply (only then is it known who wrote it), unless you're at a message of your own.
  const theirs = live.theirs === sid && !mine;
  if (theirs) { live.theirs = ""; chatModels.delete(sid); }
  if ((added || theirs) && !mine && !$("#prompt").value.trim() && document.activeElement !== $("#sel-model")) { followChat(sess); if (S) refreshPickers(); }
  if (!mine && attachPending(sess) && added) live.theirs = sid;
  if (mine && msgs[upto].status !== "pending") liveLater("open", 1000); // saved already: looked at again once its stream has ended
  live.wait = held.length ? () => held.some((el) => el.isConnected && (liveWriting(el) || liveShowing(el) || liveNoting(el))) : null;
  if (held.length) liveMark("open");
  if (rail.open) liveMark("notes"); // a reply may have written it
}

// The reply being written in a chat, followed where it is now.
function attachPending(sess) {
  const i = sess.messages.findIndex((m) => m.status === "pending" && (m.gen_id || m.task_id)), m = sess.messages[i];
  const el = m && $(`#messages > .msg[data-index="${i}"]`);
  if (!el || chat.busy) return false;
  if (m.task_id) attachStream(`/api/task/${m.task_id}/stream`, liveTask(el), { kind: "task", id: m.task_id });
  else attachStream(`/api/chat/${m.gen_id}/stream`, liveMessage(el), { kind: "gen", id: m.gen_id });
  return true;
}

// What has to stay as it is for now: words being typed in it, a page of it that has the whole screen, a model
// of it open in the editor; and the box that asks what worked well.
const liveWriting = (el) => el.classList.contains("editing") || !!$(".code.editing", el) || $$(".change-form textarea", el).some((t) => t.value.trim());
const liveShowing = (el) => !!(document.fullscreenElement && el.contains(document.fullscreenElement)) || !!$(".pseudo-full", el)
  || !!(edit3d && edit3d.what && edit3d.what.file && ((el._m || {}).files || []).some((f) => f.id === edit3d.what.file));
const liveNoting = (el) => { const n = $(".rate-note input", el); return !!n && (n === document.activeElement || !!n.value.trim()); };
// A message that couldn't be sent, and what's said of that: only this page has them.
function liveUnsaved(el) {
  const saved = (m) => !!(m && (m.at || m.gen_id || m.task_id)), next = el.nextElementSibling;
  if (saved(el._m)) return false;
  return !(el._m && el._m.role === "user" && next && saved(next._m));
}

// One this page thought unsent got there after all (the connection broke before Chimera's answer came): it's among the
// chat's new ones, so what was kept of it goes.
function liveArrived(all, came) {
  for (const el of all) {
    const m = el._m, said = el.nextElementSibling;
    if (!m || m.role !== "user" || !el.isConnected || !liveUnsaved(el) || liveWriting(el) || !came.some((x) => x.role === "user" && x.content === m.content)) continue;
    if (said && liveUnsaved(said)) said.remove();
    el.remove();
  }
}

// liveDiff is what shows of a message as it's saved now (m) that the page doesn't have (was): "new", another
// message; "wait", it ended here and isn't saved yet; of a reply, "words" for all it says, "code" for its code
// blocks alone (changed by hand), "facts" for what's said about it, "cites", and "rating".
const LIVE_ASKED = ["by", "content", "files", "attached", "notes_line", "skills", "style", "edit_line", "doc_hits", "web_queries", "vmc_line", "vmc_pictures"];
const liveSome = (v) => (v === undefined || v === "" || (Array.isArray(v) && !v.length) ? null : v);
function liveDiff(was, m) {
  if (was.role !== m.role || (was.by || "") !== (m.by || "") || !!was.long_run !== !!m.long_run) return ["new"]; // the last: a reply that has become a run (hydra.js)
  const say = (x, keys) => JSON.stringify(keys.map((k) => liveSome(x[k])));
  if (m.role !== "assistant") return say(was, LIVE_ASKED) === say(m, LIVE_ASKED) ? [] : ["new"];
  // A reply's id goes as it's saved, when its time becomes that of its end; a long task keeps its own.
  const a = was.gen_id || was.task_id || "", b = m.gen_id || m.task_id || "";
  if ((a && b && a !== b) || (!a && was.at && was.at !== m.at)) return ["new"];
  if (m.status === "pending") return was.status === "pending" ? [] : ["wait"];
  const out = [], said = (x) => (x.content || "").trimEnd();
  const body = (x) => JSON.stringify([liveSome(x.status), liveSome(x.error), (x.files || []).map((f) => [f.id, f.was || ""]), (x.pictures || []).map((p) => [p.state, p.sum || ""]), x.task || null, x.long_run || null]);
  const same = said(was) === said(m) && (was.as_written || "") === (m.as_written || "");
  if (body(was) !== body(m) || (!same && !liveCodeOnly(was.content || "", m.content || ""))) out.push("words");
  else if (!same) out.push("code");
  if (liveFacts(was) !== liveFacts(m)) out.push("facts");
  if (say(was, ["cites"]) !== say(m, ["cites"])) out.push("cites");
  if ((was.rating || 0) !== (m.rating || 0) || !!was.rating_sent !== !!m.rating_sent || !!was.offline !== !!m.offline) out.push("rating");
  return out;
}
function liveFacts(m) {
  const w = runWords(m);
  return JSON.stringify([m.note || "", metaText(m), m.hydra || "", w.title, w.facts, m.page_check || null, m.vmc_round || 0, liveSome(m.makers), liveSome(m.orchestra), liveSome(m.undos), m.edits || "", m.edits_failed || "", (m.rounds || []).length, (m.thinking || "").length]);
}
// Two versions of a reply that differ in their code blocks alone.
function liveCodeOnly(a, b) {
  const p = messageParts(a), q = messageParts(b);
  return p.length === q.length && p.every((x, i) => (isCodePart(x) ? isCodePart(q[i]) && x.lang === q[i].lang : !isCodePart(q[i]) && x.text === q[i].text));
}
// The page's message becomes the saved one. What only the page keeps with it (_…) stays.
function liveAdopt(was, m) {
  for (const k of Object.keys(was)) if (!k.startsWith("_") && !(k in m)) delete was[k];
  Object.assign(was, m);
}
// liveTake puts a message as it's saved now into the page's: "" when nothing of it shows, "held" when it has to wait.
function liveTake(el, m, i) {
  const what = el._m ? liveDiff(el._m, m) : ["new"], has = (k) => what.includes(k);
  if (has("wait")) return "";
  if (has("new")) {
    if (liveWriting(el)) return "held";
    const fresh = messageEl(m, i);
    liveSameFolds(el, fresh);
    el.replaceWith(fresh);
    return "new";
  }
  if ((has("words") && liveWriting(el)) || ((has("words") || has("code")) && !m.long_run && liveShowing(el))) return "held"; // (a run leaves what's in use under it standing by itself, long-run.js, and its end mustn't wait: Stop would stay)
  const was = el._m, note = has("rating") && liveNoting(el) ? { rating: was.rating, rating_sent: was.rating_sent, rating_note: was.rating_note } : null;
  if (has("rating") && !note && (was.rating || 0) !== (m.rating || 0)) { was._rateMsg = ""; was._noteDone = false; }
  liveAdopt(was, m);
  if (note) Object.assign(was, note);
  if (was.role !== "assistant") return "";
  if (has("words")) {
    el._drawn = "";
    if (was.task) { el.classList.add("task"); fillTask(el, was); } else fillAssistant(el, was);
  } else {
    if (el._drawn) el._drawn = drawnKey(was); // its words are the same: the pages it shows stay
    if (has("code")) redrawCode(el, { content: m.content || "", as_written: m.as_written || "" }, undefined, false);
    if (has("facts") && was.task) { setNote(el, was.note); fillVMC(el, was); } else if (has("facts")) fillAssistant(el, was);
    if (has("cites")) fillDocsCited(el, was);
    if (has("rating")) fillRate(el, was);
  }
  return note ? "held" : what.length ? "changed" : "";
}
// What you had folded open in a message of yours that's drawn again.
function liveSameFolds(old, fresh) {
  const opened = $$("details[open]", old).map((d) => $$("details", old).indexOf(d)), now = $$("details", fresh);
  for (const i of opened) if (now[i]) now[i].open = true;
  const a = $(".bubble", old), b = $(".bubble", fresh), t = $('[data-msg-act="unfold"]', fresh);
  if (a && b && t && $('[data-msg-act="unfold"]', old) && !a.classList.contains("folded")) { b.classList.remove("folded"); t.textContent = "Show less"; }
}
// A reply's citations and what they're from, for replies drawn before they were in the page (both look at the
// message before them).
function liveCited(box) {
  for (const el of $$(":scope > .msg.assistant", box)) {
    const m = el._m, body = $(".body", el);
    if (m) planButton(el, m); // plans.js: whether it's a plan goes by what was asked, too
    if (!m || m.status === "pending" || !body || $(".cite", body) || !prevHits(el).length) continue;
    citeChips(el, body, m.content || "");
    fillDocsCited(el, m);
  }
}
// Your place in the chat. At its end (within 120 px, as while a reply is written) it stays there; further up, the
// first message that begins in sight keeps its place, whatever changed above it (or the one that fills the window). So it
// does when a run's words came on (long-run.js): those come a whole piece at a time, and whoever read the last one would
// have lost their place. Within a run it's finer still (lrPlace): its block grows, and folds to one line as it ends.
function livePlace(box) {
  const end = box.scrollHeight - box.scrollTop - box.clientHeight, said = lrSaid(), { top, bottom } = box.getBoundingClientRect();
  const all = $$(":scope > .msg", box).map((x) => [x, x.getBoundingClientRect()]);
  const [el] = all.find(([, r]) => r.top >= top && r.top < bottom - 20) || all.find(([, r]) => r.bottom > top + 1) || [];
  const at = el ? el.getBoundingClientRect().top : 0, idx = el ? el.dataset.index : "", inRun = lrPlace(box);
  return (added) => {
    const more = !added && lrSaid() !== said, held = !added && inRun && inRun();
    if (end < 120 && !more && !held) { box.scrollTop = box.scrollHeight - box.clientHeight - (added ? 0 : end); return; }
    const now = !held && el && (el.isConnected ? el : $(`:scope > .msg[data-index="${idx}"]`, box));
    if (now) box.scrollTop += now.getBoundingClientRect().top - at;
    if (held === "line") $("#to-bottom").hidden = true; // all of it is new, and it's seen from its beginning (over a game on a phone the arrow lay where the thumb shoots)
    else if (added || (more && box.scrollHeight - box.scrollTop - box.clientHeight >= 120)) $("#to-bottom").hidden = false;
  };
}
// The open chat isn't there any more: deleted in another window, on a phone, or from its folder. What's typed in
// the message box stays, and so does a message or code being edited, to copy it.
function liveDeleted(sid) {
  if (chat.current !== sid) return;
  if ($("#messages .editing") || $$("#messages .change-form textarea").some((t) => t.value.trim())) {
    if (live.told !== sid) toast("This chat was deleted. Copy what you're writing: it can't be saved here any more.", true);
    live.told = sid;
    return;
  }
  detachStream();
  chat.current = chat.sess = null;
  chat.sessions = chat.sessions.filter((s) => s.id !== sid);
  renderSessions();
  renderMessages(null);
  toast("This chat was deleted.");
}

// ---------- a newer Chimera ----------
// Chimera was brought up to date behind this page (or taken back to the version before): the page opens itself
// again, once, at a moment that costs nothing, and puts back what only it had.
const liveHere = () => ($('meta[name="chimera-build"]') || {}).content || "";
function liveBuild(built) {
  const here = liveHere();
  let tried = live.tried;
  try { tried = tried || sessionStorage.getItem(LIVE_FOR); } catch { /* private mode */ }
  if (!here || !built || built === here || built === tried) { live.newer = ""; return; }
  if (live.newer === built) return;
  live.newer = built;
  liveTurn();
}
function liveTurn() {
  clearTimeout(live.turn);
  if (!live.newer) return;
  if (live.ok && !liveInTheWay() && liveCalm()) { liveReload(); return; }
  live.turn = setTimeout(liveTurn, 1000);
}
// What opening the page again would lose, or cut off: "" when there's nothing.
function liveInTheWay() {
  const seen = (q) => { const e = $(q); return !!e && !e.hidden; };
  if (chat.uploadCtl || chat.files.length || live.picking) return "files";
  if (chat.busy && chat.busy.id === "starting") return "a message on its way";
  if ($$("#messages > .msg.user").some(liveUnsaved)) return "a message that wasn't sent"; // its words are on this page alone
  if (live.newer && live.newer < liveHere() && ($("#prompt").value.trim() || chimeraUnsaved())) return "words being typed"; // the page of a Chimera from before puts nothing back
  if ($("#messages .edit-form") || $(".rename") || $$(".rate-note input").some((n) => n.value.trim())) return "words being typed";
  const at = document.activeElement, d = (at && at.dataset) || {}; // saved as you leave its box, and not put back: a note on a style, a setting
  if (d.styleNote ? at.value.trim() : d.setting && S && /^(text|number)$/.test(at.type) && at.value !== String(S.settings[d.setting] ?? "")) return "words being typed";
  if (edit3d || $$(".overlay").some((o) => !o.hidden && o.id !== "gone")) return "a dialog";
  if (seen("#head-maker") || seen("#lib-add")) return "a form";
  if (document.fullscreenElement || $(".pseudo-full")) return "a page with the whole screen";
  if ($("#menu") || live.dragging) return "a menu";
  if ($$("audio, video[controls]").some((v) => !v.paused)) return "a song";
  return "";
}
// A window nobody can see can be opened again at once, one that's looked at after a while without a key or a
// click. Not while a page in the chat has the keys (a game), and not soon after somebody left one so.
function liveCalm() {
  const a = document.activeElement, page = !!a && a.tagName === "IFRAME", quiet = Date.now() - Math.max(live.touched, live.left);
  if (page && !document.hidden && document.hasFocus()) return false;
  const box = !!a && a.id !== "prompt" && a.matches('textarea, input:not([type="checkbox"], [type="radio"], [type="range"], [type="file"])') && !!a.value;
  if (page || box) return quiet >= LIVE.played;
  return document.hidden || quiet >= LIVE.calm;
}
function liveReload() {
  try {
    sessionStorage.setItem(LIVE_LEFT, JSON.stringify(liveLeft()));
    sessionStorage.setItem(LIVE_FOR, live.newer);
  } catch { live.tried = live.newer; live.newer = ""; return; } // it can't be kept: the page goes on as it is
  live.leaving = true;
  location.reload();
}

// What only this page has: the words typed, the chat and the place in it, what's opened and picked.
function liveLeft() {
  const p = $("#prompt"), a = document.activeElement, box = $("#messages"), at = chat.current || "";
  const place = () => {
    if (box.scrollHeight - box.scrollTop - box.clientHeight < 120 && !lrCame(box)) return null; // its end, as a chat opens (but for one that ends with a run: lrOpens)
    const top = box.getBoundingClientRect().top, el = $$(":scope > .msg", box).find((x) => x.getBoundingClientRect().bottom > top + 1);
    return el ? { i: Number(el.dataset.index), y: Math.round(el.getBoundingClientRect().top - top) } : null;
  };
  const blocks = (q) => $$(q, box).map((b) => ({ i: Number((b.closest(".msg") || { dataset: {} }).dataset.index), n: b.dataset.code, path: b.dataset.pagePath }));
  return {
    at: Date.now(), view, top: document.scrollingElement.scrollTop, focus: a && a.id ? a.id : "",
    text: p.value, from: p.selectionStart, to: p.selectionEnd,
    chat: at ? { id: at, model: chatModels.get(at) || null } : { fresh: !!chat.fresh, folder: chat.folder, group: chat.group, noNotes: !!chat.noNotes, docs: chat.docs || [], noWeb: !!chat.noWeb, vmcWanted: !!chat.vmcWanted },
    pending: chat.vmcPendingFor || "", picked: chat.selecting ? [...chat.selected] : null, place: at ? place() : null, down: !$("#to-bottom").hidden,
    drafts: [...codeDrafts], runs: [...runsOpen], steps: [...openSteps], checks: [...openChecks],
    editing: $$(".code.editing", box).map((b) => { const t = b._edit && b._edit.ta, s = $(".ce-scroll", b); return { ...blocks(".code.editing").find((x) => x.n === b.dataset.code && x.i === Number(b.closest(".msg").dataset.index)), from: t ? t.selectionStart : 0, to: t ? t.selectionEnd : 0, top: s ? s.scrollTop : 0, left: s ? s.scrollLeft : 0, on: t === a }; }),
    pages: blocks('.previewing[data-preview="manual"]'), long: blocks(".code.open"),
    unfolded: $$(":scope > .msg.user", box).filter((el) => $('[data-msg-act="unfold"]', el) && !$(".bubble", el).classList.contains("folded")).map((el) => Number(el.dataset.index)),
    words: $$("input[id], textarea[id]").filter((x) => x.id !== "prompt" && /^(text|search|textarea)$/.test(x.type) && x.dataset.setting === undefined && !x.closest(".overlay, #head-maker, #lib-add") && x.value.trim()).map((x) => [x.id, x.value]),
    lib: { status: lib.status, open: [...lib.open] },
  };
}
// The page before this one left something: in this window, or, when an update closed the Mac app's window and
// opened a new one, with Chimera (live_left.go).
function livePutBack() {
  let left = null;
  try { left = JSON.parse(sessionStorage.getItem(LIVE_LEFT) || "null"); sessionStorage.removeItem(LIVE_LEFT); } catch { /* private mode */ }
  live.given = !window.chimeraApp ? null : api("POST", "/api/live/take").catch(() => null).then((theirs) => { if (!left) liveGive(theirs); });
  if (left) liveGive(left);
}
// As Chimera quits to be brought up to date, a window that goes with it leaves its words there.
function liveHandOver() {
  if (window.chimeraApp && (live.bye === "update" || live.bye === "newer") && S) api("POST", "/api/live/leave", liveLeft()).catch(() => {});
}
function liveGive(left) {
  if (!left || !(Date.now() - left.at < 600000) || !left.chat) return;
  live.back = left;
  const p = $("#prompt"), c = left.chat;
  if (!p.value) p.value = left.text || "";
  if (p.value === left.text) p.setSelectionRange(left.from, left.to);
  if (c.fresh || !c.id) Object.assign(chat, { fresh: !!c.fresh, folder: c.folder || "", group: c.group || "", noNotes: !!c.noNotes, docs: c.docs || [], noWeb: !!c.noWeb, vmcWanted: !!c.vmcWanted });
  else if (c.model) chatModels.set(c.id, c.model);
  chat.vmcPendingFor = left.pending || "";
  if (left.picked) { chat.selecting = true; chat.selected = new Set(left.picked); }
  for (const [key, d] of left.drafts || []) codeDrafts.set(key, d);
  for (const [set, list] of [[runsOpen, left.runs], [openSteps, left.steps], [openChecks, left.checks]]) for (const x of list || []) set.add(x);
  if (left.lib) { lib.status = left.lib.status || ""; (left.lib.open || []).forEach((id) => lib.open.add(id)); }
  if (left.view && left.view !== view && $(`#view-${left.view}`)) setView(left.view);
  else if (view === "library") liveLibrary();
  if (view !== "chat") liveBackIn();
  liveWordsBack(left.words || [], 0, view === "chat" ? "" : left.focus);
}
// The chat the page before had open, for enterChat, which opens the newest one otherwise.
function liveChatBefore() {
  const id = live.back && live.back.chat && live.back.chat.id;
  return chat.sessions.some((s) => s.id === id) ? id : "";
}
// The chat page is up again (enterChat's end), or another page is: your place, and what was opened in it.
async function liveBackIn() {
  const left = live.back;
  if (!left) return;
  if (view !== "chat") { // held there while its lists come, for five seconds, unless you've gone on
    const t = live.touched, page = document.scrollingElement;
    const put = (n) => { if (view !== left.view || live.touched !== t) return; page.scrollTop = left.top; if (n < 50) setTimeout(put, 100, n + 1); };
    put(0);
    return;
  }
  live.back = null;
  autosize();
  composeCalls();
  if (typeof typedIn !== "undefined" && $("#prompt").value) typedIn.set($("#prompt"), $("#prompt").value); // still yours to lose (unsaved.js)
  const box = $("#messages"), c = left.chat;
  if (c.id && chat.current === c.id) {
    const msg = (i) => $(`:scope > .msg[data-index="${i}"]`, box);
    const find = (b) => { const el = msg(b.i); return el && (b.path ? $$(".pagefile", el).find((x) => x.dataset.pagePath === b.path) : $(`.code[data-code="${Number(b.n)}"]`, el)); };
    for (const i of left.unfolded || []) { const t = msg(i) && $('[data-msg-act="unfold"]', msg(i)); if (t && $(".bubble", msg(i)).classList.contains("folded")) t.click(); }
    for (const b of left.long || []) { const x = find(b), more = x && $(":scope > .code-more", x); if (x && more && !x.classList.contains("open")) more.click(); }
    for (const b of left.pages || []) { const x = find(b); if (x && !x.classList.contains("previewing")) showPreview(x); }
    const put = () => { const el = left.place && msg(left.place.i); if (el) box.scrollTop += el.getBoundingClientRect().top - box.getBoundingClientRect().top - left.place.y; };
    put();
    for (const e of left.editing || []) {
      const x = find(e);
      if (!x) continue;
      await editCode(x);
      const t = x._edit && x._edit.ta, s = $(".ce-scroll", x);
      if (!t) continue;
      t.setSelectionRange(e.from, e.to);
      if (s) { s.scrollTop = e.top; s.scrollLeft = e.left; }
      if (e.on) liveCaret(t, e.from, e.to); else t.blur();
    }
    if ((left.editing || []).length) $("#toast").classList.remove("show"); // "your changes are still here" goes without saying
    put(); // the code opened above it may be taller now
    $("#to-bottom").hidden = !left.down;
  }
  if ((left.editing || []).some((e) => e.on)) return;
  const p = $("#prompt"), on = (left.focus && document.getElementById(left.focus)) || p;
  on.focus({ preventScroll: true });
  if (on === p && p.value === left.text) liveCaret(p, left.from, left.to);
}
// A caret that was put back stays there till you type or click. A new window of the Mac app takes its page up once
// all of it has come, and WebKit then moves the caret to the start.
function liveCaret(box, from, to) {
  const t = live.touched, words = box.value;
  const hold = () => {
    if (live.touched !== t || box.value !== words || document.activeElement !== box) { document.removeEventListener("selectionchange", hold); return; }
    if (box.selectionStart !== from || box.selectionEnd !== to) box.setSelectionRange(from, to);
  };
  document.addEventListener("selectionchange", hold);
  setTimeout(() => document.removeEventListener("selectionchange", hold), 20000);
}
// The words of the page's other boxes (a search, a line for your memory), once each box is there, and the focus in
// the one that had it.
function liveWordsBack(words, n, focus) {
  const rest = words.filter(([id, text]) => {
    const x = document.getElementById(id);
    if (!x) return true;
    if (!x.value) { x.value = text; x.dispatchEvent(new Event("input", { bubbles: true })); }
    if (id === focus && document.activeElement === document.body) x.focus({ preventScroll: true });
    return false;
  });
  if (rest.length && n < 20) setTimeout(() => liveWordsBack(rest, n + 1, focus), 250);
}
