// What a chat's model left going (web/going.js), and a picture in a question (web/ask.js): run by
// TestThePageShowsWhatWasLeftGoing.
"use strict";
const fs = require("fs"), vm = require("vm");
let n = 0, bad = 0;
const check = (what, ok, more) => { n++; if (!ok) { bad++; console.log("FAIL " + what + (more ? "\n  " + more : "")); } };

const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const element = (id) => ({ id, hidden: false, innerHTML: "", kids: [], parentElement: null, appendChild(k) { if (k.parentElement) k.parentElement.kids = k.parentElement.kids.filter((x) => x !== k); this.kids.push(k); k.parentElement = this; } });
let replies = [element("r1"), element("r2")], remote = false, onClick = null, asked = [], said = [], fails = false, made = null;
const ctx = vm.createContext({
  esc, chi: (name) => `<i class="px-${name}"></i>`, setHTML: (el, h) => { el.innerHTML = h; }, encodeURIComponent,
  S: { commands: [], reminders: [], asks: [] }, chat: { current: "s1" },
  $: (sel) => (sel === "#going" ? (made && made.parentElement ? made : null) : {}), $$: () => replies,
  document: { documentElement: { classList: { contains: () => remote } }, createElement: () => (made = element("")), addEventListener: (what, f) => { if (what === "click") onClick = f; } },
  api: async (how, where) => { asked.push(`${how} ${where}`); if (fails) throw new Error("no"); }, toast: (m) => said.push(m),
});
for (const f of [process.argv[2], process.argv[3]]) vm.runInContext(fs.readFileSync(f, "utf8"), ctx);
vm.runInContext("this.goingHTML = goingHTML; this.drawGoing = drawGoing; this.askHTML = askHTML;", ctx);

// Every word in it is a word.
const evil = { id: 'x"y', n: 1, session: "s1", command: 'npm run "<b>dev</b>"', folder: "/a/<i>", url: 'http://127.0.0.1:5173/"><script>', wide: true };
const html = ctx.goingHTML([evil], [{ id: 'r"1', session: "s1", when: "today at 17:30", text: "<b>bins</b>" }], false);
check("nothing in it is markup of its own", !/<b>|<script>|title="[^"]*"[^>]*"[^>]*"[^ >=]*>/.test(html), html);
check("its number, address and a Stop", html.includes("is running (number 1)") && html.includes('target="_blank" rel="noopener noreferrer"') && html.includes('data-going-stop="x&quot;y"'), html);
check("one other devices can open says so", html.includes("other devices on your network can open it"));
check("a reminder, with a Cancel", html.includes("Reminder today at 17:30: &lt;b&gt;bins&lt;/b&gt;") && html.includes('data-remind-off="r&quot;1">Cancel</button>'), html);
const phone = ctx.goingHTML([{ ...evil, url: "http://127.0.0.1:5173/" }], [], true);
check("on a phone the address isn't a link", !phone.includes("<a ") && phone.includes("127.0.0.1:5173/ on the Mac"), phone);
const missed = ctx.goingHTML([], [{ id: "r2", when: "on Friday, December 25, at 5:30 PM", text: "bins", missed: true }], false);
check("one that couldn't be shown says so", missed.includes("Reminder for Friday, December 25, at 5:30 PM: bins") && missed.includes("it couldn't be shown on the screen") && missed.includes(">OK</button>"), missed);

const { CHI } = new Function(fs.readFileSync(require("path").join(__dirname, "..", "web", "icons.js"), "utf8") + "\nreturn { CHI };")();
for (const [, name] of fs.readFileSync(process.argv[2], "utf8").matchAll(/\bchi\("([^"]+)"/g)) check(`there's an icon called ${name}`, !!CHI[name]);

// The lines stand under the chat's newest reply, and only this chat's.
ctx.drawGoing();
check("with nothing left going nothing is made", !made);
ctx.S.commands = [{ id: "a", n: 1, session: "s2", command: "x", folder: "/" }];
ctx.drawGoing();
check("another chat's isn't shown here", !made);
ctx.S.reminders = [{ id: "b", session: "s1", when: "today at 18:00", text: "Call Alex" }];
ctx.drawGoing();
check("under the newest reply", made && made.parentElement === replies[1] && !made.hidden && made.innerHTML.includes("Call Alex"));
replies = [...replies, element("r3")];
ctx.drawGoing();
check("it moves on with the chat", made.parentElement === replies[2] && replies[1].kids.length === 0);
ctx.S.reminders = [];
ctx.drawGoing();
check("and goes when there's nothing left", made.hidden && made.innerHTML === "");
ctx.S = null;
ctx.drawGoing();
check("before the first state there's nothing to draw", made.hidden);

// Its buttons.
const press = async (data) => {
  const b = { dataset: data, disabled: false };
  await onClick({ target: { closest: (sel) => (sel === "[data-going-stop]" && data.goingStop || sel === "[data-remind-off]" && data.remindOff ? b : null) } });
  return b;
};
(async () => {
  let b = await press({ goingStop: "a/b" });
  check("Stop asks for it once", asked.join() === "POST /api/commands/a%2Fb/stop" && b.disabled, asked.join());
  asked = [];
  fails = true;
  b = await press({ remindOff: "r1" });
  check("one that fails says why and can be pressed again", asked.join() === "POST /api/reminders/r1/cancel" && !b.disabled && said.join() === "no", asked.join() + said.join());
  await onClick({ target: { closest: () => null } });
  check("a click elsewhere is nothing", asked.length === 1);

  // The picture a model would get, in its question.
  const ask = ctx.askHTML({ id: "q", title: "Let it see this screenshot?", yes: "Show it", picture: 'ab"c/d' }, false);
  check("a picture in a question", ask.includes('<img src="/api/ask-picture/ab%22c%2Fd"') && ask.includes('href="/api/ask-picture/ab%22c%2Fd" target="_blank"') && ask.indexOf("ask-title") < ask.indexOf("ask-pic") && ask.indexOf("ask-pic") < ask.indexOf("ask-do"), ask);
  check("and none without one", !ctx.askHTML({ id: "q", title: "t", yes: "Yes" }, false).includes("ask-pic"));

  console.log(`${n - bad}/${n} checks passed`);
  process.exit(bad ? 1 : 0);
})();
