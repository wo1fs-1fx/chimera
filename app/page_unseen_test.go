package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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
	const camera, now = " The camera stands at 4.6, 1.7, 2.6 and looks along 0, -0.03, -1.", " at 1, 0.5, -2"
	put := func(what ...string) string { // no other place was tried
		if len(what) == 0 {
			return camera + " Move it, or what's in its way, so that they show."
		}
		for i := range what {
			what[i] = "`" + what[i] + "`" + now
		}
		return camera + " Put them where it sees them: " + andList(what) + " now. Or move it, or what's in its way."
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
		{"what doesn't show from there either", []otherView{shows(0, map[string]int{"desk": 90, "cat": 60})}, from("2, 2, 0", 2) + " Still not to be seen from there: `skull` at 1, 1, 1. Put it where nothing hides it."},
		{"seen, but hardly", []otherView{shows(0, map[string]int{"desk": 90, "cat": 24, "skull": 24})}, ""},
		{"it loses one that was asked for", []otherView{shows(0, map[string]int{"cat": 90, "vase": 90})}, ""},
		{"nearly all of it is one thing", []otherView{shows(0, map[string]int{"desk": 30000, "cat": 60})}, ""},
		{"something stands right before it", []otherView{shows(2, map[string]int{"desk": 90, "cat": 60})}, ""},
		{"none was tried", nil, ""},
	} {
		v := cameraView{Eye: [3]float64{0, 1, 5}, Way: [3]float64{0, 0, -1}, All: 64000, Views: c.views, Things: []viewThing{{Name: "desk", Seen: 80}, {Name: "vase", Where: wall}, {Name: "cat", Where: wall, At: [3]float64{2, 1, 1}}, {Name: "skull", Where: wall, At: [3]float64{1, 1, 1}}}}
		if c.expect == "" {
			c.expect = " Put them where it sees them: `cat` at 2, 1, 1 and `skull` at 1, 1, 1 now. Or move it, or what's in its way."
		}
		if got, want := v.words("a desk, a cat and a skull"), "Asked for and placed, but not in its picture: `cat` and `skull` ("+wall+")."+begins+c.expect; got != want {
			t.Errorf("%s:\n got %s\nwant %s", c.what, got, want)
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
window.state = () => { const s = []; scene.traverse((o) => s.push(o.name + o.layers.mask + (o.material ? o.material.uuid : "") + o.visible)); return s.join() + (scene.background && scene.background.getHexString()) + renderer.getRenderTarget() + renderer.autoClear + renderer.shadowMap.autoUpdate + renderer.getClearAlpha(); };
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
	run := rig.run(t.Context(), page, dir, dir, `await T.until(() => window.state && window.__chimeraThree?.seen.size, 20000, "it draws"); await there; await T.wait(300);
const eyes = () => [...window.__chimeraThree.seen.values()].reduce((n, all) => n + all.size, 0), was = state() + eyes(), saw = JSON.parse(await (`+unseenJS+`)); const now = state() + eyes();
return was === now && saw.views.length > 9 && saw.things.length === 4 && !window.__chimeraThree.quiet ? "as it was" : "changed: " + was + " / " + now + " / " + JSON.stringify(saw);`, "the test")
	if len(run.Problems) != 0 || run.Said != "as it was" {
		t.Errorf("%q %q", run.Said, run.Problems)
	}
	if slices.Contains(run.Hints, "") {
		t.Error("an empty hint")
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
	if len(aims) != 2 || cats == 0 || cats == len(pc.view.Views) || trees == 0 {
		t.Errorf("it looks at %v; the cat is seen from %d, the tree from %d of %d", aims, cats, trees, len(pc.view.Views))
	}
	near := slices.ContainsFunc(pc.view.Views, func(v otherView) bool { return v.Near > 0 })
	if pc.missed("a cat"); !near || len(pc.Hints) != 1 || !strings.Contains(pc.Hints[0], "tried out: camera.position.set(") {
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
