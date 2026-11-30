// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
// Driving is checked with keys held (as a player holds them) while the game's own steps run here, so the
// numbers don't depend on how busy the computer is: run(s) is s seconds of the game.
const run = (s, each) => { for (let i = 0; i < Math.round(s * 60); i++) { game.step(1 / 60); if (each) each(); } };
const speed = (c) => c.vx * Math.cos(c.a) + c.vy * Math.sin(c.a);
const slide = (c) => c.vy * Math.cos(c.a) - c.vx * Math.sin(c.a);
const put = (c, i, v = 0) => { const p = P[(i + P.length) % P.length]; Object.assign(c, { x: p.x, y: p.y, a: p.a, vx: Math.cos(p.a) * v, vy: Math.sin(p.a) * v, boost: 0 }); };
const hold = (codes, s, each) => { codes.forEach((c) => T.down(c)); run(s, each); codes.forEach((c) => T.up(c)); };

T.assert(window.game && game.state === "title" && game.cars.length === 4, "it opens on its title screen with four cars on the grid");
await T.key("Space");
await T.until(() => game.state === "playing", 1000, "Space starts the race");
let me = game.player;
const x0 = me.x, y0 = me.y;
T.assert(game.count > 2 && me.place === 4, `it counts down from 3, with you 4th at the back of the grid (${me.place})`);
T.down("ArrowUp"); await T.wait(300); T.up("ArrowUp");
T.assert(Math.hypot(me.x - x0, me.y - y0) < 0.5 && game.count > 1, "nothing moves during the countdown");
game.count = 0.05;
await T.until(() => game.count < 0, 1000, "the countdown ends");
const rivals = game.cars.splice(1); // the computer cars wait aside while you're tested alone
const straight = at(0.02);

// Gas, brake, steering both ways
put(me, straight);
hold(["ArrowUp"], 0.8);
const fast = speed(me), went = Math.hypot(me.x - P[straight].x, me.y - P[straight].y);
T.assert(fast > 250 && went > 90, `holding ↑ speeds up along the road (${Math.round(fast)} units a second after 0.8 s, ${Math.round(went)} units on)`);
hold(["ArrowDown"], 0.25);
T.assert(speed(me) < 100, `↓ brakes (${Math.round(fast)} down to ${Math.round(speed(me))} in 0.25 s)`);
put(me, straight, 250);
hold(["ArrowUp", "KeyD"], 0.3);
const right = me.a - P[straight].a;
put(me, straight, 250);
hold(["ArrowUp", "KeyA"], 0.3);
const left = me.a - P[straight].a;
T.assert(right > 0.5 && left < -0.5, `D steers right and A left (${right.toFixed(2)} and ${left.toFixed(2)} radians in 0.3 s)`);

// A little drift: turning hard at speed slides sideways, and the grip takes the slide away again
put(me, straight, 320);
let most = 0;
hold(["ArrowUp", "ArrowLeft"], 0.4, () => { most = Math.max(most, Math.abs(slide(me))); });
run(0.6);
T.assert(most > 40 && most < 200 && Math.abs(slide(me)) < 10, `a hard turn at speed slides (up to ${Math.round(most)} units a second sideways), then grips again`);

// Off the road the car slows to a crawl
Object.assign(me, { x: 480, y: 380, a: 0, vx: 0, vy: 0 });
let grassTop = 0;
hold(["ArrowUp"], 1, () => { grassTop = Math.max(grassTop, speed(me)); });
T.assert(me.off && grassTop <= TOP * GRASS + 1, `on the grass it can't pass ${Math.round(TOP * GRASS)} (it reached ${Math.round(grassTop)})`);

// A boost pad: faster than the top speed for a moment
put(me, P.indexOf(PAD[0]) - 8, 200);
let boosted = 0, peak = 0;
hold(["ArrowUp"], 0.7, () => { boosted = Math.max(boosted, me.boost); peak = Math.max(peak, speed(me)); });
T.assert(boosted > 1 && peak > TOP + 40, `driving over a boost pad boosts (${Math.round(peak)} against a top speed of ${TOP})`);

// Checkpoints: skipping them doesn't count a lap; passing them in turn does, and the best lap is kept
const visit = (c, k) => { const g = P[GATE[k]]; Object.assign(c, { x: g.x, y: g.y, vx: 0, vy: 0 }); run(2 / 60); };
Object.assign(me, { lap: 0, next: 1 });
game.bestLap = 0;
visit(me, 3); visit(me, 0);
T.assert(me.lap === 0 && me.next === 1, "cutting across to the line without the checkpoints doesn't count a lap");
game.lapT = 31;
for (const k of [1, 2, 3, 4, 5, 0]) visit(me, k);
T.assert(me.lap === 1 && Math.abs(game.bestLap - 31) < 0.5 && game.lapT < 0.1, `passing every checkpoint and then the line is a lap, timed (${game.bestLap.toFixed(2)} s)`);
game.lapT = 40;
for (const k of [1, 2, 3, 4, 5, 0]) visit(me, k);
T.assert(me.lap === 2 && Math.abs(game.bestLap - 31) < 0.5, "a slower lap leaves the best lap as it was");

// The race position, 1st to 4th
game.cars.push(...rivals);
const [a, b, c] = rivals, spot = (car, lap, k) => { const g = P[GATE[k]]; Object.assign(car, { lap, next: k + 1, x: g.x, y: g.y, vx: 0, vy: 0, done: 0 }); };
spot(me, 1, 2); spot(a, 1, 4); spot(b, 1, 1); spot(c, 0, 5);
run(2 / 60);
T.assert(me.place === 2 && a.place === 1 && b.place === 3 && c.place === 4, `a car further round is ahead: you're ${me.place}, the others ${a.place}, ${b.place} and ${c.place}`);

// The finish: the first car home wins; you're 2nd, and the race is over
game.lapT = 35;
for (const [car, side] of [[a, -13], [me, 13]]) {
  const g = P[GATE[0]];
  Object.assign(car, { lap: LAPS - 1, next: GATES, x: g.x, y: g.y + side, vx: 0, vy: 0 });
  run(2 / 60);
}
T.assert(a.done === 1 && me.done === 2 && game.state === "over", `after ${LAPS} laps the race ends: the computer car 1st, you ${me.done}nd`);
const best = game.bestLap;
await T.wait(450);
await T.key("Space");
await T.until(() => game.state === "playing" && game.count > 2, 1000, "Space races again");
me = game.player;
T.assert(me.lap === 0 && me.place === 4 && game.raceT === 0 && game.bestLap === best, "a new race starts from the grid, the best lap kept");

// The computer cars drive the racing line round a lap without leaving the road
game.count = 0;
Object.assign(me, { x: 480, y: 380 }); // you wait on the grass
let off = 0, steps = 0;
run(11, () => { steps++; off += game.cars.filter((car) => car.ai && car.off).length; });
const laps = game.cars.filter((car) => car.ai).map((car) => car.lap);
T.assert(off === 0 && laps.every((n) => n >= 1), `all three computer cars lapped in 11 s (laps ${laps.join(", ")}) and never left the road (${off} of ${steps * 3} steps off it)`);

// Pause
await T.key("KeyP");
T.assert(game.state === "paused", "P pauses");
const ax = game.cars[1].x, t0 = game.raceT;
await T.wait(200);
T.assert(game.cars[1].x === ax && game.raceT === t0, "nothing moves while paused");
await T.key("KeyP");
T.assert(game.state === "playing", "P goes on");

// Touch: hold the right or left half to steer, and the car speeds up by itself
game.cars.splice(1);
put(me, straight);
await T.tap(...T.at(0.85, 0.5), 400);
const tr = me.a - P[straight].a, ts = speed(me);
put(me, straight);
await T.tap(...T.at(0.15, 0.5), 400);
const tl = me.a - P[straight].a;
T.assert(ts > 60 && tr > 0.2 && tl < -0.2, `holding the right half steers right (${tr.toFixed(2)}), the left half left (${tl.toFixed(2)}), at ${Math.round(ts)} units a second with no key`);
return `countdown, gas ${Math.round(fast)}, brake, steering, a slide of ${Math.round(most)}, grass ${Math.round(grassTop)}, boost ${Math.round(peak)}, no cutting, laps and best lap, 2nd place, finished 2nd, raced again, rivals lapped clean, paused, touch steering`;
