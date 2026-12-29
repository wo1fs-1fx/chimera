// Run by hub_handback_test.go with Node. A reply whose computer went away (liveMessage in app.js): what the page says
// while another is looked for, once one has it, and when there's none; and what a window that opens late is told.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const fn = (from) => { const i = app.indexOf(from), j = app.indexOf("\n}\n", i); if (i < 0 || j < i) throw new Error(`app.js has moved: no ${from}`); return app.slice(i, j + 3); };
let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; if (got !== want) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(got)}, not ${JSON.stringify(want)}`); } };
const liveMessage = new Function("painter", "fillAssistant", "deviceLabel", "chat", "live", "railSoon", "requestAnimationFrame", "syncRegen", "vmcReplyEnded", "ownThink",
  `"use strict"; ${fn("function liveMessage(")} return liveMessage;`)(() => () => {}, null, (d, o) => `${o}'s ${d}`, { current: "c1" }, {}, () => {}, () => {}, null, () => {}, () => null);

const reply = () => { const el = {}, on = liveMessage(el).on; return { m: el._m, on }; };
const laptop = { type: "assigned", device_name: "Laptop", owner: "Alex", model: "mid:14b" }, mini = { ...laptop, device_name: "Mini" };

const moved = reply();
moved.on({ type: "note", reason: "Changing the picture above." }); moved.on(laptop); moved.on({ type: "delta", content: "Half of" });
moved.on({ type: "requeued", reason: "Laptop went offline" });
same(moved.m.note, "Changing the picture above.", "the note while another is looked for");
same(moved.m._runner, "Laptop went offline. Finding another device…", "its line meanwhile");
same(moved.m.content, "", "what the first wrote of it");
moved.on(mini);
same(moved.m.note, "Moved to another device: Laptop went offline", "the note once Mini has it");
moved.m.note = "Options from your request: colour green."; moved.on(mini);
same(moved.m.note, "Options from your request: colour green.", "it's said once");

// The same computer begins it anew, since others had the rest of its engine's window: nothing has moved, and its thinking is counted anew.
const anew = reply();
anew.on(laptop); anew.on({ type: "delta", thinking: "Hm.", content: "Half of", think_at: "2026-12-27T01:44:30-06:00", think_s: 9.5 });
anew.on({ type: "requeued", reason: "Laptop writes it anew", device: "w" }); anew.on(laptop);
anew.on({ type: "status", reason: "Waiting for the other replies on Many…" });
same(anew.m.content + anew.m.thinking, "", "what it had written"); same(anew.m.note, undefined, "it hasn't moved");
same(anew.m._runner, "Waiting for the other replies on Many…", "its line meanwhile"); same(anew.m.think_s, 0, "how long it thought before");
// So does this computer with a reply of its own (engine_places.go).
const mine = reply();
mine.on({ type: "delta", thinking: "Hm.", think_at: "2026-12-27T01:44:30-06:00", think_s: 9.5 }); mine.on({ type: "replay" });
same(mine.m.think_s + mine.m._thinkStart, 0, "the thinking of one that's begun anew"); same(mine.m.thinking, "", "and its words");
mine.on({ type: "delta", thinking: "Hm.", think_at: "2026-12-27T01:44:30-06:00", think_s: 9.5 }); mine.on({ type: "replay", thinking: "Hm.", content: "Yes." });
same(mine.m.think_s, 9.5, "one that's only put right");

const none = reply();
none.on(laptop); none.on({ type: "requeued", reason: "The demo Head timed out after 60s." });
same(none.m._runner, "The demo Head timed out after 60s. Finding another device…", "a reason that is a sentence");
none.on({ type: "error", error: "Laptop: The demo Head timed out after 60s. No other device that can run this is lending right now." });
same(none.m.note, undefined, "nothing says it moved when nobody took it");
same(none.m.status, "error", "how that ended");

// A window that opens the chat while the answer is being written hears how long it thought: counted from there on, it would
// be the time until the window opened. The next round's thinking is counted anew.
const late = reply();
late.on(laptop); late.on({ type: "delta", thinking: "Hm.", content: "So", think_at: "2026-12-27T01:44:30-06:00", think_s: 9.5 }); late.on({ type: "delta", content: " it is" });
same(late.m.think_s, 9.5, "how long it thought"); same(late.m.content, "So it is", "and what it wrote since");
late.on({ type: "round", round: { calls: [] } });
same(late.m.think_s, 0, "the next round's thinking");

if (fails) { console.log(`${fails} of ${checks} failed`); process.exit(1); }
console.log(`${checks} checks passed`);
