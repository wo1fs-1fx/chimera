// Run by skills_test.go with Node. The chip under the message box that suggests a skill (web/app.js): one name as before,
// two for a game in pixel art (its own starting point and what its pictures are drawn with), none once it's dismissed or
// the message calls one; a click puts the names at the start of the message.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const from = app.indexOf("// A skill whose words fit the draft, suggested as a /name"), to = app.indexOf("// The chips for what the draft calls, and what it means for sending.");
const escLine = app.split("\n").find((l) => l.startsWith("const esc = ")), click = app.split("\n").find((l) => l.includes("if (no) {") && l.includes("skillNohint"));
if (from < 0 || to < from || !escLine || !click) throw new Error("app.js has moved: the parts this check reads aren't where it looks");
let failed = 0, ran = 0;
const check = (what, ok, more = "") => { ran++; if (!ok) { failed++; console.log("FAIL", what, more); } };
const box = { value: "make a pixel art platformer", selectionStart: 5, focus() {}, setSelectionRange(a) { this.selectionStart = a; } };
let calls = [], drawn = 0;
const list = [{ name: "platformer", about: "a platform game" }, { name: "pixel-art", about: "pixel art" }, { name: "charts", about: "" }, { name: "fx", about: "a film look", adds: true }];
const make = new Function("$", "S", "draftCalls", "commandList", "SKILL_ICON", "renderCalls", "autosize", "composeCalls", "api", "chat", "offline", "skills", "loadSkills",
  `${escLine}\n${app.slice(from, to)}\nreturn { skillHint, hintHTML, takeSkillHint, no: (no) => { ${click.trim()} } };`);
const page = make((s) => (s === "#prompt" ? box : { checked: false, hidden: true, value: "" }), { settings: {} }, () => calls, () => list, "<i></i>", () => { drawn++; }, () => {}, () => {}, async () => ({}), {}, () => false, { loaded: true }, async () => {});

page.skillHint.names = ["charts"];
let h = page.hintHTML();
check("one name", h.includes('data-skill-hint="charts"') && h.includes("<span>Start from /charts?</span>") && h.includes("A tested starting point fits what you're asking: charts. Click to start from it, with /charts in your message.".replace(/'/g, "&#39;")) && h.includes('title="Not this one"'), h);
page.skillHint.names = ["platformer", "pixel-art"];
h = page.hintHTML();
check("two names", h.includes('data-skill-hint="platformer pixel-art"') && h.includes("<span>Start from /platformer /pixel-art?</span>") && h.includes("a platform game; and pixel art") && h.includes("start from them, with /platformer /pixel-art in your message") && h.includes('title="Not these"'), h);
page.takeSkillHint("platformer pixel-art");
check("a click puts both in", box.value === "/platformer /pixel-art make a pixel art platformer" && box.selectionStart === 5 + "/platformer /pixel-art ".length && page.skillHint.names.length === 0, box.value);
box.value = "make a pixel art platformer";
page.skillHint.names = ["platformer", "pixel-art"];
calls = [{ name: "signal" }];
check("none beside one that's called", page.hintHTML() === "");
calls = [];
page.no({ dataset: { skillNohint: "platformer pixel-art" } });
page.skillHint.names = ["platformer", "pixel-art"];
check("neither once they're put away", drawn > 0 && page.hintHTML() === "", page.hintHTML());
page.skillHint.names = ["platformer", "charts"];
check("another one still", page.hintHTML().includes("<span>Start from /charts?</span>"), page.hintHTML());
page.skillHint.names = ["fx"];
h = page.hintHTML();
check("one that goes onto a page is used, not started from", h.includes("<span>Use /fx?</span>") && h.includes("This fits what you're asking: a film look. Click to use it, with /fx in your message.".replace(/'/g, "&#39;")), h);
page.skillHint.names = ["charts", "fx"];
check("beside another it's part of the start", page.hintHTML().includes("<span>Start from /charts /fx?</span>"), page.hintHTML());
box.value = " ";
check("none for an empty message", page.hintHTML() === "" && page.skillHint.names.length === 0);
console.log(`${ran - failed} of ${ran} checks passed`);
process.exit(failed ? 1 : 0);
