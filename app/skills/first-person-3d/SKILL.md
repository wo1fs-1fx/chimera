---
name: first-person-3d
description: First-person arena shooter in three.js: waves, aim, shoot. A walled arena with pillars, WASD and mouse look with pointer lock (arrow keys without it), a ray shot by a click or Space with a muzzle flash, glowing drones that chase and hurt on touch in growing waves, health, score and a saved best, and title, pause and game-over screens.
metadata:
  game: "true"
  keywords: first person, first-person, fps, first person shooter, first-person shooter, fps game, fps shooter, 3d shooter, 3d shooting game, zombie fps, first person game, first-person game, shoot em up 3d, arena fps, doom clone, boomer shooter
---

# First-person 3D

A tested one-file first-person shooter, Neon Arena: hold a walled arena against waves of glowing drones. `templates/first-person-3d.html` loads three.js 0.170.0 from jsDelivr through an import map.

## When to use
- First-person 3D games with shooting: arena or wave shooters, zombie or robot hordes, target practice, corridor shooters.
- For a block world start from voxel-world; seen from above, from top-down-shooter; to show a model, from three-scene.

## Procedure
1. Copy `templates/first-person-3d.html` whole and keep its parts: Settings, Renderer, The arena, The gun, Enemies, Sound, Saved best score, Shooting, The game, Screens and HUD, Input and The loop.
2. Change the settings first: `TITLE`, `ARENA` (half its width), `PILLARS`, `KINDS` (size `r`, `speed`, `hp` in hits, `points`, `damage`, `color`), `SPEED`, `TURN`, `MOUSE`, `FIRE_EVERY`, `MAX_HP`, `INVULN`, `COLORS` and `BEST_KEY`.
3. Build the level with `box(x, z, w, d, h)`: it's drawn with glowing edges and stops feet (`boxes`) and shots (`solids`).
4. A new kind of enemy: add it to `KINDS` and put it in the waves in `game.nextWave()` (its `queue`); `drawEnemies()` draws them all from a pool of meshes, so change their shape there. `game.spawn(kind, x, z)` adds one.
5. Weapons: change `shoot()` (the ray, the damage) and `FIRE_EVERY`. `game.fx` holds the seconds left of the muzzle flash, recoil, hit marker and red flash.
6. Keep `window.game` and the states title, playing, paused and over.

## Pitfalls
- Pointer lock comes only from a real click and can be refused (a preview, a test): `capture()` catches that, and the arrows turn and walk, so keys alone play it. Esc takes the lock back, which pauses; Escape only pauses, and P, Enter or a click go on.
- Keep enemies near eye height (`middle()`): with keys only the view can't tilt, and a level shot must hit them.
- Enemies are data in `game.enemies` (x, z, r, hp…) and meshes come from the pool each frame, so replacing the list is safe. A mesh made per enemy must be removed with it.
- Things move on the floor (x, z); `pushOut()` keeps them out of `boxes`, walls included.
- `localStorage` only inside `try`; sound only after a key or click (`unlockAudio()`); keys by `e.code`; clicks by pointer events.
- Keep both import-map entries on three@0.170.0.

## Verification
Tested in a hidden Chrome as Chimera's chat shows pages (sandboxed, 1280 × 800) by `tests/first-person-3d.test.js`: WebGL 2, the title first; Space starts wave 1; W, D and the arrows walk, step and turn; a pillar and the wall stop the player at their faces; Space and a click shoot, with a muzzle flash and a hit marker; a runner falls to one shot (10 points), a brute to four (40); a pillar stops shots; enemies chase; a touch costs health with a red flash, then a moment safe; a cleared wave brings a bigger one with a brute; P and Escape pause (nothing moves), P and Enter go on; the mouse turns and tilts the view only under a pointer lock (pretended) and losing it pauses; the last health lost ends it with the best kept; Space plays again from wave 1.
