// Run by newcomer_words_test.go with Node. What the page says to somebody who has just got Chimera: where something
// isn't there it names the place in the app that has it, it speaks of no model or computer they've never heard of,
// and a part of the Library with nothing to show isn't shown.
"use strict";
const fs = require("fs"), path = require("path");
const web = path.join(__dirname, "..", "web");
const app = fs.readFileSync(path.join(web, "app.js"), "utf8"), html = fs.readFileSync(path.join(web, "index.html"), "utf8");
const fn = (name) => {
  const at = app.search(new RegExp(`^(async )?function ${name}\\(`, "m"));
  if (at < 0) throw new Error(`app.js has moved: no ${name}`);
  return app.slice(at, app.indexOf("\n}\n", at) + 2);
};
const line = (start) => {
  const at = app.indexOf(`\n${start}`);
  if (at < 0) throw new Error(`app.js has moved: no ${start}`);
  return app.slice(at + 1, app.indexOf("\n", at + 1));
};
let checks = 0;
const ok = (cond, what) => { checks++; if (!cond) throw new Error(what); };
const words = (h) => String(h).replace(/<[^>]*>/g, " ").replace(/\s+/g, " ").trim();
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const els = {}, $ = (q) => (els[q] = els[q] || { html: "", hidden: false, classList: { toggle() {} } });

// ---------- the picks on a PC, where Ollama draws no pictures ----------
const S = { device: { info: { os: "Windows" } }, catalog: { items: [], roles: [{ role: "images", name: "Images", tag: "" }, { role: "audio", name: "Audio in", tag: "" }] }, engines: [], ollama_tools: { best: "" }, attach_tools: {} };
const styles = { rounds: [], grades: {}, pairs: [], round: "", loaded: false, error: "" }, skills = { list: [{ name: "mine", description: "x", files: [] }], builtins: [], loaded: true, error: "", chrome: false, allOff: false };
const chat = { files: [{ path: "a.csv" }] };
const env = {
  S, $, esc, styles, skills, chat, styleDlg: null, helperPick: () => "", releasedMonth: () => "", releasedDay: () => "", downloadButton: () => "", gb: String, plural: (n, w) => `${n} ${w}s`, swatchHTML: () => "",
  setHTML: (el, h) => { el.html = h; }, setProp: (el, k, v) => { el[k] = v; }, toolsFilesNeed: () => "", drawStyleStatus: () => {}, styleRound: () => styles.rounds.find((r) => r.id === styles.round),
  styleFrame: () => "", fitStyleFrames: () => {}, fillStyleControls: () => {}, chi: () => "", styleDlg: null, drawCompareCount: () => {},
  noBrowser: () => (S.device.info.os === "Linux" ? " <a>where to get one</a>" : ""), // asset-tools.js's, tested in web_asset_tools_test.js
};
const names = ["renderPicks", "renderStyles", "skillStatus", "renderSkills", "attachHint"];
const lib = new Function(...Object.keys(env), [line("const shortModel = "), line("const MODEL_PIC_EXT = "), line("const textsGo = "), line("const filesNeed = "), line("const skillWho = "), ...names.map(fn)].join("\n") + `\nreturn { filesNeed, ${names.join(", ")} };`)(...Object.values(env));
lib.renderPicks();
let w = words($("#picks").html);
ok(w === "Images Ollama makes pictures on Macs only. On a PC with an NVIDIA card Z-Image Turbo does: install it above, under Picture and 3D tools, and your whole network can use it. Audio in Nothing in the list fits well here.", w);
ok(html.indexOf('id="asset-tools"') < html.indexOf('id="picks"') && html.includes(">Picture and 3D tools</h2>"), "those tools stand above the picks, under that name");
S.device.info.os = "macOS";
lib.renderPicks();
ok(!words($("#picks").html).includes("NVIDIA"), "a Mac isn't told of it");

// ---------- where files go ----------
const need = "Files and folders go to a model on this computer that can read them: pick one below. Pictures work with any model.";
ok(lib.filesNeed() === need, lib.filesNeed());
ok(lib.attachHint() === "Other files go to a model on this computer that can read them, and there's none here yet. Any model takes pictures, up to 6.", lib.attachHint());
S.ollama_tools.best = "hf.co/acme/lamp:4b";
ok(lib.attachHint() === "Other files go to a model here that can read them, like lamp:4b: pick it in Model. Any model takes pictures, up to 6.", lib.attachHint());
S.engines = [{ name: "Big One" }];
ok(lib.filesNeed() === "Files and folders go to this computer's engines, like Big One: pick one below. Pictures work with any model.", lib.filesNeed());
ok(lib.attachHint().startsWith("Other files go to Big One (this computer's own): pick it in Model."), lib.attachHint());

// ---------- Library → Styles: rounds of pages to grade, there once somebody has made one ----------
const panel = $("#styles-panel"), grid = $("#style-grid");
$("#style-round"); $("#btn-style-compare");
lib.renderStyles();
ok(!panel.hidden && words(grid.html) === "Loading…", "while it's asked for, as before");
styles.loaded = true;
lib.renderStyles();
ok(panel.hidden === true && grid.html === "", `with none the part isn't there: ${grid.html}`);
styles.error = "Chimera didn't answer.";
lib.renderStyles();
ok(!panel.hidden && words(grid.html) === "Chimera didn&#39;t answer.", "an error is still said");
Object.assign(styles, { error: "", rounds: [{ id: "round-1", name: "Round 1", styles: [{ id: "slate", name: "Slate", description: "Dark" }] }], round: "round-1" });
grid.querySelectorAll = () => [];
lib.renderStyles();
ok(!panel.hidden && grid.innerHTML.includes('data-style="slate"'), "with a round it's there whole");
ok(html.includes('<div class="styles-panel" id="styles-panel">') && html.indexOf('id="styles-panel"') < html.indexOf('id="style-grid"') && html.indexOf('id="style-grid"') < html.indexOf('id="docs-panel"'), "the part that's hidden is Styles whole, and nothing else");

// ---------- skills with nothing to test them in ----------
const chrome = () => { lib.renderSkills(); return $("#skill-grid").html; };
ok(words(chrome()).endsWith("Chimera's own still go out as they came."), words(chrome()));
S.device.info.os = "Linux";
ok(words(chrome()).endsWith("as they came. where to get one"), words(chrome()));
skills.chrome = true;
ok(!chrome().includes("where to get one"), "with one here there's nothing to say");

// ---------- words that hang on what's here ----------
ok(app.includes("None yet. Models, Browse has some for pictures and 3D, and Settings, Heads makes one of your own.") && app.includes("No Heads installed yet. Models → Browse has some, for pictures and 3D."), "where Heads come from");
ok(app.includes('${plugins.some((p) => p.id === "mixxer") ? " Some Heads start switched off because lending them lends a lot: Mixxer'), "Mixxer is only named where its Head is");

// Nothing the page says names the computers, tools or sessions Chimera was made with.
const said = [html.replace(/<!--[^]*?-->/g, "")];
for (const f of fs.readdirSync(web)) if (/\.(js|html)$/.test(f) && !/^(index\.html|icons\.js|highlight\.js|three)/.test(f)) said.push(fs.readFileSync(path.join(web, f), "utf8").replace(/^\s*\/\/.*$/gm, "").replace(/\s\/\/ .*$/gm, "").replace(/\/\*[^]*?\*\//g, ""));
for (const re of [/\bFX\d\b/, /Studio over Tailscale/, /Perspective's/, /Claude Code session/, /DeepSeek (gets|reads|then|doesn't)/, /like DeepSeek\b(?! live)/, /studio-install\.sh/, /uv tool install/, /git clone/]) {
  for (const s of said) { const m = re.exec(s); ok(!m, `the page says "${m && s.slice(Math.max(0, m.index - 60), m.index + 60)}"`); }
}
console.log(`${checks} checks passed`);
