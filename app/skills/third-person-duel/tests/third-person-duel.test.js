// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
await T.until(() => window.game && game.state !== "loading", 30000, "three.js came from jsDelivr and both fighters loaded");
T.assert(game.state === "title", "it opens on its title screen");
const { hero, foe, renderer } = game;
T.assert(renderer.getContext() instanceof WebGL2RenderingContext, "it draws with WebGL 2");
for (const f of [hero, foe]) {
  for (const clip of ["Idle", "Walk", "Run", "Roll", "Punch", "SwordAttack", "GetHit", "Death"]) T.assert(f.clips[clip], `a fighter has the ${clip} animation`);
  T.assert(f.model.getObjectByName("hand_r").children.some((c) => c.isGroup), "a sword in the right hand");
}
await T.key("Enter");
T.assert(game.state === "playing" && document.getElementById("screen").hidden, "Enter starts the fight");
foe.frozen = true;
const gap = () => Math.hypot(hero.pos.x - foe.pos.x, hero.pos.z - foe.pos.z);
let g = gap();
T.down("KeyW"); await T.wait(500); T.up("KeyW");
T.assert(gap() < g - 1.2, `W runs toward the enemy (${g.toFixed(2)} to ${gap().toFixed(2)})`);
const x = hero.pos.x;
T.down("KeyD"); await T.wait(300); T.up("KeyD");
T.assert(Math.abs(hero.pos.x - x) > 0.6, "D moves sideways");

// Face to face, a swing lands and costs stamina; a roll moves and dodges.
const face = (d) => { hero.pos.set(0, 0, 1); foe.pos.set(0, 0, 1 - d); hero.root.rotation.y = Math.PI; foe.root.rotation.y = 0; };
await T.wait(200);
face(1.5);
let hp = foe.hp;
await T.key("KeyJ");
T.assert(hero.action?.kind === "swing" && hero.stamina < 100, "J swings and uses stamina");
await T.until(() => !hero.action, 4000, "the swing ends");
T.assert(foe.hp === hp - game.MOVES.swing.damage, `the swing hits the enemy once (${hp} to ${foe.hp})`);
await T.wait(300);
const from = hero.pos.clone();
await T.key("Space");
T.assert(hero.action?.kind === "roll", "Space rolls");
await T.until(() => !hero.action, 4000, "the roll ends");
T.assert(hero.pos.distanceTo(from) > 2, `a roll carries the hero (${hero.pos.distanceTo(from).toFixed(2)} m)`);

// The enemy attacks a hero who stands there, and a guard takes most of it.
foe.frozen = false;
game.FOE.aggression = 1;
face(1.4);
hp = hero.hp;
await T.until(() => hero.hp < hp, 8000, "the enemy winds up and hits");
const full = hp - hero.hp;
await T.until(() => !hero.action, 3000, "the hero recovers");
T.down("KeyL");
face(1.4);
hp = hero.hp;
await T.until(() => hero.hp < hp, 8000, "the enemy hits the guard");
T.assert(hp - hero.hp < full * 0.5, `guarding takes most of the blow (${full} down to ${hp - hero.hp})`);
T.up("KeyL");

// The last blow wins, and Enter brings round 2.
foe.frozen = true;
foe.action = null;
foe.hp = 1;
await T.wait(200);
face(1.4);
await T.key("KeyJ");
await T.until(() => game.state === "won", 6000, "the enemy falls and the fight is won");
await T.key("Enter");
T.assert(game.state === "playing" && game.round === 2 && hero.hp === hero.max && foe.hp > 120, "Enter starts a harder round 2");
