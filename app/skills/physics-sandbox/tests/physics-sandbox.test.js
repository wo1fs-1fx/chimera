// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
await T.until(() => window.sim && window.Matter, 20000, "Matter.js came from jsDelivr and the sandbox started");
const random = Math.random;
Math.random = () => 0.5; // the same sizes, sides and colours every run
const { Composite } = Matter, $ = (s) => document.querySelector(s), world = sim.engine.world, canvas = $("canvas");
const statics = () => Composite.allBodies(world).filter((b) => b.isStatic);
const at = (x, y) => T.at(x / 1200, y / 680); // a point in the world, on the screen
const press = (type, [x, y]) => (type === "pointerdown" ? canvas : window).dispatchEvent(new PointerEvent(type, { clientX: x, clientY: y, bubbles: true, pointerId: 1, isPrimary: true, buttons: 1 }));
const slide = (id, v) => { const el = $("#" + id); el.value = v; el.dispatchEvent(new Event("input", { bubbles: true })); };

T.assert(Matter.version === "0.20.0", "Matter.js is the pinned 0.20.0");
T.assert(sim.current === "sandbox" && sim.shapes().length === 6, "it opens on the sandbox with six shapes");
const box0 = canvas.getBoundingClientRect();
T.assert(box0.width > 1000 && box0.right <= innerWidth + 1 && box0.bottom <= innerHeight + 1 && Math.abs(box0.width / box0.height - 1200 / 680) < 0.02, "the canvas fits the window in the world's shape");
T.assert(document.querySelectorAll("[data-mode]").length === 4 && document.querySelectorAll("[data-tool]").length === 3, "the bar has the four modes and three shapes");

// P pauses: nothing moves. The rest of the test steps the world itself (sim.step).
await T.key("KeyP");
const ys = sim.shapes().map((b) => b.position.y);
await T.wait(250);
T.assert(sim.shapes().every((b, i) => b.position.y === ys[i]) && $("#pause").getAttribute("aria-pressed") === "true", "P pauses: nothing moves");

// Clear, then the tools: 2 picks the box, a click drops one there, and it falls to the floor.
await T.key("KeyC");
T.assert(sim.shapes().length === 0, "C clears the shapes");
await T.key("Digit2");
T.assert($('[data-tool="box"]').getAttribute("aria-pressed") === "true", "2 picks the box");
await T.tap(...at(600, 100));
let s = sim.shapes();
T.assert(s.length === 1 && s[0].vertices.length === 4 && Math.hypot(s[0].position.x - 600, s[0].position.y - 100) < 2, "a click drops a box where it's pressed");
sim.step(3000);
T.assert(s[0].position.y > 620 && s[0].position.y < 680, "it falls and lands on the floor: " + Math.round(s[0].position.y));
await T.key("Digit3");
await T.tap(...at(300, 100));
await T.key("Digit1");
await T.tap(...at(900, 100));
s = sim.shapes();
T.assert(s.length === 3 && !s[1].circleRadius && s[1].vertices.length === 5 && s[2].circleRadius > 0, "3 drops a polygon, 1 a circle");

// The sliders: gravity, bounce and friction.
slide("gravity", 0);
const floater = sim.add("circle", 1000, 200, 20);
sim.step(1000);
T.assert(sim.engine.gravity.y === 0 && Math.abs(floater.position.y - 200) < 1, "with gravity at 0 a circle floats");
slide("gravity", 1);
const rebound = (v) => { // how high a ball dropped on the floor comes back up
  slide("bounce", v);
  sim.clear();
  const b = sim.add("circle", 1000, 300, 20);
  let up = false, top = 1e9;
  for (let i = 0; i < 150; i++) { sim.step(1000 / 60); if (b.velocity.y < -0.5) up = true; if (up) top = Math.min(top, b.position.y); }
  return up ? 660 - top : 0;
};
const high = rebound(0.9), low = rebound(0);
T.assert(high > 150 && low < 15, `the bounce slider: a ball comes back up ${Math.round(high)} at 0.9 and ${Math.round(low)} at 0`);
slide("bounce", 0.3);
slide("friction", 0.6);
T.assert(sim.shapes().every((b) => b.friction === 0.6 && b.restitution === 0.3), "friction and bounce reach every shape");
slide("friction", 0.1);

// Dragging: press on a shape and move, and it follows on a spring; let go and it drops.
sim.clear();
const box = sim.add("box", 400, 600, 20);
sim.step(1000);
press("pointerdown", at(box.position.x, box.position.y));
T.assert(world.constraints.length === 1, "pressing on a shape takes hold of it");
T.move(...at(700, 300));
sim.step(1500);
T.assert(Math.hypot(box.position.x - 700, box.position.y - 300) < 60, `moving the pointer drags it there (${Math.round(box.position.x)}, ${Math.round(box.position.y)})`);
press("pointerup", at(700, 300));
sim.step(1500);
T.assert(world.constraints.length === 0 && box.position.y > 620, "letting go drops it");

// Plinko: pegs and slots; a ball from the top falls through and scores its slot, then goes.
await T.click('[data-mode="plinko"]');
T.assert(sim.current === "plinko" && statics().length > 120 && sim.shapes().length === 0, "Plinko: pegs and slots, and a fresh board");
await T.tap(...at(620, 300));
T.assert(sim.stats.balls === 1 && sim.shapes()[0].position.y < 60, "a click drops a ball from the top");
for (let i = 0; i < 60 && !sim.stats.score; i++) sim.step(250);
const scoredSlot = sim.stats.score;
T.assert([10, 50, 100, 250, 1000].includes(scoredSlot), "it falls through the pegs and scores its slot: " + scoredSlot);
sim.step(1000);
T.assert(sim.shapes().length === 0, "and goes once it has scored");
await T.key("Space");
T.assert(sim.stats.balls === 2, "Space drops a ball too");

// The slingshot: the stack stands; pull the ball back and let go; blocks knocked down are counted.
await T.click('[data-mode="slingshot"]');
T.assert(sim.current === "slingshot" && sim.blocks.length === 10, "ten blocks stacked");
sim.step(3000);
T.assert(sim.stats.down === 0, "the stack stands by itself");
const sl = sim.sling, ball = [210 - Math.cos(sl.a) * sl.len, 470 + Math.sin(sl.a) * sl.len];
press("pointerdown", at(...ball));
T.assert(sl.held, "pressing on the loaded ball takes the sling");
T.move(...at(70, 500));
T.assert(sl.len === 140 && sl.a > 0.15 && sl.a < 0.3, "pulling back aims it");
press("pointerup", at(70, 500));
const shot = sim.shapes()[0];
T.assert(sim.stats.shots === 1 && !sl.ready && shot && shot.velocity.x > 20, "letting go shoots the ball to the right");
sim.step(5000);
T.assert(sim.stats.down >= 2 && sl.ready, `it knocks blocks down (${sim.stats.down} of 10), and the sling loads again`);
await T.key("Space");
T.assert(sim.stats.shots === 2, "Space shoots as it's aimed");

// The marble run: Space releases a marble, which runs down the ramps into the goal.
await T.click('[data-mode="marble"]');
await T.key("Space");
T.assert(sim.stats.marbles === 1, "Space releases a marble");
let secs = 0;
for (; secs < 40 && !sim.stats.goals; secs += 0.5) sim.step(500);
T.assert(sim.stats.goals === 1, "it runs down the ramps into the goal");

// Walls keep everything in; P goes on.
T.assert(Composite.allBodies(world).every((b) => b.isStatic || (b.position.x > 0 && b.position.x < 1200 && b.position.y < 680)), "the walls keep every shape in the world");
await T.key("KeyP");
T.assert($("#pause").getAttribute("aria-pressed") === "false", "P goes on");
Math.random = random;
return `Matter 0.20.0; paused; cleared; box, polygon and circle dropped by click; gravity 0 floats; bounce ${Math.round(high)} vs ${Math.round(low)}; friction set; dragged and let go; plinko scored ${scoredSlot}; slingshot pulled and let go; marble in the goal in ${secs} s; walls held`;
