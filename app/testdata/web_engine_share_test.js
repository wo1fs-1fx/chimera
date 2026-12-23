// Run by engine_share_test.go with Node. An engine (a model outside Ollama, such as one read from
// an SSD as it runs) is in the Network page's list of this computer's models with the same Shared
// box as Ollama's, and on its card under Models → Advanced; shared, it can be by name only.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const fn = (name) => {
  const at = app.search(new RegExp(`(async )?function ${name}\\(`));
  if (at < 0) throw new Error(`app.js has moved: no ${name}`);
  return app.slice(at, app.indexOf("\n}\n", at) + 2);
};
const tip = app.match(/^const BY_NAME_TIP = .*;$/m)[0];
const ladder = app.match(/^const ladderOf = .*;$/m)[0]; // these engines have one window each: no ladder
const away = app.match(/^const ollamaAway = .*;$/m)[0];
let checks = 0;
const ok = (cond, what) => { checks++; if (!cond) throw new Error(what); };

const els = {}, boxes = {};
const S = { device: { name: "FX1", info: {} }, settings: {}, profile: {}, ollama: { status: "running", models: [] }, engines: [] };
let sent = null, toasts = [], answer = null;
const env = {
  S, $: (q) => (els[q] = els[q] || {}), setHTML: (el, html) => { el.html = html; },
  esc: (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c])),
  hwLine: () => null, ctxWord: (n) => `${Math.round(n / 1024)}K`, normModel: (s) => s, canChat: () => true, fmtGB: (n) => `${(n / 1e9).toFixed(1)} GB`, shortModel: (s) => s,
  engineLED: () => "off", engineLine: (e) => `${e.name} is ${e.status}.`,
  api: async (method, url, body) => { sent = { method, url, body }; if (answer instanceof Error) throw answer; return answer; },
  toast: (t, bad) => toasts.push([t, !!bad]),
};
const writes = fs.readFileSync(path.join(__dirname, "..", "web", "awake.js"), "utf8").match(/^function set(?:Text|Prop|Attr)\(.*$/gm).join("\n");
const lib = new Function(...Object.keys(env), [writes, tip, ladder, away, fn("mineEngineHTML"), fn("setEngineShared"), fn("renderMine"), fn("renderEngines")].join("\n")
  + "\nreturn { mineEngineHTML, setEngineShared, renderMine, renderEngines };")(...Object.values(env));
const qwen = { id: "qwen4-35b-q4", name: "Qwen4 35B <4-bit>", status: "stopped", context: 131072, max_tokens: 8192, by_name_only: true };
const box = (html, what) => { const m = html.match(new RegExp(`<input type="checkbox" data-engine-${what}="qwen4-35b-q4"([^>]*)>`)); return m && { on: / checked/.test(m[1]), off: / disabled/.test(m[1]) }; };

// The list on the Network page.
let h = lib.mineEngineHTML(qwen);
ok(box(h, "lend") && !box(h, "lend").on && h.includes("<span>Not shared</span>") && h.includes('class="model off"'), `not shared: ${h}`);
ok(!box(h, "byname"), "by name shows only once it's shared");
ok(h.includes("Qwen4 35B &lt;4-bit&gt;") && !h.includes("<4-bit>"), "its name is escaped");
ok(h.includes("outside Ollama, up to 128K context"), `what it is: ${h}`);
const grown = { ...qwen, context: 32768, grows: true, limit: 131072, ladder: [{ id: qwen.id, window: 32768 }, { id: qwen.id, window: 131072 }] };
ok(lib.mineEngineHTML(grown).includes("up to 128K context"), "one whose window grows: as far as it goes");
ok(lib.mineEngineHTML({ ...grown, ladder: [grown.ladder[0], { id: "bigger", window: 131072 }] }).includes("up to 32K context"), "one of a model's versions: its own");
h = lib.mineEngineHTML({ ...qwen, lend: true, status: "ready" });
ok(box(h, "lend").on && h.includes("<span>Shared</span>") && h.includes('class="model"') && h.includes("running"), `shared: ${h}`);
ok(box(h, "byname").on, "by name only to begin with");
ok(!box(lib.mineEngineHTML({ ...qwen, lend: true, by_name_only: undefined }), "byname").on, "or for any chat");
h = lib.mineEngineHTML({ ...qwen, lend: true, pair: true });
ok(!h.includes("<input") && h.includes("Cable pairs") && h.includes(">Shared<"), `a cable pair's: ${h}`);
h = lib.mineEngineHTML({ ...qwen, status: "missing", error: "Can't find the model at /Volumes/X (is the drive plugged in?)" });
ok(h.includes("is the drive plugged in?") && box(h, "lend"), `its drive away: ${h}`);

// The whole list: engines with Ollama's models, counted together; and without Ollama.
S.engines = [{ ...qwen, lend: true }, { ...qwen, id: "other", name: "Other" }];
S.ollama.models = [{ name: "qwen3.5:2b", size: 3e9 }, { name: "hydra:1.0", size: 2.9e9 }];
S.settings.unshared = ["hydra:1.0"];
lib.renderMine();
ok(els["#mine-note"].textContent === "2 of 4 shared when you connect", `the count: ${els["#mine-note"].textContent}`);
const at = (what) => els["#mine-models"].html.indexOf(what);
ok(at('data-engine-lend="qwen4-35b-q4"') >= 0 && at('data-engine-lend="qwen4-35b-q4"') < at('data-engine-lend="other"') && at('data-engine-lend="other"') < at("qwen3.5:2b"), "engines first, then Ollama's");
S.ollama = { status: "stopped", models: [] };
lib.renderMine();
ok(els["#mine-models"].html.includes('data-engine-lend="other"') && els["#mine-models"].html.includes("Your Ollama models show up here once Ollama is running"), "without Ollama they're still there");
ok(els["#mine-note"].textContent === "1 of 2 shared when you connect", `without Ollama: ${els["#mine-note"].textContent}`);
S.ollama = { status: "running", models: [] };
lib.renderMine();
ok(els["#mine-models"].html.includes("No Ollama models yet") && box(els["#mine-models"].html, "lend"), "no Ollama models yet");
S.engines = [];
lib.renderMine();
ok(els["#mine-models"].html === '<p class="blank">No models yet. Models has picks that fit this computer.</p>' && els["#mine-note"].textContent === "", "no engines: as before");

// Its card under Models → Advanced.
S.engines = [qwen];
lib.renderEngines();
let card = els["#engines"].html;
ok(box(card, "lend") && !box(card, "lend").on && box(card, "byname").off && box(card, "byname").on, `its card: ${card}`);
ok(card.includes("Only your own chats on this computer use it.") && !card.includes("engines.json"), "its card says whose it is");
S.engines = [{ ...qwen, lend: true }];
lib.renderEngines();
card = els["#engines"].html;
ok(box(card, "lend").on && !box(card, "byname").off && card.includes("Your network sees it as <b>qwen4-35b-q4</b>"), `its card, shared: ${card}`);
S.engines = [{ ...qwen, lend: true, pair: true }];
lib.renderEngines();
ok(!els["#engines"].html.includes("<input") && els["#engines"].html.includes("Shared with your network: change that under Cable pairs."), "a pair's card");

// A click: what's sent, what's said, and the box put back when it fails.
(async () => {
  const el = { checked: true };
  answer = { ...qwen, lend: true };
  await lib.setEngineShared(el, "qwen4-35b-q4", { lend: true });
  ok(sent.method === "POST" && sent.url === "/api/engines/qwen4-35b-q4/settings" && JSON.stringify(sent.body) === '{"lend":true}', `sent ${JSON.stringify(sent)}`);
  ok(toasts.at(-1)[0] === "Qwen4 35B <4-bit> is shared with your network, as qwen4-35b-q4", toasts.at(-1)[0]);
  answer = new Error("no");
  await lib.setEngineShared(el, "qwen4-35b-q4", { lend: false });
  ok(el.checked === false && toasts.at(-1)[1], "put back when it fails");
  for (const [needle, what] of [
    ["if (el.dataset.engineLend !== undefined) { setEngineShared(el, el.dataset.engineLend, { lend: el.checked }); return; }", "the Shared box"],
    ["if (el.dataset.engineByname !== undefined) { setEngineShared(el, el.dataset.engineByname, { by_name_only: el.checked }); return; }", "the by-name box"],
  ]) ok(app.includes(needle), `app.js has moved: ${what}'s click`);
  console.log(`${checks}/${checks} checks passed`);
})().catch((e) => { console.log(e.message); process.exit(1); });
