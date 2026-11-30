// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const rows = () => game.values();
const count = () => rows().flat().filter(Boolean).length;
// The board is `want` plus one new 2 or 4 on a cell `want` leaves empty (where it lands is random).
const plusOne = (want) => {
  const got = rows().flat(), w = want.flat(), diff = got.map((x, i) => (x !== w[i] ? i : -1)).filter((i) => i >= 0);
  return diff.length === 1 && !w[diff[0]] && (got[diff[0]] === 2 || got[diff[0]] === 4);
};
T.assert(window.game && game.state === "title" && !$("title").classList.contains("hide"), "it opens on its title screen");
game.seed(7);
await T.key("Space");
T.assert(game.state === "playing" && count() === 2 && game.score === 0 && $("title").classList.contains("hide"), "Space starts with two tiles");
const first = rows().join("|");
game.seed(7);
game.start();
T.assert(rows().join("|") === first, "the same seed brings the same tiles");

// Tiles slide as far as they go; two of a number merge, each once a move; the score adds the merged tiles
game.set([[2, 2, 2, 2], [4, 0, 4, 8], [2, 4, 8, 16], [0, 0, 0, 2]]);
await T.key("ArrowLeft");
T.assert(plusOne([[4, 4, 0, 0], [8, 8, 0, 0], [2, 4, 8, 16], [2, 0, 0, 0]]), "left: 2 2 2 2 makes 4 4 and 4 _ 4 8 makes 8 8, plus a new tile: " + rows().join("|"));
T.assert(game.score === 16, "the score adds the merged tiles: " + game.score);
game.set([[2, 0, 0, 0], [2, 0, 0, 0], [0, 0, 0, 0], [4, 0, 0, 0]]);
await T.key("KeyW");
T.assert(plusOne([[4, 0, 0, 0], [4, 0, 0, 0], [0, 0, 0, 0], [0, 0, 0, 0]]), "W slides up, and the new 4 doesn't merge again: " + rows().join("|"));
game.set([[4, 0, 0, 0], [4, 0, 0, 0], [8, 0, 0, 0], [8, 0, 0, 2]]);
await T.key("ArrowDown");
T.assert(plusOne([[0, 0, 0, 0], [0, 0, 0, 0], [8, 0, 0, 0], [16, 0, 0, 2]]), "down merges from the bottom up: " + rows().join("|"));
game.set([[0, 2, 2, 0], [0, 0, 0, 0], [0, 0, 0, 0], [0, 0, 0, 0]]);
await T.key("KeyD");
T.assert(plusOne([[0, 0, 0, 4], [0, 0, 0, 0], [0, 0, 0, 0], [0, 0, 0, 0]]), "D slides right: " + rows().join("|"));
game.set([[2, 4, 0, 0], [0, 0, 0, 0], [0, 0, 0, 0], [0, 0, 0, 0]]);
await T.key("ArrowLeft");
T.assert(rows().join("|") === "2,4,0,0|0,0,0,0|0,0,0,0|0,0,0,0", "a move that changes nothing adds no tile");

// A swipe moves too
game.set([[0, 0, 0, 2], [0, 0, 0, 0], [0, 0, 0, 0], [0, 0, 0, 0]]);
const b = $("board"), r = b.getBoundingClientRect(), x = r.left + r.width / 2, y = r.top + r.height / 2;
const pe = (type, px) => b.dispatchEvent(new PointerEvent(type, { clientX: px, clientY: y, bubbles: true, pointerId: 1, pointerType: "touch", isPrimary: true }));
pe("pointerdown", x); pe("pointermove", x - 20); pe("pointermove", x - 70); pe("pointermove", x - 140); pe("pointerup", x - 140);
T.assert(plusOne([[2, 0, 0, 0], [0, 0, 0, 0], [0, 0, 0, 0], [0, 0, 0, 0]]), "a swipe left slides left, once: " + rows().join("|"));
await T.wait(200);
T.assert(document.querySelectorAll("#board .tile:not(.empty)").length === count(), "each tile is drawn once");

// One undo
game.set([[2, 2, 0, 0], [0, 0, 0, 0], [0, 0, 0, 0], [0, 0, 0, 0]], 100);
await T.key("ArrowLeft");
T.assert(game.score === 104 && game.best >= 104 && $("best").textContent === String(game.best), "the score and best go up");
await T.key("KeyU");
T.assert(rows().join("|") === "2,2,0,0|0,0,0,0|0,0,0,0|0,0,0,0" && game.score === 100, "U takes the move back");
await T.key("ArrowRight");
await T.click('[data-act="undo"]');
await T.click('[data-act="undo"]');
T.assert(rows()[0].join() === "2,2,0,0" && game.score === 100, "the Undo button takes back one move, and only one");

// Making 2048 wins (keep going), and a full board with no merge left ends it
game.set([[1024, 1024, 0, 0], [0, 0, 0, 0], [0, 0, 0, 0], [0, 0, 0, 0]]);
await T.key("ArrowLeft");
T.assert(game.state === "won" && !$("end").classList.contains("hide") && /2048/.test($("end-title").textContent), "making 2048 wins");
await T.key("Space");
T.assert(game.state === "playing" && game.kept && $("end").classList.contains("hide"), "Space keeps going");
await T.key("ArrowRight");
T.assert(game.state === "playing" && rows()[0][3] === 2048, "and play goes on");
game.set([[2, 4, 2, 4], [4, 2, 4, 2], [2, 4, 2, 4], [4, 2, 4, 8]]);
T.assert(game.state === "over" && /No moves/.test($("end-title").textContent) && !$("end").classList.contains("hide"), "no merge and no space left ends the game");
await T.key("Space");
T.assert(game.state === "playing" && count() === 2 && game.score === 0, "Space plays again");
await T.key("KeyN");
T.assert(game.state === "playing" && count() === 2, "N starts again");
return "seeded starts; slides and merges in all four ways (once each); no-op moves add nothing; a swipe; one undo; best score; 2048 wins and keeps going; game over; new games";
