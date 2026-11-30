---
name: racing-game
description: Top-down racing game in one HTML file: laps, rivals, boosts. A track of smooth curves with kerbs, a car that speeds up, brakes, steers and drifts a little, grass that slows it, three computer cars on a racing line, three laps with checkpoints so corners can't be cut, a countdown, lap timer, saved best lap, places 1st to 4th and boost pads; arrows, WASD or touch.
metadata:
  game: "true"
  keywords: racing game, race game, car game, car racing, race track, racetrack, racer, driving game, kart, karting, go kart, drift, drifting, laps, lap times, time trial, top-down racer, top down racer, top-down racing, top down racing, race car, racing cars
---

# Racing game

A tested one-file top-down racer, Night Circuit: three laps against three computer cars. `templates/racing-game.html` keeps the parts of the canvas-game base and adds the track, the cars and the race.

## When to use
- Racing and driving seen from above: circuits, karts, rally, drifting, time trials, laps against computer cars.
- A time trial alone: leave only your colour in `CARS`.
- Not for side-view or 3D driving (canvas-game, three-scene) or top-down shooting (top-down-shooter).

## Procedure
1. Copy `templates/racing-game.html` whole and keep its parts: Settings, Canvas that fits the window, Input, Sound, Saved best lap, Helpers (the track `P`, `nearest`, `drive`, `aiDrive`), The game, Drawing and The loop.
2. A new track: change the points in `TRACK` (game units; 960 × 540 is the screen). The road is a smooth loop through them, raced from the first (the line) towards the second. Keep them 45 units inside the screen and parts of the road 2 × `ROAD` apart. `PADS` places the boost pads (shares of a lap from the line); `GATES` is the checkpoints a lap.
3. The feel, in Settings: `TOP`, `ACCEL`, `BRAKE`, `DRAG`, `TURN`, `GRIP` (lower slides more), `GRASS` (top speed on grass), `BOOST` and `BOOST_TIME`. The rivals: an `AI_PACE` and a colour in `CARS` each.
4. `drive(c, gas, brake, steer, dt)` moves any car: `game.update()` feeds it your keys or finger, and `aiDrive(c)` the computer cars'. A car's look is `car(c)`.
5. `game.gate(c)` counts checkpoints and laps and keeps the best lap, `game.rank()` the places, `game.grid()` lines the cars up, `game.over()` ends the race when you finish.
6. Keep `window.game` and the states title, playing (`game.count` above 0 is the countdown), paused and over.

## Pitfalls
- A lap counts only after every checkpoint in turn (`c.next`, then the line); a car moved by code needs its `lap` and `next` to match.
- `P` is points about 7 units apart along the middle of the road, `c.i` the one nearest car `c`: parts of the road closer than 2 × `ROAD` get mixed up.
- A car turns only while moving, the other way in reverse, and turning makes it slide until `GRIP` takes the slide away.
- The racing line (`rx`, `ry`) is the middle of the road averaged over 10 points each side, so it stays on the road in any corner.
- Cars that touch push apart in `rank()`; each is a circle 24 across.
- Touch: holding the left or right half steers and speeds up by itself; add a brake button if needed.
- `localStorage` only inside `try`, sounds only after a key or tap, `e.code` for keys, pointer events for mouse and touch, as in canvas-game.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages, by `tests/racing-game.test.js`: it loads with no errors on its title, you 4th on the grid; Space starts a countdown in which nothing moves; ↑ speeds up, ↓ brakes, A and D steer; a hard turn at speed slides, then grips; grass caps the speed; a boost pad passes the top speed; cutting past checkpoints counts no lap, passing them in turn does, timed, keeping the best; a car further round places ahead; the first car home wins, ending the race with you 2nd; Space races again; all three computer cars lap in 11 s without leaving the road; P pauses (nothing moves); holding the right or left half steers that way and speeds up by itself.
