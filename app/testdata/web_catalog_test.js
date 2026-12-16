// Run by catalog_test.go with Node, given the catalog as the page gets it. Models → Browse shows the
// month each model came out ("Released Dec 2026", by its licence), marks those out in the last 60 days
// New, lists the catalog Newest first when asked (kept between visits) and shows the engine builds,
// each judged on the memory it uses and set up by hand.
"use strict";
const fs = require("fs"), path = require("path");
const app = fs.readFileSync(path.join(__dirname, "..", "web", "app.js"), "utf8");
const fn = (name) => {
  const at = app.indexOf(`function ${name}(`);
  if (at < 0) throw new Error(`app.js has moved: no ${name}`);
  return app.slice(at, app.indexOf("\n}\n", at) + 2);
};
const line = (start) => {
  const at = app.indexOf(start);
  if (at < 0) throw new Error(`app.js has moved: no ${start}`);
  return app.slice(at, app.indexOf("\n", at));
};
const names = ["releasedDate", "releasedMonth", "releasedDay", "releasedNew", "releasedLine", "catalogNewest", "listWords", "pickedRoles", "recommendTip"];
const code = [line("const MONTHS = "), line("const NEW_DAYS = "), line("const ROLE_WORDS = "), ...names.map(fn), `return { ${names.join(", ")}, NEW_DAYS };`].join("\n");
const { releasedDate, releasedMonth, releasedDay, releasedNew, releasedLine, catalogNewest, pickedRoles, recommendTip, NEW_DAYS } = new Function(code)();

for (const [where, needle, what] of [
  ["renderCatalog", 'catalogOrder === "newest" ? catalogNewest(', "Newest first lists the catalog with catalogNewest"],
  ["renderCatalog", "${newMark(c)}", "a catalog card has the New mark"],
  ["renderCatalog", "${releasedHTML(c)}", "a catalog card says when it came out and its licence"],
  ["renderCatalog", "const picked = pickedRoles(S.catalog.roles || []);", "the cards know this computer's picks"],
  ["renderCatalog", 'const tip = dim ? "" : recommendTip(c, picked);', "a card's Recommended mark comes from recommendTip, never on a dimmed card"],
  ["renderCatalog", '${tip ? `<span class="best" title="${esc(tip)}.">Recommended</span>` : ""}', "the mark's tooltip says which jobs"],
  ["renderPicks", "releasedMonth(c.released)", "a pick shows the month it came out"],
  ["renderBuilds", "<small>uses ${esc(gb1(b.mem_gb))} in memory</small>", "an engine build says the memory it keeps, not its download"],
  ["renderBuilds", "Set up by hand for now", "an engine build says it's set up by hand"],
  ["renderBuilds", "https://huggingface.co/${esc(b.repo)}", "an engine build links its repo"],
  ["setCatalogOrder", 'localStorage.setItem("chimera.catalog.order"', "the order is kept between visits"],
  ["renderModels", "renderBuilds();", "the Models page draws the engine builds"],
]) if (!fn(where).includes(needle)) throw new Error("app.js has moved: " + what);
if (!app.includes('localStorage.getItem("chimera.catalog.order") === "newest"')) throw new Error("app.js has moved: the order kept isn't read back");
if (NEW_DAYS !== 60) throw new Error(`New lasts ${NEW_DAYS} days, not 60`);

let fails = 0, checks = 0;
const eq = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };

// Dates as catalog.go gives them: a day, a month, or none.
eq(releasedDate("2026-12-04") && releasedDate("2026-12-04").toISOString(), "2026-12-04T00:00:00.000Z", "a day");
eq(releasedDate("2026-12") && releasedDate("2026-12").toISOString(), "2026-12-01T00:00:00.000Z", "a month alone is its first day");
for (const s of ["", "unknown", undefined, null, "2026-02-31", "2026-13", "2026-12-4", "Dec 2026", "2026-12-04T10:00"]) eq(releasedDate(s), null, `${JSON.stringify(s)} isn't a date`);
eq(releasedMonth("2026-12-04"), "Dec 2026", "a day's month");
eq(releasedMonth("2025-08-05"), "Aug 2025", "another");
eq(releasedMonth("2024-01"), "Jan 2024", "a month");
eq(releasedMonth(""), "", "none");
eq(releasedDay("2026-12-04"), "December 4, 2026", "the whole day, for its tooltip");
eq(releasedDay("2026-12"), "December 2026", "a month alone");
eq(releasedDay("unknown"), "", "none");
eq(releasedLine({ released: "2026-12-04", license: "Apache 2.0" }), "Released Dec 2026 · Apache 2.0", "the card's line");
eq(releasedLine({ released: "", license: "MIT" }), "MIT", "no date: the licence alone");
eq(releasedLine({ released: "2026-12" }), "Released Dec 2026", "no licence: the date alone");
eq(releasedLine({}), "", "neither");

// New: out in the last 60 days, seen at 18:00 UTC on Dec 15, 2026.
const now = Date.UTC(2026, 11, 15, 18);
for (const [s, want] of [
  ["2026-12-15", true], ["2026-12-04", true], ["2026-10-17", true], ["2026-10-16", false], ["2025-08-05", false],
  ["2026-11", true], // from Nov 1 it's surely in the last 60 days
  ["2026-10", false], // from Oct 1 it might not be, so it isn't marked
  ["2026-12-16", true], // a day ahead: a time zone where it's already the 16th
  ["2026-12-18", false], ["", false], ["unknown", false],
]) eq(releasedNew(s, now), want, `New for ${JSON.stringify(s)}`);

// Newest first: by date, a month before its own month's days, those with none last, ties in the catalog's order.
const items = [
  { tag: "a", released: "2025-08-05" }, { tag: "b", released: "" }, { tag: "c", released: "2026-12-04" },
  { tag: "d", released: "2026-12" }, { tag: "e", released: "2026-11-24" }, { tag: "f", released: "2026-12-04" }, { tag: "g" },
];
const before = JSON.stringify(items);
eq(catalogNewest(items).map((c) => c.tag), ["c", "f", "d", "e", "a", "b", "g"], "newest first");
eq(JSON.stringify(items), before, "the catalog's own order is left as it was");
eq(catalogNewest([]), [], "nothing to list");

// Recommended: this computer's picks, and models recommended for a job that fit here with room to spare.
const picked = pickedRoles([{ role: "planner", tag: "q4" }, { role: "coding", tag: "q4" }, { role: "audio", tag: "g26" }, { role: "images", tag: "" }]);
eq([...picked.entries()], [["q4", ["planner", "coding"]], ["g26", ["audio"]]], "the jobs each pick is for");
eq(recommendTip({ tag: "q4", fit: "comfortable", recommended_for: ["general", "coding"] }, picked),
  "Recommended for general and coding. This computer's pick for planning and coding", "a recommended model that's a pick");
eq(recommendTip({ tag: "g12", fit: "comfortable", recommended_for: ["audio"] }, picked), "Recommended for audio in", "a recommended model that fits, not the pick");
eq(recommendTip({ tag: "g12", fit: "tight", recommended_for: ["audio"] }, picked), "", "a recommended model that's a tight fit");
eq(recommendTip({ tag: "z", fit: "comfortable" }, pickedRoles([{ role: "images", tag: "z" }])), "This computer's pick for making images", "a pick nobody recommended");
eq(recommendTip({ tag: "x", fit: "comfortable" }, picked), "", "neither");

// The real catalog, as the page gets it.
const real = JSON.parse(fs.readFileSync(process.argv[2], "utf8"));
const tags = (list) => list.map((c) => c.tag);
const newest = catalogNewest(real.items);
eq(tags(newest).slice(0, 4), ["qwen4:35b-a3b", "flint-1.1:40b-a2b", "frob/ternary-bonsai-2.5", "inkling-2-mini:26b-a5b"], "the four from Dec 2026 lead Newest first");
eq(newest[newest.length - 1].tag, "bge-m3:567m", "the oldest last");
for (let i = 1; i < newest.length; i++) {
  const a = releasedDate(newest[i - 1].released), b = releasedDate(newest[i].released);
  if (a && b && a < b) eq(newest[i].tag, `after ${newest[i - 1].tag}`, "Newest first is in order");
}
eq(real.items.filter((c) => c.released ? !releasedMonth(c.released) : releasedLine(c) !== c.license).map((c) => c.tag), [],
  "every catalog model shows the month it came out, or only its licence when that isn't known");
eq(real.items.filter((c) => !c.license).map((c) => c.tag), [], "every catalog model shows its licence");
eq(real.items.filter((c) => releasedNew(c.released, now)).map((c) => c.tag).sort(),
  ["flint-1.1:40b-a2b", "frob/ternary-bonsai-2.5", "inkling-2-mini:26b-a5b", "phonon", "qwen4:35b-a3b"], "New on Dec 15, 2026");
eq(releasedLine(real.items.find((c) => c.tag === "qwen4:35b-a3b")), "Released Dec 2026 · Apache 2.0", "Qwen 4's line");
const flash = real.builds.find((b) => b.quant === "UD-IQ4_XS" && /Flash Next/.test(b.label));
eq(flash && releasedLine(flash), "Released Aug 2026 · Qwen Community License 1.0", "Flash Next's line names its licence");
eq(!!(flash && flash.license_note), true, "and says what it asks");
eq(real.builds.every((b) => b.mem_gb > 0 && b.mem_gb < b.size_gb), true, "every engine build keeps less in memory than it downloads");
const realPicked = pickedRoles(real.roles);
eq(real.items.filter((c) => recommendTip(c, realPicked)).map((c) => c.tag).sort(),
  ["gemma4:12b", "gemma4:26b", "gemma4:e4b", "qwen3-embedding:0.6b", "qwen3.5:2b", "qwen4:35b-a3b", "x/z-image-turbo"], "marked Recommended on a 96 GB Mac");
eq(recommendTip(real.items.find((c) => c.tag === "qwen4:35b-a3b"), realPicked),
  "Recommended for general, coding, reasoning, images in and planning. This computer's pick for planning, general, coding, reasoning and images in", "Qwen 4's mark on a 96 GB Mac");

console.log(`${checks - fails}/${checks} checks passed`);
if (fails) process.exit(1);
