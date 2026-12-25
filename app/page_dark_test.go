package main

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWhyAPictureIsBlackIsMeasured(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node here")
	}
	if out, err := exec.Command(node, "testdata/page_dark_test.js").CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestWhatCountsAsNothingSeen(t *testing.T) {
	picture := func(at func(x, y int) uint8) image.Image {
		img := image.NewGray(image.Rect(0, 0, 320, 200))
		for y := range 200 {
			for x := range 320 {
				img.SetGray(x, y, color.Gray{Y: at(x, y)})
			}
		}
		return img
	}
	on := func(some bool, a, b uint8) uint8 {
		if some {
			return a
		}
		return b
	}
	for _, c := range []struct {
		name, want string
		at         func(x, y int) uint8
	}{
		{"black with a small title", "black", func(x, y int) uint8 { return on(y > 195 && x < 60, 200, 3) }},
		{"dark grey, and a little light in it", "black", func(x, y int) uint8 { return on(y == 0 && x < 60, 90, 18) }},
		{"a night with a lit window", "dark", func(x, y int) uint8 { return on(x > 100 && x < 130 && y > 80 && y < 120, 160, 5) }},
		{"a lit street", "", func(x, y int) uint8 { return on(x > 100 && x < 140 && y > 60 && y < 120, 160, 5) }},
		{"one tone of fog", "one colour", func(x, y int) uint8 { return uint8(90 + x/64) }},
		{"half of it white", "pale", func(x, y int) uint8 { return on(y > 60, 255, 40) }},
		{"a light sky over land", "", func(x, y int) uint8 { return on(y < 90, 230, 80) }},
	} {
		if got := nothingSeen(picture(c.at)); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if nothingSeen(image.NewGray(image.Rect(0, 0, 0, 0))) != "" || decoded([]byte("no picture")) != nil {
		t.Error("a picture there isn't")
	}
	flat := func(l uint8) image.Image { return picture(func(int, int) uint8 { return l }) }
	for _, c := range []struct {
		was, now uint8
		want     bool
	}{{0, 0, false}, {0, 1, true}, {5, 6, false}, {5, 7, true}, {18, 21, false}, {18, 24, true}, {9, 2, false}} {
		if got := lighter(flat(c.was), flat(c.now)); got != c.want {
			t.Errorf("from %d to %d: getting lighter %v", c.was, c.now, got)
		}
	}
}

// hillPage is a page that draws a scene as three.js would, in one tone, on a canvas that's put into the page or not.
func hillPage(into, light string) string {
	return `<!doctype html><html><head><title>Hill</title></head><body style="margin:0;background:#000"><script type="module">
const T = (x, y, z) => [1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, x, y, z, 1], c = document.createElement("canvas"); c.width = 640; c.height = 400; c.style.cssText = "display:block;width:100vw;height:100vh";
const gl = c.getContext("webgl2"), up = { count: 3, getX: (i) => i % 2, getY: (i) => i >> 1, getZ: () => 0 }, all = (f) => { f(scene); scene.children.forEach(f); };
const hill = { isMesh: true, type: "Mesh", name: "hill", visible: true, children: [], matrixWorld: { elements: T(0, 0, -5) }, material: { isMeshStandardMaterial: true, type: "MeshStandardMaterial", side: 2, color: { r: 1, g: 1, b: 1 }, clone() { return { type: this.type, dispose() {} }; } }, geometry: { type: "PlaneGeometry", boundingSphere: { center: { x: 0, y: 0, z: 0 }, radius: 1 }, attributes: { position: up } } };
const lamp = { isLight: true, type: "AmbientLight", intensity: 1, visible: true, children: [], matrixWorld: { elements: T(0, 0, 0) }, color: { setRGB() {} }, clone() { return { ...this }; } };
const scene = { isScene: true, visible: true, children: [lamp, hill], matrixWorld: { elements: T(0, 0, 0) }, traverse: all, traverseVisible: all, add() {}, remove() {}, fog: null, background: null, overrideMaterial: null };
const camera = { isPerspectiveCamera: true, aspect: 1.6, far: 100, matrixWorld: { elements: T(0, 0, 0) }, matrixWorldInverse: { elements: T(0, 0, 0) }, projectionMatrix: { elements: [1, 0, 0, 0, 0, 1.6, 0, 0, 0, 0, -1, -1, 0, 0, -.2, 0] } };
const r = { domElement: c, info: { render: { calls: 1, triangles: 2 } }, getContext: () => gl, getRenderTarget: () => null, setRenderTarget() {}, render() { const l = scene.overrideMaterial ? 1 : ` + light + `; gl.viewport(0, 0, 640, 400); gl.clearColor(l, l, l, 1); gl.clear(gl.COLOR_BUFFER_BIT); gl.enable(gl.SCISSOR_TEST); gl.scissor(0, 0, 640, 200); gl.clearColor(l / 2, l / 2, l / 2, 1); gl.clear(gl.COLOR_BUFFER_BIT); gl.disable(gl.SCISSOR_TEST); } };
` + into + `
if (window.__THREE_DEVTOOLS__) __THREE_DEVTOOLS__.dispatchEvent(new CustomEvent("observe", { detail: r }));
(function loop() { r.render(scene, camera); requestAnimationFrame(loop); })();
</script></body></html>`
}

// What check_page and the play of a page say of a picture in which nothing can be seen, from a real one.
func TestAPageHearsWhyItsPictureIsBlack(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	dir := t.TempDir()
	const put = "document.body.appendChild(c);"
	pages := map[string]string{"nowhere.html": hillPage("", "0.8"), "there.html": hillPage(put, "0.8"), "dim.html": hillPage(put, "0.04 * lamp.intensity"), "slow.html": hillPage(put, "Math.min(.8, performance.now() / 90000)"),
		"night.html": hillPage(put+`document.body.insertAdjacentHTML("beforeend", '<i style="position:fixed;left:40vw;top:40vh;width:9vw;height:12vh;background:#fc8"></i>');`, "0.04 * lamp.intensity")}
	for n, html := range pages {
		os.WriteFile(filepath.Join(dir, n), []byte(html), 0o644)
	}
	const loose = "Its picture is nearly all black. Why, as measured: The scene is drawn, but on a canvas that isn't in the page, so nobody sees it. Put it there once: document.body.appendChild(renderer.domElement)."
	ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "x", folder: dir, set: toolSetVersion}
	for _, c := range []struct{ page, says, shown string }{
		{"nowhere.html", loose, ": no errors, but its picture is nearly all black"},
		{"there.html", "", ": no errors"},
		{"dim.html", "Its picture is nearly all black. Why, as measured: Its things are in the picture (on 50% of it), only too dark: 98 of every 100 points of them are under ", ": no errors, but its picture is nearly all black"},
		{"slow.html", "Its picture is nearly all black. Why, as measured: It's getting lighter, so it may only be fading in", ": no errors"},
		{"night.html", "Its picture is very dark. Why, as measured: Its things are in the picture (on 50% of it), only too dark: ", ": no errors"},
	} {
		res, shown, bad := toolCall(t, ts, "check_page", `{"path":"`+c.page+`"}`)
		if bad || !strings.HasSuffix(shown, c.shown) || !strings.Contains(res, c.says) || c.says == "" && strings.Contains(res, "nearly all") || !strings.Contains(res, "No script errors") {
			t.Errorf("%s (%s):\n%s", c.page, shown, res)
		}
	}
	for n, want := range map[string]string{"nowhere.html": loose, "there.html": "", "night.html": ""} {
		pc := playPage(context.Background(), pages[n], dir, false)
		if got := strings.Join(pc.Problems, "\n"); pc.OK != (want == "") || !strings.Contains(got, want) || want == "" && got != "" {
			t.Errorf("the play of %s: %v %q", n, pc.OK, pc.Problems)
		}
	}
}

const litStep = `{"what":"scene","main":true,"mean":0.3,"mid":0.2,"top":0.6,"peak":0.9,"all":1024000}`

var darkCases = []struct {
	name, kind, facts, want string
	fault                   bool // of the page, for its play to tell
}{
	{"a canvas that isn't in the page", "black", `{"loose":true,"alone":{"peak":1}}`, "The scene is drawn, but on a canvas that isn't in the page, so nobody sees it. Put it there once: document.body.appendChild(renderer.domElement).", true},
	{"one that doesn't show", "black", `{"hidden":"display: none","size":[0,0,1280,800],"alone":{"peak":1}}`, "The scene is drawn, but its canvas doesn't show: display: none.", true},
	{"corners that belong to no triangle, and a glow", "black", `{"alone":{"bad":623,"all":64000},"steps":[{"what":"scene","main":true,"top":3,"peak":80,"bad":3314,"all":1024000},{"what":"{blurTexture1}","glow":true,"bad":256000,"all":256000}],"who":[{"type":"MeshPhysicalMaterial","shape":"BufferGeometry","n":14,"own":true,"corners":931,"flat":665,"loose":540}]}`, "The scene is light enough, but 3,314 of its 1,024,000 points aren't numbers (NaN), and the glow (UnrealBloomPass) spreads them over the whole picture: that's the black. They come from 14 things (MeshPhysicalMaterial on a BufferGeometry): 665 of the 931 corners of their shape have a normal of length 0, and 540 are in no triangle at all, so its index doesn't go with its corners (is the length of a row right?). More or less light changes nothing about it.", true},
	{"normals without a length", "black", `{"alone":{"bad":623,"all":64000},"steps":[{"what":"scene","main":true,"bad":3314,"all":1024000},{"what":"x","glow":true,"bad":9,"all":9}],"who":[{"type":"MeshStandardMaterial","shape":"BufferGeometry","name":"petal","n":1,"corners":900,"flat":12}]}`, "The scene is light enough, but 3,314 of its 1,024,000 points aren't numbers (NaN), and the glow (UnrealBloomPass) spreads them over the whole picture: that's the black. They come from `petal`, one thing (MeshStandardMaterial on a BufferGeometry): 12 of the 900 corners of its shape have a normal of length 0: its triangles have no area there, or computeVertexNormals() came before they were right. More or less light changes nothing about it.", true},
	{"corners that aren't numbers", "black", `{"alone":{"bad":623,"all":64000},"steps":[{"what":"scene","main":true,"bad":40,"all":1024000},{"what":"{uMix}","bad":1024000,"all":1024000}],"who":[{"type":"PointsMaterial","shape":"BufferGeometry","n":1,"points":9000,"corners":9000,"nan":3}]}`, "The scene is light enough, but 40 of its 1,024,000 points aren't numbers (NaN), and the steps after it spread them over the picture: that's the black. They come from 9,000 points (PointsMaterial on a BufferGeometry): 3 of their 9,000 corners have a place or a normal that isn't a number. More or less light changes nothing about it.", true},
	{"GLSL of its own", "black", `{"alone":{"bad":60000,"all":64000},"who":[{"type":"ShaderMaterial","shape":"SphereGeometry","name":"sky","n":1,"own":true,"corners":900}]}`, "Most of what it draws isn't a number (NaN), and shows as black. They come from `sky`, one thing (ShaderMaterial on a SphereGeometry): the page has GLSL of its own in that shader; look in it for pow() of something below 0, a division by 0, sqrt(), log() or acos() of something out of range, and normalize() of nothing. More or less light changes nothing about it.", true},
	{"a white background, drawn on the canvas", "pale", `{"alone":{"mid":1,"top":1,"peak":1},"bare":{"mid":1}}`, "", false},
	{"one thing many times", "black", `{"alone":{"bad":60000,"all":64000},"who":[{"type":"MeshStandardMaterial","shape":"BoxGeometry","n":1,"many":400,"corners":24}]}`, "Most of what it draws isn't a number (NaN), and shows as black. They come from 400 copies of one thing (MeshStandardMaterial on a BoxGeometry): look at what its material is given (a number that's missing, a texture that never came). More or less light changes nothing about it.", true},
	{"a step that makes them", "black", `{"alone":{"top":0.5,"peak":0.6,"all":64000},"steps":[` + litStep + `,{"what":"{tDiffuse, uGrain 0.5}","bad":1024000,"all":1024000}]}`, "Most of what it draws isn't a number (NaN), and shows as black. They begin in the step `{tDiffuse, uGrain 0.5}`: look in it for pow() of something below 0, a division by 0, sqrt(), log() or acos() of something out of range, and normalize() of nothing.", true},
	{"some that stay where they are", "black", `{"alone":{"top":0.5,"peak":0.6,"bad":4,"all":64000},"fill":0.02,"things":{"top":0.5,"peak":0.6},"steps":[{"what":"scene","main":true,"top":0.5,"peak":0.6,"bad":4,"all":1024000}]}`, "Its things fill 2% of the picture and are light enough; the rest is its background.", false},
	{"lost in a step", "black", `{"alone":{"top":0.6,"peak":0.9},"steps":[` + litStep + `,{"what":"{x}","glow":true},{"what":"grade {tDiffuse, uGain 0}"},{"what":"OutputShader","screen":true}]}`, "The scene itself is light enough (its lightest parts at 79% of white), but the step `grade {tDiffuse, uGain 0}` leaves nothing of it.", true},
	{"under something", "black", `{"alone":{"top":0.6,"peak":0.9},"over":"<div id=\"fade\"> in rgb(0, 0, 0)","steps":[` + litStep + `,{"what":"OutputShader","screen":true,"top":0.6,"peak":0.9}]}`, "What's on the canvas is light enough, but `<div id=\"fade\"> in rgb(0, 0, 0)` lies over all of it.", true},
	{"cleared after it's drawn", "one colour", `{"alone":{"top":0.6,"peak":0.9},"steps":[` + litStep + `,{"what":"OutputShader","screen":true,"top":0.6,"peak":0.9}]}`, "What's drawn on the canvas is light enough, but the page shows none of it: something lies over the canvas, or it's drawn over or cleared after that.", true},
	{"behind the camera", "black", `{"alone":{},"fill":0,"things":{},"place":{"all":40,"inside":0,"at":[0,2,90],"eye":[0,1.6,0],"size":12,"far":90,"off":179,"reach":200}}`, "None of its things is in the picture. The camera is at 0, 1.6, 0, and most of them are around 0, 2, 90, 90 units away, behind it: turn it round with camera.lookAt().", true},
	{"most of them elsewhere", "black", `{"alone":{},"fill":0.026,"things":{},"place":{"all":25,"inside":1,"at":[30,-20,0],"eye":[0,2.5,8],"size":10,"far":38,"off":68,"reach":100}}`, "Only 1 of its 25 things are in the camera's view. The camera is at 0, 2.5, 8, and most of them are around 30, -20, 0, 38 units away and 68 degrees to the side of where it looks. Turn it there with camera.lookAt(), or see why they're there.", true},
	{"beyond what the camera draws", "black", `{"alone":{},"fill":0,"things":{},"place":{"all":2,"inside":2,"at":[0,0,-900],"eye":[0,0,0],"size":12,"far":900,"off":2,"reach":100}}`, "None of its things is in the picture. The camera is at 0, 0, 0, and most of them are around 0, 0, -900, 900 units away, beyond the camera's far plane (100).", true},
	{"thinner than a point", "black", `{"alone":{},"fill":0.0012,"things":{"top":3,"peak":4},"place":{"all":2,"inside":2,"at":[0,39,0],"eye":[150,100,150],"size":187,"far":221,"off":8,"reach":1000}}`, "Its things fill hardly any of the picture (0.1%). The camera is at 150, 100, 150, and most of them are around 0, 39, 0, 221 units away, where it looks. From there they're too small or too thin to be seen: bring the camera much nearer or make them bigger (a point's size counts, too).", true},
	{"nothing there", "black", `{"alone":{},"fill":0,"things":{}}`, "There's nothing in the picture but the background.", true},
	{"fog", "black", `{"alone":{},"fill":0.5,"things":{"top":0.001,"peak":0.002},"fog":{"exp":true,"density":0.2},"clear":{"top":0.4},"place":{"all":3,"inside":3,"far":24}}`, "Its fog (FogExp2 of 0.2) swallows everything: without it the lightest parts would be at 66% of white, not 4%. Most things are 24 units away, where a density of 0.02 leaves two thirds of them.", true},
	{"fog of a length", "one colour", `{"alone":{},"fill":0.5,"things":{"top":0.001,"peak":0.002},"fog":{"near":1,"far":9},"clear":{"top":0.4},"place":{"all":3,"inside":3,"far":24}}`, "Its fog (from 1 to 9 units) swallows everything: without it the lightest parts would be at 66% of white, not 4%. Most things are 24 units away: let it begin there and end at 96.", true},
	{"dark colours and metal", "black", `{"alone":{},"fill":0.68,"things":{"mid":0.000176,"top":0.0068},"times":300,"lit":{"top":0.68},"lamps":14,"lights":[{"n":1,"type":"SpotLight","power":109,"ends":90,"away":53},{"n":3,"type":"PointLight","power":11,"ends":20,"away":16}],"even":{"mid":0.00248,"top":0.00888},"kinds":{"all":1077,"metal":168,"black":730,"own":2}}`, "Its things are in the picture (on 68% of it), only too dark: 98 of every 100 points of them are under 10% of white. They hardly give any light back, about 0.3% of what falls on them (dark asphalt gives back 5%). 730 of 1,077 have a colour near black. Give them lighter colours first. 168 of 1,077 are metal with nothing to mirror: give the scene an environment (RoomEnvironment from three/addons, through PMREMGenerator), or take their metalness down to 0.2. And too little light reaches them (14 lights: SpotLight 109 that ends after 90 units, 53 units from most things; 3 times PointLight 11 that ends after 20 units, 16 units from most things). With all of them 300 times as strong they'd go up to 84% of white.", true},
	{"a wall in front of the camera", "black", `{"alone":{},"fill":0.68,"things":{"mid":0.0002,"top":0.0068},"place":{"all":1054,"inside":324,"at":[-4,5,-13],"eye":[14,1.1,0],"size":32,"far":23,"off":37},"wall":{"far":7.3,"share":0.85},"lamps":14,"even":{"mid":0.0025,"top":0.0089},"kinds":{"all":1054,"black":547}}`, "Its things are in the picture (on 68% of it), only too dark: 98 of every 100 points of them are under 10% of white. But the middle of the picture is all one flat thing, 7.3 units in front of the camera, in a scene about 64 units wide: the camera (at 14, 1.1, 0) may face a wall or the back of something. See to that first. If that's how it should be: They hardly give any light back, about 0.3% of what falls on them (dark asphalt gives back 5%). 547 of 1,054 have a colour near black. Give them lighter colours first. And too little light reaches them.", true},
	{"glass with nothing around it", "black", `{"alone":{},"fill":0.62,"things":{"mid":0.004,"top":0.0047},"lamps":2,"even":{"mid":0.0042,"top":0.01},"kinds":{"all":11,"glass":8}}`, "Its things are in the picture (on 62% of it), only too dark: 98 of every 100 points of them are under 9% of white. They hardly give any light back, about 0.4% of what falls on them (dark asphalt gives back 5%). 8 of 11 are glass (transmission), which shows what's around it, and nothing is: give the scene an environment (RoomEnvironment from three/addons, through PMREMGenerator), and light behind it.", true},
	{"too little light", "black", `{"alone":{},"fill":0.4,"things":{"mid":0.003,"top":0.012},"times":30,"lit":{"top":0.4},"lamps":1,"lights":[{"n":1,"type":"PointLight","power":1,"away":12}],"even":{"mid":0.3,"top":0.6},"kinds":{"all":11}}`, "Its things are in the picture (on 40% of it), only too dark: 98 of every 100 points of them are under 13% of white. Too little light reaches them (1 light: PointLight 1, 12 units from most things). With that light 30 times as strong they'd go up to 66% of white.", true},
	{"light that shines elsewhere", "black", `{"alone":{},"fill":0.4,"things":{"mid":0,"top":0.0001},"times":300,"lit":{"top":0.01},"lamps":1,"lights":[{"n":1,"type":"SpotLight","power":50,"away":2}],"even":{"mid":0.3,"top":0.6},"kinds":{"all":11}}`, "Its things are in the picture (on 40% of it), only too dark: 98 of every 100 points of them are under 2% of white. Too little light reaches them (1 light: SpotLight 50, 2 units from most things), and stronger ones wouldn't: they shine elsewhere. One AmbientLight of 3 would bring them to 79% of white.", true},
	{"light changes nothing", "black", `{"alone":{},"fill":0.66,"things":{"mid":0.0015,"top":0.0015},"times":300,"lit":{"top":0.0015},"lamps":2,"even":{"mid":0.0015,"top":0.0015},"kinds":{"all":4,"own":2,"plain":1}}`, "Its things are in the picture (on 66% of it), only too dark: 98 of every 100 points of them are under 5% of white. Light changes nothing about them: they're drawn by GLSL of the page's own (ShaderMaterial) or in a colour that needs no light (MeshBasicMaterial, points). Look at what those give out.", true},
	{"light enough, and little of it", "black", `{"alone":{"top":0,"peak":0.9},"fill":0.02,"things":{"top":0.6,"peak":0.9},"steps":[{"what":"scene","main":true,"screen":true,"peak":0.9}]}`, "Its things fill 2% of the picture and are light enough; the rest is its background.", false},
	{"a small picture on a dark page", "black", `{"size":[300,200,1280,800],"alone":{},"fill":0,"things":{}}`, "", false},
	{"the glow over everything", "pale", `{"past":true,"alone":{"mid":0.55},"steps":[{"what":"scene","main":true,"mid":0.553},{"what":"{tDiffuse, luminosityThreshold 0.42, smoothWidth 0.01}","glow":true},{"what":"{blurTexture1, blurTexture2, bloomStrength 0.85}","glow":true},{"what":"{tDiffuse, opacity 1}","mid":3.82},{"what":"OutputShader","screen":true,"mid":0.97}]}`, "Half of the picture is washed out by the glow (UnrealBloomPass, threshold 0.42, strength 0.85): before it the middle tone is at 76% of white, after it at 3.8 times white. So much of the scene is lighter than the threshold that all of it glows. Raise the threshold to 1 or more, so that only what's lighter than white does, or take the strength down to a tenth. Less light in the scene is not what it needs.", true},
	{"a step of the page's own", "pale", `{"past":true,"alone":{"mid":0.2},"steps":[{"what":"scene","main":true,"mid":0.2},{"what":"{uGain 40}","mid":8}]}`, "Half of the picture is burnt out by the step `{uGain 40}`: before it the middle tone is at 48% of white, after it at 8.0 times white.", true},
	{"lamps that are too strong", "pale", `{"past":true,"alone":{"mid":9.5},"times":0.03,"lit":{"mid":0.29}}`, "Half of the picture is burnt out to pure white. The scene itself is that light, before any effect: its middle tone is at 9.5 times white. With its lights at 0.03 of their strength it would be at 57% of white.", true},
	{"points over each other", "pale", `{"past":true,"alone":{"mid":2.1},"who":[{"type":"PointsMaterial","shape":"BufferGeometry","name":"stars","n":1,"points":9000,"added":true,"light":{"mid":0.16}}]}`, "Half of the picture is burnt out to pure white. The scene itself is that light, before any effect: its middle tone is at 2.1 times white. It comes from `stars`, 9,000 points (PointsMaterial on a BufferGeometry), whose light adds up where they lie over each other (AdditiveBlending): without them it would be at 43% of white.", true},
	{"pure white, straight on the canvas", "pale", `{"alone":{"mid":1}}`, "Half of the picture is burnt out to pure white. The scene itself is that light, before any effect.", true},
	{"a white background", "pale", `{"past":true,"alone":{"mid":1},"bare":{"mid":1}}`, "", false},
	{"a light scene that's right", "pale", `{"past":true,"alone":{"mid":0.8},"steps":[{"what":"scene","main":true,"mid":0.8},{"what":"{x}","glow":true},{"what":"{tDiffuse, opacity 1}","mid":0.95},{"what":"OutputShader","screen":true,"mid":0.9}]}`, "", false},
}

func TestWhatABlackPictureIsSaidToBe(t *testing.T) {
	for _, c := range darkCases {
		var d darkLook
		if err := json.Unmarshal([]byte(c.facts), &d); err != nil {
			t.Fatal(c.name, err)
		}
		if why, fault := d.why(c.kind); why != c.want || fault != c.fault {
			t.Errorf("%s: %v\n%s\nwant %v\n%s", c.name, fault, why, c.fault, c.want)
		}
	}
	for _, c := range [][3]string{{"black", "", "Its picture is nearly all black."}, {"one colour", "X.", "Its picture is nearly all one colour. Why, as measured: X."}, {"dark", "X.", "Its picture is very dark. Why, as measured: X."}, {"pale", "X.", "X."}} {
		if got := darkWords(c[0], c[1]); got != c[2] {
			t.Errorf("%s: %s", c[0], got)
		}
	}
}
