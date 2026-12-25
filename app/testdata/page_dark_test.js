// Run by page_dark_test.go with Node: why a 3D scene's picture is black or washed out (page_dark.js), on a stand-in for
// three.js that draws flat things in flat light: each has a part of the picture, a share of the light it gives back, and
// lamps, fog and effects do what they do in the real one.
"use strict";
const fs = require("fs"), path = require("path"), vm = require("vm");
const hook = fs.readFileSync(path.join(__dirname, "..", "page_three.go"), "utf8").split("const threeHookJS = `")[1].split("`")[0], dark = fs.readFileSync(path.join(__dirname, "..", "page_dark.js"), "utf8");
let fails = 0, checks = 0;
const same = (a, b, what) => { checks++; if (JSON.stringify(a) !== JSON.stringify(b)) { fails++; console.log(`FAIL: ${what}: ${JSON.stringify(a)}, want ${JSON.stringify(b)}`); } };
const ok = (is, what, more) => { checks++; if (!is) { fails++; console.log(`FAIL: ${what}` + (more === undefined ? "" : ": " + JSON.stringify(more))); } };

const T = (x, y, z) => [1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, x, y, z, 1];
class Obj {
  constructor(o) { Object.assign(this, { visible: true, children: [], parent: null, name: "", matrixWorld: { elements: T(0, 0, 0) } }, o); }
  add(...l) { for (const c of l) { c.parent = this; this.children.push(c); } return this; }
  remove(c) { this.children = this.children.filter((x) => x !== c); }
  traverse(f) { f(this); for (const c of this.children) c.traverse(f); }
  traverseVisible(f) { if (!this.visible) return; f(this); for (const c of this.children) c.traverseVisible(f); }
  clone() { return new Obj({ ...this, children: [], color: { ...this.color } }); }
}
const colour = (r, g = r, b = r) => ({ r, g, b, clone() { return colour(this.r, this.g, this.b); }, setRGB(x, y, z) { this.r = x; this.g = y; this.b = z; } });
class Mat { constructor(o) { Object.assign(this, { type: "MeshStandardMaterial", isMeshStandardMaterial: true, color: colour(.5), emissive: colour(0), emissiveIntensity: 1, metalness: 0, side: 0, blending: 1 }, o); } clone() { return new Mat({ ...this, color: this.color && { ...this.color }, emissive: { ...this.emissive } }); } dispose() { this.gone = true; } }
const geo = (o = {}) => { const n = o.corners || 4, normal = o.normal || (() => [0, 1, 0]), x = o.x || (() => 0); return { type: o.type || "PlaneGeometry", boundingSphere: { center: { x: 0, y: 0, z: 0 }, radius: o.radius || 2 }, index: o.index || null, attributes: { position: { count: n, getX: x, getY: () => 0, getZ: () => 0 }, normal: { getX: (i) => normal(i)[0], getY: (i) => normal(i)[1], getZ: (i) => normal(i)[2] } } }; };
// A thing on part of the picture ([from left, top, to right, bottom]); bad: every so many of its points isn't a number.
const thing = (part, mat, o = {}) => new Obj({ type: "Mesh", isMesh: true, part, bad: 0, geometry: geo(o.geo), material: new Mat(mat), matrixWorld: { elements: T(...(o.at || [0, 0, -5])) }, ...o.more });
const lamp = (type, intensity, o = {}) => new Obj({ type, isLight: true, ["is" + type]: true, intensity, reaches: 1, color: colour(1), ...o });
const scene = (...l) => new Obj({ isScene: true, type: "Scene", background: null, fog: null, overrideMaterial: null, environment: null }).add(...l);
const cam = (o = {}) => ({ isPerspectiveCamera: true, far: o.far || 100, matrixWorld: { elements: T(...(o.at || [0, 0, 0])) }, matrixWorldInverse: { elements: T(...(o.at || [0, 0, 0]).map((x) => -x)) }, projectionMatrix: { elements: [1, 0, 0, 0, 0, 1.6, 0, 0, 0, 0, -1, -1, 0, 0, -.2, 0] } });

class Target { constructor(w, h, o = {}) { Object.assign(this, { isWebGLRenderTarget: true, width: w, height: h, texture: { type: o.type || 1016, format: o.format || 1023, name: o.name || "" } }); } dispose() { this.gone = true; } }
const toHalf = (x) => { if (x !== x) return 0x7e00; const s = x < 0 ? 0x8000 : 0; x = Math.abs(x); if (x === 0) return s; if (x >= 65504) return s | 0x7bff; let e = Math.floor(Math.log2(x)); if (e < -14) return s | Math.round(x * 2 ** 24); return s | (e + 15) << 10 | Math.min(1023, Math.round((x / 2 ** e - 1) * 1024)); };

// watch runs a page whose frame makes these draws, and gives what page_dark.js measures of it.
async function watch(frame, opts = {}) {
  let clock = 100, cur = null, screen = null, drew = 0; const queue = [], W = 64, H = 40, said = [];
  const style = { display: "block", visibility: "visible", opacity: "1", position: "static", backgroundColor: "rgba(0, 0, 0, 0)" };
  const canvas = { nodeType: 1, tagName: "CANVAS", parentElement: null, isConnected: opts.loose !== true, style: { ...style, ...opts.canvas }, getBoundingClientRect: () => ({ left: 0, top: opts.down || 0, right: 1280, bottom: 800 + (opts.down || 0), width: 1280, height: 800 }) };
  const w = { performance: { now: () => clock }, EventTarget, CustomEvent, console: { error: (s) => said.push(s), warn: (s) => said.push(s), log: console.log }, setTimeout: (f, ms) => { const t = setTimeout(f, opts.still ? 5 : ms); t.unref && t.unref(); }, requestAnimationFrame: (f) => queue.push(f),
    innerWidth: 1280, innerHeight: 800, getComputedStyle: (e) => e.style, document: { querySelectorAll: () => [canvas, ...(opts.over || []).map((o) => ({ tagName: "DIV", id: "veil", classList: [], contains: () => false, style: { ...style, position: "fixed", ...o }, getBoundingClientRect: () => ({ ...canvas.getBoundingClientRect(), ...o.at }) }))] } };
  w.window = w; vm.createContext(w); vm.runInContext(hook, w);
  const paint = (s, x, y) => { // the light of one point of a scene
    const lamps = []; s.traverseVisible((o) => { if (o.isLight) lamps.push(o); });
    let l = s.background ? s.background.light : 0;
    s.traverseVisible((o) => {
      if (!o.part || x < o.part[0] || x >= o.part[2] || y < o.part[1] || y >= o.part[3]) return;
      if (s.overrideMaterial) { const m = s.overrideMaterial; r.all.add(m); l = m.isShaderMaterial ? (/vec4\(1\.0\)/.test(m.fragmentShader) ? 1 : 0) : m.emissive.r + m.color.r * lamps.length; if (s.fog && m.fog) { const t = Math.min(1, -o.matrixWorld.elements[14] / s.fog.far); l = l * (1 - t * t * (3 - 2 * t)) + s.fog.color.r * t; } return; }
      if (o.bad && Math.floor(x * 1e4) % o.bad === 0) { l = NaN; return; }
      const m = o.material, falls = lamps.reduce((a, p) => a + p.intensity * (p.isAmbientLight ? 1 : p.reaches), 0) / Math.PI;
      let own = (m.isShaderMaterial ? m.gives : m.isMeshBasicMaterial ? m.color.r : m.color.r * (1 - m.metalness) * falls + m.emissive.r * m.emissiveIntensity); if (s.fog) own *= s.fog.lets;
      l = m.blending === 2 ? l + own : own;
    });
    return l;
  };
  const info = { render: { triangles: 200, calls: 3 } }, gl = { drawingBufferWidth: W, drawingBufferHeight: H, RGBA: 1, UNSIGNED_BYTE: 2, readPixels: (a, b, c, d, e, f, buf) => { for (let i = 0; i < W * H; i++) { const l = Math.min(1, Math.max(0, screen[i] || 0)), v = Math.round(255 * (l <= .0031308 ? l * 12.92 : 1.055 * l ** (1 / 2.4) - .055)); buf[i * 4] = buf[i * 4 + 1] = buf[i * 4 + 2] = v; buf[i * 4 + 3] = 255; } } };
  const r = { info, domElement: canvas, autoClear: opts.auto !== false, autoClearColor: true, getContext: () => gl, getRenderTarget: () => cur, setRenderTarget: (t) => { cur = t; if (t) r.all.add(t); }, all: new Set(),
    readRenderTargetPixels: (rt, a, b, c, d, buf) => { if (opts.angry) w.console.error("THREE.WebGLRenderer: a word of its own"); for (let i = 0; i < rt.width * rt.height; i++) { const v = rt.texture.type === 1016 ? toHalf(rt.data[i]) : rt.data[i]; buf[i * 4] = buf[i * 4 + 1] = buf[i * 4 + 2] = v; } },
    render(s, c) { // a scene, or a step that makes a picture of the one before
      if (s.mirror && c !== s.mirror) { const was = cur; r.setRenderTarget(to(0, "a mirror's")); r.render(s, s.mirror); r.setRenderTarget(was); } // what a mirror in it shows is drawn meanwhile
      drew++; const [n, m] = cur ? [cur.width, cur.height] : [W, H], out = new Float32Array(n * m);
      for (let y = 0; y < m; y++) for (let x = 0; x < n; x++) out[y * n + x] = s.isScene && !s.step ? paint(s, (x + .5) / n, (y + .5) / m) : (s.step || s.makes)((x + .5) / n, (y + .5) / m);
      if (cur) cur.data = out; else screen = out;
    } };
  w.__THREE_DEVTOOLS__.dispatchEvent(new CustomEvent("observe", { detail: r }));
  const page = () => { clock += 16; frame(r, (t) => { cur = t; }); };
  if (opts.still) page(); else for (let i = 0; i < 3; i++) page();
  let done = null; const p = vm.runInContext(dark, w).then((x) => { done = JSON.parse(x); }, (e) => { done = { threw: String(e && e.stack || e) }; });
  for (let i = 0; i < 400 && !done; i++) { if (!opts.still || opts.slow) if (!opts.slow || i % opts.slow === 0) page(); const now = queue.splice(0); for (const f of now) f(clock); await new Promise((f) => (opts.still ? setTimeout(f, 2) : setImmediate(f))); }
  await p; done.said = said; done.quiet = w.__chimeraThree.quiet; done.r = r; done.trace = w.__chimeraThree.trace; done.seen = [...w.__chimeraThree.seen.values()].flatMap((x) => [...x.values()]); w.console.error("a word"); return done;
}
const to = (t, name) => new Target(32, 20, { name });
const step = (makes, uniforms = { tDiffuse: { value: 1 } }, more = {}) => ({ isMesh: true, makes, geometry: { type: "PlaneGeometry" }, material: { isShaderMaterial: true, type: "ShaderMaterial", uniforms, ...more } });
const at = (t, x, y) => t.data[Math.floor(y * t.height) * t.width + Math.floor(x * t.width)];
// drawn straight on the canvas, and through a composer: the scene, what's made of it, and the canvas
const straight = (s, c) => (r, into) => { into(null); r.render(s, c); };
function composed(s, c, ...steps) { const a = to(0, "EffectComposer.rt1"); return (r, into) => { into(a); r.render(s, c); let from = a; for (const [make, name, uniforms, more] of steps) { const t = to(0, name || "EffectComposer.rt2"); const src = from; into(t); r.render(step((x, y) => make(at(src, x, y), x, y, src), uniforms, more), null); from = t; } const src = from; into(null); r.render(step((x, y) => at(src, x, y), { tDiffuse: { value: 1 }, toneMappingExposure: { value: 1 } }, { name: "OutputShader" }), null); }; }
const near = (a, b, by = .15) => Math.abs(a - b) <= by * Math.max(Math.abs(b), 1e-6);

(async () => {
  // A scene that's right: how light it is, where, and how much of the picture its things are on.
  {
    const s = scene(lamp("DirectionalLight", 3), thing([.1, .2, .6, .7], { color: colour(.5) })), o = await watch(composed(s, cam()));
    ok(!o.threw, "no throw", o.threw); same([o.loose, o.hidden, o.over, o.past], [false, "", undefined, true], "its canvas");
    ok(near(o.alone.peak, .477) && o.alone.mid === 0 && near(o.fill, .25) && near(o.things.mid, .477), "its light", o);
    same(o.steps.map((x) => [x.what, x.main, x.screen, x.glow]), [["scene", true, false, false], ["OutputShader {tDiffuse 1, toneMappingExposure 1}", false, true, false]], "one frame of it, no more");
    same([o.who, o.times, o.even, o.clear], [undefined, undefined, undefined, undefined], "nothing more is tried");
    same([o.quiet, o.trace, o.r.getRenderTarget(), s.overrideMaterial, s.children.length, s.children[0].intensity, o.r.autoClear], [false, null, null, null, 2, 3, true], "everything as it was");
    const own = [...o.r.all].filter((x) => x.width === 320 || x.isMeshStandardMaterial); same([own.length, own.every((x) => x.gone), o.seen.map((x) => x.into && x.into.width), o.said], [2, true, [32], ["a word"]], "nothing of Chimera's is left, and the page can speak again");
    same([o.place.all, o.place.inside, o.place.at, o.place.far, o.place.off], [1, 1, [0, 0, -5], 5, 0], "where its things are");
  }
  { // a mirror in it draws it too, from elsewhere
    const s = scene(lamp("DirectionalLight", 3), thing([.1, .2, .6, .7], {})); s.mirror = cam({ at: [0, -9, 0] }); const o = await watch(composed(s, cam({ at: [0, 1, 0] })));
    same([o.place.eye, o.steps.map((x) => x.main)], [[0, 1, 0], [false, true, false]], "the page's own view of it");
    s.mirror = null; const side = to(0, "a cube camera's"), own = composed(s, cam({ at: [0, 1, 0] })), six = cam({ at: [5, 5, 5] }); side.isWebGLCubeRenderTarget = true;
    same((await watch((r, into) => { into(side); r.render(s, six); own(r, into); })).place.eye, [0, 1, 0], "and no cube camera's");
  }
  // On a canvas that's nowhere, hidden, or under something.
  {
    const s = scene(lamp("DirectionalLight", 3), thing([0, 0, 1, 1], {}));
    same([(await watch(straight(s, cam()), { loose: true })).loose, (await watch(straight(s, cam()), { canvas: { visibility: "hidden" } })).hidden, (await watch(straight(s, cam()), { canvas: { opacity: "0" } })).hidden, (await watch(straight(s, cam()), { down: 900 })).hidden, (await watch(straight(s, cam()), { down: 700 })).hidden], [true, "visibility: hidden", "opacity: 0", "it's outside the window", ""], "a canvas nobody sees");
    const veil = async (o) => (await watch(straight(s, cam()), { over: [o] })).over;
    same([await veil({ backgroundColor: "rgb(0, 0, 0)" }), await veil({ backgroundColor: "rgba(0, 0, 0, 0.4)" }), await veil({ backgroundColor: "rgb(0, 0, 0)", opacity: "0" }), await veil({ backgroundColor: "rgb(0, 0, 0)", position: "static" }), await veil({ backgroundColor: "rgb(0, 0, 0)", at: { right: 300 } })], ['<div id="veil"> in rgb(0, 0, 0)', undefined, undefined, undefined, undefined], "what lies over it");
    const o = await watch(straight(s, cam())); same([o.past, o.alone.peak > .4, o.alone.peak < .6], [false, true, true], "drawn on the canvas, for want of a picture of its own");
  }
  // Points that aren't numbers, spread by a glow: whose they are, and what's wrong with its corners.
  const glow = (r) => [[(l) => Math.max(0, l - 1), "UnrealBloomPass.bright", { tDiffuse: { value: 1 }, luminosityThreshold: { value: 1.05 } }], [(l, x, y, src) => src.data.reduce((a, b) => a + b, 0) / src.data.length, "UnrealBloomPass.h0", { blurTexture1: { value: 1 }, bloomStrength: { value: .2 } }], [r, "EffectComposer.rt2"]];
  {
    const used = [0, 1, 2], petal = { corners: 10, type: "BufferGeometry", index: { count: 3, getX: (i) => used[i] }, normal: (i) => (i < 4 ? [0, 1, 0] : [0, 0, 0]) }, glass = { type: "MeshPhysicalMaterial" };
    const s = scene(lamp("DirectionalLight", 3), thing([0, 0, 1, 1], {}), thing([.2, .2, .8, .8], glass, { geo: petal, more: { bad: 7, name: "petal" } })), o = await watch(composed(s, cam(), ...glow((l) => l)));
    ok(o.steps[0].bad > 0 && o.steps[0].bad < o.steps[0].all / 4 && o.steps.at(-2).bad === o.steps.at(-2).all, "few at first, all of them in the end", o.steps.map((x) => [x.what, x.bad, x.all]));
    same(o.who, [{ type: "MeshPhysicalMaterial", shape: "BufferGeometry", name: "petal", n: 1, points: 0, many: 0, own: false, added: false, left: 0, corners: 10, flat: 6, nan: 0, loose: 7 }], "whose they are");
    same(s.children.map((x) => x.visible), [true, true, true], "all of it there again");
    s.children[2].material.onBeforeCompile = (shader) => { shader.fragmentShader = shader.fragmentShader.replace("a", "b"); };
    same((await watch(composed(s, cam(), ...glow((l) => l)))).who[0].own, true, "with GLSL of the page's own");
    s.children[2].geometry = geo({ corners: 10, x: (i) => (i < 3 ? NaN : 0) }); const w = (await watch(composed(s, cam(), ...glow((l) => l)))).who[0]; same([w.nan, w.flat, w.loose], [3, 0, 0], "corners that are nowhere");
  }
  // Made by a step of its effects: no thing is to blame.
  {
    const o = await watch(composed(scene(lamp("DirectionalLight", 3), thing([0, 0, 1, 1], {})), cam(), [() => NaN, "EffectComposer.rt2", { tDiffuse: { value: 1 }, uGrain: { value: .5 } }]));
    same([o.who, o.steps.map((x) => x.bad > 0), o.steps[1].what], [undefined, [false, true, false], "{tDiffuse 1, uGrain 0.5}"], "a step that makes them");
  }
  // Dark: too little light, light that shines elsewhere, things that give none back, fog, or shaders of its own.
  {
    const run = async (...l) => watch(composed(scene(...l), cam())), t = (m, o) => thing([0, .1, 1, .9], m, o);
    let o = await run(lamp("PointLight", .01, { distance: 9, isPointLight: true }), lamp("PointLight", .01, { distance: 9 }), t({}));
    same([o.times, o.lamps, o.lights, o.kinds], [100, 2, [{ n: 2, type: "PointLight", power: .01, ends: 9, away: 3 }], { all: 1, metal: 0, glass: 0, black: 0, own: 0, plain: 0 }], "weak lamps"); ok(o.lit.top > .25 && o.even.mid > .4, "and what would do", [o.lit, o.even]);
    o = await run(lamp("SpotLight", 50, { reaches: 0 }), t({})); same([o.times, o.lit.top, o.lamps], [300, 0, 1], "a lamp that shines elsewhere"); ok(near(o.even.mid, .477), "one that reaches everything", o.even);
    o = await run(lamp("DirectionalLight", 3), t({ color: colour(.001) }), t({ metalness: 1, color: colour(.9) }), t({ transmission: .9, color: colour(0) })); ok(o.even.mid < .01, "none given back", o.even); same([o.kinds.black, o.kinds.metal, o.kinds.glass], [1, 1, 1], "what they are");
    const f = scene(lamp("DirectionalLight", 3), t({})); f.fog = { isFogExp2: true, density: .2, lets: .001 }; o = await watch(composed(f, cam())); same([o.fog, f.fog.density, o.times], [{ exp: true, density: .2, near: 0, far: 0 }, .2, undefined], "fog"); ok(near(o.clear.top, .477), "without it", o.clear);
    { // the middle of the picture is one flat thing, much nearer than most of the scene
      const back = (z, n) => Array.from({ length: n }, (_, i) => thing([0, 0, 0, 0], {}, { at: [i * 9 - 30, 0, z] })), dark = { color: colour(.001) }, all = [0, 0, 1, 1], wall = async (...l) => (await run(lamp("DirectionalLight", 3), ...l)).wall;
      same([await wall(...back(-40, 8), thing(all, dark, { at: [0, 0, -4] })), await wall(...back(-40, 8), thing(all, dark, { at: [0, 0, -30] })), await wall(...back(-40, 8), thing(all, dark, { at: [0, 0, -30] }), thing([0, 0, 1, .6], dark, { at: [0, 0, -4] })), await wall(...back(-40, 8), thing([0, 0, 1, .4], dark, { at: [0, 0, -4] })), await wall(...back(-40, 8), thing(all, dark, { at: [0, 0, -30] }), thing([.2, .2, .8, .8], dark, { at: [0, 0, -4] }))], [{ far: 4, share: 1 }, undefined, undefined, undefined, { far: 4, share: 1 }], "a wall in front of the camera, one that's far, one with something far beside it, one that's not in the middle, and one that's only there");
    }
    o = await run(lamp("DirectionalLight", 3), t({ isMeshStandardMaterial: false, isShaderMaterial: true, type: "ShaderMaterial", gives: .001, color: undefined })); same([o.kinds.own, o.fill, near(o.things.top, .001), near(o.lit.top, .001), near(o.even.top, .001)], [1, .8, true, true, true], "GLSL of its own, which light doesn't change");
    o = await run(lamp("DirectionalLight", 3), t({ isMeshStandardMaterial: false, isMeshBasicMaterial: true, color: colour(.001) })); same([o.kinds.plain, near(o.lit.top, .001), near(o.even.top, .001)], [1, true, true], "a colour that needs no light");
  }
  { // a measurement that fails takes none of the others with it
    const l = lamp("DirectionalLight", .01); l.clone = () => { throw new Error("no copy"); };
    const o = await watch(composed(scene(l, thing([0, 0, 1, 1], {})), cam())); same([o.failed, o.even, o.times, o.lamps], ["Error: no copy", undefined, 300, 1], "one that fails");
  }
  // What the camera is inside of is no thing in the picture; what's behind it isn't, either.
  {
    const s = scene(lamp("DirectionalLight", 3), thing([0, 0, 1, 1], { side: 1, color: colour(0) }, { geo: { radius: 50 }, at: [0, 0, 0] }), ...[0, 1, 2].map((i) => thing([0, 0, 0, 0], {}, { at: [i, 0, 90] }))), o = await watch(composed(s, cam()));
    same([o.fill, o.place.all, o.place.inside, o.place.at, o.place.far, o.place.off, o.place.reach], [0, 3, 0, [1, 0, 90], 90, 179, 100], "all behind it");
  }
  // Washed out: by the glow, by lamps, by one of its things, or by a background that's meant to be white.
  {
    const lit = scene(lamp("DirectionalLight", 3), thing([0, 0, 1, 1], {}));
    let o = await watch(composed(lit, cam(), ...glow(() => 3.8))); same([near(o.steps[0].mid, .477), near(o.steps[3].mid, 3.8), o.steps[1].glow, o.steps[1].what, o.who, o.bare], [true, true, true, "{tDiffuse 1, luminosityThreshold 1.05}", undefined, undefined], "the glow");
    o = await watch(composed(scene(lamp("DirectionalLight", 60), thing([0, 0, 1, 1], {})), cam())); same([o.times, near(o.lit.mid, .29, .4), o.who], [.03, true, undefined], "its lamps"); ok(near(o.alone.mid, 9.5), "times white", o.alone);
    o = await watch(composed(scene(lamp("DirectionalLight", 1), thing([0, 0, 1, 1], {}), thing([0, 0, 1, 1], { isMeshStandardMaterial: false, isMeshBasicMaterial: true, type: "PointsMaterial", color: colour(2), blending: 2 }, { geo: { corners: 9000 }, more: { isMesh: false, isPoints: true, name: "stars" } })), cam()));
    same([o.who[0].name, o.who[0].points, o.who[0].added, near(o.who[0].light.mid, .16)], ["stars", 9000, true, true], "one of its things");
    const w = scene(lamp("DirectionalLight", 3), thing([.4, .4, .6, .6], {})); w.background = { light: 1 }; o = await watch(composed(w, cam())); same([o.bare.mid, o.times, o.who], [1, undefined, undefined], "its background");
  }
  // A page that draws once, one that draws now and then, and the words three.js has for being read.
  {
    const s = scene(lamp("DirectionalLight", 3), thing([0, 0, 1, 1], {}));
    let o = await watch(composed(s, cam()), { still: true }); same([o.steps.length, near(o.alone.mid, .477)], [0, true], "drawn once: the scene is looked at all the same");
    o = await watch(composed(s, cam()), { slow: 5 }); same(o.steps.filter((x) => x.main).length, 1, "drawn every fifth frame");
    o = await watch(composed(s, cam()), { angry: true }); same(o.said, ["a word"], "nothing of ours among the page's words");
    o = await watch(composed(s, cam()), { auto: false }); same([o.r.autoClear, near(o.alone.mid, .477)], [false, true], "a page that clears by itself");
  }
  same(await (async () => { const w = { window: {}, performance: { now: () => 0 }, console }; vm.createContext(w); w.window = w; return vm.runInContext(dark, w); })(), "{}", "a page without three.js");
  console.log(`${checks - fails} of ${checks} checks passed`); over = true; process.exit(fails ? 1 : 0);
})();
let over = false; process.on("exit", () => { if (!over) { console.log("FAIL: it ended before its last check"); process.exitCode = 1; } }); // something waited for what never came
