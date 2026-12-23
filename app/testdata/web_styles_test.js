// Run by styles_test.go with Node. A style's grade as it's given on the page (app.js, "the style lab"): a star pressed
// straight from the note's box is saved with the note, whatever order the answers come in, one that can't be saved
// goes back, and closing a style open large saves the note being typed.
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const cut = (from, to) => { const i = app.indexOf(from), j = app.indexOf(to, i); if (i < 0 || j < i) throw new Error(`app.js has moved: no ${from}`); return app.slice(i, j); };

let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; const a = JSON.stringify(got), b = JSON.stringify(want); if (a !== b) { fails++; console.log(`FAIL: ${what}: ${a}, not ${b}`); } };
const soon = () => new Promise((done) => setImmediate(done));

const sent = [], said = [];
const box = {
  styles: { round: "round-3", grades: {} }, styleDlg: null, styleKey() {}, toast: (words) => said.push(words), drawStyleStatus() {}, fillStyleControls() {}, CSS: { escape: (x) => x },
  document: { querySelectorAll: () => [], removeEventListener() {}, activeElement: null },
  api: (how, url, body) => new Promise((ok, no) => sent.push({ body, answer: () => { const g = { at: "now" }; if (body.stars) g.stars = body.stars; if (body.note) g.note = body.note; ok(g); }, refuse: () => no(new Error("no room on the drive")) })),
};
vm.createContext(box);
vm.runInContext(cut("async function saveStyleGrade(", "// The frames lay each page out") + cut("function closeStyleDlg(", "document.addEventListener("), box);
const kept = () => { const { at, ...g } = box.styles.grades["round-3/signal"] || {}; return g; };

(async () => {
  box.saveStyleGrade("signal", { note: "Huge type." });
  box.saveStyleGrade("signal", { stars: 4 }); // before the first is answered
  same(sent.map((x) => [x.body.stars, x.body.note]), [[0, "Huge type."], [4, "Huge type."]], "the star goes with the note just typed");
  sent[0].answer(); await soon();
  same([kept().stars, kept().note], [4, "Huge type."], "the first one's answer doesn't take the star away");
  sent[1].answer(); await soon();
  same(kept(), { stars: 4, note: "Huge type." }, "both, once they're saved");

  box.saveStyleGrade("signal", { stars: 2 });
  sent[2].refuse(); await soon();
  same([kept().stars, said], [4, ["no room on the drive"]], "one that couldn't be saved goes back, and says why");
  box.saveStyleGrade("signal", { stars: 0, note: "" });
  sent[3].answer(); await soon();
  same(kept(), {}, "nothing left of it");

  let blurred = 0, gone = false;
  const note = { blur: () => { blurred++; same(gone, false, "the note is left while its box is still there"); } };
  box.styleDlg = { box: { contains: (x) => x === note, remove: () => { gone = true; } } };
  box.document.activeElement = note;
  box.closeStyleDlg();
  same([blurred, gone, box.styleDlg], [1, true, null], "closing it saves the note being typed");
  box.styleDlg = { box: { contains: () => false, remove() {} } };
  box.closeStyleDlg();
  same(blurred, 1, "what's typed elsewhere is left alone");

  console.log(`${checks - fails} of ${checks} checks passed`);
  if (fails) process.exit(1);
})();
