// The box a model's question shows in (web/ask.js): run by TestThePageShowsAQuestion.
"use strict";
const fs = require("fs"), vm = require("vm");
let n = 0, bad = 0;
const check = (what, ok, more) => { n++; if (!ok) { bad++; console.log("FAIL " + what + (more ? "\n  " + more : "")); } };

const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const ctx = vm.createContext({ esc, S: { asks: [{ session: "s1", gen: "g", title: "t" }] }, $: () => null, $$: () => [], document: { documentElement: { classList: { contains: () => false } } } });
vm.runInContext(fs.readFileSync(process.argv[2], "utf8") + "\nthis.askHTML = askHTML; this.askedIn = askedIn; this.fillAsk = fillAsk; this.runnerLine = runnerLine;", ctx);

const ask = { id: "a1", title: "Let <b>it</b> look?", code: "ls \"x\" <y>", lines: ["one <i>", "two"], why: "I \"need\" <it>", yes: "Allow once", chat: "reading Downloads", always: "reading Downloads",
  ticks: [{ id: "net\"", label: "Let it use the <internet>", on: true }] };
const html = ctx.askHTML(ask, false);
check("nothing in it is markup of its own", !/<b>|<i>|<it>|<y>|<internet>/.test(html), html);
check("no attribute ends early", html.includes('data-ask-tick="net&quot;"'), html);
check("its four buttons, the no last", (html.match(/data-ask="(\w+)"/g) || []).join() === 'data-ask="once",data-ask="chat",data-ask="always",data-ask="no"', html);
check("a phone isn't offered always", !ctx.askHTML(ask, true).includes('data-ask="always"'));
const covers = (h) => (h.match(/<div class="ask-covers">(.*?)<\/div>/) || [])[1] || "";
check("what the longer yeses cover can be read without a mouse", covers(html) === "“Allow in this chat” and “Always allow” cover reading Downloads.", covers(html));
check("on a phone too, of the one it has", covers(ctx.askHTML(ask, true)) === "“Allow in this chat” covers reading Downloads.", covers(ctx.askHTML(ask, true)));
check("two that cover different things say so", covers(ctx.askHTML({ ...ask, always: "all <b>" }, false)) === "“Allow in this chat” covers reading Downloads. “Always allow” covers all &lt;b&gt;.");
const once = ctx.askHTML({ id: "a2", title: "Send it?", yes: "Send it" }, false);
check("a yes for once needs no such line", !once.includes("ask-covers") && covers(ctx.askHTML({ id: "a4", title: "See it?", yes: "Allow in this chat", always: "seeing it" }, true)) === "");
check("one asked each time has two", (once.match(/data-ask=/g) || []).length === 2 && once.includes(">Send it</button>"), once);
check("a short question has no list to open", !once.includes("<details"));
const many = ctx.askHTML({ id: "a3", title: "Change 32 things?", lines: ["Move 32."], list: ["Move a <b>.txt to x", "Move b.txt to x"], yes: "Do it" }, false);
check("a long one's list is folded, whole and only words", many.includes("<details class=\"ask-list\"><summary>Show them all</summary>") && many.includes("<li>Move a &lt;b&gt;.txt to x</li><li>Move b.txt to x</li>"), many);
check("its status line doesn't say it's doing it already", ctx.runnerLine({ _ask: ask, _runner: "Running rm -r x…" }) === "Waiting for your answer…");
check("and does once it's answered", ctx.runnerLine({ _ask: null, _runner: "Running rm -r x…" }) === "Running rm -r x…" && ctx.runnerLine({}) === "Sending…");
check("the chat that waits is known", ctx.askedIn("s1") && !ctx.askedIn("s2"));
// Its light in the chat list, drawn at once, but not under a title being typed there.
const drew = [];
Object.assign(ctx, { LIVE_ASK: { list: { held: () => ctx.typing } }, liveMark: (k) => drew.push("later: " + k), renderSessions: () => drew.push("now"), typing: true });
vm.runInContext("asksChanged(); asksChanged()", ctx);
ctx.typing = false; ctx.S = { asks: [] };
vm.runInContext("asksChanged()", ctx);
check("the list waits for a title being typed", drew.join() === "later: list,now", drew.join());

check("each box of words can say it's cut", ((many + html).match(/<\/(pre|ul)><div class="ask-why" hidden>It goes on/g) || []).length === 4 && !once.includes("It goes on"), many);

// The box: up while the question is open, its buttons asleep at first, gone when it's over.
const box = { _id: "", hidden: true, innerHTML: "" }, buttons = [{ dataset: { ask: "once" } }, { dataset: { ask: "no" } }];
const words = [220, 40].map((h) => ({ clientHeight: h, scrollHeight: h === 220 ? 672 : 40, nextElementSibling: { hidden: true }, isConnected: true })); // a long command and a short line
ctx.$ = () => box; ctx.$$ = (what) => (what.includes("ask-code") ? words : what.includes("data-ask]") ? buttons : []);
let sized = null;
ctx.ResizeObserver = class { constructor(f) { sized = f; } observe(target) { sized([{ target }]); } };
let wake = null;
ctx.setTimeout = (f) => { wake = f; };
ctx.fillAsk({}, { status: "pending", _ask: ask });
check("it comes up", !box.hidden && box.innerHTML.includes("Allow once"));
check("one that's cut says it goes on, one that isn't doesn't", !words[0].nextElementSibling.hidden && words[1].nextElementSibling.hidden);
check("its buttons wait a moment", buttons.every((b) => b.disabled));
wake();
check("and then can be pressed", buttons.every((b) => !b.disabled));
const was = box.innerHTML;
box.innerHTML = was + "<!-- as it is -->";
ctx.fillAsk({}, { status: "pending", _ask: ask });
check("drawn again, it's left alone", box.innerHTML.endsWith("as it is -->"));
ctx.fillAsk({}, { status: "pending", _ask: null });
check("answered, it goes", box.hidden && box.innerHTML === "");
sized([{ target: { isConnected: false, nextElementSibling: null } }]); // a browser tells of what was taken away too
ctx.fillAsk({}, { status: "pending", _ask: ask });
ctx.fillAsk({}, { status: "cancelled", _ask: ask });
check("and with the reply's end", box.hidden);

// The status that goes with a question is for a page from before there were any: here the reply's own stays.
const app = fs.readFileSync(require("path").join(__dirname, "..", "web", "app.js"), "utf8"), from = app.indexOf("function liveMessage(");
const reply = {}, { on } = new Function("painter", "fillAssistant", "chat", "live", "railSoon", "requestAnimationFrame", "syncRegen", "vmcReplyEnded",
  `${app.slice(from, app.indexOf("\n}\n", from) + 3)} return liveMessage;`)(() => () => {}, null, {}, {}, () => {}, () => {}, null, () => {})(reply);
on({ type: "status", reason: "Reading ~/Downloads/list.txt…" });
on({ type: "status", reason: "Waiting for your answer.", ask });
on({ type: "ask", ask });
check("the line under the reply stays its own", reply._m._runner === "Reading ~/Downloads/list.txt…" && reply._m._ask === ask, reply._m._runner);

console.log(`${n - bad}/${n} checks passed`);
process.exit(bad ? 1 : 0);
