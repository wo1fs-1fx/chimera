---
name: third-person-shooter
description: Third-person over-the-shoulder shooter in three.js with rigged characters, weapons, vehicles, props, plants, ground and sky that Chimera makes on request: aim and shoot, reload, enemy waves, cover.
metadata:
  game: "true"
  characters: "true"
  assets: "true"
  keywords: third person shooter, third-person shooter, third person shooting, third person zombie shooter, over the shoulder shooter, over the shoulder, tps game, cover shooter, third person survival, third person gun game
---

# Third-person shooter

A tested one-file shooter, Dead Road: a marine against waves of zombies on a road with wrecked cars and crates to hide behind. `templates/third-person-shooter.html` loads three.js 0.170.0 from jsDelivr and the game's models and pictures from this chat's folder.

## The models: ask Chimera for them first
If this chat has no model files yet, reply with one or two sentences and one block like this, then STOP (no game code yet). Use the counts in Chimera's note below (its Detail setting) as fully as the game can: after the characters and the main weapon, ask for cover (vehicles, objects such as crates, barrels or pumps), scenery (plants), and the ground and sky. A place made of real models looks far better than boxes. Leave out only what the counts don't allow.

```chimera-assets
[{"name": "marine", "kind": "character", "look": "a marine in a green ghillie suit, combat boots, face paint"},
 {"name": "zombie", "kind": "character", "look": "a zombie with pale green skin, torn bloody shirt and ripped trousers, hollow eyes"},
 {"name": "rifle", "kind": "weapon", "look": "a black military assault rifle with a scope", "size": 0.9},
 {"name": "car", "kind": "vehicle", "look": "a rusty wrecked sedan", "size": 4.4},
 {"name": "crate", "kind": "object", "look": "a wooden military supply crate", "size": 1.1},
 {"name": "oak", "kind": "plant", "look": "a leafy oak tree", "size": 6},
 {"name": "ground", "kind": "ground", "look": "cracked asphalt with dirt and small stones"},
 {"name": "sky", "kind": "sky", "look": "an overcast evening sky over a ruined town"}]
```

- Kinds: character (human shapes, standing, no weapons or backpacks in the look), weapon, vehicle, object, plant, ground, wall, sky.
- `size` is the longest side in metres (plants: the height). Pick looks that differ clearly.
- A ground or a wall is a material that repeats: its colours (.jpg), its relief (-normal.png) and its roughness (-rough.jpg) lie side by side. `GROUND` is their name without an ending, and `surface("assets/bricks", across, up, every)` makes such a material for walls of your own.
- Chimera then answers with each file's path, size and facing. Only then write the game.

## Procedure (after the files arrive)
1. Copy `templates/third-person-shooter.html` whole and keep its parts: Settings, Scene, Files, the map, Bodies, Weapons, Effects, Game, Input, Loop and `window.game`.
2. In Settings put the paths Chimera gave. `GUNS` takes up to four weapons (keys 1 to 4). Give every file you didn't get an empty entry (`[]` for PROPS or PLANTS, `""` for GROUND or SKY): never name a file Chimera didn't give.
3. Lay out the map: cover from the vehicles and objects in `PROPS` (use one file several times), plants round the edge.
4. Make it the person's own game: title, story, colours, fog, enemy and wave numbers, and at least one new idea (a boss with more health, a sprinting enemy, health pickups, a grenade).
5. Character animations: Idle, Walk, Run, Sprint, Roll, Punch, GetHit, Death, SwordAttack, SpellCast, PistolIdle, PistolAim, PistolShoot, PistolReload. The hero's legs and upper body play apart (`legs`, `upper`).

## Pitfalls
- Chimera's weapons point +Z with the grip at the origin: `arm()` puts them in the hand. Don't rotate or rescale them.
- Characters face +Z; vehicles and objects stand on y = 0 at their origin; turn them with `rotation.y`.
- Keep the fog light enough that enemies stay visible.
- New boxes in three.js: `new THREE.Box3().setFromCenterAndSize(centre, size)` (there's no `fromCenterAndSize`).
- The mouse aims after a click (pointer lock); the F key shoots and the arrow keys turn without it.
- Keep `window.game` and the states loading, title, playing, won, lost.
- Keep both import-map entries on three@0.170.0.
