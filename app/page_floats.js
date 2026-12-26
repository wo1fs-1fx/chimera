// What stands on nothing in a page's 3D scene (page_floats.go): things that keep still, touch nothing, and end a little way
// over what's under them. Two things touch when the boxes round them do, which finds too few of them rather than too many.
(async () => {
  const k = window.__chimeraThree; if (!k || !k.seen || !k.seen.size) return "[]";
  const views = []; for (const [scene, all] of k.seen) for (const [camera, v] of all) views.push({ scene, camera, ...v });
  const last = Math.max(...views.map((v) => v.at)), main = views.filter((v) => last - v.at < 2500).sort((a, b) => (a.aside ? 1 : 0) - (b.aside ? 1 : 0) || (b.camera.isPerspectiveCamera ? 1 : 0) - (a.camera.isPerspectiveCamera ? 1 : 0) || b.tris - a.tris)[0];
  if (!main) return "[]";
  const { scene, camera } = main, began = performance.now(), found = [], num = (x) => +(+x).toFixed(Math.abs(x) < 10 ? 2 : 1), fin = (l) => Array.from(l).every(Number.isFinite);
  const mat = (o) => (Array.isArray(o.material) ? o.material[0] : o.material) || {}, called = (o) => { let n = ""; for (let e = o, i = 0; e && !n && i < 4 && e !== scene; e = e.parent, i++) n = e.name || ""; return n ? "`" + n.slice(0, 40) + "`" : "an unnamed " + (o.geometry.type || o.type); };
  const mul = (a, b) => { const o = new Array(16); for (let c = 0; c < 4; c++) for (let w = 0; w < 4; w++) o[c * 4 + w] = a[w] * b[c * 4] + a[4 + w] * b[c * 4 + 1] + a[8 + w] * b[c * 4 + 2] + a[12 + w] * b[c * 4 + 3]; return o; };
  const at = (m, x, y, z) => [m[0] * x + m[4] * y + m[8] * z + m[12], m[1] * x + m[5] * y + m[9] * z + m[13], m[2] * x + m[6] * y + m[10] * z + m[14]], span = (b) => [b[3] - b[0], b[4] - b[1], b[5] - b[2]];
  const places = () => { if (scene.updateMatrixWorld) scene.updateMatrixWorld(); const m = new Map(), look = (o) => { m.set(o, Array.from(o.matrixWorld.elements)); o.children.forEach(look); }; look(scene); return m; };
  const a = places(); await new Promise((ok) => setTimeout(ok, 500)); const b = places();
  const still = (o) => { const p = a.get(o), q = b.get(o); return p && q && p.every((x, i) => Math.abs(x - q[i]) < 1e-4 * (1 + Math.abs(x))); };

  // Where the graphics chip moves its corners (a sea's waves, hills from a picture), nobody here knows where a thing is.
  const bent = (m) => !!(m.displacementMap || m.positionNode) || /transformed|_vertex/.test(m.onBeforeCompile || "") || !!m.isShaderMaterial && /\.\w+\s*[-+*]?=(?!=)|position\s*[-+*]\s*\w/.test(m.vertexShader || "");

  // Every solid thing with the box round it; a glow or a beam isn't one. Of what's drawn many times, each.
  const all = [], solid = (o) => { const m = mat(o); return m.visible !== false && m.colorWrite !== false && m.blending !== 2 && !(m.transparent && (m.opacity < .5 || m.depthWrite === false)); };
  const take = (o) => {
    if (!o.visible) return; const p = o.geometry && o.geometry.attributes && o.geometry.attributes.position;
    if ((o.isMesh || o.isLine) && p && p.count > 1 && !o.isSkinnedMesh && solid(o) && fin(o.matrixWorld.elements)) for (let c = 0, n = o.isInstancedMesh ? Math.min(o.count, 400) : 1; c < n && all.length < 4000; c++) {
      const m = o.isInstancedMesh ? mul(o.matrixWorld.elements, o.instanceMatrix.array.slice(c * 16, c * 16 + 16)) : o.matrixWorld.elements, box = [1e9, 1e9, 1e9, -1e9, -1e9, -1e9], step = Math.max(1, Math.floor(p.count / 3000));
      for (let i = 0; i < p.count; i += step) { const w = at(m, p.getX(i), p.getY(i), p.getZ(i)); for (let x = 0; x < 3; x++) { box[x] = Math.min(box[x], w[x]); box[x + 3] = Math.max(box[x + 3], w[x]); } }
      if (fin(box)) all.push({ o, m, box, line: !!o.isLine, bent: bent(mat(o)), moves: !still(o) });
    }
    o.children.forEach(take);
  };
  take(scene);
  const eye = camera.matrixWorld.elements.slice(12, 15), wide = (b) => { const d = span(b); return Math.max(d[0], d[2]); }, reach = all.map((x) => Math.max(...span(x.box))).sort((x, y) => x - y), far = reach[Math.floor(reach.length * .9)] || 1;
  const list = all.filter((x) => !(mat(x.o).side !== 0 && eye.every((e, i) => e >= x.box[i] && e <= x.box[i + 3]))); // not the sky, or the room, the camera is in
  for (const x of list) { const w = wide(x.box), h = span(x.box)[1]; x.ground = w > 1.5 * far || h < .12 * w && w > .6 * far; }

  // What touches what, and what all of that together stands on.
  const of = list.map((_, i) => i), root = (i) => { while (of[i] !== i) i = of[i] = of[of[i]]; return i; }, order = list.map((_, i) => i).sort((i, j) => list[i].box[0] - list[j].box[0]);
  for (let n = 0; n < order.length; n++) {
    const A = list[order[n]].box, size = Math.max(...span(A));
    for (let l = n + 1; l < order.length; l++) {
      const B = list[order[l]].box; if (B[0] > A[3] + .01 * size + 1e-4) break;
      const s = .01 * Math.min(size, Math.max(...span(B))) + 1e-4; // the smaller one says how near is near
      if (B[0] <= A[3] + s && A[1] <= B[4] + s && B[1] <= A[4] + s && A[2] <= B[5] + s && B[2] <= A[5] + s) of[root(order[n])] = root(order[l]);
    }
  }
  const groups = new Map(); list.forEach((x, i) => { const r = root(i); if (!groups.has(r)) groups.set(r, []); groups.get(r).push(x); });
  const under = (x, y, z, own) => { // the highest surface under a point
    let best = null;
    for (const s of list) {
      if (own.has(s) || s.line || x < s.box[0] || x > s.box[3] || z < s.box[2] || z > s.box[5] || s.box[1] > y) continue;
      const g = s.o.geometry, p = g.attributes.position, ix = g.index, tris = Math.floor((ix ? ix.count : p.count) / 3); if (tris > 60000) continue;
      for (let t = 0; t < tris; t++) {
        const [a, b, c] = [0, 1, 2].map((e) => { const i = ix ? ix.getX(t * 3 + e) : t * 3 + e; return at(s.m, p.getX(i), p.getY(i), p.getZ(i)); }), d = (b[2] - c[2]) * (a[0] - c[0]) + (c[0] - b[0]) * (a[2] - c[2]); if (!d) continue;
        const u = ((b[2] - c[2]) * (x - c[0]) + (c[0] - b[0]) * (z - c[2])) / d, v = ((c[2] - a[2]) * (x - c[0]) + (a[0] - c[0]) * (z - c[2])) / d; if (u < 0 || v < 0 || u + v > 1) continue;
        const h = u * a[1] + v * b[1] + (1 - u - v) * c[1]; if (!best || h > best.h) best = { h, by: s };
      }
    }
    return best;
  };
  const vp = mul(camera.projectionMatrix.elements, camera.matrixWorldInverse.elements), drawn = ([x, y, z]) => { const w = vp[3] * x + vp[7] * y + vp[11] * z + vp[15]; return w > 0 ? [(vp[0] * x + vp[4] * y + vp[8] * z + vp[12]) / w, (vp[1] * x + vp[5] * y + vp[9] * z + vp[13]) / w] : null; };
  const tall = (b) => { const l = [0, 1, 2, 3, 4, 5, 6, 7].map((c) => drawn([b[c & 1 ? 3 : 0], b[c & 2 ? 4 : 1], b[c & 4 ? 5 : 2]])); return l.every(Boolean) ? (Math.max(...l.map((p) => p[1])) - Math.min(...l.map((p) => p[1]))) / 2 : 0; }; // its height as a share of the picture's
  for (const g of groups.values()) {
    if (performance.now() - began > 2500) break;
    if (g.some((x) => x.ground || x.moves)) continue;
    const box = g.reduce((b, x) => b.map((v, i) => (i < 3 ? Math.min : Math.max)(v, x.box[i])), [1e9, 1e9, 1e9, -1e9, -1e9, -1e9]), high = span(box)[1], own = new Set(g), low = [], share = tall(box); if (share < .05) continue;
    for (const x of g) { if (x.box[1] > box[1] + .03 * high || x.line || x.bent) continue; const p = x.o.geometry.attributes.position; for (let i = 0, n = Math.max(1, Math.floor(p.count / 1500)); i < p.count; i += n) { const w = at(x.m, p.getX(i), p.getY(i), p.getZ(i)); if (w[1] <= box[1] + .03 * high) low.push(w); } }
    if (!low.length) continue;
    const feet = []; for (let i = 0; i < 9; i++) feet.push(low[Math.round(i * (low.length - 1) / 8)]);
    feet.push([0, 1, 2].map((i) => i === 1 ? box[1] : feet.reduce((s, p) => s + p[i], 0) / 9));
    const hits = feet.map((p) => { const u = under(p[0], p[1] + 1e-3 * high, p[2], own); return u && { gap: p[1] - u.h, ...u }; }).filter(Boolean).sort((x, y) => x.gap - y.gap);
    if (hits.length < 6 || hits[0].by.bent || hits[0].gap > .25 * high) continue; // over the edge of something, over a sea, or far up in the air
    const foot = drawn(feet[9]); if (!(hits[0].gap / high * share > .01) || !foot || Math.max(Math.abs(foot[0]), Math.abs(foot[1])) > 1) continue; // it stands, or nobody sees that it doesn't
    const big = g.slice().sort((x, y) => span(y.box).reduce((s, v) => s * v, 1) - span(x.box).reduce((s, v) => s * v, 1))[0];
    found.push({ what: called(big.o), n: g.length, size: span(box).map(num), at: [0, 1, 2].map((i) => num((box[i] + box[i + 3]) / 2)), low: num(hits[0].h + hits[0].gap), on: num(hits[0].h), over: called(hits[0].by.o), share: +share.toFixed(2) });
  }
  return JSON.stringify(found.sort((x, y) => y.share - x.share));
})()
