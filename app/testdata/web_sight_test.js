// Run by web_sight_test.go with Node. What the chat page shows of an engine that sees pictures
// (engine_pictures.go): Show pictures in place of Describe pictures for a chat that sees, how
// many go and why a chat doesn't; the pictures a message showed it first among its thumbnails,
// as the copies it got, with an eye and a line saying how many and what they took; a tool
// call's picture in its fold; the window's parts counting them as Chimera sends them; and, for
// messages, rounds and chats with no picture shown, exactly what the page drew before
// (pinned by hash from the code before engines could see). Also: the size of each picture being
// attached, read as Chimera reads it, so a numbered run is counted as the model's list has it, and
// how much of each row of Session's Files it's seen it was shown.
"use strict";
const fs = require("fs"), path = require("path"), crypto = require("crypto");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const icons = fs.readFileSync(path.join(__dirname, "..", "web", "icons.js"), "utf8"); // chi, the pixel icons
const line = (p) => { const l = app.split("\n").find((x) => x.startsWith(p)); if (!l) throw new Error(`app.js has moved: no line starting ${JSON.stringify(p)}`); return l; };
const part = (from, to) => {
  const i = app.indexOf(from), j = app.indexOf(to, i);
  if (i < 0 || j < i) throw new Error(`app.js has moved: ${JSON.stringify(from)} to ${JSON.stringify(to)} isn't where this check looks`);
  return app.slice(i, j);
};
const fn = (from) => { const i = app.indexOf(from), j = app.indexOf("\n}\n", i); if (i < 0 || j < i) throw new Error(`app.js has moved: no ${from}`); return app.slice(i, j + 3); };

// The parts of app.js these come from, with what they need of the page stubbed.
const doms = { "#sel-think": { value: "high" }, "#prompt": { value: "", focus() {} }, "#sel-model": { value: "" }, "#rail-connectors": {}, "#rail-model": {}, "#rail-files": {}, "#rail-files-count": {} };
let shown = [], picked = null; // the chat's messages on the page; the engine picked
const chat = { current: "c1", sess: null, files: [], turnOff: false, describeOff: false, glbOff: false };
const $ = (s) => doms[s] || { value: "" };
const $$ = (s) => (s === "#messages .msg" ? shown : []);
const document = { addEventListener() {} };
const attachEngine = () => picked;
const md = (s) => `<p>${s}</p>`;
const railSess = () => (chat.sess && chat.sess.loaded && chat.sess.id === chat.current ? chat.sess : null);
// Session's parts (railConnectors, railModel, railFiles), for one engine on this computer and no
// network; and what attaching files draws (counted).
let railList = [], drawn = 0, isOffline = false, local = null; // local: the model in Ollama with its tools on (tools.js)
const rail = { setHTML: (el, h) => { el._html = h; }, offline: () => isOffline, lendingDevices: () => [], makesWhat: () => ["has models made for games", true],
  deviceLabel: (d) => d, forChat: () => true, railMsgs: () => railList, RAIL_ROWS: 10, fileURL: () => "", isImage: () => false,
  toast: (m) => { throw new Error(`a toast: ${m}`); }, renderAttachments: () => { drawn++; }, toolsEngine: () => local, toolsSwitchHTML: () => "<b>the switch</b>",
  noBrowser: (words) => (words.includes("there's no Chrome") ? "[a way to a browser]" : "") }; // asset-tools.js's, tested in web_asset_tools_test.js
const writes = fs.readFileSync(path.join(__dirname, "..", "web", "awake.js"), "utf8").match(/^function set(?:Text|Prop|Attr)\(.*$/gm).join("\n"); // awake.js's, that write only what's new
const code = ['"use strict";', writes, icons, "let S = null;",
  line("const esc = "), line("const fmtNum = "), line("const plural = "), line("const fmtBytes = "), line("const folderName = "),
  line("const FOLDER_ICON = "), line("const EYE_ICON = "), line("const CHI_COMPACT = "), part("const FILE_KINDS = ", "// Whether what's attached can go"), line("const ctxWordK = "), line("const ctxNum = "), fn("function fmtDur("), fn("function listWords("),
  line("const ATTACH_MAX = "), line("const isPicFile = "), line("const extOf = "), line("const SKILL_ICON = "),
  part("// list: [{file, path}], path being where", "// Files dropped, pasted or picked"),
  part("const MODEL_EXT = ", "function removeAttachment("),
  part("// The files attached to a message of yours:", "// Once the message is saved:"),
  part("// The Helpers panel (Dec 21 2026", "// End of the Helpers panel."), // the colors of a call that hands work out
  part("function roundHTML(", "function toolCalls("),
  part("// What the chat sends, part by part", "function renderContext("),
  fn("function spanTokens("), fn("function compactPlan("),
  fn("function replySent("), fn("function editLineSent("), fn("function railModel("), fn("function railConnectors("),
  part("function typingStartFor(", "function startEngineAsTyping("), fn("function railFiles("),
  fn("function growRoom("), line("const reserveRoom = "), part("const STAYS_WHOLE = ", "function chatLeftOut("), fn("function chatLeftOut("),
  "return { setS: (v) => { S = v; }, prepSwitches, showCount, attachedHTML, roundHTML, chatParts, ctxBreakHTML, chatSees, chatBlind, compactPlan, railModel, railConnectors, addFiles, railFiles, chatLeftOut, reserveRoom };",
].join("\n");
const page = new Function("$", "$$", "chat", "document", "attachEngine", "md", "railSess", ...Object.keys(rail), code)($, $$, chat, document, attachEngine, md, railSess, ...Object.values(rail));

let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };
const has = (html, words, what) => { for (const w of words) check(html.includes(w), `${what}: no ${JSON.stringify(w)} in ${html}`); };
const sha = (s) => crypto.createHash("sha256").update(s).digest("hex");
// The page without its icons, which are drawings of their own (web/icons.js, since Dec 21 2026 pixel ones):
// the hashes below are of what the page drew before engines could see, with its icons of then taken out too.
const bare = (h) => h.replace(/<svg\b[^>]*>.*?<\/svg>/gs, "");
const count = (s, sub) => s.split(sub).length - 1;
const sum = (c) => c.repeat(64);

// ---------- the switch by the attachments ----------
const tools = { describe: "qwen3.8:27b", turntables: true };
const qwen = { id: "qw", name: "Fake Next", model: "engine:qw", tools: true, sees: true, see_max: 6, picture_tokens: 1026 };
const ds = { id: "ds", name: "Fake Flash", model: "engine:ds", tools: true };
const file = (p, type = "") => ({ path: p, file: { type } });
const nine = "abcdefghi".split("").map((c) => file(`shot-${c}.png`, "image/png"));
const switches = (fs, o = {}) => {
  page.setS({ attach_tools: "tools" in o ? o.tools : tools });
  picked = "eng" in o ? o.eng : qwen;
  chat.sess = o.sess || null;
  chat.describeOff = !!o.describeOff; chat.turnOff = !!o.turnOff;
  return page.prepSwitches(fs);
};
let h = switches(nine);
has(h, ['data-prep="describe" checked', ">Show pictures (6 of 9)<", "Fake Next sees each picture itself: up to 6 go with your message", "about 1.0K tokens of its window"], "nine pictures to a new chat with an engine that sees");
check(!h.includes("Describe pictures"), "it isn't described");
h = switches(nine, { tools: {} });
check(h.includes('data-prep="describe" checked') && !h.includes("disabled"), "shown with no vision model on this computer");
check(switches(nine, { describeOff: true }).includes('data-prep="describe">') && !switches(nine, { describeOff: true }).includes('data-prep="describe" checked'), "switched off for this message");
check(switches([file("logo.png", "image/png")]).includes(">Show pictures<"), "one picture: no count");
const run = Array.from({ length: 72 }, (_, i) => file(`turn/f${String(i).padStart(2, "0")}.webp`, "image/webp"));
check(switches(run.concat([file("a.jpg", "image/jpeg"), file("b.png", "image/png")])).includes(">Show pictures (3)<"), "a numbered run counts once");
const models = [file("x.obj"), file("y.stl")];
check(switches([file("a.png", "image/png"), ...models]).includes(">Show pictures (3)<"), "a 3D model's turntable shows its first frame");
check(switches([file("a.png", "image/png"), ...models], { turnOff: true }).includes(">Show pictures<"), "not with Turntables off");
check(switches(models).includes(">Show pictures (2)<"), "models alone: their turntables' first frames");
check(!switches(models, { tools: {} }).includes("Show pictures"), "no Blender for turntables, no pictures from models");
check(!switches([file("x.svg", "image/svg+xml"), file("notes.txt", "text/plain")]).includes("pictures"), "an SVG goes as its code");
check(switches([file("pasted", "image/png")]).includes(">Show pictures<"), "a pasted picture with no name, by its type");
check(switches([file("pasted", "image/png")], { eng: ds }).includes(">Describe pictures<"), "and described for an engine that doesn't see (it had no switch before)");
// Chats that don't see: an older one on the same engine, one from before notes, one whose engine can't see now.
h = switches(nine, { sess: { id: "c1", loaded: true, note_for: "qw", tools: true, sees: false } });
has(h, [">Describe pictures (9)<", "This chat started before Fake Next could see pictures: Update this chat"], "a chat begun on it before it could see");
check(switches(nine, { sess: { id: "c1", loaded: true, legacy: true } }).includes(">Describe pictures (9)<"), "a chat from before notes");
check(switches(nine, { sess: { id: "c1", loaded: true, note_for: "qw", tools: true, sees: true } }).includes(">Show pictures (6 of 9)<"), "a chat begun seeing");
check(switches(nine, { sess: { id: "c1", loaded: true, note_for: "ds", tools: true } }).includes(">Show pictures (6 of 9)<"), "a chat moving to it starts seeing");
h = switches(nine, { eng: { ...qwen, sees: false, no_sight: "its vision projector isn't at /Volumes/Drive/mm.gguf (is the drive plugged in?)" } });
has(h, [">Describe pictures (9)<", "Fake Next can&#39;t see pictures now: its vision projector isn&#39;t at /Volumes/Drive/mm.gguf (is the drive plugged in?)"], "set up to see, but it can't now");
h = switches(nine, { eng: { ...qwen, name: 'Q "<b>x</b>"' } });
check(h.includes("Q &quot;&lt;b&gt;x&lt;/b&gt;&quot; sees each picture") && !h.includes("<b>x"), "the engine's name is escaped");
check(switches(nine, { eng: ds }) === switches(nine, { eng: { ...ds, sees: false } }), "an engine without sight: as before");

// What a message's files would show it, as the window line counts them before they're made.
check(page.showCount(nine, true) === 9, "nine pictures");
check(page.showCount(run.concat(models), true) === 3 && page.showCount(run.concat(models), false) === 1, "a run once, and the models' turntables only when they're made");
check(page.showCount(Array.from({ length: 20 }, (_, i) => file(`m${i}-x.obj`)), true) === 12, "12 turntables at most");
// Runs as the list a model gets has them (attachLines): four or more, one step apart, written one way.
const seq = (names) => names.map((n) => file(n, "image/png"));
check(page.showCount(seq(["s1.png", "s2.png", "s3.png"]), false) === 3, "three numbered files are three lines");
check(page.showCount(seq(["s01.png", "s02.png", "s03.png", "s04.png"]), false) === 1, "four are a run");
check(page.showCount(seq(["s1.png", "s2.png", "s4.png", "s5.png"]), false) === 4, "not one step apart: four lines");
check(page.showCount(seq(["s8.png", "s9.png", "s10.png", "s11.png"]), false) === 1, "unpadded, widths may differ");
check(page.showCount(seq(["s08.png", "s09.png", "s010.png", "s011.png"]), false) === 4, "padded to different widths: four lines");
check(page.showCount(seq(["a/s1.png", "a/s2.png", "b/s3.png", "b/s4.png"]), false) === 4, "a run is in one folder");
check(page.showCount(seq(["s1.png", "s2.png", "s3.png", "s4.jpg"]), false) === 4, "and of one kind of file");
check(switches(seq(["s1.png", "s2.png", "s3.png"])).includes(">Show pictures (3)<") && switches(seq(["s1.png", "s2.png", "s3.png"]), { eng: ds }).includes(">Describe pictures (3)<"), "both switches count lines");

// ---------- chatSees: the chat and its engine ----------
check(!page.chatSees(null, null) && !page.chatSees(ds, null), "no engine, or one that doesn't see");
check(page.chatSees(qwen, null), "a new chat");
check(!page.chatSees(qwen, { legacy: true }), "a chat from before notes");
check(!page.chatSees(qwen, { note_for: "qw", sees: false }) && page.chatSees(qwen, { note_for: "qw", sees: true }), "a chat begun with it keeps what it began with");
check(page.chatSees(qwen, { note_for: "ds" }) && page.chatSees(qwen, { note_for: "" }), "a chat moving to it, or never on an engine");
check(!page.chatSees({ ...qwen, sees: false }, { note_for: "qw", sees: true }), "begun seeing, but it can't see now");

// ---------- a message's files ----------
const seen = (n, c, more = {}) => ({ n, sum: sum(c), w: 1024, h: 768, tokens: 770, ...more });
const named = "abcdefghij".split("").map((c) => ({ path: `pic-${c}.png`, kind: "picture", bytes: 1000 }));
named[7] = { ...named[7], seen: seen(1, "a") };
named[9] = { ...named[9], seen: seen(2, "b", { w: 512, h: 512, tokens: 258, filled: "dark" }), shows: "a fox" };
const heic = { path: "photo.heic", kind: "picture", bytes: 900000, seen: seen(3, "c", { tokens: 1026, w: 1024, h: 1024 }) };
let msg = { role: "user", _session: "c1", attached_in: "/Users/alex/Documents/Chimera/Owls", attached: named.concat([heic, { path: "notes.md", kind: "text", bytes: 10 }]),
  files_note: "Attached files (12)…\nPictures 1 to 3 were shown to Fake Next with this message, before its words, in that order: copies at most 1,024 px across." };
h = page.attachedHTML(msg);
const thumbs = h.slice(h.indexOf('class="att-pics"'), h.indexOf("</div>", h.indexOf('class="att-pics"')));
check(count(thumbs, "<a ") === 8, `eight thumbnails: ${count(thumbs, "<a ")}`);
const order = [...thumbs.matchAll(/<img src="([^"]+)"/g)].map((x) => x[1]);
check(order[0] === `/api/files/c1/${sum("a")}` && order[1] === `/api/files/c1/${sum("b")}` && order[2] === `/api/files/c1/${sum("c")}`, `the three it was shown first, in its order, as its copies: ${order.slice(0, 3)}`);
check(order[3] === "/api/sessions/c1/attached/pic-a.png" && order[7] === "/api/sessions/c1/attached/pic-e.png", `then the rest as before: ${order.slice(3)}`);
check(count(thumbs, 'class="seen-badge"') === 3, "an eye on each picture it was shown");
has(h, ["pic-h.png\nShown to the model as picture 1: a copy 1024 × 768, about 770 tokens of its window",
  "pic-j.png\nShown to the model as picture 2: a copy 512 × 512, about 258 tokens of its window, its see-through parts on dark grey\na fox",
  "Shown to Fake Next as 3 pictures, about 2,054 tokens of its window; 8 other pictures went by their facts only", 'class="att-seen"'], "the pictures it was shown");
check(!h.includes("/attached/photo.heic"), "a HEIC isn't shown by the browser: its copy is");
check(h.includes("and 1 more") || h.includes(">notes.md<"), "the other files are still named");
// One picture, a note that doesn't name the engine, and a path that would make a tag.
h = page.attachedHTML({ role: "user", _session: "c1", attached: [{ path: "<b>x</b>.png", kind: "picture", bytes: 5, seen: seen(1, "d") }], files_note: "Attached file…" });
has(h, ["Shown to the model as a picture, about 770 tokens of its window<", "&lt;b&gt;x&lt;/b&gt;.png"], "one picture");
check(!h.includes("<b>x") && !h.includes("other picture"), "escaped, and nothing else to count");
// A numbered run: the frame it was shown stands for it, wherever it is in the list.
const frames = Array.from({ length: 5 }, (_, i) => ({ path: `run/f${i}.png`, kind: "picture", bytes: 10 }));
frames[3] = { ...frames[3], seen: seen(1, "e") };
h = page.attachedHTML({ role: "user", _session: "c1", attached: frames });
check(h.includes(`/api/files/c1/${sum("e")}`) && count(h, "<img ") === 1, "one thumbnail for the run, the one it was shown");
// Three numbered pictures aren't a run to Chimera: each it was shown has its own thumbnail.
const three = ["s1.png", "s2.png", "s3.png"].map((p, i) => ({ path: p, kind: "picture", bytes: 10, seen: seen(i + 1, String(i + 1)) }));
h = page.attachedHTML({ role: "user", _session: "c1", attached: three });
check(count(h, 'class="seen-badge"') === 3 && h.includes("Shown to the model as 3 pictures") && !h.includes("other picture"), "three shown, three thumbnails");
h = page.attachedHTML({ role: "user", _session: "c1", attached: three.slice(0, 2).concat([{ path: "s3.png", kind: "picture", bytes: 10 }]) });
has(h, ["Shown to the model as 2 pictures, about 1,540 tokens of its window; 1 other picture went by its facts only"], "two of three shown");
// A turntable whose first frame it was shown.
const turn = Array.from({ length: 72 }, (_, i) => ({ path: `x-turntable/f${String(i).padStart(2, "0")}.webp`, kind: "picture", made: "turntable", from: "x.obj", bytes: 9 }));
turn[0] = { ...turn[0], seen: seen(1, "f", { tokens: 1026 }) };
h = page.attachedHTML({ role: "user", _session: "c1", attached: [{ path: "x.obj", kind: "3d", bytes: 9, turntable: "x-turntable" }, ...turn, { path: "x-turntable/poster.webp", kind: "picture", made: "turntable", from: "x.obj" }] });
has(h, ['class="att-spin"', "72 frames, as the model was told about them, and the first was shown to it as a picture (about 1,026 tokens of its window)", '<span class="spin-badge">360°</span><span class="seen-badge">'], "a turntable it was shown");
has(h, ["Shown to the model as a picture, about 1,026 tokens"], "its line");
check(!h.includes("other picture"), "its other frames are the same run");
// A message with no picture shown draws what it did before engines could see.
const frames72 = (from, dir) => Array.from({ length: 72 }, (_, i) => ({ path: `${dir}/f${String(i).padStart(2, "0")}.webp`, kind: "picture", made: "turntable", from, bytes: 9000 }));
const plain = { role: "user", _session: "c1", attached_in: "/Users/alex/Documents/Chimera/Owls", files_note: "Attached files (5): …",
  attached: [{ path: "logo.png", kind: "picture", bytes: 4000, shows: "a black logo, the words \"Acme\"" }, { path: "notes.md", kind: "text", bytes: 300 },
    { path: "x.obj", kind: "3d", bytes: 1e7, turntable: "x-turntable" }, ...frames72("x.obj", "x-turntable"), { path: "x-turntable/poster.webp", kind: "picture", made: "turntable", from: "x.obj" },
    { path: "x-web.glb", kind: "3d", made: "glb", from: "x.obj", bytes: 1e6 }, { path: "photo.heic", kind: "picture", bytes: 900000 }] };
h = page.attachedHTML(plain);
check(sha(bare(h)) === "f09e60663c269bdf73ac1d4ffe20c73a9f11fcd90f27ede78f4ba4b4b182696c", `a message with no picture shown changed: ${h}`);
check(!h.includes("seen-badge") && !h.includes("att-seen") && !h.includes("/api/files/"), "no eye, no line, no copies");

// ---------- a tool call's picture ----------
const shot = { name: "check_page", args: { path: "game.html" }, result: "Above is a screenshot of it, shown to you at 1024 × 640 pixels.", shown: "Checked `game.html`", secs: 4, picture: { sum: sum("9"), w: 1024, h: 640, tokens: 642 } };
h = page.roundHTML({ calls: [shot] }, "c1");
has(h, [`<a class="tool-pic" href="/api/files/c1/${sum("9")}"`, 'alt="The picture it was shown" loading="lazy"', 'class="tool-seen" title="It was shown a picture with this: 1024 × 640, about 642 tokens of its window"', '<pre class="tool-result">Above is a screenshot'], "check_page's screenshot");
check(h.indexOf("tool-seen") < h.indexOf("</summary>") && h.indexOf("tool-pic") > h.indexOf("</summary>"), "the eye on its line, the picture in its fold");
check(!page.roundHTML({ calls: [shot] }, "").includes("tool-pic"), "with no chat to fetch it from, no picture");
const plainRound = { thinking: "hmm", think_s: 3, text: "Let me look.", calls: [{ name: "read_file", args: { path: "a.txt" }, result: "hello <b>", shown: "Read `a.txt`", secs: 2 }, { name: "look_at", error: true, result: "no room", shown: "Couldn't look at `a.png`" }] };
const noChrome = "Nothing was checked: check_page opens pages in a hidden Chrome, and there's no Chrome (or Chromium, or Edge) on this computer.";
h = page.roundHTML({ calls: [{ name: "check_page", args: { path: "a.html" }, error: true, shown: "Couldn't check a.html: no Chrome here", result: noChrome }] }, "c1");
has(h, ["</pre>[a way to a browser]</details>"], "a page that couldn't be checked for want of a browser");
check(!page.roundHTML({ calls: [{ name: "read_file", args: { path: "a.txt" }, result: noChrome }] }, "c1").includes("[a way"), "a file that only says so");
h = page.roundHTML(plainRound, "c1");
check(sha(bare(h)) === "231ffb39ddc3b8da8472b8577d6d0ca2390ac1dd46bd03d5da4351f5f0994bdd", `a round with no picture changed: ${h}`);

// ---------- a pick-up: it filled its window while still thinking and went on (pickup.go) ----------
const pickUpRound = { thinking: "Row 1\nRow 2 <i>", think_s: 40, pick_up: "[Chimera: your reply to this ran out of room…]\n\n```\nSUMMARY <b>\n```", calls: [] };
h = page.roundHTML(pickUpRound, "c1");
has(h, ['class="tool-call pick-up"', "Its window filled while it was still thinking", '<pre class="tool-result">[Chimera: your reply to this ran out of room…]\n\n```\nSUMMARY &lt;b&gt;\n```</pre>', "Thought for", "Row 2 &lt;i&gt;"], "a pick-up's step");
check(h.indexOf('class="think"') < h.indexOf("pick-up"), "its cut thinking, then the line it went on from");
// One that stopped after its thinking with nothing done, and was asked to carry on from it (pickup.go, Dec 21).
h = page.roundHTML({ pick_up: "[Chimera: your window was nearly full, so what the tools had given you before this and what you had thought were taken out of it. …]\n\n```\n- still to do: the <b> hall\n```", calls: [] });
check(h.includes("Its window was nearly full, so it wrote down what it needed before Chimera made room") && h.includes("still to do: the &lt;b&gt; hall") && !h.includes("Thought"), "notes before room is made show folded, under what they are"); // engine_notes.go
h = page.roundHTML({ thinking: "Plan: the hall", think_s: 240, pick_up: "[Chimera: your reply to this stopped after your thinking, with no tool call and no answer, so nothing was done. …]\n\n```\nPlan: the hall\n```", calls: [] }, "c1");
has(h, ['class="tool-call pick-up"', "It stopped after its thinking, with no call and no answer, so Chimera asked it to carry on from there", "Thought for 4 min"], "a step it was asked to carry on from");
check(!h.includes("Its window filled"), "not called a pick-up");

// ---------- the window's parts ----------
const user = (content, more = {}) => ({ role: "user", content, ...more });
const reply = (content, more = {}) => ({ role: "assistant", content, status: "", ...more });
const look = { name: "look_at", args: { path: "a.png" }, result: "Above is `a.png`.", picture: { sum: sum("1"), w: 640, h: 480, tokens: 302 } };
const put = (msgs, sess = { id: "c1", loaded: true }) => { shown = msgs.map((m, i) => ({ _m: m, dataset: { index: String(i) } })); chat.sess = sess; };
const pics = [{ path: "a.png", kind: "picture", seen: seen(1, "1", { tokens: 1026 }) }, { path: "b.png", kind: "picture", seen: seen(2, "2") }, { path: "c.txt", kind: "text" }];
const msgs = [user("look at these", { attached: pics }), reply("Two pictures.", { rounds: [{ calls: [look] }] })];
put(msgs);
const base = page.chatParts(true, undefined);
let p = page.chatParts(true, true);
check(p.pictures === 1026 + 770 + 302, `seeing: its pictures and the call's, as recorded: ${p.pictures}`);
check(p.mine === base.mine && p.calls === base.calls, "and nothing else changes");
p = page.chatParts(true, false);
check(p.pictures === 0 && p.mine === base.mine + 23 && p.calls === base.calls + 19, `not seeing: the lines in their place: ${JSON.stringify(p)}`);
check(base.pictures === 0 && JSON.stringify(page.chatParts(true)) === JSON.stringify(base), "a model that isn't an engine never gets them");
p = page.chatParts(false, true);
check(p.pictures === 1026 + 770, "without tools, the rounds don't go, nor their pictures");
const longer = [user("first"), reply("one")].concat(msgs).concat([user("next"), reply("two")]);
put(longer, { id: "c1", loaded: true, compact: { upto: 4, after: 200 } });
check(page.chatParts(true, true).pictures === 0, "a compaction's summary takes the place of the pictures it sums up");
put(longer, { id: "c1", loaded: true, compact: { upto: 2, after: 200 } });
check(page.chatParts(true, true).pictures === 1026 + 770 + 302, "the ones after the part it sums up still go");
put(msgs.concat(Array.from({ length: 40 }, (_, i) => (i % 2 ? reply(`a${i}`) : user(`q${i}`)))));
check(page.chatParts(true, true).pictures === 0, "past the newest 40 messages, they don't go");
put([user("go"), reply("Done.", { rounds: [pickUpRound] })]);
check(page.chatParts(true, true).thinking === Math.floor(pickUpRound.pick_up.length / 3) + 64, "a pick-up's line counts, not its cut thinking");
// Thinking that was ended goes again as its line alone, and one the reply was stopped right after not at all (think_enough.go).
const enoughRound = { thinking: "Plan: a fox. ".repeat(900), pick_up: `[Chimera: that was enough thinking for this step. Go on.]\n\nWhat you had thought:\n\`\`\`\n${"Plan: a fox.]\n\n".repeat(700)}\n\`\`\``, calls: [] }, enoughTokens = Math.floor("[Chimera: that was enough thinking for this step. Go on.]".length / 3) + 64;
put([user("go"), reply("A fox.", { rounds: [enoughRound] })]);
check(page.chatParts(true, true).thinking === enoughTokens, `a thought that was ended counts as its line: ${page.chatParts(true, true).thinking}`);
put([user("go"), reply("", { status: "cancelled", rounds: [enoughRound] })]);
p = page.chatParts(true, true);
check(p.thinking === 0 && p.replies === 0, `nothing of a reply that was stopped there: ${JSON.stringify(p)}`);
put([user("go"), reply("", { status: "cancelled", rounds: [{ calls: [look] }, enoughRound] })]);
p = page.chatParts(true, true);
check(p.thinking === 64 && p.calls > 64 && p.replies === 64, `but what it did before: ${JSON.stringify(p)}`);
// A call that was cut off is the same (ollama_goes_on.go): its line goes, without the thought or the words that came before it.
const lostLine = "[Chimera: your last call was cut off: it was longer than the room you had left in your window.]", lostRound = { text: "Now I write it.", thinking: "Plan: a fox. ".repeat(90), pick_up: `${lostLine}\n\nWhat you had thought:\n\`\`\`\n${"Plan: a fox. ".repeat(90)}\n\`\`\``, calls: [] };
h = page.roundHTML(lostRound, "c1");
has(h, ["Its step was too long for its window and was cut off, so Chimera had it do that in parts", '<div class="round-text"><p>Now I write it.</p></div>', "Thought"], "a step whose call was cut off");
put([user("go"), reply("It's there.", { rounds: [lostRound] })]);
check(page.chatParts(true, true).thinking === Math.floor(lostLine.length / 3) + 64, `a call that was cut off counts as its line: ${page.chatParts(true, true).thinking}`);
put([user("go"), reply("", { status: "cancelled", rounds: [lostRound] })]);
p = page.chatParts(true, true);
check(p.thinking === 0 && p.replies === 0, `nothing of a reply that was stopped there either: ${JSON.stringify(p)}`);
// Nor does the line that asks for its last word, which would forbid the tools over the next message. With that word there it goes along.
const lastRound = { pick_up: "[Chimera: no more tools in this reply: you've gone back to them 60 times. Answer the person now, in words.]", calls: [] };
put([user("go"), reply("", { status: "cancelled", rounds: [lastRound] })]);
p = page.chatParts(true, true);
check(p.thinking === 0 && p.replies === 0, `nothing of a reply that was stopped at its last word: ${JSON.stringify(p)}`);
put([user("go"), reply("Half of it.", { rounds: [lastRound] })]);
check(page.chatParts(true, true).thinking === Math.floor(lastRound.pick_up.length / 3) + 64, `with its last word the line goes along: ${page.chatParts(true, true).thinking}`);
// An answer that was gone over goes again with the line about it, till room is made of an earlier one's (twins_tools.go).
const overRound = { thinking: "Hm. ".repeat(30), text: "The boat leaves at nine. ".repeat(20), pick_up: "[Chimera: before the person gets this, Remus has gone over it. He found one thing.]", calls: [] };
const overTokens = Math.floor((overRound.thinking.length + overRound.text.length) / 3) + 64;
put([user("go"), reply("Done.", { rounds: [overRound] })]);
check(page.chatParts(true, true).thinking === overTokens + Math.floor(overRound.pick_up.length / 3) + 64, "an answer that was gone over counts with its line");
check(page.chatLeftOut(undefined, true).thinking === overTokens, `and is left out where room is made: ${JSON.stringify(page.chatLeftOut(undefined, true))}`);
// So does one that ended since it had used up what one message may have made (ollama_goes_on.go). Stopped right there, it goes without the line.
const moreRound = { ...overRound, pick_up: "[Chimera: before the person gets this, go on with it: you can have as many pictures and models made again as this reply has had so far.]" };
h = page.roundHTML(moreRound, "c1");
has(h, ["It had used up the pictures or 3D models one message can have, so Chimera gave it as many again", "The boat leaves at nine."], "a step that had used up what it may have made");
check(!h.includes("Its page broke"), "not called a page that broke");
put([user("go"), reply("Done.", { rounds: [moreRound] })]);
check(page.chatParts(true, true).thinking === overTokens + Math.floor(moreRound.pick_up.length / 3) + 64, "its answer counts with its line");
put([user("go"), reply("", { status: "cancelled", rounds: [moreRound, enoughRound] })]);
p = page.chatParts(true, true);
check(p.thinking === overTokens && p.replies === 64, `and alone when it was stopped there: ${JSON.stringify(p)}`);
// So does one whose facts were looked over (hydra_facts_out.go), and what they came to is said: the page had none of them, or its model hadn't heard yet.
const factsRound = (points) => ({ ...overRound, pick_up: `[Chimera: before the person gets this, its facts were looked over by a program.\n\n${points}]` });
h = page.roundHTML(factsRound("1. The page doesn't load `facts.js`, where everything is.\n\n2. What the other computers looked up is all in `facts.js` now."), "c1");
has(h, ["Its page didn't take what your other computers had looked up, so Chimera had it put that right", "The boat leaves at nine."], "a page that had none of its facts");
h = page.roundHTML(factsRound("What the other computers looked up is all in `facts.js` now."), "c1");
has(h, ["All that your other computers had looked up was there by then, so Chimera had it go over its page with that"], "a model that hadn't heard of them yet");
check(!h.includes("Its page broke") && !h.includes("tried its page out"), "not called a page that broke");
put([user("go"), reply("Done.", { rounds: [factsRound("x")] })]);
check(page.chatParts(true, true).thinking === overTokens + Math.floor(factsRound("x").pick_up.length / 3) + 64, "its answer counts with its line");
const leftRound = { pick_up: "[Chimera: that reply ended before you heard what the other computers had looked up. By then `facts.js` had parks: 5 rows.]", calls: [] };
has(page.roundHTML(leftRound, "c1"), ["It ended before it heard what your other computers had looked up, so it hears that with your next message"], "one that ended first");
put([user("go"), reply("", { status: "cancelled", rounds: [leftRound] })]);
check(page.chatParts(true, true).thinking === Math.floor(leftRound.pick_up.length / 3) + 64, "and that line goes along, also of one that was stopped");
put([user("go"), reply("", { status: "cancelled", rounds: [lostRound, enoughRound, leftRound] })]);
check(page.chatParts(true, true).thinking === Math.floor(leftRound.pick_up.length / 3) + 64, `but not the lines before it that had it go on: ${page.chatParts(true, true).thinking}`);
put([user("go", { docs_line: "x".repeat(2998) })]);
check(page.chatParts(false).mine === 1000 + 64, `the passages and pages a message went with count: ${page.chatParts(false).mine}`);
put([]);
check(Object.values(page.chatParts(true, true)).every((v) => typeof v === "number"), "only token counts in the parts");
// The grid: a row for the pictures only when there are some.
const vals = { system: 1200, tools: 900, notes: 40, summary: 300, mine: 3000, files: 700, skills: 100, replies: 5000, thinking: 800, calls: 2000, draft: 30 };
h = page.ctxBreakHTML(vals, 32768);
check(sha(bare(h).replaceAll("#7572ee", "#f2a1c0")) === "55589c2807d9cfe81e8d3c31ed8f1230da8ef6cfc8dc77995b80d9f831ad962b" && h.includes("#7572ee") && // (but for the skills' color, the user's wish of Dec 27 2026)
   page.ctxBreakHTML({ ...vals, pictures: 0 }, 32768) === h, `no pictures: the grid as before: ${h}`);
h = page.ctxBreakHTML({ ...vals, pictures: 2098 }, 32768);
has(h, ["<span>Pictures it's shown</span><b>2.0K</b>", 'title="Pictures it&#39;s shown"'], "a row and squares for the pictures");
check(h.indexOf("Notes on your files") < h.indexOf("Pictures it") && h.indexOf("Pictures it") < h.indexOf("Skills it was given"), "after the notes on your files");

// ---------- a chat begun seeing whose engine can't see now ----------
const toolNames = ["list_files", "read_file", "search_files", "look_at", "write_file", "edit_file", "run_script", "check_page"];
const blindQw = { ...qwen, sees: false, no_sight: "its vision projector isn't at /Volumes/Drive/mm.gguf (is the drive plugged in?)", tool_names: toolNames };
const begun = (more = {}) => ({ id: "c1", loaded: true, note_for: "qw", tools: true, tool_names: toolNames, sees: true, ...more });
check(page.chatBlind(blindQw, begun()), "begun seeing on it, and it can't see now");
check(!page.chatBlind(qwen, begun()), "begun seeing on it, and it sees");
check(!page.chatBlind(blindQw, begun({ note_for: "ds" })), "begun on another engine");
check(!page.chatBlind(blindQw, { id: "c1", loaded: true, legacy: true }), "a chat from before notes");
check(!page.chatBlind(blindQw, begun({ sees: false })), "begun blind");
check(!page.chatBlind(blindQw, null) && !page.chatBlind(null, begun()), "a new chat, or no engine");
// Session's Connectors: look_at and check_page say it can't be shown pictures now, and why (Go's
// blind), not that a vision model looks for it; Model says its pictures go as a line.
const connectors = (eng, sess, more = {}) => {
  page.setS({ engines: [eng], attach_tools: { describe: "qwen3.8:27b", turntables: true }, device: { id: "me" }, ...more });
  chat.sess = sess;
  page.railConnectors(eng, false);
  return doms["#rail-connectors"]._html;
};
const rowOf = (h, tool) => { const i = h.indexOf(`<code>${tool}</code>`); return i < 0 ? "" : h.slice(h.lastIndexOf("<li", i), h.indexOf("</li>", i)); };
h = connectors(blindQw, begun());
has(rowOf(h, "look_at"), ['<li class="off">', "can&#39;t show it pictures now: its vision projector isn&#39;t at /Volumes/Drive/mm.gguf (is the drive plugged in?)"], "look_at in a chat begun seeing, its engine's drive gone");
check(!h.includes("through qwen3.8"), `no vision model looks for it: ${rowOf(h, "look_at")}`);
has(rowOf(h, "check_page"), ["opens its pages in a hidden Chrome (it can&#39;t see the screenshot now)"], "check_page then");
check(rowOf(connectors({ ...blindQw, no_sight: "" }, begun()), "look_at").includes("can&#39;t show it pictures now: its server is running without its vision projector"), "its server running without its projector");
check(rowOf(connectors({ id: "qw", name: "Fake Next", model: "engine:qw", tools: true, tool_names: toolNames }, begun()), "look_at").includes("can&#39;t show it pictures now: engines.json names no vision projector for it now"), "no projector named now");
h = connectors({ ...qwen, tool_names: toolNames }, begun());
check(rowOf(h, "look_at").includes("shows it a picture itself") && !rowOf(h, "look_at").includes('class="off"') && rowOf(h, "check_page").includes("and sees a screenshot"), "a chat that sees: as before");
h = connectors(blindQw, begun({ sees: false }));
check(rowOf(h, "look_at").includes("pictures, through qwen3.8:27b") && rowOf(h, "check_page").includes("hidden Chrome</span>"), `a chat begun blind: as before: ${rowOf(h, "look_at")}`);
chat.sess = begun();
page.railModel(blindQw, false);
check(doms["#rail-model"]._html.includes("This chat's pictures go to it as a line saying they can't reach it, until it can see again."), "Model: its pictures go as a line");
chat.sess = begun({ note_for: "ds" });
page.railModel(blindQw, false);
check(!doms["#rail-model"]._html.includes("go to it as a line"), "Model: not for a chat begun elsewhere");
for (const [set, want] of [[{}, "Only your chats here use it; it's never lent."], [{ lend: true }, "Your chats here use it, and so can your network."],
  [{ lend: true, by_name_only: true }, "Your chats here use it, and so can your network, by its name."]]) {
  page.railModel({ ...blindQw, ...set }, false);
  check(doms["#rail-model"]._html.includes(want), `Model: who uses it: ${JSON.stringify(set)}: ${doms["#rail-model"]._html}`);
}
// A model in Ollama with its tools on: they're the ones its next message goes with, whatever another engine or an
// older chat began with, and there's nothing to update. Its own start counts, as an engine's does.
local = { id: "ollama:tiny:4b", ollama: true, name: "tiny:4b", tools: true, tool_set: 13, tool_names: ["list_files", "read_file", "run_script"] };
const here = (sess) => { page.setS({ attach_tools: {}, device: { id: "me", name: "Mac" }, ollama: { status: "running", models: [] }, network: {} }); chat.sess = sess; page.railConnectors(null, false); return doms["#rail-connectors"]._html; };
for (const [sess, what] of [[null, "a new chat"], [{ id: "c1", loaded: true, legacy: true }, "a chat from before notes"], [begun({ note_for: "ds", tool_set: 6 }), "a chat begun on another engine"]]) {
  h = here(sess);
  has(h, ["<b>the switch</b>", "Its tools · 3", "<code>run_script</code>", "Anywhere else on this computer it asks you first."], what);
  check(!h.includes("data-rail-act") && !h.includes("from before tools") && !h.includes("Before it gets your files"), `${what}: nothing to update: ${h}`);
}
has(here({ id: "c1", loaded: true, note_for: "ollama:tiny:4b", tools: true, tool_set: 13, tool_names: ["list_files", "read_file"] }), ["Its tools · 2", "It started with 2 tools: updating it adds run_script. tiny:4b then reads the whole chat again once.", 'data-rail-act="update"'], "its own start, from before a tool was there");
local = null;
check(!here(null).includes("Its tools"), "with its tools off, none are listed");
// Tool set 7 (Dec 9) has set 6's names, with a check_page that scrolls: a chat on an older set is
// offered the update by the set's number, as one missing tools is by their names.
const fourteen = ["list_files", "read_file", "search_files", "look_at", "write_file", "run_script", "check_page", "ask_computer", "read_skill", "edit_file", "make_assets", "asset_status", "web_search", "read_url"];
const seven = { id: "qw", name: "Fake Next", model: "engine:qw", tools: true, tool_names: fourteen, tool_set: 7 };
const onSet = (set, names = fourteen, more = {}) => ({ id: "c1", loaded: true, note_for: "qw", tools: true, tool_names: names, tool_set: set, ...more });
h = connectors(seven, onSet(6));
has(h, ["Its check_page sees only the top of a page: updating it lets check_page scroll down one. Fake Next then reads the whole chat again once.", 'data-rail-act="update"'], "a set 6 chat, its names the same");
h = connectors(seven, onSet(7));
check(!h.includes('data-rail-act="update"') && !h.includes("scroll down"), `a set 7 chat: nothing to update: ${h}`);
has(connectors(seven, onSet(5, fourteen.slice(0, 12))), ["It started with 12 tools: updating it adds web_search and read_url, lets check_page scroll down its pages. "], "a set 5 chat");
check(!connectors(seven, onSet(6, fourteen, { note_for: "ds" })).includes("scroll down"), "a chat begun on another engine (its next reply starts it anew)");
check(!connectors({ ...seven, tool_set: 6 }, onSet(6)).includes('data-rail-act="update"'), "an engine whose newest set is 6");
check(!connectors(seven, onSet(6, fourteen, { tools: false })).includes("scroll down"), "a chat without its tools");
// Tool set 8 (Dec 16) has set 7's names, with a read_file and a look_at that say they read PDFs
// (pdf_read.go): an older chat is offered the update by the set's number too.
const eight = { ...seven, tool_set: 8 };
has(connectors(eight, onSet(7)), ["Its look_at can't be asked for a PDF's page: updating it lets look_at look at a PDF's pages. Fake Next then reads the whole chat again once.", 'data-rail-act="update"'], "a set 7 chat");
has(connectors(eight, onSet(6)), ["Its check_page sees only the top of a page: updating it lets check_page scroll down one, lets look_at look at a PDF's pages. "], "a set 6 chat, with a set 8 engine");
has(connectors(eight, onSet(5, fourteen.slice(0, 12))), ["It started with 12 tools: updating it adds web_search and read_url, lets check_page scroll down its pages, lets look_at look at a PDF's pages. "], "a set 5 chat, with a set 8 engine");
h = connectors(eight, onSet(8));
check(!h.includes('data-rail-act="update"') && !h.includes("PDF's page"), `a set 8 chat: nothing to update: ${h}`);
check(!connectors(eight, onSet(7, fourteen, { note_for: "ds" })).includes("PDF's page"), "a set 7 chat begun on another engine");
check(rowOf(connectors(eight, onSet(8)), "read_file").includes("reads files, PDFs too"), "read_file's row");
// Offline, its web tools are off, as ask_computer is (offlineWeb in engine_tools_web.go); so are they
// when web search is off in Settings.
h = connectors(eight, onSet(8));
check(rowOf(h, "web_search").includes("searches the web itself") && rowOf(h, "read_url").includes("reads pages it finds") && !rowOf(h, "web_search").includes('class="off"'), `its web tools: ${rowOf(h, "web_search")}`);
isOffline = true;
h = connectors(eight, onSet(8));
for (const t of ["web_search", "read_url", "ask_computer"]) has(rowOf(h, t), ['<li class="off">', "off while Offline"], `${t} while Offline`);
isOffline = false;
h = connectors(eight, onSet(8), { settings: { web_search: { on: false } } });
for (const t of ["web_search", "read_url"]) has(rowOf(h, t), ['<li class="off">', "web search is off in Settings"], `${t} with web search off`);

// Tool set 9 (Dec 20) adds start_jobs and job_results: a set 8 chat is offered them by name.
const sixteen = [...fourteen, "start_jobs", "job_results"], setNine = { ...seven, tool_names: sixteen, tool_set: 9 };
has(connectors(setNine, onSet(8)), ["It started with 14 tools: updating it adds start_jobs and job_results. "], "a set 8 chat, with a set 9 engine");
check(!connectors(setNine, onSet(9, sixteen)).includes('data-rail-act="update"') && rowOf(connectors(setNine, onSet(9, sixteen)), "start_jobs").includes("no other computer is lending"), "a set 9 chat, nobody lending");
// Tool set 10 (Dec 21) has set 9's names, with a start_jobs that sets how much a job thinks and a check_page
// that takes a query: a set 9 chat is told, by its number, and offered the update; a set 10 chat isn't.
const setTen = { ...setNine, tool_set: 10 };
has(connectors(setTen, onSet(9, sixteen)), ["Its start_jobs can't say how much a job thinks: updating it lets start_jobs set that for each job and check_page open a page with a ?query. ", 'data-rail-act="update"'], "a set 9 chat, with a set 10 engine");
check(!connectors(setTen, onSet(10, sixteen)).includes('data-rail-act="update"'), "a set 10 chat");
has(connectors(setTen, onSet(8)), ["It started with 14 tools: updating it adds start_jobs and job_results. "], "a set 8 chat, with a set 10 engine");

// Tool set 11 (Dec 21, later): a check_page that uses a page, a job_results that gives each answer as it lands.
const setEleven = { ...setNine, tool_set: 11 };
has(connectors(setEleven, onSet(10, sixteen)), ["Its check_page can only look at a page: updating it lets check_page click, type and hold keys on one, at a phone's size too, and job_results give each answer as it lands. ", 'data-rail-act="update"', ">opens its pages in a hidden Chrome<"], "a set 10 chat, once its engine's newest is 11");
has(connectors({ ...setEleven, sees: true }, onSet(10, sixteen)), ["as it lands, and lets Fake Next see its pictures. "], "a set 10 chat that began without sight");
has(connectors(setEleven, onSet(9, sixteen)), ["open a page with a ?query, lets check_page click, type and press keys on a page. "], "a set 9 chat gets both");
has(connectors(setEleven, onSet(7)), ["updating it adds start_jobs and job_results, lets look_at look at a PDF's pages, lets check_page click, type and press keys on a page. "], "a set 7 chat too");
h = connectors(setEleven, onSet(11, sixteen));
check(!h.includes('data-rail-act="update"') && h.includes("opens its pages in a hidden Chrome, clicks and plays them<"), "a set 11 chat is up to date");
check(connectors({ ...setEleven, sees: true }, onSet(11, sixteen, { sees: true })).includes("opens its pages in a hidden Chrome, clicks and plays them and sees a screenshot<"), "and one that sees");
check(connectors(setEleven, null).includes("clicks and plays them<") && !connectors(setTen, null).includes("clicks and plays"), "a chat to come has the engine's newest");

// Tool set 12 (Dec 22): check_site, so a set 11 chat is offered it by name.
const seventeen = [...sixteen, "check_site"], setTwelve = { ...setEleven, tool_names: seventeen, tool_set: 12 };
has(connectors(setTwelve, onSet(11, sixteen)), ["It started with 16 tools: updating it adds check_site. ", 'data-rail-act="update"'], "a set 11 chat, with a set 12 engine");
has(connectors(setTwelve, onSet(10, sixteen)), ["updating it adds check_site, lets check_page click, type and press keys on a page. "], "a set 10 chat too");
h = connectors(setTwelve, onSet(12, seventeen));
check(!h.includes('data-rail-act="update"') && rowOf(h, "check_site").includes("walks through every page of a site at every size") && h.includes("Its tools · 17"), "a set 12 chat is up to date");
check(h.includes("Only inside the chat's folder (it has none yet). What it writes there replaces the file; Chimera keeps the old version."), `a set 12 chat's tools stay in its folder: ${h.slice(-900)}`);

// Tool set 13 (Dec 22, night): its tools work past the folder once you say yes, and a chat has those that could
// work when it began, so an older chat is offered it by the set's number even when a new one would have fewer.
const basics = ["list_files", "read_file", "search_files", "look_at", "write_file", "edit_file", "run_script", "web_search", "read_url"], setThirteen = { ...setTwelve, tool_names: basics, tool_set: 13 };
has(connectors(setThirteen, onSet(12, seventeen)), ["Its tools stay in its folder: updating it lets them work elsewhere on this computer, once you say yes. ", 'data-rail-act="update"'], "a set 12 chat, with a set 13 engine");
has(connectors(setThirteen, onSet(10, sixteen)), ["Its check_page can only look at a page: updating it lets check_page click, type and hold keys on one"], "a set 10 chat's own reason first");
h = connectors(setThirteen, onSet(13, [...basics, "convert_file", "paint_box"]));
check(!h.includes('data-rail-act="update"') && h.includes("In the chat's folder (it has none yet). Anywhere else on this computer it asks you first. What it writes replaces the file; Chimera keeps the old version."), `a set 13 chat: ${h.slice(-900)}`);
check(rowOf(h, "list_files").includes("lists folders, and finds files by name") && rowOf(h, "convert_file").includes("in another format or size") && rowOf(h, "paint_box").includes("one of your apps"), "its tools, an app's too");
has(connectors(setThirteen, onSet(13, basics.slice(0, 7))), ["It started with 7 tools: updating it adds web_search and read_url. "], "one that began without the web");
// Tool set 14 (Dec 24) has set 13's names, with a look_at that shows a part of a picture larger.
const setFourteen = { ...setThirteen, tool_set: 14 };
has(connectors(setFourteen, onSet(13, basics)), ["Its look_at sees a picture only as a whole: updating it lets look_at look closer at a part of one. Fake Next then reads the whole chat again once.", 'data-rail-act="update"'], "a set 13 chat, with a set 14 engine");
has(connectors(setFourteen, onSet(12, seventeen)), ["Its tools stay in its folder: updating it lets them work elsewhere on this computer, once you say yes. "], "a set 12 chat's own reason first");
has(connectors(setFourteen, onSet(13, basics.slice(0, 7))), ["updating it adds web_search and read_url, lets look_at look closer at a part of a picture. "], "one that began without the web");
check(!connectors(setFourteen, onSet(14, basics)).includes('data-rail-act="update"'), "a set 14 chat has nothing to update");
check(!connectors(setFourteen, onSet(13, basics.filter((n) => n !== "look_at"))).includes("look closer"), "one that has no look_at isn't offered a better one");

// ---------- what isn't sent again once a chat is too big (engine_compact.go's compactChat) ----------
// Long results and arguments go as a line, a job's task inside start_jobs' list too; what the jobs and
// the assets said goes whole, since it can't be had again (staysWhole), unless the call failed.
{
  const words = "word ".repeat(300), est = Math.floor(words.length / 3); // 1,500 characters
  const left = (...calls) => { put([user("make it"), reply("Done.", { rounds: [{ calls }] }), user("and now")], begun()); return page.chatLeftOut(false).calls; };
  check(left({ name: "read_file", args: { path: "a.js" }, result: words }) === est - 45, "a file read goes as a line");
  for (const name of ["start_jobs", "make_assets", "job_results", "asset_status"]) {
    check(left({ name, args: {}, result: words }) === 0, `${name}'s words go whole`);
    check(left({ name, args: {}, result: words, error: true }) === est - 45, `${name} that failed goes as a line`);
  }
  check(left({ name: "start_jobs", args: { jobs: [{ name: "lion", task: words }, { name: "goat", task: words }] }, result: "2 jobs are started." }) === 2 * (est - 15), "each job's task goes as a line");
  check(left({ name: "write_file", args: { path: "a.js", content: words }, result: "Wrote a.js" }) === est - 15, "as a written file does");
}
// The room kept for thinking and the answer, held to a quarter of the window (Go's reserveRoom).
{
  const e = { thinking: ["off", "low", "high", "max"], default_thinking: "high" };
  for (const [level, top, want] of [["low", 16384, 4096], ["max", 32768, 8192], ["max", 131072, 32768], ["high", 1048576, 16384], ["off", 8192, 4096]])
    check(page.reserveRoom(e, level, top) === want, `${level} on ${top}: ${page.reserveRoom(e, level, top)}`);
}

// ---------- what Compact counts of the pictures (compact.go's compactBefore counts the same) ----------
const span = (eng, sess, pictures = true) => {
  const strip = (m) => (pictures ? m : { ...m, attached: (m.attached || []).map(({ seen, ...f }) => f), rounds: (m.rounds || []).map((r) => ({ ...r, calls: r.calls.map(({ picture, ...c }) => c) })) });
  page.setS({ engines: eng ? [eng] : [] });
  put([user("first"), reply("ok"), user("look at these", { attached: pics }), reply("Two pictures.", { rounds: [{ calls: [look] }] }), user("next"), reply("two")].map(strip), sess);
  return page.compactPlan(1);
};
const adds = (eng, sess) => span(eng, sess).tokens - span(eng, sess, false).tokens;
check(span(qwen, begun()).upto === 4, "keeping the newest exchange sums up messages 2 to 4");
check(adds(qwen, begun()) === 1026 + 770 + 302, `a chat that sees, on an engine that sees: ${adds(qwen, begun())}`);
check(adds(qwen, begun({ tools: false })) === 1026 + 770, `without its tools, its rounds don't go: ${adds(qwen, begun({ tools: false }))}`);
check(adds(qwen, begun({ sees: false })) === 23 + 19, `a chat begun blind: ${adds(qwen, begun({ sees: false }))}`);
check(adds(blindQw, begun()) === 23 + 19, `its engine can't see now: ${adds(blindQw, begun())}`);
check(adds(blindQw, begun({ tools: false })) === 23, `its engine can't see now, without tools: ${adds(blindQw, begun({ tools: false }))}`);
check(adds(null, begun()) === 23 + 19, "its engine gone from engines.json: the lines");
check(adds(qwen, { id: "c1", loaded: true, note_for: "" }) === 0 && adds(qwen, { id: "c1", loaded: true, legacy: true }) === 0, "never on an engine, or from before notes");
check(adds(qwen, begun()) === adds(qwen, begun({ note_for: "qw" })) && span(blindQw, begun()).tokens !== span(qwen, begun()).tokens, "it goes by the chat's own engine");

// ---------- Session → Files it's seen: how much of each row it was shown ----------
const railRows = (msgs) => {
  railList = msgs;
  page.railFiles();
  const out = {};
  for (const m of (doms["#rail-files"]._html || "").matchAll(/<li>(?:<a href="([^"]*)"[^>]*>)?(?:(?!<li>).)*?<bdi>([^<]*)<\/bdi><\/span><span class="how">([^<]*)<\/span>/gs)) out[m[2]] = { how: m[3], pic: m[1] || "" };
  return out;
};
const pic = (path, n, c) => ({ path, kind: "picture", bytes: 1000, ...(n ? { seen: seen(n, c) } : {}) });
let rows = railRows([{ role: "user", attached: [pic("s1.png", 1, "a"), pic("s2.png", 2, "b"), pic("s3.png", 3, "c")] }]);
check((rows["s….png"] || {}).how === "3 files, all shown", `three numbered pictures, all shown: ${JSON.stringify(rows)}`);
rows = railRows([{ role: "user", attached: [pic("s1.png"), pic("s2.png", 1, "b"), pic("s3.png", 2, "c")] }]);
check((rows["s….png"] || {}).how === "3 files, 2 shown", `the first unreadable, the other two shown: ${JSON.stringify(rows)}`);
rows = railRows([{ role: "user", attached: Array.from({ length: 72 }, (_, i) => pic(`turn/f${String(i).padStart(2, "0")}.webp`, i ? 0 : 1, "f")) }]);
check((rows["turn/f….webp"] || {}).how === "72 files, first shown", `a numbered run, shown by its first frame: ${JSON.stringify(rows)}`);
rows = railRows([{ role: "user", attached: ["IMG_1234.HEIC", "IMG_1240.HEIC", "IMG_1251.HEIC"].map((p, i) => pic(p, i + 1, "abc"[i])) }]);
check((rows["IMG_….HEIC"] || {}).how === "3 files, all shown" && rows["IMG_….HEIC"].pic === `/api/files/c1/${sum("a")}`, `photos a browser can't show, the first one it was shown standing for them: ${JSON.stringify(rows)}`);
check(railRows([{ role: "user", attached: [pic("a.png", 1, "a"), pic("b.png")] }])["a.png"].how === "1000 bytes, shown", "a picture on its own: as before");
// What tool set 13's calls leave: a file read past the folder by its path, one made or downloaded, code that was
// run by the file it's kept in; what only did something isn't a file it has seen.
{
  const did = (name, args, more = {}) => ({ name, args, shown: name, result: "ok", ...more });
  rows = railRows([{ role: "assistant", rounds: [{ calls: [did("read_file", { path: "~/Downloads/lease.pdf" }), did("list_files", { path: "~", name: "deed" }), did("convert_file", { path: "a.mov", save_as: "a.mp4" }),
    did("download_file", { url: "https://example.com/x.zip" }), did("run_script", { code: "print(1)" }, { file: "runs/script-1.py" }), did("run_command", { command: "npm test" }), did("computer", { do: "info" }),
    did("organize_files", { changes: [] }), did("paint_box", {}), did("find_pictures", { pictures: ["x"] }, { saved: { "pictures/x.jpg": "1" } }), did("job_results", {}, { saved: { "b.html": "2" } })] }] }]);
  const html = doms["#rail-files"]._html, all = [...html.matchAll(/<bdi>([^<]*)<\/bdi><\/span><span class="how">([^<]*)<\/span>/g)].map((m) => `${m[1]}: ${m[2]}`).sort();
  check(JSON.stringify(all) === JSON.stringify(["a.mp4: made", "b.html: another computer", "https://example.com/x.zip: downloaded", "pictures/x.jpg: found", "runs/script-1.py: ran", "~/Downloads/lease.pdf: read", "“deed” in ~: searched"]), `what its calls left: ${JSON.stringify(all)}`);
  // An edit that missed says so (it said nothing), and takes nothing from the ones that worked.
  const how = (...errs) => { railRows([{ role: "assistant", rounds: [{ calls: errs.map((error) => did("edit_file", { path: "a.js" }, { error })) }] }]); return (doms["#rail-files"]._html.match(/<bdi>a\.js<\/bdi><\/span><span class="how">([^<]*)</) || [])[1]; };
  for (const [errs, want] of [[[true], "couldn't change"], [[false, true], "changed"], [[false, true, false], "changed 2×"], [[true, false], "changed"]])
    check(how(...errs).replace("&#39;", "'") === want, `edits ${errs.map((e) => (e ? "missed" : "worked"))}: ${how(...errs)}`);
}
railList = [];

// ---------- the pictures being attached: their sizes, read as Chimera reads them ----------
// The headers of pictures as attach_facts.go reads them: a PNG's IHDR, a JPEG's SOF0 after an EXIF
// turn, a GIF's screen and a WebP's VP8X.
const pngHead = (w, h) => { const b = new Uint8Array(33), v = new DataView(b.buffer); b.set([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, 0x49, 0x48, 0x44, 0x52]); v.setUint32(16, w); v.setUint32(20, h); b[24] = 8; b[25] = 6; return b; };
const jpegHead = (w, h, turn = 0) => {
  const out = [0xff, 0xd8];
  if (turn) { // "Exif\0\0", then a TIFF header (big-endian) and one entry: Orientation = turn
    const seg = [0x45, 0x78, 0x69, 0x66, 0, 0, 0x4d, 0x4d, 0, 0x2a, 0, 0, 0, 8, 0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, turn, 0, 0, 0, 0, 0, 0];
    out.push(0xff, 0xe1, 0, seg.length + 2, ...seg);
  }
  out.push(0xff, 0xc0, 0, 17, 8, h >> 8, h & 255, w >> 8, w & 255, 3, 1, 0x22, 0, 2, 0x11, 1, 3, 0x11, 1, 0xff, 0xda, 0, 12);
  return new Uint8Array(out);
};
const gifHead = (w, h) => new Uint8Array([0x47, 0x49, 0x46, 0x38, 0x39, 0x61, w & 255, w >> 8, h & 255, h >> 8, 0, 0, 0]);
const webpHead = (w, h) => { const b = new Uint8Array(30); b.set(Buffer.from("RIFF\0\0\0\0WEBPVP8X\x0a\0\0\0", "latin1")); b.set([(w - 1) & 255, ((w - 1) >> 8) & 255, (w - 1) >> 16, (h - 1) & 255, ((h - 1) >> 8) & 255, (h - 1) >> 16], 24); return b; };
const draft = (name, bytes, type = "image/png") => ({ path: name, file: new File([bytes], name.split("/").pop(), { type }) });
const sizes = () => chat.files.map((x) => `${x.width}×${x.height}`).join(" ");
(async () => {
  chat.files = [];
  let before = drawn;
  await page.addFiles(["ref1.png", "ref2.png", "ref3.png", "ref4.png"].map((n, i) => draft(n, pngHead(100 * (i + 1), 80))));
  check(page.showCount(chat.files, false) === 4, `four numbered pictures of different sizes are four lines: ${page.showCount(chat.files, false)} (${sizes()})`);
  check(chat.files.every((x) => x.kind === "picture" && x.height === 80) && chat.files[3].width === 400 && drawn === before + 2, `their sizes, and drawn again once read: ${sizes()}, drawn ${drawn - before}`);
  chat.files = [];
  await page.addFiles(["f01.png", "f02.png", "f03.png", "f04.png", "f05.png"].map((n) => draft(`spin/${n}`, pngHead(320, 240))));
  check(page.showCount(chat.files, false) === 1, `frames of one size are one run: ${page.showCount(chat.files, false)} (${sizes()})`);
  chat.files = [];
  await page.addFiles(["IMG_2041.JPG", "IMG_2042.JPG", "IMG_2043.JPG", "IMG_2044.JPG"].map((n, i) => draft(n, jpegHead(400, 300, i === 1 ? 6 : 0), "image/jpeg")));
  check(page.showCount(chat.files, false) === 4 && sizes() === "400×300 300×400 400×300 400×300", `phone photos, one held upright: ${page.showCount(chat.files, false)} (${sizes()})`);
  chat.files = [];
  await page.addFiles([draft("a.gif", gifHead(7, 9), "image/gif"), draft("b.webp", webpHead(640, 480), "image/webp"), draft("c.png", new TextEncoder().encode("not a picture")), draft("d.txt", new TextEncoder().encode("hi"), "text/plain")]);
  check(sizes() === "7×9 640×480 undefined×undefined undefined×undefined" && !chat.files[2].kind && !chat.files[3].kind, `a GIF's and a WebP's sizes, and none for what isn't one: ${sizes()}`);
  // JPEGs whose size isn't in their first 64 KB (two long XMP segments before it, as Photoshop
  // writes a long history), or comes after fill bytes, or after a comment and stray bytes (with an
  // FF 00): read on, as Go's image/jpeg reads them, so five of one size are one run, as the model's
  // list has them. One held upright is turned as the EXIF in its first 64 KB says.
  const cat = (...ps) => { const out = new Uint8Array(ps.reduce((n, p) => n + p.length, 0)); let o = 0; for (const p of ps) { out.set(p, o); o += p.length; } return out; };
  const sofAt = (j) => j.findIndex((v, k) => v === 0xff && j[k + 1] === 0xc0);
  const xmp = (n) => { const s = new Uint8Array(n).fill(0x61); s.set([0xff, 0xe1, (n - 2) >> 8, (n - 2) & 255]); s.set(new TextEncoder().encode("http://ns.adobe.com/xmp/extension/\0"), 4); return s; };
  const longHead = (w, h, turn = 0) => { const j = jpegHead(w, h, turn); return cat(j.subarray(0, sofAt(j)), xmp(40000), xmp(40000), j.subarray(sofAt(j))); };
  const beforeSOF = (w, h, bytes) => { const j = jpegHead(w, h); return cat(j.subarray(0, sofAt(j)), new Uint8Array(bytes), j.subarray(sofAt(j))); };
  chat.files = [];
  await page.addFiles([jpegHead(640, 480), longHead(640, 480), beforeSOF(640, 480, [0xff, 0xff]), longHead(640, 480), beforeSOF(640, 480, [0xff, 0xfe, 0, 4, 0x68, 0x69, 0x12, 0x34, 0xff, 0x00])]
    .map((b, i) => draft(`IMG_000${i + 1}.JPG`, b, "image/jpeg")));
  check(page.showCount(chat.files, false) === 1 && sizes() === "640×480 640×480 640×480 640×480 640×480",
    `five of one size, two with it past 64 KB, one after fill bytes and one after stray bytes, are one run: ${page.showCount(chat.files, false)} (${sizes()})`);
  chat.files = [];
  const pixelsFirst = cat(new Uint8Array([0xff, 0xd8]), xmp(35000), xmp(35000), new Uint8Array([0xff, 0xda, 0, 12, 1, 1, 0, 0, 0x3f, 0, 0, 0, 0, 0]), jpegHead(640, 480).subarray(2));
  await page.addFiles([draft("upright.jpg", longHead(400, 300, 6), "image/jpeg"), draft("pixels-first.jpg", pixelsFirst, "image/jpeg")]);
  check(sizes() === "300×400 undefined×undefined", `held upright, its size past 64 KB, and one whose pixels come before its size (Go finds none): ${sizes()}`);
  chat.files = [];
  // Pasted screenshots are all image.png, and two folders may each have a logo.png: each is its own.
  const shots = [100, 200, 300].map((w, i) => ({ path: "image.png", file: new File([pngHead(w, 80)], "image.png", { type: "image/png", lastModified: i + 1 }) })), paths = () => chat.files.map((x) => x.path).join(" ");
  for (const x of shots) await page.addFiles([x]);
  await page.addFiles([shots[1]]);
  check(paths() === "image.png image-2.png image-3.png", `files of one name, and one of them twice: ${paths()}`);
  chat.files = [];
  const at = app.indexOf('$("#prompt").addEventListener("paste"'), paste = app.slice(at, app.indexOf("\n});\n", at) + 4), took = [];
  let eng = null, onPaste = null;
  new Function("$", "attachEngine", "takeFiles", "textGoes", paste)(() => ({ addEventListener: (_, f) => { onPaste = f; } }), () => eng, (l) => took.push(l.map((x) => x.path)), () => false);
  const given = ["one.png", "two.png", "words.txt"].map((name) => ({ name, type: name.endsWith("png") ? "image/png" : "text/plain" }));
  onPaste({ clipboardData: { files: given }, preventDefault() {} }); eng = {}; onPaste({ clipboardData: { files: given }, preventDefault() {} });
  check(JSON.stringify(took) === '[["one.png","two.png"],["one.png","two.png","words.txt"]]', `pasted: every picture for any model, everything for an engine: ${JSON.stringify(took)}`);
  // A spreadsheet's cells have a picture of themselves beside their words; a picture copied from a page, its address.
  const clip = (words, html) => { const c = { files: [{ name: "image.png", type: "image/png" }], types: ["Files", "text/plain", ...(html ? ["text/html"] : [])], getData: (t) => (t === "text/plain" ? words : html || "") }; let kept = false; took.length = 0; onPaste({ clipboardData: c, preventDefault() { kept = true; } }); return [took.length, kept].join(); };
  check(clip("a\tb\n1\t2", "<table>") === "0,false", "cells copied from a spreadsheet are pasted as words");
  check(clip("https://example.com/fox.png", "<img>") === "1,true" && clip("", "<img>") === "1,true" && clip("one.png", "") === "1,true", "a picture copied from a page, or a picture's file, is attached");
  console.log(`${checks - fails} of ${checks} checks passed`);
  process.exit(fails ? 1 : 0);
})().catch((err) => { console.log("FAIL:", (err && err.stack) || err); process.exit(1); });
