// Run by ollama_builtin_test.go with Node. What the page says of Ollama while none answers: Chimera's
// own being got ready, downloaded or started, or an installed one to open, in the Network page's box,
// the first-run card, the models' list and the download buttons.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const html = fs.readFileSync(path.join(__dirname, "..", "web", "index.html"), "utf8");
const writes = fs.readFileSync(path.join(__dirname, "..", "web", "awake.js"), "utf8").match(/^function set(?:Text|Prop|Attr)\(.*$/gm).join("\n");
const fn = (name) => {
  const at = app.search(new RegExp(`(async )?function ${name}\\(`));
  if (at < 0) throw new Error(`app.js has moved: no ${name}`);
  return app.slice(at, app.indexOf("\n}\n", at) + 2);
};
const line = (name) => {
  const m = app.match(new RegExp(`^const ${name} = .*;$`, "m"));
  if (!m) throw new Error(`app.js has moved: no ${name}`);
  return m[0];
};
let checks = 0;
const ok = (cond, what) => { checks++; if (!cond) throw new Error(what); };
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));

const els = {}, toasts = [], dl = { progress: {}, on: new Map() };
const S = { ollama: { status: "running", models: [] }, settings: { setup_done: true, auto_start_ollama: true }, network: { joined: true }, hosting: { enabled: false }, engines: [] };
let pulls = 0;
const env = {
  S, esc, dl, $: (q) => (els[q] = els[q] || { html: "", textContent: "" }), setHTML: (el, h) => { el.html = h; }, toast: (t, bad) => toasts.push([t, !!bad]),
  plural: (n, w) => `${n} ${w}${n === 1 ? "" : "s"}`, normModel: (s) => s, render: () => {}, eyesSlot: () => "", renderEyes: () => {}, api: (how, to) => { if (to === "/api/ollama/pull") pulls++; return Promise.resolve({ ok: true }); }, chi: () => "", openSetup: () => {}, setupStep: "closed",
  fmtGB: (n) => `${(n / 1e9).toFixed(1)} GB`, isHelper: () => false, canChat: () => true, removing: new Set(), engineLED: () => "off", ctxWordK: String,
};
const names = ["ollamaWords", "renderOllama", "renderSetupGate", "queuePull", "downloadButton", "renderOwned"];
const which = app.match(/^  const o = S\.ollama;\n  setText\(\$\("#ollama-which"\), .*;$/m)[0]; // Settings' line, a part of renderSettings
const lib = new Function(...Object.keys(env), [writes, `function renderWhich() {\n${which}\n}`, line("dlSize"), line("ollamaReady"), line("ollamaAway"), line("OLLAMA_STOP"), line("OLLAMA_GET"), ...names.map(fn)].join("\n") + `\nreturn { dlSize, ollamaReady, renderWhich, ${names.join(", ")} };`)(...Object.values(env));
const words = (h) => h.replace(/<[^>]*>/g, " ").replace(/\s+/g, " ").trim();
const show = (o) => {
  S.ollama = { models: [], ...o };
  lib.renderOllama(); lib.renderSetupGate(); lib.renderOwned(); lib.renderWhich();
  return { box: words(els["#ollama-status"].html), act: els["#ollama-actions"].html, card: words(els["#su-ollama"].html), cardHTML: els["#su-ollama"].html, list: words(els["#owned"].html), which: els["#ollama-which"].textContent };
};
const total = 1678084821;

// Chimera's own on a Mac: unpacked, started, running. Nothing to press, nowhere to get it from.
let p = show({ status: "installing", can_start: true, getting: { what: "unpack", done: 1, total: 9 } });
ok(p.box === "Getting Ollama ready…" && p.act === "" && p.card === "Getting Ollama ready…" && !p.cardHTML.includes("button"), `unpacked: ${JSON.stringify(p)}`);
ok(p.list === "Getting Ollama ready… Its models show up here once it's running.", p.list);
ok(!lib.ollamaReady() && lib.downloadButton("x:1b").includes("disabled"), "a download can't start yet");
p = show({ status: "starting", can_start: true });
ok(p.box === "Starting Ollama…" && p.act === "" && p.card === "Starting Ollama…" && lib.ollamaWords() === "Starting Ollama…", `starting: ${JSON.stringify(p)}`);
p = show({ status: "running", version: "0.40.21", ours: true, models: [] });
ok(p.box === "Running, version 0.40.21 No models downloaded yet" && p.which === "Running now: version 0.40.21, started by Chimera." && lib.ollamaWords() === "", `running: ${JSON.stringify(p)}`);
ok(p.card === "Ollama is running with 0 models.", p.card);
p = show({ status: "running", version: "0.40.21", ours: true, away: "/Volumes/Big <1>/models" });
ok(p.box.endsWith("The folder your models are in isn&#39;t there now (/Volumes/Big &lt;1&gt;/models). They&#39;re back once its drive is plugged in.") && p.list === p.box.slice(p.box.indexOf("The folder")), `their drive isn't there: ${JSON.stringify(p)}`);
p = show({ status: "running", version: "0.12.3" });
ok(p.which === "Running now: version 0.12.3, started outside Chimera.", p.which);

// It won't start: why, and a button that tries again. A download from the page has it started too.
p = show({ status: "stopped", can_start: true, error: "Ollama didn't start: <b>no room</b>" });
ok(p.box === "Not running Ollama didn&#39;t start: &lt;b&gt;no room&lt;/b&gt;." && words(p.act) === "Start Ollama" && p.act.includes('data-act="open-ollama"'), `won't start: ${JSON.stringify(p)}`);
ok(p.card === "Ollama didn&#39;t start: &lt;b&gt;no room&lt;/b&gt;. Start Ollama" && p.list.endsWith("Start it from Network."), `${p.card} / ${p.list}`);
ok(lib.ollamaReady() && !lib.downloadButton("x:1b").includes("disabled"), "a download starts it");
lib.queuePull("x:1b");
ok(pulls === 1 && toasts.length === 0 && p.which === "", "and is queued");

// A computer with none: downloaded, with how far it is and a Stop; stopped, with how to get it after all.
p = show({ status: "installing", can_start: true, getting: { what: "download", done: 640300000, total } });
ok(p.box === "Getting it ready: 640 MB of 1.7 GB It runs your models, and is downloaded once." && p.act.includes('data-act="stop-ollama-download"') && words(p.act) === "Stop", `downloading: ${JSON.stringify(p)}`);
ok(p.card === "Getting Ollama ready: 640 MB of 1.7 GB Stop" && p.list === "Getting Ollama ready: 640 MB of 1.7 GB. Its models show up here once it's running.", `${p.card} / ${p.list}`);
ok(show({ status: "installing", can_start: true, getting: { what: "download", done: 0, total } }).card.startsWith("Getting Ollama ready: 0 MB of 1.7 GB"), "at its start");
lib.queuePull("y:1b");
ok(pulls === 1 && toasts.pop()[0] === "Ollama isn't ready yet. Download it once it is.", "a model's download waits for that");
p = show({ status: "missing", get_bytes: total });
ok(p.box === "Not here yet It runs your models. Chimera can get it for you: 1.7 GB, once." && words(p.act) === "Get Ollama" && p.act.includes('data-act="open-ollama"'), `stopped: ${JSON.stringify(p)}`);
ok(p.card === "Chimera runs your models with Ollama, and can get it for you: 1.7 GB, once. Get Ollama" && !p.cardHTML.includes("ollama.com"), p.card);
p = show({ status: "missing", get_bytes: total, error: "Chimera couldn't download Ollama: github.com said 503" });
ok(p.box.includes("couldn&#39;t download Ollama: github.com said 503.") && p.card.includes("said 503."), `it failed: ${p.box}`);

// Where Chimera has none of its own to start, everything is as it was.
p = show({ status: "stopped", installed: true });
ok(p.box === "Not running Chimera needs Ollama to lend your GPU." && words(p.act) === "Open Ollama" && p.card === "Ollama isn't running. You'll need it to lend your GPU. Open Ollama" && p.list.endsWith("Open it from Network."), `an installed one: ${JSON.stringify(p)}`);
lib.queuePull("z:1b");
ok(!lib.ollamaReady() && toasts.pop()[0] === "Start Ollama first, then download.", "it isn't started for a download");
ok(show({ status: "starting" }).box === "Opening Ollama…", "opened");
p = show({ status: "missing" });
ok(p.box === "Not installed Install Ollama, open it once, then come back." && p.act.includes("https://ollama.com/download") && p.cardHTML.includes("https://ollama.com/download"), `none: ${JSON.stringify(p)}`);
p = show({ status: "missing", error: "Ollama needs macOS 14 or newer, and this Mac has macOS 13" });
ok(p.box === "Not installed Ollama needs macOS 14 or newer, and this Mac has macOS 13." && p.act === "" && p.card === p.box.slice(14) && !p.cardHTML.includes("ollama.com"), `a Mac that's too old for it: ${JSON.stringify(p)}`);
S.settings.auto_start_ollama = false;
ok(show({ status: "missing" }).box.includes("switch on Chimera&#39;s own in Settings"), "and Chimera's own switched off");
ok(show({ status: "checking" }).box === "Checking…", "before the first look");

// Below Steps at once: how many answers at once Ollama gives, in Chimera's words, and a button when there's something to press.
{
  const places = new Function("S", "$", [writes, fn("renderOllamaPlaces")].join("\n") + "\nreturn renderOllamaPlaces;")(S, env.$);
  const row = (v) => { S.ollama = { status: "running", models: [], places: v }; places(); return ["", "-say", "-do"].map((x) => env.$(`#ollama-places${x}`)).flatMap((el, i) => i === 1 ? [el.textContent] : i ? [el.hidden, el.textContent] : [el.hidden]); };
  ok(row(undefined)[0] === true, "nothing to say, nothing there");
  ok(row({ say: "One <at> a time.", button: "Let Ollama answer 4 at once" }).join("|") === "false|One <at> a time.|false|Let Ollama answer 4 at once", "said, with its button");
  ok(row({ say: "Opening Ollama anew…" }).join("|") === "false|Opening Ollama anew…|true|", "and without one");
  ok(fn("renderSettings").includes("renderOllamaPlaces();"), "drawn with the settings");
  const at = html.indexOf('id="ollama-places"');
  ok(at > html.indexOf('data-setting="max_slots"') && at < html.indexOf('data-setting="max_model_gb"') && html.includes('id="ollama-places-do" data-act="ollama-places"'), "below Steps at once");
}

// While Chimera's own comes up, the models to pick from are those of the last time: a chat keeps its own.
{
  const env2 = { S, pickedModel: (v) => v.startsWith("here:") ? { here: true, model: v.slice(5) } : v.startsWith("dev:") ? { device: v.split(":")[1], model: v.split(":").slice(2).join(":") } : { model: v } };
  const lib2 = new Function(...Object.keys(env2), [line("ollamaModels"), fn("pickedOllama")].join("\n") + "\nreturn { ollamaModels, pickedOllama };")(...Object.values(env2));
  S.device = { name: "Studio" }; S.network = { devices: [] };
  const known = [{ name: "qwen3:14b", caps: ["completion", "thinking"] }];
  S.ollama = { status: "starting", can_start: true, models: [], known };
  ok(lib2.ollamaModels() === known && lib2.pickedOllama("here:qwen3:14b").m === known[0] && lib2.pickedOllama("here:qwen3:14b").device === "Studio", "offered while it starts");
  S.ollama = { status: "running", models: [{ name: "llama3.2:3b" }], known };
  ok(lib2.ollamaModels().length === 1 && lib2.pickedOllama("here:qwen3:14b") === null, "once it runs, only what it has");
  S.ollama = { status: "stopped", models: [] };
  ok(lib2.ollamaModels().length === 0 && lib2.pickedOllama("here:qwen3:14b") === null, "none with no Ollama");
  const pickers = fn("refreshPickers");
  ok(pickers.includes("ollamaModels().filter(forChat)") && !pickers.includes("S.ollama.models"), "the picker lists those");
  // Offline offers only what runs on this computer: not a cloud model, which Ollama passes a chat on to.
  const list = new Function("ollamaModels", "forChat", "offline", "bySize", `return ${pickers.match(/const local = (.*?);/)[1]};`);
  const picks = (off) => list(() => [{ name: "gpt-oss:120b-cloud", remote: "ollama.com" }, { name: "qwen3:14b" }], () => true, () => off, () => 0).map((m) => m.name).join();
  ok(picks(false) === "gpt-oss:120b-cloud,qwen3:14b" && picks(true) === "qwen3:14b", `a model that runs elsewhere, Offline and not: ${picks(false)} / ${picks(true)}`);
}

// The Models page says where such a model runs, in place of what it would need here.
{
  const cloud = { name: "gpt-oss:120b-cloud", param_size: "116.8B", size: 384, caps: ["completion"], fits: "comfortable", need_gb: 3.1, ctx_max: 131072, remote: "ollama.com" }, own = { ...cloud, name: "qwen3:14b", remote: undefined };
  show({ status: "running", models: [cloud, own] });
  const rows = els["#owned"].html.split('<div class="own">').map(words);
  ok(rows[1].includes("116.8B, chat, runs on ollama.com") && rows[2].includes("116.8B, chat ") && !rows[2].includes("runs on"), rows.join(" / "));
  const cards = new Function(...Object.keys(env), "bench", "fitOf", "gb", "ctxWord", [writes, fn("renderInstalled")].join("\n") + "\nreturn renderInstalled;")(...Object.values(env), { running: null }, () => ({ led: "ice", word: "Runs well" }), (n) => `${n} GB`, () => "128K");
  cards();
  const [, a, b] = els["#installed"].html.split('<div class="inst">').map(words);
  ok(a.includes("runs on ollama.com , not on this computer") && !a.includes("needs about") && !a.includes("context"), a);
  ok(b.includes("needs about 3.1 GB") && b.includes("up to 128K context here") && !b.includes("runs on"), b);
}

ok(html.includes("Use Chimera's own Ollama</span><input type=\"checkbox\" data-setting=\"auto_start_ollama\">") && html.split("auto_start_ollama").length === 2, "the switch, once");
for (const act of ["open-ollama", "stop-ollama-download", "ollama-places"]) ok(app.includes(`case "${act}":`), `${act} does something`);
console.log(`${checks} checks passed`);
