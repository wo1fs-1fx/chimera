// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const W = 600, H = 900, random = Math.random, canvas = document.querySelector("canvas");
Math.random = () => 0.5; // no drops by chance (0.5 is over POWER_CHANCE), the same sparks every run
const s = () => game.ship;
const calm = () => Object.assign(game, { queue: [], foes: [], bolts: [], drops: [], shots: [], nextWaveIn: 1e9 }); // only the test's own things
const foe = (kind, x, y, path = "straight") => { const k = KINDS[kind], e = { kind, path, i: 0, x, x0: x, y, r: k.r, hp: k.hp, max: k.hp, t: 0, home: y, fireIn: 99, flash: 0 }; game.foes.push(e); return e; };
const drop = (kind) => game.drops.push({ x: s().x, y: s().y, vx: 0, vy: 0, r: 14, kind });
const bolt = () => game.bolts.push({ x: s().x, y: s().y, vx: 0, vy: 0, r: 5 });
const at = (x, y) => T.at(x / W, y / H);
const press = (type, [x, y]) => (type === "pointerdown" ? canvas : window).dispatchEvent(new PointerEvent(type, { clientX: x, clientY: y, bubbles: true, pointerId: 1, isPrimary: true, buttons: 1 }));

T.assert(window.game && game.state === "title", "it opens on its title screen");
// The starfield: three layers, the near ones faster.
const far = stars.find((st) => st.z === 1 && st.y < H - 200), near = stars.find((st) => st.z === 3 && st.y < H - 400), f0 = far.y, n0 = near.y;
await T.wait(300);
T.assert(far.y > f0 && near.y - n0 > (far.y - f0) * 4, `the stars scroll, the near layer faster (${Math.round(near.y - n0)} against ${Math.round(far.y - f0)})`);

// Space starts wave 1, made from WAVES[0]: six darts in a line, weaving.
await T.key("Space");
await T.until(() => game.state === "playing" && game.foes.length === 6, 1000, "Space starts wave 1 and its darts come in");
T.assert(game.wave === 1 && game.foes.every((e, i) => e.kind === "dart" && e.path === "sine" && Math.abs(e.x0 - (i + 1) * W / 7) < 0.01), "wave 1 is WAVES[0]: six darts in a line");
const weaver = game.foes[2], wx = weaver.x;
await T.wait(250);
T.assert(Math.abs(weaver.x - wx) > 5 && weaver.y > -20, "the darts weave on their sine path as they come down");
calm();

// Flying: the arrows and WASD; the ship stays on the screen.
let x0 = s().x;
T.down("ArrowLeft"); await T.wait(250); T.up("ArrowLeft");
T.assert(s().x < x0 - 40, "← flies left");
x0 = s().x;
T.down("KeyD"); await T.wait(250); T.up("KeyD");
T.assert(s().x > x0 + 40, "D flies right");
const y0 = s().y;
T.down("KeyW"); await T.wait(250); T.up("KeyW");
T.assert(s().y < y0 - 40, "W flies up");
s().x = 40;
T.down("KeyA"); await T.wait(300); T.up("KeyA");
T.assert(s().x === s().r, "it stops at the edge");
s().x = W / 2;

// Space fires straight up; a dart falls to one shot, a gunner to three.
T.down("Space"); await T.wait(400); T.up("Space");
T.assert(game.shots.length >= 2 && game.shots.every((b) => b.vy < -500 && b.vx === 0), "holding Space fires straight up");
await T.wait(500);
calm();
let score0 = game.score;
foe("dart", s().x, s().y - 300);
T.down("Space");
await T.until(() => game.foes.length === 0, 2000, "a dart goes down when shot");
T.up("Space");
T.assert(game.score === score0 + 100 && particles.length > 10, "it scores 100 and blows up in sparks");
await T.wait(400);
calm();
score0 = game.score;
const gunner = foe("gunner", s().x, s().y - 330), hits = new Set();
T.down("Space");
await T.until(() => { hits.add(gunner.hp); return game.foes.length === 0; }, 3000, "a gunner goes down in the end");
T.up("Space");
T.assert(hits.has(3) && hits.has(2) && hits.has(1) && game.score === score0 + 250, "a gunner takes three hits and scores 250");
await T.wait(400);

// Enemy shots: a gunner fires at the ship.
calm();
const g2 = foe("gunner", s().x + 200, 220, "hover");
g2.fireIn = 0.05;
await T.until(() => game.bolts.length > 0, 1000, "the gunner fires");
const b = game.bolts[0], to = [s().x - b.x, s().y - b.y], cos = (b.vx * to[0] + b.vy * to[1]) / Math.hypot(b.vx, b.vy) / Math.hypot(...to);
T.assert(cos > 0.97, "its shot flies at the ship");

// A hit costs a life, then the ship is safe a moment.
calm();
s().safe = 0;
const lives0 = game.lives;
bolt();
await T.frames(3);
T.assert(game.lives === lives0 - 1 && s().safe > 0, "a shot on the ship costs a life");
bolt();
await T.frames(3);
T.assert(game.lives === lives0 - 1, "right after, another hit does nothing");
await T.wait(2100);

// Power-ups: spread fires three at once, rapid fires twice as often, the shield takes hits, and each runs out.
calm();
const volley = async () => { game.shots = []; T.down("Space"); await T.frames(2); T.up("Space"); await T.frames(1); return game.shots.length; };
const shotsIn = async (ms) => { game.shots = []; game.fireIn = 0; T.down("Space"); await T.wait(ms); T.up("Space"); return game.shots.length; };
game.fireIn = 0;
T.assert(await volley() === 1, "a plain shot is one");
drop("spread");
await T.frames(2);
T.assert(game.power.spread > 9, "catching the spread power-up starts its timer");
await T.wait(200);
game.fireIn = 0;
const spread = await volley();
T.assert(spread === 3 && game.shots.some((x) => x.vx < -100) && game.shots.some((x) => x.vx > 100), "with spread, three shots fan out");
game.power.spread = 0.05;
await T.wait(200);
game.fireIn = 0;
T.assert(game.power.spread === 0 && await volley() === 1, "when its time runs out, one shot again");
const plain = await shotsIn(600);
drop("rapid");
await T.frames(2);
const rapid = await shotsIn(600);
T.assert(game.power.rapid > 0 && rapid >= plain * 1.7, `rapid fire shoots about twice as often (${rapid} shots against ${plain})`);
calm();
s().safe = 0;
drop("shield");
await T.frames(2);
const lives1 = game.lives;
bolt();
await T.frames(3);
T.assert(game.power.shield > 0 && game.lives === lives1 && game.bolts.length === 0, "the shield takes a shot");
game.power.shield = 0;

// The boss comes every BOSS_EVERY waves, with its health bar's numbers; it fires a fan; it falls and the waves go on.
calm();
game.wave = BOSS_EVERY - 1;
game.nextWave();
await T.until(() => game.foes.some((e) => e.kind === "boss"), 1000, "wave " + BOSS_EVERY + " brings the boss");
const boss = game.foes.find((e) => e.kind === "boss");
T.assert(game.wave === BOSS_EVERY && boss.hp === KINDS.boss.hp && boss.max === boss.hp, "the boss has its health, " + boss.hp);
await T.until(() => boss.y > 100, 3000, "the boss comes down");
game.bolts = [];
boss.fireIn = 0.02;
await T.until(() => game.bolts.length > 0, 1000, "the boss fires");
T.assert(game.bolts.length === KINDS.boss.aim.length, "a fan of " + KINDS.boss.aim.length + " shots");
game.bolts = [];
s().safe = 9;
score0 = game.score;
boss.hp = 2;
game.shots.push({ x: boss.x, y: boss.y, vx: 0, vy: 0, r: 4 }, { x: boss.x, y: boss.y + 1, vx: 0, vy: 0, r: 4 });
await T.until(() => !game.foes.includes(boss), 1000, "the boss falls");
T.assert(game.score === score0 + KINDS.boss.points && game.drops.length === 1, "it scores " + KINDS.boss.points + " and always drops a power-up");
await T.until(() => game.wave === BOSS_EVERY + 1, 3000, "after the boss the next wave comes");
await T.until(() => game.foes.length === 6, 1000, "WAVES come round again");
T.assert(game.foes.every((e) => e.kind === "dart"), "wave " + (BOSS_EVERY + 1) + " is WAVES[0] again");

// P pauses: nothing moves.
await T.key("KeyP");
T.assert(game.state === "paused", "P pauses");
const ys = game.foes.map((e) => e.y), star0 = stars[0].y;
await T.wait(200);
T.assert(game.foes.every((e, i) => e.y === ys[i]) && stars[0].y === star0, "nothing moves while paused");
await T.key("KeyP");
T.assert(game.state === "playing", "P goes on");
calm();

// A drag: the ship moves as far as the pointer does, and fires by itself while it's held.
const sx = s().x, sy = s().y;
press("pointerdown", at(sx, sy));
await T.frames(2); // the drag starts at the first step the pointer is down
T.move(...at(sx + 120, sy - 60));
await T.frames(4);
T.assert(Math.abs(s().x - (sx + 120)) < 3 && Math.abs(s().y - (sy - 60)) < 3, "dragging moves the ship by as much");
await T.wait(300);
T.assert(game.shots.length >= 1, "it fires by itself while held");
press("pointerup", at(sx + 120, sy - 60));
await T.frames(2);
T.assert(!pointer.down, "letting go stops it");

// The last life lost is game over; the best score is kept; Space plays again.
calm();
s().safe = 0;
game.lives = 1;
bolt();
await T.until(() => game.state === "over", 1000, "losing the last life ends the game");
T.assert(game.best >= game.score && game.score > 5000, "the best score is kept: " + game.best);
await T.wait(450);
await T.key("Space");
await T.until(() => game.state === "playing" && game.wave === 1 && game.score === 0 && game.lives === 3, 1000, "Space plays again from wave 1");
Math.random = random;
return `stars in layers; wave 1 from WAVES (6 weaving darts); flew by arrows and WASD; shot a dart (1 hit) and a gunner (3); its shot came at the ship; hit, then safe; spread ${spread}, rapid ${rapid} vs ${plain}, shield held; boss with ${KINDS.boss.hp} health, fan of ${KINDS.boss.aim.length}, felled; waves went round; paused; dragged; game over with best ${game.best}; played again`;
