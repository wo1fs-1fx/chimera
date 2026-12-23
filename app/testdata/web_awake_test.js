// Run by web_awake_test.go with Node: the page draws only what's seen (web/awake.js, and its parts in the 3D logo's player,
// app.js and phone.js). The page's own code runs here on stand-ins that count what's asked of them.
"use strict";
const fs = require("fs"), path = require("path");
const web = path.join(__dirname, "..", "web"), read = (f) => fs.readFileSync(path.join(web, f), "utf8");
let fails = 0, checks = 0;
const waits = []; // checks that take a moment
const same = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };
const app = read("app.js"), phone = read("phone.js");
// The code from one marker to the end of another.
const cut = (text, from, to) => { const a = text.indexOf(from), b = text.indexOf(to, a); if (a < 0 || b < 0) throw new Error(`the page has no ${JSON.stringify(a < 0 ? from : to)}`); return text.slice(a, b + to.length); };

// ---------- awake.js: whether it's seen, and the logo's clips ----------
function page({ hidden = false, view = "network" } = {}) {
  const p = { classes: new Set(), on: null, marks: [] };
  const document = { get hidden() { return p.hidden; }, documentElement: { classList: { toggle: (c, on) => p.classes[on ? "add" : "delete"](c) } }, addEventListener: (k, f) => { if (k === "visibilitychange") p.on = f; } };
  const ChimeraLogo3D = { mount(el, opt) { const m = { el, asleep: opt.asleep, gone: false, sleep(on) { this.asleep = on; }, destroy() { this.gone = true; } }; p.marks.push(m); return m; } };
  p.hidden = hidden;
  Object.assign(p, new Function("document", "ChimeraLogo3D", "view", `${read("awake.js")}; return { awake, onAwake, mark3d, tendMarks, setText, setProp, setAttr, marks3d, show(v) { view = v; tendMarks(); } };`)(document, ChimeraLogo3D, view));
  p.turn = (on) => { p.hidden = !on; p.on(); };
  return p;
}
{
  const p = page(), told = [];
  p.onAwake((on) => told.push(on));
  same([p.awake(), [...p.classes]], [true, []], "a page that's seen");
  p.turn(false); same([p.awake(), [...p.classes], told], [false, ["asleep"], [false]], "put away: every animation stands still, and whoever asked is told");
  p.turn(true); same([p.awake(), [...p.classes], told], [true, [], [false, true]], "seen again");
  same([...page({ hidden: true }).classes], ["asleep"], "one that opens behind the others stands still from the start");
}
{
  const p = page(), sw = { isConnected: true }, early = { isConnected: false };
  const a = p.mark3d(sw, {}, "network"), c = p.mark3d({ isConnected: true }, {}), b = p.mark3d({ isConnected: true }, {}, "chat");
  const asleep = () => [a, b, c].map((m) => m.asleep);
  same(asleep(), [false, true, false], "a clip plays in the view that shows, and where it's in none");
  p.show("chat"); same(asleep(), [true, false, false], "another view: the clips of the first stop, its own go on");
  p.turn(false); same(asleep(), [true, true, true], "nobody sees the page: none plays");
  p.turn(true); same(asleep(), [true, false, false], "seen again, only those in sight go on");
  const d = p.mark3d(early, {}); p.tendMarks(); same(d.gone, false, "a clip whose message is still being put together stays");
  early.isConnected = true; p.tendMarks(); early.isConnected = false; p.tendMarks();
  same([d.gone, p.marks3d.size], [true, 3], "one whose message has gone is let go of");
  // An empty chat's, and then a message is sent: nothing else happened between the two.
  const el = { isConnected: false }, e = p.mark3d(el, {}, "chat");
  el.isConnected = true;
  waits.push(new Promise((ok) => setTimeout(ok, 5)).then(() => { el.isConnected = false; p.tendMarks(); same([e.gone, p.marks3d.size], [true, 3], "also when nobody looked while it was there"); }));
}
{
  const p = page(), wrote = [], el = { get textContent() { return this.t; }, set textContent(v) { wrote.push(v); this.t = v; }, t: "4 shared", get hidden() { return this.h; }, set hidden(v) { wrote.push(v); this.h = v; }, h: false, a: { title: "x" }, getAttribute(k) { return k in this.a ? this.a[k] : null; }, setAttribute(k, v) { wrote.push([k, v]); this.a[k] = v; } };
  p.setText(el, "4 shared"); p.setProp(el, "hidden", false); p.setAttr(el, "title", "x"); same(wrote, [], "what's there already isn't written again");
  p.setText(el, 5); p.setAttr(el, "title", 7); p.setProp(el, "hidden", true); same(wrote, ["5", ["title", "7"], true], "what's another is");
}

// ---------- the mark while a reply is on its way ----------
{
  const code = cut(app, "const THINK_CLIPS", ";") + cut(app, "function syncMark(s, on) {", "\n}\n") + "return syncMark;";
  const run = async (reduced) => {
    const played = [], ends = [], s = { isConnected: true };
    // A still's play is over at once, as the player says it; a page that went on by that would never come out of it.
    const p = { reduced, destroy() {}, play(n) { played.push(n); if (played.length > 40) return new Promise(() => {}); return reduced ? Promise.resolve() : new Promise((ok) => ends.push(ok)); } };
    const sync = new Function("can3d", "L3D", "MARK2D", "mark3d", code)(true, "", "", () => p), rest = () => new Promise((ok) => setImmediate(ok));
    sync(s, true); await rest(); const first = played.length;
    for (let i = 0; i < 4 && ends.length; i++) { ends.shift()(); await rest(); }
    sync(s, false); if (ends.length) ends.shift()(); await rest();
    return [first, played];
  };
  waits.push(run(false).then((got) => same(got, [1, ["logo_roll_loop", "logo_spin_loop", "sw_connecting_loop", "sw_draining_loop", "logo_roll_loop"]], "its clips one after another, each as the one before has ended")));
  waits.push(run(true).then((got) => same(got, [1, ["logo_roll_loop"]], "less motion asked for: one still, and the page goes on")));
}

// ---------- the 3D logo's player: asleep, nothing plays ----------
function player(opt) {
  const L = { clock: [], videos: [] };
  const element = (tag) => {
    const e = { tagName: tag.toUpperCase(), style: {}, dataset: {}, classList: { add() {} }, attrs: {}, currentTime: 0, paused: true, ended: false, setAttribute(k, v) { this.attrs[k] = v; }, removeAttribute() {}, addEventListener() {}, canPlayType: () => "probably", load() {}, appendChild(c) { c.parentNode = this; }, removeChild() {} };
    if (tag === "video") { Object.assign(e, { play() { this.paused = false; return Promise.resolve(); }, pause() { this.paused = true; }, requestVideoFrameCallback(f) { L.clock.push(f); } }); L.videos.push(e); }
    return e;
  };
  const window = { matchMedia: () => ({ matches: false }), getComputedStyle: () => ({ position: "absolute" }) };
  new Function("window", "document", "navigator", "Image", "setTimeout", read("chimera-3d/chimera-logo-3d.js"))(window, { createElement: element }, { userAgent: "Chrome/147" }, function () { return element("img"); }, (f) => L.clock.push(f));
  L.p = window.ChimeraLogo3D.mount(element("div"), { base: "", ...opt });
  L.tick = () => { for (const f of L.clock.splice(0)) f(); };
  L.playing = () => L.videos.filter((v) => !v.paused).map((v) => v.src.replace(/^webm\/|\.webm$/g, ""));
  L.top = () => L.p.top.src.replace(/^(webm|stills)\/|\.(webm|png)$/g, "");
  L.end = () => { L.p.top.paused = true; L.p.top.ended = true; L.p.top.onended(); L.p.top.ended = false; };
  L.tick();
  return L;
}
{
  const L = player({ state: "connected" });
  same(L.playing(), ["sw_connected_idle"], "awake: the state's loop plays");
  L.p.top.currentTime = 2.4; L.p.sleep(true); same([L.playing(), L.top()], [[], "sw_connected_idle"], "asleep: it stops where it is, still in sight");
  L.p.sleep(false); same([L.playing(), L.p.top.currentTime], [["sw_connected_idle"], 2.4], "awake again it goes on from there: no jump");
  L.p.sleep(true).setState("connected"); L.p.sleep(false); same([L.playing(), L.p.top.currentTime], [["sw_connected_idle"], 2.4], "the same state told meanwhile changes nothing");
  L.p.sleep(true).setState("busy"); L.tick(); same(L.playing(), [], "a state that changes while nobody looks plays nothing");
  L.p.sleep(false); L.tick(); same([L.playing(), L.top()], [["sw_busy_loop"], "sw_busy_loop"], "awake, it's in that state at once");
  L.p.setState("draining"); same(L.top(), "sw_connected_to_draining", "awake, a change is seen happen");
  L.tick(); L.p.sleep(true); same(L.playing(), [], "asleep in the middle of one"); L.p.sleep(false); same(L.playing(), ["sw_connected_to_draining"], "it goes on");
  L.end(); L.tick(); same(L.top(), "sw_draining_loop", "and ends in its state's loop");
  L.p.setState("disconnected"); L.tick(); L.p.sleep(true).setState("connected"); L.p.sleep(false); L.tick();
  same([L.playing(), L.top()], [["sw_connected_idle"], "sw_connected_idle"], "a change it was in the middle of, overtaken while asleep");
  L.p.destroy(); L.p.sleep(true); L.p.sleep(false); same(L.playing(), [], "one that's gone stays gone");
}
{
  const L = player({ state: "connected", format: "webp" }); // (its pictures can't be stopped, and tell the time by a clock)
  L.p.setState("paused").sleep(true); L.p.setState("connected"); const top = L.top(); L.tick(); L.tick(); same(L.top(), top, "one that's overtaken does nothing more, even as its time runs out");
}
{
  const L = player({ state: "paused", asleep: true });
  same([L.playing(), L.top()], [[], "sw_paused"], "mounted where nobody can see it: its picture, nothing playing");
  L.p.setState("connecting"); L.p.sleep(false); L.tick(); same(L.playing(), ["sw_connecting_loop"], "then its loop, once it's seen");
}
{
  const L = player({ state: null, asleep: true });
  L.p.play("logo_spin_loop", { loop: true }); L.tick(); same([L.playing(), L.top()], [[], "logo_spin_loop"], "a clip asked for while asleep waits at its first frame");
  L.p.sleep(false); same(L.playing(), ["logo_spin_loop"], "and plays once it's seen");
}

// ---------- render: the view that shows, and nothing while nobody looks ----------
// Any name the page's code uses and this doesn't give is a function that counts its calls.
function drawing() {
  const d = { calls: [], subs: [], on: true };
  const known = { S: null, view: "network", modelsTab: "mine", drv: { view: null }, cab: { view: null }, paintLate: new Set(), localStorage: { setItem() {} }, awake: () => d.on, onAwake: (f) => d.subs.push(f), $$: () => [], $: () => null };
  const env = new Proxy(known, { has: (t, k) => typeof k === "string", get: (t, k) => (k === Symbol.unscopables ? undefined : k in t ? t[k] : k in globalThis ? globalThis[k] : (...a) => { d.calls.push(k); return a; }) });
  d.known = known;
  Object.assign(d, new Function("env", `with (env) { ${cut(app, "function setView(v) {", "\n}\n")} ${cut(app, "let drawn = false, drawLate = false;", "\nfunction renderView() {")}${cut(app, "\nfunction renderView() {", "\n}\n").replace("\nfunction renderView() {", "")} return { render, setView }; }`)(env));
  d.did = () => d.calls.splice(0);
  d.turn = (on) => { d.on = on; d.subs.forEach((f) => f(on)); };
  return d;
}
const OF = { network: ["renderDeck", "renderRack", "renderHelp", "renderMine"], models: ["renderModels"], chat: [], library: [], activity: ["renderActivity"], settings: ["renderSettings"] };
const everyone = Object.values(OF).flat(), views = (did) => did.filter((k) => everyone.includes(k));
{
  const d = drawing(); d.render(); same(d.did(), [], "before there's a state there's nothing to draw");
  d.known.S = {};
  d.render(); d.did();
  for (const v of Object.keys(OF)) {
    d.known.view = v; d.render(); const did = d.did();
    same(views(did), OF[v], `news while ${v} shows draws ${v}`);
    same([did.includes("renderBar"), did.includes("refreshPickers")], [true, v === "chat"], `the bar always, the message box's lists only in the chat (${v})`);
  }
  d.known.view = "network"; d.setView("activity"); same(views(d.did()), OF.activity, "a view that's opened is drawn with what changed meanwhile");
  d.known.drv.view = {}; d.setView("models"); same(d.did().includes("renderDrives"), true, "the drives once they've been listed");
}
{
  const d = drawing(); d.known.S = {}; d.known.view = "settings"; d.render(); d.did();
  d.turn(false); d.did(); d.render(); d.render(); d.render(); same(d.did(), [], "nobody looks: three pieces of news, nothing drawn");
  d.turn(true); same(d.did().filter((k) => k === "renderSettings"), ["renderSettings"], "seen again, it's drawn once");
  d.turn(false); d.turn(true); same(views(d.did()), [], "with no news meanwhile it isn't");
}
{
  const d = drawing(); d.known.S = {}; d.on = false; d.render(); same(views(d.did()), OF.network, "a page that opens behind the others is drawn once all the same");
  d.render(); same(d.did(), [], "and then no more");
}

// ---------- a reply being written while another view shows ----------
{
  const box = { scrollHeight: 1000, scrollTop: 300, clientHeight: 500 }, el = { isConnected: true }, m = { status: "pending" }, filled = [], frames = [], known = { view: "chat" }, bottom = { hidden: true };
  const env = new Proxy(known, { has: (t, k) => k in t });
  const { painter, paintLate } = new Function("env", "$", "requestAnimationFrame", "performance", `with (env) { ${cut(app, "const paintLate = new Set();", ";")} ${cut(app, "function painter(el, m, fill) {", "\n}\n")} return { painter, paintLate }; }`)(env, (s) => (s === "#messages" ? box : bottom), (f) => (frames.push(f), frames.length), { now: () => 0 });
  const paint = painter(el, m, () => filled.push(m.status)), frame = () => frames.splice(0).forEach((f) => f());
  paint(); paint(); frame(); same(filled.splice(0), ["pending"], "in the chat it's drawn, once a frame");
  known.view = "models"; paint(); frame(); paint(); frame(); same([filled.splice(0), paintLate.size], [[], 1], "while another view shows it isn't");
  known.view = "chat"; box.scrollTop = 120; for (const draw of [...paintLate]) draw(true); same([filled.splice(0), paintLate.size, box.scrollTop], [["pending"], 0, 120], "the chat opened again: drawn at once, and you're where you were");
  known.view = "network"; paint(); frame(); m.status = "done"; paint(); frame(); same([filled.splice(0), paintLate.size], [["done"], 0], "one that ends meanwhile is finished, wherever you are");
  m.status = "pending"; paint(); frame(); el.isConnected = false; known.view = "chat"; for (const draw of [...paintLate]) draw(true); same([filled, paintLate.size], [[], 0], "one of a chat you've left since isn't drawn");
}

// ---------- Settings → Your phone: its countdown (a phone that pairs comes by itself, live.js) ----------
{
  const known = { on: true, left: 90, paces: [], stopped: 0 }, phoneUI = { data: null, timer: 0 }, PHONE = { remote: false }, subs = [];
  const env = new Proxy({ view: "settings" }, { has: (t, k) => k in t });
  const src = `with (env) { ${cut(phone, "function phoneWatch() {", "onAwake(phoneWatch);")} return { phoneWatch, setView: (v) => setView(v) }; }`;
  const api = new Function("env", "phoneUI", "PHONE", "awake", "onAwake", "phoneLeft", "setInterval", "clearInterval", "drawPhone", "$", "setView", src)(env, phoneUI, PHONE, () => known.on, (f) => subs.push(f), () => ({ left: known.left, text: "" }),
    (f, ms) => (known.paces.push(ms), known.paces.length), () => { known.stopped++; }, () => {}, () => null, (v) => { env.view = v; });
  const ticks = (data, over = {}) => { Object.assign(known, { on: true, left: 90 }, over); phoneUI.data = data; api.phoneWatch(); return !!phoneUI.timer; };
  const code = { on: true, code: "123456" };
  same(ticks(null), false, "before it knows"); same([ticks(code), known.paces], [true, [1000]], "a code counting down: every second");
  ticks(code); same(known.paces.length, 1, "it goes on: nothing is started again");
  same(ticks(code, { left: 0 }), false, "one that's over"); same(ticks({ on: true }), false, "phones may use Chimera, and no code"); same(ticks({ on: false }), false, "they may not");
  ticks(code); known.on = false; subs.forEach((f) => f(false)); same(!!phoneUI.timer, false, "nobody sees the page: not at all"); known.on = true; subs.forEach((f) => f(true)); same(!!phoneUI.timer, true, "seen again: it goes on");
  api.setView("chat"); same(!!phoneUI.timer, false, "another view: not at all"); api.setView("settings"); same(!!phoneUI.timer, true, "Settings again");
  PHONE.remote = true; api.phoneWatch(); same(!!phoneUI.timer, false, "on a phone, whose Settings has none of this, never");
}

// ---------- the drives' list ----------
{
  const known = { on: true, asked: 0, ticking: 0 }, drv = { timer: 0 }, subs = [];
  const drivePoll = new Function("drv", "awake", "onAwake", "loadDrives", "setInterval", "clearInterval", `${cut(app, "function drivePoll(on) {", "\n}\n")} ${cut(app, "onAwake(() => drivePoll(", ";")} return drivePoll;`)(drv, () => known.on, (f) => subs.push(f), () => { known.asked++; }, () => { known.ticking++; return 7; }, (t) => { if (t) known.ticking--; });
  drivePoll(true); same([known.asked, known.ticking], [1, 1], "Models → Advanced: asked at once, then again and again");
  known.on = false; subs.forEach((f) => f()); same([known.asked, known.ticking], [1, 0], "nobody looks: not asked");
  known.on = true; subs.forEach((f) => f()); same([known.asked, known.ticking], [2, 1], "seen again: at once");
  drivePoll(false); subs.forEach((f) => f()); same([known.asked, known.ticking], [2, 0], "elsewhere: not at all, seen or not");
}

Promise.all(waits).then(() => {
  console.log(`${checks - fails} of ${checks} checks passed`);
  if (fails) process.exit(1);
});
