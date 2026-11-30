---
name: endless-runner
description: Endless runner in one HTML file: jump, duck, take coins. A side-scroller where the runner runs by itself, faster and faster: Space, ↑ or a tap jumps (held, higher), ↓ or a swipe down ducks, low obstacles to jump and high ones to duck under, coins, a distance score and saved best, a city skyline in parallax and a slow turn from day to night.
metadata:
  game: "true"
  keywords: endless runner, endless running, runner game, running game, auto runner, auto-runner, infinite runner, endless run, dino game, dinosaur game, t-rex runner, chrome dino, jump and duck, side scrolling runner, side-scrolling runner, obstacle runner
---

# Endless runner

A tested one-file auto-runner, Skyline Dash: run through a city at dusk, jump the low barriers, duck under the hanging bars and take the coins, faster and faster. `templates/endless-runner.html` keeps the parts of the canvas-game base.

## When to use
- Games where the player runs on by itself and only jumps or ducks: endless and infinite runners, dodge-the-cactus games, running past obstacles for distance.
- For running and jumping on platforms with levels, use platformer; for flying through gaps with one button, one-button-flyer.

## Procedure
1. Copy `templates/endless-runner.html` whole and keep its parts: Settings, Canvas that fits the window, Input, Sound, Saved best score, Helpers, The game, Drawing and The loop.
2. Tune it in Settings: `GRAVITY`, `JUMP` and `JUMP_CUT` (a held jump is about 135 units high, a quick tap about 65), `FALL`, `SPEED`, `TOP_SPEED` and `SPEED_UP`, `TALL` and `LOW` (the runner standing and ducking), `CLEAR` (the gap under a high obstacle: more than `LOW`, less than `TALL`), `SLIDE`, `HIGH_AFTER` and `CYCLE` (seconds from day to night and back).
3. New obstacles: make them in `game.spawn()` (a box `x`, `y`, `w`, `h` with a `kind`), give the kind a colour in `COLORS` and draw it in `draw()`. `game.spawnIn` is the distance to the next one; keep it longer than a jump covers (`speed` × 0.8).
4. The look: `COLORS.day` and `COLORS.night` (top and bottom of the sky), the buildings in `CITY` and `skyline()` (each layer moves at a share of the speed: lower is further away), the runner at the end of `draw()`.
5. The score is in `game.update()`: a point a metre (10 units) and 10 a coin (`game.coinsTaken`). Keep `window.game` and the states title, playing, paused and over.

## Pitfalls
- The world moves, not the runner: everything ahead moves left by `speed × dt` a step, and `game.dist` grows. The runner's `y` is its feet; `GROUND` is the ground's top.
- Things are boxes by their centre and size; the runner's box (`body` in `update()`) is a little smaller than it looks, so near misses feel fair.
- A high obstacle's box goes up to the top of the screen, so it can't be jumped over; ducking makes the runner `LOW` tall.
- A press of jump counts for 0.12 s before landing (`p.buffer`), and letting go early cuts the jump short.
- A tap jumps at once; a swipe down (40 units, finger held) ducks for `SLIDE` seconds, and in the air drops the runner first.
- `localStorage` only inside `try` (the chat's preview is a sandbox), sounds only after a key or tap, `e.code` for keys, pointer events for mouse and touch, as in canvas-game.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages, by `tests/endless-runner.test.js`: it loads with no errors on its title; Space starts a run that goes on by itself, faster, scoring by the metre; Space, ↑ and W jump, a tap lower than a held key; ↓ and S duck, and in the air drop at once; a tap jumps, a swipe down ducks; a jump clears a low obstacle, ducking passes under a high one; a coin scores 10; obstacles come by themselves, low ones first, then both kinds, with room between; P pauses (nothing moves); day turns to night, the sky darker; a high obstacle hit standing ends the run, the best kept; Space runs again; a low obstacle ends that run too.
