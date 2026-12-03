// Run by chat_pick_test.go with Node. Each chat answers with its own model (replyModel,
// chatModelEntry and pickerValue in web/app.js): opening a chat puts the picker on the model its
// newest reply came from, when it's offered; a pick made in the chat, or the one a message went
// with, stands while the chat has the messages counted then; a new chat, or a chat with nothing
// to follow, gets this device's own pick, as before. Why: a phone, whose picker starts on Best
// available, continued a chat qwen3.8:27b had answered, and deepseek-r1:70b answered it instead.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const ownerLine = app.split("\n").find((l) => l.startsWith("const sameOwner = "));
const from = app.indexOf("function replyModel("), to = app.indexOf("function followChat(");
if (!ownerLine || from < 0 || to < from) throw new Error("app.js has moved: replyModel isn't where this check looks");
const { replyModel, chatModelEntry, pickerValue } = new Function(ownerLine + "\n" + app.slice(from, to) + "\nreturn { replyModel, chatModelEntry, pickerValue };")();

// The page uses them where this check expects: read from app.js so the two can't drift.
const fn = (name) => {
  const at = app.indexOf(`function ${name}(`);
  if (at < 0) throw new Error(`app.js has moved: no ${name}`);
  return app.slice(at, app.indexOf("\n}\n", at));
};
const uses = [
  [fn("refreshPickers"), "pickerValue(has, offline(), chatModel(), kept, now, moved, switched)", "refreshPickers sets the picker with pickerValue and the open chat's model"],
  [fn("refreshPickers"), "if (chatModelWait) followChat(chatModelWait)", "refreshPickers follows a chat opened before the state came"],
  [fn("openSession"), "followChat(sess)", "opening a chat follows its model"],
  [fn("newChat"), "chatModelSeq++", "a new chat goes back to this device's own pick"],
  [fn("postReply"), "keepChatModel()", "the model a message goes with stands for its chat"],
  [fn("followChat"), "chatModelEntry(chatModels.get(sess.id), sess.messages, (ms) => replyModel(ms, S.engines, (S.network || {}).devices, (S.device || {}).name))", "followChat derives from the newest reply with the state's engines, computers and this computer's name"],
];
for (const [src, needle, what] of uses) if (!src.includes(needle)) throw new Error("app.js has moved: " + what);
const pickLine = app.split("\n").find((l) => l.includes('if (el.id === "sel-model") { try { localStorage.setItem(modelKey(), el.value)'));
if (!pickLine || !pickLine.includes("keepChatModel()")) throw new Error("app.js has moved: a pick in the picker doesn't stand for its chat");

let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };
const eq = (got, want, what) => check(got === want, `${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);

// The Studio (FX3) with its engine; FX4 as the network lists it on Dec 2: set up again on Linux
// (a new id, owner name "FX4") and lending, its Windows entry (owner "FX3080ti") away.
const self = "FX3";
const engines = [{ id: "qwen", name: "Qwen3.8 Flash Next", model: "engine:qwen" }, { id: "deepseek", name: "DeepSeek V4.1 Flash", model: "engine:deepseek" }];
const fx4 = { id: "d4", name: "FX4", owner: "FX4", online: true, lending: true };
const devices = [{ id: "d3", name: "FX3", owner: "FX_M3", online: true, lending: true }, { id: "old4", name: "FX4", owner: "FX3080ti", online: false, lending: false }, fx4];
const you = (content = "make it so") => ({ role: "user", content });
const here = (model) => ({ role: "assistant", model, device: self, owner: "FX_M3", local: true });
const net = (model, device = "FX4", owner = "FX3080ti") => ({ role: "assistant", model, device, owner });
const pick = (ms) => replyModel(ms, engines, devices, self);

// Duo test 2 as it's saved: three replies from qwen3.8:27b here, then the phone's Best available
// sent the follow-up to this computer's deepseek-r1:70b through the network.
const duo = [you(), here("qwen3.8:27b"), { role: "user", by: "chimera", content: "Chimera handed the model its characters" }, here("qwen3.8:27b"), you(), here("qwen3.8:27b"), you(), net("deepseek-r1:70b", "FX3", "FX_M3")];
eq(pick(duo), "here:qwen3.8:27b", "Duo test 2 goes on with qwen3.8:27b: Best available's own pick here doesn't count");
eq(pick(duo.slice(0, 6)), "here:qwen3.8:27b", "a chat answered here follows its model here");
eq(pick([you(), net("deepseek-r1:70b", "FX3", "FX_M3")]), null, "a chat only Best available answered has nothing to follow");

// Engines are saved by their names (the reply being written too); one no longer there isn't offered.
eq(pick([you(), here("Qwen3.8 Flash Next")]), "engine:qwen", "an engine's reply follows the engine");
eq(pick([you(), { role: "assistant", model: "DeepSeek V4.1 Flash", status: "pending", gen_id: "g1" }]), "engine:deepseek", "an engine's reply still being written follows the engine");
eq(pick([you(), here("engine:qwen")]), "engine:qwen", "an engine named by its picker value");
eq(pick([you(), here("Kimi K3.1 Pro")]), "here:Kimi K3.1 Pro", "an engine no longer in engines.json gives a value nothing offers");

// Another computer's model, found by its name: the one lending now first, then the owner the reply
// was saved with. FX4's 219 replies from Windows say "FX3080ti"; the same laptop lends as "FX4" now.
eq(pick([you(), here("qwen3.8:27b"), you(), net("qwen3.5:9b")]), "dev:d4:qwen3.5:9b", "a reply from FX4 on Windows follows FX4 set up again, which lends now");
eq(pick([you(), net("qwen3.5:9b", "FX4", "FX4")]), "dev:d4:qwen3.5:9b", "a reply from FX4 on Linux follows it");
eq(pick([you(), net("qwen3.5:9b", "FX4", "")]), "dev:d4:qwen3.5:9b", "a reply saved without an owner still finds FX4");
eq(replyModel([you(), net("qwen3.5:9b")], engines, [devices[1]], self), "dev:old4:qwen3.5:9b", "a computer that's away is still named (nothing offers it, so the picker doesn't take it)");
const twins = [{ id: "x1", name: "Gaming PC", owner: "Leo", online: true, lending: true }, { id: "x2", name: "Gaming PC", owner: "Maya", online: true, lending: true }];
eq(replyModel([you(), net("qwen3:14b", "Gaming PC", "Maya")], engines, twins, self), "dev:x2:qwen3:14b", "two lending with one name: the reply's owner's");
eq(replyModel([you(), net("qwen3:14b", "Gaming PC", "Priya")], engines, twins, self), "dev:x1:qwen3:14b", "neither its owner's: the first lending");
const away = twins.map((d) => ({ ...d, online: false, lending: false }));
eq(replyModel([you(), net("qwen3:14b", "Gaming PC", "Maya")], engines, away, self), "dev:x2:qwen3:14b", "none lending: the reply's owner's");
eq(pick([you(), here("qwen3.8:27b"), you(), net("qwen3.5:9b", "FX9")]), null, "a computer no longer in the network: nothing to follow, not an older reply's model");

// Passed over: Heads, long tasks, replies with no model or no computer yet; and not your messages.
eq(pick([you(), here("qwen3.8:27b"), you(), { role: "assistant", model: "Z-Image Turbo pictures", device: self, plugin: "zimage-mac" }]), "here:qwen3.8:27b", "a Head's reply is passed over");
eq(pick([you(), net("qwen3.5:9b"), you(), { role: "assistant", model: "hydra:1.0", task: { phase: "done" } }]), "dev:d4:qwen3.5:9b", "a long task's reply is passed over");
eq(pick([you(), net("qwen3.5:9b"), you(), { role: "assistant", model: "", task_id: "t1", status: "pending" }]), "dev:d4:qwen3.5:9b", "a long task being run is passed over");
eq(pick([you(), net("qwen3.5:9b"), you(), { role: "assistant", model: "qwen3.8:27b", status: "pending", gen_id: "g2" }]), "dev:d4:qwen3.5:9b", "a reply waiting for a computer is passed over");
eq(pick([you(), here("qwen3.8:27b"), you(), { role: "assistant", status: "error", error: "Couldn't reach Ollama" }]), "here:qwen3.8:27b", "a reply with no model is passed over");
eq(pick([you(), { role: "user", model: "qwen3:14b", local: true }]), null, "your own messages never decide");
eq(pick([]), null, "an empty chat has nothing to follow");
eq(replyModel(undefined, undefined, undefined, self), null, "nothing at all");

// What the picker takes (pickerValue): offered values, this device's own pick (kept), what it holds now.
const offered = ["engine:qwen", "here:qwen3.8:27b", "here:deepseek-r1:70b", "dev:d4:qwen3.5:9b"];
const has = (v) => offered.includes(v);
const value = (o) => pickerValue(o.has || has, !!o.off, "own" in o ? o.own : null, "kept" in o ? o.kept : null, o.now === undefined ? "" : o.now, !!o.moved, !!o.switched);
eq(value({ own: "here:qwen3.8:27b", kept: "", moved: true }), "here:qwen3.8:27b", "the phone's Best available gives way to the chat's model");
eq(value({ own: "engine:qwen", kept: "here:qwen3.8:27b", moved: true }), "engine:qwen", "the chat's engine over this device's pick");
eq(value({ own: "", kept: "here:qwen3.8:27b", now: "engine:qwen" }), "", "Best available picked in the chat stands");
eq(value({ own: "", kept: "here:qwen3.8:27b", off: true }), "here:qwen3.8:27b", "offline has no Best available: this device's offline pick");
eq(value({ own: "dev:d4:qwen3.5:9b", kept: "here:deepseek-r1:70b", has: (v) => v !== "dev:d4:qwen3.5:9b" && offered.includes(v), moved: true }), "here:deepseek-r1:70b", "the chat's model not offered (FX4 away): this device's own pick");
eq(value({ own: "here:Kimi K3.1 Pro", kept: "", moved: true }), "", "a value nothing offers: this device's own pick, Best available");
eq(value({ own: null, kept: "engine:qwen", now: "here:qwen3.8:27b", moved: true }), "engine:qwen", "a new chat, or one with nothing to follow: this device's own pick");
eq(value({ own: null, kept: null, now: "here:qwen3.8:27b", moved: true }), "", "with no pick of its own on this device, another chat's model isn't carried over");
eq(value({ own: null, kept: null, now: "here:qwen3.8:27b" }), "here:qwen3.8:27b", "the same chat keeps what it holds as the list changes");
eq(value({ own: null, kept: "here:gone:1b", now: "here:qwen3.8:27b" }), "here:qwen3.8:27b", "this device's pick gone from the list: what it holds now stays");
eq(value({ own: null, kept: null, now: "here:qwen3.8:27b", switched: true }), "", "Hydra with no pick of its own is Best available, not Offline's choice carried over");
eq(value({ own: null, kept: null, now: "here:qwen3.8:27b", switched: true, off: true }), "here:qwen3.8:27b", "into Offline: what it holds, when Offline has it");
eq(value({ own: null, kept: "", off: true, now: "" }), "", "Offline with only Best available kept: choose a model");
eq(value({ own: undefined, kept: "", moved: true }), "", "an unknown chat's model is no value");

// What a chat opened now answers with (chatModelEntry): this window's pick or send stands while
// the chat has the messages counted then; past them, the newest reply decides.
const entry = (had, ms) => chatModelEntry(had, ms, pick);
const six = duo.slice(0, 6);
let e = entry(undefined, six);
eq(e.value, "here:qwen3.8:27b", "first opened: its newest reply's model");
eq(e.count, 6, "counted with the chat's messages");
e = entry({ value: "", count: 6 }, six);
eq(e.value, "", "Best available picked in it stands while nothing came since");
const more = six.concat([you(), here("Qwen3.8 Flash Next")]);
e = entry({ value: "", count: 6 }, more);
eq(e.value, "engine:qwen", "continued on another computer since: that reply's model");
eq(e.count, 8, "and counted again");
e = entry({ value: "here:qwen3.8:27b", count: 8 }, more);
eq(e.value, "here:qwen3.8:27b", "a message this window sent with qwen3.8:27b (its count after the reply) stands as it was sent");
e = entry({ value: null, count: 2 }, [you(), net("deepseek-r1:70b", "FX3", "FX_M3")]);
eq(e.value, null, "nothing to follow is remembered as nothing: this device's own pick");

// The whole of it, as the phone saw Duo test 2: its own pick Best available, the chat's model here.
const phoneKept = "";
const opened = entry(undefined, duo);
eq(value({ own: opened.value, kept: phoneKept, now: "", moved: true }), "here:qwen3.8:27b", "the phone opening Duo test 2 sends its follow-up to qwen3.8:27b");

console.log(`${checks - fails} of ${checks} checks passed`);
if (fails) process.exit(1);
