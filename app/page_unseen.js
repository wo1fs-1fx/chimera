// Which of the 3D models that a page placed with the kit of /atmosphere does its camera see (page_unseen.go)? The scene is
// drawn once more, small, each thing in a colour of its own that says which it is. For those that aren't in the picture it's
// said where they are: behind the camera, beside the picture, or behind what.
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
    undo.push(() => { r.setRenderTarget(into); r.setClearColor(colour, alpha); }); r.setClearColor(0, 0); r.setRenderTarget(target); r.render(scene, camera); r.readRenderTargetPixels(target, 0, 0, W, H, buf); target.dispose();
    const seen = new Array(things.length).fill(0), at = (x, y) => { const i = (y * W + x) * 4; return buf[i] * 256 + buf[i + 1]; };
    for (let y = 0; y < H; y++) for (let x = 0; x < W; x++) { const id = at(x, y); if (id > 0 && id <= meshes.length) { const t = thingOf(meshes[id - 1]); if (t >= 0) seen[t]++; } }
    const hiding = new Map(), out = things.map((t, i) => {
      const f = { name: t.name || "", seen: seen[i] }; if (seen[i] > 2) return f;
      const own = new THREE.Box3(); t.traverse((o) => { if (o.isMesh && thingOf(o) === i) own.expandByObject(o); }); if (own.isEmpty()) return { ...f, seen: 9 }; // nothing to see, and said elsewhere
      const c = own.getCenter(new THREE.Vector3()), v = c.clone().applyMatrix4(camera.matrixWorldInverse), p = c.clone().project(camera), s = own.getSize(new THREE.Vector3()).length();
      if (made.length && !meshes.some((o) => thingOf(o) === i)) return { ...f, seen: 9 }; // cards with holes, which weren't drawn here
      if (v.z > 0) return { ...f, where: "behind the camera" };
      if (Math.abs(p.x) > 1 || Math.abs(p.y) > 1) return { ...f, where: Math.abs(p.x) >= Math.abs(p.y) ? (p.x < 0 ? "left of the picture" : "right of the picture") : p.y < 0 ? "below the picture" : "above the picture" };
      const id = at(Math.min(W - 1, Math.floor((p.x + 1) / 2 * W)), Math.min(H - 1, Math.floor((p.y + 1) / 2 * H))), o = id > 0 && meshes[id - 1], by = o ? thingOf(o) : -1;
      if (!o || by === i) return s / -v.z < .02 ? { ...f, where: "too small to be seen from there" } : { ...f, seen: 9 };
      const n = by >= 0 && things[by].name ? "`" + things[by].name + "`" : called(o); hiding.set(n, (hiding.get(n) || 0) + 1); return { ...f, where: "hidden behind " + n };
    });
    return JSON.stringify({ eye: to.slice(0, 3).map(num), way: to.slice(3).map((x) => +x.toFixed(2)), things: out });
  } catch (e) { return "{}"; } finally { for (const f of undo.reverse()) try { f(); } catch (e) {} [console.error, console.warn] = said; }
})()
