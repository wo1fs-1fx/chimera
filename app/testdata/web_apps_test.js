// The person's apps that models may use (web/apps.js): Settings' list and switches, and what Session says of one.
// Run by TestThePageListsTheAppsModelsMayUse.
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
let n = 0, bad = 0;
const check = (what, ok, more) => { n++; if (!ok) { bad++; console.log("FAIL " + what + (more ? "\n  " + more : "")); } };

const web = path.join(__dirname, "..", "web");
const app = fs.readFileSync(path.join(web, "app.js"), "utf8");
const words = /function listWords\(items\) \{[\s\S]*?\n\}/.exec(app)[0];
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const box = { hidden: true, html: "" }, sent = [], said = [];
let phone = false, change = null, rail = 0, fail = null, answer = { apps: [] };
const ctx = vm.createContext({ esc, view: "settings", Date, encodeURIComponent, toast: (m) => said.push(m), $: (q) => (q === "#settings-apps" ? box : null), setHTML: (el, h) => { el.html = h; }, railSoon: () => { rail++; },
  api: async (method, p, body) => { sent.push([method, p, body]); if (fail) throw new Error(fail); return answer; }, document: { documentElement: { classList: { contains: () => phone } }, addEventListener: (what, f) => { if (what === "change") change = f; } } });
vm.runInContext(words + "\n" + fs.readFileSync(path.join(web, "apps.js"), "utf8") + "\nthis.myApps = myApps; this.renderAppsSettings = renderAppsSettings; this.appWords = appWords;", ctx);
const settle = () => new Promise((r) => setTimeout(r, 5));
const node = { id: "chimeranode", name: "chimeraNODE", what: "spreadsheets as boards", version: "0.1.0", where: "~/Applications/chimeraNODE.app", on: true, known: true, free: ["help"], asks: ["read", "create"], each: ["mail"], fenced: true, open: true };
const paint = { id: "paint_box", name: "Paint <Box>", what: "paints", where: "/Applications/Paint Box.app", on: false, free: ["tint"], why: "Its printer isn't there." };

(async () => {
  ctx.renderAppsSettings();
  await settle();
  check("with no app here nothing shows", box.hidden && box.html === "" && sent.length === 1 && sent[0][1] === "/api/apps");

  answer = { apps: [node, paint] };
  ctx.myApps.at = 0;
  ctx.renderAppsSettings();
  await settle();
  const rows = box.html.split("<li").slice(1);
  check("a row and a switch for each", !box.hidden && rows.length === 2 && /data-app="chimeranode"[^>]* checked>/.test(rows[0]) && /data-app="paint_box"/.test(rows[1]) && !/ checked>/.test(rows[1]), box.html);
  check("what it does without asking, and what it asks for", rows[0].includes("Spreadsheets as boards. It can: help; read and create, asking you first; mail, asking you every time.") && rows[0].includes("<small>0.1.0, open now</small>") && !rows[1].includes("<small>"), rows[0]);
  check("an app Chimera doesn't know says so, and that it isn't fenced", rows[1].includes("Paint &lt;Box&gt;") && !rows[1].includes("<Box>") && rows[1].includes("Its printer isn&#39;t there.") && rows[1].includes("Chimera doesn&#39;t know this app")
    && rows[1].includes("it can reach whatever you can") && !rows[0].includes("doesn&#39;t know"), rows[1]);
  check("Session is drawn again once they're known", rail > 0);
  check("their switches work", !/ disabled/.test(box.html) && !/on the Mac/.test(box.html), box.html);
  phone = true;
  ctx.renderAppsSettings();
  await settle();
  check("on a phone they only say how they stand, and where they're turned", (box.html.match(/data-app="[^>]* disabled>/g) || []).length === 2 && /switched on and off on the Mac\./.test(box.html), box.html);
  phone = false;
  ctx.renderAppsSettings();
  await settle();
  check("not asked for with every state", sent.length === 2);

  check("Session says what a chat's model can do with one", String(ctx.appWords("chimeranode")) === "help; read and create, asking you first; mail, asking you every time,true", String(ctx.appWords("chimeranode")));
  check("one that's off, or gone", String(ctx.appWords("paint_box")) === "switched off in Settings,false" && String(ctx.appWords("other")) === "isn't on this computer now,false");
  ctx.myApps.list[0] = { ...node, free: [], asks: [], each: [], why: "It needs Node.js 20 or newer, from nodejs.org." };
  check("one that can't work says why", String(ctx.appWords("chimeranode")) === "It needs Node.js 20 or newer, from nodejs.org.,false");

  const flip = (id, checked) => { const el = { dataset: { app: id }, checked }; return change({ target: { closest: (q) => (q === "[data-app]" ? el : null) } }).then(() => el); };
  answer = { apps: [node, { ...paint, on: true }] };
  await flip("paint_box", true);
  const last = sent[sent.length - 1];
  check("the switch tells Chimera", last[0] === "POST" && last[1] === "/api/apps/paint_box" && last[2].on === true && /data-app="paint_box"[^>]* checked>/.test(box.html), JSON.stringify(last));
  fail = "that app isn't on this computer";
  const el = await flip("paint_box", false);
  check("a switch that didn't take goes back, and says why", el.checked === true && said[0] === fail, JSON.stringify(said));
  fail = null;
  ctx.myApps.list = null;
  ctx.myApps.at = Date.now();
  check("not known yet: nothing's said", ctx.appWords("chimeranode") === null);
  console.log(`${n - bad} of ${n} checks passed`);
  process.exit(bad ? 1 : 0);
})();
