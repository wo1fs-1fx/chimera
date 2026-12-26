// Run by page_wedged_test.go with Node: when page_wedged.js says that a camera stands in something, in scenes made of as
// little of three.js as it looks at.
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const js = fs.readFileSync(path.join(__dirname, "..", "page_wedged.js"), "utf8");
let fails = 0, checks = 0;
const same = (a, b, what) => { checks++; if (JSON.stringify(a) !== JSON.stringify(b)) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(a)}, want ${JSON.stringify(b)}`); } };

const T = (x, y, z, sx = 1, sy = 1, sz = 1) => [sx, 0, 0, 0, 0, sy, 0, 0, 0, 0, sz, 0, x, y, z, 1];
class Obj {
  constructor(o) { Object.assign(this, { visible: true, children: [], parent: null, name: "", type: "Object3D", matrixWorld: { elements: T(0, 0, 0) } }, o); }
  add(...l) { for (const c of l) { c.parent = this; this.children.push(c); } return this; }
}
const attr = (a) => ({ count: a.length / 3, getX: (i) => a[i * 3], getY: (i) => a[i * 3 + 1], getZ: (i) => a[i * 3 + 2] });
const geo = (pos, idx, type = "BufferGeometry") => ({ type, attributes: { position: attr(pos) }, index: idx ? { count: idx.length, getX: (i) => idx[i] } : null });
const box = (w, h, d) => { const p = []; for (const x of [-w / 2, w / 2]) for (const y of [-h / 2, h / 2]) for (const z of [-d / 2, d / 2]) p.push(x, y, z); return geo(p, [0, 1, 3, 0, 3, 2, 4, 6, 7, 4, 7, 5, 0, 4, 5, 0, 5, 1, 2, 3, 7, 2, 7, 6, 0, 2, 6, 0, 6, 4, 1, 5, 7, 1, 7, 3], "BoxGeometry"); }; // about its middle, its sides looking outwards
const sheet = (w) => geo([-w / 2, 0, -w / 2, w / 2, 0, -w / 2, -w / 2, 0, w / 2, w / 2, 0, w / 2], [0, 2, 1, 1, 2, 3], "PlaneGeometry");
const mesh = (name, g, at, material = {}, more = {}) => new Obj({ type: "Mesh", isMesh: true, name, geometry: g, material: { side: 0, opacity: 1, ...material }, matrixWorld: { elements: at }, ...more });
const cam = (at = [0, 1.7, 30], more = {}) => { const f = 1 / Math.tan(Math.PI / 8); return { isPerspectiveCamera: true, near: .1, matrixWorld: { elements: T(...at) }, matrixWorldInverse: { elements: T(-at[0], -at[1], -at[2]) }, projectionMatrix: { elements: [f / 1.6, 0, 0, 0, 0, f, 0, 0, 0, 0, -1, -1, 0, 0, -.2, 0] }, ...more }; };
const front = (z) => mesh("front", box(60, 40, .4), T(0, 2, z));
// A square with houses round it, about 30 away: what's nearer than 1.5 is close.
const square = (...l) => new Obj({ isScene: true, type: "Scene" }).add(mesh("ground", sheet(300), T(0, 0, 0)), ...[-18, -12, -6, 0, 6, 12, 18].map((x) => mesh("house", box(5, 8, 5), T(x, 4, 0))), ...l);
const look = (s, camera = cam()) => { const w = { performance: { now: () => 100 }, Map, Set, Object, String, Math, Number, Array, JSON, Float32Array, Int32Array }; w.window = w; w.__chimeraThree = { seen: new Map([[s, new Map([[camera, { r: {}, n: 9, tris: 100, at: 90 }]])]]) }; vm.createContext(w); return JSON.parse(vm.runInContext(js, w)); };
const who = (r) => (r.things || []).map((x) => x.what), slab = (z, m, more) => mesh("slab", box(8, 6, .4), T(0, 2, z), m, more);

same(look(square()), {}, "a free view");
same(look(square(slab(29.3))), { share: 1, usual: 30.7, eye: [0, 1.7, 30], things: [{ what: "`slab`", size: [8, 6, .4], at: [0, 2, 29.3], away: .5 }] }, "a slab right before the camera");
const boards = (z) => [-.75, -.25, .25, .75].map((x, i) => mesh("board " + i, box(.5, 6, .4), T(x, 2, z)));
same([who(look(square(...boards(28.8)))).length, who(look(square(...boards(28.2))))], [3, []], "a wall of boards: only when it's twenty times nearer than most, and three of them are named");
same([who(look(square(slab(26.5)))), who(look(square(front(23.5)))), who(look(square(front(21))))], [["`slab`"], ["`front`"], []], "one flat side across the picture, up to a quarter of the way");
const post = (w, h, z, y = h / 2) => mesh("post", box(w, h, 1), T(0, y, z));
same([who(look(square(post(2.2, 9, 26.5)))), who(look(square(post(.8, 9, 26.5)))), who(look(square(post(2.2, 2.2, 26.5)))), who(look(square(post(9, 1.6, 26.5, 1.7))))], [["`post`"], [], [], ["`post`"]], "from its upper to its lower edge, a narrow one, one that ends in the picture, and one from side to side");
const ball = (r) => { const p = [], ix = [], n = 14; for (let a = 0; a <= n; a++) for (let b = 0; b <= n; b++) p.push(r * Math.sin(Math.PI * a / n) * Math.cos(2 * Math.PI * b / n), r * Math.cos(Math.PI * a / n), r * Math.sin(Math.PI * a / n) * Math.sin(2 * Math.PI * b / n)); for (let a = 0; a < n; a++) for (let b = 0; b < n; b++) { const i = a * (n + 1) + b; ix.push(i, i + 1, i + n + 1, i + 1, i + n + 2, i + n + 1); } return geo(p, ix, "SphereGeometry"); };
const slope = mesh("slope", sheet(60), [1, 0, 0, 0, 0, Math.SQRT1_2, Math.SQRT1_2, 0, 0, -Math.SQRT1_2, Math.SQRT1_2, 0, 0, 1.7, 25, 1]);
same([who(look(square(mesh("globe", ball(6), T(0, 1.7, 20))))), who(look(square(slope)))], [[], []], "a globe that fills the picture is what it's about, and one may stand before a hillside");
const crumb = () => mesh("crumb", box(.5, .12, .1), T(0, .11, 29.2)), low = cam([0, .05, 30]), tin = mesh("tin", geo([-150, 0, -150, 150, 0, -150, -150, 0, 150, 150, 0, 150], [0, 1, 2, 1, 3, 2]), T(0, 0, 0), { side: 2 }), onTin = square(crumb()); onTin.children[0] = tin;
same([who(look(square(), low)), who(look(square(crumb()), low)), who(look(onTin, low))], [[], [], []], "the ground from a rat's height, with a crumb before its nose, and a floor that shows its back");
same([who(look(square(slab(29.3), front(5)))), who(look(square(slab(29.3), mesh("leaf", box(.05, .05, .05), T(.1, 1.7, 29.5)))))], [["`slab`"], ["`slab`"]], "what's far behind it, and a leaf before it");
const wall = (x) => mesh("wall", box(.2, 9, 30), T(x, 4, 20));
same([who(look(square(wall(-.6), wall(.6)))), who(look(square(wall(-.13), wall(.13))))], [[], ["`wall`", "`wall`"]], "a narrow lane one looks along, and one that's no lane any more");
same(who(look(square(mesh("half", box(4, 6, .4), T(-2.12, 2, 29.3))))), [], "half of it, and a free middle");
same(who(look(square(mesh("gun", box(.12, .12, .5), T(.1, 1.62, 29.4))))), [], "what's held in a hand");
const over = mesh("lintel", box(4, 2, 4), T(0, 2.85, 30)), under = mesh("sill", box(4, 1.5, 4), T(0, .8, 30));
same(look(square(over, under)).things.map((x) => [x.what, x.away]), [["`lintel`", .37], ["`sill`", .37]], "wedged between two, both of which reach behind it");
same([who(look(square(under))), who(look(square(over)))], [[], []], "on one of them, or right under the other, it still sees out");

const round = (m) => mesh("shell", box(1, 1, 1), T(0, 1.7, 30), m);
same([who(look(square(round()))), who(look(square(round({ side: 2 })))), who(look(square(round({ side: 1 }))))], [[], ["`shell`"], []], "in a box that isn't drawn from its inside, one that is, and one that's drawn from there alone: a sky, or the room");
same(who(look(square(round({ side: 2 }), slab(29.9)))), ["`shell`"], "what's behind something isn't seen");
for (const [m, what] of [[{ transparent: true, opacity: .2 }, "haze"], [{ transparent: true, blending: 2 }, "a glow"], [{ transparent: true, opacity: .9, depthWrite: false }, "a veil"], [{ visible: false }, "what isn't drawn"], [{ colorWrite: false }, "what's only there to hide others"], [{ depthTest: false }, "what's drawn over everything"],
  [{ displacementMap: {} }, "hills from a picture"], [{ isShaderMaterial: true, vertexShader: "void main(){ gl_Position = vec4(position.xy, 1., 1.); }" }, "a sky a shader puts far away"], [{ isShaderMaterial: true, vertexShader: "void main(){ vec3 p = position; p.y += sin(p.x); gl_Position = projectionMatrix * modelViewMatrix * vec4(p, 1.); }" }, "waves"]]) same(who(look(square(slab(29.3, m)))), [], what);
same([who(look(square(slab(29.3, {}, { visible: false })))), who(look(square(slab(29.3, {}, { isSkinnedMesh: true })))), who(look(square(slab(29.3, { isShaderMaterial: true, vertexShader: "void main(){ gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.); }" }))))], [[], [], ["`slab`"]], "a hidden one, one with bones, and one by a shader that leaves its corners alone");
const wallFacing = (turned) => mesh("turned", geo([-4, -3, 0, 4, -3, 0, -4, 3, 0, 4, 3, 0], turned ? [0, 2, 1, 1, 2, 3] : [0, 1, 2, 1, 3, 2]), T(0, 2, 29.3)), mirror = (turned) => { const m = wallFacing(turned); m.matrixWorld.elements[0] = -1; return m; };
same([who(look(square(wallFacing(false)))), who(look(square(wallFacing(true)))), who(look(square(mirror(false)))), who(look(square(mirror(true))))], [["`turned`"], [], ["`turned`"], []], "a sheet is seen from its front, a mirrored one too");
const many = [T(-20, 0, 0), T(0, 2, 29.3), T(20, 0, 0)].flat();
same(who(look(square(slab(0, {}, { matrixWorld: { elements: T(0, 0, 0) }, isInstancedMesh: true, count: 3, instanceMatrix: { array: { slice: (a, b) => many.slice(a, b) } } })))), ["`slab`"], "one of what's drawn many times");
same(who(look(square(mesh("", box(8, 6, .4), T(0, 2, 29.3))))), ["an unnamed BoxGeometry"], "one without a name");
same([look(square(slab(29.3)), cam([0, 1.7, 30], { isPerspectiveCamera: false })), look(new Obj({ isScene: true }).add(slab(29.3), mesh("house", box(5, 8, 5), T(0, 4, 0))))], [{}, {}], "a flat view, and a scene of next to nothing");
console.log(`${checks - fails} of ${checks} right`);
process.exit(fails ? 1 : 0);
