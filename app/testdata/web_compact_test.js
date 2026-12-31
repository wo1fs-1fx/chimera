// Run by compact_test.go with Node, given a file of chats and how far each is summed up when Compact is pressed
// (compact.go's compactPick). The page picks the same (compactPick in app.js), so what the button says is what's
// done; and Session → Context's part says what there is to press, how a compaction under way can be stopped, what
// goes as a summary now, and when Auto compact is due next.
"use strict";
const fs = require("fs"), path = require("path");
const web = path.join(__dirname, "..", "web"), app = fs.readFileSync(path.join(web, "app.js"), "utf8"), icons = fs.readFileSync(path.join(web, "icons.js"), "utf8");
const line = (p) => { const l = app.split("\n").find((x) => x.startsWith(p)); if (!l) throw new Error(`app.js has moved: no line starting ${JSON.stringify(p)}`); return l; };
const part = (from, to) => {
  const i = app.indexOf(from), j = app.indexOf(to, i);
  if (i < 0 || j < i) throw new Error(`app.js has moved: ${JSON.stringify(from)} to ${JSON.stringify(to)} isn't where this check looks`);
  return app.slice(i, j);
};
let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };

// The page around it: the open chat's messages, its own fields as Chimera gives them, and what's asked of Chimera.
let shown = [], html = "", asked = [], kept = {}, answer = async () => ({ compact: { upto: 4, before: 9000, after: 700 } });
const box = {}, chat = { current: "c1", sess: null };
const railSess = () => chat.sess;
const localStorage = { getItem: (k) => (k in kept ? kept[k] : null), setItem: (k, v) => { kept[k] = String(v); } };
const listeners = {};
const page = new Function("$", "$$", "chat", "railSess", "S", "localStorage", "document", "setHTML", "api", "toast", "confirm", "openSession", "chatSees", "drawCompacted", "renderRail", "showCompactSummary",
  ['"use strict";', icons, line("const esc = "), line("const fmtNum = "), line("const ctxNum = "), line("const CHI_COMPACT = "), line("const PICS_LINE_TOKENS = "), line("const argsLen = "), line("const goneOver = "), line("const wasEnough = "), line("const pickUpSent = "), line("const sentRounds = "), line("const roomAnim = "), line("const STAYS_WHOLE = "),
    "const vmcBriefSent = () => false, vmcNewestBriefPics = () => null;",
    part("const COMPACT_LEAST = ", "function showCompactSummary("), part("async function compactAction(", "async function setContext("),
    "return { compactPick, sumsAlone, renderCompact, sinceCompacted, setCompactEvery, compactAction, compacting, newChatEvery };"].join("\n"))(
  (s) => (s === "#rail-compact" ? box : null), (s) => (s === "#messages .msg" ? shown : s === "#messages .msg.user" ? shown.filter((x) => x._m.role === "user") : []), chat, railSess,
  { engines: [{ id: "fake", name: "Fake Flash" }] }, localStorage, { addEventListener: (k, f) => { listeners[k] = f; } }, (el, h) => { html = h; },
  async (method, url, body, signal) => { asked.push([method, url, body]); return answer(signal); }, (m) => { asked.push(["toast", m]); }, () => true, () => {}, () => false, () => {}, () => {}, () => {});
const open = (c, more = {}) => {
  const st = c.start || null;
  shown = (c.messages || []).map((m, i) => ({ _m: m, dataset: { index: String(i) } }));
  chat.sess = { id: "c1", loaded: true, compact: c.compact || null, start: st, note_for: (st && st.engine) || "", tools: !!(st && st.tools), compact_every: c.compact_every || 0, ...more };
  page.renderCompact(chat.sess);
  return chat.sess;
};

for (const c of JSON.parse(fs.readFileSync(process.argv[2], "utf8"))) {
  const cs = open(c.chat), p = page.compactPick(cs);
  check((p ? p.upto : 0) === c.upto, `${c.what}: the page would sum up to ${p ? p.upto : "nothing"}, Chimera to ${c.upto}`);
  check(html.includes('data-compact="now" disabled') === !c.upto, `${c.what}: the button ${c.upto ? "can be pressed" : "can't"}`);
  check(page.sumsAlone() === c.alone, `${c.what}: the page says ${page.sumsAlone() ? "something" : "nothing"} would be summed up before the next message once it doesn't fit, Chimera ${c.alone ? "something" : "nothing"}`);
}

// ---------- the button and the switch ----------
const long = "abc".repeat(6000), talk = (n) => Array.from({ length: 2 * n }, (_, i) => ({ role: i % 2 ? "assistant" : "user", content: i % 2 ? long : "And then?" }));
open({ messages: talk(5), start: { engine: "fake", tools: 11 } }); // the newest stays whole: about a fifth of it
check(/Turns about 24\.\dK tokens into a short summary/.test(html) && !html.includes(" disabled"), `what a press does: ${html}`);
check(!html.includes("data-compact-every") && !html.includes("data-auto-compact checked"), "Auto compact off: the switch alone");
open({ messages: [...talk(4), { role: "assistant", content: "", status: "pending" }], start: { engine: "fake" } });
check(html.includes("Ready once this reply is done") && html.includes(" disabled"), "not while a reply is written");
open({ messages: talk(1).map((m) => ({ ...m, content: "Hi." })) });
check(html.includes("Nothing to sum up yet") && html.includes(" disabled"), "nothing to sum up");
open({ messages: [], start: { engine: "fake" } });
check(!page.sumsAlone(), "an empty chat: nothing to sum up before its first message");
let cs = open({ messages: talk(4), start: { engine: "fake" }, compact: { upto: 6, len: 8, before: 92300, after: 1240 } });
check(html.includes("Nothing new to sum up yet") && html.includes("Messages 2–6 go as a summary: 90.1K → 1.2K tokens.") && html.includes('data-compact="show"') && html.includes('data-compact="undo"'), `once it's compacted: ${html}`);
cs = open({ messages: talk(4), start: { engine: "fake" }, compact_every: 10 });
check(html.includes("data-auto-compact checked") && html.includes('<option value="10" selected>') && html.includes("4 so far"), `Auto compact on: ${html}`);
for (const every of [3, 4]) {
  open({ messages: talk(4), compact_every: every });
  check(html.includes("Due with your next one"), `four answered, set to ${every}: ${html}`);
}
open({ messages: talk(4), compact_every: 7 });
check(html.includes('<option value="7" selected>') && html.indexOf('value="5"') < html.indexOf('value="7"') && html.indexOf('value="7"') < html.indexOf('value="10"'), "a number of your own keeps its place among them");
open({ messages: [{ role: "user", content: "a" }, { role: "user", by: "chimera", content: "b" }, { role: "user", content: "c" }], compact_every: 10 });
check(html.includes("2 so far"), "Chimera's own message isn't one of yours");

(async () => {
  // Switched on and changed: it's the chat's, and new chats start the same way.
  open({ messages: talk(2) }); asked = [];
  const press = (sel, target) => listeners.change({ target: { ...target, closest: (s) => (s === sel ? {} : null) } });
  press("[data-auto-compact]", { checked: true }); await 0;
  check(JSON.stringify(asked[0]) === '["PATCH","/api/sessions/c1",{"compact_every":10}]' && chat.sess.compact_every === 10 && page.newChatEvery() === 10, `switched on: ${JSON.stringify(asked)}`);
  press("[data-compact-every]", { value: "20" }); await 0;
  press("[data-auto-compact]", { checked: false }); await 0;
  check(chat.sess.compact_every === 0 && page.newChatEvery() === 0, "and off, for new chats too");
  press("[data-auto-compact]", { checked: true }); await 0;
  check(chat.sess.compact_every === 20 && asked.length === 4, "on again, with the number it had");
  answer = async () => { throw new Error("no such chat"); };
  await page.setCompactEvery(5);
  check(chat.sess.compact_every === 20 && asked.at(-1)[0] === "toast", "one that isn't kept goes back, and says so");

  // Pressed: Chimera picks what to sum up; stopped, nothing's said to have gone wrong.
  let end; answer = () => new Promise((ok) => { end = ok; });
  open({ messages: talk(4), start: { engine: "fake" } }); asked = [];
  page.compactAction("now"); await 0;
  check(JSON.stringify(asked[0]) === '["POST","/api/sessions/c1/compact",{}]' && html.includes('title="Fake Flash is writing the summary">Summing up the older messages…<') && html.includes('data-compact="stop"') && !html.includes('data-compact="now"'), `while it's compacted: ${html}`);
  page.compactAction("now"); await 0;
  check(asked.length === 1, "one at a time");
  end({ compact: { upto: 6, len: 8, before: 24000, after: 900 } }); await new Promise((r) => setTimeout(r));
  check(chat.sess.compact.upto === 6 && !page.compacting.size && asked.at(-1)[1] === "Compacted: about 23.4K tokens down to 900", `done: ${JSON.stringify(asked.at(-1))}`);
  answer = (signal) => new Promise((ok, no) => signal.addEventListener("abort", () => no(new Error("The user aborted a request."))));
  open({ messages: talk(4), start: { engine: "fake" } }); asked = [];
  page.compactAction("now"); await 0; page.compactAction("stop"); await new Promise((r) => setTimeout(r));
  check(asked.length === 1 && !page.compacting.size && !chat.sess.compact, `stopped: ${JSON.stringify(asked)}`);
  // You've opened another chat by the time it's done: that one isn't touched.
  answer = () => new Promise((ok) => { end = ok; });
  open({ messages: talk(4), start: { engine: "fake" } }); asked = [];
  page.compactAction("now"); await 0;
  const other = chat.sess = { id: "c2", loaded: true, compact: null };
  chat.current = "c2";
  end({ compact: { upto: 6, len: 8, before: 24000, after: 900 } }); await new Promise((r) => setTimeout(r));
  check(!other.compact && !page.compacting.size && asked.at(-1)[0] === "toast", `done after you left it: ${JSON.stringify(other)}, ${JSON.stringify(asked)}`);

  console.log(`${checks - fails} of ${checks} checks passed`);
  process.exit(fails ? 1 : 0);
})();
