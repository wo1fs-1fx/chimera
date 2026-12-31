// Run by by_model_test.go with Node. A reply that a tool made (a Head, in the code): who made it and where stands on top, and a
// button sends its message to a model instead.
"use strict";
const fs = require("fs"), path = require("path");
const read = (f) => fs.readFileSync(path.join(__dirname, "..", "web", f), "utf8"), app = read("app.js");
const fn = (name) => {
  const at = app.search(new RegExp(`^(async )?function ${name}\\(`, "m")), end = app.indexOf("\n}\n", at);
  if (at < 0 || end < at) throw new Error(`app.js has moved: no ${name}`);
  return app.slice(at, end + 3);
};
const kinds = app.slice(app.indexOf("const TOOL_KINDS = "), app.indexOf("function toolMade("));
let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}:\n  ${JSON.stringify(got)}\n  want ${JSON.stringify(want)}`); } };

// ---------- who made it ----------
const toolMade = new Function("deviceLabel", `${kinds}${fn("toolMade")}; return toolMade;`)((d, o) => (o === "Sam" ? `Sam's ${d}` : d));
const glb = [{ mime: "image/png" }, { mime: "model/gltf-binary" }];
for (const [m, want] of [
  [{ plugin: "dust-3d", model: "Dust 3D", device: "Gaming laptop", files: glb }, "Made by Dust 3D, a 3D tool on Gaming laptop, not by a model."],
  [{ plugin: "comfyui-3d", model: "3D model from a picture or words", device: "Gaming laptop", owner: "Sam" }, "Made by “3D model from a picture or words”, a 3D tool on Sam's Gaming laptop, not by a model."],
  [{ plugin: "zimage-mac", model: "Z-Image Turbo pictures", local: true, device: "Studio", files: [{ mime: "image/png" }] }, "Made by “Z-Image Turbo pictures”, a picture tool on this computer, not by a model."],
  [{ plugin: "game-textures", model: "Game textures with their maps", device: "Studio", files: glb }, "Made by “Game textures with their maps”, a texture tool on Studio, not by a model."],
  [{ plugin: "songs", model: "ACE-Step songs", device: "Studio", files: [{ mime: "audio/mpeg" }] }, "Made by “ACE-Step songs”, a music tool on Studio, not by a model."],
  [{ plugin: "ltx-video", model: "LTX-2.5 video with sound", device: "Studio" }, "Made by “LTX-2.5 video with sound”, a video tool on Studio, not by a model."],
  [{ plugin: "greenhouse", model: "Greenhouse", device: "Studio" }, "Made by Greenhouse, a tool on Studio, not by a model."],
  [{ plugin: "dust-3d", model: "Dust 3D", status: "pending" }, "Dust 3D, a 3D tool, is making this, not a model."],
  [{ plugin: "dust-3d", model: "Dust 3D", device: "Gaming laptop", status: "error" }, "This went to Dust 3D, a 3D tool on Gaming laptop, not to a model."],
  [{ plugin: "dust-3d", model: "Dust 3D", device: "Gaming laptop", status: "cancelled" }, "This went to Dust 3D, a 3D tool on Gaming laptop, not to a model."],
  [{ plugin: "chimera-surfaces", model: "Chimera", local: true }, ""], // Chimera did that itself
  [{ model: "qwen3.8:27b", device: "Studio" }, ""],
]) same(toolMade(m), want, `${m.model}, ${m.status || "done"}`);
same(/setNote\(el, \[toolMade\(m\), m\.note\]\.filter\(Boolean\)\.join\(" "\)\)/.test(fn("fillAssistant")), true, "it stands before the reply's note, on top");

// ---------- the button ----------
{
  const said = [], sent = [], chat = { current: "c", busy: null };
  const el = (m, i, before) => ({ _m: m, dataset: { index: String(i) }, previousElementSibling: before || null });
  const { canBeModels, byModel } = new Function("chat", "toast", "send", "liveUnsaved", `${fn("canBeModels")}${fn("byModel")}; return { canBeModels, byModel };`)(chat, (s) => said.push(s), (o) => sent.push([o.text, o.again && o.again.dataset.index]), () => false);
  const asked = el({ role: "user", content: "a small harbor" }, 0), made = el({ role: "assistant", plugin: "dust-3d", model: "Dust 3D" }, 1, asked);
  same([canBeModels(made), canBeModels(el({ ...made._m, status: "error" }, 1, asked)), canBeModels(el({ ...made._m, status: "cancelled" }, 1, asked))], [true, true, true], "under a tool's reply, also one that broke or was stopped");
  same([canBeModels(el({ ...made._m, status: "pending" }, 1, asked)), canBeModels(el({ role: "assistant", model: "qwen" }, 1, asked)), canBeModels(el({ role: "assistant", plugin: "chimera-surfaces", model: "Chimera" }, 1, asked)),
    canBeModels(el(made._m, 1, el({ role: "user", content: "", files: [{ mime: "image/png" }] }, 0)))], [false, false, false, false], "not while it's made, not under a model's, nor Chimera's own, nor where the message holds its picture itself");
  byModel(made);
  same(sent, [["a small harbor", "0"]], "the message goes once more");
  chat.busy = { kind: "gen" }; byModel(made);
  same([sent.length, said], [1, ["A reply is being written here. Send it once that's done."]], "but not beside a reply that's being written");
  chat.busy = null; chat.current = "";
  same(canBeModels(made), false, "nor from no chat");
}
{ // what goes out, and what stands in the chat meanwhile
  const bodies = [], added = [], chat = { current: "c", busy: null, count: 2, files: [] };
  const box = { querySelector: () => null, appendChild: (x) => added.push(x), scrollHeight: 0 };
  const env = { chat, $: () => box, chatBody: (b) => b, needsModel: () => false, attachEngine: () => null, attachFits: () => true, textGoes: () => false, messageEl: (m, i) => ({ _m: m, i }), liveMessage: () => ({ on() {} }), syncRegen() {}, refreshAttached() {}, vmcAwaited: () => false,
    programsAwaited: () => [], postReply: async (url, body) => { bodies.push([url, body]); }, hydraEnding: () => ending, HYDRA_ENDING: "first the game", waitLine: (live, el, words) => waits.push([el.i, words]) }, waits = [];
  let ending = false; // a game that was stopped is still being put together (hydra.js)
  const send = new Function(...Object.keys(env), `${fn("send")}; return send;`)(...Object.values(env));
  const again = { dataset: { index: "0" }, _m: { role: "user", content: "", attached: [{ path: "chair.png" }], attached_in: "/x", files_note: "n" } };
  send({ text: "", again }).then(() => {
    same(bodies, [["/api/chat", { by_model: 0 }]], "it's the message at its place, and its words aren't sent again");
    same(added.map((x) => [x.i, x._m.role, (x._m.attached || []).length]), [[2, "user", 1], [3, "assistant", 0]], "it shows as a new message with its files, and the tool's reply stays");
    same(waits, [], "and waits for nothing");
    ending = true;
    return send({ text: "make the hero red" });
  }).then(() => {
    same([bodies.length, waits], [2, [[5, "first the game"]]], "one that's sent while a stopped game is put together goes at once, and its reply says what's first");
    console.log(`${checks - fails} of ${checks} checks passed`);
    process.exit(fails ? 1 : 0);
  });
}
