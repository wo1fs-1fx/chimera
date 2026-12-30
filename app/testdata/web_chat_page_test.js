// Run by chat_page_test.go with Node. The chat page (web/app.js) where words could be lost or things jump: an edited
// message sent while another reply is being written, Ask it to fix that with a message half typed, Session the first time
// the chat is opened, and a long message of one line. The page's own code runs here on stand-ins.
"use strict";
const fs = require("fs"), path = require("path");
const web = path.join(__dirname, "..", "web"), read = (f) => fs.readFileSync(path.join(web, f), "utf8"), app = read("app.js");
const fn = (name) => {
  const at = app.search(new RegExp(`^(async )?function ${name}\\(`, "m")), end = app.indexOf("\n}\n", at);
  if (at < 0 || end < at) throw new Error(`app.js has moved: no ${name}`);
  return app.slice(at, end + 3);
};
const line = (start) => { const l = app.split("\n").find((x) => x.startsWith(start)); if (!l) throw new Error(`app.js has moved: no ${start}`); return l; };
let fails = 0, checks = 0;
const waits = [];
const same = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };
// Runs code of the page: any name it uses that known hasn't is a function that counts its calls.
function run(code, known, calls = []) {
  const env = new Proxy(known, { has: (t, k) => typeof k === "string", get: (t, k) => (k === Symbol.unscopables ? undefined : k in t ? t[k] : k in globalThis ? globalThis[k] : (...a) => { calls.push([k, ...a]); }) });
  return new Function("env", `with (env) { ${code} }`)(env);
}

// ---------- a message changed, and sent while another reply is being written ----------
{
  const on = {}, ta = { value: "", style: {}, scrollHeight: 40, focus() {}, addEventListener() {} }, box = [];
  const form = { addEventListener: (k, f) => { on[k] = f; }, remove() { this.gone = true; } };
  const msg = (m, i) => ({ _m: m, dataset: { index: String(i) }, classList: { contains: () => false, add() {}, remove() {} }, insertBefore() {}, get nextSibling() { return box[box.indexOf(this) + 1] || null; }, remove() { box.splice(box.indexOf(this), 1); }, replaceWith(x) { box.splice(box.indexOf(this), 1, x); } });
  const chat = { busy: null, current: "c1", count: 4, sess: null }, said = [], posted = [];
  const find = { ".bubble": { hidden: false }, textarea: ta, "#messages": { appendChild: (x) => box.push(x) }, "[data-edit-cancel]": { addEventListener() {} }, "[type=submit]": { disabled: true } };
  const known = { chat, $: (q) => find[q], document: { createElement: () => form }, messageEl: msg, toast: (words) => said.push(words), chatBody: (b) => b, postReply: (url, body) => posted.push(body), needsModel: () => false, liveMessage: () => ({}) };
  box.push(msg({ role: "user", content: "first" }, 0), msg({ role: "assistant", content: "one" }, 1), msg({ role: "user", content: "second" }, 2), msg({ role: "assistant", status: "pending", content: "tw" }, 3));
  run(`${fn("editMessage")}; return editMessage;`, known)(box[0]);
  ta.value = "first, changed";
  chat.busy = { kind: "gen", id: "g1" };
  on.submit({ preventDefault() {} });
  same([box.map((x) => x._m.content), posted, !!form.gone, ta.value], [["first", "one", "second", "tw"], [], false, "first, changed"], "while a reply is written nothing goes, and the box stays with what's typed in it");
  same(said, ["A reply is being written here. Send it once that's done."], "and it says why");
  chat.busy = null;
  on.submit({ preventDefault() {} });
  same([box.map((x) => x._m.content), posted], [["first", "one", "second", "tw"], []], "with a run after it nothing goes, and nothing leaves the page");
  find["[type=submit]"].disabled = false;
  on.submit({ preventDefault() {} });
  same([box.map((x) => x._m.content), posted], [["first, changed", ""], [{ message: "first, changed", edit_at: 0 }]], "once it's done it's sent, in place of what came after it");
}

// ---------- a setting shows as it was saved ----------
{
  const el = { dataset: { setting: "device_name" }, type: "text", value: "  Desk  ", addEventListener(k, f) { this.on = [k, f]; } }, doc = { activeElement: el };
  const S = { settings: { device_name: "Desk" } };
  let drawn = 0;
  const save = run(`${fn("saveSetting")}; return saveSetting;`, { S, document: doc, toast() {}, renderSettings: () => { drawn++; if (doc.activeElement !== el) el.value = S.settings.device_name; }, api: async (m, u, b) => ({ device_name: b.device_name.trim() || "Desk" }) });
  const later = save(el).then(async () => {
    same([S.settings.device_name, el.value, drawn, el.on[0]], ["Desk", "  Desk  ", 1, "blur"], "while you're in its box, that's left alone");
    doc.activeElement = null; el.on[1]();
    same(el.value, "Desk", "and once you leave it, it shows what was saved");
    el.value = "";
    await save(el);
    same([el.value, drawn], ["Desk", 3], "a name can't be empty: the one it has stands there again");
  });
  waits.push(later);
}

// ---------- Ask it to fix that, with a message half typed ----------
{
  const p = { value: "", dispatchEvent() {}, focus() {} }, el = { _m: { page_check: { played: "pressed keys", problems: ["script error: x is not defined"] } } };
  const act = run(`${fn("msgAction")}; return msgAction;`, { $: () => p, fixAsk: () => "Fix that." });
  const fix = "The page you wrote breaks when it runs. Chimera played it in a hidden Chrome (pressed keys) and found:\n- script error: x is not defined\n\nFix that.";
  const press = (typed) => { p.value = typed; act({ closest: () => el, dataset: { msgAct: "fixpage" } }); return p.value; };
  same(press(""), fix, "an empty box gets its words");
  same(press("  and make the sky green\n"), `${fix}\n\nand make the sky green`, "what you had typed goes with them");
  same([press(fix), press(`${fix}\n\nand make the sky green`)], [fix, `${fix}\n\nand make the sky green`], "pressed twice, it says it once");
  el._m.page_check.hints = ["the tower stands on nothing"];
  same(press(""), fix.replace("not defined\n", "not defined\n- the tower stands on nothing\n"), "what looks off goes along with what broke");
  el._m.page_check = { ok: true, played: "pressed keys", hints: ["the tower stands on nothing"] };
  same(press(""), "The page you wrote runs, but something in it looks off. Chimera played it in a hidden Chrome (pressed keys) and found:\n- the tower stands on nothing\n\nFix that.", "and has words of its own for a page that ran");
}

// ---------- what the play of a page came to ----------
{
  const box = { hidden: true }, told = (page_check) => { delete box._key; run(`${fn("fillPageCheck")}; return fillPageCheck;`, { $: () => box, esc: (x) => x.replace(/</g, "&lt;"), noBrowser: () => "" })({}, { page_check }); return box.innerHTML.replace(/<button[^>]*>([^<]*)<\/button>/g, "[$1]").replace(/<[^>]+>/g, "|").replace(/\|+/g, "|"); };
  same(told({ ok: true, secs: 6, played: "pressed keys" }), "|Chimera played the page it wrote in a hidden Chrome (6 s): it ran with no errors.|pressed keys|", "a page that ran");
  same([told({ ok: true, secs: 6, played: "pressed keys", hints: ["the <tower> stands on nothing"] }), box.className], ["|Chimera played the page it wrote in a hidden Chrome (6 s): it ran with no errors, but one thing looks off: the &lt;tower> stands on nothing|pressed keys|[Ask it to fix that]|", "page-told ok"], "one that ran, and in which something looks off");
  same(told({ secs: 6, played: "pressed keys", problems: ["x is not defined"], hints: ["the tower stands on nothing"] }), "|Chimera played the page it wrote in a hidden Chrome (6 s), and it broke: x is not defined|the tower stands on nothing|pressed keys|[Ask it to fix that]|", "one that broke");
}

// ---------- a long message of one line ----------
{
  const all = run(`${line("const allLines = ")}\nreturn allLines;`, { fmtNum: (n) => n.toLocaleString("en-US") });
  same([all(1), all(2), all(1200)], ["Show all", "Show all 2 lines", "Show all 1,200 lines"], "the button under a long message");
  same(app.split("${allLines(").length + app.split(": allLines(").length, 4, "as it's drawn, and as it's folded again");
}

// ---------- Session, the first time the chat is opened ----------
{
  const timers = [], calls = [], el = { value: "", closest: () => ({}) };
  const rail = { open: true, timer: 0 }, drawn = () => calls.splice(0).filter((c) => c[0] === "railModel").length;
  const known = { rail, S: { network: {}, settings: {}, device: {} }, view: "chat", chat: { files: [] }, awake: () => true, $: () => el, ollamaModels: () => [], offline: () => false, chatModelWait: "", chatModelSeq: 0, netMode: "hydra", engineFor: () => null, ollamaThinkLevels: () => [], pickedOllama: () => null,
    localStorage: { getItem: () => null }, setTimeout: (f) => timers.push(f), clearTimeout: () => { timers.length = 0; } };
  const page = run(`${fn("railSoon")} ${fn("renderRail")} ${fn("refreshPickers")} return { refreshPickers };`, known, calls);
  const later = () => { for (const f of timers.splice(0)) f(); return drawn(); };
  known.view = "network"; page.refreshPickers(); same([drawn(), later()], [0, 0], "while another page shows it isn't drawn");
  known.view = "chat"; page.refreshPickers(); same(drawn(), 1, "the chat opened: it's there at once, not a moment after its bare headings");
  same(later(), 0, "and drawn once");
  page.refreshPickers(); page.refreshPickers(); same([drawn(), later()], [0, 1], "news after that is gathered, as before");
}

// ---------- a page Chimera couldn't play, whose code you changed ----------
{
  const at = [], told = { insertAdjacentHTML: (where, html) => at.push([where, html]) };
  const box = { hidden: true, lastElementChild: told }, get = { insertAdjacentHTML: () => at.push(["in the button's place"]) };
  run(`${fn("fillPageCheck")}; return fillPageCheck;`, { $: (q) => (q === ".page-told" ? box : q === ".btn" ? get : null), esc: (x) => x, noBrowser: () => `<span class="atool-here"><button class="btn">Get one</button></span>` })(
    {}, { page_check: { why: "there's no Chrome on this computer to open pages in" }, as_written: "x" });
  same(at, [["beforeend", `<span class="pt-what">That was before you changed its code.</span>`]], "it stands after the button's place, which is written anew by itself");
}

// ---------- a reply selected by hand ----------
{
  const none = (css, prop) => new RegExp(`\\.code-head, \\.code-more, \\.preview-bar[^{}]*\\{[^}]*${prop}: none`).test(css);
  same([none(read("app.css"), "user-select"), none(read("webkit.css"), "-webkit-user-select")], [true, true], "a code block's buttons aren't among its words, in WebKit either");
}

Promise.all(waits).then(() => {
  console.log(`${checks - fails} of ${checks} checks passed`);
  if (fails) process.exit(1);
});
