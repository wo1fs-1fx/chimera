// Run by web_helpers_test.go with Node. The Helpers panel (helperRows and helpersHTML in
// web/app.js): what an engine's reply handed to the person's other computers, read from its
// saved rounds (start_jobs, job_results, ask_computer) and from the live "jobs" line; and the
// colors its helpers go by (helperHue).
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const line = (start) => app.split("\n").find((l) => l.startsWith(start));
const pre = [line("const esc = "), line("const plural = "), line("const fmtNum = ")];
const from = app.indexOf("// The Helpers panel (Dec 21 2026"), to = app.indexOf("// End of the Helpers panel.");
const tl = app.indexOf("function toolLineHTML(s) {"), tlEnd = app.indexOf("\n}\n", tl) + 3;
const fd = app.indexOf("function fmtDur(s) {"), fdEnd = app.indexOf("\n}\n", fd) + 3;
if (pre.some((l) => !l) || from < 0 || to < from || tl < 0 || fd < 0) throw new Error("app.js has moved: the Helpers panel's parts aren't where this check looks");
const pc = (name, id = name) => ({ id, name });
const S = { device: pc("FX3"), network: { devices: [pc("FX4"), pc("FX3"), pc("FX1"), pc("FX2")] } }, chat = { current: "c1" };
const { helperRows, helpersHTML, jobLine, liveJobs, jobResultLines, helperHue, callHues, hueFrame, jobsLineHTML, HELPER_HUES, HERE_HUE } = new Function("S", "chat", pre.join("\n") + "\n" + app.slice(tl, tlEnd) + app.slice(fd, fdEnd) + app.slice(from, to)
  + "\nreturn { helperRows, helpersHTML, jobLine, liveJobs, jobResultLines, helperHue, callHues, hueFrame, jobsLineHTML, HELPER_HUES, HERE_HUE };")(S, chat);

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
same(jobLine("sky: not done: FX4 answered with nothing"), { name: "sky", state: "failed", why: "FX4 answered with nothing" }, "a job not done");
same(jobLine("sky: waiting for a free computer to try again (FX4 answered with nothing)").state, "waiting", "a job waiting");
same(jobLine("Something else entirely"), null, "a line that isn't a job's");

// The live line under a reply (engineJobs.movedLocked).
same([...liveJobs("Your other computers: terrain ✓ · hud on FX1 · sky waiting · old one ✗")], [["terrain", { state: "done" }], ["hud", { state: "running", device: "FX1" }], ["sky", { state: "waiting" }], ["old one", { state: "failed" }]], "the live line");
same([...liveJobs("")], [], "no line");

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
check(h.includes("qwen4-35b-a3b-q4 on FX2") && h.includes("6,012 tokens at 50.2 a second") && h.includes("saved as <code>src/terrain.js</code> (240 lines)"), "who did it, how much and where it went");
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

// While it works the live line moves a job on; a job its rounds already call over stays so.
const live = reply([{ name: "start_jobs", args: { jobs: [{ name: "terrain", task: "t" }, { name: "hud", task: "h" }] }, result: "2 jobs are started. Each computer does one at a time:\n- terrain: FX2 is working on it (0 s so far)\n- hud: waiting for a free computer" }],
  { status: "pending", _jobs: "Your other computers: terrain ✓ · hud on FX1 · late waiting" });
same(helperRows(live).jobs.map((j) => [j.name, j.state, j.device]), [["terrain", "done", "FX2"], ["hud", "running", "FX1"], ["late", "waiting", ""]], "the live line, a job it names that no round has yet included");
same(helperRows({ ...live, status: "done" }).jobs.map((j) => j.state), ["ended", "ended"], "a finished reply goes by its rounds alone, and what they left working wasn't waited for");
check(helpersHTML({ ...live, status: "done" }).includes("2 not waited for") && helpersHTML({ ...live, status: "done" }).includes("still working when the reply ended"), "and says so");
same(helperRows({ role: "assistant", rounds: [{ calls: [{ name: "read_file", args: {}, result: "x" }] }] }), { jobs: [], asks: [] }, "a reply that handed nothing over");

// Colors (the user's ask, Dec 21 2026): the context grid's but its pinks, one a computer, another
// for a second model on it, and the grid's blue for what this computer does.
const grid = [...app.slice(app.indexOf("const CTX_PARTS = ["), app.indexOf("];", app.indexOf("const CTX_PARTS = ["))).matchAll(/\["(\w+)", "[^"]*", "(#[0-9a-f]{6})"\]/g)].map((x) => [x[1], x[2]]);
const part = Object.fromEntries(grid), pinks = [part.skills, part.calls];
check(grid.length > 10 && [HERE_HUE, ...HELPER_HUES].every((x) => grid.some((g) => g[1] === x)) && !HELPER_HUES.some((x) => pinks.includes(x)), "the grid's colors, without its pinks: " + HELPER_HUES);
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
  check(l.startsWith("Your other computers: <span") && l.includes(`--h:${rgb(fx2)};`) && l.includes(">terrain ✓</span>") && l.includes(">hud on FX1</span>") && l.endsWith("late waiting"), "the live line, each job in its helper's color: " + l);
}

console.log(`${checks - fails} of ${checks} checks passed`);
if (fails) process.exit(1);
