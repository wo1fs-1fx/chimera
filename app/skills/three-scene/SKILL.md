---
name: three-scene
description: 3D page with three.js that loads a GLB and moves its parts. One HTML file with three.js 0.170 from jsDelivr, a renderer that fits the window, soft lights and shadows on a ground, orbit controls, a stand-in object made in code, loadModel() for glTF and Draco GLBs that frames the camera and lists the parts by name, and hinge() to turn a part about its own hinge.
metadata:
  game: "true"
  keywords: 3d, three.js, threejs, webgl, 3d model, 3d models, glb, gltf, model viewer, 3d viewer, product viewer, 3d scene, 3d website, configurator, animate parts
---

# Three.js scene

A tested one-file 3D page: `templates/three-scene.html`. It shows a stand-in built in code until it loads a model, so it works with or without one.

## When to use
- Showing a 3D model (GLB or glTF) on a page: a viewer, a product or machine page, a configurator.
- Moving a model's parts (a boom, a door, a lid) or any small 3D scene built in code.
- Not for 2D games (canvas-game and the other game skills).

## Procedure
1. Copy `templates/three-scene.html` whole. Its parts: Settings, Renderer, scene, camera and controls, Lights and ground, A stand-in, Showing a model, Loading, Parts by name, Turning a part about a hinge, and the frame loop.
2. Set `MODEL_URL` to the model's path in the chat's folder, as Chimera's note on the attached files gives it. When Chimera made a web GLB of an attached model (`<name>-web.glb`, Draco-compressed), load that one: the loader already decodes Draco. Leave `MODEL_URL` empty to show the stand-in, or replace `standIn()` with a scene of your own.
3. Change `TITLE`, `COLORS` and `AUTO_ROTATE`.
4. Find parts with `part("Name")`, as three.js names them (Chimera's note lists them; GLTFLoader turns spaces into `_`), and list them with `parts()`.
5. To turn a part about its hinge, call `hinge("Boom", "bottom")` once (a side of the part's box: bottom, top, left, right, back, front, center; or a `THREE.Vector3` in the world) and turn the Group it gives back: `pivot.rotation.x = angle`. Don't turn the part itself, whose origin is often the model's centre.
6. Animate in the `setAnimationLoop` callback, by elapsed time (`clock.getDelta()` from a `new THREE.Clock()`).

## Pitfalls
- Keep the import map and the module script, and keep every three.js file on the same pinned version (0.170.0): mixing versions breaks the loaders.
- Use `three/addons/…` paths for OrbitControls, GLTFLoader and DRACOLoader; the decoder path must end in `/draco/gltf/`.
- A page in Chimera's chat loads the chat's files by relative path (`"model.glb"`), never by a full path on the disk.
- `loadModel()` throws when a file is missing or broken and says why on the page; call it with `.catch(() => {})` (as the start-up does) or in `try`, so the page logs no uncaught error.
- Big models: frame and light them through `frame()` (it sizes the shadow camera, fog and ground to the model); don't hard-code camera distances.
- `renderer.setPixelRatio` stays at 2 at most: higher costs a lot on big screens for little gain.
- An OBJ, FBX, STL or PLY can't be loaded as it is: use the GLB Chimera made of it.

## Verification
Tested in a hidden Chrome the way Chimera's chat shows pages (sandboxed, 1280 × 800, three.js from jsDelivr), by `tests/three-scene.test.js` with `assets/demo.glb` (a group Chest holding Base and Lid) as a file in the chat's folder: it draws with WebGL 2, shows the stand-in with no model, loads the GLB in its place, finds and lists its parts by name, sets it on the ground in the middle of the view with all of it in sight, puts the lid on a hinge without moving it and swings it open about its back edge, draws every frame, and says plainly when a part isn't there.
