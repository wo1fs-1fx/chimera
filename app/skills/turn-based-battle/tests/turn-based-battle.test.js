// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const random = Math.random;
Math.random = () => 0.5; // so the enemies always go for the weakest hero
// Let the game run, cutting its pauses between turns short, until cond holds.
const fast = async (cond, msg) => {
  for (let i = 0; i < 300 && !cond(); i++) { if (game.phase === "wait") game.wait = Math.min(game.wait, 0.02); await T.frames(1); }
  T.assert(cond(), msg);
};
const menuFor = (u) => fast(() => game.state === "playing" && game.phase === "menu" && game.actor === u, u.name + " gets a turn");
const giveTurn = (u) => { u.t = Math.min(...game.alive().map((o) => o.t)) - 1; }; // u acts next
const tap = (x, y) => T.tap(...T.at(x / W, y / H), 60); // a tap at a point in game units

T.assert(window.game && game.state === "title", "it opens on its title screen");
await T.key("Space");
await T.until(() => game.state === "playing", 1000, "Space starts the first battle");
const [knight, mage, cleric] = game.heroes, blob = game.enemies[0];
T.assert(game.heroes.length === 3 && game.enemies.length === 1 && blob.name === "Blob", "three heroes against one enemy");

// Turn order by speed, shown on the timeline
T.assert(game.actor === mage && game.phase === "menu", "the fastest (the Mage) acts first");
const next4 = game.order(4).map((u) => u.name).join(", "), twelve = game.order(12).map((u) => u.name);
T.assert(next4 === "Cleric, Knight, Blob, Mage", "the timeline lists who acts next by speed: " + next4);
T.assert(twelve.filter((n) => n === "Mage").length > twelve.filter((n) => n === "Blob").length, "a faster one comes round more often");

// Keys: 1 picks Attack, X goes back, 1 and 1 attack the first enemy; the damage floats up
await T.key("Digit1");
T.assert(game.phase === "target", "1 picks Attack, which asks for a target");
await T.key("KeyX");
T.assert(game.phase === "menu", "X goes back to the actions");
await T.key("Digit1"); await T.key("Digit1");
T.assert(blob.hp === 48 && game.floats.some((f) => f.text === "12"), `the Mage hits the Blob for its power, 12 (${blob.hp} left), and the number floats up`);

// Arrows and Enter: the Cleric heals the Knight
knight.hp = 50;
await menuFor(cleric);
await T.key("ArrowDown"); await T.key("Enter");
T.assert(game.phase === "target" && game.targets().length === 3, "↓ and Enter pick Heal, which asks which hero");
await T.key("Enter");
T.assert(knight.hp === 95 && cleric.mp === 30 && game.floats.some((f) => f.text === "+45"), `Heal gives the Knight 45 (${knight.hp} now) for 6 MP`);

// Taps: the Knight shields the Mage; the Blob goes for the weakest hero, and the shield takes its hit
await menuFor(knight);
const b = buttons()[1];
await tap(b.x + b.w / 2, b.y + b.h / 2);
T.assert(game.phase === "target", "tapping Shield asks which hero");
await tap(mage.x, mage.y);
T.assert(mage.shield === 30 && knight.mp === 10, "tapping the Mage shields it (30) for 5 MP");
mage.hp = 30; // now the weakest
await fast(() => mage.shield < 30, "the Blob attacks");
T.assert(mage.hp === 30 && mage.shield === 20 && game.floats.some((f) => f.text === "0 (10 blocked)"), `the Blob hits the weakest hero, and the shield takes its 10 (${mage.shield} left)`);

// Fire burns: 6 more damage when the burning one's turn starts
await menuFor(mage);
await T.key("Digit2"); await T.key("Digit1");
T.assert(blob.hp === 26 && blob.burn === 3 && mage.mp === 33, `Fire hits for 22 (${blob.hp} left) and sets the Blob burning, for 7 MP`);
giveTurn(blob);
await fast(() => blob.burn === 2, "the Blob's turn comes");
T.assert(blob.hp === 20, `the burn takes 6 as its turn starts (${blob.hp} left)`);

// Defend halves the next hit
await menuFor(cleric);
await T.key("Digit4");
T.assert(cleric.guard, "4 picks Defend");
cleric.hp = 20; // now the weakest
giveTurn(blob);
await fast(() => cleric.hp < 20, "the Blob attacks the Cleric");
T.assert(cleric.hp === 15, `defending halves the Blob's 10 to 5 (${cleric.hp} left)`);

// Not enough MP: Fire can't be picked
await menuFor(knight);
await T.key("Digit3");
giveTurn(mage);
await menuFor(mage);
mage.mp = 3;
await T.key("Digit2");
T.assert(game.phase === "menu", "with 3 MP the Mage can't pick Fire (7 MP)");

// A long name stays beside its bar, a long action in its button
const drawn = [], put = ctx.fillText, fits = (word) => drawn.filter((d) => d.s.includes(word));
mage.name = "Firefly Squire of the Deep Wood"; ACTIONS[mage.acts[0]].name = "Lantern Flash of the Old Gate";
ctx.fillText = function (s, x, y, room) { drawn.push({ s, x, end: x + Math.min(this.measureText(s).width, room ?? 1e9) }); return put.call(this, s, x, y, room); };
await T.frames(2);
delete ctx.fillText;
T.assert(fits("Firefly").length && fits("Firefly").every((d) => d.x > 90 || d.end <= 104), "a long name stays beside its bar: " + JSON.stringify(fits("Firefly")));
T.assert(fits("Lantern").length && fits("Lantern").every((d) => { const b = buttons().find((q) => d.x > q.x && d.x < q.x + q.w); return b && d.end <= b.x + b.w - 12; }), "a long action stays in its button: " + JSON.stringify(fits("Lantern")));

// Winning: the last enemy down; the next battle is harder
blob.hp = 1;
await T.key("Digit1"); await T.key("Digit1");
await fast(() => game.state === "won", "felling the last enemy wins the battle");
T.assert(game.wins === 1 && game.best >= 1, "a won battle counts, and the best is kept");
await T.wait(450);
await T.key("Space");
await T.until(() => game.state === "playing" && game.round === 1, 1000, "Space goes on to battle 2");
const healed = game.heroes.every((h) => h.hp >= h.max >> 1 && h.mp === h.maxMp); // as it starts, before anyone acts
await T.key("KeyP");
T.assert(game.state === "paused", "P pauses");
const left = game.wait;
await T.wait(200);
T.assert(game.wait === left, "nothing moves while paused");
const [e1, e2] = game.enemies;
T.assert(game.enemies.length === 2 && e1.max > 60 && e2.name === "Wisp" && game.actor === e2, "battle 2 has two stronger enemies, and the fast Wisp acts first");
T.assert(healed, "between battles the party heals to half at least, its MP full");
await T.key("KeyP");
T.assert(game.state === "playing", "P goes on");

// Losing: every hero down is game over; then Space starts again
for (const h of game.heroes) h.hp = 1;
for (let i = 0; i < 60 && game.state === "playing"; i++) {
  if (game.phase === "menu") await T.key("Digit" + game.actor.acts.length); // each hero defends; it doesn't save them
  else { game.wait = Math.min(game.wait, 0.02); await T.frames(1); }
}
T.assert(game.state === "over" && game.heroes.every((h) => h.hp === 0), "when every hero is down, the game is over");
await T.wait(450);
await T.key("Space");
await T.until(() => game.state === "playing" && game.round === 0 && game.wins === 0, 1000, "Space starts again from the first battle");
Math.random = random;
return `turn order by speed, attack by keys with X back, heal by arrows and Enter, shield by taps that took a hit, fire and its burn, defend halved a hit, MP enforced, battle won, battle 2 stronger, paused, game over, started again`;
