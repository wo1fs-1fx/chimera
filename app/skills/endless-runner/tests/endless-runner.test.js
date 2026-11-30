// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
// Most checks hold keys as a player would while the game's own steps run here, so the numbers don't
// depend on how busy the computer is: run(s) is s seconds of the game.
const run = (s, each) => { for (let i = 0; i < Math.round(s * 60); i++) { game.step(1 / 60); pressed.clear(); pointer.pressed = false; if (each) each(); } };
const p = () => game.player;
T.assert(window.game && game.state === "title", "it opens on its title screen");
await T.key("Space");
await T.until(() => game.state === "playing", 1000, "Space starts a run");
game.spawnIn = 1e9; // nothing comes unless the test puts it there

// It runs by itself, faster and faster, a point a metre
const d0 = game.dist, v0 = game.speed;
run(1);
T.assert(game.dist - d0 > 300 && game.speed > v0 && game.score === Math.floor(game.dist / 10),
  `it runs on by itself, faster (${Math.round(v0)} to ${Math.round(game.speed)} units a second), scoring by the metre (${game.score})`);

// Jumping: a tap jumps lower than a held key; ↑ and W jump too
function jump(code, s) {
  let top = GROUND;
  T.down(code); run(s, () => { top = Math.min(top, p().y); }); T.up(code);
  run(1, () => { top = Math.min(top, p().y); });
  T.assert(p().ground && p().y === GROUND, "it lands on the ground");
  return GROUND - top;
}
const low = jump("Space", 0.05), high = jump("Space", 0.5), up = jump("ArrowUp", 0.2), w = jump("KeyW", 0.2);
T.assert(low > 40 && high > low + 40 && up > 40 && w > 40, `Space, ↑ and W jump, a tap ${Math.round(low)} high and a held key ${Math.round(high)}`);

// Ducking: ↓ on the ground; in the air it drops at once
T.down("ArrowDown"); run(0.1);
T.assert(p().h === LOW && p().ground, "holding ↓ ducks");
T.up("ArrowDown"); run(0.05);
T.assert(p().h === TALL, "letting go stands up again");
T.down("Space"); run(0.1); T.up("Space");
T.down("KeyS"); run(2 / 60);
T.assert(!p().ground && p().vy >= FALL, "S in the air drops at once");
run(0.3);
T.assert(p().ground && p().h === LOW, "and it lands ducking");
T.up("KeyS"); run(0.05);

// A tap jumps; a swipe down ducks for a moment
const [cx, cy] = T.at(0.5, 0.4);
await T.tap(cx, cy, 60);
await T.until(() => p().y < GROUND - 5, 1000, "a tap or click jumps");
await T.until(() => p().ground, 3000, "it lands");
const swipe = T.tap(cx, cy, 300);
await T.wait(60);
T.move(cx, cy + 120);
await T.until(() => p().ground && p().h === LOW, 1500, "a swipe down ducks");
await swipe;
await T.until(() => p().h === TALL, 3000, "after a swipe it stands up again");

// A low obstacle is jumped; a high one is ducked under
game.speed = 400;
const crate = { kind: "low", x: RUNNER_X + 300, y: GROUND - 25, w: 40, h: 50 };
game.obstacles = [crate];
for (let n = 0; n < 200 && crate.x - crate.w / 2 - (RUNNER_X + 10) > game.speed * 0.12; n++) run(1 / 60);
T.down("Space"); run(0.2); T.up("Space"); run(0.7);
T.assert(game.state === "playing" && crate.x < RUNNER_X - 60, "jumping clears a low obstacle");
const bar = { kind: "high", x: RUNNER_X + 250, y: (GROUND - CLEAR) / 2, w: 46, h: GROUND - CLEAR };
game.obstacles = [bar];
T.down("ArrowDown"); run(1.2); T.up("ArrowDown"); run(0.05);
T.assert(game.state === "playing" && bar.x < RUNNER_X - 60, "ducking passes under a high obstacle");

// Coins: 10 points each
const s0 = game.score, c0 = game.coinsTaken;
game.coins = [{ x: RUNNER_X, y: GROUND - 30, w: 18, h: 18 }];
run(2 / 60);
T.assert(game.coinsTaken === c0 + 1 && game.score >= s0 + 10 && game.coins.length === 0, "a coin is taken and scores 10");

// Obstacles come by themselves: low ones first, then both kinds, with room between them
game.obstacles = [];
game.spawnIn = 1;
run(2 / 60);
T.assert(game.obstacles.length === 1 && game.obstacles[0].x > W, "an obstacle comes in from the right");
game.time = 0; game.obstacles = [];
for (let i = 0; i < 20; i++) game.spawn();
const early = new Set(game.obstacles.map((o) => o.kind));
game.time = HIGH_AFTER + 1; game.obstacles = [];
let gaps = true;
for (let i = 0; i < 40; i++) { game.spawn(); gaps = gaps && game.spawnIn >= game.speed * 0.8; }
const later = new Set(game.obstacles.map((o) => o.kind));
T.assert(early.size === 1 && early.has("low") && later.has("low") && later.has("high") && gaps, "only low obstacles at first, then low and high ones, each far enough from the last");
game.obstacles = []; game.coins = []; game.spawnIn = 1e9;

// Pause
await T.key("KeyP");
T.assert(game.state === "paused", "P pauses");
const dp = game.dist;
await T.wait(200);
T.assert(game.dist === dp, "nothing moves while paused");
await T.key("KeyP");
T.assert(game.state === "playing", "P goes on");

// Day turns to night: the sky darkens
const skyLight = () => { const d = ctx.getImageData(0, 0, canvas.width, 20).data; let n = 0; for (let i = 0; i < d.length; i += 4) n += d[i] + d[i + 1] + d[i + 2]; return n / (d.length / 4) / 3; };
game.time = 0; run(1 / 60); await T.frames(2);
const day = game.night, dayLight = skyLight();
game.time = CYCLE / 2; run(1 / 60); await T.frames(2);
const night = game.night, nightLight = skyLight();
T.assert(day < 0.05 && night > 0.95 && nightLight < dayLight - 15, `day turns to night (the top of the sky from ${Math.round(dayLight)} to ${Math.round(nightLight)} bright)`);

// Standing into a high obstacle ends the run; the best is kept; then a low one ends the next run
game.obstacles = [{ kind: "high", x: RUNNER_X + 30, y: (GROUND - CLEAR) / 2, w: 46, h: GROUND - CLEAR }];
run(0.3);
T.assert(game.state === "over" && game.best >= game.score && game.score > 0, `running into a high obstacle standing ends the run, the best kept (${game.best})`);
await T.wait(450);
await T.key("Space");
await T.until(() => game.state === "playing" && game.coinsTaken === 0 && game.speed < SPEED + 10, 1000, "Space runs again from the start");
game.spawnIn = 1e9;
game.obstacles = [{ kind: "low", x: RUNNER_X + 60, y: GROUND - 25, w: 40, h: 50 }];
run(0.5);
T.assert(game.state === "over", "running into a low obstacle ends the run");
return `ran and sped up, jumped ${Math.round(low)} tapped and ${Math.round(high)} held, ducked with ↓ and S, tap jump, swipe duck, cleared a low and a high obstacle, a coin, spawns of both kinds, paused, day to night, two game overs, best ${game.best}`;
