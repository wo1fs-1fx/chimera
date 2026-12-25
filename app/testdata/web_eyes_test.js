// Run by eyes_test.go with Node. A model that could see pictures but came without its vision file says so in its row on
// the Models page, with a button that adds it; the host's Network page offers the same for its other computers.
"use strict";
const fs = require("fs"), path = require("path");
const web = (f) => fs.readFileSync(path.join(__dirname, "..", "web", f), "utf8");
const src = web("eyes.js");
let checks = 0;
const ok = (cond, what) => { checks++; if (!cond) throw new Error(what); };

const S = { device: { id: "me" }, eyes: { rows: {}, host: true }, network: { devices: [] } };
let click = null, sent = null, toasts = [], asked = [], yes = true, answer = null, slots = [];
const env = {
  S,
  esc: (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c])),
  fmtGB: (n) => `${(n / 1e9).toFixed(1)} GB`, plural: (n, w) => `${n} ${w}${n === 1 ? "" : "s"}`,
  $$: (q) => slots.filter((x) => (q === "[data-eyes]" ? x.dataset.eyes : x.dataset.eyesNet)), setHTML: (el, h) => { el.html = h; },
  api: async (method, url, body) => { sent = { method, url, body }; if (answer instanceof Error) throw answer; return { ok: true }; },
  toast: (t, bad) => toasts.push([t, !!bad]), confirm: (t) => { asked.push(t); return yes; },
  document: { addEventListener: (_, f) => { click = f; } },
};
const lib = new Function(...Object.keys(env), src + "\nreturn { eyesSlot, eyesHTML, eyesNetSlot, eyesNetHTML, renderEyes };")(...Object.values(env));
const press = async (html, word) => { // the button with that word on it, pressed
  const m = [...html.matchAll(/<button type="button" class="[^"]*" data-eyes-act="([^"]*)" data-key="([^"]*)">([^<]*)<\/button>/g)].find((x) => x[3].startsWith(word));
  if (!m) throw new Error(`no button "${word}" in ${html}`);
  const b = { dataset: { eyesAct: m[1], key: m[2].replace(/&amp;/g, "&") }, disabled: false };
  sent = null;
  await click({ target: { closest: () => b } });
  ok(!b.disabled, "the button stays off");
  return sent;
};

(async () => {
  const key = "ollama:qwen4-code:latest", row = (o) => { S.eyes.rows[key] = { bytes: 902822048, ...o }; return lib.eyesHTML(key); };
  ok(lib.eyesSlot("ollama:other") === "" && lib.eyesHTML("ollama:other") === "", "a model with nothing to say of it has a line");
  let h = row({ state: "missing" });
  ok(lib.eyesSlot(key).includes(`data-eyes="${key}"`), "it has no line in its row");
  ok(h.includes("Can't see pictures: it came without its vision file.".replace(/'/g, "&#39;")) && h.includes("Add it (0.9 GB)"), h);
  let s = await press(h, "Add it");
  ok(s.url === "/api/eyes/add" && s.body.model === key && asked.length === 0, `added: ${JSON.stringify(s)}`);
  h = row({ state: "waiting" });
  ok(h.includes("comes next") && h.includes("Stop"), h);
  h = row({ state: "getting", done: 410000000 });
  ok(h.includes("45% of 0.9 GB") && h.includes('style="width:45%"'), h);
  s = await press(h, "Stop");
  ok(s.url === "/api/eyes/stop" && s.body.model === key, JSON.stringify(s));
  ok(row({ state: "getting", done: 9e9 }).includes("100% of"), "past the end");
  h = row({ state: "adding" });
  ok(h.includes("Putting its vision file in") && !h.includes("<button"), h);
  h = row({ state: "failed", error: "The drive is <full>." });
  ok(h.includes("couldn&#39;t be added. The drive is &lt;full&gt;.") && h.includes("Try again"), h);
  answer = new Error("There's no vision file to add to that one.");
  await press(h, "Try again");
  ok(toasts.length === 1 && toasts[0][1] && toasts[0][0].startsWith("There's no"), JSON.stringify(toasts));
  answer = null;
  for (const st of ["added", "has"]) {
    h = row({ state: st });
    yes = false; asked = [];
    ok((await press(h, "Take it out")) === null && asked.length === 1 && asked[0].includes("out of qwen4-code:latest?"), `${st}: taken out unasked: ${asked}`);
    yes = true;
    s = await press(h, "Take it out");
    ok(s.url === "/api/eyes/take" && s.body.model === key, JSON.stringify(s));
  }
  ok(row({ state: "added" }).includes("sees pictures"), "it says so once it's there");

  // The Network page of the host.
  const d = { id: "fx4", name: "FX4", online: true, eyes: { lack: 2, bytes: 1806825888, models: ["Qwen <4>", "Flash Next"] } };
  const net = (o) => lib.eyesNetHTML({ ...d, eyes: { ...d.eyes, ...o } });
  ok(lib.eyesNetSlot(d).includes('data-eyes-net="fx4"'), "no line for another computer");
  ok(lib.eyesNetSlot({ ...d, id: "me" }) === "" && lib.eyesNetSlot({ ...d, online: false }) === "" && lib.eyesNetSlot({ ...d, eyes: undefined }) === "", "a line for this one, one that's off or one that lacks none");
  S.eyes.host = false;
  ok(lib.eyesNetSlot(d) === "", "a computer that doesn't host offers it");
  S.eyes.host = true;
  h = net({});
  ok(h.includes("2 models can&#39;t see pictures yet.") && h.includes("Add vision files (1.8 GB)") && h.includes('title="Qwen &lt;4&gt;, Flash Next"'), h);
  s = await press(h, "Add vision files");
  ok(s.url === "/api/eyes/send" && s.body.devices.length === 1 && s.body.devices[0] === "fx4", JSON.stringify(s));
  ok(net({ lack: 1, bytes: 9e8 }).includes("1 model can&#39;t") && net({ lack: 1, bytes: 9e8 }).includes("Add its vision file (0.9 GB)"), "one");
  ok(net({ lack: 9 }).includes("Flash Next and more"), "more than are named");
  s = await press(net({ state: "asked" }), "Cancel");
  ok(s.url === "/api/eyes/cancel" && s.body.devices[0] === "fx4", JSON.stringify(s));
  ok(net({ state: "getting", done: 1, total: 4 }).includes("Getting a vision file: 25%") && net({ state: "getting" }).includes("Getting vision files…"), "on its way");
  h = net({ state: "failed", error: "Qwen: the drive is full" });
  ok(h.includes('title="Qwen: the drive is full"') && h.includes("Try again"), h);
  ok(net({ state: "failed", lack: 0 }) === "" && net({ state: "declined" }).includes("switched off in its Settings"), "over, and nothing lacks one");
  ok(net({ state: "done", lack: 0 }).includes("have their vision files now") && net({ state: "done", lack: 1 }).includes("Add its vision file"), "done");
  ok(net({ lack: 0 }) === "" && lib.eyesNetHTML(undefined) === "", "nothing to say");

  // They're filled in where they are, without the rows around them being drawn again.
  slots = [{ dataset: { eyes: key } }, { dataset: { eyesNet: "fx4" } }, { dataset: { eyesNet: "gone" } }];
  S.network.devices = [d];
  row({ state: "missing" });
  lib.renderEyes();
  ok(slots[0].html.includes("Add it") && slots[1].html.includes("Add vision files") && slots[2].html === "", "the lines aren't filled in");

  // The page has the lines in its rows, and the script and its styles.
  const app = web("app.js"), big = web("big-models.js"), page = web("index.html");
  ok(app.includes("eyesSlot(`ollama:${m.name}`)") && app.includes("eyesSlot(`engine:${e.id}`)") && big.includes("eyesSlot(`engine:${e.id}`)") && app.includes("eyesNetSlot(d)"), "a row without its line");
  ok((app.match(/renderEyes\(\)/g) || []).length === 2 && page.includes('src="eyes.js"') && page.includes('href="eyes.css"'), "nothing fills them in");
  // A state may come, and be drawn, between two of the page's scripts: this one is there before the first can draw.
  ok(page.indexOf('src="eyes.js"') < page.indexOf('src="app.js"') && page.indexOf('src="eyes.js"') > 0, "it's loaded after the page can be drawn");
  console.log(`${checks} checks`);
})().catch((e) => { console.error(e.message); process.exit(1); });
