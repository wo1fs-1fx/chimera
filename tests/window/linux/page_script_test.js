// Runs what Chimera's window for Linux puts into Chimera's own page and into the pages in it (chimera-window.py's
// PAGE_SCRIPT and FRAME_SCRIPT, on standard input) in made-up pages: Chimera's own, a chat's, a page in the page.
// window_test.py starts it.
"use strict";
const assert = require("assert");
const vm = require("vm");
const { page: script, frame } = JSON.parse(require("fs").readFileSync(0, "utf8"));

function page({ origin = "http://127.0.0.1:7470", path = "/", top = true, boxed = true } = {}) {
  const heard = [], said = [], asked = [];
  class HTMLInputElement {
    constructor(attrs = {}) { this.type = "file"; this.attrs = attrs; this.files = []; }
    hasAttribute(n) { return n in this.attrs; }
  }
  class HTMLMediaElement { canPlayType(t) { return /mp4|webm/.test(t) ? "probably" : ""; } }
  class DataTransferItem { webkitGetAsEntry() { return { isFile: true }; } }
  class Element { constructor(box) { this.box = box; } closest(what) { return what === this.box ? this : null; } }
  const w = {
    origin, location: { pathname: path }, HTMLInputElement, HTMLMediaElement, DataTransferItem, Element, JSON, Object,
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
assert.deepStrictEqual({ ...p.w.chimeraApp }, { kind: "linux", version: "1.3.0", held: "stuck" });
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

// What's dropped on the message box, in a sandbox that shows the page no files: the window's to give, when it says it can.
function drop(where = "#composer", types = ["Files", "text/uri-list"]) {
  const d = { types, get files() { throw new Error("nobody should touch these"); }, get items() { throw new Error("nor these"); } };
  p.said.length = 0;
  p.fire("drop", new p.w.Element(where), { dataTransfer: d });
  return p.said.join() || "left to the page";
}
assert.strictEqual(new p.w.DataTransferItem().webkitGetAsEntry(), null);
assert.strictEqual(drop(), "left to the page", "the window hasn't said a thing");
p.w.chimeraDragged("guess", true);
assert.strictEqual(drop(), "left to the page", "only the window says so");
p.w.chimeraDragged("secret:", true);
assert.strictEqual(drop("#chat-tree"), "left to the page", "not on the message box");
assert.strictEqual(drop("#composer", ["text/plain"]), "left to the page", "no files");
p.fire("drop", new p.w.Element("#composer"), { dataTransfer: null });
p.fire("drop", {}, { dataTransfer: { types: ["Files"] } });
assert.strictEqual(drop(), "secret:dropped");
assert.strictEqual(drop(), "left to the page", "once");
p.w.chimeraDragged("secret:", true);
const d = { types: ["Files"], files: [1, 2], items: [1, 2] };
p.fire("drop", new p.w.Element("#composer"), { dataTransfer: d });
assert.deepStrictEqual([d.files.length, d.items.length, d.types.length], [0, 0, 1], "the page finds nothing in it: the files come from the window");
p.w.chimeraDragged("secret:", true);
p.w.chimeraDragged("secret:", false);
assert.strictEqual(drop(), "left to the page", "something else is dragged");
p = page({ boxed: false });
assert.deepStrictEqual([new p.w.DataTransferItem().webkitGetAsEntry(), p.w.chimeraDragged, p.heard.filter((h) => h.type === "drop")], [{ isFile: true }, undefined, []]);

// Pages that aren't Chimera's: a chat's (an origin of its own), a page in the page, another address of Chimera's.
for (const other of [{ origin: "null" }, { top: false }, { path: "/preview/abc/" }, { origin: "http://127.0.0.1:7471" }]) {
  p = page(other);
  p.w.alert("Saved.");
  assert.strictEqual(p.w.chimeraApp, undefined, JSON.stringify(other));
  assert.deepStrictEqual([p.asked, p.heard.length, p.w.chimeraFolderPlaces, p.w.chimeraDragged], [[["alert", "Saved."]], 0, undefined, undefined]);
}

// The words of a page in the page say which one asks, before its own words, whatever those are.
function inside(href, top = false) {
  const asked = [], ask = (kind, gives) => (...a) => { asked.push([kind, ...a]); return gives; };
  const w = { location: { href }, alert: ask("alert"), confirm: ask("confirm", true), prompt: ask("prompt", "typed") };
  w.window = w;
  w.top = top ? w : {};
  vm.runInNewContext(frame, w);
  return { w, asked };
}
const there = "http://127.0.0.1:7470/preview/abc/";
p = inside(there);
p.w.alert("Hello.\nThere."); p.w.alert(); p.w.alert(undefined); p.w.alert(7);
assert.strictEqual(p.w.confirm("Again?"), true);
assert.strictEqual(p.w.prompt("A number:", "7"), "typed");
assert.throws(() => p.w.alert(Symbol("x")), "as it does without the window");
assert.deepStrictEqual(p.asked, [["alert", "tag@" + there + "\nHello.\nThere."], ["alert", "tag@" + there + "\n"], ["alert", "tag@" + there + "\nundefined"], ["alert", "tag@" + there + "\n7"],
  ["confirm", "tag@" + there + "\nAgain?"], ["prompt", "tag@" + there + "\nA number:", "7"]]);
p = inside("http://127.0.0.1:7470/", true);
p.w.alert("Saved.");
assert.deepStrictEqual(p.asked, [["alert", "Saved."]], "Chimera's own page has its own way");
