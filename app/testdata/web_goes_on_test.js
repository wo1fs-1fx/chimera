// Run by ollama_goes_on_test.go with Node. Once a reply has gone on where it would have stopped (ollama_goes_on.go), a link beside the
// status line opens its page as it is by then (syncSoFar in web/app.js). The page itself shows under the reply once it's done.
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8"), awake = fs.readFileSync(path.join(__dirname, "..", "web", "awake.js"), "utf8");
const line = (p) => { const l = app.split("\n").find((x) => x.startsWith(p)); if (!l) throw new Error(`app.js has moved: no line starting ${JSON.stringify(p)}`); return l; };
const fn = (name) => { const at = app.indexOf(`function ${name}(`); if (at < 0) throw new Error(`app.js has moved: no ${name}`); return (app.slice(at - 6, at) === "async " ? "async " : "") + app.slice(at, app.indexOf("\n}\n", at) + 2); };
let fails = 0, checks = 0;
const eq = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };

const posts = [], looks = [];
let refuse = false, gone = false;
const ctx = vm.createContext({ $: (q, el) => el[q], chat: { current: "c1" }, afterWeb: (el, m) => m._held || "", heldTip: (held) => `It has read the ${held}.`,
  fetch: async (url, how) => { looks.push([how.method, url]); return { ok: !gone }; },
  api: async (method, url, body) => { posts.push([method, url, body]); if (refuse) throw new Error("`fox.html` isn't in this chat's folder any more."); return { url: `/preview/t${posts.length}/${body.path}` }; } });
vm.runInContext(awake.match(/^function set(?:Text|Prop|Attr)\(.*$/gm).join("\n") + "\n" + [line("const manySteps = "), line("const wentOn = "), line("const waitsFacts = "), fn("pagesWritten"), fn("pageSoFar"), fn("syncSoFar")].join("\n")
  + "\nObject.assign(this, { wentOn, pageSoFar, syncSoFar });", ctx);

const wrote = (file, name = "write_file") => ({ calls: [{ name, args: { path: file }, file, result: "ok" }] });
const read = { calls: [{ name: "read_file", args: { path: "a.txt" }, result: "x" }] };
const lost = { text: "Now I write it.", pick_up: "[Chimera: your last call was cut off: it was longer than the room you had left in your window.]" };
const more = { text: "Six are there.", pick_up: "[Chimera: before the person gets this, go on with it: you can have as many.]" };
const mended = { text: "It's there.", pick_up: "[Chimera: before the person gets this, your page was tried out.]" };
const steps = (n, ...first) => [...first, ...Array.from({ length: n - first.length }, () => read)];
const live = (rounds, extra = {}) => ({ role: "assistant", status: "pending", content: "", rounds, _session: "c1", ...extra });

// ---------- when, and which page ----------
for (const [rounds, want, what] of [
  [steps(60, wrote("fox.html")), "", "not in its first 60 steps"],
  [steps(61, wrote("fox.html")), "fox.html", "past 60 steps"],
  [[wrote("fox.html"), lost], "fox.html", "after a call that was cut off"],
  [[wrote("fox.html"), more], "fox.html", "with a new allowance"],
  [[wrote("fox.html"), mended], "", "not as its page is mended: that's no going on"],
  [[lost, read], "", "with no page yet"],
  [[lost, wrote("notes.txt")], "", "nor with another file"],
  [[lost, wrote("game.html"), wrote("game-test.html"), wrote("game.html", "edit_file")], "game.html", "the first it wrote, not its copy to test with"],
  [[lost, wrote("old.html", "edit_file"), wrote("new.html")], "new.html", "one it wrote before one it changed"],
  [[lost, wrote("old.html", "edit_file")], "old.html", "one it only changed"],
  [[lost, wrote("index-template.html")], "", "not one that a script still has to fill in"],
  [[lost, { calls: [{ ...wrote("fox.html").calls[0], error: true }] }], "", "nor one it couldn't write"],
  [[lost, { calls: [{ ...wrote("x").calls[0], file: "/Users/alex/fox.html" }] }], "", "nor one past the chat's folder"],
]) eq(ctx.pageSoFar(live(rounds)), want, what);
eq(ctx.pageSoFar(live([wrote("fox.html"), lost], { status: "" })), "", "once it's done the page is under the reply");
const list = { id: "parks", chat: "c2", state: "working" };
eq(ctx.pageSoFar(live([wrote("fox.html")], { orchestra: { pieces: [list] } })), "fox.html", "while its facts are being looked up, from when it's written");
eq(ctx.pageSoFar(live([read], { orchestra: { pieces: [list] } })), "", "and not before");
eq(ctx.pageSoFar(live([wrote("fox.html")], { orchestra: { pieces: [{ id: "door", state: "done" }] } })), "", "an orchestrator's pieces aren't that");
eq(ctx.pageSoFar(live([wrote("fox.html")], { status: "", orchestra: { pieces: [{ ...list, state: "done" }] } })), "", "nor once it's done");

// ---------- the link ----------
const link = () => ({ hidden: true, href: "", getAttribute(k) { return this[k]; }, setAttribute(k, v) { this[k] = v; } });
(async () => {
  const a = link(), el = { ".so-far": a }, m = live([wrote("fox.html")]);
  await ctx.syncSoFar(el, m);
  eq([a.hidden, posts.length], [true, 0], "nothing yet");
  m.rounds = [...m.rounds, lost];
  await ctx.syncSoFar(el, m);
  eq([a.hidden, a.href, posts], [false, "/preview/t1/fox.html", [["POST", "/api/preview", { session_id: "c1", path: "fox.html" }]]], "it's there once it has gone on");
  m.content = "More words";
  for (let i = 0; i < 50; i++) await ctx.syncSoFar(el, m);
  m.rounds = [...m.rounds, wrote("fox.html", "edit_file"), read];
  await ctx.syncSoFar(el, m);
  eq([a.hidden, a.href, posts.length], [false, "/preview/t1/fox.html", 1], "and stays the same link, with every word and every step");
  eq(looks, [["HEAD", "/preview/t1/fox.html"]], "looked at once a step, whether it's still there");
  eq(a.title, undefined, "with the words it has in the page");
  gone = true; // forty looks at its page later
  m.rounds = [...m.rounds, read];
  await ctx.syncSoFar(el, m);
  eq([a.hidden, a.href, posts.length], [false, "/preview/t2/fox.html", 2], "and has a new address when the old one is gone");
  gone = false;
  m.status = "";
  await ctx.syncSoFar(el, m);
  eq(a.hidden, true, "gone once the reply is done");
  const d = link();
  await ctx.syncSoFar({ ".so-far": d }, live([wrote("fox.html"), lost], { _held: "web" }));
  eq([d.hidden, d.title], [false, "It has read the web."], "a page written after the web was read says so, as Show it does");
  // A page that isn't there at that moment is asked for again with the next step.
  const b = link(), box = { ".so-far": b }, n = live([wrote("fox.html"), lost]);
  refuse = true;
  await ctx.syncSoFar(box, n);
  eq(b.hidden, true, "a page that can't be shown has no link");
  refuse = false;
  n.rounds = [...n.rounds, read];
  await ctx.syncSoFar(box, n);
  eq([b.hidden, b.href], [false, "/preview/t5/fox.html"], "till it can");
  // Steps that come quicker than the address does ask for it once.
  const q = link(), quick = live([wrote("fox.html"), lost]), was = posts.length, all = [];
  for (let i = 0; i < 5; i++) { all.push(ctx.syncSoFar({ ".so-far": q }, quick)); quick.rounds = [...quick.rounds, read]; }
  await Promise.all(all);
  eq([q.hidden, posts.length - was], [false, 1], "quick steps");
  // Done while the link was on its way: it isn't put up any more.
  const c = link(), late = live([wrote("fox.html"), lost]), way = ctx.syncSoFar({ ".so-far": c }, late);
  late.status = "";
  await ctx.syncSoFar({ ".so-far": c }, late);
  await way;
  eq(c.hidden, true, "a reply that ended meanwhile");
  await ctx.syncSoFar({ ".so-far": undefined }, live([lost])); // a card without one

  for (const [needle, what] of [
    ["  syncSoFar(el, m);\n", "it goes with each draw"],
    ['<a class="btn small quiet so-far" target="_blank" rel="noopener noreferrer" hidden', "it stands in the status line's row, hidden at first, and opens a tab of its own"],
    [">Open the page so far</a></div>\n", "and says what it opens"],
  ]) eq(app.includes(needle), true, what);
  console.log(`${checks - fails} of ${checks} checks passed`);
  process.exit(fails ? 1 : 0);
})().catch((e) => { console.log("FAIL:", (e && e.stack) || e); process.exit(1); });
