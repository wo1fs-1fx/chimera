// Run by long_run_test.go with Node, given a run's record as Chimera writes it. The block of a long run (web/long-run.js):
// its phases as numbered steps, how far it is and about how long is left, each step's prompts, and a row for each computer.
// Then the block on a page of its own: what's open in it stays as it was while the run goes on.
"use strict";
const fs = require("fs"), path = require("path");
const web = path.join(__dirname, "..", "web"), read = (f) => fs.readFileSync(path.join(web, f), "utf8").replace(/^"use strict";/, ""), app = read("app.js");
const given = JSON.parse(fs.readFileSync(process.argv[2], "utf8")), r = given.run, now = given.now;
const fn = (name) => { const at = app.search(new RegExp(`^function ${name}\\(`, "m")); if (at < 0) throw new Error(`app.js has moved: no ${name}`); return app.slice(at, app.indexOf("\n}\n", at) + 2); };
const line = (re) => { const m = app.match(re); if (!m) throw new Error(`app.js has moved: ${re}`); return m[0]; };
let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };

const S = { device: { name: "Studio" }, network: { devices: [] } }, HUE = { Laptop: "#e2b062", Attic: "#b39ddb" };
const env = {
  S, HERE_HUE: "#5d9db5", helperHue: (d, model) => (model ? "#000000" : HUE[d] || "#dadde0"), md: (s) => `<p>${s.replace(/</g, "&lt;")}</p>`, $: () => null, $$: () => [], setHTML() {}, setText() {}, api: async () => ({}), roundHTML: () => "", toast() {},
  esc: (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c])),
  fmtNum: (n) => Number(n).toLocaleString("en-US"), plural: (n, w) => `${Number(n).toLocaleString("en-US")} ${w}${n === 1 ? "" : "s"}`, chi: (n) => `<i class="chi-${n}"></i>`, FOLD_DO: "",
  document: { addEventListener() {} }, window: { addEventListener() {} }, performance: { now: () => 0 }, attachedHTML: () => "", filesHTML: () => "", openSteps: new Set(), deviceLabel: (d) => d, chat: {}, view: "chat",
  helperClock: (w) => w, toolLineHTML: (s) => env.esc(s), deviceIcon: () => "computer", shortModel: (m) => m, normModel: (m) => m, HELPER_DOING: { reading: 1, thinking: 1, writing: 1, drawing: 1, modeling: 1 }, highlightCode: (s) => env.esc(s),
};
const names = ["lrBlocks", "lrFar", "lrSums", "lrLeft", "lrStands", "lrStepHTML", "lrRows", "lrRowHTML", "lrLog", "lrRead", "lrFresh", "lrComputers", "lrSpan", "lrLine", "lrId", "lrFolded", "lrPut"];
const made = (env) => new Function(...Object.keys(env), [line(/^const mixHue = [^\n]*(?:\n(?!const ).*)*/m), line(/^const hueVars = .*$/m), fn("fmtDur"), fn("jobDoes"), fn("helperWho"), fn("helperRowHTML"),
  read("marks-frames.js"), read("marks.js"), read("pile.js"), read("run-log.js"), read("long-run.js")].join("\n") + `\nreturn { ${names.join(", ")} };`)(...Object.values(env));
const lib = made(env);
const words = (h) => h.replace(/<details/g, " | <details").replace(/<[^>]*>/g, " ").replace(/&#39;/g, "'").replace(/&quot;/g, '"').replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&amp;/g, "&").replace(/\s+/g, " ").replace(/ ,/g, ",").trim();
const copy = (x) => JSON.parse(JSON.stringify(x)), far = (x, folded = false, at = now) => lib.lrFar(x, lib.lrBlocks(x), folded, at), steps = (x, at = now) => lib.lrBlocks(x).map((b, i) => words(lib.lrStepHTML(x, b, i, false, at)));

// ---------- while it goes on ----------
const bs = lib.lrBlocks(r);
same(bs.map((b) => [b.id, b.stands, b.prompts.length, b.over, b.of]), [["plan", "done", 2, 2, 2], ["parts", "now", 4, 3, 6], ["light", "next", 0, 0, 0], ["new", "next", 0, 0, 0]].map((x, i) => (i > 1 ? [x[0], x[1], 0, 0, bs[i].of] : x)), "its steps, and how far each is");
same(r.phases.map((p) => (lib.lrLeft(r, p, now) === null ? null : Math.round(lib.lrLeft(r, p, now)))), [0, 360, 540, null], "what's left of each: by its own prompts, by earlier runs, and nobody can say");
same(far(r), "Step 2 of 4 · 10 min so far · at least 15 min left", "beside the title, with one step nobody knows");
const known = copy(r); known.phases.pop();
same([far(known), far(known, true)], ["Step 2 of 3 · 10 min so far · about 15 min left", "Step 2 of 3: parts & <more> · about 15 min left"], "when all are known, and minimized to one line");
same(steps(r), ["Plan On Studio and Attic, 2 prompts, 200 tokens, 4 min, 1 failed Show", "Parts & <more> On Attic and Studio, 3 of 6 prompts done, about 6 min left Show", "Light After step 2, usually 9 min", "New After step 3"], "a line for each step");
const led = (i) => lib.lrStepHTML(r, bs[i], i, false, now).match(/class="led ([\w ]+)" role="img" aria-label="([\w ]+)"/).slice(1).join(": ");
same([led(0), led(1), led(2)], ["ice: done", "wait pulse: at work", "wait: not begun"], "a box is grey until its step is done, and moves while it's at work");
same(/<more>/.test(lib.lrStepHTML(r, bs[1], 1, false, now)), false, "a name with marks in it stays words");
same([/data-lr-step="plan" aria-expanded="false"/.test(lib.lrStepHTML(r, bs[0], 0, false, now)), words(lib.lrStepHTML(r, bs[0], 0, true, now)).endsWith("Hide")], [true, true], "Show opens it, Hide closes it");
const first = copy(r); first.steps = first.steps.filter((s) => s.phase !== "parts" || s.chat === "b3");
same(Math.round(lib.lrLeft(first, first.phases[1], now)), 540, "with nothing done yet it goes by the last runs: 15 minutes, 6 of them gone");
const slow = copy(first); slow.phases[1].usual_s = 60;
same(Math.round(lib.lrLeft(slow, slow.phases[1], now)), 20, "and never below nothing");

// ---------- rounds, and what came without a phase ----------
const iso = (min) => new Date(now + min * 60000).toISOString(), round = (n, from, to) => ({ id: `round ${n}`, name: `Critics, round ${n}`, of: 2, ...(from === undefined ? {} : { began: iso(from) }), ...(to === undefined ? {} : { ended: iso(to) }) });
const step = (chat, phase, title, device, from, to, more = {}) => ({ chat, phase, title, device, model: "m", status: to === undefined ? "running" : "done", began: iso(from), ...(to === undefined ? {} : { ended: iso(to) }), tokens: 10, ...more });
const rounds = { state: "working", began: iso(-30), phases: [{ id: "plan", name: "Plan", began: iso(-30), ended: iso(-20) }, round(1, -20, -10), round(2, -10), round(3), { id: "more", name: "more", began: iso(-29) }],
  steps: [step("p", "plan", "A plan", "Attic", -30, -20), step("l1", "more", "Looked at it", "Studio", -25, -24), step("a", "round 1", "Critic 1", "Attic", -20, -15), step("l2", "more", "Looked again", "Studio", -8, -7), step("b", "round 2", "Critic 1", "Attic", -9)] };
let rb = lib.lrBlocks(rounds);
same(rb.map((b) => [b.name, b.stands, b.rounds, b.prompts.map((s) => s.chat + (s.round ? `:${s.round}` : ""))]), [["Plan", "done", 0, ["p", "l1"]], ["Critics", "now", 3, ["a:1", "l2:2", "b:2"]]], "the rounds are one step, and what came without a phase went to the one at work then");
same(steps(rounds)[1], "Critics On Attic and Studio, round 2 of 3, 2 of 6 prompts done Show", "and its line says which round it is");
same(far(rounds).startsWith("Step 2 of 2"), true, "two steps in all");
rb = lib.lrBlocks({ state: "working", began: iso(0), phases: [{ id: "round 1", name: "Round 1" }, { id: "round 2", name: "Round 2" }], steps: [] });
same(rb.map((b) => b.name), ["Round 1", "Round 2"], "a run of nothing but rounds keeps them apart");

// ---------- a chat that went on for something else ----------
const builder = { state: "working", began: iso(-30), phases: [{ id: "parts", name: "The parts", began: iso(-30), ended: iso(-20) }, round(1, -20)], steps: [step("w", "parts", "The whale, try 1", "Attic", -30, -28), step("x", "parts", "The bones, try 1", "Studio", -30, -25), step("w", "round 1", "The whale mended", "Attic", -8, -5, { from: 4 })] };
rb = lib.lrBlocks(builder);
same(rb.map((b) => b.prompts.map((s) => [lib.lrId(s), s.from || 0, s.to || 0])), [[["w", 0, 4], ["x", 0, 0]], [["w@4", 4, 0]]], "it's a prompt of its own there, and what it did before ends where that begins");
same([lib.lrRows(rb[0]), lib.lrRows(rb[1])].map((l) => l.map((g) => words(lib.lrRowHTML(g, false, {})))), [["Attic The whale, try 1 2 min", "Studio The bones, try 1 5 min"], ["Attic The whale mended 3 min"]], "each with the time it took itself");
const program = (n) => "```js\n" + Array.from({ length: 6 }, (_, i) => `line(${i === 3 ? n : i});`).join("\n") + "\n```";
lib.lrRead.set("w", { at: now, sess: { messages: [{ role: "user", content: "Build the whale." }, { role: "assistant", content: program(3) }, { role: "user", content: "No bow." }, { role: "assistant", content: program(30) }, { role: "user", content: "Its tail is stiff." }, { role: "assistant", content: program(31) }] } });
const logOf = (g) => lib.lrLog(g, new Set()).map(([key, html]) => [key, words(html).replace(/ ([;()])/g, "$1").replace(/\( /g, "(")]);
same(logOf(lib.lrRows(rb[1])[0]), [["w@4:0", "Asked 18 letters Its tail is stiff."], ["w@4:1", "Wrote it again 1 of 6 lines changed -line(30); +line(31);"], ["more", "Open as a chat"]], "its log is its own stretch, held against what was there before");
same(logOf(lib.lrRows(rb[0])[0]).map((x) => x[0]), ["w:0", "w:1", "w:2", "w:3", "more"], "and the one before ends there");

// ---------- a step's prompts ----------
const vote = (chat, device, says, more = {}) => step(chat, "plan", "Which plan is best", device, -10, -9, { says, ...more });
const votes = { state: "working", began: iso(-30), phases: [{ id: "plan", name: "Plan", began: iso(-30) }], steps: [step("p1", "plan", "A plan", "Attic", -30, -20, { doing: "writing" }), vote("v1", "Attic", "Plan A"), vote("v2", "Laptop", "Plan B"), vote("v3", "Studio", "Plan A", { local: true }), vote("v4", "Attic", ""), step("v5", "plan", "Which plan is best", "Laptop", -1), vote("v6", "Laptop", "", { status: "failed", error: "x" })] };
const rows = lib.lrRows(lib.lrBlocks(votes)[0]);
same(rows.map((g) => g.map((s) => s.chat).join("+")), ["p1", "v1+v2+v3+v4", "v5", "v6"], "the same question to several computers is one row; one that's still going, or failed, has its own");
const row = (g, open = false, at = {}) => lib.lrRowHTML(g, open, at), icon = (h) => h.match(/data-(?:icon|mk="[^"]*" data-doing)="(\w+)"[^>]*data-hue="([^"]+)"/).slice(1).join(" ");
same([words(row(rows[0])), words(row(rows[1])), words(row(rows[2], false, { v5: { doing: "thinking" } })), words(row(rows[3]))], ["Attic A plan 10 min", "Attic Laptop Studio Which plan is best Plan A, 2 of 4 4 min", "Laptop Which plan is best thinking", "Laptop Which plan is best didn't come through 1 min"], "who, what, what came of it and how long it took");
same(["done", "stopped", "failed"].map((status) => words(row([1, 2, 3].map((n) => ({ ...rows[0][0], chat: "c" + n, status }))))), ["Attic A plan 3 answers 30 min", "Attic A plan 3 called off 30 min", "Attic A plan 3 failed 30 min"], "several with nothing said: how many, and what became of them");
same([icon(row(rows[0])), icon(row(rows[1])), icon(row(rows[2], false, { v5: { doing: "thinking" } })), icon(row(rows[3]))], ["writing #b39ddb", "writing #b39ddb,#e2b062,#5d9db5", "thinking #e2b062", "failed #dc7462"], "its picture: what was done, in the colours of all who did it");
same([/class="fold"/.test(row(rows[0])), /class="fold"/.test(row(rows[0], true)), /aria-expanded="true"/.test(row(rows[0], true))], [true, false, true], "an open one has no arrow: a click on its row closes it");
same(/data-lr-began="\d+"><\/span>/.test(row(rows[2])), true, "the clock of one at work goes on by itself");

// ---------- a prompt's log ----------
const log = (g, whole = new Set()) => lib.lrLog(g, whole).map(([key, html]) => [key, words(html)]);
same(log(rows[0]), [["wait", "Opening…"]], "before it's read");
lib.lrRead.set("p1", { at: now, sess: { messages: [{ role: "user", content: "Build the boat." }, { role: "assistant", content: "Here <it> is." }] } });
same(log(rows[0]), [["p1:0", "Asked 15 letters Build the boat."], ["p1:1", "Answered Here <it> is."], ["more", "Open as a chat"]], "what it was asked and what it wrote, and the way to its chat");
for (const [id, says] of [["v1", "A, for its light."], ["v2", "B."], ["v3", "A."]]) lib.lrRead.set(id, { at: now, sess: { messages: [{ role: "user", content: "Which is better?" }, { role: "assistant", content: says }] } });
lib.lrRead.set("v4", null);
same(log(rows[1]), [["v1:0", "Asked 16 letters Which is better?"], ["v1:1", "Attic A, for its light."], ["v2:1", "Laptop B."], ["v3:1", "Studio A."]], "the question once, and each computer's answer under it");
same(lib.lrLog(rows[1], new Set()).map((x) => x[2]), ["#b39ddb", "#b39ddb", "#e2b062", "#5d9db5"], "each in its own colour");
lib.lrRead.set("v6", null);
same(log(rows[3]), [["wait", "That prompt's chat is no longer there."]], "and when it's gone");
const over_ = rows[0][0];
same([lib.lrFresh(over_), lib.lrFresh({ ...over_, ended: iso(0) }), lib.lrFresh(rows[2][0]), lib.lrFresh(rows[3][0])], [true, false, false, true], "read again while it's at work, and once after");

// ---------- the computers ----------
let h = lib.lrComputers(r, { b3: { doing: "thinking" } });
same(words(h), "Computers 1 of 2 at work | Studio gemma4:12b free Waits for the next step 2 done | Attic gemma4:12b thinking The <b>lamp</b> Parts & <more> · 1 done", "who's at what, and what it does now");
same(h.match(/data-doing="(\w*)" data-at="(\w*)" data-hue="([^"]+)"/g), ['data-doing="" data-at="" data-hue="#5d9db5"', 'data-doing="thinking" data-at="" data-hue="#b39ddb"'], "their marks, each in its computer's one colour");
same(/<b>lamp/.test(h), false, "a title with marks in it stays words");
same(/data-doing="modeling"/.test(lib.lrComputers({ ...r, steps: r.steps.map((s) => ({ ...s, doing: "modeling" })) }, { b3: { what: "Making it" } })), true, "a Head's stays what its prompt began with");

same(/The pier, and 1 more/.test(words(lib.lrComputers({ ...r, steps: [...r.steps, step("b5", "parts", "The pier", "Attic", -1)] }))), true, "one that gives several answers at once says at how many things it is");

// Minimized: each computer itself, with what it does.
h = lib.lrLine(r, { b3: { doing: "thinking" } });
same(h.match(/title="[^"]*"( class="free")?|data-doing="\w*"|data-kind="\w+"/g), ['title="Studio: free" class="free"', 'data-doing=""', 'data-kind="computer"', 'title="Attic: The &lt;b&gt;lamp&lt;/b&gt;"', 'data-doing="thinking"', 'data-kind="computer"'], "the computers in one line");

// ---------- once it's over ----------
const over = copy(r); over.state = "done"; over.ended = new Date(now).toISOString(); over.phases.forEach((p) => { if (p.began) p.ended = p.ended || over.ended; });
same(far(over), "Done: 4 steps on 2 computers · 10 min · 600 tokens in total", "what it took");
same(steps(over), ["Plan On Studio and Attic, 2 prompts, 200 tokens, 4 min, 1 failed Show", "Parts & <more> On Attic and Studio, 4 prompts, 400 tokens, 6 min Show", "Light Not reached", "New Not reached"], "its steps then");
h = lib.lrComputers(over);
same([words(h), h.match(/data-icon="(\w+)"/g)], ["Computers 2 computers | Studio gemma4:12b 2 prompts 200 tokens | Attic gemma4:12b 1 prompt 100 tokens", ['data-icon="rest"', 'data-icon="rest"']], "who did how much, and their marks at rest");
const none = (state) => words(lib.lrComputers({ ...over, state, steps: [{ ...over.steps[0], status: state === "stopped" ? "stopped" : "failed" }] }));
same([none("stopped"), none("done")], ["Computers 1 computer | Studio gemma4:12b 0 prompts Called off", "Computers 1 computer | Studio gemma4:12b 0 prompts Nothing came of it"], "and of one that got nothing done, that its part isn't");
same(far({ ...over, state: "stopped" }), "Stopped after 10 min: 6 prompts on 2 computers", "stopped");
same(far({ ...over, folded: true, phases: [over.phases[0]] }), "Done: 6 prompts on 2 computers · 600 tokens in total", "chats put into one weren't one stretch of time");
same(far({ state: "working", began: r.began, phases: [], steps: [] }), "Not begun yet", "before its first prompt");
const late = copy(r); late.steps.forEach((s) => { if (s.status === "running") s.status = "done"; }); late.phases[1].of = 4;
same(far(late).split(" · ")[0], "Next: light", "between two steps");
const ends = Math.max(...late.steps.map((s) => Date.parse(s.ended) || 0)); late.steps.forEach((s) => { s.ended = s.ended || new Date(ends).toISOString(); });
same([9, 25].map((m) => far(late, false, ends + m * 60000).split(" · ").pop()), ["at least 9 min left", "nothing for 25 min"], "when nothing happens any more, it says for how long");
same(far(r, false, now + 40 * 60000).includes("nothing for"), false, "a prompt that takes long isn't nothing");
same([8, 59.6, 600, 5399, 7200, 7805].map(lib.lrSpan), ["8 s", "1 min", "10 min", "90 min", "2 h", "2 h 10 min"], "how long, in words");

// ---------- what it came to, under the block ----------
// A small stand-in for the page's own nodes: enough of them to see which ones stay, and that none that stays is moved (a page
// in a frame would begin anew).
let moved = 0;
class El {
  constructor(tag, attrs = "", html = "") {
    Object.assign(this, { tagName: tag.toUpperCase(), attrs: {}, dataset: {}, childNodes: [], parentElement: null, html, style: {}, hidden: / hidden/.test(attrs), paused: true });
    for (const [, k, v = ""] of attrs.matchAll(/([\w-]+)(?:="([^"]*)")?/g)) { this.attrs[k] = v; if (k.startsWith("data-")) this.dataset[k.slice(5).replace(/-(\w)/g, (_, c) => c.toUpperCase())] = v; }
    this.classList = { add: (c) => { this.className = `${this.className || ""} ${c}`.trim(); }, contains: (c) => (this.className || "").split(" ").includes(c) };
    this.className = this.attrs.class || "";
  }
  static parse(html) { // well-formed, as the page's own is
    const out = [], up = [];
    for (const m of html.matchAll(/<(\/?)(\w+)([^>]*)>|[^<]+/g)) {
      if (m[1]) { const x = up.pop(); x.html = html.slice(x.at, m.index + m[0].length); continue; }
      const x = m[2] ? new El(m[2], m[3]) : { text: m[0], parentElement: null };
      if (up.length) { up[up.length - 1].childNodes.push(x); x.parentElement = up[up.length - 1]; } else out.push(x);
      if (m[2]) { x.at = m.index; up.push(x); }
    }
    return out;
  }
  get children() { return this.childNodes.filter((x) => x instanceof El); }
  get firstElementChild() { return this.children[0] || null; }
  get lastChild() { return this.childNodes[this.childNodes.length - 1] || null; }
  get nextElementSibling() { const all = this.parentElement.children; return all[all.indexOf(this) + 1] || null; }
  get outerHTML() { return this.html; }
  set innerHTML(h) { this.childNodes = El.parse(h); for (const x of this.childNodes) x.parentElement = this; }
  insertAdjacentHTML(at, h) { const all = El.parse(h); for (const x of at === "afterbegin" ? all.reverse() : all) if (at === "afterbegin") this.insertBefore(x, this.childNodes[0]); else if (at === "beforebegin") this.parentElement.insertBefore(x, this); else this.append(x); }
  insertBefore(x, y) { if (x.parentElement === this) moved++; if (x.parentElement) x.remove(); const i = y ? this.childNodes.indexOf(y) : -1; this.childNodes.splice(i < 0 ? this.childNodes.length : i, 0, x); x.parentElement = this; }
  append(...xs) { for (const x of xs) { if (x.parentElement) El.prototype.remove.call(x); this.childNodes.push(x); x.parentElement = this; } }
  replaceChildren(...xs) { this.childNodes = []; this.append(...xs); }
  replaceWith(x) { const up = this.parentElement, i = up.childNodes.indexOf(this); if (x.parentElement) x.remove(); up.childNodes[i] = x; x.parentElement = up; this.parentElement = null; }
  remove() { const up = this.parentElement; if (up) up.childNodes.splice(up.childNodes.indexOf(this), 1); this.parentElement = null; }
  contains(x) { for (; x; x = x.parentElement) if (x === this) return true; return false; }
  closest(q) { const own = q.split(", ").filter((o) => !/ /.test(o)); for (let x = this; x; x = x.parentElement) if (own.some((o) => x.is(o))) return x; return null; }
  is(q) { const [, tag, rest] = /^(\w*)(.*)$/.exec(q); return (!tag || this.tagName === tag.toUpperCase()) && [...rest.matchAll(/\.([\w-]+)|\[([\w-]+)(?:="([^"]*)")?\]/g)].every(([, c, k, v]) => (c ? this.classList.contains(c) : k in this.attrs && (v === undefined || this.attrs[k] === v))); }
  all(q) { const own = q.split(", "); return this.children.flatMap((x) => [...(own.some((o) => x.is(o)) ? [x] : []), ...x.all(q)]); }
}
const say = [], shown = [], again = [], page = { activeElement: null, addEventListener(k, f) { this[k] = f; }, createElement: (t) => new El(t) }, win = { addEventListener(k, f) { this[k] = f; } };
let drawn = 0, block = null;
const under = new Function(...Object.keys(env), "afterWeb", "setNote", "watchPreviews", "watchModels", "showAgain", "edit3d", "confirm", [line(/^const mixHue = [^\n]*(?:\n(?!const ).*)*/m), line(/^const hueVars = .*$/m), fn("helperWho"), line(/^const RUN_PLAYS = .*$/m), fn("pagesWritten"), fn("pagesHTML"),
  read("marks-frames.js"), read("marks.js"), read("pile.js"), read("run-log.js"), read("long-run.js")].join("\n") + "\nlrDraw = () => {};\nreturn { fillLongRun, lrHands, lrPut, lrFolded, lrTook: (f) => lrTook(f) };")(
  ...Object.values({ ...env, document: page, window: win, $: (q, at) => (at ? at.all(q)[0] || null : null), $$: (q, at) => (at ? at.all(q) : /iframe/.test(q) ? block.all("iframe") : []), md: (x) => { drawn++; return x.split("\n\n").map((l) => (/^#/.test(l) ? `<h${l.match(/^#+/)[0].length + 2}>${l.replace(/^#+ /, "")}</h${l.match(/^#+/)[0].length + 2}>` : `<p>${l}</p>`)).join(""); },
    filesHTML: (m) => ((m.files || []).length ? `<div class="files">${m.files.map((f) => `<audio data-file="${f.id}"></audio>`).join("")}</div>` : "") }),
  () => "", () => {}, () => {}, () => {}, (f) => { again.push(f); under.lrTook(f); }, null, () => true);
const msgEl = () => { const el = new El("div", 'class="msg long-run"'); el.innerHTML = '<div class="body"></div><div class="msg-tools"><button data-msg-act="regen"></button></div><div class="meta"></div>'; return (block = el); };
const draw = (el, m, change = {}) => { Object.assign(m, change); if (change.run) m.long_run = { ...m.long_run, ...change.run }; under.fillLongRun(el, (el._m = m)); return el.all(".body")[0]._parts; };
const text = (x) => (x.text !== undefined ? x.text : x.childNodes.map(text).join("") + (x.className === "caret" ? "|" : ""));

// The block itself: a run that's done is one line, unless something is open in it; and a step's line changes without what's
// open under it being touched.
same([lib.lrFolded({ folded: null, steps: new Set() }, { state: "done" }), lib.lrFolded({ folded: null, steps: new Set(["parts"]) }, { state: "done" }), lib.lrFolded({ folded: true, steps: new Set(["parts"]) }, { state: "done" }), lib.lrFolded({ folded: null, steps: new Set() }, { state: "working" })],
  [true, false, true, false], "it doesn't fold over a step you've opened");
const li = new El("li"), rows1 = new El("div", 'class="lr-prompts"');
lib.lrPut(li, "<b>The pieces</b><i>1 of 3</i>");
li.append(rows1);
moved = 0;
under.lrPut(li, "<b>The pieces</b><i>2 of 3</i>", undefined, rows1);
same([li.childNodes.map((x) => (x === rows1 ? "its rows" : text(x))), rows1.parentElement === li, moved], [["The pieces", "2 of 3", "its rows"], true, 0], "its open rows stay under its new line");

// Its words, a piece at a time: what stands there stays, only what's new is put after it.
let el = msgEl(), msg = { role: "assistant", content: "", long_run: { ...copy(r), state: "working" } };
let [said] = draw(el, msg);
same([said.children.length, el.all(".msg-tools")[0].hidden], [0, true], "nothing yet, and nothing to copy");
draw(el, msg, { content: "# Rye\n\nDense and dark." });
const [rye, dark] = said.children;
same([text(said), el.all(".msg-tools")[0].hidden], ["RyeDense and dark.|", true], "the first piece, with a sign that more comes");
dark.marked = true; // as with words you've marked, or code you've opened
draw(el, msg, { content: "# Rye\n\nDense and dark.\n\n# Soda bread\n\nNo yeast." });
same([said.children[0] === rye, said.children[1] === dark, dark.marked, text(said)], [true, true, true, "RyeDense and dark.Soda breadNo yeast.|"], "the next one comes after it, and what stood there is the same");
draw(el, msg, { content: "## Rye\n\nDense and dark.\n\n## Soda bread\n\nNo yeast.\n\n## Coffee" }); // all titles alike once most are so (alikeTitles)
same([said.children[0] === rye, said.children[0].tagName, said.children[1] === dark, text(said)], [false, "H4", true, "RyeDense and dark.Soda breadNo yeast.Coffee|"], "a title that's written otherwise by then is the only thing drawn anew");
const n0 = drawn;
draw(el, msg, { run: { says: "Round 2" } });
same([drawn, said.children[1] === dark], [n0, true], "the block changes, the words aren't read again");
draw(el, msg, { run: { state: "done" } });
same([text(said), said.children[1] === dark, el.all(".msg-tools")[0].hidden, el.all('[data-msg-act="regen"]')[0].hidden], ["RyeDense and dark.Soda breadNo yeast.Coffee", true, false, true], "done, the sign goes, and it can be copied, but not written again");

// Its pages: a click while the run goes on, by itself after that, each time the newest.
el = msgEl(); msg = { role: "assistant", content: "", pages: ["index.html"], long_run: { ...copy(r), state: "working", made: 1 } };
let [, pages, files] = draw(el, msg);
const head = (x) => text(x.all(".pagefile-head")[0]), open = (x) => { x.dataset.shown = "1"; x.append(...El.parse('<div class="preview"><div class="preview-bar"><span class="fine">As it is there now.</span></div><iframe></iframe></div>')); return x.all("iframe")[0]; };
let p1 = pages.children[0];
same([p1.dataset.preview, /What it has so far.*Show it/.test(head(p1))], ["manual", true], "its page so far waits for a click");
let f1 = open(p1);
draw(el, msg, { run: { made: 2 } });
same([pages.children[0] === p1, again.length, again[0] === f1, p1.all(".lr-newer").length], [true, 1, true, 0], "a newer version, and nobody in the page: it's loaded again where it stands");
win.message({ data: { type: "chimera-used" }, source: undefined });
f1.contentWindow = {};
win.message({ data: { type: "chimera-used" }, source: f1.contentWindow });
draw(el, msg, { run: { made: 3 } });
draw(el, msg, { run: { made: 4 } });
same([again.length, text(p1.all(".lr-newer")[0]), p1.all(".lr-newer").length], [1, "A newer version is here.Show it", 1], "somebody plays in it: theirs goes on, and the newer one is offered, once");
draw(el, msg, { run: { state: "done", made: 5 } });
same([again.length, pages.children[0] === p1, p1.dataset.preview, /^index\.htmlWhat it made/.test(head(p1)), moved], [1, true, "auto", true, 0], "also as the run ends");
el._m = msg; page.click({ target: p1.all("[data-lr-newer]")[0] });
same([again.length, again[1] === f1, p1.all(".lr-newer").length, f1._used], [2, true, 0, false], "a click shows it, and from then on it's one nobody has touched");
page.activeElement = f1;
draw(el, msg, { run: { made: 6 } });
same([again.length, p1.all(".lr-newer").length], [2, 1], "the keys going into it say the same");
page.activeElement = null; under.lrTook(f1);
f1.dataset.parked = "/x";
draw(el, msg, { run: { made: 7 } });
same(again.length, 2, "one that stands still on a phone begins with the newest anyway");
delete f1.dataset.parked;
draw(el, msg, { pages: ["start.html", "index.html", "end.html"], run: { made: 8 } });
same([pages.children.map((x) => x.dataset.pagePath), pages.children[1] === p1, again.length, moved], [["start.html", "index.html", "end.html"], true, 3, 0], "more pages come in around it");
f1._used = true;
draw(el, msg, { pages: ["start.html"], run: { made: 9 } });
same(pages.children.map((x) => x.dataset.pagePath), ["start.html", "index.html"], "one that isn't among them any more stays as long as somebody is in it");
f1._used = false;
draw(el, msg, { run: { made: 10 } });
same(pages.children.map((x) => x.dataset.pagePath), ["start.html"], "and goes then");
p1 = pages.children[0]; open(p1); p1.all(".preview")[0].remove(); // stopped by hand (held.js)
draw(el, msg, { run: { made: 11 } });
same(/Show it$/.test(head(p1)), true, "a page you stopped can be shown again");

// Its files the same.
draw(el, msg, { files: [{ id: "s1" }], run: { made: 12 } });
const song = files.all("audio")[0];
draw(el, msg, { files: [{ id: "s2" }], run: { made: 13 } });
same(files.all("audio").map((x) => x.dataset.file), ["s2"], "newer files take their place");
Object.assign(files.all("audio")[0], { paused: false });
draw(el, msg, { files: [{ id: "s3" }], run: { made: 14 } });
draw(el, msg, { files: [{ id: "s4" }], run: { made: 15 } });
same([files.all("audio").map((x) => x.dataset.file), files.all(".lr-newer").map(text)], [["s2"], ["Newer files are here.Show them"]], "but not while a song plays");
page.click({ target: files.all("[data-lr-newer]")[0] });
same([files.all("audio").map((x) => x.dataset.file), files.all(".lr-newer").length], [["s4"], 0], "till you ask for them");

console.log(`${checks - fails} of ${checks} checks passed`);
process.exit(fails ? 1 : 0);
