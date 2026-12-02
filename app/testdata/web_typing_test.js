// Run by engine_typing_start_test.go with Node. When typing in the message box starts the
// picked engine (typingStartFor in web/app.js): a stopped engine typed to with a real message
// starts; the same with "remember that …" (which goes to the memory, see send()), too few
// letters, another engine up, a stop by hand, files that are looked at first, or a start in
// the last five minutes doesn't. Pictures for an engine that sees them itself (chatSees,
// engine_pictures.go) don't hold it back: they're copies that load nothing.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const extLine = app.split("\n").find((l) => l.startsWith("const MODEL_EXT = "));
const from = app.indexOf("function typingStartFor("), to = app.indexOf("function startEngineAsTyping(");
if (!extLine || from < 0 || to < from) throw new Error("app.js has moved: typingStartFor isn't where this check looks");
const { typingStartFor, chatSees } = new Function(extLine + "\n" + app.slice(from, to) + "\nreturn { typingStartFor, chatSees };")();

// Both callers pass the chat's sight, read from app.js so they can't drift: the engine line's
// "starts as you type to it" and the start itself.
const wouldLine = app.split("\n").find((l) => l.startsWith("const typingWould = "));
const startFn = app.slice(to, app.indexOf("\n}\n", to));
if (!wouldLine || !wouldLine.includes("chatSees(e)") || !/typingStartFor\([^\n]*chatSees\(eng\)\)/.test(startFn)) throw new Error("app.js has moved: typingWould or startEngineAsTyping doesn't pass chatSees");

// send()'s own rule for a line that goes to the memory, read from app.js so the two can't drift.
const memLine = app.split("\n").find((l) => l.includes("/^remember that\\s+\\S/i.test(text)"));
if (!memLine) throw new Error("app.js has moved: send()'s \"remember that\" rule isn't where this check looks");
const toMemory = (text) => text.length <= 280 && !text.includes("\n") && /^remember that\s+\S/i.test(text);

let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };

const stopped = (id, more = {}) => ({ id, status: "stopped", ...more });
const tools = { describe: "qwen3.8:27b", turntables: true };
const on = { describeOff: false, turnOff: false };
const now = 10 * 60e3;
const decide = (text, o = {}) => {
  const eng = "eng" in o ? o.eng : stopped("ds");
  const engines = o.engines || (eng ? [eng, stopped("qwen")] : [stopped("qwen")]);
  return typingStartFor(engines, eng, text, o.files || [], o.tools || tools, o.switches || on, o.starts || {}, o.now || now, !!o.busy, !!o.sees);
};

// A real message starts it from its third letter.
check(decide("mak") === "ds", "three letters of a message start the engine");
check(decide("ma") === "", "two letters don't");
check(decide("   ab   ") === "", "spaces don't count as letters");
check(decide("make a page about owls") === "ds", "a message starts it");
check(decide("a long message\nwith a second line") === "ds", "two lines start it");

// "remember that …", typed a letter at a time, never starts it: not on its way there, not once it's one.
const memo = "remember that I keep scenes in metres";
for (let i = 1; i <= memo.length; i++) {
  const typed = memo.slice(0, i);
  check(decide(typed) === "", `"${typed}" doesn't start it`);
}
check(toMemory(memo), "the whole line goes to the memory by send()'s rule");
check(decide("Remember That the bucket is 2 m wide") === "", "in any case");
check(decide("remind me") === "ds", "words that only start like it do start it");
check(decide("remember the owls") === "ds", "\"remember\" without \"that\" isn't for the memory, so it starts");
check(!toMemory("remember the owls"), "and send() sends it to the model");
const long = "remember that " + "x".repeat(280);
check(!toMemory(long) && decide(long) === "ds", "past 280 letters it goes to the model, so typing starts it");
check(!toMemory("remember that a\nb") && decide("remember that a\nb") === "ds", "a second line goes to the model, so typing starts it");

// Not when it isn't stopped, was stopped by hand, or another engine is up.
for (const status of ["starting", "ready", "stopping", "error", "missing"]) {
  check(decide("make a page", { eng: { id: "ds", status } }) === "", `not when it's ${status}`);
}
check(decide("make a page", { eng: stopped("ds", { hand_stop: true }) }) === "", "not after a stop by hand");
for (const status of ["starting", "ready", "stopping"]) {
  const eng = stopped("ds");
  check(decide("make a page", { eng, engines: [eng, { id: "qwen", status }] }) === "", `not while another engine is ${status}`);
}
{
  const eng = stopped("ds");
  check(decide("make a page", { eng, engines: [eng, { id: "kimi", status: "error" }] }) === "ds", "another engine in error doesn't hold it back");
}
check(decide("make a page", { eng: null }) === "", "not for a model that isn't an engine");
check(decide("make a page", { busy: true }) === "", "not while this chat's reply is being written");

// Not with a picture to describe or a 3D model to turn attached: those are done first, with the memory free.
const pic = [{ path: "logo.png" }], obj = [{ path: "machines/x.obj" }], glb = [{ path: "x.glb" }], txt = [{ path: "notes.txt" }];
check(decide("use this logo", { files: pic }) === "", "not with a picture to describe");
check(decide("use this logo", { files: [{ path: "Photos/IMG_1.HEIC" }] }) === "", "a picture in capitals too");
check(decide("use this logo", { files: pic, switches: { describeOff: true, turnOff: false } }) === "ds", "with Describe pictures off, it starts");
check(decide("use this logo", { files: pic, tools: { turntables: true } }) === "ds", "with no vision model to describe it, it starts");
check(decide("spin this", { files: obj }) === "", "not with a model to turn");
check(decide("spin this", { files: glb }) === "", "a GLB is turned too");
check(decide("spin this", { files: obj, switches: { describeOff: false, turnOff: true } }) === "ds", "with Turntables off, it starts");
check(decide("spin this", { files: obj, tools: { describe: "qwen3.8:27b" } }) === "ds", "with no Blender for turntables, it starts");
check(decide("read these notes", { files: txt }) === "ds", "text files don't hold it back");
check(decide("use this drawing", { files: [{ path: "art.psd" }] }) === "", "a Photoshop file is described too");
const pasted = (type) => [{ path: "pasted", file: { type } }];
check(decide("what is this", { files: pasted("image/png") }) === "", "a pasted picture with no name, by its type");
check(decide("what is this", { files: pasted("image/svg+xml") }) === "ds", "an SVG isn't looked at by the vision model, so it doesn't hold it back");
check(decide("use this logo", { files: [{ path: "logo.svg" }] }) === "ds", "nor an SVG by its name");

// An engine that sees is shown the pictures themselves (engine_pictures.go): copies made with
// no model loaded, so they don't hold it back; a 3D model's turntable still does (Blender first).
check(decide("use this logo", { files: pic, sees: true }) === "ds", "a picture for an engine that sees starts it");
check(decide("what is this", { files: pasted("image/png"), sees: true }) === "ds", "a pasted picture too");
check(decide("use this", { files: [{ path: "Photos/IMG_1.HEIC" }, { path: "art.psd" }], sees: true }) === "ds", "a HEIC and a Photoshop file too");
check(decide("use this logo", { files: pic, sees: true, tools: { turntables: true } }) === "ds", "with no vision model here");
check(decide("spin this", { files: pic.concat(obj), sees: true }) === "", "a model to turn still holds it back");
check(decide("spin this", { files: pic.concat(obj), sees: true, switches: { describeOff: false, turnOff: true } }) === "ds", "with Turntables off, it starts");
check(decide("use this logo", { files: pic, sees: false }) === "", "a chat that doesn't see (an older one on the same engine): as before");

// Whose pictures go to the engine itself: the chat's own sight, as Go decides it (engineSend).
const qwen = { id: "qw", sees: true };
check(!chatSees(null, null) && !chatSees({ id: "ds" }, null), "no engine, or one that doesn't see");
check(chatSees(qwen, null), "a new chat with an engine that sees");
check(!chatSees(qwen, { legacy: true }), "not a chat from before notes, until it's updated");
check(!chatSees(qwen, { note_for: "qw", sees: false }), "not a chat begun with it before it could see");
check(chatSees(qwen, { note_for: "qw", sees: true }), "a chat begun with it seeing");
check(chatSees(qwen, { note_for: "ds", sees: false }), "a chat moving to it from another engine starts seeing");
check(chatSees(qwen, { note_for: "" }), "a chat that never went to an engine");
check(!chatSees({ id: "qw", sees: false, no_sight: "its vision projector isn't there" }, { note_for: "qw", sees: true }), "not while it can't see");

// Once per engine in five minutes from this page.
check(decide("make a page", { starts: { ds: now - 60e3 } }) === "", "not a minute after this page started it");
check(decide("make a page", { starts: { ds: now - 5 * 60e3 } }) === "ds", "again five minutes later");
check(decide("make a page", { starts: { qwen: now - 60e3 } }) === "ds", "another engine's start doesn't count");

console.log(`${checks - fails} of ${checks} checks passed`);
process.exit(fails ? 1 : 0);
