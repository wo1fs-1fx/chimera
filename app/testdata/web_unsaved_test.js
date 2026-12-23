// Run by web_unsaved_test.go with Node: what the page says you'd lose if its window went now (web/unsaved.js), which
// Chimera's own window puts after "You'd lose ".
"use strict";
const fs = require("fs"), path = require("path");
const read = (f) => fs.readFileSync(path.join(__dirname, "..", "web", f), "utf8");
const src = read("unsaved.js"), app = read("app.js");
const words = /\nfunction listWords\([\s\S]*?\n}\n/.exec(app)[0];
let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; if (got !== want) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };

const LONG = "The hero section needs a picture of the shop at dusk, with the sign lit, and under it the three opening times in a row, small and grey.";
const areas = [];
let typing = null;
const document = { activeElement: null, addEventListener: (t, f, capture) => { if (t === "input" && capture) typing = f; } };
// A text box: where it stands (`up`: selectors its parents answer to) and what it's in.
function box(id, { classes = "", up = {}, note = "" } = {}) {
  const ta = { id, tagName: "TEXTAREA", value: "", dataset: note ? { styleNote: note } : {}, matches: (s) => s.split(", ").some((c) => classes.split(" ").includes(c.slice(1))), closest: (s) => { for (const [k, v] of Object.entries(up)) if (s.includes(k)) return v; return null; } };
  areas.push(ta);
  return ta;
}
const type = (ta, text) => { ta.value = text; typing({ target: ta }); };
const part = (title, ...classes) => ({ title, classList: { contains: (c) => classes.includes(c) } });
const page = { edit3d: null, codeDrafts: new Map(), skillDlg: null, sent: [] };
const unsaved = new Function("document", "$$", "$", "page", "liveUnsaved", `${words}
${src.replace(/\bedit3d\b/g, "page.edit3d").replace(/\bcodeDrafts\b/g, "page.codeDrafts").replace(/\bskillDlg\b/g, "page.skillDlg")}
return chimeraUnsaved;`)(document, (q) => (q === "textarea" ? areas : page.sent), (sel, el) => (el.title ? { textContent: ` ${el.title} ` } : null), page, (el) => !el._m.at);

same(unsaved(), "", "nothing at all");
const prompt = box("prompt");
type(prompt, "hello there");
same(unsaved(), "", "a few words");
type(prompt, LONG);
same(unsaved(), "the message you're writing", "a long message");
prompt.value = "";
same(unsaved(), "", "once it's sent");
prompt.value = LONG + LONG;
same(unsaved(), "", "words Chimera put there (Ask it to fix that)");
type(prompt, LONG + LONG + " And make it blue.");
same(unsaved(), "the message you're writing", "till you go on with them");
type(prompt, "");
page.sent = [{ _m: { content: LONG, at: "2026-12-01T10:00:00Z" } }, { _m: { content: "hello there" } }];
same(unsaved(), "", "what's in the chat, and a few words that never got there");
page.sent.push({ _m: { content: LONG } });
same(unsaved(), "a message that wasn't sent", "a long message that couldn't be sent: only this page has it");
page.sent = [];

page.codeDrafts.set("chat:1:0", {});
same(unsaved(), "code you changed by hand", "an open code edit");
type(box("", { classes: "ce-input" }), LONG);
same(unsaved(), "code you changed by hand", "said once");
page.edit3d = { name: "crate", dirty: false };
same(unsaved(), "code you changed by hand", "a 3D model that's as it was saved");
page.edit3d.dirty = true;
page.skillDlg = { name: "platformer", edits: {} };
type(prompt, LONG);
same(unsaved(), "your changes to the 3D model crate, code you changed by hand and the message you're writing", "several, as one sentence goes on");
page.skillDlg.edits["SKILL.md"] = "x";
page.edit3d = null; page.codeDrafts.clear(); type(prompt, "");
same(unsaved(), "your changes to the skill platformer", "a skill's file");
page.skillDlg = null;

const notes = box("", { up: { dialog: part("Notes for Acme Rentals") } });
type(notes, LONG);
same(unsaved(), "what you wrote in “Notes for Acme Rentals”", "an open dialog, by its title");
notes.closest = (s) => (s === "[hidden]" ? part("", "overlay") : part("Notes for Acme Rentals"));
same(unsaved(), "", "one that's closed");
notes.closest = (s) => (s === "[hidden]" ? part("", "view") : null);
same(unsaved(), "what you're writing in the chat", "a message being changed, while you look at another section");
type(notes, "");
const note = box("", { note: "round-3/lens" });
type(note, LONG);
same(unsaved(), "", "a style's note, saved as you left it");
document.activeElement = note;
same(unsaved(), "your note on a style", "but not while you're in it");

// Chimera's window goes by this name, and the page has it.
const swift = fs.readFileSync(path.join(__dirname, "..", "window", "mac", "Sources", "MainWindow.swift"), "utf8"), html = read("index.html");
same(/typeof chimeraUnsaved === "function"\) return chimeraUnsaved\(\)/.test(swift), true, "the window asks for it");
same(html.indexOf('<script src="unsaved.js">') > html.indexOf('<script src="app.js">'), true, "loaded after app.js");
for (const n of ["let edit3d =", "const codeDrafts =", "let skillDlg ="]) same(app.includes(`\n${n}`), true, `app.js has ${n}`);

console.log(`${checks - fails} of ${checks} checks passed`);
if (fails) process.exit(1);
