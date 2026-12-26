// Does something hide the picture of a page's 3D scene from right before the camera (page_wedged.go)? The scene's triangles
// are drawn small, 96 × 54, without the graphics chip: which thing is seen at each point, and how far away it is. Then it's
// counted how much of the picture is something much nearer than the scene's things usually are, a floor seen from close
// above left out: that's how a rat sees a street.
(() => {
  const k = window.__chimeraThree; if (!k || !k.seen || !k.seen.size) return "{}";
  const views = []; for (const [scene, all] of k.seen) for (const [camera, v] of all) views.push({ scene, camera, ...v });
  const last = Math.max(...views.map((v) => v.at)), main = views.filter((v) => last - v.at < 2500).sort((a, b) => (a.aside ? 1 : 0) - (b.aside ? 1 : 0) || (b.camera.isPerspectiveCamera ? 1 : 0) - (a.camera.isPerspectiveCamera ? 1 : 0) || b.tris - a.tris)[0];
  if (!main || !main.camera.isPerspectiveCamera) return "{}";
  const { scene, camera } = main, began = performance.now(), W = 96, H = 54, num = (x) => +(+x).toPrecision(Math.abs(x) < 1 ? 2 : 3);
  const mat = (o) => (Array.isArray(o.material) ? o.material[0] : o.material) || {}, called = (o) => { let n = ""; for (let e = o, i = 0; e && !n && i < 4 && e !== scene; e = e.parent, i++) n = e.name || ""; return n ? "`" + n.slice(0, 40) + "`" : "an unnamed " + (o.geometry.type || o.type); };
  const mul = (a, b) => { const o = new Array(16); for (let c = 0; c < 4; c++) for (let w = 0; w < 4; w++) o[c * 4 + w] = a[w] * b[c * 4] + a[4 + w] * b[c * 4 + 1] + a[8 + w] * b[c * 4 + 2] + a[12 + w] * b[c * 4 + 3]; return o; };
  const at = (m, x, y, z) => [m[0] * x + m[4] * y + m[8] * z + m[12], m[1] * x + m[5] * y + m[9] * z + m[13], m[2] * x + m[6] * y + m[10] * z + m[14]];
  // Where the graphics chip moves its corners, nobody here knows where a thing is; and what's drawn from its inside is a sky, or the room.
  const bent = (m) => !!(m.displacementMap || m.positionNode) || /transformed|_vertex/.test(m.onBeforeCompile || "") || !!m.isShaderMaterial && /\.\w+\s*[-+*]?=(?!=)|position\s*[-+*]\s*\w/.test(m.vertexShader || "") || !!m.isShaderMaterial && !/model(View)?Matrix/.test(m.vertexShader || "");
  const solid = (o) => { const m = mat(o); return !bent(m) && m.side !== 1 && m.depthTest !== false && !o.isSkinnedMesh && m.visible !== false && m.colorWrite !== false && m.blending !== 2 && !(m.transparent && (m.opacity < .5 || m.depthWrite === false)); };
  const V = camera.matrixWorldInverse.elements, P = camera.projectionMatrix.elements, C = camera.matrixWorld.elements, eye = [C[12], C[13], C[14]], near = camera.near || .1;
  const far = new Float32Array(W * H).fill(1e9), who = new Int32Array(W * H).fill(-1), up = new Float32Array(W * H), list = [];
  const draw = (id, p, looks) => { // a triangle as the camera sees it, cut off where the camera begins to see
    const cut = []; for (let i = 0; i < 3; i++) { const a = p[i], b = p[(i + 1) % 3], ia = -a[2] >= near, ib = -b[2] >= near; if (ia) cut.push(a); if (ia !== ib) { const t = (near + a[2]) / (a[2] - b[2]); cut.push([a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t, -near]); } }
    if (cut.length < 3) return; const s = cut.map(([x, y, z]) => [((P[0] * x + P[8] * z) / -z * .5 + .5) * W, (.5 - (P[5] * y + P[9] * z) / -z * .5) * H, 1 / -z]);
    for (let i = 1; i + 1 < s.length; i++) {
      const a = s[0], b = s[i], c = s[i + 1], d = (b[1] - c[1]) * (a[0] - c[0]) + (c[0] - b[0]) * (a[1] - c[1]); if (Math.abs(d) < 1e-9) continue;
      const x0 = Math.max(0, Math.ceil(Math.min(a[0], b[0], c[0]) - .5)), x1 = Math.min(W - 1, Math.floor(Math.max(a[0], b[0], c[0]) - .5)), y0 = Math.max(0, Math.ceil(Math.min(a[1], b[1], c[1]) - .5)), y1 = Math.min(H - 1, Math.floor(Math.max(a[1], b[1], c[1]) - .5));
      for (let y = y0; y <= y1; y++) for (let x = x0; x <= x1; x++) {
        const u = ((b[1] - c[1]) * (x + .5 - c[0]) + (c[0] - b[0]) * (y + .5 - c[1])) / d, v = ((c[1] - a[1]) * (x + .5 - c[0]) + (a[0] - c[0]) * (y + .5 - c[1])) / d; if (u < 0 || v < 0 || u + v > 1) continue;
        const z = 1 / (u * a[2] + v * b[2] + (1 - u - v) * c[2]), q = y * W + x; if (z < far[q]) { far[q] = z; who[q] = id; up[q] = looks; }
      }
    }
  };
  const take = (o) => {
    if (!o.visible) return; const g = o.geometry, p = g && g.attributes && g.attributes.position;
    if (o.isMesh && p && p.count > 2 && solid(o) && performance.now() - began < 1200) {
      const ix = g.index, n = Math.floor((ix ? ix.count : p.count) / 3), side = mat(o).side ?? 0, many = o.isInstancedMesh ? Math.min(o.count, Math.ceil(400000 / n)) : 1, step = Math.max(1, Math.floor(n * many / 1500000)), id = list.push({ o, places: [] }) - 1;
      for (let c = 0; c < many; c++) {
        const w = o.isInstancedMesh ? mul(o.matrixWorld.elements, o.instanceMatrix.array.slice(c * 16, c * 16 + 16)) : o.matrixWorld.elements, m = mul(V, w); if (c < 40) list[id].places.push(w);
        const mirrored = m[0] * (m[5] * m[10] - m[9] * m[6]) - m[4] * (m[1] * m[10] - m[9] * m[2]) + m[8] * (m[1] * m[6] - m[5] * m[2]) < 0;
        for (let t = 0; t < n; t += step) {
          const [a, b, d] = [0, 1, 2].map((e) => { const i = ix ? ix.getX(t * 3 + e) : t * 3 + e; return at(m, p.getX(i), p.getY(i), p.getZ(i)); }), e = b.map((v, i) => v - a[i]), f = d.map((v, i) => v - a[i]);
          const N = [e[1] * f[2] - e[2] * f[1], e[2] * f[0] - e[0] * f[2], e[0] * f[1] - e[1] * f[0]], l = Math.hypot(...N), faces = N[0] * a[0] + N[1] * a[1] + N[2] * a[2] < 0; if (!l || side === 0 && faces === mirrored) continue;
          draw(id, [a, b, d], (C[1] * N[0] + C[5] * N[1] + C[9] * N[2]) / l * (faces ? 1 : -1)); // the last: how much the side that's seen looks upwards
        }
      }
    }
    o.children.forEach(take);
  };
  take(scene); if (list.length < 3) return "{}";
  // How large each is, and how far away its middle.
  for (const x of list) {
    const p = x.o.geometry.attributes.position, b = [1e9, 1e9, 1e9, -1e9, -1e9, -1e9], step = Math.max(1, Math.floor(p.count / 400));
    for (const m of x.places) for (let i = 0; i < p.count; i += step) { const w = at(m, p.getX(i), p.getY(i), p.getZ(i)); for (let c = 0; c < 3; c++) { b[c] = Math.min(b[c], w[c]); b[c + 3] = Math.max(b[c + 3], w[c]); } }
    x.box = b; x.away = Math.hypot(...[0, 1, 2].map((c) => (b[c] + b[c + 3]) / 2 - eye[c]));
  }
  const usual = list.map((x) => x.away).filter(Number.isFinite).sort((a, b) => a - b)[Math.floor(list.length / 2)], close = .05 * usual, seen = new Map(), whole = new Map(); let hides = 0, middle = 0, mids = 0;
  const note = (m, q, mid) => { const id = who[q], x = q % W, y = Math.floor(q / W), t = m.get(id) || { id, n: 0, mid: 0, z: [], up: [1, -1], edge: [0, 0, 0, 0] }; m.set(id, t); t.n++; if (mid) t.mid++; t.z.push(far[q]); t.up = [Math.min(t.up[0], up[q]), Math.max(t.up[1], up[q])]; [y === 0, y === H - 1, x === 0, x === W - 1].forEach((on, i) => { if (on) t.edge[i]++; }); };
  for (let q = 0; q < W * H; q++) {
    const x = q % W, y = Math.floor(q / W), mid = x >= W / 4 && x < W * .75 && y >= H / 4 && y < H * .75; if (mid) mids++; if (who[q] < 0) continue;
    note(whole, q, mid); if (far[q] < close) { note(seen, q, mid); if (mid) middle++; if (up[q] < .5) hides++; }
  }
  let found = null, all = 0; if (hides >= .3 * W * H && middle >= .5 * mids) { found = [...seen.values()].sort((a, b) => b.n - a.n).slice(0, 3).filter((t, i) => !i || t.n > .05 * W * H); for (const t of seen.values()) all += t.n; }
  // Or a wall a few steps away: one flat side that goes right across the picture and takes up most of its middle.
  if (!found) for (const t of whole.values()) if (t.mid >= .5 * mids && t.up[1] - t.up[0] < .1 && Math.abs(t.up[0]) < .6 && t.z.sort((a, b) => a - b)[t.n >> 1] < .25 * usual && (Math.min(t.edge[0], t.edge[1]) > .1 * W || Math.min(t.edge[2], t.edge[3]) > .1 * H)) { found = [t]; all = t.n; }
  if (!found) return "{}";
  return JSON.stringify({ share: num(all / W / H), usual: num(usual), eye: eye.map(num), things: found.map((t) => { const b = list[t.id].box; return { what: called(list[t.id].o), size: [b[3] - b[0], b[4] - b[1], b[5] - b[2]].map(num), at: [0, 1, 2].map((c) => num((b[c] + b[c + 3]) / 2)), away: num(Math.min(...t.z)) }; }) });
})()
