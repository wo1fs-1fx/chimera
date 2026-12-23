// Run by web_list_test.go with Node: the chat list's menus, on the page's own code (app.js), with next to nothing on
// the screen and a stand-in Chimera behind it.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const fn = (from) => { const i = app.indexOf(from), j = app.indexOf("\n}\n", i); if (i < 0 || j < i) throw new Error(`app.js has moved: no ${from}`); return app.slice(i, j + 3); };
let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };
const settled = () => new Promise((r) => setTimeout(r, 5));

// A list with one chat and three groups, and Chimera's answers.
function list() {
  const p = { said: [], later: [], down: false, chats: [{ id: "c1", title: "River notes" }], groups: ["Work", "Home", "Trips"].map((name, i) => ({ id: `g${i}`, name })) };
  const el = (tag, more = {}) => Object.assign({ tag, on: {}, addEventListener(k, f) { this.on[k] = f; }, focus() {}, select() {}, replaceWith(x) { if (p.row.at === this) p.row.at = x; }, get isConnected() { return p.row.at === this; } }, more);
  const name = { textContent: "River notes" }, open = el("button", { name });
  p.row = { at: open };
  const $ = (q, box) => (q.startsWith(".chat-row") ? p.row : q === ".chat-open" ? (box.at === open ? open : null) : q === ".chat-name" ? box.name : null);
  const chat = { sessions: p.chats, groups: p.groups.slice(), current: null, selected: new Set(), q: "" };
  const api = async (how, where, body) => {
    if (p.down) throw new Error("Chimera isn't answering.");
    if (how === "GET") return where === "/api/sessions" ? p.chats : p.groups.slice();
    if (where === "/api/sessions/c1") return Object.assign(p.chats[0], body);
    const g = p.groups.find((x) => where.endsWith(x.id));
    p.groups.splice(p.groups.indexOf(g), 1); p.groups.splice(body.at, 0, g);
    return { ...g };
  };
  const page = new Function("$", "chat", "api", "toast", "openMenu", "live", "liveLater", "renderSessions", "renderChatHead", "CSS", "document", "plural",
    `let menuN = 0; ${app.split("\n").find((l) => l.startsWith("const mi = "))}\n${fn("async function loadSessions(")}${fn("function startRename(")}${fn("function groupMenu(")} return { startRename, groupMenu };`)(
    $, chat, api, (words) => p.said.push(words), (_, items) => { p.menu = items; }, { listAsk: 0, listGot: 0 }, (what) => p.later.push(what), () => {}, () => {}, { escape: (s) => s }, { createElement: (tag) => el(tag) }, (n, w) => `${n} ${w}`);
  return Object.assign(p, page, { chat, open, name: () => (p.row.at === open ? name.textContent : `a box: ${p.row.at.value}`), pick: async (words) => { page.groupMenu(null, "g2"); p.menu.find((x) => x.text === words).act(); await settled(); } });
}

(async () => {
  // ---------- a chat's name, typed in its row ----------
  for (const [how, typed, want] of [
    [(box) => box.on.keydown({ key: "Escape", preventDefault() {} }), "Something else", "River notes"],
    [(box) => box.on.keydown({ key: "Enter", preventDefault() {} }), "River notes", "River notes"],
    [(box) => box.on.blur(), "  ", "River notes"],
    [(box) => box.on.keydown({ key: "Enter", preventDefault() {} }), "The river", "The river"],
    [(box) => box.on.blur(), "Left by a click", "Left by a click"],
  ]) {
    const p = list();
    p.startRename("c1");
    same(p.name(), "a box: River notes", "Rename makes it a box");
    p.row.at.value = typed;
    how(p.row.at); await settled();
    same([p.name(), p.chats[0].title], [want, want], `${JSON.stringify(typed)}: the row is there again, with its name`);
  }
  {
    const p = list();
    p.startRename("c1"); p.row.at.value = "The river"; p.down = true;
    p.row.at.on.blur(); await settled();
    same([p.name(), p.said], ["River notes", ["Chimera isn't answering."]], "a name that couldn't be kept isn't shown");
  }

  // ---------- the list drawn while a title is typed ----------
  for (const typing of [true, false]) { // a chat deleted elsewhere draws it at once, say
    const marks = [];
    let went = false;
    const draw = new Function("$", "liveMark", "chat", `${fn("function renderSessions(")} return renderSessions;`)(
      (q) => (q === "#chat-tree" ? {} : typing && q === ".rename" ? {} : null), (k) => marks.push(k), { get found() { went = true; throw new Error("drawn"); } });
    try { draw(); } catch { /* it went on to draw */ }
    same([went, marks], typing ? [false, ["list"]] : [true, []], typing ? "not under a title being typed: later" : "else it's drawn");
  }

  // ---------- a group's place ----------
  {
    const p = list();
    await p.pick("Move up");
    same([p.chat.groups.map((g) => g.name), p.later], [["Work", "Trips", "Home"], []], "a group moved up stands there at once");
    await p.pick("Move down");
    same([p.chat.groups.map((g) => g.name), p.later], [["Work", "Home", "Trips"], []], "and down");
    p.down = true;
    await p.pick("Move up");
    same([p.chat.groups.map((g) => g.name), p.said], [["Work", "Home", "Trips"], ["Chimera isn't answering."]], "one that couldn't be moved says why");
  }

  // ---------- Cmd-K with the list hidden: a box that isn't shown can't be typed in ----------
  {
    const line = app.split("\n").find((l) => l.includes('=== "k" && view === "chat"')), did = [];
    if (!line) throw new Error("app.js has moved: no Cmd-K");
    let shown = false;
    const names = { e: { metaKey: true, key: "k", preventDefault() {} }, view: "chat", listShown: () => shown, setListShown: (on) => { shown = on; did.push("shown"); }, $: () => ({ focus: () => did.push(shown ? "typing" : "nothing"), select() {} }) };
    const press = () => new Function(...Object.keys(names), line)(...Object.values(names));
    press(); press();
    same(did, ["shown", "typing", "typing"], "the list comes, and its search box is typed in");
  }
  console.log(`${checks - fails}/${checks} list checks passed`);
  process.exit(fails ? 1 : 0);
})();
