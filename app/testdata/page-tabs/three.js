// A stand-in for three.js in the tests of a page's tabs (page_tools_test.go): objects, their matrices and their boxes, by the
// same names and in the same order as three.js works them out, and nothing drawn. Matrices are 16 numbers, column by column.
export class Vector3 {
  constructor(x = 0, y = 0, z = 0) { this.set(x, y, z); }
  set(x, y, z) { Object.assign(this, { x, y, z }); return this; }
  copy(v) { return this.set(v.x, v.y, v.z); }
  clone() { return new Vector3(this.x, this.y, this.z); }
  setScalar(k) { return this.set(k, k, k); }
  length() { return Math.hypot(this.x, this.y, this.z); }
  applyMatrix4({ elements: e }) { const { x, y, z } = this; return this.set(e[0] * x + e[4] * y + e[8] * z + e[12], e[1] * x + e[5] * y + e[9] * z + e[13], e[2] * x + e[6] * y + e[10] * z + e[14]); }
}
export class Quaternion {
  constructor(x = 0, y = 0, z = 0, w = 1) { Object.assign(this, { x, y, z, w }); }
  copy(q) { return Object.assign(this, { x: q.x, y: q.y, z: q.z, w: q.w }); }
  turnY(a) { return Object.assign(this, { x: 0, y: Math.sin(a / 2), z: 0, w: Math.cos(a / 2) }); }
}
export class Matrix4 {
  constructor() { this.identity(); }
  set(...n) { this.elements = Array.from({ length: 16 }, (_, i) => n[(i % 4) * 4 + (i >> 2)]); return this; } // told row by row
  identity() { return this.set(1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1); }
  copy(m) { this.elements = [...m.elements]; return this; }
  multiply(m) { return this.product(this, m); }
  premultiply(m) { return this.product(m, this); }
  product(a, b) { const x = a.elements, y = b.elements; this.elements = Array.from({ length: 16 }, (_, i) => [0, 1, 2, 3].reduce((s, k) => s + x[k * 4 + (i % 4)] * y[(i >> 2) * 4 + k], 0)); return this; }
  compose(p, { x, y, z, w }, s) {
    return this.set((1 - 2 * (y * y + z * z)) * s.x, 2 * (x * y - w * z) * s.y, 2 * (x * z + w * y) * s.z, p.x, 2 * (x * y + w * z) * s.x, (1 - 2 * (x * x + z * z)) * s.y, 2 * (y * z - w * x) * s.z, p.y,
      2 * (x * z - w * y) * s.x, 2 * (y * z + w * x) * s.y, (1 - 2 * (x * x + y * y)) * s.z, p.z, 0, 0, 0, 1);
  }
  decompose(p, q, s) { const e = this.elements, k = Math.hypot(e[0], e[1], e[2]); p.set(e[12], e[13], e[14]); s.setScalar(k); q.turnY(Math.atan2(-e[2] / k, e[0] / k)); return this; } // turned about the vertical only
}
export class Box3 {
  constructor() { this.makeEmpty(); }
  makeEmpty() { this.min = new Vector3(Infinity, Infinity, Infinity); this.max = new Vector3(-Infinity, -Infinity, -Infinity); return this; }
  isEmpty() { return this.max.x < this.min.x; }
  copy(b) { this.min.copy(b.min); this.max.copy(b.max); return this; }
  add(v) { for (const k of "xyz") { this.min[k] = Math.min(this.min[k], v[k]); this.max[k] = Math.max(this.max[k], v[k]); } return this; }
  union(b) { return b.isEmpty() ? this : this.add(b.min).add(b.max); }
  applyMatrix4(m) { const { min: a, max: b } = this; this.makeEmpty(); for (let i = 0; i < 8; i++) this.add(new Vector3(i & 1 ? b.x : a.x, i & 2 ? b.y : a.y, i & 4 ? b.z : a.z).applyMatrix4(m)); return this; }
  getSize(v) { return v.set(this.max.x - this.min.x, this.max.y - this.min.y, this.max.z - this.min.z); }
  getCenter(v) { return v.set((this.max.x + this.min.x) / 2, (this.max.y + this.min.y) / 2, (this.max.z + this.min.z) / 2); }
  setFromObject(o) { this.makeEmpty(); return this.expandByObject(o); }
  expandByObject(o) {
    o.updateWorldMatrix(false, false); if (o.geometry) this.union(new Box3().copy(o.geometry.boundingBox).applyMatrix4(o.matrixWorld));
    for (const c of o.children) this.expandByObject(c); return this;
  }
}
export class Object3D {
  constructor() { Object.assign(this, { name: "", parent: null, children: [], position: new Vector3(), quaternion: new Quaternion(), scale: new Vector3(1, 1, 1), matrix: new Matrix4(), matrixWorld: new Matrix4(), matrixAutoUpdate: true, visible: true, userData: {} }); }
  add(...all) { for (const o of all) { if (o.parent) o.parent.remove(o); o.parent = this; this.children.push(o); } return this; }
  remove(o) { this.children = this.children.filter((c) => c !== o); o.parent = null; return this; }
  attach(o) { this.updateWorldMatrix(true, false); const m = inverse(this.matrixWorld); if (o.parent) { o.parent.updateWorldMatrix(true, false); m.multiply(o.parent.matrixWorld); } o.applyMatrix4(m); this.add(o); return this; }
  applyMatrix4(m) { if (this.matrixAutoUpdate) this.updateMatrix(); this.matrix.premultiply(m); this.matrix.decompose(this.position, this.quaternion, this.scale); }
  updateMatrix() { this.matrix.compose(this.position, this.quaternion, this.scale); }
  world() { this.matrixWorld.copy(this.matrix); if (this.parent) this.matrixWorld.premultiply(this.parent.matrixWorld); }
  updateMatrixWorld() { if (this.matrixAutoUpdate) this.updateMatrix(); this.world(); for (const c of this.children) c.updateMatrixWorld(); }
  updateWorldMatrix(up, down) { if (up && this.parent) this.parent.updateWorldMatrix(true, false); if (this.matrixAutoUpdate) this.updateMatrix(); this.world(); if (down) for (const c of this.children) c.updateWorldMatrix(false, true); }
  traverse(f) { f(this); for (const c of this.children) c.traverse(f); }
  clone() { return new this.constructor().copy(this); }
  copy(o) { this.name = o.name; this.position.copy(o.position); this.quaternion.copy(o.quaternion); this.scale.copy(o.scale); this.visible = o.visible; this.matrixAutoUpdate = o.matrixAutoUpdate; this.userData = JSON.parse(JSON.stringify(o.userData)); for (const c of o.children) this.add(c.clone()); return this; }
}
const inverse = (m) => { const p = new Vector3(), q = new Quaternion(), s = new Vector3(); m.decompose(p, q, s); q.y = -q.y; const k = 1 / s.x, back = new Matrix4().compose(new Vector3(), q, new Vector3(k, k, k)); p.applyMatrix4(back); back.elements[12] = -p.x; back.elements[13] = -p.y; back.elements[14] = -p.z; return back; };
const seen = (o) => { if (globalThis.__THREE_DEVTOOLS__) __THREE_DEVTOOLS__.dispatchEvent(new CustomEvent("observe", { detail: o })); };
export class Group extends Object3D { isGroup = true; }
export class Scene extends Object3D { constructor() { super(); this.isScene = true; seen(this); } }
export class Bone extends Object3D { isBone = true; }
export class Mesh extends Object3D { constructor(geometry) { super(); this.isMesh = true; this.geometry = geometry; } copy(o) { super.copy(o); this.geometry = o.geometry; return this; } }
/** A block that wide, high and deep, whose own middle is where it stands, as high up as said. */
export const block = (w, h, d, up = 0) => { const g = { boundingBox: null, computeBoundingBox() { this.boundingBox = new Box3().add(new Vector3(-w / 2, up - h / 2, -d / 2)).add(new Vector3(w / 2, up + h / 2, d / 2)); } }; return g; };
