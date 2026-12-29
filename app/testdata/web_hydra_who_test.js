// Run by hydra_page_test.go with Node, given cases of a network as the page gets it (GET /api/state) and who takes part in
// each as Go has it (hydraLanes): Session's "Who works on it" (hydraWho in web/hydra.js) says the same.
"use strict";
const fs = require("fs"), path = require("path");
const web = path.join(__dirname, "..", "web"), read = (f) => fs.readFileSync(path.join(web, f), "utf8").replace(/^"use strict";/, ""), app = read("app.js");
const line = (re) => { const m = app.match(re); if (!m) throw new Error(`app.js has moved: ${re}`); return m[0]; };
const cut = (name) => { const at = app.search(new RegExp(`^function ${name}\\(`, "m")); if (at < 0) throw new Error(`app.js has moved: no ${name}`); return app.slice(at, app.indexOf("\n}\n", at) + 2); };
let fails = 0;
const cases = JSON.parse(fs.readFileSync(process.argv[2], "utf8"));
for (const c of cases) {
  const els = { "#chk-private": { checked: c.private }, "#sel-model": { value: c.want } };
  const who = new Function("S", "$", "offline", "deviceLabel", [line(/^const normModel = .*$/m), line(/^const sameOwner = .*$/m), line(/^const canChat = .*$/m), line(/^const isHelper = .*$/m), line(/^const forChat = .*$/m), line(/^const lendsEngine = .*$/m), line(/^const ollamaModels = .*$/m),
    cut("lendingDevices"), cut("pickedModel"), line(/^const engineFor = .*$/m), read("hydra.js")].join("\n") + "\nreturn hydraWho();")(c.state, (q) => els[q], () => false, (name) => name);
  const got = who.map((w) => `${w.name}: ${w.model} x${w.seats}`).join(", ");
  if (got !== c.who) { fails++; console.log(`FAIL: ${c.what}: the page says ${got || "nobody"}, Go ${c.who || "nobody"}`); }
}
console.log(`${cases.length - fails} of ${cases.length} cases`);
process.exit(fails ? 1 : 0);
