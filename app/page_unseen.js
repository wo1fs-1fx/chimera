// Which of the 3D models that a page placed with the kit of /atmosphere does its camera see (page_unseen.go)? The scene is
// drawn once more, small, each thing in a colour of its own that says which it is. For those that aren't in the picture it's
// said where they are: behind the camera, beside the picture, or behind what. And it's drawn from other places as well, so
// that it can be told from where they'd show.
(async () => {
  const k = window.__chimeraThree; if (!k || !k.seen || !k.seen.size) return "{}";
  const views = []; for (const [scene, all] of k.seen) for (const [camera, v] of all) views.push({ scene, camera, ...v });
  const last = Math.max(...views.map((v) => v.at)), main = views.filter((v) => last - v.at < 2500).sort((a, b) => (a.aside ? 1 : 0) - (b.aside ? 1 : 0) || (b.camera.isPerspectiveCamera ? 1 : 0) - (a.camera.isPerspectiveCamera ? 1 : 0) || b.tris - a.tris)[0];
  if (!main || !main.camera.isPerspectiveCamera || !main.r.getRenderTarget || !main.r.shadowMap) return "{}";
  const { scene, camera, r } = main, things = [], num = (x) => +(+x).toFixed(Math.abs(x) < 10 ? 1 : 0), wait = (ms) => new Promise((ok) => setTimeout(ok, ms));
  scene.traverse((o) => { if (o.isGroup && o.userData.here && typeof o.userData.here.then === "function") things.push(o); });
  if (things.length < 3) return "{}";
  // Once all of them are there, and only if the camera keeps still.
  const all = await Promise.race([Promise.all(things.map((t) => t.userData.here)).then(() => true), wait(9000)]), look = () => { const e = camera.matrixWorld.elements; return [e[12], e[13], e[14], -e[8], -e[9], -e[10]]; };
  const from = look(); await wait(900); const to = look();
  if (!all || !to.every(Number.isFinite) || Math.hypot(to[0] - from[0], to[1] - from[1], to[2] - from[2]) > .15 || from[3] * to[3] + from[4] * to[4] + from[5] * to[5] < .9994) return "{}";
  let THREE; try { THREE = await import("three"); } catch (e) { return "{}"; }
  const said = [console.error, console.warn]; console.error = console.warn = () => {}; // what three.js says of this isn't the page's
  const undo = [], set = (o, key, v) => { const was = o[key]; undo.push(() => { o[key] = was; }); o[key] = v; };
  try {
    const W = 320, H = Math.max(80, Math.min(640, Math.round(W / (camera.aspect || 1.6)))), meshes = [], made = [], of = new Map(things.map((t, i) => [t, i]));
    const thingOf = (o) => { let p = o; while (p && !of.has(p)) p = p.parent; return p ? of.get(p) : -1; };
    const box = new THREE.Box3(), called = (o) => { let n = ""; for (let e = o, i = 0; e && !n && i < 4 && e !== scene; e = e.parent, i++) n = e.name || ""; box.setFromObject(o); const s = box.getSize(new THREE.Vector3()); return (n ? "`" + n.slice(0, 40) + "`" : "an unnamed " + (o.geometry && o.geometry.type || o.type)) + ", " + [s.x, s.y, s.z].map(num).join(" × ") + " units"; };
    scene.updateMatrixWorld(true); camera.updateMatrixWorld();
    scene.traverse((o) => {
      if (!(o.isMesh || o.isPoints || o.isLine || o.isSprite)) return;
      const m = (Array.isArray(o.material) ? o.material[0] : o.material) || {}, hides = o.isMesh && m.visible !== false && m.colorWrite !== false && m.depthWrite !== false && m.depthTest !== false && m.blending !== 2 && !(m.transparent && m.opacity < .5) && !(m.alphaTest > 0);
      set(o, "onBeforeRender", () => {}); // a water's mirror draws the scene by itself there
      if (!hides) { set(o, "layers", Object.assign(new THREE.Layers(), { mask: 0 })); return; } // mist, glow, dust, a sky; not its children
      const id = meshes.push(o), c = new THREE.MeshBasicMaterial({ fog: false, toneMapped: false, side: m.side === undefined ? 0 : m.side }); c.color.setRGB((id >> 8) / 255, (id & 255) / 255, 0); made.push(c); set(o, "material", c);
    });
    const target = new THREE.WebGLRenderTarget(W, H, { minFilter: 1003, magFilter: 1003 }), buf = new Uint8Array(W * H * 4), into = r.getRenderTarget(), colour = r.getClearColor(new THREE.Color()), alpha = r.getClearAlpha();
    set(scene, "background", null); set(scene, "overrideMaterial", null); set(scene, "fog", null); set(r.shadowMap, "autoUpdate", false); set(r, "autoClear", true); if (r.xr) set(r.xr, "enabled", false); set(k, "quiet", true);
    undo.push(() => { r.setRenderTarget(into); r.setClearColor(colour, alpha); target.dispose(); }); r.setClearColor(0, 0); r.setRenderTarget(target);
    const owner = meshes.map(thingOf), at = (x, y) => { const i = (y * W + x) * 4; return buf[i] * 256 + buf[i + 1]; };
    const points = (cam) => { // of the picture, for each thing
      const n = new Array(things.length).fill(0); r.render(scene, cam); r.readRenderTargetPixels(target, 0, 0, W, H, buf);
      for (let i = 0; i < buf.length; i += 4) { const id = buf[i] * 256 + buf[i + 1]; if (id > 0 && id <= meshes.length && owner[id - 1] >= 0) n[owner[id - 1]]++; } return n;
    };
    const boxes = things.map((t, i) => { const b = new THREE.Box3(); t.traverse((o) => { if (o.isMesh && thingOf(o) === i) b.expandByObject(o); }); return b; });
    const seen = points(camera), out = things.map((t, i) => {
      const f = { name: t.name || "", seen: seen[i] }; if (seen[i] > 2) return f;
      const own = boxes[i]; if (own.isEmpty()) return { ...f, seen: 9 }; // nothing to see, and said elsewhere
      const c = own.getCenter(new THREE.Vector3()), v = c.clone().applyMatrix4(camera.matrixWorldInverse), p = c.clone().project(camera), s = own.getSize(new THREE.Vector3()).length();
      if (!owner.includes(i)) return { ...f, seen: 9 }; // cards with holes, which weren't drawn here
      f.at = c.toArray().map(num);
      if (v.z > 0) return { ...f, where: "behind the camera" };
      if (Math.abs(p.x) > 1 || Math.abs(p.y) > 1) return { ...f, where: Math.abs(p.x) >= Math.abs(p.y) ? (p.x < 0 ? "left of the picture" : "right of the picture") : p.y < 0 ? "below the picture" : "above the picture" };
      const id = at(Math.min(W - 1, Math.floor((p.x + 1) / 2 * W)), Math.min(H - 1, Math.floor((p.y + 1) / 2 * H))), o = id > 0 && meshes[id - 1], by = o ? thingOf(o) : -1;
      if (!o || by === i) return s / -v.z < .02 ? { ...f, where: "too small to be seen from there" } : { ...f, seen: 9 };
      return { ...f, where: "hidden behind " + (by >= 0 && things[by].name ? "`" + things[by].name + "`" : called(o)) };
    });
    // From where would they show? Places round the middle of all the things, as near and as high as the camera stands and a
    // bit nearer, further and higher (never above most things, nor looking down steeply: that shows all, and is no picture),
    // each looking at the middle of all or of those that are missed: first by where the things lie, then the best of them drawn.
    const views = [], lost = out.map((x, i) => x.where ? i : -1).filter((i) => i >= 0), whole = boxes.map((b, i) => b.isEmpty() ? -1 : i).filter((i) => i >= 0);
    if (lost.length) {
      const V = THREE.Vector3, mid = (list) => list.reduce((a, i) => a.add(boxes[i].getCenter(new V())), new V()).divideScalar(list.length), C = mid(whole), U = mid(lost), eye = new V(to[0], to[1], to[2]);
      const low = Math.min(...whole.map((i) => boxes[i].min.y)), far = Math.hypot(eye.x - C.x, eye.z - C.z), turn = Math.atan2(eye.x - C.x, eye.z - C.z), high = Math.max(eye.y - low, 0), tops = whole.map((i) => boxes[i].max.y - low).sort((a, b) => a - b), most = Math.max(high, tops[Math.floor(tops.length * .75)] * 1.15), down = Math.max(.44, Math.asin(Math.min(1, -to[4])) + .05), room = whole.reduce((b, i) => b.union(boxes[i]), new THREE.Box3()), within = (p) => p.x > room.min.x && p.x < room.max.x && p.z > room.min.z && p.z < room.max.z, tries = [], cam = camera.clone(), t0 = performance.now(), v = new V();
      const spread = Math.max(...whole.map((i) => { const c = boxes[i].getCenter(v); return Math.hypot(c.x - C.x, c.z - C.z); })); cam.up.set(0, 1, 0);
      const stand = (at, aim) => { cam.position.copy(at); cam.lookAt(aim); cam.updateMatrixWorld(true); cam.matrixWorldInverse.copy(cam.matrixWorld).invert(); };
      for (const d of [0, 20, -20, 40, -40, 65, -65, 90, -90, 120, -120, 150, -150, 180]) for (const k of [1, .75, 1.3]) for (const h of [1, 1.4]) for (const aim of [C, U]) {
        const a = turn + d * Math.PI / 180, l = Math.max(far, spread * .5) * k, p = new V(C.x + Math.sin(a) * l, low + Math.min(most, Math.max(high, spread * .1) * h), C.z + Math.cos(a) * l);
        if (boxes.some((b) => !b.isEmpty() && b.distanceToPoint(p) < spread * .02) || Math.atan2(p.y - aim.y, Math.hypot(p.x - aim.x, p.z - aim.z)) > down) continue; // in something
        stand(p, aim); let n = 0; const kinds = new Set();
        for (const i of whole) { const c = boxes[i].getCenter(v), s = boxes[i].getSize(new V()).length() / c.distanceTo(p); c.project(cam); if (c.z < 1 && Math.abs(c.x) < .9 && Math.abs(c.y) < .9 && s > .03 && !kinds.has(things[i].name)) { kinds.add(things[i].name); n += lost.includes(i) ? 1.5 : 1; } }
        const out = within(eye) && !within(p); // behind a wall of the room, which may not be drawn from there
        tries.push({ d, p, aim, out, n: n - p.distanceTo(eye) / (spread + 1) - (out ? 2 : 0) });
      }
      // The best of each side in turn, since what hides a thing on one of them can't be known before it's drawn.
      const sides = new Map(); for (const t of tries.sort((a, b) => b.n - a.n)) { t.turn = sides.get(t.d) || 0; sides.set(t.d, t.turn + 1); }
      for (const t of tries.sort((a, b) => a.turn - b.turn || b.n - a.n).slice(0, 40)) {
        if (performance.now() - t0 > 3000) break;
        stand(t.p, t.aim); const n = points(cam), kinds = {}; let near = t.out ? 1 : 0;
        for (const i of whole) if (!owner.includes(i)) { const c = boxes[i].getCenter(v).project(cam); if (c.z < 1 && Math.abs(c.x) < 1 && Math.abs(c.y) < 1) n[i] = 9; } // cards again
        n.forEach((x, i) => { const s = things[i].name; if (x && s) kinds[s] = (kinds[s] || 0) + x; if (x > W * H * .02 && boxes[i].distanceToPoint(t.p) < .25 * t.p.distanceTo(t.aim)) near++; });
        views.push({ at: t.p.toArray().map(num), to: t.aim.toArray().map(num), seen: kinds, near });
      }
    }
    return JSON.stringify({ eye: to.slice(0, 3).map(num), way: to.slice(3).map((x) => +x.toFixed(2)), things: out, views, all: W * H });
  } catch (e) { return "{}"; } finally { for (const f of undo.reverse()) try { f(); } catch (e) {} [console.error, console.warn] = said; }
})()
