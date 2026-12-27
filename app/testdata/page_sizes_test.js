// Run by page_tools_test.go with Node: how large the models of a page are, as set by hand (c3d-sizes.js), whatever the page does
// with them. three.js is stood in for by page-tabs/three.js, which works out matrices and boxes the way three.js does.
"use strict";
const fs = require("fs"), path = require("path"), at = (f) => fs.readFileSync(path.join(__dirname, f), "utf8");
let checks = 0, fails = 0;
const near = (got, want, what) => { checks++; if (!(Math.abs(got - want) < 1e-6)) { fails++; console.log(`FAIL: ${what}: ${got}, want ${want}`); } };
const same = (got, want, what) => { checks++; if (JSON.stringify(got) !== JSON.stringify(want)) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(got)}, want ${JSON.stringify(want)}`); } };
const code = (src) => import("data:text/javascript," + encodeURIComponent(src));

(async () => {
  const told = []; globalThis.dispatchEvent = (e) => told.push(e.detail);
  const THREE = await code(at("page-tabs/three.js")), { Vector3, Box3, Scene, Group, Mesh, Bone, block } = THREE;
  // Models as the test says them: name → the parts of its scene.
  const made = {
    "chapel.glb": () => { const g = new Group(); g.add(new Mesh(block(4, 10, 6))); return g; }, // its middle is where it's put, as makers of 3D models have it
    "gravestone.glb": () => { const g = new Group(), m = new Mesh(block(1, 1, 1)); m.position.set(3, .5, 0); g.add(m); return g; }, // beside its own middle
    "knight.glb": () => { const g = new Group(), arm = new Bone(), m = new Mesh(block(1, 2, 1, 1)); g.add(m, arm); return g; },
  };
  class GLTFLoader { constructor() { this.path = ""; } load(url, done) { done({ scene: made[url.split(/[?#]/)[0].split("/").pop().replace("%20", " ")]() }); } }
  const { sizes, nameOf, isTop } = await code(at("../c3d-sizes.js"));
  const box = (o) => { let top = o; while (top.parent) top = top.parent; top.updateMatrixWorld(); return new Box3().setFromObject(o); }, high = (o) => { const b = box(o); return b.max.y - b.min.y; }, load = (url) => { let m; new GLTFLoader().load(url, (g) => { m = g.scene; }); return m; };

  same(["assets/chapel.glb", "./a/old%20well.GLB?v=2#x", "https://a.example/b/rock.v2.gltf", "chapel"].map(nameOf), ["chapel", "old well", "rock.v2", "chapel"], "what a model is called");
  const api = sizes(THREE, GLTFLoader, { "chapel": 1.5, "assets/gravestone.glb": .5, "nobody": 3 });
  same([...api.now], [["chapel", 1.5], ["gravestone", .5], ["nobody", 3]], "what's set, by any way of saying a model");

  // One that's put in as it is: a half larger, standing where it stood.
  const scene = new Scene(), a = load("assets/chapel.glb"); same([a.c3d, isTop(a), isTop(a.children[0])], ["chapel", true, false], "it's marked, and its parts aren't it");
  near(high(a), 10, "out of the scene it's as it was made"); a.position.set(7, 5, 0); scene.add(a); near(high(a), 15, "in it, a half larger"); near(box(a).min.y, 0, "from its foot"); near((box(a).min.x + box(a).max.x) / 2, 7, "about where it stands");
  same([a.scale.x, a.position.y], [1, 5], "and the page's own numbers are as they were");

  // One the page measures first, to make it 8 high: 8 times its size. This is how the kit of /atmosphere does it, too.
  const b = load("chapel.glb"), hold = new Group(), g = new Group(); hold.add(b); hold.updateMatrixWorld(); const m = box(hold), s = 8 / (m.max.y - m.min.y); hold.scale.setScalar(s); hold.position.set(0, -m.min.y * s, 0); g.add(hold); g.position.set(0, 2, -4); scene.add(g);
  near(high(g), 12, "8 metres high, and a half more"); near(box(g).min.y, 2, "with its foot where the page has it");

  // Copies, also of copies, turned and scaled by the page; and with what the page notes on them.
  const c = load("gravestone.glb"), many = [0, 1, 2].map((i) => { const k = (i ? c.clone() : c).clone(); k.userData = { hp: 3 }; k.position.x = i * 10; k.quaternion.turnY(i); k.scale.setScalar(2); scene.add(k); return k; });
  many.forEach((k, i) => { near(high(k), 1, `copy ${i}: 1 high, twice as large, and half of that`); near(box(k).min.y, 0, `copy ${i} on the ground`); });
  { const k = many[0]; near((box(k).min.x + box(k).max.x) / 2, 6, "one that lies beside its own middle stays there"); }

  // Set anew while it runs: every copy, and those to come.
  sizes(THREE, GLTFLoader, { gravestone: 3 }); near(high(many[1]), 6, "another size"); near(high(a), 15, "of that one alone"); sizes(THREE, GLTFLoader, { gravestone: 1, chapel: "x" }); near(high(many[1]), 2, "as it was"); near(high(a), 10, "what's no size is none"); same([...api.now.keys()], ["nobody"], "and nothing is left of them");
  sizes(THREE, GLTFLoader, { chapel: 1.5 }); { const k = load("chapel.glb"); scene.add(k); near(high(k), 15, "one that's loaded later"); }

  // The kit's group round a model: a lamp hung into it stays in it, also one hung in before the model came; what stands on it is
  // put down by the kit; and a thing on its hook goes along, with a lamp of its own.
  {
    sizes(THREE, GLTFLoader, { knight: 2, gravestone: 1 }); const kit = (url) => { const g = new Group(), hold = new Group(); g.userData.here = 1; g.come = () => { const k = load(url); hold.add(k); hold.position.set(0, .25, 0); g.add(hold); return k; }; return g; };
    const pole = kit("knight.glb"), lamp = new Group(), hook = kit("gravestone.glb"), bulb = new Group(), cup = new Group(); lamp.position.set(.5, 1.5, .1); pole.add(lamp); scene.add(pole); const k = pole.come();
    hook.position.set(1, 2, 0); pole.add(hook); hook.come(); bulb.position.set(0, .4, 0); hook.add(bulb); cup.position.set(.1, 2.25, 0); cup.userData.stands = pole; pole.add(cup);
    const at = (o) => { scene.updateMatrixWorld(); scene.updateMatrixWorld(); return [12, 13, 14].map((i) => +o.matrixWorld.elements[i].toFixed(6)); };
    same(at(lamp), [1, 3, .2], "the lamp, twice as far up and out"); same(at(hook), [2, 4, 0], "what hangs on it"); same(at(bulb), [2, 4.4, 0], "and that one's own lamp, as far up in it as before"); same(at(cup), [.1, 2.25, 0], "what stands on it is the kit's to place"); near(box(k).min.y, .25, "the model where the kit put it");
    sizes(THREE, GLTFLoader, { gravestone: 3 }); same(at(bulb), [2, 5.2, 0], "a lamp in a lantern three times as large"); sizes(THREE, GLTFLoader, { knight: 1, gravestone: 1 }); same([at(lamp), at(hook), at(bulb)], [[.5, 1.5, .1], [1, 2, 0], [1, 2.4, 0]], "all as it was");
    same([lamp.position.x, hook.position.y], [.5, 2], "and the page's own numbers were never touched"); scene.remove(pole);
  }

  // Handed from one thing to another (attach reads the matrix back into place, turn and scale).
  { const from = new Group(), to = new Group(); from.position.set(4, 0, 0); to.position.set(-2, 1, 0); scene.add(from, to); const k = load("chapel.glb"); from.add(k); near(high(k), 15, "before"); const x = box(k).min.x; to.attach(k); near(high(k), 15, "after: not a half larger again"); near(k.scale.x, 1, "its own scale is untouched"); near(box(k).min.x, x, "in the same place"); }

  // A part the page takes out of a model is the model then, and grows from its own foot; a thing in a hand has its own size and the hand's.
  { const k = load("chapel.glb").children[0]; k.parent.remove(k); scene.add(k); k.position.set(0, 5, 0); near(high(k), 15, "a part taken out"); near(box(k).min.y, 0, "from its foot"); }
  { sizes(THREE, GLTFLoader, { knight: 2, gravestone: .5 }); const k = load("knight.glb"), stone = load("gravestone.glb"); same(k.children.map((o) => o.c3d || ""), ["knight", ""], "a bone isn't a part"); k.children[1].add(stone); scene.add(k); near(high(k.children[0]), 4, "the knight"); near(high(stone), 1, "what it holds"); }

  // One that stands still for good (matrixAutoUpdate off) is as the page left it until it's asked again.
  { const k = load("chapel.glb"); k.matrixAutoUpdate = false; scene.add(k); k.updateMatrix(); near(high(k), 15, "a still one, when it's worked out"); }
  // Bytes the page has itself have no name to go by.
  { let k; made["blob:x"] = made["chapel.glb"]; new GLTFLoader().load("blob:x", (o) => { k = o.scene; }); same(k.c3d, undefined, "a model of the page's own making"); }
  same(told.slice(0, 2), ["chapel", "chapel"], "the page is told of each model");
  console.log(`${checks} checks, ${fails} failed`); process.exit(fails ? 1 : 0);
})();
