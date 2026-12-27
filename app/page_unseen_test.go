package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// What's missing in a picture is said of what was asked for by name, wherever that is, and when hardly anything is in it.
func TestWhatACameraDoesntSeeIsSaid(t *testing.T) {
	view := func(things ...string) (v cameraView) { // "desk" is seen, "cat behind the camera" isn't
		v.Eye, v.Way = [3]float64{4.6, 1.7, 2.6}, [3]float64{0, -0.03, -1}
		for _, s := range things {
			name, where, _ := strings.Cut(s, " ")
			v.Things = append(v.Things, viewThing{Name: name, Seen: map[bool]int{true: 40}[where == ""], Where: where, At: [3]float64{1, 0.5, -2}})
		}
		return v
	}
	const camera, now = " The camera stands at 4.6, 1.7, 2.6 and looks along 0, -0.03, -1.", " at x 1, y 0.5, z -2"
	put := func(what ...string) string { // no place was found for them, nor another for the camera
		if len(what) == 0 {
			return camera + " Move it, or what's in its way, so that they show."
		}
		for i := range what {
			what[i] = "`" + what[i] + "`" + now
		}
		return camera + " Put " + andList(what) + " where nothing hides it."
	}
	asked := "A wizard's workshop: his desk, bookshelves up to the ceiling, his cat, a street lamp and wolves. The wizard stands at his work."
	hidden := []string{"desk hidden behind `wall`", "wizard hidden behind `wall`", "chair hidden behind `wall`", "globe hidden behind `wall`", "orrery hidden behind `wall`", "chest left of the picture", "skull behind the camera"}
	for _, c := range []struct {
		what   string
		view   cameraView
		asked  string
		expect string
	}{
		{"all is seen", view("desk", "wizard", "cat"), asked, ""},
		{"nobody asked for what isn't", view("desk", "globe behind the camera", "chair"), asked, ""},
		{"the cat", view("desk", "cat behind the camera", "chair"), asked, "Asked for and placed, but not in its picture: `cat` (behind the camera)." + put("cat")},
		{"another cat is", view("desk", "cat behind the camera", "cat"), asked, ""},
		{"or a black one", view("desk", "cat behind the camera", "black-cat"), asked, ""},
		{"neither of two", view("desk", "cat behind the camera", "black-cat behind the camera"), asked, "Asked for and placed, but not in its picture: `cat` and `black-cat` (behind the camera)." + put("cat", "black-cat")},
		{"whatever its file is called", view("desk", "old-black_cat2 behind the camera", "chair"), asked, "Asked for and placed, but not in its picture: `old-black_cat2` (behind the camera)." + put("old-black_cat2")},
		{"it's only like one", view("desk", "cat-basket behind the camera", "chair"), asked, ""},
		{"one of many", view("bookshelf left of the picture", "wolf below the picture", "streetlamp left of the picture"), asked,
			"Asked for and placed, but not in its picture: `bookshelf` and `streetlamp` (left of the picture); `wolf` (below the picture)." + put("bookshelf", "wolf", "streetlamp")},
		{"hardly anything", view(append(hidden, "books", "lamp")...), asked,
			"Of the 9 different 3D models it places its camera sees 2. Most of the others are behind `wall`. Asked for and placed, but not in its picture: `desk` and `wizard` (hidden behind `wall`)." + put("desk", "wizard")},
		{"and nobody asked for it", view(append(hidden, "books", "lamp")...), "", "Of the 9 different 3D models it places its camera sees 2. Most of the others are behind `wall`." + put()},
		{"a third is enough", view(append(hidden, "books", "lamp", "vase", "rug")...), "", ""},
		{"a few things alone", view(hidden[:6]...), "", ""},
		{"with no names", view(" behind the camera", " behind the camera"), asked, ""},
		{"nothing is known", cameraView{}, asked, ""},
	} {
		if got := c.view.words(c.asked); got != c.expect {
			t.Errorf("%s:\n got %s\nwant %s", c.what, got, c.expect)
		}
	}
	pc := PageCheck{Hints: []string{"one"}, view: view("cat behind the camera")}
	if pc.missed("a dog"); len(pc.Hints) != 1 {
		t.Errorf("a hint about nothing: %q", pc.Hints)
	}
	if pc.missed("a cat"); len(pc.Hints) != 2 {
		t.Errorf("no hint: %q", pc.Hints)
	}
}

// From another place more would show: the best of those that were tried is told, with what doesn't show from there either.
func TestFromWhereACameraWouldSeeIt(t *testing.T) {
	const wall = "hidden behind `wall`"
	shows := func(near int, seen map[string]int) otherView {
		return otherView{At: [3]float64{float64(len(seen)), 2, float64(near)}, To: [3]float64{0, 1, 0}, Seen: seen, Near: near}
	}
	from := func(at string, n int) string {
		return fmt.Sprintf(" From %s one sees %d of the 4 kinds, tried out: camera.position.set(%s); camera.lookAt(0, 1, 0); (with OrbitControls, controls.target.set(0, 1, 0) too).", at, n, at)
	}
	const begins = " The camera stands at 0, 1, 5 and looks along 0, 0, -1."
	for _, c := range []struct {
		what   string
		views  []otherView
		expect string
	}{
		{"the one that shows most of what was asked for", []otherView{shows(0, map[string]int{"desk": 90, "cat": 60}), shows(0, map[string]int{"desk": 90, "cat": 60, "skull": 30}), shows(0, map[string]int{"desk": 90, "vase": 60, "skull": 30})}, from("3, 2, 0", 3)},
		{"what was asked for goes before the rest", []otherView{shows(0, map[string]int{"desk": 90, "cat": 60, "vase": 90}), {At: [3]float64{7, 2, 0}, To: [3]float64{0, 1, 0}, Seen: map[string]int{"desk": 90, "cat": 60, "skull": 30}}}, from("7, 2, 0", 3)},
		{"what doesn't show from there either", []otherView{shows(0, map[string]int{"desk": 90, "cat": 60})}, from("2, 2, 0", 2) + " Still not to be seen from there: `skull` at x 1, y 1, z 1. Put it where nothing hides it."},
		{"seen, but hardly", []otherView{shows(0, map[string]int{"desk": 90, "cat": 24, "skull": 24})}, ""},
		{"it loses one that was asked for", []otherView{shows(0, map[string]int{"cat": 90, "vase": 90})}, ""},
		{"nearly all of it is one thing", []otherView{shows(0, map[string]int{"desk": 30000, "cat": 60})}, ""},
		{"something stands right before it", []otherView{shows(2, map[string]int{"desk": 90, "cat": 60})}, ""},
		{"none was tried", nil, ""},
		{"it looks from behind", []otherView{{At: [3]float64{5, 1, -5}, To: [3]float64{5, 1, 0}, Seen: map[string]int{"desk": 90, "cat": 60}}, shows(0, map[string]int{"desk": 90, "vase": 30, "cat": 60, "skull": 30})}, from("4, 2, 0", 4)},
		{"and that shows no more than now", []otherView{{At: [3]float64{5, 1, -5}, To: [3]float64{5, 1, 0}, Seen: map[string]int{"desk": 90, "vase": 60, "cat": 60}}}, ""},
	} {
		v := cameraView{Eye: [3]float64{0, 1, 5}, Way: [3]float64{0, 0, -1}, All: 64000, Views: c.views, Things: []viewThing{{Name: "desk", Seen: 80}, {Name: "vase", Where: wall}, {Name: "cat", Where: wall, At: [3]float64{2, 1, 1}}, {Name: "skull", Where: wall, At: [3]float64{1, 1, 1}}}}
		if c.expect == "" {
			c.expect = " Put `cat` at x 2, y 1, z 1 and `skull` at x 1, y 1, z 1 where nothing hides it."
		}
		if got, want := v.words("a desk, a cat and a skull"), "Asked for and placed, but not in its picture: `cat` and `skull` ("+wall+")."+begins+c.expect; got != want {
			t.Errorf("%s:\n got %s\nwant %s", c.what, got, want)
		}
	}
	// From far away one sees all of it, as a row of dots: the desk is to stay half as wide and high as it is.
	v := cameraView{Eye: [3]float64{0, 1, 5}, Way: [3]float64{0, 0, -1}, All: 64000, Things: []viewThing{{Name: "desk", Seen: 1200}, {Name: "cat", Where: wall}, {Name: "skull", Where: wall}}}
	for points, want := range map[int]bool{299: false, 300: true} {
		v.Views = []otherView{shows(0, map[string]int{"desk": points, "cat": 60, "skull": 60})}
		if got := v.words("a desk, a cat and a skull"); strings.Contains(got, "tried out") != want {
			t.Errorf("a desk of %d points instead of 1200: %s", points, got)
		}
	}
	v.Things = append(v.Things, viewThing{Name: "urn", Seen: 90}, viewThing{Name: "jug", Seen: 90}, viewThing{Name: "mat", Where: wall}, viewThing{Name: "bed", Where: wall}, viewThing{Name: "tub", Where: wall}) // of the five it sees three now
	for more, want := range map[string]bool{"mat bed": true, "mat": false} {                                                                                                                                       // and what's missed isn't seen from there: it has to show far more of the rest
		seen := map[string]int{"desk": 1200, "urn": 90, "jug": 90}
		for _, k := range strings.Fields(more) {
			seen[k] = 90
		}
		v.Views = []otherView{{At: [3]float64{1, 1, 5}, To: [3]float64{1, 1, 0}, Seen: seen}}
		if got := v.words("a desk, a cat and a skull"); strings.Contains(got, "tried out") != want {
			t.Errorf("a place that shows %s as well: %s", more, got)
		}
	}
	v.Things[0].Seen, v.Views = 30000, []otherView{shows(0, map[string]int{"desk": 400, "cat": 60, "skull": 60})} // it fills half of the picture now
	if got := v.words("a desk, a cat and a skull"); !strings.Contains(got, "tried out") {
		t.Errorf("a desk that needn't be as large: %s", got)
	}
}

// What's missed is to go where the picture has room for it, if there is such a place and the rest of the picture is there:
// a camera that's moved makes another picture.
func TestWhatsMissedComesIntoThePicture(t *testing.T) {
	spot := func(x float64) *[3]float64 { return &[3]float64{x, 0, 1} }
	other := []otherView{{At: [3]float64{1, 2, 4}, To: [3]float64{0, 1, 0}, Seen: map[string]int{"desk": 900, "lamp": 60, "cat": 60, "skull": 60, "owl": 60}}}
	const moves = "From 1, 2, 4 one sees "
	for _, c := range []struct {
		what   string
		things []viewThing
		expect string // how what's to be done begins
		not    string
	}{
		{"one of them", []viewThing{{Name: "desk", Seen: 900}, {Name: "lamp", Seen: 60}, {Name: "cat", Where: "left of the picture", At: [3]float64{-9, 0, 2.5}, Spot: spot(2)}},
			"Leave the camera as it is, and move `cat` from x -9, z 2.5 to x 2, z 1: tried out, one sees it there.", moves},
		{"two, and none was found for a third", []viewThing{{Name: "desk", Seen: 900}, {Name: "lamp", Seen: 60}, {Name: "bed", Seen: 60}, {Name: "cat", Where: "left of the picture", Spot: spot(2)}, {Name: "owl", Where: "left of the picture", At: [3]float64{3, 0, 3}}, {Name: "skull", Where: "left of the picture", Spot: spot(-2)}},
			"Leave the camera as it is, and move `cat` from x 0, z 0 to x 2, z 1; `skull` from x 0, z 0 to x -2, z 1: tried out, one sees them there. Put `owl` at x 3, z 3 where nothing hides it.", moves},
		{"what hangs, what stood on something and what stays on it", []viewThing{{Name: "desk", Seen: 900}, {Name: "lamp", Seen: 60}, {Name: "bed", Seen: 60}, {Name: "owl", Where: "left of the picture", At: [3]float64{3, 2.4, 3}, Spot: &[3]float64{1, 2.42, 1}},
			{Name: "cat", Where: "left of the picture", At: [3]float64{0.1, 0.75, 0.2}, Spot: spot(2), On: "desk", Off: true}, {Name: "skull", Where: "left of the picture", At: [3]float64{0.1, 0.75, -0.2}, Spot: &[3]float64{-0.35, 0.74, 0.1}, On: "desk"}},
			"Leave the camera as it is, and move `owl` from x 3, y 2.4, z 3 to x 1, y 2.42, z 1; `cat` off `desk` to x 2, y 0, z 1 (so without `on`, and added to the scene like the others); `skull` on `desk` from at: [0.1, -0.2] to at: [-0.35, 0.1]: tried out, one sees them there.", moves},
		{"down on the ground", []viewThing{{Name: "desk", Seen: 900}, {Name: "cat", Where: "left of the picture", At: [3]float64{3, 0.8, 3}, Spot: spot(2)}}, "Leave the camera as it is, and move `cat` from x 3, y 0.8, z 3 to x 2, y 0, z 1: tried out, one sees it there.", moves},
		{"up from it", []viewThing{{Name: "desk", Seen: 900}, {Name: "cat", Where: "left of the picture", At: [3]float64{3, 0, 3}, Spot: &[3]float64{1, 0.8, 1}}}, "Leave the camera as it is, and move `cat` from x 3, y 0, z 3 to x 1, y 0.8, z 1: tried out, one sees it there.", moves},
		{"no place for what stands on something", []viewThing{{Name: "desk", Seen: 900}, {Name: "bed", Seen: 60}, {Name: "owl", Where: "left of the picture", Spot: spot(2)}, {Name: "cat", Where: "left of the picture", At: [3]float64{3, 0.8, 3}, On: "desk"}}, "Leave the camera as it is, and move `owl` from x 0, z 0 to x 2, z 1: tried out, one sees it there. Put `cat` on `desk` where nothing hides it.", moves},
		{"what comes along with what it stands on", []viewThing{{Name: "desk", Seen: 900}, {Name: "bed", Seen: 60}, {Name: "rug", Seen: 60}, {Name: "cat", Where: "behind the camera", At: [3]float64{0.1, 0.5, 0}, On: "cart", Along: "cart"}, {Name: "owl", Where: "behind the camera", On: "cart", Along: "cart"}, {Name: "cart", Where: "behind the camera", At: [3]float64{3, 0, 8}, Spot: spot(2)}},
			"Leave the camera as it is, and move `cart` from x 3, z 8 to x 2, z 1, with `cat` and `owl` on it: tried out, one sees it there.", moves},
		{"none for most of them", []viewThing{{Name: "desk", Seen: 900}, {Name: "lamp", Seen: 60}, {Name: "bed", Seen: 60}, {Name: "cat", Where: "left of the picture"}, {Name: "owl", Where: "left of the picture"}, {Name: "skull", Where: "left of the picture", Spot: spot(-2)}}, moves, "Leave"},
		{"hardly anything is in the picture", []viewThing{{Name: "desk", Seen: 900}, {Name: "bed", Where: "left of the picture"}, {Name: "rug", Where: "left of the picture"}, {Name: "cat", Where: "left of the picture", Spot: spot(2)}}, moves, "Leave"},
	} {
		v := cameraView{Eye: [3]float64{0, 1, 5}, Way: [3]float64{0, 0, -1}, All: 64000, Things: c.things, Views: other}
		_, got, _ := strings.Cut(v.words("a desk, a cat, an owl and a skull"), "looks along 0, 0, -1. ")
		if !strings.HasPrefix(got, c.expect) || strings.Contains(got, c.not) {
			t.Errorf("%s:\n got %s\nwant %s", c.what, got, c.expect)
		}
	}
}

var kitImports = func() string {
	s := ""
	for _, n := range []string{"EffectComposer", "RenderPass", "UnrealBloomPass", "OutputPass", "ShaderPass"} {
		s += `import "three/addons/postprocessing/` + n + `.js"; `
	}
	return s
}()

// kitPage is a page whose things come from the kit of /atmosphere, in a folder with stand-ins for them. inPage goes before
// its first frame, camera is where that stands and where it looks.
func kitPage(t *testing.T, camera, inPage string, things ...string) (page, dir string) {
	t.Helper()
	dir = t.TempDir()
	os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
	put := func(from, to string) {
		b, err := os.ReadFile(filepath.Join("skills", "atmosphere", "assets", from))
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, to), b, 0o644)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	put("air-kit.js", "air-kit.js")
	var list []string
	for _, s := range things { // "desk 0 0 -3", and how high if it isn't 0.8
		f := strings.Fields(s)
		put(map[bool]string{true: "assets/oak.glb", false: "assets/crate.glb"}[f[0] == "tree"], "assets/"+f[0]+".glb")
		list = append(list, fmt.Sprintf(`["%s", %s, %s, %s, %s]`, f[0], f[1], f[2], f[3], append(f, "0.8")[4]))
	}
	return `<!doctype html><html><body style="margin:0"><script type="importmap">{"imports": {"three": "https://cdn.jsdelivr.net/npm/three@0.170.0/build/three.module.js", "three/addons/": "https://cdn.jsdelivr.net/npm/three@0.170.0/examples/jsm/"}}</script>
<script src="air-kit.js"></script><script type="module">
import * as THREE from "three"; // and what the kit takes from the internet, so that the page has loaded only once it's there
` + kitImports + `
const { glb, sky, tick, mist } = await Air;
const renderer = new THREE.WebGLRenderer(), scene = new THREE.Scene(), camera = new THREE.PerspectiveCamera(50, innerWidth / innerHeight, 0.1, 100);
renderer.setSize(innerWidth, innerHeight); document.body.append(renderer.domElement); scene.background = new THREE.Color("#557799");
scene.add(new THREE.HemisphereLight("#fff", "#888", 3), mist({ at: [0, 1, 0], area: [4, 1, 4], count: 6 }));
const floor = new THREE.Mesh(new THREE.PlaneGeometry(30, 30).rotateX(-Math.PI / 2), new THREE.MeshStandardMaterial({ color: "#998877" })); floor.name = "floor"; scene.add(floor);
for (const [name, x, y, z, height] of [` + strings.Join(list, ", ") + `]) scene.add(glb("assets/" + name + ".glb", { at: [x, y, z], height }));
window.there = Promise.all(scene.children.map((o) => o.userData.here));
const cam = [` + camera + `]; camera.position.set(cam[0], cam[1], cam[2]); camera.lookAt(cam[3], cam[4], cam[5]);
` + inPage + `
let before = null; renderer.setAnimationLoop((t) => { tick(t / 1000); move?.(t / 1000); renderer.render(scene, camera); });
window.state = () => { const s = []; scene.traverse((o) => s.push(o.name + o.layers.mask + (o.material ? o.material.uuid : "") + o.visible + (o.userData.here ? o.position.toArray() + "/" + o.matrixWorld.elements : ""))); return s.join() + (scene.background && scene.background.getHexString()) + renderer.getRenderTarget() + renderer.autoClear + renderer.shadowMap.autoUpdate + renderer.getClearAlpha(); };
</script></body></html>`, dir
}

// In a real Chrome: which of a page's things its camera sees, and where the others are. The page is left as it was.
func TestWhichThingsACameraSees(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	things := []string{"desk 0 0 -3 1.6", "cat 0 0 7", "lamp -9 0 -3", "shelf 9 0 -3", "skull 2 0 -6", "barrel -1.5 0 -4", "kite 0 9 -3", "cellar 0 -9 -3", "far 0 0 -4.2", "tree -2 0 -3"}
	const wall = `const move = null; const wall = new THREE.Mesh(new THREE.BoxGeometry(2, 3, 0.1), new THREE.MeshStandardMaterial()); wall.name = "wall"; wall.position.set(2, 1.5, -5); scene.add(wall);`
	page, dir := kitPage(t, "0, 1.6, 3, 0, 0.6, -3", wall, things...)
	pc := playPage(t.Context(), page, dir, false)
	got := map[string]string{}
	for _, x := range pc.view.Things {
		got[x.Name] = x.Where
		if x.Seen > 0 {
			got[x.Name] = "seen"
		}
	}
	for name, want := range map[string]string{"desk": "seen", "barrel": "seen", "tree": "seen", "cat": "behind the camera", "lamp": "left of the picture", "shelf": "right of the picture", "kite": "above the picture",
		"cellar": "below the picture", "far": "hidden behind `desk`", "skull": "hidden behind `wall`, 2 × 3 × 0.1 units"} {
		if got[name] != want {
			t.Errorf("%s: %q, want %q", name, got[name], want)
		}
	}
	if !pc.OK || pc.view.Eye != [3]float64{0, 1.6, 3} || pc.view.Way[2] > -0.98 {
		t.Errorf("the play: %+v", pc)
	}
	// Asked for: the cat. The hint comes to check_page as well, unless its steps have moved the camera.
	pc.missed("a desk with a lamp and a cat")
	if n := len(pc.Hints); n != 1 || !strings.HasPrefix(pc.Hints[0], "Of the 10 different 3D models it places its camera sees 3. Asked for and placed, but not in its picture: `cat` (behind the camera); `lamp` (left of the picture). The camera stands at 0, 1.6, 3 and looks along 0, -0.16, -0.99.") {
		t.Errorf("the hints: %q", pc.Hints)
	}
	// From where it says that more is seen, more is seen.
	place := regexp.MustCompile("one sees (\\d+) of the 10 kinds, tried out: camera.position.set\\(([^)]*)\\); camera.lookAt\\(([^)]*)\\);").FindStringSubmatch(strings.Join(pc.Hints, " "))
	if place == nil {
		t.Fatalf("no other place: %q", pc.Hints)
	}
	from, _ := kitPage(t, place[2]+", "+place[3], wall, things...)
	there, names := playPage(t.Context(), from, dir, false), map[string]bool{}
	for _, x := range there.view.Things {
		if x.Seen > 0 {
			names[x.Name] = true
		}
	}
	if n := len(names); fmt.Sprint(n) != place[1] || n <= 3 || !names["desk"] || !names["cat"] && !names["lamp"] {
		t.Errorf("from %s, %s: %v, said were %s", place[2], place[3], names, place[1])
	}
	if err := os.WriteFile(filepath.Join(dir, "room.html"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "x", folder: dir, set: toolSetSite, asked: "a desk and a cat"}
	if res, _, bad := toolCall(t, ts, "check_page", `{"path":"room.html"}`); bad || !strings.Contains(res, "\n- Of the 10 different 3D models it places its camera sees 3. Asked for and placed, but not in its picture: `cat` (behind the camera).") {
		t.Errorf("check_page: %s", res)
	}
	if res, _, bad := toolCall(t, ts, "check_page", `{"path":"room.html","steps":[{"wait":0.1}]}`); bad || strings.Contains(res, "Asked for and placed") {
		t.Errorf("with steps: %s", res)
	}
	// A camera that goes round says nothing of what isn't in the picture now; nor does a page with two things in it.
	page, dir = kitPage(t, "0, 1.6, 3, 0, 0.6, -3", `const move = (t) => { camera.position.set(Math.sin(t / 3) * 6, 1.6, Math.cos(t / 3) * 6); camera.lookAt(0, 0.6, 0); };`, things...)
	if pc := playPage(t.Context(), page, dir, false); !pc.OK || len(pc.view.Things) != 0 {
		t.Errorf("a camera that moves: %+v", pc)
	}
	page, dir = kitPage(t, "0, 1.6, 3, 0, 0.6, -3", "const move = null;", "desk 0 0 -3", "cat 0 0 7")
	if pc := playPage(t.Context(), page, dir, false); !pc.OK || len(pc.view.Things) != 0 {
		t.Errorf("two things: %+v", pc)
	}
}

// Looking at it changes nothing in the page.
func TestAPageStaysAsItWasWhenItsThingsAreLookedFor(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	page, dir := kitPage(t, "0, 1.6, 3, 0, 0.6, -3", "const move = null;", "desk 0 0 -3", "cat 0 0 7", "lamp -9 0 -3", "tree -2 0 -3")
	rig, why := startPageRig(t.Context(), false)
	if rig == nil {
		t.Fatal(why)
	}
	defer rig.stop()
	rig.asPlay(t.Context())
	looks := `await T.until(() => window.state && window.__chimeraThree?.seen.size, 20000, "it draws"); await there; await T.wait(300);
const eyes = () => [...window.__chimeraThree.seen.values()].reduce((n, all) => n + all.size, 0), was = state() + eyes(), saw = JSON.parse(await (` + unseenJS + `)); const now = state() + eyes();
if (!saw.things) return was === now ? "as it was, though it broke off" : "changed: " + was + " / " + now;
return was === now && saw.views.length > 9 && saw.things.length === 4 && !window.__chimeraThree.quiet ? "as it was, " + saw.things.filter((x) => x.spot).length : "changed: " + was + " / " + now + " / " + JSON.stringify(saw);`
	hedged, _ := kitPage(t, "0, 1.6, 3, 0, 0.6, -3", `const move = null, hedge = new THREE.InstancedMesh(new THREE.BoxGeometry(20, 1.55, 0.1), new THREE.MeshBasicMaterial({ color: "#ffee33" }), 1); hedge.setMatrixAt(0, new THREE.Matrix4().makeTranslation(0, 0.77, 1.5)); scene.add(hedge);`, "desk 0 0 -3", "cat 0 0 7", "lamp -9 0 -3", "tree -2 0 -3")
	broken, _ := kitPage(t, "0, 1.6, 3, 0, 0.6, -3", `const move = null, read = renderer.readRenderTargetPixels.bind(renderer); let n = 0; renderer.readRenderTargetPixels = (...a) => { if (++n === 3) throw new Error("the context is lost"); return read(...a); };`, "desk 0 0 -3", "cat 0 0 7", "lamp -9 0 -3", "tree -2 0 -3")
	for _, c := range []struct{ page, said string }{{page, "as it was, 2"}, {hedged, "as it was, 0"}, {broken, "as it was, though it broke off"}} { // before the hedge there's no room for anything, though it's tried; and the last breaks off while something is moved
		run := rig.run(t.Context(), c.page, dir, dir, looks, "the test")
		if len(run.Problems) != 0 || run.Said != c.said {
			t.Errorf("%q %q", run.Said, run.Problems)
		}
		if slices.Contains(run.Hints, "") {
			t.Error("an empty hint")
		}
	}
}

// The places that are tried are such as a person might stand in: not in a thing or right before one, not above everything,
// not looking straight down.
func TestThePlacesThatAreTried(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	page, dir := kitPage(t, "0, 1.6, 4.5, 0, 0.8, 0", "const move = null;", "desk 0 0 0", "wardrobe 3 0 -1.6 2", "shelf -3 0 -1.6 2", "cat 3 0 -4.2 0.3", "chair 1.6 0 2.4 0.9", "stove -1.6 0 -4.5 1", "tree -4.5 0 5.5 1.5")
	pc := playPage(t.Context(), page, dir, false)
	out, best := 0, 0
	for i, v := range pc.view.Views {
		if v.At[0] < -5.6 || v.At[0] > 4.6 || v.At[2] < -5.4 || v.At[2] > 6.6 { // of the room they make
			if out++; v.Near == 0 {
				t.Errorf("nothing speaks against %v, outside", v.At)
			}
			if i < 14 {
				best++
			}
		}
	}
	if out == 0 || best > 5 { // the first of each side; it's more of them if a place inside isn't preferred
		t.Errorf("%d of %d places are outside, %d of the first 14", out, len(pc.view.Views), best)
	}
	if len(pc.view.Views) < 15 || pc.view.All < 50000 {
		t.Fatalf("%d places, %d points: %+v", len(pc.view.Views), pc.view.All, pc)
	}
	aims, cats, trees := map[[3]float64]bool{}, 0, 0
	for _, v := range pc.view.Views {
		aims[v.To] = true
		if v.Seen["cat"] > 0 {
			cats++
		}
		if v.Seen["tree"] > 0 {
			trees++
		}
		dx, dy, dz := v.At[0]-v.To[0], v.At[1]-v.To[1], v.At[2]-v.To[2]
		if v.At[1] < 1.5 || v.At[1] > 2.35 {
			t.Errorf("%.1f m up", v.At[1])
		}
		if a := math.Atan2(dy, math.Hypot(dx, dz)); a > 0.5 {
			t.Errorf("from %v it looks down at %v by %.2f", v.At, v.To, a)
		}
		for _, b := range [][3]float64{{3, 0, -1.6}, {-3, 0, -1.6}} { // the two that are as high as a person
			if math.Abs(v.At[0]-b[0]) < 0.95 && math.Abs(v.At[2]-b[2]) < 0.95 && v.At[1] < 2 {
				t.Errorf("%v is in a wardrobe", v.At)
			}
		}
	}
	if len(aims) < 3 || len(aims) > 5 || cats == 0 || cats == len(pc.view.Views) || trees == 0 {
		t.Errorf("it looks at %v; the cat is seen from %d, the tree from %d of %d", aims, cats, trees, len(pc.view.Views))
	}
	near := slices.ContainsFunc(pc.view.Views, func(v otherView) bool { return v.Near > 0 })
	if pc.missed("a cat"); !near || len(pc.Hints) != 1 || !strings.Contains(pc.Hints[0], " and move `cat` from x 3, z -4.2 to x ") {
		t.Errorf("near %v, %q", near, pc.Hints)
	}
	// Small things on the ground: from nearer one would look down on them.
	page, dir = kitPage(t, "0, 1.6, 4, 0, 0, 0", "const move = null;", "cup 0 0 0 0.1", "pen 0.3 0 0 0.05", "coin -0.3 0 0.2 0.05", "owl 0 0 9 0.3")
	pc = playPage(t.Context(), page, dir, false)
	for _, v := range pc.view.Views {
		if a := math.Atan2(v.At[1]-v.To[1], math.Hypot(v.At[0]-v.To[0], v.At[2]-v.To[2])); a > 0.47 {
			t.Errorf("from %v it looks down at %v by %.2f", v.At, v.To, a)
		}
	}
	if len(pc.view.Views) < 10 {
		t.Errorf("%d places", len(pc.view.Views))
	}
}

// What isn't in the picture is put where there's room for it, and drawn: on the ground, not on water; on the desk or in the
// shelf it stood in, unless that's full; as high as it hung. It isn't put into another thing, nor before one, and all of it is
// in the picture, near to where it was. The page shows it when it's done as told.
func TestWhereTheresRoomForWhatsMissed(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	things := []string{"owl 0 0 12 0.5", "desk 0 0 0 1", "crystal 0 1 0.2 0.6", "skull 0 1 -0.3 0.2", "stove -3 0 -1.5 1.4", "cat 0 0 9 0.3", "dog 0 0 9 0.3", "bat 1 2.4 8 0.3", "wardrobe -9 0 0 2.2", "cupboard -9 0 0 2.2",
		"house 0 0 40 16", "stool 3 0 -2 0.4", "globe 3 0.4 -2 0.4", "mug 3 0.4 -2 0.2", "clock 3 1.02 -3.85 0.5", "vase 3 1.02 -4.1 0.3", "owl -2.4 0 -5.5 0.5", "bench 2 0 9 0.4", "ball 2 0.4 9 0.2"}
	const inPage = `const move = null; camera.fov = 45; camera.updateProjectionMatrix();
const box = (into, x, y, z, w, h, d) => { const b = new THREE.Mesh(new THREE.BoxGeometry(w, h, d), floor.material); b.position.set(x, y, z); into.add(b); }, group = (name) => { const g = new THREE.Group(); g.name = name; g.userData.here = Promise.resolve(); scene.add(g); return g; };
const water = (z, more) => { const w = new THREE.Mesh(new THREE.PlaneGeometry(30, 1.2).rotateX(-Math.PI / 2), new THREE.MeshStandardMaterial({ color: "#224466", ...more })); w.position.set(0, 0.02, z); w.onBeforeRender = () => {}; scene.add(w); };
water(2.8); water(1.6, { transparent: true, opacity: 0.3 });
const fence = group("fence"); for (const [x, z] of [[-6, -6], [6, -6], [-6, 5.5], [6, 5.5]]) box(fence, x, 0.5, z, 0.1, 1, 0.1);
const roof = group("roof"), carpet = group("carpet"), canes = group("canes"); box(roof, 0, 2.95, -0.25, 11.9, 0.1, 11.4); box(carpet, 0, 0.005, -2.6, 11, 0.01, 6.8);
box(roof, -5.8, 1.5, -5.8, 0.1, 3, 0.1); box(roof, 5.8, 1.5, 5.3, 0.1, 3, 0.1); box(carpet, 5.4, 1, -5.9, 0.05, 2, 0.05);
const five = new THREE.InstancedMesh(new THREE.BoxGeometry(0.03, 0.6, 0.03), floor.material, 5); for (let i = 0; i < 5; i++) five.setMatrixAt(i, new THREE.Matrix4().makeTranslation(i / 5 - 0.4, 0.3, 0.7)); canes.add(five);
const shelf = group("shelf"); for (const y of [0, 1, 2]) box(shelf, 3.4, y, -4, 2.4, 0.04, 0.7); box(shelf, 3.4, 1, -4.35, 2.4, 2, 0.04);
const cart = new THREE.Group(); cart.rotation.y = Math.PI / 2; cart.scale.setScalar(0.5); cart.position.set(3, 0, 9); cart.add(glb("assets/desk.glb", { at: [0, 0, 0], height: 2 })); cart.children[0].name = "barrel"; scene.add(cart);`
	page, dir := kitPage(t, "0, 1.7, 6, 0, 0.8, 0", inPage, things...)
	at := func(list []viewThing) map[string]viewThing {
		m := map[string]viewThing{}
		for _, x := range list {
			m[x.Name] = x
		}
		return m
	}
	pc := playPage(t.Context(), page, dir, false)
	was := at(pc.view.Things)
	if len(was) != 24 || !pc.OK || pc.view.Things[0].Spot != nil { // another owl is in the picture

		t.Fatalf("%+v", pc)
	}
	// The stand-ins are crates, 1.43 times as wide as high and 1.05 times as deep.
	type crate struct{ x, y, z, h float64 }
	now, put := map[string]crate{"barrel": {3, 0, 9, 1}}, slices.Clone(things)
	for i, s := range append(things, "barrel 3 0 9 1") {
		var name string
		var c crate
		fmt.Sscan(s, &name, &c.x, &c.y, &c.z, &c.h)
		if p := was[name].Spot; p != nil {
			c.x, c.y, c.z = p[0], p[1], p[2]
			if name == "barrel" { // its place is one in the cart, as in the page
				c.x, c.z = 3+p[2]/2, 9-p[0]/2
			}
			if i < len(put) {
				put[i] = fmt.Sprintln(name, c.x, c.y, c.z, c.h)
			}
		}
		now[name] = c
	}
	inPicture := func(c crate) bool { // from 0, 1.7, 6 towards 0, 0.8, 0
		wide, down := 320/float64(pc.view.All/320), math.Atan2(0.9, 6)
		for n := range 8 {
			x, y, z := c.x+c.h*0.71*float64(n&1*2-1), c.y+c.h*float64(n>>1&1)-1.7, 6-c.z-c.h*0.52*float64(n>>2*2-1)
			deep, up := z*math.Cos(down)-y*math.Sin(down), y*math.Cos(down)+z*math.Sin(down)
			if half := deep * math.Tan(math.Pi/8); deep < 0 || math.Abs(up) > half*1.01 || math.Abs(x) > half*wide*1.01 {
				return false
			}
		}
		return true
	}
	moved := []string{"skull", "cat", "dog", "bat", "wardrobe", "cupboard", "barrel", "mug", "vase", "bench", "ball"} // the ball not on the bench, which nobody may have asked for
	for _, name := range moved {
		x, c := was[name], now[name]
		if x.Where == "" || x.Spot == nil {
			t.Errorf("%s: %+v", name, x)
			continue
		}
		good := c.y == 0 && c.z < 1 // on the ground, and not in the water
		switch name {
		case "skull":
			good = math.Abs(c.y-1) < 0.09 && math.Abs(c.x) < 0.8 && math.Abs(c.z) < 0.6
		case "vase":
			good = c.y == 1.02 && c.x > 2.2 && c.x < 4.6 && c.z > -4.35 && c.z < -3.65
		case "bat":
			good = c.y == 2.4 && c.x > 0
		case "wardrobe", "cupboard":
			good = good && c.x < 0
		case "cat", "dog": // among the canes
			good = good && math.Abs(c.x) < 1.5 && (c.x < -0.6 || c.x > 0.6 || math.Abs(c.z-0.7) > 0.15)
		}
		if !good || c.h < 2 && (math.Abs(c.x) > 6 || c.z < -6) || !inPicture(c) { // the fence is no wall
			t.Errorf("%s is put at %v", name, *x.Spot)
		}
		for other, o := range now {
			if other != name && math.Abs(c.x-o.x) < c.h*0.55+o.h*0.7 && math.Abs(c.z-o.z) < c.h*0.55+o.h*0.5 && c.y+c.h*0.1 < o.y+o.h && o.y < c.y+c.h*0.9 {
				t.Errorf("%s at %v is in %s at %v", name, c, other, o)
			}
		}
	}
	for name, x := range was { // no picture of this has room for a house, and the others are in it
		if !slices.Contains(moved, name) && (x.Spot != nil || (x.Where == "") != (name != "house")) {
			t.Errorf("%s: %+v", name, x)
		}
	}
	if t.Failed() {
		return
	}
	put, off := append(put, fmt.Sprintln("barrel", now["barrel"].x, 0, now["barrel"].z, 1)), strings.Index(inPage, "const cart") // taken off its cart
	page, dir = kitPage(t, "0, 1.7, 6, 0, 0.8, 0", inPage[:off], put...)
	for name, x := range at(playPage(t.Context(), page, dir, false).view.Things) {
		if name != "house" && (x.Seen < 10 || x.Seen*2 < was[name].Seen) {
			t.Errorf("done as told, %s is seen with %d points, before with %d; %q", name, x.Seen, was[name].Seen, put)
		}
	}
}

// What the kit has put on something is told as the page has it: with its place on that, or as taken off it.
func TestWhatStandsOnSomethingIsToldSo(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	scene := func(mug, pen string) PageCheck {
		page, dir := kitPage(t, "0, 1.6, 4, 0, 0.6, 0", `const move = null, put = (name, o) => { const g = glb("assets/cup.glb", o); g.name = name; if (!o.on) scene.add(g); return g; };
const desk = put("desk", { at: [-0.5, 0, 0], height: 0.8, turn: 0.1 }), stool = put("stool", { at: [1.6, 0, 0.4], height: 0.4 });
put("globe", { on: desk, at: [0.25, 0.12], height: 0.4 }); put("jar", { on: stool, at: [0, 0], height: 0.5 });
const cart = put("cart", { at: [0, 0, 8], height: 0.5 }); put("pot", { on: cart, at: [0, 0], height: 0.3 }); put("coin", { on: cart, at: [0, 0], height: 0.1 });
const tower = put("tower", { at: [0, 0, 30], height: 14 }); put("vane", { on: tower, at: [0, 0], height: 0.4 }); `+mug+pen, "cup -3 0 -2 0.4", "bowl -2 0 -2 0.4", "vase -1 0 -3 0.4", "urn 0.4 0 -3 0.4", "tub 2 0 -3 0.4", "box 3 0 -2 0.4", "tray 3 0 -4 0.4")
		return playPage(t.Context(), page, dir, false)
	}
	first := scene(`put("mug", { on: desk, at: [0.25, -0.25], height: 0.15 });`, `put("pen", { on: stool, at: [0, 0], height: 0.12 });`)
	at := map[string]viewThing{}
	for _, x := range first.view.Things {
		at[x.Name] = x
	}
	mug, pen, pot := at["mug"], at["pen"], at["pot"]
	if pot.Spot != nil || pot.On != "cart" || pot.Along != "cart" || at["cart"].Spot == nil { // it goes where its cart goes
		t.Errorf("pot %+v, cart %+v", pot, at["cart"])
	}
	for _, name := range []string{"coin", "vane"} { // in the pot nobody sees it; and there's no room for a tower
		if x := at[name]; x.Along != "" || !x.Off || x.Spot == nil || x.Spot[1] != 0 || math.Abs(x.Spot[0]) > 4 || x.Spot[2] > 3 || x.Spot[2] < -13 {
			t.Errorf("%s: %+v", name, x)
		}
	}
	if mug.Spot == nil || pen.Spot == nil || mug.On != "desk" || mug.Off || pen.On != "stool" || !pen.Off || mug.At[0] != 0.25 || mug.At[2] != -0.25 || pen.Spot[1] != 0 {
		t.Fatalf("mug %+v, pen %+v, %+v", mug, pen, first)
	}
	if x, z := mug.Spot[0], mug.Spot[2]; math.Abs(x) > 0.57 || math.Abs(z) > 0.42 {
		t.Errorf("the mug is to go beside its desk, to %v, %v on it", x, z)
	}
	first.missed("a mug and a pen")
	told := strings.Join(first.Hints, " ")
	m := regexp.MustCompile("move `mug` on `desk` from at: \\[0.25, -0.25\\] to (at: \\[[^]]*\\]); `pen` off `stool` to x ([^ ]*), y 0, z ([^ ]*) \\(so without `on`, and added to the scene like the others\\): tried out, one sees them there\\.").FindStringSubmatch(told)
	if m == nil || regexp.MustCompile("[.][0-9]{3}").MatchString(told) {
		t.Fatalf("told: %s", told)
	}
	for _, x := range scene(`put("mug", { on: desk, `+m[1]+`, height: 0.15 });`, `put("pen", { at: [`+m[2]+`, 0, `+m[3]+`], height: 0.12 });`).view.Things {
		if (x.Name == "mug" || x.Name == "pen" || at[x.Name].Seen > 0) && x.Seen < 10 {
			t.Errorf("done as told, %s is seen with %d points: %s", x.Name, x.Seen, told)
		}
	}
}

// A camera behind a wall is told of a place before it, on the same side: the only one there is in a corridor.
func TestACameraBehindAWallIsToldOfAPlaceBeforeIt(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	page, dir := kitPage(t, "0, 1.6, 4.2, 0, 0.8, -2", `const move = null; for (const [x, z, turn, wide] of [[0, 4, 0, 3], [0, -8, 0, 3], [1.5, -2, 1, 12], [-1.5, -2, 1, 12]]) { const wall = new THREE.Mesh(new THREE.BoxGeometry(wide, 5, 0.1), floor.material); wall.rotation.y = turn * Math.PI / 2; wall.position.set(x, 2.5, z); scene.add(wall); }`,
		"desk -0.9 0 0 0.6", "cat 0.9 0 1 0.3", "lamp 0.9 0 -1.2 0.7", "shelf -0.9 0 -2.4 0.7", "skull 0.2 0 -3.4 0.3", "barrel -0.9 0 -4.6 0.7", "kite 0.9 0 -5.2 0.7", "globe -0.3 0 -6 0.6")
	pc := playPage(t.Context(), page, dir, false)
	pc.missed("a desk, a cat, a lamp, a shelf and a skull")
	m := regexp.MustCompile("^Of the 8 different 3D models it places its camera sees 0\\. Most of the others are behind an unnamed .*From [^ ]*, [^ ]*, ([^ ]*) one sees ([5-8]) of the 8 kinds, tried out: ").FindStringSubmatch(strings.Join(pc.Hints, " "))
	if m == nil {
		t.Fatalf("%q", pc.Hints)
	}
	if z, _ := strconv.ParseFloat(m[1], 64); z > 4 || z < 0.5 {
		t.Errorf("it's told of a place at %s: %q", m[1], pc.Hints)
	}
}

// What's said of a page in a chat goes by what the person asked for there: not by the words of Ask it to fix that, which
// name what Chimera saw, nor by a model's; and not at all of a game, whose camera is the player's.
func TestAChatIsToldWhatItsSceneLacks(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.skills.installBuiltins()
	page, dir := kitPage(t, "0, 1.6, 6, 0, 0.8, 0", "const move = null;", "desk 0 0 0", "cat 0 0 9", "owl 0 0 10", "bat 0 0 11", "rat 0 0 12")
	for what, c := range map[string]struct {
		skill  string
		expect string
	}{"a scene": {"", "`cat` (behind the camera)"}, "a game": {"platformer", ""}} {
		sess := a.sessions.New()
		sess.Folder = dir
		sess.Messages = []SessionMessage{{Role: "user", Content: "A desk with a cat"}, {Role: "assistant", Content: "With an owl!"}, {Role: "user", Content: pageOffAsk + " a bat"}, {Role: "user", By: "chimera", Content: "a rat"}}
		if c.skill != "" {
			sess.Messages[0].Skills = []string{c.skill}
		}
		if err := a.sessions.Save(sess); err != nil {
			t.Fatal(err)
		}
		gen := &generation{id: "g", sessionID: sess.ID, status: "running", subs: map[chan genEvent]struct{}{}}
		gen.content.WriteString("Here it is.\n\n```html\n" + page + "\n```\n")
		pc := a.gens.playReply(t.Context(), gen)
		if pc == nil || !pc.OK || (c.expect == "") != (len(pc.Hints) == 0) || c.expect != "" && !strings.HasPrefix(pc.Hints[0], "Asked for and placed, but not in its picture: "+c.expect+". The camera") {
			t.Errorf("%s: %+v", what, pc)
		}
	}
}
