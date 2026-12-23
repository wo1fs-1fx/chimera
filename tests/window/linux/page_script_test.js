// Runs what Chimera's window for Linux puts into Chimera's own page (chimera-window.py's PAGE_SCRIPT, on standard
// input) in made-up pages: Chimera's own, a chat's, a page in the page. window_test.py starts it.
"use strict";
const assert = require("assert");
const vm = require("vm");
const script = require("fs").readFileSync(0, "utf8");

function page({ origin = "http://127.0.0.1:7470", path = "/", top = true, boxed = true } = {}) {
  const heard = [], said = [], asked = [];
  class HTMLInputElement {
    constructor(attrs = {}) { this.type = "file"; this.attrs = attrs; this.files = []; }
    hasAttribute(n) { return n in this.attrs; }
  }
  class HTMLMediaElement { canPlayType(t) { return /mp4|webm/.test(t) ? "probably" : ""; } }
  class DataTransferItem { webkitGetAsEntry() { return { isFile: true }; } }
  const w = {
    origin, location: { pathname: path }, HTMLInputElement, HTMLMediaElement, DataTransferItem, JSON, Object,
    alert(...a) { asked.push(["alert", ...a]); },
    confirm(...a) { asked.push(["confirm", ...a]); return true; },
    prompt(...a) { asked.push(["prompt", ...a]); return "typed"; },
    webkit: { messageHandlers: { chimera: { postMessage: (m) => said.push(m) } } },
    addEventListener: (type, f, capture) => heard.push({ type, f, capture }),
  };
  w.window = w;
  w.top = top ? w : {};
  vm.runInNewContext(script.replace("__BOXED__", boxed), w);
  return { w, said, asked, fire: (type, target, more) => heard.filter((h) => h.type === type).forEach((h) => h.f({ target, ...more })), heard };
}

// Chimera's own page.
let p = page();
assert.deepStrictEqual({ ...p.w.chimeraApp }, { kind: "linux", version: "1.3.0" });
assert(Object.isFrozen(p.w.chimeraApp));
p.w.alert("Saved."); p.w.alert(); p.w.alert(7);
assert.strictEqual(p.w.confirm("Delete it?"), true);
assert.strictEqual(p.w.prompt("Name:", "old"), "typed");
assert.deepStrictEqual(p.asked, [["alert", "secret:Saved."], ["alert", "secret:"], ["alert", "secret:7"], ["confirm", "secret:Delete it?"], ["prompt", "secret:Name:", "old"]]);
const media = new p.w.HTMLMediaElement();
assert.strictEqual(media.canPlayType('video/mp4; codecs="hvc1"'), "", "clips with see-through parts aren't played");
assert.strictEqual(media.canPlayType('video/mp4; codecs="avc1.42E01E"'), "probably");

// A folder: the window is told, and hands over where the files in it are.
const files = new p.w.HTMLInputElement(), folder = new p.w.HTMLInputElement({ webkitdirectory: "" });
p.fire("click", files); p.fire("click", {});
assert.deepStrictEqual(p.said, []);
p.fire("click", folder);
assert.deepStrictEqual(p.said, ["secret:folder"]);
assert(p.heard.every((h) => h.capture), "before the page's own listeners");
folder.files = [{ name: "a.png" }, { name: "b.png" }];
p.w.chimeraFolderPlaces("guess", ["x", "y"]);
p.fire("change", folder);
assert(!("webkitRelativePath" in folder.files[0]), "only the window says where files are");
p.w.chimeraFolderPlaces("secret:", ["site/a.png", "site/img/b.png"]);
p.fire("change", files);
p.fire("change", folder);
assert.deepStrictEqual(folder.files.map((f) => f.webkitRelativePath), ["site/a.png", "site/img/b.png"]);
folder.files = [{ name: "c" }, { name: "d" }];
p.fire("change", folder);
assert(!("webkitRelativePath" in folder.files[0]), "once");

// What's dropped, in a sandbox that shows the page no files: each as it is, and a folder through the window.
const drop = (...names) => { const d = { files: names.map((name) => ({ name })), items: names.map(() => ({ kind: "file" })) }; p.fire("drop", {}, { dataTransfer: d }); return d; };
assert.strictEqual(new p.w.DataTransferItem().webkitGetAsEntry(), null);
p.said.length = 0;
assert.strictEqual(drop("one.txt").files.length, 1);
p.w.chimeraDragged("guess", ["site"]);
assert.strictEqual(drop("site").files.length, 1, "only the window says what's a folder");
p.w.chimeraDragged("secret:", ["site", "one.txt"]);
assert.strictEqual(drop("other.txt").files.length, 1, "something else was dropped");
p.fire("drop", {}, { dataTransfer: null });
assert.deepStrictEqual(p.said, []);
let d = drop("site", "one.txt");
assert.deepStrictEqual([d.files.length, d.items.length, p.said], [0, 0, ["secret:dropped"]]);
assert.strictEqual(drop("site", "one.txt").files.length, 2, "once");
p = page({ boxed: false });
assert.deepStrictEqual([new p.w.DataTransferItem().webkitGetAsEntry(), p.w.chimeraDragged, p.heard.filter((h) => h.type === "drop")], [{ isFile: true }, undefined, []]);

// Pages that aren't Chimera's: a chat's (an origin of its own), a page in the page, another address of Chimera's.
for (const other of [{ origin: "null" }, { top: false }, { path: "/preview/abc/" }, { origin: "http://127.0.0.1:7471" }]) {
  p = page(other);
  p.w.alert("Saved.");
  assert.strictEqual(p.w.chimeraApp, undefined, JSON.stringify(other));
  assert.deepStrictEqual([p.asked, p.heard.length, p.w.chimeraFolderPlaces, p.w.chimeraDragged], [[["alert", "Saved."]], 0, undefined, undefined]);
}
