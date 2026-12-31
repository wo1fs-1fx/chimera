// Run by chat_think_test.go with Node. The Thinking picker for an Ollama model offers the levels
// its Ollama gives (think_levels, Ollama 0.40.21 and newer: Qwen4's off to max) and starts on auto,
// the model's own setting (web_think_enough_test.js); one level alone is no choice (a model that only
// thinks); with none given it's off and on, or gpt-oss's low to high, as before.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const fn = (name) => {
  const at = app.indexOf(`function ${name}(`);
  if (at < 0) throw new Error(`app.js has moved: no ${name}`);
  return app.slice(at, app.indexOf("\n}\n", at) + 2);
};
const ollamaThinkLevels = new Function(fn("ollamaThinkLevels") + "\nreturn ollamaThinkLevels;")();
const pickers = fn("refreshPickers");
for (const [needle, what] of [
  ["const levels = eng ? eng.thinking || [] : ollamaThinkLevels(om && om.m);", "the picker's levels come from ollamaThinkLevels"],
  ['`<option value="">Thinking: auto</option>`', "the picker of an Ollama model starts on auto"],
  ["On auto it thinks its own way${om.m.think_default ?", "the tooltip names the model's own setting"],
]) if (!pickers.includes(needle)) throw new Error("app.js has moved: " + what);

let fails = 0, checks = 0;
const eq = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };
const thinks = ["completion", "thinking"];
eq(ollamaThinkLevels({ name: "qwen4:35b-a3b", caps: thinks, think_levels: ["off", "low", "medium", "high", "xhigh", "max"], think_default: "high" }),
  ["off", "low", "medium", "high", "xhigh", "max"], "Qwen4's own levels");
eq(ollamaThinkLevels({ name: "qwen3.8:27b", caps: thinks, think_levels: ["off", "low", "medium", "xhigh"], think_default: "medium" }),
  ["off", "low", "medium", "xhigh"], "qwen3.8's own levels");
eq(ollamaThinkLevels({ name: "gemma4:12b", caps: thinks, think_levels: ["off", "on"], think_default: "on" }), ["off", "on"], "off and on as its Ollama says");
eq(ollamaThinkLevels({ name: "qwen3:4b", caps: thinks, think_levels: ["on"], think_default: "on" }), [], "a model that only thinks: no choice");
eq(ollamaThinkLevels({ name: "qwen3:14b", caps: thinks }), ["off", "on"], "an Ollama that says nothing: off and on");
eq(ollamaThinkLevels({ name: "gpt-oss:20b", caps: thinks }), ["low", "medium", "high"], "gpt-oss by its name");
eq(ollamaThinkLevels({ name: "llama3.1:8b", caps: ["completion"], think_levels: ["off", "on"] }), [], "a model that doesn't think");
eq(ollamaThinkLevels(null), [], "no model");
// What a message is sent with: the level picked for an engine, and none for one that has no levels, whose picker is hidden
// with the last model's level still in it.
let twins = false; // Romulus & Remus
const els = { "#chk-private": {}, "#sel-think": { value: "low" }, "#think-wrap": { hidden: false } };
let hydra = false, better = false; // the switch and its option
const chatBody = new Function("$", "pickedModel", "engineFor", "offline", "chat", "twinsOn", "hydraOn", "hydraBetter", fn("chatBody") + "\nreturn chatBody;")(
  (q) => els[q], () => ({ model: "engine:big" }), (m) => m.startsWith("engine:"), () => false, { current: "c1" }, () => twins, () => hydra, () => better);
eq(chatBody({}).thinking, "low", "an engine's level");
els["#think-wrap"].hidden = true;
eq(chatBody({}).thinking, "", "an engine without levels gets none");
eq(chatBody({}).twins, undefined, "Romulus & Remus aren't asked for by themselves");
twins = true;
eq(chatBody({}).twins, true, "and are with their switch on");
// Hydra only adds its two words: the rest goes as it does without it, to an engine as well.
els["#think-wrap"].hidden = false;
const plain = chatBody({ message: "Twelve poems", attachments: [{ upload: "u" }] });
eq(["hydra" in plain, "better" in plain], [false, false], "off, nothing of it is sent");
hydra = true;
const { private: only, ...open } = plain; // with Hydra on, "Only my devices" counts for an engine's chat too: others may do pieces of it
eq(chatBody({ message: "Twelve poems", attachments: [{ upload: "u" }] }), { ...open, hydra: true, better: false }, "on, the same message says so");
better = true;
eq(chatBody({ regenerate: true }), { session_id: "c1", model: "engine:big", target: "", regenerate: true, thinking: "low", twins: true, hydra: true, better: true }, "also one that's written again, with its option");

console.log(`${checks - fails}/${checks} checks passed`);
if (fails) process.exit(1);
