// Run by web_live_test.go with Node, given what a window really heard while a made-up network changed (the events,
// and the state after each). Checks web/live.js: what a window puts into its state, what it asks for again and
// when, how it finds what changed in the open chat, when it lets go of its connection and gets one again, and
// when it opens itself again for a newer Chimera.
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const web = (f) => fs.readFileSync(path.join(__dirname, "..", "web", f), "utf8");
const app = web("app.js");
const line = (p) => { const l = app.split("\n").find((x) => x.startsWith(p)); if (!l) throw new Error(`app.js has moved: no line starting ${JSON.stringify(p)}`); return l; };
const fn = (from) => { const i = app.indexOf(from), j = app.indexOf("\n}\n", i); if (i < 0 || j < i) throw new Error(`app.js has moved: no ${from}`); return app.slice(i, j + 3); };
let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };
const sorted = (v) => (Array.isArray(v) ? v.map(sorted) : v && typeof v === "object" ? Object.fromEntries(Object.keys(v).sort().map((k) => [k, sorted(v[k])])) : v);
const same = (got, want, what) => { const a = JSON.stringify(sorted(got)), b = JSON.stringify(sorted(want)); check(a === b, `${what}: ${a === undefined ? a : a.slice(0, 300)}, not ${b.slice(0, 300)}`); };

// A page: live.js as it is, with a clock that goes only when it's told to, a stream that says what it's told to say,
// and next to nothing on the screen.
function page(more = {}) {
  let now = 1e12, n = 0, put = 0; // put: how far the computer's clock was put forward or back
  const timers = new Map(), heard = {}, streams = [], log = [];
  const at = (f, ms = 0) => { timers.set(++n, { f, at: now + ms }); return n; };
  const listen = (type, f) => { (heard[type] = heard[type] || []).push(f); };
  class EventSource {
    constructor(url) { this.url = url; this.on = {}; this.readyState = 0; streams.push(this); if (more.down) at(() => this.lost(), 5); }
    lost() { if (!this.closed) this.onerror(); }
    addEventListener(type, f) { this.on[type] = f; }
    close() { this.closed = true; }
    say(type, data) { this.on[type]({ data: JSON.stringify(data) }); }
  }
  const gone = { hidden: true }, prompt = { id: "prompt", value: "", selectionStart: 0, selectionEnd: 0 }, store = new Map(), body = { tagName: "BODY", matches: () => false };
  const on = new Set(more.remote ? ["remote"] : []);
  const els = { "#gone": gone, "#prompt": prompt, 'meta[name="chimera-build"]': { content: more.build || "one" } };
  const box = {
    console: { warn: (...x) => log.push(["warn", ...x.map(String)]) }, setTimeout: at, clearTimeout: (id) => timers.delete(id), EventSource, AbortController, performance: { now: () => now - 1e12 + 5000 }, navigator: {}, CSS: { escape: (s) => s },
    document: { hidden: false, body, activeElement: body, hasFocus: () => true, addEventListener: listen, documentElement: { classList: { contains: (c) => on.has(c) } }, scrollingElement: { scrollTop: 0 } },
    addEventListener: listen, matchMedia: () => ({ matches: false }),
    sessionStorage: { getItem: (k) => (store.has(k) ? store.get(k) : null), setItem: (k, v) => { if (more.full) throw new Error("full"); store.set(k, v); }, removeItem: (k) => store.delete(k) },
    location: { reload: () => log.push(["reload"]), replace: (u) => log.push(["goes to", u]) }, fetch: async () => ({ json: async () => ({ paired: more.paired !== false }) }),
    S: null, view: "network", chat: { current: null, sessions: [], groups: [], files: [], stream: null, busy: null, uploadCtl: null, selected: new Set() }, skillDlg: null, edit3d: null,
    skills: {}, styles: {}, docs: {}, shelf: {}, lib: { open: new Set(), full: {} }, rail: { open: false }, notesFile: {}, codeDrafts: new Map(), runsOpen: new Set(), openSteps: new Set(), openChecks: new Set(), chatModels: new Map(), streamSeq: 0,
    $: (q) => els[q] || null, $$: () => [], render: () => log.push(["render"]), renderRack: () => log.push(["rack"]), fillLoads: () => log.push(["loads"]), awayWords: (d) => (d.elsewhere >= 50 ? "Busy with other work" : ""), deviceStatus: (d) => ({ text: d.online ? "Online" : `Offline ${d.last_seen_sec}` }),
    api: async (...x) => { log.push(["api", ...x]); return null; }, toast: (...x) => log.push(["toast", ...x]), railSoon() {}, composeCalls: () => log.push(["calls"]),
  };
  box.myApps = { list: null, busy: false };
  box.programs = { list: null, busy: false };
  for (const what of ["Sessions", "Skills", "Styles", "Docs", "Shelf", "Library", "Phone", "Allowed", "Apps", "Undos", "Programs"]) box[`load${what}`] = async () => { log.push([what.toLowerCase()]); if (more[what]) await more[what](); };
  box.window = box;
  Object.assign(box, more.box);
  const ctx = vm.createContext(box);
  vm.runInContext("Date.now = () => __now();", Object.assign(ctx, { __now: () => now + put }));
  vm.runInContext([line("const fmtNum = "), line("const plural = "), line("const isCodePart = "), "const deviceLabel = (d) => d, ctxNum = String, fmtCredits = String;", fn("function messageParts("), fn("function fmtDur("), fn("function toolCalls("), fn("function metaText("), fn("function runWords(")].join("\n"), ctx);
  vm.runInContext(web("live.js"), ctx);
  const rested = async () => { for (let i = 0; i < 20; i++) await Promise.resolve(); };
  return {
    box, gone, els, store, log, streams, on: heard, run: (code) => vm.runInContext(code, ctx),
    fire: (type, ev = {}) => (heard[type] || []).forEach((f) => f(ev)),
    last: () => streams[streams.length - 1], clock: (ms) => { put += ms; },
    took: (what) => { const out = log.filter((x) => what.includes(x[0])).map((x) => x[0]); log.length = 0; return out; },
    down: (v) => { more.down = v; if (v) streams[streams.length - 1].lost(); }, // Chimera isn't there, or is again
    async idle(ms) { for (const end = now + ms; now < end;) { await this.pass(Math.min(15000, end - now)); if (!this.last().closed && this.last().on.ping) this.last().say("ping", 1); } }, // the clock, with Chimera there
    async pass(ms) { // the clock goes on, and what falls due is done in its turn
      const end = now + ms;
      await rested();
      for (;;) {
        const due = [...timers].filter(([, t]) => t.at <= end).sort((a, b) => a[1].at - b[1].at)[0];
        if (!due) break;
        timers.delete(due[0]); now = Math.max(now, due[1].at); due[1].f();
        await rested();
      }
      now = end; await rested();
    },
  };
}
const KINDS = ["chats", "groups", "skills", "styles", "docs", "shelf", "library", "phones", "notes", "grants", "apps", "undos", "programs"];
const rev = (more = {}) => ({ boot: "b1", built: "one", all: true, n: Object.fromEntries(KINDS.map((k) => [k, 1])), ...more });

(async () => {
  // ---------- the state: what Chimera says, put in piece by piece, is the state itself ----------
  const given = process.argv[2] ? JSON.parse(fs.readFileSync(process.argv[2], "utf8")) : [];
  check(given.length > 6 && new Set(given.map((g) => g.event)).size === 3, `what a window heard: ${given.map((g) => g.event)}`);
  {
    const p = page({ build: ((given[0] || {}).state || {}).built });
    p.box.view = "network";
    p.run("connectStream()");
    let kept = 0;
    for (const g of given) {
      const before = p.box.S;
      p.last().say(g.event, g.data);
      same(p.box.S, g.state, `after ${g.what}`);
      if (g.event === "part") for (const k of Object.keys(before)) if (!(k in (g.data.set || {})) && k !== "network" && p.box.S[k] === before[k]) kept++;
      if (g.event === "load") check(p.box.S === before && p.box.S.network.devices === before.network.devices, `${g.what}: the same state, with its numbers changed in place`);
    }
    check(kept > 100, `what didn't change stays the same object (${kept})`);
    p.log.length = 0;
    p.box.S = { network: { devices: [{ id: "a", online: true, load: { gpu: 1 } }, { id: "b", last_seen_sec: 9 }] } };
    p.last().say("load", { a: { load: { gpu: 3 }, last_seen_sec: 0 } });
    same(p.took(["render", "rack", "loads"]), ["loads"], "numbers alone are filled in");
    p.last().say("load", { a: { load: { gpu: 90 }, elsewhere: 80, last_seen_sec: 0 } });
    same(p.took(["render", "rack", "loads"]), ["rack"], "a row whose words change is drawn");
    p.box.view = "chat";
    p.last().say("load", { b: { last_seen_sec: 60 }, gone: { last_seen_sec: 1 } });
    same([p.took(["render", "rack", "loads"]), p.box.S.network.devices[1]], [[], { id: "b", last_seen_sec: 60 }], "not while another page shows");
    p.box.view = "network"; p.run("liveEntered('network')");
    same(p.took(["rack"]), ["rack"], "but as it's opened");
    p.run("liveEntered('network')");
    same(p.took(["rack"]), [], "once");
  }

  // ---------- what's asked for again ----------
  {
    const p = page(), moved = (had, r, open) => p.run(`(${JSON.stringify([had, r, open])})`) && p.box.__m(had, r, open);
    p.run("__m = liveMoved");
    const had = { boot: "b1", n: rev().n };
    same(moved({ boot: "", n: {} }, rev(), "c1"), { kinds: KINDS, open: true }, "a page that has just opened: everything");
    same(moved(had, rev(), "c1"), { kinds: [], open: false }, "connected again with nothing changed: nothing");
    same(moved(had, rev({ n: { ...had.n, chats: 4, docs: 2 } }), "c1"), { kinds: ["chats", "docs"], open: true }, "connected again after a chat and the docs changed");
    same(moved(had, rev({ boot: "b2" }), ""), { kinds: KINDS, open: false }, "another run of Chimera counts anew: everything");
    same(moved(had, { boot: "b1", n: { chats: 5 }, chats: { c2: 5 } }, "c1"), { kinds: ["chats"], open: false }, "another chat changed");
    same(moved(had, { boot: "b1", n: { chats: 5 }, chats: { c1: 5, c2: 4 } }, "c1"), { kinds: ["chats"], open: true }, "the open one did");
  }
  {
    let slow = null;
    const p = page({ Docs: () => new Promise((r) => { slow = r; }) }), asked = ["sessions", "skills", "styles", "docs", "shelf", "library", "phone"];
    p.box.view = "library";
    p.run("connectStream()");
    p.last().say("state", { built: "one", network: {} });
    p.last().say("rev", rev());
    await p.pass(150);
    same(p.took(asked), [], "changes are gathered first");
    await p.pass(100);
    same(p.took(asked).sort(), ["docs", "library", "shelf", "skills", "styles"], "then what the page shows is asked for");
    p.last().say("rev", { boot: "b1", built: "one", n: { docs: 2, shelf: 2, chats: 2 } });
    await p.pass(250);
    same(p.took(asked), [], "not again right away");
    await p.pass(1000);
    same(p.took(asked), ["shelf"], "but a little later; docs is still being asked for, and the chats aren't on the page");
    slow(); await p.pass(1000);
    same(p.took(asked), ["docs"], "docs once more after that");
    slow(); await p.pass(2000);
    same(p.took(asked), [], "and then it's quiet");
    p.box.view = "chat"; p.run("liveEntered('chat')");
    await p.pass(1000);
    same(p.took(asked), [], "the chat page asks for its list as it's opened");
    for (const [what, start, stop] of [
      ["a title being typed", () => { p.els[".rename"] = {}; }, () => { delete p.els[".rename"]; }],
      ["an open menu", () => { p.els["#menu"] = {}; }, () => { delete p.els["#menu"]; }],
      ["a chat being dragged", () => p.fire("dragstart", { target: { closest: () => true } }), () => p.fire("dragend")],
    ]) {
      start();
      p.last().say("rev", { boot: "b1", built: "one", n: { groups: 9 } });
      await p.pass(3000);
      same(p.took(asked), [], `the list waits for ${what}`);
      stop(); await p.pass(700);
      same(p.took(asked), ["sessions"], `and comes after ${what}`);
    }
    p.els["#prompt"].value = "/pla"; p.last().say("rev", { boot: "b1", built: "one", n: { skills: 3 } });
    await p.pass(3000);
    same([p.took(["skills", "calls"]), p.box.skills.loaded], [["calls"], false], "in a chat the skills are read again when a name is typed");
    p.took(["allowed", "apps"]);
    p.box.view = "settings"; p.last().say("rev", { boot: "b1", built: "one", n: { phones: 3, chats: 3 } });
    await p.pass(1000);
    same(p.took([...asked, "allowed", "apps"]).sort(), ["allowed", "apps", "phone"], "Settings shows the phones, and what was due there since the page opened");
    p.last().say("rev", { boot: "b1", built: "one", n: { grants: 4 } });
    await p.pass(1000);
    same(p.took(["allowed", "apps", "phone"]), ["allowed"], "a yes taken back in another window");
    p.box.myApps.busy = true; p.last().say("rev", { boot: "b1", built: "one", n: { apps: 5 } });
    await p.pass(1500);
    same(p.took(["allowed", "apps"]), [], "the apps are being asked for already");
    p.box.myApps.busy = false; await p.pass(600);
    same(p.took(["allowed", "apps"]), ["apps"], "so once more after that");
    p.box.view = "library"; p.fire("pointerdown"); p.last().say("rev", { boot: "b1", built: "one", n: { shelf: 5 } });
    await p.pass(1200);
    same(p.took(asked), [], "nothing is drawn under a button that's pressed");
    p.fire("pointerup"); await p.pass(200);
    same(p.took(asked), ["shelf"], "but once it's let go");
  }

  // ---------- the open chat: what changed in a message ----------
  {
    const p = page();
    p.run("__d = liveDiff; __c = liveCodeOnly; __a = liveAdopt; __u = liveUnsaved");
    const diff = (was, m, want, what) => same(p.box.__d(was, m), want, what);
    const at = "2026-12-01T10:00:00Z", later = "2026-12-01T10:01:00Z";
    const asked = { role: "user", content: "Hi", at }, saved = { role: "assistant", content: "A reply.\n\n```js\nlet a = 1;\n```\n", model: "m", device: "Mac", local: true, tokens: 5, at: later };
    const live = { ...saved, gen_id: "g1", at, _pid: 3, files: [], pictures: [], cites: [], rounds: [], error: "", content: `${saved.content}\n` };
    diff(asked, { ...asked, time_line: "[Chimera: …]" }, [], "a line only the model gets");
    diff({ role: "user", content: "Hi" }, asked, [], "a message this page has just sent, as it's saved");
    diff(asked, { ...asked, content: "Hello" }, ["new"], "a changed message");
    diff(asked, { ...asked, doc_hits: [{ n: 1 }] }, ["new"], "what went with it");
    diff(asked, { ...asked, by: "chimera" }, ["new"], "one that Chimera wrote");
    diff(asked, saved, ["new"], "a reply where a message was");
    diff(live, saved, [], "a reply this page saw being written, once it's saved");
    diff(live, { ...saved, gen_id: "g1", status: "pending", content: "A rep" }, ["wait"], "ended here, and not saved yet");
    diff({ ...live, status: "pending", content: "A" }, { ...saved, gen_id: "g1", status: "pending", content: "A rep" }, [], "still being written");
    diff({ ...live, status: "pending", content: "A" }, saved, ["words"], "written while nobody looked");
    diff(live, { ...saved, gen_id: "g2", status: "pending", content: "" }, ["new"], "written again");
    diff(saved, { ...saved, at: "2026-12-01T11:00:00Z" }, ["new"], "another reply in its place");
    diff(saved, { ...saved, rating: 5 }, ["rating"], "a thumb");
    diff({ ...saved, rating: 5 }, { ...saved, rating: 5, rating_sent: true }, ["rating"], "and that it was sent on");
    diff(saved, { ...saved, content: saved.content.replace("1", "2"), as_written: saved.content }, ["code"], "code changed by hand, of the same length");
    diff({ ...saved, content: saved.content.replace("1", "2"), as_written: saved.content }, { ...saved, content: saved.content.replace("1", "3"), as_written: saved.content }, ["code"], "and once more");
    diff({ ...saved, content: saved.content.replace("1", "2"), as_written: saved.content }, saved, ["code"], "and put back");
    diff(saved, { ...saved, content: "Something else." }, ["words"], "other words");
    diff(saved, { ...saved, note: "It ran here." }, ["facts"], "a note");
    diff(saved, { ...saved, page_check: { ok: true } }, ["facts"], "what the play of its page said");
    diff(saved, { ...saved, undos: [{ shown: "Moved 3", undo: "u1" }] }, ["facts"], "the Undo of a reply it's written in place of");
    diff(saved, { ...saved, orchestra: { web: true, pieces: [{ id: "parks", chat: "c9", state: "done", says: "15 of 15 values" }] } }, ["facts"], "what other computers looked up for it");
    diff(saved, { ...saved, cites: [1] }, ["cites"], "what it cited");
    diff(saved, { ...saved, status: "cancelled" }, ["words", "facts"], "stopped");
    diff(saved, { ...saved, error: "It broke.", status: "error" }, ["words", "facts"], "an error");
    diff({ ...saved, files: [{ id: "f1" }] }, { ...saved, files: [{ id: "f2", was: "f1" }] }, ["words"], "a model edited by hand");
    diff({ ...saved, pictures: [{ state: "finding" }] }, { ...saved, pictures: [{ state: "shown", sum: "s" }] }, ["words"], "a picture found");
    diff({ role: "assistant", task_id: "t1", task: { phase: "working" }, at }, { role: "assistant", task_id: "t1", task: { phase: "done" }, at: later }, ["words"], "a long task's card");
    for (const [a, b, want, what] of [
      ["x\n```js\n1\n```\ny", "x\n```js\n2\n3\n```\ny", true, "only its code"], ["x\n```js\n1\n```\ny", "x\n```js\n1\n```\nz", false, "words after it"],
      ["x\n```js\n1\n```", "x\n```py\n1\n```", false, "another language"], ["x\n```js\n1\n```", "x\n```js\n1\n```\n```js\n2\n```", false, "one more block"], ["same", "same", true, "nothing"],
    ]) check(p.box.__c(a, b) === want, `code alone: ${what}`);
    const was = { ...live, status: "", note: "gone" }, keep = was;
    p.box.__a(was, saved);
    check(was === keep && was._pid === 3 && !("gen_id" in was) && !("note" in was) && was.at === later && was.content === saved.content, `the page's message becomes the saved one: ${JSON.stringify(was)}`);
    const row = (m, next) => ({ _m: m, nextElementSibling: next });
    const no = row({ role: "assistant", status: "error", error: "Couldn't send that." }), mine = row({ role: "user", content: "x" }, no);
    same([p.box.__u(mine), p.box.__u(no), p.box.__u(row(asked)), p.box.__u(row({ role: "user", content: "x" }, row({ role: "assistant", gen_id: "g1" }))), p.box.__u(row({ role: "user" }, null))],
      [true, true, false, false, true], "what couldn't be sent is only on this page");
  }

  // ---------- the connection ----------
  {
    const p = page();
    p.run("connectStream()");
    check(p.last().url === "/api/stream?live=1", p.last().url);
    p.last().say("state", { built: "one", network: {} }); p.last().say("rev", rev());
    p.down(true);
    await p.pass(4000);
    check(p.gone.hidden && p.streams.length > 4 && p.streams.length < 8, `lost: tried again at once and then each second, and nothing is said of it (${p.streams.length})`);
    await p.pass(1500);
    check(!p.gone.hidden, "after five seconds it says that Chimera isn't running");
    const n = p.streams.length;
    await p.pass(3600000);
    check(p.streams.length - n < 480, `it goes on trying, ever more seldom (${p.streams.length - n} times in an hour)`);
    const back = () => { p.down(false); p.run("liveConnect()"); p.last().say("state", { built: "one", network: {} }); p.last().say("rev", rev()); };
    back();
    check(p.gone.hidden && p.streams.filter((s) => !s.closed).length === 1, "and takes it back once it is, on one connection");
    // It says why it goes.
    for (const [why, quiet, more] of [["update", 29000, 2000], ["newer", 29000, 2000], ["asked", 1000, 1500], ["signal", 4000, 2000]]) {
      p.last().say("bye", { why });
      p.down(true);
      await p.pass(quiet);
      check(p.gone.hidden, `${why}: nothing is said for ${quiet} ms`);
      await p.pass(more);
      check(!p.gone.hidden, `${why}: then it is`);
      back();
    }
    // A connection that has died without a word.
    const had = p.last();
    await p.idle(300000);
    check(p.last() === had, "one that says something every 15 seconds is kept");
    await p.pass(75000);
    check(p.last() !== had && had.closed, "one that says nothing is let go of");
  }
  {
    const p = page();
    p.run("connectStream()");
    p.last().say("state", { built: "one", network: {} }); p.last().say("rev", rev()); await p.pass(3000);
    p.box.view = "library"; p.run("liveEntered('library')"); await p.idle(3000); p.took(["render"]);
    p.box.document.hidden = true; p.fire("visibilitychange");
    await p.pass(9000);
    check(p.last().url.endsWith("live=1"), "a window that's hidden for a moment listens on");
    p.last().say("rev", { boot: "b1", built: "one", n: { shelf: 2 } });
    await p.pass(900);
    same(p.took(["shelf"]), [], "and asks for nothing");
    await p.pass(200);
    check(p.last().url.endsWith("rest=1") && p.streams.filter((s) => !s.closed).length === 1, "after ten seconds it rests");
    p.last().say("rev", rev({ n: { ...rev().n, shelf: 3, docs: 7 } })); await p.pass(20000);
    same(p.took(["shelf", "docs", "render"]), [], "at rest it asks for nothing");
    p.box.document.hidden = false; p.fire("visibilitychange");
    check(p.last().url.endsWith("live=1"), "seen again it listens");
    p.last().say("state", { built: "one", network: {} }); p.last().say("rev", rev({ n: { ...rev().n, shelf: 3, docs: 7 } })); await p.pass(1500);
    same(p.took(["render", "shelf", "docs", "styles", "skills", "library"]).sort(), ["docs", "render", "shelf", "skills", "styles"], "and catches up on what changed meanwhile, and on the folders nobody looked at, no more");
  }
  { // What changed while it was hidden and still listened, or while Chimera was away, is asked for once it's back.
    const p = page(), asked = ["sessions", "shelf", "skills", "styles"];
    p.box.view = "chat";
    p.run("connectStream()");
    p.last().say("state", { built: "one", network: {} }); p.last().say("rev", rev()); await p.pass(3000); p.took(asked);
    p.box.skills.loaded = true;
    const seen = async (what) => { p.last().say("state", { built: "one", network: {} }); p.last().say("rev", rev({ n: { ...rev().n, chats: 5 } })); await p.pass(1000); same(p.took(asked), ["sessions"], what); };
    p.box.document.hidden = true; p.fire("visibilitychange");
    p.last().say("rev", { boot: "b1", built: "one", n: { chats: 5 } }); await p.pass(3000);
    same(p.took(asked), [], "hidden, a window asks for nothing");
    await p.pass(20000); p.last().say("rev", rev({ n: { ...rev().n, chats: 5 } }));
    p.box.document.hidden = false; p.fire("visibilitychange");
    await seen("a chat that changed before it went to rest is asked for as it's seen again");
    check(p.box.skills.loaded === false, "and the names / calls, once one is typed");
    p.box.document.hidden = true; p.fire("visibilitychange"); await p.pass(20000); p.last().say("rev", rev({ n: { ...rev().n, chats: 5 } })); p.took(asked);
    p.box.document.hidden = false; p.fire("visibilitychange");
    await seen("so is a chat put into the folder while nobody looked, which no count says");
    // The reply it follows may have died with the connection, without a word.
    p.box.chat.current = "c1"; p.run("__again = []; syncOpenChat = async () => { __again.push(live.again); live.again = false; }");
    p.down(true); await p.pass(3000); p.down(false); p.run("liveConnect()");
    p.last().say("state", { built: "one", network: {} }); p.last().say("rev", rev({ n: { ...rev().n, chats: 5 } })); await p.pass(3000);
    same(p.box.__again, [true], "after a lost connection the open chat is asked for once, and its reply followed anew");
  }
  { // The computer's clock put back an hour.
    const p = page(), asked = ["sessions"];
    let over = null;
    p.els["#chat-tree"] = { addEventListener: (type, f) => { if (type === "pointermove") over = f; } };
    p.box.view = "chat";
    p.run("connectStream()");
    p.last().say("state", { built: "one", network: {} }); p.last().say("rev", rev()); await p.pass(3000); p.took(asked);
    over(); p.fire("pointerdown"); await p.pass(1000);
    p.clock(-3600000);
    p.last().say("rev", { boot: "b1", built: "one", n: { chats: 6 } }); await p.pass(2500);
    same(p.took(asked), ["sessions"], "the list goes on with the computer's clock put back");
    p.last().say("rev", { boot: "b1", built: "one", n: { chats: 7 } }); await p.pass(2500);
    same(p.took(asked), ["sessions"], "and the next time");
  }
  {
    const p = page({ remote: true, paired: false });
    p.run("connectStream()");
    p.last().say("state", { built: "one", network: {} });
    p.box.document.hidden = true; p.fire("visibilitychange"); await p.pass(11000);
    check(p.streams.every((s) => s.closed), "a phone that sleeps holds no connection");
    p.box.document.hidden = false; p.fire("visibilitychange");
    p.last().readyState = 2; p.last().onerror(); await p.pass(10);
    same(p.log.filter((x) => x[0] === "goes to"), [["goes to", "/pair"]], "one that isn't paired any more goes to the pairing page");
  }

  // ---------- several windows of one browser ----------
  const browser = () => {
    const held = [], took = (name) => held.filter((l) => l.name === name).length, lines = [];
    class BroadcastChannel { constructor() { lines.push(this); } postMessage(data) { for (const l of lines) if (l !== this) l.onmessage({ data }); } }
    const locks = { // the browser's own, which its windows share
      query: async () => ({ held: held.map((l) => ({ name: l.name })) }),
      request: (name, how, f) => new Promise((ok, no) => {
        const had = held.filter((l) => l.name === name && how.mode !== "shared");
        if (had.length && how.ifAvailable) { ok(f(null)); return; }
        for (const l of had) { held.splice(held.indexOf(l), 1); l.no(new Error("stolen")); }
        const l = { name, no };
        held.push(l);
        Promise.resolve(f(l)).then((v) => { if (held.includes(l)) held.splice(held.indexOf(l), 1); ok(v); });
      }),
    };
    const open = async (front) => {
      const p = page({ box: { navigator: { locks }, BroadcastChannel, setBusy() {}, detachStream() { const c = p.box.chat; if (c.stream) c.stream.abort(); c.stream = c.busy = null; } } });
      p.box.document.hasFocus = () => front;
      p.run("connectStream()"); p.last().say("state", { built: "one", network: {} }); await p.pass(1);
      return p;
    };
    const follow = async (p) => {
      const ctl = Object.assign(new AbortController(), { reply: { on: (ev) => p.log.push(["says", ev.reason]) } });
      Object.assign(p.box.chat, { stream: ctl, busy: { kind: "gen", id: "g1" } });
      const may = await p.box.liveMayFollow(ctl);
      await p.pass(1);
      return may;
    };
    return { took, open, follow, oneCloses: () => held.splice(held.findIndex((l) => l.name === "chimera-window"), 1) };
  };
  {
    const { took, open, follow } = browser(), a = await open(true), b = await open(false);
    same([await follow(a), await follow(b), took("chimera-reply")], [true, true, 0], "two windows side by side both follow a reply");
    a.box.detachStream(); b.box.detachStream();
    const c = await open(false);
    same([await follow(b), await follow(a), await follow(c), b.box.chat.stream], [true, true, false, null], "of three, only the one at the front");
    a.box.document.hasFocus = () => false; c.box.document.hasFocus = () => true;
    same([await follow(c), a.box.chat.stream, a.box.chat.busy, a.log.filter((x) => x[0] === "says").map((x) => x[1])], [true, null, { kind: "gen", id: "g1" }, ["Being written… Click into this window to follow it."]], "till you're at another one: it lets go, and goes on saying that it's being written");
    c.box.chat.stream.abort(); await c.pass(1);
    same([await follow(b), took("chimera-reply")], [true, 1], "once that one has ended, or its chat was left, the place is free");
    a.box.chat.busy = { kind: "gen", id: "starting" }; a.box.chat.stream = new AbortController(); a.box.chat.stream.reply = { on() {} };
    a.box.liveLetGo(a.box.chat.stream); await a.pass(250);
    check(!!a.box.chat.stream, "a message that's still on its way isn't cut off");
    for (const p of [a, b, c]) { p.box.document.hidden = true; p.fire("visibilitychange"); await p.pass(11000); }
    same([a, b, c].map((p) => p.streams.filter((s) => !s.closed).map((s) => s.url)), [["/api/stream?rest=1"], ["/api/stream?rest=1"], []], "of the hidden ones two keep a connection");
    check(!b.box.chat.stream && took("chimera-reply") === 0, "and none a reply's");
    a.box.document.hidden = false; a.fire("visibilitychange"); await a.pass(1);
    same([a.last().url, took("chimera-rest-1"), took("chimera-rest-2")], ["/api/stream?live=1", 0, 1], "one that's seen again listens, and leaves its place to another");
  }
  { // Five and more: the one you're at keeps its connection, and one other. The rest look in every few seconds.
    const { took, open, oneCloses } = browser(), ws = [];
    const all = async (ms) => { for (const p of ws) await p.pass(ms); };
    const kept = () => ws.map((p) => (p.run("!!live.es") ? 1 : 0)).join("");
    for (let i = 0; i < 4; i++) { ws.push(await open(i === 0)); ws[i].last().say("rev", rev()); await all(1); }
    same([kept(), took("chimera-other")], ["1111", 0], "four windows have a connection each");
    ws.push(await open(false)); await all(1);
    same([kept(), took("chimera-other")], ["11001", 1], "with a fifth the others let go of theirs, but for two");
    ws[4].last().say("rev", rev()); await all(1);
    same([kept(), ws[4].run("live.ok"), ws[4].gone.hidden], ["11000", true, true], "the fifth too, once it has heard what's new: nothing is said to be wrong");
    const c = ws[2];
    c.box.view = "chat"; c.box.chat.current = "c1"; c.box.$$ = () => [{ _m: { status: "pending" } }];
    await c.pass(10000); c.log.length = 0;
    same([c.streams.length, c.last().closed || false], [2, false], "one that let go looks again a few seconds later");
    c.last().say("state", { built: "one", network: {} }); c.last().say("rev", rev());
    check(!c.run("live.due.has('open')"), "a reply that another window follows isn't asked after each time");
    c.last().say("rev", { n: { chats: 2 }, chats: { c1: 2 } });
    check(c.run("live.due.has('open') && live.due.has('list')"), "what changed is asked for");
    await c.pass(1000);
    same([kept(), c.log.some((x) => x[0] === "api" && x[2] === "/api/sessions/c1")], ["11000", true], "with the connection let go of again");
    ws[0].box.document.hasFocus = () => false; c.box.document.hasFocus = () => true;
    ws[0].fire("blur"); c.fire("focus"); await all(1);
    c.last().say("state", { built: "one", network: {} }); c.last().say("rev", rev()); await all(1);
    same(kept(), "01100", "the one you go to connects at once and stays, and the one you left lets go");
    ws[1].box.document.hidden = true; ws[1].fire("visibilitychange"); await ws[1].pass(11000);
    same([took("chimera-other"), took("chimera-rest-1"), ws[1].last().url], [0, 1, "/api/stream?rest=1"], "one that's hidden leaves its place to another");
    oneCloses(); await ws[3].pass(20000);
    ws[3].last().say("state", { built: "one", network: {} }); ws[3].last().say("rev", rev()); await all(1);
    check(ws[3].run("!!live.es && !live.place"), "with one closed there's room for each again");
  }

  // ---------- a newer Chimera ----------
  {
    const p = page();
    p.run("connectStream()");
    const t = p.run("live.touched");
    await p.pass(1000);
    p.fire("input", { isTrusted: false });
    p.fire("blur");
    check(p.run("live.touched") === t, "words the page puts back itself aren't a touch of yours, nor is leaving the window");
    p.fire("input", { isTrusted: true });
    check(p.run("live.touched") === t + 1000, "a key of yours is");
  }
  { // Opened again on another page than Chat: its place is held while its lists come, and the page grows.
    const p = page(), sheet = p.box.document.scrollingElement;
    p.box.view = "library";
    p.store.set("chimera-live-left", JSON.stringify({ at: 1e12, view: "library", top: 700, chat: { fresh: true } }));
    p.run("connectStream()");
    sheet.scrollTop = 228; // as far down as a short page goes
    await p.pass(150);
    check(sheet.scrollTop === 700, `the page is where it was: ${sheet.scrollTop}`);
    p.fire("wheel"); sheet.scrollTop = 90;
    await p.pass(500);
    check(sheet.scrollTop === 90, `till you go on yourself: ${sheet.scrollTop}`);
  }
  {
    const open = (more) => { const p = page(more); p.run("LIVE.calm = 5000; __left = 0; liveLeft = () => { __left++; return { at: Date.now() }; }; connectStream()"); p.last().say("state", { built: "one", network: {} }); return p; };
    const again = (p) => p.log.filter((x) => x[0] === "reload").length;
    let p = open();
    await p.idle(60000);
    check(!again(p), "the same build: the page stays");
    p.fire("keydown"); p.last().say("rev", rev({ built: "two" })); await p.idle(4000);
    check(!again(p), "not while you type");
    await p.idle(3000);
    check(again(p) === 1 && p.store.get("chimera-live-for") === "two" && p.box.__left === 1 && p.run("live.leaving"), "but soon after, with what's typed kept");

    p = open(); p.store.set("chimera-live-for", "two"); p.last().say("rev", rev({ built: "two" })); await p.idle(60000);
    check(!again(p), "once for each build, never in a circle");
    p.last().say("rev", rev({ built: "three" })); await p.idle(10000);
    check(again(p) === 1, "the next one again");
    p = open(); p.last().say("rev", rev({ built: "two" })); p.last().say("rev", rev({ built: "one" })); await p.idle(60000);
    check(!again(p), "one that went back to this build again");
    p = open({ full: true }); p.last().say("rev", rev({ built: "two" })); await p.idle(60000);
    check(!again(p) && !p.run("live.leaving"), "nor when what's typed can't be kept");
    p = open(); p.last().say("rev", rev({ built: "two" })); p.down(true); p.box.document.hidden = true; await p.pass(9000);
    check(!again(p), "nor while Chimera isn't there");

    for (const [what, start, stop] of [
      ["files", (p) => { p.box.chat.files = [1]; }, (p) => { p.box.chat.files = []; }], ["a message on its way", (p) => { p.box.chat.busy = { id: "starting" }; }, (p) => { p.box.chat.busy = null; }],
      ["words being typed", (p) => { p.els["#messages .edit-form"] = {}; }, (p) => { delete p.els["#messages .edit-form"]; }], ["words being typed", (p) => { p.els[".rename"] = {}; }, (p) => { delete p.els[".rename"]; }],
      ["a dialog", (p) => { p.box.edit3d = {}; }, (p) => { p.box.edit3d = null; }], ["a form", (p) => { p.els["#head-maker"] = { hidden: false }; }, (p) => { p.els["#head-maker"].hidden = true; }],
      ["a page with the whole screen", (p) => { p.box.document.fullscreenElement = {}; }, (p) => { p.box.document.fullscreenElement = null; }],
      ["a menu", (p) => { p.els["#menu"] = {}; }, (p) => { delete p.els["#menu"]; }],
      ["a message that wasn't sent", (p) => { p.box.$$ = (q) => (q === "#messages > .msg.user" ? [{ _m: { role: "user", content: "x" }, nextElementSibling: null }] : []); }, (p) => { p.box.$$ = () => []; }],
      ["words being typed", (p) => { p.box.document.activeElement = { tagName: "TEXTAREA", dataset: { styleNote: "graphite" }, value: "too green", matches: () => false }; }, (p) => { p.box.document.activeElement = p.box.document.body; }],
      ["words being typed", (p) => { p.box.S.settings = { pool_addr: "" }; p.box.document.activeElement = { tagName: "INPUT", type: "text", dataset: { setting: "pool_addr" }, value: "100.101", matches: () => false }; }, (p) => { p.box.document.activeElement.value = ""; }],
      ["files", (p) => p.fire("click", { target: { matches: () => true } }), (p) => p.fire("cancel", { target: { matches: () => true } })],
    ]) {
      p = open(); start(p); p.last().say("rev", rev({ built: "two" }));
      const why = p.run("liveInTheWay()");
      await p.idle(30000);
      check(why === what && !again(p), `it waits for ${what}: ${JSON.stringify(why)}, ${again(p)}`);
      stop(p); await p.idle(7000);
      check(again(p) === 1, `and goes on after ${what}`);
    }
    // Taken back to the version before, whose page doesn't know what this one left for it.
    let lost = "";
    p = page({ build: "2026-12-23T11:00:00Z", box: { chimeraUnsaved: () => lost } });
    p.run("LIVE.calm = 5000; liveLeft = () => ({}); connectStream()");
    p.els["#prompt"].value = "not sent yet";
    p.last().say("state", { built: "2026-12-20T16:08:00Z", network: {} });
    await p.idle(60000);
    check(!again(p), "an older page would lose what's typed");
    p.els["#prompt"].value = ""; lost = "code you changed by hand";
    await p.idle(60000);
    check(!again(p), "and what was changed by hand");
    lost = "";
    await p.idle(7000);
    check(again(p) === 1, "with nothing to lose it's opened");
    // A game that has the keys, and one that was left a moment ago.
    p = open(); p.box.document.activeElement = { tagName: "IFRAME", matches: () => false }; p.last().say("rev", rev({ built: "two" }));
    await p.idle(3600000);
    check(!again(p), "not under a page that's being played");
    p.box.document.hasFocus = () => false; p.fire("blur");
    await p.idle(590000);
    check(!again(p), "nor in the ten minutes after");
    await p.idle(15000);
    check(again(p) === 1, "but after them");
    p = open(); await p.idle(60000); p.fire("blur"); p.last().say("rev", rev({ built: "two" })); await p.idle(4000);
    check(!again(p), "nor just as the window is left");
    await p.idle(7000);
    check(again(p) === 1, "but a while after");
    // Behind another window nobody is in the middle of anything.
    p = open(); p.fire("keydown"); p.box.document.hidden = true; p.last().say("rev", rev({ built: "two" })); await p.pass(1);
    check(again(p) === 1, "at once in a window nobody can see");
  }

  // ---------- the page's first chat waits for the network ----------
  // Each computer has its colour by the network's order. A chat drawn before this window knew it gave this computer one too,
  // and all others the next.
  {
    const enter = (p, heard) => { Object.assign(p.box, { heard, loadSkills: async () => {}, loadSessions: async () => { p.run("live.listGot = 1"); }, openSession: async (id) => { heard.push(p.box.S ? "opened, the network known" : "opened, nothing known"); }, liveChatBefore: () => "", renderMessages() {}, $: () => ({ focus() {} }) }); Object.assign(p.box.chat, { sessions: [{ id: "c1" }], current: null }); p.box.view = "chat"; p.run("async " + fn("function enterChat(")); p.run("enterChat()"); };
    let p = page(), heard = []; p.run("connectStream()"); enter(p, heard); await p.pass(400);
    check(heard.length === 0, `it waits while the network isn't known: ${heard}`);
    p.last().say("state", { built: "one", network: {} }); await p.pass(1);
    check(heard.join() === "opened, the network known", `and opens as soon as it is: ${heard}`);
    p = page(); heard = []; p.run("connectStream()"); enter(p, heard); await p.pass(1400); check(heard.length === 0, "it goes on waiting"); await p.pass(200);
    check(heard.join() === "opened, nothing known", `but not for ever: ${heard}`);
    p = page(); heard = []; p.run("connectStream()"); p.last().say("state", { built: "one", network: {} }); enter(p, heard); await p.pass(1);
    check(heard.length === 1, "and later not at all");
  }

  console.log(`${checks - fails} of ${checks} checks passed`);
  process.exit(fails ? 1 : 0);
})();
