// Run by helper_github_test.go with Node. The small helper's row, the last of Models → Browse's picks: what it's for, where
// it can come from in every kind of network, its download from Chimera's page on GitHub as it goes on, stops, fails and
// ends, and what each button asks for.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const fn = (name) => {
  const at = app.search(new RegExp(`^(async )?function ${name}\\(`, "m"));
  if (at < 0) throw new Error(`app.js has moved: no ${name}`);
  return app.slice(at, app.indexOf("\n}\n", at) + 2);
};
const line = (re) => { const m = app.match(re); if (!m) throw new Error(`app.js has moved: ${re}`); return m[0]; };
let checks = 0;
const ok = (cond, what) => { checks++; if (!cond) throw new Error(what); };

const toasts = [], asked = [], dl = { queue: [], active: null, progress: {} };
const S = { version: "1.3.0", ollama: { status: "running", can_start: true }, network: { joined: false }, hosting: { enabled: false }, helper: null };
let refuse = "";
const env = {
  S, dl, inApp: false, esc: (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c])),
  toast: (t, bad) => toasts.push([t, !!bad]), api: async (m, p) => { asked.push(`${m} ${p}`); if (refuse) throw new Error(refuse); return { ok: true }; },
};
const names = ["ollamaWords", "helperPick", "hydraFigures", "hydraAsk", "hydraEnded"];
const lib = new Function(...Object.keys(env), [line(/^const gb = .*$/m), line(/^const dlSize = .*$/m), line(/^const ollamaReady = .*$/m), line(/^let hydraGoing = .*$/m), line(/^const SMALL_HELPER_DOES = .*$/m), ...names.map(fn)].join("\n") +
  `\nreturn { ${names.join(", ")} };`)(...Object.values(env));
const words = (h) => h.replace(/<[^>]*>/g, " ").replace(/&#39;/g, "'").replace(/&amp;/g, "&").replace(/\s+/g, " ").trim();
const get = (more) => ({ total: 2889512416, need_gb: 6.8, ...more });
const row = (helper, more) => {
  Object.assign(S, { network: { joined: false }, hosting: { enabled: false }, ollama: { status: "running", can_start: true } }, more);
  S.helper = { model: "hydra:1.0", installed: false, offered: false, size_gb: 0, sharing: false, installing: false, devices: [], ...helper };
  const html = lib.helperPick();
  ok(html.split("<div").length === 2 && html.endsWith("</div>") && html.split("<span").length === html.split("</span>").length, `whole: ${html}`);
  return { html, words: words(html), act: (html.match(/data-act="([\w-]+)"/g) || []).join(" "), tip: words((html.match(/data-act="[\w-]+" title="([^"]*)"/) || [])[1] || ""), off: / disabled/.test(html) };
};
const member = { network: { joined: true } }, host = { network: { joined: true }, hosting: { enabled: true } };

// In no network, in one whose host hasn't got it, and on the host itself: from GitHub.
let r = row({ get: get() });
ok(r.words === "Small helper hydra:1.0 decides whether a picture tool should take a message 2.9 GB Get it" && r.act === 'data-act="get-hydra"' && !r.off, `no network: ${r.words}`);
ok(r.tip === "Downloads it from Chimera's page on GitHub (2.9 GB). It needs 6.8 GB free while it's set up.", r.tip);
r = row({ get: get() }, member);
ok(r.words === "Small helper hydra:1.0 decides whether a picture tool should take a message 2.9 GB Get it" && r.tip.endsWith("set up. Your network's host doesn't have it: once it does, the other computers can copy it from there."), `a host without it: ${r.tip}`);
r = row({ get: get() }, host);
ok(r.words.endsWith("Get it") && r.tip.endsWith("set up. The other computers in your network can then copy it from this one."), `on the host: ${r.tip}`);

// A host that has it: its copy comes first, as before, whatever a download left.
r = row({ offered: true, size_gb: 2.9, get: get({ state: "stopped", done: 1.2e9 }) }, member);
ok(r.words === "Small helper hydra:1.0 decides whether a picture tool should take a message 2.9 GB Get from host" && r.act === 'data-act="get-helper"' && r.tip === "Copies it from your network's host (2.9 GB)", `from the host: ${r.words} / ${r.tip}`);
r = row({ installing: true, offered: true, size_gb: 2.9, get: get() }, member);
ok(r.words === "Small helper hydra:1.0 decides whether a picture tool should take a message 2.9 GB Getting it from the host…" && !r.act, `copied in another window: ${r.words}`);
dl.progress.helper = { pct: 5, text: "5% of 2.9 GB" };
r = row({ installing: true, offered: true, size_gb: 2.9, get: get() }, member);
ok(r.html.includes('data-dl="helper"') && !r.act, "copied from this window");
delete dl.progress.helper;

// Here already.
r = row({ installed: true, offered: true, sharing: true, size_gb: 2.9 }, host);
ok(r.words === "Small helper hydra:1.0 decides whether a picture tool should take a message 2.9 GB Installed, shared" && !r.act, r.words);
r = row({ installed: true });
ok(r.words === "Small helper hydra:1.0 decides whether a picture tool should take a message Installed" && !r.act, r.words);

// Under way, started in this window or another one: how far it is and Stop. The row stays as it is from one second to
// the next (a button that's drawn again under the pointer loses the click); only the figures are painted anew.
r = row({ get: get({ state: "running", doing: "download", done: 1e9, rate: 5e6 }) });
ok(r.act === 'data-act="stop-hydra"' && r.words === "Small helper hydra:1.0 decides whether a picture tool should take a message Stop" && r.html.includes('class="dl pget" data-dl="hydra"'), `under way: ${r.html}`);
ok(dl.progress.hydra.pct === 34 && dl.progress.hydra.text === "34% of 2.9 GB", JSON.stringify(dl.progress.hydra));
const before = r.html;
r = row({ get: get({ state: "running", doing: "download", done: 2.6e9, rate: 4e6 }) });
ok(r.html === before && dl.progress.hydra.text === "89% of 2.9 GB", `painted, not drawn again: ${JSON.stringify(dl.progress.hydra)}`);
row({ get: get({ state: "running", doing: "setup", done: 2889512416 }) });
ok(dl.progress.hydra.text === "Setting it up…" && dl.progress.hydra.pct === 100, JSON.stringify(dl.progress.hydra));
row({ get: get({ state: "running", doing: "ollama" }) });
ok(dl.progress.hydra.text === "Starting…" && dl.progress.hydra.pct === 0, JSON.stringify(dl.progress.hydra));
row({ get: get({ state: "running", doing: "ollama" }) }, { ollama: { status: "installing", can_start: true, getting: { what: "download", done: 5e8, total: 1.7e9 } } });
ok(dl.progress.hydra.text === "Getting Ollama ready: 500 MB of 1.7 GB", JSON.stringify(dl.progress.hydra));
r = row({ offered: true, size_gb: 2.9, get: get({ state: "running", doing: "download", done: 1e9 }) }, member);
ok(r.act === 'data-act="stop-hydra"', "a host that gets it meanwhile doesn't hide what's under way");

// Stopped, or left from another day: what's here, and Go on.
r = row({ get: get({ state: "stopped", done: 1.2e9, need_gb: 5.6 }) });
ok(r.words === "Small helper hydra:1.0 decides whether a picture tool should take a message 1.2 GB of 2.9 GB Go on" && r.act === 'data-act="get-hydra"', r.words);
ok(r.tip === "Downloads it from Chimera's page on GitHub (2.9 GB), from where it was: 1.2 GB of it is here. It needs 5.6 GB free while it's set up.", r.tip);
r = row({ get: get({ done: 6.4e8, need_gb: 6.1 }) });
ok(r.words === "Small helper hydra:1.0 decides whether a picture tool should take a message 640 MB of 2.9 GB Go on", r.words);
r = row({ get: get({ state: "stopped" }) });
ok(r.words.endsWith("2.9 GB Get it"), `stopped before anything came: ${r.words}`);

// Failed: why stays on the page, and Try again.
r = row({ get: get({ state: "failed", done: 1.2e9, error: "GitHub <b>can't</b> be reached." }) });
ok(r.words === "Small helper hydra:1.0 decides whether a picture tool should take a message 1.2 GB of 2.9 GB Try again GitHub &lt;b&gt;can't&lt;/b&gt; be reached." && r.html.includes('class="fine warn perr"'), r.html);

// No Ollama that Chimera could start: nothing to press.
r = row({ get: get() }, { ollama: { status: "missing", can_start: false } });
ok(r.off && r.tip === "Ollama isn't running", `no Ollama: ${r.html}`);

// It has ended: said once, wherever the person is.
row({ get: get({ state: "running", doing: "setup" }) });
lib.hydraEnded();
ok(!toasts.length, "not while it runs");
row({ installed: true });
lib.hydraEnded(); lib.hydraEnded();
ok(toasts.length === 1 && toasts[0][0] === "The small helper is set up on this computer" && !toasts[0][1], JSON.stringify(toasts));
row({ get: get({ state: "running", doing: "download" }) }); lib.hydraEnded();
row({ get: get({ state: "failed", error: "The disk is full." }) }); lib.hydraEnded(); lib.hydraEnded();
ok(toasts.length === 2 && toasts[1][0] === "Small helper: The disk is full." && toasts[1][1], JSON.stringify(toasts));
row({ get: get({ state: "running", doing: "download" }) }); lib.hydraEnded();
row({ get: get({ state: "stopped", done: 5 }) }); lib.hydraEnded();
ok(toasts.length === 2, "a stop needs no word");

(async () => {
  await lib.hydraAsk("get"); await lib.hydraAsk("stop");
  ok(asked.join(", ") === "POST /api/helper/get, POST /api/helper/stop", asked.join(", "));
  row({ installed: true }); lib.hydraEnded();
  ok(toasts.length === 2, "stopped, and here some other way: not this download's doing");
  await lib.hydraAsk("get"); lib.hydraEnded(); // over before the page heard that it ran
  ok(toasts.length === 3 && toasts[2][0] === "The small helper is set up on this computer", JSON.stringify(toasts));
  row({ get: get({ state: "failed", error: "The disk is full." }) }); // from an earlier try
  await lib.hydraAsk("get"); lib.hydraEnded();
  ok(toasts.length === 3 && lib.helperPick().includes('data-act="stop-hydra"'), "an earlier try's end isn't this one's");
  row({ get: get({ state: "failed", error: "Ollama couldn't take it in." }) }); lib.hydraEnded();
  ok(toasts.length === 4 && toasts[3][0] === "Small helper: Ollama couldn't take it in.", JSON.stringify(toasts));
  refuse = "It needs about 6.8 GB free while it's set up, and there's 3.1 GB. Make some room and try again.";
  await lib.hydraAsk("get"); lib.hydraEnded();
  ok(toasts.length === 5 && toasts[4][0] === `Small helper: ${refuse}` && toasts[4][1], JSON.stringify(toasts[4]));
  for (const [act, call] of [["get-hydra", 'hydraAsk("get")'], ["stop-hydra", 'hydraAsk("stop")'], ["get-helper", "getHelper()"]]) ok(app.includes(`    case "${act}": ${call}; return;`), `${act}'s click`);
  ok(/^  hydraEnded\(\);$/m.test(fn("render")), "render says when it has ended");
  // The planner is retired (Dec 29 2026): nobody is urged to get this one, and no word on the page still says it plans.
  r = row({ get: get() });
  ok(/class="btn small quiet" data-act="get-hydra"/.test(r.html) && /title="The small helper decides whether a picture tool should take a message\. Hydra doesn&#39;t need it, and without it the quickest model decides\."/.test(r.html), `a quiet button, and what it's for: ${r.html}`);
  ok(/\}\)\.join\(""\) \+ helperPick\(\)\);/.test(fn("renderPicks")), "it's the last of the picks");
  const page = app.replace(/^\s*\/\/.*$/gm, "") + fs.readFileSync(path.join(__dirname, "..", "web", "index.html"), "utf8");
  ok(!/Hydra 1\.0|plans? (and reviews )?long tasks|role === "planner"|planner:/i.test(page.replace(/t\.planner_\w+/g, "")), `the page still says: ${(page.match(/.{60}(Hydra 1\.0|plans? (and reviews )?long tasks|role === "planner"|planner:).{40}/i) || [])[0]}`);
  console.log(`${checks} checks passed`);
})().catch((e) => { console.error(e.message); process.exit(1); });
