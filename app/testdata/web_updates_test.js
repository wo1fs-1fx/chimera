// Run by update_hub_test.go with Node, on what update_api.go really sends (the file it's given: one state's
// updates by name). A newer Chimera on the Network page and in Settings (web/updates.js): what each computer's
// row says and which button it has, the line above them, what's asked for when one is pressed, that a phone can
// only look, and that there's nothing of it at all while they all run the same.
"use strict";
const fs = require("fs"), path = require("path");
const web = (name) => fs.readFileSync(path.join(__dirname, "..", "web", name), "utf8");
const writes = web("awake.js").match(/^function set(?:Text|Prop|Attr)\(.*$/gm).join("\n");
const app = web("app.js"), given = JSON.parse(fs.readFileSync(process.argv[2], "utf8"));
const line = (start) => app.split("\n").find((l) => l.startsWith(start));
const part = (from, to) => {
  const a = app.indexOf(from), b = app.indexOf(to, a);
  if (a < 0 || b < a) throw new Error(`app.js has moved: ${from}`);
  return app.slice(a, b);
};
let checks = 0, fails = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };

// The page around it: a rack drawn by app.js itself, and the few places updates.js fills.
const listeners = {}, asked = [], toasts = [], page = { phone: false, answer: null };
const el = (id) => ({ id, hidden: true, dataset: {}, innerHTML: "" });
const places = { "#updates": el("updates"), "#upd-app": el("upd-app"), "#rack": el("rack"), "#rack-title": {}, "#rack-note": {} };
let slots = [];
const S = { version: "1.3.0", device: { id: "me", name: "FX3" }, hosting: { enabled: true }, settings: {}, network: { joined: true, ok: true, name: "FX3's network", devices: [] }, updates: null };
const env = {
  S,
  document: { documentElement: { classList: { contains: (c) => c === "remote" && page.phone } }, addEventListener: (what, f) => { listeners[what] = f; } },
  $: (q) => places[q] || null,
  $$: (q) => (q === "[data-upd-row]" ? slots : []),
  setHTML: (e, html) => { if (e.id === "rack") slots = [...html.matchAll(/data-upd-row="([^"]*)"/g)].map((m) => ({ dataset: { updRow: m[1].replace(/&amp;/g, "&") }, innerHTML: "" })); e.innerHTML = html; },
  chi: (name) => `<svg data-icon="${name}"></svg>`, renderInvite: () => {}, renderSettings: () => {}, cableTag: undefined, rackWithPairs: undefined, eyesNetSlot: () => "", renderEyes: () => {},
  api: async (method, url, body) => { asked.push(`${method} ${url} ${JSON.stringify(body)}`); if (page.answer) throw new Error(page.answer); return {}; },
  toast: (t, bad) => toasts.push([t, bad]), setTimeout: () => 0,
};
const small = ["const esc = ", "const plural = ", "const fmtGB = ", "const canChat = ", "function agoSec("].map((s) => (s.startsWith("function") ? part(s, "\n}\n") + "\n}" : line(s))).join("\n");
const rack = [part("function hwLine(info) {", "// ---------- views ----------"), part("// ---------- rack of devices ----------", "function renderInvite() {"), part("function listWords(items) {", "const STAR = "), part("function builtWhen(iso, long) {", "function renderBar() {")].join("\n");
const make = (withUpdates) => new Function(...Object.keys(env), `${writes}\n${small}\n${rack}\n${withUpdates ? web("updates.js") : ""}
  return { renderRack, unitHTML, ${withUpdates ? "renderUpdates, updatesSetting" : ""} };`)(...Object.values(env));
const plain = make(false), lib = make(true);

const text = (html) => String(html).replace(/<[^>]*>/g, "|").replace(/\|+/g, "|").replace(/&#39;/g, "'").replace(/^\||\|$/g, "");
const buttons = (html) => [...String(html).matchAll(/<button [^>]*data-upd="([^"]*)"(?: data-id="([^"]*)")?[^>]*>([^<]*)</g)].map((m) => `${m[3]} (${m[1]} ${m[2] || ""})`.replace(" )", ")"));
const pc = (id, name, more = {}) => ({ id, name, owner: "Alex", online: true, lending: false, ollama_ok: true, models: [], app_version: "1.3.0", ...more });
const show = (state, devices, { hosting = true, joined = true, phone = false } = {}) => {
  S.updates = state;
  S.network.devices = devices; S.network.joined = joined; S.hosting.enabled = hosting; page.phone = phone;
  lib.renderRack(); lib.renderUpdates();
  const row = {};
  for (const s of slots) row[s.dataset.updRow] = { says: text(s.innerHTML), press: buttons(s.innerHTML), state: s.dataset.state, html: s.innerHTML };
  return { row, line: places["#updates"].hidden ? "" : text(places["#updates"].innerHTML), press: buttons(places["#updates"].innerHTML), app: places["#upd-app"].hidden ? "" : text(places["#upd-app"].innerHTML) };
};
const three = [pc("me", "FX3"), pc("a", "FX1"), pc("b", "FX2", { online: false, last_seen_sec: 90 })];

// Nothing to say: the same page as without any of this, to the letter.
for (const [name, state] of [["the same build everywhere", given.nothing], ["a build made without a key", given.no_key], ["no word of updates", undefined]]) {
  const mixed = [...three, pc("c", "FX4", { app_version: "1.2.9" })];
  const got = show(state, mixed);
  const now = places["#rack"].innerHTML;
  plain.renderRack();
  check(now === places["#rack"].innerHTML && now.includes("Chimera 1.2.9"), `${name}: the rack is as it was`);
  check(places["#updates"].hidden && places["#upd-app"].hidden && !got.line && !got.app && !slots.length, `${name}: nothing else either: ${JSON.stringify(got)}`);
}

// The host's page, with an update to give: an older computer, one that's asleep, one on 1.2.0, and itself.
let got = show(given.ready, [...three, pc("old", "FX4", { app_version: "1.2.0" })]);
check(got.line === "Chimera 1.3.1 is ready.|Update all" && got.press.join() === "Update all (all)", `the line above: ${got.line} ${got.press}`);
check(/title="Chimera 1\.3\.1, built [^"]*2026[^"]*"/.test(places["#updates"].innerHTML), "its version and time are in its tip");
check(got.row.a.says === "Chimera 1.3.0|Update" && got.row.a.press.join() === "Update (update a)", `an older one: ${JSON.stringify(got.row.a)}`);
check(got.row.b.press.join() === "Update (update b)", "one that's asleep can be asked too");
check(got.row.old.says === "Update this one by hand once" && !got.row.old.press.length, `a 1.2.0: ${JSON.stringify(got.row.old)}`);
check(got.row.me.press.join() === "Update (update me)" && got.app === "Chimera 1.3.1 is ready.|Update", `this one, there and in Settings: ${got.app}`);
check(!places["#rack"].innerHTML.includes("Everyone should run the same Chimera version"), "a row doesn't say it twice");

// While they update.
got = show(given.going, three);
check(got.row.a.says === "Downloading 42%|Cancel" && got.row.a.press.join() === "Cancel (cancel a)" && got.row.a.state === "downloading", `downloading: ${JSON.stringify(got.row.a)}`);
check(got.row.b.says === "Updates when it's back|Cancel", `asleep, and asked: ${got.row.b.says}`);
check(got.row.me.says === "Waiting: the other computers go first|Cancel" && got.app === "Waiting: the other computers go first|Cancel", `the host goes last: ${got.row.me.says}`);
check(got.line === "3 computers to go.|Cancel" && got.press.join() === "Cancel (cancel-all)", `the line above meanwhile: ${got.line}`);
const before = places["#rack"].innerHTML;
show(given.going_on, three);
check(places["#rack"].innerHTML === before && slots.some((s) => text(s.innerHTML).startsWith("Downloading 43%")), "a download that goes on doesn't draw the rack again, only its own words");

// How it can end.
got = show(given.failed, three);
check(got.row.a.says === "Failed: no room|Try again" && got.row.a.press.join() === "Try again (again a)" && got.row.a.html.includes("It runs the build it had."), `failed: ${JSON.stringify(got.row.a)}`);
check(got.line === "Chimera 1.3.1 is ready.|Update FX1" && got.press.join() === "Update FX1 (again a)", `one computer left: ${got.line} ${got.press}`);
check(got.row.b.says === "Updated to 1.3.1" && !got.row.b.press.length && !got.row.me, `updated: ${JSON.stringify(got.row)}`);

// Another computer's page: a button for itself, none for the others.
got = show(given.member, [pc("me", "FX2"), pc("a", "FX1")], { hosting: false });
check(got.line === "Chimera 1.3.1 is ready.|Update" && got.press.join() === "Update (update me)" && got.row.me.press.length === 1 && got.row.a.says === "Chimera 1.3.0" && !got.row.a.press.length, `a member's page: ${JSON.stringify(got)}`);

// A computer on its own has no rack: the line says how it goes.
got = show(given.alone, [], { joined: false, hosting: false });
check(got.line === "Chimera 1.3.1 is ready.|Update" && got.press.join() === "Update (update me)", `alone: ${got.line}`);

// Another build of the same version has no number that tells the two apart. One computer on an older one is enough for it.
S.version = "1.3.1";
got = show(given.alone, [], { joined: false, hosting: false });
check(got.line === "A newer Chimera is ready.|Update" && got.app === "A newer Chimera is ready.|Update", `another build of the same: ${got.line} / ${got.app}`);
got = show(given.ready, three.map((d) => ({ ...d, app_version: "1.3.1" })));
check(got.line === "A newer Chimera is ready.|Update all", `on all of them: ${got.line}`);
got = show(given.ready, three.map((d) => ({ ...d, app_version: d.id === "b" ? "1.3.0" : "1.3.1" })));
check(got.line === "Chimera 1.3.1 is ready.|Update all" && got.app === "A newer Chimera is ready.|Update", `one of them is on an older one: ${got.line} / ${got.app}`);
S.version = "1.3.0";
got = show(given.alone_waiting, [], { joined: false, hosting: false });
check(got.line === "Waiting: a reply is being written|Cancel" && got.app === got.line, `alone, and waiting: ${got.line}`);

// One that can't take it says why, and offers nothing: the line above, Settings and its row.
got = show(given.cant_take, [], { joined: false, hosting: false });
check(!got.press.length && got.app === "Can't update itself: the update holds no Chimera for its system", `one that can't: ${got.line} / ${got.app}`);

// A phone looks, and presses nothing.
got = show(given.ready, three, { phone: true });
check(got.line === "Chimera 1.3.1 is ready." && !got.press.length && Object.values(got.row).every((r) => !r.press.length) && !got.app.includes("Update"), `on a phone: ${JSON.stringify(got)}`);
check(lib.updatesSetting() === "", "and has no switch for it");
page.phone = false;

// What comes from other computers is words, never more.
const bad = '<img src=x onerror="alert(1)">';
got = show({ ...given.ready, rows: { a: { state: "failed", words: bad, tip: bad, press: "again" }, '"><b>': { state: "old", words: "x", press: "update" } } }, [pc("me", "FX3"), pc("a", bad), pc('"><b>', "FX9")]);
check(![places["#rack"], places["#updates"], ...slots].some((e) => /<img|<b>\W*"/.test(e.innerHTML)), "a computer's words and name are escaped");
show({ ...given.ready, rows: { a: { state: "old", words: "x", press: '"><script>' } } }, three);
check(!slots.some((s) => s.innerHTML.includes("<button")), "a button that isn't one of ours isn't drawn");

// What an update would lose with the window: only what the next one wouldn't have again.
const held = (page, at = null) => new Function(...Object.keys(env), "liveInTheWay", "chimeraUnsaved", `${small}\n${web("updates.js")}\nreturn updateHeld();`)(
  ...Object.values({ ...env, document: { ...env.document, activeElement: at } }), page.live, page.unsaved);
const now = (what) => ({ live: () => what, unsaved: () => "the message you're writing" });
check(held(now("")) === "" && held(now(""), { dataset: {}, value: "half a message" }) === "", "what's typed in the message box isn't lost");
check(held(now("files")) === "files that aren't sent yet" && held(now("a dialog")) === "an open dialog" && held(now("words being typed")) === "words being typed", "what can't be left for the next one is said");
check(held(now("a message that wasn't sent")) === "a message that wasn't sent", "a message that couldn't be sent");
check(held({ unsaved: () => "code you changed by hand" }) === "code you changed by hand" && held({}) === "", "a page that leaves nothing says what it holds");

// The switch in Settings.
const setting = (u) => { S.updates = u; return lib.updatesSetting(); };
check(/id="upd-take" checked/.test(setting(given.ready)) && text(setting(given.ready)).startsWith("Take updates from my network"), "on by default");
check(!/checked/.test(setting(given.off)) && !/disabled/.test(setting(given.off)), "switched off");
check(/disabled/.test(setting(given.no_key)) && !/checked/.test(setting(given.no_key)) && text(setting(given.no_key)).includes("This Chimera can't take updates: it was made without an update key."), `without a key: ${text(setting(given.no_key))}`);
check(/disabled/.test(setting(given.cant)) && text(setting(given.cant)).includes("This Chimera can't update itself: /opt/chimera can't be written to."), `where it can't: ${text(setting(given.cant))}`);

// What each press asks for.
const press = async (upd, id) => {
  const b = { dataset: { upd, id }, disabled: false };
  await listeners.click({ target: { closest: (q) => (q === "[data-upd]" ? b : null) } });
  await listeners.click({ target: { closest: () => b } }); // a second click right after it does nothing
  return asked.splice(0).join(" + ");
};
(async () => {
  check(await press("update", "a") === 'POST /api/updates/send {"devices":["a"]}', "Update beside another computer");
  check(await press("again", "a") === 'POST /api/updates/send {"devices":["a"]}', "Try again");
  check(await press("update", "me") === "POST /api/updates/install {}", "Update beside this one");
  check(await press("all", "") === 'POST /api/updates/send {"all":true}', "Update all");
  check(await press("cancel", "b") === 'POST /api/updates/cancel {"devices":["b"]}', "Cancel");
  check(await press("cancel-all", "") === 'POST /api/updates/cancel {"devices":[]}', "Cancel, for all of them");
  await listeners.click({ target: {} });
  await listeners.change({ target: { id: "upd-take", checked: false } });
  check(asked.splice(0).join() === 'POST /api/updates/take {"on":false}', "the switch");
  await listeners.change({ target: { id: "something-else", checked: false } });
  check(!asked.length, "another switch isn't its business");
  page.answer = "There's no update here to send.";
  await press("all", "");
  check(toasts.length === 1 && toasts[0][0] === page.answer && toasts[0][1] === true, "a no is said");
  console.log(`${checks - fails} of ${checks} checks passed`);
  process.exit(fails ? 1 : 0);
})();
