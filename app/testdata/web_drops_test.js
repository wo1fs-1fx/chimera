// Run by web_window_test.go with Node: what's let go on the message box (app.js, droppedFiles). A folder is gone through by
// its entries; a file on its own is taken as it came, since WebKit's entry of a picture dragged out of a page has no file.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const cut = /^async function droppedFiles\(dt\) \{\n[\s\S]*?\n\}\n/m.exec(app)[0];
const droppedFiles = new Function("ATTACH_MAX", "fmtNum", `${cut} return droppedFiles;`)(5, String);
let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };

const file = (name, gone) => ({ name, isFile: true, file: (ok, no) => (gone ? no(new Error("Path does not exist")) : ok({ name, from: "its entry" })) });
const folder = (name, ...inside) => ({ name, isFile: false, createReader: () => ({ readEntries: (ok) => ok(inside.splice(0, 2)) }) }); // two at a time, as a browser hands them over in parts
const drop = (...entries) => ({
  items: [{ kind: "string" }, ...entries.map((e) => ({ kind: "file", webkitGetAsEntry: () => e && e.entry !== null ? e : null }))],
  files: entries.map((e) => ({ name: e.name, from: "the drop" })),
});
const got = async (dt) => { try { return (await droppedFiles(dt)).map((x) => [x.path, x.file.from]); } catch (e) { return e.message; } };
(async () => {
  same(await got(drop(file("a.png"), file("b.png"))), [["a.png", "the drop"], ["b.png", "the drop"]], "two files");
  same(await got(drop(file("image.png", true))), [["image.png", "the drop"]], "a picture dragged out of a chat, in WebKit");
  same(await got(drop(folder("Fruit", file("pear.png"), file(".hidden"), folder("leaves", file("fig.png"))), file("a.png"))), [["Fruit/pear.png", "its entry"], ["Fruit/leaves/fig.png", "its entry"], ["a.png", "the drop"]], "a folder and a file");
  same(await got(drop({ name: "words.txt", entry: null })), [["words.txt", "the drop"]], "one without an entry");
  same(await got(drop(folder("Big", ...Array.from({ length: 9 }, (_, i) => file(`${i}.txt`))))), "That's over 5 files: attach a smaller folder.", "too many");
  console.log(`${checks - fails} of ${checks} checks passed`);
  if (fails) process.exit(1);
})();
