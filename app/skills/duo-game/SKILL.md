---
name: duo-game
description: A game for the iPhone Duo and other phones that fits the outer screen, the inner screen and the fold by itself, with thumb sticks and buttons on a touch screen and keys on a computer.
metadata:
  game: "true"
  beside: duo.js
  keywords: iphone duo, iphone duo game, duo game, duo phone, foldable, foldable phone, foldable game, dual screen game, two screen game, phone game, mobile game, touch game, touch controls, virtual joystick, on screen joystick, thumb stick
---

# A game for the iPhone Duo

A tested one-file canvas game, Star Garden (steer a ship through drifting mines to collect stars), on Chimera's Duo block. `templates/duo-game.html` uses no libraries.

## The Duo block: duo.js, beside the page
Chimera puts `duo.js` into this chat's folder, beside the page, and the page loads it with `<script src="duo.js"></script>` before its own script. Keep that line, and don't write duo.js out, copy it into the page or change it. It decides where the game and the thumbs go on the screen the page is on:

| Screen | CSS px in Safari | Mode | Where things go |
|---|---|---|---|
| Outer screen, upright | 382 × 580 | cover | the game fills it; thumb pads over its lower half |
| Outer screen, on its side | 594 × 368 | cover | the game fills it; a pad over each side |
| Inner screen, upright | 669 × 867 | big | the game on top, the pads below |
| Inner screen, on its side | 951 × 585 | big | the game in the middle, a pad each side |
| Inner screen beside another app | 385 × 571 | cover | as the outer screen |
| Folded like a book, or Split upright | two halves | book | the game on the left half, the panel on the right, a pad low on each |
| Folded like a laptop, or Split on its side | two halves | table | the game on the top half, the pads below |
| A computer | any | desk | the game fills the window: keys and the mouse |

- `DUO.on(fn)`: `fn(layout)` runs now and whenever it changes (turning the phone, opening or folding it, Split). Put the game's stage at `layout.game`, and the panel at `layout.panel` when there is one.
- `DUO.stick("left")`, `DUO.stick("right")`: `{x, y, on, mag}`, x and y from -1 to 1 with y down the screen. A stick starts where the thumb lands in its pad. `DUO.uses` lists the pads that hold sticks: `["left"]` here, since the right pad holds Boost.
- `DUO.button(id, label)` adds a round button by the right stick (up and to the left of it, never in a top corner, where some phones keep buttons of their own); `DUO.pressed(id)` is true once a tap, `DUO.down(id)` while it's held.
- `DUO.set({ labels: { left: "Steer" } })` shows a word under each stick until it's first used, so a player sees where the thumbs go.
- `DUO.sound(name)` plays a short sound made in the page (no files): shot, hit, boom, hurt, pick, dash, tap, win, lose. The template plays pick for a star, hurt for a mine, dash for Boost and win or lose at the end; give a new idea its own. Sound starts once a thumb or a key has touched the page, and a speaker button by the Split button mutes it.
- `DUO.touch` is true on a touch screen; `DUO.hidden` while the page isn't seen (another app, the screen locked): the loop skips its turns. Call `DUO.draw()` once a frame, after drawing the game.
- The fold: when Safari tells the page where the fold is (Viewport Segments or Device Posture, both still behind Safari's feature flags), the layout follows it by itself. Until then the Split button, top left of the left pad on a big screen, does it by hand.
- `DUO.set({ over: true })` lays the pads over a game that fills the big screens too, for a game whose camera follows the player; this one keeps them beside its playfield, so nothing on it is ever under a thumb.
- `duoLayout(W, H, options)` is the plain function underneath, which the test checks at every size above.

## Procedure
1. Copy `templates/duo-game.html` whole, with its `<script src="duo.js"></script>` line.
2. Make the person's game in the Settings, What's in play, Screen and Game parts: draw into the stage's canvas in world units (`AREA` keeps the world the same size on every screen while its shape follows the screen), steer with `DUO.stick` plus keys, and add buttons with `DUO.button`.
3. A game for two thumbs (moving and aiming): `DUO.uses = ["left", "right"]`.
4. The panel, the book's second half: show what's worth a glance in big type (the score, a map, what's next), all of it in the panel's top half as the template's `drawPanel` does, since the right thumb pad and its buttons cover the bottom half. Without a panel the HUD shows it.
5. Make it the person's own: title, colours, what you steer and collect, and at least one new idea.
6. Keep `window.game` with the states title, playing, won and lost, and Enter or a tap on the screen to start.

## Pitfalls
- Keep `touch-action: none` on html and body and the viewport line as it is: without them Safari scrolls and zooms instead of steering.
- Nothing may wait for a hover: a phone has none. Make every button 44 px or more.
- Step the game from `requestAnimationFrame` with the step capped at 1/20 s, so a phone that drops frames doesn't jump.
- Wrap localStorage in try/catch: in Chimera's preview the page runs on a private origin where it throws.
- duo.js measures the page itself (`innerWidth`, `innerHeight`), so it fits Chimera's preview and its Full screen as well as Safari.
