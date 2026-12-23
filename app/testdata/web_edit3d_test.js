// Run by edit3d_test.go with Node. A 3D model edited by hand (app.js, "editing a 3D model by hand"): the Studio shows
// one model at a time, so a model being edited in another window with changes that aren't saved is asked about before
// this one takes its place, and a window whose editor shows another model than its own says so.
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const from = app.indexOf("const EDIT3D_ICON"), to = app.indexOf("const fmtBytes = ", from);
if (from < 0 || to < from) throw new Error("app.js has moved: the editor's part isn't where this check looks");

let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; const a = JSON.stringify(got), b = JSON.stringify(want); if (a !== b) { fails++; console.log(`FAIL: ${what}: ${a}, not ${b}`); } };

// A page: the editor's code as it is, with next to nothing on the screen. asks: what the person answers.
function page(answers, says) {
  const log = [], heard = {}, parts = new Map(), lines = [];
  const part = (sel) => { if (!parts.has(sel)) parts.set(sel, { sel, textContent: "", innerHTML: "", classList: { toggle(c, on) { this[c] = on; } }, contentWindow: "the Studio", querySelector: () => null, closest: () => null }); return parts.get(sel); };
  const box = {
    S: { edit3d: { ok: true } }, view: "chat", chat: { current: "" }, document: { documentElement: { classList: { contains: () => false } }, body: { appendChild() {} }, createElement: () => ({ addEventListener: (t, f) => { heard[`editor's ${t}`] = f; }, remove() { log.push("the editor went"); } }) },
    $: (sel) => part(sel), $$: () => [], chi: () => "", esc: String, plural: (n, w) => `${n} ${w}s`, listWords: (l) => l.join(", "), window: null, addEventListener: (t, f) => { (heard[t] = heard[t] || []).push(f); }, fetch: async () => {},
    EventSource: class { constructor(url) { this.url = url; lines.push(url); } close() { lines.push("closed"); } },
    api: async (_, url, body) => { log.push([url, body]); return answers.shift(); }, confirm: (q) => { log.push(q); return says; },
  };
  box.window = box;
  const ctx = vm.createContext(box);
  vm.runInContext(app.slice(from, to), ctx);
  const press = (what) => { const b = { dataset: { e3: what } }; heard["editor's click"]({ target: { closest: (sel) => (sel.includes("data-e3") ? b : null) } }); };
  return { log, lines, part, press, run: (code) => vm.runInContext(code, ctx), say: (data) => heard.message.forEach((f) => f({ data: { source: "chimera3d-studio", ...data }, origin: "http://studio", source: "the Studio" })) };
}
const OURS = { id: "aaaa1111", url: "http://studio/?embed=1", studio: "http://studio", name: "knight.glb", targets: [] };
const doc = (id, name, dirty) => ({ kind: "model", source: `/data/edit3d/work/${id}/1/${name}`, name, dirty });

(async () => {
  let p = page([{ unsaved: "crate.glb" }, OURS], true);
  await p.run(`openEdit3D({ shelf: "knight-1" })`);
  same(p.log, [["/api/edit3d/open", { shelf: "knight-1" }], "crate.glb is being edited in another window, with changes that aren't saved. Open this one instead? The changes to crate.glb are lost.", ["/api/edit3d/open", { shelf: "knight-1", force: true }]], "asked, then opened over it");
  same(p.part(".dialog-title").textContent, "Editing knight.glb", "and it's this one that's edited");
  same(p.lines, ["/api/edit3d/aaaa1111/line"], "Chimera hears of a page that goes without a word");
  p.say({ type: "ready", doc: doc("aaaa1111", "knight.glb", false) });
  same(p.part(".e3-status").textContent, "Ready.", "the editor shows it");
  p.say({ type: "changed", doc: doc("aaaa1111", "knight.glb", true) });
  same([p.run("edit3d.dirty"), p.part(".e3-status").textContent], [true, "Ready."], "a change of its own is only that");
  p.say({ type: "changed", doc: doc("bbbb2222", "car.glb", false) });
  same([p.part(".e3-status").textContent, p.part(".e3-status").classList.err], ["The editor shows car.glb now: another window opened it, or its own Open. To go on with knight.glb, press Done and open it again.", true], "another window's model in it is told");
  p.say({ type: "changed", doc: { kind: "scene", source: null, scene: "/c3d/scenes/agents.c3d", name: "agents.c3d", dirty: false } });
  same(p.part(".e3-status").textContent.startsWith("The editor shows agents.c3d now"), true, "and so is a scene opened in the Studio itself");
  p.say({ type: "changed", doc: doc("aaaa1111", "knight.glb", false) });
  same([p.part(".e3-status").textContent, p.part(".e3-status").classList.err], ["Ready.", false], "its own again: nothing more to say");

  p = page([{ unsaved: "crate.glb" }], false);
  await p.run(`openEdit3D({ shelf: "knight-1" })`);
  same([p.log.length, p.log[2], p.run("edit3d")], [3, "the editor went", null], "a no leaves the other window's edit alone");

  p = page([OURS], false);
  await p.run(`openEdit3D({ chat: "c", file: "f" })`);
  same(p.log, [["/api/edit3d/open", { chat: "c", file: "f" }]], "nothing unsaved elsewhere: nothing asked");

  p = page([OURS, null, null], false);
  await p.run(`openEdit3D({ chat: "c", file: "f" })`);
  p.say({ type: "changed", doc: doc("aaaa1111", "knight.glb", true) });
  p.log.length = 0;
  p.press("close");
  same([p.log, p.run("!!edit3d")], [["Close the editor? The changes to knight.glb you haven't saved there are lost."], true], "Done asks about changes that aren't saved, and a no keeps the editor");
  p.log.length = 0;
  p.run("closeEdit3D()"); // as the window does once the person has said to quit
  same([p.log, p.run("!!edit3d")], [[["/api/edit3d/aaaa1111/close", undefined], "the editor went"], false], "as Chimera quits nothing is asked a second time");
  same(p.lines, ["/api/edit3d/aaaa1111/line", "closed"], "its line ends with it");

  console.log(`${checks - fails} of ${checks} checks passed`);
  if (fails) process.exit(1);
})();
