// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
await T.until(() => window.game && game.state !== "loading", 30000, "three.js came from jsDelivr and the models loaded");
T.assert(game.state === "title", "it opens on its title screen");
T.assert(window.DUO === DUO, "a page that asks for window.DUO finds it");
const { hero, renderer } = game;
T.assert(renderer.getContext() instanceof WebGL2RenderingContext, "it draws with WebGL 2");
for (const clip of ["Idle_", "Walk_", "PistolAim^", "PistolShoot^"]) T.assert(hero.clips[clip], `the hero has ${clip}`);
T.assert(game.guns.length >= 1 && game.guns[0].o.parent?.name === "hand_r", "the gun is in the right hand");
T.assert(game.boxes.length >= 1, "the props are solid");

// Where the game and the thumbs go on each of the iPhone Duo's screens, and on a computer.
const within = (r, w, h) => r.w > 0 && r.h > 0 && r.x >= 0 && r.y >= 0 && r.x + r.w <= w && r.y + r.h <= h;
for (const [w, h, mode] of [[382, 580, "cover"], [594, 368, "cover"], [669, 867, "big"], [951, 585, "big"], [385, 571, "cover"]]) {
  const l = duoLayout(w, h, { touch: true });
  T.assert(l.mode === mode && within(l.game, w, h) && l.pads.every((p) => within(p, w, h)), `${w}×${h} is ${mode} with everything on the screen (${l.mode})`);
}
T.assert(duoLayout(1280, 800, {}).mode === "desk", "a computer gives the game the whole window");
for (const [w, h] of [[669, 867], [951, 585]]) { // this game lays the thumbs over the yard, which fills the screen
  const o = duoLayout(w, h, { touch: true, over: true });
  T.assert(o.mode === "big" && o.game.w === w && o.game.h === h && o.pads.every((p) => within(p, w, h)), `${w}×${h}: the yard fills the screen, the pads over it`);
}
T.assert(duoLayout(951, 585, { touch: true, over: true, safe: { t: 0, r: 0, b: 34, l: 0 } }).game.h === 551, "the edges the phone keeps are left out once");

await T.key("Enter");
T.assert(game.state === "playing" && game.enemies.length >= 3, "Enter starts the first wave");
game.frozen = true;
game.enemies.forEach((z, i) => z.root.position.set(13, 0, 12 - i));
await T.wait(200);
const x0 = hero.root.position.x;
T.down("KeyD"); await T.wait(500); T.up("KeyD");
T.assert(hero.root.position.x > x0 + 1, `D walks right (${x0.toFixed(2)} to ${hero.root.position.x.toFixed(2)})`);

// Aim straight ahead (-Z, up the screen) at one of them and fire with F.
hero.root.position.set(0, 0, 4);
game.aim = { x: 0, z: -1 };
const z = game.enemies[0];
z.root.position.set(0, 0, -1);
await T.wait(300);
const hp = z.hp, ammo = game.ammo;
T.down("KeyF"); await T.wait(60); T.up("KeyF");
await T.wait(150);
T.assert(game.ammo === ammo - 1, `a shot uses a round (${ammo} to ${game.ammo})`);
T.assert(z.hp < hp, "and hits the one it's aimed at");
T.down("KeyF"); await T.wait(900); T.up("KeyF");
T.assert(z.dead && game.kills === 1, "a few more bring it down");

// Thumbs: the left pad moves, the right one aims and fires, Dash dodges.
let l = game.duo.set({ touch: true });
T.assert(l.mode === "big" && Math.round(document.querySelector("#stage").getBoundingClientRect().left) === l.game.x, "with a touch screen the game sits between the thumb pads");
const touch = (type, x, y, id) => (document.elementFromPoint(x, y) || document.body).dispatchEvent(new PointerEvent(type,
  { pointerId: id, pointerType: "touch", isPrimary: id === 7, clientX: x, clientY: y, bubbles: true, cancelable: true }));
const left = l.pads.find((p) => p.side === "left"), right = l.pads.find((p) => p.side === "right");
const lx = left.x + left.w / 2, ly = left.y + left.h * 0.6, rx = right.x + right.w / 2, ry = right.y + right.h * 0.6;
hero.root.position.set(0, 0, 4);
await T.wait(100);
touch("pointerdown", lx, ly, 7); touch("pointermove", lx - 50, ly, 7);
await T.wait(500);
T.assert(hero.root.position.x < -1, `a thumb on the left pad moves (${hero.root.position.x.toFixed(2)})`);
touch("pointerup", lx - 50, ly, 7);
const y = game.enemies.find((o) => !o.dead);
hero.root.position.set(0, 0, 4);
y.root.position.set(4, 0, 4); // to the right of the hero
await T.wait(200);
const yhp = y.hp;
touch("pointerdown", rx, ry, 8); touch("pointermove", rx + 55, ry, 8);
await T.until(() => y.hp < yhp, 2000, "pushing the right thumb towards one aims at it and fires");
touch("pointerup", rx + 55, ry, 8);
T.assert(Math.abs(game.aim.x - 1) < 0.05, "the aim follows the right thumb");
const b = game.duo.buttons.find((q) => q.id === "dash").at;
T.assert(b.y > 120 && b.x < innerWidth - 40, `Dash sits by the right stick, out of the top corners (${Math.round(b.x)}, ${Math.round(b.y)})`);
touch("pointerdown", b.x, b.y, 9);
await T.until(() => game.dashing, 1000, "the Dash button dashes");
touch("pointerup", b.x, b.y, 9);

// The fold: the book's second half shows the yard from above; Split puts the game on top.
l = game.duo.set({ segments: [{ x: 0, y: 0, width: 640, height: 800 }, { x: 640, y: 0, width: 640, height: 800 }] });
await T.frames(3);
const panel = document.querySelector("#panel");
T.assert(l.mode === "book" && !panel.hidden && Math.round(panel.getBoundingClientRect().left) === 640, "folded like a book, the right half is the panel");
const px = panel.getContext("2d").getImageData(0, 0, panel.width, panel.height).data;
let lit = 0;
for (let i = 0; i < px.length; i += 16) if (px[i] + px[i + 1] + px[i + 2] > 300) lit++;
T.assert(lit > 50, "and the panel shows the yard and the wave");
l = game.duo.set({ segments: null, split: true });
T.assert(l.mode === "table" && Math.round(document.querySelector("#stage").getBoundingClientRect().height) === 400, "Split puts the game on the top half");
l = game.duo.set({ split: false, touch: false });
T.assert(l.mode === "desk" && panel.hidden, "back to the whole window");

// Losing, then winning.
game.frozen = false;
const w = game.enemies.find((o) => !o.dead);
w.root.position.copy(hero.root.position).add(hero.root.position.clone().set(0, 0, -1));
const health = game.hp;
await T.until(() => game.hp < health, 6000, "one in reach hurts");
game.hp = 1;
await T.until(() => game.state === "lost", 8000, "with no health left you fall");
await T.wait(1700);
await T.key("Enter");
T.assert(game.state === "playing" && game.hp > 1 && game.kills === 0, "Enter starts again");
game.frozen = true;
for (let i = 0; i < 6 && game.state === "playing"; i++) {
  for (const o of game.enemies) o.dead = true;
  await T.wait(2400);
}
T.assert(game.state === "won", `clearing every wave wins (${game.state}, wave ${game.wave})`);
await T.wait(1600);
await T.key("Enter");
await T.wait(500);
