// Run by hydra_file_test.go with Node. One text file for any model with Hydra on (web/hydra.js, web/app.js): what the paper
// clip takes, what's said of what's attached, and what can be sent. As arguments: the kinds of file, the most bytes and the
// words for both as Go has them. Without Hydra all of it is as it was.
"use strict";
const fs = require("fs"), path = require("path");
const web = path.join(__dirname, "..", "web"), read = (f) => fs.readFileSync(path.join(web, f), "utf8").replace(/^"use strict";/, ""), app = read("app.js");
const [kinds, most, is] = [process.argv[2].split(","), Number(process.argv[3]), process.argv[4]];
const fn = (name) => { const at = app.search(new RegExp(`^(async )?function ${name}\\(`, "m")); if (at < 0) throw new Error(`the page has moved: no ${name}`); return app.slice(at, app.indexOf("\n}\n", at) + 2); };
const line = (from) => { const at = app.indexOf("\n" + from); if (at < 0) throw new Error(`the page has moved: no ${from}`); return app.slice(at + 1, app.indexOf("\n", at + 1)); };
const on = (from) => { const at = app.indexOf("\n" + from); if (at < 0) throw new Error(`the page has moved: no ${from}`); return app.slice(at + 1, app.indexOf("\n});\n", at) + 4); };
let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };
const file = (p, size = 2000) => ({ path: p, file: { name: p, size, type: /png$/.test(p) ? "image/png" : "" } });

function page({ hydra = false, mode = "hydra", eng = null, tools = "" } = {}) {
  const els = {}, said = [], menus = [];
  const $ = (q) => (els[q] = els[q] || { q, checked: false, hidden: false, value: "", classes: new Set(), on: {}, clicks: 0, addEventListener(k, f) { this.on[k] = f; }, removeAttribute(k) { delete this[k]; }, click() { this.clicks++; }, focus() {},
    get classList() { const c = this.classes; return { toggle: (n, v) => (v ? c.add(n) : c.delete(n)), add: (n) => c.add(n), remove: (n) => c.delete(n) }; } });
  let engine = eng;
  const env = { $, $$: () => [], S: { device: { id: "here", name: "Studio", owner: "Alex" }, engines: [], ollama_tools: {}, network: { joined: true, devices: [] } }, offline: () => mode === "offline", pickedModel: () => ({ model: "" }),
    chat: { files: [], busy: null, current: "" }, attachEngine: () => engine, normModel: (n) => n, forChat: () => true, ollamaModels: () => [], sameOwner: () => true, deviceLabel: (n) => n, engineFor: () => null, shortModel: (n) => n, pickedOllama: () => null,
    esc: (s) => String(s), plural: (n, w) => `${n} ${w}s`, setProp: (e, k, v) => { e[k] = v; }, setText: (e, v) => { e.text = v; }, setAttr: () => {}, setHTML: (e, v) => { e.html = v; }, toast: (w) => said.push(w), showRailAt: () => {}, syncOpenChat: () => {}, setBusy: () => {},
    localStorage: { getItem: () => null, setItem: () => {} }, fmtBytes: (n) => `${Math.round(n / 1024)} KB`, chatSees: () => false, toolsFilesNeed: () => tools, FOLDER_ICON: "", CHI_CLOSE: "", fileIcon: () => "", showCount: () => 0, turning: () => false, prepSwitches: () => "",
    idlePlaceholder: () => "Message the pool", railSoon: () => {}, renderCalls: () => {}, openMenu: (_, x) => menus.push(x), mi: (w, f) => [w, f], navigator: { userAgent: "Mac", maxTouchPoints: 0 }, takeFiles: (l) => { env.chat.files.push(...l); } };
  const code = [read("hydra.js"), line("const MODEL_PIC_EXT = "), line("const modelPictures = "), line("const textsGo = "), line("const textGoes = "), line("const filesNeed = "), line("const ATTACH_CHIPS = "), ...["attachFits", "attachHint", "picturesHint", "attachGroups", "renderAttachments", "syncAttachButton", "pickFiles"].map(fn),
    on('$("#btn-files").addEventListener("click"'), on('$("#prompt").addEventListener("paste"')].join("\n");
  const lib = new Function(...Object.keys(env), code + "\nreturn { setHydra, attachFits, attachHint, renderAttachments, syncAttachButton, HYDRA_FILE, HYDRA_FILE_MAX, HYDRA_FILE_IS, HYDRA_FILE_PICK };")(...Object.values(env));
  $("#chk-hydra").checked = hydra;
  const p = { ...lib, $, said, menus, env, with: (...fs) => { env.chat.files = fs; return lib.attachFits(); }, hint: (...fs) => { env.chat.files = fs; lib.renderAttachments(); return String($("#attachments").html).replace(/^.*(<p class="attach-hint)/s, "$1").replace(/<[^>]*>/g, "") + ($("#attachments").html.includes("attach-hint warn") ? " (warns)" : ""); } };
  return p;
}

// ---------- the same as in Go ----------
let p = page({ hydra: true });
same([kinds.filter((k) => !p.HYDRA_FILE.test("a" + k)), kinds.filter((k) => !p.HYDRA_FILE_PICK.split(",").includes(k)), p.HYDRA_FILE_PICK.split(",").filter((k) => k[0] === "." && !kinds.includes(k)), p.HYDRA_FILE_MAX, p.HYDRA_FILE_IS], [[], [], [], most, is], "the kinds, the size, and the words for both");

// ---------- what goes ----------
const cases = { "one": [file("notes.md")], "in capitals": [file("MAILS.CSV")], "two of them": [file("a.md"), file("b.md")], "a PDF": [file("a.pdf")], "a program": [file("a.py")], "out of a folder": [file("notes/a.md")], "as big as it may be": [file("a.txt", most)], "bigger": [file("a.txt", most + 1)],
  "a picture": [file("a.png")], "a picture and a text": [file("a.png"), file("a.md")] };
const go = (q) => Object.entries(cases).filter(([, fs]) => q.with(...fs)).map(([k]) => k);
same(go(p), ["one", "in capitals", "as big as it may be", "a picture"], "with Hydra on");
same([go(page()), go(page({ hydra: true, mode: "offline" }))], [["a picture"], ["a picture"]], "off, and while Offline: pictures, as ever");
same(go(page({ eng: { name: "Big One" } })).length, Object.keys(cases).length, "an engine takes all of it");

// ---------- what's said of it ----------
const others = "Other files go to a model on this computer that can read them, and there's none here yet. Any model takes pictures, up to 6.";
same(p.hint(file("notes.md")), "When you send, it's copied into this chat's folder, and its words go with your message. A list in it, like mails to answer, can go to all your computers.", "one that goes");
same(p.$("#prompt").placeholder, "Ask about this file, or say what to do with each thing in it…", "and what to write");
same(p.hint(file("a.pdf")), `With Hydra on, any model takes ${is}. ${others} (warns)`, "one that doesn't: what goes instead");
same(p.hint(file("mails.csv", 2 * most)), `mails.csv is too big for that at 600 KB: with Hydra on, any model takes ${is}. ${others} (warns)`, "one that's too big");
same(p.$("#prompt").placeholder, "Message the pool", "with no word on asking about it");
same(page({ hydra: true, tools: "Files and folders go to a model that can use this computer: switch on Let it use this computer." }).hint(file("a.pdf")), `With Hydra on, any model takes ${is}. Other files and folders go to a model that can use this computer: switch on Let it use this computer. (warns)`, "where a model could take it with its tools");
same([page().hint(file("notes.md")), page({ tools: "Files and folders go there." }).hint(file("notes.md"))], [`${others} (warns)`, "Files and folders go there. (warns)"], "without Hydra not a word of it");
same(/^When you send, it's copied into this chat's folder \(pages written here can show it\)/.test(p.hint(file("a.png"))), true, "a picture's own words stay");

// ---------- the paper clip ----------
const clip = (q) => { q.syncAttachButton(); q.$("#btn-files").on.click(); const i = q.$("#file-attach"); return [q.$("#btn-files").classes.has("dim"), q.$("#btn-files").title, i.clicks, i.multiple, i.accept, q.menus.length, q.said]; };
same(clip(p), [false, `Attach ${is}, or drop it here: its words go with your message`, 1, false, p.HYDRA_FILE_PICK, 0, []], "with Hydra on it opens the dialog for one text file");
const need = "Files and folders go to a model on this computer that can read them: pick one below. Pictures work with any model.";
same(clip(page()), [true, need, 0, undefined, undefined, 0, [need]], "without, it says where files go");
same(clip(page({ hydra: true, eng: { name: "Big One" } })).slice(0, 6), [false, "Attach files or a folder (or drop them here): they're copied into this chat's folder, and Big One is told what each one is", 0, undefined, undefined, 1], "an engine's is a menu, for files and folders");
p = page();
p.env.chat.files = [file("notes.md")];
p.syncAttachButton(); p.renderAttachments();
const before = [p.$("#btn-files").classes.has("dim"), /attach-hint warn/.test(p.$("#attachments").html)];
p.setHydra(true);
same([before, p.$("#btn-files").classes.has("dim"), /attach-hint warn/.test(p.$("#attachments").html)], [[true, true], false, false], "switched on with a file attached, the clip and the hint follow at once");

// ---------- pasted, and sent ----------
const paste = (q, ...names) => { q.$("#prompt").on.paste({ clipboardData: { files: names.map((n) => file(n).file), types: ["Files"], getData: () => "" }, preventDefault() {} }); return q.env.chat.files.map((x) => x.path); };
same([paste(page({ hydra: true }), "notes.md"), paste(page({ hydra: true }), "a.pdf"), paste(page(), "notes.md")], [["notes.md"], [], []], "a text file that's pasted");
(async () => {
  const tried = async (files, textGoes) => {
    let asked = 0;
    const names = { $: () => ({ value: "Do it" }), chat: { files, busy: null }, attachEngine: () => null, attachFits: () => true, textGoes: () => textGoes, needsModel: () => { asked++; return true; }, chatBody: () => { throw new Error("on"); } };
    try { await new Function(...Object.keys(names), fn("send") + "\nreturn send;")(...Object.values(names))(); } catch (e) { if (e.message !== "on") throw e; }
    return asked;
  };
  same([await tried([file("notes.md")], true), await tried([file("a.png")], false)], [1, 0], "it takes a model, where a picture may go to a Head");
  console.log(fails ? `${fails} of ${checks} failed` : `${checks} checks`);
  process.exit(fails ? 1 : 0);
})();
