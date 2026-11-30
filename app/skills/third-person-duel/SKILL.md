---
name: third-person-duel
description: Third-person 3D sword duel in three.js with rigged characters Chimera makes on request: lock-on camera, swing, jab, dodge roll, guard, stamina, an enemy that warns before it swings, rounds.
metadata:
  game: "true"
  characters: "true"
  keywords: third person fighter, third-person fighter, third person fighting game, third person combat, 3d fighting game, 3d fighter, 3d fight, sword fight, sword fighting, sword duel, duel, melee combat, arena fight, knight fight, souls like, soulslike
---

# Third-person duel

A tested one-file third-person fighter, Bone Arena: a knight against a skeleton warrior in a torch-lit ring. `templates/third-person-duel.html` loads three.js 0.170.0 from jsDelivr through an import map, and two rigged characters from this chat's folder.

## Characters: ask Chimera for them first
Chimera can make the characters: it draws each in a T-pose and rigs it with the same skeleton and animations. If this chat has no character files yet, reply with one or two sentences and this block, then STOP (no game code yet):

```chimera-characters
[{"name": "knight", "look": "a knight in full steel plate armour with a closed helmet and a red tabard"},
 {"name": "skeleton", "look": "an undead skeleton warrior: a grinning ivory skull, bare ribs, arm and leg bones showing, a rusty open helmet, a few rusted shoulder plates, a tattered dark cloth at the waist"}]
```

- 1 to 4 characters; `name` is short and lowercase; `look` is one sentence: body, armour or clothes, colours.
- Human shapes only, standing (two arms, two legs). No weapons, shields or capes in the look: the game adds a sword in the right hand.
- For a creature, say what shows that it isn't a person (bare bones and ribs, green skin, horns): armour over everything turns it into a man in armour.
- Chimera then answers with each file's path (like `characters/knight.glb`), size and animations. Only then write the game.

## Procedure (after the files arrive)
1. Copy `templates/third-person-duel.html` whole and keep its parts: Settings, Arena, Fighters, Combat, Input, Turns, Camera and loop.
2. In Settings set `HERO.file` and `ENEMY.file` to the paths Chimera gave, their names, `TITLE`, hp and blade colours.
3. Make it the person's own game, not the template handed back: a title and arena that fit their words (colours, lights, props), and at least one new idea, such as a SpellCast fireball, a heavy attack, or the enemy raging at half health. Tune `MOVES`, `FOE`, `SPEED` and `ARENA` to suit.
4. Animations every character has: Idle, Walk, Run, Sprint, JumpStart, JumpLoop, JumpLand, Roll, Punch, SwordAttack, SpellCast, GetHit, Death, Interact. Play them with `fighter.play(name, {loop, speed})`; a new move is an entry in `MOVES` plus `act()`.
5. Keep `window.game` and the states loading, title, playing, won, lost.

## Pitfalls
- Load the characters by relative path only (`characters/...`): they're in the chat's folder, which the page runs from. Don't invent files Chimera didn't give.
- The models face +Z and stand on y = 0; turn them with `root.rotation.y = Math.atan2(dx, dz)`. Their animations play in place: move `root` in code.
- Don't edit `addSword` unless asked: it sets the blade by the rig's T-pose.
- Keep the fighters well lit: their paint is dark. A night or misty arena still needs about the template's light strengths (sun 2.8, sky 2.2); darken the background and floor instead.
- If the fight changes `FOE` or `MOVES` (an enemy that rages), keep the starting values and restore them in `start()`, or every next round starts that way.
- Keys go by `e.code`; clicks by pointer events; sound only after a key or click.
- Keep both import-map entries on three@0.170.0.
