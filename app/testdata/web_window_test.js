// Run by linux_window_test.go with Node. Settings' line about Chimera's own window on Linux (web/window.js), under
// "Open in its own window" as index.html has it: what it says there, and where it stays as it is.
"use strict";
const fs = require("fs"), path = require("path");
const web = (f) => fs.readFileSync(path.join(__dirname, "..", "web", f), "utf8");
const page = web("index.html"), app = web("app.js");
const escLine = app.split("\n").find((l) => l.startsWith("const esc = "));
const plain = (page.match(/data-setting="app_window"><\/label>\s*<p class="fine">(.*?)<\/p>/) || [])[1];
if (!escLine || !plain) throw new Error("index.html or app.js has moved: the setting, or esc, isn't where this check looks");
if (page.indexOf('src="window.js"') < page.indexOf('src="phone.js"')) throw new Error("window.js loads before phone.js, which says whether this is a phone");

let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };

// The page with one line in it; answers are what Chimera says, one for each time it's asked.
function settings(answers, { chimeraApp, remote } = {}) {
  const line = { innerHTML: plain }, asked = [];
  let watch = null;
  const document = {
    querySelector: (q) => (q === '[data-setting="app_window"]' ? { closest: () => ({ nextElementSibling: line }) } : null),
    documentElement: { classList: { contains: (c) => c === "remote" && !!remote } },
  };
  const api = async (method, where) => {
    asked.push(`${method} ${where}`);
    const a = answers.shift();
    if (a instanceof Error) throw a;
    return a;
  };
  class IntersectionObserver { constructor(f) { watch = f; } observe(el) { check(el === line, "it watches the line"); } }
  new Function("window", "document", "api", "setHTML", "IntersectionObserver", escLine + "\n" + web("window.js"))({ chimeraApp }, document, api, (el, html) => { el.innerHTML = html; }, IntersectionObserver);
  return { line, asked, see: async (isIntersecting = true) => { if (watch) await watch([{ isIntersecting }]); } };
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
  for (const where of [{ chimeraApp: { kind: "linux" } }, { chimeraApp: { kind: "mac" } }, { remote: true }]) {
    s = settings([{ os: "linux", own: true }], where);
    await s.see();
    check(s.line.innerHTML === plain && !s.asked.length, `${JSON.stringify(where)}: ${s.line.innerHTML}`);
  }
  console.log(`${checks - fails}/${checks} checks passed`);
  process.exit(fails ? 1 : 0);
})();
