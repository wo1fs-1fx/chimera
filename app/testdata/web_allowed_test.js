// Settings: what was always allowed (web/allowed.js): run by TestThePageListsWhatWasAllowed.
"use strict";
const fs = require("fs"), vm = require("vm");
let n = 0, bad = 0;
const check = (what, ok, more) => { n++; if (!ok) { bad++; console.log("FAIL " + what + (more ? "\n  " + more : "")); } };

const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const box = { hidden: true, html: "" }, sent = [];
let click = null, answer = { grants: [] };
const ctx = vm.createContext({ esc, view: "settings", Date, toast: () => {}, $: (q) => (q === "#settings-allowed" ? box : null), setHTML: (el, h) => { el.html = h; },
  api: async (method, path, body) => { sent.push([method, path, body]); return answer; }, document: { addEventListener: (what, f) => { if (what === "click") click = f; } } });
vm.runInContext(fs.readFileSync(process.argv[2], "utf8") + "\nthis.allowed = allowed; this.renderAllowedSettings = renderAllowedSettings;", ctx);
const settle = () => new Promise((r) => setTimeout(r, 5));
(async () => {
  ctx.renderAllowedSettings();
  await settle();
  check("nothing shows while nothing is allowed", box.hidden && box.html === "" && sent.length === 1 && sent[0][1] === "/api/grants");
  answer = { grants: [{ kind: "read", what: "/Users/alex/Down<b>loads", words: "Reading what's in ~/Down<b>loads" }, { kind: "app", what: "paint_box" }] };
  ctx.allowed.at = 0;
  ctx.renderAllowedSettings();
  await settle();
  check("a row for each, escaped", !box.hidden && (box.html.match(/class="mem-row"/g) || []).length === 2 && !box.html.includes("<b>loads") && box.html.includes("Reading what&#39;s in ~/Down&lt;b&gt;loads") && box.html.includes("app: paint_box"), box.html);
  ctx.renderAllowedSettings();
  await settle();
  check("not asked for with every state", sent.length === 2);
  await click({ target: { closest: () => ({ dataset: { allowed: "1" } }) } });
  await settle();
  const took = sent.find((x) => x[0] === "POST");
  check("Take back names that one", took && took[1] === "/api/grants/remove" && took[2].kind === "app" && took[2].what === "paint_box", JSON.stringify(sent));
  ctx.view = "chat";
  ctx.allowed.at = 0;
  const asked = sent.length;
  ctx.renderAllowedSettings();
  await settle();
  check("not asked for outside Settings", sent.length === asked);
  console.log(`${n - bad} of ${n} checks passed`);
  process.exit(bad ? 1 : 0);
})();
