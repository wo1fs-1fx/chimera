// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const W = 600, H = 720, CELL = 150, BX = 75, BY = 150;
const at = (i) => T.at((BX + (i % 3 + 0.5) * CELL) / W, (BY + (Math.floor(i / 3) + 0.5) * CELL) / H); // a cell's middle on the screen
const set = (cells, turn) => Object.assign(game, { state: "playing", board: cells.split("").map((c) => (c === "." ? "" : c)), turn, result: null, winLine: null, cpuIn: 0.45 });
T.assert(window.game && game.state === "title", "it opens on its title screen");
const [sx, sy] = T.at(0.5, 0.5);
await T.tap(sx, sy);
await T.until(() => game.state === "playing" && game.turn === "X" && game.board.every((c) => !c), 1000, "a tap starts the first round, you first");

// Tapping a square plays it; the computer answers; a taken square does nothing
const [x4, y4] = at(4);
await T.tap(x4, y4);
T.assert(game.board[4] === "X" && game.turn === "O", "tapping a square puts your X there");
await T.until(() => game.board.filter((c) => c === "O").length === 1 && game.turn === "X", 2000, "the computer answers with an O");
const before = game.board.join();
await T.tap(x4, y4);
T.assert(game.board.join() === before && game.turn === "X", "a taken square does nothing");
const free = game.board.findIndex((c) => !c);
await T.key("Digit" + (free + 1));
T.assert(game.board[free] === "X", "the digit keys 1-9 play a square");

// The arrows move a cursor and Space plays it
set(".........", "X");
game.cursor = 4;
await T.key("ArrowLeft");
await T.key("ArrowUp");
T.assert(game.cursor === 0, "the arrows move the cursor");
await T.key("Space");
T.assert(game.board[0] === "X", "Space plays the cursor's square");

// A line of three wins, and is drawn; a full board is a draw; the computer takes its wins
const scores = { ...game.scores };
set("XX.OO....", "X");
const [x2, y2] = at(2);
await T.tap(x2, y2);
T.assert(game.state === "over" && game.result === "you" && game.winLine.join() === "0,1,2", "three in a row wins, with the line shown");
T.assert(game.scores.you === scores.you + 1, "your win is counted");
set("XOXXOOOX.", "X");
await T.key("Digit9");
T.assert(game.state === "over" && game.result === "draw" && !game.winLine && game.scores.draw === scores.draw + 1, "a full board with no line is a draw");
set("OO.XX.X..", "O");
game.cpuIn = 0;
await T.until(() => game.state === "over", 1000, "the computer plays");
T.assert(game.result === "cpu" && game.board[2] === "O" && game.scores.cpu === scores.cpu + 1, "the computer takes a win when it has one");
set("XX.O.....", "O");
game.cpuIn = 0;
await T.until(() => game.turn === "X", 1000, "the computer plays");
T.assert(game.board[2] === "O", "the computer blocks your line");

// The computer never loses: every way you could play, whoever starts
let games = 0, losses = 0;
function play(board, who) {
  const w = game.winner(board);
  if (w || board.every(Boolean)) { games++; if (w && w.who === "X") losses++; return; }
  if (who === "O") { const m = game.bestMove(board, "O"); board[m] = "O"; play(board, "X"); board[m] = ""; return; }
  for (let i = 0; i < 9; i++) if (!board[i]) { board[i] = "X"; play(board, "O"); board[i] = ""; }
}
play(Array(9).fill(""), "X");
play(Array(9).fill(""), "O");
T.assert(losses === 0 && games > 100, `the computer never loses (${games} games, ${losses} lost)`);

// The next round: whoever didn't start the last one starts
game.state = "over";
game.overAt = performance.now() - 1000;
const starter = game.starter;
await T.key("Enter");
T.assert(game.state === "playing" && game.board.every((c) => !c) && game.starter !== starter && game.turn === game.starter, "Enter starts the next round, the other side first");
if (game.turn === "O") await T.until(() => game.board.includes("O") && game.turn === "X", 2000, "the computer opens");

// R resets the scores
await T.key("KeyR");
T.assert(game.scores.you === 0 && game.scores.cpu === 0 && game.scores.draw === 0, "R resets the scores");
return `tap, digits, arrows and Space played; a win with its line, a draw and a computer win counted; it blocks; it never lost in ${games} games; the next round swaps who starts; R reset the scores`;
