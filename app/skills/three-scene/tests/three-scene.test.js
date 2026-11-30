// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
await T.until(() => window.scene3d && scene3d.model, 20000, "three.js came from jsDelivr and the scene started");
const { THREE, renderer, camera, scene } = scene3d;
T.assert(renderer.getContext() instanceof WebGL2RenderingContext, "it draws with WebGL 2");
T.assert(scene3d.parts().includes("Knot"), "with no model it shows the stand-in built in code");

// A GLB from the page's folder (the skill's assets/ stand for the chat's folder).
const m = await scene3d.loadModel("demo.glb");
T.assert(m && scene3d.model === m && !scene3d.parts().includes("Knot"), "loadModel puts the model in place of the stand-in");
const names = scene3d.parts();
T.assert(["Chest", "Base", "Lid"].every((n) => names.includes(n)), "its parts are found by name: " + names.join(", "));
T.assert(document.getElementById("part-list").textContent.includes("Lid"), "the parts are listed on the page");

// Framed: on the ground, its middle near the middle of the view, all of it in view.
const box = new THREE.Box3().setFromObject(m);
T.assert(Math.abs(box.min.y) < 1e-4, "it stands on the ground");
const mid = box.getCenter(new THREE.Vector3()).project(camera);
T.assert(Math.abs(mid.x) < 0.25 && Math.abs(mid.y) < 0.25, "the camera points at it");
for (const x of [box.min.x, box.max.x]) for (const y of [box.min.y, box.max.y]) for (const z of [box.min.z, box.max.z]) {
  const p = new THREE.Vector3(x, y, z).project(camera);
  T.assert(Math.abs(p.x) < 1 && Math.abs(p.y) < 1, "all of it is in view");
}

// The lid turns about its back edge through hinge().
const lid = scene3d.part("Lid");
const before = new THREE.Box3().setFromObject(lid);
const backMid = new THREE.Vector3((before.min.x + before.max.x) / 2, (before.min.y + before.max.y) / 2, before.min.z);
const pivot = scene3d.hinge("Lid", "back");
const still = new THREE.Box3().setFromObject(lid);
T.assert(still.min.distanceTo(before.min) < 1e-5 && still.max.distanceTo(before.max) < 1e-5, "putting it on a hinge doesn't move it");
pivot.rotation.x = -Math.PI / 3;
scene.updateMatrixWorld(true);
const after = new THREE.Box3().setFromObject(lid);
T.assert(after.max.y > before.max.y + 0.5, "the lid swings up when its hinge turns");
T.assert(pivot.getWorldPosition(new THREE.Vector3()).distanceTo(backMid) < 1e-5, "about its back edge");
T.assert(lid.parent === pivot && pivot.parent.name === "Chest", "the hinge sits where the lid was, in its group");

await T.frames(5);
T.assert(renderer.info.render.calls > 0 && renderer.info.render.triangles > 0, "it draws the scene every frame");
let caught = "";
try { scene3d.hinge("Nope"); } catch (e) { caught = e.message; }
T.assert(/no part called Nope/.test(caught), "a part that isn't there is said plainly");
return "WebGL 2, stand-in, demo.glb loaded (" + names.join(", ") + "), framed, lid opened 60° on its back hinge, " + renderer.info.render.triangles + " triangles a frame";
