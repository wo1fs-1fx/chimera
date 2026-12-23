// Run by styles_test.go with Node. A style open large (app.js, "the style lab"): closing it saves the note being typed.
// WebKit, which draws Chimera's own window, says nothing of a change in a box that's taken away, as Chrome does.
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const cut = (from, to) => { const i = app.indexOf(from), j = app.indexOf(to, i); if (i < 0 || j < i) throw new Error(`app.js has moved: no ${from}`); return app.slice(i, j); };

let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; const a = JSON.stringify(got), b = JSON.stringify(want); if (a !== b) { fails++; console.log(`FAIL: ${what}: ${a}, not ${b}`); } };

const box = { styleDlg: null, styleKey() {}, document: { removeEventListener() {}, activeElement: null } };
vm.createContext(box);
vm.runInContext(cut("function closeStyleDlg(", "document.addEventListener("), box);

let left = 0, gone = false;
const note = { blur: () => { left++; same(gone, false, "the note is left, and so saved, while its box is still there"); } };
box.styleDlg = { box: { contains: (x) => x === note, remove: () => { gone = true; } } };
box.document.activeElement = note;
box.closeStyleDlg();
same([left, gone, box.styleDlg], [1, true, null], "closing it saves the note being typed");
box.styleDlg = { box: { contains: () => false, remove() {} } };
box.closeStyleDlg();
same(left, 1, "what's typed elsewhere is left alone");

console.log(`${checks - fails} of ${checks} checks passed`);
if (fails) process.exit(1);
