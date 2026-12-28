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
// A surface point that faces nowhere (a lathe whose outline folds back on itself has them) gives a light that isn't a number. The glow must not carry it over the whole picture.
const nowhere = new THREE.BufferGeometry();
nowhere.setAttribute("position", new THREE.Float32BufferAttribute([1, 1, 3, 1.4, 1, 3, 1, 1.4, 3], 3));
nowhere.setAttribute("normal", new THREE.Float32BufferAttribute(new Float32Array(9), 3));
const odd = new THREE.Mesh(nowhere, new THREE.MeshStandardMaterial({ side: THREE.DoubleSide }));
scene.add(odd);
air.tick(2);
const spoilt = look();
T.assert(bright(spoilt) > bright(blank) * 0.8, `one odd point stays one odd point (${bright(blank).toFixed(1)} before, ${bright(spoilt).toFixed(1)} with it)`);
scene.remove(odd);
// A colour meant as a number but written as a word, "0x30ff30", is that colour and not white.
const shine = (colour) => { const o = air.glow({ at: [1, 1, 3], size: 3, strength: 1, colour }); scene.add(o); air.tick(2); const p = look(); scene.remove(o); return p; };
const green = shine("#30ff30");
T.assert(apart(green, shine("0x30ff30")) < 0.01 && apart(green, shine("#ffffff")) > 0.1, "0x30ff30 in quotes is green");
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
sea.material.transparent = false; sea.material.needsUpdate = true;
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

// No sea stands in a boat. Seen from above, its hollow looks the same with the water and without it, whatever it's built of; what has none stays as it is.
{
  const above = new THREE.PerspectiveCamera(30, 1, 0.1, 100), lidOf = (b) => b.children.filter((c) => c.name === "keeps the water out");
  const from = (x, y, at) => { above.position.set(x, y, 40.01); above.lookAt(at, 0, 40); };
  const middle = (wide, tall) => { // the points in the middle of the picture
    renderer.render(scene, above);
    const w = Math.round(gl.drawingBufferWidth * wide), h = Math.round(gl.drawingBufferHeight * tall), all = new Uint8Array(w * h * 4);
    gl.readPixels(Math.round((gl.drawingBufferWidth - w) / 2), Math.round((gl.drawingBufferHeight - h) / 2), w, h, gl.RGBA, gl.UNSIGNED_BYTE, all);
    return all;
  };
  const wood = (side = 0) => new THREE.MeshStandardMaterial({ color: "#c08a55", emissive: "#402a18", side });
  const shell = (m, y = 0.36) => { const k = new THREE.Mesh(new THREE.SphereGeometry(1, 40, 16, 0, Math.PI * 2, Math.PI / 2, Math.PI / 2).scale(1.3, 0.5, 0.6), m); k.position.y = y; return k; };
  const block = (w, h, d, x, y, z) => { const k = new THREE.Mesh(new THREE.BoxGeometry(w, h, d), wood()); k.position.set(x, y, z); return k; };
  const pole = () => { const k = new THREE.Mesh(new THREE.CylinderGeometry(0.03, 0.03, 1.4, 8), wood()); k.position.set(0.3, 0.6, 0); return k; };
  const lone = wood(), turned = () => { const k = shell(wood()); k.scale.x = -1; return k; };
  const kinds = {
    "a hull with thwart, mast and boom": [[shell(wood(2)), block(0.5, 0.04, 1, 0, 0.12, 0), pole(), block(0.06, 0.04, 1, 0.45, 1.2, 0)], true],
    "a hull drawn from outside alone": [[shell(lone)], true],
    "the same, mirrored": [[turned()], true],
    "a box of planks": [[block(2.4, 0.06, 1, 0, -0.1, 0), block(2.4, 0.5, 0.04, 0, 0.1, 0.5), block(2.4, 0.5, 0.04, 0, 0.1, -0.5), block(0.04, 0.5, 1, 1.2, 0.1, 0), block(0.04, 0.5, 1, -1.2, 0.1, 0)], true],
    "a raft": [[block(2.4, 0.2, 1, 0, 0, 0)], false],
    "a hull with its deck": [[shell(wood(2)), block(2.6, 0.04, 1.2, 0, 0.38, 0)], false],
    "a bowl on a raft": [[block(2.4, 0.2, 1, 0, 0, 0), shell(wood(2), 0.75)], false],
    "a glass hull": [[shell(new THREE.MeshStandardMaterial({ transparent: true, opacity: 0.4, side: 2 }))], false],
  };
  for (const [name, [parts, dry]] of Object.entries(kinds)) {
    const b = new THREE.Group();
    b.position.set(40, 0, 40); b.add(...parts); scene.add(b);
    air.float(b, sea, { length: 2.6, draught: 0.02 });
    const lid = lidOf(b);
    T.assert(lid.length === (dry ? 1 : 0), `${name} ${dry ? "is kept dry" : "needs no lid"}: ${lid.length}`);
    if (dry) {
      for (const [x, y, at, wide, tall] of [[40, 5, 40, 0.55, 0.12], [42.6, 2.6, 39.5, 0.15, 0.04]]) { // from above, and from its bow past the thwart
        from(x, y, at);
        const now = middle(wide, tall);
        sea.visible = false; const without = middle(wide, tall); sea.visible = true;
        const worst = now.reduce((m, v, i) => Math.max(m, Math.abs(v - without[i])), 0);
        T.assert(worst < 3, `no water shows in ${name}, seen from ${y} m up: ${worst}`);
        lid[0].visible = false; const wet = middle(wide, tall); lid[0].visible = true;
        T.assert(wet.some((v, i) => Math.abs(v - without[i]) > 20), `without its lid it would, in ${name}`);
      }
      T.assert(parts[0].material.side === 2 || parts.length === 5, `${name} is drawn from inside`);
      lid[0].castShadow = true; T.assert(!lid[0].castShadow, "and it throws no shadow");
      T.assert(new THREE.Raycaster(new THREE.Vector3(40, 5, 40), new THREE.Vector3(0, -1, 0)).intersectObject(b, true).every((x) => x.object !== lid[0]), "nor does a click meet it");
      air.float(b, sea, { length: 2.6 }); air.float(b, sea, { length: 2.6 });
      T.assert(lidOf(b)[0] === lid[0] && lidOf(b).length === 1, "the lid is made once");
    }
    scene.remove(b);
  }
  T.assert(lone.side === 0 && kinds["a hull drawn from outside alone"][0][0].material.side === 2, "a hull gets its inside, and what else has that material stays");
  const late = new THREE.Group(); late.position.set(40, 0, 40); late.add(pole()); scene.add(late);
  air.float(late, sea); T.assert(lidOf(late).length === 0, "nothing there yet");
  late.add(shell(wood(2))); air.float(late, sea); T.assert(lidOf(late).length === 1, "a hull that comes later is seen");
  const old = lidOf(late)[0];
  late.add(block(0.2, 0.04, 1, 0, 0.2, 0)); air.float(late, sea); T.assert(lidOf(late).length === 1 && lidOf(late)[0] !== old, "and gets another lid when more comes");
  const small = new THREE.Group(); small.add(shell(wood(2))); small.scale.setScalar(0.3); small.position.set(40, 0, 40); scene.add(small);
  air.float(small, sea); T.assert(lidOf(small).length === 0, "a paper lantern needs none");
  scene.remove(late, small);
}

// 3D models from beside the page: as high as asked for, on the ground or on another thing, and there at once.
{
  const size = (g) => { g.updateWorldMatrix(true, true); return new THREE.Box3().setFromObject(g); };
  const crate = await air.glb("assets/crate.glb", { at: [30, 0, 30], turn: 0.4, height: 1.2 });
  scene.add(crate);
  const b = size(crate);
  T.assert(crate.isGroup && Math.abs(b.min.y) < 0.01 && Math.abs(b.max.y - 1.2) < 0.01 && crate.position.x === 30 && crate.rotation.y === 0.4, `a model stands on its own foot, 1.2 m high: ${b.min.y.toFixed(2)} to ${b.max.y.toFixed(2)}`);
  let shadows = 0; crate.traverse((m) => { if (m.isMesh && m.castShadow && m.receiveShadow) shadows++; }); T.assert(shadows > 0, "it takes and throws shadows");
  const small = air.glb("assets/crate.glb", { on: crate, at: [0.1, 0.05], height: 0.3 }), top = await air.glb("assets/crate.glb", { on: small, height: 0.1 });
  T.assert(small.parent === crate && small.position.x === 0.1 && small.position.z === 0.05 && Math.abs(size(small).min.y - 1.2) < 0.02 && Math.abs(size(top).min.y - 1.5) < 0.03, `one on it, and one on that: ${size(small).min.y.toFixed(2)}, ${size(top).min.y.toFixed(2)}`);
  const lit = (g) => { let n = 0; g.traverse((m) => { if (m.isMesh && m.material.emissiveMap && m.material.emissiveIntensity === 2) n++; }); return n; };
  const [dark, bright] = [await air.glb("assets/oak.glb", { height: 2 }), await air.glb("assets/oak.glb", { height: 2, shine: 2 })];
  T.assert(lit(bright) > 0 && lit(dark) === 0, "one that shines does, and the others of its file don't");
  T.assert(performance.getEntriesByType("resource").filter((e) => e.name.includes("crate.glb")).length === 1, "a file is loaded once, however often it stands there");
  // on something of the page's own, with a rim round it: on the board, not on the rim; and it goes where that goes
  const table = new THREE.Group(), part = (w, h, d, x, y, z) => { const m = new THREE.Mesh(new THREE.BoxGeometry(w, h, d), new THREE.MeshBasicMaterial()); m.position.set(x, y, z); table.add(m); };
  part(2, 0.1, 1, 0, 0.75, 0); part(2, 0.4, 0.05, 0, 0.9, 0.5); table.position.set(40, 1, 20); table.rotation.y = 0.7; scene.add(table);
  const cup = await air.glb("assets/crate.glb", { on: table, at: [0.6, 9, 0.35], height: 0.2 }); // three numbers are x, y, z: how high it stands there is found
  T.assert(Math.abs(size(cup).min.y - 1.8) < 0.01 && Math.abs(cup.position.x - 0.6) + Math.abs(cup.position.z - 0.35) < 1e-6, `on the board: ${size(cup).min.y.toFixed(2)}`);
  const warn = console.warn, told = []; console.warn = (x) => told.push(String(x));
  const lost = await air.glb("assets/crate.glb", { on: table, at: [5, 0.3], height: 0.2 });
  console.warn = warn;
  T.assert(lost.position.y === 0 && told.length === 1 && told[0].includes("beside"), `one beside it is told so: ${told}`);
  // the material of a floor
  const m = air.surface("assets/ground", 12, 6, 3);
  T.assert(m.map.repeat.x === 4 && m.map.repeat.y === 2 && m.normalMap.wrapS === THREE.RepeatWrapping && m.map.colorSpace === THREE.SRGBColorSpace && m.normalMap.colorSpace === THREE.NoColorSpace && m.roughnessMap === m.aoMap, "a surface repeats, its colours are colours and its bumps aren't");
  // as the map of another material it lends that its pictures, and what's said beside it holds
  const named0 = new THREE.Texture(), told0 = console.warn; let warned = 0; console.warn = () => { warned++; };
  const lent = new THREE.MeshStandardMaterial({ map: air.surface("assets/ground", 12, 6, 3), roughness: .4 }), flat = new THREE.MeshBasicMaterial({ map: air.surface("assets/ground", 4, 4, 2) }), bumps = new THREE.MeshStandardMaterial({ normalMap: m, aoMap: null }), asEver = new THREE.MeshStandardMaterial({ map: m.map }), mine = new THREE.MeshStandardMaterial({ map: m, normalMap: named0 });
  console.warn = told0;
  T.assert(lent.map.isTexture && lent.map.repeat.x === 4 && lent.normalMap.isTexture && lent.roughnessMap === lent.aoMap && lent.roughness === .4 && flat.map.isTexture && !("normalMap" in flat && flat.normalMap) && bumps.normalMap === m.normalMap && !bumps.map && !bumps.aoMap && !bumps.roughnessMap && mine.normalMap === named0 && mine.map === m.map && !warned && asEver.map === m.map && !asEver.normalMap && new THREE.MeshStandardMaterial().map === null, "a surface given as a map lends its pictures");
  const named = air.surface("assets/ground.jpg", 4, 4, 2);
  await T.until(() => m.map.image && m.normalMap.image && m.roughnessMap.image && named.map.image, 8000, "its three files are found, with the ending or without");
  scene.remove(crate, table);
  // Files of our own: boxes [wide, high, deep, x, y, z, colour, whether the colour comes from a picture].
  const file = async (boxes) => {
    const bin = [], views = [], accessors = [], materials = [], images = [], primitives = []; let at = 0;
    const put = (a) => { const b = new Uint8Array(a.buffer ? a.buffer.slice(a.byteOffset, a.byteOffset + a.byteLength) : a); views.push({ buffer: 0, byteOffset: at, byteLength: b.length }); bin.push(b, new Uint8Array(-b.length & 3)); at += b.length + (-b.length & 3); return views.length - 1; };
    const list = (a, type, more) => accessors.push({ bufferView: put(a), componentType: type === "SCALAR" ? 5123 : 5126, count: a.length / { SCALAR: 1, VEC2: 2, VEC3: 3 }[type], type, ...more }) - 1;
    for (const [w, h, d, x, y, z, colour, pictured] of boxes) {
      const g = new THREE.BoxGeometry(w, h, d).translate(x, y, z), c = new THREE.Color(colour), pbr = { metallicFactor: 0 };
      if (pictured) {
        const p = document.createElement("canvas"); p.width = p.height = 4; const pen = p.getContext("2d"); pen.fillStyle = colour; pen.fillRect(0, 0, 4, 4);
        images.push({ mimeType: "image/png", bufferView: put(await (await new Promise((ok) => p.toBlob(ok))).arrayBuffer()) }); pbr.baseColorTexture = { index: images.length - 1 };
      } else pbr.baseColorFactor = [c.r, c.g, c.b, 1];
      materials.push({ pbrMetallicRoughness: pbr }); g.computeBoundingBox(); const b = g.boundingBox, a = g.attributes;
      primitives.push({ attributes: { POSITION: list(a.position.array, "VEC3", { min: b.min.toArray(), max: b.max.toArray() }), NORMAL: list(a.normal.array, "VEC3"), TEXCOORD_0: list(a.uv.array, "VEC2") }, indices: list(new Uint16Array(g.index.array), "SCALAR"), material: materials.length - 1 });
    }
    const doc = new TextEncoder().encode(JSON.stringify({ asset: { version: "2.0" }, scene: 0, scenes: [{ nodes: [0] }], nodes: [{ mesh: 0 }], meshes: [{ primitives }], materials, images, textures: images.map((_, source) => ({ source })), accessors, bufferViews: views, buffers: [{ byteLength: at }] })), gap = new Uint8Array(-doc.length & 3).fill(32);
    const words = (...a) => new Uint32Array(a);
    return URL.createObjectURL(new Blob([words(0x46546c67, 2, 28 + doc.length + gap.length + at, doc.length + gap.length, 0x4e4f534a), doc, gap, words(at, 0x4e4942), ...bin]));
  };
  // one that was modelled away from its origin stands on it, as high as asked for or so many times as high as it is
  const away = await file([[1, 0.5, 1, 5, 3, -2, "#a0a0a0"]]), mid = (g) => size(g).getCenter(new THREE.Vector3());
  const tall = await air.glb(away, { height: 2 }), thrice = await air.glb(away, { scale: 3 }), plain = await air.glb(away);
  T.assert([[tall, 2], [thrice, 1.5], [plain, 0.5]].every(([g, h]) => Math.abs(size(g).min.y) < 1e-4 && Math.abs(size(g).max.y - h) < 1e-4 && Math.hypot(mid(g).x, mid(g).z) < 1e-4), `on its own foot, and in the middle: ${[tall, thrice, plain].map((g) => JSON.stringify(size(g)))}`);
  // where a thing stands is as high as most of what's under it, whichever way it's turned, however its ground leans, and
  // though that one's file comes later than its own
  const posts = await file([[2, 0.1, 2, 0, 0.05, 0, "#808080"], [0.2, 0.5, 0.2, 0, 0.25, 0, "#808080"], [0.2, 0.5, 0.7, 0, 0.25, 0.65, "#808080"], [0.2, 0.5, 0.7, 0, 0.25, -0.65, "#808080"]]), beam = await file([[1.5, 0.1, 0.6, 0, 0, 0, "#808080"]]);
  await air.glb(beam); const under = air.glb(posts); under.rotation.set(0.3, 0.4, 1.1); under.position.set(3, 2, 1);
  const lying = [await air.glb(beam, { on: under }), await air.glb(beam, { on: under, turn: Math.PI / 2 })].map((g) => g.position.y.toFixed(3)).join();
  T.assert(lying === "0.100,0.500", `on the board, and along the posts: ${lying}`);
  const table5 = await file([[2, 0.1, 2, 0, 0.05, 0, "#808080"], ...[[0, 0], [0.5, 0.5], [-0.5, 0.5], [0.5, -0.5], [-0.5, -0.5]].map(([x, z]) => [0.2, 0.5, 0.2, x, 0.25, z, "#808080"])]);
  const between = await air.glb(beam, { on: air.glb(table5), turn: Math.PI / 2 });
  T.assert(Math.abs(between.position.y - 0.1) < 1e-4, `between posts at the corners: ${between.position.y.toFixed(3)}`);
  // only what's both bright and coloured gives light, whether its colour is a picture's or not
  const five = await file([[0.8, 0.8, 0.2, -2, 0, 0, "#ffffff", 1], [0.8, 0.8, 0.2, -1, 0, 0, "#950000", 1], [0.8, 0.8, 0.2, 0, 0, 0, "#ff8a20", 1], [0.8, 0.8, 0.2, 1, 0, 0, "#ffffff"], [0.8, 0.8, 0.2, 2, 0, 0, "#ff8a20"]]);
  const [glows, twin] = [await air.glb(five, { shine: 2 }), await air.glb(five, { shine: 2 })], mats = (g) => { const a = []; g.traverse((m) => m.isMesh && a.push(m.material)); return a; };
  T.assert(mats(glows).length === 5 && mats(glows).every((m, i) => m === mats(twin)[i]), "two of a file share what they're made of");
  const night5 = new THREE.Scene(), eye = new THREE.OrthographicCamera(-2.5, 2.5, 0.9, -0.1, 0.1, 10), sheet = new THREE.WebGLRenderTarget(50, 10, { type: THREE.FloatType }), dots = new Float32Array(50 * 10 * 4);
  eye.position.z = 5; night5.add(glows); renderer.setRenderTarget(sheet); renderer.render(night5, eye); renderer.readRenderTargetPixels(sheet, 0, 0, 50, 10, dots); renderer.setRenderTarget(null);
  const reds = [5, 15, 25, 35, 45].map((x) => dots[(5 * 50 + x) * 4]);
  T.assert(reds[2] > 1 && reds[4] > 1 && reds[0] + reds[1] + reds[3] < 0.05, `what shines by itself: ${reds.map((v) => v.toFixed(2))}`);
  // a lamp in a closed thing shines out of it; what stands beside still throws its shadow, and so does what that thing stands on
  const yard = new THREE.Scene(), ground = new THREE.Mesh(new THREE.PlaneGeometry(12, 12).rotateX(-Math.PI / 2), new THREE.MeshStandardMaterial()), post = await file([[0.2, 2, 2, 0, 1, 0, "#808080"]]), pot = await file([[1, 1, 1, 0, 0.5, 0, "#808080"]]), slab = await file([[1.4, 0.2, 1.4, 0, 2.1, 0, "#808080"], [0.1, 2, 0.1, 0, 1, 0, "#808080"]]);
  const pots = [await air.glb(pot, { at: [-3, 0, 0] }), await air.glb(pot, { on: await air.glb(slab, { at: [3, 0, 0] }) })], wall = await air.glb(post, { at: [-1.4, 0, 0] }), over = new THREE.OrthographicCamera(-6, 6, 6, -6, 0.1, 20), above = new THREE.WebGLRenderTarget(60, 60, { type: THREE.FloatType }), seen2 = new Float32Array(60 * 60 * 4);
  ground.receiveShadow = true; over.position.y = 10; over.rotation.x = -Math.PI / 2; yard.add(ground, pots[0], pots[1].parent, wall); const inIt = pots.map((g) => { const l = air.lamp({ at: [0, 0.5, 0], strength: 4, bulb: false, halo: 0, shadow: true, light: true }); g.add(l); return l; });
  const lights = (n) => { inIt.forEach((l, i) => { l.userData.light.visible = i === n; l.userData.light.castShadow = true; }); renderer.setRenderTarget(above); renderer.render(yard, over); renderer.readRenderTargetPixels(above, 0, 0, 60, 60, seen2); renderer.setRenderTarget(null); return (x, z) => seen2[(Math.round(29.5 - z * 5) * 60 + Math.round(29.5 + x * 5)) * 4]; };
  const shadowed = renderer.shadowMap.enabled; renderer.shadowMap.enabled = true;
  const by0 = lights(0), alone = [by0(-3, 2), by0(-5, 0), by0(-1.2, 0)], by1 = lights(1), high2 = [by1(3, 1.2), by1(3, 4)]; renderer.shadowMap.enabled = shadowed;
  T.assert(alone[0] > 0.1 && alone[1] > 0.1 && alone[2] < 0.02, `a lamp in a pot shines out of it, and right behind the wall beside it's dark: ${alone.map((v) => v.toFixed(2))}`);
  T.assert(high2[0] < 0.02 && high2[1] > 0.02, `and the table under it has its shadow: ${high2.map((v) => v.toFixed(2))}`);
  // what can't be loaded is said
  const say = console.error, bad = []; console.error = (x) => bad.push(String(x));
  const none = await air.glb(URL.createObjectURL(new Blob(["no model"]))); air.surface("data:image/png;base64,AAAA#x", 1, 1, 1);
  await T.until(() => bad.length > 3, 8000, "it says so of each file"); console.error = say;
  T.assert(none.isGroup && bad.every((x) => x.includes("couldn't be loaded")), `what can't be loaded: ${bad}`);
  // dust is as thick in a room as in a hall, and never larger than dust
  const dust = (o) => air.particles("dust", o), many = (p) => p.geometry.instanceCount ?? p.geometry.attributes.aR.count, room = dust({ area: [7, 3, 6], count: 900, size: 0.05 }), hall = dust({ area: [20, 10, 20] });
  T.assert(many(room) < 200 && many(hall) === 700 && room.material.uniforms.uSize.value < 0.014, `dust: ${many(room)} in a room, ${many(hall)} in a hall`);
}

// A lamp's strength reaches its light; another size is followed.
const l = air.lamp({ strength: 1 });
scene.add(l);
air.tick(3);
const one = l.userData.light.intensity;
l.strength = 3;
air.tick(3);
T.assert(Math.abs(l.userData.light.intensity / one - 3) < 0.01, "a lamp's strength reaches its light");
scene.remove(l);
// What was put somewhere with `at` is moved by that word too (four of five pages wrote lamp.at[1] = y and broke in every picture).
for (const [name, m] of Object.entries({ lamp: air.lamp({ at: [1, 2, 3] }), glow: air.glow({ at: [1, 2, 3] }), mist: air.mist({ at: [1, 2, 3] }), beam: air.beam({ at: [1, 2, 3] }), fire: air.fire({ at: [1, 2, 3] }), particles: air.particles("dust", { at: [1, 2, 3] }) })) {
  m.at[1] = 7;
  T.assert(m.position.y === 7 && m.at[1] === 7 && [...m.at].join() === "1,7,3" && m.at.length === 3, name + ": at[1] moves it");
  m.at = [4, 5, 6];
  m.at[0] = "nowhere";
  T.assert(m.position.toArray().join() === "4,5,6", name + ": at moves it");
}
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
T.assert((await Air()) === air && (await Air(THREE)) === air && Air.sky === air.sky && Object.keys(air).length === 17 && Object.keys(air).every((k) => Air[k] === air[k]), "await Air, await Air(THREE), Air.sky");
// One that's used without having been taken out of it is there all the same, unless the page has something of that name; and
// a name it doesn't have is told with those it has.
T.assert(window.surface === air.surface && window.fire === air.fire && air.flame === air.fire, "its pieces are on window, and a flame is a fire");
const pond = document.createElement("i");
pond.id = "water";
document.body.append(pond);
T.assert(window.water === pond, "the page's own element goes first");
pond.remove();
window.sky = 5;
T.assert(window.sky === 5 && air.sky !== 5, "and so does what it puts there");
let has = "";
try { air.candles({}); } catch (e) { has = e.message; }
T.assert(has.startsWith("air-kit.js has no candles. It has tick, sky, glow, ") && !("then" in air), has);
T.assert(THREE.ShaderChunk.lights_pars_begin.includes("+ .3 * min( decayExponent"), "a lamp is as wide as a lantern");
delete window.mist;
window.beam = 7; // the page's own, there before the kit is
const loaded = Air, tag = document.createElement("script");
await new Promise((done) => { tag.src = "air-kit.js"; tag.onload = done; document.head.append(tag); });
let said = "";
try { const { mist } = Air; mist(); } catch (e) { said = e.message; }
window.Air = loaded;
let early = "";
try { window.mist({}); } catch (e) { early = e.message; }
T.assert(early === said && window.beam === 7, `${early} ${window.beam}`);
T.assert(said === "Air.mist isn't there yet. Write this first: const { mist } = await Air;", said);
return "boat afloat, water mirrors, " + Object.keys(ways).length + " pieces drawn, " + renderer.info.programs.length + " shaders";
