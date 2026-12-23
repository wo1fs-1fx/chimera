// Run by code_edit_test.go with Node. Two things the chat page does with code: color it
// (web/highlight.js), keeping every character; and write a changed block back into a
// reply (md()'s messageParts and withCodeBlock in web/app.js), leaving the rest alone.
"use strict";
const fs = require("fs"), path = require("path");
const web = path.join(__dirname, "..", "web");
const { highlightCode } = require(path.join(web, "highlight.js"));
const app = fs.readFileSync(path.join(web, "app.js"), "utf8");
const slice = app.slice(app.indexOf("// opts.edit offers Edit"), app.indexOf("function mdInline("));
const { messageParts, withCodeBlock, isCodePart } = new Function(slice + "\nreturn { messageParts, withCodeBlock, isCodePart };")();

let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok && fails++ < 20) console.log("FAIL:", what); };

// ---------- colors keep the code ----------
const un = (h) => h.replace(/<\/?span[^>]*>/g, "").replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&quot;/g, '"').replace(/&#39;/g, "'").replace(/&amp;/g, "&");
const whole = (code, lang) => {
  const out = highlightCode(code, lang, false);
  check(un(out) === code, `colored ${lang} changed: ${JSON.stringify(code.slice(0, 120))}`);
  // Nothing in a model's code can become a tag of the page: only our spans.
  check(!out.replace(/<span class="tk-[a-z]+">|<\/span>/g, "").includes("<"), `colored ${lang} made a tag: ${JSON.stringify(code.slice(0, 120))}`);
  check((out.match(/<span /g) || []).length === (out.match(/<\/span>/g) || []).length, `spans in ${lang}`);
  return out;
};
const files = (dir) => fs.readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
  const p = path.join(dir, e.name);
  return e.name === "chimera-3d" ? [] : e.isDirectory() ? files(p) : [p];
});
const langs = { ".js": "js", ".css": "css", ".html": "html", ".md": "md", ".json": "json", ".go": "go", ".py": "py", ".swift": "swift" };
const here = path.join(__dirname, "..");
const sources = [...files(web), ...files(path.join(here, "skills")), ...fs.readdirSync(here).filter((f) => f.endsWith(".go") || f.endsWith(".py") || f.endsWith(".swift")).map((f) => path.join(here, f))];
for (const f of sources) {
  const lang = langs[path.extname(f)];
  if (lang) { const code = fs.readFileSync(f, "utf8"); whole(code, lang); whole(code.slice(0, 2000), ""); }
}
// Junk in every language, the same each run.
const bits = ["<", ">", "/", "\\", "\"", "'", "`", "{", "}", "(", ")", "[", "]", "$", "#", "@", ":", ";", "=", "*", "-", "!", "&", "%", ".", ",", "?", "|", " ", "\n", "\t", "a", "def", "class", "f\"", "r'", "\"\"\"", "/*", "*/", "//", "<!--", "-->", "<script>", "</script>", "<style>", "type=", "--", "[[", "]]", "1", "2.5", "é", "&amp;", "${", "@media", "+++", "```"];
let seed = 7;
const rnd = (n) => { seed = (seed * 1103515245 + 12345) % 2147483648; return Math.floor((seed / 2147483648) * n); };
const all = ["py", "js", "ts", "html", "css", "scss", "json", "sh", "c", "cs", "java", "go", "rust", "swift", "kotlin", "glsl", "wgsl", "lua", "ruby", "php", "sql", "gdscript", "yaml", "toml", "md", "diff", "dockerfile", "makefile", "dart", "text", ""];
for (let i = 0; i < 6000; i++) {
  let code = "";
  for (let k = rnd(40); k > 0; k--) code += bits[rnd(bits.length)];
  whole(code, all[i % all.length]);
}
// And the parts are what they should be.
const has = (lang, code, cls, text) => check(highlightCode(code, lang, false).includes(`<span class="tk-${cls}">${text}</span>`), `${lang}: ${text} as ${cls} in ${code}`);
has("python", "def make(x):", "kw", "def");
has("python", "def make(x):", "fn", "make");
has("python", 'bpy.data.materials.new(name="m")', "param", "name");
has("python", "PLAYER_MAX = 100", "const", "PLAYER_MAX");
has("python", "x = 0.15  # cooldown", "com", "# cooldown");
has("python", "mat.use_nodes = True", "prop", "use_nodes");
has("js", "const a = `hp ${p.hp}`;", "meta", "${");
has("js", "player.update(dt); // move", "fn", "update");
has("html", '<canvas id="game"></canvas>', "tag", "canvas");
has("html", "<script>let x = 1;</script>", "kw", "let");
has("html", "<style>.a { color: red }</style>", "prop", "color");
has("go", "func (a *App) Start() error {", "fn", "Start");
has("sh", 'cd "$HOME" && ./build.sh --release', "attr", "--release");
has("", "import bpy\nprint(1)", "kw", "import");
check(highlightCode("$ ls\nfoo.txt", "", false) === "$ ls\nfoo.txt", "unsure stays plain");

// ---------- a block being written is colored, however long ----------
// (Until Nov 29 one over 300 lines showed plain until it was finished.)
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const blocks = app.slice(app.indexOf("// ---------- code blocks ----------"), app.indexOf("function codeText(block)"));
const { codeBlock } = new Function("highlightCode", "esc", "plural", "fmtNum", "PEOPLE_ICON", blocks + "\nreturn { codeBlock };")(
  highlightCode, esc, (n, one) => `${n} ${n === 1 ? one : one + "s"}`, String, "");
const inCode = (h) => h.slice(h.indexOf("<pre><code>") + 11, h.lastIndexOf("</code></pre>"));
for (const [lang, src] of [["js", app], ["python", fs.readFileSync(path.join(here, "turntable.py"), "utf8")]]) {
  const lines = src.split("\n").slice(0, 1200), code = lines.join("\n");
  for (const n of [40, 301, lines.length]) {
    const part = lines.slice(0, n).join("\n"), out = codeBlock(part, lang, 0, false, { live: true }), inner = inCode(out);
    check((inner.match(/<span class="tk-/g) || []).length > n, `${n} lines of ${lang} being written are colored`);
    check(un(inner) === part, `${n} lines of ${lang} being written keep every character`);
    check(out.includes(`${n} lines, still writing`), `${n} lines of ${lang}: still writing`);
  }
  check(inCode(codeBlock(code, lang, 0, true, { live: true })) === highlightCode(code, lang), `${lang}: finished, the same colors as after`);
}

// ---------- a page after the chat read the web waits for a click (web_guard.go) ----------
{
  const heldTip = () => "held";
  const { codeBlock: cb } = new Function("highlightCode", "esc", "plural", "fmtNum", "PEOPLE_ICON", "heldTip", blocks + "\nreturn { codeBlock };")(
    highlightCode, esc, (n, one) => `${n} ${n === 1 ? one : one + "s"}`, String, "", heldTip);
  const page = "<!doctype html>\n<html><body><p>hi</p></body></html>", svg = '<svg xmlns="http://www.w3.org/2000/svg"></svg>';
  check(cb(page, "html", 0, true, {}).includes('data-preview="auto"'), "a whole page is shown by itself");
  check(!cb(page, "html", 0, true, {}).includes("code-held"), "with no hint");
  const held = cb(page, "html", 0, true, { held: true });
  check(held.includes('data-preview="manual"') && held.includes("code-held") && held.includes("shown when you click Preview"), "after the web it waits for Preview, and says so");
  const pic = cb(svg, "svg", 0, true, { held: true });
  check(pic.includes('data-preview="manual"') && pic.includes("shown when you click Picture"), "a drawing after the web waits for Picture");
  check(!cb(page, "html", 0, false, { held: true }).includes("code-held"), "a page cut off has no preview to wait for");
  check(!cb("print(1)", "python", 0, true, { held: true }).includes("code-held"), "nor has code that isn't a page");
}

// ---------- writing a block back ----------
const codes = (m) => messageParts(m).filter(isCodePart).map((p) => p.code);
const words = (m) => messageParts(m).filter((p) => !isCodePart(p)).map((p) => p.text).join("\n").split("\n").filter((l) => l.trim()).join("\n");
const messages = [
  "Here:\n\n```python\nimport bpy\nprint(1)\n```\n\nDone.",
  "```html\n<!doctype html>\n<p>hi</p>\n```",
  "Two:\n`src/a.js`\n```js\na();\n```\n`src/b.js`\n```js\nb();\n```\n",
  "- step\n  ```sh\n  ./run.sh\n    indented\n\n  ```\nafter",
  "````md\n```js\nx\n```\n````\nend",
  "~~~\nplain\n~~~~~",
  "cut off:\n```python\nfor i in range(3):\n    print(i)\n",
  "<!doctype html>\n<html><body>bare</body></html>",
  "Bare page:\n<!doctype html>\n<html></html>\nEnd.",
  "```chimera-characters\n[{\"name\":\"a\",\"look\":\"b\"}]\n```\n```js\n1\n```",
  "```\n```\n```js\n```",
  "trailing newline\n```js\nx\n```\n",
  "crlf\r\n```js\r\nx\r\n```\r\n",
  "   ```py\n   a\n b\n   ```",
];
const changes = ["x = 2", "", "a\n\nb\n", "```\ninside\n```", "~~~\n~~~~~", "    deeply\n\tindented", "````\n", "<!doctype html><p>new</p>", "a\r\nb"];
for (const m of messages) {
  const before = codes(m), parts = messageParts(m).filter(isCodePart);
  check(before.length > 0, `blocks in ${JSON.stringify(m)}`);
  for (let n = 0; n < before.length; n++) {
    // The same code back is the same reply, byte for byte, unless its fence is indented
    // or it's empty (then it only reads the same).
    if (parts[n].closed && !parts[n].bare && !parts[n].indent && before[n]) check(withCodeBlock(m, n, before[n]) === m.replace(/\r\n?/g, "\n"), `same code, same reply: ${JSON.stringify(m)} #${n} gave ${JSON.stringify(withCodeBlock(m, n, before[n]))}`);
    for (const code of changes) {
      const out = withCodeBlock(m, n, code), want = before.slice();
      want[n] = code.replace(/\r\n?/g, "\n");
      check(JSON.stringify(codes(out)) === JSON.stringify(want), `${JSON.stringify(m)} #${n} = ${JSON.stringify(code)} gave ${JSON.stringify(codes(out))} from ${JSON.stringify(out)}`);
      check(messageParts(out).filter(isCodePart).every((p) => p.closed), `closed after: ${JSON.stringify(out)}`);
      check(words(out) === words(m), `words kept: ${JSON.stringify(m)} -> ${JSON.stringify(out)}`);
    }
  }
}
check(withCodeBlock("no code here", 0, "x") === null, "no block to write");

console.log(`${checks} checks, ${fails} failed`);
process.exit(fails ? 1 : 0);
