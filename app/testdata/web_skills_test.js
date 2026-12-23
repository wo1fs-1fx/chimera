// Run by skills_test.go with Node. A skill open in its dialog (app.js, "skills"): a change made to its files in another
// window shows in it, since saving from here would undo that; its own saving, and a change to anything else about it,
// leave what's being read or played alone.
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const cut = (from, to) => { const i = app.indexOf(from), j = app.indexOf(to, i); if (i < 0 || j < i) throw new Error(`app.js has moved: no ${from}`); return app.slice(i, j); };

let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; const a = JSON.stringify(got), b = JSON.stringify(want); if (a !== b) { fails++; console.log(`FAIL: ${what}: ${a}, not ${b}`); } };

const T = "templates/counter.html", log = [];
let there = { [T]: "one", "SKILL.md": "notes" }; // the skill's files as Chimera has them
const box = {
  skillDlg: null, api: async (how, url, body) => { log.push(how); if (how === "PUT") Object.assign(there, body.files); return { skill: { name: "counter" }, files: Object.entries(there).map(([p, text]) => ({ path: p, text })) }; },
  drawSkillDialog: (keep) => log.push(keep ? "the lines about it" : "all of it"), $: () => ({}), toast() {}, loadSkills() {}, confirm: () => true,
};
vm.createContext(box);
vm.runInContext(cut("async function refreshSkillDialog(", "function drawSkillDialog(") + cut("async function skillAction(", "// A new skill: "), box);
const redrawn = async (f) => { log.length = 0; await f(); return log.filter((x) => x.length > 4); };

(async () => {
  const d = box.skillDlg = { name: "counter", box: {}, files: [], skill: {}, cur: T, edits: {}, play: false };
  const refresh = () => box.refreshSkillDialog();
  same(await redrawn(refresh), ["all of it"], "its files come: the one picked is shown");
  same(await redrawn(refresh), ["the lines about it"], "nothing else in it now: only what's said about it");
  there[T] = "two";
  same([await redrawn(refresh), d.files[0].text], [["all of it"], "two"], "another window saved it: it's shown as it is now");
  there["SKILL.md"] = "other notes";
  same(await redrawn(refresh), ["the lines about it"], "another file of it changed: this one stays as it's read");
  d.edits = { [T]: "three" };
  same([await redrawn(() => box.skillAction("save", {})), there[T], d.edits], [["the lines about it"], "three", {}], "its own saving leaves what's on the screen");
  d.edits = { [T]: "four" }; there[T] = "elsewhere";
  same([await redrawn(refresh), d.edits], [["the lines about it"], { [T]: "four" }], "what's being typed stays");

  console.log(`${checks - fails} of ${checks} checks passed`);
  if (fails) process.exit(1);
})();
