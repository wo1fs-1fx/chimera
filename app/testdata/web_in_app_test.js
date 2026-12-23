// Run by web_window_test.go with Node: what the page says in Chimera's own window (window.chimeraApp), where there's no
// browser, no tab and nothing to add to the Dock, and that a browser and a phone see what they always saw.
"use strict";
const fs = require("fs"), path = require("path");
const read = (f) => fs.readFileSync(path.join(__dirname, "..", "web", f), "utf8");
const app = read("app.js"), html = read("index.html");
let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };

// Settings → App and the note over the page, as index.html has them.
const panel = /<h2 class="section-title">App<\/h2>([\s\S]*?)<\/section>/.exec(html)[1];
const gone = /<div class="overlay" id="gone" hidden>([\s\S]*?)<\/div>\s*<\/div>/.exec(html)[1];
function page(chimeraApp) {
  const rows = panel.split("\n").map((l) => l.trim()).filter(Boolean).map((text) => ({ text, gone: false, remove() { this.gone = true; } }));
  rows.forEach((r, i) => { r.nextElementSibling = rows[i + 1]; });
  const row = (part) => rows.find((r) => r.text.includes(part));
  const words = { title: { textContent: /<h2 class="dialog-title">([^<]*)</.exec(gone)[1] }, p: { textContent: /<p>([^<]*)</.exec(gone)[1] } };
  const $ = (s) => ({ '[data-setting="app_window"]': { closest: () => row("app_window") }, "#dock-row": row('id="dock-row"'), "#dock-hint": row('id="dock-hint"'), "#gone .dialog-title": words.title, "#gone p": words.p }[s]);
  const block = /let deferredInstall = null;\n([\s\S]*?)\nconst installed =/.exec(app)[1];
  const inApp = new Function("window", `${/^const inApp = .*$/m.exec(app)[0]}\nreturn inApp;`)({ chimeraApp });
  new Function("inApp", "$", block)(inApp, $);
  return { left: rows.filter((r) => !r.gone).map((r) => r.text.replace(/<[^>]*>/g, "").trim()).filter(Boolean), gone: [words.title.textContent, words.p.textContent], inApp };
}

const browser = page(undefined), mac = page({ kind: "mac", version: "1.3.0" }), linux = page({ kind: "linux", version: "1.3.0" });
same(browser.left, ["Open in its own window", "Uses Chrome or Edge when installed, otherwise your browser.", "Show in the DockAdd to Dock",
  "Installs Chimera as its own app with the Chimera icon in the Dock, in its own window with no browser tabs.", "Data folderOpen folder", "Quit Chimera"], "Settings in a browser");
same(mac.left, ["Data folderOpen folder", "Quit Chimera"], "Settings in Chimera's own window");
same(linux.left, [...browser.left.slice(0, 2), ...mac.left], "on Linux, where the window can be switched off (window.js has the words under it)");
same(browser.gone, ["Chimera isn't running", "Open the Chimera app again, then this window will reconnect."], "Chimera gone, in a browser");
same(mac.gone, ["Chimera is starting again", "It stopped for a moment. This window goes on by itself as soon as it's back."], "in the Mac's window, which starts it again");
same(linux.gone, browser.gone, "a Linux window doesn't");

// The words that differ by a word: each said both ways, and by inApp alone.
for (const [there, elsewhere] of [["window", "tab"], ["Started from your phone, or before this page was loaded again", "Started from another window, or before this page was reloaded"]]) {
  same(app.includes(`inApp ? "${there}" : "${elsewhere}"`), true, elsewhere);
}
same(/Open in a tab|before this page was reloaded">/.test(app), false, "none left that's said everywhere");
same((app.match(/\bchimeraApp\b/g) || []).length, 1, "asked for in one place");

// Quit in Settings takes Chimera's own window with it, so it asks about what you'd lose; a browser's window stays. Both ask
// before something of yours is cut off, and what would do harm halfway isn't.
const quit = /\$\("#btn-quit"\)\.addEventListener\("click", (async \(\) => \{[\s\S]*?\n\})\);/.exec(app)[1];
(async () => {
  const reply = { what: "a reply is being written in “Trees”" }, drive = { what: "a drive job is running: Making a stripe", never: true }, theirs = { what: "it's working for Mini", others: true };
  for (const [inApp, lost, yes, want, items = []] of [[null, "code you changed by hand", false, [[], 1]], [{}, "", false, [[], 1]],
    [null, "", false, [["Quit Chimera? It's in the middle of something: a reply is being written in “Trees”."], 0], [reply, theirs]], [{}, "", false, [[], 1], [theirs]],
    [{}, "a model", true, [["Quit Chimera? You'd lose a model. It's in the middle of something: a reply is being written in “Trees”."], 1], [reply]],
    [{}, "", true, [["! Chimera can't quit right now: a drive job is running: Making a stripe."], 0], [reply, drive]],
    [{}, "code you changed by hand", false, [["Quit Chimera? You'd lose code you changed by hand."], 0]], [{}, "code you changed by hand", true, [["Quit Chimera? You'd lose code you changed by hand."], 1]]]) {
    const asked = [];
    let quits = 0;
    await new Function("S", "inApp", "chimeraUnsaved", "confirm", "api", "toast", `return (${quit})();`)({ lending: { running: [] } }, inApp, () => lost, (q) => { asked.push(q); return yes; },
      async (how) => (how === "GET" ? { items } : void quits++), (words) => asked.push("! " + words));
    same([asked, quits], want, `Quit ${inApp ? "in its own window" : "in a browser"} with ${lost || "nothing"} to lose, answered ${yes}`);
  }
  console.log(`${checks - fails} of ${checks} checks passed`);
  if (fails) process.exit(1);
})();
