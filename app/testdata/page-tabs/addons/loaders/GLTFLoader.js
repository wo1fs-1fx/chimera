// A stand-in for three.js's loader, which takes its time: a model's file says how large its block is ("2 4 2", or with " +1" how far up its middle is).
import { Group, Mesh, block } from "three";
export class GLTFLoader {
  path = "";
  setPath(p) { this.path = p; return this; }
  load(url, done, progress, failed) {
    const wait = url.includes("slow") ? 900 : url.includes(".glb") ? 700 : 0; // longer than the page itself takes
    new Promise((ok) => setTimeout(ok, wait)).then(() => fetch(this.path + url)).then((r) => { if (!r.ok) throw new Error(`${url}: ${r.status}`); return r.text(); }).then((words) => {
      const [w, h, d, up = 0] = words.split(" ").map(Number), scene = new Group(), m = new Mesh(block(w, h, d, up)); m.geometry.computeBoundingBox(); scene.add(m); done({ scene, animations: [] });
    }).catch(failed || console.error);
  }
  loadAsync(url) { return new Promise((ok, no) => this.load(url, ok, undefined, no)); }
}
