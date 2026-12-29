// "Work in Blender" on the page (web/programs.js, with web/tools.js before it as in index.html): run by
// TestThePageHasASwitchForBlender.
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const web = (f) => fs.readFileSync(path.join(__dirname, "..", "web", f), "utf8");
let n = 0, bad = 0;
const check = (what, ok, more) => { n++; if (!ok) { bad++; console.log("FAIL " + what + (more === undefined ? "" : "\n  " + (typeof more === "string" ? more : JSON.stringify(more)))); } };

const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const on = {}, sent = [], said = [], timers = [];
const node = (o) => ({ addEventListener() {}, contains: () => false, focus() {}, hidden: false, checked: false, open: true, value: "", ...o });
const els = { "#sel-model": node({}), "#chk-task": node({}), "#task-wrap": node({ hidden: true }), "#prompt": node({}), "#cmd-chips": node({}), "#rs-connectors": node({}), "#rail-connectors": node({ _html: "as it was" }), "#settings-programs": node({ hidden: true }) };
let answer = () => ({}), sess = null, rails = 0, pickers = 0, clock = 1e6, awake = true;
const blender = (more) => ({ id: "blender", name: "Blender", server: "/x/blender-mcp", on: false, open: true, port: 9876, usual_port: 9876, does: { blender_list_objects: "lists what's in the scene", execute_blender_code: "runs scripts, asking you first" }, ...more });
const ctx = vm.createContext({ esc, console, URLSearchParams, Date: { now: () => clock }, clearTimeout() { timers.length = 0; }, setTimeout: (f, ms) => { timers.push([f, ms]); return timers.length; },
  $: (q) => els[q], chi: (x) => x, toast: (s, wrong) => said.push([s, !!wrong]), localStorage: { getItem: () => null, setItem() {} },
  document: { activeElement: null, addEventListener: (what, f) => { (on[what] = on[what] || []).push(f); } },
  api: async (method, p, body) => { sent.push([method, p, body]); return answer(method, p, body); },
  setHTML: (el, h) => { el._html = h; }, railSoon: () => { rails++; }, refreshPickers: () => { pickers++; }, awake: () => awake, view: "chat", rail: { open: true },
  chat: { current: null, workIn: [], toolsHere: false, sess: null, files: [] }, attachFits: () => true, railSess: () => sess, offline: () => false, chatWeb: () => true,
  engineFor: () => undefined, shortModel: (s) => s.replace(/^hf\.co\/[^/]+\//, ""), sessFields: (s) => s, loadSessFields: async (id) => { sent.push(["LOAD", id]); }, lrCards: () => [], renderCalls() {},
  pickedModel: (v = els["#sel-model"].value) => { const d = /^dev:([^:]+):(.+)$/.exec(v); if (d) return { model: d[2], device: d[1], target: d[1] }; const h = /^here:(.+)$/.exec(v); return h ? { model: h[1], here: true } : { model: v }; },
  ollamaThinkLevels: () => [], ollamaModels: () => ctx.S.ollama.models,
  S: { settings: {}, ollama: { models: [{ name: "tiny:4b", caps: ["tools"] }, { name: "eyes:12b", caps: ["tools", "vision"] }, { name: "plain<b>:30b", caps: [] }] },
    ollama_tools: { set: 17, names: ["read_file", "write_file"], tokens: 900, note_tokens: 1500, see_names: ["read_file", "look_at"], see_tokens: 1000, see_note_tokens: 1700, best: "eyes:12b",
      models: { "tiny:4b": { window: 65536, small: true }, "eyes:12b": { window: 32768 }, "plain<b>:30b": { why: "can't use tools" } } } } });
for (const f of ["tools.js", "programs.js"]) vm.runInContext(web(f), ctx);
vm.runInContext("Object.assign(this, { programs, loadPrograms, chatWorkIn, chatPrograms, programsAwaited, programNames, programWords, programTokens, programsSwitchHTML, setWorkIn, renderProgramsSettings, toolsEngine })", ctx);
const box = (eng, task) => ctx.programsSwitchHTML(eng, task);
const pick = (v) => { els["#sel-model"].value = v; };
const change = async (sel, el) => { for (const f of on.change) await f({ target: { ...el, closest: (q) => (q === sel ? el : null) } }); await settle(); };
const settle = () => new Promise((r) => setImmediate(r));
const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);

(async () => {
  pick("here:tiny:4b");
  check("nothing before it's known what's here", box() === "" && ctx.chatPrograms().length === 0);
  await settle();
  check("and it's asked for", same(sent, [["GET", "/api/programs", undefined]]), sent);
  answer = () => ({ programs: [blender({ server: undefined, open: false })] });
  await ctx.loadPrograms();
  check("no switch where its server isn't on this computer", box() === "" && timers.length === 0);

  // off, with what it would do
  answer = () => ({ programs: [blender()] });
  await ctx.loadPrograms();
  let h = box();
  check("the switch is there, and off", /<input type="checkbox" data-work-in="blender"><span>Work in Blender<\/span>/.test(h) && h.includes("tiny:4b can then see what's in the scene you have open, and build in it once you say yes. Small models often get this wrong"), h);
  check("not for a long task", box(undefined, true) === "");
  check("it's looked at again every few seconds while it can be seen", timers.length === 1 && timers[0][1] === 5000, timers.map((t) => t[1]));
  sent.length = 0; clock += 5000; awake = false;
  await timers[0][0](); await settle();
  check("but not while nobody can see it", sent.length === 0, sent);
  awake = true;
  await timers[0][0](); await settle();
  check("and then it is", same(sent, [["GET", "/api/programs", undefined]]) && timers.length === 1, sent);
  answer = () => ({ programs: [blender({ open: false })] });
  await ctx.loadPrograms();
  h = box();
  check("nothing is said of the usual port", !h.includes("on port"), h);
  check("Blender closed, or its add-on off", h.includes("Blender isn't open, or its MCP add-on is off.</span> Open it, and switch the add-on on in its Preferences, under Add-ons.") && !h.includes(" disabled"), h);
  answer = () => ({ programs: [blender({ tools: ["blender_list_objects", "execute_blender_code"], tokens: 1200 })] });
  await ctx.loadPrograms();

  // for whom it isn't
  pick("dev:abc:tiny:4b"); h = box();
  check("a model on another computer", h.includes(" disabled") && h.includes("It's for models on this computer: the one you've picked runs on another."), h);
  pick("here:plain<b>:30b"); h = box();
  check("a model that can't use tools", h.includes(" disabled") && h.includes("plain&lt;b&gt;:30b can&#39;t use tools. eyes:12b can: pick it in Model.") && !h.includes("<b>:"), h);
  h = box({ id: "big", name: "Big <one>", tools: false });
  check("nor an engine that can't", h.includes(" disabled") && h.includes("Big &lt;one&gt; can't use tools here."), h);
  h = box({ id: "big", name: "Big", tools: true });
  check("an engine that can", !h.includes(" disabled") && h.includes("Big can then see what's in the scene you have open"), h);
  pick(""); h = box();
  check("Best available names the one here", h.includes("Best available, eyes:12b here, can then see") && !h.includes("Small models"), h);
  pick("here:tiny:4b");

  // switched on for the chat that isn't made yet: the yes goes to Chimera, and the message says so
  sent.length = 0;
  answer = (method) => ({ programs: [blender({ on: method === "POST" || sent.some((s) => s[0] === "POST"), tools: ["blender_list_objects", "execute_blender_code"], tokens: 1200 })] });
  await change("[data-work-in]", { dataset: { workIn: "blender" }, checked: true });
  check("switched on", same(sent, [["POST", "/api/programs/blender", { on: true }], ["GET", "/api/programs", undefined]]) && same(ctx.chat.workIn, ["blender"]) && pickers === 1 && els["#rail-connectors"]._html === "", sent);
  h = box();
  check("and says what it does by itself", h.includes(" checked") && h.includes("tiny:4b sees what's in the scene you have open by itself, and asks you before it changes anything there."), h);
  const e = ctx.toolsEngine();
  check("with nothing else on it has that program's tools alone", e && e.only_programs && e.tools && e.tool_names.length === 0 && e.tool_tokens === 0 && e.context === 65536, e);
  check("which are named", same(ctx.programNames(e), ["blender_list_objects", "execute_blender_code"]) && same(ctx.programNames({ tools: false }), []));
  check("in words", same(ctx.programWords("execute_blender_code"), ["runs scripts, asking you first", true]) && ctx.programWords("read_file") === null);
  check("nothing is waited for once they're known", ctx.programsAwaited().length === 0);
  ctx.programs.list[0].tools = undefined;
  check("and until then the next message is", same(ctx.programsAwaited().map((p) => p.name), ["Blender"]));
  sess = { id: "e", work_in: ["blender"], start: { programs: [{ id: "blender" }] } };
  check("but not one of a chat that has them", ctx.programsAwaited().length === 0);
  sess = null; ctx.programs.list[0].tools = ["blender_list_objects", "execute_blender_code"];
  check("and counted, until the chat has them itself", ctx.programTokens(null) === 1200 && ctx.programTokens({ start: { programs: [{ id: "blender" }] } }) === 0);
  ctx.chat.toolsHere = true;
  check("with Let it use this computer on they come beside the others", ctx.toolsEngine().only_programs === undefined && same(ctx.toolsEngine().tool_names, ["read_file", "write_file"]));
  ctx.chat.toolsHere = false;
  sent.length = 0;
  await ctx.setWorkIn("blender", false);
  check("off again asks nothing of Chimera", sent.length === 0 && same(ctx.chat.workIn, []) && ctx.toolsEngine() === null, sent);
  await ctx.setWorkIn("blender", true);
  check("a program that has the yes isn't switched on again", !sent.some((s) => s[0] === "POST") && same(ctx.chat.workIn, ["blender"]), sent);
  ctx.chat.workIn = [];

  // an open chat's own
  sess = { id: "a b", work_in: [] }; sent.length = 0;
  answer = () => ({ programs: [blender({ on: true })] });
  await ctx.setWorkIn("blender", true);
  check("an open chat keeps it", same(sent.slice(0, 2), [["PATCH", "/api/sessions/a%20b", { work_in: ["blender"] }], ["LOAD", "a b"]]) && same(sess.work_in, ["blender"]) && same(ctx.chat.workIn, []), sent);
  check("and says that it asks", box().includes("tiny:4b sees what's in the scene you have open by itself, and asks you"), box());
  sess.allowed = [{ kind: "program", what: "blender: /x/blender-mcp, port 9876", words: "Work in Blender without asking" }]; sess.free_in = ["blender"];
  check("or that it needn't, once you've allowed it for the chat", box().includes("tiny:4b works in the scene you have open without asking: you allowed that for this chat."), box());
  sess.free_in = [];
  check("or that it asks again, where that yes doesn't hold", box().includes("asks you before it changes anything there: your yes for this chat was for another Blender, or from before it read the web."), box());
  sent.length = 0;
  await ctx.loadPrograms();
  check("the chat is read again when Blender is at another place, and only then", !sent.some((s) => s[0] === "LOAD"), sent);
  answer = () => ({ programs: [blender({ on: true, port: 9881 })] });
  await ctx.loadPrograms();
  check("since a yes was for the other one", sent.filter((s) => s[0] === "LOAD").length === 1, sent);
  check("and Session says which one it is", box().includes("It's the Blender on port 9881, set in Settings, Advanced."), box());
  answer = () => { throw new Error("switch on Work in Blender on the computer itself the first time"); };
  sess = { id: "c", work_in: [] }; said.length = 0;
  await ctx.setWorkIn("blender", true);
  check("one that's refused says why and stays off", same(said, [["switch on Work in Blender on the computer itself the first time", true]]) && same(sess.work_in, []) && !box().includes(" checked"), said);
  answer = () => ({ programs: [blender({ server: undefined, open: false })] });
  sess = { id: "d", work_in: ["blender"] };
  await ctx.loadPrograms();
  check("its server gone from this computer since", box().includes("Blender's own server for this (MCP) isn't on this computer any more.") && box().includes(" checked") && !box().includes(" disabled") && ctx.chatPrograms().length === 0, box());
  sess.work_in = [];
  check("and once it's switched off there, there's nothing to say", box() === "", box());

  // Settings, Advanced: the port
  ctx.renderProgramsSettings();
  check("no panel without its server", els["#settings-programs"].hidden && els["#settings-programs"]._html === "");
  answer = () => ({ programs: [blender({ port: 9881 })] });
  await ctx.loadPrograms();
  h = els["#settings-programs"]._html;
  check("the port it listens on", !els["#settings-programs"].hidden && h.includes("Blender's port") && h.includes('data-program-port="blender" value="9881"'), h);
  sent.length = 0; said.length = 0;
  const field = { dataset: { programPort: "blender" }, value: "9882" };
  answer = () => ({ programs: [blender({ port: 9882 })] });
  await change("[data-program-port]", field);
  check("is changed", same(sent, [["POST", "/api/programs/blender", { port: 9882 }]]) && same(said, [["Saved", false]]) && field.value === 9882, [sent, said]);
  answer = () => { throw new Error("a port is a number from 1024 to 65535"); };
  field.value = "80";
  await change("[data-program-port]", field);
  check("or, when it can't be, says why and stands as it was", same(said[1], ["a port is a number from 1024 to 65535", true]) && field.value === 9882, said);

  // what app.js does with it: the chat's own, off in a new one, sent with a new chat's first message alone
  const app = web("app.js"), has = (what, re) => check(what, re.test(app));
  has("a new chat begins with it off", /^function newChat\([\s\S]{0,600}chat\.workIn = \[\];/m);
  has("a new chat's first message says so", /if \(!chat\.current\) \{[^\n]*if \(\(chat\.workIn \|\| \[\]\)\.length\) b\.work_in = chat\.workIn;/);
  check("a claim put right without an order isn't said to be one", app.indexOf('startsWith("[Chimera: nothing was changed in ")') > 0 && app.indexOf('startsWith("[Chimera: nothing was changed in ")') < app.indexOf('startsWith("[Chimera: nothing was changed")'));
  has("a message that waits for them says so", /programsAwaited\(\)\.length\) waitLine\(live, el, `Getting \$\{listWords\(/);
  has("an open chat's is read with it", /work_in: sess\.work_in \|\| \[\], free_in: sess\.free_in \|\| \[\]/);
  has("a model with nothing else isn't said to be kept from the files", /only_programs \? "It has no other tools on this computer[^"]*Its scripts can still read, change and delete files here/);
  check("it's loaded after what it uses", /app\.js"[\s\S]*tools\.js"[\s\S]*programs\.js"/.test(web("index.html")));
  check("a yes or a port from another window comes by itself", /programs: \{ on: [^\n]*loadPrograms\(\)/.test(web("live.js")) && /programs: \["programs"\]/.test(web("live.js")));

  if (bad) { console.log(`${bad} of ${n} failed`); process.exit(1); }
  console.log(`${n} checks passed`);
})();
