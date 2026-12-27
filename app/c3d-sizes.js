// c3d-sizes.js: how large the 3D models of a page are, as set by hand in Chimera (C3D assets, over the page's preview).
// Chimera puts it beside the page: don't change it. The page says the sizes, before its own scripts run:
//   sizes(THREE, GLTFLoader, { "chapel": 1.25, "gravestone": 0.8 });
// The name is the model's file without its folder and ending. 1 is as the page has it, 1.25 a quarter larger, and it counts for
// every copy of that model.
//
// A model grows from its foot, on top of all the page does with it: place, turn and scale stay the page's own. It takes its size
// only once it stands in the scene: a page that measures a model first, to make it 8 metres high, gets 8 metres times the size.
// What the page hung into it goes along: the lamp stays in the lantern, and the lantern on its hook.
const models = new Map(); // by name: { file, root }, as they were loaded
const now = new Map(); // by name: how large, where that isn't 1
let THREE = null, grown = null, apart = 0;

/** What a model is called here: the name of its file. */
export const nameOf = (url) => {
  let s = String(url).split(/[?#]/)[0].split("/").pop();
  try { s = decodeURIComponent(s); } catch { /* as it's written */ }
  return s.replace(/\.gl(b|tf)$/i, "");
};
/** The top of a model or a copy, not one of its parts. */
export const isTop = (o) => !!o.c3d && !(o.parent && o.parent.c3d === o.c3d);
const inScene = (o) => { for (; o; o = o.parent) if (o.isScene) return true; return false; };

/** sizes(THREE, GLTFLoader, { "chapel": 1.25 }). Said again, it changes only what it's given. */
export function sizes(three, GLTFLoader, set = {}) {
  if (!THREE) hook(three, GLTFLoader);
  for (const name in set) { const k = +set[name]; if (k > 0 && k !== 1) now.set(nameOf(name), Math.min(100, k)); else now.delete(nameOf(name)); }
  return { models, now };
}

function hook(three, GLTFLoader) {
  THREE = three; grown = new THREE.Matrix4();
  const O = THREE.Object3D.prototype, load = GLTFLoader.prototype.load, { updateMatrix, copy, applyMatrix4 } = O;
  GLTFLoader.prototype.load = function (url, done, ...more) {
    return load.call(this, url, (model) => { try { note(url, (this.path || "") + url, model.scene); } catch (e) { console.warn("c3d-sizes: " + e.message); } if (done) done(model); }, ...more);
  };
  O.copy = function (from, ...more) { // a copy knows which model it is
    const r = copy.call(this, from, ...more); if (from.c3d) { this.c3d = from.c3d; if (from.c3dFoot) this.c3dFoot = from.c3dFoot; } return r;
  };
  O.updateMatrix = function () {
    updateMatrix.call(this); if (apart || !now.size) return;
    if (!this.c3d) { // air-kit.js has a group round each model, and what the page hangs into it hangs in that group
      const g = this.parent, k = g && g.c3dHolds && !this.c3dHold && !(this.userData && this.userData.stands) && now.get(g.c3dHolds); // (what stands on it the kit puts down on it itself)
      if (k) { const e = this.matrix.elements; e[12] *= k; e[13] *= k; e[14] *= k; } return;
    }
    const k = now.get(this.c3d); if (!k || !isTop(this) || !inScene(this)) return;
    if (!this.c3dHeld) { this.c3dHeld = true; let g = this.parent, h = this; while (g && !(g.userData && g.userData.here)) { h = g; g = g.parent; } if (g) { g.c3dHolds = this.c3d; h.c3dHold = true; } }
    const f = this.c3dFoot ||= footOf(this), r = 1 - k; this.matrix.multiply(grown.set(k, 0, 0, f[0] * r, 0, k, 0, f[1] * r, 0, 0, k, f[2] * r, 0, 0, 0, 1));
  };
  O.applyMatrix4 = function (m) { apart++; try { return applyMatrix4.call(this, m); } finally { apart--; } }; // attach() and the like read the matrix back into place, turn and scale
}
function note(url, file, root) {
  if (!root || /^(blob|data):/.test(url)) return;
  const name = nameOf(url); root.traverse((o) => { if (!o.isBone) o.c3d = name; });
  root.c3dFoot = footOf(root); if (!models.has(name)) models.set(name, { file, root }); dispatchEvent(new CustomEvent("c3d-model", { detail: name }));
}
/** The middle of what it stands on, in its own space. */
function footOf(o) {
  const all = new THREE.Box3(), box = new THREE.Box3(), at = new THREE.Matrix4();
  o.traverse((m) => {
    const g = m.geometry; if (!m.isMesh || !g) return; if (!g.boundingBox) g.computeBoundingBox();
    at.identity(); for (let p = m; p && p !== o; p = p.parent) at.premultiply(p.matrix.compose(p.position, p.quaternion, p.scale));
    all.union(box.copy(g.boundingBox).applyMatrix4(at));
  });
  return all.isEmpty() ? [0, 0, 0] : [(all.min.x + all.max.x) / 2, all.min.y, (all.min.z + all.max.z) / 2];
}
