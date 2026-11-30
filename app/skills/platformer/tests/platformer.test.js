// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
T.assert(window.game && game.state === "title", "it opens on its title screen");
await T.key("Space");
await T.until(() => game.state === "playing" && game.level === 0, 1000, "Space starts level 1");
const p = () => game.player;
await T.until(() => p().onGround, 1000, "the runner stands on the ground");
game.enemies = []; // walkers are placed where the test needs them
const standY = p().y, home = { ...game.home };
let top = Infinity; // the highest the runner gets, watched on every step
const step = game.step;
game.step = function (dt) { step.call(this, dt); if (this.player) top = Math.min(top, this.player.y); };

// Running
const x0 = p().x;
T.down("ArrowRight"); await T.wait(300); T.up("ArrowRight");
T.assert(p().x > x0 + 40 && p().face === 1, "ArrowRight runs right");
const x1 = p().x;
T.down("KeyA"); await T.wait(450); T.up("KeyA");
T.assert(p().x < x1 - 20 && p().face === -1, "A turns the runner round and runs left");

// Variable jump height: a tap jumps lower than holding the key
async function jump(ms) {
  await T.until(() => p().onGround && p().vy === 0, 2000, "the runner lands");
  top = p().y;
  T.down("Space"); await T.wait(ms); T.up("Space");
  await T.until(() => p().onGround, 3000, "it comes down again");
  return standY - top;
}
const lowJump = await jump(40), highJump = await jump(500);
T.assert(lowJump > 20 && highJump > lowJump + 30, `holding jump goes higher (a tap ${Math.round(lowJump)}, held ${Math.round(highJump)})`);

// Coyote time: a jump just after leaving a ledge still counts; later it doesn't
Object.assign(p(), { y: 200, vy: 0, onGround: false, coyote: 0.1, buffer: 0 });
await T.key("Space", 30);
T.assert(p().y < 200, "a jump right after leaving a ledge still jumps (coyote time)");
await T.until(() => p().onGround, 3000, "it lands");
Object.assign(p(), { y: 200, vy: 0, onGround: false, coyote: 0, buffer: 0 });
await T.key("Space", 30);
T.assert(p().y > 200, "a jump in mid-air with no coyote time left does nothing");
await T.until(() => p().onGround, 3000, "it lands");
await T.wait(200);

// Jump buffering: pressing jump just before landing jumps on landing
Object.assign(p(), { y: standY - 14, vy: 300, onGround: false, coyote: 0, buffer: 0 });
await T.key("Space", 40);
await T.frames(2);
T.assert(p().y < standY - 5, "jump pressed just before landing jumps once it lands (buffering)");
await T.until(() => p().onGround, 3000, "it lands");

// Pause
await T.key("KeyP");
T.assert(game.state === "paused", "P pauses");
const tp = game.time;
await T.wait(200);
T.assert(game.time === tp, "nothing moves while paused");
await T.key("KeyP");
T.assert(game.state === "playing", "P goes on");

// Coins
const s0 = game.score;
game.coins.push({ x: p().x, y: p().y, w: 20, h: 20 });
await T.frames(3);
T.assert(game.score === s0 + 10, "a coin scores 10");

// Stomping a walker from above
p().invuln = 0;
const lives0 = game.lives;
game.enemies = [{ x: p().x, y: standY + 4, w: 30, h: 26, vx: 0, vy: 0 }];
Object.assign(p(), { y: standY - 30, vy: 300, onGround: false });
await T.until(() => game.enemies.length === 0, 1000, "landing on a walker stomps it");
T.assert(game.lives === lives0 && game.score === s0 + 60 && p().vy < 0, "a stomp scores 50, costs no life and bounces the runner up");
await T.until(() => p().onGround, 3000, "it lands");

// A walker from the side costs a life and sends the runner back to the start
p().invuln = 0;
game.enemies = [{ x: p().x + 20, y: standY + 4, w: 30, h: 26, vx: -70, vy: 0 }];
await T.until(() => game.lives === lives0 - 1, 1000, "walking into a walker costs a life");
T.assert(Math.abs(p().x - home.x) < 1 && p().invuln > 0, "the runner starts again at the start, blinking");
game.enemies = [];

// Walkers turn at the edge of their floor instead of falling off
const plat = { x: 17.5 * 36, y: 11 * 36 - 13 }; // the first ledge of level 1 (row 11, columns 14 to 19)
game.enemies = [{ x: plat.x, y: plat.y, w: 30, h: 26, vx: 70, vy: 0 }];
await T.until(() => game.enemies[0].vx < 0, 3000, "a walker turns at the edge");
T.assert(Math.abs(game.enemies[0].y - plat.y) < 2 && game.enemies[0].x < 20 * 36, "it stays on its ledge");
game.enemies = [];

// Falling into a pit costs a life, even while blinking
const lives1 = game.lives;
p().y = game.rows * 36 + 60;
await T.until(() => game.lives === lives1 - 1, 1000, "a pit costs a life");

// The camera follows with a dead zone
Object.assign(p(), { x: 30.5 * 36, y: standY, vy: 0, invuln: 1 });
await T.wait(600);
const onScreen = p().x - game.cam.x;
T.assert(game.cam.x > 0 && onScreen >= 960 * 0.35 - 2 && onScreen <= 960 * 0.55 + 2, `the camera follows the runner (it's at ${Math.round(onScreen)} on screen)`);

// A click or tap jumps too
await T.until(() => p().onGround, 3000, "it lands");
const yTap = p().y;
const [cx, cy] = T.at(0.7, 0.3);
await T.tap(cx, cy, 40);
T.assert(p().y < yTap - 5, "a click or tap jumps");
await T.until(() => p().onGround, 3000, "it lands");

// The goal: level 1 leads to level 2, level 2 wins
const s1 = game.score;
Object.assign(p(), { x: game.goal.x, y: game.goal.y });
await T.until(() => game.level === 1, 1000, "reaching the flag goes on to level 2");
T.assert(game.score === s1 + 100 && game.state === "playing", "the flag scores 100");
game.enemies = [];
Object.assign(p(), { x: game.goal.x, y: game.goal.y });
await T.until(() => game.state === "over", 1000, "reaching the last flag ends the game");
T.assert(game.won && game.best >= game.score && game.score > 0, "it's won, and the score is kept as best");

// Play again, then lose every life
await T.wait(450);
await T.key("Space");
await T.until(() => game.state === "playing" && game.level === 0 && game.lives === 3 && game.score === 0, 1000, "Space plays again from level 1");
game.lives = 1;
p().y = game.rows * 36 + 60;
await T.until(() => game.state === "over", 1000, "losing the last life ends the game");
T.assert(!game.won, "it says the game is lost");
game.step = step;
return `ran both ways, jumped ${Math.round(lowJump)} tapped and ${Math.round(highJump)} held, coyote time and buffering, paused, coin, stomp, side hit, edge turn, pit, camera, tap jump, both flags won, played again and lost`;
