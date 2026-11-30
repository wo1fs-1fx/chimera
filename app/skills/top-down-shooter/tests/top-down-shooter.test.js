// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const W = 960, H = 540;
T.assert(window.game && game.state === "title", "it opens on its title screen");
await T.key("Enter");
await T.until(() => game.state === "playing" && game.wave === 1 && game.queue.length > 0, 1000, "Enter starts wave 1");
const p = () => game.player;
const calm = () => { game.queue = []; game.enemies = []; game.nextWaveIn = 1e9; }; // no enemies but the test's own
const enemy = (kind, x, y, speed = 0) => { const k = { runner: [11, 1], brute: [22, 4] }[kind]; game.enemies.push({ kind, x, y, r: k[0], speed, hp: k[1], flash: 0 }); };
calm();

// Moving, and aiming the way it moved while the mouse hasn't been used
const x0 = p().x;
T.down("KeyD"); await T.wait(300); T.up("KeyD");
T.assert(p().x > x0 + 40, "D moves right");
const y0 = p().y;
T.down("ArrowUp"); await T.wait(300); T.up("ArrowUp");
T.assert(p().y < y0 - 40, "the up arrow moves up");
T.assert(Math.abs(p().aim + Math.PI / 2) < 0.01, "with only keys, it aims the way it last moved");
game.bullets = [];
T.down("Space"); await T.wait(250); T.up("Space");
T.assert(game.bullets.length >= 2 && game.bullets.every((b) => b.vy < -500), "holding Space shoots that way");

// The mouse aims, and holding it down shoots where it points
Object.assign(p(), { x: W / 2, y: H / 2 });
const [mx, my] = T.at((W / 2 + 220) / W, 0.5);
T.move(mx, my);
await T.frames(2);
T.assert(Math.abs(p().aim) < 0.05, "it aims at the mouse");
game.bullets = [];
await T.tap(mx, my, 300);
T.assert(game.bullets.length >= 2 && game.bullets.every((b) => b.vx > 500 && Math.abs(b.vy) < 60), "holding the mouse button shoots at it");

// Pause
await T.key("KeyP");
T.assert(game.state === "paused", "P pauses");
const xp = p().x;
T.down("KeyD"); await T.wait(200); T.up("KeyD");
T.assert(p().x === xp, "nothing moves while paused");
await T.key("KeyP");
T.assert(game.state === "playing", "P goes on");

// A runner falls to one shot, a brute to four
await T.wait(300); // the shots from before have flown off
calm();
const s0 = game.score;
enemy("runner", p().x + 160, p().y);
T.down("Space");
await T.until(() => game.enemies.length === 0, 3000, "a runner goes down when shot");
T.up("Space");
T.assert(game.score === s0 + 10, "a runner scores 10");
await T.wait(300);
const s1 = game.score, seen = new Set();
enemy("brute", p().x + 200, p().y);
T.down("Space");
await T.until(() => { const b = game.enemies[0]; if (b) seen.add(b.hp); return !b; }, 4000, "a brute goes down in the end");
T.up("Space");
T.assert(seen.has(4) && seen.has(3) && seen.has(1) && game.score === s1 + 40, `a brute takes four hits and scores 40 (it had ${[...seen].join(", ")} hits left on the way)`);
await T.wait(300);

// Enemies chase the player
calm();
enemy("runner", p().x - 300, p().y, 150);
await T.wait(300);
T.assert(Math.hypot(game.enemies[0].x - p().x, game.enemies[0].y - p().y) < 260, "enemies come after the player");

// Getting hit costs one health, then a short time safe from hits; a pickup heals
calm();
p().invuln = 0;
const hp0 = p().hp;
enemy("runner", p().x, p().y);
await T.until(() => p().hp === hp0 - 1, 1000, "an enemy touching the player costs one health");
calm();
enemy("runner", p().x, p().y);
await T.wait(200);
T.assert(p().hp === hp0 - 1 && p().invuln > 0, "right after a hit, another one does nothing");
calm();
game.pickups.push({ x: p().x, y: p().y, r: 10, life: 8 });
await T.until(() => p().hp === hp0, 1000, "a pickup heals one hit");

// When a wave is cleared, the next one comes with more enemies
calm();
game.nextWaveIn = 0.05;
await T.until(() => game.wave === 2, 1000, "the next wave comes");
T.assert(game.queue.length > 6, "the next wave is bigger");
calm();

// Losing the last health ends it; the best is kept; then play again
p().hp = 1;
p().invuln = 0;
enemy("runner", p().x, p().y);
await T.until(() => game.state === "over", 1000, "losing the last health ends the game");
T.assert(game.best >= game.score && game.score >= 50, "the best score is kept");
await T.wait(450);
await T.key("Enter");
await T.until(() => game.state === "playing" && game.wave === 1 && game.score === 0 && p().hp === 5, 1000, "Enter plays again from wave 1");
return "moved, aimed with keys and mouse, shot with Space and the mouse, paused, runner in one shot, brute in four, chased, hit then safe, healed, next wave, game over with best, played again";
