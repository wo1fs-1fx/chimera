// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
await T.until(() => window.game && game.state === "title", 5000, "it opens on its title screen");
T.assert(window.DUO === DUO, "a page that asks for window.DUO finds it");

// Where the game and the thumbs go on each of the iPhone Duo's screens, and on a computer.
const within = (r, w, h) => r.w > 0 && r.h > 0 && r.x >= 0 && r.y >= 0 && r.x + r.w <= w && r.y + r.h <= h;
const apart = (a, b) => a.x + a.w <= b.x || b.x + b.w <= a.x || a.y + a.h <= b.y || b.y + b.h <= a.y;
for (const [name, w, h, mode] of [["the outer screen", 382, 580, "cover"], ["the outer screen on its side", 594, 368, "cover"],
  ["the inner screen", 669, 867, "big"], ["the inner screen on its side", 951, 585, "big"], ["the inner screen beside another app", 385, 571, "cover"]]) {
  const l = duoLayout(w, h, { touch: true });
  T.assert(l.mode === mode, `${name} (${w}×${h}) is ${mode}, not ${l.mode}`);
  T.assert(within(l.game, w, h) && l.pads.length === 2 && l.pads.every((p) => within(p, w, h)), `${name}: the game and both thumb pads are on the screen`);
  if (mode === "big") T.assert(l.pads.every((p) => apart(p, l.game)), `${name}: the pads sit beside the game, not on it`);
  T.assert(l.game.w * l.game.h >= w * h * 0.45, `${name}: the game keeps most of the screen`);
}
const desk = duoLayout(1280, 800, {});
T.assert(desk.mode === "desk" && desk.game.w === 1280 && !desk.pads.length, "a computer gives the game the whole window");
const book = duoLayout(669, 867, { touch: true, segments: [{ x: 0, y: 0, width: 334, height: 867 }, { x: 335, y: 0, width: 334, height: 867 }] });
T.assert(book.mode === "book" && book.game.w === 334 && book.panel && book.panel.x === 335, "folded like a book: the game on one half, the panel on the other");
const laptop = duoLayout(951, 585, { touch: true, segments: [{ x: 0, y: 0, width: 951, height: 292 }, { x: 0, y: 293, width: 951, height: 292 }] });
T.assert(laptop.mode === "table" && laptop.game.h === 292 && laptop.pads.every((p) => p.y >= 293), "folded like a laptop: the game on top, the thumbs below");
T.assert(duoLayout(951, 585, { touch: true, posture: "folded" }).mode === "table" && duoLayout(669, 867, { touch: true, posture: "folded" }).mode === "book", "the posture alone splits it at the fold");
const notch = duoLayout(382, 580, { touch: true, safe: { t: 47, r: 0, b: 34, l: 0 } });
T.assert(notch.game.y === 47 && notch.game.h === 580 - 81, "the notch and the home bar are kept clear");

// Keys on a computer
await T.key("Enter");
T.assert(game.state === "playing", "Enter starts it");
game.mines.length = 0;
game.stars.length = 0;
const x0 = game.ship.x;
T.down("KeyD"); await T.wait(400); T.up("KeyD");
T.assert(game.ship.x > x0 + 30, `D steers right (${x0.toFixed(0)} to ${game.ship.x.toFixed(0)})`);
game.stars.push({ x: game.ship.x, y: game.ship.y, r: 9, t: 0 });
await T.frames(3);
T.assert(game.score === 1, "flying through a star collects it");
Object.assign(game.ship, { vx: 0, vy: 0 }); // stopped, so it stays on the mine
game.mines.push({ x: game.ship.x, y: game.ship.y, r: 13, vx: 0, vy: 0 });
await T.until(() => game.lives === 2, 2500, "a mine costs a ship");
game.mines.length = 0;

// Thumbs: the left pad steers, Boost boosts
let l = game.duo.set({ touch: true });
const stage = () => document.querySelector("#stage").getBoundingClientRect();
T.assert(l.mode === "big" && Math.round(stage().left) === l.game.x, "with a touch screen the game sits between the thumb pads");
const touch = (type, x, y, id) => (document.elementFromPoint(x, y) || document.body).dispatchEvent(new PointerEvent(type,
  { pointerId: id, pointerType: "touch", isPrimary: id === 7, clientX: x, clientY: y, bubbles: true, cancelable: true }));
const pad = l.pads.find((p) => p.side === "left"), cx = pad.x + pad.w / 2, cy = pad.y + pad.h / 2;
const sx = game.ship.x;
touch("pointerdown", cx, cy, 7); touch("pointermove", cx + 50, cy, 7);
await T.wait(400);
T.assert(game.ship.x > sx + 20, `a thumb on the left pad steers (${sx.toFixed(0)} to ${game.ship.x.toFixed(0)})`);
touch("pointerup", cx + 50, cy, 7);
T.assert(!game.duo.stick("left").on, "lifting the thumb lets go of the stick");
const b = game.duo.buttons.find((q) => q.id === "boost").at;
touch("pointerdown", b.x, b.y, 8); await T.frames(2); touch("pointerup", b.x, b.y, 8);
T.assert(game.boost > 0, "the Boost button boosts");

// The fold: the book's second half shows the score; Split puts the game on top
l = game.duo.set({ segments: [{ x: 0, y: 0, width: 640, height: 800 }, { x: 640, y: 0, width: 640, height: 800 }] });
await T.frames(3);
const panel = document.querySelector("#panel");
T.assert(l.mode === "book" && !panel.hidden && Math.round(panel.getBoundingClientRect().left) === 640, "folded like a book, the right half is the panel");
const px = panel.getContext("2d").getImageData(0, 0, panel.width, panel.height).data;
let lit = 0;
for (let i = 0; i < px.length; i += 16) if (px[i] + px[i + 1] + px[i + 2] > 300) lit++;
T.assert(lit > 50, "and the panel shows the score");
l = game.duo.set({ segments: null, split: true });
T.assert(l.mode === "table" && Math.round(stage().height) === 400, "Split puts the game on the top half");
l = game.duo.set({ split: false, touch: false });
T.assert(l.mode === "desk" && panel.hidden && Math.round(stage().width) === 1280, "back to the whole window");

// Losing, then winning
game.lives = 1;
Object.assign(game.ship, { vx: 0, vy: 0 }); // stopped, so it stays on the mine
game.mines.push({ x: game.ship.x, y: game.ship.y, r: 13, vx: 0, vy: 0 });
await T.until(() => game.state === "lost", 3000, "the last ship lost ends it");
await T.wait(900);
await T.key("Enter");
T.assert(game.state === "playing" && game.lives === 3 && game.score === 0, "Enter plays again");
for (let i = 0; i < 8 && game.state === "playing"; i++) {
  game.mines.length = 0;
  game.got = game.levels[game.level - 1].stars - 1;
  game.stars.push({ x: game.ship.x, y: game.ship.y, r: 9, t: 0 });
  await T.frames(3);
}
T.assert(game.state === "won", `collecting every level's stars wins (${game.state})`);
await T.wait(900);
await T.key("Enter");
T.assert(game.state === "playing", "and Enter plays again");
