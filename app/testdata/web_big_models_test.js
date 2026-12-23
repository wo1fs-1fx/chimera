// Run by web_big_models_test.go with Node, given what the page gets on several made-up computers. The big models'
// cards at the end of Models → Browse, their rows under On this computer, the line on a download, what Remove and
// Download ask, and words that can't make tags (web/big-models.js, with app.js's own helpers).
"use strict";
const fs = require("fs"), path = require("path");
const web = (f) => fs.readFileSync(path.join(__dirname, "..", "web", f), "utf8");
const app = web("app.js");
const fn = (name) => {
  const at = app.indexOf(`function ${name}(`);
  if (at < 0) throw new Error(`app.js has moved: no ${name}`);
  return app.slice(at, app.indexOf("\n}\n", at) + 2);
};
const line = (start) => {
  const at = app.indexOf(`\n${start}`);
  if (at < 0) throw new Error(`app.js has moved: no ${start}`);
  return app.slice(at + 1, app.indexOf("\n", at + 1));
};
const block = (start) => { const at = app.indexOf(start); return app.slice(at, app.indexOf("\n};\n", at) + 3); };
const helpers = [line("const esc = "), line("const gb = "), line("const fmtGB = "), line("const fmtDisk = "), line("const fmtRate = "), line("const ctxWordK = "),
  line("const engineLED = "), block("const FIT = {"), line("const fitOf = "), line("const MONTHS = "), line("const NEW_DAYS = "), line("const newMark = "),
  ...["listWords", "releasedDate", "releasedMonth", "releasedDay", "releasedNew", "releasedLine", "releasedHTML"].map(fn)].join("\n");

const els = {}, toasts = [], calls = [], asked = [], dialogs = [];
let answer = true, reply = {}, drives = 0;
const el = (q) => (els[q] = els[q] || { html: "", hidden: false, value: "", textContent: "", addEventListener: () => {}, focus: () => {}, classList: { toggle: () => {} } });
const env = {
  $: el, $$: () => [], document: { addEventListener: () => {} }, confirm: (words) => { asked.push(words); return answer; },
  setHTML: (e, h) => { e.html = h; }, setText: (e, w) => { e.textContent = String(w); }, setProp: (e, n, v) => { e[n] = v; },
  toast: (m, bad) => toasts.push([m, !!bad]), renderModels: () => {}, loadDrives: () => { drives++; }, driveDialog: (html, ok) => dialogs.push([html, ok]),
  api: async (method, url, body) => { calls.push([method, url, body]); return typeof reply === "function" ? reply(method, url) : reply; },
};
const page = new Function(...Object.keys(env), `let S = null;\n${helpers}\n${web("big-models.js")}
return { setS: (v) => { S = v; }, renderBigModels, bigCard, bigOwned, bigOwnedRest, bigModelsEnded, bigLine, bigLeft, bigRate, bigGB, bigPct, bigGet, bigRemove, bigClick, bigCopyBtn };`)(...Object.values(env));

let fails = 0, checks = 0;
const ok = (cond, what) => { checks++; if (!cond) { fails++; console.log("FAIL:", what); } };
const eq = (got, want, what) => ok(JSON.stringify(got) === JSON.stringify(want), `${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);
const words = (h) => h.replace(/<[^>]*>/g, " ").replace(/&#39;/g, "'").replace(/\s+/g, " ").trim();
const count = (h, s) => h.split(s).length - 1;

// ---------- the cards, as each computer gets them ----------
const real = JSON.parse(fs.readFileSync(process.argv[2], "utf8"));
const draw = (big_models, big_rows = [], engines = []) => { page.setS({ big_models, big_rows, engines, device: { info: { os: "macOS" } } }); page.renderBigModels(); return els["#bigs"].html; };
const cards = (h) => h.split('<div class="cat big').slice(1);

let h = draw(real.mac24);
eq(cards(h).length, 4, "four cards");
eq(count(h, 'data-big="get"'), 4, "each with its Download on a 24 GB Mac");
eq(count(h, "Fits well"), 3, "three fit there");
ok(words(cards(h)[3]).includes("DeepSeek V4.1 Flash") && words(cards(h)[3]).includes("Slow here fine for work you leave running"), `the slow one last, as what it's good for: ${words(cards(h)[3])}`);
ok(/^Qwen 3\.8 Flash Next Writes code, games and long answers, and sees your pictures\. Takes 79 GB on your drive and up to 12 GB of memory while it runs, and writes about 12 words a second here\. Released Aug 2026 · Qwen Community License 1\.0 Free to use, also at work\./.test(words(cards(h)[0]).replace(/^"?\s*>\s*/, "")), `the first one's words: ${words(cards(h)[0])}`);
ok(cards(h)[0].includes('href="https://huggingface.co/ISTA-DASLab/Qwen3.8-Flash-Next-GSQ-RCO-GGUF"') && cards(h)[0].includes('rel="noopener"'), "its page on Hugging Face");
ok(!/set up by hand|by hand/i.test(h) && !h.includes("undefined") && !h.includes("NaN"), "nothing to set up by hand, nothing missing");
ok(!els["#big-form"].hidden && els["#bigs-why"].hidden && !els["#bigs-wrap"].hidden, "the form is there, and no reason against");

h = draw(real.mac96);
ok(cards(h)[0].includes("bartowski/Qwen3.8-Flash-Next-GGUF") && words(cards(h)[0]).includes("Takes 101 GB"), "the big build from 96 GB on");

h = draw(real.mac8);
const big = cards(h).filter((c) => c.includes("Too big here"));
ok(big.length > 0 && big.every((c) => c.startsWith(" dim") && !c.includes("<button") && words(c).includes("Too big for this computer")), `too big ones say why, dimmed and with nothing to press: ${words(h)}`);
ok(cards(h).findIndex((c) => c.startsWith(" dim")) === cards(h).length - big.length, "they come last");

h = draw(real.cant);
ok(cards(h).length === 4 && cards(h).every((c) => c.startsWith(" dim")) && !h.includes("<button") && !h.includes("tokens/s"), "where none can run they stand dimmed, with nothing to press");
eq(els["#bigs-why"].textContent, "Not on this computer: needs macOS 15 or newer.", "and the reason");
ok(!h.includes("macOS 15") && !els["#bigs-why"].hidden && els["#big-form"].hidden, "said once, and no form");
draw({ ...real.cant, why_not: "This build of Chimera came without InferSSD, the program that runs these models." });
eq(els["#bigs-why"].textContent, "This build of Chimera came without InferSSD, the program that runs these models.", "a reason that's a sentence already");

h = draw(real.theirs);
const theirs = cards(h).find((c) => c.includes("Here already"));
ok(theirs && theirs.includes("Qwen 3.8 Flash Next") && !theirs.includes("<button") && theirs.includes("in engines.json: My &lt;b&gt;quick&lt;/b&gt; one."), `one they set up themselves: ${theirs}`);

// ---------- a download, on its card and under On this computer ----------
const base = { id: "qwen4-35b", name: "Qwen 4 35B", offer: "qwen4-35b", bytes: 38200000000 };
const at = (r) => { const row = { ...base, ...r }; const html = draw(real.mac24, [row]); return { row, card: cards(html).find((c) => c.includes("Qwen 4 35B")), own: page.bigOwnedRest().join(""), line: page.bigLine(row) }; };
let v = at({ state: "getting", done: 31400000000, rate: 62000000, left: 1086 });
eq(v.line, "31.4 GB of 38.2 GB at 62 MB/s, about 18 min to go", "on its way");
ok(v.card.includes('data-big="stop"') && v.card.includes('data-big-of="qwen4-35b"') && v.card.includes("pull-bar") && !v.card.includes('data-big="get"'), `its card: ${v.card}`);
ok(v.own.includes('data-big="stop"') && v.own.includes("Big model · downloading") && v.own.includes("pull-bar") && v.own.includes("It goes on when your Mac is awake and Chimera is open."), `its row: ${v.own}`);
eq(page.bigPct(v.row), 82, "its bar");
eq(at({ state: "getting", done: 31400000000, say: "Waiting for the internet…" }).line, "31.4 GB of 38.2 GB. Waiting for the internet…", "with no internet");
eq(at({ state: "getting" }).line, "Starting…", "at its start");
v = at({ state: "waiting", after: "Qwen <3> Flash" });
eq(v.line, "Starts when Qwen &lt;3&gt; Flash is done.", "waiting for its turn");
ok(!v.card.includes("pull-bar") && v.card.includes('data-big="stop"'), "nothing to show in a bar yet");
v = at({ state: "drive", done: 7000000000, drive: "Fast One", away: true, say: "Waiting for Fast One: plug it in and this goes on." });
ok(v.line === "Waiting for Fast One: plug it in and this goes on." && v.own.includes("waiting for its drive · on Fast One"), `its drive is away: ${v.own}`);
v = at({ state: "checking", done: 20000000000, of: 38200000000 });
ok(v.line === "Checking what came: 20.0 GB of 38.2 GB" && page.bigPct(v.row) === 52, "being checked");
v = at({ state: "readying", say: "Getting it ready: measuring this computer and the drive (a minute or two)…" });
ok(v.card.includes("Skip this") && v.own.includes("Skip this") && page.bigPct(v.row) === 100, "being measured for");
v = at({ state: "stopped", done: 31400000000 });
eq(v.line, "Stopped at 31.4 GB of 38.2 GB. Go on picks it up from there.", "stopped");
ok(v.card.includes('data-big="on"') && v.card.includes('data-big="remove"') && !v.card.includes('data-big="stop"') && v.own.includes('data-big="on"') && v.own.includes('data-big="remove"'), "with Go on and Remove");
eq(at({ state: "stopped", done: 38200000000 }).line, "Stopped before it was checked. Go on does that.", "stopped with everything here");
eq(at({ state: "stopped" }).line, "Stopped before anything came.", "stopped at once");
v = at({ state: "failed", done: 100, say: "<img src=x onerror=alert(1)> is full: it needs 12 GB more." });
ok(v.line === '<span class="err">&lt;img src=x onerror=alert(1)&gt; is full: it needs 12 GB more.</span>' && v.card.includes('data-big="on"') && !v.own.includes("pull-bar"), `can't go on: ${v.own}`);
v = at({ state: "ready", engine: true });
ok(v.card.includes("Installed") && !v.card.includes("<button") && v.own === "", "here: its card says so, and its row is its engine's");
page.setS({ big_models: real.cant, big_rows: [{ ...base, state: "ready" }], engines: [], device: { info: {} } });
ok(page.bigOwnedRest()[0].includes("Not on this computer: needs macOS 15 or newer.") && page.bigOwnedRest()[0].includes('data-big="remove"') && count(page.bigOwnedRest()[0], "<button") === 1, "here on a computer that can't run it (any more): it can be removed");
page.setS({ big_models: real.cant, big_rows: [{ ...base, state: "stopped", done: 5e9 }], engines: [], device: { info: {} } });
ok(!page.bigOwnedRest()[0].includes('data-big="on"'), "and a stopped one can't go on there");

// Roughly as long as anyone can know it.
for (const [s, want] of [[20, "a minute"], [100, "2 min"], [1086, "18 min"], [3590, "1 h"], [4000, "1 h 10 min"], [12000, "3 h 20 min"], [35900, "10 h"], [50000, "14 h"], [200000, "2 days"], [500000, "6 days"]]) eq(page.bigLeft(s), want, `${s} s`);
eq([950, 340000, 2340000, 62000000, 1250000000].map(page.bigRate), ["1 KB/s", "340 KB/s", "2.3 MB/s", "62 MB/s", "1.3 GB/s"], "speeds");
eq([0, 900000, 31400000000, 249000000000].map(page.bigGB), ["1 MB", "1 MB", "31.4 GB", "249 GB"], "sizes");

// ---------- one that's here: an engine's row ----------
const engine = { id: "qwen4-35b", name: "Qwen 4 35B", status: "stopped", context: 65536, sees: true };
const own = (r, e) => { page.setS({ big_models: real.mac24, big_rows: [{ ...base, state: "ready", engine: true, ...r }], engines: [], device: { info: { os: "macOS" } } }); return page.bigOwned({ ...engine, ...e }); };
h = own({}, {});
ok(words(h) === "Qwen 4 35B Run from this computer's drive · stopped · 64K window · sees pictures 38 GB Start Remove", words(h));
h = own({ drive: "Old" }, { model_path: "/Volumes/Fast One/Qwen 4 35B/a.gguf", status: "ready", busy: true, lend: true });
ok(words(h) === "Qwen 4 35B Run from Fast One · writing · 64K window · sees pictures · shared with your network 38 GB Stop Remove", `loaded from its copy: ${words(h)}`);
h = own({ drive: "Fast One", away: true }, { status: "missing" });
ok(words(h).startsWith("Qwen 4 35B On Fast One, which isn't plugged in · 64K window") && !h.includes("data-engine-start"), `its drive is away: ${words(h)}`);
ok(words(own({ own: true, drive: "Fast One" }, {})).startsWith("Qwen 4 35B Your file, run from Fast One · stopped"), "a file of theirs");
page.setS({ big_models: real.mac24, big_rows: [], engines: [], device: {} });
eq(page.bigOwned(engine), "", "an engine of the person's own has its row as before");

// ---------- said once when it ends ----------
toasts.length = 0;
const seen = (state, say) => { page.setS({ big_models: real.mac24, big_rows: state ? [{ ...base, state, say }] : [], engines: [], device: {} }); page.bigModelsEnded(); };
for (const s of ["ready", "ready", "", "waiting", "getting", "checking", "readying", "ready", "ready"]) seen(s);
eq(toasts, [["Qwen 4 35B is here. Pick it in a chat, and it starts with your first message.", false]], "it's here: said once, and not for one that was there before");
toasts.length = 0;
for (const s of ["getting", "failed", "failed", "getting", "stopped"]) seen(s, "The drive is full.");
eq(toasts, [["Qwen 4 35B: The drive is full.", true]], "it can't go on: said once");

// ---------- what's asked before something happens ----------
(async () => {
  const drive = (x) => ({ to: "", name: "This computer's drive", free: 158000000000, ...x });
  page.setS({ big_models: real.mac24, big_rows: [], engines: [], device: { info: { os: "macOS" } } });
  reply = (m) => (m === "GET" ? { need: 38200000000, places: [drive({ last: true })] } : {});
  answer = false; calls.length = asked.length = 0;
  await page.bigClick("get", "qwen4-35b");
  eq(asked, ["Download Qwen 4 35B? It takes 38.2 GB on this computer's drive, which has 158 GB free. You can keep using Chimera meanwhile, and it goes on after a restart."], "one plain question");
  eq(calls.length, 1, "no: nothing is downloaded");
  answer = true; calls.length = 0;
  await page.bigClick("get", "qwen4-35b");
  eq(calls[1], ["POST", "/api/big-models/qwen4-35b/download", { to: "" }], "yes: it goes there");

  asked.length = calls.length = 0;
  reply = (m) => (m === "GET" ? { need: 38200000000, places: [drive({ why: "It hasn't room: it needs 12 GB more." }), { to: "/Volumes/F <1>", name: "F <1>", free: 1.2e12, read: 6.1e9 }, { to: "/Volumes/Old", name: "Old", free: 4e11, link: "USB", last: true }] } : {});
  await page.bigClick("get", "qwen4-35b");
  let [d, go] = dialogs.pop();
  ok(asked.length === 0 && words(d).startsWith("Where should Qwen 4 35B go? It takes 38.2 GB. A faster drive writes faster."), `where it should go: ${words(d)}`);
  ok(d.includes('value="0" disabled') && d.includes("It hasn&#39;t room: it needs 12 GB more.") && d.includes('value="2" checked') && words(d).includes("F &lt;1&gt; 1.2 TB free, reads 6.1 GB/s") && words(d).includes("Old 400 GB free, USB"), `a row a drive, the last one picked: ${d}`);
  el('input[name="big-to"]:checked').value = "1";
  await go({});
  eq(calls[1], ["POST", "/api/big-models/qwen4-35b/download", { to: "/Volumes/F <1>" }], "and off it goes, to the one that's picked");
  reply = { need: 38200000000, places: [drive({ why: "No room." })] };
  await page.bigClick("get", "qwen4-35b");
  [d] = dialogs.pop();
  ok(words(d).startsWith("There's no room for Qwen 4 35B yet") && words(d).includes("Close Check again") && !words(d).includes("Download"), `nowhere to go: ${words(d)}`);

  const remove = async (row, engines, gone) => {
    asked.length = toasts.length = calls.length = 0;
    page.setS({ big_models: real.mac24, big_rows: [{ ...base, ...row }], engines, device: {} });
    reply = gone;
    await page.bigClick("remove", "qwen4-35b");
    return [asked[0], toasts[0] && toasts[0][0], calls[0] && calls[0].slice(0, 2)];
  };
  eq(await remove({ state: "ready", engine: true, copies: ["Fast One"] }, [{ id: "qwen4-35b", status: "ready" }], { name: "Qwen 4 35B", freed: 76400000000 }),
    ["Remove Qwen 4 35B from this computer? Its 38.2 GB on disk is freed for good. You can download it again from Browse.\n\nIt's running now, so it's stopped first. Its copy on Fast One goes too.", "Removed Qwen 4 35B: 76.4 GB is free again", ["DELETE", "/api/big-models/qwen4-35b"]], "Remove");
  eq((await remove({ state: "ready", engine: true, own: true }, [], { name: "Qwen 4 35B", own: true })).slice(0, 2), ["Take Qwen 4 35B off Chimera? Its file stays where it is.", "Qwen 4 35B is off Chimera. Its file is where it was."], "a file of theirs");
  eq((await remove({ state: "ready", engine: true, away: true, drive: "Old" }, [], { name: "Qwen 4 35B", left: "Old" })).slice(0, 2), ["Remove Qwen 4 35B from this computer? Old isn't plugged in, so its 38.2 GB there stays until you delete it. You can download it again from Browse.", "Qwen 4 35B is removed. Its files are still on Old."], "its drive is away");
  eq((await remove({ state: "stopped", done: 5000000000 }, [], { name: "Qwen 4 35B", freed: 5000000000 }))[0], "Remove Qwen 4 35B? The 5.0 GB that came is deleted.", "half a download");
  answer = false;
  eq((await remove({ state: "stopped" }, [], {})).slice(1), [undefined, undefined], "no: nothing happens");

  // Moved: "Remove this copy" in Drives, once it's on more than one drive.
  const D = { stripes: [{ volumes: [{ models: [{ engine: "qwen4-35b" }] }] }], drives: [], internal: { volumes: [{ models: [{ engine: "qwen4-35b" }, { engine: "mine" }] }] } };
  const copyBtn = (r, m, v, d) => { page.setS({ big_models: real.mac24, big_rows: [{ ...base, state: "ready", engine: true, ...r }], engines: [], device: {} }); return page.bigCopyBtn(d || D, { engine: "qwen4-35b", path: "/Volumes/F <1>/Qwen 4 35B/a.gguf", copied: true, ...m }, { mount: "/Volumes/F", ...v }); };
  ok(copyBtn().includes('data-big="uncopy"') && copyBtn().includes('data-big-at="/Volumes/F &lt;1&gt;/Qwen 4 35B/a.gguf"') && copyBtn().includes(">Remove this copy<"), copyBtn());
  eq([copyBtn({}, {}, {}, { internal: D.internal }), copyBtn({}, {}, { mount: "" }), copyBtn({ own: true }, { copied: false }), copyBtn({}, { engine: "mine" }), copyBtn({ engine: false })], ["", "", "", "", ""], "not its only one, not while the drives are busy, not a file of theirs, not an engine of theirs");
  asked.length = toasts.length = calls.length = drives = 0; answer = true; reply = { freed: 38200000000 };
  page.setS({ big_models: real.mac24, big_rows: [{ ...base, state: "ready", engine: true }], engines: [{ id: "qwen4-35b", status: "ready" }], device: {} });
  await page.bigClick("uncopy", "qwen4-35b", "/Users/alex/x/a.gguf");
  eq([asked[0], calls[0], toasts[0][0], drives], ["Remove Qwen 4 35B from this computer's drive? Its 38.2 GB there is freed for good, and it runs from its other copy.\n\nIt's running now, so it's stopped first.", ["POST", "/api/big-models/qwen4-35b/uncopy", { path: "/Users/alex/x/a.gguf" }], "Removed Qwen 4 35B from this computer's drive: 38.2 GB is free again", 1], "it's asked, and said");

  // Several of what a click does can't run at once, and what goes wrong is said.
  answer = true; toasts.length = calls.length = 0;
  reply = () => { throw new Error("That drive isn't plugged in any more."); };
  await Promise.all([page.bigClick("stop", "qwen4-35b"), page.bigClick("stop", "qwen4-35b")]);
  eq([calls.length, toasts], [1, [["That drive isn't plugged in any more.", true]]], "a second click does nothing, and an error is said");

  // Where the rest of the page takes it in.
  for (const [f, needle] of [["renderModels", 'if (typeof renderBigModels === "function") renderBigModels();'], ["renderOwned", 'typeof bigOwned === "function" && bigOwned(e)'], ["renderOwned", "rows.push(...bigOwnedRest())"], ["renderOwned", "bigPaint(box)"], ["render", "bigModelsEnded()"], ["modelWords", "bigCopyBtn(D, m, v)"]]) ok(fn(f).includes(needle), `app.js: ${f} has no ${needle}`);
  const html = web("index.html");
  ok(html.indexOf('src="app.js"') < html.indexOf('src="big-models.js"') && html.indexOf("big-models.css") < html.indexOf("webkit.css"), "loaded after app.js, and webkit.css is still the last word");
  ok(!/engines\.json<\/|set (them )?up by hand/i.test(html) && html.includes("Engines you set up yourself are in engines.json: take them out there."), "the words around it");
  console.log(`${checks - fails}/${checks} checks passed`);
  process.exit(fails ? 1 : 0);
})().catch((e) => { console.log("FAIL:", e.stack); process.exit(1); });
