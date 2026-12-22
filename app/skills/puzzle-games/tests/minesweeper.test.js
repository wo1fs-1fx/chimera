// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const sq = (i) => $("board").children[i];
const tap = (i, ms) => T.tap(...T.at(0.5, 0.5, `#board [data-i="${i}"]`), ms);
const rightClick = (i) => {
  const r = sq(i).getBoundingClientRect(), at = { bubbles: true, clientX: r.left + 4, clientY: r.top + 4, pointerId: 1, isPrimary: true };
  sq(i).dispatchEvent(new PointerEvent("pointerdown", { ...at, button: 2, buttons: 2 }));
  sq(i).dispatchEvent(new PointerEvent("pointerup", { ...at, button: 2, buttons: 0 }));
};
T.assert(window.game && game.state === "title" && !$("title").classList.contains("hide"), "it opens on its title screen");
await T.key("Space");
T.assert(game.state === "playing" && game.cells.length === 81 && !game.laid && $("left").textContent === "10", "Space starts Easy: 9 × 9 and 10 mines, not laid yet");

// The first square is safe, and the squares around it; a 0 opens all around it, and on
game.seed(3);
await tap(40);
T.assert(game.laid && game.cells.filter((c) => c.mine).length === 10 && [40, ...game.around(40)].every((j) => !game.cells[j].mine),
  "no mine on the first square opened or around it");
const want = new Set();
for (const todo = [40]; todo.length; ) { const j = todo.pop(); if (!want.has(j)) { want.add(j); if (!game.cells[j].n) todo.push(...game.around(j)); } }
T.assert(game.cells.every((c, j) => c.open === want.has(j)) && want.size > 9, `the 0 opened the right ${want.size} squares`);
T.assert(game.cells.every((c, j) => !c.open || sq(j).textContent === (c.n ? String(c.n) : "")), "open squares show how many mines are around them");
// (the clock on screen is drawn again every quarter second, so it may show a second that much late)
await T.until(() => game.time() >= 1 && Number($("clock").textContent) >= 1, 3000, "the clock runs from the first square");

// Flags: a right click, or a press held; a flagged square doesn't open
const shut = game.cells.findIndex((c) => !c.open);
rightClick(shut);
T.assert(game.cells[shut].flag && $("left").textContent === "9" && sq(shut).textContent === "⚑", "a right click flags a square, and the count goes down");
await tap(shut);
T.assert(!game.cells[shut].open, "a flagged square doesn't open");
await tap(shut, 700);
T.assert(!game.cells[shut].flag && !game.cells[shut].open && $("left").textContent === "10", "holding a press takes the flag off again, without opening");
await tap(shut, 700);
T.assert(game.cells[shut].flag && !game.cells[shut].open, "and holding again puts it back");

// A known layout: mines on squares 0 and 2 of the top row
game.load([0, 2]);
T.assert(game.mines === 2 && game.cells[1].n === 2 && game.cells[10].n === 2 && game.cells[9].n === 1, "the numbers count the mines around");
await tap(10);
T.assert(game.cells[10].open && game.opened === 1, "a number opens just itself");
game.cursor = 9;
await T.key("ArrowUp");
await T.key("KeyF");
T.assert(game.cursor === 0 && game.cells[0].flag && sq(0).classList.contains("cur"), "the arrows move a cursor and F flags");
game.flag(2);
await tap(10);
T.assert(game.state === "over" && game.won && game.opened === 79, "a number tapped with all its flags set opens the rest: here, all of it, a win");
T.assert(/Cleared/.test($("status").textContent) && game.best[0] === game.time(), "the time is kept as the best");

game.load([0, 2]);
await tap(10);
game.flag(0);
game.flag(9); // wrong: 9 is safe, 2 is the mine
await tap(10);
T.assert(game.state === "over" && !game.won && game.boom === 2 && sq(2).classList.contains("boom") && sq(9).textContent === "✕",
  "with a wrong flag, opening around a number hits the mine: lost, the wrong flag crossed");
const t = game.time();
await T.wait(1100);
T.assert(game.time() === t, "the clock stops at the end");

game.load([0, 2]);
await tap(80);
T.assert(game.opened === 78 && game.state === "playing", "from the far corner it opens all but the mines and the square between them");
await T.key("Space"); // the cursor is on square 0: a mine
T.assert(game.state === "over" && !game.won && game.boom === 0 && sq(2).textContent === "✹", "opening a mine loses and shows the others");
await T.key("Space");
T.assert(game.state === "playing" && !game.laid, "Space starts a new game");

// The other sizes
await T.key("Digit2");
T.assert(game.cells.length === 256 && $("left").textContent === "40" && document.querySelector('header [data-level="1"]').classList.contains("on"), "2 is Medium: 16 × 16, 40 mines");
await tap(120);
T.assert(game.cells.filter((c) => c.mine).length === 40 && !game.cells[120].mine, "40 mines laid, not on the first square");
await T.click('header [data-level="2"]');
await tap(240);
T.assert(game.cells.length === 480 && game.cells.filter((c) => c.mine).length === 99 && game.cells[240].open, "Hard is 30 × 16 with 99 mines");
return `safe first square and its ring; flood opened ${want.size}; flags by right click and by holding; cursor and F; chording to a win; a wrong flag and a mine lose; clock stops; three sizes`;
