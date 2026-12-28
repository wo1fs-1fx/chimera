package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// nanThree stands in for three.js: its classes as far as places, turns, sizes and corners go, made as three.js makes
// them (a class's own x, y and z; turns behind getters; a shape's corners in an attribute), and a scene that tells of itself.
const nanThree = `class Base { addEventListener() {} dispatchEvent() {} }
export class Vector3 { constructor(x = 0, y = 0, z = 0) { this.x = x; this.y = y; this.z = z; } set(x, y, z) { this.x = x; this.y = y; this.z = z; return this; } }
class Turn { constructor(n) { this._x = this._y = this._z = 0; if (n > 3) this._w = 1; } get x() { return this._x; } set x(v) { this._x = v; } get y() { return this._y; } set y(v) { this._y = v; } get z() { return this._z; } set z(v) { this._z = v; } }
export class Euler extends Turn { constructor() { super(3); } }
export class Quaternion extends Turn { constructor() { super(4); } }
class Attr { constructor(a, n) { this.array = a; this.itemSize = n; this.count = a.length / n; this.version = 0; } set needsUpdate(v) { if (v === true) this.version++; }
  getX(i) { return this.array[i * 3]; } getY(i) { return this.array[i * 3 + 1]; } getZ(i) { return this.array[i * 3 + 2]; } setY(i, v) { this.array[i * 3 + 1] = v; return this; } setXYZ(i, x, y, z) { this.array[i * 3] = x; this.array[i * 3 + 1] = y; this.array[i * 3 + 2] = z; return this; } }
export class BufferAttribute extends Attr {}
export class BufferGeometry extends Base { constructor() { super(); this.type = "BufferGeometry"; this.attributes = {}; this.index = null; } setAttribute(n, a) { this.attributes[n] = a; return this; } computeBoundingSphere() { if (this.attributes.position.array.some(Number.isNaN)) console.error('THREE.BufferGeometry.computeBoundingSphere(): Computed radius is NaN. The "position" attribute is likely to have NaN values.'); } }
export class PlaneGeometry extends BufferGeometry { constructor(n = 4) { super(); this.type = "PlaneGeometry"; const a = new Float32Array(n * n * 3); for (let i = 0; i < n * n; i++) { a[i * 3] = i % n; a[i * 3 + 1] = Math.floor(i / n); } this.setAttribute("position", new BufferAttribute(a, 3)); } }
export class Object3D extends Base { constructor() { super(); this.visible = true; this.children = []; this.type = "Object3D"; this.name = ""; this.position = new Vector3(); this.rotation = new Euler(); this.quaternion = new Quaternion(); this.scale = new Vector3(1, 1, 1); this.matrixWorld = { elements: [1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1] }; }
  add(o) { this.children.push(o); o.parent = this; return this; }
  updateMatrixWorld() { const r = this.rotation, s = this.scale, p = this.position, c = Math.cos(r._x + r._y + r._z), up = this.parent ? this.parent.matrixWorld.elements : null, e = this.matrixWorld.elements; e[0] = s.x * c; e[5] = s.y * c; e[10] = 1 * s.z; e[12] = 1 * p.x; e[13] = 1 * p.y; e[14] = 1 * p.z; if (up) for (const i of [12, 13, 14]) e[i] += up[i] + 0 * up[0]; for (const o of this.children) o.updateMatrixWorld(); } }
export class Group extends Object3D { constructor() { super(); this.isGroup = true; this.type = "Group"; } }
export class Mesh extends Object3D { constructor(g) { super(); this.isMesh = true; this.type = "Mesh"; this.geometry = g; this.material = { isMeshBasicMaterial: true, side: 2 }; } }
export class PerspectiveCamera extends Object3D { constructor(fov, aspect) { super(); this.isCamera = this.isPerspectiveCamera = true; this.type = "PerspectiveCamera"; this.fov = fov; this.aspect = aspect; this.near = .1; this.far = 100; this.matrixWorldInverse = { elements: [1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1] }; this.projectionMatrix = { elements: [1, 0, 0, 0, 0, 1.7, 0, 0, 0, 0, -1, -1, 0, 0, -.2, 0] }; this.updateProjectionMatrix(); }
  updateProjectionMatrix() { const f = 1 / Math.tan(this.fov * Math.PI / 360); this.projectionMatrix.elements[0] = f / this.aspect; this.projectionMatrix.elements[5] = f; } updateMatrixWorld() { super.updateMatrixWorld(); const a = this.matrixWorldInverse.elements, b = this.matrixWorld.elements; for (const i of [12, 13, 14]) a[i] = -b[i]; } }
const tell = (o) => { if (window.__THREE_DEVTOOLS__) __THREE_DEVTOOLS__.dispatchEvent(new CustomEvent("observe", { detail: o })); };
export class Scene extends Object3D { constructor() { super(); this.isScene = true; this.type = "Scene"; tell(this); } }
export class WebGLRenderer { constructor() { const c = this.domElement = document.createElement("canvas"); c.width = 320; c.height = 200; document.body.append(c); this.g = c.getContext("2d"); this.info = { render: { calls: 1, triangles: 2 } }; tell(this); }
  render(s, c) { s.updateMatrixWorld(); if (!c.parent) c.updateMatrixWorld(); s.children.forEach((o) => o.geometry && o.geometry.computeBoundingSphere && !o.looked && (o.looked = true, o.geometry.computeBoundingSphere())); this.g.fillStyle = "#889"; this.g.fillRect(0, 0, 320, 100); } }
`

// A thing in a page's 3D scene that isn't a number: which of the page's lines made it so.
func TestWhichLineAWrongNumberComesFrom(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "three.module.js"), []byte(nanThree), 0o644)
	os.WriteFile(filepath.Join(dir, "hills.js"), []byte("export function raise(p, by) {\n  for (let i = 0; i < p.count; i++) p.setY(i, i > 9 ? by.height / 2 : 1);\n}\n"), 0o644)
	page := func(name, code string) {
		os.WriteFile(filepath.Join(dir, name), []byte(`<!doctype html><html><head><title>Theatre</title></head><body><script type="module">
import * as THREE from "./three.module.js"; import { raise } from "./hills.js";
const scene = new THREE.Scene(), camera = new THREE.PerspectiveCamera(50, 1.6), renderer = new THREE.WebGLRenderer(); camera.position.z = 9; let step = () => {}, n = 0;
`+code+`
scene.add(new THREE.Mesh(new THREE.PlaneGeometry())); (function loop() { step(++n); renderer.render(scene, camera); requestAnimationFrame(loop); })();
</script></body></html>`), 0o644)
	}
	why := " Look at what that's worked out from: a name without a value, 0 / 0 or the root of a negative number gives no number."
	const one = "One thing has a place, a size or a shape that isn't a number (NaN), and can't be drawn: "
	cases := []struct{ name, code, want string }{
		{"turn", "const book = {}, page = new THREE.Group(); scene.add(page);\npage.rotation.z = Math.PI * book.open;", one + "an unnamed Group. `rotation.z` is set to NaN as the scene is built, on line 5: `page.rotation.z = Math.PI * book.open;`." + why},
		{"runs", "const deer = new THREE.Mesh(new THREE.PlaneGeometry()); deer.name = \"deer\"; scene.add(deer);\nconst walk = (t) => { deer.position.set(1, Math.sqrt(9 - t), 0); };\nstep = (n) => walk(n);",
			one + "`deer`. `position.y` is set to NaN while it runs, on line 5: `const walk = (t) => { deer.position.set(1, Math.sqrt(9 - t), 0); };` (called from line 6: `step = (n) => walk(n);`)." + why},
		{"twice", "const moon = new THREE.Group(); moon.name = \"moon\"; scene.add(moon); moon.position.y = 0 / 0;\nmoon.position.y = 3;\nstep = (n) => { if (n > 4) moon.scale.x = moon.position.y = Math.log(-n); };",
			one + "`moon`. `position.y` is set to NaN while it runs, on line 6: `step = (n) => { if (n > 4) moon.scale.x = moon.position.y = Math.log(-n); };` (called from line 7: `scene.add(new THREE.Mesh(new THREE.PlaneGeometry())); (function loop() { step(++n); renderer.render(scene, camera); requestAnimationFrame(loop); })();`)." + why},
		{"camera", "camera.position.set(0 / 0, undefined, 4);", "The camera's place or lens isn't a number (NaN), so nothing can be seen: something it's worked out from is missing or not a number itself. `camera.position.x and .y` are set to NaN as the scene is built, on line 4: `camera.position.set(0 / 0, undefined, 4);`." + why},
		{"lens", "camera.aspect = 0 / 0; camera.updateProjectionMatrix();", "not a number itself. `camera.aspect is NaN`." + why},
		{"corners", "const hill = new THREE.PlaneGeometry(); raise(hill.attributes.position, {});\nscene.add(new THREE.Mesh(hill));",
			"6 of the 16 corners of a PlaneGeometry aren't anywhere (no number for y, the first is corner 10). They're written as the scene is built, on line 2 of `hills.js`: `for (let i = 0; i < p.count; i++) p.setY(i, i > 9 ? by.height / 2 : 1);` (called from line 4: `const hill = new THREE.PlaneGeometry(); raise(hill.attributes.position, {});`)." + why},
		{"array", "const cloth = new THREE.PlaneGeometry(), at = cloth.attributes.position; scene.add(new THREE.Mesh(cloth));\nstep = (n) => { if (n > 5) { at.array[4] = Math.asin(n);\n  at.needsUpdate = true; } };",
			"1 of the 16 corners of a PlaneGeometry isn't anywhere (no number for y, the first is corner 1). They're like that when they're marked as changed, on line 6: `at.needsUpdate = true; } };` (called from line 7: `scene.add(new THREE.Mesh(new THREE.PlaneGeometry())); (function loop() { step(++n); renderer.render(scene, camera); requestAnimationFrame(loop); })();`)." + why},
		{"given", "const g = new THREE.BufferGeometry(), a = new Float32Array(9).fill(NaN);\ng.setAttribute(\"position\", new THREE.BufferAttribute(a, 3)); scene.add(new THREE.Mesh(g));",
			"None of the 3 corners of a BufferGeometry is anywhere (no number for x, y and z, the first is corner 0). It got them as the scene is built, on line 5: `g.setAttribute(\"position\", new THREE.BufferAttribute(a, 3)); scene.add(new THREE.Mesh(g));`." + why},
		{"gone", "const fish = new THREE.PlaneGeometry(), p = fish.attributes.position; scene.add(new THREE.Mesh(fish));\np.setY(3, 0 / 0);\nstep = (n) => { if (n > 1) p.setY(3, 1); };", // right from its second picture on: a Chrome that has just started may draw only two before it's looked at
			"The \"position\" attribute is likely to have NaN values. (`three.module.js`, line 9). The first of them (corner 3 of 16) is written as the scene is built, on line 5: `p.setY(3, 0 / 0);`." + why},
	}
	data := t.TempDir()
	fresh := func() *toolSet { return &toolSet{app: &App{dataDir: data}, engine: "x", folder: dir, set: toolSetSite} }
	var wg sync.WaitGroup
	few := make(chan bool, 4) // so many hidden browsers at once
	for _, c := range cases {
		page(c.name+".html", c.code)
		wg.Add(1)
		go func() {
			defer wg.Done()
			few <- true
			defer func() { <-few }()
			res, shown, bad := toolCall(t, fresh(), "check_page", `{"path":"`+c.name+`.html","wait_seconds":1}`)
			if bad || !strings.Contains(res, c.want) {
				t.Errorf("%s (%s):\n%s\nwant\n%s", c.name, shown, res, c.want)
			}
		}()
	}
	wg.Wait()
	// The play of a page says the same, and a page whose numbers are all right is opened once.
	html, _ := os.ReadFile(filepath.Join(dir, "turn.html"))
	pc := playPage(t.Context(), string(html), dir, false)
	if len(pc.Problems) != 1 || pc.Problems[0] != "in its 3D scene: "+cases[0].want {
		t.Errorf("played: %+v", pc)
	}
	page("fine.html", "const page = new THREE.Group(); scene.add(page); page.rotation.z = 1; page.position.y = \"2\";")
	if res, shown, _ := toolCall(t, fresh(), "check_page", `{"path":"fine.html","wait_seconds":1}`); strings.Contains(res, "NaN") || !strings.HasSuffix(shown, ": no errors") {
		t.Errorf("(%s) %s", shown, res)
	}
}

func TestWhatAWrongNumberIsCalled(t *testing.T) {
	line := nanLine{Line: 7, Text: "x.position.y = h;"}
	for _, c := range []struct {
		w    nanWhence
		want string
	}{
		{nanWhence{}, ""},
		{nanWhence{Things: []nanThing{{Part: "scale", Keys: []string{"x", "y", "z"}, Was: "undefined"}}}, "`scale.x, .y and .z` are undefined."},
		{nanWhence{Things: []nanThing{{Part: "position", Keys: []string{"y"}, Was: "Infinity", At: []nanLine{line, line}}}, More: 3}, "`position.y` is set to Infinity as the scene is built, on line 7: `x.position.y = h;`. 3 more things are like that."},
		{nanWhence{Things: []nanThing{{Shape: "TubeGeometry", Total: 1200, Bad: 1200, Axes: []string{"x"}, Made: []string{"radius NaN"}, How: "gave"}}}, "None of the 1,200 corners of a TubeGeometry is anywhere (no number for x, the first is corner 0), since it was made with radius NaN."},
		{nanWhence{Things: []nanThing{{Gone: true, How: "wrote"}}}, ""},
	} {
		got, _, _ := strings.Cut(c.w.words(), " Look at what")
		if got != c.want {
			t.Errorf("%+v:\n%s\nwant\n%s", c.w, got, c.want)
		}
	}
}
