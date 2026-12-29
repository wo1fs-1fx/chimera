// What the tabs over a page's preview work with (page_tools.go, web/page-tabs.js), first in the page they show: it puts
// the effects of /fx on the page's picture, tells which 3D models its scene holds, and makes them larger or smaller while
// one looks (c3d-sizes.js). Only messages from the chat around it count, and all it tells is whether there's a picture, the
// names, counts and small pictures of the models, what's set, and that somebody has gone into the page.
(() => {
  if (window.__chimeraTools || parent === window) return; const mine = document.currentScript;
  const T = window.__chimeraTools = { models: given }, scenes = new Set(), id = Math.random().toString(36).slice(2); // a page loaded again is another
  const say = (o) => { try { parent.postMessage({ type: "chimera-tools", id, ...o }, "*"); } catch (e) { /* nobody there */ } };
  let C = null, THREE = null, Loader = null, api = null, renderer = null, soon = 0, asked = false;

  // ---- somebody plays, types or reads on in it: a newer version that a run brings waits for a click then (web/long-run.js)
  let used = false, rolled = -Infinity;
  const use = (e) => { if (used || !e.isTrusted) return; used = true; try { parent.postMessage({ type: "chimera-used" }, "*"); } catch (err) { /* nobody there */ } };
  for (const on of ["pointerdown", "keydown", "input"]) addEventListener(on, use, { capture: true, passive: true });
  for (const on of ["wheel", "touchmove"]) addEventListener(on, () => { rolled = performance.now(); }, { capture: true, passive: true });
  addEventListener("scroll", (e) => { if (performance.now() - rolled < 800) use(e); }, { capture: true, passive: true });

  // ---- the scene: three.js tells whoever has this name of each scene and renderer it makes
  try {
    const ear = window.__THREE_DEVTOOLS__ || (window.__THREE_DEVTOOLS__ = new EventTarget());
    ear.addEventListener("observe", (e) => { const o = e.detail; if (o && o.isScene) scenes.add(o); else if (o && o.domElement && o.setRenderTarget) renderer = renderer || o; });
  } catch (e) { /* the page has one of its own */ }
  /** What the page's own three.js and loader are, from the line withPageTools puts before the page's scripts. */
  function given(c3d, three, GLTFLoader) {
    C = c3d; THREE = three; Loader = GLTFLoader; api = c3d.sizes(three, GLTFLoader, {});
    addEventListener("c3d-model", () => { clearTimeout(soon); soon = setTimeout(tell, 500); });
  }
  const seen = (o) => { for (; o; o = o.parent) if (!o.visible) return false; return true; };
  function placed() { // every copy in a scene, by name
    const all = new Map([...(api ? api.models.keys() : [])].map((n) => [n, []]));
    for (const s of scenes) s.traverse((o) => { if (o.c3d && all.has(o.c3d) && C.isTop(o)) all.get(o.c3d).push(o); });
    return all;
  }
  function size(set) {
    if (!api) return; const all = placed();
    for (const n in set) {
      const was = api.now.get(n) || 1; C.sizes(THREE, Loader, { [n]: set[n] }); const r = (api.now.get(n) || 1) / was; if (r === 1) continue;
      for (const o of all.get(n) || []) {
        if (!o.matrixAutoUpdate) o.updateMatrix(); o.updateMatrixWorld(true);
        let g = o; while (g && !(g.userData && g.userData.here)) g = g.parent; // what the kit of /atmosphere stood on it stays on top
        if (g) for (const c of g.children) if (c.userData && c.userData.stands === g) c.position.y *= r;
      }
    }
    redraw();
  }
  function redraw() { // a page that draws only when something changes draws again when its window does
    if (asked) return; asked = true; const r = renderer, n = () => (r && r.info && r.info.render ? r.info.render.frame : -1), was = n(); if (r && r.shadowMap) r.shadowMap.needsUpdate = true;
    requestAnimationFrame(() => requestAnimationFrame(() => { asked = false; if (n() === was) dispatchEvent(new Event("resize")); }));
  }
  let beat = 0, end = null, rest = {}; // which one it is: it swells for a moment, twice; and what its size is all the while
  function point(name) {
    if (end) end(); if (!api || !api.models.has(name)) return; const k = api.now.get(name) || 1, t0 = performance.now(); rest = { [name]: k };
    end = () => { cancelAnimationFrame(beat); end = null; rest = {}; size({ [name]: k }); };
    const step = () => { const t = (performance.now() - t0) / 880; if (t >= 1) { end(); return; } size({ [name]: k * (1 + .12 * Math.sin(t * Math.PI * 2) ** 2) }); beat = requestAnimationFrame(step); }; step();
  }

  // ---- a small picture of a model, drawn by the page's own renderer beside its scene
  function picture(name) {
    const m = api && api.models.get(name), r = renderer, N = 112, W = N * 2; if (!m || !r || !r.readRenderTargetPixels) return "";
    const o = m.root, s = new THREE.Scene(), V = THREE.Vector3; scenes.delete(s);
    const home = o.parent, was = { p: o.position.clone(), q: o.quaternion.clone(), s: o.scale.clone(), v: o.visible, k: api.now.get(name) };
    const old = { to: r.getRenderTarget(), auto: r.autoClear, shadow: r.shadowMap && r.shadowMap.autoUpdate, xr: r.xr && r.xr.enabled, a: r.getClearAlpha(), c: r.getClearColor(new THREE.Color()) }, rt = new THREE.WebGLRenderTarget(W, W), b = new Uint8Array(W * W * 4);
    try { // as it was made, seen a little from above and from the right
      o.position.set(0, 0, 0); o.quaternion.identity(); o.scale.set(1, 1, 1); o.visible = true; api.now.delete(name); o.parent = s; s.children.push(o); s.updateMatrixWorld(true);
      const box = new THREE.Box3().setFromObject(o); if (box.isEmpty()) return ""; const c = box.getCenter(new V()), d = box.getSize(new V()).length(), cam = new THREE.PerspectiveCamera(28, 1, d / 50, d * 20);
      cam.position.copy(c).addScaledVector(new V(.55, .32, 1).normalize(), d / 2 / Math.tan(14 * Math.PI / 180) * .92); cam.lookAt(c);
      const sun = new THREE.DirectionalLight("#fff2e0", 2.4); sun.position.copy(c).add(new V(1, 1.6, 1.4).multiplyScalar(d)); sun.target.position.copy(c); s.add(sun, sun.target, new THREE.HemisphereLight("#ffffff", "#5a5f6e", 2.6)); s.updateMatrixWorld(true);
      if (r.xr) r.xr.enabled = false; if (r.shadowMap) r.shadowMap.autoUpdate = false; r.autoClear = true; r.setClearColor(0, 0); r.setRenderTarget(rt); r.render(s, cam); r.readRenderTargetPixels(rt, 0, 0, W, W, b);
    } finally {
      r.setRenderTarget(old.to); r.autoClear = old.auto; r.setClearColor(old.c, old.a); if (r.shadowMap) r.shadowMap.autoUpdate = old.shadow; if (r.xr) r.xr.enabled = old.xr; rt.dispose();
      o.parent = home; o.position.copy(was.p); o.quaternion.copy(was.q); o.scale.copy(was.s); o.visible = was.v; if (was.k) api.now.set(name, was.k); o.updateMatrixWorld(true);
    }
    const big = document.createElement("canvas"), x = big.getContext("2d"), d = (big.width = big.height = W, x.createImageData(W, W)), small = document.createElement("canvas"), y = small.getContext("2d");
    for (let j = 0; j < W; j++) for (let i = 0; i < W; i++) { // it comes upside down, and as light is, not as a screen shows it
      const p = (j * W + i) * 4, q = ((W - 1 - j) * W + i) * 4, a = b[p + 3] / 255 || 1;
      for (let n = 0; n < 3; n++) { const v = Math.min(1, b[p + n] / 255 / a); d.data[q + n] = 255 * (v <= .0031308 ? v * 12.92 : 1.055 * v ** (1 / 2.4) - .055); } d.data[q + 3] = b[p + 3];
    }
    x.putImageData(d, 0, 0); small.width = small.height = N; y.imageSmoothingQuality = "high"; y.drawImage(big, 0, 0, N, N); return small.toDataURL("image/png");
  }
  async function pictures(names) {
    for (const name of names) { try { const url = picture(name); if (url) say({ picture: { name, url } }); } catch (e) { /* its card stays without one */ } await new Promise((ok) => setTimeout(ok, 30)); }
  }

  // ---- the effects of /fx (skills/fx): their code comes from the chat, unless the page has it
  let fx = null, shown = null;
  const calls = () => [...document.scripts].some((s) => s !== mine && !s.src && /(?<!function )\bfx\s*\(/.test(s.textContent)); // the page puts them on by itself
  function bring(code) {
    if (!fx && typeof window.fx === "function" && window.fx.NUMBERS) { fx = window.fx; T.has = true; }
    if (fx && T.has && code) { T.has = false; try { window.fxLooks = { ...new Function("window", code[0] + "\n;return window.fxLooks")({}), ...window.fxLooks }; } catch (e) { /* its own looks do */ } } // the looks.js beside it may be an older one
    if (fx || !code) return !!fx;
    const own = Object.getOwnPropertyDescriptor(window, "fx"), looks = Object.getOwnPropertyDescriptor(window, "fxLooks"); // a page may call something of its own fx
    for (const text of code) { const s = document.createElement("script"); s.textContent = `(function (fx) {${text}\n})();`; (document.head || document.documentElement).append(s); s.remove(); }
    fx = window.fx && window.fx.NUMBERS ? window.fx : null; T.clash = !!own; if (own) Object.defineProperty(window, "fx", own); if (looks) Object.defineProperty(window, "fxLooks", looks);
    return !!fx;
  }
  function effects({ code, set }) {
    if (!bring(code)) return; const theirs = !T.clash && calls(); if (theirs) shown = fx({}); if (!set) return;
    if (set.look === "none" && Object.keys(set).length === 1 && !theirs) { if (shown) shown.remove(); shown = null; return; }
    shown = fx(theirs ? set : { ...set, panel: false });
  }
  function fxNow() {
    if (!fx) return null; const out = { looks: Object.keys({ ...window.fxLooks, ...(shown ? shown.own : {}) }), numbers: fx.NUMBERS, palettes: Object.keys(fx.PALETTES), signs: Object.keys(fx.SIGNS), look: "", values: null, base: null, clash: !!T.clash };
    if (shown) { const now = shown.values(); out.look = shown.look() || ""; shown.look(out.look || "none"); out.base = shown.values(); shown.set(now); out.values = now; }
    return out;
  }

  const canvas = () => [...document.querySelectorAll("canvas, video")].some((c) => { const r = c.getBoundingClientRect(); return r.width * r.height > innerWidth * innerHeight * .15; });
  function tell() {
    const all = placed(); if (!fx && calls() && bring()) { T.want = true; effects({}); } // a page with a look of its own says which
    say({ canvas: canvas(), fx: T.want ? fxNow() : null, sizes: api ? Object.fromEntries(Object.entries({ ...Object.fromEntries(api.now), ...rest }).filter(([, k]) => k !== 1)) : {}, things: api ? [...api.models].map(([name, m]) => {
      const here = all.get(name).filter(seen), b = new THREE.Box3().setFromObject(here[0] || m.root).getSize(new THREE.Vector3()), k = here[0] && api.now.get(name) || 1;
      return { name, file: m.file, n: here.length, big: +(b.length() / k).toFixed(3) };
    }) : [] });
  }
  addEventListener("load", () => { for (const ms of [300, 2500, 7000]) setTimeout(tell, ms); });
  addEventListener("message", (e) => {
    const m = e.data; if (e.source !== parent || !m || m.type !== "chimera-do") return;
    try {
      if (m.fx) { T.want = true; effects(m.fx); }
      if (m.sizes) { if (end) end(); size(m.sizes); }
      if (m.point) point(String(m.point));
      if (m.pictures) pictures(m.pictures.map(String));
    } catch (err) { say({ wrong: String((err && err.message) || err) }); }
    if (m.ask) tell();
  });
})();
