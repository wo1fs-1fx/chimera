---
name: puzzle-games
description: 2048, minesweeper and sudoku puzzles, one HTML file each. A 2048 with slides, merges, swipes, one undo and keep-going past 2048; minesweeper in three sizes with a safe first square, flood fill, flags by right click or long press, chording and a timer; sudoku that makes one-solution puzzles at three levels, with a solver, pencil marks, clashes shown, check, hint and a timer.
metadata:
  game: "true"
  keywords: 2048 game, game 2048, 2048 clone, 2048 puzzle, play 2048, sliding tile game, tile merge, sliding puzzle, minesweeper, mine sweeper, minesweeper game, sudoku, sudoku game, sudoku solver, sudoku generator, number puzzle, logic puzzle, puzzle game, brain teaser
---

# Puzzle games

Three tested one-file puzzles: `templates/game-2048.html` (Tile Merge: slide and merge to 2048), `templates/minesweeper.html` (Minefield) and `templates/sudoku.html`. Each is HTML and CSS (no canvas) with a title screen, `window.game`, and `game.seed(n)` to bring the same tiles, mines or puzzle again.

## When to use
- **game-2048.html**: 2048 and other slide-and-merge games, or any small grid moved by arrows and swipes.
- **minesweeper.html**: minesweeper and other games of hidden squares and flags.
- **sudoku.html**: sudoku and other fill-the-grid logic puzzles that need a generator and a solver.
- Snake or tic-tac-toe: grid-games. Chess or checkers: board-games.

## Procedure
1. Copy the template whole and keep its parts: Settings, Saved best, Random numbers, the puzzle's rules, The game (`window.game`), Drawing, Input. Colours are in the CSS.
2. 2048: Settings `SIZE`, `GOAL`, `FOUR` (how often a new tile is a 4), `COLORS`. The rules are `game.move(dir)` and `check()` (won, or no move left). `game.set(rows)` puts tiles down.
3. Minesweeper: `LEVELS` (cols, rows, mines) and `HOLD_MS`. The rules are `open()` (flood fill), `chord()`, `flag()` and `lay()`, which lays the mines at the first open. `game.load([squares])` puts mines down.
4. Sudoku: `LEVELS` (how many numbers it starts with). `solve(grid, limit)` counts solutions; `generate(clues)` takes numbers out of a random full grid while one solution stays. The moves are `enter(d, note)`, `erase()`, `hint()`, `check()` and `pause()`.
5. Keep each title screen's list of controls true to the keys.

## Pitfalls
- Random numbers come from the seeded `random()`, never `Math.random`, so a seed repeats a game.
- 2048: walk the tiles from the side they slide to and mark merged ones, so a tile merges once a move. A move that changes nothing adds no tile and isn't kept for undo.
- Minesweeper: lay the mines after the first tap, away from it and its 8 neighbours. Flood fill with a list, not recursion. Prevent `contextmenu` for the right click; a long press is a timer that `pointerup` cancels.
- Sudoku: after taking each number out, check `solve(puzzle, 2).count === 1`. Hard stops at about 24 numbers, the fewest that keep one solution.
- A clock keeps a start time and adds up the time spent when it pauses; it doesn't count ticks.
- `localStorage` only inside `try`; pointer events for mouse and touch; buttons use `click`; keys by `e.code`.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages. `tests/game-2048.test.js`: a seed repeats the tiles; slides and merges all four ways, each tile once a move (2 2 2 2 makes 4 4), plus one new tile; the score; a move that changes nothing; a swipe; one undo; 2048 wins and play goes on; a full board ends it. `tests/minesweeper.test.js`: no mine on the first square or around it, the flood opens exactly the right squares, flags by right click and by holding, the cursor and F, chording to a win, a wrong flag and a mine lose, the clock stops, and all three sizes. `tests/sudoku.test.js`: Easy, Medium and Hard puzzles each have one solution with 38, 30 and about 24 numbers, made in well under a second; taps, keys and the pad; clashes in red; given numbers stay; pencil marks, cleared from the squares a number sees; check; hint; pause; solving it.
