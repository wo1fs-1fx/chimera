// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const $ = (s) => document.querySelector(s), S = () => adv.state;
const texts = () => adv.choices().map((c) => c.text);
const entry = () => [...document.querySelectorAll("#log .entry")].pop();
const shown = () => entry().textContent.length, all = () => [...entry().children].map((p) => p.full).join("").length;
const ready = async () => { if (adv.typing) await T.key("Space"); };
const pick = async (text) => { // the choice by its words, with its number key
  await ready();
  const i = texts().indexOf(text);
  T.assert(i >= 0, `"${text}" is a choice here (${texts().join(" | ")})`);
  await T.key("Digit" + (i + 1));
};

T.assert(window.adv && S().scene === adv.STORY.start && $("#log h1").textContent === adv.STORY.title, "it opens on the first scene, under the story's title");
T.assert(adv.check().length === 0, "the story checks out: " + adv.check().join("; "));
const scenes = Object.keys(adv.STORY.scenes).length;
T.assert(scenes >= 8 && scenes <= 12, `the example has 8 to 12 scenes (${scenes})`);
await ready();
T.assert(document.querySelectorAll(".choice").length === 2 && $(".choice kbd").textContent === "1", "its two choices show, numbered");
const r = (s) => $(s).getBoundingClientRect();
T.assert(r(".panel").left >= r("#log").right && r("#choices").top >= r("#log").bottom - 1, "the stats and items sit beside the story, the choices below it");
T.assert(document.documentElement.scrollHeight <= innerHeight && document.documentElement.scrollWidth <= innerWidth, "it fits the window");

// 1 searches the tide pools: its words type out, the choices wait, Space shows it all.
await T.key("Digit1");
T.assert(S().stats.gold === 5 && S().flags.includes("pools"), "1 takes the first choice: +3 gold and a flag");
T.assert(adv.typing && shown() < all() && !$(".choice"), "what it says types out while the choices wait");
const k = shown();
await T.wait(200);
T.assert(shown() > k, "more of it shows as it types");
await T.key("Space");
T.assert(!adv.typing && shown() === all() && /Search the tide pools/.test(entry().textContent) && /\+3 gold/.test(entry().textContent), "Space shows all of it: the choice, what it says and what changed");
T.assert(!texts().includes("Search the tide pools") && /Gold\s*5/.test($("#stats").textContent), "a choice behind a flag is gone once done, and the panel shows the gold");

// A tap takes a choice; stats go up and down.
await T.click(".choice");
T.assert(S().scene === "stair", "a tap on a choice takes it");
await pick("Study the carvings");
T.assert(S().stats.wits === 2, "studying the carvings: +1 wits");
await pick("Hurry down");
await T.key("Enter");
T.assert(!adv.typing && S().scene === "hall" && S().stats.hp === 7 && $(".bar i").style.width === "70%", "hurrying costs 3 HP (Enter shows the text too), and the bar shows 7 of 10");

// A shut choice says what it needs, and its number does nothing.
const door = adv.choices().find((c) => c.text === "Unlock the iron door"), btn = [...document.querySelectorAll(".choice")].find((b) => /iron door/.test(b.textContent));
T.assert(door && door.why === "needs Iron key" && btn.disabled && /needs Iron key/.test(btn.textContent), "the iron door shows it needs the key");
await T.key("Digit" + (texts().indexOf("Unlock the iron door") + 1));
T.assert(S().scene === "hall" && !adv.typing, "its number does nothing");

// Save, buy, load.
await pick("Talk to the net-mender");
await ready();
T.assert(S().scene === "mender" && !texts().includes("Sell her the black pearl"), "a choice with hide: true stays out of sight while it's shut");
await T.click("#save");
T.assert(/Saved/.test($("#note").textContent) && /for this visit/.test($("#note").textContent) === (self.origin === "null"), "Save says it saved, and when that won't last");
await pick("Buy her rope (5 gold)");
await ready();
T.assert(S().items.includes("Tarred rope") && S().stats.gold === 0 && !texts().some((t) => t.startsWith("Buy")), "the rope costs 5 gold, and then the offer is gone (lacks)");
T.assert($("#items").textContent.includes("Tarred rope"), "the rope shows in the inventory");
await T.click("#load");
await ready();
T.assert(S().scene === "mender" && S().stats.gold === 5 && !S().items.includes("Tarred rope") && /save is loaded/.test(entry().textContent), "Load goes back to the save");

// A scene's effects as you arrive (not again while you stay), healing, and a hidden choice that opens.
await pick("Go back to the hall");
await pick("Wade into the deep water");
await ready();
T.assert(S().scene === "pool" && S().stats.hp === 5 && /-2 HP/.test(entry().textContent), "arriving in the cold pool costs 2 HP");
await pick("Dive for the glint below");
T.assert(S().items.includes("Black pearl") && S().stats.hp === 5, "diving finds the pearl, and staying in the pool costs nothing more");
await pick("Drink from the spring");
T.assert(S().stats.hp === 9, "the spring heals 4");
await pick("Wade back to the hall");
await pick("Talk to the net-mender");
await pick("Sell her the black pearl");
T.assert(S().stats.gold === 13 && !S().items.includes("Black pearl"), "with the pearl, the hidden sale shows: +8 gold, the pearl gone");

// The way to the good ending: lore, the riddle, the key, the door, the rope.
await pick("Buy her rope (5 gold)");
await pick("Ask about the bell");
await pick("Answer her riddle");
T.assert(S().flags.includes("lore") && S().items.includes("Iron key") && S().stats.gold === 8, "asking sets a flag; 2 wits answer the riddle for the key");
await pick("Go back to the hall");
await pick("Unlock the iron door");
await ready();
T.assert(S().scene === "chapel" && !S().items.includes("Iron key"), "the key opens the door and is used up");
T.assert(texts()[0] === "Bind its tongue with your rope", "with the lore flag and the rope, binding the bell shows and is open");
await pick("Bind its tongue with your rope");
await ready();
T.assert(S().end === "win" && /The end/.test(entry().textContent) && $("#save").disabled, "binding it is the good ending, and Save is off there");
T.assert(texts().join() === "Start again,Load your save", "an ending offers to start again or load the save");

// Start again; HP 0 is game over; load from there.
await T.key("Numpad1");
await ready();
T.assert(S().scene === "shore" && S().stats.gold === 2 && S().stats.hp === 10 && S().items.join() === "Storm lantern" && !S().flags.length, "Start again (Numpad 1) begins afresh");
await pick("Step through the sea-door");
await pick("Climb down with care");
S().stats.hp = 2;
await pick("Wade into the deep water");
await ready();
T.assert(S().scene === "dead" && S().end === "over" && /The cold takes your breath away/.test(entry().textContent) && /Game over/.test(entry().textContent), "at 2 HP the pool's cold is game over, after its own text");
await pick("Load your save");
await ready();
T.assert(S().scene === "mender" && S().stats.gold === 5 && !S().end, "Load at a game over goes back to the save");
await T.click("#restart");
await ready();
T.assert(S().scene === "shore" && S().stats.gold === 2, "Restart begins again");

// check() finds a story's mistakes.
const found = adv.check({ start: "nowhere", scenes: { a: { text: "x", choices: [{ text: "y", go: "b" }] }, c: { text: "z" } } });
T.assert(found.length === 3 && /start names no scene/.test(found[0]) && found.some((p) => /goes to b/.test(p)) && found.some((p) => /scene c has no text, or no choices/.test(p)), "check() finds scenes that aren't there and dead ends: " + found.join("; "));
return `${scenes} scenes; typed out and skipped with Space and Enter; 1 to 9, Numpad and taps; gold, wits, HP and its bar; items gained, used and sold; flags, a shut door, a hidden sale; save and load; the good ending; HP 0 game over; restart; check()`;
