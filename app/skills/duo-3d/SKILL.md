---
name: duo-3d
description: A 3D twin-stick shooter in three.js for the iPhone Duo and other phones, fitting the outer screen, the inner screen and the fold, with rigged characters, weapons, vehicles, props, plants and ground that Chimera makes on request.
metadata:
  game: "true"
  characters: "true"
  assets: "true"
  beside: duo.js
  keywords: iphone duo 3d, duo 3d, 3d duo game, 3d game iphone duo, 3d foldable game, foldable 3d game, 3d game foldable phone, 3d phone game, 3d game for my phone, 3d mobile game, 3d touch game, 3d twin stick, twin stick 3d, 3d twin stick shooter
---

# A 3D game for the iPhone Duo

A tested one-file game, Last Yard: a marine holds a yard against waves of zombies, seen from above and behind, with a wrecked car and crates for cover. One thumb moves and the other aims and fires. `templates/duo-3d.html` loads three.js 0.170.0 from jsDelivr and the game's models and pictures from this chat's folder.

## The models: ask Chimera for them first
If this chat has no model files yet, reply with one or two sentences and one block like this, then STOP (no game code yet). Use the counts in Chimera's note below (its Detail setting) as fully as the game can: after the characters and the main weapon, ask for cover (vehicles, objects such as crates, barrels or pumps), plants and the ground. No sky: the camera looks down on the yard and never sees one.

```chimera-assets
[{"name": "marine", "kind": "character", "look": "a marine in a green ghillie suit, combat boots, face paint"},
 {"name": "zombie", "kind": "character", "look": "a zombie with pale green skin, torn bloody shirt and ripped trousers, hollow eyes"},
 {"name": "rifle", "kind": "weapon", "look": "a black military assault rifle", "size": 0.9},
 {"name": "car", "kind": "vehicle", "look": "a rusty wrecked pickup truck", "size": 5},
 {"name": "crate", "kind": "object", "look": "a wooden military supply crate", "size": 1.1},
 {"name": "oak", "kind": "plant", "look": "a leafy oak tree", "size": 6},
 {"name": "ground", "kind": "ground", "look": "dry dirt with patches of grass and small stones"}]
```

- Kinds: character (human shapes, standing, no weapons or backpacks in the look), weapon, vehicle, object, plant, ground, wall.
- `size` is the longest side in metres (plants: the height). Pick looks that differ clearly.
- Chimera then answers with each file's path, size and facing. Only then write the game.

## The Duo block: duo.js, beside the page
Chimera puts `duo.js` into this chat's folder, beside the page, and the page loads it with `<script src="duo.js"></script>` before the import map. Keep that line, and don't write duo.js out, copy it into the page or change it. It fits the game to the screen it's on:

| Screen | CSS px in Safari | Mode | Where things go |
|---|---|---|---|
| Outer screen, upright | 382 × 580 | cover | the game fills it; thumb pads over its lower half, the left one moves, the right one aims |
| Outer screen, on its side | 594 × 368 | cover | the game fills it; a pad over each side |
| Inner screen, upright | 669 × 867 | big | the game fills it; thumb pads over its lower part |
| Inner screen, on its side | 951 × 585 | big | the game fills it; a pad over each side |
| Folded like a book, or Split upright | two halves | book | the game on the left half, the panel (the yard from above) on the right |
| Folded like a laptop, or Split on its side | two halves | table | the game on the top half, the pads below |
| A computer | any | desk | the whole window: WASD or the arrows move, the mouse aims, click, F or Space fires, Shift dashes |

- `DUO.on(fn)` places the stage (and the renderer's size and the camera's aspect) and the panel whenever the layout changes.
- `DUO.set({ over: true, labels: {...} })` (the template's line): the yard fills every screen and the thumbs lie over it; each label shows under its stick until the stick is first used. Keep it.
- `DUO.stick("left")` moves; `DUO.stick("right")` aims, and fires once pushed past halfway. `DUO.button("dash", "Dash")` sits up and to the left of the right stick, never in a top corner (some phones keep buttons of their own there); a second weapon adds Swap.
- `DUO.sound(name)` plays a short sound made in the page (no files): shot, hit, boom, hurt, pick, dash, tap, win, lose. The template calls it for each shot, hit, fall, hurt, dash and the end; give a new idea its own (a pickup: `pick`). Sound starts once a thumb or a key has touched the page, and a speaker button by the thumbs mutes it.
- Call `DUO.draw()` once a frame after rendering; `DUO.hidden` skips frames while the page isn't seen.

## Procedure (after the files arrive)
1. Copy `templates/duo-3d.html` whole, with its `<script src="duo.js"></script>` line, and keep its parts: Settings, Scene, Files, the yard, Bodies, Weapons, Effects, Game, Input, the panel, Loop and `window.game`.
2. In Settings put the paths Chimera gave. `GUNS` takes several weapons (Swap, or Q). Give every file you didn't get an empty entry (`[]` for PROPS or PLANTS, `""` for GROUND): never name a file Chimera didn't give.
3. Lay out the yard: cover from the vehicles and objects in `PROPS` (use one file several times), plants round the edge.
4. Make it the person's own game: title, story, colours, fog, enemy and wave numbers, and at least one new idea (a boss with more health, a sprinting enemy, health pickups).
5. Character animations: Idle, Walk, Run, Sprint, Roll, Punch, GetHit, Death, SwordAttack, SpellCast, PistolIdle, PistolAim, PistolShoot, PistolReload. The hero's legs and upper body play apart (`legs`, `upper`).

## Pitfalls
- Chimera's weapons point +Z with the grip at the origin: `arm()` puts them in the hand. Don't rotate or rescale them.
- Characters face +Z; vehicles and objects stand on y = 0 at their origin; turn them with `rotation.y`.
- A phone draws all of it: keep the renderer's pixel ratio at 2 at most and one shadow-casting light, and add no point lights.
- Keep `touch-action: none` on html and body and the viewport line as it is: without them Safari scrolls and zooms instead of playing.
- The panel (the book's right half) draws in its top half only, as `drawPanel` does: the right thumb pad covers the bottom half.
- Keep the fog light enough that enemies stay visible, and `window.game` with the states loading, title, playing, won, lost.
- The HUD stays at the top left; put nothing to tap in the top right corner.
- Keep both import-map entries on three@0.170.0.
