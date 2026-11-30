// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const W = 540, H = 960;
T.assert(window.game && game.state === "title", "it opens on its title screen");
await T.key("Space");
await T.until(() => game.state === "playing", 1000, "Space starts it");
const f = () => game.fly;
T.assert(f().vy < 0, "starting flies up at once");
game.nextGate = 1e9; // no gates come on their own during the test
game.gates = [];

// Gravity pulls it down; one press sets its speed upward
Object.assign(f(), { y: H / 2, vy: 0 });
await T.wait(300);
T.assert(f().vy > 0 && f().y > H / 2 + 20, "it falls when nothing is pressed");
Object.assign(f(), { y: H / 2, vy: 300 });
await T.key("Space");
T.assert(f().vy < 0, "Space flies it up");
Object.assign(f(), { y: H / 2, vy: 300 });
const [cx, cy] = T.at(0.5, 0.5);
await T.tap(cx, cy);
T.assert(f().vy < 0, "a click or tap flies it up too");

// Pause
await T.key("KeyP");
T.assert(game.state === "paused", "P pauses");
const yp = f().y;
await T.wait(200);
T.assert(f().y === yp, "nothing moves while paused");
await T.key("KeyP");
T.assert(game.state === "playing", "P goes on");

// Gates scroll toward it, and going through one scores a point and speeds the next ones up
Object.assign(f(), { y: H / 2, vy: -200 });
game.gates.push({ x: W, y: H / 2, gap: 700, passed: false });
const gx = game.gates[0].x;
await T.wait(200);
T.assert(game.gates[0].x < gx - 20, "gates scroll toward it");
const speed0 = game.speed;
game.gates = [{ x: f().x - 1, y: f().y, gap: 700, passed: false }];
await T.until(() => game.score === 1, 1000, "going through a gate scores a point");
T.assert(game.speed > speed0, "the gates come faster after each point");

// New gates narrow as the score rises
game.gates = [];
game.score = 20;
game.nextGate = 0;
await T.frames(2);
T.assert(game.gates.length === 1 && game.gates[0].gap < 250, "a new gate's opening is narrower at a higher score");
game.nextGate = 1e9;
game.gates = [];
game.score = 1;

// Hitting a gate ends it, and the best score is kept
Object.assign(f(), { y: H / 2, vy: 0 });
game.gates = [{ x: f().x, y: 150, gap: 100, passed: true }];
await T.until(() => game.state === "over", 1000, "hitting a gate ends the game");
T.assert(game.best >= 1, "the best score is kept");

// Again, then the ceiling and the ground end it too
await T.wait(550);
await T.key("Space");
await T.until(() => game.state === "playing" && game.score === 0 && game.gates.length === 0, 1000, "Space flies again from 0");
game.nextGate = 1e9;
Object.assign(f(), { y: 30, vy: -400 });
await T.until(() => game.state === "over", 1000, "flying into the top ends it");
await T.wait(550);
const [tx, ty] = T.at(0.5, 0.5);
await T.tap(tx, ty);
await T.until(() => game.state === "playing", 1000, "a tap flies again");
game.nextGate = 1e9;
Object.assign(f(), { y: H - 100, vy: 400 });
await T.until(() => game.state === "over", 1000, "falling to the ground ends it");
return "flew up on start, fell, Space and tap flapped, paused, gates scrolled, scored and sped up, gates narrowed, hit a gate, kept the best, ceiling and ground ended it";
