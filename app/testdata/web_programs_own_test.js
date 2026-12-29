// The two ways to work in Blender on the page (web/programs-own.js, with tools.js and programs.js before it as in index.html): run
// by TestThePageHasTwoWaysToWorkInBlender.
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const web = (f) => fs.readFileSync(path.join(__dirname, "..", "web", f), "utf8");
let n = 0, bad = 0;
const check = (what, ok, more) => { n++; if (!ok) { bad++; console.log("FAIL " + what + (more === undefined ? "" : "\n  " + (typeof more === "string" ? more : JSON.stringify(more)))); } };

const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const on = {}, sent = [], said = [];
const node = (o) => ({ addEventListener() {}, contains: () => false, hidden: false, checked: false, open: true, value: "", ...o });
const els = { "#sel-model": node({}), "#chk-task": node({}), "#task-wrap": node({ hidden: true }), "#prompt": node({}), "#cmd-chips": node({}), "#rs-connectors": node({}), "#rail-connectors": node({}), "#settings-programs": node({ hidden: true }) };
let list = [], sess = null;
const open = (more) => ({ id: "blender", name: "Blender", server: "/x/blender-mcp", on: false, open: true, port: 9876, usual_port: 9876, tools: ["blender_list_objects", "execute_blender_code"], tokens: 1200, does: { execute_blender_code: "runs scripts, asking you first" }, ...more });
const own = (more) => ({ id: "blender-own", of: "blender", name: "Blender", server: "/x/blender-mcp", on: false, open: true, tools: ["execute_blender_code", "blender_look"], tokens: 1500, does: { execute_blender_code: "runs scripts in a Blender of its own", blender_look: "sees its scene" }, ...more });
const ctx = vm.createContext({ esc, console, Date, clearTimeout() {}, setTimeout() {}, $: (q) => els[q], chi: (x) => x, toast: (s, wrong) => said.push([s, !!wrong]), localStorage: { getItem: () => null, setItem() {} },
  document: { activeElement: null, addEventListener: (what, f) => { (on[what] = on[what] || []).push(f); } },
  api: async (method, p, body) => { sent.push([method, p, body]); const x = list.find((q) => p === "/api/programs/" + q.id); if (x && body && body.on) x.on = true; return { programs: list }; },
  setHTML: (el, h) => { el._html = h; }, railSoon() {}, refreshPickers() {}, awake: () => true, view: "chat", rail: { open: true },
  chat: { current: null, workIn: [], toolsHere: false, sess: null, files: [] }, attachFits: () => true, railSess: () => sess, offline: () => false, chatWeb: () => true,
  engineFor: () => undefined, shortModel: (s) => s, sessFields: (s) => s, loadSessFields: async (id) => { sent.push(["LOAD", id]); }, lrCards: () => [], renderCalls() {},
  pickedModel: (v = els["#sel-model"].value) => { const h = /^here:(.+)$/.exec(v); return h ? { model: h[1], here: true } : { model: v }; }, ollamaThinkLevels: () => [], ollamaModels: () => ctx.S.ollama.models,
  S: { settings: {}, ollama: { models: [{ name: "tiny:4b", caps: ["tools"] }, { name: "eyes:12b", caps: ["tools"] }] },
    ollama_tools: { set: 17, names: ["read_file"], tokens: 900, note_tokens: 1500, see_names: ["read_file"], see_tokens: 1000, see_note_tokens: 1700, best: "eyes:12b", models: { "tiny:4b": { window: 65536, small: true }, "eyes:12b": { window: 32768 } } } } });
for (const f of ["tools.js", "programs.js", "programs-own.js"]) vm.runInContext(web(f), ctx);
vm.runInContext("Object.assign(this, { programs, loadPrograms, programNames, programWords, programTokens, programsSwitchHTML, setWorkIn, renderProgramsSettings, toolsEngine, programsReach })", ctx);
const settle = () => new Promise((r) => setImmediate(r));
const change = async (sel, el) => { for (const f of on.change) await f({ target: { ...el, closest: (q) => (q === sel ? el : null) } }); await settle(); };
const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);
const box = (eng) => ctx.programsSwitchHTML(eng);
const has = (l) => { list = l; return ctx.loadPrograms(); };

(async () => {
  els["#sel-model"].value = "here:tiny:4b";
  await has([open(), own()]);
  let h = box();
  check("one switch for both ways", h.split("data-work-in").length === 2 && h.includes('data-work-in="blender"') && !h.includes("data-work-way"), h);
  check("and what it would do", h.includes("tiny:4b can then build in a Blender of its own, held to this chat's folder, or in the one you have open. Small models often"), h);
  await has([open({ open: false }), own()]);
  check("Blender needn't be open for that", !box().includes("isn't open"), box());

  // on: with one of its own
  await change("[data-work-in]", { dataset: { workIn: "blender" }, checked: true });
  check("it goes on with one of its own", same(ctx.chat.workIn, ["blender-own"]) && sent.some((s) => s[0] === "POST" && s[1] === "/api/programs/blender-own" && s[2].on), [sent, ctx.chat.workIn]);
  h = box();
  check("the switch is on, and says so", /<input type="checkbox" data-work-in="blender" checked>/.test(h) && h.includes("tiny:4b builds in a Blender of this chat's own."), h);
  check("with the two ways under it", /data-work-way="blender-own" checked>/.test(h) && /data-work-way="blender">/.test(h) && h.includes("there's nothing to approve") && h.includes("It asks you before it changes anything."), h);
  check("its tools are that way's", same(ctx.programNames({ tools: true }), ["execute_blender_code", "blender_look"]) && same(ctx.programWords("execute_blender_code"), ["runs scripts in a Blender of its own", true]) && ctx.programTokens(null) === 1500);
  check("and all it has, with nothing else on", ctx.toolsEngine().only_programs === true);
  check("which reaches the chat's folder alone", ctx.programsReach() === "Its scripts reach this chat's folder and nothing else of yours.", ctx.programsReach());
  await has([open({ port: 9877 }), own({ on: true })]);
  check("the open one's port is nothing to it", !box().includes("9877"), box());

  // the other way, and back
  sent.length = 0;
  await change("[data-work-way]", { dataset: { workWay: "blender" }, checked: true });
  check("the open one instead", same(ctx.chat.workIn, ["blender"]) && sent.some((s) => s[1] === "/api/programs/blender"), [sent, ctx.chat.workIn]);
  h = box();
  check("whose scripts reach everything", ctx.programsReach() === "Its scripts can still read, change and delete files here, as you could.", ctx.programsReach());
  check("on the port that was set", h.includes("It's the Blender on port 9877, set in Settings, Advanced."), h);
  await has([open({ on: true, open: false }), own({ on: true })]);
  h = box();
  check("which has to be open", h.includes("Blender isn't open") && /data-work-way="blender" checked>/.test(h) && same(ctx.programWords("execute_blender_code"), ["runs scripts, asking you first", false]), h);
  await change("[data-work-way]", { dataset: { workWay: "blender-own" }, checked: true });
  check("one or the other, never both", same(ctx.chat.workIn, ["blender-own"]), ctx.chat.workIn);
  await change("[data-work-in]", { dataset: { workIn: "blender" }, checked: false });
  check("and off is off", same(ctx.chat.workIn, []) && !box().includes(" checked"), ctx.chat.workIn);

  // a chat that's there
  sess = { id: "s1", work_in: ["blender"] }; sent.length = 0;
  await change("[data-work-way]", { dataset: { workWay: "blender-own" }, checked: true });
  check("an open chat keeps the way", same(sent[0], ["PATCH", "/api/sessions/s1", { work_in: ["blender-own"] }]) && same(sess.work_in, ["blender-own"]), sent);

  // where it can't be had
  sess = null; ctx.chat.workIn = [];
  await has([open(), own({ why: "it takes Blender 5.1 or newer, and this is <5.0>" })]);
  check("then the switch is for the open one alone", box().includes("tiny:4b can then see what's in the scene you have open"), box());
  await change("[data-work-in]", { dataset: { workIn: "blender" }, checked: true });
  h = box();
  check("and says why not the other", same(ctx.chat.workIn, ["blender"]) && /data-work-way="blender-own" disabled>/.test(h) && h.includes("Not here: it takes Blender 5.1 or newer, and this is &lt;5.0&gt;."), h);
  await has([open(), own({ on: true, why: "Blender's MCP add-on isn't installed" })]);
  ctx.chat.workIn = ["blender-own"];
  check("a chat that had one is told", box().includes("It can't have a Blender of its own any more: Blender&#39;s MCP add-on isn&#39;t installed."), box());
  await has([open({ server: undefined, open: false }), own({ on: false, server: undefined, why: "x" })]);
  check("its server gone, it can still be switched off", /data-work-in="blender" checked>/.test(box()), box());
  await change("[data-work-in]", { dataset: { workIn: "blender" }, checked: false });
  check("and is", same(ctx.chat.workIn, []), ctx.chat.workIn);
  ctx.chat.workIn = ["blender"];
  await has([open({ on: true })]);
  check("an older Chimera that has only the one shows no ways", !box().includes("data-work-way") && box().includes(" checked"), box());

  // Settings: no port for what listens on one of its own
  await has([open(), own()]);
  ctx.renderProgramsSettings();
  check("one port in Settings", els["#settings-programs"]._html.split("data-program-port").length === 2, els["#settings-programs"]._html);
  check("it's loaded after what it uses", /programs\.js"[\s\S]*programs-own\.js"/.test(web("index.html")));

  if (bad) { console.log(`${bad} of ${n} failed`); process.exit(1); }
  console.log(`${n} checks passed`);
})();
