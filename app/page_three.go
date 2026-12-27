package main

// What's in a page's 3D scene (Dec 22 2026, from the overnight orchestration tests). A game's ground had been
// built with its triangles facing down, so three.js never drew it: for forty minutes the model that wrote it saw
// rocks hanging over a pale emptiness in every screenshot, and took it for pale ground. Its camera began with a
// position that wasn't a number, and drew everything 60% too wide until the window changed size. None of these
// throws an error, and each can be read from the scene itself.
//
// three.js tells developer tools of each scene and renderer as it's made (window.__THREE_DEVTOOLS__, there since
// 2020). check_page listens there, notes what each renderer draws with which camera, and once the page has run
// looks at the scene drawn the most: what it holds, and what can't be as it was meant to.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// threeHookJS runs before the page's own scripts.
const threeHookJS = `(() => { try {
  if (window.__THREE_DEVTOOLS__) return;
  const t = new EventTarget(), k = { rev: "", seen: new Map() };
  Object.defineProperty(window, "__THREE_DEVTOOLS__", { value: t });
  Object.defineProperty(window, "__chimeraThree", { value: k });
  t.addEventListener("register", (e) => { k.rev = String((e.detail || {}).revision || ""); });
  t.addEventListener("observe", (e) => {
    const r = e.detail; if (!r || typeof r.render !== "function" || !r.domElement || r.isScene) return;
    const draw = r.render; let deep = 0;
    r.render = function (scene, camera) {
      let out; deep++; try { out = draw.apply(this, arguments); } finally { deep--; }
      if (k.trace) try { k.trace(r, scene, camera); } catch (x) {} // each draw of a frame, for page_dark.js
      if (scene && scene.isScene && !k.quiet) try { // a mesh alone is a step of its own effects'
        const i = r.info && r.info.render || {}, all = k.seen.get(scene) || new Map(), was = all.get(camera);
        if (!was && (all.size > 7 || k.seen.size > 23)) return out;
        const into = r.getRenderTarget ? r.getRenderTarget() : null, aside = deep > 0 || !!(into && into.isWebGLCubeRenderTarget); // what a mirror in the scene sees, drawn in the middle of the scene's own draw, and a cube camera's sides
        all.set(camera, { r, n: (was ? was.n : 0) + 1, tris: i.triangles || 0, calls: i.calls || 0, at: performance.now(), into, aside }); k.seen.set(scene, all);
      } catch (x) {}
      return out;
    };
  });
} catch (e) {} })();`

// threeLookJS looks into the scene the page draws the most of.
const threeLookJS = `(() => {
  const k = window.__chimeraThree; if (!k || !k.seen.size) return "{}";
  const views = []; for (const [scene, all] of k.seen) for (const [camera, v] of all) views.push({ scene, camera, ...v });
  const last = Math.max(...views.map((v) => v.at)), v = views.filter((v) => last - v.at < 2500).sort((a, b) => (a.aside ? 1 : 0) - (b.aside ? 1 : 0) || (b.camera.isPerspectiveCamera ? 1 : 0) - (a.camera.isPerspectiveCamera ? 1 : 0) || b.tris - a.tris)[0];
  if (!v) return "{}";
  // What was moved or added since the last frame is where the next one would draw it.
  try { const { scene, camera } = v; if (scene.updateMatrixWorld && scene.matrixWorldAutoUpdate !== false) scene.updateMatrixWorld(); if (!camera.parent && camera.updateMatrixWorld && camera.matrixWorldAutoUpdate !== false) camera.updateMatrixWorld(); } catch (e) {}
  const { scene, camera, r } = v, fin = (l) => Array.from(l).every(Number.isFinite), num = (x) => +(+x).toFixed(Math.abs(x) < 10 ? 1 : 0);
  const mul = (a, b) => { const o = new Array(16); for (let c = 0; c < 4; c++) for (let w = 0; w < 4; w++) o[c * 4 + w] = a[w] * b[c * 4] + a[4 + w] * b[c * 4 + 1] + a[8 + w] * b[c * 4 + 2] + a[12 + w] * b[c * 4 + 3]; return o; };
  const at = (m, x, y, z) => [m[0] * x + m[4] * y + m[8] * z + m[12], m[1] * x + m[5] * y + m[9] * z + m[13], m[2] * x + m[6] * y + m[10] * z + m[14], m[3] * x + m[7] * y + m[11] * z + m[15]];
  const cm = camera.matrixWorld.elements, out = { rev: k.rev, tris: v.tris, calls: v.calls, things: 0, cam: [cm[12], cm[13], cm[14]].map(num), way: [-cm[8], -cm[9], -cm[10]].map(num), nan: [], nans: 0, down: [], rest: [], rests: 0, stray: [], strays: 0, twins: [], twinned: 0, torn: [], tears: 0, pile: [], piled: 0, unlit: 0, meshes: 0, seen: 0, wide: 0 };
  const called = (o, box) => { // its name, else its shape, its size and its place
    let n = ""; for (let e = o, i = 0; e && !n && i < 4 && e !== scene; e = e.parent, i++) n = e.name || "";
    const g = o.geometry, m = o.matrixWorld.elements, b = box && box.map(num);
    return (n ? "\x60" + n.slice(0, 40) + "\x60" : "an unnamed " + (g && g.type || o.type)) + (b ? ", " + num(b[3] - b[0]) + " × " + num(b[4] - b[1]) + " × " + num(b[5] - b[2]) + " units" : fin(m) ? " at " + [m[12], m[13], m[14]].map(num).join(", ") : "");
  };
  if (!fin(cm) || !fin(camera.projectionMatrix.elements)) out.lost = true;
  const vp = out.lost ? null : mul(camera.projectionMatrix.elements, camera.matrixWorldInverse.elements), list = [], span = [1e9, 1e9, 1e9, -1e9, -1e9, -1e9];
  let lights = 0, needs = 0, n = 0; const owned = new Set(), others = [], shapes = new Map(), piles = new Map(), solid = [];
  // A solid whose triangles no longer meet along their edges: each of its corners was moved by a chance of its own.
  const torn = (g) => {
    const p = g.attributes.position, ix = g.index, tris = Math.floor((ix ? ix.count : p.count) / 3); let size = 0;
    if (tris < 8 || tris > 6000) return false;
    for (let i = 0; i < p.count; i++) size = Math.max(size, Math.abs(p.getX(i)), Math.abs(p.getY(i)), Math.abs(p.getZ(i)));
    const q = 500 / (size || 1), met = new Map();
    for (let t = 0; t < tris; t++) {
      const c = [0, 1, 2].map((e) => { const i = ix ? ix.getX(t * 3 + e) : t * 3 + e; return [p.getX(i), p.getY(i), p.getZ(i)].map((x) => Math.round(x * q)).join(); });
      for (let e = 0; e < 3; e++) { const w = [c[e], c[(e + 1) % 3]].sort().join("|"); met.set(w, (met.get(w) || 0) + 1); }
    }
    let open = 0; for (const x of met.values()) if (x < 2) open++;
    return open > .5 * met.size;
  };
  const visit = (o, bad) => {
    if (!o.visible || ++n > 30000) return;
    const m = o.matrixWorld.elements; let nan = bad;
    if (!bad && !fin(m)) { nan = true; out.nans++; if (out.nan.length < 3) out.nan.push(called(o)); }
    if (o.isLight && o.intensity !== 0) lights++;
    if (o.isMesh || o.isPoints || o.isLine || o.isSprite) out.things++;
    if (o.isMesh && o.geometry && o.geometry.attributes && o.geometry.attributes.position && !nan) {
      const mat = Array.isArray(o.material) ? o.material[0] : o.material, p = o.geometry.attributes.position;
      if (mat && mat.visible !== false && !(mat.transparent && mat.opacity === 0) && p.count > 2) {
        if (mat.isMeshStandardMaterial || mat.isMeshLambertMaterial || mat.isMeshPhongMaterial || mat.isMeshToonMaterial) if (!mat.envMap && !(mat.emissive && mat.emissive.r + mat.emissive.g + mat.emissive.b > .05 && mat.emissiveIntensity !== 0)) needs++;
        const box = [1e9, 1e9, 1e9, -1e9, -1e9, -1e9], step = Math.max(1, Math.floor(p.count / 160)); let sees = false, holes = false;
        for (let i = 0; i < p.count; i += step) {
          const w = at(m, p.getX(i), p.getY(i), p.getZ(i)); if (!fin(w)) { holes = true; break; }
          for (let a = 0; a < 3; a++) { box[a] = Math.min(box[a], w[a]); box[a + 3] = Math.max(box[a + 3], w[a]); }
          if (vp && !sees) { const c = at(vp, w[0], w[1], w[2]); sees = c[3] > 0 && Math.abs(c[0]) <= c[3] && Math.abs(c[1]) <= c[3] && c[2] <= c[3]; }
        }
        out.meshes++;
        const g = o.geometry;
        if (!holes && /^(Icosa|Dodeca|Octa|Tetra|Poly)hedronGeometry$|^BoxGeometry$/.test(g.type)) {
          if (!shapes.has(g)) shapes.set(g, torn(g));
          if (shapes.get(g)) { out.tears++; if (out.torn.length < 3 && !out.torn.includes(g.type)) out.torn.push(g.type); }
        }
        if (!holes && !o.isSkinnedMesh && !o.isInstancedMesh) {
          solid.push({ o, box });
          const kind = g.type + p.count + "|" + box.map((x) => Math.round(x * 100)).join(), like = piles.get(kind);
          if (!mat.transparent && mat.colorWrite !== false) if (like) like.n++; else piles.set(kind, { o, box, n: 1 });
        }
        if (holes) { out.nans++; if (out.nan.length < 3) out.nan.push(called(o)); }
        else {
          if (sees || o.isInstancedMesh || o.isSkinnedMesh || box[0] <= out.cam[0] && box[3] >= out.cam[0] && box[1] <= out.cam[1] && box[4] >= out.cam[1] && box[2] <= out.cam[2] && box[5] >= out.cam[2]) out.seen++;
          if (mat.side !== 1) for (let a = 0; a < 3; a++) { span[a] = Math.min(span[a], box[a]); span[a + 3] = Math.max(span[a + 3], box[a + 3]); }
          if (!o.isSkinnedMesh && !o.isInstancedMesh && mat.side !== 2 && mat.colorWrite !== false) list.push({ o, box, back: mat.side === 1 });
        }
      }
    }
    let tied = false; // to bones of its own
    if (o.isSkinnedMesh && o.skeleton && o.skeleton.bones[0]) { // a plain clone() of a rigged model keeps the first one's
      const bone = o.skeleton.bones[0], up = new Set(); for (let e = bone; e; e = e.parent) up.add(e);
      for (let e = o; e && e !== scene && !tied; e = e.parent) tied = up.has(e);
      if (tied) owned.add(bone); else if (up.has(scene)) others.push({ o, bone }); else { out.strays++; if (out.stray.length < 3) out.stray.push(called(o)); }
    }
    if (tied && o.skeleton.bones.length > 11 && !nan) { // as it was modelled: no bone turned against the others
      const { bones, boneInverses } = o.skeleton, first = bones[0] && boneInverses[0] && mul(bones[0].matrixWorld.elements, boneInverses[0].elements);
      if (first && fin(first) && bones.every((b, i) => { const x = b && boneInverses[i] && mul(b.matrixWorld.elements, boneInverses[i].elements), size = Math.hypot(first[0], first[1], first[2]) || 1; return x && [0, 1, 2, 4, 5, 6, 8, 9, 10].every((e) => Math.abs(x[e] - first[e]) < .02 * size); })) { out.rests++; if (out.rest.length < 3) out.rest.push(called(o)); }
    }
    for (const c of o.children) visit(c, nan);
  };
  visit(scene, false);
  if (!lights && !scene.environment) out.unlit = needs;
  for (const { o, bone } of others) if (owned.has(bone)) { out.twinned++; if (out.twins.length < 3) out.twins.push(called(o)); }
  // A wide, flat thing whose triangles all look down, under the camera: the ground, seen from the side that isn't
  // drawn. One that's over the camera is a ceiling, and as it should be.
  const ground = Math.max(1e-6, (span[3] - span[0]) * (span[5] - span[2]));
  for (const { o, box, back } of list) {
    if (out.down.length > 2 || (box[3] - box[0]) * (box[5] - box[2]) < .04 * ground || !(cm[13] > box[1])) continue;
    const g = o.geometry, p = g.attributes.position, ix = g.index, tris = Math.floor((ix ? ix.count : p.count) / 3), step = Math.max(1, Math.floor(tris / 1500)), m = o.matrixWorld.elements;
    const turned = m[0] * (m[5] * m[10] - m[6] * m[9]) - m[4] * (m[1] * m[10] - m[2] * m[9]) + m[8] * (m[1] * m[6] - m[2] * m[5]) < 0 ? -1 : 1;
    let up = 0, low = 0, all = 0; const near = [];
    for (let t = 0; t < tris; t += step) {
      const [a, b, c] = [0, 1, 2].map((e) => { const i = ix ? ix.getX(t * 3 + e) : t * 3 + e; return at(m, p.getX(i), p.getY(i), p.getZ(i)); });
      const u = [b[0] - a[0], b[1] - a[1], b[2] - a[2]], w = [c[0] - a[0], c[1] - a[1], c[2] - a[2]], nx = u[1] * w[2] - u[2] * w[1], ny = (u[2] * w[0] - u[0] * w[2]) * turned * (back ? -1 : 1), nz = u[0] * w[1] - u[1] * w[0], area = Math.hypot(nx, ny, nz);
      all += area; if (Math.abs(ny) > .35 * area) { if (ny > 0) up += area; else low += area; near.push([Math.hypot((a[0] + b[0] + c[0]) / 3 - cm[12], (a[2] + b[2] + c[2]) / 3 - cm[14]), (a[1] + b[1] + c[1]) / 3]); }
    }
    if (!(low > .55 * all && low > 9 * up)) continue;
    const by = near.sort((a, b) => a[0] - b[0]).slice(0, Math.max(6, Math.ceil(near.length * .03))).map((x) => x[1]).sort((a, b) => a - b);
    if (by[Math.floor(by.length / 2)] < cm[13]) out.down.push(called(o, box));
  }
  // Three or more of a kind, one inside the other: copies that were added to the scene and never put in their places.
  // Not what's kept out of sight until it's wanted: shrunk to nothing, far off, or under the ground.
  const under = (x, z, y) => solid.some(({ o, box }) => {
    if (!(box[0] <= x && box[3] >= x && box[2] <= z && box[5] >= z && box[4] > y) || (box[3] - box[0]) * (box[5] - box[2]) < .04 * ground) return false;
    const g = o.geometry, p = g.attributes.position, ix = g.index, m = o.matrixWorld.elements, tris = Math.floor((ix ? ix.count : p.count) / 3);
    for (let t = 0; t < tris; t++) {
      const [a, b, c] = [0, 1, 2].map((e) => { const i = ix ? ix.getX(t * 3 + e) : t * 3 + e; return at(m, p.getX(i), p.getY(i), p.getZ(i)); });
      const d = (b[2] - c[2]) * (a[0] - c[0]) + (c[0] - b[0]) * (a[2] - c[2]), s = ((b[2] - c[2]) * (x - c[0]) + (c[0] - b[0]) * (z - c[2])) / d, u = ((c[2] - a[2]) * (x - c[0]) + (a[0] - c[0]) * (z - c[2])) / d;
      if (s >= 0 && u >= 0 && s + u <= 1) { const h = s * a[1] + u * b[1] + (1 - s - u) * c[1]; if (h > y && h < y + 30) return true; }
    }
    return false;
  });
  for (const { o, box, n } of piles.values()) {
    const [x, y, z] = [0, 1, 2].map((a) => (box[a] + box[a + 3]) / 2);
    if (n < 3 || Math.max(box[3] - box[0], box[4] - box[1], box[5] - box[2]) < .05 || Math.hypot(x - cm[12], z - cm[14]) > 200 || box[4] < cm[13] - 15 || under(x, z, box[4] + .01)) continue;
    out.piled += n; if (out.pile.length < 3) out.pile.push(n + " times " + called(o, box) + ", at " + [x, y, z].map(num).join(", "));
  }
  // Drawn for a window of another shape than the one it's shown in.
  if (camera.isPerspectiveCamera && !(camera.view && camera.view.enabled)) {
    const b = r.domElement.getBoundingClientRect(); let whole = true;
    try { const s = {}, f = {}; r.getSize({ set(w, h) { s.w = w; s.h = h; return this; } }); r.getViewport({ copy(q) { f.w = q.z; f.h = q.w; return this; } }); whole = !(s.w && f.w) || Math.abs(Math.log(f.w / f.h / (s.w / s.h))) < .05; } catch (e) {}
    if (whole && b.width > 40 && b.height > 40 && camera.aspect > 0) { const off = b.width / b.height / camera.aspect; if (Math.abs(Math.log(off)) > .05) { out.wide = Math.round((off - 1) * 100); out.aspect = [camera.aspect, b.width / b.height].map((x) => +x.toFixed(2)); } }
  }
  return JSON.stringify(out);
})()`

type threeLook struct {
	Rev    string     `json:"rev"`
	Tris   int        `json:"tris"`
	Calls  int        `json:"calls"`
	Things int        `json:"things"`
	Meshes int        `json:"meshes"`
	Seen   int        `json:"seen"` // meshes in the camera's view, or that may be
	Cam    [3]float64 `json:"cam"`
	Way    [3]float64 `json:"way"`
	Lost   bool       `json:"lost"` // the camera's place or its lens isn't a number
	NaN    []string   `json:"nan"`
	NaNs   int        `json:"nans"`
	Whence string     `json:"-"`    // which of the page's lines made the first of them so (page_nan.go)
	Down   []string   `json:"down"` // wide, flat things that face down, under the camera
	Rest   []string   `json:"rest"` // characters standing as they were modelled
	Rests  int        `json:"rests"`
	Stray  []string   `json:"stray"` // skinned meshes tied to bones that aren't in the scene
	Strays int        `json:"strays"`
	Twins  []string   `json:"twins"` // and to another character's
	Twin   int        `json:"twinned"`
	Torn   []string   `json:"torn"` // solids whose triangles came apart: what they were made as
	Tears  int        `json:"tears"`
	Pile   []string   `json:"pile"` // things of a kind, three or more in the very same place
	Piled  int        `json:"piled"`
	Unlit  int        `json:"unlit"`  // things that need light in a scene without any
	Wide   int        `json:"wide"`   // how much too wide everything is drawn, in percent (under 0: too narrow)
	Aspect []float64  `json:"aspect"` // the camera's, and that of the canvas as it's shown
	Floats []floating `json:"-"`      // what stands on nothing (page_floats.go)
	Wedged wedged     `json:"-"`      // what hides its picture from right before the camera (page_wedged.go)
	Missed string     `json:"-"`      // what was asked for and isn't in the picture (page_unseen.go)
}

// lookIntoThree is what's in the 3D scene the page draws now; false for a page that draws none.
func lookIntoThree(ctx context.Context, cc *cdpConn) (v threeLook, has bool) {
	res, err := cc.call(ctx, "Runtime.evaluate", map[string]any{"expression": threeLookJS, "returnByValue": true, "timeout": 5000})
	if err != nil {
		return v, false
	}
	var r struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	if json.Unmarshal(res, &r) != nil || json.Unmarshal([]byte(r.Result.Value), &v) != nil {
		return v, false
	}
	if v.Meshes > 1 && !v.Lost {
		v.Floats, v.Wedged = standsOnNothing(ctx, cc), cameraWedged(ctx, cc)
	}
	return v, v.Things > 0 || v.Meshes > 0
}

// words is the scene as check_page tells of it: a line of what it holds, then what's wrong in it.
func (v threeLook) words() (string, int) {
	place := func(p [3]float64) string { return fmt.Sprintf("%v, %v, %v", p[0], p[1], p[2]) }
	var b strings.Builder
	fmt.Fprintf(&b, "Its 3D scene: %s, %s and %s drawn a frame", countOf(v.Things, "thing", "things"), countOf(v.Calls, "draw call", "draw calls"), countOf(v.Tris, "triangle", "triangles"))
	if !v.Lost {
		fmt.Fprintf(&b, "; the camera is at %s and looks along %s", place(v.Cam), place(v.Way))
	}
	b.WriteString(".\n")
	bad := v.faults(false)
	if len(bad) > 0 {
		fmt.Fprintf(&b, "Wrong in the scene, as measured (%d):\n- %s\n", len(bad), strings.Join(bad, "\n- "))
	}
	return b.String(), len(bad)
}

// faults is what's wrong in the scene, a sentence or two for each. sure: only what's wrong whenever it's looked
// at; a character may stand still, and the camera look away, while a game waits to begin or is over.
func (v threeLook) faults(sure bool) (bad []string) {
	some := func(list []string, n int) string {
		s := strings.Join(list, "; ")
		if n > len(list) {
			s += fmt.Sprintf("; and %d more", n-len(list))
		}
		return s
	}
	whence := ""
	if v.Whence != "" {
		whence = " " + v.Whence
	}
	if v.Lost {
		bad = append(bad, "The camera's place or lens isn't a number (NaN), so nothing can be seen: something it's worked out from is missing or not a number itself."+whence)
	}
	if v.NaNs > 0 {
		bad = append(bad, fmt.Sprintf("%s a place, a size or a shape that isn't a number (NaN), and can't be drawn: %s.", map[bool]string{true: "One thing has", false: fmt.Sprintf("%d things have", v.NaNs)}[v.NaNs == 1], some(v.NaN, v.NaNs))+map[bool]string{false: whence}[v.Lost])
	}
	if len(v.Down) > 0 {
		bad = append(bad, fmt.Sprintf("Nothing of %s is drawn as it's seen from above: its triangles face down, and three.js draws a triangle from its front alone. If it's the ground, turn them round (swap two of every three indices; a plane laid down takes rotation.x = -Math.PI / 2) or give its material side: THREE.DoubleSide.", some(v.Down, len(v.Down))))
	}
	if v.Unlit > 0 {
		bad = append(bad, fmt.Sprintf("There's no light in the scene, and %s it (MeshStandardMaterial and the like): %s black.", countOf(v.Unlit, "thing needs", "things need"), map[bool]string{true: "it's", false: "they're"}[v.Unlit == 1]))
	}
	if !sure && !v.Lost && v.Seen == 0 && v.Meshes > 2 {
		bad = append(bad, fmt.Sprintf("None of its %d things is in the camera's view.", v.Meshes))
	}
	if v.Wide != 0 && len(v.Aspect) == 2 {
		way, by := "wide", v.Wide
		if by < 0 {
			way, by = "narrow", -by
		}
		bad = append(bad, fmt.Sprintf("Everything is drawn %d%% too %s: camera.aspect is %v and the canvas is shown at %v. Set it as the page starts and whenever its size changes, then call camera.updateProjectionMatrix().", by, way, v.Aspect[0], v.Aspect[1]))
	}
	if v.Tears > 0 {
		bad = append(bad, fmt.Sprintf("%s torn into loose triangles (made as %s): each corner was moved by a chance of its own, and in that geometry triangles that meet have corners of their own. Join them first (deleteAttribute('normal') and ('uv'), then mergeVertices from three/addons/utils/BufferGeometryUtils.js), or move a corner by where it is, so that the same place always moves the same way; then computeVertexNormals().",
			countOf(v.Tears, "thing is", "things are"), strings.Join(v.Torn, ", ")))
	}
	if !sure && v.Piled > 0 {
		bad = append(bad, fmt.Sprintf("%d things are drawn inside others just like them, in the very same place: %s. If they belong in places of their own, those were never set: give a position to what's added to the scene (the group they're in, when they have one).",
			v.Piled, strings.Join(v.Pile, "; ")))
	}
	if s := floatWords(v.Floats, ""); !sure && s != "" {
		bad = append(bad, s)
	}
	if s := v.Wedged.words(""); !sure && s != "" {
		bad = append(bad, s)
	}
	if !sure && v.Missed != "" {
		bad = append(bad, v.Missed)
	}
	const copyIt = "a plain .clone() of a rigged model does that. Copy it with SkeletonUtils.clone (three/addons/utils/SkeletonUtils.js), and give the copy an AnimationMixer of its own"
	if v.Strays > 0 {
		bad = append(bad, fmt.Sprintf("%s tied to bones that aren't in the scene, so no animation reaches %s: %s; %s.",
			map[bool]string{true: "The mesh of a character is", false: fmt.Sprintf("The meshes of %d characters are", v.Strays)}[v.Strays == 1], map[bool]string{true: "it", false: "them"}[v.Strays == 1], some(v.Stray, v.Strays), copyIt))
	}
	if v.Twin > 0 {
		bad = append(bad, fmt.Sprintf("%s tied to another one's bones, so %s drawn in its place and its pose: %s; %s.",
			map[bool]string{true: "The mesh of a character is", false: fmt.Sprintf("The meshes of %d characters are", v.Twin)}[v.Twin == 1], map[bool]string{true: "it's", false: "they're"}[v.Twin == 1], some(v.Twins, v.Twin), copyIt))
	}
	if !sure && v.Rests > 0 {
		one := v.Rests == 1
		bad = append(bad, fmt.Sprintf("%s in the pose %s modelled in, arms held out: %s. No animation moves %s now. If one should (the game has begun), play it with an AnimationMixer made for that very model, and call mixer.update(seconds) every frame.",
			map[bool]string{true: "A character stands", false: fmt.Sprintf("%d characters stand", v.Rests)}[one], map[bool]string{true: "it was", false: "they were"}[one], some(v.Rest, v.Rests), map[bool]string{true: "it", false: "them"}[one]))
	}
	return bad
}
