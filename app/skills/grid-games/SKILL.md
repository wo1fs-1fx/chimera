---
name: grid-games
description: Grid games in one HTML file: snake, and tic-tac-toe vs the computer. A snake that grows by eating, speeds up and turns with the arrows, WASD or a swipe (walls or wrap-around), and a tic-tac-toe whose minimax computer never loses, with the winning line drawn and the scores kept.
metadata:
  game: "true"
  keywords: snake, snake game, grid game, tic tac toe, tic-tac-toe, tictactoe, noughts and crosses, x and o, three in a row, connect four, four in a row, gomoku, puzzle grid, computer opponent, ai opponent
---

# Grid games

Two tested one-file grid games: `templates/snake.html` (Grid Crawler, real time on a grid of cells) and `templates/tic-tac-toe.html` (Three in a Row, turn-based against a computer that never loses). Both keep the parts of the canvas-game base.

## When to use
- Start from **snake.html** for real-time games on a grid: snake and its variants, light trails, anything that steps one cell at a time on a timer.
- Start from **tic-tac-toe.html** for turn-based board games, against the computer or a friend: bigger tic-tac-toe, connect four, gomoku, any game of placing pieces on cells.
- For chess or checkers, start from board-games; for 2048, minesweeper or sudoku, from puzzle-games; for free movement, from canvas-game or top-down-shooter.

## Procedure
Snake:
1. Copy `templates/snake.html` whole and keep its parts: Settings, Canvas that fits the window, Input, Sound, Saved best score, Helpers, The game, Drawing and The loop.
2. Settings: `CELL`, `COLS`, `ROWS` (the board), `TICK`, `TICK_MIN`, `TICK_STEP` (the speed), `START_LENGTH`, `GROW` and `WRAP`.
3. The rules are in `game.move()` (one move a tick) and `game.turn()` (queued turns); food goes in `placeFood()`.

Tic-tac-toe:
1. Copy `templates/tic-tac-toe.html` whole and keep its parts: Settings, Canvas, Input, Sound, Saved scores, Helpers (the rules and the computer's play), The game, Drawing and The loop.
2. Another board or rules: change `LINES`, the board's size (`CELL`, `BX`, `BY`, and the 3s in `cellAt` and `middle`) and `winner()`. Full minimax suits 3 × 3; on bigger boards, limit its depth and score positions, or it takes far too long.
3. Two players on one screen: skip the computer's turn in `game.step()` and let `place()` take either side.

## Pitfalls
- Snake: one turn a move, and a turn straight back is refused (`turn()`), or two quick keys make it run into itself. Let the tail move away before testing the body for a crash, unless it's growing.
- Snake: put food only on free cells; with none left, the board is full.
- Tic-tac-toe: the computer moves only on its turn, after the check for a win or a draw; a move onto a taken cell does nothing.
- Keep each game's `window.game` and its states (snake: title, playing, paused, over; tic-tac-toe: title, playing, over).
- `localStorage` only inside `try` (the chat's preview is a sandbox), sounds only after a key or tap, `e.code` for keys, pointer events for mouse and touch, as in canvas-game.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages; both load with no errors. `tests/snake.test.js`: Space starts it, it moves a cell at a time, the arrows turn it, a turn straight back is ignored, two quick turns are kept in order, eating scores, grows and speeds it up with new food on a free cell, a swipe turns it, P pauses, a wall ends it with the best kept, running into itself ends it, and with wrapping it comes in on the other side. `tests/tic-tac-toe.test.js`: a tap starts it with you first, a tap, the digit keys and the arrows with Space play squares, a taken square does nothing, three in a row wins with its line drawn and counted, a full board is a draw, the computer takes its wins and blocks yours, it loses none of the 613 possible games whoever starts, the next round swaps who starts, and R resets the scores.
