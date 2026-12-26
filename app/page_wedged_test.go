package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWhenACameraStandsInSomething(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node here")
	}
	if out, err := exec.Command(node, "testdata/page_wedged_test.js").CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

// A page that runs, whose camera stands right before a slab: the play says that it ran, and what looks off in it. walks
// is what a pressed key does to the camera's place.
func TestAPageWhoseCameraStandsInSomethingRunsAndIsToldSo(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	page := func(z, walks string) string {
		return `<!doctype html><html><head><title>Hall</title></head><body style="margin:0"><canvas id="c" width="640" height="400" style="display:block;width:100vw;height:100vh"></canvas><script type="module">
const attr = (a) => ({ count: a.length / 3, getX: (i) => a[i * 3], getY: (i) => a[i * 3 + 1], getZ: (i) => a[i * 3 + 2] }), I = (x = 0, y = 0, z = 0) => [1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, x, y, z, 1];
const box = (w, h, d) => { const p = []; for (const x of [-w, w]) for (const y of [0, h]) for (const z of [-d, d]) p.push(x, y, z); const n = [0, 1, 3, 0, 3, 2, 4, 6, 7, 4, 7, 5, 0, 4, 5, 0, 5, 1, 2, 3, 7, 2, 7, 6, 0, 2, 6, 0, 6, 4, 1, 5, 7, 1, 7, 3]; return { type: "BoxGeometry", attributes: { position: attr(p) }, index: { count: n.length, getX: (i) => n[i] } }; };
const mesh = (name, geometry, at) => ({ isMesh: true, type: "Mesh", name, visible: true, children: [], matrixWorld: { elements: at }, material: { isMeshBasicMaterial: true, side: 0, opacity: 1 }, geometry });
const scene = { isScene: true, visible: true, children: [mesh("ground", box(60, 0.1, 60), I(0, -0.1, 0)), ...[-20, -10, 0, 10, 20].map((x) => mesh("pillar", box(1, 12, 1), I(x, 0, 0))), mesh("slab", box(4, 6, 0.2), I(0, 0, 29))], matrixWorld: { elements: I() } };
let z = ` + z + `; addEventListener("keydown", (e) => { if (e.code === "ArrowUp") z = ` + walks + `; });
const camera = { isPerspectiveCamera: true, near: 0.1, aspect: 1.6, matrixWorld: { elements: I(0, 2, z) }, matrixWorldInverse: { elements: I(0, -2, -z) }, projectionMatrix: { elements: [1.5, 0, 0, 0, 0, 2.4, 0, 0, 0, 0, -1, -1, 0, 0, -0.2, 0] } };
const c = document.getElementById("c"), g = c.getContext("2d"), r = { domElement: c, info: { render: { calls: 2, triangles: 24 } }, render() { camera.matrixWorld.elements[14] = z; camera.matrixWorldInverse.elements[14] = -z; for (let x = 0; x < 640; x += 20) { g.fillStyle = "hsl(" + x + ", 60%, " + (20 + x / 10) + "%)"; g.fillRect(x, 0, 20, 400); } } };
if (window.__THREE_DEVTOOLS__) __THREE_DEVTOOLS__.dispatchEvent(new CustomEvent("observe", { detail: r }));
(function loop() { r.render(scene, camera); requestAnimationFrame(loop); })();
</script></body></html>`
	}
	const says = "Something hides 100% of the picture from close before the camera, which stands at 0, 2, 30: `slab`, 8 × 6 × 0.4 units around 0, 3, 29, begins 0.8 before it. Most things in the scene are about 31.9 units away. The camera seems to stand in something or behind it. If that isn't meant so, move the camera to where it sees what the scene is about, or take out what's in its way."
	for _, x := range []struct {
		what, z, walks string
		told           bool
	}{{"a camera that stands there", "30", "z", true}, {"a player who walks up to it", "40", "30", false}, {"and one who steps out", "30", "40", false}} {
		pc := playPage(t.Context(), page(x.z, x.walks), "", false)
		if want := strings.Replace(says, "the picture", "the picture of its 3D scene", 1); !pc.OK || len(pc.Problems) != 0 || (len(pc.Hints) == 1 && pc.Hints[0] == want) != x.told || !x.told && len(pc.Hints) != 0 {
			t.Errorf("%s: %+v", x.what, pc)
		}
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hall.html"), []byte(page("30", "z")), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "x", folder: dir, set: toolSetSite}
	if res, shown, bad := toolCall(t, ts, "check_page", `{"path":"hall.html"}`); bad || !strings.Contains(res, "- "+says) || !strings.HasSuffix(shown, ": no errors, but 1 thing wrong in its 3D scene") {
		t.Errorf("check_page (%s): %s", shown, res)
	}
	if res, shown, bad := toolCall(t, ts, "check_page", `{"path":"hall.html","steps":[{"press":"ArrowUp"}]}`); bad || strings.Contains(res, "Something hides") {
		t.Errorf("with steps, which may have led there (%s): %s", shown, res)
	}
}
