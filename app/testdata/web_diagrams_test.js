// A diagram in a reply (web/diagrams.js) as the chat's page makes its block: node testdata/web_diagrams_test.js
"use strict";
const fs = require("fs"), path = require("path");
const web = path.join(__dirname, "..", "web"), app = fs.readFileSync(path.join(web, "app.js"), "utf8");
const { highlightCode } = require(path.join(web, "highlight.js"));
let ran = 0, failed = 0;
const check = (ok, what) => { ran++; if (!ok) { failed++; console.log("FAIL:", what); } };

// ---------- the block ----------
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const blocks = app.slice(app.indexOf("// ---------- code blocks ----------"), app.indexOf("function codeText(block)"));
const { codeBlock } = new Function("highlightCode", "esc", "plural", "fmtNum", "PEOPLE_ICON", "heldTip", blocks + "\nreturn { codeBlock };")(
  highlightCode, esc, (n, one) => `${n} ${n === 1 ? one : one + "s"}`, String, "", () => "held");
const d2 = 'sun: "The sun"\nsun -> panels: "light" # and heat', shown = (h) => /data-preview="(\w+)"/.exec(h)?.[1];
check(shown(codeBlock(d2, "d2", 0, true, {})) === "auto", "it's drawn by itself");
check(shown(codeBlock(d2, "d2", 0, true, { held: true })) === "auto" && !codeBlock(d2, "d2", 0, true, { held: true }).includes("code-held"), "after the chat read the web too: a picture runs nothing");
check(shown(codeBlock(d2, "d2", -1, true, { among: true })) === "auto", "and among a list's words");
check(!shown(codeBlock(d2, "d2", 0, true, { live: true })) && !shown(codeBlock(d2, "d2", 0, false, {})), "not while it's being written, nor when it was cut off");
check(!shown(codeBlock(d2, "", 0, true, {})) && !shown(codeBlock(d2, "yaml", 0, true, {})), "nor in a block of something else");
const h = codeBlock(d2, "d2", 0, true, { edit: true });
check(/data-code-act="code">Text</.test(h) && /data-code-act="preview">Diagram</.test(h) && />diagram</.test(h) && /data-code-act="edit"/.test(h), "its text, its drawing and Edit are a click away");

// ---------- its text in colours ----------
const un = (s) => s.replace(/<[^>]*>/g, "").replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&#39;/g, "'").replace(/&amp;/g, "&");
for (const s of [d2, "# how\ndirection: right\na: 'One' { shape: circle; style.fill: red } # said\na.b <-> c -- d: goes #1 & \"comes\n\n#last", "a: \"never closed\nb -->c;|md x|", ""]) {
  check(un(highlightCode(s, "d2", false)) === s, "every letter kept: " + s.slice(0, 30));
}
const c = highlightCode(d2, "d2", false);
check(c.includes('tk-str">&quot;The sun&quot;') && c.includes('tk-op">-&gt;') && c.includes('tk-com"># and heat'), "words, arrows and what's only said");
check(highlightCode("a: Issue #12 is open", "d2", false).includes("#12 is open") === true && !/tk-com">#fff/.test(highlightCode("a.style.fill:#fff", "d2", false)), "a number sign that begins no word is none");

console.log(`${ran - failed} of ${ran} checks passed`);
process.exit(failed ? 1 : 0);
