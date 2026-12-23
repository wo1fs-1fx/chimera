// Run by web_dialogs_test.go with Node: what the page's dialogs send and keep, on the page's own code (app.js), with
// stand-ins for the boxes in them.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const fn = (from) => { const i = app.indexOf(from), j = app.indexOf("\n}\n", i); if (i < 0 || j < i) throw new Error(`app.js has moved: no ${from}`); return app.slice(i, j + 3); };
let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };
const settled = () => new Promise((r) => setTimeout(r, 5));

// One dialog of the page: box holds its parts by selector, said what Chimera was asked, open whether it's there.
function dialog(name, given) {
  const p = { said: [], toasts: [], asks: [], yes: true, open: false };
  const el = () => { const on = {}; return { value: "", textContent: "", hidden: false, dataset: {}, addEventListener(k, f) { on[k] = f; }, focus() {}, fire: async (k, e = {}) => { on[k]({ preventDefault() {}, stopPropagation() {}, ...e }); await settled(); } }; };
  const parts = {};
  const make = () => { const b = el(); b.remove = () => { p.open = false; }; p.box = b; for (const k of Object.keys(parts)) delete parts[k]; return b; };
  const $ = (q) => (parts[q] = parts[q] || el());
  const document = { createElement: make, body: { appendChild() { p.open = true; } }, addEventListener() {}, removeEventListener() {} };
  const api = async (how, where, body) => { p.said.push([how, where, body]); return given.answer(how, where, body); };
  const names = { $, document, api, esc: String, homePath: String, folderName: String, fmtNum: String, CHI_CLOSE: "", setHTML: (e, h) => { e.html = h; }, toast: (w) => p.toasts.push(w), confirm: (q) => { p.asks.push(q); return p.yes; }, railSoon() {}, loadDocs() {}, ...given.names };
  const code = `${fn(`function ${name}(`).replace(/^/, app.includes(`async function ${name}(`) ? "async " : "")} return ${name};`;
  return Object.assign(p, { $, run: new Function(...Object.keys(names), code)(...Object.values(names)), press: (dn) => p.box.fire("click", { target: { closest: (q) => (q === "[data-dn]" ? { dataset: { dn } } : null) } }) });
}

(async () => {
  // ---------- Docs → New collection: a typed path that's wrong can be put right ----------
  {
    const p = dialog("newDocsDialog", { answer: (how, where, body) => { if (where === "/api/pick-folder") return { path: "/docs/Picked" }; if (body.sources.includes("/docs/Manuls")) throw new Error("/docs/Manuls isn't there"); return {}; } });
    p.run();
    await p.press("make");
    same([p.$("#dn-err").textContent, p.said, p.open], ["Pick a folder or type a path first.", [], true], "nothing picked: nothing asked");
    await p.press("pick");
    p.$("#dn-path").value = "/docs/Manuls";
    await p.press("make");
    same([p.$("#dn-err").textContent, p.open], ["/docs/Manuls isn't there", true], "a typed path that isn't there: it says so, and stays open");
    p.$("#dn-path").value = "/docs/Manuals";
    await p.press("make");
    same([p.said.pop(), p.open], [["POST", "/api/docs", { name: "", sources: ["/docs/Picked", "/docs/Manuals"] }], false], "put right, the collection is made of what's shown");
  }

  // ---------- Session → the folder's notes file: what's on the disk now is what's changed ----------
  {
    const disk = { name: "CHIMERA.md", exists: true, text: "As an editor left it." };
    const chat = { current: "c1" }, notesFile = { for: "c1|/site", view: { ...disk, text: "As Session read it." } };
    const p = dialog("editNotesFile", { names: { chat, notesFile, railSess: () => ({ id: "c1", folder: "/site" }) }, answer: (how, where, body) => { if (how === "PUT") disk.text = body.text; return { ...disk }; } });
    await p.run();
    const box = p.$(".gn-text");
    same([box.value, p.open], ["As an editor left it.", true], "the box has the file as it is now");
    box.value = "Mine."; await p.$('[data-nf="save"]').fire("click");
    same([disk.text, p.asks, p.open, notesFile.view.text], ["Mine.", [], false, "Mine."], "saved without a question when nobody else changed it");
    await p.run();
    disk.text = "Changed meanwhile."; p.yes = false;
    p.$(".gn-text").value = "Mine again."; await p.$('[data-nf="save"]').fire("click");
    same([disk.text, p.asks, p.open], ["Changed meanwhile.", ["CHIMERA.md was changed since you opened it here. Save yours over it?"], true], "changed meanwhile: it asks, and no leaves the file and the box as they are");
    p.yes = true; await p.$('[data-nf="save"]').fire("click");
    same([disk.text, p.open], ["Mine again.", false], "yes saves it");
  }

  // ---------- the message box: a /name taken out by its chip's ×, and one put in from the Library ----------
  {
    const ta = { value: "", focus() {}, setSelectionRange() {} };
    const list = [{ name: "signal", style: true }, { name: "acid", style: true }, { name: "canvas-game" }];
    const names = { $: () => ta, skills: { list }, closeStyleDlg() {}, skillDlg: null, setView() {}, newChat() {}, autosize() {}, composeCalls() {} };
    const code = `${app.slice(app.indexOf("const commandList ="), app.indexOf("// The /name being typed at the cursor"))}\n${fn("function removeCall(")}\n${fn("function useCommand(")}\nreturn { removeCall, useCommand };`;
    const p = new Function(...Object.keys(names), code)(...Object.values(names));
    const after = (text, name) => { ta.value = text; p.removeCall(name); return ta.value; };
    const py = "```py\ndef f(x):\n    if x:\n        return 1  # /canvas-game\n```";
    same(after(`/canvas-game fix this:\n${py}\nand this /canvas-game.`, "canvas-game"), `fix this:\n${py}\nand this .`, "a name taken out leaves the code beside it as it was");
    same([after("make /signal a page", "signal"), after("a page /Signal", "signal"), after("see /signal/x `/signal`", "signal")], ["make a page", "a page ", "see /signal/x `/signal`"], "taken out where it's a call, with its space");
    const used = (text, name) => { ta.value = text; p.useCommand(name); return ta.value; };
    same([used("", "signal"), used("a page for Maple Farm", "signal"), used("/acid /canvas-game a page for  Maple Farm", "signal")],
      ["/signal ", "/signal a page for Maple Farm", "/signal /canvas-game a page for  Maple Farm"], "Use in a new chat keeps what was typed, and takes the place of the look picked before");
  }

  // ---------- "remember that ..." is kept, not sent: the box is empty again, and nothing it called stands under it ----------
  {
    const ta = { value: "remember that I want the /signal look" }, drawn = [];
    const names = { $: () => ta, chat: { files: [], busy: null }, rememberFromChat: async () => true, autosize() {}, composeCalls() { drawn.push(ta.value); }, attachFits: () => { throw new Error("it was sent"); } };
    await new Function(...Object.keys(names), `async ${fn("function send(opts")} return send;`)(...Object.values(names))();
    same([ta.value, drawn], ["", [""]], "after it was saved to the memory");
  }

  // ---------- the style lab: a note left for a star, and two parts clicked, before the first of them is saved ----------
  {
    const on = {}, styles = { round: "round-3", grades: { "round-3/acid": { stars: 2 } } };
    const cut = (from, to) => { const i = app.indexOf(from), j = app.indexOf(to, i); if (i < 0 || j < i) throw new Error(`app.js has moved: no ${from}`); return app.slice(i, j); };
    const names = { styles, styleGrade: (id) => styles.grades[`round-3/${id}`] || {}, fillStyleControls() {}, drawStyleStatus() {}, toast() {}, CSS: { escape: String },
      api: async (how, where, body) => { await settled(); return { ...body }; }, document: { addEventListener: (k, f) => { on[k] = f; }, querySelectorAll: () => [] } };
    new Function(...Object.keys(names), app.slice(app.lastIndexOf("}\n\n", app.indexOf("function saveStyleGrade(")) + 3, app.indexOf("\n// The frames lay")) + cut('document.addEventListener("click", (e) => {\n  const t = e.target.closest("[data-style-star]', '$("#style-round").addEventListener'))(...Object.values(names));
    const click = (dataset) => on.click({ target: { closest: () => ({ dataset, closest: () => ({ dataset: { style: "acid" } }) }) } });
    on.change({ target: { closest: () => ({ dataset: { styleNote: "acid" }, value: "Too green" }) } });
    click({ styleStar: "4" }); click({ stylePart: "type" }); click({ stylePart: "colours" }); click({ stylePart: "colours" });
    await new Promise((r) => setTimeout(r, 120));
    same(styles.grades["round-3/acid"], { stars: 4, note: "Too green", parts: { type: 1, colours: -1 } }, "each is kept");
  }
  console.log(`${checks - fails}/${checks} dialog checks passed`);
  process.exit(fails ? 1 : 0);
})();
