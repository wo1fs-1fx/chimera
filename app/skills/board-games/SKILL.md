---
name: board-games
description: Chess and checkers vs the computer, one HTML file each. Chess with every rule (check, mate, stalemate, castling, en passant, promotion) and an alpha-beta computer that answers within a second; 8 × 8 checkers with forced captures, multi-jumps and kings against a minimax computer. Tap to move, legal moves shown, last move marked, undo.
metadata:
  game: "true"
  keywords: chess, chess game, play chess, chess ai, chess engine, chess board, chessboard, chess app, checkers, checkers game, play checkers, draughts, board game, board game against the computer, strategy board game
---

# Board games

Two tested one-file games against the computer: `templates/chess.html` and `templates/checkers.html` (English draughts). The board is HTML squares coloured by CSS, pieces are Unicode chess symbols or CSS discs, so a tap lands on a square. Both have the same parts: Settings, The rules, The computer, The game (`window.game`), Drawing, Input.

## When to use
- Start from **chess.html** for chess and its variants: another start position, a position to solve, two players on one screen.
- Start from **checkers.html** for checkers or draughts, and other 8 × 8 games of moving and jumping pieces.
- Tic-tac-toe, connect four or gomoku: grid-games. Card games: card-games.

## Procedure
Chess:
1. Copy `templates/chess.html` whole. Keep `moves()`, `attacked()`, `play()` and the search as they are: they're tested move by move.
2. Settings: `AI_DEPTH` (3; 2 is easier, 4 stronger), `AI_MS` (the most it may think), `VALUE`, `START` (a FEN). Colours are in the CSS (`.l`, `.d`, `.w`, `.b`).
3. `pos.b` is 64 squares from a8 to h1 holding FEN letters. `moves(pos)` gives the legal moves, each with `after` (the position it makes); `think(pos)` the computer's.
4. `game.load(fen)` plays on from any position. Two players: in `next()`, instead of the computer's `setTimeout`, set `you` to `pos.turn`.

Checkers:
1. Copy `templates/checkers.html` whole.
2. Settings: `AI_DEPTH` (4), `MAN`, `KING`, `DRAW_MOVES`, `START` (8 rows of `x` `X` `o` `O` `.`, yours at the bottom).
3. Rules are in `moves(b, s)`: men taking backwards or flying kings change `rows` and `hop()`; "take the most" keeps only the longest jumps.
4. A move is a path of squares; the player taps each square it lands on (`game.path`).

## Pitfalls
- The computer moves in a `setTimeout` after `CPU_MS` and its search stops at `AI_MS`: keep both, or a deep search freezes the page.
- A move is legal only if `moves()` gives it. In chess a move leaving the own king attacked is dropped in `add()`; castling also needs empty squares between and no attacked square on the king's way.
- Past the depth the search plays out captures only; promotions there make the computer put off promoting.
- The black glyphs (♚♛♜♝♞♟) serve both sides, coloured by CSS. Outline white pieces with `-webkit-text-stroke`; on black ones it turns their inner lines white.
- The board takes `pointerdown` (mouse and touch); buttons use `click`; keys by `e.code`; `localStorage` only inside `try`.
- Undo puts back whole positions from `history`; don't reverse moves.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages. `tests/chess.test.js`: move counts from five known positions (the start: 20, 400, 8,902 after 1 to 3 moves; others with castling, en passant, promotions and pins), tap to pick up and move with the last move marked, a middlegame answer well under a second, a mate in one found and given, stalemate, check shown, castling both ways but not across or out of check, en passant, promotion with a choice, what each side took, undo, flip, playing Black. `tests/checkers.test.js`: 7 opening moves, tap to move, a forced capture, a double jump tapped square by square, crowning and a king moving back, a man crowned by a jump stops, the computer prefers a double jump, a win, a loss with no move left, the 40-move draw, undo.
