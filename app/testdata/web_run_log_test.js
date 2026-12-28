// Run by long_run_test.go with Node. The log of a prompt in a long run (web/run-log.js): what it was asked, thought and
// wrote, what it was sent back for, and of what was written again only the lines that changed.
"use strict";
const fs = require("fs"), path = require("path"), web = path.join(__dirname, "..", "web"), read = (f) => fs.readFileSync(path.join(web, f), "utf8").replace(/^"use strict";/, "");
let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };
const env = {
  esc: (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c])), fmtNum: (n) => Number(n).toLocaleString("en-US"), plural: (n, w) => `${Number(n).toLocaleString("en-US")} ${w}${n === 1 ? "" : "s"}`,
  fmtDur: (s) => `${Math.round(s)} s`, md: (s) => `<p>${s.replace(/</g, "&lt;")}</p>`, attachedHTML: (m) => (m.attached ? "<i>its picture</i>" : ""), filesHTML: (m) => (m.files ? "<i>its files</i>" : ""), roundHTML: (r) => `<i>${r.calls[0].name}</i>`,
  highlightCode: require(path.join(web, "highlight.js")).highlightCode, window: {}, document: {}, performance: { now: () => 0 },
};
const { rlCode, rlDiff, rlEntries, rlHTML } = new Function(...Object.keys(env), `${read("marks-frames.js")}\n${read("marks.js")}\n${read("run-log.js")}\nreturn { rlCode, rlDiff, rlEntries, rlHTML };`)(...Object.values(env));
const words = (h) => h.replace(/<[^>]*>/g, " ").replace(/&#39;/g, "'").replace(/&quot;/g, '"').replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&amp;/g, "&").replace(/[ \t]+/g, " ").trim();
const code = (n, x = "") => Array.from({ length: n }, (_, i) => `  add(box(${i}));`).join("\n") + x, fence = (t, l = "js") => "```" + l + "\n" + t + "\n```";

// ---------- what's a program ----------
same(rlCode(fence(code(9))), { lang: "js", text: code(9) }, "a reply that's a program");
same(rlCode("Here it is.\n\n" + fence(code(30)) + "\n\nThat's all.").text === code(30), true, "with a word before and after");
same([rlCode("A long talk about it. ".repeat(40) + fence(code(5))), rlCode(fence('{\n"a": 1,\n"b": 2,\n"c": 3\n}', "json")), rlCode(fence("one\ntwo")), rlCode("no fence at all")], [null, null, null, null], "words with a little code in them, an answer in JSON, two lines, and none");
same(rlCode("```js\n" + code(12)).text === code(12), true, "one that's still being written");

// ---------- what changed ----------
const a = "one\ntwo\nthree\nfour\nfive", b = "one\ntwo and a half\nthree\nfour\nfour and a half\nfive";
same(rlDiff(a, b), { lines: ["-two", "+two and a half", "+four and a half"], changed: 2, of: 6 }, "the lines that changed, old before new");
same(rlDiff(a, "one\nthree\nfour\nfive"), { lines: ["-two"], changed: 1, of: 4 }, "one that went");
same(rlDiff(code(2500, "\nx"), code(2500, "\ny")).lines, ["-x", "+y"], "a long one with one line changed is told quickly");
same(rlDiff(Array.from({ length: 2300 }, (_, i) => "a" + i).join("\n"), Array.from({ length: 2300 }, (_, i) => "b" + i).join("\n")), null, "two long ones with nothing in common aren't told apart line by line");

// ---------- one after the other ----------
const fault = "- 1 thing has no place.\nMend that.", sess = { messages: [{ role: "user", content: "Build the boat.", attached: 1 }, { role: "assistant", thinking: "From the left.", think_s: 41, content: fence(code(30)) }, { role: "user", content: fault },
  { role: "assistant", content: fence(code(30).replace("box(4)", "box(40)")) }, { role: "user", content: fault }, { role: "assistant", content: fence(code(30).replace("box(4)", "box(40)")) }, { role: "user", content: "Say what it is." },
  { role: "assistant", rounds: [{ calls: [{ name: "look_at" }] }], content: "A boat, 30 planks.", files: 1 }, { role: "user", content: "Again." }, { role: "assistant", status: "error", error: "FX2 isn't lending right now." }, { role: "user", content: "Again!" }, { role: "assistant", status: "cancelled" }] };
const es = rlEntries(sess, "modeling");
same(es.map((e) => e.kind + (e.known ? "!" : "")), ["asked", "thought", "wrote", "back", "again", "back!", "same", "back", "used", "said", "made", "back", "bad", "back", "off"], "everything that happened, in its order; the same fault once more is known");
same([es[4].lines, es[4].changed, es[4].of], [["-  add(box(4));", "+  add(box(40));"], 1, 30], "written again: what changed");
const html = (e, whole = false, who = "") => rlHTML(e, "c1:0", "#e2b062", whole, who), line = (e, whole, who) => words(html(e, whole, who)).replace(/\s+/g, " ");
same(line(es[0]), "Asked 15 letters Build the boat. its picture", "asked, with what came with it");
same(line(es[1]), "Thought 41 s, about 4 tokens From the left.", "thought");
same([/^Wrote 30 lines More/.test(line(es[2])), html(es[2], true).replace(/<[^>]*>/g, "").match(/add\(/g).length, /<button/.test(html(es[2], true))], [true, 30, false], "a program: its first lines, and all of them on More, which is gone then");
same(words(html(es[2])).split("\n").filter((l) => /add/.test(l)).length, 12, "twelve lines at first");
same(line(es[4]), "Wrote it again 1 of 30 lines changed - add(box(4)); + add(box(40));", "only what changed");
same([line(es[5]), line(es[6])], ["Sent back for the same again", "Wrote the same again"], "the same fault and the same answer are a line each");
same([line(es[8]), line(es[9]), line(es[10]), line(es[12]), line(es[14])], ["Used its tools look_at", "Answered A boat, 30 planks.", "Made its files", "Failed FX2 isn't lending right now.", "Called off Somebody else was quicker, or it was stopped."], "tools, an answer, files, and how it can end");
same([es[0], es[1], es[2], es[3], es[8], es[10], es[12], es[14]].map((e) => html(e).match(/data-icon="(\w+)" data-hue="([^"]+)"/).slice(1).join()), ["asked,#e2b062", "thinking,#e2b062", "writing,#e2b062", "back,#e2b062", "trying,#e2b062", "modeling,#e2b062", "failed,#dc7462", "rest,#e2b062"], "each with its icon in its computer's colour");
same(line(es[9], false, "<b>Attic</b>"), "Attic A boat, 30 planks.", "where several answered, whose it is");
same(/<script|<img/.test(html({ kind: "asked", text: "<img src=x onerror=alert(1)>" }) + html({ kind: "again", lines: ["+<script>x</script>"], changed: 1, of: 1 }) + html({ kind: "wrote", text: "<script>\nx\n</script>\ny", lang: "html" })), false, "what a model or a script wrote stays words");
const long = html({ kind: "asked", text: "word ".repeat(100) });
same([/class="cut"/.test(long), /More/.test(long), /class="cut"/.test(html({ kind: "asked", text: "word ".repeat(100) }, true))], [true, true, false], "a long request is cut to a few lines until More");

// ---------- while it's being written ----------
const at = (m) => rlEntries({ messages: [{ role: "user", content: "Go." }, { role: "assistant", status: "pending", ...m }] }).slice(1);
same(at({}).map((e) => [e.kind, e.wait]), [["said", true]], "nothing yet: it's reading");
same([line(at({})[0]), at({ thinking: "Hm" }).map((e) => [e.kind, e.live])], ["Answered Reading what it was asked…", [["thought", true]]], "then it thinks");
const busy = at({ thinking: "Hm", content: "```js\n" + code(40) })[1];
same([busy.kind, busy.live, /caret/.test(html(busy)), /box\(39\)/.test(html(busy).replace(/<[^>]*>/g, "")), /More/.test(html(busy))], ["wrote", true, true, true, false], "and the newest lines of its program show as they come");
const talk = html(at({ thinking: "x".repeat(3000) + "END" })[0]);
same([talk.includes("END"), talk.length < 1600], [true, true], "of long thinking the end shows while it goes on");

console.log(`${checks - fails} of ${checks} checks passed`);
process.exit(fails ? 1 : 0);
