// Run by page_settings_test.go with Node. What the page remembers is kept by Chimera too (web/page-settings.js,
// page_settings.go): a window opens on Chimera's, hands over what only its browser had, tells what changes in it, and
// isn't changed by another window while it's open. A phone keeps its own.
"use strict";
const fs = require("fs"), path = require("path");
const src = fs.readFileSync(path.join(__dirname, "..", "web", "page-settings.js"), "utf8");
let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };

// A browser's store, shared by its windows. Each window gets its own Storage, as a browser gives each its own.
const browser = (had = {}) => new Map(Object.entries(had));

// One window: its browser's store with what's in it, and a Chimera that keeps `kept` (null: an older one).
function open(disk, kept, more = {}) {
  class Storage {
    get length() { return disk.size; }
    key(i) { return [...disk.keys()][i]; }
    getItem(k) { return disk.has(k) ? disk.get(k) : null; }
    setItem(k, v) { if (more.full) throw new Error("QuotaExceededError"); disk.set(String(k), String(v)); }
    removeItem(k) { disk.delete(k); }
  }
  const w = { asked: 0, sent: [], answers: [], timers: new Map(), on: {}, store: new Storage(), session: new Storage(), down: false, slow: false };
  const window = { get localStorage() { if (more.none) throw new Error("SecurityError"); return w.store; } };
  class XMLHttpRequest {
    open(m, url, async) { same([m, url, async], ["GET", "/api/page-settings", false], "asked and answered before app.js reads its settings"); }
    send() { w.asked++; if (kept === "gone") throw new Error("NetworkError"); this.status = kept === null ? 404 : 200; this.responseText = kept === null ? "404 page not found" : JSON.stringify({ settings: kept }); }
  }
  const document = { hidden: false, addEventListener: (t, f) => { w.on[t] = f; } };
  let id = 0;
  new Function("window", "location", "document", "XMLHttpRequest", "fetch", "setTimeout", "clearTimeout", "addEventListener", src)(
    window, { hostname: more.host || "127.0.0.1" }, document, XMLHttpRequest,
    async (url, o) => {
      if (w.down) throw new Error("Failed to fetch");
      w.sent.push({ url, method: o.method, x: o.headers["X-Chimera"], keepalive: o.keepalive, ...JSON.parse(o.body) });
      if (w.slow) await new Promise((ok) => w.answers.push(ok));
      return { ok: true };
    },
    (f, ms) => { w.timers.set(++id, f); return id; }, (n) => w.timers.delete(n), (t, f) => { w.on[t] = f; });
  const settle = async () => { for (let i = 0; i < 6; i++) await null; };
  w.wait = async () => { await settle(); for (const [n, f] of [...w.timers]) { w.timers.delete(n); f(); } await settle(); };
  w.has = (...ks) => Object.fromEntries(ks.map((k) => [k.replace("chimera.", ""), w.store.getItem(k)]));
  w.told = () => w.sent.splice(0).map((s) => s.settings);
  w.hide = () => { document.hidden = true; w.on.visibilitychange(); };
  return w;
}

(async () => {
  // A window with nothing of its own (Chimera's own window after an update, or another port).
  let had = browser();
  let w = open(had, { "chimera.view": "chat", "chimera.model": "engine:qwen", "chimera.panes": '{"list":300}' });
  same(w.has("chimera.view", "chimera.model", "chimera.panes"), { view: "chat", model: "engine:qwen", panes: '{"list":300}' }, "it opens on what Chimera keeps");
  same(Object.fromEntries(had), { "chimera.view": "chat", "chimera.model": "engine:qwen", "chimera.panes": '{"list":300}' }, "and its browser has it for when Chimera can't say");
  same(w.told(), [], "with nothing to tell");

  // The old browser window, opened once with a Chimera that keeps nothing yet.
  w = open(browser({ "chimera.view": "library", "chimera.model": "here:qwen3:32b", "chimera.think.m:qwen3:32b": "off", "chimera.models.tab": "mine", "chimera.adv.network": "", "chimera.cable.seen": "{}", "other.site": "x" }), {});
  same(w.sent, [{ url: "/api/page-settings", method: "PUT", x: "1", keepalive: true, settings: { "chimera.view": "library", "chimera.model": "here:qwen3:32b", "chimera.think.m:qwen3:32b": "off" }, only_new: true }],
    "it hands its own over: not what means the same as nothing, nor what isn't the page's");
  same(w.has("chimera.model", "chimera.models.tab", "other.site"), { model: "here:qwen3:32b", "models.tab": "mine", "other.site": "x" }, "and keeps it");

  // Both have some: Chimera's stand, and the rest comes along.
  w = open(browser({ "chimera.view": "library", "chimera.detail": "high", "chimera.list": "0" }), { "chimera.view": "chat", "chimera.list": null });
  same(w.has("chimera.view", "chimera.detail", "chimera.list"), { view: "chat", detail: "high", list: null }, "Chimera's stand where both have one, and one taken away stays away");
  same(w.told(), [{ "chimera.detail": "high" }], "what only this browser had comes along");

  // What changes is told, once, as it is by then.
  w = open(browser(), { "chimera.view": "chat" });
  for (const x of [250, 260, 270]) w.store.setItem("chimera.panes", `{"list":${x}}`);
  w.store.setItem("chimera.view", "chat");
  same(w.told(), [], "not at every step of a drag");
  await w.wait();
  same([w.sent[0].only_new, w.told()], [false, [{ "chimera.panes": '{"list":270}' }]], "a side that's dragged is told once; what stayed the same isn't");
  await w.wait();
  same([w.told(), w.asked], [[], 1], "and not again, nor is Chimera asked again while the window is open");
  for (const [k, v] of [["chimera.rail", "1"], ["chimera.models.tab", "mine"], ["chimera.task", ""], ["chimera.adv.network", ""], ["other.site", "y"], ["chimera.cable.seen", "{}"]]) w.store.setItem(k, v);
  w.store.removeItem("chimera.nothing"); w.session.setItem("chimera.rail", "0");
  await w.wait();
  same(w.told(), [], "what the page writes as it starts says nothing new, nor does another store or name");
  for (const v of ["0", "1", null]) { if (v === null) w.store.removeItem("chimera.rail"); else w.store.setItem("chimera.rail", v); await w.wait(); }
  same(w.told(), [{ "chimera.rail": "0" }, { "chimera.rail": "1" }, { "chimera.rail": null }], "but going back to it is told, and so is taking it away");
  w.store.setItem("chimera.compactN", 12); await w.wait();
  same([w.told(), w.store.getItem("chimera.compactN")], [[{ "chimera.compactN": "12" }], "12"], "a number is kept as its words, as a browser does");

  // Two windows of one browser: each goes by its own, whatever the other changes or brings in.
  had = browser({ "chimera.model": "here:a" });
  const one = open(had, { "chimera.model": "here:a", "chimera.detail": "low" });
  one.store.setItem("chimera.model", "here:b"); await one.wait();
  const two = open(had, { "chimera.model": "engine:c", "chimera.detail": "max" }); // a third window changed both since
  two.store.setItem("chimera.rail", "0"); await two.wait();
  same(one.has("chimera.model", "chimera.detail", "chimera.rail"), { model: "here:b", detail: "low", rail: null }, "what a window changed stands there till it's opened again");
  same(two.has("chimera.model", "chimera.detail", "chimera.rail"), { model: "engine:c", detail: "max", rail: "0" }, "and the one opened later has the newest");

  // The window closes, or is put away, with something not told yet.
  w.store.setItem("chimera.view", "models"); w.on.pagehide();
  same([w.sent[0].keepalive, w.timers.size, w.told()], [true, 0, [{ "chimera.view": "models" }]], "a window that closes tells it at once");
  await w.wait();
  w.store.setItem("chimera.view", "activity"); w.hide();
  same(w.told(), [{ "chimera.view": "activity" }], "and one that's put away");

  // One change after another: the newest is the last one Chimera hears.
  w = open(browser(), {});
  w.slow = true;
  w.store.setItem("chimera.view", "chat"); await w.wait();
  w.store.setItem("chimera.view", "models"); w.store.setItem("chimera.view", "library"); await w.wait();
  same([w.told(), w.timers.size], [[{ "chimera.view": "chat" }], 0], "nothing overtakes a change Chimera is still hearing");
  w.answers.shift()(); await w.wait();
  same(w.told(), [{ "chimera.view": "library" }], "then what came since");

  // Chimera isn't there for a moment (an update): it hears with the next change, unless that says otherwise.
  w = open(browser(), {});
  w.down = true;
  w.store.setItem("chimera.view", "chat"); w.store.setItem("chimera.detail", "max"); await w.wait();
  same(w.timers.size, 0, "it isn't asked over and over");
  w.down = false;
  w.store.setItem("chimera.view", "library"); await w.wait();
  same(w.told(), [{ "chimera.view": "library", "chimera.detail": "max" }], "what couldn't be told goes with the next change");

  // Where Chimera can't keep it, the page goes on as it always did.
  for (const [what, kept] of [["an older Chimera", null], ["one that's closing", "gone"]]) {
    had = browser({ "chimera.view": "library" });
    w = open(had, kept);
    w.store.setItem("chimera.view", "chat"); await w.wait();
    same([w.has("chimera.view"), had.get("chimera.view"), w.told()], [{ view: "chat" }, "chat", []], what);
  }
  w = open(browser({ "chimera.view": "library" }), { "chimera.view": "chat" }, { host: "192.0.2.7" });
  w.store.setItem("chimera.view", "models"); await w.wait();
  same([w.asked, w.told(), w.has("chimera.view")], [0, [], { view: "models" }], "a phone keeps its own");
  w = open(browser(), { "chimera.view": "chat" }, { none: true });
  same([w.asked, w.told()], [0, []], "a browser that keeps nothing");
  w = open(browser({ "chimera.detail": "high" }), { "chimera.view": "chat" }, { full: true });
  w.store.setItem("chimera.list", "0"); await w.wait();
  same([w.has("chimera.view", "chimera.detail", "chimera.list"), w.told()], [{ view: "chat", detail: "high", list: "0" }, [{ "chimera.detail": "high" }, { "chimera.list": "0" }]], "a store that's full: Chimera has it all the same");
  for (const host of ["localhost", "[::1]"]) same(open(browser(), {}, { host }).asked, 1, `${host} is this computer too`);

  // It's read before app.js, which reads it as it loads.
  const html = fs.readFileSync(path.join(__dirname, "..", "web", "index.html"), "utf8"), at = (f) => html.indexOf(`<script src="${f}">`);
  same(at("page-settings.js") > 0 && at("page-settings.js") < at("app.js") && at("awake.js") > 0 && at("awake.js") < at("app.js"), true, "loaded before app.js");

  // And no name app.js or another of the page's scripts keeps something under is refused by Chimera (isPageSetting).
  const names = new Set();
  for (const f of ["app.js", "asset-tools.js", "phone.js"]) for (const m of fs.readFileSync(path.join(__dirname, "..", "web", f), "utf8").matchAll(/localStorage\.(?:set|get)Item\(\s*(["`])([^"`$]*)/g)) names.add(m[2]);
  same(names.size > 10 && [...names].every((n) => /^chimera\.[a-zA-Z.]+$/.test(n)), true, `the page's names begin with chimera.: ${[...names]}`);

  console.log(`${checks - fails} of ${checks} checks passed`);
  if (fails) process.exit(1);
})();
