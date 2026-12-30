// Run by vmc_web_test.go with Node. What the chat page draws of a chat's visual memory (vmc_chat.go,
// docs/vmc-plan.md sections 4 and 7), from the JSON Chimera gives (GET /api/sessions/{id}/vmc, a reply's
// vmc event and vmc_round, a message's vmc_line and vmc_pictures): the strip under a reply (a quiet round,
// an asked change, many changes cut to a line or two, a broken settlement and the words Ask it to put it
// back writes, a round the ratchet didn't keep, the score), Session's part (the switch, the subject, the
// round and its counts, the filmstrip and its marks, the settled list, the targets, the ratchet), a round
// opened and stepped through or compared, the brief under a message of yours, the context's Visual memory
// part, hostile part names and requests escaped, and nothing for a chat with the switch off.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const icons = fs.readFileSync(path.join(__dirname, "..", "web", "icons.js"), "utf8"); // chi, the pixel icons
const live = fs.readFileSync(path.join(__dirname, "..", "web", "live.js"), "utf8"); // livePlace, which keeps your place in a chat
const line = (p) => { const l = app.split("\n").find((x) => x.startsWith(p)); if (!l) throw new Error(`app.js has moved: no line starting ${JSON.stringify(p)}`); return l; };
const part = (from, to) => {
  const i = app.indexOf(from), j = app.indexOf(to, i);
  if (i < 0 || j < i) throw new Error(`app.js has moved: ${JSON.stringify(from)} to ${JSON.stringify(to)} isn't where this check looks`);
  return app.slice(i, j);
};
const fn = (from, of = app) => { const i = of.indexOf(from), j = of.indexOf("\n}\n", i); if (i < 0 || j < i) throw new Error(`the page has moved: no ${from}`); return of.slice(i, j + 3); };

// The page around the visual memory's parts, stubbed: the open chat, its elements, what's been drawn.
const els = {}; // "#rail-vmc" and the like
const $ = (s, el) => (el ? el.q(s) : els[s] || { value: "", textContent: "", scrollHeight: 0, scrollTop: 0, clientHeight: 0, getBoundingClientRect: () => ({ top: 0, bottom: 0 }) });
let msgEls = [];
const $$ = (s) => (s === "#messages .msg.assistant" ? msgEls.filter((e) => e._m && e._m.role === "assistant") : s === "#messages .msg" ? msgEls : []);
const chat = { current: "c1", sess: null, files: [], vmcWanted: false, vmcPendingFor: "" };
const listeners = {}; // the page's own document listeners, to drive its glue
const document = { addEventListener(type, fn) { (listeners[type] = listeners[type] || []).push(fn); }, removeEventListener() {}, activeElement: null, hidden: false, body: { appendChild() {} } };
const confirm = () => true;
let asked = []; // what the page asked Chimera for
let answer = () => null, tell = null; // what Chimera answers, and the chat's own events
const stubs = {
  setHTML: (el, h) => { if (el._html !== h) { el.innerHTML = h; el._html = h; } },
  api: async (method, url, body) => { asked.push({ method, url, body }); return answer(method, url, body); },
  fetch: async () => ({ ok: true }), readSSE: (res, on) => new Promise(() => { tell = on; }), // the chat's events: tell(ev)
  setTimeout: (f, ms) => setTimeout(f, ms / 100), // the page's waits, a hundred times as fast
  toast: () => {}, railSoon: () => {}, renderChatHead: () => {}, loadSessions: () => {}, setNote: () => {},
  sessFields: (s) => s, railSess: () => (chat.sess && chat.sess.loaded && chat.sess.id === chat.current ? chat.sess : null),
  fmtBytes: (n) => `${n} bytes`, ago: () => "2h ago", S: { ok: true }, location: { replace() {} }, lrSaid: () => 0, lrPlace: () => null,
};
const code = ['"use strict";', icons, line("const CHI_CLOSE = "), line("const esc = "), line("const plural = "), line("const fmtNum = "), fn("function listWords("), fn("function livePlace(", live),
  part("// ---------- the visual memory (vmc_chat.go)", "// ---------- a message's files (Save files) ----------"),
  "return { vmcTaskLines, vmcPicturing, vmcTargets, vmcPasses, vmcOfLedger, vmcStripHTML, vmcPendingHTML, vmcSameHTML, vmcChangesLine, vmcPutBackWords, vmcDidIt, vmcSettledHTML, vmcCandidatesHTML, vmcFilmHTML, vmcRailHTML, vmcStatusWords, vmcSentHTML, vmcStep, vmcDialogHTML, vmcFigureHTML, vmcRoundFor, vmcBase, vmcViewURL, vmcTargetURL, vmcFileURL, vmcRounds, fillVMC, railVMC, vmc, vmcReplyEnded, vmcStopWaiting, vmcUndoneWords, vmcBackHTML, vmcBackWords, vmcOrdinal, vmcKeepEmptyHTML, vmcKeepEmptyBody, vmcPartOptions, vmcRefill };",
].join("\n");
const page = new Function("$", "$$", "chat", "document", "confirm", ...Object.keys(stubs), code)($, $$, chat, document, confirm, ...Object.values(stubs));

let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };
const has = (html, words, what) => { for (const w of words) check(html.includes(w), `${what}: no ${JSON.stringify(w)} in ${html}`); };
const hasNot = (html, words, what) => { for (const w of words) check(!html.includes(w), `${what}: ${JSON.stringify(w)} in ${html}`); };
// Every tag drawn is one the page means to draw, and none has an on…= attribute: the ledger's words
// can't make HTML of their own (everything from it is escaped, so a < in the output starts a real tag).
const TAGS = /^(div|span|b|button|img|bdi|p|ul|li|label|input|select|option|details|summary|pre|a|figure|figcaption|small|h2)$/;
// Chimera's own icons (web/icons.js) hold nothing but numbers, so they're taken out first.
const ICON = /<svg class="chi[\w -]*" viewBox="0 0 16 16" aria-hidden="true"><path d="[\dMhvz .-]+"\/><\/svg>/g;
const chi = new Function(icons + "\nreturn chi;")();
function safe(drawn, what) {
  const html = drawn.replace(ICON, "");
  for (const m of html.matchAll(/<\/?([a-zA-Z0-9-]+)[^>]*>/g)) {
    check(TAGS.test(m[1]), `${what}: a tag it shouldn't make: ${m[0]}`);
    check(!/\son[a-z]+\s*=/i.test(m[0].replace(/"[^"]*"/g, '""')), `${what}: an on… attribute: ${m[0]}`); // names only: escaped values hold no "
  }
}

// ---------- a chat's visual memory, as GET …/vmc gives it ----------
const sid = "c1";
const view = (n) => ({ "three-quarter": `/api/sessions/c1/vmc/file/${n}/views/three-quarter.clay.png` });
const st = {
  on: true, subject: "machine.blend", kind: "blend", snapping: false, ratchet: false,
  subjects: ["machine.blend", { path: "build.py", kind: "script" }, "reply-page"],
  main: "three-quarter", views: ["three-quarter", "blender-front", "blender-right"],
  parts: ["Boom_Body", "Bucket", "Cab", "Track_L", "Track_R"],
  rig: { kind: "blend", main: "three-quarter", passes: ["clay", "ids", "parts"],
    views: [{ name: "three-quarter", kind: "persp", width: 1024, height: 640 }, { name: "blender-front", kind: "ortho" }, { name: "blender-right", kind: "ortho" }],
    targets: [{ view: "blender-right", image: "targets/side.jpg", note: "the spec sheet's side view" }] },
  rounds: [ // out of order on purpose: the page puts them in order
    { round: 2, at: "2026-12-14T21:00:00Z", base: 1, asked: { words: "the cab is too tall" }, settled: ["Boom_Body"], views: view(2),
      changes: [{ part: "Cab", kind: "resized", words: "Z size 1.40 to 1.20 m", asked: true }, { part: "Track_L", kind: "moved", words: "moved 0.10 m along +X" }] },
    { round: 0, at: "2026-12-14T20:00:00Z", base: -1, asked: {}, views: view(0) },
    { round: 1, at: "2026-12-14T20:30:00Z", base: 0, asked: { words: "make the boom shorter", parts: ["Boom_Body"] }, views: view(1),
      changes: [{ part: "Boom_Body", kind: "resized", words: "length 2.90 to 2.60 m", asked: true }] },
    { round: 3, at: "2026-12-14T21:30:00Z", base: 2, asked: { words: "make the tracks wider" }, rejected: true, views: view(3),
      put_back: { round: 3, back: 2, files: [{ path: "machine.blend", sum: "e3b0" }] },
      changes: [{ part: "Boom_Body", kind: "resized", words: "length 2.60 to 2.90 m" }],
      broken: [{ part: "Boom_Body", since: 1, request: "make the boom shorter", change: "length 2.60 to 2.90 m", back: true }] },
    { round: 4, at: "2026-12-14T22:00:00Z", base: 2, asked: { words: "make the tracks wider" }, best: true, score: { "three-quarter": 0.912, "blender-right": 0.874 }, views: view(4),
      changes: [{ part: "Track_L", kind: "resized", words: "Y size 0.50 to 0.60 m", asked: true }, { part: "Track_R", kind: "resized", words: "Y size 0.50 to 0.60 m", asked: true }] },
  ],
  settled: [
    { part: "Boom_Body", since: 1, request: "make the boom shorter", by: "accepted", state: "holds" },
    { part: "Bucket", since: 2, request: "the teeth face the wrong way, they should point away from the cab like on the photo", by: "accepted", state: "broken", broken_in: 4 },
    { part: "Track_L", key: "dims.x", want: 3.1, tol: 0.05, since: 3, request: "", by: "hand", state: "holds" },
  ],
  candidates: [{ part: "Cab", round: 4, request: "the cab is too tall" }],
};

// ---------- the strip under a reply ----------
const round = (n) => page.vmcRoundFor(st, n, null);
const strip = (n, o = {}) => page.vmcStripHTML(round(n), { sid, main: "three-quarter", base: page.vmcBase(round(n), page.vmcRounds(st)), ...o });
let h = strip(1);
has(h, ["<b>Round 1</b>", "Changed: ", '<bdi class="vmc-part">Boom_Body</bdi> length 2.90 to 2.60 m', '<span class="vmc-asked">(asked)</span>',
  'data-vmc-act="open" data-vmc-round="1"', 'src="/api/sessions/c1/vmc/file/1/views/three-quarter.clay.png"', 'alt="Round 1, the three-quarter view"'], "an asked change");
hasNot(h, ["vmc-broke", "Not kept", "Score", "(not asked)", "more"], "an asked change");
check(page.vmcChangesLine(round(1).changes, true).text === "Changed: Boom_Body length 2.90 to 2.60 m (asked)", `its line: ${page.vmcChangesLine(round(1).changes, true).text}`);
h = strip(2);
has(h, ['Cab</bdi> Z size 1.40 to 1.20 m <span class="vmc-asked">(asked)</span>', 'Track_L</bdi> moved 0.10 m along +X <span class="vmc-na">(not asked)</span>'], "asked first, and what wasn't asked marked");
check(h.indexOf("Cab") < h.indexOf("Track_L"), "what was asked comes first");
check(page.vmcChangesLine(round(2).changes, true).text === "Changed: Cab Z size 1.40 to 1.20 m (asked) · Track_L moved 0.10 m along +X (not asked)", `its line: ${page.vmcChangesLine(round(2).changes, true).text}`);
// A round asked for nothing (a model's own round) marks nothing as not asked.
h = page.vmcStripHTML({ round: 6, changes: [{ part: "Cab", words: "moved 0.20 m along +Y" }] }, { sid, main: "three-quarter", base: 5 });
hasNot(h, ["(not asked)"], "nothing asked: nothing not asked");
// Nor does a request that named no part ("build an excavator"): every part it added was what it asked for.
h = page.vmcStripHTML({ round: 1, asked: { words: "build an excavator with the kit" }, changes: [{ part: "Cab", kind: "added", words: "added" }, { part: "Bucket", kind: "added", words: "added" }] }, { sid, main: "three-quarter", base: 0 });
hasNot(h, ["(not asked)"], "words that named no part: nothing marked");
h = page.vmcStripHTML({ round: 2, asked: { words: "look here", markup: ["markup/three-quarter.png"] }, changes: [{ part: "Cab", words: "moved 0.10 m along +X" }] }, { sid, main: "three-quarter", base: 1 });
has(h, ["(not asked)"], "a markup that named no part of these: what changed wasn't asked");
// A quiet round: the person asked, and nothing changed.
h = page.vmcStripHTML({ round: 5, base: 4, asked: { words: "the cab door is on the wrong side" }, changes: [] }, { sid, main: "three-quarter", base: 4 });
has(h, ["<b>Round 5</b>", "Nothing changed since round 4."], "a quiet round");
hasNot(h, ["Changed:", "vmc-broke"], "a quiet round");
check(page.vmcStripHTML(round(0), { sid, main: "three-quarter", base: -1 }).includes("The starting point."), "round 0 is the starting point");
// The round it was compared with: Chimera's base, else the newest kept before it (round 3 wasn't kept).
check(page.vmcBase(round(4), page.vmcRounds(st)) === 2, "round 4 was compared with round 2");
check(page.vmcBase({ round: 4 }, page.vmcRounds(st)) === 2, "without a base, the newest kept round before it");
check(page.vmcBase({ round: 0, base: -1 }, []) === -1, "round 0 was compared with nothing");
// Many changes: what was asked first, as many as fit in a line or two, and how many more.
const many = Array.from({ length: 12 }, (_, i) => ({ part: `Track_Link_${String(i).padStart(2, "0")}`, kind: "moved", words: `moved 0.0${i % 10} m along +X`, asked: i === 9 }));
let cut = page.vmcChangesLine(many, true);
check(cut.shown >= 1 && cut.shown < 12 && cut.more === 12 - cut.shown, `the cut: ${cut.shown} shown, ${cut.more} more`);
check(cut.text.startsWith("Changed: Track_Link_09 moved 0.09 m along +X (asked) · ") && cut.text.endsWith(` · ${cut.more} more`), `asked first, then the count: ${cut.text}`);
check(cut.text.length <= 170, `a line or two: ${cut.text.length} characters`);
h = page.vmcStripHTML({ round: 7, changes: many }, { sid, main: "three-quarter", base: 6 });
has(h, [`<span class="vmc-more"> · ${cut.more} more</span>`], "the strip says how many more");
check((h.match(/class="vmc-ch"/g) || []).length === cut.shown, "the strip shows as many as the line");
// One change always shows, its words cut short when they're long.
cut = page.vmcChangesLine([{ part: "Cab", words: "retexted ".concat("word ".repeat(120)) }], false);
check(cut.shown === 1 && cut.more === 0 && cut.text.includes("…") && cut.text.length < 170, `one long change: ${cut.text}`);
cut = page.vmcChangesLine([{ part: "Arm_Body", words: "moved 0.30 m along +X", followed: "Boom_Body" }, { part: "Boom_Body", words: "moved 0.30 m along +X", asked: true }], true);
check(cut.text === "Changed: Boom_Body moved 0.30 m along +X (asked) · Arm_Body moved 0.30 m along +X (with Boom_Body)", `what moved with another part comes last: ${cut.text}`);
check(page.vmcChangesLine([], true).shown === 0 && page.vmcChangesLine(undefined, true).text === "", "no changes: no line");
// A broken settlement: in red, with Ask it to put it back, and the words that puts in the message box. In a round
// the ratchet didn't keep whose files Chimera put back (its put_back, vmc_chat.go's vmcChatUndo): nothing to ask
// for. One it put nothing back of (the reply didn't write the files itself), or only some, still asks. A reply's
// page isn't written back, so its round still asks.
h = strip(3);
has(h, ['class="vmc-strip bad rejected"', 'Broke a settled part: <bdi class="vmc-part">Boom_Body</bdi> length 2.60 to 2.90 m. It was settled in round 1 (“make the boom shorter”), and this takes it back toward how it was before. Chimera put it back.',
  '<span class="vmc-tag no"', ">Not kept</span>", "so Chimera didn&#39;t keep it: machine.blend is back as round 2 had it."], "a broken settlement in a round the ratchet didn't keep");
hasNot(h, ['data-vmc-act="putback"', "Ask it to put it back"], "a round the ratchet undid asks for nothing");
h = page.vmcStripHTML({ ...round(3), put_back: { round: 3, back: 2, left: [{ path: "machine.blend", why: "not written" }] } }, { sid, main: "three-quarter", base: 2 });
has(h, ['data-vmc-act="putback" data-vmc-i="0"', "Ask it to put it back", "so Chimera didn&#39;t keep it, and put nothing back: the reply didn&#39;t write it itself."], "a round not kept that Chimera put nothing back of still asks");
hasNot(h, ["Chimera put it back."], "  and doesn't say Chimera put it back");
h = page.vmcStripHTML({ ...round(3), put_back: { round: 3, back: 2, files: [{ path: "a.py" }], left: [{ path: "b.py", why: "changed" }] } }, { sid, main: "three-quarter", base: 2 });
has(h, ["Ask it to put it back", "a.py went back; b.py stayed as it was."], "a round not kept that Chimera put back some of still asks");
h = page.vmcStripHTML({ ...round(3), put_back: { round: 3, back: 2, why: "the ratchet was switched off while round 3 was pictured" } }, { sid, main: "three-quarter", base: 2 });
has(h, ["Ask it to put it back", "and put nothing back (the ratchet was switched off while round 3 was pictured)."], "a round not kept with the ratchet switched off meanwhile");
h = page.vmcStripHTML({ ...round(3), put_back: undefined }, { sid, main: "three-quarter", base: 2 });
has(h, ["Ask it to put it back", "and put nothing back."], "a round not kept with nothing said of it");
h = page.vmcStripHTML(round(3), { sid, main: "three-quarter", base: 2, page: true });
has(h, ['data-vmc-act="putback" data-vmc-i="0"', "Ask it to put it back", "so it isn&#39;t kept: the next round is compared with the last round kept"], "a reply's page not kept still asks for what it broke");
hasNot(h, ["Chimera put it back", "Chimera undid it"], "  and doesn't say Chimera undid it");
h = page.vmcStripHTML({ ...round(3), rejected: false }, { sid, main: "three-quarter", base: 2 });
has(h, ['data-vmc-act="putback" data-vmc-i="0"', "Ask it to put it back"], "a round that was kept asks for what it broke");
check(page.vmcPutBackWords({ part: "Bucket", since: 6, request: "the teeth face the wrong way", change: "turned 180° about Z" }, 12)
  === 'Put Bucket back the way it was in round 6 ("the teeth face the wrong way"): it was settled then, and round 12 turned it 180° about Z.', "the put-back words");
check(page.vmcPutBackWords(round(3).broken[0], 3)
  === 'Put Boom_Body back the way it was in round 1 ("make the boom shorter"): it was settled then, and round 3 changed it (length 2.60 to 2.90 m). That takes it back toward how it was before I asked.', `words that don't start with what it did: ${page.vmcPutBackWords(round(3).broken[0], 3)}`);
check(page.vmcPutBackWords({ part: "Cab_Door_L", since: 7, request: "", change: "hidden" }, 9) === "Put Cab_Door_L back the way it was in round 7: it was settled then, and round 9 hid it.", "settled by hand, no request");
check(page.vmcDidIt("resized: Z size 0.62 to 0.50 m.") === "resized it (Z size 0.62 to 0.50 m)" && page.vmcDidIt("removed") === "removed it" && page.vmcDidIt("") === "changed it", "what a round did to it");
check(page.vmcDidIt("moved 0.10 m along +X and resized: X size 2.40 to 1.80 m") === "moved it 0.10 m along +X and resized it (X size 2.40 to 1.80 m)", `each change it made: ${page.vmcDidIt("moved 0.10 m along +X and resized: X size 2.40 to 1.80 m")}`);
// A part changed in more ways than one is one item of the line, not two.
cut = page.vmcChangesLine([{ part: "Boom", kind: "moved", words: "moved 0.10 m along +X", asked: true }, { part: "Boom", kind: "resized", words: "X size 2.40 to 1.80 m", asked: true }, { part: "Cab", words: "moved 0.05 m along +Z" }], true);
check(cut.text === "Changed: Boom moved 0.10 m along +X, X size 2.40 to 1.80 m (asked) · Cab moved 0.05 m along +Z (not asked)" && cut.shown === 2, `a part's two changes: ${cut.text}`);
// Two settled parts broken: a button each.
h = page.vmcStripHTML({ round: 12, broken: [{ part: "A", since: 1, change: "moved" }, null, { part: "B", since: 2, change: "turned 90° about X" }] }, { sid, main: "three-quarter" });
check(h.includes('data-vmc-i="0"') && h.includes('data-vmc-i="1"') && !h.includes('data-vmc-i="2"'), "a button for each broken part, counted as the put-back finds them");
// The score, and the best round.
h = strip(4);
has(h, ['class="vmc-tag best"', "Best so far", ">Score 0.91</span>"], "the score of the main view, and the best so far");
hasNot(h, ["0.87"], "the main view's score only");
// Its picture: the URL Chimera gave when it's one of its own, else the round's view by its path.
check(page.vmcViewURL(sid, { round: 9 }, "three-quarter") === "/api/sessions/c1/vmc/file/9/views/three-quarter.clay.png", "made from the round and view");
check(page.vmcViewURL(sid, { round: 9, views: { "three-quarter": "javascript:alert(1)" } }, "three-quarter") === "/api/sessions/c1/vmc/file/9/views/three-quarter.clay.png", "a URL that isn't Chimera's own isn't used");
check(page.vmcViewURL(sid, { round: 9, views: { "three-quarter": "https://example.com/x.png" } }, "three-quarter").startsWith("/api/sessions/c1/"), "nor one elsewhere");
check(page.vmcViewURL(sid, round(4), "three-quarter", "parts") === "/api/sessions/c1/vmc/file/4/views/three-quarter.parts.png", "another pass, by its path");
check(page.vmcViewURL("a b/c", { round: 1 }, "x") === "/api/sessions/a%20b%2Fc/vmc/file/1/views/x.clay.png", "the chat's id escaped");
// While its round is pictured, and a reply whose round an earlier one became.
has(page.vmcPendingHTML("machine.blend"), ["Picturing machine.blend…", 'data-state="loading"'], "picturing");
has(page.vmcPendingHTML("site/index.html"), ["Picturing index.html…"], "picturing a page");
has(page.vmcPendingHTML("reply-page"), ["Picturing the page…"], "picturing the page in its replies");
check(page.vmcSameHTML(7).includes("Nothing changed since round 7."), "a round given back");
// A reply's vmc event before the ledger has been read: the strip from what the event said.
const ev = { round: 8, changes: [{ part: "Cab", words: "moved 0.20 m along +Y", asked: true }], broken: [], rejected: false, views: { "three-quarter": "/api/sessions/c1/vmc/file/8/views/three-quarter.clay.png" } };
h = page.vmcStripHTML(page.vmcRoundFor(null, 8, ev), { sid });
has(h, ["<b>Round 8</b>", "Cab</bdi> moved 0.20 m along +Y", 'src="/api/sessions/c1/vmc/file/8/views/three-quarter.clay.png"'], "from the event");
check(page.vmcRoundFor(st, 4, { round: 4, changes: [] }).score["three-quarter"] === 0.912, "the ledger's round over the event's");
check(page.vmcRoundFor(null, 4, { round: 5 }).round === 4 && !page.vmcRoundFor(null, 4, { round: 5 }).changes, "an event for another round isn't this one's");

// ---------- Session → Visual memory ----------
h = page.vmcRailHTML(null, { sid, legacy: true });
has(h, ["Update this chat first", 'data-rail-act="update"'], "a chat from before notes");
hasNot(h, ["rail-vmc-on"], "a chat from before notes has no switch");
h = page.vmcRailHTML(null, { sid, on: false });
has(h, ['<input type="checkbox" id="rail-vmc-on">', "Keep a visual memory", "After each reply, Chimera pictures what it's working on the same way, notes what changed, and keeps what you accepted from being changed."], "off: the switch");
hasNot(h, ["vmc-status", "vmc-film", "Settled", "Targets", "rail-vmc-ratchet", "Subject", "Loading"], "off: only the switch");
check(page.vmcRailHTML(st, { sid, on: false }) === h, "off: only the switch, whatever the ledger holds");
has(page.vmcRailHTML(null, { sid, on: true, fresh: true }), ["checked", "It starts once this chat's first reply is done."], "a chat not made yet");
has(page.vmcRailHTML(null, { sid, on: true, starting: true }), ["It starts once this chat's first reply is done."], "a chat whose first reply is on its way");
has(page.vmcRailHTML(null, { sid, on: true }), ["Loading…"], "not read yet");
has(page.vmcRailHTML(null, { sid, on: true, err: "Chimera answered 500" }), ["Couldn't read it: Chimera answered 500", 'data-vmc-act="reload"'], "couldn't read it");
h = page.vmcRailHTML({ on: true, subject: "", subjects: [], rounds: [], settled: [] }, { sid, on: true });
has(h, ["Waiting for something to picture"], "nothing to picture yet");
hasNot(h, ["<select", "vmc-status", "Settled"], "nothing to picture yet");
h = page.vmcRailHTML(st, { sid, on: true, ratchet: false });
has(h, ['data-vmc="subject"', '<option value="machine.blend" selected>machine.blend</option>', '<option value="build.py">build.py</option>', '<option value="reply-page">The page in its replies</option>',
  "Round 4 · 3 settled · 1 broken", 'data-vmc-act="snap"', "Rounds, three-quarter view", 'class="vmc-film"', "Settled", 'class="vmc-settled"',
  "Fixed on your request: <bdi>Cab</bdi>. It settles unless your next message asks about it again.", 'data-vmc-act="settle">Settle a part…</button>',
  "Targets", 'data-vmc-view="blender-right"', 'src="/api/sessions/c1/vmc/file/targets/side.jpg"', "the spec sheet&#39;s side view", ">Change…</button>", ">Add a target…</button>",
  '<input type="checkbox" id="rail-vmc-ratchet">', "Keep only rounds that don't go backwards", "A round that breaks a settled part or looks less like the target is undone."], "on, with rounds");
check((h.match(/class="vmc-target"/g) || []).length === 3, "a target row for each view");
check(page.vmcRailHTML(st, { sid, on: true, ratchet: true }).includes('id="rail-vmc-ratchet" checked'), "the ratchet as the chat has it");
h = page.vmcRailHTML({ ...st, snapping: true }, { sid, on: true });
has(h, ["Picturing round 5…", 'data-state="loading"'], "picturing the next round");
hasNot(h, ['data-vmc-act="snap"'], "no Picture it now while it's picturing");
check(page.vmcStatusWords({ snapping: true, rounds: [] }) === "Picturing round 0, the starting point…", "picturing the starting point");
check(page.vmcStatusWords({ rounds: [{ round: 0 }], settled: [] }) === "Round 0 · nothing settled", "round 0, nothing settled");
check(page.vmcRailHTML({ ...st, subject: "old.blend" }, { sid, on: true }).includes('<option value="old.blend" selected>old.blend</option>'), "a subject the folder doesn't list any more is still shown");
check(page.vmcRailHTML({ ...st, parts: [] }, { sid, on: true }).includes('data-vmc-act="settle" disabled'), "nothing to settle without parts");
// The filmstrip: every round in order, its number, and its marks.
h = page.vmcFilmHTML(page.vmcRounds(st), { sid, main: "three-quarter" });
const tiles = [...h.matchAll(/<button type="button" class="([^"]*)" data-vmc-act="open" data-vmc-round="(\d+)" title="([^"]*)" aria-label="\3">/g)];
check(tiles.map((t) => t[2]).join(",") === "0,1,2,3,4", `the rounds in order: ${tiles.map((t) => t[2])}`);
const tile = (n) => tiles.find((t) => t[2] === String(n)) || ["", "", "", ""];
check(tile(0)[1] === "vmc-tile" && tile(0)[3] === "Round 0", `round 0: ${tile(0)[1]}, ${tile(0)[3]}`);
check(tile(2)[1] === "vmc-tile settled" && tile(2)[3] === "Round 2, settled Boom_Body", `a round where a part settled: ${tile(2)[1]}, ${tile(2)[3]}`);
check(tile(3)[1] === "vmc-tile broken rejected" && tile(3)[3] === "Round 3, broke Boom_Body, not kept", `a broken round the ratchet didn't keep: ${tile(3)[1]}, ${tile(3)[3]}`);
check(tile(4)[1] === "vmc-tile best" && tile(4)[3] === "Round 4, the best so far", `the best round: ${tile(4)[1]}, ${tile(4)[3]}`);
has(h, ['<span class="vmc-n">3</span><span class="vmc-x" aria-hidden="true">×</span>', 'src="/api/sessions/c1/vmc/file/4/views/three-quarter.clay.png"'], "the not-kept cross and each tile's picture");
check((h.match(/vmc-x"/g) || []).length === 1, "only the round not kept is crossed");
check(page.vmcFilmHTML(page.vmcRounds(st), { sid, main: "three-quarter", current: 2 }).includes('class="vmc-tile settled current"'), "the round open marked");
check(page.vmcFilmHTML([], { sid, main: "x" }) === "", "no rounds, no filmstrip");
check(page.vmcFilmHTML(Array.from({ length: 6 }, (_, i) => ({ round: i, broken: i === 5 ? [{ part: "A" }, { part: "B" }, { part: "C" }, { part: "D" }, { part: "A" }] : [] })), { sid, main: "v" }).includes('title="Round 5, broke A, B, C and 1 more"'), "many parts broken: the first three, and how many more");
// The settled list: each part, since when, the request shortened, holds or broken, and × to unsettle.
h = page.vmcSettledHTML(st.settled, "m");
const rows = h.split("<li").slice(1);
check(rows.length === 3, `three settled: ${rows.length}`);
has(rows[0], ['<span class="led ice"></span>', "<bdi>Boom_Body</bdi>", "since round 1", "“make the boom shorter” · holds", 'data-vmc-act="unsettle" data-vmc-part="Boom_Body"', 'aria-label="Unsettle Boom_Body"', `>${chi("close")}</button>`], "a part that holds");
has(rows[1], [' class="broken"', '<span class="led brick"></span>', "<bdi>Bucket</bdi>", "since round 2", '<span class="err">broken in round 4</span>'], "a part that broke");
check(/“the teeth face the wrong way, they should…”/.test(rows[1]), `its request shortened: ${rows[1]}`);
has(rows[2], ["<bdi>Track_L</bdi>", "since round 3", "dims.x 3.1 m ± 0.05 m · settled by hand · holds"], "a value set by hand");
check(page.vmcSettledHTML([{ part: "Hero", key: "angle.z", want: 90, tol: 1, since: 2, by: "hand", state: "holds" }]).includes("angle.z 90° ± 1°"), "an angle in degrees");
check(page.vmcSettledHTML([{ part: "nav", key: "box.max.y", want: 64, since: 2, by: "hand", state: "holds" }], "px").includes("box.max.y 64 px · settled by hand"), "a page's value in pixels, with no tolerance");
check(page.vmcSettledHTML([], "m").includes("Nothing settled yet."), "nothing settled");
check(page.vmcCandidatesHTML([]) === "" && page.vmcCandidatesHTML([{ part: "A" }, { part: "B" }]).includes("<bdi>A</bdi> and <bdi>B</bdi>. They settle unless your next message asks about them again."), "parts waiting to settle");

// ---------- a round, opened ----------
const rs = page.vmcRounds(st);
check(page.vmcStep(rs, 2, 1) === 3 && page.vmcStep(rs, 2, -1) === 1, "← and → step one round");
check(page.vmcStep(rs, 0, -1) === 0 && page.vmcStep(rs, 4, 1) === 4, "and stop at either end");
const gaps = [{ round: 0 }, { round: 1 }, { round: 4 }];
check(page.vmcStep(gaps, 1, 1) === 4 && page.vmcStep(gaps, 4, -1) === 1, "over rounds that aren't there");
check(page.vmcStep(gaps, 2, 1) === 4 && page.vmcStep(gaps, 2, -1) === 1 && page.vmcStep(gaps, 9, 1) === 9, "from a round that isn't there, the nearest that way");
check(page.vmcStep([], 3, 1) === 3, "no rounds: where it is");
const dlg = (d) => page.vmcDialogHTML(st, { sid, n: 4, cmp: -1, view: "three-quarter", pass: "clay", changes: false, ...d });
h = dlg({});
has(h, ['<h2 class="dialog-title">Round 4</h2>', "5 of 5 · 2h ago", 'data-vd="prev" aria-label', 'data-vd="close"', chi("arrow-left"), chi("close"),
  'data-vd-view="three-quarter" aria-pressed="true"', 'data-vd-view="blender-front" aria-pressed="false"', 'data-vd-pass="clay" aria-pressed="true">Clay</button>', 'data-vd-pass="parts" aria-pressed="false">Parts</button>',
  'data-vd="changes" aria-pressed="false"', 'src="/api/sessions/c1/vmc/file/4/views/three-quarter.clay.png"', "Round 4 · three-quarter · clay · the best so far",
  "Asked: “make the tracks wider”", "Track_L</bdi> Y size 0.50 to 0.60 m", "Score: three-quarter 0.91, blender-right 0.87, the best so far.", '<option value="1">Round 1</option>'], "round 4 opened");
check(/data-vd="next"[^>]*disabled/.test(h) && !/data-vd="prev"[^>]*disabled/.test(h), "the newest round: → off, ← on");
check(h.includes('<div class="vd-pic" style="--ar: 1024 / 640">'), "its picture's box has the view's shape");
check(dlg({ view: "blender-front" }).includes('<div class="vd-pic"><img'), "a view whose size isn't known: the usual shape");
hasNot(h, ['data-vd-pass="ids"', 'data-vd-pass="look"', '<option value="4">'], "no ids pass (it's Chimera's), no look the rig hasn't, and not itself to compare with");
h = dlg({ n: 0 });
check(/data-vd="prev"[^>]*disabled/.test(h) && /data-vd="changes"[^>]*disabled/.test(h), "round 0: ← off, and nothing to show changed");
has(h, ["The starting point: nothing to compare with yet."], "round 0's words");
h = dlg({ n: 2, changes: true });
has(h, ['src="/api/sessions/c1/vmc/file/2/changes/three-quarter.png"', "Round 2 · three-quarter · what changed", 'data-vd="changes" aria-pressed="true"', "Settled in this round: <bdi>Boom_Body</bdi>."], "what changed in round 2");
h = dlg({ n: 3, view: "blender-front", pass: "parts" });
has(h, ['src="/api/sessions/c1/vmc/file/3/views/blender-front.parts.png"', "Round 3 · blender-front · parts · not kept, broke a settled part", "Not kept.", "Broke <bdi class=\"vmc-part\">Boom_Body</bdi>: length 2.60 to 2.90 m. It was settled in round 1 (“make the boom shorter”)."], "a view and a pass picked");
h = dlg({ n: 4, cmp: 1 });
has(h, ['<h2 class="dialog-title">Round 1 beside round 4</h2>', 'class="vd-stage two"', "Round 1 · three-quarter · clay", "Round 4 · three-quarter · clay", '<option value="1" selected>Round 1</option>', ">Just this round</option>", "← and → step the round on the right"], "two rounds side by side");
check(h.indexOf("Round 1 · three") < h.indexOf("Round 4 · three"), "the round compared with on the left");
hasNot(h, ["vd-words"], "side by side: the pictures");
check(dlg({ n: 4, cmp: 4 }).includes('<h2 class="dialog-title">Round 4</h2>'), "a round beside itself is just the round");
h = page.vmcDialogHTML({ rounds: [{ round: 0 }], rig: { views: [{ name: "picture" }], passes: ["clay"] } }, { sid, n: 0, cmp: -1, pass: "clay" });
hasNot(h, ["vd-views", "<select"], "one view, one round: no tabs, nothing to compare");

// ---------- under a message of yours ----------
const brief = "[Chimera VMC: round 7 of machine.blend. Visual memory, kept by Chimera from fixed renders, not by you.]\nBROKEN: Bucket turned 180° about Z in round 7.\nIf you change it, end your reply with a short block fenced as ```vmc saying what you changed and why, one line each.";
const sum = (c) => c.repeat(64);
h = page.vmcSentHTML({ role: "user", content: "make the cab shorter", vmc_line: brief, vmc_pictures: [{ n: 1, sum: sum("a"), w: 1024, h: 512, tokens: 514 }, { n: 2, sum: sum("b"), w: 1024, h: 512, tokens: 514 }] }, sid);
has(h, ['<details class="att-told vmc-sent"><summary>Sent with the visual memory (round 7)</summary>', "<pre>[Chimera VMC: round 7 of machine.blend.", "```vmc saying",
  `src="/api/files/c1/${sum("a")}"`, `src="/api/files/c1/${sum("b")}"`, 'alt="Picture 2 of the brief"', "The 2 pictures went with it as pictures, about 1,028 tokens of the model's window."], "the brief it went with");
h = page.vmcSentHTML({ role: "user", vmc_line: "[Chimera VMC: round 0 of page.html. Visual memory, kept by Chimera.]" }, sid);
has(h, ["Sent with the visual memory (round 0)</summary>"], "words only");
hasNot(h, ["<img", "went with it as pictures"], "words only: no pictures");
check(page.vmcSentHTML({ role: "user", content: "hi" }, sid) === "" && page.vmcSentHTML(null, sid) === "", "a message without the brief: nothing");
check(page.vmcSentHTML({ vmc_line: "Visual memory, in words a model reads." }, sid).includes("<summary>Sent with the visual memory</summary>"), "no round named: no number");

// ---------- hostile names and requests ----------
const evil = '<img src=x onerror=alert(1)>', quote = `"'><script>alert("x")</script>`;
const bad = { round: 9, base: 8, asked: { words: quote, parts: [evil] },
  changes: [{ part: evil, kind: "moved", words: `moved ${quote}`, asked: true }, { part: `x" onmouseover="alert(1)`, words: "turned", followed: evil }],
  broken: [{ part: evil, since: 3, request: quote, change: `turned <b>180°</b>` }], score: { [`v"><img src=y>`]: 0.5 }, settled: [evil], unsettled: [quote], notes: [quote],
  claims: [{ said: quote, part: evil, done: false }], views: { [evil]: "javascript:alert(1)" } };
const badSt = { on: true, subject: `a"><img src=y onerror=alert(2)>.blend`, subjects: [`b"><img src=z>.html`], main: evil, views: [evil, quote],
  parts: [evil], rig: { passes: ["clay", "parts"], targets: [{ view: evil, image: `targets/${quote}.png`, note: quote }] },
  rounds: [{ round: 8 }, bad], settled: [{ part: evil, since: 3, request: quote, state: "broken", broken_in: 9 }, { part: quote, key: evil, want: 1, since: 2, by: "hand" }], candidates: [{ part: quote }] };
const outs = {
  strip: page.vmcStripHTML(bad, { sid, main: evil, base: 8 }), rail: page.vmcRailHTML(badSt, { sid, on: true }),
  film: page.vmcFilmHTML(page.vmcRounds(badSt), { sid, main: evil }), settled: page.vmcSettledHTML(badSt.settled, "m"),
  dialog: page.vmcDialogHTML(badSt, { sid, n: 9, cmp: -1, view: evil, pass: "clay", changes: false }),
  compare: page.vmcDialogHTML(badSt, { sid, n: 9, cmp: 8, view: quote, pass: "parts", changes: true }),
  sent: page.vmcSentHTML({ vmc_line: `${evil} round 3 ${quote}`, vmc_pictures: [{ n: 1, sum: `"><img src=q>`, tokens: 5 }] }, `c"><b>`),
  pending: page.vmcPendingHTML(evil),
};
for (const [what, out] of Object.entries(outs)) {
  safe(out, what);
  hasNot(out, ["<img src=x", "<script", "<img src=y", "<img src=z", "<b>180", "javascript:", "<img src=q"], what);
}
has(outs.strip, ["&lt;img src=x onerror=alert(1)&gt;", "&quot;&#39;&gt;&lt;script&gt;"], "the strip shows the hostile name as words");
check(page.vmcPutBackWords(bad.broken[0], 9) === `Put ${evil} back the way it was in round 3 ("${quote}"): it was settled then, and round 9 turned it <b>180°</b>.`, "the put-back words are words for the message box, as the names are (a textarea shows them as they are)");

// ---------- the page's glue: a chat with the switch off shows nothing ----------
// A reply element as messageEl makes it, with its .vmc-box.
const replyEl = (m, idx) => {
  const box = { hidden: true, innerHTML: "", _html: undefined };
  return { _m: m, dataset: { index: String(idx) }, box, isConnected: true, previousElementSibling: null, q: (s) => (s === ":scope > .vmc-box" ? box : null) };
};
const reply = (n, more = {}) => ({ role: "assistant", content: "Done.", status: "", vmc_round: n, _session: sid, ...more });
const put = (msgs) => { msgEls = msgs.map((m, i) => (m.role === "assistant" ? replyEl(m, i) : { _m: m, dataset: { index: String(i) }, q: () => null })); msgEls.forEach((e, i) => { e.previousElementSibling = msgEls[i - 1] || null; }); };
const fill = () => { for (const e of msgEls) if (e._m.role === "assistant") page.fillVMC(e, e._m); };
const vmcBox = (i) => msgEls[i].box;
put([{ role: "user", content: "a", vmc_line: brief }, reply(2), { role: "user", content: "b" }, reply(4)]);
asked = [];
for (const v of [undefined, null, { on: false, subject: "machine.blend", round: 4 }]) {
  chat.sess = { id: sid, loaded: true, vmc: v };
  page.vmc.sid = sid; page.vmc.st = st; // even with the ledger read
  fill();
  check(vmcBox(1).hidden && !vmcBox(1).innerHTML && vmcBox(3).hidden && !vmcBox(3).innerHTML, `switch ${JSON.stringify(v)}: nothing under its replies`);
}
check(!asked.length, `a chat with the switch off asks Chimera nothing: ${JSON.stringify(asked)}`);
els["#rail-vmc"] = { innerHTML: "", _html: undefined, contains: () => false, q: () => null };
els["#rail-vmc-count"] = { textContent: "" };
page.railVMC();
has(els["#rail-vmc"].innerHTML, ['id="rail-vmc-on"', "Keep a visual memory"], "Session: the switch");
hasNot(els["#rail-vmc"].innerHTML, ["checked", "vmc-film", "Settled", "Round"], "Session: only the switch");
check(els["#rail-vmc-count"].textContent === "", "nothing beside Session's title");
check(!asked.length, "Session asks nothing for a chat with it off");
// Switched on: each reply its round; one whose round an earlier reply became says nothing changed.
chat.sess = { id: sid, loaded: true, vmc: { on: true, subject: "machine.blend", round: 4 } };
put([{ role: "user", content: "a" }, reply(2), { role: "user", content: "b" }, reply(4), { role: "user", content: "c" }, reply(4), { role: "user", content: "d" }, reply(0, { status: "pending" })]);
fill();
has(vmcBox(1).innerHTML, ["<b>Round 2</b>", "Cab</bdi> Z size 1.40 to 1.20 m"], "on: round 2 under its reply");
has(vmcBox(3).innerHTML, ["<b>Round 4</b>", "Score 0.91"], "on: round 4 under its reply");
check(!vmcBox(1).hidden && !vmcBox(3).hidden, "on: shown");
has(vmcBox(5).innerHTML, ["Nothing changed since round 4."], "a reply given round 4 back");
check(vmcBox(7).hidden && !vmcBox(7).innerHTML, "a reply still being written: nothing yet");
page.railVMC();
has(els["#rail-vmc"].innerHTML, ['id="rail-vmc-on" checked', "Round 4 · 3 settled · 1 broken", "vmc-film"], "Session, on");
check(els["#rail-vmc-count"].textContent === " · round 4", "Session's title says the round");
// A chat opened at its end stays there as its rounds come in under its replies, each of them taller by its strip.
for (const [up, want] of [[0, 0], [2, 2], [400, 700]]) {
  put([{ role: "user", content: "a" }, reply(2), { role: "user", content: "b" }, reply(4)]);
  const list = els["#messages"] = { clientHeight: 900, get scrollHeight() { return 2000 + 150 * msgEls.filter((e) => e.box && e.box.innerHTML).length; }, getBoundingClientRect: () => ({ top: 0, bottom: 900 }) };
  list.scrollTop = 2000 - 900 - up;
  page.vmcRefill();
  check(!vmcBox(1).hidden && !vmcBox(3).hidden && list.scrollHeight === 2300, "both rounds came in");
  check(list.scrollHeight - list.scrollTop - 900 === want, `${up} px from its end, the rounds came in: ${list.scrollHeight - list.scrollTop - 900} px, not ${want}`);
}
delete els["#messages"];
// A reply written before this ledger began (another subject was picked since): its round was the old
// ledger's, so it shows nothing; one written after it shows its round.
check(!page.vmcOfLedger(st, { at: "2026-12-14T19:59:00Z" }) && page.vmcOfLedger(st, { at: "2026-12-14T20:31:00Z" }) && page.vmcOfLedger(st, {}) && page.vmcOfLedger({ rounds: [] }, { at: "2026-12-14T19:00:00Z" }), "which replies' rounds are this ledger's");
check(page.vmcOfLedger(st, { at: "0001-01-01T00:00:00Z" }), "a reply saved with Go's zero time is this ledger's");
// A reply saved while round 0 was being made, whose own snap made round 1 after it: older than round 0, but
// Chimera names it as round 1's reply (rounds[].message), so it's this ledger's; another reply isn't by that.
const named = { ...st, rounds: st.rounds.map((r) => (r.round === 1 ? { ...r, message: 3 } : r)) };
check(page.vmcOfLedger(named, { at: "2026-12-14T19:59:00Z", vmc_round: 1 }, 3), "the reply Chimera names for its round is this ledger's, though older than round 0");
check(!page.vmcOfLedger(named, { at: "2026-12-14T19:59:00Z", vmc_round: 1 }, 5) && !page.vmcOfLedger(named, { at: "2026-12-14T19:59:00Z", vmc_round: 2 }, 3), "another reply, or another round, goes by time");
put([{ role: "user", content: "a" }, reply(2, { at: "2026-12-14T19:00:00Z" }), { role: "user", content: "b" }, reply(2, { at: "2026-12-14T20:31:00Z" })]);
fill();
check(vmcBox(1).hidden && !vmcBox(1).innerHTML, "a reply from before this ledger: nothing");
has(vmcBox(3).innerHTML, ["<b>Round 2</b>"], "a reply of this ledger: its round, not \"nothing changed\" for the older reply's number");
// Another subject was just picked and its round 0 is still being made: an older reply's round isn't there, so
// nothing is said of it (it read "Round 2: nothing changed since round 1").
page.vmc.st = { ...st, rounds: [], settled: [] };
put([{ role: "user", content: "a" }, reply(2, { at: "2026-12-14T20:31:00Z" })]);
fill();
check(vmcBox(1).hidden && !vmcBox(1).innerHTML, `a round the ledger doesn't have: ${vmcBox(1).innerHTML}`);
page.vmc.st = st;
// Before the ledger is read, a saved reply shows nothing (never another ledger's picture meanwhile); a vmc event's round shows.
page.vmc.sid = sid; page.vmc.st = null; page.vmc.err = "no route"; // read and failed: nothing asked again
put([{ role: "user", content: "a" }, reply(3), { role: "user", content: "b" }, reply(4, { _vmc: { round: 4, changes: [{ part: "Cab", words: "moved", asked: true }], views: {} } })]);
fill();
check(vmcBox(1).hidden && !vmcBox(1).innerHTML, "not read yet: nothing");
has(vmcBox(3).innerHTML, ["<b>Round 4</b>", "Cab</bdi> moved"], "from its vmc event");
page.vmc.err = ""; page.vmc.st = st;
put([{ role: "user", content: "a" }, reply(2), { role: "user", content: "b" }, reply(4), { role: "user", content: "c" }, reply(4), { role: "user", content: "d" }, reply(0, { status: "pending" })]);
fill();
// A reply being pictured.
page.vmc.follow.set(msgEls[7], { sid, idx: 7, at: Date.now(), saw: true, before: 4 });
msgEls[7]._m.status = "";
page.fillVMC(msgEls[7], msgEls[7]._m);
has(vmcBox(7).innerHTML, ["Picturing machine.blend…"], "a reply being pictured");
page.vmc.follow.clear();
// A reply that was stopped, or that failed after it saved work, is pictured too (Chimera snaps after every
// reply it saves: a stopped one may have written files already): "Picturing…" under it, as under a finished one.
for (const end of ["done", "cancelled", "error"]) {
  put([{ role: "user", content: "a" }, reply(2), { role: "user", content: "b" }, reply(0, { status: end === "done" ? "" : end })]);
  page.vmcReplyEnded(msgEls[3], msgEls[3]._m, end);
  has(vmcBox(3).innerHTML, ["Picturing machine.blend…"], `a reply ${end === "done" ? "finished" : end}: its work pictured`);
  check(page.vmc.follow.has(msgEls[3]), `a reply ${end}: followed until its round comes`);
  page.vmc.follow.clear(); page.vmc.poll = "elsewhere"; // the page's own reading of it ends here
}
// Stop while a message is still being readied: Chimera is asked not to send it, only in a chat with it on.
asked = [];
check(page.vmcStopWaiting(sid) && asked.some((a) => a.method === "POST" && a.url === `/api/sessions/${sid}/vmc/stop-waiting`) && chat.vmcStopped === sid, `Stop while it waits: ${JSON.stringify(asked)}`);
chat.vmcStopped = "";
chat.sess = { id: sid, loaded: true, vmc: { on: false } };
asked = [];
check(!page.vmcStopWaiting(sid) && !asked.length, "a chat with it off: nothing to stop");
chat.sess = { id: sid, loaded: true, vmc: { on: true, subject: "machine.blend", round: 4 } };

// ---------- what Chimera's GET gives beyond the contract (vmc_chat.go) ----------
// Which reply is being pictured: the one Chimera names, else the newest reply with no round yet.
const rp = [{ idx: 1, round: 1 }, { idx: 3, round: 0 }];
check(page.vmcPicturing({ snapping: true, snapping_message: 5 }, rp) === 5, "the reply Chimera says");
check(page.vmcPicturing({ snapping: true, snapping_message: -1, rounds: [{ round: 0 }] }, rp) === -1, "round 0, or a snap by hand: no reply");
check(page.vmcPicturing({ snapping: false, snapping_message: 3 }, rp) === -1, "nothing pictured");
check(page.vmcPicturing({ snapping: true, rounds: [{ round: 0 }] }, rp) === 3, "a Chimera that doesn't say: the newest reply with no round");
check(page.vmcPicturing({ snapping: true, rounds: [{ round: 0 }] }, rp, true) === -1, "a Picture it now from here: no reply");
check(page.vmcPicturing({ snapping: true, rounds: [] }, rp) === -1, "round 0 being made: no reply");
check(page.vmcPicturing({ snapping: true, rounds: [{ round: 0 }] }, [{ idx: 3, round: 0, pending: true }]) === -1, "a reply still being written isn't pictured yet");
// The targets as GET gives them (their pictures' URLs), and only Chimera's own URLs.
const withTargets = { ...st, targets: [{ view: "blender-front", image: "/api/sessions/c1/vmc/file/targets/front.png", note: "the front drawing" }, { view: "three-quarter", image: "javascript:alert(1)" }] };
h = page.vmcRailHTML(withTargets, { sid, on: true });
has(h, ['src="/api/sessions/c1/vmc/file/targets/front.png"', "the front drawing"], "a target from GET's list");
hasNot(h, ["javascript:", "side.jpg"], "GET's list over the rig's; a URL that isn't Chimera's isn't used");
check(page.vmcTargets(withTargets).length === 2 && page.vmcTargets(st).length === 1 && page.vmcTargets({}).length === 0, "the targets: GET's, else the rig's");
// The passes as GET gives them; the changes picture by the URL Chimera gave.
check(page.vmcPasses({ passes: ["clay", "ids", "look"], rig: { passes: ["clay", "parts"] } }).join() === "clay,look", "GET's passes, without ids");
const outlinedSt = { ...st, rounds: page.vmcRounds(st).map((r) => (r.round === 2 ? { ...r, outlined: { "three-quarter": "/api/sessions/c1/vmc/file/2/changes/three-quarter.png?v=7" } } : r)) };
check(page.vmcDialogHTML(outlinedSt, { sid, n: 2, cmp: -1, view: "three-quarter", pass: "clay", changes: true }).includes('src="/api/sessions/c1/vmc/file/2/changes/three-quarter.png?v=7"'), "the changes picture Chimera named");
check(page.vmcRailHTML({ ...st, old: true }, { sid, on: true }).includes("Update this chat first"), "a chat Chimera says is from before notes");
check(page.vmcRailHTML({ on: true, subject: "", waiting: true, subjects: [], rounds: [] }, { sid, on: true }).includes("Waiting for something to picture"), "waiting, as Chimera says");

// ---------- what the page asks Chimera for ----------
const fire = (type, e) => { for (const fn of listeners[type] || []) fn(e); };
const el = (props) => ({ dataset: {}, closest: () => null, ...props });
asked = [];
chat.current = sid; chat.sess = { id: sid, loaded: true, vmc: { on: true, subject: "machine.blend" } };
page.vmc.sid = sid; page.vmc.st = st; page.vmc.loading = null;
const lastAsk = () => asked[asked.length - 1] || {};
fire("change", { target: el({ id: "rail-vmc-ratchet", checked: true }) });
check(lastAsk().method === "POST" && lastAsk().url === "/api/sessions/c1/vmc" && JSON.stringify(lastAsk().body) === '{"ratchet":true}', `the ratchet alone (with on, Chimera would start it again): ${JSON.stringify(lastAsk())}`);
fire("change", { target: el({ id: "rail-vmc-on", checked: false }) });
check(JSON.stringify(lastAsk().body) === '{"on":false}', `the switch off: ${JSON.stringify(lastAsk())}`);
fire("change", { target: el({ dataset: { vmc: "subject" }, value: "build.py", blur() {} }) });
check(JSON.stringify(lastAsk().body) === '{"on":true,"subject":"build.py"}', `a subject: ${JSON.stringify(lastAsk())}`);
fire("click", { target: el({ closest: (s) => (s === "[data-vmc-act]" ? { dataset: { vmcAct: "unsettle", vmcPart: "Boom_Body" }, closest: () => null } : null) }) });
check(lastAsk().url === "/api/sessions/c1/vmc/unsettle" && JSON.stringify(lastAsk().body) === '{"part":"Boom_Body"}', `unsettle: ${JSON.stringify(lastAsk())}`);
const n0 = asked.length;
chat.current = null;
fire("change", { target: el({ id: "rail-vmc-on", checked: true }) });
check(chat.vmcWanted === true && asked.length === n0, "a chat not made yet: kept for its first reply, nothing asked");
chat.current = sid; chat.vmcWanted = false;
// Ask it to put it back: the words go in the message box, after what's there, and nothing is sent.
const prompt = { value: "", dispatchEvent() {}, focus() { this.focused = true; } };
els["#prompt"] = prompt;
const msg3 = { _m: { role: "assistant", vmc_round: 3, _session: sid } };
const btn = { dataset: { vmcAct: "putback", vmcI: "0" }, closest: (s) => (s === "[data-vmc-act]" ? btn : s === ".msg" ? msg3 : null) };
fire("click", { target: btn });
check(prompt.value === page.vmcPutBackWords(round(3).broken[0], 3) && prompt.focused, `the put-back words in the message box: ${prompt.value}`);
prompt.value = "and make the cab red";
fire("click", { target: btn });
check(prompt.value === `and make the cab red\n\n${page.vmcPutBackWords(round(3).broken[0], 3)}`, "after what was typed");
fire("click", { target: btn });
check(prompt.value.split("Put Boom_Body back").length === 2, "not twice");
check(asked.length === n0, "nothing sent");

// ---------- what a target does: a page's or a picture's is scored, a Blender subject's is shown in the brief ----------
h = page.vmcRailHTML(st, { sid, on: true });
has(h, ["the brief shows it beside each round"], "a Blender subject's targets");
hasNot(h, ["each round is scored against it"], "  aren't said to be scored");
h = page.vmcRailHTML({ ...st, kind: "page", rig: { ...st.rig, kind: "page" } }, { sid, on: true });
has(h, ["each round is scored against it"], "a page's targets are");

// ---------- a long task's rounds on its card (hydra_vmc.go's TaskRecord.vmc) ----------
check(page.vmcTaskLines({}) === "" && page.vmcTaskLines({ vmc: [] }) === "" && page.vmcTaskLines({ checks: [{ round: 1 }] }) === "", "nothing for a task without a visual memory");
h = page.vmcTaskLines({ vmc: [
  { round: 1, ledger: 0, line: "Round 1 · first picture" },
  { round: 2, ledger: 1, line: "Round 2 · 1 settled", settled: 1, changes: 2 },
  { round: 3, ledger: 2, line: "Round 3 · 1 settled · 1 broken · not kept", settled: 1, broken: ["Boom_Body"], refused: true },
  { round: 4, ledger: -1, line: "Round 4 · not pictured: the script crashed before it finished the scene", error: "Traceback: <b>boom</b>" },
  { round: 5, ledger: -1, line: "Round 5 · picturing the scene…", snapping: true },
] });
safe(h, "a long task's lines");
has(h, ["Visual memory: Round 1 · first picture", "Visual memory: Round 3 · 1 settled · 1 broken · not kept (<bdi>Boom_Body</bdi>)", "&lt;b&gt;boom&lt;/b&gt;", "<summary>Why</summary>"], "a long task's lines");
check((h.match(/<li>/g) || []).length === 5, "a line a round");
const leds = [...h.matchAll(/class="led ([^"]+)"/g)].map((x) => x[1]);
check(JSON.stringify(leds) === JSON.stringify(["ice", "ice", "brick", "off", "ice pulse"]), `lit as the check lines are: ${leds}`);
h = page.vmcTaskLines({ vmc: [{ round: 1, ledger: 1, line: "Round 1 · 1 broken", broken: ['<img src=x onerror="alert(1)">'] }] });
safe(h, "a hostile part name on the card");
hasNot(h, ["<img src=x"], "a hostile part name on the card");

// ---------- the context's Visual memory part ----------
const ctxDoms = { "#sel-think": { value: "high" }, "#prompt": { value: "" }, "#sel-model": { value: "" } };
let pickedNow = null; // what pickedOllama gives for the model picked (an Ollama model by name, or none)
const ctx = new Function("$", "$$", "chat", "pickedOllama", '"use strict";\n' + line("const esc = ") + "\n" + line("const ctxWordK = ") + "\n" + line("const ctxNum = ") + "\n" + fn("function replySent(") + fn("function editLineSent(")
  + part("// ---- what the brief takes of the window (vmc_chat_brief.go) ----", "// ---- a round, opened ----") + part("// What the chat sends, part by part", "function renderContext(")
  + "\nreturn { chatParts, ctxBreakHTML, CTX_PARTS, vmcBriefSent, vmcParamsB, vmcBriefGetsPictures };")(
  (s) => ctxDoms[s] || { value: "" }, (s) => (s === "#messages .msg" ? msgEls : []), chat, () => pickedNow);
chat.sess = { id: sid, loaded: true, vmc: { on: true } };
const withBrief = { role: "user", content: "make the cab shorter", vmc_line: brief, vmc_pictures: [{ n: 1, sum: sum("a"), tokens: 514 }, { n: 2, sum: sum("b"), tokens: 514 }] };
const words = Math.floor(`\n\n${brief}`.length / 3);
put([withBrief, reply(5, { content: "Done, the cab is 0.2 m shorter." })]);
let parts = ctx.chatParts(true, true, true);
check(parts.vmc === words + 1028, `an engine whose chat sees: the brief's words and pictures: ${parts.vmc}`);
put([{ ...withBrief, vmc_line: undefined, vmc_pictures: undefined }, reply(5, { content: "Done, the cab is 0.2 m shorter." })]);
const without = ctx.chatParts(true, true, true);
put([withBrief, reply(5, { content: "Done, the cab is 0.2 m shorter." })]);
check(without.vmc === 0 && ctx.chatParts(true, true, true).mine === without.mine, "and nothing else changes");
check(ctx.chatParts(true, false, true).vmc === words, "an engine that doesn't see: its words alone");
// An Ollama model gets the brief's pictures only picked by name, seeing, of 20B or more, on a computer that
// takes pictures (vmc_chat_brief.go's briefBudget); Best available, a smaller model or one that doesn't see
// gets its words alone, whatever it does with a message's own pictures.
const ollamaModel = (name, caps, more = {}) => ({ m: { name, caps, ...more } });
pickedNow = ollamaModel("qwen3.8:27b", ["completion", "vision"], { params_b: 27.8 });
check(ctx.chatParts(false, true, false).vmc === words + 1028, "qwen3.8:27b picked by name: the words and pictures");
pickedNow = ollamaModel("qwen4-uncensored:q8", ["completion", "vision"], { param_size: "35.1B" });
check(ctx.chatParts(false, true, false).vmc === words + 1028, "a model whose size is only in its param_size");
pickedNow = ollamaModel("gemma4:12b", ["completion", "vision"], { params_b: 12 });
check(ctx.chatParts(false, true, false).vmc === words, "gemma4:12b sees, but its pictures overrode the words: words alone");
pickedNow = ollamaModel("qwen3:32b", ["completion"], { params_b: 32 });
check(ctx.chatParts(false, false, false).vmc === words, "a big model that doesn't see: words alone");
pickedNow = { ...ollamaModel("qwen3.8:27b", ["completion", "vision"], { params_b: 27.8 }), noPictures: true };
check(ctx.chatParts(false, true, false).vmc === words, "on a computer whose Chimera can't take pictures: words alone");
pickedNow = null;
check(ctx.chatParts(false, true, false).vmc === words, "Best available: words alone");
check(ctx.chatParts(false, undefined).vmc === words, "a model that isn't an engine and doesn't see: its words alone");
check(ctx.vmcParamsB({ name: "qwen3.8:27b" }) === 27 && ctx.vmcParamsB({ param_size: "600M" }) === 0.6 && ctx.vmcParamsB({ name: "llava" }) === 0, "a model's size: its name, a size in millions, none");
// A compaction drops the brief of every message from before it (briefAfter): only a newer message's goes.
pickedNow = ollamaModel("qwen3.8:27b", ["completion", "vision"], { params_b: 27.8 });
const old = { ...withBrief, at: "2026-12-14T20:00:00Z" }, since = { ...withBrief, content: "now the boom", at: "2026-12-14T22:00:00Z" };
put([old, reply(5, { content: "Done." }), since, reply(6, { content: "Done again." })]);
check(ctx.chatParts(false, true, false).vmc === 2 * words + 1028, "no compaction: both briefs' words, the newest's pictures (only those go)");
chat.sess = { id: sid, loaded: true, vmc: { on: true }, compact: { upto: 2, at: "2026-12-14T21:00:00Z", after: 300 } };
const kept = ctx.chatParts(false, true, false);
check(kept.vmc === words + 1028, `after a compaction only the newer message's brief: ${kept.vmc}`);
check(ctx.vmcBriefSent(since, chat.sess.compact) && !ctx.vmcBriefSent(old, chat.sess.compact) && !ctx.vmcBriefSent({ ...since, vmc_line: "", vmc_pictures: [] }, null), "which messages' briefs go");
// What the part a compaction sums up takes (spanTokens, as compact.go's compactBefore counts it):
// a brief's words and pictures, unless an earlier compaction dropped it; in an Ollama chat its pictures at
// their tokens (they went only to a model that takes them), in an engine's chat only while it sees.
let seesNow = false;
const cmp = new Function("$$", "chat", "railSess", "S", "chatSees", '"use strict";\n' + line("const PICS_LINE_TOKENS = ") + "\n" + line("const argsLen = ")
  + part("// ---- what the brief takes of the window (vmc_chat_brief.go) ----", "// ---- a round, opened ----") + fn("function spanTokens(") + "\nreturn { spanTokens };")(
  (s) => (s === "#messages .msg" ? msgEls : []), chat, () => chat.sess, { engines: [{ id: "flash" }] }, () => seesNow);
const u = (content, at, more = {}) => ({ role: "user", content, at, ...more });
const chatOf = (b2, b4) => put([u("start", "2026-12-14T19:00:00Z"), reply(1), u("the cab", "2026-12-14T20:00:00Z", b2), reply(2), u("the boom", "2026-12-14T22:00:00Z", b4), reply(3), u("the tracks", "2026-12-14T23:00:00Z"), reply(4)]);
const twoBriefs = { vmc_line: brief, vmc_pictures: withBrief.vmc_pictures };
const span = (sess) => { chat.sess = { id: sid, loaded: true, ...sess }; return cmp.spanTokens(msgEls, 1, 6, false); };
chatOf({}, {});
const plain = span({});
chatOf(twoBriefs, twoBriefs);
const both = span({}), oneBrief = Math.floor((`the cab${brief}`).length / 3) - Math.floor("the cab".length / 3) + 1028;
check(both === plain + 2 * oneBrief - 1028, `an Ollama chat: both briefs' words, the newest's pictures: ${both} against ${plain}`);
check(span({ compact: { upto: 2, at: "2026-12-14T21:00:00Z" } }) === plain + oneBrief, "after a compaction, only the brief since it");
seesNow = true;
check(span({ note_for: "flash", tools: false }) === plain + 2 * oneBrief - 1028, "an engine's chat that sees: both briefs' words, the newest's pictures");
seesNow = false;
check(span({ note_for: "flash", tools: false }) === plain + 2 * (oneBrief - 1028), "an engine's chat that doesn't see: the words alone, nothing in the pictures' place");
chat.sess = { id: sid, loaded: true, vmc: { on: true } };
pickedNow = null;
put([withBrief, reply(5, { content: "Done, the cab is 0.2 m shorter." })]);
h = ctx.ctxBreakHTML({ mine: 3000, vmc: 1500, replies: 5000 }, 32768);
has(h, ["<span>Visual memory</span><b>1.5K</b>", 'title="Visual memory"'], "a row and squares of its own");
check(h.indexOf("Your messages") < h.indexOf("Visual memory") && h.indexOf("Visual memory") < h.indexOf("Its replies"), "after your messages, before its replies");
check(!ctx.ctxBreakHTML({ mine: 3000, replies: 5000 }, 32768).includes("Visual memory"), "none without it");

// ---------- the cube grid (vmc_grid.go): back and forth, spaces kept empty ----------
{
  const bf = { cubes: 26, lo: [9, 0, -1], hi: [12, 4, 2], back: 8, times: 3, since: 6, made: 8, other: 9, parts: ["Bucket", "Stick"] };
  const r = { round: 10, base: 9, asked: { words: "make the engine house taller" }, views: view(4), changes: [{ part: "Bucket", kind: "moved", words: "moved 0.20 m along +Z" }], back_and_forth: [bf] };
  let h = page.vmcStripHTML(r, { sid, main: "three-quarter" });
  safe(h, "a back and forth");
  has(h, ['class="vmc-strip seesaw', 'class="vmc-back"', 'class="led amber"', 'Back and forth around <bdi class="vmc-part">Bucket</bdi> and <bdi class="vmc-part">Stick</bdi>, the 3rd time',
    'title="As in round 8 again: it has gone back and forth 3 times since round 6. The next message&#39;s brief asks the model which version you want."'], "a back and forth under a reply");
  hasNot(h, ["Ask it to put it back", "as asked"], "a back and forth asks for nothing itself");
  h = page.vmcStripHTML({ ...r, back_and_forth: [{ ...bf, asked: true, times: 1 }] }, { sid, main: "three-quarter" });
  has(h, ['class="vmc-back asked"', 'class="led off"', "the 1st time, as asked", "The request asked about it."], "an asked back and forth");
  hasNot(h, ["seesaw"], "an asked back and forth isn't a seesaw");
  hasNot(page.vmcStripHTML({ ...r, rejected: true }, { sid, main: "three-quarter" }), ["vmc-back"], "a round not kept: its back and forth isn't drawn");
  h = page.vmcStripHTML({ ...r, back_and_forth: [{ ...bf, parts: ['<img src=x onerror="alert(1)">'], since: -1 }, bf, bf] }, { sid, main: "three-quarter" });
  safe(h, "a hostile part in a back and forth");
  has(h, ["&lt;img src=x onerror=&quot;alert(1)&quot;&gt;", "as in round 8 again: it has gone back and forth 3 times.".replace("as", "As"), " · 1 more"], "a hostile name, no since, and a third place counted");
  check(h.split('<div class="vmc-back').length === 3, "two places drawn, the third counted");
  for (const [n, w] of [[1, "1st"], [2, "2nd"], [3, "3rd"], [4, "4th"], [11, "11th"], [12, "12th"], [13, "13th"], [21, "21st"], [22, "22nd"], [101, "101st"], [111, "111th"]]) check(page.vmcOrdinal(n) === w, `${n} is the ${page.vmcOrdinal(n)}`);
  // A round opened says it too.
  const st2 = { ...st, rounds: st.rounds.map((x) => (x.round === 4 ? { ...x, back_and_forth: [bf] } : x)) };
  h = page.vmcDialogHTML(st2, { sid, n: 4, cmp: -1, view: "three-quarter", pass: "clay", changes: false });
  safe(h, "a round opened with a back and forth");
  has(h, ['class="vd-back"', 'class="led amber"', "Back and forth around", "As in round 8 again: it has gone back and forth 3 times since round 6."], "a round opened");
}
{
  // A space kept empty, in the settled list: its name, how it was given, the × that frees it.
  const space = { part: "empty:between the forks", since: 4, request: "keep the forks apart", by: "hand", state: "holds", empty: { name: "between the forks", box: [[0, 1, 0], [4, 3, 1]], between: ["Fork_L", "Fork_R"] } };
  let h = page.vmcSettledHTML([space, { part: "Cab", since: 1, request: "the cab is too tall", state: "holds" }]);
  safe(h, "a space kept empty");
  has(h, ['class="vmc-space"', "Space <bdi>“between the forks”</bdi>", "kept empty since round 4", "between <bdi>Fork_L</bdi> and <bdi>Fork_R</bdi>", "“keep the forks apart”", "· empty",
    'data-vmc-part="empty:between the forks" data-vmc-space="between the forks"', 'aria-label="Stop keeping between the forks empty"', "<bdi>Cab</bdi>"], "the settled list");
  h = page.vmcSettledHTML([{ ...space, request: "kept empty by hand", state: "broken", broken_in: 6, empty: { name: '<b>"x"</b>', box: [[0, 0, 0], [1, 1, 1]] } }]);
  safe(h, "a hostile space name");
  has(h, ['class="vmc-space broken"', "something fills it since round 6", "&lt;b&gt;&quot;x&quot;&lt;/b&gt;"], "a space something fills");
  hasNot(h, ["kept empty by hand", "between <bdi>"], "Chimera's own words for a space with no why aren't quoted");
  check(page.vmcStatusWords({ ...st, settled: [space, { part: "Cab", state: "holds" }] }).endsWith("· 1 settled"), "the status counts settled parts, not spaces");
  // A space something filled, under the reply: with Ask it to clear it, whose words clear it.
  const filled = { part: "empty:between the forks", empty: "between the forks", filled: true, since: 4, request: "keep the forks apart", change: "Pallet, 2 cubes, 0.04 m3" };
  h = page.vmcStripHTML({ round: 6, base: 5, asked: { words: "add a pallet" }, views: view(4), changes: [{ part: "Pallet", kind: "added", words: "added" }], broken: [filled] }, { sid, main: "three-quarter" });
  safe(h, "a space filled");
  has(h, ["Filled a space kept empty, <bdi class=\"vmc-part\">“between the forks”</bdi>: Pallet, 2 cubes, 0.04 m3. It was kept empty in round 4 (“keep the forks apart”).", "Ask it to clear it"], "a filled space under the reply");
  check(page.vmcPutBackWords(filled, 6) === 'Clear the space "between the forks" again: I kept it empty in round 4 ("keep the forks apart"), and in round 6 Pallet, 2 cubes, 0.04 m3 filled it.', `its words: ${page.vmcPutBackWords(filled, 6)}`);
  check(page.vmcPutBackWords({ ...filled, request: "kept empty by hand" }, 6) === 'Clear the space "between the forks" again: I kept it empty in round 4, and in round 6 Pallet, 2 cubes, 0.04 m3 filled it.', "Chimera's own words aren't quoted as mine");
  // Session: Keep a space empty… only where there's a cube grid.
  h = page.vmcRailHTML({ ...st, settled: [] }, { sid, on: true });
  hasNot(h, ["Keep a space empty"], "no grid, no button");
  h = page.vmcRailHTML({ ...st, settled: [], rig: { ...st.rig, grid: { origin: [0, 0, 0], cube: 0.25, block: 8, samples: 3 } } }, { sid, on: true });
  has(h, ['data-vmc-act="keep-empty"', "Keep a space empty…"], "a grid: the button");
  // Settle a part…: the list is written again with what matches (WebKit goes on showing hidden choices).
  const picks = (find, was) => page.vmcPartOptions(["a#order", "footer#foot", "h1#headline", '<i>"bad"</i>'], find, was);
  h = picks();
  safe(h, "settle's parts");
  check((h.match(/<option/g) || []).length === 4 && h.startsWith('<option value="a#order" selected>') && (h.match(/ selected/g) || []).length === 1, `settle's parts, the first picked: ${h}`);
  check(picks(" FOOT ", "a#order") === '<option value="footer#foot" selected>footer#foot</option>', `settle's parts for "foot": ${picks(" FOOT ", "a#order")}`);
  check((picks("e", "h1#headline").match(/<option/g) || []).length === 3 && picks("e", "h1#headline").includes('value="h1#headline" selected'), `the part picked stays picked while it matches: ${picks("e", "h1#headline")}`);
  check(picks("nothing like it", "a#order") === "", "no part matches: nothing to settle by mistake");
  // Its dialog, and what it asks Chimera for.
  h = page.vmcKeepEmptyHTML(["Fork_L", "Fork_R", '<i>"bad"</i>']);
  safe(h, "the dialog");
  has(h, ['<option value="Fork_L" selected>Fork_L</option>', '<option value="Fork_R" selected>Fork_R</option>', "&lt;i&gt;&quot;bad&quot;&lt;/i&gt;", 'data-ke-how="between" aria-pressed="true"', 'data-ke="x0"', 'data-ke="go"'], "the dialog's parts");
  const body = page.vmcKeepEmptyBody;
  check(JSON.stringify(body({ how: "between", name: " the gap ", a: "Fork_L", b: "Fork_R", why: "" })) === '{"body":{"name":"the gap","between":["Fork_L","Fork_R"],"why":""}}', "between two parts");
  check(JSON.stringify(body({ how: "box", name: "the yard", x0: "8", y0: "0", z0: "1", x1: "14", y1: "2", z1: "2.5", why: "clear" })) === '{"body":{"name":"the yard","box":[8,0,1,14,2,2.5],"why":"clear"}}', "a box");
  check(body({ how: "box", name: "the yard", x0: "8", y0: "", z0: "1", x1: "14", y1: "2", z1: "2" }).error === "A box is six numbers in metres.", "a box missing a number");
  check(body({ how: "between", name: "", a: "Fork_L", b: "Fork_R" }).error === "Give the space a name.", "no name");
  check(body({ how: "between", name: "x", a: "Fork_L", b: "Fork_L" }).error === "Pick two different parts.", "one part twice");
}

// What the page does over a while: the rest wait for it.
(async () => {
  const sleep = (ms) => new Promise((done) => setTimeout(done, ms));
  // A reply that changed nothing: "Picturing…" goes when its snap is over, not when the page has waited long
  // enough (15 seconds). An earlier answer's snap at the same place in the chat doesn't end it.
  const box = { q: () => null }, el = { isConnected: true, dataset: { index: "9" }, _m: { role: "assistant", status: "", _session: "c7" }, q: () => box };
  let snapping = false;
  const over = () => tell({ type: "vmc", message: 9, gen_id: el._m.gen_id, unchanged: true });
  answer = (method, url) => {
    if (!url.endsWith("/vmc")) return { messages: [] };
    const now = { on: true, subject: "index.html", kind: "page", snapping, rounds: [{ round: 0 }], settled: [] };
    if (snapping) { snapping = false; over(); } // it ends while the page reads that it's going on
    return now;
  };
  chat.current = "c7"; chat.sess = { id: "c7", loaded: true, vmc: { on: true, subject: "index.html" } }; msgEls = [el];
  for (const how of ["over before the page listens", "over while the page reads"]) {
    Object.assign(page.vmc, { sid: "c7", st: answer("GET", "/vmc"), poll: "", stream: null, loading: null }); page.vmc.follow.clear();
    el._m.gen_id = how;
    page.vmcReplyEnded(el, el._m, "done");
    await sleep(5);
    tell({ type: "state", snapping: false }); tell({ type: "vmc", message: 9, gen_id: "an earlier answer's", unchanged: true });
    await sleep(60);
    check(page.vmc.follow.has(el) && /Picturing index\.html/.test(box.innerHTML), `a reply just done: an earlier answer's snap doesn't end it: ${box.innerHTML}`);
    if (how === "over before the page listens") over(); else { snapping = true; tell({ type: "snapping", message: 9, gen_id: how }); }
    await sleep(60);
    check(!page.vmc.follow.has(el) && box.hidden === true && box.innerHTML === "", `${how}, nothing changed: nothing under it: ${box.innerHTML}`);
  }
  // A switch that's refused (the folder's visual memory is another chat's) is drawn again as it stands.
  const rail = els["#rail-vmc"];
  chat.sess = { id: "c7", loaded: true, vmc: null }; page.vmc.st = null; page.vmc.sid = "";
  answer = (method) => { if (method === "POST") throw new Error("The visual memory in this chat's folder is another chat's."); return null; };
  page.railVMC();
  rail.innerHTML = "as the person left it, ticked";
  for (const f of listeners.change) f({ target: { id: "rail-vmc-on", checked: true } });
  await sleep(5);
  page.railVMC();
  has(rail.innerHTML, ['id="rail-vmc-on"'], "a switch that was refused");
  hasNot(rail.innerHTML, ["checked"], "a switch that was refused is off again");

  console.log(`${checks - fails} of ${checks} checks passed`);
  process.exit(fails ? 1 : 0);
})();
