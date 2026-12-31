// Run by hydra_lead_test.go with Node. The switch called Hydra (web/hydra.js): what it says on and off, who takes part, what
// the line under a reply says of it, and the message box while all your computers are at work. Then what app.js and live.js
// do with it: a message goes the way every message goes, a reply that became a run is drawn from the chat, and nothing is
// offered there that Chimera refuses. (Who takes part is held against Go in web_hydra_who_test.js.)
"use strict";
const fs = require("fs"), path = require("path");
const web = path.join(__dirname, "..", "web"), read = (f) => fs.readFileSync(path.join(web, f), "utf8").replace(/^"use strict";/, ""), app = read("app.js"), live = read("live.js");
const cut = (from, name) => { const at = from.search(new RegExp(`^(async )?function ${name}\\(`, "m")); if (at < 0) throw new Error(`the page has moved: no ${name}`); return from.slice(at, from.indexOf("\n}\n", at) + 2); };
let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c])), words = (h) => h.replace(/<\/li>/g, ";").replace(/<[^>]*>/g, " ").replace(/&nbsp;/g, " ").replace(/&#39;/g, "'").replace(/\s+/g, " ").replace(/ ;/g, ";").trim();

const m = (name, params_b, more = {}) => ({ name, params_b, ...more });
const dev = (id, name, models, more = {}) => ({ id, name, owner: "Alex", online: true, lending: true, ollama_ok: true, slots: 1, models, ...more });
function page({ mode = "hydra", pick = "", engines = [], devices = [], own = [m("mid:12b", 12)], on = false, better = false, priv = false, msgs = [], current = "c1" } = {}) {
  const els = {}, said = [], calls = [];
  const $ = (q) => (els[q] = els[q] || { q, checked: false, hidden: false, value: "", attrs: {}, classes: new Set(), on: {}, addEventListener(k, f) { this.on[k] = f; }, get classList() { const c = this.classes; return { toggle: (n, v) => (v ? c.add(n) : c.delete(n)) }; } });
  const env = { $, $$: () => msgs.map((x) => ({ _m: x })), S: { device: { id: "here", name: "Studio", owner: "Alex" }, engines, network: { joined: true, devices } }, offline: () => mode === "offline", pickedModel: () => ({ model: pick }), chat: { current, busy: null },
    normModel: (n) => n, engineFor: (v) => engines.find((e) => `engine:${e.id}` === v) || null, forChat: (x) => !/^hydra:/.test(x.name), lendingDevices: () => devices.filter((d) => d.online && d.lending && (d.ollama_ok || d.models.some((x) => x.engine))), ollamaModels: () => own, sameOwner: (a, b) => a === b, deviceLabel: (n) => n, shortModel: (n) => n,
    esc, plural: (n, w) => `${n} ${w}${n === 1 ? "" : "s"}`, setProp: (e, k, v) => { e[k] = v; }, setText: (e, v) => { e.text = v; }, setAttr: (e, k, v) => { e.attrs[k] = String(v); }, setHTML: (e, v) => { e.html = v; }, toast: (w) => said.push(w), showRailAt: (id) => calls.push(["rail", id]), unsend: (...what) => calls.push(["unsent", ...what]),
    localStorage: { getItem: () => null, setItem: (k, v) => calls.push(["kept", k, v]) }, syncOpenChat: (id) => calls.push(["looked", id]) };
  env.setBusy = (on) => { calls.push(["busy", on]); if (!on) env.chat.busy = null; };
  $("#chk-hydra").checked = on; $("#chk-better").checked = better; $("#chk-private").checked = priv;
  const lib = new Function(...Object.keys(env), read("hydra.js") + "\nreturn { hydraOn, hydraCant, hydraWho, syncHydra, setHydra, hydraLine, hydraAtWork, hydraBusy, hydraTook, hydraWaits, hydraEnding, hydraStopWaiting, HYDRA_ENDING, hydraStart };")(...Object.values(env));
  return { ...lib, $, said, calls, env, msgs };
}

// ---------- what it says ----------
const three = [dev("here", "Studio", [m("mid:12b", 12, { places: 3 }), m("big:35b", 35, { places: 3 }), m("hydra:1.0", 40)], { slots: 4 }), dev("b", "Attic", [m("mid:12b", 12), m("huge:200b", 200, { fits: "too_big" })]), dev("c", "Laptop", [m("small:9b", 9), m("own:90b", 90, { by_name_only: true })])];
const own = [m("mid:12b", 12), m("big:35b", 35)]; // this computer's own
let p = page({ devices: three, own });
p.syncHydra();
same([p.hydraOn(), p.$("#hydra-opts").hidden, p.$("#hydra-more").hidden, p.$("#hydra-badge").attrs["aria-pressed"]], [false, true, true, "false"], "off, its option and its count are away");
const off = p.$("#hydra-note").text;
p.setHydra(true);
const on = p.$("#hydra-note").text;
same([p.hydraOn(), p.$("#hydra-opts").hidden, p.$("#hydra-more").text, p.$("#hydra-badge").attrs["aria-pressed"], p.calls], [true, false, "3 computers", "true", [["kept", "chimera.hydra", "1"]]], "on, it says how many computers there are, and it's kept");
for (const [what, note] of [["off", off], ["on", on]]) same([/game with many worlds, a big table, a pile of mails, a set of texts/.test(note), (note.match(/[.](\s|$)/g) || []).length, /piece|cut|start/i.test(note)], [true, 2, false], `${what}, two plain sentences say what goes to all of them`);
same([/^You can leave it on: a question, a letter or a page still comes from one computer\./.test(on), /^One computer does everything\./.test(off)], [true, true], "and what doesn't");
same(words(p.$("#hydra-who").html), "Studio big:35b · 3 at once; Attic mid:12b; Laptop small:9b;", "each with its model, and how many answers at once where that's more than one");
same(p.$("#hydra-absent").text, "", "nobody is missed");
const only = page({ pick: "engine:big", engines: [{ id: "big", name: "Big One", status: "ready" }], devices: [], on: true });
only.syncHydra();
same([only.$("#hydra-note").text, only.$("#hydra-absent").text], ["No other computer is lending right now, so one computer does everything.", "This computer isn't among them while Big One is running on it."], "an engine here and nobody else: that's no lack of models");
p = page({ devices: three, pick: "mid:12b", on: true, better: true });
p.syncHydra();
same([p.hydraWho().map((w) => w.model), p.$("#hydra-more").text], [["mid:12b", "mid:12b", "small:9b"], "3 computers, keeps improving"], "the picked model wherever it is");
same(/@media \(max-width: 520px\) \{ \.hydra-more \{ display: none; \} \}/.test(read("app.css")), true, "a phone's row under the box has no room for how many");
p = page({ on: true });
p.syncHydra();
same([p.hydraWho().map((w) => [w.name, w.seats]), / No other computer is lending right now, so this one does those too\.$/.test(p.$("#hydra-note").text), p.$("#hydra-more").text], [[["Studio", 1]], true, "1 computer"], "alone it does all of it");

// Only Offline rules it out: an engine answers what's for one computer, and the others do pieces.
p = page({ mode: "offline", devices: three, on: true });
p.syncHydra();
same([p.hydraOn(), p.$("#chk-hydra").disabled, p.$("#hydra-note").text.startsWith("Offline"), p.$("#hydra-badge").classes.has("cant")], [false, true, true, true], "it can't be on while Offline, and says why");
p = page({ devices: three, pick: "engine:big", engines: [{ model: "engine:big", name: "Big One", status: "ready" }], on: true });
p.$("#sel-model").value = "engine:big";
p.syncHydra();
same([p.hydraOn(), p.$("#chk-hydra").disabled, /Big One/.test(p.$("#hydra-note").text), p.hydraWho().map((w) => w.name), p.$("#hydra-absent").text], [true, false, false, ["Attic", "Laptop"], "This computer isn't among them while Big One is running on it."], "with an engine it's on, and says who isn't there");
p = page({ devices: [{ ...three[0], gives_way: true }, three[1]], on: true });
p.syncHydra();
same([p.hydraWho().map((w) => w.name), p.$("#hydra-absent").text], [["Attic"], "This computer isn't among them while another program of yours needs it."], "nor one that its person needs");

// ---------- the line under a reply ----------
same([p.hydraLine({}), words(p.hydraLine({ hydra: "it's one text" })), (p.hydraLine({ hydra: "it's one text" }).match(/title="([^"]*)"/) || [])[1], (p.hydraLine({ hydra: 'It\'s "one" <b>.' }).match(/title="([^"]*)"/) || [])[1]],
  ["", "Hydra: one computer.", "It&#39;s one text.", "It&#39;s &quot;one&quot; &lt;b&gt;."], "that one computer wrote it, and why as a sentence");
const fillMeta = new Function("esc", "metaText", "hydraLine", cut(app, "fillMeta") + "\nreturn fillMeta;")(esc, () => "Ran here with mid:12b.", p.hydraLine);
const meta = {};
fillMeta(meta, {});
fillMeta(meta, { hydra: "x" });
same([meta.textContent, words(meta.innerHTML)], ["Ran here with mid:12b.", "Ran here with mid:12b. Hydra: one computer."], "in the line with the rest");
same(/\.hy-one \{[^}]*border: 0;[^}]*color: inherit; font: inherit;/.test(read("app.css")), true, "and no louder than it");

// ---------- at work in the open chat ----------
const run = (state, more = {}) => ({ role: "assistant", _session: "c1", long_run: { hydra: true, state }, ...more });
p = page({ msgs: [run("done"), run("working")] });
p.hydraBusy();
same([p.env.chat.busy, p.calls], [{ kind: "run", id: "c1" }, [["busy", true]]], "Stop is there while they're at work");
p.hydraBusy();
same(p.calls.length, 1, "once");
p.msgs[1].long_run.state = "stopped";
p.hydraBusy();
same([p.env.chat.busy, p.calls[1]], [null, ["busy", false]], "and goes with the run");
for (const [what, msgs, more] of [["a script's run", [run("working", { long_run: { state: "working" } })]], ["a chat that has gone on", [run("working"), { role: "assistant", _session: "c1" }]], ["another chat's", [run("working", { _session: "c0" })]], ["no chat", [run("working")], { current: null }], ["an empty one", []]]) {
  p = page({ msgs, ...more });
  p.hydraBusy();
  same([p.hydraAtWork(), p.env.chat.busy], [false, null], `not for ${what}`);
}
p = page({ msgs: [run("working")] });
p.env.chat.busy = { kind: "gen", id: "g1" };
p.hydraBusy();
same([p.env.chat.busy.id, p.calls], ["g1", []], "a reply that's being written keeps its own");
// The stream of a reply that became a run has ended: Stop stays, and the chat is looked at.
p = page({ msgs: [{ role: "assistant", _session: "c1", status: "pending", gen_id: "g1", _became: true }] });
p.hydraTook();
same([p.env.chat.busy, p.calls], [{ kind: "run", id: "c1" }, [["busy", true], ["looked", "c1"]]], "from the moment it is one");
p = page({ msgs: [{ role: "assistant", _session: "c1", status: "" }] });
p.hydraTook();
same(p.calls, [], "any other reply ends as ever");
p.hydraWaits();
p.$("#prompt").value = "And one more";
p.hydraWaits();
same([p.said.length, /^Your computers are still at work in this chat\. Stop them first, or write in a new chat\.$/.test(p.said[0])], [1, true], "Enter says why nothing goes");
// Stopped at a pixel game, what was finished goes into it for some seconds: a message sent then waits, and its reply says so.
const ends = "Stopped. What's finished is being put into the game", stopped = (state, says, more) => page({ msgs: [run(state, { long_run: { hydra: true, state, says }, ...more })] }).hydraEnding();
same([stopped("stopped", ends), stopped("working", ends), stopped("stopped", "2 worlds and 4 monsters"), stopped("stopped", ends, { _session: "c0" }), page({ msgs: [run("stopped"), { role: "assistant" }] }).hydraEnding(), page().hydraEnding()], [true, false, false, false, false, false], "only for as long as that takes");
// Stop has such a message not sent. One that waits for something else isn't this one's to stop.
const waiting = (what, current = "c1") => { const q = page({ msgs: [run("stopped"), { role: "assistant", status: "pending", _runner: what || page().HYDRA_ENDING }], current }); return [q.hydraStopWaiting(current), ...q.calls]; };
same([waiting(), waiting("Waiting for the visual memory…"), waiting("", null), page().hydraStopWaiting("c1")], [[true, ["unsent", "c1", "/api/runs/c1/stop-waiting"]], [false], [false], false], "Stop while one waits for the game has it not sent");
for (const [name, what] of [["send", "a new message"], ["regenerate", "one written again"], ["editMessage", "one that was changed"]]) {
  const code = cut(app, name), at = code.indexOf("ending = hydraEnding()");
  same([at > 0 && at < code.search(/appendChild\((el|reply)\)|replaceWith\(fresh\)/), /if \(ending\) waitLine\(live, (el|fresh|reply), HYDRA_ENDING\);/.test(code)], [true, true], `${what} looks before its own reply stands there, and says it`);
}

(async () => {
  // ---------- what's sent ----------
  const sent = (hydra, better, engine) => {
    const b = new Function("$", "chat", "S", "pickedModel", "offline", "engineFor", "twinsOn", "hydraOn", "hydraBetter", "newChatEvery", "attached", cut(app, "chatBody") + "\nreturn chatBody({ message: 'Hello' });")(
      () => ({ checked: false, hidden: true, value: "" }), { current: "c1" }, { settings: {} }, () => ({ model: engine ? "engine:big" : "mid:12b" }), () => false, () => engine, () => false, () => hydra, () => better, () => 0, []);
    return [b.message, b.hydra, b.better];
  };
  same([sent(true, false), sent(true, true), sent(true, true, { model: "engine:big" })], [["Hello", true, false], ["Hello", true, true], ["Hello", true, true]], "with it on, a message says so, and whether to keep improving, with an engine too");
  same(sent(false, true), ["Hello", undefined, undefined], "with it off, a message is what it was");

  // ---------- a reply being followed ----------
  const drawn = [], el = { _m: { role: "assistant", status: "pending", content: "", gen_id: "g1" } };
  const follow = new Function("painter", "fillAssistant", "chat", "live", "railSoon", "requestAnimationFrame", "syncRegen", "vmcReplyEnded", cut(app, "liveMessage") + "\nreturn liveMessage;")(() => () => drawn.push(1), null, {}, {}, () => {}, () => {}, () => {}, () => drawn.push("ended"));
  const reply = follow(el);
  reply.on({ type: "status", reason: "Hydra looks at how your computers do this best…" });
  same([el._m._runner, drawn.length], ["Hydra looks at how your computers do this best…", 1], "it says that Hydra looks at it");
  reply.on({ type: "done", hydra: true });
  same([el._m._became, el._m.status, drawn.length], [true, "pending", 1], "a run in its place isn't an empty reply that's done: it stands till the chat is there");
  reply.on({ type: "done", hydra_why: "it's one text" });
  same([el._m.status, el._m.hydra], ["", "it's one text"], "one computer's says why, at once");

  // ---------- Stop, and what isn't offered ----------
  const stops = [], stopGen = (busy, game) => new Function("chat", "lrStop", "api", "hydraStopWaiting", "vmcStopWaiting", "liveCrowd", "liveLetGo", "toast", cut(app, "stopGen") + "\nreturn stopGen;")({ busy }, (id) => stops.push(["run", id]), async (how, url) => stops.push([how, url]), () => { if (game) stops.push(["waits for the game"]); return !!game; }, () => stops.push(["waits"]), async () => 1, () => {}, () => {});
  for (const [b, game] of [[{ kind: "run", id: "c1" }], [{ kind: "gen", id: "g1" }], [{ kind: "gen", id: "starting" }], [{ kind: "gen", id: "starting" }, true], [null]]) await stopGen(b, game)();
  same(stops, [["run", "c1"], ["POST", "/api/chat/g1/cancel"], ["waits"], ["waits for the game"]], "Stop by the message box stops the run, a reply, and a message that still waits");
  const row = (role, more = {}) => ({ _m: { role, status: "", ...more }, regen: { hidden: false }, edit: { hidden: false } });
  const chatOf = [row("user"), row("assistant"), row("user"), row("assistant", { long_run: {} }), row("user"), row("assistant")];
  const regen = (list) => { new Function("$", "$$", "chat", "liveUnsaved", "setProp", "syncChange", read("long-run.js").match(/^const lrNothing = .*$/m)[0] + "\n" + cut(app, "canBeModels") + "\n" + cut(app, "syncRegen") + "\nsyncRegen();")((q, x) => (x ? (/edit-form|bymodel/.test(q) ? null : /edit/.test(q) ? (x._m.role === "user" ? x.edit : null) : x._m.role === "user" ? null : x.regen) : {}), (q) => list.filter((x) => !/assistant/.test(q) || x._m.role === "assistant"), { current: "c1" }, () => false, (e, k, v) => { e[k] = v; }, () => {}); return [list.filter((x) => x._m.role === "user").map((x) => !x.edit.hidden), list.filter((x) => x._m.role !== "user").map((x) => !x.regen.hidden)]; };
  same(regen(chatOf), [[false, false, true], [false, false, true]], "no Edit on a message with a run after it: the run would go with it");
  same(regen(chatOf.slice(0, 4)), [[false, false], [false, false]], "and no Write again on the run");
  const ran = (run, more = {}) => regen([row("user"), row("assistant", { long_run: { hydra: true, state: "stopped", ...run }, ...more })]);
  same([ran({}), ran({ state: "working" }), ran({}, { content: "Buds." }), ran({ made: 1 }), ran({ hydra: false })], [[[true], [true]], ...Array(4).fill([[false], [false]])], "both where nothing came of a run of Hydra's: there's nothing that would go");
  same(regen([row("user"), row("assistant"), row("user"), row("assistant")]), [[true, true], [false, true]], "without one, both as ever");

  // ---------- live refresh ----------
  const liveDiff = new Function("runWords", "metaText", "messageParts", "isCodePart", "$$", "$", live.match(/^const LIVE_ASKED = .*$/m)[0] + "\n" + live.match(/^const liveSome = .*$/m)[0] + "\n" + cut(live, "liveDiff") + cut(live, "liveFacts") + cut(live, "liveCodeOnly") + "\nreturn liveDiff;")(() => ({}), () => "", () => [], () => false, () => [], () => null);
  const pending = { role: "assistant", content: "", status: "pending", gen_id: "g1", at: "1" }, became = { role: "assistant", content: "", at: "1", long_run: { hydra: true, state: "working", steps: [] } };
  same([liveDiff(pending, became), liveDiff(became, { ...became, long_run: { ...became.long_run, state: "done" } })], [["new"], ["words"]], "a reply that became a run is drawn anew in every window, a run's next word isn't");
  same(liveDiff({ role: "assistant", content: "x", at: "1" }, { role: "assistant", content: "x", at: "1", hydra: "it's one text" }), ["facts"], "and a window that didn't follow the reply hears of the one computer");
  const filled = [], liveTake = new Function("liveDiff", "liveWriting", "liveShowing", "liveNoting", "liveAdopt", "fillAssistant", cut(live, "liveTake") + "\nreturn liveTake;")(() => ["words"], () => false, () => true, () => false, (was, now) => Object.assign(was, now), (x) => filled.push(x._m.content));
  const take = (more) => liveTake({ _m: { role: "assistant", content: "a", ...more } }, { role: "assistant", content: "b", ...more }, 1);
  same([take({}), take({ long_run: {} }), filled], ["held", "changed", ["b"]], "a run goes on, and ends, while a model of it is open in the editor or its page fills the screen: another reply waits");

  // ---------- nothing of the old way is left ----------
  const html = read("index.html"), left = [...html.matchAll(/id="(chk-task|chk-loop|task-badge|long-task)"/g)].map((x) => x[1]), all = fs.readdirSync(web).filter((f) => f.endsWith(".js")).map(read).join("\n");
  same([left, /\bsetTaskMode\b|#chk-task|#chk-loop|\/api\/hydra\b|\bsendHydra\b|\bhydraFirst\b/.test(all), html.indexOf('src="hydra.js"') < html.indexOf('src="app.js"')], [[], false, true], "nothing asks for the switches and the door that are gone");
  same([/hydraOn\(\)/.test(app.replace(cut(app, "chatBody"), "").replace(/^const textsGo = .*$/m, "").replace(/^\s*\/\/.*$/gm, "")), /postReply\("\/api\/chat", body, live, base\)/.test(cut(app, "send"))], [false, true], "beside what's sent, and a text file that may go (web_hydra_file_test.js), app.js does nothing else with it on: thinking, /names and tools are as without it");
  if (fails) process.exit(1);
  console.log(`${checks} checks`);
})();
