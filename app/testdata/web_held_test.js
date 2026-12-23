// Run by web_window_test.go with Node: which pages in chats wait for a click because they may keep Chimera's window from
// answering (web/held.js), with the reason they give, and how one is taken away ("Stop This Page").
"use strict";
const fs = require("fs"), path = require("path");
const web = (f) => fs.readFileSync(path.join(__dirname, "..", "web", f), "utf8");
const app = web("app.js"), src = web("held.js");
const cut = (from, to) => {
  const a = app.indexOf(from), b = app.indexOf(to, a);
  if (a < 0 || b < 0) throw new Error(`app.js has moved: ${from} isn't where this check looks`);
  return app.slice(a, b);
};

let checks = 0, fails = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };
const same = (a, b, what) => check(JSON.stringify(a) === JSON.stringify(b), `${what}: ${JSON.stringify(a)}, want ${JSON.stringify(b)}`);

// A page's elements, as far as held.js looks at them.
class El {
  constructor(tag, cls = "", kids = [], more = {}) {
    Object.assign(this, { tag, cls: new Set(cls.split(" ").filter(Boolean)), kids, up: null, dataset: {}, html: "" }, more);
    for (const k of kids) k.up = this;
    this.classList = { contains: (c) => this.cls.has(c), add: (c) => this.cls.add(c), remove: (c) => this.cls.delete(c) };
  }
  is(sel) { return sel.split(",").map((s) => s.trim()).some((s) => (s.startsWith(".") ? this.cls.has(s.slice(1)) : s.startsWith("[") ? this.dataset.codeAct && s.includes(this.dataset.codeAct) : this.tag === s)); }
  closest(sel) { return this.is(sel) ? this : this.up && this.up.closest(sel); }
  all() { return this.kids.flatMap((k) => [k, ...k.all()]); }
  toJSON() { return this.tag; }
  remove() { this.up.kids = this.up.kids.filter((k) => k !== this); }
  insertAdjacentHTML(where, html) { this.html += html; const b = new El("button"); b.up = this; b.addEventListener = (_, f) => { b.press = () => f({ target: b }); }; this.kids.push(b); }
}

function page({ held, root = new El("body"), full = null } = {}) {
  const said = [], shown = [], mounted = [], later = [];
  const $$ = (sel, at = root) => at.all().filter((e) => e.is(sel.split(" ").pop())), $ = (sel, at = root) => $$(sel, at)[0] || null;
  const doc = { addEventListener: (_, f) => later.push(f), fullscreenElement: full, exitFullscreen: () => { doc.fullscreenElement = null; return Promise.resolve(); } };
  const got = new Function("inApp", "$", "$$", "esc", "toast", "showCode", "mountModel", "document", "performance", "setTimeout", src + "\nreturn { WAITS, pageWaits, modelWaits, stopPage };")(
    held === undefined ? null : { kind: "mac", held }, $, $$, (s) => String(s).replace(/"/g, "&quot;"), (t, bad) => said.push([t, !!bad]), (b) => shown.push(b), (b) => mounted.push(b), doc,
    { timeOrigin: Date.parse("2026-12-23T12:00:00Z") }, (f) => f());
  return { ...got, said, shown, mounted, doc, start: () => later.forEach((f) => f()) };
}

// A page whose test run never ended waits, in the window, in a browser and on a phone.
const never = { page_check: { ok: false, problems: ["the play didn't finish in 1 minute", "`x` is not defined"] }, at: "2026-12-23T12:30:00Z" };
for (const held of [undefined, "", "stuck"]) same(page({ held }).pageWaits(never), "unfinished", `a test run that never ended (${held})`);
same(page().pageWaits({ page_check: { ok: false, problems: ["the play stopped: `x` is not defined"] } }), "", "a page that broke is shown, as before");
same(page().pageWaits({ page_check: { ok: true } }), "", "and one that ran");
same(page().pageWaits(undefined), "", "nothing to go by");

// After the window had to load Chimera's page again, the pages that were there wait; what's written since doesn't.
const old = { at: "2026-12-23T11:59:00Z" }, since = { at: "2026-12-23T12:01:00Z" };
for (const held of ["stuck", "ended", "stopped"]) {
  const p = page({ held });
  same([p.pageWaits(old), p.pageWaits(since), p.pageWaits({}), p.pageWaits({ gen_id: "g1" })], [held, "", held, ""], held);
  check(p.WAITS[held].length === 2 && !/\.$/.test(p.WAITS[held][0]) && /\.$/.test(p.WAITS[held][1]), `${held} has its words`);
}
same([page({ held: "" }).pageWaits(old), page().pageWaits(old)], ["", ""], "a window that was opened as usual, and a browser");

// The reasons, where they're shown: app.js asks for them.
{
  const words = new Function("WAITS", cut("const heldTip = ", "function pagesHTML") + "\nreturn { heldTip, heldBy };")(page().WAITS);
  check(/never came to an end/.test(words.heldTip("unfinished")) && words.heldBy("unfinished") === "its test run never ended", "an unfinished one says why");
  check(/read files from outside/.test(words.heldTip("files")) && /read the web/.test(words.heldBy("web")) && /read pages from the web/.test(words.heldTip(true)), "what a chat had read is said as before");
  const after = (m, before) => new Function("readsWeb", "pageWaits", cut("function afterWeb(", "// md()'s choices") + "\nreturn afterWeb;")((x) => (x && x.web ? "web" : ""), () => "stuck")(before ? { previousElementSibling: { _m: before } } : null, m);
  same([after({}), after({ web: 1 }), after({}, { web: 1 })], ["stuck", "web", "web"], "what a chat had read comes first");
  check(/if \(box\._frame \|\| !stage \|\| modelWaits\(box\)\) return;/.test(app), "a 3D preview asks too");
}
check(web("index.html").indexOf('src="held.js"') > 0 && web("index.html").indexOf('src="held.js"') < web("index.html").indexOf('src="app.js"'), "loaded before app.js");

// What the window says as it opens again.
for (const [held, want] of [["stuck", /had stopped answering, so it was opened again\. Pages in chats wait for a click now\./], ["ended", /page had stopped, so it was opened again\./], ["stopped", /^That page was stopped\. Pages/], ["", null], [undefined, null]]) {
  const toastEl = new El("div", "bad", [], { is: (s) => s === "#toast" }), p = page({ held, root: new El("body", "", [toastEl]) });
  p.start();
  check(want ? p.said.length === 1 && want.test(p.said[0][0]) && !toastEl.cls.has("bad") : !p.said.length, `as it opens (${held}): ${JSON.stringify(p.said)}`);
}

// 3D previews wait only when the page had stopped, and go on with a click.
{
  const model = () => { const wait = new El("div", "model3d-wait"); return { wait, box: new El("figure", "model3d", [wait]) }; };
  const { wait, box } = model(), p = page({ held: "ended" });
  same([p.modelWaits(box), p.modelWaits(box), wait.kids.length, wait.cls.has("asks")], [true, true, 1, true], "one button, however often it's looked at");
  wait.kids[0].press();
  same([p.mounted.length, p.modelWaits(box), wait.kids.length, wait.cls.has("asks")], [1, false, 0, false], "a click shows it");
  for (const held of ["stuck", "stopped", "", undefined]) same(page({ held }).modelWaits(model().box), false, `not for ${held}`);
}

// "Stop This Page": its frame goes, and it waits for a click again.
{
  const frame = (src) => new El("iframe", "", [], { src }), at = (n) => `http://127.0.0.1:7470/preview/${n}/`;
  const f1 = frame(at("aa")), f2 = frame(at("bb")), f3 = frame(at("cc")), other = frame("");
  const code = new El("div", "code previewing", [new El("div", "preview", [f1])]);
  const head = new El("div", "pagefile-head"), file = new El("div", "pagefile previewing", [head, new El("div", "preview", [f2])]);
  const play = new El("div", "sk-play", [f3]), root = new El("body", "", [code, file, play, other]);
  const p = page({ root });
  same([p.stopPage(at("zz")), root.all().filter((e) => e.tag === "iframe").length], [false, 4], "a page that isn't there");
  same([p.stopPage(at("aa") + "two.html"), code.kids.length, p.shown.length, p.shown[0] === code], [true, 0, 1, true], "one in a reply's code, that had gone on to another page: its code shows again");
  same([p.stopPage(at("bb")), file.kids.length, file.cls.has("previewing"), /data-code-act="preview">Show it</.test(head.html)], [true, 1, false, true], "one from the chat's folder: Show it is there again");
  same([p.stopPage(at("cc")), play.kids.length], [true, 0], "a skill's");
  same([p.stopPage("about:srcdoc"), root.all().filter((e) => e.tag === "iframe").length], [true, 0], "and one without an address");
  same(p.said.map((s) => s[0]), ["That page was stopped.", "That page was stopped."], "it says so");
}
{
  const f = new El("iframe", "", [], { src: "http://127.0.0.1:7470/preview/aa/" }), box = new El("div", "preview", [f]), root = new El("body", "", [new El("div", "code", [box])]);
  box.contains = (x) => x === f;
  const p = page({ root, full: box });
  p.stopPage(f.src);
  check(p.doc.fullscreenElement === null, "a page that filled the screen leaves it");
}

console.log(`${checks} checks, ${fails} failed`);
process.exit(fails ? 1 : 0);
