// Run by picks_test.go with Node: the line that offers to bring what was picked in the page of an older Chimera from the
// browser it opened in (web/bring.js), in Chimera's window and in that browser.
"use strict";
const fs = require("fs"), path = require("path");
const web = (f) => fs.readFileSync(path.join(__dirname, "..", "web", f), "utf8");
const src = web("bring.js");

let checks = 0, fails = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };
const same = (a, b, what) => check(JSON.stringify(a) === JSON.stringify(b), `${what}: ${JSON.stringify(a)}, want ${JSON.stringify(b)}`);

class El {
  constructor(tag) { Object.assign(this, { tag, kids: [], up: null, on: {}, attrs: {}, textContent: "", innerHTML: "" }); }
  get isConnected() { return this.tag === "main" || !!this.up && this.up.isConnected; }
  setAttribute(k, v) { this.attrs[k] = v; }
  replaceChildren(...kids) { this.kids = kids; for (const k of kids) k.up = this; }
  prepend(k) { this.kids.unshift(k); k.up = this; }
  remove() { this.up.kids = this.up.kids.filter((k) => k !== this); this.up = null; }
  addEventListener(t, f) { this.on[t] = f; }
}

// One page: what shows it, what its settings hold, and a Chimera whose answer to "how do the picks stand" is `is`.
async function page({ inApp = { kind: "mac" }, host = "127.0.0.1", kept = {}, is = kept["chimera.picks"], came = "", typed = "", unsaved = "", inTheWay = "", fails: broken = "" } = {}) {
  const w = { is, said: [], asked: [], loads: [], timers: [], kept: { ...kept }, session: came ? { "chimera-picks-came": came } : {}, on: {}, typed, inTheWay, clock: 1e6 };
  const main = new El("main"), store = (o) => ({ getItem: (k) => (k in o ? o[k] : null), setItem: (k, v) => { o[k] = String(v); }, removeItem: (k) => { delete o[k]; } });
  const doc = { createElement: (t) => new El(t), addEventListener: (t, f) => { w.on[t] = f; }, hidden: false };
  const $ = (q) => (q === "main" ? main : q === "#bring" ? main.kids.find((k) => k.id === "bring") || null : q === "#prompt" ? { value: w.typed } : null);
  const api = async (m, u) => {
    w.asked.push(`${m} ${u}`);
    if (broken) throw new Error(broken);
    return m === "GET" ? { settings: { "chimera.picks": w.is } } : { ok: true };
  };
  new Function("inApp", "location", "$", "document", "api", "toast", "chi", "localStorage", "sessionStorage", "liveInTheWay", "chimeraUnsaved", "liveReload", "addEventListener", "setTimeout", "clearTimeout", "Date", src)(
    inApp, { hostname: host, reload: () => w.loads.push("reload") }, $, doc, api, (t, bad) => w.said.push([t, !!bad]), (n) => `<${n}>`, store(w.kept), store(w.session), () => w.inTheWay, () => unsaved, () => w.loads.push("live"),
    (t, f) => { w.on[t] = f; }, (f, ms) => w.timers.push({ f, ms }), (id) => { if (id) w.timers[id - 1] = null; }, { now: () => w.clock });
  w.settle = async () => { for (let i = 0; i < 5; i++) await null; };
  w.pass = async (ms) => { w.clock += ms; const now = w.timers.map((t, i) => [t, i]).filter(([t]) => t); for (const [t, i] of now) { w.timers[i] = null; t.f(); } await w.settle(); };
  w.line = () => { const b = $("#bring"); return b ? b.kids[0].textContent : ""; };
  w.buttons = () => { const b = $("#bring"); return b ? b.kids.slice(1).map((x) => x.title) : []; };
  w.press = async (n) => { $("#bring").kids[1 + n].on.click(); await w.settle(); };
  await w.settle();
  return w;
}

(async () => {
  const offer = { "chimera.picks": "offer Chrome" };
  const OFFER = "Your picks from Chimera in Chrome (model, sizes, the open section) can come along.";
  {
    const w = await page({ kept: offer });
    same([w.line(), w.buttons(), w.asked, w.said], [OFFER, ["Opens Chimera's page in Chrome once, which hands them over", "Leave them"], [], []], "the window offers it, and asks nothing by itself");
    await w.press(0);
    same(w.asked, ["POST /api/page-settings/bring", "GET /api/page-settings"], "its button opens the browser, and it's looked whether they've come");
    check(/^Chrome opens Chimera's page once\./.test(w.line()), "it says what happens now");
    await w.pass(1000);
    await w.pass(1000);
    same([w.asked.length, w.loads], [4, []], "it goes on looking");
    w.is = "came";
    w.inTheWay = "a dialog";
    await w.pass(1000);
    same(w.loads, [], "nothing is cut off for it");
    w.inTheWay = "";
    await w.pass(1000);
    same([w.loads, w.line(), w.session["chimera-picks-came"]], [["reload"], "", "Chrome"], "they've come: the page is loaded again with them");
    await w.pass(1000);
    same(w.loads.length, 1, "once");
  }
  same((await (async () => { const w = await page({ kept: offer, typed: "Hello" }); await w.press(0); w.is = "came"; await w.pass(1000); return w; })()).loads, ["live"], "words that were typed are put back");
  same((await (async () => { const w = await page({ kept: offer, unsaved: "code you changed by hand" }); await w.press(0); w.is = "came"; await w.pass(1000); return w; })()).loads, ["live"], "and code that was changed");
  {
    const w = await page({ kept: offer });
    await w.press(1);
    same([w.kept["chimera.picks"], w.line()], ["no", ""], "turned down, for good");
    w.on.focus();
    await w.settle();
    same(w.asked, [], "and it isn't asked about any more");
  }
  {
    const w = await page({ kept: offer });
    await w.press(0);
    await w.press(0); // the only button there is its x
    same(w.line(), OFFER, "called off, it's offered as before");
    const n = w.asked.length;
    await w.pass(1000);
    same(w.asked.length, n, "and not looked for");
    await w.press(0);
    await w.pass(200000);
    same(w.line(), OFFER, "nothing came in a long while: it's offered again");
  }
  {
    const w = await page({ kept: offer });
    w.is = "came"; // opened there without the button
    w.on.focus();
    await w.settle();
    same(w.loads, ["reload"], "seen as you come back to the window");
  }
  {
    const w = await page({ kept: offer, fails: "Chimera isn't running" });
    await w.press(0);
    same([w.said, w.line()], [[["Chimera isn't running", true]], OFFER], "it can't be opened");
  }
  same((await page({ kept: { "chimera.picks": "offer your browser" } })).line(), "Your picks from Chimera in your browser (model, sizes, the open section) can come along.", "a browser without a name");
  same((await page({ kept: { "chimera.picks": "offer <img src=x>" } })).line(), "Your picks from Chimera in <img src=x> (model, sizes, the open section) can come along.", "its name goes in as words");
  for (const v of [undefined, "", "no", "came", "offer"]) same((await page({ kept: v === undefined ? {} : { "chimera.picks": v } })).line(), "", `nothing to bring (${v})`);
  {
    const w = await page({ kept: { "chimera.picks": "came" }, came: "Chrome" });
    await w.pass(600);
    same([w.said, w.session], [[["Your picks from Chimera in Chrome are here.", false]], {}], "loaded with them, it says so once");
  }

  // The browser they're in.
  {
    const w = await page({ inApp: null, kept: offer, is: "came" });
    same([w.line(), w.asked], ["", []], "a browser's page is up first");
    await w.pass(400);
    same([w.line(), w.buttons()], ["Your picks from here are in Chimera's own window now. You can close this page.", ["Close this line"]], "then it says that they've gone over");
    await w.press(0);
    same([w.line(), w.kept["chimera.picks"]], ["", "offer Chrome"], "closed there, nothing else changes");
  }
  {
    const w = await page({ inApp: null, kept: offer });
    for (let i = 0; i < 4; i++) await w.pass(700);
    same(w.line(), "There's nothing here that Chimera's own window doesn't have already. You can close this page.", "a browser that has nothing says so");
  }
  for (const [what, more] of [["a phone", { inApp: null, host: "192.0.2.7" }], ["a window on Linux", { inApp: { kind: "linux" } }], ["a browser with nothing to say", { inApp: null, kept: {} }]]) {
    const w = await page({ kept: offer, ...more });
    await w.pass(1000);
    same([w.line(), w.asked], ["", []], what);
  }

  const html = web("index.html");
  check(html.indexOf('src="bring.js"') > html.indexOf('src="live.js"') && html.indexOf('src="bring.js"') > html.indexOf('src="unsaved.js"') && html.includes('href="bring.css"'), "it's loaded after what it uses");
  console.log(`${checks} checks, ${fails} failed`);
  process.exit(fails ? 1 : 0);
})();
