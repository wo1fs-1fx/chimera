// Run by hydra_lead_test.go with Node. The switch called Hydra (web/hydra.js): when it can be on and what it says then, who
// would work on a message, and what's sent; and that a run Hydra led has its own title and its own block in the chat.
"use strict";
const fs = require("fs"), path = require("path");
const web = path.join(__dirname, "..", "web"), read = (f) => fs.readFileSync(path.join(web, f), "utf8").replace(/^"use strict";/, ""), app = read("app.js");
let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };

const m = (name, params_b, more = {}) => ({ name, params_b, ...more });
const dev = (id, name, models, more = {}) => ({ id, name, owner: "Alex", online: true, lending: true, ollama_ok: true, models, ...more });
function page({ mode = "hydra", pick = "", engines = [], devices = [], own = [m("mid:12b", 12)], on = false, better = false, priv = false } = {}) {
  const els = {}, said = [], calls = [];
  const $ = (q) => (els[q] = els[q] || { q, checked: false, hidden: false, value: "", dataset: {}, attrs: {}, classes: new Set(), isConnected: true, children: [], setAttribute(k, v) { this.attrs[k] = v; }, addEventListener() {}, querySelector: () => null,
    append(...x) { this.children.push(...x); }, get classList() { const c = this.classes; return { toggle: (n, v) => (v ? c.add(n) : c.delete(n)) }; } });
  const env = { $, S: { device: { id: "here", name: "Studio", owner: "Alex" }, network: { joined: true, devices } }, offline: () => mode === "offline", engineFor: (v) => engines.find((e) => e.model === v), pickedModel: () => ({ model: pick }),
    normModel: (n) => n, forChat: (x) => !/^hydra:/.test(x.name), lendingDevices: () => devices.filter((d) => d.lending), ollamaModels: () => own, sameOwner: (a, b) => a === b, deviceLabel: (n) => n, shortModel: (n) => n,
    esc: (s) => String(s), plural: (n, w) => `${n} ${w}${n === 1 ? "" : "s"}`, setProp: (e, k, v) => { e[k] = v; }, setText: (e, v) => { e.text = v; }, setHTML: (e, v) => { e.html = v; }, toast: (w) => said.push(w), localStorage: { getItem: () => null, setItem: (k, v) => calls.push(["kept", k, v]) },
    refreshPickers() {}, idlePlaceholder: () => "", composeCalls() {}, railSoon() {}, innerWidth: 1300, showRailAt() {}, autosize() {}, keepChatModel() {}, setBusy() {}, renderMessages: () => calls.push(["empty"]), loadSessions: async () => {}, openSession: async (id) => calls.push(["open", id]),
    chat: { files: [], count: 0, current: "" }, chatBody: (x) => ({ session_id: "", model: pick, twins: true, thinking: "high", ...x }), messageEl: (x) => ({ m: x, isConnected: true, remove() { this.gone = true; } }),
    api: async (how, url, body) => { calls.push([how, url, body]); if (body.message === "no") throw new Error("There's no room."); return { id: "c1" }; } };
  $("#chk-hydra").checked = on; $("#chk-better").checked = better; $("#chk-private").checked = priv;
  const lib = new Function(...Object.keys(env), read("hydra.js") + "\nreturn { hydraOn, hydraCant, hydraWho, syncHydra, setHydra, sendHydra };")(...Object.values(env));
  return { ...lib, $, said, calls, env };
}

// ---------- when it's on ----------
const three = [dev("here", "Studio", [m("mid:12b", 12), m("big:35b", 35), m("hydra:1.0", 40)]), dev("b", "Attic", [m("mid:12b", 12), m("huge:200b", 200, { fits: "too_big" })]), dev("c", "Laptop", [m("tiny:4b", 4), m("own:90b", 90, { by_name_only: true })])];
let p = page({ devices: three });
p.syncHydra();
same([p.hydraOn(), p.$("#hydra-opts").hidden, p.$("#hydra-more").hidden, p.$("#hydra-badge").attrs["aria-pressed"]], [false, true, true, "false"], "off, its options and its count are away");
same(p.$("#hydra-note").text.startsWith("One model answers."), true, "and the line under it says what that means");
p.setHydra(true);
same([p.hydraOn(), p.$("#hydra-opts").hidden, p.$("#hydra-more").text, p.$("#hydra-badge").attrs["aria-pressed"]], [true, false, "3 computers", "true"], "on, it says how many computers");
same(p.calls, [["kept", "chimera.hydra", "1"]], "it's kept, and under a name of its own: who had long tasks on doesn't find this on");
same(p.hydraWho().map((w) => [w.name, w.model]), [["Studio", "big:35b"], ["Attic", "mid:12b"], ["Laptop", "tiny:4b"]], "each with its biggest that fits, never the helper or one that's only used by name");
p = page({ devices: three, pick: "mid:12b", on: true, better: true });
p.syncHydra();
same([p.hydraWho().map((w) => w.model), p.$("#hydra-more").text], [["mid:12b", "mid:12b", "tiny:4b"], "3 computers, a few rounds"], "the picked model wherever it is");
p = page({ devices: [dev("b", "Attic", [m("mid:12b", 12)]), dev("d", "Friend", [m("mid:12b", 12)], { owner: "Sam" }), dev("e", "Busy", [m("mid:12b", 12)], { gives_way: true })], on: true, priv: true });
p.syncHydra();
same([p.hydraWho().map((w) => w.name), /isn't lending, so it only does the cutting/.test(p.$("#hydra-note").text)], [["Attic"], true], "only your own, none that its person needs, and it says that this one stays out");
p = page({ on: true });
p.syncHydra();
same([p.hydraWho().map((w) => [w.name, w.alone]), /No computer is lending right now/.test(p.$("#hydra-note").text)], [[["Studio", true]], true], "alone it goes one after the other");
for (const [what, o] of [["Offline", { mode: "offline" }], ["Big One answers by itself", { pick: "engine:big", engines: [{ model: "engine:big", name: "Big One" }] }]]) {
  p = page({ devices: three, on: true, ...o });
  p.$("#sel-model").value = o.pick || "";
  p.syncHydra();
  same([p.hydraOn(), p.$("#chk-hydra").disabled, p.$("#hydra-note").text.startsWith(what), p.$("#hydra-badge").classes.has("cant")], [false, true, true, true], `it can't be on, and says why: ${what}`);
}

// ---------- sending ----------
(async () => {
  p = page({ devices: three, on: true, better: true });
  await p.sendHydra("Ten short texts");
  const [, url, body] = p.calls.find((c) => c[0] === "POST");
  same([url, body], ["/api/hydra", { session_id: "", model: "", message: "Ten short texts", better: true }], "what's sent: no second agent, no thinking");
  const run = p.$("#messages").children[1].m.long_run;
  same([run.hydra, run.state, run.title, run.phases.map((x) => x.name)], [true, "working", "Hydra", ["Cut into pieces", "The pieces", "Improve it, round 1", "Improve it, round 2", "Improve it, round 3", "Put together"]], "its block is there at once");
  same(p.calls.pop(), ["open", "c1"], "and then the chat as Chimera has it");
  p = page({ devices: three, on: true });
  p.$("#prompt").value = "no";
  await p.sendHydra("no");
  same([p.$("#prompt").value, p.said, p.$("#messages").children.every((x) => x.gone), p.env.chat.count], ["no", ["There's no room."], true, 0], "refused, it's back in the box and nothing of it stands in the chat");

  // ---------- its block ----------
  const long = read("long-run.js"), take = (re) => { const x = long.match(re); if (!x) throw new Error(`long-run.js has moved: ${re}`); return x[0]; };
  const lib = new Function(`const lrRunOf = () => "chat"; ${take(/^const lrKey = .*$/m)}\nreturn lrKey;`)();
  const el = (r) => ({ _m: {} }), of = (r) => lib(el(r), r);
  same([of({ hydra: true, began: "1" }) === of({ hydra: true, began: "2" }), of({ began: "1" })], [false, "chat"], "two of them in one chat open and fold by themselves; a script's is its chat's");

  // ---------- the page ----------
  const html = read("index.html"), left = [...html.matchAll(/id="(chk-task|chk-loop|task-badge|long-task)"/g)].map((x) => x[1]);
  same([left, /\bsetTaskMode\b|#chk-task|#chk-loop/.test(app), html.indexOf('src="hydra.js"') < html.indexOf('src="app.js"')], [[], false, true], "nothing asks for the switches that are gone");
  if (fails) process.exit(1);
  console.log(`${checks} checks`);
})();
