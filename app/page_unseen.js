// Which of the 3D models that a page placed with the kit of /atmosphere does its camera see (page_unseen.go)? The scene is
// drawn once more, small, each thing in a colour of its own that says which it is. For those that aren't in the picture it's
// said where they are: behind the camera, beside the picture, or behind what. Then each is put where the picture has room
// for it, and the scene is drawn from other places too, so that it can be told what would help: all of that is tried out.
(async () => {
  const k = window.__chimeraThree; if (!k || !k.seen || !k.seen.size) return "{}";
  const views = []; for (const [scene, all] of k.seen) for (const [camera, v] of all) views.push({ scene, camera, ...v });
  const last = Math.max(...views.map((v) => v.at)), main = views.filter((v) => last - v.at < 2500).sort((a, b) => (a.aside ? 1 : 0) - (b.aside ? 1 : 0) || (b.camera.isPerspectiveCamera ? 1 : 0) - (a.camera.isPerspectiveCamera ? 1 : 0) || b.tris - a.tris)[0];
  if (!main || !main.camera.isPerspectiveCamera || !main.r.getRenderTarget || !main.r.shadowMap) return "{}";
  const { scene, camera, r } = main, things = [], num = (x) => +(+x).toFixed(Math.abs(x) < 10 ? 1 : 0), cm = (x) => +(+x).toFixed(2), wait = (ms) => new Promise((ok) => setTimeout(ok, ms));
  scene.traverse((o) => { if (o.isGroup && o.userData.here && typeof o.userData.here.then === "function") things.push(o); });
  if (things.length < 3) return "{}";
  // Once all of them are there, and only if the camera keeps still.
  const all = await Promise.race([Promise.all(things.map((t) => t.userData.here)).then(() => true), wait(9000)]), look = () => { const e = camera.matrixWorld.elements; return [e[12], e[13], e[14], -e[8], -e[9], -e[10]]; };
  const from = look(); await wait(900); const to = look();
  if (!all || !to.every(Number.isFinite) || Math.hypot(to[0] - from[0], to[1] - from[1], to[2] - from[2]) > .15 || from[3] * to[3] + from[4] * to[4] + from[5] * to[5] < .9994) return "{}";
  let THREE; try { THREE = await import("three"); } catch (e) { return "{}"; }
  const said = [console.error, console.warn]; console.error = console.warn = () => {}; // what three.js says of this isn't the page's
  const undo = [() => scene.updateMatrixWorld(true)], set = (o, key, v) => { const was = o[key]; undo.push(() => { o[key] = was; }); o[key] = v; };
  try {
    const W = 320, H = Math.max(80, Math.min(640, Math.round(W / (camera.aspect || 1.6)))), meshes = [], made = [], of = new Map(things.map((t, i) => [t, i]));
    const thingOf = (o) => { let p = o; while (p && !of.has(p)) p = p.parent; return p ? of.get(p) : -1; };
    const box = new THREE.Box3(), called = (o) => { let n = ""; for (let e = o, i = 0; e && !n && i < 4 && e !== scene; e = e.parent, i++) n = e.name || ""; box.setFromObject(o); const s = box.getSize(new THREE.Vector3()); return (n ? "`" + n.slice(0, 40) + "`" : "an unnamed " + (o.geometry && o.geometry.type || o.type)) + ", " + [s.x, s.y, s.z].map(num).join(" × ") + " units"; };
    scene.updateMatrixWorld(true); camera.updateMatrixWorld(); const wet = new Set(); // a mirror, or water, is no ground
    scene.traverse((o) => {
      if (o.isMesh && Object.hasOwn(o, "onBeforeRender")) wet.add(o);
      if (!(o.isMesh || o.isPoints || o.isLine || o.isSprite)) return;
      const m = (Array.isArray(o.material) ? o.material[0] : o.material) || {}, hides = o.isMesh && m.visible !== false && m.colorWrite !== false && m.depthWrite !== false && m.depthTest !== false && m.blending !== 2 && !(m.transparent && m.opacity < .5) && !(m.alphaTest > 0);
      set(o, "onBeforeRender", () => {}); // a water's mirror draws the scene by itself there
      if (!hides) { set(o, "layers", Object.assign(new THREE.Layers(), { mask: 0 })); return; } // mist, glow, dust, a sky; not its children
      const id = meshes.push(o), c = new THREE.MeshBasicMaterial({ fog: false, toneMapped: false, side: m.side === undefined ? 0 : m.side }); c.color.setRGB((id >> 8) / 255, (id & 255) / 255, 0); made.push(c); set(o, "material", c);
    });
    const target = new THREE.WebGLRenderTarget(W, H, { minFilter: 1003, magFilter: 1003 }), buf = new Uint8Array(W * H * 4), into = r.getRenderTarget(), colour = r.getClearColor(new THREE.Color()), alpha = r.getClearAlpha();
    set(scene, "background", null); set(scene, "overrideMaterial", null); set(scene, "fog", null); set(r.shadowMap, "autoUpdate", false); set(r, "autoClear", true); if (r.xr) set(r.xr, "enabled", false); set(k, "quiet", true);
    undo.push(() => { r.setRenderTarget(into); r.setClearColor(colour, alpha); target.dispose(); }); r.setClearColor(0, 0); r.setRenderTarget(target);
    const owner = meshes.map(thingOf), at = (x, y) => { const i = (y * W + x) * 4; return buf[i] * 256 + buf[i + 1]; }, at2 = (p) => at(Math.min(W - 1, Math.floor((p.x + 1) / 2 * W)), Math.min(H - 1, Math.floor((p.y + 1) / 2 * H)));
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
      f.at = t.position.toArray().map(cm); f.on = t.userData.stands ? t.userData.stands.name || "what it stands on" : ""; // as its at in the page: in what it was put into, or on
      if (v.z > 0) return { ...f, where: "behind the camera" };
      if (Math.abs(p.x) > 1 || Math.abs(p.y) > 1) return { ...f, where: Math.abs(p.x) >= Math.abs(p.y) ? (p.x < 0 ? "left of the picture" : "right of the picture") : p.y < 0 ? "below the picture" : "above the picture" };
      const id = at2(p), o = id > 0 && meshes[id - 1], by = o ? thingOf(o) : -1;
      if (!o || by === i) return s / -v.z < .02 ? { ...f, where: "too small to be seen from there" } : { ...f, seen: 9 };
      return { ...f, where: "hidden behind " + (by >= 0 && things[by].name ? "`" + things[by].name + "`" : called(o)) };
    });
    // From where would they show? First from where the camera stands, turned a little or a step back; then from places round
    // the middle of the things, about as near and as high as it is now (never above most things, nor looking down steeply:
    // that shows all, and is no picture), each looking at the middle or at those that are missed. What lies far out, like a
    // lighthouse behind a market, counts for nothing there: medians.
    const views = [], lost = out.map((x, i) => x.where ? i : -1).filter((i) => i >= 0), whole = boxes.map((b, i) => b.isEmpty() ? -1 : i).filter((i) => i >= 0);
    if (lost.length) {
      const V = THREE.Vector3, at = boxes.map((b) => b.getCenter(new V())), median = (l) => l.sort((a, b) => a - b)[l.length >> 1], mid = (list) => new V(...["x", "y", "z"].map((k) => median(list.map((i) => at[i][k]))));
      const C = mid(whole), U = mid(lost), eye = new V(to[0], to[1], to[2]), way = new V(to[3], to[4], to[5]), wide = Math.max(median(whole.map((i) => Math.hypot(at[i].x - C.x, at[i].z - C.z))), .01), far = Math.hypot(eye.x - C.x, eye.z - C.z);
      const low = Math.min(...whole.map((i) => boxes[i].min.y)), high = Math.max(eye.y - low, wide * .15), most = Math.max(high, median(whole.map((i) => boxes[i].max.y - low)) * 1.6), down = Math.max(.44, Math.asin(Math.min(1, -to[4])) + .05);
      const room = whole.reduce((b, i) => b.union(boxes[i]), new THREE.Box3()), within = (p) => p.x > room.min.x && p.x < room.max.x && p.z > room.min.z && p.z < room.max.z, tries = [], cam = camera.clone(), v = new V(); cam.up.set(0, 1, 0);
      const stand = (p, aim) => { cam.position.copy(p); cam.lookAt(aim); cam.updateMatrixWorld(true); cam.matrixWorldInverse.copy(cam.matrixWorld).invert(); };
      const add = (d, p, aim) => {
        if (p.distanceTo(eye) > .01 && boxes.some((b) => !b.isEmpty() && b.distanceToPoint(p) < wide * .05) || Math.atan2(p.y - aim.y, Math.hypot(p.x - aim.x, p.z - aim.z)) > down) return; // in something
        stand(p, aim); let n = 0; const kinds = new Set();
        for (const i of whole) { const s = boxes[i].getSize(v).length() / at[i].distanceTo(p); v.copy(at[i]).project(cam); if (v.z < 1 && Math.abs(v.x) < .9 && Math.abs(v.y) < .9 && s > .03 && !kinds.has(things[i].name)) { kinds.add(things[i].name); n += lost.includes(i) ? 1.5 : 1; } }
        const out = within(eye) && !within(p); // behind a wall of the room, which may not be drawn from there
        tries.push({ d, p, aim, out, n: n - p.distanceTo(eye) / (wide + 1) - (out ? 2 : 0) });
      };
      const deep = Math.max(far, wide);
      // Has the picture room for what's missed? What stands on something stays on it, what hangs in the air stays as high, and
      // the rest goes on the ground one sees. It's put there and drawn: it has to show, and mustn't hide anything else.
      const back = [], began = performance.now(), spent = () => performance.now() - began > 2200, side = new V(-way.z, 0, way.x).normalize(), flat = new V(way.x, 0, way.z).normalize(), ray = new THREE.Raycaster(), below = new V(0, -1, 0);
      const size = boxes.map((b) => b.getSize(new V())), over = (b, p) => p.x > b.min.x && p.x < b.max.x && p.z > b.min.z && p.z < b.max.z;
      // Where a thing is within its box, seen from above, and between which heights: there's room inside a fence and under a tree.
      const N = 12, fills = boxes.map((b, i) => {
        const lo = new Float32Array(N * N).fill(1e9), hi = new Float32Array(N * N).fill(-1e9), one = new THREE.Box3(), m = new THREE.Matrix4(), cell = (x, k) => Math.max(0, Math.min(N - 1, Math.floor((x - b.min[k]) / (size[i][k] || 1) * N)));
        const mark = () => { for (let x = cell(one.min.x, "x"); x <= cell(one.max.x, "x"); x++) for (let z = cell(one.min.z, "z"); z <= cell(one.max.z, "z"); z++) { const c = z * N + x; lo[c] = Math.min(lo[c], one.min.y - b.min.y); hi[c] = Math.max(hi[c], one.max.y - b.min.y); } };
        meshes.forEach((o, k) => {
          const g = o.geometry, pos = g && g.attributes.position; if (owner[k] !== i || !pos) return;
          if (o.isInstancedMesh) { if (!g.boundingBox) g.computeBoundingBox(); for (let n = 0; n < o.count; n++) { o.getMatrixAt(n, m); one.copy(g.boundingBox).applyMatrix4(m.premultiply(o.matrixWorld)); mark(); } return; }
          const count = (g.index ? g.index.count : pos.count) / 3, step = Math.max(1, Math.floor(count / 4000)); // of a fine mesh a part of the triangles says it too
          for (let n = 0; n < count; n += step) { one.makeEmpty(); for (let e = 0; e < 3; e++) one.expandByPoint(v.fromBufferAttribute(pos, g.index ? g.index.getX(n * 3 + e) : n * 3 + e).applyMatrix4(o.matrixWorld)); mark(); }
        }); return { lo, hi };
      });
      const inWay = (k, own) => { // does the thing k fill any of this box?
        const b = now[k]; if (!b.intersectsBox(own)) return false; const a = (x, j) => Math.max(0, Math.min(N - 1, Math.floor((x - b.min[j]) / (size[k][j] || 1) * N)));
        for (let x = a(own.min.x, "x"); x <= a(own.max.x, "x"); x++) for (let z = a(own.min.z, "z"); z <= a(own.max.z, "z"); z++) { const c = z * N + x; if (fills[k].lo[c] + b.min.y < own.max.y && fills[k].hi[c] + b.min.y > own.min.y) return true; }
        return false;
      };
      const grounds = [...new Set([...meshes.filter((m, k) => owner[k] < 0 && m.isMesh && !m.isInstancedMesh), ...wet])], cast = (list) => { const h = []; for (const o of list) o.raycast(ray, h); return h.sort((a, b) => a.distance - b.distance)[0]; }, up = (h) => h && h.face && !wet.has(h.object) && Math.abs(v.copy(h.face.normal).transformDirection(h.object.matrixWorld).y) > .8 && h.point, hit = (x, y, list) => { ray.setFromCamera(new THREE.Vector2(x, y), camera); return up(cast(list)); };
      const span = (a, b, n) => Array.from({ length: n }, (_, i) => a + (b - a) * i / (n - 1)), grid = (x0, x1, nx, y0, y1, ny, of) => span(y0, y1, ny).flatMap((y) => spent() ? [] : span(x0, x1, nx).map((x) => of(x, y))).filter(Boolean);
      const base = boxes.map((b, i) => whole.filter((k) => k !== i && over(boxes[k], at[i]) && boxes[k].min.y < b.min.y - size[i].y * .2 && boxes[k].max.y > b.min.y - size[i].y * .2).sort((a, c) => size[a].x * size[a].z - size[c].x * size[c].z)[0]);
      const frame = (p, i) => { // how large it would be in the picture, all of which it has to be in
        const r = Math.max(size[i].x, size[i].z) / 2, x = [], y = []; for (const s of [-r, r]) for (const d of [-r, r]) for (const u of [0, size[i].y]) { v.copy(p).addScaledVector(side, s).addScaledVector(flat, d * .7); v.y += u; v.project(camera); if (v.z > 1) return; x.push(v.x); y.push(v.y); }
        return Math.min(...x) > -.97 && Math.max(...x) < .97 && Math.min(...y) > -.99 && Math.max(...y) < .99 && [(Math.max(...x) - Math.min(...x)) / 2, (Math.max(...y) - Math.min(...y)) / 2];
      };
      const kinds = (n) => n.reduce((m, x, k) => { m[things[k].name] = (m[things[k].name] || 0) + x; return m; }, {}); const now = boxes.map((b) => b.clone()); let ground, before = points(camera);
      for (const i of lost.filter((i) => out.findIndex((x) => x.name === out[i].name) === i && out.every((x) => x.name !== out[i].name || x.where))) {
        if (out[i].along) continue; const c = now[i].getCenter(new V()), foot = c.clone().setY(now[i].min.y), h = size[i].y, r = Math.max(size[i].x, size[i].z) / 2, on = base[i], places = [];
        if (spent()) break;
        if (on !== undefined && before[on]) { // on what it stands on, where that was from the first: what's moved here may not be told
          const b = boxes[on], its = meshes.filter((m, k) => owner[k] === on);
          places.push(grid(b.min.x, b.max.x, 9, b.min.z, b.max.z, 9, (x, z) => { ray.set(new V(x, foot.y + h * .5, z), below); const p = up(cast(its)); return p && Math.abs(p.y - foot.y) < Math.max(h * .2, size[on].y * .08) && p; }));
        }
        ray.set(c, below); const land = on === undefined && cast(grounds);
        if (land && foot.y - land.point.y > Math.max(h * .5, wide * .03)) places.push(grid(-.8, .8, 9, .3, 2, 8, (x, l) => eye.clone().addScaledVector(flat, l * deep).addScaledVector(side, x * l * deep * Math.tan(camera.fov * Math.PI / 360) * camera.aspect).setY(foot.y))); // in the air
        else places.push(ground ||= grid(-.9, .9, 13, -.95, .5, 14, (x, y) => hit(x, y, grounds)));
        const t = things[i], was = t.position.clone(); undo.push(() => { t.position.copy(was); }); const turn = new THREE.Matrix3().setFromMatrix4(t.parent.matrixWorld).invert();
        for (const [n0, list] of places.entries()) {
          const good = [], no = []; if (out[i].spot) break;
          for (const q of list) {
            const p = new V(num(q.x), +q.y.toFixed(2), num(q.z)), f = frame(p, i); if (!f) continue;
            const own = new THREE.Box3(new V(p.x - r * .8, p.y + h * .1, p.z - r * .8), new V(p.x + r * .8, p.y + h * .9, p.z + r * .8)); if (whole.some((k) => k !== i && k !== on && inWay(k, own))) continue;
            good.push({ p, f, n: .5 * Math.abs(Math.log(Math.max(...f) / .22)) + .6 * p.distanceTo(foot) / deep });
          }
          for (const { p, f } of good.sort((a, b) => a.n - b.n)) {
            if (spent() || no.length > 7) break; if (no.some((q) => q.distanceTo(p) < Math.max(r, deep * .08))) continue;
            t.position.copy(was).add(p.clone().sub(foot).applyMatrix3(turn)); t.position.set(...t.position.toArray().map(cm)); const n = points(camera);
            if (n[i] >= Math.max(W * H / 2500, f[0] * f[1] * W * H * .08) && Object.entries(kinds(before)).every(([k, x]) => k === t.name || x < 12 || kinds(n)[k] * 2 >= x)) { out[i].off = !!out[i].on && (places.length < 2 || n0 > 0); out[i].spot = out[i].off ? p.toArray() : t.position.toArray(); before = n; back.push(() => { t.position.copy(was); });
              for (const k of whole) { let o = things[k]; while (o && o !== t) o = o.parent; if (!o) continue; now[k].translate(p.clone().sub(foot)); if (k !== i && out[k].where && n[k] >= W * H / 2500) out[k].along = t.name; } // and what the kit has put on it
              break;
            }
            no.push(p); t.position.copy(was);
          }
        }
      }
      for (const f of back) f(); scene.updateMatrixWorld(true);
      const ahead = eye.clone().addScaledVector(way, deep), level = (p) => p.setY(eye.y);
      for (const [d, p] of [["here", eye], ["back", level(eye.clone().addScaledVector(way, -.25 * deep))], ["left", level(eye.clone().add(new V(way.z, 0, -way.x).multiplyScalar(.3 * deep)))], ["right", level(eye.clone().add(new V(-way.z, 0, way.x).multiplyScalar(.3 * deep)))]])
        for (const aim of [ahead, U, ahead.clone().lerp(U, .5), ahead.clone().lerp(U, .25), C]) add(d, p.clone(), aim);
      for (const d of [0, 20, -20, 40, -40, 65, -65, 90, -90, 120, -120, 150, -150, 180]) for (const k of [1, .75, 1.3]) for (const h of [1, 1.4]) for (const aim of [C, U]) {
        const a = Math.atan2(eye.x - C.x, eye.z - C.z) + d * Math.PI / 180, l = Math.max(far, wide * 1.2) * k; add(d + " " + k, new V(C.x + Math.sin(a) * l, low + Math.min(most, high * h), C.z + Math.cos(a) * l), aim);
      }
      // The best of each side, near and far, since what hides a thing there can't be known before it's drawn.
      const sides = new Map(); for (const t of tries.sort((a, b) => b.n - a.n)) { t.turn = sides.get(t.d) || 0; sides.set(t.d, t.turn + 1); }
      const t0 = performance.now();
      for (const t of tries.sort((a, b) => a.turn - b.turn || b.n - a.n).slice(0, 48)) {
        if (performance.now() - t0 > 2200) break;
        stand(t.p, t.aim); const n = points(cam), kinds = {}; let near = t.out ? 1 : 0;
        for (const i of whole) if (!owner.includes(i)) { v.copy(at[i]).project(cam); if (v.z < 1 && Math.abs(v.x) < 1 && Math.abs(v.y) < 1) n[i] = 9; } // cards again
        n.forEach((x, i) => { const s = things[i].name; if (x && s) kinds[s] = (kinds[s] || 0) + x; if (x > W * H * .02 && boxes[i].distanceToPoint(t.p) < .25 * t.p.distanceTo(t.aim)) near += x > W * H * .08 ? 2 : 1; });
        views.push({ at: t.p.toArray().map(num), to: t.aim.toArray().map(num), seen: kinds, near });
      }
    }
    return JSON.stringify({ eye: to.slice(0, 3).map(num), way: to.slice(3).map((x) => +x.toFixed(2)), things: out, views, all: W * H });
  } catch (e) { return "{}"; } finally { for (const f of undo.reverse()) try { f(); } catch (e) {} [console.error, console.warn] = said; }
})()
