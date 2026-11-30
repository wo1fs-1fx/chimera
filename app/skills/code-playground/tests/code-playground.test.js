// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const P = window.playground;
T.assert(P && ["read", "run", "stop", "load"].every((f) => typeof P[f] === "function") && P.SETTINGS && Array.isArray(P.EXAMPLES), "window.playground has its parts");
T.assert(getComputedStyle(document.body).backgroundColor === "rgb(16, 18, 21)", "the page is dark");
const tok = (n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim();
const lum = (hex) => {
  const v = hex.replace("#", "").match(/../g).map((x) => parseInt(x, 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2];
};
const contrast = (a, b) => { const [x, y] = [lum(tok(a)), lum(tok(b))].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
T.assert(contrast("--text", "--code") >= 7 && contrast("--muted", "--surface") >= 4.5 && contrast("--accent-ink", "--accent") >= 4.5, "text, muted text and the accent read");
T.assert(["--info", "--warn", "--error", "--result", "--muted"].every((c) => contrast(c, "--code") >= 4.5) && contrast("--code", "--error") >= 4.5, "every console colour reads on the console, and a marked line number on its red");

const $ = (s) => document.querySelector(s), ed = $("#code");
const rows = () => [...document.querySelectorAll("#out .row")].map((r) => r.className.replace("row ", "") + ": " + r.textContent);
const runIt = async (src) => { $("#out").textContent = ""; P.run(src); await T.until(() => !P.running, 5000, "the run never ended: " + src); return rows(); };

// The examples: text/plain blocks after the script, as written; the first is shown and ran on opening.
const blocks = [...document.querySelectorAll('script[type="text/plain"][data-example]')];
T.assert(P.EXAMPLES.length >= 3 && P.EXAMPLES.length === blocks.length && P.EXAMPLES.every((x, i) => x.name === blocks[i].dataset.example && x.code === P.read(blocks[i])), "an example a block, in order, named by its data-example");
T.assert([...$("#examples").options].map((o) => o.textContent).join() === P.EXAMPLES.map((x) => x.name).join(), "the picker lists them");
await T.until(() => !P.running && /^Done in \d+ ms$/.test($("#status").textContent), 5000, "the first example never finished: " + $("#status").textContent);
T.assert(ed.value === P.EXAMPLES[0].code && rows().length >= 2 && rows().every((r) => !r.startsWith("error")), "the first example is in the editor and ran on opening: " + rows().join(" | "));
const script = [...document.scripts].find((s) => !s.type && s.textContent.includes("function inWorker"));
T.assert(script && blocks.every((b) => script.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING), "the example blocks come after the script that reads them");
T.assert(blocks.every((b) => !b.checkVisibility()), "the blocks themselves show nothing");
// read() on a block as the HTML parser leaves it: only the first newline and the \ of <\/script> go (not a regex's <\/).
const raw = '\nconst who = "Ada", path = \'C:\\\\new\', re = /<\\/?b>/g;\nconsole.log(`Hi, ${who}! ${path}`, "<b>x</b>".replace(re, ""), "<\\/script>");\n';
const HI = 'const who = "Ada", path = \'C:\\\\new\', re = /<\\/?b>/g;\nconsole.log(`Hi, ${who}! ${path}`, "<b>x</b>".replace(re, ""), "</script>");\n';
const parsed = new DOMParser().parseFromString('<script type="text/plain" data-example="hi">' + raw + "</script><p>after</p>", "text/html");
T.assert(parsed.querySelector("script").textContent === raw && parsed.querySelector("p")?.textContent === "after", "the HTML parser keeps a block's text whole and ends it at its own tag");
T.assert(P.read(parsed.querySelector("script")) === HI, "read() gives the code as written: " + JSON.stringify(P.read(parsed.querySelector("script"))));
let got = await runIt(HI);
T.assert(got.join() === "log: Hi, Ada! C:\\new x </script>", "and it runs as written: " + got.join(" | "));

// The console: logs, info, warnings, errors, objects, await, a returned value.
got = await runIt('console.log("hi", 42, { a: [1, 2] }, null, undefined);\nconsole.info("note");\nconsole.warn("careful");\nconsole.error(new RangeError("bad"));\nawait new Promise((r) => setTimeout(r, 30));\nconst o = { n: 1 }; o.me = o;\nconsole.log("after await", new Set([1, 2]), new Map([["k", 1]]), 10n, o, function named() {});\nreturn { total: 7 };');
T.assert(got[0] === 'log: hi 42 {"a":[1,2]} null undefined' && got[1] === "info: note" && got[2] === "warn: careful" && got[3] === "error: RangeError: bad", "log, info, warn and error, with objects laid out: " + JSON.stringify(got.slice(0, 4)));
T.assert(got[4] === 'log: after await [1,2] {"k":1} 10n {"n":1,"me":"[Circular]"} ƒ named()' && got[5] === 'result: ← {"total":7}', "await at the top, sets, maps, bigints, a loop in an object, a function, and what it returns: " + JSON.stringify(got.slice(4)));
T.assert(/^Done in \d+ ms$/.test($("#status").textContent) && $("#stop").disabled, "it says it's done, and Stop rests");

got = await runIt('console.log({ name: "Ada Lovelace", born: 1815, works: ["notes on the Analytical Engine"], ok: true });');
T.assert(got[0] === 'log: {\n  "name": "Ada Lovelace",\n  "born": 1815,\n  "works": [\n    "notes on the Analytical Engine"\n  ],\n  "ok": true\n}', "a longer value is laid out over lines: " + JSON.stringify(got));

// Errors say their line, in the console and beside the code.
ed.value = "const list = [];\nconst avg = list.reduce((a, b) => a + b) / list.length;";
ed.dispatchEvent(new Event("input"));
got = await runIt(ed.value);
T.assert(got.length === 1 && got[0] === "error: TypeError: Reduce of empty array with no initial value (line 2)" && $("#gutter .bad")?.textContent === "2" && $("#status").textContent.startsWith("Stopped by an error"), "a thrown error, with its line, marked: " + got.join(" | "));
got = await runIt("const x = 1;\nlet = ;");
T.assert(got.length === 1 && got[0].startsWith("error: SyntaxError: ") && got[0].endsWith("(line 2)"), "a syntax error, with its line: " + got.join(" | "));
got = await runIt('throw "plain words";');
T.assert(got.join() === "error: Uncaught plain words (line 1)" || got.join() === "error: Uncaught plain words", "something thrown that isn't an Error: " + got.join(" | "));
$("#out").textContent = "";
P.run('setTimeout(() => { null.x; }, 20);\nconsole.log("set");');
await T.until(() => rows().some((r) => r.startsWith("error: TypeError")), 3000, "an error thrown later, from a timer, shows too");
T.assert(rows()[0] === "log: set" && rows().some((r) => r.startsWith("error: TypeError: Cannot read properties of null") && r.endsWith("(line 1)")), "an error from a timer, with its line: " + rows().join(" | "));

// Its code can't reach the page: no document, storage or parent.
got = await runIt("console.log(typeof document, typeof localStorage, typeof parent, typeof window);");
T.assert(got.join() === "log: undefined undefined undefined undefined", "the code runs apart from the page: " + got.join(" | "));

// A loop that never ends: the page stays free, Stop ends it, and so does the time limit.
$("#out").textContent = "";
P.run("let n = 0;\nwhile (true) n++;");
await T.wait(300);
const t1 = performance.now();
await T.frames(3);
T.assert(P.running && performance.now() - t1 < 500 && !$("#stop").disabled, "the page stays free while it runs");
await T.click("#stop");
T.assert(!P.running && rows().includes("sys: Stopped.") && $("#status").textContent === "Stopped", "Stop ends it: " + rows().join(" | "));
P.SETTINGS.timeLimit = 1;
$("#out").textContent = "";
P.run("for (;;) {}");
await T.until(() => !P.running, 3000, "the time limit never stopped it");
T.assert(rows().join() === "error: Stopped after 1 s: is there a loop that never ends?", "the time limit stops it: " + rows().join(" | "));
P.SETTINGS.timeLimit = 10;
got = await runIt("for (let i = 0; i < 5000; i++) console.log(i);");
T.assert(got.length <= 1001 && got.includes("sys: Over 2,000 lines: the rest isn't shown."), "a flood of lines is cut, the page kept quick: " + got.length + " rows");

// The editor: line numbers, Ctrl+Enter runs, Tab indents, the picker loads and runs an example.
ed.value = "console.log('keyed')";
ed.dispatchEvent(new Event("input"));
T.assert($("#gutter").children.length === 1, "a number a line");
$("#out").textContent = "";
ed.focus();
ed.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", ctrlKey: true, bubbles: true, cancelable: true }));
await T.until(() => rows().includes("log: keyed"), 3000, "Ctrl+Enter didn't run it");
ed.setSelectionRange(0, 0);
ed.dispatchEvent(new KeyboardEvent("keydown", { key: "Tab", bubbles: true, cancelable: true }));
T.assert(ed.value === "  console.log('keyed')" && ed.selectionStart === 2, "Tab indents two spaces");
ed.value = "a\nb\nc";
ed.dispatchEvent(new Event("input"));
T.assert($("#gutter").textContent === "123", "the numbers follow the lines");
await T.click("#clear");
T.assert(rows().length === 0, "Clear empties the console");
for (const [i, x] of P.EXAMPLES.entries()) {
  $("#examples").value = String(i);
  $("#examples").dispatchEvent(new Event("change"));
  await T.until(() => !P.running, 5000, x.name + " never finished");
  const errs = rows().filter((r) => r.startsWith("error"));
  T.assert(ed.value === x.code && rows().length > 0 && (/error/i.test(x.name) ? errs.length === 1 : errs.length === 0), `the example "${x.name}" loads and runs as it should: ` + rows().join(" | "));
}

// At phone width nothing sticks out: the cards stack and the code scrolls inside its own.
const main = $("main");
main.style.width = "360px";
await T.frames(2);
T.assert(main.scrollWidth <= main.clientWidth + 1 && [...document.querySelectorAll(".card")].every((c) => c.getBoundingClientRect().right <= main.getBoundingClientRect().right + 1), "at phone width the cards fit");
main.style.width = "";
return `${P.EXAMPLES.length} examples from text/plain blocks after the script (read as written, run so), the first run on opening; console: log, info, warn, error, objects, sets, maps, bigints, a loop in an object, await, return; errors with lines (thrown, syntax, a timer's, not an Error), marked beside the code; no reach into the page; an endless loop: page free, Stop, time limit; a flood cut; line numbers, Ctrl+Enter, Tab, Clear, the picker; phone width`;
