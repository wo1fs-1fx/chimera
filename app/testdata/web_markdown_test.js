// Run by chat_page_test.go with Node. How the words of a reply are drawn (md() in web/app.js) where a model's Markdown
// is a little odd, and nothing may be lost or broken: links beside other marks, stars that are only stars, and code
// among the words, deeper in a list, beside its marker, in a quote or on a line of its own.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const escLine = app.split("\n").find((l) => l.startsWith("const esc = "));
const from = app.indexOf("// ---------- markdown ----------"), to = app.indexOf("// ---------- code blocks ----------"), end = app.indexOf("function codeText(block)");
if (!escLine || from < 0 || to < from || end < to) throw new Error("app.js has moved: the Markdown parts aren't where this check looks");
// A code block is drawn here as [its language #its number: its code], "…" at the end of one still open.
const { md } = new Function(escLine + "\nfunction codeBlock(code, lang, n, closed) { return `[${lang} #${n}: ${esc(code)}${closed ? \"\" : \"…\"}]`; }\n" + app.slice(from, to) + "\nreturn { md };")();
const { codeBlock } = new Function("highlightCode", "plural", "fmtNum", "PEOPLE_ICON", escLine + "\n" + app.slice(to, end) + "\nreturn { codeBlock };")((c) => c, (n, w) => `${n} ${w}s`, String, "");

let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };
const drawn = (src, opts) => md(src, opts).replaceAll(' target="_blank" rel="noopener noreferrer"', "");
const same = (src, want, opts) => { const got = drawn(src, opts); check(got === want, `${JSON.stringify(src)}\n   drew ${got}\n   not  ${want}`); };
const a = (url, words = url) => `<a href="${url}">${words}</a>`, U = "https://example.com";

// ---------- links ----------
same(`**Website: ${U}**`, `<p><strong>Website: ${a(U)}</strong></p>`);
same(`**${U}/a**, *${U}/b* and ~~old: ${U}/c~~`, `<p><strong>${a(U + "/a")}</strong>, <em>${a(U + "/b")}</em> and <del>old: ${a(U + "/c")}</del></p>`);
same(`He said "go to ${U}" [or ${U}/b].`, `<p>He said &quot;go to ${a(U)}&quot; [or ${a(U + "/b")}].</p>`);
same(`(see ${U}/foo) and ${U}/path_(with)_parens, or ${U}/a_b_c_d.`, `<p>(see ${a(U + "/foo")}) and ${a(U + "/path_(with)_parens")}, or ${a(U + "/a_b_c_d")}.</p>`);
same(`[Drive](${U}/wiki/Drive_(2011_film)) and [**it**](${U}/_x_/y_)`, `<p>${a(U + "/wiki/Drive_(2011_film)", "Drive")} and ${a(U + "/_x_/y_", "<strong>it</strong>")}</p>`);
same(`${U}/path_(a) and later_`, `<p>${a(U + "/path_(a)")} and later_</p>`); // the _ of its address and a later one aren't italics
same(`[**${U}/b**](${U}/a)`, `<p>${a(U + "/a", `<strong>${U}/b</strong>`)}</p>`); // one link, not one inside another
same(`${U}/?a=1&b=2 and ${U}/wiki/Rubik's_Cube and [mail](mailto:alex@example.com)`, `<p>${a(U + "/?a=1&amp;b=2")} and ${a(U + "/wiki/Rubik&#39;s_Cube")} and ${a("mailto:alex@example.com", "mail")}</p>`);
same(`Allow ${U}/* here`, `<p>Allow ${a(U + "/")}* here</p>`);
{
  const h = md(`[x](javascript:alert(1)) [y](${U}/"onmouseover="alert(1)) ${U}/"onmouseover="alert(1) <img src=x onerror=alert(1)>`);
  check(!/javascript:[^<]*">/.test(h) && !/<a [^>]*\son/.test(h) && !h.includes("<img"), `nothing in a link's words or address becomes the page's: ${h}`);
}

// ---------- stars, underscores and backticks ----------
same("2 * 3 * 4 = 24, and fill in _ _ _", "<p>2 * 3 * 4 = 24, and fill in _ _ _</p>");
same("**The *second* one** and ***both***, **a** *b* **c**", "<p><strong>The <em>second</em> one</strong> and <em><strong>both</strong></em>, <strong>a</strong> <em>b</em> <strong>c</strong></p>");
same("snake_case_name, _so_, __init__ and ** b **", "<p>snake_case_name, <em>so</em>, <strong>init</strong> and <strong> b </strong></p>");
same("`a*b*` and ``b`c`` and it`s", "<p><code>a*b*</code> and <code>b`c</code> and it`s</p>");

// ---------- code among the words ----------
same("- one:\n    ```JS\n    let a = 1;\n\n      let b = 2;\n    ```\n    then this\n- two", "<ul><li>one: [js #-1: let a = 1;\n\n  let b = 2;] then this</li><li>two</li></ul>");
same("1. a\n   - b\n     ```sh\n     ls\n     ```\n   - c\n2. d", "<ol><li>a<ul><li>b [sh #-1: ls]</li><li>c</li></ul></li><li>d</li></ol>");
same("1. ```bash\n   npm install\n   ```\n2. Start it:\n   ```bash\n   npm start\n   ```\n\nDone.", "<ol><li class=\"code-first\">[bash #-1: npm install]</li><li>Start it: [bash #-2: npm start]</li></ol><p>Done.</p>");
same("> Note:\n> ```js\n> let a = 1;\n> ```\n> end", "<blockquote><p>Note:</p>[js #-1: let a = 1;]<p>end</p></blockquote>");
same("Run:\n```npm install```\nThen make app.js:\n```js\nlet a = 1;\n```\nDone.\n```py\nx\n```", "<p>Run:<br><code>npm install</code><br>Then make app.js:</p>[js #-1: let a = 1;]<p>Done.</p>[py #1: x]");
// The reply's own blocks are what they were, with their numbers (an edit writes one back by it).
same("a\n```js\n1\n```\n- b\n  ```py\n  2\n  ```\n\n~~~\n3\n~~~", "<p>a</p>[js #0: 1]<ul><li>b</li></ul>[py #1: 2][ #2: 3]");
same("- cut off\n    ```sh\n    ls\n- next", "<ul><li>cut off [sh #-1: ls…]</li><li>next</li></ul>");
same("- cut off\n    ```sh\n    ls\n    more", "<ul><li>cut off [sh #-1: ls\nmore…]</li></ul>", { live: true });
same("- ```js\n  let a", "<ul><li class=\"code-first\">[js #-1: let a…]</li></ul>", { live: true });
same("- ``` opens a block\n- ``` closes it\n\n```\ncode\n```", "<ul><li>``` opens a block</li><li>``` closes it</li></ul>[ #0: code]"); // words about them are words
same("See https://example.com/docs/[id] for it, https://example.com/x[1], [https://example.com/a] and https://example.com/list?ids[].", `<p>See ${a(U + "/docs/[id]")} for it, ${a(U + "/x[1]")}, [https://example.com/a] and ${a(U + "/list?ids[]")}.</p>`); // a bracket it opened itself is its own
same("- a\n    ```js\n    1\n    ```\n- [x](https://example.com/\u00030\u0003) \u00020\u0002b", `<ul><li>a [js #-1: 1]</li><li>${a(U + "/0", "x")} 0b</li></ul>`); // the marks of what waits aside, in a reply itself
{ // it has neither a preview nor a request to Chimera in it: those are read from the reply's own blocks
  const page = "<!doctype html><html><body>hi</body></html>", ask = '[{"name":"knight","look":"tall"}]';
  check(codeBlock(page, "html", 0, true, {}).includes("data-preview") && !codeBlock(page, "html", -1, true, { among: true }).includes("data-preview"), "a page among the words is code");
  check(codeBlock(ask, "chimera-characters", 0, true, {}).includes("Asked Chimera") && !codeBlock(ask, "chimera-characters", -1, true, { among: true }).includes("Asked Chimera"), "a request among the words asks for nothing");
}

// ---------- tables ----------
same("| a | b |\n|---|---|\n| one<br>two | `<br>` |\n| <br> | x<BR/>y |", '<div class="table-wrap"><table><thead><tr><th>a</th><th>b</th></tr></thead><tbody><tr><td>one<br>two</td><td><code>&lt;br&gt;</code></td></tr><tr><td>&lt;br&gt;</td><td>x<br>y</td></tr></tbody></table></div>');

// ---------- a long odd line takes no time ----------
for (const s of ["**a ".repeat(20000), "`a``b ".repeat(12000), `${U}/(a `.repeat(6000), `${U}/${"a(b".repeat(20000)}`, "    ```\n".repeat(8000), "- ```js\n".repeat(4000)]) {
  const t = Date.now();
  md(s, { live: true });
  check(Date.now() - t < 2000, `${JSON.stringify(s.slice(0, 20))}… took ${Date.now() - t} ms`);
}

console.log(`${checks - fails} of ${checks} checks passed`);
if (fails) process.exit(1);
