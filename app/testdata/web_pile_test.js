// Run by hydra_pile_run_test.go with Node, given a task's record as Chimera writes it. The card of a long task that is a
// pile (web/pile.js): a light for each part in its computer's colour, a line for each computer, what the check sent back,
// and what the card says beside its title.
"use strict";
const fs = require("fs"), path = require("path");
const web = path.join(__dirname, "..", "web"), read = (f) => fs.readFileSync(path.join(web, f), "utf8"), app = read("app.js");
const given = JSON.parse(fs.readFileSync(process.argv[2], "utf8"));
const fn = (name) => { const at = app.search(new RegExp(`^function ${name}\\(`, "m")); if (at < 0) throw new Error(`app.js has moved: no ${name}`); return app.slice(at, app.indexOf("\n}\n", at) + 2); };
const line = (re) => { const m = app.match(re); if (!m) throw new Error(`app.js has moved: ${re}`); return m[0]; };
let fails = 0, checks = 0;
const same = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };

const open = new Set(), S = { device: { name: "Studio" } };
const env = {
  S, openSteps: open, HERE_HUE: "#5d9db5", helperHue: (d) => ({ Laptop: "#e2b062", Attic: "#b39ddb" }[d] || "#dadde0"), md: (s) => `<p>${s.replace(/</g, "&lt;")}</p>`,
  esc: (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c])),
  fmtNum: (n) => Number(n).toLocaleString("en-US"), plural: (n, w) => `${n} ${w}${n === 1 ? "" : "s"}`, deviceLabel: (d) => d, finalCheck: () => null, lastCheck: () => null,
};
const names = ["pilePhase", "pileCard", "pileWho", "phaseText"];
const lib = new Function(...Object.keys(env), [line(/^const mixHue = [^\n]*(?:\n(?!const ).*)*/m), line(/^const hueVars = .*$/m), read("pile.js").replace(/^"use strict";/, ""), fn("phaseText")].join("\n") + `\nreturn { ${names.join(", ")} };`)(...Object.values(env));
const words = (h) => h.replace(/<li/g, " | <li").replace(/<p /g, " | <p ").replace(/<[^>]*>/g, " ").replace(/&#39;/g, "'").replace(/&quot;/g, '"').replace(/&amp;/g, "&").replace(/\s+/g, " ").trim();
const key = (s) => "t1:" + s.id;
const lights = (h) => [...h.matchAll(/<button type="button" class="pile-light([^"]*)" data-step="([^"]*)" title="([^"]*)"[^>]*?aria-expanded="(\w+)"( disabled)?><span class="led ([\w ]+)"([^>]*)>/g)].map((m) => ({ on: !!m[1], step: m[2], says: m[3], open: m[4], off: !!m[5], led: m[6], hue: (m[7].match(/--h:([\d, ]+)/) || [])[1] || "" }));

// ---------- a record as Chimera writes it, while it's worked on ----------
const t = given;
same(lib.phaseText(t, true), "8 of 24 mails done", "the card counts the things, not the parts");
let h = lib.pileCard(t, key, true), l = lights(h);
same(l.map((x) => x.led), ["ice", "ice", "ice pulse", "ice pulse", "off", "brick"], "a light for each part, as it stands");
same(l.map((x) => x.hue), ["93, 157, 181", "226, 176, 98", "179, 157, 219", "93, 157, 181", "", ""], "in its computer's colour, this one's too, and none where nobody has it");
same(l.map((x) => x.off), [false, false, true, true, true, false], "only one with an answer opens");
same(l[2].says, "Mails 9 to 12: being written on Attic, and on Laptop too", "a light says who is at it");
same(words(h), '| Studio (here) mails 13 to 16, putting it right… 1 done | Laptop mails 9 to 12 too, which take Attic long 1 done | Attic mails 9 to 12, writing… none done'
  + ' | Sent back to Laptop: Mail 5 is missing. It\'s put right. | Sent back to Studio: Mail 13: "case" is "refund". | Mails 21 to 24: Mail 22 came back without an answer.', "a line for each computer, this one first, then what went back and what didn't come");

// ---------- a part that's opened ----------
open.add("t1:s2");
h = lib.pileCard(t, key, true);
same([lights(h)[1].on, lights(h)[1].open], [true, "true"], "its light shows which one is open");
same(words(h.slice(h.indexOf('<div class="pile-part">'), h.indexOf('<ul class="pile-who">'))), "Mails 5 to 8 Laptop with mid:14b, 1,200 tokens, sent back once Hide five &lt;b>", "what came back, and from whom");
open.clear();

// ---------- once it's over ----------
const over = JSON.parse(JSON.stringify(t));
over.phase = "done"; over.pile.done = 24; over.pile.back = [];
over.steps.forEach((s, i) => { s.status = "done"; s.error = ""; s.also = ""; s.device = ["Studio", "Laptop", "Laptop"][i % 3]; s.model = "mid:14b"; s.tokens = 1000; });
same(lib.phaseText(over, false), "Done: 24 mails in 6 parts on 2 computers", "what it took");
same(words(lib.pileCard(over, key, false)), "| Studio (here) with mid:14b 2 parts , 2,000 tokens | Laptop with mid:14b 4 parts , 4,000 tokens", "who did how much, with which model");
over.pile.done = 23;
same(lib.phaseText(over, false), "Done: 23 of 24 mails in 6 parts on 2 computers", "and that one is missing");
same(lib.phaseText({ ...over, phase: "combining", synth_model: "big:40b", synth_device: "Studio" }, true), "Writing about all 24 mails together on Studio with big:40b…", "the last lines, about all of them");
same([lib.phaseText({ ...over, phase: "cancelled" }, false), lib.phaseText({ ...over, phase: "error", error: "None of the parts came back." }, false)], ["Stopped", "None of the parts came back."], "stopped, or come to nothing, as every long task says it");
// Eighty parts are as short as twelve, and of many that went back the newest three show.
const many = { ...over, steps: Array.from({ length: 80 }, (_, i) => ({ ...over.steps[0], id: "s" + i })), pile: { ...over.pile, back: Array.from({ length: 9 }, (_, i) => ({ step: "s1", device: "Laptop", what: `Mail ${i} is missing.`, mended: true })) } };
h = lib.pileCard(many, key, false);
same([lights(h).length, (h.match(/<li /g) || []).length, (h.match(/class="plan-foot"/g) || []).length], [80, 1, 4], "eighty lights, a line, and the notes");
same(words(h).includes("6 more like these before. | Sent back to Laptop: Mail 6 is missing."), true, "how many more there were");
// What a model or a person wrote stays words.
const odd = { ...over, steps: [{ ...over.steps[0], title: 'Shop 1: <img src=x onerror="x">', device: "<b>Attic</b>" }] };
same(/<img|<b>Attic/.test(lib.pileCard(odd, key, true)), false, "a name with marks in it is no page of its own");

console.log(`${checks} checks, ${fails} failed`);
process.exit(fails ? 1 : 0);
