// Packs Excalidraw (MIT), with React and what else it's made of, into one script and one style sheet that load nothing:
//     cd app/packaging/excalidraw && npm ci && node build.mjs
// Left out: its fonts (the board writes in the system's own), its languages but English, Mermaid, and the worker that puts
// fonts into saved pictures, 15 MB in all that the board never uses. The licences of all that's in it go beside them.
import { build } from "esbuild";
import fs from "node:fs";
import path from "node:path";

const out = path.resolve("../../plan-board"), ex = "node_modules/@excalidraw/excalidraw";
const leaveOut = { name: "leave-out", setup(b) {
  b.onResolve({ filter: /mermaid-to-excalidraw|subset-(shared|worker)\.chunk|canvas-roundrect-polyfill/ }, (a) => ({ path: a.path, namespace: "left-out" }));
  b.onResolve({ filter: /\/locales\// }, (a) => (/\/locales\/(en|percentages)-/.test(a.path) ? undefined : { path: a.path, namespace: "left-out" }));
  b.onLoad({ filter: /.*/, namespace: "left-out" }, () => ({ contents: "export default {}; export const parseMermaidToExcalidraw = () => { throw new Error('left out'); }; export const subsetToBase64 = null, subsetToBinary = null, toBase64 = null;", loader: "js" }));
} };
const r = await build({ entryPoints: ["entry.js"], bundle: true, minify: true, format: "iife", target: ["safari16", "chrome110"], outfile: out + "/excalidraw.js", plugins: [leaveOut],
  define: { "process.env.NODE_ENV": '"production"', "process.env.IS_PREACT": '"false"' }, loader: { ".woff2": "empty", ".css": "empty" }, metafile: true, legalComments: "none", logLevel: "warning" });
// The addresses and keys of Excalidraw's own website stand in it too. The board, shut off from the web, uses none of them.
const own = (js) => js.replace(/(VITE_APP_[A-Z_]+):("[^"]*"|'[^']*'|`[^`]*`)/g, (all, name, value) => (/^"(true|false)"$/.test(value) ? all : `${name}:""`));
fs.writeFileSync(out + "/excalidraw.js", own(fs.readFileSync(out + "/excalidraw.js", "utf8")));
fs.writeFileSync(out + "/excalidraw.css", fs.readFileSync(ex + "/dist/prod/index.css", "utf8").replace(/@font-face\s*\{[^}]*\}/g, ""));

const used = new Map();
for (const f of Object.keys(r.metafile.inputs)) {
  const m = /^(.*node_modules\/(?:@[^/]+\/)?[^/]+)\//.exec(f);
  if (m && !used.has(m[1])) used.set(m[1], JSON.parse(fs.readFileSync(m[1] + "/package.json", "utf8")));
}
// What Excalidraw's own file already holds of others is named in its package.
for (const d of Object.keys(JSON.parse(fs.readFileSync(ex + "/package.json", "utf8")).dependencies)) {
  const dir = "node_modules/" + d;
  if (!/mermaid|cross-env|sass|pwacompat/.test(d) && fs.existsSync(dir) && !used.has(dir)) used.set(dir, JSON.parse(fs.readFileSync(dir + "/package.json", "utf8")));
}
let words = "The drawing board for plans is Excalidraw, with what it's made of. Each part and its licence:\n";
for (const [dir, p] of [...used].sort((a, b) => a[1].name.localeCompare(b[1].name))) {
  const f = fs.readdirSync(dir).find((n) => /^licen[cs]e/i.test(n));
  words += `\n${"=".repeat(80)}\n${p.name} ${p.version} (${typeof p.license === "string" ? p.license : (p.license || {}).type || "see below"})\n\n${f ? fs.readFileSync(path.join(dir, f), "utf8").trim() : "Its package holds no licence text: it's the MIT licence as it stands at the end, with its makers' name."}\n`;
}
words += `\n${"=".repeat(80)}\nThe MIT licence, as Excalidraw gives it (https://github.com/excalidraw/excalidraw/blob/master/LICENSE)\n
Copyright (c) 2020 Excalidraw

Permission is hereby granted, free of charge, to any person obtaining a copy of this software and associated documentation files
(the "Software"), to deal in the Software without restriction, including without limitation the rights to use, copy, modify, merge,
publish, distribute, sublicense, and/or sell copies of the Software, and to permit persons to whom the Software is furnished to do
so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF
MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE
FOR ANY CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN
CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.
`;
fs.writeFileSync(out + "/LICENSES.txt", words);
console.log(`${used.size} packages; ${["excalidraw.js", "excalidraw.css", "LICENSES.txt"].map((f) => `${f} ${(fs.statSync(out + "/" + f).size / 1024).toFixed(0)} KB`).join(", ")}`);
