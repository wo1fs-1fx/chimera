// Run by programs_offer_test.go with Node: the chip under the message box that offers to work in Blender (web/programs.js).
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const read = (f) => fs.readFileSync(path.join(__dirname, "..", "web", f), "utf8");
let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}:\n  ${JSON.stringify(got)}\n  want ${JSON.stringify(want)}`); } };

(async () => {
  const heard = {}, timers = [], calls = [], switched = [];
  const node = (id, more) => ({ value: "", addEventListener: (k, f) => { (heard[id + k] = heard[id + k] || []).push(f); }, focus() {}, ...more });
  const els = { "#prompt": node("p"), "#sel-model": node("m"), "#cmd-chips": node("c") };
  let engine, answer = {}, drawn = 0;
  const ctx = vm.createContext({ $: (q) => els[q] || node("x"), document: { addEventListener() {}, activeElement: null }, setTimeout: (f) => timers.push(f), clearTimeout() { timers.length = 0; }, Date: { now: () => 5 }, console,
    esc: (s) => String(s).replace(/&/g, "&amp;").replace(/"/g, "&quot;"), chi: (x) => `[${x}]`, chat: { current: "c", workIn: [] }, railSess: () => null, engineFor: () => engine, toolsModel: () => ({ name: "eyes:12b" }), renderCalls: () => { drawn++; }, S: {}, view: "chat",
    api: async (m, p, b) => { calls.push([m, p, b]); return answer; }, refreshPickers() {}, railSoon() {}, toast() {} });
  const app = read("app.js").split("\n"); // what it keeps of a chip's "Not in this chat"
  vm.runInContext(["chipsNot", "chipNot", "chipNever", "chipsGoTo"].map((x) => app.find((l) => l.startsWith(`const ${x} = `))).join("\n") + "\nObject.assign(this, { chipsGoTo });", ctx);
  for (const f of ["programs.js", "programs-own.js"]) vm.runInContext(read(f), ctx);
  vm.runInContext("Object.assign(this, { programs, programHint, programHintHTML, suggestProgramSoon }); setWorkIn = async (id, on) => { got(id, on); };", Object.assign(ctx, { got: (id, on) => switched.push([id, on]) }));
  const blender = { id: "blender", name: "Blender", server: "/x", open: true }, own = { id: "blender-own", name: "Blender", of: "blender", server: "/y" };
  const type = async (text, gives) => { answer = gives; els["#prompt"].value = text; heard.pinput.forEach((f) => f()); for (const f of timers.splice(0)) await f(); };
  Object.assign(ctx.programs, { list: [blender, own], at: 5 });
  await type("a harbor with boats", { program: "blender" });
  same([calls.length, ctx.programHintHTML()], [0, ""], "nothing is asked, or offered, where Blender isn't named");
  await type("build a harbor in blender", { program: "blender" });
  const h = ctx.programHintHTML();
  same([calls, h.includes("Work in Blender?"), h.includes('data-work-hint="blender"'), h.includes("a Blender of this chat's own, held to the chat's folder"), drawn], [[["POST", "/api/tools/suggest", { text: "build a harbor in blender" }]], true, true, true, 1], "it's offered under the message box");
  const click = (no) => heard.cclick.forEach((f) => f({ target: { closest: (q) => (q === "[data-work-hint]" ? { dataset: { workHint: "blender" } } : q === "[data-work-nohint]" && no ? {} : null) } }));
  click();
  same(switched, [["blender-own", true]], "a click has the chat work in one of its own");
  ctx.programs.list = [blender];
  same(ctx.programHintHTML().includes("the scene you have open there, and asks you before it changes anything"), true, "or in the open one, where there's no other way");
  ctx.programs.list = [{ ...blender, open: false }];
  same(ctx.programHintHTML(), "", "but not in one that's closed");
  ctx.programs.list = [blender, { ...own, why: "no Blender 4.2" }];
  engine = { tools: false };
  same(ctx.programHintHTML(), "", "nor for an engine that can't use tools");
  engine = undefined; ctx.chat.workIn = ["blender"];
  same(ctx.programHintHTML(), "", "nor where the chat works there already");
  ctx.chat.workIn = [];
  await type("how do I add a material in blender", {});
  same(ctx.programHintHTML(), "", "a question about Blender offers nothing");
  await type("build it in blender", { program: "blender" });
  click(true);
  same([ctx.programHintHTML(), switched.length], ["", 1], "and no is no, for this chat");
  await type("build it in blender, please", { program: "blender" });
  same([ctx.programHintHTML(), calls.length], ["", 3], "also with the next words");
  // Said in a new chat, it's that one's from its first message on, and the next new one is asked again.
  const offered = async (chat, words) => { ctx.chat.current = chat; await type(words, { program: "blender" }); return ctx.programHintHTML() !== ""; };
  const first = await offered(null, "a boat in blender");
  click(true);
  const then = [await offered(null, "a red boat in blender")];
  ctx.chat.current = "new-1"; ctx.chipsGoTo("new-1");
  then.push(await offered("new-1", "a mast on it, in blender"));
  ctx.chipsGoTo("");
  then.push(await offered(null, "a plane in blender"), await offered("other", "a car in blender"), await offered("new-1", "a sail in blender"));
  same([first, then], [true, [false, false, true, true, false]], "a no in a new chat is that one's and no other's");
  const page = read("app.js"), body = (name) => { const at = page.search(new RegExp(`^(async )?function ${name}\\(`, "m")); return page.slice(at, page.indexOf("\n}\n", at)); };
  same([["liveMessage", "liveTask"].map((f) => /if \(!chat\.current\) \{[^}]*chat\.current = live\.shown = ev\.session_id;[^}]*chipsGoTo\(ev\.session_id\);/.test(body(f))), ["newChat", "openSession"].map((f) => body(f).includes('chipsGoTo("");'))], [[true, true], [true, true]], "and the page says when a chat has its id, and when there's another");
  console.log(`${checks - fails} of ${checks} checks passed`);
  process.exit(fails ? 1 : 0);
})();
