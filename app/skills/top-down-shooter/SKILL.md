---
name: top-down-shooter
description: Top-down wave shooter in one HTML file: move, aim with the mouse, shoot. WASD or arrows move, the mouse aims and holding it (or Space) shoots, enemies chase in waves (fast runners and tough brutes), health with a short safe time after a hit, health pickups, a wave counter, score and best.
metadata:
  game: "true"
  keywords: shooter, top-down shooter, top down shooter, twin-stick, twin stick, arena shooter, survival game, wave survival, horde, zombies, zombie, shooting game, enemies chase
---

# Top-down shooter

A tested one-file arena shooter, Hold the Line: survive waves of enemies that chase you, shooting where the mouse points. `templates/top-down-shooter.html` keeps the parts of the canvas-game base.

## When to use
- Seen-from-above games where the player moves freely and shoots: wave survival, zombie or monster hordes, twin-stick arenas, defend-the-spot games.
- For a side view, start from platformer; for a ship flying up a scrolling screen, from space-shooter; for a game without shooting, from canvas-game.

## Procedure
1. Copy `templates/top-down-shooter.html` whole and keep its parts: Settings, Canvas that fits the window, Input, Sound, Saved best score, Helpers, The game, Drawing and The loop.
2. Tune it in Settings: `PLAYER_SPEED`, `MAX_HP`, `INVULN`, `BULLET_SPEED`, `FIRE_EVERY`, `HEAL_CHANCE`, and the enemy kinds in `KINDS` (size `r`, `speed`, `hp` in hits, `points`).
3. A new kind of enemy: add it to `KINDS` and `COLORS`, put it in the waves in `game.nextWave()` (which builds each wave's `queue`), and draw it in `draw()`; enemies chase the player in `update()`.
4. Weapons: change what `update()` pushes into `game.bullets` (several bullets at angles for a spread, a bigger `r` for a heavy shot).
5. Keep `window.game` and the states title, playing, paused and over.

## Pitfalls
- Everything is a circle (`x`, `y`, `r`) and `touching(a, b)` tests two of them; keep new things circles too.
- Aim from the pointer only once it has been used (`pointer.used`); before that, aim the way the player last moved, or keyboard players shoot at the middle of the screen.
- Remove bullets that hit or leave the arena, and dead enemies, every step: the lists otherwise grow without end.
- A wave ends only when its `queue` is empty and no enemy is left; `nextWaveIn` then counts down the break. Clear both to stop the waves.
- Hits on the player: only when its `invuln` is 0, or touching enemies drain all health at once.
- `localStorage` only inside `try` (the chat's preview is a sandbox), sounds only after a key or click, `e.code` for keys, and pointer events for mouse and touch (a finger aims and shoots where it holds). For moving on a phone, add an on-screen stick.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages, by `tests/top-down-shooter.test.js`: it loads with no errors, Enter starts wave 1, D and the arrows move, with only keys it aims the way it moved and Space shoots that way, the mouse aims and holding it shoots at it, P pauses (nothing moves), a runner falls to one shot (10 points) and a brute to four (40), enemies chase the player, a touch costs one health and the next hit does nothing for a moment, a pickup heals, a cleared wave brings a bigger one, losing the last health ends it with the best score kept, and Enter plays again from wave 1.
