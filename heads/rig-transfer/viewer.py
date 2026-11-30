"""Packs a rigged GLB into one HTML page that plays its animations when double-clicked
(three.js from jsDelivr, so it needs the internet)."""
import base64, html

PAGE = """<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>%(title)s</title>
<style>
html,body{margin:0;height:100%%;background:#5f646b;overflow:hidden;font:14px -apple-system,Helvetica,sans-serif}
canvas{display:block}
#bar{position:fixed;left:12px;top:10px;right:12px;display:flex;flex-wrap:wrap;gap:6px}
button{font:inherit;border:0;border-radius:6px;padding:7px 12px;background:#2d3137;color:#eee;cursor:pointer}
button[aria-pressed="true"]{background:#e07a2d}
#hint{position:fixed;left:12px;bottom:10px;color:#e8e8e8}
</style>
<script type="importmap">{"imports":{"three":"https://cdn.jsdelivr.net/npm/three@0.170.0/build/three.module.js","three/addons/":"https://cdn.jsdelivr.net/npm/three@0.170.0/examples/jsm/"}}</script>
</head><body><div id="bar"></div><div id="hint">%(title)s. Drag to turn, scroll to zoom.</div>
<script id="glb" type="application/octet-stream">%(data)s</script>
<script type="module">
import * as THREE from "three";
import { GLTFLoader } from "three/addons/loaders/GLTFLoader.js";
import { OrbitControls } from "three/addons/controls/OrbitControls.js";
const renderer = new THREE.WebGLRenderer({ antialias: true });
renderer.setPixelRatio(Math.min(devicePixelRatio, 2));
renderer.shadowMap.enabled = true;
document.body.appendChild(renderer.domElement);
const scene = new THREE.Scene();
scene.background = new THREE.Color(0x5f646b);
const camera = new THREE.PerspectiveCamera(30, 1, 0.1, 100);
camera.position.set(1.4, 1.4, 4.6);
const controls = new OrbitControls(camera, renderer.domElement);
controls.target.set(0, 0.92, 0);
scene.add(new THREE.HemisphereLight(0xffffff, 0x404550, 1.7));
const sun = new THREE.DirectionalLight(0xfff2e6, 2.2);
sun.position.set(2, 4, 3);
sun.castShadow = true;
sun.shadow.mapSize.set(2048, 2048);
scene.add(sun);
const floor = new THREE.Mesh(new THREE.CircleGeometry(6, 64), new THREE.MeshStandardMaterial({ color: 0x4e5258 }));
floor.rotation.x = -Math.PI / 2;
floor.receiveShadow = true;
scene.add(floor);
const resize = () => { renderer.setSize(innerWidth, innerHeight); camera.aspect = innerWidth / innerHeight; camera.updateProjectionMatrix(); };
addEventListener("resize", resize);
resize();
const bytes = Uint8Array.from(atob(document.getElementById("glb").textContent.trim()), (c) => c.charCodeAt(0));
let mixer, current;
const spaced = (name) => name.replace(/([a-z])([A-Z])/g, "$1 $2");
new GLTFLoader().parse(bytes.buffer, "", (gltf) => {
  gltf.scene.traverse((o) => { if (o.isSkinnedMesh) { o.castShadow = true; o.frustumCulled = false; } });
  scene.add(gltf.scene);
  mixer = new THREE.AnimationMixer(gltf.scene);
  const bar = document.getElementById("bar");
  const play = (clip, button) => {
    const next = mixer.clipAction(clip);
    next.reset();
    if (/death/i.test(clip.name)) { next.setLoop(THREE.LoopOnce, 1); next.clampWhenFinished = true; }
    if (current && current !== next) current.fadeOut(0.25);
    next.fadeIn(0.25).play();
    current = next;
    for (const b of bar.children) b.setAttribute("aria-pressed", b === button);
  };
  for (const clip of gltf.animations) {
    const b = document.createElement("button");
    b.textContent = spaced(clip.name);
    b.onclick = () => play(clip, b);
    bar.appendChild(b);
  }
  if (gltf.animations.length) {
    const first = Math.max(0, gltf.animations.findIndex((c) => c.name === "Walk"));
    play(gltf.animations[first], bar.children[first]);
  }
  window.ready = true;
});
const clock = new THREE.Clock();
renderer.setAnimationLoop(() => { if (mixer) mixer.update(clock.getDelta()); controls.update(); renderer.render(scene, camera); });
</script></body></html>
"""


def write(glb, out, title):
    with open(glb, "rb") as f:
        data = base64.b64encode(f.read()).decode()
    with open(out, "w") as f:
        f.write(PAGE % {"title": html.escape(title), "data": data})
