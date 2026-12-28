// Run by chatlist_test.go with Node. Which pages a reply wrote or changed with its tools
// (pagesWritten in web/app.js), and how each is offered under it (pagesHTML): shown
// straight away, or with a button where a later reply changed it again (markLaterPages).
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const escLine = app.split("\n").find((l) => l.startsWith("const esc = "));
const from = app.indexOf("// The pages an engine wrote or changed"), to = app.indexOf("// A page from the chat's folder:");
if (!escLine || from < 0 || to < from) throw new Error("app.js has moved: the page parts aren't where this check looks");
const held = fs.readFileSync(path.join(__dirname, "..", "web", "held.js"), "utf8"), waits = held.slice(held.indexOf("const WAITS"), held.indexOf("// Why a message's pages wait"));
const { pagesWritten, markLaterPages, pagesHTML, readsWeb, markHeldPages } = new Function(escLine + "\n" + waits + app.slice(from, to) + "\nreturn { pagesWritten, markLaterPages, pagesHTML, readsWeb, markHeldPages };")();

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
// One written past the chat's folder (tool set 13) isn't in it to be shown from.
same(pagesWritten(reply([call("write_file", { path: "~/Desktop/away.html" }, { file: "/Users/alex/Desktop/away.html" }), call("write_file", { path: "C:/Users/alex/away.html" }, { file: "C:\\Users\\alex\\away.html" }), call("write_file", { path: "/in.html" }, { file: "in.html" })])),
  [{ path: "in.html", wrote: true }], "only the pages in the chat's folder");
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

// What a long run made (long_run_made.go): its pages play under it once it's over, the first three by themselves. While it
// goes on, its page so far is there for a click.
const run = (state, pages) => ({ role: "assistant", pages, long_run: { state } }), offered = (m) => [...pagesHTML(m).matchAll(/data-preview="(\w+)" data-page-path="([^"]+)"/g)].map((x) => `${x[2]} ${x[1]}`);
same(pagesWritten(run("done", ["index.html", "Two.html"])).map((p) => p.path), ["index.html", "Two.html"], "a run's pages, by their own names");
same(offered(run("done", ["a.html", "b.html", "c.html", "d.html"])), ["a.html auto", "b.html auto", "c.html auto", "d.html manual"], "three play by themselves");
same([offered(run("working", ["a.html"])), /What it has so far, from this chat's folder/.test(pagesHTML(run("working", ["a.html"])))], [["a.html manual"], true], "one that isn't finished waits for a click");
check(pagesHTML(run("done", ["a.html"])).includes("What it made, from this chat's folder") && pagesHTML(run("done")) === "", "and it says whose it is");
const went = [run("done", ["a.html"]), { role: "user" }, reply([call("edit_file", { path: "a.html" }, { file: "a.html" })])];
markLaterPages(went);
same([offered(went[0]), offered(went[2])], [["a.html manual"], ["a.html auto"]], "a reply that goes on with it shows it from then on");

// A later reply changed fox.html again: the first reply offers it with a button, the
// later one shows it; a page only the first reply touched is still shown there.
const first = reply([call("write_file", { path: "fox.html" }, { file: "fox.html" }), call("write_file", { path: "about.html" }, { file: "about.html" })]);
const later = reply([call("edit_file", { path: "Fox.html" }, { file: "Fox.html" })]);
markLaterPages([{ role: "user" }, first, { role: "user" }, later, { role: "user" }]);
h = pagesHTML(first);
check(/data-preview="manual" data-page-path="fox.html"/.test(h) && h.includes("a later reply changed it again") && h.includes('data-code-act="preview">Show it'), "the earlier reply offers fox.html");
check(/data-preview="auto" data-page-path="about.html"/.test(h), "about.html is still shown in the earlier reply");
check(/data-preview="auto" data-page-path="Fox.html"/.test(pagesHTML(later)), "the later reply shows it");

// After the chat read the web, a page a reply writes waits for Show it (web_guard.go): from the
// message whose results came from the web, or the reply whose own web_search or read_url worked.
const hits = (coll) => ({ role: "user", content: "q", doc_hits: [{ collection: coll, n: 1 }] });
check(readsWeb(hits("web")), "a message sent with web results reads the web");
check(!readsWeb(hits("docs-1")), "one sent with the person's own docs doesn't");
check(readsWeb(reply([call("web_search", { query: "x" })])) && readsWeb(reply([call("read_url", { url: "https://a.example/" })])), "an engine's search or read does");
check(!readsWeb(reply([call("web_search", { query: "x" }, { error: true })])), "a search that didn't work doesn't");
check(readsWeb(reply([call("look_up", { names: ["x"] })])) && readsWeb(reply([call("find_pictures", { pictures: ["x"] })])), "what it looked up and the pictures it found do");
check(readsWeb(reply([call("job_results", {}, { web: true })])) && !readsWeb(reply([call("job_results", {})])), "a job's answer does when that job was on the web");
check(!readsWeb(reply([call("write_file", { path: "a.html" })])) && !readsWeb(null) && !readsWeb({ role: "user" }), "nor anything else");
const chat = [{ role: "user" }, reply([call("write_file", { path: "a.html" }, { file: "a.html" })]), hits("web"), reply([]), { role: "user" }, reply([call("write_file", { path: "b.html" }, { file: "b.html" })])];
markHeldPages(chat);
same(chat.map((x) => !!x._held), [false, false, true, true, true, true], "held from the message that read the web on");
const files = [{ role: "user" }, reply([call("read_file", { path: "~/x.txt" }, { past: true })]), { role: "user" }, reply([call("write_file", { path: "d.html" }, { file: "d.html" })]), hits("web")];
markHeldPages(files);
same(files.map((x) => x._held), ["", "files", "files", "files", "web"], "held after a file from outside the chat's folder, and why");
h = pagesHTML(files[3], files[3]._held);
check(h.includes("this chat has read files from outside its folder, so it's shown when you ask") && !h.includes("read the web"), "it says it was a file");
const engine = [{ role: "user" }, reply([call("web_search", { query: "x" }), call("write_file", { path: "c.html" }, { file: "c.html" })])];
markHeldPages(engine);
same(engine.map((x) => !!x._held), [false, true], "a reply that searched itself is held");
h = pagesHTML(chat[1], false);
check(/data-preview="auto" data-page-path="a.html"/.test(h) && !h.includes("read the web"), "a page from before the web is shown by itself");
h = pagesHTML(chat[5], true);
check(/data-preview="manual" data-page-path="b.html"/.test(h) && h.includes("this chat has read the web, so it's shown when you ask") && h.includes('data-code-act="preview" title='), "after it, Show it, with why");

console.log(`${checks - fails} of ${checks} checks passed`);
process.exit(fails ? 1 : 0);
