// Run by web_helpers_test.go with Node. The Helpers panel (helperRows and helpersHTML in
// web/app.js): what an engine's reply handed to the person's other computers, read from its
// saved rounds (start_jobs, job_results, ask_computer) and from the live "jobs" line; and the
// colors its helpers go by (helperHue).
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const icons = ["icons.js", "marks-frames.js", "marks.js"].map((f) => fs.readFileSync(path.join(__dirname, "..", "web", f), "utf8")).join("\n"); // chi, the pixel icons, and the computers' marks
const line = (start) => app.split("\n").find((l) => l.startsWith(start));
const lw = app.indexOf("function listWords(items) {"), lwEnd = app.indexOf("\n}\n", lw) + 3;
const pre = [app.slice(lw, lwEnd), line("const esc = "), line("const plural = "), line("const fmtNum = "), line("const normModel = "), line("const shortModel = ")];
const from = app.indexOf("// The Helpers panel (Dec 21 2026"), to = app.indexOf("// End of the Helpers panel.");
const tl = app.indexOf("function toolLineHTML(s) {"), tlEnd = app.indexOf("\n}\n", tl) + 3;
const fd = app.indexOf("function fmtDur(s) {"), fdEnd = app.indexOf("\n}\n", fd) + 3;
const di = app.indexOf("function deviceIcon(d) {"), diEnd = app.indexOf("\n}\n", di) + 3;
if (pre.some((l) => !l) || from < 0 || to < from || tl < 0 || fd < 0 || di < 0) throw new Error("app.js has moved: the Helpers panel's parts aren't where this check looks");
const pc = (name, id = name) => ({ id, name });
const S = { device: pc("FX3"), network: { devices: [pc("FX4"), pc("FX3"), pc("FX1"), pc("FX2")] } }, chat = { current: "c1" };
const { helperRows, helpersHTML, jobLine, liveJobs, jobResultLines, helperHue, callHues, hueFrame, jobsLineHTML, HELPER_HUES, HERE_HUE, deviceIcon, jobDoes, mixHue, splitBack, helperClock, withAsking } = new Function("S", "chat", icons + pre.join("\n") + "\n" + app.slice(tl, tlEnd) + app.slice(fd, fdEnd) + app.slice(di, diEnd) + app.slice(from, to)
  + "\nreturn { helperRows, helpersHTML, jobLine, liveJobs, jobResultLines, helperHue, callHues, hueFrame, jobsLineHTML, HELPER_HUES, HERE_HUE, deviceIcon, jobDoes, mixHue, splitBack, helperClock, withAsking };")(S, chat);

const chi = new Function(icons + "\nreturn chi;")();

let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };
const same = (a, b, what) => check(JSON.stringify(a) === JSON.stringify(b), `${what}: ${JSON.stringify(a)}, want ${JSON.stringify(b)}`);

// Lines as remoteJob.line writes them (engine_tools_jobs.go), fmtDurShort's durations included.
same(jobLine("terrain: done by qwen4-35b-a3b-q4 on FX2 in 4 min (6,012 tokens at 50.2 a second), saved as `src/terrain.js` (240 lines)"),
  { name: "terrain", state: "done", model: "qwen4-35b-a3b-q4", device: "FX2", took: "4 min", tokens: 6012, speed: 50.2, think: "", saved: "src/terrain.js", lines: 240, cut: false, note: "" }, "a job done with its file");
same(jobLine("critic: done by FX1 in 1 h 5 min (1 token), cut off at its length limit; its file had no end"),
  { name: "critic", state: "done", model: "", device: "FX1", took: "1 h 5 min", tokens: 1, speed: 0, think: "", saved: "", lines: 0, cut: true, note: "its file had no end" }, "a long one, cut off, with a note");
same(jobLine("hud: done by qwen4-35b-a3b-iq3 on FX1 in 45 s (you've had its answer; ask for it by name to have it again)").took, "45 s", "a job already given");
same(jobLine("hud: FX1 is working on it (0 s so far), to be saved as `hud.js`"), { name: "hud", state: "running", model: "", device: "FX1", took: "0 s", think: "", speed: 0, saveAs: "hud.js" }, "a job started");
// Since Dec 21 a line says the thinking a job was asked for and, while it works, how fast it writes.
same(jobLine("critic: done by qwen4-35b-a3b-iq3 on FX1 in 4 min (6,115 tokens at 52.0 a second, thinking off)"),
  { name: "critic", state: "done", model: "qwen4-35b-a3b-iq3", device: "FX1", took: "4 min", tokens: 6115, speed: 52, think: "off", saved: "", lines: 0, cut: false, note: "" }, "a job done, with the thinking it was asked for");
same(jobLine("hud: qwen4 on FX2 is working on it (3 min so far, thinking low, 4.7 tokens a second), to be saved as `hud.js`"),
  { name: "hud", state: "running", model: "qwen4", device: "FX2", took: "3 min", think: "low", speed: 4.7, saveAs: "hud.js" }, "a job at work, its thinking and how fast it writes");
// A job whose thinking filled its room answers from it, and its line says so (job_think.go).
same(jobLine("critic: qwen4 on FX1 is working on it (12 min so far, thinking high, 58.8 tokens a second); on the way, its thinking filled the room it had (11 min); it's answering from that thinking now"),
  { name: "critic", state: "running", model: "qwen4", device: "FX1", took: "12 min", think: "high", speed: 58.8, saveAs: "", note: "on the way, its thinking filled the room it had (11 min); it's answering from that thinking now" }, "a job answering from its thinking");
same(jobLine("critic: done by qwen4 on FX1 in 13 min (1,900 tokens at 59.0 a second, thinking high); on the way, its thinking filled the room it had (11 min); it answered from that thinking").note,
  "on the way, its thinking filled the room it had (11 min); it answered from that thinking", "and one that did");
same(jobLine("sky: waiting for a free computer to try again (FX2 wrote 4.7 tokens a second, against the 52 it lists, so it went to another computer)").why,
  "a free computer to try again (FX2 wrote 4.7 tokens a second, against the 52 it lists, so it went to another computer)", "a job taken from a computer far too slow");
same(jobLine("hud: qwen4-35b-a3b-iq3 on FX1 is working on it (3 min so far)").model, "qwen4-35b-a3b-iq3", "its model once it's known");
// A page a job wrote is walked through and fixed before the job is over (job_mend.go).
same(jobLine("world: qwen4 on FX1 is working on it (2 min so far, thinking off), to be saved as `world.html`; it's written, and Chimera walks through it while FX1 fixes what's wrong with it"),
  { name: "world", state: "running", model: "qwen4", device: "FX1", took: "2 min", think: "off", speed: 0, saveAs: "world.html", note: "it's written, and Chimera walks through it while FX1 fixes what's wrong with it" }, "a job whose page is walked through");
same(jobLine("world: done by qwen4 on FX1 in 3 min (4,100 tokens at 44.0 a second, thinking off), saved as `world.html` (210 lines); 2 things fixed in it on the way"),
  { name: "world", state: "done", model: "qwen4", device: "FX1", took: "3 min", tokens: 4100, speed: 44, think: "off", saved: "world.html", lines: 210, cut: false, note: "2 things fixed in it on the way" }, "and one that's done, with what was fixed");
// Since Dec 24 a line says what its model did too (job_hands.go), and that it was stopped as it went round in circles.
same(jobLine("facts: done by qwen4-uncensored:q4 on FX0 in 15 min (11,866 tokens at 20.8 a second, thinking low), after 13 searches and 7 pages read, saved as `sections/main-3.md` (50 lines)"),
  { name: "facts", state: "done", model: "qwen4-uncensored:q4", device: "FX0", took: "15 min", tokens: 11866, speed: 20.8, think: "low", saved: "sections/main-3.md", lines: 50, cut: false, note: "", did: "13 searches and 7 pages read" }, "a job that looked things up");
same(jobLine("play: done by qwen4-code:latest on FX0 in 8 min (5,935 tokens at 21.9 a second, thinking off), after 20 tries on a page; on the way, qwen4-uncensored:q4 on FX0 answered with nothing"),
  { name: "play", state: "done", model: "qwen4-code:latest", device: "FX0", took: "8 min", tokens: 5935, speed: 21.9, think: "off", saved: "", lines: 0, cut: false, note: "on the way, qwen4-uncensored:q4 on FX0 answered with nothing", did: "20 tries on a page" }, "one that tried it out");
same(jobLine("play: qwen3.5:9b on FX4 is working on it (6 min so far, 7 tries on a page, thinking off, 53.9 tokens a second)"),
  { name: "play", state: "running", model: "qwen3.5:9b", device: "FX4", took: "6 min", think: "off", speed: 53.9, saveAs: "", did: "7 tries on a page" }, "one still at it");
same(jobLine("read: qwen4 on FX4 is working on it (2 min so far, 3 searches, 1 thing looked up and 2 pages read), to be saved as `a.md`"),
  { name: "read", state: "running", model: "qwen4", device: "FX4", took: "2 min", think: "", speed: 0, saveAs: "a.md", did: "3 searches, 1 thing looked up and 2 pages read" }, "three things it did");
same(jobLine("play: done by m-b on FX0 in 0 s (1,023 tokens, thinking off), stopped where it began to say the same things over again; on the way, x on FX0 answered with nothing").note,
  "stopped where it began to say the same things over again; on the way, x on FX0 answered with nothing", "one that went round in circles");
same(jobLine("sky: not done: FX4 answered with nothing"), { name: "sky", state: "failed", why: "FX4 answered with nothing" }, "a job not done");
same(jobLine("sky: waiting for a free computer to try again (FX4 answered with nothing)").state, "waiting", "a job waiting");
same(jobLine("Something else entirely"), null, "a line that isn't a job's");

// The live line under a reply (engineJobs.movedLocked).
same([...liveJobs("Your other computers: terrain ✓ · hud on FX1 · sky waiting · old one ✗")], [["terrain", { state: "done" }], ["hud", { state: "running", device: "FX1" }], ["sky", { state: "waiting" }], ["old one", { state: "failed" }]], "the live line");
same([...liveJobs("")], [], "no line");
// What an answer has from memory comes in a line of its own (job_memory.go).
{
  const [j] = jobResultLines("1 of 1 job is over.\n- facts: done by qwen4 on FX0 in 9 min (900 tokens at 20.0 a second), after 3 searches, saved as `a.md` (9 lines)\n  From memory, in nothing it read: “Tide Forge” (Harbor Patrol), 6,500,000 (Harbor Patrol). Check these, or leave them out.\n  It said beside the file:\n```\nTwo weren't found.\n```\nIt read: https://example.org/a.");
  same([j.memory, j.walk, j.answer], ["“Tide Forge” (Harbor Patrol), 6,500,000 (Harbor Patrol).", undefined, "Two weren't found."], "what's from memory");
  const h = helpersHTML({ status: "", rounds: [{ calls: [{ name: "start_jobs", args: { jobs: [{ name: "facts", task: "Check the dates." }] }, result: "1 job is started. Each computer does one at a time:\n- facts: FX0 is working on it (0 s so far)" }, { name: "job_results", args: {}, result: "1 of 1 job is over.\n- facts: done by qwen4 on FX0 in 9 min\n  From memory, in nothing it read: “Tide <b>Forge”. Check these, or leave them out.\n```\nIt was.\n```" }] }] });
  check(h.includes('<div class="hl-label">From memory, in nothing it read</div><pre class="hl-walk">“Tide &lt;b&gt;Forge”.</pre>') && !h.includes("walked through"), "and on the page: " + h.slice(-700));
}
// A helper at work has a clock of its own, from when it began, not from the lead's last look at it.
{
  const now = Date.now(), began = now - 12 * 60e3 - 5e3;
  same([5, 59, 60, 725, 3600, 7500].map((s) => helperClock("reading", now - s * 1000 - 200)), ["reading · 5 s", "reading · 59 s", "reading · 1 min", "reading · 12 min", "reading · 1 h 0 min", "reading · 2 h 5 min"], "its clock");
  same(helperClock("reading", now + 5000), "reading · 0 s", "a phone whose clock is behind");
  const m = { status: "pending", rounds: [{ calls: [{ name: "start_jobs", args: { jobs: [{ name: "facts", task: "Check the dates." }] }, result: "1 job is started. Each computer does one at a time:\n- facts: FX4 is working on it (0 s so far)" }] }],
    _jobs: "Your other computers: facts on FX4", _doing: { facts: "searching" }, _began: { facts: began } };
  const live = helpersHTML(m), over = helpersHTML({ ...m, status: "", _jobs: "" });
  check(live.includes(`data-began="${began}" data-say="looking things up">looking things up · 12 min</span>`) && !live.includes("· 0 s"), "the row of one at work: " + live.slice(0, 900));
  check(!over.includes("data-began") && over.includes("still working when the reply ended"), "and once the reply is over");
  check(!helpersHTML({ ...m, _began: undefined }).includes("data-began"), "from an older Chimera, without it");
}

const started = "3 jobs are started. Each computer does one at a time:\n- terrain: FX2 is working on it (0 s so far), to be saved as `src/terrain.js`\n- critic: FX1 is working on it (0 s so far)\n- hud: waiting for a free computer\nThey work while you go on: do your own part now.";
const results = "2 of 3 jobs are over.\n- terrain: done by qwen4-35b-a3b-q4 on FX2 in 4 min (6,012 tokens at 50.2 a second), saved as `src/terrain.js` (240 lines)\n  It said beside the file:\n```\nHere's the terrain module.\n```\n"
  + "- critic: done by qwen4-35b-a3b-iq3 on FX1 in 2 min (3,100 tokens at 55.0 a second)\n````\n1. The fog hides the temple.\n```js\nfog.near = 5\n```\n2. No HUD.\n````\n"
  + "- hud: qwen4-35b-a3b-iq3 on FX1 is working on it (1 min so far)\nThe rest are still going: do more of your own part.";
const rs = jobResultLines(results);
same(rs.map((j) => [j.name, j.state, j.answer || ""]), [["terrain", "done", "Here's the terrain module."], ["critic", "done", "1. The fog hides the temple.\n```js\nfog.near = 5\n```\n2. No HUD."], ["hud", "running", ""]], "answers in their fences, a longer fence holding a shorter one");

const reply = (calls, more = {}) => ({ role: "assistant", status: "done", rounds: [{ calls }], ...more });
const m = reply([
  { name: "start_jobs", args: { jobs: [{ name: "terrain", task: "Write the terrain.", save_as: "src/terrain.js", computer: "FX2" }, { name: "critic", task: "Attack the page." }, { name: "hud", task: "Write the HUD." }] }, result: started },
  { name: "write_file", args: { path: "index.html" }, result: "Wrote it." },
  { name: "job_results", args: { wait_seconds: 600 }, result: results },
  { name: "ask_computer", args: { task: "Name three Greek monsters.", computer: "FX4" }, shown: "Asked FX4's qwen4-35b-a3b-q4: Name three Greek monsters.", secs: 41,
    result: "The answer from FX4's qwen4-35b-a3b-q4 (80 tokens at 28.1 a second):\nCerberus, the Hydra, the Minotaur." },
  { name: "ask_computer", args: '{"task":"again"}', shown: "Asked FX2: no answer in time", error: true, result: "No answer came from FX2 in 10 min, so the job was stopped." },
  { name: "start_jobs", error: true, args: { jobs: [{ name: "x" }] }, result: "Nothing was started. Fix these and call start_jobs again:\n- \"x\": it has no task" },
]);
const rows = helperRows(m);
same(rows.jobs.map((j) => [j.name, j.state, j.device, j.model, j.task, j.saveAs]), [
  ["terrain", "done", "FX2", "qwen4-35b-a3b-q4", "Write the terrain.", "src/terrain.js"],
  ["critic", "done", "FX1", "qwen4-35b-a3b-iq3", "Attack the page.", ""],
  ["hud", "ended", "FX1", "qwen4-35b-a3b-iq3", "Write the HUD.", ""]], "the jobs, each as it last stood, with the job it was given (the reply is over: hud wasn't waited for)");
same(rows.asks.map((a) => [a.device, a.model, a.answer, a.error]), [["FX4", "qwen4-35b-a3b-q4", "Cerberus, the Hydra, the Minotaur.", false], ["FX2", "", "", true]], "the questions");
const h = helpersHTML(m, rows), said = (x) => x.replace(/<[^>]*>/g, "");
check(h.includes("<b>Helpers</b>") && said(h).includes("3 jobs and 2 questions on FX2, FX1, FX4"), "its head says how many and where: " + said(h).slice(0, 300));
check(h.includes("3 done, 1 not done, 1 not waited for"), "and how they stand: " + h.slice(0, 400));
check((h.match(/class="helper st-/g) || []).length === 5, "a row each");
// A row says it in two lines (the user's pick, Dec 21 2026): the computer's icon, who and with which model, what it
// does; on the right how it goes and the one fact that says most. The rest shows when it's opened.
const rowOf = (html, key) => { const i = html.indexOf(`data-helper="${key}"`), r = html.slice(i, html.indexOf("</details>", i)), j = r.indexOf("</summary>"); return { top: r.slice(0, j), more: r.slice(j) }; };
{
  const t = rowOf(h, "job:terrain"), c = rowOf(h, "job:critic"), q = rowOf(h, "ask:0"), bad = rowOf(h, "ask:1");
  check(t.top.includes('<b class="hl-who">FX2</b><span class="hl-model">qwen4-35b-a3b-q4</span>') && t.top.includes('<span class="hl-state">done · 4 min</span><canvas class="mk" data-icon="done"') && t.top.includes('<span class="hl-does">Write the terrain</span>'), "who, which model, how it went and what it did: " + t.top);
  check(t.top.includes('<span class="hl-name">terrain</span> · <code>src/terrain.js</code>') && !t.top.includes("tokens"), "one that saved a file names it: " + t.top);
  check(t.more.includes('<div class="hl-facts">6,012 tokens at 50.2 a second · saved as <code>src/terrain.js</code> (240 lines)</div>'), "how much and where it went, when opened: " + t.more.slice(0, 300));
  check(c.top.includes('<span class="hl-name">critic</span> · 3,100 tokens</span>'), "one that only answered, how much it wrote: " + c.top);
  check(q.top.includes("FX4") && q.top.includes("Name three Greek monsters") && !q.top.includes("hl-fact") && bad.top.includes("no answer"), "a question has no name and no fact: " + q.top);
  check((h.match(/<svg class="chi hl-dev"/g) || []).length === 5, "each with its computer's icon");
}
{
  const t = helpersHTML(reply([{ name: "job_results", args: {}, result: "0 of 2 jobs are over.\n- slow: qwen4 on FX2 is working on it (3 min so far, thinking low, 4.7 tokens a second)\n- lean: done by qwen4 on FX1 in 2 min (900 tokens at 50.0 a second, thinking off)" }], { status: "pending" }));
  check(t.includes("4.7 tokens a second") && t.includes("thinking low") && t.includes("thinking off"), "a job's thinking, and how fast one at work writes: " + t.slice(0, 600));
}
{
  const t = helpersHTML(reply([{ name: "job_results", args: {}, result: "0 of 1 job is over.\n- critic: qwen4 on FX1 is working on it (12 min so far, thinking high); on the way, its thinking filled the room it had (11 min); it's answering from that thinking now" }], { status: "pending" }));
  check(t.includes("working · 12 min") && t.includes("its thinking filled the room it had (11 min)"), "what became of a job on the way: " + t.slice(0, 700));
}
check(h.includes("What it gave back") && h.includes("1. The fog hides the temple."), "what a critic gave back, to open");
check(!h.includes("<script") && helpersHTML(reply([{ name: "start_jobs", args: { jobs: [{ name: "<img src=x onerror=alert(1)>", task: "<script>" }] }, result: "1 job is started. Each computer does one at a time:\n- <img src=x onerror=alert(1)>: FX2 is working on it (0 s so far)" }])).replace(/&lt;img/g, "").indexOf("<img") < 0, "names and jobs escaped");

// What a row's right side says of one at work, one cut off and one no computer has yet.
{
  const t = helpersHTML(reply([{ name: "start_jobs", args: { jobs: [{ name: "late", task: "" }, { name: "sky", task: "Paint it", computer: "FX4", model: "qwen4" }] }, result: "2 jobs are started. Each computer does one at a time:\n- late: waiting for a free computer\n- sky: waiting for FX4" },
    { name: "job_results", args: {}, result: "0 of 3 jobs are over.\n- slow: qwen4 on FX2 is working on it (3 min so far, 4.7 tokens a second)\n- long: done by qwen4 on FX1 in 2 min (900 tokens at 50.0 a second), saved as `a.js` (9 lines), cut off at its length limit" }], { status: "pending" }));
  check(rowOf(t, "job:slow").top.includes("4.7 tokens a second"), "how fast one at work writes: " + rowOf(t, "job:slow").top);
  check(rowOf(t, "job:long").top.includes("</span> · cut off</span>"), "one cut off says so before its file: " + rowOf(t, "job:long").top);
  check(rowOf(t, "job:late").top.includes('<b class="hl-who">Any computer</b>') && rowOf(t, "job:late").top.includes('<span class="hl-does">late</span>') && rowOf(t, "job:late").top.includes(chi("hourglass-small", "hl-dev")), "one any computer may take: " + rowOf(t, "job:late").top);
  check(rowOf(t, "job:sky").top.includes('<b class="hl-who">For FX4</b><span class="hl-model">qwen4</span>'), "one kept for a computer: " + rowOf(t, "job:sky").top);
}

// What a job is, in a line, from the task a model wrote.
same([
  jobDoes("You are writing ONE complete HTML page, `lore.html`, for the site. Three parts.", "lore"), jobDoes("\n\n**You're** a harsh critic of games: say what's wrong!\nMore.", "c"),
  jobDoes("Fix fig. 3 of the page so it fits. Then stop.", "f"), jobDoes("# Terrain", "t"), jobDoes("  ", "sky"), jobDoes("write v0.170.0 of the page", "v")],
["Writing ONE complete HTML page, lore.html, for the site", "A harsh critic of games: say what's wrong!", "Fix fig. 3 of the page so it fits", "Terrain", "sky", "Write v0.170.0 of the page"], "its first sentence, said of the helper");
check(jobDoes("a".repeat(900), "x").length === 300, "no longer than a line needs");

// A computer's icon says what kind it is, and a model on two joined by cable names both.
{
  const pcOf = (name, laptop) => ({ info: { gpus: [{ name, vram_gb: 16 }], laptop } });
  same([deviceIcon(pcOf("32-core GPU", true)), deviceIcon(pcOf("80-core GPU")), deviceIcon(pcOf("NVIDIA GeForce RTX 3080 Ti Laptop GPU")), deviceIcon(pcOf("NVIDIA GeForce GTX 1070 Mobile")), deviceIcon(pcOf("AMD Radeon RX 7900 XTX")), deviceIcon({}), deviceIcon(undefined)],
    ["laptop", "computer", "laptop", "laptop", "computer", "computer", "computer"], "a laptop, a desktop, an older Chimera's laptop by its card, and one that doesn't say");
  const fx2 = S.network.devices.find((d) => d.name === "FX2"), was = { ...fx2 };
  Object.assign(fx2, { info: { laptop: true }, pairs: [{ role: "host", peer_name: "FX1", engine: "qwen4-35b-q8", model: "Qwen4 35B Q8_0" }] });
  const t = helpersHTML(reply([{ name: "job_results", args: {}, result: "0 of 2 jobs are over.\n- light: qwen4-35b-q8 on FX2 is working on it (5 min so far)\n- mist: hf.co/someone/tiny:2b on FX2 is working on it (5 min so far)" }], { status: "pending" }));
  check(rowOf(t, "job:light").top.includes('<b class="hl-who">FX1 + FX2</b><span class="hl-model">Qwen4 35B Q8_0, joined by cable</span>') && rowOf(t, "job:light").top.includes(chi("laptop", "hl-dev")), "two joined by cable, by their names: " + rowOf(t, "job:light").top);
  check(rowOf(t, "job:mist").top.includes('<b class="hl-who">FX2</b><span class="hl-model">tiny:2b</span>'), "its own small model is its own: " + rowOf(t, "job:mist").top);
  delete fx2.info; delete fx2.pairs; Object.assign(fx2, was);
}

// What walking through a job's page came to shows with its row.
{
  const walked = "1 of 1 job is over.\n- world: done by qwen4 on FX1 in 3 min (4,100 tokens at 44.0 a second), saved as `world.html` (210 lines); 2 things fixed in it on the way\n  Chimera walked through it as check_site does, and FX1 fixed 2 things. Still wrong with it, yours to fix:\n  - pressing the button \u201cGo\u201d breaks\n  It said beside the file:\n```\nThe map is an SVG.\n```\nThe files are in the chat's folder.";
  const r = reply([{ name: "start_jobs", args: { jobs: [{ name: "world", task: "Write world.html", save_as: "world.html" }] }, result: "1 job is started. Each computer does one at a time:\n- world: FX1 is working on it (0 s so far), to be saved as `world.html`" }, { name: "job_results", args: {}, result: walked }]);
  const j = helperRows(r).jobs[0], t = helpersHTML(r);
  same([j.answer, j.walk], ["The map is an SVG.", "Chimera walked through it as check_site does, and FX1 fixed 2 things. Still wrong with it, yours to fix:\n- pressing the button \u201cGo\u201d breaks"], "what walking through its page came to, apart from its words");
  check(t.includes("Its page, walked through") && t.includes('<pre class="hl-walk">Chimera walked through it') && t.includes("2 things fixed in it on the way"), "and its row says both");
}

// While it works the live line moves a job on; a job its rounds already call over stays so.
const live = reply([{ name: "start_jobs", args: { jobs: [{ name: "terrain", task: "t" }, { name: "hud", task: "h" }] }, result: "2 jobs are started. Each computer does one at a time:\n- terrain: FX2 is working on it (0 s so far)\n- hud: waiting for a free computer" }],
  { status: "pending", _jobs: "Your other computers: terrain ✓ · hud on FX1 · late waiting" });
// check_site hands the pages' words to a reader on another computer (proofread.go): a row like any job's,
// which job_results ends; the faults it lists in the same answer aren't jobs.
{
  const site = { name: "check_site", args: {}, result: "Walked through 2 pages as a visitor would.\n1 thing to fix, the worst first:\n1. `a.html`: `p` is hard to read\nAnother computer's model reads the pages' words through meanwhile:\n- proofread: qwen4 on FX1 is working on it (0 s so far, thinking low)\nGo on with the rest." };
  const found = { name: "job_results", args: {}, result: "1 of 1 job is over.\n- proofread: done by qwen4 on FX1 in 4 min (14,223 tokens at 58.4 a second, thinking low)\n```\nWhat doesn't agree, the surest first.\n1. `a.html` says \u201cnine\u201d, but `b.html` says \u201csix\u201d: Which?\n```\nOther models wrote these." };
  const going = helperRows({ role: "assistant", status: "pending", rounds: [{ calls: [site] }] }).jobs, over = helperRows({ role: "assistant", status: "done", rounds: [{ calls: [site] }, { calls: [found] }, { calls: [{ ...site, result: site.result.replace("0 s so far", "9 min so far") }] }] });
  same(going.map((j) => [j.name, j.state, j.device, j.task]), [["proofread", "running", "FX1", "Reading the pages' words through for what doesn't agree."]], "a reader at work");
  same(over.jobs.map((j) => [j.name, j.state, j.think, j.answer.split("\n").length]), [["proofread", "done", "low", 2]], "a reader that's done stays so");
  check(helpersHTML({ role: "assistant", status: "done", rounds: [{ calls: [site] }, { calls: [found] }] }).includes("words through for what doesn"), "what a reader does, in its row");
  // check_page hands a game's code over the same way (code_read.go).
  const page = { name: "check_page", args: { path: "index.html" }, result: "Checked `index.html` for 2 s\nAnother computer's model reads its code through meanwhile\n- code-read: qwen4 on FX4 is working on it (0 s so far, thinking low)\nGo on with the rest." };
  const code = helperRows({ role: "assistant", status: "done", rounds: [{ calls: [page] }, { calls: [{ name: "job_results", args: {}, result: "1 of 1 job is over.\n- code-read: done by qwen4 on FX4 in 9 min (14,223 tokens at 25 a second, thinking low)\n```\nWhat breaks it, the worst first.\n1. line 3 of `index.html`\n```" }] }] }).jobs;
  same(code.map((j) => [j.name, j.state, j.device, j.task]), [["code-read", "done", "FX4", "Reading the page's code through for what breaks it."]], "a code reader that's done");
  // What it found comes with whatever was called next (engineJobs.back), which then has its computer's color.
  const next = { name: "edit_file", args: { path: "index.html" }, result: "Changed `index.html`.\n- a line of its own\n\nMeanwhile, back from the other computers:\n- code-read: done by qwen4 on FX4 in 9 min (14,223 tokens at 25 a second, thinking low)\n```\nWhat breaks it, the worst first.\n1. line 3 of `index.html`\n```\n- critic: done by qwen4 on FX1 in 2 min (900 tokens)\njob_results gives what it gave back." };
  const came = helperRows({ role: "assistant", status: "done", rounds: [{ calls: [page] }, { calls: [next] }] }).jobs;
  same(came.map((j) => [j.name, j.state, j.device, j.task, (j.answer || "").split("\n").length]), [["code-read", "done", "FX4", "Reading the page's code through for what breaks it.", 2], ["critic", "done", "FX1", "", 1]], "finds that came with another tool's result");
  same(splitBack(next.result)[0], "Changed `index.html`.\n- a line of its own", "its own result");
  check(callHues(next).length === 2 && !callHues({ ...next, result: splitBack(next.result)[0] }).length, "the colors of those it brought back");
  const asks = helperRows({ role: "assistant", status: "done", rounds: [{ calls: [{ name: "ask_computer", args: { task: "Name it" }, result: "The answer from qwen4 on FX2 (12 tokens):\nNine Lamps" + splitBack(next.result)[1] }] }] });
  same([asks.jobs.length, asks.asks[0].answer], [2, "Nine Lamps"], "a question's answer without them");
  const none = { name: "ask_computer", args: { task: "Name it" }, error: true, shown: "Asked for a tool this chat doesn't have: ask_computer", result: "There's no ask_computer in this chat: it couldn't work here when the chat began." };
  same([helperRows({ role: "assistant", status: "done", rounds: [{ calls: [none] }] }).asks[0].device, callHues(none)], ["another computer", []], "a tool the chat hasn't got isn't a computer's name");
  same(helperRows({ role: "assistant", status: "pending", _jobs: "Your other computers: proofread on FX1", rounds: [] }).jobs.map((j) => [j.name, j.task]), [["proofread", "Reading the pages' words through for what doesn't agree."]], "a reader no round has yet");
}
same(helperRows(live).jobs.map((j) => [j.name, j.state, j.device]), [["terrain", "done", "FX2"], ["hud", "running", "FX1"], ["late", "waiting", ""]], "the live line, a job it names that no round has yet included");
same(helperRows({ ...live, status: "done" }).jobs.map((j) => j.state), ["ended", "ended"], "a finished reply goes by its rounds alone, and what they left working wasn't waited for");
check(helpersHTML({ ...live, status: "done" }).includes("2 not waited for") && helpersHTML({ ...live, status: "done" }).includes("still working when the reply ended"), "and says so");
check(helpersHTML({ ...live, status: "done" }).includes("still waiting when the reply ended"), "one no computer had taken was still waiting, not working");
same(helperRows({ role: "assistant", rounds: [{ calls: [{ name: "read_file", args: {}, result: "x" }] }] }), { jobs: [], asks: [], makers: [], facts: [] }, "a reply that handed nothing over");

// While the reply is written each row has its computer's mark, which turns into what it does right now (helper_now.go's
// words for it, drawn by marks.js); after, a still one of how it ended.
const shows = (t, key) => { const top = rowOf(t, key).top, m = top.match(/<canvas class="mk" data-mk="([^"]*)" data-doing="([a-z]*)" data-at="([a-z]*)"/), i = top.match(/<canvas class="mk" data-icon="([a-z]+)"/); return m ? [m[1], m[2] || m[3] || "at rest"].join(" ") : i ? `still: ${i[1]}` : "nothing"; };
const says = (t, key) => rowOf(t, key).top.match(/<span class="hl-state">([^<]*)</)[1];
{
  // Its page being walked through and fixed reads and draws as such.
  for (const [doing, words] of [["checking", "being checked"], ["fixing", "fixing"], ["searching", "looking things up"], ["trying", "trying it out"], ["drawing", "drawing"]]) {
    const t = helpersHTML({ ...live, _jobs: "Your other computers: terrain on FX2 · hud on FX1", _doing: { terrain: doing } });
    check(shows(t, "job:terrain") === `job:terrain ${doing}` && says(t, "job:terrain").startsWith(words), `${doing}: ${shows(t, "job:terrain")}, ${says(t, "job:terrain")}`);
  }
  const now = { ...live, _jobs: "Your other computers: terrain on FX2 · hud on FX1 · late waiting", _doing: { terrain: "writing", hud: "thinking" } }, t = helpersHTML(now);
  same(["job:terrain", "job:hud", "job:late"].map((k) => shows(t, k)), ["job:terrain writing", "job:hud thinking", "job:late at rest"], "what each does, in its mark");
  check(says(t, "job:terrain").startsWith("writing") && says(t, "job:hud").startsWith("thinking") && says(t, "job:late") === "waiting", "and in words: " + says(t, "job:terrain") + ", " + says(t, "job:hud"));
  same(shows(helpersHTML({ ...now, _doing: { terrain: "reading" } }), "job:hud"), "job:hud reading", "one that hasn't said yet is reading its job");
  const over = helpersHTML({ ...now, _jobs: "Your other computers: terrain \u2713 · hud \u2717 · late waiting", _doing: {} });
  same(["job:terrain", "job:hud"].map((k) => shows(over, k)), ["job:terrain done", "job:hud failed"], "done and not done, while the reply goes on");
  const after = helpersHTML({ ...now, status: "done" });
  check(!after.includes("data-mk=") && !says(after, "job:terrain").includes("writing"), "once the reply is over, still ones: " + rowOf(after, "job:terrain").top);
  same([shows(after, "job:terrain"), shows(after, "job:hud")], ["still: rest", "still: rest"], "and one that wasn't waited for stands at rest");
  const hue = (t, key) => (rowOf(t, key).top.match(/data-hue="([^"]*)"/) || [])[1];
  same([hue(t, "job:terrain"), hue(over, "job:hud"), hue(t, "job:late")], [helperHue("FX2", "qwen4-35b-a3b-q4"), "#dc7462", "#8f969d"], "each in its computer's colour, brick for one that failed, grey for one no computer has");
}

// A question, while it's answered: whom it went to and what they do, and that it's answered till its round says so.
{
  const m = { role: "assistant", status: "pending", _asks: [{ device: "FX1", model: "qwen4", task: "Which pass?", doing: "", over: true }, { device: "FX2", model: "tiny:2b", task: "Which light?", doing: "thinking" }] }, t = helpersHTML(m);
  same([shows(t, "ask:0"), says(t, "ask:0"), shows(t, "ask:1"), says(t, "ask:1")], ["ask:0 done", "answered", "ask:1 thinking", "thinking"], "two questions, one answered");
  check(t.includes("2 questions on ") && t.includes("1 done, 1 working"), "counted: " + t.slice(0, 500));
  same(helperRows({ ...m, status: "done" }).asks, [], "a finished reply's are in its rounds");
  // Several go at the same time (Dec 31 2026): each event says which one it's about, and what's over stays where it stands.
  let asks;
  for (const ev of [{ id: 1, on: "Attic", model: "qwen4", task: "The rules", doing: "reading" }, { id: 2, on: "Loft", model: "qwen4", task: "The story", doing: "reading" }, { id: 1, on: "Attic", model: "qwen4", task: "The rules", doing: "writing" },
    { id: 3, over: true }, { id: 2, over: true }, null, { id: 4, on: "Tower", model: "tiny:2b", task: "The names", doing: "thinking" }, { id: 1, on: "Tower", model: "qwen4", task: "The rules", doing: "reading" }]) asks = withAsking(asks, ev);
  const s = helpersHTML({ role: "assistant", status: "pending", _asks: asks });
  same(asks.map((a) => [a.id, a.device, a.doing, !!a.over]), [[1, "Tower", "reading", false], [2, "Loft", "", true], [4, "Tower", "thinking", false]], "three questions at once, one answered and one that went to another computer");
  same([0, 1, 2].map((i) => says(s, `ask:${i}`)), ["reading", "answered", "thinking"], "and their rows");
}

// The other computers at a game's pictures and models: a row each, with what it does and has made, kept after.
{
  const makers = [{ on: "FX4", doing: "modeling", what: "3D shape of lantern", made: ["Picture of lantern", "Picture of boat"], secs: 80 }, { on: "FX2", made: ["Drawing of statue"], secs: 40 }, { on: "FX1", made: ["3D shape of <b>"], secs: 200, over: true }];
  const t = helpersHTML({ role: "assistant", status: "pending", makers });
  same(["maker:FX4", "maker:FX2", "maker:FX1"].map((k) => [shows(t, k), says(t, k)]), [["maker:FX4 modeling", "making 3D"], ["maker:FX2 at rest", "waiting"], ["maker:FX1 done", "done · 3 min 20 s"]], "at work, waiting for its next one, and done");
  check(rowOf(t, "maker:FX4").top.includes('<span class="hl-does">3D shape of lantern</span>') && rowOf(t, "maker:FX4").top.includes("2 made") && rowOf(t, "maker:FX4").more.includes("Picture of lantern and Picture of boat"), "what it makes, how many it has made and which: " + rowOf(t, "maker:FX4").top);
  check(t.includes("pictures and models on ") && !t.includes("game"), "what the panel's about: " + t.slice(0, 400));
  check(t.includes("4 made, 1 working"), "counted: " + t.slice(0, 700));
  check(t.slice(t.indexOf('data-helper="maker:FX4"')).split(">")[0].includes(`--h:${mixHue(helperHue("FX4", ""), 0)};`), "in its computer's color");
  check(!t.includes("<b>\"") && rowOf(t, "maker:FX1").top.includes("3D shape of &lt;b&gt;"), "names escaped: " + rowOf(t, "maker:FX1").top);
  const after = helpersHTML({ role: "assistant", status: "", makers });
  same([shows(after, "maker:FX4"), says(after, "maker:FX4"), rowOf(after, "maker:FX4").top.includes("Picture of lantern and Picture of boat")], ["still: done", "done · 1 min 20 s", true], "a finished reply says who made what");
  // What one couldn't make is said on its row, with why (Dec 22 2026: FX1 failed twice and only said it waited).
  const some = [{ on: "FX1", not: ["Picture of key", "3D shape of key"], why: "FX1: There's only 5 GB <free>.", secs: 95 }, { on: "FX2", made: ["3D shape of lantern"], not: ["3D shape of boat"], why: "out of memory", secs: 60, over: true }];
  const now = helpersHTML({ role: "assistant", status: "pending", makers: some });
  same([shows(now, "maker:FX1"), says(now, "maker:FX1"), shows(now, "maker:FX2")], ["maker:FX1 at rest", "waiting", "maker:FX2 done"], "it may still make the next one");
  check(rowOf(now, "maker:FX1").top.includes("2 failed") && rowOf(now, "maker:FX1").more.includes("Couldn&#39;t make: Picture of key and 3D shape of key") && rowOf(now, "maker:FX1").more.includes("only 5 GB &lt;free&gt;"), "how many, which and why: " + rowOf(now, "maker:FX1").top + rowOf(now, "maker:FX1").more);
  check(rowOf(now, "maker:FX2").top.includes("1 made, 1 failed") && rowOf(now, "maker:FX2").top.includes("3D shape of lantern"), "beside what it made: " + rowOf(now, "maker:FX2").top);
  const over = helpersHTML({ role: "assistant", status: "", makers: some.map((k) => ({ ...k, over: true })) });
  same([shows(over, "maker:FX1"), says(over, "maker:FX1"), rowOf(over, "maker:FX1").top.includes('<span class="hl-does">Picture of key and 3D shape of key</span>'), /class="helper st-failed" data-helper="maker:FX1"/.test(over)], ["still: failed", "not done · 1 min 35 s", true, true], "one that made nothing at all wasn't done: " + rowOf(over, "maker:FX1").top);
}

// What other computers look up for a page while it's written (hydra_facts_reply.go): a row for each list, with who is at it, how far it is, a clock
// while it's going, and the way to all of it.
{
  const now = Date.now(), list = (more) => ({ id: "parks", title: "parks", chat: "c9", state: "working", by: ["Desk", "Attic"], says: "looking things up", began: now - 95e3, files: { "facts.js": "ab" }, ...more });
  const state = (h, key) => rowOf(h, key).top.match(/<span class="hl-state"[^>]*>([^<]*)</)[1]; // with a clock or without
  const t = (pieces, status = "pending", more = {}) => helpersHTML({ role: "assistant", status, orchestra: { web: true, pieces }, ...more });
  let h = t([list(), list({ id: "reserves", title: "reserves", chat: "c10", state: "waiting", by: [], says: "its turn comes after the other list" })]);
  let a = rowOf(h, "facts:parks"), b = rowOf(h, "facts:reserves");
  same([shows(h, "facts:parks"), state(h, "facts:parks"), shows(h, "facts:reserves"), state(h, "facts:reserves")], ["facts:parks searching", "looking things up · 1 min", "facts:reserves at rest", "waiting"], "one at work, with its clock, and one that waits");
  check(a.top.includes('<b class="hl-who">Desk and Attic</b>') && a.top.includes('<span class="hl-does">Facts about the parks</span>') && !a.top.includes("hl-fact") && a.top.includes(`data-began="${now - 95e3}"`), "who is at it, and what it is: " + a.top);
  check(b.top.includes('<b class="hl-who">Any computer</b>') && b.top.includes('<span class="hl-fact">its turn comes after the other list</span>') && b.top.includes(chi("hourglass-small", "hl-dev")), "nobody yet: " + b.top);
  check(a.more.includes("In <code>facts.js</code>, beside the page") && a.more.includes('<button type="button" class="link small" data-lr-run="c9">Open all of it, with the words each value was taken from</button>') && b.more.includes('data-lr-run="c10"'), "and where all of it is: " + a.more);
  check(said(h).includes("2 lists of facts on Desk, Attic · 1 working, 1 waiting"), "the panel's head: " + said(h).slice(0, 200));
  check(h.slice(h.indexOf('data-helper="facts:parks"')).split(">")[0].includes(`--h:${mixHue(helperHue("Desk", ""), 0)};`), "in the color of the one that did most");
  check(["Desk", "Attic"].every((d) => h.slice(0, h.indexOf("data-helper=")).includes(`<span class="hl-who" style="--h:${mixHue(helperHue(d, ""), 0)};`)) && helperHue("Desk", "") !== helperHue("Attic", ""), "and each computer in its own in the head: " + h.slice(0, 500));
  h = t([list({ says: "9 rows so far" })]);
  check(rowOf(h, "facts:parks").top.includes('<span class="hl-fact">9 rows so far</span>') && state(h, "facts:parks") === "looking things up · 1 min", "how far it is: " + rowOf(h, "facts:parks").top);
  const over = [list({ state: "done", says: "67 of 80 values", began: 0, secs: 372 }), list({ id: "kings", title: "kings", state: "nothing", says: "no page was found for <any> of them", began: 0, secs: 60 }), list({ id: "towers", title: "towers", state: "stopped", says: "15 of 25 values, then it was stopped", began: 0, secs: 30 })];
  for (const status of ["pending", ""]) {
    h = t(over, status);
    same(["facts:parks", "facts:kings", "facts:towers"].map((k) => state(h, k)), ["done · 6 min 12 s", "nothing found · 1 min", "stopped · 30 s"], `how each ended, the reply ${status || "over"}`);
    check(rowOf(h, "facts:parks").top.includes('<span class="hl-fact">67 of 80 values</span>') && rowOf(h, "facts:towers").top.includes("15 of 25 values, then it was stopped") && !h.includes("data-began"), "and with how much: " + rowOf(h, "facts:parks").top);
    a = rowOf(h, "facts:kings");
    check(!a.top.includes("hl-fact") && a.more.includes('<div class="hl-label">Why not</div><pre class="hl-why">no page was found for &lt;any&gt; of them</pre>') && !a.more.includes("beside the page") && a.more.includes("Open all of it"), "why nothing was found: " + a.top + a.more);
    check(said(h).includes("3 lists of facts on Desk, Attic · 1 done, 1 not done, 1 stopped"), "counted: " + said(h).slice(0, 200));
  }
  // Chimera was closed while they were at it: nobody is at it any more.
  h = t([list({ says: "9 rows so far" })], "error");
  check(state(h, "facts:parks") === "stopped" && !h.includes("data-began") && rowOf(h, "facts:parks").top.includes("9 rows so far") && said(h).includes("1 stopped"), "a reply that broke off: " + rowOf(h, "facts:parks").top);
  h = t([list(), list({ id: "reserves", title: "reserves", chat: "c10", state: "waiting", by: [], says: "its turn comes after the other list" }), list({ id: "towers", title: "towers", state: "planning", says: "getting ready" })], "error");
  same(["facts:parks", "facts:reserves", "facts:towers"].map((k) => [state(h, k), rowOf(h, k).top.includes("hl-fact")]), [["stopped", false], ["stopped", false], ["stopped", false]], "and what they were at just then is over, too: " + rowOf(h, "facts:parks").top);
  // An orchestrator's pieces have no chat and no row, and a name is only words.
  same(helperRows({ role: "assistant", orchestra: { pieces: [{ id: "a", title: "a", state: "done" }] } }).facts, [], "a piece without a chat of its own");
  h = t([list({ title: "<img src=x>", by: ["<b>"], chat: '"><script>' })]);
  check(!/<img|<script|<b>"/.test(h) && h.includes("Facts about the &lt;img src=x&gt;") && h.includes('data-lr-run="&quot;&gt;&lt;script&gt;"'), "nothing of it is a tag: " + h);
  // Beside whatever else its computers did for it.
  h = t([list()], "pending", { rounds: [{ calls: [{ name: "start_jobs", args: { jobs: [{ name: "sky", task: "Paint the sky" }] }, result: "1 job is started. Each computer does one at a time:\n- sky: Loft is working on it (0 s so far)" }] }] });
  check(said(h).includes("1 job and 1 list of facts on Loft, Desk, Attic · 2 working") && h.indexOf("facts:parks") < h.indexOf("job:sky"), "beside a job: " + said(h).slice(0, 200));
}

// Colors (the user's ask, Dec 21 2026): the context grid's but the skills' and the tool calls', one a computer, another
// for a second model on it, and the grid's blue for what this computer does.
const grid = [...app.slice(app.indexOf("const CTX_PARTS = ["), app.indexOf("];", app.indexOf("const CTX_PARTS = ["))).matchAll(/\["(\w+)", "[^"]*", "(#[0-9a-f]{6})"\]/g)].map((x) => [x[1], x[2]]);
const part = Object.fromEntries(grid), theirs = [part.skills, part.calls];
check(grid.length > 10 && [HERE_HUE, ...HELPER_HUES].every((x) => grid.some((g) => g[1] === x)) && !HELPER_HUES.some((x) => theirs.includes(x)), "the grid's colors, without the skills' and the tool calls': " + HELPER_HUES);
check(fs.readFileSync(path.join(__dirname, "..", "web", "app.css"), "utf8").includes(`--skill: ${part.skills};`), "a skill's sign has the color of its squares: " + part.skills);
check(HERE_HUE === part.thinking && !HELPER_HUES.includes(HERE_HUE) && !HELPER_HUES.includes(part.mine) && new Set(HELPER_HUES).size === HELPER_HUES.length, "this computer's blue is its own");
const [fx1, fx2, fx4] = HELPER_HUES;
{
  chat.current = "c2"; // FX4 first here: every computer keeps its color all the same
  same([helperHue("FX4", "qwen4"), helperHue("FX1", "qwen4"), helperHue("fx2", ""), helperHue("FX4", "qwen4"), helperHue("FX4", "")], [fx4, fx1, fx2, fx4, fx4], "a color a computer, by the order of their names");
  const second = helperHue("FX4", "qwen3.8-flash-next"), third = helperHue("FX4", "mistral");
  check(new Set([fx1, fx2, fx4, second, third]).size === 5 && helperHue("FX4", "qwen3.8-flash-next") === second, "a second model on a computer has its own: " + [second, third]);
  const gone = helperHue("Old PC", "qwen4");
  check(![fx1, fx2, fx4, second, third].includes(gone) && HELPER_HUES.includes(gone), "a computer that has left the network takes the next free one: " + gone);
  check(HELPER_HUES.includes(helperHue("Another", "x")), "more helpers than colors: one again");
  same(helperHue("", "qwen4"), "", "no computer yet, no color");
  chat.current = "c3";
  same(helperHue("FX4", "qwen3.8-flash-next"), fx4, "another chat starts anew");
  const net = S.network; S.network = null; chat.current = "c4";
  same([helperHue("FX4", "a"), helperHue("FX1", "b")], [HELPER_HUES[0], HELPER_HUES[1]], "out of a network they go as they come");
  // A computer that joins later takes the next color, whatever its name; the others keep theirs (Dec 22 2026: FX0
  // joined, and FX1 took FX2's color, FX2 FX4's). The host's zone changes with the season: it's the moments that count.
  const at = { FX1: "2026-10-24T03:49:08.369251-05:00", FX2: "2026-12-01T02:57:42-06:00", FX4: "2026-12-02T12:06:03.096104-06:00" };
  S.network = { ...net, devices: [{ id: "z", name: "FX0", joined: "2026-12-22T03:06:30.068543-06:00" }, ...net.devices.map((d) => ({ ...d, joined: at[d.name] || "2026-10-23T22:44:13-05:00" }))] }; chat.current = "c5";
  same(["FX0", "FX1", "FX2", "FX4"].map((n) => helperHue(n, "qwen4")), [HELPER_HUES[3], fx1, fx2, fx4], "one that joins later leaves the others' colors alone");
  S.network = net; chat.current = "c1";
}
const rgb = (hex) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16)).join(", ");
{
  const row = (name) => h.slice(h.indexOf(`data-helper="job:${name}"`)).split(">")[0];
  check(row("terrain").includes(`--h:${rgb(fx2)};`) && row("critic").includes(`--h:${rgb(fx1)};`) && row("hud").includes(`--h:${rgb(fx1)};`), "each row in its computer's: " + row("terrain"));
  check(h.includes(`style="--h:${rgb(fx4)};`) && !h.includes("92, 214, 140"), "a question in its computer's, and nothing green by itself");
  const calls = m.rounds[0].calls;
  same(callHues(calls[0]), [fx2, fx1], "a call that gave jobs out has the colors of those it gave them to");
  same(callHues(calls[2]), [fx2, fx1], "one that had answers back, of those that answered");
  same(callHues(calls[3]), [fx4], "a question, of the one asked");
  same(callHues({ name: "start_jobs", args: { jobs: [] }, result: "Computers that can take jobs now:\n- FX2: qwen4 (35B)" }), [], "a look at who can take jobs, no one's but this computer's");
  same(callHues({ name: "job_results", args: {}, result: "0 of 1 job is over.\n- hud: qwen4 on FX1 is working on it (1 min so far)" }), [], "a wait that brought nothing, neither");
  same(callHues({ name: "job_results", args: {}, result: "2 of 2 jobs are over.\n- hud: done by qwen4-35b-a3b-iq3 on FX1 in 45 s (you've had its answer; ask for it by name to have it again)\n- sky: done by Qwen4-35b-a3b-q4:latest on FX2 in 1 min\n```\nThe sky.\n```" }), [fx2], "an answer it already had isn't this call's");
  const f = hueFrame([fx1, fx2]);
  check(f.includes(`--hl-edge:linear-gradient(90deg, rgba(${rgb(fx1)}, 0.6), rgba(${rgb(fx2)}, 0.6))`), "a frame about two of them runs from one to the other: " + f);
  const l = jobsLineHTML(live);
  check(l.startsWith("Your other computers: <span") && l.includes(`--h:${rgb(fx2)};`) && l.includes(`>terrain ${chi("check")}<span class="vh">done</span></span>`) && l.includes(">hud on FX1</span>") && l.endsWith("late waiting"), "the live line, each job in its helper's color: " + l);
}

console.log(`${checks - fails} of ${checks} checks passed`);
if (fails) process.exit(1);
