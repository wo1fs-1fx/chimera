// Run by told_test.go with Node: the dialog that shows what a chat's model is told (toldHTML in web/app.js).
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const line = (start) => app.split("\n").find((l) => l.startsWith(start));
const at = app.indexOf("function toldHTML(t) {"), end = app.indexOf("\n}\n", at) + 3;
if (at < 0) throw new Error("app.js has moved: toldHTML isn't where this check looks");
const { toldHTML } = new Function([line("const esc = "), line("const plural = "), app.slice(at, end)].join("\n") + "\nreturn { toldHTML };")();
let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };

const h = toldHTML({ note: "You are <b>Qwen</b>.\n- one", lines: "[Chimera: you run on FX3 & more]", tools: [{ name: "read_file", what: "Read <a> file." }, { name: "look_at", what: "Look." }] });
check(h.includes("<pre>You are &lt;b&gt;Qwen&lt;/b&gt;.\n- one</pre>") && !h.includes("<b>Qwen"), "the note, as words");
check(h.includes("Along with your newest message") && h.includes("[Chimera: you run on FX3 &amp; more]"), "what went with the message");
check(h.includes("<summary>Its 2 tools</summary>") && h.includes("<dt>read_file</dt><dd>Read &lt;a&gt; file.</dd>"), "its tools");
check(h.includes("reads this before the chat") && !h.includes("Update this chat"), "a chat that's up to date");
const n = toldHTML({ note: "Hi.", lines: "x", fresh: true });
check(n.includes("A new chat with this model starts with this") && n.includes("Along with your first message") && !n.includes("tools</summary>"), "a new chat, with no tools");
check(toldHTML({ note: "Hi.", older: true }).includes("<b>Update this chat</b>"), "an older note");
const o = toldHTML({ note: "" });
check(o.includes("No note: this chat is from before Chimera had one.") && !o.includes("Along with"), "none");
console.log(`${checks - fails} of ${checks} checks passed`);
process.exit(fails ? 1 : 0);
