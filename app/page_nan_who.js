// What isn't a number in the scene that's drawn now, and the lines that made it so (page_nan.js noted them).
(async () => {
  const k = window.__chimeraThree, w = k && k.wrong; if (!w) return "{}";
  const views = []; for (const [scene, all] of k.seen) for (const [camera, v] of all) views.push({ scene, camera, ...v });
  const last = Math.max(...views.map((v) => v.at)), v = views.filter((v) => last - v.at < 2500).sort((a, b) => (a.aside ? 1 : 0) - (b.aside ? 1 : 0) || (b.camera.isPerspectiveCamera ? 1 : 0) - (a.camera.isPerspectiveCamera ? 1 : 0) || b.tris - a.tris)[0];
  const { scene, camera } = v || {}, REC = w.REC, fine = (x) => { try { return Number.isFinite(Number(x)); } catch (e) { return false; } }, all = (l) => Array.from(l).every(Number.isFinite), out = { things: [] };
  if (v) try { if (scene.updateMatrixWorld && scene.matrixWorldAutoUpdate !== false) scene.updateMatrixWorld(); if (!camera.parent && camera.updateMatrixWorld && camera.matrixWorldAutoUpdate !== false) camera.updateMatrixWorld(); } catch (e) {}
  const files = new Map(), here = location.href.split(/[?#]/)[0];
  const line = async ([u, n, col]) => {
    if (!files.has(u)) files.set(u, fetch(u).then((r) => (r.ok ? r.text() : "")).then((t) => t.split(/\r\n|\n/), () => []));
    const t = (await files.get(u))[n - 1] || "", from = Math.max(0, t.length > 170 ? col - 60 : 0); let f = "";
    if (u.split(/[?#]/)[0] !== here) { const b = here.replace(/[^/]*$/, ""); f = decodeURIComponent(u.startsWith(b) ? u.slice(b.length) : u.replace(/^.*\//, "")).split(/[?#]/)[0]; }
    return { file: f, line: n, text: t.slice(from, from + 170).trim() };
  };
  const tell = async (r) => (r ? { was: r.v, drawn: r.drawn, how: r.how || "", ...(r.of ? { first: r.corner, corners: r.of } : {}), at: await Promise.all(r.at.map(line)) } : {});
  const own = (o) => { // the first of its place, turn and size that went wrong
    const bad = [];
    for (const [part, q, keys] of [["position", o.position, ["x", "y", "z"]], ["rotation", o.rotation, ["_x", "_y", "_z"]], ["quaternion", o.quaternion, ["_x", "_y", "_z", "_w"]], ["scale", o.scale, ["x", "y", "z"]]])
      if (q) for (const key of keys) if (!fine(q[key])) bad.push({ part, key: key.replace("_", ""), now: String(q[key]).slice(0, 24), rec: q[REC] && q[REC][key] });
    if (!bad.length) return null;
    const one = bad.filter((b) => b.rec && b.rec.at.length).sort((a, b) => a.rec.n - b.rec.n)[0] || bad[0];
    return { part: one.part, keys: bad.filter((b) => b.part === one.part).map((b) => b.key), was: one.now, rec: one.rec };
  };
  const camBad = v && (!all(camera.matrixWorld.elements) || !all(camera.projectionMatrix.elements));
  if (camBad) { const p = own(camera), lens = ["fov", "aspect", "near", "far", "zoom", "left", "right", "top", "bottom"].filter((x) => camera[x] !== undefined && !fine(camera[x])); if (p || lens.length) out.things.push({ camera: true, ...(p ? { part: p.part, keys: p.keys, was: p.was } : { lens: lens.map((x) => x + " is " + camera[x]) }), ...(await tell(p && p.rec)) }); }
  const found = [];
  const visit = (o, bad) => {
    if (!o.visible || found.length > 40) return;
    if (!bad && !all(o.matrixWorld.elements)) { bad = true; const p = own(o); if (p) found.push({ p }); }
    const g = o.geometry, a = g && g.attributes && g.attributes.position;
    if (!bad && a && a.count && !o.isSprite) {
      const lost = [0, 0, 0]; let n = 0, first = -1;
      for (let i = 0; i < a.count && i < 1e6; i++) { let hit = false; [a.getX(i), a.getY(i), a.getZ ? a.getZ(i) : 0].forEach((x, e) => { if (!fine(x)) { lost[e]++; hit = true; } }); if (hit) { n++; if (first < 0) first = i; } }
      if (n) found.push({ g, a, n, first, lost });
    }
    for (const c of o.children || []) visit(c, bad);
  };
  if (v) visit(scene, false);
  for (const f of found.slice(0, 2)) {
    if (f.p) out.things.push({ part: f.p.part, keys: f.p.keys, was: f.p.was, ...(await tell(f.p.rec)) });
    else out.things.push({ shape: f.g.type || "BufferGeometry", bad: f.n, axes: ["x", "y", "z"].filter((_, e) => f.lost[e]), made: Object.entries(f.g.parameters || {}).filter(([, x]) => typeof x === "number" && !Number.isFinite(x)).map(([n, x]) => n + " " + x), ...(await tell(f.a[REC] && f.a[REC].corners)), corners: f.a.count, first: f.first });
  }
  if (!out.things.length && w.corner) out.things.push({ gone: true, ...(await tell(w.corner)) });
  out.more = Math.max(0, found.length - 2); return JSON.stringify(out);
})()
