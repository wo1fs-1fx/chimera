// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
T.assert(window.game && game.state === "title", "it opens on its title screen");
await T.key("Space");
await T.until(() => game.state === "playing", 1000, "Space starts the game");
game.spawnIn = 1e9; // nothing falls during the test

const x0 = game.player.x;
T.down("ArrowRight"); await T.wait(300); T.up("ArrowRight");
T.assert(game.player.x > x0 + 40, "ArrowRight moves the player right");
const y0 = game.player.y;
T.down("KeyW"); await T.wait(300); T.up("KeyW");
T.assert(game.player.y < y0 - 40, "W moves the player up");

await T.key("KeyP");
T.assert(game.state === "paused", "P pauses");
const t0 = game.time;
await T.wait(200);
T.assert(game.time === t0, "nothing moves while it's paused");
await T.key("KeyP");
T.assert(game.state === "playing", "P goes on");

game.stars.push({ x: game.player.x, y: game.player.y, w: 26, h: 26, vy: 0, a: 0 });
await T.frames(3);
T.assert(game.score >= 50 && game.stars.length === 0, "catching a star scores 50");

game.score = 1234;
game.over();
T.assert(game.state === "over" && game.best >= 1234, "losing ends the game and keeps the best score");
await T.wait(500);
await T.key("Space");
await T.until(() => game.state === "playing", 1000, "Space plays again");
game.spawnIn = 1e9;
T.assert(game.score < 5 && game.hazards.length === 0, "a new game starts from nothing");

const before = game.player.x;
const [lx, ly] = T.at(0.05, 0.5);
await T.tap(lx, ly, 400);
T.assert(game.player.x < before - 40, "holding the mouse or a finger to the left moves the player there");
return "title, play, moved right and up, paused and went on, caught a star, game over with best " + game.best + ", played again, moved by pointer";
