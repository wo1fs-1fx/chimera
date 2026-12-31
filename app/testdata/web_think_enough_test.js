// Run by think_enough_test.go with Node. While a model thinks, the status line says for how long, and Answer now stands
// beside it where that would end it (web/ask.js). An Ollama model's Thinking picker starts on auto, which sends nothing,
// so its thinking has a limit; a level is sent once you picked it. And what a step says whose thinking was ended.
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const web = (f) => fs.readFileSync(path.join(__dirname, "..", "web", f), "utf8");
const app = web("app.js");
const cut = (from, to) => { const a = app.indexOf(from), b = app.indexOf(to, a); if (a < 0 || b < 0) throw new Error("app.js has moved: " + from); return app.slice(a, b); };
const fn = (name) => { const at = app.indexOf(`function ${name}(`); if (at < 0) throw new Error(`app.js has moved: no ${name}`); return app.slice(at, app.indexOf("\n}\n", at) + 2); };
let fails = 0, checks = 0;
const eq = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };

// ---------- the status line and its button ----------
const said = [], posts = [];
let refuse = null;
const ctx = vm.createContext({ $: (q, el) => el[q], $$: () => [], toast: (s) => said.push(s), S: { asks: [] }, document: {}, Date,
  api: async (m, p) => { posts.push(`${m} ${p}`); if (refuse) throw new Error(refuse); } });
vm.runInContext(fn("fmtDur") + web("ask.js") + "\nObject.assign(this, { runnerLine, thinksNow, syncAnswerNow, answerNow });", ctx);
const thinking = (more) => ({ status: "pending", gen_id: "g1", thinking: "Plan: a fox", content: "", _runner: "Thinking…", _thinkStart: Date.now() - 40000, _canAnswer: true, ...more });
eq(ctx.runnerLine(thinking()), "Thinking… 40 s", "for how long");
eq(ctx.runnerLine(thinking({ _thinkStart: Date.now() - 125000 })), "Thinking… 2 min 5 s", "and for minutes");
eq(ctx.runnerLine(thinking({ _ask: { id: "a" } })), "Waiting for your answer…", "not while it asks you");
eq(ctx.runnerLine(thinking({ _runner: "Writing a call to one of its tools…" })), "Writing a call to one of its tools…", "nor once it writes a call");
eq(ctx.runnerLine(thinking({ content: "A fox", _runner: "Writing here with eyes:12b…" })), "Writing here with eyes:12b…", "nor its answer");
const button = { hidden: true, disabled: true }, el = { ".answer-now": button };
const shown = (m) => { ctx.syncAnswerNow(el, m); return !button.hidden; };
eq([shown(thinking()), button.disabled], [true, false], "Answer now stands there while it thinks");
eq(shown(thinking({ _canAnswer: false })), false, "not for a model that can't be told, or an engine");
eq(shown(thinking({ content: "A" })), false, "not once it answers");
eq(shown(thinking({ _runner: "Writing a call to one of its tools…" })), false, "nor as it writes a call");
eq(shown(thinking({ status: "" })), false, "nor when it's done");
(async () => {
  shown(thinking());
  el._m = thinking();
  await ctx.answerNow(el);
  eq([posts, button.disabled], [["POST /api/chat/g1/answer-now"], true], "a press goes to the reply, once");
  shown(thinking());
  eq(button.disabled, true, "and it stays pressed till its thinking is over");
  refuse = "it isn't thinking any more: its answer is on the way";
  await ctx.answerNow(el);
  eq([said, button.disabled], [[refuse], false], "one that came too late says so");

  // ---------- as the reply's events come ----------
  for (const [needle, what] of [
    ["m._canAnswer = !!ev.can_answer;", "a status says whether Answer now would end it"],
    ["syncAnswerNow(el, m);", "the button goes with each draw"],
    ['case "answer-now": answerNow(el); break;', "its press is heard"],
    ['data-msg-act="answer-now" hidden', "it stands in the status line's row, hidden at first"],
  ]) eq(app.includes(needle), true, what);

  // ---------- what a step says ----------
  const roundHTML = new Function("esc", "fmtDur", "fmtNum", "md", "chi", "CHI_COMPACT", "ownIcon", fn("roundHTML") + "\nreturn roundHTML;")(
    (s) => String(s), (s) => `${Math.round(s)} s`, String, String, () => "", "", () => "");
  const step = (line) => roundHTML({ thinking: "Plan: a fox", think_s: 45, pick_up: line });
  eq(step("[Chimera: that was enough thinking for this step. Go on").includes("It had thought for long enough, so Chimera had it go on from what it had worked out"), true, "ended by the limit");
  eq(step("[Chimera: that was enough thinking for this step, and the person would like").includes("You asked for the answer, so it went on from what it had worked out"), true, "ended by you");
  eq(step("[Chimera: that was enough").includes("Thought for 45 s"), true, "what it thought stays, with its time");

  // ---------- the picker ----------
  const levels = ["off", "low", "medium", "high", "xhigh", "max"], thinks = ["completion", "thinking"];
  const qwen = { name: "qwen4:35b", caps: thinks, think_levels: levels, think_default: "high" }, plain = { name: "qwen3:14b", caps: thinks };
  const store = {}, wrap = { hidden: false };
  const sel = { value: "max", set innerHTML(h) { this.options = [...h.matchAll(/<option value="([^"]*)">([^<]*)</g)].map((x) => [x[1], x[2]]); } };
  const pick = new Function("eng", "om", "selT", "$", "setProp", "esc", "ladderOf", "localStorage", "ollamaThinkLevels",
    cut("  const levels = eng ? eng.thinking || [] : ollamaThinkLevels(om && om.m);", "  fitSelect(selM);"));
  const ollamaThinkLevels = new Function(fn("ollamaThinkLevels") + "\nreturn ollamaThinkLevels;")();
  const draw = (eng, m) => pick(eng, m && { m, old: false }, sel, () => wrap, (o, k, v) => { o[k] = v; }, String, () => null, { getItem: (k) => store[k] || null }, ollamaThinkLevels);
  draw(null, qwen);
  eq([sel.options.map((o) => o[0]), sel.options[0][1], sel.value], [["", ...levels], "Thinking: auto", ""], "it starts on auto, whatever the model before had");
  eq(/On auto it thinks its own way \(high\), for about 45 seconds at most/.test(wrap.title), true, "what auto is");
  store["chimera.think.m:qwen3:14b"] = "on";
  draw(null, plain);
  eq([sel.options.map((o) => o[0]), sel.value], [["", "off", "on"], "on"], "a level you picked stays picked");
  draw(null, qwen);
  eq(sel.value, "", "and doesn't go over to another model");
  draw({ id: "big", model: "engine:big", thinking: ["low", "high"], default_thinking: "high" }, null);
  eq([sel.options.map((o) => o[0]), sel.value], [["low", "high"], "high"], "an engine has its own levels, and no auto");

  // ---------- what a message is sent with ----------
  const els = { "#chk-private": {}, "#sel-think": sel, "#think-wrap": wrap };
  const chatBody = new Function("$", "pickedModel", "engineFor", "offline", "chat", "twinsOn", "hydraOn", "hydraBetter", fn("chatBody") + "\nreturn chatBody;")(
    (q) => els[q], () => ({ model: "qwen4:35b", here: true }), () => null, () => false, { current: "c1" }, () => false, () => false, () => false);
  wrap.hidden = false;
  sel.value = "";
  eq("thinking" in chatBody({}), false, "auto sends nothing, so its thinking has a limit");
  sel.value = "high";
  eq(chatBody({}).thinking, "high", "the level you picked, also the model's own");
  sel.value = "on";
  eq(chatBody({}).thinking, "on", "on, when you picked it");

  console.log(`${checks - fails}/${checks} checks passed`);
  if (fails) process.exit(1);
})();
