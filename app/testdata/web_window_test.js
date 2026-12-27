// Run by linux_window_test.go with Node. What the page says about Chimera's own window on Linux (web/window.js): the
// line under "Open in its own window" as index.html has it, and the one under a video that can't play there.
"use strict";
const fs = require("fs"), path = require("path");
const web = (f) => fs.readFileSync(path.join(__dirname, "..", "web", f), "utf8");
const page = web("index.html"), app = web("app.js");
const escLine = app.split("\n").find((l) => l.startsWith("const esc = "));
const plain = (page.match(/data-setting="app_window"><\/label>\s*<p class="fine">(.*?)<\/p>/) || [])[1];
if (!escLine || !plain) throw new Error("index.html or app.js has moved: the setting, or esc, isn't where this check looks");
if (page.indexOf('src="window.js"') < page.indexOf('src="app.js"')) throw new Error("window.js loads before app.js, whose helpers it uses");

let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };

// The page with one line in it; answers are what Chimera says, one for each time it's asked.
function settings(answers, { chimeraApp, remote } = {}) {
  const line = { innerHTML: plain }, asked = [], heard = {}, classes = [];
  let watch = null;
  const document = {
    querySelector: (q) => (q === '[data-setting="app_window"]' ? { closest: () => ({ nextElementSibling: line }) } : null),
    documentElement: { classList: { contains: (c) => c === "remote" && !!remote, add: (c) => classes.push(c) } },
    addEventListener: (type, f, capture) => { check(capture === true, `${type} is heard on its way down`); heard[type] = f; },
  };
  const api = async (method, where) => {
    asked.push(`${method} ${where}`);
    const a = answers.shift();
    if (a instanceof Error) throw a;
    return a;
  };
  class IntersectionObserver { constructor(f) { watch = f; } observe(el) { check(el === line, "it watches the line"); } }
  new Function("window", "document", "api", "setHTML", "IntersectionObserver", "HTMLVideoElement", escLine + "\n" + web("window.js"))({ chimeraApp }, document, api, (el, html) => { el.innerHTML = html; }, IntersectionObserver, Video);
  return { line, asked, heard, classes, see: async (isIntersecting = true) => { if (watch) await watch([{ isIntersecting }]); } };
}

// A video in a reply, in its figure as app.js draws it.
class Video {
  constructor(name, { reads = false, width = 0, figure = true } = {}) {
    this.videoWidth = width;
    this.said = [];
    this.canPlayType = (t) => (reads && /avc1/.test(t) ? "probably" : "");
    const box = {
      textContent: `${name} · 2.4 MB Download`, querySelector: (q) => (q === ".needs" && this.said.length ? {} : null),
      insertAdjacentHTML: (where, html) => { check(where === "beforeend", where); this.said.push(html); },
    };
    this.closest = (q) => (figure && q === "figure.video" ? box : null);
  }
}

(async () => {
  let s = settings([{ os: "linux", own: false, needs: ["gir1.2-webkit-6.0"], open: false }, { os: "linux", own: true, open: true }]);
  check(s.asked.length === 0 && s.line.innerHTML === plain, "nothing is asked before it's seen");
  await s.see(false);
  check(s.asked.length === 0, "nor when it goes out of sight");
  await s.see();
  check(s.asked[0] === "GET /api/window", `asked ${s.asked}`);
  check(s.line.innerHTML === `${plain} For a window of its own: <span class="mono">sudo apt install gir1.2-webkit-6.0</span>`, s.line.innerHTML);
  await s.see();
  check(s.line.innerHTML === "Opens in Chimera’s own window. With this off, in your browser.", `installed since: ${s.line.innerHTML}`);

  for (const [what, answer] of [["another system", { os: "darwin", own: false, open: false }], ["a look that failed", { os: "linux", own: false, open: false }], ["no answer", new Error("offline")]]) {
    s = settings([answer]);
    await s.see();
    check(s.line.innerHTML === plain && s.asked.length === 1, `${what}: ${s.line.innerHTML}`);
  }
  s = settings([{ os: "linux", own: false, needs: ["<img src=x onerror=alert(1)>"] }]);
  await s.see();
  check(!s.line.innerHTML.includes("<img"), `a package can't make a tag: ${s.line.innerHTML}`);
  s = settings([], { chimeraApp: { kind: "linux" } });
  await s.see();
  check(s.line.innerHTML === "Opens in Chimera’s own window. With this off, in your browser." && !s.asked.length, `in that window: ${s.line.innerHTML}`);
  check(s.classes.join() === "on-linux", `app.css is told where it is: ${s.classes}`);
  for (const where of [{ chimeraApp: { kind: "mac" } }, { remote: true }]) {
    s = settings([{ os: "linux", own: true }], where);
    await s.see();
    check(s.line.innerHTML === plain && !s.asked.length && !s.classes.length, `${JSON.stringify(where)}: ${s.line.innerHTML} ${s.classes}`);
  }

  // A video that can't play in the window on Linux.
  const linux = settings([], { chimeraApp: { kind: "linux" } }).heard, says = (v, type = "error") => { linux[type]({ type, target: v }); return v.said.length; };
  let v = new Video("clip.mp4");
  check(says(v) === 1 && v.said[0].includes(">sudo apt install gstreamer1.0-libav<"), `it says what's missing: ${v.said}`);
  check(says(v) === 1 && says(v, "loadedmetadata") === 1, "once");
  check(says(new Video("clip.mp4"), "loadedmetadata") === 1, "one that has only sound");
  check(says(new Video("clip.mp4", { width: 640 }), "loadedmetadata") === 0, "not one that plays");
  check(says(new Video("clip.mp4", { reads: true })) === 0, "not one that fails for another reason");
  check(says(new Video("clip.webm")) === 0, "nor one of another kind");
  check(says(new Video("clip.mp4", { figure: false })) === 0, "nor the page's own clips");
  linux.error({ type: "error", target: { closest: () => { throw new Error("a picture isn't looked at"); } } });
  for (const chimeraApp of [undefined, { kind: "mac" }]) check(!Object.keys(settings([], { chimeraApp }).heard).length, "a browser, and the Mac, play them");
  console.log(`${checks - fails}/${checks} checks passed`);
  process.exit(fails ? 1 : 0);
})();
