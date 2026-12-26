package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWhatsReadOutOfA3DScene(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node here")
	}
	out, err := exec.Command(node, "testdata/page_three_test.js").CombinedOutput()
	if err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestWhatA3DScenesFaultsAreCalled(t *testing.T) {
	good := threeLook{Things: 1, Meshes: 1, Seen: 1, Calls: 1, Tris: 12, Cam: [3]float64{0, 2.5, 12}, Way: [3]float64{0, -0.2, -1}}
	if words, n := good.words(); n != 0 || words != "Its 3D scene: 1 thing, 1 draw call and 12 triangles drawn a frame; the camera is at 0, 2.5, 12 and looks along 0, -0.2, -1.\n" {
		t.Errorf("%d: %s", n, words)
	}
	bad := threeLook{Things: 9, Meshes: 8, Lost: true, NaN: []string{"`a`"}, NaNs: 1, Down: []string{"`earth`, 80 × 0 × 80 units"}, Rest: []string{"`x`", "`y`", "`z`"}, Rests: 5,
		Stray: []string{"`knight`"}, Strays: 1, Twins: []string{"`ghoul`", "`ghoul`"}, Twin: 2, Unlit: 1, Tears: 4, Torn: []string{"DodecahedronGeometry", "BoxGeometry"}, Piled: 9, Pile: []string{"9 times `plinth`, 1 × 1 × 1 units, at 0, 0.5, 0"}, Wide: -38, Aspect: []float64{1.6, 1}}
	if sure := bad.faults(true); len(sure) != 8 || strings.Contains(strings.Join(sure, "\n"), "stand in the pose") || len((threeLook{Things: 3, Meshes: 3}).faults(true)) > 0 {
		t.Errorf("what a play is sure of: %q", sure)
	}
	words, n := bad.words()
	for _, w := range []string{"\nWrong in the scene, as measured (10):\n- The camera's place or lens isn't a number (NaN)", "- One thing has a place, a size or a shape that isn't a number (NaN), and can't be drawn: `a`.",
		"- Nothing of `earth`, 80 × 0 × 80 units is drawn as it's seen from above", "- There's no light in the scene, and 1 thing needs it (MeshStandardMaterial and the like): it's black.",
		"- Everything is drawn 38% too narrow: camera.aspect is 1.6 and the canvas is shown at 1.",
		"- The mesh of a character is tied to bones that aren't in the scene, so no animation reaches it: `knight`; a plain .clone() of a rigged model does that. Copy it with SkeletonUtils.clone",
		"- 4 things are torn into loose triangles (made as DodecahedronGeometry, BoxGeometry): each corner was moved by a chance of its own", "- 9 things are drawn inside others just like them, in the very same place: 9 times `plinth`, 1 × 1 × 1 units, at 0, 0.5, 0. If they belong", "- The meshes of 2 characters are tied to another one's bones, so they're drawn in its place and its pose: `ghoul`; `ghoul`; a plain",
		"- 5 characters stand in the pose they were modelled in, arms held out: `x`; `y`; `z`; and 2 more. No animation moves them now."} {
		if !strings.Contains(words, w) {
			t.Errorf("%q isn't in:\n%s", w, words)
		}
	}
	if n != 10 || strings.Contains(words, "the camera is at") {
		t.Errorf("%d: %s", n, words)
	}
	if words, _ := (threeLook{Things: 3, Meshes: 3}).words(); !strings.Contains(words, "None of its 3 things is in the camera's view.") {
		t.Error(words)
	}
}

// groundPage is a page with a ground seen from above in it, drawn by a stand-in for three.js: order is that of its corners.
func groundPage(order, more string) string {
	return `<!doctype html><html><head><title>Gorge</title></head><body><canvas id="c" width="320" height="200" style="width:640px;height:400px"></canvas><script type="module">
const attr = (a) => ({ count: a.length / 3, getX: (i) => a[i * 3], getY: (i) => a[i * 3 + 1], getZ: (i) => a[i * 3 + 2] }), I = () => [1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1];
const idx = [` + order + `], ground = { isMesh: true, type: "Mesh", name: "earth", visible: true, children: [], matrixWorld: { elements: I() }, material: { isMeshStandardMaterial: true, side: 0 },
  geometry: { type: "BufferGeometry", attributes: { position: attr([-40, 0, -40, 40, 0, -40, -40, 0, 40, 40, 0, 40]) }, index: { count: 6, getX: (i) => idx[i] } } };
const sun = { isLight: true, intensity: 1, visible: true, children: [], matrixWorld: { elements: I() } }, scene = { isScene: true, visible: true, children: [sun, ground], matrixWorld: { elements: I() } };
const at = I(), back = I(); at[13] = 2; back[13] = -2;
const camera = { isPerspectiveCamera: true, aspect: 1.6, matrixWorld: { elements: at }, matrixWorldInverse: { elements: back }, projectionMatrix: { elements: [1, 0, 0, 0, 0, 1.7, 0, 0, 0, 0, -1, -1, 0, 0, -.2, 0] } };
const c = document.getElementById("c"), g = c.getContext("2d"), r = { domElement: c, info: { render: { calls: 1, triangles: 2 } }, render() { g.fillStyle = "#889"; g.fillRect(0, 0, 320, 100); } };
if (window.__THREE_DEVTOOLS__) __THREE_DEVTOOLS__.dispatchEvent(new CustomEvent("observe", { detail: r }));
(function loop() { r.render(scene, camera); requestAnimationFrame(loop); })();
` + more + `
</script></body></html>`
}

// check_page looks into the scene of a page that draws one, from tool set 12 on.
func TestCheckPageLooksIntoThe3DScene(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	dir := t.TempDir()
	page := func(name, order string) {
		os.WriteFile(filepath.Join(dir, name), []byte(groundPage(order, "")), 0o644)
	}
	page("down.html", "0, 1, 2, 1, 3, 2")
	page("up.html", "0, 2, 1, 1, 2, 3")
	ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "x", folder: dir, set: toolSetSite}
	const holds = "Its 3D scene: 1 thing, 1 draw call and 2 triangles drawn a frame; the camera is at 0, 2, 0 and looks along 0, 0, -1.\n"
	res, shown, bad := toolCall(t, ts, "check_page", `{"path":"down.html"}`)
	if bad || !strings.HasSuffix(shown, ": no errors, but 1 thing wrong in its 3D scene") || !strings.Contains(res, holds+"Wrong in the scene, as measured (1):\n- Nothing of `earth`, 80 × 0 × 80 units is drawn as it's seen from above: its triangles face down") {
		t.Errorf("(%s) %s", shown, res)
	}
	if res, shown, _ = toolCall(t, ts, "check_page", `{"path":"up.html"}`); !strings.HasSuffix(shown, ": no errors") || !strings.Contains(res, holds) || strings.Contains(res, "Wrong in the scene") {
		t.Errorf("(%s) %s", shown, res)
	}
	ts.set = toolSetSteps
	if res, shown, _ = toolCall(t, ts, "check_page", `{"path":"down.html"}`); !strings.HasSuffix(shown, ": no errors") || strings.Contains(res, "3D scene") {
		t.Errorf("tool set 11 (%s): %s", shown, res)
	}
}
