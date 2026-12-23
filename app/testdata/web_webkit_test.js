// Run by web_window_test.go with Node: the page in WebKit (Chimera's own window, Safari). Its scripts load there, down to
// the one macOS 13 came with; webkit.js touches nothing in Chrome or on a phone, and there it gives lines the nearest
// whole height, a click its focus and what scrolls your place, as Chrome does.
"use strict";
const fs = require("fs"), path = require("path");
const web = path.join(__dirname, "..", "web"), read = (f) => fs.readFileSync(path.join(web, f), "utf8");
let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; if (fails < 30) console.log(`FAIL: ${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };

// WebKit before 16.4 refuses a whole script for one lookbehind in it.
const files = fs.readdirSync(web, { recursive: true }).map(String).filter((f) => /\.(js|html)$/.test(f));
same(files.length > 12, true, `the page's files: ${files}`);
for (const f of [...files, "../viewer3d.html"]) same((read(f).match(/\(\?<[=!]/g) || []).length, 0, `${f}: a lookbehind`);

// The two that had one do as they did: here is each as it was, on every kind of line the characters can make.
const cells = new Function(`return ${/const cells = (\(r\) => .*?);(?: \/\/.*)?$/m.exec(read("app.js"))[1]};`)();
const cellsWere = (r) => r.trim().replace(/^\|/, "").replace(/\|$/, "").split(/(?<!\\)\|/).map((c) => c.trim().replace(/\\\|/g, "|"));
const vars = /for \(const m of s\.matchAll\((\/.*?\/g)\)\) \{ if \(m\[0\] === "\\\\\$"\) continue;/.exec(read("highlight.js"))[1];
const varsNow = (s) => [...s.matchAll(new Function(`return ${vars};`)())].filter((m) => m[0] !== "\\$").map((m) => [m.index, m[0]]);
const varsWere = (s) => [...s.matchAll(/(?<!\\)\$(?:\w+|\{[^}\n]*\}|[#?@*!$-])/g)].map((m) => [m.index, m[0]]);
let seed = 7;
const some = (n) => (seed = (seed * 1103515245 + 12345) % 2147483648, Math.floor(seed / 65536) % n);
for (let i = 0; i < 60000; i++) {
  const line = Array.from({ length: some(14) }, () => "|| \\\\$a{}#-\n"[some(12)]).join("");
  same(cells(line), cellsWere(line), `cells of ${JSON.stringify(line)}`);
  same(varsNow(line), varsWere(line), `variables in ${JSON.stringify(line)}`);
}

// webkit.js. A stylesheet is a list of rules with their declarations, as a browser reads them.
class CSSStyleRule { constructor(sel, decl) { this.sel = sel; this.style = style(decl); } }
function style(decl) {
  const m = new Map(Object.entries(decl).map(([k, v]) => [k, [v.replace(" !important", ""), v.includes("!important") ? "important" : ""]]));
  return { getPropertyValue: (k) => (m.get(k) || [""])[0], getPropertyPriority: (k) => (m.get(k) || ["", ""])[1], setProperty: (k, v, p = "") => m.set(k, [v, p]), out: () => Object.fromEntries([...m].map(([k, [v, p]]) => [k, v + (p ? " !" + p : "")])) };
}
// The rest of a browser, as much of it as webkit.js touches. `quiet`: whether it can leave a focus ring out when asked;
// `anchors`: whether it keeps your place in what scrolls by itself, as Chrome does.
function browser(userAgent, hostname, { sheets = [], quiet = true, anchors = false, boxes = {} } = {}) {
  const b = { classes: [], on: {}, loaded: [], focused: [], frames: [], later: [], sizes: [], kids: [], styles: {} };
  class HTMLElement { focus(o) { if (quiet && o) o.focusVisible; b.focused.push([this.name, o]); b.document.activeElement = this; } }
  b.HTMLElement = HTMLElement;
  b.document = {
    documentElement: { classList: { add: (c) => b.classes.push(c) } }, get styleSheets() { return sheets; }, createElement: () => new HTMLElement(), body: {}, activeElement: null,
    addEventListener: (k, f) => (k === "DOMContentLoaded" ? b.loaded.push(f) : (b.on["document " + k] = f)), scrollingElement: boxes.page, querySelector: (q) => boxes[q],
  };
  b.window = {};
  const seen = (into) => class { constructor(f) { this.f = f; this.of = new Set(); into.push(this); } observe(n) { this.of.add(n); this.list = n; } unobserve(n) { this.of.delete(n); } };
  const given = {
    navigator: { userAgent }, location: { hostname }, document: b.document, window: b.window, CSSStyleRule, HTMLElement, CSS: { supports: (k) => k === "overflow-anchor" && anchors },
    addEventListener: (k, f) => { b.on[k] = f; }, ResizeObserver: seen(b.sizes), MutationObserver: seen(b.kids), requestAnimationFrame: (f) => b.frames.push(f), setTimeout: (f) => b.later.push(f), getComputedStyle: (e) => ({ position: e.position || "static" }),
  };
  b.focused.length = 0;
  new Function(...Object.keys(given), "with (window) {" + read("webkit.js") + "\n}")(...Object.values(given));
  b.focused.length = 0; b.document.activeElement = b.document.body;
  return b;
}
const run = (userAgent, hostname, sheets) => browser(userAgent, hostname, { sheets, boxes: {} }).classes;
const AGENTS = {
  window: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.2 Safari/605.1.15 Chimera/1.3.0",
  linux: "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15 Chimera/1.3.0",
  chrome: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/147.0.0.0 Safari/537.36",
  edge: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/147.0.0.0 Safari/537.36 Edg/147.0.0.0",
  hidden: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) HeadlessChrome/147.0.0.0 Safari/537.36",
  firefox: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:140.0) Gecko/20100101 Firefox/140.0",
  phone: "Mozilla/5.0 (iPhone; CPU iPhone OS 26_2 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.2 Mobile/15E148 Safari/604.1",
};
const sheet = () => [{ cssRules: [new CSSStyleRule("body", { "font-size": "14px", "line-height": "1.5" }), new CSSStyleRule(".code", { font: "12px var(--mono)" })] }];
for (const [who, host, want] of [["window", "127.0.0.1", 1], ["linux", "127.0.0.1", 1], ["window", "localhost", 1], ["chrome", "127.0.0.1", 0], ["edge", "127.0.0.1", 0], ["hidden", "127.0.0.1", 0], ["firefox", "127.0.0.1", 0], ["phone", "192.0.2.7", 0], ["phone", "studio.local", 0]]) {
  const s = sheet(), was = JSON.stringify(s.map((x) => x.cssRules.map((r) => r.style.out())));
  same(run(AGENTS[who], host, s), want ? ["webkit"] : [], `${who} at ${host}`);
  same(JSON.stringify(s.map((x) => x.cssRules.map((r) => r.style.out()))) !== was, !!want, `${who} at ${host}: its stylesheets`);
}
const line = (n) => `round(${n}em - .05px, 1px)`;
const cases = [
  [{ "line-height": "1.62" }, { "line-height": "var(--line)", "--line": line("1.62") }, "a height as a number"],
  [{ "font-size": "12.5px" }, { "font-size": "12.5px", "line-height": "var(--line)" }, "a size alone: the height handed down, worked out for this size"],
  [{ "font-size": ".95em", color: "red" }, { "font-size": ".95em", color: "red", "line-height": "var(--line)" }, "a size by its parent's"],
  [{ "line-height": "16px" }, { "line-height": "var(--line)", "--line": "16px" }, "whole pixels"],
  [{ "line-height": "0" }, { "line-height": "var(--line)", "--line": "0" }, "none at all"],
  [{ "line-height": "1", "font-size": "13px" }, { "line-height": "var(--line)", "font-size": "13px", "--line": line("1") }, "both"],
  [{ font: "500 11.5px/1.4 var(--mono)" }, { font: "500 11.5px/1.4 var(--mono)", "--line": line("1.4"), "line-height": "var(--line)" }, "in one word with a height"],
  [{ font: "12px var(--mono)" }, { font: "12px var(--mono)", "--line": "normal", "line-height": "var(--line)" }, "in one word without: the font's own"],
  [{ font: "inherit", "font-size": "inherit", "line-height": "inherit" }, { font: "inherit", "font-size": "inherit", "line-height": "var(--line)", "--line": "inherit" }, "everything from its parent, as a browser spells it out"],
  [{ "font-size": "12px !important" }, { "font-size": "12px !important", "line-height": "var(--line)" }, "an important size doesn't make its height important"],
  [{ "line-height": "1.3 !important" }, { "line-height": "var(--line) !important", "--line": line("1.3") }, "an important height stays so"],
  [{ "line-height": "var(--line)" }, { "line-height": "var(--line)" }, "webkit.css's own"],
  [{ color: "red" }, { color: "red" }, "neither"],
];
const rules = cases.map(([decl]) => new CSSStyleRule("", decl));
run(AGENTS.window, "127.0.0.1", [{ cssRules: rules.slice(0, 5) }, { cssRules: [{ cssRules: rules.slice(5, 9) }, { style: { getPropertyValue() { throw new Error("a font face isn't a rule of the page's"); } } }, { cssRules: [{ cssRules: rules.slice(9) }] }] }]);
cases.forEach(([, want, what], i) => same(rules[i].style.out(), want, what));
same(run(AGENTS.window, "127.0.0.1", [{ get cssRules() { throw new Error("SecurityError"); } }]), ["webkit"], "a sheet that can't be read doesn't stop the page");

// On paper the page is as it is in a window up to 900 px wide, whatever the window's width (Chrome goes by the paper's);
// and the words WebKit would make paler there have the colours Chrome makes of the page's own.
{
  const at = (mediaText) => { const got = []; run(AGENTS.window, "127.0.0.1", [{ cssRules: [{ cssRules: [], media: { mediaText, appendMedium: (m) => got.push(m) } }] }]); return got; };
  same(["(max-width: 1180px)", "(max-width: 900px)", "(max-width: 760px)", "(max-width: 640px)", "(prefers-reduced-motion: reduce)", "(hover: none)", "screen and (min-width: 901px)"].map((m) => at(m).join()), ["print", "print", "print", "", "", "", ""], "the narrow window's rules, on paper too");
  same([...read("webkit.css").matchAll(/@media ([^{]*min-width[^{]*?) *\{/g)].filter((m) => !m[1].startsWith("screen and ")).map((m) => m[1]), [], "a wide window's rules are for a screen");
  const dark = (hex) => { const c = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16)), v = Math.max(...c) / 255; return "#" + c.map((x) => Math.round(x * (v - .33) / v).toString(16).padStart(2, "0")).join(""); };
  const paper = read("webkit.css").split("@media print {")[1], set = (css, re) => (re.exec(css) || [])[1];
  for (const k of ["--pewter", "--amber", "--brick"]) same(set(paper, new RegExp(k + ": (#\\w+);")), dark(set(read("app.css"), new RegExp("\\n  " + k + ": *(#\\w+);"))), k + " on paper");
  for (const k of ["warm", "hot"]) { const re = new RegExp("\\.reading\\." + k + " \\.chi \\{ color: (#\\w+);"); same(set(paper, re), dark(set(read("pixels.css"), re)), "a computer's load on paper: " + k); }
}

// A click leaves the keyboard on what was clicked, without a ring round it, and so does what it moves the keyboard to.
{
  const b = browser(AGENTS.window, "127.0.0.1"), make = (name, over = {}) => Object.assign(new b.HTMLElement(), { name, ring: false, box: false, disabled: false, contains: (o) => o === b.document.activeElement && !!over.holds, matches(q) { return q === ":focus-visible" ? this.ring : this.box; }, closest() { return this; } }, over);
  const click = (t, over = {}) => { b.focused.length = 0; b.on.click({ isTrusted: true, detail: 1, target: t, ...over }); return b.focused.map(([n, o]) => [n, o]); };
  const quietly = { preventScroll: true, focusVisible: false }, save = make("Save"), box = make("a text box", { box: true });
  same(click(save), [["Save", quietly]], "a button that's clicked");
  same(click(make("Save"), { detail: 0 }), [], "one pressed with Space or Enter: it has the keyboard already");
  same(click(make("Save"), { isTrusted: false }), [], "one the page clicks itself");
  same(click(make("off", { disabled: true })), [], "one that's off");
  same(click(make("nothing", { closest: () => null })), [], "a click beside everything");
  same(click(make("Send", { holds: true })), [], "what has the keyboard in it already");
  same(click(make("Share", { closest: () => ({ control: make("its switch") }) })), [["its switch", quietly]], "a switch's words");
  const press = (t) => { b.focused.length = 0; b.on.mousedown({ target: t }); const at = b.focused.length; b.later.splice(0).forEach((f) => f()); return [at, b.focused.map(([n, o]) => [n, o])]; };
  same(press(make("Window", { type: "range" })), [0, [["Window", quietly]]], "a slider has the keyboard as soon as it's pressed, once WebKit has taken it from where it was: moved, it can slip from under the mouse and get no click");
  same([press(make("Window", { type: "range", disabled: true })), press(save)], [[0, []], [0, []]], "one that's off, and a button: not at the press");
  const moved = (from, to, o) => { b.document.activeElement = from; b.focused.length = 0; to.focus(o); return b.focused[0]; };
  same(moved(save, make("a menu's first line")), ["a menu's first line", { focusVisible: false }], "moved on from a clicked button: no ring");
  same(moved(save, make("a line"), { preventScroll: true }), ["a line", { focusVisible: false, preventScroll: true }], "with what else was asked for kept");
  same(moved(make("Save", { ring: true }), make("a line")), ["a line", undefined], "moved on from one the keyboard went to: WebKit's own ring");
  same(moved(save, box), ["a text box", undefined], "a box you type in always has its ring");
  same(moved(b.document.body, make("a dialog's button")), ["a dialog's button", undefined], "from nowhere: WebKit decides");
  same(typeof browser(AGENTS.window, "127.0.0.1", { quiet: false }).on.click, "undefined", "a WebKit that can't leave the ring out is left alone");
}

// The Return that ends a word being composed isn't the page's.
{
  const pressed = (keyCode) => { let heard = true; browser(AGENTS.window, "127.0.0.1").on.keydown({ key: "Enter", isComposing: false, keyCode, stopImmediatePropagation() { heard = false; } }); return heard; };
  same([pressed(229), pressed(13)], [false, true], "a Return that ends a word, and one that sends");
}

// A slider's line, coloured up to its knob.
{
  const b = browser(AGENTS.window, "127.0.0.1"), set = [], slider = (min, max, value) => { const at = {}; return { type: "range", min, max, value, style: { getPropertyValue: (k) => at[k] || "", setProperty: (k, v) => { at[k] = v; set.push(v); } } }; };
  for (const [r, want] of [[slider("0", "7", "0"), "0"], [slider("0", "7", "7"), "1"], [slider("5", "95", "50"), "0.5"], [slider("", "", "25"), "0.25"], [slider("0", "0", "0"), "0"], [slider("0", "3", "1"), "0.3333"]]) { b.window.rangeFill(r); same(set.pop(), want, `a slider at ${r.value} of ${r.min}..${r.max}`); b.window.rangeFill(r); same(set.length, 0, "and nothing written when it hasn't moved"); }
  b.on.input({ target: slider("0", "10", "4") }); same(set.pop(), "0.4", "a slider as it's dragged");
  b.on.input({ target: { type: "text" } }); same(set.length, 0, "a box typed in isn't one");
}

// Where you are in something that scrolls stays put. A part is its height, or the parts in it, one under another.
class Part {
  constructor(name, h, over = {}) { Object.assign(this, { name, nodeType: 1, children: Array.isArray(h) ? h : [], h: Array.isArray(h) ? 0 : h, x: 0, hidden: false }, over); this.children.forEach((c) => { c.parentNode = this; }); }
  get height() { return this.hidden ? 0 : this.h + this.children.reduce((n, c) => n + c.height, 0); }
  get isConnected() { let n = this; while (n.parentNode) n = n.parentNode; return n instanceof Box; }
  getClientRects() { let n = this; while (n) { if (n.hidden) return []; n = n.parentNode; } return [1]; }
  getBoundingClientRect() { let y = 0, n = this; while (n.parentNode) { for (const c of n.parentNode.children) { if (c === n) break; y += c.height; } n = n.parentNode; } const top = n.top - n.scrollTop + y; return { top, bottom: top + this.height, height: this.height, left: this.x }; }
}
class Box extends Part {
  constructor(parts, clientHeight, top) { super("box", parts, { clientHeight, top }); this.at = 0; this.on = {}; this.pages = []; }
  getElementsByClassName(k) { return k === "preview" ? this.pages : []; }
  get scrollHeight() { return Math.max(this.height, this.clientHeight); }
  get scrollTop() { return (this.at = Math.max(0, Math.min(this.at, this.scrollHeight - this.clientHeight))); } // (a browser does this at the next layout)
  set scrollTop(v) { this.at = v; }
  getBoundingClientRect() { return this.scrollable ? super.getBoundingClientRect() : { top: this.top }; }
  addEventListener(k, f) { this.on[k] = f; }
}
const chat = (over = {}) => {
  const none = new Box([], 10, 0), parts = [new Part("a question", 60), new Part("a reply", [new Part("its words", 300), new Part("its picture", 0), new Part("more words", 200)]), new Part("a question", 60), new Part("the last reply", [new Part("a bar", 40, { position: "sticky" }), new Part("its first words", 200), new Part("its last words", 400)])];
  const box = new Box(parts, 500, 90), b = browser(AGENTS.window, "127.0.0.1", { boxes: { page: none, main: none, "#messages": box, "#chat-tree": none, ".rail-body": none }, ...over });
  b.loaded.forEach((f) => f());
  const i = b.sizes.findIndex((o) => o.of.has(parts[0])), drawn = () => { b.sizes[i].f(); b.frames.splice(0).forEach((f) => f()); };
  return { b, box, parts, sizes: b.sizes[i], kids: b.kids[i], scroll: (y) => { box.scrollTop = y; box.on.scroll(); b.frames.splice(0).forEach((f) => f()); }, drawn, seen: (p) => p.getBoundingClientRect().top };
};
{
  const c = chat(); c.scroll(1e9); const last = c.parts[3].children[2], was = c.seen(last), at = c.box.scrollTop;
  c.parts[1].children[1].h = 512; c.drawn();
  same([c.seen(last), c.box.scrollTop - at], [was, 512], "a chat at its end, once a picture further up has come in");
  last.h += 300; c.drawn(); same([c.seen(last), c.box.scrollTop - at], [was, 512], "what grows below moves nothing");
  c.parts[1].children[1].h = 100; c.drawn(); same(c.seen(last), was, "one that shrinks");
}
{
  const c = chat(), first = new Part("something new", 90); c.scroll(0); c.box.children.unshift(first); first.parentNode = c.box; c.kids.f([{ addedNodes: [first], removedNodes: [] }]); c.drawn();
  same(c.box.scrollTop, 0, "at the very top you stay at the top");
  c.box.children.shift();
  c.scroll(760); const p = c.parts[1].children[2]; // in the middle of a reply: what begins in view is in it
  const was = c.seen(p); c.parts[1].children[1].h = 80; c.drawn(); same(c.seen(p), was, "in the middle of a long reply, the part of it you're at");
}
{
  // A reply that's written: it grows and the chat goes to its end with it, in one frame and before the scroll is told.
  const c = chat(), last = c.parts[3].children[2], end = () => c.box.scrollHeight - c.box.clientHeight; c.scroll(1e9);
  for (const more of [30, 1570, 4]) { last.h += more; c.box.scrollTop = c.box.scrollHeight; c.drawn(); same(c.box.scrollTop, end(), `a chat that follows its reply, ${more} px longer`); }
  c.parts[1].children[1].h = 512; c.box.scrollTop = c.box.scrollHeight; c.drawn(); same(c.box.scrollTop, end(), "and when a picture further up came in with it");
  const was = c.seen(last); c.parts[1].children[1].h = 700; c.drawn(); same(c.seen(last), was, "your place there is kept from then on");
  last.h -= 200; c.drawn(); same(c.box.scrollTop, end(), "one that got shorter ends where it ends");
  last.h += 5; c.box.scrollTop = 0; c.drawn(); same(c.box.scrollTop, 0, "what goes back to its top is left there");
}
{
  const c = chat(); c.scroll(630); const words = c.parts[3].children[1]; // the last reply begins just above: its bar stays at the top whatever happens, so its words count
  const was = c.seen(words); c.parts[3].children[0].h = 90; c.drawn(); same([was > 90, c.seen(words)], [true, was], "a bar that stays at the top isn't what's held on to");
}
{
  const c = chat(); c.scroll(600); c.parts[1].children[1].h = 200; c.parts[2].x = 400; c.drawn(); same(c.box.scrollTop, 600, "a part that went to another column isn't followed");
}
{
  const c = chat(), more = new Part("a new reply", 700); c.scroll(1e9);
  c.box.children.push(more); more.parentNode = c.box; c.kids.f([{ addedNodes: [more], removedNodes: [] }]); same(c.sizes.of.has(more), true, "what's added is looked at too");
  c.box.children.pop(); more.parentNode = null; c.kids.f([{ addedNodes: [], removedNodes: [more] }]); same(c.sizes.of.has(more), false, "and what's gone no more");
  const moved = c.parts[0]; c.kids.f([{ addedNodes: [], removedNodes: [moved] }]); same(c.sizes.of.has(moved), true, "but one that's only been moved is");
}
{
  // Another chat: drawn anew, put at its end, and its picture is there before the next frame (what waits for one goes first, then the sizes).
  const c = chat(), frame = () => { c.b.frames.splice(0).forEach((f) => f()); c.sizes.f(); }, below = () => c.box.scrollHeight - c.box.clientHeight - c.box.scrollTop;
  const open = (y, taller = 0) => {
    const pic = new Part("its picture", 0), older = new Part("an older reply", 400), parts = [older, new Part("a question", 300), new Part("a reply", [new Part("its words", 200), pic, new Part("its last words", 300)])];
    c.box.children.forEach((n) => { n.parentNode = null; }); c.box.children = parts; parts.forEach((n) => { n.parentNode = c.box; });
    c.box.scrollTop = y; c.box.scrollTop; c.box.clientHeight -= taller; c.kids.f([{ addedNodes: parts, removedNodes: [] }]); c.box.on.scroll();
    return { pic, older };
  };
  c.scroll(300);
  let { pic } = open(1e9); pic.h = 512; frame(); same(below(), 0, "a chat opened at its end is still there with its picture");
  pic.h = 700; frame(); same(below(), 0, "and when more comes in later");
  c.b.on.wheel(); const top = c.box.scrollTop; pic.h = 900; frame(); same([c.box.scrollTop, below()], [top, 200], "but once you've turned the wheel it's yours: what grows in view pushes the rest down");
  ({ pic } = open(1e9, 30)); pic.h = 512; frame(); same(below(), 0, "so it is when the message box has become taller meanwhile"); c.box.clientHeight += 30;
  ({ pic } = open(1e9)); c.box.scrollTop = 60; pic.h = 512; c.sizes.f(); same(c.box.scrollTop, 60, "and where the page itself goes from there is left alone, before it's heard of too: a message you looked for");
  pic.h = 700; frame(); same(c.box.scrollTop, 60, "then as well");
  const { older } = open(540), was = c.seen(c.box.children[1]); older.h += 300; frame();
  same([c.seen(c.box.children[1]) - was, c.box.scrollTop], [0, 840], "one that's put back further up keeps what you were reading, though it grew before it was drawn");
}
{
  // A chat whose last reply holds a page: opened at its end, and the page opens by itself where its code was. It's seen
  // from where it begins, as in Chrome, though a video further up finds its real height in the same frame.
  for (const taller of [0, 160]) {
    const c = chat(), video = new Part("a video", 320), code = new Part("its code", [new Part("line 1", 200), new Part("line 2", 200)]), shown = new Part("the page", 666, { hidden: true });
    const block = new Part("the page's block", [new Part("its head", 34), code, shown]), parts = [new Part("a reply", [video]), new Part("a question", 60), new Part("the last reply", [new Part("its words", 40), block, new Part("its last line", 150)])];
    c.box.children.forEach((n) => { n.parentNode = null; }); c.box.children = parts; parts.forEach((n) => { n.parentNode = c.box; });
    c.box.scrollTop = 1e9; c.box.scrollTop; c.kids.f([{ addedNodes: parts, removedNodes: [] }]); c.box.on.scroll(); c.b.frames.splice(0).forEach((f) => f());
    const was = c.seen(block), below = () => c.box.scrollHeight - c.box.clientHeight - c.box.scrollTop;
    same(below(), 0, "a chat with a page in its last reply is opened at its end");
    code.hidden = true; shown.hidden = false; c.box.pages.push(shown); video.h += taller; c.sizes.f();
    same([c.seen(block), below()], [was, 266], "and the page is seen from where it begins, with a video above it " + taller + " px taller");
    video.h += 90; c.sizes.f(); same([c.seen(block), below()], [was, 266], "what grows further up later moves nothing");
  }
}
{
  // The page: sections one at a time. You're 700 px down one, look at a short one, and come back.
  const long = new Part("Library", [new Part("styles", 600), new Part("skills", 1400)]), short = new Part("Activity", [new Part("a line", 520)], { hidden: true });
  const page = new Box([long, short], 500, 0), none = new Box([], 10, 0), b = browser(AGENTS.window, "127.0.0.1", { boxes: { page, main: page, "#messages": none, "#chat-tree": none, ".rail-body": none } });
  b.loaded.forEach((f) => f());
  const o = b.sizes.find((x) => x.of.has(long)), look = () => { b.on["document scroll"](); b.frames.splice(0).forEach((f) => f()); };
  page.scrollTop = 700; look();
  long.hidden = true; short.hidden = false; same(page.scrollTop, 20, "a shorter section can't be as far down"); o.f(); look();
  long.hidden = false; short.hidden = true; o.f(); same(page.scrollTop, 700, "back in the first, you're where you were"); look();
  long.hidden = true; short.hidden = false; same(page.scrollTop, 20, "there again"); o.f(); look();
  long.children.forEach((n) => { n.parentNode = null; });
  long.children = [new Part("styles, drawn again", 700), new Part("skills, drawn again", 1400)]; long.children.forEach((n) => { n.parentNode = long; });
  long.hidden = false; short.hidden = true; o.f(); same(page.scrollTop, 700, "and as far down it when it was drawn again meanwhile");
  const other = new Part("Models", [new Part("a list", 900), new Part("another", 1500)], { hidden: true }); page.children.push(other); other.parentNode = page;
  long.hidden = true; other.hidden = false; o.f(); page.scrollTop = 300; look();
  long.hidden = false; other.hidden = true; o.f(); page.scrollTop = 700; look();
  long.hidden = true; other.hidden = false; o.f(); same(page.scrollTop, 700, "a third one, as long: where you once were in it counts no more");
}
same(browser(AGENTS.window, "127.0.0.1", { anchors: true }).loaded.length, 0, "a WebKit that keeps your place by itself is left to it");

// A round choice's size is webkit.css's only where the page gives it none (big-models.css: bigger ones for the drives).
const sized = [...read("webkit.css").replace(/\/\*[\s\S]*?\*\//g, "").matchAll(/([^{}]+)\{([^}]*)\}/g)].filter(([, sel, d]) => sel.includes('type="radio"') && /(?:^|[\s;])(?:width|height|margin):/.test(d)).map(([, sel]) => sel.trim());
same([sized.length > 0, sized.filter((sel) => !/^:where\(.*\)$/.test(sel))], [true, []], "a round choice's size");
same(/input\[type="radio"\]\) \{ flex: none;/.test(read("webkit.css")), true, "a round choice stays round beside words that wrap: drawn here, it has no width of its own to keep");

// Where it stands: after every stylesheet, in the head, so nothing is drawn first.
const html = read("index.html"), at = html.indexOf('<script src="webkit.js"></script>');
same([at > html.lastIndexOf('<link rel="stylesheet"'), at < html.indexOf("</head>"), html.indexOf('href="webkit.css"') > html.indexOf('href="pixels.css"')], [true, true, true], "in the head, after the stylesheets");
// And webkit.css counts nowhere else.
for (const sel of read("webkit.css").replace(/\/\*[\s\S]*?\*\//g, "").replace(/@(?:supports|media)[^{]*\{/g, "").split(/\{[^}]*\}/).flatMap((s) => s.split(/,(?![^(]*\))/)).map((s) => s.replace(/[}\s]+/g, " ").trim()).filter((s) => s && !s.startsWith("@counter-style "))) {
  same(/^(:where\()?html\.webkit\b/.test(sel), true, `webkit.css: ${sel}`);
}

console.log(`${checks - fails} of ${checks} checks passed`);
if (fails) process.exit(1);
