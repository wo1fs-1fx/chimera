// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const sq = (i) => $("board").children[i];
const clues = () => game.given.filter(Boolean).length;
const filled = (g) => [...Array(27).keys()].every((u) => { const ds = g.filter((_, i) => UNITS[i].includes(u)); return ds.length === 9 && new Set(ds).size === 9 && !ds.includes(0); });
const unique = () => { const r = solve(game.values, 2); return r.count === 1 && r.grid.join() === game.solution.join(); };
T.assert(window.game && game.state === "title" && !$("title").classList.contains("hide"), "it opens on its title screen");
game.seed(11);
await T.key("Space");
T.assert(game.state === "playing" && game.level === 0 && $("title").classList.contains("hide"), "Space starts an Easy puzzle");
T.assert(filled(game.solution) && game.values.every((v, i) => !v || v === game.solution[i]), "its solution has 1 to 9 once in every row, column and box, and agrees with what's given");
T.assert(unique() && clues() === 38, `it has one solution, which the solver finds, and starts with 38 numbers (${clues()})`);

// Taps, keys and the pad put numbers in; a number twice in a row, column or box shows red; given numbers stay
const empty = game.values.findIndex((v) => !v), right = game.solution[empty];
await T.click(sq(empty));
T.assert(game.sel === empty && sq(empty).classList.contains("sel"), "a tap selects a square");
await T.key("Digit" + right);
T.assert(game.values[empty] === right && sq(empty).textContent === String(right), "a digit key puts its number in");
await T.key("Backspace");
T.assert(!game.values[empty] && sq(empty).textContent === "", "Backspace takes it out");
const given = PEERS[empty].find((j) => game.given[j]), clash = game.values[given];
await T.key("Digit" + clash);
T.assert(sq(empty).classList.contains("bad") && sq(given).classList.contains("bad"), "a number its row, column or box already has shows both in red");
await T.click('[data-act="erase"]');
T.assert(!game.values[empty] && !sq(given).classList.contains("bad"), "Erase takes it out, and the red goes");
await T.click(sq(given));
await T.key("Digit" + ((clash % 9) + 1));
T.assert(game.values[given] === clash, "a given number can't be changed");
await T.click(sq(empty));
await T.click(`#pad [data-d="${right}"]`);
T.assert(game.values[empty] === right, "the number pad puts numbers in");
await T.click(`#pad [data-d="${right}"]`);
T.assert(!game.values[empty], "the same number again takes it out");

// Pencil marks
await T.key("KeyN");
T.assert(game.noting && $("notes").classList.contains("on"), "N turns notes on");
for (const d of [1, 2, 3, 2]) await T.key("Digit" + d);
T.assert(game.notes[empty] === ((1 << 1) | (1 << 3)) && sq(empty).classList.contains("notes") && sq(empty).textContent === "13", "digits put pencil marks on and off");
await T.key("KeyN");
const other = PEERS[empty].find((j) => !game.values[j]);
game.select(other);
await T.key("Digit1");
T.assert(game.values[other] === 1 && game.notes[empty] === 1 << 3, "a number put in takes its mark off the squares it sees");
await T.key("Backspace");
game.select(empty);
window.dispatchEvent(new KeyboardEvent("keydown", { code: "Digit7", key: "&", shiftKey: true, bubbles: true }));
T.assert(!game.values[empty] && game.notes[empty] & (1 << 7), "Shift and a digit puts a mark without notes on");

// Check and hint
const wrong = (right % 9) + 1;
await T.key("Digit" + wrong);
await T.key("KeyC");
T.assert(game.wrong.length === 1 && game.wrong[0] === empty && sq(empty).classList.contains("bad") && /1 wrong/.test($("status").textContent), "Check marks the wrong number");
await T.key("KeyH");
T.assert(game.values[empty] === right && sq(empty).classList.contains("hint"), "a hint puts the right number in");
game.select(40);
await T.key("ArrowRight");
await T.key("KeyS");
await T.key("ArrowLeft");
await T.key("KeyW");
await T.key("ArrowUp");
T.assert(game.sel === 31, "the arrows and WASD move the selection");

// The clock, and pause
await T.wait(1100);
T.assert(game.time() >= 1, "the clock runs");
await T.key("KeyP");
const t = game.time();
T.assert(game.state === "paused" && !$("paused").classList.contains("hide"), "P pauses and covers the grid");
await T.wait(1100);
T.assert(game.time() === t, "the clock stops while paused");
await T.key("KeyP");
T.assert(game.state === "playing", "P goes on");

// Solving it
for (let i = 0; i < 81; i++) if (game.values[i] !== game.solution[i]) { game.select(i); game.enter(game.solution[i], false); }
T.assert(game.state === "over" && $("board").classList.contains("done") && /Solved/.test($("status").textContent), "every square right solves it");
await T.key("Space");
T.assert(game.state === "title", "Space goes back to the title");

// Medium and Hard: fewer numbers, still one solution, made quickly
game.seed(5);
await T.key("Digit2");
T.assert(game.level === 1 && clues() === 30 && unique(), `Medium starts with 30 numbers and one solution (${clues()})`);
game.menu();
game.seed(6);
const t0 = performance.now();
await T.click('#title [data-level="2"]');
const ms = performance.now() - t0;
T.assert(game.level === 2 && clues() <= 27 && unique(), `Hard starts with ${clues()} numbers and one solution`);
T.assert(ms < 1500, `a Hard puzzle is made in ${Math.round(ms)} ms`);
return `Easy 38, Medium 30, Hard ${clues()} numbers, each with one solution; taps, keys and the pad; clashes in red; pencil marks; check and hint; pause; solved; a Hard puzzle in ${Math.round(ms)} ms`;
