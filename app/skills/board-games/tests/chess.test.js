// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const cell = (s) => document.querySelector(`#board [data-sq="${square(s)}"]`);
const tap = (s) => T.click(cell(s));
const on = (s) => game.pos.b[square(s)];
const perft = (pos, d) => (d ? moves(pos).reduce((n, m) => n + perft(m.after, d - 1), 0) : 1);
T.assert(window.game && game.state === "title" && !$("title").classList.contains("hide"), "it opens on its title screen");
await T.key("Space");
T.assert(game.state === "playing" && game.you === "w" && game.pos.turn === "w", "Space starts a game as White");

// The rules: how many positions 1, 2 and 3 moves on from known positions (perft), with castling, en passant, promotions, pins and checks
for (const [fen, want] of [
  [START, "20,400,8902"],
  ["r3k2r/p1ppqpb1/bn2pnp1/3PN3/1p2P3/2N2Q1p/PPPBBPPP/R3K2R w KQkq - 0 1", "48,2039"],
  ["8/2p5/3p4/KP5r/1R3p1k/8/4P1P1/8 w - - 0 1", "14,191,2812"],
  ["r3k2r/Pppp1ppp/1b3nbN/nP6/BBP1P3/q4N2/Pp1P2PP/R2Q1RK1 w kq - 0 1", "6,264,9467"],
  ["rnbq1k1r/pp1Pbppp/2p5/8/2B5/8/PPP1NnPP/RNBQK2R w KQ - 1 8", "44,1486"],
]) {
  const got = want.split(",").map((_, d) => perft(parseFEN(fen), d + 1)).join();
  T.assert(got === want, `legal moves from ${fen}: ${got}, not ${want}`);
}

// A tap picks a piece up and shows its moves, a second tap moves it; the computer answers
await tap("e2");
T.assert(game.sel === square("e2") && document.querySelectorAll("#board .dot").length === 2, "tapping a pawn shows its two moves");
await tap("e4");
T.assert(on("e4") === "P" && game.pos.ep === square("e3") && cell("e4").classList.contains("last") && cell("e2").classList.contains("last"),
  "tapping e4 moves it there, marked as the last move");
await T.until(() => game.history.length === 2 && game.pos.turn === "w", 4000, "the computer answers");
let t0 = performance.now();
think(parseFEN("r1bq1rk1/pp2bppp/2n1pn2/3p4/2PP4/2N1PN2/PP3PPP/R2QKB1R w KQ - 0 8"));
const took = performance.now() - t0;
T.assert(took < 1200, `the computer answers a middlegame within about a second (${Math.round(took)} ms)`);

// Check, checkmate and stalemate
game.load("3r2k1/5ppp/8/8/8/8/5PPP/6K1 b - - 0 1");
await T.until(() => game.state === "over", 4000, "the computer plays");
T.assert(game.result === "checkmate" && game.last.to === square("d1") && /computer wins/.test($("status").textContent), "the computer finds a mate in one (Rd1)");
game.load("6k1/5ppp/8/8/8/8/5PPP/3R2K1 w - - 0 1");
await tap("d1");
await tap("d8");
T.assert(game.state === "over" && game.result === "checkmate" && /you win/.test($("status").textContent), "Rd8 mates: you win");
game.load("7k/5Q2/6K1/8/8/8/8/8 b - - 0 1");
T.assert(game.state === "over" && game.result === "stalemate" && /draw/.test($("status").textContent), "no legal move and no check is stalemate, a draw");
game.load("4k3/8/8/8/8/8/8/R3K3 w - - 0 1");
await tap("a1");
await tap("a8");
T.assert(inCheck(game.pos) && document.querySelector("#board .check") === cell("e8"), "a rook on the king's rank gives check, shown on the king");
await T.until(() => game.pos.turn === "w", 4000, "the computer answers the check");
T.assert(!inCheck({ ...game.pos, turn: "b" }) && game.pos.b.indexOf("k") > 7, "its king steps out of check");

// Castling (and not through or out of check), en passant, promotion
game.load("r3k2r/pppppppp/8/8/8/8/PPPPPPPP/R3K2R w KQkq - 0 1");
await tap("e1");
T.assert(game.targets.filter((m) => m.castle).length === 2, "the king can castle either way");
await tap("c1");
T.assert(on("c1") === "K" && on("d1") === "R" && !on("a1") && !/[KQ]/.test(game.pos.castle), "castling long moves the rook too and ends White's rights");
T.assert(!moves(parseFEN("4k3/8/8/8/8/8/5r2/4K2R w K - 0 1")).some((m) => m.castle), "no castling across an attacked square");
T.assert(!moves(parseFEN("4k3/8/8/8/8/8/8/r3K2R w K - 0 1")).some((m) => m.castle), "no castling out of check");
game.load("4k3/8/8/3pP3/8/8/8/4K3 w - d6 0 1");
await tap("e5");
T.assert(cell("d6").classList.contains("ring"), "the pawn on e5 may take en passant on d6");
await tap("d6");
T.assert(on("d6") === "P" && !on("d5"), "taking en passant removes the pawn that went past");
game.load("8/P6k/8/8/8/8/8/K7 w - - 0 1");
await tap("a7");
await tap("a8");
T.assert(game.picking && game.picking.length === 4 && !$("picker").classList.contains("hide"), "a pawn on the last rank asks what it becomes");
await T.click('#picks [data-k="3"]');
T.assert(on("a8") === "N" && !game.picking, "picking the knight makes it a knight");
game.load("4k3/8/8/8/8/8/p7/4K3 b - - 0 1");
await T.until(() => game.pos.turn === "w", 4000, "the computer moves");
T.assert(on("a1") === "q", "the computer makes its pawn a queen");

// What's taken shows; undo; flip; back to the title and playing Black
game.load("4k3/8/8/3q4/8/8/3R4/4K3 w - - 0 1");
T.assert(think(game.pos).to === square("d5"), "the computer would take a queen left loose");
await tap("d2");
await tap("d5");
T.assert($("tyou").textContent === "♛", "the queen you took shows under You took");
await T.until(() => game.pos.turn === "w", 4000, "the computer answers");
await T.click("#undo");
T.assert(game.history.length === 0 && on("d5") === "q" && on("d2") === "R" && $("tyou").textContent === "", "Undo takes back your move and the answer");
await T.key("KeyF");
T.assert(game.flipped && document.querySelector("#board div").dataset.sq === "63", "F turns the board round");
await tap("d2");
T.assert(game.sel === square("d2"), "taps find the right square on a turned board");
await T.key("KeyN");
T.assert(game.state === "title" && !$("title").classList.contains("hide"), "N goes back to the title screen");
await T.key("KeyB");
T.assert(game.state === "playing" && game.you === "b" && game.flipped, "B plays Black, with Black at the bottom");
await T.until(() => game.history.length === 1, 4000, "the computer opens as White");
return `perft right in 5 positions; tap to move; mates found and given; stalemate; check; castling; en passant; promotion picked; undo, flip, Black; a middlegame answer in ${Math.round(took)} ms`;
