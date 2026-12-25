// Why the picture of a page's 3D scene is black, burnt out or all one colour (page_dark.go). It follows one frame of the
// page's own, draw by draw, and measures what's in the picture after each. Then it draws the scene by itself a few other
// ways: all of it in plain white, without its fog, in more light, without one of its materials. Light is as the numbers in
// a picture say: 0 is black, 1 is white, and an effect's own pictures hold more than that.
(async () => {
  const k = window.__chimeraThree, out = { steps: [] };
  if (!k || !k.seen || !k.seen.size) return "{}";
  const said = [console.error, console.warn]; console.error = console.warn = () => {}; // what three.js says of this isn't the page's
  try {
  const began = performance.now(), hurry = () => performance.now() - began > 4000, W = 320, H = 200;
  const half = new Float32Array(65536); // 16-bit numbers, as three.js's effects keep them
  for (let i = 0; i < 65536; i++) { const e = i >> 10 & 31, f = i & 1023; half[i] = (i & 32768 ? -1 : 1) * (e === 31 ? (f ? NaN : Infinity) : e ? 2 ** (e - 15) * (1 + f / 1024) : 2 ** -14 * f / 1024); }
  const shown = new Float32Array(256); for (let i = 0; i < 256; i++) { const x = i / 255; shown[i] = x <= .04045 ? x / 12.92 : ((x + .055) / 1.055) ** 2.4; } // the screen's

  // grab is how light each point is of what was just drawn into rt, or on the canvas; NaN for one that isn't a number.
  const grab = (r, rt, most) => {
    let w, h, buf, of;
    if (rt) {
      const t = rt.texture || {}; w = rt.width; h = rt.height;
      if (rt.isWebGLCubeRenderTarget || rt.isWebGL3DRenderTarget || rt.isWebGLArrayRenderTarget || (t.format || 1023) !== 1023 || !(w * h > 0)) return null;
      if (t.type === 1016) { buf = new Uint16Array(w * h * 4); of = (x) => half[x]; } else if (t.type === 1015) { buf = new Float32Array(w * h * 4); of = (x) => x; } else if (t.type === 1009) { buf = new Uint8Array(w * h * 4); of = (x) => x / 255; } else return null;
      r.readRenderTargetPixels(rt, 0, 0, w, h, buf);
    } else {
      const gl = r.getContext(); w = gl.drawingBufferWidth; h = gl.drawingBufferHeight; if (!(w * h > 0)) return null;
      buf = new Uint8Array(w * h * 4); gl.readPixels(0, 0, w, h, gl.RGBA, gl.UNSIGNED_BYTE, buf); of = (x) => shown[x];
    }
    const step = Math.max(1, Math.floor(w * h / (most || 64000))), l = new Float32Array(Math.floor((w * h - 1) / step) + 1); let bad = 0;
    for (let i = 0; i < w * h; i++) { const a = of(buf[i * 4]) + of(buf[i * 4 + 1]) + of(buf[i * 4 + 2]); if (a !== a) bad++; }
    for (let i = 0, n = 0; i < w * h; i += step, n++) l[n] = .2126 * of(buf[i * 4]) + .7152 * of(buf[i * 4 + 1]) + .0722 * of(buf[i * 4 + 2]);
    return { l, bad, all: w * h };
  };
  // light is a grab in a few numbers: its middle, the lightest 2% and the lightest thousandth; on: only where that says so.
  const light = (g, on) => {
    if (!g) return null;
    const l = []; let n = 0, sum = 0; for (let i = 0; i < g.l.length; i++) { if (on && !on[i]) continue; n++; const x = Math.min(g.l[i], 1e4); if (x === x) { l.push(x); sum += x; } }
    l.sort((a, b) => a - b); const at = (q) => l.length ? +l[Math.min(l.length - 1, Math.floor(q * l.length))].toPrecision(3) : 0;
    return { mean: +(sum / (l.length || 1)).toPrecision(3), mid: at(.5), top: at(.98), peak: at(.999), bad: g.bad, all: g.all };
  };
  const num = (x) => +(+x).toFixed(Math.abs(x) < 10 ? 1 : 0), mat = (o) => (Array.isArray(o.material) ? o.material[0] : o.material) || {}, drawn = (o) => o.isMesh || o.isPoints || o.isLine || o.isSprite;

  // The scene the page draws the most of, as page_three.go picks it.
  const views = []; for (const [scene, all] of k.seen) for (const [camera, v] of all) views.push({ scene, camera, ...v });
  const last = Math.max(...views.map((v) => v.at)), main = views.filter((v) => last - v.at < 2500).sort((a, b) => (a.aside ? 1 : 0) - (b.aside ? 1 : 0) || (b.camera.isPerspectiveCamera ? 1 : 0) - (a.camera.isPerspectiveCamera ? 1 : 0) || b.tris - a.tris)[0];
  if (!main || !main.r.getContext || !main.r.getRenderTarget) return "{}";
  const { scene, camera, r } = main;

  // Where its picture goes: a canvas may never have been put into the page, or not show there.
  const c = r.domElement; out.loose = !c.isConnected;
  if (!out.loose) {
    const b = c.getBoundingClientRect(), s = getComputedStyle(c); let e = c, dim = 1; for (; e && e.nodeType === 1; e = e.parentElement) dim *= +getComputedStyle(e).opacity;
    out.hidden = !b.width || !b.height ? (s.display === "none" ? "display: none" : "no size") : s.visibility !== "visible" ? "visibility: " + s.visibility : dim < .03 ? "opacity: " + +dim.toFixed(2) : b.right <= 0 || b.bottom <= 0 || b.left >= innerWidth || b.top >= innerHeight ? "it's outside the window" : "";
    out.size = [b.width, b.height, innerWidth, innerHeight].map(Math.round);
    // What lies over the whole of it in one colour, seen through by nobody, whether or not a click goes through it.
    for (const e of document.querySelectorAll("body *")) {
      if (e === c || e.contains(c) || e.tagName === "CANVAS") continue;
      const q = e.getBoundingClientRect(); if (q.left > b.left + b.width * .2 || q.right < b.right - b.width * .2 || q.top > b.top + b.height * .2 || q.bottom < b.bottom - b.height * .2) continue;
      const g = getComputedStyle(e), m = /rgba?\(([^)]+)\)/.exec(g.backgroundColor), a = m ? m[1].split(/[ ,/]+/) : []; if (g.position === "static" || !m || +(a[3] === undefined ? 1 : a[3]) < .9 || +g.opacity < .9 || g.visibility !== "visible") continue;
      out.over = "<" + e.tagName.toLowerCase() + (e.id ? ' id="' + e.id + '"' : e.classList[0] ? ' class="' + e.classList[0] + '"' : "") + "> in " + g.backgroundColor;
    }
  }

  // One frame of the page's own.
  const called = (s) => {
    if (s === scene) return "scene";
    let m = s; if (s.isScene) { const own = []; s.traverse((o) => { if (drawn(o)) own.push(o); }); if (own.length !== 1 || !mat(own[0]).isShaderMaterial) return "a scene of " + own.length; m = own[0]; }
    const x = mat(m), u = Object.entries(x.uniforms || {}).filter(([n]) => !/^(resolution|uResolution|time|uTime)$/.test(n)).slice(0, 8);
    return ((x.name && x.name !== "unspecified" ? x.name : "") + (u.length ? " {" + u.map(([n, v]) => n + (v && typeof v.value === "number" ? " " + +v.value.toPrecision(3) : "")).join(", ") + "}" : "")).trim() || x.type || "a step";
  };
  const steps = out.steps; let targets = [];
  k.trace = (r2, s, cam) => {
    if (steps.length > 63 || hurry()) return;
    const rt = r2.getRenderTarget ? r2.getRenderTarget() : null; if (rt) targets.push(rt);
    const m = light(grab(r2, rt, 20000)); if (m) steps.push({ what: called(s), main: s === scene && cam === camera, glow: !!rt && /^UnrealBloom/.test((rt.texture || {}).name || ""), screen: !rt, ...m });
  };
  await new Promise((ok) => { setTimeout(ok, 1500); let n = 0; const f = () => { if (n++ && steps.some((s) => s.main)) return ok(); if (n === 1) steps.length = 0; if (n < 90) requestAnimationFrame(f); }; requestAnimationFrame(f); });
  k.trace = null;

  // The scene by itself, in a small picture of Chimera's own that holds more than white and what isn't a number.
  const was = { rt: r.getRenderTarget(), clear: r.autoClear, colour: r.autoClearColor, over: scene.overrideMaterial, bg: scene.background, fog: scene.fog };
  let rt = null; const like = main.into || targets[0] || (() => { let m = null; scene.traverse((o) => { if (!m && o.isLight && o.shadow && o.shadow.map) m = o.shadow.map; }); return m; })();
  if (like && like.isWebGLRenderTarget && !like.isWebGLCubeRenderTarget) try { rt = new like.constructor(W, H, { type: 1016, format: 1023, samples: 0 }); } catch (e) {}
  const draw = (ready) => { // as it is, or with what ready changes, which it gives back a way to undo
    let undo = null; k.quiet = true;
    try { undo = ready && ready(); r.setRenderTarget(rt); r.autoClear = r.autoClearColor = true; r.render(scene, camera); return grab(r, rt, W * H); } catch (e) { return null; }
    finally { if (undo) undo(); scene.overrideMaterial = was.over; scene.background = was.bg; scene.fog = was.fog; r.setRenderTarget(was.rt); r.autoClear = was.clear; r.autoClearColor = was.colour; k.quiet = false; }
  };
  const alone = draw(); out.alone = light(alone); out.past = !!rt; // whether what's lighter than white can be told from white
  const things = []; scene.traverseVisible((o) => { if (drawn(o) && o.geometry && o.geometry.attributes && o.geometry.attributes.position) things.push(o); });

  // All of it in plain white: which points of the picture any thing is on. What the camera is inside of (a sky, a room) is left out.
  const cm = camera.matrixWorld.elements, eye = [cm[12], cm[13], cm[14]], spots = [];
  const round = (o) => { // its middle and how far it reaches
    try { const g = o.isInstancedMesh && o.computeBoundingSphere ? o : o.geometry; if (!g.boundingSphere) g.computeBoundingSphere(); const s = g.boundingSphere, m = o.matrixWorld.elements, x = s.center.x, y = s.center.y, z = s.center.z, grow = Math.max(Math.hypot(m[0], m[1], m[2]), Math.hypot(m[4], m[5], m[6]), Math.hypot(m[8], m[9], m[10])); const p = { o, at: [0, 1, 2].map((a) => m[a] * x + m[a + 4] * y + m[a + 8] * z + m[a + 12]), far: s.radius * grow }; return p.at.concat(p.far).every(Number.isFinite) ? p : null; } catch (e) { return null; }
  };
  const sky = new Set(); for (const o of things) { const p = round(o); if (!p) continue; if (!o.isInstancedMesh && Math.hypot(...p.at.map((x, a) => x - eye[a])) < p.far && (mat(o).side === 1 || p.far > 40 && mat(o).depthWrite === false)) sky.add(o); else spots.push(p); }
  const white = (() => { // one of its own materials, made plain; else a shader of ours in the place of one of the page's
    let base = null, glsl = null; for (const o of things) { const m = mat(o); if (!m.clone) continue; if (m.isMeshBasicMaterial) { base = m; break; } if (!base && (m.isMeshStandardMaterial || m.isMeshLambertMaterial || m.isMeshPhongMaterial)) base = m; if (m.isShaderMaterial && !m.isRawShaderMaterial) glsl = m; }
    try {
      if (base) { const m = base.clone(); m.onBeforeCompile = () => {}; m.customProgramCacheKey = () => "chimera"; for (const p of Object.keys(m)) if (/map$/i.test(p)) m[p] = null; if (m.color) m.color.setRGB(1, 1, 1); if (m.emissive) { m.emissive.setRGB(1, 1, 1); m.emissiveIntensity = 1; } if ("transmission" in m) m.transmission = 0; return Object.assign(m, { transparent: false, opacity: 1, alphaTest: 0, side: 2, fog: false, blending: 1, depthTest: true, depthWrite: true, wireframe: false, vertexColors: false, needsUpdate: true }); }
      if (glsl) { const m = glsl.clone(); m.vertexShader = "void main() { vec4 p = vec4(position, 1.0);\n#ifdef USE_INSTANCING\np = instanceMatrix * p;\n#endif\ngl_Position = projectionMatrix * modelViewMatrix * p; gl_PointSize = 2.0; }"; m.fragmentShader = "void main() { gl_FragColor = vec4(1.0); }"; return Object.assign(m, { transparent: false, side: 2, fog: false, blending: 1, depthTest: true, depthWrite: true, needsUpdate: true }); }
    } catch (e) {} return null;
  })();
  let on = null; // the points with something on them
  if (white && alone) {
    const g = draw(() => { scene.overrideMaterial = white; scene.background = null; scene.fog = null; for (const o of sky) o.visible = false; return () => { for (const o of sky) o.visible = true; }; });
    if (g) { on = Array.from(g.l, (x) => x > .5); out.fill = +(on.filter(Boolean).length / on.length).toPrecision(2); out.things = light(alone, on); }
  }

  // Where its things are, seen from the camera.
  if (spots.length) {
    const mid = [0, 1, 2].map((a) => spots.map((p) => p.at[a]).sort((x, y) => x - y)[Math.floor(spots.length / 2)]), far = Math.hypot(...mid.map((x, a) => x - eye[a])), size = spots.map((p) => Math.hypot(...p.at.map((x, a) => x - mid[a])) + p.far).sort((x, y) => x - y)[Math.floor(spots.length * .9)];
    const v = camera.matrixWorldInverse.elements, q = camera.projectionMatrix.elements, inside = spots.filter((p) => { // some of it may be in view
      const [x, y, z] = [0, 1, 2].map((a) => v[a] * p.at[0] + v[a + 4] * p.at[1] + v[a + 8] * p.at[2] + v[a + 12]), w = q[11] ? Math.max(0, -z) : 1; return z < p.far && Math.abs(x) * q[0] <= w + p.far * q[0] && Math.abs(y) * q[5] <= w + p.far * q[5];
    }).length;
    out.place = { all: spots.length, inside, at: mid.map(num), size: num(size), far: num(far), off: far > 0 ? Math.round(Math.acos(Math.max(-1, Math.min(1, -(cm[8] * (mid[0] - eye[0]) + cm[9] * (mid[1] - eye[1]) + cm[10] * (mid[2] - eye[2])) / far / (Math.hypot(cm[8], cm[9], cm[10]) || 1)))) * 180 / Math.PI) : 0, eye: eye.map(num), reach: num(camera.far || 0) };
  }

  const lights = []; scene.traverseVisible((o) => { if (o.isLight && o.intensity > 0) lights.push(o); });
  // Does it look at a wall?  All of it in white again, with no lamp, in a black fog: a point's light says how near it is, and whether the middle of the picture is one flat thing.
  const wall = () => {
    if (!on || !white || !white.color || !out.place) return; // (a shader's own knows no fog)
    const far = out.place.far + out.place.size || 1, black = white.color.clone(), w = rt ? W : r.getContext().drawingBufferWidth, h = rt ? H : r.getContext().drawingBufferHeight, step = Math.max(1, Math.floor(w * h / (W * H))), d = []; black.setRGB(0, 0, 0); let all = 0;
    const g = draw(() => { white.fog = white.needsUpdate = true; scene.overrideMaterial = white; scene.background = null; scene.fog = { isFog: true, name: "", color: black, near: 0, far }; const hid = [...sky, ...lights]; for (const o of hid) o.visible = false; return () => { white.fog = false; white.needsUpdate = true; for (const o of hid) o.visible = true; }; });
    if (!g) return;
    for (let i = 0; i < g.l.length; i++) {
      const at = i * step; if (Math.abs(at % w / w - .5) > .25 || Math.abs(Math.floor(at / w) / h - .5) > .25) continue; all++; if (!on[i]) continue;
      const s = 1 - Math.min(1, Math.max(0, g.l[i])); let a = 0, b = 1; for (let n = 0; n < 14; n++) { const t = (a + b) / 2; if (t * t * (3 - 2 * t) < s) a = t; else b = t; } d.push(a * far); // the fog's own curve, backwards
    }
    d.sort((a, b) => a - b); const q = (x) => d[Math.floor(x * d.length)]; if (d.length > .7 * all && q(.9) < 1.2 * q(.1) && q(.5) < .5 * out.place.size) out.wall = { far: num(q(.5)), share: +(d.length / all).toPrecision(2) };
  };
  const times = (n) => { const all = lights.map((o) => [o, o.intensity]); for (const [o, i] of all) o.intensity = i * n; return () => { for (const [o, i] of all) o.intensity = i; }; };
  const groups = () => { const of = new Map(); for (const o of things) { const m = mat(o); if (!of.has(m)) of.set(m, []); of.get(m).push(o); } return [...of].slice(0, 80); };
  const tell = (m, own) => { // a material and what it's on
    const o = own[0], g = o.geometry, named = own.map((x) => { for (let e = x, i = 0; e && i < 3 && e !== scene; e = e.parent, i++) if (e.name) return e.name; return ""; }).find(Boolean) || m.name || "";
    return { type: m.type || "a material", shape: g.type, name: named.slice(0, 40), n: own.length, points: o.isPoints ? g.attributes.position.count : 0, many: o.isInstancedMesh ? o.count : 0, own: !!m.isShaderMaterial || /shader\w*\.(vertex|fragment)Shader/.test(String(m.onBeforeCompile || "")), added: m.blending === 2 };
  };

  try { // what was measured so far counts, whatever comes of the rest
  const broken = steps.find((s) => s.bad) || (out.alone && out.alone.bad ? out.alone : null);
  if (broken && out.alone && out.alone.bad) { // whose points aren't numbers: without it there are none, or fewer
    out.who = [];
    for (const [m, own] of groups()) {
      if (hurry() || out.who.length > 2) break;
      const g = draw(() => { for (const o of own) o.visible = false; return () => { for (const o of own) o.visible = true; }; }); if (!g || g.bad > out.alone.bad * .5) continue;
      const w = { ...tell(m, own), left: g.bad, corners: 0, flat: 0, nan: 0, loose: 0 }, seen = new Set();
      for (const o of own) {
        const g2 = o.geometry; if (seen.has(g2) || seen.size > 5) continue; seen.add(g2);
        const p = g2.attributes.position, n = g2.attributes.normal; w.corners += p.count;
        for (let i = 0; i < p.count; i++) { if (!Number.isFinite(p.getX(i) + p.getY(i) + p.getZ(i))) w.nan++; else if (n) { const q = n.getX(i) ** 2 + n.getY(i) ** 2 + n.getZ(i) ** 2; if (q !== q) w.nan++; else if (q < 1e-9) w.flat++; } }
        if (g2.index) { const used = new Uint8Array(p.count); for (let i = 0; i < g2.index.count; i++) used[g2.index.getX(i)] = 1; w.loose += p.count - used.reduce((a, b) => a + b, 0); }
      }
      out.who.push(w);
    }
  } else if (on && out.things && out.things.top < .05) { // its things are there, and dark
    wall();
    if (scene.fog) { out.fog = { exp: !!scene.fog.isFogExp2, density: scene.fog.density || 0, near: scene.fog.near || 0, far: scene.fog.far || 0 }; out.clear = light(draw(() => { scene.fog = null; }), on); }
    if (!(out.clear && out.clear.top > .05 && out.clear.top > 4 * out.things.top)) {
      if (lights.length) {
        for (const n of [3, 10, 30, 100, 300]) { if (hurry()) break; const l = light(draw(() => times(n)), on); if (!l) break; out.times = n; out.lit = l; if (l.top > .25) break; }
        const near = (o) => { const m = o.matrixWorld.elements, d = spots.filter((p) => !sky.has(p.o)).map((p) => Math.max(0, Math.hypot(p.at[0] - m[12], p.at[1] - m[13], p.at[2] - m[14]) - p.far)); return d.length ? num(d.sort((a, b) => a - b)[Math.floor(d.length / 2)]) : 0; };
        const kinds = new Map(); for (const o of lights.slice().sort((a, b) => b.intensity - a.intensity)) { const key = o.type + +o.intensity.toPrecision(1) + "|" + (o.distance || 0), was = kinds.get(key); if (was) was.n++; else kinds.set(key, { n: 1, type: o.type, power: +o.intensity.toPrecision(3), ends: o.distance || 0, away: kinds.size < 3 && (o.isPointLight || o.isSpotLight) ? near(o) : 0 }); }
        out.lights = [...kinds.values()].slice(0, 3); out.lamps = lights.length;
        const a = lights[0].clone(false); for (const f of ["isPointLight", "isSpotLight", "isDirectionalLight", "isHemisphereLight", "isRectAreaLight", "isLightProbe"]) a[f] = false; a.isAmbientLight = true; a.castShadow = false; a.color.setRGB(1, 1, 1); a.intensity = 3;
        out.even = light(draw(() => { scene.add(a); return () => scene.remove(a); }), on);
      }
      out.kinds = { all: things.length, metal: 0, glass: 0, black: 0, own: 0, plain: 0 };
      for (const o of things) { const m = mat(o), q = m.color; if (m.isShaderMaterial) out.kinds.own++; else if (m.isMeshBasicMaterial || o.isPoints || o.isLine || o.isSprite) out.kinds.plain++; else if (m.transmission > .5 && !m.envMap && !scene.environment) out.kinds.glass++; else if (m.metalness >= .7 && !m.envMap && !scene.environment) out.kinds.metal++; else if (q && Math.max(q.r, q.g, q.b) < .03 && !(m.emissive && Math.max(m.emissive.r, m.emissive.g, m.emissive.b) > .02)) out.kinds.black++; }
    }
  } else if (out.alone && out.alone.mid > .8) { // that light before any effect: by its background, its lights, or one of its things
    const without = (own) => light(draw(() => { for (const o of own) o.visible = false; return () => { for (const o of own) o.visible = true; }; }));
    const bare = without(things); if (bare && bare.mid > .8) out.bare = bare;
    if (!out.bare && lights.length) for (const n of [.3, .1, .03]) { if (hurry()) break; const l = light(draw(() => times(n))); if (!l) break; if (l.mid < .5) { out.times = n; out.lit = l; break; } }
    if (!out.bare && !out.times) for (const [m, own] of groups()) { if (hurry()) break; const l = without(own); if (l && l.mid < .5) { out.who = [{ ...tell(m, own), light: l }]; break; } }
  }
  } catch (e) { out.failed = String(e).slice(0, 200); }
  if (rt && rt.dispose) rt.dispose(); if (white) white.dispose();
  return JSON.stringify(out);
  } finally { k.trace = null; k.quiet = false; [console.error, console.warn] = said; }
})()
