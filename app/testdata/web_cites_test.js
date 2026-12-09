// Run by docs_test.go with Node. A reply's citations on the page (web/app.js): citesIn, what
// "From your docs:" lists until the saved reply says, and citeChips, the [1] chips among its
// words, read only its words outside its code, as docCites does on the server (replyProse): a
// script's a[1] cites nothing, in a fence (one left open runs to the end), in inline code or in a
// page written out without a fence, finished or not (Dec 8: a game's dither matrix was read as
// [0], [8], [10] …). Given a file of the server's readings (docs_test.go), the page's match them.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const escLine = app.split("\n").find((l) => l.startsWith("const esc = "));
const mdFrom = app.indexOf("// ---------- markdown ----------"), mdTo = app.indexOf("// ---------- code blocks ----------");
const citeFrom = app.indexOf("function expandCite("), citeTo = app.indexOf("function fillDocsCited(");
if (!escLine || mdFrom < 0 || mdTo < mdFrom || citeFrom < 0 || citeTo < citeFrom) throw new Error("app.js has moved: the parts this check reads aren't where it looks");

// Just enough of a page for citeChips: md()'s HTML as elements and words, a walker over the
// words in order, and the chips it puts among them.
const NodeFilter = { SHOW_TEXT: 4, FILTER_ACCEPT: 1, FILTER_REJECT: 2, FILTER_SKIP: 3 };
const unesc = (s) => s.replace(/&(amp|lt|gt|quot|#39);/g, (_, e) => ({ amp: "&", lt: "<", gt: ">", quot: '"', "#39": "'" }[e]));
class TextNode {
  constructor(data) { this.data = data; this.parentElement = null; }
  replaceWith(...nodes) { const kids = this.parentElement.childNodes; kids.splice(kids.indexOf(this), 1, ...adopt(this.parentElement, nodes)); }
  splitText(at) {
    const rest = new TextNode(this.data.slice(at)), kids = this.parentElement.childNodes;
    this.data = this.data.slice(0, at);
    kids.splice(kids.indexOf(this) + 1, 0, ...adopt(this.parentElement, [rest]));
    return rest;
  }
}
class Elem {
  constructor(tag, cls = "") { this.tagName = tag.toUpperCase(); this.className = cls; this.childNodes = []; this.parentElement = null; this.dataset = {}; }
  append(...nodes) { this.childNodes.push(...adopt(this, nodes)); }
  set textContent(s) { this.childNodes = adopt(this, [String(s)]); }
  get textContent() { return this.childNodes.map((n) => (n instanceof TextNode ? n.data : n.textContent)).join(""); }
  closest(sel) {
    const sels = sel.split(",").map((s) => s.trim());
    for (let e = this; e; e = e.parentElement) if (sels.some((s) => (s[0] === "." ? e.className.split(/\s+/).includes(s.slice(1)) : e.tagName === s.toUpperCase()))) return e;
    return null;
  }
}
const adopt = (parent, nodes) => nodes.flatMap((n) => (n.fragment ? n.childNodes : [typeof n === "string" ? new TextNode(n) : n])).map((n) => { n.parentElement = parent; return n; });
const document = {
  createElement: (tag) => new Elem(tag),
  createDocumentFragment: () => Object.assign(new Elem("#fragment"), { fragment: true }),
  createTreeWalker(root, what, filter) {
    const all = [], visit = (e) => { for (const n of e.childNodes) if (n instanceof TextNode) all.push(n); else visit(n); };
    visit(root);
    let i = -1;
    return {
      currentNode: root,
      nextNode() {
        while (++i < all.length) {
          const ok = !filter ? NodeFilter.FILTER_ACCEPT : typeof filter === "function" ? filter(all[i]) : filter.acceptNode(all[i]);
          if (ok === NodeFilter.FILTER_ACCEPT) return (this.currentNode = all[i]);
        }
        return null;
      },
    };
  },
};
// md()'s HTML (its words escaped, so a "<" starts a tag of its own) as elements and words.
const VOID = new Set(["br", "hr", "img", "input", "wbr"]);
function parse(html) {
  const root = new Elem("div", "body");
  let cur = root;
  for (const m of html.matchAll(/<(\/?)([a-zA-Z][\w-]*)([^>]*)>|([^<]+)/g)) {
    if (m[4] !== undefined) { cur.append(unesc(m[4])); continue; }
    if (m[1]) { for (let e = cur; e; e = e.parentElement) if (e.tagName === m[2].toUpperCase()) { cur = e.parentElement; break; } continue; }
    const el = new Elem(m[2], unesc((m[3].match(/\bclass="([^"]*)"/) || [])[1] || ""));
    cur.append(el);
    if (!VOID.has(m[2].toLowerCase())) cur = el;
  }
  return root;
}

let HITS = [];
const page = new Function("document", "NodeFilter", "prevHits", "docWhere",
  escLine + '\nfunction codeBlock(code) { return `<div class="code"><pre><code>${esc(code)}</code></pre></div>`; }\n' +
  app.slice(mdFrom, mdTo) + "\n" + app.slice(citeFrom, citeTo) + "\nreturn { md, citesIn, citeChips };")(document, NodeFilter, () => HITS, (h) => h.where);
HITS = [1, 2, 3, 4, 5, 6].map((k) => ({ where: `notes.md · Part ${k}` }));

let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };
const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);

// A reply drawn by md(), done or being written, with its chips: each one's number, "code n" for
// one inside code.
function drawn(text, live) {
  const body = parse(page.md(text, live ? { live: true } : {}));
  page.citeChips({}, body, text);
  const chips = [], visit = (e) => {
    for (const n of e.childNodes) {
      if (!(n instanceof Elem)) continue;
      if (n.className === "cite") chips.push(n.closest("pre, code") ? `code ${n.dataset.cite}` : n.dataset.cite);
      else visit(n);
    }
  };
  visit(body);
  return { body, chips };
}

// Six passages were given: [1] to [6].
const cases = [
  { what: "a page in a fence, as on Dec 8 (a dither matrix, array indexes, a shader's uniform)", cited: [1], chips: ["1"],
    text: ["`FullScreenQuad` isn't in the core `three` package, per [1]. The fix:", "", "```html", "<!DOCTYPE html>", "<html><body><script>",
      "const BAYER = [", "  [0, 8, 2, 10, 1, 9, 3, 11],", "  [12, 4, 14, 6, 13, 5, 15, 7],", "];", "const shader = `uniform int uBayer[16];`;",
      "const body = mats[1], start = path[0];", "</script></body></html>", "```", "", "Only the dither pass changed."].join("\n") },
  { what: "a fence left open (the reply cut off)", cited: [2], chips: ["2"],
    text: "Per [2], the loop needs a guard:\n\n```js\nfor (let i = 0; i < 9; i++) grid[1][i] = row[3];\n" },
  { what: "a ~~~ fence, and one of four backticks holding three", cited: [3, 6], chips: ["3", "6"],
    text: "Per [3]:\n\n~~~\nx = a[1]; y = b[4];\n~~~\n\n````md\n```\nnot its end [5]\n```\n````\nAnd [6]." },
  { what: "inline code", cited: [3], chips: ["3"], text: "Count from zero: `items[1]` is the second, `items[0]` the first [3]." },
  { what: "a page written out without a fence", cited: [4, 6], chips: ["4", "6"],
    text: "The page, as [4] shows:\n<!DOCTYPE html>\n<html><body><script>let a = b[2] + c[5];</script></body></html>\nAnd [6] for the rest." },
  { what: "one cut off before its end, drawn as words once the reply is done", cited: [1], chips: ["1"],
    text: "The page, as [1] shows:\n<!DOCTYPE html>\n<html><body><script>\nlet a = cells[1] + cells[2];\n" },
  { what: "one starting on the line that cites", cited: [2], chips: ["2"], text: "Here it is [2]: <!doctype html><html><body><script>x[3] = y[2];" },
  { what: "only its code has numbers: nothing (the saved reply has no citations, so the page reads them)", cited: [], chips: [],
    text: "Here's the fix:\n\n```js\nconst a = b[1];\n```\n" },
  { what: "words only, as before", cited: [2, 1, 3], chips: ["2", "1", "3"],
    text: "See [2] and [1, 3]; [9] isn't one, nor [a link](https://example.org) or [5](https://example.org/5)." },
];
for (const c of cases) {
  const got = page.citesIn(c.text, 6);
  check(same(got, c.cited), `${c.what}: read as citing ${JSON.stringify(got)}, not ${JSON.stringify(c.cited)}`);
  for (const live of [false, true]) {
    const { chips } = drawn(c.text, live);
    check(same(chips, c.chips), `${c.what}${live ? ", being written" : ""}: chips ${JSON.stringify(chips)}, not ${JSON.stringify(c.chips)}`);
  }
}
// The words where a page cut off starts stay as they were, after the chip before them.
const { body } = drawn("Here it is [2]: <!doctype html><html><body><script>x[3] = y[2];", false);
check(body.textContent === "Here it is 2: <!doctype html><html><body><script>x[3] = y[2];", `the words around the chip: ${JSON.stringify(body.textContent)}`);

// The server's readings of its own cases (docCites), when docs_test.go gives them: the same.
const server = process.argv[2] ? JSON.parse(fs.readFileSync(process.argv[2], "utf8")) : [];
for (const c of server) {
  const got = page.citesIn(c.text, c.n);
  check(same(got, c.cited || []), `${JSON.stringify(c.text)}: the page reads ${JSON.stringify(got)}, the server ${JSON.stringify(c.cited || [])}`);
}
check(!process.argv[2] || server.length > 0, "the server's readings were given, but none came");

console.log(`${checks} checks (${server.length} against the server's readings), ${fails} failed`);
if (fails) process.exit(1);
