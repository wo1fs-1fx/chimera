// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
const near = (a, b, d = 0.6) => Math.abs(a - b) <= d, stage = document.querySelector(".parallax"), scene = stage.parallax;
await scene.ready;
const boxes = (s = scene) => s.layers.map((l) => l.node.getBoundingClientRect()), name = (l) => l.src.split("/").pop().split(".")[0];
T.assert(scene.layers.map(name).join() === "sky,far,boat,houses,pier" && scene.layers.every((l, i) => +l.node.style.zIndex === i * 10), "five layers, from the farthest to the nearest: " + scene.layers.map(name));
T.assert(document.title === "The last boat in" && stage.getAttribute("role") === "img" && stage.getAttribute("aria-label") === document.title, "it says what it is");
T.assert(document.documentElement.scrollWidth <= innerWidth && near(stage.clientHeight, innerHeight), "it fills the window and no more");

// It moves by itself, and runs no code for that: every movement is the browser's own.
T.assert(scene.playing && scene.runs.length >= 12 && scene.runs.every((a) => a.playState === "running"), "it plays: " + scene.runs.length);
const real = globalThis.requestAnimationFrame; let asked = 0;
globalThis.requestAnimationFrame = (f) => { asked++; return real(f); };
const began = boxes().map((b) => b.left); await T.wait(700);
globalThis.requestAnimationFrame = real;
T.assert(asked === 0, "no code for each picture: " + asked);
T.assert(boxes().some((b, i) => Math.abs(b.left - began[i]) > 0.5), "the camera moves");

// Held, it stands; the near layers have gone further than the far ones; every moment covers the window.
scene.pause(); scene.at(0); const first = boxes();
T.assert(!scene.playing && scene.runs.every((a) => a.playState === "paused"), "held, it stands still");
const gone = [0, 0, 0, 0, 0], edges = [];
for (let s = 0; s < scene.loop; s += 1.5) {
  scene.at(s);
  boxes().forEach((b, i) => {
    gone[i] = Math.max(gone[i], Math.abs(b.left + b.width / 2 - first[i].left - first[i].width / 2));
    if (name(scene.layers[i]) !== "boat" && (b.left > 0.5 || b.right < innerWidth - 0.5 || b.bottom < innerHeight - 0.5)) edges.push(`${name(scene.layers[i])} at ${s}`);
    if (!i && b.top > 0.5) edges.push("the sky's top at " + s);
  });
}
T.assert(!edges.length, "no edge is ever seen: " + edges.join(", "));
T.assert(gone.every((g, i) => !i || g > gone[i - 1] * 1.2) && gone[4] > 60 && gone[0] < 12, "the nearer, the further it goes: " + gone.map((g) => g.toFixed(0)));

// The loop has no jump: every movement ends where it began, and the whole of it takes a whole number of rounds.
for (const a of scene.runs) {
  const { duration } = a.effect.getTiming(), rounds = scene.loop * 1000 / duration;
  T.assert(near(rounds, Math.round(rounds), 1e-6), `a movement of ${duration} ms doesn't fit into the loop`);
}
const look = () => scene.layers.map((l) => [l.node, l.inner, ...l.glows].map((e) => getComputedStyle(e).transform + getComputedStyle(e).opacity).join()).join();
scene.at(0.001); const start = boxes(); scene.at(scene.loop - 0.001); const end = boxes();
T.assert(start.every((b, i) => near(b.left, end[i].left, 0.1) && near(b.top, end[i].top, 0.1) && near(b.width, end[i].width, 0.1)), "its last moment is its first one");
scene.at(5); const then = look(); scene.at(30); scene.at(5 + scene.loop);
T.assert(look() === then, "a loop later it looks the same");

// The boat stands where it's seen, its foot out of sight behind what's before it; the lamps lie on their layers and flicker.
scene.at(0); const boat = boxes()[2], lamp = scene.layers[1].glows[0].getBoundingClientRect(), far = boxes()[1];
T.assert(boat.left > 0 && boat.right < innerWidth && near(boat.height, 0.3 * innerHeight, 12), "the boat is whole in the window");
T.assert(near(lamp.left + lamp.width / 2, far.left + 0.54 * far.width, 2) && near(lamp.top + lamp.height / 2, far.top + 0.06 * far.height, 2), "the lighthouse's light is where it's painted");
const bright = new Set(); for (let s = 0; s < 8; s += 0.4) { scene.at(s); bright.add(getComputedStyle(scene.layers[3].glows[0]).opacity); }
T.assert(bright.size > 5, "a lamp flickers");

// Space or a click lets it go on, and holds it.
await T.key("Space"); T.assert(scene.playing, "Space lets it go on");
await T.tap(innerWidth / 2, innerHeight / 2); T.assert(!scene.playing, "a click holds it");

// Lists that are written another way still make a scene. Each is made in a small place of its own.
const S = "assets/sky.jpg", F = "assets/far.png", H = "assets/houses.png", P = "assets/pier.png", B = "assets/boat.png";
const made = async (o, w = 480, h = 300) => { const into = document.createElement("div"); into.style.cssText = `position:fixed;left:0;top:0;width:${w}px;height:${h}px`; document.body.append(into); const s = Parallax(Array.isArray(o) ? { layers: o, into } : { ...o, into }); await s.ready; s.pause(); s.at(0); s.gone = () => into.remove(); return s; };
const order = (s) => s.layers.map(name).join();
for (const [what, layers, want] of [
  ["only their paths", [S, F, H, P], "sky,far,houses,pier"],
  ["numbers as they come, in any order", [{ src: P, depth: 9 }, { src: S, depth: 0 }, { src: H, depth: 5 }, { src: F, depth: 2 }], "sky,far,houses,pier"],
  ["depth as the distance", [{ src: S, depth: 100 }, { src: F, depth: 60 }, { src: H, depth: 20 }, { src: P, depth: 5 }], "sky,far,houses,pier"],
  ["words for the numbers", [{ image: S, z: "0%" }, { image: H, z: "60%" }, { image: P, z: "100%" }], "sky,houses,pier"],
  ["one without a depth", [{ src: S, depth: 0 }, { src: F }, { src: P, depth: 1 }], "sky,far,pier"],
  ["all at one depth", [{ src: S, depth: 1 }, { src: F, depth: 1 }, { src: P, depth: 1 }], "sky,far,pier"],
  ["by their names", { sky: S, far: F, near: { src: P } }, "sky,far,pier"],
  ["the sky last", [{ src: F, depth: 0.2 }, { src: P, depth: 1 }, { src: S, depth: 0.5 }], "sky,far,pier"],
]) {
  const s = await made({ layers }), deep = s.layers.map((l) => l.deep);
  T.assert(order(s) === want && deep.every((d, i) => d >= 0 && d <= 1 && (!i || d > deep[i - 1])), `${what}: ${order(s)} at ${deep}`);
  T.assert(boxes(s).every((b) => b.left < 0.5 && b.right > 479.5 && b.bottom > 299.5), what + ": they cover it");
  s.gone();
}
// Only the sky's own name is the sky's. A skyline or a back street is land, and lies as the same picture does under any other name.
const lies = async (as, more = {}) => { const s = await made({ layers: [S, { src: F + "#/" + as, ...more }, P] }), b = boxes(s), l = s.layers[1]; s.gone(); return [name(l), l.sky, ...[b[1].left, b[1].top, b[1].width, b[1].height].map(Math.round)].slice(1).join(); };
for (const more of [{}, { top: 0.5, edge: "8888aaaa8888aaaa8888aaaa" }]) {
  const hills = await lies("hills.png", more);
  for (const as of ["skyline.png", "city-skyline.png", "back-street.png", "background-hills.png", ...more.edge ? ["hills-background.png"] : []]) T.assert(await lies(as, more) === hills, `${as} is taken for the sky: ${await lies(as, more)}, not ${hills}`);
}
for (const as of ["night-sky.jpg", "sky-2.jpg", "backdrop.png"]) { const s = await made([F, P, S + "#/" + as]); T.assert(s.layers[0].sky && name(s.layers[0]) === as.split(".")[0], as + " is the sky, though it stands last: " + order(s)); s.gone(); }
const low = await made({ layers: [{ src: S, depth: 0, top: 0 }, { src: P, depth: 1, top: 0.7 }] }); T.assert(low.layers[0].sky && boxes(low)[0].top < 0.5, "a sky that's said to begin at the top is still the sky"); low.gone();
const warn = console.error; console.error = () => {};
const asked0 = performance.now(), lacks = await made([S, "data:image/png;base64,bm90aGluZw==", H]); // a picture that can't be read
console.error = warn;
T.assert(order(lacks) === "sky,houses" && performance.now() - asked0 < 5000, "one that didn't come is left out: " + order(lacks)); lacks.gone();
const none = await made({}); T.assert(none.layers.length === 0 && none.stage.clientHeight === 300, "with none there's still an evening sky"); none.gone();

// Weather, however it's said, and none when it isn't.
const sheets = (s) => [...s.stage.children].filter((e) => !e.className).length;
const dry = await made({ layers: [S, F, P] }), bare = sheets(dry); dry.gone();
for (const o of [{ rain: 0.5 }, { rain: "heavy" }, { rain: true }, { weather: "rain" }, { weather: ["rain"] }, { weather: { rain: 0.4 } }, { weather: { storm: "50%" } }, { snow: 40 }, { effects: [{ type: "snow", amount: 0.3 }] }, { dust: 0.4 }, { embers: 0.4 }, { fireflies: 1 }]) {
  const s = await made({ layers: [S, F, P], ...o }); T.assert(sheets(s) === bare + 3, `${JSON.stringify(o)} hangs three sheets between the layers: ${sheets(s) - bare}`); s.gone();
}
for (const o of [{ rain: 0 }, { rain: false }, { rain: "none" }, { weather: "clear" }]) { const s = await made({ layers: [S, F, P], ...o }); T.assert(sheets(s) === bare, JSON.stringify(o) + ": none"); s.gone(); }

// The wind takes all of them to one side: 1 is to the right.
for (const kind of ["rain", "snow", "mist", "dust", "embers", "fireflies"]) for (const wind of [0.6, 0.3, -0.6]) {
  const s = await made({ layers: [S, F, H, P], [kind]: 0.5, wind }), hangs = [...s.stage.children].filter((e) => !e.className && getComputedStyle(e).transform !== "none");
  const at = (t) => { s.at(t); return hangs.map((e) => new DOMMatrix(getComputedStyle(e).transform).e); }, on = (t) => { const a = at(t), b = at(t + 0.03); return b.map((x, i) => x - a[i]); };
  const one = on(10), two = on(10.3), goes = one.map((d, i) => Math.abs(d) < Math.abs(two[i]) ? d : two[i]); // where a sheet begins anew it leaps back
  T.assert(goes.length > 2 && goes.every((d) => d * wind > 0), `with the wind at ${wind} the ${kind} goes ${goes.map((d) => d.toFixed(1))} to the right`); s.gone();
}

// A thing: where it's put, and how it moves.
const put = await made({ layers: [{ src: S, depth: 0 }, { src: B, depth: 0.5, x: 0.25, foot: 0.5, height: 0.2 }, { src: P, depth: 1 }], camera: 0 }), it = boxes(put)[1];
T.assert(near(it.left + it.width / 2, 120, 2) && near(it.bottom, 150, 2) && near(it.height, 60, 2), `it stands where it's put: ${it.left + it.width / 2}, ${it.bottom}, ${it.height}`); put.gone();
const gap = "0".repeat(4) + "z".repeat(6) + "0".repeat(14), hides = await made({ layers: [{ src: S, depth: 0 }, { src: B, depth: 0.5, height: 0.3, thing: true }, { src: H, depth: 1, top: 0.3, edge: gap }], camera: 0 }), seen = boxes(hides);
T.assert(seen[1].left + seen[1].width / 2 > seen[2].left + seen[2].width * 4 / 24 && seen[1].left + seen[1].width / 2 < seen[2].left + seen[2].width * 10 / 24, `it stands where the houses leave a gap: ${seen[1].left} in ${seen[2].left}`); hides.gone();
// Behind houses that are higher than the shore behind it, it stays down there, though less of it is seen. Only what floats goes up.
// Where it would hardly show down there it comes up as well.
for (const [moves, top, up] of [["bob", 0.5, false], ["float", 0.5, true], ["bob", 0.35, true]]) {
  const level = "0".repeat(24), s = await made({ layers: [{ src: S, depth: 0 }, { src: F, depth: 0.2, top: 0.6, edge: level }, { src: B, depth: 0.5, height: 0.3, thing: true, moves }, { src: H, depth: 1, top, edge: level }], camera: 0 }), [, shore, on, houses] = boxes(s);
  T.assert(on.bottom < shore.top === up && on.top < houses.top - 0.3 * on.height, `with ${moves} its foot is at ${on.bottom}, the shore begins at ${shore.top} and the houses at ${houses.top}`); s.gone();
}
const crosses = await made({ layers: [{ src: S, depth: 0 }, { src: B, depth: 0.5, height: 0.2, thing: true, moves: "drift" }, { src: P, depth: 1 }] }), ways = [];
const where = () => crosses.layers[1].inner.getBoundingClientRect();
for (let s = 0; s < crosses.loop; s += 0.5) { crosses.at(s); ways.push([where().left, where().right]); }
const jumps = ways.filter(([a], i) => i && Math.abs(a - ways[i - 1][0]) > 60);
T.assert(ways.some(([a, b]) => a > 100 && b < 400) && jumps.length === 1 && (jumps[0][1] <= 0 || jumps[0][0] >= 480), "it crosses the picture, and begins anew out of sight: " + jumps); crosses.gone();

// It stands still while it isn't seen, and follows its place when that changes.
const off = await made([S, F, P]); off.play(); await T.until(() => off.playing, 3000, "it plays");
off.stage.parentNode.style.top = "4000px"; await T.until(() => !off.playing, 3000, "it plays on where nobody sees it");
off.stage.parentNode.style.top = "0"; await T.until(() => off.playing, 3000, "it doesn't go on once it's seen again");
await T.wait(900); const t0 = off.time, c0 = performance.now(), high = off.layers[2].box.high; off.stage.parentNode.style.height = "420px"; await T.until(() => off.layers[2].box.high !== high, 3000, "it doesn't follow its place");
T.assert(near(off.time - t0, (performance.now() - c0) / 1000, 0.1), `it goes on from where it was: ${off.time - t0} s in ${performance.now() - c0} ms`);
off.pause(); off.at(12); off.stage.parentNode.style.width = "300px"; off.stage.parentNode.style.height = "620px";
await T.until(() => boxes(off)[2].bottom > 619, 3000, "it doesn't follow its place");
T.assert(near(off.time, 12, 0.01) && boxes(off).every((b) => b.left < 0.5 && b.right > 299.5), "upright as well, and at the same moment"); off.gone();

// Where less movement is asked for it stands still from the first.
const asks = globalThis.matchMedia; globalThis.matchMedia = (q) => (/reduced-motion/.test(q) ? { matches: true, addEventListener() {} } : asks(q));
const calm = Parallax({ layers: [S, F, P], rain: 0.5, into: document.body.appendChild(Object.assign(document.createElement("div"), { style: "position:fixed;left:0;top:0;width:480px;height:300px" })) });
globalThis.matchMedia = asks; await calm.ready;
T.assert(!calm.playing && calm.runs.length > 3 && calm.runs.every((a) => a.playState === "paused"), "with less movement asked for it stands still"); calm.stage.parentNode.remove();
return "five layers through a whole loop, " + gone.map((g) => g.toFixed(0)).join(", ") + " points of the way each";
