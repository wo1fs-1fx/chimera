---
name: space-shooter
description: Space shooter in one HTML file: waves, a boss and power-ups. A vertical shmup: the ship flies by arrows, WASD or a drag and fires by Space (by itself on touch); waves of three enemy kinds from a WAVES array (kind, count, formation, path) fire back, a boss with a health bar every fourth wave, power-ups (spread, rapid, shield) on timers; lives, score and best, a parallax starfield, explosions.
metadata:
  game: "true"
  keywords: space shooter, spaceship game, space ship game, spaceship shooter, shoot em up, shmup, bullet hell, vertical shooter, scrolling shooter, arcade shooter, alien invaders, alien shooter, space invaders, galaga, galaxy shooter, starfighter
---

# Space shooter

A tested one-file vertical shooter, Starward: `templates/space-shooter.html`, portrait (600 × 900), built on canvas-game's parts.

## When to use
- Shooters seen from above with stars scrolling past: shoot 'em ups, shmups, bullet hell, alien invaders, galaxy and starfighter games.
- Moving and aiming freely in an arena: top-down-shooter; 3D: first-person-3d; other arcade games: canvas-game.

## Procedure
1. Copy `templates/space-shooter.html` whole and keep its parts: Settings, Canvas that fits the window, Input, Saved best score, Helpers, The game, Drawing and The loop.
2. Change the Settings first: `TITLE`, `COLORS`, `SHIP_SPEED`, `FIRE_EVERY`, `LIVES`, `SAFE` (seconds safe after a hit) and `BEST_KEY`.
3. Enemies are `KINDS`: `r`, `hp` (hits), `speed`, `points`, `sides` (the polygon drawn), `color`, `fire` (seconds between volleys), `aim` (each shot's angle off the line to the ship: `[0]` aims one, `[-0.3, 0, 0.3]` a fan) and `drop` (a power-up's chance, else `POWER_CHANCE`). The boss is the kind `boss`.
4. `WAVES` is a list of waves, each a list of groups `{ kind, count, formation, path, at }` (`at`: seconds in). `FORMATIONS` give the i-th of n its x and delay. Paths: `straight`, `sine` (weaves), `dive` (turns at the ship once) and `hover` (stops and sways, firing). `BOSS_EVERY` makes every 4th wave the boss; then the waves start over.
5. Power-ups are `POWERS` (`secs`, `color`, `letter`); their effects are in `update()` (`power.spread`, `power.rapid`) and `hurt()` (`power.shield`). A new one: add it to `POWERS` and `start()`, and read `game.power.<name>`.
6. Sounds: add canvas-game's Sound part (`unlockAudio`, `SOUNDS`, `sfx`), left out to keep the file small, and call `sfx` on shots, kills and catches.
7. Keep `window.game` and the states title, playing, paused and over.

## Pitfalls
- Everything is a circle (`x`, `y`, `r`) and `touching(a, b)` tests two. Hits on the ship test its small `core` (radius 8), so near misses feel fair.
- Shots, enemy shots (`bolts`), power-ups (`drops`) and enemies leave their lists each step once spent or off screen.
- A wave ends only when its `queue` is empty and no enemy is left; `nextWaveIn` then counts the break. Set it to stop the waves.
- Hits do nothing while `ship.safe` or the shield lasts.
- `localStorage` only inside `try`; `e.code` for keys; a drag moves the ship as far as the pointer moves (`pointer.drag`), with no pointer capture.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages (sandboxed, 1280 × 800), by `tests/space-shooter.test.js`, its chance fixed: its title, the star layers scrolling, near ones faster; Space starts wave 1 from `WAVES[0]`, six darts in a line that weave; the arrows and WASD fly the ship, kept on screen; Space fires straight up; a dart falls to one shot (100), a gunner to three (250), with sparks; a gunner fires at the ship; a hit costs a life, then a moment safe; spread fires three, rapid twice as often, the shield takes a shot, each runs out; wave 4 is the boss with its health, firing a fan of five, felled for 5000 and a power-up; the waves come round again; P pauses (nothing moves); a drag moves the ship as far as the pointer and fires by itself; the last life ends it with the best kept; Space plays again from wave 1.
