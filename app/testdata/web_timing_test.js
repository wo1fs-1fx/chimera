// Run by timing_test.go with Node. How fast each model is here, as Chimera timed it (timing.go): in this computer's
// list on the Network page, in the tips of the other computers' models, and under Models → Advanced.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const fn = (name) => {
  const at = app.search(new RegExp(`(async )?function ${name}\\(`));
  if (at < 0) throw new Error(`app.js has moved: no ${name}`);
  return app.slice(at, app.indexOf("\n}\n", at) + 2);
};
const line = (name) => app.match(new RegExp(`^const ${name} = .*;$`, "m"))[0];
let checks = 0;
const ok = (cond, what) => { checks++; if (!cond) throw new Error(what); };

const els = {}, S = { device: { name: "Den PC", info: {} }, settings: { max_model_gb: 7 }, ollama: { status: "running", models: [] }, engines: [] };
let answer = null, asked = [], toasts = [];
const env = {
  S, bench: { running: null }, $: (q) => (els[q] = els[q] || {}), setHTML: (el, html) => { el.html = html; }, setText: (el, t) => { el.text = t; }, chi: () => "",
  esc: (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c])),
  hwLine: () => null, ctxWord: (n) => `${Math.round(n / 1024)}K`, normModel: (s) => s, canChat: () => true, isHelper: () => false, fmtGB: (n) => `${(n / 1e9).toFixed(1)} GB`, gb: (n) => `${n} GB`,
  shortModel: (s) => s, ollamaAway: () => "", ollamaWords: () => "", mineEngineHTML: () => "", plural: (n, w) => `${n} ${w}s`, fitOf: (f) => ({ led: "ice", word: f }),
  api: async (method, url, body) => { asked.push([url, body]); if (answer instanceof Error) throw answer; return answer; }, toast: (t, bad) => toasts.push([t, !!bad]),
};
const lib = new Function(...Object.keys(env), [line("perSec"), line("speedTip"), fn("renderMine"), fn("renderInstalled"), fn("runBench")].join("\n")
  + "\nreturn { speedTip, renderMine, renderInstalled, runBench };")(...Object.values(env));
const M = (name, more) => ({ name, size: 6.6e9, param_size: "9B", caps: ["completion"], fits: "comfortable", ctx_max: 16384, need_gb: 7, ...more });
const rows = (models, settings = {}) => { // each model's row in this computer's list, by its name
  Object.assign(S, { settings: { max_model_gb: 7, unshared: [], ...settings } });
  S.ollama.models = models;
  lib.renderMine();
  return Object.fromEntries(els["#mine-models"].html.split('<div class="model').slice(1).map((h, i) => [models[i].name, h]));
};

// The list on the Network page.
let r = rows([M("quick:26b", { size: 18.7e9, fits: "tight", spill: "runs", tok_s: 31.2, read_s: 171 }), M("new:30b", { size: 25e9, fits: "too_big", spill: "untimed", ctx_max: 0 }),
  M("off:30b", { size: 25e9, fits: "too_big", spill: "untimed", ctx_max: 0 }), M("crawls:70b", { size: 30e9, fits: "too_big", spill: "slow", tok_s: 2.14 }), M("huge:120b", { size: 65e9, fits: "too_big", ctx_max: 0, over_limit: true }),
  M("bad:8b", { fault: "Ollama said <no>" }), M("limit:12b", { size: 8e9, over_limit: true }), M("plain:9b")], { unshared: ["off:30b"] });
ok(r["quick:26b"].includes("31 tokens/s") && r["quick:26b"].includes("part of it runs on the processor") && /data-share="quick:26b" checked/.test(r["quick:26b"]) && r["quick:26b"].includes("<span>Shared</span>"), `one that runs well: ${r["quick:26b"]}`);
ok(/data-share="new:30b" checked/.test(r["new:30b"]) && r["new:30b"].includes("Shared once timed") && r["new:30b"].startsWith(" off"), `one nobody has timed: ${r["new:30b"]}`);
ok(/data-share="off:30b" >/.test(r["off:30b"]) && r["off:30b"].includes("Not shared"), `one its person keeps: ${r["off:30b"]}`);
ok(r["crawls:70b"].includes("Too slow to lend") && r["crawls:70b"].includes("2.1 tokens a second") && !r["crawls:70b"].includes("<input"), `one that crawls: ${r["crawls:70b"]}`);
ok(r["huge:120b"].includes("Too big to lend") && !r["huge:120b"].includes("<input") && !r["huge:120b"].includes("limit"), `one that fits nowhere: that's why, not a limit nobody set: ${r["huge:120b"]}`);
ok(r["bad:8b"].includes("Didn't work") && r["bad:8b"].includes("Ollama said &lt;no&gt;") && !r["bad:8b"].includes("<no>"), `one that doesn't work: ${r["bad:8b"]}`);
ok(r["limit:12b"].includes("Over your 7 GB limit"), `over the limit: ${r["limit:12b"]}`);
ok(r["plain:9b"].includes("Shared") && !r["plain:9b"].includes("tokens/s"), `one that fits, not timed yet: ${r["plain:9b"]}`);
ok(els["#mine-note"].text === "2 of 8 shared when you connect", `the count: ${els["#mine-note"].text}`);
S.timing = "plain:9b";
ok(rows([M("plain:9b", { loaded: true })])["plain:9b"].includes("being timed"), "the one being timed");
S.timing = "";
let t = rows([M("froze:30b", { size: 25e9, fits: "too_big", spill: "untimed", ctx_max: 0, fault: "this computer stopped" }), M("both:30b", { size: 25e9, fits: "too_big", spill: "slow", tok_s: 2, over_limit: true, fault: "no" })]);
ok(t["froze:30b"].includes("Didn't work") && t["froze:30b"].includes("This computer stopped. Try it again") && !t["froze:30b"].includes("once timed"), `one bigger than the card that didn't work: ${t["froze:30b"]}`);
ok(t["both:30b"].includes("Over your 7 GB limit") && !t["both:30b"].includes("Didn't"), `a limit its person set comes first: ${t["both:30b"]}`);

// Another computer's models, in their tips.
ok(lib.speedTip(M("a", { tok_s: 31.2, read_s: 171, spill: "runs" })) === ", writes 31 tokens a second there and reads 171, part of it on the processor", lib.speedTip(M("a", { tok_s: 31.2, read_s: 171, spill: "runs" })));
ok(lib.speedTip(M("a", { tok_s: 6.24 })) === ", writes 6.2 tokens a second there" && lib.speedTip(M("a", { est_tok_s: 50 })) === "", "one that's only guessed says nothing");

// Models → Advanced: everything that's known, and the button.
S.ollama.models = [M("quick:26b", { fits: "tight", spill: "runs", tok_s: 31.2, read_s: 171, start_s: 23.6 }), M("new:30b", { fits: "too_big", spill: "untimed", est_tok_s: 12 }), M("huge:120b", { fits: "too_big" }), M("guess:9b", { est_tok_s: 47.4 })];
lib.renderInstalled();
const inst = els["#installed"].html.split('<div class="inst">').slice(1);
ok(inst[0].includes("<b>31</b> tokens/s measured, reads <b>171</b>") && inst[0].includes("ready in <b>24 s</b>") && inst[0].includes("data-bench"), inst[0]);
ok(inst[1].includes("data-bench") && !inst[1].includes("estimate"), `one bigger than the card can be timed by hand: ${inst[1]}`);
ok(!inst[2].includes("data-bench"), "one that fits nowhere can't");
ok(inst[3].includes("about 47 tokens/s (estimate)"), inst[3]);
(async () => {
  answer = { tok_s: 17.6, read_s: 118 };
  await lib.runBench("quick:26b");
  ok(asked[0][0] === "/api/benchmark" && asked[0][1].model === "quick:26b" && toasts[0][0] === "quick:26b writes 18 tokens a second here and reads 118" && !toasts[0][1], JSON.stringify(toasts));
  answer = new Error("quick:26b didn't work: no");
  await lib.runBench("quick:26b");
  ok(toasts[1][1] && toasts[1][0].includes("didn't work"), JSON.stringify(toasts[1]));
  console.log(`${checks} checks`);
})().catch((e) => { console.error(e); process.exit(1); });
