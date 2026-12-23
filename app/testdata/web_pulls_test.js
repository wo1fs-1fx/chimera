// Runs the page's part on models being downloaded (web/app.js) with stand-ins for the page around it.
const fs = require("fs"), path = require("path"), vm = require("vm");
const app = fs.readFileSync(path.join(__dirname, "../web/app.js"), "utf8");
const part = app.slice(app.indexOf("// ---------- downloads ----------"), app.indexOf("// ---------- models tab ----------"));
let n = 0, bad = 0;
const check = (what, got, want) => {
  n++;
  if (JSON.stringify(got) === JSON.stringify(want)) return;
  bad++;
  console.log(`FAIL ${what}\n  got  ${JSON.stringify(got)}\n  want ${JSON.stringify(want)}`);
};
const page = (state = {}) => {
  let clock = 1000;
  const box = {
    S: { ollama: { status: "running" }, pulls: {}, ...state }, toasts: [], sent: [], drawn: 0, name: { value: "" }, answer: () => Promise.resolve({ ok: true }),
    toast: (words, err) => box.toasts.push((err ? "! " : "") + words),
    api: (how, to, what) => { box.sent.push([to, what.model]); return box.answer(); },
    ollamaReady: () => box.S.ollama.status === "running", ollamaWords: () => "", esc: (s) => String(s).replace(/"/g, "&quot;"), chi: (x) => `<i>${x}</i>`,
    normModel: (s) => { s = s.trim().toLowerCase(); return s && !s.includes(":") ? s + ":latest" : s; }, fmtGB: (b) => `${(b / 1e9).toFixed(1)} GB`,
    $: () => box.name, $$: () => [], performance: { now: () => clock }, later: (ms) => { clock += ms; }, console,
  };
  box.render = () => { box.drawn++; vm.runInContext("readPulls()", box); };
  vm.createContext(box);
  vm.runInContext(part + "\nvar the = { dl, queuePull, stopPull, readPulls, downloadButton };", box);
  return box;
};
const text = (p, k) => (p.the.dl.progress[k] || {}).text;
(async () => {
  // Asked for here: it waits, then counts, then it's done.
  let p = page();
  p.name.value = "Tiny:1b ";
  p.the.queuePull(" tiny:1b ");
  check("asked for", [p.sent, text(p, "tiny:1b")], [[["/api/ollama/pull", "tiny:1b"]], "Waiting…"]);
  p.the.queuePull("TINY:1b");
  check("asked for once", p.sent.length, 1);
  p.S.pulls = { now: [{ id: 5, model: "tiny:1b", status: "pulling manifest" }, { id: 6, model: "other", waiting: true }] };
  p.render();
  check("both show", [text(p, "tiny:1b"), text(p, "other:latest")], ["pulling manifest", "Waiting…"]);
  p.S.pulls = { now: [{ id: 5, model: "tiny:1b", done: 1.2e9, total: 4e9 }, { id: 6, model: "other", waiting: true }] };
  p.render();
  check("its figure", p.the.dl.progress["tiny:1b"], { pct: 30, text: "30% of 4.0 GB" });
  check("a button with a stop", /data-dl="tiny:1b".*data-pull-stop="tiny:1b"/.test(p.the.downloadButton("tiny:1b")), true);
  p.S.pulls = { now: [{ id: 6, model: "other" }], ended: [{ id: 5, model: "tiny:1b" }] };
  p.render(); p.render();
  check("done, said once", [p.toasts, text(p, "tiny:1b"), text(p, "other:latest"), p.name.value], [["Downloaded tiny:1b"], undefined, "Starting…", ""]);
  check("its button is back", /data-pull="tiny:1b"/.test(p.the.downloadButton("tiny:1b")), true);
  // Asked for again: the end from before isn't its own.
  p.the.queuePull("tiny:1b");
  check("again", [text(p, "tiny:1b"), p.toasts.length], ["Waiting…", 1]);
  p.S.pulls = { now: [], ended: [{ id: 5, model: "tiny:1b" }, { id: 6, model: "other", stopped: true }, { id: 9, model: "tiny:1b", error: "No such model." }] };
  p.render();
  check("it failed, and one was stopped", [p.toasts.slice(1), Object.keys(p.the.dl.progress)], [["! tiny:1b: No such model."], []]);
  // One that never comes on the list (Chimera was opened again just then) isn't waited for without end.
  p.the.queuePull("lost:1b");
  p.later(9000); p.render();
  check("a moment", text(p, "lost:1b"), "Waiting…");
  p.later(2000); p.render();
  check("and no longer", text(p, "lost:1b"), undefined);
  // Refused.
  p = page();
  p.answer = () => Promise.reject(new Error("Ollama isn't running"));
  p.the.queuePull("tiny:1b");
  await new Promise((r) => setTimeout(r, 0));
  check("refused", [p.toasts, text(p, "tiny:1b"), p.the.dl.on.size], [["! tiny:1b: Ollama isn't running"], undefined, 0]);
  p.S.ollama.status = "stopped";
  p.the.queuePull("tiny:1b");
  check("without Ollama", [p.toasts[1], p.sent.length], ["! Start Ollama first, then download.", 1]);
  // A window opened anew shows what goes on, says nothing of what's long over, and can stop it.
  p = page({ pulls: { now: [{ id: 7, model: "big:70b", done: 1e9, total: 40e9 }], ended: [{ id: 3, model: "old:1b", error: "x" }] } });
  p.render();
  check("after ⌘R", [text(p, "big:70b"), p.toasts], ["2% of 40.0 GB", []]);
  await p.the.stopPull("big:70b");
  check("stopped", p.sent, [["/api/ollama/pull/stop", "big:70b"]]);
  p.S.pulls = { ended: [{ id: 7, model: "big:70b", stopped: true }] };
  p.render();
  check("and gone without a word", [text(p, "big:70b"), p.toasts], [undefined, []]);
  p.S.pulls = undefined; // a Chimera from before
  p.render();
  console.log(`${n - bad} of ${n} checks passed`);
  process.exit(bad ? 1 : 0);
})();
