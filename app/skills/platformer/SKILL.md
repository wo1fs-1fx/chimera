---
name: platformer
description: Side-view platform game in one HTML file: run, jump, stomp, flag. Levels written as rows of letters, gravity, coyote time, jump buffering and variable jump height, coins, walkers that turn at edges, pits, lives, a camera with a dead zone, parallax hills, two levels and a win screen.
metadata:
  game: "true"
  keywords: platformer, platform game, platforming, jump and run, run and jump, jumping game, side-scroller, side scroller, sidescroller, 2d platformer, obstacle course, vertical jumper, jumper, stomp, mario, doodle jump
---

# Platformer

A tested one-file platform game, Ledge Runner: run and jump through two short levels, collect coins, stomp the walkers and reach the flag. `templates/platformer.html` keeps the parts of the canvas-game base and adds tiles, physics and levels.

## When to use
- Side-view games where a character runs and jumps on platforms: platformers, jump-and-run, side-scrollers, obstacle courses, levels with coins and enemies.
- A climb-up jumper (platform to platform, going up) starts here too: make the levels tall, give the camera a `cam.y` line like the `cam.x` one (with `H`), and put the platforms in the rows.
- Not for top-down games (top-down-shooter) or one-button flying (one-button-flyer).

## Procedure
1. Copy `templates/platformer.html` whole and keep its parts: Settings, Canvas that fits the window, Input, Sound, Saved best score, Helpers (`solid`, `move`), The game, Drawing and The loop.
2. Write the levels in `LEVELS`, one string per row from the top: `#` ground, `o` coin, `e` walker, `P` start, `G` goal, `.` air. Rows may differ in length; a level shorter than the screen (15 rows of 36 units) sits at its bottom; a gap in the bottom row is a pit. One `P` and one `G` per level; add levels by adding arrays.
3. Tune the feel in Settings: `RUN`, `ACCEL`, `GRAVITY`, `JUMP` (about 130 units, 3.5 tiles, at full height), `JUMP_CUT`, `COYOTE`, `BUFFER` and `LIVES`. A full jump crosses a gap of about 5 tiles.
4. A new tile letter: read it in `game.load()` if it's a thing, or in `solid()` if it's ground, and draw it in `draw()`.
5. A new enemy: give it a box (`x`, `y`, `w`, `h`) and speeds (`vx`, `vy`), and move it with `move(e, dt)`, which stops it at ground and says when it hit a wall.

## Pitfalls
- Things are boxes by their centre and size: something standing on a tile has `y` = that tile's top minus half its height.
- Move bodies only through `move()`, one axis at a time; setting `x` or `y` inside ground makes them stick.
- `game.player` is a new object after a lost life: read it again instead of keeping the old one.
- `cam.x` stops at both ends of the level; a level narrower than the screen doesn't scroll.
- A click or tap anywhere jumps. For phones that also need to run, add on-screen buttons that add and remove `ArrowLeft` and `ArrowRight` in `held`.
- `localStorage` only inside `try` (the chat's preview is a sandbox), sounds only after a key or tap, `e.code` for keys, and pointer events for mouse and touch, as in canvas-game.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages, by `tests/platformer.test.js`: it loads with no errors, Space starts level 1, the arrows and A run both ways, a tapped jump goes lower than a held one, coyote time and jump buffering work, P pauses (nothing moves), a coin scores 10, landing on a walker stomps it (50 points, a bounce, no life lost), a walker from the side costs a life and sends the runner back to the start, walkers turn at the edge of their ledge, a pit costs a life, the camera follows within its dead zone, a click jumps, the flag leads to level 2 and its flag wins with the best score kept, Space plays again, and losing the last life ends it.
