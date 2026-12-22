// Run by page_three_test.go with Node: what check_page reads out of a page's 3D scene (threeHookJS and
// threeLookJS in page_three.go), on scenes made of as little of three.js as they look at.
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const src = fs.readFileSync(path.join(__dirname, "..", "page_three.go"), "utf8");
const js = (name) => src.split("const " + name + " = `")[1].split("`")[0].replace(/\\x60/g, "\\x60");
let fails = 0, checks = 0;
const same = (a, b, what) => { checks++; if (JSON.stringify(a) !== JSON.stringify(b)) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(a)}, want ${JSON.stringify(b)}`); } };

const T = (x, y, z, s = 1) => [s, 0, 0, 0, 0, s, 0, 0, 0, 0, s, 0, x, y, z, 1];
class Obj {
  constructor(o) { Object.assign(this, { visible: true, children: [], parent: null, name: "", type: "Object3D", matrixWorld: { elements: T(0, 0, 0) } }, o); }
  add(...l) { for (const c of l) { c.parent = this; this.children.push(c); } return this; }
}
const attr = (a) => ({ count: a.length / 3, getX: (i) => a[i * 3], getY: (i) => a[i * 3 + 1], getZ: (i) => a[i * 3 + 2] });
const geo = (pos, idx, type = "BufferGeometry") => ({ type, attributes: { position: attr(pos) }, index: idx ? { count: idx.length, getX: (i) => idx[i] } : null });
const mesh = (name, g, at = T(0, 0, 0), material = {}, more = {}) => new Obj({ type: "Mesh", isMesh: true, name, geometry: g, material: { isMeshStandardMaterial: true, side: 0, ...material }, matrixWorld: { elements: at }, ...more });
// A sheet of n × n squares, w wide, its triangles facing up, or down; y(x, z) is its height.
function sheet(w, up = true, y = () => 0, n = 12) {
  const pos = [], idx = [];
  for (let i = 0; i <= n; i++) for (let j = 0; j <= n; j++) { const x = (j / n - .5) * w, z = (i / n - .5) * w; pos.push(x, y(x, z), z); }
  for (let i = 0; i < n; i++) for (let j = 0; j < n; j++) { const a = i * (n + 1) + j, b = a + 1, c = a + n + 1, d = c + 1; idx.push(...(up ? [a, c, b, b, c, d] : [a, b, c, b, d, c])); }
  return geo(pos, idx);
}
const box = (s = 1) => { const p = []; for (const x of [-s, s]) for (const y of [-s, s]) for (const z of [-s, s]) p.push(x, y, z); return geo(p, [0, 1, 3, 0, 3, 2, 4, 6, 7, 4, 7, 5, 0, 4, 5, 0, 5, 1, 2, 3, 7, 2, 7, 6, 0, 2, 6, 0, 6, 4, 1, 5, 7, 1, 7, 3], "BoxGeometry"); };
const lens = (aspect) => { const f = 1 / Math.tan(Math.PI / 6), n = .1, r = 500; return [f / aspect, 0, 0, 0, 0, f, 0, 0, 0, 0, (r + n) / (n - r), -1, 0, 0, 2 * r * n / (n - r), 0]; };
const cam = (o = {}) => { const at = o.at || [0, 2, 6]; return { isPerspectiveCamera: true, aspect: 1.6, matrixWorld: { elements: T(...at) }, matrixWorldInverse: { elements: T(-at[0], -at[1], -at[2]) }, projectionMatrix: { elements: lens(o.aspect || 1.6) }, ...o }; };
const light = () => new Obj({ type: "DirectionalLight", isLight: true, intensity: 1 });
// A character: twelve bones and more in a group with its mesh, as a GLB gives it; turned: one of them moved.
function rigged(name, turned = true, at = T(0, 0, 0)) {
  const bones = [], group = new Obj({ name, type: "Group", matrixWorld: { elements: at } });
  let p = group; for (let i = 0; i < 14; i++) { const b = new Obj({ isBone: true, type: "Bone", name: "bone" + i, matrixWorld: { elements: at.slice() } }); p.add(b); bones.push(b); p = b; }
  if (turned) { const s = Math.sin(.6), c = Math.cos(.6), e = bones[5].matrixWorld.elements; e[0] = c; e[1] = s; e[4] = -s; e[5] = c; }
  const skin = mesh("body", box(), at, {}, { type: "SkinnedMesh", isSkinnedMesh: true, skeleton: { bones, boneInverses: bones.map(() => ({ elements: T(0, 0, 0) })) } });
  group.add(skin); return { group, skin, bones };
}

// look draws each scene once with its camera, as a page's own renderer would, and says what's read out of the last.
function look(draws, view = [0, 0, 1280, 800], opts = {}) {
  let clock = 100;
  const w = { performance: { now: () => clock }, EventTarget, CustomEvent, Map, Object, String, Math, Number, Array, JSON, console };
  w.window = w; vm.createContext(w); vm.runInContext(js("threeHookJS"), w);
  const info = { render: { triangles: 0, calls: 0 } };
  const r = { info, domElement: { getBoundingClientRect: () => ({ left: view[0], top: view[1], width: view[2], height: view[3] }) },
    render(scene) { info.render.triangles = scene.tris || 100; info.render.calls = 7; return "drawn"; },
    getSize: (v) => v.set(640, 400), getViewport: (v) => v.copy({ x: 0, y: 0, z: opts.part ? 320 : 640, w: 400 }) };
  w.__THREE_DEVTOOLS__.dispatchEvent(new CustomEvent("register", { detail: { revision: "170" } }));
  w.__THREE_DEVTOOLS__.dispatchEvent(new CustomEvent("observe", { detail: r }));
  w.__THREE_DEVTOOLS__.dispatchEvent(new CustomEvent("observe", { detail: { isScene: true } }));
  for (const [scene, camera, ms] of draws) { clock += ms || 16; same(r.render(scene, camera), "drawn", "what render gives back"); }
  clock += 5000;
  return JSON.parse(vm.runInContext(js("threeLookJS"), w));
}
const scene = (...l) => new Obj({ isScene: true, type: "Scene" }).add(...l);
const wrong = (o) => Object.fromEntries(Object.entries({ lost: o.lost, nan: o.nans && [o.nans, ...o.nan], down: o.down.length && o.down, rest: o.rests && [o.rests, ...o.rest], stray: o.strays && [o.strays, ...o.stray], torn: o.tears && [o.tears, ...o.torn], pile: o.piled && [o.piled, ...o.pile], twins: o.twinned && [o.twinned, ...o.twins], unlit: o.unlit, wide: o.wide, blind: o.meshes > 2 && !o.seen || undefined }).filter(([, v]) => v));

// A scene as it should be: nothing said, and what it holds.
{
  const o = look([[scene(light(), mesh("ground", sheet(80)), mesh("crate", box(), T(2, 1, 0)), mesh("", box(), T(-2, 1, 0)), rigged("ranger").group), cam()]]);
  same(wrong(o), {}, "a scene that's right");
  same([o.rev, o.things, o.meshes, o.seen, o.calls, o.tris, o.cam, o.way], ["170", 4, 4, 4, 7, 100, [0, 2, 6], [0, 0, -1]], "what it holds");
}
// The ground.
const ground = (g, at, material, camera) => wrong(look([[scene(light(), mesh("earth", g, at, material), mesh("crate", box(), T(0, 1, 0))), camera || cam()]])).down;
same(ground(sheet(80, false)), ["`earth`, 80 × 0 × 80 units"], "a ground that faces down");
same(ground(sheet(80, false, (x) => x * x * .02)), ["`earth`, 80 × 32 × 80 units"], "a valley that faces down, its banks over the camera");
same(ground(sheet(80, true)), undefined, "one that faces up");
same(ground(sheet(80, false), T(0, 0, 0), { side: 2 }), undefined, "one drawn from both sides");
same(ground(sheet(80, true), T(0, 0, 0), { side: 1 }), ["`earth`, 80 × 0 × 80 units"], "one drawn from its back alone");
same(ground(sheet(80, true), [-1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1]), undefined, "mirrored: three.js turns its front with it");
same(ground(sheet(80, false), T(0, 5, 0)), undefined, "a ceiling");
same(ground(sheet(80, false, (x) => 9 - x * x * .02)), undefined, "a vault that comes down to the floor");
same(wrong(look([[scene(light(), mesh("earth", sheet(80)), mesh("sign", sheet(3, false), T(0, 1, 0))), cam()]])), {}, "the underside of a sign");
same(ground(box(40), T(0, -40, 0)), undefined, "a block to stand on");
same(ground(sheet(80, false), T(0, 0, 0), { transparent: true, opacity: 0 }), undefined, "one that's not to be seen");
// Numbers that aren't.
{
  const lostAt = mesh("statue", box(), T(NaN, 0, 0)).add(mesh("its hand", box(), T(NaN, 1, 0))), torn = mesh("river", geo([0, 0, 0, NaN, 0, 1, 1, 0, 0], null));
  same(wrong(look([[scene(light(), lostAt, torn, mesh("a", box()), mesh("b", box())), cam()]])).nan, [2, "`statue`", "`river` at 0, 0, 0"], "places and shapes that aren't numbers, a thing's parts not counted again");
  same(wrong(look([[scene(light(), mesh("a", box())), cam({ at: [0, NaN, 6] })]])), { lost: true }, "a camera with no place");
}
// Characters.
same(wrong(look([[scene(light(), rigged("ranger", false).group), cam()]])), { rest: [1, "`body` at 0, 0, 0"] }, "one no animation moves");
{
  const one = rigged("knight"), copy = new Obj({ name: "copy", type: "Group" }).add(mesh("body", box(), T(3, 0, 0), {}, { isSkinnedMesh: true, skeleton: one.skin.skeleton }));
  same(wrong(look([[scene(light(), copy), cam()]])), { stray: [1, "`body` at 3, 0, 0"] }, "a plain copy, the first one not in the scene");
  const still = rigged("statue", false); same(wrong(look([[scene(light(), new Obj({}).add(mesh("body", box(), T(0, 0, 0), {}, { isSkinnedMesh: true, skeleton: still.skin.skeleton }))), cam()]])), { stray: [1, "`body` at 0, 0, 0"] }, "a plain copy that stands as it was modelled, said once");
  same(wrong(look([[scene(light(), one.group, copy), cam()]])), { twins: [1, "`body` at 3, 0, 0"] }, "a plain copy beside the first one");
  const loose = rigged("loose"); same(wrong(look([[scene(light(), ...loose.group.children.splice(0)), cam()]])), {}, "one whose parts were put in the scene themselves");
}
// Solids torn apart: a cube's twelve triangles, each with corners of its own, pushed about.
{
  const solid = (type, push, joined) => { const b = box(1), p = [], ix = b.index; for (let i = 0; i < ix.count; i++) { const v = ix.getX(i), x = ["getX", "getY", "getZ"].map((f) => b.attributes.position[f](v)); p.push(...x.map((c, k) => c + push(joined ? v : i, k))); } return geo(p, null, type); };
  const chance = (i, k) => .3 * Math.sin(i * 12.9898 + k * 78.233 + 1), rock = solid("DodecahedronGeometry", chance), none = () => 0;
  const said = (...l) => wrong(look([[scene(light(), ...l), cam()]]));
  same(said(mesh("rock", rock), mesh("rock", rock, T(3, 0, 0)), mesh("crate", solid("BoxGeometry", chance), T(-3, 0, 0))), { torn: [3, "DodecahedronGeometry", "BoxGeometry"] }, "rocks and a crate, each corner by its own chance");
  same(said(mesh("rock", solid("DodecahedronGeometry", none)), mesh("rock", solid("DodecahedronGeometry", chance, true), T(3, 0, 0))), {}, "one as it was made, and one moved by where its corners are");
  const lid = box(1); lid.index.count = 30; same(said(mesh("open crate", geo([-1,-1,-1,-1,-1,1,-1,1,-1,-1,1,1,1,-1,-1,1,-1,1,1,1,-1,1,1,1], Array.from({ length: 30 }, (_, i) => lid.index.getX(i)), "BoxGeometry"))), {}, "a crate with a side left off");
  same(said(mesh("grass", solid("BufferGeometry", chance))), {}, "loose blades of grass, made by hand");
}
// Copies that were never put in their places.
{
  const of = (n, at, name = "plinth", more) => Array.from({ length: n }, () => mesh(name, box(.5), at, more)), hill = sheet(80, true, (x, z) => 3 + x * .1);
  const said = (...l) => wrong(look([[scene(light(), ...l), cam()]]));
  same(said(mesh("ground", sheet(80)), ...of(9, T(0, .5, 0)), ...of(3, T(4, .5, 0), "")), { pile: [12, "9 times \`plinth\`, 1 × 1 × 1 units, at 0, 0.5, 0", "3 times an unnamed BoxGeometry, 1 × 1 × 1 units, at 4, 0.5, 0"] }, "nine plinths and three crates in two piles");
  same(said(mesh("ground", sheet(80)), ...of(2, T(0, .5, 0)), mesh("plinth", box(.5), T(0, .5, .2))), {}, "a thing and its shell, and one beside them");
  same(said(mesh("ground", sheet(80)), ...of(5, T(0, .5, 0), "glow", { transparent: true, opacity: .4 })), {}, "a glow in layers");
  same(said(mesh("ground", sheet(80)), ...of(5, T(0, -10, 0), "shot"), ...of(5, T(900, 0, 0), "coin"), ...of(5, T(0, -100, 0), "spark"), ...of(5, T(0, .5, 0, .001), "bit")), {}, "kept out of sight until they're wanted");
  same(said(mesh("hill", hill), ...of(4, T(0, 1.2, 0))), {}, "under a hill");
  const pillars = of(5, T(0, 0, 0), "pillar"), room = scene(light(), mesh("ground", sheet(80)), ...pillars);
  room.updateMatrixWorld = () => pillars.forEach((p, i) => { p.matrixWorld.elements = T(i * 3, 1, 0); });
  same(wrong(look([[room, cam()]])), {}, "a room built since the last frame: its pillars are where the next one draws them");
  room.matrixWorldAutoUpdate = false; pillars.forEach((p) => { p.matrixWorld.elements = T(0, 1, 0); });
  same(wrong(look([[room, cam()]])).pile[0], 5, "a page that works its places out itself is taken at its word");
  same(said(mesh("hill", hill), ...of(4, T(0, 3.4, 0))), { pile: [4, "4 times \`plinth\`, 1 × 1 × 1 units, at 0, 3.4, 0"] }, "on a hill whose top is higher");
}
// Light.
same(wrong(look([[scene(mesh("a", box()), mesh("b", box(), T(1, 0, 0), { isMeshStandardMaterial: false })), cam()]])), { unlit: 1 }, "no light");
{
  const s = scene(mesh("a", box())); s.environment = {}; same(wrong(look([[s, cam()]])), {}, "light from around it");
  same(wrong(look([[scene(mesh("a", box(), T(0, 0, 0), { emissive: { r: 1, g: 0, b: 0 }, emissiveIntensity: 1 })), cam()]])), {}, "one that glows");
}
// The camera's lens.
same(wrong(look([[scene(light(), mesh("a", box())), cam({ aspect: 1 })]])), { wide: 60 }, "drawn for a square");
same(wrong(look([[scene(light(), mesh("a", box())), cam()]], [0, 0, 390, 844])), { wide: -71 }, "drawn for a wide window on a phone");
same(wrong(look([[scene(light(), mesh("a", box())), cam({ aspect: .8 })]], undefined, { part: true })), {}, "half the window for each of two players");
same(wrong(look([[scene(light(), mesh("a", box(), T(0, 0, 90)), mesh("b", box(), T(4, 0, 90)), mesh("c", box(), T(0, 0, 80))), cam()]])), { blind: true }, "nothing where it looks");
// Which of the scenes drawn it's about: the last one drawn, with the most in it, in perspective.
{
  const holds = (n, tris) => { const s = scene(light(), ...Array.from({ length: n }, () => mesh("a", box()))); s.tris = tris; return s; };
  const main = holds(5, 5000), room = holds(1, 90000), map = holds(2, 9000), mirror = holds(3, 40), quad = mesh("quad", box()), flat = { ...cam(), isPerspectiveCamera: false }; quad.tris = 1e6;
  same(look([[room, cam()], [main, cam(), 4000], [map, flat], [mirror, cam()], [quad, cam()]]).things, 5, "not the reflections' room it drew once, a map from above, a mirror, or an effect's own step");
  same(look([[room, cam()]]).things, 1, "one drawn once, long ago");
}
{ const w = {}; w.window = w; vm.createContext(w); same(vm.runInContext(js("threeLookJS"), w), "{}", "a page with no scene"); }
console.log(`${checks - fails} of ${checks} checks passed`);
process.exit(fails ? 1 : 0);
