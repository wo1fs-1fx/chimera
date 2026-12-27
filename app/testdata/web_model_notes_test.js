// Run by assets_rig_test.go with Node. What Chimera found on looking over a 3D model stands under it in the chat and on its
// card on the shelf, as words and nothing else; a model with nothing off looks as it did.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const cut = (from, to) => { const i = app.indexOf(from), j = app.indexOf(to, i + 1); if (i < 0 || j < 0) throw new Error(`app.js has moved: ${from}`); return app.slice(i, j); };
const esc = app.split("\n").find((l) => l.startsWith("const esc =") || l.startsWith("function esc("));
let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL: " + what); } };

const files = new Function(`${esc}\nconst chat = {}, chi = () => "", fileURL = (f) => "/f/" + f.id, fmtBytes = String, edit3dShown = () => false, picRoom = () => "";\n${cut("function isImage(", "// 3D previews mount when")}\nreturn filesHTML;`)();
const model = (note) => files({ role: "assistant", files: [{ id: "a", name: "knight.glb", mime: "model/gltf-binary", bytes: 9, ...(note ? { note } : {}) }] });
const plain = model(), noted = model('Its rig is off: <img src=x onerror="alert(1)"> at its chest.');
check(!plain.includes("model3d-note") && plain.endsWith("</figcaption></figure></div>"), "nothing off: as it was: " + plain.slice(-60));
check(noted.includes('</figcaption><p class="model3d-note">Its rig is off: &lt;img src=x onerror=&quot;alert(1)&quot;&gt; at its chest.</p></figure>'), "off, under its line, as words: " + noted.slice(-200));

let shown = "";
const shelf = { loaded: true, error: "", items: [{ id: "k-1", name: "knight", kind: "character", look: "a knight", file: "k-1.glb", thumb: "t.png", rig: "Its rig is off: <b>so</b>. Made again, it usually comes right." }, { id: "m-1", name: "monk", kind: "character", look: "a monk", file: "m-1.glb", thumb: "t.png", rig: "" }, { id: "c-1", name: "crate", kind: "object", look: "a crate", file: "c-1.glb", thumb: "t.png" }] };
new Function("shelf", "$", "setHTML", `${esc}\nconst edit3dShown = () => false, plural = String;\n${cut("function renderShelf()", "async function removeFromShelf")}\nrenderShelf();`)(shelf, () => ({}), (el, h) => { shown = h; });
const cards = shown.split('<figure class="shelf-card">').slice(1);
check(cards.length === 3 && cards[0].includes('<span class="sc-rig" title="Its rig is off: &lt;b&gt;so&lt;/b&gt;. Made again, it usually comes right.">Its rig is off: &lt;b&gt;so&lt;/b&gt;.</span>'), "on its card, the finding alone: " + cards[0]);
check(!cards[1].includes("sc-rig") && !cards[2].includes("sc-rig"), "not on one that's fine, or has none");

console.log(`${checks} checks, ${fails} failed`);
if (fails) process.exit(1);
