---
name: physics-sandbox
description: Matter.js physics sandbox: plinko, slingshot and marble run. One HTML file on Matter.js 0.20.0 from jsDelivr: drop circles, boxes and polygons, drag them, gravity, friction and bounce sliders, pause, clear, walls; plinko with scoring slots, a slingshot that counts the blocks it knocks down, and a marble run of ramps into a goal.
metadata:
  game: "true"
  keywords: physics sandbox, physics game, physics simulation, physics playground, physics toy, physics puzzle, matter.js, matterjs, plinko, pachinko, slingshot game, marble run, gravity simulation, stacking blocks, block stacking, angry birds
---

# Physics sandbox

A tested one-file physics toy on Matter.js 0.20.0, `templates/physics-sandbox.html`: a bar of modes, shapes, actions and sliders above a canvas that fits the window; four modes (Sandbox, Plinko, Slingshot, Marble run) share the world, walls and tools.

## When to use
- Physics toys and games: dropping and throwing shapes, plinko boards, slingshots against towers, marble runs, stacking, gravity and bounce.
- Not for platformers or simple arcade games (platformer, canvas-game), or 3D (three-scene).

## Procedure
1. Copy `templates/physics-sandbox.html` whole and keep its parts: Settings, The world and its parts, The modes, One step of the world, Canvas and input, Drawing, The loop.
2. Change the Settings first: `TITLE`, `W` and `H` (the world in units, y down), `COLORS`, `START` (the sliders' first values), `TOOLS`, `SLOTS` (plinko's scores) and `SLING` (the slingshot's place, pull and power).
3. A mode is an entry in `MODES`: `name`, `act` (what Space does), `hint`, `build()` (its parts: `solid(x, y, w, h, angle)`, `peg(x, y, r)`, `ramp(x1, y1, x2, y2)`, or `add(Bodies.…)`), `press(x, y)` for a click on empty space (left out, it drops the shape picked), `action()` for Space, `check(b)` for each loose body every step, `update()` once a step and `hud()` for the top line. Every mode gets the walls.
4. The player's shapes come from `shape(kind, x, y, size)`, marked `mine` (Clear takes them); `scored(b, color)` makes a body flare and go. Speeds are units a step at 60 steps a second (`Body.setVelocity`).
5. Keep `window.sim` (`mode(name)`, `add`, `launch`, `clear`, `set`, `stats`, `step(ms)` for tests).

## Pitfalls
- Load only `matter-js@0.20.0`, the exact version, from jsDelivr before the page's script; Matter's API changes between versions.
- Step the world in fixed steps of 1/60 s (`Engine.update(engine, STEP)`), never by the frame's time, so it runs the same on every screen.
- Static parts have friction 1 and bounce 0 so the sliders decide (Matter takes the lower friction and the higher bounce of two bodies). Marbles are frictionless: a small Matter circle is a polygon that bumps along and rolls slowly.
- Bodies mustn't overlap where they start, or Matter flings them apart: stack blocks exactly touching.
- A mode switch clears the world (`Composite.clear`, `Engine.clear`); bodies that leave it are removed.
- Dragging is a `Constraint` from the pointer to the body (no pointer capture); pointer events for mouse and touch, `e.code` for keys, and a focused button or slider keeps its keys.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages (sandboxed, 1280 × 800, Matter.js from jsDelivr), by `tests/physics-sandbox.test.js`, its chance fixed: Matter 0.20.0 loads, six shapes, the canvas fits the window; P pauses (nothing moves) and goes on; C clears; 2, 3 and 1 pick box, polygon and circle, a click drops each where pressed and it falls to the floor; gravity 0 floats a circle; a ball rebounds at bounce 0.9, not at 0; friction and bounce reach every shape; a press and a move drag a shape there, letting go drops it; plinko's ball falls through the pegs, scores its slot and goes, Space drops another; the stack stands, a pull and let go knocks blocks down, counted, the sling reloads and Space shoots; a marble runs down the ramps into the goal; the walls keep everything in.
