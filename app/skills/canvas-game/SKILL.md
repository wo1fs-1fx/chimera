---
name: canvas-game
description: 2D canvas game base in one HTML file (loop, keys, touch, score). A small complete game with a canvas that fits the window, a steady game loop, keyboard, mouse and touch, title, pause and game-over screens, a saved best score and sounds made in code. For any 2D arcade game no other game skill covers.
metadata:
  game: "true"
  keywords: game, games, 2d game, arcade, arcade game, canvas game, html game, browser game, mini game, minigame, dodger, clicker, breakout, pong, asteroids
---

# Canvas game

A tested one-file starting point for 2D browser games. `templates/canvas-game.html` is a small complete game, Star Dodger (dodge the falling blocks, catch the stars), built on the parts every game needs.

## When to use
- Any 2D game or toy that runs in the page: arcade, dodging, catching, clicking, bat-and-ball, simple physics.
- Look at the other game skills first, which start closer to their kind of game: platformer, endless-runner, one-button-flyer, racing-game, top-down-shooter, turn-based-battle, grid-games and card-games. For 3D, use voxel-world, first-person-3d or three-scene.

## Procedure
1. Copy `templates/canvas-game.html` whole and keep its parts: Settings, Canvas that fits the window, Input, Sound, Saved best score, Helpers, The game, Drawing and The loop.
2. Change the settings first: `TITLE`, `COLORS`, `W` and `H` (the game's own size in game units: 960 × 540 is landscape, 540 × 960 portrait) and `BEST_KEY`.
3. Write the new game in `game.start()` (set everything up), `game.update(dt)` (one step while playing) and `draw()`. Move things by speed × `dt` (seconds), so they move the same on every screen.
4. Read input with `isDown("left")` for keys held now and `wasPressed("action")` for one press; `pointer.x`, `pointer.y`, `pointer.down` and `pointer.pressed` are the mouse or finger in game units. Add keys to `BIND`.
5. Call `game.over()` when the player loses; `sfx("coin")`, `burst(x, y, color)` and `game.shake = 8` make hits and catches feel good. Add sounds to `SOUNDS` as `[from Hz, to Hz, seconds, wave]`.
6. Keep `window.game = game` and the four states: title, playing, paused and over.

## Pitfalls
- `localStorage` throws in a sandboxed page, as in Chimera's chat: only touch it inside `try`, as `loadBest` and `saveBest` do.
- Sound only starts after a key, click or tap; `sfx` does nothing before that. Don't load sound or picture files: draw with the canvas and make sounds in code.
- Use `e.code` (like `KeyA`), not `e.key`, so keys work on every keyboard layout. The keys in `BIND` don't scroll the page.
- Use pointer events (`pointerdown`, `pointermove`, `pointerup`) for mouse and touch alike, not `click` or `touchstart` as well, or one tap counts twice.
- Keep the one `requestAnimationFrame` loop: playing again calls `game.start()`, which only resets the state. A second loop would run the game twice as fast.
- Things are boxes by their centre (`x`, `y`) and size (`w`, `h`); `hit(a, b)` tests two of them. Remove what leaves the screen.
- `text()` sets the font, alignment and colour each time, since the canvas keeps them between calls.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages (sandboxed, 1280 × 800), by `tests/canvas-game.test.js`: it loads with no errors and isn't blank, opens on its title screen, Space starts it, the arrow keys and WASD move the player, P pauses (nothing moves) and goes on, catching a star scores 50, losing ends it and keeps the best score, Space plays again from 0, and holding the mouse to one side moves the player there.
