// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const COLS = 32, ROWS = 16;
T.assert(window.game && game.state === "title", "it opens on its title screen");
await T.key("Space");
// (Food may lie right before it, and be eaten by the time this looks.)
await T.until(() => game.state === "playing" && game.snake.length === 4 + game.score && game.dir === "right", 1000, "Space starts it, four long, going right");
const head = () => game.snake[0];
const away = () => { game.food = { x: COLS - 1, y: 0 }; }; // food out of the snake's way
away();

const h0 = { ...head() };
await T.until(() => head().x === h0.x + 1 && head().y === h0.y, 1000, "it moves one cell at a time");
await T.key("ArrowDown");
const y1 = head().y;
await T.until(() => head().y === y1 + 1, 1000, "the down arrow turns it down");
await T.key("ArrowUp");
const y2 = head().y;
await T.until(() => head().y >= y2 + 2, 1500, "it keeps going down");
T.assert(game.dir === "down", "turning straight back onto itself is ignored");

// Two quick turns between moves are both kept, in order
T.down("KeyD"); T.up("KeyD"); T.down("KeyW"); T.up("KeyW");
T.assert(game.turns.join() === "right,up", "two quick turns wait their turn");
const h1 = { ...head() };
await T.until(() => game.dir === "up" && head().y < h1.y, 1500, "it goes right, then up");
T.assert(head().x === h1.x + 1, "one cell right before going up");

// Eating grows it, scores and speeds it up; new food never lands on it
const len0 = game.snake.length, score0 = game.score, tick0 = game.tick;
const [dx, dy] = { up: [0, -1], down: [0, 1], left: [-1, 0], right: [1, 0] }[game.dir];
game.food = { x: head().x + dx, y: head().y + dy };
await T.until(() => game.score === score0 + 1, 1000, "eating scores a point");
T.assert(game.snake.length === len0 + 1 && game.tick < tick0, "eating makes it one longer and faster");
T.assert(game.food && !game.snake.some((s) => s.x === game.food.x && s.y === game.food.y), "the new food is on a free cell");
away();

// A swipe turns it
game.turns = [];
const [cx, cy] = T.at(0.5, 0.6);
const cv = document.querySelector("canvas");
const pe = (type, x, y) => cv.dispatchEvent(new PointerEvent(type, { clientX: x, clientY: y, bubbles: true, pointerId: 1, pointerType: "touch", isPrimary: true }));
pe("pointerdown", cx, cy); pe("pointermove", cx - 30, cy); pe("pointermove", cx - 70, cy); pe("pointerup", cx - 70, cy);
await T.until(() => game.dir === "left", 1000, "a swipe left turns it left");

// Pause
await T.key("KeyP");
T.assert(game.state === "paused", "P pauses");
const hp = { ...head() };
await T.wait(300);
T.assert(head().x === hp.x && head().y === hp.y, "nothing moves while paused");
await T.key("KeyP");
T.assert(game.state === "playing", "P goes on");

// A wall ends it; the best is kept
Object.assign(game, { snake: [{ x: COLS - 1, y: 5 }, { x: COLS - 2, y: 5 }, { x: COLS - 3, y: 5 }], dir: "right", turns: [] });
await T.until(() => game.state === "over", 1000, "running into a wall ends it");
T.assert(game.best >= 1, "the best score is kept");

// Again; running into itself ends it too
await T.wait(450);
await T.key("Space");
await T.until(() => game.state === "playing" && game.snake.length === 4 + game.score && game.score < 3, 1000, "Space plays again from the start");
away();
Object.assign(game, { snake: [{ x: 10, y: 5 }, { x: 11, y: 5 }, { x: 11, y: 6 }, { x: 10, y: 6 }, { x: 9, y: 6 }, { x: 9, y: 5 }], dir: "down", turns: [] });
await T.until(() => game.state === "over", 1000, "running into itself ends it");

// With wrapping on, leaving one side comes in at the other
await T.wait(450);
await T.key("Space");
await T.until(() => game.state === "playing", 1000, "Space plays again");
away();
game.wrap = true;
Object.assign(game, { snake: [{ x: COLS - 1, y: 8 }, { x: COLS - 2, y: 8 }, { x: COLS - 3, y: 8 }], dir: "right", turns: [] });
await T.until(() => head().x === 0, 1000, "with wrapping, it comes in on the left");
T.assert(game.state === "playing" && head().y === 8, "and goes on");
return "moved, turned, ignored a turn back, kept two quick turns, ate and grew faster, swiped, paused, hit a wall with best kept, hit itself, wrapped round";
