// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const V = window.viewer;
T.assert(V && V.FILES && V.DIFF && V.ui && ["read", "tokens", "lcs", "rows", "wordMarks", "show", "showDiff", "run", "copy"].every((f) => typeof V[f] === "function"), "window.viewer has its parts");
T.assert(getComputedStyle(document.body).backgroundColor === "rgb(16, 18, 21)", "the page is dark");
const tok = (n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim();
const lum = (hex) => {
  const v = hex.replace("#", "").match(/../g).map((x) => parseInt(x, 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
  return 0.2126 * v[0] + 0.7152 * v[1] + 0.0722 * v[2];
};
const contrast = (a, b) => { const [x, y] = [lum(tok(a)), lum(tok(b))].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
T.assert(contrast("--text", "--code") >= 7 && contrast("--muted", "--surface") >= 4.5 && contrast("--accent-ink", "--accent") >= 4.5, "text, muted text and the accent read");
T.assert(["--kw", "--str", "--num", "--com", "--fn", "--prop", "--tag", "--attr"].every((c) => contrast(c, "--code") >= 4.5), "every code colour reads on the code's background");

// The samples: plain text in <script type="text/plain"> blocks, read as written (no escapes; only <\/script> stands for </script>).
const APP = [
  "// Counts the words in a sentence.",
  "const counts = {};",
  'for (const word of "the cat and the hat and the bat".split(/\\s+/)) counts[word] = (counts[word] || 0) + 1;',
  "console.log(`${Object.keys(counts).length} words:`, counts);",
  "console.log('Done: it\\'s \"\\\\o/\"');",
  "",
].join("\n");
const named = V.FILES.map((f) => f.name + ":" + f.lang).join();
T.assert(named === "app.js:js,stats.py:py,index.html:html,theme.css:css,package.json:json", "a block a file, in order, its language from its name: " + named);
T.assert(V.FILES[0].code === APP, "the JavaScript sample (a template literal with ${…}, a regex, quotes and backslashes) is read exactly as written: " + JSON.stringify(V.FILES[0].code));
T.assert(V.FILES.every((f) => f.code[0] !== "\n" && f.code.endsWith("\n") && !f.code.endsWith("\n\n")), "each sample starts on its first line (the newline after the tag is dropped) and ends with its last");
const page = V.FILES[2].code;
T.assert(page.startsWith("<!doctype html>\n") && page.includes("\n<script>\n") && page.endsWith("\n</script>\n") && !page.includes("\\"), "the HTML sample's <\\/script> reads </script>, and nothing else changes: " + JSON.stringify(page.slice(-60)));
T.assert(V.DIFF.name === "price.js" && V.DIFF.lang === "js" && V.DIFF.before.startsWith("// Adds up the prices.\nfunction total(items) {") && V.DIFF.after.startsWith("// Adds up the prices, with tax.\n") && V.DIFF.after.endsWith("}\n"), "the diff's two versions, from their blocks");
T.assert([...document.querySelectorAll('script[type="text/plain"]')].every((b) => !b.checkVisibility()), "the blocks themselves show nothing");
// read() on a block as the HTML parser leaves it: only the first newline and the \ of <\/script> go (not a regex's <\/).
const raw = '\nconst who = "Ada", path = \'C:\\\\new\', re = /<\\/?b>/g;\nconsole.log(`Hi, ${who}! ${path}`, "<b>x</b>".replace(re, ""), "<\\/script>");\n';
const HI = 'const who = "Ada", path = \'C:\\\\new\', re = /<\\/?b>/g;\nconsole.log(`Hi, ${who}! ${path}`, "<b>x</b>".replace(re, ""), "</script>");\n';
const block = new DOMParser().parseFromString('<script type="text/plain" data-file="hi.js">' + raw + "</script><p>after</p>", "text/html");
T.assert(block.querySelector("script").textContent === raw && block.querySelector("p")?.textContent === "after", "the HTML parser keeps a block's text whole and ends it at its own tag");
T.assert(V.read(block.querySelector("script")) === HI, "read() gives the code as written: " + JSON.stringify(V.read(block.querySelector("script"))));

// The tokenizer, language by language.
const cls = (src, lang) => V.tokens(src, lang).filter(([c]) => c).map(([c, t]) => c + ":" + t.trim()).join(" ");
let got = cls('const x = "a"; // hi\nfoo(1.5, `t${y}`)', "js");
T.assert(got === 'kw:const str:"a" com:// hi fn:foo num:1.5 str:`t${y}`', "JavaScript: " + got);
got = cls('@cache\ndef f(x):\n    """Doc."""\n    return "s" if x else None  # c', "py");
T.assert(got === 'fn:@cache kw:def fn:f str:"""Doc.""" kw:return str:"s" kw:if kw:else kw:None com:# c', "Python: " + got);
got = cls('.card:hover { color: #fff; margin: 0 4px !important; } @media (max-width: 600px) {}', "css");
T.assert(got === "fn:.card:hover prop:color num:#fff prop:margin num:0 num:4px kw:!important kw:@media (max-width: 600px)", "CSS: " + got);
got = cls('{"a": "b", "n": -1.5, "t": true, "z": null}', "json");
T.assert(got === 'prop:"a" str:"b" prop:"n" num:1.5 prop:"t" kw:true prop:"z" kw:null', "JSON: " + got);
got = cls('<!doctype html><a href="x" data-on>t</a><!-- c --><style>p { color: red; }</style><script>let y = 1</script>', "html");
T.assert(got === 'com:<!doctype html> tag:<a attr:href str:"x" attr:data-on tag:> tag:</a> com:<!-- c --> tag:<style> fn:p prop:color tag:</style><script> kw:let num:1 tag:</script>', "HTML, with CSS and JS inside it: " + got);
T.assert(V.tokens("a\n/* x\ny */", "js").map(([, t]) => t).join("") === "a\n/* x\ny */", "tokens give the text back whole");

// The view: tabs, line numbers, colours, the box to edit in.
const tabs = [...document.querySelectorAll("#tabs button")], src = document.getElementById("src"), hl = document.getElementById("hl");
T.assert(tabs.map((b) => b.textContent).join() === "app.js,stats.py,index.html,theme.css,package.json" && tabs[0].getAttribute("aria-pressed") === "true", "a tab for each file, the first shown");
T.assert(src.value === APP && hl.textContent === APP && hl.querySelectorAll(".line").length === APP.split("\n").length && getComputedStyle(hl.querySelector(".line"), "::before").content === "counter(ln)", "the code shown as written, a numbered line for each line");
T.assert(getComputedStyle(hl.querySelector(".kw")).color === "rgb(255, 122, 182)" && getComputedStyle(hl.querySelector(".com")).fontStyle === "italic" && hl.checkVisibility(), "keywords and comments drawn in their colours");
T.assert([...hl.querySelectorAll(".str")].some((t) => t.textContent === "`${Object.keys(counts).length} words:`") && [...hl.querySelectorAll(".str")].some((t) => t.textContent === "'Done: it\\'s \"\\\\o/\"'"), "the template literal and the string with backslashes coloured whole");
const pre = hl.parentElement, rs = src.getBoundingClientRect(), rp = pre.getBoundingClientRect();
T.assert(Math.abs(rs.top - rp.top) < 1 && Math.abs(rs.left - rp.left) < 1 && Math.abs(rs.height - rp.height) < 1 && getComputedStyle(src).fontFamily === getComputedStyle(pre).fontFamily, "the box to type in lies exactly over the coloured code");
await T.click(tabs[1]);
T.assert(V.ui.file === 1 && tabs[1].getAttribute("aria-pressed") === "true" && src.value.startsWith("def summary") && hl.querySelector(".kw").textContent === "def" && !document.getElementById("run").checkVisibility(), "another tab shows its file; Run is for JavaScript only");
await T.click(tabs[2]);
T.assert([...hl.querySelectorAll(".tag")].some((t) => t.textContent === "<h1") && [...hl.querySelectorAll(".prop")].some((t) => t.textContent === "color") && [...hl.querySelectorAll(".kw")].some((t) => t.textContent === "function"), "HTML shows its tags, its CSS and its script");
T.assert(hl.textContent === page && [...hl.querySelectorAll(".tag")].some((t) => t.textContent === "</script>"), "the HTML sample is shown as written, </script> and all");
await T.click(tabs[0]);

// Run: in a frame of its own, the console coming back. First the sample as written.
const out = document.getElementById("out"), lines = () => [...out.children].map((d) => d.className + ":" + d.textContent);
const ran = async () => { await T.until(() => out.querySelector(".done"), 4000, "the run ends"); await T.wait(60); return lines(); };
await T.click("#run");
let res = await ran();
T.assert(res[0] === 'log:5 words: {"the":3,"cat":1,"and":2,"hat":1,"bat":1}' && res[1] === "log:Done: it's \"\\o/\"" && /^done:Ran in \d+ ms$/.test(res[2]) && out.checkVisibility(), "the sample runs as written: " + res.join(" | "));

// Copy: the file's own text, without the line numbers.
await T.click("#copy");
T.assert(V.ui.copied === APP && /^(Copied|Copy failed)$/.test(document.getElementById("copy").textContent), "Copy takes the file's text (" + document.getElementById("copy").textContent + " here)");

// Edit: the box takes typing, and the colours follow.
T.assert(src.readOnly, "it starts read-only, a viewer");
await T.click("#edit");
T.assert(!src.readOnly && document.activeElement === src && document.getElementById("edit").textContent === "Done", "Edit lets you type");
src.value = 'const answer = 42;\nconsole.log("answer is", answer);\n';
src.dispatchEvent(new Event("input", { bubbles: true }));
T.assert(V.FILES[0].code === src.value && hl.querySelectorAll(".line").length === 3 && hl.querySelector(".num").textContent === "42", "what's typed is kept and coloured again");

await T.click("#run");
res = await ran();
T.assert(res[0] === "log:answer is 42" && /^done:Ran in \d+ ms$/.test(res[1]) && out.checkVisibility(), "Run runs what was typed: " + res.join(" | "));
const frame = document.getElementById("frame");
T.assert(frame && frame.getAttribute("sandbox") === "allow-scripts" && frame.hidden, "in a hidden frame whose sandbox allows scripts and nothing else");
await T.click("#edit");
V.run(`const text = "the quick brown fox jumps over the lazy dog the end";
const counts = {};
for (const word of text.split(" ")) counts[word] = (counts[word] || 0) + 1;
console.log("Top words:", Object.entries(counts).sort((a, b) => b[1] - a[1]).slice(0, 3));
console.warn("careful"); console.log({ a: [1, 2] });`);
res = await ran();
T.assert(res[0] === 'log:Top words: [["the",3],["quick",1],["brown",1]]' && res[1] === "warn:careful" && res[2] === 'log:{"a":[1,2]}', "logs, warnings and objects come back: " + res.join(" | "));
V.run('console.log(1);\nnull.x;');
res = await ran();
T.assert(res[0] === "log:1" && /^error:TypeError: .*null.* \(line 2\)$/.test(res[1]), "an error comes back with its line, and stops the code: " + res.join(" | "));
T.assert(/<script src="data:text\/javascript/.test(document.getElementById("frame").srcdoc), "the code has an address of its own, so Safari tells what went wrong in it too");
V.run('Promise.reject(new Error("nope")); console.log("</script> is fine");');
res = await ran();
await T.until(() => lines().some((l) => /promise/.test(l)), 2000, "a rejected promise is told");
T.assert(lines().includes("log:</script> is fine") && lines().some((l) => l === "error:Uncaught in a promise: Error: nope"), "a rejected promise is told, and </script> in the code is harmless: " + lines().join(" | "));
V.run('try { console.log(parent.document.title); } catch (e) { console.log("blocked:", e.name); }');
res = await ran();
T.assert(res[0] === "log:blocked: SecurityError", "the code can't reach the page: " + res.join(" | "));
V.run("syntax error here(");
res = await ran();
T.assert(res.some((l) => /^error:SyntaxError/.test(l)), "code that doesn't parse says so: " + res.join(" | "));

// A sample read from a block as the parser leaves it shows and runs as written: ${…}, a backslash, quotes, a regex, </script>.
V.FILES.push({ name: "hi.js", lang: "js", code: V.read(block.querySelector("script")) });
V.show(5);
T.assert(src.value === HI && hl.textContent === HI && document.getElementById("run").checkVisibility(), "shown as written");
await T.click("#run");
res = await ran();
T.assert(res[0] === "log:Hi, Ada! C:\\new x </script>" && /^done:/.test(res[1]), "and runs as written: " + res.join(" | "));
V.FILES.pop();
V.show(0);

// The diff: lines by LCS, the words that changed marked.
T.assert(V.lcs([..."abcde"], [..."abxde"]).map((o) => o[0]).join("") === "==-+==", "the LCS keeps what's common");
const a = V.DIFF.before.trim().split("\n"), b = V.DIFF.after.trim().split("\n"), rws = V.rows(a, b);
T.assert(rws.map((r) => r[0]).join("") === "~~=~~=", "the rows: changed, same, changed: " + rws.map((r) => r[0]).join(""));
const [ma, mb] = V.wordMarks(a[3], b[3]);
T.assert(!ma.length && b[3].slice(...mb[0]) === " " && mb.map(([x, y]) => b[3].slice(x, y)).join("") === " * item.qty", "the words added to a changed line are found");
const diff = document.getElementById("diff"), modes = [...document.querySelectorAll("#modes button")];
T.assert(document.getElementById("diff-name").textContent === "price.js" && V.ui.mode === "split" && modes[0].getAttribute("aria-pressed") === "true" && diff.children.length === 6 * 4 && getComputedStyle(diff).gridTemplateColumns.split(" ").length === 4, "side by side: a row a line, old on the left, new on the right");
const marks = [...diff.querySelectorAll(".add mark")].map((m) => m.textContent).join("");
T.assert(diff.querySelectorAll(".del").length === 4 && diff.querySelectorAll(".add").length === 4 && /with tax/.test(marks) && /item\.qty/.test(marks) && /\(1 \+ tax\)/.test(marks) && !diff.querySelector(".del mark"), "changed lines red and green, the new words marked: " + marks);
T.assert([...diff.querySelectorAll(".add .kw")].some((k) => k.textContent === "function"), "the diff keeps the code's colours");
await T.click(modes[1]);
T.assert(V.ui.mode === "uni" && diff.children.length === 10 * 3 && diff.querySelector(".del").textContent.startsWith("- ") && diff.querySelector(".add").textContent.startsWith("+ "), "unified: one column, - and + lines");
V.showDiff("split");

// At phone width nothing sticks out of the page: the code and the diff scroll inside their cards.
const main = document.querySelector("main");
main.style.width = "360px";
await T.frames(2);
T.assert(main.scrollWidth <= main.clientWidth + 1 && [...document.querySelectorAll(".card")].every((c) => c.getBoundingClientRect().right <= main.getBoundingClientRect().right + 1) && diff.scrollWidth > diff.clientWidth, "at phone width the cards fit and the diff scrolls inside its own");
main.style.width = "";
return "samples read from text/plain blocks as written (${…}, regex, quotes, backslashes, <\\/script>), shown and run so; tokens for JS, Python, CSS, JSON, HTML (with CSS and JS in it); tabs, numbered lines, colours, overlaid editor; copy; run in a sandboxed frame (logs, warn, objects, errors with lines, rejections, </script>, no reach into the page, syntax errors); LCS diff side by side and unified, word marks; phone width";
