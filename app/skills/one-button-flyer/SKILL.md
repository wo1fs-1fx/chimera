---
name: one-button-flyer
description: One-button flying game in one HTML file: tap to fly through gaps. Gravity pulls a glowing firefly down, each press of Space, a click or a tap lifts it, gates scroll in with an opening to fly through (a point each, narrower and faster as the score rises), and the ceiling, the ground and the gates end the run. Portrait, 540 × 960.
metadata:
  game: "true"
  keywords: flappy, tap to fly, one tap, one button, one-button, tap game, flying game, flyer, fly through gaps, endless flyer, glider, helicopter game, cave flyer, hyper casual, hypercasual
---

# One-button flyer

A tested one-file game for one button, Firefly Gates: keep a firefly in the air with taps and thread it through glowing gates. `templates/one-button-flyer.html` keeps the parts of the canvas-game base.

## When to use
- Any "tap to stay up" game: flying through gaps, endless flyers, a glider or a helicopter in a cave, a rocket between walls.
- For a runner that jumps over things instead, start from platformer or canvas-game.

## Procedure
1. Copy `templates/one-button-flyer.html` whole and keep its parts: Settings, Canvas that fits the window, Input, Sound, Saved best score, Helpers, The game, Drawing and The loop.
2. Tune it in Settings: `GRAVITY` and `FLAP` (how hard a press lifts), `SPEED`, `SPEED_UP` and `SPEED_MAX` (how fast the gates come), `SPACING`, `GAP`, `GAP_MIN` and `GAP_SHRINK` (how open they are), and `GROUND`.
3. Change the look in `draw()`: the firefly is drawn where it is, tilted by its speed; a gate is two pillars with glowing edges; `trees()` draws the parallax treetops.
4. Obstacles of another shape: write a test like `hitsGate` (a circle against boxes, with `touches`), add them in `update()` and move them left by `this.speed * dt`.
5. Keep `window.game` and the states title, playing, paused and over.

## Pitfalls
- A press sets the upward speed (`vy = -FLAP`); adding to it instead lets fast tapping throw the player off the screen.
- Score each gate once, with its `passed` flag, and remove gates that have left the screen.
- Keep a new gate's opening between the ceiling and the ground: `rand(120 + gap / 2, GROUND - 100 - gap / 2)`.
- The press that starts a run is also its first flap; don't flap twice in that step.
- Wait a moment before a new run can start (half a second here), or the press that ended the game starts the next one.
- `localStorage` only inside `try` (the chat's preview is a sandbox), sounds only after a press, `e.code` for keys and pointer events for mouse and touch, as in canvas-game.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages, by `tests/one-button-flyer.test.js`: it loads with no errors, opens on its title screen, Space starts it with a flap, it falls when nothing is pressed, Space and a click or tap fly it up, P pauses (nothing moves), gates scroll toward it, going through one scores a point and speeds the next ones up, new gates are narrower at a higher score, hitting a gate ends it with the best score kept, and flying into the top or down to the ground ends it too.
