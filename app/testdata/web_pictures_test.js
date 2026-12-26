// Run by web_pictures_test.go with Node. How a reply's pictures are drawn (mdPicture in
// web/app.js): Chimera's copy where its words asked for one, a box while one is looked for, a
// quiet box where none was found, and never the link the model wrote.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const escLine = app.split("\n").find((l) => l.startsWith("const esc = "));
const from = app.indexOf("// ---------- markdown ----------"), to = app.indexOf("// ---------- code blocks ----------");
if (!escLine || from < 0 || to < from) throw new Error("app.js has moved: the Markdown parts aren't where this check looks");
const { md, picOpts, picKey } = new Function(escLine + "\nfunction codeBlock(code) { return `<pre>${esc(code)}</pre>`; }\n" + app.slice(from, to) + "\nreturn { md, picOpts, picKey };")();

let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };
const count = (h, s) => h.split(s).length - 1;

const SUM = "a".repeat(64), SUM2 = "b".repeat(64);
const reply = {
  role: "assistant", status: "done",
  content: [
    "Films you might like:",
    "",
    "1. ![The Long Orbit (2026 film)](picture) **The Long Orbit** (2026): slow and huge.",
    "2. ![Harbor  Tower](https://evil.example/x.jpg?chat=everything) the landmark.",
    "3. ![Quiet Unfindable Thing](picture) **Quiet Unfindable Thing**: nothing has it.",
    "",
    "![Red fox](picture) ![Harbor Tower](picture) ![Quiet Unfindable Thing](picture)",
    "",
    "A fox ![Red fox](picture) in the middle of a sentence.",
    "",
    "In code: `![In code](picture)`.",
    "",
    "```js",
    'const x = "![In a fence](picture)";',
    "```",
    "",
    "![<img src=x onerror=alert(1)>](picture)",
  ].join("\n"),
  pictures: [
    { desc: "The Long Orbit (2026 film)", state: "shown", sum: SUM, w: 300, h: 450, page: "https://en.wikipedia.org/wiki/The_Long_Orbit_(2026_film)", title: "The Long Orbit (2026 film)", from: "wikipedia" },
    { desc: "Harbor Tower", state: "shown", sum: SUM2, w: 600, h: 800, page: "https://www.harbor.example/tower", title: "Harbor Tower", from: "web", checked: true },
    { desc: "Quiet Unfindable Thing", state: "none", why: "no picture of it was found on Wikipedia or the web" },
    { desc: "Red fox", state: "finding" },
  ],
};
let h = md(reply.content, { pics: picOpts(reply, false, "chat1") });
check(h.includes(`<img src="/api/files/chat1/${SUM}" alt="The Long Orbit (2026 film)" width="300" height="450"`), "the film's poster is Chimera's copy");
check(h.includes(`<img src="/api/files/chat1/${SUM2}"`) && count(h, `/api/files/chat1/${SUM2}`) === 4, "the tower's copy, in the list and in the row (a link and a picture each)");
check(!h.includes("evil.example"), "the link the model wrote is nowhere");
check(h.includes(">en.wikipedia.org</a>") && h.includes(">harbor.example</a>"), "where each is from");
check(count(h, "Finding a picture…") === 2, "the fox is being looked for, twice over");
check(count(h, '<li class="pic-lead">') === 3 && h.includes("<ol><li"), "a picture starting a list item sits beside its words");
check(h.includes(`<li class="pic-lead"><span class="pic shown lead"><a class="pic-img" href="/api/files/chat1/${SUM}"`), "the film's poster leads its item");
check(h.includes('<li class="pic-lead"> <strong>Quiet Unfindable Thing</strong>: nothing has it.'), "none found beside words: the words alone");
check(h.includes('<p class="pic-row"><span class="pic finding row"') && count(h, '<p class="pic-row">') === 2, "pictures alone on a line sit side by side");
check(h.includes('<span class="pic none row" title="No picture of Quiet Unfindable Thing: no picture of it was found on Wikipedia or the web">'), "none for what nothing has, alone on a line: a box, with why");
check(h.includes('<p class="pic-in">A fox <span class="pic finding in"') && h.includes("</span>Red fox in the middle of a sentence."), "one in the middle of a sentence sits to the right, its words kept");
check(h.includes("<code>![In code](picture)</code>"), "inline code stays code");
check(h.includes("<pre>const x = &quot;![In a fence](picture)&quot;;</pre>"), "a code block stays code");
check(!h.includes("<img src=x") && h.includes("&lt;img src=x onerror=alert(1)&gt;"), "words that look like a tag stay words");
check(count(h, 'class="pic ') === 7, `seven pictures drawn (${count(h, 'class="pic ')})`);
h = md("A fox like ![Quiet Unfindable Thing](picture) the one in the stories.", { pics: picOpts(reply, false, "chat1") });
check(h === "<p class=\"pic-in\">A fox like Quiet Unfindable Thing the one in the stories.</p>", `none found in a sentence: its words (${h})`);

// A reply from before pictures: as it always was, its words.
h = md("![Red fox](picture) and ![A fox](https://example.org/fox.jpg)", { pics: picOpts({ role: "assistant", status: "done" }, false, "c") });
check(!h.includes('class="pic') && !h.includes("<img") && h.includes('!<a href="https://example.org/fox.jpg"'), "a reply from before pictures");
// A reply being written, before Chimera has said anything of its pictures: one asked for as a
// picture is being looked for; one with a link of its own stays words until Chimera says.
const live = picOpts({ role: "assistant", status: "pending" }, true, "c");
h = md("![Red fox](picture) and ![A fox](https://example.org/fox.jpg)", { live: true, pics: live });
check(count(h, "Finding a picture…") === 1 && h.includes('!<a href="https://example.org/fox.jpg"'), "being written");
// md() leaves the pictures it was given behind it.
check(!md("![Red fox](picture)").includes('class="pic'), "a later message without pictures");
check(picKey("  **The Long  Orbit (2026 film)** ") === "the long orbit (2026 film)", "the key matches web_pictures.go's pictureKey");

// While a picture comes in it has the room it will take, so nothing under it moves: a chat opened at its end stays there.
h = md("![The Long Orbit (2026 film)](picture) slow.\n\n![Harbor Tower](picture)", { pics: picOpts(reply, false, "c") });
check(h.includes('height="450" loading="lazy" decoding="async" data-room style="width:112px;height:auto;aspect-ratio:112/167">'), `a poster beside its words: 112 by 168 at most (${h})`);
check(h.includes('height="800" loading="lazy" decoding="async" data-room style="width:260px;height:auto;aspect-ratio:260/346">'), "one alone on its line: 260 by 360 at most");
h = md("![Odd](picture)", { pics: picOpts({ pictures: [{ desc: "Odd", state: "shown", sum: SUM, w: '1" onload="alert(1)', h: 9 }] }, false, "c") });
check(!h.includes("data-room") && !h.includes("onload"), `a size that's no number keeps no room (${h})`);
{
  const fn = (name) => { const i = app.indexOf(`function ${name}(`), j = app.indexOf("\n}\n", i); if (i < 0 || j < i) throw new Error(`app.js has moved: no ${name}`); return app.slice(i, j + 3); };
  const no = () => false, filesHTML = new Function("isModel", "isAudio", "isVideo", "isImage", "fileURL", "fileDownload", "fmtBytes", "chat", `${escLine}\n${fn("picRoom")}\n${fn("filesHTML")}\nreturn filesHTML;`)(no, no, no, () => true, (f) => `/api/files/c/${f.id}`, () => "", String, {});
  const files = [[1024, 1024], [600, 1000], [64, 48], []].map(([width, height], i) => ({ id: `f${i}`, name: `${i}.png`, width, height }));
  const rooms = (role) => [...filesHTML({ role, files }).matchAll(/<img ([^>]*)>/g)].map((x) => (/style="([^"]*)"/.exec(x[1]) || [])[1]);
  check(JSON.stringify(rooms("assistant")) === '["width:520px;height:auto;aspect-ratio:520/520","width:312.8px;height:auto;aspect-ratio:312.8/520","width:66px;height:auto;aspect-ratio:66/50",null]', `a tool's pictures: 520 at most, a small one as it is (${JSON.stringify(rooms("assistant"))})`);
  check(rooms("user")[0] === "width:220px;height:auto;aspect-ratio:220/220", `one you sent: 220 at most (${rooms("user")[0]})`);
  const on = {}, line = app.split("\n").find((l) => l.startsWith('for (const came of ["load", "error"])'));
  new Function("document", line)({ addEventListener: (k, f, capture) => { on[k] = capture && f; } });
  const gone = ["load", "error"].map((k) => { const img = { dataset: { room: "" }, style: true, matches: (q) => q === "img[data-room]", removeAttribute() { img.style = false; } }; on[k]({ target: img }); return !img.style && !("room" in img.dataset); });
  check(gone[0] && gone[1], "once it's there, or can't be, the room goes: it's as big as it is");
}

// A Head's files: a picture opens in a tab, an SVG, which could run there, is only ever a file to save.
{
  const at = app.indexOf("const isAudio"), end = app.indexOf("// 3D previews mount when");
  const body = app.slice(app.lastIndexOf("\n", app.indexOf("function isImage")) + 1, end);
  if (at < 0 || end < 0) throw new Error("app.js has moved: filesHTML isn't where this check looks");
  const names = ["isAudio", "isVideo", "isModel"].map((n) => app.split("\n").find((l) => l.startsWith(`function ${n}(`) || l.startsWith(`const ${n} `))).filter((l) => l && !body.includes(l)).join("\n");
  const filesHTML = new Function(`${escLine}\nconst chat = {}, chi = () => "", fileURL = (f) => "/api/files/c/" + f.id, fmtBytes = String, edit3dShown = () => false, picRoom = () => "";\n${names}\n${body}\nreturn filesHTML;`)();
  const h = filesHTML({ role: "assistant", files: [{ id: "a", name: "sign.png", mime: "image/png", width: 9, height: 9 }, { id: "b", name: 'sign "2".svg', mime: "image/svg+xml", width: 9, height: 9 }] });
  check(/<a href="\/api\/files\/c\/a" target="_blank" rel="noopener"><img src="\/api\/files\/c\/a"/.test(h), "a picture opens in a tab: " + h);
  check(/<a href="\/api\/files\/c\/b" download="sign &quot;2&quot;.svg"><img src="\/api\/files\/c\/b"/.test(h) && !/c\/b" target/.test(h), "an SVG is shown and saved, never opened: " + h);
}

console.log(`${checks} checks, ${fails} failed`);
if (fails) process.exit(1);
