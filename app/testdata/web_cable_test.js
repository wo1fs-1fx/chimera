// Run by cable_test.go with Node. Two computers joined by a Thunderbolt cable, running one model
// as one (web/cable.js): the Network page draws them together, in the place of the first of them,
// the share each holds is suggested from the memory each has for models, and a computer's cable
// shows beside its name when it isn't in a pair.
"use strict";
const fs = require("fs"), path = require("path");
const src = fs.readFileSync(path.join(__dirname, "..", "web", "icons.js"), "utf8") + fs.readFileSync(path.join(__dirname, "..", "web", "cable.js"), "utf8"); // icons.js: the pixel icons
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const unitHTML = (d, icon = "its own icon") => `<div class="unit" data-name="${esc(d.name)}">${icon}</div>`;
const deviceIcon = (d) => (d.name === "FX1" ? "laptop" : "computer");
const document = { addEventListener() {}, getElementById() { return null; } };
const lib = new Function("esc", "unitHTML", "deviceIcon", "document", "S", src +
  "\nreturn { pairFit, suggestShare, pairGroups, rackWithPairs, pairStateWords, cableTag, splitBarHTML, pairGroupHTML };")(esc, unitHTML, deviceIcon, document, undefined);

let checks = 0;
const ok = (cond, what) => { checks++; if (!cond) throw new Error(what); };

// The share: in proportion to what each has for models, moved so both fit when they can.
// Qwen4 35B at 8 bits (35,063 MiB on the GPUs) on FX2 (25.9 GB for models) with FX1 (17.3 GB):
// FX1 holds 40%, as it did in the run that wrote 30 tokens a second.
const q8 = { gpu_bytes: 35063 * 2 ** 20, bytes: 60e9 };
ok(lib.suggestShare(q8, 25.9, 17.3) === 40, `FX2 with FX1: ${lib.suggestShare(q8, 25.9, 17.3)}`);
let f = lib.pairFit(q8, 40, 25.9, 17.3);
ok(f.fits && f.peerOK && f.meOK && Math.abs(f.peerNeed - 15.3) < 0.1 && Math.abs(f.meNeed - 23.56) < 0.1, `the fit at 40%: ${JSON.stringify(f)}`);
f = lib.pairFit(q8, 70, 25.9, 17.3);
ok(!f.peerOK && f.meOK, "70% is more than FX1 has");
// The Studio (72 GB for models) with FX1: FX1 holds a fifth.
ok(lib.suggestShare(q8, 72, 17.3) === 19, `the Studio with FX1: ${lib.suggestShare(q8, 72, 17.3)}`);
// A small helper: the proportion would put too much on it, so the share moves toward the host.
const mid = { gpu_bytes: 30e9 };
const s = lib.suggestShare(mid, 30, 12);
f = lib.pairFit(mid, s, 30, 12);
ok(f.peerOK && f.meOK, `30 GB on 30 + 12 GB: ${s} → ${JSON.stringify(f)}`);
// Too big for the two: it says so, and the suggestion still stays between 5 and 95.
const huge = { gpu_bytes: 80e9 };
f = lib.pairFit(huge, lib.suggestShare(huge, 25.9, 17.3), 25.9, 17.3);
ok(!f.fits, "80 GB fits in 43");
const hs = lib.suggestShare(huge, 25.9, 17.3);
ok(hs >= 5 && hs <= 95, `the share for a model too big: ${hs}`);

// The Network page: a pair's two computers, together, in the place of the first of them.
const dev = (id, name, extra) => ({ id, name, online: true, ...extra });
const fx2 = dev("a", "FX2", { pairs: [{ role: "host", peer: "b", peer_name: "FX1", engine: "q-pair", model: "Qwen4 35B Q8_0", state: "ready", share: 40, tok_s: 30.15, lent: true }] });
const fx1 = dev("b", "FX1", { pairs: [{ role: "helper", peer: "a", peer_name: "FX2", model: "Qwen4 35B Q8_0", state: "holding" }], cable: [{ ip: "169.254.37.164", peers: [{ id: "a", name: "FX2" }] }] });
const fx3 = dev("c", "FX3"), fx4 = dev("d", "FX4");
let html = lib.rackWithPairs([fx3, fx1, fx2, fx4]);
const order = [...html.matchAll(/data-name="([^"]+)"/g)].map((m) => m[1]);
ok(JSON.stringify(order) === JSON.stringify(["FX3", "FX2", "FX1", "FX4"]), `the rack's order: ${order}`);
ok((html.match(/class="pairing/g) || []).length === 1, "one pairing");
const pairing = html.slice(html.indexOf('<div class="pairing'), html.indexOf('data-name="FX4"'));
ok(pairing.includes("Working as one") && pairing.includes("Qwen4 35B Q8_0") && pairing.includes("s-ready"), "the band says they work as one");
ok(pairing.includes("FX2 60%") && pairing.includes("FX1 40%"), "the split: " + pairing);
ok(pairing.includes("Running · 30.1 tokens a second") || pairing.includes("Running · 30.2 tokens a second"), "its speed");
ok(pairing.includes('<span class="px cable" role="img" aria-label="FX2 and FX1, joined by a cable"></span>') && pairing.includes('<span class="chi-led" data-state="connected">') && pairing.includes("Shared with the network"), "its still picture, its light and that it's lent");
ok(/<span class="pair-now"><span class="chi-led" data-state="connected"><\/span><span>Running[^<]*<\/span><\/span><span class="pair-lent">/.test(pairing), "the light stands beside its words, with who may use it under them");
const outline = require("fs").readFileSync(require("path").join(__dirname, "..", "web", "cable.css"), "utf8").match(/\n\.pairing\.s-ready, \.pairing\.s-starting \{ border-color: rgba\((\d+), (\d+), (\d+), ([\d.]+)\)/).slice(1).map(Number);
ok(outline.slice(0, 3).map((v) => v.toString(16)).join("") === "b39ddb" && outline[3] > .7, "an outline in the cable's purple holds the two that work as one: " + outline);
ok(pairing.includes('data-name="FX2"><span class="px tether computer on"></span>') && pairing.includes('data-name="FX1"><span class="px tether laptop on"></span>'), "each computer as what it is, its screen at their work: " + pairing);
ok(html.slice(0, html.indexOf('<div class="pairing')).includes("its own icon") && !html.slice(html.indexOf('data-name="FX4"')).includes("tether"), "the others keep their icons");
ok(pairing.indexOf('data-name="FX2"') < pairing.indexOf('data-name="FX1"'), "the computer running it first");

// Resting, starting, a reason it can't run, stopped with an error.
let w = lib.pairStateWords({ state: "stopped", lent: true }, "FX2", "FX1");
ok(w.led === "idle" && w.micro === "standby" && w.text.startsWith("Resting"), "resting: " + JSON.stringify(w));
w = lib.pairStateWords({ state: "stopped", why: "FX1 hasn't turned on \"Lend this computer's memory over the cable\"" }, "FX2", "FX1");
ok(w.cls === "amber" && w.text.includes("hasn't turned on"), "a reason: " + JSON.stringify(w));
w = lib.pairStateWords({ state: "starting" }, "FX2", "FX1");
ok(w.micro === "orbit" && w.text.includes("across FX2 and FX1"), "starting: " + JSON.stringify(w));
w = lib.pairStateWords({ state: "error", why: "the layer server stopped" }, "FX2", "FX1");
ok(w.cls === "brick" && w.micro === "error", "an error: " + JSON.stringify(w));
html = lib.rackWithPairs([fx3, { ...fx2, pairs: [{ ...fx2.pairs[0], state: "stopped" }] }, fx1]);
ok(html.includes("Joined by a cable") && !html.includes("Working as one") && html.includes("s-stopped"), "a pair at rest says it's joined, not working");
ok(html.includes('<span class="px tether computer"></span>') && html.includes('<span class="px tether laptop"></span>'), "and its screens are dark: " + html);
html = lib.rackWithPairs([{ ...fx2, pairs: [{ ...fx2.pairs[0], state: "starting" }] }, fx1]);
ok(html.includes('<span class="px tether computer on joining"></span>') && html.includes('<span class="px tether laptop on joining"></span>'), "joining up, they come on slower");

// The helper offline: the two are drawn apart.
html = lib.rackWithPairs([fx2, { ...fx1, online: false }]);
ok(!html.includes('class="pairing') && (html.match(/class="unit"/g) || []).length === 2, "an offline helper");
// A host with two models set up with one helper: the one at work, and how many more.
html = lib.rackWithPairs([{ ...fx2, pairs: [{ ...fx2.pairs[0], model: "Small", state: "stopped" }, fx2.pairs[0]] }, fx1]);
ok(html.includes("Qwen4 35B Q8_0") && html.includes("+1 more") && html.includes("Working as one"), "the one at work of two");

// With no cable between them, a pair set up on the two isn't drawn as one: only while the cable
// joins them or its model runs, and for 5 minutes after the cable was last seen.
const fx1Bare = { ...fx1, cable: [], pairs: [] }, fx2Rest = { ...fx2, pairs: [{ ...fx2.pairs[0], state: "stopped", why: "FX1 isn't at the other end of a cable now" }] };
const t0 = 1_000_000_000;
html = lib.rackWithPairs([fx2Rest, { ...fx1Bare, id: "z" }], t0);
ok(!html.includes('class="pairing') && (html.match(/class="unit"/g) || []).length === 2, "no cable, never seen: apart");
const fx2RestZ = { ...fx2Rest, pairs: [{ ...fx2Rest.pairs[0], peer: "z" }] }, fx1Z = { ...fx1Bare, id: "z" };
html = lib.rackWithPairs([fx2RestZ, fx1Z], t0);
ok(!html.includes('class="pairing'), "a pair at rest with no cable: apart");
html = lib.rackWithPairs([fx2RestZ, { ...fx1Z, cable: [{ ip: "169.254.9.9", peers: [{ id: "a", name: "FX2" }] }] }], t0);
ok(html.includes("Joined by a cable"), "the cable plugged in: one");
html = lib.rackWithPairs([fx2RestZ, fx1Z], t0 + 2 * 60_000);
ok(html.includes("Joined by a cable") && html.includes("at the other end of a cable now"), "two minutes after it was pulled: still one, saying so");
html = lib.rackWithPairs([fx2RestZ, fx1Z], t0 + 5 * 60_000 + 1);
ok(!html.includes('class="pairing') && (html.match(/class="unit"/g) || []).length === 2, "five minutes after: apart");
html = lib.rackWithPairs([{ ...fx2RestZ, pairs: [{ ...fx2RestZ.pairs[0], state: "ready", why: "" }] }, fx1Z], t0 + 60 * 60_000);
ok(html.includes("Working as one"), "running: one, whatever the cable list says");
html = lib.rackWithPairs([fx2RestZ, { ...fx1Z, cable: [{ ip: "169.254.9.9", peers: [{ id: "q", name: "FX7" }] }] }], t0 + 2 * 60 * 60_000);
ok(!html.includes('class="pairing'), "a cable to some other computer doesn't join them");

// A computer's cable beside its name, when it isn't in a pair.
ok(lib.cableTag(fx3) === "", "no cable, no tag");
ok(lib.cableTag({ ...fx3, cable: [{ ip: "169.254.1.2", peers: [{ id: "x", name: "FX1" }] }] }).includes("Cabled to FX1"), "a cable to FX1");
ok(lib.cableTag(fx1) === "", "one in a pair says so on the pair's band");
// Names are escaped.
ok(!lib.splitBarHTML("<b>x</b>", "y", 50, 50, 0).includes("<b>"), "a name with markup");

console.log(`${checks} checks passed`);
