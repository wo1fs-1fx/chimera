---
name: turn-based-battle
description: Turn-based RPG battle in one HTML file: party vs monsters. Three heroes with HP, MP and three or four actions (attack, a fire spell, heal, shield, defend) against one to three enemies that go for the weakest hero; turn order by speed on a timeline; choices by 1 to 4, arrows and Enter, or taps; damage numbers, a shield and a burn, win and lose screens, and a harder battle after each win.
metadata:
  game: "true"
  keywords: turn based, turn-based, turn based combat, turn-based combat, turn based rpg, turn-based rpg, rpg battle, rpg combat, rpg fight, battle system, battle screen, jrpg, card battle, spell battle, party battle, combat system, dungeon battle, monster battle, boss battle
---

# Turn-based battle

A tested one-file RPG battle, Ember Hollow: a Knight, a Mage and a Cleric against blobs, wisps and brutes, each battle harder. `templates/turn-based-battle.html` keeps the parts of the canvas-game base (its input is presses and taps only) and adds turns, actions and targets.

## When to use
- Turn-based fights: RPG and JRPG battles, a party against monsters, spell duels, dungeon or boss fights, a battle screen inside a bigger game.
- Not for real-time action (canvas-game, top-down-shooter) or board games on a grid (grid-games); for a 52-card deck, card-games.

## Procedure
1. Copy `templates/turn-based-battle.html` whole and keep its parts: Settings, Canvas that fits the window, Input, Sound, Saved best, Helpers, The game, Drawing and The loop.
2. The Settings are data: `ACTIONS` (whom one is for: `enemy`, `ally` or `self`; `mp`; `power` × the user's `pow` is the damage; `burn` turns, `heal`, `shield`, `guard`), `HEROES` (hp, mp, `spd`, `pow`, colour and up to 4 `acts`), `ENEMIES` (with a drawn `size`), `BATTLES` (each battle's enemies; the last repeats), `HARDER` and `BURN`.
3. A new effect: give actions a new field and handle it in `game.act(u, key, t)`, which heroes and enemies both use. A status that ticks each turn goes in `game.next()`, beside the burn.
4. Smarter enemies: change the target choice in `game.next()` (now the weakest hero, or by chance any), or give enemies `acts` and call `act` with another key.
5. Turns: each unit has a time `t`; the lowest acts and adds `100 / spd`, so faster ones act more often. `game.order(n)` gives the next n, for the timeline.
6. Keep `window.game` and the states title, playing (`game.phase`: menu, target or wait), won (the next battle waits), paused and over.

## Pitfalls
- Waits go through `game.after(seconds, then)` in the fixed steps, never `setTimeout`, so pausing stops them.
- Input is presses only: `wasPressed()` and `pointer.pressed` (a tap) last one step; read them in `update()`.
- `game.targets()` is the living enemies or heroes in order; keys 1 to 4 pick by that order, so keep the numbers drawn.
- Longer names and actions than these: `text()` takes the room they have as its last argument and draws them narrower.
- A tap finds a unit within 50 units of its `x`, `y`, or a button among the rectangles of `buttons()`.
- A fallen hero stays (hp 0, faint) and is skipped; between battles it comes back at half health.
- `localStorage` only inside `try`, sounds only after a key or tap, `e.code` for keys, pointer events for mouse and touch, as in canvas-game.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages, by `tests/turn-based-battle.test.js`, its enemies' chance fixed: it loads with no errors on its title; Space starts battle 1; the fastest acts first and the timeline lists who's next, faster ones more often; 1 picks Attack, X goes back, 1 and 1 hit the first enemy for the hero's power and the number floats up; ↓ and Enter heal a hero by 45 for 6 MP; tapping Shield and a hero shields it, and the shield takes the enemy's hit on the weakest hero; Fire burns, and the burn hurts as the turn starts; Defend halves a hit; too little MP can't pick a spell; felling the last enemy wins and counts; Space goes on to a harder battle 2, the fast Wisp first, the party healed; P pauses (nothing moves); every hero down is game over; Space starts again.
