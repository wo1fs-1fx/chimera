// Run by long_run_test.go with Node, given a run's record as Chimera writes it. The card of a long run (web/long-run.js):
// a row for each phase with a light for each step, how far it is and about how long is left, and a row for each computer.
"use strict";
const fs = require("fs"), path = require("path");
const web = path.join(__dirname, "..", "web"), read = (f) => fs.readFileSync(path.join(web, f), "utf8"), app = read("app.js");
const given = JSON.parse(fs.readFileSync(process.argv[2], "utf8")), r = given.run, now = given.now;
const fn = (name) => { const at = app.search(new RegExp(`^function ${name}\\(`, "m")); if (at < 0) throw new Error(`app.js has moved: no ${name}`); return app.slice(at, app.indexOf("\n}\n", at) + 2); };
const line = (re) => { const m = app.match(re); if (!m) throw new Error(`app.js has moved: ${re}`); return m[0]; };
let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };

const S = { device: { name: "Studio" }, network: { devices: [] } };
const env = {
  S, HERE_HUE: "#5d9db5", helperHue: (d) => ({ Laptop: "#e2b062", Attic: "#b39ddb" }[d] || "#dadde0"), md: (s) => `<p>${s.replace(/</g, "&lt;")}</p>`,
  esc: (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c])),
  fmtNum: (n) => Number(n).toLocaleString("en-US"), plural: (n, w) => `${n} ${w}${n === 1 ? "" : "s"}`, chi: (n) => `<i class="chi-${n}"></i>`, FOLD_DO: "",
  document: { addEventListener() {} }, attachedHTML: () => "", filesHTML: () => "", openSteps: new Set(), deviceLabel: (d) => d, chat: {}, view: "chat",
  helperClock: (w) => w, toolLineHTML: (s) => env.esc(s), deviceIcon: () => "imac", shortModel: (m) => m, normModel: (m) => m, HELPER_DOING: { reading: 1, thinking: 1, writing: 1, drawing: 1, modeling: 1 },
};
const names = ["lrHead", "lrSums", "lrLeft", "lrPhases", "lrComputers", "lrStepHTML", "lrRead", "lrStands"];
const lib = new Function(...Object.keys(env), [line(/^const mixHue = [^\n]*(?:\n(?!const ).*)*/m), line(/^const hueVars = .*$/m), line(/^const helperScreen = .*$/m), fn("fmtDur"), fn("jobDoes"), fn("helperWho"), fn("helperRowHTML"),
  read("pile.js").replace(/^"use strict";/, ""), read("long-run.js").replace(/^"use strict";/, "")].join("\n") + `\nreturn { ${names.join(", ")} };`)(...Object.values(env));
const words = (h) => h.replace(/<li/g, " | <li").replace(/<details/g, " | <details").replace(/<[^>]*>/g, " ").replace(/&#39;/g, "'").replace(/&quot;/g, '"').replace(/&amp;/g, "&").replace(/\s+/g, " ").trim();
const lights = (h) => [...h.matchAll(/<button type="button" class="pile-light([^"]*)" data-lr-step="([^"]*)" title="([^"]*)"[^>]*><span class="led ([\w ]+)"([^>]*)>/g)].map((m) => ({ on: m[1].trim(), chat: m[2], says: m[3], led: m[4], hue: (m[5].match(/--h:([\d, ]+)/) || [])[1] || "" }));
const copy = (x) => JSON.parse(JSON.stringify(x));

// ---------- while it goes on ----------
same(r.phases.map((p) => lib.lrStands(r, p)), ["done", "now", "next", "next"], "where each phase stands");
same(r.phases.map((p) => (lib.lrLeft(r, p, now) === null ? null : Math.round(lib.lrLeft(r, p, now)))), [0, 360, 540, null], "what's left of each: by its own steps, by earlier runs, and nobody can say");
same(lib.lrHead(r, now), { title: "Phase 2 of 4: Parts & <more>", words: "5 of 6 steps done · 10 min so far · at least 15 min left" }, "the head, with one phase nobody knows");
const known = copy(r); known.phases.pop();
same(lib.lrHead(known, now).words, "5 of 6 steps done · 10 min so far · about 15 min left", "and when all are known");
same(Math.round(100 * lib.lrSums(known, now).share), 40, "how far the bar is");
let h = lib.lrPhases(r, "b1", now), l = lights(h);
same(words(h), "| Plan 2 · 4 min | Parts & &lt;more&gt; 3 of 6 · about 6 min left | Light usually 9 min | New", "a row for each phase");
same(l.map((x) => x.led), ["ice", "brick", "ice", "ice", "ice pulse", "off"], "a light for each step, as it stands");
same(l.map((x) => x.hue), ["93, 157, 181", "", "179, 157, 219", "93, 157, 181", "179, 157, 219", ""], "in its computer's colour, and none for one that broke or was called off");
same(l.map((x) => x.on), ["", "", "on", "", "", ""], "the open one is marked");
same([l[2].says, l[4].says, l[5].says], ["The boat: done on Attic, 2 min", "The &lt;b&gt;lamp&lt;/b&gt;: going on on Attic", "The gull: called off on Studio, 1 min"].map((s) => s.replace("going on on", "going on on")), "a light says what it is");
same(/<b>lamp|<more>/.test(h), false, "a title with marks in it stays words");
const first = copy(r); first.steps = first.steps.filter((s) => s.phase !== "parts" || s.chat === "b3");
same(Math.round(lib.lrLeft(first, first.phases[1], now)), 540, "with no step done yet it goes by the last runs: 15 minutes, 6 of them gone");
const slow = copy(first); slow.phases[1].usual_s = 60;
same(Math.round(lib.lrLeft(slow, slow.phases[1], now)), 20, "and never below nothing");

// ---------- the computers ----------
h = lib.lrComputers(r, { b3: { doing: "thinking" } });
same(words(h), "Computers 1 of 2 at work | Studio gemma4:12b free Waits for the next step 2 done | Attic gemma4:12b thinking The &lt;b&gt;lamp&lt;/b&gt; Parts & &lt;more&gt; · 1 done", "who's at what, and what it does now");
same((h.match(/data-doing="(\w+)"/g) || []).join(), 'data-doing="waiting",data-doing="thinking"', "their screens");
same(/data-doing="modeling"/.test(lib.lrComputers({ ...r, steps: r.steps.map((s) => ({ ...s, doing: "modeling" })) }, { b3: { what: "Making it" } })), true, "a Head's screen stays the one its step began with");

// ---------- a step that's opened ----------
lib.lrRead.set("b1", { at: now, sess: { messages: [{ role: "user", content: "Build the boat." }, { role: "assistant", thinking: "From the left.", think_s: 7, content: "Here <it> is.", device: "Attic" }, { role: "user", content: "Smaller." }, { role: "assistant", status: "error", error: "FX2 isn't lending right now." }] } });
const two = copy(r); two.steps[2].turns = 2; two.steps[2].says = "kept by 5 of 6";
same(words(lib.lrStepHTML(two, "b1")), "The boat Open as a chat Hide Attic with gemma4:12b, 2 min, 100 tokens, 2 replies · kept by 5 of 6 | What it was asked (15 letters) Build the boat. | Thought for 7 s about 4 tokens From the left. Here &lt;it> is. | What it was told then (8 letters) Smaller. FX2 isn't lending right now.", "what it was asked, thought and wrote, turn by turn");
same(words(lib.lrStepHTML(r, "b2")).endsWith("Opening…"), true, "before it's read");
lib.lrRead.set("b2", null);
same(words(lib.lrStepHTML(r, "b2")).endsWith("That step is no longer there."), true, "and when it's gone");
same(lib.lrStepHTML(r, "nope"), "", "a step it doesn't have");

// ---------- once it's over ----------
const over = copy(r); over.state = "done"; over.ended = new Date(now).toISOString(); over.phases.forEach((p) => { if (p.began) p.ended = p.ended || over.ended; });
same(lib.lrHead(over), { title: "Done", words: "in 10 min: 6 steps on 2 computers" }, "what it took");
same(words(lib.lrPhases(over, "")), "| Plan 2 · 4 min | Parts & &lt;more&gt; 4 · 6 min | Light not reached | New not reached", "its phases then");
same(words(lib.lrComputers(over)), "Computers 2 computers | Studio gemma4:12b 2 steps 200 tokens | Attic gemma4:12b 1 step 100 tokens", "who did how much");
same(lib.lrHead({ ...over, state: "stopped" }).words, "after 10 min: 6 steps on 2 computers", "stopped");
same(lib.lrHead({ ...over, folded: true }).words, "6 steps on 2 computers", "chats put into one weren't one stretch of time");
same(lib.lrHead({ state: "working", began: r.began, phases: [], steps: [] }, now).title, "Not begun yet", "before its first step");
const late = copy(r); late.steps.forEach((s) => { if (s.status === "running") s.status = "done"; }); late.phases[1].of = 4;
same(lib.lrHead(late, now).title, "Next: Light", "between two phases");
const ends = Math.max(...late.steps.map((s) => Date.parse(s.ended) || 0)); late.steps.forEach((s) => { s.ended = s.ended || new Date(ends).toISOString(); });
same([9, 25].map((m) => lib.lrHead(late, ends + m * 60000).words.split(" · ").pop()), ["at least 9 min left", "nothing for 25 min"], "when nothing happens any more, it says for how long");
same(lib.lrHead(r, now + 40 * 60000).words.includes("nothing for"), false, "a step that takes long isn't nothing");

console.log(`${checks} checks, ${fails} failed`);
process.exit(fails ? 1 : 0);
