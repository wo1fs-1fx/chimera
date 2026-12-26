// Runs in the page once it has loaded. T is Chimera's test kit (skills_check.go).
await T.until(() => window.scene3d && scene3d.renderer.info.render.frame > 3, 30000, "three.js came from jsDelivr, air-kit.js from beside the page, and it draws");
const { THREE, renderer, scene, camera, sea, boat, picture } = scene3d;
const gl = renderer.getContext();
T.assert(gl instanceof WebGL2RenderingContext, "it draws with WebGL 2");

// What's in the picture, a point in every 12 across and down: read right after a drawing.
function look() {
  picture.render();
  const w = gl.drawingBufferWidth, h = gl.drawingBufferHeight, all = new Uint8Array(w * h * 4), few = [];
  gl.readPixels(0, 0, w, h, gl.RGBA, gl.UNSIGNED_BYTE, all);
  for (let y = 6; y < h; y += 12) for (let x = 6; x < w; x += 12) few.push(all[(y * w + x) * 4], all[(y * w + x) * 4 + 1], all[(y * w + x) * 4 + 2]);
  return few;
}
const apart = (a, b) => a.reduce((s, v, i) => s + Math.abs(v - b[i]), 0) / a.length;
const bright = (a) => a.reduce((s, v) => s + v, 0) / a.length;
const first = look();
T.assert(bright(first) > 6 && bright(first) < 200 && new Set(first).size > 60, "a picture with light and dark in it: " + bright(first).toFixed(1));

// It moves by itself, and the boat rides on the water.
const y0 = boat.position.y, a0 = boat.rotation.z;
await T.wait(900);
T.assert(boat.position.y !== y0 && boat.rotation.z !== a0 && Math.abs(boat.position.y) < 0.5, "the boat rides on the waves");
T.assert(apart(first, look()) > 0.4, "the picture moves");

// The sky is there, with its moon.
const dome = scene.children.find((c) => c.userData.sky);
T.assert(dome && dome.userData.light.intensity > 0, "the moon gives light");
const night = look();
dome.userData.sky.visible = false;
T.assert(apart(night, look()) > 5, "the sky is seen");
dome.userData.sky.visible = true;
const north = dome.userData.sky.material.uniforms.uAurora;
north.value = 1;
T.assert(apart(night, look()) > 0.3, "northern lights are seen");
north.value = 0;

// The water mirrors what stands above it, also what isn't in the picture itself: a red ball over its upper edge.
const air = await Air;
renderer.setAnimationLoop(null);
const ball = new THREE.Mesh(new THREE.SphereGeometry(2.5, 24, 16), new THREE.MeshBasicMaterial({ color: new THREE.Color(60, 0, 0), fog: false }));
ball.position.set(-15.8, 15, -27);
const mirrors = sea.material.uniforms.uHas, seen = (on) => { mirrors.value = on; scene.remove(ball); const without = look(); scene.add(ball); return apart(look(), without); };
const dull = seen(0), bright2 = seen(1);
scene.remove(ball);
T.assert(dull < 0.01, "the ball itself is out of sight");
T.assert(bright2 > 0.2, `the water mirrors it (${bright2.toFixed(2)})`);

// Every piece is made, draws, and changes the picture; what's wrong in one would be in the console, which the check reads too.
const ways = {
  puddles: () => air.puddles({ at: [0, 0.6, 3], size: 8, amount: 1 }), cloudSea: () => air.cloudSea({ at: [0, 0.4, -4], size: 60, height: 1.5 }), grass: () => air.grass({ at: [1, 0, 3], area: 5, count: 3000, height: 1 }),
  mist: () => air.mist({ area: [8, 3, 8], at: [1, 1, 3], strength: 1 }), fire: () => air.fire({ at: [1.5, 0.4, 3], size: 1.4 }), glow: () => air.glow({ at: [1, 1, 3], size: 3, strength: 1 }),
  lamp: () => air.lamp({ at: [1, 1, 3], strength: 2 }), beam: () => { const b = air.beam({ at: [-6, 1.5, 0], length: 30, width: 6, strength: 2 }); b.lookAt(8, 1, 1); return b; }, water: () => air.water({ at: [0, 0.5, 0], waves: 0.05 }),
};
for (const k of ["rain", "snow", "dust", "embers", "fireflies", "petals", "leaves", "bubbles", "stars"]) ways[k] = () => air.particles(k, { area: [6, 4, 6], at: [1.5, 1.2, 3], count: 3000, strength: 2 });
air.tick(2); // the same moment for all of them, so that nothing else is different
const blank = look(), colours = new Set();
T.assert(apart(blank, look()) === 0, "the same moment gives the same picture");
for (const [name, make] of Object.entries(ways)) {
  const o = make();
  scene.add(o);
  air.tick(2);
  const now = look(), d = apart(blank, now), itself = o.userData.cone || o.userData.flame;
  if (itself) { itself.visible = false; T.assert(apart(now, look()) > 0.1, `${name} is seen itself, not only its light`); }
  if (o.material?.uniforms?.uSway) colours.add(o.material.uniforms.uCol.value.getHexString());
  scene.remove(o);
  T.assert(o.isObject3D && d > 0.1, `${name} is in the picture (${d.toFixed(2)})`);
  air.tick(2);
  T.assert(apart(blank, look()) < 0.01, `${name} leaves nothing behind when it's taken out`);
}
const wet = sea.material.uniforms.uRain;
wet.value = 1;
T.assert(apart(blank, look()) > 0.05, "drops make rings in the water");
wet.value = 0;
sea.material.transparent = sea.material.needsUpdate = true;
const fish = new THREE.Mesh(new THREE.SphereGeometry(1, 24, 16), new THREE.MeshBasicMaterial({ color: new THREE.Color(0, 8, 0) }));
fish.position.set(2.5, -1.2, 3.5);
scene.add(fish);
const hidden = look();
sea.material.uniforms.uClear.value = 1;
T.assert(apart(hidden, look()) > 0.1, "clear water shows what's under it");
sea.material.uniforms.uClear.value = 0;
scene.remove(fish);
T.assert(colours.size === 9, "the nine kinds of small things are nine");
air.tick(2);

// A bank of mist thins out above the water, or above the ground, or it would end there in a line across the picture: in sixteen stripes from side to side, how much it changes a row of them, and how much more than the next row.
const bank = air.mist({ area: [14, 1.6, 0.02], count: 40, size: 4, strength: 1, colour: "#ffffff" });
function stripes() {
  picture.render();
  const w = gl.drawingBufferWidth, h = gl.drawingBufferHeight, all = new Uint8Array(w * h * 4), wide = Math.floor(w / 16);
  gl.readPixels(0, 0, w, h, gl.RGBA, gl.UNSIGNED_BYTE, all);
  return Array.from({ length: 16 }, (_, k) => Array.from({ length: Math.floor(h / 3) }, (_, r) => { let s = 0; for (let x = k * wide; x < (k + 1) * wide; x++) s += all[(r * 3 * w + x) * 4 + 1]; return s / wide; }));
}
const floor = new THREE.Mesh(new THREE.PlaneGeometry(2000, 2000).rotateX(-Math.PI / 2), new THREE.MeshBasicMaterial({ color: "#000000" }));
const others = scene.children.filter((c) => c.visible && c !== sea), fogged = scene.fog, swell = sea.material.uniforms.uHigh; scene.fog = null; const waves = swell.value; swell.value = 0; // outlines and the horizon are edges too: in the dark it stands alone
others.forEach((c) => { c.visible = false; });
scene.add(bank);
for (const [where, level, middle] of [["water that lies far lower", -3, -2.9], ["the ground", null, 0.5]]) {
  sea.visible = level !== null; sea.position.y = level ?? 0;
  scene.add(floor); floor.position.y = level ? level + 0.02 : 0; // dark, where the water would mirror the mist
  bank.position.set(0, middle, 1.5); camera.position.y += level ?? 0; air.tick(2);
  const known = bank.material.uniforms.uSea.value;
  T.assert(level === null ? known < -100 : Math.abs(known - level) < 0.01, `the mist knows how high the water stands, and that there is none: ${known}`);
  bank.visible = false; const without = stripes(); bank.visible = true;
  const d = stripes().map((rows, k) => rows.map((v, i) => v - without[k][i])), most = Math.max(...d.flat()), step = Math.max(...d.flatMap((rows) => rows.map((v, i) => Math.abs(v - (rows[i - 1] ?? v)))));
  camera.position.y -= level ?? 0;
  T.assert(most > 12 && step < most * 0.15, `a bank of mist has no edge at ${where}: ${most.toFixed(1)} at most, ${step.toFixed(1)} from one row to the next`);
}
sea.position.y = 0; sea.visible = true; scene.remove(bank, floor); others.forEach((c) => { c.visible = true; }); scene.fog = fogged; swell.value = waves; air.tick(2);

// Models ask the water itself how high it stands, with it or without.
const high = air.waterHeight(sea, 1, 2);
T.assert(high !== 0 && sea.waterHeight(1, 2) === high && sea.waterHeight(sea, 1, 2) === high, "the water knows how high it stands");
// Two lengths, so that it can end at a beach.
for (const [make, size, wide, long] of [["water", [20, 8], 20, 8], ["water", 9, 9, 9], ["cloudSea", [30, 12], 30, 12]]) {
  const g = air[make]({ size }).geometry; g.computeBoundingBox(); const b = g.boundingBox;
  T.assert(Math.abs(b.max.x - b.min.x - wide) < 0.01 && Math.abs(b.max.z - b.min.z - long) < 0.01, `${make} of ${size} is ${wide} by ${long}`);
}
boat.position.y = 9;
air.float(sea, boat);
T.assert(Math.abs(boat.position.y) < 1, "the boat floats, whichever is named first");

// A lamp's strength reaches its light; another size is followed.
const l = air.lamp({ strength: 1 });
scene.add(l);
air.tick(3);
const one = l.userData.light.intensity;
l.strength = 3;
air.tick(3);
T.assert(Math.abs(l.userData.light.intensity / one - 3) < 0.01, "a lamp's strength reaches its light");
scene.remove(l);
const stray = air.lamp({ at: [0, 3, 0] });
air.finish(renderer, scene, camera, { bloom: 0 });
T.assert(stray.parent === scene, "a lamp that was added nowhere shines all the same");
scene.remove(stray);

// Rain asked for in thick drops is no curtain: the hut behind it is still there.
const wall = new THREE.Mesh(new THREE.PlaneGeometry(60, 40), new THREE.MeshBasicMaterial({ color: "#ff2020" }));
wall.position.copy(camera.getWorldDirection(new THREE.Vector3()).multiplyScalar(14).add(camera.position));
wall.quaternion.copy(camera.quaternion);
scene.add(wall);
const before = look();
const rain = air.particles("rain", { at: wall.position.toArray(), area: [46, 26, 46], count: 6500, size: 0.055, strength: 1 });
scene.add(rain);
const through = apart(before, look());
T.assert(through > 0 && through < 12, "rain is seen, and one sees through it: " + through.toFixed(1));
scene.remove(rain, wall);
picture.resize();
T.assert(Math.abs(camera.aspect - innerWidth / innerHeight) < 1e-6, "it fills the window");
T.assert(scene.environment, "metal has something to mirror");

// However a page asks for the kit, it's the same one; and who takes a piece of it before it's there is told how.
T.assert((await Air()) === air && (await Air(THREE)) === air && Air.sky === air.sky && Object.keys(air).length === 15 && Object.keys(air).every((k) => Air[k] === air[k]), "await Air, await Air(THREE), Air.sky");
const loaded = Air, tag = document.createElement("script");
await new Promise((done) => { tag.src = "air-kit.js"; tag.onload = done; document.head.append(tag); });
let said = "";
try { const { mist } = Air; mist(); } catch (e) { said = e.message; }
window.Air = loaded;
T.assert(said === "Air.mist isn't there yet. Write this first: const { mist } = await Air;", said);
return "boat afloat, water mirrors, " + Object.keys(ways).length + " pieces drawn, " + renderer.info.programs.length + " shaders";
