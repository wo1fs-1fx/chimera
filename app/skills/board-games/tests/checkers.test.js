// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const cell = (r, c) => document.querySelector(`#board [data-sq="${r * 8 + c}"]`);
const tap = (r, c) => T.click(cell(r, c));
const on = (r, c) => game.board[r * 8 + c];
const has = (r, c, cls) => cell(r, c).classList.contains(cls);
const rows = (...r) => r.join("");
T.assert(window.game && game.state === "title" && !$("title").classList.contains("hide"), "it opens on its title screen");
await T.key("Space");
T.assert(game.state === "playing" && game.turn === 1, "Space starts a game, you first");
T.assert(game.board.filter((p) => p === 1).length === 12 && game.board.filter((p) => p === -1).length === 12, "twelve men each");
T.assert(game.moves().length === 7 && has(5, 0, "can") && !has(6, 1, "can"), "seven opening moves, the men that can move marked");

// A tap picks a man up and shows where it can go; a tap there moves it; the computer answers
await tap(5, 2);
T.assert(has(5, 2, "sel") && has(4, 1, "dot") && has(4, 3, "dot"), "tapping a man shows its two moves");
await tap(4, 3);
T.assert(on(4, 3) === 1 && on(5, 2) === 0 && has(4, 3, "last"), "tapping a dot moves it there, marked as the last move");
await T.until(() => game.turn === 1 && game.history.length === 2, 4000, "the computer answers");
const t0 = performance.now();
think(parse(START), 1);
const took = performance.now() - t0;
T.assert(took < 1200, `the computer answers within about a second (${Math.round(took)} ms)`);

// Taking is a must; a jump goes on while it can, a square at a time; the men taken are faded as it goes
game.load(rows(".......o", "........", "........", "..o.....", ".x...x..", "........", "........", "........"));
T.assert(game.moves().length === 1 && game.moves()[0].caps.length === 1 && /must take/.test($("status").textContent), "a capture is the only move allowed");
await tap(4, 5);
T.assert(!game.path.length && !has(4, 5, "can"), "a man that can't take can't be picked up");
await tap(4, 1);
await tap(2, 3);
T.assert(on(2, 3) === 1 && on(3, 2) === 0 && on(4, 1) === 0, "jumping takes the man jumped over");
game.load(rows(".......o", "........", "...o....", "........", ".o......", "x.......", "........", "........"));
await tap(5, 0);
await tap(3, 2);
T.assert(game.path.join() === "40,26" && has(4, 1, "gone") && has(3, 2, "sel") && has(1, 4, "dot") && on(4, 1) === -1, "after the first jump it waits for the next one");
await tap(1, 4);
T.assert(on(1, 4) === 1 && on(4, 1) === 0 && on(2, 3) === 0 && game.last.path.length === 3, "a double jump takes both men");

// Crowning: a man on the far row is a king, which moves both ways; a man crowned by a jump stops there
game.load(rows(".......o", "..x.....", "........", "........", "........", "........", "........", "........"));
await tap(1, 2);
await tap(0, 1);
T.assert(on(0, 1) === 2 && has(0, 1, "king"), "a man reaching the far row is crowned");
await T.until(() => game.turn === 1, 4000, "the computer answers");
await tap(0, 1);
T.assert(has(1, 0, "dot") && has(1, 2, "dot"), "a king may move back");
await tap(1, 2);
T.assert(on(1, 2) === 2, "the king moved back");
game.load(rows("........", "..o.o...", ".x......", "........", "........", "........", "........", "........"));
const [m] = game.moves();
T.assert(game.moves().length === 1 && m.crown && m.path.length === 2, "a man crowned by a jump stops there, though a king could jump on");

// The computer: it takes the double jump over the single one
game.load(rows("........", "........", ".o.....o", "..x...x.", "........", "..x.....", "........", "........"), -1);
await T.until(() => game.turn === 1, 4000, "the computer moves");
T.assert(on(3, 2) === 0 && on(5, 2) === 0 && on(6, 1) === -1, "the computer takes two men with a double jump");

// The end: no pieces or no move left loses; 40 moves each with nothing taken or crowned is a draw
game.load(rows("........", "........", "........", "..o.....", ".x......", "........", "........", "........"));
await tap(4, 1);
await tap(2, 3);
T.assert(game.state === "over" && game.result === "you" && /You win/.test($("status").textContent), "taking the last man wins");
game.load(rows(".o......", "x.x.....", "...x....", "........", "........", "........", "........", "........"), -1);
T.assert(game.state === "over" && game.result === "you", "a side with no move left loses");
game.load(rows("...O....", "........", "........", "........", "........", "........", "........", "....X..."));
game.quiet = 79;
await tap(7, 4);
await tap(6, 3);
T.assert(game.state === "over" && game.result === "draw" && /draw/.test($("status").textContent), "40 moves each with nothing taken is a draw");

// Undo, a new game, the title
await T.key("Space");
T.assert(game.state === "title", "Space after the end goes to the title");
await T.key("Space");
await tap(5, 0);
await tap(4, 1);
await T.until(() => game.turn === 1 && game.history.length === 2, 4000, "the computer answers");
await T.click("#undo");
T.assert(game.history.length === 0 && game.board.join() === parse(START).join() && game.turn === 1, "Undo takes back your move and the answer");
await T.key("KeyN");
T.assert(game.state === "title" && !$("title").classList.contains("hide"), "N goes back to the title screen");
return `7 opening moves; tap to move; forced capture; double jump a square at a time; crowning and kings moving back; a crowned man stops; the computer double-jumps; win, no-move loss, 40-move draw; undo; answer in ${Math.round(took)} ms`;
