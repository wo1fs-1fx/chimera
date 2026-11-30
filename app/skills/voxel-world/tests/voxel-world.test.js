// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
await T.until(() => window.world && world.ready, 20000, "three.js came from jsDelivr and the world was drawn");
const { renderer, scene, camera, player: p, SIZE, HEIGHT, SEA } = world;
const screen = document.getElementById("screen");
T.assert(renderer.getContext() instanceof WebGL2RenderingContext, "it draws with WebGL 2");
T.assert(world.state === "title" && !screen.hidden, "it opens on its title screen");

// The terrain: hills from value noise, grass or sand over dirt over stone, water up to sea level.
const kinds = {}, tops = new Set();
let wrong = 0;
for (let x = 0; x < SIZE; x++) for (let z = 0; z < SIZE; z++) {
  const t = world.top(x, z), b = world.getBlock(x, t, z);
  tops.add(t);
  if (!["grass", "sand", "wood", "leaves"].includes(b) || world.getBlock(x, 0, z) !== "stone") wrong++;
  for (let y = 0; y < HEIGHT; y++) {
    const k = world.getBlock(x, y, z);
    kinds[k] = (kinds[k] || 0) + 1;
    if (k === "water" && (y > SEA || !["water", "sand"].includes(world.getBlock(x, y - 1, z)))) wrong++;
  }
}
for (const k of ["grass", "dirt", "stone", "sand", "water", "wood", "leaves"]) T.assert(kinds[k] > 0, "the world has " + k);
T.assert(tops.size >= 6, "the ground rises and falls (" + tops.size + " heights)");
T.assert(wrong === 0, "every column has grass or sand on top and stone at the bottom, and water lies on sand up to sea level (" + wrong + " wrong)");
const solidCount = SIZE * SIZE * HEIGHT - kinds.air - kinds.water;
T.assert(world.drawn > 500 && world.drawn < solidCount * 0.6, `only blocks that can be seen are drawn (${world.drawn} of ${solidCount}), in one instanced mesh`);
T.assert(scene.fog && scene.background.getHex() === scene.fog.color.getHex(), "the sky's colour, with fog of the same colour");
T.assert(document.querySelectorAll("#bar .slot").length === 5 && document.getElementById("cross"), "a hotbar of 5 blocks and a crosshair");

// Space starts it; the player falls onto the ground at the middle.
await T.key("Space");
await T.until(() => world.state === "playing" && screen.hidden, 1000, "Space starts it");
await T.wait(900);
await T.until(() => p.onGround, 3000, "the player lands on the ground");
const mid = SIZE / 2;
T.assert(Math.abs(p.pos.y - (world.top(mid, mid) + 1)) < 0.01, "gravity puts its feet on the top block of its column");

// A test yard: a stone floor at Y with nothing above it, well above every hill.
const Y = 17;
function yard() {
  for (let x = 8; x <= 22; x++) for (let z = 8; z <= 22; z++) {
    world.setBlock(x, Y, z, "stone");
    for (let y = Y + 1; y < HEIGHT; y++) world.setBlock(x, y, z, "air");
  }
}
async function go(x, z, yaw = 0, pitch = 0) {
  p.pos.set(x, Y + 1.001, z);
  p.vel.set(0, 0, 0);
  Object.assign(p, { yaw, pitch });
  await T.frames(3);
}
yard();
await go(15.5, 15.5);
T.assert(p.onGround && camera.position.distanceTo(p.pos.clone().setY(p.pos.y + 1.6)) < 1e-6, "it stands on the floor, the camera at its eyes");

// Walking, turning and looking with keys only.
T.down("KeyW"); await T.wait(300); T.up("KeyW");
T.assert(p.pos.z < 15.5 - 0.6 && Math.abs(p.pos.x - 15.5) < 1e-6, "W walks the way it faces");
let x0 = p.pos.x;
T.down("KeyD"); await T.wait(300); T.up("KeyD");
T.assert(p.pos.x > x0 + 0.6, "D steps to the right");
let a0 = p.yaw;
T.down("ArrowLeft"); await T.wait(300); T.up("ArrowLeft");
T.assert(p.yaw > a0 + 0.3, "the left arrow turns left");
a0 = p.yaw;
T.down("ArrowRight"); await T.wait(300); T.up("ArrowRight");
T.assert(p.yaw < a0 - 0.3, "the right arrow turns right");
a0 = p.pitch;
T.down("ArrowUp"); await T.wait(300); T.up("ArrowUp");
T.assert(p.pitch > a0 + 0.2, "the up arrow looks up");
world.look(0, 10);
T.assert(p.pitch > 1.5 && p.pitch < Math.PI / 2, "looking up stops short of straight up (as mouse look does)");
world.look(0, -20);
T.assert(p.pitch < -1.5 && p.pitch > -Math.PI / 2, "and down short of straight down");

// Jumping, and landing again.
await go(15.5, 15.5);
T.down("Space");
await T.until(() => p.pos.y > Y + 1.5, 1000, "Space jumps");
T.up("Space");
await T.until(() => p.onGround && Math.abs(p.pos.y - (Y + 1.001)) < 1e-6, 2000, "and it lands back on the floor");

// Blocks stop it; it can jump up onto a step one block high.
world.setBlock(15, Y + 1, 12, "stone");
world.setBlock(15, Y + 2, 12, "stone");
await go(15.5, 15.5);
T.down("KeyW"); await T.wait(1200); T.up("KeyW");
T.assert(Math.abs(p.pos.z - 13.301) < 0.01, "a wall stops it at its face (z " + p.pos.z.toFixed(3) + ")");
world.setBlock(15, Y + 2, 12, "air");
let highest = 0;
T.down("KeyW"); T.down("Space");
await T.until(() => { highest = Math.max(highest, p.pos.y); return p.pos.z < 12.4; }, 3000, "holding W and Space takes it over a step");
T.up("KeyW"); T.up("Space");
T.assert(highest > Y + 2, "it went up over the step, not through it");

// Digging and placing: the ray, F, a click, 1 to 5, E and a right click.
yard();
world.setBlock(15, Y + 2, 12, "stone");
await go(15.5, 15.5);
const t = world.target();
T.assert(t && t.hit.join() === "15,19,12" && t.place.join() === "15,19,13", "the ray finds the block in front, and the face it hits: " + JSON.stringify(t));
await T.key("KeyF");
T.assert(world.getBlock(15, Y + 2, 12) === "air", "F digs the block in front");
world.setBlock(15, Y + 2, 12, "dirt");
await T.frames(2);
const [cx, cy] = T.at(0.5, 0.5);
await T.tap(cx, cy);
T.assert(world.getBlock(15, Y + 2, 12) === "air", "a click digs too (with no pointer lock, as here)");
world.setBlock(15, Y + 2, 11, "stone");
await T.frames(2);
await T.key("Digit5");
T.assert(world.selected === "wood" && document.querySelectorAll("#bar .slot")[4].classList.contains("on"), "5 picks wood, and the hotbar shows it");
await T.key("KeyE");
T.assert(world.getBlock(15, Y + 2, 12) === "wood", "E puts the picked block on the face in front");
await T.key("Digit3");
T.assert(world.selected === "stone", "3 picks stone");
await T.frames(2);
renderer.domElement.dispatchEvent(new PointerEvent("pointerdown", { clientX: cx, clientY: cy, button: 2, buttons: 2, bubbles: true, pointerId: 1, isPrimary: true }));
await T.frames(2);
T.assert(world.getBlock(15, Y + 2, 13) === "stone", "a right click places it too");
yard();
await go(15.5, 15.5, 0, -1.5);
const down = world.target();
T.assert(down && down.hit.join() === "15,17,15", "looking down, the ray finds the floor under its feet");
await T.key("KeyE");
T.assert(world.getBlock(15, Y + 1, 15) === "air", "a block isn't placed where the player stands");
T.assert(!world.dig([3, 0, 3]) && world.getBlock(3, 0, 3) === "stone", "the bottom layer can't be dug");

// Pausing: P or Escape; nothing moves; P or Enter goes on. A refused pointer lock changes nothing.
await go(15.5, 15.5);
await T.key("KeyP");
T.assert(world.state === "paused" && !screen.hidden, "P pauses");
const z0 = p.pos.z;
T.down("KeyW"); await T.wait(250); T.up("KeyW");
T.assert(p.pos.z === z0, "nothing moves while it's paused");
await T.key("KeyP");
T.assert(world.state === "playing" && screen.hidden, "P goes on");
await T.key("Escape");
T.assert(world.state === "paused", "Escape pauses too");
await T.key("Enter");
T.assert(world.state === "playing", "Enter goes on");

// The mouse turns the view only while the pointer is locked (pretended here: a test can't lock it); losing the lock pauses.
const canvas = renderer.domElement, yaw0 = p.yaw, pitch0 = p.pitch;
document.dispatchEvent(new MouseEvent("mousemove", { movementX: 100, bubbles: true }));
T.assert(p.yaw === yaw0, "without the lock, moving the mouse doesn't turn the view");
Object.defineProperty(document, "pointerLockElement", { configurable: true, get: () => canvas });
document.dispatchEvent(new Event("pointerlockchange"));
document.dispatchEvent(new MouseEvent("mousemove", { movementX: 100, movementY: -50, bubbles: true }));
T.assert(p.yaw < yaw0 - 0.2 && p.pitch > pitch0 + 0.1, "with it, the mouse to the right turns right and up looks up");
delete document.pointerLockElement;
document.dispatchEvent(new Event("pointerlockchange"));
T.assert(world.state === "paused", "losing the lock (the browser's Esc) pauses");
await T.key("Enter");
world.capture();
await T.wait(300);
T.assert(world.state === "playing" && !document.pointerLockElement, "a pointer lock that's refused leaves it playing, by keys");
await T.frames(3);
T.assert(renderer.info.render.calls > 0 && renderer.info.render.triangles > 0, "it draws every frame");
return `terrain ${tops.size} heights, ${world.drawn} of ${solidCount} blocks drawn; walked, turned, looked, jumped, stopped at a wall, climbed a step, dug (F, click), placed (E, right click), 1-5, not into itself, paused (P, Esc), mouse look under a lock`;
