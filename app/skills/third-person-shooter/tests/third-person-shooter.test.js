// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
await T.until(() => window.game && game.state !== "loading", 30000, "three.js came from jsDelivr and the models loaded");
T.assert(game.state === "title", "it opens on its title screen");
const { hero, renderer } = game;
T.assert(renderer.getContext() instanceof WebGL2RenderingContext, "it draws with WebGL 2");
for (const clip of ["Idle_", "Walk_", "PistolAim^", "PistolShoot^", "PistolReload^"]) T.assert(hero.clips[clip], `the hero has ${clip}`);
T.assert(game.guns.length >= 1 && game.guns[0].o.parent?.name === "hand_r", "the gun is in the right hand");
T.assert(game.guns[0].length > 0.2 && game.guns[0].length < 1.5, "the gun is sized in metres");
T.assert(game.boxes.length >= 1, "the props are solid");
T.assert(game.scene.background.isTexture && game.scene.background.mapping === 303, "the sky goes all round and overhead");

await T.key("Enter");
T.assert(game.state === "playing" && game.zombies.length >= 3, "Enter starts the first wave");
game.frozen = true;
const away = () => game.zombies.forEach((z, i) => z.root.position.set(15, 0, 10 + i));
away();
await T.wait(300);
const z0 = hero.root.position.z;
T.down("KeyW"); await T.wait(500); T.up("KeyW");
T.assert(hero.root.position.z < z0 - 1, `W walks forward (${z0.toFixed(2)} to ${hero.root.position.z.toFixed(2)})`);

// Aim straight ahead at a zombie under the crosshair (the camera is over the right shoulder).
hero.root.position.set(0, 0, 5);
game.yaw = Math.PI;
game.pitch = -0.05;
const z = game.zombies[0];
z.root.position.set(0.65, 0, -2);
await T.wait(300);
const hp = z.hp, ammo = game.ammo;
T.down("KeyF"); await T.wait(60); T.up("KeyF");
await T.wait(150);
T.assert(game.ammo === ammo - 1, `a shot uses a round (${ammo} to ${game.ammo})`);
T.assert(z.hp < hp, "and hits the zombie under the crosshair");
T.down("KeyF"); await T.wait(900); T.up("KeyF");
T.assert(z.dead && game.kills === 1, "a few more bring it down");
// Shooting while aiming a little down leaves the hero standing, not folding further each frame.
game.pitch = -0.4;
await T.wait(1200);
const head = hero.model.getObjectByName("Head").getWorldPosition(hero.root.position.clone()).y;
T.assert(head > 1.3, `the hero stays upright after shooting (head at ${head.toFixed(2)} m)`);
game.pitch = -0.05;
await T.key("KeyR");
await T.wait(2000);
T.assert(game.ammo === game.guns[0].mag, "R reloads");

game.frozen = false;
const y = game.zombies.find((o) => !o.dead);
y.root.position.copy(hero.root.position).add(hero.root.position.clone().set(0, 0, -1));
const health = game.hp;
await T.until(() => game.hp < health, 6000, "a zombie in reach hurts");
game.hp = 1;
await T.until(() => game.state === "lost", 8000, "with no health left you fall");
await T.wait(1700);
await T.key("Enter");
T.assert(game.state === "playing" && game.hp > 1 && game.kills === 0, "Enter starts again");

// Every wave down wins.
game.frozen = true;
for (let i = 0; i < 6 && game.state === "playing"; i++) {
  for (const o of game.zombies) o.dead = true;
  await T.wait(2400);
}
T.assert(game.state === "won", `clearing every wave wins (${game.state}, wave ${game.wave})`);
await T.wait(1600);
await T.key("Enter");
await T.wait(500);
