// Run by web_runs_test.go with Node. A finished run folds into one bar (fillRun in app.js): when it does, what the
// bar says, what the line under the reply no longer repeats, and the same for a long task's card.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8"), icons = fs.readFileSync(path.join(__dirname, "..", "web", "icons.js"), "utf8");
const line = (p) => { const l = app.split("\n").find((x) => x.startsWith(p)); if (!l) throw new Error(`app.js has moved: no line starting ${JSON.stringify(p)}`); return l; };
const fn = (from) => { const i = app.indexOf(from), j = app.indexOf("\n}\n", i); if (i < 0 || j < i) throw new Error(`app.js has moved: no ${from}`); return app.slice(i, j + 3); };
let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };
const same = (got, want, what) => check(JSON.stringify(got) === JSON.stringify(want), `${what}: ${JSON.stringify(got)}, not ${JSON.stringify(want)}`);

const chat = { current: "c1" };
const box = { scrollHeight: 5000, clientHeight: 800, scrollTop: 4200 }; // the chat, scrolled to its end
let drawn = 0;
// A reply on the page: its run, with the bar and what goes under it.
const part = () => ({ textContent: "", hidden: false, attrs: {}, setAttribute(k, v) { this.attrs[k] = v; }, focus() {}, getBoundingClientRect: () => ({ top: 0 }) });
const reply = (index) => {
  const on = new Set(), bar = part(), title = part(), time = part(), top = part();
  const run = { on, bar, title, time, top, classList: { toggle: (c, v) => { if (v) on.add(c); else on.delete(c); } }, find: { ".run-bar": bar, ".run-top": top } };
  bar.find = { ".think-title": title, ".think-time": time };
  return { dataset: { index: String(index) }, run, find: { ":scope > .run": run, "[data-run]": bar } };
};
const $ = (s, el) => (s === "#messages" ? box : (el.find || {})[s] || null);
const page = new Function("$", "chat", "fillRounds", "fillTask", "S", "metaBits",
  ['"use strict";', icons, line("const fmtNum = "), line("const plural = "), line("const runsOpen = "), line("const runKey = "), line("const changedSince = "), fn("function fmtDur("), fn("function runFolded("), fn("function runWords("), fn("function fillRun("),
    fn("function toggleRun("), fn("function toolCalls("), fn("function metaText("), fn("function planPhase("), fn("function phaseText("), fn("function lastCheck("), fn("function finalCheck("),
    "const deviceLabel = (d) => d, ctxNum = String, fmtCredits = String;", "return { runsOpen, runFolded, runWords, fillRun, toggleRun, metaText, planPhase };"].join("\n"))(
  $, chat, () => { drawn++; }, () => {}, null, null);

const calls = (n) => Array.from({ length: n }, () => ({ name: "write_file", args: {}, result: "ok" }));
const done = () => ({ role: "assistant", content: "Done.", model: "Qwen3.8 Flash Next", device: "FX3", local: true, tokens: 7999, tok_s: 28.85, think_s: 6, thinking: "so",
  rounds: [{ thinking: "x".repeat(400), think_s: 50, calls: calls(9) }, { thinking: "y", think_s: 120, calls: calls(6) }] });

// ---------- what the bar says ----------
same(page.runWords(done()), { title: "Thought for 2 min 56 s", facts: "7,999 tokens in total · 15 actions" }, "a run's time, tokens and actions");
same(page.runWords({ ...done(), tokens: 0 }), { title: "Thought for 2 min 56 s", facts: "about 101 tokens of thinking · 15 actions" }, "one that was stopped, whose tokens aren't known");
same(page.runWords({ tokens: 500, rounds: [{ calls: calls(1) }] }), { title: "1 action", facts: "500 tokens in total" }, "one with its thinking off");
same(page.runWords({ rounds: [{ text: "Let me see." }] }), { title: "What it did", facts: "" }, "one with words alone");
// The line under the reply doesn't say it again, and does for a reply with no bar.
same(page.metaText(done()), "Ran here with Qwen3.8 Flash Next. 28.85 tokens per second. Not through the network.", "the line under it");
same(page.metaText({ ...done(), rounds: [] }), "Ran here with Qwen3.8 Flash Next. 28.85 tokens per second. Not through the network.", "one that only thought: its thinking box is the bar");
same(page.metaText({ ...done(), rounds: [], thinking: "" }), "Ran here with Qwen3.8 Flash Next. 7,999 tokens at 28.85 per second. Thought for 6 s. Not through the network.", "one with nothing to fold says it all");
same(page.metaText({ ...done(), tok_s: 0, status: "cancelled" }), "Ran here with Qwen3.8 Flash Next. Stopped early. Not through the network.", "one that was stopped");

// ---------- when it folds ----------
const saved = reply(3);
drawn = 0; page.fillRun(saved, done());
same([[...saved.run.on].sort(), saved.run.top.hidden, saved.run.bar.attrs["aria-expanded"], drawn], [["done", "folded"], false, "false", 0], "a saved reply: folded, and what's in it not drawn");
saved._m = done(); page.toggleRun(saved);
same([[...saved.run.on], saved.run.bar.attrs["aria-expanded"], drawn], [["done"], "true", 1], "opened: drawn");
const again = reply(3); page.fillRun(again, done());
check(!again.run.on.has("folded"), "still open when the chat is drawn again");
page.toggleRun(saved);
check(saved.run.on.has("folded") && page.runsOpen.size === 0, "and minimized");
// Minimized from deep inside it, where its bar is stuck to the top: the bar stays there, whatever goes from under it.
const deep = reply(3); deep._m = done(); page.fillRun(deep, done()); page.toggleRun(deep);
deep.run.bar.getBoundingClientRect = () => ({ top: deep.run.on.has("folded") ? -540 : 8 });
box.scrollTop = 4200; page.toggleRun(deep);
check(box.scrollTop === 3652, `the bar stays where it is on the screen: scrolled to ${box.scrollTop}`);
box.scrollTop = 4200;
chat.current = "c2"; page.toggleRun(saved); chat.current = "c1"; // the same place in another chat
const other = reply(3); page.fillRun(other, done());
check(other.run.on.has("folded"), "opened in one chat, not in another");
page.runsOpen.clear();

const live = (scrollTop) => {
  const el = reply(5), m = { ...done(), status: "pending" };
  box.scrollTop = scrollTop; drawn = 0;
  page.fillRun(el, m);
  const during = [[...el.run.on], el.run.top.hidden, drawn];
  m.status = ""; page.fillRun(el, m);
  return [during, el.run.on.has("folded")];
};
same(live(4200), [[[], true, 1], true], "while it's written there's no bar and all of it shows; then it folds");
same(live(1000), [[[], true, 1], false], "not while you read further up in it");
box.scrollTop = 4200;
const redo = reply(5); page.fillRun(redo, { ...done(), status: "pending" }); // Write again, in the same place
check(page.runsOpen.size === 0, "a reply written again starts afresh");
const plain = reply(7); page.fillRun(plain, { role: "assistant", content: "Hi.", thinking: "hm" });
same([[...plain.run.on], plain.run.top.hidden], [[], true], "a reply that only thought has no bar of its own");

// ---------- a long task's card ----------
const task = { started: "2026-12-14T20:00:00Z", finished: "2026-12-14T20:07:08Z", phase: "done", tokens: 23202, steps: [{ status: "done", device: "FX3" }, { status: "done", device: "FX4" }, { status: "library" }] };
same(page.planPhase({ task }), "Done: 3 steps on 2 computers · 7 min 8 s · 23,202 tokens in total", "a finished task's head");
same(page.planPhase({ task: { ...task, phase: "working", finished: "0001-01-01T00:00:00Z" }, status: "pending" }), "Working: 3 of 3 steps done", "one under way");
same(page.planPhase({ task: { ...task, phase: "working" }, status: "pending", _says: "Being written… Click into this window to follow it." }), "Being written… Click into this window to follow it.", "one another window follows");
same(page.planPhase({ task, _says: "Being written…" }), "Done: 3 steps on 2 computers · 7 min 8 s · 23,202 tokens in total", "that once it's done");
same(page.planPhase({ task: { ...task, phase: "cancelled", tokens: 0, finished: "0001-01-01T00:00:00Z" }, status: "cancelled" }), "Stopped", "one that was stopped before it had anything to say");
same(page.planPhase({ task, as_written: "x" }), "Done: 3 steps on 2 computers · you've changed its code since · 7 min 8 s · 23,202 tokens in total", "one whose code you changed");

console.log(`${checks - fails} of ${checks} checks passed`);
process.exit(fails ? 1 : 0);
