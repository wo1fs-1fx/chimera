// Run by web_twins_test.go with Node. The Romulus & Remus panel (twinsHTML in web/twins.js): whose turn it is while
// they're at it, what was found and what became of it, in every way it can end; and that nothing a model or a page
// says can bring a tag into it.
"use strict";
const fs = require("fs"), path = require("path");
const read = (f) => fs.readFileSync(path.join(__dirname, "..", "web", f), "utf8");
const app = read("app.js"), icons = ["icons.js", "marks-frames.js", "marks.js"].map(read).join("\n"), twins = read("twins.js");
const line = (start) => app.split("\n").find((l) => l.startsWith(start));
const cut = (start) => { const i = app.indexOf(start), j = app.indexOf("\n}\n", i) + 3; if (i < 0) throw new Error(`app.js has moved: ${start}`); return app.slice(i, j); };
const from = app.indexOf("// The Helpers panel (Dec 21 2026"), to = app.indexOf("// End of the Helpers panel.");
const till = twins.indexOf("// fillTwins draws the panel");
if (from < 0 || to < from || till < 0) throw new Error("app.js or twins.js has moved: this check doesn't find its parts");
const pc = (name, laptop) => ({ id: name, name, info: { laptop } });
const S = { device: { id: "FX3" }, network: { devices: [pc("FX4"), pc("FX3"), pc("FX2", true)] } }, chat = { current: "c1" };
const $ = () => ({ checked: false, hidden: false });
const pre = [cut("function listWords(items) {"), line("const esc = "), line("const plural = "), line("const fmtNum = "), line("const normModel = "), line("const shortModel = ")];
const { twinsHTML, chi } = new Function("S", "chat", "$", icons + pre.join("\n") + "\n" + app.slice(from, to) + cut("function toolLineHTML(s) {") + cut("function fmtDur(s) {") + cut("function deviceIcon(d) {")
  + twins.slice(0, till) + "\nreturn { twinsHTML, chi };")(S, chat, $);

let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };
const words = (h) => h.replace(/<[^>]+>/g, " ").replace(/&amp;/g, "&").replace(/&#39;|&#x27;/g, "'").replace(/&quot;/g, '"').replace(/\s+/g, " ").trim();
const has = (h, ...ws) => { const w = words(h); for (const x of ws) check(w.includes(x), `"${x}" isn't in: ${w}`); };
const hasnt = (h, ...ws) => { const w = words(h); for (const x of ws) check(!w.includes(x), `"${x}" is in: ${w}`); };

const here = { model: "qwen3.8:27b" }, there = { model: "good:14b", device: "FX2" };
const find = { quote: "return sum / list.length;", where: "line 7", wrong: "An empty list gives NaN.", fix: "give 0" };
const base = { romulus: here, remus: here, secs: 3 }, fixedNow = { by: "remus", finds: [find], secs: 12 };

// While they're at it: whose turn it is, in the marks.
const marks = (h) => [...h.matchAll(/<canvas class="mk" data-(?:mk="[^"]*" data-doing|icon)="([a-z]*)"/g)].map((m) => m[1] || "at rest").join();
let h = twinsHTML({ ...base, doing: "reads" }, true);
has(h, "Romulus & Remus", "qwen3.8:27b", "reading it", "Goes over it with fresh eyes", "Wrote it");
hasnt(h, "What they found", "first version");
check(marks(h) === "at rest,reading" && /st-running" data-helper="twin:Remus"/.test(h), "two rows, each with its mark: " + marks(h));
h = twinsHTML({ ...base, doing: "fixes", turns: [{ by: "remus", finds: [find], out: 1, secs: 12 }] }, true);
has(h, "1 thing found", "putting it right", "Remus read it through (12 s) and found 1 thing (1 more left out: it quotes what isn't there):", "Goes through what was found", "Line 7", "return sum / list.length;", "An empty list gives NaN.", "He'd change: give 0");
hasnt(h, "first version");
h = twinsHTML({ ...base, doing: "runs", turns: [] }, true);
has(h, "Chimera is running it");
check(marks(twinsHTML({ ...base, doing: "fixes", turns: [fixedNow] }, true)) === "fixing,at rest" && marks(twinsHTML({ ...base, doing: "tries", turns: [{ by: "run" }] }, true)) === "at rest,trying" && marks(twinsHTML({ ...base, doing: "writes", turns: [{ by: "run" }] }, true)) === "at rest,writing", "what each of them does");
has(twinsHTML({ ...base, doing: "writes", turns: [{ by: "run" }] }, true), "writing checks");
const miss = { wrong: "a caught crate lands on the forks: the forks hold 0" }, tried = { by: "tries", right: ["P stops it", "a missed one costs a <b>life</b>"], finds: [miss], out: 1, secs: 16 };
h = twinsHTML({ ...base, doing: "tries", turns: [{ by: "run" }, tried] }, true);
has(h, "trying it out", "1 thing found", "Remus tried it out (16 s): 2 of 3 checks came out right, one didn't (1 more couldn't be made):", "the forks hold 0", "Came out right: P stops it · a missed one costs a");
check(!h.includes("<b>life"), "nor do the checks' names");
// He looks again at what came out wrong, puts his own mistakes right, and takes back what was wrong itself.
has(twinsHTML({ ...base, doing: "doubts", turns: [{ by: "run" }] }, true), "looking again");
h = twinsHTML({ ...base, doing: "fixes", turns: [{ by: "run" }, { ...tried, own: 1, out: 0, took: ["five <b>lives</b> to begin with"] }] }, true);
has(h, "Remus tried it out (16 s): 2 of 3 checks came out right, one of them once he had put right a mistake of his own, and one didn't:", "He took one back, wrong itself: five &lt;b&gt;lives");
has(twinsHTML({ ...base, over: "clean", turns: [{ by: "tries", right: ["a", "b", "c"], own: 2, took: ["d", "e"] }] }, false), "all 3 checks came out right, 2 of them once he had put right mistakes of his own.", "He took 2 back, wrong themselves: d · e");
has(twinsHTML({ ...base, over: "clean", turns: [{ by: "tries", right: ["a"], own: 1 }] }, false), "his check came out right once he had put right a mistake of his own.");

// Once it's done, in each way it ends.
const fixed = { by: "remus", finds: [find, { wrong: "It says <b>nothing</b>" }], fixed: "An empty list gives 0 now.", secs: 40 };
h = twinsHTML({ ...base, over: "clean", secs: 95, tokens: 12400, first: "was", turns: [{ by: "run" }, fixed, { by: "remus", secs: 20 }] }, false);
has(h, "2 things found · 1 change · 1 min 35 s · 12,400 tokens", "Nothing more to find", "Chimera ran it: no errors.", "Romulus: An empty list gives 0 now.", "found nothing wrong", "Go back to the first version", "read it twice", "1 change", "2 found");
check(marks(h) === "done,done" && !h.includes("data-mk=") && !h.includes("<b>nothing"), "still ones once it's done, and no tags of theirs: " + marks(h));
has(twinsHTML({ ...base, over: "clean", first: "was", old: true, turns: [fixed] }, false), "You went back to the first version.", "Take the changed version again");
h = twinsHTML({ ...base, over: "clean", turns: [{ by: "remus", secs: 8 }] }, false);
has(h, "nothing wrong", "Nothing wrong with it", "read it");
hasnt(h, "change", "first version", "0 found", "What they found");
h = twinsHTML({ ...base, over: "broken", back: true, turns: [{ by: "run", finds: [{ wrong: "train is not defined" }], not: "Romulus's changes didn't fit the work, so it stays as it was." }] }, false);
has(h, "The last change made it no better, so it was taken back.", "Chimera ran it, and it broke", "train is not defined", "didn't fit the work", "not needed");
has(twinsHTML({ ...base, over: "broken", turns: [{ by: "run", finds: [{ wrong: "x" }] }] }, false), "It still breaks.");
// With checks: what they said, once each however often it came out wrong, and what's still wrong at the end.
h = twinsHTML({ ...base, over: "turns", wrong: 1, turns: [{ by: "run" }, { ...tried, fixed: "It lands now.", undone: true }, { ...tried, secs: 0 }] }, false);
has(h, "Romulus: It lands now. That made no difference, so it was taken out again.", "1 thing found", "1 check of Remus's still comes out wrong");
hasnt(h, "1 change"); // what was taken out isn't counted
h = twinsHTML({ ...base, over: "clean", first: "was", turns: [{ by: "run" }, { ...tried, fixed: "They land there now." }, { ...tried, finds: [{ wrong: "a caught crate lands on the forks: the forks hold 2" }], fixed: "Once each." }, { by: "tries", right: ["a", "b", "c"] }] }, false);
has(h, "1 thing found · 2 changes", "tried it out", "All 3 checks came out right.", "Remus tried it out: all 3 checks came out right.", "Romulus: They land there now.", "What they found and changed", "Go back to the first version");
hasnt(h, "read it", "still come");
h = twinsHTML({ ...base, over: "clean", turns: [{ by: "run" }, { by: "tries", right: ["a", "b", "c"], secs: 9 }] }, false);
has(h, "nothing wrong", "What was tried", "Came out right: a · b · c");
hasnt(h, "found and changed", "first version");
has(twinsHTML({ ...base, over: "turns", back: true, wrong: 1, turns: [tried] }, false), "The last change made it no better, so it was taken back. 1 check of Remus's still comes out wrong, which can be its own fault.");
has(twinsHTML({ ...base, over: "stopped", wrong: 2, turns: [tried] }, false), "It was stopped before they were done. 2 checks of Remus's still come out wrong, which can be their own fault.");
h = twinsHTML({ ...base, over: "clean", turns: [{ by: "run" }, { by: "tries", right: ["a"] }, { by: "remus" }] }, false);
has(h, "tried and read it", "his check came out right", "Remus read it through and found nothing wrong.");
has(twinsHTML({ ...base, over: "unread", why: "it stopped", turns: [{ by: "tries", right: ["a"] }] }, false), "tried it out", "Remus couldn't read it: it stopped.");
has(twinsHTML({ ...base, over: "stopped" }, false), "It was stopped before they were done.");
has(twinsHTML({ ...base, over: "unread", why: "model runner has unexpectedly stopped" }, false), "Remus couldn't read it: model runner has unexpectedly stopped.", "not read");
h = twinsHTML({ ...base, over: "kept", turns: [{ by: "remus", finds: [find], not: "Romulus looked at it and left it as it is." }] }, false);
has(h, "1 thing found", "left it as it is");
hasnt(h, "1 change");

// Each has a color of its own: Remus lime while he's here, the computer's own when he's on another; its laptop too.
h = twinsHTML({ ...base, over: "clean" }, false);
const colors = [...h.matchAll(/data-helper="twin:(\w+)" style="([^"]+)"/g)].map((x) => x[2]);
check(colors.length === 2 && colors[0] !== colors[1], `two colors: ${colors}`);
h = twinsHTML({ romulus: here, remus: there, over: "clean" }, false);
has(h, "good:14b on FX2");
check(h.includes(chi("laptop", "hl-dev")) && h.includes(chi("computer", "hl-dev")), "the laptop's icon, and this computer's");
h = twinsHTML({ romulus: { model: "<img src=x onerror=1>", device: "<i>" }, remus: here, over: "unread", why: "<script>", turns: [{ by: "remus", finds: [{ quote: "<b>", where: "<u>", wrong: "<s>", fix: "<em>" }], fixed: "<h1>" }] }, false);
check(!/<(img|i|script|b|u|s|em|h1)>/.test(h.replace("<b>Romulus &amp; Remus</b>", "")) && !h.includes("<img"), "nothing they say makes a tag");
check(twinsHTML({}, false).includes("Remus") && twinsHTML({}, true).includes("Remus"), "an empty one is drawn too");

console.log(fails ? `${fails} of ${checks} checks failed` : `${checks} checks passed`);
process.exit(fails ? 1 : 0);
