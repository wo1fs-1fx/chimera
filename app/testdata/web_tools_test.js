// Tools for a model in Ollama (web/tools.js): run by TestThePageLetsAModelUseThisComputer.
"use strict";
const fs = require("fs"), vm = require("vm");
let n = 0, bad = 0;
const check = (what, ok, more) => { n++; if (!ok) { bad++; console.log("FAIL " + what + (more ? "\n  " + more : "")); } };

const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const kept = new Map(), sent = [], said = [], on = {};
let answer = () => ({}), fits = true, off = false, sess = null, drawn = 0, web = true, runs = [];
const node = (o) => ({ addEventListener(what, f) { (on[o.id + ":" + what] = on[o.id + ":" + what] || []).push(f); }, focus() {}, hidden: false, checked: false, value: "", ...o });
const els = { "#sel-model": node({ id: "model" }), "#prompt": node({ id: "prompt" }), "#cmd-chips": node({ id: "chips" }) };
const ctx = vm.createContext({ esc, console, setTimeout, clearTimeout,
  $: (q) => els[q], chi: (x) => `<i>${x}</i>`, toast: (s) => said.push(s),
  localStorage: { getItem: (k) => (kept.has(k) ? kept.get(k) : null), setItem: (k, v) => kept.set(k, v) },
  document: { addEventListener: (what, f) => { (on["doc:" + what] = on["doc:" + what] || []).push(f); } },
  api: async (method, path, body) => { sent.push([method, path, body]); return answer(method, path, body); },
  chat: { current: null, toolsHere: undefined, sess: null, files: [] }, attachFits: () => fits, railSess: () => sess, offline: () => off, chatWeb: () => web,
  engineFor: (v) => (v === "engine:big" ? { id: "big" } : undefined), shortModel: (s) => s.replace(/^hf\.co\/[^/]+\//, ""),
  pickedModel: (v = els["#sel-model"].value) => { const d = /^dev:([^:]+):(.+)$/.exec(v); if (d) return { model: d[2], device: d[1], target: d[1] }; const h = /^here:(.+)$/.exec(v); return h ? { model: h[1], here: true } : { model: v }; },
  ollamaThinkLevels: (m) => (m.caps.includes("thinking") ? ["off", "low"] : []), sessFields: (s) => s, loadSessFields: async (id) => { sent.push(["LOAD", id]); },
  lrCards: () => runs, renderCalls: () => { drawn++; }, refreshPickers: () => {}, ollamaModels: () => (ctx.S.ollama.status === "starting" ? ctx.S.ollama.known : ctx.S.ollama.models) || [],
  S: { settings: { web_search: { on: true } }, ollama: { models: [{ name: "tiny:4b", caps: ["tools"] }, { name: "hf.co/x/eyes:12b", caps: ["tools", "vision", "thinking"], think_default: "low" }, { name: "plain<b>:30b", caps: [] }] },
    ollama_tools: { set: 13, names: ["list_files", "read_file", "run_script", "web_search"], tokens: 900, note_tokens: 1500, see_names: ["list_files", "look_at", "run_script", "web_search"], see_tokens: 1000, see_note_tokens: 1700, best: "hf.co/x/eyes:12b",
      models: { "tiny:4b": { window: 65536, small: true }, "hf.co/x/eyes:12b": { window: 32768 }, "plain<b>:30b": { why: "can't use tools" } } } } });
const app = fs.readFileSync(require("path").join(require("path").dirname(process.argv[2]), "app.js"), "utf8"), chips = ["chipsNot", "chipNot", "chipNever", "chipsGoTo"]; // what app.js keeps of a chip's "Not in this chat"
vm.runInContext(chips.map((x) => app.split("\n").find((l) => l.startsWith(`const ${x} = `))).join("\n") + "\nObject.assign(this, { chipsGoTo });", ctx);
vm.runInContext(fs.readFileSync(process.argv[2], "utf8") + "\nObject.assign(this, { toolsHint, chatTools, toolsModel, toolsEngine, toolsSwitchHTML, setTools, toolsHintHTML, toolsFilesNeed });", ctx);
const pick = (v) => { els["#sel-model"].value = v; };
const fire = async (what, e = {}) => { for (const f of on[what] || []) await f(e); };
const settle = (ms = 5) => new Promise((r) => setTimeout(r, ms));
const box = () => ctx.toolsSwitchHTML();

(async () => {
  check("off until it's switched on", ctx.chatTools() === false && ctx.toolsEngine() === null);
  pick("here:tiny:4b");
  let h = box();
  check("the switch, off, with what it would let it do", h.includes("<span>Let it use this computer</span>") && !h.includes(" checked") && !h.includes(" disabled")
    && h.includes("tiny:4b can then read and write files in this chat's folder, run small scripts and look things up. Anywhere else on this computer it asks you first. Small models often get this wrong: look at what it changed."), h);
  web = false;
  check("nothing to look up with the web off", box().includes("in this chat's folder and run small scripts. Anywhere"));
  web = true;
  const names = ctx.S.ollama_tools.names;
  ctx.S.ollama_tools.names = [...names, "organize_files", "run_command", "computer"];
  check("what it does by itself, and what it asks about", box().includes("tiny:4b can then read, write, move and delete files in this chat's folder, run small scripts and look things up. It asks you before it goes to other folders, runs commands, opens apps or reads your screen or clipboard. Small models"), box());
  ctx.S.ollama_tools.names = [...names, "make_assets", "ask_computer"];
  check("what it has others do", box().includes("run small scripts, look things up, have pictures and 3D models made and ask your other computers' models. Anywhere"), box());
  ctx.S.ollama_tools.names = ["read_file", "write_file"];
  check("with little to do it with", box().includes("can then read and write files in this chat's folder. Anywhere else on this computer it asks you first."), box());
  ctx.S.ollama_tools.names = names;
  pick("");
  check("Best available names the one it uses", box().includes("Best available, eyes:12b here, can then read") && !box().includes("Small models"));
  pick("here:plain<b>:30b");
  h = box();
  check("a model that can't", h.includes(" disabled") && h.includes("plain&lt;b&gt;:30b can&#39;t use tools. eyes:12b can use them: pick it in Model.") && !h.includes("<b>:"), h);
  pick("dev:abc:tiny:4b");
  check("a model on another computer", box().includes(" disabled") && box().includes("It's for models on this computer: the one you've picked runs on another."));
  pick("engine:big");
  check("an engine isn't one of them", ctx.toolsModel() === null && ctx.toolsFilesNeed() === "");
  pick("");
  ctx.hydraOn = () => true;
  check("with Hydra on it's there as without: most messages are one computer's", ctx.toolsModel() !== null);
  off = true;
  check("Offline has no Best available", ctx.toolsModel() === null);
  off = false;

  // the switch, in a chat that isn't made yet: kept for the next ones
  pick("here:tiny:4b");
  await fire("doc:change", { target: { closest: (q) => (q === "[data-tools-on]" ? {} : null), checked: true } });
  const e = ctx.toolsEngine();
  check("on: it counts as an engine with its tools and window", ctx.chatTools() && kept.get("chimera.tools") === "1" && !sent.length && e && e.id === "ollama:tiny:4b" && e.context === 65536 && e.tool_set === 13
    && e.tool_names.join() === "list_files,read_file,run_script,web_search" && e.note_tokens === 1500 && !e.sees && e.ollama, JSON.stringify(e));
  check("and says so", box().includes(" checked") && box().includes("tiny:4b can use the tools below. A page or a game you ask for still comes in the reply. Small models"));
  pick("here:hf.co/x/eyes:12b");
  const s = ctx.toolsEngine();
  check("one that sees has its own numbers", s.sees && s.name === "eyes:12b" && s.tool_names.includes("look_at") && s.note_tokens === 1700 && s.context === 32768 && s.thinking.join() === "off,low" && s.default_thinking === "low");
  const o = ctx.S.ollama;
  ctx.S.ollama = { status: "starting", models: [], known: o.models };
  check("kept while Chimera's own Ollama is still coming up", box().includes(" checked") && box().includes("eyes:12b can use the tools below.") && ctx.toolsEngine().id === "ollama:hf.co/x/eyes:12b", box());
  ctx.S.ollama = o;
  ctx.chat.toolsHere = undefined;
  check("a new chat starts as it was last left", ctx.chatTools() === true);

  // an open chat's own
  sess = { id: "a b", tools_on: false };
  ctx.chat.current = "a b";
  check("an open chat goes by itself", ctx.chatTools() === false && ctx.toolsEngine() === null);
  await ctx.setTools(true, true);
  check("switched on there", sess.tools_on && JSON.stringify(sent) === '[["PATCH","/api/sessions/a%20b",{"tools_on":true}]]', JSON.stringify(sent));
  sent.length = 0;
  await ctx.setTools(false, true);
  check("switched off, its start is read again", !sess.tools_on && kept.get("chimera.tools") === "0" && sent.length === 2 && sent[1][0] === "LOAD");
  answer = () => { throw new Error("no such chat"); };
  await ctx.setTools(true, false);
  check("refused, it goes back and says why", !sess.tools_on && said.join() === "no such chat" && kept.get("chimera.tools") === "0");

  // the chip
  sent.length = 0;
  answer = (m, p) => (p === "/api/tools/suggest" ? { offer: true } : {});
  pick("here:tiny:4b");
  els["#prompt"].value = "what's in my downloads?";
  await fire("prompt:input");
  check("not asked while typing goes on", !sent.length && ctx.toolsHintHTML() === "");
  await settle(700);
  h = ctx.toolsHintHTML();
  check("offered once the server says so", sent.length === 1 && sent[0][2].text === "what's in my downloads?" && sent[0][2].sees === false && h.includes("Let it use this computer?") && h.includes("data-tools-nohint")
    && h.includes("which tiny:4b can&#39;t reach from here") && h.includes("cmd-hint"), h);
  check("it says whether the model was picked", sent[0][2].named === true);
  for (const [what, words] of [["make_assets", "tiny:4b can&#39;t paint. Once it may use this computer, it has pictures and 3D models made by the tools for that"], ["ask_computer", "tiny:4b can ask the models on your other computers once it may use this one."]]) {
    answer = () => ({ offer: true, for: what });
    els["#prompt"].value = `something for ${what}`;
    await fire("prompt:input");
    await settle(700);
    check(`offered for ${what}, it says why`, ctx.toolsHintHTML().includes(words), ctx.toolsHintHTML());
  }
  sent.length = 0;
  answer = () => ({});
  await fire("chips:click", { target: { closest: (q) => (q === "[data-tools-hint]" ? {} : null) } });
  await settle();
  check("a click lets it in this chat, and leaves how new ones start", sess.tools_on === true && kept.get("chimera.tools") === "0" && sent.length === 1 && ctx.toolsHintHTML() === "");
  sess.tools_on = false;
  ctx.toolsHint.offer = true;
  check("offered again after it's off", ctx.toolsHintHTML() !== "");
  await fire("chips:click", { target: { closest: (q) => (q === "[data-tools-nohint]" || q === "[data-tools-hint]" ? {} : null) } });
  sent.length = 0;
  answer = () => ({ offer: true });
  els["#prompt"].value = "what's in my documents?";
  await fire("prompt:input");
  await settle(700);
  check("not in a chat it was waved away in", !sess.tools_on && !sent.length && ctx.toolsHintHTML() === "");
  ctx.chat.current = null; sess = null; ctx.chat.toolsHere = undefined;
  await fire("prompt:input");
  await settle(700);
  check("in another it is", sent.length === 1 && ctx.toolsHintHTML() !== "");
  // Waved away in a new chat, it stays away there, also once that has its place in the list, and is back in the next new one.
  await fire("chips:click", { target: { closest: (q) => (q === "[data-tools-nohint]" ? {} : null) } });
  const asks = async (words) => { sent.length = 0; els["#prompt"].value = words; await fire("prompt:input"); await settle(700); return [sent.length, ctx.toolsHintHTML() !== ""].join(); };
  const fresh = await asks("what's on my desktop?");
  ctx.chat.current = "new-1"; ctx.chipsGoTo("new-1"); // its first message is there
  const made = await asks("what's in my pictures folder?");
  ctx.chat.current = null; ctx.chipsGoTo(""); // another new one
  const next = await asks("what's in my movies folder?");
  ctx.chat.current = "new-1";
  const back = await asks("what's in my music folder?");
  check("waved away in a new chat, it's that one's and no other's", [fresh, made, next, back].join(" ") === "0,false 0,false 1,true 0,false", [fresh, made, next, back].join(" "));
  ctx.chat.current = null;
  // In a long run's chat what it made is in the folder: whoever writes on there is offered it at once.
  runs = [{ _m: { long_run: {}, pages: ["index.html"] } }]; sent.length = 0; ctx.toolsHint.offer = false;
  els["#prompt"].value = "make the rain heavier";
  await fire("prompt:input");
  check("offered to go on with what a run made", !sent.length && ctx.toolsHintHTML().includes("What this run made is in the chat&#39;s folder. tiny:4b can go on with it there once it may use this computer."), ctx.toolsHintHTML());
  runs = [{ _m: { long_run: {} } }]; ctx.toolsHint.offer = false; answer = () => ({});
  els["#prompt"].value = "how did it go?";
  await fire("prompt:input");
  await settle(700);
  check("a run that made nothing asks like any chat", sent.length === 1 && ctx.toolsHintHTML() === "");
  runs = []; ctx.toolsHint.offer = true;
  els["#prompt"].value = "";
  check("nothing under an empty box", ctx.toolsHintHTML() === "");
  pick("here:plain<b>:30b");
  els["#prompt"].value = "what's in my documents?";
  check("nor for a model that can't", ctx.toolsHintHTML() === "" && ctx.toolsFilesNeed() === "");
  pick("here:tiny:4b");
  els["#prompt"].value = "";
  ctx.chat.files = [{ path: "a.csv" }]; fits = false;
  check("files it can't take have it too, with no words typed", ctx.toolsHintHTML().includes("tiny:4b can take these files once it may use this computer. Click to let it"));
  fits = true;
  check("not files it can", ctx.toolsHintHTML() === "");
  ctx.chat.files = [];
  check("files say what would take them", ctx.toolsFilesNeed().startsWith("Files and folders go to a model that can use this computer: switch on Let it use this computer (Session, Connectors) for tiny:4b."));
  ctx.S.ollama_tools = undefined;
  check("nothing without a model in Ollama", box() === "" && ctx.toolsModel() === null && ctx.toolsEngine() === null);
  console.log(`${n - bad} of ${n} checks passed`);
  process.exit(bad ? 1 : 0);
})();
