// Run by page_floats_test.go with Node: what page_floats.js finds standing on nothing, in scenes made of as little of
// three.js as it looks at.
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const js = fs.readFileSync(path.join(__dirname, "..", "page_floats.js"), "utf8");
let fails = 0, checks = 0;
const same = (a, b, what) => { checks++; if (JSON.stringify(a) !== JSON.stringify(b)) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(a)}, want ${JSON.stringify(b)}`); } };

const T = (x, y, z, s = 1) => [s, 0, 0, 0, 0, s, 0, 0, 0, 0, s, 0, x, y, z, 1];
class Obj {
  constructor(o) { Object.assign(this, { visible: true, children: [], parent: null, name: "", type: "Object3D", matrixWorld: { elements: T(0, 0, 0) } }, o); }
  add(...l) { for (const c of l) { c.parent = this; this.children.push(c); } return this; }
}
const attr = (a) => ({ count: a.length / 3, getX: (i) => a[i * 3], getY: (i) => a[i * 3 + 1], getZ: (i) => a[i * 3 + 2] });
const geo = (pos, idx, type = "BufferGeometry") => ({ type, attributes: { position: attr(pos) }, index: idx ? { count: idx.length, getX: (i) => idx[i] } : null });
const box = (w, h, d) => { const p = []; for (const x of [-w / 2, w / 2]) for (const y of [0, h]) for (const z of [-d / 2, d / 2]) p.push(x, y, z); return geo(p, [0, 1, 3, 0, 3, 2, 4, 6, 7, 4, 7, 5, 0, 4, 5, 0, 5, 1, 2, 3, 7, 2, 7, 6, 0, 2, 6, 0, 6, 4, 1, 5, 7, 1, 7, 3], "BoxGeometry"); }; // its foot at its place
const sheet = (w) => geo([-w / 2, 0, -w / 2, w / 2, 0, -w / 2, -w / 2, 0, w / 2, w / 2, 0, w / 2], [0, 2, 1, 1, 2, 3], "PlaneGeometry");
const mesh = (name, g, at, material = {}, more = {}) => new Obj({ type: "Mesh", isMesh: true, name, geometry: g, material: { side: 0, opacity: 1, ...material }, matrixWorld: { elements: at }, ...more });
const cam = (at = [0, 8, 40]) => { const f = 1 / Math.tan(Math.PI / 8); return { isPerspectiveCamera: true, matrixWorld: { elements: T(...at) }, matrixWorldInverse: { elements: T(-at[0], -at[1], -at[2]) }, projectionMatrix: { elements: [f / 1.6, 0, 0, 0, 0, f, 0, 0, 0, 0, -1, -1, 0, 0, -.2, 0] } }; };
const scene = (...l) => new Obj({ isScene: true, type: "Scene" }).add(...l), ground = () => mesh("sand", sheet(300), T(0, 0, 0)), rock = () => mesh("rock", box(9, 4, 9), T(0, 0, 0));

async function look(s, moves, camera = cam()) {
  const w = { performance: { now: () => 100 }, Map, Set, Object, String, Math, Number, Array, JSON, Promise, setTimeout: (f) => { if (moves) moves(); f(); } };
  w.window = w; w.__chimeraThree = { seen: new Map([[s, new Map([[camera, { r: {}, n: 9, tris: 100, at: 90 }]])]]) }; vm.createContext(w);
  return JSON.parse(await vm.runInContext(js, w));
}
const who = (l) => l.map((x) => x.what);

(async () => {
  const tower = (y, x = 0) => new Obj({ name: "" }).add(mesh("tower", box(4, 15, 4), T(x, y, 0)), mesh("roof", box(5, 2, 5), T(x, y + 15, 0)));
  same(await look(scene(ground(), rock(), tower(5.3))), [{ what: "`tower`", n: 2, size: [5, 17, 5], at: [0, 13.8, 0], low: 5.3, on: 4, over: "`rock`", share: 0.55 }], "a tower over its rock");
  same(await look(scene(ground(), rock(), tower(4))), [], "one that stands on it");
  same(await look(scene(ground(), rock(), tower(3))), [], "or in it");
  same(await look(scene(ground(), rock(), tower(4.1))), [], "a gap nobody sees");
  const book = (y) => scene(mesh("shelf", box(9, 4, 9), T(0, 0, 0)), mesh("book", box(1, 4, 1), T(0, y, 0)));
  same([await look(book(4.12)), who(await look(book(4.4)))], [[], ["`book`"]], "nor one of a dot or two under a small thing; a wider one is seen");
  same(who(await look(book(4.12), null, cam([0, 6, 12]))), ["`book`"], "as it is from near by");
  same([await look(scene(ground(), rock(), tower(5.3)), null, cam([0, 24, 40])), who(await look(scene(ground(), rock(), tower(5.3)), null, cam([0, 16, 40])))], [[], ["`tower`"]], "its foot under the picture's edge, or in the picture");
  same(await look(scene(ground(), rock(), tower(12))), [], "something up in the air is meant to be there");
  same(who(await look(scene(ground(), tower(1.5)))), ["`tower`"], "over the ground itself");
  same(await look(scene(rock(), tower(5.3, 6.4))), [], "half of it over the edge of what's under it: that may be a balcony");
  same(await look(scene(ground(), tower(1.5), mesh("", sheet(2), T(0, 1, 0)))), (await look(scene(ground(), tower(1.5)))).map((x) => ({ ...x, on: 1, over: "an unnamed PlaneGeometry" })), "what's right under it is what it's over");

  // Hills and waves that the graphics chip makes of a flat sheet.
  const plainly = "void main(){ vUv = uv; vec4 w = modelMatrix * vec4(position, 1.0); gl_Position = projectionMatrix * viewMatrix * w; }", over = async (m) => who(await look(scene(mesh("land", sheet(300), T(0, 0, 0), m), tower(1.5))));
  for (const [m, what] of [[{ displacementMap: {} }, "a picture of heights"], [{ positionNode: {} }, "a node"], [{ onBeforeCompile: (s) => { s.vertexShader = s.vertexShader.replace("#include <begin_vertex>", "vec3 q = position;"); } }, "a shader that was changed"], [{ onBeforeCompile: function (s) { s.vertexShader += "transformed.y += 1.;"; } }, "and in other words"], [{ isShaderMaterial: true, vertexShader: "void main(){ vec3 p = position; p.y += sin(p.x); gl_Position = projectionMatrix * modelViewMatrix * vec4(p, 1.0); }" }, "one of its own"], [{ isShaderMaterial: true, vertexShader: "void main(){ gl_Position = projectionMatrix * modelViewMatrix * vec4(position + normal * h(uv), 1.0); }" }, "and shorter"]]) same(await over(m), [], what + " says where the land is");
  for (const m of [{ onBeforeCompile() {} }, { onBeforeCompile: (s) => { s.fragmentShader = "x"; } }, { isShaderMaterial: true, vertexShader: plainly }]) same(await over(m), ["`tower`"], "land that's where its corners are");
  const flag = mesh("flag", box(3, 8, .1), T(0, 5.3, 2.2), { isShaderMaterial: true, vertexShader: "void main(){ vec3 p = position; p.z += sin(p.x); }" });
  same([who(await look(scene(ground(), rock(), tower(5.3), flag))), await look(scene(ground(), rock(), flag))], [["`tower`"], []], "a tower with a flag, and the flag alone");

  const bobs = tower(5.3); let up = 0;
  same(await look(scene(ground(), rock(), bobs), () => { up += .02; bobs.children[0].matrixWorld.elements[13] += up; }), [], "what moves may hover");
  const rope = mesh("rope", geo([0, 0, 0, 0, 9, 0]), T(0, 22, 0), {}, { isMesh: false, isLine: true, type: "Line" }), beam = [mesh("beam", box(30, 1, 1), T(0, 31, 0)), mesh("post", box(1, 31, 1), T(14, 0, 0))];
  same(await look(scene(ground(), rock(), tower(5.3), rope, ...beam)), [], "what hangs from something");
  same(who(await look(scene(ground(), rock(), tower(5.3), ...beam))), ["`tower`"], "without its rope");
  const haze = { transparent: true, opacity: .2 }, glow = { transparent: true, blending: 2 }, veil = { transparent: true, opacity: .9, depthWrite: false };
  for (const [m, what] of [[haze, "haze"], [glow, "a glow"], [veil, "a veil"], [{ visible: false }, "a thing that isn't drawn"]]) same(who(await look(scene(ground(), rock(), tower(5.3), mesh("x", box(6, 3, 6), T(0, 3.5, 0), m)))), ["`tower`"], what + " between them holds nothing");
  same(await look(scene(ground(), rock(), tower(5.3), mesh("x", box(6, 3, 6), T(0, 3.5, 0)))), [], "a plinth does");
  same(who(await look(scene(mesh("room", box(200, 90, 200), T(0, -1, 0), { side: 1 }), ground(), rock(), tower(5.3)))), ["`tower`"], "the room the camera is in touches nothing");
  same(await look(scene(ground(), rock(), tower(5.3)), null, cam([0, 8, 900])), [], "too small in the picture to matter");
  same(await look(scene(ground(), rock(), tower(5.3)), null, cam([0, 8, -40])), [], "behind the camera");

  const many = { isInstancedMesh: true, count: 3, instanceMatrix: { array: [...T(-20, 0, 0), ...T(0, 0, 0), ...T(20, 0, 0)] } };
  same((await look(scene(ground(), mesh("stones", box(9, 4, 9), T(0, 0, 0), {}, many), tower(5.3)))).map((x) => [x.what, x.on, x.over]), [["`tower`", 4, "`stones`"]], "over one of many");
  same((await look(scene(ground(), rock(), mesh("huts", box(4, 6, 4), T(0, 1, 0), {}, many)))).map((x) => [x.what, x.at[0], x.low]), [["`huts`", -20, 1], ["`huts`", 20, 1]], "two of many, the third in the rock");
  same((await look(scene(ground(), tower(1.5, -9), mesh("hut", box(6, 6, 6), T(9, 1, 0))))).map((x) => x.what), ["`tower`", "`hut`"], "the largest first");
  const plain = await look(scene(ground(), rock(), tower(5.3))), hidden = new Obj({ visible: false }).add(tower(5.3));
  same(await look(scene(ground(), rock(), hidden)), [], "a group that isn't shown");
  same(await look(scene(ground(), rock(), mesh("knight", box(4, 15, 4), T(0, 5.3, 0), {}, { isSkinnedMesh: true }))), [], "a character: its bones hold it");
  const pebbles = Array.from({ length: 20 }, (_, i) => mesh("pebble", box(1, 1, 1), T(-14 + i * 1.4, 9, 0))), sea = () => mesh("sea", sheet(320), T(0, 0, 0));
  same(await look(scene(sea(), mesh("land", box(300, 20, 300), T(0, 4, 0)), ...pebbles.slice(0, 8)), null, cam([0, 40, 400])), [], "the land over the sea");
  same(await look(scene(sea(), mesh("mountain", box(120, 60, 120), T(0, 2, 0)), ...pebbles), null, cam([0, 20, 300])), [], "nor a mountain");
  same(await look(scene(ground(), rock(), tower(5.3), mesh("hills", box(200, 20, 200), T(0, -3, 0)))), [], "in the hills the camera is in as well, it may well stand");
  same(await look(scene(ground(), tower(1.5, 60))), [], "beside the picture");
  same(await look(scene(mesh("sail", geo([-9, 4, -9, 9, 4, -9, -9, 4, 9], null), T(0, 0, 0)), mesh("tower", box(2, 15, 2), T(5, 5.3, 5)))), [], "nothing is under it but the corner of a box that isn't there");
  const turned = tower(5.3); turned.children.reverse(); same(await look(scene(ground(), rock(), turned)), plain, "called by its largest piece");
  const string = mesh("string", geo([0, 0, 0, 0, 3, 0]), T(0, 4.6, 0), {}, { isMesh: false, isLine: true, type: "Line" });
  same(await look(scene(ground(), rock(), mesh("balloon", box(4, 15, 4), T(0, 7, 0)), string)), [], "a balloon on its string");
  const net = mesh("net", geo([-9, 4.6, -9, 9, 4.6, -9, -9, 4.6, 9, 9, 4.6, 9], [0, 1, 2, 1, 3, 2]), T(0, 0, 0), {}, { isMesh: false, isLine: true, type: "Line" });
  same(await look(scene(ground(), rock(), tower(5.3), net)), plain, "a net of lines carries nothing");
  same([await look(scene(mesh("one", box(1, 1, 1), T(0, 0, 0)))), await look(scene())], [[], []], "one thing, or none");
  console.log(fails ? `${fails} of ${checks} failed` : `${checks} of ${checks} checks passed`);
  process.exit(fails ? 1 : 0);
})();
