// Run by chatlist_test.go with Node. Which pages a reply wrote or changed with its tools
// (pagesWritten in web/app.js), and how each is offered under it (pagesHTML): shown
// straight away, or with a button where a later reply changed it again (markLaterPages).
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const escLine = app.split("\n").find((l) => l.startsWith("const esc = "));
const from = app.indexOf("// The pages an engine wrote or changed"), to = app.indexOf("// A page from the chat's folder:");
if (!escLine || from < 0 || to < from) throw new Error("app.js has moved: the page parts aren't where this check looks");
const { pagesWritten, markLaterPages, pagesHTML } = new Function(escLine + "\n" + app.slice(from, to) + "\nreturn { pagesWritten, markLaterPages, pagesHTML };")();

let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };
const same = (a, b, what) => check(JSON.stringify(a) === JSON.stringify(b), `${what}: ${JSON.stringify(a)}, want ${JSON.stringify(b)}`);
const call = (name, args, more = {}) => ({ name, args, result: "ok", ...more });
const reply = (calls, more = {}) => ({ role: "assistant", status: "done", rounds: calls.map((c) => ({ calls: [c] })), ...more });

// What counts: pages written or changed without an error, by the path the tool recorded,
// else the one it was asked for (chats from before tool calls kept it), each once.
const m = reply([
  call("read_skill", { name: "platformer" }),
  call("write_file", { path: "./fox.html", content: "<!doctype html>" }, { file: "fox.html" }),
  call("edit_file", { path: "fox.html", old_string: "a", new_string: "b" }, { file: "fox.html" }),
  call("write_file", { path: "check_levels.py", content: "print(1)" }, { file: "check_levels.py" }),
  call("write_file", { path: "broken.html", content: "x" }, { error: true }),
  call("write_file", JSON.stringify({ path: "old\\Page.HTM", content: "x" })), // an older chat: arguments as a string, no file
  call("edit_file", { path: "only-changed.html", old_string: "a", new_string: "b" }),
  call("run_script", { path: "make_shot.py" }),
  call("check_page", { path: "fox.html" }),
  call("write_file", { path: "FOX.html", content: "again" }, { file: "FOX.html" }),
]);
same(pagesWritten(m), [{ path: "fox.html", wrote: true }, { path: "old/Page.HTM", wrote: true }, { path: "only-changed.html", wrote: false }], "the pages");
same(pagesWritten({ role: "assistant" }), [], "a reply with no rounds");
same(pagesWritten(reply([{ name: "write_file", args: "{not json" }])), [], "arguments that don't read");

// Shown under the reply, once it's done; the path escaped.
let h = pagesHTML(m);
check((h.match(/class="pagefile"/g) || []).length === 3, "three pages offered");
check(h.includes('data-page-path="fox.html"') && h.includes("The page it wrote, from this chat's folder"), "a page it wrote");
check(h.includes('data-page-path="only-changed.html"') && h.includes("The page it changed"), "a page it only changed");
check(!h.includes('data-preview="manual"') && !h.includes("Show it"), "all shown straight away");
check(pagesHTML({ ...m, status: "pending" }) === "", "nothing while it's still being written");
check(!pagesHTML(reply([call("write_file", { path: 'a"><img src=x onerror=alert(1)>.html' })])).includes("<img"), "a path can't make a tag");
check(pagesHTML(reply([call("write_file", { path: "notes.md" })])) === "", "not a page: nothing");

// A later reply changed fox.html again: the first reply offers it with a button, the
// later one shows it; a page only the first reply touched is still shown there.
const first = reply([call("write_file", { path: "fox.html" }, { file: "fox.html" }), call("write_file", { path: "about.html" }, { file: "about.html" })]);
const later = reply([call("edit_file", { path: "Fox.html" }, { file: "Fox.html" })]);
markLaterPages([{ role: "user" }, first, { role: "user" }, later, { role: "user" }]);
h = pagesHTML(first);
check(/data-preview="manual" data-page-path="fox.html"/.test(h) && h.includes("a later reply changed it again") && h.includes('data-code-act="preview">Show it'), "the earlier reply offers fox.html");
check(/data-preview="auto" data-page-path="about.html"/.test(h), "about.html is still shown in the earlier reply");
check(/data-preview="auto" data-page-path="Fox.html"/.test(pagesHTML(later)), "the later reply shows it");

console.log(`${checks - fails} of ${checks} checks passed`);
process.exit(fails ? 1 : 0);
