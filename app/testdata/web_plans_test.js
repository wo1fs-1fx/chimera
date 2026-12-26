// A plan in a reply, read as steps, and what a person changed in its drawing (web/plan-read.js): node testdata/web_plans_test.js
"use strict";
const path = require("path");
const { readPlan, readBoard, rowsOf, dropped, planChanges, planMessage } = require(path.join(__dirname, "..", "web", "plan-read.js"));
let ran = 0, failed = 0;
const check = (ok, what, got) => { ran++; if (!ok) { failed++; console.log("FAIL:", what, got === undefined ? "" : "\n      " + JSON.stringify(got)); } };
const same = (got, want, what) => check(JSON.stringify(got) === JSON.stringify(want), what, got);

// ---------- finding it in a reply ----------
const short = (p) => p && p.rows.map((r) => r.map((s) => s.name + (s.lines.length ? ` [${s.lines.join("|")}]` : "")).join(" + "));
const DUNGEON = `Here's a plan you can finish in a weekend.

## A dungeon game in a weekend

1. **Decide the rules**: lives, how you win, what you can pick up.
2. **Draw the characters**: a hero and two monsters. (At the same time as step 3.)
3. **Build the level**: one dungeon with three rooms.
4. **Write the combat** – sword swings, damage.
5. **Test with a friend**
   - watch where they get stuck
   - write it down

Want me to start with the rules?`;
let p = readPlan(DUNGEON, "make me a plan for a small dungeon game");
same(short(p), ["Decide the rules [lives, how you win, what you can pick up.]", "Draw the characters [a hero and two monsters.] + Build the level [one dungeon with three rooms.]", "Write the combat [sword swings, damage.]",
  "Test with a friend [watch where they get stuck|write it down]"], "a numbered list with its names in bold");
check(p.title === "A dungeon game in a weekend", "its title", p.title);
check(readPlan(DUNGEON, "") !== null, "it says itself that it's a plan");
same(short(readPlan(`### Phase 1: Core mechanics (Day 1)
- Set up the project
- [ ] Movement and a camera
### Phase 2: The world
Some words between.
* Rooms and doors
### Phase 3: Polish
1. Sound
2. A menu

---
- not part of it`, "how would you build it?")), ["Core mechanics (Day 1) [Set up the project|Movement and a camera]", "The world [Rooms and doors]", "Polish [Sound|A menu]"], "phases as headings, with their points");
same(short(readPlan("**Day 1: Paris**\n- Louvre\n\n**Day 2: Lyon**\n- food\n\n**Day 3: Nice**", "three days in france")), ["Day 1: Paris [Louvre]", "Day 2: Lyon [food]", "Day 3: Nice"], "days in bold keep their day");
same(short(readPlan("Outline:\n1. Step 1: Pick a name\n2. Step 2: Buy the domain\n3. Step 3: Write the page. It can be short.", "")), ["Pick a name", "Buy the domain", "Write the page [It can be short.]"], "steps that count twice");
same(short(readPlan("The plan:\n\n1. Buy wood\n2. Cut it (in parallel with step 3)\n3. Mix the glue\n4. Glue it", "")), ["Buy wood", "Cut it (in parallel with step 3) + Mix the glue", "Glue it"], "at the same time, said by the earlier one");
for (const [what, text, asked] of [["films", "1. **Heat** (1995)\n2. **Ronin**\n3. **Thief**", "give me three heist films"], ["instructions", "Follow these steps:\n1. Open Settings\n2. Tap General\n3. Tap Reset", "how do i reset my phone"],
  ["two steps", "My plan:\n1. Buy it\n2. Use it", "plan"], ["code", "The plan:\n```\n1. one\n2. two\n3. three\n```", "plan"], ["words", "A plan needs a goal.", "what is a plan?"], ["nothing", "", ""],
  ["what a long paste speaks of", "1. Thirty hours\n2. Three halls\n3. 2.8 TB", "List the figures in this. " + "It holds many words. ".repeat(20) + "The schedule has three phases."], ["dots", "Plan:\n1. ....\n2. ..oo\n3. ....", ""]]) {
  check(readPlan(text, asked) === null, "no plan: " + what, short(readPlan(text, asked)));
}
check(readPlan("Plan:\n" + Array.from({ length: 60 }, (_, i) => `${i + 1}. Thing ${i + 1}`).join("\n"), "") === null, "sixty steps are no drawing");

// ---------- reading a drawing ----------
const box = (id, name, x, y, o = {}) => [{ id, type: "rectangle", x, y, width: 320, height: 60, ...o }, { id: id + "t", type: "text", containerId: id, text: name, x, y, width: 100, height: 20 }];
const arrow = (from, to, o = {}) => ({ id: from + to, type: "arrow", x: 0, y: 0, width: 9, height: 9, startBinding: { elementId: from }, endBinding: { elementId: to }, ...o });
const base = [...box("a", "Design", 0, 0), ...box("b", "Build\n• wood\n• glue", 0, 100), ...box("c", "Test", 0, 200), ...box("d", "Publish", 0, 300), arrow("a", "b", { customData: { chain: true } })];
const was = readBoard(base);
same(short(was), ["Design", "Build [wood|glue]", "Test", "Publish"], "boxes from the top down");
check(!was.links.length && !was.loose, "the arrows Chimera drew say nothing");
const without = (l, ...ids) => l.map((e) => (ids.includes(e.id) || ids.includes(e.containerId) ? { ...e, isDeleted: true } : e));
const put = (l, id, x, y) => l.map((e) => (e.id === id || e.containerId === id ? { ...e, x, y } : e)), words = (l, id, text) => l.map((e) => (e.containerId === id ? { ...e, text } : e));
const told = (now) => { const c = planChanges(was, readBoard(now)); return c.unclear.length ? { ...c } : c.changes; };
same(told(base), [], "nothing changed");
same(told(base.map((e) => ({ ...e, x: e.x + 4000, y: e.y - 900 }))), [], "the whole drawing dragged");
same(told(words(base, "a", "Design it\nin wood")), ["“Design” now says “Design it”.", "In “Design it”, “in wood” is new."], "renamed, with a line more");
same(told(words(base, "b", "Build\n• oak\n• glue")), ["In “Build”, “wood” now says “oak”."], "a line changed");
same(told(words(base, "b", "Build")), ["In “Build”, “wood” and “glue” were taken out."], "lines taken out");
same(told(put(base, "d", 0, 40)), ["“Publish” was moved: now it comes after “Design” and before “Build”."], "moved up");
same(told(put(base, "c", 400, 100)), ["“Test” was moved: now it comes after “Design” and before “Publish”, at the same time as “Build”."], "put beside another");
same(told(put(base, "a", 0, 900)), ["“Design” was moved: now it comes last, after “Publish”."], "to the end");
{ // two were dragged: those are told, not the ones that made room for them
  const mark = (l, ...ids) => l.map((e) => (ids.includes(e.id) ? { ...e, customData: { step: true, touched: true } } : e)), two = put(put(base, "d", 0, 40), "c", 400, 100);
  same(told(mark(two, "c", "d")), ["“Publish” was moved: now it comes after “Design” and before “Build” and “Test”.", "“Test” was moved: now it comes last, after “Publish”, at the same time as “Build”."], "two that were dragged");
  same(told(mark([...put(base, "b", 0, 250), ...box("n", "Paint", 0, -90)], "b")), ["“Build” was moved: now it comes after “Test” and before “Publish”.", "“Paint” is new: it comes first, before “Design”."], "one that was dragged, and a new one above");
}
same(told(without(base, "c")), ["“Test” was taken out."], "taken out");
same(told([...base, ...box("n", "Paint\n• red", 0, 150)]), ["“Paint” is new: it comes after “Build” and before “Test”. It says: “red”."], "a new one");
same(told([...base, arrow("a", "d")]), ["“Design” has to be done before “Publish”."], "an arrow of the person's");
same(told([...base, arrow("d", "a")]), { changes: ["“Publish” has to be done before “Design”."], unclear: ["An arrow says “Publish” has to be done before “Design”, but it stands after it."] }, "one against the order");
same(told([...base, arrow("a", "zz")]), { changes: [], unclear: ["An arrow isn't joined to a step at both ends, so nothing is said of it."] }, "one that hangs loose");
same(told([...base, { id: "n1", type: "text", text: "use the old\npaint", x: 340, y: 120, width: 90, height: 20 }]), ["A note by “Build”: “use the old paint”."], "a note");
check(planMessage(was, was) === "" && /^I changed your plan in its drawing:\n- “Test” was taken out\.\n\nIts steps are now:\n1\. Design\n2\. Build\n3\. Publish\n\nWrite the whole plan again/.test(planMessage(was, readBoard(without(base, "c")))), "what goes to the model", planMessage(was, readBoard(without(base, "c"))));
check(/your plan “A game” in its drawing[^]*2\. Build and Test \(at the same time\)/.test(planMessage({ ...was, title: "A game" }, readBoard(put(base, "c", 400, 100)))), "with its title, and what goes on at the same time");

// ---------- where a dragged box lands ----------
const at = (id, x, y, h = 60) => ({ id, x, y, w: 320, h }), rows = [["a"], ["b"], ["c"]], stand = [at("a", 0, 0), at("b", 0, 100), at("c", 0, 200)];
const drop = (id, x, y) => dropped(stand.map((b) => (b.id === id ? at(id, x, y) : b)), rows, new Set([id]));
same(drop("c", 0, 52), [["a"], ["c"], ["b"]], "between two rows");
same(drop("c", 20, 85), [["a"], ["c"], ["b"]], "on top of one, a little higher");
same(drop("c", 20, 115), [["a"], ["b"], ["c"]], "on top of one, a little lower");
same(drop("c", 330, 110), [["a"], ["b", "c"]], "beside one");
same(drop("c", -330, 0), [["c", "a"], ["b"]], "on its left");
same(drop("a", 0, 500), [["b"], ["c"], ["a"]], "far below");
same(dropped([...stand, at("n", 400, 95)], rows, new Set(["n"])), [["a"], ["b", "n"], ["c"]], "a new one beside another");
same(rowsOf([at("x", 340, 4), at("y", 0, 0), at("z", 0, 80)]).map((r) => r.map((b) => b.id)), [["y", "x"], ["z"]], "rows read left to right");

console.log(`${ran - failed} of ${ran} checks passed`);
process.exit(failed ? 1 : 0);
