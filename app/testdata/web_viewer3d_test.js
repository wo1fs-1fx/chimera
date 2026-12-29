// Run by model_viewer_test.go with Node. The 3D preview (viewer3d.html) draws a frame only when
// something changes: once when the model arrives, once for each turn of the camera, a resize or a
// restored WebGL context, and on and on only while a clip plays or the camera eases after a drag.
// Why: it drew at every refresh of the screen, 360 times a second on FX4, for a room that never
// moved, which kept the GPU about 45% busy and slowed the models FX4 lends to the pool (Dec 8). Also:
// a second "model" message is ignored, and a clip started after a still spell starts at its start.
// The page's own code runs here, with three.js stood in for.
"use strict";
const fs = require("fs"), path = require("path");
const html = fs.readFileSync(path.join(__dirname, "..", "viewer3d.html"), "utf8");
const open = '<script type="module">', at = html.indexOf(open), end = html.indexOf("</script>", at);
if (at < 0 || end < at) throw new Error("viewer3d.html has moved: no module script where this check looks");
const source = html.slice(at + open.length, end);
const imports = source.match(/^import .*$/gm) || [];
const known = ['import * as THREE from "three";', 'import { GLTFLoader } from "three/addons/loaders/GLTFLoader.js";',
  'import { OrbitControls } from "three/addons/controls/OrbitControls.js";'];
for (const line of imports) if (!known.includes(line)) throw new Error(`viewer3d.html has moved: this check doesn't stand in for ${line}`);
const code = source.replace(/^import .*$/gm, "");

let fails = 0, checks = 0;
const check = (ok, what) => { checks++; if (!ok) { fails++; console.log("FAIL:", what); } };
const eq = (got, want, what) => check(got === want, `${what}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);

// Whatever three.js part the page only sets up (lights, floor, materials, vectors): anything goes.
const any = () => new Proxy(function () {}, {
  get: (_, k) => (k === Symbol.toPrimitive ? () => 1 : k === "then" ? undefined : any()),
  apply: () => any(), construct: () => any(), set: () => true,
});
const LoopOnce = 2200;
const HZ = 360; // FX4's screen

// Vectors as three.js has them, for the pages that are asked how they stand to a model of some size.
class Vector3 {
  constructor(x = 0, y = 0, z = 0) { this.set(x, y, z); }
  set(x, y, z) { Object.assign(this, { x, y, z }); return this; }
  clone() { return new Vector3(this.x, this.y, this.z); }
  copy(v) { return this.set(v.x, v.y, v.z); }
  add(v) { return this.set(this.x + v.x, this.y + v.y, this.z + v.z); }
  multiplyScalar(k) { return this.set(this.x * k, this.y * k, this.z * k); }
  dot(v) { return this.x * v.x + this.y * v.y + this.z * v.z; }
  cross(v) { return this.set(this.y * v.z - this.z * v.y, this.z * v.x - this.x * v.z, this.x * v.y - this.y * v.x); }
  normalize() { return this.multiplyScalar(1 / Math.sqrt(this.dot(this))); }
  getComponent(i) { return [this.x, this.y, this.z][i]; }
  setComponent(i, v) { this["xyz"[i]] = v; return this; }
}
class Plane { constructor() { this.normal = new Vector3(1, 0, 0); this.constant = 0; } }

// One page in its frame, as the chat loads it; size: its model's, [width, height, depth] in metres, on the ground.
function page(size) {
  const p = { said: [], renders: 0, renderers: 0, parses: 0, sizes: [], frames: [], now: 0, mixer: null, controls: null };
  const listeners = {};
  const on = (where, type, fn) => { (where[type] = where[type] || []).push(fn); };
  const fire = (where, type, e) => { for (const fn of where[type] || []) fn(e); };
  const parent = { postMessage: (m) => p.said.push(m) };
  const raf = (fn) => { p.frames.push(fn); return p.frames.length; };
  const canvas = { listeners: {}, addEventListener(type, fn) { on(this.listeners, type, fn); } };
  const camera = { fov: 30, aspect: 1, moved: false, updateProjectionMatrix() {},
    position: size ? new Vector3() : { copy() { camera.moved = true; return this; }, add() { return this; } } };
  const sized = size ? { Vector3, Plane, MathUtils: { degToRad: (d) => d * Math.PI / 180 },
    Mesh: class { constructor() { this.rotation = {}; this.position = new Vector3(); p.ground = this; } }, // the page makes one: what it stands on
    Box3: class { setFromObject() { return this; } getSize(v) { return v.set(...size); } getCenter(v) { return v.set(0, size[1] / 2, 0); } get min() { return new Vector3(-size[0] / 2, 0, -size[2] / 2); } } } : {};
  class WebGLRenderer {
    constructor() { p.renderers++; this.domElement = canvas; this.shadowMap = {}; }
    setPixelRatio() {}
    setSize(w, h) { p.sizes.push([w, h]); }
    render() { p.renders++; p.drawn = { death: p.mixer && p.mixer.byName("Death") && p.mixer.byName("Death").paused }; }
    // As three.js does it: the loop goes on at every refresh until it's set to null.
    setAnimationLoop(fn) { this.loop = fn; const go = () => { if (this.loop) { this.loop(); raf(go); } }; if (fn) raf(go); }
  }
  // OrbitControls: a drag moves the camera and calls update() itself, as its pointer handlers do;
  // update() says "change" when the camera moved, and with damping on it goes on easing for a while.
  class OrbitControls {
    constructor(cam) { this.camera = cam; this.target = any(); this.enableZoom = true; this.enableDamping = false; this.easing = 0; this.events = {}; p.controls = this; }
    addEventListener(type, fn) { on(this.events, type, fn); }
    update() {
      const changed = this.camera.moved || this.easing > 0;
      if (this.easing > 0) this.easing--;
      this.camera.moved = false;
      if (changed) fire(this.events, "change", { type: "change" });
      return changed;
    }
    drag() { if (this.enableDamping) this.easing = 20; this.camera.moved = true; this.update(); }
  }
  // AnimationMixer and its actions, enough of them: time, a clip played once and held at its end,
  // fading in and out, and isRunning() as three.js has it (enabled, not paused, playing).
  class Action {
    constructor(mixer, clip) { Object.assign(this, { mixer, clip, playing: false, enabled: true, paused: false, time: 0, once: false, clampWhenFinished: false, fade: null }); }
    reset() { Object.assign(this, { enabled: true, paused: false, time: 0, fade: null }); return this; }
    setLoop(mode) { this.once = mode === LoopOnce; return this; }
    fadeIn(d) { this.fade = { end: this.mixer.time + d, to: 1 }; return this; }
    fadeOut(d) { this.fade = { end: this.mixer.time + d, to: 0 }; return this; }
    play() { this.playing = true; return this; }
    isRunning() { return this.playing && this.enabled && !this.paused; }
    step(dt) {
      if (!this.playing || !this.enabled) return;
      if (!this.paused) {
        this.time += dt;
        if (this.once && this.time >= this.clip.duration) {
          this.time = this.clip.duration;
          if (this.clampWhenFinished) this.paused = true; else this.enabled = false;
        }
      }
      if (this.fade && this.mixer.time > this.fade.end) { if (this.fade.to === 0) this.enabled = false; this.fade = null; }
    }
  }
  class AnimationMixer {
    constructor() { this.time = 0; this.actions = new Map(); this.steps = []; p.mixer = this; }
    clipAction(clip) { if (!this.actions.has(clip)) this.actions.set(clip, new Action(this, clip)); return this.actions.get(clip); }
    update(dt) { this.steps.push(dt); this.time += dt; for (const a of this.actions.values()) a.step(dt); }
    byName(name) { return [...this.actions.values()].find((a) => a.clip.name === name); }
  }
  class Clock {
    constructor() { this.last = null; }
    getDelta() { const d = this.last === null ? 0 : p.now - this.last; this.last = p.now; return d; }
  }
  class GLTFLoader { parse(data, _, onLoad, onError) { p.parses++; p.onLoad = onLoad; p.onError = onError; } }
  const THREE = new Proxy({ ...sized, WebGLRenderer, PerspectiveCamera: function () { return camera; }, AnimationMixer, Clock, LoopOnce }, { get: (t, k) => (k in t ? t[k] : any()) });
  const bar = { children: [], appendChild(b) { this.children.push(b); } };
  const document = {
    body: { appendChild() {} },
    getElementById: (id) => (id === "clips" ? bar : null),
    createElement: () => ({ attrs: {}, setAttribute(k, v) { this.attrs[k] = String(v); } }),
  };
  globalThis.innerWidth = 560; globalThis.innerHeight = 480; globalThis.devicePixelRatio = 2;
  new Function("THREE", "GLTFLoader", "OrbitControls", "parent", "addEventListener", "document", "requestAnimationFrame", code)(
    THREE, GLTFLoader, OrbitControls, parent, (type, fn) => on(listeners, type, fn), document, raf);

  // The screen refreshes: the frames asked for before it are drawn, at 360 Hz.
  p.tick = (n = 1) => {
    const before = p.renders;
    for (let i = 0; i < n; i++) { p.now += 1 / HZ; for (const fn of p.frames.splice(0)) fn(p.now * 1000); }
    return p.renders - before;
  };
  p.message = (data, source = parent) => fire(listeners, "message", { source, data });
  p.model = () => p.message({ type: "model", data: new ArrayBuffer(8) });
  p.resize = (w, h) => { globalThis.innerWidth = w; globalThis.innerHeight = h; fire(listeners, "resize", {}); };
  p.canvas = (type) => fire(canvas.listeners, type, { type });
  p.load = (clips = [], more = []) => {
    const meshes = [{ isMesh: true }, { isMesh: false }, { isMesh: true }, ...more];
    p.meshes = meshes;
    p.onLoad({ scene: { traverse: (fn) => meshes.forEach(fn) }, animations: clips });
  };
  p.bar = bar;
  p.camera = camera;
  p.button = (name) => bar.children.find((b) => b.textContent === name);
  return p;
}

// ---------- a still model: drawn once, then left alone ----------
let p = page();
eq(JSON.stringify(p.said), '[{"type":"chimera-3d-ready"}]', "the page says it's ready");
eq(p.tick(HZ), 0, "nothing is drawn before the model comes");
p.message({ type: "model", data: new ArrayBuffer(8) }, {});
eq(p.renderers, 0, "a message from another window is ignored");
p.model();
eq(p.renderers, 1, "the model starts a renderer");
eq(JSON.stringify(p.sizes), "[[560,480]]", "sized to its frame");
eq(p.tick(), 1, "the empty stage is drawn once");
eq(p.tick(HZ * 3), 0, "and not again while the model loads");
p.load();
eq(p.tick(), 1, "the model is drawn when it arrives");
eq(p.tick(HZ * 60), 0, "a still model isn't drawn again in a minute of refreshes");
eq(p.frames.length, 0, "and no frame is waiting");
eq(p.said[1] && p.said[1].type, "chimera-3d-shown", "the page says the model is shown");
eq(p.said[1] && p.said[1].clips, 0, "with no clips");
check(p.meshes[0].castShadow && p.meshes[0].frustumCulled === false && p.meshes[1].castShadow === undefined, "its meshes cast shadows and are never culled, as before");

let drawn = 0;
for (let i = 0; i < 30; i++) { p.controls.drag(); drawn += p.tick(); }
eq(drawn, 30, "a drag over 30 refreshes draws 30 frames");
eq(p.tick(HZ), 0, "and nothing after it");
for (let i = 0; i < 5; i++) p.controls.drag();
eq(p.tick(), 1, "five changes before one refresh draw one frame");
eq(p.tick(HZ), 0, "and nothing after it");

p.resize(1200, 800);
eq(JSON.stringify(p.sizes[p.sizes.length - 1]), "[1200,800]", "a resize sizes the renderer to the frame");
eq(p.tick(), 1, "and draws a frame");
eq(p.tick(HZ), 0, "and nothing after it");
p.canvas("webglcontextrestored");
eq(p.tick(), 1, "a restored WebGL context draws a frame");
eq(p.tick(HZ), 0, "and nothing after it");

p.canvas("pointerdown");
eq(p.controls.enableZoom, true, "a click lets the wheel zoom");
eq(p.tick(), 0, "which draws nothing by itself");
p.canvas("pointerleave");
eq(p.controls.enableZoom, false, "and leaving stops it, so the chat scrolls past");

p.controls.enableDamping = true;
p.controls.drag();
drawn = p.tick(HZ);
check(drawn > 1 && drawn <= 21, `with damping on, frames go on while the camera eases after a drag, then stop: ${drawn} frames`);
eq(p.controls.easing, 0, "the camera has settled");
eq(p.tick(HZ), 0, "and nothing is drawn after it settles");
p.controls.enableDamping = false;

p.model();
eq(p.renderers, 1, "a second model message doesn't start a second renderer");
eq(p.parses, 1, "or load anything");
eq(p.tick(HZ), 0, "or draw anything");

// ---------- a model that can't be read ----------
p = page();
p.model();
p.tick();
p.onError(new Error("not a GLB"));
eq(p.said[1] && p.said[1].type, "chimera-3d-error", "a model that can't be read says so");
eq(p.tick(HZ), 0, "and draws nothing more");

// ---------- a rigged character: drawn at every refresh while a clip plays ----------
p = page();
p.model();
p.tick();
p.load([{ name: "Idle", duration: 2 }, { name: "Walk", duration: 1 }, { name: "Death", duration: 1.5 }]);
eq(p.said[1] && p.said[1].clips, 3, "the page says the model has 3 clips");
eq(p.button("Walk") && p.button("Walk").attrs["aria-pressed"], "true", "Walk plays first");
eq(p.tick(HZ * 2), HZ * 2, "a walking character is drawn at every refresh");
eq(p.mixer.steps[0], 0, "its first frame starts Walk at its start");
check(p.mixer.steps.slice(1).every((s) => Math.abs(s - 1 / HZ) < 1e-9), "then each frame moves it on by a refresh");
for (let i = 0; i < 10; i++) p.controls.drag();
eq(p.tick(), 1, "turning it while it walks still draws one frame a refresh");

p.button("Death").onclick();
eq(p.button("Death").attrs["aria-pressed"], "true", "Death is pressed");
drawn = p.tick(HZ * 3);
check(drawn >= HZ * 1.5 - 2 && drawn <= HZ * 1.5 + 2, `Death (1.5 s, played once) is drawn to its end: ${drawn} frames, want about ${HZ * 1.5}`);
check(p.drawn && p.drawn.death === true, "its last frame is drawn, held at its end");
eq(p.mixer.byName("Walk").isRunning(), false, "Walk has faded out");
eq(p.frames.length, 0, "then no frame is waiting");
eq(p.tick(HZ * 60), 0, "and the fallen character isn't drawn again in a minute");

p.now += 600; // ten minutes later
const steps = p.mixer.steps.length;
p.button("Idle").onclick();
eq(p.tick(), 1, "Idle starts with a frame");
eq(p.mixer.steps[steps], 0, "at its start: the minutes nothing moved don't count");
eq(p.tick(HZ), HZ, "and goes on at every refresh");
check(Math.abs(p.mixer.byName("Idle").time - 1) < 1e-6, `Idle is 1 s in after a second: ${p.mixer.byName("Idle").time.toFixed(4)} s`);

// ---------- nobody can see it: nothing is drawn, and a clip goes on from where it was ----------
const see = (on) => p.message({ type: "chimera-3d-awake", on });
p = page();
see(false); // mounted below what shows, before the model came
eq(p.renderers, 0, "being told before the model comes starts nothing");
p.model();
eq(p.tick(), 1, "the empty stage is drawn once all the same");
p.load([{ name: "Walk", duration: 1 }, { name: "Idle", duration: 2 }]);
eq(p.tick(HZ), 1, "and the model once, so it's there as it scrolls into view");
eq(p.tick(HZ * 60), 0, "then nothing, though Walk plays");
see(true);
eq(p.tick(HZ), HZ, "seen, it walks at every refresh");
check(Math.abs(p.mixer.byName("Walk").time - (HZ - 1) / HZ) < 0.01, `from where it was, not a minute on: ${p.mixer.byName("Walk").time.toFixed(3)} s`);
const walked = p.mixer.byName("Walk").time;
see(false);
check(p.tick(HZ * 10) <= 1, "scrolled away, or the window covered: at most the frame that was on its way");
p.resize(700, 500);
p.controls.drag();
eq(p.tick(HZ), 0, "a resize meanwhile draws nothing");
see(true);
eq(p.tick(), 1, "seen again, it's drawn at once");
eq(JSON.stringify(p.sizes[p.sizes.length - 1]), "[700,500]", "at its size by then");
check(p.mixer.byName("Walk").time - walked < 3 / HZ, "and Walk goes on from the same step");
p.message({ type: "chimera-3d-awake", on: false }, {});
eq(p.tick(HZ), HZ, "a message from another window doesn't put it to sleep");
p = page();
p.model(); p.tick(); p.load(); p.tick();
see(false); see(true);
eq(p.tick(HZ), 1, "a still model is drawn once as it's seen again, and left alone");

// ---------- the whole model shows: no corner of it outside the frame ----------
// (A crate, a table, a floor tile or a room was cut off at the left and at its foot.)
const outside = (cam, [w, h, d]) => { // how far past the frame's edge its furthest corner is, 1 being the edge
  const to = new Vector3(0, h / 2, 0).add(cam.position.clone().multiplyScalar(-1)).normalize();
  const right = to.clone().cross(new Vector3(0, 1, 0)).normalize(), up = right.clone().cross(to), high = Math.tan(cam.fov * Math.PI / 360);
  let most = 0;
  for (const x of [-w / 2, w / 2]) for (const y of [0, h]) for (const z of [-d / 2, d / 2]) {
    const c = new Vector3(x, y, z).add(cam.position.clone().multiplyScalar(-1)), deep = c.dot(to) * high;
    most = Math.max(most, deep > 0 ? Math.max(Math.abs(c.dot(right)) / cam.aspect, Math.abs(c.dot(up))) / deep : Infinity);
  }
  return most;
};
for (const [what, size] of [["a crate", [1, 1, 1]], ["a floor tile", [2, 0.1, 2]], ["a table", [1.6, 0.75, 0.9]], ["a room", [5, 2.6, 4]], ["a plank", [6, 0.25, 1.2]], ["a beam pointing at you", [0.6, 0.3, 7]], ["a pole", [0.3, 4, 0.3]], ["a pin", [0.01, 0.03, 0.01]]])
  for (const [w, h] of [[560, 480], [380, 480], [1400, 800]]) { // in a chat, on a phone, full screen
    p = page(size);
    p.model();
    p.resize(w, h);
    p.load();
    const far = outside(p.camera, size);
    check(far <= 1 && far > 0.3, `${what} shows whole and close in a frame of ${w} x ${h}: its furthest corner is at ${far.toFixed(2)} of the way to the edge`);
    // A floor of its own at its foot (a table on a floor) was torn up by the ground at the same height.
    const under = -p.ground.position.y / Math.max(...size);
    check(under > 0.001 && under < 0.01, `the ground lies a hair below ${what}, not at its foot: by ${under.toFixed(4)} of its size`);
  }
p = page([1.6, 1.87, 0.5]);
p.model();
p.load([{ name: "Walk", duration: 1 }]);
const off = p.camera.position.clone().add(new Vector3(0, -1.87 / 2, 0));
check(Math.abs(Math.sqrt(off.dot(off)) - 1.87 / (2 * Math.tan(Math.PI / 12)) * 1.45) < 1e-9, "a character stands as far off as it did, with room to move");

// ---------- a room built in a chat's own Blender is looked into (programs_own.py) ----------
const node = (userData, more) => ({ isMesh: true, visible: true, userData, material: { name: "plaster", clone: () => ({ copied: true }) }, traverse(fn) { fn(this); for (const m of more || []) fn(m); } });
const room = { chimera_room: [-2.5, -1e6, -2, 2.5, 2.6, 2] }; // the space between its walls
const wall = node(room), door = { isMesh: true, material: { clone: () => ({}) } }, side = node(room, [door]), window_ = node({ chimera_side: [2, 1] }), picture = node({ chimera_side: [2, -1] }), chair = node({}), odd = node({ chimera_room: ["x", 1] });
p = page([5.2, 2.7, 4.2]);
p.model();
p.load([], [wall, side, window_, picture, chair, odd]);
p.tick();
const cut = () => wall.material.clippingPlanes.map((c) => c.constant); // right, left, near, far, above: how far the walls are drawn there
const seen = () => [window_.visible, picture.visible, chair.visible];
check(p.camera.position.z > 2 && p.camera.position.x > 2.5 && p.camera.position.y > 2.6, "one looks at it from the front, the right and a little above");
eq(JSON.stringify(cut()), JSON.stringify([2.5, 1e9, 2, 1e9, 2.6]), "the walls on that side and the ceiling aren't drawn");
eq(JSON.stringify(wall.material.clippingPlanes.map((c) => [c.normal.x, c.normal.y, c.normal.z])), JSON.stringify([[-1, 0, 0], [1, 0, 0], [0, 0, -1], [0, 0, 1], [0, -1, 0]]), "what's kept is on the room's side");
eq(JSON.stringify(seen()), "[false,true,true]", "nor what hangs on them");
check(door.material.clippingPlanes === undefined || door.material.clippingPlanes === side.material.clippingPlanes || door.material.clippingPlanes.length === 5, "a door in a wall goes with it");
check(wall.castShadow === false && wall.material.copied && chair.castShadow && chair.material.clippingPlanes === undefined && odd.material.clippingPlanes === undefined, "its walls let the light in, and what stands in it is as in any model");
p.camera.position.set(-6, 5, -7);
p.controls.drag();
p.tick();
eq(JSON.stringify([cut(), seen()]), JSON.stringify([[1e9, 2.5, 1e9, 2, 2.6], [true, false, true]]), "from behind and the left it's the others");
p.camera.position.set(0.5, 1.6, 0.5);
p.controls.drag();
p.tick();
eq(JSON.stringify([cut(), seen()]), JSON.stringify([[1e9, 1e9, 1e9, 1e9, 1e9], [true, true, true]]), "and from inside all of it is there");

console.log(`${checks - fails} of ${checks} checks passed`);
if (fails) process.exit(1);
