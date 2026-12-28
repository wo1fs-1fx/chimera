// air-kit.js: what a night, a sea or a storm is made of, for three.js, moved on the graphics chip: sky, water, clouds from
// above, grass, mist, beams of light, lamps, fire, and small things in the air. All of it are ordinary three.js objects:
// scene.add() them, and call tick(seconds) once a frame. How to use it stands in the skill "atmosphere".
// The random numbers in its shaders are after Dave Hoskins, "Hash without Sine", and the water's mirror after three.js's
// Reflector (both MIT licence).
window.Air = ((make) => {
  // It needs three.js, which comes from the page's import map: const { sky, water, tick } = await Air;
  const names = 'tick sky glow lamp beam water puddles waterHeight float cloudSea grass mist particles fire glb surface finish'.split(' '); let kit, coming;
  const load = () => coming ??= Promise.all(['three', ...['EffectComposer', 'RenderPass', 'UnrealBloomPass', 'OutputPass', 'ShaderPass'].map((n) => `three/addons/postprocessing/${n}.js`)].map((s) => import(s))).then(([THREE, ...of]) => {
    // A name it doesn't have is told as such where it's called, with those it has; a flame is a fire.
    return kit = new Proxy(make(THREE, Object.assign({}, ...of)), { get: (all, n) => n in all || typeof n !== 'string' || n === 'then' ? all[n] : n === 'flame' ? all.fire : () => { throw new Error(`air-kit.js has no ${n}. It has ${names.join(', ')}.`); } });
  });
  const Air = () => load(); Air.then = (ok, no) => load().then(ok, no);
  for (const n of names) Object.defineProperty(Air, n, { enumerable: true, get() { if (!kit) throw new Error(`Air.${n} isn't there yet. Write this first: const { ${n} } = await Air;`); return kit[n]; } });
  // A page that uses one without having taken it out of the kit finds it on window, unless something else has that name there.
  for (const n of names) if (!(n in window)) Object.defineProperty(window, n, { configurable: true, get: () => document.getElementById(n) || (kit ? kit[n] : () => Air[n]()), set: (value) => Object.defineProperty(window, n, { value, configurable: true, writable: true, enumerable: true }) });
  return Air;
})((THREE, { EffectComposer, RenderPass, UnrealBloomPass, OutputPass, ShaderPass }) => {

// ---- what they share -------------------------------------------------------------------------------------------------
const LAMPS = 8, BEAMS = 2, lamps = [], beams = [], seas = [], here = new THREE.Vector3(), turn = new THREE.Quaternion();
const V = (x, y, z) => new THREE.Vector3(x, y, z), num = (v, d) => (typeof v === 'number' && isFinite(v) ? v : d);
const vec = (v, d) => (typeof v === 'number' ? V(v, d[1], v) : Array.isArray(v) ? V(num(v[0], d[0]), num(v[1], d[1]), num(v[2], num(v[1], d[2]))) : v && typeof v === 'object' ? V(num(v.x, d[0]), num(v.y, d[1]), num(v.z, d[2])) : V(...d));
// What was put somewhere with `at` is moved by that word too: lamp.at[1] = 5, or lamp.at = [x, y, z]. Whoever wrote the one tries the other.
const put = (m, at, d) => {
  const p = m.position.copy(vec(at, d)), axis = (k) => (typeof k === 'string' && /^[012]$/.test(k) ? 'xyz'[k] : ''), place = new Proxy([0, 0, 0], {
    get: (_, k) => { if (axis(k)) return p[axis(k)]; const a = [p.x, p.y, p.z], v = a[k]; return typeof v === 'function' ? v.bind(a) : v; },
    set: (_, k, v) => { if (axis(k) && Number.isFinite(+v)) p[axis(k)] = +v; return true; } });
  return Object.defineProperty(m, 'at', { configurable: true, get: () => place, set: (v) => { p.copy(vec(v, p.toArray())); } });
};
const pair = (v, d) => (Array.isArray(v) ? [num(v[0], d), num(v[v.length - 1], d)] : [num(v, d), num(v, d)]); // how wide and how long, from one number or two
const col = (c, d) => new THREE.Color(typeof c === 'string' && /^0x[0-9a-f]{6}$/i.test(c) ? '#' + c.slice(2) : c ?? d), mix = (a, b, t) => col(a).lerp(col(b), t);
// other words for the same things
const said = (o) => { const r = { ...(o || {}) }; for (const [a, b] of [['color', 'colour'], ['cloudColor', 'cloudColour'], ['position', 'at'], ['pos', 'at'], ['intensity', 'strength'], ['opacity', 'strength'], ['amplitude', 'waves'], ['bottom', 'horizon']]) if (r[a] !== undefined && r[b] === undefined) r[b] = r[a]; return r; };
const own = (n, f) => Array.from({ length: n }, f);
const shared = {
  uTime: { value: 0 }, uSea: { value: -1e4 }, uTop: { value: col('#0a1020') }, uHorizon: { value: col('#1c2838') }, uSun: { value: V(.4, .5, -.8).normalize() }, uSunCol: { value: col('#000') },
  uLampAt: { value: own(LAMPS, () => V(0, -1e4, 0)) }, uLampCol: { value: own(LAMPS, () => col('#000')) },
  uBeamAt: { value: own(BEAMS, () => V(0, -1e4, 0)) }, uBeamDir: { value: own(BEAMS, () => V(0, 0, 1)) }, uBeamCol: { value: own(BEAMS, () => col('#000')) }, uBeamCos: { value: own(BEAMS, () => 1) },
};
const material = (o, uniforms, vertexShader, fragmentShader) => new THREE.ShaderMaterial({ ...o, vertexShader: COMMON + vertexShader, fragmentShader: COMMON + fragmentShader, uniforms: { ...THREE.UniformsUtils.clone(THREE.UniformsLib.fog), ...shared, ...uniforms } });
const u = (value) => ({ value });

const COMMON = /* glsl */`
uniform float uTime, uSea; uniform vec3 uTop, uHorizon, uSun, uSunCol, uLampAt[${LAMPS}], uLampCol[${LAMPS}], uBeamAt[${BEAMS}], uBeamDir[${BEAMS}], uBeamCol[${BEAMS}]; uniform float uBeamCos[${BEAMS}];
float hash1(vec3 p) { p = fract(p * .1031); p += dot(p, p.zyx + 31.32); return fract((p.x + p.y) * p.z); }
vec3 hash3(vec3 p) { p = fract(p * vec3(.1031, .1030, .0973)); p += dot(p, p.yxz + 33.33); return fract((p.xxy + p.yxx) * p.zyx); }
float noise(vec3 p) {
  vec3 i = floor(p), f = fract(p); f = f * f * (3. - 2. * f);
  return mix(mix(mix(hash1(i), hash1(i + vec3(1, 0, 0)), f.x), mix(hash1(i + vec3(0, 1, 0)), hash1(i + vec3(1, 1, 0)), f.x), f.y),
             mix(mix(hash1(i + vec3(0, 0, 1)), hash1(i + vec3(1, 0, 1)), f.x), mix(hash1(i + vec3(0, 1, 1)), hash1(i + vec3(1, 1, 1)), f.x), f.y), f.z);
}
float cloudy(vec3 p) { return .5333 * noise(p) + .2667 * noise(p * 2.03 + 17.1) + .1333 * noise(p * 4.12 + 31.7) + .0667 * noise(p * 8.36 + 5.3); }
float puffs(vec3 p) { return .65 * noise(p) + .35 * noise(p * 2.6 + 9.7); }
vec3 skyAt(vec3 d) { return d.y < 0. ? mix(uHorizon, uHorizon * .25, min(1., -d.y * 6.)) : mix(uHorizon, uTop, pow(d.y, .55)); }
// how much light of the beams reaches a place
vec3 beamsAt(vec3 p) { vec3 s = vec3(0.); for (int i = 0; i < ${BEAMS}; i++) { vec3 d = p - uBeamAt[i]; float r = max(length(d), .01), c = dot(d / r, uBeamDir[i]); s += uBeamCol[i] * smoothstep(uBeamCos[i], mix(uBeamCos[i], 1., .6), c) / (1. + r * r * .0012); } return s; }
// how much light of the lamps reaches a place, whatever way it faces
vec3 lampsAt(vec3 p, float near) { vec3 s = vec3(0.); for (int i = 0; i < ${LAMPS}; i++) { vec3 d = uLampAt[i] - p; s += uLampCol[i] / (1. + dot(d, d) * near); } return s; }
`;
const END = '\n#include <tonemapping_fragment>\n#include <colorspace_fragment>\n}', FOG_END = '\n#include <fog_fragment>' + END;

/** Once a frame, with the seconds since the start. */
function tick(seconds) {
  for (const m of moving) m.update(Math.min(.1, Math.max(0, seconds - m.at0))), m.at0 = seconds;
  shared.uTime.value = seconds;
  const lit = (l) => { let p = l; while (p.visible && p.parent) p = p.parent; return p.visible && !!p.isScene; }; // what was taken out of the scene gives no light
  const sea = seas.find(lit); shared.uSea.value = sea ? sea.getWorldPosition(here).y + .35 * sea.material.uniforms.uHigh.value : -1e4;
  lamps.sort((a, b) => lit(b) - lit(a));
  for (let i = 0; i < lamps.length; i++) {
    const l = lamps[i], d = l.userData, f = d.flicker ? 1 - d.flicker * (.5 + .5 * Math.sin(seconds * 11.3 + d.seed) * Math.sin(seconds * 7.1 + d.seed * 3)) : 1, k = Math.max(0, num(d.strength, 1)) * f;
    d.light.intensity = 12 * k; if (d.halo) d.halo.material.opacity = Math.min(1, .5 * k ** .5);
    if (i < LAMPS) { l.getWorldPosition(shared.uLampAt.value[i]); shared.uLampCol.value[i].copy(d.colour).multiplyScalar(lit(l) ? k : 0); }
  }
  for (let i = 0; i < Math.min(BEAMS, beams.length); i++) { const b = beams[i]; b.getWorldPosition(shared.uBeamAt.value[i]); shared.uBeamDir.value[i].set(0, 0, 1).applyQuaternion(b.getWorldQuaternion(turn)); shared.uBeamCol.value[i].copy(b.userData.colour).multiplyScalar(lit(b) ? b.userData.strength : 0); shared.uBeamCos.value[i] = b.userData.cos; }
}

// ---- sky -------------------------------------------------------------------------------------------------------------
let dome = null;
/** The sky all around: stars, clouds that drift, a round moon or a sun, and the light it gives. */
function sky(o) {
  o = said(o); const day = !!o.sun, top = col(o.top, day ? '#2f6fb5' : '#060a18'), horizon = col(o.horizon, day ? '#c4d8e6' : '#1d2a44'), g = new THREE.Group();
  const m = o.moon === false && !day ? null : said({ at: [40, 30, -100], size: day ? 2.2 : 3, colour: day ? '#fff0d2' : '#fdf0d6', strength: day ? 3 : .8, ...(typeof o.sun === 'object' ? o.sun : typeof o.moon === 'object' ? o.moon : {}) });
  const k = m ? num(m.light, num(m.strength, 1)) : 0; shared.uTop.value.copy(top); shared.uHorizon.value.copy(horizon); shared.uSunCol.value.copy(m ? col(m.colour) : col('#000')).multiplyScalar(k); if (m) shared.uSun.value.copy(vec(m.at, [40, 30, -100]).normalize());
  const mat = material({ side: THREE.BackSide, depthWrite: false }, { uStars: u(num(o.stars, day ? 0 : .6)), uMoon: u(col(m ? m.colour : '#000')), uSize: u(m ? THREE.MathUtils.degToRad(num(m.size, 3)) : 0), uDay: u(day ? 1 : 0), uClouds: u(num(o.clouds, .3)), uCloudCol: u(col(o.cloudColour, day ? '#f4f6f8' : mix(horizon, '#7f93b4', .22))), uDrift: u(num(o.drift, 1)), uAurora: u(num(o.aurora, 0)), uAurA: u(col(o.auroraColour, '#38f0a0')), uAurB: u(col(o.auroraTop, '#8a4cff')) }, /* glsl */`
    varying vec3 vDir;
    void main() { vDir = position; gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.); }`, /* glsl */`
    varying vec3 vDir; uniform float uStars, uSize, uClouds, uDrift, uDay, uAurora; uniform vec3 uMoon, uCloudCol, uAurA, uAurB;
    float stars(vec3 d, float n, float few) {
      vec3 p = d * n, i = floor(p), r = hash3(i); if (r.x < few) return 0.;
      return (pow(r.y, 7.) * 2.2 + .16) * smoothstep(.17, .0, length(p - i - .25 - .5 * hash3(i + 7.))) * (.78 + .22 * sin(uTime * (1. + 3. * r.z) + r.x * 90.));
    }
    // curtains of light that hang in the sky: the same folded line looked at in many heights, greener below
    vec3 aurora(vec3 d) {
      vec3 s = vec3(0.); if (d.y < .02) return s; float lit = hash1(vec3(gl_FragCoord.xy, 3.)) * .035;
      for (int i = 0; i < 30; i++) { float h = float(i) / 30. + lit; vec2 q = d.xz * ((1. + h * .75) / (d.y + .10)); float w = noise(vec3(q.x * .5, uTime * .03, q.y * .5)) * 3.2, n = q.y * .55 + w + .35 * noise(vec3(q * 1.7, uTime * .06)), l = abs(fract(n * .5) - .5) * 2.;
        float fold = smoothstep(.10, .0, abs(l - .5)) * (.35 + .65 * noise(vec3(q.x * 5. + w * 4., q.y * 5., uTime * .35))) * smoothstep(.25, .6, noise(vec3(q * .35 + 7., uTime * .02))); s += mix(uAurA, uAurB, smoothstep(.15, .95, h)) * fold * exp(-h * 2.6) * smoothstep(0., .06, h); }
      return s * .16 * smoothstep(.02, .22, d.y);
    }
    void main() {
      vec3 d = normalize(vDir), c = skyAt(d); float ang = uSize > 0. ? acos(clamp(dot(d, uSun), -1., 1.)) : 9., disc = uSize > 0. ? smoothstep(uSize * .5, uSize * .475, ang) : 0.;
      if (d.y > 0. && uStars > 0.) c += vec3(.82, .9, 1.) * (stars(d, 95., .955 - .1 * uStars) + stars(d, 170., .97 - .1 * uStars) + .6 * stars(d, 260., .97 - .06 * uStars)) * uStars * smoothstep(0., .25, d.y) * (1. - disc) * 1.7;
      if (uAurora > 0.) c += aurora(d) * uAurora;
      if (uSize > 0.) { c += uMoon * mix(.24 * exp(-ang * 14.) + .10 * exp(-ang * 3.2), .30 * exp(-ang * 9.) + .07 * exp(-ang * 2.6), uDay);
        float cr = smoothstep(.42, .66, cloudy(d * (9. / uSize))); c = mix(c, uMoon * mix(1.75 - .75 * cr, 9., uDay), disc); }
      if (uClouds > 0. && d.y > .005) {
        vec2 q = d.xz / (d.y + .16); vec3 w = vec3(uTime * .012 * uDrift, 0., uTime * .007 * uDrift); float f = cloudy(vec3(q * .8, 0.).xzy + w), n = cloudy(vec3(q * 2.3, 4.).xzy - w * 1.6), dens = f * .72 + n * .28;
        float a = smoothstep(.78 - .52 * uClouds, 1.02 - .52 * uClouds, dens) * smoothstep(0., .16, d.y), thick = smoothstep(.6 - .3 * uClouds, .95 - .3 * uClouds, dens);
        vec3 lit = uCloudCol * mix(1.25, .5, thick) + uSunCol * mix(.42 * exp(-ang * 3.4), .03 + .09 * exp(-ang * 2.), uDay) * (1.2 - thick);
        c = mix(c, lit + uMoon * disc * .9 * (1. - thick), a * mix(.94, .88, uDay)); }
      gl_FragColor = vec4(c, 1.);${END}`);
  dome = new THREE.Mesh(new THREE.SphereGeometry(1, 48, 32), mat); dome.renderOrder = -100; dome.frustumCulled = false; dome.matrixAutoUpdate = false;
  dome.onBeforeRender = function (r, s, cam) { cam.getWorldPosition(here); const z = Math.min(900, cam.far * .9); this.matrixWorld.makeScale(z, z, z).setPosition(here); };
  g.add(dome); g.userData = { sky: dome };
  if (k > 0) { const l = new THREE.DirectionalLight(m.colour, k); l.position.copy(shared.uSun.value).multiplyScalar(60); const sh = num(m.shadow ?? o.shadow, (m.shadow ?? o.shadow) ? 20 : 0); if (sh) { l.castShadow = true; l.shadow.mapSize.set(2048, 2048); const c = l.shadow.camera; c.left = c.bottom = -sh; c.right = c.top = sh; c.far = 160; l.shadow.bias = -.0006; l.shadow.normalBias = .03; } g.add(l, l.target); g.userData.light = l; }
  const h = num(o.ambient, 1); if (h > 0) { const l = new THREE.HemisphereLight(mix(top, horizon, .5).multiplyScalar(1.6), mix(horizon, '#000', .6), 2.2 * h); g.add(l); g.userData.ambient = l; }
  return g;
}

// ---- light -----------------------------------------------------------------------------------------------------------
let soft;
// A lamp is as wide as a lantern, not a point: what stands right beside it is lit well, not burnt out.
THREE.ShaderChunk.lights_pars_begin = THREE.ShaderChunk.lights_pars_begin.replace('max( pow( lightDistance, decayExponent ), 0.01 )', '( pow( lightDistance, decayExponent ) + .3 * min( decayExponent, 1. ) )');
/** A soft round glow that always looks at the camera. */
function glow(o) {
  o = said(o); if (!soft) { const c = document.createElement('canvas'); c.width = c.height = 128; const x = c.getContext('2d'), g = x.createRadialGradient(64, 64, 0, 64, 64, 64); for (let i = 0; i <= 16; i++) g.addColorStop(i / 16, `rgba(255,255,255,${((1 - i / 16) ** 2.6).toFixed(3)})`); x.fillStyle = g; x.fillRect(0, 0, 128, 128); soft = new THREE.CanvasTexture(c); }
  const s = new THREE.Sprite(new THREE.SpriteMaterial({ map: soft, color: mix(o.colour ?? '#ffb765', '#ffffff', .12), opacity: num(o.strength, .6), transparent: true, blending: THREE.AdditiveBlending, depthWrite: false, fog: false })); s.scale.setScalar(num(o.size, 1.5)); put(s, o.at, [0, 0, 0]); s.renderOrder = 4; return s;
}

/** A lamp: a bright bulb, the glow around it and its light. Water, grass, mist and rain catch the light of eight of them. */
function lamp(o) {
  o = said(o); const c = col(o.colour, '#ffb765'), k = num(o.strength, 1), size = num(o.size, .08), g = new THREE.Group(); put(g, o.at, [0, 0, 0]);
  if (o.bulb !== false) { const b = new THREE.Mesh(new THREE.SphereGeometry(size, 20, 14), new THREE.MeshBasicMaterial({ color: mix(c, '#ffffff', .35).multiplyScalar(2.6), fog: false })); g.add(b); g.userData.bulb = b; }
  const l = new THREE.PointLight(c, 12 * k, num(o.distance, 0), 2); l.visible = o.light ?? lamps.length < 12; if (o.shadow && l.visible && lamps.filter((x) => x.userData.light.castShadow).length < 4) { l.castShadow = true; l.shadow.mapSize.set(1024, 1024); l.shadow.bias = -.04 / l.shadow.camera.far; /* 4 cm: it's a share of how far the light sees */ l.shadow.normalBias = .02; l.shadow.camera.near = Math.max(.02, size * 1.1); } l.shadow.camera.userData.of = g; g.add(l);
  Object.assign(g.userData, { colour: c, strength: k, light: l, flicker: num(o.flicker, 0), seed: lamps.length * 5.3 }); if (o.halo !== 0 && o.halo !== false) { const h = glow({ colour: c, size: num(o.halo, .35 + size * 12), strength: .5 }); g.add(h); g.userData.halo = h; }
  for (const k of ['strength', 'intensity']) Object.defineProperty(g, k, { get: () => g.userData.strength, set: (v) => { g.userData.strength = v; } });
  lamps.push(g); return g;
}

/** A beam of light through the air, as from a lighthouse or a torch. It shines along its +Z: beam.lookAt(x, y, z), or turn the group it's in. */
function beam(o) {
  o = said(o); const L = num(o.length, 60), R = num(o.width, L * .16) / 2, r0 = num(o.start, .15), c = col(o.colour, '#ffe9b8'), k = num(o.strength, 1), g = new THREE.Group(), geo = new THREE.CylinderGeometry(R, r0, L, 72, 24, true); geo.translate(0, L / 2, 0); geo.rotateX(Math.PI / 2); put(g, o.at, [0, 0, 0]);
  const mat = material({ transparent: true, depthWrite: false, side: THREE.DoubleSide, blending: THREE.AdditiveBlending }, { uLong: u(L), uCol: u(mix(c, '#ffffff', .1)), uK: u(k), uDust: u(num(o.dust, .7)) }, /* glsl */`
    varying vec3 vAt, vN; varying float vT; uniform float uLong;
    void main() { vT = position.z / uLong; vec4 w = modelMatrix * vec4(position, 1.); vAt = w.xyz; vN = normalize(mat3(modelMatrix) * vec3(normal.xy, 0.)); gl_Position = projectionMatrix * viewMatrix * w; }`, /* glsl */`
    varying vec3 vAt, vN; varying float vT; uniform float uK, uDust; uniform vec3 uCol;
    void main() { vec3 V = normalize(cameraPosition - vAt); float f = pow(abs(dot(normalize(vN), V)), 2.4), far = max(0., 1. - vT), n = mix(1., .3 + 1.4 * puffs(vAt * .24 + vec3(uTime * .12, 0., uTime * .05)), uDust);
      float a = f * far * (.35 + .65 * far) * n * uK * .5 * smoothstep(.0, .02, vT) * smoothstep(.2, 2., length(cameraPosition - vAt)); gl_FragColor = vec4(uCol * a, a);${END}`);
  const b = new THREE.Mesh(geo, mat); b.frustumCulled = false; b.renderOrder = 6; g.add(b); const angle = Math.atan2(R - r0, L); if (num(o.light, 1) > 0) { const s = new THREE.SpotLight(c, 260 * k * num(o.light, 1), 0, Math.min(1.5, angle * 1.15), .5, 1.6); s.target.position.set(0, 0, 10); g.add(s, s.target); g.userData.light = s; if (o.shadow) { s.castShadow = true; s.shadow.mapSize.set(1024, 1024); s.shadow.bias = -.002; } }
  Object.assign(g.userData, { colour: c, strength: k, cos: Math.cos(angle * 1.1), cone: b }); beams.push(g); return g;
}

// ---- water -----------------------------------------------------------------------------------------------------------
let mirroring = false;
/** Open water: waves that roll, and in it everything that stands above it, the moon's path and the lamps. */
function water(o) {
  o = said(o); const [sx, sz] = pair(o.size, 400), n = Math.min(500, Math.round(num(o.detail, 280))), geo = new THREE.PlaneGeometry(2, 2, n, n), p = geo.attributes.position, ix = geo.index.array;
  const f = (v) => Math.sign(v) * (Math.abs(v) * .16 + Math.abs(v) ** 3 * .84) / 2; for (let i = 0; i < p.count; i++) p.setXYZ(i, f(p.getX(i)) * sx, 0, f(p.getY(i)) * sz); for (let i = 0; i < ix.length; i += 3) { const t = ix[i]; ix[i] = ix[i + 1]; ix[i + 1] = t; }
  const a = num(o.wind, .6), high = num(o.waves, .3), long = num(o.length, 1), waves = own(6, (_, i) => { const d = a + (i % 2 ? 1 : -1) * (.18 + i * .16); return new THREE.Vector4(Math.cos(d), Math.sin(d), Math.PI * 2 / ([23, 13.7, 7.9, 4.6, 2.7, 1.6][i] * long), [.5, .31, .18, .1, .05, .025][i]); });
  const deep = col(o.colour, '#06141c'), mirror = o.mirror === false ? null : new THREE.WebGLRenderTarget(4, 4, { type: THREE.HalfFloatType, samples: 2 }), mM = new THREE.Matrix4();
  const mat = material({ fog: true, transparent: num(o.puddles, 0) > 0 || num(o.clear, 0) > 0, depthWrite: !(num(o.puddles, 0) > 0) }, { uClear: u(Math.min(1, num(o.clear, 0))), uPuddles: u(num(o.puddles, 0)), uWave: u(waves), uHigh: u(high), uDeep: u(deep), uCrest: u(col(o.crest, mix(deep, '#6fb0b4', .4))), uFoam: u(num(o.foam, .18)), uRipple: u(num(o.ripples, 1)), uSpeed: u(num(o.speed, 1)), uRain: u(num(o.rain, 0)), tMirror: u(mirror ? mirror.texture : null), uMirrorM: u(mM), uLevel: u(0), uHas: u(mirror ? 1 : 0), uSees: u(0) }, /* glsl */`
    varying vec3 vAt, vN; varying float vTop; uniform float uHigh, uSpeed; uniform vec4 uWave[6];
    #include <fog_pars_vertex>
    void main() {
      vec3 p0 = (modelMatrix * vec4(position, 1.)).xyz, p = p0, tx = vec3(1., 0., 0.), tz = vec3(0., 0., 1.); float top = 0., calm = 1. / (1. + length(p0 - cameraPosition) * .004);
      for (int i = 0; i < 6; i++) { vec4 w = uWave[i]; float A = w.w * uHigh * calm, k = w.z, th = k * dot(w.xy, p0.xz) - sqrt(9.81 * k) * .8 * uSpeed * uTime, s = sin(th), c = cos(th), q = .75 * k * A;
        p += vec3(-w.x * A * .75 * s, A * c, -w.y * A * .75 * s); top += w.w * c; tx += vec3(-w.x * w.x * q * c, -w.x * k * A * s, -w.x * w.y * q * c); tz += vec3(-w.x * w.y * q * c, -w.y * k * A * s, -w.y * w.y * q * c); }
      vN = normalize(cross(tz, tx)); vAt = p; vTop = top; vec4 mvPosition = viewMatrix * vec4(p, 1.); gl_Position = projectionMatrix * mvPosition;
      #include <fog_vertex>
    }`, /* glsl */`
    varying vec3 vAt, vN; varying float vTop; uniform float uFoam, uRipple, uSpeed, uHigh, uRain, uLevel, uHas, uSees, uPuddles, uClear; uniform vec3 uDeep, uCrest; uniform sampler2D tMirror; uniform mat4 uMirrorM;
    #include <fog_pars_fragment>
    vec2 rings(vec2 q, float t) { vec2 s = vec2(0.); for (int k = 0; k < 3; k++) { vec2 g = q * (1.6 + float(k) * .7) + float(k) * 13.7, i = floor(g), f = fract(g); vec3 h = hash3(vec3(i, float(k))); float ph = t * (.55 + .4 * h.z) + h.x * 7., life = fract(ph); vec3 h2 = hash3(vec3(i + floor(ph) * 3.1, float(k) + 5.));
        if (h2.z > uRain) continue; vec2 d = f - (.3 + .4 * h2.xy); float r = length(d) + 1e-4, w = (r - life * .3) * 38.; s += d / r * sin(w) * exp(-w * w * .10) * (1. - life) * smoothstep(0., .06, life); } return s; }
    void main() {
      vec3 V = cameraPosition - vAt; float far = length(V), t = uTime * uSpeed, there = 1.; V /= far; vec2 q = vAt.xz; if (uPuddles > 0.) { float m = cloudy(vec3(q.x * .5, 8., q.y * .5)) * 1.15; there = smoothstep(.86 - .62 * uPuddles, .93 - .62 * uPuddles, m); if (there < .01) discard; } float e = .1, fade = 1. / (1. + far * .045);
      vec3 a = vec3(q.x * 1.5 + t * .20, q.y * 1.5, t * .33), b = vec3(q.x * 4.7 - t * .37, q.y * 4.7 + t * .2, t * .6 + 9.);
      float n0 = noise(a) + .4 * noise(b), nx = noise(a + vec3(e * 1.5, 0., 0.)) + .4 * noise(b + vec3(e * 4.7, 0., 0.)), nz = noise(a + vec3(0., e * 1.5, 0.)) + .4 * noise(b + vec3(0., e * 4.7, 0.));
      vec2 rip = vec2(n0 - nx, n0 - nz) / e * .05 * uRipple * fade; if (uRain > 0. && far < 40.) rip += rings(q, uTime) * .16 * (1. - far / 40.);
      vec3 N = normalize(vN + vec3(rip.x, 0., rip.y)); float nv = dot(N, V); if (nv < .03) { N = normalize(N + V * (.03 - nv)); nv = .03; }
      float F = .025 + .975 * pow(1. - nv, 5.); vec3 R = reflect(-V, N); R.y = abs(R.y); vec3 r = skyAt(R);
      if (uHas * uSees > .5) { vec4 m = uMirrorM * vec4(vAt.x, uLevel, vAt.z, 1.); vec2 uv = m.xy / m.w + vec2(N.x, N.z) * vec2(.10, .22) * (.35 + .65 * min(1., far * .1)); vec3 s = vec3(0.); float sp = .012 * uRipple; for (int i = 0; i < 5; i++) s += min(texture2D(tMirror, clamp(uv + vec2(0., (float(i) - 2.) * sp), .002, .998)).rgb, vec3(12.)); r = s / 5.; }
      vec3 body = mix(uDeep, uCrest, clamp(.18 + .5 * vTop, 0., 1.) * .6) * (.25 + 1.2 * (uHorizon + uTop) + .35 * uSunCol * max(uSun.y, 0.) + .5 * lampsAt(vAt, .5)), c = mix(body, r, F);
      float g = max(dot(R, uSun), 0.); c += uSunCol * (pow(g, 900.) * 4. + pow(g, 90.) * .13) * smoothstep(-.02, .1, uSun.y);
      for (int i = 0; i < ${LAMPS}; i++) { vec3 L = uLampAt[i] - vAt; float d = length(L); L /= d; float s = max(dot(R, L), 0.); c += uLampCol[i] * (pow(s, 420.) * 3. + pow(s, 70.) * .2) / (1. + d * .12); }
      c += beamsAt(vAt) * (.05 + .25 * F) * (.4 + n0);
      if (uFoam > 0.) { float w = smoothstep(.45, 1.1, vTop * 1.3 + (noise(vec3(q * 1.9, t * .3)) - .45) * 1.5) * smoothstep(.36, .74, .6 * noise(vec3(q * 9., t * .5)) + .4 * noise(vec3(q * 21., t * .7))) * min(1., uHigh * uHigh * 8.); c = mix(c, (uHorizon + uTop + uSunCol * .35 + .04) * 1.2 + .3 * lampsAt(vAt, .3) + beamsAt(vAt), clamp(w * uFoam, 0., .85)); }
      gl_FragColor = vec4(c, uPuddles > 0. ? there * clamp(.45 + 2.5 * F, 0., 1.) : 1. - uClear * clamp(.95 - 2.2 * F - .22 * dot(c, vec3(.4)), 0., 1.));${FOG_END}`);
  const w = new THREE.Mesh(geo, mat); w.frustumCulled = false; put(w, o.at, [0, 0, 0]); w.userData.waves = waves; seas.push(w); if (!mat.transparent) w.renderOrder = 2; // after the lids of the boats in it (keepDry)
  if (mirror) {
    const cam2 = new THREE.PerspectiveCamera(), plane = new THREE.Plane(), clip = new THREE.Vector4(), q = new THREE.Vector4(), size2 = new THREE.Vector2(), up = V(0, 1, 0), at = V(0, 0, 0), eye = V(0, 0, 0), aim = V(0, 0, 0), m = new THREE.Matrix4();
    w.onBeforeRender = (r, s, cam) => {
      at.setFromMatrixPosition(w.matrixWorld); mat.uniforms.uLevel.value = at.y; eye.setFromMatrixPosition(cam.matrixWorld); const sees = !mirroring && cam.isPerspectiveCamera && eye.y > at.y; mat.uniforms.uSees.value = sees ? 1 : 0; if (!sees) return; // another water's mirror, or from below: only the sky in it
      const now = r.getRenderTarget(); if (now) size2.set(now.width, now.height); else r.getDrawingBufferSize(size2); const W = Math.max(64, Math.min(1400, Math.round(size2.x * .6))), H = Math.max(64, Math.round(W * size2.y / size2.x)); if (mirror.width !== W || mirror.height !== H) mirror.setSize(W, H);
      m.extractRotation(cam.matrixWorld); aim.set(0, 0, -1).applyMatrix4(m); cam2.position.set(eye.x, 2 * at.y - eye.y, eye.z); cam2.up.set(0, 1, 0).applyMatrix4(m).reflect(up); cam2.lookAt(eye.x + aim.x, 2 * at.y - eye.y - aim.y, eye.z + aim.z); cam2.near = cam.near; cam2.far = cam.far; cam2.updateMatrixWorld(); cam2.projectionMatrix.copy(cam.projectionMatrix);
      mM.set(.5, 0, 0, .5, 0, .5, 0, .5, 0, 0, .5, .5, 0, 0, 0, 1).multiply(cam2.projectionMatrix).multiply(cam2.matrixWorldInverse);
      plane.setFromNormalAndCoplanarPoint(up, at).applyMatrix4(cam2.matrixWorldInverse); clip.set(plane.normal.x, plane.normal.y, plane.normal.z, plane.constant); const P = cam2.projectionMatrix.elements; q.set((Math.sign(clip.x) + P[8]) / P[0], (Math.sign(clip.y) + P[9]) / P[5], -1, (1 + P[10]) / P[14]); clip.multiplyScalar(2 / clip.dot(q)); P[2] = clip.x; P[6] = clip.y; P[10] = clip.z + 1 - .003; P[14] = clip.w; cam2.projectionMatrixInverse.copy(cam2.projectionMatrix).invert();
      const sh = r.shadowMap.autoUpdate, tone = r.toneMapping; mirroring = true; w.visible = false; r.shadowMap.autoUpdate = false; r.toneMapping = THREE.NoToneMapping; r.setRenderTarget(mirror); r.state.buffers.depth.setMask(true); r.state.buffers.color.setMask(true); r.clear(); /* (both may be off, after a lid) */ r.render(s, cam2); r.setRenderTarget(now); r.shadowMap.autoUpdate = sh; r.toneMapping = tone; w.visible = true; mirroring = false;
    };
  }
  w.waterHeight = w.heightAt = w.getHeight = (...p) => waterHeight(w, ...p.slice(-2)); w.float = (boat, o) => float(boat, w, o); // asked of the water itself
  return w;
}

/** Puddles on the ground after the rain: they lie just above it and mirror what stands around them. */
function puddles(o) { o = said(o); const w = water({ size: 60, detail: 1, foam: 0, ripples: .35, colour: '#04070a', ...o, waves: 0, puddles: Math.max(.05, Math.min(1, num(o.amount, .5))) }); w.position.y += .012; w.renderOrder = 1; return w; }

/** How high the water stands at a place, so that a boat can ride on it. */
function waterHeight(w, x, z) { const v = w.material.uniforms; let y = w.position.y; for (const k of v.uWave.value) y += k.w * v.uHigh.value * Math.cos(k.z * (k.x * x + k.y * z) - Math.sqrt(9.81 * k.z) * .8 * v.uSpeed.value * v.uTime.value); return y; }
/** Keeps the water out of a boat: an unseen lid on the hollow of its hull, drawn right before the water, which then isn't drawn behind it.
    Seen from above on a small grid, the hollow is what rain would fill up to the rim, thwarts and all, if it goes down below the waterline.
    A hull that's drawn from outside alone is drawn from inside as well from then on. */
const lids = new WeakMap(), unseen = new THREE.MeshBasicMaterial({ colorWrite: false, side: THREE.DoubleSide });
function keepDry(boat, level) {
  const had = lids.get(boat), n = boat.children.length - (had?.lid?.parent === boat ? 1 : 0); if (had && (had.n === n || had.times > 5)) return;
  if (had?.lid) { boat.remove(had.lid); had.lid.geometry.dispose(); } const now = { n, times: (had?.times ?? 0) + 1, lid: null }; lids.set(boat, now);
  boat.updateWorldMatrix(true, true); const back = boat.matrixWorld.clone().invert(), M = new THREE.Matrix4(), box = new THREE.Box3(), v = V(0, 0, 0), parts = [];
  boat.traverse((m) => {
    const p = m.isMesh && !m.isSkinnedMesh && !m.isInstancedMesh && m.visible && m.geometry.attributes.position, a = [m.material].flat()[0]; if (!p || p.count > 3e5 || !a || a.transparent || a.isShaderMaterial) return;
    M.multiplyMatrices(back, m.matrixWorld); const q = new Float32Array(p.count * 3); for (let i = 0; i < p.count; i++) { v.fromBufferAttribute(p, i).applyMatrix4(M); box.expandByPoint(v); q[i * 3] = v.x; q[i * 3 + 1] = v.y; q[i * 3 + 2] = v.z; }
    parts.push([q, m.geometry.index?.array, a.side, M.determinant() < 0, m]);
  });
  const W = box.max.x - box.min.x, D = box.max.z - box.min.z; if (!(Math.max(W, D) * boat.matrixWorld.getMaxScaleOnAxis() > 1)) return; // a paper lantern has no hold
  const step = Math.max(W, D) / 90, nx = Math.ceil(W / step) + 2, nz = Math.ceil(D / step) + 2, x0 = box.min.x - step, z0 = box.min.z - step, top = new Float32Array(nx * nz).fill(-1e9), dark = [];
  for (const [q, ix, side, turned, mesh] of parts) for (let t = 0, m = ix ? ix.length : q.length / 3; t + 2 < m; t += 3) {
    const a = 3 * (ix ? ix[t] : t), b = 3 * (ix ? ix[t + 1] : t + 1), c = 3 * (ix ? ix[t + 2] : t + 2), ax = (q[a] - x0) / step, az = (q[a + 2] - z0) / step, bx = (q[b] - x0) / step, bz = (q[b + 2] - z0) / step, cx = (q[c] - x0) / step, cz = (q[c + 2] - z0) / step;
    const k = (bz - az) * (cx - ax) - (bx - ax) * (cz - az); if (!k) continue; const hid = side !== 2 && (k > 0 === turned) === (side === 0) ? mesh : null; // not drawn from above
    for (let j = Math.max(0, Math.ceil(Math.min(az, bz, cz) - .5)), je = Math.min(nz - 1, Math.floor(Math.max(az, bz, cz) - .5)); j <= je; j++) for (let i = Math.max(0, Math.ceil(Math.min(ax, bx, cx) - .5)), ie = Math.min(nx - 1, Math.floor(Math.max(ax, bx, cx) - .5)); i <= ie; i++) {
      const x = i + .5 - ax, z = j + .5 - az, u = (z * (cx - ax) - x * (cz - az)) / k, w = ((bz - az) * x - (bx - ax) * z) / k; if (u < -1e-6 || w < -1e-6 || u + w > 1 + 1e-6) continue; const y = q[a + 1] + u * (q[b + 1] - q[a + 1]) + w * (q[c + 1] - q[a + 1]), e = j * nx + i; if (y > top[e]) { top[e] = y; dark[e] = hid; }
    }
  }
  const full = top.map((y) => y > -1e9 ? 1e9 : -1e9); for (let more = true, r = 0; more && r < 400; r++) { more = false; for (let n = full.length, f = 0; f < n; f++) { const e = r % 2 ? n - 1 - f : f; if (top[e] <= -1e9) continue; const y = Math.max(top[e], Math.min(full[e - 1], full[e + 1], full[e - nx], full[e + nx])); if (y < full[e]) { full[e] = y; more = true; } } }
  const at = [], wet = new Uint8Array(full.length), deep = (e) => full[e] > top[e] + .01;
  for (let e = 0; e < full.length; e++) if (!wet[e] && deep(e) && top[e] < level + .05) for (const next = [e]; next.length;) { const c = next.pop(); if (wet[c] || !deep(c)) continue; wet[c] = 1; next.push(c - 1, c + 1, c - nx, c + nx); }
  new Set(dark.filter((m, e) => m && wet[e])).forEach((m) => { const both = (a) => { a = a.clone(); a.side = THREE.DoubleSide; return a; }; m.material = Array.isArray(m.material) ? m.material.map(both) : both(m.material); });
  const over = (e) => { if (wet[e]) return true; for (let k = 0; k < 6 && top[e + k] > -1e9; k++) if (wet[e + k]) return true; return false; }; // and on through a mast or an oar
  for (let j = 1; j < nz - 1; j++) for (let i = 1; i < nx - 1; i++) if (wet[j * nx + i]) { const from = i; let y = 1e9; for (; over(j * nx + i); i++) y = Math.min(y, full[j * nx + i]); const [a, b, c, d] = [x0 + (from - .5) * step, x0 + (i + .5) * step, z0 + (j - .5) * step, z0 + (j + 1.5) * step]; y -= .004; at.push(a, y, c, a, y, d, b, y, c, b, y, c, a, y, d, b, y, d); }
  if (at.length < 18 * 4) return; const lid = now.lid = new THREE.Mesh(new THREE.BufferGeometry().setAttribute('position', new THREE.Float32BufferAttribute(at, 3)), unseen); lid.name = 'keeps the water out'; lid.renderOrder = 1; lid.raycast = () => {}; Object.defineProperty(lid, 'castShadow', { get: () => false, set() {} }); boat.add(lid);
}
/** Lets a boat ride on the water, which stays out of its hull: call it once a frame. draught is how deep it sits, length how long it is. */
function float(boat, w, o) { if (boat?.userData?.waves) [boat, w] = [w, boat]; o = said(o); keepDry(boat, num(o.draught, 0) / (boat.scale.y || 1)); const L = num(o.length, 2) / 2, d = num(o.draught, 0), x = boat.position.x, z = boat.position.z, a = boat.rotation.y, c = Math.cos(a) * L, s = Math.sin(a) * L; boat.position.y = waterHeight(w, x, z) - d; boat.rotation.order = 'YXZ'; boat.rotation.z = Math.atan2(waterHeight(w, x + c, z - s) - waterHeight(w, x - c, z + s), 2 * L); boat.rotation.x = -Math.atan2(waterHeight(w, x + s, z + c) - waterHeight(w, x - s, z - c), 2 * L); }

// ---- models and materials --------------------------------------------------------------------------------------------
const files = new Map(), moving = new Set(), down = V(0, -1, 0); let tools;
/** A 3D model from a file beside the page: a group that's there at once and is filled when the file has come. It stands on
 *  its own y = 0. With on, it stands on another thing, as high as that one is at this place, and moves along with it. */
function glb(file, o) {
  o = said(o); const g = new THREE.Group(), base = o.on?.isObject3D ? o.on : null, a = Array.isArray(o.at) ? o.at : null; g.name = String(file).split('/').pop().replace(/\.\w+$/, '');
  g.position.copy(base && a ? V(num(a[0], 0), 0, num(a[a.length - 1], 0)) : vec(o.at, [0, 0, 0])); g.rotation.y = num(o.turn, 0); if (base) { base.add(g); g.userData.stands = base; }
  tools ??= Promise.all(['loaders/GLTFLoader', 'utils/SkeletonUtils'].map((n) => import(`three/addons/${n}.js`))).then(([a, b]) => ({ loader: new a.GLTFLoader(), clone: b.clone }));
  if (!files.has(file)) files.set(file, tools.then((t) => t.loader.loadAsync(file)));
  g.userData.here = Promise.all([tools, files.get(file)]).then(async ([t, f]) => {
    const m = t.clone(f.scene), hold = new THREE.Group(); hold.add(m); hold.updateMatrixWorld(true);
    const b = new THREE.Box3().setFromObject(hold), c = b.getCenter(V(0, 0, 0)), s = num(o.height, 0) > 0 ? o.height / Math.max(1e-6, b.max.y - b.min.y) : num(o.scale, 1);
    hold.scale.setScalar(s); hold.position.set(-c.x * s, -b.min.y * s, -c.z * s); m.traverse((x) => { if (x.isMesh) { x.castShadow = x.receiveShadow = true; x.onBeforeShadow = (r, y, c, from, geo) => { if (within(from.userData.of) === g) { x.userData.whole = geo.drawRange.count; geo.drawRange.count = 0; } }; x.onAfterShadow = (r, y, c, from, geo) => { if (within(from.userData.of) === g) geo.drawRange.count = x.userData.whole; }; if (num(o.shine, 0) > 0) x.material = shining(x.material, o.shine); } }); g.add(hold);
    if (f.animations.length) { const want = String(o.play || 'idle').toLowerCase(), clip = f.animations.find((a) => a.name.toLowerCase() === want) || f.animations.find((a) => a.name.toLowerCase().includes(want)) || f.animations[0], mix = new THREE.AnimationMixer(m); mix.clipAction(clip).play(); mix.at0 = shared.uTime.value; moving.add(mix); }
    if (base) { await base.userData.here; stand(g, base, (b.max.x - b.min.x) * s, (b.max.z - b.min.z) * s); }
    for (let p = g; p; p = p.parent) if (lids.has(p)) { lids.get(p).lid?.removeFromParent(); lids.delete(p); } // a boat's hold is known only now
  }).catch((e) => console.error(`${file} couldn't be loaded: ${e.message}`));
  g.then = (ok, no) => { delete g.then; return g.userData.here.then(() => ok(g), no); }; // so that `await glb(…)` waits until it's there and stands
  return g;
}
// the thing a lamp hangs in. A thing throws no shadow of its own lamp: a light in a pot or a lantern has to get out of it
const within = (l) => { let p = l?.parent; while (p && !p.userData.here) p = p.parent; return p; };
// puts a thing down on what it stands on: rays from above, in the middle of it and round it, and the height most of them say
function stand(g, base, wide, long) {
  base.updateWorldMatrix(true, true); const mine = []; base.traverse((x) => { if (x.isMesh && x.visible) { let p = x; while (p && p !== base && !p.userData.stands) p = p.parent; if (p === base) mine.push(x); } });
  const high = 1e3, dir = down.clone().transformDirection(base.matrixWorld), ray = new THREE.Raycaster(V(0, 0, 0), dir), c = Math.cos(g.rotation.y), s = Math.sin(g.rotation.y), hits = [];
  for (const [x, z] of [[0, 0], [.33, 0], [-.33, 0], [0, .33], [0, -.33]]) {
    const at = V(g.position.x + x * wide * c + z * long * s, high, g.position.z - x * wide * s + z * long * c); ray.set(base.localToWorld(at), dir); const hit = ray.intersectObjects(mine, false)[0];
    if (hit) hits.push(base.worldToLocal(hit.point.clone()).y);
  }
  if (hits.length) g.position.y = hits.sort((a, b) => a - b)[hits.length >> 1];
  else console.warn(`${g.name} stands beside ${base.name || 'the thing it should stand on'}, not on it: at is [to the right, to the front] from that one's middle, in metres`);
}
// a material whose bright, coloured parts give light by themselves: lamp glass, flames, lit windows
const shiny = new Map();
function shining(m, k) {
  if (Array.isArray(m)) return m.map((x) => shining(x, k)); if (!m.isMeshStandardMaterial) return m; const key = m.uuid + k; if (shiny.has(key)) return shiny.get(key); const c = m.clone();
  if (!m.map) { const hi = Math.max(m.color.r, m.color.g, m.color.b), lo = Math.min(m.color.r, m.color.g, m.color.b); if (hi > .6 && hi - lo > .3) { c.emissive.copy(m.color); c.emissiveIntensity = k; } shiny.set(key, c); return c; }
  c.emissive.set('#ffffff'); c.emissiveMap = m.map; c.emissiveIntensity = k;
  c.onBeforeCompile = (s) => { s.fragmentShader = s.fragmentShader.replace('#include <emissivemap_fragment>', '#include <emissivemap_fragment>\n{ vec3 e = emissiveColor.rgb; float hi = max(e.r, max(e.g, e.b)), lo = min(e.r, min(e.g, e.b)); totalEmissiveRadiance *= smoothstep(.35, .9, hi) * smoothstep(.12, .45, hi - lo); }'); };
  shiny.set(key, c); return c;
}
/** The material of a ground or a wall that repeats, from its three files (assets/bricks.jpg, -normal.png, -rough.jpg): for
 *  a face so many metres wide and high; every is how many metres one picture covers. */
function surface(file, across, up, every) {
  file = String(file).replace(/\.(jpg|jpeg|png)$/i, ''); const e = num(every, 2), load = (end, colour) => { const t = new THREE.TextureLoader().load(file + end, undefined, undefined, () => console.error(`${file + end} couldn't be loaded`)); t.wrapS = t.wrapT = THREE.RepeatWrapping; t.repeat.set(num(across, 4) / e, num(up, 4) / e); t.anisotropy = 8; if (colour) t.colorSpace = THREE.SRGBColorSpace; return t; };
  const map = load('.jpg', true), rough = load('-rough.jpg'); return new THREE.MeshStandardMaterial({ map, normalMap: load('-normal.png'), roughnessMap: rough, aoMap: rough });
}
// It's a whole material. Given as the map of another one, which three.js answers with a black page, it lends that its pictures.
const set = THREE.Material.prototype.setValues; THREE.Material.prototype.setValues = function (v) {
  for (const k of ['map', 'normalMap', 'roughnessMap', 'aoMap']) if (v?.[k]?.isMaterial) {
    const from = v[k]; v = { ...v, [k]: from[k] || null }; if (k === 'map') for (const o of ['normalMap', 'roughnessMap', 'aoMap']) if (o in this && !v[o]) v[o] = from[o];
  }
  return set.call(this, v);
};

// ---- clouds from above -----------------------------------------------------------------------------------------------
/** A sea of clouds, seen from above: things can stand in it. at.y is its middle. */
function cloudSea(o) {
  o = said(o); const [sx, sz] = pair(o.size, 300), thick = num(o.height, 5), N = Math.min(40, Math.round(num(o.layers, 26))), geo = new THREE.InstancedBufferGeometry(), flat = new THREE.PlaneGeometry(sx, sz, 1, 1).rotateX(-Math.PI / 2); geo.index = flat.index; geo.attributes.position = flat.attributes.position; geo.setAttribute('aL', new THREE.InstancedBufferAttribute(new Float32Array(own(N, (_, i) => i / (N - 1))), 1)); geo.instanceCount = N;
  const mat = material({ fog: true, transparent: true, depthWrite: false }, { uThick: u(thick), uCol: u(col(o.colour, '#93a4c4')), uScale: u(1 / num(o.scale, 11)), uDrift: u(num(o.drift, 1)), uK: u(num(o.strength, 1)), uEdge: u(new THREE.Vector2(sx / 2, sz / 2)) }, /* glsl */`
    attribute float aL; varying vec3 vAt; varying float vL; varying vec2 vP; uniform float uThick;
    #include <fog_pars_vertex>
    void main() { vL = aL; vP = position.xz; vec4 w = modelMatrix * vec4(position.x, (aL - .5) * uThick, position.z, 1.); vAt = w.xyz; vec4 mvPosition = viewMatrix * w; gl_Position = projectionMatrix * mvPosition;
      #include <fog_vertex>
    }`, /* glsl */`
    varying vec3 vAt; varying float vL; varying vec2 vP; uniform float uScale, uDrift, uK; uniform vec2 uEdge; uniform vec3 uCol;
    #include <fog_pars_fragment>
    float heap(vec2 q) { vec3 w = vec3(uTime * .02 * uDrift, 0., uTime * .013 * uDrift); return cloudy(vec3(q.x, 0., q.y) * uScale + w) * .74 + .26 * puffs(vec3(q.x, 3., q.y) * uScale * 3.1 - w * 1.4); }
    void main() {
      float h = smoothstep(.26, .74, heap(vAt.xz)), a = smoothstep(vL - .05, vL + .16, h); if (a < .01) discard; float far = length(cameraPosition - vAt);
      vec2 s = normalize(uSun.xz + 1e-4); float hs = smoothstep(.26, .74, heap(vAt.xz + s * 1.1 / (uScale * 11.))), lit = clamp(.5 + (h - hs) * 2.4, 0., 1.);
      vec3 c = uCol * ((uHorizon * 1.3 + uTop * 1.6) * (.45 + .9 * vL) + uSunCol * (.10 + .75 * lit) * (.35 + .65 * vL) + lampsAt(vAt, .16) * 1.1 + beamsAt(vAt) * .8); c += uCol * uSunCol * .5 * pow(max(dot(normalize(vAt - cameraPosition), uSun), 0.), 8.) * (1. - h);
      gl_FragColor = vec4(c, a * uK * (.30 + .5 * (1. - vL)) * smoothstep(1., .82, length(vP / uEdge)) * smoothstep(.3, 2.5, far));${FOG_END}`);
  const m = new THREE.Mesh(geo, mat); m.frustumCulled = false; m.renderOrder = 2; put(m, o.at, [0, 0, 0]); return m;
}

// ---- grass -----------------------------------------------------------------------------------------------------------
/** Grass, wheat (ears: true) or reeds that bend in the wind, each blade by itself. ground(x, z) gives the height it stands at. */
function grass(o) {
  o = said(o); const n = Math.min(250000, Math.round(num(o.count, 60000))), A = pair(o.area, 30), H = num(o.height, .5), y = typeof o.ground === 'function' ? o.ground : () => 0, keep = typeof o.where === 'function' ? o.where : () => true, geo = new THREE.InstancedBufferGeometry(), S = 6, p = [], ix = [];
  for (let i = 0; i <= S; i++) p.push(-1, i / S, 0, 1, i / S, 0); for (let i = 0; i < S; i++) { const a = i * 2; ix.push(a, a + 1, a + 2, a + 1, a + 3, a + 2); } geo.setAttribute('position', new THREE.Float32BufferAttribute(p, 3)); geo.setIndex(ix);
  const at = new Float32Array(n * 3), r = new Float32Array(n * 4); let k = 0; for (let i = 0; i < n; i++) { const x = (Math.random() - .5) * A[0], z = (Math.random() - .5) * A[1]; if (!keep(x, z)) continue; at.set([x, num(y(x, z), 0), z], k * 3); r.set([Math.random(), Math.random(), Math.random(), Math.random()], k++ * 4); } geo.setAttribute('aAt', new THREE.InstancedBufferAttribute(at, 3)); geo.setAttribute('aR', new THREE.InstancedBufferAttribute(r, 4)); geo.instanceCount = k;
  const mat = material({ fog: true, side: THREE.DoubleSide }, { uH: u(H), uW: u(num(o.width, H * .016 + .004)), uWind: u(num(o.wind, .5)), uRoot: u(col(o.colour, '#22331a')), uTip: u(col(o.tip, '#a3b264')), uEar: u(o.ears ? 1 : 0) }, /* glsl */`
    attribute vec3 aAt; attribute vec4 aR; varying float vT, vR, vG; varying vec3 vAt, vN; uniform float uH, uW, uWind, uEar;
    #include <fog_pars_vertex>
    void main() {
      float t = position.y, h = uH * (.65 + .6 * aR.x), a = aR.y * 6.283; vec3 root = (modelMatrix * vec4(aAt, 1.)).xyz; vec2 side = vec2(cos(a), sin(a));
      float gust = cloudy(vec3(root.x * .10 - uTime * .55 * (.4 + uWind), 0., root.z * .10 - uTime * .3 * (.4 + uWind))), b = clamp(.16 + .45 * aR.z + uWind * (gust * 3.2 - .9) + .12 * uWind * sin(uTime * 3. + aR.w * 6.28), -.3, 1.8); vec2 dir = normalize(vec2(.85, .5) + side * .9 * (1. - .5 * min(1., uWind)));
      float th = b * t; vec2 f = abs(b) > .02 ? vec2(1. - cos(th), sin(th)) / b : vec2(0., t); vec3 up = vec3(dir.x * f.x, f.y, dir.y * f.x);
      float w = uW * (uEar > .5 ? .45 + 1.9 * smoothstep(.70, .78, t) * (1. - smoothstep(.93, 1., t)) : 1. - t * t); vec3 P = root + up * h + vec3(side.x, 0., side.y) * position.x * w;
      vT = t; vR = aR.w; vG = gust; vAt = P; vN = normalize(vec3(-side.y, .6, side.x)); vec4 mvPosition = viewMatrix * vec4(P, 1.); gl_Position = projectionMatrix * mvPosition;
      #include <fog_vertex>
    }`, /* glsl */`
    varying float vT, vR, vG; varying vec3 vAt, vN; uniform vec3 uRoot, uTip;
    #include <fog_pars_fragment>
    void main() {
      vec3 V = normalize(cameraPosition - vAt), k = mix(uRoot, uTip, vT * vT) * (.7 + .6 * vR), N = dot(vN, V) < 0. ? -vN : vN; float ao = .22 + .78 * vT;
      vec3 c = k * (uHorizon + uTop + .03) * 1.7 * ao * (.7 + .6 * vG) + k * uSunCol * ao * (.5 * abs(dot(N, uSun)) + 1.3 * pow(max(dot(-V, uSun), 0.), 5.) * vT) + k * beamsAt(vAt) * ao * 2.2;
      for (int i = 0; i < ${LAMPS}; i++) { vec3 L = uLampAt[i] - vAt; float r = length(L); L /= r; c += k * uLampCol[i] * ao * (3.4 * abs(dot(N, L)) + 1.4 * pow(max(dot(-V, L), 0.), 4.)) / (1. + r * r * .35); }
      gl_FragColor = vec4(c, 1.);${FOG_END}`);
  const g = new THREE.Mesh(geo, mat); g.frustumCulled = false; put(g, o.at, [0, 0, 0]); return g;
}

// ---- in the air ------------------------------------------------------------------------------------------------------
const cards = (n) => { const geo = new THREE.InstancedBufferGeometry(), r = new Float32Array(n * 4); for (let i = 0; i < r.length; i++) r[i] = Math.random(); geo.setAttribute('position', new THREE.Float32BufferAttribute([-1, -1, 0, 1, -1, 0, 1, 1, 0, -1, 1, 0], 3)); geo.setIndex([0, 1, 2, 0, 2, 3]); geo.setAttribute('aR', new THREE.InstancedBufferAttribute(r, 4)); geo.instanceCount = n; return geo; };
/** Banks of mist that drift through an area and catch the light. */
function mist(o) {
  o = said(o); const A = vec(o.area, [60, 4, 60]), mat = material({ transparent: true, depthWrite: false }, { uA: u(A), uSize: u(num(o.size, Math.max(A.x, A.z) * .15)), uCol: u(col(o.colour, '#8fa2b8')), uK: u(num(o.strength, .35)), uDrift: u(num(o.drift, 1)), uSoft: u(Math.min(1.6, Math.max(.1, A.y * .35))) }, /* glsl */`
    attribute vec4 aR; varying vec2 vUv; varying float vA, vS, vLow; varying vec3 vAt; uniform float uSize, uDrift; uniform vec3 uA;
    void main() { vec3 p = vec3(fract(aR.x + uTime * .006 * uDrift * (.5 + aR.w)) - .5, aR.y - .5, aR.z - .5) * uA; vec4 w = modelMatrix * vec4(p, 1.), v = viewMatrix * w; float s = uSize * (.6 + .8 * aR.w); vUv = position.xy; vS = aR.x * 40.; vA = (1. - smoothstep(.36, .5, abs(p.x / uA.x))) * smoothstep(s * .25, s * .9 + 2., -v.z); vec2 big = position.xy * vec2(s, min(s * .4, uA.y * .9)); v.xy += big; vAt = w.xyz + vec3(viewMatrix[0][0], viewMatrix[1][0], viewMatrix[2][0]) * big.x + vec3(viewMatrix[0][1], viewMatrix[1][1], viewMatrix[2][1]) * big.y;
      float mid = modelMatrix[3].y, low = mid - .5 * uA.y; vLow = uSea > low - 1. && uSea < mid + .5 * uA.y ? uSea : low < 0. && mid > 0. ? 0. : low; gl_Position = projectionMatrix * v; }`, /* glsl */`
    varying vec2 vUv; varying float vA, vS, vLow; varying vec3 vAt; uniform float uK, uSoft; uniform vec3 uCol; // it thins out above the water or the ground, or each bank would end there in a line
    void main() { float d = 1. - smoothstep(.1, 1., length(vUv)), n = .7 * noise(vec3(vUv * vec2(1.7, 1.) + vS, uTime * .04 + vS)) + .3 * noise(vec3(vUv * vec2(4.6, 2.6) + vS, uTime * .07)); vec3 c = uCol * ((uHorizon + uTop * .5) * 1.5 + uSunCol * (.12 + .8 * pow(max(dot(normalize(vAt - cameraPosition), uSun), 0.), 6.)) + .02 + lampsAt(vAt, .10) * 1.1 + beamsAt(vAt) * 1.4); gl_FragColor = vec4(c, d * smoothstep(.2, .8, n) * vA * uK * smoothstep(0., uSoft, vAt.y - vLow));${END}`);
  const m = new THREE.Mesh(cards(Math.min(200, Math.round(num(o.count, 40)))), mat); m.frustumCulled = false; m.renderOrder = 5; put(m, o.at, [0, A.y / 2, 0]); return m;
}

const KINDS = { // n how many, size in metres, fall in metres a second, sway, add: it glows by itself
  dust: { n: 700, size: .012, fall: .02, sway: .3, colour: '#ffe7bd', add: .5, soft: 1 }, snow: { n: 5000, size: .03, fall: -.9, sway: .6, colour: '#eef4ff', soft: 1 }, rain: { n: 5000, size: .0042, long: 60, fall: -13, sway: 0, colour: '#b4c6dc', a: .28 }, embers: { n: 300, size: .016, fall: 1.1, sway: 1, colour: '#ff8a35', add: 1.6, soft: 1, blink: 1 },
  fireflies: { n: 90, size: .05, fall: .03, sway: 1.6, colour: '#d8ff7a', add: 1.4, soft: 1, blink: 2 }, petals: { n: 300, size: .05, fall: -.55, sway: 1.2, colour: '#f3b4c4', turn: 1 }, leaves: { n: 220, size: .075, fall: -.8, sway: 1.5, colour: '#b5652a', turn: 1 }, bubbles: { n: 220, size: .03, fall: .5, sway: .4, colour: '#cfe8ff', add: .6, ring: 1 }, stars: { n: 260, size: .05, fall: 0, sway: .3, colour: '#dfe9ff', add: 1.6, soft: 1, blink: 3 } };
/** Small things in the air: 'dust', 'snow', 'rain', 'embers', 'fireflies', 'petals', 'leaves', 'bubbles' or 'stars'. */
function particles(kind, o) {
  if (kind && typeof kind === 'object') { o = kind; kind = o.kind || o.type; } o = said(o); const K = KINDS[String(kind).toLowerCase()] || KINDS.dust, A = vec(o.area, [20, 10, 20]), w = Array.isArray(o.wind) ? [num(o.wind[0], 0), num(o.wind[o.wind.length - 1], 0)] : [num(o.wind, 0), 0];
  let big = num(o.size, K.size) / K.size, few = 1; if (K.add && !K.long) { few = Math.min(1, Math.max(.1, (A.x * A.y * A.z / 4000) ** .6)); if (K === KINDS.dust) big = Math.min(big, 1.1); } if (K.long) big = Math.min(1.5, Math.max(.6, Math.pow(big, .4))); // rain is asked for by the drop, .02 or .05, and that drawn as a streak is a curtain
  const mat = material({ transparent: true, depthWrite: false, blending: K.add ? THREE.AdditiveBlending : THREE.NormalBlending, side: THREE.DoubleSide }, { uA: u(A), uSize: u(K.size * big), uLit: u(K.long ? 1.2 : 2.2), uLong: u(K.long || 1), uFall: u(K.fall * num(o.speed, 1)), uSway: u(K.sway), uWind: u(new THREE.Vector2(...w)), uCol: u(col(o.colour, K.colour)), uK: u(num(o.strength, 1) * (K.a || 1) / (K.long ? big : 1)), uSoft: u(K.soft || 0), uBlink: u(K.blink || 0), uTurn: u(K.turn || 0), uRing: u(K.ring || 0), uAdd: u(K.add || 0) }, /* glsl */`
    attribute vec4 aR; varying vec2 vUv; varying float vA, vR; varying vec3 vAt; uniform float uSize, uLong, uFall, uSway, uBlink, uTurn; uniform vec2 uWind; uniform vec3 uA;
    void main() {
      float t = uTime, f = uFall * (.6 + .8 * aR.w); vec3 p = aR.xyz * uA + vec3(uWind.x, 0., uWind.y) * t * (.7 + .6 * aR.w); p.y += f * t; p += uSway * .5 * vec3(sin(t * (.5 + aR.x) + aR.y * 40.), .25 * sin(t * (.7 + aR.z) + aR.x * 30.), cos(t * (.4 + aR.y) + aR.z * 50.));
      p = mod(p, uA) - uA * .5; vec3 e = abs(p) / uA; vA = 1. - smoothstep(.42, .5, max(e.x, max(e.y, e.z))); if (uBlink > 2.5) vA *= .35 + .65 * pow(.5 + .5 * sin(t * (.8 + 2. * aR.w) + aR.x * 60.), 3.); else if (uBlink > 1.5) vA *= smoothstep(.1, .9, sin(t * (.7 + aR.w) + aR.x * 60.)); else if (uBlink > .5) vA *= (.55 + .45 * sin(t * (5. + 9. * aR.w) + aR.x * 60.)) * (1. - smoothstep(.0, .5, p.y / uA.y + .45 * aR.z));
      vec4 w = modelMatrix * vec4(p, 1.), v = viewMatrix * w; float s = min(uSize * (.55 + .9 * aR.y), -v.z * .011 + uSize * .2); vec2 q = position.xy; vUv = q; vR = aR.w; if (uTurn > .5) { float a = t * (1. + 2. * aR.x) + aR.y * 6.28; q = vec2(q.x * cos(t * (1.3 + aR.z) + aR.x * 9.), q.y * .62); q = mat2(cos(a), -sin(a), sin(a), cos(a)) * q; }
      if (uLong > 1.) { vec3 d = (viewMatrix * vec4(uWind.x, f, uWind.y, 0.)).xyz; vec2 up = normalize(d.xy + 1e-5); q = vec2(up.y, -up.x) * q.x * max(1., -v.z * .22) + up * q.y * uLong; }
      v.xy += q * s; vA *= smoothstep(.2, 1.2, -v.z); vAt = w.xyz; gl_Position = projectionMatrix * v;
    }`, /* glsl */`
    varying vec2 vUv; varying float vA, vR; varying vec3 vAt; uniform vec3 uCol; uniform float uK, uSoft, uTurn, uRing, uAdd, uLit;
    void main() {
      float d = length(vUv), a = uTurn > .5 ? 1. - smoothstep(.86, 1., length(vUv * vec2(1., 1. + .5 * vUv.x))) : uSoft > .5 ? pow(max(0., 1. - d), 1.6) * 1.6 : 1. - smoothstep(.5, 1., abs(vUv.x)); if (uRing > .5) a = smoothstep(.7, .9, d) * (1. - smoothstep(.92, 1., d)) + .5 * (1. - smoothstep(0., .25, length(vUv - vec2(-.4, .4)))); a = min(1., a) * vA * uK; if (a < .004) discard;
      vec3 around = (uHorizon + uTop) * 1.1 + uSunCol * .45 + .03 + lampsAt(vAt, .45) * uLit + beamsAt(vAt) * 2.4; gl_FragColor = vec4(uCol * (uAdd > 0. ? vec3(uAdd) + (uAdd < 1. ? around : vec3(0.)) : around * (.8 + .4 * vR)), a);${END}`);
  const m = new THREE.Mesh(cards(Math.min(80000, Math.round(Math.min(num(o.count, K.n * few), K === KINDS.dust ? K.n * few * 1.6 : 1e9)))), mat); m.frustumCulled = false; m.renderOrder = 7; put(m, o.at, [0, A.y / 2, 0]); return m;
}

/** A fire with its embers and its flickering light. size is how high it burns; its foot stands at its place. */
function fire(o) {
  o = said(o); const h = num(o.size, 1), g = new THREE.Group(); put(g, o.at, [0, 0, 0]);
  const mat = material({ transparent: true, depthWrite: false, blending: THREE.AdditiveBlending, side: THREE.DoubleSide }, { uH: u(h), uCore: u(col(o.core, '#ffe9a8')), uMid: u(col(o.colour, '#ff9226')), uEdge: u(col(o.tip, '#d8330a')), uSeed: u(Math.random() * 50) }, /* glsl */`
    varying vec2 vUv; uniform float uH; void main() { vUv = vec2(position.x * 2., position.y); vec3 w = (modelMatrix * vec4(0., 0., 0., 1.)).xyz, s = normalize(vec3(viewMatrix[0][0], 0., viewMatrix[2][0])); w += s * position.x * uH * .9 + vec3(0., position.y * uH, 0.); gl_Position = projectionMatrix * viewMatrix * vec4(w, 1.); }`, /* glsl */`
    varying vec2 vUv; uniform vec3 uCore, uMid, uEdge; uniform float uSeed;
    void main() { vec2 q = vUv; float t = uTime * 1.7 + uSeed, n = cloudy(vec3(q.x * 2.2, q.y * 2.4 - t, t * .35)), m = cloudy(vec3(q.x * 4.6, q.y * 4.2 - t * 1.7, t * .5 + 7.)); q.x += (n - .5) * 1.2 * q.y; float w = .60 * pow(max(0., 1. - q.y), .75) * smoothstep(-.03, .2, q.y), d = abs(q.x) / max(.02, w);
      float a = smoothstep(1.2, .3, d + (n - .5) * 1.8 * q.y + (m - .5) * .8 * q.y); vec3 c = mix(uEdge, uMid, smoothstep(.1, .6, a)); c = mix(c, uCore, smoothstep(.6, 1., a * (1.2 - q.y))); gl_FragColor = vec4(c * a * 1.35, a);${END}`);
  const f = new THREE.Mesh(new THREE.PlaneGeometry(1, 1, 1, 8).translate(0, .5, 0), mat); f.frustumCulled = false; f.renderOrder = 6; g.add(f); const l = lamp({ at: [0, h * .4, 0], colour: o.colour ?? '#ff9a3c', strength: num(o.strength, 1.1) * Math.sqrt(h), bulb: false, halo: h * 2.6, flicker: .35, shadow: o.shadow }); g.add(l); g.userData = { lamp: l, flame: f };
  if (o.embers !== false) g.add(particles('embers', { area: [h * 1.5, h * 4, h * 1.5], at: [0, h * 2.1, 0], count: Math.round(40 + 50 * h), size: .008 + .006 * h })); return g;
}

// ---- the last touch --------------------------------------------------------------------------------------------------
/** Draws the scene with a glow around what's bright, darker corners and a little film grain: call its render() once a frame instead of renderer.render(). It follows the window's size, and gives metal something to mirror. */
function finish(...given) {
  const of = (k) => given.find((x) => x && x[k]), renderer = given.find((x) => x && x.domElement && x.render), scene = of('isScene'), camera = of('isCamera'), o = said(given.find((x) => x && x !== renderer && !x.isObject3D)); if (!renderer || !scene || !camera) throw new Error('finish(renderer, scene, camera) needs all three');
  for (const l of [...lamps, ...beams]) if (!l.parent) scene.add(l); // made, and forgotten to add
  if (!scene.environment) { const s = new THREE.Scene(), g = new THREE.SphereGeometry(50, 32, 16), a = new THREE.Mesh(g, dome ? dome.material : new THREE.MeshBasicMaterial({ color: '#0d1016', side: THREE.BackSide })); s.add(a); const put = (x, y, z, r, c) => { const m = new THREE.Mesh(new THREE.SphereGeometry(r, 12, 8), new THREE.MeshBasicMaterial({ color: c })); m.position.set(x, y, z); s.add(m); }; if (!dome) { put(20, 25, 10, 6, col('#fff').multiplyScalar(1.6)); put(-28, 12, -14, 5, col('#9fb6d8')); put(5, -6, 30, 5, col('#c08a5a').multiplyScalar(.7)); }
    const p = new THREE.PMREMGenerator(renderer), old = shared.uTime.value; scene.environment = p.fromScene(s, dome ? .02 : .038).texture; scene.environmentIntensity = num(o.mirrors, .9); shared.uTime.value = old; p.dispose(); }
  const size = renderer.getSize(new THREE.Vector2()), c = new EffectComposer(renderer, new THREE.WebGLRenderTarget(Math.max(1, size.x), Math.max(1, size.y), { type: THREE.HalfFloatType, samples: 4 })), bloom = new UnrealBloomPass(size.clone(), num(o.bloom, .4), num(o.radius, .6), num(o.threshold, shared.uSunCol.value.r > 1.5 ? 1.3 : .9)); c.addPass(new RenderPass(scene, camera));
  // a surface point that faces nowhere gives a light that isn't a number, and the glow would carry that one point over the whole picture: black instead (read from its bits, since a graphics chip may leave out isnan)
  if (num(o.bloom, .4) > 0) { c.addPass(new ShaderPass({ uniforms: { tDiffuse: u(null) }, vertexShader: 'varying vec2 vUv; void main() { vUv = uv; gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.); }', fragmentShader: 'varying vec2 vUv; uniform sampler2D tDiffuse; void main() { vec4 c = texture2D(tDiffuse, vUv); uvec4 b = floatBitsToUint(c) & 0x7f800000u; gl_FragColor = any(equal(b, uvec4(0x7f800000u))) ? vec4(0., 0., 0., 1.) : c; }' })); c.addPass(bloom); }
  c.addPass(new OutputPass());
  c.addPass(new ShaderPass({ uniforms: { tDiffuse: u(null), uTime: shared.uTime, uV: u(num(o.vignette, .35)), uG: u(num(o.grain, .03)), uTint: u(col(o.tint, '#ffffff')) }, vertexShader: 'varying vec2 vUv; void main() { vUv = uv; gl_Position = projectionMatrix * modelViewMatrix * vec4(position, 1.); }', fragmentShader: /* glsl */`
    varying vec2 vUv; uniform sampler2D tDiffuse; uniform float uTime, uV, uG; uniform vec3 uTint; float h(vec2 p) { vec3 q = fract(vec3(p.xyx) * .1031); q += dot(q, q.yzx + 33.33); return fract((q.x + q.y) * q.z); }
    void main() { vec3 c = texture2D(tDiffuse, vUv).rgb * uTint; vec2 d = vUv - .5; c *= 1. - uV * smoothstep(.1, .8, dot(d, d) * 2.); c += (h(gl_FragCoord.xy + fract(uTime) * 91.7) - .5) * (uG + .006); gl_FragColor = vec4(c, 1.); }` }));
  const fit = () => { const w = innerWidth, h = innerHeight; if (camera.isPerspectiveCamera) { camera.aspect = w / h; camera.updateProjectionMatrix(); } renderer.setSize(w, h); c.setPixelRatio(renderer.getPixelRatio()); c.setSize(w, h); }; addEventListener('resize', fit); fit(); return { render: () => c.render(), composer: c, bloom, resize: fit };
}
return { tick, sky, glow, lamp, beam, water, puddles, waterHeight, float, cloudSea, grass, mist, particles, fire, glb, surface, finish };
});
