---
name: text-adventure
description: Choice-driven text adventure in one HTML file: items, stats. One STORY object of scenes and choices, with conditions on items, stats and flags and effects that change them; text that types out, keys 1 to 9, a panel of HP, stats and items, save and load, an ending and a game over.
metadata:
  game: "true"
  keywords: text adventure, choose your own adventure, cyoa, interactive fiction, interactive story, story game, branching story, branching narrative, choice game, choices game, adventure story, dungeon story, text rpg, text based game, gamebook
---

# Text adventure

A tested one-file story engine, The Drowned Bell: nine scenes under sea cliffs, using every feature. `templates/text-adventure.html` is a page, not a canvas: the story's log with its choices below, and HP, stats and items beside it.

## When to use
- Choose-your-own-adventure stories, interactive fiction, text RPGs, gamebooks, branching stories with items, money or health.
- Not for a quiz with right answers (quiz-app) or turn-based fights (turn-based-battle).

## Procedure
1. Copy `templates/text-adventure.html` whole and keep its parts: Tokens, Layout, The story, Saving, The adventure, Drawing, Save load and start again, Input. Write the new story in `STORY`; change `SAVE_KEY` (one per story), `TYPE_SPEED` and the tokens.
2. `STORY`: `title`, `intro`, `start` (the first scene's id), `dead` (where HP 0 leads), `stats` (`hp`, `maxHp`, then any numbers: gold, wits, food), `items` (to start with; an item is its shown name, like "Iron key") and `scenes` by id.
3. A scene: `text` (a string or a list of paragraphs), `choices`, and `end: "win"` or `"over"` on an ending. Effects on a scene apply as you arrive from another scene.
4. A choice: `text`, `go` (a scene id; leave it out to stay), `say` (shown when it's taken), conditions `has` and `lacks` (items), `flag` and `noFlag`, `min: { gold: 5 }` (at least), and effects `gain` and `lose` (items), `add: { hp: -3, gold: 5 }`, `set` and `unset` (flags). Item and flag fields take a name or a list.
5. A shut choice that needs an item or a stat shows greyed with what it needs; one that needs a flag, lacks an item or has `hide: true` stays hidden until it opens. Something done once: `noFlag: "x", set: "x"`.
6. Write 8 to 15 scenes. Keep `window.adv` (`choose(i)`, `choices()`, `state`, `save`, `load`, `restart`, `check`).

## Pitfalls
- `check()` runs as the page loads and logs a console error for each `go` to no scene and each dead end; Chimera's play reports them, so fix them all.
- Items are one of each; count things with a stat (`add: { arrows: 3 }`). Every stat but `hp` and `maxHp` shows in the panel by itself.
- A choice that stays and changes things needs `noFlag` with `set`, or `lacks`, or it can be taken again and again. Staying doesn't repeat the scene's text or effects.
- `localStorage` can throw in a sandboxed page, and in Chimera's chat what it holds is gone with the page: saving stays inside `try` and goes by `LASTS`, and a save lasts the visit anyway.
- Choices are buttons with `click` handlers (mouse, touch, keys); the key handler leaves Enter and Space to a focused button, or a choice is taken twice. No `alert` or `confirm`; text goes through `esc()`.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages (sandboxed, 1280 × 800), by `tests/text-adventure.test.js`: no errors, its 9 scenes check out, the panel beside the story, the choices below; 1 takes a choice (+3 gold, a flag), its words type out while the choices wait, Space or Enter shows all with what changed; a done choice goes; a tap takes one; wits up, HP down, the bar at 70%; the door says it needs the key and its number does nothing; a hidden sale shows once the pearl is held; Save, buying the rope, Load; the pool costs 2 HP on arriving, not while staying; the spring heals; the lore flag and the rope open the good ending, with Save off and Start again and Load offered; Numpad 1 starts afresh; HP 0 is game over; Load and Restart work; `check()` finds broken links.
