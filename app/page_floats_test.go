package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWhatStandsOnNothingInAScene(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node here")
	}
	if out, err := exec.Command(node, "testdata/page_floats_test.js").CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestHowWhatFloatsIsTold(t *testing.T) {
	tower := floating{What: "`tower`", N: 20, Size: [3]float64{6.3, 19.4, 6.3}, At: [3]float64{0, 15.2, 0}, Low: 5.5, On: 4.21, Over: "an unnamed IcosahedronGeometry", Share: 0.55}
	buoy := floating{What: "`buoy`", N: 1, Size: [3]float64{1, 2, 1}, At: [3]float64{9, 1.3, 0}, Low: 0.3, Over: "`sea`", Share: 0.06}
	const told = "`tower` with what's joined to it (20 pieces), 6.3 × 19.4 × 6.3 units, around 0, 15.2, 0: its lowest point is at y = 5.5, and what's under it (an unnamed IcosahedronGeometry) ends at y = 4.21"
	if got, want := floatWords([]floating{tower}, ""), "Something stands on nothing: "+told+". It touches nothing else either. If it isn't meant to float, lower it by 1.3."; got != want {
		t.Errorf("%s\nwant %s", got, want)
	}
	if got, want := floatWords([]floating{tower, buoy, buoy, buoy}, " here"), "4 things here stand on nothing: "+told+"; `buoy`, 1 × 2 × 1 units, around 9, 1.3, 0: its lowest point is at y = 0.3, and what's under it (`sea`) ends at y = 0; `buoy`, "; !strings.HasPrefix(got, want) || !strings.HasSuffix(got, "; and 1 more. They touch nothing else either. If they aren't meant to float, lower each by the difference.") {
		t.Errorf("%s\nwant %s…", got, want)
	}
	v := threeLook{Things: 9, Meshes: 9, Seen: 9, Floats: []floating{tower, buoy}}
	if h := v.hints(); len(h) != 1 || !strings.HasPrefix(h[0], "Something in its 3D scene stands on nothing: `tower`") {
		t.Errorf("a play tells of what's plain to see: %q", h)
	}
	if len(v.faults(true)) != 0 || len(v.faults(false)) != 1 || !strings.HasPrefix(v.faults(false)[0], "2 things stand on nothing: ") {
		t.Errorf("it's no fault of a page that ran, and check_page tells of all: %q, %q", v.faults(true), v.faults(false))
	}
	if h := (threeLook{Floats: []floating{buoy}}).hints(); len(h) != 0 || floatWords(nil, "") != "" {
		t.Errorf("little things: %q", h)
	}
}

// A page that runs, whose tower hangs over its rock: the play says that it ran, and what looks off in it.
func TestAPageWhoseTowerFloatsRunsAndIsToldSo(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	page := func(foot string) string {
		return `<!doctype html><html><head><title>Tower</title></head><body><canvas id="c" width="640" height="400" style="width:640px;height:400px"></canvas><script type="module">
const attr = (a) => ({ count: a.length / 3, getX: (i) => a[i * 3], getY: (i) => a[i * 3 + 1], getZ: (i) => a[i * 3 + 2] }), I = (y = 0) => [1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, y, 0, 1];
const box = (w, h) => { const p = []; for (const x of [-w, w]) for (const y of [0, h]) for (const z of [-w, w]) p.push(x, y, z); const n = [0, 1, 3, 0, 3, 2, 4, 6, 7, 4, 7, 5, 0, 4, 5, 0, 5, 1, 2, 3, 7, 2, 7, 6, 0, 2, 6, 0, 6, 4, 1, 5, 7, 1, 7, 3]; return { type: "BoxGeometry", attributes: { position: attr(p) }, index: { count: n.length, getX: (i) => n[i] } }; };
const mesh = (name, geometry, y) => ({ isMesh: true, type: "Mesh", name, visible: true, children: [], matrixWorld: { elements: I(y) }, material: { isMeshBasicMaterial: true, side: 0, opacity: 1 }, geometry });
const scene = { isScene: true, visible: true, children: [mesh("rock", box(6, 4), 0), mesh("tower", box(2, 15), ` + foot + `)], matrixWorld: { elements: I() } };
const at = I(8), back = I(-8); at[14] = 40; back[14] = -40;
const camera = { isPerspectiveCamera: true, aspect: 1.6, matrixWorld: { elements: at }, matrixWorldInverse: { elements: back }, projectionMatrix: { elements: [1.5, 0, 0, 0, 0, 2.4, 0, 0, 0, 0, -1, -1, 0, 0, -0.2, 0] } };
const c = document.getElementById("c"), g = c.getContext("2d"), r = { domElement: c, info: { render: { calls: 2, triangles: 24 } }, render() { g.fillStyle = "#889"; g.fillRect(0, 200, 640, 100); } };
if (window.__THREE_DEVTOOLS__) __THREE_DEVTOOLS__.dispatchEvent(new CustomEvent("observe", { detail: r }));
(function loop() { r.render(scene, camera); requestAnimationFrame(loop); })();
</script></body></html>`
	}
	const says = "Something stands on nothing: `tower`, 4 × 15 × 4 units, around 0, 12.8, 0: its lowest point is at y = 5.3, and what's under it (`rock`) ends at y = 4. It touches nothing else either. If it isn't meant to float, lower it by 1.3."
	if pc := playPage(t.Context(), page("5.3"), "", false); !pc.OK || len(pc.Problems) != 0 || len(pc.Hints) != 1 || pc.Hints[0] != strings.Replace(says, "Something", "Something in its 3D scene", 1) {
		t.Errorf("the play: %+v", pc)
	}
	if pc := playPage(t.Context(), page("4"), "", false); !pc.OK || len(pc.Hints) != 0 {
		t.Errorf("a tower on its rock: %+v", pc)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tower.html"), []byte(page("5.3")), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "x", folder: dir, set: toolSetSite}
	if res, shown, bad := toolCall(t, ts, "check_page", `{"path":"tower.html"}`); bad || !strings.Contains(res, "- "+says) || !strings.HasSuffix(shown, ": no errors, but 1 thing wrong in its 3D scene") {
		t.Errorf("check_page (%s): %s", shown, res)
	}
}
