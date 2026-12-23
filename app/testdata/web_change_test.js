// Run by page_edit_test.go with Node, on the replies and chats it writes to the file named first.
// Prints, as JSON, what app.js's own code makes of them: whether holdsPage reads a page in each
// reply, and under which reply of each chat syncChange shows Change it, with the tools shown there.
// The test holds these against pageInReply and newestPage: Change it is to sit under the reply
// whose page a change goes into, or under none; and Ask it to fix that is to ask for edits under
// that reply only, and a Change it box typed under a reply (typed) stays, hidden while a reply is
// on its way (busy). And how many edits fillEdits says each of the edits given was, and what the
// context panel counts as sent of each message given, to a chat model and to an engine.
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const writes = fs.readFileSync(path.join(__dirname, "..", "web", "awake.js"), "utf8").match(/^function set(?:Text|Prop|Attr)\(.*$/gm).join("\n");
const cases = JSON.parse(fs.readFileSync(process.argv[2], "utf8"));

// A declaration in app.js, whole: from its first line to the first end that compiles.
function take(name) {
  const m = new RegExp(`^(?:function ${name}\\(|const ${name} = )`, "m").exec(app);
  if (!m) throw new Error(`app.js has no ${name}`);
  const end = m[0].startsWith("function") ? "}" : ";";
  for (let at = app.indexOf(end, m.index); at >= 0; at = app.indexOf(end, at + 1)) {
    try { new vm.Script(app.slice(m.index, at + 1)); return app.slice(m.index, at + 1); } catch { /* not its end yet */ }
  }
  throw new Error(`app.js's ${name} has no end`);
}
const from = app.indexOf("// Edits to the page (page_edit.go)."), to = app.indexOf("// What a message's line on the page asked for");
if (from < 0 || to < from) throw new Error("app.js has moved: Change it's code isn't where this check looks");

// The chat as messageEl and renderMessages draw it, as far as Change it looks: each reply with its
// tools (a long task's hidden), dimmed where a compaction sums it up.
let box = null;
const chat = { busy: null, current: "s1" };
const $ = (sel, root) => (root ? root.q(sel) : sel === "#messages" ? box : null);
const $$ = (sel, root) => (root || box).all(sel);
const { holdsPage, syncChange, fixAsk } = new Function("$", "$$", "chat", "pickedModel", "engineFor",
  [writes, take("isCodePart"), take("messageParts"), take("pagesWritten"), app.slice(from, to)].join("\n") + "\nreturn { holdsPage, syncChange, fixAsk };")(
  $, $$, chat, () => ({ model: "qwen3:14b", here: true }), () => undefined);

function reply(m, i, compacted, typed) {
  const tool = (act, hidden) => ({ dataset: { msgAct: act }, hidden });
  const change = tool("change", true);
  const tools = { hidden: !!m.task, children: [tool("copy", false), tool("regen", true), change, tool("save-files", true)] };
  tools.q = (sel) => (sel === '[data-msg-act="change"]' ? change : null);
  const parts = { '[data-msg-act="change"]': change, ".msg-tools": tools, ".change-form": null };
  if (typed) parts[".change-form"] = { hidden: false, removed: false, remove() { this.removed = true; parts[".change-form"] = null; } };
  return { _m: m, index: i, dataset: { index: String(i) }, classList: { contains: (c) => c === "compacted" && compacted }, tools, change, form: parts[".change-form"],
    q: (sel) => { if (!(sel in parts)) throw new Error(`syncChange looks for ${sel}: add it here`); return parts[sel]; } };
}

const out = { holds: [], under: [], tools: [], fix: [], boxes: [], counts: [], sent: [] };
for (const content of cases.replies || []) out.holds.push(!!holdsPage({ role: "assistant", content }));
// A model's reply can hold a long run of spaces: reading it takes milliseconds, not seconds.
const t0 = Date.now();
holdsPage({ role: "assistant", content: "Here it is.\n\n```html\n<!doctype html>\n<html><body>" + " ".repeat(2e5) + "x</body></html>\n```" });
out.ms = Date.now() - t0;
for (const c of cases.chats || []) {
  const k = c.compact, dim = (i) => !!k && k.upto >= 2 && k.upto <= c.messages.length && i >= 1 && i < k.upto;
  const els = c.messages.map((m, i) => (m.role === "assistant" ? reply(m, i, dim(i), i === c.typed) : null)).filter(Boolean);
  chat.busy = c.busy ? { kind: "gen", id: "g1" } : null; // a reply on its way
  box = { all: (sel) => { if (sel !== ".msg.assistant") throw new Error(`syncChange looks for ${sel}: add it here`); return els; } };
  syncChange();
  const shown = els.filter((e) => !e.change.hidden && !e.tools.hidden);
  out.under.push(shown.map((e) => e.index));
  out.tools.push(shown.length ? shown[0].tools.children.filter((x) => !x.hidden).map((x) => x.dataset.msgAct) : []);
  out.fix.push(els.filter((e) => fixAsk(e) === "Fix that.").map((e) => e.index)); // where Ask it to fix that asks for edits
  const typed = els.find((e) => e.form); // a Change it box with words typed in it: still there, and shown
  out.boxes.push(typed ? { kept: !typed.form.removed, shown: !typed.form.removed && !typed.form.hidden } : null);
  chat.busy = null;
}
// What it wrote, under a reply: the edits as fillEdits counts them.
const fillEdits = new Function("$", "plural", take("fillEdits") + "\nreturn fillEdits;")((sel, root) => root.q(sel), new Function(take("plural") + "\nreturn plural;")());
for (const raw of cases.edits || []) {
  const summary = {}, det = { q: (sel) => (sel === "summary" ? summary : {}) };
  fillEdits({ q: () => det }, { edits_failed: raw });
  out.counts.push(+/\d+/.exec(summary.textContent)[0]);
}
// What's counted as sent of a message (its line on the page) or a reply (asked: its message's line).
const { replySent, editLineSent } = new Function(take("replySent") + "\n" + take("editLineSent") + "\nreturn { replySent, editLineSent };")();
for (const c of cases.sent || []) out.sent.push(c.m.role === "user" ? editLineSent(c.m, c.engine) : replySent(c.m, c.asked, c.engine));
console.log(JSON.stringify(out));
