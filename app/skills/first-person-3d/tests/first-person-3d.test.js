// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
await T.until(() => window.game && game.ready, 20000, "three.js came from jsDelivr and the arena was drawn");
const { renderer, scene } = game.three;
const screen = document.getElementById("screen"), p = () => game.player;
T.assert(renderer.getContext() instanceof WebGL2RenderingContext, "it draws with WebGL 2");
T.assert(game.state === "title" && !screen.hidden, "it opens on its title screen");
await T.key("Space");
await T.until(() => game.state === "playing" && game.wave === 1 && game.queue.length > 0 && screen.hidden, 1000, "Space starts wave 1");
const calm = () => { game.queue = []; game.enemies = []; game.nextWaveIn = 1e9; }; // no enemies but the test's own
const at = (x, z, yaw = 0) => Object.assign(p(), { x, z, yaw, pitch: 0 });
calm();

// Moving and turning with keys only.
at(0, 3);
T.down("KeyW"); await T.wait(300); T.up("KeyW");
T.assert(p().z < 2 && Math.abs(p().x) < 1e-6, "W walks the way it faces");
let x0 = p().x;
T.down("KeyD"); await T.wait(300); T.up("KeyD");
T.assert(p().x > x0 + 1, "D steps to the right");
let a0 = p().yaw;
T.down("ArrowLeft"); await T.wait(300); T.up("ArrowLeft");
T.assert(p().yaw > a0 + 0.4, "the left arrow turns left");
a0 = p().yaw;
T.down("ArrowRight"); await T.wait(300); T.up("ArrowRight");
T.assert(p().yaw < a0 - 0.4, "the right arrow turns right");
at(0, 3);
T.down("ArrowUp"); await T.wait(300); T.up("ArrowUp");
T.assert(p().z < 2, "the up arrow walks forward");

// Pillars and walls stop the player at their faces.
at(0, -6);
T.down("KeyW"); await T.wait(1000); T.up("KeyW");
T.assert(Math.abs(p().z - -8.45) < 0.02, "a pillar stops the player (z " + p().z.toFixed(3) + ")");
at(12, 0, -Math.PI / 2);
T.down("KeyW"); await T.wait(1000); T.up("KeyW");
T.assert(Math.abs(p().x - 14.45) < 0.02, "the arena's wall stops the player (x " + p().x.toFixed(3) + ")");

// Shooting: Space and a click, a muzzle flash, a hit marker; a runner falls to one shot, a brute to four.
at(0, 3);
await T.frames(2);
const cross = document.getElementById("cross");
let s0 = game.score, shots0 = game.shots, marked = false;
const runner = game.spawn("runner", 0, -3);
runner.speed = 0;
await T.frames(2);
T.assert(scene.children.filter((m) => m.geometry?.type === "IcosahedronGeometry" && m.visible).length === 1, "each enemy is drawn");
T.down("Space");
await T.until(() => game.shots > shots0 && game.fx.flash > 0, 1000, "Space shoots, with a muzzle flash");
await T.until(() => { marked ||= cross.classList.contains("hit"); return !game.enemies.length && marked; }, 1000, "the shot hits the runner in front, the crosshair marks it, and it falls");
T.up("Space");
T.assert(game.score === s0 + 10, "a runner scores 10");
await T.wait(250);
game.spawn("runner", 0, -3).speed = 0;
shots0 = game.shots;
const [cx, cy] = T.at(0.5, 0.5);
await T.tap(cx, cy, 100);
T.assert(game.shots > shots0 && game.state === "playing", "a click shoots too (and a pointer lock it can't get changes nothing)");
await T.until(() => !game.enemies.length, 1000, "and hits");
await T.wait(250);
s0 = game.score;
const seen = new Set();
game.spawn("brute", 0, -4).speed = 0;
T.down("Space");
await T.until(() => { const b = game.enemies[0]; if (b) seen.add(b.hp); return !b; }, 4000, "a brute goes down in the end");
T.up("Space");
T.assert(seen.has(4) && seen.has(1) && game.score === s0 + 40, `a brute takes four hits and scores 40 (it had ${[...seen].join(", ")} left on the way)`);
await T.wait(250);
at(0, -4);
const hidden = game.spawn("runner", 0, -13);
hidden.speed = 0;
await T.frames(2);
T.down("Space"); await T.wait(400); T.up("Space");
T.assert(hidden.hp === 1 && game.enemies.length === 1, "a pillar stops shots");

// Enemies chase the player and hurt on touch, then a moment safe.
calm();
at(0, 3);
game.spawn("runner", -8, 3);
await T.wait(400);
T.assert(Math.hypot(game.enemies[0].x - p().x, game.enemies[0].z - p().z) < 7, "an enemy comes after the player");
calm();
p().invuln = 0;
const hp0 = p().hp;
game.spawn("runner", p().x + 0.5, p().z);
await T.until(() => p().hp === hp0 - 15, 1000, "a runner's touch costs 15 health");
T.assert(Number(document.getElementById("hurt").style.opacity) > 0 && document.getElementById("hp").style.width === (hp0 - 15) + "%", "the screen flashes red and the health bar drops");
calm();
game.spawn("runner", p().x + 0.5, p().z);
await T.wait(150);
T.assert(p().hp === hp0 - 15 && p().invuln > 0, "right after a hit, another touch does nothing");

// Waves: once a wave is cleared, a short break, then a bigger one with a brute.
game.queue = []; game.enemies = []; game.nextWaveIn = null;
await T.until(() => game.wave === 2, 4000, "a cleared wave brings the next");
T.assert(game.queue.length > 4 && game.queue.includes("brute"), "it's bigger, with a brute");

// Pausing: P or Escape; nothing moves; P or Enter goes on.
calm();
const e = game.spawn("runner", 6, 0);
await T.key("KeyP");
T.assert(game.state === "paused" && !screen.hidden, "P pauses");
const ex = e.x, z0 = p().z;
T.down("KeyW"); await T.wait(250); T.up("KeyW");
T.assert(e.x === ex && p().z === z0, "nothing moves while it's paused");
await T.key("KeyP");
T.assert(game.state === "playing" && screen.hidden, "P goes on");
await T.key("Escape");
T.assert(game.state === "paused", "Escape pauses too");
await T.key("Enter");
T.assert(game.state === "playing", "Enter goes on");

// The mouse turns the view only while the pointer is locked (pretended here: a test can't lock it); losing the lock pauses.
calm();
const canvas = renderer.domElement, yaw0 = p().yaw;
document.dispatchEvent(new MouseEvent("mousemove", { movementX: 100, bubbles: true }));
T.assert(p().yaw === yaw0, "without the lock, moving the mouse doesn't turn the view");
Object.defineProperty(document, "pointerLockElement", { configurable: true, get: () => canvas });
document.dispatchEvent(new Event("pointerlockchange"));
document.dispatchEvent(new MouseEvent("mousemove", { movementX: 100, movementY: -50, bubbles: true }));
T.assert(p().yaw < yaw0 - 0.2 && p().pitch > 0.1, "with it, the mouse to the right turns right and up looks up");
delete document.pointerLockElement;
document.dispatchEvent(new Event("pointerlockchange"));
T.assert(game.state === "paused", "losing the lock (the browser's Esc) pauses");
await T.key("Enter");

// Losing the last health ends it; the best is kept; then play again.
calm();
Object.assign(p(), { hp: 10, invuln: 0 });
game.spawn("runner", p().x + 0.5, p().z);
await T.until(() => game.state === "over" && !screen.hidden, 1000, "losing the last health ends the game");
T.assert(game.score > 0 && game.best >= game.score && /best/.test(screen.textContent), "the best score is kept and shown");
await T.wait(650);
await T.key("Space");
await T.until(() => game.state === "playing" && game.wave === 1 && game.score === 0 && p().hp === 100, 1000, "Space plays again from wave 1");
await T.frames(3);
T.assert(renderer.info.render.calls > 0 && renderer.info.render.triangles > 0, "it draws every frame");
return `walked, turned, stopped at a pillar and a wall, shot with Space and a click (${game.shots} shots), runner in one, brute in four, shots stopped by a pillar, chased, hurt then safe, wave 2, paused (P, Esc), mouse look under a lock, game over with best ${game.best}, played again`;
